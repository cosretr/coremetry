package evaluator

// vm_rule_state.go — SAF: VictoriaMetrics metrik kuralının açma / kapatma kararı.
// Değerlendirici her tikte (vm_rule.go), önizleme son 24 saatin her adımında
// (SimulateVMRule) AYNI StepVMRule'u çağırır; ikisi ayrı karar veremez.

import (
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// VMRuleState — bir kural × grubun iki değerlendirme arasında taşınan hâli.
type VMRuleState struct {
	Open        bool
	BreachSince time.Time // kesintisiz ihlalin başı; sıfır = ihlal yok
	ResolvedAt  time.Time // son kapanış (bekleme süresi için)
	// AbsentSince — açık Problem'in grubu, kuralın öteki grupları ölçülürken ne
	// zamandır kayıp; sıfır = kayıp değil, kuralın tamamı ya da cluster'ı verisiz.
	AbsentSince time.Time
}

// VMRuleSample — bir grubun bir andaki ölçümü.
type VMRuleSample struct {
	Present   bool // bu grup ölçüldü
	Value     float64
	NonFinite bool // grup cevapta var, değeri sonlu değil: ölçüm yok ama kayıp da değil
	RuleData  bool // kuralın en az bir grubu ölçüldü
	// ClusterLost — grubun cluster'ından cevapta hiçbir grup yok (vmRuleClusterLost).
	ClusterLost bool
}

// vmRuleClusterLost — SAF: alive, bu andaki cevapta (değeri sonlu olmayanlar
// dahil) grubu olan cluster'lar. Cluster'ı bilinmeyen grup kesilmiş sayılmaz.
func vmRuleClusterLost(cluster string, alive map[string]bool) bool {
	return cluster != "" && !alive[cluster]
}

type VMRuleAction int

const (
	VMRuleNone    VMRuleAction = iota
	VMRuleOpen                 // yeni Problem
	VMRuleRefresh              // açık Problem, ihlal sürüyor
	VMRuleHold                 // açık Problem, ölçüm yok: açık kalır
	VMRuleResolve              // kapanır
	VMRuleExpire               // kapanır: grup vmRuleGoneAfter boyunca kayıp
)

// vmRuleGoneAfter — "açık kalır" seçiliyken, öteki grupları ölçülen kuralda
// kaybolan grubun (yenilenen pod) Problem'i bu kadar sonra kapanır.
const vmRuleGoneAfter = time.Hour

// vmRuleTickSlack — tik anı saniyelerle oynar: süreye tam eşit ihlal bir sonraki
// tike kalmasın. Kısa sürede yarısıyla sınırlı, "for" hiç yok sayılmaz.
const vmRuleTickSlack = 15 * time.Second

// vmRuleElapsed — SAF: since'ten bu yana sec saniye doldu mu (paylı).
func vmRuleElapsed(since, now time.Time, sec uint32) bool {
	need := time.Duration(sec) * time.Second
	return now.Sub(since) >= need-min(vmRuleTickSlack, need/2)
}

// StepVMRule — tek adım. s.Present=false: bu grup için pencerede ölçüm yok.
//
// Ölçüm yokken for sayacı sıfırlanır (kesintisiz ihlal kanıtlanamaz) ve yeni
// Problem açılmaz; açık Problem kuralın noData seçimine göre kalır ya da kapanır.
// Açık kalan, öteki gruplar ölçülürken vmRuleGoneAfter boyunca kayıpsa yine
// kapanır. Kuralın tamamı verisizse bu süre sıfırlanır: kesinti "pod gitti" değildir.
// Grubun cluster'ından hiç ölçüm gelmiyorsa da öyle; cluster dönünce süre baştan
// sayılır. Cluster'ın tek grubu kaybolduysa pod mu gitti, metrik mi kesildi ayırt
// edilemez: Problem açık kalır.
// Değeri sonlu olmayan (±Inf, NaN) grup da yaşıyordur, süre onda da sıfırlanır.
// Süre paysız sayılır, erken kapanmaz. Düzelme: eşiği aşmayan ilk değer.
func StepVMRule(st VMRuleState, s VMRuleSample, r chstore.AlertRule, now time.Time) (VMRuleState, VMRuleAction) {
	switch {
	case s.Present || s.NonFinite || !st.Open || !s.RuleData || s.ClusterLost:
		st.AbsentSince = time.Time{}
	case st.AbsentSince.IsZero():
		st.AbsentSince = now
	}
	if !s.Present || !compare(s.Value, r.Comparator, r.Threshold) {
		st.BreachSince = time.Time{}
		switch {
		case !st.Open:
			return st, VMRuleNone
		case !s.Present && (r.Target == nil || r.Target.NoData != chstore.VMNoDataResolve):
			if st.AbsentSince.IsZero() || now.Sub(st.AbsentSince) < vmRuleGoneAfter {
				return st, VMRuleHold
			}
			st.Open, st.ResolvedAt = false, now
			return st, VMRuleExpire
		}
		st.Open, st.ResolvedAt = false, now
		return st, VMRuleResolve
	}
	if st.BreachSince.IsZero() {
		st.BreachSince = now
	}
	if st.Open {
		return st, VMRuleRefresh
	}
	if !vmRuleElapsed(st.BreachSince, now, r.ForSec) {
		return st, VMRuleNone
	}
	if !st.ResolvedAt.IsZero() && !vmRuleElapsed(st.ResolvedAt, now, r.CooldownSec) {
		return st, VMRuleNone
	}
	st.Open = true
	return st, VMRuleOpen
}

// VMRuleGroupSim — bir grubun simülasyon sonucu.
type VMRuleGroupSim struct {
	Opened  int
	OpenNow bool
	OpenSec int64 // Problem'in açık kaldığı toplam süre
	Events  []RuleEvent
}

// VMRuleSim — bütün grupların toplamı.
type VMRuleSim struct {
	Opened  int
	OpenNow int
	MaxOpen int // aynı anda açık en çok Problem
	Groups  []VMRuleGroupSim
}

// SimulateVMRule — SAF: kural [from, to] boyunca stepSec'te bir değerlendirilseydi.
// Başlangıçta açık Problem yok sayılır. Noktaların damgası ızgaradadır (from + k·step).
// clusterLabel: Ayarlar'daki cluster etiketi ("" = yalnız bilinen adlar).
func SimulateVMRule(series []vmetrics.AlertSeries, r chstore.AlertRule, clusterLabel string, from, to time.Time, stepSec int) VMRuleSim {
	out := VMRuleSim{Groups: make([]VMRuleGroupSim, len(series))}
	if stepSec <= 0 {
		return out
	}
	first, last, step := from.Unix(), to.Unix(), int64(stepSec)
	open := make([]int, max((last-first)/step+1, 0))
	ruleData := make(map[int64]bool, len(open))
	clusters, alive := make([]string, len(series)), map[int64]map[string]bool{}
	for i, s := range series {
		if r.Target != nil {
			clusters[i] = vmetrics.AlertCluster(*r.Target, s.Group, clusterLabel)
		}
		mark := func(t int64) {
			if clusters[i] == "" {
				return
			}
			if alive[t] == nil {
				alive[t] = map[string]bool{}
			}
			alive[t][clusters[i]] = true
		}
		for _, p := range s.Points {
			ruleData[p.T] = true
			mark(p.T)
		}
		for _, t := range s.NonFinite {
			mark(t)
		}
	}
	for i, s := range series {
		at := make(map[int64]float64, len(s.Points))
		for _, p := range s.Points {
			at[p.T] = p.V
		}
		nonFinite := make(map[int64]bool, len(s.NonFinite))
		for _, t := range s.NonFinite {
			nonFinite[t] = true
		}
		g, st := &out.Groups[i], VMRuleState{}
		for k := range open {
			t := first + int64(k)*step
			v, present := at[t]
			var act VMRuleAction
			st, act = StepVMRule(st, VMRuleSample{Present: present, Value: v, NonFinite: nonFinite[t], RuleData: ruleData[t],
				ClusterLost: vmRuleClusterLost(clusters[i], alive[t])}, r, time.Unix(t, 0))
			if act == VMRuleOpen {
				g.Opened++
				g.Events = append(g.Events, RuleEvent{From: t * int64(time.Second), Open: true, Peak: v})
			}
			if n := len(g.Events); n > 0 && g.Events[n-1].Open {
				ev := &g.Events[n-1]
				ev.To, ev.Open = t*int64(time.Second), st.Open
				if present && st.Open {
					ev.Peak = worse(r, ev.Peak, v)
				}
			}
			if st.Open {
				open[k]++
				if k+1 < len(open) {
					g.OpenSec += step
				}
			}
		}
		g.OpenNow = st.Open
		out.Opened += g.Opened
		if st.Open {
			out.OpenNow++
		}
	}
	for _, n := range open {
		out.MaxOpen = max(out.MaxOpen, n)
	}
	return out
}
