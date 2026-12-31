package profileconv

// origin.go — çerçeve kimin kodu: uygulamanın, bir kitaplığın ya da çalışma
// zamanının. Önyüzdeki alev grafiği aynı ayrımla renklenir (profileMethods.ts
// frameOrigin); iki taraf aynı tabloyla sınanır (TestFrameOriginMatchesFrontend).

import (
	"regexp"
	"strings"

	"github.com/cilcenk/coremetry/internal/stackparse"
)

type FrameOriginKind string

const (
	OriginApp     FrameOriginKind = "app"
	OriginLibrary FrameOriginKind = "library"
	OriginRuntime FrameOriginKind = "runtime"
)

var (
	jvmSlashRe  = regexp.MustCompile(`^([a-z_][\w$]*(?:/[\w$]+)*)/([A-Z].*)$`)
	dottedRe    = regexp.MustCompile(`^(?:[a-z_][\w$]*\.)+[A-Z].*$`)
	jvmClrRe    = regexp.MustCompile(`^(?:java|javax|jdk|sun|com\.sun|kotlin|scala|System|Microsoft|Interop|Internal)\.`)
	goStdRe     = regexp.MustCompile(`^(?:runtime|sync|syscall|os|io|bufio|net|encoding|reflect|time|strings|bytes|fmt|crypto|compress|sort|strconv|context|math|database|hash|errors|log|regexp|path|unicode|internal|slices|maps)[./]`)
	goLibraryRe = regexp.MustCompile(`^(?:golang\.org|google\.golang\.org|gopkg\.in|go\.[a-z.]+)/`)
)

// FrameOrigin — SAF. Paketi olmayan ad (kök, yerel işlev) çalışma zamanıdır.
func FrameOrigin(name string) FrameOriginKind {
	full := name
	if m := jvmSlashRe.FindStringSubmatch(name); m != nil && !strings.Contains(m[2], "/") {
		full = strings.ReplaceAll(m[1], "/", ".") + "." + m[2]
	} else if !dottedRe.MatchString(name) && strings.Index(name[strings.LastIndex(name, "/")+1:], ".") <= 0 {
		return OriginRuntime
	}
	switch {
	case jvmClrRe.MatchString(full), goStdRe.MatchString(full):
		return OriginRuntime
	case goLibraryRe.MatchString(full), stackparse.IsLibraryClass(full):
		return OriginLibrary
	}
	return OriginApp
}
