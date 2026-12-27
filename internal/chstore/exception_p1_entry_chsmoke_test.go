//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeReadsExceptionP1Entry — P1 giriş damgası GERÇEK ClickHouse'ta:
// kolonlar boot'ta iner, yenileme yazımı damgalar, sonraki yazım damgayı taşır,
// kapanış siler.
func TestCHSmokeReadsExceptionP1Entry(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if !st.ExceptionP1Tracked() {
		t.Fatal("p1_entry_* kolonları boot'ta görülmedi")
	}
	now := time.Now().UnixNano()
	stamp := fmt.Sprintf("smoke-p1-%d", now)
	day := int64(24 * time.Hour)
	group := func(fp string, first, last int64, occ uint64) ExceptionGroup {
		return ExceptionGroup{Fingerprint: stamp + fp, Type: "java.io.IOException", Message: "smoke", Service: "shop",
			FirstSeen: first, LastSeen: last, Occurrences: occ}
	}
	read := func(fp string) ExceptionGroup {
		t.Helper()
		g, err := st.GetExceptionGroup(ctx, stamp+fp)
		if err != nil || g == nil {
			t.Fatalf("%s okunamadı: %v", fp, err)
		}
		return *g
	}
	write := func(gs ...ExceptionGroup) {
		t.Helper()
		if err := st.UpsertExceptionGroups(ctx, gs); err != nil {
			t.Fatalf("yazım: %v", err)
		}
	}
	write(group("-new", now-2*day, now-day, 600), group("-old", now-90*day, now-day, 600))
	g := read("-new")
	if g.P1EntryBy != ExP1New || g.P1EntryAt != now-day {
		t.Fatalf("yeni grup damgalanmadı: %q %d", g.P1EntryBy, g.P1EntryAt)
	}
	if old := read("-old"); old.P1EntryAt != 0 || old.P1EntryBy != exP1BulkHour || ExceptionP1EntryCause(old, DefaultExceptionTriage()) != "" {
		t.Fatalf("kronik grup P1'e girdi: %d %q", old.P1EntryAt, old.P1EntryBy)
	}
	// Damgadan önceki satır (p1_entry_by boş): ilk yenileme P1'i hatırlar.
	legacy := group("-legacy", now-10*day, now-day, 1000)
	legacy.State = ExStateNew
	if err := st.writeExceptionGroup(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	write(group("-legacy", now, now, 1))
	if l := read("-legacy"); l.P1EntryBy != ExP1New || l.P1EntryAt != now-day {
		t.Fatalf("eski satır ilk yenilemede düştü: %q %d", l.P1EntryBy, l.P1EntryAt)
	}
	write(group("-new", now, now, 1))
	if g = read("-new"); g.P1EntryAt != now-day || g.Occurrences != 601 {
		t.Fatalf("damga taşınmadı: %+v", g)
	}
	if err := st.SetExceptionGroupState(ctx, stamp+"-new", ExStateResolved); err != nil {
		t.Fatal(err)
	}
	if g = read("-new"); g.P1EntryAt != 0 || g.P1EntryBy != "" {
		t.Fatalf("kapanış damgayı silmedi: %q", g.P1EntryBy)
	}
}
