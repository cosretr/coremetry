package detect

// fast.go — ağır arızanın hızlı yolu (§2.2a). Etkisi P1 ölçüsünde olan ve
// rastlantıyla açıklanamayan hata dizisi için iki kısaltma: ikinci ihlal
// dakikasından sonra üçüncüsü erken okunabilir ve teyit beklenmez. Hafif
// sapmada sabır değişmez.

import (
	"math"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	sureRun = 3
	// sureMinutes — hatanın süresi: dakikaların oranları toplamı ÷ en yükseği.
	// İki dakikalık sıçrama dakika sınırına nasıl düşerse düşsün 2 verir.
	sureMinutes = 2.25
	rising      = 1.25 // her dakika öncekinden en az bu kat kötü: süre şartı aranmaz
)

// Early — bir sonraki dakikanın erken okunmuş örneği. Eksik olabilir: yalnız
// ihlal kanıtıdır, temiz sayılmaz ve halkaya girmez. Sıfır değeri: okunmadı.
type Early = Sample

// Quick — Decide'ın kararına hızlı yolu ekler. samples ve pool Decide'a
// verilenlerdir; open: olay zaten açık.
//
// Heavy: sondaki ihlal dizisi ağır. Sure: dizi teyitsiz açılacak kadar uzun.
// Past: ağır dizi ateşlemeden bitti; olay yalnız geçmiş kaydı için doğar.
func Quick(measure string, samples []Sample, early Early, v Verdict, pool Pool, open bool) Verdict {
	r, ok := RuleOf(measure)
	if !ok || !r.Tail || !(pool.Calls > 0) || !(pool.Expected > 0) {
		return v
	}
	last := len(samples) - 1
	ended := last > 0 && r.judge(samples[last], v.Threshold) == minClean
	if ended {
		last--
	}
	from := last + 1
	for from > 0 && r.judge(samples[from-1], v.Threshold) == minViolation {
		from--
	}
	run := samples[from : last+1]
	if len(run) == 0 {
		return v
	}
	if ended {
		if v.Heavy = heavy(run, pool); v.Heavy && !open && !v.Fire {
			v.Fire, v.Past, v.Reason, v.Onset = true, true, "", from
			v.Peak = math.Max(v.Peak, peakOf(run))
		}
		return v
	}
	if early.OK && r.judge(early, v.Threshold) == minViolation && early.Failed >= r.MinFailed && !chance(early.Failed, early.Load, 1, pool) {
		run = append(append([]Sample(nil), run...), early)
	}
	v.Heavy = heavy(run, pool)
	if v.Heavy && lasting(run) {
		v.Sure = true
		if !v.Fire {
			v.Fire, v.Reason, v.Onset = true, "", from
			v.Peak = math.Max(v.Peak, peakOf(run))
		}
	}
	return v
}

// NeedPool — havuz kararı değiştirebilir mi: iki ihlal ya da yeni bitmiş tek
// dakikalık ağır dizi.
func NeedPool(samples []Sample, v Verdict) bool {
	n := len(samples)
	return v.Violations >= minRepeat || v.Violations > 0 && n > 1 && problemcore.SevereErrors(samples[n-2].Failed, samples[n-2].Value)
}

// Suspect — erken okumaya değer mi: son iki dakika ağır bir dizi.
func Suspect(measure string, samples []Sample, v Verdict, pool Pool) bool {
	r, ok := RuleOf(measure)
	n := len(samples)
	if !ok || !r.Tail || v.Sure || n < sureRun-1 || !(pool.Calls > 0) || !(pool.Expected > 0) {
		return false
	}
	run := samples[n-(sureRun-1):]
	for _, s := range run {
		if r.judge(s, v.Threshold) != minViolation {
			return false
		}
	}
	return heavy(run, pool)
}

// Linked — bağımlılık olayının hızlı yolu: çağıranın hata olayı açık.
// Çağrının sondaki ihlali rastlantı değilse olay servisle birlikte ateşler, yoksa
// ortak kök bir iki tik geç görünür ve her çağıran ayrı Problem olurdu.
func Linked(measure string, samples []Sample, v Verdict, pool Pool) Verdict {
	r, ok := RuleOf(measure)
	if v.Fire || !ok || !r.Tail || !(pool.Calls > 0) || !(pool.Expected > 0) {
		return v
	}
	from := len(samples)
	for from > 0 && r.judge(samples[from-1], v.Threshold) == minViolation {
		from--
	}
	run := samples[from:]
	if failed, p := unlikely(run, pool); len(run) > 0 && failed >= r.MinFailed && p < maxTailP {
		v.Fire, v.Reason, v.Onset = true, "", from
		v.Peak = math.Max(v.Peak, peakOf(run))
	}
	return v
}

// heavy — dizinin son 5 dakikası P1 ölçüsünde (§2.5) ve olağan oynaklığın dışında.
func heavy(run []Sample, pool Pool) bool {
	run = run[max(0, len(run)-window):]
	failed, p := unlikely(run, pool)
	return failed > 0 && problemcore.SevereErrors(failed, failed/callsOf(run)) && p < maxTailP
}

func callsOf(run []Sample) (n float64) {
	for _, s := range run {
		n += s.Load
	}
	return n
}

// unlikely — dizideki başarısız istek ve bu kadarının rastlantı olasılığı.
func unlikely(run []Sample, pool Pool) (failed, p float64) {
	for _, s := range run {
		failed += s.Failed
	}
	if len(run) == 0 {
		return 0, 1
	}
	spread := math.Min(maxSpread, pool.Spread*window/float64(len(run)))
	return failed, TailNB(failed, pool.Expected/pool.Calls*callsOf(run), spread)
}

func lasting(run []Sample) bool {
	if len(run) < sureRun {
		return false
	}
	sum := 0.0
	for _, s := range run {
		sum += s.Value
	}
	if sum >= sureMinutes*peakOf(run) {
		return true
	}
	end := run[len(run)-sureRun:]
	for i := 1; i < len(end); i++ {
		if end[i].Value < rising*end[i-1].Value {
			return false
		}
	}
	return true
}

func peakOf(run []Sample) float64 {
	p := 0.0
	for _, s := range run {
		p = math.Max(p, s.Value)
	}
	return p
}
