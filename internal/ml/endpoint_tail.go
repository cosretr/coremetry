package ml

// endpoint_tail.go — v0.10.2590 (spec docs/plans/spec-impact-tail-4xx.md,
// operatör onayı 2026-12-06: route seçimi "ihlali olan her route aday",
// 4xx'te yalnız 404 hariç, yavaş eşiği SlowRequestSec, yalnız uç nokta düzeyi).
//
// Uç nokta etki kuralının iki GÖLGE ölçüsü:
//   - slow_share: SlowRequestSec'i aşan istek payı (histogram_share'in tersi).
//     Medyan / p90'ın görmediği "isteklerin küçük bir kısmı çok yavaş"
//     (zaman aşımı) durumu — prod login 2026-12-06 03:35.
//   - ratio_4xx: 4xx (404 hariç) istek payı — prod login 4xx patlaması.
//
// Kural mevcut etki kuralının aynısı: 1 dk örnek, son 5 dakikanın en az
// 3'ünde ihlal (en yeni dahil), 5 dk HAVUZ değeri de eşiğin üstünde
// (impactDecidePooled), dakikada ≥ 10 istek, pencerede ≥ tailMinAffected
// etkilenen istek. Taban: slow_share için op_latency'nin 5 dk `<route>|slow`
// serisi; ratio_4xx için `<route>|4xx_ratio` (tail4xxSeries yazar). Taban
// örneği MinBaselineSamples'ın altındayken taban 0 (yalnız mutlak eşik).
//
// Aday: tabanlı ilk-K DEĞİL — penceresinde yükü geçen HER route (operatör
// kararı 1; düşük trafikli login route'u ilk-10'a girmiyordu), toplam
// tailCandCap. Olay HER ZAMAN gölge: servis kapısı (svc_shadow) bu dedektörü
// tanımaz, grup kapısı dışlar (groupExcluded) → Problem / bildirim yok.
// Canlıya geçiş ayrı dilim (operatör kararı).
//
// Sorgu: HTTP ailesi başına tik başına 3 aralık sorgusu (son 5 dk, 60 sn adım):
// istek, 4xx, yavaş pay. Havuz değerleri dakika sayımlarından (ek sorgu yok).

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	detEndpointTail = "endpoint_tail"
	tailPartSlow    = "slow"      // op_latency'nin 5 dk serisi (yavaş istek ORANI)
	tailPart4xx     = "4xx_ratio" // tail4xxSeries
	tailMinAffected = 30          // pencerede asgari etkilenen istek (yavaş ya da 4xx)
	tailCandCap     = 2000
	// tail4xxRe — 4xx, 404 HARİÇ (operatör kararı 2: tarayıcı / yanlış URL gürültüsü).
	tail4xxRe = "40[0-35-9]|4[1-9][0-9]"
)

// tailMeasure — gölge ölçü tanımı.
type tailMeasure struct {
	kind impactKind
	part string // taban serisi
}

var tailMeasures = [2]tailMeasure{{impactSlowShare, tailPartSlow}, {impact4xxRatio, tailPart4xx}}

// tailMinute — bir uç noktanın bir dakikası.
type tailMinute struct {
	count, slow, c4xx float64
	ok                bool
}

// tailQueries — SAF: aile için üç aralık sorgusu (dakikalık artış / pay).
func tailQueries(f impFam, slowSec float64) (count, c4xx, slowShare string) {
	by := fmt.Sprintf("%s, %s", f.fl.svc, f.fl.route)
	count = fmt.Sprintf("sum by (%s) (increase(%s[60s]))", by, redSel(f.pin, partCount))
	c4xx = fmt.Sprintf("sum by (%s) (increase(%s[60s]))", by, redSel(f.pin, partCount, mRe(f.fl.status, tail4xxRe)))
	slowShare = fmt.Sprintf("histogram_share(%g, sum by (%s, le) (increase(%s[60s])))", pinSlowLe(f.pin, slowSec), by, redSel(f.pin, partBucket))
	return
}

// tailWindow — SAF: aralık sonuçları → uç nokta × 5 dakika. slowShare
// "≤ eşik" payıdır; yavaş sayı = count × (1 − pay).
func tailWindow(f impFam, end time.Time, count, c4xx, share []chstore.SpanMetricSeries) map[epKey]*[impactWindow]tailMinute {
	first := end.Unix() - int64(impactWindow-1)*impactStepSec                    // ilk noktanın zamanı (dakika sonu)
	idx := func(tNs int64) int { return int((tNs/1e9 - first) / impactStepSec) } // nokta zamanı unix ns
	out := map[epKey]*[impactWindow]tailMinute{}
	get := func(gk []string) (*[impactWindow]tailMinute, bool) {
		l := groupKeyLabels(gk)
		k := epKey{l[f.fl.svc], l[f.fl.route]}
		if k.svc == "" || k.route == "" {
			return nil, false
		}
		w := out[k]
		if w == nil {
			w = &[impactWindow]tailMinute{}
			out[k] = w
		}
		return w, true
	}
	for _, r := range count {
		w, ok := get(r.GroupKey)
		if !ok {
			continue
		}
		for _, p := range r.Points {
			if i := idx(p.Time); i >= 0 && i < impactWindow && !math.IsNaN(p.Value) && p.Value >= 0 {
				w[i].count, w[i].ok = p.Value, true
			}
		}
	}
	for _, r := range c4xx {
		w, ok := get(r.GroupKey)
		if !ok {
			continue
		}
		for _, p := range r.Points {
			if i := idx(p.Time); i >= 0 && i < impactWindow && !math.IsNaN(p.Value) && p.Value >= 0 {
				w[i].c4xx = p.Value
			}
		}
	}
	for _, r := range share {
		w, ok := get(r.GroupKey)
		if !ok {
			continue
		}
		for _, p := range r.Points {
			if i := idx(p.Time); i >= 0 && i < impactWindow && !math.IsNaN(p.Value) {
				w[i].slow = w[i].count * math.Max(0, 1-p.Value)
			}
		}
	}
	return out
}

// tailCandidates — SAF: penceresinde ≥ impactViolations dakika yükü geçen
// uç noktalar, toplam istek azalan, en çok tailCandCap.
func tailCandidates(w map[epKey]*[impactWindow]tailMinute, minLoad float64) []epKey {
	type kv struct {
		k   epKey
		sum float64
	}
	var xs []kv
	for k, m := range w {
		loaded, sum := 0, 0.0
		for _, x := range m {
			if x.ok && x.count >= minLoad {
				loaded++
			}
			sum += x.count
		}
		if loaded >= impactViolations {
			xs = append(xs, kv{k, sum})
		}
	}
	sort.Slice(xs, func(i, j int) bool {
		if xs[i].sum != xs[j].sum {
			return xs[i].sum > xs[j].sum
		}
		return xs[i].k.svc+xs[i].k.route < xs[j].k.svc+xs[j].k.route
	})
	if len(xs) > tailCandCap {
		xs = xs[:tailCandCap]
	}
	out := make([]epKey, len(xs))
	for i, x := range xs {
		out[i] = x.k
	}
	return out
}

// tailSamples — SAF: ölçü i için dakika örnekleri, havuz ve etkilenen istek.
func tailSamples(m *[impactWindow]tailMinute, i int) (s []impactSample, pool impactPool, affected float64) {
	s = make([]impactSample, impactWindow)
	var calls, hit float64
	for j, x := range m {
		num := x.slow
		if i == 1 {
			num = x.c4xx
		}
		if x.ok && x.count > 0 {
			s[j] = impactSample{Value: num / x.count, Load: x.count, OK: true}
			calls += x.count
			hit += num
		}
	}
	if calls > 0 {
		pool = impactPool{Value: hit / calls, Calls: calls, OK: true}
	}
	return s, pool, hit
}

// tailBase — SAF: 5 dk taban serisinin medyanı; örnek azsa 0 (mutlak eşik).
func tailBase(xs []float64, minSamples int) (median float64, n int) {
	if len(xs) < minSamples {
		return 0, len(xs)
	}
	ys := append([]float64(nil), xs...)
	sort.Float64s(ys)
	return ys[len(ys)/2], len(ys)
}

// tailDecision — SAF: bir uç noktanın ölçü kararı.
type tailDecision struct {
	Measure  tailMeasure
	V        impactVerdict
	Samples  []impactSample
	Pool     impactPool
	Affected float64
	Base     float64
	BaseN    int
}

// tailDecide — SAF: iki ölçüden ateşleyeni (ya da açık koşuyu sürdüreni)
// seçer; ikisi de ateşlerse oran / taban büyük olan. ok=false: olay yok.
func tailDecide(m *[impactWindow]tailMinute, base map[string][]float64, k epKey, minSamples int, open bool) (tailDecision, bool) {
	var best tailDecision
	found := false
	for i, tm := range tailMeasures {
		s, pool, aff := tailSamples(m, i)
		b, n := tailBase(base[chstore.MLSeriesKey(k.svc, tracePart(k.route, tm.part))], minSamples)
		v := impactDecidePooled(tm.kind, s, b, pool)
		if v.Fire && aff < tailMinAffected {
			v.Fire = false
		}
		if !impactEmit(v, open) {
			continue
		}
		d := tailDecision{Measure: tm, V: v, Samples: s, Pool: pool, Affected: aff, Base: b, BaseN: n}
		if !found || (d.V.Fire && !best.V.Fire) || (d.V.Fire == best.V.Fire && d.V.Observed/math.Max(d.V.Threshold, 1e-9) > best.V.Observed/math.Max(best.V.Threshold, 1e-9)) {
			best, found = d, true
		}
	}
	return best, found
}

// tailEvent — SAF: GÖLGE olay (Stage shadow; svc_shadow / grup kapısı tanımaz).
func tailEvent(k epKey, d tailDecision, end time.Time, openStart int64, cfg chstore.MLConfig, class string) chstore.MLEvent {
	vals := make([]any, impactWindow)
	loads := make([]float64, impactWindow)
	for j, x := range d.Samples {
		loads[j] = x.Load
		if x.OK {
			vals[j] = x.Value
		}
	}
	ev := map[string]any{"source": "vm", "route": k.route, "dayClass": class, "baselineDays": cfg.BaselineDays, "unit": "ratio",
		"measure": string(d.Measure.kind), "rule": "impact", "shadowOnly": true, "fired": d.V.Fire,
		"threshold": d.V.Threshold, "violations": d.V.Violations, "window": impactWindow, "minViolations": impactViolations,
		"minLoad": impactRules[d.Measure.kind].MinLoad, "sampleSec": impactStepSec, "values": vals, "loads": loads,
		"pooled": true, "latest": d.V.Latest, "peak": d.V.Peak, "calls5m": d.Pool.Calls, "affected5m": math.Round(d.Affected),
		"minAffected": tailMinAffected, "baseSamples": d.BaseN}
	if d.Measure.kind == impactSlowShare {
		ev["slowSec"] = cfg.SlowRequestSec
	} else {
		ev["excludedCodes"] = []string{"404"}
	}
	raw, _ := json.Marshal(ev)
	return chstore.MLEvent{
		ID: chstore.MLEventID(detEndpointTail, k.svc, k.route+"|"+string(d.Measure.kind)), Detector: detEndpointTail,
		Signal: chstore.MLSignalTrace, Stage: chstore.MLStageShadow, Service: k.svc, Code: k.route,
		StartedAt: impactRunStart(end, impactWindow, d.V.Onset, openStart), LastSeen: end.UnixNano(), WindowSec: uint32(cfg.BucketSec),
		Baseline: d.Base, Observed: d.V.Observed, Score: math.Min(1, d.V.Observed/math.Max(d.V.Threshold, 1e-9)/4), Direction: "up", Evidence: string(raw),
	}
}

// tailTick — gölge geçişi (epTick'ten sonra; yalnız HTTP aileleri).
func (d *TraceRED) tailTick(ctx context.Context, deps Deps, fams []impFam, base map[string][]float64, end time.Time, cfg chstore.MLConfig, class string, now time.Time) []chstore.MLEvent {
	from := end.Add(-time.Duration(impactWindow-1) * impactStepSec * time.Second)
	var out []chstore.MLEvent
	var firstErr error
	blind := false
	for _, f := range fams {
		if f.pin.ID != "http" || f.fl.status == "" {
			continue // 4xx ve yavaş pay HTTP kavramı; gRPC ayrı
		}
		cq, q4, sq := tailQueries(f, cfg.SlowRequestSec)
		fam := "tail:" + f.pin.ID
		cnt, skip, err := vmRange(ctx, deps, fam, cq, from, end, impactStepSec, now)
		if skip || err != nil {
			firstErr, blind = firstNonNil(firstErr, err), true
			continue
		}
		c4, skip4, err4 := vmRange(ctx, deps, fam, q4, from, end, impactStepSec, now)
		sh, skipS, errS := vmRange(ctx, deps, fam, sq, from, end, impactStepSec, now)
		firstErr = firstNonNil(firstNonNil(firstErr, err4), errS)
		blind = blind || skip4 || skipS || err4 != nil || errS != nil
		w := tailWindow(f, end, cnt, c4, sh)
		for _, k := range tailCandidates(w, impactRules[impactSlowShare].MinLoad) {
			open := deps.extends(detEndpointTail, k.svc, k.route)
			dec, ok := tailDecide(w[k], base, k, cfg.MinBaselineSamples, open)
			if !ok || !(open || d.dayCap(detEndpointTail, cfg, now)) {
				continue
			}
			ev := tailEvent(k, dec, end, deps.startedAt(detEndpointTail, k.svc, k.route), cfg, class)
			ev.Evidence = mergeEvidence(ev.Evidence, map[string]any{"redFamily": f.pin.ID, "svcLabel": f.fl.svc, "routeLabel": f.fl.route, "statusLabel": f.fl.status})
			out = append(out, ev)
		}
	}
	d.setShadowBlind(&d.tailBlind, blind)
	d.mu.Lock()
	if firstErr != nil {
		d.tailNote = "kısmen ölçülüyor: " + truncRunes(firstErr.Error(), 160)
	} else {
		d.tailNote = ""
	}
	d.mu.Unlock()
	return out
}

// tail4xxSeries — 5 dk taban serisi `<route>|4xx_ratio` (ratio_4xx tabanı):
// HTTP ailesi başına 1 anlık sorgu; route kümesi zaten tavanlı `series`'in
// count serileri (yeni kardinalite yok). 4xx satırı olmayan route 0 yazılır
// (taban "normalde yok"u öğrensin). Yazım `out`'a (rtSeries; route tavanını
// etkilemez).
func tail4xxSeries(ctx context.Context, deps Deps, fams []impFam, series map[string]map[int64]float64, at time.Time, bucket int64, bucketSec int, out map[string]map[int64]float64, now time.Time) error {
	var firstErr error
	for _, f := range fams {
		if f.pin.ID != "http" || f.fl.status == "" {
			continue
		}
		q := fmt.Sprintf("sum by (%s, %s) (rate(%s[%ds]))", f.fl.svc, f.fl.route, redSel(f.pin, partCount, mRe(f.fl.status, tail4xxRe)), bucketSec)
		rows, skip, err := vmInstant(ctx, deps, "tail4xx:"+f.pin.ID, q, at, now)
		if skip || err != nil {
			firstErr = firstNonNil(firstErr, err)
			continue
		}
		r4 := map[epKey]float64{}
		for _, r := range rows {
			l := groupKeyLabels(r.GroupKey)
			if v, ok := instantValue(r); ok {
				r4[epKey{l[f.fl.svc], l[f.fl.route]}] = v
			}
		}
		for k, byB := range series {
			svc, part, _ := strings.Cut(k, "\x00")
			route, m := splitTracePart(part)
			if m != "count" || route == "" {
				continue
			}
			if c := byB[bucket]; c > 0 {
				key := chstore.MLSeriesKey(svc, tracePart(route, tailPart4xx))
				if out[key] == nil {
					out[key] = map[int64]float64{}
				}
				out[key][bucket] = r4[epKey{svc, route}] / c
			}
		}
	}
	return firstErr
}
