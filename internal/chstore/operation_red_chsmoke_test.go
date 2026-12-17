//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

// TestCHSmokeReadsOperationRED — operasyon / rota RED'i ve dilimli seyri
// GERÇEK ClickHouse'ta: kolon tipleri, p50 / p95 / p99 sırası, ortalama ve dilim
// sınırları. (Ad, chsmoke.sh'nin TestCHSmokeReads desenine girer.)
func TestCHSmokeReadsOperationRED(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc := fmt.Sprintf("smoke-red-%d", time.Now().UnixNano())
	end := time.Now().UTC().Truncate(time.Hour)
	// İlk saat 1..100 ms, ikinci saat 10 katı ve her 10 çağrıda bir hata.
	for h, mul := range []int{1, 10} {
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, http_route, time, duration, status_code)
			SELECT concat('%[1]s', toString(number + %[4]d)), concat('%[1]s', toString(number + %[4]d)), 'GET /smoke', '%[1]s', 'server', '/smoke',
			       toDateTime64(%[2]d + number, 9, 'UTC'), (number + 1) * %[3]d * 1000000, if(%[3]d = 10 AND number %% 10 = 0, 'error', 'ok')
			FROM numbers(100)`, svc, end.Add(time.Duration(h-2)*time.Hour).Unix(), mul, h*1000)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	near := func(got, want float64) bool { return math.Abs(got-want) <= want*0.05 }
	from := end.Add(-2 * time.Hour)
	for _, c := range []struct {
		name string
		red  func(from, to time.Time) (OpRED, error)
		ser  func() ([]OpREDPoint, error)
	}{
		{"span adı", func(a, b time.Time) (OpRED, error) { return st.SpanOperationRED(ctx, svc, "GET /smoke", a, b) },
			func() ([]OpREDPoint, error) {
				return st.OperationREDSeries(ctx, svc, "GET /smoke", "", from, end, 3600)
			}},
		{"rota", func(a, b time.Time) (OpRED, error) { return st.RouteRED(ctx, svc, "/smoke", a, b) },
			func() ([]OpREDPoint, error) {
				return st.OperationREDSeries(ctx, svc, "", "/smoke", from, end, 3600)
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := c.red(end.Add(-time.Hour), end)
			if err != nil || r.Calls != 100 || r.Errors != 10 || !near(r.P50Ms, 505) || !near(r.P95Ms, 950) || !near(r.P99Ms, 990) || !near(r.AvgMs, 505) {
				t.Fatalf("RED: %+v err=%v", r, err)
			}
			if r, err = c.red(end.Add(-48*time.Hour), end.Add(-47*time.Hour)); err != nil || r.Calls != 0 || r.AvgMs != 0 || r.P95Ms != 0 {
				t.Fatalf("boş pencere: %+v err=%v", r, err)
			}
			pts, err := c.ser()
			if err != nil || len(pts) != 2 {
				t.Fatalf("seyir: %+v err=%v", pts, err)
			}
			a, b := pts[0], pts[1]
			if !a.Start.Equal(from) || !b.Start.Equal(end.Add(-time.Hour)) || a.Calls != 100 || a.Errors != 0 || b.Errors != 10 ||
				!near(a.P50Ms, 50.5) || !near(a.P95Ms, 95) || !near(b.P99Ms, 990) {
				t.Fatalf("dilimler: %+v", pts)
			}
		})
	}
}
