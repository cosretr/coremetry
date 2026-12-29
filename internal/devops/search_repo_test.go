package devops

import (
	"context"
	"reflect"
	"testing"
)

// TestSearchRepo — v0.10.2684: sohbet aramasının depo adı düzeltmesi.
func TestSearchRepo(t *testing.T) {
	const path = "/src/A.java"
	for _, tt := range []struct {
		name, repo         string
		repos              []string
		collection         []collectionRepo // doluysa Ayarlar'da Project boş
		hitRepo            string
		wantRepo, wantNote string
		wantHits           int
		wantNear           []string
		searches, lists    int
		wantUnresolved     bool
	}{
		{name: "mutlu yol: liste okunmaz", repo: "orders-api", repos: []string{"orders-api"}, hitRepo: "orders-api",
			wantRepo: "orders-api", wantHits: 1, searches: 1},
		{name: "ortam eki", repo: "orders-api-dev", repos: []string{"orders-api"}, hitRepo: "orders-api",
			wantRepo: "orders-api", wantNote: "depo adı sunucudan düzeltildi: orders-api-dev → orders-api", wantHits: 1, searches: 2, lists: 1},
		{name: "ayraç farkı", repo: "orders-api", repos: []string{"Orders.Api"}, hitRepo: "Orders.Api",
			wantRepo: "Orders.Api", wantNote: "depo adı sunucudan düzeltildi: orders-api → Orders.Api", wantHits: 1, searches: 2, lists: 1},
		{name: "depo doğru, metin yok", repo: "orders-api", repos: []string{"orders-api"}, hitRepo: "billing",
			wantRepo: "orders-api", searches: 1, lists: 1},
		{name: "depo yok: yakın adlar", repo: "orders-svc", repos: []string{"orders-api"}, hitRepo: "orders-api",
			wantRepo: "orders-svc", wantNear: []string{"orders-api"}, searches: 1, lists: 1},
		{name: "proje koleksiyondan, ek soyulur", repo: "orders-api-dev", repos: []string{"orders-api"},
			collection: []collectionRepo{{Name: "orders-api", Project: "SHOP"}}, hitRepo: "orders-api",
			wantRepo: "orders-api", wantNote: "depo adı sunucudan düzeltildi: orders-api-dev → orders-api", wantHits: 1, searches: 2, lists: 2},
		{name: "servis adı proje adıyla başlıyor", repo: "shop-orders-api", repos: []string{"orders-api"},
			collection: []collectionRepo{{Name: "orders-api", Project: "SHOP"}, {Name: "orders-api", Project: "OTHER"}}, hitRepo: "orders-api",
			wantRepo: "orders-api", wantNote: "depo adı sunucudan düzeltildi: shop-orders-api → orders-api", wantHits: 1, searches: 2, lists: 2},
		{name: "depo koleksiyonda yok: kodda yok denmez", repo: "shop-orders-api", repos: []string{"billing"},
			collection: []collectionRepo{{Name: "billing", Project: "SHOP"}}, hitRepo: "billing",
			wantRepo: "shop-orders-api", searches: 1, lists: 1, wantUnresolved: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeTFS(t)
			f.repos, f.collectionRepos = tt.repos, tt.collection
			f.searchHits = []CodeSearchHit{{Path: path, Repository: tt.hitRepo}}
			cfg := f.settings()
			cfg.CodeSearch = true
			if tt.collection != nil {
				cfg.Project = ""
			}
			svc := New()
			svc.Configure(cfg)
			got, err := svc.SearchRepo(context.Background(), ProjectHint{}, tt.repo, "Foo", 5)
			if err != nil {
				t.Fatal(err)
			}
			if got.Repo != tt.wantRepo || got.Note != tt.wantNote || len(got.Hits) != tt.wantHits || !reflect.DeepEqual(got.Near, tt.wantNear) || (got.Unresolved != "") != tt.wantUnresolved {
				t.Fatalf("%+v", got)
			}
			if f.hits["search"] != tt.searches || f.hits["list"] != tt.lists {
				t.Fatalf("arama=%d liste=%d, istenen %d / %d", f.hits["search"], f.hits["list"], tt.searches, tt.lists)
			}
		})
	}
}

// PAT reddedildi: hata aynen döner, ad düzeltmesi denenmez.
func TestSearchRepoAuthError(t *testing.T) {
	f := newFakeTFS(t)
	f.repos = []string{"orders-api"}
	cfg := f.settings()
	cfg.CodeSearch, cfg.PAT = true, ""
	svc := New()
	svc.Configure(cfg)
	got, err := svc.SearchRepo(context.Background(), ProjectHint{}, "orders-api-dev", "Foo", 5)
	if err == nil || got.Note != "" || f.hits["list"] != 0 {
		t.Fatalf("err=%v %+v liste=%d", err, got, f.hits["list"])
	}
}
