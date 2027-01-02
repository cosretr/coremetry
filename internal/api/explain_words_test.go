package api

// explain_words_test.go — gerçek küçük model denemesinin (2027-01-02) dört
// yorum hatası: 153–1765 ms'ye "stabil", 3,90 katına "%390 artış", 196 dk
// önceki deploy'a "tetikledi" ve iki serinin saatini birleştirme. Anlamı artık
// sunucu yazar; testler o sözleri pinler. Adlar sentetik.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/copilot"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func hwSeries(name string, vals ...float64) []chstore.SpanMetricSeries {
	s := chstore.SpanMetricSeries{GroupKey: []string{name}}
	for i, v := range vals {
		s.Points = append(s.Points, chstore.SpanMetricPoint{Time: int64(i) * int64(30*time.Second), Value: v})
	}
	return []chstore.SpanMetricSeries{s}
}

// hwFrame — hwSeries'in n dilimi (30 sn, epoch 0'dan) tam dilim sayılır.
func hwFrame(n int) healthFrame {
	return healthFrameOf(time.Unix(0, 0), time.Unix(int64(n)*30, 0), 30)
}

func TestHealthSeriesShapeTR(t *testing.T) {
	for _, c := range []struct {
		name   string
		vals   []float64
		points bool
		want   string
	}{
		{"geniş aralık", []float64{153, 1765, 400, 548}, false, "oynak"},
		{"dar aralık", []float64{200, 180, 260, 200, 210, 205}, false, "düz"},
		{"sabit", []float64{5, 5, 5}, false, "düz"},
		{"düzenli artış", []float64{200, 220, 240, 260, 280, 300}, false, "yükseliyor"},
		{"düzenli düşüş", []float64{300, 280, 260, 240, 220, 200}, false, "düşüyor"},
		{"istek artışı", []float64{600, 660, 720, 780, 840, 900}, false, "yükseliyor"},
		{"hata %20 → %32", []float64{20, 22, 25, 27, 30, 32}, true, "yükseliyor"},
		{"yüksek oranda salınan hata", []float64{30, 45, 30, 45, 30, 45}, true, "oynak"},
		{"küçük hata oranı oynaması", []float64{0.1, 0.6, 0.1, 0.1}, true, "düz"},
		{"büyük hata oranı oynaması", []float64{0, 66.7, 0, 5}, true, "oynak"},
		{"tek nokta", []float64{500}, false, "eğilim için yeterli dilim yok"},
		{"iki nokta", []float64{500, 510}, false, "eğilim için yeterli dilim yok"},
	} {
		if got := healthSeriesShapeTR(c.vals, c.points); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHealthNumbersKeepMeaning(t *testing.T) {
	for v, want := range map[float64]string{0: "0", 0.02: "0,02", 0.037: "0,037", 0.5: "0,5", 5.5: "5,5", 41.7: "42", 0.0667: "0,067"} {
		if got := healthNum(v); got != want {
			t.Errorf("healthNum(%v) = %q, want %q", v, got, want)
		}
	}
	for v, want := range map[float64]string{99.6: "99,6", 99.999: "99,99", 100: "100", 66.67: "67", 0.04: "0,04"} {
		if got := healthPct(v); got != want {
			t.Errorf("healthPct(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestHealthSeriesWordsTR(t *testing.T) {
	rps := hwSeries("PayApi.Authorize", 0.3, 0.4, 1.0/3)
	errs := hwSeries("PayApi.Authorize", 0, 66.67, 40)
	p99 := hwSeries("PayApi.Authorize", 153, 1765, 548)
	has := func(name, got string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q yok:\n%s", name, w, got)
			}
		}
	}
	hasNot := func(name, got string, gone ...string) {
		t.Helper()
		for _, w := range gone {
			if strings.Contains(got, w) {
				t.Errorf("%s: %q olmamalı:\n%s", name, w, got)
			}
		}
	}
	has("temel", healthSeriesWordsTR(rps, errs, p99, hwFrame(3)),
		"PayApi.Authorize p99: 153 ile 1765 ms arasında, ortalama 822 ms, son 548 ms; oynak.",
		"PayApi.Authorize hata oranı: %0 ile %67 arasında, dilimlerin ortalaması %36, son %40; oynak. AZ İSTEK: son oran 30 saniyelik tek dilimden; o dilimde 10 istek var, hatalı olan 4. Tek bir istek bu oranı yaklaşık 10 puan değiştirir.",
		"PayApi.Authorize istek: dakikada 18 ile 24 arasında, ortalama 21, son 20; düz.")
	// Yeterli istek, bilinmeyen dilim ya da eşi olmayan operasyon → az-istek cümlesi yok.
	for name, txt := range map[string]string{
		"yeterli istek":    healthSeriesWordsTR(hwSeries("a", 5, 5), hwSeries("a", 1, 9), nil, hwFrame(2)),
		"dilim bilinmez":   healthSeriesWordsTR(rps, errs, p99, healthFrame{}),
		"istek serisi yok": healthSeriesWordsTR(nil, errs, nil, hwFrame(3)),
		// Önceki dilimler seyrek ama SON dilimde 150 istek var: gerçek çöküş önemsizleşmez.
		"son dilim dolu": healthSeriesWordsTR(hwSeries("a", 0.1, 0.1, 0.1, 5), hwSeries("a", 0, 0, 0, 100), nil, hwFrame(4)),
	} {
		hasNot(name, txt, "AZ İSTEK")
		has(name, txt, "hata oranı")
	}
	// Her dilimde 15 istek, hepsi hatalı: sayı söylenir, "bozulma yok" denmez.
	all := healthSeriesWordsTR(hwSeries("a", 0.5, 0.5, 0.5, 0.5), hwSeries("a", 100, 100, 100, 100), nil, hwFrame(4))
	has("hepsi hatalı", all, "Hata istek gelen her dilimde var.", "15 istek var, hatalı olan 15")
	hasNot("hepsi hatalı", all, "bozulma göstermez")

	has("sıfır seri", healthSeriesWordsTR(nil, hwSeries("SELECT X", 0, 0), nil, hwFrame(2)), "SELECT X hata oranı: pencere boyunca %0.")
	if got := healthSeriesWordsTR(nil, nil, nil, hwFrame(3)); got != "" {
		t.Errorf("serisiz blok boş olmalı: %q", got)
	}
	if !strings.Contains(copilot.SystemPromptServiceHealth(), `"OPERASYON SERİLERİ"`) {
		t.Error("istem bloğu adıyla anmalı")
	}
}

// Pencere dilime hizalı değil: ilk ve son dilim yarım, hızları düşük çıkar.
func TestHealthWordsSkipPartialBuckets(t *testing.T) {
	rps := hwSeries("GET /a", 30, 100, 100, 100, 100, 16.7)
	f := healthFrameOf(time.Unix(21, 0), time.Unix(155, 0), 30)
	if f.buckets() != 4 {
		t.Fatalf("tam dilim %d, want 4", f.buckets())
	}
	if got := healthSeriesWordsTR(rps, nil, nil, f); !strings.Contains(got, "GET /a istek: dakikada 6000 ile 6000 arasında, ortalama 6000, son 6000; düz.") {
		t.Errorf("yarım dilim hükme girdi:\n%s", got)
	}
	// Hizalı pencerede hiçbir dilim elenmez.
	if f := healthFrameOf(time.Unix(0, 0), time.Unix(180, 0), 30); f.buckets() != 6 {
		t.Errorf("hizalı pencere %d, want 6", f.buckets())
	}
}

// Sorgu isteksiz dilimi döndürmez: 120 dilimin 2'sinde 2'şer istek.
func TestHealthWordsSparseOperation(t *testing.T) {
	s := chstore.SpanMetricSeries{GroupKey: []string{"job"}}
	for _, i := range []int64{10, 50} {
		s.Points = append(s.Points, chstore.SpanMetricPoint{Time: i * int64(30*time.Second), Value: 2.0 / 30})
	}
	rows := []chstore.SpanMetricSeries{s}
	got := healthSeriesWordsTR(rows, nil, rows, hwFrame(120))
	for _, w := range []string{
		"job istek: 120 dilimin yalnız 2 tanesinde istek var; o dilimlerde dakikada 4 ile 4 arasında, istek gelen son dilimde 4; pencere ortalaması dakikada 0,067; oynak.",
		"istek gelen son dilimde 0,067 ms",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
}

func TestAnomalyRatioTR(t *testing.T) {
	for _, c := range []struct {
		r    float64
		want string
		ok   bool
	}{
		{3.9, "normalin 3,9 katı (%290 artış)", true},
		{3.1, "normalin 3,1 katı (%210 artış)", true},
		{2, "normalin 2 katı (%100 artış)", true},
		{0.4, "normalin 0,4 katı (%60 azalış)", true},
		{1, "normal düzeyde (1 katı)", true},
		{0.004, "normalin 0,004 katı (%99,6 azalış)", true},
		{0, "", false},
	} {
		if got, ok := anomalyRatioTR(c.r); got != c.want || ok != c.ok {
			t.Errorf("%v → %q %v, want %q", c.r, got, ok, c.want)
		}
	}
	head := anomalyExplainHeadTR(&chstore.AnomalyEvent{Kind: "trace_op", Pattern: "GET /a", Service: "orders-api", CurrentCount: 4})
	if !strings.Contains(head, "taban yok (ilk görülme)") || strings.Contains(head, "katı") {
		t.Errorf("tabansız olay oran yazmamalı:\n%s", head)
	}
}

// Elastic ML kaydında oran kolonları skordur; tabanı bilinen olayda 0 ölçülmüş
// bir düşüştür. İkisi de yanlış söze dönüşmemeli.
func TestAnomalyHeadSpecialRatios(t *testing.T) {
	ml := anomalyExplainHeadTR(&chstore.AnomalyEvent{Kind: elasticMLKind, Pattern: "job:mean", Service: "orders-api",
		PeakRatio: 0.93, CurrentRatio: 0.93, Sample: "actual=900.00 typical=100.00 score=93"})
	if !strings.Contains(ml, "önem skoru 93 / 100") || strings.Contains(ml, "normalin") || strings.Contains(ml, "azalış") || !strings.Contains(ml, "actual=900.00") {
		t.Errorf("ML skoru oran gibi yazıldı:\n%s", ml)
	}
	zero := chstore.AnomalyEvent{Kind: chstore.SubjectAnomalyKind, Direction: chstore.AnomalyDirectionDown, BaselineKind: chstore.AnomalyBaselineSeasonal, BaselineValue: 120}
	if got := anomalyExplainHeadTR(&zero); strings.Count(got, "sıfıra düştü (%100 azalış)") != 2 {
		t.Errorf("sıfıra düşüş kayboldu:\n%s", got)
	}
	zero.BaselineValue = 0
	if got := anomalyExplainHeadTR(&zero); !strings.Contains(got, "oran ölçülmedi") || strings.Contains(got, "sıfıra düştü") {
		t.Errorf("tabanı 0 olan olayda oran yok:\n%s", got)
	}
}

func TestAnomalyDeployVerdictTR(t *testing.T) {
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).UnixNano()
	ev := &chstore.AnomalyEvent{StartedAt: start}
	day := int64(24 * time.Hour)
	recurring := &chstore.AnomalyEvent{StartedAt: start, FirstStartedAt: start - 5*day, EpisodeCount: 6}
	regressed := &chstore.RecentDeploy{Version: "v2", Impact: &chstore.DeployImpact{P99DeltaPct: 180}}
	calm := &chstore.RecentDeploy{Version: "v2", Impact: &chstore.DeployImpact{P99DeltaPct: 2}}
	near := []anomaly.NearbyDeploy{{Version: "v2", OffsetSec: 12 * 60}}
	for _, c := range []struct {
		name string
		ev   *chstore.AnomalyEvent
		refs []anomaly.NearbyDeploy
		hyp  *chstore.RecentDeploy
		want string
		cand bool
	}{
		{"196 dk önce", ev, []anomaly.NearbyDeploy{{Version: "v1", OffsetSec: 196 * 60}}, nil, "en yakın önceki deploy (v1) başlangıçtan 196 dk önce, 30 dakikalık yakınlık eşiğinin dışında; listedeki deploy'lar sebep sayılmaz", false},
		{"12 dk önce", ev, []anomaly.NearbyDeploy{{Version: "v1", OffsetSec: 90 * 60}, {Version: "v2", OffsetSec: 12 * 60}}, nil, "v2 başlangıçtan 12 dk önce", true},
		{"eşikte iki deploy", ev, []anomaly.NearbyDeploy{{Version: "vA", OffsetSec: 8 * 60}, {Version: "vB", OffsetSec: 5 * 60}}, nil, "vA başlangıçtan 8 dk önce; vB başlangıçtan 5 dk önce, 30 dakikalık", true},
		{"tam eşikte", ev, []anomaly.NearbyDeploy{{Version: "v2", OffsetSec: 30 * 60}}, nil, "v2 başlangıçtan 30 dk önce", true},
		{"eşiği saniyeyle aşan", ev, []anomaly.NearbyDeploy{{Version: "v1", OffsetSec: 30*60 + 45}}, nil, "30 dk 45 sn önce, 30 dakikalık yakınlık eşiğinin dışında", false},
		{"yalnız sonra", ev, []anomaly.NearbyDeploy{{Version: "v3", OffsetSec: 60, After: true}}, nil, "hepsi başlangıçtan sonra; sebep sayılmaz", false},
		{"düzenli yinelenen", recurring, near, nil, "düzenli yineleniyordu", false},
		{"yinelenen, etki ölçüldü ama gerileme yok", recurring, near, calm, "deploy sebep sayılmaz", false},
		{"yinelenen, ölçülmüş gerileme", recurring, near, regressed, "ölçülmüş gerileme var", true},
	} {
		got := anomalyDeployVerdictTR(c.ev, c.refs, c.hyp)
		if !strings.HasPrefix(got, "DEPLOY HÜKMÜ (sunucu): ") || !strings.Contains(got, c.want) || strings.Contains(got, "ADAYI") != c.cand {
			t.Errorf("%s: %s", c.name, got)
		}
	}
	for _, w := range []string{"DEPLOY HÜKMÜ", "ÇAĞIRAN (callers)", "ÇAĞRILAN (callees)", "bilinmiyor"} {
		if !strings.Contains(anomalyChainTaskTR, w) {
			t.Errorf("kapanış görevinde %q yok", w)
		}
	}
}

func TestMetricPanelTopChanges(t *testing.T) {
	// İki serinin sıçraması farklı saatte; üçüncü seri düz.
	a := mpsSeries("svc-a", 0, 0, 0, 100, 100, 100, 100, 100)
	b := mpsSeries("svc-b", 10, 10, 10, 10, 10, 10, 50, 50)
	flat := mpsSeries("svc-c", 5, 5, 5, 5, 5, 5, 5, 5)
	top := func(in metricPanelStatsInput) string { in.Loc = time.UTC; return metricPanelTopChangesOf(in) }
	has := func(name, text string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: %q yok:\n%s", name, w, text)
			}
		}
	}
	has("sıralı", top(metricPanelStatsInput{Series: []mcptools.EvChartSeries{b, flat, a}}),
		"EN BÜYÜK DEĞİŞİMLER (", "\n1. saat 10:03, svc-a: 0 → 100 (yükseldi)\n2. saat 10:06, svc-b: 10 → 50 (yükseldi)\n")
	// Seri satırı tavanının (8) dışındaki seri de sıralamaya girer; tavan 5.
	var many []mcptools.EvChartSeries
	for i := 0; i < 9; i++ {
		many = append(many, mpsSeries("n", 1, 1, 1, 2, 2, 2, 2, 2))
	}
	text := top(metricPanelStatsInput{Series: append(many, a)})
	if !strings.Contains(text, "1. saat 10:03, svc-a: 0 → 100") || !strings.Contains(text, "\n5. ") || strings.Contains(text, "\n6. ") {
		t.Errorf("tavan / kapsam:\n%s", text)
	}
	if text = top(metricPanelStatsInput{Series: []mcptools.EvChartSeries{flat}}); text != "" {
		t.Errorf("değişim yokken başlık basılmamalı:\n%s", text)
	}
	// ≥2σ elemesi yok: salınan, kısa ve tırmanan büyük seri küçük sıçramadan önce gelir.
	small := mpsSeries("kucuk", 1, 1, 1, 1, 1, 1, 1, 2)
	for name, big := range map[string]mcptools.EvChartSeries{
		"salınan":  mpsSeries("buyuk", 0, 100, 0, 100, 0, 100, 0, 100),
		"üç nokta": mpsSeries("buyuk", 0, 0, 100),
		"merdiven": mpsSeries("buyuk", 100, 200, 300, 400, 500, 600),
	} {
		text := top(metricPanelStatsInput{Series: []mcptools.EvChartSeries{small, big}, Unit: "%"})
		has(name, text, ", buyuk: ", ", kucuk: 1% → 2% (yükseldi)")
		if strings.Index(text, "buyuk") > strings.Index(text, "kucuk") || strings.Count(text, "buyuk") > metricPanelChangeMax {
			t.Errorf("%s: sıra / seri tavanı:\n%s", name, text)
		}
	}
	// Eşit farkta tek sefer sıçrayan seri, sürekli salınandan önce gelir.
	has("eşit fark", top(metricPanelStatsInput{Series: []mcptools.EvChartSeries{mpsSeries("salinan", 0, 100, 0, 100, 0, 100, 0, 100), a}}), "\n1. saat 10:03, svc-a: ")
	has("küçük değer", top(metricPanelStatsInput{Series: []mcptools.EvChartSeries{mpsSeries("m", 0.001, 0.004)}}), "m: 0.001 → 0.004 (yükseldi)")
}

// Operatörün seçimi listenin başına gelir; büyük ölçekli seriler onu düşürmez.
func TestMetricPanelTopChangesSelectionFirst(t *testing.T) {
	series := []mcptools.EvChartSeries{mpsSeries("pod-a", 1, 1, 1, 1, 1, 90, 90, 90)}
	for _, n := range []string{"big-0", "big-1", "big-2", "big-3", "big-4"} {
		series = append(series, mpsSeries(n, 10000, 10000, 20000, 20000, 20000, 20000, 20000, 20000))
	}
	at := func(m int) int64 { return mpT0.Add(time.Duration(m) * time.Minute).UnixMilli() }
	in := metricPanelStatsInput{Series: series, Loc: time.UTC, Selected: []string{"pod-a"}, BrushFromMs: at(4), BrushToMs: at(6)}
	if text := metricPanelTopChangesOf(in); !strings.Contains(text, "\n1. saat 10:05, pod-a [SEÇİMİN İÇİNDE]: 1 → 90 (yükseldi)\n2. saat 10:02, big-0: ") {
		t.Errorf("seçim önce gelmeli:\n%s", text)
	}
	// Aralığın ince adımlı sorgusu varsa aralık içi o noktalardan okunur.
	in.BrushSeries = []mcptools.EvChartSeries{{Name: "pod-a", Points: [][2]float64{{float64(at(4)), 1}, {float64(at(4) + 30_000), 70}, {float64(at(5)), 90}}}}
	if text := metricPanelTopChangesOf(in); !strings.Contains(text, "1. saat 10:04, pod-a [SEÇİMİN İÇİNDE]: 1 → 70") || strings.Contains(text, "1 → 90") {
		t.Errorf("ince adım:\n%s", text)
	}
	in.BrushSeries, in.BrushFromMs, in.BrushToMs = nil, at(6), at(7)
	if text := metricPanelTopChangesOf(in); !strings.Contains(text, "seçiminin içinde değişim yok") || strings.Contains(text, "[SEÇİMİN") {
		t.Errorf("boş seçim söylenmeli:\n%s", text)
	}
}

func TestMetricPanelTopChangesDates(t *testing.T) {
	s := mcptools.EvChartSeries{Name: "gunler"}
	for h := 0; h < 72; h++ {
		v := 1.0
		if h == 10 || h == 34 {
			v = 100
		}
		s.Points = append(s.Points, [2]float64{float64(mpT0.Add(time.Duration(h) * time.Hour).UnixMilli()), v})
	}
	text := metricPanelTopChangesOf(metricPanelStatsInput{Series: []mcptools.EvChartSeries{s}, Loc: time.UTC})
	for _, w := range []string{"saat 2026-10-22 20:00, gunler: 1 → 100", "saat 2026-10-23 20:00, gunler: 1 → 100"} {
		if !strings.Contains(text, w) {
			t.Errorf("%q yok:\n%s", w, text)
		}
	}
}
