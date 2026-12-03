package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// qtFake — runQueryTraces için sahte okuyucular (servis toplamı, katalog).
type qtFake struct {
	got      []chstore.TraceFilter
	rows     []chstore.TraceRow
	spans    uint64
	services []string
	ops      []string
	svcCalls int
	opCalls  int
}

func (q *qtFake) backends() qtBackends {
	return qtBackends{
		traces: func(_ context.Context, f chstore.TraceFilter) ([]chstore.TraceRow, uint64, bool, error) {
			q.got = append(q.got, f)
			return q.rows, 0, false, nil
		},
		windowRED: func(context.Context, string, string, time.Time, time.Time) (chstore.ServiceWindowRED, error) {
			return chstore.ServiceWindowRED{Spans: q.spans}, nil
		},
		envCovers: func(context.Context, time.Time) bool { return true },
		services: func(context.Context) ([]string, error) {
			q.svcCalls++
			return q.services, nil
		},
		opNames: func(context.Context, string) ([]string, error) {
			q.opCalls++
			return q.ops, nil
		},
	}
}

func (q *qtFake) run(t *testing.T, args map[string]any) cosreResult {
	t.Helper()
	r, err := runQueryTraces(cqCtx(), q.backends(), cqRaw(t, args))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestQTNormHTTPStatus(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"500", "500", true}, {" 404 ", "404", true}, {"5xx", "5xx", true}, {"4XX", "4xx", true}, {"2**", "2xx", true},
		{"600", "", false}, {"099", "", false}, {"50", "", false}, {"5x", "", false}, {"error", "", false}, {"5a0", "", false}, {"", "", false},
	} {
		got, ok := qtNormHTTPStatus(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("qtNormHTTPStatus(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestQTHTTPStatusFilters(t *testing.T) {
	if got := qtHTTPStatusFilters(""); got != nil {
		t.Errorf("empty = %v", got)
	}
	exact := qtHTTPStatusFilters("503")
	if !reflect.DeepEqual(exact, []chstore.FilterExpr{{Key: "http.status_code", Op: "=", Values: []string{"503"}}}) {
		t.Errorf("exact = %+v", exact)
	}
	class := qtHTTPStatusFilters("4xx")
	want := []chstore.FilterExpr{{Key: "http.status_code", Op: ">=", Values: []string{"400"}}, {Key: "http.status_code", Op: "<", Values: []string{"500"}}}
	if !reflect.DeepEqual(class, want) {
		t.Errorf("class = %+v", class)
	}
	// Tipli http_status kolonuna düşer (indeksli; ham dizi araması değil).
	for _, f := range append(exact, class...) {
		sql, _, err := f.SQL()
		if err != nil || !strings.Contains(sql, "http_status") || strings.Contains(sql, "attr_values") {
			t.Errorf("%+v → %q (%v)", f, sql, err)
		}
	}
}

func TestQTParseStructFilters(t *testing.T) {
	for _, c := range []struct {
		name     string
		args     map[string]any
		want     []chstore.FilterExpr
		warnings int
	}{
		{"none", map[string]any{}, nil, 0},
		{"pod", map[string]any{"pod": "svc-a-7d9f-x2"}, []chstore.FilterExpr{{Key: "k8s.pod.name", Op: "=", Values: []string{"svc-a-7d9f-x2"}}}, 0},
		{"attr", map[string]any{"attr_key": "app.tier", "attrValue": "gold"}, []chstore.FilterExpr{{Key: "app.tier", Op: "=", Values: []string{"gold"}}}, 0},
		{"half attr", map[string]any{"attr_key": "app.tier"}, nil, 1},
		{"only value", map[string]any{"attr_value": "gold"}, nil, 1},
		{"http number", map[string]any{"http_status": 500}, []chstore.FilterExpr{{Key: "http.status_code", Op: "=", Values: []string{"500"}}}, 0},
		{"bad http", map[string]any{"http_status": "boom"}, nil, 1},
		{"order pod→attr→http", map[string]any{"http_status": "5xx", "attr_key": "k", "attr_value": "v", "pod": "p"}, []chstore.FilterExpr{
			{Key: "k8s.pod.name", Op: "=", Values: []string{"p"}},
			{Key: "k", Op: "=", Values: []string{"v"}},
			{Key: "http.status_code", Op: ">=", Values: []string{"500"}},
			{Key: "http.status_code", Op: "<", Values: []string{"600"}},
		}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, _ := json.Marshal(c.args)
			a, _ := parseCosreArgs(b)
			s, w := qtParseStructFilters(a)
			if got := s.filters(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("filters = %+v; want %+v", got, c.want)
			}
			if len(w) != c.warnings {
				t.Errorf("warnings = %v", w)
			}
			// İstek yankısından aynı süzgeçler (kanıt linki bunu okur).
			req := map[string]any{}
			s.echo(req)
			if got := qtReqStructFilters(req); !reflect.DeepEqual(got, c.want) {
				t.Errorf("req round-trip = %+v; want %+v", got, c.want)
			}
		})
	}
}

// Geriye uyumluluk: yeni parametre yokken süzgeç listesi, istek anahtarları,
// pencere ve dolu sonuç eskisiyle aynı; aday okuyucuları çağrılmaz.
func TestQueryTracesNoNewParamsUnchanged(t *testing.T) {
	row := chstore.TraceRow{TraceID: strings.Repeat("a", 32), ServiceName: "checkout", DurationMs: 12, StartTime: 1e15}
	q := &qtFake{rows: []chstore.TraceRow{row}, spans: 10}
	r := q.run(t, map[string]any{"service": "checkout", "window": "6h"})
	f := q.got[0]
	if f.Filters != nil || f.To.Sub(f.From) != 6*time.Hour {
		t.Errorf("filter = %+v", f)
	}
	wantKeys := []string{"from_ms", "limit", "service", "sort_by", "status", "to_ms", "window"}
	if got := sortedKeys(r.Request); !reflect.DeepEqual(got, wantKeys) {
		t.Errorf("request keys = %v", got)
	}
	if r.Empty || r.Message != "" || len(r.Warnings) != 0 || q.svcCalls+q.opCalls != 0 {
		t.Errorf("result = %+v calls=%d/%d", r, q.svcCalls, q.opCalls)
	}
	data := r.Data.(map[string]any)
	if _, ok := data["candidates"]; ok || len(data) != 3 {
		t.Errorf("data keys = %v", sortedKeys(data))
	}
	// Operasyon süzgeci eskisi gibi tek "name" süzgeci.
	q2 := &qtFake{rows: []chstore.TraceRow{row}}
	q2.run(t, map[string]any{"service": "checkout", "operation": "GET /pay"})
	if !reflect.DeepEqual(q2.got[0].Filters, []chstore.FilterExpr{{Key: "name", Op: "=", Values: []string{"GET /pay"}}}) {
		t.Errorf("operation filters = %+v", q2.got[0].Filters)
	}
}

func TestQueryTracesStructFilters(t *testing.T) {
	row := chstore.TraceRow{TraceID: strings.Repeat("b", 32), ServiceName: "checkout", StartTime: 1e15}
	for _, c := range []struct {
		name       string
		args       map[string]any
		wantKeys   []string
		maxWindow  time.Duration
		wantReq    map[string]any
		wantWarnIn string
	}{
		{"pod narrows to 6h (indexed column)", map[string]any{"service": "checkout", "pod": "checkout-5f6d-abcde", "window": "24h"},
			[]string{"k8s.pod.name"}, 6 * time.Hour, map[string]any{"pod": "checkout-5f6d-abcde"}, "pencere daraltıldı"},
		{"http class", map[string]any{"service": "checkout", "http_status": "5XX"},
			[]string{"http.status_code", "http.status_code"}, time.Hour, map[string]any{"http_status": "5xx"}, ""},
		{"unindexed attribute ≤1h", map[string]any{"service": "checkout", "attr_key": "app.tier", "attr_value": "gold", "window": "6h"},
			[]string{"app.tier"}, time.Hour, map[string]any{"attr_key": "app.tier", "attr_value": "gold"}, "indekssiz"},
		{"operation + pod keep order", map[string]any{"service": "checkout", "operation": "GET /pay", "pod": "p-1"},
			[]string{"name", "k8s.pod.name"}, time.Hour, map[string]any{"operation": "GET /pay", "pod": "p-1"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "unindexed attribute ≤1h" && chstore.AttrIndexAvailable() {
				t.Skip("kvh indeksi açık: anahtar indeksli sayılır")
			}
			q := &qtFake{rows: []chstore.TraceRow{row}, spans: 5}
			r := q.run(t, c.args)
			f := q.got[0]
			var keys []string
			for _, fe := range f.Filters {
				keys = append(keys, fe.Key)
			}
			if !reflect.DeepEqual(keys, c.wantKeys) {
				t.Errorf("filter keys = %v; want %v", keys, c.wantKeys)
			}
			if f.To.Sub(f.From) > c.maxWindow {
				t.Errorf("window = %v > %v", f.To.Sub(f.From), c.maxWindow)
			}
			for k, v := range c.wantReq {
				if r.Request[k] != v {
					t.Errorf("request[%s] = %v; want %v", k, r.Request[k], v)
				}
			}
			if c.wantWarnIn != "" && !strings.Contains(strings.Join(r.Warnings, "|"), c.wantWarnIn) {
				t.Errorf("warnings = %v", r.Warnings)
			}
			// Kanıt metni ve linki aynı süzgeçleri taşır.
			for _, k := range c.wantKeys {
				if !strings.Contains(r.Evidence.Query, k) {
					t.Errorf("evidence query lacks %s: %s", k, r.Evidence.Query)
				}
			}
			href := EvidenceHref(queryTracesName, *r.Evidence, r.Request)
			u, err := url.Parse(href)
			if err != nil {
				t.Fatal(err)
			}
			var fs []chstore.FilterExpr
			if err := json.Unmarshal([]byte(u.Query().Get("filters")), &fs); err != nil || !reflect.DeepEqual(fs, f.Filters) {
				t.Errorf("href filters = %+v (%v); want %+v", fs, err, f.Filters)
			}
		})
	}
}

func TestQueryTracesEmptyExplain(t *testing.T) {
	for _, c := range []struct {
		name      string
		args      map[string]any
		q         qtFake
		wantIn    []string
		wantNot   []string
		wantCands []string
		candFor   string
		opCalls   int
	}{
		{"service has spans, filter matched none", map[string]any{"service": "checkout", "pod": "p-1"},
			qtFake{spans: 1200, services: []string{"checkout"}},
			[]string{"veri yok: servis=checkout, pod=p-1", "1200 span var ama süzgece uyan trace yok"}, []string{"hiç trace"}, nil, "", 0},
		{"known service, zero spans", map[string]any{"service": "checkout"},
			qtFake{spans: 0, services: []string{"billing", "checkout"}},
			[]string{"serviste bu pencerede hiç trace yok"}, []string{"katalogda yok"}, nil, "", 0},
		{"unknown service → candidates", map[string]any{"service": "chekout"},
			qtFake{services: []string{"billing", "checkout", "checkout-worker"}},
			[]string{"servis adı katalogda yok — şunu mu demek istedin: checkout", "yeniden sorgulanmadı"}, []string{"hiç trace"}, []string{"checkout"}, "service", 0},
		{"unknown service, nothing close", map[string]any{"service": "zzzzzz"},
			qtFake{services: []string{"billing", "checkout"}},
			[]string{"list_services ile tam adı bul"}, nil, nil, "", 0},
		{"full catalogue page → no unknown claim", map[string]any{"service": "chekout"},
			qtFake{services: make([]string, serviceCatalogueMax)},
			[]string{"hiç trace yok"}, []string{"katalogda yok"}, nil, "", 0},
		{"operation not in catalogue → candidates", map[string]any{"service": "checkout", "operation": "GET /orders"},
			qtFake{services: []string{"checkout"}, ops: []string{"GET /orders/{id}", "POST /orders", "GET /health", "SELECT orders"}},
			[]string{"operasyon adı bu serviste yok — şunu mu demek istedin: GET /orders/{id}"}, nil, []string{"GET /orders/{id}"}, "operation", 1},
		{"operation exists → no candidates", map[string]any{"service": "checkout", "operation": "POST /orders"},
			qtFake{services: []string{"checkout"}, ops: []string{"GET /orders/{id}", "POST /orders"}},
			nil, []string{"şunu mu"}, nil, "", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := c.q
			r := q.run(t, c.args)
			if !r.Empty || !strings.HasPrefix(r.Message, "veri yok: ") {
				t.Fatalf("result = %+v", r)
			}
			for _, s := range c.wantIn {
				if !strings.Contains(r.Message, s) {
					t.Errorf("message lacks %q: %s", s, r.Message)
				}
			}
			for _, s := range c.wantNot {
				if strings.Contains(r.Message, s) {
					t.Errorf("message has %q: %s", s, r.Message)
				}
			}
			data := r.Data.(map[string]any)
			got, _ := data["candidates"].([]string)
			if !reflect.DeepEqual(got, c.wantCands) || (c.candFor != "" && data["candidatesFor"] != c.candFor) {
				t.Errorf("candidates = %v (%v)", data["candidates"], data["candidatesFor"])
			}
			if len(got) > qtMaxCandidates {
				t.Errorf("candidates > %d", qtMaxCandidates)
			}
			// Aday varken otomatik yeniden sorgu yok: tek trace okuması.
			if len(q.got) != 1 || q.opCalls != c.opCalls {
				t.Errorf("trace reads = %d, op catalogue reads = %d", len(q.got), q.opCalls)
			}
			if strings.Contains(r.Evidence.Query, "?") {
				t.Errorf("evidence has binds: %s", r.Evidence.Query)
			}
		})
	}
}

// Katalog okuması hata verirse boş sonuç yine düz döner (aday yok, hata yok).
func TestQueryTracesEmptyCatalogueError(t *testing.T) {
	q := &qtFake{}
	b := q.backends()
	b.services = func(context.Context) ([]string, error) { return nil, errors.New("boom") }
	r, err := runQueryTraces(cqCtx(), b, cqRaw(t, map[string]any{"service": "checkout"}))
	if err != nil || !r.OK || !r.Empty {
		t.Fatalf("r=%+v err=%v", r, err)
	}
	if _, ok := r.Data.(map[string]any)["candidates"]; ok || !strings.Contains(r.Message, "hiç trace yok") {
		t.Errorf("message = %s", r.Message)
	}
}
