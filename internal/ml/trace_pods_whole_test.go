package ml

// v1.0.32 — trace_pod_outlier 1.000'den çok pod'da: kesilen cevapta pod'ların
// çoğu kıyaslanmıyor, hatası kesilen pod 0 hatalı sayılıyordu.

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
)

// podVM — servis başına 4 pod; son servisin son pod'u hatalı ve yavaş.
type podVM struct {
	fakeVM
	svcs, cap int
}

func (f *podVM) MetricLabelNamesIn(_ context.Context, m string, _, _ time.Time) ([]string, bool, error) {
	if m != REDDiscoveryMetric(anomaly.REDFamilyPins()[0]) {
		return nil, false, nil
	}
	return []string{"service_name", "k8s_pod_name", "http_response_status_code", "le"}, false, nil
}

func (f *podVM) QueryPromQLInstantUpTo(_ context.Context, q string, at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	var out []chstore.SpanMetricSeries
	for i := range f.svcs {
		for p := range 4 {
			bad, v := i == f.svcs-1 && p == 3, 10_000.0
			switch {
			case strings.Contains(q, "histogram_quantile"):
				v = 0.1
				if bad {
					v = 5
				}
			case strings.Contains(q, `=~"5..`):
				v = 10
				if bad {
					v = 6000
				}
			}
			out = append(out, chstore.SpanMetricSeries{
				GroupKey: []string{fmt.Sprintf(`k8s_pod_name="svc-%04d-%d"`, i, p), fmt.Sprintf(`service_name="svc-%04d"`, i)},
				Points:   []chstore.SpanMetricPoint{{Time: at.UnixNano(), Value: v}}})
		}
	}
	if f.cap > 0 {
		limit = f.cap
	}
	n := min(len(out), limit)
	return out[:n], n < len(out), nil
}

func (f *podVM) QueryPromQLInstant(ctx context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	rows, _, err := f.QueryPromQLInstantUpTo(ctx, q, at, promapi.MaxSeriesParsed)
	return rows, err
}

func (f *podVM) QueryPromQLRangeUpTo(context.Context, string, time.Time, time.Time, int, int, int) ([]chstore.SpanMetricSeries, bool, error) {
	return nil, false, nil
}

func TestTracePodsReadWholeFleet(t *testing.T) {
	cfg := chstore.DefaultMLConfig()
	now := time.Unix(1_800_000_000, 0)
	vm := &podVM{svcs: 600} // 2.400 pod
	d := NewTracePods()
	evs, err := d.pods(context.Background(), Deps{VM: vm, ObserveVM: func(time.Duration) {}}, cfg, now)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range evs {
		got[e.Code] = e.Pod
	}
	if len(evs) != 2 || got["err_ratio"] != "svc-0599-3" || got["p95"] != "svc-0599-3" {
		t.Fatalf("1.000. seriden sonraki aykırı pod görülmedi: %+v", got)
	}

	// Tavana sığmayan cevap: ölçülemedi, açık koşu tutulur.
	vm.cap = 1000
	if evs, err = d.pods(context.Background(), Deps{VM: vm, ObserveVM: func(time.Duration) {}}, cfg, now); !errors.Is(err, promapi.ErrTooLarge) || len(evs) != 0 {
		t.Fatalf("kesik cevap ölçü sayıldı: %d olay, %v", len(evs), err)
	}
	if d.Unmeasured()[detTracePodOutlier] == "" {
		t.Error("ölçülemedi notu yok")
	}
	if !d.runBlind(chstore.MLEvent{Detector: detTracePodOutlier, Evidence: `{"family":"` + anomaly.REDFamilyPins()[0].ID + `"}`}) {
		t.Error("açık koşu tutulmalı")
	}
}
