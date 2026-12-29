package detect

import (
	"math"
	"testing"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// at — m. dakikanın sonunda çağıranın gördüğü son 10 örnek.
func at(series []float64, m int) []Sample { return mins(0, series[max(0, m-lagWindow+1):m+1]...) }

func TestLagSmall(t *testing.T) {
	s := mins(0, 0, 0, 0, 0, 0, 12, 12, 12, 12, 12)
	for _, ok := range []bool{false, true} {
		if v := Lag(s, 0, 0, 100, ok); v.Fire || !v.Clear {
			t.Errorf("0 → 12: %+v", v)
		}
	}
}

// 5 dakikada 1.000 → 40.000, 10 dakikada eriyen dalga hiçbir dakikada ateşlemez;
// hız ister bilinsin ister bilinmesin.
func TestLagWaveSilent(t *testing.T) {
	const consume = 4000.0
	var series, produce []float64
	for m := 0; m <= 5; m++ {
		series, produce = append(series, 1000+39000*float64(m)/5), append(produce, consume+39000.0/5)
	}
	for m := 1; m <= 10; m++ {
		series, produce = append(series, 40000-4000*float64(m)), append(produce, 0)
	}
	for m := 0; m < 10; m++ {
		series, produce = append(series, 0), append(produce, 0)
	}
	for m := range series {
		for _, ok := range []bool{false, true} {
			if v := Lag(at(series, m), 0, consume, produce[m], ok); v.Fire {
				t.Errorf("dakika %d hız=%v: %+v", m, ok, v)
			}
		}
	}
}

// 50.000 → 49.900: azalma dakikada %2'nin altında. 10 dakika dolmadan değil, dolunca.
func TestLagStuck(t *testing.T) {
	series := []float64{0, 0, 0}
	for m := 0; m < 11; m++ {
		series = append(series, 50000-10*float64(m))
	}
	for m := range series {
		v := Lag(at(series, m), 0, 0, 0, false)
		if want := m >= 12; v.Fire != want {
			t.Errorf("birikmenin %d. dakikası: %+v", m-2, v)
		}
		if v.Fire && v.Onset != 0 && m == 12 {
			t.Errorf("başlangıç birikmenin ilk dakikası olmalı: %+v", v)
		}
	}
}

func TestLagRules(t *testing.T) {
	nan := math.NaN()
	flat := func(v float64) []Sample { return mins(0, v, v, v, v, v, v, v, v, v, v) }
	for _, c := range []struct {
		name             string
		s                []Sample
		base             float64
		consume, produce float64
		ok, fire         bool
	}{
		{"hız: net erime 50 dk → 3. ihlalde açar", mins(0, 0, 0, 0, 0, 0, 0, 0, 50000, 50000, 50000), 0, 2000, 1000, true, true},
		{"hız: net erime 5 dk → açmaz", mins(0, 0, 0, 0, 0, 0, 0, 0, 5000, 5000, 5000), 0, 2000, 1000, true, false},
		{"hız: tüketici durdu → açar", mins(0, 0, 0, 0, 0, 0, 0, 1000, 2000, 3000, 4000), 0, 0, 1000, true, true},
		{"hız bozuk → süren birikme yolu", mins(0, 0, 0, 0, 0, 0, 0, 0, 5000, 5000, 5000), 0, nan, 1000, true, false},
		{"hızlı erime görünse de 10 dk'dır birikiyor → açar", flat(5000), 0, 9000, 1000, true, true},
		{"taban 5.000: 9.000 eşiğin altında", flat(9000), 5000, 0, 1000, true, false},
		{"yavaş azalma, erime > 10 dk → açar", mins(0, 100000, 97000, 94000, 91000, 88000, 85000, 82000, 79000, 76000, 73000), 0, 0, 0, false, true},
		{"iki ölçülmemiş dakika engellemez", mins(0, 5000, 5000, nan, 5000, 5000, 5000, nan, 5000, 5000, 5000), 0, 0, 0, false, true},
		{"dört ölçülmemiş dakika → karar yok", mins(0, 5000, nan, nan, nan, nan, 5000, 5000, 5000, 5000, 5000), 0, 0, 0, false, false},
		{"arada temiz dakika → 10 dk dolmadı", mins(0, 5000, 5000, 5000, 500, 5000, 5000, 5000, 5000, 5000, 5000), 0, 0, 0, false, false},
	} {
		v := Lag(c.s, c.base, c.consume, c.produce, c.ok)
		if v.Fire != c.fire || v.Fire != (v.Reason == "") {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
	// Açık olay: eriyen ama hâlâ eşiğin üstündeki lag uzatır, 5 temiz dakika kapatır.
	if v := Lag(mins(0, 50000, 45000, 40000, 35000, 30000, 25000, 20000, 15000, 10000, 5000), 0, 0, 0, false); v.Fire || !Emit(v, true) || v.Clear {
		t.Errorf("eriyen lag: %+v", v)
	}
	if v := Lag(mins(0, 5000, 5000, 5000, 5000, 5000, 0, 0, 0, 0, 0), 0, 0, 0, false); !v.Clear || Emit(v, true) || v.CleanRun != 5 {
		t.Errorf("kapanış: %+v", v)
	}
}

// Tepenin döndüğü dakikada net hız karışıktır: 38.200 kayıt 2.000/dk net hızla 19
// dakika görünür, bir dakika sonra gerçek hız 9 dakikadan kısa çıkar.
func TestLagTurningMinuteWaits(t *testing.T) {
	up := []float64{0, 200, 200, 200, 200, 7000, 15000, 23000, 31000, 39000}
	if v := Lag(mins(0, append(up, 38200)...), 200, 6000, 4000, true); v.Fire {
		t.Errorf("dönüş dakikası: %+v", v)
	}
	if v := Lag(mins(0, append(up, 38200, 34200)...), 200, 6000, 2000, true); v.Fire {
		t.Errorf("iniş: %+v", v)
	}
	if v := Lag(mins(0, append(up, 38200, 37200)...), 200, 6000, 5000, true); !v.Fire {
		t.Errorf("yavaş iniş ikinci dakikada açmalı: %+v", v)
	}
}

// Tepede düzlük ve iki tepe: hız her dakika lag'ın kendi değişiminden. Dalga
// hiçbir dakikada ateşlemez; aynı tepe erimeden kalırsa ateşler.
func TestLagWaveShapes(t *testing.T) {
	const consume = 5000.0
	for name, series := range map[string][]float64{
		"düzlük":         {200, 200, 200, 7500, 15000, 22500, 30000, 30050, 29950, 28700, 25000, 21300, 17500, 13800, 10000, 6300, 2500, 200, 200},
		"iki tepe":       {200, 200, 200, 7000, 14000, 20000, 16000, 12000, 14500, 17000, 19500, 22000, 21500, 19000, 16300, 13500, 10800, 8000, 5300, 2500, 200},
		"yavaş iki tepe": {200, 200, 200, 3000, 9000, 20000, 18000, 14000, 12000, 13000, 15000, 18000, 21000, 22000, 18000, 14000, 9000, 4000, 200},
	} {
		for m := 2; m < len(series); m++ {
			if v := Lag(at(series, m), 200, consume, consume+series[m]-series[m-1], true); v.Fire {
				t.Errorf("%s, dakika %d: %+v", name, m, v)
			}
		}
	}
	stuck := []float64{200, 200, 7500, 15000, 30000, 30050, 29950, 30000, 29990, 30020, 30000, 30010, 29980, 30000}
	fired := false
	for m := 2; m < len(stuck); m++ {
		fired = fired || Lag(at(stuck, m), 200, consume, consume+stuck[m]-stuck[m-1], true).Fire
	}
	if !fired {
		t.Error("erimeyen tepe ateşlemedi")
	}
}

func TestLagCut(t *testing.T) {
	cut := func(last float64, missing int) []Sample {
		s := mins(0, 3000, last)
		return append(s, make([]Sample, missing)...)
	}
	v := LagCut(cut(4000, 10), false)
	if !v.Fire || v.Observed != 4000 || v.Onset != 2 || v.Violations != 10 || v.Reason != "" {
		t.Errorf("seri kesildi, son lag 4.000: %+v", v)
	}
	if v := LagCut(cut(4000, 10), true); v.Fire || Emit(v, true) {
		t.Errorf("batch: %+v", v)
	}
	if v := LagCut(cut(4000, 9), false); v.Fire || !Emit(v, true) {
		t.Errorf("9 dakika: %+v", v)
	}
	if v := LagCut(cut(0, 30), false); v.Fire || Emit(v, true) {
		t.Errorf("son lag 0: %+v", v)
	}
	if v := LagCut(make([]Sample, 12), false); v.Fire || !Emit(v, true) {
		t.Errorf("son lag bilinmiyor: %+v", v)
	}
	if v := LagCut(nil, false); v.Fire || v.Clear || v.Hold {
		t.Errorf("örnek yok: %+v", v)
	}
	back := append(cut(4000, 10), mins(0, 10, 10, 10, 10)...)
	if v := LagCut(back, false); v.Fire || v.Clear || Emit(v, true) {
		t.Errorf("4 dakika döndü: %+v", v)
	}
	if v := LagCut(append(back, mins(0, 10)...), false); !v.Clear || v.CleanRun != 5 {
		t.Errorf("5 dakika döndü: %+v", v)
	}
}

func TestLoadShift(t *testing.T) {
	nan := math.NaN()
	for _, c := range []struct {
		name        string
		s           []Sample
		expected    float64
		profile     string
		fire, clear bool
		threshold   float64
	}{
		{"düşüş", mins(0, 100, 40, 40, 30, 0, 50), 100, "", true, false, 50},
		{"artış", mins(0, 200, 250, 300, 210, 200), 100, "", true, false, 200},
		{"batch artışı değerlendirilmez", mins(0, 1000, 1000, 1000, 1000, 1000), 100, "batch", false, false, 0},
		{"batch düşüşü değerlendirilmez", mins(0, 0, 0, 0, 0, 0), 100, "batch", false, false, 0},
		{"taban 5 dk'da 100 isteğin altında", mins(0, 0, 0, 0, 0, 0), 19, "", false, false, 0},
		{"taban bilinmiyor", mins(0, 0, 0, 0, 0, 0), nan, "", false, false, 0},
		{"4 dakika yetmez", mins(0, 100, 0, 0, 0, 0), 100, "", false, false, 50},
		{"ölçülmemiş dakika düşüş değil", mins(0, 0, 0, nan, 0, 0), 100, "", false, false, 50},
		{"olağan", mins(0, 90, 110, 60, 190, 100), 100, "", false, true, 50},
		{"iki yön karışmaz", mins(0, 300, 300, 0, 0, 0), 100, "", false, false, 50},
		{"ölçüm yok", mins(0, nan, nan, nan, nan, nan), 100, "", false, false, 50},
	} {
		v := LoadShift(c.s, c.expected, c.profile)
		if v.Fire != c.fire || v.Clear != c.clear || v.Threshold != c.threshold || v.Fire != (v.Reason == "") {
			t.Errorf("%s: %+v", c.name, v)
		}
	}
	if _, ok := RuleOf(problemcore.MLoad); ok {
		t.Error("yük eşik kuralıyla değil LoadShift ile yargılanır")
	}
}
