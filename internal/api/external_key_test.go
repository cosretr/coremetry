package api

// external_key_test.go — v0.10.2669 (External audit Dilim 3). /api/external
// üç ucunun önbellek anahtarı TÜM girdileri taşır (CLAUDE.md cache key
// kuralı, v0.5.187 çapraz zehirlenme): host, path (+ verilip verilmediği),
// env, scope, q, method (v0.10.2671), sort, order, limit, offset, okuma planı (tablo +
// MV/geri dönüş) ve pencere kovası. Biri unutulursa iki farklı isteğin
// yükü aynı slottan servis edilir — ör. "Tümü" kapsamının listesi "Dış"
// isteğine, ya da topology geri dönüşünün yükü MV dolduktan sonra.

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestExternalKeyHashesEveryInput(t *testing.T) {
	base := externalKeyInput{Kind: "paths", Host: "api.vendor.test", Path: "/v1/x", HasPath: true,
		Env: "prod", Scope: chstore.OutboundScopeExternal, Q: "v1", Method: "GET", Sort: "calls", Order: "desc",
		Limit: 50, Offset: 0, Table: "outbound_summary_1m", MV: true, Bucket: "live:1h0m0s"}
	k0 := externalKey(base)
	if k0 != externalKey(base) {
		t.Fatal("anahtar kararlı değil")
	}
	if !strings.HasPrefix(k0, "external:") {
		t.Errorf("aile öneki: %s", k0)
	}
	mut := map[string]func(*externalKeyInput){
		"Kind":    func(i *externalKeyInput) { i.Kind = "host" },
		"Host":    func(i *externalKeyInput) { i.Host = "api.vendor.test2" },
		"Path":    func(i *externalKeyInput) { i.Path = "/v1/y" },
		"HasPath": func(i *externalKeyInput) { i.HasPath = false },
		"Env":     func(i *externalKeyInput) { i.Env = "uat" },
		"Scope":   func(i *externalKeyInput) { i.Scope = chstore.OutboundScopeAll },
		"Q":       func(i *externalKeyInput) { i.Q = "v2" },
		"Method":  func(i *externalKeyInput) { i.Method = "POST" },
		"Group":   func(i *externalKeyInput) { i.Group = "caller:svc-a" },
		"Sort":    func(i *externalKeyInput) { i.Sort = "p99Ms" },
		"Order":   func(i *externalKeyInput) { i.Order = "asc" },
		"Limit":   func(i *externalKeyInput) { i.Limit = 51 },
		"Offset":  func(i *externalKeyInput) { i.Offset = 50 },
		"Table":   func(i *externalKeyInput) { i.Table = "outbound_summary_5m" },
		"MV":      func(i *externalKeyInput) { i.MV = false },
		// v0.10.2673 — host trendinin kovası (10s / 1m / 5m).
		"TrendBucketSec": func(i *externalKeyInput) { i.TrendBucketSec = 10 },
		"Bucket":         func(i *externalKeyInput) { i.Bucket = "live:6h0m0s" },
	}
	// Her alan için bir mutasyon olmalı — yeni alan eklenip teste
	// eklenmezse bu test düşer.
	if n := reflect.TypeOf(externalKeyInput{}).NumField(); n != len(mut) {
		t.Fatalf("externalKeyInput %d alan, test %d mutasyon — yeni alan anahtarda mı?", n, len(mut))
	}
	seen := map[string]string{k0: "base"}
	for name, f := range mut {
		in := base
		f(&in)
		k := externalKey(in)
		if prev, dup := seen[k]; dup {
			t.Errorf("%s değişimi anahtarı değiştirmedi (= %s)", name, prev)
		}
		seen[k] = name
	}
	// Alan sınırı: NUL ayırıcı birleştirme kaymasını önler.
	a := base
	a.Host, a.Path = "ab", "c"
	b := base
	b.Host, b.Path = "a", "bc"
	if externalKey(a) == externalKey(b) {
		t.Error("alan sınırları karışıyor (host+path kayması)")
	}
}

// Kayıt satırı unutulursa SPA catch-all 200 + index.html döner (api-route
// S1): üç uç da registerExternalRoutes'tan çözülmeli.
func TestExternalRoutesRegistered(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).registerExternalRoutes(mux)
	for _, p := range []string{"/api/external", "/api/external/group", "/api/external/group/paths", "/api/external/host", "/api/external/host/paths"} {
		req := httptest.NewRequest(http.MethodGet, p+"?host=x", nil)
		if _, pat := mux.Handler(req); pat != "GET "+p {
			t.Errorf("%s → %q", p, pat)
		}
	}
}

// v0.10.2687 — biçimi bozuk grup anahtarı okuma yapmadan 400.
func TestExternalGroupRejectsBadKey(t *testing.T) {
	for _, g := range []string{"", "caller:", "svc", "caller:" + strings.Repeat("x", externalGroupMax)} {
		for name, h := range map[string]http.HandlerFunc{"group": (&Server{}).getExternalGroup, "group/paths": (&Server{}).getExternalGroupPaths} {
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest(http.MethodGet, "/api/external/"+name+"?group="+g, nil))
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s group=%.20q → %d", name, g, w.Code)
			}
		}
	}
}
