package tracing

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

// The look at an application before it is traced (docs/agent/iis-tracing-plan.md,
// "Ön kontrol"). Tracing makes an application run with the libraries of our
// package where it has older ones. Here is found out, from its files alone,
// whether it can. The files are only read, nothing is loaded or run.

// AppFiles is what the folder of one application says about its libraries.
type AppFiles struct {
	// Auto — an automatic instrumentation of its own is in bin.
	Auto bool
	// Libs — the assemblies in bin that our package has too.
	Libs []netasm.Name
	// Redirects of its web.config, for any assembly.
	Redirects []Redirect
	// SQLClient — the version of the Microsoft.Data.SqlClient in bin, zero
	// without one, or when its file cannot be read.
	SQLClient netasm.Version
}

// Redirect is one bindingRedirect: who asks for Name in From … To gets New.
type Redirect struct {
	Name, Token   string
	From, To, New netasm.Version
}

// Libs — the assemblies of our package by lower-case name.
type Libs map[string]netasm.Name

func (l Libs) has(name string) bool { _, ok := l[strings.ToLower(name)]; return ok }

// largest web.config that is read.
const maxWebConfig = 16 << 20

// inspect reads the application in dir. ours says which file names in bin
// are worth opening. A local folder that does not exist holds nothing; a
// share that does not answer is an error.
func inspect(dir string, ours func(name string) bool) (AppFiles, error) {
	var a AppFiles
	b, err := readSome(filepath.Join(dir, "web.config"), maxWebConfig)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return a, err
	default:
		if a.Redirects, err = redirects(b); err != nil {
			return a, err
		}
	}
	es, err := os.ReadDir(filepath.Join(dir, "bin"))
	if errors.Is(err, os.ErrNotExist) {
		if strings.HasPrefix(dir, `\\`) {
			if _, rerr := os.ReadDir(dir); rerr != nil {
				return a, err
			}
		}
		return a, nil
	}
	if err != nil {
		return a, err
	}
	for _, e := range es {
		low := strings.ToLower(e.Name())
		name, dll := strings.CutSuffix(low, ".dll")
		if strings.HasPrefix(low, "opentelemetry.autoinstrumentation") {
			a.Auto = true
		} else if low == "microsoft.data.sqlclient.dll" {
			// Only for a note: a file that cannot be read is no reason against
			// tracing.
			if n, err := readName(filepath.Join(dir, "bin", e.Name())); err == nil {
				a.SQLClient = n.Version
			}
		} else if dll && !e.IsDir() && ours(name) {
			n, err := readName(filepath.Join(dir, "bin", e.Name()))
			if errors.Is(err, netasm.ErrNotNet) {
				continue
			}
			if err != nil {
				return a, fmt.Errorf("%s: %w", e.Name(), err)
			}
			a.Libs = append(a.Libs, n)
		}
	}
	return a, nil
}

func readName(path string) (netasm.Name, error) {
	f, err := os.Open(path)
	if err != nil {
		return netasm.Name{}, err
	}
	defer func() { _ = f.Close() }()
	return netasm.Read(f)
}

func readSome(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s: too large", filepath.Base(path))
	}
	return b, err
}

// redirects reads configuration/runtime/assemblyBinding of a web.config.
func redirects(b []byte) ([]Redirect, error) {
	var c struct {
		Binding []struct {
			AppliesTo string `xml:"appliesTo,attr"`
			Dependent []struct {
				Identity struct {
					Name  string `xml:"name,attr"`
					Token string `xml:"publicKeyToken,attr"`
				} `xml:"assemblyIdentity"`
				Redirect []struct {
					Old string `xml:"oldVersion,attr"`
					New string `xml:"newVersion,attr"`
				} `xml:"bindingRedirect"`
			} `xml:"dependentAssembly"`
		} `xml:"runtime>assemblyBinding"`
	}
	d := xml.NewDecoder(strings.NewReader(strings.ToValidUTF8(text(b), "?")))
	// Names and versions are ASCII in every encoding; text did UTF-16.
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := d.Decode(&c); err != nil && !(errors.Is(err, io.EOF) && len(bytes.TrimSpace(b)) == 0) {
		return nil, fmt.Errorf("web.config: %w", err)
	}
	var out []Redirect
	for _, bind := range c.Binding {
		if v := strings.TrimSpace(bind.AppliesTo); v != "" && !strings.HasPrefix(strings.ToLower(v), "v4") {
			continue // for another CLR
		}
		for _, x := range bind.Dependent {
			for _, r := range x.Redirect {
				from, to, isRange := strings.Cut(r.Old, "-")
				if !isRange {
					to = from
				}
				f, err1 := netasm.ParseVersion(from)
				t, err2 := netasm.ParseVersion(to)
				n, err3 := netasm.ParseVersion(r.New)
				if err := errors.Join(err1, err2, err3); err != nil {
					return nil, fmt.Errorf("web.config, %s: %w", x.Identity.Name, err)
				}
				out = append(out, Redirect{x.Identity.Name, x.Identity.Token, f, t, n})
			}
		}
	}
	return out, nil
}

// covers — is the redirect about this assembly in this version?
func (r Redirect) covers(n netasm.Name) bool {
	return strings.EqualFold(r.Name, n.Name) && (r.Token == "" || strings.EqualFold(r.Token, n.Token)) &&
		r.From.Compare(n.Version) <= 0 && n.Version.Compare(r.To) <= 0
}

// codeOwn — the application does its own tracing.
const codeOwn = "kendi-izlemesi"

// ownOpenTelemetry — the instrumentation would get the application's copy in
// the place of its own. Measured on a real IIS with 1.3 to 1.15: every call
// is answered with 500.
func (a AppFiles) ownOpenTelemetry() bool {
	return slices.ContainsFunc(a.Libs, netasm.OpenTelemetryCore)
}

// unseenSQL — the instrumentation does not see the queries of this
// application. Microsoft.Data.SqlClient 3 reports them on .NET Framework in
// another form than 2 and 4 do, and no setting changes that
// (docs/agent/iis-tracing-plan.md, "SQL adımları"). The application itself is
// none the worse for it.
func (a AppFiles) unseenSQL() string {
	if a.SQLClient[0] != 3 {
		return ""
	}
	return "Microsoft.Data.SqlClient 3.x kullanıyor: izleme bu sürümün SQL çağrılarını göremez, trace'te SQL adımı çıkmaz; 2.x'te, 4.x'te ve üstünde çıkar"
}

// verdict — why the application cannot run with ours, and if it can, what
// changes for it.
func (a AppFiles) verdict(ours Libs) (why Reason, note string) {
	if a.Auto {
		return Reason{codeOwn, "kendi OpenTelemetry izlemesini getiriyor"}, ""
	}
	if a.ownOpenTelemetry() {
		return Reason{codeOwn, "bin klasöründe kendi OpenTelemetry kitaplığını taşıyor; izleme açılırsa ikisi karışır ve uygulama hata verirdi"}, ""
	}
	for _, r := range a.Redirects {
		// Ours would be sent to an older one, and miss what is new in it.
		// Measured on a real IIS: the application answers every call with 500.
		if n, ok := ours[strings.ToLower(r.Name)]; ok && r.covers(n) && r.New.Compare(n.Version) < 0 {
			return Reason{"sürüm-yönlendirme", fmt.Sprintf(
				"web.config'i %s kitaplığının %s sürümünü de %s sürümüne yönlendiriyor; izleme %s ister ve uygulama hata verirdi",
				n.Name, n.Version, r.New, n.Version)}, ""
		}
	}
	var up []string
	for _, l := range a.Libs {
		if n := ours[strings.ToLower(l.Name)]; l.Version[0] < n.Version[0] {
			up = append(up, fmt.Sprintf("%s %d → %d", n.Name, l.Version[0], n.Version[0]))
		}
	}
	if up == nil {
		return Reason{}, ""
	}
	slices.Sort(up)
	return Reason{}, "izlenirken şu kitaplıkların daha yeni sürümüyle çalışır: " + strings.Join(up, ", ")
}
