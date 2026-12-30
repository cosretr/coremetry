package ml

// svc_downstream.go — GÖLGE: servisin downstream (CLIENT span) hata oranı.
//
// Operatör raporu (2026-12-15, prod): BFF servisinin ~10 dk'lık "Read timed
// out" patlaması Problem açmadı; giriş span'i OK / 200 dönen ama dış
// çağrıları düşen servis svc_error_rate'e (giriş istekleri) hiç görünmez.
// Bu dedektör o durumu ÖLÇER, Problem AÇMAZ: prod verisi "bu patlamayı
// yakalardı mı, ne kadar gürültülü" sorusunu cevaplasın diye ml_events'e
// gölge olay yazar. Bildirim yok, servis Problem kapısına girmez
// (isSvcDetector dışında, groupExcluded içinde).
//
// ÖLÇÜ: dakika başına spanmetrics CLIENT span'lerinde STATUS_CODE_ERROR /
// TOPLAM CLIENT çağrısı. Payda client çağrısıdır (giriş isteği DEĞİL): oran
// 0–1 aralığında kalır, etki kuralının oran eşikleri (%1 taban, ×1,5,
// +1 puan) ve yük kapısı (≥ 10 çağrı/dk) anlamını korur; giriş paydası
// fan-out ve retry ile 1'i aşar, tabanı çağrı desenine göre oynar.
// connector sayımı örneklemeden ÖNCE (kuyruk örneklemesi şişirmesi yok).
//
// KURAL: svc_error_rate ile aynı etki kuralı (impactFailureRate, son 5 tam
// dakikanın 3'ü, en son ölçülen dakika ihlal) + aynı 5 dk mevsimsel taban
// (`*|svc_ds_count`, `*|svc_ds_err_ratio`; count = çağrı/sn). Taban geçmiş
// doldurması YOK: taban MinBaselineSamples'a ulaşana dek dedektör sessiz.
//
// SORGU: tik başına TEK aralık sorgusu (spanmetrics ailesi keşfedildiyse):
// sum by (svc, status) (increase({calls, span_kind="SPAN_KIND_CLIENT"}[60s])),
// adım 60 s, pencere 5 dk karar penceresi ∪ son tam kova (≤ 10 nokta). Kendi
// backoff ailesi (downstream:spanmetrics). Hatası yalıtılır (tik düşmez).

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	detSvcDownstream = "svc_downstream_error"
	dsMeasureCount   = "svc_ds_count"
	dsMeasureRatio   = "svc_ds_err_ratio"
	dsBackoff        = "downstream:"
	// dsClientMatcher — CLIENT span'leri (connector span_kind yazımı).
	dsClientMatcher = `span_kind="SPAN_KIND_CLIENT"`
)

// downstreamQuery — SAF: spanmetrics ailesinin CLIENT çağrıları, servis ×
// durum kırılımıyla (toplam ve hata TEK sorguda).
func downstreamQuery(names, svcLabel, statusLabel string) string {
	return fmt.Sprintf("sum by (%s, %s) (increase(%s[%ds]))", svcLabel, statusLabel,
		famSelector(names, partCount, dsClientMatcher), impactStepSec)
}

// dsMinutes — SAF: aralık satırları → servis × dakika başı toplam / hata.
// Dakika [from, end) dışında kalan nokta yok sayılır.
func dsMinutes(rows []chstore.SpanMetricSeries, svcLabel, statusLabel string, from, end int64) (total, errs map[string]map[int64]float64) {
	total, errs = map[string]map[int64]float64{}, map[string]map[int64]float64{}
	add := func(m map[string]map[int64]float64, svc string, t int64, v float64) {
		if m[svc] == nil {
			m[svc] = map[int64]float64{}
		}
		m[svc][t] += v
	}
	for _, r := range rows {
		lb := groupKeyLabels(r.GroupKey)
		svc := lb[svcLabel]
		if svc == "" {
			continue
		}
		isErr := lb[statusLabel] == chstore.SpanMetricsErrorStatus
		for _, p := range r.Points {
			m := p.Time/1e9/impactStepSec*impactStepSec - impactStepSec
			if m < from || m >= end || p.Value != p.Value || p.Value < 0 {
				continue
			}
			add(total, svc, m, p.Value)
			if isErr {
				add(errs, svc, m, p.Value)
			}
		}
	}
	return total, errs
}

// dsSeries — SAF: dakikalık toplam / hata → (a) karar penceresinin 1 dk
// örnekleri (minute haritası, svcImpactSamplesOf biçimi) ve (b) son tam
// kovanın 5 dk taban satırları (out5; count = çağrı/sn, oran = hata/toplam).
// Kovada hiç nokta yoksa taban satırı yazılmaz (eksik veri ≠ 0).
func dsSeries(total, errs map[string]map[int64]float64, end, lastBucket int64, bucketSec int, out5 map[string]map[int64]float64) map[string]map[int64]float64 {
	minute := map[string]map[int64]float64{}
	put := func(m map[string]map[int64]float64, svc, measure string, t int64, v float64) {
		k := chstore.MLSeriesKey(svc, tracePart(svcRoute, measure))
		if m[k] == nil {
			m[k] = map[int64]float64{}
		}
		m[k][t] = v
	}
	winFrom := end - impactWindow*impactStepSec
	for svc, byM := range total {
		var bTot, bErr float64
		bSeen := false
		for m, c := range byM {
			e := errs[svc][m]
			if m >= winFrom && m < end {
				put(minute, svc, dsMeasureCount, m, c)
				if c > 0 {
					put(minute, svc, dsMeasureRatio, m, e/c)
				}
			}
			if m >= lastBucket && m < lastBucket+int64(bucketSec) {
				bTot, bErr, bSeen = bTot+c, bErr+e, true
			}
		}
		if bSeen && out5 != nil {
			put(out5, svc, dsMeasureCount, lastBucket, bTot/float64(bucketSec))
			if bTot > 0 {
				put(out5, svc, dsMeasureRatio, lastBucket, bErr/bTot)
			}
		}
	}
	return minute
}

// downstreamFetch — tikin TEK downstream sorgusu. spanmetrics ailesi
// keşfedilmemişse sorgusuz nil. Atlanan (backoff) / hatalı sorgu: nil + log.
func (d *TraceRED) downstreamFetch(ctx context.Context, deps Deps, fams []impFam, lastBucket int64, end time.Time, bucketSec int, out5 map[string]map[int64]float64, now time.Time) map[string]map[int64]float64 {
	var sm *impFam
	for i := range fams {
		if fams[i].pin.ID == spanmetricsFamilyID {
			sm = &fams[i]
		}
	}
	if sm == nil {
		return nil
	}
	earliest := min(lastBucket, end.Unix()-impactWindow*impactStepSec)
	from := time.Unix(earliest+impactStepSec, 0)
	rows, skip, err := vmRangeWhole(ctx, deps, dsBackoff+sm.pin.ID, downstreamQuery(sm.pin.Names, sm.fl.svc, sm.fl.status), from, end, impactStepSec, now)
	d.setShadowBlind(&d.dsBlind, skip || err != nil)
	if skip {
		return nil
	}
	if err != nil {
		log.Printf("[ml] %s sorgusu düştü (gölge dedektör bu tik sessiz): %v", detSvcDownstream, err)
		return nil
	}
	total, errs := dsMinutes(rows, sm.fl.svc, sm.fl.status, earliest, end.Unix())
	return dsSeries(total, errs, end.Unix(), lastBucket, bucketSec, out5)
}

// downstreamEvents — gölge olaylar: servis başına etki kuralı (kendi tabanı).
// entry = bu tikin olayları (svc_error_rate aynı serviste ateşlediyse kanıta
// "entryFired": giriş kolu zaten yakaladı mı).
func (d *TraceRED) downstreamEvents(deps Deps, minute map[string]map[int64]float64, base map[string][]float64, entry []chstore.MLEvent, end time.Time, cfg chstore.MLConfig, class string, now time.Time) []chstore.MLEvent {
	if len(minute) == 0 {
		return nil
	}
	entryFired := map[string]bool{}
	for _, ev := range entry {
		if ev.Detector == detSvcErrorRate {
			entryFired[ev.Service] = true
		}
	}
	countPart := tracePart(svcRoute, dsMeasureCount)
	var svcs []string
	for k := range minute {
		if svc, part, _ := strings.Cut(k, "\x00"); part == countPart {
			svcs = append(svcs, svc)
		}
	}
	sort.Strings(svcs)
	var out []chstore.MLEvent
	for _, svc := range svcs {
		open := deps.extends(detSvcDownstream, svc, "")
		samples := svcImpactSamplesOf(minute, svc, dsMeasureCount, dsMeasureRatio, end.Unix())
		v := svcImpactDecide(samples, base[chstore.MLSeriesKey(svc, tracePart(svcRoute, dsMeasureRatio))],
			base[chstore.MLSeriesKey(svc, countPart)], cfg.MinBaselineSamples, open)
		if !v.Emit || !(open || d.dayCap(detSvcDownstream, cfg, now)) {
			continue
		}
		out = append(out, downstreamEvent(svc, samples, v, end, deps.startedAt(detSvcDownstream, svc, ""), cfg, class, entryFired[svc]))
	}
	return out
}

// downstreamEvent — SAF: svcImpactEvent gövdesi, kendi kimliği + gölge kanıtı.
// İstek bölümü (requests) YAZILMAZ: payda giriş isteği değil, client çağrısı.
func downstreamEvent(svc string, samples []impactSample, v svcImpactVerdict, end time.Time, openStart int64, cfg chstore.MLConfig, class string, entryFired bool) chstore.MLEvent {
	ev := svcImpactEvent(svc, samples, v, end, openStart, cfg, class)
	ev.ID, ev.Detector = chstore.MLEventID(detSvcDownstream, svc, ""), detSvcDownstream
	ev.Stage = chstore.MLStageShadow
	m := evidenceMap(ev.Evidence)
	delete(m, requestsKey)
	m["measure"], m[errSourceKey] = dsMeasureRatio, "spanmetrics_client"
	m["spanKind"], m["denominator"] = "SPAN_KIND_CLIENT", "client_calls"
	m["shadow"], m["linkedService"], m["entryFired"] = true, svc, entryFired
	raw, _ := json.Marshal(m)
	ev.Evidence = string(raw)
	return ev
}
