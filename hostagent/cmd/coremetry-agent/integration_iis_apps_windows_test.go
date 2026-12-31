//go:build windows && integration

package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
	"github.com/cilcenk/coremetry/hostagent/internal/netasm/asmtest"
)

// Applications that do not go together with the instrumentation
// (docs/agent/iis-tracing-plan.md, "Ön kontrol"), and a pool with two.

// ownPage needs what only the application's own OpenTelemetry has.
const ownPage = `<%@ Page Language="C#" %><%
Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" + System.Environment.GetEnvironmentVariable("OTEL_SERVICE_NAME") + OpenTelemetry.Own.Nothing()); %>`

const ownSource = `[assembly: System.Reflection.AssemblyVersion("1.0.0.0")]
namespace OpenTelemetry { public static class Own { public static string Nothing() { return ""; } } }
`

const redirectConfig = `<?xml version="1.0"?>
<configuration><runtime><assemblyBinding xmlns="urn:schemas-microsoft-com:asm.v1"><dependentAssembly>
<assemblyIdentity name="System.Diagnostics.DiagnosticSource" publicKeyToken="cc7b13ffcd2ddd51" culture="neutral" />
<bindingRedirect oldVersion="0.0.0.0-65535.65535.65535.65535" newVersion="8.0.0.0" />
</dependentAssembly></assemblyBinding></runtime></configuration>
`

func (w *iisIT) dir(pool string) string {
	return filepath.Join(w.base, "www", strings.ReplaceAll(pool, " ", "-"))
}

// apps prepares them before the sites exist. The assembly has the name, the
// version and the public key of the real one, as every 1.x release has. It is
// signed with the public key alone, and ASP.NET loads such a file only where
// the server is told not to check it.
func (w *iisIT) apps(ps *strings.Builder) {
	w.t.Helper()
	bin := filepath.Join(w.dir(own), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		w.t.Fatal(err)
	}
	src, key := filepath.Join(w.base, "own.cs"), filepath.Join(w.base, "own.snk")
	writeFile(w.t, src, ownSource)
	if err := os.WriteFile(key, asmtest.Key, 0o600); err != nil {
		w.t.Fatal(err)
	}
	csc := filepath.Join(os.Getenv("windir"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`)
	if out, err := exec.Command(csc, "/nologo", "/target:library", "/delaysign+", "/keyfile:"+key, "/out:"+filepath.Join(bin, "OpenTelemetry.dll"), src).CombinedOutput(); err != nil {
		w.t.Fatalf("csc: %v: %s", err, out)
	}
	const unchecked = `HKLM:\SOFTWARE\Microsoft\StrongName\Verification\OpenTelemetry,7bd6737fe5b67e3c`
	powershell(w.t, "New-Item -Force '"+unchecked+"' | Out-Null")
	w.t.Cleanup(func() { powershell(w.t, "Remove-Item '"+unchecked+"'") })
	writeFile(w.t, filepath.Join(w.dir(own), "default.aspx"), ownPage)
	writeFile(w.t, filepath.Join(w.dir(redirected), "web.config"), redirectConfig)

	two := filepath.Join(w.base, "www", "two")
	if err := os.MkdirAll(two, 0o755); err != nil {
		w.t.Fatal(err)
	}
	writeFile(w.t, filepath.Join(two, "default.aspx"), itPage)
	fmt.Fprintf(ps, "New-WebApplication -Site '%[1]s' -Name two -PhysicalPath '%[2]s' -ApplicationPool '%[1]s' | Out-Null; ", orders, two)
}

// status of one call.
func (w *iisIT) status(url string) int {
	w.t.Helper()
	resp, err := (&http.Client{Timeout: 90 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get(url)
	if err != nil {
		w.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// second — another application in a pool that is traced.
func (w *iisIT) second() {
	w.t.Helper()
	if s := w.status(strings.Replace(w.url(orders), "default.aspx", "two/default.aspx", 1)); s != http.StatusOK {
		w.t.Errorf("the second application of %s answers %d", orders, s)
	}
}

// oldCache — an agent up to v0.10.2734 was here: it had put all of the package
// into the global assembly cache. An application that is not traced breaks by
// that; the first round of this agent takes the copies back, while the traced
// pools run with them, and restarts nothing.
func (w *iisIT) oldCache(installed string, round func()) {
	w.t.Helper()
	cached := filepath.Join(os.Getenv("windir"), `Microsoft.NET\assembly\GAC_MSIL\OpenTelemetry\v4.0_1.0.0.0__7bd6737fe5b67e3c\OpenTelemetry.dll`)
	if _, err := os.Stat(cached); !os.IsNotExist(err) {
		w.t.Fatalf("OpenTelemetry is in the global assembly cache (%v)", err)
	}
	netfx := filepath.Join(filepath.Dir(installed), "dotnet", dotnetauto.Version, "netfx")
	restart := func(pool string) {
		w.t.Helper()
		if out, err := exec.Command(appcmdPath(), "recycle", "apppool", "/apppool.name:"+pool).CombinedOutput(); err != nil {
			w.t.Fatalf("recycle %s: %v: %s", pool, err, out)
		}
		time.Sleep(5 * time.Second)
	}
	for try := 1; ; try++ {
		powershell(w.t, `$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.EnterpriseServices; $p = New-Object System.EnterpriseServices.Internal.Publish; `+
			`Get-ChildItem '`+netfx+`\OpenTelemetry*.dll' | ForEach-Object { $p.GacInstall($_.FullName) }`)
		restart(own)
		s := w.status(w.url(own))
		if s == http.StatusInternalServerError {
			break
		}
		if _, err := os.Stat(cached); err == nil || try == 3 { // else a round of the service came in between
			w.t.Fatalf("%s answers %d with the old cache (%v): this test proves nothing", own, s, err)
		}
	}
	w.recycle(orders) // runs with the copies in the cache

	was, _ := w.hit(orders)
	round()
	if _, err := os.Stat(cached); !os.IsNotExist(err) {
		w.t.Errorf("still in the global assembly cache (%v)", err)
	}
	if pid, _ := w.hit(orders); pid != was {
		w.t.Errorf("%s was restarted", orders)
	}
	restart(own)
	if s := w.status(w.url(own)); s != http.StatusOK {
		w.t.Errorf("%s answers %d after the old cache is gone", own, s)
	}
	w.recycle(orders)
	w.waitState(installed, orders, "aktif")
	w.second()
}

// foreignCache — another product has put its OpenTelemetry into the global
// assembly cache. A traced application gets it in the place of ours and fails
// when it starts anew; "pools" names the file, a pool that is not traced yet
// cannot be, and the agent does not take the copy away on its own: only "gac
// -remove" does, and "gac restore" puts it back.
func (w *iisIT) foreignCache(installed string) {
	w.t.Helper()
	cached := filepath.Join(os.Getenv("windir"), `Microsoft.NET\assembly\GAC_MSIL\OpenTelemetry\v4.0_1.0.0.0__7bd6737fe5b67e3c\OpenTelemetry.dll`)
	gac := func(do string) {
		w.t.Helper()
		powershell(w.t, `$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.EnterpriseServices; `+
			`(New-Object System.EnterpriseServices.Internal.Publish).`+do+`('`+filepath.Join(w.dir(own), "bin", "OpenTelemetry.dll")+`')`)
	}
	restart := func() {
		w.t.Helper()
		if out, err := exec.Command(appcmdPath(), "recycle", "apppool", "/apppool.name:"+orders).CombinedOutput(); err != nil {
			w.t.Fatalf("recycle %s: %v: %s", orders, err, out)
		}
		time.Sleep(5 * time.Second)
	}
	gac("GacInstall")
	if _, err := os.Stat(cached); err != nil {
		w.t.Fatalf("not in the global assembly cache: %v", err)
	}
	restart()
	if s := w.status(w.url(orders)); s != http.StatusInternalServerError {
		w.t.Errorf("%s answers %d with another OpenTelemetry in the cache: this test proves nothing", orders, s)
	}
	out, err := exec.Command(installed, "pools").CombinedOutput()
	if err != nil {
		w.t.Fatalf("pools: %v: %s", err, out)
	}
	for _, pool := range []string{orders, other} {
		if !slices.ContainsFunc(strings.Split(string(out), "\n"), func(l string) bool {
			return strings.Contains(l, pool) && strings.Contains(l, "(GAC)") && strings.Contains(l, cached)
		}) {
			w.t.Errorf("pools does not name the file for %s:\n%s", pool, out)
		}
	}
	if _, err := os.Stat(cached); err != nil {
		w.t.Errorf("the copy of the other product is gone: %v", err)
	}
	w.gacCommand(installed, cached)
	restart()
	w.waitState(installed, orders, "aktif")
	w.second()
}

// gacCommand — "gac", "gac -remove" and "gac restore" against the real cache;
// afterwards the copy is out. Nothing is restarted by it.
func (w *iisIT) gacCommand(installed, cached string) {
	w.t.Helper()
	was, err := os.ReadFile(cached)
	if err != nil {
		w.t.Fatal(err)
	}
	workers := func() string { // the pool answers with an error now, so not w.pids
		out, err := exec.Command(appcmdPath(), "list", "wp", "/apppool.name:"+orders).CombinedOutput()
		if err != nil {
			w.t.Fatalf("list wp: %v: %s", err, out)
		}
		return string(out)
	}
	before := workers()
	names := func() string { // of the other assemblies of OpenTelemetry in the cache: ours
		all, err := filepath.Glob(filepath.Join(os.Getenv("windir"), `Microsoft.NET\assembly\GAC_MSIL\OpenTelemetry*\*\*.dll`))
		if err != nil {
			w.t.Fatal(err)
		}
		return strings.Join(slices.DeleteFunc(all, func(at string) bool { return strings.EqualFold(at, cached) }), "\n")
	}
	ours := names()
	run := func(ok bool, args ...string) string {
		w.t.Helper()
		out, err := exec.Command(installed, append([]string{"gac"}, args...)...).CombinedOutput()
		if (err == nil) != ok {
			w.t.Fatalf("gac %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	there := func(when string, want bool) {
		w.t.Helper()
		now, err := os.ReadFile(cached)
		if want && string(now) != string(was) || !want && !os.IsNotExist(err) {
			w.t.Fatalf("%s: %s: %v", when, cached, err)
		}
	}

	// Who runs with it, and that nobody has installed it, comes from Windows.
	out := run(true)
	w.t.Logf("gac:\n%s", out)
	for _, want := range []string{cached, "kaldırılabilir", "IIS havuzu " + orders + " (izleniyor)", "GAC'ta kayıt yok"} {
		if !strings.Contains(out, want) {
			w.t.Errorf("gac does not say %q", want)
		}
	}
	run(false, "-remove") // nobody to ask
	there("without -yes", true)
	w.t.Logf("gac -remove:\n%s", run(true, "-remove", "-yes"))
	there("gac -remove", false)
	run(true, "restore", "-yes")
	there("gac restore", true)
	run(true, "-remove", "-yes")
	there("gac -remove again", false)
	run(false, "restore", "-yes") // which of the two?
	there("gac restore without a name", false)
	if now := names(); now != ours {
		w.t.Errorf("the agent's own assemblies in the cache changed:\n%s\nwere:\n%s", now, ours)
	}
	if now := workers(); now != before {
		w.t.Errorf("gac restarted something: %s, was %s", now, before)
	}
}
