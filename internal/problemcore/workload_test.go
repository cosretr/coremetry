package problemcore

import "testing"

// Prod gölge raporu (2026-12-31): hiçbir servisi etkilemeyen küme bileşenleri
// "hazır pod yok" ile P1 açıyordu.
func TestWorkloadPriority(t *testing.T) {
	down := func(svc string, lost float64) *Event {
		return &Event{Entity: "wl:a/b/c", Kind: "workload", Service: svc, Measure: MWorkloadDown, Class: ClsUnavail, Opens: true, Affected: lost}
	}
	for name, c := range map[string]struct {
		evs  []*Event
		want string
	}{
		"telemetrisi yok":               {[]*Event{down("", 0)}, "P3"},
		"servisin isteği sürüyor":       {[]*Event{down("kart", 0)}, "P2"},
		"servisin isteği kesildi":       {[]*Event{down("kart", 3000)}, "P1"},
		"ona bağlı servis de bozuk":     {[]*Event{down("", 0), {Entity: "svc:kanal", Kind: "service", Service: "kanal", Measure: MErr, Class: ClsError, Opens: true, Failed: 20, Observed: .02}}, "P1"},
		"telemetrisiz çökme":            {[]*Event{{Entity: "wl:a/b/c", Kind: "workload", Measure: MCrash, Class: ClsError, Opens: true}}, "P3"},
		"servisin pod'u çöküyor":        {[]*Event{{Entity: "wl:a/b/c", Kind: "workload", Service: "kart", Measure: MCrash, Class: ClsError, Opens: true}}, "P2"},
		"iş yükü olmayan erişilemezlik": {[]*Event{{Entity: "host:h", Kind: "host", Measure: MHostService, Class: ClsUnavail, Opens: true}}, "P1"},
	} {
		if p, why := Priority(nil, c.evs); p != c.want || why == "" {
			t.Errorf("%s: %s (%s), beklenen %s", name, p, why, c.want)
		}
	}
}
