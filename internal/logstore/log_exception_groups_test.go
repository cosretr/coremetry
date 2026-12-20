package logstore

// v0.10.2666 — log kaynaklı exception grupları. Servis / takım adları ve
// gövdeler SENTETİK (orders-api, team-alpha, example.test).

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var updateLogExcGolden = flag.Bool("update", false, "golden dosyalarını yeniden yaz")

func TestEsqlCapsFor(t *testing.T) {
	for _, c := range []struct {
		v    string
		ok   bool
		want esqlCaps
	}{
		{"", false, esqlCaps{}},
		{"7.17.9", false, esqlCaps{}},
		{"2.11.0", false, esqlCaps{}}, // OpenSearch
		{"8.10.4", false, esqlCaps{}},
		{"8.11.0", true, esqlCaps{}},
		{"8.12.2", true, esqlCaps{Mask: true}},
		{"8.14.0", true, esqlCaps{Mask: true, Values: true}},
		{"8.16.1", true, esqlCaps{Mask: true, Values: true, Sample: true}},
		{"8.17.0-SNAPSHOT", true, esqlCaps{Mask: true, Values: true, Sample: true}},
		{"9.0.0", true, esqlCaps{Mask: true, Values: true, Sample: true}},
		{"x.y", false, esqlCaps{}},
	} {
		got, ok := esqlCapsFor(c.v)
		if ok != c.ok || got != c.want {
			t.Errorf("%q: got %+v/%v want %+v/%v", c.v, got, ok, c.want, c.ok)
		}
	}
}

func TestNormalizeLogExcQueryScopeRequired(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if _, err := normalizeLogExcQuery(LogExceptionQuery{}, now); !errors.Is(err, ErrLogExceptionsScope) {
		t.Fatalf("kapsamsız: %v", err)
	}
	if _, err := normalizeLogExcQuery(LogExceptionQuery{Team: "team-alpha", Env: "prod"}, now); !errors.Is(err, ErrLogExceptionsScope) {
		t.Fatalf("değersiz takım kapsam sayılmaz: %v", err)
	}
	q, err := normalizeLogExcQuery(LogExceptionQuery{Service: " orders-api ", From: now.Add(-3 * time.Hour), To: now}, now)
	if err != nil || q.Service != "orders-api" || q.To.Sub(q.From) != time.Hour {
		t.Fatalf("servis + 1 sa tavan: %+v %v", q, err)
	}
	q, err = normalizeLogExcQuery(LogExceptionQuery{TeamValues: []string{"team-alpha", " team-alpha "}}, now)
	if err != nil || len(q.TeamValues) != 1 || q.To != now || q.To.Sub(q.From) != 15*time.Minute {
		t.Fatalf("takım + varsayılan 15 dk: %+v %v", q, err)
	}
}

func TestLogExceptionKind(t *testing.T) {
	for _, c := range []struct {
		n, coded int64
		want     string
	}{
		{100, 0, LogExceptionKindTechnical},
		{100, 19, LogExceptionKindTechnical},
		{100, 20, LogExceptionKindCoded},
		{100, 100, LogExceptionKindCoded},
		{0, 0, LogExceptionKindTechnical},
	} {
		if got := LogExceptionKind(c.n, c.coded); got != c.want {
			t.Errorf("%d/%d: %s want %s", c.coded, c.n, got, c.want)
		}
	}
}

func TestSplitAndMaskLogException(t *testing.T) {
	for _, c := range []struct{ in, cls, msg string }{
		{"java.lang.NullPointerException\n\tat com.example.Foo.bar(Foo.java:12)", "java.lang.NullPointerException", ""},
		{"feign.FeignException$NotFound: [404] during [GET] to [http://svc.example.test/v1/items/12345]",
			"feign.FeignException$NotFound", "[<n>] during [GET] to [http://svc.example.test/v<n>/items/<n>]"},
		{"java.sql.SQLException: Error : 12899, id=3f2b1c9e-0000-4a1b-9c2d-1234567890ab ptr 0x7ffe12",
			"java.sql.SQLException", "Error : <n>, id=<uuid> ptr <hex>"},
		{"  com.example.OrderException: KART BULUNMAMAKTADIR", "com.example.OrderException", "KART BULUNMAMAKTADIR"},
		{"", "", ""},
	} {
		cls, msg := SplitLogException(c.in)
		if cls != c.cls || msg != c.msg {
			t.Errorf("%q: got (%q, %q) want (%q, %q)", c.in, cls, msg, c.cls, c.msg)
		}
		if again := MaskLogExceptionMessage(msg); again != msg {
			t.Errorf("maske idempotent değil: %q → %q", msg, again)
		}
	}
}

func TestMergeLogExcRows(t *testing.T) {
	rows := []logExcRow{
		{Class: "java.net.SocketTimeoutException", Message: "Read timed out", Count: 10, SvcN: 1, Services: []string{"orders-api"}, First: 5, Last: 9, Sample: "java.net.SocketTimeoutException: Read timed out"},
		// eski sürüm yolu: ham başlık, Go'da ayrışır ve maskelenir
		{Head: "com.example.LimitException: limit 500 exceeded", Count: 30, Coded: 30, SvcN: 2, First: 3, Last: 7},
		{Head: "com.example.LimitException: limit 900 exceeded", Count: 5, Coded: 5, SvcN: 1, Services: []string{"billing-api"}, First: 1, Last: 11},
		{Class: "java.net.SocketTimeoutException", Message: "Read timed out", Count: 4, Coded: 1, SvcN: 2, Services: []string{"billing-api", "orders-api"}, First: 2, Last: 4},
	}
	gs, total := mergeLogExcRows(rows, 50)
	if total != 49 || len(gs) != 2 {
		t.Fatalf("total=%d groups=%+v", total, gs)
	}
	g0, g1 := gs[0], gs[1]
	if g0.Class != "com.example.LimitException" || g0.Message != "limit <n> exceeded" || g0.Count != 35 || g0.Kind != LogExceptionKindCoded ||
		g0.FirstSeenNs != 1 || g0.LastSeenNs != 11 || g0.ServiceCount != 2 {
		t.Errorf("kodlu grup: %+v", g0)
	}
	if g1.Count != 14 || g1.Coded != 1 || g1.Kind != LogExceptionKindTechnical || strings.Join(g1.Services, ",") != "billing-api,orders-api" || g1.FirstSeenNs != 2 {
		t.Errorf("teknik grup: %+v", g1)
	}
	if gs, _ := mergeLogExcRows(rows, 1); len(gs) != 1 {
		t.Errorf("tavan: %d", len(gs))
	}
}

// Golden: takım kapsamı (team-alpha), 15 dk, 8.16 — istek gövdesinin TAMAMI
// (ES|QL metni + kapsam DSL'i).
func TestLogExcESQLRequestGolden(t *testing.T) {
	s := newTestESStore(ESFieldMap{Team: "kubernetes.labels.team-x"})
	to := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	from := to.Add(-15 * time.Minute)
	f := Filter{TeamValues: []string{"team-alpha"}, From: from, To: to}
	markers := resolveErrorMarkers(s.fields.ErrorMarkerFields)
	caps, _ := esqlCapsFor("8.16.0")
	plan := esqlPlan{From: "app-*", TimeField: s.fields.Timestamp, Markers: markers, ServiceField: s.fields.Service,
		CodeField: logExcErrorCodeField, Start: from, End: to, Caps: caps}
	body := buildLogExcESQLBody(plan, logExcScopeDSL(s.buildQuery(f), markers))
	got, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "log_exception_groups_esql.golden.json")
	if *updateLogExcGolden {
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(golden, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("golden yok (-update ile üret): %v", err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(got)) {
		t.Errorf("istek golden'dan ayrıştı:\n%s", got)
	}
	q := body["query"].(string)
	for _, must := range []string{"FROM app-*", "`throwable`", `"kubernetes.labels.team-x.keyword"`, "LIMIT 50", "BY cls, msg", "sample = MAX(line)", "svcs = VALUES(`service.name`)"} {
		if !strings.Contains(q+string(got), must) {
			t.Errorf("%q yok", must)
		}
	}
}

// 8.11: REPLACE yok → ham başlık gruplaması; error_code / servis sütunu
// düşünce sabit / yok.
func TestBuildLogExcESQLOldAndDropped(t *testing.T) {
	p := esqlPlan{From: "app-*", TimeField: "@timestamp", Markers: []string{"throwable", "exc.stack"}, ServiceField: "service.name",
		CodeField: "error_code", Start: time.Unix(0, 0), End: time.Unix(900, 0)}
	q := buildLogExcESQL(p)
	if !strings.Contains(q, "SUBSTRING(exc, 1, 80)") || !strings.Contains(q, "BY head") || strings.Contains(q, "REPLACE") ||
		!strings.Contains(q, "COALESCE(`throwable`, `exc.stack`)") || strings.Contains(q, "VALUES(") {
		t.Errorf("8.11 sorgusu:\n%s", q)
	}
	changed, dropped := dropUnknownColumns(&p, esqlUnknownColumns("Found 2 problems\nline 1:1: Unknown column [error_code]\nline 2:3: Unknown column [exc.stack], did you mean [x]?"))
	if !changed || strings.Join(dropped, ",") != "error_code,exc.stack" {
		t.Fatalf("düşürme: %v %v", changed, dropped)
	}
	q = buildLogExcESQL(p)
	if !strings.Contains(q, "EVAL is_coded = 0") || strings.Contains(q, "COALESCE") {
		t.Errorf("düşmüş plan:\n%s", q)
	}
	// son işaret düşürülemez
	if changed, _ := dropUnknownColumns(&p, []string{"throwable"}); changed {
		t.Error("son işaret düşmemeli")
	}
}

func TestEsqlFromClause(t *testing.T) {
	if got := esqlFromClause([]string{"app-2026.12.20", "app-2026.12.19"}, "app-*"); got != "app-2026.12.20,app-2026.12.19" {
		t.Errorf("güvenli adlar: %q", got)
	}
	if got := esqlFromClause([]string{"bad name"}, "app-*,logs-*"); got != "app-*,logs-*" {
		t.Errorf("geri düşüş: %q", got)
	}
	if got := esqlFromClause(nil, "app-{service}"); got != "" {
		t.Errorf("güvensiz desen: %q", got)
	}
}

func TestCHLogExcSQL(t *testing.T) {
	from, to := time.Unix(0, 0), time.Unix(900, 0)
	sql, args := chLogExcSQL(LogExceptionQuery{Services: []string{"a-api", "b-api"}, Env: "prod", From: from, To: to})
	for _, must := range []string{"time >= ? AND time <= ?", "service_name IN (?,?)", "LIMIT 50", "max_execution_time = 10",
		"has(attr_keys, 'throwable')", "GROUP BY cls, msg", `'<uuid>'`, `'[0-9]+'`, "error_code"} {
		if !strings.Contains(sql, must) {
			t.Errorf("%q yok:\n%s", must, sql)
		}
	}
	if strings.Contains(sql, "IN (SELECT") {
		t.Error("CHECK 5")
	}
	if len(args) != 5 {
		t.Errorf("args=%v", args)
	}
}

func TestCHLogExceptionGroupsTeamUnsupported(t *testing.T) {
	s := &CHStore{}
	if _, err := s.LogExceptionGroups(context.Background(), LogExceptionQuery{TeamValues: []string{"team-alpha"}}); !errors.Is(err, ErrLogExceptionsUnsupported) {
		t.Fatalf("takım CH: %v", err)
	}
	if _, err := s.LogExceptionGroups(context.Background(), LogExceptionQuery{}); !errors.Is(err, ErrLogExceptionsScope) {
		t.Fatalf("kapsamsız CH: %v", err)
	}
}

// logExcESServer — sahte ES: info (sürüm) + _query sayacı; ilk cevaplar sırayla.
func logExcESServer(t *testing.T, version string, replies ...func(w http.ResponseWriter)) (*httptest.Server, *int, *[]string) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/":
			_, _ = w.Write([]byte(`{"name":"n1","cluster_name":"c","version":{"number":"` + version + `"},"tagline":"You Know, for Search"}`))
		case r.URL.Path == "/_query":
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			i := n
			n++
			bodies = append(bodies, string(b))
			mu.Unlock()
			if i < len(replies) {
				replies[i](w)
				return
			}
			_, _ = w.Write([]byte(`{"columns":[],"values":[]}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"type":"not_found","reason":"stub"},"status":404}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &n, &bodies
}

func TestESLogExceptionGroupsVersionGateZeroCalls(t *testing.T) {
	srv, n, _ := logExcESServer(t, "7.17.0")
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := es.LogExceptionGroups(context.Background(), LogExceptionQuery{Service: "orders-api"}); !errors.Is(err, ErrLogExceptionsUnsupported) {
		t.Fatalf("7.x: %v", err)
	}
	if *n != 0 {
		t.Fatalf("desteklenmeyen sürümde istek gitmemeli: %d", *n)
	}
}

func TestESLogExceptionGroupsScopeAndTeamGuard(t *testing.T) {
	srv, n, _ := logExcESServer(t, "8.13.0")
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := es.LogExceptionGroups(context.Background(), LogExceptionQuery{}); !errors.Is(err, ErrLogExceptionsScope) {
		t.Fatalf("kapsamsız: %v", err)
	}
	// takım alanı yok → yan tümcesiz (filo) sorgu GİTMEZ
	if _, err := es.LogExceptionGroups(context.Background(), LogExceptionQuery{TeamValues: []string{"team-alpha"}}); !errors.Is(err, ErrLogExceptionsTeamDisabled) {
		t.Fatalf("takım alanı yok: %v", err)
	}
	if *n != 0 {
		t.Fatalf("istek gitmemeli: %d", *n)
	}
}

func TestESLogExceptionGroupsUnknownColumnRetry(t *testing.T) {
	unknown := func(w http.ResponseWriter) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"type":"verification_exception","reason":"Found 1 problem\nline 4:40: Unknown column [error_code]"},"status":400}`))
	}
	ok := func(w http.ResponseWriter) {
		_, _ = w.Write([]byte(`{"columns":[{"name":"n","type":"long"},{"name":"coded","type":"long"},{"name":"svc_n","type":"long"},
			{"name":"first_seen","type":"date"},{"name":"last_seen","type":"date"},{"name":"cls","type":"keyword"},{"name":"msg","type":"keyword"}],
			"values":[[25,0,1,"2026-12-20T11:46:00.000Z","2026-12-20T11:59:00.000Z","java.lang.NullPointerException",""],
			          [3,0,1,"2026-12-20T11:50:00.000Z","2026-12-20T11:51:00.000Z","java.net.SocketTimeoutException","Read timed out"]]}`))
	}
	srv, n, bodies := logExcESServer(t, "8.13.0", unknown, ok)
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := es.LogExceptionGroups(context.Background(), LogExceptionQuery{Service: "orders-api"})
	if err != nil {
		t.Fatal(err)
	}
	if *n != 2 || strings.Contains((*bodies)[1], "error_code") || !strings.Contains((*bodies)[0], "error_code") {
		t.Fatalf("yeniden deneme: n=%d", *n)
	}
	if res.Total != 28 || len(res.Groups) != 2 || res.Groups[0].Class != "java.lang.NullPointerException" || res.Groups[0].Kind != LogExceptionKindTechnical ||
		res.Groups[0].FirstSeenNs != time.Date(2026, 12, 20, 11, 46, 0, 0, time.UTC).UnixNano() || strings.Join(res.Dropped, ",") != "error_code" || !res.Masked {
		t.Fatalf("sonuç: %+v", res)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte((*bodies)[1]), &sent); err != nil || sent["filter"] == nil {
		t.Fatalf("kapsam DSL'i filter'da olmalı: %v", (*bodies)[1])
	}
	if !strings.Contains((*bodies)[1], `"orders-api"`) {
		t.Errorf("servis kapsamı yok: %s", (*bodies)[1])
	}
}

func TestESLogExceptionGroupsTimeout(t *testing.T) {
	block := func(w http.ResponseWriter) { time.Sleep(300 * time.Millisecond) }
	srv, _, _ := logExcESServer(t, "8.13.0", block)
	es, err := NewES(ESConfig{Addresses: []string{srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = es.LogExceptionGroups(ctx, LogExceptionQuery{Service: "orders-api"})
	if !IsLogExceptionsTimeout(err) {
		t.Fatalf("zaman aşımı: %v", err)
	}
}
