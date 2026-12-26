package vmetrics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

var latestTo = time.Unix(1_700_000_000, 0)

func latestFilter(agg string, window time.Duration) chstore.MetricQueryFilter {
	return chstore.MetricQueryFilter{Name: "process.cpu.utilization", Aggregation: agg, GroupBy: []string{"host.name", "service.name"},
		From: latestTo.Add(-window), To: latestTo}
}

func TestBuildLatest(t *testing.T) {
	const by = "by (host_name, service_name) (last_over_time("
	for _, c := range []struct {
		name string
		q    LatestQuery
		want []string
		not  string
	}{
		{"last, short window: one arm", LatestQuery{Filter: latestFilter("last", 5*time.Minute)}, []string{"max " + by, "[300s]"}, " or max"},
		{"last, long window: the newest first", LatestQuery{Filter: latestFilter("last", time.Hour)}, []string{"[300s]", " or max " + by, "[3600s]"}, ""},
		// A restarted process leaves its old series in the window.
		{"sum counts only what reports now", LatestQuery{Filter: latestFilter("sum", 5*time.Minute)}, []string{"sum " + by, "[90s]", " or sum " + by, "[300s]"}, "max"},
		{"stopped groups", LatestQuery{Filter: latestFilter("last", time.Hour), StoppedAt: latestTo.Add(-5 * time.Minute), StoppedBy: []string{"host.name"}},
			[]string{") and on (host_name) (max by (host_name) (tlast_over_time(", "[3600s])) <= 1699999700.000)"}, ""},
	} {
		got, err := buildLatest(c.q, "")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		at := 0
		for _, w := range c.want {
			i := strings.Index(got[at:], w)
			if i < 0 {
				t.Fatalf("%s: %q not in order in %s", c.name, w, got)
			}
			at += i + len(w)
		}
		if c.not != "" && strings.Contains(got, c.not) {
			t.Fatalf("%s: %q in %s", c.name, c.not, got)
		}
	}
	if _, err := buildLatest(LatestQuery{Filter: latestFilter("p99", time.Hour)}, ""); err == nil {
		t.Fatal("a percentile has no latest value here")
	}
}

// Every host is in exactly one part, whatever its name ends in.
func TestSplitMatchersCoverEveryHostOnce(t *testing.T) {
	re := regexp.MustCompile(`^host_name(=~|!~)"(.*)"$`)
	for before := range splitDepth {
		parts := splitMatchers("host_name", before)
		for _, h := range []string{"", "a", "7", "é", "web-0417", "web-01", "pod-6c9f8d7b54-x2k9q", "pod-0", "SRV", "host.example", "x-é"} {
			n := 0
			for _, p := range parts {
				m := re.FindStringSubmatch(p)
				if m == nil {
					t.Fatal(p)
				}
				if regexp.MustCompile("^(?:"+m[2]+")$").MatchString(h) == (m[1] == "=~") {
					n++
				}
			}
			if n != 1 {
				t.Errorf("%d: %q is in %d parts", before, h, n)
			}
		}
	}
}

func latestServer(t *testing.T, answer func(q string) (int, string)) (*Service, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		asked = append(asked, r.Form.Get("query"))
		code, body := answer(r.Form.Get("query"))
		w.WriteHeader(code)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	s := New()
	s.Configure(Settings{Enabled: true, BaseURL: srv.URL})
	return s, &asked
}

func vectorOf(partial bool, hosts ...string) string {
	rows := make([]string, len(hosts))
	for i, h := range hosts {
		rows[i] = fmt.Sprintf(`{"metric":{"host_name":%q,"service_name":"s"},"value":[1700000000,"1699999990.5"]}`, h)
	}
	return fmt.Sprintf(`{"status":"success","isPartial":%v,"data":{"resultType":"vector","result":[%s]}}`, partial, strings.Join(rows, ","))
}

func TestQueryMetricLatestSplitsOnlyWhenTooLarge(t *testing.T) {
	big := strings.Repeat(" ", promapi.MaxBodyBytes+1)
	n := 0
	s, asked := latestServer(t, func(q string) (int, string) {
		if !strings.Contains(q, "host_name=~") && !strings.Contains(q, "host_name!~") {
			return 200, big
		}
		if n++; n == 2 {
			return 422, `{"status":"error","error":"no"}`
		}
		return 200, vectorOf(false, fmt.Sprintf("h%d", n))
	})
	out, err := s.QueryMetricLatest(context.Background(), LatestQuery{Filter: latestFilter("last", 5*time.Minute)})
	if err == nil || len(out) != 3 || len(*asked) != 5 {
		t.Fatalf("%d series, %d queries, %v", len(out), len(*asked), err)
	}

	s, asked = latestServer(t, func(string) (int, string) { return 422, `{"status":"error","error":"no"}` })
	if _, err := s.QueryMetricLatest(context.Background(), LatestQuery{Filter: latestFilter("last", 5*time.Minute)}); err == nil || len(*asked) != 1 {
		t.Fatalf("another error is not asked again in parts: %d queries, %v", len(*asked), err)
	}
}

func TestQueryMetricLatestNeverReturnsACutSet(t *testing.T) {
	hosts := make([]string, promapi.MaxSeriesParsed+1)
	for i := range hosts {
		hosts[i] = fmt.Sprintf("h%d", i)
	}
	s, _ := latestServer(t, func(string) (int, string) { return 200, vectorOf(false, hosts...) })
	f := latestFilter("last", 5*time.Minute)
	if out, err := s.QueryMetricLatest(context.Background(), LatestQuery{Filter: f}); !errors.Is(err, promapi.ErrTooLarge) || len(out) != 0 {
		t.Fatalf("%d series, %v", len(out), err)
	}
}

func TestQueryMetricLatestSaysPartial(t *testing.T) {
	s, _ := latestServer(t, func(string) (int, string) { return 200, vectorOf(true, "a") })
	out, err := s.QueryMetricLatest(context.Background(), LatestQuery{Filter: latestFilter("last", 5*time.Minute)})
	if !errors.Is(err, ErrPartial) || len(out) != 1 || out[0].Points[0].Time != latestTo.UnixNano() {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestMetricLastSeenIsTheSamplesOwnTime(t *testing.T) {
	s, asked := latestServer(t, func(string) (int, string) { return 200, vectorOf(false, "a") })
	out, err := s.MetricLastSeen(context.Background(), LastSeenQuery{Names: []string{"process.cpu.utilization", "jvm.memory.used"},
		GroupBy: []string{"host.name", "service.name"}, From: latestTo.Add(-time.Hour), To: latestTo, StoppedAt: latestTo.Add(-5 * time.Minute)})
	if err != nil || len(out) != 1 || !time.Unix(0, out[0].Points[0].Time).Equal(time.UnixMilli(1_699_999_990_500)) || out[0].GroupKey[0] != "a" {
		t.Fatalf("%+v %v", out, err)
	}
	if q := (*asked)[0]; !strings.HasPrefix(q, "max by (host_name, service_name) (tlast_over_time(") || !strings.HasSuffix(q, "[3600s])) <= 1699999700.000") {
		t.Fatal(q)
	}
}
