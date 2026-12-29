package sim

import "math"

// rng — splitmix64. Her örnek kendi anahtarından (tohum, akış, dakika, kanal)
// türediği için okuma sırası sonucu değiştirmez ve World kilitsiz okunur.
type rng struct{ s uint64 }

func mix(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ x>>31
}

func keyed(parts ...uint64) rng {
	h := uint64(0x9e3779b97f4a7c15)
	for _, p := range parts {
		h = mix(h ^ mix(p+0x9e3779b97f4a7c15))
	}
	return rng{h}
}

// float — (0, 1) açık aralığında.
func (r *rng) float() float64 {
	r.s += 0x9e3779b97f4a7c15
	return (float64(mix(r.s)>>11) + 0.5) / (1 << 53)
}

// normal — Box-Muller.
func (r *rng) normal() float64 {
	return math.Sqrt(-2*math.Log(r.float())) * math.Cos(2*math.Pi*r.float())
}

func lgamma(x float64) float64 {
	v, _ := math.Lgamma(x)
	return v
}

// poisson — küçük λ'da Knuth, büyükte Hörmann PTRS (ikisi de kesin yöntem).
func (r *rng) poisson(lam float64) int {
	if lam <= 0 {
		return 0
	}
	if lam < 10 {
		limit, p := math.Exp(-lam), r.float()
		k := 0
		for p > limit {
			p *= r.float()
			k++
		}
		return k
	}
	b := 0.931 + 2.53*math.Sqrt(lam)
	a := -0.059 + 0.02483*b
	invAlpha := 1.1239 + 1.1328/(b-3.4)
	vr := 0.9277 - 3.6224/(b-2)
	logLam := math.Log(lam)
	for {
		u, v := r.float()-0.5, r.float()
		us := 0.5 - math.Abs(u)
		k := math.Floor((2*a/us+b)*u + lam + 0.43)
		if us >= 0.07 && v <= vr {
			return int(k)
		}
		if k < 0 || (us < 0.013 && v > us) {
			continue
		}
		if math.Log(v*invAlpha/(a/(us*us)+b)) <= k*logLam-lam-lgamma(k+1) {
			return int(k)
		}
	}
}

// binomial — küçük n·p'de ters çevirme, büyükte Hörmann BTRS.
func (r *rng) binomial(n int, p float64) int {
	switch {
	case n <= 0 || p <= 0:
		return 0
	case p >= 1:
		return n
	case p > 0.5:
		return n - r.binomial(n, 1-p)
	}
	nf, q := float64(n), 1-p
	if nf*p < 10 {
		prob := math.Exp(nf * math.Log1p(-p))
		u, k := r.float(), 0
		for u > prob && k < n {
			u -= prob
			prob *= p / q * float64(n-k) / float64(k+1)
			k++
		}
		return k
	}
	spq := math.Sqrt(nf * p * q)
	b := 1.15 + 2.53*spq
	a := -0.0873 + 0.0248*b + 0.01*p
	c := nf*p + 0.5
	vr := 0.92 - 4.2/b
	alpha := (2.83 + 5.1/b) * spq
	lpq := math.Log(p / q)
	m := math.Floor((nf + 1) * p)
	h := lgamma(m+1) + lgamma(nf-m+1)
	for {
		u, v := r.float()-0.5, r.float()
		us := 0.5 - math.Abs(u)
		k := math.Floor((2*a/us+b)*u + c)
		if us >= 0.07 && v <= vr {
			return int(k)
		}
		if k < 0 || k > nf {
			continue
		}
		if math.Log(v*alpha/(a/(us*us)+b)) <= h-lgamma(k+1)-lgamma(nf-k+1)+(k-m)*lpq {
			return int(k)
		}
	}
}
