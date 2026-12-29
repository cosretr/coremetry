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
