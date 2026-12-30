package problemengine

// level_test.go — "yeni olağan" motorun içinde: Problem nedeniyle kapanır,
// kabul edilen seviye dizinle sonraki lidere geçer.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

func TestNewNormalClosesProblemAndIsHandedOver(t *testing.T) {
	const from, days = 60, 3 * 1440
	services := []vmtest.Service{{Name: "orders", Family: "http", At: model(600, 0.002, 80, from, 1<<30, func(m *vmtest.Minute) { m.Ms *= 5 })}}
	e, f, _, _ := ownEngine(t, services)
	run(t, e, f, 0, from+days-600)
	ps := actives(e)
	if len(ps) != 1 || ps[0].Status != "open" {
		t.Fatalf("%+v", ps)
	}
	id := ps[0].ID

	next := func() *Engine { // yeni lider aynı dizinle
		vm, client, stop := vmtest.New(services...)
		t.Cleanup(stop)
		_ = vm
		x := New(f, nil, f, lead())
		x.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
		return x
	}
	e2 := next()
	reason, closed := "", 0
	for m := from + days - 599; m < from+days+300; m++ {
		run(t, e2, f, m, m)
		ps := actives(e2)
		if closed == 0 && len(ps) == 0 {
			closed = m
		}
		if closed == 0 && ps[0].ID != id || closed > 0 && len(ps) > 0 {
			t.Fatalf("dk %d: %+v", m, ps)
		}
		for _, r := range e2.term.st.Evs {
			if r.EndReason != "" {
				reason = r.EndReason
			}
		}
	}
	if closed < from+days || closed > from+days+200 || reason != pc.ReasonNewNormal {
		t.Errorf("kapanış %d, neden %q", closed, reason)
	}
	if c := decodeCarry(f.index); len(c.Levels) != 1 || c.Levels[0].Series != "orders" {
		t.Fatalf("devir %+v", c)
	}
	e3 := next()
	for m := from + days + 300; m < from+days+300+1440; m++ {
		run(t, e3, f, m, m)
		if ps := actives(e3); len(ps) > 0 {
			t.Fatalf("dk %d: kabul edilen seviye yeniden açıldı: %+v", m, ps[0])
		}
	}
}

// Devir satırı önceki sürümün okuduğu biçimi bozmaz ve hiçbir Problemi düşürmez:
// kalan yere sığdığı kadar girer. Devir yoksa dizin bayt bayt aynıdır.
func TestCarryRow(t *testing.T) {
	var idx []pc.IndexEntry
	for i := range 40 {
		idx = append(idx, pc.IndexEntry{ProblemID: fmt.Sprintf("pm:%d", i), StartNs: 1, OpenNs: 1, SeedEvent: strings.Repeat("a", 40)})
	}
	plain, _, _ := encodeIndex(idx, chstore.ProblemEngineBlobMax)
	if raw, _, err := encodeWithCarry(idx, problemdetect.Carry{}, chstore.ProblemEngineBlobMax); err != nil || string(raw) != string(plain) {
		t.Fatalf("%v %s", err, raw)
	}
	c := problemdetect.Carry{Levels: []problemdetect.Level{{Series: "a\x00b", From: 3600, At: 7200, Now: []float64{400}}}, Loads: []string{"svc:a|load|1"}}
	for i := range 60 { // yeniden eskiye
		c.Levels = append(c.Levels, problemdetect.Level{Series: fmt.Sprintf("s%d", i), From: 3600, At: int64(7000 - i), Now: []float64{400}})
	}
	for _, n := range []int{0, 5, 40} {
		plain, alone, _ := encodeIndex(idx[:n], 1500)
		raw, dropped, err := encodeWithCarry(idx[:n], c, 1500)
		if err != nil || len(raw) > 1500 || dropped != alone {
			t.Fatalf("%d bayt, düşen %d, devirsiz %d, %v", len(raw), dropped, alone, err)
		}
		back, err := decodeIndex(raw)
		if err != nil || len(back) != n-dropped {
			t.Fatalf("%d satır, %v", len(back), err)
		}
		if n == 40 { // yer kalmadı
			if string(raw) != string(plain) {
				t.Errorf("devir dizini değiştirdi: %s", raw)
			}
			continue
		}
		if got := decodeCarry(raw); len(got.Levels) == 0 || len(got.Levels) > 60 || got.Levels[0].Series != "a\x00b" {
			t.Errorf("%+v", got)
		}
	}
}

// Yeni lider 3 günden eski bağımlılık hatasını saatlerce ölçemez, sonra
// "ölçülemedi" ile kapatır: çağıranı hata alan servisin yük düşüşü bu sürede de
// yeni olağan sayılmaz ve hata yeniden ölçülünce asılı servis kanıtı doğar.
func TestHungServiceLoadIsHeldAfterHandover(t *testing.T) {
	const from, start = 100, 100 + 3*1440 + 400
	services := []vmtest.Service{
		{Name: "web", Family: "http", At: model(900, 0.002, 60, 0, 0, nil)},
		{Name: "orders", Family: "http", At: model(600, 0.002, 80, from, 1<<30, func(m *vmtest.Minute) { m.Load, m.Failed = m.Load*0.05, 0 })},
	}
	extra := vmtest.Extra{Deps: []vmtest.Dep{{Caller: "web", Target: "orders", Family: "http",
		At: model(500, 0.002, 80, from, 1<<30, func(m *vmtest.Minute) { m.Failed = m.Load * 0.9 })}}}
	e, f, vm, _ := ownEngine(t, services)
	vm.Add(extra)
	f.rels = []entity.Relation{calls("svc:web", "svc:orders")}
	run(t, e, f, 0, from+130)

	vm2, client, stop := vmtest.New(services...)
	t.Cleanup(stop)
	vm2.Add(extra)
	e2 := New(f, nil, f, lead())
	e2.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
	blind, hung := false, false
	for m := start; m < start+1440; m++ {
		run(t, e2, f, m, m)
		load := false
		for _, x := range e2.term.st.Evs {
			load = load || x.Measure == pc.MLoad && x.State != pc.StClosed
			blind = blind || x.Measure == pc.MDepErr && x.EndReason == pc.ReasonBlind
			hung = hung || x.Measure == pc.MHung
		}
		if !load {
			t.Fatalf("devirden %d dk sonra yük olayı kapandı", m-start)
		}
	}
	if !blind || !hung {
		t.Errorf("hata ölçülemedi ile kapandı %v, asılı kanıtı %v", blind, hung)
	}
}

// Hatanın bittiği görülünce ya da kararlılık süresi boyunca hiç görülmeyince
// hedef bırakılır.
func TestFailingTargets(t *testing.T) {
	ev := func(state pc.EvState, target, reason string) []pc.Event {
		return []pc.Event{{Entity: "svc:web", Measure: pc.MDepErr, TargetRaw: "orders", Target: target, State: state, EndReason: reason}}
	}
	const days3 = 3 * 1440
	for name, c := range map[string]struct {
		evs  []pc.Event // ikinci tikte
		at   int        // ikinci tikin dakikası
		want int
	}{
		"sürüyor":                      {ev(pc.StOpen, "svc:orders", ""), 1, 1},
		"ölçülemiyor":                  {ev(pc.StBlind, "", ""), 1, 1},
		"ölçülemediği için kapandı":    {ev(pc.StClosed, "svc:orders", pc.ReasonBlind), 1, 1},
		"kapandıktan sonra görülmüyor": {nil, days3, 1},
		"3 gündür görülmüyor":          {nil, days3 + 1, 0},
		"temiz":                        {ev(pc.StClean, "svc:orders", ""), 1, 0},
		"kaynağı kapattı":              {ev(pc.StClosed, "svc:orders", reasonSwitched), 1, 0},
	} {
		tm := &term{}
		if got := tm.failingTargets(ev(pc.StBlind, "svc:orders", ""), at(0)); len(got) != 1 {
			t.Fatalf("%s: %v", name, got)
		}
		if got := tm.failingTargets(c.evs, at(c.at)); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
