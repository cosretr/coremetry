//go:build windows && integration

package main

import (
	"bytes"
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

	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// TestWindowsServiceJavaTracing is package svctrace against real Windows
// services that run Java. It installs services, so it is for a throwaway
// server (CI job hostagent-windows-java). Needs, else it skips:
//
//	CMA_IT_AGENT       coremetry-agent.exe built with -tags javaauto
//	CMA_IT_TOMCAT      an unpacked Tomcat 10.1 for Windows; it is changed
//	CMA_IT_WINSW       WinSW-x64.exe
//	JAVA_HOME_8_X64, JAVA_HOME_17_X64   JDKs (the runner has them)
//
// Texts are matched by their ASCII part: redirected output is in the code
// page of the console.
func TestWindowsServiceJavaTracing(t *testing.T) {
	agent, tomcat, winsw := os.Getenv("CMA_IT_AGENT"), os.Getenv("CMA_IT_TOMCAT"), os.Getenv("CMA_IT_WINSW")
	jdk8, jdk17 := os.Getenv("JAVA_HOME_8_X64"), os.Getenv("JAVA_HOME_17_X64")
	if agent == "" || tomcat == "" || winsw == "" || jdk8 == "" || jdk17 == "" {
		t.Skip("CMA_IT_AGENT / CMA_IT_TOMCAT / CMA_IT_WINSW / JAVA_HOME_8_X64 / JAVA_HOME_17_X64 not set")
	}
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryJava")
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Disconnect() }()
	w := &javaIT{t: t, base: base, m: m, ports: map[string]int{jTomcat: 8301, jOrders: 8302, jCrash: 8303, jOwn: 8304, jOther: 8305}}
	installed := installedExePath(filepath.Join(base, "app"))
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command(installed, "services").CombinedOutput()
			t.Logf("services:\n%s", out)
			b, _ := os.ReadFile(filepath.Join(base, "logs", "agent.log"))
			t.Logf("agent.log:\n%s", b)
			out, _ = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				`Get-WinEvent -FilterHashtable @{LogName='System';ProviderName='Service Control Manager'} -MaxEvents 60 -ErrorAction SilentlyContinue | Format-List TimeCreated,Id,Message`).CombinedOutput()
			t.Logf("Service Control Manager:\n%s", out)
		}
		forceRemove(t)
		for n := range w.ports {
			_ = exec.Command("sc.exe", "failure", n, "reset=", "0", "actions=", "").Run()
			_ = exec.Command("sc.exe", "stop", n).Run()
			_ = exec.Command("sc.exe", "delete", n).Run()
		}
	})

	w.build(jdk8, jdk17)
	w.tomcat(tomcat, jdk17)
	w.wrapped(winsw, jOrders, jdk8, "")
	w.wrapped(winsw, jCrash, jdk17, "crash")
	w.wrapped(winsw, jOwn, jdk17, "", "-javaagent:"+filepath.Join(base, "app-src", "own.jar"))
	w.wrapped(winsw, jOther, jdk17, "")
	w.setEnv(jOrders, `JAVA_TOOL_OPTIONS=-Dit.keep="a b"`, "IT_REGION=tr", "OTEL_JAVA_DISABLED_RESOURCE_PROVIDERS="+noCommandLine)
	w.setEnv(jOwn, "IT_REGION=tr")
	// Windows starts it again by itself, as administrators set it up: the
	// agent has to be out of it by then.
	if out, err := exec.Command("sc.exe", "failure", jCrash, "reset=", "86400", "actions=", "restart/5000/restart/5000/restart/5000").CombinedOutput(); err != nil {
		t.Fatalf("sc failure: %v: %s", err, out)
	}
	if out, err := exec.Command("sc.exe", "failureflag", jCrash, "1").CombinedOutput(); err != nil { // also when it reports an error itself
		t.Fatalf("sc failureflag: %v: %s", err, out)
	}
	for n := range w.ports {
		w.start(n)
	}
	before, pids := w.envs(), w.pids()
	if before[jTomcat] != nil || before[jOrders] == nil {
		t.Fatalf("before: %q", before)
	}
	if _, _, keep := w.hit(jOrders); keep != "a b" {
		t.Fatalf("the test application did not get its own option: %q", keep)
	}
	sink := startTraceSink(t)

	cfgPath := filepath.Join(base, "data", "agent.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\nservice_tracing:\n  services: [%s]\n  service_names: {%s: it-shop}\n",
		traceSinkAddr, itEnv, filepath.Join(base, "data", "state"), strings.Join([]string{jTomcat, jOrders, jCrash, jOwn}, ", "), jTomcat))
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
	w.same("install", before, w.envs(), jTomcat, jOrders, jCrash, jOwn, jOther)
	run(installed, "enable")
	for _, n := range []string{jTomcat, jOrders, jCrash} {
		w.waitState(installed, n, "bekleyen-restart")
	}
	w.waitState(installed, jOwn, "izlenemez")
	w.waitState(installed, jOther, "ilmedi")
	time.Sleep(10 * time.Second)
	w.samePIDs("a: agent start", pids)
	envs := w.envs()
	w.same("d: the service with a -javaagent of its own", before, envs, jOwn, jOther)
	if s := text(envs[jOrders]); !strings.Contains(s, `JAVA_TOOL_OPTIONS=-Dit.keep="a b" "-javaagent:`) || !strings.Contains(s, "IT_REGION=tr") {
		t.Errorf("%s: %q", jOrders, s)
	}
	t.Logf("RESULT d: %s and %s have the same registry bytes as before", jOwn, jOther)
	t.Logf("RESULT e: %s has %q", jOrders, text(envs[jOrders]))
	t.Logf("RESULT f: no process has changed: %v", pids)

	// 2. Restarted by hand, Tomcat (its JVM is in the service process, account
	// LocalService) and java.exe below WinSW (Java 8) send traces.
	for n, service := range map[string]string{jTomcat: "it-shop", jOrders: "itorders"} {
		w.restart(n)
		w.waitState(installed, n, "aktif")
		pid, env, keep := w.hit(n)
		if env != service || n == jOrders && keep != "a b" {
			t.Errorf("%s: OTEL_SERVICE_NAME %q, it.keep %q", n, env, keep)
		}
		sink.wait(t, service, n, func() { w.hit(n) })
		t.Logf("RESULT g: %s sends spans as %s; Java process %s, service process %d", n, service, pid, w.pid(n))
		sink.mu.Lock()
		t.Logf("resource of %s: %s", n, sink.attrs[n])
		if has := strings.Contains(sink.attrs[n], "process.command_line"); has != (n == jTomcat) { // windows-agent-java-izleme.md
			t.Errorf("%s: process.command_line is sent: %v", n, has)
		}
		sink.mu.Unlock()
		if inside := pid == fmt.Sprint(w.pid(n)); inside != (n == jTomcat) {
			t.Errorf("%s: Java runs in %s, the service in %d", n, pid, w.pid(n))
		}
	}

	// 3. A service that ends as soon as the Java agent is in it. Windows starts
	// it again after five seconds; the agent does nothing but take its part out.
	began := time.Now()
	w.restart(jCrash)
	for end := time.Now().Add(time.Minute); !bytes.Equal(w.envs()[jCrash], before[jCrash]); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s still has the variables", jCrash)
		}
	}
	t.Logf("RESULT c: %s crashed; its registry value was back to what it was %s after the restart", jCrash, time.Since(began).Round(100*time.Millisecond))
	if _, env, _ := w.hit(jCrash); env != "" {
		t.Errorf("%s runs with OTEL_SERVICE_NAME = %q", jCrash, env)
	}
	t.Logf("RESULT c: %s answers again %s after the restart, without the agent", jCrash, time.Since(began).Round(100*time.Millisecond))
	w.waitState(installed, jCrash, "geri-al")
	time.Sleep(40 * time.Second) // a round of the first start of the others
	w.same("c: later rounds", before, w.envs(), jCrash)
	for _, n := range []string{jTomcat, jOrders} {
		w.waitState(installed, n, "aktif")
	}

	// 4. disable: byte for byte, and nothing restarted. enable: there again.
	pids = w.pids()
	run(installed, "disable")
	w.same("disable", before, w.envs(), jTomcat, jOrders, jCrash, jOwn, jOther)
	w.samePIDs("disable", pids)
	run(installed, "enable")
	for _, n := range []string{jTomcat, jOrders} {
		w.waitWritten(n)
	}
	w.waitState(installed, jCrash, "geri-al")
	w.same("c: disable and enable", before, w.envs(), jCrash)
	w.samePIDs("enable", pids)
	if out := run(installed, "services", "retry", jCrash); !strings.Contains(out, "bekleyen-restart") {
		t.Errorf("retry: %s", out)
	}
	w.waitWritten(jCrash)
	w.samePIDs("retry", pids)

	// 5. Somebody adds a variable of their own; uninstall leaves it.
	w.setEnv(jTomcat, append(w.list(jTomcat), "IT_ADDED=1")...)
	run(installed, "uninstall")
	envs = w.envs()
	w.same("uninstall", before, envs, jOrders, jCrash, jOwn, jOther)
	w.samePIDs("uninstall", pids)
	if got := w.list(jTomcat); !slices.Equal(got, []string{"IT_ADDED=1"}) {
		t.Errorf("%s after uninstall: %q", jTomcat, got)
	}
	t.Logf("RESULT e: after uninstall %s has the same %d registry bytes as before; %s keeps %q", jOrders, len(envs[jOrders]), jTomcat, w.list(jTomcat))
	t.Logf("RESULT f: disable, enable and uninstall restarted nothing: %v", pids)
	for _, n := range []string{jTomcat, jOrders} {
		w.restart(n)
		if _, env, _ := w.hit(n); env != "" {
			t.Errorf("%s still has OTEL_SERVICE_NAME = %q", n, env)
		}
	}
	time.Sleep(2 * time.Second) // the SCM deletes it once every handle is closed
	if a, err := installedAgent(); err != nil || a != nil {
		t.Errorf("service after uninstall: %+v %v", a, err)
	}
}

// The services of the test.
const (
	jTomcat = "itTomcat" // Apache Commons Daemon, jvm.dll in the service process
	jOrders = "itOrders" // WinSW, java.exe below it, has JAVA_TOOL_OPTIONS already
	jCrash  = "itCrash"  // ends when a Java agent is in it
	jOwn    = "itOwn"    // chosen, has a -javaagent of its own
	jOther  = "itOther"  // never chosen
)

// noCommandLine — the operator can keep the command line of the application out.
const noCommandLine = "io.opentelemetry.instrumentation.resources.ProcessResourceProvider"

type javaIT struct {
	t     *testing.T
	base  string
	m     *mgr.Mgr
	ports map[string]int
	// call answers for hit, integration_net_windows_test.go.
	call func(name string) (pid, service, keep string)
}

const itJava = `import com.sun.net.httpserver.*;
public class ItApp {
  public static void main(String[] a) throws Exception {
    String options = System.getenv("JAVA_TOOL_OPTIONS");
    if (a.length > 1 && options != null && options.contains("-javaagent:")) System.exit(3);
    HttpServer s = HttpServer.create(new java.net.InetSocketAddress("127.0.0.1", Integer.parseInt(a[0])), 0);
    s.createContext("/", x -> {
      byte[] b = (java.lang.management.ManagementFactory.getRuntimeMXBean().getName().split("@")[0] + "|" + System.getenv("OTEL_SERVICE_NAME") + "|" + System.getProperty("it.keep")).getBytes("UTF-8");
      x.sendResponseHeaders(200, b.length);
      x.getResponseBody().write(b);
      x.close();
    });
    s.start();
  }
}
`

const itAgentJava = `public class ItAgent { public static void premain(String a) { System.out.println("own agent"); } }
`

const itJSP = `<%= java.lang.management.ManagementFactory.getRuntimeMXBean().getName().split("@")[0] + "|" + System.getenv("OTEL_SERVICE_NAME") + "|" + System.getProperty("it.keep") %>`

func (w *javaIT) tool(dir, exe string, env []string, args ...string) {
	w.t.Helper()
	c := exec.Command(exe, args...)
	c.Dir, c.Env = dir, append(os.Environ(), env...)
	if out, err := c.CombinedOutput(); err != nil {
		w.t.Fatalf("%s %q: %v: %s", exe, args, err, out)
	}
}

// build compiles the application, so that Java 8 can run it, and an agent.
func (w *javaIT) build(jdk8, jdk17 string) {
	w.t.Helper()
	dir := filepath.Join(w.base, "app-src")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	writeFile(w.t, filepath.Join(dir, "ItApp.java"), itJava)
	writeFile(w.t, filepath.Join(dir, "ItAgent.java"), itAgentJava)
	writeFile(w.t, filepath.Join(dir, "own.mf"), "Premain-Class: ItAgent\n")
	w.tool(dir, filepath.Join(jdk8, "bin", "javac.exe"), nil, "ItApp.java", "ItAgent.java")
	w.tool(dir, filepath.Join(jdk17, "bin", "jar.exe"), nil, "cfm", "own.jar", "own.mf", "ItAgent.class")
}

func (w *javaIT) tomcat(home, jdk string) {
	w.t.Helper()
	conf := filepath.Join(home, "conf", "server.xml")
	b, err := os.ReadFile(conf)
	if err != nil {
		w.t.Fatal(err)
	}
	s := strings.Replace(strings.Replace(string(b), `port="8080"`, fmt.Sprintf(`port="%d"`, w.ports[jTomcat]), 1), `port="8005"`, `port="-1"`, 1)
	writeFile(w.t, conf, s)
	writeFile(w.t, filepath.Join(home, "webapps", "ROOT", "it.jsp"), itJSP)
	// The service runs as LocalService, as service.bat sets it up.
	w.tool(home, "icacls.exe", nil, home, "/grant", "*S-1-5-19:(OI)(CI)M", "/T", "/Q")
	w.tool(filepath.Join(home, "bin"), "cmd.exe", []string{"JAVA_HOME=" + jdk, "JRE_HOME=", "CATALINA_HOME=" + home, "NOPAUSE=1"}, "/c", "service.bat", "install", jTomcat)
}

// wrapped makes a WinSW service around "java [options] ItApp".
func (w *javaIT) wrapped(winsw, name, jdk, mode string, options ...string) {
	w.t.Helper()
	dir := filepath.Join(w.base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	b, err := os.ReadFile(winsw)
	if err != nil {
		w.t.Fatal(err)
	}
	exe := filepath.Join(dir, name+".exe")
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		w.t.Fatal(err)
	}
	args := strings.TrimSpace(fmt.Sprintf("%s -cp %s ItApp %d %s", strings.Join(options, " "), filepath.Join(w.base, "app-src"), w.ports[name], mode))
	writeFile(w.t, filepath.Join(dir, name+".xml"), fmt.Sprintf("<service><id>%s</id><name>%s Display</name><description>test</description><executable>%s</executable><arguments>%s</arguments><startmode>Manual</startmode></service>\n",
		name, name, filepath.Join(jdk, "bin", "java.exe"), args))
	w.tool(dir, exe, nil, "install")
}

func (w *javaIT) open(name string) *mgr.Service {
	w.t.Helper()
	s, err := w.m.OpenService(name)
	if err != nil {
		w.t.Fatalf("%s: %v", name, err)
	}
	return s
}

func (w *javaIT) start(name string) {
	w.t.Helper()
	s := w.open(name)
	defer s.Close()
	if err := s.Start(); err != nil {
		w.t.Fatalf("start %s: %v", name, err)
	}
	w.hit(name)
}

// restart is the operator doing it.
func (w *javaIT) restart(name string) {
	w.t.Helper()
	s := w.open(name)
	defer s.Close()
	if _, err := s.Control(svc.Stop); err != nil {
		w.t.Fatalf("stop %s: %v", name, err)
	}
	waitState(w.t, s, svc.Stopped, time.Minute)
	if err := s.Start(); err != nil {
		w.t.Fatalf("start %s: %v", name, err)
	}
}

func (w *javaIT) pid(name string) uint32 {
	w.t.Helper()
	s := w.open(name)
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		w.t.Fatal(err)
	}
	return st.ProcessId
}

// pids — the process that answers and that of the service.
func (w *javaIT) pids() map[string]string {
	out := map[string]string{}
	for n := range w.ports {
		pid, _, _ := w.hit(n)
		out[n] = fmt.Sprintf("%d/%s", w.pid(n), pid)
	}
	return out
}

func (w *javaIT) samePIDs(when string, was map[string]string) {
	w.t.Helper()
	for n, pid := range w.pids() {
		if pid != was[n] {
			w.t.Errorf("%s restarted %s: %s -> %s", when, n, was[n], pid)
		}
	}
}

// hit calls the application: its process, OTEL_SERVICE_NAME and it.keep.
func (w *javaIT) hit(name string) (pid, service, keep string) {
	w.t.Helper()
	if w.call != nil {
		return w.call(name)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", w.ports[name])
	if name == jTomcat {
		url += "it.jsp"
	}
	c := http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	last := ""
	for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); time.Sleep(time.Second) {
		resp, err := c.Get(url)
		if err != nil {
			last = err.Error()
			continue
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if p := strings.Split(strings.TrimSpace(string(b)), "|"); len(p) == 3 && resp.StatusCode == http.StatusOK {
			none := func(s string) string { return strings.TrimPrefix(s, "null") }
			return p[0], none(p[1]), none(p[2])
		}
		last = resp.Status + " " + string(b)
	}
	w.t.Fatalf("%s does not answer: %s", name, last)
	return "", "", ""
}

func (w *javaIT) key(name string, access uint32) registry.Key {
	w.t.Helper()
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\`+name, access)
	if err != nil {
		w.t.Fatal(err)
	}
	return k
}

func (w *javaIT) setEnv(name string, entries ...string) {
	w.t.Helper()
	k := w.key(name, registry.SET_VALUE)
	defer k.Close()
	if err := k.SetStringsValue("Environment", entries); err != nil {
		w.t.Fatal(err)
	}
}

func (w *javaIT) waitWritten(name string) {
	w.t.Helper()
	for end := time.Now().Add(2 * time.Minute); !strings.Contains(text(w.envs()[name]), "opentelemetry-javaagent.jar"); time.Sleep(time.Second) {
		if time.Now().After(end) {
			w.t.Fatalf("%s is not written", name)
		}
	}
}

func (w *javaIT) list(name string) []string {
	w.t.Helper()
	k := w.key(name, registry.QUERY_VALUE)
	defer k.Close()
	v, _, err := k.GetStringsValue("Environment")
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

// envs — the registry value of every service as it is: the type in front of
// the bytes, nil when there is none.
func (w *javaIT) envs() map[string][]byte {
	w.t.Helper()
	out := map[string][]byte{}
	for n := range w.ports {
		k := w.key(n, registry.QUERY_VALUE)
		b := make([]byte, 1<<16)
		size, typ, err := k.GetValue("Environment", b)
		_ = k.Close()
		if err == registry.ErrNotExist {
			continue
		}
		if err != nil {
			w.t.Fatal(err)
		}
		out[n] = append([]byte{byte(typ)}, b[:size]...)
	}
	return out
}

func (w *javaIT) same(when string, was, is map[string][]byte, names ...string) {
	w.t.Helper()
	for _, n := range names {
		if !bytes.Equal(was[n], is[n]) || (was[n] == nil) != (is[n] == nil) {
			w.t.Errorf("%s: the variables of %s are %q, were %q", when, n, text(is[n]), text(was[n]))
		}
	}
}

// text — only for ASCII, only to read it in the log.
func text(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(b[1:]), "\x00\x00\x00", "\n"), "\x00", "")
}

// waitState waits until "services" shows the state in the line of the service.
func (w *javaIT) waitState(exe, name, state string) {
	w.t.Helper()
	var out []byte
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(3 * time.Second) {
		out, _ = exec.Command(exe, "services").CombinedOutput()
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "  "+name+"  ") && strings.Contains(l, state) {
				return
			}
		}
	}
	w.t.Fatalf("%s is not %q:\n%s", name, state, out)
}
