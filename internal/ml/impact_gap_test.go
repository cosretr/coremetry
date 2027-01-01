package ml

// impact_gap_test.go — v1.0.51. Operatör: 5-6 dakikalık hata patlaması hiç
// kaydedilmedi, aynı kural geçmişe dönük koşunca P1 açıyordu. SÖZLEŞME: VM
// sorgusu düşse de kısa olay kaybolmaz; okunamayan süre "ölçülemedi" kalır.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// gapVM — dakika dakika veri; sorgu türü başına ayrı kesinti.
type gapVM struct {
	impProbeVM
	now      time.Time
	rangeBad func(now time.Time) bool // 1 dk'lık hata oranı
	routeBad bool                     // servis × route sorguları
	rtBad    func(now time.Time) bool // 1 dk'lık bucket
	slow     func(min int) bool       // yanıt süresi olayı
}

var errGapTimeout = errors.New("context deadline exceeded (Client.Timeout)")

func (f *gapVM) QueryPromQLRange(ctx context.Context, q string, from, to time.Time, step, lim int) ([]chstore.SpanMetricSeries, error) {
	if f.rangeBad != nil && f.rangeBad(f.now) {
		return nil, errGapTimeout
	}
	return f.impProbeVM.QueryPromQLRange(ctx, q, from, to, step, lim)
}

func (f *gapVM) QueryPromQLInstant(_ context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	if strings.Contains(q, ", le)") {
		if f.rtBad != nil && f.rtBad(f.now) {
			return nil, errGapTimeout
		}
		cut := "0.2"
		if f.slow != nil && strings.Contains(q, "[60s]") && f.slow(int((at.Unix()-60-f.t0.Unix())/60)) {
			cut = "2"
		}
		var out []chstore.SpanMetricSeries
		for _, le := range []string{"0.1", "0.2", "1", "2", "+Inf"} {
			n := 0.0
			if le == cut || le == "+Inf" || (cut == "0.2" && (le == "1" || le == "2")) {
				n = 600
			}
			out = append(out, chstore.SpanMetricSeries{GroupKey: []string{"service_name=orders", "le=" + le},
				Points: []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: n}}})
		}
		return out, nil
	}
	if f.routeBad {
		return nil, errGapTimeout
	}
	return []chstore.SpanMetricSeries{{GroupKey: []string{"service_name=orders", "http_route=/pay"},
		Points: []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: 2}}}}, nil
}

type gapRun struct {
	d    *TraceRED
	vm   *gapVM
	live []chstore.MLEvent
	late []chstore.MLEvent
	lost []chstore.MLMeasureGap
	cov  map[string]int64
}

// runGap — gerçek döngünün sırası sahte saatle: 5 dakikada bir tik, aradaki
// dakikalarda yoklama, yoklama ateşlerse erken tik.
func runGap(t *testing.T, vm *gapVM, d *TraceRED, from, to int, rt bool) *gapRun {
	t.Helper()
	cfg := probeCfg()
	cfg.Detectors[detSvcResponseTime] = rt
	for _, pin := range anomaly.REDFamilyPins() {
		d.labels[pin.ID] = traceFamilyLabels{at: time.Now()}
	}
	d.labels[anomaly.REDFamilyPins()[0].ID] = traceFamilyLabels{svc: "service_name", route: "http_route", status: "http_response_status_code", at: time.Now(), ok: true}
	st := &fakeTraceStore{marks: map[string]time.Time{chstore.MLSvcErrFullSinceKey: time.Unix(1, 0), chstore.MLSvcRTFullSinceKey: time.Unix(1, 0)},
		old: chstore.MLBaselineSeries{}, oldAt: time.Unix(1_799_900_000, 0)}
	for m, v := range map[string]float64{svcMeasureCount: 10, svcMeasureRatio: 0, svcMeasureP50: 150, svcMeasureP90: 190} {
		st.old[chstore.MLSeriesKey("orders", tracePart(svcRoute, m))] = repeat(v, 30)
	}
	deps := Deps{VM: vm, Backoff: newVMBackoff()}
	r := &gapRun{d: d, vm: vm}
	tick := func() {
		deps.meter = newTickMeter()
		evs, _ := d.tick(context.Background(), deps, st, cfg, vm.now)
		for _, e := range evs {
			if e.Detector == detSvcErrorRate || e.Detector == detSvcResponseTime {
				r.live = append(r.live, e)
			}
		}
		cov, lost, late := d.takeCover()
		r.cov, r.lost, r.late = cov, append(r.lost, lost...), append(r.late, late...)
	}
	for m := from; m <= to; m++ {
		vm.now = vm.t0.Add(time.Duration(m)*time.Minute + 30*time.Second)
		if m%5 == 0 {
			tick()
			continue
		}
		fired := false
		for _, p := range impactProbersOf(d) {
			if p.probeOn(cfg) {
				c, _ := p.probeImpact(context.Background(), deps, cfg, vm.now)
				fired = fired || len(c) > 0
			}
		}
		if fired {
			tick()
		}
	}
	return r
}

func burstVM(t0 time.Time, from, to int) *gapVM {
	vm := &gapVM{impProbeVM: impProbeVM{t0: t0}}
	vm.series = map[string]func(int) (float64, float64, bool){"orders": func(m int) (float64, float64, bool) {
		if m >= from && m < to {
			return 600, 120, true
		}
		return 600, 0, true
	}}
	return vm
}

func between(t0 time.Time, a, b int) func(time.Time) bool {
	return func(now time.Time) bool {
		m := now.Sub(t0).Minutes()
		return m >= float64(a) && m < float64(b)
	}
}

var gapT0 = time.Date(2026, 12, 31, 14, 0, 0, 0, time.UTC)

func atMin(m int) int64 { return gapT0.Add(time.Duration(m) * time.Minute).UnixNano() }

func TestAlarmRetryIsShort(t *testing.T) {
	for _, tc := range []struct {
		family string
		n      int
		want   time.Duration
	}{
		{"impact:http", 1, time.Minute}, {"impact:http", 2, 2 * time.Minute}, {"impact:http", 9, 2 * time.Minute},
		{"impact-rt:http", 1, time.Minute}, {"impact-rt:http", 50, 2 * time.Minute},
		{"trace:http", 1, 5 * time.Minute}, {"trace:http", 9, time.Hour}, {"impact-rt5:http", 2, 10 * time.Minute},
		{"impact-ep:http", 1, 5 * time.Minute}, {lagImpactBackoff, 1, 5 * time.Minute},
	} {
		if got := retryAfter(tc.family, tc.n); got != tc.want {
			t.Errorf("%s %d. hata: %v, beklenen %v", tc.family, tc.n, got, tc.want)
		}
	}
}

// Olay bütünüyle kesintiye düşerse gerçek saatleriyle, kapalı olarak yazılır.
func TestBurstInsideOutageIsRecorded(t *testing.T) {
	vm := burstVM(gapT0, 40, 46)
	vm.rangeBad = between(gapT0, 38, 62)
	r := runGap(t, vm, NewTraceRED(), 0, 90, false)
	if len(r.live) != 0 || len(r.late) != 1 {
		t.Fatalf("canlı %d, geçmiş %d", len(r.live), len(r.late))
	}
	e := r.late[0]
	if e.StartedAt != atMin(40) || e.LastSeen != atMin(46) || e.Stage != chstore.MLStageClosed || e.Service != "orders" || e.Observed != 0.2 {
		t.Fatalf("olay: %s - %s stage=%s %v", time.Unix(0, e.StartedAt).UTC(), time.Unix(0, e.LastSeen).UTC(), e.Stage, e.Observed)
	}
	if e.ID == chstore.MLEventID(detSvcErrorRate, "orders", "") || !strings.Contains(e.Evidence, `"redFamily"`) {
		t.Fatalf("epizot kimliği ve kayıt kanıtı gerekir: %s", e.Evidence)
	}
	if len(r.lost) != 0 {
		t.Fatalf("sonradan okunan süre ölçülemedi değildir: %v", r.lost)
	}
}

// Kesinti bittiğinde süren olay canlı açılır; başlangıcı gerçek başlangıçtır.
func TestBurstOutlivingOutageStartsEarly(t *testing.T) {
	vm := burstVM(gapT0, 40, 75)
	vm.rangeBad = between(gapT0, 38, 62)
	r := runGap(t, vm, NewTraceRED(), 0, 70, false)
	if len(r.live) == 0 || len(r.late) != 0 {
		t.Fatalf("canlı %d, geçmiş %d", len(r.live), len(r.late))
	}
	starts := map[int64]bool{}
	for _, e := range r.live {
		starts[e.StartedAt] = true
	}
	if !starts[atMin(40)] {
		t.Fatalf("başlangıç geri çekilmedi: %v", starts)
	}
}

// Uç nokta sorguları sürekli düşerken servis alarmı kendi sorgusuyla açılır.
func TestRouteTimeoutDoesNotSilenceService(t *testing.T) {
	vm := burstVM(gapT0, 40, 46)
	vm.routeBad = true
	r := runGap(t, vm, NewTraceRED(), 0, 60, false)
	if len(r.live) == 0 {
		t.Fatalf("servis alarmı sustu (geçmiş %d, not %v)", len(r.late), r.d.Unmeasured())
	}
	if first := r.live[0]; first.StartedAt != atMin(40) {
		t.Fatalf("başlangıç %s", time.Unix(0, first.StartedAt).UTC())
	}
}

// Kesintisiz akış: bir olay, tekrar yok, aralık yok; olaysız akış sessiz.
func TestNoOutageNoReplay(t *testing.T) {
	r := runGap(t, burstVM(gapT0, 40, 46), NewTraceRED(), 0, 90, false)
	if len(r.live) == 0 || len(r.late) != 0 || len(r.lost) != 0 {
		t.Fatalf("canlı %d, geçmiş %d, aralık %v", len(r.live), len(r.late), r.lost)
	}
	vm := burstVM(gapT0, 0, 0)
	vm.rangeBad = between(gapT0, 20, 50)
	if r = runGap(t, vm, NewTraceRED(), 0, 90, false); len(r.live)+len(r.late)+len(r.lost) != 0 {
		t.Fatalf("olaysız kesinti: %v %v %v", r.live, r.late, r.lost)
	}
}

// VM'de verisi de olmayan süre "ölçülemedi" kalır; tavandan uzun kesinti de.
func TestUnreadableTimeStaysUnmeasured(t *testing.T) {
	vm := burstVM(gapT0, 0, 0)
	base := vm.series["orders"]
	vm.series["orders"] = func(m int) (float64, float64, bool) {
		if m >= 40 && m < 55 {
			return 0, 0, false
		}
		return base(m)
	}
	vm.rangeBad = between(gapT0, 38, 62)
	r := runGap(t, vm, NewTraceRED(), 0, 90, false)
	if len(r.lost) != 1 || r.lost[0].From*1e9 != atMin(40) || r.lost[0].To*1e9 != atMin(55) {
		t.Fatalf("aralık: %v", r.lost)
	}
	vm = burstVM(gapT0, 0, 0)
	vm.rangeBad = between(gapT0, 30, 30+300)
	if r = runGap(t, vm, NewTraceRED(), 0, 360, false); len(r.lost) == 0 {
		t.Fatal("3 saati aşan kesintinin eski kısmı ölçülemedi kalmalı")
	}
}

// Yanıt süresi: aynı sözleşme; dakikalar tiklere bölünerek okunur.
func TestSlowBurstInsideOutageIsRecorded(t *testing.T) {
	vm := burstVM(gapT0, 0, 0)
	vm.slow = func(m int) bool { return m >= 40 && m < 46 }
	vm.rtBad = between(gapT0, 38, 62)
	r := runGap(t, vm, NewTraceRED(), 0, 100, true)
	if len(r.live) != 0 || len(r.late) != 1 {
		t.Fatalf("canlı %d, geçmiş %d, not %v", len(r.live), len(r.late), r.d.Unmeasured())
	}
	if e := r.late[0]; e.Detector != detSvcResponseTime || e.StartedAt != atMin(40) || e.LastSeen != atMin(46) {
		t.Fatalf("olay: %s %s - %s", e.Detector, time.Unix(0, e.StartedAt).UTC(), time.Unix(0, e.LastSeen).UTC())
	}
	if len(r.lost) != 0 || r.cov[detSvcResponseTime] < atMin(95)/1e9 {
		t.Fatalf("kapsam kapanmadı: %v %v", r.lost, r.cov)
	}
}

// Pod değişimi: yeni lider saklı kapsamdan başlar, arada geçen olayı yazar.
func TestNewLeaderReplaysHandover(t *testing.T) {
	vm := burstVM(gapT0, 40, 46)
	a := runGap(t, vm, NewTraceRED(), 0, 38, false)
	b := NewTraceRED()
	b.seedCover(a.cov)
	if r := runGap(t, vm, b, 55, 70, false); len(r.late) != 1 || r.late[0].StartedAt != atMin(40) {
		t.Fatalf("geçmiş olay: %v", r.late)
	}
}
