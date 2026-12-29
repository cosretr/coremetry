package detect

// decide.go — ortak tespit kuralı (§2.2). ml/impact_rule.go'dan kopyalandı;
// geçiş bitene kadar ml kendi kopyasını kullanır. Kaynağa göre iki ek var:
// hata ölçülerinde havuz + Poisson güven şartı ve sondan temiz dakika sayacı.

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	window        = 5 // karar penceresi: son N bir dakikalık örnek
	minViolations = 3 // penceredeki asgari ihlal
	stepSec       = 60

	// maxTailP — hata artışının rastlantı sayılmadığı üst olasılık (§2.2, öneri).
	maxTailP = 1e-6

	// Tabanı olmayan servisin mutlak kuralı (§2.2, karar 4).
	absErrRate   = 0.20
	absMinFailed = 30

	minuteLoad      = 10   // istek/dk; servis, endpoint ve bağımlılık için ortak
	endpointMinPart = 0.01 // endpoint'in servis yükündeki asgari payı
)

// Yalnız kanıt olan ek ölçüler (§2.3). problemcore sabit listesinde adları yok.
const (
	MSlowShare = "slow_share" // yavaş istek payı, 0..1
	M4xx       = "ratio_4xx"  // 4xx payı, 0..1
)

var rules = map[string]Rule{
	problemcore.MErr:    {Rel: 1.5, Abs: 0.01, Floor: 0.01, MinLoad: minuteLoad, MinFailed: 5, Pooled: true, Tail: true},
	problemcore.MDepErr: {Rel: 1.5, Abs: 0.01, Floor: 0.01, MinLoad: minuteLoad, MinFailed: 5, Pooled: true, Tail: true},
	problemcore.MMedian: {Rel: 1.5, Abs: 100, MinLoad: minuteLoad, Pooled: true},
	problemcore.MP90:    {Rel: 2, Abs: 1000, MinLoad: minuteLoad, Pooled: true},
	// DB p95'i. HTTP bağımlılığının süresi servis kuralıyla (MMedian, MP90) yargılanır.
	problemcore.MDepLat: {Rel: 2, Abs: 100, MinLoad: minuteLoad, Pooled: true},
	// Yalnız eşik yarısı; Problem açan lag kararı Lag'dedir (erime şartı orada).
	problemcore.MLag: {Rel: 2, Floor: 1000},
	MSlowShare:       {Rel: 3, Abs: 0.02, Floor: 0.02, MinLoad: minuteLoad},
	M4xx:             {Rel: 3, Abs: 0.05, Floor: 0.05, MinLoad: minuteLoad},
}

// RuleOf — ölçünün eşik kuralı; kuralı olmayan ölçüde ok = false.
func RuleOf(measure string) (Rule, bool) {
	r, ok := rules[measure]
	return r, ok
}

// threshold — ihlal eşiği. Negatif ya da NaN taban 0 sayılır.
func (r Rule) threshold(base float64) float64 {
	if math.IsNaN(base) || base < 0 {
		base = 0
	}
	return math.Max(r.Floor, math.Max(base*r.Rel, base+r.Abs))
}

type minuteState uint8

const (
	minBlind   minuteState = iota // ölçülmedi
	minUnclear                    // eşiğin üstünde ama yük az: ne ihlal ne temiz
	minClean
	minViolation
)

func (r Rule) judge(s Sample, thr float64) minuteState {
	switch {
	case !measured(s):
		return minBlind
	case s.Value < thr:
		return minClean
	case r.MinLoad > 0 && !(s.Load >= r.MinLoad):
		return minUnclear
	}
	return minViolation
}

// unclear — pencerede yük azlığından yargılanamayan yüksek dakika var.
func (r Rule) unclear(samples []Sample, thr float64) bool {
	return slices.ContainsFunc(samples[max(0, len(samples)-window):], func(s Sample) bool { return r.judge(s, thr) == minUnclear })
}

func measured(s Sample) bool { return s.OK && !math.IsNaN(s.Value) }

func newVerdict() Verdict { return Verdict{Onset: -1, PValue: 1} }

// Decide — ölçünün kararı. samples zaman sırasında (en eski → en yeni) bir
// dakikalık örnekler; karar son 5 örnekten çıkar. Taban yeterliliğine çağıran
// bakar: tabanı olmayan servis DecideAbsolute ile yargılanır.
//
// Hata ölçülerinde üç şart birlikte: 5'te 3 ihlal, havuz oranı ≥ eşik, havuzdaki
// başarısız sayı ≥ MinFailed ve Poisson p < 1e-6. Açık hata olayı penceredeki
// tek ihlalle uzar; Observed en yeni dakikadır. Tam ölçülmüş pencerenin havuzu
// eşiğin altındaysa pencere temizdir (Clear), tek tek dakikalar aşsa da. Yanıt
// süresinde açılış da uzatma da havuzu ister; Observed havuz yüzdeliğidir.
func Decide(measure string, samples []Sample, base float64, pool Pool) Verdict {
	rule, ok := RuleOf(measure)
	if !ok {
		v := newVerdict()
		v.Reason = "bilinmeyen ölçü"
		return v
	}
	v := rule.decideWindow(samples, rule.threshold(base))
	if !rule.Pooled {
		return v
	}
	poolOK := pool.OK && !math.IsNaN(pool.Value)
	over := poolOK && pool.Value >= v.Threshold
	if !rule.Tail {
		if poolOK {
			v.Observed = pool.Value
		}
		v.Hold = over && v.Violations >= minViolations
	} else if poolOK {
		v.PValue = TailP(pool.Failed, pool.Expected)
		if !over && v.Measured >= window && !rule.unclear(samples, v.Threshold) {
			// Beş ölçülmüş dakikanın toplamı eşiğin altında: tek başarısız isteğin
			// eşiği aştırdığı az trafikli dakika kapanışı geciktirmez.
			v.Clear, v.CleanRun = true, max(v.CleanRun, window)
		}
	}
	if !v.Fire {
		return v
	}
	switch {
	case !poolOK:
		v.Reason = "5 dakikalık havuz ölçülemedi"
	case !over:
		v.Reason = "5 dakikalık havuz değeri eşiğin altında"
	case !rule.Tail:
	case !(pool.Failed >= rule.MinFailed):
		v.Reason = "başarısız istek sayısı az"
	case !(pool.Expected > 0):
		v.Reason = "beklenen hata sayısı bilinmiyor"
	case !(v.PValue < maxTailP):
		v.Reason = "artış rastlantıyla açıklanabilir"
	}
	v.Fire = v.Reason == ""
	return v
}

// decideWindow — 5'te 3 kuralı, havuzsuz.
func (r Rule) decideWindow(samples []Sample, thr float64) Verdict {
	v := newVerdict()
	v.Threshold = thr
	last, unclear := minBlind, 0
	for i := max(0, len(samples)-window); i < len(samples); i++ {
		st := r.judge(samples[i], thr)
		if st == minBlind {
			continue
		}
		v.Measured++
		v.Observed, last = samples[i].Value, st
		switch st {
		case minUnclear:
			unclear++
		case minViolation:
			v.Violations++
			if v.Onset < 0 {
				v.Onset = i
			}
			v.Peak = math.Max(v.Peak, samples[i].Value)
		}
	}
	v.CleanRun = cleanRun(samples, func(s Sample) minuteState { return r.judge(s, thr) })
	switch {
	case v.Measured == 0:
		v.Reason = "ölçüm yok"
	case v.Violations >= minViolations && last == minViolation:
		v.Fire = true
	case v.Violations >= minViolations:
		v.Reason = "son örnek eşiğin altında (düzeliyor)"
	case v.Violations == 0 && unclear > 0:
		v.Reason = "eşiğin üstünde ama yük az (karar verilemez)"
	case v.Violations == 0 && v.Measured >= window:
		v.Clear = true
		v.Reason = "pencere temiz"
	default:
		v.Reason = fmt.Sprintf("ihlal %d/%d, en az %d gerekir", v.Violations, window, minViolations)
	}
	v.Hold = v.Violations > 0
	return v
}

// cleanRun — son ÖLÇÜLMÜŞ dakikadan geriye art arda temiz dakika. Sondaki
// ölçülmemiş dakikalar atlanır (Event.LastNs de son ölçülmüş dakikadır); aradaki
// boşluk sayımı keser.
func cleanRun(samples []Sample, judge func(Sample) minuteState) int {
	i := len(samples) - 1
	for i >= 0 && !measured(samples[i]) {
		i--
	}
	n := 0
	for ; i >= 0 && judge(samples[i]) == minClean; i-- {
		n++
	}
	return n
}

// DecideAbsolute — tabanı olmayan servisin kuralı: havuzda hata ≥ %20 ve ≥ 30
// başarısız istek. Dakika örneği görmez: Onset −1, Violations 0; Measured ve
// temizken CleanRun havuzun 5 dakikasıdır. Az başarısız istekli yüksek oran
// olayı ne açar ne kapatır.
func DecideAbsolute(pool Pool) Verdict {
	v := newVerdict()
	v.Threshold = absErrRate
	if !pool.OK || math.IsNaN(pool.Value) || !(pool.Calls > 0) {
		v.Reason = "ölçüm yok"
		return v
	}
	v.Measured, v.Observed = window, pool.Value
	switch {
	case pool.Value < absErrRate:
		v.Clear, v.CleanRun = true, window
		v.Reason = "havuz temiz"
	case !(pool.Failed >= absMinFailed):
		v.Reason = "başarısız istek sayısı az"
	default:
		v.Fire, v.Hold, v.Peak = true, true, pool.Value
	}
	return v
}

// Emit — karar bu tik olay yazar mı: yeni ateşleme ya da açık olayın uzatması.
func Emit(v Verdict, open bool) bool { return v.Fire || (open && v.Hold) }

// RunStart — olayın başlangıcı (unix ns): ilk ihlal dakikasının başı. end =
// pencerenin bitişi, n = örnek sayısı, onset = ihlalin indisi (−1 → en yeni
// dakika). Açık olayın başlangıcı (0 = yok) daha erkense o kalır.
func RunStart(end time.Time, n, onset int, openStartNs int64) int64 {
	started := (end.Unix() - stepSec) * 1e9
	if onset >= 0 {
		started = (end.Unix() - int64(n-onset)*stepSec) * 1e9
	}
	if openStartNs > 0 && openStartNs < started {
		return openStartNs
	}
	return started
}

// EndpointEligible — endpoint yargılanır mı (istek/dk): ≥ 10 istek ve servis
// yükünün ≥ %1'i. Servis yükü bilinmiyorsa (≤ 0) yalnız ilk şart aranır.
func EndpointEligible(routeLoad, serviceLoad float64) bool {
	if !(routeLoad >= minuteLoad) {
		return false
	}
	return !(serviceLoad > 0) || routeLoad >= serviceLoad*endpointMinPart
}
