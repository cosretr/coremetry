//go:build windows && integration

package main

// GEÇİCİ: PR'dan önce silinir.

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const deneyConn = `Data Source=(localdb)\\MSSQLLocalDB;Initial Catalog=tempdb;Integrated Security=true;Connect Timeout=60;TrustServerCertificate=true`

const deneyPage = `<%%@ Page Language="C#" %%>
<%%@ Import Namespace="System.Data" %%>
<%%@ Import Namespace="%[1]s" %%>
<script runat="server">
const string C = "%[2]s";
static readonly string Many = string.Join(" ", System.Linq.Enumerable.Range(0, 30).Select(i => "and name <> 'deger" + i + "'"));
void One(IDbConnection c, string sql, object p) {
  using (var k = c.CreateCommand()) { k.CommandText = sql; if (p != null) { var x = k.CreateParameter(); x.ParameterName = "@p"; x.Value = p; k.Parameters.Add(x); } k.ExecuteScalar(); }
}
string Pipe() {
  var i = new System.Diagnostics.ProcessStartInfo(@"%[3]s", "info MSSQLLocalDB") { UseShellExecute = false, RedirectStandardOutput = true };
  using (var p = System.Diagnostics.Process.Start(i)) { var o = p.StandardOutput.ReadToEnd(); return o.Substring(o.IndexOf("np:")).Trim(); }
}
void All(System.Data.Common.DbConnection c) { using (c) { c.Open();
  using (var k = c.CreateCommand()) { k.CommandText = "select name from sys.objects where name <> 'READER 4111'"; using (var r = k.ExecuteReader()) while (r.Read()) { } }
  using (var k = c.CreateCommand()) { k.CommandText = "select count(*) from sys.objects where name <> 'SCALAR 4111'"; k.ExecuteScalar(); }
  using (var k = c.CreateCommand()) { k.CommandText = "declare @x int; set @x = 4111"; k.ExecuteNonQuery(); } } }
void Page_Load(object s, EventArgs e) {
  string m = Request.QueryString["m"];
  if (m == "oledb") { All(new System.Data.OleDb.OleDbConnection("Provider=" + Request.QueryString["v"] + ";Data Source=" + Pipe() + ";Initial Catalog=tempdb;Integrated Security=SSPI")); Response.Write("ok"); return; }
  if (m == "oledbtyped") { using (var c = new System.Data.OleDb.OleDbConnection("Provider=SQLOLEDB;Data Source=" + Pipe() + ";Initial Catalog=tempdb;Integrated Security=SSPI")) { c.Open(); using (var k = new System.Data.OleDb.OleDbCommand("select name from sys.objects where name <> 'TYPED 4111'", c)) using (var r = k.ExecuteReader()) while (r.Read()) { }
      var t = new DataTable(); new System.Data.OleDb.OleDbDataAdapter("select name from sys.schemas where name <> 'ADAPTER 4111'", c).Fill(t); } Response.Write("ok"); return; }
  if (m == "odbc") { All(new System.Data.Odbc.OdbcConnection("Driver={" + Request.QueryString["v"] + "};Server=" + Pipe() + ";Database=tempdb;Trusted_Connection=yes;TrustServerCertificate=yes")); Response.Write("ok"); return; }
  if (m == "odbctyped") { using (var c = new System.Data.Odbc.OdbcConnection("Driver={SQL Server};Server=" + Pipe() + ";Database=tempdb;Trusted_Connection=yes")) { c.Open(); using (var k = new System.Data.Odbc.OdbcCommand("select name from sys.objects where name <> 'TYPED 4111'", c)) using (var r = k.ExecuteReader()) while (r.Read()) { } } Response.Write("ok"); return; }
  using (var c = new SqlConnection(C)) { c.Open();
    switch (m) {
      case "short": for (int i = 0; i < 5; i++) One(c, "select top 1 name from sys.objects where name = @p and object_id > 3", "yok"); break;
      case "long": for (int i = 0; i < 5; i++) One(c, "select top 1 name from sys.objects where object_id = " + Environment.TickCount + " and name <> '" + Guid.NewGuid() + "' " + Many, null); break;
      case "text": One(c, "select name from sys.objects where name <> 'TEXT 4111' and object_id <> 4111", null); break;
      case "unicode": One(c, "select name from sys.objects where name <> N'UNI 4111 ''x'' 4111'", null); break;
      case "quoted": One(c, "set quoted_identifier off; select name from sys.objects where name <> \"DQ 4111\"", null); break;
      case "hex": One(c, "select name from sys.objects where object_id <> 0x4111 and object_id <> -4111 and object_id <> 4111.5e1 and name <> cast(4111 as varchar(9))", null); break;
      case "comment": One(c, "select name /* 4111 */ from sys.objects -- 4111\n where name <> 'x'", null); break;
      case "in": One(c, "select name from sys.objects where name in ('4111','a 4111','b') and object_id in (4111, 5, 6)", null); break;
      case "exec": One(c, "exec sp_executesql N'select name from sys.objects where name <> @a', N'@a nvarchar(50)', @a = N'EXEC 4111'", null); break;
      case "param": One(c, "select count(*) from sys.objects where name <> @p", "PARAM 4111"); break;
      case "convert": One(c, "select 1 where 1 = convert(int, 'CONVERT 4111')", null); break;
    } }
  Response.Write("ok");
}
</script>`

type deneyApp struct{ pool, ns, ver string }

const (
	yukYok, yukYok2, yukMetinsiz, yukMetinli = "yukYok", "yukYok2", "yukMetinsiz", "yukMetinli"
)

var deneyApps = []deneyApp{
	{orders, "System.Data.SqlClient", ""},
	{"itMDS30", "Microsoft.Data.SqlClient", "3.0.1"},
	{"itMDS31", "Microsoft.Data.SqlClient", "3.1.7"},
	{yukYok, "System.Data.SqlClient", ""},
	{yukYok2, "System.Data.SqlClient", ""},
	{yukMetinsiz, "System.Data.SqlClient", ""},
	{yukMetinli, "System.Data.SqlClient", ""},
}

type deneySink struct {
	mu    sync.Mutex
	lines map[string][]string
	bytes map[string]int
	spans map[string]int
}

func TestSQLDeney(t *testing.T) {
	agent, old := os.Getenv("CMA_IT_AGENT"), os.Getenv("CMA_IT_OLD_AGENT")
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIIS")
	w := &iisIT{t: t, base: base, ports: map[string]int{foreign: 8299, pay: 8298}}
	for i, a := range deneyApps {
		w.ports[a.pool] = 8201 + i
	}
	w.provision()
	tool, _ := filepath.Glob(`C:\Program Files\Microsoft SQL Server\*\Tools\Binn\SqlLocalDB.exe`)
	t.Logf("tool %v", tool)
	t.Log(powershell(t, `Get-ChildItem HKLM:\SOFTWARE\Classes | Where-Object { $_.PSChildName -match '^(SQLOLEDB|SQLNCLI11|MSOLEDBSQL|MSOLEDBSQL19)$' } | ForEach-Object PSChildName; Get-OdbcDriver | Where-Object Platform -eq '64-bit' | ForEach-Object Name`))
	var ps strings.Builder
	ps.WriteString("$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; Import-Module WebAdministration; ")
	for _, a := range deneyApps {
		dir := w.dir(a.pool)
		page := fmt.Sprintf(deneyPage, a.ns, deneyConn, tool[0])
		page = strings.Replace(page, "\n", "\n<%@ Import Namespace=\"System.Linq\" %>\n", 1)
		config := itWebConfig("4.8")
		if a.ver != "" {
			src := filepath.Join(base, "src", a.pool)
			_ = os.MkdirAll(src, 0o755)
			writeFile(t, filepath.Join(src, "a.csproj"), fmt.Sprintf(`<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net48</TargetFramework><AutoGenerateBindingRedirects>true</AutoGenerateBindingRedirects><GenerateBindingRedirectsOutputType>true</GenerateBindingRedirectsOutputType><NuGetAudit>false</NuGetAudit></PropertyGroup><ItemGroup><PackageReference Include="%s" Version="%s" /></ItemGroup></Project>`, a.ns, a.ver))
			writeFile(t, filepath.Join(src, "a.cs"), "public class DeneyMarker {}")
			out, err := exec.Command("dotnet", "build", "-c", "Release", "-o", filepath.Join(dir, "bin"), src).CombinedOutput()
			if err != nil {
				t.Errorf("%s: %v\n%s", a.pool, err, out)
			}
			if b, err := os.ReadFile(filepath.Join(dir, "bin", "a.dll.config")); err == nil {
				config = strings.Replace(string(b), "<configuration>", `<configuration><system.web><compilation targetFramework="4.8" /><httpRuntime targetFramework="4.8" /></system.web>`, 1)
			}
			page = strings.Replace(page, "\n", "\n<%@ Assembly Name=\""+a.ns+"\" %>\n", 1)
			t.Log(a.pool, powershell(t, `[Reflection.AssemblyName]::GetAssemblyName('`+filepath.Join(dir, "bin", "Microsoft.Data.SqlClient.dll")+`').FullName`))
		}
		writeFile(t, filepath.Join(dir, "web.config"), config)
		writeFile(t, filepath.Join(dir, "sql.aspx"), page)
		fmt.Fprintf(&ps, `$p='IIS:\AppPools\%[1]s'; Set-ItemProperty $p processModel.identityType LocalSystem; Set-ItemProperty $p processModel.loadUserProfile $true; Set-ItemProperty $p processModel.setProfileEnvironment $true; `, a.pool)
	}
	powershell(t, ps.String())
	if out, err := exec.Command(appcmdPath(), "set", "config", "-section:system.applicationHost/applicationPools",
		"/+[name='"+yukMetinsiz+"'].environmentVariables.[name='OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED',value='false']", "/commit:apphost").CombinedOutput(); err != nil {
		t.Fatalf("appcmd: %v: %s", err, out)
	}
	time.Sleep(5 * time.Second)

	sink := &deneySink{lines: map[string][]string{}, bytes: map[string]int{}, spans: map[string]int{}}
	l, err := net.Listen("tcp", traceSinkAddr)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/traces" {
			req := ptraceotlp.NewExportRequest()
			if req.UnmarshalProto(b) == nil {
				sink.take(req.Traces())
			}
		}
		rw.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go func() { _ = hs.Serve(l) }()
	defer func() { _ = hs.Close() }()

	for _, a := range deneyApps { // the first start of the database
		s := ""
		for try := range 40 {
			if s = w.deneyGet(a.pool, "sql.aspx?m=text", ""); strings.HasPrefix(s, "200") {
				t.Logf("BEFORE %s ok after %d", a.pool, try)
				break
			}
			time.Sleep(4 * time.Second)
		}
		if !strings.HasPrefix(s, "200") {
			t.Errorf("BEFORE %s %s", a.pool, s)
		}
	}

	cfgPath := filepath.Join(base, "data", "agent.yaml")
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0o755)
	writeFile(t, cfgPath, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\n", traceSinkAddr, itEnv, filepath.Join(base, "data", "state")))
	t.Cleanup(func() { forceRemove(t) })
	run := func(exe string, args ...string) {
		out, err := exec.Command(exe, args...).CombinedOutput()
		t.Logf("%v: %v\n%s", args, err, out)
	}
	before := w.config()
	traced := []string{orders, "itMDS30", "itMDS31", yukMetinsiz, yukMetinli}
	// The agent before this change: yukMetinsiz has the variable already.
	run(old, "install", "-config", cfgPath, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"), "-iis-pools", strings.Join(traced, ","))
	installed := installedExePath(filepath.Join(base, "app"))
	run(installed, "enable")
	time.Sleep(20 * time.Second)
	for _, p := range traced {
		w.recycle(p)
	}
	w.waitState(installed, orders, "aktif")
	t.Logf("UPGRADE old: %v", w.pool(orders).Env)
	pids := w.pids()
	powershell(t, `$ErrorActionPreference='Stop'; Stop-Service `+ServiceName+`; Start-Sleep 3; Copy-Item -Force '`+agent+`' '`+installed+`'; Start-Service `+ServiceName)
	for end := time.Now().Add(6 * time.Minute); time.Now().Before(end) && w.pool(orders).Env["OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED"] == ""; {
		time.Sleep(5 * time.Second)
	}
	time.Sleep(20 * time.Second)
	w.sameProcesses("upgrade", pids)
	for _, p := range traced {
		x := w.pool(p)
		t.Logf("UPGRADE %s: text=%q keep=%v n=%d", p, x.Env["OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED"], x.KeepOnChange, len(x.Env))
	}
	run(installed, "pools")
	for _, p := range traced {
		w.recycle(p)
	}
	w.waitState(installed, orders, "aktif")
	run(installed, "pools")

	want, order := map[string]string{}, []string{}
	ask := func(pool, page string) {
		id := fmt.Sprintf("%032x", 0xabc000+len(order))
		want[id] = fmt.Sprintf("%s %s → %s", pool, page, w.deneyGet(pool, page, id))
		order = append(order, id)
	}
	for _, m := range []string{"text", "unicode", "quoted", "hex", "comment", "in", "exec", "param", "convert", "short", "long",
		"oledb&v=SQLOLEDB", "oledb&v=MSOLEDBSQL", "oledbtyped", "odbc&v=ODBC+Driver+17+for+SQL+Server", "odbc&v=SQL+Server", "odbctyped"} {
		ask(orders, "sql.aspx?m="+m)
	}
	ask(yukMetinsiz, "sql.aspx?m=text")
	ask("itMDS30", "sql.aspx?m=text")
	ask("itMDS31", "sql.aspx?m=text")
	time.Sleep(20 * time.Second)
	sink.mu.Lock()
	for _, id := range order {
		t.Logf("RESULT %s\n      %s", want[id], strings.Join(sink.lines[id], "\n      "))
	}
	sink.lines = map[string][]string{}
	sink.mu.Unlock()

	w.deneyYuk(sink)

	run(installed, "disable")
	for _, p := range traced {
		w.recycle(p)
	}
	run(installed, "uninstall")
	t.Logf("RESULT applicationHost.config byte for byte: %v", bytes.Equal(before, w.config()))
}

func (w *iisIT) deneyYuk(sink *deneySink) {
	t := w.t
	pools := []string{yukYok, yukYok2, yukMetinsiz, yukMetinli}
	hc := &http.Client{Timeout: time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}
	bad := 0
	var mu sync.Mutex
	call := func(pool, m string) time.Duration {
		start := time.Now()
		resp, err := hc.Get(strings.Replace(w.url(pool), "default.aspx", "sql.aspx?m="+m, 1))
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		if err != nil || resp.StatusCode != 200 {
			mu.Lock()
			bad++
			mu.Unlock()
		}
		return time.Since(start)
	}
	steady := func(pool, m string, rate int, d time.Duration) []time.Duration {
		var out []time.Duration
		var wg sync.WaitGroup
		gap := time.Second / time.Duration(rate)
		start := time.Now()
		for i := range int(d / gap) {
			time.Sleep(time.Until(start.Add(time.Duration(i) * gap)))
			wg.Go(func() {
				x := call(pool, m)
				mu.Lock()
				out = append(out, x)
				mu.Unlock()
			})
		}
		wg.Wait()
		slices.Sort(out)
		return out
	}
	handle := map[string]windows.Handle{}
	for _, p := range pools {
		pid, _ := w.hit(p)
		var n uint32
		_, _ = fmt.Sscan(pid, &n)
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, n)
		if err != nil {
			t.Fatal(err)
		}
		handle[p] = h
	}
	for range 2 { // warm
		for _, p := range pools {
			steady(p, "short", 150, 6*time.Second)
			steady(p, "long", 150, 6*time.Second)
		}
	}
	type m struct{ p50, p95, cpu float64 }
	got := map[string][]m{}
	const rounds = 10
	for round := range rounds {
		for _, i := range rand.Perm(len(pools)) {
			p := pools[i]
			for _, page := range []string{"short", "long"} {
				time.Sleep(6 * time.Second)
				sink.mu.Lock()
				sink.bytes, sink.spans = map[string]int{}, map[string]int{}
				sink.mu.Unlock()
				was := deneyCPU(t, handle[p])
				took := steady(p, page, 100, 5*time.Second)
				time.Sleep(7 * time.Second)
				x := m{float64(took[len(took)/2].Microseconds()) / 1000, float64(took[len(took)*95/100].Microseconds()) / 1000, (deneyCPU(t, handle[p]) - was) / float64(len(took))}
				got[page+p] = append(got[page+p], x)
				sink.mu.Lock()
				t.Logf("ROUND %d %s %s p50=%.3f p95=%.3f cpu=%.4f bytes/istek=%d span/istek=%.2f", round, page, p, x.p50, x.p95, x.cpu, sink.bytes[strings.ToLower(p)]/len(took), float64(sink.spans[strings.ToLower(p)])/float64(len(took)))
				sink.mu.Unlock()
			}
		}
	}
	med := func(v []float64) float64 { slices.Sort(v); return (v[len(v)/2] + v[(len(v)-1)/2]) / 2 }
	for _, page := range []string{"short", "long"} {
		for _, from := range []string{yukYok, yukMetinsiz} {
			for _, p := range pools {
				if from == yukMetinsiz && p != yukMetinli {
					continue
				}
				line := ""
				for name, f := range map[string]func(m) float64{"p50": func(x m) float64 { return x.p50 }, "p95": func(x m) float64 { return x.p95 }, "cpu": func(x m) float64 { return x.cpu }} {
					var v, diff []float64
					for i, x := range got[page+p] {
						v = append(v, f(x))
						diff = append(diff, f(x)-f(got[page+from][i]))
					}
					var draws []float64
					for range 4000 {
						var d []float64
						for range diff {
							d = append(d, diff[rand.IntN(len(diff))])
						}
						draws = append(draws, med(d))
					}
					slices.Sort(draws)
					line += fmt.Sprintf(" %s %.3f fark(%s) %+.3f [%+.3f; %+.3f]", name, med(slices.Clone(v)), from, med(slices.Clone(diff)), draws[100], draws[3900])
				}
				t.Logf("YUK %s %s%s", page, p, line)
			}
		}
	}
	t.Logf("YUK answers that were not 200: %d", bad)
}

var deneyMHz = sync.OnceValue(func() float64 {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		panic(err)
	}
	defer k.Close()
	mhz, _, _ := k.GetIntegerValue("~MHz")
	return float64(mhz) * 1000
})

func deneyCPU(t *testing.T, h windows.Handle) float64 {
	var cycles uint64
	if r, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryProcessCycleTime").Call(uintptr(h), uintptr(unsafe.Pointer(&cycles))); r == 0 {
		t.Fatal(err)
	}
	return float64(cycles) / deneyMHz()
}

func (w *iisIT) deneyGet(pool, page, trace string) string {
	req, _ := http.NewRequest(http.MethodGet, strings.Replace(w.url(pool), "default.aspx", page, 1), nil)
	if trace != "" {
		req.Header.Set("traceparent", "00-"+trace+"-00f067aa0ba902b7-01")
	}
	resp, err := (&http.Client{Timeout: 120 * time.Second}).Do(req)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	s := strings.Join(strings.Fields(string(b)), " ")
	if len(s) > 500 {
		if i := strings.Index(s, "Exception Details"); i > 0 {
			s = s[i:]
		} else if i := strings.Index(s, "Compiler Error"); i > 0 {
			s = s[i:]
		}
		s = s[:min(500, len(s))]
	}
	return resp.Status + " " + s
}

func (s *deneySink) take(td ptrace.Traces) {
	s.mu.Lock()
	defer s.mu.Unlock()
	flat := func(m pcommon.Map) (at []string) {
		for k, v := range m.All() {
			at = append(at, k+"="+v.AsString())
		}
		sort.Strings(at)
		return at
	}
	for _, rs := range td.ResourceSpans().All() {
		svc := ""
		if v, ok := rs.Resource().Attributes().Get("service.name"); ok {
			svc = v.AsString()
		}
		for _, ss := range rs.ScopeSpans().All() {
			for _, sp := range ss.Spans().All() {
				at := flat(sp.Attributes())
				s.spans[svc]++
				for _, x := range at {
					s.bytes[svc] += len(x)
				}
				id := sp.TraceID().String()
				if !strings.HasPrefix(id, "00000000") {
					continue
				}
				var ev []string
				for _, e := range sp.Events().All() {
					ev = append(ev, e.Name()+fmt.Sprint(flat(e.Attributes())))
				}
				s.lines[id] = append(s.lines[id], fmt.Sprintf("%s ← %s %s %s %q [%s] %v status=%q events=%.900s", sp.SpanID(), sp.ParentSpanID(), svc, sp.Kind(), sp.Name(), ss.Scope().Name(), at, sp.Status().Message(), fmt.Sprint(ev)))
			}
		}
	}
}
