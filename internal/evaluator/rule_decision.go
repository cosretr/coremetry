package evaluator

// rule_decision.go — SAF: alarm kuralının kararı. Canlı değerlendirici ile "son 7
// günde kaç kez çalardı" önizlemesi AYNI işlevleri çağırır: sınır (ruleBreached),
// kesintisiz süre (forElapsed), bekleme (coolingDown) ve tek bir andaki ölçünün
// karara çevrilişi (observeRule). Benzetim (SimulateRule) bunların üstünde yalnız
// zamanı yürütür; canlı yolun eki, açık satırın ve damgaların saklanmasıdır.

import (
	"math"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// forElapsed — kesintisiz ihlalin başından bu yana kuralın süresi doldu mu.
func forElapsed(first, now time.Time, forSec uint32) bool {
	return now.Sub(first) >= time.Duration(forSec)*time.Second
}

// coolingDown — kapanıştan sonra yeniden açma yasağı sürüyor mu.
func coolingDown(resolved, now time.Time, cooldownSec uint32) bool {
	return now.Sub(resolved) < time.Duration(cooldownSec)*time.Second
}

// ruleSweepAfter — ölçüsü değerlendirilmeyen (en az örneğin altındaki) kuralın açık
// Problem'ini süpürme bu kadar sonra kapatır (sweepStaleProblems: 3 × 1 dk).
const ruleSweepAfter = 3 * time.Minute

// RulePoint — bir andaki pencere ölçüsü. V nil = ölçü yok, N nil = kaynak sayım vermedi.
type RulePoint struct {
	T int64 // ns, pencerenin sonu
	V *float64
	N *float64
	// Unread — bu an okunamadı ya da kaynağa kimseden veri gelmiyordu. Karar yok,
	// açık Problem bekler.
	Unread bool
}

// RuleObs — ölçünün karardaki karşılığı.
type RuleObs int

const (
	RuleObsClear    RuleObs = iota // ölçüldü, sınır aşılmadı: açık Problem kapanır
	RuleObsBreach                  // ölçüldü, sınır aşıldı
	RuleObsSkip                    // yeterli örnek yok: yeni Problem açılmaz, açık olanı süpürme kapatır
	RuleObsLearning                // normali henüz bilinmiyor: karar yok
	RuleObsQuiet                   // "normalinin altına" kuralı: bu saatin normali alt sınırın altında
	RuleObsHold                    // açık Problem olduğu gibi bekler
)

// Normal — bir saatin olağan değeri. Days < normalMinDays ise Value anlamsızdır.
type Normal struct {
	Value float64
	Days  int
}

func (n Normal) known() bool { return n.Days >= normalMinDays }

// RuleLimit — SAF: bu anda geçerli sınır. Sabit kuralda eşiğin kendisi; normale
// göre kuralda normal × kat ("<" ise normal ÷ kat). ">" için eşik sınırın tabanı,
// "<" için normalin inebileceği en küçük değerdir (altındaysa ok = false).
func RuleLimit(r chstore.AlertRule, n Normal) (limit float64, ok bool) {
	if chstore.RuleCondition(r) != chstore.RuleWhenNormal {
		return r.Threshold, true
	}
	if !n.known() {
		return 0, false
	}
	if r.Comparator == "<" {
		return n.Value / r.Target.Factor, n.Value >= r.Threshold
	}
	return max(n.Value*r.Target.Factor, r.Threshold), true
}

// ruleUsesFloor — SAF: en az örnek bu kuralda ölçüyü eler mi. Trafik düşüşünü
// arayan kuralda az istek eksiklik değil, aranan şeydir.
func ruleUsesFloor(r chstore.AlertRule) bool {
	if r.MinSamples == 0 || chstore.RuleCondition(r) == chstore.RuleWhenNoData {
		return false
	}
	switch chstore.RuleBase(r) {
	case chstore.RuleBaseService:
		return metricNeedsSampleFloor(r.Metric)
	case chstore.RuleTargetHTTPRoute:
		return !(r.Metric == "http_route_rate" && chstore.RuleCondition(r) == chstore.RuleWhenNormal)
	case chstore.RuleBaseLog, chstore.RuleTargetVMMetric:
		return false
	}
	return true
}

// observeRule — SAF: tek andaki ölçü → karar girdisi. limit yalnız kural o anda
// bir sınıra karşı ölçüldüyse doludur.
func observeRule(r chstore.AlertRule, p RulePoint, n Normal) (obs RuleObs, limit float64) {
	if p.Unread {
		return RuleObsHold, 0
	}
	if chstore.RuleCondition(r) == chstore.RuleWhenNoData {
		if hasData(r, p) {
			return RuleObsClear, 0
		}
		return RuleObsBreach, 0
	}
	if ruleUsesFloor(r) && p.N != nil && *p.N < float64(r.MinSamples) {
		return RuleObsSkip, 0
	}
	limit, ok := RuleLimit(r, n)
	if !ok {
		if n.known() {
			return RuleObsQuiet, limit
		}
		return RuleObsLearning, 0
	}
	if p.V == nil || math.IsNaN(*p.V) {
		return emptyObs(r), limit
	}
	if compare(*p.V, r.Comparator, limit) {
		return RuleObsBreach, limit
	}
	return RuleObsClear, limit
}

// hasData — SAF: pencerede ölçüm var mı. Sayımda sıfır "yok"tur; öteki ölçülerde
// sıfır da bir ölçümdür (kuyruğu boş Kafka istemcisi susmuş değildir).
func hasData(r chstore.AlertRule, p RulePoint) bool {
	if p.V == nil {
		return false
	}
	switch chstore.RuleBase(r) {
	case chstore.RuleTargetKafkaClient, chstore.RuleTargetVMMetric, chstore.RuleTargetDBStatement:
		return true
	}
	return *p.V > 0
}

// emptyObs — SAF: pencerede hiç ölçü yokken değerlendiricinin davranışı, ölçüye göre.
func emptyObs(r chstore.AlertRule) RuleObs {
	switch chstore.RuleBase(r) {
	case chstore.RuleTargetHTTPRoute, chstore.RuleTargetDBStatement:
		return RuleObsClear // çağrı yok: evaluateTargetRule açık satırı kapatır
	case chstore.RuleTargetKafkaClient:
		return RuleObsHold // istemci sustu: satır "ölçüm yok" diye bekletilir
	case chstore.RuleTargetVMMetric:
		if r.Target != nil && r.Target.NoData == chstore.VMNoDataResolve {
			return RuleObsClear
		}
		return RuleObsHold
	}
	return RuleObsSkip
}

// RuleEvent — benzetimde açılan bir Problem.
type RuleEvent struct {
	From, To int64 // ns; To = kapanış ya da (Open ise) aralığın sonu
	Open     bool
	Peak     float64 // ihlal başından kapanışa en kötü değer
}

// RuleSim — kuralın bir aralıkta vereceği kararlar.
type RuleSim struct {
	Events []RuleEvent
	// Limits — nokta başına geçerli sınır; nil = o anda sınır yok (normal bilinmiyor,
	// veri kesildi kuralı).
	Limits []*float64
	// Counts — hangi durumdan kaç nokta.
	Counts map[RuleObs]int
}

// RuleNormals — bir anın normali. own: benzetimin o ana dek açtığı Problem'ler;
// normale katılmaz. Sabit kuralda nil.
type RuleNormals func(at time.Time, own []RuleEvent) Normal

// SimulateRule — SAF: kural bu noktalarda değerlendirilseydi. Başta açık Problem ve
// bekleme yok sayılır. Noktalar zaman sıralıdır; aralık değerlendiricinin dakikalık
// tikinden genişse sonuç yaklaşıktır (çağıran ekranda söyler).
func SimulateRule(pts []RulePoint, r chstore.AlertRule, normals RuleNormals) RuleSim {
	out := RuleSim{Limits: make([]*float64, len(pts)), Counts: map[RuleObs]int{}}
	var since, resolved, measured time.Time
	var peak float64
	open := -1 // Events içindeki açık Problem
	for i, p := range pts {
		now := time.Unix(0, p.T)
		var n Normal
		if normals != nil {
			n = normals(now, out.Events)
		}
		obs, limit := observeRule(r, p, n)
		out.Counts[obs]++
		if limit > 0 || chstore.RuleCondition(r) == "" {
			l := limit
			out.Limits[i] = &l
		}
		if open >= 0 {
			out.Events[open].To = p.T
		}
		closeAt := func(cooldown bool) {
			out.Events[open].Open, open = false, -1
			if resolved = (time.Time{}); cooldown {
				resolved = now
			}
		}
		switch obs {
		case RuleObsHold:
			since = time.Time{}
			if open >= 0 && now.Sub(measured) > chstore.ProblemHoldMax {
				closeAt(false)
			}
			continue
		case RuleObsSkip, RuleObsLearning, RuleObsQuiet:
			since = time.Time{}
			if open >= 0 && now.Sub(measured) > ruleSweepAfter {
				closeAt(false) // süpürme bekleme süresini de siler
			}
			continue
		case RuleObsClear:
			since, measured = time.Time{}, now
			if open >= 0 {
				closeAt(true)
			}
			continue
		}
		measured = now
		v := 0.0
		if p.V != nil {
			v = *p.V
		}
		if since.IsZero() {
			since, peak = now, v
		}
		peak = worse(r, peak, v)
		if open >= 0 {
			out.Events[open].Peak = worse(r, out.Events[open].Peak, v)
			continue
		}
		if !forElapsed(since, now, r.ForSec) || !resolved.IsZero() && coolingDown(resolved, now, r.CooldownSec) {
			continue
		}
		out.Events = append(out.Events, RuleEvent{From: p.T, To: p.T, Open: true, Peak: peak})
		open = len(out.Events) - 1
	}
	return out
}

func ruleLooksDown(r chstore.AlertRule) bool { return r.Comparator == "<" || r.Comparator == "<=" }

func worse(r chstore.AlertRule, a, b float64) float64 {
	if ruleLooksDown(r) {
		return min(a, b)
	}
	return max(a, b)
}
