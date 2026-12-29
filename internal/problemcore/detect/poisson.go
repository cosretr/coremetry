package detect

import "math"

// TailP — tek kuyruk Poisson P(X ≥ failed | λ = expected). Düzenlenmiş alt eksik
// gama P(failed, λ) olarak hesaplanır: tam sayıda Poisson kuyruğunun kendisidir,
// sayaç artışının kesirli değerlerinde aradaki değeri verir. Beklenti
// bilinmiyorsa (≤ 0, NaN) 1 döner: bilinmeyen taban kanıt değildir.
func TailP(failed, expected float64) float64 {
	if !(failed > 0) || !(expected > 0) || math.IsInf(expected, 1) {
		return 1
	}
	if math.IsInf(failed, 1) {
		return 0
	}
	const eps, maxIter = 1e-14, 1_000_000
	a, x := failed, expected
	lg, _ := math.Lgamma(a)
	scale := math.Exp(a*math.Log(x) - x - lg)
	if x < a+1 { // seri
		term := 1 / a
		sum := term
		for n := 1; n < maxIter && term > sum*eps; n++ {
			term *= x / (a + float64(n))
			sum += term
		}
		return math.Min(1, sum*scale)
	}
	// Üst kuyruk için sürekli kesir (Lentz); P = 1 − Q.
	const tiny = 1e-300
	b := x + 1 - a
	c, d := 1/tiny, 1/b
	h := d
	for i := 1; i < maxIter; i++ {
		an := -float64(i) * (float64(i) - a)
		b += 2
		if d = an*d + b; math.Abs(d) < tiny {
			d = tiny
		}
		if c = b + an/c; math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		h *= d * c
		if math.Abs(d*c-1) < eps {
			break
		}
	}
	return math.Max(0, math.Min(1, 1-scale*h))
}

// maxSpread — oynaklık tavanı: geçmişi ne kadar oynak olursa olsun beklenenin
// yaklaşık 14 katı hata olaydır.
const maxSpread = 1

// minSpreadPools — oynaklık kestirimi için asgari geçmiş havuz (yaklaşık 1 gün).
const minSpreadPools = 250

// Spread — geçmiş havuzlardan fazla oynaklık: varyans = E + Spread × E². Sapma
// örnek ortalamasından değil tabandan ölçülür; taban kestirim hatası da girer.
// Bilinen arıza dönemlerini çağıran çıkarır. Geçmiş yetmiyorsa 0.
func Spread(past []Pool) float64 {
	n, num, den := 0, 0.0, 0.0
	for _, p := range past {
		if !p.OK || !(p.Expected > 0) || !(p.Failed >= 0) {
			continue
		}
		n++
		d := p.Failed - p.Expected
		num += d*d - p.Expected
		den += p.Expected * p.Expected
	}
	if n < minSpreadPools {
		return 0
	}
	return math.Max(0, math.Min(maxSpread, num/den))
}

// TailNB — TailP'nin fazla oynaklıklı hâli: ortalaması expected, varyansı
// expected + spread × expected² olan negatif binomun üst kuyruğu. spread 0 → TailP.
func TailNB(failed, expected, spread float64) float64 {
	if !(spread > 1e-6) || !(failed > 0) || !(expected > 0) || math.IsInf(expected, 1) || math.IsInf(failed, 1) {
		return TailP(failed, expected)
	}
	r := 1 / spread
	return regBeta(expected/(expected+r), failed, r)
}

// regBeta — düzenlenmiş eksik beta I_x(a, b), Lentz sürekli kesri.
func regBeta(x, a, b float64) float64 {
	if x > (a+1)/(a+b+2) {
		return 1 - regBeta(1-x, b, a)
	}
	lab, _ := math.Lgamma(a + b)
	la, _ := math.Lgamma(a)
	lb, _ := math.Lgamma(b)
	front := math.Exp(lab-la-lb+a*math.Log(x)+b*math.Log1p(-x)) / a
	const tiny, eps, maxIter = 1e-300, 1e-14, 100_000
	guard := func(v float64) float64 {
		if math.Abs(v) < tiny {
			return tiny
		}
		return v
	}
	c, d := 1.0, 1/guard(1-(a+b)*x/(a+1))
	h := d
	for i := 1; i < maxIter; i++ {
		m := float64(i)
		even := m * (b - m) * x / ((a + 2*m - 1) * (a + 2*m))
		d = 1 / guard(1+even*d)
		c = guard(1 + even/c)
		h *= d * c
		odd := -(a + m) * (a + b + m) * x / ((a + 2*m) * (a + 2*m + 1))
		d = 1 / guard(1+odd*d)
		c = guard(1 + odd/c)
		h *= d * c
		if math.Abs(d*c-1) < eps {
			break
		}
	}
	return math.Max(0, math.Min(1, front*h))
}
