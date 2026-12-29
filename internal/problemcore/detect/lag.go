package detect

// lag.go — Kafka lag, ölçümü kesilen tüketici ve yük değişimi (§2.3).

import (
	"math"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	lagWindow       = 10   // dk: süren birikmenin ve eğimin penceresi
	lagMinMeasured  = 8    // pencerede asgari ölçülmüş dakika (scrape boşluğu payı)
	lagDrainMaxMin  = 10   // bundan kısa sürede eriyecek lag olay değildir
	lagDeclineShare = 0.02 // dakikada en az bu pay düşüyorsa "azalıyor"

	loadDrop     = 0.5
	loadRise     = 2.0
	loadMinCalls = 100 // tabanın 5 dakikadaki asgari isteği

	profileBatch = "batch"
)

// Lag — tüketici × topic birikmesi. samples = son 10 dk; hızlar kayıt/dk,
// ratesOK = false: bilinmiyor.
//
// Eşik şartı (lag ≥ max(1.000, 2 × taban)) sağlanınca iki yoldan biri açar:
//
//	hız biliniyor   5'te 3 ihlal ve tahmini erime art arda iki dakikada > 10 dk. Üretim tüketimden
//	                hızlıysa net hız erime vermez; o zaman üretim şimdi dursa bile
//	                gereken süre (lag ÷ tüketim) alınır. Kısa dalganın yükselişi
//	                böylece elenir, duran tüketici hemen görülür.
//	süren birikme   10 dakikadır eşiğin altına inmedi ve "azalmıyor" (dakikada
//	                < %2 düşüş) ya da azalma hızıyla erime > 10 dk. İki tepeli
//	                dalga kesintisiz birikme değildir (dipped).
//
// Açık olay, son 5 dakikada ihlal kaldıkça uzar; hız bilgisi kapanışı etkilemez.
func Lag(samples []Sample, base, consumeRate, produceRate float64, ratesOK bool) Verdict {
	rule := rules[problemcore.MLag]
	thr := rule.threshold(base)
	v := rule.decideWindow(samples, thr)

	// Kesintisiz birikmenin başı 5 dakikalık pencereden eski olabilir.
	off := max(0, len(samples)-lagWindow)
	for i := v.Onset - 1; v.Onset >= 0 && i >= off; i-- {
		st := rule.judge(samples[i], thr)
		if st == minClean {
			break
		}
		if st == minViolation {
			v.Onset = i
			v.Peak = math.Max(v.Peak, samples[i].Value)
		}
	}

	if !v.Fire {
		return v
	}
	if ratesOK && produceRate >= 0 && drainsSlowly(samples, v.Observed, consumeRate, produceRate) {
		return v
	}
	if ratesOK && consumeRate > 0 && v.Observed <= consumeRate*lagDrainMaxMin && dipped(samples[off:]) {
		v.Fire, v.Reason = false, "tüketici bu pencerede eritti, kalanı da 10 dakikada eritir"
		return v
	}
	v.Fire, v.Reason = lagSustained(rule, samples[off:], thr)
	return v
}

// drainsSlowly — tahmini erime art arda iki dakikada da 10 dakikadan uzun mu. Lag'ın yön
// değiştirdiği dakikanın net hızı çıkış, düzlük ve inişin karışımıdır; tek
// dakikanın hızıyla karar verilmez. Önceki dakikanın net hızı lag'ın kendi
// değişimidir.
func drainsSlowly(samples []Sample, lag, consume, produce float64) bool {
	n := len(samples)
	if n < 3 || !measured(samples[n-3]) || !measured(samples[n-2]) {
		return false
	}
	prev := samples[n-2].Value
	return drainMin(lag, consume, consume-produce) > lagDrainMaxMin &&
		drainMin(prev, consume, samples[n-3].Value-prev) > lagDrainMaxMin
}

// drainMin — net erime hızından (kayıt/dk) tahmini süre (dk). Dakikada %2'nin
// altındaki düşüş "azalıyor" sayılmaz (ölçüm oynaması). Hız geçersizse 0:
// karar süren birikme yoluna kalır.
func drainMin(lag, consume, net float64) float64 {
	if math.IsNaN(consume) || math.IsNaN(net) || consume < 0 {
		return 0
	}
	if net > 0 && net >= lag*lagDeclineShare {
		return lag / net
	}
	if consume == 0 {
		return math.Inf(1)
	}
	return lag / consume
}

// dipped — lag pencere içinde tepesinden en az %20 indi (10 dk × dakikada %2):
// birikme kesintisiz değil. Yalnız hız bilinirken sorulur; hız yoksa testere
// dişli birikme gerçek sayılır.
func dipped(w []Sample) bool {
	top := 0.0
	for _, s := range w {
		if !measured(s) {
			continue
		}
		if top = math.Max(top, s.Value); s.Value < top*(1-lagDeclineShare*lagWindow) {
			return true
		}
	}
	return false
}

// lagSustained — hızdan bağımsız yol; w = son 10 dakika. Azalma hızı
// penceredeki en yüksek noktadan bugüne ortalamadır: tek dakikalık oynama
// yükselişi gizlemez, dalganın inişi de yükselişiyle ortalanmaz.
func lagSustained(rule Rule, w []Sample, thr float64) (fire bool, reason string) {
	if len(w) < lagWindow || !measured(w[0]) || !measured(w[len(w)-1]) {
		return false, "birikme 10 dakikayı doldurmadı"
	}
	n, peak := 0, 0
	for i, s := range w {
		switch rule.judge(s, thr) {
		case minClean:
			return false, "birikme 10 dakikayı doldurmadı"
		case minViolation:
			n++
			if s.Value >= w[peak].Value {
				peak = i
			}
		}
	}
	if n < lagMinMeasured {
		return false, "10 dakikada ölçüm eksik"
	}
	last := len(w) - 1
	if peak == last {
		return true, ""
	}
	decline := (w[peak].Value - w[last].Value) / float64(last-peak)
	if decline < w[peak].Value*lagDeclineShare || w[last].Value/decline > lagDrainMaxMin {
		return true, ""
	}
	return false, "lag eriyor"
}

// LagCut — tüketicinin lag serisi ≥ 10 dk kesildi ve son lag > 0. samples son
// ölçülmüş dakikayı da içermeli (11+ örnek); içermiyorsa açık olay uzar ama
// yenisi açılmaz. Violations = sondaki ölçülmemiş dakika, Onset = kesilmenin
// başı, Observed ve Peak = son bilinen lag. Batch tüketicide değerlendirilmez.
func LagCut(samples []Sample, batch bool) Verdict {
	v := newVerdict()
	if batch {
		v.Reason = "batch tüketici"
		return v
	}
	last := len(samples) - 1
	for last >= 0 && !measured(samples[last]) {
		last--
	}
	for _, s := range samples {
		if measured(s) {
			v.Measured++
		}
	}
	v.Violations = len(samples) - 1 - last
	if v.Violations == 0 {
		v.CleanRun = cleanRun(samples, func(s Sample) minuteState {
			if measured(s) {
				return minClean
			}
			return minBlind
		})
		v.Clear = v.CleanRun >= window
		v.Reason = "seri sürüyor"
		return v
	}
	v.Onset = last + 1
	if last < 0 {
		v.Hold = true
		v.Reason = "son lag bilinmiyor"
		return v
	}
	v.Observed = samples[last].Value
	v.Peak = v.Observed
	switch {
	case !(v.Observed > 0):
		v.Reason = "son lag sıfır"
	case v.Violations < lagWindow:
		v.Hold = true
		v.Reason = "kesilme 10 dakikayı doldurmadı"
	default:
		v.Fire, v.Hold = true, true
	}
	return v
}

// LoadShift — yük değişimi (yalnız kanıt). samples.Value ve expected istek/dk;
// tabanın ≥ 7 günlük olmasına çağıran bakar. Son 5 dakikanın beşi de aynı yönde
// sapmışsa ateşler. Yön: Threshold < expected düşüş, > expected artış. Batch
// profilinde değerlendirilmez.
func LoadShift(samples []Sample, expected float64, profile string) Verdict {
	v := newVerdict()
	if profile == profileBatch {
		v.Reason = "batch profilinde yük değerlendirilmez"
		return v
	}
	if !(expected*window >= loadMinCalls) || math.IsInf(expected, 1) {
		v.Reason = "taban yükü az"
		return v
	}
	low, high := expected*loadDrop, expected*loadRise
	judge := func(s Sample) minuteState {
		switch {
		case !measured(s):
			return minBlind
		case s.Value <= low || s.Value >= high:
			return minViolation
		}
		return minClean
	}
	v.CleanRun = cleanRun(samples, judge)
	w := max(0, len(samples)-window)
	drop := true // yön: penceredeki son ihlal
	for i := len(samples) - 1; i >= w; i-- {
		if judge(samples[i]) == minViolation {
			drop = samples[i].Value <= low
			break
		}
	}
	v.Threshold = low
	if !drop {
		v.Threshold = high
	}
	shifted := 0
	for i := w; i < len(samples); i++ {
		s := samples[i]
		st := judge(s)
		if st == minBlind {
			continue
		}
		v.Measured++
		v.Observed = s.Value
		if st != minViolation {
			continue
		}
		shifted++
		if drop != (s.Value <= low) {
			continue
		}
		if v.Violations++; v.Onset < 0 {
			v.Onset, v.Peak = i, s.Value
		}
		if drop {
			v.Peak = math.Min(v.Peak, s.Value)
		} else {
			v.Peak = math.Max(v.Peak, s.Value)
		}
	}
	switch {
	case v.Measured == 0:
		v.Reason = "ölçüm yok"
	case v.Violations == window:
		v.Fire = true
	case shifted == 0 && v.Measured == window:
		v.Clear = true
		v.Reason = "pencere temiz"
	default:
		v.Reason = "sapma 5 dakikayı doldurmadı"
	}
	v.Hold = v.Violations > 0
	return v
}
