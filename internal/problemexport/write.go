package problemexport

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/problemdetect"
)

const (
	maxRows      = 20_000 // ml_events ve bildirim kaydı
	maxRelations = 5_000  // tek okuma
	maxIDs       = 500

	maxWindows  = 40
	maxServices = 40
	maxCallers  = 15
	windowHours = 3
	leadIn      = 30 * time.Minute // başlangıçtan önce
	follow      = 90 * time.Minute // başlangıçtan sonra en çok
	tail        = 15 * time.Minute // kapanıştan sonra

	measureFor = 60 * time.Second // ölçüm okumasının toplamı
	maxBytes   = 128 << 20        // açılmış hâl
)

// Source — dışa aktarmanın okumaları (*chstore.Store karşılar).
type Source interface {
	ReadProblemEngine(ctx context.Context) (chstore.ProblemEngineSetting, error)
	GetProblemEngineShadow(ctx context.Context) (json.RawMessage, bool, error)
	GetProblemEngineHistory(ctx context.Context) ([]chstore.EngineHistoryRow, error)
	ReplayProblems(ctx context.Context, from, to time.Time) ([]chstore.Problem, bool, error)
	OpenProblemsSnapshot(ctx context.Context) (*chstore.OpenProblems, error)
	EngineExportEvents(ctx context.Context, from, to time.Time, limit int) ([]chstore.MLEvent, bool, error)
	EngineExportSends(ctx context.Context, from, to time.Time, limit int) ([]chstore.EngineSendRecord, bool, error)
	EntityRelationsFor(ctx context.Context, rel string, ids []string, byChild bool, at time.Time, limit int) ([]entity.Relation, error)
	ListProblemVerdicts(ctx context.Context) ([]chstore.ProblemVerdict, error)
}

// Options — dışa aktarma isteği.
type Options struct {
	Version  string
	From, To time.Time
	VM       problemdetect.RecordVM // nil ya da ayarsız: ölçüm yok
	Priority chstore.ProblemPriorityConfig
	Flush    func() // her bölüm ve sorgudan sonra; bağlantı boşta kalmasın
}

// Stats — denetim kaydı için özet.
type Stats struct {
	Engine, Old, Events, Windows, VMQueries int
	Bytes                                   int64
	Truncated                               map[string]string
}

// writer — bölüm bölüm JSON; Flush her çağrıda gzip'in elindekini de iter.
type writer struct {
	gz    *gzip.Writer
	b     *bufio.Writer
	n     int64
	first bool
	flush func()
	err   error
}

func (w *writer) raw(b []byte) {
	if w.err == nil {
		_, w.err = w.b.Write(b)
		w.n += int64(len(b))
	}
}

func (w *writer) key(k string) {
	if !w.first {
		w.raw([]byte(","))
	}
	w.first = false
	w.raw(fmt.Appendf(nil, "%q:", k))
}

func (w *writer) value(v any) {
	b, err := clean(v)
	if err != nil && w.err == nil {
		w.err = err
	}
	w.raw(b)
}

func (w *writer) section(k string, v any) { w.key(k); w.value(v); w.push() }

// list — büyük bölüm satır satır: bellekte ikinci kopya oluşmaz.
func list[T any](w *writer, k string, rows []T) {
	w.key(k)
	w.raw([]byte("["))
	for i, r := range rows {
		if i > 0 {
			w.raw([]byte(","))
		}
		w.value(r)
	}
	w.raw([]byte("]"))
	w.push()
}

func (w *writer) push() {
	if w.err == nil {
		w.err = w.b.Flush()
	}
	if w.err == nil {
		w.err = w.gz.Flush()
	}
	if w.flush != nil {
		w.flush()
	}
}

// Write — dosyayı gzip'li yazar. Okunamayan ya da kesilen bölüm Truncated'a
// yazılır, dosya yine tamamlanır: yanıt çoktan başlamıştır.
func Write(ctx context.Context, dst io.Writer, src Source, o Options) (Stats, error) {
	gz := gzip.NewWriter(dst)
	w := &writer{gz: gz, b: bufio.NewWriterSize(gz, 64<<10), first: true, flush: o.Flush}
	st := Stats{Truncated: map[string]string{}}
	note := func(k string, cut bool, err error, why string) {
		switch {
		case err != nil:
			st.Truncated[k] = "okunamadı: " + Scrub(err.Error())
		case cut:
			st.Truncated[k] = why
		}
	}
	w.raw([]byte("{"))
	w.section("schema", Schema)
	w.section("version", o.Version)
	w.section("exportedAt", time.Now().UnixNano())
	w.section("from", o.From.UnixNano())
	w.section("to", o.To.UnixNano())

	set, err := src.ReadProblemEngine(ctx)
	note("setting", false, err, "")
	w.section("setting", set)
	var rep *chstore.ProblemEngineShadow
	if raw, ok, err := src.GetProblemEngineShadow(ctx); err != nil {
		note("report", false, err, "")
	} else if ok {
		if err := json.Unmarshal(raw, &rep); err != nil {
			rep = nil
			note("report", false, err, "")
		}
	}
	w.section("report", rep)

	rows, cut, err := src.ReplayProblems(ctx, o.From, o.To)
	note("problems", cut, err, "satır tavanı doldu; en yeniler yok")
	if snap, err := src.OpenProblemsSnapshot(ctx); err != nil {
		note("openProblems", false, err, "")
	} else {
		for _, p := range snap.All() { // dönemden önce açılmış, hâlâ açık
			if p.StartedAt < o.From.UnixNano() {
				rows = append(rows, *p)
			}
		}
	}
	past, err := src.GetProblemEngineHistory(ctx)
	note("history", false, err, "")
	rows, times := withHistory(rows, past, o.From.UnixNano(), o.To.UnixNano())
	engine, old := split(rows, o.Priority)
	for i := range engine {
		if h, ok := times[engine[i].ID]; ok {
			engine[i].OpenedAt, engine[i].P1At = h.OpenedAt, h.P1At
		}
	}
	st.Engine, st.Old = len(engine), len(old)
	list(w, "engine", engine)
	list(w, "old", old)

	evs, cut, err := src.EngineExportEvents(ctx, o.From, o.To, maxRows)
	note("events", cut, err, fmt.Sprintf("en yeni %d olay", maxRows))
	for i := range evs {
		evs[i].VerdictBy = ""
	}
	st.Events = len(evs)
	list(w, "events", evs)

	rels, cut, err := relations(ctx, src, engine, old, rep)
	note("relations", cut, err, "bağ tavanı doldu")
	list(w, "relations", rels)

	vs, err := src.ListProblemVerdicts(ctx)
	note("verdicts", false, err, "")
	vs = slices.DeleteFunc(vs, func(v chstore.ProblemVerdict) bool { return v.At < o.From.UnixNano() || v.At >= o.To.UnixNano() })
	for i := range vs {
		vs[i].By = ""
	}
	list(w, "verdicts", vs)

	sends, cut, err := src.EngineExportSends(ctx, o.From, o.To, maxRows)
	note("sends", cut, err, fmt.Sprintf("en yeni %d kayıt", maxRows))
	list(w, "sends", sends)

	w.measure(ctx, o, plan(engine, old, rep, rels, o.To), &st)
	w.section("vmQueries", st.VMQueries)
	w.section("truncated", st.Truncated)
	w.raw([]byte("}\n"))
	if w.err == nil {
		w.err = w.b.Flush()
	}
	st.Bytes = w.n
	if err := gz.Close(); w.err == nil {
		w.err = err
	}
	return st, w.err
}

// measure — planlanan pencereler, önem sırasıyla; süre ya da boyut dolunca kalanı
// yazılmaz ve söylenir.
func (w *writer) measure(ctx context.Context, o Options, ws []Window, st *Stats) {
	w.key("windows")
	w.raw([]byte("["))
	defer func() { w.raw([]byte("]")); w.push() }()
	if len(ws) == 0 {
		return
	}
	if o.VM == nil || !o.VM.Configured() {
		st.Truncated["windows"] = "VictoriaMetrics ayarlı değil: ölçüm dakikası yok"
		return
	}
	over := 0
	if len(ws) > maxWindows {
		over, ws = len(ws)-maxWindows, ws[:maxWindows]
	}
	mctx, cancel := context.WithTimeout(ctx, measureFor)
	defer cancel()
	rec, err := problemdetect.NewRecorder(mctx, o.VM, o.To)
	if err != nil {
		st.Truncated["windows"] = "ölçüm okunamadı: " + Scrub(err.Error())
		return
	}
	rec.Beat = w.push
	for i, x := range ws {
		if mctx.Err() != nil || w.n > maxBytes || w.err != nil {
			over += len(ws) - i
			break
		}
		from := time.Unix(x.From, 0)
		var cut bool
		x.Lines, cut, err = rec.Window(mctx, x.Services, from, from.Add(time.Duration(x.Minutes)*time.Minute))
		if x.Cut = x.Cut || cut; err != nil {
			x.Error = err.Error()
		}
		if i > 0 {
			w.raw([]byte(","))
		}
		w.value(x)
		w.push()
		st.Windows++
	}
	st.VMQueries = rec.Queries
	if over > 0 {
		st.Truncated["windows"] = fmt.Sprintf("%d pencerenin ölçümü yok: pencere, süre ya da boyut sınırı", over)
	}
}

// withHistory — SAF: tabloda satırı olmayan motor Problemleri (gölge) geçmişten
// eklenir; tablodaki satır aynen kalır. Dönemde süren ya da başlayan alınır.
func withHistory(rows []chstore.Problem, past []chstore.EngineHistoryRow, from, to int64) ([]chstore.Problem, map[string]chstore.EngineHistoryRow) {
	have, times := map[string]bool{}, map[string]chstore.EngineHistoryRow{}
	for _, p := range rows {
		have[p.ID] = true
	}
	for _, h := range past {
		if h.StartedAt >= to || h.ResolvedAt != nil && *h.ResolvedAt < from {
			continue
		}
		times[h.ID] = h
		if !have[h.ID] {
			rows = append(rows, h.Problem)
		}
	}
	return rows, times
}

// split — SAF: motorun satırları ve eskiler, başlangıç sırasıyla; aynı satır bir kez.
func split(rows []chstore.Problem, cfg chstore.ProblemPriorityConfig) (engine, old []Problem) {
	seen := map[string]bool{}
	slices.SortStableFunc(rows, func(a, b chstore.Problem) int {
		return cmp.Or(cmp.Compare(a.StartedAt, b.StartedAt), strings.Compare(a.ID, b.ID))
	})
	for _, p := range rows {
		if seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		if chstore.IsEngineProblem(p.RuleID) {
			if f, ok := chstore.ParseEngineFacts(p.Description); ok {
				p.Facts = &f
			}
			engine = append(engine, cleanRow(p, chstore.EngineRowPriority(p)))
			continue
		}
		prio, _ := chstore.PreviewProblemPriority(p, p.StartedAt, cfg)
		old = append(old, cleanRow(p, prio))
	}
	return engine, old
}

// roots — SAF: satırın köküyle ilgili varlıklar; kök ilk.
func roots(p Problem) []string {
	var out []string
	if p.Facts != nil && p.Facts.Entity != "" {
		out = append(out, p.Facts.Entity)
	}
	switch {
	case p.Service == "":
	case p.Kind == "" || p.Kind == chstore.ProblemKindService:
		out = append(out, entity.ServiceID(p.Service))
	default:
		out = append(out, p.Service)
	}
	return out
}

// missed — SAF: yeni motorun açmadığı eski P1'ler.
func missed(rep *chstore.ProblemEngineShadow) map[string]bool {
	out := map[string]bool{}
	if rep != nil && rep.Transition != nil {
		for _, m := range rep.Transition.Missed {
			out[m.ID] = true
		}
	}
	return out
}

// relations — köklerin çağıranları, çağırdıkları ve iş yükleri.
func relations(ctx context.Context, src Source, engine, old []Problem, rep *chstore.ProblemEngineShadow) (out []Relation, cut bool, err error) {
	set, lost := map[string]bool{}, missed(rep)
	add := func(p Problem) {
		for _, id := range roots(p) {
			set[id] = true
		}
	}
	for _, p := range engine {
		add(p)
		if p.Facts != nil {
			for _, n := range p.Facts.Affected {
				set[entity.ServiceID(n)] = true
			}
		}
	}
	for _, p := range old {
		if lost[p.ID] || p.SendPriority == "P1" {
			add(p)
		}
	}
	ids := slices.Sorted(maps.Keys(set))
	if len(ids) > maxIDs {
		ids, cut = ids[:maxIDs], true
	}
	if len(ids) == 0 {
		return nil, false, nil
	}
	seen := map[Relation]bool{}
	for _, q := range []struct {
		rel     string
		byChild bool
	}{{entity.RelCalls, false}, {entity.RelCalls, true}, {entity.RelServes, true}} {
		rs, err := src.EntityRelationsFor(ctx, q.rel, ids, q.byChild, time.Time{}, maxRelations)
		if err != nil {
			return out, cut, err
		}
		cut = cut || len(rs) >= maxRelations
		for _, r := range rs {
			if x := (Relation{Type: r.Type, Cluster: r.ClusterID, Parent: r.ParentID, Child: r.ChildID}); !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
	}
	return out, cut, nil
}

// plan — SAF: ölçülecek pencereler. Motorun Problemleri ve eskinin açıp yeninin
// açmadığı P1'ler; örtüşenler birleşir. Sıra: P1 ve kaçanlar önce, sonra yeniden
// eskiye.
func plan(engine, old []Problem, rep *chstore.ProblemEngineShadow, rels []Relation, now time.Time) []Window {
	callers := map[string][]string{}
	for _, r := range rels {
		if r.Type == entity.RelCalls {
			callers[r.Child] = append(callers[r.Child], r.Parent)
		}
	}
	type item struct {
		p    Problem
		rank int
	}
	var items []item
	for _, p := range engine {
		items = append(items, item{p, map[string]int{"P2": 1, "P3": 2}[p.SendPriority]})
	}
	lost := missed(rep)
	for _, p := range old {
		if lost[p.ID] {
			items = append(items, item{p, 0})
		}
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(a.p.StartedAt, b.p.StartedAt) })

	type slot struct {
		from, to time.Time
		rank     int
		w        Window
		svcs     map[string]bool
	}
	var slots []*slot
	for _, it := range items {
		start := time.Unix(0, it.p.StartedAt)
		end := now
		if it.p.ResolvedAt != nil {
			end = time.Unix(0, *it.p.ResolvedAt).Add(tail)
		}
		from, to := start.Add(-leadIn), earliest(end, start.Add(follow), now)
		if !to.After(start) {
			continue
		}
		var s *slot
		if n := len(slots); n > 0 && from.Before(slots[n-1].to) && to.Sub(slots[n-1].from) <= windowHours*time.Hour {
			s = slots[n-1]
			if to.After(s.to) {
				s.to = to
			}
			s.rank = min(s.rank, it.rank)
		} else {
			s = &slot{from: from, to: to, rank: it.rank, svcs: map[string]bool{}, w: Window{Onset: it.p.StartedAt}}
			slots = append(slots, s)
		}
		s.w.Problems = append(s.w.Problems, it.p.ID)
		want := roots(it.p)
		for _, id := range slices.Clone(want) {
			cs := callers[id]
			want = append(want, cs[:min(len(cs), maxCallers)]...)
		}
		if it.p.Facts != nil {
			for _, n := range it.p.Facts.Affected {
				want = append(want, entity.ServiceID(n))
			}
		}
		for _, id := range want {
			n, ok := strings.CutPrefix(id, "svc:")
			switch {
			case !ok || n == "" || s.svcs[n]:
			case len(s.svcs) >= maxServices:
				s.w.Cut = true
			default:
				s.svcs[n] = true
			}
		}
	}
	slots = slices.DeleteFunc(slots, func(s *slot) bool { return len(s.svcs) == 0 })
	slices.SortStableFunc(slots, func(a, b *slot) int { return cmp.Or(cmp.Compare(a.rank, b.rank), b.from.Compare(a.from)) })
	out := make([]Window, len(slots))
	for i, s := range slots {
		s.w.From = s.from.Truncate(time.Minute).Unix()
		s.w.Minutes = int(s.to.Truncate(time.Minute).Sub(s.from.Truncate(time.Minute)) / time.Minute)
		s.w.Services = slices.Sorted(maps.Keys(s.svcs))
		out[i] = s.w
	}
	return out
}

func earliest(ts ...time.Time) time.Time { return slices.MinFunc(ts, time.Time.Compare) }
