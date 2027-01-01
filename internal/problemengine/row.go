package problemengine

import (
	"iter"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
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
	why := p.Why
	if why == "" { // yeni lider: olay henüz ölçülmedi
		_, why = chstore.PreviewProblemPriority(have, 0, chstore.CurrentProblemPriority())
	}
	facts := rowFacts(p, root, evs)
	out.Facts = &facts
	out.Description = chstore.EngineDescription(p.Title, p.Priority, why, facts)
	return out, true
}

// rowFacts — satırın yapılı hâli. Ekran ve mail metin ayrıştırmaz; cümleleri
// chstore.EngineDescription aynı değerlerden kurar.
func rowFacts(p *pc.Problem, root *pc.Event, evs []*pc.Event) chstore.EngineFacts {
	f := chstore.EngineFacts{Entity: p.Root.Entity, EndNs: p.EndNs, Cause: p.Root.Cause, Reason: p.Root.Reason}
	if p.Root.Entity != "" {
		f.Root, f.RootSure = display(p.Root.Entity), p.Root.Confidence == pc.ConfStrong
	}
	if e := root; e.Observed > 0 {
		f.Now, f.Peak, f.Normal = e.Observed, max(e.Peak, e.Observed), e.Base
		f.NormalKnown = e.Base > 0
		switch e.Measure {
		case pc.MErr, pc.MDepErr:
			f.Unit = "%"
			f.Now, f.Peak, f.Normal = f.Now*100, f.Peak*100, f.Normal*100
		case pc.MMedian, pc.MP90, pc.MDepLat:
			f.Unit = "ms"
		case pc.MLag:
			f.Unit = "kayıt"
		default:
			f.Now, f.Peak, f.Normal, f.NormalKnown = 0, 0, 0, false
		}
	}
	f.FailedPeak, f.FailedTotal = math.Round(root.FailedPeak), math.Round(root.FailedTotal)
	names, services := affected(p, evs)
	f.AffectedCount, f.AffectedServices = len(names), services
	f.Affected = names[:min(len(names), rowAffected)]
	for _, e := range evs { // yük artışı neden değil, yanında duran bilgidir
		if e.Measure == pc.MLoad && e.Base > 0 && e.Service == root.Service && e.Peak >= 2*e.Base {
			f.LoadTimes = max(f.LoadTimes, e.Peak/e.Base)
		}
	}
	return f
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

// affected — kök dışında bozulan varlıkların adları ve kaçının servis olduğu.
// Endpoint ve pod servisine sayılır.
func affected(p *pc.Problem, evs []*pc.Event) (names []string, services int) {
	set, svcs := map[string]bool{}, map[string]bool{}
	for _, id := range p.Affected {
		set[id] = true
	}
	for _, e := range evs {
		if e.Class == pc.ClsInfo {
			continue
		}
		if e.Service != "" && (e.Kind == "endpoint" || e.Kind == "pod" || e.Kind == "workload") {
			set[entity.ServiceID(e.Service)] = true
			continue
		}
		set[e.Entity] = true
	}
	delete(set, p.Root.Entity)
	rootSvc := ""
	for _, e := range evs {
		if e.Entity == p.Root.Entity && e.Service != "" {
			rootSvc = entity.ServiceID(e.Service)
		}
	}
	delete(set, rootSvc)
	for _, id := range sortedKeys(set) {
		names = append(names, display(id))
		if strings.HasPrefix(id, "svc:") && !svcs[id] {
			svcs[id] = true
			services++
		}
	}
	return names, services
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
