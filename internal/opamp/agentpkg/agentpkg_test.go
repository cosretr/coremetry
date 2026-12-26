package agentpkg

import (
	"archive/zip"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"
)

var valid = Settings{CollectorEndpoint: "otel-collector.example.internal:4317", AllowedDomains: []string{"*.example.internal"},
	CoremetryEndpoint: "https://coremetry-opamp.example.internal", Proxy: "http://proxy.example.internal:8080", NoProxy: ".example.internal"}

// Ajanın okuduğu dosyayla bayt bayt aynı (hostagent TestInstall aynı dosyayı kurar).
func TestDocumentContract(t *testing.T) {
	s, err := valid.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Document(s, Target{Env: "prep", Fleet: "web", Expires: time.Date(2027, 1, 1, 9, 0, 0, 5, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../../hostagent/internal/setup/testdata/coremetry-package.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("sözleşme ayrıştı:\n%s\nbeklenen:\n%s", got, want)
	}
}

func testCA(t *testing.T) string {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Example CA"}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestNormalize(t *testing.T) {
	ca := testCA(t)
	with := func(f func(*Settings)) Settings { s := valid; f(&s); return s }
	for name, c := range map[string]struct {
		in   Settings
		err  string
		want func(Settings) bool
	}{
		"grpc": {valid, "", func(s Settings) bool {
			return s.CollectorProtocol == "grpc" && s.AllowedDomains[0] == "example.internal"
		}},
		"https": {with(func(s *Settings) { s.CollectorEndpoint = " https://otel.example.internal/ " }), "", func(s Settings) bool {
			return s.CollectorProtocol == "http" && s.CollectorEndpoint == "https://otel.example.internal"
		}},
		"izin boş":         {with(func(s *Settings) { s.AllowedDomains = nil }), "", func(s Settings) bool { return s.AllowedDomains[0] == "otel-collector.example.internal" }},
		"sertifika":        {with(func(s *Settings) { s.CAPEM = ca }), "", func(s Settings) bool { return s.CAPEM == ca }},
		"boş":              {with(func(s *Settings) { s.CollectorEndpoint = "" }), "zorunlu", nil},
		"düz http":         {with(func(s *Settings) { s.CollectorEndpoint = "http://otel.example.internal" }), "https://", nil},
		"port yok":         {with(func(s *Settings) { s.CollectorEndpoint = "otel.example.internal" }), "sunucu:port", nil},
		"başka alan":       {with(func(s *Settings) { s.CollectorEndpoint = "otel.example.com:4317" }), "altında değil", nil},
		"benzer alan":      {with(func(s *Settings) { s.CollectorEndpoint = "otel.badexample.internal:4317" }), "altında değil", nil},
		"coremetry düz":    {with(func(s *Settings) { s.CoremetryEndpoint = "http://c.example.internal" }), "Coremetry adresi", nil},
		"coremetry yolu":   {with(func(s *Settings) { s.CoremetryEndpoint = "https://c.example.internal:443/v1/opamp" }), "", func(Settings) bool { return true }},
		"sayfa adresi":     {with(func(s *Settings) { s.CoremetryEndpoint = "https://c.example.internal/settings" }), "sayfa yolu", nil},
		"port harf":        {with(func(s *Settings) { s.CollectorEndpoint = "otel.example.internal:abc" }), "1 ile 65535", nil},
		"port büyük":       {with(func(s *Settings) { s.CollectorEndpoint = "otel.example.internal:99999" }), "1 ile 65535", nil},
		"https port büyük": {with(func(s *Settings) { s.CollectorEndpoint = "https://otel.example.internal:99999" }), "1 ile 65535", nil},
		"coremetry portu":  {with(func(s *Settings) { s.CoremetryEndpoint = "https://c.example.internal:0" }), "1 ile 65535", nil},
		"vekil portu":      {with(func(s *Settings) { s.Proxy = "http://proxy:99999" }), "1 ile 65535", nil},
		"vekilde parola":   {with(func(s *Settings) { s.Proxy = "http://u:p@proxy:8080" }), "parola desteklenmiyor", nil},
		"sertifika değil":  {with(func(s *Settings) { s.CAPEM = "merhaba" }), "PEM", nil},
		"özel anahtar var": {with(func(s *Settings) { s.CAPEM = ca + "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n" }), "özel anahtar", nil},
	} {
		got, err := c.in.Normalize()
		switch {
		case c.err == "" && (err != nil || !c.want(got)):
			t.Errorf("%s: %v %+v", name, err, got)
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTarget(t *testing.T) {
	for _, bad := range []Target{{}, {Env: "a b"}, {Env: "prep", Fleet: "Web"}, {Env: "prep\"x"}, {Env: "../prep"}} {
		if bad.Validate() == nil {
			t.Errorf("kabul edildi: %+v", bad)
		}
	}
	if g := (Target{Env: "prep", Fleet: "web"}); g.Validate() != nil || g.FileName() != "coremetry-agent-prep-web.zip" {
		t.Error(g.FileName())
	}
}

func TestWrite(t *testing.T) {
	var src bytes.Buffer
	z := zip.NewWriter(&src)
	f, _ := z.Create(Exe)
	_, _ = f.Write([]byte("MZ-ajan"))
	_ = z.Close()
	r, err := zip.NewReader(bytes.NewReader(src.Bytes()), int64(src.Len()))
	if err != nil {
		t.Fatal(err)
	}
	exe, err := Find(r)
	if err != nil {
		t.Fatal(err)
	}
	s := valid
	s.CAPEM = testCA(t)
	if s, err = s.Normalize(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Write(&out, exe, s, Target{Env: "prep", Expires: time.Now()}, "cma_x", time.Now()); err != nil {
		t.Fatal(err)
	}
	if r, err = zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len())); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		got[f.Name] = string(b)
	}
	if len(got) != 5 || got[Exe] != "MZ-ajan" || got["opamp-token"] != "cma_x\n" || got["ca.pem"] != s.CAPEM || !strings.Contains(got["coremetry-package.yaml"], "environment: prep") {
		t.Fatalf("%v", got)
	}
}
