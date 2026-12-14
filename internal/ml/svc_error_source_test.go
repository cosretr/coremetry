package ml

// Regresyon — operatör raporu (2026-12-15, prod): bir Java BFF servisinde
// ~10 dk'lık patlama (saatte ~2,1K trace'in ~700'ü hatalı, "Read timed out",
// ortalama 1,7 s) Problem açmadı. HTTP sunucu histogramı 5xx görmedi (servis
// 200 / 4xx döndü); svc_error_rate yalnız ilk aileyi okuduğu için oran ~%0.
// Düzeltme: spanmetrics giriş-span kolu (svc_error_source.go) + gölge
// downstream CLIENT sinyali (svc_downstream.go). Adlar yer tutucu (svc-a).

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// armMinutes — dakika i (0..4) için istek / hata sayısı; ok=false → nokta yok.
type armMinutes func(i int) (count, errs float64, ok bool)

func flat(count, ratio float64) armMinutes {
	return func(int) (float64, float64, bool) { return count, count * ratio, true }
}

// burst — son 3 dakika (2,3,4) high, ilk ikisi low.
func burst(count, low, high float64) armMinutes {
	return func(i int) (float64, float64, bool) {
		if i >= 2 {
			return count, count * high, true
		}
		return count, count * low, true
	}
}

func addArm(a *svcAgg, fam int, svc string, f armMinutes, end int64) {
	cnt, errs := map[int64]float64{}, map[int64]float64{}
	for i := 0; i < impactWindow; i++ {
		m := end - int64(impactWindow-i)*svcImpactStepSec
		if c, e, ok := f(i); ok {
			cnt[m], errs[m] = c, e
		}
	}
	a.addMinutes(fam, "service_name", "count", minuteRows("service_name", svc, cnt), end)
	a.addMinutes(fam, "service_name", "err", minuteRows("service_name", svc, errs), end)
	a.errRan(fam)
}

func armBase(svc, countM, ratioM string, ratio float64) map[string][]float64 {
	return map[string][]float64{
		chstore.MLSeriesKey(svc, tracePart(svcRoute, ratioM)): repeat(ratio, 30),
		chstore.MLSeriesKey(svc, tracePart(svcRoute, countM)): repeat(10, 30),
	}
}

func TestSvcErrorRateSpanmetricsArm(t *testing.T) {
	if smFamIdx <= 0 {
		t.Fatalf("spanmetrics ailesi pin listesinde birincil olmamalı: %d", smFamIdx)
	}
	const svc = "svc-a"
	end := time.Date(2026, 12, 15, 0, 12, 0, 0, time.UTC)
	now := end.Add(3 * time.Minute)
	cases := []struct {
		name      string
		http, sm  armMinutes // nil = aile yok
		wantEvent bool
		wantAlt   bool // olayı spanmetrics kolu sürer
	}{
		{name: "HTTP %0 5xx, spanmetrics giriş %90 (3/5) → spanmetrics", http: flat(600, 0), sm: burst(600, 0.002, 0.9), wantEvent: true, wantAlt: true},
		{name: "spanmetrics yok → eski karar (ateş)", http: burst(600, 0.002, 0.2), wantEvent: true},
		{name: "spanmetrics yok → eski karar (sessiz)", http: flat(600, 0.002)},
		{name: "ikisi de ihlal, HTTP daha yüksek → http5xx", http: burst(600, 0.002, 0.5), sm: burst(600, 0.002, 0.3), wantEvent: true},
		{name: "ikisi de ihlal, spanmetrics daha yüksek → spanmetrics", http: burst(600, 0.002, 0.3), sm: burst(600, 0.002, 0.5), wantEvent: true, wantAlt: true},
		{name: "yük kapısı: spanmetrics %90 ama 5 istek/dk → olay yok", http: flat(5, 0), sm: burst(5, 0, 0.9)},
		{name: "spanmetrics kalıcı yüksek (kendi tabanı) → olay yok", http: flat(600, 0), sm: flat(600, 0.05)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newSvcAgg()
			if tc.http != nil {
				addArm(a, 0, svc, tc.http, end.Unix())
			}
			if tc.sm != nil {
				addArm(a, smFamIdx, svc, tc.sm, end.Unix())
			}
			minute := map[string]map[int64]float64{}
			fam := a.emit(minute)
			if fam[svc] != 0 {
				t.Fatalf("birincil aile HTTP olmalı: %d", fam[svc])
			}
			base := armBase(svc, svcMeasureCount, svcMeasureRatio, 0.002)
			smBase := 0.002
			if tc.name == "spanmetrics kalıcı yüksek (kendi tabanı) → olay yok" {
				smBase = 0.05
			}
			for k, v := range armBase(svc, svcMeasureSMCount, svcMeasureSMRatio, smBase) {
				base[k] = v
			}
			cfg := chstore.DefaultMLConfig()
			evs := NewTraceRED().svcImpactEvents(Deps{}, minute, base, end, cfg, "weekday", now)
			if got := len(evs) == 1; got != tc.wantEvent {
				t.Fatalf("olay: %d", len(evs))
			}
			if !tc.wantEvent {
				return
			}
			ev := evs[0]
			if ev.ID != chstore.MLEventID(detSvcErrorRate, svc, "") || ev.Detector != detSvcErrorRate {
				t.Fatalf("aynı olay kimliği / dedektör: %s %s", ev.ID, ev.Detector)
			}
			if svcErrAltDriven(ev) != tc.wantAlt {
				t.Fatalf("kol: alt=%v kanıt %s", svcErrAltDriven(ev), ev.Evidence)
			}
			src := evStr(evidenceMap(ev.Evidence), errSourceKey)
			if tc.wantAlt && src != errSourceSpanmetrics {
				t.Fatalf("errSource: %q", src)
			}
			if !tc.wantAlt && tc.sm == nil {
				// spanmetrics yok: olay bugünkü yolun olayıyla bayt bayt aynı
				samples := svcImpactSamples(minute, svc, end.Unix())
				v := svcImpactDecide(samples, base[chstore.MLSeriesKey(svc, tracePart(svcRoute, svcMeasureRatio))],
					base[chstore.MLSeriesKey(svc, tracePart(svcRoute, svcMeasureCount))], cfg.MinBaselineSamples, false)
				if old := svcImpactEvent(svc, samples, v, end, 0, cfg, "weekday"); !reflect.DeepEqual(old, ev) {
					t.Fatalf("eski sonuçtan farklı:\n%+v\n%+v", old, ev)
				}
			}
		})
	}
	if errSourceOf(0) != errSourceHTTP || errSourceOf(smFamIdx) != errSourceSpanmetrics || errSourceOf(1) != errSourceGRPC {
		t.Fatalf("errSourceOf: %q %q %q", errSourceOf(0), errSourceOf(smFamIdx), errSourceOf(1))
	}
}

// Tek aile spanmetrics ise ayrı kol serisi yazılmaz (birincil zaten odur);
// HTTP varken spanmetrics satırları ayrı serilere düşer.
func TestSvcAggEmitSpanmetricsSeries(t *testing.T) {
	end := time.Date(2026, 12, 15, 0, 12, 0, 0, time.UTC).Unix()
	only := newSvcAgg()
	addArm(only, smFamIdx, "svc-b", flat(100, 0.1), end)
	m := map[string]map[int64]float64{}
	only.emit(m)
	if _, ok := m[chstore.MLSeriesKey("svc-b", tracePart(svcRoute, svcMeasureSMRatio))]; ok {
		t.Fatal("tek aile spanmetrics: kol serisi yazılmamalı")
	}
	both := newSvcAgg()
	addArm(both, 0, "svc-b", flat(100, 0), end)
	addArm(both, smFamIdx, "svc-b", flat(80, 0.25), end)
	m = map[string]map[int64]float64{}
	both.emit(m)
	r := m[chstore.MLSeriesKey("svc-b", tracePart(svcRoute, svcMeasureSMRatio))]
	c := m[chstore.MLSeriesKey("svc-b", tracePart(svcRoute, svcMeasureSMCount))]
	if len(r) != impactWindow || len(c) != impactWindow {
		t.Fatalf("kol serisi: %v %v", r, c)
	}
	for _, v := range r {
		if v != 0.25 {
			t.Fatalf("oran %v", v)
		}
	}
}

// Yoklama tabanı kol tabanını da saklar (60 s yolu aynı kararı verir).
func TestCacheImpactBaseSpanmetrics(t *testing.T) {
	d := NewTraceRED()
	base := armBase("svc-a", svcMeasureCount, svcMeasureRatio, 0.002)
	for k, v := range armBase("svc-a", svcMeasureSMCount, svcMeasureSMRatio, 0.01) {
		base[k] = v
	}
	now := time.Now()
	d.cacheImpactBase(base, now)
	prim, sm, ok := d.impactBase(now, time.Minute)
	if !ok || prim["svc-a"].N != 30 || sm["svc-a"].N != 30 || sm["svc-a"].Median != 0.01 {
		t.Fatalf("taban: %v %v %v", ok, prim, sm)
	}
}

// B — gölge downstream: giriş OK, CLIENT çağrıları düşüyor → yalnız gölge
// olay; servis Problem kapısına ve grup kuralına girmez.
func TestDownstreamShadow(t *testing.T) {
	const svc = "svc-a"
	end := time.Date(2026, 12, 15, 0, 12, 0, 0, time.UTC)
	last := time.Date(2026, 12, 15, 0, 5, 0, 0, time.UTC).Unix()
	now := end.Add(2 * time.Minute)
	from := min(last, end.Unix()-impactWindow*impactStepSec)
	row := func(status string, vals map[int64]float64) chstore.SpanMetricSeries {
		r := chstore.SpanMetricSeries{GroupKey: []string{`service_name="` + svc + `"`, `status_code="` + status + `"`}}
		for m, v := range vals {
			r.Points = append(r.Points, chstore.SpanMetricPoint{Time: (m + impactStepSec) * 1e9, Value: v})
		}
		return r
	}
	cases := []struct {
		name    string
		errFrac func(i int) float64 // pencere dakikası i (0..4)
		want    bool
	}{
		{name: "client hata %80 (3/5) → gölge olay", errFrac: func(i int) float64 {
			if i >= 2 {
				return 0.8
			}
			return 0.002
		}, want: true},
		{name: "client olağan → olay yok", errFrac: func(int) float64 { return 0.002 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, bad := map[int64]float64{}, map[int64]float64{}
			for m := from; m < end.Unix(); m += impactStepSec {
				frac := 0.002
				if i := int((m - (end.Unix() - impactWindow*impactStepSec)) / impactStepSec); i >= 0 {
					frac = tc.errFrac(i)
				}
				ok[m], bad[m] = 1000*(1-frac), 1000*frac
			}
			rows := []chstore.SpanMetricSeries{row("STATUS_CODE_UNSET", ok), row(chstore.SpanMetricsErrorStatus, bad)}
			total, errs := dsMinutes(rows, "service_name", "status_code", from, end.Unix())
			out5 := map[string]map[int64]float64{}
			minute := dsSeries(total, errs, end.Unix(), last, 300, out5)
			if v := out5[chstore.MLSeriesKey(svc, tracePart(svcRoute, dsMeasureCount))][last]; v < 16.6 || v > 16.7 { // 5 × 1000 çağrı / 300 sn
				t.Fatalf("5 dk taban count (çağrı/sn): %v", v)
			}
			base := armBase(svc, dsMeasureCount, dsMeasureRatio, 0.002)
			// giriş kolu sessiz: aynı tikte svc_error_rate olayı yok
			evs := NewTraceRED().downstreamEvents(Deps{}, minute, base, nil, end, chstore.DefaultMLConfig(), "weekday", now)
			if (len(evs) == 1) != tc.want {
				t.Fatalf("olay: %d", len(evs))
			}
			if !tc.want {
				return
			}
			ev := evs[0]
			if ev.Detector != detSvcDownstream || ev.ID != chstore.MLEventID(detSvcDownstream, svc, "") || ev.Stage != chstore.MLStageShadow {
				t.Fatalf("olay: %+v", ev)
			}
			var m map[string]any
			_ = json.Unmarshal([]byte(ev.Evidence), &m)
			if m["shadow"] != true || m["linkedService"] != svc || m["entryFired"] != false || m[errSourceKey] != "spanmetrics_client" {
				t.Fatalf("kanıt: %s", ev.Evidence)
			}
			if _, has := m[requestsKey]; has {
				t.Fatal("istek bölümü yazılmamalı (payda client çağrısı)")
			}
			// Problem yolu yok: servis kapısı dışında, grup kuralından dışlanır
			if isSvcDetector(ev.Detector) || !groupExcluded(ev) {
				t.Fatal("gölge olay Problem yoluna girmemeli")
			}
		})
	}
	if q := downstreamQuery("traces_span_metrics_duration_seconds", "service_name", "status_code"); !strings.Contains(q, `span_kind="SPAN_KIND_CLIENT"`) || strings.Contains(q, "SPAN_KIND_SERVER") {
		t.Fatalf("sorgu: %s", q)
	}
}
