package devops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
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
		m     OriginMatch
	}{
		{"yalnız sınıf, paket seçer", java, CodeLocation{Class: "com.example.card.CardService"}, java[0], OriginExact},
		{"iç sınıf / vekil", java, CodeLocation{Class: "com.example.other.CardService$Inner$1"}, java[1], OriginExact},
		{"dosya adı + sınıf", java, CodeLocation{Class: "com.example.card.CardService", File: "CardService.java"}, java[0], OriginExact},
		{"tam derleme yolu", java, CodeLocation{File: "/build/src/main/java/com/example/other/CardService.java"}, java[1], OriginExact},
		{"paket tutmuyor: tahmin yok", java, CodeLocation{Class: "org.vendor.lib.CardService"}, "", OriginMiss},
		{"paketsiz sınıf iki dosyada", java, CodeLocation{Class: "CardService"}, "", OriginAmbiguous},
		{"dosya adı iki dosyada", java, CodeLocation{File: "CardService.java"}, "", OriginAmbiguous},
		{"kaynak olmayan uzantı", java, CodeLocation{Class: "README"}, "", OriginMiss},
		{"dosya yok", java, CodeLocation{Class: "com.example.card.Missing"}, "", OriginMiss},
		{".NET Windows yolu", net, CodeLocation{File: `C:\agent\src\Example.Orders\Services\OrderService.cs`}, net[0], OriginExact},
		{".NET ad alanı noktalı dizinde", net, CodeLocation{Class: "Example.Orders.Program"}, net[1], OriginExact},
		{".NET iç sınıf", net, CodeLocation{Class: "Example.Orders.Services.OrderService+State"}, net[0], OriginExact},
		{"boş", java, CodeLocation{}, "", OriginMiss},
		{"dosya adı tuttu, paket tutmadı", []string{"/src/main/java/com/example/orders/Config.java"}, CodeLocation{Class: "net.vendor.lib.Config", File: "Config.java", Line: 900}, "", OriginMiss},
		{"dosya adı tuttu, dizin tutmadı", []string{"/lib/index.js"}, CodeLocation{File: "/app/src/index.js"}, "", OriginMiss},
		{"node_modules dosyası depoda aranmaz", []string{"/src/index.js", "/lib/router/index.js"}, CodeLocation{File: "/app/node_modules/express/lib/router/index.js", Line: 300}, "", OriginMiss},
		{"Java: paketin yalnız sonu tutuyor", []string{"/src/main/java/com/example/service/CardService.java"}, CodeLocation{Class: "org.vendor.service.CardService"}, "", OriginMiss},
		{"Java: paketin yalnız sonu tutuyor, dosya adı var", []string{"/src/main/java/com/example/service/CardService.java"}, CodeLocation{Class: "org.vendor.service.CardService", File: "CardService.java"}, "", OriginMiss},
		{"Kotlin: ortak kök atlanmış", []string{"/src/main/kotlin/card/CardService.kt"}, CodeLocation{Class: "com.example.card.CardService"}, "/src/main/kotlin/card/CardService.kt", OriginPartial},
		{".NET: ad alanının sonu tutuyor", []string{"/Orders/Services/OrderService.cs"}, CodeLocation{Class: "Example.Orders.Services.OrderService", File: "OrderService.cs"}, "/Orders/Services/OrderService.cs", OriginPartial},
		{"yalnız dosya adı, tek aday", java, CodeLocation{File: "MyCardService.java"}, java[2], OriginNameOnly},
		{"Go: modül yolu dizinle tutuyor", []string{"/store/open.go"}, CodeLocation{Class: "github.com/example/shop/store.(*DB)", File: "open.go"}, "/store/open.go", OriginExact},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, m := MatchOriginPath(tc.paths, tc.loc)
			if got != tc.want || m != tc.m {
				t.Fatalf("got %q/%v, istenen %q/%v", got, m, tc.want, tc.m)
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
		if got.Code != nil || got.NoCode != NoCodeVersion {
			t.Fatalf("sürüm bilinmiyor: satır gösterilmez: %+v", got)
		}
		// Gösterilmeyecek dosyanın içeriği istenmez.
		for _, r := range f.reqs {
			if strings.Contains(r, "CardService") {
				t.Fatalf("dosya içeriği istendi: %s", r)
			}
		}
		if miss := svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, CodeLocation{Class: "com.example.card.Missing"}, ""); miss.Outcome != CodeTreeMiss || miss.URL != "" {
			t.Fatalf("dosya yok: %+v", miss)
		}
	})
	t.Run("eksik okunan ağaç: söylenir", func(t *testing.T) {
		f := newFakeTFS(t)
		f.tree = []string{"/src/main/java/com/example/card/CardService.java", "/b/B.java", "/c/C.java"}
		svc := New()
		svc.Configure(f.settings())
		svc.treeMaxPaths = 2
		ask := func(l CodeLocation) CodeOriginLink {
			return svc.ResolveCodeOrigin(context.Background(), svcName, PinRead{}, l, "")
		}
		if got := ask(CodeLocation{File: "C.java"}); got.Outcome != CodeTreeMiss || !got.Capped {
			t.Fatalf("bulunamadı: %+v", got)
		}
		if got := ask(CodeLocation{File: "CardService.java"}); got.Outcome != CodeOK || !got.Uncertain {
			t.Fatalf("yalnız adla bulundu, tek olduğu bilinmiyor: %+v", got)
		}
		if got := ask(loc); got.Outcome != CodeOK || got.Uncertain {
			t.Fatalf("paket tam tuttu: %+v", got)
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

func TestOriginNoCode(t *testing.T) {
	ok, bad := &Revision{Verified: true}, &Revision{Version: "9.9"}
	const java = "/src/main/java/com/example/A.java"
	for _, c := range []struct {
		name   string
		rev    *Revision
		m      OriginMatch
		capped bool
		path   string
		line   int
		want   string
	}{
		{"kesin", ok, OriginExact, false, java, 3, ""},
		{"satır yok", ok, OriginExact, false, java, 0, NoCodeLine},
		{"sürüm bilinmiyor", nil, OriginExact, false, java, 3, NoCodeVersion},
		{"sürüm eşleşmedi", bad, OriginExact, false, java, 3, NoCodeVersion},
		{"dizinin sonu tuttu", ok, OriginPartial, false, java, 3, NoCodePath},
		{"yalnız dosya adı", ok, OriginNameOnly, false, java, 3, NoCodePath},
		{"ağaç eksik okundu", ok, OriginExact, true, java, 3, NoCodePath},
		{"sır dosyası", ok, OriginExact, false, "/deploy/.env", 3, NoCodeDenied},
		{"yapılandırma", ok, OriginExact, false, "/src/main/resources/application.yml", 3, NoCodeDenied},
		{"ayar kodu", ok, OriginExact, false, "/app/settings.py", 3, NoCodeDenied},
	} {
		if got := originNoCode(c.rev, c.m, c.capped, c.path, c.line); got != c.want {
			t.Errorf("%s: %q, istenen %q", c.name, got, c.want)
		}
	}
}

func TestOriginSnippet(t *testing.T) {
	long := strings.Repeat("ş", sourceLineMaxRunes+50)
	for _, c := range []struct {
		name, body string
		line, from int
		want       []string
	}{
		{"orta", "a\nb\nc\nd\n", 3, 2, []string{"b", "c", "d"}},
		{"ilk satır", "a\nb\nc\n", 1, 1, []string{"a", "b"}},
		{"son satır, CRLF", "a\r\nb\r\nc\r\n", 3, 2, []string{"b", "c"}},
		{"dosyada yok", "a\nb\n", 3, 0, nil},
		{"boş satır", "a\n  \nc\n", 2, 0, nil},
		{"boş dosya", "", 1, 0, nil},
		{"satır yok", "a\n", 0, 0, nil},
		{"uzun satır kırpılır", long, 1, 1, []string{long[:2*sourceLineMaxRunes] + " …"}},
		{"kesik dosyanın yarım satırı", "a\n" + strings.Repeat("x", fileBodyCap), 2, 0, nil},
	} {
		got := originSnippet(c.body, c.line)
		if (got == nil) != (c.want == nil) {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		if got != nil && (got.From != c.from || got.Line != c.line || !slices.Equal(got.Lines, c.want)) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// Satırlar yalnız çalışan sürümün commit'inden okunur; dosya okunamazsa link kalır.
func TestResolveCodeOriginSnippet(t *testing.T) {
	f, svc, _ := revisionFixture(t)
	const p = "/src/main/java/com/example/card/CardService.java"
	f.files[p] = javaFile("com.example.card", "CardService", 400, 246)
	ask := func(line int) CodeOriginLink {
		return svc.ResolveCodeOrigin(context.Background(), "shop-core-service-prod", PinRead{}, CodeLocation{Class: "com.example.card.CardService", Line: line}, "release.20260817.1")
	}
	got := ask(246)
	if got.Code == nil || got.Code.From != 245 || len(got.Code.Lines) != 3 || !strings.Contains(got.Code.Lines[1], "HostException") || got.NoCode != "" {
		t.Fatalf("%+v", got)
	}
	if v := f.itemVersions; len(v) != 1 || !strings.HasPrefix(v[0], "commit:c0ffee") {
		t.Fatalf("dosya commit'ten okunmalı: %v", v)
	}
	if got := ask(9000); got.Code != nil || got.NoCode != NoCodeLine || got.URL == "" {
		t.Fatalf("satır dosyada yok: %+v", got)
	}
	delete(f.files, p)
	if got := ask(246); got.Outcome != CodeOK || got.URL == "" || got.Code != nil || got.NoCode != NoCodeRead {
		t.Fatalf("dosya okunamadı: %+v", got)
	}
}
