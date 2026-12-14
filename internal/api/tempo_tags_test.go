package api

// v0.10.2633 — operator-reported: Coremetry as a Grafana Tempo datasource was
// slow. Every tag call read the whole last 24 h of raw spans and a search
// without start / end read the whole table. Pins: a search always has a
// window, tag values come from the planned source, and the raw attribute
// read is sampled, one hour wide and limited to the asked scope.

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTempoSearchWindow(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cases := []struct {
		name       string
		start, end int64
		from, to   time.Time
	}{
		{"both given", 1_799_990_000, 1_799_995_000, time.Unix(1_799_990_000, 0), time.Unix(1_799_995_000, 0)},
		{"none: last hour", 0, 0, now.Add(-time.Hour), now},
		{"start only: up to now", 1_799_990_000, 0, time.Unix(1_799_990_000, 0), now},
		{"end only: the hour before it", 0, 1_799_995_000, time.Unix(1_799_995_000, 0).Add(-time.Hour), time.Unix(1_799_995_000, 0)},
	}
	for _, c := range cases {
		from, to := tempoSearchWindow(c.start, c.end, now)
		if !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%s: got %v – %v, want %v – %v", c.name, from, to, c.from, c.to)
		}
		if from.IsZero() || to.IsZero() || !to.After(from) {
			t.Errorf("%s: window must be bounded, got %v – %v", c.name, from, to)
		}
	}
}

func TestTempoSearchLimit(t *testing.T) {
	for in, want := range map[int]int{0: 20, -5: 20, 20: 20, 1000: 1000, 50000: tempoSearchLimitMax} {
		if got := tempoSearchLimit(in); got != want {
			t.Errorf("tempoSearchLimit(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestTempoTagValuePlan(t *testing.T) {
	cases := map[string]tempoTagPlan{
		"service.name":          {Kind: "service"},
		"resource.service.name": {Kind: "service"},
		"name":                  {Kind: "name"},
		"kind":                  {Kind: "kind"},
		"status":                {Kind: "status"},
		"span.http.route":       {Kind: "attr", Key: "http.route", Span: true},
		"resource.k8s.pod.name": {Kind: "attr", Key: "k8s.pod.name", Resource: true},
		"http.route":            {Kind: "attr", Key: "http.route", Span: true, Resource: true},
		".http.route":           {Kind: "attr", Key: "http.route", Span: true, Resource: true},
	}
	for key, want := range cases {
		if got := tempoTagValuePlan(key); got != want {
			t.Errorf("tempoTagValuePlan(%q) = %+v, want %+v", key, got, want)
		}
	}
}

func TestTempoAttrValuesSQL(t *testing.T) {
	win := int64(time.Hour / time.Second)
	cases := []struct {
		key      string
		legs     int
		has, not []string
		args     []any
	}{
		{"span.http.route", 1, []string{"has(attr_keys, ?)"}, []string{"res_keys"}, []any{"http.route", win, "http.route"}},
		{"resource.k8s.pod.name", 1, []string{"has(res_keys, ?)"}, []string{"attr_keys"}, []any{"k8s.pod.name", win, "k8s.pod.name"}},
		{"http.route", 2, []string{"has(attr_keys, ?)", "has(res_keys, ?)", "UNION ALL"}, nil,
			[]any{"http.route", win, "http.route", "http.route", win, "http.route"}},
	}
	for _, c := range cases {
		sql, args := tempoAttrValuesSQL(tempoTagValuePlan(c.key))
		if n := strings.Count(sql, "FROM spans"); n != c.legs {
			t.Errorf("%s: %d legs, want %d", c.key, n, c.legs)
		}
		if n := strings.Count(sql, "toIntervalSecond(?)"); n != c.legs {
			t.Errorf("%s: every leg needs the bound window, got %d", c.key, n)
		}
		for _, h := range append(c.has, "max_execution_time = 5", "LIMIT 200000", "LIMIT 500") {
			if !strings.Contains(sql, h) {
				t.Errorf("%s: SQL lacks %q", c.key, h)
			}
		}
		for _, h := range append(c.not, "24 HOUR") {
			if strings.Contains(sql, h) {
				t.Errorf("%s: SQL must not contain %q", c.key, h)
			}
		}
		if !reflect.DeepEqual(args, c.args) {
			t.Errorf("%s: args %v, want %v", c.key, args, c.args)
		}
	}
}

func TestTempoSortedCopy(t *testing.T) {
	if got := tempoSortedCopy(nil); got == nil || len(got) != 0 {
		t.Errorf("nil input must give an empty non-nil slice, got %#v", got)
	}
	if got := tempoSortedCopy([]string{"b", "", "a", "b"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

// The Tempo files must not go back to scanning a day of raw spans for a
// dropdown: no DISTINCT / arrayJoin over spans with a 24-hour window.
func TestTempoTagsDoNotScanADayOfRawSpans(t *testing.T) {
	for _, f := range []string{"tempo.go", "tempo_tags.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if strings.Contains(line, "FROM spans") && strings.Contains(line, "24 HOUR") {
				t.Errorf("%s:%d reads raw spans over 24 h: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}
