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
	"github.com/cilcenk/coremetry/internal/vmetrics"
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
			out = append(out, chstore.SpanMetricSeries{GroupKey: []string{host, "svc", "z"}, Points: []chstore.SpanMetricPoint{pt(at, vals[q.Name])}})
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
		rows, err := buildHostsMetric(context.Background(), src, to.Add(-window), to)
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
		if n := hostsCutNote(src.Name()); n != "" {
			t.Fatalf("%s: unexpected note %q", window, n)
		}
	}
}

func TestHostsListOpensWhenOlderReadFails(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := boundedHostSource(to, true)
	rows, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to)
	if err != nil {
		t.Fatalf("current hosts must still be listed: %v", err)
	}
	if len(rows) != 1 || rows[0].Host != "pod-live" {
		t.Fatalf("rows %+v", rows)
	}
	if hostsCutNote(src.Name()) == "" {
		t.Fatal("a cut list must carry a note")
	}
}

// Güncel okuma düşerse hata gizlenmez (boş liste "host yok" demektir).
func TestHostsListReportsRecentFailure(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	src := boundedHostSource(to, false)
	src.queryFn = func(chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) { return nil, errTooMuch }
	if _, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to); !errors.Is(err, errTooMuch) {
		t.Fatalf("err = %v", err)
	}
}

// system.* (Windows sunucuları): bütün aralık okunamazsa son pencere yeter.
func TestHostSystemRowsBoundedFallsBack(t *testing.T) {
	to := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour)
	plan := hostSysPlan{CPU: vmetrics.HostSysLabels{Metric: chstore.HostSysCPUUtil, Host: "host_name", State: "state"}}
	src := &fakeHostSource{name: "vm-window"}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if q.To.Sub(q.From) > hostsRecentWindow {
			return nil, errTooMuch
		}
		return []chstore.SpanMetricSeries{{GroupKey: []string{"win-01"}, Points: []chstore.SpanMetricPoint{pt(to, 0.9)}}}, nil
	}
	rows, cut, err := hostSystemRowsBounded(context.Background(), src, plan, from, hostsRecentFrom(from, to), to, 60)
	if err != nil || !cut || len(rows) != 1 || rows[0].Host != "win-01" {
		t.Fatalf("rows=%+v cut=%v err=%v", rows, cut, err)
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
	rows, err := buildHostsMetric(context.Background(), src, to.Add(-5*time.Minute), to)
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
