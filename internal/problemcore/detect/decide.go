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
	minRepeat     = 2 // önceki pencere de bozuksa yeten ihlal
	stepSec       = 60

	// maxTailP — hata artışının rastlantı sayılmadığı üst olasılık (§2.2, öneri).
	maxTailP = 1e-6

	// chanceP — bundan olası sapma tek başına ihlal kanıtı değildir: temiz dakika
	// sayımında rastlantı sayılır.
	chanceP = 1e-3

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

// Threshold — ölçünün o tabandaki ihlal eşiği; bilinmeyen ölçüde +Inf.
func Threshold(measure string, base float64) float64 {
	r, ok := rules[measure]
	if !ok {
		return math.Inf(1)
	}
	return r.threshold(base)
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

// unclear — pencerede yük azlığından yargılanamayan ve rastlantıyla da
// açıklanamayan yüksek dakika var.
func (r Rule) unclear(samples []Sample, thr float64, pool Pool) bool {
	return slices.ContainsFunc(samples[max(0, len(samples)-window):], func(s Sample) bool {
		return r.judge(s, thr) == minUnclear && !(pool.Calls > 0 && chance(s.Failed, s.Load, 1, pool))
	})
}

func measured(s Sample) bool { return s.OK && !math.IsNaN(s.Value) }

func newVerdict() Verdict { return Verdict{Onset: -1, PValue: 1} }

// Decide — ölçünün kararı. samples zaman sırasında (en eski → en yeni) bir
// dakikalık örnekler; karar son 5 örnekten çıkar. Taban yeterliliğine çağıran
// bakar: tabanı olmayan servis DecideAbsolute ile yargılanır.
//
// Hata ölçülerinde üç şart birlikte: 5'te 3 ihlal, havuz oranı ≥ eşik, havuzdaki
// başarısız sayı ≥ MinFailed ve kuyruk olasılığı p < 1e-6 (TailNB; Pool.Spread
// 0 ise Poisson). Aralıklı arıza için ikinci yol: 5'te 2 ihlal, ama önceki 5
// dakikanın havuzu da aynı üç şartı sağlıyor (samples en az 10 dakika ister).
// Açık hata olayı penceredeki tek ihlalle uzar; Observed en yeni dakikadır. Tam
// ölçülmüş pencerenin havuzu eşiğin altındaysa pencere temizdir (Clear), tek tek
// dakikalar aşsa da. Yanıt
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
		v.PValue = TailNB(pool.Failed, pool.Expected, pool.Spread)
		if pool.Calls > 0 {
			v.CleanRun = rule.tailCleanRun(samples, v.Threshold, pool)
		}
		if on := rule.repeating(samples, v, pool); on >= 0 {
			v.Fire, v.Reason, v.Onset = true, "", on
		}
		if !over && v.Measured >= window && !rule.unclear(samples, v.Threshold, pool) {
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

// chance — k dakikadaki sapma serinin olağan oynaklığıyla açıklanabilir mi.
// Spread 5 dakikalık havuzdandır; kısa pencerenin oynaklığı orantıyla büyür.
func chance(failed, calls, k float64, pool Pool) bool {
	return TailNB(failed, pool.Expected/pool.Calls*calls, math.Min(maxSpread, pool.Spread*window/k)) >= chanceP
}

// tailCleanRun — cleanRun'ın güven şartlı hâli. Sondan k dakika temizdir: her
// biri eşiğin altında ya da rastlantı, toplamları da öyle. Sıçramadan sonraki tek
// rastlantı hatası teyidi ve kapanışı bozmaz.
func (r Rule) tailCleanRun(samples []Sample, thr float64, pool Pool) int {
	i := len(samples) - 1
	for i >= 0 && !measured(samples[i]) {
		i--
	}
	n, run, calls, failed := 0, 0, 0.0, 0.0
	for ; i >= 0; i-- {
		s := samples[i]
		st := r.judge(s, thr)
		if st == minBlind || (st != minClean && !chance(s.Failed, s.Load, 1, pool)) {
			break
		}
		run++
		calls, failed = calls+s.Load, failed+s.Failed
		if failed < thr*calls || chance(failed, calls, float64(run), pool) {
			n = run
		}
	}
	return n
}

// repeating — aralıklı arıza: bu pencerede yalnız 2 ihlal var ama önceki 5
// dakikanın havuzu da eşiğin üstünde ve rastlantı değil. İlk ihlalin indisi;
// yoksa −1. Bu pencerenin şartlarına Decide bakar.
func (r Rule) repeating(samples []Sample, v Verdict, pool Pool) int {
	last := len(samples) - 1
	if v.Fire || v.Violations < minRepeat || !(pool.Calls > 0) || len(samples) < 2*window || r.judge(samples[last], v.Threshold) != minViolation {
		return -1
	}
	on, calls, failed := -1, 0.0, 0.0
	for i := last - 2*window + 1; i <= last-window; i++ {
		switch r.judge(samples[i], v.Threshold) {
		case minBlind:
			continue
		case minViolation:
			if on < 0 {
				on = i
			}
		}
		calls, failed = calls+samples[i].Load, failed+samples[i].Failed
	}
	if on < 0 || failed < r.MinFailed || failed < v.Threshold*calls ||
		TailNB(failed, pool.Expected/pool.Calls*calls, pool.Spread) >= maxTailP {
		return -1
	}
	return on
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

// Absolute — DecideAbsolute ve dakika örnekleri. Kural yalnız havuzu görür;
// başlangıç ve temiz dakika sayısı aynı eşikle örneklerden çıkar.
func Absolute(ring []Sample, pool Pool) Verdict {
	v := DecideAbsolute(pool)
	v.CleanRun, v.Onset = 0, -1
	for i := len(ring) - 1; i >= 0 && ring[i].OK && ring[i].Value < v.Threshold; i-- {
		v.CleanRun++
	}
	for i := max(0, len(ring)-window); i < len(ring); i++ {
		if ring[i].OK && ring[i].Value >= v.Threshold {
			v.Onset = i
			break
		}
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

// DownEvidence — node "hazır değil" ve host servisi durdu olayının kanıt süresi
// (son window dakikanın need dakikası). Üstünde aynı anda bozuk en az iki varlık
// varsa onlar da kanıttır, süre 5'te 3'e iner: yoksa node'un olayı gelene kadar
// her servis ayrı Problem açıp bildirirdi.
func DownEvidence(window, need, brokenOnIt int) (int, int) {
	if brokenOnIt >= 2 {
		return min(window, 5), min(need, minViolations)
	}
	return window, need
}
