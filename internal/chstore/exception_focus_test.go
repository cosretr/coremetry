package chstore

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTrackExceptionFocus(t *testing.T) {
	const h, day = int64(time.Hour), int64(24 * time.Hour)
	now := 1000 * day
	old := func(edit func(*ExceptionGroup)) *ExceptionGroup {
		g := &ExceptionGroup{Fingerprint: "fp", Type: "java.io.IOException", State: ExStateNew, FirstSeen: now - 90*day,
			LastSeen: now - 60*int64(time.Second), Occurrences: 5000, HourStart: now - h, HourCount: 1}
		if edit != nil {
			edit(g)
		}
		return g
	}
	r := now - 40*day
	for _, c := range []struct {
		name string
		prev *ExceptionGroup
		inc  uint64
		want time.Duration // 0 = açılışta yok
	}{
		{"kronik damla", old(nil), 3, 0},
		{"aylardır sessiz grup bugün patladı", old(nil), 150, exFocusWindow},
		{"aynı saatte birikerek", old(func(g *ExceptionGroup) { g.HourStart, g.HourCount = now, 95 }), 5, exFocusWindow},
		{"önceki saatin sayacı taşınmaz", old(func(g *ExceptionGroup) { g.HourCount = 95 }), 5, 0},
		{"sayaçtan önceki yoğun satır", old(func(g *ExceptionGroup) { g.HourStart, g.Occurrences = 0, 90*24*200 }), 1, exFocusWindow},
		{"haftalar önce geri dönmüş", old(func(g *ExceptionGroup) { g.State, g.ResolvedAt = ExStateRegressed, &r }), 1, 0},
		{"şimdi geri döndü", old(func(g *ExceptionGroup) { g.State, g.ResolvedAt = ExStateResolved, &r }), 1, exFocusReturnedIn},
		{"404 olağan yoğunlukta", old(func(g *ExceptionGroup) { g.Type, g.Occurrences = "404", 90*24*200 }), 300, 0},
		{"404 sayaçtan önce", old(func(g *ExceptionGroup) { g.Type, g.Occurrences, g.HourStart = "404", 90*24*200, 0 }), 300, 0},
		{"404 olağanın 3 katı", old(func(g *ExceptionGroup) { g.Type, g.Occurrences = "404", 90*24*200 }), 700, exFocusWindow},
		{"401 ayrıcalıksız", old(func(g *ExceptionGroup) { g.Type = "401" }), 150, exFocusWindow},
		{"yeni grup, yoğun", nil, 100, exFocusWindow},
		{"yeni grup, seyrek", nil, 5, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			typ := "java.io.IOException"
			if c.prev != nil {
				typ = c.prev.Type
			}
			got := mergeExceptionGroup(ExceptionGroup{Fingerprint: "fp", Type: typ, FirstSeen: now, LastSeen: now, Occurrences: c.inc}, c.prev)
			want := int64(0)
			if c.want > 0 {
				want = now + int64(c.want)
			}
			if got.FocusUntil != want {
				t.Fatalf("FocusUntil = %d, want %d (saat sayacı %d)", got.FocusUntil, want, got.HourCount)
			}
		})
	}
	// Kapatınca açılıştan düşer; daha kısa bir neden süreyi kısaltmaz.
	g := *old(func(g *ExceptionGroup) { g.FocusUntil = now + 5*day })
	if m := mergeExceptionGroup(ExceptionGroup{Fingerprint: "fp", Type: g.Type, LastSeen: now, Occurrences: 500}, &g); m.FocusUntil != now+5*day {
		t.Errorf("süre kısaldı: %d", m.FocusUntil)
	}
	markExceptionResolved(&g, now)
	if g.FocusUntil != 0 {
		t.Error("kapatılan grup açılışta kaldı")
	}
}

func TestExceptionFocusWhere(t *testing.T) {
	f := ExceptionGroupFilter{State: "inbox", MinOccurrences: 5, FloorExemptRegressed: true}
	if plain := buildExceptionGroupWhere(f); strings.Contains(plain.sql(), "focus_until") || strings.Contains(plain.sql(), "hour_start") {
		t.Errorf("odaksız sorgu değişmiş: %s", plain.sql())
	}
	f.Focus = time.Unix(1000, 0)
	for _, tracked := range []bool{false, true} {
		f.focusTracked = tracked
		wc := buildExceptionGroupWhere(f)
		q := wc.sql()
		if strings.Contains(q, "focus_until") != tracked || strings.Contains(q, "hour_start") != tracked {
			t.Errorf("tracked=%v: %s", tracked, q)
		}
		if n := strings.Count(q, "?"); n != len(wc.args) {
			t.Errorf("tracked=%v: %d yer tutucu, %d argüman", tracked, n, len(wc.args))
		}
	}
}

// Kolon bayrağı: SELECT, Scan ve INSERT birlikte açılır.
func TestExceptionFocusColumns(t *testing.T) {
	alters := migrateDDLSlice(t, "alters")
	for _, col := range exFocusCols {
		if !slices.ContainsFunc(alters, func(a string) bool {
			return strings.HasPrefix(a, "ALTER TABLE exception_groups ADD COLUMN IF NOT EXISTS "+col+" ")
		}) {
			t.Errorf("alters diliminde %s yok", col)
		}
	}
	var qs []string
	var app [][]any
	row := append(exSnapStoredRow(true), "", int64(time.Hour), uint64(7), int64(2*time.Hour))
	st := &Store{conn: exSnapFakeConn{row: row, queries: &qs, appended: &app}}
	st.hasExResolveSnapCol.Store(true)
	st.hasExResolveSourceCol.Store(true)
	st.hasExFocusCols.Store(true)
	if err := st.AssignExceptionGroup(context.Background(), "fp", "u1"); err != nil {
		t.Fatal(err)
	}
	if len(app) != 1 || len(app[0]) != 18 || app[0][16] != uint64(7) || !app[0][17].(time.Time).Equal(time.Unix(0, int64(2*time.Hour))) {
		t.Fatalf("sayaç tam satırda taşınmadı: %v", app)
	}
}
