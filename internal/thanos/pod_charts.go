package thanos

// pod_charts.go — v0.10.2696 (entity denetimi D3): pod grafiklerinin ek katmanı. PodTrend (CPU toplamı +
// bellek) aynen durur ve ayrı istektir: buradaki sorgular yavaşlasa ya da düşse de ana grafik çizilir.
//
//   PodResources — container başına CPU serisi + istek / limit. Pod listesinin (topk 500) satırına bağlı
//                  DEĞİL; liste dışındaki ve pencere içinde silinen pod da çizgisini gösterir.
//   PodThrottle  — container başına CPU kısıtlaması (%), dedektörle aynı oran (CPUThrottleRatioExpr).
//
// İstek / limit anlık değil ARALIK sorgusudur, son görülen değer alınır: pencere "şimdi"de bitse bile
// silinmiş pod'un serisi o anda yoktur ve anlık sorgu boş dönerdi.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"sync"
	"time"
)

// podRateWindow — SAF: pod grafiklerinin TEK hız penceresi (CPU toplamı, container kırılımı, kısıtlama).
// Adım 5 dakikayı aşınca (7 / 30 gün) pencere adımın tamamıdır: her nokta kendi aralığının ortalaması olur,
// aralıkta örneklenmemiş zaman kalmaz. Üçü aynı pencereyi kullanır; kırılımın toplamı toplam çizgisini tutar.
func podRateWindow(stepSec int) string {
	return fmt.Sprintf("%ds", podRateWindowSec(stepSec))
}

func podRateWindowSec(stepSec int) int { return max(stepSec, podRateWindowFloor) }

const podRateWindowFloor = 300

// PodTrendRateWindowSec — PodTrend'in CPU çizgisinin hız penceresi; çizgiyle aynı cevapta gider ki başlık
// ve kopyalanır sorgu başka bir isteğe bağlı kalmasın.
func PodTrendRateWindowSec(from, to time.Time) int { return podRateWindowSec(stepForWindow(from, to)) }

func podChartSelector(namespace, pod string) string {
	return fmt.Sprintf(`namespace="%s",pod="%s"`, escapeLabelValue(namespace), escapeLabelValue(pod))
}

func podContainerCPUQuery(namespace, pod, win string) string {
	return "sum by (container) (rate(container_cpu_usage_seconds_total{" + RealContainerMatcher + "," +
		podChartSelector(namespace, pod) + "}[" + win + "]))"
}

func podContainerMemQuery(namespace, pod string) string {
	return "sum by (container) (" + MetricMemWorkingSet + "{" + RealContainerMatcher + "," + podChartSelector(namespace, pod) + "})"
}

// podContainerResourceQuery — metric = limits | requests ailesi. max: kopya kube-state-metrics serisi
// (HA replika) değeri ikiye katlamaz.
func podContainerResourceQuery(metric, namespace, pod string) string {
	return "max by (container, resource) (" + metric + `{resource=~"cpu|memory",` + podChartSelector(namespace, pod) + "})"
}

func podThrottleQuery(namespace, pod string, stepSec int) string {
	return "100 * (" + CPUThrottleRatioExpr("container", RealContainerMatcher+","+podChartSelector(namespace, pod), podRateWindow(stepSec)) + ")"
}

// PodContainerResources — bir container'ın istek / limiti; 0 = tanımlı değil ya da raporlanmadı.
type PodContainerResources struct {
	Container       string  `json:"container"`
	CPULimitCores   float64 `json:"cpuLimitCores,omitempty"`
	MemLimitBytes   float64 `json:"memLimitBytes,omitempty"`
	CPURequestCores float64 `json:"cpuRequestCores,omitempty"`
	MemRequestBytes float64 `json:"memRequestBytes,omitempty"`
}

// PodResources — her parçanın kendi hata bayrağı: "limit yok" ile "limit okunamadı" karışmaz.
type PodResources struct {
	CPU            []NamedSeries           `json:"cpu"`
	Mem            []NamedSeries           `json:"mem"`
	Containers     []PodContainerResources `json:"containers"`
	Running        []string                `json:"running"` // pencerenin sonunda hâlâ ölçülen container'lar
	CPUFailed      bool                    `json:"cpuFailed,omitempty"`
	MemFailed      bool                    `json:"memFailed,omitempty"`
	LimitsFailed   bool                    `json:"limitsFailed,omitempty"`
	RequestsFailed bool                    `json:"requestsFailed,omitempty"`
	RunningFailed  bool                    `json:"runningFailed,omitempty"`
}

// Partial — en az bir parça okunamadı (handler bunu önbelleğe yazmaz).
func (p PodResources) Partial() bool {
	return p.CPUFailed || p.MemFailed || p.LimitsFailed || p.RequestsFailed || p.RunningFailed
}

// runningContainers — SAF: ailenin son kovasına ulaşan seriler; başta çalışıp biten init container girmez.
// Aile pencerenin sonuna gelmeden bitmişse pod silinmiştir: container'lar birkaç saniye arayla kapanır,
// resourceEndSlack kadar erken biten de sayılır.
func runningContainers(series []NamedSeries, to time.Time, step int) []string {
	var end int64
	for _, s := range series {
		end = max(end, s.Points[len(s.Points)-1].Bucket)
	}
	if end <= to.Unix()-2*int64(step) {
		end -= resourceEndSlack
	}
	out := []string{}
	for _, s := range series {
		if s.Points[len(s.Points)-1].Bucket >= end {
			out = append(out, s.Name)
		}
	}
	return out
}

func (s *Service) podChartRange(ctx context.Context, c ClusterConfig, query string, from, to time.Time, step int) ([]promSeries, error) {
	return s.doQuery(ctx, c, "/api/v1/query_range", url.Values{
		"query": {query},
		"start": {fmt.Sprintf("%d", from.Unix())},
		"end":   {fmt.Sprintf("%d", to.Unix())},
		"step":  {fmt.Sprintf("%d", step)},
	})
}

// containerSeries — SAF: `container` etiketi başına bir seri, ada göre sıralı; boşluk boşluk kalır.
func containerSeries(in []promSeries, step int) []NamedSeries {
	out := make([]NamedSeries, 0, len(in))
	for _, ser := range in {
		name := ser.Metric["container"]
		if name == "" {
			continue
		}
		pts := make([]ValuePoint, 0, len(ser.Values))
		for _, pair := range ser.Values {
			if v, ts, ok := samplePair(pair); ok {
				pts = append(pts, ValuePoint{Bucket: ts - ts%int64(step), Value: v})
			}
		}
		if len(pts) > 0 {
			out = append(out, NamedSeries{Name: name, Points: pts})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// lastSample — SAF: serinin son geçerli değeri ve anı.
func lastSample(ser promSeries) (v float64, ts int64, ok bool) {
	for i := len(ser.Values) - 1; i >= 0; i-- {
		if v, ts, ok = samplePair(ser.Values[i]); ok {
			return v, ts, true
		}
	}
	return 0, 0, false
}

// resourceEndSlack — iki ailenin son örnekleri bir kazıma turu kayabilir.
const resourceEndSlack = 300

// mergeContainerResources — SAF: limit ve istek serileri → container başına tek satır, ada göre sıralı.
// Yalnız pod'un kendi SON anına ulaşan seri sayılır: pencere içinde kaldırılan limit ya da (aynı adla
// yeniden kurulan StatefulSet pod'unda) kapanan container bugünkü toplama eklenmez. Silinmiş pod'da bütün
// seriler birlikte biter, değerleri kalır.
func mergeContainerResources(limits, requests []promSeries) []PodContainerResources {
	var end int64
	for _, in := range [][]promSeries{limits, requests} {
		for _, ser := range in {
			if _, ts, ok := lastSample(ser); ok && ts > end {
				end = ts
			}
		}
	}
	by := map[string]*PodContainerResources{}
	add := func(in []promSeries, cpu, mem func(*PodContainerResources, float64)) {
		for _, ser := range in {
			name := ser.Metric["container"]
			v, ts, ok := lastSample(ser)
			if name == "" || !ok || v <= 0 || ts < end-resourceEndSlack {
				continue
			}
			r := by[name]
			if r == nil {
				r = &PodContainerResources{Container: name}
				by[name] = r
			}
			switch ser.Metric["resource"] {
			case "cpu":
				cpu(r, v)
			case "memory":
				mem(r, v)
			}
		}
	}
	add(limits, func(r *PodContainerResources, v float64) { r.CPULimitCores = v }, func(r *PodContainerResources, v float64) { r.MemLimitBytes = v })
	add(requests, func(r *PodContainerResources, v float64) { r.CPURequestCores = v }, func(r *PodContainerResources, v float64) { r.MemRequestBytes = v })
	out := make([]PodContainerResources, 0, len(by))
	for _, r := range by {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Container < out[j].Container })
	return out
}

// PodResources — aralık sorguları birlikte (container CPU'su, belleği, limit, istek). Biri düşerse
// bayrağı kalkar, diğerleri döner; hepsi düşerse hata.
//
// "Hâlâ çalışıyor" geniş hız penceresinde CPU'dan okunamaz: rate(...[2h]) iki saat önce bitmiş container
// için de son kovada değer üretir. Orada pencere almayan bellek ölçümüne bakılır.
func (s *Service) PodResources(ctx context.Context, c ClusterConfig, namespace, pod string, from, to time.Time) (PodResources, error) {
	step := stepForWindow(from, to)
	queries := []string{
		podContainerCPUQuery(namespace, pod, podRateWindow(step)),
		podContainerResourceQuery(MetricContainerLimits, namespace, pod),
		podContainerResourceQuery(MetricContainerRequests, namespace, pod),
		podContainerMemQuery(namespace, pod),
	}
	var (
		wg   sync.WaitGroup
		res  = make([][]promSeries, len(queries))
		errs = make([]error, len(queries))
	)
	for i := range queries {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i], errs[i] = s.podChartRange(ctx, c, queries[i], from, to, step)
		}(i)
	}
	wg.Wait()
	if !slices.Contains(errs, nil) {
		return PodResources{}, errors.Join(errs...)
	}
	cpu, mem := containerSeries(res[0], step), containerSeries(res[3], step)
	live, liveErr := cpu, errs[0]
	if podRateWindowSec(step) > podRateWindowFloor {
		if liveErr = errs[3]; liveErr == nil { // okunamadıysa CPU serisi kalır: eksik limit notu kaybolmasın
			live = mem
		}
	}
	return PodResources{
		CPU: cpu, Mem: mem, MemFailed: errs[3] != nil, Containers: mergeContainerResources(res[1], res[2]), Running: runningContainers(live, to, step),
		CPUFailed: errs[0] != nil, LimitsFailed: errs[1] != nil, RequestsFailed: errs[2] != nil, RunningFailed: liveErr != nil,
	}, nil
}

// PodThrottle — container başına kısıtlama yüzdesi. Boş = CFS serisi yok (limitsiz container'da normal).
// İkinci dönüş koşan sorgunun metni (paylaşımlı querier'ın cluster etiketi dahil): sayfadaki kopyalanır
// PromQL grafiğin çizdiğiyle aynı kalır.
func (s *Service) PodThrottle(ctx context.Context, c ClusterConfig, namespace, pod string, from, to time.Time) ([]NamedSeries, string, error) {
	step := stepForWindow(from, to)
	q := podThrottleQuery(namespace, pod, step)
	res, err := s.podChartRange(ctx, c, q, from, to, step)
	q = c.EffectiveQuery(q)
	if err != nil {
		return nil, q, err
	}
	return containerSeries(res, step), q, nil
}
