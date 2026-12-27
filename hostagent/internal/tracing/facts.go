package tracing

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

// guardHold — how long disallowRotationOnConfigChange stays after a write, at
// least. Time alone is never enough, see releasable.
const guardHold = 5 * time.Minute

// settle — how long IIS may take to read a new applicationHost.config. A pool
// that starts earlier may still get the old environment (measured: right after
// the write on one of two Windows versions, never after 1 s or more).
const settle = 15 * time.Second

// The CLR and the profiler load with the first request, so a new process
// without the profiler proves nothing before profilerWait.
const profilerWait = 10 * time.Minute

// Safety net: crashLimit crashes within crashWindow take a pool back. IIS
// itself closes a pool at the fifth crash within five minutes (its defaults).
// The process after the third crash may still start with the variables; that
// leaves one crash to spare. A pool set to close earlier is not saved by this.
const (
	crashLimit  = 3
	crashWindow = 10 * time.Minute
)

// State of one pool.
type State string

const (
	NotTraced State = "izlenmiyor"
	Waiting   State = "bekleyen-restart"
	Active    State = "aktif"
	Failed    State = "hata"
	Blocked   State = "engelli"
	TakenBack State = "geri-alındı"
)

// Reason — why a pool is in its state: a stable code and one Turkish
// sentence for the screen.
type Reason struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// None — nothing stands in the way.
func (r Reason) None() bool { return r.Code == "" }

// Facts about the server. What cannot be read is an error of System.Facts,
// never a guess here.
type Facts struct {
	Host string // computer name
	// Admin — may this process change IIS (LocalSystem or an elevated administrator)?
	Admin bool
	// ServiceAccount of the installed agent service, "" = not installed (yet).
	ServiceAccount string
	SharedConfig   bool   // redirection.config is on: the file belongs to a farm
	IISMajor       int    // 0 = no IIS
	NetRelease     uint32 // .NET Framework 4 "Release", 0 = none
	Env            []EnvSource
}

// EnvSource — variables every worker process inherits from one place.
type EnvSource struct {
	Where string // W3SVC, WAS, or the machine
	Vars  []iispool.Var
}

// Worker is one running w3wp.exe.
type Worker struct {
	PID     uint32
	Pool    string
	Started time.Time
	Modules []string // full paths
	// Err — the modules could not be listed.
	Err string
}

// Event is one entry of the Windows event log that says something about a
// worker process.
type Event struct {
	Time time.Time
	ID   int
	Pool string // "" for Application Error, which only knows the process
	PID  uint32
	What string // the module that crashed, if known
}

// Event IDs of the safety net. 1026 (.NET Runtime) is not asked for: it names
// neither pool nor process, and WAS reports the same crash with both.
const (
	evDisabled = 5002 // WAS: pool disabled after a series of failures
	evDied     = 5009 // WAS: worker process terminated unexpectedly
	evFatal    = 5011 // WAS: fatal communication error with a worker process
	evAppError = 1000 // Application Error
	evUnread   = 5053 // WAS: a configuration change could not be processed
	evNoRead   = 5172 // WAS: the configuration file could not be read
)

const (
	minIIS = 10
	minNet = 394802 // .NET Framework 4.6.2
)

// closed — a server on which nothing may be written at all, not even to take
// something back.
func closed(f Facts) Reason {
	switch {
	case !f.Admin:
		return Reason{"yetki", "yönetici yetkisi yok: IIS ayarı okunamaz ve yazılamaz"}
	case f.SharedConfig:
		return Reason{"paylaşılan-ayar", "IIS paylaşılan ayar kullanıyor (redirection.config): yazılan her şey bütün sunuculara giderdi"}
	}
	return Reason{}
}

// unfit — a server on which no pool can be traced.
func unfit(f Facts, defaultsEnv bool) Reason {
	if r := closed(f); !r.None() {
		return r
	}
	switch {
	case f.ServiceAccount != "" && !strings.EqualFold(f.ServiceAccount, "LocalSystem"):
		return Reason{"hesap", "ajan servisi LocalSystem değil (" + f.ServiceAccount + ")"}
	case f.IISMajor < minIIS:
		return Reason{"iis-sürümü", fmt.Sprintf("IIS %d: havuz değişkeni IIS 10 ister", f.IISMajor)}
	case f.NetRelease < minNet:
		return Reason{"net-sürümü", ".NET Framework 4.6.2 ya da üstü yok"}
	case defaultsEnv:
		return Reason{"havuz-varsayılanı", "havuz varsayılanlarında ortam değişkeni var: kendi listesi olan havuz onları göremez"}
	}
	for _, s := range f.Env {
		for _, v := range s.Vars {
			if !strings.EqualFold(v.Name, varProfiler) || v.Value == "" {
				continue
			}
			who := "başka bir profiler"
			if strings.EqualFold(v.Value, profilerCLSID) {
				who = "ayrı kurulmuş bir OpenTelemetry"
			}
			return Reason{codeProfiler, fmt.Sprintf("%s ortamında COR_PROFILER tanımlı: %s", s.Where, who)}
		}
	}
	return Reason{}
}

// tools — other tracing tools by the start of their module names.
var tools = []struct{ prefix, name string }{
	{"oneagent", "OneAgent"}, {"ruxitagent", "OneAgent"},
	{"datadog.", "Datadog"}, {"newrelic.", "New Relic"}, {"appdynamics.", "AppDynamics"},
	{"instana", "Instana"}, {"elastic_apm", "Elastic"}, {"elastic.apm", "Elastic"},
	{"microsoftinstrumentationengine", "Microsoft Instrumentation Engine"},
}

// everywhere — these load into every process of the server.
const everywhere = "OneAgent"

func base(path string) string { return path[strings.LastIndexAny(path, `\/`)+1:] }

// foreignTool names another tracing tool among the modules, "" = none. root
// holds our packages, extra are more paths that are ours.
func foreignTool(modules []string, root string, extra []string) string {
	for _, m := range modules {
		b := strings.ToLower(base(m))
		for _, t := range tools {
			if strings.HasPrefix(b, t.prefix) {
				return t.name
			}
		}
		if strings.EqualFold(b, nativeDLL) && !under(m, root) &&
			!slices.ContainsFunc(extra, func(p string) bool { return strings.EqualFold(p, m) }) {
			return "ayrı kurulmuş bir OpenTelemetry"
		}
	}
	return ""
}

func under(path, root string) bool {
	return root != "" && strings.HasPrefix(strings.ToLower(path), strings.ToLower(strings.TrimRight(root, `\`)+`\`))
}

func loaded(modules []string, dll string) bool {
	return slices.ContainsFunc(modules, func(m string) bool { return strings.EqualFold(base(m), dll) })
}

func of(ws []Worker, pool string) []Worker {
	var out []Worker
	for _, w := range ws {
		if iispool.Key(w.Pool) == iispool.Key(pool) {
			out = append(out, w)
		}
	}
	return out
}

// fresh — started when IIS surely had read what was written at t.
func fresh(w Worker, t time.Time) bool { return w.Started.After(t.Add(settle)) }

// restarted — every process of the pool, at least one, runs with what was
// written at t.
func restarted(ws []Worker, t time.Time) bool {
	return len(ws) > 0 && !slices.ContainsFunc(ws, func(w Worker) bool { return !fresh(w, t) })
}

// codeRequest — restarted, but nobody has called the application yet.
const codeRequest = "istek-bekliyor"

// evidence — is a pool whose variables were written at t traced? ws are its
// processes. replaced: it had variables of ours before, so the profiler alone
// does not tell the new ones from the old.
func evidence(ws []Worker, t time.Time, replaced bool, now time.Time) (State, Reason) {
	if len(ws) == 0 {
		return Waiting, Reason{"çalışmıyor", "havuzun çalışan süreci yok; açılınca devreye girer"}
	}
	last := slices.MaxFunc(ws, func(a, b Worker) int { return a.Started.Compare(b.Started) })
	switch {
	case loaded(last.Modules, nativeDLL) && (fresh(last, t) || !replaced && last.Started.After(t)):
		return Active, Reason{}
	case !fresh(last, t):
		return Waiting, Reason{"yeniden-başlamadı", "havuz henüz yeniden başlamadı"}
	case last.Err != "":
		return Waiting, Reason{"okunamadı", "havuz yeniden başladı ama süreci okunamıyor: " + last.Err}
	case !loaded(last.Modules, "clr.dll"):
		return Waiting, Reason{codeRequest, "havuz yeniden başladı; ilk istekle devreye girer"}
	case now.Sub(last.Started) < profilerWait:
		return Waiting, Reason{"profiler-bekleniyor", "havuz yeniden başladı; izleme bileşeni henüz yüklenmedi"}
	}
	return Failed, Reason{"profiler-yüklenmedi", "havuz yeniden başladı ama izleme bileşeni yüklenmedi"}
}

// missed — did IIS fail to read applicationHost.config since t?
func missed(events []Event, t time.Time) bool {
	return slices.ContainsFunc(events, func(e Event) bool {
		return (e.ID == evUnread || e.ID == evNoRead) && !e.Time.Before(t)
	})
}

// tripped — did the pool get into trouble since the write at t? old are the
// processes that ran before it: their end is not the fault of the change.
// last is the time of the newest crash, zero for a pool that IIS has closed.
func tripped(events []Event, pool string, t time.Time, old []uint32) (why Reason, bad bool) {
	what := map[uint32]string{}
	for _, e := range events {
		if e.ID == evAppError && e.What != "" {
			what[e.PID] = e.What
		}
	}
	type crash struct {
		at  time.Time
		pid uint32
	}
	var crashes []crash
	disabled := false
	for _, e := range events {
		if !e.Time.After(t) || e.Pool == "" || iispool.Key(e.Pool) != iispool.Key(pool) {
			continue
		}
		switch e.ID {
		case evDisabled:
			disabled = true
		case evDied, evFatal:
			// One crash can be reported twice.
			again := slices.ContainsFunc(crashes, func(c crash) bool { return c.pid == e.PID && e.PID != 0 })
			if !again && !slices.Contains(old, e.PID) {
				crashes = append(crashes, crash{e.Time, e.PID})
			}
		}
	}
	slices.SortFunc(crashes, func(a, b crash) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.pid, b.pid)) })
	in := ""
	for _, c := range crashes {
		if w := what[c.pid]; w != "" {
			in = " (son hata: " + w + ")"
		}
	}
	if disabled {
		return Reason{"havuz-kapandı", "izleme açıldıktan sonra IIS havuzu kapattı" + in + "; havuzu siz başlatmalısınız"}, true
	}
	for i := crashLimit - 1; i < len(crashes); i++ {
		if crashes[i].at.Sub(crashes[i-crashLimit+1].at) <= crashWindow {
			return Reason{"çöktü", fmt.Sprintf("izleme açıldıktan sonra havuz 10 dakikada en az %d kez çöktü%s", crashLimit, in)}, true
		}
	}
	return Reason{}, false
}
