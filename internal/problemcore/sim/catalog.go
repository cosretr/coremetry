package sim

import (
	"fmt"
	"math"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// Beklenti okuma kuralları:
//
//   - Problems, durumu open ya da closed olan Problem sayısıdır.
//   - Notifications yalnız açılış bildirimidir; öncelik artışı ayrıca sayılır.
//   - Root "a|b": ayrı Problemlerin kökleri; "*" = belge ad vermiyor. Tek ad
//     bütün Problemler içindir. "" = sınanmaz.
//   - RootConfidence, Priority "" ve süre 0 = belge değer vermiyor, sınanmaz.
//     Priority çok Problemde en ağır olanındır.
//   - Süreler Incident.DetectFrom ve Incident.End'den, en kötü arıza için.

// §7.2 satırları: hata/yavaşlama/hız ölçülü lag; iş yükü/node/hızsız lag; OOM.
func svcTimes(e Expect) Expect { e.DetectMaxMin, e.CloseMaxMin = 10, 20; return e }
func wlTimes(e Expect) Expect  { e.DetectMaxMin, e.CloseMaxMin = 16, 25; return e }
func oomTimes(e Expect) Expect { e.DetectMaxMin, e.CloseMaxMin = 6, 45; return e }

func exp(n int, root, conf, prio string) Expect {
	return Expect{Problems: n, Notifications: n, Root: root, RootConfidence: conf, Priority: prio}
}

func quiet(n int) Expect { e := exp(n, "", "", ""); e.Notifications = 0; return e }

type row struct {
	Scenario
	build func(*bld)
}

// Dakika kaymaları: 20 dakikadan kısa arızalı senaryolar altısında da koşar.
func shifts() []int { return []int{0, 10, 20, 30, 45, 59} }

const shortFx = true

func add(rows *[]row, id int, variant, name string, minutes int, short bool, e Expect, build func(*bld)) *row {
	s := Scenario{ID: id, Variant: variant, Name: name, Minutes: minutes, OffsetsSec: []int{0}, Expect: e}
	s.Seed = int64(id)*1000 + int64(len(*rows))
	s.Noise = e.Problems == 0
	if short {
		s.OffsetsSec = shifts()
	}
	*rows = append(*rows, row{s, build})
	return &(*rows)[len(*rows)-1]
}

// Catalog — §7.1'in bütün satır ve varyantları, numara sırasıyla.
func Catalog() []Scenario {
	rows := catalogRows()
	out := make([]Scenario, len(rows))
	for i, r := range rows {
		out[i] = r.Scenario
	}
	return out
}

// QuietFleet — §7.2'nin arızasız 7 günlük 1300 servislik koşusu. Kataloga
// girmez: eşiği 0 değil, günde en çok 2 Problemdir.
func QuietFleet() Scenario {
	return Scenario{ID: quietFleetID, Name: "arızasız 7 gün, 1300 servis", Seed: 90001, Minutes: 7 * 1440, OffsetsSec: []int{0}, Noise: true}
}

const quietFleetID = 90

func builderOf(id int, variant string) func(*bld) {
	if id == quietFleetID && variant == "" {
		return func(b *bld) { fleet(b, 1300, 0, false) }
	}
	for _, r := range append(catalogRows(), examRows()...) {
		if r.ID == id && r.Variant == variant {
			return r.build
		}
	}
	return nil
}

const t0 = 30.0 // arızanın olağan başlangıç dakikası

func catalogRows() []row {
	var rs []row
	p := func(id int, variant, name string, minutes int, short bool, e Expect, build func(*bld)) *row {
		return add(&rs, id, variant, name, minutes, short, e, build)
	}

	p(1, "", "tek endpoint p90 3 kat", 90, false, svcTimes(exp(1, "svc:siparis", "", "P2")), func(b *bld) {
		// p90 ÷ medyan = 3; isteklerin %20'si 9 kat yavaşlarsa p90 3 katına çıkar.
		const sigma, slowMult = 0.857, 9
		s := b.svc("siparis", 600, .002, 266)
		s.sigma = sigma
		for i := range 10 {
			ep := b.endpoint("siparis", route(i), 60, .002, 266, sigma)
			if i == 3 {
				b.fx(ep, fxSlow, t0, 20, slowMult, .2)
				b.fx(s, fxSlow, t0, 20, slowMult, .02)
			}
		}
		b.incident("svc:siparis", t0, 20)
	})
	p(2, "", "servis geneli hata %0,2 → %8", 95, false, svcTimes(exp(1, "svc:siparis", "", "P1")), func(b *bld) {
		b.fail(b.svc("siparis", 1000, .002, 120), t0, 30, .08)
		b.incident("svc:siparis", t0, 30)
	})
	p(2, "b", "50 istek/dk'da %100 hata", 95, false, svcTimes(exp(1, "svc:siparis", "", "P1")), func(b *bld) {
		b.fail(b.svc("siparis", 50, .002, 120), t0, 30, 1)
		b.incident("svc:siparis", t0, 30)
	})

	db := svcTimes(exp(1, "db:ortak", "", "P1"))
	p(3, "", "DB p95 20 → 800 ms, 8 çağıran", 95, false, db, func(b *bld) { slowDB(b) })
	p(3, "b", "3 + bir çağıranın havuzu 2 dk sonra %90", 95, false, db, func(b *bld) {
		slowDB(b)
		b.fact(FactResource, "svc:cagiran-02", ResPool, t0+2, 28)
	})
	p(3, "c", "3 + bir çağıranda 3 gündür CPU kısma", 95, false, db, func(b *bld) {
		slowDB(b)
		b.fact(FactResource, "svc:cagiran-02", ResThrottle, -3*1440, 3*1440+95)
	})
	p(4, "", "DB çöktü, 50 çağıran kademeli", 95, false, db, func(b *bld) {
		downDB(b, 50, func(i int) (float64, bool) { // 3, 20, 50 çağıran
			switch {
			case i < 3:
				return 0, true
			case i < 20:
				return 1, true
			}
			return 2, true
		})
	})
	p(4, "b", "20 çağıranlı DB'de 4 çağıran bozuk", 95, false, svcTimes(exp(1, "db:ortak", "weak", "")), func(b *bld) {
		downDB(b, 20, func(i int) (float64, bool) { return float64(i) / 2, i < 4 })
	})
	p(5, "", "3 + bir çağıranda 20 dk önce ilgisiz deploy", 95, false, db, func(b *bld) {
		slowDB(b)
		b.fact(FactDeploy, "svc:cagiran-03", "surum-2", t0-20, 0)
	})

	p(6, "", "kötü deploy, 3 dk sonra hata %5", 95, false, svcTimes(exp(1, "svc:odeme", "", "P2")), func(b *bld) {
		b.fact(FactDeploy, "svc:odeme", "surum-2", t0-3, 0)
		b.fail(b.svc("odeme", 600, .002, 120), t0, 30, .05)
		b.incident("svc:odeme", t0, 30)
	})
	p(7, "", "çağrılana kötü deploy, 3 çağıran", 95, false, svcTimes(exp(1, "svc:odeme", "", "")), func(b *bld) {
		b.fact(FactDeploy, "svc:odeme", "surum-2", t0-3, 0)
		b.fail(b.svc("odeme", 600, .002, 80), t0, 30, .2)
		for i := range 3 {
			b.caller(fmt.Sprintf("cagiran-%02d", i), "svc:odeme", 200, t0, 30, .2, .15)
		}
		b.incident("svc:odeme", t0, 30)
	})
	p(8, "", "lag 200 → 50.000, 30 dk", 100, false, svcTimes(exp(1, "queue:stok/hareket", "", "P2")), func(b *bld) {
		b.svc("stok", 200, .002, 80)
		b.queue("stok", "hareket", 200, true, knot{t0, 200}, knot{t0 + 1, 50000}, knot{t0 + 28, 50000}, knot{t0 + 30, 200})
		b.incident("queue:stok/hareket", t0, 30)
	})
	p(9, "", "dış API zaman aşımı, giriş 200", 95, false, svcTimes(exp(1, "ext:api.ornek.test", "", "")), func(b *bld) {
		b.svc("kargo", 200, .002, 150)
		b.plain("ext:api.ornek.test", "ext", "", "", SourceVM)
		e := b.dep("svc:kargo", "ext:api.ornek.test", 100, .002, 200)
		b.fail(e, t0, 30, .6)
		b.slow(e, t0, 30, 40)
		b.incident("ext:api.ornek.test", t0, 30)
	})
	p(10, "", "8 pod'dan biri %100 hata", 95, false, svcTimes(exp(1, "pod:sepet-3", "", "")), func(b *bld) {
		s := b.svc("sepet", 800, .002, 120)
		n1, n2 := b.node("n1"), b.node("n2")
		wl := b.workload(clusterA, "sepet", map[string]int{n1: 4, n2: 4})
		for i := range 8 {
			id := fmt.Sprintf("pod:sepet-%d", i)
			n := b.add(Entity{ID: id, Kind: "pod", Cluster: clusterA, Service: "sepet"}, SourceVM)
			n.flow = b.flow(100, .002, 120, .5)
			b.w.topo.parents[id] = []string{wl, []string{n1, n2}[i%2]}
			if i == 3 {
				b.fail(n.flow, t0, 30, 1)
			}
		}
		b.fx(s, fxErr, t0, 30, 1, 1.0/8)
		b.incident("pod:sepet-3", t0, 30)
	})
	p(11, "", "node hazır değil, 6 servisin pod'u üstünde", 115, false, wlTimes(exp(1, "node:cluster-a/n1", "", "")), func(b *bld) {
		n1, n2 := b.node("n1"), b.node("n2")
		b.fact(FactNodeNotReady, n1, "", t0, 40)
		for i := range 6 {
			name := fmt.Sprintf("servis-%02d", i)
			// Pod'lar 5 dk sonra tahliye edilir (k8s varsayılanı); hata o zaman başlar.
			b.fail(b.svc(name, 200, .002, 100), t0+5, 35, .25)
			b.workload(clusterA, name, map[string]int{n1: 2, n2: 2})
		}
		b.incident(n1, t0, 40)
	})
	p(12, "", "30 dk'da 4 OOM + hata", 130, false, oomTimes(exp(1, "workload:cluster-a/rapor", "", "")), func(b *bld) {
		s := b.svc("rapor", 300, .002, 150)
		wl := b.workload(clusterA, "rapor", map[string]int{b.node("n1"): 2, b.node("n2"): 2})
		for i := range 4 {
			b.fact(FactOOM, wl, fmt.Sprintf("rapor-%d", i%2), t0+8*float64(i), 1)
		}
		b.fail(s, t0, 26, .1)
		b.incident(wl, t0, 26)
		b.w.incidents[0].DetectFrom = t0 + 16 + b.off // 3. kill
	})
	p(13, "", "12 dk hazır pod yok", 90, shortFx, wlTimes(exp(1, "workload:cluster-a/fatura", "", "P1")), func(b *bld) {
		s := b.svc("fatura", 300, .002, 100)
		wl := b.workload(clusterA, "fatura", map[string]int{b.node("n1"): 2})
		b.fact(FactWorkloadDown, wl, "", t0, 12)
		b.load(s, t0, 12, 0)
		b.incident(wl, t0, 12)
	})
	p(14, "", "iki cluster'dan birinde servis bozuk", 95, false, svcTimes(exp(1, "svc:arama@cluster-b", "", "")), func(b *bld) {
		b.svcIn(clusterA, "svc:arama@cluster-a", "arama", "", 400, .002, 100)
		b.fail(b.svcIn(clusterB, "svc:arama@cluster-b", "arama", "", 400, .002, 100), t0, 30, .2)
		b.incident("svc:arama@cluster-b", t0, 30)
	})
	p(15, "", "host servisi durdu + IIS havuzu çöküyor", 115, false, wlTimes(exp(1, "host:win-01", "", "P1")), func(b *bld) {
		b.plain("host:win-01", "host", "", "", SourceVM)
		b.fact(FactHostService, "host:win-01", "aktarim-servisi", t0, 40)
		for i := range 8 { // 15 dk'da 3 çökme
			b.fact(FactCrash, "host:win-01", "uygulama-havuzu", t0+5*float64(i), 1)
		}
		b.incident("host:win-01", t0, 40)
	})
	p(16, "", "GC payı %30 + servis yavaş", 95, false, svcTimes(exp(1, "svc:katalog", "", "")), func(b *bld) {
		b.fact(FactResource, "svc:katalog", ResGC, t0-2, 32)
		b.slow(b.svc("katalog", 300, .002, 150), t0, 30, 2.5)
		b.incident("svc:katalog", t0, 30)
	})

	p(17, "", "zincir A → B → C, C bozuk", 95, false, svcTimes(exp(1, "svc:c", "", "")), func(b *bld) { chain(b, true, "a") })
	p(17, "b", "A1, A2, A3 → B → C", 95, false, svcTimes(exp(1, "svc:c", "", "")), func(b *bld) { chain(b, true, "a1", "a2", "a3") })
	p(17, "c", "zincir, bağımlılık ölçülmüyor", 95, false, svcTimes(exp(1, "svc:c", "weak", "")), func(b *bld) { chain(b, false, "a") })
	p(18, "", "aynı anda iki ilgisiz arıza", 95, false, svcTimes(exp(2, "svc:iade|svc:kupon", "", "")), func(b *bld) {
		b.fail(b.svc("iade", 300, .002, 100), t0, 30, .2)
		b.slow(b.svc("kupon", 300, .002, 150), t0, 30, 2.5)
		b.incident("svc:iade", t0, 30)
		b.incident("svc:kupon", t0, 30)
	})
	p(18, "b", "iki arıza, ortak ağ geçidi", 100, false, svcTimes(exp(2, "svc:iade|svc:kupon", "", "")), func(b *bld) {
		b.fail(b.svc("iade", 300, .002, 100), t0, 36, .2)
		b.fact(FactDeploy, "svc:iade", "surum-2", t0, 0)
		b.fail(b.svc("kupon", 300, .002, 100), t0+6, 30, .2)
		b.fact(FactResource, "svc:kupon", ResDisk, t0+6, 30)
		b.fail(b.svc("gecit", 600, .002, 120), t0, 36, .1)
		b.fail(b.dep("svc:gecit", "svc:iade", 300, .002, 200), t0, 36, .2)
		b.fail(b.dep("svc:gecit", "svc:kupon", 300, .002, 200), t0+6, 30, .2)
		b.incident("svc:iade", t0, 36)
		b.incident("svc:kupon", t0+6, 30)
	})
	p(19, "", "iki arıza, kenar var, hedef ölçülüyor ve temiz", 95, false, svcTimes(exp(2, "svc:a|svc:b", "", "")), func(b *bld) {
		b.fail(b.svc("b", 300, .002, 100), t0, 30, .2)
		b.fail(b.svc("a", 300, .002, 100), t0+2, 28, .2)
		b.dep("svc:a", "svc:b", 200, .002, 200)
		b.incident("svc:b", t0, 30)
		b.incident("svc:a", t0+2, 28)
	})

	// Dönüş saatleri belgede motor saatiyle: olay "10:00'da kapandı" = arıza
	// sonu + 7 dk (5 temiz + 2 pay); "10:12'de döndü" = yeni başlangıç + 5 dk
	// (3 ihlal + 2 pay). Yani dönüş = arıza sonu + 14 (20b) ve + 10 (20c).
	again := func(gap, dur2 float64, faults int) func(*bld) {
		return func(b *bld) {
			s := b.svc("teklif", 200, .002, 100)
			b.fail(s, t0, 20, .08)
			b.fail(s, t0+20+gap, dur2, .08)
			if faults == 1 { // tek Problem: arıza ikinci dalganın sonunda biter
				b.incident("svc:teklif", t0, 20+gap+dur2)
				return
			}
			b.incident("svc:teklif", t0, 20)
			b.incident("svc:teklif", t0+20+gap, dur2)
		}
	}
	p(20, "", "20 dk arıza, 2 saat sonra aynısı", 235, false, svcTimes(exp(2, "svc:teklif", "", "P2")), again(120, 20, 2))
	p(20, "b", "olay kapandıktan 12 dk sonra döndü", 130, shortFx, svcTimes(exp(2, "svc:teklif", "", "P2")), again(14, 20, 2))
	p(20, "c", "olay kapandıktan 8 dk sonra döndü", 130, shortFx, svcTimes(exp(1, "svc:teklif", "", "P2")), again(10, 20, 1))

	p(21, "", "geç gelen olay kökü aynı iki Problemi bağlıyor", 105, false, svcTimes(exp(1, "db:ortak", "", "")), func(b *bld) {
		// 8 çağıranda 2 bozuk = %25 ve başlangıç farkı 7 dk: B-ORTAK'ın iki
		// kademesi de sağlanmaz. Üçüncüsü (+8 dk) payı %37,5'e çıkarır.
		at := []float64{0, 7, 8}
		downDB(b, 8, func(i int) (float64, bool) {
			if i < len(at) {
				return at[i], true
			}
			return 0, false
		})
	})
	p(22, "", "batch serviste yük 10 kat ve hata %0 → %6", 95, false, svcTimes(exp(1, "svc:gece-batch", "", "")), func(b *bld) {
		s := b.svcIn(clusterA, "svc:gece-batch", "gece-batch", ProfileBatch, 60, 0, 200)
		b.load(s, t0, 30, 10)
		b.fail(s, t0, 30, .06)
		b.incident("svc:gece-batch", t0, 30)
	})
	often := svcTimes(exp(1, "svc:puan", "", ""))
	often.Notifications = 0
	p(23, "", "her gün 5 kez aynı kısa yavaşlama, 4. gün", 80, shortFx, often, func(b *bld) {
		// Dünya 4. günün tek dalgasıdır; ilk üç gün History'de.
		b.startAt(defaultStart.AddDate(0, 0, 3))
		b.slow(b.svc("puan", 300, .002, 200), t0, 8, 2.5)
		b.incident("svc:puan", t0, 8)
		for day := 3; day >= 1; day-- {
			for k := range 5 {
				at := b.w.start.AddDate(0, 0, -day).Add(time.Duration(60+90*k) * time.Minute)
				b.w.history["svc:puan"] = append(b.w.history["svc:puan"], problemcore.Episode{
					StartNs: at.UnixNano(), EndNs: at.Add(20 * time.Minute).UnixNano(), Priority: "P2", Magnitude: 2.5,
				})
			}
		}
	})
	maint := svcTimes(exp(1, "db:ortak", "", ""))
	maint.Notifications = 0
	p(24, "", "bakım penceresinde DB yeniden başlatma", 90, shortFx, maint, func(b *bld) {
		const dur = 8
		id := b.db("ortak")
		b.fact(FactMaintenance, id, "", t0-10, 120)
		for i := range 4 {
			name := fmt.Sprintf("cagiran-%02d", i)
			b.caller(name, id, 100, t0, dur, 1, .6)
			b.fact(FactMaintenance, "svc:"+name, "", t0-10, 120)
		}
		b.incident(id, t0, dur)
	})
	p(25, "", "1300 servis × 10 rota, eşzamanlı 3 arıza", 85, false, svcTimes(exp(3, "svc:servis-0200|svc:servis-0600|svc:servis-1000", "", "")), func(b *bld) {
		fleet(b, 1300, 10, true)
		b.breakSvc("servis-0200", t0, 25, func(f *flow) { b.fail(f, t0, 25, .15) })
		b.breakSvc("servis-0600", t0, 25, func(f *flow) { b.slow(f, t0, 25, 4) })
		b.breakSvc("servis-1000", t0, 25, func(f *flow) { b.fail(f, t0, 25, .3) })
	})

	noise := func(id int, variant, name string, minutes int, short bool, build func(*bld)) {
		p(id, variant, name, minutes, short, quiet(0), build)
	}
	noise(26, "", "gece batch yükü 10 kat", 300, false, func(b *bld) {
		b.startAt(defaultStart.Add(15 * time.Hour)) // salı 01:00
		b.load(b.svcIn(clusterA, "svc:gece-batch", "gece-batch", ProfileBatch, 60, .002, 200), 60, 120, 10)
	})
	noise(27, "", "mesai açılışı: yük 4 kat, süre +%20", 300, false, func(b *bld) {
		b.startAt(defaultStart.Add(-5 * time.Hour)) // 05:00; eğri 06:00–09:00 arası 0,25 → 1
		b.slow(b.svc("portal", 400, .002, 200), 60, 240, 1.2)
	})
	noise(28, "", "resmî tatilde trafik düşüşü", 480, false, func(b *bld) {
		b.startAt(time.Date(2026, 10, 29, 8, 0, 0, 0, simZone)) // perşembe
		b.load(b.svc("portal", 400, .002, 200), 0, 480, .4)     // öğrenilen tatil düzeyinin de altında
	})
	noise(29, "", "dakikada 2 istek, 1 hata", 120, false, func(b *bld) {
		b.fail(b.svc("seyrek", 2, .002, 100), t0, 60, .5)
	})
	noise(30, "", "20 istekli serviste tek 6 sn'lik istek", 60, shortFx, func(b *bld) {
		b.svc("sakin", 20, .002, 100).one = &outlier{int(t0), 6000}
	})
	rollout := func(rate float64) func(*bld) {
		return func(b *bld) {
			b.fact(FactDeploy, "svc:profil", "surum-2", t0, 0)
			b.fail(b.svc("profil", 200, .002, 100), t0, 1.5, rate)
		}
	}
	noise(31, "", "rollout sırasında 90 sn %3 hata", 75, shortFx, rollout(.03))
	noise(31, "b", "rollout sırasında 90 sn %20 hata", 75, shortFx, rollout(.2))
	noise(32, "", "120 sn %50 hata, sonra normal", 75, shortFx, func(b *bld) {
		b.fail(b.svc("profil", 200, .002, 100), t0, 2, .5)
	})
	rs[len(rs)-1].Expect.Brief = -1 // tohuma göre P1 ölçüsünün iki yanında: kayıt düşebilir, Problem ve bildirim olamaz
	noise(33, "", "VM 10 dk veri vermiyor", 90, shortFx, func(b *bld) {
		vmGap(b, 40)
		b.svc("profil", 200, .002, 100)
	})
	p(33, "b", "VM 10 dk veri vermiyor, açık Problem kapanmaz", 125, shortFx, svcTimes(exp(1, "svc:profil", "", "P2")), func(b *bld) {
		vmGap(b, 45)
		b.fail(b.svc("profil", 200, .002, 100), t0, 50, .08)
		b.incident("svc:profil", t0, 50)
	})
	noise(34, "", "Collector yeniden başlıyor", 90, shortFx, func(b *bld) {
		for i := range 3 {
			f := b.svc(fmt.Sprintf("servis-%02d", i), 200, .01, 100)
			b.load(f, t0+2, 1, .3) // sıfırlanan sayaç: ilk dakika eksik sayılır
		}
		b.queue("servis-00", "olay", 40, true)
		b.cut(SourceVM, "", t0, 2, false)
	})
	noise(35, "", "lag 0 → 12", 120, false, func(b *bld) {
		b.svc("stok", 200, .002, 80)
		b.queue("stok", "hareket", 0, true, knot{t0, 0}, knot{t0 + 1, 12}, knot{t0 + 60, 12}, knot{t0 + 61, 0})
	})
	noise(36, "", "kalıcı %30 4xx, taban aynı", 180, false, func(b *bld) {
		b.svc("giris", 300, .002, 100).http4xx = .3
	})
	noise(37, "", "bir saatlik sağlıklı yeni servis", 60, false, func(b *bld) {
		b.svc("yeni", 100, .005, 100).newborn = true
	})
	noise(38, "", "günde 20 kez bilinen exception", 1440, false, func(b *bld) {
		b.svc("uyelik", 300, .002, 100)
		for i := range 20 {
			b.fact(FactException, "svc:uyelik", "bilinen", float64(20+70*i), 1)
		}
	})

	p(39, "", "çağrılan 200 ms → 6 sn, çağıranın süre sınırı 3 sn", 95, false, svcTimes(exp(1, "svc:stok", "", "P1")), func(b *bld) {
		b.slow(b.svc("stok", 100, .002, 200), t0, 30, 30)
		b.fail(b.svc("siparis", 100, .002, 250), t0, 30, .4)
		e := b.dep("svc:siparis", "svc:stok", 100, .002, 500)
		b.fail(e, t0, 30, .4)
		b.slow(e, t0, 30, 6) // süre sınırında kesilir
		b.incident("svc:stok", t0, 30)
	})
	p(40, "", "5 gündür açık lag, 3. gün aynı serviste hata", 5*1440, false, svcTimes(exp(2, "queue:stok/hareket|svc:stok", "", "")), func(b *bld) {
		const day3 = 3*1440 + 60 // perşembe 11:00
		s := b.svc("stok", 2000, .002, 80)
		b.queue("stok", "hareket", 200, true, knot{t0, 200}, knot{t0 + 1, 50000})
		b.fail(s, day3, 30, .045)
		b.incident("queue:stok/hareket", t0, 5*1440)
		b.incident("svc:stok", day3, 30)
	})
	p(41, "", "az trafikli çağıran 20 dk sonra eşiği aşıyor", 110, false, svcTimes(exp(1, "svc:b", "", "")), func(b *bld) {
		b.slow(b.svc("b", 300, .002, 150), t0, 50, 4)
		b.slow(b.svc("a", 15, .002, 200), t0+20, 30, 4)
		b.slow(b.dep("svc:a", "svc:b", 15, .002, 350), t0+15, 35, 4)
		b.incident("svc:b", t0, 50)
	})
	r := p(42, "", "tüketici öldü: lag serisi kesildi, son lag 4.000", 130, false, wlTimes(exp(1, "queue:stok/hareket", "", "P2")), func(b *bld) {
		b.svc("stok", 200, .002, 80)
		q := b.queue("stok", "hareket", 3000, true, knot{t0 - 10, 3000}, knot{t0, 4000})
		q.cutFrom, q.cutTo = t0+b.off, t0+60+b.off
		b.fact(FactSeriesCut, "queue:stok/hareket", problemcore.MLag, t0, 60)
		b.incident("queue:stok/hareket", t0, 60)
	})
	r.Needs, r.ExpectDenied = "10", quiet(0)
	p(43, "", "3 × 6 dk yavaşlama, akşam 180 dk", 760, shortFx, svcTimes(exp(4, "svc:puan", "", "P2")), func(b *bld) {
		s := b.svc("puan", 600, .002, 200)
		for _, f := range [][2]float64{{30, 6}, {150, 6}, {270, 6}, {540, 180}} {
			b.slow(s, f[0], f[1], 2.5)
			b.incident("svc:puan", f[0], f[1])
		}
	})
	r = p(44, "", "K8s dışı giriş servisi asılıyor, çağıranlarda hata", 95, false, svcTimes(exp(1, "svc:cekirdek", "", "P1")), func(b *bld) {
		b.load(b.svc("cekirdek", 3000, .002, 100), t0, 30, 0)
		for i := range 4 { // çağıranların kendi girişi sağlam: belge yalnız hedefe hata diyor
			b.caller(fmt.Sprintf("cagiran-%02d", i), "svc:cekirdek", 750, t0, 30, 1, .002)
		}
		b.incident("svc:cekirdek", t0, 30)
	})
	r.Needs, r.ExpectDenied = "4", quiet(0)
	r = p(45, "", "yeni servis ilk gün %100 hata", 95, false, svcTimes(exp(1, "svc:yeni", "", "P1")), func(b *bld) {
		s := b.svc("yeni", 60, .002, 100)
		s.newborn = true
		b.fail(s, t0, 30, 1)
		b.incident("svc:yeni", t0, 30)
	})
	r.Needs, r.ExpectDenied = "4", quiet(0)
	p(46, "", "bir cluster'ın Thanos'u yanıt vermiyor, ötekinde hata", 110, false, svcTimes(exp(2, "*|svc:arama", "", "")), func(b *bld) {
		b.svc("sepet", 300, .002, 100)
		b.workload(clusterA, "sepet", map[string]int{b.node("n1"): 2})
		b.fail(b.svcIn(clusterB, "svc:arama", "arama", "", 300, .002, 100), t0+10, 30, .2)
		b.workload(clusterB, "arama", nil)
		b.cut(SourceThanos, clusterA, t0, 40, true)
		b.fact(FactSourceCut, SourceThanos, clusterA, t0, 40)
		b.incident("", t0, 40)
		b.incident("svc:arama", t0+10, 30)
	})
	for _, load := range []float64{20, 100, 200} {
		for _, base := range []float64{.005, .02, .05} {
			noise(47, fmt.Sprintf("-%g-%g", load, base*100), fmt.Sprintf("arızasız sabit hata: %g istek/dk, taban %%%g, 30 gün", load, base*100), 30*1440, false, func(b *bld) {
				b.svc("sabit", load, base, 100).flat = true
			})
		}
	}
	noise(48, "", "gece dalgası: 5 dk'da 40.000 kayıt, 10 dk'da eriyor", 90, shortFx, func(b *bld) {
		b.startAt(defaultStart.Add(16 * time.Hour)) // 02:00
		b.svc("stok", 200, .002, 80)
		q := b.queue("stok", "hareket", 200, true, knot{t0, 200}, knot{t0 + 5, 40200}, knot{t0 + 15, 200})
		q.capacity = 6000 // olağan 2.000 + dakikada 4.000 eritme
	})
	reviewRows(p)
	return rs
}

func route(i int) string { return fmt.Sprintf("/islem-%02d", i) }

// caller — hedefi çağıran servis: kenarda depErr, kendi girişinde ownErr.
func (b *bld) caller(name, target string, rate, from, dur, depErr, ownErr float64) {
	b.fail(b.svc(name, rate, .002, 150), from, dur, ownErr)
	b.fail(b.dep("svc:"+name, target, rate, .002, 200), from, dur, depErr)
}

// slowDB — senaryo 3: p95 20 → 800 ms, 8 çağıran × 60 istek/dk yavaşlıyor.
func slowDB(b *bld) {
	id := b.db("ortak")
	for i := range 8 {
		name := fmt.Sprintf("cagiran-%02d", i)
		b.slow(b.svc(name, 60, .002, 120), t0, 30, 5)
		b.slow(b.dep("svc:"+name, id, 60, .002, 20), t0, 30, 40)
	}
	b.incident(id, t0, 30)
}

// downDB — n çağıranlı DB'ye giden çağrılar düşüyor; when çağıranın gecikmesini
// ve etkilenip etkilenmediğini söyler.
func downDB(b *bld, n int, when func(i int) (delay float64, hit bool)) {
	id := b.db("ortak")
	for i := range n {
		name := fmt.Sprintf("cagiran-%02d", i)
		s, e := b.svc(name, 60, .002, 120), b.dep("svc:"+name, id, 60, .002, 20)
		if d, hit := when(i); hit {
			b.fail(s, t0+d, 30-d, .6)
			b.fail(e, t0+d, 30-d, 1)
		}
	}
	b.incident(id, t0, 30)
}

// chain — tops → B → C, C bozuk.
func chain(b *bld, measured bool, tops ...string) {
	b.fail(b.svc("c", 400, .002, 60), t0, 30, .3)
	b.fail(b.svc("b", 400, .002, 100), t0, 30, .25)
	edge := func(from, to string, rate, errRate float64) {
		if !measured {
			b.link(from, to)
			return
		}
		b.fail(b.dep(from, to, rate, .002, 200), t0, 30, errRate)
	}
	edge("svc:b", "svc:c", 400, .3)
	for _, a := range tops {
		b.fail(b.svc(a, 200, .002, 150), t0, 30, .2)
		edge("svc:"+a, "svc:b", 200, .25)
	}
	b.incident("svc:c", t0, 30)
}

func vmGap(b *bld, at float64) {
	b.queue("tuketici", "olay", 40, true)
	b.cut(SourceVM, "", at, 10, true)
}

// fleet — n servis (20–500 istek/dk, taban hata %0,2–%5), routes rota; her
// servis kendinden sonraki en çok 3 servisi çağırır (çevrim yok).
func fleet(b *bld, n, routes int, edges bool) {
	name := func(i int) string { return fmt.Sprintf("servis-%04d", i) }
	r := keyed(b.w.seed, 0xf1ee7)
	for i := range n {
		rate := 20 + 480*r.float()
		errBase := .002 * math.Pow(25, r.float())
		med := 40 * math.Pow(10, r.float())
		b.svc(name(i), rate, errBase, med)
		for k := range routes {
			b.endpoint(name(i), route(k), rate/float64(routes), errBase, med, .5)
		}
	}
	for i := range n - 1 {
		seen := map[int]bool{}
		for range 3 {
			j := i + 1 + int(r.float()*float64(n-i-1))
			if seen[j] {
				continue
			}
			seen[j] = true
			if edges {
				b.dep("svc:"+name(i), "svc:"+name(j), 10+50*r.float(), .002, 200)
			} else {
				b.link("svc:"+name(i), "svc:"+name(j))
			}
		}
	}
}

// breakSvc — servisi, bütün rotalarını ve ona giden kenarları bozar.
func (b *bld) breakSvc(name string, from, dur float64, hit func(*flow)) {
	id := "svc:" + name
	for _, e := range b.w.order {
		n := b.w.nodes[e.ID]
		if e.Service == name && n.flow != nil {
			hit(n.flow)
		}
		if f := n.edges[id]; f != nil {
			hit(f)
		}
	}
	b.incident(id, from, dur)
}

// tuned — kurgusu kuralın eşiğine ya da sınıra göre seçilmiş satırlar. Geçmeleri
// kuralın o sınırda doğru işlediğini gösterir, sahada ne sıklıkta doğru karar
// verileceğini göstermez.
var tuned = map[string]string{
	"11":  "servis hataları node'dan 5 dk sonra başlıyor; aynı anda başlayan hâli 111",
	"20b": "dönüş, 10 dk kapanış beklemesinin 2 dk dışında",
	"20c": "dönüş, 10 dk kapanış beklemesinin 2 dk içinde",
	"21":  "çağıranlar 0, 7, 8. dakikalarda: B-ORTAK'ın iki kademesi de önce kaçsın diye; başka tohumda birleşmeye gerek kalmayabilir",
	"44":  "çağıranların kendi girişi sağlam kurgulandı",
}

// Tuned — satır ayarlanmış kurguysa nedeni, değilse "".
func Tuned(s Scenario) string { return tuned[fmt.Sprint(s.ID)+s.Variant] }
