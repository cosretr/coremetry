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
	blind  bool   // the event log cannot be read: no safety net
	root   string // our Java agents
	jar    string // the one of this build, "" = none
	broken string // why that file cannot be used, "" = it can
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
	codeNoJava  = "java-değil"
)

func (w world) decide(s Service, r *record) decision {
	var d decision
	selected := w.choice.Selects(s.Name)
	d.chosen = selected
	if w.intent.ServiceOff(s.Name) { // also while the rest of it is not known
		d.chosen, d.why = false, Reason{Code: tracing.CodeRemoteOff, Text: "izleme Coremetry'den kapatıldı"}
	}
	d.resume = r.Halt != nil && !selected
	base := s.Env
	if r.written() {
		if why, bad := tripped(w.events, r, s, w.facts.Boot, w.now); bad {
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
	if d.why = w.against(s, r, entries); !d.why.None() {
		// One tool per process: ours goes, the other one stays. And a Java does
		// not start with a file that is not there.
		if r.written() && (d.why.Code == codeForeign || d.why.Code == codeFile) {
			d.step = takeBack
		}
		return d
	}
	vars, notes := w.vars(s, d.service, entries)
	if d.change, err = add(base, javaOption(w.jar), w.machine(varJava), vars); err != nil {
		d.why = Reason{Code: "biçim", Text: err.Error()}
		return d
	}
	d.notes = notes
	if !r.written() || !alike(d.change.After, s.Env, d.change.Option) {
		if d.why = w.fits(s, d.change); d.why.None() {
			d.step = write
		}
	}
	return d
}

// against — why the service cannot be traced.
func (w world) against(s Service, r *record, entries []string) Reason {
	if why := w.unfit(); !why.None() {
		return why
	}
	if t := foreign(s, w.root, w.machine(varJava)); t != "" {
		return Reason{Code: codeForeign, Text: "başka bir izleme aracı var (" + t + "); aynı süreçte iki araç çalışmaz"}
	}
	if w.broken != "" {
		return Reason{Code: codeFile, Text: "Java izleme dosyası kullanılamıyor: " + w.broken}
	}
	if !r.written() {
		if why := w.stranger(s, entries); !why.None() {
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

// minJava — what the OpenTelemetry Java agent runs with.
const minJava = 8

// stranger looks at a service that never had our variables. It must run: only
// its process shows whether it is Java, and what else is in it.
func (w world) stranger(s Service, entries []string) Reason {
	switch {
	case strings.EqualFold(s.Name, evlog.Source):
		return Reason{Code: "ajanın-kendisi", Text: "bu, ajanın kendi servisi"}
	case !s.Single:
		return Reason{Code: "ortak-süreç", Text: "servis sürecini başka servislerle paylaşıyor"}
	case s.PID == 0 || s.State != Running:
		return Reason{Code: "çalışmıyor", Text: "servis çalışmıyor; Java olup olmadığı ve başka bir izleme aracı taşıyıp taşımadığı çalışırken görülür"}
	case s.Err != "":
		return Reason{Code: "süreç-okunamadı", Text: "servisin süreci okunamıyor: " + s.Err}
	case len(s.Java) == 0:
		return Reason{Code: codeNoJava, Text: "servisin Java süreci yok"}
	}
	expect, own := find(entries, varJava)
	if !own {
		expect = w.machine(varJava)
	}
	if !closed(expect) {
		return Reason{Code: "tırnak", Text: varJava + " değerinde kapanmayan tırnak var"}
	}
	texts := append(slices.Clone(s.Settings), expect)
	for _, j := range s.Java {
		switch v := major(j.Version); {
		case loaded(j.Modules, "j9vm29.dll") || strings.Contains(strings.ToLower(strings.Join(j.Modules, "|")), "j9vm"):
			return Reason{Code: "java-türü", Text: "OpenJ9 (IBM) Java: bununla denenmedi"}
		case v == 0:
			return Reason{Code: "java-sürümü", Text: "Java sürümü okunamadı"}
		case v < minJava:
			return Reason{Code: "java-sürümü", Text: fmt.Sprintf("Java %s: en az Java %d gerekir", j.Version, minJava)}
		}
		// The process shows what a wrapper (WinSW, Procrun, a script) makes of
		// the variable. When it is not what the registry says, ours would be
		// lost the same way, or take the place of theirs.
		// A process that still runs with ours from before counts without it.
		got, _ := find(j.Env, varJava)
		if our := ourOption(got, w.root); our != "" {
			got, _ = without(got, our)
		}
		if got != expect {
			return Reason{Code: "değişken-başka", Text: "Java süreci " + varJava + " değişkenini servisin ayarından almıyor: servisi başlatan program ya da servis hesabı kendi değerini koyuyor, ya da servis bu değişken değiştikten sonra yeniden başlamadı"}
		}
		texts = append(append(texts, j.Line), options(j.Env)...)
	}
	if slices.ContainsFunc(texts, securityManager) {
		return Reason{Code: "security-manager", Text: "uygulama Java Security Manager ile çalışıyor; izleme bileşeni izin hatalarına yol açardı"}
	}
	return Reason{}
}

// oldJavaLimit — Java 8 ignores the whole variable from 1024 characters on:
// options of the service would be lost.
const oldJavaLimit = 1000

var pathRE = regexp.MustCompile(`^[A-Za-z]:[A-Za-z0-9 ._()\\-]+$`)

// fits — can every Java of the service read the changed variable?
func (w world) fits(s Service, c Change) Reason {
	if !pathRE.MatchString(w.jar) {
		return Reason{Code: "kurulum-yolu", Text: "ajanın kurulum klasörünün adında Java'nın okuyamayabileceği bir karakter var: " + w.jar}
	}
	es, err := c.After.entries()
	if err != nil {
		return Reason{Code: "biçim", Text: err.Error()}
	}
	v, _ := find(es, varJava)
	if !closed(v) {
		return Reason{Code: "tırnak", Text: varJava + " değerinde kapanmayan tırnak var"}
	}
	for _, j := range s.Java {
		if m := major(j.Version); m < 9 && len(v) > oldJavaLimit {
			return Reason{Code: "uzun", Text: fmt.Sprintf("%s çok uzun olurdu (%d karakter): Java 8 o zaman hepsini yok sayar", varJava, len(v))}
		}
	}
	return Reason{}
}

// vars — the variables besides JAVA_TOOL_OPTIONS. What the service or the
// server has already is the operator's and stays; an exporter setting of
// theirs is not mixed with ours.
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
