package problemcore

import (
	"fmt"
	"testing"
)

// minute — tek olayın bir dakikalık ölçümü.
func (r *run) minute(min int, evs ...Event) []Op {
	for i := range evs {
		evs[i].LastNs = ns(min)
	}
	ops := Step(r.st, at(min), Batch{Events: evs}, r.topo, DefaultConfig())
	r.ops = append(r.ops, ops...)
	return ops
}

// clean, from–… dakikalarındaki temiz dakika sayıları: teyit kararı ve dakikası.
func confirmed(t *testing.T, first int, clean ...int) (status string, at int) {
	r := start(t, calls())
	for i, c := range clean {
		e := errEv("a", 0.002, 0.3, 200)
		e.StartNs, e.CleanRun = ns(first), c
		r.minute(i, e)
		if p := r.st.Problems()[0]; p.Status != "analysis" {
			return p.Status, i
		}
	}
	return "analysis", len(clean)
}

func TestConfirmDecision(t *testing.T) {
	for _, c := range []struct {
		name   string
		first  int // ilk ihlal
		clean  []int
		status string
		at     int
	}{
		{"süren ihlal", -3, []int{0, 0, 0}, "open", 2},
		{"kısa sıçrama", -3, []int{0, 1, 2}, "transient", 2},
		{"tek temiz dakika karar değildir, sonraki ihlal açar", -3, []int{0, 0, 1, 0}, "open", 3},
		{"tek temiz dakika karar değildir, sonraki temiz eler", -3, []int{0, 0, 1, 2}, "transient", 3},
		{"aralıklı: ihlaller 7 dakikadan uzun aralıkta", -9, []int{0, 1, 2}, "open", 2},
	} {
		if s, at := confirmed(t, c.first, c.clean...); s != c.status || at != c.at {
			t.Errorf("%s: %s, dakika %d; beklenen %s, %d", c.name, s, at, c.status, c.at)
		}
	}
}

// Geçici sayılan seri on dakika içinde yeniden ateşlerse ikinci kez elenmez.
func TestTransientOnlyOnce(t *testing.T) {
	r := start(t, calls())
	ep := func(id string, from, min, clean int) {
		e := errEv("a", 0.002, 0.3, 200)
		e.ID, e.StartNs, e.CleanRun = id, ns(from), clean
		r.minute(min, e)
	}
	ep("1", -3, 0, 0)
	ep("1", -3, 1, 1)
	ep("1", -3, 2, 2)
	eq(t, "geçici", r.count("transient"), 1)
	ep("2", 5, 8, 0)
	ep("2", 5, 9, 1)
	ep("2", 5, 10, 2)
	eq(t, "geçici", r.count("transient"), 1)
	eq(t, "açılış", r.count("open"), 1)
}

// Sırayla kısa süre bozulan çağıranlar ortak arıza değildir; aynı anda ihlalde
// olanlar öyledir.
func TestSharedTargetNeedsCurrentViolations(t *testing.T) {
	for _, together := range []bool{true, false} {
		var edges []string
		var evs []Event
		for i := range 6 {
			n := fmt.Sprintf("s%d", i)
			edges = append(edges, svc(n)+">"+db)
			e := depEv(n, db, MDepErr)
			e.StartNs = ns(-3)
			if !together && i > 0 {
				e.CleanRun = 1
			}
			evs = append(evs, e)
		}
		r := start(t, calls(edges...))
		r.minute(0, evs...)
		syn := false
		for _, e := range r.st.Evs {
			syn = syn || e.Syn
		}
		eq(t, fmt.Sprintf("birlikte=%v: hedefin olayı", together), syn, together)
	}
}

// Günlerce süren Problemde kapanan üyeler birikmez; kök ve kimlik değişmez,
// bırakılan varlık etkilenen olarak kalır.
func TestLongProblemStaysBounded(t *testing.T) {
	var edges []string
	for i := range 400 {
		edges = append(edges, svc(fmt.Sprintf("c%03d", i))+">"+svc("kok"))
	}
	r := start(t, calls(edges...))
	root := errEv("kok", 0.002, 0.3, 300)
	root.StartNs = ns(0)
	old, id := 0, ""
	for m := range 3 * 1440 {
		evs := []Event{root}
		if m >= 5 && m < 85 { // 400 çağıran 80 dakika içinde bozulup kapanır
			for k := range 5 {
				n := fmt.Sprintf("c%03d", (m-5)*5+k)
				for _, e := range []Event{errEv(n, 0.002, 0.3, 50), depEv(n, svc("kok"), MDepErr)} {
					e.StartNs = ns(m)
					evs = append(evs, e)
				}
			}
		}
		if m >= 10 && m < 90 {
			for k := range 5 {
				n := fmt.Sprintf("c%03d", (m-10)*5+k)
				for _, e := range []Event{errEv(n, 0.002, 0.3, 50), depEv(n, svc("kok"), MDepErr)} {
					e.StartNs, e.State = ns(m-5), StClean
					evs = append(evs, e)
				}
			}
		}
		if m%5 == 0 {
			x := info(svc("kok"), MException)
			x.Measure, x.ID = MDeploy, fmt.Sprintf("d%d", m)
			x.StartNs, x.EndNs, x.State = ns(m), ns(m), StClosed
			x.TargetRaw = x.ID
			evs = append(evs, x)
		}
		r.minute(m, evs...)
		old += r.st.Dropped()["old"]
		if m == 20 {
			id = r.live()[0].ID
		}
	}
	p := r.want(1, svc("kok"))[0]
	eq(t, "kimlik", p.ID, id)
	eq(t, "kök değişimi", r.count("root_changed"), 0)
	all := map[string]bool{}
	for _, id := range p.Affected {
		all[id] = true
	}
	for _, e := range r.st.Events(p.ID) {
		all[e.Entity] = true
	}
	eq(t, "üye ya da etkilenen varlık", len(all), 401)
	if old == 0 || len(p.Members) > maxOldInfo+maxOldMembers+20 || len(r.st.Evs) > maxOldInfo+maxOldMembers+40 {
		t.Errorf("üye %d, durumdaki olay %d, bırakılan %d", len(p.Members), len(r.st.Evs), old)
	}
}

// Lider devri, ölçüm kesikken: dizinde adı geçen kör olay Problemini açık tutar,
// geçmeyen yeni Problem doğurmaz; ölçülemedi süresi son ölçümden işler.
func TestRestoreBlindEvents(t *testing.T) {
	cfg := DefaultConfig()
	r := start(t, calls(), src{ev: errEv("a", 0.002, 0.3, 200), to: 500}).to(0, 20)
	id := r.want(1)[0].ID
	e, stray := errEv("a", 0.002, 0.3, 200), errEv("z", 0.002, 0.3, 200)
	for _, x := range []*Event{&e, &stray} {
		x.StartNs, x.LastNs, x.State = ns(0), ns(20), StBlind
	}
	next := func() *State { return Restore(r.st.Index(), []Event{e, stray}, calls(), cfg, at(60)) }

	st := next()
	eq(t, "Problem", len(st.Problems()), 1)
	eq(t, "kimlik", st.Problems()[0].ID, id)
	eq(t, "üye", len(st.Problems()[0].Members), 1)
	for m := 61; m < 200; m++ {
		Step(st, at(m), Batch{Events: []Event{e, stray}}, calls(), cfg)
		eq(t, "durum", st.Problems()[0].Status, "open")
	}
	for m := 200; m < 212; m++ {
		Step(st, at(m), Batch{Events: []Event{e, stray}}, calls(), cfg)
	}
	eq(t, "3 saat ölçülemeyen kapanır", st.Problems()[0].Status, "closed")

	st = next() // bütün kaynak kör: aynı 3 saat (operatör kararı, 2027-01-01)
	for m := 61; m < 260; m++ {
		Step(st, at(m), Batch{Blind: []Scope{{Source: e.Source}}}, calls(), cfg)
		if m == 200 {
			eq(t, "kör kapsamda bekler", st.Problems()[0].Status, "open")
		}
	}
	eq(t, "kör kapsam 3 saat sonra", st.Problems()[0].Status, "closed")
}
