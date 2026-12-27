//go:build windows && integration

package main

import (
	"bytes"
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

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
)

// TestWindowsPackageInstall — the one command from an unpacked Coremetry
// package: refused while the Collector is down, installed, unchanged when run
// again, upgraded from a second package, uninstalled. TLS with an own CA.
// With CMA_IT_IIS=1 it makes application pools without a process and chooses
// them with flags; the agent must be built with -tags dotnetauto then. The
// questions themselves need a console: package_pools_test.go.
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

	// The texts are matched letter for letter: redirected output is in the
	// code page of the console, if there is one (screen.go).
	if cp, err := windows.GetConsoleOutputCP(); err == nil && cp != 0 {
		if err := windows.SetConsoleOutputCP(65001); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = windows.SetConsoleOutputCP(cp) })
	}
	const poolA, poolB = "itPackage", "it package b"
	iis := os.Getenv("CMA_IT_IIS") == "1"
	if iis {
		for _, p := range []string{poolA, poolB} {
			if out, err := exec.Command(appcmdPath(), "add", "apppool", "/name:"+p, "/managedRuntimeVersion:v4.0").CombinedOutput(); err != nil {
				t.Fatalf("appcmd: %v: %s", err, out)
			}
			t.Cleanup(func() { _ = exec.Command(appcmdPath(), "delete", "apppool", "/apppool.name:"+p).Run() })
		}
	}
	pools := &iisIT{t: t}
	var before []byte
	if iis {
		before = pools.config()
	}
	agentYAML := filepath.Join(data, "agent.yaml")
	yaml := func() string {
		t.Helper()
		b, err := os.ReadFile(agentYAML)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// The service or the command writes it within one round.
	waitName := func(pool, service string) {
		t.Helper()
		for end := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
			got := pools.pool(pool).Env["OTEL_SERVICE_NAME"]
			if got == service {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s has the service name %q, want %q", pool, got, service)
			}
		}
	}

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
	installWith := func(dir string, flags []string, code int, want ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(dir, ExeName), append([]string{"install", "-dir", installDir, "-log-dir", logDir}, flags...)...)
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
	install := func(dir string, code int, want ...string) { t.Helper(); installWith(dir, nil, code, want...) }
	nothing := func(when string) {
		t.Helper()
		if a, err := installedAgent(); err != nil || a != nil {
			t.Fatalf("%s: service %+v (%v)", when, a, err)
		}
		if _, err := os.Stat(data); !os.IsNotExist(err) {
			t.Fatalf("%s: data dir left behind", when)
		}
		if iis && !bytes.Equal(pools.config(), before) {
			t.Fatalf("%s: applicationHost.config changed", when)
		}
	}

	first := pack("first", "")
	installWith(first, []string{"-iis-pools", "all"}, 1, "✗ Collector'a ulaşılamadı", "Sunucuda hiçbir şey değişmedi")
	nothing("the Collector is down")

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

	installWith(first, []string{"-iis-pools", "itNoSuchPool"}, 1, "itNoSuchPool", "Sunucuda hiçbir şey değişmedi")
	nothing("a pool that is not there")

	// No flag and no console: no question, no pool, and how to do it later.
	says := []string{"✓ Collector'a ulaşıldı", "✓ Coremetry'ye ulaşıldı", "✓ Servis kuruldu", "✓ Veri gidiyor", "Kurulum tamam"}
	if iis {
		says = append(says, "hiçbiri izlenmeyecek", "pools select")
	}
	install(first, 0, says...)
	if strings.Contains(yaml(), "tracing:") {
		t.Errorf("a pool was chosen by itself:\n%s", yaml())
	}
	if iis && !bytes.Equal(pools.config(), before) {
		t.Error("applicationHost.config changed although nobody chose a pool")
	}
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

	exe := installedExePath(installDir)
	upgraded := []string{"Coremetry ajanı yükseltiliyor", "✓ Mevcut ayarlar korunuyor", "✓ Yeni sürüm çalışıyor", "✓ Veri gidiyor", "Yükseltme tamam"}
	if iis {
		// The same command with a flag chooses, on the running agent. Then the
		// pool gets a name, as the question about it would write it.
		installWith(first, []string{"-iis-pools", poolA}, 0, "zaten kurulu ve güncel", poolA+": ")
		waitName(poolA, "itpackage")
		if err := os.WriteFile(agentYAML, []byte(strings.TrimRight(yaml(), "\r\n")+"\n  service_names:\n    "+poolA+": it-package\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(exe, "pools", "select", "-iis-pools", poolA+","+poolB).CombinedOutput(); err != nil {
			t.Fatalf("pools select: %v: %s", err, out)
		}
		waitName(poolA, "it-package")
		upgraded = append(upgraded, "seçim korunuyor ("+poolA+", "+poolB+")")
	}
	kept := yaml()

	// As an older version registered it: no restart after an error.
	service := func(f func(*mgr.Service)) {
		t.Helper()
		m, s, err := openAgentService()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { s.Close(); _ = m.Disconnect() }()
		f(s)
	}
	service(func(s *mgr.Service) {
		if err := s.SetRecoveryActionsOnNonCrashFailures(false); err != nil {
			t.Fatal(err)
		}
	})

	second := pack("second", "\nnext")
	install(second, 0, upgraded...)
	if yaml() != kept {
		t.Errorf("agent.yaml after the upgrade:\n%s\nwas\n%s", yaml(), kept)
	}
	if iis {
		waitName(poolA, "it-package")
		if pools.pool(poolB).Env["COR_ENABLE_PROFILING"] != "1" {
			t.Errorf("%s lost its variables in the upgrade", poolB)
		}
		// Another choice is refused aloud, and the agent runs on.
		installWith(second, []string{"-iis-pools", "none"}, 1, "zaten kurulu ve güncel", "Ajan kurulu ve çalışıyor", "seçim korundu")
		if yaml() != kept {
			t.Errorf("agent.yaml after a refused choice:\n%s", yaml())
		}
	}
	service(func(s *mgr.Service) { checkRecovery(t, s) })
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
	if iis && !bytes.Equal(pools.config(), before) { // no process: nothing waits for a restart
		t.Errorf("applicationHost.config is not what it was:\n%s", pools.config())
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
