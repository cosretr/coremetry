package problemengine

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/ml"
	pc "github.com/cilcenk/coremetry/internal/problemcore"
	"github.com/cilcenk/coremetry/internal/problemdetect"
	"github.com/cilcenk/coremetry/internal/problemdetect/vmtest"
)

type countThanos struct{ n atomic.Int64 }

func (c *countThanos) Clusters() []ml.ThanosCluster {
	c.n.Add(1)
	return []ml.ThanosCluster{{ID: "c1"}}
}
func (c *countThanos) Instant(context.Context, string, string, time.Time) ([]ml.ThanosSample, error) {
	c.n.Add(1)
	return nil, nil
}

const ordersDB = "db:postgresql@ordersdb"

// callersOfDB — 8 servis aynı veritabanını çağırır; ilk ikisinin girişi de bozulur.
func callersOfDB(t *testing.T, from, to int, broken func(*vmtest.Minute)) (*Engine, *fake, *vmtest.VM) {
	t.Helper()
	var services []vmtest.Service
	var deps []vmtest.Dep
	for i := range 8 {
		name, own := fmt.Sprintf("caller-%d", i), broken
		if i >= 2 {
			own = nil
		}
		services = append(services, vmtest.Service{Name: name, Family: "http", At: model(400+20*float64(i), 0.002, 80, from, to, own)})
		deps = append(deps, vmtest.Dep{Caller: name, Target: "ordersdb", Family: "db", At: model(300+20*float64(i), 0.002, 20, from, to, broken)})
	}
	e, f, vm, _ := ownEngine(t, services)
	vm.Add(vmtest.Extra{Deps: deps})
	f.rels = nil
	for i := range 8 {
		f.rels = append(f.rels, calls(fmt.Sprintf("svc:caller-%d", i), ordersDB))
	}
	return e, f, vm
}

func TestSharedDatabaseIsOneProblem(t *testing.T) {
	const from, to = 100, 125
	for name, broken := range map[string]func(*vmtest.Minute){
		"hata":     func(m *vmtest.Minute) { m.Failed = m.Load * 0.15 },
		"yavaşlık": func(m *vmtest.Minute) { m.Ms *= 12 },
	} {
		t.Run(name, func(t *testing.T) {
			e, f, vm := callersOfDB(t, from, to, broken)
			ids, roots, prev := map[string]bool{}, map[string]bool{}, 0
			for m := range to + 45 {
				run(t, e, f, m, m)
				if n := vm.Requests() - prev; n > 8 {
					t.Fatalf("dk %d: %d VM isteği", m, n)
				}
				prev = vm.Requests()
				if m == from-1 {
					if c := e.term.coverage; c.PairsLearning != 0 || c.PairsMeasured != 8 {
						t.Fatalf("öğrenme bitmedi: %+v", c)
					}
				}
				for _, p := range actives(e) {
					if p.Status == "open" {
						ids[p.ID] = true
						roots[p.Root.Entity] = true
					}
				}
				if m < from && len(ids) > 0 {
					t.Fatalf("dk %d: sakin filoda Problem", m)
				}
			}
			if len(ids) != 1 || len(roots) != 1 || !roots[ordersDB] {
				t.Errorf("Problemler %v, kökler %v", ids, roots)
			}
			if n := len(actives(e)); n != 0 {
				t.Errorf("arıza bitti, %d Problem açık", n)
			}
		})
	}
}

func TestMeasuredTopology(t *testing.T) {
	rels := []entity.Relation{calls("svc:web", "svc:orders"), calls("svc:web", "db:postgresql@main"), calls("svc:web", "db:mysql@main")}
	key := func(raw string, c pc.Class) problemdetect.MeasuredKey {
		return problemdetect.MeasuredKey{Caller: "web", TargetRaw: raw, Class: c}
	}
	topo := newTopology(rels, nil, false, nil)
	if topo.Measured("svc:web", "svc:orders", pc.ClsError) {
		t.Error("ölçü yokken temiz")
	}
	topo.setMeasured(map[problemdetect.MeasuredKey]bool{key("orders", pc.ClsError): true, key("orders", pc.ClsSlow): false,
		key("main", pc.ClsError): true, key("nowhere", pc.ClsError): true})
	for _, c := range []struct {
		callee string
		class  pc.Class
		want   bool
	}{
		{"svc:orders", pc.ClsError, true},
		{"svc:orders", pc.ClsSlow, false},          // az yük, eksik dakika, etiket yok: dedektör "bilinmiyor" dedi
		{"svc:orders", pc.ClsUnavail, false},       // sınıfın ölçüsü yok
		{"db:postgresql@main", pc.ClsError, false}, // iki varlığa uyuyor
		{"db:mysql@main", pc.ClsError, false},
		{"nowhere", pc.ClsError, false}, // çözülmedi
	} {
		if got := topo.Measured("svc:web", c.callee, c.class); got != c.want {
			t.Errorf("%s %v: %v", c.callee, c.class, got)
		}
	}
	if none, many := topo.unresolved(); none != 1 || many != 1 {
		t.Errorf("çözülmeyen %d, çok uyan %d", none, many)
	}
	// Aynı hedefe giden ikinci ham ad temiz değilse bağ reddedilmez.
	topo.setMeasured(map[problemdetect.MeasuredKey]bool{key("orders", pc.ClsError): true, key("orders:8080", pc.ClsError): false})
	if topo.Measured("svc:web", "svc:orders", pc.ClsError) {
		t.Error("ikinci ad temiz değilken temiz")
	}
	topo.setMeasured(nil)
	if topo.Measured("svc:web", "svc:orders", pc.ClsError) {
		t.Error("eski kaynakta temiz")
	}
}

// Kendi havuz kanıtımız varken eskisi alınmaz; başka servisinki kalır.
func TestOwnPoolReplacesLegacy(t *testing.T) {
	pool := func(id, svc string) pc.Event {
		return pc.Event{ID: id, Entity: "svc:" + svc, Service: svc, Measure: pc.MPool}
	}
	in := input{owned: []pc.Event{pool("own", "orders")}, batch: pc.Batch{Events: []pc.Event{pool("old", "orders"), pool("other", "cart")}}}
	if in.dropOwnPools(); len(in.batch.Events) != 1 || in.batch.Events[0].ID != "other" {
		t.Errorf("%+v", in.batch.Events)
	}
}

// Düşen cluster çekirdeğe kör kapsam olarak gider.
func TestBlindClusterReachesCore(t *testing.T) {
	detectOwn(t)
	f := &fake{}
	e := New(f, nil, f, lead())
	e.SetDetector(&fakeDet{res: problemdetect.Result{Blind: []pc.Scope{{Source: srcThanos, Cluster: "c2"}}}})
	run(t, e, f, 0, 0)
	if last := f.reports[len(f.reports)-1]; !strings.Contains(strings.Join(last.Blind, ","), "thanos@c2") {
		t.Errorf("%v", last.Blind)
	}
}
