package ml

// engine_export.go — Problem motoru v2'nin okuyucusu (internal/problemdetect)
// için bu paketin SAF yardımcıları: seçici, etiket keşfi, histogram ve geri
// çekilme kuralı. Kopya yok, davranış yok; yalnız ad açılır.

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

type (
	// HistBucket — kümülatif bucket (yalnız HistSum ve HistQuantile okur).
	HistBucket = histBucket
	// RTPoint — servisin bir penceredeki p50 / p90'ı (ms), isteği ve bucket'ları.
	RTPoint = rtPoint
)

// SpanmetricsFamily — spanmetrics ailesinin REDFamilyPins sırası (yoksa −1).
func SpanmetricsFamily() int { return smFamIdx }

// REDCountSel / REDBucketSel — ailenin sayaç ve bucket seçicisi.
func REDCountSel(pin anomaly.REDFamilyPin, matchers ...string) string {
	return redSel(pin, partCount, matchers...)
}

func REDBucketSel(pin anomaly.REDFamilyPin, matchers ...string) string {
	return redSel(pin, partBucket, matchers...)
}

// MatchRe — etiket=~"regex".
func MatchRe(label, re string) string { return mRe(label, re) }

// PinMsScale — aile birimi → ms.
func PinMsScale(pin anomaly.REDFamilyPin) float64 { return pinMsScale(pin) }

// DiscoverREDLabels — ailenin servis ve durum etiketi, önbelleksiz. Servis
// etiketi "" ve hata yoksa aile bu VM'de yoktur.
func DiscoverREDLabels(ctx context.Context, vm anomaly.REDVM, pin anomaly.REDFamilyPin, from, to time.Time) (service, status string, err error) {
	fl, _, err := discoverFamilyLabels(ctx, vm, pin, from, to, traceFamilyLabels{}, false)
	return fl.svc, fl.status, err
}

// GroupLabels — vmetrics GroupKey → etiketler.
func GroupLabels(gk []string) map[string]string { return groupKeyLabels(gk) }

// InstantValue — anlık satırın sonlu değeri.
func InstantValue(r chstore.SpanMetricSeries) (float64, bool) { return instantValue(r) }

// RTFromBuckets — servis × le satırları → servis başına özet.
func RTFromBuckets(rows []chstore.SpanMetricSeries, svcLabel string, scale float64) map[string]RTPoint {
	return rtFromBuckets(rows, svcLabel, scale)
}

func HistSum(vs [][]HistBucket) []HistBucket                  { return histSum(vs) }
func HistQuantile(q float64, bs []HistBucket) (float64, bool) { return histQuantile(q, bs) }

// HeavyVMError — 422 ya da zaman aşımı: aile beklemeye alınır.
func HeavyVMError(err error) bool { return heavyVMError(err) }

// BackoffFor — n. başarısızlığın bekleme süresi (5 dk × 2ⁿ, en çok 1 sa).
func BackoffFor(failures int) time.Duration { return backoffFor(failures) }

// BaselineDates — geriye dönük taban günleri (yerel tarih); aynı takvim
// sınıfında 3 gün yoksa tüm günler.
func BaselineDates(at time.Time, days int, cal chstore.AnomalyCalendarConfig, loc *time.Location) []string {
	dates, _ := baselineDates(at, days, cal, loc)
	return dates
}

// CalendarFor — takvim ve saat dilimi.
func CalendarFor(sens chstore.AnomalySensitivityConfig) (chstore.AnomalyCalendarConfig, *time.Location) {
	return calendarFor(sens)
}
