package etwprof

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
)

func TestRequestCheck(t *testing.T) {
	pids := func(n int) []uint32 { return make([]uint32, n) }
	for _, c := range []struct {
		what string
		r    Request
		want string // part of the refusal, "" = accepted
	}{
		{"the default window, one process", Request{PIDs: pids(1), Window: cpuprof.DefaultWindow}, ""},
		{"the longest window, a web garden of eight", Request{PIDs: pids(8), Window: time.Minute}, ""},
		{"nine processes", Request{PIDs: pids(9), Window: 10 * time.Second}, "en çok 8 süreç"},
		{"no process", Request{Window: 10 * time.Second}, "süreç yok"},
		{"a window over the upper limit", Request{PIDs: pids(1), Window: 61 * time.Second}, "1 ile 60 saniye"},
		{"no window", Request{PIDs: pids(1)}, "1 ile 60 saniye"},
	} {
		err := c.r.check()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.what, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want a refusal with %q", c.what, err, c.want)
		}
	}
}

func TestGuardSeconds(t *testing.T) {
	for _, c := range []struct {
		window time.Duration
		want   int
	}{
		{time.Second, 16}, {10 * time.Second, 25}, {time.Minute, 75}, {1500 * time.Millisecond, 17}, {10*time.Second + time.Millisecond, 26},
	} {
		if got := guardSeconds(c.window); got != c.want {
			t.Errorf("guardSeconds(%s) = %d, want %d", c.window, got, c.want)
		}
	}
	// The independent stop is never due before the profiler's own two tries.
	if guardSlack <= 5*time.Second {
		t.Errorf("guardSlack %s", guardSlack)
	}
}

func TestLimitsFromEnv(t *testing.T) {
	def := cpuprof.DefaultLimits()
	for _, c := range []struct {
		what             string
		env              map[string]string
		samples, methods int
	}{
		{"nothing set", nil, def.Samples, def.Methods},
		{"smaller", map[string]string{"COREMETRY_PROFILE_MAX_SAMPLES": "2000", "COREMETRY_PROFILE_MAX_METHODS": "10000"}, 2000, 10000},
		{"never larger", map[string]string{"COREMETRY_PROFILE_MAX_SAMPLES": "999999999", "COREMETRY_PROFILE_MAX_METHODS": "999999999"}, def.Samples, def.Methods},
		{"not a number, zero, negative", map[string]string{"COREMETRY_PROFILE_MAX_SAMPLES": "many", "COREMETRY_PROFILE_MAX_METHODS": "0"}, def.Samples, def.Methods},
		{"negative", map[string]string{"COREMETRY_PROFILE_MAX_SAMPLES": "-5"}, def.Samples, def.Methods},
	} {
		got := limitsFromEnv(def, func(k string) string { return c.env[k] })
		if got.Samples != c.samples || got.Methods != c.methods || got.Frames != def.Frames || got.MethodBytes != def.MethodBytes {
			t.Errorf("%s: %+v", c.what, got)
		}
	}
}

func TestHelperLine(t *testing.T) {
	const sys32, marker = `C:\Windows\System32`, `C:\Windows\Temp\coremetry-profiler-41-7.run`
	got, err := helperLine(sys32, marker, "CoremetryProfiler41", 25)
	want := `C:\Windows\System32\cmd.exe /d /c start "" /high /b C:\Windows\System32\cmd.exe /d /c "C:\Windows\System32\waitfor.exe /t 25 CoremetryProfiler41 >nul 2>&1 & ` +
		`if exist C:\Windows\Temp\coremetry-profiler-41-7.run (C:\Windows\System32\logman.exe stop Coremetry-Profiler -ets >nul 2>&1 & del C:\Windows\Temp\coremetry-profiler-41-7.run >nul 2>&1)"`
	if err != nil || got != want {
		t.Errorf("%v\n%s\nwant\n%s", err, got, want)
	}
	// A path cmd would read differently is refused: no session is opened then.
	for _, bad := range []string{`C:\Program Files\Temp\x.run`, `C:\Temp\a&b.run`, `C:\Temp\%x%.run`, `C:\Temp\"x".run`, `C:\Temp\(x).run`, `C:\Temp\x^.run`, ""} {
		if _, err := helperLine(sys32, bad, "S", 1); err == nil {
			t.Errorf("marker %q was taken", bad)
		}
		if _, err := helperLine(bad, marker, "S", 1); err == nil {
			t.Errorf("system folder %q was taken", bad)
		}
	}
}

func TestHasWord(t *testing.T) {
	for _, c := range []struct {
		line, word string
		want       bool
	}{
		{`C:\Windows\System32\waitfor.exe /t 25 CoremetryProfiler12`, "CoremetryProfiler12", true},
		{`C:\Windows\System32\waitfor.exe  /t 25 coremetryprofiler12 `, "CoremetryProfiler12", true},
		{`C:\Windows\System32\waitfor.exe /t 25 CoremetryProfiler123`, "CoremetryProfiler12", false},
		{`waitfor.exe /t 25 OtherSignal`, "CoremetryProfiler12", false},
		{``, "CoremetryProfiler12", false},
	} {
		if got := hasWord(c.line, c.word); got != c.want {
			t.Errorf("hasWord(%q, %q) = %v", c.line, c.word, got)
		}
	}
}

func TestSweptText(t *testing.T) {
	for _, c := range []struct {
		s       Swept
		nothing bool
		want    string
	}{
		{Swept{}, true, "açık kalmış profil oturumu yok"},
		{Swept{Session: true}, false, "açık kalmış profil oturumu kapatıldı"},
		{Swept{Session: true, File: true, Markers: 2}, false, "açık kalmış profil oturumu kapatıldı, Windows'un yedek dosyası silindi, 2 işaret dosyası silindi"},
		{Swept{Markers: 1}, false, "açık kalmış profil oturumu yoktu, 1 işaret dosyası silindi"},
		{Swept{Alive: true}, false, "en çok 75 sn içinde kendiliğinden biter"},
		{Swept{Err: errors.New("Access is denied.")}, false, "kapatılamadı: Access is denied. (elle: logman stop Coremetry-Profiler -ets)"},
	} {
		if got := c.s.String(); !strings.Contains(got, c.want) || c.s.Nothing() != c.nothing {
			t.Errorf("%+v: %q, nothing %v", c.s, got, c.s.Nothing())
		}
	}
}

func TestNotOnThisSystemOrRefusedEarly(t *testing.T) {
	// Whatever the operating system: a request that is not allowed never
	// reaches Windows.
	if _, err := Run(t.Context(), Request{PIDs: []uint32{1}, Window: time.Hour}); err == nil || errors.Is(err, ErrBusy) {
		t.Errorf("a window of an hour: %v", err)
	}
}
