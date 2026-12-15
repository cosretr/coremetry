//go:build windows && integration

// Windows integration test (CI job hostagent-windows-it, windows-2022 runner,
// admin). It drives the built agent end to end the way an operator would:
//
//	install (virtual account + group/ACL grants) → SCM start → the agent
//	starts the real otelcol-contrib → metrics and event logs reach a local
//	OTLP sink (plus one app span sent to the agent's local OTLP receiver)
//	→ disable (kill switch) → enable → uninstall while running.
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
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	itSinkAddr = "127.0.0.1:14317"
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

	// 2. Agent config pointing at the sink.
	cfgPath := filepath.Join(agentDir, "agent.yaml")
	writeFile(t, cfgPath, fmt.Sprintf(`gateway:
  endpoint: %s
  insecure: true
environment: %s
collector:
  path: %s
receivers:
  collection_interval: 10s
`, itSinkAddr, itEnv, collector))
	if out, err := exec.Command(agent, "check", "-config", cfgPath).CombinedOutput(); err != nil {
		t.Fatalf("check: %v: %s", err, out)
	}

	// 3. Install with the default (virtual) account.
	t.Cleanup(func() { forceRemove(t) })
	if out, err := exec.Command(agent, "install", "-config", cfgPath).CombinedOutput(); err != nil {
		t.Fatalf("install: %v: %s", err, out)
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
	if !strings.EqualFold(sc.ServiceStartName, DefaultAccount) {
		t.Errorf("service account = %q, want %q", sc.ServiceStartName, DefaultAccount)
	}
	if sc.StartType != mgr.StartAutomatic || !sc.DelayedAutoStart {
		t.Errorf("start type = %d delayed=%v, want automatic (delayed)", sc.StartType, sc.DelayedAutoStart)
	}
	if ra, err := s.RecoveryActions(); err != nil || len(ra) != 3 {
		t.Errorf("recovery actions = %v (%v), want 3 restarts", ra, err)
	}
	for _, sid := range []string{sidPerfMonitorUsers, sidEventLogReaders} {
		out := powershell(t, fmt.Sprintf(`(Get-LocalGroupMember -SID '%s' | ForEach-Object Name) -join ';'`, sid))
		if !strings.Contains(strings.ToLower(out), strings.ToLower(DefaultAccount)) {
			t.Errorf("group %s members %q lack %s", sid, out, DefaultAccount)
		}
	}
	acl, _ := exec.Command("icacls.exe", agentDir).CombinedOutput()
	if !strings.Contains(strings.ToLower(string(acl)), strings.ToLower(DefaultAccount)+":(oi)(ci)(m)") {
		t.Errorf("data dir ACL lacks Modify for %s:\n%s", DefaultAccount, acl)
	}

	// 4. Start under the SCM.
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	waitState(t, s, svc.Running, 60*time.Second)
	if n := collectorCount(t); n < 2 { // sink + the agent's child
		t.Errorf("otelcol-contrib processes = %d after start, want 2", n)
	}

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
	if out := powershell(t, `(Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='`+ServiceName+`';Id=1000} -MaxEvents 1 -ErrorAction SilentlyContinue | Measure-Object).Count`); strings.TrimSpace(out) != "1" {
		t.Errorf("no 'started' event (id 1000) from %s in the Application log", ServiceName)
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
	if out, err := exec.Command(agent, "uninstall").CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v: %s", err, out)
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
