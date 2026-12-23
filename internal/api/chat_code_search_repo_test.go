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
