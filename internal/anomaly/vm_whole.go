package anomaly

// vm_whole.go — filo geneli okuma: ya TAM cevap ya hata (v1.0.29; aralık v1.0.32).
// QueryPromQLInstant 1.000 seride sessizce keser. Kesik cevapta eksik servis
// "istek yok" / "gecikme yok" okunur; VM satırları etiket adına göre dizdiği
// için `phi` kırılımında p95 ve p99'un tamamı kesilen bölümde kalıyordu.

import (
	"context"
	"errors"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// fleetSeriesCap — tek cevabın seri tavanı (servis × 3 yüzdelik: 13.000 servis).
// Gövde sınırı (promapi.MaxBodyBytes) ayrıca geçerlidir.
const fleetSeriesCap = 40_000

// wholeInstantVM — kesildiğini söyleyen okuma (*vmetrics.Service).
type wholeInstantVM interface {
	QueryPromQLInstantUpTo(ctx context.Context, query string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, bool, error)
}

// wholeRangeVM — aralık sorgusunun kesildiğini söyleyen okuması.
type wholeRangeVM interface {
	QueryPromQLRangeUpTo(ctx context.Context, query string, from, to time.Time, stepSeconds, maxDataPoints, maxSeries int) ([]chstore.SpanMetricSeries, bool, error)
}

var (
	_ wholeInstantVM = (*vmetrics.Service)(nil)
	_ wholeRangeVM   = (*vmetrics.Service)(nil)
)

// instantWhole — cevap ya tamdır ya promapi.ErrTooLarge. UpTo'su olmayan
// kaynak kestiğini söyleyemez: 1.000'e değen cevabı kesik sayılır.
func instantWhole(ctx context.Context, vm REDVM, query string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	var rows []chstore.SpanMetricSeries
	var cut bool
	var err error
	if w, ok := vm.(wholeInstantVM); ok {
		rows, cut, err = w.QueryPromQLInstantUpTo(ctx, query, at, fleetSeriesCap)
	} else {
		rows, err = vm.QueryPromQLInstant(ctx, query, at)
		cut = len(rows) >= promapi.MaxSeriesParsed
	}
	if err != nil {
		return nil, err
	}
	if cut {
		return nil, promapi.TooManySeries("victoriametrics", fleetSeriesCap)
	}
	return rows, nil
}

// rangeWhole — instantWhole'un aralık ikizi: tam cevap ya da promapi.ErrTooLarge.
func rangeWhole(ctx context.Context, vm REDVM, query string, from, to time.Time, stepSec, maxPoints int) ([]chstore.SpanMetricSeries, error) {
	var rows []chstore.SpanMetricSeries
	var cut bool
	var err error
	if w, ok := vm.(wholeRangeVM); ok {
		rows, cut, err = w.QueryPromQLRangeUpTo(ctx, query, from, to, stepSec, maxPoints, fleetSeriesCap)
	} else {
		rows, err = vm.QueryPromQLRange(ctx, query, from, to, stepSec, maxPoints)
		cut = len(rows) >= promapi.MaxSeriesParsed
	}
	if err != nil {
		return nil, err
	}
	if cut {
		return nil, promapi.TooManySeries("victoriametrics", fleetSeriesCap)
	}
	return rows, nil
}

// vmMaxSplits — sığmayan kova sorgusu en çok bu kadar kez ikiye bölünür (8 parça).
const vmMaxSplits = 3

// halveGroup — SAF: grubu ikiye böler; önce ofsetler (seri sayısı), tek ofset
// kaldıysa koşu (nokta sayısı). İki parça birlikte aynı kovaları kapsar.
func halveGroup(g vmQueryGroup) (a, b vmQueryGroup, ok bool) {
	a, b = g, g
	switch {
	case len(g.Offsets) > 1:
		mid := len(g.Offsets) / 2
		a.Offsets, b.Offsets = g.Offsets[:mid], g.Offsets[mid:]
	case g.Len > 1:
		a.Len = g.Len / 2
		b.Len = g.Len - a.Len
		b.RefStart += int64(a.Len) * vmStepS
	default:
		return a, b, false
	}
	return a, b, true
}

// readGroup — planlanmış sorgunun tam cevabı. Sığmazsa sorgu bölünür; parçalar
// sırayla okunur, okunan parça yazılabilir (kendi kovalarını kapsar), okunamayan
// hatasıyla döner. build: ofsetlerin sorgu metni.
func readGroup(ctx context.Context, vm REDVM, p vmPlanned, splits int, build func([]int64) string) []vmResult {
	from := time.Unix(p.group.RefStart, 0)
	to := from.Add(time.Duration(p.group.Len*vmStepS) * time.Second)
	qctx, cancel := context.WithTimeout(ctx, vmQueryTimeout)
	ser, err := rangeWhole(qctx, vm, p.query, from, to, vmStepS, vmMaxPoints)
	cancel()
	out := []vmResult{{p: p, ser: ser, err: err}}
	if !errors.Is(err, promapi.ErrTooLarge) || splits <= 0 || ctx.Err() != nil {
		return out
	}
	a, b, ok := halveGroup(p.group)
	if !ok {
		return out
	}
	out[0].split = true
	for _, g := range []vmQueryGroup{a, b} {
		part := p
		part.group, part.query = g, build(g.Offsets)
		out = append(out, readGroup(ctx, vm, part, splits-1, build)...)
	}
	return out
}
