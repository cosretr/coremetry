//go:build windows && integration

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
)

// TestWindowsPackageInstall — the one command from an unpacked Coremetry
// package: refused while the Collector is down, installed, unchanged when run
// again, upgraded from a second package, uninstalled. TLS with an own CA.
func TestWindowsPackageInstall(t *testing.T) {
	agent, collector := os.Getenv("CMA_IT_AGENT"), os.Getenv("CMA_IT_COLLECTOR")
	if agent == "" || collector == "" {
		t.Skip("CMA_IT_AGENT / CMA_IT_COLLECTOR not set")
	}
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIT", "package")
	data := config.DefaultBaseDir()
	if _, err := os.Stat(data); err == nil {
		t.Fatalf("%s exists: not a clean machine", data)
	}
	installDir, logDir := filepath.Join(base, "install"), filepath.Join(base, "logs")
	t.Cleanup(func() { forceRemove(t); _ = os.RemoveAll(data); _ = os.RemoveAll(installDir) })

	ca, cert, key := itCertificate(t)
	pack := func(name string, extra string) string {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		exe, err := os.ReadFile(agent)
		if err != nil {
			t.Fatal(err)
		}
		// Bytes behind the image change the file, not the program.
		writeFile(t, filepath.Join(dir, ExeName), string(exe)+extra)
		writeFile(t, filepath.Join(dir, "ca.pem"), ca)
		writeFile(t, filepath.Join(dir, "opamp-token"), itToken)
		writeFile(t, filepath.Join(dir, "coremetry-package.yaml"), fmt.Sprintf(`format: 1
expires: %s
environment: %s
fleet: web
gateway:
  endpoint: localhost:14317
  protocol: grpc
  allowed_domains: [localhost]
coremetry:
  endpoint: https://localhost:14320
`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), itEnv))
		return dir
	}
	install := func(dir string, code int, want ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, ExeName), "install", "-dir", installDir, "-log-dir", logDir)
		out, _ := cmd.CombinedOutput()
		t.Logf("install from %s:\n%s", filepath.Base(dir), out)
		if got := cmd.ProcessState.ExitCode(); got != code {
			t.Fatalf("exit code %d, want %d", got, code)
		}
		for _, w := range want {
			if !strings.Contains(string(out), w) {
				t.Fatalf("no %q in the output", w)
			}
		}
		if strings.Contains(string(out), itToken) {
			t.Fatal("the token is on the screen")
		}
	}

	first := pack("first", "")
	install(first, 1, "✗ Collector'a ulaşılamadı", "Sunucuda hiçbir şey değişmedi")
	if _, _, err := openAgentService(); err == nil {
		t.Fatal("service created although the Collector is down")
	}
	if _, err := os.Stat(data); !os.IsNotExist(err) {
		t.Fatal("data dir left behind")
	}

	// The central Collector and Coremetry.
	sinkOut, sinkCfg := filepath.Join(base, "out.json"), filepath.Join(base, "sink.yaml")
	writeFile(t, filepath.Join(base, "cert.pem"), cert)
	writeFile(t, filepath.Join(base, "key.pem"), key)
	writeFile(t, sinkCfg, fmt.Sprintf(`receivers:
  otlp: {protocols: {grpc: {endpoint: "localhost:14317", tls: {cert_file: '%s', key_file: '%s'}}}}
exporters:
  file: {path: '%s', flush_interval: 1s}
service:
  telemetry: {metrics: {level: none}}
  pipelines:
    metrics: {receivers: [otlp], exporters: [file]}
    logs: {receivers: [otlp], exporters: [file]}
    traces: {receivers: [otlp], exporters: [file]}
`, filepath.Join(base, "cert.pem"), filepath.Join(base, "key.pem"), sinkOut))
	sinkLog, err := os.Create(filepath.Join(base, "sink.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer sinkLog.Close()
	sink := exec.Command(collector, "--config", sinkCfg)
	sink.Stdout, sink.Stderr = sinkLog, sinkLog
	if err := sink.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sink.Process.Kill(); _, _ = sink.Process.Wait() })
	srv := opamptest.New(itToken)
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "localhost:14320", &tls.Config{Certificates: []tls.Certificate{pair}})
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv, ConnContext: srv.ConnCtx, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { srv.Drop(); _ = hs.Close() })
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if c, err := net.Dial("tcp", "localhost:14317"); err == nil {
			_ = c.Close()
			break
		} else if time.Now().After(end) {
			t.Fatal("sink does not listen")
		}
	}

	install(first, 0, "✓ Collector'a ulaşıldı", "✓ Coremetry'ye ulaşıldı", "✓ Servis kuruldu", "✓ Veri gidiyor", "Kurulum tamam")
	waitSink(t, sinkOut, 0, []string{"system.memory.utilization"}, 10*time.Second)
	delivering := func(a opamptest.Agent) bool {
		return a.Connected && a.Health.GetHealthy() && a.Health.GetComponentHealthMap()[control.ComponentDelivery].GetStatus() == control.DeliveryOK
	}
	waitAgent(t, srv, "registered and delivering", time.Minute, delivering)
	uid := srv.UIDs()[0]
	out, err := exec.Command("icacls.exe", data).CombinedOutput()
	if w := icaclsNonAdminWrite(string(out)); err != nil || len(w) > 0 || strings.Contains(string(out), `BUILTIN\Users:`) {
		t.Errorf("data dir with the token: %v\n%s", err, out)
	}

	install(first, 0, "zaten kurulu ve güncel")

	second := pack("second", "\nnext")
	install(second, 0, "Coremetry ajanı yükseltiliyor", "✓ Mevcut ayarlar korunuyor", "✓ Yeni sürüm çalışıyor", "✓ Veri gidiyor", "Yükseltme tamam")
	exe := installedExePath(installDir)
	if fileSHA256(t, exe) != fileSHA256(t, filepath.Join(second, ExeName)) {
		t.Error("the service still has the old file")
	}
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Error("old file left behind")
	}
	waitAgent(t, srv, "the same agent after the upgrade", time.Minute, delivering)
	if ids := srv.UIDs(); len(ids) != 1 || ids[0] != uid {
		t.Errorf("agents %v, want only %s", ids, uid)
	}
	m, s, err := openAgentService()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.Query(); err != nil || st.State != svc.Running {
		t.Errorf("service %v (%v)", st.State, err)
	}
	if c, err := s.Config(); err != nil || c.StartType != mgr.StartAutomatic {
		t.Errorf("start type %v (%v)", c.StartType, err)
	}
	s.Close()
	_ = m.Disconnect()
	if out, err := exec.Command(exe, "version").CombinedOutput(); err != nil {
		t.Errorf("version: %v %s", err, out)
	}
	if out, err := exec.Command(agent, "uninstall").CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v: %s", err, out)
	}
}

// itCertificate — a CA and a certificate for localhost signed by it.
func itCertificate(t *testing.T) (ca, cert, key string) {
	t.Helper()
	newKey := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	sign := func(tpl, parent *x509.Certificate, pub *ecdsa.PrivateKey, by *ecdsa.PrivateKey) string {
		tpl.NotBefore, tpl.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(24*time.Hour)
		der, err := x509.CreateCertificate(rand.Reader, tpl, parent, &pub.PublicKey, by)
		if err != nil {
			t.Fatal(err)
		}
		return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	}
	caKey, leafKey := newKey(), newKey()
	root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Example Test CA"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	ca = sign(root, root, caKey, caKey)
	cert = sign(&x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}, root, leafKey, caKey)
	der, err := x509.MarshalPKCS8PrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	return ca, cert, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
