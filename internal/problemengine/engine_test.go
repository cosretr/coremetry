package problemengine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
)

var (
	_ Reader = (*chstore.Store)(nil)
	_ Writer = (*chstore.Store)(nil)
)

type fake struct {
	ml           []chstore.MLEvent
	mlTrunc      bool
	open         []chstore.Problem
	resolved     []chstore.Problem
	rels         []entity.Relation
	relErr       error
	relFull      bool
	counts       map[string]int
	index        []byte
	indexErr     error
	mlErr        error
	saveErr      error
	indexSaveErr error
	shadowErr    error

	reads    int
	relReads int
	indexes  [][]byte
	past     []chstore.EngineHistoryRow
	pastN    int
	pastErr  error
	reports  []chstore.ProblemEngineShadow
}

func (f *fake) ProblemEngineMLEvents(context.Context, time.Time, int) ([]chstore.MLEvent, bool, error) {
	f.reads++
	return f.ml, f.mlTrunc, f.mlErr
}
func (f *fake) ProblemEngineDetectorCounts(context.Context, time.Time) (map[string]int, error) {
	f.reads++
	return f.counts, nil
}
func (f *fake) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) {
	f.reads++
	return chstore.NewOpenProblems(f.open), nil
}
func (f *fake) ResolvedProblemsBetween(context.Context, time.Time, time.Time) ([]chstore.Problem, error) {
	f.reads++
	return f.resolved, nil
}
func (f *fake) EntityRelationsFor(_ context.Context, rel string, ids []string, byChild bool, _ time.Time, limit int) ([]entity.Relation, error) {
	f.reads++
	f.relReads++
	if f.relErr != nil {
		return nil, f.relErr
	}
	if f.relFull {
		return make([]entity.Relation, limit), nil
	}
	var out []entity.Relation
	for _, r := range f.rels {
		end := r.ParentID
		if byChild {
			end = r.ChildID
		}
		if r.Type == rel && slices.Contains(ids, end) {
			out = append(out, r)
		}
	}
	return out, nil
}
func (f *fake) GetProblemEngineIndex(context.Context) ([]byte, bool, error) {
	f.reads++
	return f.index, len(f.index) > 0, f.indexErr
}
func (f *fake) GetProblemEngineShadow(context.Context) (json.RawMessage, bool, error) {
	f.reads++
	if len(f.reports) == 0 || f.shadowErr != nil {
		return nil, false, f.shadowErr
	}
	raw, err := json.Marshal(f.reports[len(f.reports)-1])
	return raw, true, err
}
func (f *fake) GetMLConfig(context.Context) chstore.MLConfig {
	f.reads++
	return chstore.DefaultMLConfig()
}
func (f *fake) SaveProblemEngineShadow(_ context.Context, r chstore.ProblemEngineShadow) error {
	if f.saveErr == nil {
		f.reports = append(f.reports, r)
	}
	return f.saveErr
}
func (f *fake) GetProblemEngineHistory(context.Context) ([]chstore.EngineHistoryRow, error) {
	return f.past, f.pastErr
}
func (f *fake) SaveProblemEngineHistory(_ context.Context, rows []chstore.EngineHistoryRow) error {
	f.past, f.pastN = rows, f.pastN+1
	return nil
}
func (f *fake) SaveProblemEngineIndex(_ context.Context, raw []byte) error {
	err := errors.Join(f.saveErr, f.indexSaveErr)
	if err == nil {
		f.indexes = append(f.indexes, raw)
		f.index = raw
	}
	return err
}

type leader bool

func (l *leader) IsLeader() bool { return bool(*l) }

func lead() *leader { l := leader(true); return &l }

// Testler gölge kipinde koşar; varsayılan kapalıdır.
func TestMain(m *testing.M) {
	chstore.SetProblemEngineModeForTest(chstore.ProblemEngineShadowMode)
	m.Run()
}

var t0 = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

func at(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }

func errRate(id, svc string, start, seen time.Time) chstore.MLEvent {
	return chstore.MLEvent{ID: id, Detector: "svc_error_rate", Signal: "trace", Stage: "shadow", Service: svc, StartedAt: start.UnixNano(), LastSeen: seen.UnixNano(),
		WindowSec: 300, Baseline: 0.01, Observed: 0.4, Evidence: `{"source":"vm","measure":"svc_err_ratio","ratios":[0.4,0.4,0.4,0.4,0.4],"loads":[500,500,500,500,500],"threshold":0.02,"peak":0.4}`}
}

func calls(from, to string) entity.Relation {
	return entity.Relation{Type: entity.RelCalls, ParentID: from, ChildID: to}
}

// run — from..to dakikalarında dakikada bir tik; olayları her tikte tazeler.
func run(t *testing.T, e *Engine, f *fake, from, to int) {
	t.Helper()
	for m := from; m <= to; m++ {
		for i := range f.ml {
			if f.ml[i].Stage != chstore.MLStageClosed {
				f.ml[i].LastSeen = at(m).UnixNano()
			}
		}
		if err := e.Tick(context.Background(), at(m)); err != nil {
			t.Fatalf("dk %d: %v", m, err)
		}
	}
}

func actives(e *Engine) []*pc.Problem {
	var out []*pc.Problem
	for _, p := range e.term.st.Problems() {
		if p.Status == "open" || p.Status == "analysis" {
			out = append(out, p)
		}
	}
	return out
}

func TestOffAndNonLeaderDoNothing(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	l := lead()
	e := New(f, nil, f, l)
	restore := chstore.SetProblemEngineModeForTest(chstore.ProblemEngineOff)
	run(t, e, f, 0, 10)
	restore()
	*l = false
	run(t, e, f, 0, 10)
	if f.reads != 0 || len(f.reports)+len(f.indexes) != 0 {
		t.Fatalf("okuma %d, rapor %d, dizin %d", f.reads, len(f.reports), len(f.indexes))
	}
	*l = true
	run(t, e, f, 11, 11)
	if f.reads == 0 || e.term == nil {
		t.Fatal("lider ve shadow iken koşmadı")
	}
	*l = false
	run(t, e, f, 12, 12)
	if e.term != nil {
		t.Fatal("liderlik bitince bellek atılmadı")
	}
}

// Ayar yokken kip gölgedir: motor koşar, yalnız kendi raporunu yazar.
func TestDefaultModeIsShadow(t *testing.T) {
	defer chstore.SetProblemEngineModeForTest(chstore.DefaultProblemEngine().Mode)()
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	run(t, New(f, nil, f, lead()), f, 0, 5)
	if m := chstore.DefaultProblemEngine().Mode; m != "shadow" || f.reads == 0 {
		t.Fatalf("varsayılan kip %q, okuma %d", m, f.reads)
	}
}

// Writer'da yalnız üç ayar yazımı var ve motor chstore'a başka yoldan ulaşamaz:
// Problem, olay ya da bildirim yazan hiçbir metot Reader'da da yok.
func TestWriterSurfaceLocked(t *testing.T) {
	names := func(v any) []string {
		rt := reflect.TypeOf(v).Elem()
		var out []string
		for i := range rt.NumMethod() {
			out = append(out, rt.Method(i).Name)
		}
		return out
	}
	if got := strings.Join(names((*Writer)(nil)), ","); got != "SaveProblemEngineHistory,SaveProblemEngineIndex,SaveProblemEngineShadow" {
		t.Errorf("Writer: %s", got)
	}
	if got := strings.Join(names((*Reader)(nil)), ","); got != "EntityRelationsFor,GetMLConfig,GetProblemEngineHistory,GetProblemEngineIndex,GetProblemEngineShadow,OpenProblemsSnapshot,ProblemEngineDetectorCounts,ProblemEngineMLEvents,ResolvedProblemsBetween" {
		t.Errorf("Reader: %s", got)
	}
}

func TestLinkedServicesOneProblem(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "shop", t0, t0), errRate("b", "orders", t0, t0)},
		rels: []entity.Relation{calls("svc:shop", "svc:orders")}, counts: map[string]int{"svc_error_rate": 200, "op_latency": 199}}
	f.open = []chstore.Problem{{ID: "o1", RuleID: "anomaly-auto:svc:orders", Service: "orders", Status: "open"},
		{ID: "o2", RuleID: "anomaly-auto:svc:shop", Service: "shop", Status: "open"},
		{ID: "o3", RuleID: "anomaly-auto:svc:other", Service: "other", Status: "open"},
		{ID: "o4", RuleID: "exception-group:x", Service: "lonely", Status: "open"}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 6)
	ps := actives(e)
	if len(ps) != 1 || ps[0].Status != "open" || ps[0].Root.Entity != "svc:orders" {
		t.Fatalf("Problemler: %+v", ps)
	}
	r := f.reports[len(f.reports)-1]
	if r.NewOpen != 1 || r.Both != 2 || r.OldOnly != 1 || r.OldUnmeasured != 1 || r.NewOnly != 0 || r.Rows[0].OldN != 2 {
		t.Errorf("karşılaştırma: %+v", r)
	}
	if r.WouldSend != 1 || !r.CapsKnown || !slices.Equal(r.CappedDetectors, []string{"svc_error_rate"}) {
		t.Errorf("gönderirdim %d, tavan %v", r.WouldSend, r.CappedDetectors)
	}
	if r.Unmapped["anomaly-auto:svc"] != 3 || r.Unmapped["exception-group"] != 1 {
		t.Errorf("eşlenmeyen: %v", r.Unmapped)
	}
	if r.Read.MLRows != 2 || r.Read.OpenRows != 4 || r.TotalMembers != 2 {
		t.Errorf("okuma: %+v, üye %d", r.Read, r.TotalMembers)
	}
}

// Kesilen ya da düşen topoloji o tikte bağ kurdurmaz ve rapora yazılır.
func TestTruncatedTopologyBuildsNoLinks(t *testing.T) {
	for name, f := range map[string]*fake{"dolu okuma": {relFull: true}, "hata": {relErr: errors.New("zaman aşımı")}} {
		f.ml = []chstore.MLEvent{errRate("a", "shop", t0, t0), errRate("b", "orders", t0, t0)}
		f.rels = []entity.Relation{calls("svc:shop", "svc:orders")}
		e := New(f, nil, f, lead())
		run(t, e, f, 0, 1)
		if n := len(actives(e)); n != 2 {
			t.Errorf("%s: %d Problem, bağ kurulmamalıydı", name, n)
		}
		if r := f.reports[0]; !r.Read.TopologyTruncated || (f.relErr != nil) != (r.Read.TopologyError != "") {
			t.Errorf("%s: rapor %+v", name, r.Read)
		}
		// Hatadan sonraki tik yeniden okur: Problemler henüz teyitte, birleşir.
		f.relFull, f.relErr = false, nil
		if name == "hata" {
			run(t, e, f, 2, 4)
			if n := len(actives(e)); n != 1 {
				t.Errorf("%s: düzelince %d Problem", name, n)
			}
			continue
		}
		// Tavana takılan okuma 5 dakikada bir yenilenir: açılmış iki Problem
		// zayıf bağla birleşmez, ilgili olur.
		run(t, e, f, 2, 7)
		ps := actives(e)
		if len(ps) != 2 || e.term.topo.truncated || !slices.Contains(ps[0].Related, ps[1].ID) {
			t.Errorf("%s: düzelince %+v", name, ps)
		}
	}
}

// Yüzlerce log olayı topolojiyi "kesildi"ye düşürmez; okuma bütçesi de artmaz.
func TestInfoServicesDoNotStarveTopology(t *testing.T) {
	f := &fake{}
	for i := range 700 {
		f.ml = append(f.ml, chstore.MLEvent{ID: fmt.Sprint("i", i), Detector: "log_volume", Signal: chstore.MLSignalLog, Stage: "shadow",
			Service: fmt.Sprintf("a%03d", i), StartedAt: t0.UnixNano(), LastSeen: t0.UnixNano()})
	}
	for i := range 8 {
		n := fmt.Sprintf("z%d", i)
		f.ml = append(f.ml, errRate("e"+n, n, t0, t0))
		f.rels = append(f.rels, calls("svc:"+n, "svc:orders"))
	}
	f.ml = append(f.ml, errRate("o", "orders", t0, t0))
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 4)
	if ps := actives(e); len(ps) != 1 || ps[0].Root.Entity != "svc:orders" {
		t.Errorf("%d Problem", len(ps))
	}
	if f.reports[0].Read.TopologyTruncated || f.relReads != 3 { // kuyruk yok: 3 okuma
		t.Errorf("kesik %v, okuma %d", f.reports[0].Read.TopologyTruncated, f.relReads)
	}
}

// Tavana takılan topoloji okuması her dakika yinelenmez; yeni servis bekletmez.
func TestTruncatedTopologyIsNotRereadEveryTick(t *testing.T) {
	f := &fake{relFull: true, ml: []chstore.MLEvent{errRate("a", "shop", t0, t0)}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 0)
	first := f.relReads
	run(t, e, f, 1, 4)
	if f.relReads != first {
		t.Errorf("5 dk dolmadan %d → %d okuma", first, f.relReads)
	}
	f.ml = append(f.ml, errRate("b", "orders", at(5), at(5)))
	run(t, e, f, 4, 4)
	if f.relReads != 2*first {
		t.Errorf("yeni serviste %d okuma, beklenen %d", f.relReads, 2*first)
	}
}

// Olay okuması kesikken bağ kurulmaz; okuma tamamlanınca kurulur.
func TestTruncatedEventReadBuildsNoLinks(t *testing.T) {
	f := &fake{mlTrunc: true, ml: []chstore.MLEvent{errRate("a", "shop", t0, t0), errRate("b", "orders", t0, t0)},
		rels: []entity.Relation{calls("svc:shop", "svc:orders")}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 1)
	if n := len(actives(e)); n != 2 || e.term.topo.truncated {
		t.Errorf("kesik okumada %d Problem, graf kesik %v", n, e.term.topo.truncated)
	}
	f.mlTrunc = false
	run(t, e, f, 2, 2)
	if n := len(actives(e)); n != 1 {
		t.Errorf("tam okumada %d Problem", n)
	}
}

func TestMLTruncationReported(t *testing.T) {
	f := &fake{mlTrunc: true}
	run(t, New(f, nil, f, lead()), f, 0, 0)
	if !f.reports[0].Read.MLTruncated {
		t.Error("kesilme raporda yok")
	}
}

func TestTopologyReadBudget(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "shop", t0, t0)}, rels: []entity.Relation{calls("svc:shop", "queue:kafka:x"), calls("queue:kafka:x", "svc:orders")}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 0)
	if f.relReads != 4 {
		t.Fatalf("ilk tikte %d okuma", f.relReads)
	}
	run(t, e, f, 1, 4)
	if f.relReads != 4 {
		t.Fatalf("5 dk dolmadan %d okuma", f.relReads)
	}
	run(t, e, f, 5, 5)
	if f.relReads != 8 {
		t.Fatalf("5. dakikada %d okuma", f.relReads)
	}
	// Topolojisi hiç okunmamış servis: hemen okunur.
	f.ml = append(f.ml, errRate("b", "orders", at(6), at(6)))
	run(t, e, f, 6, 6)
	if f.relReads <= 8 {
		t.Fatal("yeni servisin topolojisi okunmadı")
	}
}

// Blob yalnız içerik değişince ve en çok 5 dakikada bir yazılır; rapor,
// değişmese de 15 dakikada bir (yoksa sakin saatlerde ekran durmuş görünür).
func TestBlobWriteGate(t *testing.T) {
	f := &fake{}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 14)
	if len(f.reports) != 1 {
		t.Fatalf("ilk 15 dakikada değişmeyen içerik: %d rapor", len(f.reports))
	}
	run(t, e, f, 15, 30)
	if len(f.reports) != 3 || len(f.indexes) != 1 {
		t.Fatalf("değişmeyen içerik: %d rapor, %d dizin", len(f.reports), len(f.indexes))
	}
	f = &fake{}
	e = New(f, nil, f, lead())
	for m := range 20 { // her dakika yeni bir arıza: içerik her tikte değişir
		f.ml = append(f.ml, errRate(fmt.Sprint("e", m), fmt.Sprint("svc", m), at(m), at(m)))
		run(t, e, f, m, m)
	}
	if len(f.reports) != 4 || len(f.indexes) != 4 {
		t.Fatalf("20 dakikada %d rapor, %d dizin", len(f.reports), len(f.indexes))
	}
}

func TestSaveFailureRetries(t *testing.T) {
	f := &fake{saveErr: errors.New("CH yok")}
	e := New(f, nil, f, lead())
	if err := e.Tick(context.Background(), at(0)); err == nil {
		t.Fatal("yazım hatası yutuldu")
	}
	f.saveErr = nil
	run(t, e, f, 1, 1)
	if len(f.reports) != 1 || len(f.indexes) != 1 {
		t.Fatalf("sonraki tikte yazılmadı: %d, %d", len(f.reports), len(f.indexes))
	}
}

// Dizin yazılamasa da rapor denenir; yazılamayan sayılır ve raporda görünür.
func TestWriteFailuresCounted(t *testing.T) {
	f := &fake{indexSaveErr: errors.New("CH yok")}
	e := New(f, nil, f, lead())
	for m := range 3 {
		if e.Tick(context.Background(), at(m)) == nil {
			t.Fatal("yazım hatası yutuldu")
		}
	}
	if len(f.reports) != 1 || f.reports[0].Read.WriteFailures != 1 || e.term.writeFailed != 3 {
		t.Fatalf("%d rapor, sayılan %d", len(f.reports), e.term.writeFailed)
	}
	f.saveErr = errors.New("rapor da yok")
	if err := e.Tick(context.Background(), at(5)); err == nil || !strings.Contains(err.Error(), "dizini") || !strings.Contains(err.Error(), "raporu") {
		t.Errorf("iki hata: %v", err)
	}
	f.saveErr, f.indexSaveErr = nil, nil
	run(t, e, f, 6, 6)
	if r := f.reports[len(f.reports)-1]; len(f.indexes) != 1 || r.Read.WriteFailures != 5 {
		t.Errorf("düzelince %d dizin, sayılan %d", len(f.indexes), r.Read.WriteFailures)
	}
}

// Devir ölçüm kesikken olursa Problem açık ve kimliği aynı kalır; ölçüm dönünce
// ikinci Problem ve ikinci bildirim doğmaz.
func TestHandoverWhileBlind(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	e1 := New(f, nil, f, lead())
	run(t, e1, f, 0, 10)
	id := actives(e1)[0].ID
	tick := func(e *Engine, from, to int) { // olay tazelenmez: ölçülemiyor
		for m := from; m <= to; m++ {
			if err := e.Tick(context.Background(), at(m)); err != nil {
				t.Fatal(err)
			}
		}
	}
	tick(e1, 11, 40)
	e2 := New(f, nil, f, lead())
	tick(e2, 41, 100)
	if ps := actives(e2); len(ps) != 1 || ps[0].ID != id || ps[0].Status != "open" || len(ps[0].Members) != 1 {
		t.Fatalf("devirden sonra %+v", ps)
	}
	run(t, e2, f, 101, 110)
	if ps := actives(e2); len(ps) != 1 || ps[0].ID != id || len(e2.term.sends) != 0 {
		t.Errorf("ölçüm dönünce %+v, gönderim %d", ps, len(e2.term.sends))
	}
}

// Lider devri: kimlikler ve "bildirildi" dizinden gelir; açılış bir daha
// sayılmaz.
// Devir sırasında arıza biterse Problem kapanana dek kendi başlığını korur.
func TestHandoverKeepsTitleWhenEventsEnd(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	run(t, New(f, nil, f, lead()), f, 0, 8)
	want := f.reports[len(f.reports)-1].Rows[0]
	f.ml = nil
	e := New(f, nil, f, lead())
	run(t, e, f, 9, 10)
	ps := actives(e)
	if len(ps) != 1 || ps[0].ID != want.ID || ps[0].Title != want.Title || want.Title == "" {
		t.Fatalf("%+v; beklenen %q", ps, want.Title)
	}
	run(t, e, f, 11, 25)
	if ps = actives(e); len(ps) != 0 {
		t.Fatalf("kapanmadı: %+v", ps)
	}
}

func TestLeaderHandoverKeepsIDs(t *testing.T) {
	f := &fake{rels: []entity.Relation{calls("svc:shop", "svc:orders")}}
	f.ml = []chstore.MLEvent{errRate("a", "shop", t0, t0), errRate("b", "orders", t0, t0), errRate("c", "far", t0, t0)}
	f.open = []chstore.Problem{{ID: "p9", RuleID: "monitor:m1", Service: "Ana sayfa", Status: "open", StartedAt: t0.UnixNano()}}
	e1 := New(f, nil, f, lead())
	run(t, e1, f, 0, 20)
	ids := func(e *Engine) (out []string) {
		for _, p := range actives(e) {
			out = append(out, p.ID+" "+p.Status)
		}
		return out
	}
	before := ids(e1)
	if len(before) != 3 {
		t.Fatalf("hazırlık: %v", before)
	}
	// Yeni liderde olayların başlangıcı daha geç okunabilir; kimlik dizinden gelir.
	for i := range f.ml {
		f.ml[i].StartedAt = at(3).UnixNano()
	}
	e2 := New(f, nil, f, lead())
	run(t, e2, f, 21, 24)
	if got := ids(e2); !slices.Equal(got, before) {
		t.Errorf("devir\n önce  %v\n sonra %v", before, got)
	}
	r := f.reports[len(f.reports)-1]
	if len(e2.term.sends) != 0 || r.Reseeded != 0 {
		t.Errorf("devirde %d gönderim, %d yeniden tohum", len(e2.term.sends), r.Reseeded)
	}
	// Dizin yoksa/bozuksa boş başlanır, sayılır.
	f.index = []byte("{")
	e3 := New(f, nil, f, lead())
	run(t, e3, f, 25, 27)
	if e3.term.reseeded != 3 {
		t.Errorf("bozuk dizinde yeniden tohum %d", e3.term.reseeded)
	}
	// Dizin okunamıyorsa karar üretilmez.
	f.indexErr = errors.New("CH yok")
	e4 := New(f, nil, f, lead())
	if err := e4.Tick(context.Background(), at(28)); err == nil || e4.term.st != nil || e4.term.failed != 1 {
		t.Error("dizin okunamadan karar üretildi")
	}
}

func TestReadErrorSkipsStep(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 5)
	f.mlErr = errors.New("zaman aşımı")
	if e.Tick(context.Background(), at(6)) == nil || len(actives(e)) != 1 || e.term.failed != 1 {
		t.Error("okuma hatasında durum korunmadı")
	}
}

// 3 tik kaçırıp susmuş açık satır "sürüyor" sayılmaz, kör sayılır.
func TestStaleOpenRowIsBlind(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", at(-60), at(-60))}}
	e := New(f, nil, f, lead())
	if err := e.Tick(context.Background(), at(0)); err != nil {
		t.Fatal(err)
	}
	if n := len(actives(e)); n != 0 {
		t.Errorf("bayat satır %d Problem açtı", n)
	}
}

func TestClosedRowClosesProblem(t *testing.T) {
	f := &fake{ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 10)
	f.ml[0].Stage = chstore.MLStageClosed
	run(t, e, f, 11, 25)
	if n := len(actives(e)); n != 0 {
		t.Errorf("kapanıştan 14 dk sonra %d açık Problem", n)
	}
	if h := e.term.hist; len(h) != 1 {
		t.Errorf("bölüm geçmişi %v", h)
	}
}

// Öz sağlık olayı yalnız kendi kaynağını dondurur ve kör kapsam raporlanır.
func TestSelfHealthFreezesOnlyItsSource(t *testing.T) {
	f := &fake{open: []chstore.Problem{{ID: "s", RuleID: "self-ingest-stall", Status: "open", StartedAt: t0.UnixNano()},
		{ID: "d", RuleID: "db-health:oracle@ledger", Service: "db:oracle@ledger", Kind: "db", Metric: chstore.DBHealthMetricErrorPct, Value: 30, Status: "open", StartedAt: t0.UnixNano()}},
		ml: []chstore.MLEvent{errRate("a", "orders", t0, t0)}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 5)
	var got []string
	for _, p := range actives(e) {
		got = append(got, p.Root.Entity)
	}
	slices.Sort(got)
	if !slices.Contains(got, "svc:orders") || slices.Contains(got, "db:oracle@ledger") {
		t.Errorf("Problemler %v: CH kaynaklı olay donmalı, VM kaynaklı sürmeli", got)
	}
	if b := f.reports[0].Blind; !slices.Equal(b, []string{"ch"}) {
		t.Errorf("kör kapsam %v", b)
	}
}

// Kendi bildirimi olan ya da bildirimsiz aileler "gönderirdim" sayılmaz.
func TestWouldSendSkipsOldChannels(t *testing.T) {
	f := &fake{open: []chstore.Problem{{ID: "u", RuleID: "r-1", Service: "orders", Status: "open", StartedAt: t0.UnixNano()},
		{ID: chstore.HostServiceProblemID("h1", "Spooler"), RuleID: chstore.RuleHostService, Status: "open", StartedAt: t0.UnixNano()},
		{ID: chstore.HostServiceProblemID("*", "Spooler"), RuleID: chstore.RuleHostService, Status: "open", StartedAt: t0.UnixNano()}}}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 10)
	if n := len(actives(e)); n != 3 || len(e.term.sends) != 0 {
		t.Errorf("%d Problem, %d gönderim", n, len(e.term.sends))
	}
}

func TestDependencyTargetCounters(t *testing.T) {
	dep := func(id, code string) chstore.MLEvent {
		e := errRate(id, "orders", t0, t0)
		e.Detector, e.Code, e.Evidence = "dependency_error_rate", code, `{"source":"vm","errors":50}`
		return e
	}
	f := &fake{ml: []chstore.MLEvent{dep("a", "db|ledger"), dep("b", "db|shared"), dep("c", "http|unknown")},
		rels: []entity.Relation{calls("svc:orders", "db:oracle@ledger"), calls("svc:orders", "db:redis@shared"), calls("svc:orders", "db:oracle@shared")}}
	run(t, New(f, nil, f, lead()), f, 0, 0)
	if r := f.reports[0]; r.TargetUnknown != 1 || r.TargetMany != 1 {
		t.Errorf("çözülemeyen %d, belirsiz %d", r.TargetUnknown, r.TargetMany)
	}
}

func TestChronic(t *testing.T) {
	now := at(0)
	tm := &term{closed: map[string]int64{}}
	mk := func(id, svc string, st pc.EvState, start, end time.Time) pc.Event {
		e := pc.Event{ID: id, Entity: "svc:" + svc, Measure: pc.MErr, State: st, StartNs: start.UnixNano()}
		if st == pc.StClosed {
			e.EndNs = end.UnixNano()
		}
		return e
	}
	tm.markChronic([]pc.Event{mk("a1", "a", pc.StClosed, at(-60), at(-50))}, now)
	evs := []pc.Event{mk("a2", "a", pc.StOpen, at(-5), now), mk("b", "b", pc.StOpen, at(-25*60), now), mk("c", "c", pc.StOpen, at(-5), now)}
	tm.markChronic(evs, now)
	if !evs[0].Chronic || !evs[1].Chronic || evs[2].Chronic {
		t.Errorf("süreğen: %v %v %v", evs[0].Chronic, evs[1].Chronic, evs[2].Chronic)
	}
	evs = []pc.Event{mk("a3", "a", pc.StOpen, at(24*60-1), now)}
	tm.markChronic(evs, at(24*60))
	if evs[0].Chronic {
		t.Error("24 saatten eski bölüm süreğen saydırdı")
	}
}

func TestOverrunSkipsAndCounts(t *testing.T) {
	f := &fake{}
	e := New(f, nil, f, lead())
	run(t, e, f, 0, 0)
	if e.overran(59 * time.Second); e.term.skipped != 0 {
		t.Error("süresinde biten tik atlattı")
	}
	if e.overran(130 * time.Second); e.term.skipped != 2 {
		t.Errorf("atlanan %d", e.term.skipped)
	}
	run(t, e, f, 5, 5)
	if r := f.reports[len(f.reports)-1]; r.Read.SkippedTicks != 2 {
		t.Errorf("raporda atlanan %d", r.Read.SkippedTicks)
	}
}

type panicking struct{ *fake }

func (panicking) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) { panic("x") }

func TestPanicDoesNotEscape(t *testing.T) {
	f := &fake{}
	e := New(panicking{f}, nil, f, lead())
	if err := e.safeTick(context.Background(), t0); err == nil || e.term != nil {
		t.Errorf("panik: %v", err)
	}
}

func TestIndexRoundTripAndFit(t *testing.T) {
	var idx []pc.IndexEntry
	for i := range 500 {
		p := pc.IndexEntry{ProblemID: fmt.Sprintf("pm:%016x:%d", i, 29000000), SeedEvent: fmt.Sprintf("%040d", i), StartNs: at(500 - i).UnixNano(), Notified: true}
		if i%2 == 0 {
			p.OpenNs = p.StartNs + 1
		}
		p.Events = []string{p.SeedEvent, fmt.Sprintf("a%039d", i), fmt.Sprintf("b%039d", i), fmt.Sprintf("c%039d", i)}
		idx = append(idx, p)
	}
	raw, dropped, err := encodeIndex(idx, chstore.ProblemEngineBlobMax)
	if err != nil || dropped != 0 {
		t.Fatalf("500 Problem sığmadı: %d bayt, düşen %d, %v", len(raw), dropped, err)
	}
	t.Logf("500 Problem × 4 olay: %d bayt", len(raw))
	back, err := decodeIndex(raw)
	if err != nil || len(back) != 500 {
		t.Fatal(len(back), err)
	}
	byID := map[string]pc.IndexEntry{}
	for _, b := range back {
		byID[b.ProblemID] = b
	}
	for _, x := range idx {
		b := byID[x.ProblemID]
		if b.SeedEvent != x.SeedEvent || b.StartNs != x.StartNs || b.OpenNs != x.OpenNs || !b.Notified || !slices.Equal(append([]string{b.SeedEvent}, b.Events...), x.Events) {
			t.Fatalf("gidiş dönüş: %+v → %+v", x, b)
		}
	}
	raw, dropped, err = encodeIndex(idx, 20_000)
	if err != nil || len(raw) > 20_000 || dropped == 0 {
		t.Fatalf("%d bayt, düşen %d, %v", len(raw), dropped, err)
	}
	back, _ = decodeIndex(raw)
	if len(back)+dropped != 500 || back[0].OpenNs == 0 || back[len(back)-1].OpenNs == 0 {
		t.Errorf("önce açılmamışlar düşmeliydi: %d kaldı", len(back))
	}
}

// Problem tavanında tik süresi ve blob boyu.
func TestScale500Problems(t *testing.T) {
	f := &fake{}
	for i := range 500 {
		svc := fmt.Sprintf("servis-%03d", i)
		f.ml = append(f.ml, errRate(fmt.Sprintf("%040d", i), svc, t0, t0))
		f.open = append(f.open, chstore.Problem{ID: "anomaly-auto:svc:" + svc, RuleID: "anomaly-auto:svc:" + svc, Service: svc, Status: "open"})
	}
	e := New(f, nil, f, lead())
	began := time.Now()
	run(t, e, f, 0, 5)
	t.Logf("6 tik %s", time.Since(began))
	r := f.reports[len(f.reports)-1]
	raw, err := chstore.FitProblemEngineShadow(r, chstore.ProblemEngineBlobMax)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("rapor %d bayt, dizin %d bayt", len(raw), len(f.index))
	if len(actives(e)) != 500 || r.IndexDropped != 0 || r.Both != 500 {
		t.Errorf("%d Problem, dizinden düşen %d, eşleşen %d", len(actives(e)), r.IndexDropped, r.Both)
	}
}

func TestCompareNeverSaysSame(t *testing.T) {
	r := Compare(nil, nil, t0)
	raw, _ := json.Marshal(r)
	if len(r.Unmeasured) == 0 || strings.Contains(string(raw), `"same"`) || strings.Contains(string(raw), "aynı") {
		t.Errorf("boş karşılaştırma: %s", raw)
	}
	cur := []*pc.Problem{
		{ID: "n1", Status: "open", Priority: "P2", Root: pc.Root{Entity: "endpoint:orders/pay"}, Members: []string{"x"}},
		{ID: "n2", Status: "open", Priority: "P1", Root: pc.Root{Entity: "db:oracle@ledger"}, Members: []string{"db-health:oracle@ledger@29"}},
		{ID: "n3", Status: "closed", Root: pc.Root{Entity: "svc:gone"}},
		{ID: "n4", Status: "analysis", Root: pc.Root{Entity: "svc:new"}},
	}
	old := []chstore.Problem{
		{ID: "1", RuleID: "anomaly-auto:svc:orders", Service: "orders"},
		{ID: "db-health:oracle@ledger", RuleID: "db-health:oracle@ledger", Service: "bambaşka"},
		{ID: "3", RuleID: "anomaly-auto:svc:gone", Service: "gone"},
		{ID: "4", RuleID: "exception-group:f", Service: "x"},
		{ID: "5", RuleID: "r-1", Service: "ord"},
	}
	r = Compare(old, cur, t0)
	if r.Both != 2 || r.OldOnly != 2 || r.OldUnmeasured != 1 || r.NewOnly != 1 || r.NewOpen != 2 || r.NewAnalysis != 1 {
		t.Errorf("%+v", r)
	}
	if r.Rows[0].ID != "n2" || r.Rows[0].Verdict != chstore.EngineVerdictBoth || r.Rows[2].Verdict != chstore.EngineVerdictNewOnly {
		t.Errorf("satırlar %+v", r.Rows)
	}
}
