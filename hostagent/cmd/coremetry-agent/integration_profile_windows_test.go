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
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"

	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
	"github.com/cilcenk/coremetry/hostagent/internal/etwprof"
)

// TestWindowsProfile is the acceptance of "coremetry-agent profile"
// (docs/agent/iis-profiling-plan.md, slice 1) against a real IIS, with the
// real agent executable. It makes pools and sites, so it is for a throwaway
// server (CI job hostagent-windows-profile), and it must not share a machine
// with TestWindowsServiceIISTracing: both make the same pools. Needs, else
// it skips:
//
//	CMA_IT_AGENT      coremetry-agent.exe built with -tags dotnetauto
//	CMA_IT_PROFILE=1  IIS with ASP.NET 4.x is installed and may be changed
//
// About ten minutes. Texts are matched by their ASCII part: redirected
// output is in the code page of the console.
func TestWindowsProfile(t *testing.T) {
	agent := os.Getenv("CMA_IT_AGENT")
	if agent == "" || os.Getenv("CMA_IT_PROFILE") != "1" {
		t.Skip("CMA_IT_AGENT / CMA_IT_PROFILE not set")
	}
	p := newProfIT(t, agent)

	// Refused before anything is opened: another profiler in the pool (as
	// tracing refuses it), a window over the upper limit, a pool that is not
	// there, a file that is.
	there := filepath.Join(p.out, "there.pb.gz")
	writeFile(t, there, "kept")
	for _, c := range []struct {
		what string
		args []string
		want string
		code int
	}{
		{"another profiler in the pool", []string{"-pool", foreign, "-out", p.file("foreign")}, "COR_PROFILER", 1},
		{"a window over the upper limit", []string{"-pool", orders, "-out", p.file("long"), "-duration", "61s"}, "1 ile 60 saniye", 1},
		{"a pool that is not there", []string{"-pool", "itNowhere", "-out", p.file("nowhere")}, "IIS havuzu yok", 1},
		{"a file that is there", []string{"-pool", orders, "-out", there}, "zaten var", 1},
		{"no pool named", []string{"-out", p.file("nopool")}, "-pool gerekli", 2},
	} {
		out, code := p.run(c.what, nil, 30*time.Second, append([]string{"profile"}, c.args...)...)
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, want %d with %q:\n%s", c.what, code, c.code, c.want, out)
		}
		p.nothingLeft(c.what)
	}
	if b, _ := os.ReadFile(there); string(b) != "kept" {
		t.Errorf("the file that was there: %q", b)
	}
	if left, _ := filepath.Glob(filepath.Join(p.out, "*.pb.gz")); len(left) != 1 {
		t.Errorf("a refused profile wrote a file: %v", left)
	}

	// 1. The whole call chain, 64 and 32 bit, on pools that are not traced;
	// a third pool is as busy and must not get into the profile.
	stop := p.load(1, nil, p.page(orders, "burn.aspx"), p.page(pay, "burn.aspx"), p.page(other, "burn.aspx"))
	before := p.w.pids()
	p.chain("untraced", orders, 64, 10*time.Second)
	p.chain("untraced", pay, 32, 10*time.Second)
	stop()
	p.w.sameProcesses("profile", before)

	// 6. Ordinary code: methods the JIT inlines, virtual and interface calls.
	stop = p.load(1, nil, p.page(orders, "mix.aspx"), p.page(pay, "mix.aspx"))
	p.ordinary(orders)
	p.ordinary(pay)
	stop()

	// 2. One session for the machine, and it never outlives its window.
	stop = p.load(1, nil, p.page(orders, "burn.aspx"))
	p.sessions()

	// 3. The limits: the names of the methods and the samples are bounded.
	p.limits()
	stop()

	// 6. A recycle inside the window; a pool with two processes.
	p.recycled()
	p.garden()

	// 7. An account without the right is refused and keeps what it had.
	p.account()

	// 5. Tracing stays complete while a profile is taken, and a pool this
	// agent traces is no "other profiler".
	installed := p.traced()

	// 2. What died is cleaned up when the agent starts, by disable and by
	// uninstall.
	p.cleanups(installed)
}

const profBig = "itBig" // an application with many methods

const profCode = `using System.Runtime.CompilerServices;
namespace Sample {
  public static class Checkout {
    [MethodImpl(MethodImplOptions.NoInlining)] static long Spin(int n) { long x = 17; for (int i = 0; i < n; i++) x = x * 31 + (i ^ (x >> 7)); return x; }
    [MethodImpl(MethodImplOptions.NoInlining)] public static long CalculateTotals(int n) { return Spin(n * 7) + 1; }
    [MethodImpl(MethodImplOptions.NoInlining)] public static long RenderReport(int n) { return Spin(n * 3) + 2; }
  }
  // Ordinary code: nothing is marked, the JIT inlines what it likes.
  public interface IPricer { long Price(int i); }
  public class FlatPricer : IPricer { public long Price(int i) { return i * 3L + 1; } }
  public class Basket {
    protected long sum;
    public virtual void Add(long v) { sum += v % 1000; }
    public long Sum { get { return sum; } }
  }
  public class TaxBasket : Basket { public override void Add(long v) { sum += v / 3; } }
  public static class Orders {
    static int Clamp(int v) { return v < 0 ? 0 : v; }
    static long Line(int i) { return (long)Clamp(i) * 31 + (i >> 3); }
    public static long Build(int n) {
      var list = new System.Collections.Generic.List<string>();
      long t = 0;
      for (int i = 0; i < n; i++) { list.Add(i.ToString()); if (list.Count > 64) { t += list[7].Length; list.Clear(); } }
      return t;
    }
    public static long Total(int n, IPricer p, Basket b) {
      for (int i = 0; i < n; i++) { b.Add(p.Price(i) + Line(i)); }
      return b.Sum;
    }
  }
}`

var profPages = map[string]string{
	"burn.aspx": `<%@ Page Language="C#" %><% Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" + (Sample.Checkout.CalculateTotals(2000000) + Sample.Checkout.RenderReport(2000000))); %>`,
	"mix.aspx": `<%@ Page Language="C#" %><% Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" +
  (Sample.Orders.Total(1500000, new Sample.FlatPricer(), new Sample.Basket()) + Sample.Orders.Total(1500000, new Sample.FlatPricer(), new Sample.TaxBasket()) + Sample.Orders.Build(150000))); %>`,
}

const (
	profBigClasses = 500
	profBigMethods = 100
	profBigPage    = `<%@ Page Language="C#" %><%
int from = int.Parse(Request.QueryString["from"]), to = int.Parse(Request.QueryString["to"]), n = 0;
for (int c = from; c < to; c++) {
  var t = typeof(Big.C0).Assembly.GetType("Big.C" + c);
  foreach (var m in t.GetMethods(System.Reflection.BindingFlags.Public | System.Reflection.BindingFlags.Static | System.Reflection.BindingFlags.DeclaredOnly)) {
    System.Runtime.CompilerServices.RuntimeHelpers.PrepareMethod(m.MethodHandle); n++; }
}
Response.Write(System.Diagnostics.Process.GetCurrentProcess().Id + "|" + n); %>`
)

func profBigCode() string {
	var b strings.Builder
	b.WriteString("namespace Big {\n")
	for c := range profBigClasses {
		fmt.Fprintf(&b, "public static class C%d {\n", c)
		for m := range profBigMethods {
			fmt.Fprintf(&b, "public static int Method%dOfTheClass(int a, string s) { return a * %d + s.Length; }\n", m, c+m+2)
		}
		b.WriteString("}\n")
	}
	b.WriteString("}\n")
	return b.String()
}

type profIT struct {
	t     *testing.T
	agent string
	out   string
	w     *iisIT
	hc    *http.Client
	n     int
	// logman — its last failure, for the log of a check that fails.
	logman string
}

func newProfIT(t *testing.T, agent string) *profIT {
	base := filepath.Join(os.Getenv("SystemDrive")+`\`, "CoremetryIIS")
	p := &profIT{t: t, agent: agent, out: filepath.Join(base, "prof"),
		hc: &http.Client{Timeout: 10 * time.Minute, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}}
	if err := os.MkdirAll(p.out, 0o755); err != nil {
		t.Fatal(err)
	}
	// The CI runner starts its steps below normal priority and a child
	// inherits that; an operator's console is normal.
	_ = windows.SetPriorityClass(windows.CurrentProcess(), windows.NORMAL_PRIORITY_CLASS)
	p.w = &iisIT{t: t, base: base, ports: map[string]int{orders: 8201, pay: 8202, other: 8203, foreign: 8204, profBig: 8206}}
	for pool := range p.w.ports {
		dir := filepath.Join(base, "www", strings.ReplaceAll(pool, " ", "-"))
		if err := os.MkdirAll(filepath.Join(dir, "App_Code"), 0o755); err != nil {
			t.Fatal(err)
		}
		if pool == profBig {
			writeFile(t, filepath.Join(dir, "App_Code", "Big.cs"), profBigCode())
			writeFile(t, filepath.Join(dir, "big.aspx"), profBigPage)
			continue
		}
		writeFile(t, filepath.Join(dir, "App_Code", "Checkout.cs"), profCode)
		for name, body := range profPages {
			writeFile(t, filepath.Join(dir, name), body)
		}
	}
	p.w.provision()
	for _, pool := range []string{orders, pay, other} {
		for page := range profPages {
			if !p.get(p.page(pool, page)) {
				t.Fatalf("%s %s does not answer", pool, page)
			}
		}
	}
	t.Cleanup(func() {
		_, _ = exec.Command("logman.exe", "stop", etwprof.SessionName, "-ets").CombinedOutput()
	})
	return p
}

func (p *profIT) page(pool, page string) string {
	return strings.Replace(p.w.url(pool), "default.aspx", page, 1)
}

func (p *profIT) get(url string) bool {
	resp, err := p.hc.Get(url)
	if err != nil {
		return false
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		p.t.Logf("GET %s: %s %.600s", url, resp.Status, b)
	}
	return resp.StatusCode == 200
}

// file is a new name for a profile.
func (p *profIT) file(name string) string {
	p.n++
	return filepath.Join(p.out, fmt.Sprintf("%02d-%s.pb.gz", p.n, name))
}

// pidOf asks a page for the process that answers; "" when it does not.
func pidOf(c *http.Client, url string) string {
	resp, err := c.Get(url)
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	pid, _, ok := strings.Cut(strings.TrimSpace(string(b)), "|")
	if !ok || resp.StatusCode != http.StatusOK {
		return ""
	}
	return pid
}

// load keeps n requests running against each url until the returned func is
// called; that gives the number of answers. count, when not nil, gets every
// answer as it comes.
func (p *profIT) load(n int, count *atomic.Int64, urls ...string) func() int64 {
	stop, wg, done := make(chan struct{}), sync.WaitGroup{}, atomic.Int64{}
	for _, u := range urls {
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stop:
						return
					default:
						if p.get(u) {
							done.Add(1)
							if count != nil {
								count.Add(1)
							}
						}
					}
				}
			}()
		}
	}
	return func() int64 { close(stop); wg.Wait(); return done.Load() }
}

// started is a command that runs.
type started struct {
	cmd  *exec.Cmd
	out  *bytes.Buffer
	done chan struct{}
}

func (p *profIT) start(env []string, flags uint32, args ...string) *started {
	p.t.Helper()
	s := &started{cmd: exec.Command(p.agent, args...), out: &bytes.Buffer{}, done: make(chan struct{})}
	s.cmd.Stdout, s.cmd.Stderr = s.out, s.out
	s.cmd.Env = append(os.Environ(), env...)
	if flags != 0 {
		s.cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	}
	if err := s.cmd.Start(); err != nil {
		p.t.Fatal(err)
	}
	go func() { _ = s.cmd.Wait(); close(s.done) }()
	return s
}

// wait returns the output and the exit code; -1 when it did not end in d.
func (p *profIT) wait(what string, s *started, d time.Duration) (string, int) {
	p.t.Helper()
	select {
	case <-s.done:
	case <-time.After(d):
		p.t.Errorf("%s did not end in %s", what, d)
		_ = s.cmd.Process.Kill()
		<-s.done
		return s.out.String(), -1
	}
	p.t.Logf("%s (exit %d): %s\n%s", what, s.cmd.ProcessState.ExitCode(), strings.Join(s.cmd.Args[1:], " "), s.out.String())
	return s.out.String(), s.cmd.ProcessState.ExitCode()
}

func (p *profIT) run(what string, env []string, d time.Duration, args ...string) (string, int) {
	p.t.Helper()
	return p.wait(what, p.start(env, 0, args...), d)
}

// profile takes one and reads it back.
func (p *profIT) profile(what, pool string, d time.Duration, env ...string) (*cpuprof.Read, string) {
	p.t.Helper()
	file := p.file(strings.ReplaceAll(what+"-"+pool, " ", "-"))
	t0 := time.Now()
	out, code := p.run(what+" "+pool, env, d+60*time.Second, "profile", "-pool", pool, "-out", file, "-duration", d.String())
	if code != 0 {
		p.t.Fatalf("%s %s: exit %d", what, pool, code)
	}
	p.t.Logf("RESULT %s %s: the command took %s for a window of %s", what, pool, time.Since(t0).Round(10*time.Millisecond), d)
	b, err := os.ReadFile(file)
	if err != nil {
		p.t.Fatal(err)
	}
	r, err := cpuprof.Parse(b)
	if err != nil {
		p.t.Fatalf("%s: %v", file, err)
	}
	// What leaves the process is names: no folder and no address of a server.
	for _, s := range r.Strings {
		if strings.Contains(s, `:\`) || strings.Contains(s, `\\`) || strings.Contains(s, "://") {
			p.t.Errorf("%s %s: a path or a URL in the profile: %q", what, pool, s)
		}
	}
	p.nothingLeft(what + " " + pool)
	return r, out
}

// session — logman also fails now and then while the session is there, so only
// three failures in a row mean that there is none.
func (p *profIT) session() bool {
	for try := range 3 {
		if try > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		out, err := exec.Command("logman.exe", "query", etwprof.SessionName, "-ets").CombinedOutput()
		if err == nil {
			return true
		}
		p.logman = fmt.Sprintf("%v: %s", err, bytes.TrimSpace(out))
	}
	return false
}

func profBackup() bool {
	_, ok := profBackupSize()
	return ok
}

// profBackupSize — the file Windows keeps the events of a session in that
// nobody reads.
func profBackupSize() (int64, bool) {
	fi, err := os.Stat(filepath.Join(os.Getenv("windir"), `System32\LogFiles\WMI\RtBackup\EtwRT`+etwprof.SessionName+`.etl`))
	if err != nil {
		return 0, false
	}
	return fi.Size(), true
}

func profMarkers() int {
	m, _ := filepath.Glob(filepath.Join(os.Getenv("windir"), "Temp", "coremetry-profiler-*.run"))
	return len(m)
}

// profHelpers counts the processes of the independent stop.
func profHelpers() int {
	b, _ := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		`@(Get-CimInstance Win32_Process -Filter "Name='waitfor.exe'" | Where-Object { $_.CommandLine -match 'CoremetryProfiler' }).Count`).CombinedOutput()
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// nothingLeft — after a command that ended there is no session, no file of
// Windows, no marker and no helper process.
func (p *profIT) nothingLeft(what string) {
	p.t.Helper()
	if p.session() || profBackup() || profMarkers() != 0 {
		p.t.Errorf("%s left something: session %v, backup file %v, markers %d; logman failed last with %s", what, p.session(), profBackup(), profMarkers(), p.logman)
	}
	if n := profHelpers(); n != 0 {
		p.t.Errorf("%s left %d helper process(es)", what, n)
	}
}

func (p *profIT) waitSession(want bool, d time.Duration) (time.Duration, bool) {
	t0 := time.Now()
	for time.Since(t0) < d {
		if p.session() == want {
			return time.Since(t0), true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return d, false
}

// chainOf: of the samples that hold an outer method, in how many is the
// inner method right above it (or the outer method itself the leaf); share
// is the part of the first outer method among them.
func chainOf(r *cpuprof.Read, outer []string, inner string) (total, whole int64, share float64) {
	var first int64
	for k, n := range r.Stacks {
		s := strings.Split(k, ";")
		for j, f := range s {
			x := -1
			for i, o := range outer {
				if f == o {
					x = i
				}
			}
			if x < 0 {
				continue
			}
			total += n
			if x == 0 {
				first += n
			}
			if j == len(s)-1 || s[j+1] == inner {
				whole += n
			}
			break
		}
	}
	if total > 0 {
		share = 100 * float64(first) / float64(total)
	}
	return total, whole, share
}

// chain profiles the burn page and checks rows 1 and 2 of the plan's
// acceptance table: the chain is whole in at least 95 % of the samples, and
// CalculateTotals has 70 % of the time within two points.
func (p *profIT) chain(what, pool string, bits int, d time.Duration) *cpuprof.Read {
	p.t.Helper()
	r, out := p.profile(what, pool, d)
	total, whole, share := chainOf(r, []string{"Sample.Checkout.CalculateTotals", "Sample.Checkout.RenderReport"}, "Sample.Checkout.Spin")
	pc := 100 * float64(whole) / float64(max(total, 1))
	var unread int64
	for k, n := range r.Stacks {
		if strings.Contains(k, cpuprof.NoCallerName) {
			unread += n
		}
	}
	all := r.Stacks.Samples()
	p.t.Logf("RESULT chain %s %s (%d bit): %d samples, %d with CalculateTotals|RenderReport, Spin right above in %d: whole chain %.2f%%; share of CalculateTotals %.1f%%; samples with %s %d (%.1f%%)\ncomments: %q",
		what, pool, bits, all, total, whole, pc, share, cpuprof.NoCallerName, unread, 100*float64(unread)/float64(max(all, 1)), r.Comments)
	secs := int64(d / time.Second)
	switch {
	case total < 500*secs:
		p.t.Errorf("%s %s: only %d samples with the methods of the page in %s", what, pool, total, d)
	case all > 1500*secs:
		p.t.Errorf("%s %s: %d samples in %s: more than one busy pool is in the profile", what, pool, all, d)
	case pc < 95:
		p.t.Errorf("%s %s: the chain is whole in %.2f%% of the samples, want at least 95%%", what, pool, pc)
	case share < 68 || share > 72:
		p.t.Errorf("%s %s: CalculateTotals has %.1f%%, want 70 within 2 points", what, pool, share)
	}
	if r.Period != time.Millisecond || r.CPU != time.Duration(all)*time.Millisecond || r.Duration != d {
		p.t.Errorf("%s %s: period %s, CPU %s for %d samples, duration %s", what, pool, r.Period, r.CPU, all, r.Duration)
	}
	if !strings.Contains(out, fmt.Sprintf("(%d bit)", bits)) && !strings.Contains(r.Comments[0], fmt.Sprintf("%d bit", bits)) {
		p.t.Errorf("%s %s: not said to be %d bit:\n%s", what, pool, bits, out)
	}
	if has := strings.Contains(strings.Join(r.Comments, "\n"), "32 bit:"); has != (bits == 32) {
		p.t.Errorf("%s %s: the note about 32-bit stacks: %v", what, pool, has)
	}
	// Any reader of pprof takes the file.
	if b, err := exec.Command("go", "tool", "pprof", "-sample_index=samples", "-top", "-cum", "-nodecount=80", p.last()).CombinedOutput(); err != nil || !strings.Contains(string(b), "Sample.Checkout.Spin") {
		p.t.Errorf("%s %s: go tool pprof: %v\n%s", what, pool, err, b)
	} else {
		p.t.Logf("go tool pprof %s %s:\n%s", what, pool, b)
	}
	return r
}

// last is the newest profile.
func (p *profIT) last() string {
	m, _ := filepath.Glob(filepath.Join(p.out, fmt.Sprintf("%02d-*.pb.gz", p.n)))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// ordinary: code nobody marked. A method of the application must never
// stand straight under code that cannot have called it by itself. What the
// JIT put into its caller (here Orders.Total and Clamp) has no frame of its
// own: its time is in the caller, the page.
func (p *profIT) ordinary(pool string) {
	p.t.Helper()
	const page = "ASP.mix_aspx.__Render__control1"
	r, _ := p.profile("ordinary", pool, 5*time.Second)
	own := func(f string) bool { return strings.HasPrefix(f, "Sample.") || strings.HasPrefix(f, "ASP.") }
	var total, lost, withPage, cut int64
	seen := map[string]int64{}
	for k, n := range r.Stacks {
		s := strings.Split(k, ";")
		total += n
		bad, has := false, map[string]bool{}
		if s[0] == cpuprof.CutName {
			cut += n
		}
		for j, f := range s {
			if f == page {
				has[f] = true
			}
			if !strings.HasPrefix(f, "Sample.") {
				continue
			}
			has[f] = true
			bad = bad || j > 0 && !own(s[j-1]) && s[j-1] != cpuprof.NoCallerName && !strings.HasPrefix(s[j-1], "[aray")
		}
		for f := range has {
			if f != page {
				seen[f] += n
			}
		}
		if has[page] {
			withPage += n
		}
		if bad {
			lost += n
		}
	}
	pc, pagePc := 100*float64(lost)/float64(max(total, 1)), 100*float64(withPage)/float64(max(total, 1))
	p.t.Logf("RESULT ordinary %s: %d samples; the page's method in %d (%.1f%%); stack cut in %d (%.1f%%); a method of the application straight under foreign code in %d (%.1f%%); frames of the application: %v",
		pool, total, withPage, pagePc, cut, 100*float64(cut)/float64(max(total, 1)), lost, pc, seen)
	switch {
	case total < 3000:
		p.t.Errorf("ordinary %s: only %d samples", pool, total)
	case pagePc < 75:
		p.t.Errorf("ordinary %s: the page's method is in %.1f%% of the samples, want at least 75%%", pool, pagePc)
	case pc > 2:
		p.t.Errorf("ordinary %s: a method of the application straight under foreign code in %.1f%% of the samples", pool, pc)
	case seen["Sample.Orders.Clamp"] > 0:
		p.t.Errorf("ordinary %s: Clamp has a frame of its own; the test no longer has an inlined method", pool)
	}
}

func (p *profIT) kill(s *started) {
	b, err := exec.Command("taskkill.exe", "/F", "/T", "/PID", strconv.Itoa(s.cmd.Process.Pid)).CombinedOutput()
	p.t.Logf("taskkill /F /T: %v %s", err, bytes.TrimSpace(b))
	<-s.done
}

// orphan starts a profile of d and kills it with everything it started two
// seconds into its window: a session nobody will close.
func (p *profIT) orphan(d time.Duration) time.Time {
	p.t.Helper()
	p.w.hit(orders) // a pool without a process is refused
	s := p.start(nil, 0, "profile", "-pool", orders, "-out", p.file("orphan"), "-duration", d.String())
	if _, ok := p.waitSession(true, 20*time.Second); !ok {
		out, _ := p.wait("orphan", s, time.Second)
		p.t.Fatalf("no session:\n%s", out)
	}
	t0 := time.Now()
	time.Sleep(2 * time.Second)
	p.kill(s)
	time.Sleep(500 * time.Millisecond)
	if !p.session() {
		p.t.Fatalf("the session is gone with the command: nothing to prove")
	}
	return t0
}

// sessions: two at once, a command that dies, a command that is interrupted.
func (p *profIT) sessions() {
	t := p.t
	// Two at once: the second is refused and the first goes on.
	first := p.start(nil, 0, "profile", "-pool", orders, "-out", p.file("first"), "-duration", "8s")
	if _, ok := p.waitSession(true, 20*time.Second); !ok {
		t.Error("the first profile opened no session")
	}
	out, code := p.run("second at once", nil, 30*time.Second, "profile", "-pool", orders, "-out", p.file("second"), "-duration", "2s")
	if code != 1 || !strings.Contains(out, "CPU profili") || strings.Contains(out, "Profil yaz") {
		t.Errorf("the second profile at once: exit %d\n%s", code, out)
	}
	if out, code = p.wait("first", first, 40*time.Second); code != 0 || !strings.Contains(out, "Profil yaz") {
		t.Errorf("the first profile: exit %d\n%s", code, out)
	}
	p.nothingLeft("two at once")

	// The command and everything it started die: the session ends by itself,
	// 15 s after its window, and Windows keeps no file of it.
	t0 := p.orphan(5 * time.Second)
	var peak int64
	ok := false
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end) && !ok; time.Sleep(100 * time.Millisecond) {
		if n, _ := profBackupSize(); n > peak {
			peak = n
		}
		ok = !p.session()
	}
	after := time.Since(t0)
	t.Logf("RESULT orphan: a window of 5 s, killed with its process tree after 2 s: the session was gone by itself %v, %s after it was first seen; Windows' backup file of it was at most %d bytes and is there now: %v; markers %d, helper processes %d",
		ok, after.Round(100*time.Millisecond), peak, profBackup(), profMarkers(), profHelpers())
	if !ok || after > 30*time.Second {
		t.Errorf("the orphaned session was not gone in 30 s (waited %s)", after)
	}
	if peak > 64<<20 {
		t.Errorf("Windows' backup file of the orphaned session grew to %d bytes", peak)
	}
	time.Sleep(time.Second)
	p.nothingLeft("the independent stop")

	// The same, and a new profile right after: it cleans up at its start,
	// and the helper of the dead one, due inside the new window, leaves it alone.
	p.orphan(5 * time.Second)
	r, out := p.profile("after an orphan", orders, 25*time.Second)
	if !strings.Contains(out, "Ba") || !strings.Contains(out, "oturumu kapat") {
		t.Errorf("the start did not say that it closed the session that was left:\n%s", out)
	}
	if r.Duration != 25*time.Second || strings.Contains(strings.Join(r.Comments, "\n"), "kısa") {
		t.Errorf("the window after an orphan: %s, %q", r.Duration, r.Comments)
	}

	// Ctrl+Break: the session is closed and no file is written.
	file := p.file("break")
	s := p.start(nil, windows.CREATE_NEW_PROCESS_GROUP, "profile", "-pool", orders, "-out", file, "-duration", "10s")
	p.waitSession(true, 20*time.Second)
	err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(s.cmd.Process.Pid))
	select {
	case <-s.done:
		out, code := p.wait("Ctrl+Break", s, time.Second)
		if _, ferr := os.Stat(file); code != 1 || !strings.Contains(out, "profil yaz") || ferr == nil {
			t.Errorf("Ctrl+Break: exit %d, file there %v\n%s", code, ferr == nil, out)
		}
		p.nothingLeft("Ctrl+Break")
		t.Logf("RESULT Ctrl+Break: session closed, no file")
	case <-time.After(5 * time.Second):
		// A test without a console of its own cannot send it.
		t.Logf("RESULT Ctrl+Break (%v) did not reach the command: not proven here", err)
		p.wait("not interrupted", s, 40*time.Second)
	}
}

var profMethodsRE = regexp.MustCompile(`metot ad[^:]*: (\d+) olay, ([0-9.]+) MB`)

// limits: an application with 50,000 methods, and the two limits made small.
func (p *profIT) limits() {
	t := p.t
	p.w.hit(profBig)
	t0, n := time.Now(), 0
	for from := 0; from < profBigClasses; from += 50 {
		resp, err := p.hc.Get(fmt.Sprintf("%s?from=%d&to=%d", p.page(profBig, "big.aspx"), from, from+50))
		if err != nil {
			t.Fatalf("big: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		_, c, _ := strings.Cut(string(b), "|")
		k, err := strconv.Atoi(strings.TrimSpace(c))
		if err != nil {
			t.Fatalf("big: %s %.800s", resp.Status, b)
		}
		n += k
	}
	t.Logf("RESULT big: %d methods compiled in %s", n, time.Since(t0).Round(time.Millisecond))

	_, out := p.profile("many methods", profBig, 5*time.Second)
	m := profMethodsRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no line about the names of the methods:\n%s", out)
	}
	events, _ := strconv.Atoi(m[1])
	mb, _ := strconv.ParseFloat(m[2], 64)
	t.Logf("RESULT many methods: %d events with names, %.1f MB", events, mb)
	if events < n || mb > 100 || strings.Contains(out, "alınmadı") || strings.Contains(out, "nmad") {
		t.Errorf("%d methods compiled: %d events, %.1f MB (at most 100), nothing over the limit:\n%s", n, events, mb, out)
	}

	r, out := p.profile("few names", profBig, 5*time.Second, "COREMETRY_PROFILE_MAX_METHODS=10000")
	if !strings.Contains(out, "metot listesi s") || !strings.Contains(strings.Join(r.Comments, "\n"), "metot listesi s") {
		t.Errorf("the limit of names was not reached, or not said:\n%s", out)
	}

	// The limit of samples ends the window early; the profile says so.
	r, out = p.profile("few samples", orders, 10*time.Second, "COREMETRY_PROFILE_MAX_SAMPLES=2000")
	if got := r.Stacks.Samples(); got == 0 || got > 2000 || r.Duration >= 10*time.Second || !strings.Contains(strings.Join(r.Comments, "\n"), "(2000) doldu") {
		t.Errorf("the limit of samples: %d samples in %s, %q\n%s", got, r.Duration, r.Comments, out)
	}
	t.Logf("RESULT few samples: %d samples, window %s of 10 s", r.Stacks.Samples(), r.Duration)
}

// recycled: the pool is restarted by hand in the middle of a window.
func (p *profIT) recycled() {
	t := p.t
	was, _ := p.w.hit(orders)
	stop := p.load(2, nil, p.page(orders, "burn.aspx"))
	defer stop()
	file := p.file("recycle")
	s := p.start(nil, 0, "profile", "-pool", orders, "-out", file, "-duration", "12s")
	time.Sleep(3 * time.Second)
	b, err := exec.Command(appcmdPath(), "recycle", "apppool", "/apppool.name:"+orders).CombinedOutput()
	t.Logf("recycle: %v %s", err, bytes.TrimSpace(b))
	out, code := p.wait("recycle inside the window", s, 90*time.Second)
	now, _ := p.w.hit(orders)
	if code != 0 || now == was {
		t.Fatalf("recycle inside the window: exit %d, process %s → %s", code, was, now)
	}
	pb, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	r, err := cpuprof.Parse(pb)
	if err != nil {
		t.Fatal(err)
	}
	total, whole, _ := chainOf(r, []string{"Sample.Checkout.CalculateTotals", "Sample.Checkout.RenderReport"}, "Sample.Checkout.Spin")
	t.Logf("RESULT recycle inside the window: process %s → %s; %d samples, %d with the methods of the page, chain whole in %d; comments %q", was, now, r.Stacks.Samples(), total, whole, r.Comments)
	if total < 1000 || !strings.Contains(out, "pencere i") || !strings.Contains(strings.Join(r.Comments, "\n"), "pencere içinde bitti") {
		t.Errorf("the profile of a recycled pool: %d samples with the methods of the page; the note that the process ended is missing?\n%s", total, out)
	}
	p.nothingLeft("recycle inside the window")
}

// garden: a pool with two processes gives one profile.
func (p *profIT) garden() {
	t := p.t
	set := func(n string) {
		b, err := exec.Command(appcmdPath(), "set", "apppool", "/apppool.name:"+other, "/processModel.maxProcesses:"+n).CombinedOutput()
		t.Logf("maxProcesses %s: %v %s", n, err, bytes.TrimSpace(b))
		time.Sleep(5 * time.Second)
	}
	set("2")
	defer func() { set("1"); p.w.hit(other) }()
	// IIS gives a connection to a process and it stays there; how new ones
	// are shared out is IIS' affair (run 51957806419: all but a few samples
	// in one process). So the same number of connections to each is held
	// first, and together they ask for more than the machine has CPUs.
	each := 1 + runtime.NumCPU()/2
	pids := map[string][]*http.Client{}
	ready := func() bool {
		n := 0
		for _, cs := range pids {
			if len(cs) == each {
				n++
			}
		}
		return n == 2
	}
	for end := time.Now().Add(90 * time.Second); !ready() && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		tr := &http.Transport{MaxConnsPerHost: 1}
		c := &http.Client{Timeout: 60 * time.Second, Transport: tr}
		if pid := pidOf(c, p.page(other, "default.aspx")); pid != "" && len(pids[pid]) < each {
			pids[pid] = append(pids[pid], c)
		} else {
			tr.CloseIdleConnections()
		}
	}
	if !ready() || len(pids) != 2 {
		t.Fatalf("no %d connections to each of two processes: %d process(es)", each, len(pids))
	}
	quit, wg := make(chan struct{}), sync.WaitGroup{}
	for _, cs := range pids {
		for _, c := range cs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.CloseIdleConnections()
				for {
					select {
					case <-quit:
						return
					default:
						pidOf(c, p.page(other, "burn.aspx"))
					}
				}
			}()
		}
	}
	defer func() { close(quit); wg.Wait() }()
	time.Sleep(2 * time.Second)
	r, out := p.profile("web garden", other, 5*time.Second)
	total, whole, _ := chainOf(r, []string{"Sample.Checkout.CalculateTotals", "Sample.Checkout.RenderReport"}, "Sample.Checkout.Spin")
	t.Logf("RESULT web garden: one profile of %d samples from %d processes; chain whole in %d of %d", r.Stacks.Samples(), len(pids), whole, total)
	for pid := range pids {
		m := regexp.MustCompile(`PID ` + pid + ` \(64 bit\): (\d+) \(([\d.]+) sn CPU\)`).FindStringSubmatch(out)
		if m == nil {
			t.Errorf("web garden: process %s is not in the profile:\n%s", pid, out)
		} else if n, _ := strconv.Atoi(m[1]); n < 500 {
			t.Errorf("web garden: %d samples of process %s", n, pid)
		} else if cpu, _ := strconv.ParseFloat(m[2], 64); cpu < 0.8*float64(n)/1000 || cpu > 1.25*float64(n)/1000 {
			// One sample is one millisecond of CPU.
			t.Errorf("web garden: process %s used %.2f s CPU, its samples say %.2f s", pid, cpu, float64(n)/1000)
		}
	}
	if !strings.Contains(strings.Join(r.Comments, "\n"), "2 süreci tek profilde") || total < 2000 {
		t.Errorf("web garden: %d samples with the methods of the page, comments %q", total, r.Comments)
	}
}

// account: LocalService does not hold "Profile system performance". The
// command says so, and who holds the right is the same afterwards.
func (p *profIT) account() {
	t := p.t
	rights := func(name string) string {
		f := filepath.Join(p.out, name)
		_, _ = exec.Command("secedit.exe", "/export", "/areas", "USER_RIGHTS", "/cfg", f).CombinedOutput()
		b, _ := os.ReadFile(f)
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		for _, l := range strings.Split(string(utf16.Decode(u)), "\n") {
			if strings.HasPrefix(l, "SeSystemProfilePrivilege") {
				return strings.TrimSpace(l)
			}
		}
		return "?"
	}
	before := rights("rights-before.inf")
	res, cmdf, file := filepath.Join(p.out, "account.txt"), filepath.Join(p.out, "account.cmd"), p.file("account")
	_ = os.Remove(res)
	writeFile(t, cmdf, fmt.Sprintf("@whoami >> \"%[1]s\" 2>&1\r\n@\"%[2]s\" profile -pool %[3]s -out \"%[4]s\" -duration 2s >> \"%[1]s\" 2>&1\r\n@echo exit code %%errorlevel%% >> \"%[1]s\"\r\n",
		res, p.agent, orders, file))
	const task = "CoremetryProfileAccount"
	for _, a := range [][]string{{"/create", "/tn", task, "/tr", cmdf, "/sc", "once", "/st", "23:59", "/ru", `NT AUTHORITY\LOCALSERVICE`, "/f"}, {"/run", "/tn", task}} {
		if b, err := exec.Command("schtasks.exe", a...).CombinedOutput(); err != nil {
			t.Fatalf("schtasks %v: %v %s", a, err, b)
		}
	}
	var b []byte
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end) && !bytes.Contains(b, []byte("exit code")); time.Sleep(time.Second) {
		b, _ = os.ReadFile(res)
	}
	_, _ = exec.Command("schtasks.exe", "/delete", "/tn", task, "/f").CombinedOutput()
	after := rights("rights-after.inf")
	t.Logf("RESULT an account without the right:\n%s\nwho holds the right, before: %s | after: %s", b, before, after)
	if _, err := os.Stat(file); err == nil || !bytes.Contains(b, []byte("SeSystemProfilePrivilege")) || !bytes.Contains(b, []byte("exit code 1")) || !bytes.Contains(bytes.ToLower(b), []byte("local service")) {
		t.Errorf("LocalService was not refused with the reason (file written: %v):\n%s", err == nil, b)
	}
	if before != after || before == "?" {
		t.Errorf("who holds the right changed: %s → %s", before, after)
	}
	p.nothingLeft("the refused account")
}

// profSpans is the central Collector: it counts the server spans of the burn
// page for each service.
type profSpans struct {
	mu    sync.Mutex
	count map[string]int
	all   int
}

func startProfSpans(t *testing.T) *profSpans {
	s := &profSpans{count: map[string]int{}}
	l, err := net.Listen("tcp", traceSinkAddr)
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/traces" && err == nil {
			req := ptraceotlp.NewExportRequest()
			if req.UnmarshalProto(b) == nil {
				s.take(req.Traces())
			}
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	})}
	go func() { _ = hs.Serve(l) }()
	t.Cleanup(func() { _ = hs.Close() })
	return s
}

func (s *profSpans) take(td ptrace.Traces) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rs := range td.ResourceSpans().All() {
		name := ""
		if v, ok := rs.Resource().Attributes().Get("service.name"); ok {
			name = v.AsString()
		}
		for _, ss := range rs.ScopeSpans().All() {
			for _, sp := range ss.Spans().All() {
				s.all++
				if sp.Kind() != ptrace.SpanKindServer {
					continue
				}
				hit := strings.Contains(sp.Name(), "burn.aspx")
				for _, v := range sp.Attributes().All() {
					hit = hit || strings.Contains(v.AsString(), "burn.aspx")
				}
				if hit {
					s.count[name]++
				}
			}
		}
	}
}

func (s *profSpans) get(service string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.count[service]
}

// profServices — the names the two traced pools send under.
var profServices = map[string]string{orders: "itorders", pay: "it-pay"}

// install installs the agent with tracing on two pools and restarts them by
// hand. The profiles are taken with the installed agent from there on.
func (p *profIT) install() (installed string, sink *profSpans) {
	t, base := p.t, p.w.base
	sink = startProfSpans(t)
	cfgPath := filepath.Join(base, "data", "agent.yaml")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cfgPath, fmt.Sprintf("gateway:\n  endpoint: http://%s\n  protocol: http\n  insecure: true\n  compress: false\nenvironment: %s\nstate_dir: '%s'\n",
		traceSinkAddr, itEnv, filepath.Join(base, "data", "state")))
	installed = installedExePath(filepath.Join(base, "app"))
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(filepath.Join(base, "logs", "agent.log"))
			t.Logf("agent.log:\n%s", b)
		}
		forceRemove(t)
	})
	for _, args := range [][]string{
		{p.agent, "install", "-config", cfgPath, "-dir", filepath.Join(base, "app"), "-log-dir", filepath.Join(base, "logs"), "-iis-pools", orders + "," + pay},
		{p.agent, "enable"},
	} {
		if b, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", args[1], err, b)
		}
	}
	time.Sleep(20 * time.Second)
	for _, pool := range []string{orders, pay} {
		p.w.recycle(pool)
	}
	for _, pool := range []string{orders, pay} {
		p.w.waitState(installed, pool, "aktif")
	}
	p.agent = installed
	return installed, sink
}

// traced profiles two pools the agent traces: every request that was
// answered has its span, before, inside and after the windows, and the
// 32-bit chain is as whole as without tracing.
func (p *profIT) traced() (installed string) {
	t := p.t
	installed, sink := p.install()
	services := profServices
	settle := func() map[string]int {
		got := map[string]int{}
		for range 5 {
			time.Sleep(3 * time.Second)
			same := true
			for _, s := range services {
				n := sink.get(s)
				same, got[s] = same && n == got[s], n
			}
			if same {
				break
			}
		}
		return got
	}
	base0 := settle() // spans of the requests that woke the pools
	sent := map[string]*atomic.Int64{orders: {}, pay: {}}
	stops := []func() int64{p.load(1, sent[orders], p.page(orders, "burn.aspx")), p.load(1, sent[pay], p.page(pay, "burn.aspx"))}
	time.Sleep(4 * time.Second)
	p.chain("traced", orders, 64, 10*time.Second)
	p.chain("traced", pay, 32, 10*time.Second)
	// Without -out the file is in the log folder of the installed agent;
	// an agent without a connection to Coremetry samples nothing for -send.
	inLogs := func() []string {
		m, _ := filepath.Glob(filepath.Join(p.w.base, "logs", "profile-*.pb.gz"))
		return m
	}
	if out, code := p.run("to the log folder", nil, time.Minute, "profile", "-pool", pay, "-duration", "2s"); code != 0 || len(inLogs()) != 1 {
		t.Errorf("without -out: exit %d, %q in the log folder\n%s", code, inLogs(), out)
	}
	if out, code := p.run("send without a connection", nil, time.Minute, "profile", "-pool", pay, "-duration", "2s", "-send"); code != 1 || !strings.Contains(out, "profil alınmadı") || len(inLogs()) != 1 {
		t.Errorf("-send without a connection: exit %d, %q\n%s", code, inLogs(), out)
	}
	time.Sleep(3 * time.Second)
	for _, stop := range stops {
		stop()
	}
	for pool, service := range services {
		want := int(sent[pool].Load())
		var got int
		for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Second) {
			if got = sink.get(service) - base0[service]; got >= want {
				break
			}
		}
		t.Logf("RESULT spans %s: %d requests answered before, inside and after two profile windows; %d server spans of that page received", pool, want, got)
		if got != want || want < 50 {
			t.Errorf("%s: %d requests answered, %d spans", pool, want, got)
		}
	}
	return installed
}

// cleanups: a session that was left is closed by the start of the service,
// by disable and by uninstall, long before its own time.
func (p *profIT) cleanups(installed string) {
	t := p.t
	gone := func(what string, t0 time.Time) {
		t.Helper()
		_, ok := p.waitSession(false, 10*time.Second)
		t.Logf("RESULT %s: the orphaned session is gone %v, %s after it was first seen (its own stop was due after 45 s); backup file %v", what, ok, time.Since(t0).Round(100*time.Millisecond), profBackup())
		if !ok || time.Since(t0) > 40*time.Second || profBackup() {
			t.Errorf("%s did not close the session that was left", what)
		}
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
	t0 := p.orphan(30 * time.Second)
	restartService(t, s)
	s.Close()
	gone("the start of the service", t0)
	waitFileContains(t, filepath.Join(p.w.base, "logs", "agent.log"), "cpu-profile: cleaned up", 20*time.Second)

	t0 = p.orphan(30 * time.Second)
	out, err := exec.Command(installed, "disable").CombinedOutput()
	t.Logf("disable (%v):\n%s", err, out)
	gone("disable", t0)
	if err != nil || !bytes.Contains(out, []byte("CPU profili:")) {
		t.Errorf("disable did not say that it closed the session")
	}

	t0 = p.orphan(30 * time.Second)
	out, err = exec.Command(installed, "uninstall").CombinedOutput()
	t.Logf("uninstall (%v):\n%s", err, out)
	gone("uninstall", t0)
	if err != nil || !bytes.Contains(out, []byte("CPU profili:")) {
		t.Errorf("uninstall did not say that it closed the session")
	}
	time.Sleep(time.Second)
	if p.session() || profBackup() || profMarkers() != 0 {
		t.Errorf("after uninstall: session %v, backup file %v, markers %d", p.session(), profBackup(), profMarkers())
	}
}
