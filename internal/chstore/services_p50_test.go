package chstore

import (
	"strings"
	"testing"
)

// 2026-12-18 (operatör: Services listesine P50) — sort=p50 her iki ORDER BY
// haritasında p50_ms'e çözülür; MV yolu TDigest durumunun 1. elemanını, ham
// yol p99'un kardeşi quantile(0.5)'i okur. Kolon sırası Scan sırasıyla aynı
// (avg, p50, p99, apdex).
func TestServicesSortP50(t *testing.T) {
	for _, k := range []string{"p50", "p50_ms"} {
		if got := servicesSortExpr(k, "desc"); got != "p50_ms DESC NULLS LAST" {
			t.Errorf("servicesSortExpr(%q) = %q", k, got)
		}
		if got := servicesAggSortExpr(k, "asc"); got != "p50_ms ASC NULLS LAST" {
			t.Errorf("servicesAggSortExpr(%q) = %q", k, got)
		}
	}
}

func TestServicesSQLReadsP50(t *testing.T) {
	order := func(t *testing.T, q string, cols ...string) {
		t.Helper()
		at := -1
		for _, c := range cols {
			i := strings.Index(q, c)
			if i < 0 || i < at {
				t.Fatalf("%q yok ya da sırası bozuk:\n%s", c, q)
			}
			at = i
		}
	}
	for _, src := range []string{"service_summary_5m", "service_env_summary_5m"} {
		q := servicesAggSQL(src, "", "", "", "p50_ms DESC NULLS LAST", " LIMIT 50 OFFSET 0")
		if !strings.Contains(q, "arrayElement(quantilesTDigestMerge(0.5, 0.95, 0.99)(duration_q_state), 1) / 1e6 AS p50_ms") {
			t.Fatalf("%s: p50 elemanı yok:\n%s", src, q)
		}
		order(t, q, "AS avg_ms", "AS p50_ms", "AS p99_ms", "AS apdex")
	}
	raw := servicesRawSQL("WHERE 1", "", "p50_ms DESC NULLS LAST", " LIMIT 50 OFFSET 0")
	if !strings.Contains(raw, "quantile(0.5)(duration) / 1e6") {
		t.Fatalf("ham yol p50 yok:\n%s", raw)
	}
	order(t, raw, "AS avg_ms", "AS p50_ms", "AS p99_ms", "AS apdex")
}
