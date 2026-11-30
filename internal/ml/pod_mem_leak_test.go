package ml

// pod_mem_leak_test.go — v0.10.2515 sözleşmesi: belleği düzenli artan pod.
//   - ön süzgeç tek anlık sorgu (topk 200), aday için tek aralık sorgusu (L, 5 dk);
//   - düzenli artış (trend.Steady) + büyüme eşikleri; restart / genç pod / eksik veri yok;
//   - sürdürme: art arda 2 değerlendirme; ara tik son sonucu sunar;
//   - limit + (≤ 24 sa ya da ≥ %80) → Problem; aksi sinyal; tavan 10 / cluster;
//   - P3; ≤ 2 sa ya da ≥ %90 → P2; asla P1;
//   - kayıt Problem sayfası grafiğinin yolundan (CardRecordView) çizilir.
// Ad / cluster / host değerleri uydurmadır.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

var leakNow = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

// leakCfg — v0.10.2516 davranışının testleri problem kipinde koşar
// (varsayılan v0.10.2517'den beri signal; leakCfgMode).
func leakCfg() chstore.MLMemLeakSettings { return leakCfgMode(chstore.MemLeakModeProblem) }

func leakCfgMode(mode string) chstore.MLMemLeakSettings {
	c := chstore.DefaultMLMemLeak()
	c.Mode = mode
	return c
}

var leakModes = []string{chstore.MemLeakModeProblem, chstore.MemLeakModeSignal}

// leakPts — SAF: pencere başından 5 dk adımlarla f(saat) noktaları (bayt).
func leakPts(start time.Time, f func(h float64, i int) float64, skip func(i int) bool) []chstore.SpanMetricPoint {
	var out []chstore.SpanMetricPoint
	for i := 0; i <= 72; i++ {
		if skip != nil && skip(i) {
			continue
		}
		h := float64(i) * 5 / 60
		out = append(out, chstore.SpanMetricPoint{Time: start.Add(time.Duration(i) * 5 * time.Minute).UnixNano(), Value: f(h, i)})
	}
	return out
}

func leakRows(ns, pod string, start time.Time, f func(h float64, i int) float64, limitB, restarts float64) []ThanosRangeSeries {
	lbl := func(w string) map[string]string {
		return map[string]string{"namespace": ns, "pod": pod, "container": "app", "w": w}
	}
	rows := []ThanosRangeSeries{{Labels: lbl("mem"), Points: leakPts(start, f, nil)}}
	if limitB > 0 {
		rows = append(rows, ThanosRangeSeries{Labels: lbl("lim"), Points: leakPts(start, func(float64, int) float64 { return limitB }, nil)})
	}
	rows = append(rows, ThanosRangeSeries{Labels: lbl("rst"), Points: leakPts(start, func(h float64, _ int) float64 {
		if h > 3 {
			return restarts
		}
		return 0
	}, nil)})
	return rows
}

const mib = 1 << 20

var noise = func(i int) float64 { return 3 * mib * math.Sin(float64(i)*1.7) }

func TestLeakQueriesBounded(t *testing.T) {
	c := leakCfg()
	e := leakPrefilterExpr(c, `,namespace=~"team-.*"`)
	for _, want := range []string{
		"topk(200, ",
		`sum by (namespace, pod) (container_memory_working_set_bytes{container!="",container!="POD",namespace=~"team-.*"})`,
		`container_memory_working_set_bytes{container!="",container!="POD",namespace=~"team-.*"} offset 6h)`,
		") >= 104857600",
		">= 1.2 * sum by (namespace, pod)",
		`kube_pod_container_status_restarts_total{container!="",namespace=~"team-.*"} offset 6h)) == 0`,
		`(time() - max by (namespace, pod) (kube_pod_start_time{pod!="",namespace=~"team-.*"})) >= 23400`,
	} {
		if !strings.Contains(e, want) {
			t.Errorf("ön süzgeçte eksik %q\n%s", want, e)
		}
	}
	r := leakRangeExpr([]leakKey{{"shop", "cart-7f9c-a1"}, {"shop", "cart.x"}}, "")
	for _, want := range []string{
		`pod=~"cart-7f9c-a1|cart\\.x"`, `namespace=~"shop"`,
		`label_replace(sum by (namespace, pod, container) (container_memory_working_set_bytes{container!="",container!="POD",namespace=~"shop"`,
		`kube_pod_container_resource_limits{resource="memory",namespace=~"shop"`, `"w", "rst", "", "")`,
	} {
		if !strings.Contains(r, want) {
			t.Errorf("aralık sorgusunda eksik %q\n%s", want, r)
		}
	}
	// tavan: 300 pod verilse de regex ≤ 200 ad
	var many []leakKey
	for i := 0; i < 300; i++ {
		many = append(many, leakKey{"shop", fmt.Sprintf("p-%03d", i)})
	}
	if n := strings.Count(leakRangeExpr(many, ""), "p-"); n != 3*200 {
		t.Errorf("pod regex tavanı: %d ad (3 kol × 200 beklenir)", n)
	}
}

func TestEvalLeakPod(t *testing.T) {
	c := leakCfg()
	start := leakNow.Add(-6 * time.Hour)
	s, e := start.Unix(), leakNow.Unix()
	lim := 1024.0 * mib
	cases := []struct {
		name   string
		f      func(h float64, i int) float64
		skip   func(i int) bool
		rst    float64
		ok     bool
		reason string
	}{
		{"düzenli sızıntı", func(h float64, i int) float64 { return 512*mib + 45*mib*h + noise(i) }, nil, 0, true, ""},
		{"ısınıp düzleşen", func(h float64, i int) float64 { return 400*mib + 300*mib*(1-math.Exp(-h/0.6)) + noise(i) }, nil, 0, false, "fit"},
		{"tek basamak", func(h float64, i int) float64 {
			if h >= 3 {
				return 800*mib + noise(i)
			}
			return 500*mib + noise(i)
		}, nil, 0, false, "fit"},
		{"testere dişi + artış", func(h float64, i int) float64 { return 400*mib + 60*mib*h + 25*mib*math.Mod(h*6, 1) }, nil, 0, true, ""},
		{"düz testere dişi", func(h float64, i int) float64 { return 600*mib + 80*mib*math.Mod(h*6, 1) }, nil, 0, false, "fit"},
		{"pencerede restart", func(h float64, i int) float64 { return 512*mib + 45*mib*h }, nil, 1, false, leakReasonRestart},
		{"genç pod", func(h float64, i int) float64 { return 512*mib + 45*mib*h }, func(i int) bool { return i < 10 }, 0, false, leakReasonYoung},
		{"eksik veri", func(h float64, i int) float64 { return 512*mib + 45*mib*h }, func(i int) bool { return i%3 == 1 && i < 70 }, 0, false, "coverage"},
		{"az büyüme (< 100 MiB)", func(h float64, i int) float64 { return 512*mib + 12*mib*h }, nil, 0, false, leakReasonGrowth},
	}
	for _, cs := range cases {
		rows := leakRows("shop", "cart-7f9c-a1", start, cs.f, lim, cs.rst)
		if cs.skip != nil {
			rows[0].Points = leakPts(start, cs.f, cs.skip)
		}
		ser := leakSeriesOf(rows)[leakKey{"shop", "cart-7f9c-a1"}]
		v := evalLeakPod(ser, c, s, e)
		if v.OK != cs.ok || v.Reason != cs.reason {
			t.Errorf("%s: OK=%v %q (R²=%.3f) beklenen %v %q", cs.name, v.OK, v.Reason, v.R2, cs.ok, cs.reason)
		}
	}
	if v := evalLeakPod(nil, c, s, e); v.Reason != leakReasonGone {
		t.Errorf("seri yok: %q", v.Reason)
	}
	// ETA ve doluluk: 512 + 45 MiB/sa, 6 sa → ~782 MiB; limit 1 GiB → ~5,4 sa
	ser := leakSeriesOf(leakRows("shop", "cart-7f9c-a1", start, func(h float64, _ int) float64 { return 512*mib + 45*mib*h }, lim, 0))[leakKey{"shop", "cart-7f9c-a1"}]
	v := evalLeakPod(ser, c, s, e)
	if math.Abs(v.ETAH-(1024-782)/45.0) > 0.01 || math.Abs(v.Used-782.0/1024*100) > 0.01 || v.TopCtr != "app" {
		t.Errorf("ETA %.2f doluluk %.2f ctr %q", v.ETAH, v.Used, v.TopCtr)
	}
}

func leakV(pod string, limitMiB, toMiB, slopeMiB float64) leakVerdict {
	v := leakVerdict{leakKey: leakKey{"shop", pod}, OK: true, FromB: (toMiB - 6*slopeMiB) * mib, ToB: toMiB * mib, SlopeBPerH: slopeMiB * mib,
		LimitB: limitMiB * mib, WindowStart: leakNow.Add(-6 * time.Hour).Unix(), Window: 6 * 3600}
	if limitMiB > 0 {
		v.Used, v.ETAH = toMiB/limitMiB*100, (limitMiB-toMiB)/slopeMiB
	}
	return v
}

func TestLeakGroupProblemOrSignal(t *testing.T) {
	c := leakCfg()
	live := tLive()
	cases := []struct {
		name    string
		v       leakVerdict
		problem bool
		why     string
		prio    string
	}{
		{"limit yok → sinyal", leakV("cart-7f9c-a1", 0, 780, 45), false, leakSigNoLimit, ""},
		{"limit uzak (≈ 40 sa) → sinyal", leakV("cart-7f9c-a1", 2600, 780, 45), false, leakSigFar, ""},
		{"limite ≈ 5,4 sa → P3 Problem", leakV("cart-7f9c-a1", 1024, 782, 45), true, "", "P3"},
		{"tam 24 sa → Problem", leakV("cart-7f9c-a1", 1860, 780, 45), true, "", "P3"},
		{"limitin %80'i dolu, limit uzak → Problem", leakV("cart-7f9c-a1", 1000, 800, 5), true, "", "P3"},
		{"limitin %90'ı → P2", leakV("cart-7f9c-a1", 1000, 900, 5), true, "", "P2"},
		{"limite tam 2 sa → P2", leakV("cart-7f9c-a1", 870, 780, 45), true, "", "P2"},
	}
	for _, cs := range cases {
		ws, un, capped := leakGroup(tCid, "test-cluster", []leakVerdict{cs.v}, live, c, nil)
		if len(ws) != 1 || un != 0 || capped != 0 {
			t.Fatalf("%s: ws=%d un=%d capped=%d", cs.name, len(ws), un, capped)
		}
		w := ws[0]
		if w.Problem != cs.problem || w.SignalReason != cs.why || w.Priority != cs.prio || w.Service != "cart-api" || w.TotalPods != 4 {
			t.Errorf("%s: %+v", cs.name, w)
		}
	}
	// çözülemeyen pod sayılır, tahmin edilmez (dizinde yok · iş yükü yok · servissiz iş yükü)
	ws, un, _ := leakGroup(tCid, "x", []leakVerdict{leakV("ghost-1", 1024, 782, 45), leakV("bare-pod", 1024, 782, 45), leakV("batch-x1", 1024, 782, 45)}, live, c, nil)
	if len(ws) != 0 || un != 3 {
		t.Errorf("çözülemeyen: ws=%v un=%d", ws, un)
	}
}

// Tavan: cluster başına en çok 10 Problem, limite en kısa süre kalanlar.
func TestLeakFloodGuard(t *testing.T) {
	var live []entity.LivePod
	var vs []leakVerdict
	for i := 0; i < 13; i++ {
		name := fmt.Sprintf("wl%02d", i)
		pod := name + "-a1"
		live = append(live, entity.LivePod{Namespace: "shop", Name: pod, Workload: tWL(name), Services: []entity.LiveService{{Name: "svc-" + name, Spans: 1}}})
		// i büyüdükçe limite daha KISA süre: wl12 en acil
		vs = append(vs, leakV(pod, 1024, 782, 15+float64(i)*5))
	}
	ws, _, capped := leakGroup(tCid, "x", vs, live, leakCfg(), nil)
	if capped != 3 {
		t.Fatalf("tavan %d, beklenen 3", capped)
	}
	for _, w := range ws {
		i := 0
		_, _ = fmt.Sscanf(w.Name, "wl%02d", &i)
		wantProblem := i >= 3
		if w.Problem != wantProblem || (!wantProblem && w.SignalReason != leakSigCap) {
			t.Errorf("%s: problem=%v neden=%q (ETA %.1f)", w.Name, w.Problem, w.SignalReason, w.Lead.ETAH)
		}
	}
	// koşu boyunca Problem olan (sticky) tavandan önce gelir
	ws, _, _ = leakGroup(tCid, "x", vs, live, leakCfg(), map[string]bool{tWL("wl00"): true})
	for _, w := range ws {
		if w.Name == "wl00" && !w.Problem {
			t.Error("sticky iş yükü tavana takıldı")
		}
	}
}

// ── tik (sahte Remote Cluster + canlı dizin) ─────────────────────────────

type fakeLeakThanos struct {
	clusters []ThanosCluster
	cand     []ThanosSample
	rows     func(from time.Time) []ThanosRangeSeries
	instant  []string
	ranges   []string
	from, to time.Time
	step     time.Duration
}

func (f *fakeLeakThanos) Clusters() []ThanosCluster { return f.clusters }
func (f *fakeLeakThanos) Instant(_ context.Context, _ string, expr string, _ time.Time) ([]ThanosSample, error) {
	f.instant = append(f.instant, expr)
	return f.cand, nil
}
func (f *fakeLeakThanos) Range(_ context.Context, _ string, expr string, from, to time.Time, step time.Duration) ([]ThanosRangeSeries, error) {
	f.ranges = append(f.ranges, expr)
	f.from, f.to, f.step = from, to, step
	return f.rows(from), nil
}

func leakTickSetup(mode string, f func(h float64, i int) float64, limit float64) (*PodMemLeak, *fakeLeakThanos, chstore.MLConfig) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	cfg.MemLeak.Mode = mode
	th := &fakeLeakThanos{clusters: []ThanosCluster{{ID: tCid, Name: "test-cluster"}},
		cand: []ThanosSample{{Labels: map[string]string{"namespace": "shop", "pod": "cart-7f9c-a1"}, Value: 270 * mib}},
		rows: func(from time.Time) []ThanosRangeSeries { return leakRows("shop", "cart-7f9c-a1", from, f, limit, 0) }}
	return &PodMemLeak{th: th, live: fakeOOMLive{tLive()}}, th, cfg
}

func TestPodMemLeakTickSustainAndCost(t *testing.T) {
	for _, mode := range leakModes {
		t.Run(mode, func(t *testing.T) { leakTickSustainAndCost(t, mode) })
	}
}

func leakTickSustainAndCost(t *testing.T, mode string) {
	d, th, cfg := leakTickSetup(mode, func(h float64, i int) float64 { return 512*mib + 45*mib*h + noise(i) }, 1024*mib)
	ctx := context.Background()
	evs, err := d.Tick(ctx, Deps{}, cfg, leakNow)
	if err != nil || len(evs) != 0 {
		t.Fatalf("ilk değerlendirme olay yazmamalı (sürdürme 2): %v %v", evs, err)
	}
	if len(th.instant) != 1 || len(th.ranges) != 1 || th.step != 5*time.Minute || th.to.Sub(th.from) != 6*time.Hour || !th.to.Equal(leakNow) {
		t.Fatalf("maliyet: %d anlık, %d aralık, adım %s, pencere %s–%s", len(th.instant), len(th.ranges), th.step, th.from, th.to)
	}
	// ara tik (15 dk dolmadı): sorgu yok, süren koşu yok → olay yok
	if evs, _ := d.Tick(ctx, Deps{}, cfg, leakNow.Add(5*time.Minute)); len(evs) != 0 || len(th.instant) != 1 {
		t.Fatalf("ara tik sorgu attı ya da olay yazdı: %d", len(th.instant))
	}
	evs, err = d.Tick(ctx, Deps{}, cfg, leakNow.Add(15*time.Minute))
	if err != nil || len(evs) != 1 {
		t.Fatalf("ikinci değerlendirme tek olay: %v %v", evs, err)
	}
	ev := evs[0]
	ex := leakEvidenceOf(ev)
	if ev.Detector != detPodMemLeak || ev.Service != "cart-api" || ev.Code != "cart" || ev.ID != chstore.MLEventID(detPodMemLeak, "cart-api", tWL("cart")) ||
		ex.TotalPods != 4 || ex.LeakPods != 1 || !ex.WouldProblem || ex.WouldPriority != "P3" || ex.Mode != mode {
		t.Errorf("olay %+v kanıt %+v", ev, ex)
	}
	if problem := mode == chstore.MemLeakModeProblem; ex.Problem != problem || (problem && ex.Priority != "P3") || (!problem && ex.Priority != "") {
		t.Errorf("kip %s: problem=%v öncelik %q", mode, ex.Problem, ex.Priority)
	}
	if rep := d.Report()[detPodMemLeak]; rep != "kip "+mode+" · geçen iş yükü 1 · Problem olurdu 1 (P3 1, P2 0) · tavan 0" {
		t.Errorf("öz rapor %q", rep)
	}
	if d.Unmeasured() != nil {
		t.Errorf("sayımlar ölçülemedi notuna girmemeli: %v", d.Unmeasured())
	}
	// ara tik son hali sunar (yaşam döngüsü tik başına)
	if evs, _ := d.Tick(ctx, Deps{}, cfg, leakNow.Add(20*time.Minute)); len(evs) != 1 || evs[0].ID != ev.ID || len(th.instant) != 2 {
		t.Errorf("ara tik: %d olay, %d sorgu", len(evs), len(th.instant))
	}
	// pod restart etti → koşu o değerlendirmede kesilir
	th.rows = func(from time.Time) []ThanosRangeSeries {
		return leakRows("shop", "cart-7f9c-a1", from, func(h float64, i int) float64 { return 512*mib + 45*mib*h }, 1024*mib, 1)
	}
	th.cand = nil
	if evs, _ := d.Tick(ctx, Deps{}, cfg, leakNow.Add(30*time.Minute)); len(evs) != 0 || len(th.ranges) != 3 {
		t.Errorf("restart sonrası olay sürmemeli (süren pod aralık sorgusunda): %d olay, %d aralık", len(evs), len(th.ranges))
	}
}

// Düzleşme: episodeCloseMisses değerlendirme son hal, sonra kesilir.
func TestPodMemLeakFlattenCloses(t *testing.T) {
	d, th, cfg := leakTickSetup(chstore.MemLeakModeProblem, func(h float64, i int) float64 { return 512*mib + 45*mib*h + noise(i) }, 1024*mib)
	ctx := context.Background()
	at := leakNow
	for i := 0; i < 2; i++ {
		_, _ = d.Tick(ctx, Deps{}, cfg, at)
		at = at.Add(15 * time.Minute)
	}
	th.rows = func(from time.Time) []ThanosRangeSeries {
		return leakRows("shop", "cart-7f9c-a1", from, func(h float64, i int) float64 { return 700*mib + noise(i) }, 1024*mib, 0)
	}
	for i := 1; i < episodeCloseMisses; i++ {
		if evs, _ := d.Tick(ctx, Deps{}, cfg, at); len(evs) != 1 {
			t.Fatalf("düzleşme %d: son hal sürmeli, %d olay", i, len(evs))
		}
		at = at.Add(15 * time.Minute)
	}
	if evs, _ := d.Tick(ctx, Deps{}, cfg, at); len(evs) != 0 {
		t.Errorf("%d düzleşme sonra kesilmeli", episodeCloseMisses)
	}
}

// Plato (önbellek ısınması) Problem açmaz; limitsiz sızıntı sinyal olur.
func TestPodMemLeakPlateauAndNoLimit(t *testing.T) {
	d, _, cfg := leakTickSetup(chstore.MemLeakModeProblem, func(h float64, i int) float64 { return 400*mib + 300*mib*(1-math.Exp(-h/0.6)) + noise(i) }, 1024*mib)
	for i := 0; i < 3; i++ {
		if evs, _ := d.Tick(context.Background(), Deps{}, cfg, leakNow.Add(time.Duration(i)*15*time.Minute)); len(evs) != 0 {
			t.Fatalf("plato olay yazdı: %+v", evs)
		}
	}
	d, _, cfg = leakTickSetup(chstore.MemLeakModeProblem, func(h float64, i int) float64 { return 512*mib + 45*mib*h + noise(i) }, 0)
	_, _ = d.Tick(context.Background(), Deps{}, cfg, leakNow)
	evs, _ := d.Tick(context.Background(), Deps{}, cfg, leakNow.Add(15*time.Minute))
	if len(evs) != 1 || !leakSignalOnly(evs[0]) || leakEvidenceOf(evs[0]).SignalReason != leakSigNoLimit {
		t.Fatalf("limitsiz: %+v", evs)
	}
	if ds := decideSvcShadow(evs, nil, nil, chstore.DefaultProblemPriority(), leakNow); len(ds) != 0 {
		t.Errorf("sinyal olayı servis kapısına girdi: %+v", ds)
	}
}

func leakTestEvent(t *testing.T, limitMiB, toMiB, slopeMiB float64) chstore.MLEvent {
	return leakTestEventMode(t, chstore.MemLeakModeProblem, limitMiB, toMiB, slopeMiB)
}

func leakTestEventMode(t *testing.T, mode string, limitMiB, toMiB, slopeMiB float64) chstore.MLEvent {
	t.Helper()
	v := leakV("cart-7f9c-a1", limitMiB, toMiB, slopeMiB)
	start := v.WindowStart
	for i := 0; i <= 72; i++ {
		v.T = append(v.T, start+int64(i)*300)
		v.V = append(v.V, v.FromB+float64(i)/12*v.SlopeBPerH)
	}
	v.FitEndB = v.V[72]
	c := leakCfgMode(mode)
	ws, _, _ := leakGroup(tCid, "test-cluster", []leakVerdict{v}, tLive(), c, nil)
	if len(ws) != 1 {
		t.Fatal("iş yükü yok")
	}
	leakApplyMode(ws, c.ProblemMode())
	cfg := chstore.DefaultMLConfig()
	return leakEvent(ws[0], c, "", cfg, leakNow)
}

// Servis Problem'i: tek başına açar (manşet sızıntı cümlesi, ölçü mem_leak,
// öncelik P3/P2, asla P1); OOM olayı varken yalnız üye.
func TestLeakSvcProblem(t *testing.T) {
	ev := leakTestEvent(t, 1024, 782, 45)
	ds := decideSvcShadow([]chstore.MLEvent{ev}, nil, nil, chstore.DefaultProblemPriority(), leakNow)
	d := ds[ev.ID]
	if !d.WouldOpen || !d.Owner || d.Priority != "P3" {
		t.Fatalf("karar %+v", d)
	}
	ins := svcProblemInputs([]chstore.MLEvent{ev}, ds)
	want := "cart: 4 pod'un 1'inde bellek düzenli artıyor — 6 saatte 512 MiB → 782 MiB (saatte +45 MiB); bu hızla 1 GiB limitine yaklaşık 5,4 saatte ulaşır."
	if len(ins) != 1 || !strings.HasPrefix(ins[0].Desc, want) || ins[0].Metric != chstore.MLMemLeakMetric {
		t.Fatalf("girdi %+v", ins)
	}
	p := newSvcProblem(ins[0])
	p.StartedAt = leakNow.Add(-10 * time.Hour).UnixNano() // 10 sa açık critical: yine P1 değil
	if got, why := chstore.PreviewProblemPriority(p, leakNow.UnixNano(), chstore.DefaultProblemPriority()); got != "P3" || strings.Contains(why, "x threshold") {
		t.Errorf("öncelik %s %q", got, why)
	}
	// limite < 2 sa → P2
	ev2 := leakTestEvent(t, 860, 782, 45)
	if d := decideSvcShadow([]chstore.MLEvent{ev2}, nil, nil, chstore.DefaultProblemPriority(), leakNow)[ev2.ID]; d.Priority != "P2" {
		t.Errorf("P2 bekleniyordu: %+v", d)
	}
	// OOM olayı varken sızıntı yalnız üye: manşet ve öncelik OOM'dan
	oom := oomTestEvent(t, 1, 1, 1, 4) // 15 dk 1, 30 dk 1, 1/4 pod → P2
	evs := []chstore.MLEvent{ev, oom}
	ds = decideSvcShadow(evs, nil, nil, chstore.DefaultProblemPriority(), leakNow)
	ins = svcProblemInputs(evs, ds)
	if len(ins) != 1 || strings.Contains(ins[0].Desc, "düzenli artıyor") || ins[0].Metric != chstore.MLOOMMetric || len(ins[0].Events) != 2 || ds[ev.ID].RuleID != ds[oom.ID].RuleID {
		t.Errorf("üyelik %+v %+v", ins, ds[ev.ID])
	}
}

// Kayıt: sözleşmeden geçer ve replay ucunun okuduğu görünümde (CardRecordView
// → GET /api/ml/{id}/replay "record" → MLRecordChart) bant üst sınırı = limit,
// onset = pencere başı.
func TestLeakRecordRoundTrip(t *testing.T) {
	ev := leakTestEvent(t, 1024, 782, 45)
	out := applyRecordContract(ev, chstore.MLGatesOn)
	if out.PublishState == PublishInvalid {
		_, vs, _ := contractVerdict(ev.Record, false)
		t.Fatalf("kayıt geçersiz: %+v", vs)
	}
	view := CardRecordView(&out, CardInput{})
	if view == nil {
		t.Fatal("replay görünümü boş")
	}
	raw, _ := json.Marshal(map[string]any{"record": view})
	var back struct {
		Record struct {
			OnsetAt    int64 `json:"onsetAt"`
			DetectedAt int64 `json:"detectedAt"`
			Series     struct{ Unit, Kind string }
			Baseline   struct{ Lo, Hi float64 }
			Snapshot   struct {
				T0   int64     `json:"t0"`
				Step uint32    `json:"step"`
				V    []float64 `json:"v"`
				Hi   []float64 `json:"hi"`
			}
			Detector string `json:"detector"`
		} `json:"record"`
	}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	r := back.Record
	start := leakNow.Add(-6 * time.Hour)
	if r.Detector != detPodMemLeak || r.Series.Unit != "bytes" || r.Series.Kind != SeriesKindTrend || r.Baseline.Hi != 1024*mib ||
		r.OnsetAt != start.UnixNano() || r.Snapshot.T0 != start.Unix() || r.Snapshot.Step != 60 || len(r.Snapshot.V) != 361 || r.Snapshot.Hi[0] != 1024*mib {
		t.Errorf("kayıt %+v", r)
	}
	// genel sözleşme: trend dışı kayıtta onset ilk noktada olamaz (kural yerinde)
	var rec EventRecord
	_ = json.Unmarshal([]byte(ev.Record), &rec)
	rec.Series.Kind = ""
	if vs := ValidateRecord(rec); len(vs) == 0 {
		t.Error("trend olmayan kayıt aynı biçimle geçmemeli")
	}
}

// Ayar: varsayılan açık, Settings › ML'den kapatılabilir; eşik varsayılanları.
func TestPodMemLeakSetting(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	d := NewPodMemLeak(nil, nil)
	if !chstore.MLDetectorDefaultOn(detPodMemLeak) || !d.Enabled(cfg) {
		t.Error("varsayılan açık olmalı")
	}
	cfg.Detectors[detPodMemLeak] = false
	if d.Enabled(cfg) {
		t.Error("kapatılabilmeli")
	}
	if c := chstore.NormalizeMLMemLeak(chstore.MLMemLeakSettings{}); c != chstore.DefaultMLMemLeak() || c.LookbackHours != 6 || c.EvalEveryMin != 15 ||
		c.MinGrowthPct != 20 || c.MinGrowthMiB != 100 || c.MinR2 != 0.85 || c.HorizonHours != 24 {
		t.Errorf("varsayılanlar %+v", c)
	}
	if evs, err := d.Tick(context.Background(), Deps{}, cfg, leakNow); evs != nil || err != nil || d.Unmeasured()[detPodMemLeak] == "" {
		t.Error("kaynaksız: sessiz + ölçülemedi notu")
	}
}

// v0.10.2517 — sinyal kipi (varsayılan): problem kipinde P2 Problem olacak
// vaka Problem açmaz, üye olmaz, servis kapısına / grup kuralına girmez (bildirim
// yalnız bunların açılışında gider); ne olurdu kanıtta ve durum satırında.
func TestLeakSignalModeNoProblem(t *testing.T) {
	p2 := leakTestEventMode(t, chstore.MemLeakModeProblem, 860, 782, 45)
	if d := decideSvcShadow([]chstore.MLEvent{p2}, nil, nil, chstore.DefaultProblemPriority(), leakNow)[p2.ID]; !d.WouldOpen || d.Priority != "P2" {
		t.Fatalf("problem kipinde P2 Problem beklenirdi: %+v", d)
	}
	ev := leakTestEventMode(t, chstore.MemLeakModeSignal, 860, 782, 45)
	if !leakSignalOnly(ev) || !groupExcluded(ev) {
		t.Fatal("sinyal kipi olayı yalnız sinyal olmalı")
	}
	ds := decideSvcShadow([]chstore.MLEvent{ev}, nil, nil, chstore.DefaultProblemPriority(), leakNow)
	if len(ds) != 0 || len(svcProblemInputs([]chstore.MLEvent{ev}, ds)) != 0 {
		t.Fatalf("sinyal kipinde Problem / üyelik: %+v", ds)
	}
	// bir servis Problem'i varken de üye olmaz
	oom := oomTestEvent(t, 1, 1, 1, 4)
	ds = decideSvcShadow([]chstore.MLEvent{ev, oom}, nil, nil, chstore.DefaultProblemPriority(), leakNow)
	if _, member := ds[ev.ID]; member {
		t.Error("sinyal kipi olayı servis Problem'ine üye oldu")
	}
	ex := leakEvidenceOf(ev)
	if ex.Problem || ex.Priority != "" || !ex.WouldProblem || ex.WouldPriority != "P2" || ex.Mode != chstore.MemLeakModeSignal {
		t.Errorf("kanıt %+v", ex)
	}
	var rec EventRecord
	_ = json.Unmarshal([]byte(ev.Record), &rec)
	want := "Sinyal kipinde: Problem açılmaz — Problem olurdu (P2: bellek bu hızla limite yaklaşık 1,7 saatte ulaşır (limitin %91'i dolu))"
	if len(rec.Evidence) == 0 || rec.Evidence[0].Summary != want {
		t.Errorf("durum satırı %+v", rec.Evidence)
	}
	if out := applyRecordContract(ev, chstore.MLGatesOn); out.PublishState == PublishInvalid {
		t.Error("sinyal kipi kaydı geçersiz")
	}
	w, ok := leakWhy([]chstore.MLEvent{ev}, true)
	if !ok || w.Code != WhyLeakSignalMode || w.WouldBe != "problem" || w.Priority != "P2" || w.EtaH == 0 {
		t.Errorf("Sinyaller durumu %+v", w)
	}
	// limitsiz: sinyal kalırdı (neden kodu)
	nl := leakTestEventMode(t, chstore.MemLeakModeSignal, 0, 782, 45)
	if w, _ := leakWhy([]chstore.MLEvent{nl}, true); w.WouldBe != "signal" || w.Reason != "no_limit" {
		t.Errorf("limitsiz durum %+v", w)
	}
	var rec2 EventRecord
	_ = json.Unmarshal([]byte(nl.Record), &rec2)
	if rec2.Evidence[0].Summary != "Sinyal kipinde: Problem açılmaz — sinyal kalırdı (limit yok: bellek limiti tanımlı değil)" {
		t.Errorf("limitsiz satır %q", rec2.Evidence[0].Summary)
	}
}

// Kip ayarı: varsayılan signal; alan yok → signal; açık problem kaydet / oku
// gidiş-dönüşünde kalır.
func TestPodMemLeakModeSetting(t *testing.T) {
	if chstore.DefaultMLConfig().MemLeak.Mode != chstore.MemLeakModeSignal {
		t.Error("varsayılan signal olmalı")
	}
	var missing chstore.MLConfig
	_ = json.Unmarshal([]byte(`{"enabled":true,"memLeak":{"lookbackHours":6}}`), &missing)
	if n := chstore.NormalizeMLConfig(missing); n.MemLeak.Mode != chstore.MemLeakModeSignal || n.MemLeak.ProblemMode() {
		t.Errorf("alan yok → signal: %q", n.MemLeak.Mode)
	}
	cfg := chstore.DefaultMLConfig()
	cfg.MemLeak.Mode = chstore.MemLeakModeProblem
	raw, _ := json.Marshal(chstore.NormalizeMLConfig(cfg))
	var back chstore.MLConfig
	_ = json.Unmarshal(raw, &back)
	if n := chstore.NormalizeMLConfig(back); n.MemLeak.Mode != chstore.MemLeakModeProblem {
		t.Errorf("problem kalıcı değil: %q", n.MemLeak.Mode)
	}
	if cfg.ConfigHash() == chstore.DefaultMLConfig().ConfigHash() {
		t.Error("kip ConfigHash'e girmeli")
	}
}
