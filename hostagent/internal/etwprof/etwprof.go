// Package etwprof takes the CPU samples of chosen processes with Windows'
// own tracing (ETW): the kernel samples every CPU once a millisecond with the
// call stack, the CLR says which method lives where. One real-time session,
// open only for the window that was asked for; nothing is written to IIS, no
// process is restarted, nothing is sent anywhere. What the samples become is
// internal/cpuprof (docs/agent/iis-profiling-plan.md, slice 1).
package etwprof

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/cpuprof"
)

// SessionName of the one session. logman stop Coremetry-Profiler -ets ends
// it by hand.
const SessionName = "Coremetry-Profiler"

// guardSlack — how long after the end of a window the independent stop ends
// the session, whoever is still alive.
const guardSlack = 15 * time.Second

var (
	// ErrUnsupported — there is no ETW on this operating system.
	ErrUnsupported = errors.New("CPU profili yalnız Windows'ta alınır")
	// ErrBusy — one session for the machine: another profile runs.
	ErrBusy = errors.New("başka bir CPU profili şu anda alınıyor (aynı anda yalnız bir tane); bitince yeniden deneyin")
	// ErrPrivilege — the account may not sample the machine. Its rights are
	// never changed here.
	ErrPrivilege = errors.New("bu hesapta 'Profile system performance' (SeSystemProfilePrivilege) hakkı yok. " +
		"Ajan hesabın haklarını değiştirmez: komutu yönetici olarak açılmış bir konsoldan ya da bu hakkı olan bir hesapla çalıştırın")
	// ErrInterrupted — stopped from outside before the window was over; no
	// profile was written.
	ErrInterrupted = errors.New("yarıda kesildi: oturum kapatıldı, profil yazılmadı")
	// ErrNoSlot — Windows has eight system sessions and all are taken.
	ErrNoSlot = errors.New("boş sistem izleme oturumu kalmadı: Windows en çok 8 tanesine izin verir (açık olanlar: logman query -ets)")
)

// Request is one window.
type Request struct {
	// PIDs of the processes of one pool, at most cpuprof.MaxProcesses.
	PIDs   []uint32
	Window time.Duration
	Limits cpuprof.Limits
}

// ProcessStat is one process of the window.
type ProcessStat struct {
	PID     uint32
	Bits    int
	Samples int
	CPU     time.Duration // what the process used while the session was open
	Exited  bool
}

// Result is what a window gave.
type Result struct {
	Profile cpuprof.Profile
	Start   time.Time
	// Window is the time the profile covers: what was asked for, less when
	// the session ended early.
	Window time.Duration
	// Period between two samples of a CPU, as the machine is set.
	Period    time.Duration
	Processes []ProcessStat
	// EndedEarly — why the profile is shorter than asked for; "" = it is not.
	EndedEarly string
	// Events Windows could not deliver in time.
	EventsLost, BuffersLost uint32
	// Methods — events that brought names of methods, their bytes, and how
	// many names were over the limit.
	Methods cpuprof.Budget
	// OtherStacks — samples of other processes: thrown away in memory.
	OtherStacks int
	// Before — what the cleaning up at the start found; "" = nothing.
	Before string
	// Setup — from the start of Run until the session was open: the
	// independent stop, the rights, the processes.
	Setup time.Duration
	// StopLate — how long after the end of the window the session was ended.
	StopLate time.Duration
	// The profiler itself.
	SelfCPU    time.Duration
	PeakMemory uint64
}

// Swept is what Sweep found and did.
type Swept struct {
	Session bool // a session of ours was open and is closed now
	File    bool // Windows' backup file of it was there and is deleted now
	Markers int  // marks of windows that had died
	Alive   bool // a profile is being taken right now: nothing was touched
	Err     error
}

// Nothing — there was nothing to clean up.
func (s Swept) Nothing() bool {
	return !s.Session && !s.File && s.Markers == 0 && !s.Alive && s.Err == nil
}

func (s Swept) String() string {
	switch {
	case s.Alive:
		return "bir CPU profili şu anda alınıyor; dokunulmadı, en çok " + strconv.Itoa(int((cpuprof.MaxWindow+guardSlack)/time.Second)) + " sn içinde kendiliğinden biter"
	case s.Err != nil:
		return fmt.Sprintf("açık kalmış profil oturumu kapatılamadı: %v (elle: logman stop %s -ets)", s.Err, SessionName)
	case s.Nothing():
		return "açık kalmış profil oturumu yok"
	}
	out := "açık kalmış profil oturumu yoktu"
	if s.Session {
		out = "açık kalmış profil oturumu kapatıldı"
	}
	if s.File {
		out += ", Windows'un yedek dosyası silindi"
	}
	if s.Markers > 0 {
		out += fmt.Sprintf(", %d işaret dosyası silindi", s.Markers)
	}
	return out
}

// limitsFromEnv lets the tests make the limits smaller, never larger:
// COREMETRY_PROFILE_MAX_SAMPLES and COREMETRY_PROFILE_MAX_METHODS.
func limitsFromEnv(l cpuprof.Limits, getenv func(string) string) cpuprof.Limits {
	lower := func(v *int, name string) {
		if n, err := strconv.Atoi(getenv(name)); err == nil && n > 0 && n < *v {
			*v = n
		}
	}
	lower(&l.Samples, "COREMETRY_PROFILE_MAX_SAMPLES")
	lower(&l.Methods, "COREMETRY_PROFILE_MAX_METHODS")
	return l
}

// Limits of a window on this machine.
func Limits() cpuprof.Limits { return limitsFromEnv(cpuprof.DefaultLimits(), os.Getenv) }

// check is what Run refuses before it touches Windows.
func (r Request) check() error {
	if err := cpuprof.CheckWindow(r.Window); err != nil {
		return err
	}
	switch n := len(r.PIDs); {
	case n == 0:
		return errors.New("örneklenecek süreç yok")
	case n > cpuprof.MaxProcesses:
		return fmt.Errorf("bir pencerede en çok %d süreç örneklenir (istenen: %d)", cpuprof.MaxProcesses, n)
	}
	return nil
}

// guardSeconds — when the independent stop is due, in whole seconds from the
// start of the window.
func guardSeconds(window time.Duration) int {
	d := window + guardSlack
	return int((d + time.Second - 1) / time.Second)
}

// helperLine is the command line of the independent stop: wait, then stop
// the session if the marker of the window is still there. waitfor only
// sleeps here; nobody sends its signal. sys32 is Windows' System32 folder.
func helperLine(sys32, marker, signal string, secs int) (string, error) {
	// Neither path is quoted in the line below: cmd would read these.
	for _, p := range []string{sys32, marker} {
		if p == "" || strings.ContainsAny(p, ` "&()^%<>|`) {
			return "", fmt.Errorf("bağımsız durdurmanın komut satırına yazılamayan yol: %q", p)
		}
	}
	exe := func(name string) string { return sys32 + `\` + name }
	wait := fmt.Sprintf(`%s /t %d %s >nul 2>&1`, exe("waitfor.exe"), secs, signal)
	stop := fmt.Sprintf(`if exist %s (%s stop %s -ets >nul 2>&1 & del %s >nul 2>&1)`, marker, exe("logman.exe"), SessionName, marker)
	// High priority all the way: on a machine with every CPU busy a process
	// of normal priority takes seconds to start (run 51918182304: 3 s at the
	// median), and the stop must not wait in that queue either. The helper
	// sleeps until its time, so the priority costs nothing.
	return fmt.Sprintf(`%s /d /c start "" /high /b %s /d /c "%s & %s"`, exe("cmd.exe"), exe("cmd.exe"), wait, stop), nil
}

// hasWord — word is one of the words of a command line, not a part of one:
// the signal of process 12 is not the one of process 123.
func hasWord(line, word string) bool {
	for _, f := range strings.Fields(line) {
		if strings.EqualFold(f, word) {
			return true
		}
	}
	return false
}
