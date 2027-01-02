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

func TestHealthSeriesShapeTR(t *testing.T) {
	for _, c := range []struct {
		name               string
		mn, mx, avg, floor float64
		want               string
	}{
		{"geniş aralık", 153, 1765, 571, 0, "oynak"},
		{"dar aralık", 180, 260, 210, 0, "düz"},
		{"tam eşikte", 75, 125, 100, 0, "düz"},
		{"eşiğin hemen üstü", 74, 125, 100, 0, "oynak"},
		{"sabit", 5, 5, 5, 0, "düz"},
		{"küçük hata oranı oynaması", 0.1, 0.6, 0.2, healthErrFlatPoints, "düz"},
		{"büyük hata oranı oynaması", 0, 66.7, 14.1, healthErrFlatPoints, "oynak"},
	} {
		if got := healthSeriesShapeTR(c.mn, c.mx, c.avg, c.floor); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestHealthSeriesWordsTR(t *testing.T) {
	rps := hwSeries("PayApi.Authorize", 0.3, 0.4, 1.0/3)
	errs := hwSeries("PayApi.Authorize", 0, 66.67, 40)
	p99 := hwSeries("PayApi.Authorize", 153, 1765, 548)
	got := healthSeriesWordsTR(rps, errs, p99, 30)
	for _, w := range []string{
		"PayApi.Authorize p99: 153 ile 1765 ms arasında, ortalama 822 ms, son 548 ms; oynak.",
		"PayApi.Authorize hata oranı: %0 ile %67 arasında, dilimlerin ortalaması %36, son %40; oynak. AZ İSTEK: 30 saniyelik dilimde ortalama 10, son dilimde 10 istek var; tek bir hatalı istek son oranı yaklaşık 10 puan değiştirir",
		"PayApi.Authorize istek: dakikada 18 ile 24 arasında, ortalama 21, son 20; düz.",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("%q yok:\n%s", w, got)
		}
	}
	// Yeterli istek, bilinmeyen dilim ya da eşi olmayan operasyon → az-istek cümlesi yok.
	for name, txt := range map[string]string{
		"yeterli istek":    healthSeriesWordsTR(hwSeries("a", 5, 5), hwSeries("a", 1, 9), nil, 30),
		"dilim bilinmez":   healthSeriesWordsTR(rps, errs, p99, 0),
		"istek serisi yok": healthSeriesWordsTR(nil, errs, nil, 30),
	} {
		if strings.Contains(txt, "AZ İSTEK") || !strings.Contains(txt, "hata oranı") {
			t.Errorf("%s:\n%s", name, txt)
		}
	}
	if got := healthSeriesWordsTR(nil, hwSeries("SELECT X", 0, 0), nil, 30); !strings.Contains(got, "SELECT X hata oranı: pencere boyunca %0.") {
		t.Errorf("sıfır seri:\n%s", got)
	}
	if got := healthSeriesWordsTR(nil, nil, nil, 30); got != "" {
		t.Errorf("serisiz blok boş olmalı: %q", got)
	}
	if !strings.Contains(copilot.SystemPromptServiceHealth(), `"OPERASYON SERİLERİ"`) {
		t.Error("istem bloğu adıyla anmalı")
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

func TestAnomalyDeployVerdictTR(t *testing.T) {
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC).UnixNano()
	ev := &chstore.AnomalyEvent{StartedAt: start}
	day := int64(24 * time.Hour)
	recurring := &chstore.AnomalyEvent{StartedAt: start, FirstStartedAt: start - 5*day, EpisodeCount: 6}
	for _, c := range []struct {
		name string
		ev   *chstore.AnomalyEvent
		refs []anomaly.NearbyDeploy
		want string
		cand bool
	}{
		{"196 dk önce", ev, []anomaly.NearbyDeploy{{Version: "v1", OffsetSec: 196 * 60}}, "önceki 30 dakikada deploy yok; listedeki deploy'lar sebep sayılmaz", false},
		{"12 dk önce", ev, []anomaly.NearbyDeploy{{Version: "v1", OffsetSec: 90 * 60}, {Version: "v2", OffsetSec: 12 * 60}}, "v2 başlangıçtan 12 dk önce", true},
		{"tam eşikte", ev, []anomaly.NearbyDeploy{{Version: "v2", OffsetSec: 30 * 60}}, "v2 başlangıçtan 30 dk önce", true},
		{"yalnız sonra", ev, []anomaly.NearbyDeploy{{Version: "v3", OffsetSec: 60, After: true}}, "sebep sayılmaz", false},
		{"düzenli yinelenen", recurring, []anomaly.NearbyDeploy{{Version: "v2", OffsetSec: 12 * 60}}, "düzenli yineleniyordu", false},
	} {
		got := anomalyDeployVerdictTR(c.ev, c.refs)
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
	text := metricPanelTopChangesOf(metricPanelStatsInput{Series: []mcptools.EvChartSeries{b, flat, a}, Loc: time.UTC})
	want := "EN BÜYÜK DEĞİŞİMLER (sunucu sıraladı; her satır tek serinin tek anı):\n" +
		"1. saat 10:03, svc-a: 0 → 100 (yükseldi)\n2. saat 10:06, svc-b: 10 → 50 (yükseldi)\n"
	if !strings.Contains(text, want) {
		t.Errorf("sıralı değişimler yok:\n%s", text)
	}
	// Seri satırı tavanının (8) dışındaki seri de sıralamaya girer; tavan 5.
	var many []mcptools.EvChartSeries
	for i := 0; i < 9; i++ {
		many = append(many, mpsSeries("n", 1, 1, 1, 2, 2, 2, 2, 2))
	}
	text = metricPanelTopChangesOf(metricPanelStatsInput{Series: append(many, a), Loc: time.UTC})
	if !strings.Contains(text, "1. saat 10:03, svc-a: 0 → 100") || !strings.Contains(text, "\n5. ") || strings.Contains(text, "\n6. ") {
		t.Errorf("tavan / kapsam:\n%s", text)
	}
	if text = metricPanelTopChangesOf(metricPanelStatsInput{Series: []mcptools.EvChartSeries{flat}, Loc: time.UTC}); text != "" {
		t.Errorf("değişim yokken başlık basılmamalı:\n%s", text)
	}
}
