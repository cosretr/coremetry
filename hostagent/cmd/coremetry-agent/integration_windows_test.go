//go:build windows && integration

// Windows integration test (CI job hostagent-windows-it, windows-2022 runner,
// admin). It drives the built agent end to end the way an operator would:
//
//	install (LocalSystem, like OneAgent; binary copied to the -dir,
//	install / data / -log-dir DACLs locked down) → SCM start → the agent
//	starts the real otelcol-contrib → metrics and event logs reach a local
//	OTLP sink (plus one app span sent to the agent's local OTLP receiver)
//	→ the agent registers with an in-process OpAMP server (host.id from the
//	registry) → a wrong collector.sha256 keeps the Collector from starting,
//	the right one starts it again → the agent applies an intent, refuses a
//	bad one, is switched off and on from remote → collector.path is removed:
//	the built-in Collector takes over with the same data and host identity →
//	an event written while the service is stopped arrives after the start,
//	also past a damaged position file and a cleared log → a taken OTLP port
//	stops only the OTLP receiver →
//	disable (kill switch) → enable → an unreadable config ends the service,
//	Windows starts it again → uninstall while running.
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
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/collectorcfg"
	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/control"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/opamptest"
)

const (
	itSinkAddr  = "127.0.0.1:14317"
	itOpAMPAddr = "127.0.0.1:14320"
	itToken     = "cma_00000000000000000000000000000000000000000000000000000000000000aa"
	itEnv       = "it"

	itBrokenService = "CoremetryItBroken"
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
	srv := startOpAMP(t, itToken)
	tokenFile := filepath.Join(agentDir, "opamp-token")
	writeFile(t, tokenFile, itToken+"\r\n")
	// Install dir and log dir come from -dir / -log-dir (operator
	// 2026-12-16 layout: D:\ apps, E:\ logs); the test keeps both under its
	// own root on the system drive and does not rely on D: / E:.
	itInstallDir, itLogDir := filepath.Join(base, "install"), filepath.Join(base, "logs")
	builtIn := false // step 6d: no collector.path
	agentCfg := func(pin, logDir string) string {
		y := fmt.Sprintf(`gateway:
  endpoint: %s
  insecure: true
environment: %s
`, itSinkAddr, itEnv)
		if !builtIn {
			y += "collector:\n  path: " + collector + "\n"
		}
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
		y += fmt.Sprintf("opamp:\n  endpoint: http://%s\n  insecure: true\n  token_file: '%s'\n  fleet: it-fleet\n", itOpAMPAddr, tokenFile)
		y += "receivers:\n  collection_interval: 10s\n  logs: on\n"
		if builtIn {
			y += "  connections: on\n"
		}
		return y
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
	checkRecovery(t, s)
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
	writeEvent(t, marker)
	// An application on this host sends a span to the agent's local OTLP
	// receiver (127.0.0.1:4318); it must reach the sink through the agent.
	spanName := fmt.Sprintf("coremetry-it-span-%d", time.Now().UnixNano()) // distinct from the event log marker
	postSpan(t, "http://127.0.0.1:4318/v1/traces", spanName, 60*time.Second)
	want := []string{"system.cpu.time", "windows.system.processor_queue_length",
		`"deployment.environment.name"`, marker, spanName, `"coremetry-it-app"`}
	if wantIIS {
		want = append(want, `"iis.`)
	}
	waitSink(t, sinkOut, 0, want, 3*time.Minute)

	// 6. The agent wrote its own "started" event.
	// The text is matched too: an ID outside EventCreate.exe's 1..1000
	// renders without it (evlog.go).
	if out := powershell(t, fmt.Sprintf(`(Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='%s';Id=%d} -MaxEvents 5 -ErrorAction SilentlyContinue | Where-Object { $_.Message -like '*coremetry-agent*started*' } | Measure-Object).Count`, ServiceName, evlog.IDStarted)); strings.TrimSpace(out) == "0" {
		t.Errorf("no readable 'started' event (id %d) from %s in the Application log", evlog.IDStarted, ServiceName)
	}

	// 6a. The agent registered: identity from the registry, the Collector's
	// version, its config and a healthy report.
	guid := strings.TrimSpace(powershell(t, `(Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Cryptography').MachineGuid`))
	a := waitAgent(t, srv, "connected, Collector running", time.Minute, func(a opamptest.Agent) bool {
		return a.Connected && opampCollector(a) == "running" && a.Health.GetHealthy() && strings.Contains(a.Effective, "windowsperfcounters")
	})
	if guid == "" {
		t.Error("no MachineGuid")
	}
	for k, v := range map[string]string{"host.id": guid, "os.type": "windows", "coremetry.agent.kind": "windows-agent",
		"coremetry.fleet": "it-fleet", "deployment.environment.name": itEnv} {
		if a.Description[k] != v {
			t.Errorf("opamp %s = %q, want %q", k, a.Description[k], v)
		}
	}
	if !strings.HasPrefix(a.Description["os.description"], "Windows Server 2022") || a.Description["coremetry.package.otelcol.version"] == "" {
		t.Errorf("opamp description: %v", a.Description)
	}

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
	waitAgent(t, srv, "the refused start is visible", time.Minute, func(a opamptest.Agent) bool {
		return !a.Health.GetHealthy() && strings.Contains(a.Health.GetLastError(), "sha256 mismatch")
	})
	writeFile(t, cfgPath, agentCfg(sum, itLogDir))
	restartService(t, s)
	waitCollectors(t, 2, 60*time.Second)

	// 6c. Management from Coremetry, same instance uid as before the restarts.
	waitAgent(t, srv, "connected again, Collector running", time.Minute, func(a opamptest.Agent) bool {
		return a.Connected && opampCollector(a) == "running"
	})
	// A good intent: the real Collector validates and runs it.
	good := srv.Publish(map[string]string{"40-fleet-it.yaml": "collection_interval: 20s\nreceivers:\n  windowseventlog: [Application]\n"})
	a = waitAgent(t, srv, "intent applied", 3*time.Minute, opampStatus(good, "APPLIED"))
	if !strings.Contains(a.Effective, "collection_interval: 20s") || strings.Contains(a.Effective, "channel: System") {
		t.Errorf("effective config after the intent:\n%s", a.Effective)
	}
	// A bad one changes nothing.
	bad := srv.Publish(map[string]string{"40-fleet-it.yaml": "gateway: elsewhere\n"})
	waitAgent(t, srv, "bad intent failed", time.Minute, opampStatus(bad, "FAILED"))
	if n := collectorCount(t); n != 2 {
		t.Errorf("otelcol-contrib processes = %d after a bad intent, want 2", n)
	}
	// Off and on again; the service itself keeps running and connected.
	off := srv.Publish(map[string]string{"40-fleet-it.yaml": "agent: off\n"})
	waitAgent(t, srv, "switched off", time.Minute, opampStatus(off, "APPLIED"))
	waitCollectors(t, 1, 30*time.Second)
	waitState(t, s, svc.Running, time.Second)
	on := srv.Publish(map[string]string{"40-fleet-it.yaml": "agent: on\n"})
	waitAgent(t, srv, "switched on", 3*time.Minute, opampStatus(on, "APPLIED"))
	waitCollectors(t, 2, 30*time.Second)
	for _, f := range []string{"agent.log", "otelcol.log"} {
		if b, _ := os.ReadFile(filepath.Join(itLogDir, f)); strings.Contains(string(b), itToken) {
			t.Errorf("%s contains the token", f)
		}
	}

	// 6d. Without collector.path the Collector built into the agent runs: no
	// second otelcol-contrib, the same kinds of data, the same host identity.
	// The rest of the test (disable, enable, uninstall) stays on it.
	builtIn = true
	writeFile(t, cfgPath, agentCfg("", itLogDir))
	if err := stopAndWait(s); err != nil {
		t.Fatalf("stop: %v", err)
	}
	// An automatic service that cannot start: the one it depends on has no program.
	var broken *mgr.Service
	for _, name := range []string{itBrokenService + "Base", itBrokenService} {
		c := mgr.Config{StartType: mgr.StartAutomatic, DisplayName: name + " display"}
		if broken != nil {
			c.Dependencies = []string{broken.Name}
		}
		broken, err = m.CreateService(name, filepath.Join(filepath.Dir(agent), "not-there.exe"), c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func(s *mgr.Service) func() { return func() { _ = s.Delete(); _ = s.Close() } }(broken))
	}
	if err := broken.Start(); err == nil {
		t.Fatal("a service without a program started")
	}
	old := fmt.Sprintf("coremetry-it-old-%d", time.Now().UnixNano())
	writeEvent(t, old) // no position is saved yet: a first start begins at now
	startService(t, s)
	waitCollectors(t, 1, 30*time.Second)
	a = waitAgent(t, srv, "the built-in Collector runs", 2*time.Minute, func(a opamptest.Agent) bool {
		return a.Connected && a.Health.GetHealthy() && opampCollector(a) == "running" && !strings.Contains(a.Effective, "resourcedetection")
	})
	if a.Description["coremetry.package.otelcol.version"] == "" {
		t.Errorf("no version of the built-in Collector: %v", a.Description)
	}
	if n := processCount(t, "coremetry-agent.exe"); n != 2 { // service + its Collector
		t.Errorf("coremetry-agent processes = %d, want 2", n)
	}
	size, err := os.Stat(sinkOut)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(15 * time.Second) // let windowseventlog subscribe
	marker, spanName = marker+"-built-in", spanName+"-built-in"
	writeEvent(t, marker)
	postSpan(t, "http://127.0.0.1:4318/v1/traces", spanName, 60*time.Second)
	machine, _ := os.Hostname()
	want = []string{"system.cpu.utilization", "system.memory.utilization", "windows.system.processor_queue_length", marker, spanName,
		`{"key":"service.name","value":{"stringValue":"` + machine + `"}}`}
	if wantIIS {
		want = append(want, `"iis.`)
	}
	want = append(want, `"host.process.connections"`, `"windows.service.status"`, `"windows.service.down.time"`, `"`+itBrokenService+` display"`)
	waitSink(t, sinkOut, size.Size(), want, 3*time.Minute)
	checkServices(t, sinkOut, wantIIS)
	for _, id := range []string{guid, machine, `"os.type"`, `"deployment.environment.name"`} {
		if !strings.Contains(sinkLine(t, sinkOut, spanName), id) {
			t.Errorf("built-in Collector: %q missing next to the span", id)
		}
	}

	// 6e. An event written while the service is stopped arrives after the next
	// start; the one that arrived before does not come again.
	stopped := func(meanwhile func()) int64 {
		t.Helper()
		if err := stopAndWait(s); err != nil {
			t.Fatalf("stop: %v", err)
		}
		time.Sleep(5 * time.Second) // the sink flushes every second
		st, err := os.Stat(sinkOut)
		if err != nil {
			t.Fatal(err)
		}
		meanwhile()
		startService(t, s)
		return st.Size()
	}
	missed := fmt.Sprintf("coremetry-it-missed-%d", time.Now().UnixNano())
	from := stopped(func() { writeEvent(t, missed) })
	waitSink(t, sinkOut, from, []string{missed}, 3*time.Minute)
	time.Sleep(15 * time.Second) // a repeat could be one batch behind
	if b, err := os.ReadFile(sinkOut); err != nil {
		t.Fatal(err)
	} else if strings.Contains(string(b[from:]), marker) {
		t.Errorf("%s was sent again after the restart", marker)
	} else if strings.Contains(string(b), old) {
		t.Errorf("the first start of the built-in Collector read events from before it")
	}

	// 6f. A damaged position file and a cleared event log: metrics go on, and
	// so does the event log.
	positions := filepath.Join(agentDir, "state", collectorcfg.PositionsDir)
	from = stopped(func() {
		files, _ := filepath.Glob(filepath.Join(positions, "receiver_*"))
		if len(files) == 0 {
			t.Errorf("no position files in %s", positions)
		}
		for _, f := range files {
			writeFile(t, f, "not a database")
		}
	})
	waitSink(t, sinkOut, from, []string{"system.cpu.utilization"}, 3*time.Minute)
	time.Sleep(15 * time.Second) // let windowseventlog subscribe
	marker = fmt.Sprintf("coremetry-it-damaged-%d", time.Now().UnixNano())
	writeEvent(t, marker)
	waitSink(t, sinkOut, from, []string{marker}, 3*time.Minute)
	if files, _ := filepath.Glob(filepath.Join(positions, "*.damaged")); len(files) == 0 {
		t.Errorf("no damaged file was put aside in %s", positions)
	}
	from = stopped(func() {
		if out, err := exec.Command("wevtutil.exe", "clear-log", "Application").CombinedOutput(); err != nil {
			t.Fatalf("wevtutil: %v: %s", err, out)
		}
	})
	waitSink(t, sinkOut, from, []string{"system.cpu.utilization"}, 3*time.Minute)
	time.Sleep(15 * time.Second)
	marker = fmt.Sprintf("coremetry-it-cleared-%d", time.Now().UnixNano())
	writeEvent(t, marker)
	waitSink(t, sinkOut, from, []string{marker}, 3*time.Minute)

	// 6g. Another program has the port of the local OTLP receiver: everything
	// else is sent, the agent says what is missing, and it is made up for once
	// the port is free, without a restart.
	var other net.Listener
	from = stopped(func() {
		if other, err = net.Listen("tcp", "127.0.0.1:4317"); err != nil {
			t.Fatal(err)
		}
	})
	defer other.Close()
	want = []string{"system.cpu.utilization", "windows.system.processor_queue_length"}
	if wantIIS {
		want = append(want, `"iis.`)
	}
	waitSink(t, sinkOut, from, want, 3*time.Minute)
	waitAgent(t, srv, "the receiver that does not run is visible", time.Minute, func(a opamptest.Agent) bool {
		return opampCollector(a) == "running" && !a.Health.GetHealthy() &&
			strings.Contains(a.Health.GetComponentHealthMap()[control.ComponentReceivers].GetLastError(), "4317")
	})
	waitFileContains(t, filepath.Join(itLogDir, "agent.log"), "receiver otlp does not run", time.Minute)
	_ = other.Close()
	waitAgent(t, srv, "every receiver runs", 2*time.Minute, func(a opamptest.Agent) bool { return a.Health.GetHealthy() })
	waitFileContains(t, filepath.Join(itLogDir, "agent.log"), "receiver otlp runs again", time.Minute)
	spanName += "-port-free"
	postSpan(t, "http://127.0.0.1:4318/v1/traces", spanName, 60*time.Second)
	waitSink(t, sinkOut, from, []string{spanName}, 3*time.Minute)

	// 6h. With logs off only the selected events are sent (receivers.events, on
	// by default): Windows accepts the query and does the picking. The two
	// events differ only in their number.
	from = stopped(func() {
		writeFile(t, cfgPath, strings.Replace(agentCfg("", itLogDir), "  logs: on\n", "", 1))
	})
	waitSink(t, sinkOut, from, []string{"system.cpu.utilization"}, 3*time.Minute)
	time.Sleep(15 * time.Second) // let windowseventlog subscribe
	marker = fmt.Sprintf("coremetry-it-selected-%d", time.Now().UnixNano())
	for _, id := range []string{"1001", "1000"} {
		powershell(t, fmt.Sprintf("Write-EventLog -LogName Application -Source 'Application Error' -EntryType Error -EventId %s -Message '%s-%s'", id, marker, id))
	}
	waitSink(t, sinkOut, from, []string{marker + "-1000"}, 3*time.Minute)
	if line := sinkLine(t, sinkOut, marker+"-1000"); strings.Contains(line, marker+"-1001") || !strings.Contains(line, "coremetry.agent.kind") {
		t.Errorf("selected events:\n%s", line)
	}
	if out, err := exec.Command(agent, "check", "-config", cfgPath).CombinedOutput(); err != nil || !strings.Contains(string(out), "Windows olayları") {
		t.Errorf("check: %v: %s", err, out)
	}

	// 7. Local kill switch (operator requirement 2026-12-15): disable stops
	// the agent and its Collector and keeps the SCM from starting it again.
	if out, err := exec.Command(agent, "disable").CombinedOutput(); err != nil {
		t.Fatalf("disable: %v: %s", err, out)
	}
	waitState(t, s, svc.Stopped, 5*time.Second)
	if n := collectorCount(t); n != 1 {
		t.Errorf("otelcol-contrib processes = %d after disable, want 1 (the sink)", n)
	}
	if n := processCount(t, "coremetry-agent.exe"); n != 0 {
		t.Errorf("coremetry-agent processes = %d after disable, want 0", n)
	}
	if sc, err := s.Config(); err != nil || sc.StartType != mgr.StartDisabled {
		t.Errorf("start type after disable = %d (%v), want disabled", sc.StartType, err)
	}
	if err := s.Start(); err == nil {
		t.Errorf("a disabled service started")
	}
	// The local switch wins over the remote one.
	srv.Publish(map[string]string{"40-fleet-it.yaml": "agent: on\ncollection_interval: 30s\n"})
	time.Sleep(5 * time.Second)
	if n := collectorCount(t); n != 1 {
		t.Errorf("otelcol-contrib processes = %d: a remote intent undid the local disable", n)
	}

	// 8. enable restores automatic start and starts it again.
	if out, err := exec.Command(agent, "enable").CombinedOutput(); err != nil {
		t.Fatalf("enable: %v: %s", err, out)
	}
	waitState(t, s, svc.Running, 60*time.Second)
	if sc, err := s.Config(); err != nil || sc.StartType != mgr.StartAutomatic || !sc.DelayedAutoStart {
		t.Errorf("start type after enable = %d delayed=%v (%v), want automatic (delayed)", sc.StartType, sc.DelayedAutoStart, err)
	}

	// 8b. The agent ends itself with an error: Windows starts it again.
	kept, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := stopAndWait(s); err != nil {
		t.Fatalf("stop: %v", err)
	}
	writeFile(t, cfgPath, "no_such_key: 1\n")
	_ = s.Start() // an error or not, depending on how soon it ends
	waitState(t, s, svc.Stopped, 30*time.Second)
	if st, err := s.Query(); err != nil || st.Win32ExitCode == 0 {
		t.Errorf("exit code after an unreadable config = %d (%v), want an error", st.Win32ExitCode, err)
	}
	writeFile(t, cfgPath, string(kept))
	waitState(t, s, svc.Running, 2*time.Minute)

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
	if n := processCount(t, "coremetry-agent.exe"); n != 0 {
		t.Errorf("coremetry-agent processes = %d after uninstall, want 0", n)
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

// One command on a clean server: install creates the config folder and file
// (operator 2026-12-25), takes them back when it fails, and uses the file
// that is there the next time.
func TestWindowsServiceNewConfig(t *testing.T) {
	agent := os.Getenv("CMA_IT_AGENT")
	if agent == "" {
		t.Skip("CMA_IT_AGENT not set")
	}
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryITNew")
	t.Cleanup(func() { forceRemove(t); _ = os.RemoveAll(base) })
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	caFile := filepath.Join(base, "company.pem")
	ca := httptest.NewTLSServer(nil)
	defer ca.Close()
	writeFile(t, caFile, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Certificate().Raw})))
	run := func(data string, more ...string) (string, error) {
		args := append([]string{"install", "-config", filepath.Join(base, data, "agent.yaml"), "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs")}, more...)
		out, err := exec.Command(agent, args...).CombinedOutput()
		return string(out), err
	}
	flags := []string{"-endpoint", "localhost:4999", "-env", "prep", "-service-name", "orders-web", "-ca-file", caFile}

	// Nothing given: a file to fill in, no service.
	if out, err := run("starter"); err == nil || !strings.Contains(out, "config file created") {
		t.Fatalf("starter: %v: %s", err, out)
	}
	if out, err := run("data", flags...); err != nil {
		t.Fatalf("install: %v: %s", err, out)
	}
	cfg, err := config.Load(filepath.Join(base, "data", "agent.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServiceName != "orders-web" || cfg.Gateway.CAFile != filepath.Join(base, "data", "ca.pem") || !samePath(cfg.LogDir, filepath.Join(base, "logs")) {
		t.Errorf("config %+v", cfg)
	}
	if out, _ := exec.Command("icacls.exe", filepath.Join(base, "data")).CombinedOutput(); len(icaclsNonAdminWrite(string(out))) > 0 {
		t.Errorf("config folder writable by non-admins:\n%s", out)
	}
	if out, err := exec.Command(agent, "enable").CombinedOutput(); err != nil {
		t.Fatalf("start: %v: %s", err, out)
	}
	// The service exists: a second install fails and leaves no files behind.
	if out, err := run("other", flags...); err == nil {
		t.Errorf("second install accepted: %s", out)
	} else if _, err := os.Stat(filepath.Join(base, "other", "agent.yaml")); err == nil {
		t.Errorf("failed install left its config: %s", out)
	}
	if out, err := exec.Command(agent, "uninstall").CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v: %s", err, out)
	}
	time.Sleep(2 * time.Second) // the SCM deletes it once every handle is closed
	if out, err := run("data"); err != nil {
		t.Errorf("reinstall with the existing file: %v: %s", err, out)
	}
}

// startOpAMP listens on loopback for the rest of the test.
func startOpAMP(t *testing.T, token string) *opamptest.Server {
	t.Helper()
	srv := opamptest.New(token)
	l, err := net.Listen("tcp", itOpAMPAddr)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: srv, ConnContext: srv.ConnCtx, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { srv.Drop(); _ = hs.Close() })
	return srv
}

func waitAgent(t *testing.T, srv *opamptest.Server, what string, d time.Duration, ok func(opamptest.Agent) bool) opamptest.Agent {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		var a opamptest.Agent
		uids := srv.UIDs()
		if len(uids) == 1 {
			a, _ = srv.Get(uids[0])
		}
		if ok(a) {
			return a
		}
		if time.Now().After(deadline) {
			t.Fatalf("opamp: %s: not within %s (agents %v): %+v", what, d, uids, a)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func opampCollector(a opamptest.Agent) string {
	return a.Health.GetComponentHealthMap()[control.ComponentCollector].GetStatus()
}

func opampStatus(hash, state string) func(opamptest.Agent) bool {
	return func(a opamptest.Agent) bool {
		return len(a.Statuses) > 0 && a.Statuses[len(a.Statuses)-1] == state && hex.EncodeToString(a.Status.GetLastRemoteConfigHash()) == hash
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
	return processCount(t, "otelcol-contrib.exe")
}

func processCount(t *testing.T, image string) int {
	t.Helper()
	out, _ := exec.Command("tasklist.exe", "/FI", "IMAGENAME eq "+image, "/NH", "/FO", "CSV").CombinedOutput()
	return strings.Count(strings.ToLower(string(out)), `"`+image+`"`)
}

// sinkLine — the batch (one JSON line) that contains want.
func sinkLine(t *testing.T, path, want string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.Contains(l, want) {
			return l
		}
	}
	return ""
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

// waitSink waits until everything in want was received after offset from.
func waitSink(t *testing.T, path string, from int64, want []string, d time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var missing []string
	for {
		b, _ := os.ReadFile(path)
		b = b[min(from, int64(len(b))):]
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
	startService(t, s)
}

// checkRecovery — restarts after a crash and after an error, the last one
// not in quick succession.
func checkRecovery(t *testing.T, s *mgr.Service) {
	t.Helper()
	ra, err := s.RecoveryActions()
	if err != nil || len(ra) != 4 || ra[0].Type != mgr.ServiceRestart || ra[3].Type != mgr.ServiceRestart || ra[3].Delay != 5*time.Minute {
		t.Errorf("recovery actions = %v (%v), want 4 restarts, the last after 5 minutes", ra, err)
	}
	if on, err := s.RecoveryActionsOnNonCrashFailures(); err != nil || !on {
		t.Errorf("recovery after an error = %v (%v), want on", on, err)
	}
}

func startService(t *testing.T, s *mgr.Service) {
	t.Helper()
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitState(t, s, svc.Running, 60*time.Second)
}

// writeEvent writes one record with this text to the Application log.
func writeEvent(t *testing.T, text string) {
	t.Helper()
	if out, err := exec.Command("eventcreate.exe", "/T", "INFORMATION", "/ID", "999", "/L", "APPLICATION",
		"/SO", "CoremetryIT", "/D", text).CombinedOutput(); err != nil {
		t.Fatalf("eventcreate: %v: %s", err, out)
	}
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

// checkServices — the state of the services as the central Collector got it:
// what runs, what failed and why. Logs how many series a server makes.
func checkServices(t *testing.T, sink string, wantIIS bool) {
	t.Helper()
	b, err := os.ReadFile(sink)
	if err != nil {
		t.Fatal(err)
	}
	states, down := map[string]int64{}, map[string]map[string]string{}
	for line := range strings.Lines(string(b)) {
		if !strings.Contains(line, "windows.service.") {
			continue
		}
		md, err := (&pmetric.JSONUnmarshaler{}).UnmarshalMetrics([]byte(line))
		if err != nil {
			continue // the last line can be half written
		}
		for _, rm := range md.ResourceMetrics().All() {
			for _, sm := range rm.ScopeMetrics().All() {
				for _, m := range sm.Metrics().All() {
					if !strings.HasPrefix(m.Name(), "windows.service.") {
						continue
					}
					for _, p := range m.Gauge().DataPoints().All() {
						a := map[string]string{}
						for k, v := range p.Attributes().All() {
							a[k] = v.AsString()
						}
						if m.Name() == "windows.service.status" {
							states[a["name"]] = p.IntValue()
						} else {
							down[a["name"]] = a
						}
					}
				}
			}
		}
	}
	t.Logf("Windows services: %d state series, %d down: %v", len(states), len(down), down)
	want := map[string]int64{ServiceName: 4, "EventLog": 4, itBrokenService: 1}
	if wantIIS {
		want["W3SVC"] = 4
	}
	for name, state := range want {
		if states[name] != state {
			t.Errorf("service %s: state %d, want %d", name, states[name], state)
		}
	}
	// 1068: a service it depends on did not start.
	if d := down[itBrokenService]; d["exit_code"] != "1068" || d["ran_before"] != "false" || d["startup_mode"] != "auto_start" {
		t.Errorf("down: %v", d)
	}
	if d, ok := down[ServiceName]; ok {
		t.Errorf("the agent's own service is down: %v", d)
	}
}
