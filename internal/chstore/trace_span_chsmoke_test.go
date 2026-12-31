//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// Tek span okuması gerçek ClickHouse'ta: doğru satır, öznitelikler; yoksa nil.
func TestCHSmokeTraceSpan(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	at := time.Now().UTC().Add(-10 * time.Minute)
	id := fmt.Sprintf("smoke-span-%d", at.UnixNano())
	for _, sp := range []string{"a", "b"} {
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, name, kind, time, duration, status_code, attr_keys, attr_values, res_keys, res_values)
			VALUES (?, ?, 'orders', 'x', 'server', ?, 1000000, 'error', ['code.lineno'], [?], ['container.image.tag'], ['1.4.2'])`, id, sp, at, sp+"7"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.GetTraceSpan(ctx, id, "b")
	if err != nil || got == nil || got.SpanID != "b" || got.Attributes["code.lineno"] != "b7" || got.ResourceAttributes["container.image.tag"] != "1.4.2" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, miss := range [][2]string{{id, "c"}, {id + "x", "b"}} {
		if got, err := st.GetTraceSpan(ctx, miss[0], miss[1]); got != nil || err != nil {
			t.Fatalf("%v: %+v %v", miss, got, err)
		}
	}
}
