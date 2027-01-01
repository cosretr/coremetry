package problemengine

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	// ledgerGap — kendi tespitinin bundan uzun arası kesintidir, dönem baştan
	// başlar. Lider değişimi ve sürüm geçişi kesinti değildir.
	ledgerGap     = time.Hour
	ledgerKeep    = chstore.EngineLedgerDays * day
	maxCovered    = 500
	seriesPerUnit = 4 // istek, hata, p50, p90
)

// ledger — geçiş kararının birikimli verisi (karar 3). Rapor blob'uyla taşınır.
type ledger struct {
	d       chstore.ProblemEngineTransition
	fresh   bool            // bu liderlikte henüz tik görmedi
	old     map[string]bool // görülen eski kayıtlar
	p1      map[string]bool // P1 sayılmış, hâlâ görünen eski kayıtlar
	covered map[string]bool
}

func newLedger(prev *chstore.ProblemEngineTransition) *ledger {
	l := &ledger{fresh: true, old: map[string]bool{}, p1: map[string]bool{}, covered: map[string]bool{}}
	if prev != nil {
		l.d = *prev
		for _, id := range prev.Covered {
			l.covered[id] = true
		}
	}
	return l
}

// counted — SAF: günlük kıyasa giren eski aile. Sunucu kayıtları bildirimsizdir,
// v2 de bildirmez.
func counted(ruleID string) bool {
	switch ruleID {
	case chstore.RuleHostDisk, chstore.RuleHostService, chstore.RuleIISPool:
		return false
	}
	return chstore.EngineOwnsRule(ruleID)
}

// tick — bir tikin eski kayıtları (açık ve yeni kapanan) ve v2'nin açılışları.
// hits: açık bir v2 Problemiyle eşleşen eski kayıtlar. opened: türüne göre v2'nin
// açtıkları. explain: v2 bu kaydı şu an neden açmıyor (whyNot).
func (l *ledger) tick(open, resolved []chstore.Problem, hits map[string]bool, opened map[string]int, explain func(chstore.Problem) string, now time.Time) {
	nowNs := now.UnixNano()
	if l.d.OwnSince == 0 || nowNs-l.d.LastAt > int64(ledgerGap) {
		*l = *newLedger(&chstore.ProblemEngineTransition{OwnSince: nowNs, LastAt: nowNs})
	}
	last := l.d.LastAt
	l.d.LastAt = nowNs
	today := l.today(now)
	today.Minutes++
	for k, n := range opened {
		today.New += n
		bump(&today.NewBy, k, n)
	}

	missed := map[string]int{}
	for i, m := range l.d.Missed {
		missed[m.ID] = i
	}
	cfg := chstore.CurrentProblemPriority()
	seen, isOpen := map[string]bool{}, map[string]bool{}
	add := func(p chstore.Problem) {
		if seen[p.ID] || !counted(p.RuleID) {
			return
		}
		seen[p.ID] = true
		// Liderliğin ilk tikinde eski liderin saydıkları yeniden sayılmaz.
		isNew := !l.fresh || p.StartedAt > last
		if !l.old[p.ID] && isNew {
			today.Old++
			bump(&today.OldBy, legacyFamily(p.RuleID), 1)
		}
		prio, why := chstore.PreviewProblemPriority(p, nowNs, cfg)
		if prio != "P1" {
			return
		}
		if !l.p1[p.ID] && isNew {
			today.OldP1++
		}
		l.p1[p.ID] = true
		i, listed := missed[p.ID]
		if !listed && !l.covered[p.ID] {
			i, listed = len(l.d.Missed), true
			missed[p.ID] = i
			l.d.Missed = append(l.d.Missed, chstore.ProblemEngineMissed{ID: p.ID, RuleID: p.RuleID, Service: p.Service,
				Reason: why, StartedAt: p.StartedAt, P1At: nowNs, Pending: true})
		}
		// Gerekçe karar verilirken geçerli olandır: süre dolunca donar.
		if listed && p.Status == "open" && !hits[p.ID] && (l.d.Missed[i].Pending || l.d.Missed[i].Why == "") {
			if s := explain(p); s != "" {
				l.d.Missed[i].Why = s
			}
		}
	}
	for id := range hits {
		l.covered[id] = true
	}
	for _, p := range open {
		isOpen[p.ID] = true
		add(p)
	}
	for _, p := range resolved {
		if p.StartedAt > l.d.OwnSince { // dönemden önce kapanan arıza v2'nin değildir
			add(p)
		}
	}
	for id := range l.p1 {
		if !seen[id] {
			delete(l.p1, id)
		}
	}
	for id := range l.covered {
		if !isOpen[id] && !seen[id] {
			delete(l.covered, id)
		}
	}
	l.old, l.fresh = seen, false
	l.settle(isOpen, hits, nowNs)
	l.d.Covered = sortedKeys(l.covered)
	l.d.Covered = l.d.Covered[:min(len(l.d.Covered), maxCovered)]
}

// settle — kapsanan, eskiyen ve süresi dolan kaçırılmış P1'ler.
func (l *ledger) settle(isOpen, hits map[string]bool, nowNs int64) {
	l.d.Missed = slices.DeleteFunc(l.d.Missed, func(m chstore.ProblemEngineMissed) bool {
		return hits[m.ID] || m.P1At < nowNs-int64(ledgerKeep) && !isOpen[m.ID]
	})
	for i := range l.d.Missed {
		m := &l.d.Missed[i]
		m.Closed = !isOpen[m.ID]
		m.Pending = !m.Closed && nowNs-m.P1At < chstore.EngineMissedGraceNs
	}
	slices.SortStableFunc(l.d.Missed, func(a, b chstore.ProblemEngineMissed) int {
		return cmp.Or(cmp.Compare(b.P1At, a.P1At), strings.Compare(a.ID, b.ID))
	})
	if n := len(l.d.Missed) - chstore.EngineMissedMax; n > 0 {
		l.d.Missed, l.d.MissedDropped = l.d.Missed[:chstore.EngineMissedMax], l.d.MissedDropped+n
	}
}

func bump(m *map[string]int, k string, n int) {
	if *m == nil {
		*m = map[string]int{}
	}
	(*m)[k] += n
}

// today — bugünün satırı; 7 günden eskiler düşer.
func (l *ledger) today(now time.Time) *chstore.ProblemEngineDay {
	name := now.Local().Format(time.DateOnly)
	if n := len(l.d.Days); n == 0 || l.d.Days[n-1].Day != name {
		l.d.Days = append(l.d.Days, chstore.ProblemEngineDay{Day: name})
		l.d.Days = l.d.Days[max(0, len(l.d.Days)-chstore.EngineLedgerDays-1):]
	}
	return &l.d.Days[len(l.d.Days)-1]
}

// sent — bu tikte bildirilen ya da bildirim açık olsa bildirilecek Problemler.
func (l *ledger) sent(prios []string, now time.Time) {
	if len(prios) == 0 {
		return
	}
	today := l.today(now)
	for _, p := range prios {
		today.Would++
		if p == "P1" {
			today.WouldP1++
		}
	}
}

// report — rapora giren kopya.
func (l *ledger) report(multi map[string]int, known bool, c *chstore.ProblemEngineCoverage) *chstore.ProblemEngineTransition {
	d := l.d
	d.Missed, d.Days = append([]chstore.ProblemEngineMissed{}, d.Missed...), slices.Clone(d.Days)
	for i := range d.Days {
		d.Days[i].NewBy, d.Days[i].OldBy = maps.Clone(d.Days[i].NewBy), maps.Clone(d.Days[i].OldBy)
	}
	d.Clusters = nil
	if known {
		d.Clusters = clusterCost(multi, c)
	}
	return &d
}

// clusterCost — SAF, karar 9: cluster başına ayrı ölçüm kaç seri ekler. Servis
// başına düşen özne (kendisi, bağımlılık çiftleri, rotalar) filo ortalamasıdır.
func clusterCost(multi map[string]int, c *chstore.ProblemEngineCoverage) *chstore.ProblemEngineClusters {
	out := &chstore.ProblemEngineClusters{Services: len(multi)}
	for _, n := range multi {
		out.Extra += n - 1
	}
	if c != nil && c.Services > 0 {
		units := float64(c.Services+c.Pairs+c.Routes) / float64(c.Services)
		out.Series = int(float64(out.Extra)*units*seriesPerUnit + 0.5)
	}
	return out
}

// multiCluster — SAF: birden çok cluster'da pod'u olan servis → cluster sayısı.
func multiCluster(views []*entity.LiveView) map[string]int {
	in := map[string]map[string]bool{}
	for _, v := range views {
		if v == nil {
			continue
		}
		for _, p := range v.Pods {
			for _, s := range p.Services {
				if in[s.Name] == nil {
					in[s.Name] = map[string]bool{}
				}
				in[s.Name][v.ClusterID] = true
			}
		}
	}
	out := map[string]int{}
	for name, cs := range in {
		if len(cs) > 1 {
			out[name] = len(cs)
		}
	}
	return out
}

// sendable — Problemin en az bir açan olayı v2'nin bildirdiği ailedendir.
func (t *term) sendable(id string) bool {
	return slices.ContainsFunc(t.st.Events(id), func(e *pc.Event) bool {
		src, _, _ := strings.Cut(e.ID, "@")
		return e.Opens && !oldChannel(e) && !t.muted[src]
	})
}
