//go:build windows && integration

package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
	"github.com/cilcenk/coremetry/hostagent/internal/hardening"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// TestWindowsServiceIISTracing is the acceptance list of
// docs/agent/iis-tracing-plan.md against a real IIS: it makes pools and
// sites and changes applicationHost.config, so it is for a throwaway server
// (CI job hostagent-windows-iis). Needs, else it skips:
//
//	CMA_IT_AGENT    coremetry-agent.exe built with -tags dotnetauto
//	CMA_IT_POOLS=1  IIS with ASP.NET 4.x is installed and may be changed
//
// It takes about 15 minutes: the recycle setting stays for five minutes after
// a write, and that is waited out twice. Texts are matched by their ASCII
// part: redirected output is in the code page of the console.
func TestWindowsServiceIISTracing(t *testing.T) {
	agent := os.Getenv("CMA_IT_AGENT")
	if agent == "" || os.Getenv("CMA_IT_POOLS") != "1" {
		t.Skip("CMA_IT_AGENT / CMA_IT_POOLS not set")
	}
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIIS")
	w := &iisIT{t: t, base: base, ports: map[string]int{orders: 8201, pay: 8202, other: 8203, foreign: 8204, crash: 8205, own: 8206, redirected: 8207, sqlPool: 8208}}
	w.provision()
	w.startSQL()
	w.joinPages()
	sink := startTraceSink(t)

	cfgPath := filepath.Join(base, "data", "agent.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	const comment = "# kept by the installer"
	writeFile(t, cfgPath, fmt.Sprintf("%s\ngateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\n",
		comment, traceSinkAddr, itEnv, filepath.Join(base, "data", "state")))
	installed := installedExePath(filepath.Join(base, "app"))
	run := func(exe string, args ...string) string {
		t.Helper()
		start := time.Now()
		cmd := exec.Command(exe, args...)
		// As from a PowerShell 7 prompt, whose modules Windows PowerShell cannot load.
		cmd.Env = append(os.Environ(), `PSModulePath=C:\Program Files\PowerShell\Modules;C:\program files\powershell\7\Modules;`+os.Getenv("PSModulePath"))
		out, err := cmd.CombinedOutput()
		t.Logf("%s (%s):\n%s", strings.Join(args, " "), time.Since(start).Round(time.Second), out)
		if err != nil {
			t.Fatalf("%s: %v", args[0], err)
		}
		return string(out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command(installed, "pools").CombinedOutput()
			t.Logf("pools:\n%s", out)
			b, _ := os.ReadFile(filepath.Join(base, "logs", "agent.log"))
			t.Logf("agent.log:\n%s", b)
			out, _ = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				`Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='Microsoft-Windows-WAS'} -MaxEvents 40 -ErrorAction SilentlyContinue | Format-List TimeCreated,Id,Message`).CombinedOutput()
			t.Logf("WAS:\n%s", out)
		}
		forceRemove(t)
	})
	before, pids := w.config(), w.pids()

	// Somebody without rights has been there first.
	planted := filepath.Join(base, "app", "dotnet", dotnetauto.Version, "netfx", "Planted.dll")
	if err := os.MkdirAll(filepath.Dir(planted), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, planted, "x")
	if out, err := exec.Command("icacls.exe", filepath.Join(base, "app"), "/setowner", "*"+hardening.SIDUsers, "/T").CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}

	// 1. Chosen at install, the service not started: written, nothing
	// restarted, the pool with another profiler not touched.
	out := run(agent, "install", "-config", cfgPath, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"),
		"-iis-pools", strings.Join([]string{orders, pay, foreign, own, redirected, sqlPool}, ","))
	for _, want := range []string{foreign + ": izlenemez", own + ": izlenemez: " + own + "/ uygulamas", redirected + ": izlenemez: " + redirected + "/ uygulamas",
		"System.Diagnostics.DiagnosticSource", orders + ": bekleyen-restart"} {
		if !strings.Contains(out, want) {
			t.Errorf("install does not say %q", want)
		}
	}
	if _, err := os.Stat(planted); !os.IsNotExist(err) {
		t.Errorf("the planted file is still there: %v", err)
	}
	for _, p := range []string{"", "dotnet", filepath.Join("dotnet", dotnetauto.Version, "win-x64")} {
		if o, err := hardening.ReadOwner(filepath.Join(base, "app", p)); err != nil || o != hardening.SIDAdministrators {
			t.Errorf("app\\%s belongs to %s (%v)", p, o, err)
		}
	}
	w.sameProcesses("install", pids)
	for _, p := range []string{orders, pay} {
		if x := w.pool(p); x.Env["COR_ENABLE_PROFILING"] != "1" || !x.KeepOnChange || x.Env["OTEL_EXPORTER_OTLP_ENDPOINT"] != "http://127.0.0.1:4318" {
			t.Errorf("%s after install: %+v", p, x)
		}
	}
	w.untouched("install", before, other, foreign, crash, own, redirected)
	if b, _ := os.ReadFile(cfgPath); !strings.HasPrefix(string(b), comment+"\n") || !strings.Contains(string(b), "iis_pools:") {
		t.Errorf("agent.yaml after install:\n%s", b)
	}

	// 2. The service runs and still restarts nothing. After a restart by hand
	// both pools, 64 and 32 bit, send under their names.
	run(agent, "enable")
	time.Sleep(20 * time.Second)
	w.sameProcesses("service start", pids)
	w.recycle(orders)
	w.recycle(pay)
	w.recycle(own) // still finds its own OpenTelemetry
	w.recycle(redirected)
	w.recycle(sqlPool)
	w.waitState(installed, orders, "aktif")
	w.waitState(installed, pay, "aktif")
	w.waitState(installed, sqlPool, "aktif")
	for pool, service := range map[string]string{orders: "itorders", pay: "it-pay"} {
		if _, env := w.hit(pool); env != service {
			t.Errorf("%s: OTEL_SERVICE_NAME = %q, want %q", pool, env, service)
		}
		sink.wait(t, service, pool, func() { w.hit(pool) })
	}
	for pool, v := range itTargets {
		w.seesTarget(pool, v)
	}
	w.joins(sink)
	w.sqlSteps(sink, installed)
	w.second()
	w.foreignCache(installed)
	w.oldCache(installed, func() { run(installed, "pools", "select", "-iis-pools", orders+","+pay+","+foreign) })

	// 3. One out, one in, restart now: only the new one is restarted.
	pids = w.pids()
	run(installed, "pools", "select", "-iis-pools", orders+","+crash+","+foreign, "-recycle-pools")
	now := w.pids()
	if now[crash] == pids[crash] {
		t.Errorf("%s was not restarted", crash)
	}
	pids[crash] = now[crash]
	w.sameProcesses("pools select -recycle-pools", pids)
	if x := w.pool(pay); x.Env["COR_PROFILER"] != "" || !x.KeepOnChange {
		t.Errorf("%s after it was taken out: %+v", pay, x)
	}
	w.untouched("pools select", before, other, foreign)

	// 4. An application that crashes under tracing loses it by itself, and in
	// time: IIS closes a pool at the fifth crash within five minutes. Nothing
	// waits here between two crashes, and nobody but the agent does anything.
	if _, env := w.hit(crash); env != "itcrash" {
		t.Fatalf("%s: OTEL_SERVICE_NAME = %q after the restart", crash, env)
	}
	crashes, began := 0, time.Now()
	var each []string
	for {
		pid, env := w.hit(crash)
		if env == "" {
			break
		}
		if crashes == 4 {
			w.rescueSteps(each, 0)
			t.Fatalf("%s still starts with the variables after %d crashes in %s: the next one closes it", crash, crashes, time.Since(began).Round(time.Second))
		}
		at := time.Now()
		w.crash(pid)
		crashes++
		each = append(each, fmt.Sprintf("crash %d at %s, the next process answers after %s", crashes, at.UTC().Format("15:04:05.000"), time.Since(at).Round(time.Millisecond)))
	}
	w.rescueSteps(each, 30*time.Second)
	t.Logf("RESULT %s runs without tracing after %d crashes in %s", crash, crashes, time.Since(began).Round(100*time.Millisecond))
	if crashes < 3 {
		t.Errorf("%s was taken back after only %d crashes", crash, crashes)
	}
	if out, err := exec.Command(appcmdPath(), "list", "apppool", crash, "/text:state").CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "Started" {
		t.Errorf("%s after the crashes: %s (%v)", crash, out, err)
	}
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		t.Fatal(err)
	}
	w.waitState(installed, crash, "geri-al")
	if x := w.pool(orders); x.Env["COR_PROFILER"] == "" {
		t.Errorf("%s lost its variables too", orders)
	}

	// 5. disable: no variable is left and nothing is restarted. The pool that
	// has restarted since is what it was; the others are named.
	w.recycle(pay)
	pids = w.pids()
	out = run(installed, "disable")
	waitState(t, s, svc.Stopped, 5*time.Second)
	s.Close()
	w.sameProcesses("disable", pids)
	w.untouched("disable", before, other, foreign, pay)
	for _, p := range []string{orders, crash} {
		x := w.pool(p)
		// The crashing pool may have restarted late enough after it was taken
		// back to be what it was already.
		if len(x.Env) > 0 || p == orders && !x.KeepOnChange {
			t.Errorf("%s after disable: %+v", p, x)
		}
		if x.KeepOnChange && !strings.Contains(out, "  "+p+": ") {
			t.Errorf("disable does not name %s", p)
		}
	}

	// 6. Restarted by hand, uninstall removes the rest: byte for byte.
	w.recycle(orders)
	w.recycle(crash)
	w.recycle(sqlPool)
	if _, env := w.hit(orders); env != "" {
		t.Errorf("%s still has OTEL_SERVICE_NAME = %q", orders, env)
	}
	pids = w.pids()
	run(installed, "uninstall")
	w.sameProcesses("uninstall", pids)
	if got := w.config(); !bytes.Equal(got, before) {
		t.Errorf("applicationHost.config is not what it was:\n%s", got)
	}
	time.Sleep(2 * time.Second) // the SCM deletes it once every handle is closed
	if a, err := installedAgent(); err != nil || a != nil {
		t.Errorf("service after uninstall: %+v %v", a, err)
	}
}

// The pools of the test.
const (
	orders  = "itOrders"  // 64 bit, an application for .NET Framework 4.7
	pay     = "it pay"    // 32 bit, a space in its name, an application for 4.8
	other   = "itOther"   // never chosen
	foreign = "itForeign" // chosen, has a profiler of its own
	crash   = "itCrash"   // dies on request

	own        = "itOwn"      // chosen, but brings its own OpenTelemetry
	redirected = "itRedirect" // chosen, but its web.config sends every version to an old one
)

type iisIT struct {
	t     *testing.T
	base  string
	ports map[string]int
}

const itPage = `<%@ Page Language="C#" %><%
if (Request.QueryString["die"] == "1") System.Environment.FailFast("coremetry integration test");
Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" + System.Environment.GetEnvironmentVariable("OTEL_SERVICE_NAME")); %>`

// itTargets — the .NET Framework an application is made for. Without a
// web.config ASP.NET behaves as 4.0, as in the other pools.
var itTargets = map[string]string{orders: "4.7", pay: "4.8"}

const itTargetPage = `<%@ Page Language="C#" %><% Response.Write(System.AppDomain.CurrentDomain.SetupInformation.TargetFrameworkName); %>`

func itWebConfig(target string) string {
	return fmt.Sprintf(`<?xml version="1.0"?>
<configuration><system.web><compilation targetFramework="%[1]s" /><httpRuntime targetFramework="%[1]s" /></system.web></configuration>
`, target)
}

// seesTarget — the application runs as one for that .NET Framework.
func (w *iisIT) seesTarget(pool, target string) {
	w.t.Helper()
	c := http.Client{Timeout: 60 * time.Second}
	resp, err := c.Get(strings.Replace(w.url(pool), "default.aspx", "target.aspx", 1))
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if b, _ := io.ReadAll(resp.Body); strings.TrimSpace(string(b)) != ".NETFramework,Version=v"+target {
		w.t.Errorf("%s runs as %s %q, want .NET Framework %s", pool, resp.Status, b, target)
	}
}

func appcmdPath() string { return filepath.Join(os.Getenv("windir"), `System32\inetsrv\appcmd.exe`) }

func (w *iisIT) provision() {
	w.t.Helper()
	var ps strings.Builder
	ps.WriteString("$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; Import-Module WebAdministration; ")
	for p, port := range w.ports {
		dir := filepath.Join(w.base, "www", strings.ReplaceAll(p, " ", "-"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			w.t.Fatal(err)
		}
		writeFile(w.t, filepath.Join(dir, "default.aspx"), itPage)
		if v := itTargets[p]; v != "" {
			writeFile(w.t, filepath.Join(dir, "web.config"), itWebConfig(v))
			writeFile(w.t, filepath.Join(dir, "target.aspx"), itTargetPage)
		}
		fmt.Fprintf(&ps, "New-WebAppPool '%s' | Out-Null; New-Website -Name '%s' -Port %d -PhysicalPath '%s' -ApplicationPool '%s' | Out-Null; ", p, p, port, dir, p)
	}
	if w.ports[own] != 0 {
		w.apps(&ps)
	}
	if w.ports[sqlPool] != 0 {
		w.sqlApps(&ps)
	}
	fmt.Fprintf(&ps, `Set-ItemProperty 'IIS:\AppPools\%s' enable32BitAppOnWin64 $true`, pay)
	powershell(w.t, ps.String())
	if out, err := exec.Command(appcmdPath(), "set", "config", "-section:system.applicationHost/applicationPools",
		"/+[name='"+foreign+"'].environmentVariables.[name='COR_PROFILER',value='{00000000-0000-0000-0000-000000000001}']", "/commit:apphost").CombinedOutput(); err != nil {
		w.t.Fatalf("appcmd: %v: %s", err, out)
	}
	time.Sleep(5 * time.Second) // that change recycles the pool
	w.pids()
}

func (w *iisIT) config() []byte {
	w.t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("windir"), `System32\inetsrv\config\applicationHost.config`))
	if err != nil {
		w.t.Fatal(err)
	}
	return b
}

func (w *iisIT) pool(name string) iispool.Pool {
	w.t.Helper()
	ps, _, err := iispool.Pools(w.config())
	if err != nil {
		w.t.Fatal(err)
	}
	for _, p := range ps {
		if p.Name == name {
			return p
		}
	}
	w.t.Fatalf("no pool %s", name)
	return iispool.Pool{}
}

func (w *iisIT) untouched(when string, before []byte, pools ...string) {
	w.t.Helper()
	for _, p := range pools {
		if was, is := iispool.Element(before, p), iispool.Element(w.config(), p); was != is || was == "" {
			w.t.Errorf("%s changed %s:\n%s\nwas\n%s", when, p, is, was)
		}
	}
}

func (w *iisIT) url(pool string) string {
	return fmt.Sprintf("http://localhost:%d/default.aspx", w.ports[pool])
}

// hit calls the page: the process that answers, and its service name.
func (w *iisIT) hit(pool string) (pid, service string) {
	w.t.Helper()
	c := http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	var last string
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(time.Second) {
		resp, err := c.Get(w.url(pool))
		if err != nil {
			last = err.Error()
			continue
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		pid, service, ok := strings.Cut(strings.TrimSpace(string(b)), "|")
		if ok && resp.StatusCode == http.StatusOK {
			return pid, service
		}
		last = resp.Status + " " + string(b)
	}
	w.t.Fatalf("%s does not answer: %s", pool, last)
	return "", ""
}

func (w *iisIT) pids() map[string]string {
	w.t.Helper()
	out := map[string]string{}
	for p := range w.ports {
		out[p], _ = w.hit(p)
	}
	return out
}

func (w *iisIT) sameProcesses(when string, was map[string]string) {
	w.t.Helper()
	for p, pid := range w.pids() {
		if pid != was[p] {
			w.t.Errorf("%s restarted %s: process %s → %s", when, p, was[p], pid)
		}
	}
}

// recycle is the operator restarting a pool.
func (w *iisIT) recycle(pool string) {
	w.t.Helper()
	was, _ := w.hit(pool)
	if out, err := exec.Command(appcmdPath(), "recycle", "apppool", "/apppool.name:"+pool).CombinedOutput(); err != nil {
		w.t.Fatalf("recycle %s: %v: %s", pool, err, out)
	}
	w.renewed(pool, was)
}

func (w *iisIT) renewed(pool, was string) {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		if pid, _ := w.hit(pool); pid != was {
			return
		}
	}
	w.t.Fatalf("%s still runs in process %s", pool, was)
}

func (w *iisIT) crash(was string) {
	w.t.Helper()
	c := http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	if resp, err := c.Get(w.url(crash) + "?die=1"); err == nil {
		_ = resp.Body.Close()
	}
	w.renewed(crash, was)
}

// rescueSteps prints where the time between the crashes and the first process
// without variables went: each crash as the test sees it, and what the agent
// says about its own steps. That line comes after IIS's check of the written
// file, so a process without variables can be there first: wait is for it.
func (w *iisIT) rescueSteps(each []string, wait time.Duration) {
	w.t.Helper()
	said := ""
	for end := time.Now().Add(wait); ; time.Sleep(500 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(w.base, "logs", "agent.log"))
		for _, l := range strings.Split(string(b), "\n") {
			if strings.Contains(l, " "+crash+": variables taken out ") {
				said = strings.TrimSpace(l)
			}
		}
		if said != "" {
			break
		}
		if !time.Now().Before(end) {
			if err != nil {
				w.t.Errorf("agent.log: %v", err)
			}
			said = fmt.Sprintf("the agent has not written its line about it, waited %s", wait)
			break
		}
	}
	w.t.Logf("RESULT steps of taking %s back: %s; %s", crash, strings.Join(each, "; "), said)
}

// waitState waits until "pools" shows the state in the line of the pool.
func (w *iisIT) waitState(exe, pool, state string) {
	w.t.Helper()
	var out []byte
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(3 * time.Second) {
		w.hit(pool)
		out, _ = exec.Command(exe, "pools").CombinedOutput()
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "  "+pool+"  ") && strings.Contains(l, state) {
				return
			}
		}
	}
	w.t.Fatalf("%s is not %q:\n%s", pool, state, out)
}

const traceSinkAddr = "127.0.0.1:14319"

// traceSink is the central Collector: it takes OTLP/HTTP and remembers which
// service sent spans for which pool, and the spans of joins.
type traceSink struct {
	mu    sync.Mutex
	seen  map[[2]string]bool
	attrs map[string]string     // of the last resource, by Windows service
	spans map[string][]joinSpan // by trace ID, only of the traces in joinTraces
	sql   []sqlStep             // every span of sqlService
	bad   error
}

func startTraceSink(t *testing.T) *traceSink {
	t.Helper()
	s := &traceSink{seen: map[[2]string]bool{}, attrs: map[string]string{}, spans: map[string][]joinSpan{}}
	l, err := net.Listen("tcp", traceSinkAddr)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/traces" && err == nil {
			s.take(b)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { _ = hs.Close() })
	return s
}

func (s *traceSink) take(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := ptraceotlp.NewExportRequest()
	if err := req.UnmarshalProto(b); err != nil {
		s.bad = err
		return
	}
	for _, rs := range req.Traces().ResourceSpans().All() {
		var key [2]string
		for i, name := range []string{"service.name", "iis.application_pool"} {
			if v, ok := rs.Resource().Attributes().Get(name); ok {
				key[i] = v.AsString()
			}
		}
		if v, ok := rs.Resource().Attributes().Get("windows.service.name"); ok {
			key[1] = v.AsString() // integration_java_windows_test.go
			s.attrs[key[1]] = fmt.Sprint(rs.Resource().Attributes().AsRaw())
		}
		s.seen[key] = true
		s.keep(key[0], rs)
	}
}

func (s *traceSink) wait(t *testing.T, service, pool string, hit func()) {
	t.Helper()
	for end := time.Now().Add(2 * time.Minute); ; time.Sleep(2 * time.Second) {
		hit()
		s.mu.Lock()
		ok, seen, bad := s.seen[[2]string{service, pool}], fmt.Sprint(s.seen), s.bad
		s.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no span of service.name %q, iis.application_pool %q; seen %s (%v)", service, pool, seen, bad)
		}
	}
}
