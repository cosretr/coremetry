package svctrace

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

type (
	// State and Reason are the ones of the IIS pools: the same words mean the
	// same on both lists.
	State  = tracing.State
	Reason = tracing.Reason
)

// Facts about the server. What cannot be read is an error of System.Facts,
// never a guess here.
type Facts struct {
	Host           string // computer name
	Admin          bool   // may this process change services?
	ServiceAccount string // of the installed agent, "" = not installed (yet)
	Boot           time.Time
	NetRelease     uint32 // .NET Framework 4 "Release", 0 = none
	// Machine — the variables of the whole server that matter here, see
	// ofServer. A service has them too, unless it says otherwise.
	Machine []Var
}

// RunState of a service.
type RunState string

const (
	Stopped RunState = "durdu"
	Running RunState = "çalışıyor"
	Between RunState = "geçişte" // starting, stopping, paused
)

// Service is one Windows service as it is now.
type Service struct {
	Name, Display string
	Single        bool // has a process of its own (svchost.exe holds many)
	State         RunState
	PID           uint32 // 0 = no process
	Started       time.Time
	Env           Value
	// Settings — the Java options a Procrun service (Tomcat) has in the registry.
	Settings []string
	Java     []JVM
	Net      []NetProcess
	Err      string // its processes cannot be read
}

// JVM is a running Java process of a service: its own, or one it has started.
type JVM struct {
	PID     uint32
	Started time.Time
	Line    string   // command line
	Env     []string // its variables, NAME=value
	Modules []string // full paths
	Version string   // "1.8.0_392", "21.0.5"; "" = not known
}

// Event is one entry of the Service Control Manager in the System log. Texts
// holds the display name of the service somewhere, depending on the ID.
type Event struct {
	Time  time.Time
	ID    int
	Texts []string
}

// What the Service Control Manager writes when a service is in trouble.
const (
	evNoStart    = 7000 // could not be started
	evTimeout    = 7009 // did not connect in time
	evHung       = 7022 // hung while starting
	evEnded      = 7023 // ended with an error
	evOwnError   = 7024 // ended with an error of its own
	evDied       = 7031 // process gone, a recovery action follows
	evDiedNoHelp = 7034 // process gone
)

var troubles = []int{evNoStart, evTimeout, evHung, evEnded, evOwnError, evDied, evDiedNoHelp}

func (e Event) about(s Service) bool {
	return slices.ContainsFunc(e.Texts, func(t string) bool {
		return t != "" && (strings.EqualFold(t, s.Display) || strings.EqualFold(t, s.Name))
	})
}

// blame returns the troubles since the write that the process from before it
// cannot have caused: that one never saw our variables. In doubt it is ours;
// that costs traces, the other mistake a service that does not start.
func blame(events []Event, r *record, s Service, boot time.Time) []Event {
	var all []Event
	for _, e := range events {
		if e.Time.After(r.Written) && slices.Contains(troubles, e.ID) && e.about(s) {
			all = append(all, e)
		}
	}
	slices.SortStableFunc(all, func(a, b Event) int { return a.Time.Compare(b.Time) })
	if r.Old == nil {
		return all
	}
	if r.Old.is(s) {
		return nil // still the same process
	}
	// Until when can it have been the old one? Its end is known when the agent
	// was there; else it was over at the restart of the server, or when the
	// process of now began.
	end := r.Old.Ended
	switch {
	case !end.IsZero():
		end = end.Add(500 * time.Millisecond) // Windows writes it down just after
	case boot.After(r.Written):
		end = boot
	case s.PID != 0:
		end = s.Started
	default:
		return all
	}
	var out []Event
	old := false // it can only end once
	for _, e := range all {
		atStart := e.ID == evNoStart || e.ID == evTimeout || e.ID == evHung
		if !old && !atStart && !e.Time.After(end) {
			old = true
			continue
		}
		out = append(out, e)
	}
	return out
}

// Limits of the safety net.
const (
	// proofTime — a service has run that long with our agent in it, then
	// its first start was good.
	proofTime = 10 * time.Minute
	// upTime — a service that had a process to trace must have one again.
	upTime = 3 * time.Minute
	// loadTime — a process younger than that may still be loading.
	loadTime = time.Minute

	crashLimit  = 3
	crashWindow = 10 * time.Minute
)

// tripped — did the service get into trouble with what was written? On its
// first start one failure is enough. After that it takes a series: a service
// that has proved itself has reasons of its own to fail now and then.
func tripped(l language, events []Event, r *record, s Service, boot, now time.Time) (Reason, bool) {
	bad := blame(events, r, s, boot)
	if !r.Proven {
		if len(bad) > 0 {
			return Reason{Code: "çöktü", Text: fmt.Sprintf("izleme açıldıktan sonraki ilk açılışta servis hata verdi (Windows olay kaydı %d)", bad[len(bad)-1].ID)}, true
		}
		if s.State == Running && s.Err == "" && s.Started.After(r.Written) && now.Sub(s.Started) > upTime &&
			!settled(l.processes(s, r.Change), now) {
			return l.words().down, true
		}
		return Reason{}, false
	}
	for i := crashLimit - 1; i < len(bad); i++ {
		if bad[i].Time.Sub(bad[i-crashLimit+1].Time) <= crashWindow {
			return Reason{Code: "çöktü", Text: fmt.Sprintf("servis 10 dakikada en az %d kez hata verdi", crashLimit)}, true
		}
	}
	return Reason{}, false
}

func loaded(modules []string, dll string) bool {
	return slices.ContainsFunc(modules, func(m string) bool {
		return strings.EqualFold(m[strings.LastIndexAny(m, `\/`)+1:], dll)
	})
}

// settled — is one of them older than loadTime?
func settled(ps []running, now time.Time) bool {
	return slices.ContainsFunc(ps, func(p running) bool { return now.Sub(p.started) > loadTime })
}

// proven — see proofTime.
func proven(l language, r *record, s Service, now time.Time) bool {
	return slices.ContainsFunc(l.processes(s, r.Change), func(p running) bool {
		return p.ours && p.loaded && now.Sub(p.started) >= proofTime
	})
}

// evidence — is a service that has our variables traced?
func evidence(l language, r *record, s Service, now time.Time) (State, Reason) {
	switch {
	case s.PID == 0:
		return tracing.Waiting, Reason{Code: "çalışmıyor", Text: "servis çalışmıyor; açılınca devreye girer"}
	case !s.Started.After(r.Written):
		return tracing.Waiting, Reason{Code: "yeniden-başlamadı", Text: "servis henüz yeniden başlamadı; ajan onu yeniden başlatmaz"}
	case s.Err != "":
		return tracing.Waiting, Reason{Code: "okunamadı", Text: "servis yeniden başladı ama süreci okunamıyor: " + s.Err}
	}
	ps, mine := l.processes(s, r.Change), false
	for _, p := range ps {
		if p.ours {
			if mine = true; p.loaded {
				return tracing.Active, Reason{}
			}
		}
	}
	switch {
	case !settled(ps, now):
		return tracing.Waiting, l.words().awaited
	case !mine:
		return tracing.Failed, l.words().lost
	}
	return tracing.Failed, Reason{Code: "yüklenmedi", Text: "servis yeniden başladı ama izleme bileşeni yüklenmedi"}
}

func same(a, b string) bool { return iispool.Key(a) == iispool.Key(b) }
