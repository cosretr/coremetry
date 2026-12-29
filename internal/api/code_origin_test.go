package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/devops"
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
			&stackOriginFrame{"com.example.orders.OrderService", "place", "OrderService.java", 130}},
		{"Java: kök neden bölümü önce", "java.lang.RuntimeException: dış\n" +
			"\tat com.example.orders.OrderApi.create(OrderApi.java:41)\n" +
			"Caused by: java.net.SocketTimeoutException: iç\n" +
			"\tat java.net.Socket.read(Socket.java:1)\n" +
			"\tat com.example.orders.StockClient.reserve(StockClient.java:33)\n", nil,
			&stackOriginFrame{"com.example.orders.StockClient", "reserve", "StockClient.java", 33}},
		{".NET: BCL atlanır, Windows yolu", "System.InvalidOperationException: x\n" +
			"   at System.Data.SqlClient.SqlCommand.ExecuteReader()\n" +
			"   at Example.Orders.Services.OrderService.PlaceAsync(OrderRequest req) in C:\\src\\Orders\\OrderService.cs:line 88\n", nil,
			&stackOriginFrame{"Example.Orders.Services.OrderService", "PlaceAsync", "OrderService.cs", 88}},
		{".NET: pdb yok, satırsız", "System.Exception: x\n" +
			"   at System.Threading.Tasks.Task.Wait()\n   at Example.Orders.Worker.Run()\n", nil,
			&stackOriginFrame{"Example.Orders.Worker", "Run", "", 0}},
		{"yalnız kitaplık", "java.sql.SQLException: x\n\tat com.zaxxer.hikari.pool.HikariPool.getConnection(HikariPool.java:181)\n", nil, nil},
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
	want := []string{"branch", "commit", "outcome", "path", "reason", "repo", "url", "version"}
	if keys := jsonKeys(m); !equalStrings(keys, want) {
		t.Fatalf("alan seti=%v, istenen %v", keys, want)
	}
}
