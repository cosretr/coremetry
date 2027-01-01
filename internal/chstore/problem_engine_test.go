package chstore

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

func TestProblemEngineSettingDecode(t *testing.T) {
	for _, c := range []struct {
		raw, want string
		bad       bool
	}{
		{"", ProblemEngineOn, false},
		{`{"mode":"shadow"}`, ProblemEngineShadowMode, false},
		{`{"mode":"off"}`, ProblemEngineOff, false},
		{`{"mode":"live"}`, "", true},
		{`{"mode":""}`, "", true},
		{`{`, "", true},
	} {
		got, err := decodeProblemEngine([]byte(c.raw))
		if (err != nil) != c.bad || got.Mode != c.want {
			t.Errorf("%q → %+v, %v", c.raw, got, err)
		}
	}
	if _, err := decodeProblemEngine([]byte(`{"mode":"live"}`)); !errors.Is(err, ErrProblemEngineMode) {
		t.Errorf("on: %v", err)
	}
}

// "off" saklıyken okuma hatası ya da reddedilen değer motoru AÇMAZ.
func TestProblemEngineLoadKeepsLastGood(t *testing.T) {
	defer SetProblemEngineModeForTest(ProblemEngineShadowMode)()
	set := func(raw string, err error) {
		loadProblemEngineWith(func() ([]byte, error) { return []byte(raw), err })
	}
	set(`{"mode":"off"}`, nil)
	for _, step := range []func(){
		func() { set("", errors.New("kapalı")) },
		func() { set(`{"mode":"live"}`, nil) },
		func() { set(`{`, nil) },
	} {
		step()
		if m := CurrentProblemEngine().Mode; m != ProblemEngineOff {
			t.Fatalf("kip %q, off kalmalı", m)
		}
	}
	set(`{"mode":"shadow"}`, nil)
	set("", errors.New("kapalı")) // açıkken geçici hata kapatmaz da
	if m := CurrentProblemEngine().Mode; m != ProblemEngineShadowMode {
		t.Fatalf("kip %q", m)
	}
	set(`{"mode":"off"}`, nil)
	set("", nil) // satır silindi → varsayılan: devrede, bildirimi kapalı
	if c := CurrentProblemEngine(); c.Mode != ProblemEngineOn || c.Notifies() || !c.OwnDetect() {
		t.Fatalf("%+v", c)
	}
}

// Hiç okunamadıysa ya da saklı değer bozuksa motor kapalıdır.
func TestProblemEngineUnreadIsOff(t *testing.T) {
	defer SetProblemEngineModeForTest(ProblemEngineOff)()
	for _, raw := range []string{"", "{", `{"mode":"live"}`} {
		problemEngineCfg.Store(nil)
		loadProblemEngineWith(func() ([]byte, error) {
			if raw == "" {
				return nil, errors.New("kapalı")
			}
			return []byte(raw), nil
		})
		if m := CurrentProblemEngine().Mode; m != ProblemEngineOff {
			t.Errorf("%q: kip %q", raw, m)
		}
	}
}

func TestSaveProblemEngine(t *testing.T) {
	defer SetProblemEngineModeForTest(ProblemEngineOff)()
	c := &engineConn{}
	s := &Store{conn: c}
	if err := s.SaveProblemEngine(context.Background(), ProblemEngineSetting{Mode: "live"}); !errors.Is(err, ErrProblemEngineMode) || len(c.puts) != 0 {
		t.Errorf("live yazıldı: %v, %v", err, c.puts)
	}
	if err := s.SaveProblemEngine(context.Background(), ProblemEngineSetting{Mode: ProblemEngineShadowMode}); err != nil {
		t.Fatal(err)
	}
	if len(c.puts) != 1 || c.keys[0] != ProblemEngineKey || c.puts[0] != `{"mode":"shadow"}` || CurrentProblemEngine().Mode != ProblemEngineShadowMode {
		t.Errorf("yazılan %v %v, kip %q", c.keys, c.puts, CurrentProblemEngine().Mode)
	}
}

func TestProblemEngineSQLShape(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	q, args := problemEngineMLSQL(now, 10)
	for _, w := range []string{"FROM ml_events FINAL", "last_seen >= toDateTime64(?, 9, 'UTC')", "stage != 'closed' OR version >= ?",
		"ORDER BY id", "LIMIT ?", "max_execution_time = 5"} {
		if !strings.Contains(q, w) {
			t.Errorf("SQL'de %q yok:\n%s", w, q)
		}
	}
	if len(args) != 3 || args[0] != "2026-01-02 09:00:00" || args[1] != uint64(now.Add(-15*time.Minute).UnixNano()) || args[2] != 11 {
		t.Errorf("args %v", args)
	}
	c := problemEngineCountsSQL()
	for _, w := range []string{"FROM ml_events FINAL", "started_at >= toDateTime64(?, 9, 'UTC')", "LIMIT 200", "max_execution_time = 5"} {
		if !strings.Contains(c, w) {
			t.Errorf("sayım SQL'inde %q yok", w)
		}
	}
}

type engineConn struct {
	driver.Conn
	n       int // dönecek satır
	queries []string
	keys    []string
	puts    []string
}

type engineRows struct {
	driver.Rows
	left int
}

func (r *engineRows) Next() bool   { r.left--; return r.left >= 0 }
func (r *engineRows) Close() error { return nil }
func (r *engineRows) Err() error   { return nil }
func (r *engineRows) Scan(d ...any) error {
	if len(d) == 2 {
		*(d[0].(*string)), *(d[1].(*uint64)) = "svc_error_rate", 200
		return nil
	}
	*(d[0].(*string)), *(d[7].(*time.Time)), *(d[8].(*time.Time)) = "x", time.Unix(1, 0), time.Unix(2, 0)
	return nil
}

func (c *engineConn) Query(_ context.Context, q string, _ ...any) (driver.Rows, error) {
	c.queries = append(c.queries, q)
	return &engineRows{left: c.n}, nil
}

type engineBatch struct {
	driver.Batch
	c *engineConn
}

func (b engineBatch) Append(v ...any) error {
	b.c.keys, b.c.puts = append(b.c.keys, v[0].(string)), append(b.c.puts, v[1].(string))
	return nil
}
func (b engineBatch) Send() error { return nil }

func (c *engineConn) PrepareBatch(_ context.Context, q string, _ ...driver.PrepareBatchOption) (driver.Batch, error) {
	c.queries = append(c.queries, q)
	return engineBatch{c: c}, nil
}

func TestProblemEngineMLEventsTruncated(t *testing.T) {
	for _, c := range []struct {
		rows, limit, want int
		trunc             bool
	}{{3, 3, 3, false}, {4, 3, 3, true}, {0, 0, 0, false}} {
		conn := &engineConn{n: c.rows}
		got, trunc, err := (&Store{conn: conn}).ProblemEngineMLEvents(context.Background(), time.Now(), c.limit)
		if err != nil || len(got) != c.want || trunc != c.trunc {
			t.Errorf("%+v → %d satır, %v, %v", c, len(got), trunc, err)
		}
		if len(got) > 0 && (got[0].StartedAt != 1e9 || got[0].LastSeen != 2e9) {
			t.Errorf("zaman: %+v", got[0])
		}
	}
	n, err := (&Store{conn: &engineConn{n: 1}}).ProblemEngineDetectorCounts(context.Background(), time.Now())
	if err != nil || n["svc_error_rate"] != 200 {
		t.Errorf("sayım %v, %v", n, err)
	}
}

// İki yazım da yalnız kendi problem_engine_* anahtarına gider.
func TestProblemEngineSavesOnlyOwnKeys(t *testing.T) {
	conn := &engineConn{}
	s := &Store{conn: conn}
	ctx := context.Background()
	if err := s.SaveProblemEngineIndex(ctx, []byte("[]")); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveProblemEngineShadow(ctx, ProblemEngineShadow{Mode: "shadow"}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(conn.keys, ",") != "problem_engine_index,problem_engine_shadow" {
		t.Fatalf("anahtarlar %v", conn.keys)
	}
	for _, q := range conn.queries {
		if !strings.Contains(q, "INSERT INTO system_settings") {
			t.Errorf("beklenmeyen yazım: %s", q)
		}
	}
	if err := s.SaveProblemEngineIndex(ctx, make([]byte, ProblemEngineBlobMax+1)); err == nil {
		t.Error("tavanı aşan dizin yazıldı")
	}
	if len(conn.keys) != 2 {
		t.Errorf("tavan aşımı yazdı: %v", conn.keys)
	}
}

func TestFitProblemEngineShadow(t *testing.T) {
	r := ProblemEngineShadow{}
	for range 300 {
		r.Rows = append(r.Rows, ProblemEngineRow{Title: strings.Repeat("a", 900)})
		r.OldRows = append(r.OldRows, ProblemEngineOldRow{ID: strings.Repeat("b", 200)})
	}
	raw, err := FitProblemEngineShadow(r, ProblemEngineBlobMax)
	if err != nil || len(raw) > ProblemEngineBlobMax {
		t.Fatalf("%d bayt, %v", len(raw), err)
	}
	var got ProblemEngineShadow
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.RowsDropped == 0 || len(got.Rows)+got.RowsDropped != 300 || len(got.OldRows)+got.OldRowsDropped != 300 {
		t.Errorf("satır %d+%d, eski %d+%d", len(got.Rows), got.RowsDropped, len(got.OldRows), got.OldRowsDropped)
	}
}

func TestProblemEngineDetect(t *testing.T) {
	for raw, own := range map[string]bool{
		`{"mode":"shadow"}`:                   true, // alanı olmayan kayıt
		`{"mode":"shadow","detect":""}`:       true,
		`{"mode":"shadow","detect":"legacy"}`: false,
		`{"mode":"shadow","detect":"own"}`:    true,
		`{"mode":"off","detect":"own"}`:       false, // kapalı motor okumaz
		``:                                    true,  // kayıt yok
	} {
		c, err := decodeProblemEngine([]byte(raw))
		if err != nil || c.OwnDetect() != own {
			t.Errorf("%q → %+v, own=%v, %v", raw, c, c.OwnDetect(), err)
		}
	}
	if _, err := decodeProblemEngine([]byte(`{"mode":"shadow","detect":"both"}`)); !errors.Is(err, ErrProblemEngineDetect) {
		t.Errorf("geçersiz detect: %v", err)
	}
	if c, err := decodeProblemEngine([]byte(`{"mode":"on","detect":"own"}`)); err != nil || !c.OwnDetect() || !c.Runs() {
		t.Errorf("on + own: %+v %v", c, err)
	}

	defer SetProblemEngineForTest(ProblemEngineSetting{Mode: ProblemEngineShadowMode, Detect: ProblemEngineDetectOwn})()
	if !CurrentProblemEngine().OwnDetect() {
		t.Error("test kapısı own yayınlamadı")
	}
	problemEngineCfg.Store(nil)
	if CurrentProblemEngine().OwnDetect() {
		t.Error("hidrate edilmemiş ayar own")
	}
	conn := &engineConn{}
	s := &Store{conn: conn}
	if err := s.SaveProblemEngine(context.Background(), ProblemEngineSetting{Mode: "shadow", Detect: "both"}); !errors.Is(err, ErrProblemEngineDetect) || len(conn.puts) != 0 {
		t.Errorf("geçersiz detect yazıldı: %v %v", err, conn.puts)
	}
	if err := s.SaveProblemEngine(context.Background(), ProblemEngineSetting{Mode: "shadow", Detect: "own"}); err != nil || conn.puts[0] != `{"mode":"shadow","detect":"own"}` {
		t.Errorf("yazılan %v, %v", conn.puts, err)
	}
}

// Kapsama dolu raporda da tavan tutulur ve kapsama düşmez.
func TestFitProblemEngineShadowKeepsCoverage(t *testing.T) {
	r := ProblemEngineShadow{Mode: "shadow", Detect: "own", Coverage: &ProblemEngineCoverage{Services: 7, Queries: 8}}
	for range 2000 {
		r.Rows = append(r.Rows, ProblemEngineRow{ID: "p", Title: strings.Repeat("x", 200)})
	}
	raw, err := FitProblemEngineShadow(r, ProblemEngineBlobMax)
	if err != nil || len(raw) > ProblemEngineBlobMax {
		t.Fatalf("%d bayt, %v", len(raw), err)
	}
	var got ProblemEngineShadow
	if err := json.Unmarshal(raw, &got); err != nil || got.Coverage == nil || got.Coverage.Services != 7 || got.Detect != "own" || got.RowsDropped == 0 {
		t.Errorf("%+v, %v", got.Coverage, err)
	}
}

// Bildirim alanı olmayan kayıt (v1.0.51'in `on` kaydı dahil) kapalı sayılır ve eski
// aileyi susturmaz; yalnız açıkça açılmış anahtar susturur.
func TestProblemEngineNotifyDefaultsOff(t *testing.T) {
	for _, c := range []struct {
		raw                 string
		notifies, drop, mut bool
	}{
		{`{"mode":"on"}`, false, false, true},
		{`{"mode":"on","notify":false}`, false, false, true},
		{`{"mode":"on","notify":true}`, true, true, false},
		{`{"mode":"shadow","notify":true}`, false, false, false},
		{`{"mode":"off","notify":true}`, false, false, false},
	} {
		got, err := decodeProblemEngine([]byte(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		restore := SetProblemEngineForTest(got)
		if got.Notifies() != c.notifies || EngineDropsAlert("exception-storm") != c.drop || EngineMuted() != c.mut || EngineDropsAlert("u-1") {
			t.Errorf("%s: bildirir %v, düşürür %v, sessiz %v", c.raw, got.Notifies(), EngineDropsAlert("exception-storm"), EngineMuted())
		}
		restore()
	}
}
