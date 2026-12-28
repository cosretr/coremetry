//go:build windows && integration

package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
)

const deneyConn = `Data Source=(localdb)\\MSSQLLocalDB;Initial Catalog=tempdb;Integrated Security=true;Connect Timeout=60;TrustServerCertificate=true`

// %[1]s namespace of SqlClient
const deneyPage = `<%%@ Page Language="C#" Async="true" %%>
<%%@ Import Namespace="System.Data" %%>
<%%@ Import Namespace="%[1]s" %%>
<script runat="server">
const string C = "%[2]s";
void Page_Load(object s, EventArgs e) {
  string m = Request.QueryString["m"];
  if (m == "async") { RegisterAsyncTask(new PageAsyncTask(async () => {
      using (var c = new SqlConnection(C)) { await c.OpenAsync();
        using (var k = new SqlCommand("select name from sys.objects where name <> 'ASYNC 4111'", c)) using (var r = await k.ExecuteReaderAsync()) { while (await r.ReadAsync()) { } } }
      Response.Write("ok"); })); return; }
  using (var c = new SqlConnection(C)) { c.Open(); var k = c.CreateCommand();
    switch (m) {
      case "reader": k.CommandText = "select name from sys.objects where name <> 'READER 4111' and object_id > 42"; using (var r = k.ExecuteReader()) while (r.Read()) { } break;
      case "scalar": k.CommandText = "select count(*) from sys.objects where name <> @p"; k.Parameters.AddWithValue("@p", "x"); k.ExecuteScalar(); break;
      case "nonquery": k.CommandText = "declare @x int; set @x = 7"; k.ExecuteNonQuery(); break;
      case "sp": k.CommandText = "sp_databases"; k.CommandType = CommandType.StoredProcedure; using (var r = k.ExecuteReader()) while (r.Read()) { } break;
      case "adapter": var t = new DataTable(); new SqlDataAdapter("select name from sys.schemas", c).Fill(t); break;
      case "error": k.CommandText = "select * from yok_4111"; try { k.ExecuteScalar(); } catch (SqlException) { } break;
    } }
  Response.Write("ok");
}
</script>`

const deneyEF = `<%%@ Page Language="C#" %%><%%@ Import Namespace="System.Linq" %%><%% var c = new System.Data.Entity.DbContext("%s"); var x = c.Database.SqlQuery<int>("select 1 from sys.schemas where name <> 'EF 4111'").ToList(); Response.Write("ok"); %%>`

const deneyAsmx = `<%%@ WebService Language="C#" Class="Q" %%>
using System.Web.Services; using System.Data.SqlClient;
[WebService(Namespace="urn:q")] public class Q : WebService { [WebMethod] public string Run() {
 using (var c = new SqlConnection("%[1]s")) { c.Open(); new SqlCommand("select name from sys.schemas where name <> 'ASMX'", c).ExecuteScalar(); } return "ok"; } }`

const deneySvc = `<%%@ ServiceHost Language="C#" Service="Q2" %%>
using System.ServiceModel; using System.Data.SqlClient;
[ServiceContract(Namespace="urn:q")] public interface IQ2 { [OperationContract] string Run(); }
public class Q2 : IQ2 { public string Run() {
 using (var c = new SqlConnection("%[1]s")) { c.Open(); new SqlCommand("select name from sys.schemas where name <> 'WCF'", c).ExecuteScalar(); } return "ok"; } }`

type deneyApp struct{ pool, ns, pkg, ver string }

var deneyApps = []deneyApp{
	{orders, "System.Data.SqlClient", "", ""},
	{pay, "System.Data.SqlClient", "", ""},
	{other, "System.Data.SqlClient", "", ""}, // classic pipeline
	{"itEF", "System.Data.SqlClient", "EntityFramework", "6.5.1"},
	{"itSDS", "System.Data.SqlClient", "System.Data.SqlClient", "4.9.0"},
	{"itMDS1", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "1.1.4"},
	{"itMDS2", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "2.1.7"},
	{"itMDS3", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "3.1.7"},
	{"itMDS4", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "4.1.1"},
	{"itMDS5", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "5.2.2"},
	{"itMDS6", "Microsoft.Data.SqlClient", "Microsoft.Data.SqlClient", "6.0.2"},
}

type deneySink struct {
	mu    sync.Mutex
	lines map[string][]string // by trace
}

func TestSQLDeney(t *testing.T) {
	agent := os.Getenv("CMA_IT_AGENT")
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIIS")
	w := &iisIT{t: t, base: base, ports: map[string]int{foreign: 8299}}
	for i, a := range deneyApps {
		w.ports[a.pool] = 8201 + i
	}
	w.provision()
	var ps strings.Builder
	ps.WriteString("$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; Import-Module WebAdministration; ")
	for _, a := range deneyApps {
		dir := w.dir(a.pool)
		if a.pkg != "" {
			src := filepath.Join(base, "src", a.pool)
			_ = os.MkdirAll(src, 0o755)
			writeFile(t, filepath.Join(src, "a.csproj"), fmt.Sprintf(`<Project Sdk="Microsoft.NET.Sdk"><PropertyGroup><TargetFramework>net48</TargetFramework><AutoGenerateBindingRedirects>true</AutoGenerateBindingRedirects><GenerateBindingRedirectsOutputType>true</GenerateBindingRedirectsOutputType><NuGetAudit>false</NuGetAudit></PropertyGroup><ItemGroup><PackageReference Include="%s" Version="%s" /></ItemGroup></Project>`, a.pkg, a.ver))
			writeFile(t, filepath.Join(src, "a.cs"), "public class DeneyMarker {}")
			out, err := exec.Command("dotnet", "build", "-c", "Release", "-o", filepath.Join(dir, "bin"), src).CombinedOutput()
			if err != nil {
				t.Errorf("%s: %v\n%s", a.pool, err, out)
			}
			if b, err := os.ReadFile(filepath.Join(dir, "bin", "a.dll.config")); err == nil {
				s := strings.Replace(string(b), "<configuration>", `<configuration><system.web><compilation targetFramework="4.8" /><httpRuntime targetFramework="4.8" /></system.web>`, 1)
				writeFile(t, filepath.Join(dir, "web.config"), s)
			}
		}
		page := fmt.Sprintf(deneyPage, a.ns, deneyConn)
		if a.ns != "System.Data.SqlClient" || a.pkg == a.ns {
			page = strings.Replace(page, "\n", "\n<%@ Assembly Name=\""+a.ns+"\" %>\n", 1)
		}
		writeFile(t, filepath.Join(dir, "sql.aspx"), page)
		if a.pool == "itEF" {
			writeFile(t, filepath.Join(dir, "ef.aspx"), fmt.Sprintf(deneyEF, deneyConn))
		}
		if a.pool == orders {
			writeFile(t, filepath.Join(dir, "q.asmx"), fmt.Sprintf(deneyAsmx, deneyConn))
			writeFile(t, filepath.Join(dir, "q.svc"), fmt.Sprintf(deneySvc, deneyConn))
		}
		fmt.Fprintf(&ps, `$p='IIS:\AppPools\%[1]s'; Set-ItemProperty $p processModel.identityType LocalSystem; Set-ItemProperty $p processModel.loadUserProfile $true; Set-ItemProperty $p processModel.setProfileEnvironment $true; `, a.pool)
	}
	fmt.Fprintf(&ps, `Set-ItemProperty 'IIS:\AppPools\%s' managedPipelineMode Classic`, other)
	powershell(t, ps.String())
	time.Sleep(5 * time.Second)

	sink := &deneySink{lines: map[string][]string{}}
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

	// Works at all, without tracing?
	for _, a := range deneyApps {
		t.Logf("BEFORE %s %s", a.pool, w.deneyGet(a.pool, "sql.aspx?m=reader", ""))
	}

	cfgPath := filepath.Join(base, "data", "agent.yaml")
	_ = os.MkdirAll(filepath.Dir(cfgPath), 0o755)
	writeFile(t, cfgPath, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\n", traceSinkAddr, itEnv, filepath.Join(base, "data", "state")))
	t.Cleanup(func() { forceRemove(t) })
	run := func(exe string, args ...string) {
		out, err := exec.Command(exe, args...).CombinedOutput()
		t.Logf("%v: %v\n%s", args, err, out)
	}
	run(agent, "install", "-config", cfgPath, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"), "-iis-pools", "all")
	installed := installedExePath(filepath.Join(base, "app"))
	run(installed, "enable")
	time.Sleep(10 * time.Second)

	round := func(name string) {
		n := 0
		want := map[string]string{}
		var order []string
		for _, a := range deneyApps {
			pages := []string{"sql.aspx?m=reader", "sql.aspx?m=scalar", "sql.aspx?m=nonquery", "sql.aspx?m=sp", "sql.aspx?m=adapter", "sql.aspx?m=error", "sql.aspx?m=async", "sql.aspx?m=reader"}
			if a.pool == "itEF" {
				pages = append(pages, "ef.aspx")
			}
			if a.pool == orders {
				pages = append(pages, "ASMX", "WCF")
			}
			for _, p := range pages {
				n++
				id := fmt.Sprintf("%032x", 0xabc000+n+len(name)*1000)
				res := w.deneyGet(a.pool, p, id)
				want[id] = fmt.Sprintf("%s %s %s → %s", name, a.pool, p, res)
				order = append(order, id)
			}
		}
		time.Sleep(25 * time.Second)
		sink.mu.Lock()
		defer sink.mu.Unlock()
		for _, id := range order {
			t.Logf("RESULT %s\n      %s", want[id], strings.Join(sink.lines[id], "\n      "))
			delete(sink.lines, id)
		}
		var rest []string
		for id, ls := range sink.lines {
			for _, x := range ls {
				if strings.Contains(x, "db.") {
					rest = append(rest, id+" "+x)
				}
			}
		}
		sort.Strings(rest)
		t.Logf("%s: DB SPANS IN OTHER TRACES: %d\n%s", name, len(rest), strings.Join(rest, "\n"))
		sink.lines = map[string][]string{}
	}
	for _, a := range deneyApps {
		w.recycle(a.pool)
	}
	run(installed, "pools")
	round("now")

	for _, a := range deneyApps {
		if out, err := exec.Command(appcmdPath(), "set", "config", "-section:system.applicationHost/applicationPools",
			"/+[name='"+a.pool+"'].environmentVariables.[name='OTEL_DOTNET_AUTO_SQLCLIENT_NETFX_ILREWRITE_ENABLED',value='true']", "/commit:apphost").CombinedOutput(); err != nil {
			t.Logf("appcmd: %v: %s", err, out)
		}
	}
	time.Sleep(3 * time.Second)
	for _, a := range deneyApps {
		w.recycle(a.pool)
	}
	round("ilrewrite")
}

func (w *iisIT) deneyGet(pool, page, trace string) string {
	url := strings.Replace(w.url(pool), "default.aspx", page, 1)
	method, body, soap := http.MethodGet, "", ""
	if page == "ASMX" {
		url = strings.Replace(w.url(pool), "default.aspx", "q.asmx", 1)
		method, soap = http.MethodPost, "urn:q/Run"
	}
	if page == "WCF" {
		url = strings.Replace(w.url(pool), "default.aspx", "q.svc", 1)
		method, soap = http.MethodPost, "urn:q/IQ2/Run"
	}
	if soap != "" {
		body = `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><Run xmlns="urn:q"/></s:Body></s:Envelope>`
	}
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if soap != "" {
		req.Header.Set("Content-Type", "text/xml; charset=utf-8")
		req.Header.Set("SOAPAction", `"`+soap+`"`)
	}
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
	if len(s) > 600 {
		if i := strings.Index(s, "Exception Details"); i > 0 {
			s = s[i:]
		}
		s = s[:min(600, len(s))]
	}
	return resp.Status + " " + s
}

func (s *deneySink) take(td ptrace.Traces) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rs := range td.ResourceSpans().All() {
		svc := ""
		if v, ok := rs.Resource().Attributes().Get("service.name"); ok {
			svc = v.AsString()
		}
		for _, ss := range rs.ScopeSpans().All() {
			for _, sp := range ss.Spans().All() {
				var at []string
				for k, v := range sp.Attributes().All() {
					if strings.HasPrefix(k, "db.") || strings.HasPrefix(k, "server.") || strings.HasPrefix(k, "error") {
						at = append(at, k+"="+v.AsString())
					}
				}
				sort.Strings(at)
				id := sp.TraceID().String()
				s.lines[id] = append(s.lines[id], fmt.Sprintf("%s ← %s %s %s %q [%s] %s %v", sp.SpanID(), sp.ParentSpanID(), svc, sp.Kind(), sp.Name(), ss.Scope().Name(), sp.EndTimestamp().AsTime().Sub(sp.StartTimestamp().AsTime()), at))
			}
		}
	}
}
