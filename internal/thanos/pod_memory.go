package thanos

// pod_memory.go — pod sayfasının bellek cümlesi, konteyner belleği, öteki
// pod'ların ortalaması ve ağ çizgisi. Her biri tek aralık sorgusu, tek pod (ya
// da tek iş yükü); biri düşerse yalnız kendi alanı boş kalır.
//
// Cümlenin penceresi SABİT 6 saattir, sayfanın aralığı değildir: 15 dakikalık
// pencerede 30 dakikalık testere dişinin yarısı "artıyor" görünüyordu.

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/cilcenk/coremetry/internal/trend"
)

const (
	PodMemoryWindow   = 6 * time.Hour
	podMemoryStepSec  = 60
	podMemoryTrendSec = 300 // artış kuralı dedektörle aynı adımda (5 dk)
	podMemoryMaxGap   = 600 // bu kadar süre örnek yoksa cümle susar
	// podMemoryMinCycles — "inip çıkıyor" için en az tam tur.
	podMemoryMinCycles = 3
	// Salınım belleğin %15'inden ve 50 MiB'dan küçükse söylenmeye değmez.
	podMemorySwingPct = 0.15
	podMemorySwingB   = 50 << 20
	// podMemoryMaxDrift — dipler salınımın bu payından çok yükseldiyse "birikme yok" denmez.
	podMemoryMaxDrift = 0.15
)

// PodMemoryTrend.Kind.
const (
	PodMemoryGrowing = "growing"
	PodMemoryCycling = "cycling"
	PodMemorySteady  = "steady"  // bakıldı, yerinde duruyor
	PodMemoryChanged = "changed" // belirgin değişti ama ne düzenli artış ne inip çıkma
	PodMemoryUnknown = "unknown" // söylenemez; Reason neden
)

// PodMemoryTrend — sabit son 6 saatin sonucu.
type PodMemoryTrend struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason,omitempty"` // restart | young | gone | gap | rising-floor
	// WindowSec — bakılan süre; metin bunu yazar.
	WindowSec int     `json:"windowSec"`
	FromBytes float64 `json:"fromBytes,omitempty"`
	ToBytes   float64 `json:"toBytes,omitempty"`
	LowBytes  float64 `json:"lowBytes,omitempty"`
	HighBytes float64 `json:"highBytes,omitempty"`
	PeriodSec int     `json:"periodSec,omitempty"` // 0 = düzensiz
	// LimitBytes — pod toplam sınırı; her konteynerde tanımlı değilse 0.
	LimitBytes float64 `json:"limitBytes,omitempty"`
	// Bu hızla sınıra kalan süre; sınırı en erken dolan konteynere göre.
	EtaHours      *float64 `json:"etaHours,omitempty"`
	EtaContainer  string   `json:"etaContainer,omitempty"` // boş = pod toplamı
	EtaLimitBytes float64  `json:"etaLimitBytes,omitempty"`
}

func podMemoryTrendQuery(namespace, pod string) string {
	sel := podChartSelector(namespace, pod)
	arm := func(expr, w string) string {
		return `label_replace(max by (container) (` + expr + `), "w", "` + w + `", "", "")`
	}
	return `label_replace(` + podContainerMemQuery(namespace, pod) + `, "w", "mem", "", "") or ` +
		arm(MetricContainerLimits+`{resource="memory",`+sel+"}", "lim") + " or " +
		arm(MetricContainerRestarts+`{container!="",`+sel+"}", "rst")
}

type memSample struct {
	t int64
	v float64
}

type podMemoryContainer struct {
	name  string
	mem   []memSample
	limit float64
}

// PodMemoryTrend — tek aralık sorgusu: bellek, sınır, yeniden başlama.
func (s *Service) PodMemoryTrend(ctx context.Context, c ClusterConfig, namespace, pod string, now time.Time, lim trend.LeakLimits) (PodMemoryTrend, error) {
	end := now.Truncate(podMemoryStepSec * time.Second)
	start := end.Add(-PodMemoryWindow)
	res, err := s.podChartRange(ctx, c, podMemoryTrendQuery(namespace, pod), start, end, podMemoryStepSec)
	if err != nil {
		return PodMemoryTrend{}, err
	}
	ctrs, restarted := foldPodMemory(res)
	return evalPodMemory(ctrs, restarted, start.Unix(), end.Unix(), lim), nil
}

// foldPodMemory — SAF: sorgunun üç kolu → konteynerler.
func foldPodMemory(in []promSeries) (out []podMemoryContainer, restarted bool) {
	by := map[string]*podMemoryContainer{}
	for _, ser := range in {
		name := ser.Metric["container"]
		pts := make([]memSample, 0, len(ser.Values))
		for _, pair := range ser.Values {
			if v, ts, ok := samplePair(pair); ok {
				pts = append(pts, memSample{ts, v})
			}
		}
		if name == "" || len(pts) == 0 {
			continue
		}
		c := by[name]
		if c == nil {
			c = &podMemoryContainer{name: name}
			by[name] = c
		}
		switch ser.Metric["w"] {
		case "mem":
			c.mem = pts
		case "lim":
			c.limit = pts[len(pts)-1].v
		case "rst":
			for _, p := range pts {
				restarted = restarted || p.v != pts[0].v
			}
		}
	}
	for _, c := range by {
		if len(c.mem) > 0 {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, restarted
}

// podMemoryTotal — SAF: konteyner toplamı. Bir konteynerin örneği eksik olan an
// atılır: yarım toplam düşüş gibi görünürdü.
func podMemoryTotal(ctrs []podMemoryContainer) []memSample {
	sum, n := map[int64]float64{}, map[int64]int{}
	most := 0
	for _, c := range ctrs {
		for _, p := range c.mem {
			sum[p.t] += p.v
			n[p.t]++
			most = max(most, n[p.t])
		}
	}
	out := make([]memSample, 0, len(sum))
	for t, v := range sum {
		if n[t] == most {
			out = append(out, memSample{t, v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].t < out[j].t })
	return out
}

// hoursOf — SAF: saat ekseninde seri; every > 0 ise yalnız o adımın anları.
func hoursOf(in []memSample, start, every int64) (xs, ys []float64) {
	for _, p := range in {
		if every > 0 && (p.t-start)%every != 0 {
			continue
		}
		xs, ys = append(xs, float64(p.t-start)/3600), append(ys, p.v)
	}
	return xs, ys
}

// evalPodMemory — SAF: bellek cümlesinin kararı.
func evalPodMemory(ctrs []podMemoryContainer, restarted bool, start, end int64, lim trend.LeakLimits) PodMemoryTrend {
	out := PodMemoryTrend{Kind: PodMemoryUnknown, WindowSec: int(end - start)}
	total := podMemoryTotal(ctrs)
	limits := 0
	for _, c := range ctrs {
		if c.limit > 0 {
			limits++
			out.LimitBytes += c.limit
		}
	}
	if limits < len(ctrs) {
		out.LimitBytes = 0
	}
	switch {
	case restarted:
		out.Reason = "restart"
	case len(total) == 0 || total[len(total)-1].t < end-podMemoryMaxGap:
		out.Reason = "gone"
	case total[0].t > start+podMemoryTrendSec:
		out.Reason = "young"
	case hasGap(total):
		out.Reason = "gap"
	}
	if out.Reason != "" {
		return out
	}
	expected := int((end-start)/podMemoryTrendSec) + 1
	gx, gy := hoursOf(total, start, podMemoryTrendSec)
	st := trend.Steady(gx, gy, expected, lim.Rule())
	if st.Reason == trend.ReasonCoverage {
		out.Reason = "gap"
		return out
	}
	out.FromBytes, out.ToBytes = total[0].v, total[len(total)-1].v
	if st.OK && lim.Grown(out.FromBytes, out.ToBytes) {
		out.Kind = PodMemoryGrowing
		out.setETA(ctrs, st.Slope, start, expected, lim)
		return out
	}
	xs, ys := hoursOf(total, start, 0)
	lo, hi := ys[0], ys[0]
	for _, v := range ys {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	out.Kind, out.LowBytes, out.HighBytes = PodMemorySteady, lo, hi
	if hi-lo < math.Max(podMemorySwingB, podMemorySwingPct*hi) {
		// Küçük ama düzenli tırmanış "artmıyor" değildir.
		if st.OK && out.ToBytes-out.FromBytes >= podMemorySwingB {
			out.Kind = PodMemoryChanged
		}
		return out
	}
	out.Kind = PodMemoryChanged
	cy := trend.Cycles(xs, ys)
	switch {
	case cy.Full < podMemoryMinCycles:
	case cy.LowDrift > podMemoryMaxDrift:
		// İnip çıkıyor ama dipler yükseliyor: ne "artıyor" ne "birikme yok".
		out.Kind, out.Reason = PodMemoryUnknown, "rising-floor"
	default:
		out.Kind, out.LowBytes = PodMemoryCycling, cy.Low
		out.PeriodSec = int(math.Round(cy.Period * 3600))
	}
	return out
}

func hasGap(in []memSample) bool {
	for i := 1; i < len(in); i++ {
		if in[i].t-in[i-1].t > podMemoryMaxGap {
			return true
		}
	}
	return false
}

// setETA — sınırı en erken dolan ve kendisi de düzenli artan konteyner; öylesi
// yoksa pod toplamı (dedektörle aynı).
func (o *PodMemoryTrend) setETA(ctrs []podMemoryContainer, slope float64, start int64, expected int, lim trend.LeakLimits) {
	set := func(name string, limit, now, slope float64) {
		eta := math.Max(0, (limit-now)/slope)
		if o.EtaHours == nil || eta < *o.EtaHours {
			o.EtaHours, o.EtaContainer, o.EtaLimitBytes = &eta, name, limit
		}
	}
	for _, c := range ctrs {
		if c.limit <= 0 || len(ctrs) == 1 {
			continue
		}
		xs, ys := hoursOf(c.mem, start, podMemoryTrendSec)
		if st := trend.Steady(xs, ys, expected, lim.Rule()); st.OK {
			set(c.name, c.limit, c.mem[len(c.mem)-1].v, st.Slope)
		}
	}
	if o.EtaHours == nil && o.LimitBytes > 0 && slope > 0 {
		set("", o.LimitBytes, o.ToBytes, slope)
	}
}

// PodsMemory — öteki pod'ların bellek ortalaması ve her andaki sayıları.
type PodsMemory struct {
	Avg   []ValuePoint
	Count int // son andaki pod sayısı
	// Truncated — ad listesi sorguya sığmadı; ortalama pod'ların bir kısmından.
	Truncated bool
}

func podsMemoryQuery(namespace, podRe string) string {
	per := fmt.Sprintf(`sum by (pod) (%s{%s,namespace="%s",pod=~"%s"})`,
		MetricMemWorkingSet, RealContainerMatcher, escapeLabelValue(namespace), escapeLabelValue(podRe))
	return `label_replace(avg(` + per + `), "w", "avg", "", "") or label_replace(count(` + per + `), "w", "n", "", "")`
}

// PodsMemoryAvg — tek iş yükünün verilen pod'ları, tek sorgu.
func (s *Service) PodsMemoryAvg(ctx context.Context, c ClusterConfig, namespace string, pods []string, from, to time.Time) (PodsMemory, error) {
	re, truncated := PodNamesRegex(pods)
	if re == "" {
		return PodsMemory{}, nil
	}
	step := stepForWindow(from, to)
	res, err := s.podChartRange(ctx, c, podsMemoryQuery(namespace, re), from, to, step)
	if err != nil {
		return PodsMemory{}, err
	}
	out := PodsMemory{Truncated: truncated}
	for _, ser := range res {
		if ser.Metric["w"] == "n" {
			if v, _, ok := lastSample(ser); ok {
				out.Count = int(v)
			}
			continue
		}
		out.Avg = seriesPoints(ser, step)
	}
	return out, nil
}

func seriesPoints(ser promSeries, step int) []ValuePoint {
	out := make([]ValuePoint, 0, len(ser.Values))
	for _, pair := range ser.Values {
		if v, ts, ok := samplePair(pair); ok {
			out = append(out, ValuePoint{Bucket: ts - ts%int64(step), Value: v})
		}
	}
	return out
}

func podNetworkQuery(namespace, pod, win string) string {
	arm := func(metric, dir string) string {
		return `label_replace(sum(rate(` + metric + `{` + podChartSelector(namespace, pod) + `}[` + win + `])), "dir", "` + dir + `", "", "")`
	}
	return arm("container_network_receive_bytes_total", "in") + " or " + arm("container_network_transmit_bytes_total", "out")
}

// PodNetwork — podun gelen ("in") ve giden ("out") baytı, saniyede. Boş = toplanmıyor.
func (s *Service) PodNetwork(ctx context.Context, c ClusterConfig, namespace, pod string, from, to time.Time) ([]NamedSeries, error) {
	step := stepForWindow(from, to)
	res, err := s.podChartRange(ctx, c, podNetworkQuery(namespace, pod, podRateWindow(step)), from, to, step)
	if err != nil {
		return nil, err
	}
	out := []NamedSeries{}
	for _, ser := range res {
		if pts := seriesPoints(ser, step); len(pts) > 0 {
			out = append(out, NamedSeries{Name: ser.Metric["dir"], Points: pts})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
