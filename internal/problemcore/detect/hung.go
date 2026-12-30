package detect

// hung.go — asılı servis (karar 4b): yükü düşen servise çağıranları da
// ulaşamıyorsa servis erişilemezdir. Yük düşüşü tek başına hiçbir şey demez.
// Uçtan uca koşu ile ürün aynı işlevi çağırır.

import (
	"fmt"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// Hung — varlık başına açık bölüm; sıfır değeri kullanılabilir.
type Hung struct{ eps map[string]*hungEpisode }

type hungEpisode struct {
	open, chronic bool
	id            string
	start, ended  int64
}

// Step — dakikanın olaylarından erişilemezlik olayları. Çağıranın hatası yalnız
// çözülmüş Target ile sayılır. Olay yük düşüşü sürdükçe sürer, onunla kapanır ve
// onunla birlikte ölçülemez olur. Problem açıp açmayacağına çağıran karar verir.
func (h *Hung) Step(evs []pc.Event, end int64) []pc.Event {
	failing := map[string]bool{}
	for _, e := range evs {
		if e.Measure == pc.MDepErr && e.State == pc.StOpen && e.Target != "" {
			failing[e.Target] = true
		}
	}
	var out []pc.Event
	for _, e := range evs {
		if e.Measure != pc.MLoad {
			continue
		}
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
			ep.chronic = ep.ended > 0 && e.StartNs-ep.ended < int64(24*time.Hour)
			ep.open, ep.start = true, e.StartNs
			ep.id = fmt.Sprintf("%s|%s|%d", e.Entity, pc.MHung, e.StartNs/int64(time.Minute))
		}
		x := e
		x.ID, x.Measure, x.Class = ep.id, pc.MHung, pc.ClsUnavail
		x.StartNs, x.Chronic, x.Peak = ep.start, ep.chronic, 0
		if e.State == pc.StClean || e.State == pc.StClosed {
			ep.open, ep.ended = false, end
		}
		out = append(out, x)
	}
	return out
}
