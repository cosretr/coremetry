package api

// v0.10.2710 — operatör: /hosts 5 dakikada açılıyor, 1 saatte 502. Sahte
// kaynak, prod'daki gibi, uzun aralıklı bellek okumasını reddeder.

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

var errTooMuch = errors.New("upstream metrics backend: cannot select more samples")

func boundedHostSource(to time.Time, failOlder bool) *fakeHostSource {
	src := &fakeHostSource{name: "vm-window", exists: map[string]bool{
		"process.cpu.utilization": true, "jvm.memory.used": true, "jvm.memory.limit": true,
	}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		long := q.To.Sub(q.From) > hostsRecentWindow
		only := []string(nil)
		if len(q.Filters) > 0 {
			only = q.Filters[0].Values
		}
		if long && (failOlder || (q.Name != "process.cpu.utilization" && only == nil)) {
			return nil, errTooMuch
		}
		vals := map[string]float64{"process.cpu.utilization": 0.4, "jvm.memory.used": 100, "jvm.memory.limit": 400}
		var out []chstore.SpanMetricSeries
		for host, at := range map[string]time.Time{"pod-live": to.Add(-time.Minute), "pod-stopped": to.Add(-40 * time.Minute)} {
			if at.Before(q.From) || at.After(q.To) || (only != nil && !slices.Contains(only, host)) {
				continue
			}
			third := "z" // zone; for the JVM's memory the pool type
			if q.Name != "process.cpu.utilization" {
				third = "heap"
			}
			out = append(out, chstore.SpanMetricSeries{GroupKey: []string{host, "svc", third}, Points: []chstore.SpanMetricPoint{pt(at, vals[q.Name])}})
		}
		return out, nil
	}
	return src
}

func TestHostsListReadDoesNotGrowWithRange(t *testing.T) {
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	for _, window := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 6 * time.Hour} {
		resetHostSysPlans()
		src := boundedHostSource(to, false)
		rows, gaps, err := buildHostsMetric(context.Background(), src, to.Add(-window), to)
		if err != nil {
			t.Fatalf("%s: %v", window, err)
		}
		got := map[string]chstore.HostRow{}
		for _, r := range rows {
			got[r.Host] = r
		}
		live, ok := got["pod-live"]
		if !ok || !live.Up || live.CPUPct != 40 || live.MemPct != 25 {
			t.Fatalf("%s: live host %+v", window, live)
		}
		stopped, ok := got["pod-stopped"]
		if want := window >= time.Hour; ok != want {
			t.Fatalf("%s: stopped host listed=%v want %v", window, ok, want)
		}
		// Susmuş host'un hiçbir sütunu düşmez.
		if ok && (stopped.Up || stopped.CPUPct != 40 || stopped.MemBytes != 100 || stopped.MemPct != 25 || len(stopped.Services) != 1) {
			t.Fatalf("%s: stopped host %+v", window, stopped)
		}
		if len(gaps) != 0 {
			t.Fatalf("%s: unexpected gaps %v", window, gaps)
		}
	}
}

func TestHostsListOpensWhenOlderReadFails(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := boundedHostSource(to, true)
	rows, gaps, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to)
	if err != nil {
		t.Fatalf("current hosts must still be listed: %v", err)
	}
	if len(rows) != 1 || rows[0].Host != "pod-live" {
		t.Fatalf("rows %+v", rows)
	}
	if len(gaps) != 1 || gaps[0] != hostsGapOlder {
		t.Fatalf("a cut list must say so: %v", gaps)
	}
}

// Güncel okuma düşerse hata gizlenmez (boş liste "host yok" demektir).
func TestHostsListReportsRecentFailure(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := boundedHostSource(to, false)
	src.queryFn = func(chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) { return nil, errTooMuch }
	if _, _, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to); !errors.Is(err, errTooMuch) {
		t.Fatalf("err = %v", err)
	}
}

// system.* (Windows sunucuları): bütün aralık okunamazsa son pencere yeter.
func TestHostsSystemRowsSurviveOlderFailure(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := &fakeSysSource{fakeHostSource: &fakeHostSource{name: "vm-window", exists: map[string]bool{chstore.HostSysCPUUtil: true}},
		keys: map[string][]string{chstore.HostSysCPUUtil: {"host_name", "state"}}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if q.To.Sub(q.From) > hostsRecentWindow {
			return nil, errTooMuch
		}
		return []chstore.SpanMetricSeries{{GroupKey: []string{"win-01"}, Points: []chstore.SpanMetricPoint{pt(to, 0.9)}}}, nil
	}
	rows, gaps, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to)
	if err != nil || !slices.Equal(gaps, []string{hostsGapOlder}) || len(rows) != 1 || rows[0].Host != "win-01" || !rows[0].Up {
		t.Fatalf("rows=%+v gaps=%v err=%v", rows, gaps, err)
	}
}

// 2026-12-25 — operatör: CPU / bellek alınabiliyorsa alınsın. Eski Java ajanı
// ve .NET 9 adları okunur; CPU metriği olmayan host "ölçüldü, 0" görünmez.
func TestHostsMetricNamesOfOlderAgents(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := &fakeHostSource{name: "vm-names", exists: map[string]bool{
		"process.runtime.jvm.cpu.utilization": true, "process.runtime.jvm.memory.usage": true, "dotnet.process.memory.working_set": true,
	}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		host, v := "java-1", 0.25
		switch q.Name {
		case "process.runtime.jvm.memory.usage":
			v = 100
		case "dotnet.process.memory.working_set":
			host, v = "net-1", 200
		}
		return []chstore.SpanMetricSeries{{GroupKey: []string{host, "svc"}, Points: []chstore.SpanMetricPoint{pt(to, v)}}}, nil
	}
	rows, _, err := buildHostsMetric(context.Background(), src, to.Add(-5*time.Minute), to)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	if j := rows[0]; j.Host != "java-1" || !j.HasCPU || j.CPUPct != 25 || j.MemBytes != 100 {
		t.Fatalf("java %+v", j)
	}
	if n := rows[1]; n.Host != "net-1" || n.HasCPU || n.MemBytes != 200 {
		t.Fatalf("dotnet %+v", n)
	}
}

// 2026-12-25 — operatör: bellek grafiği testere dişi. jvm.memory.used bellek
// havuzu başına gelir; "last" en büyük havuzu alıyordu.
func TestHostMemorySumsJVMPools(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := &fakeHostSource{name: "vm-pools", exists: map[string]bool{
		"process.cpu.utilization": true, "jvm.memory.used": true, "process.memory.usage": true, "jvm.memory.limit": true,
	}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		one := func(v float64, key ...string) chstore.SpanMetricSeries {
			return chstore.SpanMetricSeries{GroupKey: key, Points: []chstore.SpanMetricPoint{pt(to.Add(-4*time.Minute), v)}}
		}
		if len(q.GroupBy) == 1 { // trend
			switch q.Name {
			case "process.cpu.utilization":
				return nil, nil
			case "jvm.memory.used":
				if q.Aggregation != "sum" {
					t.Errorf("trend reads %s as %q", q.Name, q.Aggregation)
				}
				return []chstore.SpanMetricSeries{one(800, "svc")}, nil
			}
			return []chstore.SpanMetricSeries{one(5000, "svc")}, nil
		}
		switch q.Name {
		case "process.cpu.utilization":
			return []chstore.SpanMetricSeries{one(0.1, "pod-1", "svc", "")}, nil
		case "process.memory.usage": // a later candidate does not add up
			return []chstore.SpanMetricSeries{one(5000, "pod-1", "svc")}, nil
		}
		if q.Aggregation != "sum" || q.GroupBy[len(q.GroupBy)-1] != "jvm.memory.type" {
			t.Errorf("%s read as %q by %v", q.Name, q.Aggregation, q.GroupBy)
		}
		if q.Name == "jvm.memory.limit" {
			return []chstore.SpanMetricSeries{one(1000, "pod-1", "svc", "heap"), one(9000, "pod-1", "svc", "non_heap")}, nil
		}
		return []chstore.SpanMetricSeries{one(600, "pod-1", "svc", "heap"), one(200, "pod-1", "svc", "non_heap")}, nil
	}
	rows, _, err := buildHostsMetric(context.Background(), src, to.Add(-5*time.Minute), to)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	// 600 heap + 200 non-heap; the limit is the heap's: 600 / 1000.
	if r := rows[0]; r.MemBytes != 800 || r.MemPct != 60 || !r.Up {
		t.Fatalf("%+v", r)
	}
	d, err := buildHostDetailMetric(context.Background(), src, "pod-1", to.Add(-5*time.Minute), to)
	if err != nil || len(d.Services) != 1 || d.Services[0].MemBytes != 800 || len(d.Trend) == 0 || fp(d.Trend[0].MemBytes) != 800 {
		t.Fatalf("%+v %v", d, err)
	}
}

// Bütün host'ları okuyan sorgular genel 1000 seri tavanına takılmaz.
func TestHostsFleetReadsRaiseTheSeriesCap(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := boundedHostSource(to, false)
	if _, _, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to); err != nil || len(src.filters) == 0 {
		t.Fatalf("%d queries, %v", len(src.filters), err)
	}
	for _, f := range src.filters {
		want := hostsLatestSeriesCap
		if f.StepSeconds > 0 {
			want = hostsSeriesCap
		}
		if f.MaxSeries != want {
			t.Errorf("%s: MaxSeries %d", f.Name, f.MaxSeries)
		}
	}
}
