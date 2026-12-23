package devops

// repo_deploy_suffix_test.go — v0.10.2682 (operatör: "servis adlarında dev prod
// gibi ekler var" / "servisin reposunu bazen bulamıyor").

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/stackparse"
)

func TestStripDeploySuffix(t *testing.T) {
	for in, want := range map[string]string{
		"orders-api-dev": "orders-api", "orders-api-test": "orders-api", "orders-api-preprod": "orders-api",
		"Orders-API-PROD": "Orders-API", "orders-api": "orders-api", "-dev": "-dev", "device": "device",
		"orders-dev-test": "orders-dev", // tek ek
	} {
		if got := stripDeploySuffix(in); got != want {
			t.Errorf("stripDeploySuffix(%q)=%q, istenen %q", in, got, want)
		}
	}
}

func TestSameService(t *testing.T) {
	cfg := ResolveConfig{RepoPrefixes: []string{"acme-"}}
	for _, tt := range []struct {
		a, b string
		want bool
	}{
		{"acme-orders-api-prod", "acme-orders-api", true},
		{"acme-orders-api-dev", "orders-api", true},
		{"orders-api", "orders-worker", false},
		{"orders-api", "orders_api", false},
		{"", "", false},
	} {
		if got := SameService(tt.a, tt.b, cfg); got != tt.want {
			t.Errorf("SameService(%q,%q)=%v", tt.a, tt.b, got)
		}
	}
}

func TestIsNotFoundErr(t *testing.T) {
	for msg, want := range map[string]bool{
		"http 404: TF401019": true, "http 500: upstream http 404": false, "http 401 — check the PAT": false,
	} {
		if isNotFoundErr(errors.New(msg)) != want {
			t.Errorf("isNotFoundErr(%q) != %v", msg, want)
		}
	}
	if isNotFoundErr(nil) {
		t.Error("nil hata 404 sayıldı")
	}
}

func TestFetchCodeDeploySuffix(t *testing.T) {
	const path = "/src/main/java/com/example/card/CardDetailBusiness.java"
	frames := stackparse.ParseJava("\tat com.example.card.CardDetailBusiness.handle(CardDetailBusiness.java:246)\n")
	for _, tt := range []struct {
		name, repo string
		repos      []string
		wantRepo   string
		want       CodeOutcome
	}{
		{"ekli ad yok, eksizi var", "orders-api-dev", []string{"orders-api", "billing"}, "orders-api", CodeOK},
		{"adı ekle biten depo gerçekten var", "orders-api-dev", []string{"orders-api", "orders-api-dev"}, "orders-api-dev", CodeOK},
		{"hiçbiri yok → repo-not-found", "orders-api-dev", []string{"billing"}, "orders-api-dev", CodeRepoNotFound},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeTFS(t)
			f.repos, f.tree = tt.repos, []string{path}
			f.files[path] = javaFile("com.example.card", "CardDetailBusiness", 400, 246)
			svc := New()
			svc.Configure(f.settings())
			cc := svc.FetchCode(context.Background(), tt.repo, ProjectHint{}, frames, nil, nil)
			if cc.Repo != tt.wantRepo || cc.Outcome != tt.want {
				t.Fatalf("depo=%q sınıf=%q, istenen %q / %q (%s)", cc.Repo, cc.Outcome, tt.wantRepo, tt.want, cc.Reason)
			}
			if tt.wantRepo != tt.repo && !strings.Contains(cc.Reason, tt.repo+" → "+tt.wantRepo) {
				t.Fatalf("düzeltme izi yok: %q", cc.Reason)
			}
		})
	}
}

// Proje de aynı kuralla bulunur: koleksiyon listesinde ekli ad yok, eksizi tek projede.
func TestResolveProjectDeploySuffix(t *testing.T) {
	f := newFakeTFS(t)
	f.collectionRepos = []collectionRepo{{Name: "orders-api", Project: "SHOP"}, {Name: "billing", Project: "PAY"}}
	cfg := f.settings()
	cfg.Project = ""
	svc := New()
	svc.Configure(cfg)
	p, src, dead := svc.resolveProject(context.Background(), svc.clientFor(false), cfg, ProjectHint{}, "orders-api-dev")
	if p != "SHOP" || src != ProjectSourceCollection || dead != "" {
		t.Fatalf("proje=%q kaynak=%q çıkmaz=%q", p, src, dead)
	}
}
