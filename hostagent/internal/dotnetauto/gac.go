package dotnetauto

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/netasm"
)

// The command "coremetry-agent gac": the OpenTelemetry assemblies in the
// global assembly caches of the server, taking out those that are not ours and
// stand in the way of tracing (Occupied), and putting them back. Only a person
// at the server does this: the agent service never calls Save, TakeOut or
// PutBack (TestOnlyTheCommandTakesOut).

// Place is where a cache keeps an assembly. It comes from the names of
// folders or from a backup, so a path is only made of it after valid.
type Place struct {
	Cache   string `json:"cache"` // "v4", or "v2" for .NET Framework 2.0 to 3.5
	Kind    string `json:"kind"`  // GAC_MSIL, GAC_64, GAC_32, GAC
	Name    string `json:"name"`
	Version string `json:"version"`
	Culture string `json:"culture,omitempty"`
	Token   string `json:"token"`
}

// caches — the folder of each below that of Windows.
var caches = map[string]string{"v4": filepath.Join("Microsoft.NET", "assembly"), "v2": "assembly"}

// kinds — and the processor an assembly in it is for, "" = the cache does not say.
var kinds = map[string]string{"GAC_MSIL": "MSIL", "GAC_64": "AMD64", "GAC_32": "x86", "GAC": ""}

var (
	nameRE    = regexp.MustCompile(`^(?i:OpenTelemetry)(\.[A-Za-z0-9_-]+)*$`)
	cultureRE = regexp.MustCompile(`^[A-Za-z0-9-]*$`)
	folderRE  = regexp.MustCompile(`^(v4\.0_)?([0-9.]+)_([A-Za-z0-9-]*)_([0-9a-fA-F]{16})$`)
	tokenRE   = regexp.MustCompile(`^[0-9a-f]{16}$`)
	idRE      = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}(-[2-9])?$`)
)

func (a Place) valid() bool {
	v, err := netasm.ParseVersion(a.Version)
	_, kind := kinds[a.Kind]
	return caches[a.Cache] != "" && kind && nameRE.MatchString(a.Name) && err == nil && v.String() == a.Version &&
		cultureRE.MatchString(a.Culture) && tokenRE.MatchString(a.Token)
}

// folder of the assembly, below that of its cache.
func (a Place) folder() string {
	v := a.Version + "_" + a.Culture + "_" + a.Token
	if a.Cache == "v4" {
		v = "v4.0_" + v
	}
	return filepath.Join(a.Kind, a.Name, v)
}

func (a Place) in(windir string) string {
	return filepath.Join(windir, caches[a.Cache], a.folder(), a.Name+".dll")
}

// saved — the file in a backup.
func (a Place) saved(dir string) string {
	return filepath.Join(dir, a.Cache, a.folder(), a.Name+".dll")
}

// identity — how .NET asks for it. The cache takes out by this, so whatever
// has the same goes together, in every kind of folder.
func (a Place) identity() string {
	culture := a.Culture
	if culture == "" {
		culture = "neutral"
	}
	return fmt.Sprintf("%s, Version=%s, Culture=%s, PublicKeyToken=%s", a.Name, a.Version, culture, a.Token)
}

// is — does the file say of itself what the folder says?
func (a Place) is(n netasm.Name) bool {
	return strings.EqualFold(n.Name, a.Name) && n.Version.String() == a.Version && n.Token == a.Token
}

// Copy is an OpenTelemetry assembly in a global assembly cache.
type Copy struct {
	Place
	Path        string
	FileVersion string // of the file: Version is 1.0.0.0 in every release
	Modified    time.Time
	Ours        bool
	Keep        string   // why it is not taken out, "" = it can be
	Refs        []string // who keeps it there, as far as the cache knows
	Users       []User   // processes that have it loaded now
	sum         string
}

// Identity as .NET writes it.
func (c Copy) Identity() string { return c.identity() }

// For which .NET Framework and which processes.
func (c Copy) For() string {
	fx := ".NET Framework 4"
	if c.Cache == "v2" {
		fx = ".NET Framework 2.0-3.5"
	}
	switch c.Kind {
	case "GAC_64":
		return fx + ", 64 bit"
	case "GAC_32":
		return fx + ", 32 bit"
	}
	return fx + ", 32 ve 64 bit"
}

// User is who runs with a copy.
type User struct {
	Pool    string // of IIS
	Service string // of Windows
	Exe     string // neither: a program
	PID     uint32
	Traced  bool // with our instrumentation
}

// process — a running .NET Framework program.
type process struct {
	pool     string
	services []string
	exe      string
	pid      uint32
	files    []string // the OpenTelemetry files in its memory
}

// Cache is what "gac" shows.
type Cache struct {
	Copies []Copy
	// RefErr, UserErr — it is not known who put the copies there, or who uses them.
	RefErr, UserErr error
	Unread          []string // programs whose memory could not be read
	Outside         []Outside
	Framework       []string // copies in the folder of .NET Framework itself
}

// Outside — a process runs with an OpenTelemetry from another place.
type Outside struct {
	User
	Path string
}

// Removable are the ones "gac -remove" takes out.
func (c *Cache) Removable() []Copy {
	return slices.DeleteFunc(slices.Clone(c.Copies), func(x Copy) bool { return x.Keep != "" })
}

// Cache looks at the server and changes nothing.
func (p *Package) Cache(ctx context.Context) (*Cache, error) {
	windir, err := p.system.windir()
	if err != nil {
		return nil, err
	}
	out := &Cache{}
	if out.Copies, err = p.copies(windir); err != nil {
		return nil, err
	}
	if err := p.references(ctx, out); err != nil {
		out.RefErr = err
	}
	together(out.Copies)
	procs, unread, err := p.system.processes(ctx)
	if err != nil {
		out.UserErr = err
	}
	out.Unread = unread
	out.users(procs, p.Root())
	for _, fx := range []string{"Framework", "Framework64"} {
		at, err := filepath.Glob(filepath.Join(windir, "Microsoft.NET", fx, "v*", "OpenTelemetry*.dll"))
		if err != nil {
			return nil, err
		}
		out.Framework = append(out.Framework, at...)
	}
	return out, ctx.Err()
}

// copies in the caches, without who uses them.
func (p *Package) copies(windir string) ([]Copy, error) {
	ours, err := p.ours()
	if err != nil {
		return nil, fmt.Errorf("the agent's own package: %w", err)
	}
	var out []Copy
	for _, cache := range []string{"v4", "v2"} {
		for _, kind := range []string{"GAC_MSIL", "GAC_64", "GAC_32", "GAC"} {
			root := filepath.Join(windir, caches[cache], kind)
			names, err := subfolders(root)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				if !nameRE.MatchString(name) {
					continue
				}
				versions, err := subfolders(filepath.Join(root, name))
				if err != nil {
					return nil, err
				}
				for _, v := range versions {
					m := folderRE.FindStringSubmatch(v)
					if m == nil || (m[1] != "") != (cache == "v4") {
						continue
					}
					a := Place{cache, kind, name, m[2], m[3], strings.ToLower(m[4])}
					if !a.valid() {
						continue
					}
					c := Copy{Place: a, Path: a.in(windir)}
					if err := p.read(&c, ours); errors.Is(err, fs.ErrNotExist) {
						continue // taken out, its folder stays for a while
					} else if err != nil {
						c.Keep = "dosya okunamadı: " + err.Error()
					}
					out = append(out, c)
				}
			}
		}
	}
	return out, nil
}

func (p *Package) read(c *Copy, ours map[string]bool) error {
	st, err := os.Lstat(c.Path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	b, err := os.ReadFile(c.Path)
	if err != nil {
		return err
	}
	c.Modified, c.sum, c.FileVersion = st.ModTime(), sum(b), p.system.fileVersion(c.Path)
	if c.Ours = ours[c.sum]; c.Ours {
		c.Keep = "ajanın kendi kaydı"
		return nil
	}
	n, err := netasm.Read(bytes.NewReader(b))
	switch {
	case err != nil:
		return err
	case !c.is(n):
		c.Keep = "klasörün adı dosyanın kimliğiyle uyuşmuyor"
	case !netasm.OpenTelemetryCore(n):
		c.Keep = "izlemeye engel değil"
	}
	return nil
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func subfolders(dir string) ([]string, error) {
	es, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, err
}

// ours — the sums of the OpenTelemetry assemblies an agent puts, or put, into
// the cache: those in this program and those of every version unpacked here.
func (p *Package) ours() (map[string]bool, error) {
	out := map[string]bool{}
	is := func(name string) bool {
		base := strings.ToLower(filepath.Base(name))
		return strings.HasPrefix(base, "opentelemetry") && strings.HasSuffix(base, ".dll")
	}
	if len(p.zip) > 0 {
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
		for _, f := range files {
			if !strings.HasPrefix(f.Name, "netfx/") || !is(f.Name) {
				continue
			}
			b, err := content(f)
			if err != nil {
				return nil, err
			}
			out[sum(b)] = true
		}
	}
	err := filepath.WalkDir(p.Root(), func(at string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && at == p.Root() {
			return nil
		}
		if err != nil || !e.Type().IsRegular() || !is(at) {
			return err
		}
		b, err := os.ReadFile(at)
		out[sum(b)] = true
		return err
	})
	return out, err
}

// references fills in who keeps the copies that could be taken out. The cache
// does not give up one that an installer still counts on.
func (p *Package) references(ctx context.Context, c *Cache) error {
	var at []int
	var ask []Place
	for i, x := range c.Copies {
		if x.Keep == "" {
			at, ask = append(at, i), append(ask, x.Place)
		}
	}
	if len(ask) == 0 {
		return nil
	}
	refs, err := p.system.references(ctx, ask)
	if err != nil {
		return err
	}
	if len(refs) != len(ask) {
		return errors.New("unexpected answer")
	}
	for n, i := range at {
		if x := &c.Copies[i]; len(refs[n]) > 0 {
			x.Refs = refs[n]
			x.Keep = "başka bir ürün kurmuş; o ürünü kaldırın ya da güncelleyin"
		}
	}
	return nil
}

// together — one that must stay keeps the others of the same identity.
func together(copies []Copy) {
	stay := map[string]bool{}
	for _, c := range copies {
		if c.Keep != "" {
			stay[strings.ToLower(c.identity())] = true
		}
	}
	for i := range copies {
		if c := &copies[i]; c.Keep == "" && stay[strings.ToLower(c.identity())] {
			c.Keep = "aynı kimlikli bir başka kopya kaldırılamıyor, GAC ikisini birlikte siler"
		}
	}
}

// users — which process has which copy, or one from elsewhere. root is the
// folder of our package.
func (c *Cache) users(procs []process, root string) {
	below := func(at, dir string) bool {
		return strings.HasPrefix(slashed(at), strings.TrimSuffix(slashed(dir), "/")+"/")
	}
	for _, p := range procs {
		traced := slices.ContainsFunc(p.files, func(f string) bool { return below(f, root) })
		var who []User
		switch {
		case p.pool != "":
			who = []User{{Pool: p.pool, PID: p.pid, Traced: traced}}
		case len(p.services) > 0:
			for _, s := range p.services {
				who = append(who, User{Service: s, PID: p.pid, Traced: traced})
			}
		default:
			who = []User{{Exe: p.exe, PID: p.pid, Traced: traced}}
		}
		outside := ""
		for _, f := range p.files {
			known := below(f, root) || strings.Contains(slashed(f), "/nativeimages_v")
			for i := range c.Copies {
				if x := &c.Copies[i]; slashed(x.Path) == slashed(f) || compiled(f, x.Place) {
					x.Users, known = append(x.Users, who...), true
				}
			}
			if !known && outside == "" {
				outside = f
			}
		}
		if outside != "" {
			c.Outside = append(c.Outside, Outside{who[0], outside})
		}
	}
}

func slashed(path string) string { return strings.ToLower(strings.ReplaceAll(path, `\`, "/")) }

// compiled — is f the native code .NET keeps of an assembly in the cache
// (ngen)? A process that has it may not have the assembly itself.
func compiled(f string, a Place) bool {
	return a.Cache == "v4" && strings.Contains(slashed(f), "/nativeimages_v4") && strings.Contains(slashed(f), "/"+strings.ToLower(a.Name)+"/")
}

// Backup is a set of copies that were taken out, or were about to be.
type Backup struct {
	ID      string    `json:"id"`
	Created time.Time `json:"created"`
	Files   []Saved   `json:"files"`
	dir     string
}

// Saved is one file of a backup.
type Saved struct {
	Place
	SHA256      string `json:"sha256"`
	FileVersion string `json:"file_version,omitempty"`
}

// Identity as .NET writes it.
func (s Saved) Identity() string { return s.identity() }

// Result of one file; Err nil = done.
type Result struct {
	Path string // in the cache
	// Already — nothing had to be done.
	Already bool
	Err     error
}

const (
	backupList = "backup.json" // written last: a folder without it is no backup
	backupMax  = 1 << 20
)

// BackupRoot lies in the install folder, where only administrators can write:
// what is put back runs in every .NET application of the server.
func (p *Package) BackupRoot() string { return filepath.Join(p.install, "gac-backup") }

// mayChange — the two things without which nothing is changed.
func (p *Package) mayChange() error {
	if admin, err := p.system.admin(); err != nil {
		return err
	} else if !admin {
		return ErrNoAdmin
	}
	return p.system.trusted(p.install)
}

// ErrNoAdmin — the prompt is not elevated.
var ErrNoAdmin = errors.New("yönetici hakkı gerekiyor: komut penceresini \"Yönetici olarak çalıştır\" ile açın")

// Save copies them into a new backup and reads everything back. After an error
// there is no backup.
func (p *Package) Save(ctx context.Context, copies []Copy, now time.Time) (b *Backup, err error) {
	if len(copies) == 0 {
		return nil, errors.New("nothing to save")
	}
	if err := p.mayChange(); err != nil {
		return nil, err
	}
	windir, err := p.system.windir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.BackupRoot(), 0o755); err != nil {
		return nil, err
	}
	if err := p.system.protect(p.BackupRoot()); err != nil {
		return nil, err
	}
	id := now.Format("20060102-150405")
	b = &Backup{ID: id, Created: now}
	for n := 2; ; n++ {
		b.dir = filepath.Join(p.BackupRoot(), b.ID)
		if err = os.Mkdir(b.dir, 0o755); err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) || n > 9 {
			return nil, err
		}
		b.ID = fmt.Sprintf("%s-%d", id, n)
	}
	dir := b.dir
	defer func() {
		if err != nil {
			b, err = nil, errors.Join(err, os.RemoveAll(dir))
		}
	}()
	for _, c := range copies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if c.Keep != "" || !c.valid() || c.Path != c.in(windir) {
			return nil, fmt.Errorf("%s: %s", c.Path, "kaldırılacaklar arasında olamaz")
		}
		raw, err := os.ReadFile(c.Path)
		if err != nil {
			return nil, err
		}
		if sum(raw) != c.sum {
			return nil, fmt.Errorf("%s bu sırada değişti", c.Path)
		}
		to := c.saved(dir)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return nil, err
		}
		if err := writeSynced(to, bytes.NewReader(raw)); err != nil {
			return nil, err
		}
		b.Files = append(b.Files, Saved{c.Place, c.sum, c.FileVersion})
	}
	list, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeSynced(filepath.Join(dir, backupList), bytes.NewReader(list)); err != nil {
		return nil, err
	}
	if err := filepath.WalkDir(dir, func(at string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return p.system.own(at)
	}); err != nil {
		return nil, err
	}
	// From the disk, as PutBack will read it.
	if b, err = p.backup(b.ID); err != nil {
		return nil, err
	}
	return b, p.check(b)
}

// Discard deletes a backup nothing was taken out after.
func (p *Package) Discard(b *Backup) error {
	if !idRE.MatchString(b.ID) {
		return errors.New("bad name")
	}
	return os.RemoveAll(filepath.Join(p.BackupRoot(), b.ID))
}

// Backups, the newest first; bad ones are named, not returned.
func (p *Package) Backups() (out []*Backup, bad []string, err error) {
	names, err := subfolders(p.BackupRoot())
	if err != nil {
		return nil, nil, err
	}
	for _, n := range slices.Backward(names) {
		if b, err := p.backup(n); err != nil {
			bad = append(bad, n+": "+err.Error())
		} else {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(a, b *Backup) int { return b.Created.Compare(a.Created) })
	return out, bad, nil
}

// backup reads the list of one.
func (p *Package) backup(id string) (*Backup, error) {
	if !idRE.MatchString(id) {
		return nil, errors.New("yedek adı değil")
	}
	dir := filepath.Join(p.BackupRoot(), id)
	file := filepath.Join(dir, backupList)
	st, err := os.Stat(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("yarım kalmış, " + backupList + " yok")
	}
	if err != nil {
		return nil, err
	}
	if st.Size() > backupMax {
		return nil, fmt.Errorf("%s is too large", file)
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	b := &Backup{}
	if err := json.Unmarshal(raw, b); err != nil {
		return nil, fmt.Errorf("%s: %w", backupList, err)
	}
	if b.ID != id || len(b.Files) == 0 {
		return nil, errors.New(backupList + " bu yedeğin değil ya da boş")
	}
	b.dir = dir
	for _, f := range b.Files {
		if !f.valid() {
			return nil, fmt.Errorf("%s: geçersiz kayıt %q", backupList, f.identity())
		}
	}
	return b, nil
}

// check — is every file of the backup the one that was saved, an OpenTelemetry
// core library, and out of the reach of everybody but administrators?
func (p *Package) check(b *Backup) error {
	for _, at := range []string{p.BackupRoot(), b.dir, filepath.Join(b.dir, backupList)} {
		if err := p.system.trusted(at); err != nil {
			return err
		}
	}
	for _, f := range b.Files {
		at := f.saved(b.dir)
		if err := p.system.trusted(at); err != nil {
			return err
		}
		raw, err := os.ReadFile(at)
		if err != nil {
			return fmt.Errorf("yedek eksik: %w", err)
		}
		if sum(raw) != f.SHA256 {
			return fmt.Errorf("yedek bozuk: %s kaydedilen dosya değil", at)
		}
		n, err := netasm.Read(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("yedek bozuk: %s: %w", at, err)
		}
		if !f.is(n) || !netasm.OpenTelemetryCore(n) {
			return fmt.Errorf("yedek bozuk: %s başka bir kitaplık", at)
		}
	}
	return nil
}

// state of the place a file of the backup has in the cache.
type state int

const (
	absent  state = iota
	present       // the very file
	other
)

func at(path, want string) (state, error) {
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return absent, nil
	case err != nil:
		return other, err
	case sum(b) == want:
		return present, nil
	}
	return other, nil
}

// InPlace — how many of its files are in the cache.
func (p *Package) InPlace(b *Backup) int {
	windir, err := p.system.windir()
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range b.Files {
		if s, err := at(f.in(windir), f.SHA256); err == nil && s == present {
			n++
		}
	}
	return n
}

// TakeOut takes the files of the backup out of the cache. An error means that
// nothing was tried; what became of each file is in the results.
func (p *Package) TakeOut(ctx context.Context, b *Backup) ([]Result, error) {
	return p.move(ctx, b, absent, p.system.unregister)
}

// PutBack puts them into the cache again. A file that somebody has put there
// since stays.
func (p *Package) PutBack(ctx context.Context, b *Backup) ([]Result, error) {
	return p.move(ctx, b, present, p.system.register)
}

func (p *Package) move(ctx context.Context, b *Backup, want state, do func(context.Context, string, []string) error) ([]Result, error) {
	if err := p.mayChange(); err != nil {
		return nil, err
	}
	windir, err := p.system.windir()
	if err != nil {
		return nil, err
	}
	unlock, err := p.system.lock(ctx, p.install)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	defer unlock()
	if err := p.check(b); err != nil {
		return nil, err
	}
	out := make([]Result, len(b.Files))
	var todo []string
	for i, f := range b.Files {
		out[i].Path = f.in(windir)
		s, err := at(out[i].Path, f.SHA256)
		switch {
		case err != nil:
			return nil, err
		case s == want:
			out[i].Already = true
		case s == other && want == absent:
			return nil, fmt.Errorf("%s yedekten sonra değişti", out[i].Path)
		case s == other:
			out[i].Err = errors.New("yerinde başka bir kopya var, ona dokunulmadı")
		default:
			// The cache reads the identity from the file in the backup, which
			// was just checked: the one in the cache is gone afterwards.
			todo = append(todo, f.saved(b.dir))
		}
	}
	if len(todo) == 0 {
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	said := do(ctx, b.dir, todo)
	for i, f := range b.Files {
		if out[i].Already || out[i].Err != nil {
			continue
		}
		s, err := at(out[i].Path, f.SHA256)
		if err == nil && s == want {
			continue // whatever was said about the others
		}
		text := "GAC'tan silinmedi"
		if want == present {
			text = "GAC'a konamadı"
		}
		out[i].Err = errors.Join(errors.New(text), err, said)
	}
	return out, nil
}
