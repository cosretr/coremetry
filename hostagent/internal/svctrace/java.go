package svctrace

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/tracing"
)

// java are the rules for the OpenTelemetry Java agent: one -javaagent option
// at the end of JAVA_TOOL_OPTIONS.
type java struct{}

func (java) kind() Kind             { return KindJava }
func (java) title() string          { return "Java" }
func (java) reads(name string) bool { return name == varJava }
func (java) mark(w world) string    { return `"-javaagent:` + w.packs[KindJava].root + `\` }

func (java) words() words {
	return words{
		down:    Reason{Code: "java-açılmadı", Text: "izleme açıldıktan sonra servis başladı ama Java süreci ayakta kalmadı"},
		awaited: Reason{Code: "java-bekleniyor", Text: "servis yeniden başladı; Java süreci bekleniyor"},
		lost:    Reason{Code: "ulaşmadı", Text: "servis yeniden başladı ama ayar Java sürecine ulaşmadı: servisi başlatan program " + varJava + " değişkenini değiştiriyor olabilir"},
	}
}

func (java) change(w world, before Value, vars []Var) (Change, error) {
	return add(before, javaOption(w.packs[KindJava].file), w.machine(varJava), vars)
}

func (java) strip(entry string, c Change) (string, bool) {
	n, v := split(entry)
	if !strings.EqualFold(n, varJava) || c.Option == "" {
		return entry, true
	}
	rest, ok := without(v, c.Option)
	switch {
	case !ok:
		return entry, true
	case !c.Own && (rest == "" || rest == c.Base):
		return "", false // the entry itself was ours
	}
	return n + "=" + rest, true
}

func (java) mask(entry string, c Change) string {
	n, v := split(entry)
	if !strings.EqualFold(n, varJava) {
		return entry
	}
	rest, _ := without(v, c.Option)
	return varJava + "=" + rest
}

func (java) holds(entries []string, c Change) bool {
	v, _ := find(entries, varJava)
	return c.Option != "" && strings.Contains(v, c.Option)
}

func (java) processes(s Service, c *Change) []running {
	var out []running
	for _, j := range s.Java {
		out = append(out, running{started: j.Started, ours: j.has(c), loaded: loaded(j.Modules, instrumentDLL)})
	}
	return out
}

func (java) knows(s Service) bool                   { return len(s.Java) > 0 }
func (java) notes(world, Service) []string          { return nil }
func (java) clashes(world, Service) (why, _ Reason) { return why, why }
func (java) removable(_ []string, c Change) []Var   { return c.Vars }
func (java) replaced(world, []string) bool          { return false }

func (java) version(s Service) string {
	var vs []string
	for _, j := range s.Java {
		if v := "Java " + cmp.Or(j.Version, "sürümü okunamadı"); !slices.Contains(vs, v) {
			vs = append(vs, v)
		}
	}
	return strings.Join(vs, ", ")
}

func (java) runs(w world, s Service) bool {
	return slices.ContainsFunc(s.Java, func(j JVM) bool {
		v, _ := find(j.Env, varJava)
		return ourOption(v, w.packs[KindJava].root) != ""
	})
}

const varJava = "JAVA_TOOL_OPTIONS"

// add puts option at the end of JAVA_TOOL_OPTIONS and vars behind the other
// entries. Everything that is there stays, in its place. machine is the
// server's own JAVA_TOOL_OPTIONS.
func add(before Value, option, machine string, vars []Var) (Change, error) {
	c := Change{Before: before, Option: option, Vars: vars}
	es, err := before.entries()
	if err != nil {
		return c, err
	}
	es = slices.Clone(es)
	at := -1
	for i, e := range es {
		if n, _ := split(e); strings.EqualFold(n, varJava) {
			if at >= 0 {
				return c, fmt.Errorf("serviste %s iki kez tanımlı", varJava)
			}
			at = i
		}
	}
	if c.Own = at >= 0; c.Own {
		n, v := split(es[at])
		es[at] = n + "=" + join(v, option)
	} else {
		c.Base = machine
		es = append(es, varJava+"="+join(machine, option))
	}
	for _, v := range vars {
		es = append(es, v.Name+"="+v.Value)
	}
	c.After = encode(es)
	return c, nil
}

func join(was, option string) string {
	if was == "" {
		return option
	}
	return was + " " + option
}

// without cuts option and the space in front of it.
func without(value, option string) (string, bool) {
	i := strings.Index(value, option)
	if i < 0 {
		return value, false
	}
	from, to := i, i+len(option)
	switch {
	case from > 0 && value[from-1] == ' ':
		from--
	case from == 0 && to < len(value) && value[to] == ' ':
		to++
	}
	return value[:from] + value[to:], true
}

// javaOption — quoted: the JVM splits JAVA_TOOL_OPTIONS at blanks.
func javaOption(jar string) string { return `"-javaagent:` + jar + `"` }

// ourOption finds an option of ours, of whatever version, below root; "" = none.
func ourOption(value, root string) string {
	const head = `"-javaagent:`
	for i := 0; ; {
		n := strings.Index(value[i:], head)
		if n < 0 {
			return ""
		}
		i += n
		end := strings.IndexByte(value[i+1:], '"')
		if end < 0 {
			return ""
		}
		opt := value[i : i+end+2]
		if path := opt[len(head):]; len(path) > len(root) && strings.EqualFold(path[:len(root)], root) && path[len(root)] == '\\' {
			return opt
		}
		i += len(opt)
	}
}

// closed — does every quote have its partner? A JVM does not start with one
// that has none.
func closed(options string) bool {
	quote := byte(0)
	for i := range len(options) {
		switch c := options[i]; {
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case c == quote:
			quote = 0
		}
	}
	return quote == 0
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

func (java) foreign(w world, s Service) string {
	root := w.packs[KindJava].root
	texts := slices.Clone(s.Settings)
	if es, err := s.Env.entries(); err == nil {
		texts = append(texts, options(es)...)
	}
	texts = append(texts, w.machine(varJava))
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

// minJava — what the OpenTelemetry Java agent runs with.
const minJava = 8

// oldJavaLimit — Java 8 ignores the whole variable from 1024 characters on:
// options of the service would be lost.
const oldJavaLimit = 1000

var pathRE = regexp.MustCompile(`^[A-Za-z]:[A-Za-z0-9 ._()\\-]+$`)

func (java) fits(w world, s Service, c Change) Reason {
	if jar := w.packs[KindJava].file; !pathRE.MatchString(jar) {
		return Reason{Code: "kurulum-yolu", Text: "ajanın kurulum klasörünün adında Java'nın okuyamayabileceği bir karakter var: " + jar}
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

func (java) refuses(w world, s Service, entries []string) Reason {
	if len(s.Java) == 0 {
		return Reason{Code: codeNoRuntime, Text: "servisin Java ya da .NET süreci yok"}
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
		if our := ourOption(got, w.packs[KindJava].root); our != "" {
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

func (java) adopt(w world, entries []string) *Change {
	j, _ := find(entries, varJava)
	opt := ourOption(j, w.packs[KindJava].root)
	if opt == "" {
		return nil
	}
	machine := w.machine(varJava)
	rest, _ := without(j, opt)
	c := &Change{Option: opt, Own: rest != "" && rest != machine, Base: machine, Vars: marked(entries)}
	if !c.Own {
		c.Base = rest
	}
	return c
}
