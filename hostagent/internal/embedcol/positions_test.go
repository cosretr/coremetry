package embedcol

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/extension/xextension/storage"
)

const bookmark = "<BookmarkList>\r\n  <Bookmark Channel='Application' RecordId='4711' IsCurrent='true'/>\r\n</BookmarkList>"

// openPositions does what the Collector does for one event log receiver.
// Anything but a usable client fails the test: the Collector would not start.
func openPositions(t *testing.T, dir string) storage.Client {
	t.Helper()
	f := newPositionsFactory()
	cfg := f.CreateDefaultConfig().(*positionsConfig)
	cfg.Directory = dir
	ext, err := f.Create(context.Background(), extension.Settings{ID: component.NewID(f.Type()), TelemetrySettings: componenttest.NewNopTelemetrySettings()}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ext.Start(context.Background(), componenttest.NewNopHost()); err != nil {
		t.Fatal(err)
	}
	c, err := ext.(storage.Extension).GetClient(context.Background(), component.KindReceiver, component.MustNewIDWithName("windowseventlog", "application"), "")
	if err != nil || c == nil {
		t.Fatalf("client %v, %v", c, err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func position(t *testing.T, c storage.Client) string {
	t.Helper()
	b, err := c.Get(context.Background(), "Application")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// savedPositions returns the folder's one file after some use.
func savedPositions(t *testing.T, dir, value string) string {
	t.Helper()
	c := openPositions(t, dir)
	for range 30 { // every write moves the data to other pages
		if err := c.Set(context.Background(), "Application", []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 1 {
		t.Fatalf("files %v", files)
	}
	return files[0]
}

func TestPositionsAreKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "eventlog") // neither exists yet
	if got := position(t, openPositions(t, filepath.Join(t.TempDir(), "new"))); got != "" {
		t.Errorf("a new folder has the position %q", got)
	}
	file := savedPositions(t, dir, bookmark)
	if got := position(t, openPositions(t, dir)); got != bookmark {
		t.Errorf("position %q", got)
	}
	if st, err := os.Stat(file); err != nil || st.Size() > 128<<10 {
		t.Errorf("the file grew: %v, %v", st, err)
	}
}

// Whatever is in the folder, the receiver gets a client, and a damaged file is
// replaced by one that works.
func TestPositionsDamaged(t *testing.T) {
	good := savedPositions(t, t.TempDir(), bookmark)
	raw, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	try := func(name string, b []byte, wantAside bool) {
		t.Helper()
		dir := t.TempDir()
		file := filepath.Join(dir, filepath.Base(good))
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		c := openPositions(t, dir)
		if err := c.Set(context.Background(), "Application", []byte(bookmark)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := position(t, c); got != bookmark {
			t.Errorf("%s: a new position is not kept: %q", name, got)
		}
		_ = c.Close(context.Background())
		if _, err := os.Stat(file + asideExt); wantAside && err != nil {
			t.Errorf("%s: not put aside: %v", name, err)
		}
	}
	try("empty", nil, false)
	try("text", []byte("not a database"), true)
	try("zeros", make([]byte, len(raw)), true)
	try("both headers", append(bytes.Repeat([]byte{0xff}, 2*os.Getpagesize()), raw[2*os.Getpagesize():]...), true)
	try("pages gone", append(bytes.Clone(raw[:2*os.Getpagesize()]), make([]byte, len(raw)-2*os.Getpagesize())...), true)
	try("cut off", raw[:2*os.Getpagesize()], true)
	bad, err := os.ReadFile(savedPositions(t, t.TempDir(), "<BookmarkList><Bookmark Chan"))
	if err != nil {
		t.Fatal(err)
	}
	try("position unreadable", bad, true)
	// Single bytes in every page's header and first entries, for a bucket
	// inside its entry and for one with its own page. On many of these bbolt
	// alone ends the process or never returns.
	large, err := os.ReadFile(savedPositions(t, t.TempDir(), bookmark+strings.Repeat(" ", os.Getpagesize()/3)))
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{raw, large} {
		for page := 0; page < min(len(raw), 8*os.Getpagesize()); page += os.Getpagesize() {
			for off := 0; off < 112; off += damageStep {
				b := bytes.Clone(raw)
				b[page+off] ^= 0xff
				try(fmt.Sprintf("byte %d of page %d", off, page/os.Getpagesize()), b, false)
			}
		}
	}
}

// damageStep 1 tries every byte (40 s).
const damageStep = 13

func TestPositionsUnusable(t *testing.T) {
	// The folder's place is taken by a file: no position, but it runs.
	taken := filepath.Join(t.TempDir(), "eventlog")
	if err := os.WriteFile(taken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := position(t, openPositions(t, taken)); got != "" {
		t.Errorf("position %q", got)
	}
	// Another Collector holds the file: it stays as it is.
	dir := t.TempDir()
	savedPositions(t, dir, bookmark)
	first := openPositions(t, dir)
	begin := time.Now()
	if got := position(t, openPositions(t, dir)); got != "" {
		t.Errorf("position %q from a locked file", got)
	}
	if d := time.Since(begin); d > 3*positionsLockWait {
		t.Errorf("a locked file held the start up for %s", d)
	}
	if got := position(t, first); got != bookmark {
		t.Errorf("the holder lost its position: %q", got)
	}
}
