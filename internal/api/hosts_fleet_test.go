package api

// v0.10.2720 — operator: /hosts opened empty on an install with thousands of
// pods ("Could not read the data"). An httptest VictoriaMetrics with a large
// fleet, read through the real client and the real handlers.

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache/cachetest"
)

// fleetVM — pods with a JVM (cpu, heap + non-heap, heap limit) and servers that
// send only system.*. It knows the few MetricsQL shapes these reads use.
type fleetVM struct {
	*fakeVM
	pods, servers []string
	// broken: metric (label spelling) or path part → 422; "*" = everything.
	broken atomic.Pointer[[]string]
	hang   atomic.Pointer[string]
	gone   chan struct{}
}

func podNames(n int) []string {
	const end = "bcdfghjklmnpqrstvwxz2456789"
	r := rand.New(rand.NewSource(1))
	out := make([]string, n)
	for i := range out {
		var b [5]byte
		for j := range b {
			b[j] = end[r.Intn(len(end))]
		}
		out[i] = fmt.Sprintf("customer-notification-dispatcher-%04d-6c9f8d7b54-%s", i, b[:])
	}
	return out
}

var fleetMetrics = []string{"process_cpu_utilization", "jvm_memory_used", "jvm_memory_limit", "system_cpu_utilization", "system_memory_usage"}

var fleetHostMatcher = regexp.MustCompile(`host_name(=~|!~)"([^"]*)"`)

func newFleetVM(t *testing.T, pods, servers int) *fleetVM {
	t.Helper()
	resetHostSysPlans()
	t.Cleanup(resetHostSysPlans)
	f := &fleetVM{pods: podNames(pods), gone: make(chan struct{})}
	for i := range servers {
		f.servers = append(f.servers, fmt.Sprintf("srv-%02d", i))
	}
	f.fakeVM = newFakeVM(t, f.answer)
	t.Cleanup(func() { close(f.gone) }) // before the server's Close
	return f
}

func (f *fleetVM) breakReads(parts ...string) { f.broken.Store(&parts) }

func (f *fleetVM) answer(path string, v url.Values) (int, string) {
	q := v.Get("query") + v.Get("match[]")
	if b := f.broken.Load(); b != nil {
		for _, part := range *b {
			if part == "*" || strings.Contains(path+" "+q, part) {
				return 422, `{"status":"error","errorType":"422","error":"cannot select more than -search.maxSamplesPerQuery samples"}`
			}
		}
	}
	if h := f.hang.Load(); h != nil && strings.Contains(q, *h) && !strings.Contains(path, "__name__") {
		<-f.gone
	}
	if strings.Contains(path, "__name__") {
		var have []string
		for _, m := range fleetMetrics {
			if strings.Contains(q, m) {
				have = append(have, m)
			}
		}
		b, _ := json.Marshal(have)
		return 200, `{"status":"success","data":` + string(b) + `}`
	}
	if path == "/api/v1/labels" {
		return 200, `{"status":"success","data":["cpu","host_name","state"]}`
	}
	if strings.Contains(q, "limitk(") {
		if !slices.ContainsFunc(fleetMetrics, func(m string) bool { return strings.Contains(q, m) }) {
			return 200, vmVector(nil, false)
		}
		return 200, vmVector([]vmSeries{{labels: map[string]string{"host_name": "srv-00", "state": "used", "cpu": "0"}, values: []float64{1}}}, false)
	}
	return 200, f.eval(path, q, v)
}

func (f *fleetVM) eval(path, q string, v url.Values) string {
	instant := path == "/api/v1/query"
	at := v.Get("time")
	if !instant {
		at = v.Get("end")
	}
	end, _ := strconv.ParseFloat(at, 64)
	var stamps []int64
	if instant {
		stamps = []int64{int64(end)}
	} else {
		start, _ := strconv.ParseFloat(v.Get("start"), 64)
		step, _ := strconv.ParseFloat(strings.TrimSuffix(v.Get("step"), "s"), 64)
		for ts := start; ts <= end; ts += max(step, 1) {
			stamps = append(stamps, int64(ts))
		}
	}
	seen := strings.Contains(q, "tlast_over_time")
	hosts := func(all []string) []string {
		if seen && strings.Contains(q, "<=") {
			return nil // nobody stopped
		}
		// The first selector only: the arms of an "or" repeat it.
		sel, _, _ := strings.Cut(q, "}")
		out := all
		for _, m := range fleetHostMatcher.FindAllStringSubmatch(sel, -1) {
			re := regexp.MustCompile("^(?:" + m[2] + ")$")
			var some []string
			for _, h := range out {
				if re.MatchString(h) == (m[1] == "=~") {
					some = append(some, h)
				}
			}
			out = some
		}
		return out
	}
	var b strings.Builder
	n := 0
	row := func(labels string, value float64) {
		if n > 0 {
			b.WriteByte(',')
		}
		n++
		if seen {
			value = end - 20
		}
		b.WriteString(`{"metric":{` + labels + `},`)
		val := strconv.FormatFloat(value, 'f', -1, 64)
		if instant {
			b.WriteString(`"value":[` + at + `,"` + val + `"]}`)
			return
		}
		b.WriteString(`"values":[`)
		for i, ts := range stamps {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `[%d,"%s"]`, ts, val)
		}
		b.WriteString(`]}`)
	}
	pod := func(h, more string) string {
		return `"host_name":"` + h + `","service_name":"` + h[:len("customer-notification-dispatcher-0000")] + `"` + more
	}
	switch {
	case seen && strings.Contains(q, "system_"):
		for _, h := range hosts(f.servers) {
			row(`"host_name":"`+h+`"`, 0)
		}
	case strings.Contains(q, "system_cpu_utilization"):
		for _, h := range hosts(f.servers) {
			row(`"host_name":"`+h+`"`, 0.99)
		}
	case strings.Contains(q, "system_memory_usage"):
		for _, h := range hosts(f.servers) {
			row(`"host_name":"`+h+`","state":"used"`, 3e9)
			row(`"host_name":"`+h+`","state":"free"`, 1e9)
		}
	case seen:
		for _, h := range hosts(f.pods) {
			row(pod(h, ""), 0)
		}
	case strings.Contains(q, "process_cpu_utilization"):
		for _, h := range hosts(f.pods) {
			row(pod(h, ""), 0.4123456789012345)
		}
	case strings.Contains(q, "jvm_memory_used"):
		for _, h := range hosts(f.pods) {
			row(pod(h, `,"jvm_memory_type":"heap"`), 600000000)
			row(pod(h, `,"jvm_memory_type":"non_heap"`), 200000000)
		}
	case strings.Contains(q, "jvm_memory_limit"):
		for _, h := range hosts(f.pods) {
			row(pod(h, `,"jvm_memory_type":"heap"`), 1000000000)
		}
	}
	kind := "matrix"
	if instant {
		kind = "vector"
	}
	return `{"status":"success","isPartial":false,"data":{"resultType":"` + kind + `","result":[` + b.String() + `]}}`
}

// mux — a Server over this VM with a shared cache that keeps values.
func (f *fleetVM) mux() (*Server, *http.ServeMux) {
	s := f.server()
	s.cache = cachetest.NewMem()
	mux := http.NewServeMux()
	s.registerHostRoutes(mux)
	return s, mux
}

// patientHostReads — the size of an answer is tested, not this machine's speed.
func patientHostReads(t *testing.T) {
	one, all := hostsReadTimeout, hostsReadBudget
	hostsReadTimeout, hostsReadBudget = 2*time.Minute, 4*time.Minute
	t.Cleanup(func() { hostsReadTimeout, hostsReadBudget = one, all })
}

type fleetBody struct {
	Hosts []struct {
		Host      string
		CPUPct    float64
		HasCPU    bool
		MemBytes  float64
		MemPct    float64
		Up        bool
		LastSeen  int64
		HostLevel bool
	}
	Total     int
	Truncated bool
	Gaps      []string
	Stale     *struct{ AgeSec int64 }
	Error     string
}

func getFleet(t *testing.T, mux *http.ServeMux, window time.Duration, more string) (int, fleetBody) {
	t.Helper()
	now := time.Now()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", fmt.Sprintf("/api/hosts?from=%d&to=%d%s", now.Add(-window).UnixNano(), now.UnixNano(), more), nil))
	var out fleetBody
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%d %q: %v", w.Code, w.Body.String()[:min(300, w.Body.Len())], err)
	}
	return w.Code, out
}

func TestHostsListOpensWithThousandsOfPods(t *testing.T) {
	patientHostReads(t)
	const pods, servers = 22_000, 40 // two memory series each: past 8 MiB in one answer
	f := newFleetVM(t, pods, servers)
	_, mux := f.mux()
	for _, window := range []time.Duration{30 * time.Minute, time.Hour} {
		code, out := getFleet(t, mux, window, "")
		if code != 200 {
			t.Fatalf("%s: %d %s", window, code, out.Error)
		}
		if out.Total != pods+servers || len(out.Hosts) != out.Total || out.Truncated {
			t.Fatalf("%s: total %d shown %d truncated %v gaps %v", window, out.Total, len(out.Hosts), out.Truncated, out.Gaps)
		}
		if slices.Contains(out.Gaps, "series_cap") {
			t.Fatalf("%s: every pod was read: %v", window, out.Gaps)
		}
		got := 0
		for _, h := range out.Hosts {
			switch {
			case h.HostLevel: // 1 % CPU: the first to go before this version
				got++
				if h.CPUPct > 1.1 || !h.HasCPU || h.MemPct != 75 || !h.Up {
					t.Fatalf("server %+v", h)
				}
			case h.MemBytes != 800000000 || h.MemPct != 60 || !h.HasCPU || !h.Up || h.LastSeen == 0:
				t.Fatalf("pod %+v", h)
			}
		}
		if got != servers {
			t.Fatalf("%s: %d of %d servers are in the list", window, got, servers)
		}
	}
}
