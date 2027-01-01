package thanos

// Cluster kaydının Kubernetes API erişimi (kube_api.go): eski istemci alanları
// silmez, boş token saklıyı korur, silme açıkça istenir, adres değişince saklı
// token yeni adrese gitmez, yanıt ve hata metni token taşımaz.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"
)

const (
	kubeURLA = "https://api.cluster-a.example.invalid:6443"
	kubeURLB = "https://api.cluster-b.example.invalid:6443"
	kubeTok  = "kube-stored-value"
)

func kubeOn(v bool) *bool { return &v }

func testCAPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
}

func kubeCur(ca string) Settings {
	return Settings{Clusters: []ClusterConfig{{ID: "c-aaaaaaaa", Name: "cluster-a", URL: "http://thanos-a.example.invalid", Enabled: true,
		APIServerURLs: []string{kubeURLA}, KubeAPIEnabled: kubeOn(true), KubeAPIToken: kubeTok,
		KubeAPITokenRef: "env:KUBE_A", KubeAPICACert: ca, KubeAPIInsecure: true}}}
}

// reconcileBody — PUT gövdesi JSON'dan: anahtarın yokluğu ancak böyle ölçülür.
func reconcileBody(t *testing.T, body string, cur Settings) (Settings, error) {
	t.Helper()
	var in Settings
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	return ReconcileClusterSettings(in, cur)
}

func TestKubeAPIOldClientPreserves(t *testing.T) {
	ca := testCAPEM(t)
	for _, body := range []string{
		`{"clusters":[{"id":"c-aaaaaaaa","name":"cluster-a","url":"http://x","enabled":true}]}`,
		// v1.0.49 istemcisi: apiServerUrls'ü bilir, yeni alanları bilmez.
		`{"clusters":[{"id":"c-aaaaaaaa","name":"renamed","url":"http://x","enabled":true,"apiServerUrls":["` + kubeURLA + `"]}]}`,
	} {
		got, err := reconcileBody(t, body, kubeCur(ca))
		if err != nil {
			t.Fatal(err)
		}
		c := got.Clusters[0]
		if !c.KubeAPIOn() || c.KubeAPIToken != kubeTok || c.KubeAPITokenRef != "env:KUBE_A" || c.KubeAPICACert != ca || !c.KubeAPIInsecure {
			t.Fatalf("eski istemci alanları silmemeli: %+v", c)
		}
	}
}

func TestKubeAPIReconcile(t *testing.T) {
	cur := kubeCur("")
	cur.Clusters[0].KubeAPITokenRef = ""
	row := func(fields string) string {
		return `{"clusters":[{"id":"c-aaaaaaaa","name":"cluster-a","url":"http://x","enabled":true,` + fields + `}]}`
	}
	a, b := `"apiServerUrls":["`+kubeURLA+`"]`, `"apiServerUrls":["`+kubeURLB+`","`+kubeURLA+`"]`
	cases := []struct {
		name, fields, wantTok, wantErr string
	}{
		{"boş token saklıyı korur", a + `,"kubeApiEnabled":true,"kubeApiToken":""`, kubeTok, ""},
		{"aynı adresin başka yazımı değişiklik değil", `"apiServerUrls":["HTTPS://API.cluster-a.example.invalid/"],"kubeApiEnabled":true`, kubeTok, ""},
		{"yeni token yazılır, kırpılır", a + `,"kubeApiEnabled":true,"kubeApiToken":" new-tok\n"`, "new-tok", ""},
		{"kapatmak token'ı silmez", a + `,"kubeApiEnabled":false`, kubeTok, ""},
		{"açık silme", a + `,"kubeApiEnabled":false,"kubeApiClearToken":true`, "", ""},
		{"açıkken silme reddedilir", a + `,"kubeApiEnabled":true,"kubeApiClearToken":true`, "", "token ya da token referansı gerekli"},
		{"adres değişti, token yok", b + `,"kubeApiEnabled":true`, "", "yeniden girin"},
		{"adres değişti, eski istemci", b, "", "yeniden girin"},
		{"adres değişti, yeni token", b + `,"kubeApiEnabled":true,"kubeApiToken":"new-tok"`, "new-tok", ""},
		{"adres değişti, kapalı: saklı token düşer", b + `,"kubeApiEnabled":false`, "", ""},
		{"adres değişti, referans: saklı token düşer", b + `,"kubeApiEnabled":true,"kubeApiTokenRef":"env:KUBE_B"`, "", ""},
		{"şifresiz adres", `"apiServerUrls":["http://api.cluster-a.example.invalid:6443"],"kubeApiEnabled":true,"kubeApiToken":"new-tok"`, "", "https://"},
		{"şifresiz adres, erişim kapalı", `"apiServerUrls":["http://api.cluster-a.example.invalid:6443"],"kubeApiEnabled":false,"kubeApiToken":"new-tok"`, "new-tok", ""},
		{"adres yok", `"apiServerUrls":[],"kubeApiEnabled":true,"kubeApiToken":"new-tok"`, "", "adresi gerekli"},
		{"referans alanına düz token", a + `,"kubeApiEnabled":true,"kubeApiTokenRef":"plain-secret"`, "", "tokenRef"},
		{"token içinde boşluk", a + `,"kubeApiEnabled":true,"kubeApiToken":"Bearer plain-secret"`, "", "boşluk"},
		{"CA PEM değil", a + `,"kubeApiEnabled":true,"kubeApiCaCert":"plain-secret"`, "", "PEM"},
	}
	for _, tc := range cases {
		got, err := reconcileBody(t, row(tc.fields), cur)
		if tc.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "cluster-a") {
				t.Errorf("%s: %q bekleniyordu, %v", tc.name, tc.wantErr, err)
			} else if strings.Contains(err.Error(), "plain-secret") || strings.Contains(err.Error(), kubeTok) {
				t.Errorf("%s: hata gizli değeri yankılıyor: %v", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got.Clusters[0].KubeAPIToken != tc.wantTok {
			t.Errorf("%s: token %q, istenen %q", tc.name, got.Clusters[0].KubeAPIToken, tc.wantTok)
		}
		// Etiket algılama kancası Reconcile'ı ikinci kez koşar: silinen token geri gelmemeli.
		again, err := ReconcileClusterSettings(got, cur)
		if err != nil || again.Clusters[0].KubeAPIToken != tc.wantTok {
			t.Errorf("%s: ikinci geçiş aynı değil: %q %v", tc.name, again.Clusters[0].KubeAPIToken, err)
		}
	}
}

func TestNormalizeKubeCACert(t *testing.T) {
	ca := testCAPEM(t)
	if got, err := NormalizeKubeCACert("açıklama\n" + ca + "\n" + ca + "\n"); err != nil || got != ca+"\n"+ca {
		t.Fatalf("zincir kabul edilmeli, yabancı metin atılmalı: %v\n%s", err, got)
	}
	key := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"
	for name, in := range map[string]string{
		"özel anahtar":  ca + "\n" + key,
		"yarım blok":    ca + "\n-----BEGIN CERTIFICATE-----\nAAAA",
		"bozuk içerik":  "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----",
		"sınırdan uzun": strings.Repeat(ca+"\n", 1+kubeCACertMax/len(ca)),
	} {
		if _, err := NormalizeKubeCACert(in); err == nil || strings.Contains(err.Error(), "AAAA") {
			t.Errorf("%s: yankısız hata bekleniyordu, %v", name, err)
		}
	}
}

func TestKubeAPISnapshotPersistAndTargets(t *testing.T) {
	s := newRefTestService(map[string]string{"KUBE_A": "resolved-value"}, nil)
	st := &memThanosStore{}
	row := func(id string, on, kube bool, tok, ref string, urls ...string) ClusterConfig {
		return ClusterConfig{ID: id, Name: id, Enabled: on, APIServerURLs: urls, KubeAPIEnabled: kubeOn(kube), KubeAPIToken: tok, KubeAPITokenRef: ref}
	}
	cfg := Settings{Clusters: []ClusterConfig{
		row("c-1", true, true, kubeTok, "", kubeURLA, kubeURLB),
		row("c-2", true, true, kubeTok, "env:KUBE_A", kubeURLB),
		row("c-3", true, true, kubeTok, "env:MISSING", kubeURLB), // saklıya düşmez
		row("c-4", false, true, kubeTok, "", kubeURLB),
		row("c-5", true, false, kubeTok, "", kubeURLB),
		row("c-6", true, true, kubeTok, ""),
		{ID: "c-7", Name: "c-7", Enabled: true},
		row("c-8", true, true, kubeTok, "", "http://api.cluster-b.example.invalid:6443"), // şifresiz: token gitmez
	}}
	cfg.Clusters[4].KubeAPIClearToken = true
	if err := s.SavePersisted(context.Background(), st, cfg); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(st.raw), "kubeApiClearToken") {
		t.Fatalf("istek-yalnız işaret blob'a yazıldı: %s", st.raw)
	}
	got := s.KubeTargets()
	if len(got) != 2 || got[0] != (KubeTarget{ClusterID: "c-1", Name: "c-1", URL: kubeURLA, Token: kubeTok}) ||
		got[1].ClusterID != "c-2" || got[1].Token != "resolved-value" {
		t.Fatalf("hedefler: %+v", got)
	}
	var codes []string
	for _, p := range s.KubePendings() {
		codes = append(codes, p.ClusterID+" "+p.Code)
	}
	if got := strings.Join(codes, ","); got != "c-3 token_ref,c-6 no_address,c-8 no_address" {
		t.Errorf("bekleyenler: %s", got)
	}
	if found, enabled, on := s.KubeAPIAccess("c-4"); !found || enabled || !on {
		t.Error("kapalı kaydın açık erişimi ayırt edilmeli")
	}
	snap := s.Snapshot()
	raw, _ := json.Marshal(snap)
	for _, leak := range []string{kubeTok, "resolved-value", `"kubeApiToken":`} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("snapshot %q taşıyor: %s", leak, raw)
		}
	}
	if c := snap.Clusters[0]; !c.KubeAPIEnabled || !c.KubeAPIHasToken || c.KubeAPITokenResolved {
		t.Errorf("c-1: %+v", c)
	}
	if c := snap.Clusters[1]; !c.KubeAPITokenResolved || c.KubeAPITokenError != "" {
		t.Errorf("c-2: %+v", c)
	}
	if c := snap.Clusters[2]; c.KubeAPITokenResolved || c.KubeAPITokenError == "" {
		t.Errorf("c-3: %+v", c)
	}
	if strings.Count(string(raw), `"kubeApiEnabled":`) != len(cfg.Clusters) {
		t.Error("kubeApiEnabled anahtarı her kayıtta olmalı (formun işareti)")
	}
	if (*Service)(nil).KubeTargets() != nil {
		t.Error("nil servis")
	}
}
