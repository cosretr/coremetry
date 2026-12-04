package devops

import (
	"context"
	"testing"
	"time"
)

func TestFoldRepoCandidates(t *testing.T) {
	now := time.Now()
	hits := []CodeSearchHit{
		{Project: "Team A", Repository: "cart-svc", Path: "/a.java", LastCommit: now.Add(-time.Hour)},
		{Project: "Team B", Repository: "cart-bff", Path: "/b.java", LastCommit: now},
		{Project: "team a", Repository: "Cart-Svc", Path: "/c.java"},
		{Project: "", Repository: "orphan", Path: "/d.java"},
		{Project: "Team C", Repository: "legacy", Path: "$/legacy/x.cs"},
	}
	got := FoldRepoCandidates(hits)
	if len(got) != 2 || got[0].Repo != "cart-svc" || got[0].Hits != 2 || got[1].Repo != "cart-bff" {
		t.Fatalf("%+v", got)
	}
}

func TestProjectChoices(t *testing.T) {
	f := newFakeTFS(t)
	f.collectionRepos = []collectionRepo{{Name: "orders-api", Project: "Team A"}, {Name: "orders-api", Project: "Team B"}, {Name: "solo", Project: "Team A"}}
	cfg := f.settings()
	cfg.Project = ""
	cfg.RepoPrefixes = nil
	svc := New()
	svc.Configure(cfg)
	if got := svc.ProjectChoices(context.Background(), "orders-api", ProjectHint{}); len(got) != 2 || got[0] != "Team A" || got[1] != "Team B" {
		t.Fatalf("%v", got)
	}
	if got := svc.ProjectChoices(context.Background(), "solo", ProjectHint{}); got != nil {
		t.Fatalf("tek proje sorulmamalı: %v", got)
	}
	if got := svc.ProjectChoices(context.Background(), "orders-api", ProjectHint{Value: "Team A"}); got != nil {
		t.Fatalf("öneri varken sorulmamalı: %v", got)
	}
}
