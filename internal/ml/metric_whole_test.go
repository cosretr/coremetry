package ml

import (
	"context"
	"errors"
	"fmt"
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
}

func (f *cutRouteVM) MetricLabelNamesIn(_ context.Context, m string, _, _ time.Time) ([]string, bool, error) {
	if m == f.metric {
		return f.labels, false, nil
	}
	return nil, false, nil
}
