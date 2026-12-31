// Package dotnetauto brings OpenTelemetry .NET Automatic Instrumentation to
// the server: it carries the upstream release inside the agent (build tag
// dotnetauto), unpacks it next to the agent and registers its .NET Framework
// assemblies in the global assembly cache, as the upstream PowerShell module
// does, except for the ones in shadows. It sets no environment variable and
// restarts nothing.
package dotnetauto

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

// The one release this agent carries. Keep in step with
// scripts/fetch-dotnet-auto.sh (TestFetchScript).
const (
	Version = "1.21.0"
	SHA256  = "ba158d746e5144c9bf9b25ba1127750dff5b007990ad66aac741850af7e8a901"
	Asset   = "opentelemetry-dotnet-instrumentation-windows.zip"
)

// ErrNotIncluded — this agent was built without the package.
var ErrNotIncluded = errors.New("this build of coremetry-agent has no .NET instrumentation package")

// Included — was this agent built with the package?
func Included() bool { return len(archive) > 0 }

// Package is the instrumentation below one install folder.
type Package struct {
	install string
	zip     []byte
	sum     string // of zip, hex
	mu      sync.Mutex
	libs    map[string]map[string]netasm.Name // by framework folder, see Libs
	cores   map[string][]core                 // of libs, by framework folder
	// system is what only Windows can do.
	system system
}

// system — the Windows part, replaced in tests.
type system struct {
	// trusted fails when somebody other than an administrator could change
	// path, a file or a folder: IIS would load what they put there.
	trusted func(path string) error
	// protect gives dir its permissions: administrators own and write it,
	// users read.
	protect func(dir string) error
	// own makes the administrators the owner of path.
	own func(path string) error
	// register puts the assemblies into the global assembly cache.
	register func(ctx context.Context, home string, dlls []string) error
	// unregister takes them out again.
	unregister func(ctx context.Context, home string, dlls []string) error
	// lock keeps every other agent process, and the other engine of this one,
	// from unpacking below dir at the same time.
	lock func(ctx context.Context, dir string) (unlock func(), err error)
	// cached — where the cache keeps an assembly.
	cached func(n netasm.Name) (string, error)

	// For the command "gac" (gac.go).

	windir func() (string, error)
	admin  func() (bool, error)
	// fileVersion of a file, "" = it has none.
	fileVersion func(path string) string
	// processes of .NET Framework, and the programs that could not be read.
	processes func(ctx context.Context) ([]process, []string, error)
	// references — who keeps each assembly in the cache.
	references func(ctx context.Context, of []Place) ([][]string, error)
}

// New — installDir is the folder of the installed agent. Nothing is touched.
func New(installDir string) *Package {
	return &Package{install: installDir, zip: archive, sum: SHA256, system: windowsSystem()}
}

// Root holds one folder per version.
func (p *Package) Root() string { return filepath.Join(p.install, "dotnet") }

// Home is the folder of this version, "" when it is not included.
func (p *Package) Home() string {
	if len(p.zip) == 0 {
		return ""
	}
	return filepath.Join(p.Root(), Version)
}

const (
	doneFile = ".coremetry-complete" // holds the sha256 of the archive
	gacFile  = ".coremetry-gac-"     // + the framework folder that was registered
	gacList  = ".coremetry-gac.txt"  // for the PowerShell script, while it runs
)

// Ensure unpacks and registers the package; what is done already is not done
// again. netRelease is the "Release" value of .NET Framework 4.
func (p *Package) Ensure(ctx context.Context, netRelease uint32) error {
	if len(p.zip) == 0 {
		return ErrNotIncluded
	}
	fx, err := framework(netRelease)
	if err != nil {
		return err
	}
	if err := p.Unpack(ctx); err != nil {
		return err
	}
	mark := filepath.Join(p.Home(), gacFile+fx)
	if is(mark, p.sum) {
		return nil
	}
	dlls, err := assemblies(p.Home(), fx)
	if err != nil {
		return err
	}
	if err := p.system.register(ctx, p.Home(), dlls); err != nil {
		return fmt.Errorf("global assembly cache: %w", err)
	}
	return os.WriteFile(mark, []byte(p.sum), 0o644)
}

// Unpack is Ensure without the global assembly cache: what a Windows service
// gets. The cache matters to every .NET Framework application of the server,
// and measured on IIS the instrumentation works without it
// (docs/agent/iis-tracing-plan.md): it then loads from its own folder.
func (p *Package) Unpack(ctx context.Context) error {
	if len(p.zip) == 0 {
		return ErrNotIncluded
	}
	if err := p.system.trusted(p.install); err != nil {
		return err
	}
	unlock, err := p.system.lock(ctx, p.install)
	if err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	defer unlock()
	if err := p.unpack(ctx); err != nil {
		return fmt.Errorf("unpack: %w", err)
	}
	return nil
}

// There is the cheap question between two Unpacks: has the package of this
// version been taken away?
func (p *Package) There() bool {
	if len(p.zip) == 0 || !is(filepath.Join(p.Home(), doneFile), p.sum) {
		return false
	}
	for _, f := range []string{"win-x64", "win-x86"} {
		if _, err := os.Stat(filepath.Join(p.Home(), f, "OpenTelemetry.AutoInstrumentation.Native.dll")); err != nil {
			return false
		}
	}
	return true
}

func is(file, content string) bool {
	b, err := os.ReadFile(file)
	return err == nil && string(b) == content
}

// framework — the upstream choice of netfx\<folder>.
func framework(release uint32) (string, error) {
	switch {
	case release >= 461808:
		return "net472", nil // 4.7.2 and everything later
	case release >= 461308:
		return "net471", nil
	case release >= 460798:
		return "net47", nil
	case release >= 394802:
		return "net462", nil
	}
	return "", fmt.Errorf(".NET Framework 4.6.2 or later is needed (Release %d)", release)
}

var linkRE = regexp.MustCompile(`^net4[0-9]{1,2}$`)

// shadows — would this assembly, once in the global assembly cache, stand in
// for another version of itself? The cache comes before the bin folder of
// every application of the server, chosen for tracing or not. Measured on a
// real IIS: an application with its own OpenTelemetry 1.3 to 1.15 answers every
// call with 500 after its next restart. The instrumentation finds these in its
// own folder when they are not in the cache.
func shadows(dll string) bool {
	n, err := nameOf(dll)
	return err == nil && netasm.OpenTelemetryCore(n)
}

func nameOf(file string) (netasm.Name, error) {
	f, err := os.Open(file)
	if err != nil {
		return netasm.Name{}, err
	}
	defer func() { _ = f.Close() }()
	return netasm.Read(f)
}

// Shadowing lists the assemblies of ours that an earlier agent put into the
// global assembly cache although they are in the way of others (shadows). Only
// files that are ours byte for byte count: another product may have put its
// OpenTelemetry there. It is cheap when there is none.
func (p *Package) Shadowing() ([]string, error) {
	dlls, err := filepath.Glob(filepath.Join(p.Root(), "*", "netfx", "OpenTelemetry*.dll"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, dll := range dlls {
		n, err := nameOf(dll)
		if err != nil || !netasm.OpenTelemetryCore(n) {
			continue
		}
		there, err := p.system.cached(n)
		if err != nil {
			return nil, err
		}
		was, err := os.ReadFile(there)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if is, err := os.ReadFile(dll); err != nil {
			return nil, err
		} else if bytes.Equal(is, was) {
			out = append(out, dll)
		}
	}
	return out, nil
}

// StopShadowing takes them out of the cache. Whoever has them loaded keeps
// them; a process that starts later finds its own.
func (p *Package) StopShadowing(ctx context.Context) error {
	dlls, err := p.Shadowing()
	if err != nil || len(dlls) == 0 {
		return err
	}
	if err := p.system.trusted(p.Root()); err != nil {
		return err
	}
	return p.system.unregister(ctx, p.Root(), dlls)
}

// core — an OpenTelemetry core library of the package and its content.
type core struct {
	name netasm.Name
	sum  [sha256.Size]byte
}

// Occupied names a file in the global assembly cache that .NET would load in
// the place of one of our OpenTelemetry core libraries: put there by another
// product or by hand, and not the same build as ours. "" = none. All releases
// say Version=1.0.0.0 and the cache comes first, so the instrumentation would
// miss what its own build has (TypeLoadException) and the application would
// answer every call with an error. Nothing is changed: another application may
// need the copy.
func (p *Package) Occupied(netRelease uint32) (string, error) {
	if _, err := p.Libs(netRelease); err != nil {
		return "", err
	}
	fx, err := framework(netRelease)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	cores := p.cores[fx]
	p.mu.Unlock()
	for _, c := range cores {
		there, err := p.system.cached(c.name)
		if err != nil {
			return "", err
		}
		b, err := os.ReadFile(there)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if sha256.Sum256(b) != c.sum {
			return there, nil
		}
	}
	return "", nil
}

// Libs — what an application that is traced finds in this package: the
// assemblies by lower-case name. Read from the archive, so it works before
// anything is unpacked.
func (p *Package) Libs(netRelease uint32) (map[string]netasm.Name, error) {
	if len(p.zip) == 0 {
		return nil, ErrNotIncluded
	}
	fx, err := framework(netRelease)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.libs[fx]; l != nil {
		return l, nil
	}
	if err := p.verify(); err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(p.zip), int64(len(p.zip)))
	if err != nil {
		return nil, err
	}
	files, err := plan(z)
	if err != nil {
		return nil, err
	}
	at := map[string]*zip.File{}
	for _, f := range files {
		at[f.Name] = f
	}
	out := map[string]netasm.Name{}
	var cores []core
	for _, f := range files {
		if dir := path.Dir(f.Name); dir != "netfx" && dir != "netfx/"+fx {
			continue
		}
		if name, link := strings.CutSuffix(f.Name, ".link"); link {
			b, err := content(f)
			if err != nil {
				return nil, err
			}
			to := "netfx/" + strings.TrimSpace(string(b)) + "/" + path.Base(name)
			if f = at[to]; f == nil {
				return nil, fmt.Errorf("%s: no %s", name, to)
			}
		}
		if !strings.HasSuffix(f.Name, ".dll") {
			continue
		}
		b, err := content(f)
		if err != nil {
			return nil, err
		}
		n, err := netasm.Read(bytes.NewReader(b))
		if errors.Is(err, netasm.ErrNotNet) {
			continue // native
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		out[strings.ToLower(n.Name)] = n
		if netasm.OpenTelemetryCore(n) {
			cores = append(cores, core{n, sha256.Sum256(b)})
		}
	}
	if p.libs == nil {
		p.libs, p.cores = map[string]map[string]netasm.Name{}, map[string][]core{}
	}
	p.libs[fx], p.cores[fx] = out, cores
	return out, nil
}

func content(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
}

// assemblies lists what goes into the global assembly cache: netfx\*.dll,
// netfx\<fx>\*.dll, and for every netfx\<fx>\X.dll.link the X.dll of the
// folder the link names. What shadows others stays out.
func assemblies(home, fx string) ([]string, error) {
	var out []string
	netfx := filepath.Join(home, "netfx")
	for _, dir := range []string{netfx, filepath.Join(netfx, fx)} {
		es, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			name := e.Name()
			switch {
			case e.IsDir() || strings.HasPrefix(name, "grpc_csharp_ext."): // native, upstream skips it too
			case strings.HasSuffix(name, ".dll"):
				out = append(out, filepath.Join(dir, name))
			case strings.HasSuffix(name, ".dll.link"):
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					return nil, err
				}
				to := strings.TrimSpace(string(b))
				if !linkRE.MatchString(to) {
					return nil, fmt.Errorf("%s: bad link %q", name, to)
				}
				dll := filepath.Join(netfx, to, strings.TrimSuffix(name, ".link"))
				if _, err := os.Stat(dll); err != nil {
					return nil, err
				}
				out = append(out, dll)
			}
		}
	}
	if out = slices.DeleteFunc(out, shadows); len(out) == 0 {
		return nil, errors.New("no assembly in the package")
	}
	return out, nil
}

// Limits of what is unpacked; 1.21.0 has 367 entries and 64 MB.
const (
	maxFiles = 5000
	maxBytes = 512 << 20
)

// checked — the archive in this binary is the pinned one. Asked once.
var checked = struct {
	sync.Mutex
	ok map[*byte]bool
}{ok: map[*byte]bool{}}

func (p *Package) verify() error {
	checked.Lock()
	defer checked.Unlock()
	if checked.ok[&p.zip[0]] {
		return nil
	}
	if sum := sha256.Sum256(p.zip); hex.EncodeToString(sum[:]) != p.sum {
		return fmt.Errorf("the archive in this build is not %s %s", Asset, Version)
	}
	checked.ok[&p.zip[0]] = true
	return nil
}

// unpack puts the version folder in place in one step: a half-written one is
// never used. A folder that is complete stays; one that is not is replaced.
func (p *Package) unpack(ctx context.Context) error {
	if err := p.verify(); err != nil {
		return err
	}
	z, err := zip.NewReader(bytes.NewReader(p.zip), int64(len(p.zip)))
	if err != nil {
		return err
	}
	files, err := plan(z)
	if err != nil {
		return err
	}
	home := p.Home()
	if p.system.trusted(p.Root()) == nil && is(filepath.Join(home, doneFile), p.sum) && p.whole(home, files) == nil {
		return nil
	}
	if err := os.MkdirAll(p.Root(), 0o755); err != nil {
		return err
	}
	if err := p.system.protect(p.Root()); err != nil {
		return err
	}
	fresh, old := home+".new", home+".old"
	if err := errors.Join(os.RemoveAll(fresh), os.RemoveAll(old)); err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(fresh) }()
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := extract(fresh, f); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	if err := writeSynced(filepath.Join(fresh, doneFile), strings.NewReader(p.sum)); err != nil {
		return err
	}
	// Whom a new file belongs to depends on a policy of the server.
	if err := filepath.WalkDir(fresh, func(at string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return p.system.own(at)
	}); err != nil {
		return err
	}
	if _, err := os.Stat(home); err == nil {
		if err := os.Rename(home, old); err != nil { // in use: nothing changes
			return fmt.Errorf("%s is damaged and cannot be replaced: %w", home, err)
		}
		defer func() { _ = os.RemoveAll(old) }()
	}
	return os.Rename(fresh, home)
}

// plan checks every entry of the archive and returns the files.
func plan(z *zip.Reader) ([]*zip.File, error) {
	if len(z.File) > maxFiles {
		return nil, fmt.Errorf("%d entries", len(z.File))
	}
	var out []*zip.File
	var total uint64
	for _, f := range z.File {
		if err := safeName(f.Name); err != nil {
			return nil, err
		}
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("%q is not a regular file", f.Name)
		}
		if total += f.UncompressedSize64; total > maxBytes || f.UncompressedSize64 > maxBytes {
			return nil, errors.New("too large")
		}
		out = append(out, f)
	}
	return out, nil
}

// safeName — a relative path that stays below the folder, on Windows too.
func safeName(name string) error {
	clean := strings.TrimSuffix(name, "/")
	if clean == "" || strings.ContainsAny(clean, `\:`) || path.IsAbs(clean) || path.Clean(clean) != clean || !filepath.IsLocal(filepath.FromSlash(clean)) {
		return fmt.Errorf("bad path %q in the archive", name)
	}
	return nil
}

// whole — is home what unpack makes of files: every file with its content,
// nothing else (assemblies takes what lies there), and nothing that somebody
// other than an administrator could change? The folder may be older than the
// agent, so a marker and a size prove nothing.
func (p *Package) whole(home string, files []*zip.File) error {
	want := map[string]*zip.File{}
	dirs := map[string]bool{".": true}
	for _, f := range files {
		want[f.Name] = f
		for d := path.Dir(f.Name); !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	err := filepath.WalkDir(home, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(home, at)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		f := want[name]
		switch {
		case e.IsDir() && dirs[name]:
		case e.Type().IsRegular() && (name == doneFile || name == gacList || strings.HasPrefix(name, gacFile)):
			return nil // says at most that something is done already
		case e.Type().IsRegular() && f != nil:
			delete(want, name)
			if err := same(at, f); err != nil {
				return err
			}
		default: // a link too
			return fmt.Errorf("%s does not belong there", at)
		}
		return p.system.trusted(at)
	})
	if err == nil && len(want) > 0 {
		err = fmt.Errorf("%d files are missing", len(want))
	}
	return err
}

func same(file string, f *zip.File) error {
	st, err := os.Stat(file)
	if err != nil {
		return err
	}
	if uint64(st.Size()) != f.UncompressedSize64 {
		return fmt.Errorf("%s has another size", file)
	}
	is, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	was, err := content(f)
	if err != nil {
		return err
	}
	if !bytes.Equal(is, was) {
		return fmt.Errorf("%s has another content", file)
	}
	return nil
}

func extract(dir string, f *zip.File) error {
	if strings.Contains(f.Name, "..") { // plan checked the name already; nothing in the package has it
		return fmt.Errorf("bad path %q in the archive", f.Name)
	}
	to := filepath.Join(dir, filepath.FromSlash(f.Name))
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	return writeSynced(to, io.LimitReader(r, int64(f.UncompressedSize64)+1)) // the reader checks size and CRC
}

func writeSynced(to string, r io.Reader) error {
	w, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return errors.Join(err, w.Sync(), w.Close())
}
