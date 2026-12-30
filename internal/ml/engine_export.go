package ml

// engine_export.go — Problem motoru v2'nin okuyucusu (internal/problemdetect)
// için bu paketin SAF yardımcıları: seçici, etiket keşfi, histogram ve geri
// çekilme kuralı. Kopya yok, davranış yok; yalnız ad açılır.

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/vmetrics"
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

// MatchSet — etiket dolu.
func MatchSet(label string) string { return mSet(label) }

// PinMsScale — aile birimi → ms.
func PinMsScale(pin anomaly.REDFamilyPin) float64 { return pinMsScale(pin) }

// DiscoverREDLabels — ailenin servis, rota ve durum etiketi, önbelleksiz. Servis
// etiketi "" ve hata yoksa aile bu VM'de yoktur.
func DiscoverREDLabels(ctx context.Context, vm anomaly.REDVM, pin anomaly.REDFamilyPin, from, to time.Time) (service, route, status string, err error) {
	fl, _, err := discoverFamilyLabels(ctx, vm, pin, from, to, traceFamilyLabels{}, false)
	return fl.svc, fl.route, fl.status, err
}

// GroupLabels — vmetrics GroupKey → etiketler.
func GroupLabels(gk []string) map[string]string { return groupKeyLabels(gk) }

// InstantValue — anlık satırın sonlu değeri.
func InstantValue(r chstore.SpanMetricSeries) (float64, bool) { return instantValue(r) }

// RTFromBuckets — servis × le satırları → servis başına özet.
func RTFromBuckets(rows []chstore.SpanMetricSeries, svcLabel string, scale float64) map[string]RTPoint {
	return rtFromBuckets(rows, svcLabel, scale)
}

// HistTop — en büyük sonlu bucket sınırı: ölçülebilen en yüksek yüzdelik. Yoksa 0.
func HistTop(bs []HistBucket) float64 {
	for i := len(bs) - 1; i >= 0; i-- {
		if !math.IsInf(bs[i].le, 1) {
			return bs[i].le
		}
	}
	return 0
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

// ── bağımlılık ve doygunluk ──

// DepFamily — istemci histogram ailesi (HTTP, DB, kuyruk).
type DepFamily = depFamily

// DepFamilies — ailelerin kopyası, sabit sırada.
func DepFamilies() []DepFamily { return slices.Clone(depFamilies) }

// DepCountSel / DepBucketSel — ailenin sayaç ve bucket seçicisi.
func DepCountSel(f DepFamily, matchers ...string) string  { return depSel(f, partCount, matchers...) }
func DepBucketSel(f DepFamily, matchers ...string) string { return depSel(f, partBucket, matchers...) }

// DepErrorMatcher — başarısız çağrı: error_type dolu.
func DepErrorMatcher() string { return mSet(depErrorLabel) }

// labelNamesVM — etiket keşfinin istediği (anomaly.REDVM'in alt kümesi).
type labelNamesVM interface {
	MetricLabelMap() vmetrics.LabelMap
	MetricLabelNamesIn(ctx context.Context, metric string, from, to time.Time) ([]string, bool, error)
}

// DiscoverDepLabels — ailenin servis ve hedef etiketi, hata etiketinin varlığı;
// önbelleksiz. Biri "" ve hata yoksa aile bu VM'de kullanılamaz.
func DiscoverDepLabels(ctx context.Context, vm labelNamesVM, f DepFamily, from, to time.Time) (svc, target string, hasErr bool, err error) {
	names, _, err := vm.MetricLabelNamesIn(ctx, famDiscovery(f.Metric), from, to)
	if err != nil {
		return "", "", false, err
	}
	svc, target, hasErr = depLabelsOf(names, vm.MetricLabelMap().Service, f)
	return svc, target, hasErr, nil
}

// DiscoverServiceLabel — metriğin servis etiketi ve extra etiketinin varlığı.
// Servis etiketi "" ve hata yoksa metrik yoktur ya da servise bağlanamaz.
func DiscoverServiceLabel(ctx context.Context, vm labelNamesVM, metric, extra string, from, to time.Time) (svc string, ok bool, err error) {
	names, _, err := vm.MetricLabelNamesIn(ctx, metric, from, to)
	if err != nil {
		return "", false, err
	}
	return pickLabel(names, append([]string{vm.MetricLabelMap().Service}, svcLabelCandidates...)), slices.Contains(names, extra), nil
}

// KafkaLagMetric, KafkaTopicLabel, KafkaLagSel — tüketici lag'ının adı, topic
// etiketi ve topic'i belli serileri.
const (
	KafkaLagMetric  = kafkaLagMetric
	KafkaTopicLabel = kafkaTopicLabel
)

func KafkaLagSel() string { return kafkaLagSel() }

// ── Thanos: OOM ──

// OOMRow — ölüm sorgularının bir satırı; W kol adı.
type OOMRow = oomRow

// OOMMaxRows — OOMKillsExpr ve PodRestartsExpr'in satır tavanı.
const OOMMaxRows = oomMaxRows

// OOMKillsExpr, OOMExtrasExpr — yeni ölümler; 15 / 30 dakikalık sayım ve limit.
func OOMKillsExpr(winSec int, nsm string) string           { return oomKillsExpr(winSec, nsm) }
func OOMExtrasExpr(namespaces []string, nsm string) string { return oomExtrasExpr(namespaces, nsm) }

// OOMRows — geçerli satırlar (w etiketi kol adı).
func OOMRows(s []ThanosSample) []OOMRow { return oomRows(s) }

// PodRestartsExpr — OOM dışındaki yeniden başlamalar (container başına, > 0,
// en çok topk).
func PodRestartsExpr(win, nsm string) string {
	return fmt.Sprintf(`topk(%d, round(max by (namespace, pod, container) (increase(%s[%s]))) > 0 unless on (namespace, pod, container) (max by (namespace, pod, container) (%s) == 1))`,
		oomMaxRows, oomSel("kube_pod_container_status_restarts_total", `container!=""`, nsm, ""), win,
		oomSel("kube_pod_container_status_last_terminated_reason", `reason="OOMKilled"`, nsm, ""))
}

// KubeSel — kube-state-metrics seçicisi, cluster'ın namespace süzgeciyle.
func KubeSel(metric, nsm string) string { return oomSel(metric, `namespace!=""`, nsm, "") }

// DominantService — pod'ların span payında baskın servisi ("" = bağ yok).
func DominantService(pods []entity.LivePod) string { return oomWorkloadService(pods) }

// ForClusters — cluster'ları sınırlı eşzamanlılıkla gezer.
func ForClusters(ctx context.Context, cls []ThanosCluster, fn func(context.Context, ThanosCluster)) {
	forClusters(ctx, cls, fn)
}
