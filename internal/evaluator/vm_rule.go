package evaluator

// vm_rule.go — VictoriaMetrics'teki herhangi bir metriğe sabit eşikli kural:
// okuma, Problem yazımı ve kural durumu. Tanım chstore/alert_target_vm.go,
// sorgu vmetrics/alert_rule.go, karar vm_rule_state.go (SAF).
//
// Kural yoksa sorgu, ek Problem okuması ve durum yazımı da yoktur.
//
// TAVANLAR (tik başına): VMRuleMaxRules kural, kural başına VMRuleMaxSeries grup,
// sorgu başına vmRuleQueryTimeout, hepsi birlikte vmRuleBudget. Aşan kural
// kesilmiş veriyle DEĞERLENDİRİLMEZ: açık Problem'leri olduğu gibi kalır, durumu
// VMRuleStatusKey'e ve (kod değişince) loga yazılır. Kural ya da süre tavanında
// sıra bir sonraki tikte kalınan yerden sürer; sondaki kurallar hep atlanmaz.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	VMRuleMaxRules  = 100
	VMRuleMaxSeries = 50

	vmRuleQueryTimeout = 5 * time.Second
	vmRuleBudget       = 20 * time.Second
	vmRuleParallel     = 4

	// VMRuleStatusKey — son tikin kural durumları (VMRuleStatuses, JSON). API okur.
	VMRuleStatusKey = "coremetry:eval:vmrule-status:v1"
	vmRuleStatusTTL = 15 * time.Minute
)

// Durum kodları; metni ekran yazar.
const (
	VMRuleOK         = "ok"
	VMRuleNoData     = "no_data"
	VMRuleTooMany    = "too_many_series"
	VMRuleTimeout    = "timeout"
	VMRulePartial    = "partial"
	VMRuleFailed     = "error"
	VMRuleInvalid    = "invalid"
	VMRuleNoBackend  = "vm_not_configured"
	VMRuleOverLimit  = "rule_limit"
	VMRuleOverBudget = "time_budget"
)

// VMRuleStatus — bir kuralın son tikteki durumu.
type VMRuleStatus struct {
	Code     string `json:"code"`
	Message  string `json:"message,omitempty"`
	Series   int    `json:"series"`   // okunan grup
	Breached int    `json:"breached"` // eşiği aşan grup
	Open     int    `json:"open"`     // açık Problem
	// Kesintisiz ölçümün başı ve sonu, ns (vm_rule_run.go).
	MeasuredFrom int64 `json:"measuredFrom,omitempty"`
	MeasuredAt   int64 `json:"measuredAt,omitempty"`
	// Gone — kayıp grup anahtarı → kaybın başı, ns (vm_rule_run.go).
	Gone map[string]int64 `json:"gone,omitempty"`
}

// VMRuleStatuses — VMRuleStatusKey'in içeriği.
type VMRuleStatuses struct {
	At    int64                   `json:"at"` // ns
	Rules map[string]VMRuleStatus `json:"rules"`
}

type vmRuleRead struct {
	rule    chstore.AlertRule
	at      time.Time // sorgunun değerlendirme anı (tik başı)
	samples []vmetrics.AlertSample
	// nonFinite — cevapta olan ama değeri sonlu olmayan gruplar.
	nonFinite [][]string
	code      string
	msg       string
}

func (rd vmRuleRead) measured() bool { return rd.code == VMRuleOK || rd.code == VMRuleNoData }

// vmRulesOf — SAF: bu yoldan geçen açık kurallar.
func vmRulesOf(rules []chstore.AlertRule) []chstore.AlertRule {
	var out []chstore.AlertRule
	for _, r := range evaluableRules(rules) {
		if r.LogQuery == "" && r.WatcherJSON == "" && r.Target != nil && r.Target.Kind == chstore.RuleTargetVMMetric {
			out = append(out, r)
		}
	}
	return out
}

// rotateVMRules — SAF: sıra start'tan başlar.
func rotateVMRules(rules []chstore.AlertRule, start int) []chstore.AlertRule {
	if len(rules) == 0 {
		return nil
	}
	start %= len(rules)
	return append(append(make([]chstore.AlertRule, 0, len(rules)), rules[start:]...), rules[:start]...)
}

// startVMRules — okumaları CH ölçüleriyle paralel başlatır. Kural yoksa nil.
func (e *Evaluator) startVMRules(ctx context.Context, rules []chstore.AlertRule, now time.Time) <-chan []vmRuleRead {
	mine := vmRulesOf(rules)
	if len(mine) == 0 {
		return nil
	}
	ordered := rotateVMRules(mine, e.vmRuleNext)
	ch := make(chan []vmRuleRead, 1)
	go func() { ch <- readVMRules(ctx, e.vmetrics, ordered, now, vmRuleBudget) }()
	return ch
}

// readVMRules — sonuçlar girdi sırasında; her kuralın bir durumu olur.
func readVMRules(ctx context.Context, vm *vmetrics.Service, rules []chstore.AlertRule, now time.Time, budget time.Duration) []vmRuleRead {
	out := make([]vmRuleRead, len(rules))
	bctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(vmRuleParallel, len(rules)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(rules) {
					return
				}
				out[i] = readVMRule(bctx, vm, rules[i], i, now)
			}
		})
	}
	wg.Wait()
	return out
}

func readVMRule(ctx context.Context, vm *vmetrics.Service, r chstore.AlertRule, i int, now time.Time) vmRuleRead {
	rd := vmRuleRead{rule: r, at: now}
	switch {
	case !vm.Available(): // varsayılan kaynak olmasa da kural VM'i açıkça seçer
		rd.code = VMRuleNoBackend
		return rd
	case i >= VMRuleMaxRules:
		rd.code, rd.msg = VMRuleOverLimit, fmt.Sprintf("limit %d", VMRuleMaxRules)
		return rd
	case ctx.Err() != nil:
		rd.code, rd.msg = VMRuleOverBudget, "limit "+vmRuleBudget.String()
		return rd
	}
	// Yazımda doğrulandı; içe aktarılan ya da elle değiştirilen satır için yine bakılır.
	if err := chstore.ValidateRuleTarget(r); err != nil {
		rd.code, rd.msg = VMRuleInvalid, err.Error()
		return rd
	}
	qctx, cancel := context.WithTimeout(ctx, vmRuleQueryTimeout)
	defer cancel()
	var err error
	rd.samples, rd.nonFinite, err = vm.AlertInstant(qctx, *r.Target, r.WindowSec, now, VMRuleMaxSeries)
	switch {
	case err == nil && len(rd.samples) == 0:
		rd.code = VMRuleNoData
	case err == nil:
		rd.code = VMRuleOK
	default:
		rd.code, rd.msg = VMRuleErrorCode(err), firstRunes(err.Error(), 200)
		if qctx.Err() != nil {
			rd.code = VMRuleTimeout
		}
	}
	return rd
}

// VMRuleErrorCode — SAF: okuma hatası → durum kodu (önizleme ucu da kullanır).
func VMRuleErrorCode(err error) string {
	switch {
	case errors.Is(err, vmetrics.ErrAlertTooManySeries):
		return VMRuleTooMany
	case errors.Is(err, vmetrics.ErrPartial):
		return VMRulePartial
	case errors.Is(err, context.DeadlineExceeded):
		return VMRuleTimeout
	}
	return VMRuleFailed
}

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// vmRuleSink — yazımın dış dünyası (test dikişi).
type vmRuleSink struct {
	upsert   func(ctx context.Context, p chstore.Problem) error
	notify   func(p chstore.Problem)
	assignee func(ctx context.Context, service string) string
	// serviceLabel — Ayarlar'daki servis etiketi ("" = yalnız service_name).
	serviceLabel string
	// clusterLabel — Ayarlar'daki cluster etiketi ("" = yalnız bilinen adlar).
	clusterLabel string
}

// newVMRuleSink — üretimdeki yazım yolu; etiketler Ayarlar'daki eşlemeden.
func (e *Evaluator) newVMRuleSink() vmRuleSink {
	labels := e.vmetrics.MetricLabelMap()
	return vmRuleSink{
		upsert:       e.store.UpsertProblem,
		assignee:     e.defaultAssignee,
		serviceLabel: labels.Get(vmetrics.RoleService),
		clusterLabel: labels.Get(vmetrics.RoleCluster),
		notify: func(p chstore.Problem) {
			if e.notifier != nil {
				go e.notifier.SendProblemAlert(context.Background(), p)
			}
		},
	}
}

// finishVMRules — okumaları bekler, Problem'leri yazar, durumu yayımlar.
func (e *Evaluator) finishVMRules(ctx context.Context, ch <-chan []vmRuleRead) {
	e.vmRuleBreaching = nil
	if ch == nil {
		e.dropVMRuleRuns(ctx, nil)
		return
	}
	reads := <-ch
	e.loadVMRuleRuns(ctx)
	e.dropVMRuleRuns(ctx, reads)
	e.advanceVMRules(reads)
	// Taze anlık görüntü: tikin başındaki, sorgular sürerken elle kapatılan bir
	// Problem'i açık gösterip geri açtırabilirdi. Okunamazsa yazım yok: açık
	// satırı görmeden karar ikinci bir Problem açardı.
	snap, err := e.store.OpenProblemsSnapshot(ctx)
	if err != nil {
		log.Printf("[evaluator] metric rules: open problems: %v (no change this tick)", err)
		for _, rd := range reads {
			e.markUnreadRule(rd.rule.ID, chstore.HoldUnread)
		}
		return
	}
	sink := e.newVMRuleSink()
	st := VMRuleStatuses{At: time.Now().UnixNano(), Rules: make(map[string]VMRuleStatus, len(reads))}
	open := openVMRuleProblems(snap.All())
	for _, rd := range reads {
		// Karar anı sorgunun anıdır: okumaların bitişi tikten tike oynar.
		s := e.settleVMRule(ctx, sink, rd, open[rd.rule.ID], rd.at)
		if run, ok := e.vmRuleRuns[rd.rule.ID]; ok {
			run.stamp(&s)
		}
		st.Rules[rd.rule.ID] = s
	}
	e.publishVMRuleStatus(ctx, st)
}

// advanceVMRules — sıradaki tik, bu tikte ölçülemeyen ilk kuraldan başlar.
func (e *Evaluator) advanceVMRules(reads []vmRuleRead) {
	for i, rd := range reads {
		if rd.code == VMRuleOverLimit || rd.code == VMRuleOverBudget {
			e.vmRuleNext = (e.vmRuleNext + i) % len(reads)
			return
		}
	}
}

// openVMRuleProblems — SAF: kural → grup anahtarı → açık Problem (kopya).
func openVMRuleProblems(all []*chstore.Problem) map[string]map[string]chstore.Problem {
	out := map[string]map[string]chstore.Problem{}
	for _, p := range all {
		key, ok := chstore.ParseVMRuleProblemID(p.ID)
		if !ok {
			continue
		}
		m := out[p.RuleID]
		if m == nil {
			m = map[string]chstore.Problem{}
			out[p.RuleID] = m
		}
		m[key] = *p
	}
	return out
}

const (
	vmRuleNoDataSuffix  = " · şu an veri gelmiyor"
	vmRuleClusterSuffix = " · cluster'dan metrik gelmiyor"
	vmRuleGoneSuffix    = " · 1 saattir ölçüm gelmiyor (pod kaldırılmış olabilir)" // vmRuleGoneAfter
	vmRuleChangedSuffix = " · kural tanımı değişti, bu grup artık ölçülmüyor"
)

// trimVMRuleHold — SAF: açık kalan satırın geçici ekini atar.
func trimVMRuleHold(desc string) string {
	return strings.TrimSuffix(strings.TrimSuffix(desc, vmRuleNoDataSuffix), vmRuleClusterSuffix)
}

// vmRuleUnread — SAF: kuralın verisi OKUNAMADI (süre sınırlı bekletme, unread.go).
// Tavan, geçersiz tanım ve kapalı VM okuma hatası değildir: satır bugünkü gibi
// notsuz ve süresiz tutulur.
func vmRuleUnread(code string) bool {
	return code == VMRuleTimeout || code == VMRulePartial || code == VMRuleFailed
}

// settleVMRule — bir kuralın bütün grupları. Açık satır HER durumda yeniden
// yazılır: tazelenmeyen satırı bayat süpürme (sweepStaleProblems) "kaynak
// sustu" diye kapatırdı. Kapatılmış ya da silinmiş kural buraya gelmez, onun
// Problem'lerini öteki kurallardaki gibi süpürme kapatır.
func (e *Evaluator) settleVMRule(ctx context.Context, sink vmRuleSink, rd vmRuleRead, open map[string]chstore.Problem, now time.Time) VMRuleStatus {
	r := rd.rule
	status := VMRuleStatus{Code: rd.code, Message: rd.msg, Series: len(rd.samples)}
	write := func(what string, p chstore.Problem) bool {
		if err := sink.upsert(ctx, p); err != nil {
			log.Printf("[evaluator] metric rule %s %s: %v", r.ID, what, err)
			return false
		}
		return true
	}
	if !rd.measured() {
		var unread []chstore.Problem
		for _, p := range open {
			if vmRuleUnread(rd.code) || chstore.ProblemHeld(p.Description) {
				unread = append(unread, p)
				continue
			}
			write("hold", p)
			status.Open++
		}
		status.Open += e.holdUnread(ctx, sink.upsert, unread, e.vmRuleRuns[r.ID].At, now)
		return status
	}
	for key, p := range open { // ölçüldü: bekletme notu düşer
		p.Description = chstore.StripProblemHold(p.Description)
		open[key] = p
	}
	measuredFrom := e.vmRuleMeasured(r.ID, now)
	sig := chstore.VMRuleSignature(*r.Target)
	gone := map[string]time.Time{}
	nonFinite := make(map[string]bool, len(rd.nonFinite))
	alive := map[string]bool{} // cevapta grubu olan cluster'lar
	for _, g := range rd.nonFinite {
		nonFinite[chstore.VMRuleGroupKey(sig, g)] = true
		alive[vmetrics.AlertCluster(*r.Target, g, sink.clusterLabel)] = true
	}
	for _, s := range rd.samples {
		alive[vmetrics.AlertCluster(*r.Target, s.Group, sink.clusterLabel)] = true
	}
	step := func(groupKey string, group []string, present bool, value float64) {
		key := breachKey{RuleID: r.ID, Service: groupKey}
		cur, isOpen := open[groupKey]
		st := VMRuleState{Open: isOpen}
		if present && compare(value, r.Comparator, r.Threshold) {
			status.Breached++
			if r.ForSec > 0 {
				st.BreachSince = e.vmRuleBreachStart(ctx, key, now, measuredFrom, r.ForSec)
			}
			if !isOpen && r.CooldownSec > 0 {
				st.ResolvedAt, _ = e.resolvedAt(ctx, key)
			}
		}
		if isOpen && !present {
			st.AbsentSince = e.vmRuleAbsentSince(r.ID, groupKey, cur)
		}
		smp := VMRuleSample{Present: present, Value: value, NonFinite: nonFinite[groupKey], RuleData: len(rd.samples) > 0,
			ClusterLost: vmRuleClusterLost(vmetrics.AlertCluster(*r.Target, group, sink.clusterLabel), alive)}
		st, act := StepVMRule(st, smp, r, now)
		if !st.AbsentSince.IsZero() {
			gone[groupKey] = st.AbsentSince
		}
		if st.BreachSince.IsZero() {
			e.clearBreach(ctx, key)
		}
		if st.Open {
			status.Open++
		}
		switch act {
		case VMRuleOpen:
			service := vmetrics.AlertService(*r.Target, group, sink.serviceLabel)
			p := chstore.Problem{
				ID: chstore.VMRuleProblemID(r.ID, groupKey, now.UnixNano()), RuleID: r.ID, RuleName: r.Name,
				Severity: r.Severity, Service: service, Kind: chstore.ProblemKindService,
				Metric: chstore.VMProblemMetricPrefix + r.Target.MetricName, Value: value,
				Comparator: r.Comparator, Threshold: r.Threshold, Status: "open",
				Description: describeVMRule(r, group, value), Assignee: sink.assignee(ctx, service),
				StartedAt: now.UnixNano(),
			}
			if !write("open", p) {
				status.Open--
				return
			}
			e.countOpened()
			log.Printf("[evaluator] PROBLEM OPENED (metric rule): %s", p.Description)
			sink.notify(p)
		case VMRuleRefresh:
			cur.Value, cur.Threshold, cur.Comparator = value, r.Threshold, r.Comparator
			// Şiddete dokunulmaz: yaşla yükseltme (ve bildirimi) escalateStaleProblems'in.
			if e.vmRuleBreaching == nil {
				e.vmRuleBreaching = map[string]bool{}
			}
			e.vmRuleBreaching[cur.ID] = true
			cur.Description = describeVMRule(r, group, value)
			write("refresh", cur)
		case VMRuleHold:
			suffix := vmRuleNoDataSuffix
			if smp.ClusterLost && smp.RuleData { // kuralın tamamı verisizse genel metin
				suffix = vmRuleClusterSuffix
			}
			if !strings.HasSuffix(cur.Description, suffix) {
				cur.Description = trimVMRuleHold(cur.Description) + suffix
			}
			write("hold", cur)
		case VMRuleResolve, VMRuleExpire:
			switch {
			case act == VMRuleExpire:
				cur.Description = trimVMRuleHold(cur.Description) + vmRuleGoneSuffix
			case present: // ölçüm gelerek kapandı: "gelmiyor" eki artık yanlış
				cur.Description = trimVMRuleHold(cur.Description)
			}
			chstore.MarkResolved(&cur, now.UnixNano())
			if !write("resolve", cur) {
				status.Open++
				return
			}
			delete(gone, groupKey)
			e.countResolved()
			e.stampResolved(ctx, key, now, r.CooldownSec)
			log.Printf("[evaluator] PROBLEM RESOLVED (metric rule): %s", cur.Description)
		}
	}
	seen := make(map[string]bool, len(rd.samples))
	for _, s := range rd.samples {
		key := chstore.VMRuleGroupKey(sig, s.Group)
		seen[key] = true
		step(key, s.Group, true, s.Value)
	}
	for key, p := range open {
		switch {
		case seen[key]:
		case !strings.HasPrefix(key, sig+":"):
			chstore.MarkResolved(&p, now.UnixNano())
			p.Description += vmRuleChangedSuffix
			if write("resolve", p) {
				e.countResolved()
			}
		default:
			step(key, vmRuleGroupOf(p.Description, *r.Target, sig, key), false, 0)
		}
		seen[key] = true
	}
	e.setVMRuleGone(r.ID, gone)
	e.clearUnseenBreaches(ctx, r.ID, seen)
	return status
}

// clearUnseenBreaches — ölçümü kesilen grubun for sayacı sıfırlanır (StepVMRule
// ile aynı kural; açık Problem'i olmadığı için oradan geçmez).
func (e *Evaluator) clearUnseenBreaches(ctx context.Context, ruleID string, seen map[string]bool) {
	var gone []breachKey
	e.breachMu.Lock()
	for k := range e.breachSince {
		if k.RuleID == ruleID && !seen[k.Service] {
			gone = append(gone, k)
		}
	}
	e.breachMu.Unlock()
	for _, k := range gone {
		e.clearBreach(ctx, k)
	}
}

// publishVMRuleStatus — durum Redis'e (API başka pod'da olabilir), kodu değişen
// sorunlu kural loga.
func (e *Evaluator) publishVMRuleStatus(ctx context.Context, st VMRuleStatuses) {
	codes := make(map[string]string, len(st.Rules))
	for id, s := range st.Rules {
		codes[id] = s.Code
		if s.Code != e.vmRuleCodes[id] && s.Code != VMRuleOK {
			log.Printf("[evaluator] metric rule %s not fully evaluated: %s %s", id, s.Code, s.Message)
		}
	}
	e.vmRuleCodes = codes
	if e.stamps == nil {
		return
	}
	b, err := json.Marshal(st)
	if err == nil {
		err = e.stamps.Set(ctx, VMRuleStatusKey, b, vmRuleStatusTTL)
	}
	if err != nil {
		log.Printf("[evaluator] metric rule status: %v", err)
	}
}

func fmtRuleValue(v float64) string {
	if math.Abs(v) >= 1000 {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	return strconv.FormatFloat(v, 'g', 4, 64)
}

var vmRuleAggText = map[string]string{
	"avg": "ortalama", "sum": "toplam", "max": "en yüksek", "min": "en düşük", "rate": "saniyelik artış",
}

// vmRuleGroupOf — SAF: açık Problem'in grup değerleri, açıklamasından
// (describeVMRule). Ad ya da değer ayraç içerebilir: her bölünme grup anahtarıyla
// doğrulanır. Bulunamazsa nil (cluster'ı bilinmiyor sayılır).
func vmRuleGroupOf(desc string, t chstore.RuleTarget, sig, groupKey string) []string {
	var split func(rest string, group []string) []string
	split = func(rest string, group []string) []string {
		n := len(group)
		sep := " — " + t.MetricName + " ("
		if n+1 < len(t.GroupBy) {
			sep = " · " + t.GroupBy[n+1] + "="
		}
		for from := 0; ; {
			i := strings.Index(rest[from:], sep)
			if i < 0 {
				return nil
			}
			i += from
			g := append(group[:n:n], rest[:i])
			if n+1 < len(t.GroupBy) {
				if found := split(rest[i+len(sep):], g); found != nil {
					return found
				}
			} else if chstore.VMRuleGroupKey(sig, g) == groupKey {
				return g
			}
			from = i + 1
		}
	}
	if len(t.GroupBy) == 0 {
		return nil
	}
	for first := " · " + t.GroupBy[0] + "="; ; {
		_, rest, ok := strings.Cut(desc, first)
		if !ok {
			return nil
		}
		if g := split(rest, nil); g != nil {
			return g
		}
		desc = rest
	}
}

// describeVMRule — SAF: kural adı, grup, ölçü, eşik, pencere, süzgeç.
func describeVMRule(r chstore.AlertRule, group []string, value float64) string {
	var b strings.Builder
	b.WriteString(r.Name)
	for i, g := range r.Target.GroupBy {
		if i < len(group) {
			b.WriteString(" · " + g + "=" + group[i])
		}
	}
	fmt.Fprintf(&b, " — %s (%s) %s, eşik %s %s, %d sn pencere", r.Target.MetricName, vmRuleAggText[r.Target.Aggregation],
		fmtRuleValue(value), r.Comparator, fmtRuleValue(r.Threshold), r.WindowSec)
	for i, f := range r.Target.MetricFilters {
		if i == 0 {
			b.WriteString(" · süzgeç:")
		}
		b.WriteString(" " + f.Key + f.Op + f.Value)
	}
	return b.String()
}
