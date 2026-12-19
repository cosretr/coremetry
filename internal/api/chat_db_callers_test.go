package api

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcptools"
)

func TestDBCallersAsk(t *testing.T) {
	cases := []struct {
		q    string
		want bool
	}{
		{"Which services call the Oracle database and which one is the slowest?", true},
		{"Oracle'ı hangi servisler çağırıyor?", true},
		{"ORDERSDB'yi kim kullanıyor?", true},
		{"ORDERSDB'nin çağıranları", true},
		{"who uses ORDERSDB", true},
		{"redis'e hangi uygulamalar bağlanıyor?", true},
		{"hangi veritabanı yavaş?", false},
		{"orders-api hangi veritabanlarını çağırıyor?", false},
		{"son 1 saatte kaç çağrı yapıldı", false},
		{"orders-api neden yavaş?", false},
		{"hangi servislerde oracle bağlantı hatası var?", false},
		{"hangi servisler postgres çağrı sayısı en yüksek?", false},
		{"Oracle kullanıcıları kimler?", false},
	}
	for _, c := range cases {
		if got := dbCallersAsk(c.q); got != c.want {
			t.Errorf("dbCallersAsk(%q) = %v, want %v", c.q, got, c.want)
		}
	}
}

// TestDBCallersRouter — çağıran sorusu db_health'e; komşu sorular eski rotada.
func TestDBCallersRouter(t *testing.T) {
	svcs := []string{"orders-api", "content-api", "account-service", "ledger-service"}
	cases := []struct {
		q    string
		want guidedIntent
	}{
		{"Which services call the Oracle database and which one is the slowest?", guidedDBHealth},
		{"Oracle'ı hangi servisler çağırıyor?", guidedDBHealth},
		{"postgres'i kim kullanıyor?", guidedDBHealth},
		// eski rotasını koruyanlar
		{"hangi veritabanı yavaş?", guidedDBHealth},
		{"postgres veritabanında en yavaş sorgular", guidedDBHealth},
		{"orders-api'yi kim çağırıyor?", guidedServiceTopology},
		{"orders-api hangi veritabanlarını çağırıyor?", guidedServiceTopology},
		{"account-service ile ledger-service'ten hangisi daha yavaş?", guidedFamilyHealth},
	}
	for _, c := range cases {
		r := routeGuidedIntentExt(c.q, svcs, nil, nil, "", false, nil)
		if r.Intent != c.want {
			t.Errorf("%q → %s, want %s", c.q, r.Intent, c.want)
		}
		if c.want == guidedDBHealth && dbCallersAsk(c.q) && r.Service != "" {
			t.Errorf("%q: çağıran rotası servis taşımamalı, %q", c.q, r.Service)
		}
	}
	// kuyruk çağıranı DB yoluna girmez
	if r, ok := dbCallersRoute("kafka topic'ini hangi servisler kullanıyor", guidedTokens(normalizeGuidedMsg("kafka topic'ini hangi servisler kullanıyor")), "", ""); ok {
		t.Errorf("messaging sorusu DB çağıran rotası aldı: %+v", r)
	}
	// genel "veritabanı" sözcüğü hedef anmaz → router dalı yok (katalog dalı adı arar)
	q := "hangi servisler veritabanını çağırıyor?"
	if _, ok := dbCallersRoute(q, guidedTokens(normalizeGuidedMsg(q)), "", ""); ok {
		t.Error("hedefsiz genel veritabanı sorusu router dalını almamalı")
	}
}

func TestDBCallersCatalogRoute(t *testing.T) {
	reads := 0
	names := func() []string { reads++; return []string{"ORDERSDB", "CONTENTDB", "oracle"} }
	q := "ORDERSDB'yi kim kullanıyor?"
	r, ok := dbCallersCatalogRoute(guidedRoute{}, q, false, names)
	if !ok || r.Intent != guidedDBHealth || r.DepTarget != "ORDERSDB" {
		t.Fatalf("katalog dalı: %+v ok=%v", r, ok)
	}
	if reads != 1 {
		t.Fatalf("katalog bir kez okunmalı, %d", reads)
	}
	reads = 0
	for _, c := range []struct {
		route guidedRoute
		q     string
		svc   bool
	}{
		{guidedRoute{}, q, true},                                        // servis anılan soru
		{guidedRoute{Intent: guidedProblems}, q, false},                 // özel rota ezilmez
		{guidedRoute{}, "ORDERSDB yavaş mı?", false},                    // çağıran şekli yok
		{guidedRoute{}, "bu dashboard'u kim kullanıyor?", false},        // DB ipucu yok
		{guidedRoute{}, "who uses this runbook?", false},                // DB ipucu yok
		{guidedRoute{Intent: guidedDBHealth, DepTarget: "X"}, q, false}, // hedef zaten var
	} {
		if _, ok := dbCallersCatalogRoute(c.route, c.q, c.svc, names); ok {
			t.Errorf("%q (%+v) katalog dalına girmemeli", c.q, c.route)
		}
	}
	if reads != 0 {
		t.Errorf("ucuz kapılar geçmeden katalog okundu: %d", reads)
	}
	if _, ok := dbCallersCatalogRoute(guidedRoute{}, "BILLINGDB'yi kim kullanıyor?", false, names); ok {
		t.Error("katalogda olmayan ad hedef olmamalı")
	}
}

func TestDBCallersCandidate(t *testing.T) {
	for q, want := range map[string]bool{
		"ORDERSDB'yi kim kullanıyor?":         true,
		"ordersdb'yi kim kullanıyor?":         true,
		"Oracle'ı hangi servisler çağırıyor?": true,
		"bu dashboard'u kim kullanıyor?":      false,
		"who uses this runbook?":              false,
		"ORDERSDB yavaş mı?":                  false,
	} {
		if got := dbCallersCandidate(q); got != want {
			t.Errorf("dbCallersCandidate(%q)=%v want %v", q, got, want)
		}
	}
}

func TestDBCallersUnresolvedNote(t *testing.T) {
	if dbCallersUnresolvedNoteTR(false, 5000) != "" {
		t.Error("tavan yokken not olmamalı")
	}
	if n := dbCallersUnresolvedNoteTR(true, 5000); !strings.Contains(n, "tavana (5000 satır)") {
		t.Errorf("not: %s", n)
	}
}

func dbCallersRows() []mcptools.DBHealthRow {
	return []mcptools.DBHealthRow{
		{System: "oracle", Instance: "db-host-1", DBName: "ORDERSDB"},
		{System: "oracle", Instance: "db-host-1", DBName: "CONTENTDB"},
		{System: "postgresql", Instance: "pg-main", DBName: "catalog"},
		{System: "redis", Instance: "cache-1", DBName: "default"},
	}
}

func TestResolveDBCallersTarget(t *testing.T) {
	rows := dbCallersRows()
	cases := []struct {
		q, routeTarget string
		field          chstore.DBTargetField
		value          string
		systems        string
		ok             bool
	}{
		{"ordersdb'yi kim kullanıyor?", "", chstore.DBTargetName, "ORDERSDB", "oracle", true},
		{"kim kullanıyor?", "CONTENTDB", chstore.DBTargetName, "CONTENTDB", "oracle", true},
		{"db-host-1'i hangi servisler çağırıyor?", "", chstore.DBTargetInstance, "db-host-1", "oracle", true},
		{"Which services call the Oracle database?", "", chstore.DBTargetSystem, "oracle", "oracle", true},
		{"postgres'i kim kullanıyor?", "", chstore.DBTargetSystem, "postgresql", "postgresql", true},
		{"oracle ve redis'i kim kullanıyor?", "", "", "", "", false},
		{"veritabanını kim kullanıyor?", "", "", "", "", false},
	}
	for _, c := range cases {
		got, ok := resolveDBCallersTarget(c.q, c.routeTarget, rows)
		if ok != c.ok {
			t.Errorf("%q ok=%v want %v (%+v)", c.q, ok, c.ok, got)
			continue
		}
		if ok && (got.Field != c.field || got.Value != c.value || strings.Join(got.Systems, ",") != c.systems) {
			t.Errorf("%q → %+v", c.q, got)
		}
	}
}

func TestRenderDBCallersEvidenceTR(t *testing.T) {
	tgt := dbCallersTarget{Field: chstore.DBTargetName, Value: "ORDERSDB", Systems: []string{"oracle"}}
	rows := []chstore.DBTargetCaller{
		{Service: "orders-api", Calls: 4000, Errors: 40, AvgMs: 50, P50Ms: 20, P95Ms: 200, P99Ms: 400},
		{Service: "content-api", Calls: 300, AvgMs: 900, P50Ms: 300, P95Ms: 3000, P99Ms: 7000},
		{Service: "billing-api", Calls: 500, AvgMs: 1200, P50Ms: 10, P95Ms: 900, P99Ms: 1000},
		{Service: "batch-job", Calls: 1, AvgMs: 9000, P50Ms: 9000, P95Ms: 9000, P99Ms: 9000}, // aykırı tek çağrı
	}
	ev := renderDBCallersEvidenceTR(tgt, rows, false, nil, 3600)
	for _, want := range []string{
		"4 çağıran servis; kenar p95'ine göre azalan (hacim tabanı 48 çağrı",
		"- orders-api · 4000 çağrı · 40 hata (%1.00) · avg 50.0ms · p50 20.0ms · p95 200.0ms · p99 400.0ms\n",
		"- batch-job · 1 çağrı · 0 hata (%0.00) · avg 9000.0ms · p50 9000.0ms · p95 9000.0ms · p99 9000.0ms · düşük hacim",
		"EN YAVAŞ ÇAĞIRAN (kenar p95, hacim tabanını geçenler arasında): content-api — p95 3000.0ms",
		"Ortalamaya göre en yavaş ise billing-api",
		"\"düşük hacim\" işaretli çağıranları en yavaş diye ANMA",
	} {
		if !strings.Contains(ev, want) {
			t.Errorf("kanıtta yok: %q\n%s", want, ev)
		}
	}
	iC, iB, iO, iX := strings.Index(ev, "- content-api"), strings.Index(ev, "- billing-api"), strings.Index(ev, "- orders-api"), strings.Index(ev, "- batch-job")
	if !(iC < iB && iB < iO && iO < iX) {
		t.Errorf("sıra: tabanı geçenler p95 azalan, düşük hacim sonda:\n%s", ev)
	}
	// hiçbiri tabanı geçmiyor → ad yok
	few := []chstore.DBTargetCaller{{Service: "orders-api", Calls: 3, P95Ms: 10}, {Service: "content-api", Calls: 2, P95Ms: 90}}
	if ev := renderDBCallersEvidenceTR(tgt, few, false, nil, 3600); strings.Contains(ev, "EN YAVAŞ ÇAĞIRAN") || !strings.Contains(ev, "ADLANDIRMA") {
		t.Errorf("tabansız dal:\n%s", ev)
	}
	if ev := renderDBCallersEvidenceTR(tgt, nil, false, errors.New("x"), 3600); !strings.Contains(ev, "okunamadı") {
		t.Errorf("hata dalı: %s", ev)
	}
	if ev := renderDBCallersEvidenceTR(tgt, nil, false, nil, 3600); !strings.Contains(ev, "görülmedi") {
		t.Errorf("boş dal: %s", ev)
	}
	if ev := renderDBCallersEvidenceTR(tgt, rows[:1], true, nil, 3600); !strings.Contains(ev, "tavana dayandı") || strings.Contains(ev, "Ortalamaya göre") {
		t.Errorf("tavan / tek çağıran dalı: %s", ev)
	}
}

func TestDBCallersCacheKeyHashesAllInputs(t *testing.T) {
	from, to := time.Unix(1_700_000_000, 0), time.Unix(1_700_003_600, 0)
	base := dbCallersTarget{Field: chstore.DBTargetName, Value: "ORDERSDB", Systems: []string{"oracle"}}
	k := dbCallersCacheKey(base, from, to)
	for name, other := range map[string]string{
		"field":   dbCallersCacheKey(dbCallersTarget{Field: chstore.DBTargetInstance, Value: "ORDERSDB", Systems: []string{"oracle"}}, from, to),
		"value":   dbCallersCacheKey(dbCallersTarget{Field: chstore.DBTargetName, Value: "CONTENTDB", Systems: []string{"oracle"}}, from, to),
		"systems": dbCallersCacheKey(dbCallersTarget{Field: chstore.DBTargetName, Value: "ORDERSDB", Systems: []string{"oracle", "postgresql"}}, from, to),
		"from":    dbCallersCacheKey(base, from.Add(-time.Hour), to),
		"to":      dbCallersCacheKey(base, from, to.Add(time.Hour)),
	} {
		if other == k {
			t.Errorf("%s anahtarda değil", name)
		}
	}
}
