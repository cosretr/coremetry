package sim

import (
	"fmt"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

// Sınav (2027-01-01, operatör: "doğru anda yakalamak da önemli"). Beklentiler
// koşudan ÖNCE yazıldı; sonuca göre gevşetilmez. 201'in sayıları eski motorun
// kaçırdığı gerçek olaydan, yuvarlanmıştır.
//
// Ağır arıza: P1 ölçüsündeki etki (§2.5) bir iki dakikada oluşuyor. Tespit
// sınırı 5 dakikadır; hafif sapmada §7.2'nin 10 dakikası kalır.

func heavyTimes(e Expect) Expect { e.DetectMaxMin, e.CloseMaxMin = 5, 20; return e }

// brief — açılmadan biten ağır arıza: bildirim yok, geçmişte tek kayıt.
func brief(root string) Expect { e := quiet(0); e.Brief, e.BriefRoot = 1, root; return e }

// ExamCatalog — sınav satırları. Catalog'un dışındadır: kendi testi vardır.
func ExamCatalog() []Scenario {
	rows := examRows()
	out := make([]Scenario, len(rows))
	for i, r := range rows {
		out[i] = r.Scenario
	}
	return out
}

// steps — parça parça sabit bozulma: her değer width dakika sürer.
func (b *bld) steps(f *flow, k fxKind, from, width float64, vals ...float64) {
	for i, v := range vals {
		b.fx(f, k, from+width*float64(i), width, v, 1)
	}
}

// ramp — a'dan b'ye n adım.
func ramp(a, b float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = a + (b-a)*float64(i+1)/float64(n)
	}
	return out
}

func join(l ...[]float64) (out []float64) {
	for _, x := range l {
		out = append(out, x...)
	}
	return out
}

func examRows() []row {
	var rs []row
	p := func(id int, variant, name string, minutes int, short bool, e Expect, build func(*bld)) *row {
		return add(&rs, id, variant, name, minutes, short, e, build)
	}
	noise := func(id int, variant, name string, minutes int, short bool, build func(*bld)) {
		p(id, variant, name, minutes, short, quiet(0), build)
	}

	// a. Hata, yanıt süresi ve trafik birlikte sıçrıyor. Trafik 2 dakikada 3,7
	// katına çıkıp 25 dakikada iniyor; hata 2 dakikada %20'ye çıkıp 7. dakikada
	// bitiyor; yanıt süresi 40 katı. host != "": çağıranlar servisin dış adresini
	// çağırıyor ve adres ayrı bir varlık.
	burst := func(target string, top float64) func(*bld) {
		return func(b *bld) {
			const dur = 7.0
			traffic := join(ramp(1, 3.7, 4), ramp(3.7, 1, 50))
			errs := join(ramp(.003, top, 4), []float64{top, top, top, top}, ramp(top, .003, 6))
			s := b.svc("kart", 6000, .003, 110)
			b.steps(s, fxLoad, t0, .5, traffic...)
			b.steps(s, fxErr, t0, .5, errs...)
			b.slow(s, t0+.5, dur-.5, 40)
			if target != "svc:kart" {
				b.plain(target, "ext", "", "", SourceVM)
			}
			for i := range 15 {
				name := fmt.Sprintf("kanal-%02d", i)
				c := b.svc(name, 300, .003, 90)
				b.steps(c, fxErr, t0, .5, join(ramp(.003, .1, 4), []float64{.1, .1, .1, .1}, ramp(.1, .003, 6))...)
				e := b.dep("svc:"+name, target, 40, .002, 60)
				b.load(e, t0+.5, dur-.5, 20)
				b.fail(e, t0+.5, dur-.5, .6)
				b.slow(e, t0+.5, dur-.5, 160)
			}
			b.incident("svc:kart", t0, dur)
		}
	}
	one := heavyTimes(exp(1, "svc:kart", "", "P1"))
	p(201, "", "kısa ağır hata patlaması: hata, süre ve trafik birlikte, 15 çağıran", 100, shortFx, one, burst("svc:kart", .2))
	p(201, "b", "201, çağıranlar servisin dış adresini çağırıyor", 100, shortFx, one, burst("ext:kart.ornek.test", .2))
	p(201, "c", "201, hata en çok %15,4, çağıran yok", 100, shortFx, one, func(b *bld) {
		s := b.svc("kart", 6000, .003, 110)
		b.steps(s, fxLoad, t0, .5, join(ramp(1, 3.7, 4), ramp(3.7, 1, 50))...)
		b.steps(s, fxErr, t0, .5, join(ramp(.003, .154, 4), []float64{.154, .154}, ramp(.154, .003, 4))...)
		b.incident("svc:kart", t0, 5)
	})
	p(201, "d", "201c, dakikada 200 istek", 90, shortFx, svcTimes(exp(1, "svc:kart", "", "P2")), func(b *bld) {
		b.fail(b.svc("kart", 200, .003, 110), t0, 6, .154)
		b.incident("svc:kart", t0, 6)
	})
	p(202, "", "tek endpoint bozuk, servis toplamı %3", 95, false, svcTimes(exp(1, "svc:siparis", "", "")), func(b *bld) {
		s := b.svc("siparis", 1200, .003, 120)
		for i := range 10 {
			ep := b.endpoint("siparis", route(i), 120, .003, 120, .5)
			if i == 3 {
				b.fail(ep, t0, 30, .3)
			}
		}
		b.fx(s, fxErr, t0, 30, .3, .1)
		b.incident("svc:siparis", t0, 30)
	})
	p(202, "b", "az kullanılan endpoint bozuk, servis toplamı %0,9", 95, false, svcTimes(exp(1, "svc:siparis", "", "")), func(b *bld) {
		s := b.svc("siparis", 2400, .003, 120)
		b.endpoint("siparis", route(0), 2364, .003, 120, .5)
		b.fail(b.endpoint("siparis", route(3), 36, .003, 120, .5), t0, 30, .6)
		b.fx(s, fxErr, t0, 30, .6, .015)
		b.incident("svc:siparis", t0, 30)
	})
	many := func(kind string, n int, rate float64) func(*bld) {
		return func(b *bld) {
			id := kind + ":ortak"
			b.plain(id, kind, "", "", SourceVM)
			for i := range n {
				b.caller(fmt.Sprintf("cagiran-%02d", i), id, rate, t0, 20, 1, .6)
			}
			b.incident(id, t0, 20)
		}
	}
	p(203, "", "dış adres çöktü, 30 çağıran", 90, shortFx, heavyTimes(exp(1, "ext:ortak", "", "P1")), many("ext", 30, 400))
	p(203, "b", "veritabanı çöktü, 30 çağıran", 90, shortFx, heavyTimes(exp(1, "db:ortak", "", "P1")), many("db", 30, 400))
	p(204, "", "zincir A → B → C, yoğun trafik, C çöktü", 90, shortFx, heavyTimes(exp(1, "svc:c", "", "P1")), func(b *bld) {
		b.fail(b.svc("c", 4000, .002, 60), t0, 20, .5)
		b.fail(b.svc("b", 3000, .002, 100), t0, 20, .4)
		b.fail(b.dep("svc:b", "svc:c", 3000, .002, 200), t0, 20, .5)
		b.fail(b.svc("a", 2000, .002, 150), t0, 20, .3)
		b.fail(b.dep("svc:a", "svc:b", 2000, .002, 200), t0, 20, .4)
		b.incident("svc:c", t0, 20)
	})
	p(204, "b", "aynı anda iki ilgisiz ağır arıza", 90, shortFx, heavyTimes(exp(2, "svc:iade|svc:kupon", "", "P1")), func(b *bld) {
		for _, n := range []string{"iade", "kupon"} {
			b.fail(b.svc(n, 3000, .002, 100), t0, 20, .3)
			b.incident("svc:"+n, t0, 20)
		}
	})
	p(205, "", "hata bir saatte yavaşça %0,3'ten %6'ya", 150, false, svcTimes(exp(1, "svc:siparis", "", "")), func(b *bld) {
		b.steps(b.svc("siparis", 1000, .003, 120), fxErr, t0, 1, ramp(.003, .06, 60)...)
		b.incident("svc:siparis", t0, 60)
		b.w.incidents[0].DetectFrom = t0 + 11 // %1,3 eşiği
	})
	p(205, "b", "yanıt süresi bir saatte yavaşça 4 katına", 150, false, svcTimes(exp(1, "svc:siparis", "", "")), func(b *bld) {
		b.steps(b.svc("siparis", 1000, .003, 150), fxSlow, t0, 1, ramp(1, 4, 60)...)
		b.incident("svc:siparis", t0, 60)
		b.w.incidents[0].DetectFrom = t0 + 14 // 250 ms eşiği
	})
	flap := svcTimes(exp(1, "svc:puan", "", ""))
	flap.DetectMaxMin = 16
	p(206, "", "iki saat boyunca 3 dk bozuk, 6 dk sağlam", 180, shortFx, flap, func(b *bld) {
		s := b.svc("puan", 600, .002, 100)
		for at := 0.0; at < 120; at += 9 {
			b.fail(s, t0+at, 3, .3)
		}
		b.incident("svc:puan", t0, 120)
	})
	storm := Expect{Problems: -1, Notifications: 3, MaxNotify: true, Root: "svc:puan"}
	p(206, "b", "4 saat boyunca yarım saatte bir 6 dk bozuk: en çok 3 mail", 300, shortFx, storm, func(b *bld) {
		s := b.svc("puan", 600, .002, 100)
		for at := 0.0; at < 240; at += 30 {
			b.fail(s, t0+at, 6, .3)
		}
		b.incident("svc:puan", t0, 240)
	})
	noise(207, "", "trafik tamamen durdu, hata yok", 120, shortFx, func(b *bld) { // operatör: servis sessizliği alarm değil
		b.load(b.svc("portal", 400, .002, 100), t0, 40, 0)
	})
	noise(207, "b", "trafik 4 katına çıktı, hata yok", 120, shortFx, func(b *bld) {
		s := b.svc("portal", 2000, .002, 100)
		b.load(s, t0, 40, 4)
		b.slow(s, t0, 40, 1.2)
	})
	for _, rate := range []float64{1, 5, 10} {
		noise(208, fmt.Sprintf("-%g", rate), fmt.Sprintf("dakikada %g istek, ara sıra tek hata, 7 gün", rate), 7*1440, false, func(b *bld) {
			b.svc("seyrek", rate, .01, 100)
		})
	}
	noise(209, "", "cumadan salıya olağan trafik", 4*1440, false, func(b *bld) {
		b.startAt(defaultStart.AddDate(0, 0, 4))
		b.svc("portal", 800, .004, 120)
	})
	noise(209, "b", "-batch serviste yük 10 kat, süre +%30", 200, shortFx, func(b *bld) {
		s := b.svcIn(clusterA, "svc:gun-sonu-batch", "gun-sonu-batch", ProfileBatch, 60, .002, 200)
		b.load(s, t0, 60, 10)
		b.slow(s, t0, 60, 1.3)
	})
	noise(210, "", "sürüm sonrası 2 dk ısınma: süre 5 kat, %10 hata", 80, shortFx, func(b *bld) {
		b.fact(FactDeploy, "svc:profil", "surum-2", t0, 0)
		s := b.svc("profil", 600, .002, 100)
		b.slow(s, t0, 2, 5)
		b.fail(s, t0, 1, .1)
	})
	p(210, "b", "yoğun serviste 90 sn %30 hata: açılmaz, geçmişe düşer", 80, shortFx, brief("svc:profil"), func(b *bld) {
		b.fact(FactDeploy, "svc:profil", "surum-2", t0, 0)
		b.fail(b.svc("profil", 3000, .002, 100), t0, 1.5, .3)
	})
	p(210, "c", "sürümden 1 dk sonra gerçek gerileme, yoğun servis", 90, shortFx, heavyTimes(exp(1, "svc:profil", "", "P1")), func(b *bld) {
		b.fact(FactDeploy, "svc:profil", "surum-2", t0-1, 0)
		b.fail(b.svc("profil", 3000, .002, 100), t0, 25, .3)
		b.incident("svc:profil", t0, 25)
	})
	p(211, "", "arıza sürerken 5 dk ölçüm yok", 110, shortFx, svcTimes(exp(1, "svc:profil", "", "")), func(b *bld) {
		b.fail(b.svc("profil", 400, .002, 100), t0, 40, .2)
		b.cut(SourceVM, "", t0+15, 5, true)
		b.incident("svc:profil", t0, 40)
	})
	p(211, "b", "ölçüm arıza sırasında 4 saat kesildi: kapanır, ÇÖZÜLDÜ denmez", 420, false, Expect{Problems: 1, Notifications: 1, Root: "svc:profil", DetectMaxMin: 10, ClosedAs: problemcore.ReasonBlind}, func(b *bld) {
		b.fail(b.svc("profil", 400, .002, 100), t0, 100, .2)
		b.cut(SourceVM, "", t0+20, 240, true)
		b.incident("svc:profil", t0, 100)
	})
	noise(211, "c", "ölçüm üç kez 2–4 dk kesiliyor, arıza yok", 120, shortFx, func(b *bld) {
		b.svc("profil", 400, .01, 100)
		for i, d := range []float64{2, 3, 4} {
			b.cut(SourceVM, "", t0+20*float64(i), d, true)
		}
	})
	disk := exp(1, "host:rapor-02", "", "P3")
	p(214, "", "sunucuda disk dolmak üzere", 120, false, disk, func(b *bld) {
		b.plain("host:rapor-02", "host", "", "", SourceVM)
		b.fact(FactResource, "host:rapor-02", ResDisk, t0, 60)
		b.incident("host:rapor-02", t0, 60)
	})
	p(214, "b", "pod 15 dk'da 3 kez yeniden başladı", 120, false, wlTimes(exp(1, "workload:cluster-a/rapor", "", "")), func(b *bld) {
		b.svc("rapor", 100, .002, 100)
		wl := b.workload(clusterA, "rapor", map[string]int{b.node("n1"): 2})
		for i := range 4 {
			b.fact(FactCrash, wl, "rapor", t0+4*float64(i), 1)
		}
		b.incident(wl, t0, 12)
		b.w.incidents[0].DetectFrom = t0 + 8
	})
	// Prod gölge raporu (2026-12-31): küme bileşenleri tek başına P1 açıyordu.
	stuck := func(profile, service, kind string) func(*bld) {
		return func(b *bld) {
			b.svc("vitrin", 600, .002, 100)
			b.add(Entity{ID: "workload:cluster-a/denetleyici", Kind: "workload", Cluster: clusterA, Service: service, Profile: profile}, SourceThanos)
			if kind == FactCrash {
				for i := range 8 {
					b.fact(kind, "workload:cluster-a/denetleyici", "denetleyici-0", t0+4*float64(i), 1)
				}
			} else {
				b.fact(kind, "workload:cluster-a/denetleyici", "", t0, 30)
			}
			if profile != ProfilePlatform {
				b.incident("workload:cluster-a/denetleyici", t0, 30)
			}
		}
	}
	noise(218, "", "platform bileşeninde 30 dk hazır pod yok", 90, shortFx, stuck(ProfilePlatform, "", FactWorkloadDown))
	noise(218, "b", "platform bileşeni çöküp duruyor", 90, shortFx, stuck(ProfilePlatform, "", FactCrash))
	p(218, "c", "telemetri göndermeyen uygulama iş yükünde hazır pod yok", 90, shortFx, wlTimes(exp(1, "workload:cluster-a/denetleyici", "", "P3")), stuck("", "", FactWorkloadDown))
	p(218, "d", "servisin bir iş yükü durdu, isteklerini ötekiler karşılıyor", 90, shortFx, wlTimes(exp(1, "workload:cluster-a/denetleyici", "", "P2")), stuck("", "vitrin", FactWorkloadDown))
	p(216, "", "120 sn %50 hata, yoğun servis: açılmaz, geçmişe düşer", 75, shortFx, brief("svc:profil"), func(b *bld) {
		b.fail(b.svc("profil", 3000, .002, 100), t0, 2, .5)
	})
	p(216, "b", "dış adres 2 dk %100 hata, 5 çağıran: tek kayıt", 75, shortFx, brief("ext:ortak"), func(b *bld) {
		b.plain("ext:ortak", "ext", "", "", SourceVM)
		for i := range 5 {
			b.caller(fmt.Sprintf("cagiran-%02d", i), "ext:ortak", 1000, t0, 2, 1, .8)
		}
	})
	p(217, "", "gece batch servisinde ağır gerçek hata", 90, shortFx, svcTimes(exp(1, "svc:gun-sonu-batch", "", "P1")), func(b *bld) {
		b.startAt(defaultStart.Add(15 * time.Hour))
		s := b.svcIn(clusterA, "svc:gun-sonu-batch", "gun-sonu-batch", ProfileBatch, 200, .002, 200)
		b.load(s, t0-10, 60, 10)
		b.fail(s, t0, 25, .4)
		b.incident("svc:gun-sonu-batch", t0, 25)
	})
	// Prod gölge raporu (2026-12-31): eski motorun P1 deyip yeni motorun açmadığı
	// kalıplar. Kat sayısı eski satırdaki oran ÷ eşiktir (taban 0 → eşik %0,5).
	// 50 dakika: az trafikte karar 30 dakikalık toplamla verilir.
	long := func(prio string) Expect {
		e := exp(1, "svc:arsiv", "", prio)
		e.DetectMaxMin, e.CloseMaxMin = 50, 45
		return e
	}
	small := func(rate, base, bad float64) func(*bld) {
		return func(b *bld) {
			b.fail(b.svc("arsiv", rate, base, 100), t0, 240, bad)
			b.incident("svc:arsiv", t0, 240)
		}
	}
	p(219, "", "dakikada 12 istek, 4 saat %10,5 hata (21,1 kat)", 420, shortFx, long("P2"), small(12, 0, .105))
	p(219, "b", "dakikada 12 istek, 4 saat %4,7 hata (9,4 kat)", 420, shortFx, long("P2"), small(12, 0, .047))
	p(219, "c", "dakikada 60 istek, 4 saat %1,6 hata (3,2 kat)", 420, shortFx, long("P2"), small(60, 0, .016))
	p(219, "d", "dakikada 15 istek, 4 saat yanıt süresi 10 katı", 420, shortFx, svcTimes(exp(1, "svc:arsiv", "", "P2")), func(b *bld) {
		b.slow(b.svc("arsiv", 15, .002, 90), t0, 240, 10)
		b.incident("svc:arsiv", t0, 240)
	})
	noise(219, "e", "dakikada 12 istek, 3 dk içinde 3 hata, sonra düzeliyor", 180, shortFx, func(b *bld) {
		b.fail(b.svc("arsiv", 12, 0, 100), t0, 3, .1)
	})
	noise(220, "", "toplu kayıt: lag 0'dan 33.710'a çıkıp 6 dakikada eriyor, üç kez", 180, shortFx, func(b *bld) {
		var k []knot
		for _, at := range []float64{t0, t0 + 40, t0 + 80} {
			k = append(k, knot{at, 0}, knot{at + 2, 33710}, knot{at + 8, 0})
		}
		b.queue("muhasebe", "toplu-kayit", 0, true, k...).capacity = 8000
	})
	p(220, "b", "lag 40.095'e çıkıp orada kalıyor", 180, shortFx, wlTimes(exp(1, "queue:muhasebe/toplu-kayit", "", "P2")), func(b *bld) {
		b.queue("muhasebe", "toplu-kayit", 0, false, knot{t0, 0}, knot{t0 + 5, 40095}, knot{t0 + 60, 40095}, knot{t0 + 62, 0})
		b.incident("queue:muhasebe/toplu-kayit", t0, 62)
	})
	return rs
}
