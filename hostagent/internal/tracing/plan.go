package tracing

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
)

// world is everything a decision depends on.
type world struct {
	now     time.Time
	server  string // for the names of IIS's own pools
	tracing *config.Tracing
	port    int  // of the agent's OTLP/HTTP receiver
	otlp    bool // that receiver is on
	intent  intent.Intent
	known   bool // false: nobody can say what Coremetry took away
	facts   Facts
	// defaultsEnv — the pool defaults carry variables.
	defaultsEnv bool
	records     records
	workers     []Worker
	events      []Event
	blind       bool   // the event log cannot be read: no safety net
	unread      bool   // IIS may not have read the last write
	hidden      bool   // the processes could not be listed
	root, home  string // our packages; the one of this build, "" = none
	// ownTracing — does this application bring its own OpenTelemetry? Asked
	// only about pools that would get variables.
	ownTracing func(iispool.App) (bool, error)
}

// step is what happens to one pool in this round.
type step int

const (
	leave step = iota
	add
	update
	takeBack
	release // the recycle setting, once the pool has restarted
)

type decision struct {
	pool    iispool.Pool
	step    step
	service string
	auto    bool // nobody chose the name
	chosen  bool // selected here, and Coremetry has nothing against it
	// why nothing (more) is written although the pool is selected, or why
	// something is taken back.
	why Reason
	// halt — remember why, and do not try again. resume forgets that.
	halt, resume bool
	foreign      string // see record.Foreign
}

func (w world) decide(p iispool.Pool) decision {
	r := w.records[iispool.Key(p.Name)]
	if r == nil {
		r = &record{Pool: p.Name}
	}
	d := decision{pool: p}
	d.service, d.auto = w.name(p, r)
	ws := of(w.workers, p.Name)
	d.foreign = w.foreign(r, ws)

	selected := w.tracing.Selects(p.Name)
	d.chosen = selected
	if w.known && w.intent.PoolOff(p.Name) {
		d.chosen, d.why = false, Reason{CodeRemoteOff, "izleme Coremetry'den kapatıldı"}
	}
	d.resume = r.Halt != nil && !selected
	if r.written() {
		if why, bad := tripped(w.events, p.Name, r.Written, r.Old); bad {
			d.step, d.why, d.halt = takeBack, why, selected
			return d
		}
	}
	switch {
	case !d.chosen:
		if r.written() {
			d.step = takeBack
			return d
		}
	case r.Halt != nil:
		d.why = *r.Halt
		if r.written() {
			d.step = takeBack
			return d
		}
	default:
		if d.why = w.against(p, r, d.foreign); d.why.None() {
			switch {
			case !r.written():
				if d.why = w.apps(p); d.why.None() {
					d.step = add
					return d
				}
			case !slices.Equal(r.Change.Vars, w.vars(p, d)):
				d.step = update
				return d
			}
		} else if r.written() && d.why.Code == codeProfiler {
			// One tool per process: ours goes, the other one stays.
			d.step = takeBack
			return d
		}
	}
	if w.releasable(r, ws) {
		d.step = release
	}
	return d
}

func (w world) vars(p iispool.Pool, d decision) []iispool.Var {
	return variables(p.Name, d.service, w.home, w.port)
}

// name — the service name of the pool, and whether nobody chose it.
func (w world) name(p iispool.Pool, r *record) (string, bool) {
	if n := givenName(p.Name, w.tracing, w.intent); n != "" {
		return n, false
	}
	if r.written() && r.AutoName && r.value(varResource) == poolAttr+percent(p.Name) {
		if n := r.value(varService); n != "" {
			return n, true
		}
	}
	return ownName(p, w.server), true
}

// CodeRemoteOff — Coremetry switched the pool off; selecting it here again
// does not change that.
const CodeRemoteOff = "coremetry-kapattı"

const (
	codeProfiler = "başka-profiler"
	codeUnknown  = "niyet-bilinmiyor"
)

// against — why the pool cannot be traced, as far as it can be told without
// looking into its applications.
func (w world) against(p iispool.Pool, r *record, foreign string) Reason {
	if why := unfit(w.facts, w.defaultsEnv); !why.None() {
		return why
	}
	if !strings.EqualFold(p.Runtime, "v4.0") {
		if p.Runtime == "" {
			return Reason{"havuz-clr", "No Managed Code: .NET Framework havuzu değil"}
		}
		return Reason{"havuz-clr", "havuzun .NET sürümü " + p.Runtime + ", v4.0 gerekir"}
	}
	if foreign != "" {
		return Reason{codeProfiler, "başka bir izleme aracı var (" + foreign + ")"}
	}
	ours := map[string]bool{}
	for _, v := range w.vars(p, decision{}) {
		ours[strings.ToUpper(v.Name)] = true
	}
	names := make([]string, 0, len(p.Env))
	for n := range p.Env {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if up := strings.ToUpper(n); ours[up] && !r.holds(up, p.Env[n]) {
			if up == varProfiler && !strings.EqualFold(p.Env[n], profilerCLSID) {
				return Reason{codeProfiler, "havuzda başka bir profiler tanımlı (COR_PROFILER)"}
			}
			return Reason{"değişken-dolu", "havuzda " + n + " zaten tanımlı"}
		}
	}
	if !r.written() && p.KeepRefused {
		return Reason{"koruma-reddi", "havuz her ayar değişikliğinde yeniden başlasın diye ayarlanmış (disallowRotationOnConfigChange=false)"}
	}
	for _, x := range of(w.workers, p.Name) {
		if x.Err != "" && !r.written() {
			return Reason{"süreç-okunamadı", "havuzun süreci okunamıyor: " + x.Err}
		}
	}
	if len(of(w.workers, p.Name)) == 0 && !r.written() {
		for _, x := range w.workers {
			if foreignTool(x.Modules, w.root, nil) == everywhere {
				return Reason{codeProfiler, "sunucuda " + everywhere + " var ve havuz çalışmıyor: bu havuzda olup olmadığı görülemiyor"}
			}
		}
	}
	switch {
	case !w.otlp:
		return Reason{"alıcı-kapalı", "ajanın yerel OTLP alıcısı kapalı (receivers.otlp: off)"}
	case w.home == "":
		return Reason{"paket-yok", "bu ajan derlemesinde .NET izleme paketi yok"}
	case w.blind:
		return Reason{"olay-günlüğü", "olay günlüğü okunamıyor: havuz çökerse fark edilemez"}
	case !w.known:
		return Reason{codeUnknown, "Coremetry'den gelen son ayar henüz okunamadı"}
	}
	return Reason{}
}

// holds — did we write this value? name in upper case.
func (r *record) holds(name, value string) bool {
	return r.written() && slices.ContainsFunc(r.Change.Vars, func(v iispool.Var) bool {
		return strings.ToUpper(v.Name) == name && v.Value == value
	})
}

// apps — an application with an automatic instrumentation of its own.
func (w world) apps(p iispool.Pool) Reason {
	for _, a := range p.Apps {
		own, err := w.ownTracing(a)
		if err != nil {
			return Reason{"uygulama-okunamadı", fmt.Sprintf("%s%s uygulamasının klasörü okunamıyor: %v", a.Site, a.Path, err)}
		}
		if own {
			return Reason{"kendi-izlemesi", fmt.Sprintf("%s%s uygulaması kendi OpenTelemetry izlemesini getiriyor", a.Site, a.Path)}
		}
	}
	return Reason{}
}

// foreign — another tool in the pool's processes; without a process that can
// be read the last answer stands.
func (w world) foreign(r *record, ws []Worker) string {
	seen := false
	extra := []string{r.value("COR_PROFILER_PATH_32"), r.value("COR_PROFILER_PATH_64")}
	for _, x := range ws {
		if x.Err != "" {
			continue
		}
		seen = true
		if t := foreignTool(x.Modules, w.root, extra); t != "" {
			return t
		}
	}
	if seen {
		return ""
	}
	return r.Foreign
}

// releasable — may the recycle setting go now? IIS can miss a write; then it
// would see the variables change in the very write that takes the setting
// away, and recycle the pool. So the pool must have no process, or only ones
// that started after the write, whether that one brought the variables or
// took them back, and none that shows the contrary.
func (w world) releasable(r *record, ws []Worker) bool {
	if !r.guarded() || w.unread || w.hidden || w.now.Before(r.Written.Add(guardHold)) {
		return false
	}
	return len(ws) == 0 || restarted(ws, r.Written) && !slices.ContainsFunc(ws, func(x Worker) bool {
		return x.Err != "" || w.stale(r, x)
	})
}

// stale — a process with another environment than the file has.
func (w world) stale(r *record, x Worker) bool {
	if r.written() {
		return loaded(x.Modules, "clr.dll") && !loaded(x.Modules, nativeDLL)
	}
	return slices.ContainsFunc(x.Modules, func(m string) bool { return strings.EqualFold(base(m), nativeDLL) && under(m, w.root) })
}

// apply carries the decisions out on the text. A pool that cannot be changed
// stays as it is and is named in failed.
func (w world) apply(src []byte, ds []decision) (out []byte, next records, failed map[string]Reason) {
	out, next, failed = src, w.records.clone(), map[string]Reason{}
	for i := range ds {
		d := &ds[i]
		r := next.at(d.pool.Name)
		if r.Foreign = ""; d.chosen { // nobody asks about the others
			r.Foreign = d.foreign
		}
		if d.resume {
			r.Halt = nil
		}
		if b, err := w.one(out, r, *d); err != nil {
			why := Reason{"yazılamadı", "havuz ayarı değiştirilemedi: " + err.Error()}
			if errors.Is(err, iispool.ErrTaken) {
				why = Reason{"koruma-reddi", "havuz yeniden başlatılmadan değiştirilemiyor: " + err.Error()}
			}
			failed[iispool.Key(d.pool.Name)] = why
		} else {
			out = b
		}
		if d.halt {
			r.Halt = &d.why
		}
	}
	return out, next.tidy(), failed
}

// one changes one pool. Whatever it writes also tells IIS not to recycle the
// pool for it. On an error r is unchanged.
func (w world) one(src []byte, r *record, d decision) ([]byte, error) {
	if d.step == leave {
		return src, nil
	}
	if d.step == release && r.written() {
		out, c, err := iispool.Release(src, *r.Change)
		if err != nil {
			return nil, err
		}
		r.Change = &c
		return out, nil
	}
	out := src
	if r.Change != nil {
		var err error
		if out, err = iispool.Remove(src, *r.Change); err != nil {
			return nil, err
		}
	}
	if d.step == release {
		r.Change = nil
		return out, nil
	}
	var vars []iispool.Var // none: the recycle setting alone, until IIS has read the file
	if d.step != takeBack {
		vars = w.vars(d.pool, d)
	}
	out, c, err := iispool.Add(out, d.pool.Name, vars, true)
	if err != nil {
		return nil, err
	}
	r.Replaced = d.step == update
	r.Change, r.Written, r.AutoName, r.Old = &c, w.now, d.auto && vars != nil, nil
	if vars == nil && !c.Keep { // the pool has that setting on its own
		r.Change = nil
	}
	if vars != nil {
		for _, x := range of(w.workers, d.pool.Name) {
			r.Old = append(r.Old, x.PID)
		}
	}
	return out, nil
}
