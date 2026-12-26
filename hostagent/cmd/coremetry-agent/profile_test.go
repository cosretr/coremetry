package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
	"github.com/cilcenk/coremetry/hostagent/internal/etwprof"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/opampclient"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

func TestParseProfile(t *testing.T) {
	for _, c := range []struct {
		what   string
		args   []string
		want   profileArgs
		usage  bool   // the command line is wrong: exit code 2
		refuse string // part of the error
	}{
		{"pool and file", []string{"-pool", "OrdersPool", "-out", "o.pb.gz"}, profileArgs{"OrdersPool", "o.pb.gz", 10 * time.Second, false}, false, ""},
		{"a name with a space", []string{"-pool", "Payments Api", "-out", `C:\Temp\pay.pb.gz`}, profileArgs{"Payments Api", `C:\Temp\pay.pb.gz`, 10 * time.Second, false}, false, ""},
		{"a duration", []string{"-pool", "P", "-out", "f", "-duration", "30s"}, profileArgs{"P", "f", 30 * time.Second, false}, false, ""},
		{"plain seconds", []string{"-pool", "P", "-out", "f", "-duration", "5"}, profileArgs{"P", "f", 5 * time.Second, false}, false, ""},
		{"the upper limit", []string{"-pool", "P", "-out", "f", "-duration", "1m"}, profileArgs{"P", "f", time.Minute, false}, false, ""},
		{"-flag=value", []string{"-pool=P", "-out=f", "-duration=1s"}, profileArgs{"P", "f", time.Second, false}, false, ""},
		{"to Coremetry too", []string{"-pool", "P", "-out", "f", "-send"}, profileArgs{"P", "f", 10 * time.Second, true}, false, ""},
		{"over the upper limit", []string{"-pool", "P", "-out", "f", "-duration", "61s"}, profileArgs{}, false, "1 ile 60 saniye"},
		{"far over it", []string{"-pool", "P", "-out", "f", "-duration", "99999999999999999999"}, profileArgs{}, true, "süre okunamadı"},
		{"a day in seconds", []string{"-pool", "P", "-out", "f", "-duration", "86400"}, profileArgs{}, false, "1 ile 60 saniye"},
		{"zero", []string{"-pool", "P", "-out", "f", "-duration", "0"}, profileArgs{}, false, "1 ile 60 saniye"},
		{"negative", []string{"-pool", "P", "-out", "f", "-duration", "-10s"}, profileArgs{}, false, "1 ile 60 saniye"},
		{"under a second", []string{"-pool", "P", "-out", "f", "-duration", "500ms"}, profileArgs{}, false, "1 ile 60 saniye"},
		{"not a duration", []string{"-pool", "P", "-out", "f", "-duration", "long"}, profileArgs{}, true, "süre okunamadı"},
		{"no pool", []string{"-out", "f"}, profileArgs{}, true, "-pool gerekli"},
		{"an empty pool", []string{"-pool", "  ", "-out", "f"}, profileArgs{}, true, "-pool gerekli"},
		{"no file: the log folder", []string{"-pool", "P"}, profileArgs{"P", "", 10 * time.Second, false}, false, ""},
		{"nothing", nil, profileArgs{}, true, "-pool gerekli"},
		{"a name with a space that was not quoted", []string{"-pool", "Payments", "Api", "-out", "f"}, profileArgs{}, true, "fazladan sözcük: Api -out f"},
		{"a flag that does not exist: nothing is uploaded", []string{"-pool", "P", "-out", "f", "-upload"}, profileArgs{}, true, "not defined"},
		{"no way to change the sampling interval", []string{"-pool", "P", "-out", "f", "-interval", "100us"}, profileArgs{}, true, "not defined"},
	} {
		got, err := parseProfile(c.args)
		if c.refuse == "" {
			if err != nil || got != c.want {
				t.Errorf("%s: %+v %v, want %+v", c.what, got, err, c.want)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.refuse) || errors.Is(err, errUsage) != c.usage {
			t.Errorf("%s: %v, want a refusal with %q (usage %v)", c.what, err, c.refuse, c.usage)
		}
	}
}

// TestProfileSend: what cannot be sent is said before the server is sampled;
// what was not sent stays in the file.
func TestProfileSend(t *testing.T) {
	var sent []opampclient.ProfileMeta
	var body []byte
	for _, c := range []struct {
		what             string
		noSender, noSend error
		want             string
		sampled, file    bool
	}{
		{"sent", nil, nil, "", true, true},
		{"no connection", errors.New("bağlı değil"), nil, "profil alınmadı: bağlı değil", false, false},
		{"refused", nil, errors.New("tanımıyor"), "tanımıyor. Dosyada duruyor: ", true, true},
	} {
		sent = nil
		f := &fakeServer{target: tracing.ProfileTarget{Pool: iispool.Pool{Name: "OrdersPool", Runtime: "v4.0"}, Service: "orders", Workers: workers(1)}, result: goodResult()}
		p := f.profiler()
		p.sender = func() (sendProfile, error) {
			return func(_ context.Context, m opampclient.ProfileMeta, b []byte) error {
				sent, body = append(sent, m), b
				return c.noSend
			}, c.noSender
		}
		file := filepath.Join(t.TempDir(), "o.pb.gz")
		var out bytes.Buffer
		err := profilePool(t.Context(), p, profileArgs{"OrdersPool", file, 10 * time.Second, true}, &out)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.what, err)
		}
		b, ferr := os.ReadFile(file)
		if (ferr == nil) != c.file || strings.Contains(strings.Join(f.calls, " "), "run") != c.sampled {
			t.Errorf("%s: file %v, calls %v", c.what, ferr, f.calls)
		}
		if c.sampled && (len(sent) != 1 || sent[0].Service != "orders" || sent[0].Pool != "OrdersPool" || sent[0].Duration != 10*time.Second || !bytes.Equal(b, body)) {
			t.Errorf("%s: sent %+v", c.what, sent)
		}
		if got := strings.Contains(out.String(), "Coremetry'ye gönderildi: Profiling sayfasında orders"); got != (c.want == "") {
			t.Errorf("%s: %s", c.what, out.String())
		}
	}
}

// TestProfileInLogDir: without -out the file goes to the agent's log folder.
func TestProfileInLogDir(t *testing.T) {
	f := &fakeServer{target: tracing.ProfileTarget{Pool: iispool.Pool{Name: "Payments Api", Runtime: "v4.0"}, Workers: workers(1)}, result: goodResult()}
	p, dir := f.profiler(), t.TempDir()
	p.logDir = func() (string, error) { return dir, nil }
	var out bytes.Buffer
	if err := profilePool(t.Context(), p, profileArgs{"Payments Api", "", 10 * time.Second, false}, &out); err != nil {
		t.Fatal(err)
	}
	m, _ := filepath.Glob(filepath.Join(dir, "profile-Payments_Api-*.pb.gz"))
	if len(m) != 1 || !strings.Contains(out.String(), "Profil yazıldı: "+m[0]) {
		t.Errorf("%v\n%s", m, out.String())
	}
	f.calls = nil
	p.logDir = func() (string, error) { return "", errors.New("agent.yaml yok") }
	if err := profilePool(t.Context(), p, profileArgs{"P", "", time.Second, false}, &out); err == nil || !strings.Contains(err.Error(), "-out ile yazın: agent.yaml yok") || len(f.calls) != 0 {
		t.Errorf("no agent: %v, calls %v", err, f.calls)
	}
	if got := profileName(`..\a/b:Ş 1`, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)); got != "profile-.._a_b_Ş_1-20260102-030405.pb.gz" {
		t.Error(got)
	}
}

// fakeServer answers like a server with one pool.
type fakeServer struct {
	target   tracing.ProfileTarget
	lookErr  error
	notAllow error
	result   *etwprof.Result
	runErr   error
	calls    []string
	asked    etwprof.Request
}

func (f *fakeServer) profiler() profiler {
	return profiler{host: "WEB01",
		allowed: func() error { f.calls = append(f.calls, "allowed"); return f.notAllow },
		look: func(pool string) (tracing.ProfileTarget, error) {
			f.calls = append(f.calls, "look "+pool)
			return f.target, f.lookErr
		},
		run: func(_ context.Context, r etwprof.Request) (*etwprof.Result, error) {
			f.calls = append(f.calls, "run")
			f.asked = r
			return f.result, f.runErr
		}}
}

func workers(n int) []tracing.Worker {
	ws := make([]tracing.Worker, n)
	for i := range ws {
		ws[i] = tracing.Worker{PID: uint32(4000 + i), Pool: "OrdersPool"}
	}
	return ws
}

func goodResult() *etwprof.Result {
	return &etwprof.Result{
		Profile: cpuprof.Profile{Samples: 1000, Notes: []string{"havuzun 2 süreci tek profilde birleşti"},
			Stacks: cpuprof.Folded{"[ntdll.dll];Shop.Page.Render;Shop.Cart.Total": 700, "[ntdll.dll];Shop.Page.Render;Shop.Cart.Tax": 300}},
		Start: time.Unix(1798200000, 0), Window: 10 * time.Second, Period: time.Millisecond,
		Processes: []etwprof.ProcessStat{{PID: 4000, Bits: 64, Samples: 600, CPU: 610 * time.Millisecond}, {PID: 4001, Bits: 64, Samples: 400, CPU: 395 * time.Millisecond}},
		Methods:   cpuprof.Budget{Events: 1234, Bytes: 3 << 20}, OtherStacks: 77, SelfCPU: 250 * time.Millisecond, PeakMemory: 44 << 20,
	}
}

func TestProfilePool(t *testing.T) {
	pool := iispool.Pool{Name: "OrdersPool", Runtime: "v4.0"}
	f := &fakeServer{target: tracing.ProfileTarget{Pool: pool, Workers: workers(2)}, result: goodResult()}
	file := filepath.Join(t.TempDir(), "orders.pb.gz")
	var out bytes.Buffer
	if err := profilePool(t.Context(), f.profiler(), profileArgs{"orderspool", file, 10 * time.Second, false}, &out); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, ", "); got != "allowed, look orderspool, run" {
		t.Errorf("order: %s", got)
	}
	if f.asked.Window != 10*time.Second || len(f.asked.PIDs) != 2 || f.asked.PIDs[0] != 4000 {
		t.Errorf("asked for %+v", f.asked)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	p, err := cpuprof.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Stacks.Samples() != 1000 || p.CPU != time.Second || p.Duration != 10*time.Second || !p.Start.Equal(time.Unix(1798200000, 0)) {
		t.Errorf("profile: %d samples, %s CPU, %s", p.Stacks.Samples(), p.CPU, p.Duration)
	}
	if len(p.Comments) != 2 || !strings.Contains(p.Comments[0], "IIS havuzu OrdersPool, sunucu WEB01, 64 bit, 2 süreç, 10 sn") || !strings.Contains(p.Comments[1], "2 süreci") {
		t.Errorf("comments: %q", p.Comments)
	}
	for _, want := range []string{
		"CPU profili: OrdersPool havuzu, 2 süreç (PID 4000, 4001), 10 sn.",
		"Havuz yeniden başlatılmaz, IIS'e bir şey yazılmaz, hiçbir yere gönderilmez.",
		"Profil yazıldı: " + file,
		"örnek: 1000 (1 sn CPU; aynı sürede süreçlerin harcadığı CPU 1.00 sn), pencere 10 sn, örnekleme aralığı 1ms",
		"süreç başına örnek: PID 4000 (64 bit): 600 (0.61 sn CPU); PID 4001 (64 bit): 400 (0.40 sn CPU)",
		"metot adı: 1234 olay, 3.0 MB\n",
		"%70.0  Shop.Cart.Total",
		"%30.0  Shop.Cart.Tax",
		"not: havuzun 2 süreci tek profilde birleşti",
		"komutun kendisi: 0.25 sn CPU, en çok 44 MB bellek",
		"başka süreçlerin 77 örneği bellekte atıldı",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the screen lacks %q:\n%s", want, out.String())
		}
	}
}

func TestProfilePoolRefuses(t *testing.T) {
	pool := iispool.Pool{Name: "OrdersPool", Runtime: "v4.0"}
	dir := t.TempDir()
	there := filepath.Join(dir, "there.pb.gz")
	if err := os.WriteFile(there, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what  string
		f     fakeServer
		out   string
		want  string
		calls string // what was looked at before the refusal
	}{
		{"the file is there already", fakeServer{}, there, "üzerine yazılmaz", ""},
		{"the file is a folder", fakeServer{}, dir, "bir klasör", ""},
		{"its folder is not there", fakeServer{}, filepath.Join(dir, "no", "x.pb.gz"), "klasör yok", ""},
		{"the account lacks the right: nothing of the server is read", fakeServer{notAllow: etwprof.ErrPrivilege}, "", "SeSystemProfilePrivilege", "allowed"},
		{"not Windows", fakeServer{notAllow: etwprof.ErrUnsupported}, "", "yalnız Windows", "allowed"},
		{"no IIS", fakeServer{lookErr: tracing.ErrNoIIS}, "", "IIS yok", "allowed, look P"},
		{"no such pool", fakeServer{lookErr: errors.New(`"P" adında IIS havuzu yok`)}, "", "adında IIS havuzu yok", "allowed, look P"},
		{"OneAgent in the pool", fakeServer{target: tracing.ProfileTarget{Pool: pool, Workers: workers(1), Against: tracing.Reason{Code: "başka-profiler", Text: "başka bir izleme aracı var (OneAgent)"}}}, "",
			"OrdersPool havuzunun CPU profili alınmaz: başka bir izleme aracı var (OneAgent)", "allowed, look P"},
		{"not an administrator", fakeServer{target: tracing.ProfileTarget{Against: tracing.Reason{Code: "yetki", Text: "yönetici yetkisi yok"}}}, "", "P havuzunun CPU profili alınmaz: yönetici yetkisi yok", "allowed, look P"},
		{"another profile runs", fakeServer{target: tracing.ProfileTarget{Pool: pool, Workers: workers(1)}, runErr: etwprof.ErrBusy}, "", "başka bir CPU profili", "allowed, look P, run"},
		{"stopped with Ctrl+C", fakeServer{target: tracing.ProfileTarget{Pool: pool, Workers: workers(1)}, runErr: etwprof.ErrInterrupted}, "", "profil yazılmadı", "allowed, look P, run"},
	} {
		file := c.out
		if file == "" {
			file = filepath.Join(dir, "new.pb.gz")
		}
		var out bytes.Buffer
		err := profilePool(t.Context(), c.f.profiler(), profileArgs{"P", file, 10 * time.Second, false}, &out)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a refusal with %q", c.what, err, c.want)
		}
		if got := strings.Join(c.f.calls, ", "); got != c.calls {
			t.Errorf("%s: looked at %q, want %q", c.what, got, c.calls)
		}
		if _, err := os.Stat(filepath.Join(dir, "new.pb.gz")); err == nil {
			t.Errorf("%s: a file was written", c.what)
		}
	}
	if b, _ := os.ReadFile(there); string(b) != "kept" {
		t.Errorf("the file that was there: %q", b)
	}
}

func TestProfilePoolTakesEightProcesses(t *testing.T) {
	f := &fakeServer{target: tracing.ProfileTarget{Pool: iispool.Pool{Name: "Garden"}, Workers: workers(11)}, result: goodResult()}
	var out bytes.Buffer
	file := filepath.Join(t.TempDir(), "g.pb.gz")
	if err := profilePool(t.Context(), f.profiler(), profileArgs{"Garden", file, time.Second, false}, &out); err != nil {
		t.Fatal(err)
	}
	if len(f.asked.PIDs) != 8 || f.asked.PIDs[7] != 4007 {
		t.Errorf("asked for %v", f.asked.PIDs)
	}
	const note = "havuzun 11 süreci var; bir pencerede en çok 8 süreç örneklenir"
	b, _ := os.ReadFile(file)
	if p, err := cpuprof.Parse(b); err != nil || !strings.Contains(strings.Join(p.Comments, "\n"), note) || !strings.Contains(out.String(), "not: "+note) {
		t.Errorf("the note is missing (%v):\n%s", err, out.String())
	}
}

func TestProfilePoolWithoutSamples(t *testing.T) {
	res := goodResult()
	res.Profile = cpuprof.Profile{Stacks: cpuprof.Folded{}}
	f := &fakeServer{target: tracing.ProfileTarget{Pool: iispool.Pool{Name: "Idle"}, Workers: workers(1)}, result: res}
	var out bytes.Buffer
	file := filepath.Join(t.TempDir(), "idle.pb.gz")
	if err := profilePool(t.Context(), f.profiler(), profileArgs{"Idle", file, time.Second, false}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "not: hiç örnek yok") {
		t.Errorf("%s", out.String())
	}
	if b, _ := os.ReadFile(file); len(b) == 0 {
		t.Error("no file")
	}
}

func TestRunProfileUsage(t *testing.T) {
	var out, errs bytes.Buffer
	if code := runProfile([]string{"-out", "x"}, &out, &errs); code != 2 || !strings.Contains(errs.String(), "error: -pool gerekli") || !strings.Contains(errs.String(), "usage: coremetry-agent profile") {
		t.Errorf("exit %d: %s", code, errs.String())
	}
	errs.Reset()
	if code := runProfile([]string{"-pool", "P", "-out", "x", "-duration", "2m"}, &out, &errs); code != 1 || !strings.Contains(errs.String(), "1 ile 60 saniye") {
		t.Errorf("exit %d: %s", code, errs.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout: %s", out.String())
	}
}
