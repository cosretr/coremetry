package api

// Windows ajanı Faz 1, VM yarısı: yalnız hostmetrics basan host'un /hosts
// satırı ve çekmece trendi seam üzerinden (sahte kaynak).

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func vmetricsLabels(host, state string) vmetrics.HostSysLabels {
	return vmetrics.HostSysLabels{Metric: "m", Host: host, State: state}
}

type fakeSysSource struct {
	*fakeHostSource
	keys map[string][]string
}

func (f *fakeSysSource) MetricAttrKeys(_ context.Context, metric, _ string, _ time.Duration) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "keys:"+metric)
	return f.keys[metric], nil
}

func sysSer(t time.Time, v float64, keys ...string) chstore.SpanMetricSeries {
	return chstore.SpanMetricSeries{GroupKey: keys, Points: []chstore.SpanMetricPoint{pt(t, v)}}
}

func TestFoldHostSysSeries(t *testing.T) {
	to := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name           string
		cpu, mem, util []chstore.SpanMetricSeries
		host           string
		cpuPct, memPct float64
		memBytes       float64
	}{
		{name: "idle ort. → CPU%, used/toplam → bellek%",
			cpu:  []chstore.SpanMetricSeries{sysSer(to, 0.75, "win-01")},
			mem:  []chstore.SpanMetricSeries{sysSer(to, 6e9, "win-01", "used"), sysSer(to, 2e9, "win-01", "free")},
			host: "win-01", cpuPct: 25, memPct: 75, memBytes: 6e9},
		{name: "utilization varsa bellek% oradan",
			cpu:  []chstore.SpanMetricSeries{sysSer(to, 0.5, "win-02")},
			mem:  []chstore.SpanMetricSeries{sysSer(to, 4e9, "win-02", "used"), sysSer(to, 4e9, "win-02", "free"), sysSer(to, 1e9, "win-02", "slab_reclaimable")},
			util: []chstore.SpanMetricSeries{sysSer(to, 0.6, "win-02")},
			host: "win-02", cpuPct: 50, memPct: 60, memBytes: 4e9},
		{name: "yalnız bellek (cpu yok)",
			mem:  []chstore.SpanMetricSeries{sysSer(to, 1e9, "lin-03", "used"), sysSer(to, 1e9, "lin-03", "cached"), sysSer(to, 2e9, "lin-03", "free")},
			host: "lin-03", cpuPct: 0, memPct: 25, memBytes: 1e9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sys := foldHostSysSeries(tc.cpu, tc.mem, tc.util)
			rows := chstore.MergeHostSystem(nil, sys, to.Add(-2*time.Minute))
			if len(rows) != 1 || rows[0].Host != tc.host {
				t.Fatalf("rows %+v", rows)
			}
			r := rows[0]
			if r.CPUPct != tc.cpuPct || r.MemPct != tc.memPct || r.MemBytes != tc.memBytes || !r.Up {
				t.Fatalf("got cpu=%v mem%%=%v mem=%v up=%v", r.CPUPct, r.MemPct, r.MemBytes, r.Up)
			}
		})
	}
	// Hostsuz seri satır açmaz.
	if got := foldHostSysSeries([]chstore.SpanMetricSeries{sysSer(to, 0.5, "")}, nil, nil); len(got) != 0 {
		t.Fatalf("hostsuz seri: %+v", got)
	}
}

func TestBuildHostsMetricAddsSystemOnlyHost(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	to := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	src := &fakeSysSource{
		fakeHostSource: &fakeHostSource{name: "vm", exists: map[string]bool{
			"process.runtime.cpu.utilization": true,
			chstore.HostSysCPUUtil:            true,
			chstore.HostSysMemUse:             true,
			// utilization yok → çözülmez, sorgulanmaz
		}},
		keys: map[string][]string{
			chstore.HostSysCPUUtil: {"cpu_logical_number", "cpu_mode", "host_name"},
			chstore.HostSysMemUse:  {"host_name", "system_memory_state"},
		},
	}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		switch q.Name {
		case "process.runtime.cpu.utilization":
			return []chstore.SpanMetricSeries{{GroupKey: []string{"app-01", "svc-x", ""}, Points: []chstore.SpanMetricPoint{pt(to, 0.1)}}}, nil
		case chstore.HostSysCPUUtil:
			return []chstore.SpanMetricSeries{sysSer(to, 0.2, "win-01"), sysSer(to, 0.5, "app-01")}, nil
		case chstore.HostSysMemUse:
			return []chstore.SpanMetricSeries{sysSer(to, 3e9, "win-01", "used"), sysSer(to, 1e9, "win-01", "free")}, nil
		}
		return nil, nil
	}
	rows, _, err := buildHostsMetric(context.Background(), src, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Host != "win-01" || rows[1].Host != "app-01" {
		t.Fatalf("rows %+v", rows)
	}
	if w := rows[0]; w.CPUPct != 80 || w.MemPct != 75 || len(w.Services) != 0 {
		t.Fatalf("win-01 %+v", w)
	}
	// Süreç satırı olan host'ta host düzeyi CPU kazanır (CH kuralı); host bir kez sayılır.
	if a := rows[1]; a.CPUPct != 50 || strings.Join(a.Services, ",") != "svc-x" {
		t.Fatalf("app-01 %+v", a)
	}
	var cpuF, memF *chstore.MetricQueryFilter
	for i := range src.filters {
		switch src.filters[i].Name {
		case chstore.HostSysCPUUtil:
			cpuF = &src.filters[i]
		case chstore.HostSysMemUse:
			memF = &src.filters[i]
		case chstore.HostSysMemUtil:
			t.Fatal("çözülmeyen metrik sorgulandı")
		}
	}
	if cpuF == nil || cpuF.GroupBy[0] != "host_name" || cpuF.Filters[0].Key != "cpu_mode" || cpuF.Aggregation != "avg" {
		t.Fatalf("cpu filtresi %+v", cpuF)
	}
	if memF == nil || strings.Join(memF.GroupBy, ",") != "host_name,system_memory_state" {
		t.Fatalf("bellek filtresi %+v", memF)
	}
	// Çözüm önbellekte: ikinci çağrı etiket keşfi yapmaz.
	n := strings.Count(strings.Join(src.calls, " "), "keys:")
	if _, _, err := buildHostsMetric(context.Background(), src, from, to); err != nil {
		t.Fatal(err)
	}
	if m := strings.Count(strings.Join(src.calls, " "), "keys:"); m != n {
		t.Fatalf("çözüm önbelleklenmedi: %d → %d", n, m)
	}
}

func TestHostSysPlanNoteWhenHostLabelMissing(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	src := &fakeSysSource{
		fakeHostSource: &fakeHostSource{name: "vm", exists: map[string]bool{chstore.HostSysMemUse: true}},
		keys:           map[string][]string{chstore.HostSysMemUse: {"job", "state"}},
	}
	p, err := hostSysPlanFor(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if p.MemUse.OK() || !strings.Contains(p.Note(), "target_info") {
		t.Fatalf("plan %+v note %q", p, p.Note())
	}
}

// fp — nil-safe value (nil → -1, never a real reading here).
func fp(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestFoldHostSysTrend(t *testing.T) {
	m0 := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	at := func(i int) time.Time { return m0.Add(time.Duration(i) * time.Minute) }
	cases := []struct {
		name           string
		cpu, mem, util []chstore.SpanMetricSeries
		want           [][3]float64 // cpu, mem, memPct (-1 = nil)
		wantTotal      []float64
	}{
		{
			name: "boş alan nil, 0 değil",
			cpu:  []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(at(0), 0.9), pt(at(1), 0.6)}}},
			mem: []chstore.SpanMetricSeries{
				{GroupKey: []string{"used"}, Points: []chstore.SpanMetricPoint{pt(at(1), 5e9), pt(at(2), 6e9)}},
				{GroupKey: []string{"free"}, Points: []chstore.SpanMetricPoint{pt(at(1), 15e9), pt(at(2), 14e9)}},
			},
			want:      [][3]float64{{10, -1, -1}, {40, 5e9, 25}, {-1, 6e9, 30}},
			wantTotal: []float64{-1, 20e9, 20e9},
		},
		{
			// Fikstür bulgusu (VM): son örnekten sonra CPU 0 + eski bellek.
			name: "kuyruk: CPU bitti, aynı bellek taşınıyor → nokta yok",
			cpu:  []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(at(0), 0.5), pt(at(1), 0.4)}}},
			mem: []chstore.SpanMetricSeries{{GroupKey: []string{"used"}, Points: []chstore.SpanMetricPoint{
				pt(at(0), 7e9), pt(at(1), 8e9), pt(at(2), 8e9), pt(at(3), 8e9)}}},
			want:      [][3]float64{{50, 7e9, -1}, {60, 8e9, -1}},
			wantTotal: []float64{-1, -1},
		},
		{
			name: "yalnız bellek (CPU serisi yok): kuyruk korunur, util yüzdesi",
			mem: []chstore.SpanMetricSeries{{GroupKey: []string{"used"}, Points: []chstore.SpanMetricPoint{
				pt(at(0), 4e9), pt(at(1), 4e9)}}},
			util:      []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(at(0), 0.25), pt(at(1), 0.25)}}},
			want:      [][3]float64{{-1, 4e9, 25}, {-1, 4e9, 25}},
			wantTotal: []float64{16e9, 16e9},
		},
	}
	for _, c := range cases {
		got := foldHostSysTrend(c.cpu, c.mem, c.util)
		if len(got) != len(c.want) {
			t.Fatalf("%s: %d points %+v", c.name, len(got), got)
		}
		for i, w := range c.want {
			g := got[i]
			if g.Bucket != at(i).Unix() || int(fp(g.CPUPct)+0.5) != int(w[0]+0.5) || fp(g.MemBytes) != w[1] ||
				int(fp(g.MemPct)+0.5) != int(w[2]+0.5) || fp(g.MemTotalBytes) != c.wantTotal[i] {
				t.Fatalf("%s [%d]: cpu=%v mem=%v pct=%v total=%v", c.name, i, fp(g.CPUPct), fp(g.MemBytes), fp(g.MemPct), fp(g.MemTotalBytes))
			}
		}
	}
}

func TestHostSysTrendFiltersNoCarry(t *testing.T) {
	from := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	mem := hostSysTrendMemFilter(vmetricsLabels("host_name", "state"), "win-host-01", from, to, 60)
	if mem.Aggregation != "avg" || len(mem.GroupBy) != 1 || mem.GroupBy[0] != "state" {
		t.Fatalf("mem filter %+v", mem)
	}
	util := hostSysTrendUtilFilter(vmetricsLabels("host_name", "state"), "win-host-01", from, to, 60)
	if util.Aggregation != "avg" || len(util.GroupBy) != 0 {
		t.Fatalf("util filter %+v", util)
	}
	pinned := false
	for _, f := range util.Filters {
		pinned = pinned || (f.Key == "host_name" && f.Values[0] == "win-host-01")
	}
	if !pinned {
		t.Fatalf("util must be pinned to the host: %+v", util.Filters)
	}
}

// Fikstür bulgusu, VM yolu: süreç metriği OLAN host'ta da detay trendi
// system.* okur; süreç toplamı ayrı seri.
func TestBuildHostDetailMetricSystemWinsOverProcess(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	to := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	from := to.Add(-10 * time.Minute)
	m1 := to.Add(-5 * time.Minute)
	src := &fakeSysSource{
		fakeHostSource: &fakeHostSource{name: "vm", exists: map[string]bool{
			"jvm.memory.used": true, chstore.HostSysCPUUtil: true, chstore.HostSysMemUse: true,
		}},
		keys: map[string][]string{
			chstore.HostSysCPUUtil: {"host_name", "state", "cpu"},
			chstore.HostSysMemUse:  {"host_name", "state"},
		},
	}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		switch q.Name {
		case chstore.HostSysCPUUtil:
			return []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(m1, 0.47)}}}, nil
		case chstore.HostSysMemUse:
			return []chstore.SpanMetricSeries{
				{GroupKey: []string{"used"}, Points: []chstore.SpanMetricPoint{pt(m1, 6e9)}},
				{GroupKey: []string{"free"}, Points: []chstore.SpanMetricPoint{pt(m1, 4e9)}},
			}, nil
		case "jvm.memory.used":
			if len(q.GroupBy) >= 2 {
				return []chstore.SpanMetricSeries{{GroupKey: []string{"host-a", "svc-x"}, Points: []chstore.SpanMetricPoint{pt(m1, 3e8)}}}, nil
			}
			return []chstore.SpanMetricSeries{{GroupKey: []string{"svc-x"}, Points: []chstore.SpanMetricPoint{pt(m1, 3e8)}}}, nil
		}
		return nil, nil
	}
	d, err := buildHostDetailMetric(context.Background(), src, "host-a", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if d.TrendSource != chstore.HostTrendSystem || len(d.Trend) != 1 {
		t.Fatalf("source %q trend %+v", d.TrendSource, d.Trend)
	}
	p := d.Trend[0]
	if int(fp(p.CPUPct)+0.5) != 53 || fp(p.MemBytes) != 6e9 || fp(p.MemTotalBytes) != 10e9 || int(fp(p.MemPct)+0.5) != 60 ||
		fp(p.ProcMemBytes) != 3e8 || p.ProcCPUPct != nil {
		t.Fatalf("point cpu=%v mem=%v total=%v pct=%v pmem=%v", fp(p.CPUPct), fp(p.MemBytes), fp(p.MemTotalBytes), fp(p.MemPct), fp(p.ProcMemBytes))
	}
	if d.Now == nil || fp(d.Now.MemTotalBytes) != 10e9 {
		t.Fatalf("now %+v", d.Now)
	}
	if len(d.Services) != 1 || d.Services[0].MemBytes != 3e8 {
		t.Fatalf("process breakdown kept: %+v", d.Services)
	}
}
