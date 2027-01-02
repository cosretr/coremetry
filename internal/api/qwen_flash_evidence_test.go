package api

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Gerçek modelin (2027-01-02, elle 8 soru) yanlış okuduğu kanıt: aynı podun iki
// bellek ölçüsü ve "restart sayısı yok" notu, sayılar hemen altta dururken.
func TestAppPodMemoryTR(t *testing.T) {
	got := appPodMemoryTR("- pod-a: CANLI, cpu %35, bellek 411MB\n- pod-a: ortalama 380 ms, 349 span\n" + guidedPodRestartNoteTR)
	if !strings.Contains(got, "bellek 411MB (uygulamanın kendi ölçüsü") {
		t.Errorf("ölçü adlandırılmadı: %s", got)
	}
	if strings.Contains(got, "restart sayıları ve pod fazı") || strings.Count(got, "kendi ölçüsü") != 1 {
		t.Errorf("not ya da başka satır değişti: %s", got)
	}
}

func TestSLOBudgetAlreadyGone(t *testing.T) {
	out := renderSLOStatusTR(guidedSLOSet{Total: 1, Rows: []guidedSLORow{{
		SLO:      chstore.SLO{Name: "a", Target: 0.99, WindowDays: 30},
		Status:   &chstore.SLOStatus{SLI: 0.6},
		Forecast: &chstore.SLOForecast{BurnRate: 31, WillBreachWithin24h: true}}}}, "shop")
	if !strings.Contains(out, "bütçe zaten bitti") || strings.Contains(out, "tükenme ~0") {
		t.Errorf("%s", out)
	}
}

func TestSetEvidenceWindow(t *testing.T) {
	loc := time.FixedZone("TR", 3*3600)
	now := time.Date(2027, 1, 2, 7, 0, 0, 0, loc)
	from := time.Date(2027, 1, 1, 22, 0, 0, 0, loc)
	card := map[string]any{}
	setEvidenceWindow(card, now.Add(-time.Hour), now, now, loc)
	setEvidenceWindow(card, from, from.Add(time.Hour), now, nil)
	if len(card) != 0 {
		t.Fatalf("canlı ya da dilimsiz pencere etiketlendi: %v", card)
	}
	setEvidenceWindow(card, from, from.Add(time.Hour), now, loc)
	if w, _ := card["window"].(string); !strings.Contains(w, "22:00–23:00") {
		t.Fatalf("pencere = %q", w)
	}
}
