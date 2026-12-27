package api

// Operatör 2026-12-27: 2000'den fazla host'ta /hosts yavaş açılıyor.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/cache/cachetest"
)

// Isıtılan anahtar sayfanın okuduğu anahtardır; aile uzun bayat ufkuna girmez
// (10 dakikalık liste yaşı yazılmadan güncel görünürdü).
func TestHostsWarmKeysMatchPage(t *testing.T) {
	resetHostSysPlans()
	t.Cleanup(resetHostSysPlans)
	s := pageWarmTestServer(t)
	now := time.Now()
	browser := now.Add(-3 * time.Second)
	page := fmt.Sprintf("from=%d&to=%d", browser.Add(-15*time.Minute).UnixNano(), browser.UnixNano())
	var routes []string
	for _, req := range hostsWarmReqs(now.Add(-pageWarmWindow), now, "") {
		routes = append(routes, strings.TrimPrefix(req.Route, "GET "))
		want := pageWarmProbeKey(t, s, req.Route, req.Handle, page)
		got := pageWarmProbeKey(t, s, req.Route, req.Handle, req.Query.Encode())
		if got != want {
			t.Errorf("%s anahtar ayrıştı:\n page=%s\n warm=%s", req.Route, want, got)
		}
		if h := staleHorizon(got, time.Minute); h != staleFactor*time.Minute {
			t.Errorf("%s: bayat ufku %v", req.Route, h)
		}
	}
	// Liste problem ve dikkat yuvasını, tür okuması listeyi okur.
	if want := []string{"/api/hosts/problems", "/api/hosts/attention", "/api/hosts", "/api/hosts/kinds"}; !slices.Equal(routes, want) {
		t.Errorf("sıra: %v", routes)
	}
	b, err := os.ReadFile("../../frontend/src/pages/Hosts.tsx")
	if err != nil || !strings.Contains(string(b), "useUrlRange('15m')") {
		t.Errorf("Hosts.tsx varsayılan aralığı değişti (%v): hostsWarmWindow'u güncelle", err)
	}
}

// Yalnız açılmış sayfa ısıtılır; ısıtıcının kendi isteği iz bırakmaz.
func TestHostsWarmOnlyAfterVisit(t *testing.T) {
	i := slices.IndexFunc(pageWarmRegistry, func(p pageWarmPage) bool { return p.Name == "hosts" })
	if i < 0 || !pageWarmRegistry[i].OnVisit {
		t.Fatal("hosts kayıtta ve koşullu olmalı")
	}
	pageWarmVisitSeen.Clear()
	t.Cleanup(pageWarmVisitSeen.Clear)
	mem := cachetest.NewMem()
	s := &Server{cache: mem}
	ctx := context.Background()
	r := httptest.NewRequest(http.MethodGet, "/api/hosts", nil)
	s.notePageVisit(r.WithContext(withPageWarm(ctx, &pageWarmOpts{})), "hosts")
	time.Sleep(20 * time.Millisecond)
	if s.pageVisited(ctx, "hosts") {
		t.Fatal("ısıtıcının isteği iz bırakmamalı")
	}
	s.notePageVisit(r, "hosts")
	for end := time.Now().Add(2 * time.Second); !s.pageVisited(ctx, "hosts"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("kullanıcı isteği iz bırakmalı")
		}
	}
	mem.Advance(pageWarmVisitTTL + time.Second)
	if s.pageVisited(ctx, "hosts") {
		t.Fatal("iz 24 saatte düşmeli")
	}
	mem.Down.Store(true)
	if s.pageVisited(ctx, "hosts") {
		t.Fatal("Redis yokken ısıtılmaz")
	}
}

// Isıtılmış liste kullanıcıya metrik deposuna sormadan gelir, başka replikada da.
func TestWarmedHostsListIsServedFromSharedCache(t *testing.T) {
	patientHostReads(t)
	f := newFleetVM(t, 2_500, 50)
	s, _ := f.mux()
	now := time.Now()
	for _, req := range hostsWarmReqs(now, now, "") {
		if req.Route != "GET /api/hosts" && req.Route != "GET /api/hosts/attention" {
			continue // problem ve ajan okuması ClickHouse ister
		}
		tiers := map[string]int{}
		s.pageWarmDo(req, tiers)
		if tiers["WARM"] != 1 {
			t.Fatalf("%s: %v", req.Route, tiers)
		}
	}
	s.l1 = newL1Cache(8) // öbür replika: yalnız Redis ortak
	before := len(f.requests())
	mux := http.NewServeMux()
	s.registerHostRoutes(mux)
	code, out := getFleet(t, mux, 15*time.Minute, "")
	if code != 200 || out.Total != 2_550 || len(out.Hosts) != hostsMetricRowCap || out.Stale != nil {
		t.Fatalf("%d total %d shown %d stale %v", code, out.Total, len(out.Hosts), out.Stale)
	}
	if n := len(f.requests()) - before; n != 0 {
		t.Fatalf("ısıtılmış listede %d metrik sorgusu", n)
	}
}
