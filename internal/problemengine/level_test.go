package problemengine

// level_test.go — "yeni olağan" motorun içinde: Problem nedeniyle kapanır,
// kabul edilen seviye dizinle sonraki lidere geçer.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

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
	spread := 0.01
	for i := range 20 { // eskiden yeniye
		c.Opens = append(c.Opens, problemdetect.Open{ID: fmt.Sprintf("svc:a|dep_error_rate@db@d%d|%d", i, i+1), Base: []float64{0.002}, Spread: &spread})
	}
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
		if got := decodeCarry(raw); len(got.Levels) == 0 || len(got.Levels) > 60 || got.Levels[0].Series != "a\x00b" || len(got.Opens) > 0 {
			t.Errorf("%+v", got)
		}
	}
	// Yer varsa hepsi gider; açık olay listesini bilmeyen sürüm ötekileri okur.
	raw, _, err := encodeWithCarry(idx, c, chstore.ProblemEngineBlobMax)
	if got := decodeCarry(raw); err != nil || len(got.Opens) != 20 || *got.Opens[19].Spread != spread || len(got.Levels) != 61 || len(got.Loads) != 1 {
		t.Errorf("%v %+v", err, got)
	}
	var old []struct {
		ID    string `json:"p"`
		Carry *struct {
			Levels []problemdetect.Level `json:"l"`
			Loads  []string              `json:"o"`
		} `json:"c"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || len(old) != 41 || old[40].ID != "" || len(old[40].Carry.Levels) != 61 || len(old[40].Carry.Loads) != 1 {
		t.Errorf("önceki sürüm: %v, %d satır", err, len(old))
	}
}

// withoutOpens — v1.0.25'in yazdığı dizin: açık olayların tabanı yok.
func withoutOpens(t *testing.T, raw []byte) []byte {
	t.Helper()
	c := decodeCarry(raw)
	idx, err := decodeIndex(raw)
	if err != nil || len(c.Opens) == 0 {
		t.Fatalf("%v, devredilen olay %d", err, len(c.Opens))
	}
	c.Opens = nil
	raw, _, err = encodeWithCarry(idx, c, chstore.ProblemEngineBlobMax)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// Önceki sürümün dizininden devralan lider 3 günden eski bağımlılık hatasını
// saatlerce ölçemez, sonra "ölçülemedi" ile kapatır: çağıranı hata alan servisin
// yük düşüşü bu sürede de yeni olağan sayılmaz ve hata yeniden ölçülünce asılı
// servis kanıtı doğar.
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
	f.index = withoutOpens(t, f.index)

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

// Uzun süren bağımlılık hatası devirde tek Problem kalır: dizinde adı geçmeyen
// (5. ve sonraki) çağıranların olayı da kimliğiyle sürer, yanında ikinci Problem
// doğmaz; asılı servis kanıtı aynı kimlikle hemen geri gelir. Arıza bitince
// kapanır.
func TestLongDependencyFaultAcrossLeaders(t *testing.T) {
	for _, age := range []int{300, 6 * 1440} {
		t.Run(fmt.Sprint(age), func(t *testing.T) {
			const from, callers = 100, 7
			second := from + age
			to := second + 1500
			services := []vmtest.Service{{Name: "orders", Family: "http", At: model(600, 0.002, 80, from, to, func(m *vmtest.Minute) { m.Load, m.Failed = m.Load*0.05, 0 })}}
			var x vmtest.Extra
			var rels []entity.Relation
			for i := range callers {
				name := fmt.Sprintf("caller-%d", i)
				services = append(services, vmtest.Service{Name: name, Family: "http", At: model(900, 0.002, 60, 0, 0, nil)})
				x.Deps = append(x.Deps, vmtest.Dep{Caller: name, Target: "orders", Family: "http",
					At: model(300+20*float64(i), 0.002, 80, from, to, func(m *vmtest.Minute) { m.Failed = m.Load * 0.9 })})
				rels = append(rels, calls("svc:"+name, "svc:orders"))
			}
			e, f, vm, _ := ownEngine(t, services)
			vm.Add(x)
			f.rels = rels
			run(t, e, f, 0, second-6) // dizin 5 dakikada bir yazılır
			if ps := actives(e); len(ps) != 1 {
				t.Fatalf("%d Problem", len(ps))
			}
			id := actives(e)[0].ID
			hung := func(e *Engine) string {
				for _, r := range e.term.st.Evs {
					if r.Measure == pc.MHung && r.State == pc.StOpen {
						return r.Src
					}
				}
				return ""
			}
			hungID := hung(e)

			vm2, client, stop := vmtest.New(services...)
			t.Cleanup(stop)
			vm2.Add(x)
			e2 := New(f, nil, f, lead())
			e2.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
			prev, closed := 0, 0
			for m := second; m < to+60; m++ {
				run(t, e2, f, m, m)
				if n := vm2.Requests() - prev; n > 8 {
					t.Fatalf("dk %d: %d VM isteği", m-second, n)
				}
				prev = vm2.Requests()
				ps := actives(e2)
				if len(ps) > 1 || len(ps) == 1 && ps[0].ID != id || len(ps) == 0 && m < to {
					t.Fatalf("dk %d: %+v", m-second, ps)
				}
				if len(ps) == 0 && closed == 0 {
					closed = m
				}
				errs := 0
				for _, r := range e2.term.st.Evs {
					if r.EndReason == pc.ReasonBlind {
						t.Fatalf("dk %d: ölçülemedi ile kapandı: %+v", m-second, r.Event)
					}
					if r.Measure == pc.MDepErr && r.State == pc.StOpen && !r.Syn {
						errs++
					}
				}
				if m >= second+30 && m < to && (errs != callers || hung(e2) != hungID || hungID == "") {
					t.Fatalf("dk %d: %d çağıran, asılı %q, önceki %q", m-second, errs, hung(e2), hungID)
				}
			}
			if closed == 0 || closed > to+30 {
				t.Errorf("arıza %d, kapanış %d", to, closed)
			}
		})
	}
}

// Günlerce süren hata ve hafif yavaşlık sırasında başlayan gerçek yavaşlama
// devirden sonra da aynı Problemdir; hata bitince de sürer, yenisi doğmaz.
func TestSlowdownAfterMildDaysAcrossLeaders(t *testing.T) {
	const from, slow, second = 100, 100 + 4*1440, 100 + 6*1440
	const to = second + 1470
	services := []vmtest.Service{{Name: "orders", Family: "http"}}
	base := model(600, 0.002, 80, 0, 0, nil)
	services[0].At = func(at time.Time) vmtest.Minute {
		x := base(at)
		m := int(at.Sub(t0).Minutes())
		if m >= from && m < second+5 {
			x.Failed = x.Load * 0.2
		}
		switch {
		case m >= slow && m < to:
			x.Ms *= 2.5
		case m >= from && m < slow:
			x.Ms *= 1.4
		}
		return x
	}
	e, f, _, _ := ownEngine(t, services)
	run(t, e, f, 0, second-1)
	known := map[string]bool{} // hatanın ve yavaşlamanın Problemi
	for _, p := range actives(e) {
		known[p.ID] = true
	}
	if len(known) != 2 {
		t.Fatalf("%v", known)
	}
	_, client, stop := vmtest.New(services...)
	t.Cleanup(stop)
	e2 := New(f, nil, f, lead())
	e2.SetDetector(problemdetect.New(problemdetect.Options{VM: client}))
	closed := 0
	for m := second; m < to+60; m++ {
		run(t, e2, f, m, m)
		ps := actives(e2)
		for _, p := range ps {
			if !known[p.ID] {
				t.Fatalf("devir+%d: yeni Problem %s, önceki %v", m-second, p.ID, known)
			}
		}
		if want := m < to; want && len(ps) == 0 || want && m > second+60 && len(ps) != 1 {
			t.Fatalf("devir+%d: %d Problem", m-second, len(ps))
		}
		if len(ps) == 0 && closed == 0 {
			closed = m
		}
	}
	if closed == 0 || closed > to+30 {
		t.Errorf("arıza %d, kapanış %d", to, closed)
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
