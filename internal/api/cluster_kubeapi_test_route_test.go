package api

// Ayarlar › Clusters "Dene": saklı token yalnız kayıtlı adrese gider, yanıt ve
// audit token taşımaz, uç yalnız admin'e açıktır.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const kubeTestStored = "kube-stored-value"

func kubeTestServer(url string) *Server {
	on := true
	svc := thanos.New()
	svc.Configure(thanos.Settings{Clusters: []thanos.ClusterConfig{{ID: "c-aaaaaaaa", Name: "cluster-a", Enabled: true,
		APIServerURLs: []string{url}, KubeAPIEnabled: &on, KubeAPIToken: kubeTestStored, KubeAPIInsecure: true}}})
	return &Server{thanos: svc}
}

func postKubeTest(t *testing.T, s *Server, in clusterKubeAPITestRequest) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(in)
	rec := httptest.NewRecorder()
	s.testClusterKubeAPI(rec, httptest.NewRequest(http.MethodPost, "/api/settings/clusters/kube-api-test", strings.NewReader(string(b))))
	return rec
}

func TestClusterKubeAPITestUsesStoredTokenOnlyForStoredURL(t *testing.T) {
	var mu sync.Mutex
	var auths []string
	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		if strings.Contains(r.URL.Path, "events") {
			_, _ = w.Write([]byte(`{"kind":"EventList","apiVersion":"v1","metadata":{"resourceVersion":"1"},"items":[]}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer fake.Close()

	// Kayıtlı adres: saklı token kullanılır.
	rec := postKubeTest(t, kubeTestServer(fake.URL), clusterKubeAPITestRequest{ID: "c-aaaaaaaa", URL: fake.URL, Insecure: true})
	if rec.Code != http.StatusOK {
		t.Fatalf("200 beklenir: %d %s", rec.Code, rec.Body)
	}
	var out clusterKubeAPITestResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Access) != 1 || out.Access[0].Resource != "events" || !out.Access[0].OK || out.ErrorCode != "" {
		t.Fatalf("erişim listesi: %s", rec.Body)
	}
	if len(auths) == 0 || auths[0] != "Bearer "+kubeTestStored {
		t.Fatal("saklı token kayıtlı adrese gitmeliydi")
	}
	if strings.Contains(rec.Body.String(), kubeTestStored) {
		t.Fatalf("yanıt token taşıyor: %s", rec.Body)
	}

	// Kayıtlı adres başka: aynı sunucuya saklı token GİTMEZ.
	mu.Lock()
	auths = nil
	mu.Unlock()
	rec = postKubeTest(t, kubeTestServer("https://api.cluster-a.example.invalid:6443"), clusterKubeAPITestRequest{ID: "c-aaaaaaaa", URL: fake.URL, Insecure: true})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "yeniden girin") || len(auths) != 0 {
		t.Fatalf("farklı adreste 400 ve hiç istek beklenir: %d %s istek=%d", rec.Code, rec.Body, len(auths))
	}
}

func TestClusterKubeAPITestRejectsBadInput(t *testing.T) {
	s := kubeTestServer("https://api.cluster-a.example.invalid:6443")
	for name, in := range map[string]clusterKubeAPITestRequest{
		"adres yok":              {ID: "c-aaaaaaaa", Token: "plain-secret"},
		"bilinmeyen kayıt":       {ID: "c-zzzzzzzz", URL: "https://api.cluster-a.example.invalid:6443"},
		"referansta düz token":   {URL: "https://api.x.example.invalid", TokenRef: "plain-secret"},
		"token içinde boşluk":    {URL: "https://api.x.example.invalid", Token: "Bearer plain-secret"},
		"CA PEM değil":           {URL: "https://api.x.example.invalid", Token: "t", CACert: "plain-secret"},
		"şifresiz adres":         {URL: "http://api.x.example.invalid", Token: "plain-secret"},
		"adreste kimlik bilgisi": {URL: "https://u:plain-secret@api.x.example.invalid", Token: "t"},
	} {
		rec := postKubeTest(t, s, in)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: 400 beklenir, %d %s", name, rec.Code, rec.Body)
		}
		if b := rec.Body.String(); strings.Contains(b, "plain-secret") || strings.Contains(b, kubeTestStored) {
			t.Errorf("%s: yanıt gizli değer taşıyor: %s", name, b)
		}
	}
}

func TestClusterKubeAPITestRouteIsAdminOnly(t *testing.T) {
	mux := http.NewServeMux()
	kubeTestServer("https://api.cluster-a.example.invalid:6443").registerClusterKubeAPITestRoute(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/settings/clusters/kube-api-test", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("kimliksiz istek reddedilmeli, %d", rec.Code)
	}
}

func TestClusterKubeAPISecretNeverInSettingsOrAudit(t *testing.T) {
	s := kubeTestServer("https://api.cluster-a.example.invalid:6443")
	rec := httptest.NewRecorder()
	s.getThanosSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings/thanos", nil))
	audit := thanosSettingsAuditDetails(s.thanos.Snapshot())
	if strings.Contains(rec.Body.String(), kubeTestStored) || strings.Contains(audit, kubeTestStored) {
		t.Fatalf("token sızdı: %s\n%s", rec.Body, audit)
	}
	if !strings.Contains(rec.Body.String(), `"kubeApiHasToken":true`) {
		t.Fatalf("var bilgisi görünmeli: %s", rec.Body)
	}
	if !strings.Contains(audit, `"kubeApi":[{"name":"cluster-a","enabled":true,"auth":"stored","insecure":true}]`) {
		t.Fatalf("audit erişimin açıldığını söylemeli: %s", audit)
	}
}

// Her deneme audit'e girer: adres, kimliğin türü, sonuç; token ve referans girmez.
func TestClusterKubeAPITestIsAudited(t *testing.T) {
	t.Setenv("KUBE_TEST_REF", "referans-degeri")
	fake := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+kubeTestStored {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"kind":"EventList"}`))
	}))
	defer fake.Close()
	host := strings.TrimPrefix(fake.URL, "https://")
	s := kubeTestServer(fake.URL)
	s.auditQ = make(chan chstore.AuditEntry, 1)
	mux := http.NewServeMux()
	s.registerClusterKubeAPITestRoute(mux)
	for _, c := range []struct {
		name, body, id, auth, code string
		http                       int
		ok                         bool
	}{
		{"saklı", `{"id":"c-aaaaaaaa","url":"` + fake.URL + `","insecure":true}`, "c-aaaaaaaa", "stored", "", 200, true},
		{"yazılan", `{"id":"gizli-metin","url":"` + fake.URL + `","token":"plain-secret","insecure":true}`, "unsaved", "typed", "token_expired", 200, false},
		{"referans", `{"url":"` + fake.URL + `","tokenRef":"env:KUBE_TEST_REF","insecure":true}`, "unsaved", "reference", "token_expired", 200, false},
		{"çözülmeyen referans", `{"url":"` + fake.URL + `","tokenRef":"env:KUBE_TEST_YOK"}`, "unsaved", "reference", "token_ref", 200, false},
		{"şifresiz", `{"url":"http://` + host + `","token":"plain-secret"}`, "unsaved", "typed", "no_address", 400, false},
		{"PEM olmayan CA", `{"url":"` + fake.URL + `","token":"plain-secret","caCert":"plain-secret"}`, "unsaved", "typed", "bad_ca", 400, false},
		{"boşluklu token", `{"url":"` + fake.URL + `","token":"Bearer plain-secret"}`, "unsaved", "typed", "bad_token", 400, false},
		{"CA'sız", `{"url":"` + fake.URL + `","token":"plain-secret"}`, "unsaved", "typed", "unknown_ca", 200, false},
		{"reddedilen", `{"url":"` + fake.URL + `"}`, "unsaved", "stored", "token_ref", 400, false},
	} {
		w := rulesDo(mux, "POST", "/api/settings/clusters/kube-api-test", c.body, auth.RoleAdmin, "")
		var out clusterKubeAPITestResponse
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != c.http || out.ErrorCode != c.code {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
		if c.code == "token_expired" && (out.Status != 401 || out.Access[0].ErrorCode != c.code || out.Access[0].Status != 401) {
			t.Errorf("%s: satırda da kod olmalı: %s", c.name, w.Body)
		}
		if len(s.auditQ) != 1 {
			t.Fatalf("%s: audit yazılmadı", c.name)
		}
		e := <-s.auditQ
		if want := fmt.Sprintf(`{"auth":%q,"host":%q,"ok":%v}`, c.auth, host, c.ok); e.Action != "settings.clusters.kube_api_test" || e.Details != want {
			t.Errorf("%s: %+v, istenen %s", c.name, e, want)
		}
		if all := fmt.Sprintf("%+v %s", e, w.Body); strings.Contains(all, "plain-secret") || strings.Contains(all, kubeTestStored) ||
			strings.Contains(all, "referans-degeri") || strings.Contains(all, "KUBE_TEST") || strings.Contains(all, "gizli-metin") || !strings.Contains(all, c.id) {
			t.Errorf("%s: %s", c.name, all)
		}
	}
}
