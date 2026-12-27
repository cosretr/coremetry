package api

import (
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestCountExceptionP1(t *testing.T) {
	cfg := chstore.DefaultExceptionTriage()
	now := time.Now()
	const day = 24 * time.Hour
	grp := func(typ string, occ uint64, age, quiet time.Duration, hour uint64, edit func(*chstore.ExceptionGroup)) chstore.ExceptionGroup {
		last := now.Add(-quiet)
		g := chstore.ExceptionGroup{Fingerprint: "fp", Type: typ, State: chstore.ExStateNew, Occurrences: occ,
			FirstSeen: last.Add(-age).UnixNano(), LastSeen: last.UnixNano(), HourCount: hour}
		if edit != nil {
			edit(&g)
		}
		return g
	}
	const io = "java.io.IOException"
	groups := []chstore.ExceptionGroup{
		grp(io, 40000, 90*day, 0, 20, nil),               // kronik
		grp(io, 40000, 90*day, 20*time.Hour, 5, nil),     // kronik, durmuş
		grp(io, 600, 3*day, 0, 5, nil),                   // yeni
		grp(io, 5000, 10*time.Minute, time.Hour, 0, nil), // patlama
		grp(io, 40000, 90*day, 0, 900, nil),              // hızlandı
		grp(io, 40000, 90*day, 0, 1, func(g *chstore.ExceptionGroup) { g.P1EntryAt, g.P1EntryBy = 1, chstore.ExP1Surge }), // hatırlanan
		grp(io, 200, 3*day, 0, 190, nil), // bugün P1 değil
		grp(io, 40000, 90*day, 0, 900, func(g *chstore.ExceptionGroup) { g.State = chstore.ExStateRegressed }), // bugün P2
		grp("503", 40000, 90*day, 0, 20, nil), // HTTP, kronik
		grp("503", 700, 2*day, 0, 20, nil),    // HTTP, yeni
		grp("ORA-00001", 40000, 90*day, 0, 9000, func(g *chstore.ExceptionGroup) { g.Fingerprint = chstore.OracleGroupPrefix + "a" }),
	}
	ex, http := countExceptionP1(groups, cfg, now)
	if want := (exceptionP1Counts{Now: 6, New: 1, Burst: 1, Surge: 2, Chronic: 2}); ex != want {
		t.Errorf("exceptions = %+v, beklenen %+v", ex, want)
	}
	if want := (exceptionP1Counts{Now: 2, New: 1, Chronic: 1}); http != want {
		t.Errorf("http = %+v, beklenen %+v", http, want)
	}
	// Sayım kipi: damga ve saat sayacı bugünkü önceliği değiştirmez.
	for _, g := range groups {
		if g.Fingerprint != "fp" {
			continue
		}
		p0, r0 := exceptionPriorityAt(g, cfg, now)
		g.P1EntryAt, g.P1EntryBy, g.HourCount = 1, chstore.ExP1New, 99999
		if p, r := exceptionPriorityAt(g, cfg, now); p != p0 || r != r0 {
			t.Errorf("öncelik değişti: %s/%s → %s/%s", p0, r0, p, r)
		}
	}
}
