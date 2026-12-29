//go:build windows && integration

package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

// SQL steps (docs/agent/iis-tracing-plan.md, "SQL adımları"): the queries of
// an application that uses .NET Framework's own SqlClient are in its trace,
// with their text and without the values in it, and an application whose
// driver cannot be seen is named.

const (
	sqlPool    = "itSql"
	sqlService = "itsql"
	sqlTrace   = "6cf92f3577b34da6a3ce929d0e0e4736"
	// What may not leave the server.
	sqlSecret = "SECRET4111"
	sqlNumber = "987654321"
)

// The database is the LocalDB of the machine. It belongs to the account of the
// pool and needs that account's profile, so the pool runs as LocalSystem: that
// is for this test alone, no pool in production needs it.
const sqlConn = `Data Source=(localdb)\\MSSQLLocalDB;Initial Catalog=tempdb;Integrated Security=true;Connect Timeout=60`

const sqlPage = `<%@ Page Language="C#" %>
<%@ Import Namespace="System.Data" %>
<%@ Import Namespace="System.Data.SqlClient" %>
<% using (var c = new SqlConnection("` + sqlConn + `")) {
  c.Open();
  var k = new SqlCommand("select name from sys.objects where name <> '` + sqlSecret + `' and name <> N'` + sqlSecret + `' and object_id <> ` + sqlNumber + `", c);
  k.ExecuteScalar();
  k = new SqlCommand("select count(*) from sys.schemas where name <> @p", c); k.Parameters.AddWithValue("@p", "` + sqlSecret + `");
  using (var r = k.ExecuteReader()) while (r.Read()) { }
  k = new SqlCommand("sp_databases", c) { CommandType = CommandType.StoredProcedure };
  k.ExecuteNonQuery();
} %>ok`

// sqlWant — the texts of the page's three steps.
var sqlWant = []string{
	"select name from sys.objects where name <> ? and name <> ? and object_id <> ?",
	"select count(*) from sys.schemas where name <> @p",
	"sp_databases",
}

// unseenSource has the identity of the driver the instrumentation cannot see.
const unseenSource = `[assembly: System.Reflection.AssemblyVersion("3.0.0.0")]
namespace Microsoft.Data.SqlClient { public class SqlCommand { } }
`

// sqlApps prepares them before the sites exist.
func (w *iisIT) sqlApps(ps *strings.Builder) {
	w.t.Helper()
	writeFile(w.t, filepath.Join(w.dir(sqlPool), "sql.aspx"), sqlPage)
	fmt.Fprintf(ps, `$p='IIS:\AppPools\%s'; Set-ItemProperty $p processModel.identityType LocalSystem; Set-ItemProperty $p processModel.loadUserProfile $true; Set-ItemProperty $p processModel.setProfileEnvironment $true; `, sqlPool)
	bin, src := filepath.Join(w.dir(pay), "bin"), filepath.Join(w.base, "unseen.cs")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		w.t.Fatal(err)
	}
	writeFile(w.t, src, unseenSource)
	csc := filepath.Join(os.Getenv("windir"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`)
	if out, err := exec.Command(csc, "/nologo", "/target:library", "/out:"+filepath.Join(bin, "Microsoft.Data.SqlClient.dll"), src).CombinedOutput(); err != nil {
		w.t.Fatalf("csc: %v: %s", err, out)
	}
}

func (w *iisIT) callSQL(trace string) (int, string) {
	w.t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.Replace(w.url(sqlPool), "default.aspx", "sql.aspx", 1), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	if trace != "" {
		req.Header.Set("traceparent", "00-"+trace+"-"+joinCaller+"-01")
	}
	resp, err := (&http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// startSQL waits for the database: its first start creates it and takes a
// minute.
func (w *iisIT) startSQL() {
	w.t.Helper()
	start := time.Now()
	for {
		status, body := w.callSQL("")
		if status == http.StatusOK {
			w.t.Logf("the database answers after %s", time.Since(start).Round(time.Second))
			return
		}
		if time.Since(start) > 4*time.Minute {
			w.t.Errorf("no database: %d %.3000s", status, body)
			w.t.Fatalf("SQL Server:\n%s", sqlLogs())
		}
		time.Sleep(5 * time.Second)
	}
}

// sqlLogs — why it did not start. The logs are in the profile of LocalSystem;
// the web page only says that the process failed.
func sqlLogs() string {
	out, _ := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `
$d = "$env:windir\System32\config\systemprofile\AppData\Local\Microsoft\Microsoft SQL Server Local DB\Instances\MSSQLLocalDB"
Get-ChildItem $d -ErrorAction SilentlyContinue | Format-Table Name, Length, LastWriteTime | Out-String -Width 200
Get-ChildItem "$d\error*.log" -ErrorAction SilentlyContinue | ForEach-Object { "== $($_.Name)"; Get-Content $_.FullName -Tail 60 }
Get-Process sqlservr -ErrorAction SilentlyContinue | Format-Table Id, StartTime, WorkingSet64 | Out-String
Get-WinEvent -FilterHashtable @{LogName='Application'; ProviderName='SQLLocalDB*','MSSQL*','Application Error'} -MaxEvents 25 -ErrorAction SilentlyContinue | Format-List TimeCreated, ProviderName, Id, Message | Out-String -Width 400`).CombinedOutput()
	return string(out)
}

// sqlStep is one span of the SQL application; all is every value in it and its
// events, and of its resource.
type sqlStep struct {
	trace, scope, text string
	kind               ptrace.SpanKind
	all                []string
}

func newSQLStep(rs ptrace.ResourceSpans, scope string, sp ptrace.Span) sqlStep {
	s := sqlStep{trace: sp.TraceID().String(), scope: scope, kind: sp.Kind(), all: []string{sp.Name(), sp.Status().Message()}}
	add := func(m pcommon.Map) {
		for k, v := range m.All() {
			s.all = append(s.all, k+"="+v.AsString())
		}
	}
	add(rs.Resource().Attributes())
	add(sp.Attributes())
	for _, e := range sp.Events().All() {
		s.all = append(s.all, e.Name())
		add(e.Attributes())
	}
	if v, ok := sp.Attributes().Get("db.query.text"); ok {
		s.text = v.AsString()
	}
	return s
}

// sqlSteps — one request of the page, then the same with nobody's header, as a
// browser would.
func (w *iisIT) sqlSteps(sink *traceSink, installed string) {
	w.t.Helper()
	for _, trace := range []string{sqlTrace, ""} {
		if status, body := w.callSQL(trace); status != http.StatusOK || strings.TrimSpace(body) != "ok" {
			w.t.Fatalf("sql.aspx: %d %.3000s", status, body)
		}
	}
	ofTrace := func() (texts []string, all []sqlStep) {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		for _, s := range sink.sql {
			if s.trace == sqlTrace && strings.HasSuffix(s.scope, ".SqlClient") && s.kind == ptrace.SpanKindClient {
				texts = append(texts, s.text)
			}
		}
		return texts, slices.Clone(sink.sql)
	}
	var texts []string
	var all []sqlStep
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
		if texts, all = ofTrace(); len(texts) >= len(sqlWant) {
			break
		}
	}
	w.t.Logf("RESULT the SQL steps of one request: %q", texts)
	slices.Sort(texts)
	if want := slices.Sorted(slices.Values(sqlWant)); !slices.Equal(texts, want) {
		w.t.Errorf("SQL steps %q, want %q", texts, want)
	}
	for _, s := range all {
		for _, v := range s.all {
			if strings.Contains(v, sqlSecret) || strings.Contains(v, sqlNumber) {
				w.t.Errorf("a value of the query left the server: %s", v)
			}
		}
	}
	out, err := exec.Command(installed, "pools").CombinedOutput()
	if err != nil || !strings.Contains(string(out), pay+": "+pay+"/ uygulamas") || !strings.Contains(string(out), "Microsoft.Data.SqlClient 3.x") {
		w.t.Errorf("pools does not name the driver that cannot be seen (%v):\n%s", err, out)
	}
}
