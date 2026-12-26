package api

// v0.10.2720 — the edges found when the new list read was reviewed.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// Numbered names all end in a digit: the split must still make them fit.
func TestHostsListOpensWithNumberedHosts(t *testing.T) {
	patientHostReads(t)
	const n = 24_000 // two memory series each: past 8 MiB in the part of the digits too
	f := newFleetVM(t, 0, 5)
	for i := range n {
		f.pods = append(f.pods, fmt.Sprintf("customer-notification-dispatcher-%04d-long-host-name-%05d", i%1000, i))
	}
	_, mux := f.mux()
	code, out := getFleet(t, mux, time.Hour, "")
	if code != 200 || out.Total != n+5 || len(out.Hosts) != 2000 || len(out.Gaps) != 0 {
		t.Fatalf("%d total %d shown %d gaps %v %s", code, out.Total, len(out.Hosts), out.Gaps, out.Error)
	}
	servers := 0
	for _, h := range out.Hosts {
		if h.HostLevel {
			servers++
		} else if h.MemBytes != 800000000 || h.MemPct != 60 || !h.HasCPU || !h.Up {
			t.Fatalf("%+v", h)
		}
	}
	if servers != 5 {
		t.Fatalf("%d servers", servers)
	}
}

func TestHostsListUpAndDownByLastSample(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	to := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	ages := map[string]time.Duration{"a1": time.Minute, "a4": 4 * time.Minute, "a5": 5*time.Minute + 20*time.Second, "a6": 6 * time.Minute}
	src := &fakeSysSource{fakeHostSource: &fakeHostSource{name: "vm-ages", exists: map[string]bool{"process.cpu.utilization": true, chstore.HostSysCPUUtil: true}},
		keys: map[string][]string{chstore.HostSysCPUUtil: {"host_name", "state"}}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		prefix := "pod-"
		if q.Name == chstore.HostSysCPUUtil {
			prefix = "srv-"
		}
		var out []chstore.SpanMetricSeries
		for h, age := range ages {
			// VictoriaMetrics evaluates "now" 30 s back, the window with it.
			if at := to.Add(-age); at.After(q.From.Add(-30 * time.Second)) {
				out = append(out, chstore.SpanMetricSeries{GroupKey: []string{prefix + h, "svc"}, Points: []chstore.SpanMetricPoint{pt(at, 0.4)}})
			}
		}
		return out, nil
	}
	rows, gaps, err := buildHostsMetric(context.Background(), src, to.Add(-time.Hour), to)
	if err != nil || len(gaps) != 0 || len(rows) != 2*len(ages) {
		t.Fatalf("%d rows, gaps %v, %v", len(rows), gaps, err)
	}
	for _, r := range rows {
		age := ages[r.Host[4:]]
		if r.Up != (age < 5*time.Minute) || r.LastSeen != to.Add(-age).UnixNano() || !r.HasCPU {
			t.Errorf("%s: %+v", r.Host, r)
		}
	}
}

// A server whose CPU labels could not be resolved does not get its processes'
// CPU written as the machine's.
func TestHostsListUnresolvedLabelsAreUnknown(t *testing.T) {
	resetHostSysPlans()
	defer resetHostSysPlans()
	now := time.Now()
	plan := hostSysPlan{}
	plan.MemUse.Metric, plan.MemUse.Host, plan.MemUse.State = chstore.HostSysMemUse, "host_name", "state"
	if !plan.MemUse.OK() {
		t.Fatal("plan")
	}
	hostSysPlans.m["vm-plan"] = hostSysPlanEntry{plan: plan, err: errors.New("labels"), at: now}
	src := &fakeHostSource{name: "vm-plan", exists: map[string]bool{"process.cpu.utilization": true, chstore.HostSysMemUse: true}}
	src.queryFn = func(q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if q.Name == chstore.HostSysMemUse {
			return []chstore.SpanMetricSeries{{GroupKey: []string{"srv", "used"}, Points: []chstore.SpanMetricPoint{pt(now, 100)}}}, nil
		}
		return []chstore.SpanMetricSeries{{GroupKey: []string{"srv", "svc", ""}, Points: []chstore.SpanMetricPoint{pt(now, 0.4)}}}, nil
	}
	rows, gaps, err := buildHostsMetric(context.Background(), src, now.Add(-5*time.Minute), now)
	if err != nil || len(rows) != 1 || !slices.Contains(gaps, hostsGapSystem) {
		t.Fatalf("%+v %v %v", rows, gaps, err)
	}
	if r := rows[0]; !r.HostLevel || r.HasCPU || r.CPUPct != 0 || r.MemBytes != 100 || r.App == nil || r.App.CPUPct != 40 {
		t.Fatalf("%+v", r)
	}
}

func TestHostsReadsSayWhatIsMissing(t *testing.T) {
	big := fmt.Errorf("%w: %w", errUpstream, promapi.ErrTooLarge)
	r := &hostsReads{errs: map[int]error{}}
	r.fail(0, "cpu", hostsGapCPU, context.DeadlineExceeded)
	r.fail(5, "memory", hostsGapMemory, big)
	// Every host is there, only its memory is not: no "some hosts never arrived".
	if !slices.Equal(r.gaps, []string{hostsGapCPU, hostsGapMemory}) || hostListComplete(&HostList{Gaps: r.gaps[1:]}) {
		t.Fatalf("%v", r.gaps)
	}
	if !errors.Is(r.firstErr(), errUpstream) {
		t.Fatalf("the backend's own reason comes first: %v", r.firstErr())
	}
	r.hostsMissing()
	if !slices.Contains(r.gaps, hostsGapSeries) {
		t.Fatalf("%v", r.gaps)
	}
}

// The total is a lower bound when the host set could not be read, also on the
// shortest range.
func TestHostsListSaysTheHostSetIsNotWhole(t *testing.T) {
	f := newFleetVM(t, 50, 2)
	f.breakReads("process_cpu_utilization", "jvm_memory_used")
	_, mux := f.mux()
	code, out := getFleet(t, mux, 5*time.Minute, "")
	if code != 200 || !slices.Contains(out.Gaps, hostsGapPartial) {
		t.Fatalf("%d total %d gaps %v", code, out.Total, out.Gaps)
	}
}

func TestHostListCapKeepsPodsWithProblemsBeforeSystemPods(t *testing.T) {
	rows := hostFleet(10, 0)
	for i := range 8 {
		rows[i].HostLevel, rows[i].App = true, &chstore.HostAppUsage{}
	}
	got := capHostRows(rows, &hostKeep{own: map[string]bool{"host-0009": true}}, 3)
	if len(got) != 3 || got[2].Host != "host-0009" {
		t.Fatalf("%+v", got)
	}
}

// Only the stopped hosts are unknown: the current numbers are shown, not a list
// that is minutes old, and the complete copy stays as it was.
func TestHostsListPrefersCurrentNumbersToAnOldList(t *testing.T) {
	f := newFleetVM(t, 50, 2)
	s, mux := f.mux()
	getFleet(t, mux, time.Hour, "")
	now := time.Now()
	key := hostsLastKey(metricSourceVM, now.Add(-time.Hour), now, now)
	waitFor(t, "the last complete list is stored", func() bool { _, ok := s.peekHosts(context.Background(), key, hostsLastMax); return ok })
	f.breakReads("<=") // the reads of stopped hosts
	code, out := getFleet(t, mux, time.Hour, "&refresh=1")
	if code != 200 || out.Stale != nil || out.Total != 52 || !slices.Equal(out.Gaps, []string{hostsGapOlder}) {
		t.Fatalf("%d total %d stale %v gaps %v", code, out.Total, out.Stale, out.Gaps)
	}
	if a, ok := s.peekHosts(context.Background(), key, hostsLastMax); !ok || len(a.List.Gaps) != 0 {
		t.Fatalf("%v %+v", ok, a.List)
	}
	n := len(f.requests())
	if _, _ = getFleet(t, mux, time.Hour, ""); len(f.requests()) != n {
		t.Fatal("not cached")
	}
}
