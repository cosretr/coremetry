package svctrace

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/config"
	"github.com/cilcenk/coremetry/hostagent/internal/evlog"
	"github.com/cilcenk/coremetry/hostagent/internal/intent"
	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

const (
	varService  = "OTEL_SERVICE_NAME"
	varResource = "OTEL_RESOURCE_ATTRIBUTES"
	varLogs     = "OTEL_LOGS_EXPORTER"
	varEndpoint = "OTEL_EXPORTER_OTLP_ENDPOINT"
	varProtocol = "OTEL_EXPORTER_OTLP_PROTOCOL"
	exporter    = "OTEL_EXPORTER_OTLP_"
	protocol    = "http/protobuf"
	// serviceAttr names the Windows service on every span; it also marks our
	// entries in the registry (see adopt).
	serviceAttr = "windows.service.name="
)

// world is everything a decision depends on.
type world struct {
	now    time.Time
	server string // for the names of services called like their program
	choice *config.ServiceTracing
	port   int  // of the agent's OTLP/HTTP receiver
	otlp   bool // that receiver is on
	intent intent.Intent
	known  bool // false: nobody can say what Coremetry took away
	facts  Facts
	events []Event
	blind  bool // the event log cannot be read: no safety net
	packs  map[Kind]pack
	// files looks at a .NET program and at what our package has against it.
	files func(exe string) (tracing.AppFiles, tracing.Libs, error)
}

// pack is what one language's agent is on this server.
type pack struct {
	root   string // folder of all versions
	file   string // the one of this build, "" = none
	broken string // why that cannot be used, "" = it can
}

func (w world) machine(name string) string {
	for _, v := range w.facts.Machine {
		if strings.EqualFold(v.Name, name) {
			return v.Value
		}
	}
	return ""
}

type step int

const (
	leave step = iota
	write      // for the first time, or anew
	takeBack
)

type decision struct {
	step    step
	chosen  bool   // selected here, and Coremetry has nothing against it
	service string // the service.name it has, or would get
	auto    bool   // nobody chose it
	change  Change // to write
	// why nothing (more) is written although the service is selected, or why
	// something is taken back.
	why Reason
	// halt — remember why, and do not try again. resume forgets that.
	halt, resume bool
	notes        []string
}

const (
	codeForeign = "başka-izleme"
	codeUnknown = "niyet-bilinmiyor"
	codeFile    = "paket"
	// codeNoRuntime — the name is from when there was only Java.
	codeNoRuntime = "java-değil"
	codeKind      = "tür"
)

func (w world) decide(s Service, r *record) decision {
	var d decision
	selected := w.choice.Selects(s.Name)
	d.chosen = selected
	if w.intent.ServiceOff(s.Name) { // also while the rest of it is not known
		d.chosen, d.why = false, Reason{Code: tracing.CodeRemoteOff, Text: "izleme Coremetry'den kapatıldı"}
	}
	d.resume = r.Halt != nil && !selected
	l := r.language(s)
	if l == nil { // it cannot be judged: it stays until it is not wanted
		if d.service, d.why = r.value(varService), (Reason{Code: codeKind, Text: errKind.Error()}); r.written() && !d.chosen {
			d.step = takeBack
		}
		return d
	}
	base := s.Env
	if r.written() {
		if why, bad := tripped(l, w.events, r, s, w.facts.Boot, w.now); bad {
			d.step, d.why, d.halt = takeBack, why, selected
			return d
		}
		var err error
		if base, err = remove(s.Env, *r.Change); err != nil {
			d.service, d.why = r.value(varService), Reason{Code: "biçim", Text: err.Error()}
			return d // nobody can tell the parts from each other
		}
	}
	entries, err := base.entries()
	d.service, d.auto = w.name(s, r, entries)
	switch {
	case !d.chosen:
		if r.written() {
			d.step = takeBack
		}
		return d
	case r.Halt != nil:
		if d.why = *r.Halt; r.written() {
			d.step = takeBack
		}
		return d
	}
	if err != nil {
		d.why = Reason{Code: "biçim", Text: err.Error()}
		return d
	}
	if d.why = w.against(l, s, r, entries); !d.why.None() {
		// One tool per process: ours goes, the other one stays. And a process
		// may not start with a file that is not there.
		if r.written() && (d.why.Code == codeForeign || d.why.Code == codeFile) {
			d.step = takeBack
		}
		return d
	}
	vars, notes := w.vars(s, d.service, entries)
	if d.change, err = l.change(w, base, vars); err != nil {
		d.why = Reason{Code: "biçim", Text: err.Error()}
		return d
	}
	d.notes = append(notes, l.notes(w, s)...)
	anew := !r.written() || !alike(l, d.change.After, s.Env, d.change)
	if r.written() { // refuses has looked at the others
		// The files may have changed since. A process that already runs with
		// ours is left alone: only its next start would change anything.
		why, unseen := l.clashes(w, s)
		switch {
		case !why.None() && (anew || !s.Started.After(r.Written)):
			d.step, d.why = takeBack, why
			return d
		case !why.None():
			d.notes = append(d.notes, why.Text)
		case anew && !unseen.None() && d.change.value(varHome) != r.value(varHome):
			// Not another package without a look; the old one is still there.
			d.notes = append(d.notes, "yeni izleme sürümü henüz yazılmadı, önceki yerinde: "+unseen.Text)
			return d
		}
	}
	if anew {
		if d.why = l.fits(w, s, d.change); d.why.None() {
			d.step = write
		}
	}
	return d
}

// against — why the service cannot be traced.
func (w world) against(l language, s Service, r *record, entries []string) Reason {
	if why := w.unfit(); !why.None() {
		return why
	}
	if t := l.foreign(w, s); t != "" {
		return Reason{Code: codeForeign, Text: "başka bir izleme aracı var (" + t + "); aynı süreçte iki araç çalışmaz"}
	}
	if b := w.packs[l.kind()].broken; b != "" {
		return Reason{Code: codeFile, Text: l.title() + " izleme dosyası kullanılamıyor: " + b}
	}
	if !r.written() {
		if why := w.stranger(l, s, entries); !why.None() {
			return why
		}
	}
	switch {
	case !w.otlp:
		return Reason{Code: "alıcı-kapalı", Text: "ajanın yerel OTLP alıcısı kapalı (receivers.otlp: off)"}
	case w.blind:
		return Reason{Code: "olay-günlüğü", Text: "olay günlüğü okunamıyor: servis hata verirse fark edilemez"}
	case !w.known:
		return Reason{Code: codeUnknown, Text: "Coremetry'den gelen son ayar henüz okunamadı"}
	}
	return Reason{}
}

// unfit — a server on which no service can be traced.
func (w world) unfit() Reason {
	switch {
	case !w.facts.Admin:
		return Reason{Code: "yetki", Text: "yönetici yetkisi yok: servis ayarı yazılamaz"}
	case w.facts.ServiceAccount != "" && !strings.EqualFold(w.facts.ServiceAccount, "LocalSystem"):
		return Reason{Code: "hesap", Text: "ajan servisi LocalSystem değil (" + w.facts.ServiceAccount + ")"}
	}
	return Reason{}
}

// stranger looks at a service that never had our variables. It must run: only
// its process shows what it is, and what else is in it.
func (w world) stranger(l language, s Service, entries []string) Reason {
	switch {
	case strings.EqualFold(s.Name, evlog.Source):
		return Reason{Code: "ajanın-kendisi", Text: "bu, ajanın kendi servisi"}
	case !s.Single:
		return Reason{Code: "ortak-süreç", Text: "servis sürecini başka servislerle paylaşıyor"}
	case s.PID == 0 || s.State != Running:
		return Reason{Code: "çalışmıyor", Text: "servis çalışmıyor; Java mı .NET mi olduğu ve başka bir izleme aracı taşıyıp taşımadığı çalışırken görülür"}
	case s.Err != "":
		return Reason{Code: "süreç-okunamadı", Text: "servisin süreci okunamıyor: " + s.Err}
	case len(runningIn(s)) > 1:
		return Reason{Code: "iki-dil", Text: "serviste hem Java hem .NET Framework süreci var; hangisinin izleneceği belli değil"}
	}
	return l.refuses(w, s, entries)
}

// vars — the variables every language gets. What the service or the server has
// already is the operator's and stays; an exporter setting of theirs is not
// mixed with ours.
func (w world) vars(s Service, name string, entries []string) (out []Var, notes []string) {
	theirs := func(name string) bool {
		_, there := find(entries, name)
		return there || w.machine(name) != ""
	}
	exports := slices.ContainsFunc(entries, func(e string) bool {
		return len(e) > len(exporter) && strings.EqualFold(e[:len(exporter)], exporter)
	}) || slices.ContainsFunc(w.facts.Machine, func(v Var) bool {
		return len(v.Name) > len(exporter) && strings.EqualFold(v.Name[:len(exporter)], exporter)
	})
	if exports {
		notes = append(notes, exporter+"… ayarı zaten var ve geçerli kalır: veri orada yazan adrese gider")
	}
	for _, v := range []Var{
		{varService, name},
		{varEndpoint, fmt.Sprintf("http://127.0.0.1:%d", w.port)},
		{varProtocol, protocol},
		{varLogs, "none"},
		{varResource, serviceAttr + tracing.Percent(s.Name)},
	} {
		if theirs(v.Name) || exports && strings.HasPrefix(v.Name, exporter) {
			continue
		}
		out = append(out, v)
	}
	return out, notes
}

// plainRE — names of the program, not of the application in it.
var plainRE = regexp.MustCompile(`(?i)^(apache )?(tomcat|jboss|wildfly|jetty|java|glassfish|payara)[ 0-9._-]*$`)

// name — the service.name, and whether nobody chose it.
func (w world) name(s Service, r *record, entries []string) (string, bool) {
	if v, ok := find(entries, varService); ok && v != "" {
		return v, false
	}
	if v := w.machine(varService); v != "" {
		return v, false
	}
	if v := w.intent.ServiceServiceName(s.Name); v != "" {
		return v, false
	}
	if v := w.choice.ServiceName(s.Name); v != "" {
		return v, false
	}
	if v := r.value(varService); r.AutoName && v != "" {
		return v, true
	}
	return tracing.PlainName(s.Name, w.server, plainRE.MatchString(s.Name)), true
}

// ErrUnsupported — there are no Windows services on this operating system.
var ErrUnsupported = errors.New("svctrace: not supported on this OS")
