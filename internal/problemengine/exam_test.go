package problemengine

// exam_test.go — sınavın gerçek dedektör + gerçek motor + gerçek satır yazımı
// bölümü (docs/anomaly/problem-motoru-v2.md §7.4): hız, tek Problem, tek bildirim,
// ekrandaki sayıların bilinen gerçek değerlerle farkı.

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// outcome — bir koşunun operatörün gördüğü sonucu.
type outcome struct {
	rows     []chstore.Problem // pm: satırları, son hâl
	sent     []sentMsg
	openedAt int // ilk açık satırın tiki; −1 = yok
	maxReq   int
}

// examFleet — 15 çağıran "kart-prod" servisini dış adresiyle çağırır. Trafik
// 30 dakikada sönen bir sıçrama yapar, hata yalnız ilk mins dakikadadır.
func examFleet(from, mins int, rate float64) ([]vmtest.Service, []vmtest.Dep, []entity.Relation) {
	surge := func(m time.Time) float64 {
		if i := int(m.Sub(t0).Minutes()); i >= from && i < from+30 {
			return 1 + 2.7*float64(from+30-i)/30
		}
		return 1
	}
	shaped := func(load, usual, bad float64) func(time.Time) vmtest.Minute {
		base := model(load, usual, 60, from, from+mins, func(m *vmtest.Minute) { m.Ms *= 80 })
		return func(at time.Time) vmtest.Minute {
			m, k := base(at), surge(at)
			m.Load, m.Failed = m.Load*k, m.Failed*k
			if i := int(at.Sub(t0).Minutes()); i >= from && i < from+mins {
				m.Failed = m.Load * bad
			}
			return m
		}
	}
	svcs := []vmtest.Service{{Name: "kart-prod", Family: "http", At: shaped(6000, .003, rate)}}
	var deps []vmtest.Dep
	var rels []entity.Relation
	for i := range 15 {
		name := fmt.Sprintf("cagiran-%02d", i)
		svcs = append(svcs, vmtest.Service{Name: name, Family: "http", At: model(300, .002, 90, 0, 0, nil)})
		deps = append(deps, vmtest.Dep{Caller: name, Target: "kart-prod.ornek.test", Family: "http", At: shaped(40, .002, .6)})
		rels = append(rels, calls("svc:"+name, "svc:kart-prod"))
	}
	return svcs, deps, rels
}

type examWorld struct {
	s      *shop
	e      *Engine
	vm     *vmtest.VM
	client problemdetect.VM
}

func newExam(t *testing.T, svcs []vmtest.Service, deps []vmtest.Dep, rels []entity.Relation) *examWorld {
	t.Helper()
	t.Cleanup(chstore.SetProblemEngineForTest(chstore.ProblemEngineSetting{Mode: modeOn, Detect: chstore.ProblemEngineDetectOwn, Notify: true}))
	vm, client, stop := vmtest.New(svcs...)
	t.Cleanup(stop)
	vm.Add(vmtest.Extra{Deps: deps})
	w := &examWorld{s: newShop(&fake{rels: rels}), vm: vm, client: client}
	w.lead()
	return w
}

// lead — yeni lider: bellek boş, depo aynı.
func (w *examWorld) lead() {
	w.e = w.s.engine(lead())
	w.e.SetDetector(problemdetect.New(problemdetect.Options{VM: w.client}))
}

// play — [from, to) tikleri; her tik dakika sınırından 3 sn sonra.
func (w *examWorld) play(t *testing.T, from, to int, o *outcome) {
	t.Helper()
	for m := from; m < to; m++ {
		before := w.vm.Requests()
		if err := w.e.Tick(t.Context(), at(m).Add(tickPhase)); err != nil {
			t.Fatalf("dk %d: %v", m, err)
		}
		o.maxReq = max(o.maxReq, w.vm.Requests()-before)
		if len(w.s.openRows()) > 0 && o.openedAt < 0 {
			o.openedAt = m
		}
	}
	o.sent, o.rows = w.s.sent, nil
	for _, p := range w.s.rows {
		o.rows = append(o.rows, p)
	}
}

func within(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	t.Logf("%-34s gerçek %10.2f  motor %10.2f  sapma %+.1f%%", name, want, got, 100*(got-want)/want)
	if math.Abs(got-want) > tol*want {
		t.Errorf("%s: %v, gerçek %v (pay %%%g)", name, got, want, 100*tol)
	}
}

// Gerçek olayın biçimi: servis geneli ~%15, çağıranlar dış adresten %60, aynı anda
// trafik ~4 katı. Tek Problem, kök servisin kendisi, tek bildirim; sayılar gerçek
// değerlerle aynı; trafik hâlâ yüksekken kapanır.
func TestExamExternalAddress(t *testing.T) {
	const from, mins = 100, 8
	svcs, deps, rels := examFleet(from, mins, .154)
	w := newExam(t, svcs, deps, rels)
	o := outcome{openedAt: -1}
	w.play(t, 0, from+30, &o)
	if len(o.rows) != 1 || len(o.sent) != 1 || o.maxReq > 8 {
		t.Fatalf("%d satır, %d bildirim, dakikada en çok %d istek: %+v", len(o.rows), len(o.sent), o.maxReq, o.rows)
	}
	p := o.rows[0]
	if p.ResolvedAt == nil {
		t.Fatalf("kapanmadı: %+v", p)
	}
	t.Logf("açılış +%d dk, kapanış +%d dk\n%s", o.openedAt-from, int(time.Unix(0, *p.ResolvedAt).Sub(at(from)).Minutes()), p.Description)
	if o.openedAt-from > 5 || p.Status != "resolved" || chstore.EngineRowEntity(p) != "svc:kart-prod" || o.sent[0].prio != "P1" {
		t.Errorf("açılış +%d, satır %+v", o.openedAt-from, p)
	}
	if !strings.Contains(p.Description, "istek sayısı yaklaşık 4 katına") {
		t.Errorf("trafik artışı yazılmadı: %s", p.Description)
	}
	f, _ := chstore.ParseEngineFacts(p.Description)
	var total, worst, calls float64
	for m := range mins {
		x := svcs[0].At(at(from + m))
		total, worst, calls = total+x.Failed, max(worst, x.Failed), calls+x.Load
	}
	within(t, "toplam başarısız istek", f.FailedTotal, total, .01)
	within(t, "en kötü dakikada başarısız", f.FailedPeak, worst, .01)
	within(t, "en yüksek oran (%)", f.Peak, 15.4, .01)
	within(t, "normal oran (%)", f.Normal, .3, .1)
	within(t, "oran: toplam hata ÷ toplam istek", f.Peak, 100*total/calls, .01)
	within(t, "etkilenen servis", float64(f.AffectedServices), 15, 0)
	if p.StartedAt != at(from).UnixNano() {
		t.Errorf("başlangıç %s, gerçek %s", time.Unix(0, p.StartedAt).UTC(), at(from))
	}
	if f.EndNs != at(from+mins).UnixNano() {
		t.Errorf("bitiş %s, gerçek %s", time.Unix(0, f.EndNs).UTC(), at(from+mins))
	}
}

// Lider arıza ortasında değişir: ikinci satır ve ikinci bildirim yok.
func TestExamLeaderChange(t *testing.T) {
	const from, mins = 100, 40
	svcs, deps, rels := examFleet(from, mins, .154)
	for _, after := range []int{2, 4, 5, 12} { // teyit öncesi, açılış anı, hemen sonrası, arıza ortası
		t.Run(fmt.Sprintf("+%d dk", after), func(t *testing.T) {
			w := newExam(t, svcs, deps, rels)
			o := outcome{openedAt: -1}
			w.play(t, 0, from+after, &o)
			w.lead()
			w.play(t, from+after, from+mins+100, &o)
			if len(o.rows) != 1 || len(o.sent) != 1 || o.rows[0].Status != "resolved" {
				t.Fatalf("%d satır, %d bildirim: %+v", len(o.rows), len(o.sent), o.rows)
			}
			t.Logf("açılış +%d", o.openedAt-from)
		})
	}
}

// İki dakikalık ağır arıza: Problem açılmaz, bildirim gitmez, geçmişte tek kayıt.
func TestExamBriefFault(t *testing.T) {
	const from = 100
	svcs := []vmtest.Service{{Name: "kart-prod", Family: "http", At: model(6000, .003, 60, from, from+2, func(m *vmtest.Minute) { m.Failed = m.Load * .5 })}}
	w := newExam(t, svcs, nil, nil)
	o := outcome{openedAt: -1}
	w.play(t, 0, from+80, &o)
	if len(o.rows) != 1 || len(o.sent) != 0 || o.openedAt >= 0 {
		t.Fatalf("%d satır, %d bildirim: %+v", len(o.rows), len(o.sent), o.rows)
	}
	p := o.rows[0]
	if p.Status != "resolved" || !chstore.EngineQuietClosed(p) || *p.ResolvedAt != at(from+2).UnixNano() || p.StartedAt != at(from).UnixNano() {
		t.Errorf("%+v", p)
	}
	f, _ := chstore.ParseEngineFacts(p.Description)
	within(t, "toplam başarısız istek", f.FailedTotal, svcs[0].At(at(from)).Failed+svcs[0].At(at(from+1)).Failed, .01)
}

// Ölçüm arıza sırasında kesilir ve 3 saat gelmez: satır kapanır ama "düzeldi" denmez.
func TestExamUnmeasuredClose(t *testing.T) {
	const from = 100
	svcs := []vmtest.Service{{Name: "kart-prod", Family: "http", At: model(6000, .003, 60, from, from+900, func(m *vmtest.Minute) { m.Failed = m.Load * .5 })}}
	w := newExam(t, svcs, nil, nil)
	o := outcome{openedAt: -1}
	w.play(t, 0, from+15, &o)
	w.vm.Fail(func(string) string { return "422" })
	w.play(t, from+15, from+180, &o)
	if len(w.s.openRows()) != 1 {
		t.Fatalf("3 saat dolmadan kapandı: %+v", o.rows)
	}
	w.play(t, from+180, from+230, &o)
	if len(o.rows) != 1 || !chstore.ClosedUnmeasured(o.rows[0]) || chstore.EngineQuietClosed(o.rows[0]) || len(o.sent) != 1 {
		t.Errorf("%d bildirim: %+v", len(o.sent), o.rows)
	}
}

// Ölçüm yolundaki aksaklıklarda ekrandaki sayılar: kayıp dakika yalnız kendi
// isteklerini eksiltir, geç gelen veri hiçbir şeyi eksiltmez. Sayaç
// sıfırlanması, pod yeniden başlaması ve çok cluster sorgunun biçimindedir: seri
// başına increase(), sonra servise göre toplam; sahte VM başka biçimi tanımaz.
func TestExamNumbers(t *testing.T) {
	const from, mins = 100, 10
	base := model(6000, .003, 60, from, from+mins, func(m *vmtest.Minute) { m.Failed = m.Load * .2 })
	hole := func(at time.Time) vmtest.Minute {
		m := base(at)
		m.Absent = int(at.Sub(t0).Minutes()) == from+5
		return m
	}
	for _, c := range []struct {
		name string
		at   func(time.Time) vmtest.Minute
		late int // dakikanın ölçümü bitişinden kaç dakika sonra okunuyor
	}{{"olağan", base, 0}, {"bir dakika eksik", hole, 0}, {"2 dk geç", base, 2}, {"3 dk geç", base, 3}} {
		t.Run(c.name, func(t *testing.T) {
			w := newExam(t, []vmtest.Service{{Name: "kart-prod", Family: "http", At: c.at}}, nil, nil)
			o := outcome{openedAt: -1}
			for m := range from + 60 {
				w.vm.Late(func(end int64) bool { return c.late > 0 && at(m).Unix()-end < int64(c.late)*60 })
				w.play(t, m, m+1, &o)
			}
			if len(o.rows) != 1 || len(o.sent) != 1 || o.rows[0].Status != "resolved" {
				t.Fatalf("%d satır, %d bildirim: %+v", len(o.rows), len(o.sent), o.rows)
			}
			f, _ := chstore.ParseEngineFacts(o.rows[0].Description)
			total, worst := 0.0, 0.0
			for m := range mins {
				if x := c.at(at(from + m)); !x.Absent {
					total, worst = total+x.Failed, max(worst, x.Failed)
				}
			}
			t.Logf("açılış +%d, başlangıç %+d dk, bitiş %+d dk", o.openedAt-from, int(time.Unix(0, o.rows[0].StartedAt).Sub(at(from)).Minutes()),
				int(time.Unix(0, f.EndNs).Sub(at(from+mins)).Minutes()))
			within(t, "toplam başarısız istek", f.FailedTotal, total, .01)
			within(t, "en kötü dakikada başarısız", f.FailedPeak, worst, .01)
			within(t, "en yüksek oran (%)", f.Peak, 20, .01)
			within(t, "normal oran (%)", f.Normal, .3, .1)
			if o.rows[0].StartedAt != at(from).UnixNano() || f.EndNs != at(from+mins).UnixNano() {
				t.Errorf("başlangıç ya da bitiş kaydı")
			}
		})
	}
}
