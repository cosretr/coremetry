//go:build windows && integration

package main

import (
	"cmp"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// TestWindowsTracingLoad measures what tracing costs an application in IIS
// (docs/agent/iis-tracing-plan.md, "Yük ölçümü"). It is no pass-or-fail check
// of speed and not part of CI: the workflow "IIS izleme yükü" runs it when
// somebody asks. Needs, else it skips:
//
//	CMA_IT_AGENT        coremetry-agent.exe built with -tags dotnetauto
//	CMA_IT_LOAD         64 or 32, the bits of the pools
//	CMA_IT_LOAD_ROUNDS  how often every pool is measured (20)
//	CMA_IT_LOAD_RESTARTS  how often every pool is restarted under load (8)
//	CMA_IT_LOAD_SOAK    minutes of the last part (20)
//
// Three pools run the same application: two are not traced (their difference is
// the noise of the machine), one is traced by the agent. Every round measures
// each of them once from a cold start, in random order, alone on the machine
// but for the agent, the load generator and the receiver of the data.
func TestWindowsTracingLoad(t *testing.T) {
	agent, bits := os.Getenv("CMA_IT_AGENT"), os.Getenv("CMA_IT_LOAD")
	if agent == "" || bits != "64" && bits != "32" {
		t.Skip("CMA_IT_AGENT / CMA_IT_LOAD not set")
	}
	number := func(name string, def int) int {
		if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
			return n
		}
		return def
	}
	l := newLoadIT(t, agent, bits)
	t.Logf("RESULT machine: %d processors; %s bit pools", windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS), bits)
	l.measure(loadOff, false) // the first process of the day pays for the disk
	l.measure(loadOn, false)
	for round := range number("CMA_IT_LOAD_ROUNDS", 20) {
		for _, i := range rand.Perm(len(loadPools)) {
			pool := loadPools[i]
			m := l.measure(pool, true)
			t.Logf("ROUND %d %s %s", round+1, pool, m)
		}
	}
	l.summary()
	l.restarts(number("CMA_IT_LOAD_RESTARTS", 8))
	l.soak(time.Duration(number("CMA_IT_LOAD_SOAK", 20)) * time.Minute)
	l.troubles()
}

const (
	loadOff  = "yukKapali"
	loadOff2 = "yukKapali2"
	loadOn   = "yukAcik"
	loadWarm = "yukAcikHazir" // traced, and IIS calls /start before users do; only for restarts
)

var loadPools = []string{loadOff, loadOff2, loadOn}

// loadCode is the application. /light does nothing: the cost of tracing alone
// shows. /work computes for a few milliseconds and calls another service.
// /start is what a large application does at its first request: it touches
// much of .NET Framework.
const loadCode = `
using System; using System.Collections.Generic; using System.IO; using System.Linq; using System.Net; using System.Web;
[assembly: System.Reflection.AssemblyVersion("1.0.0.0")]
public class App : IHttpHandler {
  static readonly byte[] data = new byte[1 << 16];
  public bool IsReusable { get { return true; } }
  public void ProcessRequest(HttpContext c) {
    string p = c.Request.Path;
    if (p.EndsWith("/work")) Work(); else if (p.EndsWith("/start")) Start();
    c.Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" + AppDomain.CurrentDomain.GetAssemblies().Any(a => a.GetName().Name == "OpenTelemetry"));
  }
  static void Work() {
    using (var h = new System.Security.Cryptography.SHA256Managed()) for (int i = 0; i < 8; i++) h.ComputeHash(data);
    using (var r = WebRequest.Create("http://` + loadBackend + `/").GetResponse()) using (var s = new StreamReader(r.GetResponseStream())) s.ReadToEnd();
  }
  public class Item { public string Name { get; set; } public int N { get; set; } }
  static void Start() {
    var items = Enumerable.Range(0, 50).Select(i => new Item { Name = "i" + i, N = i }).ToList();
    var x = new System.Xml.Serialization.XmlSerializer(typeof(List<Item>)); x.Serialize(new StringWriter(), items);
    new System.Web.Script.Serialization.JavaScriptSerializer().Serialize(items);
    var t = new System.Data.DataTable("t"); t.Columns.Add("a", typeof(int)); for (int i = 0; i < 50; i++) t.Rows.Add(i); t.Select("a > 10");
    new System.Data.SqlClient.SqlConnectionStringBuilder("Server=x;Database=y").ToString();
    using (var s = new MemoryStream()) new System.Runtime.Serialization.DataContractSerializer(typeof(List<Item>)).WriteObject(s, items);
    new System.ServiceModel.BasicHttpBinding().CreateBindingElements().Clone();
    new System.Text.RegularExpressions.Regex("(a|b)+c", System.Text.RegularExpressions.RegexOptions.Compiled).IsMatch("abababc");
    System.Linq.Expressions.Expression<Func<int, int>> e = v => v * 2 + 1; e.Compile()(3);
    Work();
  }
}
`

const loadConfig = `<?xml version="1.0"?>
<configuration><system.web><compilation targetFramework="4.8" /><httpRuntime targetFramework="4.8" /></system.web>
<system.webServer><handlers>
<add name="light" path="light" verb="*" type="App, app" /><add name="work" path="work" verb="*" type="App, app" /><add name="start" path="start" verb="*" type="App, app" />
</handlers></system.webServer></configuration>
`

const loadBackend = "127.0.0.1:14320"

type loadIT struct {
	*iisIT
	hc    *http.Client
	bad   atomic.Int64 // answers that were not 200
	got   map[string][]loadMeasure
	agent []windows.Handle // the service and the collector it runs
	mu    sync.Mutex
	sent  [][]byte // what the agent sent on, counted when nothing is measured
}

func newLoadIT(t *testing.T, agent, bits string) *loadIT {
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIIS")
	l := &loadIT{iisIT: &iisIT{t: t, base: base, ports: map[string]int{loadOff: 8301, loadOff2: 8302, loadOn: 8303, loadWarm: 8304}},
		hc: &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 256}}, got: map[string][]loadMeasure{}}
	_ = windows.SetPriorityClass(windows.CurrentProcess(), windows.NORMAL_PRIORITY_CLASS)

	serve := func(addr string, wait time.Duration, keep bool) {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if b, err := io.ReadAll(r.Body); err == nil && keep && r.URL.Path == "/v1/traces" {
				l.mu.Lock()
				l.sent = append(l.sent, b)
				l.mu.Unlock()
			}
			time.Sleep(wait)
			w.Header().Set("Content-Type", "application/x-protobuf")
			_, _ = w.Write(nil)
		})}
		go func() { _ = hs.Serve(ln) }()
		t.Cleanup(func() { _ = hs.Close() })
	}
	serve(loadBackend, 5*time.Millisecond, false)
	serve(traceSinkAddr, 0, true)

	var ps strings.Builder
	ps.WriteString("$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; Import-Module WebAdministration; ")
	src := filepath.Join(base, "app.cs")
	for _, p := range append([]string{loadWarm}, loadPools...) {
		bin := filepath.Join(l.dir(p), "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		config := loadConfig
		if p == loadWarm {
			config = strings.Replace(config, "<handlers>", `<applicationInitialization doAppInitAfterRestart="true"><add initializationPage="/start" /></applicationInitialization><handlers>`, 1)
		}
		writeFile(t, filepath.Join(l.dir(p), "web.config"), config)
		writeFile(t, src, loadCode)
		csc := filepath.Join(os.Getenv("windir"), `Microsoft.NET\Framework64\v4.0.30319\csc.exe`)
		if out, err := exec.Command(csc, "/nologo", "/optimize+", "/target:library", "/out:"+filepath.Join(bin, "app.dll"),
			"/r:System.Web.dll,System.Web.Extensions.dll,System.Data.dll,System.Xml.dll,System.Core.dll,System.ServiceModel.dll,System.Runtime.Serialization.dll", src).CombinedOutput(); err != nil {
			t.Fatalf("csc: %v: %s", err, out)
		}
		fmt.Fprintf(&ps, "New-WebAppPool '%[1]s' | Out-Null; New-Website -Name '%[1]s' -Port %[2]d -PhysicalPath '%[3]s' -ApplicationPool '%[1]s' | Out-Null; "+
			"Set-ItemProperty 'IIS:\\AppPools\\%[1]s' enable32BitAppOnWin64 $%[4]v; ", p, l.ports[p], l.dir(p), bits == "32")
	}
	fmt.Fprintf(&ps, "Set-ItemProperty 'IIS:\\AppPools\\%[1]s' startMode AlwaysRunning; Set-ItemProperty 'IIS:\\Sites\\%[1]s' applicationDefaults.preloadEnabled $true", loadWarm)
	powershell(t, ps.String())

	cfg := filepath.Join(base, "data", "agent.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfg, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\n",
		traceSinkAddr, itEnv, filepath.Join(base, "data", "state")))
	t.Cleanup(func() { forceRemove(t) })
	for _, args := range [][]string{
		{agent, "install", "-config", cfg, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"), "-iis-pools", loadOn + "," + loadWarm},
		{installedExePath(filepath.Join(base, "app")), "enable"},
	} {
		if b, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", args[1], err, b)
		}
	}
	time.Sleep(25 * time.Second)
	for _, id := range strings.Fields(powershell(t, "(Get-Process coremetry-agent).Id")) {
		pid, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			t.Fatal(err)
		}
		l.agent = append(l.agent, h)
	}
	if len(l.agent) != 2 {
		t.Fatalf("%d processes of the agent", len(l.agent))
	}
	for _, p := range append([]string{loadWarm}, loadPools...) {
		l.appcmd("stop", p)
	}
	return l
}

func (l *loadIT) appcmd(verb, pool string) {
	l.t.Helper()
	if out, err := exec.Command(appcmdPath(), verb, "apppool", "/apppool.name:"+pool).CombinedOutput(); err != nil {
		l.t.Fatalf("%s %s: %v: %s", verb, pool, err, out)
	}
}

// call answers with the process and whether OpenTelemetry is in it.
func (l *loadIT) call(pool, page string) (pid uint32, traced bool, took time.Duration) {
	start := time.Now()
	resp, err := l.hc.Get(fmt.Sprintf("http://localhost:%d/%s", l.ports[pool], page))
	if err != nil {
		l.bad.Add(1)
		return 0, false, time.Since(start)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	took = time.Since(start)
	if resp.StatusCode != http.StatusOK {
		if l.bad.Add(1) < 5 {
			l.t.Logf("%s/%s: %s %.500s", pool, page, resp.Status, b)
		}
		return 0, false, took
	}
	id, otel, _ := strings.Cut(string(b), "|")
	n, _ := strconv.ParseUint(id, 10, 32)
	return uint32(n), otel == "True", took
}

func (l *loadIT) agentCPU() (ms float64) {
	for _, h := range l.agent {
		ms += cpuOf(l.t, h)
	}
	return ms
}

// spans that arrived since it was last asked.
func (l *loadIT) spans() (n int) {
	l.t.Helper()
	l.mu.Lock()
	sent := l.sent
	l.sent = nil
	l.mu.Unlock()
	for _, b := range sent {
		req := ptraceotlp.NewExportRequest()
		if err := req.UnmarshalProto(b); err != nil {
			l.t.Fatal(err)
		}
		n += req.Traces().SpanCount()
	}
	return n
}

// steady sends rate requests a second whatever becomes of them.
func (l *loadIT) steady(pool, page string, rate int, d time.Duration) (sorted []time.Duration) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	gap := time.Second / time.Duration(rate)
	start := time.Now()
	for i := range int(d / gap) {
		time.Sleep(time.Until(start.Add(time.Duration(i) * gap)))
		wg.Go(func() {
			_, _, took := l.call(pool, page)
			mu.Lock()
			sorted = append(sorted, took)
			mu.Unlock()
		})
	}
	wg.Wait()
	slices.Sort(sorted)
	return sorted
}

// full keeps n callers busy and counts the answers.
func (l *loadIT) full(pool, page string, n int, d time.Duration) float64 {
	var wg sync.WaitGroup
	var done atomic.Int64
	end := time.Now().Add(d)
	for range n {
		wg.Go(func() {
			for time.Now().Before(end) {
				l.call(pool, page)
				done.Add(1)
			}
		})
	}
	wg.Wait()
	return float64(done.Load()) / d.Seconds()
}

// loadFlush — a batch leaves the application after 5 seconds at the latest,
// then the agent has its own.
const loadFlush = 12 * time.Second

// loadMeasure is one cold start of one pool. Times in milliseconds.
type loadMeasure map[string]float64

// The columns, in the order of the report.
var loadColumns = []string{
	"ilk istek ms", "açılış CPU ms", "ikinci istek ms",
	"iş ortanca ms", "iş p95 ms", "iş CPU ms/istek", "iş en çok istek/sn", "iş doluyken CPU ms/istek", "iş ajanın CPU ms/istek", "iş span/istek",
	"boş ortanca ms", "boş p95 ms", "boş CPU ms/istek", "boş en çok istek/sn", "boş doluyken CPU ms/istek", "boş ajanın CPU ms/istek", "boş span/istek",
	"özel bellek MB", "çalışma kümesi MB",
}

func (m loadMeasure) String() string {
	var s []string
	for _, c := range loadColumns {
		s = append(s, fmt.Sprintf("%s=%.3f", strings.ReplaceAll(c, " ", "_"), m[c]))
	}
	return strings.Join(s, " ")
}

func (l *loadIT) measure(pool string, keep bool) loadMeasure {
	l.t.Helper()
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	l.appcmd("start", pool)
	defer func() {
		l.appcmd("stop", pool)
		for end := time.Now().Add(100 * time.Second); time.Now().Before(end) && processCount(l.t, "w3wp.exe") > 0; {
			time.Sleep(500 * time.Millisecond)
		}
	}()
	time.Sleep(time.Second)
	m := loadMeasure{}
	pid, traced, first := l.call(pool, "start")
	_, _, second := l.call(pool, "start")
	if pid == 0 || traced != (pool == loadOn) {
		l.t.Fatalf("%s: process %d, traced %v", pool, pid, traced)
	}
	m["ilk istek ms"], m["ikinci istek ms"] = ms(first), ms(second)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		l.t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	m["açılış CPU ms"] = cpuOf(l.t, h)
	l.full(pool, "work", 4, 4*time.Second)
	l.full(pool, "light", 4, 2*time.Second)
	for _, k := range []struct {
		name, page string
		rate       int
	}{{"iş", "work", 80}, {"boş", "light", 400}} {
		time.Sleep(loadFlush)
		l.spans()
		before, agent := cpuOf(l.t, h), l.agentCPU()
		took := l.steady(pool, k.page, k.rate, 10*time.Second)
		m[k.name+" ortanca ms"], m[k.name+" p95 ms"] = ms(took[len(took)/2]), ms(took[len(took)*95/100])
		time.Sleep(loadFlush) // sending is part of the cost
		m[k.name+" CPU ms/istek"] = (cpuOf(l.t, h) - before) / float64(len(took))
		m[k.name+" span/istek"] = float64(l.spans()) / float64(len(took))
		m[k.name+" ajanın CPU ms/istek"] = (l.agentCPU() - agent) / float64(len(took))
		before = cpuOf(l.t, h)
		rate := l.full(pool, k.page, 16, 6*time.Second)
		m[k.name+" en çok istek/sn"], m[k.name+" doluyken CPU ms/istek"] = rate, (cpuOf(l.t, h)-before)/(rate*6)
	}
	m["özel bellek MB"], m["çalışma kümesi MB"] = memoryOf(l.t, h)
	if keep {
		l.got[pool] = append(l.got[pool], m)
	}
	return m
}

var (
	procCycles = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryProcessCycleTime")
	// cyclesPerMs is the constant rate that the counter runs at.
	cyclesPerMs = sync.OnceValue(func() float64 {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
		if err != nil {
			panic(err)
		}
		defer k.Close()
		mhz, _, err := k.GetIntegerValue("~MHz")
		if err != nil {
			panic(err)
		}
		return float64(mhz) * 1000
	})
)

// cpuOf is the processor time of h in milliseconds, from the cycles it used:
// GetProcessTimes counts by the clock tick (15.6 ms) and does not see threads
// that run for less, which is all that happens here.
func cpuOf(t *testing.T, h windows.Handle) float64 {
	t.Helper()
	var cycles uint64
	if r, _, err := procCycles.Call(uintptr(h), uintptr(unsafe.Pointer(&cycles))); r == 0 {
		t.Fatal(err)
	}
	return float64(cycles) / cyclesPerMs()
}

var procMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

func memoryOf(t *testing.T, h windows.Handle) (private, working float64) {
	t.Helper()
	var c struct { // PROCESS_MEMORY_COUNTERS_EX
		size, faults                                            uint32
		peak, working, peakPaged, paged, peakNonPaged, nonPaged uintptr
		pagefile, peakPagefile, private                         uintptr
	}
	c.size = uint32(unsafe.Sizeof(c))
	if r, _, err := procMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&c)), uintptr(c.size)); r == 0 {
		t.Fatal(err)
	}
	return float64(c.private) / (1 << 20), float64(c.working) / (1 << 20)
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

// summary compares every pool with the first one that is not traced, round by
// round: the median of the differences, and between what it lies in 95 of 100
// draws of the rounds (bootstrap).
func (l *loadIT) summary() {
	base := l.got[loadOff]
	for _, c := range loadColumns {
		col := func(pool string) []float64 {
			var v []float64
			for _, m := range l.got[pool] {
				v = append(v, m[c])
			}
			return v
		}
		line := fmt.Sprintf("RESULT %-22s kapalı %.3f", c, median(col(loadOff)))
		for _, pool := range loadPools[1:] {
			var diff []float64
			for i, v := range col(pool) {
				diff = append(diff, v-base[i][c])
			}
			draws := make([]float64, 4000)
			for i := range draws {
				draw := make([]float64, len(diff))
				for j := range draw {
					draw[j] = diff[rand.IntN(len(diff))]
				}
				draws[i] = median(draw)
			}
			slices.SortFunc(draws, cmp.Compare)
			line += fmt.Sprintf(" | %s %.3f fark %+.3f [%+.3f, %+.3f] %%%+.1f", pool, median(col(pool)), median(diff),
				draws[len(draws)*25/1000], draws[len(draws)*975/1000], 100*median(diff)/median(col(loadOff)))
		}
		l.t.Log(line)
	}
	l.t.Logf("RESULT rounds %d, answers that were not 200: %d", len(base), l.bad.Load())
}

// restarts recycles a pool under load, as IIS does by itself, and looks at the
// longest answer: the new process gets the requests while it still compiles.
func (l *loadIT) restarts(n int) {
	longest := map[string][]float64{}
	slow := map[string]int{}
	for range n {
		for _, pool := range []string{loadOff, loadOn, loadWarm} {
			l.appcmd("start", pool)
			for range 20 {
				l.call(pool, "start")
			}
			time.Sleep(10 * time.Second)
			was, _, _ := l.call(pool, "start")
			time.AfterFunc(3*time.Second, func() {
				if out, err := exec.Command(appcmdPath(), "recycle", "apppool", "/apppool.name:"+pool).CombinedOutput(); err != nil {
					l.t.Errorf("recycle %s: %v: %s", pool, err, out)
				}
			})
			took := l.steady(pool, "start", 20, 25*time.Second)
			if pid, _, _ := l.call(pool, "start"); pid == was {
				l.t.Errorf("%s was not restarted", pool)
			}
			longest[pool] = append(longest[pool], float64(took[len(took)-1].Milliseconds()))
			for _, d := range took {
				if d > time.Second {
					slow[pool]++
				}
			}
			l.appcmd("stop", pool)
			time.Sleep(5 * time.Second)
		}
	}
	for _, pool := range []string{loadOff, loadOn, loadWarm} {
		l.t.Logf("RESULT restart under load %-12s longest answer %.0f ms (median of %d: %v), over 1 s: %d", pool, median(longest[pool]), n, longest[pool], slow[pool])
	}
}

// soak runs a traced and an untraced pool side by side under the same load and
// watches their memory.
func (l *loadIT) soak(d time.Duration) {
	pools := []string{loadOff, loadOn}
	handles := map[string]windows.Handle{}
	pids := map[string]uint32{}
	for _, p := range pools {
		l.appcmd("start", p)
	}
	time.Sleep(time.Second)
	for _, p := range pools {
		pid, _, _ := l.call(p, "start")
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			l.t.Fatal(err)
		}
		pids[p], handles[p] = pid, h
	}
	bad := l.bad.Load()
	var wg sync.WaitGroup
	for _, p := range pools {
		wg.Go(func() { l.steady(p, "work", 40, d) })
		wg.Go(func() { l.steady(p, "light", 100, d) })
	}
	for i := range int(d/time.Minute) + 1 {
		line := fmt.Sprintf("SOAK dk %d", i)
		for _, p := range pools {
			private, working := memoryOf(l.t, handles[p])
			line += fmt.Sprintf(" | %s özel %.1f MB, küme %.1f MB, CPU %.1f sn", p, private, working, cpuOf(l.t, handles[p])/1000)
		}
		l.t.Log(line)
		time.Sleep(time.Minute)
	}
	wg.Wait()
	for _, p := range pools {
		if pid, _, _ := l.call(p, "light"); pid != pids[p] {
			l.t.Errorf("%s was restarted under load: %d → %d", p, pids[p], pid)
		}
		_ = windows.CloseHandle(handles[p])
	}
	l.t.Logf("RESULT soak %s, answers that were not 200: %d", d, l.bad.Load()-bad)
}

// troubles are more than a cost: a crash, a pool that IIS closed, an error.
func (l *loadIT) troubles() {
	out, err := exec.Command("wevtutil.exe", "qe", "System", "/f:text", "/c:20", "/rd:true",
		"/q:*[System[Provider[@Name='Microsoft-Windows-WAS'] and (EventID=5002 or EventID=5009 or EventID=5010 or EventID=5011 or EventID=5013)]]").CombinedOutput()
	if n := strings.Count(string(out), "Event["); err != nil || n > 0 {
		l.t.Errorf("%d entries of WAS about processes that ended badly (%v):\n%s", n, err, out)
	} else {
		l.t.Log("RESULT no crash, no pool closed")
	}
	if n := l.bad.Load(); n > 0 {
		l.t.Errorf("%d answers were not 200", n)
	}
}
