package ml

// pod_mem_leak.go — v0.10.2515 (operatör 2026-11-30: "memory leak olan pod
// olursa onu da tespit et — düzenli memory'si artan. Sadece OOM killed gibi
// düşünme."). pod_oom kill'den SONRA açar; bu dedektör ÖNCESİNİ görür: belleği
// düzenli artan pod. Yapı pod_oom.go'nun aynısı.
//
// KAYNAK: her etkin Remote Cluster (thanos.Service.WorkerQuery; cluster
// etiketi + NamespaceFilter kalkanı orada). Seri adları tek yerden
// (thanos.MetricMemWorkingSet / MetricContainerRestarts / MetricContainerLimits
// / MetricPodStartTime / RealContainerMatcher: pause ve pod toplam satırı yok).
//
// MALİYET (cluster × değerlendirme; değerlendirme EvalEveryMin'de bir, ara
// tiklerde son sonuç bellekten): (1) TEK anlık ön süzgeç, topk(200) — şimdi
// L önceye göre ≥ %20 VE ≥ 100 MiB büyümüş, L içinde restart yok, L + 30 dk
// önce başlamış pod'lar; (2) yalnız adaylar (≤ 200, + süren koşuların
// pod'ları) için TEK aralık sorgusu (L, 5 dk adım; bellek + limit + restart
// kolları). Pod başına sorgu yok.
//
// KARAR (SAF, trend.Steady): eğim > 0 ve R² ≥ 0.85; üçte bir medyanları
// artan ve son üçte bir hâlâ yükseliyor; tek basamak büyümenin yarısını
// aşmıyor; beklenen noktaların ≥ %80'i var. Yeni koşu için pod art arda 2
// değerlendirmede geçmeli (sürdürme).
//
// GRUPLAMA: pod → iş yükü → servis ENTITY canlı dizininden (oomGroup ile aynı
// kural; ad eşlemesi yok). Çözülemeyen pod "ölçülemedi" notunda sayılır. İş
// yükü başına tek olay.
//
// PROBLEM mi SİNYAL mi (chstore.MemLeakIsProblem): limit var VE (limite ≤ 24
// sa YA DA limitin ≥ %80'i dolu). Limit yok / limit uzak → yalnız sinyal
// (kanıtta problem=false + neden; servis kapısı ve grup kuralı saymaz).
// Tavan: cluster başına değerlendirmede en çok 10 iş yükü Problem (limite en
// kısa süre önce); kalanı "tavan" notlu sinyal. Koşu boyunca Problem kalır.
//
// KİP (v0.10.2517, operatör kararı 2026-11-30: önce sinyal): ml.memLeak.mode
// signal (varsayılan, alan yok = signal) → her iş yükü yalnız sinyal
// (problem=false): servis kapısı, grup, öncelik ve bildirim yolu YOK; ne
// olurdu (Problem olurdu Pn: gerekçe / sinyal kalırdı: neden) kanıtta ve
// kayıt durum satırında. problem → aşağıdaki kural aynen (v0.10.2516).
//
// ÖNCELİK: chstore.MemLeakPriority (P3; ≤ 2 sa ya da ≥ %90 → P2; asla P1).
// Problem: servis düzeyi üye (svc_shadow.go isSvcDetector / svcSecondary),
// Metric mem_leak, Value = limitin dolu yüzdesi, Threshold = limite kalan saat.
//
// KAPANIŞ: pod restart etti (bellek düştü) ya da gitti → olay o değerlendirmede
// kesilir; eğilim düzleşti → episodeCloseMisses değerlendirme son hal
// sunulur, sonra kesilir. Kaydedici koşuyu episodeCloseMisses tik sonra kapatır.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/thanos"
	"github.com/cilcenk/coremetry/internal/trend"
)

const (
	detPodMemLeak = chstore.MLDetPodMemLeak
	// leakMaxCandidates — ön süzgecin topk tavanı = aralık sorgusunun pod tavanı.
	leakMaxCandidates = 200
	// leakMaxProblems — cluster × değerlendirme başına en çok Problem iş yükü.
	leakMaxProblems = 10
	leakStepSec     = 300
	leakWarmup      = 30 * time.Minute
	leakSustain     = 2
	// leakMaxPodsEvidence — kanıtta listelenen en çok pod.
	leakMaxPodsEvidence = 20
	// leakMaxRun — koşu rejim sınırı (quality.regimeLimit): sızıntı saatlerce sürer.
	leakMaxRun = 72 * time.Hour
	leakMiB    = 1 << 20
)

// leakRule — trend.Steady eşikleri (R² ayardan).
func leakRule(c chstore.MLMemLeakSettings) trend.SteadyRule {
	return trend.SteadyRule{MinR2: c.MinR2, MinCoverage: 0.8, MaxStepFrac: 0.5, MinLastThirdFrac: 0.2}
}

// ── sorgular (SAF) ────────────────────────────────────────────────────────

func leakMemSel(nsm, extra string) string {
	return thanos.MetricMemWorkingSet + "{" + thanos.RealContainerMatcher + nsm + extra + "}"
}

// leakPrefilterExpr — SAF: tek anlık aday sorgusu (değer = büyüme, bayt).
func leakPrefilterExpr(c chstore.MLMemLeakSettings, nsm string) string {
	l := strconv.Itoa(c.LookbackHours) + "h"
	mem := leakMemSel(nsm, "")
	now := "sum by (namespace, pod) (" + mem + ")"
	ago := "sum by (namespace, pod) (" + mem + " offset " + l + ")"
	rst := thanos.MetricContainerRestarts + `{container!=""` + nsm + "}"
	start := thanos.MetricPodStartTime + `{pod!=""` + nsm + "}"
	minAge := c.LookbackHours*3600 + int(leakWarmup.Seconds())
	return fmt.Sprintf("topk(%d, (%s - %s) >= %d", leakMaxCandidates, now, ago, int64(c.MinGrowthMiB*leakMiB)) +
		fmt.Sprintf(" and on (namespace, pod) (%s >= %s * %s)", now, strconv.FormatFloat(1+c.MinGrowthPct/100, 'f', -1, 64), ago) +
		" and on (namespace, pod) ((sum by (namespace, pod) (" + rst + ") - sum by (namespace, pod) (" + rst + " offset " + l + ")) == 0)" +
		fmt.Sprintf(" and on (namespace, pod) ((time() - max by (namespace, pod) (%s)) >= %d))", start, minAge)
}

// leakRegex — SAF: tam eşleşen ad listesi (sıralı, tekil, ≤ n).
func leakRegex(names []string, n int) string {
	set := map[string]bool{}
	for _, s := range names {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, regexp.QuoteMeta(s))
	}
	sort.Strings(out)
	if len(out) > n {
		out = out[:n]
	}
	return promStr(strings.Join(out, "|"))
}

// leakRangeExpr — SAF: adayların aralık sorgusu (container başına; kol `w`:
// mem | lim | rst). Pod ve namespace adları tam eşleşmeli regex.
func leakRangeExpr(pods []leakKey, nsm string) string {
	var ns, ps []string
	for _, p := range pods {
		ns, ps = append(ns, p.NS), append(ps, p.Pod)
	}
	extra := `,namespace=~"` + leakRegex(ns, leakMaxCandidates) + `",pod=~"` + leakRegex(ps, leakMaxCandidates) + `"`
	by := "sum by (namespace, pod, container) ("
	arm := func(expr, w string) string { return `label_replace(` + by + expr + `), "w", "` + w + `", "", "")` }
	return arm(leakMemSel(nsm, extra), "mem") + " or " +
		arm(thanos.MetricContainerLimits+`{resource="memory"`+nsm+extra+"}", "lim") + " or " +
		arm(thanos.MetricContainerRestarts+`{container!=""`+nsm+extra+"}", "rst")
}

// leakPodSeriesExpr — SAF: kayda yazılan tek pod'un bellek serisi.
func leakPodSeriesExpr(ns, pod, nsm string) string {
	return "sum(" + leakMemSel(nsm, `,namespace="`+promStr(ns)+`",pod="`+promStr(pod)+`"`) + ")"
}

// ── seri ve pod kararı (SAF) ─────────────────────────────────────────────

type leakKey struct{ NS, Pod string }

// leakSeries — bir pod'un aralık okuması.
type leakSeries struct {
	leakKey
	T         []int64   // unix sn, artan
	V         []float64 // container toplamı (bayt)
	CtrGrowth map[string]float64
	LimitB    float64 // 0 = limit yok (her container'ın limiti yoksa)
	Restarted bool
}

// leakSeriesOf — SAF: aralık satırları → pod serileri.
func leakSeriesOf(rows []ThanosRangeSeries) map[leakKey]*leakSeries {
	type ctr struct {
		mem    []chstore.SpanMetricPoint
		lim    float64
		hasLim bool
	}
	pods := map[leakKey]map[string]*ctr{}
	rst := map[leakKey]bool{}
	for _, r := range rows {
		k := leakKey{r.Labels["namespace"], r.Labels["pod"]}
		if k.NS == "" || k.Pod == "" || len(r.Points) == 0 {
			continue
		}
		name := r.Labels["container"]
		if pods[k] == nil {
			pods[k] = map[string]*ctr{}
		}
		c := pods[k][name]
		if c == nil {
			c = &ctr{}
			pods[k][name] = c
		}
		switch r.Labels["w"] {
		case "mem":
			c.mem = r.Points
		case "lim":
			c.lim, c.hasLim = r.Points[len(r.Points)-1].Value, true
		case "rst":
			lo, hi := r.Points[0].Value, r.Points[0].Value
			for _, p := range r.Points {
				lo, hi = math.Min(lo, p.Value), math.Max(hi, p.Value)
			}
			if hi > lo {
				rst[k] = true
			}
		}
	}
	out := map[leakKey]*leakSeries{}
	for k, cs := range pods {
		sum := map[int64]float64{}
		s := &leakSeries{leakKey: k, CtrGrowth: map[string]float64{}, Restarted: rst[k]}
		limOK, lim, memCtrs := true, 0.0, 0
		for name, c := range cs {
			if len(c.mem) == 0 {
				continue
			}
			memCtrs++
			for _, p := range c.mem {
				sum[p.Time/1e9] += p.Value
			}
			s.CtrGrowth[name] = c.mem[len(c.mem)-1].Value - c.mem[0].Value
			if !c.hasLim || c.lim <= 0 {
				limOK = false
			}
			lim += c.lim
		}
		if memCtrs == 0 {
			if s.Restarted {
				out[k] = s
			}
			continue
		}
		if limOK {
			s.LimitB = lim
		}
		for t := range sum {
			s.T = append(s.T, t)
		}
		sort.Slice(s.T, func(i, j int) bool { return s.T[i] < s.T[j] })
		for _, t := range s.T {
			s.V = append(s.V, sum[t])
		}
		out[k] = s
	}
	return out
}

// Pod kararı nedenleri (trend.Reason* dışında).
const (
	leakReasonRestart = "restart"
	leakReasonGone    = "gone"
	leakReasonYoung   = "young"
	leakReasonGrowth  = "growth"
)

// leakVerdict — pod başına değerlendirme.
type leakVerdict struct {
	leakKey
	OK                  bool
	Reason              string
	FromB, ToB          float64
	SlopeBPerH, R2      float64
	FitEndB             float64
	LimitB, ETAH, Used  float64
	TopCtr              string
	TopCtrB             float64
	T                   []int64
	V                   []float64
	SlopeH, IcptH       float64 // uyum (x saat, pencere başından)
	WindowStart, Window int64   // unix sn
}

// evalLeakPod — SAF: pod serisi → karar. start/end pencere (unix sn).
func evalLeakPod(s *leakSeries, c chstore.MLMemLeakSettings, start, end int64) leakVerdict {
	v := leakVerdict{WindowStart: start, Window: end - start}
	if s == nil {
		v.Reason = leakReasonGone
		return v
	}
	v.leakKey, v.LimitB, v.T, v.V = s.leakKey, s.LimitB, s.T, s.V
	for name, g := range s.CtrGrowth {
		if v.TopCtr == "" || g > v.TopCtrB || (g == v.TopCtrB && name < v.TopCtr) {
			v.TopCtr, v.TopCtrB = name, g
		}
	}
	switch {
	case s.Restarted:
		v.Reason = leakReasonRestart
		return v
	case len(s.T) == 0 || s.T[len(s.T)-1] < end-2*leakStepSec:
		v.Reason = leakReasonGone
		return v
	case s.T[0] > start+leakStepSec:
		v.Reason = leakReasonYoung
		return v
	}
	v.FromB, v.ToB = s.V[0], s.V[len(s.V)-1]
	xs := make([]float64, len(s.T))
	for i, t := range s.T {
		xs[i] = float64(t-start) / 3600
	}
	expected := int((end-start)/leakStepSec) + 1
	st := trend.Steady(xs, s.V, expected, leakRule(c))
	v.SlopeBPerH, v.R2, v.SlopeH, v.IcptH = st.Slope, st.R2, st.Slope, st.Icpt
	v.FitEndB = st.Slope*float64(end-start)/3600 + st.Icpt
	if !st.OK {
		v.Reason = st.Reason
		return v
	}
	if g := v.ToB - v.FromB; g < c.MinGrowthMiB*leakMiB || v.ToB < v.FromB*(1+c.MinGrowthPct/100) {
		v.Reason = leakReasonGrowth
		return v
	}
	if v.LimitB > 0 {
		v.Used = v.ToB / v.LimitB * 100
		v.ETAH = math.Max(0, (v.LimitB-v.ToB)/v.SlopeBPerH)
	}
	v.OK = true
	return v
}

// ── iş yükü kararı (SAF) ─────────────────────────────────────────────────

// leakPod — kanıttaki pod satırı.
type leakPod struct {
	Namespace  string  `json:"namespace"`
	Pod        string  `json:"pod"`
	FromB      float64 `json:"fromB"`
	ToB        float64 `json:"toB"`
	SlopeBPerH float64 `json:"slopeBPerH"`
	R2         float64 `json:"r2"`
	LimitB     float64 `json:"limitB,omitempty"`
	UsedPct    float64 `json:"usedPct,omitempty"`
	ETAH       float64 `json:"etaH,omitempty"`
	TopCtr     string  `json:"topContainer,omitempty"`
	TopCtrB    float64 `json:"topContainerGrowthB,omitempty"`
}

// leakWorkload — iş yükü başına değerlendirme kararı.
type leakWorkload struct {
	ClusterID, ClusterName, WorkloadID, Kind, Namespace, Name, Service string
	Lead                                                               leakVerdict
	Pods                                                               []leakPod
	LeakPods, TotalPods                                                int
	Problem                                                            bool
	SignalReason                                                       string
	Priority, Reason                                                   string
	// v0.10.2517 — kip: SignalMode iken Problem/Priority/Reason boş; ne
	// olurdu Would* alanlarında (her iki kipte dolu).
	SignalMode                 bool
	WouldProblem               bool
	WouldPriority, WouldReason string
}

// leakStats — değerlendirme başına öz rapor sayımları.
type leakStats struct {
	Qualified, WouldP3, WouldP2, Capped int
}

// leakApplyMode — SAF: ne olurdu alanlarını doldurur; sinyal kipinde Problem
// kararını siler (yalnız sinyal). Sayımlar her iki kipte.
func leakApplyMode(ws []leakWorkload, problemMode bool) leakStats {
	var st leakStats
	for i := range ws {
		w := &ws[i]
		st.Qualified++
		w.WouldProblem, w.WouldPriority, w.WouldReason = w.Problem, w.Priority, w.Reason
		switch {
		case w.Problem && w.Priority == "P2":
			st.WouldP2++
		case w.Problem:
			st.WouldP3++
		}
		if !problemMode {
			w.SignalMode, w.Problem, w.Priority, w.Reason = true, false, "", ""
		}
	}
	return st
}

// leakSignalWhy — sinyal nedeninin düz metni.
var leakSignalWhy = map[string]string{leakSigNoLimit: "bellek limiti tanımlı değil", leakSigFar: "limit uzak (limite kalan süre ufkun ötesinde, doluluk düşük)",
	leakSigCap: "tavan: bu değerlendirmede cluster'ın Problem kotası doldu"}

// leakStatusLine — SAF: Sinyaller / olay sayfasındaki durum satırı. Problem
// olan olayda "".
func leakStatusLine(w leakWorkload) string {
	switch {
	case w.SignalMode && w.WouldProblem:
		return "Sinyal kipinde: Problem açılmaz — Problem olurdu (" + w.WouldPriority + ": " + w.WouldReason + ")"
	case w.SignalMode:
		return "Sinyal kipinde: Problem açılmaz — sinyal kalırdı (" + w.SignalReason + ": " + leakSignalWhy[w.SignalReason] + ")"
	case !w.Problem:
		return "Problem değil, yalnız sinyal — " + leakSignalWhy[w.SignalReason]
	}
	return ""
}

// Sinyal nedenleri (kanıtta; Signals sekmesinde okunur).
const (
	leakSigNoLimit = "limit yok"
	leakSigFar     = "limite uzak"
	leakSigCap     = "tavan"
)

// leakOrder — SAF: Problem sırası (limite kısa süre önce, sonra doluluk, kimlik).
func leakOrder(a, b leakWorkload) bool {
	if a.Lead.ETAH != b.Lead.ETAH {
		return a.Lead.ETAH < b.Lead.ETAH
	}
	if a.Lead.Used != b.Lead.Used {
		return a.Lead.Used > b.Lead.Used
	}
	return a.WorkloadID < b.WorkloadID
}

// leakGroup — SAF: geçen pod'lar + canlı dizin → iş yükü kararları (tavan
// uygulanmış). sticky: koşu boyunca Problem kalan iş yükü kimlikleri.
// unresolved: dizinde olmayan / iş yükü ya da servisi çözülemeyen pod sayısı;
// capped: tavan yüzünden sinyale inen iş yükü sayısı.
func leakGroup(cid, cname string, ok []leakVerdict, live []entity.LivePod, c chstore.MLMemLeakSettings, sticky map[string]bool) (out []leakWorkload, unresolved, capped int) {
	byPod := make(map[leakKey]int, len(live))
	for i, p := range live {
		byPod[leakKey{p.Namespace, p.Name}] = i
	}
	by := map[string][]leakVerdict{}
	for _, v := range ok {
		i, found := byPod[v.leakKey]
		if !found || !strings.HasPrefix(live[i].Workload, "wl:") {
			unresolved++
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
			unresolved += len(vs)
			continue
		}
		ref, _ := entity.ParseID(wl)
		sort.Slice(vs, func(i, j int) bool {
			a, b := vs[i], vs[j]
			if (a.LimitB > 0) != (b.LimitB > 0) {
				return a.LimitB > 0
			}
			if a.ETAH != b.ETAH {
				return a.ETAH < b.ETAH
			}
			if a.SlopeBPerH != b.SlopeBPerH {
				return a.SlopeBPerH > b.SlopeBPerH
			}
			return a.Pod < b.Pod
		})
		w := leakWorkload{ClusterID: cid, ClusterName: cname, WorkloadID: wl, Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name,
			Service: svc, Lead: vs[0], LeakPods: len(vs), TotalPods: max(len(wpods), len(vs))}
		for _, v := range vs {
			if len(w.Pods) >= leakMaxPodsEvidence {
				break
			}
			w.Pods = append(w.Pods, leakPod{Namespace: v.NS, Pod: v.Pod, FromB: v.FromB, ToB: v.ToB, SlopeBPerH: v.SlopeBPerH, R2: v.R2,
				LimitB: v.LimitB, UsedPct: v.Used, ETAH: v.ETAH, TopCtr: v.TopCtr, TopCtrB: v.TopCtrB})
		}
		l := w.Lead
		switch {
		case l.LimitB <= 0:
			w.SignalReason = leakSigNoLimit
		case sticky[wl] || chstore.MemLeakIsProblem(l.LimitB, l.ETAH, l.Used, c.HorizonHours):
			w.Problem = true
			w.Priority, w.Reason, _ = chstore.MemLeakPriority(l.ETAH, l.Used)
		default:
			w.SignalReason = leakSigFar
		}
		out = append(out, w)
	}
	// tavan: koşu boyunca Problem olanlar önce, sonra limite kısa süre
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Problem != b.Problem {
			return a.Problem
		}
		if sa, sb := sticky[a.WorkloadID], sticky[b.WorkloadID]; sa != sb {
			return sa
		}
		return leakOrder(a, b)
	})
	n := 0
	for i := range out {
		if !out[i].Problem {
			continue
		}
		if n++; n > leakMaxProblems {
			out[i].Problem, out[i].SignalReason, out[i].Priority, out[i].Reason = false, leakSigCap, "", ""
			capped++
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Service != out[j].Service {
			return out[i].Service < out[j].Service
		}
		return out[i].WorkloadID < out[j].WorkloadID
	})
	return out, unresolved, capped
}

// ── olay, kanıt, kayıt (SAF) ─────────────────────────────────────────────

// leakEvidence — kanıt alanları (svcValueThreshold / cümle buradan okur).
type leakEvidence struct {
	Problem      bool   `json:"problem"`
	SignalReason string `json:"signalReason"`
	// v0.10.2517 — kip ve ne olurdu.
	Mode          string  `json:"mode"`
	WouldProblem  bool    `json:"wouldProblem"`
	WouldPriority string  `json:"wouldPriority"`
	Priority      string  `json:"priority"`
	LeakPods      int     `json:"leakPods"`
	TotalPods     int     `json:"totalPods"`
	LookbackH     int     `json:"lookbackH"`
	FromB         float64 `json:"fromB"`
	ToB           float64 `json:"toB"`
	SlopeBPerH    float64 `json:"slopeBPerH"`
	LimitB        float64 `json:"limitB"`
	UsedPct       float64 `json:"usedPct"`
	ETAH          float64 `json:"etaH"`
}

func leakEvidenceOf(e chstore.MLEvent) leakEvidence {
	var ev leakEvidence
	_ = json.Unmarshal([]byte(e.Evidence), &ev)
	return ev
}

// leakSignalOnly — SAF: olay yalnız sinyal mi (servis kapısı / grup saymaz).
func leakSignalOnly(e chstore.MLEvent) bool {
	return e.Detector == detPodMemLeak && !leakEvidenceOf(e).Problem
}

// leakFacts — SAF: kanıt → manşet gerçekleri.
func leakFacts(e chstore.MLEvent) chstore.MemLeakFacts {
	ev := leakEvidenceOf(e)
	return chstore.MemLeakFacts{Workload: e.Code, LeakPods: ev.LeakPods, TotalPods: ev.TotalPods, WindowH: ev.LookbackH,
		FromB: ev.FromB, ToB: ev.ToB, RateBPerH: ev.SlopeBPerH, LimitB: ev.LimitB, ETAH: ev.ETAH, UsedPct: ev.UsedPct}
}

// leakSentence — SAF: Problem cümlesi (tek tanım chstore.MLPodMemLeakSentence).
func leakSentence(e chstore.MLEvent) string { return chstore.MLPodMemLeakSentence(leakFacts(e)) }

// leakValueThreshold — SAF: Problem Value = limitin dolu yüzdesi, Threshold =
// limite kalan saat (≥ 0,01; chstore.MLMemLeakMetric; oran değil).
func leakValueThreshold(e chstore.MLEvent) (float64, float64) {
	ev := leakEvidenceOf(e)
	return ev.UsedPct, math.Max(ev.ETAH, 0.01)
}

// leakLinks — SAF: pod sayfası (pencereyle) + Metrics PromQL editörü.
func leakLinks(w leakWorkload, v leakVerdict, query string) (pod, metrics string) {
	rng := fmt.Sprintf("custom:%d-%d", v.WindowStart*1000, (v.WindowStart+v.Window)*1000)
	q := url.Values{}
	q.Set("cluster", w.ClusterID)
	q.Set("namespace", v.NS)
	q.Set("pod", v.Pod)
	q.Set("service", w.Service)
	q.Set("range", rng)
	m := url.Values{}
	m.Set("editor", "1")
	m.Set("tab", "promql")
	m.Set("promql", query)
	m.Set("src", "thanos")
	m.Set("cluster", w.ClusterID)
	m.Set("range", rng)
	return "/pod?" + q.Encode(), "/metrics?" + m.Encode()
}

// Kayıt bandının yöntemleri.
const (
	leakBandLimit = "mem_limit"        // [0, limit]: limit eşik çizgisi
	leakBandStart = "mem_window_start" // [0, pencere başı]: limit yokken
)

// leakSnapshot — SAF: 5 dk noktaları → 60 sn ızgara (doğrusal ara değer;
// kenarlarda en yakın nokta). Nokta > 720 olursa adım 60'ın katına büyür.
func leakSnapshot(t []int64, v []float64, start, end int64) RecordSnapshot {
	step := int64(recordSnapshotStepSec)
	if mins := (end - start) / 60; mins+1 > recordMaxPoints {
		step = 60 * ((mins + recordMaxPoints - 2) / (recordMaxPoints - 1))
	}
	n := int((end-start)/step) + 1
	out := RecordSnapshot{T0: start, StepSec: uint32(step), Aggregation: "sum", V: make([]float64, n)}
	j := 0
	for i := 0; i < n; i++ {
		ts := start + int64(i)*step
		for j+1 < len(t) && t[j+1] <= ts {
			j++
		}
		switch {
		case len(t) == 0:
		case ts <= t[0]:
			out.V[i] = v[0]
		case j+1 >= len(t):
			out.V[i] = v[len(v)-1]
		default:
			f := float64(ts-t[j]) / float64(t[j+1]-t[j])
			out.V[i] = v[j] + f*(v[j+1]-v[j])
		}
	}
	return out
}

// leakRecord — SAF: olay kaydı (Problem sayfasının "Ölçüm" grafiği
// MLRecordChart bunu çizer). Seri: öncü pod'un bellek serisi pencere boyunca;
// bant [0, limit] → limit eşik çizgisi (limit yoksa [0, pencere başı]);
// onset = pencere başı (Series.Kind trend; ValidateRecord'un eğilim kuralı).
func leakRecord(w leakWorkload, query, podHref, metricsHref string) EventRecord {
	l := w.Lead
	start, end := l.WindowStart, l.WindowStart+l.Window
	sn := leakSnapshot(l.T, l.V, start, end)
	n := len(sn.V)
	hi, method := l.LimitB, leakBandLimit
	if hi <= 0 {
		hi, method = sn.V[0], leakBandStart
	}
	sn.Lo, sn.Hi = make([]float64, n), make([]float64, n)
	for i := range sn.Hi {
		sn.Hi[i] = hi
	}
	peak := sn.V[0]
	for _, x := range sn.V {
		peak = math.Max(peak, x)
	}
	rec := EventRecord{V: RecordVersion,
		Subject:   RecordSubject{Service: w.Service, Pod: l.Pod, Resolved: true},
		Series:    RecordSeries{Source: "thanos:" + w.ClusterID, Query: query, Aggregation: "sum", Unit: "bytes", StepSec: leakStepSec, Kind: SeriesKindTrend},
		Baseline:  RecordBaseline{Expected: l.FitEndB, Lo: 0, Hi: hi, Method: method, StepSec: sn.StepSec},
		Direction: "up", OnsetAt: start * 1e9, DetectedAt: end * 1e9, PeakValue: peak, ValueAtDetection: sn.V[n-1],
		ExpectedValue: l.FitEndB, VolumeReason: "bellek serisi: istek hacmi yok", Class: ClassServiceAnomaly, Snapshot: sn,
		Title: w.Name + ": pod belleği düzenli artıyor"}
	if s := leakStatusLine(w); s != "" { // Sinyaller / olay sayfasında nedeniyle okunur
		rec.Evidence = append(rec.Evidence, RecordEvidence{Kind: "status", Source: "pod_mem_leak", Summary: s})
	}
	for _, p := range w.Pods {
		s := p.Pod + ": " + chstore.MemLeakBytes(p.FromB) + " → " + chstore.MemLeakBytes(p.ToB) + ", saatte +" + chstore.MemLeakBytes(p.SlopeBPerH)
		if p.LimitB > 0 {
			s += fmt.Sprintf(", limit %s (%%%d dolu), limite yaklaşık %s saat", chstore.MemLeakBytes(p.LimitB), int(math.Round(p.UsedPct)), strings.Replace(strconv.FormatFloat(math.Round(p.ETAH*10)/10, 'f', -1, 64), ".", ",", 1))
		} else {
			s += ", limit yok"
		}
		if p.TopCtr != "" {
			s += "; en çok büyüyen container " + p.TopCtr
		}
		link := ""
		if p.Pod == l.Pod {
			link = podHref
		}
		rec.Evidence = append(rec.Evidence, RecordEvidence{Kind: "pod", Source: rec.Series.Source, Summary: s, Link: link})
	}
	rec.Evidence = append(rec.Evidence, RecordEvidence{Kind: "series", Source: rec.Series.Source,
		Summary: "bellek serisi (cluster " + w.ClusterName + ", namespace " + w.Namespace + ") Metrics'te", Link: metricsHref})
	return rec
}

// leakEvent — SAF: iş yükünün olayı. Taban = pencere başı (MiB), gözlenen = şimdi (MiB).
func leakEvent(w leakWorkload, c chstore.MLMemLeakSettings, nsm string, cfg chstore.MLConfig, now time.Time) chstore.MLEvent {
	l := w.Lead
	query := leakPodSeriesExpr(l.NS, l.Pod, nsm)
	podHref, metricsHref := leakLinks(w, l, query)
	ev := map[string]any{"source": "cadvisor+kube-state-metrics", "cluster": w.ClusterID, "clusterName": w.ClusterName, "workload": w.WorkloadID,
		"workloadKind": w.Kind, "namespace": w.Namespace, "pods": w.Pods, "leakPods": w.LeakPods, "totalPods": w.TotalPods,
		"lookbackH": c.LookbackHours, "fromB": l.FromB, "toB": l.ToB, "slopeBPerH": l.SlopeBPerH, "r2": l.R2, "limitB": l.LimitB,
		"usedPct": l.Used, "etaH": l.ETAH, "problem": w.Problem, "signalReason": w.SignalReason, "priority": w.Priority,
		"priorityReason": w.Reason, "rule": "mem_leak", "podHref": podHref, "metricsHref": metricsHref,
		"mode": c.Mode, "wouldProblem": w.WouldProblem, "wouldPriority": w.WouldPriority, "wouldPriorityReason": w.WouldReason,
		"statusLine": leakStatusLine(w)}
	raw, _ := json.Marshal(ev)
	rec, _ := json.Marshal(leakRecord(w, query, podHref, metricsHref))
	return chstore.MLEvent{
		ID: chstore.MLEventID(detPodMemLeak, w.Service, w.WorkloadID), Detector: detPodMemLeak, Signal: chstore.MLSignalMetric, Stage: chstore.MLStageShadow,
		Service: w.Service, Code: w.Name, Pod: l.Pod, StartedAt: now.UnixNano(), LastSeen: now.UnixNano(), WindowSec: uint32(c.LookbackHours * 3600),
		Baseline: l.FromB / leakMiB, Observed: l.ToB / leakMiB, Score: cfg.CriticalZ, Direction: "up", Evidence: string(raw), Record: string(rec),
	}
}

// ── dedektör ve tik ──────────────────────────────────────────────────────

// leakActive — süren koşu (olay taban kimliği başına).
type leakActive struct {
	ev      chstore.MLEvent
	cluster string
	wl      string
	pods    []leakKey
	problem bool
	misses  int
}

// PodMemLeak — dedektör (adı metric_ önekli: tik ölçümünde metrik türü; olay
// dedektörü pod_mem_leak).
type PodMemLeak struct {
	th   ThanosQuerier
	live oomLive

	mu       sync.Mutex
	note     string
	report   string // v0.10.2517: son değerlendirmenin sayımları (Report)
	lastEval time.Time
	streak   map[string]int // cluster/ns/pod → art arda geçen değerlendirme
	active   map[string]*leakActive
}

// NewPodMemLeak — th nil (Remote Cluster yok) ya da live nil ise tik sessizdir.
func NewPodMemLeak(th ThanosQuerier, live *entity.LiveIndex) *PodMemLeak {
	d := &PodMemLeak{th: th}
	if live != nil {
		d.live = live
	}
	return d
}

func (d *PodMemLeak) Name() string { return "metric_pod_mem_leak" }

func (d *PodMemLeak) Enabled(cfg chstore.MLConfig) bool { return cfg.DetectorOn(detPodMemLeak) }

// Unmeasured — tik durumunda "ölçülemedi" / tavan notu.
func (d *PodMemLeak) Unmeasured() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.note == "" {
		return nil
	}
	return map[string]string{detPodMemLeak: d.note}
}

// Report — v0.10.2517: son değerlendirmenin öz raporu (tik durumu
// signals[…].report; "ölçülemedi" değil).
func (d *PodMemLeak) Report() map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == "" {
		return nil
	}
	return map[string]string{detPodMemLeak: d.report}
}

// leakReportText — SAF: "kip signal · geçen iş yükü 3 · Problem olurdu 2 (P3 1, P2 1) · tavan 0".
func leakReportText(mode string, s leakStats) string {
	return fmt.Sprintf("kip %s · geçen iş yükü %d · Problem olurdu %d (P3 %d, P2 %d) · tavan %d",
		mode, s.Qualified, s.WouldP3+s.WouldP2, s.WouldP3, s.WouldP2, s.Capped)
}

// emitActive — süren koşuların son hali (ara tik ve düzleşme payı).
func (d *PodMemLeak) emitActive(now time.Time) []chstore.MLEvent {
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

// leakClusterRead — tek cluster'ın okuması (G/Ç).
type leakClusterRead struct {
	c        ThanosCluster
	nsm      string
	verdicts []leakVerdict
	live     []entity.LivePod
	err      error
}

func (d *PodMemLeak) Tick(ctx context.Context, _ Deps, cfg chstore.MLConfig, now time.Time) ([]chstore.MLEvent, error) {
	c := chstore.NormalizeMLMemLeak(cfg.MemLeak)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.th == nil || d.live == nil {
		d.note = "Remote Cluster ya da entity canlı dizini yok: pod belleği eğilimi ölçülmüyor"
		return nil, nil
	}
	rg, ok := d.th.(ThanosRanger)
	cls := d.th.Clusters()
	switch {
	case !ok:
		d.note = "Thanos aralık okuması yok: pod belleği eğilimi ölçülmüyor"
		return nil, nil
	case len(cls) == 0:
		d.note = "etkin Remote Cluster yok: pod belleği eğilimi ölçülmüyor"
		return nil, nil
	}
	if d.streak == nil {
		d.streak, d.active = map[string]int{}, map[string]*leakActive{}
	}
	if !d.lastEval.IsZero() && now.Sub(d.lastEval) < time.Duration(c.EvalEveryMin)*time.Minute {
		return d.emitActive(now), nil // ara tik: son sonuç (yaşam döngüsü tik başına)
	}
	d.lastEval = now
	end := now.Truncate(leakStepSec * time.Second)
	start := end.Add(-time.Duration(c.LookbackHours) * time.Hour)
	activePods := map[string][]leakKey{}
	for _, a := range d.active {
		activePods[a.cluster] = append(activePods[a.cluster], a.pods...)
	}
	var mu sync.Mutex
	var reads []leakClusterRead
	forClusters(ctx, cls, func(cctx context.Context, cl ThanosCluster) {
		r := d.readCluster(cctx, rg, cl, c, activePods[cl.ID], start, end, now)
		mu.Lock()
		reads = append(reads, r)
		mu.Unlock()
	})
	sort.Slice(reads, func(i, j int) bool { return reads[i].c.ID < reads[j].c.ID })
	var failed []string
	unresolved := 0
	var stats leakStats
	seen := map[string]bool{}
	var out []chstore.MLEvent
	for _, r := range reads {
		if r.err != nil {
			failed = append(failed, r.c.Name)
			for id, a := range d.active { // okunamadı ≠ düzeldi: son hal sürer
				if a.cluster == r.c.ID {
					seen[id] = true
				}
			}
			continue
		}
		evs, un, st := d.plan(r, c, cfg, now, seen)
		out = append(out, evs...)
		unresolved += un
		stats.Qualified, stats.WouldP3, stats.WouldP2, stats.Capped = stats.Qualified+st.Qualified, stats.WouldP3+st.WouldP3, stats.WouldP2+st.WouldP2, stats.Capped+st.Capped
	}
	// bu değerlendirmede görülmeyen koşular: restart / gitti → kes; düzleşti
	// → episodeCloseMisses değerlendirme son hal, sonra kes.
	for id, a := range d.active {
		if seen[id] {
			continue
		}
		if a.misses < 0 { // restart ya da gitti (plan işaretledi)
			delete(d.active, id)
			continue
		}
		if a.misses++; a.misses >= episodeCloseMisses {
			delete(d.active, id)
			continue
		}
		ev := a.ev
		ev.LastSeen = now.UnixNano()
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	sort.Strings(failed)
	var notes []string
	if len(failed) > 0 {
		notes = append(notes, "sorgu hatası: "+strings.Join(failed, ", "))
	}
	if unresolved > 0 {
		notes = append(notes, fmt.Sprintf("belleği artan %d pod iş yükü/servise çözülemedi", unresolved))
	}
	d.note = strings.Join(notes, "; ")
	d.report = leakReportText(c.Mode, stats)
	log.Printf("[ml] pod_mem_leak değerlendirme: %s", d.report)
	if len(failed) == len(cls) {
		return out, fmt.Errorf("pod_mem_leak: tüm cluster sorguları başarısız (%s)", strings.Join(failed, ", "))
	}
	return out, nil
}

// readCluster — tek cluster: ön süzgeç + (aday varsa) tek aralık sorgusu + canlı dizin.
func (d *PodMemLeak) readCluster(ctx context.Context, rg ThanosRanger, cl ThanosCluster, c chstore.MLMemLeakSettings, active []leakKey, start, end, now time.Time) leakClusterRead {
	r := leakClusterRead{c: cl, nsm: thanos.NamespaceMatcher(cl.NamespaceFilter)}
	s, err := d.th.Instant(ctx, cl.ID, leakPrefilterExpr(c, r.nsm), now)
	if err != nil {
		r.err = err
		return r
	}
	sort.Slice(s, func(i, j int) bool { return s[i].Value > s[j].Value })
	keys := map[leakKey]bool{}
	var cand []leakKey
	add := func(k leakKey) {
		if k.NS != "" && k.Pod != "" && !keys[k] && len(cand) < leakMaxCandidates {
			keys[k] = true
			cand = append(cand, k)
		}
	}
	for _, k := range active { // süren koşu önce: kapanışını görmek için
		add(k)
	}
	for _, x := range s {
		add(leakKey{x.Labels["namespace"], x.Labels["pod"]})
	}
	if len(cand) == 0 {
		return r
	}
	rows, err := rg.Range(ctx, cl.ID, leakRangeExpr(cand, r.nsm), start, end, leakStepSec*time.Second)
	if err != nil {
		r.err = err
		return r
	}
	series := leakSeriesOf(rows)
	for _, k := range cand {
		r.verdicts = append(r.verdicts, evalLeakPod(series[k], c, start.Unix(), end.Unix()))
		r.verdicts[len(r.verdicts)-1].leakKey = k
	}
	if v, ok := d.live.View(ctx, cl.ID); ok && v != nil {
		r.live = v.Pods
	}
	return r
}

// plan — tek cluster'ın kararı: sürdürme sayacı, iş yükü + tavan, koşu durumu.
// d.mu tutulur.
func (d *PodMemLeak) plan(r leakClusterRead, c chstore.MLMemLeakSettings, cfg chstore.MLConfig, now time.Time, seen map[string]bool) ([]chstore.MLEvent, int, leakStats) {
	activePod := map[leakKey]string{}
	sticky := map[string]bool{}
	for id, a := range d.active {
		if a.cluster != r.c.ID {
			continue
		}
		for _, k := range a.pods {
			activePod[k] = id
		}
		if a.problem {
			sticky[a.wl] = true
		}
	}
	prefix := r.c.ID + "/"
	for k := range d.streak {
		if strings.HasPrefix(k, prefix) {
			d.streak[k] = -d.streak[k] // işaret: bu tur görülmezse silinir
		}
	}
	var ok []leakVerdict
	for _, v := range r.verdicts {
		sk := prefix + v.NS + "/" + v.Pod
		if !v.OK {
			delete(d.streak, sk)
			if id := activePod[v.leakKey]; id != "" && (v.Reason == leakReasonRestart || v.Reason == leakReasonGone) {
				d.active[id].misses = -1 // kes: bellek düştü ya da pod gitti
			}
			continue
		}
		d.streak[sk] = -d.streak[sk] + 1
		if d.streak[sk] >= leakSustain || activePod[v.leakKey] != "" {
			ok = append(ok, v)
		}
	}
	for k, n := range d.streak {
		if strings.HasPrefix(k, prefix) && n <= 0 {
			delete(d.streak, k)
		}
	}
	ws, unresolved, capped := leakGroup(r.c.ID, r.c.Name, ok, r.live, c, sticky)
	st := leakApplyMode(ws, c.ProblemMode()) // v0.10.2517: sinyal kipinde Problem yok
	st.Capped = capped
	out := make([]chstore.MLEvent, 0, len(ws))
	for _, w := range ws {
		ev := leakEvent(w, c, r.nsm, cfg, now)
		a := d.active[ev.ID]
		if a == nil {
			a = &leakActive{cluster: r.c.ID, wl: w.WorkloadID}
			d.active[ev.ID] = a
		}
		a.ev, a.problem, a.misses = ev, a.problem || w.Problem, 0
		a.pods = a.pods[:0]
		for _, p := range w.Pods {
			a.pods = append(a.pods, leakKey{p.Namespace, p.Pod})
		}
		seen[ev.ID] = true
		out = append(out, ev)
	}
	return out, unresolved, st
}
