package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cilcenk/coremetry/internal/entity"
)

// Kapsama dilim 1 — önbellek anahtarı her girdiyle değişir (v0.5.187 sınıfı).
func TestCoverageKeysDistinct(t *testing.T) {
	base := entity.CoverageFilter{ClusterID: "c-1", Namespace: "shop", Team: "payments", Status: entity.CoverageNone, Q: "web"}
	k0 := coverageWorkloadsKey("d", base, "status", 0, 50)
	variants := map[string]string{
		"base":    coverageWorkloadsKey("e", base, "status", 0, 50),
		"sort":    coverageWorkloadsKey("d", base, "name", 0, 50),
		"offset":  coverageWorkloadsKey("d", base, "status", 50, 50),
		"limit":   coverageWorkloadsKey("d", base, "status", 0, 100),
		"cluster": coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.ClusterID = "c-2" }), "status", 0, 50),
		"ns":      coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.Namespace = "ops" }), "status", 0, 50),
		"team":    coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.Team = entity.TeamlessKey }), "status", 0, 50),
		"status":  coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.Status = entity.CoverageFull }), "status", 0, 50),
		"q":       coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.Q = "api" }), "status", 0, 50),
		"system":  coverageWorkloadsKey("d", withF(base, func(f *entity.CoverageFilter) { f.IncludeSystem = true }), "status", 0, 50),
	}
	seen := map[string]string{k0: "orijinal"}
	for name, k := range variants {
		if prev, dup := seen[k]; dup {
			t.Errorf("%s anahtarı %s ile aynı: %s", name, prev, k)
		}
		seen[k] = name
	}
	if coverageWorkloadsKey("d", base, "status", 0, 50) != k0 {
		t.Error("anahtar kararlı olmalı")
	}

	s0 := coverageSummaryKey("d", "c-1", "shop", "cluster", false)
	for name, k := range map[string]string{
		"base":   coverageSummaryKey("e", "c-1", "shop", "cluster", false),
		"cid":    coverageSummaryKey("d", "c-2", "shop", "cluster", false),
		"ns":     coverageSummaryKey("d", "c-1", "ops", "cluster", false),
		"by":     coverageSummaryKey("d", "c-1", "shop", "team", false),
		"system": coverageSummaryKey("d", "c-1", "shop", "cluster", true),
	} {
		if k == s0 {
			t.Errorf("özet anahtarı %s ile değişmedi", name)
		}
	}
	if coverageBaseDigest([]entity.CoverageCluster{{ID: "c-1", Name: "a"}}) == coverageBaseDigest([]entity.CoverageCluster{{ID: "c-1", Name: "b"}}) {
		t.Error("taban özeti cluster adını taşımalı")
	}
	if coverageBaseDigest([]entity.CoverageCluster{{ID: "c-1", Name: "a", SpanCluster: "x"}}) == coverageBaseDigest([]entity.CoverageCluster{{ID: "c-1", Name: "a", SpanCluster: "y"}}) {
		t.Error("taban özeti span cluster değerini taşımalı")
	}
}

func withF(f entity.CoverageFilter, mut func(*entity.CoverageFilter)) entity.CoverageFilter {
	mut(&f)
	return f
}

// Sayfa sınırı 200 (üstü varsayılana düşer); rol kapısı yok → viewer 200;
// boş liste null değil [].
func TestCoverageWorkloadsPageCap(t *testing.T) {
	s := &Server{cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
	for _, tc := range []struct {
		q    string
		want int
	}{{"limit=200", 200}, {"limit=500", coveragePageDef}, {"limit=-1", coveragePageDef}, {"", coveragePageDef}} {
		rec := httptest.NewRecorder()
		s.getCoverageWorkloads(rec, httptest.NewRequest(http.MethodGet, "/api/coverage/workloads?"+tc.q, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: kod %d", tc.q, rec.Code)
		}
		var body struct {
			Items []json.RawMessage `json:"items"`
			Limit int               `json:"limit"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Limit != tc.want || body.Items == nil {
			t.Errorf("%s: limit %d (want %d), items nil=%v", tc.q, body.Limit, tc.want, body.Items == nil)
		}
	}
	rec := httptest.NewRecorder()
	s.getCoverageSummary(rec, httptest.NewRequest(http.MethodGet, "/api/coverage/summary?groupBy=bogus", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("özet kodu %d", rec.Code)
	}
}

// ?refresh=1 ortak tabanı da yeniden hesaplar; yalnız liste anahtarını
// atlamak eski tabandan dilimlerdi ("Yeniden denetle" hiçbir şey değiştirmezdi).
func TestCoverageRefreshRecomputesBase(t *testing.T) {
	s := &Server{cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
	old, err := json.Marshal(entity.CoverageResult{
		Workloads: []entity.WorkloadCoverage{{ID: "wl:c-1/shop/Deployment/web", ClusterID: "c-1", Namespace: "shop", Kind: "Deployment", Name: "web"}},
		Sources:   []entity.CoverageSource{{ClusterID: "c-1", Cluster: "edge"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	baseKey := "coverage:base:" + coverageBaseDigest(nil)
	total := func(q string) int {
		t.Helper()
		rec := httptest.NewRecorder()
		s.getCoverageWorkloads(rec, httptest.NewRequest(http.MethodGet, "/api/coverage/workloads"+q, nil))
		var body struct {
			Total int `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Total
	}
	s.l1.set(baseKey, old, coverageTTL)
	if n := total(""); n != 1 {
		t.Fatalf("önbellekli taban: total %d, want 1", n)
	}
	if n := total("?refresh=1"); n != 0 {
		t.Errorf("refresh=1 eski tabandan okudu: total %d, want 0", n)
	}
	s.l1.set(baseKey, old, coverageTTL)
	rec := httptest.NewRecorder()
	s.getCoverageSummary(rec, httptest.NewRequest(http.MethodGet, "/api/coverage/summary?refresh=1", nil))
	var sum struct {
		Sources []json.RawMessage `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil {
		t.Fatal(err)
	}
	if len(sum.Sources) != 0 {
		t.Errorf("özet refresh=1 eski tabandan okudu: %d kaynak", len(sum.Sources))
	}
}
