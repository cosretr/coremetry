package evaluator

// Formun "normalinin üstüne çıkarsa" varsayılanları (kat 3, 5 dakikalık pencere,
// 5 dakika süre, en az 100 istek, alt sınır: hata %2, süre 200 ms, trafik normali
// saniyede 0,2) dakikada 20–500 istek aralığında yanlış alarmla seçildi. Ölçülen,
// haftada yanlış açılış (hata oranı sabit, 2 hafta; docs/DECISIONS.md 2027-01-01):
//
//	hata  istek/dk   %1·100·0dk   %1·100·5dk   %2·100·0dk   %2·100·5dk
//	%0,5        20          187            5         43,5          0,5
//	%0,5        50          307          9,5         28,5            0
//	%1          20        184,5            1          168          0,5
//	%1          50        102,5            1           93          0,5
//	%3          20         19,5            0         19,5            0

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// binom — n denemede p olasılıkla kaç başarı (normalleştirme yok, doğrudan deneme).
func binom(rng *rand.Rand, n int, p float64) (k float64) {
	for range n {
		if rng.Float64() < p {
			k++
		}
	}
	return
}

// falseAlarmsPerWeek — hata oranı hiç değişmeyen servis: her açılış yanlış alarmdır.
func falseAlarmsPerWeek(perMin int, errRate float64, edit func(*chstore.AlertRule), weeks int) float64 {
	r := normalDefault()
	edit(&r)
	rng := rand.New(rand.NewPCG(uint64(perMin), uint64(errRate*1e6)))
	start := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	total := (weeks*7 + normalDays + 1) * 24 * 60
	w := int(r.WindowSec) / 60
	reqs, errs := make([]float64, total), make([]float64, total)
	var s RuleSeries
	s.StepSec = 60
	sumN, sumE := 0.0, 0.0
	for i := range total {
		n := perMin/2 + rng.IntN(perMin+1)
		reqs[i], errs[i] = float64(n), binom(rng, n, errRate)
		sumN, sumE = sumN+reqs[i], sumE+errs[i]
		if i >= w {
			sumN, sumE = sumN-reqs[i-w], sumE-errs[i-w]
		}
		v, n2 := 0.0, sumN
		if sumN > 0 {
			v = 100 * sumE / sumN
		}
		s.Points = append(s.Points, RulePoint{T: start.Add(time.Duration(i+1) * time.Minute).UnixNano(), V: &v, N: &n2})
	}
	nb := NewNormalBase(s, r, chstore.AnomalyCalendarConfig{}, time.UTC, nil)
	sim := SimulateRule(s.Points[(normalDays+1)*24*60:], r, cachedNormals(nb))
	return float64(len(sim.Events)) / float64(weeks)
}

func normalDefault() chstore.AlertRule {
	return chstore.AlertRule{ID: "n", Service: "checkout", Metric: "error_rate", Comparator: ">", Threshold: 2, WindowSec: 300, ForSec: 300, MinSamples: 100, Severity: "warning", Enabled: true,
		Target: &chstore.RuleTarget{Kind: chstore.RuleTargetCondition, Base: chstore.RuleBaseService, When: chstore.RuleWhenNormal, Factor: 3, Service: "checkout"}}
}

func TestNormalRuleDefaultsErrorRate(t *testing.T) {
	for _, rate := range []float64{0.001, 0.005, 0.01, 0.03} {
		for _, per := range []int{20, 50, 100, 200, 500} {
			if got := falseAlarmsPerWeek(per, rate, func(*chstore.AlertRule) {}, 2); got > 1 {
				t.Errorf("hata %%%v, %d istek/dk: haftada %v yanlış alarm", rate*100, per, got)
			}
		}
	}
	// Gerekçe: alt sınır %1 ya da süre 0 bu çıtayı tutturmaz.
	if got := falseAlarmsPerWeek(50, 0.005, func(r *chstore.AlertRule) { r.Threshold = 1 }, 2); got < 2 {
		t.Errorf("%%1 alt sınır: %v", got)
	}
}

// Kararlı servis, 5 dakikalık adımlar: süre p95/p99 (uzun kuyruklu dağılım) ve trafik.
func TestNormalRuleDefaultsLatencyAndTraffic(t *testing.T) {
	const weeks = 2
	start := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	for _, per := range []int{20, 50, 100, 200, 500} {
		for _, c := range []struct {
			metric, cmp string
			floor       float64
		}{{"p95_ms", ">", 200}, {"p99_ms", ">", 200}, {"request_rate", "<", 0.2}} {
			r := normalDefault()
			r.Metric, r.Comparator, r.Threshold = c.metric, c.cmp, c.floor
			rng := rand.New(rand.NewPCG(uint64(per), 7))
			s := RuleSeries{StepSec: 300}
			for i := range (weeks*7 + normalDays + 1) * 288 {
				n := 0
				for range 5 {
					n += per/2 + rng.IntN(per+1)
				}
				v, cnt := float64(n)/300, float64(n)
				if c.metric != "request_rate" {
					d := make([]float64, n)
					for j := range d {
						d[j] = 150 * math.Exp(rng.NormFloat64())
					}
					slices.Sort(d)
					q := 0.95
					if c.metric == "p99_ms" {
						q = 0.99
					}
					v = d[min(int(q*float64(n)), n-1)]
				}
				s.Points = append(s.Points, RulePoint{T: start.Add(time.Duration(i+1) * 5 * time.Minute).UnixNano(), V: &v, N: &cnt})
			}
			sim := SimulateRule(s.Points[(normalDays+1)*288:], r, cachedNormals(NewNormalBase(s, r, chstore.AnomalyCalendarConfig{}, time.UTC, nil)))
			if got := float64(len(sim.Events)) / weeks; got > 1 {
				t.Errorf("%s, %d istek/dk: haftada %v yanlış alarm", c.metric, per, got)
			}
			if sim.Counts[RuleObsLearning] > 0 {
				t.Errorf("%s: normal 8 günde öğrenilmedi: %v", c.metric, sim.Counts)
			}
		}
	}
}
