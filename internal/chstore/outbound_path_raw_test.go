package chstore

import (
	"strings"
	"testing"
	"time"
)

func TestOutboundPathRawEligible(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		from, to time.Time
		want     bool
	}{
		{now.Add(-time.Hour), now, true},
		{now.Add(-15 * time.Minute), now, true},
		{now.Add(-2 * time.Hour), now, false},
		{now.Add(-25 * time.Hour), now.Add(-24*time.Hour - 30*time.Minute), false},
		{now, now, false},
	} {
		if got := outboundPathRawEligible(c.from, c.to, now); got != c.want {
			t.Errorf("%v–%v: %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestOutboundPathRawSQL(t *testing.T) {
	for _, c := range []struct{ method, env, weighted bool }{{false, false, false}, {true, true, true}} {
		sql := outboundPathRawSQL(c.method, c.env, c.weighted)
		want := 5
		if c.method {
			want++
		}
		if c.env {
			want++
		}
		if n := strings.Count(sql, "?"); n != want {
			t.Fatalf("bind %d, want %d", n, want)
		}
		for _, must := range []string{"PREWHERE service_name IN ?", "time >= ? AND time < ?", "LIMIT 400", "max_execution_time = 8", "INTERVAL 10 SECOND"} {
			if !strings.Contains(sql, must) {
				t.Fatalf("eksik %q", must)
			}
		}
		if c.weighted != strings.Contains(sql, "sample_weight") {
			t.Fatalf("ağırlık %v ama SQL %q", c.weighted, sql)
		}
	}
	if !strings.Contains(outboundPathCallersSQL(false, false), "FROM "+outboundTableFine) {
		t.Fatal("çağıranlar 1m MV'den okunmalı")
	}
}
