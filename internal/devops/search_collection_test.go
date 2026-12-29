package devops

import (
	"context"
	"testing"
)

// Operatör 2026-12-29: depoda yoksa bütün TFS'te aransın; süzgeç gitmez, isabet
// kendi depo adını taşır, aynı dosyanın dal kopyaları tek satırdır.
func TestSearchCollection(t *testing.T) {
	f := newFakeTFS(t)
	f.searchHits = []CodeSearchHit{
		{Project: "SHOP", Repository: "orders-api", Path: "/src/A.java", Branch: "main"},
		{Project: "SHOP", Repository: "orders-api", Path: "/src/A.java", Branch: "dev"},
		{Project: "PAY", Repository: "billing", Path: "/src/B.java"},
		{Project: "PAY", Repository: "ledger", Path: "/src/C.java"},
	}
	cfg := f.settings()
	cfg.CodeSearch = true
	svc := New()
	svc.Configure(cfg)
	got, err := svc.SearchCollection(context.Background(), "hasOffer", 2)
	if err != nil || len(got) != 2 || got[0].Repo != "orders-api" || got[0].Path != "src/A.java" || got[1].Project != "PAY" || got[1].Repo != "billing" {
		t.Fatalf("%+v %v", got, err)
	}
	if n := len(f.searchFilters); n != 1 || len(f.searchFilters[0]) != 0 {
		t.Fatalf("süzgeçsiz tek istek beklenir: %v", f.searchFilters)
	}
}
