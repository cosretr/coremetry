package problemengine

import (
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/entity"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

// Tek rotası bozulan servis: tek Problem, kökü servis, başlığında rota.
func TestBrokenRouteIsOneProblem(t *testing.T) {
	const from, to = 90, 115
	fail := func(m *vmtest.Minute) { m.Failed = m.Load * 0.3 }
	e, f, vm, _ := ownEngine(t, []vmtest.Service{
		{Name: "orders", Family: "http", At: model(3000, 0.002, 80, 0, 0, nil), Routes: []vmtest.Route{
			{Name: "/pay", At: model(60, 0.002, 80, from, to, fail)}, {Name: "/list", At: model(2900, 0.002, 80, 0, 0, nil)}}},
		{Name: "web", Family: "http", At: model(900, 0.002, 60, 0, 0, nil), Routes: []vmtest.Route{{Name: "/", At: model(900, 0.002, 60, 0, 0, nil)}}}})
	ids, roots, titled, prev := map[string]bool{}, map[string]bool{}, false, 0
	for m := range to + 45 {
		run(t, e, f, m, m)
		if n := vm.Requests() - prev; n > 8 {
			t.Fatalf("dk %d: %d VM isteği", m, n)
		}
		prev = vm.Requests()
		for _, p := range actives(e) {
			ids[p.ID], roots[p.Root.Entity] = true, true
			titled = titled || strings.Contains(p.Title, "/pay")
		}
		if m < from && len(ids) > 0 {
			t.Fatalf("dk %d: sakin filoda Problem", m)
		}
	}
	if len(ids) != 1 || len(roots) != 1 || !roots["svc:orders"] || !titled {
		t.Errorf("Problemler %v, kökler %v, başlıkta rota %v", ids, roots, titled)
	}
	if n := len(actives(e)); n != 0 {
		t.Errorf("arıza bitti, %d Problem açık", n)
	}
	if last := f.reports[len(f.reports)-1]; last.Coverage == nil || last.Coverage.Routes != 3 {
		t.Errorf("%+v", last.Coverage)
	}
}

// Karar 4a ve 4b: yük düşüşü tek başına hiçbir şey açmaz; çağıranların hatasıyla
// servis erişilemezdir ve tek P1 açılır; toplu işte ikisi de yok.
func TestHungServiceOpensUnavailable(t *testing.T) {
	const from, to = 100, 130
	drop := func(m *vmtest.Minute) { m.Load, m.Failed = m.Load*0.02, 0 }
	refuse := func(m *vmtest.Minute) { m.Failed = m.Load * 0.9 }
	for _, c := range []struct {
		name, target string
		refuse       func(*vmtest.Minute)
		load, hung   bool
	}{
		{"yalnız düşüş", "orders", nil, true, false},
		{"düşüş ve çağıran hatası", "orders", refuse, true, true},
		{"toplu iş", "orders-batch", refuse, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, f, vm, _ := ownEngine(t, []vmtest.Service{
				{Name: "web", Family: "http", At: model(900, 0.002, 60, 0, 0, nil)},
				{Name: c.target, Family: "http", At: model(600, 0.002, 80, from, to, drop)}})
			vm.Add(vmtest.Extra{Deps: []vmtest.Dep{{Caller: "web", Target: c.target, Family: "http", At: model(500, 0.002, 80, from, to, c.refuse)}}})
			f.rels = []entity.Relation{calls("svc:web", "svc:"+c.target)}
			load, hung, clean := false, false, false
			ids, prios := map[string]bool{}, map[string]bool{}
			for m := range to + 40 {
				run(t, e, f, m, m)
				open := false
				for _, x := range e.term.st.Evs {
					load = load || x.Measure == pc.MLoad
					if x.Measure == pc.MHung {
						hung, open = true, open || x.State == pc.StOpen
						if !x.Opens || x.Class != pc.ClsUnavail || x.Entity != "svc:"+c.target {
							t.Fatalf("dk %d: %+v", m, x)
						}
					}
				}
				clean = !open
				for _, p := range actives(e) {
					ids[p.ID] = true
					if p.Root.Entity == "svc:"+c.target {
						prios[p.Priority] = true
					}
				}
			}
			if load != c.load || hung != c.hung || prios["P1"] != c.hung || !clean {
				t.Errorf("yük %v, asılı %v, öncelik %v, kapandı %v", load, hung, prios, clean)
			}
			if want := c.refuse != nil; (len(ids) > 0) != want || len(ids) > 1 {
				t.Errorf("Problemler %v", ids)
			}
			for k := range e.term.owned {
				if strings.Contains(k, pc.MHung) {
					t.Errorf("kapanan olay asılı: %s", k)
				}
			}
		})
	}
}
