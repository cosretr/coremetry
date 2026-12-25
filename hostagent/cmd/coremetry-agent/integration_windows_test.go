//go:build windows && integration

// Windows integration test (CI job hostagent-windows-it, windows-2022 runner,
// admin). It drives the built agent end to end the way an operator would:
//
//	install (LocalSystem, like OneAgent; binary copied to the -dir,
//	install / data / -log-dir DACLs locked down) → SCM start → the agent
//	starts the real otelcol-contrib → metrics and event logs reach a local
//	OTLP sink (plus one app span sent to the agent's local OTLP receiver)
//	→ the agent registers with an OpAMP server (host.id from the registry)
//	→ a wrong collector.sha256 keeps the Collector from starting, the right
//	one starts it again → disable (kill switch) → enable → uninstall while
//	running.
//
// Needs (set by CI; the test skips without them):
//
//	CMA_IT_AGENT      built coremetry-agent.exe (in a folder the virtual
//	                  account can read, not the runner's profile)
//	CMA_IT_COLLECTOR  otelcol-contrib.exe (same)
//	CMA_IT_IIS=1      IIS is installed: expect iis.* metrics too
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-telemetry/opamp-go/protobufs"
	"github.com/open-telemetry/opamp-go/server"
	"github.com/open-telemetry/opamp-go/server/types"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
)

const (
	itSinkAddr = "127.0.0.1:14317"
	itToken    = "cma_00000000000000000000000000000000000000000000000000000000000000aa"
	itEnv      = "it"
)

func TestWindowsServiceEndToEnd(t *testing.T) {
	agent, collector := os.Getenv("CMA_IT_AGENT"), os.Getenv("CMA_IT_COLLECTOR")
	if agent == "" || collector == "" {
		t.Skip("CMA_IT_AGENT / CMA_IT_COLLECTOR not set")
	}
	wantIIS := os.Getenv("CMA_IT_IIS") == "1"

	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIT")
	agentDir, sinkDir := filepath.Join(base, "agent"), filepath.Join(base, "sink")
	for _, d := range []string{agentDir, sinkDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sinkOut := filepath.Join(sinkDir, "out.json")
	_ = os.Remove(sinkOut)

	// 1. Local OTLP sink: a second Collector writing what it receives to a file.
	sinkCfg := filepath.Join(sinkDir, "sink.yaml")
	writeFile(t, sinkCfg, fmt.Sprintf(`receivers:
  otlp:
    protocols:
      grpc:
        endpoint: %s
exporters:
  file:
    path: %s
    flush_interval: 1s
service:
  telemetry:
    metrics:
      level: none
  pipelines:
    metrics: {receivers: [otlp], exporters: [file]}
    logs: {receivers: [otlp], exporters: [file]}
    traces: {receivers: [otlp], exporters: [file]}
`, itSinkAddr, filepath.ToSlash(sinkOut)))
	sink := exec.Command(collector, "--config", sinkCfg)
	sinkLog, err := os.Create(filepath.Join(sinkDir, "sink.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer sinkLog.Close()
	sink.Stdout, sink.Stderr = sinkLog, sinkLog
	if err := sink.Start(); err != nil {
		t.Fatalf("start sink: %v", err)
	}
	t.Cleanup(func() { _ = sink.Process.Kill(); _, _ = sink.Process.Wait() })

	// 2. Agent config pointing at the sink, and at an OpAMP server that
	// stands in for Coremetry. The token file sits in the data dir, which
	// install locks down.
	cfgPath := filepath.Join(agentDir, "agent.yaml")
	opampURL, agents := startOpAMPServer(t)
	tokenFile := filepath.Join(agentDir, "opamp-token")
	writeFile(t, tokenFile, itToken+"\r\n")
	// Install dir and log dir come from -dir / -log-dir (operator
	// 2026-12-16 layout: D:\ apps, E:\ logs); the test keeps both under its
	// own root on the system drive and does not rely on D: / E:.
	itInstallDir, itLogDir := filepath.Join(base, "install"), filepath.Join(base, "logs")
	agentCfg := func(pin, logDir string) string {
		y := fmt.Sprintf(`gateway:
  endpoint: %s
  insecure: true
environment: %s
collector:
  path: %s
`, itSinkAddr, itEnv, collector)
		if pin != "" {
			y += "  sha256: " + pin + "\n"
		}
		// State under the test's data dir: the default would be
		// %ProgramData%\Coremetry\Agent (first CI run of the sha256 step,
		// 2026-12-16). log_dir is left out before install: install writes it.
		y += fmt.Sprintf("state_dir: %s\n", filepath.Join(agentDir, "state"))
		if logDir != "" {
			y += fmt.Sprintf("log_dir: '%s'\n", logDir)
		}
		y += fmt.Sprintf("opamp:\n  endpoint: %s\n  insecure: true\n  token_file: '%s'\n", opampURL, tokenFile)
		return y + "receivers:\n  collection_interval: 10s\n"
	}
	writeFile(t, cfgPath, agentCfg("", ""))
	if out, err := exec.Command(agent, "check", "-config", cfgPath).CombinedOutput(); err != nil {
		t.Fatalf("check: %v: %s", err, out)
	}

	// 3. Install with the default account (LocalSystem) into explicit dirs.
	installDir := itInstallDir
	t.Cleanup(func() { forceRemove(t); _ = os.RemoveAll(installDir); _ = os.RemoveAll(itLogDir) })
	if out, err := exec.Command(agent, "install", "-config", cfgPath, "-dir", itInstallDir, "-log-dir", itLogDir).CombinedOutput(); err != nil {
		t.Fatalf("install: %v: %s", err, out)
	}
	// The config set no log_dir: install wrote the -log-dir value into it.
	if b, err := os.ReadFile(cfgPath); err != nil {
		t.Fatal(err)
	} else if d, err := configLogDir(b); err != nil || !samePath(d, itLogDir) {
		t.Fatalf("log_dir in config after install = %q (%v), want %s\n%s", d, err, itLogDir, b)
	}
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		t.Fatalf("service not registered: %v", err)
	}
	defer s.Close()
	sc, err := s.Config()
	if err != nil {
		t.Fatal(err)
	}
	// Default account = LocalSystem (operator 2026-12-15, same as OneAgent):
	// the SCM reports it as "LocalSystem"; no group / ACL grants are made.
	if !isLocalSystem(sc.ServiceStartName) {
		t.Errorf("service account = %q, want LocalSystem", sc.ServiceStartName)
	}
	if sc.StartType != mgr.StartAutomatic || !sc.DelayedAutoStart {
		t.Errorf("start type = %d delayed=%v, want automatic (delayed)", sc.StartType, sc.DelayedAutoStart)
	}
	if ra, err := s.RecoveryActions(); err != nil || len(ra) != 3 {
		t.Errorf("recovery actions = %v (%v), want 3 restarts", ra, err)
	}
	// Hardening (operator 2026-12-16): the SCM starts the copy in the
	// install dir, and neither the install dir, the data dir nor the log
	// dir is writable by Users / Authenticated Users / Everyone.
	if want := strings.ToLower(installedExePath(itInstallDir)); !strings.Contains(strings.ToLower(sc.BinaryPathName), want) {
		t.Errorf("service binary = %q, want %q", sc.BinaryPathName, want)
	}
	for _, d := range []string{installDir, agentDir, itLogDir} {
		out, err := exec.Command("icacls.exe", d).CombinedOutput()
		if err != nil {
			t.Fatalf("icacls %s: %v: %s", d, err, out)
		}
		if w := icaclsNonAdminWrite(string(out)); len(w) > 0 {
			t.Errorf("%s writable by non-admins: %q\n%s", d, w, out)
		}
		if !strings.Contains(string(out), "BUILTIN\\Administrators:") {
			t.Errorf("%s: Administrators missing:\n%s", d, out)
		}
	}
	if out, _ := exec.Command("icacls.exe", installDir).CombinedOutput(); !strings.Contains(string(out), "BUILTIN\\Users:(OI)(CI)(RX)") {
		t.Errorf("install dir: want Users read + execute:\n%s", out)
	}

	// 4. Start under the SCM.
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitState(t, s, svc.Running, 60*time.Second)
	if n := collectorCount(t); n < 2 { // sink + the agent's child
		t.Errorf("otelcol-contrib processes = %d after start, want 2", n)
	}
	// agent.log and otelcol.log land in the -log-dir.
	waitFileContains(t, filepath.Join(itLogDir, "agent.log"), "coremetry-agent", 30*time.Second)

	// 5. Telemetry reaches the sink: host metrics, a perf counter (needs the
	// Performance Monitor Users grant), the resource attribute, an event log
	// record written after start, and IIS metrics when IIS is installed.
	marker := fmt.Sprintf("coremetry-it-%d", time.Now().UnixNano())
	time.Sleep(15 * time.Second) // let windowseventlog subscribe (start_at: end)
	if out, err := exec.Command("eventcreate.exe", "/T", "INFORMATION", "/ID", "999", "/L", "APPLICATION",
		"/SO", "CoremetryIT", "/D", marker).CombinedOutput(); err != nil {
		t.Fatalf("eventcreate: %v: %s", err, out)
	}
	// An application on this host sends a span to the agent's local OTLP
	// receiver (127.0.0.1:4318); it must reach the sink through the agent.
	spanName := fmt.Sprintf("coremetry-it-span-%d", time.Now().UnixNano()) // distinct from the event log marker
	postSpan(t, "http://127.0.0.1:4318/v1/traces", spanName, 60*time.Second)
	want := []string{"system.cpu.time", "windows.system.processor_queue_length",
		`"deployment.environment.name"`, marker, spanName, `"coremetry-it-app"`}
	if wantIIS {
		want = append(want, `"iis.`)
	}
	waitSink(t, sinkOut, want, 3*time.Minute)

	// 6. The agent wrote its own "started" event.
	// The text is matched too: an ID outside EventCreate.exe's 1..1000
	// renders without it (evlog.go).
	if out := powershell(t, fmt.Sprintf(`(Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='%s';Id=%d} -MaxEvents 5 -ErrorAction SilentlyContinue | Where-Object { $_.Message -like '*coremetry-agent*started*' } | Measure-Object).Count`, ServiceName, evlog.IDStarted)); strings.TrimSpace(out) == "0" {
		t.Errorf("no readable 'started' event (id %d) from %s in the Application log", evlog.IDStarted, ServiceName)
	}

	// 6a. The agent registered: identity from the registry, the Collector's
	// version, its config and a healthy report.
	guid := strings.TrimSpace(powershell(t, `(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Cryptography').MachineGuid`))
	waitAgent(t, agents, 60*time.Second, func(a itAgent) string {
		switch {
		case guid == "" || a.attrs["host.id"] != guid:
			return fmt.Sprintf("host.id = %q, want MachineGuid %q", a.attrs["host.id"], guid)
		case !strings.Contains(a.attrs["os.description"], "Windows Server"):
			return fmt.Sprintf("os.description = %q", a.attrs["os.description"])
		case a.attrs["coremetry.package.otelcol.version"] == "":
			return "no Collector version"
		case !strings.Contains(a.config, "windowsperfcounters"):
			return "no effective config"
		case !a.healthy:
			return "not healthy: " + a.lastError
		}
		return ""
	})

	// 6b. collector.sha256 pin: a wrong digest keeps the Collector from
	// starting (only the sink runs; agent.log and the Event Log say why); the
	// right digest starts it again.
	sum := fileSHA256(t, collector) // computed here, not with the agent's own helper
	wrong := strings.Repeat("0", 64)
	writeFile(t, cfgPath, agentCfg(wrong, itLogDir))
	restartService(t, s)
	time.Sleep(15 * time.Second)
	if n := collectorCount(t); n != 1 {
		t.Errorf("otelcol-contrib processes = %d with a wrong collector.sha256, want 1 (the sink)", n)
	}
	waitFileContains(t, filepath.Join(itLogDir, "agent.log"), "collector start refused: sha256 mismatch", 30*time.Second)
	if out := powershell(t, fmt.Sprintf(`(Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='%s';Id=%d} -MaxEvents 20 -ErrorAction SilentlyContinue | Where-Object { $_.Message -like '*sha256 mismatch*' } | Measure-Object).Count`, ServiceName, evlog.IDFatal)); strings.TrimSpace(out) == "0" {
		t.Errorf("no sha256 mismatch error (id %d) from %s in the Application log", evlog.IDFatal, ServiceName)
	}
	waitAgent(t, agents, 60*time.Second, func(a itAgent) string { // the server sees why
		if a.healthy || !strings.Contains(a.lastError, "sha256 mismatch") {
			return fmt.Sprintf("healthy=%v last_error=%q, want the refused start", a.healthy, a.lastError)
		}
		return ""
	})
	writeFile(t, cfgPath, agentCfg(sum, itLogDir))
	restartService(t, s)
	waitCollectors(t, 2, 60*time.Second)

	// 7. Local kill switch (operator requirement 2026-12-15): disable stops
	// the agent and its Collector and keeps the SCM from starting it again.
	if out, err := exec.Command(agent, "disable").CombinedOutput(); err != nil {
		t.Fatalf("disable: %v: %s", err, out)
	}
	waitState(t, s, svc.Stopped, 5*time.Second)
	if n := collectorCount(t); n != 1 {
		t.Errorf("otelcol-contrib processes = %d after disable, want 1 (the sink)", n)
	}
	if sc, err := s.Config(); err != nil || sc.StartType != mgr.StartDisabled {
		t.Errorf("start type after disable = %d (%v), want disabled", sc.StartType, err)
	}
	if err := s.Start(); err == nil {
		t.Errorf("a disabled service started")
	}

	// 8. enable restores automatic start and starts it again.
	if out, err := exec.Command(agent, "enable").CombinedOutput(); err != nil {
		t.Fatalf("enable: %v: %s", err, out)
	}
	waitState(t, s, svc.Running, 60*time.Second)
	if sc, err := s.Config(); err != nil || sc.StartType != mgr.StartAutomatic || !sc.DelayedAutoStart {
		t.Errorf("start type after enable = %d delayed=%v (%v), want automatic (delayed)", sc.StartType, sc.DelayedAutoStart, err)
	}

	// 9. Uninstall while RUNNING: it must stop first (Collector exits) and
	// then remove the service.
	s.Close()
	out, err := exec.Command(agent, "uninstall").CombinedOutput()
	if err != nil {
		t.Fatalf("uninstall: %v: %s", err, out)
	}
	// Folders stay (logs may be kept) and uninstall says where they are.
	for _, d := range []string{itInstallDir, itLogDir} {
		if !strings.Contains(strings.ToLower(string(out)), strings.ToLower(d)) {
			t.Errorf("uninstall output does not name %s:\n%s", d, out)
		}
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s removed by uninstall: %v", d, err)
		}
	}
	if n := collectorCount(t); n != 1 {
		t.Errorf("otelcol-contrib processes = %d after uninstall, want 1 (the sink)", n)
	}
	if s2, err := m.OpenService(ServiceName); err == nil {
		s2.Close()
		// deletion is deferred while a handle is open; give the SCM a moment
		time.Sleep(2 * time.Second)
		if s3, err := m.OpenService(ServiceName); err == nil {
			s3.Close()
			t.Errorf("service %s still registered after uninstall", ServiceName)
		}
	}
}

// postSpan sends one OTLP/HTTP JSON span, retrying until the agent's
// Collector listens.
func postSpan(t *testing.T, url, name string, d time.Duration) {
	t.Helper()
	now := time.Now().UnixNano()
	body := fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"coremetry-it-app"}}]},`+
		`"scopeSpans":[{"scope":{"name":"coremetry-it"},"spans":[{"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174",`+
		`"name":%q,"kind":2,"startTimeUnixNano":"%d","endTimeUnixNano":"%d"}]}]}]}`, name, now-int64(time.Millisecond), now)
	deadline := time.Now().Add(d)
	for {
		resp, err := http.Post(url, "application/json", strings.NewReader(body))
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			err = fmt.Errorf("status %s", resp.Status)
		}
		if time.Now().After(deadline) {
			t.Fatalf("post span to %s: %v", url, err)
		}
		time.Sleep(2 * time.Second)
	}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func powershell(t *testing.T, script string) string {
	t.Helper()
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		t.Fatalf("powershell %q: %v: %s", script, err, out)
	}
	return string(out)
}

func collectorCount(t *testing.T) int {
	t.Helper()
	out, _ := exec.Command("tasklist.exe", "/FI", "IMAGENAME eq otelcol-contrib.exe", "/NH", "/FO", "CSV").CombinedOutput()
	return strings.Count(strings.ToLower(string(out)), `"otelcol-contrib.exe"`)
}

func waitState(t *testing.T, s *mgr.Service, want svc.State, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		st, err := s.Query()
		if err == nil && st.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("service state = %v (%v), want %v after %s", st.State, err, want, d)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func waitSink(t *testing.T, path string, want []string, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var missing []string
	for {
		b, _ := os.ReadFile(path)
		missing = missing[:0]
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				missing = append(missing, w)
			}
		}
		if len(missing) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("sink %s after %s still lacks %q (%d bytes received)", path, d, missing, len(b))
		case <-time.After(3 * time.Second):
		}
	}
}

func fileSHA256(t *testing.T, p string) string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// restartService — stop (Collector exits with the agent), then start.
func restartService(t *testing.T, s *mgr.Service) {
	t.Helper()
	if err := stopAndWait(s); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitState(t, s, svc.Running, 60*time.Second)
}

func waitCollectors(t *testing.T, want int, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		n := collectorCount(t)
		if n == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("otelcol-contrib processes = %d after %s, want %d", n, d, want)
		}
		time.Sleep(time.Second)
	}
}

func waitFileContains(t *testing.T, path, want string, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		b, _ := os.ReadFile(path)
		if strings.Contains(string(b), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s lacks %q after %s", path, want, d)
		}
		time.Sleep(time.Second)
	}
}

// icaclsNonAdminWrite — the "principal:(rights)" entries of icacls output
// that give Users, Authenticated Users or Everyone any write right
// (English runner: icacls prints account names in the system language).
func icaclsNonAdminWrite(out string) []string {
	writeRights := map[string]bool{"F": true, "M": true, "W": true, "WD": true, "AD": true,
		"WDAC": true, "WO": true, "D": true, "DC": true, "GA": true, "GW": true, "WA": true, "WEA": true}
	var bad []string
	for _, line := range strings.Split(out, "\n") {
		for _, who := range []string{`BUILTIN\Users:`, `NT AUTHORITY\Authenticated Users:`, `Everyone:`} {
			i := strings.Index(line, who)
			if i < 0 {
				continue
			}
			rights := line[i+len(who):]
			for _, tok := range strings.FieldsFunc(rights, func(r rune) bool { return r == '(' || r == ')' || r == ',' || r == ' ' || r == '\r' }) {
				if writeRights[tok] {
					bad = append(bad, strings.TrimSpace(line[i:]))
					break
				}
			}
		}
	}
	return bad
}

// forceRemove — cleanup when a step failed half way: stop and delete.
func forceRemove(t *testing.T) {
	m, err := mgr.Connect()
	if err != nil {
		return
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State != svc.Stopped {
		_, _ = s.Control(svc.Stop)
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if st, err := s.Query(); err == nil && st.State == svc.Stopped {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	if err := s.Delete(); err != nil {
		t.Logf("cleanup delete: %v", err)
	}
}

// itAgent — what the OpAMP server knows about the agent so far.
type itAgent struct {
	attrs     map[string]string
	config    string
	healthy   bool
	lastError string
}

// startOpAMPServer — the opamp-go server on a free local port.
func startOpAMPServer(t *testing.T) (string, func() itAgent) {
	t.Helper()
	var mu sync.Mutex
	cur := itAgent{attrs: map[string]string{}}
	h, connCtx, err := server.New(nil).Attach(server.Settings{Callbacks: types.Callbacks{
		OnConnecting: func(r *http.Request) types.ConnectionResponse {
			if r.Header.Get("Authorization") != "Bearer "+itToken {
				return types.ConnectionResponse{HTTPStatusCode: http.StatusUnauthorized}
			}
			return types.ConnectionResponse{Accept: true, ConnectionCallbacks: types.ConnectionCallbacks{
				OnMessage: func(_ context.Context, _ types.Connection, m *protobufs.AgentToServer) *protobufs.ServerToAgent {
					mu.Lock()
					defer mu.Unlock()
					if d := m.GetAgentDescription(); d != nil {
						attrs := map[string]string{}
						for _, kv := range d.GetNonIdentifyingAttributes() {
							attrs[kv.GetKey()] = kv.GetValue().GetStringValue()
						}
						cur.attrs = attrs
					}
					if f := m.GetEffectiveConfig().GetConfigMap().GetConfigMap()["collector.yaml"]; f != nil {
						cur.config = string(f.GetBody())
					}
					if hl := m.GetHealth(); hl != nil {
						cur.healthy, cur.lastError = hl.GetHealthy(), hl.GetLastError()
					}
					return &protobufs.ServerToAgent{InstanceUid: m.GetInstanceUid()}
				},
			}}
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewUnstartedServer(http.HandlerFunc(h))
	hs.Config.ConnContext = connCtx
	hs.Start()
	t.Cleanup(func() { hs.CloseClientConnections(); hs.Close() })
	return hs.URL + config.OpAMPPath, func() itAgent { mu.Lock(); defer mu.Unlock(); return cur }
}

// waitAgent polls until problem returns "".
func waitAgent(t *testing.T, get func() itAgent, d time.Duration, problem func(itAgent) string) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		p := problem(get())
		if p == "" {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("opamp: %s after %s", p, d)
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
