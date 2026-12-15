package api

import (
	"errors"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

// Fikstür bulgusu: canlı blob'daki host /api/entity'de 404, (host) cluster'ı
// /api/entities'te reddediliyordu.

func TestHostRecord(t *testing.T) {
	h := entity.LiveHost{Name: "win-host-01", Source: "span", FirstSeen: 1_800_000_000, LastSeen: 1_800_000_600,
		Services: []entity.LiveService{{Name: "orders-api", Spans: 10}}}
	r := hostRecord(h)
	if r.Type != entity.TypeHost || r.ClusterID != entity.HostClusterID || r.ID != "host:win-host-01" || r.Name != "win-host-01" ||
		r.Source != "span" || r.FirstSeen.Unix() != 1_800_000_000 || r.ValidFrom != r.FirstSeen || r.LastSeen.Unix() != 1_800_000_600 || r.ValidTo != nil {
		t.Fatalf("record %+v", r)
	}
	if z := hostRecord(entity.LiveHost{Name: "x"}); !z.FirstSeen.IsZero() || !z.LastSeen.IsZero() {
		t.Fatalf("zero times must stay zero: %+v", z)
	}
}

func TestMergeHostRecords(t *testing.T) {
	stable := []chstore.EntityRecord{
		{Type: entity.TypeHost, ID: "host:b-host", Name: "b-host", Source: "span", ValidFrom: time.Unix(100, 0)},
		{Type: entity.TypeService, ID: "svc:x", Name: "x"}, // tür dışı satır sızmaz
	}
	live := []entity.LiveHost{{Name: "c-host"}, {Name: "b-host", Source: "metric"}, {Name: "a-host"}}
	got := mergeHostRecords(stable, live, 0)
	if len(got) != 3 || got[0].Name != "a-host" || got[1].Name != "b-host" || got[2].Name != "c-host" {
		t.Fatalf("got %+v", got)
	}
	if got[1].Source != "span" || got[1].ValidFrom.Unix() != 100 {
		t.Fatalf("stable row must win: %+v", got[1])
	}
	if n := len(mergeHostRecords(stable, live, 2)); n != 2 {
		t.Fatalf("limit: %d", n)
	}
	if out := mergeHostRecords(nil, nil, 10); out == nil || len(out) != 0 {
		t.Fatalf("empty must be [] not nil: %#v", out)
	}
}

func TestIsHostClusterRef(t *testing.T) {
	for ref, want := range map[string]bool{"(host)": true, " (host) ": true, "": false, "prod-a": false, "host": false} {
		if got := isHostClusterRef(ref); got != want {
			t.Errorf("%q → %v", ref, got)
		}
	}
}

// Yerel fikstür kontrolü (2026-12-16): bilinmeyen host 404 değil 200 + null.
func TestHostDetailOrNull(t *testing.T) {
	if d, err := hostDetailOrNull(nil, errNotFound); d != nil || err != nil {
		t.Fatalf("not found: %v %v", d, err)
	}
	boom := errors.New("ch down")
	if _, err := hostDetailOrNull(nil, boom); !errors.Is(err, boom) {
		t.Fatalf("other errors must pass: %v", err)
	}
	if d, err := hostDetailOrNull("x", nil); d != "x" || err != nil {
		t.Fatalf("found: %v %v", d, err)
	}
}
