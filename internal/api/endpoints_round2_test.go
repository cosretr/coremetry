package api

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// endpoints_round2_test.go — 2026-12-18 (Endpoints tur 2).

// EP-4: prior okuma kendi top-N'i değil, mevcut satırların anahtarları.
func TestEndpointsPriorQueryRestrictsToRowKeys(t *testing.T) {
	to := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	eq := chstore.EndpointsQuery{From: to.Add(-time.Hour), To: to, Limit: 100, Sort: "p99Ms", Dir: "desc", Env: "prod-like"}
	rows := []chstore.EndpointRow{
		{Service: "orders-api", Path: "/orders"},
		{Service: "orders-api", Path: "/health"},
		{Service: "content-api", Path: "/health"},
	}
	p := endpointsPriorQuery(eq, rows)
	if !reflect.DeepEqual(p.OnlyServices, []string{"orders-api", "content-api"}) {
		t.Errorf("servisler: %v", p.OnlyServices)
	}
	if !reflect.DeepEqual(p.OnlyPaths, []string{"/orders", "/health"}) {
		t.Errorf("yollar: %v", p.OnlyPaths)
	}
	if p.Limit != 3*len(rows)+100 || p.Sort != "calls" || !p.SkipStatus || p.Env != "prod-like" {
		t.Errorf("limit/sort/skip/süzgeç: %+v", p)
	}
	if !p.To.Equal(eq.From) && !p.To.Before(eq.From.Add(time.Minute)) {
		t.Errorf("prior pencere öncesi olmalı: %v → %v", p.From, p.To)
	}
	big := make([]chstore.EndpointRow, 5000)
	if endpointsPriorQuery(eq, big).Limit != 10000 {
		t.Error("prior LIMIT 10000 tavanı")
	}
}

// EP-3: method her detay ailesi anahtarına girer; method yokken anahtar aynı.
func TestEndpointMethodKey(t *testing.T) {
	if endpointMethodKey("k", "") != "k" {
		t.Error("method yokken anahtar değişmemeli")
	}
	if endpointMethodKey("k", "GET") == endpointMethodKey("k", "POST") {
		t.Error("method anahtarı ayırmalı")
	}
	to := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	q := map[string][]string{"service": {"orders-api"}, "path": {"/orders"}, "method": {"get"}}
	p, bad := parseOperationCardParams(q, to.Add(-time.Hour), to)
	if bad != "" || p.Method != "GET" {
		t.Fatalf("opcard method: %q %q", p.Method, bad)
	}
	k1 := operationCardKey(p)
	p.Method = ""
	if k1 == operationCardKey(p) {
		t.Error("opcard anahtarı method'u taşımalı")
	}
	q["entry"] = []string{"rpc"}
	if p, _ := parseOperationCardParams(q, to.Add(-time.Hour), to); p.Method != "" {
		t.Error("RPC girişinde method düşmeli")
	}
	// Detay ailesinin dört işleyicisi de method'u okur ve anahtara katar.
	src, err := os.ReadFile("endpoints_detail.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), `method := endpointsMethodFilter(q.Get("method"))`); n != 4 {
		t.Errorf("detail/split/downstream/callers method okuması: %d (4 beklendi)", n)
	}
	if n := strings.Count(string(src), "key := endpointMethodKey("); n != 4 {
		t.Errorf("method'lu anahtar: %d (4 beklendi)", n)
	}
}

// EP-11: servis düzeyi işaret, Services listesiyle aynı ton kuralı.
func TestServiceProblemsFor(t *testing.T) {
	counts := map[string]chstore.OpenProblemCounts{
		"orders-api":  {Critical: 1, Warning: 2, WorstPriority: "P1"},
		"content-api": {},
		"orders-db":   {Info: 1, WorstPriority: "P3"},
	}
	got := serviceProblemsFor([]string{"orders-api", "content-api", "orders-db", "unknown"}, counts)
	if len(got) != 2 {
		t.Fatalf("yalnız açık Problem'i olanlar: %+v", got)
	}
	if g := got["orders-api"]; g.OpenProblems != 3 || g.WorstPriority != "P1" || g.Health != "red" {
		t.Errorf("orders-api: %+v", g)
	}
	if g := got["orders-db"]; g.Health != "yellow" {
		t.Errorf("orders-db ton: %+v", g)
	}
}

// EP-12: ?path= tam yol yalnız servisle; anahtarda özetle.
func TestEndpointsListExactPathWiring(t *testing.T) {
	src, err := os.ReadFile("endpoints_list.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for _, want := range []string{
		`exactPath := q.Get("path")`,
		`key += ":p=" + endpointKeyDigest(service, exactPath)`,
		`eq.OnlyServices, eq.OnlyPaths = []string{service}, []string{exactPath}`,
		`s.store.GetEndpoints(ctx, endpointsPriorQuery(eq, rows))`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("endpoints_list.go %q içermeli", want)
		}
	}
}
