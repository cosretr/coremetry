package ml

// pod_cpu_throttle_test.go — uzun süren CPU throttle (spec 2026-12-05;
// dilim 2 Problem kipi 2026-12-18) sözleşmesi:
//   - oran container başına, pod değeri = en kötü container (dakika başına);
//   - son 30 noktanın en az 25'inde ≥ %50 (periyotsuz dakika ihlal değil);
//   - Thanos'a tek anlık ihlalci sorgusu (alt sorgu, topk tavanı) + yalnız
//     ihlalciler için tek aralık sorgusu; cluster hatası ötekini durdurmaz;
//   - pod → iş yükü → servis entity canlı dizininden; çözülemeyen sayılır;
//   - kip problem (varsayılan): olay servis kapısından servisin tek ML
//     Problem'ine girer (öncelik chstore.CPUThrottlePriority; servis olayı
//     varken yalnız üye); kip signal: yalnız sinyal, ne olurdu kanıtta;
//     grup kuralı iki kipte de dışarıda.
// Ad / cluster değerleri uydurmadır.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var thrNow = time.Date(2026, 12, 5, 12, 0, 30, 0, time.UTC)

var nan = math.NaN()

// thrVals — n nokta, hepsi v.
func thrVals(n int, v float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestThrottleQueriesGolden(t *testing.T) {
	nsm := `,namespace=~"team-.*"`
	ratio := `sum by (namespace, pod, container) (rate(container_cpu_cfs_throttled_periods_total{container!="",container!="POD",namespace=~"team-.*"}[5m]))` +
		` / (sum by (namespace, pod, container) (rate(container_cpu_cfs_periods_total{container!="",container!="POD",namespace=~"team-.*"}[5m])) > 0)`
	want := `topk(201, count_over_time((max by (namespace, pod) (` + ratio + `) >= 0.5)[30m:1m]) >= 25)`
	if got := throttleOffendersExpr(nsm); got != want {
		t.Errorf("ihlalci sorgusu\n got %s\nwant %s", got, want)
	}
	rng := throttleRangeExpr([]leakKey{{"shop", "cart-b"}, {"shop", "cart-a"}, {"pay", "pay.x"}}, "")
	wantR := `sum by (namespace, pod, container) (rate(container_cpu_cfs_throttled_periods_total{container!="",container!="POD",namespace=~"pay|shop",pod=~"cart-a|cart-b|pay\\.x"}[5m]))` +
		` / (sum by (namespace, pod, container) (rate(container_cpu_cfs_periods_total{container!="",container!="POD",namespace=~"pay|shop",pod=~"cart-a|cart-b|pay\\.x"}[5m])) > 0)`
	if rng != wantR {
		t.Errorf("aralık sorgusu\n got %s\nwant %s", rng, wantR)
	}
}

// Oran container başına → pod = dakika başına en kötü container; periyotsuz
// (NaN) dakika hiçbir container'da yoksa pod da NaN.
func TestThrottlePodSeries(t *testing.T) {
	ctrs := map[string][]float64{
		"app":     {0.2, 0.9, nan, nan},
		"sidecar": {0.6, 0.1, 0.3, nan},
	}
	pod, worst := throttlePodSeries(ctrs, 4)
	want := []float64{0.6, 0.9, 0.3}
	for i, w := range want {
		if pod[i] != w {
			t.Errorf("nokta %d: %v, istenen %v", i, pod[i], w)
		}
	}
	if !math.IsNaN(pod[3]) {
		t.Errorf("veri yok → NaN: %v", pod[3])
	}
	if worst != "app" {
		t.Errorf("en kötü container %q, istenen app (veri olan dakikaların ortalaması en yüksek)", worst)
	}
}

func TestThrottleRule(t *testing.T) {
	mk := func(viol, below, nodata int) []float64 {
		var out []float64
		for i := 0; i < nodata; i++ {
			out = append(out, nan)
		}
		for i := 0; i < below; i++ {
			out = append(out, 0.49)
		}
		for i := 0; i < viol; i++ {
			out = append(out, 0.5)
		}
		return out
	}
	cases := []struct {
		name string
		pod  []float64
		over int
		ok   bool
	}{
		{"30/30", mk(30, 0, 0), 30, true},
		{"tam 25", mk(25, 5, 0), 25, true},
		{"tam 24", mk(24, 6, 0), 24, false},
		{"25 + 5 veri yok", mk(25, 0, 5), 25, true},
		{"24 + 6 veri yok (veri yok ihlal değil)", mk(24, 0, 6), 24, false},
		{"yalnız son 30 sayılır", append(mk(30, 0, 0), mk(0, 30, 0)...), 0, false},
		{"eski ihlal pencere dışı", append(mk(10, 0, 0), mk(24, 6, 0)...), 24, false},
		{"kısa seri", mk(20, 0, 0), 20, false},
		{"boş", nil, 0, false},
	}
	for _, c := range cases {
		over, ok := throttleRule(c.pod)
		if over != c.over || ok != c.ok {
			t.Errorf("%s: over=%d ok=%v, istenen %d %v", c.name, over, ok, c.over, c.ok)
		}
	}
}

func TestThrottleHighAndSince(t *testing.T) {
	pod := append(thrVals(60, 0.1), thrVals(120, 0.95)...)
	if h := throttleHighMinutes(pod); h != 120 {
		t.Errorf("yüksek dakika %d", h)
	}
	pod[100], pod[150] = 0.6, nan // ≥ %90 değil
	if h := throttleHighMinutes(pod); h != 118 {
		t.Errorf("yüksek dakika %d", h)
	}
	// süre: sondan geriye, en çok 5 ardışık ihlalsiz dakikaya tolerans
	s := append(thrVals(20, 0.1), thrVals(40, 0.8)...)
	s[45], s[46], s[47], s[48], s[49] = 0.1, nan, 0.1, 0.1, 0.1 // 5'lik boşluk koşuyu kesmez
	if idx, atLeast := throttleSince(s); idx != 20 || atLeast {
		t.Errorf("başlangıç %d %v, istenen 20", idx, atLeast)
	}
	s[44] = 0.1 // 6'lık boşluk: koşu boşluktan sonra başlar
	if idx, _ := throttleSince(s); idx != 50 {
		t.Errorf("6 dk boşluk koşuyu keser: %d", idx)
	}
	if idx, atLeast := throttleSince(thrVals(180, 0.7)); idx != 0 || !atLeast {
		t.Errorf("pencere başına dayandı: %d %v", idx, atLeast)
	}
}

func thrRows(ns, pod string, start time.Time, ctrs map[string][]float64) []ThanosRangeSeries {
	var out []ThanosRangeSeries
	for c, vs := range ctrs {
		r := ThanosRangeSeries{Labels: map[string]string{"namespace": ns, "pod": pod, "container": c}}
		for i, v := range vs {
			if math.IsNaN(v) {
				continue
			}
			r.Points = append(r.Points, chstore.SpanMetricPoint{Time: start.Add(time.Duration(i) * time.Minute).UnixNano(), Value: v})
		}
		out = append(out, r)
	}
	return out
}

func TestThrottleSeriesOfGrid(t *testing.T) {
	start := time.Unix(6000, 0)
	rows := thrRows("shop", "p1", start, map[string][]float64{"app": {0.1, nan, 0.7}})
	rows = append(rows, ThanosRangeSeries{Labels: map[string]string{"namespace": "", "pod": "x", "container": "app"}, Points: rows[0].Points}) // etiketsiz atlanır
	got := throttleSeriesOf(rows, start.Unix(), start.Unix()+120)
	if len(got) != 1 {
		t.Fatalf("tek pod: %+v", got)
	}
	v := got[leakKey{"shop", "p1"}]["app"]
	if len(v) != 3 || v[0] != 0.1 || !math.IsNaN(v[1]) || v[2] != 0.7 {
		t.Errorf("ızgara %v", v)
	}
}

// Entity çözümü: dizinde olmayan, iş yükü olmayan ve servissiz (altyapı) iş
// yükünün pod'u atlanır ve sayılır; ad eşleştirmesi yok.
func TestThrottleGroupSkip(t *testing.T) {
	v := func(pod string, over int, ratio float64) throttleVerdict {
		return throttleVerdict{leakKey: leakKey{"shop", pod}, OK: true, Over: over, RatioNow: ratio, WorstCtr: "app", SinceMin: 40, High: 0}
	}
	vs := []throttleVerdict{v("cart-7f9c-a1", 26, 0.7), v("cart-7f9c-b2", 30, 0.95), v("batch-x1", 30, 0.9), v("bare-pod", 30, 0.9), v("ghost-pod", 30, 0.9)}
	ws, skipped := throttleGroup(tCid, "test-cluster", vs, tLive())
	if skipped != 3 {
		t.Errorf("atlanan %d, istenen 3 (servissiz iş yükü, iş yükü yok, dizinde yok)", skipped)
	}
	if len(ws) != 1 || ws[0].Service != "cart-api" || ws[0].WorkloadID != tWL("cart") || ws[0].Lead.Pod != "cart-7f9c-b2" || ws[0].Pods != 2 {
		t.Fatalf("iş yükü %+v", ws)
	}
	// "cart-api" adını taşıyan ama dizinde olmayan pod eşlenmez
	if _, sk := throttleGroup(tCid, "test-cluster", []throttleVerdict{v("cart-api-123", 30, 0.9)}, tLive()); sk != 1 {
		t.Error("ad benzerliği eşleme yapmamalı")
	}
}

// fakeThrottleThanos — cluster başına ihlalci yanıtı ve aralık satırları; hata cluster'ı.
type fakeThrottleThanos struct {
	mu       sync.Mutex
	clusters []ThanosCluster
	offend   map[string][]ThanosSample
	rows     map[string]func(from time.Time) []ThanosRangeSeries
	failing  string
	instant  []string
	ranges   []string
}

func (f *fakeThrottleThanos) Clusters() []ThanosCluster { return f.clusters }
func (f *fakeThrottleThanos) Instant(_ context.Context, cid, expr string, _ time.Time) ([]ThanosSample, error) {
	f.mu.Lock()
	f.instant = append(f.instant, cid+" "+expr)
	f.mu.Unlock()
	if cid == f.failing {
		return nil, errors.New("422")
	}
	return f.offend[cid], nil
}
func (f *fakeThrottleThanos) Range(_ context.Context, cid, expr string, from, _ time.Time, step time.Duration) ([]ThanosRangeSeries, error) {
	f.mu.Lock()
	f.ranges = append(f.ranges, cid+" "+expr)
	f.mu.Unlock()
	if step != time.Minute {
		return nil, fmt.Errorf("adım %s", step)
	}
	return f.rows[cid](from), nil
}

func thrSample(ns, pod string, v float64) ThanosSample {
	return ThanosSample{Labels: map[string]string{"namespace": ns, "pod": pod}, Value: v}
}

func TestPodCPUThrottleTick(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	th := &fakeThrottleThanos{
		clusters: []ThanosCluster{{ID: tCid, Name: "test-cluster"}, {ID: "c2", Name: "test-cluster-2"}},
		failing:  "c2",
		offend:   map[string][]ThanosSample{tCid: {thrSample("shop", "cart-7f9c-a1", 30), thrSample("shop", "bare-pod", 28)}},
		rows: map[string]func(time.Time) []ThanosRangeSeries{tCid: func(from time.Time) []ThanosRangeSeries {
			rows := thrRows("shop", "cart-7f9c-a1", from, map[string][]float64{
				"app":   append(thrVals(150, 0.1), thrVals(30, 0.8)...),
				"proxy": thrVals(180, 0.2),
			})
			return append(rows, thrRows("shop", "bare-pod", from, map[string][]float64{"app": thrVals(180, 0.9)})...)
		}},
	}
	d := &PodCPUThrottle{th: th, live: fakeOOMLive{tLive()}}
	evs, err := d.Tick(context.Background(), Deps{}, cfg, thrNow)
	if err != nil || len(evs) != 1 {
		t.Fatalf("evs=%d err=%v", len(evs), err)
	}
	if len(th.ranges) != 1 || !strings.HasPrefix(th.ranges[0], tCid+" ") || !strings.Contains(th.ranges[0], `pod=~"bare-pod|cart-7f9c-a1"`) {
		t.Errorf("aralık sorgusu yalnız ihlalciler için: %v", th.ranges)
	}
	ev := evs[0]
	if ev.Detector != detPodCPUThrottle || ev.Service != "cart-api" || ev.Code != "cart" || ev.Pod != "cart-7f9c-a1" ||
		ev.ID != chstore.MLEventID(detPodCPUThrottle, "cart-api", tWL("cart")) || ev.Signal != chstore.MLSignalMetric {
		t.Errorf("olay %+v", ev)
	}
	var e map[string]any
	_ = json.Unmarshal([]byte(ev.Evidence), &e)
	if e["problem"] != true || e["mode"] != "problem" || e["priority"] != "P3" || e["wouldProblem"] != true || e["statusLine"] != "" || e["cluster"] != tCid || e["namespace"] != "shop" || e["container"] != "app" ||
		e["overMin"] != 30.0 || e["wouldPriority"] != "P3" || e["sinceMin"] != 30.0 {
		t.Errorf("kanıt %+v", e)
	}
	wantS := "cart-7f9c-a1: app container'ı CPU limitine takılıyor — throttle oranı şu an %80; son 30 dakikanın 30 dakikasında %50 ve üstü, 30 dakikadır sürüyor (servis cart-api, namespace shop, cluster test-cluster)."
	if e["sentence"] != wantS {
		t.Errorf("cümle %q", e["sentence"])
	}
	if m, _ := e["sentenceMsg"].(map[string]any); m == nil || m["k"] != "h.mlCPUThrottle" {
		t.Errorf("cümle anahtarı %+v", e["sentenceMsg"])
	}
	// Problem kipi: servis kapısından geçer (P3), grup kuralı dışında.
	if ds := decideSvcShadow(evs, nil, nil, chstore.DefaultProblemPriority(), thrNow); len(ds) != 1 || !ds[ev.ID].WouldOpen ||
		ds[ev.ID].Priority != "P3" || ds[ev.ID].RuleID != chstore.MLSvcRulePrefix+"cart-api" || !groupExcluded(ev) {
		t.Errorf("Problem kipi servis kapısı: %+v", ds)
	}
	if n := d.Unmeasured()[detPodCPUThrottle]; !strings.Contains(n, "test-cluster-2") || !strings.Contains(n, "1 pod") {
		t.Errorf("not %q", n)
	}
	if r := d.Report()[detPodCPUThrottle]; r != "kip problem · cluster 2 (hata 1) · ihlalci pod 2 · iş yükü 1 · Problem olurdu 1 (P3 1, P2 0) · atlanan 1 · tavan 0" {
		t.Errorf("rapor %q", r)
	}

	// ara tik: sorgu yok, süren olay sunulur
	q := len(th.instant)
	evs2, _ := d.Tick(context.Background(), Deps{}, cfg, thrNow.Add(5*time.Minute))
	if len(th.instant) != q || len(evs2) != 1 || evs2[0].ID != ev.ID {
		t.Errorf("ara tik: q=%d evs=%d", len(th.instant)-q, len(evs2))
	}
	// değerlendirme: ihlal bitti → olay kesilir
	th.offend[tCid] = nil
	if evs3, _ := d.Tick(context.Background(), Deps{}, cfg, thrNow.Add(16*time.Minute)); len(evs3) != 0 {
		t.Errorf("biten ihlal sürüyor: %d", len(evs3))
	}

	// tüm cluster'lar hata → tik hatası
	th2 := &fakeThrottleThanos{clusters: []ThanosCluster{{ID: "c2", Name: "test-cluster-2"}}, failing: "c2"}
	d2 := &PodCPUThrottle{th: th2, live: fakeOOMLive{tLive()}}
	if _, err := d2.Tick(context.Background(), Deps{}, cfg, thrNow); err == nil {
		t.Error("hata bekleniyordu")
	}
}

// Tavan: ihlalci yanıtı tavanı aşarsa aralık sorgusu tavan kadar pod okur ve tavan sayılır.
func TestPodCPUThrottleCap(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	var offend []ThanosSample
	for i := 0; i < throttleMaxOffenders+1; i++ {
		offend = append(offend, thrSample("shop", fmt.Sprintf("p-%03d", i), float64(25+i%6)))
	}
	th := &fakeThrottleThanos{clusters: []ThanosCluster{{ID: tCid, Name: "test-cluster"}}, offend: map[string][]ThanosSample{tCid: offend},
		rows: map[string]func(time.Time) []ThanosRangeSeries{tCid: func(time.Time) []ThanosRangeSeries { return nil }}}
	d := &PodCPUThrottle{th: th, live: fakeOOMLive{tLive()}}
	if _, err := d.Tick(context.Background(), Deps{}, cfg, thrNow); err != nil {
		t.Fatal(err)
	}
	if len(th.ranges) != 1 || strings.Count(th.ranges[0][strings.Index(th.ranges[0], `pod=~"`):strings.Index(th.ranges[0], `"}`)], "|") != throttleMaxOffenders-1 {
		t.Errorf("aralık sorgusu tavan kadar pod okumalı")
	}
	if r := d.Report()[detPodCPUThrottle]; !strings.HasSuffix(r, "tavan 1") {
		t.Errorf("tavan sayılmalı: %q", r)
	}
}

// Ayar: varsayılan açık, kapatılabilir; kaynaksız tik sessiz + not.
func TestPodCPUThrottleSetting(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	d := NewPodCPUThrottle(nil, nil)
	if !d.Enabled(cfg) {
		t.Error("varsayılan açık olmalı")
	}
	cfg.Detectors[detPodCPUThrottle] = false
	if d.Enabled(cfg) {
		t.Error("kapatılabilmeli")
	}
	if evs, err := d.Tick(context.Background(), Deps{}, cfg, thrNow); evs != nil || err != nil || d.Unmeasured()[detPodCPUThrottle] == "" {
		t.Error("kaynaksız: sessiz + ölçülemedi notu")
	}
}

// thrWorkload — öncü pod'u verilen iş yükü (high = son 120 dakikada ≥ %90).
func thrWorkload(svc, wl string, high int) throttleWorkload {
	lead := throttleVerdict{leakKey: leakKey{"shop", wl + "-7f9c-a1"}, OK: true, Over: 28, High: high, RatioNow: 0.95, WorstCtr: "app", SinceMin: 140}
	return throttleWorkload{ClusterID: tCid, ClusterName: "test-cluster", WorkloadID: tWL(wl), Kind: "Deployment", Namespace: "shop", Name: wl,
		Service: svc, Lead: lead, All: []throttleVerdict{lead}, Pods: 1}
}

// thrEvent — kipi uygulanmış olay.
func thrEvent(w throttleWorkload, mode string) chstore.MLEvent {
	c := chstore.NormalizeMLCPUThrottle(chstore.MLCPUThrottleSettings{Mode: mode})
	ws := []throttleWorkload{w}
	throttleApplyMode(ws, c.ProblemMode())
	return throttleEvent(ws[0], c, chstore.DefaultMLConfig(), thrNow)
}

// Kip: sinyal kipi Problem kararını siler ama ne olurdu alanlarını tutar;
// Problem kipi kararı tutar. Öncelik TEK TANIMdan (100 / 120 sınırı).
func TestThrottleApplyMode(t *testing.T) {
	ws := []throttleWorkload{thrWorkload("cart-api", "cart", 99), thrWorkload("pay-api", "pay", 100)}
	p3, p2 := throttleApplyMode(ws, false)
	if p3 != 1 || p2 != 1 {
		t.Errorf("sayım P3 %d P2 %d", p3, p2)
	}
	for _, w := range ws {
		if w.Problem || w.Priority != "" || w.Reason != "" || !w.SignalMode || !w.WouldProblem || w.WouldReason == "" {
			t.Errorf("sinyal kipi %+v", w)
		}
	}
	if ws[0].WouldPriority != "P3" || ws[1].WouldPriority != "P2" {
		t.Errorf("ne olurdu %s / %s", ws[0].WouldPriority, ws[1].WouldPriority)
	}
	if s := throttleStatusLine(ws[1]); !strings.HasPrefix(s, "Sinyal kipinde: Problem açılmaz — Problem olurdu (P2: ") {
		t.Errorf("durum satırı %q", s)
	}
	ws = []throttleWorkload{thrWorkload("cart-api", "cart", 99), thrWorkload("pay-api", "pay", 100)}
	throttleApplyMode(ws, true)
	for i, want := range []string{"P3", "P2"} {
		w := ws[i]
		if !w.Problem || w.SignalMode || w.Priority != want || w.WouldPriority != want || throttleStatusLine(w) != "" {
			t.Errorf("Problem kipi %+v", w)
		}
	}
}

// Yalnız-sinyal yüklemi (svc_shadow / why_not_problem kullanır): sinyal
// kipi ve dilim 1 kaydı yalnız sinyal; Problem kipi değil; başka dedektör değil.
func TestThrottleSignalOnly(t *testing.T) {
	w := thrWorkload("cart-api", "cart", 0)
	sig, prob := thrEvent(w, chstore.CPUThrottleModeSignal), thrEvent(w, "")
	if !throttleSignalOnly(sig) || throttleSignalOnly(prob) {
		t.Errorf("yüklem: sinyal %v problem %v", throttleSignalOnly(sig), throttleSignalOnly(prob))
	}
	old := sig
	old.Evidence = `{"problem":false,"mode":"signal","wouldPriority":"P3"}` // dilim 1 kaydı
	if !throttleSignalOnly(old) {
		t.Error("dilim 1 kaydı yalnız sinyal kalmalı")
	}
	other := prob
	other.Detector = detPodMemLeak
	if throttleSignalOnly(other) {
		t.Error("başka dedektör")
	}
	if ds := decideSvcShadow([]chstore.MLEvent{sig}, nil, nil, chstore.DefaultProblemPriority(), thrNow); len(ds) != 0 {
		t.Errorf("sinyal kipi servis kapısına girdi: %+v", ds)
	}
	// neden Problem değil: sinyal kipi, ne olurdu öncelik
	if wn, ok := WhyNotProblemOf([]chstore.MLEvent{sig}, WhyNotInput{Now: thrNow, Running: true}); !ok || wn.Code != WhyThrottleSignalMode ||
		wn.WouldBe != "problem" || wn.Priority != "P3" || !wn.Running {
		t.Errorf("neden-değil %+v ok=%v", wn, ok)
	}
	if _, ok := throttleWhy([]chstore.MLEvent{prob}, true); ok {
		t.Error("Problem kipi olayı neden-değil taşımamalı")
	}
}

// Öncelik bağlantısı: servis kapısı önceliği chstore.CPUThrottlePriority'den
// (Threshold = ≥ %90 dakika); 99 → P3, 100 → P2; asla P1. Problem ölçüsü
// cpu_throttle, cümle tek tanım.
func TestThrottleSvcPriorityWiring(t *testing.T) {
	for _, c := range []struct {
		high int
		want string
	}{{0, "P3"}, {99, "P3"}, {100, "P2"}, {120, "P2"}} {
		ev := thrEvent(thrWorkload("cart-api", "cart", c.high), "problem")
		ds := decideSvcShadow([]chstore.MLEvent{ev}, nil, nil, chstore.DefaultProblemPriority(), thrNow)
		if d := ds[ev.ID]; !d.WouldOpen || d.Priority != c.want || d.Value != float64(c.high) || d.Threshold != chstore.CPUThrottleHighMinMinutes {
			t.Errorf("high=%d: %+v", c.high, d)
		}
		in := svcProblemInputs([]chstore.MLEvent{ev}, ds)
		if len(in) != 1 || in[0].Metric != chstore.MLCPUThrottleMetric || !strings.Contains(in[0].Desc, "cart-7f9c-a1: app container'ı CPU limitine takılıyor") {
			t.Errorf("girdi %+v", in)
		}
	}
}

// İnceleme bulgusu: oran (Value / Threshold) şiddetle BÜYÜMELİ — açık
// satırın tazelemesi yalnız büyüyen oranda ölçüyü kopyalar (group_live) ve
// manşet en büyük oranlı olaydır. ≥ %90 dakikası 10 → 110 olan iş yükü P2'ye
// çıkar; aynı serviste iki iş yükünden P2 olacak olan manşette.
func TestThrottleRatioGrowsWithSeverity(t *testing.T) {
	lo := thrEvent(thrWorkload("cart-api", "cart", 10), "problem")
	hi := thrEvent(thrWorkload("cart-api", "cart", 110), "problem")
	zero := thrEvent(thrWorkload("cart-api", "cart", 0), "problem")
	rlo, rhi, rzero := mlProblemRatio(svcValueThreshold(lo)), mlProblemRatio(svcValueThreshold(hi)), mlProblemRatio(svcValueThreshold(zero))
	if !(rhi > rlo) || !(rhi > rzero) {
		t.Errorf("oran şiddetle büyümeli: 0→%v 10→%v 110→%v", rzero, rlo, rhi)
	}
	v, th := svcValueThreshold(hi)
	ps := chstore.EnrichProblemsWithPriority([]chstore.Problem{{RuleID: chstore.MLSvcRulePrefix + "cart-api", Severity: "warning", Service: "cart-api",
		Metric: chstore.MLCPUThrottleMetric, Value: v, Threshold: th, Status: "open", StartedAt: thrNow.UnixNano()}})
	if ps[0].Priority != "P2" {
		t.Errorf("tazelenen satır P2 olmalı: %s", ps[0].Priority)
	}
	// iki iş yükü: A 110 dk / %95 (P2), B 0 dk / %60 (P3) → manşet A
	a := thrWorkload("cart-api", "cart", 110)
	b := thrWorkload("cart-api", "cart-worker", 0)
	b.Lead.RatioNow, b.All[0].RatioNow = 0.6, 0.6
	ea, eb := thrEvent(a, "problem"), thrEvent(b, "problem")
	if lead := svcLeadEvents([]chstore.MLEvent{eb, ea}); len(lead) != 1 || lead[0].ID != ea.ID {
		t.Errorf("manşet P2 olacak iş yükünden: %+v", lead)
	}
	ds := decideSvcShadow([]chstore.MLEvent{eb, ea}, nil, nil, chstore.DefaultProblemPriority(), thrNow)
	if ds[ea.ID].Priority != "P2" {
		t.Errorf("servis önceliği P2 olmalı: %+v", ds[ea.ID])
	}
}

// İnceleme bulgusu: öncelik iş yükünün en yüksek ≥ %90 dakikasından — öncü
// pod (en çok ihlal dakikası) değil; kardeş pod P2 kuralını karşılıyorsa P2.
func TestThrottleApplyModeMaxHigh(t *testing.T) {
	w := thrWorkload("cart-api", "cart", 40)
	sib := w.Lead
	sib.Pod, sib.RatioNow, sib.High = "cart-7f9c-b2", 0.9, 110
	w.All = append(w.All, sib)
	w.Pods = 2
	ws := []throttleWorkload{w}
	throttleApplyMode(ws, true)
	if ws[0].Priority != "P2" {
		t.Errorf("kardeş pod 110 dk → P2, gelen %s", ws[0].Priority)
	}
	if ev := throttleEvidenceOf(throttleEvent(ws[0], chstore.DefaultMLCPUThrottle(), chstore.DefaultMLConfig(), thrNow)); ev.HighMin != 110 {
		t.Errorf("kanıt highMin %d", ev.HighMin)
	}
}

// Neden, belirti değil: servisin hata oranı olayı varken throttle yalnız
// üye — manşet, ölçü ve öncelik hata oranından; bellek sızıntısı varken de
// manşette sızıntı (throttle en son kademe).
func TestThrottleMemberOfServiceProblem(t *testing.T) {
	thr := thrEvent(thrWorkload("cart-api", "cart", 120), "problem") // tek başına P2 olurdu
	thr.StartedAt = svcEv("x", detSvcErrorRate, "cart-api", 0, 0, 0).StartedAt
	errEv := svcEv("e1", detSvcErrorRate, "cart-api", 0, 0.01, 0.025)
	now := time.Date(2026, 11, 13, 9, 30, 0, 0, time.UTC)
	ds := decideSvcShadow([]chstore.MLEvent{errEv, thr}, nil, nil, chstore.DefaultProblemPriority(), now)
	if ds[thr.ID].RuleID != ds[errEv.ID].RuleID || !ds[thr.ID].WouldOpen || ds[thr.ID].Priority != ds[errEv.ID].Priority {
		t.Errorf("aynı Problem'e üye olmalı: %+v", ds)
	}
	if lead := svcLeadEvents([]chstore.MLEvent{errEv, thr}); len(lead) != 1 || lead[0].ID != errEv.ID {
		t.Errorf("manşet hata oranından: %+v", lead)
	}
	in := svcProblemInputs([]chstore.MLEvent{errEv, thr}, ds)
	if len(in) != 1 || in[0].Metric != "error_rate" || len(in[0].Events) != 2 || strings.Contains(in[0].Desc, "CPU limitine") {
		t.Errorf("girdi %+v", in)
	}
	leak := svcEv("l1", detPodMemLeak, "cart-api", 0, 100, 200)
	leak.Evidence = `{"problem":true,"usedPct":85,"etaH":10}`
	if lead := svcLeadEvents([]chstore.MLEvent{leak, thr}); len(lead) != 1 || lead[0].ID != leak.ID {
		t.Errorf("sızıntı varken throttle yalnız üye: %+v", lead)
	}
	if lead := svcLeadEvents([]chstore.MLEvent{thr}); len(lead) != 1 || lead[0].ID != thr.ID {
		t.Errorf("tek başına manşette: %+v", lead)
	}
}
