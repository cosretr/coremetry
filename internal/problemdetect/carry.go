package problemdetect

// carry.go — açık olayların lider devri. Uzun süren arızanın sağlam geçmişi
// VM'de kalmaz (oynaklık 2–3 gün, taban 7 gün okunur): yeni lider onu kendi
// okumasıyla yargılayamaz. Önceki liderin tuttuğu son taban ve oynaklık bu
// yüzden olayın kimliğiyle birlikte gider.

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	opensMost = 1000 // devredilen açık olay
	dayBand   = 0.1  // saatlik taban sonuncudan bundan çok ayrılıyorsa gün taşınır
)

// Open — devredilen açık olay. Yük olaylarının hepsi Carry.Loads'tadır; bir
// günden eskiler, eski yükleri VM'den okunamayabileceği için burada da bulunur.
type Open struct {
	ID string `json:"i"`
	// Fam — servis ve rota olayında yargılandığı ailenin adı.
	Fam string `json:"f,omitempty"`
	// Base, Spread — serinin son sağlam tabanı ve oynaklığı; boş: bilinmiyor.
	// Yükte günün saatine göre (UTC) 24 taban, 0 = bilinmiyor.
	Base   []float64 `json:"b,omitempty"`
	Spread *float64  `json:"v,omitempty"`
	// Day — hata ve sürede olağan gün içinde değişiyorsa günün saatine göre (UTC)
	// aynı tabanlar; −1 = bilinmiyor, Base geçerlidir.
	Day [][]float64 `json:"d,omitempty"`
	// Flat — Day yokken Base'in geçerli olduğu bilinen saatler (bit = UTC saati).
	// Kalanı bilinmiyor: yeni lider orada kendi okuduğunu kullanır.
	Flat    uint32 `json:"h,omitempty"`
	Pending bool   `json:"p,omitempty"` // mutlak kural açtı
	Unread  bool   `json:"u,omitempty"` // mutlak kural ateşledi, olağan okunmamıştı: henüz Problem açmıyor
}

// Shorten — yer darsa bir adım kısalır. Sıra: eski yük olayları (tek başına
// Problem açmaz), en genç olayların saatlik tabanı, en genç olaylar, en genç yük
// kimlikleri, en eski seviyeler. false: kısalacak bir şey kalmadı.
func (c *Carry) Shorten() bool {
	alone := slices.IndexFunc(c.Opens, func(x Open) bool { return !x.alone() })
	if alone < 0 {
		alone = len(c.Opens)
	}
	var day []int
	for i, x := range c.Opens {
		if x.Day != nil {
			day = append(day, i)
		}
	}
	switch n := len(c.Opens); {
	case n > alone:
		c.Opens = c.Opens[:max(alone, n*3/4)]
	case len(day) > 0:
		c.Opens = slices.Clone(c.Opens)
		for _, i := range day[len(day)*3/4:] {
			c.Opens[i].Day = nil
		}
	case n > 0:
		c.Opens = c.Opens[:n*3/4]
	case len(c.Loads) > 0:
		c.Loads = c.Loads[:len(c.Loads)*3/4]
	case len(c.Levels) > 0:
		c.Levels = c.Levels[:len(c.Levels)*3/4]
	default:
		return false
	}
	return true
}

// alone — olay tek başına Problem açabilir.
func (x Open) alone() bool {
	k, _, ok := parseID(x.ID)
	return ok && opensAlone(k.measure)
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
// olayları: önce Problem açabilenler, içinde en eskiler önce.
func (d *Detector) carryOpens() []Open {
	type open struct {
		Open
		start int64
		load  int
	}
	var l []open
	for k, ep := range d.eps {
		old := k.measure == pc.MLoad && ep.fam >= 0 && ep.start/int64(time.Second) <= d.lv.closed-daySec
		if !ep.open || !opensAlone(k.measure) && !old {
			continue
		}
		x := open{Open{ID: ep.id, Pending: ep.abs, Unread: ep.pending}, ep.start, 0}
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
					x.Day, x.Flat = h.day(s.err, fam, v, len(x.Base))
				}
				if v, ok := h.spreads[fam]; ok && s.err {
					v = digits(v)
					x.Spread = &v
				}
			}
		}
		if old {
			x.load = 1
			x.Base = make([]float64, 24)
			for rk, v := range ep.loads {
				if rk.fam == ep.fam {
					x.Base[rk.hour] = digits(v)
				}
			}
		}
		l = append(l, x)
	}
	slices.SortFunc(l, func(a, b open) int {
		return cmp.Or(a.load-b.load, cmp.Compare(a.start, b.start), cmp.Compare(a.ID, b.ID))
	})
	var out []Open
	for _, x := range l[:min(len(l), opensMost)] {
		out = append(out, x.Open)
	}
	return out
}

// day — serinin saatlik tabanları, ilk n ölçü; hepsi last'a yakınsa yalnız
// bilinen saatler (flat).
func (h *held) day(err bool, fam int, last [2]float64, n int) (out [][]float64, flat uint32) {
	out, wavy := make([][]float64, n), false
	for i := range out {
		out[i] = slices.Repeat([]float64{-1}, 24)
		least := 0.0
		if err {
			least = floorRate
		}
		for hour := range out[i] {
			if v, ok := h.refs[refKey{err, fam, hour}]; ok {
				out[i][hour] = digits(v[i])
				flat |= 1 << hour
				usual := max(last[i], least)
				wavy = wavy || math.Abs(max(v[i], least)-usual) > dayBand*usual
			}
		}
	}
	if !wavy {
		return nil, flat
	}
	return out, 0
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
			ep.abs, ep.pending, ep.last.Opens = true, x.Unread, !x.Unread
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
			for hour := range 24 {
				if x.Flat&(1<<hour) != 0 {
					h.refs[refKey{s.err, fam, hour}] = v
				}
			}
			if len(x.Day) == n && !slices.ContainsFunc(x.Day, func(l []float64) bool { return len(l) != 24 }) {
				for hour := range 24 {
					for i := range x.Day {
						v[i] = x.Day[i][hour]
					}
					if slices.Min(v[:n]) >= 0 {
						h.refs[refKey{s.err, fam, hour}] = v
					}
				}
			}
		}
		if x.Spread != nil && *x.Spread >= 0 && s.err {
			h.spreads[fam] = *x.Spread
		}
	}
}
