package chstore

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Explore Y8: Explore, EXEMPLAR_AGGS'teki her ölçüyü /api/metrics/resolve'a
// gönderir. per_min ve apdex listede vardı ama kademe ifadesinde yoktu: kademe
// seçilince sorgu "unknown aggregation" hatası veriyordu.
func TestExploreResolverAggsAreServedByTiers(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/resolverEligibility.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)EXEMPLAR_AGGS = new Set\(\[(.*?)\]\)`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("EXEMPLAR_AGGS bulunamadı")
	}
	aggs := regexp.MustCompile(`'([a-z0-9_]+)'`).FindAllStringSubmatch(m[1], -1)
	if len(aggs) < 5 {
		t.Fatalf("beklenenden az ölçü okundu: %v", aggs)
	}
	for _, a := range aggs {
		if a[1] == "band" {
			continue // ayrı yol: resolveBand
		}
		if _, err := spanmetricStateAgg(a[1], 60); err != nil {
			t.Errorf("Explore %q ölçüsünü özet yoluna gönderiyor, kademe karşılamıyor: %v", a[1], err)
		}
	}
}

func TestSpanmetricStateAggPerMin(t *testing.T) {
	got, err := spanmetricStateAgg("per_min", 30)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "countMerge(calls_state) / 30.0 * 60.0") {
		t.Errorf("per_min dakika başına değil: %q", got)
	}
}

// Kademenin taşımadığı ölçü (apdex, p999, min, max) hata yerine ham yola düşer;
// eski sekme, API istemcisi ve MCP de aynı uca gelir.
func TestSelectMetricTierForAggFallsBack(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	from, to, cov := now.Add(-time.Hour), now, now.Add(-24*time.Hour)
	for agg, want := range map[string]bool{
		"p95": true, "per_min": true, "": true, "RATE": true, "band": true,
		"apdex": false, "p999": false, "min": false, "max": false,
	} {
		if _, ok := selectMetricTierForAgg(agg, minMetricStepSec, from, to, 60, cov, now, nil, nil); ok != want {
			t.Errorf("agg %q: kademe=%v, beklenen %v", agg, ok, want)
		}
	}
}
