package problemdetect

// carry.go — açık olayların lider devri. Uzun süren arızanın sağlam geçmişi
// VM'de kalmaz (oynaklık 2–3 gün, taban 7 gün okunur): yeni lider onu kendi
// okumasıyla yargılayamaz. Önceki liderin tuttuğu son taban ve oynaklık bu
// yüzden olayın kimliğiyle birlikte gider.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const opensMost = 1000 // devredilen açık olay

// Open — devredilen açık olay. Yük olaylarının hepsi Carry.Loads'tadır; bir
// günden eskiler, eski yükleri VM'den okunamayabileceği için burada da bulunur.
type Open struct {
	ID string `json:"i"`
	// Fam — servis ve rota olayında yargılandığı ailenin adı.
	Fam string `json:"f,omitempty"`
	// Base, Spread — serinin son sağlam tabanı ve oynaklığı; boş: bilinmiyor.
	// Yükte günün saatine göre (UTC) 24 taban, 0 = bilinmiyor.
	Base    []float64 `json:"b,omitempty"`
	Spread  *float64  `json:"v,omitempty"`
	Pending bool      `json:"p,omitempty"` // mutlak kural açtı
}

// heldFam — olayın serisinin held anahtarındaki aile; ok false: bilinmiyor.
func (d *Detector) heldFam(key epKey, ep *episode) (fam int, ok bool) {
	switch {
	case key.measure == pc.MDepErr || key.measure == pc.MDepLat:
		id, _, _ := strings.Cut(key.sub, "@")
		i := slices.IndexFunc(d.deps, func(f *depFam) bool { return f.f.ID == id })
		return len(d.fams) + i, i >= 0
	case key.measure == pc.MLag:
		return 0, true
	}
	return ep.fam, ep.fam >= 0 && (key.red() || strings.HasPrefix(key.ent, endpointPrefix))
}

// carryOpens — Problem açabilen ölçülerin ve bir günden eski yükün açık
// olayları, en eskiler önce.
func (d *Detector) carryOpens() []Open {
	type open struct {
		Open
		start int64
	}
	var l []open
	for k, ep := range d.eps {
		old := k.measure == pc.MLoad && ep.fam >= 0 && ep.start/int64(time.Second) <= d.lv.closed-daySec
		if !ep.open || !opensAlone(k.measure) && !old {
			continue
		}
		x := open{Open{ID: ep.id, Pending: ep.pending}, ep.start}
		if fam, ok := d.heldFam(k, ep); ok {
			switch {
			case k.red():
				x.Fam = d.fams[fam].pin.ID
			case fam >= d.epBase():
				x.Fam = d.fams[fam-d.epBase()].pin.ID
			}
			if s, ok := d.series(k, ep); ok && d.held[s.name] != nil {
				h := d.held[s.name]
				if v, ok := h.refs[refKey{s.err, fam, -1}]; ok {
					if x.Base = []float64{digits(v[0])}; v[1] != 0 {
						x.Base = append(x.Base, digits(v[1]))
					}
				}
				if v, ok := h.spreads[fam]; ok && s.err {
					v = digits(v)
					x.Spread = &v
				}
			}
		}
		if old {
			x.Base = make([]float64, 24)
			for rk, v := range ep.loads {
				if rk.fam == ep.fam {
					x.Base[rk.hour] = digits(v)
				}
			}
		}
		l = append(l, x)
	}
	slices.SortFunc(l, func(a, b open) int { return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.ID, b.ID)) })
	var out []Open
	for _, x := range l[:min(len(l), opensMost)] {
		out = append(out, x.Open)
	}
	return out
}

// digits — 4 anlamlı basamak: saatlik küçük oynama dizini yeniden yazdırmasın.
func digits(v float64) float64 {
	v, _ = strconv.ParseFloat(strconv.FormatFloat(v, 'g', 4, 64), 64)
	return v
}

// resumeOpens — önceki liderin açık olayları; tabanı ve oynaklığı gelen olay
// geçmişin okunmasını beklemeden yargılanır.
func (d *Detector) resumeOpens(l []Open, now time.Time) {
	var ids []string
	for _, x := range l {
		if k, _, ok := parseID(x.ID); ok && (opensAlone(k.measure) || k.measure == pc.MLoad) {
			ids = append(ids, x.ID)
		}
	}
	d.Adopt(ids, now)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, x := range l {
		key, _, _ := parseID(x.ID)
		ep := d.eps[key]
		if ep == nil || !ep.open || ep.id != x.ID || ep.adopted == 0 {
			continue
		}
		if x.Pending && key.red() && key.measure == pc.MErr {
			ep.pending, ep.last.Opens = true, false
		}
		if i := slices.IndexFunc(d.fams, func(f *family) bool { return f.pin.ID == x.Fam }); i >= 0 {
			if ep.fam = i; !key.red() {
				ep.fam = d.epID(i)
			}
		}
		if key.measure == pc.MLoad && ep.fam >= 0 && len(x.Base) == 24 {
			ep.loads = map[refKey]float64{}
			for h, v := range x.Base {
				if v > 0 {
					ep.loads[refKey{fam: ep.fam, hour: h}] = v
				}
			}
		}
		fam, ok := d.heldFam(key, ep)
		s, tabled := d.series(key, ep)
		if !ok || !tabled {
			continue
		}
		d.hold(s.name)
		h := d.held[s.name]
		if n := len(x.Base); n > 0 && n <= 2 && slices.Min(x.Base) >= 0 {
			var v [2]float64
			copy(v[:], x.Base)
			h.refs[refKey{s.err, fam, -1}] = v
		}
		if x.Spread != nil && *x.Spread >= 0 && s.err {
			h.spreads[fam] = *x.Spread
		}
	}
}
