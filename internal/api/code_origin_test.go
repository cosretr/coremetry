package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
	"github.com/cilcenk/coremetry/internal/stackparse"
)

func TestStackOrigin(t *testing.T) {
	cases := []struct {
		name, stack string
		prefixes    []string
		want        *stackOriginFrame
	}{
		{"Java: çerçeve satırları atlanır", "java.lang.IllegalStateException: x\n" +
			"\tat org.springframework.util.Assert.state(Assert.java:76)\n" +
			"\tat com.example.orders.OrderService.place(OrderService.java:130)\n" +
			"\tat com.example.orders.OrderApi.create(OrderApi.java:41)\n", nil,
			&stackOriginFrame{"com.example.orders.OrderService", "place", "OrderService.java", 130, false}},
		{"Java: kök neden bölümü önce", "java.lang.RuntimeException: dış\n" +
			"\tat com.example.orders.OrderApi.create(OrderApi.java:41)\n" +
			"Caused by: java.net.SocketTimeoutException: iç\n" +
			"\tat java.net.Socket.read(Socket.java:1)\n" +
			"\tat com.example.orders.StockClient.reserve(StockClient.java:33)\n", nil,
			&stackOriginFrame{"com.example.orders.StockClient", "reserve", "StockClient.java", 33, false}},
		{".NET: BCL atlanır, Windows yolu", "System.InvalidOperationException: x\n" +
			"   at System.Data.SqlClient.SqlCommand.ExecuteReader()\n" +
			"   at Example.Orders.Services.OrderService.PlaceAsync(OrderRequest req) in C:\\src\\Orders\\OrderService.cs:line 88\n", nil,
			&stackOriginFrame{"Example.Orders.Services.OrderService", "PlaceAsync", "OrderService.cs", 88, false}},
		{".NET: pdb yok, satırsız", "System.Exception: x\n" +
			"   at System.Threading.Tasks.Task.Wait()\n   at Example.Orders.Worker.Run()\n", nil,
			&stackOriginFrame{"Example.Orders.Worker", "Run", "", 0, false}},
		{"yalnız kitaplık", "java.sql.SQLException: x\n\tat com.zaxxer.hikari.pool.HikariPool.getConnection(HikariPool.java:181)\n", nil, nil},
		{"Node.js: çizilmez", "Error: x\n    at Layer.handle (/app/node_modules/express/lib/router/layer.js:95:5)\n" +
			"    at place (/app/src/orders.js:12:3)", nil, nil},
		{"Node.js: sütunsuz TypeScript", "Error: x\n    at Orders.place (orders.ts:12)", nil, nil},
		{"Node.js: yalnız iç modül", "Error: x\n    at Module.load (node:internal/modules/cjs/loader:95:5)", nil, nil},
		{"Java içinde betik çerçevesi: Java kalır", "java.lang.X: x\n\tat com.example.A.b(A.java:4)\n\tat com.example.gen.S.run(rules.js:5)\n", nil,
			&stackOriginFrame{"com.example.A", "b", "A.java", 4, false}},
		{"Java: sürücü atlanır", "java.lang.X: x\n\tat com.sap.db.jdbc.Conn.x(Conn.java:3)\n\tat org.thymeleaf.Engine.x(Engine.java:3)\n" +
			"\tat com.example.A.b(A.java:4)\n", nil, &stackOriginFrame{"com.example.A", "b", "A.java", 4, false}},
		{".NET: istemci kitaplığı atlanır", "System.Exception: x\n   at RestSharp.RestClient.Execute()\n   at Example.W.Run() in C:\\s\\W.cs:line 4\n", nil,
			&stackOriginFrame{"Example.W", "Run", "W.cs", 4, false}},
		{"uygulama öneki tuttu", "java.lang.X: x\n\tat net.unknown.Lib.x(Lib.java:3)\n\tat com.example.A.b(A.java:4)\n", []string{"com.example."},
			&stackOriginFrame{"com.example.A", "b", "A.java", 4, false}},
		{"uygulama öneki tutmadı: olası", "java.lang.X: x\n\tat net.unknown.Lib.x(Lib.java:3)\n", []string{"com.example."},
			&stackOriginFrame{"net.unknown.Lib", "x", "Lib.java", 3, true}},
		{"boş önek ayar sayılmaz", "java.lang.X: x\n\tat com.example.A.b(A.java:4)\n", []string{" "},
			&stackOriginFrame{"com.example.A", "b", "A.java", 4, false}},
		{"stack değil", "yalnız bir mesaj", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := stackOrigin(tc.stack, tc.prefixes)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %+v, istenen %+v", got, tc.want)
			}
		})
	}
}

func codeOriginCall(t *testing.T, s *Server, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerCodeOriginRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestCodeLinkUnconfigured(t *testing.T) {
	s := &Server{devops: devops.New()}
	if w := codeOriginCall(t, s, "GET", "/api/devops/code-link", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"configured":false`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w := codeOriginCall(t, s, "POST", "/api/devops/code-link", `{"service":"orders","class":"com.example.A"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"outcome":"unconfigured"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestCodeOriginRejectsBadInput(t *testing.T) {
	for _, c := range [][2]string{
		{"/api/devops/code-link", `{"service":"orders"}`},
		{"/api/devops/code-link", `{"class":"com.example.A"}`},
		{"/api/devops/code-link", `{`},
		{"/api/devops/code-link", `{"service":"` + strings.Repeat("a", codeLinkMaxBody) + `"}`},
		{"/api/devops/stack-origin", `{"stack":"` + strings.Repeat("a", devopsStackMaxBody) + `"}`},
	} {
		if w := codeOriginCall(t, &Server{}, "POST", c[0], c[1]); w.Code != http.StatusBadRequest {
			t.Errorf("%s: kod=%d", c[0], w.Code)
		}
	}
}

// KOD GÖVDESİ DÖNMEZ: alan seti pinli (stack-frames ile aynı sözleşme).
func TestCodeLinkPayload(t *testing.T) {
	got := codeLinkPayload(devops.CodeOriginLink{Outcome: devops.CodeOK, URL: "https://scm.example.invalid/x", Branch: "release",
		Revision: &devops.Revision{Version: "1.4.2", SHA: "c0ffee00", Verified: true}})
	if got.Version != "1.4.2" || got.Commit != "c0ffee00" {
		t.Fatalf("%+v", got)
	}
	// Sürüm depoda bulunamadı: commit BOŞ kalır, link dalın son hâline gider.
	miss := codeLinkPayload(devops.CodeOriginLink{Outcome: devops.CodeOK, Revision: &devops.Revision{Version: "9.9", SHA: "x"}})
	if miss.Version != "9.9" || miss.Commit != "" {
		t.Fatalf("%+v", miss)
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := []string{"branch", "capped", "commit", "outcome", "path", "reason", "repo", "uncertain", "url", "version"}
	if keys := jsonKeys(m); !equalStrings(keys, want) {
		t.Fatalf("alan seti=%v, istenen %v", keys, want)
	}
}

// Önyüz `code.*` özniteliğindeki kitaplık sınıfını istek atmadan eler (paylaşım
// sayfasında istek yok); listesi stackparse'ın BİREBİR kopyasıdır.
func TestLibraryPrefixesMatchFrontend(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/libraryPrefixes.ts")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range regexp.MustCompile(`'([^'\s]+\.)'`).FindAllStringSubmatch(string(b), -1) {
		got = append(got, m[1])
	}
	want := stackparse.LibraryPrefixes()
	sort.Strings(got)
	sort.Strings(want)
	if !equalStrings(got, want) {
		t.Fatalf("önyüz listesi (%d) stackparse listesinden (%d) farklı; libraryPrefixes.ts'i eşitleyin", len(got), len(want))
	}
}
