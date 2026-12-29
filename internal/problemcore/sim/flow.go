package sim

import (
	"math"
	"slices"
)

// Bir akış = bir istek serisi (servis girişi, endpoint, pod ya da çağıran →
// hedef). İstek sayısı Poisson, başarısız sayısı binom, süreler kova sayıları
// (histogram) olarak üretilir; yüzdelik VM'deki gibi kovadan okunur, 5
// dakikalık havuz aynı kovaların toplamıdır.

type fxKind uint8

const (
	fxErr  fxKind = iota // val = etkilenen isteklerin hata oranı
	fxSlow               // val = etkilenen isteklerin süre çarpanı
	fxLoad               // val = yük çarpanı
)

// effect — [from, to) dakikaları (kesirli) arasında akışa uygulanan bozulma.
type effect struct {
	from, to   float64
	kind       fxKind
	val, share float64
}

type flow struct {
	idx      uint64
	rate     float64 // istek/dk, eğri çarpanı 1 iken
	errBase  float64
	med      float64 // ms
	sigma    float64 // log-normal yayılımı
	http4xx  float64 // 0 = seri yok
	flat     bool    // eğri yok
	newborn  bool    // taban yok
	jitter   float64 // dakikalık hata oranının log-normal oynaklığı (ortalama değişmez)
	baseBias float64 // hata tabanının kestirim hatası: taban = errBase × (1 + baseBias)
	hasErr   bool    // hata serisi var
	hasLat   bool    // süre serisi var
	fx       []effect
	one      *outlier
	probs    hist // bozulmasız kova olasılıkları
	q50      float64
	q90      float64
	q95      float64
}

// outlier — tek bir yavaş istek.
type outlier struct {
	minute int
	ms     float64
}

// Kova sınırları 1,5^i ms (i = 0..27, son sınır ≈ 57 sn) + taşma.
const nBuckets = 29

type hist [nBuckets]float64

var bounds = func() (b [nBuckets - 1]float64) {
	v := 1.0
	for i := range b {
		b[i] = v
		v *= 1.5
	}
	return b
}()

func bucketOf(ms float64) int {
	for i, b := range bounds {
		if ms <= b {
			return i
		}
	}
	return nBuckets - 1
}

// addLognormal — kovalara w ağırlığıyla log-normal olasılık ekler.
func (h *hist) addLognormal(med, sigma, w float64) {
	prev, mu := 0.0, math.Log(med)
	for i, b := range bounds {
		c := 0.5 * math.Erfc((mu-math.Log(b))/(sigma*math.Sqrt2))
		h[i] += w * (c - prev)
		prev = c
	}
	h[nBuckets-1] += w * (1 - prev)
}

// quantile — kova içinde geometrik ara değer; boş histogramda ok = false.
func (h *hist) quantile(q float64) (float64, bool) {
	total := 0.0
	for _, c := range h {
		total += c
	}
	if total <= 0 {
		return 0, false
	}
	rank, cum := q*total, 0.0
	for i, c := range h {
		if c > 0 && cum+c >= rank {
			if i == nBuckets-1 {
				break
			}
			lo := bounds[i] / 1.5
			return lo * math.Pow(1.5, (rank-cum)/c), true
		}
		cum += c
	}
	return bounds[nBuckets-2], true
}

func (f *flow) prepare() {
	f.probs.addLognormal(f.med, f.sigma, 1)
	f.q50, _ = f.probs.quantile(0.50)
	f.q90, _ = f.probs.quantile(0.90)
	f.q95, _ = f.probs.quantile(0.95)
}

// seg — bozulmaların sabit kaldığı dakika parçası.
type seg struct {
	n               int
	err, errShare   float64
	slow, slowShare float64
}

// Örnek kanalları: her biri ayrı rastgele dizi.
const (
	chLoad uint64 = iota + 1
	chErr
	chLat
	ch4xx
	chLag
	chJitter
)

// segments — dakikayı bozulma sınırlarından böler ve her parçaya Poisson istek
// sayısı çeker. curve = o dakikanın yük çarpanı.
func (f *flow) segments(dst []seg, seed uint64, minute int, curve float64) []seg {
	r := keyed(seed, f.idx, uint64(int64(minute)), chLoad)
	lo, hi := float64(minute), float64(minute+1)
	var cutBuf [8]float64
	cuts := append(cutBuf[:0], lo, hi)
	for _, e := range f.fx {
		if e.from > lo && e.from < hi {
			cuts = append(cuts, e.from)
		}
		if e.to > lo && e.to < hi {
			cuts = append(cuts, e.to)
		}
	}
	if len(cuts) > 2 {
		slices.Sort(cuts)
	}
	for i := 1; i < len(cuts); i++ {
		a, b := cuts[i-1], cuts[i]
		if b <= a {
			continue
		}
		s, load := seg{}, 1.0
		for _, e := range f.fx {
			if e.from > a || e.to < b {
				continue
			}
			switch e.kind {
			case fxErr:
				s.err, s.errShare = e.val, e.share
			case fxSlow:
				s.slow, s.slowShare = e.val, e.share
			case fxLoad:
				load = e.val
			}
		}
		s.n = r.poisson(f.rate * curve * load * (b - a))
		dst = append(dst, s)
	}
	return dst
}

func (f *flow) failed(segs []seg, seed uint64, minute int) int {
	r := keyed(seed, f.idx, uint64(int64(minute)), chErr)
	k, base := 0, f.errBase
	if f.jitter > 0 {
		j := keyed(seed, f.idx, uint64(int64(minute)), chJitter)
		base = min(1, base*math.Exp(f.jitter*j.normal()-f.jitter*f.jitter/2))
	}
	for _, s := range segs {
		k += r.binomial(s.n, base*(1-s.errShare)+s.err*s.errShare)
	}
	return k
}

// addLatency — dakikanın kova sayılarını h'ye ekler.
func (f *flow) addLatency(h *hist, segs []seg, seed uint64, minute int) {
	r := keyed(seed, f.idx, uint64(int64(minute)), chLat)
	for _, s := range segs {
		p := &f.probs
		if s.slowShare > 0 {
			var m hist
			for i, v := range f.probs {
				m[i] = v * (1 - s.slowShare)
			}
			m.addLognormal(f.med*s.slow, f.sigma, s.slowShare)
			p = &m
		}
		rem, left := s.n, 1.0
		for i, v := range p {
			if rem == 0 {
				break
			}
			if v < 1e-12 {
				continue
			}
			k := rem
			if i < nBuckets-1 && v < left {
				k = r.binomial(rem, v/left)
			}
			h[i] += float64(k)
			rem -= k
			left -= v
		}
	}
	if f.one != nil && f.one.minute == minute {
		h[bucketOf(f.one.ms)]++
	}
}
