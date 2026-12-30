package anomaly

// vm_whole.go — filo geneli anlık okuma: ya TAM cevap ya hata (v1.0.29).
// QueryPromQLInstant 1.000 seride sessizce keser. Kesik cevapta eksik servis
// "istek yok" / "gecikme yok" okunur; VM satırları etiket adına göre dizdiği
// için `phi` kırılımında p95 ve p99'un tamamı kesilen bölümde kalıyordu.

import (
	"context"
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

var _ wholeInstantVM = (*vmetrics.Service)(nil)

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
