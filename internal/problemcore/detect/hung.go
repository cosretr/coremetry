package detect

// hung.go — asılı servis (karar 4b): yükü düşen servise çağıranları da
// ulaşamıyorsa servis erişilemezdir. Yük düşüşü tek başına hiçbir şey demez.
// Uçtan uca koşu ile ürün aynı işlevi çağırır.

import (
	"fmt"
	"maps"
	"slices"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// Hung — varlık başına açık bölüm; sıfır değeri kullanılabilir.
type Hung struct{ eps map[string]*hungEpisode }

type hungEpisode struct {
	open, chronic bool
	id            string
	start, ended  int64
	last          pc.Event
}

// Open — asılı sayılan varlıklar.
func (h *Hung) Open() []string {
	var out []string
	for id, ep := range h.eps {
		if ep.open {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Step — dakikanın olaylarından erişilemezlik olayları. Çağıranın hatası yalnız
// çözülmüş Target ile sayılır. Olay yük düşüşü sürdükçe sürer, onunla kapanır ve
// onunla birlikte ölçülemez olur. Yük olayı gelmezse ya da yük artışına dönerse
// de kapanır. Opens alanı yük olayından gelir; çağıran yazar.
func (h *Hung) Step(evs []pc.Event, end int64) []pc.Event {
	failing := map[string]bool{}
	for _, e := range evs {
		if e.Measure == pc.MDepErr && e.State == pc.StOpen && e.Target != "" {
			failing[e.Target] = true
		}
	}
	var out []pc.Event
	got := map[string]bool{}
	for _, e := range evs {
		if e.Measure != pc.MLoad {
			continue
		}
		got[e.Entity] = true
		ep := h.eps[e.Entity]
		if ep == nil || !ep.open {
			if e.State != pc.StOpen || e.Observed >= e.Base || !failing[e.Entity] {
				continue
			}
			if ep == nil {
				ep = &hungEpisode{}
				if h.eps == nil {
					h.eps = map[string]*hungEpisode{}
				}
				h.eps[e.Entity] = ep
			}
			// Aynı yük olayı içinde ikinci bölüm: başlangıcı öncekinin bitişidir.
			ep.open, ep.start = true, max(e.StartNs, ep.ended)
			ep.chronic = ep.ended > 0 && ep.start-ep.ended < int64(24*time.Hour)
			ep.id = fmt.Sprintf("%s|%s|%d", e.Entity, pc.MHung, ep.start/int64(time.Minute))
		}
		x := e
		x.ID, x.Measure, x.Class = ep.id, pc.MHung, pc.ClsUnavail
		x.StartNs, x.Chronic, x.Peak = ep.start, ep.chronic, 0
		if e.State == pc.StOpen && e.Observed >= e.Base { // istek geri geldi
			x.State = pc.StClean
		}
		if ep.last = x; x.State == pc.StClean || x.State == pc.StClosed {
			ep.open, ep.ended = false, end
		}
		out = append(out, x)
	}
	for _, id := range slices.Sorted(maps.Keys(h.eps)) {
		if ep := h.eps[id]; ep.open && !got[id] {
			x := ep.last
			x.State, x.EndNs, x.EndReason = pc.StClosed, max(x.LastNs, x.StartNs), pc.ReasonBlind
			ep.open, ep.ended = false, end
			out = append(out, x)
		}
	}
	return out
}
