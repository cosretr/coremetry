package ml

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// cutVM — 1.000'den çok servis: düz okuma sessizce keser ve sayılır (v1.0.29).
type cutVM struct {
	fakeVM
	n     int
	plain int
}

func (f *cutVM) MetricLabelMap() vmetrics.LabelMap { return vmetrics.LabelMap{Service: "service_name"} }

func (f *cutVM) rows(at time.Time) []chstore.SpanMetricSeries {
	out := make([]chstore.SpanMetricSeries, f.n)
	for i := range out {
		out[i] = chstore.SpanMetricSeries{GroupKey: []string{fmt.Sprintf(`service_name="svc-%05d"`, i)},
			Points: []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: 5000}}}
	}
	return out
}

func (f *cutVM) upTo(at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	r := f.rows(at)
	n := min(len(r), limit)
	return r[:n], n < len(r), nil
}

func (f *cutVM) QueryPromQLInstant(_ context.Context, _ string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	f.plain++
	r, _, _ := f.upTo(at, promapi.MaxSeriesParsed)
	return r, nil
}
func (f *cutVM) QueryPromQLRange(_ context.Context, _ string, from, _ time.Time, _, _ int) ([]chstore.SpanMetricSeries, error) {
	f.plain++
	r, _, _ := f.upTo(from, promapi.MaxSeriesParsed)
	return r, nil
}
func (f *cutVM) QueryPromQLInstantUpTo(_ context.Context, _ string, at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	return f.upTo(at, limit)
}
func (f *cutVM) QueryPromQLRangeUpTo(_ context.Context, _ string, from, _ time.Time, _, _, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	return f.upTo(from, limit)
}

// Servis başına satır okuyan metrik aileleri 1.000 servisten sonrasını da görür.
func TestMetricReadsWholeFleet(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	vm := &cutVM{n: 1400}
	deps := Deps{VM: vm, Backoff: newVMBackoff()}
	rows, _, err := vmInstantWhole(context.Background(), deps, "m", "x", now, now)
	if err != nil || len(rows) != 1400 {
		t.Fatalf("satır=%d err=%v", len(rows), err)
	}
	vol := metricVolume(context.Background(), deps, plannedExpr{family: "metric_http_client", id: "client_p95", vol: "v"}, "service_name", now, now)
	if belowMinVolume(vol, "svc-01399") {
		t.Error("1.000. sıradan sonraki servis hacim kapısına takıldı")
	}
	lag, err := NewMetricML().lagMinutes(context.Background(), deps, lagQuery{expr: "x", svcLabel: "service_name"}, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(lag) == promapi.MaxSeriesParsed {
		t.Error("lag satırları 1.000'de kesildi")
	}
	if vm.plain != 0 {
		t.Errorf("sessizce kesen okuma %d kez kullanıldı", vm.plain)
	}
	// Tavanı da aşan cevap ölçü değildir.
	vm.n = svcSeriesCap + 1
	if _, _, err := vmInstantWhole(context.Background(), deps, "m", "x", now, now); !errors.Is(err, promapi.ErrTooLarge) {
		t.Errorf("kesik cevap hata vermeli: %v", err)
	}
}

// Geçmiş doldurma: count / err cevabı kesildiyse servis hata oranı tabanı yazılmaz.
func TestTraceBackfillSkipsSvcBaseWhenCut(t *testing.T) {
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, istanbul)
	pin := anomaly.REDFamilyPins()[0]
	for _, tc := range []struct {
		n    int
		want bool
	}{{3, true}, {promapi.MaxSeriesParsed, false}} {
		cfg := chstore.DefaultMLConfig()
		cfg.Enabled = true
		cfg.Detectors[detSvcErrorRate] = true
		vm := &cutRouteVM{cutVM: cutVM{n: tc.n}, metric: REDDiscoveryMetric(pin), labels: []string{"service_name", "http_route", "http_response_status_code", "le"}}
		src := traceBackfillSource{r: vmRanger{vm: vm, live: newVMBackoff(), own: newVMBackoff(), step: 300}, cfg: cfg}
		rows, err := src.fetch(context.Background(), day, day.Add(24*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		got := false
		for _, r := range rows {
			got = got || r.Part == "*|svc_err_ratio"
		}
		if got != tc.want {
			t.Errorf("%d seri: servis tabanı yazıldı=%v, beklenen %v", tc.n, got, tc.want)
		}
	}
}

type cutRouteVM struct {
	cutVM
	metric string
	labels []string
	small  string // bu adı taşıyan sorgu tek satır döner
	seen   int
}

func (f *cutRouteVM) MetricLabelNamesIn(_ context.Context, m string, _, _ time.Time) ([]string, bool, error) {
	if m == f.metric {
		return f.labels, false, nil
	}
	return nil, false, nil
}

// Kesilen ailenin (HTTP) yerine sıradaki aile (gRPC) taban yazmaz.
func (f *cutRouteVM) QueryPromQLRange(ctx context.Context, q string, from, to time.Time, step, pts int) ([]chstore.SpanMetricSeries, error) {
	if f.small != "" && strings.Contains(q, f.small) {
		return f.rows(from)[:1], nil
	}
	return f.cutVM.QueryPromQLRange(ctx, q, from, to, step, pts)
}

func TestTraceBackfillNoFallbackFamilyWhenCut(t *testing.T) {
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, istanbul)
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	cfg.Detectors[detSvcErrorRate] = true
	vm := &twoFamVM{cutRouteVM{cutVM: cutVM{n: 1400}, small: "rpc_server",
		labels: []string{"service_name", "http_route", "http_response_status_code", "rpc_method", "rpc_service", "rpc_grpc_status_code", "le"}}}
	src := traceBackfillSource{r: vmRanger{vm: vm, live: newVMBackoff(), own: newVMBackoff(), step: 300}, cfg: cfg}
	rows, err := src.fetch(context.Background(), day, day.Add(24*time.Hour))
	if err != nil || vm.seen < 2 {
		t.Fatalf("err=%v aile=%d", err, vm.seen)
	}
	for _, r := range rows {
		if strings.HasPrefix(r.Part, "*|svc_") {
			t.Fatalf("kesik günde servis tabanı yazıldı: %+v", r)
		}
	}
}

type twoFamVM struct{ cutRouteVM }

func (f *twoFamVM) MetricLabelNamesIn(context.Context, string, time.Time, time.Time) ([]string, bool, error) {
	f.seen++
	return f.labels, false, nil
}

// tickVM — tam okuma hata verir (tik, depoya gitmeden biter); düz okuma sayılır.
type tickVM struct {
	cutVM
	whole int
}

func (f *tickVM) QueryPromQLInstantUpTo(context.Context, string, time.Time, int) ([]chstore.SpanMetricSeries, bool, error) {
	f.whole++
	return nil, false, errors.New("vm 503")
}

// Tikin çağrı yerleri: hiçbir metrik ailesi sessizce kesen okumayı kullanmaz.
func TestMetricTickNeverReadsCut(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled, cfg.Detectors = true, map[string]bool{}
	for _, fam := range chstore.MLMetricDetectorNames {
		cfg.Detectors[fam] = true
	}
	vm := &tickVM{}
	if _, err := NewMetricML().Tick(context.Background(), Deps{VM: vm, Backoff: newVMBackoff()}, cfg, time.Unix(1_800_000_000, 0)); err == nil {
		t.Fatal("okuma hatası tik hatası olmalı")
	}
	if vm.plain != 0 || vm.whole < 8 {
		t.Errorf("düz okuma %d, tam okuma %d", vm.plain, vm.whole)
	}
}

// Tam gün gövde sınırına sığmayınca iki yarım gün sorulur.
type bigDayVM struct{ cutVM }

func (f *bigDayVM) QueryPromQLRangeUpTo(ctx context.Context, q string, from, to time.Time, step, pts, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	if to.Sub(from) > 12*time.Hour {
		return nil, false, promapi.TooManySeries("vm", 1)
	}
	return f.cutVM.QueryPromQLRangeUpTo(ctx, q, from, to, step, pts, limit)
}

func TestMetricBackfillReadsWholeFleet(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	cfg.Enabled = true
	cfg.Detectors["metric_k8s"], cfg.Detectors["metric_kafka"] = true, false
	cfg.MetricFamilies["metric_k8s"] = []chstore.MLMetricExpr{{ID: "cpu", Expr: "x", Direction: "up"}}
	day := time.Date(2026, 11, 4, 0, 0, 0, 0, istanbul)
	vm := &bigDayVM{cutVM{n: 1400}}
	src := metricBackfillSource{r: vmRanger{vm: vm, live: newVMBackoff(), own: newVMBackoff(), step: 300}, cfg: cfg}
	rows, err := src.fetch(context.Background(), day, day.Add(24*time.Hour))
	if err != nil || len(rows) != 2*1400 || vm.plain != 0 {
		t.Fatalf("satır=%d err=%v düz=%d", len(rows), err, vm.plain)
	}
}
