package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestTraceDetailKeyCursor(t *testing.T) {
	if traceDetailKey("abc", nil) != "trace:v8:abc" {
		t.Error("imleçsiz anahtar")
	}
	c, _ := chstore.ParseTraceCursor("a:5:ff")
	if traceDetailKey("abc", &c) != "trace:v8:abc:c=a:5:ff" {
		t.Errorf("imleç anahtarda: %s", traceDetailKey("abc", &c))
	}
	if traceStepSamplesKey("t", "a", "bc") == traceStepSamplesKey("t", "ab", "c") {
		t.Error("servis / ad ayrımı anahtarda")
	}
}

// Bozuk imleç / kimlik / eksik parametre: 400, sorgu yok (store nil — dokunulsa panik).
func TestTraceNavBadRequests(t *testing.T) {
	s := &Server{}
	cases := []struct {
		h    http.HandlerFunc
		url  string
		id   string
		code int
	}{
		{s.getTrace, "/api/traces/ab?cursor=x:1", "ab", 400},
		{s.getTraceTimeline, "/api/traces/zz/timeline", "zz", 400},
		{s.getTraceSteps, "/api/traces/zz/steps", "zz", 400},
		{s.getTraceStepSamples, "/api/traces/ab/steps/samples?service=a", "ab", 400},
		{s.getTraceStepSamples, "/api/traces/ab/steps/samples?service=a&name=" + strings.Repeat("x", 2000), "ab", 400},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", c.url, nil)
		r.SetPathValue("id", c.id)
		w := httptest.NewRecorder()
		c.h(w, r)
		if w.Code != c.code {
			t.Errorf("%s → %d", c.url, w.Code)
		}
	}
	if !errors.Is(traceNavErr(chstore.ErrTraceWindowUnknown), errNotFound) {
		t.Error("pencere yok → 404")
	}
}

// Rol kapısı yok (viewer okur), kendi dosyası, önbellekli.
func TestTraceNavRoutesRegistered(t *testing.T) {
	b, err := os.ReadFile("trace_nav.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	for _, want := range []string{`/api/traces/{id}/timeline", s.getTraceTimeline)`, `/api/traces/{id}/steps", s.getTraceSteps)`,
		`/api/traces/{id}/steps/samples", s.getTraceStepSamples)`, `"trace-timeline:v2:"+id`, `"trace-steps:v1:"+id`, "withServerTiming(r)"} {
		if !strings.Contains(src, want) {
			t.Errorf("trace_nav.go %q taşımalı", want)
		}
	}
	if strings.Contains(src, "RequireRole") || strings.Contains(src, "RequireAnyRole") {
		t.Error("okuma uçları rol kapısız (viewer görür)")
	}
	if _, ok := extraRouteRegistrars["trace-nav"]; !ok {
		t.Error("defter kaydı")
	}
}

// İmleçli gövde: Page okuyucusu (CH) kullanılır, Tempo-önce birincil atlanır;
// boş dilimde de künye döner.
func TestTraceDetailPayloadCursor(t *testing.T) {
	f := &fakeTraceDetailDeps{}
	var gotCur chstore.TraceCursor
	pg := &chstore.TracePage{From: 5001, To: 10000, Next: "a:9:ff"}
	page := []chstore.SpanRow{{TraceID: "t1", SpanID: "s", StartTime: 1, EndTime: 2}}
	old := traceDetailDepsSeam
	traceDetailDepsSeam = func() traceDetailDeps {
		d := f.deps()
		d.Page = func(_ context.Context, _ string, c chstore.TraceCursor) (chstore.TraceRead, error) {
			gotCur = c
			return chstore.TraceRead{Spans: page, Partial: &chstore.TraceDetailPartial{Total: 842617, Shown: 1, Page: pg}}, nil
		}
		return d
	}
	defer func() { traceDetailDepsSeam = old }()
	c, _ := chstore.ParseTraceCursor("a:5:ff")
	out, _, err := (&Server{}).traceDetailPayloadCursor(context.Background(), "t1", time.Time{}, &c)
	if err != nil || gotCur.String() != "a:5:ff" || len(f.hints) != 0 {
		t.Fatalf("err=%v cur=%v primary=%d", err, gotCur, len(f.hints))
	}
	p, _ := out["partial"].(*chstore.TraceDetailPartial)
	if p == nil || p.Page == nil || p.Page.From != 5001 || out["source"] != traceSourceCH {
		t.Fatalf("künye %+v", out)
	}
	page = nil // son dilimin ötesi
	out, _, _ = (&Server{}).traceDetailPayloadCursor(context.Background(), "t1", time.Time{}, &c)
	if _, ok := out["partial"]; !ok {
		t.Error("boş dilimde künye")
	}
	// İmleçsiz yol değişmedi: birincil çözüm.
	f.primary = []chstore.SpanRow{{TraceID: "t1", SpanID: "s"}}
	if _, _, err := (&Server{}).traceDetailPayload(context.Background(), "t1", time.Time{}); err != nil || len(f.hints) != 1 {
		t.Errorf("imleçsiz birincil: %v %d", err, len(f.hints))
	}
}

func TestParseTraceGroupPath(t *testing.T) {
	if p, err := parseTraceGroupPath(""); err != nil || len(p) != 0 {
		t.Fatal("boş = kökler")
	}
	p, err := parseTraceGroupPath(`[{"service":"batch-job","name":"job.run"},{"service":"batch-job","name":"iteration"}]`)
	if err != nil || len(p) != 2 || p[1].Name != "iteration" {
		t.Fatalf("%v %v", p, err)
	}
	for _, bad := range []string{"x", `[{"service":"a"}]`, `[{"service":"","name":"b"}]`, "[" + strings.Repeat(`{"service":"a","name":"b"},`, 16) + `{"service":"a","name":"b"}]`} {
		if _, err := parseTraceGroupPath(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	a := traceGroupsKey("t", []chstore.TraceGroupKey{{Service: "a", Name: "bc"}})
	b := traceGroupsKey("t", []chstore.TraceGroupKey{{Service: "ab", Name: "c"}})
	c := traceGroupsKey("t", nil)
	if a == b || a == c || !strings.HasPrefix(c, "trace-groups:v2:t:0:") {
		t.Errorf("anahtar: %s %s %s", a, b, c)
	}
	r := httptest.NewRequest("GET", "/api/traces/ab/groups?path=x", nil)
	r.SetPathValue("id", "ab")
	w := httptest.NewRecorder()
	(&Server{}).getTraceGroups(w, r)
	if w.Code != 400 {
		t.Errorf("bozuk yol 400: %d", w.Code)
	}
	src, _ := os.ReadFile("trace_nav.go")
	if !strings.Contains(string(src), `/api/traces/{id}/groups", s.getTraceGroups)`) {
		t.Error("route")
	}
}

// v0.10.2553 — yetim işareti ve dala özel örnek ucu.
func TestTraceGroupOrphanPathAndSamples(t *testing.T) {
	p, err := parseTraceGroupPath(`[{"orphan":true},{"service":"batch-job","name":"iteration"}]`)
	if err != nil || !p[0].Orphan || p[1].Name != "iteration" {
		t.Fatalf("%v %v", p, err)
	}
	for _, bad := range []string{`[{"service":"a","name":"b"},{"orphan":true}]`, `[{"orphan":true,"service":"x"}]`} {
		if _, err := parseTraceGroupPath(bad); err == nil {
			t.Errorf("%q reddedilmeli", bad)
		}
	}
	if traceGroupsKey("t", []chstore.TraceGroupKey{{Orphan: true}}) == traceGroupsKey("t", []chstore.TraceGroupKey{{}}) {
		t.Error("yetim anahtarda")
	}
	for _, u := range []string{"/api/traces/ab/groups/samples", `/api/traces/ab/groups/samples?path=[{"orphan":true}]`, "/api/traces/ab/groups/samples?path=x"} {
		r := httptest.NewRequest("GET", u, nil)
		r.SetPathValue("id", "ab")
		w := httptest.NewRecorder()
		(&Server{}).getTraceGroupSamples(w, r)
		if w.Code != 400 {
			t.Errorf("%s → %d", u, w.Code)
		}
	}
	src, _ := os.ReadFile("trace_nav.go")
	if !strings.Contains(string(src), `/api/traces/{id}/groups/samples", s.getTraceGroupSamples)`) {
		t.Error("route")
	}
}
