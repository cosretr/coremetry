package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/hostagent/internal/dotnetauto"
)

// fakeGAC — a cache with one copy that can be taken out.
type fakeGAC struct {
	cache   dotnetauto.Cache
	all     []*dotnetauto.Backup
	saveErr error
	res     []dotnetauto.Result
	err     error // of TakeOut and PutBack
	did     []string
}

const gacFile = `C:\Windows\Microsoft.NET\assembly\GAC_MSIL\OpenTelemetry\v4.0_1.0.0.0__7bd6737fe5b67e3c\OpenTelemetry.dll`

func aCopy(name, keep string) dotnetauto.Copy {
	return dotnetauto.Copy{Place: dotnetauto.Place{Cache: "v4", Kind: "GAC_MSIL", Name: name, Version: "1.0.0.0", Token: "7bd6737fe5b67e3c"},
		Path: strings.ReplaceAll(gacFile, "OpenTelemetry", name), FileVersion: "1.4.0.802", Modified: time.Date(2024, 3, 11, 9, 12, 0, 0, time.Local), Keep: keep}
}

func aBackup(id string) *dotnetauto.Backup {
	return &dotnetauto.Backup{ID: id, Files: []dotnetauto.Saved{{Place: aCopy("OpenTelemetry", "").Place, FileVersion: "1.4.0.802"}}}
}

func newGAC() *fakeGAC {
	x := aCopy("OpenTelemetry", "")
	x.Users = []dotnetauto.User{{Pool: "OrdersPool", PID: 1, Traced: true}, {Pool: "OrdersPool", PID: 2, Traced: true}, {Service: "Billing", PID: 3}, {Exe: "tool.exe", PID: 4}}
	own := aCopy("OpenTelemetry.AutoInstrumentation", "ajanın kendi kaydı")
	own.Ours = true
	return &fakeGAC{cache: dotnetauto.Cache{Copies: []dotnetauto.Copy{x, own}}, res: []dotnetauto.Result{{Path: gacFile}}}
}

func (f *fakeGAC) Cache(context.Context) (*dotnetauto.Cache, error) { return &f.cache, nil }
func (f *fakeGAC) Save(_ context.Context, c []dotnetauto.Copy, _ time.Time) (*dotnetauto.Backup, error) {
	if f.saveErr != nil {
		return nil, f.saveErr
	}
	if len(c) != 1 || c[0].Path != gacFile {
		return nil, errors.New("another copy was chosen")
	}
	f.did = append(f.did, "save")
	return aBackup("20261231-101500"), nil
}
func (f *fakeGAC) Discard(*dotnetauto.Backup) error { f.did = append(f.did, "discard"); return nil }
func (f *fakeGAC) Backups() ([]*dotnetauto.Backup, []string, error) {
	return f.all, nil, nil
}
func (f *fakeGAC) InPlace(*dotnetauto.Backup) int { return 0 }
func (f *fakeGAC) BackupRoot() string             { return `D:\Coremetry\Agent\gac-backup` }
func (f *fakeGAC) TakeOut(_ context.Context, b *dotnetauto.Backup) ([]dotnetauto.Result, error) {
	f.did = append(f.did, "out "+b.ID)
	return f.res, f.err
}
func (f *fakeGAC) PutBack(_ context.Context, b *dotnetauto.Backup) ([]dotnetauto.Result, error) {
	f.did = append(f.did, "back "+b.ID)
	return f.res, f.err
}

func (f *fakeGAC) run(t *testing.T, typed string, interactive bool, args ...string) (out, did string, logged int, err error) {
	t.Helper()
	flags, err := parseGAC(args)
	if err != nil {
		t.Fatal(err)
	}
	c, b := newPrompt(typed)
	g := gacCommand{pkg: f, ctx: func() (context.Context, func()) { return context.Background(), func() {} }, now: time.Now,
		interactive: interactive, talk: c, record: func(string) { logged++ }}
	f.did = nil
	err = g.run(flags)
	return b.String(), strings.Join(f.did, ", "), logged, err
}

func TestGACList(t *testing.T) {
	f := newGAC()
	f.all = []*dotnetauto.Backup{aBackup("20261230-090000")}
	f.cache.Outside = []dotnetauto.Outside{{User: dotnetauto.User{Pool: "LegacyPool"}, Path: `D:\apps\legacy\bin\OpenTelemetry.dll`}}
	f.cache.Framework = []string{`C:\Windows\Microsoft.NET\Framework64\v4.0.30319\OpenTelemetry.dll`}
	want := `GAC'ta ajanın koymadığı OpenTelemetry kitaplıkları:

  OpenTelemetry, Version=1.0.0.0, Culture=neutral, PublicKeyToken=7bd6737fe5b67e3c
    Dosya: ` + gacFile + `
    Dosya sürümü: 1.4.0.802, tarih 2024-03-11 09:12, .NET Framework 4, 32 ve 64 bit
    Şu an kullanan: IIS havuzu OrdersPool (izleniyor), servis Billing (izlenmiyor), program tool.exe (4) (izlenmiyor)
    Kuran ürün: GAC'ta kayıt yok
    İzlemeye engel, kaldırılabilir

Ajanın kendi kaydı: 1 kitaplık, bu komut onlara dokunmaz.
Uyarı: IIS havuzu LegacyPool (izlenmiyor) OpenTelemetry'yi başka bir yerden yüklüyor: D:\apps\legacy\bin\OpenTelemetry.dll. Bu komut o dosyaya dokunmaz.
Uyarı: .NET Framework klasöründe bir kopya var: C:\Windows\Microsoft.NET\Framework64\v4.0.30319\OpenTelemetry.dll. Bu komut o dosyaya dokunmaz.

Kaldırmak için: coremetry-agent gac -remove (önce yedek alır, sonra sorar)

Yedekler (geri koymak için: coremetry-agent gac restore):
  20261230-090000  1 dosya, GAC'ta değil
`
	if out, did, _, err := f.run(t, "", false); err != nil || did != "" || out != want {
		t.Errorf("%v %q\n%s", err, did, out)
	}
	// What is not known is not passed off as nothing.
	f.cache.UserErr, f.cache.RefErr, f.cache.Unread = errors.New("no"), errors.New("no"), []string{"guard.exe"}
	if out, _, _, _ := f.run(t, "", false); strings.Count(out, "bilinmiyor") != 3 || !strings.Contains(out, "guard.exe") || strings.Contains(out, "kayıt yok") {
		t.Error(out)
	}
	f.cache = dotnetauto.Cache{}
	if out, _, _, _ := f.run(t, "", false); strings.Contains(out, "-remove") || !strings.Contains(out, "kitaplığı yok") {
		t.Error(out)
	}
}

func TestGACRemove(t *testing.T) {
	const done = "save, out 20261231-101500"
	for name, x := range map[string]struct {
		typed       string
		interactive bool
		yes         bool
		did         string
		fails       bool
	}{
		"yes":                 {"e\n", true, false, done, false},
		"no":                  {"h\n", true, false, "save, discard", false},
		"Enter":               {"\n", true, false, "save, discard", false},
		"no answer":           {"", true, false, "save, discard", true},
		"nobody there":        {"e\n", false, false, "", true},
		"nobody there, -yes":  {"", false, true, done, false},
		"somebody there -yes": {"", true, true, done, false},
	} {
		args := []string{"-remove"}
		if x.yes {
			args = append(args, "-yes")
		}
		out, did, logged, err := newGAC().run(t, x.typed, x.interactive, args...)
		if did != x.did || (err != nil) != x.fails || (logged == 1) != (did == done) {
			t.Errorf("%s: %q %v, %d entries\n%s", name, did, err, logged, out)
		}
	}

	out, _, _, _ := newGAC().run(t, "e\n", true, "-remove")
	for _, want := range []string{gacFile + ": kaldırıldı", "Hiçbir şey yeniden başlatılmadı", "IIS havuzu OrdersPool: IIS Yöneticisi", `Restart-Service "Billing"`,
		"program tool.exe (4): kapatıp açın", "gac restore -backup 20261231-101500", "bekleyen-restart"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("%q is not there once:\n%s", want, out)
		}
	}

	f := newGAC()
	f.saveErr = errors.New("disk full")
	if _, did, _, err := f.run(t, "e\n", true, "-remove"); did != "" || err == nil || !strings.Contains(err.Error(), "hiçbir şey kaldırılmadı") {
		t.Errorf("no backup: %q %v", did, err)
	}
	f = newGAC()
	f.res = append(f.res, dotnetauto.Result{Path: "other", Err: errors.New("GAC'tan silinmedi")})
	if out, _, _, err := f.run(t, "e\n", true, "-remove"); err == nil || !strings.Contains(err.Error(), "2 kitaplıktan 1") || !strings.Contains(err.Error(), "restore -backup") || !strings.Contains(out, "other: GAC'tan silinmedi") {
		t.Errorf("in part: %v\n%s", err, out)
	}
	f = newGAC()
	f.cache.Copies = f.cache.Copies[1:]
	if out, did, _, err := f.run(t, "", true, "-remove"); err != nil || did != "" || !strings.Contains(out, "Kaldırılacak kitaplık yok") {
		t.Errorf("only ours: %q %v\n%s", did, err, out)
	}
}

func TestGACRestore(t *testing.T) {
	two := []*dotnetauto.Backup{aBackup("20261231-101500"), aBackup("20261230-090000")}
	for name, x := range map[string]struct {
		all         []*dotnetauto.Backup
		typed       string
		interactive bool
		args        []string
		did         string
		fails       bool
	}{
		"the only one":        {two[:1], "e\n", true, nil, "back 20261231-101500", false},
		"no":                  {two[:1], "\n", true, nil, "", false},
		"chosen":              {two, "3\n1-2\n2\ne\n", true, nil, "back 20261230-090000", false},
		"named":               {two, "e\n", true, []string{"-backup", "20261230-090000"}, "back 20261230-090000", false},
		"nobody, which one":   {two, "", false, []string{"-yes"}, "", true},
		"nobody, named":       {two, "", false, []string{"-yes", "-backup", "20261230-090000"}, "back 20261230-090000", false},
		"nobody, no -yes":     {two[:1], "e\n", false, nil, "", true},
		"unknown":             {two, "e\n", true, []string{"-backup", "../x"}, "", true},
		"none":                {nil, "e\n", true, nil, "", true},
		"no answer, which":    {two, "", true, nil, "", true},
		"no answer, question": {two[:1], "", true, nil, "", true},
	} {
		f := newGAC()
		f.all = x.all
		out, did, _, err := f.run(t, x.typed, x.interactive, append([]string{"restore"}, x.args...)...)
		if did != x.did || (err != nil) != x.fails {
			t.Errorf("%s: %q %v\n%s", name, did, err, out)
		}
	}
	f := newGAC()
	f.all, f.res = two[:1], []dotnetauto.Result{{Path: gacFile, Err: errors.New("GAC'a konamadı")}}
	if out, _, _, err := f.run(t, "e\n", true, "restore"); err == nil || strings.Contains(out, "doğrulandı") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestGACFlags(t *testing.T) {
	for _, bad := range []string{"remove", "-yes", "-backup x", "restore -remove", "-remove x", "restore x"} {
		if f, err := parseGAC(strings.Fields(bad)); err == nil {
			t.Errorf("%q: %+v", bad, f)
		}
	}
	if f, err := parseGAC([]string{"restore", "-backup", "a", "-yes", "-dir", "d"}); err != nil || f != (gacFlags{restore: true, yes: true, backup: "a", dir: "d"}) {
		t.Errorf("%+v %v", f, err)
	}
	var _ gacPackage = dotnetauto.New("")
	if !bytes.Contains([]byte(gacUsage), []byte("gac restore")) {
		t.Error(gacUsage)
	}
}
