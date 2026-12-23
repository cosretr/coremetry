//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeReadsServicesP50 — 2026-12-18: /api/services satırının P50'si
// GERÇEK ClickHouse'ta her okuma yolunda dolu ve p99'dan büyük değil: MV
// (service_summary_5m), env kapsamlı MV (service_env_summary_5m) ve ham
// spans yolu. Tohum 1..100 ms: p50 ≈ 50 ms, p99 ≈ 99 ms. Ayrıca sort=p50
// sırası iki servisle denetlenir (yavaş servis DESC'te önde).
func TestCHSmokeReadsServicesP50(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	stamp := time.Now().UnixNano()
	fast := fmt.Sprintf("smoke-p50-fast-%d", stamp)
	slow := fmt.Sprintf("smoke-p50-slow-%d", stamp)
	env := fmt.Sprintf("smoke-env-%d", stamp)
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)
	for i, c := range []struct {
		svc string
		mul int
	}{{fast, 1}, {slow, 10}} {
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code, deploy_env)
			SELECT concat('%[1]s', toString(number + %[4]d)), concat('%[1]s', toString(number + %[4]d)), 'GET /smoke', '%[1]s', 'server',
			       toDateTime64(%[2]d + number, 9, 'UTC'), (number + 1) * %[3]d * 1000000, 'ok', '%[5]s'
			FROM numbers(100)`, c.svc, base.Unix(), c.mul, i*1000, env)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	from, to := base.Add(-time.Hour), time.Now().UTC().Add(time.Minute)
	names := []string{fast, slow}
	paths := []struct {
		name string
		read func(sort string) ([]ServiceSummary, error)
	}{
		{"mv", func(sort string) ([]ServiceSummary, error) {
			return st.GetServicesAggFiltered2(ctx, from, to, "", names, sort, "desc", 10, 0, ServiceDisplayFilters{})
		}},
		{"env-mv", func(sort string) ([]ServiceSummary, error) {
			return st.GetServicesEnvAggFiltered(ctx, from, to, "", names, sort, "desc", 10, 0, ServiceDisplayFilters{}, "", env)
		}},
		{"raw", func(sort string) ([]ServiceSummary, error) {
			return st.GetServicesQuery(ctx, ServicesQuery{From: from, To: to, ServiceIn: names, Sort: sort, Dir: "desc", Limit: 10, Env: env})
		}},
	}
	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			rows, err := p.read("p50")
			if err != nil {
				t.Fatalf("okuma: %v", err)
			}
			if len(rows) != 2 {
				t.Fatalf("2 satır beklendi: %+v", rows)
			}
			if rows[0].Name != slow {
				t.Errorf("sort=p50 desc: önce yavaş servis beklendi, sıra %s, %s", rows[0].Name, rows[1].Name)
			}
			for _, r := range rows {
				if r.P50Ms <= 0 || r.P50Ms > r.P99Ms {
					t.Errorf("%s: p50=%v p99=%v (0 < p50 <= p99 beklendi)", r.Name, r.P50Ms, r.P99Ms)
				}
			}
			t.Logf("%s: %s p50=%.1f p99=%.1f · %s p50=%.1f p99=%.1f", p.name,
				rows[0].Name, rows[0].P50Ms, rows[0].P99Ms, rows[1].Name, rows[1].P50Ms, rows[1].P99Ms)
		})
	}
	// v0.10.2685 — ad koşulu üç yolda ve sayımda aynı: alt-dize, joker ("_" harfi
	// harfine), sıralı harf kalıbı.
	for match, want := range map[string]int{
		fmt.Sprintf("P50-FAST-%d", stamp):                         1,
		fmt.Sprintf("smoke-p50-*-%d", stamp):                      2,
		fmt.Sprintf("smoke_p50*%d", stamp):                        0,
		ServiceNameFuzzyPattern(fmt.Sprintf("smp50slw%d", stamp)): 1,
	} {
		mv, err := st.GetServicesAggFiltered2(ctx, from, to, match, nil, "p50", "desc", 10, 0, ServiceDisplayFilters{})
		if err != nil {
			t.Fatalf("%q mv: %v", match, err)
		}
		raw, err := st.GetServicesQuery(ctx, ServicesQuery{From: from, To: to, NameMatch: match, Sort: "p50", Dir: "desc", Limit: 10})
		if err != nil {
			t.Fatalf("%q ham: %v", match, err)
		}
		n, err := st.CountServicesAgg(ctx, from, to, match, nil)
		if err != nil {
			t.Fatalf("%q sayım: %v", match, err)
		}
		if len(mv) != want || len(raw) != want || n != want {
			t.Errorf("%q: mv %d, ham %d, sayım %d; beklenen %d", match, len(mv), len(raw), n, want)
		}
	}
}
