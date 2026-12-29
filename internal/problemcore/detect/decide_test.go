package detect

// ml/impact_rule_test.go'dan kopya. Hata ölçüsünde havuz örneklerden kurulur
// (poolOf): eski kural havuza bakmaz, yenisi aynı veriden havuz da ister.

import (
	"math"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

func mins(load float64, vals ...float64) []Sample {
	out := make([]Sample, len(vals))
	for i, x := range vals {
		out[i] = Sample{Value: x, Load: load, Failed: x * load, OK: !math.IsNaN(x)}
	}
	return out
}

// poolOf — son 5 ölçülmüş dakikanın yük ağırlıklı havuzu.
func poolOf(samples []Sample, base float64) Pool {
	var p Pool
	for _, s := range samples[max(0, len(samples)-window):] {
		if !measured(s) {
			continue
		}
		p.Calls += s.Load
		p.Failed += s.Value * s.Load
	}
	if p.Calls > 0 {
		p.OK, p.Value = true, p.Failed/p.Calls
		p.Expected = math.Max(base, 0.001) * p.Calls
	}
	return p
}

func TestThreshold(t *testing.T) {
	for _, m := range []string{problemcore.MErr, problemcore.MDepErr} {
		fr, _ := RuleOf(m)
		for _, c := range []struct{ base, want float64 }{
			{0, 0.01},
			{0.004, 0.014},
			{0.05, 0.075},
			{-1, 0.01},
			{math.NaN(), 0.01},
		} {
			if got := fr.threshold(c.base); math.Abs(got-c.want) > 1e-9 {
				t.Errorf("%s taban=%v: %v, beklenen %v", m, c.base, got, c.want)
			}
		}
	}
	for _, c := range []struct {
		measure    string
		base, want float64
	}{
		{problemcore.MMedian, 120, 220},
		{problemcore.MMedian, 400, 600},
		{problemcore.MP90, 500, 1500},
		{problemcore.MP90, 1200, 2400},
		{problemcore.MDepLat, 20, 120},
		{problemcore.MDepLat, 300, 600},
		{problemcore.MLag, 0, 1000},
		{problemcore.MLag, 4000, 8000},
	} {
		r, ok := RuleOf(c.measure)
		if got := r.threshold(c.base); !ok || got != c.want {
			t.Errorf("%s taban=%v: %v, beklenen %v", c.measure, c.base, got, c.want)
		}
	}
	for _, m := range []string{problemcore.MLoad, problemcore.MLagCut, "x"} {
		if _, ok := RuleOf(m); ok {
			t.Errorf("%s: eşik kuralı olmamalı", m)
		}
	}
}

func TestDecide(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		name    string
		measure string
		samples []Sample
		base    float64
		fire    bool
		clear   bool
		viol    int
		onset   int
	}{
		{"5'te 3 ihlal, son örnek ihlal → olay", problemcore.MErr, mins(100, 0.002, 0.03, 0.001, 0.04, 0.05), 0.002, true, false, 3, 1},
		{"5'te 2 ihlal → olay değil", problemcore.MErr, mins(100, 0.002, 0.002, 0.001, 0.04, 0.05), 0.002, false, false, 2, 3},
		{"3 ihlal ama son örnek düzelmiş → olay değil", problemcore.MErr, mins(100, 0.03, 0.04, 0.05, 0.002, 0.001), 0.002, false, false, 3, 0},
		{"yük kapısı: dakikada 10 istek altı ihlal sayılmaz", problemcore.MErr, mins(4, 0.5, 0.5, 0.5, 0.5, 0.5), 0, false, false, 0, -1},
		{"yüksek taban: %5 → %7 yetmez (+%50 şartı)", problemcore.MErr, mins(100, 0.07, 0.07, 0.07, 0.07, 0.07), 0.05, false, true, 0, -1},
		// Aynı oran, 1.000 istek/dk: 100 istek/dk'da havuz 40'a karşı 25 beklenen
		// eder, p < 1e-6 olmaz (TestDecideTailNeedsVolume).
		{"yüksek taban: %5 → %8 olay", problemcore.MErr, mins(1000, 0.08, 0.08, 0.08, 0.08, 0.08), 0.05, true, false, 5, 0},
		{"pencere temiz → kapanabilir", problemcore.MErr, mins(100, 0.001, 0.002, 0.001, 0, 0.001), 0.002, false, true, 0, -1},
		{"eksik dakika temiz saymaz", problemcore.MErr, mins(100, 0.001, nan, 0.001, 0, 0.001), 0.002, false, false, 0, -1},
		{"eksik dakika ihlal de saymaz", problemcore.MErr, mins(100, nan, nan, 0.05, 0.05, nan), 0, false, false, 2, 2},
		{"yalnız son 5 örnek okunur", problemcore.MErr, mins(100, 0.9, 0.9, 0.9, 0.001, 0.001, 0.001, 0.001, 0.001), 0, false, true, 0, -1},
		{"lag: 2 kat ve taban üstü", problemcore.MLag, mins(0, 500, 9000, 9500, 12000, 15000), 4000, true, false, 4, 1},
		{"lag: etki tabanının altı olay değil", problemcore.MLag, mins(0, 900, 900, 900, 900, 900), 0, false, true, 0, -1},
		{"en yavaş %10: 2 kat ve +1 sn", problemcore.MP90, mins(50, 800, 2600, 2700, 3000, 2900), 1200, true, false, 4, 1},
		{"ölçüm yok", problemcore.MErr, mins(100, nan, nan), 0, false, false, 0, -1},
		{"bilinmeyen ölçü ateşlemez", "x", mins(100, 1, 1, 1, 1, 1), 0, false, false, 0, -1},
	} {
		v := Decide(c.measure, c.samples, c.base, poolOf(c.samples, c.base))
		if v.Fire != c.fire || v.Clear != c.clear || v.Violations != c.viol || v.Onset != c.onset {
			t.Errorf("%s: fire=%v clear=%v ihlal=%d onset=%d (%s); beklenen fire=%v clear=%v ihlal=%d onset=%d",
				c.name, v.Fire, v.Clear, v.Violations, v.Onset, v.Reason, c.fire, c.clear, c.viol, c.onset)
		}
		if v.Fire != (v.Reason == "") {
			t.Errorf("%s: neden yalnız olay yokken yazılır: fire=%v %q", c.name, v.Fire, v.Reason)
		}
	}
}

func TestDecidePeakAndObserved(t *testing.T) {
	s := mins(100, 0.02, 0.09, 0.04, 0.03, 0.05)
	v := Decide(problemcore.MErr, s, 0, poolOf(s, 0))
	if !v.Fire || v.Peak != 0.09 || v.Observed != 0.05 || v.Threshold != 0.01 || v.Measured != 5 {
		t.Fatalf("tepe / son değer / eşik: %+v", v)
	}
}

// Eski kural %5 → %8'i 100 istek/dk'da açardı; güven şartı açmaz. Aynı artış
// hacimle birlikte açılır.
func TestDecideTailNeedsVolume(t *testing.T) {
	for load, fire := range map[float64]bool{100: false, 1000: true} {
		s := mins(load, 0.08, 0.08, 0.08, 0.08, 0.08)
		if v := Decide(problemcore.MErr, s, 0.05, poolOf(s, 0.05)); v.Fire != fire || v.Violations != 5 {
			t.Errorf("yük %v: %+v", load, v)
		}
	}
}

// Üç şartın her biri tek başına durdurur.
func TestDecideErrorConditions(t *testing.T) {
	s := mins(100, 0.08, 0.08, 0.08, 0.08, 0.08)
	good := Pool{Value: 0.08, Calls: 500, Failed: 40, Expected: 1, OK: true}
	with := func(f func(*Pool)) Pool { p := good; f(&p); return p }
	for _, c := range []struct {
		name string
		pool Pool
		fire bool
	}{
		{"üçü de sağlanıyor", good, true},
		{"havuz ölçülmedi", with(func(p *Pool) { p.OK = false }), false},
		{"havuz NaN", with(func(p *Pool) { p.Value = math.NaN() }), false},
		{"havuz eşiğin altında", with(func(p *Pool) { p.Value = 0.009 }), false},
		{"4 başarısız istek", with(func(p *Pool) { p.Failed, p.Expected = 4, 0.01 }), false},
		{"rastlantıyla açıklanır", with(func(p *Pool) { p.Expected = 30 }), false},
		{"beklenti 0", with(func(p *Pool) { p.Expected = 0 }), false},
		{"beklenti eksi", with(func(p *Pool) { p.Expected = -1 }), false},
		{"beklenti NaN", with(func(p *Pool) { p.Expected = math.NaN() }), false},
	} {
		for _, m := range []string{problemcore.MErr, problemcore.MDepErr} {
			if v := Decide(m, s, 0, c.pool); v.Fire != c.fire || v.Fire != (v.Reason == "") {
				t.Errorf("%s %s: %+v", m, c.name, v)
			}
		}
	}
	// 10 istek/dk'da 1 hata
	one := mins(10, 0, 0, 0, 0, 0.1)
	if v := Decide(problemcore.MErr, one, 0, poolOf(one, 0)); v.Fire {
		t.Errorf("10 istek/dk'da 1 hata: %+v", v)
	}
}

func TestUnmeasuredNeitherViolationNorClean(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		name string
		s    []Sample
		run  int
	}{
		{"hepsi temiz", mins(100, 0, 0, 0, 0, 0, 0, 0), 7},
		{"ihlalden sonra 2 temiz", mins(100, 0, 0.5, 0.5, 0, 0), 2},
		{"sondaki boşluk atlanır", mins(100, 0, 0.5, 0, 0, nan), 2},
		{"aradaki boşluk keser", mins(100, 0, 0, nan, 0, 0), 2},
		{"son dakika ihlal", mins(100, 0, 0, 0, 0, 0.5), 0},
		{"ölçüm yok", mins(100, nan, nan), 0},
	} {
		if v := Decide(problemcore.MErr, c.s, 0, poolOf(c.s, 0)); v.CleanRun != c.run {
			t.Errorf("%s: temiz dakika %d, beklenen %d", c.name, v.CleanRun, c.run)
		}
	}
	// Yük kapısına takılan yüksek dakika: ihlal değil, temiz de değil.
	s := mins(100, 0, 0, 0, 0, 0.5)
	s[4].Load = 3
	if v := Decide(problemcore.MErr, s, 0, poolOf(s, 0)); v.Violations != 0 || v.Clear || v.CleanRun != 0 || v.Measured != 5 {
		t.Errorf("az yüklü yüksek dakika: %+v", v)
	}
	blind := mins(100, nan, nan, nan, nan, nan)
	if v := Decide(problemcore.MErr, blind, 0, Pool{}); v.Fire || v.Clear || v.Hold || v.Measured != 0 || Emit(v, true) {
		t.Errorf("ölçülmemiş pencere: %+v", v)
	}
}

// 60 istek/dk'da tek başarısız istek dakikayı eşiğin (%1,2) üstüne çıkarır; beş
// dakikanın havuzu temizse olay kapanır. Arıza dakikası penceredeyken kapanmaz;
// tek başarısız istek rastlantıdır, temiz dakika sayımını kesmez.
func TestLowTrafficNoiseDoesNotBlockClose(t *testing.T) {
	const one = 1.0 / 60
	s := mins(60, 0.6, 0, one, 0, one, 0)
	if v := Decide(problemcore.MErr, s, 0.002, poolOf(s, 0.002)); !v.Clear || v.CleanRun != window || v.Fire {
		t.Errorf("gürültülü temiz pencere: %+v", v)
	}
	s = mins(60, 0.6, 0.6, 0, one, 0, 0)
	if v := Decide(problemcore.MErr, s, 0.002, poolOf(s, 0.002)); v.Clear || v.CleanRun != 4 {
		t.Errorf("arıza pencerede: %+v", v)
	}
	s = mins(60, 0, math.NaN(), one, 0, 0)
	if v := Decide(problemcore.MErr, s, 0.002, poolOf(s, 0.002)); v.Clear {
		t.Errorf("eksik ölçülmüş pencere: %+v", v)
	}
}

func TestDecideAbsolute(t *testing.T) {
	for _, c := range []struct {
		name        string
		pool        Pool
		fire, clear bool
	}{
		{"%20 ve 30 başarısız", Pool{Value: 0.2, Calls: 150, Failed: 30, OK: true}, true, false},
		{"29 başarısız", Pool{Value: 0.5, Calls: 58, Failed: 29, OK: true}, false, false},
		{"%19", Pool{Value: 0.19, Calls: 1000, Failed: 190, OK: true}, false, true},
		{"yeni servis %100, 60 istek/dk", Pool{Value: 1, Calls: 300, Failed: 300, OK: true}, true, false},
		{"ölçülmedi", Pool{Value: 1, Calls: 300, Failed: 300}, false, false},
		{"istek yok", Pool{OK: true}, false, false},
	} {
		v := DecideAbsolute(c.pool)
		if v.Fire != c.fire || v.Clear != c.clear || v.Fire != (v.Reason == "") || Emit(v, true) != c.fire {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
}

func TestRunStart(t *testing.T) {
	end := time.Unix(1_800_000_000, 0)
	at := func(minAgo int64) int64 { return (end.Unix() - minAgo*60) * 1e9 }
	for _, c := range []struct {
		n, onset   int
		open, want int64
	}{
		{5, 0, 0, at(5)},
		{5, 3, 0, at(2)},
		{5, -1, 0, at(1)},
		{5, 3, at(9), at(9)},
		{5, 0, at(1), at(5)},
		{10, 0, 0, at(10)},
	} {
		if got := RunStart(end, c.n, c.onset, c.open); got != c.want {
			t.Errorf("n=%d onset=%d açık=%d: %d, beklenen %d", c.n, c.onset, c.open, got, c.want)
		}
	}
}

func TestEndpointEligible(t *testing.T) {
	for _, c := range []struct {
		route, svc float64
		want       bool
	}{
		{10, 1000, true}, {9.9, 100, false}, {10, 1001, false}, {60, 6000, true},
		{50, 0, true}, {5, 0, false}, {math.NaN(), 100, false},
	} {
		if got := EndpointEligible(c.route, c.svc); got != c.want {
			t.Errorf("%v / %v: %v", c.route, c.svc, got)
		}
	}
}
