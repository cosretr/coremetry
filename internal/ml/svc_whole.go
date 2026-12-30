package ml

// svc_whole.go — servis düzeyi alarmların (svc_error_rate, svc_response_time)
// TAM okuması. vmetrics.QueryPromQLInstant / Range cevabı 1.000 seride sessizce
// keser; 1.000'den çok servisli kurulumda servislerin bir bölümü hiç
// yargılanmıyordu. Buradaki okumalar ya tam gelir ya promapi.ErrTooLarge verir.
//
// SORGU SAYISI DEĞİŞMEZ: aynı sorguların cevabı kesilmeden okunur. İki istisna,
// ikisi de yalnız cevap sığmadığında:
//   - servis × le: sorgu servislere bölünür (service_split.go), en çok
//     1<<rtMaxCuts parça; bölme süreç boyunca kalır. Taranan ham örnek artmaz.
//   - servis × route (5 dk taban): `sum by (svc)` ayrıca sorulur, aile başına
//     en çok 2 sorgu; route kırılımı işlem düzeyi dedektörlerindir, bölünmez.
//
// BOYUT: servis × le satırı ~120 bayt. 1.400 servis × 15 bucket ≈ 2,5 MB, tek
// cevap; 5.000 × 20 = 100.000 satır hem svcSeriesCap'i hem 8 MiB gövde sınırını
// (promapi.MaxBodyBytes) aşar, 4 parça olur.
//
// Sığmama backoff başlatmaz (heavyVMError değil: VM işini yaptı). Bölünemezse
// hata her tikte "ölçülemedi" notudur ve açık koşu tutulur (runBlind).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const (
	svcSeriesCap = 40_000 // tek cevabın seri tavanı
	rtMaxCuts    = 3
	// svcBaseBackoff — `sum by (svc)` taban yedeğinin kendi backoff ailesi.
	svcBaseBackoff = "svc5:"
)

// wholeVM — kesildiğini söyleyen okuma. anomaly.REDVM'e eklenmedi: orada
// isteyen yok.
type wholeVM interface {
	QueryPromQLInstantUpTo(ctx context.Context, query string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, bool, error)
	QueryPromQLRangeUpTo(ctx context.Context, query string, from, to time.Time, stepSeconds, maxDataPoints, maxSeries int) ([]chstore.SpanMetricSeries, bool, error)
}

var _ wholeVM = (*vmetrics.Service)(nil)

// plainCut — wholeVM olmayan kaynak kestiğini söyleyemez: tavana değen cevap kesik sayılır.
func plainCut(rows []chstore.SpanMetricSeries) bool { return len(rows) >= promapi.MaxSeriesParsed }

func instantUpTo(ctx context.Context, vm anomaly.REDVM, expr string, at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	if w, ok := vm.(wholeVM); ok {
		return w.QueryPromQLInstantUpTo(ctx, expr, at, limit)
	}
	rows, err := vm.QueryPromQLInstant(ctx, expr, at)
	return rows, plainCut(rows), err
}

func errCut() error { return promapi.TooManySeries("victoriametrics", svcSeriesCap) }

// vmInstantUpTo — vmInstant, çağıranın tavanıyla; cut = cevap kesildi.
func vmInstantUpTo(ctx context.Context, deps Deps, family, expr string, at, now time.Time, limit int) (rows []chstore.SpanMetricSeries, cut, skipped bool, err error) {
	rows, skipped, err = vmGuarded(deps, family, now, func() (r []chstore.SpanMetricSeries, qerr error) {
		r, cut, qerr = instantUpTo(ctx, deps.VM, expr, at, limit)
		return r, qerr
	})
	return rows, cut, skipped, err
}

// vmRangeWhole — vmRange; cevap ya tamdır ya promapi.ErrTooLarge.
func vmRangeWhole(ctx context.Context, deps Deps, family, expr string, from, to time.Time, stepSec int, now time.Time) (rows []chstore.SpanMetricSeries, skipped bool, err error) {
	return vmGuarded(deps, family, now, func() ([]chstore.SpanMetricSeries, error) {
		var r []chstore.SpanMetricSeries
		var cut bool
		var qerr error
		if w, ok := deps.VM.(wholeVM); ok {
			r, cut, qerr = w.QueryPromQLRangeUpTo(ctx, expr, from, to, stepSec, 0, svcSeriesCap)
		} else {
			r, qerr = deps.VM.QueryPromQLRange(ctx, expr, from, to, stepSec, 0)
			cut = plainCut(r)
		}
		if qerr == nil && cut {
			return nil, errCut()
		}
		return r, qerr
	})
}

// ── 5 dk hata oranı tabanı ───────────────────────────────────────────────

// svcBaseRead — servis × route cevabı: tam satırlar ya da neden okunamadığı.
type svcBaseRead struct {
	rows []chstore.SpanMetricSeries
	err  error
}

// svcBaseReads — ölçü (count | err) → cevap; sorulmayan ölçü yoktur.
type svcBaseReads map[string]svcBaseRead

func (s svcBaseReads) put(measure string, rows []chstore.SpanMetricSeries, cut, skipped bool, err error) {
	switch {
	case skipped:
		err = errFamWaiting
	case err == nil && cut:
		err = errCut()
	}
	if err != nil {
		rows = nil
	}
	s[measure] = svcBaseRead{rows, err}
}

// svcBaseQuery — SAF: traceQueries'in count / err ifadesi, route kırılımsız.
func svcBaseQuery(f impFam, measure string, winSec int) string {
	m := ""
	if measure == "err" {
		m = mRe(f.fl.status, f.pin.ServerErr)
	}
	return fmt.Sprintf("sum by (%s) (rate(%s[%ds]))", f.fl.svc, redSel(f.pin, partCount, m), winSec)
}

// addTo — ailenin servis tabanı: bütün route satırları (route'u boş olanlar
// dahil) toplayıcıya. Sığmayan cevabın yerine servis toplamı sorulur; kesik
// satırlardan taban YAZILMAZ. Hata: o ölçü bu kovada yok. Tik hatası değildir.
func (s svcBaseReads) addTo(ctx context.Context, deps Deps, f impFam, agg *svcAgg, at time.Time, bucket int64, cfg chstore.MLConfig, now time.Time) error {
	deps.meter = nil
	for _, m := range []string{"count", "err"} {
		r, ok := s[m]
		if !ok { // count okunamadı, err bu yüzden sorulmadı
			r = s["count"]
		}
		if errors.Is(r.err, promapi.ErrTooLarge) && cfg.DetectorOn(detSvcErrorRate) {
			rows, cut, skip, err := vmInstantUpTo(ctx, deps, svcBaseBackoff+f.pin.ID, svcBaseQuery(f, m, cfg.BucketSec), at, now, svcSeriesCap)
			one := svcBaseReads{}
			one.put(m, rows, cut, skip, err)
			r = one[m]
		}
		if r.err != nil {
			return fmt.Errorf("vm %s/svc_%s_5m: %w", f.pin.ID, m, r.err)
		}
		for _, row := range r.rows {
			if v, ok := instantValue(row); ok {
				agg.add(f.idx, groupKeyLabels(row.GroupKey)[f.fl.svc], m, bucket, v)
			}
		}
		if m == "err" {
			agg.errRan(f.idx)
		}
	}
	return nil
}

// services — SAF: ailenin sayımı olan servisleri.
func (a *svcAgg) services(famIdx int) []string {
	var out []string
	for k := range a.count {
		if k.fam == famIdx {
			out = append(out, k.svc)
		}
	}
	slices.Sort(out)
	return out
}

// setSvcBaseNote — 1 dk'lık ölçüm sağlam, taban örneği eksik.
func (d *TraceRED) setSvcBaseNote(err error) {
	d.mu.Lock()
	d.impactNote = "kısmen ölçülüyor: taban örneği yazılamadı: " + truncRunes(err.Error(), 160)
	d.mu.Unlock()
	log.Printf("[ml] svc_error_rate taban sorgusu düştü (bu kovanın taban örneği eksik): %v", err)
}

// ── servis × le ──────────────────────────────────────────────────────────

// setSvcNames — bölmenin ad listesi; boş liste öncekini silmez.
func (d *TraceRED) setSvcNames(famIdx int, names []string) {
	if len(names) == 0 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.svcNames == nil {
		d.svcNames = map[int][]string{}
	}
	d.svcNames[famIdx] = names
}

func (d *TraceRED) cutsOf(key string) []SvcCut {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rtCuts[key]
}

// splitRT — sorguyu bir kat daha böler; sınırda ya da adlar ayrılmıyorsa false.
func (d *TraceRED) splitRT(key string, famIdx int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	have := d.rtCuts[key]
	if len(have) >= rtMaxCuts {
		return false
	}
	c, ok := BestSvcCut(d.svcNames[famIdx], have)
	if !ok {
		return false
	}
	if d.rtCuts == nil {
		d.rtCuts = map[string][]SvcCut{}
	}
	d.rtCuts[key] = append(slices.Clone(have), c)
	log.Printf("[ml] svc_response_time: %s cevabı sığmadı, %d parçaya bölündü", key, 1<<(len(have)+1))
	return true
}

// rtBucketRows — ailenin servis × le satırları, hepsi ya da hata. Bütün parçalar
// TEK backoff kararıdır: ilk parçanın başarısı ikincinin sayacını sıfırlamasın.
func (d *TraceRED) rtBucketRows(ctx context.Context, deps Deps, key string, f impFam, winSec int, at, now time.Time) ([]chstore.SpanMetricSeries, bool, error) {
	observe := deps.ObserveVM
	deps.ObserveVM = nil // sorgu başına aşağıda sayılır
	return vmGuarded(deps, key, now, func() ([]chstore.SpanMetricSeries, error) {
		for {
			rows, err := rtParts(ctx, deps.VM, observe, f, d.cutsOf(key), winSec, at)
			if !errors.Is(err, promapi.ErrTooLarge) || !d.splitRT(key, f.idx) {
				return rows, err
			}
		}
	})
}

func rtParts(ctx context.Context, vm anomaly.REDVM, observe func(time.Duration), f impFam, cuts []SvcCut, winSec int, at time.Time) ([]chstore.SpanMetricSeries, error) {
	var out []chstore.SpanMetricSeries
	for part := range 1 << len(cuts) {
		t0 := time.Now()
		rows, cut, err := instantUpTo(ctx, vm, rtBucketQuery(f.pin, f.fl.svc, winSec, SvcCutMatchers(f.fl.svc, cuts, part)...), at, svcSeriesCap)
		if observe != nil {
			observe(time.Since(t0))
		}
		if err == nil && cut {
			err = errCut()
		}
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// rtFullSince — yanıt süresi tabanının ilk güvenilir kovası. Okunamazsa bu kova
// döner (taban boş, dedektör sessiz) ve sonraki tik yeniden dener.
func (d *TraceRED) rtFullSince(ctx context.Context, store *chstore.Store, bucket time.Time) time.Time {
	d.mu.Lock()
	since := d.rtSince
	d.mu.Unlock()
	if !since.IsZero() {
		return since
	}
	since, err := store.MLSvcRTFullSince(ctx, bucket)
	if err != nil {
		log.Printf("[ml] svc_response_time taban işareti okunamadı (dedektör bu tik sessiz): %v", err)
		return bucket
	}
	d.mu.Lock()
	d.rtSince = since
	d.mu.Unlock()
	return since
}
