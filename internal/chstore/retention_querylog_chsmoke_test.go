//go:build chsmoke

package chstore

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// TestCHSmokeQueryLogRetention — gerçek system.query_log'da eski aylar düşer,
// bu ay ile önceki ay kalır. CH_SMOKE_CLUSTER verilirse bütün replikalarda.
func TestCHSmokeQueryLogRetention(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	n := time.Now().UTC()
	for _, q := range []string{
		"SYSTEM FLUSH LOGS",
		"INSERT INTO system.query_log (event_date, event_time, query) SELECT toStartOfMonth(today()) - toIntervalMonth(m), toDateTime(toStartOfMonth(today()) - toIntervalMonth(m)) + 3600, 'smoke' FROM (SELECT arrayJoin([1, 2, 5]) AS m)",
	} {
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	st.enforceQueryLogRetention(ctx)
	var left []string
	if err := st.conn.QueryRow(ctx, "SELECT arraySort(groupUniqArray(partition_id)) FROM "+st.clusterSystemSource("parts")+
		" WHERE database = 'system' AND table = 'query_log' AND active").Scan(&left); err != nil {
		t.Fatal(err)
	}
	want := []string{queryLogCutoff(n).Format("200601"), n.Format("200601")}
	if !reflect.DeepEqual(left, want) {
		t.Fatalf("kalan aylar %v, beklenen %v", left, want)
	}
}
