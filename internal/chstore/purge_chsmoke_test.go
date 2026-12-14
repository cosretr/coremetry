//go:build chsmoke

// v0.10.2632 — operator-reported: "Purge all telemetry data" answered
// "gateway timeout". The purge now runs detached from the request and
// reports progress through a callback; this runs it against a REAL (empty,
// throwaway) ClickHouse: every statement the purge builds must execute, the
// seeded row must be gone, and the progress must end at done == total.
//
//	CH_SMOKE_ADDR=localhost:19000 go test -tags=chsmoke ./internal/chstore/ -run TestCHSmokePurgeTelemetry
package chstore

import (
	"context"
	"testing"
)

func TestCHSmokePurgeTelemetry(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, name, time, duration) VALUES ('smoke-purge-trace', 'smoke-purge-span', 'smoke-purge', 'op', now64(9), 1000)`); err != nil {
		t.Fatalf("seed span: %v", err)
	}
	count := func() uint64 {
		var n uint64
		if err := st.conn.QueryRow(ctx, `SELECT count() FROM spans WHERE service_name = 'smoke-purge'`).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	if count() == 0 {
		t.Fatal("seed row not visible")
	}

	var steps []int
	total := -1
	res, err := st.PurgeTelemetry(ctx, func(done, tot int) {
		steps = append(steps, done)
		total = tot
	})
	if err != nil || len(res.Errors) > 0 || res.Aborted != "" {
		t.Fatalf("purge: err=%v errors=%v aborted=%q", err, res.Errors, res.Aborted)
	}
	if len(res.TablesPurged) == 0 {
		t.Fatal("no table purged")
	}
	if got := count(); got != 0 {
		t.Fatalf("spans rows after purge = %d, want 0", got)
	}
	if total != len(telemetryPurgeTables) || len(steps) != total+1 {
		t.Fatalf("progress: total=%d steps=%d, want total=%d and one step per table plus the end", total, len(steps), len(telemetryPurgeTables))
	}
	for i, d := range steps {
		if d != i {
			t.Fatalf("progress step %d reported done=%d", i, d)
		}
	}
	t.Logf("purged=%d skipped=%d of %d tables", len(res.TablesPurged), len(res.Skipped), total)
}
