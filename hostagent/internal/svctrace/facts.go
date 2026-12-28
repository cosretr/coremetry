package svctrace

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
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
	// Machine — JAVA_TOOL_OPTIONS and OTEL_* of the whole server. A service
	// has them too, unless it says otherwise.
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
	// proofTime — a service has run that long with the Java agent in it, then
	// its first start was good.
	proofTime = 10 * time.Minute
	// jvmTime — a service that had a Java process must have one again.
	jvmTime = 3 * time.Minute
	// jvmAge — a Java process younger than that may still be loading.
	jvmAge = time.Minute

	crashLimit  = 3
	crashWindow = 10 * time.Minute
)

// tripped — did the service get into trouble with what was written? On its
// first start one failure is enough. After that it takes a series: a service
// that has proved itself has reasons of its own to fail now and then.
func tripped(events []Event, r *record, s Service, boot, now time.Time) (Reason, bool) {
	bad := blame(events, r, s, boot)
	down := ""
	if s.State == Stopped {
		down = "; servis duruyor, siz başlatmalısınız"
	}
	if !r.Proven {
		if len(bad) > 0 {
			return Reason{Code: "çöktü", Text: fmt.Sprintf("izleme açıldıktan sonraki ilk açılışta servis hata verdi (Windows olay kaydı %d)%s", bad[len(bad)-1].ID, down)}, true
		}
		if s.State == Running && s.Err == "" && s.Started.After(r.Written) && now.Sub(s.Started) > jvmTime &&
			!slices.ContainsFunc(s.Java, func(j JVM) bool { return now.Sub(j.Started) > jvmAge }) {
			return Reason{Code: "java-açılmadı", Text: "izleme açıldıktan sonra servis başladı ama Java süreci ayakta kalmadı"}, true
		}
		return Reason{}, false
	}
	for i := crashLimit - 1; i < len(bad); i++ {
		if bad[i].Time.Sub(bad[i-crashLimit+1].Time) <= crashWindow {
			return Reason{Code: "çöktü", Text: fmt.Sprintf("servis 10 dakikada en az %d kez hata verdi%s", crashLimit, down)}, true
		}
	}
	return Reason{}, false
}

func loaded(modules []string, dll string) bool {
	return slices.ContainsFunc(modules, func(m string) bool {
		return strings.EqualFold(m[strings.LastIndexAny(m, `\/`)+1:], dll)
	})
}

// instrumentDLL is the part of Java that a -javaagent brings into the process,
// and nothing else does: proof that one runs, ours or another.
const instrumentDLL = "instrument.dll"

// has — did this process start with what c wrote?
func (j JVM) has(c *Change) bool {
	v, ok := find(j.Env, varJava)
	return ok && c != nil && strings.Contains(v, c.Option) && !slices.ContainsFunc(c.Vars, func(w Var) bool {
		got, _ := find(j.Env, w.Name)
		return got != w.Value
	})
}

// proven — see proofTime.
func proven(r *record, s Service, now time.Time) bool {
	return slices.ContainsFunc(s.Java, func(j JVM) bool {
		return j.has(r.Change) && loaded(j.Modules, instrumentDLL) && now.Sub(j.Started) >= proofTime
	})
}

// evidence — is a service that has our variables traced?
func evidence(r *record, s Service, now time.Time) (State, Reason) {
	switch {
	case s.PID == 0:
		return tracing.Waiting, Reason{Code: "çalışmıyor", Text: "servis çalışmıyor; açılınca devreye girer"}
	case !s.Started.After(r.Written):
		return tracing.Waiting, Reason{Code: "yeniden-başlamadı", Text: "servis henüz yeniden başlamadı; ajan onu yeniden başlatmaz"}
	case s.Err != "":
		return tracing.Waiting, Reason{Code: "okunamadı", Text: "servis yeniden başladı ama süreci okunamıyor: " + s.Err}
	}
	mine := false
	for _, j := range s.Java {
		if j.has(r.Change) {
			if mine = true; loaded(j.Modules, instrumentDLL) {
				return tracing.Active, Reason{}
			}
		}
	}
	switch {
	case !slices.ContainsFunc(s.Java, func(j JVM) bool { return now.Sub(j.Started) > jvmAge }):
		return tracing.Waiting, Reason{Code: "java-bekleniyor", Text: "servis yeniden başladı; Java süreci bekleniyor"}
	case !mine:
		return tracing.Failed, Reason{Code: "ulaşmadı", Text: "servis yeniden başladı ama ayar Java sürecine ulaşmadı: servisi başlatan program " + varJava + " değişkenini değiştiriyor olabilir"}
	}
	return tracing.Failed, Reason{Code: "yüklenmedi", Text: "servis yeniden başladı ama izleme bileşeni yüklenmedi"}
}

var (
	agentRE    = regexp.MustCompile(`(?i)-(?:javaagent|agentpath):`)
	agentLibRE = regexp.MustCompile(`(?i)-agentlib:([a-z0-9_]+)`)
	managerRE  = regexp.MustCompile(`-Djava\.security\.manager(?:=(\S*))?`)
)

// ownAgent — does the text start a Java agent? jdwp and hprof are tools of the
// JVM itself and change no code.
func ownAgent(text string) bool {
	if agentRE.MatchString(text) {
		return true
	}
	for _, m := range agentLibRE.FindAllStringSubmatch(text, -1) {
		if lib := strings.ToLower(m[1]); lib != "jdwp" && lib != "hprof" {
			return true
		}
	}
	return false
}

func securityManager(text string) bool {
	for _, m := range managerRE.FindAllStringSubmatch(text, -1) {
		if v := strings.Trim(m[1], `"'`); v != "allow" && v != "disallow" {
			return true
		}
	}
	return false
}

// foreign names another tracing tool that the service has or will have, ""
// = none. root holds the Java agents this program has put there.
func foreign(s Service, root string, machine string) string {
	texts := slices.Clone(s.Settings)
	if es, err := s.Env.entries(); err == nil {
		texts = append(texts, options(es)...)
	}
	texts = append(texts, machine)
	for _, j := range s.Java {
		if t := tracing.ForeignTool(j.Modules); t != "" {
			return t
		}
		texts = append(append(texts, j.Line), options(j.Env)...)
		if v, _ := find(j.Env, varJava); ourOption(v, root) == "" && loaded(j.Modules, instrumentDLL) {
			return "servisin kendi Java agent'ı"
		}
	}
	for _, t := range texts {
		if our := ourOption(t, root); our != "" {
			t, _ = without(t, our)
		}
		if ownAgent(t) {
			return "servisin kendi Java agent'ı"
		}
	}
	return ""
}

// options — where a JVM takes options from besides its command line.
func options(env []string) []string {
	var out []string
	for _, n := range []string{varJava, "_JAVA_OPTIONS", "JDK_JAVA_OPTIONS", "JAVA_OPTS", "CATALINA_OPTS"} {
		if v, ok := find(env, n); ok {
			out = append(out, v)
		}
	}
	return out
}

// major — 8 of "1.8.0_392", 21 of "21.0.5", 0 when it says nothing.
func major(version string) int {
	parts := strings.FieldsFunc(version, func(r rune) bool { return r < '0' || r > '9' })
	if len(parts) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(parts[0])
	if n == 1 && len(parts) > 1 {
		n, _ = strconv.Atoi(parts[1])
	}
	return n
}

// releaseVersion reads JAVA_VERSION from the file "release" of a Java.
func releaseVersion(b []byte) string {
	for l := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "JAVA_VERSION="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// javaText — the versions of its Java processes for the list.
func javaText(s Service) string {
	var vs []string
	for _, j := range s.Java {
		if v := cmp.Or(j.Version, "sürümü okunamadı"); !slices.Contains(vs, v) {
			vs = append(vs, v)
		}
	}
	return strings.Join(vs, ", ")
}

func same(a, b string) bool { return iispool.Key(a) == iispool.Key(b) }
