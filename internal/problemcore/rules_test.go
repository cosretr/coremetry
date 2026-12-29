package problemcore

import (
	"fmt"
	"math/rand"
	"slices"
	"testing"
)

func pick(e Event, from int) *Event {
	e.StartNs, e.LastNs = ns(from), ns(from+10)
	return &e
}

func TestLinkRejections(t *testing.T) {
	a, b, c := svc("a"), svc("b"), svc("c")
	link := func(tp Topology, x, y *Event, more ...*Event) (string, bool, string) {
		st := NewState(DefaultConfig())
		for _, e := range more {
			st.Evs[e.ID] = &evRec{Event: *e}
		}
		return Link(st, x, y, tp, DefaultConfig())
	}
	tp := calls(a + ">" + b)
	for _, k := range []struct {
		name   string
		x, y   *Event
		more   []*Event
		rule   string
		strong bool
		reason string
	}{
		{name: "çağrılan hata, çağıran yalnız yavaş", x: pick(slowEv("a", 1, 9, 9), 0), y: pick(errEv("b", 0, 1, 9), 0), reason: NoSlowOnly},
		{name: "çağıranda hata da var", x: pick(slowEv("a", 1, 9, 9), 0), y: pick(errEv("b", 0, 1, 9), 0), more: []*Event{pick(errEv("a", 0, 1, 9), 0)}, rule: RuleCall},
		{name: "15 dk", x: pick(errEv("a", 0, 1, 9), 15), y: pick(errEv("b", 0, 1, 9), 0), rule: RuleCall},
		{name: "16 dk", x: pick(errEv("a", 0, 1, 9), 16), y: pick(errEv("b", 0, 1, 9), 0), reason: NoWindow},
		{name: "bağımlılık olayı", x: pick(slowEv("a", 1, 9, 9), 60), y: pick(errEv("b", 0, 1, 9), 0), more: []*Event{pick(depEv("a", b, MDepErr), 60)}, rule: RuleCall, strong: true},
		{name: "hedef başka", x: pick(depEv("a", c, MDepErr), 0), y: pick(errEv("b", 0, 1, 9), 0), reason: NoTarget},
		{name: "ilişki yok", x: pick(errEv("a", 0, 1, 9), 0), y: pick(errEv("c", 0, 1, 9), 0), reason: NoRel},
		{name: "ortak hedef 5 dk", x: pick(depEv("a", db, MDepErr), 0), y: pick(depEv("c", db, MDepErr), 5), rule: RuleShared},
		{name: "ortak hedef 6 dk", x: pick(depEv("a", db, MDepErr), 0), y: pick(depEv("c", db, MDepErr), 6), reason: NoWindow},
		{name: "deploy 30 dk", x: pick(info(a, MDeploy), 0), y: pick(errEv("a", 0, 1, 9), 30), rule: RuleInfo, strong: true},
		{name: "deploy 31 dk", x: pick(info(a, MDeploy), 0), y: pick(errEv("a", 0, 1, 9), 31), reason: NoTime},
	} {
		rule, strong, reason := link(tp, k.x, k.y, k.more...)
		if rule != k.rule || strong != k.strong || reason != k.reason {
			t.Errorf("%s: %q %v %q", k.name, rule, strong, reason)
		}
		rule2, strong2, _ := link(tp, k.y, k.x, k.more...)
		if rule2 != rule || strong2 != strong {
			t.Errorf("%s: sıra sonucu değiştirdi", k.name)
		}
	}
	closed := pick(slowEv("b", 1, 9, 9), 0)
	closed.EndNs = ns(10)
	dep := pick(depEv("a", b, MDepLat), 15)
	rule, _, _ := link(tp, dep, closed)
	eq(t, "5 dk önce kapanmış", rule, RuleCall)
	dep.StartNs = ns(16)
	_, _, why := link(tp, dep, closed)
	eq(t, "6 dk önce kapanmış", why, NoTime)
	_, _, why = link(nil, pick(errEv("a", 0, 1, 9), 0), pick(errEv("b", 0, 1, 9), 0))
	eq(t, "topoloji yok", why, NoTopo)
}

func TestUnresolvedTarget(t *testing.T) {
	var srcs []src
	for i := range 6 {
		e := depEv(fmt.Sprintf("s%d", i), "", MDepErr)
		e.TargetRaw = "pg.internal"
		e.ID = fmt.Sprintf("d%d", i)
		srcs = append(srcs, src{ev: e, to: 30})
	}
	r := start(t, calls(), srcs...).to(0, 15)
	p := r.want(1)[0]
	if kindOf(p.Root.Entity) != "service" || p.Root.Confidence == ConfStrong {
		t.Errorf("çözülemeyen hedefe ortak kök adı verildi: %+v", p.Root)
	}
	if weak, _ := r.st.WeakMembers(); weak != 5 {
		t.Errorf("zayıf üye %d", weak)
	}
	// Hedef sonradan çözülünce aynı olay sürer ve bağ yeniden aranır.
	for i := range r.srcs {
		r.srcs[i].ev.Target, r.srcs[i].ev.TargetRaw = db, ""
	}
	p = r.to(16, 18).want(1, db)[0]
	eq(t, "üye", len(p.Members), 7) // 6 çağıran + ortak hedefin olayı
}

// Zincirin her halkası ölçülmüşse uzunluk arızayı bölmez; yalnız zayıf bağla
// (bağımlılık ölçülmüyor) kökten 3 adım tavanı geçerlidir.
func TestHopLimit(t *testing.T) {
	names := []string{"a", "b", "c", "d", "e", "f", "g"}
	var edges []string
	var weak, srcs []src
	for i, n := range names {
		weak = append(weak, src{ev: errEv(n, 0, 0.1, 100), to: 40, delay: len(names) - i})
		if i > 0 {
			edges = append(edges, svc(names[i-1])+">"+svc(n))
			srcs = append(srcs, src{ev: depEv(names[i-1], svc(n), MDepErr), to: 40, delay: len(names) - i + 1})
		}
	}
	strong := start(t, calls(edges...), append(srcs, weak...)...)
	strong.to(0, 20).want(1, svc("g"))
	eq(t, "bildirim", strong.sent, 1)

	r := start(t, calls(edges...), weak...)
	hops := 0
	r.onTick = func(int) { hops += r.st.Dropped()["hop"] }
	ps := r.to(0, 20).want(2)
	if hops == 0 {
		t.Error("3 adım tavanı rapora yazılmadı")
	}
	for _, p := range ps {
		if len(p.Related) != 1 {
			t.Errorf("%s ilgili bağı taşımıyor", p.ID)
		}
	}
}

// Çağıran kendi hatasıyla bozuk; sonradan çağırdığı servis ya da veritabanı da
// bozuluyor. İki arıza, iki kök: neden sonuçtan sonra gelmez.
func TestCallerBrokenLongBefore(t *testing.T) {
	a, d := svc("a"), svc("d")
	for _, gap := range []int{8, 20} {
		for delay := range 3 { // bağımlılık olayı hedefinkinden önce, birlikte, sonra
			tp := calls(a + ">" + d)
			tp.clean = map[string]bool{a + ">" + d: true} // bağımlılık olayı doğabiliyorsa kenar ölçülüyordur
			r := start(t, tp, src{ev: errEv("a", 0.002, 0.3, 300), to: 70},
				src{ev: errEv("d", 0.002, 0.2, 300), from: gap, to: 60, delay: 1}, src{ev: depEv("a", d, MDepErr), from: gap, to: 60, delay: delay})
			ps := r.to(0, gap+20).want(2, a, d)
			eq(t, "bildirim", r.sent, 2)
			eq(t, "kök değişimi", r.count("root_changed"), 0)
			if !slices.Contains(ps[0].Related, ps[1].ID) {
				t.Errorf("ara %d, gecikme %d: ilgili bağı yok", gap, delay)
			}
		}
	}
	// 5 dakika içinde bozulan çağrılan yine nedendir.
	start(t, calls(a+">"+d), src{ev: errEv("a", 0.002, 0.3, 300), to: 40},
		src{ev: errEv("d", 0.002, 0.2, 300), from: 4, to: 40}, src{ev: depEv("a", d, MDepErr), from: 4, to: 40}).to(0, 20).want(1, d)
	// Kendi olayı olmayan veritabanı 20 dk sonra bozulursa kök çağıran kalır.
	start(t, calls(a+">"+db), src{ev: errEv("a", 0.002, 0.3, 300), to: 70},
		src{ev: depEv("a", db, MDepErr), from: 20, to: 60}).to(0, 40).want(1, a)
}

// Tek çağıranlı veritabanı zayıf kök adayıdır; başka çağıranı varsa ya da çağıranın
// iki ayrı bağımlılığı bozuksa kök çağırandır.
func TestSoleCallerDependency(t *testing.T) {
	a := svc("a")
	srcs := []src{{ev: errEv("a", 0.002, 0.6, 100), to: 40}, {ev: depEv("a", db, MDepErr), to: 40}}
	p := start(t, calls(a+">"+db), srcs...).to(0, 20).want(1, db)[0]
	eq(t, "güven", p.Root.Confidence, ConfWeak)
	eq(t, "gerekçe", p.Root.Reason, "Tek çağıranının bozulan veritabanı pg@orders")
	eq(t, "başlık", p.Title, "Veritabanı pg@orders hata veriyor, 1 servis etkileniyor")

	tp := calls(a + ">" + db)
	tp.callers[db] = 4
	start(t, tp, srcs...).to(0, 20).want(1, a)
	delete(tp.callers, db) // çağıran sayısı bilinmiyor
	start(t, tp, srcs...).to(0, 20).want(1, a)
	start(t, calls(a+">"+db, a+">queue:q"), append(srcs, src{ev: depEv("a", "queue:q", MDepErr), to: 40})...).to(0, 20).want(1, a)
}

// İki veritabanı aynı anda bozuk, iki ortak çağıran: olayların geliş sırası ne
// olursa olsun iki Problem, iki kök, iki bildirim.
func TestTwoSharedTargetsStayApart(t *testing.T) {
	x, y := "db:pg@x", "db:pg@y"
	var edges []string
	var base []src
	for i := range 10 {
		n := fmt.Sprintf("c%02d", i)
		base = append(base, src{ev: errEv(n, 0.002, 0.6, 60), to: 40})
		for _, d := range []string{x, y} {
			if (d == x && i < 6) || (d == y && i >= 4) {
				edges = append(edges, svc(n)+">"+d)
				base = append(base, src{ev: depEv(n, d, MDepErr), to: 40})
			}
		}
	}
	rnd := rand.New(rand.NewSource(104))
	for k := range 300 {
		srcs := slices.Clone(base)
		for i := range srcs {
			srcs[i].delay = rnd.Intn(3)
		}
		r := start(t, calls(edges...), srcs...).to(0, 25)
		ps := r.live()
		if len(ps) != 2 || ps[0].Root.Entity == ps[1].Root.Entity || kindOf(ps[0].Root.Entity) != "db" || kindOf(ps[1].Root.Entity) != "db" {
			for _, p := range ps {
				t.Logf("%s kök %+v üye %d", p.ID, p.Root, len(p.Members))
			}
			t.Fatalf("sıra %d: %d Problem", k, len(ps))
		}
		if r.sent > 3 { // 2 dk geç gelen kanıtta tek çağıran önce bildirilmiş olabilir
			t.Errorf("sıra %d: %d bildirim", k, r.sent)
		}
	}
}

func TestAgedSameClass(t *testing.T) {
	e := slowEv("a", 100, 900, 60)
	p90 := ev(svc("a"), MP90, ClsSlow)
	r := start(t, calls(), src{ev: e, to: 300}, src{ev: p90, from: 120, to: 300}).to(0, 130)
	eq(t, "aynı sınıf üye kalır", len(r.want(1)[0].Members), 2)
	r = start(t, calls(), src{ev: e, to: 300}, src{ev: errEv("a", 0, 0.1, 100), from: 120, to: 300}).to(0, 130)
	r.want(2)
}

func TestRootCauseEvidence(t *testing.T) {
	a, b := svc("a"), svc("b")
	slow := pick(slowEv("a", 100, 900, 60), 0)
	root := func(tp Topology, evs ...*Event) Root { return RootCause(&Problem{}, evs, tp) }

	gc := pick(ev(a, MGC, ClsResource), -10)
	eq(t, "GC neden", root(calls(), slow, gc).Rule, KResource)
	eq(t, "bağımlılık bozukken GC sonuç", root(calls(), slow, gc, pick(depEv("a", b, MDepLat), 0)).Rule, KDeep)
	eq(t, "31 dk önceki GC", root(calls(), slow, pick(ev(a, MGC, ClsResource), -31)).Rule, KDeep)
	chronic := *gc
	chronic.Chronic = true
	eq(t, "kronik GC", root(calls(), slow, &chronic).Rule, KDeep)
	eq(t, "bağımlılık bozukken deploy", root(calls(), slow, pick(info(a, MDeploy), -5), pick(depEv("a", b, MDepLat), 0)).Rule, KDeep)

	// Yükü getiren çağıran: iki serviste yük artışı + çağrılanda kaynak darlığı.
	up := func(id string) *Event {
		e := info(id, MLoad)
		e.Base, e.Observed = 100, 1000
		return pick(e, -3)
	}
	r := root(calls(b+">"+a), slow, pick(ev(a, MThrottle, ClsResource), -1), up(a), up(b))
	eq(t, "yükü getiren", r.Entity, b)

	// Eşit derinlikte iki kök, belirgin sıra yok: belirsiz.
	r = root(calls(), slow, pick(slowEv("b", 100, 900, 60), 2))
	eq(t, "belirsiz", r.Confidence, ConfUnclear)
	eq(t, "ilk bozulan", r.Entity, a)
	r = root(calls(), slow, pick(slowEv("b", 100, 900, 60), 5))
	eq(t, "K-İLK", r.Rule, KFirst)

	// DB arızasından düşen iş yükü kök olmaz.
	wl := ev("wl:c/n/deployment/a", MWorkloadDown, ClsUnavail)
	wl.Service = "a"
	eq(t, "bağımlılıktan düşen iş yükü", root(calls(a+">"+b), slow, pick(depEv("a", b, MDepErr), 0), pick(errEv("b", 0, 1, 9), 0), pick(wl, 1)).Entity, b)
}

// Hedefin yalnız açan kaynak olayı görülmüşken (hata oranı henüz ateşlememiş)
// kök, onu çağıran değil hedeftir. Yoksa ağ geçidinin iki ayrı arızası birleşir.
func TestRootTargetWithOnlyResourceEvent(t *testing.T) {
	x, y, g := svc("x"), svc("y"), svc("gw")
	disk := ev(y, MDisk, ClsResource)
	disk.Opens = true
	tp := calls(g+">"+x, g+">"+y)
	eq(t, "kök", RootCause(&Problem{}, []*Event{pick(disk, 6), pick(depEv("gw", y, MDepErr), 6)}, tp).Entity, y)

	r := start(t, tp,
		src{ev: errEv("x", 0.002, 0.1, 200), to: 40}, src{ev: depEv("gw", x, MDepErr), to: 40},
		src{ev: errEv("gw", 0.002, 0.1, 400), to: 40},
		src{ev: disk, from: 4, to: 40},
		src{ev: errEv("y", 0.002, 0.1, 200), from: 6, to: 40}, src{ev: depEv("gw", y, MDepErr), from: 6, to: 40}).to(0, 25)
	ps := r.want(2, x, y)
	if !slices.Contains(ps[0].Affected, g) && !slices.Contains(ps[1].Affected, g) {
		t.Error("ağ geçidi hiçbirinde etkilenen değil")
	}
}

func TestTitleDerivedServiceAndEndpoint(t *testing.T) {
	e := errEv("a", 0.002, 0.1, 100)
	e.Entity, e.Kind, e.Service = "endpoint:a/islem", "endpoint", "a"
	p := &Problem{Root: Root{Entity: svc("a")}}
	eq(t, "endpoint", Title(p, []*Event{pick(e, 0)}), "a servisinde /islem hata oranı %0,2'den %10'a çıktı")
	d := ev(svc("a"), MDepErr, ClsError)
	eq(t, "türeyen", Title(p, []*Event{pick(d, 0)}), "a çağrıları hata veriyor")
}

// TestRandomInvariants — rastgele olay akışı: çökme yok, her olayın tek sahibi
// var, sayılar tutarlı, biten Problem yeniden işlem üretmez.
func TestRandomInvariants(t *testing.T) {
	cfg := DefaultConfig()
	for seed := range int64(12) {
		rnd := rand.New(rand.NewSource(seed))
		var edges []string
		for i := range 12 {
			edges = append(edges, fmt.Sprintf("%s>%s", svc(fmt.Sprintf("s%d", i)), svc(fmt.Sprintf("s%d", rnd.Intn(12)))))
		}
		tp := calls(edges...)
		var srcs []src
		for range 60 {
			n := fmt.Sprintf("s%d", rnd.Intn(12))
			var e Event
			switch rnd.Intn(5) {
			case 0:
				e = errEv(n, 0.002, rnd.Float64(), 100)
			case 1:
				e = slowEv(n, 100, 900, 100)
			case 2:
				e = depEv(n, svc(fmt.Sprintf("s%d", rnd.Intn(12))), MDepErr)
			case 3:
				e = ev(svc(n), MGC, ClsResource)
			default:
				e = info(svc(n), MDeploy)
			}
			from := rnd.Intn(400)
			srcs = append(srcs, src{ev: e, from: from, to: from + rnd.Intn(150), counter: rnd.Intn(8) == 0})
		}
		done := map[string]bool{}
		r := start(t, tp, srcs...)
		r.blind = func(m int) []Scope {
			if m%97 < 6 {
				return []Scope{{"vm", ""}}
			}
			return nil
		}
		for m := range 700 {
			for _, op := range r.tick(m) {
				if done[op.ProblemID] {
					t.Fatalf("tohum %d dk %d: biten Problem işlem üretti %+v", seed, m, op)
				}
				if op.Kind == "closed" || op.Kind == "transient" || op.Kind == "merged" {
					done[op.ProblemID] = true
				}
			}
			owned := map[string]string{}
			for _, p := range r.st.Probs {
				if !p.active() {
					continue
				}
				for _, id := range p.Members {
					rec := r.st.Evs[id]
					if rec == nil || rec.Owner != p.ID || owned[id] != "" {
						t.Fatalf("tohum %d dk %d: %s üyeliği tutarsız", seed, m, id)
					}
					owned[id] = p.ID
				}
				if slices.Contains(p.Related, p.ID) {
					t.Fatalf("Problem kendisiyle ilgili: %s", p.ID)
				}
				for _, id := range p.Related {
					if q := r.st.Probs[id]; q != nil && q.Status == "merged" {
						t.Fatalf("tohum %d dk %d: birleşen Problem ilgili kalmış", seed, m)
					}
				}
			}
			for id, rec := range r.st.Evs {
				if p := r.st.Probs[rec.Owner]; p != nil && p.active() && owned[id] != p.ID {
					t.Fatalf("tohum %d dk %d: %s sahibi listelemiyor", seed, m, id)
				}
				if rec.Owner == "" && rec.EndNs == 0 && opens(&rec.Event) {
					t.Fatalf("tohum %d dk %d: açan olay sahipsiz %s", seed, m, id)
				}
			}
		}
		if len(Restore(r.st.Index(), nil, tp, cfg, at(700)).Problems()) != len(r.st.Index()) {
			t.Fatal("devir Problem kaybetti")
		}
	}
}

// Özel kuralın başlığında iç kural kimliği değil adı görünür.
func TestCustomRuleTitleUsesName(t *testing.T) {
	for _, c := range []struct{ entity, kind, want string }{
		{"svc:kredi", "service", "kredi servisinde Kuyruk doldu"},
		{"fleet:cf153153ef9c6f47", "fleet", "Kuyruk doldu"},
	} {
		got := sentence(&Event{Entity: c.entity, Kind: c.kind, Measure: "rule:cf153153ef9c6f47", Class: ClsCustom, Label: "Kuyruk doldu"})
		if got != c.want {
			t.Errorf("%s: %q, beklenen %q", c.entity, got, c.want)
		}
	}
}
