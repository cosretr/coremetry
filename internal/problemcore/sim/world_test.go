package sim

import (
	"bytes"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/problemcore"
)

const (
	mErr = problemcore.MErr
	mMed = problemcore.MMedian
	mP90 = problemcore.MP90
	mLd  = problemcore.MLoad
	mLag = problemcore.MLag
)

// dump — dünyanın okunabilen her şeyi, [from, to) dakikaları.
func dump(w *World, from, to int, reverse bool) []byte {
	ms := make([]int, 0, to-from)
	for m := from; m < to; m++ {
		ms = append(ms, m)
	}
	if reverse {
		slices.Reverse(ms)
	}
	lines := map[string]string{}
	var keys []string
	put := func(k string, v ...any) { keys = append(keys, k); lines[k] = fmt.Sprintf("%v", v) }
	put("dünya", w.Start().UnixNano(), w.Incidents(), w.Entities())
	for _, m := range ms {
		put(fmt.Sprintf("%06d olgu", m), w.Facts(m), w.Blind(m))
		for _, e := range w.Entities() {
			c, p, ok := w.Rates(e.ID, m)
			put(fmt.Sprintf("%06d %s", m, e.ID), c, p, ok, w.Topology(m).Callees(e.ID), w.Topology(m).Parents(e.ID), w.History(e.ID))
			for _, x := range w.Measures(e.ID) {
				b, bok := w.Baseline(e.ID, x, m)
				put(fmt.Sprintf("%06d %s %s", m, e.ID, x), w.Minute(e.ID, x, m), w.Pool(e.ID, x, m), b, bok)
			}
		}
	}
	slices.Sort(keys)
	var out bytes.Buffer
	for _, k := range keys {
		fmt.Fprintf(&out, "%s=%s\n", k, lines[k])
	}
	return out.Bytes()
}

func TestSameSeedSameBytes(t *testing.T) {
	for _, s := range Catalog() {
		if s.ID == 25 {
			continue // TestFleetWorld
		}
		for _, off := range s.OffsetsSec[len(s.OffsetsSec)-1:] {
			from, to := 25, min(s.Minutes, 45)
			a := dump(Build(s, off), from, to, false)
			if !bytes.Equal(a, dump(Build(s, off), from, to, true)) {
				t.Errorf("%s: aynı tohum farklı bayt", key(s))
			}
			other := s
			other.Seed++
			if len(a) > 0 && bytes.Equal(a, dump(Build(other, off), from, to, false)) && s.ID != 15 { // 15: seri yok
				t.Errorf("%s: tohum sonucu değiştirmiyor", key(s))
			}
		}
	}
}

func TestConcurrentReads(t *testing.T) {
	w := Build(scenario(t, "3"), 0)
	want := dump(w, 28, 36, false)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if !bytes.Equal(want, dump(w, 28, 36, false)) {
				t.Error("eşzamanlı okuma farklı sonuç verdi")
			}
		})
	}
	wg.Wait()
}

func TestCurveHasDayWeekAndHoliday(t *testing.T) {
	at := func(day, hour int) float64 {
		tm := time.Date(2026, 10, day, hour, 0, 0, 0, simZone)
		return curveAt((tm.Unix()+3*3600)/60, "", isHoliday)
	}
	// 28 Ekim çarşamba, 29 Ekim perşembe (tatil), 31 Ekim cumartesi.
	if at(28, 12) != 1 || at(28, 3) != .25 {
		t.Errorf("gün eğrisi: öğle %v, gece %v", at(28, 12), at(28, 3))
	}
	if at(31, 12) != .5 || at(29, 12) != .35 {
		t.Errorf("hafta sonu %v, tatil %v", at(31, 12), at(29, 12))
	}
	b := func(h int64) float64 { return curveAt(20000*1440+h*60, ProfileBatch, isHoliday) }
	if b(3) != 3 || b(12) != 1 {
		t.Errorf("batch eğrisi: gece %v, gündüz %v", b(3), b(12))
	}
	// Taban eğriyi bilir: mesai açılışında yük 4 katına çıkar.
	w := Build(scenario(t, "27"), 0)
	lo, _ := w.Baseline("svc:portal", mLd, 0)
	hi, _ := w.Baseline("svc:portal", mLd, 241)
	if lo != 100 || hi != 400 {
		t.Errorf("mesai açılışı tabanı %v → %v", lo, hi)
	}
}

// İstek sayısı Poisson (varyans = ortalama), hata sayısı binom; ikisi de tam sayı.
func TestCountsArePoissonAndBinomial(t *testing.T) {
	stats := func(n int, draw func(r *rng) int) (mean, vari float64) {
		var s, s2 float64
		for i := range n {
			r := keyed(7, uint64(i))
			v := float64(draw(&r))
			s, s2 = s+v, s2+v*v
		}
		mean = s / float64(n)
		return mean, s2/float64(n) - mean*mean
	}
	const n = 200000
	check := func(name string, mean, vari, wm, wv float64) {
		if math.Abs(mean-wm) > 5*math.Sqrt(wv/n) || math.Abs(vari/wv-1) > .03 {
			t.Errorf("%s: ortalama %.4f (%.4f), varyans %.4f (%.4f)", name, mean, wm, vari, wv)
		}
	}
	for _, lam := range []float64{.3, 4, 9.9, 10, 60, 3000} {
		m, v := stats(n, func(r *rng) int { return r.poisson(lam) })
		check(fmt.Sprint("poisson ", lam), m, v, lam, lam)
	}
	for _, c := range []struct {
		n int
		p float64
	}{{20, .02}, {100, .05}, {200, .05}, {1000, .08}, {50, .4}, {60, .9}, {5000, .5}} {
		m, v := stats(n, func(r *rng) int { return r.binomial(c.n, c.p) })
		np := float64(c.n) * c.p
		check(fmt.Sprint("binom ", c), m, v, np, np*(1-c.p))
	}
	for _, k := range []string{"2", "3", "34"} {
		w := Build(scenario(t, k), 0)
		for _, e := range w.Entities() {
			for m := range 60 {
				s := w.Minute(e.ID, mErr, m)
				if s.Load != math.Trunc(s.Load) || s.Failed != math.Trunc(s.Failed) || s.Failed > s.Load {
					t.Fatalf("%s %s %d: tam sayı değil %+v", k, e.ID, m, s)
				}
				if l := w.Minute(e.ID, mLd, m); s.OK && l.Value != s.Load {
					t.Fatalf("yük ölçüler arasında farklı: %v, %v", l, s)
				}
			}
		}
	}
}

// 47'nin 30 günlük ortalaması taban oranına oturur, taban dışı hiçbir şey yok.
func TestSteadyErrorMatchesBase(t *testing.T) {
	w := Build(scenario(t, "47-100-2"), 0)
	var calls, failed float64
	for m := range 30 * 1440 {
		s := w.Minute("svc:sabit", mErr, m)
		calls, failed = calls+s.Load, failed+s.Failed
	}
	if r := failed / calls; math.Abs(r-.02) > .0004 {
		t.Errorf("30 günlük oran %.5f", r)
	}
	if c := calls / (30 * 1440); math.Abs(c-100) > .5 {
		t.Errorf("dakikalık yük %.2f", c)
	}
}

// Sayılar §7.1'in cümlelerinden: her arıza belgede yazan büyüklükte.
func TestScenariosCarryDocumentedMagnitudes(t *testing.T) {
	near := func(what string, got, want, tol float64) {
		t.Helper()
		if math.Abs(got-want) > tol*want {
			t.Errorf("%s: %.4g, belge %.4g", what, got, want)
		}
	}
	pool := func(w *World, e, m string, at int) float64 { return w.Pool(e, m, at).Value }
	base := func(w *World, e, m string) float64 { v, _ := w.Baseline(e, m, 40); return v }

	w := Build(scenario(t, "2"), 0)
	near("2 başarısız/5 dk", w.Pool("svc:siparis", mErr, 40).Failed, 400, .2)
	near("2 beklenen", w.Pool("svc:siparis", mErr, 40).Expected, 10, .1)
	w = Build(scenario(t, "2b"), 0)
	near("2b başarısız/5 dk", w.Pool("svc:siparis", mErr, 40).Failed, 250, .25)

	w = Build(scenario(t, "3"), 0)
	dep := DepMeasure(problemcore.MDepLat, "db:ortak")
	near("3 p95 taban", base(w, "svc:cagiran-00", dep), 20, .1)
	near("3 p95 arıza", pool(w, "svc:cagiran-00", dep, 40), 800, .25)
	total := 0.0
	for i := range 8 {
		total += w.Pool(fmt.Sprintf("svc:cagiran-%02d", i), mErr, 40).Calls
	}
	near("3 etkilenen istek/5 dk", total, 2400, .1)

	w = Build(scenario(t, "1"), 0)
	ep := "endpoint:siparis" + route(3)
	near("1 p90 katı", pool(w, ep, mP90, 40)/base(w, ep, mP90), 3, .35)
	if r := pool(w, ep, mMed, 40) / base(w, ep, mMed); r > 1.6 {
		t.Errorf("1: medyan %.2f kat", r)
	}
	if r := pool(w, "svc:siparis", mP90, 40) / base(w, "svc:siparis", mP90); r > 1.5 {
		t.Errorf("1: servis p90'ı %.2f kat, arıza tek endpoint'te", r)
	}

	w = Build(scenario(t, "39"), 0)
	near("39 medyan taban", base(w, "svc:stok", mMed), 200, .1)
	near("39 medyan arıza", pool(w, "svc:stok", mMed, 40), 6000, .25)
	near("39 giriş hatası", pool(w, "svc:siparis", mErr, 40), .4, .2)
	near("39 süre sınırı", pool(w, "svc:siparis", DepMeasure(problemcore.MDepLat, "svc:stok"), 40), 3000, .25)

	w = Build(scenario(t, "40"), 0)
	near("40 lag", w.Minute("queue:stok/hareket", mLag, 3*1440).Value, 50000, .01)
	near("40 hata", pool(w, "svc:stok", mErr, 3*1440+70), .045, .2)

	w = Build(scenario(t, "43"), 0)
	for _, m := range []int{34, 154, 274, 600} {
		near("43 yavaşlama katı", pool(w, "svc:puan", mMed, m)/base(w, "svc:puan", mMed), 2.5, .2)
	}

	w = Build(scenario(t, "22"), 0)
	if b := base(w, "svc:gece-batch", mErr); b != 0 {
		t.Errorf("22 taban hata %v", b)
	}
	near("22 yük katı", w.Minute("svc:gece-batch", mLd, 40).Value/base(w, "svc:gece-batch", mLd), 10, .2)
}

func TestLagScenarios(t *testing.T) {
	w := Build(scenario(t, "48"), 0)
	q := "queue:stok/hareket"
	near := func(m int, want float64) {
		t.Helper()
		if v := w.Minute(q, mLag, m).Value; math.Abs(v-want) > .01*want+1 {
			t.Errorf("48 dk %d: %v, beklenen %v", m, v, want)
		}
	}
	near(29, 200)
	near(34, 40200)
	near(44, 200)
	for m := 25; m < 50; m++ { // hızlar lag değişimini açıklar
		c, p, ok := w.Rates(q, m)
		d := w.nodes[q].queue.level(float64(m+1)) - w.nodes[q].queue.level(float64(m))
		if !ok || c < 0 || math.Abs(p-c-d) > 1e-6 {
			t.Errorf("dk %d: tüketim %v üretim %v lag değişimi %v", m, c, p, d)
		}
		// Sağlıklı tüketici dalga boyunca tam hızda: 4.000/dk net erime + 2.000/dk olağan.
		if want := map[bool]float64{true: 6000, false: 2000}[m >= 30 && m < 45]; c != want {
			t.Errorf("dk %d: tüketim %v, beklenen %v", m, c, want)
		}
	}
	w = Build(scenario(t, "42"), 0)
	if s := w.Minute(q, mLag, 29); !s.OK || math.Abs(s.Value-4000) > 40 {
		t.Errorf("42 son lag %+v", s)
	}
	for m := 30; m < 90; m++ {
		if w.Minute(q, mLag, m).OK {
			t.Fatalf("42 dk %d: seri kesik olmalı", m)
		}
	}
	if _, _, ok := w.Rates(q, 40); ok {
		t.Error("42: kesik seride hız ölçüldü")
	}
	if f := w.Facts(30); len(f) != 1 || f[0].Kind != FactSeriesCut {
		t.Errorf("42 olgular %+v", f)
	}
}

// Kayma arızayı dakika sınırına göre kaydırır: 90 sn'lik %20 hata 45. saniyede
// başlarsa ilk dakikanın dörtte birini, ikincinin tamamını, üçüncünün
// dörtte birini bozar.
func TestOffsetShiftsInsideMinute(t *testing.T) {
	s := scenario(t, "31b")
	const n = 400
	mean := func(off, minute int) float64 {
		sum := 0.0
		for i := range n {
			s.Seed = int64(i)
			sum += Build(s, off).Minute("svc:profil", mErr, minute).Value
		}
		return sum / n
	}
	for _, c := range []struct {
		off, minute int
		want        float64
	}{{0, 29, .002}, {0, 30, .2}, {0, 31, .101}, {0, 32, .002}, {45, 30, .0515}, {45, 31, .2}, {45, 32, .0515}} {
		if got := mean(c.off, c.minute); math.Abs(got-c.want) > .1*c.want+.001 {
			t.Errorf("kayma %d dk %d: %.4f, beklenen %.4f", c.off, c.minute, got, c.want)
		}
	}
	if in := Build(scenario(t, "20c"), 30).Incidents(); in[0].Start != 30.5 {
		t.Errorf("arıza başı %v", in[0].Start)
	}
}

func TestUnmeasuredMinutes(t *testing.T) {
	w := Build(scenario(t, "33"), 0)
	for m := 38; m < 53; m++ {
		cut := m >= 40 && m < 50
		if w.Minute("svc:profil", mErr, m).OK == cut || (len(w.Blind(m)) == 1) != cut {
			t.Errorf("33 dk %d: kesinti yanlış", m)
		}
		for _, f := range w.Facts(m) {
			t.Errorf("33: olgu olmamalı %+v", f)
		}
	}
	if w.Pool("svc:profil", mErr, 49).OK || !w.Pool("svc:profil", mErr, 50).OK {
		t.Error("33: havuz yalnız ölçülen dakikalardan kurulmalı")
	}
	w = Build(scenario(t, "46"), 0)
	if b := w.Blind(35); len(b) != 1 || b[0] != (problemcore.Scope{Source: SourceThanos, Cluster: clusterA}) {
		t.Errorf("46 kör kapsam %v", b)
	}
	if !w.Minute("svc:arama", mErr, 45).OK {
		t.Error("46: öteki cluster ölçülmeli")
	}
	w = Build(scenario(t, "34"), 0)
	if w.Minute("svc:servis-00", mLd, 31).OK || len(w.Blind(31)) != 0 {
		t.Error("34: veri yok ama motor kesinti görmez")
	}
	// İsteksiz dakika: yük 0 ölçülür, oran ve süre ölçülmez.
	w = Build(scenario(t, "44"), 0)
	if l := w.Minute("svc:cekirdek", mLd, 40); !l.OK || l.Value != 0 {
		t.Errorf("44 yük %+v", l)
	}
	if w.Minute("svc:cekirdek", mErr, 40).OK || w.Minute("svc:cekirdek", mMed, 40).OK {
		t.Error("44: isteksiz dakikada oran ölçülmemeli")
	}
	// Yeni servis: taban yok, havuzun beklenen sayısı 0.
	w = Build(scenario(t, "45"), 0)
	if _, ok := w.Baseline("svc:yeni", mErr, 40); ok || w.Pool("svc:yeni", mErr, 40).Expected != 0 {
		t.Error("45: yeni serviste taban olmamalı")
	}
}

func TestTopologyFacts(t *testing.T) {
	topo := func(k string) problemcore.Topology { return Build(scenario(t, k), 0).Topology(40) }
	if n, ok := topo("4").Callers("db:ortak"); n != 50 || !ok {
		t.Errorf("4: çağıran %d", n)
	}
	if n, _ := topo("4b").Callers("db:ortak"); n != 20 {
		t.Errorf("4b: çağıran %d", n)
	}
	if _, ok := topo("4").Callers("db:yok"); ok {
		t.Error("bilinmeyen varlıkta çağıran sayısı bilinmemeli")
	}
	if topo("17c").Measured("svc:b", "svc:c", problemcore.ClsError) || !topo("17").Measured("svc:b", "svc:c", problemcore.ClsError) {
		t.Error("17/17c: Measured senaryoya uymuyor")
	}
	if got := topo("17c").Callees("svc:a"); !slices.Equal(got, []string{"svc:b"}) {
		t.Errorf("17c kenar %v", got)
	}
	t19 := topo("19")
	if !t19.Measured("svc:a", "svc:b", problemcore.ClsError) || !t19.Measured("svc:a", "svc:b", problemcore.ClsSlow) {
		t.Error("19: hedef ölçülmeli")
	}
	w := Build(scenario(t, "19"), 0) // ve temiz
	if p := w.Pool("svc:a", DepMeasure(problemcore.MDepErr, "svc:b"), 45); !p.OK || p.Value > .01 {
		t.Errorf("19: bağımlılık temiz değil %+v", p)
	}
	n := topo("11")
	for i := range 6 {
		if on, all, ok := n.PodShare(fmt.Sprintf("svc:servis-%02d", i), "node:cluster-a/n1"); on != 2 || all != 4 || !ok {
			t.Errorf("11: pod payı %d/%d", on, all)
		}
	}
	// 3c: üç gündür süren olgu 0. dakikada eksi başlangıçla görünür.
	f := Build(scenario(t, "3c"), 0).Facts(0)
	if len(f) != 1 || f[0].Minute != -3*1440 || f[0].Detail != ResThrottle {
		t.Errorf("3c olgular %+v", f)
	}
}

func TestHistoryForFrequentProblem(t *testing.T) {
	w := Build(scenario(t, "23"), 0)
	h := w.History("svc:puan")
	day := w.Start().Add(30 * time.Minute).Add(-24 * time.Hour).UnixNano()
	last := 0
	for _, e := range h {
		if e.EndNs >= w.Start().UnixNano() {
			t.Errorf("geçmiş dünyanın içinde: %+v", e)
		}
		if e.StartNs >= day {
			last++
		}
	}
	if len(h) != 15 || last < 3 { // 3 gün × 5; önceki 24 saatte ≥ 3
		t.Errorf("geçmiş %d bölüm, son 24 saatte %d", len(h), last)
	}
}

func TestOutlierIsOneRequest(t *testing.T) {
	s := scenario(t, "30")
	w := Build(s, 0)
	s2 := s
	b := Build(s2, 0)
	b.nodes["svc:sakin"].flow.one = nil
	for m := 28; m < 33; m++ {
		d := w.Minute("svc:sakin", mLd, m).Value - b.Minute("svc:sakin", mLd, m).Value
		if want := map[bool]float64{true: 1}[m == 30]; d != want {
			t.Errorf("dk %d: fazladan %v istek", m, d)
		}
	}
	if p := w.Pool("svc:sakin", mP90, 32); p.Value > 1000 {
		t.Errorf("tek istek havuz p90'ını %v ms yaptı", p.Value)
	}
}

func TestFleetWorld(t *testing.T) {
	s := scenario(t, "25")
	var m0, m1 runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m0)
	at := time.Now()
	w := Build(s, 0)
	built := time.Since(at)
	runtime.GC()
	runtime.ReadMemStats(&m1)
	kinds := map[string]int{}
	for _, e := range w.Entities() {
		kinds[e.Kind]++
	}
	if kinds["service"] != 1300 || kinds["endpoint"] != 13000 {
		t.Fatalf("dünya boyutu %v", kinds)
	}
	at = time.Now()
	series := 0
	for _, e := range w.Entities() {
		for _, x := range w.Measures(e.ID) {
			w.Minute(e.ID, x, 40)
			series++
		}
	}
	t.Logf("kurulum %s, bellek %.1f MB, %d seri, bir dakikanın okunması %s",
		built, float64(m1.HeapAlloc-m0.HeapAlloc)/1e6, series, time.Since(at))

	// Üç arıza ilgisiz: aralarında kenar ve ortak çağıran yok.
	roots := []string{"svc:servis-0200", "svc:servis-0600", "svc:servis-1000"}
	for _, e := range w.Entities() {
		c := w.topo.callees[e.ID]
		n := 0
		for _, r := range roots {
			if slices.Contains(c, r) {
				n++
			}
		}
		if n > 1 || n == 1 && slices.Contains(roots, e.ID) {
			t.Errorf("%s arızaları birbirine bağlıyor", e.ID)
		}
	}
	for _, r := range roots {
		l, _ := w.Baseline(r, mLd, 40)
		if l < 50 {
			t.Errorf("%s yükü %v: arıza hacim kapısında kalır", r, l)
		}
	}
	w2 := Build(s, 0)
	for _, r := range roots {
		for m := 28; m < 40; m++ {
			if w.Minute(r, mErr, m) != w2.Minute(r, mErr, m) || w.Pool(r, mMed, m) != w2.Pool(r, mMed, m) {
				t.Fatalf("%s: aynı tohum farklı sonuç", r)
			}
		}
	}
	if q := Build(QuietFleet(), 0); len(q.Entities()) != 1300 || len(q.Incidents()) != 0 {
		t.Error("arızasız filo 1300 servis ve arızasız olmalı")
	}
	for _, e := range Build(QuietFleet(), 0).Entities()[:200] {
		f := w.nodes[e.ID].flow
		if f.rate < 20 || f.rate > 500 || f.errBase < .002 || f.errBase > .05 {
			t.Errorf("%s: yük %v taban %v aralık dışı", e.ID, f.rate, f.errBase)
		}
	}
}

func BenchmarkMinute(b *testing.B) {
	w := Build(scenario(b, "2"), 0)
	for _, m := range []string{mErr, mP90} {
		b.Run(m, func(b *testing.B) {
			for i := range b.N {
				w.Minute("svc:siparis", m, i%90)
			}
		})
	}
}
