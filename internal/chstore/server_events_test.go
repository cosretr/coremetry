package chstore

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestServerEventsSQL(t *testing.T) {
	at := time.Unix(1_700_000_000, 0).UTC()
	q := ServerEventQuery{Hosts: []string{"web-01", "web-02"}, Providers: []string{"EventLog"}, IDs: []int{6008}, From: at.Add(-time.Hour), To: at, Limit: 51}
	sql, args := serverEventsSQL(q, "optimize_skip_unused_shards = 1")
	for _, must := range []string{"FROM server_logs", "time >= toDateTime64(?, 9, 'UTC')", "time <= toDateTime64(?, 9, 'UTC')", "host_name IN (?)", "LIMIT ?", "max_execution_time = 5", "optimize_skip_unused_shards = 1"} {
		if !strings.Contains(sql, must) {
			t.Errorf("%q yok:\n%s", must, sql)
		}
	}
	if n := strings.Count(sql, "?"); n != len(args) || n != 6 {
		t.Fatalf("%d yer, %d değer", n, len(args))
	}
	if !slices.Equal(args[2].([]string), q.Hosts) || !slices.Equal(args[4].([]string), []string{`"IntValue":6008}`, `"id":6008`}) || args[5] != 51 {
		t.Errorf("değerler: %v", args)
	}
	q.Hosts = nil
	for limit, want := range map[int]int{0: ServerEventsMaxLimit, ServerEventsMaxLimit + 1: ServerEventsMaxLimit, 7: 7} {
		q.Limit = limit
		if sql, args = serverEventsSQL(q, ""); strings.Contains(sql, "host_name IN") || args[len(args)-1] != want || strings.Count(sql, "?") != len(args) {
			t.Errorf("limit %d: %v\n%s", limit, args, sql)
		}
	}
}
