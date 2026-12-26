package api

// v0.10.2720 — one read that fails, hangs or comes in part leaves its own column
// unknown; the last complete list stands in when there is one.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

func TestHostsListWithOneReadMissing(t *testing.T) {
	for _, c := range []struct {
		name   string
		broken []string
		gaps   []string
		check  func(cpu, mem, pct bool) bool // of a pod
	}{
		{"memory", []string{"jvm_memory_used"}, []string{"memory_unread"}, func(cpu, mem, pct bool) bool { return cpu && !mem && !pct }},
		{"cpu", []string{"process_cpu_utilization"}, []string{"cpu_unread"}, func(cpu, mem, pct bool) bool { return !cpu && mem && pct }},
		{"limit", []string{"jvm_memory_limit"}, []string{"limit_unread"}, func(cpu, mem, pct bool) bool { return cpu && mem && !pct }},
		{"times", []string{"tlast_over_time"}, []string{"seen_unread"}, func(cpu, mem, pct bool) bool { return cpu && mem && pct }},
		{"label endpoints", []string{"/api/v1/label"}, nil, func(cpu, mem, pct bool) bool { return cpu && mem && pct }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFleetVM(t, 50, 2)
			f.breakReads(c.broken...)
			_, mux := f.mux()
			code, out := getFleet(t, mux, 5*time.Minute, "")
			// The sample times fail with the values here, so the host set is not
			// known to be whole either.
			gaps := slices.DeleteFunc(out.Gaps, func(g string) bool { return c.name != "times" && (g == hostsGapSeen || g == hostsGapPartial) })
			if code != 200 || out.Total != 52 || !slices.Equal(gaps, c.gaps) {
				t.Fatalf("%d total %d gaps %v %s", code, out.Total, out.Gaps, out.Error)
			}
			for _, h := range out.Hosts {
				if !h.Up {
					t.Fatalf("silent because a read failed: %+v", h)
				}
				if !h.HostLevel && !c.check(h.HasCPU, h.MemBytes > 0, h.MemPct > 0) {
					t.Fatalf("%+v", h)
				}
				if h.HostLevel && (h.MemPct != 75 || !h.HasCPU) {
					t.Fatalf("server %+v", h)
				}
			}
		})
	}
}

func TestHostsListKeepsServersWhoseValuesAreUnread(t *testing.T) {
	f := newFleetVM(t, 3, 2)
	f.breakReads(`{__name__=~"system_cpu`, "avg by (host_name)")
	_, mux := f.mux()
	code, out := getFleet(t, mux, 5*time.Minute, "")
	servers := 0
	for _, h := range out.Hosts {
		if h.HostLevel {
			servers++
			if h.HasCPU || h.MemPct != 75 || !h.Up {
				t.Fatalf("%+v", h)
			}
		}
	}
	if code != 200 || servers != 2 || !slices.Contains(out.Gaps, "system_unread") {
		t.Fatalf("%d servers %d gaps %v", code, servers, out.Gaps)
	}
}

func TestHostsListDoesNotWaitForAHangingRead(t *testing.T) {
	old := hostsReadTimeout
	hostsReadTimeout = 300 * time.Millisecond
	defer func() { hostsReadTimeout = old }()
	f := newFleetVM(t, 50, 2)
	hang := "jvm_memory_used"
	f.hang.Store(&hang)
	_, mux := f.mux()
	start := time.Now()
	code, out := getFleet(t, mux, time.Hour, "")
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("waited %s", d)
	}
	if code != 200 || out.Total != 52 || !slices.Contains(out.Gaps, "memory_unread") {
		t.Fatalf("%d total %d gaps %v", code, out.Total, out.Gaps)
	}
}

func TestHostsListServesTheLastCompleteList(t *testing.T) {
	f := newFleetVM(t, 50, 2)
	s, mux := f.mux()
	if code, out := getFleet(t, mux, time.Hour, ""); code != 200 || len(out.Gaps) != 0 || out.Stale != nil {
		t.Fatalf("%d %+v", code, out.Gaps)
	}
	now := time.Now()
	key := hostsLastKey(metricSourceVM, now.Add(-time.Hour), now, now)
	waitFor(t, "the last complete list is stored", func() bool { _, ok := s.peekHosts(context.Background(), key, hostsLastMax); return ok })

	for _, broken := range []string{"*", "jvm_memory_used"} {
		f.breakReads(broken)
		// refresh=1 passes the 60 s slot, as its expiry would.
		code, out := getFleet(t, mux, time.Hour, "&refresh=1")
		if code != 200 || out.Total != 52 || out.Stale == nil || len(out.Gaps) != 0 || out.Hosts[0].MemBytes == 0 {
			t.Fatalf("%s: %d total %d stale %v gaps %v", broken, code, out.Total, out.Stale, out.Gaps)
		}
	}
	// Another range length has no copy: its own answer, not this one's.
	if code, out := getFleet(t, mux, 30*time.Minute, ""); code != 200 || out.Stale != nil || !slices.Contains(out.Gaps, "memory_unread") {
		t.Fatalf("%d stale %v gaps %v", code, out.Stale, out.Gaps)
	}
	// Too old: not served any more.
	s.l1 = newL1Cache(64)
	s.keepHosts(key, hostListAttempt{At: now.Add(-hostsLastMax - time.Second), List: &HostList{Total: 9}}, hostsLastMax)(context.Background(), time.Second)
	f.breakReads("*")
	if code, _ := getFleet(t, mux, time.Hour, "&refresh=1"); code != http.StatusBadGateway {
		t.Fatalf("code %d", code)
	}
}

func TestHostsListFailureIsRememberedNotRepeated(t *testing.T) {
	f := newFleetVM(t, 50, 2)
	f.breakReads("*")
	_, mux := f.mux()
	code, out := getFleet(t, mux, time.Hour, "")
	if code != http.StatusBadGateway || !strings.Contains(out.Error, "maxSamplesPerQuery") {
		t.Fatalf("%d %q", code, out.Error)
	}
	n := len(f.requests())
	code, again := getFleet(t, mux, time.Hour, "")
	if code != http.StatusBadGateway || again.Error != out.Error || len(f.requests()) != n {
		t.Fatalf("%d %q, %d new requests", code, again.Error, len(f.requests())-n)
	}
	f.breakReads()
	if code, out := getFleet(t, mux, time.Hour, "&refresh=1"); code != 200 || out.Total != 52 {
		t.Fatalf("refresh must ask again: %d %d", code, out.Total)
	}
}

func TestHostsListLeftByItsCallerIsNoResult(t *testing.T) {
	f := newFleetVM(t, 5, 0)
	hang := "jvm_memory_used"
	f.hang.Store(&hang)
	s, _ := f.mux()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	src := s.metricSource()
	now := time.Now()
	from := now.Add(-5 * time.Minute)
	if _, err := s.hostsListRead(src, from, now, false)(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if _, ok := s.peekHosts(context.Background(), hostsListKey(src, from, now)+":try", time.Hour); ok {
		t.Fatal("a read cut by its caller was remembered")
	}
}

func TestHostsLastKey(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	key := func(from, to time.Duration) string { return hostsLastKey("vm", now.Add(from), now.Add(to), now) }
	if key(-time.Hour, 0) != key(-time.Hour-2*time.Minute, -2*time.Minute) {
		t.Fatal("the same range ending about now shares the copy")
	}
	if key(-time.Hour, 0) == key(-30*time.Minute, 0) || key(-3*time.Hour, -2*time.Hour) == key(-4*time.Hour, -3*time.Hour) {
		t.Fatal("different ranges share a copy")
	}
	if !hostsLastWritable(now.Add(-time.Hour), now, now) || hostsLastWritable(now.Add(-time.Hour), now.Add(-3*time.Minute), now) {
		t.Fatal("only a list that ends now becomes the live copy")
	}
}

func TestHostListCapKeepsServersBeforePods(t *testing.T) {
	rows := hostFleet(30, 3)
	for _, i := range []int{0, 26, 29} { // busiest, idle, silent
		rows[i].HostLevel = true
	}
	rows[25].HostLevel, rows[25].App = true, &chstore.HostAppUsage{}
	keep := &hostKeep{own: map[string]bool{"host-0010": true}}
	got := capHostRows(rows, keep, 5)
	names := make([]string, len(got))
	for i, r := range got {
		names[i] = r.Host
	}
	if want := []string{"host-0000", "host-0010", "host-0025", "host-0026", "host-0029"}; !slices.Equal(names, want) {
		t.Fatalf("%v", names)
	}
}

// A sum with a part missing is not shown as the host's memory.
func TestDropHalfKnown(t *testing.T) {
	at := func(svc string, cpu, mem bool) *hostSample {
		return &hostSample{host: "h", service: svc, hasCPU: cpu, cpu: 0.2, hasMem: mem, mem: 100, memCap: 100, hasLim: true, lim: 200, limHeap: true}
	}
	samples := map[[2]string]*hostSample{{"h", "a"}: at("a", true, true), {"h", "b"}: at("b", true, false)}
	dropHalfKnown(samples, false, true, false)
	r := foldHostRows(samples, time.Now(), 60)[0]
	if !r.HasCPU || r.MemBytes != 0 || r.MemPct != 0 || len(r.Services) != 2 {
		t.Fatalf("%+v", r)
	}
	s := at("a", true, true)
	s.memLater = true
	samples = map[[2]string]*hostSample{{"h", "a"}: s}
	dropHalfKnown(samples, false, true, false)
	if r := foldHostRows(samples, time.Now(), 60)[0]; r.MemBytes != 100 || r.MemPct != 0 {
		t.Fatalf("process memory against a heap limit: %+v", r)
	}
}

// Half an answer of the backend itself (isPartial) is said, and never halves a JVM.
func TestHostsListSaysPartialAnswers(t *testing.T) {
	resetHostSysPlans()
	to := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	src := partialSource{boundedHostSource(to, false)}
	rows, gaps, err := buildHostsMetric(context.Background(), src, to.Add(-5*time.Minute), to)
	if err != nil || len(rows) != 1 || rows[0].CPUPct != 40 || rows[0].MemBytes != 0 || !slices.Equal(gaps, []string{hostsGapPartial}) {
		t.Fatalf("%+v %v %v", rows, gaps, err)
	}
}

type partialSource struct{ *fakeHostSource }

func (p partialSource) QueryMetricLatest(ctx context.Context, q vmetrics.LatestQuery) ([]chstore.SpanMetricSeries, error) {
	out, _ := p.fakeHostSource.QueryMetricLatest(ctx, q)
	return out, vmetrics.ErrPartial
}
