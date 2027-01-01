package problemengine

import (
	"context"
	"errors"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// Gölgede açılan Problem geçmişe bir kez düşer, değişmedikçe yeniden yazılmaz,
// bitince kapanır; yeni lider aynı satırdan sürer, okunamayan geçmiş ezilmez.
func TestHistoryInShadow(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 20)
	if len(f.past) != 1 || f.past[0].OpenedAt == 0 || f.past[0].ResolvedAt != nil || f.pastN > 2 {
		t.Fatalf("%d yazım, %+v", f.pastN, f.past)
	}
	first := f.past[0]

	f.pastErr = errors.New("okunamadı")
	e, n := New(f, nil, f, lead()), f.pastN
	for m := 21; m <= 23; m++ {
		f.ml[0].LastSeen = at(m).UnixNano()
		if err := e.Tick(context.Background(), at(m)); err == nil {
			t.Fatal("okuma hatası söylenmedi")
		}
	}
	if f.pastN != n {
		t.Fatal("okunamayan geçmişin üzerine yazıldı")
	}
	f.pastErr = nil
	run(t, e, f, 24, 26)
	f.ml[0].Stage, f.ml[0].LastSeen = chstore.MLStageClosed, at(26).UnixNano()
	run(t, e, f, 27, 60)
	if len(f.past) != 1 {
		t.Fatalf("%+v", f.past)
	}
	got := f.past[0]
	if got.ID != first.ID || got.OpenedAt != first.OpenedAt || got.StartedAt != first.StartedAt || got.ResolvedAt == nil || got.Status != "resolved" {
		t.Errorf("önce %+v\nsonra %+v", first, got)
	}
}
