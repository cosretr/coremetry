package api

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestRenderPairCompareTR(t *testing.T) {
	a := chstore.ServiceSummary{Name: "orders-api", SpanCount: 5000, ErrorRate: 1.95, P50Ms: 40, P99Ms: 370}
	b := chstore.ServiceSummary{Name: "content-api", SpanCount: 7000, ErrorRate: 0.98, P50Ms: 38, P99Ms: 360}
	ev := renderPairCompareTR(a, b)
	for _, want := range []string{
		"- p99: orders-api 370 ms, content-api 360 ms — fark 10 ms (%2,8) — anlamlı değil",
		"- p50: orders-api 40 ms, content-api 38 ms — fark 2 ms (%5,3) — anlamlı değil",
		"- hata oranı: orders-api %1,95, content-api %0,98 — fark 0,97 puan — anlamlı değil",
		"SONUÇ: gecikmede anlamlı bir fark yok",
		"eşik: gecikmede ≥%25 VE ≥50 ms, hata oranında ≥1 puan; örnek tabanı her tarafta ≥100 span",
	} {
		if !strings.Contains(ev, want) {
			t.Errorf("yok: %q\n%s", want, ev)
		}
	}
	if strings.Contains(ev, "ANLAMLI") {
		t.Errorf("anlamsız farkta ANLAMLI yazmamalı:\n%s", ev)
	}

	b2 := chstore.ServiceSummary{Name: "content-api", SpanCount: 7000, ErrorRate: 4.0, P50Ms: 38, P99Ms: 900}
	ev = renderPairCompareTR(a, b2)
	for _, want := range []string{"— ANLAMLI: content-api daha yavaş", "— ANLAMLI: content-api daha hatalı", "KURAL: yalnız ANLAMLI"} {
		if !strings.Contains(ev, want) {
			t.Errorf("yok: %q\n%s", want, ev)
		}
	}
}

func TestPairLatencyMeaningful(t *testing.T) {
	cases := []struct {
		a, b float64
		want bool
	}{
		{370, 360, false}, // %2,8 / 10 ms
		{20, 10, false},   // %100 ama 10 ms
		{300, 260, false}, // 40 ms
		{400, 300, true},  // %33 VE 100 ms
		{0, 80, true},     // taban yok, 80 ms
		{0, 0, false},
	}
	for _, c := range cases {
		if got := pairLatencyMeaningful(c.a, c.b); got != c.want {
			t.Errorf("(%v,%v)=%v want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestRenderPairCompareFloorsAndMissing(t *testing.T) {
	a := chstore.ServiceSummary{Name: "orders-api", SpanCount: 50, ErrorRate: 10, P50Ms: 40, P99Ms: 900}
	b := chstore.ServiceSummary{Name: "content-api", SpanCount: 7000, ErrorRate: 0.5, P50Ms: 38, P99Ms: 100}
	ev := renderPairCompareTR(a, b)
	if !strings.Contains(ev, "örnek az (orders-api 50 span, content-api 7000 span), kıyas yapılmadı") || strings.Contains(ev, "ANLAMLI") {
		t.Errorf("örnek tabanı:\n%s", ev)
	}
	a.SpanCount, a.P50Ms = 5000, 0
	ev = renderPairCompareTR(a, b)
	if !strings.Contains(ev, "- p50: okunamadı") || strings.Contains(ev, "p50: orders-api") {
		t.Errorf("p50 yok dalı:\n%s", ev)
	}
	if !strings.Contains(ev, "— ANLAMLI: orders-api daha yavaş") {
		t.Errorf("p99 kıyası sürmeli:\n%s", ev)
	}
}

func TestPairNamedInQuestion(t *testing.T) {
	fam := []string{"orders-api", "orders-worker"}
	if !pairNamedInQuestion("orders-api ile orders-worker'dan hangisi daha yavaş?", fam) {
		t.Error("iki ad anıldı")
	}
	if pairNamedInQuestion("orders servislerinde hata var mı?", fam) {
		t.Error("ön ek ailesi kıyas bloğu almamalı")
	}
	if pairNamedInQuestion("orders-api nasıl?", []string{"orders-api"}) {
		t.Error("tek servis")
	}
}

func TestPairChartAgg(t *testing.T) {
	a := chstore.ServiceSummary{Name: "a", P99Ms: 885}
	b := chstore.ServiceSummary{Name: "b", P99Ms: 1877}
	if got := pairChartAgg(a, b); got != "p99" {
		t.Fatalf("anlamlı p99 farkı: %q", got)
	}
	b.P99Ms = 900
	if got := pairChartAgg(a, b); got != "error_rate" {
		t.Fatalf("p99 farkı anlamsız: %q", got)
	}
	b.P99Ms = 0
	if got := pairChartAgg(a, b); got != "error_rate" {
		t.Fatalf("p99 yok: %q", got)
	}
}
