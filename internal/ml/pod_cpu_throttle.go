package ml

// pod_cpu_throttle.go — uzun süren CPU throttle (operatör onaylı spec
// 2026-12-05). Dilim 1 yalnız sinyaldi; DİLİM 2 (operatör onayı 2026-12-18)
// Problem kipi: kip problem iken (varsayılan) kurala uyan iş yükü olayı
// bellek sızıntısıyla AYNI yoldan servis kapısına girer (isSvcDetector /
// svcSecondary; decideSvcShadow) — servisin tek ML Problem'ine üye olur,
// servis düzeyi (hata / gecikme) olayı varsa yalnız üye (neden, belirti
// değil; manşet ve öncelik onlardan), yoksa Problem'i tek başına açar. Kip
// signal iken olay yalnız sinyal (throttleSignalOnly: servis kapısı saymaz),
// ne olurdu kanıtta. Grup kuralı (groupExcluded) iki kipte de dışarıda.
// Yapı pod_mem_leak.go'nun aynısı (leakApplyMode / leakSignalOnly).
//
// KAYNAK: her etkin Remote Cluster (thanos.Service.WorkerQuery; cluster
// etiketi + NamespaceFilter kalkanı orada). cAdvisor CFS sayaçları
// thanos.MetricCPUCFSThrottledPeriods / MetricCPUCFSPeriods; etiketler
// namespace / pod / container, RealContainerMatcher (pod toplam satırı ve
// pause dışarıda) — bellek serileriyle aynı kural.
//
// KURAL (SAF, throttleRule): oran = kısılan / toplam periyot (rate 5m; kazıma aralığı 1 dk olsa da en az 4 örnek),
// container başına; pod değeri = dakika başına en kötü container. Son 30 bir
// dakikalık noktanın en az 25'inde ≥ %50. Periyodu olmayan dakika (container
// çalışmıyor; payda > 0 süzgeci) ihlal değildir.
//
// MALİYET (cluster × değerlendirme; değerlendirme EvalEveryMin'de bir, ara
// tiklerde süren olaylar bellekten): (1) TEK anlık ihlalci sorgusu — alt
// sorgu [30m:1m] ihlal dakikalarını sayar, Thanos yalnız ≥ 25 olan pod'ları
// döndürür, topk(tavan+1) ile sınırlı; (2) yalnız ihlalciler (≤ tavan) için
// TEK aralık sorgusu (3 sa, 1 dk adım, container başına oran) — kural Go'da
// yeniden sınanır, en kötü container, şimdiki oran, süre ve P2 kolu buradan.
// Cluster başına son tarih forClusters'ta; bir cluster'ın hatası ötekini
// durdurmaz.
//
// GRUPLAMA: pod → iş yükü → servis ENTITY canlı dizininden (oomWorkloadService;
// ad eşlemesi yok). Dizinde olmayan, iş yükü ya da servisi olmayan (altyapı)
// pod atlanır ve sayılır. İş yükü başına tek olay; öncü pod en çok ihlal
// dakikası olan.
//
// ÖNCELİK: chstore.CPUThrottlePriority (P3; ≥ %90 2 saat → P2; asla P1).
// Problem ölçüsü chstore.MLCPUThrottleMetric: Value = son 120 dakikada ≥ %90
// dakika (iş yükü podlarının en büyüğü; öncelik bundan yeniden kurulur),
// Threshold = 100 — oran şiddetle büyür (açık satır P3 → P2 tazelenir).
// 120 nokta 180 noktalık aralık okumasının içinde: ek sorgu yok.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const (
	detPodCPUThrottle = chstore.MLDetPodCPUThrottle
	// throttleMaxOffenders — cluster × değerlendirme başına okunan en çok ihlalci pod.
	throttleMaxOffenders = 200
	// throttleLookbackMin — aralık okumasının nokta sayısı (süre ve P2 kolu için ≥ 120).
	throttleLookbackMin = 180
	throttleStepSec     = 60
	// throttleRateWin — dakika noktasının hız penceresi (30 sn kazımada ≥ 2 örnek).
	throttleRateWin = "5m"
	// throttleGapMin — süre hesabında koşuyu kesmeyen en uzun ihlalsiz boşluk (30 − 25).
	throttleGapMin = chstore.CPUThrottleWindowMin - chstore.CPUThrottleMinMinutes
	// throttleMaxPodsEvidence — kanıtta listelenen en çok pod.
	throttleMaxPodsEvidence = 20
	// throttleMaxRun — koşu rejim sınırı (quality.regimeLimit): throttle saatlerce sürebilir.
	throttleMaxRun = 72 * time.Hour
)

// ── sorgular (SAF) ────────────────────────────────────────────────────────

// throttleRatioExpr — SAF: container başına oran; payda > 0 periyotsuz dakikayı düşürür.
func throttleRatioExpr(nsm, extra string) string {
	sel := "{" + thanos.RealContainerMatcher + nsm + extra + "}[" + throttleRateWin + "]"
	by := "sum by (namespace, pod, container) (rate("
	return by + thanos.MetricCPUCFSThrottledPeriods + sel + ")) / (" + by + thanos.MetricCPUCFSPeriods + sel + ")) > 0)"
}

// throttleOffendersExpr — SAF: son 30 dakikanın ≥ 25'inde pod oranı ≥ %50
// olan pod'lar (değer = ihlal dakikası), tavan + 1 (kesildiğini görmek için).
func throttleOffendersExpr(nsm string) string {
	return fmt.Sprintf("topk(%d, count_over_time((max by (namespace, pod) (%s) >= %s)[%dm:1m]) >= %d)",
		throttleMaxOffenders+1, throttleRatioExpr(nsm, ""), strconv.FormatFloat(chstore.CPUThrottleRatio, 'f', -1, 64),
		chstore.CPUThrottleWindowMin, chstore.CPUThrottleMinMinutes)
}

// throttleRangeExpr — SAF: ihlalcilerin container oranı (tam eşleşen ad listeleri).
func throttleRangeExpr(pods []leakKey, nsm string) string {
	var ns, ps []string
	for _, p := range pods {
		ns, ps = append(ns, p.NS), append(ps, p.Pod)
	}
	return throttleRatioExpr(nsm, `,namespace=~"`+leakRegex(ns, throttleMaxOffenders)+`",pod=~"`+leakRegex(ps, throttleMaxOffenders)+`"`)
}

// ── seri ve kural (SAF) ──────────────────────────────────────────────────

// throttleSeriesOf — SAF: aralık satırları → pod → container → dakika ızgarası
// (n = (end−start)/60 + 1; nokta yok = NaN).
func throttleSeriesOf(rows []ThanosRangeSeries, start, end int64) map[leakKey]map[string][]float64 {
	n := int((end-start)/throttleStepSec) + 1
	out := map[leakKey]map[string][]float64{}
	for _, r := range rows {
		k := leakKey{r.Labels["namespace"], r.Labels["pod"]}
		c := r.Labels["container"]
		if k.NS == "" || k.Pod == "" || c == "" || len(r.Points) == 0 {
			continue
		}
		if out[k] == nil {
			out[k] = map[string][]float64{}
		}
		g := out[k][c]
		if g == nil {
			g = make([]float64, n)
			for i := range g {
				g[i] = math.NaN()
			}
			out[k][c] = g
		}
		for _, p := range r.Points {
			i := int(math.Round(float64(p.Time/1e9-start) / throttleStepSec))
			if i >= 0 && i < n && !math.IsNaN(p.Value) && !math.IsInf(p.Value, 0) {
				g[i] = p.Value
			}
		}
	}
	return out
}

// throttlePodSeries — SAF: container oranları → pod (dakika başına en kötü
// container; hiçbirinde veri yoksa NaN) + en kötü container (son 30 noktada
// veri olan dakikaların ortalaması en yüksek; eşitlikte ad).
func throttlePodSeries(ctrs map[string][]float64, n int) ([]float64, string) {
	pod := make([]float64, n)
	for i := range pod {
		pod[i] = math.NaN()
	}
	worst, worstAvg := "", -1.0
	for name, vs := range ctrs {
		sum, cnt := 0.0, 0
		for i := 0; i < n && i < len(vs); i++ {
			v := vs[i]
			if math.IsNaN(v) {
				continue
			}
			if math.IsNaN(pod[i]) || v > pod[i] {
				pod[i] = v
			}
			if i >= n-chstore.CPUThrottleWindowMin {
				sum, cnt = sum+v, cnt+1
			}
		}
		if cnt == 0 {
			continue
		}
		if avg := sum / float64(cnt); avg > worstAvg || (avg == worstAvg && name < worst) {
			worst, worstAvg = name, avg
		}
	}
	return pod, worst
}

// throttleRule — SAF: son 30 noktada oran ≥ %50 olan dakika; ≥ 25 → eşleşir.
// NaN (periyot yok) ihlal değildir; 30'dan kısa seri yalnız var olanı sayar.
func throttleRule(pod []float64) (over int, ok bool) {
	for i := max(0, len(pod)-chstore.CPUThrottleWindowMin); i < len(pod); i++ {
		if pod[i] >= chstore.CPUThrottleRatio {
			over++
		}
	}
	return over, over >= chstore.CPUThrottleMinMinutes
}

// throttleHighMinutes — SAF: son 120 noktada oran ≥ %90 olan dakika (P2 kolu).
func throttleHighMinutes(pod []float64) int {
	n := 0
	for i := max(0, len(pod)-chstore.CPUThrottleHighWindowMin); i < len(pod); i++ {
		if pod[i] >= chstore.CPUThrottleHighRatio {
			n++
		}
	}
	return n
}

// throttleSince — SAF: süren koşunun ilk ihlal dakikası. Sondan geriye
// yürür; throttleGapMin'den uzun ihlalsiz boşluk koşuyu keser. atLeast:
// koşu pencerenin başına dayandı (gerçek başlangıç daha eski olabilir).
func throttleSince(pod []float64) (idx int, atLeast bool) {
	idx, gap := -1, 0
	for i := len(pod) - 1; i >= 0; i-- {
		if pod[i] >= chstore.CPUThrottleRatio {
			idx, gap = i, 0
			continue
		}
		if gap++; gap > throttleGapMin {
			break
		}
	}
	if idx < 0 {
		return len(pod), false
	}
	return idx, idx == 0
}

// lastValue — SAF: son veri olan nokta (yoksa NaN).
func lastValue(v []float64) float64 {
	for i := len(v) - 1; i >= 0; i-- {
		if !math.IsNaN(v[i]) {
			return v[i]
		}
	}
	return math.NaN()
}

// throttleVerdict — pod başına değerlendirme.
type throttleVerdict struct {
	leakKey
	OK           bool
	Over         int     // son 30 dakikada ≥ %50
	High         int     // son 120 dakikada ≥ %90
	RatioNow     float64 // pod oranı, son veri noktası (0–1)
	WorstCtr     string
	SinceMin     int
	SinceAtLeast bool
	SinceUnix    int64
}

// evalThrottlePod — SAF: container ızgaraları → karar. start pencere başı (unix sn), n nokta.
func evalThrottlePod(k leakKey, ctrs map[string][]float64, start int64, n int) throttleVerdict {
	v := throttleVerdict{leakKey: k}
	pod, worst := throttlePodSeries(ctrs, n)
	v.WorstCtr = worst
	v.Over, v.OK = throttleRule(pod)
	if !v.OK {
		return v
	}
	v.High = throttleHighMinutes(pod)
	v.RatioNow = lastValue(pod)
	idx, atLeast := throttleSince(pod)
	v.SinceMin, v.SinceAtLeast, v.SinceUnix = n-idx, atLeast, start+int64(idx)*throttleStepSec
	return v
}

// ── iş yükü (SAF) ────────────────────────────────────────────────────────

// throttleWorkload — iş yükü başına karar (öncü pod + sayım).
type throttleWorkload struct {
	ClusterID, ClusterName, WorkloadID, Kind, Namespace, Name, Service string
	Lead                                                               throttleVerdict
	All                                                                []throttleVerdict
	Pods                                                               int
	// Dilim 2 — kip: SignalMode iken Problem/Priority/Reason boş; ne olurdu
	// Would* alanlarında (her iki kipte dolu). leakWorkload ile aynı düzen.
	Problem                    bool
	Priority, Reason           string
	SignalMode                 bool
	WouldProblem               bool
	WouldPriority, WouldReason string
}

// throttleApplyMode — SAF: kurala uyan her iş yükü Problem olurdu (öncelik
// TEK TANIM chstore.CPUThrottlePriority); ne olurdu alanları her iki kipte,
// sinyal kipinde Problem kararı silinir. Sayımlar her iki kipte.
func throttleApplyMode(ws []throttleWorkload, problemMode bool) (wouldP3, wouldP2 int) {
	for i := range ws {
		w := &ws[i]
		w.Problem = true
		w.Priority, w.Reason, _ = chstore.CPUThrottlePriority(throttleHighMax(*w))
		w.WouldProblem, w.WouldPriority, w.WouldReason = w.Problem, w.Priority, w.Reason
		if w.Priority == "P2" {
			wouldP2++
		} else {
			wouldP3++
		}
		w.SignalMode = !problemMode
		if !problemMode {
			w.Problem, w.Priority, w.Reason = false, "", ""
		}
	}
	return wouldP3, wouldP2
}

// throttleHighMax — SAF: iş yükü podlarının en büyük ≥ %90 dakikası
// (öncelik bundan; öncü pod en çok ihlal dakikası olan, P2'yi kaçırabilir).
func throttleHighMax(w throttleWorkload) int {
	m := w.Lead.High
	for _, v := range w.All {
		m = max(m, v.High)
	}
	return m
}

// throttleStatusLine — SAF: sinyal kipinde durum satırı (kanıt statusLine);
// Problem olan olayda "".
func throttleStatusLine(w throttleWorkload) string {
	if w.SignalMode && w.WouldProblem {
		return "Sinyal kipinde: Problem açılmaz — Problem olurdu (" + w.WouldPriority + ": " + w.WouldReason + ")"
	}
	return ""
}

// throttleGroup — SAF: geçen pod'lar + canlı dizin → iş yükü kararları.
// skipped: dizinde olmayan / iş yükü ya da servisi çözülemeyen pod sayısı.
func throttleGroup(cid, cname string, ok []throttleVerdict, live []entity.LivePod) (out []throttleWorkload, skipped int) {
	byPod := make(map[leakKey]int, len(live))
	for i, p := range live {
		byPod[leakKey{p.Namespace, p.Name}] = i
	}
	by := map[string][]throttleVerdict{}
	for _, v := range ok {
		i, found := byPod[v.leakKey]
		if !found || !strings.HasPrefix(live[i].Workload, "wl:") {
			skipped++
			continue
		}
		by[live[i].Workload] = append(by[live[i].Workload], v)
	}
	for wl, vs := range by {
		var wpods []entity.LivePod
		for _, p := range live {
			if entity.SameWorkload(p.Workload, wl) {
				wpods = append(wpods, p)
			}
		}
		svc := oomWorkloadService(wpods)
		if svc == "" {
			skipped += len(vs)
			continue
		}
		sort.Slice(vs, func(i, j int) bool {
			a, b := vs[i], vs[j]
			if a.Over != b.Over {
				return a.Over > b.Over
			}
			if a.RatioNow != b.RatioNow {
				return a.RatioNow > b.RatioNow
			}
			return a.Pod < b.Pod
		})
		ref, _ := entity.ParseID(wl)
		out = append(out, throttleWorkload{ClusterID: cid, ClusterName: cname, WorkloadID: wl, Kind: ref.Kind, Namespace: ref.Namespace,
			Name: ref.Name, Service: svc, Lead: vs[0], All: vs, Pods: len(vs)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].WorkloadID < out[j].WorkloadID
	})
	return out, skipped
}

// throttleFacts — SAF: öncü pod → cümle gerçekleri.
func throttleFacts(w throttleWorkload) chstore.CPUThrottleFacts {
	l := w.Lead
	return chstore.CPUThrottleFacts{Pod: l.Pod, Container: l.WorstCtr, Service: w.Service, Namespace: l.NS, Cluster: w.ClusterName,
		RatioPct: l.RatioNow * 100, OverMin: l.Over, SinceMin: l.SinceMin, SinceAtLeast: l.SinceAtLeast}
}

// throttlePodEv — kanıttaki pod satırı.
type throttlePodEv struct {
	Namespace string  `json:"namespace"`
	Pod       string  `json:"pod"`
	Container string  `json:"container"`
	RatioPct  float64 `json:"ratioPct"`
	OverMin   int     `json:"overMin"`
	SinceMin  int     `json:"sinceMin"`
}

// throttleEvent — SAF: iş yükünün olayı (kip throttleApplyMode'dan). Taban = %50 eşik, gözlenen = şimdiki oran (%).
func throttleEvent(w throttleWorkload, c chstore.MLCPUThrottleSettings, cfg chstore.MLConfig, now time.Time) chstore.MLEvent {
	l := w.Lead
	f := throttleFacts(w)
	var pods []throttlePodEv
	for _, v := range w.All {
		if len(pods) >= throttleMaxPodsEvidence {
			break
		}
		pods = append(pods, throttlePodEv{Namespace: v.NS, Pod: v.Pod, Container: v.WorstCtr, RatioPct: math.Round(v.RatioNow*1000) / 10, OverMin: v.Over, SinceMin: v.SinceMin})
	}
	ev := map[string]any{"source": "cadvisor", "rule": "cpu_throttle", "cluster": w.ClusterID, "clusterName": w.ClusterName,
		"workload": w.WorkloadID, "workloadKind": w.Kind, "namespace": l.NS, "pod": l.Pod, "container": l.WorstCtr,
		"service": w.Service, "ratioPct": math.Round(l.RatioNow*1000) / 10, "overMin": l.Over, "windowMin": chstore.CPUThrottleWindowMin,
		"highMin": throttleHighMax(w), "sinceMin": l.SinceMin, "sinceAtLeast": l.SinceAtLeast, "since": l.SinceUnix, "pods": pods, "throttledPods": w.Pods,
		"problem": w.Problem, "priority": w.Priority, "priorityReason": w.Reason, "mode": c.ModeLabel(),
		"wouldProblem": w.WouldProblem, "wouldPriority": w.WouldPriority, "wouldPriorityReason": w.WouldReason, "statusLine": throttleStatusLine(w),
		"sentence": chstore.MLPodCPUThrottleSentence(f), "sentenceMsg": chstore.CPUThrottleMsg(f)}
	raw, _ := json.Marshal(ev)
	return chstore.MLEvent{
		ID: chstore.MLEventID(detPodCPUThrottle, w.Service, w.WorkloadID), Detector: detPodCPUThrottle, Signal: chstore.MLSignalMetric, Stage: chstore.MLStageShadow,
		Service: w.Service, Code: w.Name, Pod: l.Pod, StartedAt: l.SinceUnix * 1e9, LastSeen: now.UnixNano(), WindowSec: chstore.CPUThrottleWindowMin * 60,
		Baseline: chstore.CPUThrottleRatio * 100, Observed: math.Round(l.RatioNow*1000) / 10, Score: cfg.CriticalZ, Direction: "up", Evidence: string(raw),
	}
}

// throttleStats — değerlendirme başına öz rapor sayımları.
type throttleStats struct {
	Clusters, Failed, Offenders, Workloads, WouldP3, WouldP2, Skipped, Capped int
}

// throttleReportText — SAF: tik durumu satırı (signals[…].report) ve log
// gövdesi; "Problem olurdu" iki kipte de (leakReportText düzeni).
func throttleReportText(mode string, s throttleStats) string {
	return fmt.Sprintf("kip %s · cluster %d (hata %d) · ihlalci pod %d · iş yükü %d · Problem olurdu %d (P3 %d, P2 %d) · atlanan %d · tavan %d",
		mode, s.Clusters, s.Failed, s.Offenders, s.Workloads, s.WouldP3+s.WouldP2, s.WouldP3, s.WouldP2, s.Skipped, s.Capped)
}

// throttleEvidence — kanıt alanları (servis kapısı / cümle / neden-değil buradan okur).
type throttleEvidence struct {
	Problem       bool    `json:"problem"`
	Mode          string  `json:"mode"`
	WouldProblem  bool    `json:"wouldProblem"`
	WouldPriority string  `json:"wouldPriority"`
	Pod           string  `json:"pod"`
	Container     string  `json:"container"`
	Service       string  `json:"service"`
	Namespace     string  `json:"namespace"`
	ClusterName   string  `json:"clusterName"`
	RatioPct      float64 `json:"ratioPct"`
	OverMin       int     `json:"overMin"`
	HighMin       int     `json:"highMin"`
	SinceMin      int     `json:"sinceMin"`
	SinceAtLeast  bool    `json:"sinceAtLeast"`
}

func throttleEvidenceOf(e chstore.MLEvent) throttleEvidence {
	var ev throttleEvidence
	_ = json.Unmarshal([]byte(e.Evidence), &ev)
	return ev
}

// throttleSignalOnly — SAF: olay yalnız sinyal mi (servis kapısı saymaz).
// Dilim 1 kaydı (problem=false) da yalnız sinyal kalır.
func throttleSignalOnly(e chstore.MLEvent) bool {
	return e.Detector == detPodCPUThrottle && !throttleEvidenceOf(e).Problem
}

// throttleSentence — SAF: Problem cümlesi (tek tanım chstore.MLPodCPUThrottleSentence).
func throttleSentence(e chstore.MLEvent) string {
	ev := throttleEvidenceOf(e)
	return chstore.MLPodCPUThrottleSentence(chstore.CPUThrottleFacts{Pod: ev.Pod, Container: ev.Container, Service: ev.Service,
		Namespace: ev.Namespace, Cluster: ev.ClusterName, RatioPct: ev.RatioPct, OverMin: ev.OverMin, SinceMin: ev.SinceMin, SinceAtLeast: ev.SinceAtLeast})
}

// throttleValueThreshold — SAF: Problem Value = son 120 dakikada ≥ %90
// dakika, Threshold = chstore.CPUThrottleHighMinMinutes. Oran şiddetle
// büyür (≥ 1 ⇔ P2): manşet seçimi ve açık satır tazelemesi büyüyen oranı alır.
func throttleValueThreshold(e chstore.MLEvent) (float64, float64) {
	return float64(throttleEvidenceOf(e).HighMin), chstore.CPUThrottleHighMinMinutes
}

// ── dedektör ve tik ──────────────────────────────────────────────────────

type throttleActive struct {
	ev      chstore.MLEvent
	cluster string
}

// PodCPUThrottle — dedektör (adı metric_ önekli: tik ölçümünde metrik türü;
// olay dedektörü pod_cpu_throttle).
type PodCPUThrottle struct {
	th   ThanosQuerier
	live oomLive

	mu       sync.Mutex
	note     string
	report   string
	lastEval time.Time
	active   map[string]*throttleActive
}

// NewPodCPUThrottle — th nil (Remote Cluster yok) ya da live nil ise tik sessizdir.
func NewPodCPUThrottle(th ThanosQuerier, live *entity.LiveIndex) *PodCPUThrottle {
	d := &PodCPUThrottle{th: th}
	if live != nil {
		d.live = live
	}
	return d
}

func (d *PodCPUThrottle) Name() string { return "metric_pod_cpu_throttle" }

func (d *PodCPUThrottle) Enabled(cfg chstore.MLConfig) bool { return cfg.DetectorOn(detPodCPUThrottle) }

// Unmeasured — tik durumunda "ölçülemedi" notu.
func (d *PodCPUThrottle) Unmeasured() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.note == "" {
		return nil
	}
	return map[string]string{detPodCPUThrottle: d.note}
}

// Report — son değerlendirmenin öz raporu.
func (d *PodCPUThrottle) Report() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == "" {
		return nil
	}
	return map[string]string{detPodCPUThrottle: d.report}
}

func (d *PodCPUThrottle) emitActive(now time.Time) []chstore.MLEvent {
	ids := make([]string, 0, len(d.active))
	for id := range d.active {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]chstore.MLEvent, 0, len(ids))
	for _, id := range ids {
		ev := d.active[id].ev
		ev.LastSeen = now.UnixNano()
		out = append(out, ev)
	}
	return out
}

// throttleClusterRead — tek cluster'ın okuması (G/Ç).
type throttleClusterRead struct {
	c        ThanosCluster
	verdicts []throttleVerdict
	live     []entity.LivePod
	capped   bool
	err      error
}

func (d *PodCPUThrottle) Tick(ctx context.Context, _ Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	c := chstore.NormalizeMLCPUThrottle(cfg.CPUThrottle)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.th == nil || d.live == nil {
		d.note = "Remote Cluster ya da entity canlı dizini yok: CPU throttle ölçülmüyor"
		return nil, nil
	}
	rg, ok := d.th.(ThanosRanger)
	cls := d.th.Clusters()
	switch {
	case !ok:
		d.note = "Thanos aralık okuması yok: CPU throttle ölçülmüyor"
		return nil, nil
	case len(cls) == 0:
		d.note = "etkin Remote Cluster yok: CPU throttle ölçülmüyor"
		return nil, nil
	}
	if d.active == nil {
		d.active = map[string]*throttleActive{}
	}
	if !d.lastEval.IsZero() && now.Sub(d.lastEval) < time.Duration(c.EvalEveryMin)*time.Minute {
		return d.emitActive(now), nil // ara tik: süren olaylar
	}
	t0 := time.Now()
	d.lastEval = now
	end := now.Truncate(time.Minute)
	start := end.Add(-(throttleLookbackMin - 1) * time.Minute)
	var mu sync.Mutex
	var reads []throttleClusterRead
	forClusters(ctx, cls, func(cctx context.Context, cl ThanosCluster) {
		r := d.readCluster(cctx, rg, cl, start, end, now)
		mu.Lock()
		reads = append(reads, r)
		mu.Unlock()
	})
	sort.Slice(reads, func(i, j int) bool { return reads[i].c.ID < reads[j].c.ID })
	st := throttleStats{Clusters: len(cls)}
	var failed []string
	var out []chstore.MLEvent
	seen := map[string]bool{}
	for _, r := range reads {
		if r.err != nil {
			st.Failed++
			failed = append(failed, r.c.Name)
			for id, a := range d.active { // okunamadı ≠ düzeldi: süren olay kalır
				if a.cluster == r.c.ID {
					seen[id] = true
					ev := a.ev
					ev.LastSeen = now.UnixNano()
					out = append(out, ev)
				}
			}
			continue
		}
		if r.capped {
			st.Capped++
		}
		var okv []throttleVerdict
		for _, v := range r.verdicts {
			if v.OK {
				okv = append(okv, v)
			}
		}
		st.Offenders += len(okv)
		ws, skipped := throttleGroup(r.c.ID, r.c.Name, okv, r.live)
		st.Skipped += skipped
		p3, p2 := throttleApplyMode(ws, c.ProblemMode())
		st.WouldP3, st.WouldP2 = st.WouldP3+p3, st.WouldP2+p2
		for _, w := range ws {
			ev := throttleEvent(w, c, cfg, now)
			if a := d.active[ev.ID]; a != nil && a.ev.StartedAt < ev.StartedAt {
				ev.StartedAt = a.ev.StartedAt // koşu başı geriye kaymaz
			}
			d.active[ev.ID] = &throttleActive{ev: ev, cluster: r.c.ID}
			seen[ev.ID] = true
			st.Workloads++
			out = append(out, ev)
		}
	}
	for id := range d.active { // okundu ve ihlal yok → olay kesilir
		if !seen[id] {
			delete(d.active, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	sort.Strings(failed)
	var notes []string
	if len(failed) > 0 {
		notes = append(notes, "sorgu hatası: "+strings.Join(failed, ", "))
	}
	if st.Skipped > 0 {
		notes = append(notes, fmt.Sprintf("CPU throttle'lı %d pod iş yükü/servise çözülemedi (sahipsiz ya da altyapı)", st.Skipped))
	}
	if st.Capped > 0 {
		notes = append(notes, fmt.Sprintf("%d cluster'da ihlalci pod tavanı (%d) aşıldı", st.Capped, throttleMaxOffenders))
	}
	d.note = strings.Join(notes, "; ")
	d.report = throttleReportText(c.ModeLabel(), st)
	log.Printf("[ml] pod_cpu_throttle değerlendirme: %s · süre %d ms", d.report, time.Since(t0).Milliseconds())
	if len(failed) == len(cls) {
		return out, fmt.Errorf("pod_cpu_throttle: tüm cluster sorguları başarısız (%s)", strings.Join(failed, ", "))
	}
	return out, nil
}

// readCluster — tek cluster: ihlalci sorgusu + (varsa) tek aralık sorgusu + canlı dizin.
func (d *PodCPUThrottle) readCluster(ctx context.Context, rg ThanosRanger, cl ThanosCluster, start, end, now time.Time) throttleClusterRead {
	r := throttleClusterRead{c: cl}
	nsm := thanos.NamespaceMatcher(cl.NamespaceFilter)
	s, err := d.th.Instant(ctx, cl.ID, throttleOffendersExpr(nsm), now)
	if err != nil {
		r.err = err
		return r
	}
	sort.Slice(s, func(i, j int) bool {
		if s[i].Value != s[j].Value {
			return s[i].Value > s[j].Value
		}
		return s[i].Labels["namespace"]+"/"+s[i].Labels["pod"] < s[j].Labels["namespace"]+"/"+s[j].Labels["pod"]
	})
	keys := map[leakKey]bool{}
	var cand []leakKey
	for _, x := range s {
		k := leakKey{x.Labels["namespace"], x.Labels["pod"]}
		if k.NS == "" || k.Pod == "" || keys[k] {
			continue
		}
		if len(cand) >= throttleMaxOffenders {
			r.capped = true
			break
		}
		keys[k] = true
		cand = append(cand, k)
	}
	if r.capped {
		log.Printf("[ml] pod_cpu_throttle: cluster %s ihlalci pod tavanı %d aşıldı; en çok ihlal dakikası olanlar okunuyor", cl.Name, throttleMaxOffenders)
	}
	if len(cand) == 0 {
		return r
	}
	rows, err := rg.Range(ctx, cl.ID, throttleRangeExpr(cand, nsm), start, end, throttleStepSec*time.Second)
	if err != nil {
		r.err = err
		return r
	}
	series := throttleSeriesOf(rows, start.Unix(), end.Unix())
	n := throttleLookbackMin
	for _, k := range cand {
		r.verdicts = append(r.verdicts, evalThrottlePod(k, series[k], start.Unix(), n))
	}
	if v, ok := d.live.View(ctx, cl.ID); ok && v != nil {
		r.live = v.Pods
	}
	return r
}
