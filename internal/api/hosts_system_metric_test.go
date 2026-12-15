package api

// Windows ajanı Faz 1, VM yarısı: yalnız hostmetrics basan host'un /hosts
// satırı ve çekmece trendi seam üzerinden (sahte kaynak).

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

type fakeSysSource struct {
	*fakeHostSource
	keys map[string][]string
}

func (f *fakeSysSource) MetricAttrKeys(_ context.Context, metric, _ string, _ time.Duration) ([]string, error) {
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
			rows := chstore.MergeHostSystem(nil, sys, to.Add(-2*time.Minute), hostsMetricRowCap)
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
	rows, err := buildHostsMetric(context.Background(), src, from, to)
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
	if _, err := buildHostsMetric(context.Background(), src, from, to); err != nil {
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

func TestFoldHostSysTrend(t *testing.T) {
	m0 := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	cpu := []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(m0, 0.9), pt(m0.Add(time.Minute), 0.6)}}}
	mem := []chstore.SpanMetricSeries{{Points: []chstore.SpanMetricPoint{pt(m0.Add(time.Minute), 5e9), pt(m0.Add(2*time.Minute), 6e9)}}}
	got := foldHostSysTrend(cpu, mem)
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	want := []chstore.HostTrendPoint{
		{Bucket: m0.Unix(), CPUPct: 10},
		{Bucket: m0.Add(time.Minute).Unix(), CPUPct: 40, MemBytes: 5e9},
		{Bucket: m0.Add(2 * time.Minute).Unix(), MemBytes: 6e9},
	}
	for i := range want {
		g := got[i]
		if g.Bucket != want[i].Bucket || int(g.CPUPct+0.5) != int(want[i].CPUPct) || g.MemBytes != want[i].MemBytes {
			t.Fatalf("[%d] got %+v want %+v", i, g, want[i])
		}
	}
}
