package problemengine

// live_test.go — `on` kipinin ve geri dönüşün kabul testleri
// (docs/anomaly/problem-motoru-v2.md §5).

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

var _ Publisher = (*chstore.Store)(nil)

type sentMsg struct {
	id, prio string
	refire   bool
}

// shop — depo ve bildirim: motorun yazdığı satır bir sonraki okumada görünür.
type shop struct {
	*fake
	rows    map[string]chstore.Problem // pm: satırları, son hâl
	facts   map[string]chstore.ResolvedSendFacts
	drops   []chstore.EngineDropped
	sent    []sentMsg
	would   []sentMsg // bildirim anahtarı kapalıyken notify kapısında tutulan
	upserts int
	log     []string // yazım sırası: index | row:<id> | send:<id>

	upsertErr, rowsErr, factsErr error
	onSend, onUpsert             func()
}

func newShop(f *fake) *shop {
	return &shop{fake: f, rows: map[string]chstore.Problem{}, facts: map[string]chstore.ResolvedSendFacts{}}
}

func (s *shop) SaveProblemEngineIndex(ctx context.Context, raw []byte) error {
	err := s.fake.SaveProblemEngineIndex(ctx, raw)
	if err == nil {
		s.log = append(s.log, "index")
	}
	return err
}

func (s *shop) OpenProblemsSnapshot(context.Context) (*chstore.OpenProblems, error) {
	s.reads++
	all := slices.Clone(s.open)
	for _, p := range s.rows {
		if p.Status != "resolved" {
			all = append(all, p)
		}
	}
	return chstore.NewOpenProblems(all), nil
}
func (s *shop) ResolvedProblemsBetween(_ context.Context, from, to time.Time) ([]chstore.Problem, error) {
	out := slices.Clone(s.resolved)
	for _, p := range s.rows {
		if p.ResolvedAt != nil && *p.ResolvedAt >= from.UnixNano() && *p.ResolvedAt <= to.UnixNano() {
			out = append(out, p)
		}
	}
	return out, nil
}
func (s *shop) UpsertProblem(_ context.Context, p chstore.Problem) error {
	if s.onUpsert != nil {
		s.onUpsert()
	}
	if s.upsertErr != nil {
		return s.upsertErr
	}
	s.upserts++
	s.rows[p.ID] = p
	s.log = append(s.log, "row:"+p.ID)
	return nil
}
func (s *shop) EngineProblemRows(_ context.Context, ids []string) (out []chstore.Problem, err error) {
	for _, id := range ids {
		if p, ok := s.rows[id]; ok {
			out = append(out, p)
		}
	}
	return out, s.rowsErr
}
func (s *shop) ListProblems(_ context.Context, f chstore.ProblemFilter) (out []chstore.Problem, err error) {
	for _, id := range slices.Sorted(maps.Keys(s.rows)) {
		if p := s.rows[id]; p.Status == f.Status && p.ResolvedAt != nil && *p.ResolvedAt >= f.ResolvedSinceNs {
			out = append(out, p)
		}
	}
	return out, s.rowsErr
}
func (s *shop) ProblemSendFacts(_ context.Context, ids []string, _ time.Time) (map[string]chstore.ResolvedSendFacts, error) {
	out := map[string]chstore.ResolvedSendFacts{}
	for _, id := range ids {
		if f, ok := s.facts[id]; ok {
			out[id] = f
		}
	}
	return out, s.factsErr
}
func (s *shop) ListEngineDropped(context.Context) ([]chstore.EngineDropped, error) {
	return slices.Clone(s.drops), nil
}
func (s *shop) ClearEngineDropped(_ context.Context, ds []chstore.EngineDropped) error {
	s.drops = slices.DeleteFunc(s.drops, func(d chstore.EngineDropped) bool { return slices.Contains(ds, d) })
	return nil
}
func (s *shop) send(_ context.Context, p chstore.Problem, refire bool) {
	if s.onSend != nil {
		s.onSend()
	}
	prio := chstore.EngineRowPriority(p)
	if chstore.EngineMuted() && chstore.IsEngineProblem(p.RuleID) { // notify.engineGate
		s.would = append(s.would, sentMsg{p.ID, prio, refire})
		return
	}
	s.sent = append(s.sent, sentMsg{p.ID, prio, refire})
	s.log = append(s.log, "send:"+p.ID)
	f := s.facts[p.ID]
	f.OK++
	switch prio {
	case "P1":
		f.P1++
	case "P2":
		f.P2++
	case "P3":
		f.P3++
	}
	s.facts[p.ID] = f
}

func (s *shop) engine(l *leader) *Engine {
	e := New(s, nil, s, l)
	e.SetPublisher(s, s.send, nil)
	return e
}

func (s *shop) openRows() (out []chstore.Problem) {
	for _, id := range slices.Sorted(maps.Keys(s.rows)) {
		if s.rows[id].Status != "resolved" {
			out = append(out, s.rows[id])
		}
	}
	return out
}

func setMode(t *testing.T, mode string) {
	t.Helper()
	t.Cleanup(chstore.SetProblemEngineModeForTest(mode))
}

const modeOn = chstore.ProblemEngineOn

// tick — tek dakika; hatayı döner.
func tick(e *Engine, f *fake, m int) error {
	for i := range f.ml {
		if f.ml[i].Stage != chstore.MLStageClosed {
			f.ml[i].LastSeen = at(m).UnixNano()
		}
	}
	return e.Tick(context.Background(), at(m))
}

func TestOnWritesThenSendsOnce(t *testing.T) {
	setMode(t, modeOn)
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("a", "shop", t0, t0), errRate("b", "orders", t0, t0)},
		rels: []entity.Relation{calls("svc:shop", "svc:orders")}})
	e := s.engine(lead())
	run(t, e, s.fake, 0, 12)
	rows := s.openRows()
	if len(rows) != 1 || len(s.sent) != 1 || s.sent[0].refire {
		t.Fatalf("satır %d, bildirim %+v", len(rows), s.sent)
	}
	p := rows[0]
	if !chstore.IsEngineProblem(p.ID) || p.RuleID != "pm:error" || p.Service != "orders" || p.Kind != chstore.ProblemKindService ||
		p.Metric != "error_rate" || p.Value != 40 || p.Severity != chstore.EngineSeverity(s.sent[0].prio) || p.RuleName == "" {
		t.Errorf("satır: %+v", p)
	}
	if !strings.Contains(p.Description, "Sorunun çıktığı yer: orders.") && !strings.Contains(p.Description, "büyük olasılıkla orders.") || !strings.Contains(p.Description, "Etkilenen: shop") || chstore.EngineRowEntity(p) != "svc:orders" {
		t.Errorf("açıklama: %s", p.Description)
	}
	// dizin → satır → bildirim
	i, r, m := slices.Index(s.log, "index"), slices.Index(s.log, "row:"+p.ID), slices.Index(s.log, "send:"+p.ID)
	if i < 0 || i >= r || r >= m {
		t.Errorf("sıra: %v", s.log)
	}
	if s.upserts > 4 {
		t.Errorf("12 dakikada %d yazım", s.upserts)
	}
	rep := s.reports[len(s.reports)-1]
	if rep.Mode != modeOn || rep.Live == nil || rep.Live.Rows != 1 || rep.WouldSend != 1 {
		t.Errorf("rapor: %q %+v %d", rep.Mode, rep.Live, rep.WouldSend)
	}

	// Kapanış: satır kapanır, sebep sessiz değildir (ÇÖZÜLDÜ kuralı işler).
	for i := range s.ml {
		s.ml[i].Stage = chstore.MLStageClosed
	}
	run(t, e, s.fake, 13, 40)
	if got := s.rows[p.ID]; got.Status != "resolved" || got.ResolvedAt == nil || chstore.EngineQuietClosed(got) || !strings.Contains(got.Description, "Kapandı: ") {
		t.Errorf("kapanan satır: %+v", got)
	}
	if len(s.sent) != 1 {
		t.Errorf("bildirim %+v", s.sent)
	}
}

// Gölge: yazıcı bağlı olsa da ne satır yazılır ne bildirim gider; eski satırlar
// ve kayıtlar aynen durur.
func TestShadowNeverPublishes(t *testing.T) {
	old := chstore.Problem{ID: "o1", RuleID: "anomaly-auto:svc:orders", Service: "orders", Severity: "critical", Status: "open", StartedAt: t0.UnixNano()}
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}, open: []chstore.Problem{old}})
	run(t, s.engine(lead()), s.fake, 0, 30)
	if s.upserts != 0 || len(s.sent) != 0 || len(s.rows) != 0 || !reflect.DeepEqual(s.open, []chstore.Problem{old}) {
		t.Fatalf("yazım %d, bildirim %v", s.upserts, s.sent)
	}
	if rep := s.reports[len(s.reports)-1]; rep.Mode != "shadow" || rep.Live != nil || rep.NewOpen != 1 {
		t.Errorf("rapor: %+v", rep)
	}
}

func TestUnwritableProblemIsNotSent(t *testing.T) {
	setMode(t, modeOn)
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}})
	s.upsertErr = errors.New("depo kapalı")
	e := s.engine(lead())
	failed := 0
	for m := range 10 {
		if tick(e, s.fake, m) != nil {
			failed++
		}
	}
	if len(s.sent) != 0 || failed == 0 {
		t.Fatalf("bildirim %v, hata %d", s.sent, failed)
	}
	if rep := s.reports[len(s.reports)-1]; rep.Live == nil || rep.Live.RowFailures != 1 || rep.Live.Waiting != 1 {
		t.Errorf("rapor: %+v", rep.Live)
	}
	s.upsertErr = nil
	run(t, e, s.fake, 10, 12)
	if len(s.sent) != 1 || len(s.openRows()) != 1 {
		t.Fatalf("düzelince: %v", s.sent)
	}
	// Dizin yazılamıyorsa satır da yazılmaz.
	s2 := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}, indexSaveErr: errors.New("yok")})
	e2 := s2.engine(lead())
	for m := range 10 {
		_ = tick(e2, s2.fake, m)
	}
	if s2.upserts+len(s2.sent) != 0 {
		t.Errorf("dizinsiz yazım %d bildirim %v", s2.upserts, s2.sent)
	}
}

// Yazılmış satırlar ya da gönderilmiş bildirimler okunamıyorsa karar yok.
func TestUnreadableRowsNoDecision(t *testing.T) {
	setMode(t, modeOn)
	for _, which := range []string{"rows", "facts"} {
		s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}})
		if which == "rows" {
			s.rowsErr = errors.New("yok")
		} else {
			s.open = []chstore.Problem{{ID: "o1", RuleID: "anomaly-auto:svc:orders", Service: "orders", Status: "open", StartedAt: t0.UnixNano()}}
			s.factsErr = errors.New("yok")
		}
		e := s.engine(lead())
		for m := range 10 {
			if tick(e, s.fake, m) == nil {
				t.Errorf("%s dk %d: hata yok", which, m)
			}
		}
		if s.upserts+len(s.sent)+len(s.reports) != 0 {
			t.Errorf("%s: yazım %d, bildirim %v, rapor %d", which, s.upserts, s.sent, len(s.reports))
		}
	}
}

// Açılış: o an açık arıza, eski motor bildirmiş olsun olmasın, yeniden bildirilmez;
// sonradan başlayan gider.
func TestSwitchOnPreNotified(t *testing.T) {
	for _, c := range []struct {
		name     string
		told     bool
		wantSent int
	}{{"eski bildirmiş", true, 0}, {"eski bildirmemiş", false, 0}} {
		t.Run(c.name, func(t *testing.T) {
			s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)},
				open: []chstore.Problem{{ID: "o1", RuleID: "anomaly-auto:svc:orders", Service: "orders", Status: "open", StartedAt: t0.UnixNano()}}})
			if c.told {
				s.facts["o1"] = chstore.ResolvedSendFacts{OK: 1, P2: 1}
			}
			e := s.engine(lead())
			run(t, e, s.fake, 0, 10) // gölge "gönderirdim" der; `on`da bu sayılmaz
			setMode(t, modeOn)
			run(t, e, s.fake, 11, 20)
			if len(s.openRows()) != 1 || len(s.sent) != c.wantSent {
				t.Fatalf("satır %d, bildirim %+v", len(s.openRows()), s.sent)
			}
			// Yeni süreç: aynı sonuç, ikinci bildirim yok.
			run(t, s.engine(lead()), s.fake, 21, 30)
			if len(s.openRows()) != 1 || len(s.sent) != c.wantSent {
				t.Errorf("devirden sonra: %+v", s.sent)
			}
			// `on`dan SONRA başlayan arıza gider: eski kayıt hâlâ açık ve bildirilmiş olsa da.
			e = s.engine(lead())
			s.ml[0].Stage = chstore.MLStageClosed
			run(t, e, s.fake, 31, 60)
			if len(s.openRows()) != 0 {
				t.Fatal("ilk Problem kapanmadı")
			}
			s.ml = []chstore.MLEvent{errRate("z", "orders", at(61), at(61))}
			run(t, e, s.fake, 61, 72)
			if len(s.sent) != c.wantSent+1 {
				t.Errorf("yeni arıza: %+v", s.sent)
			}
		})
	}
}

func many(n int) *fake {
	f := &fake{}
	for i := range n {
		f.ml = append(f.ml, errRate(fmt.Sprintf("e%d", i), fmt.Sprintf("svc-%03d", i), t0, t0))
	}
	return f
}

// 320 açık Problem; lider tikin ortasında (yazarken ve bildirirken) değişir.
func TestLeaderChangesMidTick320(t *testing.T) {
	setMode(t, modeOn)
	const n = 320
	for _, c := range []struct {
		name string
		arm  func(s *shop, l *leader)
	}{
		{"yazarken", func(s *shop, l *leader) {
			s.onUpsert = func() {
				if s.upserts == 150 {
					*l = false
				}
			}
		}},
		{"bildirirken", func(s *shop, l *leader) {
			s.onSend = func() {
				if len(s.sent) == 100 {
					*l = false
				}
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newShop(many(n))
			first := lead()
			c.arm(s, first)
			e := s.engine(first)
			m := 0
			for ; bool(*first) && m < 15; m++ {
				_ = tick(e, s.fake, m)
			}
			if *first || e.term != nil {
				t.Fatal("lider değişmedi")
			}
			sentBefore, rowsBefore := len(s.sent), len(s.rows)
			if sentBefore >= n || rowsBefore == 0 {
				t.Fatalf("ilk lider: %d bildirim, %d satır", sentBefore, rowsBefore)
			}
			s.onSend, s.onUpsert = nil, nil
			run(t, s.engine(lead()), s.fake, m, m+10)
			seen := map[string]int{}
			for _, x := range s.sent {
				seen[x.id]++
			}
			if len(s.openRows()) != n || len(s.rows) != n || len(seen) != n || len(s.sent) != n {
				t.Errorf("satır %d (toplam %d), bildirilen %d, bildirim %d", len(s.openRows()), len(s.rows), len(seen), len(s.sent))
			}
			if err := tick(e, s.fake, m+11); err != nil { // eski lider artık hiçbir şey yapmaz
				t.Error(err)
			}
		})
	}
}

// Geri dönüş: pm: satırları kapanır, düşen açılışlardan yalnız hâlâ açık ve
// v2'nin bildirmedikleri bir kez gider; hiçbir satır silinmez.
func TestSwitchBack(t *testing.T) {
	for _, to := range []string{chstore.ProblemEngineShadowMode, chstore.ProblemEngineOff} {
		t.Run(to, func(t *testing.T) {
			setMode(t, modeOn)
			old := func(id, svc string, m int) chstore.Problem {
				return chstore.Problem{ID: id, RuleID: "anomaly-auto:svc:" + svc, RuleName: svc, Service: svc, Severity: "critical", Status: "open", StartedAt: at(m).UnixNano()}
			}
			drop := func(p chstore.Problem) chstore.EngineDropped {
				return chstore.EngineDropped{ProblemID: p.ID, StartedAt: p.StartedAt, At: p.StartedAt}
			}
			covered, alone, closed, acked, told := old("o1", "orders", 1), old("o2", "lonely", 2), old("o3", "gone", 2), old("o4", "mine", 2), old("o5", "sent", 2)
			acked.Status = "acknowledged"
			s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}, open: []chstore.Problem{covered, alone, acked, told}})
			s.drops = []chstore.EngineDropped{drop(covered), drop(alone), drop(closed), drop(acked), drop(told)}
			s.facts["o5"] = chstore.ResolvedSendFacts{OK: 1}
			e := s.engine(lead())
			run(t, e, s.fake, 0, 12)
			if len(s.drops) != 3 { // karşılanan ve kapanan silindi
				t.Fatalf("on: kayıt %+v", s.drops)
			}
			if len(s.sent) != 1 {
				t.Fatalf("on: %+v", s.sent)
			}
			setMode(t, to)
			run(t, e, s.fake, 13, 20)
			if len(s.openRows()) != 0 || len(s.rows) != 1 {
				t.Errorf("satır açık %d, toplam %d", len(s.openRows()), len(s.rows))
			}
			for _, p := range s.rows {
				if !chstore.EngineQuietClosed(p) || !strings.Contains(p.Description, "motor kapatıldı") {
					t.Errorf("kapanış: %s", p.Description)
				}
			}
			if len(s.sent) != 2 || s.sent[1].id != "o2" || s.sent[1].refire || len(s.drops) != 0 {
				t.Errorf("geri dönüş bildirimleri %+v, kalan %+v", s.sent, s.drops)
			}
			reads := s.reads
			if to == chstore.ProblemEngineOff {
				run(t, e, s.fake, 21, 25)
				if s.reads != reads {
					t.Errorf("off kipi temizlikten sonra okuyor: %d", s.reads-reads)
				}
			}
			// Yeniden `on`: aynı arıza aynı kimlikle açılır, ikinci kez bildirilmez.
			setMode(t, modeOn)
			run(t, e, s.fake, 26, 34)
			if len(s.openRows()) != 1 || len(s.sent) != 2 {
				t.Errorf("yeniden on: satır %d, bildirim %+v", len(s.openRows()), s.sent)
			}
		})
	}
}

// Ayar hiç okunamadıysa kip "off" görünür ama motor kapatılmış değildir.
func TestUnknownModeClosesNothing(t *testing.T) {
	s := newShop(&fake{})
	s.rows["pm:x:1"] = chstore.Problem{ID: "pm:x:1", RuleID: "pm:error", Status: "open", StartedAt: t0.UnixNano()}
	e := s.engine(lead())
	defer chstore.UnloadProblemEngineForTest()()
	if err := e.Tick(context.Background(), t0); err != nil || len(s.openRows()) != 1 || s.reads != 0 {
		t.Fatalf("%v, satır %d, okuma %d", err, len(s.openRows()), s.reads)
	}
}

// Operatör: üstlenme ve atama korunur; elle kapatılan arıza sürse de geri açılmaz.
func TestOperatorActionsKept(t *testing.T) {
	setMode(t, modeOn)
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}})
	e := s.engine(lead())
	run(t, e, s.fake, 0, 8)
	p := s.openRows()[0]
	p.Status, p.Assignee = "acknowledged", "ayse"
	s.rows[p.ID] = p
	s.ml = append(s.ml, errRate("a", "shop", at(9), at(9)))
	s.rels = []entity.Relation{calls("svc:shop", "svc:orders")}
	run(t, e, s.fake, 9, 25)
	if got := s.rows[p.ID]; got.Status != "acknowledged" || got.Assignee != "ayse" || got.StartedAt != p.StartedAt {
		t.Fatalf("üstlenme kayboldu: %+v", got)
	}
	n := len(s.sent)
	p = s.rows[p.ID]
	chstore.MarkResolved(&p, at(25).UnixNano())
	s.rows[p.ID] = p
	run(t, e, s.fake, 26, 40)
	run(t, s.engine(lead()), s.fake, 41, 50)
	if len(s.openRows()) != 0 || len(s.sent) != n {
		t.Errorf("kapatılan geri açıldı: %+v, bildirim %+v", s.openRows(), s.sent)
	}
}

// Dizinini yazamadan ölen liderin satırı da devralınır, ikinci satır açılmaz.
func TestOrphanRowAdopted(t *testing.T) {
	setMode(t, modeOn)
	s := newShop(&fake{ml: []chstore.MLEvent{errRate("b", "orders", t0, t0)}})
	run(t, s.engine(lead()), s.fake, 0, 8)
	s.index = nil
	run(t, s.engine(lead()), s.fake, 9, 20)
	if len(s.rows) != 1 || len(s.openRows()) != 1 || len(s.sent) != 1 {
		t.Errorf("satır %d, bildirim %+v", len(s.rows), s.sent)
	}
	// Olayı da bitmişse satır kapanır, açık kalmaz.
	s.index, s.ml = nil, nil
	run(t, s.engine(lead()), s.fake, 21, 60)
	if len(s.openRows()) != 0 {
		t.Errorf("sahipsiz satır açık kaldı: %+v", s.openRows())
	}
}

// Kullanıcı kuralı, SLO ve öz sağlık satırlarının v2 satırı olmaz; bildirimsiz
// kaynağın (Oracle gölge kipi) Problemi yazılır, bildirilmez.
func TestOnlyOwnedOpensAreSent(t *testing.T) {
	setMode(t, modeOn)
	row := func(id, rule, svc string) chstore.Problem {
		return chstore.Problem{ID: id, RuleID: rule, RuleName: rule, Service: svc, Severity: "critical", Status: "open", Metric: "ext:error_count", Value: 90, Threshold: 10, StartedAt: t0.UnixNano()}
	}
	s := newShop(&fake{open: []chstore.Problem{row("u1", "u-123", "alpha"), row("u2", "slo:x", "beta"), row("u3", "self-channel-broken", ""), row("x1", "anomaly:ext:kaynak-a", "ext:kaynak-a")}})
	e := New(s, nil, s, lead())
	e.SetPublisher(s, s.send, func(p chstore.Problem) bool { return strings.HasPrefix(p.RuleID, "anomaly:ext:") })
	run(t, e, s.fake, 0, 15)
	rows := s.openRows()
	if len(rows) != 1 || rows[0].Service != "ext:kaynak-a" || len(s.sent) != 0 {
		t.Fatalf("satırlar %+v, bildirim %+v", rows, s.sent)
	}
}

// Sahiplenilen her aile v2'ye olay verir: yalnız bildirimi susup kaybolan yoktur.
func TestOwnedFamiliesReachEngine(t *testing.T) {
	for _, rule := range []string{"exception-storm", "db-slow-stmt", chstore.RuleHostDisk, chstore.RuleHostService, chstore.RuleIISPool,
		"exception:shared-dependency:db", "exception:fatal-infrastructure", chstore.RuleDBHealthPrefix + "x", chstore.RuleDBCapacityPrefix + "x", "runtime:jvm-gc", "monitor:m1",
		chstore.RuleExtDownPrefix + "ext:a", chstore.RuleExtCapPrefix + "ext:a:m", chstore.RuleExtSeriesPrefix + "a", chstore.RuleExtClusterPrefix + "a"} {
		if !chstore.EngineOwnsRule(rule) {
			t.Errorf("%s sahiplenilmiyor", rule)
		}
		if ev, ok := FromLegacyProblem(chstore.Problem{ID: "f:h1:n", RuleID: rule, Service: "s", Metric: "m", StartedAt: 1}, false); !ok || ev.Entity == "" {
			t.Errorf("%s olay vermiyor", rule)
		}
	}
	for _, rule := range []string{"u-1", "slo:a", "self-disk-eta", "builtin-http", "exception-group:x"} {
		if chstore.EngineOwnsRule(rule) {
			t.Errorf("%s sahiplenildi", rule)
		}
	}
}

// Aynı Problem P1'e çıkınca bir kez daha gider; satırı hemen güncellenir.
func TestRaiseToP1SentOnce(t *testing.T) {
	setMode(t, modeOn)
	low := errRate("b", "orders", t0, t0)
	low.Evidence = strings.ReplaceAll(low.Evidence, "500", "60")
	s := newShop(&fake{ml: []chstore.MLEvent{low}})
	e := s.engine(lead())
	run(t, e, s.fake, 0, 8)
	if len(s.sent) != 1 || s.sent[0].prio == "P1" {
		t.Fatalf("açılış: %+v", s.sent)
	}
	s.ml[0].Evidence = errRate("b", "orders", t0, t0).Evidence
	run(t, e, s.fake, 9, 14)
	run(t, s.engine(lead()), s.fake, 15, 25) // yeni lider yükselişi yinelemez
	if len(s.sent) != 2 || s.sent[1] != (sentMsg{s.sent[0].id, "P1", true}) {
		t.Fatalf("yükseliş: %+v", s.sent)
	}
	if p := s.openRows()[0]; p.Severity != "critical" || chstore.EngineRowPriority(p) != "P1" {
		t.Errorf("satır: %+v", p)
	}
}
