package devops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMatchOriginPath(t *testing.T) {
	java := []string{
		"/src/main/java/com/example/card/CardService.java",
		"/src/main/java/com/example/other/CardService.java",
		"/src/main/java/com/example/card/MyCardService.java",
		"/README.md",
	}
	net := []string{"/src/Example.Orders/Services/OrderService.cs", "/src/Example.Orders/Program.cs", "/test/Services/OrderService.cs"}
	cases := []struct {
		name  string
		paths []string
		loc   CodeLocation
		want  string
		amb   bool
	}{
		{"yalnız sınıf, paket seçer", java, CodeLocation{Class: "com.example.card.CardService"}, java[0], false},
		{"iç sınıf / vekil", java, CodeLocation{Class: "com.example.other.CardService$Inner$1"}, java[1], false},
		{"dosya adı + sınıf", java, CodeLocation{Class: "com.example.card.CardService", File: "CardService.java"}, java[0], false},
		{"tam derleme yolu", java, CodeLocation{File: "/build/src/main/java/com/example/other/CardService.java"}, java[1], false},
		{"paket tutmuyor: tahmin yok", java, CodeLocation{Class: "org.vendor.lib.CardService"}, "", false},
		{"paketsiz sınıf iki dosyada", java, CodeLocation{Class: "CardService"}, "", true},
		{"dosya adı iki dosyada", java, CodeLocation{File: "CardService.java"}, "", true},
		{"kaynak olmayan uzantı", java, CodeLocation{Class: "README"}, "", false},
		{"dosya yok", java, CodeLocation{Class: "com.example.card.Missing"}, "", false},
		{".NET Windows yolu", net, CodeLocation{File: `C:\agent\src\Example.Orders\Services\OrderService.cs`}, net[0], false},
		{".NET ad alanı noktalı dizinde", net, CodeLocation{Class: "Example.Orders.Program"}, net[1], false},
		{".NET iç sınıf", net, CodeLocation{Class: "Example.Orders.Services.OrderService+State"}, net[0], false},
		{"boş", java, CodeLocation{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, amb := MatchOriginPath(tc.paths, tc.loc)
			if got != tc.want || amb != tc.amb {
				t.Fatalf("got %q/%v, istenen %q/%v", got, amb, tc.want, tc.amb)
			}
		})
	}
}

func TestResolveCodeOrigin(t *testing.T) {
	const svcName = "shop-core-service-prod"
	loc := CodeLocation{Class: "com.example.card.CardService"}

	t.Run("sürüm doğrulandı: commit'in ağacı ve linki", func(t *testing.T) {
		_, svc, _ := revisionFixture(t)
		got := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, loc, "release.20260817.1")
		if got.Outcome != CodeOK || got.Revision == nil || !got.Revision.Verified {
			t.Fatalf("%+v", got)
		}
		if !strings.Contains(got.URL, "version=GCc0ffee") || strings.Contains(got.URL, "line=") ||
			got.Path != "src/main/java/com/example/card/CardService.java" {
			t.Fatalf("link commit'e ve satırsız gitmeli: %+v", got)
		}
	})
	t.Run("sürüm yok: dalın son hâli, satırlı", func(t *testing.T) {
		f := newFakeTFS(t)
		f.tree = []string{"/src/main/java/com/example/card/CardService.java"}
		svc := New()
		svc.Configure(f.settings())
		got := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, CodeLocation{Class: loc.Class, Line: 130}, "")
		if got.Outcome != CodeOK || got.Revision != nil || got.Branch != "release" ||
			!strings.Contains(got.URL, "version=GBrelease") || !strings.Contains(got.URL, "line=130") {
			t.Fatalf("%+v", got)
		}
		// Dosya İÇERİĞİ hiç istenmez.
		for _, r := range f.reqs {
			if strings.Contains(r, "CardService") {
				t.Fatalf("dosya içeriği istendi: %s", r)
			}
		}
		if miss := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, CodeLocation{Class: "com.example.card.Missing"}, ""); miss.Outcome != CodeTreeMiss || miss.URL != "" {
			t.Fatalf("dosya yok: %+v", miss)
		}
	})
	t.Run("bağlantı yok", func(t *testing.T) {
		if got := New().ResolveCodeOrigin(context.Background(), svcName, PinRead{}, loc, ""); got.Outcome != CodeUnconfigured {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("katalog okunamadı: ağa çıkılmaz", func(t *testing.T) {
		f := newFakeTFS(t)
		svc := New()
		svc.Configure(f.settings())
		got := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{Abort: "katalog okunamadı"}, loc, "")
		if got.Outcome != CodeCatalogError || len(f.reqs) != 0 {
			t.Fatalf("%+v reqs=%d", got, len(f.reqs))
		}
	})
	t.Run("depo sunucuda yok", func(t *testing.T) {
		f := newFakeTFS(t)
		f.repos = []string{"unrelated"}
		svc := New()
		svc.Configure(f.settings())
		if got := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, loc, ""); got.Outcome != CodeRepoNotFound {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("sunucu hatası", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
		defer srv.Close()
		svc := New()
		svc.Configure(Settings{BaseURL: srv.URL, Collection: "C", Project: "P", PAT: "gizli-pat", Flavor: FlavorServer})
		got := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, loc, "")
		if got.Outcome != CodeBackendError || got.URL != "" || strings.Contains(got.Reason, "gizli-pat") {
			t.Fatalf("%+v", got)
		}
	})
}
