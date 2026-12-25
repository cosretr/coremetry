package tracing

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/cilcenk/coremetry/hostagent/internal/iispool"
)

func TestSharedConfig(t *testing.T) {
	doc := func(attr string) string {
		return "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"UTF-8\"?>\r\n<configuration>\r\n<configSections><section name=\"configurationRedirection\" /></configSections>\r\n<configurationRedirection" + attr + " />\r\n</configuration>"
	}
	for in, want := range map[string]string{
		doc(""):                 "false <nil>",
		doc(` enabled="false"`): "false <nil>",
		doc(` enabled="true" path="\\share\iis"`): "true <nil>",
	} {
		got, err := sharedConfig([]byte(in))
		if fmt.Sprint(got, " ", err) != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	for _, in := range []string{"", "<configuration>", "<other/>", doc(` enabled="maybe"`)} {
		if _, err := sharedConfig([]byte(in)); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
}

func TestPoolOf(t *testing.T) {
	for in, want := range map[string]string{
		`c:\windows\system32\inetsrv\w3wp.exe -ap "Payments Api" -v "v4.0" -l "webengine4.dll" -a \\.\pipe\x`: "Payments Api",
		`w3wp.exe -ap "Şube"`:  "Şube",
		`w3wp.exe -ap ""`:      "",
		`w3wp.exe -ap "broken`: "",
		`w3wp.exe -debug`:      "",
		``:                     "",
	} {
		if got, ok := poolOf(in); got != want && ok || ok != (want != "") {
			t.Errorf("%s: %q %v", in, got, ok)
		}
	}
}

func utf16le(s string, mark bool) []byte {
	var b []byte
	if mark {
		b = []byte{0xff, 0xfe}
	}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

func TestPoolStates(t *testing.T) {
	const x = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\r\n<appcmd>\r\n    <APPPOOL APPPOOL.NAME=\"Payments Api\" PipelineMode=\"Integrated\" RuntimeVersion=\"v4.0\" state=\"Started\" />\r\n    <APPPOOL APPPOOL.NAME=\"Old\" state=\"Stopped\" />\r\n</appcmd>"
	got, err := poolStates([]byte(x))
	if err != nil || got[iispool.Key("payments api")] != Started || got[iispool.Key("Old")] != Stopped {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := poolStates([]byte("ERROR ( message:x )")); err == nil {
		t.Fatal("no error")
	}
}

const wasEvents = `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-WAS' Guid='{524B5D04-133C-4A62-8362-64E8EDB9CE40}' EventSourceName='WAS'/><EventID Qualifiers='32768'>5011</EventID><TimeCreated SystemTime='2026-12-25T12:01:02.1234567Z'/><Execution ProcessID='0' ThreadID='0'/></System><EventData><Data Name='AppPoolID'>Şube Api</Data><Data Name='ProcessID'>4321</Data><Binary>6D000780</Binary></EventData></Event>
<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><EventID>5002</EventID><TimeCreated SystemTime='2026-12-25T12:01:03.000000000Z'/></System><EventData><Data>Plain</Data></EventData></Event>
<Event><System><EventID>5009</EventID>` + "\x01" + `</System></Event>
`

func TestParseEvents(t *testing.T) {
	want := []Event{
		{Time: time.Date(2026, 12, 25, 12, 1, 2, 123456700, time.UTC), ID: evFatal, Pool: "Şube Api", PID: 4321},
		{Time: time.Date(2026, 12, 25, 12, 1, 3, 0, time.UTC), ID: evDisabled, Pool: "Plain"},
	}
	for _, b := range [][]byte{[]byte(wasEvents), utf16le(wasEvents, true), utf16le(wasEvents, false)} {
		if got, err := parseEvents(b); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%+v %v", got, err)
		}
	}
	// About the file: its first value is no pool.
	file := `<Event><System><EventID>5172</EventID><TimeCreated SystemTime='2026-12-25T12:01:02Z'/></System><EventData><Data Name='File'>applicationHost.config</Data></EventData></Event>`
	if got, err := parseEvents([]byte(file)); err != nil || len(got) != 1 || got[0].Pool != "" || !missed(got, got[0].Time) || missed(got, got[0].Time.Add(time.Second)) {
		t.Fatalf("%+v %v", got, err)
	}
	if got, err := parseEvents(nil); err != nil || got != nil {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := parseEvents([]byte("Failed to read events")); err == nil {
		t.Fatal("no error")
	}
	app := func(exe, pid string) string {
		return `<Event><System><EventID Qualifiers='0'>1000</EventID><TimeCreated SystemTime='2026-12-25T12:01:02Z'/></System><EventData><Data>` + exe +
			`</Data><Data>10.0</Data><Data>1</Data><Data>ntdll.dll</Data><Data>10.0</Data><Data>2</Data><Data>c0000005</Data><Data>01</Data><Data>` + pid + `</Data></EventData></Event>`
	}
	named := `<Event><System><EventID>1000</EventID><TimeCreated SystemTime='2026-12-25T12:01:02Z'/></System><EventData><Data Name='AppName'>w3wp.exe</Data><Data Name='ModuleName'>app.dll</Data><Data Name='ProcessId'>0x10e1</Data></EventData></Event>`
	got, err := parseEvents([]byte(app("w3wp.exe", "10e1") + app("other.exe", "1") + app("w3wp.exe", "x") + named))
	if err != nil || len(got) != 2 || got[0].PID != 4321 || got[0].What != "ntdll.dll" || got[1].PID != 4321 || got[1].What != "app.dll" {
		t.Fatalf("%+v %v", got, err)
	}
	q := eventQuery("Microsoft-Windows-WAS", time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("TR", 3*3600)), evDisabled, evDied)
	if q != "*[System[Provider[@Name='Microsoft-Windows-WAS'] and (EventID=5002 or EventID=5009) and TimeCreated[@SystemTime>='2026-12-25T12:00:00.000Z']]]" {
		t.Error(q)
	}
}

// memFiles is a folder in memory; ReplaceFileW fails the ways it can.
type memFiles struct {
	m       map[string]string
	replace func(n int, f *memFiles, target, with, backup string) (handled bool, err error)
	n       int
	paused  int
	busy    map[string]int // so many reads fail
}

func (f *memFiles) Read(p string) ([]byte, error) {
	if f.busy[p] > 0 {
		f.busy[p]--
		return nil, errBusy
	}
	if s, ok := f.m[p]; ok {
		return []byte(s), nil
	}
	return nil, os.ErrNotExist
}
func (f *memFiles) Create(p string, b []byte) error {
	if _, ok := f.m[p]; ok {
		return os.ErrExist
	}
	f.m[p] = string(b)
	return nil
}
func (f *memFiles) Move(a, b string) error {
	if _, ok := f.m[a]; !ok {
		return os.ErrNotExist
	}
	f.m[b] = f.m[a]
	delete(f.m, a)
	return nil
}
func (f *memFiles) Remove(p string) { delete(f.m, p) }
func (f *memFiles) Pause()          { f.paused++ }
func (f *memFiles) Replace(target, with, backup string) error {
	f.n++
	if f.replace != nil {
		if done, err := f.replace(f.n, f, target, with, backup); done {
			return err
		}
	}
	f.m[backup], f.m[target] = f.m[target], f.m[with]
	delete(f.m, with)
	return nil
}

func TestSwap(t *testing.T) {
	type hook = func(int, *memFiles, string, string, string) (bool, error)
	for name, c := range map[string]struct {
		start map[string]string
		hook  hook
		want  string // of applicationHost.config
		err   error
	}{
		"plain":       {map[string]string{"c": "old"}, nil, "new", nil},
		"leftovers":   {map[string]string{"c": "old", "c.coremetry-new": "x", "c.coremetry-old": "y"}, nil, "new", nil},
		"not ours":    {map[string]string{"c": "other"}, nil, "other", ErrChanged},
		"died before": {map[string]string{"c.coremetry-old": "old", "c.coremetry-new": "half"}, nil, "new", nil},
		"locked":      {map[string]string{"c": "old"}, func(int, *memFiles, string, string, string) (bool, error) { return true, errBoom }, "old", errBoom},
		"fails after moving the file away": {map[string]string{"c": "old"}, func(_ int, f *memFiles, target, _, backup string) (bool, error) {
			_ = f.Move(target, backup)
			return true, errBoom
		}, "old", errBoom},
		"loses the file": {map[string]string{"c": "old"}, func(_ int, f *memFiles, target, _, _ string) (bool, error) {
			f.Remove(target)
			return true, errBoom
		}, "old", errBoom},
		"somebody writes in between": {map[string]string{"c": "old"}, func(n int, f *memFiles, target, _, _ string) (bool, error) {
			if n == 1 {
				f.m[target] = "theirs"
			}
			return false, nil
		}, "mended theirs", ErrChanged},
		"somebody writes while the file is busy": {map[string]string{"c": "old"}, func(n int, f *memFiles, target, _, _ string) (bool, error) {
			if n == 3 {
				f.m[target] = "theirs"
			}
			return n <= 3, errBusy
		}, "theirs", ErrChanged},
		"busy for a while": {map[string]string{"c": "old"}, func(n int, _ *memFiles, _, _, _ string) (bool, error) { return n < busyTries, errBusy }, "new", nil},
		"busy for good":    {map[string]string{"c": "old"}, func(int, *memFiles, string, string, string) (bool, error) { return true, errBusy }, "old", errBusy},
		"somebody writes twice": {map[string]string{"c": "old"}, func(n int, f *memFiles, target, _, _ string) (bool, error) {
			switch n {
			case 1:
				f.m[target] = "theirs"
			case 2:
				f.m[target] = "newer"
				return true, errBusy
			}
			return false, nil
		}, "newer", ErrChanged},
	} {
		t.Run(name, func(t *testing.T) {
			f := &memFiles{m: c.start, replace: c.hook}
			mend := func(b []byte) []byte {
				if f.m["c"] != "new" {
					t.Errorf("mended while %q was there", f.m["c"])
				}
				return append([]byte("mended "), b...)
			}
			if err := swap(f, "c", []byte("old"), []byte("new"), mend); !errors.Is(err, c.err) {
				t.Fatalf("err = %v", err)
			}
			if len(f.m) != 1 || f.m["c"] != c.want {
				t.Fatalf("left %q", f.m)
			}
			if f.paused >= busyTries {
				t.Fatalf("%d pauses", f.paused)
			}
		})
	}
	// What was moved away cannot be read: it may be somebody's change.
	for reads, bad := range map[int]bool{3: false, 100: true} {
		f := &memFiles{m: map[string]string{"c": "old"}, busy: map[string]int{"c.coremetry-old": reads}}
		if err := swap(f, "c", []byte("old"), []byte("new"), nil); (err != nil) != bad || f.m["c"] != "new" || (f.m["c.coremetry-old"] == "old") != bad {
			t.Fatalf("%d: %v %q", reads, err, f.m)
		}
	}
	if _, err := readHealed(&memFiles{m: map[string]string{}}, "c"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestOSFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	var f osFiles
	if err := f.Create(p, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := f.Create(p, []byte("y")); err == nil {
		t.Fatal("overwrote a file")
	}
	if err := f.Move(p, p+"2"); err != nil {
		t.Fatal(err)
	}
	if b, err := f.Read(p + "2"); err != nil || string(b) != "x" {
		t.Fatal(string(b), err)
	}
	f.Remove(p + "2")
	if _, err := f.Read(p + "2"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestBringsOwn(t *testing.T) {
	d := t.TempDir()
	check := func(dir string, want bool, bad bool) {
		t.Helper()
		if got, err := bringsOwn(dir); got != want || (err != nil) != bad {
			t.Errorf("%s: %v %v", dir, got, err)
		}
	}
	check(filepath.Join(d, "nope"), false, false)
	check(d, false, false)
	if err := os.MkdirAll(filepath.Join(d, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(d, "bin", "OpenTelemetry.Api.dll"), nil, 0o600)
	check(d, false, false)
	_ = os.WriteFile(filepath.Join(d, "bin", "OpenTelemetry.AutoInstrumentation.dll"), nil, 0o600)
	check(d, true, false)
	check(`\\no-such-server\share`, false, true)
	_ = os.WriteFile(filepath.Join(d, "file"), nil, 0o600)
}
