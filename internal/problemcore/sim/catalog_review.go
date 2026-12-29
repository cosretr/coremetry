package sim

import (
	"fmt"
	"time"
)

// Bağımsız incelemenin senaryoları (§7.1, 103 ve sonrası). Numaralar inceleme
// raporundaki numaralardır. Hepsi altı dakika kaymasıyla koşar.
func reviewRows(p func(id int, variant, name string, minutes int, short bool, e Expect, build func(*bld)) *row) {
	noise := func(id int, variant, name string, minutes int, build func(*bld)) {
		p(id, variant, name, minutes, shortFx, quiet(0), build)
	}
	two := func(a, b string) Expect { return svcTimes(exp(2, a+"|"+b, "", "")) }

	pulse := func(bad, good float64) func(*bld) {
		return func(b *bld) {
			s := b.svc("kesik", 600, .002, 100)
			for at := 0.0; at < 60; at += bad + good {
				b.fail(s, t0+at, bad, .6)
			}
			b.incident("svc:kesik", t0, 60)
		}
	}
	// Karar art arda iki pencere (10 dk) ister: tespit sınırı uzun kanıtlı sınıftandır.
	pair := svcTimes(exp(1, "svc:kesik", "", ""))
	pair.DetectMaxMin = 16
	p(103, "", "2 dk %60 hata, 3 dk sağlam, 60 dk boyunca", 125, shortFx, pair, pulse(2, 3))
	p(103, "b", "5 dk bozuk, 7 dk sağlam, 60 dk boyunca", 125, shortFx, svcTimes(exp(1, "svc:kesik", "", "")), pulse(5, 7))

	twoDB := func(shared int, gap float64) func(*bld) {
		return func(b *bld) {
			x, y := b.db("x"), b.db("y")
			first := map[string]float64{x: t0, y: t0 + gap}
			const n = 10
			for i := range n {
				name := fmt.Sprintf("c%02d", i)
				var to []string
				if i < n/2+shared/2 {
					to = append(to, x)
				}
				if i >= n/2-(shared+1)/2 {
					to = append(to, y)
				}
				s := b.svc(name, 60, .002, 120)
				b.fail(s, first[to[0]], t0+30-first[to[0]], .6)
				for _, d := range to {
					b.fail(b.dep("svc:"+name, d, 60, .002, 20), first[d], t0+30-first[d], .6)
				}
			}
			b.incident(x, t0, 30)
			b.incident(y, t0+gap, 30-gap)
		}
	}
	p(104, "", "iki DB aynı anda çöktü, iki ortak çağıran", 95, shortFx, two("db:x", "db:y"), twoDB(2, 0))
	p(150, "", "iki DB aynı anda çöktü, bir ortak çağıran", 95, shortFx, two("db:x", "db:y"), twoDB(1, 0))
	p(151, "", "iki DB 3 dk arayla çöktü, iki ortak çağıran", 95, shortFx, two("db:x", "db:y"), twoDB(2, 3))

	later := func(gap float64) func(*bld) {
		return func(b *bld) {
			b.fail(b.svc("a", 300, .002, 120), t0, gap+30, .3)
			b.fail(b.svc("d", 300, .002, 80), t0+gap, 30, .2)
			b.fail(b.dep("svc:a", "svc:d", 200, .002, 200), t0+gap, 30, .2)
			b.incident("svc:a", t0, gap+30)
			b.incident("svc:d", t0+gap, 30)
		}
	}
	p(106, "", "A kendi hatasıyla bozuk; çağırdığı D 20 dk sonra ayrıca bozuluyor", 115, shortFx, two("svc:a", "svc:d"), later(20))
	p(152, "", "106, arada 8 dk", 105, shortFx, two("svc:a", "svc:d"), later(8))

	p(111, "", "11, servis hataları node ile aynı anda", 115, shortFx, wlTimes(exp(1, "node:cluster-a/n1", "", "")), func(b *bld) {
		n1, n2 := b.node("n1"), b.node("n2")
		b.fact(FactNodeNotReady, n1, "", t0, 40)
		for i := range 6 {
			name := fmt.Sprintf("servis-%02d", i)
			b.fail(b.svc(name, 200, .002, 100), t0, 40, .25)
			b.workload(clusterA, name, map[string]int{n1: 2, n2: 2})
		}
		b.incident(n1, t0, 40)
	})
	p(118, "", "host durdu, üstünde iki DB", 115, shortFx, wlTimes(exp(1, "host:db-01", "", "P1")), func(b *bld) {
		b.plain("host:db-01", "host", "", "", SourceVM)
		b.fact(FactHostService, "host:db-01", "veritabani-servisi", t0, 40)
		for _, d := range []string{"x", "y"} {
			id := b.db(d)
			b.w.topo.parents[id] = []string{"host:db-01"}
			for i := range 3 {
				b.caller(fmt.Sprintf("%s-cagiran-%d", d, i), id, 100, t0, 40, 1, .6)
			}
		}
		b.incident("host:db-01", t0, 40)
	})

	p(120, "", "tek çağıranlı DB çöktü", 95, shortFx, svcTimes(exp(1, "db:ozel", "weak", "")), func(b *bld) {
		b.caller("a", b.db("ozel"), 100, t0, 30, 1, .6)
		b.incident("db:ozel", t0, 30)
	})
	p(148, "", "tek çağıranlı DB yavaşladı", 95, shortFx, svcTimes(exp(1, "db:ozel", "weak", "")), func(b *bld) {
		id := b.db("ozel")
		b.slow(b.svc("a", 100, .002, 120), t0, 30, 5)
		b.slow(b.dep("svc:a", id, 100, .002, 20), t0, 30, 40)
		b.incident(id, t0, 30)
	})
	tier := func(n int) func(*bld) {
		return func(b *bld) {
			id := b.db("ortak")
			b.fail(b.svc("onyuz", 600, .002, 150), t0, 30, .3)
			for i := range n {
				name := fmt.Sprintf("orta-%d", i)
				b.caller(name, id, 100, t0, 30, 1, .6)
				b.fail(b.dep("svc:onyuz", "svc:"+name, 100, .002, 200), t0, 30, .6)
			}
			b.incident(id, t0, 30)
		}
	}
	p(145, "", "ön yüz → 6 orta servis → DB", 95, shortFx, svcTimes(exp(1, "db:ortak", "", "")), tier(6))
	p(145, "b", "ön yüz → 2 orta servis → DB", 95, shortFx, svcTimes(exp(1, "db:ortak", "", "")), tier(2))
	p(145, "c", "ön yüz → 1 orta servis → DB", 95, shortFx, svcTimes(exp(1, "db:ortak", "weak", "")), tier(1))

	for _, n := range []int{5, 6, 9} {
		p(146, fmt.Sprintf("-%d", n), fmt.Sprintf("%d halkalı zincir, en alttaki bozuk", n), 95, shortFx, svcTimes(exp(1, "svc:s0", "", "")), func(b *bld) {
			for i := range n {
				b.fail(b.svc(fmt.Sprintf("s%d", i), 300, .002, 100), t0, 30, .3)
				if i > 0 {
					b.fail(b.dep(fmt.Sprintf("svc:s%d", i), fmt.Sprintf("svc:s%d", i-1), 300, .002, 200), t0, 30, .3)
				}
			}
			b.incident("svc:s0", t0, 30)
		})
	}

	wave := func(capacity float64, knots ...knot) func(*bld) {
		return func(b *bld) {
			b.startAt(defaultStart.Add(16 * time.Hour))
			b.svc("stok", 200, .002, 80)
			b.queue("stok", "hareket", 200, true, knots...).capacity = capacity
		}
	}
	noise(130, "", "lag dalgası: tepede 2 dk düzlük, 8 dk'da eriyor", 90,
		wave(5000, knot{t0, 200}, knot{t0 + 4, 30000}, knot{t0 + 6, 30000}, knot{t0 + 14, 200}))
	noise(130, "b", "iki tepeli lag dalgası, 8 dk'da eriyor", 90,
		wave(5000, knot{t0, 200}, knot{t0 + 3, 20000}, knot{t0 + 5, 12000}, knot{t0 + 9, 22000}, knot{t0 + 17, 200}))

	noise(131, "", "3 dk %5 hata, sonra normal", 75, func(b *bld) {
		b.fail(b.svc("profil", 200, .002, 100), t0, 3, .05)
	})
	noise(133, "", "10 serviste sırayla 90 sn %10 hata", 90, func(b *bld) {
		id := b.db("ortak")
		for i := range 10 {
			b.caller(fmt.Sprintf("servis-%02d", i), id, 200, t0+1.5*float64(i), 1.5, .1, .1)
		}
	})
	p(134, "", "oynak seride (sigma 0,5, taban %2) gerçek arıza: %15 hata", 95, shortFx, svcTimes(exp(1, "svc:oynak", "", "")), func(b *bld) {
		s := b.svc("oynak", 500, .02, 100)
		s.jitter, s.baseBias = .5, -.2
		b.fail(s, t0, 30, .15)
		b.incident("svc:oynak", t0, 30)
	})
	// Dakikadan dakikaya oynayan sağlıklı hata oranı; taban ayrıca %20 düşük
	// kestirilmiş. Oynaklık değerleri seçimdir, prod'da ölçülmedi.
	for _, sigma := range []float64{.3, .5, .8} {
		for _, load := range []float64{200, 500} {
			row := p(47, fmt.Sprintf("-oynak-%g-%g", sigma, load), fmt.Sprintf("oynak hata oranı: sigma %g, %g istek/dk, taban %%2, 7 gün", sigma, load), 7*1440, false, quiet(0), func(b *bld) {
				s := b.svc("oynak", load, .02, 100)
				s.flat, s.jitter, s.baseBias = true, sigma, -.2
			})
			row.OffsetsSec = []int{0}
		}
	}
}
