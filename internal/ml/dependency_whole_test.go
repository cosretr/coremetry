package ml

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// depVM — svcs servis × tgts hedef; düz okuma 1.000 seride keser. Yalnız db
// ailesi keşfedilir (depFixture). errTgt: hatalı çağrısı olan hedef sırası.
type depVM struct {
	fakeVM
	mu         sync.Mutex
	svcs, tgts int
	errRate    func(svc, tgt int) float64 // istek hızına oranı; <0 = satır yok
	p95        float64
	fail       func(q string) error
	limit      int // > 0: cevap bu kadar satırı aşarsa ErrTooLarge (gövde sınırı)
	queries    []string
	plain      int
}

var depTopkRe = regexp.MustCompile(`^topk by \(\w+\) \((\d+),`)

func depRow(s, t int, v float64, at time.Time) chstore.SpanMetricSeries {
	return chstore.SpanMetricSeries{GroupKey: []string{fmt.Sprintf(`service_name="svc-%05d"`, s), fmt.Sprintf(`db_namespace="db-%03d"`, t)},
		Points: []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: v}}}
}

func (f *depVM) answer(q string, at time.Time) (out []chstore.SpanMetricSeries, err error) {
	f.mu.Lock()
	f.queries = append(f.queries, q)
	f.mu.Unlock()
	if f.fail != nil {
		if err := f.fail(q); err != nil {
			return nil, err
		}
	}
	k := f.tgts
	if m := depTopkRe.FindStringSubmatch(q); m != nil {
		k, _ = strconv.Atoi(m[1])
	}
	for s := range f.svcs {
		if strings.HasPrefix(q, "histogram_quantile") && !strings.Contains(q, fmt.Sprintf("svc-%05d", s)) {
			continue
		}
		for t := range min(k, f.tgts) {
			v := 100 / float64(t+1) // düşük sıra = yoğun hedef
			switch {
			case strings.HasPrefix(q, "histogram_quantile"):
				v = f.p95
			case strings.Contains(q, depErrorLabel):
				r := f.errRate(s, t)
				if r < 0 {
					continue
				}
				v *= r
			}
			out = append(out, depRow(s, t, v, at))
		}
	}
	if f.limit > 0 && len(out) > f.limit {
		return nil, promapi.TooManySeries("vm", f.limit)
	}
	return out, nil
}

func (f *depVM) QueryPromQLInstant(_ context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	f.plain++
	r, err := f.answer(q, at)
	return r[:min(len(r), promapi.MaxSeriesParsed)], err
}

func (f *depVM) QueryPromQLInstantUpTo(_ context.Context, q string, at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	r, err := f.answer(q, at)
	n := min(len(r), limit)
	return r[:n], n < len(r), err
}

func (f *depVM) QueryPromQLRangeUpTo(context.Context, string, time.Time, time.Time, int, int, int) ([]chstore.SpanMetricSeries, bool, error) {
	return nil, false, errors.New("beklenmiyor")
}

// fakeDepStore — tabanı gerçek kalıp kuralıyla (önek, sonek, Since) süzer; eski
// örnekler oldAt'ta yazılmıştır.
type fakeDepStore struct {
	fakeTraceStore
	stats map[string]chstore.MLSeriesStat
	hist  map[string][]chstore.MLPoint
}

func (s *fakeDepStore) MLSeriesRecent(context.Context, string, []string, string, string, time.Time, int) (map[string][]chstore.MLPoint, error) {
	return s.hist, nil
}

func (s *fakeDepStore) MLStats(_ context.Context, req chstore.MLStatsRequest) (map[string]chstore.MLSeriesStat, error) {
	out := map[string]chstore.MLSeriesStat{}
	for k, st := range s.stats {
		_, part := splitKey(k)
		if strings.HasPrefix(part, req.PartPrefix) && st.N >= req.MinSamples && !slices.ContainsFunc(req.Match, func(m chstore.MLFreshMatch) bool {
			return strings.HasPrefix(part, m.Prefix) && strings.HasSuffix(part, m.Suffix) && s.oldAt.Before(m.Since)
		}) {
			out[k] = st
		}
	}
	return out, nil
}

const depTestNow = 1_800_000_000

// depFixture — eski taban: trafik var, p95 50 ms, hata oranı oldRatio.
func depFixture(svcs, tgts int, oldRatio float64) (*depVM, *Dependency, Deps, *fakeDepStore, chstore.MLConfig, time.Time) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	now := time.Unix(depTestNow, 0)
	vm := &depVM{svcs: svcs, tgts: tgts, p95: 50, errRate: func(int, int) float64 { return -1 }}
	d := NewDependency()
	for _, f := range depFamilies {
		d.labels[f.ID] = depLabels{at: time.Now()}
	}
	d.labels["db"] = depLabels{svc: "service_name", target: "db_namespace", hasErr: true, ok: true, at: time.Now()}
	st := &fakeDepStore{fakeTraceStore: fakeTraceStore{marks: map[string]time.Time{}, oldAt: now.Add(-24 * time.Hour)},
		stats: map[string]chstore.MLSeriesStat{}, hist: map[string][]chstore.MLPoint{}}
	prev := lastCompleteBucket(now, cfg.BucketSec, cfg.IngestLagSec).Unix() - int64(cfg.BucketSec)
	for s := range svcs {
		for t := range tgts {
			key := func(m string) string {
				return chstore.MLSeriesKey(fmt.Sprintf("svc-%05d", s), depPart("db", fmt.Sprintf("db-%03d", t), m))
			}
			st.stats[key("count")] = chstore.MLSeriesStat{N: 30, Med: 100 / float64(t+1)}
			st.stats[key("p95")] = chstore.MLSeriesStat{N: 30, Med: 50, MAD: 1}
			st.stats[key("err_ratio")] = chstore.MLSeriesStat{N: 30, Med: oldRatio}
			st.hist[key("p95")] = []chstore.MLPoint{{T: prev, V: 900}}
			st.hist[key("err_ratio")] = []chstore.MLPoint{{T: prev, V: 0.2}}
		}
	}
	return vm, d, Deps{VM: vm, Backoff: newVMBackoff(), meter: newTickMeter()}, st, cfg, now
}

func depEvents(evs []chstore.MLEvent, det string) map[string]bool {
	out := map[string]bool{}
	for _, e := range evs {
		if e.Detector == det {
			out[e.Service+" "+e.Code] = true
		}
	}
	return out
}

// 1.400 servis × 3 hedef = 4.200 çift: son servisin yavaşlığı ve hatası görülür,
// düz (sessizce kesen) okuma kullanılmaz.
func TestDependencyReadsWholeFleet(t *testing.T) {
	vm, d, deps, st, cfg, now := depFixture(1400, 3, 0)
	vm.errRate = func(s, tg int) float64 {
		if s == 1399 && tg == 2 {
			return 0.2
		}
		return -1
	}
	vm.p95 = 0.05 // saniye
	evs, err := d.tick(context.Background(), deps, st, cfg, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := depEvents(evs, detDependencyErrorRate); len(got) != 1 || !got["svc-01399 db|db-002"] {
		t.Fatalf("hata oranı olayları: %v", got)
	}
	if got := depEvents(evs, detDependencyLatency); len(got) != 0 {
		t.Fatalf("normal gecikmede olay: %d", len(got))
	}
	if len(st.rows) != 4200*3 || vm.plain != 0 {
		t.Fatalf("yazılan satır %d (beklenen %d), düz okuma %d", len(st.rows), 4200*3, vm.plain)
	}
	if n := d.Unmeasured(); len(n) != 1 || strings.Contains(n[detDependencyErrorRate], "db") { // yalnız messaging ailesi yok
		t.Fatalf("db ailesinde eksik yokken not: %v", n)
	}
	if len(vm.queries) != 2+28 {
		t.Fatalf("sorgu sayısı %d", len(vm.queries))
	}
	cfg.DailyEventCap = 5000
	vm.p95 = 0.9
	if evs, _ = d.tick(context.Background(), deps, st, cfg, now); len(depEvents(evs, detDependencyLatency)) != 4200 {
		t.Fatalf("gecikme olayı %d çiftte, beklenen 4.200", len(depEvents(evs, detDependencyLatency)))
	}
}

// Sürüm geçişi: eski hata cevabı kesildiyse sürekli %20 hatalı çiftlerin tabanı
// 0 yazılmıştır; ilk tam ölçüm toplu alarm açmaz, not düşer, açık koşu tutulur.
func TestDependencyErrBaseTransition(t *testing.T) {
	all := func(int, int) float64 { return 0.2 }
	open := chstore.MLEvent{Detector: detDependencyErrorRate, Service: "svc-00001", Code: "db|db-000"}
	key := chstore.MLDepErrFullSincePrefix + "db"

	vm, d, deps, st, cfg, now := depFixture(1400, 1, 0)
	vm.errRate = all
	evs, err := d.tick(context.Background(), deps, st, cfg, now)
	if err != nil || len(depEvents(evs, detDependencyErrorRate)) != 0 {
		t.Fatalf("geçiş: %d olay, %v", len(evs), err)
	}
	if n := d.Unmeasured()[detDependencyErrorRate]; !strings.HasPrefix(n, "ölçülemedi: db: taban oluşuyor") || !d.runBlind(open) {
		t.Fatalf("not %q, tutma %v", n, d.runBlind(open))
	}
	if !st.marks[key].After(st.oldAt) {
		t.Fatalf("işaret: %v", st.marks[key])
	}

	// Karşı örnek: sıfırlama olmasaydı aynı ölçüm toplu yanlış alarm açardı.
	vm, d, deps, st, cfg, now = depFixture(1400, 1, 0)
	vm.errRate, st.marks[key] = all, time.Unix(1, 0)
	if evs, _ = d.tick(context.Background(), deps, st, cfg, now); len(depEvents(evs, detDependencyErrorRate)) != cfg.DailyEventCap {
		t.Fatalf("düzenek dalgayı üretmiyor: %d olay", len(evs))
	}

	// Cevap küçükse eski taban geçerlidir: gerçek sıçrama ilk tikte görülür.
	vm, d, deps, st, cfg, now = depFixture(300, 1, 0)
	vm.errRate = all
	if evs, _ = d.tick(context.Background(), deps, st, cfg, now); len(depEvents(evs, detDependencyErrorRate)) != cfg.DailyEventCap || st.marks[key].Unix() != 1 {
		t.Fatalf("küçük kurulum: %d olay, işaret %v", len(evs), st.marks[key])
	}
}

// Bir p95 grubunun hatası öteki servisleri ve hata oranını durdurmaz; yalnız o
// grubun açık koşuları tutulur.
func TestDependencyP95Isolation(t *testing.T) {
	vm, d, deps, st, cfg, now := depFixture(200, 1, 0)
	cfg.DailyEventCap = 5000
	vm.p95 = 0.9
	vm.errRate = func(int, int) float64 { return 0.2 }
	vm.fail = func(q string) error {
		if strings.HasPrefix(q, "histogram_quantile") && strings.Contains(q, "svc-00060") {
			return context.DeadlineExceeded
		}
		return nil
	}
	evs, err := d.tick(context.Background(), deps, st, cfg, now)
	if err != nil || len(depEvents(evs, detDependencyLatency)) != 150 || len(depEvents(evs, detDependencyErrorRate)) != 200 {
		t.Fatalf("gecikme %d, hata %d, %v", len(depEvents(evs, detDependencyLatency)), len(depEvents(evs, detDependencyErrorRate)), err)
	}
	blind := func(det, svc string) bool {
		return d.runBlind(chstore.MLEvent{Detector: det, Service: svc, Code: "db|db-000"})
	}
	if !blind(detDependencyLatency, "svc-00060") || blind(detDependencyLatency, "svc-00001") || blind(detDependencyErrorRate, "svc-00060") {
		t.Fatal("yalnız okunamayan grubun gecikme koşusu tutulmalı")
	}
	if n := d.Unmeasured()[detDependencyLatency]; !strings.HasPrefix(n, "kısmen ölçülüyor: db (50 servis)") {
		t.Fatalf("not: %q", n)
	}
	if deps.Backoff.skipping("dep:db:p95", now) {
		t.Fatal("tek ağır grup aileyi beklemeye almamalı")
	}

	// Bütün gruplar ağır: tek backoff kararı (5 dk), en çok 3+3 sorgu; hata oranı sürer.
	vm, d, deps, st, cfg, now = depFixture(1400, 1, 0)
	vm.fail = func(q string) error {
		if strings.HasPrefix(q, "histogram_quantile") {
			return context.DeadlineExceeded
		}
		return nil
	}
	if _, err := d.tick(context.Background(), deps, st, cfg, now); err != nil {
		t.Fatal(err)
	}
	if n := len(vm.queries) - 2; n > depP95MaxHeavy+depP95Parallel-1 {
		t.Fatalf("ağır hatadan sonra %d p95 sorgusu", n)
	}
	snap := deps.Backoff.snapshot(now)
	if len(snap) != 1 || snap[0].Failures != 1 || !blind(detDependencyLatency, "svc-01399") || len(st.rows) != 2*1400 {
		t.Fatalf("bekleme %+v, satır %d", snap, len(st.rows))
	}
}

// Hata cevabı sığmazsa oran 0 yazılmaz.
func TestDependencyErrTooLargeIsNotZero(t *testing.T) {
	vm, d, deps, st, cfg, now := depFixture(50, 1, 0)
	vm.fail = func(q string) error {
		if strings.Contains(q, depErrorLabel) {
			return promapi.TooManySeries("vm", svcSeriesCap)
		}
		return nil
	}
	if _, err := d.tick(context.Background(), deps, st, cfg, now); err != nil {
		t.Fatal(err)
	}
	for _, r := range st.rows {
		if strings.HasSuffix(r.Part, "err_ratio") {
			t.Fatalf("ölçülmeyen oran yazıldı: %+v", r)
		}
	}
	if len(st.marks) != 0 || !strings.HasPrefix(d.Unmeasured()[detDependencyErrorRate], "ölçülemedi: db:") {
		t.Fatalf("işaret %v, not %v", st.marks, d.Unmeasured())
	}
}

// Çift listesi sığmazsa servis değil hedef azalır; küçülme sonraki tikte kalır.
func TestDependencyPairListShrinksTargets(t *testing.T) {
	vm, d, deps, _, cfg, now := depFixture(400, 20, 0)
	vm.limit = 4500
	f, l := depFamilies[1], d.labels["db"]
	for tick, queries := range []int{2, 1} {
		vm.queries = nil
		pairs, err := d.countPairs(context.Background(), deps, f, l, cfg, now, now)
		if err != nil || len(pairs) != 4000 || len(vm.queries) != queries {
			t.Fatalf("tik %d: %d çift, %d sorgu, %v", tick, len(pairs), len(vm.queries), err)
		}
	}
}

func TestTrimDepPairs(t *testing.T) {
	var pairs []depPair
	for tg := range 10 {
		pairs = append(pairs, depPair{"cok", fmt.Sprintf("t%d", tg), float64(tg)})
	}
	pairs = append(pairs, depPair{"az", "tek", 0.1}, depPair{"iki", "a", 1}, depPair{"iki", "b", 2})
	if kept, k := trimDepPairs(pairs, 13); k != 0 || len(kept) != 13 {
		t.Fatalf("sığan liste kırpıldı: %d, k=%d", len(kept), k)
	}
	kept, k := trimDepPairs(pairs, 7)
	if k != 4 || len(kept) != 7 || !slices.Contains(kept, depPair{"az", "tek", 0.1}) || !slices.Contains(kept, depPair{"cok", "t9", 9}) ||
		slices.Contains(kept, depPair{"cok", "t5", 5}) {
		t.Fatalf("k=%d %v", k, kept)
	}
	// Servis sayısı tavanı aşsa da her servis en çok çağırdığı hedefle kalır.
	if kept, k = trimDepPairs(pairs, 2); k != 1 || len(kept) != 3 {
		t.Fatalf("k=%d %v", k, kept)
	}
}
