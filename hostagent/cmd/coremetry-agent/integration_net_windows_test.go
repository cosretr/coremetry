//go:build windows && integration

package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

// TestWindowsServiceNetTracing is package svctrace against real Windows
// services that run .NET Framework. It installs services, so it is for a
// throwaway server without IIS tracing (CI job hostagent-windows-net). Needs
// CMA_IT_NET_AGENT, a coremetry-agent.exe built with -tags dotnetauto, else it
// skips. CMA_IT_NET_SQL=1: LocalDB is there, look at the SQL steps as well.
//
// It also measures what the agent relies on: a service is traced without
// anything in the global assembly cache.
func TestWindowsServiceNetTracing(t *testing.T) {
	agent, sql := os.Getenv("CMA_IT_NET_AGENT"), os.Getenv("CMA_IT_NET_SQL") == "1"
	if agent == "" {
		t.Skip("CMA_IT_NET_AGENT not set")
	}
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryNet")
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	w := &javaIT{t: t, base: base, m: m, ports: map[string]int{nBilling: 8401, nLegacy: 8402, nCrash: 8403, nOwn: 8404, nProfiled: 8405, nOther: 8406}}
	w.call = w.hitNet
	installed := installedExePath(filepath.Join(base, "app"))
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command(installed, "services").CombinedOutput()
			t.Logf("services:\n%s", out)
			b, _ := os.ReadFile(filepath.Join(base, "logs", "agent.log"))
			t.Logf("agent.log:\n%s", b)
			out, _ = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				`Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='Service Control Manager'} -MaxEvents 60 -ErrorAction SilentlyContinue | Format-List TimeCreated,Id,Message; `+
					`Get-WinEvent -FilterHashtable @{LogName='Application';ProviderName='.NET Runtime','Application Error'} -MaxEvents 20 -ErrorAction SilentlyContinue | Format-List TimeCreated,Id,Message`).CombinedOutput()
			t.Logf("event log:\n%s", out)
		}
		forceRemove(t)
		for n := range w.ports {
			_ = exec.Command("sc.exe", "failure", n, "reset=", "0", "actions=", "").Run()
			_ = exec.Command("sc.exe", "stop", n).Run()
			_ = exec.Command("sc.exe", "delete", n).Run()
		}
	})

	w.program(nBilling, "x64", "")
	w.program(nLegacy, "x86", "")
	w.program(nCrash, "x64", "crash")
	w.program(nOwn, "x64", "")
	w.program(nProfiled, "x64", "")
	w.program(nOther, "x64", "")
	w.ownLibrary(nOwn)
	w.setEnv(nBilling, "IT_REGION=tr", "IT_EMPTY=")
	w.setEnv(nProfiled, "COR_ENABLE_PROFILING=0", "COR_PROFILER={00000000-0000-0000-0000-000000000001}")
	// Windows starts it again by itself, as administrators set it up.
	if out, err := exec.Command("sc.exe", "failure", nCrash, "reset=", "86400", "actions=", "restart/5000/restart/5000/restart/5000").CombinedOutput(); err != nil {
		t.Fatalf("sc failure: %v: %s", err, out)
	}
	for n := range w.ports {
		w.start(n)
	}
	if sql { // its first start creates the database
		for end := time.Now().Add(4 * time.Minute); ; time.Sleep(5 * time.Second) {
			answer, err := w.say(nBilling, "sql")
			if err == nil && answer == "ok" {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("no database: %.3000s %v\nSQL Server:\n%s", answer, err, sqlLogs())
			}
		}
	}
	before, pids := w.envs(), w.pids()
	if before[nLegacy] != nil || before[nBilling] == nil {
		t.Fatalf("before: %q", before)
	}
	if got := inCache(t); len(got) > 0 {
		t.Fatalf("the global assembly cache has OpenTelemetry already, this test would prove nothing: %q", got)
	}
	sink := startTraceSink(t)

	cfgPath := filepath.Join(base, "data", "agent.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\nservice_tracing:\n  services: [%s]\n  service_names: {%s: %s}\n",
		traceSinkAddr, itEnv, filepath.Join(base, "data", "state"), strings.Join([]string{nBilling, nLegacy, nCrash, nOwn, nProfiled}, ", "), nBilling, sqlService))
	run := func(exe string, args ...string) string {
		t.Helper()
		out, err := exec.Command(exe, args...).CombinedOutput()
		t.Logf("%s:\n%s", strings.Join(args, " "), out)
		if err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
		return string(out)
	}

	// 1. Installed and started: written where it is wanted, nothing restarted.
	run(agent, "install", "-config", cfgPath, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"))
	w.same("install", before, w.envs(), nBilling, nLegacy, nCrash, nOwn, nProfiled, nOther)
	run(installed, "enable")
	for _, n := range []string{nBilling, nLegacy, nCrash} {
		w.waitState(installed, n, "bekleyen-restart")
	}
	for _, n := range []string{nOwn, nProfiled} {
		w.waitState(installed, n, "izlenemez")
	}
	w.waitState(installed, nOther, "ilmedi")
	w.waitState(installed, nOther, ".NET Framework 4.")
	run(installed, "check", "-config", cfgPath)
	time.Sleep(10 * time.Second)
	w.samePIDs("agent start", pids)
	w.same("the ones that cannot be traced", before, w.envs(), nOwn, nProfiled, nOther)
	t.Logf("RESULT no process has changed: %v", pids)

	// 2. Restarted by hand, 64 and 32 bit send traces, without the cache.
	for n, service := range map[string]string{nBilling: sqlService, nLegacy: "itlegacy"} {
		began := time.Now()
		w.restart(n)
		_, name, region := w.hit(n)
		t.Logf("RESULT %s answers %s after its restart with tracing", n, time.Since(began).Round(100*time.Millisecond))
		if name != service || n == nBilling && region != "tr" {
			t.Errorf("%s: OTEL_SERVICE_NAME %q, IT_REGION %q", n, name, region)
		}
		w.waitState(installed, n, "aktif")
		sink.wait(t, service, n, func() { w.hit(n) })
		t.Logf("RESULT %s sends spans as %s", n, service)
	}
	w.steps(sink, sql)
	if got := inCache(t); len(got) > 0 {
		t.Errorf("a service must not bring anything into the global assembly cache: %q", got)
	} else {
		t.Log("RESULT traced without anything in the global assembly cache")
	}

	// 3. A service that ends as soon as the profiler is asked for. Windows
	// starts it again; the agent does nothing but take its part out.
	began := time.Now()
	w.restart(nCrash)
	for end := time.Now().Add(time.Minute); !bytes.Equal(w.envs()[nCrash], before[nCrash]); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s still has the variables", nCrash)
		}
	}
	t.Logf("RESULT %s crashed; its registry value was back to what it was after %s", nCrash, time.Since(began).Round(100*time.Millisecond))
	if _, name, _ := w.hit(nCrash); name != "" {
		t.Errorf("%s runs with OTEL_SERVICE_NAME = %q", nCrash, name)
	}
	w.waitState(installed, nCrash, "geri-al")
	time.Sleep(40 * time.Second) // a round of the first start of the others
	w.same("later rounds", before, w.envs(), nCrash)

	// 4. disable: byte for byte, and nothing restarted. enable: there again.
	pids = w.pids()
	run(installed, "disable")
	w.same("disable", before, w.envs(), nBilling, nLegacy, nCrash, nOwn, nProfiled, nOther)
	w.samePIDs("disable", pids)
	t.Log("RESULT after disable every service has the same registry bytes as before")
	run(installed, "enable")
	for _, n := range []string{nBilling, nLegacy} {
		w.waitNet(n)
	}
	w.same("disable and enable", before, w.envs(), nCrash)

	// 5. Somebody adds a variable of their own; uninstall leaves it.
	w.setEnv(nLegacy, append(w.list(nLegacy), "IT_ADDED=1")...)
	run(installed, "uninstall")
	w.same("uninstall", before, w.envs(), nBilling, nCrash, nOwn, nProfiled, nOther)
	w.samePIDs("uninstall", pids)
	if got := w.list(nLegacy); !slices.Equal(got, []string{"IT_ADDED=1"}) {
		t.Errorf("%s after uninstall: %q", nLegacy, got)
	}
	for _, n := range []string{nBilling, nLegacy} {
		w.restart(n)
		if _, name, _ := w.hit(n); name != "" {
			t.Errorf("%s still has OTEL_SERVICE_NAME = %q", n, name)
		}
	}
}

// The services of the test.
const (
	nBilling  = "itBilling"  // 64 bit, has variables of its own
	nLegacy   = "itLegacy"   // 32 bit
	nCrash    = "itNetCrash" // ends when it is started with a profiler
	nOwn      = "itNetOwn"   // chosen, brings its own OpenTelemetry
	nProfiled = "itProfiled" // chosen, has a profiler of its own
	nOther    = "itNetOther" // never chosen
)

// itNet is a service as many are: WCF in a program of its own, which calls
// another server and a database.
const itNet = `using System; using System.Data.SqlClient; using System.Diagnostics; using System.Net; using System.ServiceModel; using System.ServiceProcess;
[ServiceContract(Namespace = "urn:coremetry:it")] public interface IIt {
  [OperationContract(Action = "urn:coremetry:it:say", ReplyAction = "urn:coremetry:it:said")] string Say(string what);
}
public class It : IIt {
  public string Say(string what) {
    if (what == "sql") {
      try {
        using (var c = new SqlConnection("` + sqlConn + `")) {
          c.Open();
          new SqlCommand("select name from sys.objects where name <> '` + sqlSecret + `'", c).ExecuteScalar();
        }
        return "ok";
      } catch (Exception e) { return e.ToString(); }
    }
    try {
      var r = (HttpWebRequest)WebRequest.Create("http://` + traceSinkAddr + `/called"); r.Proxy = null; r.Timeout = 5000;
      using (r.GetResponse()) { }
    } catch (WebException) { }
    return Process.GetCurrentProcess().Id + "|" + Environment.GetEnvironmentVariable("OTEL_SERVICE_NAME") + "|" + Environment.GetEnvironmentVariable("IT_REGION");
  }
}
public class ItService : ServiceBase {
  readonly string[] args; ServiceHost host;
  ItService(string[] a) { args = a; }
  static void Main(string[] a) { Run(new ItService(a)); }
  protected override void OnStart(string[] a) {
    if (args.Length > 1 && Environment.GetEnvironmentVariable("COR_PROFILER") != null) Environment.Exit(3);
    host = new ServiceHost(typeof(It), new Uri("http://127.0.0.1:" + args[0] + "/"));
    host.AddServiceEndpoint(typeof(IIt), new BasicHttpBinding(), "");
    host.Open();
  }
  protected override void OnStop() { if (host != null) host.Close(); }
}
`

// program compiles the service with the compiler of Windows and registers it.
func (w *javaIT) program(name, platform, mode string) {
	w.t.Helper()
	dir := filepath.Join(w.base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	src, exe := filepath.Join(w.base, "it.cs"), filepath.Join(dir, name+".exe")
	writeFile(w.t, src, itNet)
	w.tool(dir, filepath.Join(os.Getenv("windir"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`), nil,
		"/nologo", "/target:exe", "/platform:"+platform, "/out:"+exe, "/r:System.Data.dll", "/r:System.ServiceModel.dll", "/r:System.ServiceProcess.dll", src)
	args := []string{fmt.Sprint(w.ports[name])}
	if mode != "" {
		args = append(args, mode)
	}
	s, err := w.m.CreateService(name, exe, mgr.Config{DisplayName: name + " Display", StartType: mgr.StartManual}, args...)
	if err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
	_ = s.Close()
}

// ownLibrary puts an OpenTelemetry next to the program, as an application that
// does its own tracing has one. Only its identity matters, nothing loads it.
func (w *javaIT) ownLibrary(name string) {
	w.t.Helper()
	src, key := filepath.Join(w.base, "own.cs"), filepath.Join(w.base, "own.snk")
	writeFile(w.t, src, ownSource)
	if err := os.WriteFile(key, asmtest.Key, 0o600); err != nil {
		w.t.Fatal(err)
	}
	w.tool(w.base, filepath.Join(os.Getenv("windir"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`), nil,
		"/nologo", "/target:library", "/delaysign+", "/keyfile:"+key, "/out:"+filepath.Join(w.base, name, "OpenTelemetry.dll"), src)
}

// say is one SOAP call.
func (w *javaIT) say(name, what string) (string, error) {
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/", w.ports[name]), strings.NewReader(
		`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><Say xmlns="urn:coremetry:it"><what>`+what+`</what></Say></s:Body></s:Envelope>`))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `"urn:coremetry:it:say"`)
	resp, err := (&http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var x struct {
		Result string `xml:"Body>SayResponse>SayResult"`
	}
	if err := xml.Unmarshal(b, &x); err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %w: %.2000s", resp.Status, err, b)
	}
	return x.Result, nil
}

// hitNet — the process that answers, OTEL_SERVICE_NAME and IT_REGION.
func (w *javaIT) hitNet(name string) (pid, service, region string) {
	w.t.Helper()
	var last error
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		answer, err := w.say(name, "hello")
		if p := strings.Split(answer, "|"); err == nil && len(p) == 3 {
			return p[0], p[1], p[2]
		}
		last = err
	}
	w.t.Fatalf("%s does not answer: %v", name, last)
	return "", "", ""
}

func (w *javaIT) waitNet(name string) {
	w.t.Helper()
	for end := time.Now().Add(2 * time.Minute); !strings.Contains(text(w.envs()[name]), "OpenTelemetry.AutoInstrumentation.Native.dll"); time.Sleep(time.Second) {
		if time.Now().After(end) {
			w.t.Fatalf("%s is not written", name)
		}
	}
}

// steps — which kinds of span nBilling sends: the incoming WCF call, the
// outgoing HTTP call, the query with its text and without the value in it.
func (w *javaIT) steps(sink *traceSink, sql bool) {
	w.t.Helper()
	const query = "select name from sys.objects where name <> ?"
	var server, client, text bool
	var scopes []string
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end) && !(server && client && (text || !sql)); time.Sleep(2 * time.Second) {
		w.hit(nBilling)
		if sql {
			if answer, err := w.say(nBilling, "sql"); err != nil || answer != "ok" {
				w.t.Fatalf("sql: %.3000s %v", answer, err)
			}
		}
		sink.mu.Lock()
		for _, s := range sink.sql {
			server = server || s.kind == ptrace.SpanKindServer
			client = client || s.kind == ptrace.SpanKindClient && !strings.HasSuffix(s.scope, ".SqlClient")
			text = text || s.text == query
			if k := s.scope + " " + s.kind.String(); !slices.Contains(scopes, k) {
				scopes = append(scopes, k)
			}
			for _, v := range s.all {
				if strings.Contains(v, sqlSecret) {
					w.t.Errorf("a value of the query left the server: %s", v)
				}
			}
		}
		sink.mu.Unlock()
	}
	w.t.Logf("RESULT without the global assembly cache: incoming WCF %v, outgoing HTTP %v, SQL text %v (asked %v); %q", server, client, text, sql, scopes)
	if !server || !client || sql && !text {
		w.t.Error("a kind of span is missing: does the service need the global assembly cache?")
	}
}

// inCache — what the global assembly cache has of our package.
func inCache(t *testing.T) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(os.Getenv("windir"), `Microsoft.NET\assembly\GAC_*\OpenTelemetry*`))
	if err != nil {
		t.Fatal(err)
	}
	return got
}
