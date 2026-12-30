package ml

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// Prod 2026-12: bir ailenin pahalı sorgusu her tik düşünce öteki aileler de
// ölçülmüyordu; ucuz count başarısı backoff'u sıfırladığı için hiç geçmiyordu.
func TestFamilyFailureIsIsolated(t *testing.T) {
	ctx, now := context.Background(), time.Unix(1_800_000_000, 0)
	pins := anomaly.REDFamilyPins()
	vm := &probeVM{qErrFor: "BUYUK_P95"}
	deps := Deps{VM: vm, Backoff: newVMBackoff(), meter: newTickMeter()}
	run := func(pin anomaly.REDFamilyPin, p95 string, at time.Time) (string, famMiss, error) {
		var got []string
		m, err := runFamilyQueries(ctx, deps, pin, []famMeasureQuery{{"c", "count"}, {"e", "err"}, {p95, "p95"}, {"s", "slow"}}, at, at,
			func(q famMeasureQuery, _ []chstore.SpanMetricSeries) { got = append(got, q.measure) }, nil)
		return strings.Join(got, ","), m, err
	}

	got, miss, err := run(pins[0], "BUYUK_P95", now)
	if got != "count,err,slow" || miss["p95"] == "" || len(miss) != 1 || err == nil {
		t.Fatalf("yalnız p95 düşmeli: ölçülen=%s miss=%v err=%v", got, miss, err)
	}
	if got, miss, err := run(pins[1], "p", now); got != "count,err,p95,slow" || len(miss) != 0 || err != nil {
		t.Fatalf("öteki aile etkilenmemeli: %s %v %v", got, miss, err)
	}
	// 5 dk sonraki tik yeniden dener ve düşer; count başarısı sayacı sıfırlamadığı
	// için bekleme büyür: 10. dakikada p95 VM'e gitmez, atlama aileyi kör saymaz.
	run(pins[0], "BUYUK_P95", now.Add(5*time.Minute))
	n := vm.calls.Load()
	_, miss, err = run(pins[0], "BUYUK_P95", now.Add(10*time.Minute))
	if vm.calls.Load()-n != 3 || miss["p95"] != errFamWaiting.Error() || err != nil {
		t.Fatalf("p95 beklemede olmalı: sorgu=%d miss=%v err=%v", vm.calls.Load()-n, miss, err)
	}
	if deps.meter.wasSkipped() {
		t.Fatal("ölçü atlaması bütün dedektörü kör işaretlememeli")
	}

	// count düşerse ailenin kalanı sorulmaz.
	vm.qErrFor = "c"
	if got, miss, _ := run(pins[2], "p", now); got != "" || miss["count"] == "" {
		t.Fatalf("count'suz aile yargılanmaz: %s %v", got, miss)
	}
}

// Ölçülemeyen ailenin açık koşusu tutulur, öteki ailelerinki normal kapanır.
func TestFamilyMissRunBlindAndNotes(t *testing.T) {
	d := NewTraceRED()
	ev := func(det, fam string) chstore.MLEvent {
		return chstore.MLEvent{Detector: det, Evidence: `{"redFamily":"` + fam + `"}`}
	}
	if d.runBlind(ev(detOpLatency, "http")) || d.Unmeasured() != nil {
		t.Fatal("eksik yokken kör / not olmamalı")
	}
	d.setFamMiss(map[string]famMiss{"http": {"p95": "timeout"}})
	for _, c := range []struct {
		det, fam string
		want     bool
	}{{detOpLatency, "http", true}, {detOpLatency, "grpc_legacy", false}, {detOpErrorRate, "http", false}, {detThroughputDrop, "http", false}, {detEndpointImpact, "http", false}, {detSvcDownstream, "http", false}} {
		if got := d.runBlind(ev(c.det, c.fam)); got != c.want {
			t.Errorf("runBlind(%s, %s) = %v", c.det, c.fam, got)
		}
	}
	n := d.Unmeasured()
	if !strings.Contains(n[detOpLatency], "HTTP p95: timeout") || n[detThroughputDrop] != "" {
		t.Fatalf("not yalnız etkilenen dedektörde: %v", n)
	}

	p := NewTracePods()
	p.miss = map[string]string{"spanmetrics": "timeout"}
	pod := func(fam string) chstore.MLEvent {
		return chstore.MLEvent{Detector: detTracePodOutlier, Evidence: `{"family":"` + fam + `"}`}
	}
	if !p.runBlind(pod("spanmetrics")) || p.runBlind(pod("http")) {
		t.Fatal("pod koşusu yalnız kendi ailesi düşünce tutulur")
	}
	m := NewMetricML()
	m.setMiss(map[string]metricMiss{"metric_http_client": {why: map[string]string{"client_p95": "422"}, partial: true}, detMetricKafka: {why: map[string]string{kafkaLagExprID: "x"}}})
	for _, c := range []struct {
		det, code string
		want      bool
	}{{"metric_http_client", "metric_http_client|client_p95", true}, {"metric_http_client", "metric_http_client|client_5xx", false},
		{"metric_http_client", "", true}, {"metric_jvm", "metric_jvm|heap", false}, {detMetricKafka, kafkaTopicPart("orders|v1"), true}} {
		if got := m.runBlind(chstore.MLEvent{Detector: c.det, Code: c.code}); got != c.want {
			t.Errorf("metrik runBlind(%s, %s) = %v", c.det, c.code, got)
		}
	}
	if n := m.Unmeasured(); n["metric_http_client"] != "kısmen ölçülüyor: client_p95: 422" || !strings.HasPrefix(n[detMetricKafka], "ölçülemedi: ") {
		t.Fatalf("metrik notu: %v", n)
	}
}

// Tek histogram kovası kadar fark (5 → 10 ms) pod aykırısı değildir.
func TestLatencyOutliersMinGap(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	if got := latencyOutliers([]podLatency{{"a", 5}, {"b", 5}, {"c", 5}, {"d", 10}}, cfg); len(got) != 0 {
		t.Fatalf("5 ms fark olay olmamalı: %+v", got)
	}
	if got := latencyOutliers([]podLatency{{"a", 5}, {"b", 5}, {"c", 5}, {"d", 60}}, cfg); len(got) != 1 {
		t.Fatalf("55 ms fark olay olmalı: %+v", got)
	}
}

// p95 beklemedeyken aynı ailenin 5xx ifadesi sorulur; ucuz ifadenin başarısı
// pahalı ifadenin sayacını sıfırlamaz.
func TestMetricBackoffPerExpr(t *testing.T) {
	bo, now := newVMBackoff(), time.Unix(1_800_000_000, 0)
	bad, good := metricBackoffKey("metric_http_client", "client_p95"), metricBackoffKey("metric_http_client", "client_5xx")
	deps := Deps{VM: &probeVM{qErrFor: "P95"}, Backoff: bo}
	at, asked := now, 0
	for i := 0; i < 6; i++ {
		if _, skip, _ := vmInstant(context.Background(), deps, bad, "P95", at, at); !skip {
			asked++
		}
		if _, skip, err := vmInstant(context.Background(), deps, good, "5xx", at, at); skip || err != nil {
			t.Fatalf("tik %d: 5xx sorulmalı (skip=%v err=%v)", i, skip, err)
		}
		at = at.Add(5 * time.Minute)
	}
	if asked >= 6 {
		t.Fatalf("p95 beklemesi büyümeli, %d kez soruldu", asked)
	}
}

// Tik düzeyi: p95 her sorguda düşse de MetricML 5xx ifadesini sorar.
func TestMetricTickAsksSiblingExpr(t *testing.T) {
	vm := &countVM{probeVM: probeVM{qErrFor: "histogram_quantile"}}
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled, cfg.Detectors = true, map[string]bool{}
	for _, fam := range chstore.MLMetricDetectorNames {
		cfg.Detectors[fam] = fam == "metric_http_client"
	}
	d, deps, now := NewMetricML(), Deps{VM: vm, Backoff: newVMBackoff()}, time.Unix(1_800_000_000, 0)
	for i := 0; i < 3; i++ {
		// Seri dönmediği için tik hata verir; aranan yalnız sorulan ifadeler.
		if _, err := d.Tick(context.Background(), deps, cfg, now.Add(time.Duration(i)*5*time.Minute)); err == nil {
			t.Fatal("hiç seri yokken düşen ifade tik hatası olmalı")
		}
	}
	if vm.other < 3 {
		t.Fatalf("p95 dışındaki ifade her tikte sorulmalı, %d", vm.other)
	}
}

type countVM struct {
	probeVM
	other int
}

func (f *countVM) QueryPromQLInstant(ctx context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	if !strings.Contains(q, "histogram_quantile") {
		f.other++
	}
	return f.probeVM.QueryPromQLInstant(ctx, q, at)
}

// Uç nokta penceresi ölçülemeyen ailenin açık koşusu "banda döndü" diye
// kapanmaz: count düşerse o aile ve sonrakiler, yüzdelik düşerse yalnız o aile.
func TestEndpointRunBlind(t *testing.T) {
	pins := anomaly.REDFamilyPins()
	fl := traceFamilyLabels{svc: "service_name", route: "http_route", status: "http_response_status_code", ok: true}
	fams := []impFam{{idx: 0, pin: pins[0], fl: fl}, {idx: 1, pin: pins[1], fl: fl}}
	now := time.Unix(1_800_000_000, 0)
	want := map[epKey]bool{{"checkout", "POST /pay"}: true}
	ev := func(det, fam string) chstore.MLEvent {
		return chstore.MLEvent{Detector: det, Evidence: `{"redFamily":"` + fam + `"}`}
	}
	run := func(failOn string) *TraceRED {
		d := NewTraceRED()
		w, _ := d.epMinutes(context.Background(), Deps{VM: &probeVM{qErrFor: failOn}}, fams, want, now, now)
		d.setEPBlind(w, fams)
		return d
	}
	if d := run(""); d.runBlind(ev(detEndpointImpact, pins[0].ID)) || d.runBlind(ev(detEndpointImpact, "")) {
		t.Fatal("ölçülen aile kör sayılmamalı")
	}
	if d := run("sum by"); !d.runBlind(ev(detEndpointImpact, pins[0].ID)) || !d.runBlind(ev(detEndpointImpact, pins[1].ID)) || !d.runBlind(ev(detEndpointImpact, "")) {
		t.Fatal("count düşünce o aile ve sonrakiler tutulmalı")
	}
	d := run(REDDiscoveryMetric(pins[1]))
	if d.runBlind(ev(detEndpointImpact, pins[0].ID)) || !d.runBlind(ev(detEndpointImpact, pins[1].ID)) {
		t.Fatalf("yalnız düşen aile tutulmalı: %v", d.epBlind)
	}
}

// Etiket keşfi düşen aile "etiket yok" diye bir saat susmaz: not düşer, açık
// koşusu tutulur, bayat ama iyi keşif sürer; sonraki tik yeniden dener.
func TestDiscoveryFailureHoldsRuns(t *testing.T) {
	ctx, now, pin := context.Background(), time.Now(), anomaly.REDFamilyPins()[0]
	vm := &probeVM{labErr: map[string]error{REDDiscoveryMetric(pin): errors.New("422")}}
	d := NewTracePods()
	if l := d.famLabels(ctx, Deps{VM: vm}, pin, now, now); l.ok || l.err == "" || len(d.labels) != 0 {
		t.Fatalf("hata saklanmamalı: %+v", l)
	}
	d.labels[pin.ID] = podFamLabels{svc: "s", pod: "p", ok: true, at: now.Add(-2 * time.Hour)}
	if l := d.famLabels(ctx, Deps{VM: vm}, pin, now, now); !l.ok || l.pod != "p" {
		t.Fatalf("bayat iyi keşif sürmeli: %+v", l)
	}
	r := NewTraceRED()
	r.setFamMiss(map[string]famMiss{"http": {missDiscovery: "422"}})
	for _, det := range []string{detOpLatency, detThroughputDrop, detSvcErrorRate, detSvcResponseTime, detEndpointImpact} {
		if !r.runBlind(chstore.MLEvent{Detector: det, Evidence: `{"redFamily":"http"}`}) || r.runBlind(chstore.MLEvent{Detector: det, Evidence: `{"redFamily":"spanmetrics"}`}) {
			t.Errorf("%s: yalnız keşfi düşen ailenin koşusu tutulmalı", det)
		}
	}
}

// Bütün ailelerin count'u beklemedeyken tik "temiz" sayılmaz (Store'a gitmez).
func TestTraceREDAllWaitingIsError(t *testing.T) {
	d, bo, now := NewTraceRED(), newVMBackoff(), time.Now()
	for _, pin := range anomaly.REDFamilyPins() {
		d.labels[pin.ID] = traceFamilyLabels{svc: "s", route: "r", status: "c", ok: true, at: now}
		bo.fail(traceBackoffKey(pin.ID, "count"), errors.New("timeout"), now)
	}
	if _, err := d.Tick(context.Background(), Deps{VM: &probeVM{}, Backoff: bo}, chstore.DefaultMLConfig(), now.Add(time.Second)); !errors.Is(err, errFamWaiting) {
		t.Fatalf("bekleme hatası beklenir: %v", err)
	}
}

// Bir ailenin keşif hatası, öteki ailenin düşen ölçüsünü nottan silmez.
func TestDiscoveryNoteKeepsMissNote(t *testing.T) {
	d := NewTraceRED()
	d.discErr = map[string]string{"grpc_legacy": "keşif 422"}
	d.setFamMiss(map[string]famMiss{"http": {"p95": "timeout"}})
	n := d.Unmeasured()[detOpLatency]
	if !strings.Contains(n, "keşif 422") || !strings.Contains(n, "HTTP p95: timeout") {
		t.Fatalf("iki neden de görünmeli: %q", n)
	}
}

// Topic seçimi beklemedeyken asıl lag sorgusu yine sorulur.
func TestKafkaTopicSelectionBackoffKeepsLag(t *testing.T) {
	d, bo, now := NewMetricML(), newVMBackoff(), time.Unix(1_800_000_000, 0)
	bo.fail(metricBackoffKey(detMetricKafka, kafkaLagExprID+":topicsel"), errors.New("timeout"), now)
	vm := &probeVM{}
	_, _, skip, err := d.kafkaTopicSeries(context.Background(), Deps{VM: vm, Backoff: bo}, chstore.DefaultMLConfig(), "service_name", now, now.Add(time.Second))
	if skip || err != nil || vm.calls.Load() != 1 {
		t.Fatalf("lag sorulmalı: skip=%v err=%v sorgu=%d", skip, err, vm.calls.Load())
	}
}
