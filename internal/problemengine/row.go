package problemengine

import (
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

// writable — Problemin satırı olur mu. Yalnız kullanıcı kuralından, SLO'dan ya da
// "izleme kesildi"den doğan Problemin satırı zaten vardır ve değişmez.
func writable(evs []*pc.Event) bool {
	return slices.ContainsFunc(evs, func(e *pc.Event) bool { return e.Opens && e.Class != pc.ClsCustom && e.Class != pc.ClsMonitor })
}

// row — Problemin satırı. have: yazılmış hâli (boş olabilir): başlangıç anı ve
// operatörün alanları ondan sürer. false: satır kurulamaz (olayı henüz gelmedi)
// ya da yazılmaz.
func (t *term) row(p *pc.Problem, have chstore.Problem, old map[string]chstore.Problem) (chstore.Problem, bool) {
	evs := t.st.Events(p.ID)
	if !writable(evs) || p.Priority == "" {
		return chstore.Problem{}, false
	}
	root := rootEvent(p, evs)
	out := chstore.Problem{ID: p.ID, RuleID: chstore.EngineProblemPrefix + classSlug(p.Class), RuleName: p.Title,
		Severity: chstore.EngineSeverity(p.Priority), Comparator: ">=", Status: "open", StartedAt: p.StartNs}
	if have.ID != "" {
		out.StartedAt = have.StartedAt // tekrar tabanının anahtarı: açılış değişmez
		out.Status, out.Assignee, out.AISummary, out.AISummaryAt = have.Status, have.Assignee, have.AISummary, have.AISummaryAt
	}
	out.Service, out.Kind = rowSubject(p, root, evs, old)
	if rest, ok := strings.CutPrefix(p.Root.Entity, "pod:"); ok {
		out.Pod = rest[strings.LastIndexByte(rest, '/')+1:]
	}
	out.Metric, out.Value, out.Threshold = rowMeasure(root)
	_, why := pc.Priority(p, opened(evs))
	lines := []string{p.Title}
	if p.Root.Entity != "" {
		s := "Kök neden: " + display(p.Root.Entity)
		switch p.Root.Confidence {
		case "weak":
			s += " (güven zayıf)"
		case "unclear":
			s += " (belirsiz)"
		}
		if p.Root.Reason != "" {
			s += ": " + p.Root.Reason
		}
		lines = append(lines, s)
	}
	if s := affected(p, evs); s != "" {
		lines = append(lines, s)
	}
	lines = append(lines, chstore.EnginePriorityLine(p.Priority, why))
	if p.Root.Entity != "" {
		lines = append(lines, chstore.EngineEntityLine(p.Root.Entity))
	}
	out.Description = strings.Join(lines, "\n")
	return out, true
}

func opened(evs []*pc.Event) []*pc.Event {
	return slices.DeleteFunc(slices.Clone(evs), func(e *pc.Event) bool { return e.State == pc.StClosed || e.EndNs > 0 })
}

// rootEvent — satırdaki ölçünün geldiği olay: kökün en ağır açan olayı.
func rootEvent(p *pc.Problem, evs []*pc.Event) *pc.Event {
	var best *pc.Event
	rank := func(e *pc.Event) int {
		n := 0
		if e.Entity != p.Root.Entity {
			n += 100
		}
		if !e.Opens {
			n += 50
		}
		return n + int(e.Class)
	}
	for _, e := range evs { // başlangıç sırasıyla: eşitlikte ilk başlayan
		if best == nil || rank(e) < rank(best) {
			best = e
		}
	}
	return best
}

// rowSubject — satırın servisi ve türü. Kök bir eski satırsa onunki aynen: bakım
// penceresi, kanal ve ekip eşleşmesi değişmez. Kökün servisi yoksa (node, host)
// en yüklü etkilenen servis.
func rowSubject(p *pc.Problem, root *pc.Event, evs []*pc.Event, old map[string]chstore.Problem) (service, kind string) {
	src, _, _ := strings.Cut(root.ID, "@")
	if q, ok := old[src]; ok && root.Entity == p.Root.Entity {
		return q.Service, q.Kind
	}
	switch id := p.Root.Entity; {
	case strings.HasPrefix(id, "db:"):
		return id, chstore.ProblemKindDB
	case strings.HasPrefix(id, "ext:"):
		return id, chstore.ProblemKindExternal
	case root.Entity == id && root.Service != "":
		return root.Service, chstore.ProblemKindService
	}
	load := -1.0
	for _, e := range evs {
		if e.Service != "" && e.Class != pc.ClsInfo && e.Load > load {
			service, load = e.Service, e.Load
		}
	}
	return service, chstore.ProblemKindService
}

// rowMeasure — ölçünün adı, değeri ve olağanı. Hata oranı ve yanıt süresi eski
// satırların adını ve birimini taşır: detaydaki grafik aynı ölçüyü çizer.
func rowMeasure(e *pc.Event) (metric string, value, normal float64) {
	value, normal = e.Observed, e.Base
	if normal <= 0 {
		normal = e.Threshold
	}
	metric = "pm." + e.Measure
	switch e.Measure {
	case pc.MErr:
		metric, value, normal = "error_rate", value*100, normal*100
	case pc.MMedian:
		metric = "p50_ms"
	case pc.MP90:
		metric = "p90_ms"
	}
	if value <= 0 || normal < 0 {
		normal = 0
	}
	return metric, value, normal
}

func affected(p *pc.Problem, evs []*pc.Event) string {
	set := map[string]bool{}
	for _, id := range p.Affected {
		set[id] = true
	}
	for _, e := range evs {
		if e.Class != pc.ClsInfo {
			set[e.Entity] = true
		}
	}
	delete(set, p.Root.Entity)
	ids := sortedKeys(set)
	if len(ids) == 0 {
		return ""
	}
	names := make([]string, 0, rowAffected)
	for _, id := range ids[:min(len(ids), rowAffected)] {
		names = append(names, display(id))
	}
	s := "Etkilenen: " + strings.Join(names, ", ")
	if n := len(ids) - len(names); n > 0 {
		s += fmt.Sprintf(" ve %d varlık daha", n)
	}
	return s
}

// display — varlık kimliğinin okunur adı.
func display(id string) string {
	kind, rest, ok := strings.Cut(id, ":")
	if !ok {
		return id
	}
	switch kind {
	case "svc", "endpoint", "db", "queue", "ext", "host":
		return rest
	case "node", "pod", "wl":
		return rest[strings.LastIndexByte(rest, '/')+1:]
	}
	return id
}

func classSlug(c pc.Class) string {
	switch c {
	case pc.ClsUnavail:
		return chstore.EngineClassUnavail
	case pc.ClsError:
		return chstore.EngineClassError
	case pc.ClsSlow:
		return chstore.EngineClassSlow
	}
	return chstore.EngineClassResource
}

func classOf(ruleID string) pc.Class {
	switch strings.TrimPrefix(ruleID, chstore.EngineProblemPrefix) {
	case chstore.EngineClassUnavail:
		return pc.ClsUnavail
	case chstore.EngineClassError:
		return pc.ClsError
	case chstore.EngineClassSlow:
		return pc.ClsSlow
	}
	return pc.ClsResource
}

// due — SAF: satır yazılmalı mı. Karar (öncelik, sınıf, özne, kök) değişince
// hemen; yalnız sayılar oynadıysa en çok slowEvery'de bir.
func due(have, next chstore.Problem, age time.Duration) bool {
	key := func(p chstore.Problem) [5]string {
		return [5]string{p.RuleID, p.Severity, p.Service, chstore.EngineRowPriority(p), chstore.EngineRowEntity(p)}
	}
	if key(have) != key(next) {
		return true
	}
	return age >= slowEvery && (have.Description != next.Description || have.RuleName != next.RuleName || have.Value != next.Value)
}

// coveredBy — SAF: eski kayıt → onu karşılayan açık v2 Problemi.
func coveredBy(cur []*pc.Problem, old []chstore.Problem) map[string]string {
	m := newMatcher(cur)
	ids := make([]string, 0, len(m.open))
	for _, p := range cur {
		if p.Status == "open" || p.Status == "analysis" {
			ids = append(ids, p.ID)
		}
	}
	out := map[string]string{}
	for _, p := range old {
		if i, ok := m.find(p); ok && m.open[i] {
			out[p.ID] = ids[i]
		}
	}
	return out
}

func mapKeys[V any](m map[string]V) iter.Seq[string] { return maps.Keys(m) }
