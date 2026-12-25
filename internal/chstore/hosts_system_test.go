package chstore

import (
	"fmt"
	"math"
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
	got := MergeHostSystem(append([]HostRow{}, proc...), sys, fresh)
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
	if !approx(w.CPUPct, 70) || w.MemBytes != 4e9 || !approx(w.MemPct, 25) || w.MemTotalBytes != 8e9 || !w.Up || w.Services == nil || len(w.Services) != 0 {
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
	// Pod satırı node'un sayısını göstermesin: süreç değeri App'te durur.
	if !a2.HostLevel || a2.App == nil || a2.App.CPUPct != 50 || a2.App.MemBytes != 2e9 {
		t.Fatalf("app values lost: %+v %+v", a2, a2.App)
	}
	if a1 := by["app-host-01"]; a1.HostLevel || a1.App != nil || !w.HostLevel || w.App != nil {
		t.Fatalf("host level: %+v %+v", a1, w)
	}
	// Süreç belleğinin yüzdesi (başka paydanın) host belleğinin yanına yazılmaz.
	heap := []HostRow{{Host: "m", MemBytes: 1, MemPct: 90, MemLimitBytes: 2, MemLimitKind: HostLimitHeap}}
	m := MergeHostSystem(heap, []HostSystemRow{{Host: "m", MemUsed: 5e9, LastSeen: now}}, fresh)[0]
	if m.MemPct != 0 || m.MemLimitBytes != 0 || m.MemLimitKind != "" || m.App.MemPct != 90 || m.App.MemLimitKind != HostLimitHeap {
		t.Fatalf("stale share: %+v %+v", m, m.App)
	}
}

// Ajan durdu, uygulama ölçüm göndermeyi sürdürüyor: eski sunucu sayısı güncel gibi yazılmaz.
func TestMergeHostSystemStoppedAgent(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rows := []HostRow{{Host: "h", CPUPct: 12, HasCPU: true, MemBytes: 1e9, Up: true, LastSeen: now.UnixNano()}}
	got := MergeHostSystem(rows, []HostSystemRow{{Host: "h", HasCPU: true, CPUIdle: 0.03, MemUsed: 5e9, LastSeen: now.Add(-20 * time.Minute)}}, now.Add(-2*time.Minute))[0]
	if got.HostLevel || got.CPUPct != 12 || got.MemBytes != 1e9 || !got.Up {
		t.Fatalf("%+v", got)
	}
}

func TestSystemTrendPoint(t *testing.T) {
	b := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	nan := math.NaN()
	cases := []struct {
		name                       string
		m                          SystemTrendMinute
		ok                         bool
		cpu, mem, memPct, memTotal *float64
	}{
		{"cpu + mem + states", SystemTrendMinute{Bucket: b, CPUN: 2, Idle: 0.75, MemN: 1, Used: 5e8, MemSum: 2e9},
			true, f64p(25), f64p(5e8), f64p(25), f64p(2e9)},
		{"cpu yok → nil, 0 değil (avgIf nan sızmaz)", SystemTrendMinute{Bucket: b, Idle: nan, MemN: 1, Used: 5e8, MemSum: 5e8},
			true, nil, f64p(5e8), nil, nil},
		{"clamp + mem yok", SystemTrendMinute{Bucket: b, CPUN: 1, Idle: 1.2}, true, f64p(0), nil, nil, nil},
		{"utilization kazanır, toplam used/util", SystemTrendMinute{Bucket: b, MemN: 1, Used: 3e9, MemSum: 3e9, UtilN: 1, Util: 0.5},
			true, nil, f64p(3e9), f64p(50), f64p(6e9)},
		{"dakikada iki örnek: toplam ortalanır", SystemTrendMinute{Bucket: b, MemN: 2, Used: 1e9, MemSum: 8e9},
			true, nil, f64p(1e9), f64p(25), f64p(4e9)},
		{"boş dakika nokta değil", SystemTrendMinute{Bucket: b, Idle: nan, Util: nan}, false, nil, nil, nil, nil},
	}
	for _, c := range cases {
		got, ok := SystemTrendPoint(c.m)
		if ok != c.ok || got.Bucket != b.Unix() || !eqp(got.CPUPct, c.cpu) || !eqp(got.MemBytes, c.mem) ||
			!eqp(got.MemPct, c.memPct) || !eqp(got.MemTotalBytes, c.memTotal) {
			t.Errorf("%s: %s", c.name, dumpPoint(got))
		}
	}
}

// Fikstür bulgusu: süreç + system.* birlikte olan Windows host'ta detay
// CPU 0 ve bellek = süreç toplamı gösteriyordu. system.* varsa ana seri.
func TestMergeHostTrend(t *testing.T) {
	sysPts := []HostTrendPoint{
		{Bucket: 60, CPUPct: f64p(53), MemBytes: f64p(9e9), MemPct: f64p(61), MemTotalBytes: f64p(16e9)},
		{Bucket: 120, CPUPct: f64p(55), MemBytes: f64p(9.1e9)},
	}
	procPts := []HostTrendPoint{
		{Bucket: 0, MemBytes: f64p(7e8)},
		{Bucket: 60, CPUPct: f64p(4), MemBytes: f64p(7.5e8)},
	}
	cases := []struct {
		name      string
		sys, proc []HostTrendPoint
		src       string
		check     func([]HostTrendPoint) bool
	}{
		{"process + system both present", sysPts, procPts, HostTrendSystem, func(o []HostTrendPoint) bool {
			return len(o) == 3 &&
				o[0].Bucket == 0 && o[0].CPUPct == nil && o[0].MemBytes == nil && eqp(o[0].ProcMemBytes, f64p(7e8)) &&
				o[1].Bucket == 60 && eqp(o[1].CPUPct, f64p(53)) && eqp(o[1].MemBytes, f64p(9e9)) &&
				eqp(o[1].MemTotalBytes, f64p(16e9)) && eqp(o[1].ProcCPUPct, f64p(4)) && eqp(o[1].ProcMemBytes, f64p(7.5e8)) &&
				o[2].Bucket == 120 && eqp(o[2].CPUPct, f64p(55)) && o[2].ProcCPUPct == nil
		}},
		{"only system", sysPts, nil, HostTrendSystem, func(o []HostTrendPoint) bool {
			return len(o) == 2 && o[0].ProcMemBytes == nil && eqp(o[1].CPUPct, f64p(55))
		}},
		{"only process: unchanged", nil, procPts, HostTrendProcess, func(o []HostTrendPoint) bool {
			return len(o) == 2 && eqp(o[1].CPUPct, f64p(4)) && o[1].ProcCPUPct == nil
		}},
		{"system rows without values do not win", []HostTrendPoint{{Bucket: 60}}, procPts, HostTrendProcess, func(o []HostTrendPoint) bool {
			return len(o) == 2
		}},
		{"nothing", nil, nil, "", func(o []HostTrendPoint) bool { return o != nil && len(o) == 0 }},
	}
	for _, c := range cases {
		got, src := MergeHostTrend(c.sys, c.proc)
		if src != c.src || !c.check(got) {
			var parts []string
			for _, p := range got {
				parts = append(parts, dumpPoint(p))
			}
			t.Errorf("%s: src=%q %v", c.name, src, parts)
		}
	}
}

func TestHostNowOf(t *testing.T) {
	trend := []HostTrendPoint{
		{Bucket: 60, CPUPct: f64p(40), MemBytes: f64p(1), MemPct: f64p(10), MemTotalBytes: f64p(10)},
		{Bucket: 120, CPUPct: f64p(50)},
		{Bucket: 180, ProcMemBytes: f64p(5)},
	}
	n := HostNowOf(trend, HostTrendSystem)
	if n == nil || !eqp(n.CPUPct, f64p(50)) || !eqp(n.MemBytes, f64p(1)) || !eqp(n.MemPct, f64p(10)) || !eqp(n.MemTotalBytes, f64p(10)) {
		t.Fatalf("now %+v", n)
	}
	if n.LastSeen != 120 { // 180'deki nokta sürecin, sunucunun değil
		t.Fatalf("lastSeen %d", n.LastSeen)
	}
	if HostNowOf(trend, HostTrendProcess) != nil {
		t.Fatal("process trend has no host-level now")
	}
}

func TestHostMemTotal(t *testing.T) {
	for _, c := range []struct {
		used, sum, util float64
		hasUtil         bool
		want            float64
	}{
		{4e9, 16e9, 0, false, 16e9},
		{4e9, 4e9, 0.25, true, 16e9}, // yalnız used durumu: util'den
		{4e9, 4e9, 0, false, 0},
		{0, 0, 0.5, true, 0},
	} {
		if got := hostMemTotal(c.used, c.sum, c.hasUtil, c.util); !approx(got, c.want) {
			t.Errorf("%+v → %v", c, got)
		}
	}
}

func eqp(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return approx(*a, *b)
}

func dumpPoint(p HostTrendPoint) string {
	f := func(v *float64) string {
		if v == nil {
			return "nil"
		}
		return fmt.Sprint(*v)
	}
	return fmt.Sprintf("{b=%d cpu=%s mem=%s pct=%s total=%s pcpu=%s pmem=%s}", p.Bucket, f(p.CPUPct), f(p.MemBytes),
		f(p.MemPct), f(p.MemTotalBytes), f(p.ProcCPUPct), f(p.ProcMemBytes))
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
