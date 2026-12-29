package api

import (
	"context"
	"strings"
	"testing"
)

// TestSearchServiceCodeFixesRepoName — v0.10.2684: sohbet araması ortam ekli
// servisin deposunu bulur; olmayan depoda "eşleşme yok" yerine gerçeği söyler.
func TestSearchServiceCodeFixesRepoName(t *testing.T) {
	llm := newLoopLLM(t, func(int, map[string]any) map[string]any { return answerMsg("tamam") })
	s, _ := newLoopTestServer(t, llm, "u-a")
	g, dv := newSCGit(t)
	g.search, g.repos = []string{"/src/OrderClient.java"}, []string{"orders-api"}
	cfg := dv.CurrentSettings()
	cfg.CodeSearch = true
	dv.Configure(cfg)
	s.devops = dv

	got, err := s.searchServiceCode(context.Background(), "orders-api-dev", "OrderClient", 5)
	if err != nil || got.Outcome != "ok" || got.Repo != "orders-api" || len(got.Hits) != 1 || !strings.Contains(got.Hint, "orders-api-dev → orders-api") {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = s.searchServiceCode(context.Background(), "orders-worker", "OrderClient", 5)
	if err != nil || got.Outcome != "no_repo" || len(got.Hits) != 0 || got.Hits == nil || !strings.Contains(got.Hint, "en yakın adlar: orders-api") {
		t.Fatalf("%+v %v", got, err)
	}
}

// 2026-12-29 (operatör: "gerekirse tfs global arasın sorulan metni"): depo
// bulunamayınca isabetler elsewhere'de, kendi depo adıyla; hits boş kalır.
func TestSearchServiceCodeFallsBackToCollection(t *testing.T) {
	llm := newLoopLLM(t, func(int, map[string]any) map[string]any { return answerMsg("tamam") })
	s, _ := newLoopTestServer(t, llm, "u-a")
	g, dv := newSCGit(t)
	g.search, g.repos = []string{"/src/OrderClient.java"}, []string{"orders-api"}
	cfg := dv.CurrentSettings()
	cfg.CodeSearch = true
	dv.Configure(cfg)
	s.devops = dv
	got, err := s.searchServiceCode(context.Background(), "orders-worker", "OrderClient", 5)
	if err != nil || got.Outcome != "no_repo" || len(got.Hits) != 0 || len(got.Elsewhere) != 1 || got.Elsewhere[0].Repo == "" || !strings.Contains(got.Hint, "BAŞKA depolardan") {
		t.Fatalf("%+v %v", got, err)
	}
	got, err = s.searchServiceCode(context.Background(), "orders-api", "OrderClient", 5)
	if err != nil || got.Outcome != "ok" || got.Elsewhere != nil {
		t.Fatalf("depoda isabet varken genel arama koşmamalı: %+v %v", got, err)
	}
}
