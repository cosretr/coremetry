package evaluator

// trace_rule.go — trace aramasına göre kural (chstore/alert_target_trace.go):
// okuma, karar, kural durumu ve önizleme benzetimi.
//
// Kural yoksa sorgu, ek Problem okuması ve durum yazımı yoktur.
//
// TAVANLAR (tik başına): TraceRuleMaxRules kural, aynı anda traceRuleParallel
// sorgu, sorgu başına chstore.TraceRuleEvalLimits, hepsi birlikte
// traceRuleBudget. Aşan ya da okunamayan kural Problem açmaz, kapatmaz: açık
// satır en çok 3 saat bekletilir (unread.go). Sıra bir sonraki tikte kalınan
// yerden sürer, sondaki kurallar hep atlanmaz.
//
// SIFIR EŞLEŞME okunmuş bir cevaptır: sayım ölçüsünde değer 0'dır, oran ve
// yüzdelikte ölçüm yoktur. Coremetry'ye hiç veri gelmiyorsa sıfır kanıt değildir,
// kural o tik okunamadı sayılır.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	TraceRuleMaxRules = 30

	traceRuleParallel = 2
	traceRuleBudget   = 20 * time.Second
	// traceRuleMaxMiss — bu kadar tik üst üste ölçülemeyen ihlal kesintisiz
	// sayılmaz: "for" süresi baştan başlar.
	traceRuleMaxMiss = 3
	// traceRuleSweepTicks — ölçüm taban altında kalınca açık satırı süpürmenin
	// kapattığı süre (sweepStaleProblems); benzetim bunu kullanır.
	traceRuleSweepTicks = 3

	// TraceRuleStatusKey — son tikin kural durumları (TraceRuleStatuses, JSON).
	TraceRuleStatusKey = "coremetry:eval:tracerule-status:v1"
	traceRuleStatusTTL = 15 * time.Minute
	// Özet tablo 5 dakikalık kova yazar: iki kova boşsa veri akmıyordur.
	traceRuleIngestWindow = 12 * time.Minute
)

// Durum kodları; metni ekran yazar.
const (
	TraceRuleOK         = "ok"
	TraceRuleNoMatch    = "no_match"    // oran / yüzdelik: eşleşen istek yok
	TraceRuleFewSamples = "few_samples" // en az örneğin altında
	TraceRuleSampling   = "sampling"
	TraceRuleTooMany    = "too_many"
	TraceRuleTimeout    = "timeout"
	TraceRuleFailed     = "error"
	TraceRuleInvalid    = "invalid"
	TraceRuleNoIngest   = "no_ingest"
	TraceRuleOverLimit  = "rule_limit"
	TraceRuleOverBudget = "time_budget"
)

type TraceRuleStatus struct {
	Code    string   `json:"code"`
	Message string   `json:"message,omitempty"`
	Value   *float64 `json:"value,omitempty"`
	Samples uint64   `json:"samples"` // saklanan, eşleşen istek
}

type TraceRuleStatuses struct {
	At    int64                      `json:"at"` // ns
	Rules map[string]TraceRuleStatus `json:"rules"`
}

type traceRuleRead struct {
	rule chstore.AlertRule
	pt   chstore.TraceRulePoint
	code string
	msg  string
}

// traceRuleReader — chstore.Store'un bu dosyanın kullandığı yüzü (test dikişi).
type traceRuleReader interface {
	TraceRuleNow(ctx context.Context, r chstore.AlertRule, now time.Time) (chstore.TraceRulePoint, error)
	ListActiveServiceNames(ctx context.Context, window time.Duration) ([]string, error)
}

// traceRulesOf — SAF: bu yoldan geçen açık kurallar.
func traceRulesOf(rules []chstore.AlertRule) []chstore.AlertRule {
	var out []chstore.AlertRule
	for _, r := range evaluableRules(rules) {
		if r.LogQuery == "" && r.WatcherJSON == "" && r.Target != nil && r.Target.Kind == chstore.RuleTargetTraceQuery {
			out = append(out, r)
		}
	}
	return out
}

func (e *Evaluator) startTraceRules(ctx context.Context, rules []chstore.AlertRule, now time.Time) <-chan []traceRuleRead {
	mine := traceRulesOf(rules)
	if len(mine) == 0 {
		return nil
	}
	ordered := rotateVMRules(mine, e.traceRuleNext)
	ch := make(chan []traceRuleRead, 1)
	go func() { ch <- readTraceRules(ctx, e.store, ordered, now, traceRuleBudget) }()
	return ch
}

// readTraceRules — sonuçlar girdi sırasında; her kuralın bir durumu olur.
func readTraceRules(ctx context.Context, st traceRuleReader, rules []chstore.AlertRule, now time.Time, budget time.Duration) []traceRuleRead {
	out := make([]traceRuleRead, len(rules))
	bctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	// Veri akıyor mu: yalnız sıfır eşleşme görülürse, tikte bir kez.
	alive := sync.OnceValues(func() (bool, error) {
		names, err := st.ListActiveServiceNames(bctx, traceRuleIngestWindow)
		return len(names) > 0, err
	})
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(traceRuleParallel, len(rules)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(rules) {
					return
				}
				out[i] = readTraceRule(bctx, st, rules[i], i, now, alive)
			}
		})
	}
	wg.Wait()
	return out
}

func readTraceRule(ctx context.Context, st traceRuleReader, r chstore.AlertRule, i int, now time.Time, alive func() (bool, error)) traceRuleRead {
	rd := traceRuleRead{rule: r}
	switch {
	case i >= TraceRuleMaxRules:
		rd.code, rd.msg = TraceRuleOverLimit, fmt.Sprintf("limit %d", TraceRuleMaxRules)
		return rd
	case ctx.Err() != nil:
		rd.code, rd.msg = TraceRuleOverBudget, "limit "+traceRuleBudget.String()
		return rd
	}
	// Yazımda doğrulandı; içe aktarılan ya da elle değiştirilen satır için yine bakılır.
	if err := chstore.ValidateRuleTarget(r); err != nil {
		rd.code, rd.msg = TraceRuleInvalid, err.Error()
		return rd
	}
	pt, err := st.TraceRuleNow(ctx, r, now)
	if err == nil && pt.N == 0 {
		var ok bool
		if ok, err = alive(); err == nil && !ok {
			rd.code = TraceRuleNoIngest
			return rd
		}
	}
	if err != nil {
		rd.code, rd.msg = TraceRuleErrorCode(err), firstRunes(err.Error(), 200)
		return rd
	}
	rd.pt, rd.code = pt, traceRulePointCode(r, pt)
	return rd
}

// TraceRuleErrorCode — SAF: okuma hatası → durum kodu (önizleme ucu da kullanır).
func TraceRuleErrorCode(err error) string {
	switch {
	case errors.Is(err, chstore.ErrTraceRuleSampling):
		return TraceRuleSampling
	case errors.Is(err, chstore.ErrTraceRuleTooMany):
		return TraceRuleTooMany
	case errors.Is(err, context.DeadlineExceeded):
		return TraceRuleTimeout
	}
	return TraceRuleFailed
}

// traceRulePointCode — SAF: okunan pencere karar vermeye yeter mi.
func traceRulePointCode(r chstore.AlertRule, pt chstore.TraceRulePoint) string {
	switch {
	case pt.V == nil:
		return TraceRuleNoMatch
	case r.MinSamples > 0 && pt.N < uint64(r.MinSamples):
		return TraceRuleFewSamples
	}
	return TraceRuleOK
}

func (e *Evaluator) finishTraceRules(ctx context.Context, ch <-chan []traceRuleRead) {
	if ch == nil {
		e.traceRuleMiss = nil
		return
	}
	reads := <-ch
	for i, rd := range reads { // sıradaki tik, ölçülemeyen ilk kuraldan başlar
		if rd.code == TraceRuleOverLimit || rd.code == TraceRuleOverBudget {
			e.traceRuleNext = (e.traceRuleNext + i) % len(reads)
			break
		}
	}
	// Taze anlık görüntü: bkz. finishVMRules. Okunamazsa karar yok.
	snap, err := e.store.OpenProblemsSnapshot(ctx)
	if err != nil {
		log.Printf("[evaluator] trace rules: open problems: %v (no change this tick)", err)
	}
	miss := make(map[string]int, len(reads))
	st := TraceRuleStatuses{At: time.Now().UnixNano(), Rules: make(map[string]TraceRuleStatus, len(reads))}
	for _, rd := range reads {
		r := rd.rule
		st.Rules[r.ID] = TraceRuleStatus{Code: rd.code, Message: rd.msg, Value: rd.pt.V, Samples: rd.pt.N}
		key := breachKey{RuleID: r.ID, Service: r.Target.Service}
		switch {
		case snap != nil && rd.code == TraceRuleOK:
			v := *rd.pt.V
			e.settleTargetBreach(ctx, r, key, key.Service, chstore.ProblemKindService, v, compare(v, r.Comparator, r.Threshold), time.Now(),
				func() string { return describeTraceRule(r, rd.pt) }, snap, "trace rule")
		case snap != nil && (rd.code == TraceRuleNoMatch || rd.code == TraceRuleFewSamples):
			e.clearBreach(ctx, key) // endpoint kuralıyla aynı: açma yok, açık satırı süpürme kapatır
		default:
			e.markUnreadRule(r.ID, chstore.HoldUnread)
			if miss[r.ID] = e.traceRuleMiss[r.ID] + 1; miss[r.ID] >= traceRuleMaxMiss {
				e.clearBreach(ctx, key)
			}
		}
	}
	e.traceRuleMiss = miss
	e.publishTraceRuleStatus(ctx, st)
}

func (e *Evaluator) publishTraceRuleStatus(ctx context.Context, st TraceRuleStatuses) {
	codes := make(map[string]string, len(st.Rules))
	for id, s := range st.Rules {
		codes[id] = s.Code
		if s.Code != e.traceRuleCodes[id] && s.Code != TraceRuleOK {
			log.Printf("[evaluator] trace rule %s not fully evaluated: %s %s", id, s.Code, s.Message)
		}
	}
	e.traceRuleCodes = codes
	if e.stamps == nil {
		return
	}
	b, err := json.Marshal(st)
	if err == nil {
		err = e.stamps.Set(ctx, TraceRuleStatusKey, b, traceRuleStatusTTL)
	}
	if err != nil {
		log.Printf("[evaluator] trace rule status: %v", err)
	}
}

// describeTraceRule — SAF: Problem'in gerekçesi, düz cümle.
func describeTraceRule(r chstore.AlertRule, pt chstore.TraceRulePoint) string {
	val := func(v float64) string {
		switch r.Metric {
		case chstore.TraceMetricErrorRate:
			return "%" + fmtRuleValue(v)
		case chstore.TraceMetricP95, chstore.TraceMetricP99:
			return fmtMsShort(v)
		}
		return fmtRuleValue(v)
	}
	label := map[string]string{
		chstore.TraceMetricCount: "eşleşen istek sayısı", chstore.TraceMetricErrorCount: "hatalı istek sayısı",
		chstore.TraceMetricErrorRate: "hata oranı", chstore.TraceMetricP95: "istek süresi p95", chstore.TraceMetricP99: "istek süresi p99",
	}[r.Metric]
	scope := r.Target.Service
	if r.Target.Operation != "" {
		scope += " · " + r.Target.Operation
	}
	return fmt.Sprintf("%s — %s: son %d dakikada %s %s, eşik %s %s (%d kayıt okundu)",
		r.Name, scope, r.WindowSec/60, label, val(*pt.V), r.Comparator, val(r.Threshold), pt.N)
}

// TraceRuleSim — benzetim sonucu.
type TraceRuleSim struct {
	Opened  int
	OpenNow bool
	OpenSec int64
}

// SimulateTraceRule — SAF: kural bu dakikalarda çalışsaydı. Karar
// settleTargetBreach ile aynı sırayla verilir; başta açık Problem yok sayılır.
func SimulateTraceRule(pts []chstore.TraceRulePoint, r chstore.AlertRule) TraceRuleSim {
	var out TraceRuleSim
	var since, resolved time.Time
	few := 0
	sec := func(n uint32) time.Duration { return time.Duration(n) * time.Second }
	for i, pt := range pts {
		now := time.Unix(0, pt.T)
		if out.OpenNow && i > 0 {
			out.OpenSec += (pt.T - pts[i-1].T) / int64(time.Second)
		}
		if traceRulePointCode(r, pt) != TraceRuleOK {
			since = time.Time{}
			if few++; few > traceRuleSweepTicks && out.OpenNow {
				out.OpenNow, resolved = false, time.Time{} // süpürme bekleme süresini de siler
			}
			continue
		}
		few = 0
		if !compare(*pt.V, r.Comparator, r.Threshold) {
			since = time.Time{}
			if out.OpenNow {
				out.OpenNow, resolved = false, now
			}
			continue
		}
		if since.IsZero() {
			since = now
		}
		if out.OpenNow || now.Sub(since) < sec(r.ForSec) || !resolved.IsZero() && now.Sub(resolved) < sec(r.CooldownSec) {
			continue
		}
		out.OpenNow = true
		out.Opened++
	}
	return out
}
