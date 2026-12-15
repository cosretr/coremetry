package chstore

import (
	"strings"
	"testing"
	"time"
)

// Windows ajanı Faz 1 — yalnız hostmetrics basan host /hosts'ta görünür.

func TestMergeHostSystem(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-2 * time.Minute)
	proc := []HostRow{
		{Host: "app-host-01", Services: []string{"orders-api"}, CPUPct: 12, MemBytes: 1e9, Up: true, LastSeen: now.UnixNano()},
		{Host: "app-host-02", Services: []string{"billing-api"}, CPUPct: 50, MemBytes: 2e9, LastSeen: now.Add(-time.Hour).UnixNano()},
	}
	sys := []HostSystemRow{
		// yalnız hostmetrics: yeni satır, mem % utilization'dan
		{Host: "win-host-01", HasCPU: true, CPUIdle: 0.3, MemUsed: 4e9, MemTotal: 8e9, HasMemUtil: true, MemUtil: 0.25, LastSeen: now},
		// iki kaynak: host düzeyi kazanır; mem % used/total'dan; Up system'den
		{Host: "app-host-02", HasCPU: true, CPUIdle: 0.9, MemUsed: 3e9, MemTotal: 6e9, LastSeen: now},
		// boş satır (durumsuz seri) yok sayılır
		{Host: "pod-like-x", LastSeen: now},
		// yalnız bellek: CPU 0, satır var
		{Host: "lin-host-03", MemUsed: 1e9, MemTotal: 4e9, LastSeen: now.Add(-10 * time.Minute)},
	}
	got := MergeHostSystem(append([]HostRow{}, proc...), sys, fresh, 2000)
	by := map[string]HostRow{}
	order := []string{}
	for _, r := range got {
		by[r.Host] = r
		order = append(order, r.Host)
	}
	if len(got) != 4 {
		t.Fatalf("rows %v", order)
	}
	if strings.Join(order, ",") != "win-host-01,app-host-01,app-host-02,lin-host-03" {
		t.Fatalf("order %v", order)
	}
	w := by["win-host-01"]
	if !approx(w.CPUPct, 70) || w.MemBytes != 4e9 || !approx(w.MemPct, 25) || !w.Up || w.Services == nil || len(w.Services) != 0 {
		t.Fatalf("win-host-01 %+v", w)
	}
	a2 := by["app-host-02"]
	if !approx(a2.CPUPct, 10) || a2.MemBytes != 3e9 || !approx(a2.MemPct, 50) || !a2.Up || a2.Services[0] != "billing-api" {
		t.Fatalf("app-host-02 %+v", a2)
	}
	if by["app-host-01"].CPUPct != 12 {
		t.Fatalf("untouched row changed: %+v", by["app-host-01"])
	}
	l3 := by["lin-host-03"]
	if l3.CPUPct != 0 || !approx(l3.MemPct, 25) || l3.Up {
		t.Fatalf("lin-host-03 %+v", l3)
	}
	if n := len(MergeHostSystem(append([]HostRow{}, proc...), sys, fresh, 3)); n != 3 {
		t.Fatalf("limit: %d", n)
	}
}

func TestSystemTrendPoint(t *testing.T) {
	b := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		cpuN, memN uint64
		idle, used float64
		want       HostTrendPoint
	}{
		{2, 1, 0.75, 5e8, HostTrendPoint{Bucket: b.Unix(), CPUPct: 25, MemBytes: 5e8}},
		{0, 1, 0, 5e8, HostTrendPoint{Bucket: b.Unix(), MemBytes: 5e8}}, // avgIf nan'ı sızmaz
		{1, 0, 1.2, 9, HostTrendPoint{Bucket: b.Unix()}},                // clamp + mem yok
	}
	for i, c := range cases {
		if got := SystemTrendPoint(b, c.cpuN, c.idle, c.memN, c.used); got != c.want {
			t.Errorf("#%d %+v, want %+v", i, got, c.want)
		}
	}
}

// Sorgu kuralları (CLAUDE.md: metric_points → LIMIT + max_execution_time +
// zaman sınırlı WHERE) ve durumsuz serinin satır açmaması.
func TestHostSystemSQLGuards(t *testing.T) {
	for name, q := range map[string]string{
		"hosts":       hostSystemSQL,
		"trend":       hostSystemTrendSQL,
		"entityHosts": entitySystemHostsSQL,
		"entityProof": entitySystemHostProofSQL,
	} {
		for _, must := range []string{"LIMIT ", "max_execution_time", "time >= ?", "FROM metric_points"} {
			if !strings.Contains(q, must) {
				t.Errorf("%s: missing %q", name, must)
			}
		}
		if strings.Contains(q, "IN (SELECT") || strings.Contains(q, "JOIN (SELECT") {
			t.Errorf("%s: audit CHECK 5", name)
		}
	}
	if !strings.Contains(hostSystemSQL, "HAVING cpu_n > 0 OR mem_used > 0 OR util_n > 0") {
		t.Error("hosts: stateless series must not open rows")
	}
	for _, k := range []string{"'state'", "'cpu.mode'", "'system.memory.state'", "'cpu.logical_number'"} {
		if !strings.Contains(hostSystemSQL, k) {
			t.Errorf("hosts: attribute alias %s missing", k)
		}
	}
	if !strings.Contains(entitySystemHostProofSQL, "service_name IN (?)") {
		t.Error("proof must use the ORDER BY service_name prefix")
	}
}

func approx(a, b float64) bool { d := a - b; return d < 1e-9 && d > -1e-9 }
