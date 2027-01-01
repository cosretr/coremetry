package evaluator

// rule_normal.go — "bu saatin normali": "normalinin üstüne çıkarsa" kuralının tabanı.
//
// HESAP, Problem motoru v2'ninkidir (problemdetect/baseline.go, §8b): aynı yerel
// saatin son 7 gününün medyanı; aynı takvim sınıfında (iş günü, cumartesi, pazar,
// tatil) 3 gün varsa yalnız onlar. 3 günden azı varsa normal YOKTUR: kural çalmaz,
// "normali öğreniliyor" der. Yeni bir öğrenme yöntemi değildir; fark, servisin
// kendi ölçüsü yerine kuralın ölçüsüne uygulanmasıdır.
//
// ARIZA TABANA KARIŞMAZ: servisin bilinen P1 / P2 hata ve yavaşlama dönemleri ile
// kuralın kendi çaldığı dönemler atılır; 24 saatten uzun süren kayıt atılmaz
// (günlerce açık duran tek kayıt kuralı normalsiz bırakırdı), onu medyan eler.
// Başlangıcı bilinmeyen bir arıza da ancak o saatin günlerinin yarısını bozarsa
// normali kaydırabilir.

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
	"github.com/cilcenk/coremetry/internal/problemengine"
)

const (
	normalDays       = 7
	normalMinDays    = 3
	normalMaxExclude = 24 * time.Hour
	normalTTL        = 6 * time.Hour // geçmiş günler değişmez; bugünün saati yarın lazım
	normalRetry      = 10 * time.Minute
)

// NormalBase — bir kuralın geçmişi, yerel saate bölünmüş.
type NormalBase struct {
	hours map[string][]RulePoint // "2006-01-02T15"
	lead  time.Duration          // pencere + adım: nokta bu kadar geriyi ölçer
	cal   chstore.AnomalyCalendarConfig
	loc   *time.Location
	down  []RuleEvent // atılacak dönemler
}

// NewNormalBase — SAF. Ölçülmemiş, okunamamış ve en az örneğin altındaki noktalar
// tabana girmez; ilk ölçümden öncesi yokluktur, sıfır değildir.
func NewNormalBase(s RuleSeries, r chstore.AlertRule, cal chstore.AnomalyCalendarConfig, loc *time.Location, down []RuleEvent) *NormalBase {
	nb := &NormalBase{hours: map[string][]RulePoint{}, cal: cal, loc: loc,
		lead: time.Duration(int(r.WindowSec)+s.StepSec) * time.Second}
	for _, d := range down {
		if time.Duration(d.To-d.From) <= normalMaxExclude {
			nb.down = append(nb.down, d)
		}
	}
	started := false
	for _, p := range s.Points {
		if !finite(p.V) || p.Unread {
			continue
		}
		if started = started || *p.V != 0 || p.N != nil && *p.N > 0; !started {
			continue
		}
		if ruleUsesFloor(r) && p.N != nil && *p.N < float64(r.MinSamples) {
			continue
		}
		k := nb.hourKey(time.Unix(0, p.T-1))
		nb.hours[k] = append(nb.hours[k], p)
	}
	return nb
}

func (nb *NormalBase) hourKey(t time.Time) string { return t.In(nb.loc).Format("2006-01-02T15") }

// At — SAF: `at` anının normali. own: kuralın kendi çaldığı dönemler.
func (nb *NormalBase) At(at time.Time, own []RuleEvent) Normal {
	local := at.Add(-time.Nanosecond).In(nb.loc)
	hour := local.Format("T15")
	var days []float64
	for _, d := range ml.BaselineDates(local, normalDays, nb.cal, nb.loc) {
		var vals []float64
		for _, p := range nb.hours[d+hour] {
			if !nb.excluded(p, nb.down) && !nb.excluded(p, own) {
				vals = append(vals, *p.V)
			}
		}
		if len(vals) > 0 {
			days = append(days, medianOf(vals))
		}
	}
	if len(days) < normalMinDays {
		return Normal{Days: len(days)}
	}
	return Normal{Value: medianOf(days), Days: len(days)}
}

func (nb *NormalBase) excluded(p RulePoint, down []RuleEvent) bool {
	from := p.T - int64(nb.lead)
	return slices.ContainsFunc(down, func(d RuleEvent) bool {
		return d.From < p.T && from < d.To && time.Duration(d.To-d.From) <= normalMaxExclude
	})
}

func medianOf(v []float64) float64 {
	v = slices.Clone(v)
	slices.Sort(v)
	n := len(v) / 2
	if len(v)%2 == 1 {
		return v[n]
	}
	return (v[n-1] + v[n]) / 2
}

// problemHistory — kapanan ve açık Problem'ler (problemengine.Reader'ın okuduğu).
type problemHistory interface{ problemengine.Reader }

// recordingHistory — PastIncidents'in okuduğu satırları ikinci kez okumadan saklar:
// kuralın kendi geçmişi de aynı satırlardadır.
type recordingHistory struct {
	problemHistory
	seen []chstore.Problem
}

func (h *recordingHistory) ResolvedProblemsBetween(ctx context.Context, from, to time.Time) ([]chstore.Problem, error) {
	ps, err := h.problemHistory.ResolvedProblemsBetween(ctx, from, to)
	h.seen = append(h.seen, ps...)
	return ps, err
}

// RuleDowntime — tabandan atılacak dönemler: servis → bilinen arızalar, kural →
// kendi Problem'leri.
type RuleDowntime struct {
	Service map[string][]RuleEvent
	Rule    map[string][]RuleEvent
}

func (d RuleDowntime) of(r chstore.AlertRule) []RuleEvent {
	svc := ruleService(r)
	out := slices.Clone(d.Rule[r.ID])
	if svc != "" {
		out = append(out, d.Service[svc]...)
	}
	return out
}

// ReadRuleDowntime — okunamazsa taban yine kurulur: kuralın kendi dönemleri ve
// medyan kalır. Kesilen gün de böyledir.
func ReadRuleDowntime(ctx context.Context, st problemHistory, from, to time.Time) RuleDowntime {
	out := RuleDowntime{Service: map[string][]RuleEvent{}, Rule: map[string][]RuleEvent{}}
	rec := &recordingHistory{problemHistory: st}
	known, err := problemengine.PastIncidents(rec)(ctx, from, to)
	if err != nil {
		log.Printf("[evaluator] rule normals: known incidents: %v (kept in the baseline)", err)
	}
	for _, i := range known {
		out.Service[i.Service] = append(out.Service[i.Service], RuleEvent{From: i.From.UnixNano(), To: i.To.UnixNano()})
	}
	for _, p := range rec.seen {
		if p.ResolvedAt != nil && p.RuleID != "" {
			out.Rule[p.RuleID] = append(out.Rule[p.RuleID], RuleEvent{From: p.StartedAt, To: *p.ResolvedAt})
		}
	}
	return out
}

// ruleService — SAF: kuralın servisi; yoksa "".
func ruleService(r chstore.AlertRule) string {
	if r.Service != "" {
		return r.Service
	}
	if r.Target == nil {
		return ""
	}
	if r.Target.Service != "" {
		return r.Target.Service
	}
	for _, f := range r.Target.MetricFilters {
		if f.Op == "=" && chstore.VMLabelName(f.Key) == "service_name" {
			return f.Value
		}
	}
	return ""
}
