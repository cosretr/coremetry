package evaluator

// cond_rule.go — "normalinin üstüne çıkarsa" ve "veri kesilirse" kurallarının
// canlı değerlendirmesi (chstore/alert_condition.go). Ölçü rule_series.go'dan,
// normal rule_normal.go'dan, karar rule_decision.go'dan; 7 günlük önizleme aynı
// üçünü kullanır.
//
// Kural yoksa hiçbir ek okuma yoktur. TAVANLAR (tik başına): CondRuleMaxRules
// kural, condRuleParallel okuma, condRuleBudget süre. Ölçülemeyen kural Problem
// açmaz ve kapatmaz; açık satır en çok 3 saat bekler (unread.go).
//
// "Veri kesilirse" yalnız şu üçü birden doğruysa çalar: ölçü okundu, pencerede
// hiç veri yok, aynı kaynağa başkasından veri geliyor (RuleReader.Alive). Kaynak
// okunamıyor, kısmi ya da geç geliyorsa durum "okunamadı"dır.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/ml"
)

const (
	CondRuleMaxRules = 50

	condRuleParallel = 4
	condRuleBudget   = 20 * time.Second
	condRuleMaxMiss  = traceRuleMaxMiss

	// CondRuleStatusKey — son tikin durumları (CondRuleStatuses, JSON).
	CondRuleStatusKey = "coremetry:eval:condrule-status:v1"
	condRuleStatusTTL = 15 * time.Minute
)

// Durum kodları; metni ekran yazar.
const (
	CondRuleOK         = "ok"
	CondRuleLearning   = "learning"    // normal için 3 gün dolmadı
	CondRuleQuiet      = "quiet"       // "altına düşerse": bu saatin normali alt sınırın altında
	CondRuleFewSamples = "few_samples" // en az isteğin altında
	CondRuleNoData     = "no_data"     // normale göre kural: şu an ölçü yok
	CondRuleUnread     = "unread"      // kaynak okunamadı ya da yapılandırılmamış
	CondRuleLate       = "late"        // kaynağa kimseden veri gelmiyor
	CondRuleInvalid    = "invalid"
	CondRuleOverLimit  = "rule_limit"
	CondRuleOverBudget = "time_budget"
)

type CondRuleStatus struct {
	Code    string   `json:"code"`
	Message string   `json:"message,omitempty"`
	Value   *float64 `json:"value,omitempty"`
	Normal  *float64 `json:"normal,omitempty"`
	Limit   *float64 `json:"limit,omitempty"`
	// Days — normalin dayandığı gün sayısı (en az 3, en çok 7).
	Days int `json:"days,omitempty"`
}

type CondRuleStatuses struct {
	At    int64                     `json:"at"` // ns
	Rules map[string]CondRuleStatus `json:"rules"`
}

type condRuleRead struct {
	rule   chstore.AlertRule
	pt     RulePoint
	normal Normal
	code   string // "" = ölçüldü, karar observeRule'ün
	msg    string
}

// condRuleState — değerlendiricinin tikler arası belleği.
type condRuleState struct {
	next  int
	miss  map[string]int
	codes map[string]string

	mu      sync.Mutex
	normals map[string]*condNormal
	down    RuleDowntime
	downAt  time.Time
}

type condNormal struct {
	sig  string // kuralın ölçüsü; değişince taban yeniden okunur
	src  string
	base *NormalBase
	at   time.Time
	err  error
}

// condReader — ölçü okuyucusu (test dikişi).
type condReader interface {
	Now(ctx context.Context, r chstore.AlertRule, now time.Time) (RulePoint, string, error)
	Series(ctx context.Context, r chstore.AlertRule, from, to time.Time) (RuleSeries, error)
	Alive(ctx context.Context, r chstore.AlertRule, now time.Time) (bool, error)
}

func (e *Evaluator) ruleReader() RuleReader {
	vm, _ := e.alertVM.(*anomaly.AlertVMReader)
	return RuleReader{CH: e.store, VM: e.vmetrics, AlertVM: vm, Logs: e.logs}
}

func condRulesOf(rules []chstore.AlertRule) []chstore.AlertRule {
	var out []chstore.AlertRule
	for _, r := range evaluableRules(rules) {
		if chstore.RuleCondition(r) != "" {
			out = append(out, r)
		}
	}
	return out
}

func (e *Evaluator) startCondRules(ctx context.Context, rules []chstore.AlertRule, now time.Time) <-chan []condRuleRead {
	mine := condRulesOf(rules)
	if len(mine) == 0 {
		return nil
	}
	ordered := rotateVMRules(mine, e.cond.next)
	sens := e.store.AnomalySensitivity()
	ch := make(chan []condRuleRead, 1)
	go func() {
		ch <- e.cond.readAll(ctx, e.ruleReader(), e.store, sens, ordered, now, condRuleBudget)
	}()
	return ch
}

// readAll — sonuçlar girdi sırasında; her kuralın bir sonucu olur.
func (s *condRuleState) readAll(ctx context.Context, rd condReader, hist problemHistory, sens chstore.AnomalySensitivityConfig, rules []chstore.AlertRule, now time.Time, budget time.Duration) []condRuleRead {
	out := make([]condRuleRead, len(rules))
	bctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	s.prune(rules)
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(condRuleParallel, len(rules)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(rules) {
					return
				}
				out[i] = s.readOne(bctx, rd, hist, sens, rules[i], i, now)
			}
		})
	}
	wg.Wait()
	return out
}

func (s *condRuleState) readOne(ctx context.Context, rd condReader, hist problemHistory, sens chstore.AnomalySensitivityConfig, r chstore.AlertRule, i int, now time.Time) condRuleRead {
	out := condRuleRead{rule: r}
	switch {
	case i >= CondRuleMaxRules:
		out.code, out.msg = CondRuleOverLimit, fmt.Sprintf("limit %d", CondRuleMaxRules)
		return out
	case ctx.Err() != nil:
		out.code, out.msg = CondRuleOverBudget, "limit "+condRuleBudget.String()
		return out
	}
	// Yazımda doğrulandı; elle değiştirilen satır için yine bakılır.
	if err := chstore.ValidateRuleTarget(r); err != nil {
		out.code, out.msg = CondRuleInvalid, err.Error()
		return out
	}
	pt, src, err := rd.Now(ctx, r, now)
	if err != nil {
		out.code, out.msg = CondRuleUnread, shortErr(err)
		return out
	}
	out.pt = pt
	if chstore.RuleCondition(r) == chstore.RuleWhenNoData {
		if hasData(r, pt) {
			return out
		}
		switch alive, err := rd.Alive(ctx, r, now); {
		case err != nil:
			out.code, out.msg = CondRuleUnread, shortErr(err)
		case !alive:
			out.code = CondRuleLate
		}
		return out
	}
	if out.normal, err = s.normal(ctx, rd, hist, sens, r, src, now); err != nil {
		out.code, out.msg = CondRuleUnread, shortErr(err)
	}
	return out
}

// normal — bu anın normali. Geçmiş kural başına normalTTL'de bir okunur; okunamayan
// geçmiş normalRetry sonra yeniden denenir.
func (s *condRuleState) normal(ctx context.Context, rd condReader, hist problemHistory, sens chstore.AnomalySensitivityConfig, r chstore.AlertRule, src string, now time.Time) (Normal, error) {
	b, _ := json.Marshal([]any{chstore.MeasuredRule(r).Target, r.Service, r.Metric, r.WindowSec, r.MinSamples, src, sens.Calendar, sens.SeasonalTimezone})
	sig := string(b)
	s.mu.Lock()
	n := s.normals[r.ID]
	s.mu.Unlock()
	if n == nil || n.sig != sig || n.err == nil && now.Sub(n.at) > normalTTL || n.err != nil && now.Sub(n.at) > normalRetry {
		n = &condNormal{sig: sig, src: src, at: now}
		to := now.UTC().Truncate(5 * time.Minute)
		var hs RuleSeries
		if hs, n.err = rd.Series(ctx, r, to.Add(-ruleNormalRead), to); n.err == nil && hs.Source != src {
			n.err = fmt.Errorf("%w: history comes from %s, the current value from %s", errRuleUnread, hs.Source, src)
		}
		if n.err == nil {
			cal, loc := ml.CalendarFor(sens)
			n.base = NewNormalBase(hs, r, cal, loc, s.downtime(ctx, hist, now).of(r))
		}
		if ctx.Err() == nil { // süre bütçesi dolduysa sonraki tik yeniden dener
			s.mu.Lock()
			if s.normals == nil {
				s.normals = map[string]*condNormal{}
			}
			s.normals[r.ID] = n
			s.mu.Unlock()
		}
	}
	if n.err != nil {
		return Normal{}, n.err
	}
	return n.base.At(now, nil), nil
}

// downtime — bilinen arızalar bütün kurallar için birlikte okunur.
func (s *condRuleState) downtime(ctx context.Context, hist problemHistory, now time.Time) RuleDowntime {
	s.mu.Lock()
	defer s.mu.Unlock()
	if hist == nil {
		return RuleDowntime{}
	}
	if s.downAt.IsZero() || now.Sub(s.downAt) > normalRetry {
		s.down, s.downAt = ReadRuleDowntime(ctx, hist, now.Add(-ruleNormalRead), now), now
	}
	return s.down
}

// prune — silinen ve kapatılan kuralın geçmişi bellekte kalmaz.
func (s *condRuleState) prune(rules []chstore.AlertRule) {
	keep := make(map[string]bool, len(rules))
	for _, r := range rules {
		keep[r.ID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.normals {
		if !keep[id] {
			delete(s.normals, id)
		}
	}
}

// condVerdict — SAF: okuma → durum ve karar. act false: bu tik açık satıra
// dokunulmaz (okunamadı).
func condVerdict(rd condRuleRead) (st CondRuleStatus, obs RuleObs, limit float64, act bool) {
	st = CondRuleStatus{Code: rd.code, Message: rd.msg, Value: rd.pt.V, Days: rd.normal.Days}
	if !finite(st.Value) {
		st.Value = nil
	}
	if rd.code != "" {
		return st, RuleObsHold, 0, false
	}
	obs, limit = observeRule(rd.rule, rd.pt, rd.normal)
	if rd.normal.known() {
		v := rd.normal.Value
		st.Normal = &v
	}
	if limit > 0 {
		l := limit
		st.Limit = &l
	}
	switch obs {
	case RuleObsSkip:
		st.Code = CondRuleFewSamples
	case RuleObsLearning:
		st.Code = CondRuleLearning
	case RuleObsQuiet:
		st.Code = CondRuleQuiet
	case RuleObsHold:
		st.Code = CondRuleNoData
	default:
		if st.Code = CondRuleOK; st.Value == nil && chstore.RuleCondition(rd.rule) != chstore.RuleWhenNoData {
			st.Code = CondRuleNoData
		}
	}
	return st, obs, limit, true
}

func (e *Evaluator) finishCondRules(ctx context.Context, ch <-chan []condRuleRead) {
	if ch == nil {
		e.cond.miss = nil
		e.cond.prune(nil)
		return
	}
	reads := <-ch
	for i, rd := range reads { // sıradaki tik, ölçülemeyen ilk kuraldan başlar
		if rd.code == CondRuleOverLimit || rd.code == CondRuleOverBudget {
			e.cond.next = (e.cond.next + i) % len(reads)
			break
		}
	}
	// Taze anlık görüntü: bkz. finishVMRules. Okunamazsa karar yok.
	snap, err := e.store.OpenProblemsSnapshot(ctx)
	if err != nil {
		log.Printf("[evaluator] condition rules: open problems: %v (no change this tick)", err)
	}
	now := time.Now()
	miss := make(map[string]int, len(reads))
	out := CondRuleStatuses{At: now.UnixNano(), Rules: make(map[string]CondRuleStatus, len(reads))}
	for _, rd := range reads {
		r := rd.rule
		st, obs, limit, act := condVerdict(rd)
		out.Rules[r.ID] = st
		subject, kind := condSubject(r)
		key := breachKey{RuleID: r.ID, Service: subject}
		switch {
		case snap == nil || !act:
			e.markUnreadRule(r.ID, chstore.HoldUnread)
			if miss[r.ID] = e.cond.miss[r.ID] + 1; miss[r.ID] >= condRuleMaxMiss {
				e.clearBreach(ctx, key)
			}
		case obs == RuleObsBreach || obs == RuleObsClear:
			p, value := condProblemRule(r, rd, limit, snap.ByKey(r.ID, subject), now)
			e.settleTargetBreach(ctx, p, key, subject, kind, value, obs == RuleObsBreach, now,
				func() string { return describeCondRule(r, rd, value, limit) }, snap, "condition rule")
		case obs == RuleObsHold:
			e.clearBreach(ctx, key)
			e.markUnreadRule(r.ID, chstore.HoldNoData)
		default: // ölçü karara yetmiyor: açma yok, açık satırı süpürme kapatır
			e.clearBreach(ctx, key)
		}
	}
	e.cond.miss = miss
	e.publishCondRuleStatus(ctx, out)
}

func (e *Evaluator) publishCondRuleStatus(ctx context.Context, st CondRuleStatuses) {
	codes := make(map[string]string, len(st.Rules))
	for id, s := range st.Rules {
		codes[id] = s.Code
		if s.Code != e.cond.codes[id] && s.Code != CondRuleOK {
			log.Printf("[evaluator] condition rule %s: %s %s", id, s.Code, s.Message)
		}
	}
	e.cond.codes = codes
	if e.stamps == nil {
		return
	}
	b, err := json.Marshal(st)
	if err == nil {
		err = e.stamps.Set(ctx, CondRuleStatusKey, b, condRuleStatusTTL)
	}
	if err != nil {
		log.Printf("[evaluator] condition rule status: %v", err)
	}
}

// condSubject — SAF: Problem'in öznesi; aynı ölçünün sabit sınırlı kuralıyla aynı.
func condSubject(r chstore.AlertRule) (subject, kind string) {
	if chstore.RuleBase(r) == chstore.RuleTargetDBStatement {
		return targetSubject(*r.Target, nil)
	}
	return ruleService(r), chstore.ProblemKindService
}

// condProblemRule — SAF: Problem satırına yazılacak ölçü, sınır ve değer. Normale
// göre kuralda sınır o saatin sınırıdır. Veri kesildiyse ölçü "no_data", değer kaç
// dakikadır veri gelmediğidir; sınır 0 yazılır, çünkü dakika bir eşiğin katı
// değildir ve önceliği yükseltmemelidir.
func condProblemRule(r chstore.AlertRule, rd condRuleRead, limit float64, open *chstore.Problem, now time.Time) (chstore.AlertRule, float64) {
	if chstore.RuleCondition(r) == chstore.RuleWhenNoData {
		silent := time.Duration(r.WindowSec) * time.Second
		if open != nil && open.ID != "" {
			silent += now.Sub(time.Unix(0, open.StartedAt))
		}
		r.Metric, r.Comparator, r.Threshold = chstore.NoDataProblemMetric, "", 0
		return r, float64(int64(silent / time.Minute))
	}
	if chstore.RuleBase(r) == chstore.RuleTargetVMMetric {
		r.Metric = chstore.VMProblemMetricPrefix + r.Target.MetricName
	}
	r.Threshold = limit
	if rd.pt.V == nil {
		return r, 0
	}
	return r, *rd.pt.V
}

// describeCondRule — SAF: gerekçe, düz cümle. Veri kesildi kuralında ilk satır
// manşettir (chstore noDataHeadline).
func describeCondRule(r chstore.AlertRule, rd condRuleRead, value, limit float64) string {
	what := condWhat(r)
	if chstore.RuleCondition(r) == chstore.RuleWhenNoData {
		return fmt.Sprintf("%s %s dakikadır veri gelmiyor\nKural: %s. Aynı kaynağa başkalarından veri geliyor; veri dönünce kapanır.",
			what, fmtRuleValue(value), r.Name)
	}
	word, factor := "katı", fmtRuleValue(r.Target.Factor)
	side := "üstüne çıktı"
	if r.Comparator == "<" {
		side, word = "altına indi", "katı altı"
	}
	return fmt.Sprintf("%s — %s %s, normalinin %s: bu saatin normali %s, sınır %s (normalin %s %s), son %d dakika",
		r.Name, what, condValue(r, value), side, condValue(r, rd.normal.Value), condValue(r, limit), factor, word, r.WindowSec/60)
}

// condWhat — SAF: ölçülen şey, cümle içinde.
func condWhat(r chstore.AlertRule) string {
	t := *r.Target
	noData := t.When == chstore.RuleWhenNoData
	switch t.Base {
	case chstore.RuleTargetHTTPRoute:
		if noData {
			return t.Service + " " + t.Route + " endpoint'inden"
		}
		return t.Service + " " + t.Route + " " + condMetricTR(r.Metric)
	case chstore.RuleTargetDBStatement:
		if noData {
			return "İzlenen SQL ifadesinden"
		}
		return "SQL ifadesi " + condMetricTR(r.Metric)
	case chstore.RuleTargetKafkaClient:
		who := t.Service
		if t.Topic != "" {
			who += " · topic " + t.Topic
		}
		if noData {
			return who + " Kafka istemcisinden"
		}
		return who + " " + condMetricTR(r.Metric)
	case chstore.RuleTargetVMMetric:
		if noData {
			return t.MetricName + " metriğinden"
		}
		return t.MetricName
	case chstore.RuleTargetTraceQuery:
		who := t.Service
		if t.Operation != "" {
			who += " " + t.Operation
		}
		return who + " trace aramasından"
	case chstore.RuleBaseLog:
		return "Log sorgusundan"
	}
	if noData {
		return t.Service + " servisinden"
	}
	return t.Service + " " + condMetricTR(r.Metric)
}

func condMetricTR(metric string) string {
	switch {
	case strings.HasSuffix(metric, "error_rate"):
		if strings.HasPrefix(metric, "kafka_") {
			return "gönderim hatası"
		}
		return "hata oranı"
	case metric == "error_count":
		return "hata sayısı"
	case strings.HasSuffix(metric, "_rate"):
		return "istek sayısı (saniyede)"
	case metric == "kafka_lag_max":
		return "lag"
	case strings.HasSuffix(metric, "p50_ms"):
		return "süre p50"
	case strings.HasSuffix(metric, "p95_ms"):
		return "süre p95"
	case strings.HasSuffix(metric, "p99_ms"):
		return "süre p99"
	case strings.HasSuffix(metric, "max_ms"):
		return "en uzun süre"
	case strings.HasSuffix(metric, "avg_ms"):
		return "ortalama süre"
	}
	return metric
}

func condValue(r chstore.AlertRule, v float64) string {
	switch {
	case chstore.RuleBase(r) == chstore.RuleTargetVMMetric:
	case strings.HasSuffix(r.Metric, "error_rate") && !strings.HasPrefix(r.Metric, "kafka_"):
		return "%" + fmtRuleValue(v)
	case strings.HasSuffix(r.Metric, "_ms"):
		return fmtMsShort(v)
	}
	return fmtRuleValue(v)
}

// RuleReadCode — SAF: okuma hatası → önizleme kodu.
func RuleReadCode(err error) string {
	switch {
	case errors.Is(err, ErrRuleNoSource):
		return "no_source"
	case errors.Is(err, chstore.ErrTraceRuleSampling):
		return TraceRuleSampling
	case errors.Is(err, chstore.ErrTraceRuleTooMany), chstore.ReadLimitHit(err), ml.HeavyVMError(err):
		return "too_expensive"
	}
	return CondRuleUnread
}
