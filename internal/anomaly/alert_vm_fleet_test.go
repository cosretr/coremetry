package anomaly

// 1.000'den çok servisli kurulum: vmetrics cevabı 1.000 seride sessizce
// kesiyordu ve VM satırları etiket adına göre dizdiği için (`phi` < servis
// etiketi) p95 / p99 satırlarının TAMAMI kesilen bölümdeydi: gecikme kuralları
// hiçbir serviste tetiklenmiyordu (v1.0.29).

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// fleetVM — vmetrics.Service'in kesme davranışı: etiket sırasına dizer, düz
// okumayı 1.000 seride sessizce keser, UpTo okuması kestiğini söyler.
type fleetVM struct {
	*alertFakeVM
	hardCap int // 0 = sınırsız; VM'in döndürebildiğinden azı (UpTo da keser)
}

func (f *fleetVM) sorted(q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	rows, err := f.alertFakeVM.QueryPromQLInstant(context.Background(), q, at)
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.Join(rows[i].GroupKey, ",") < strings.Join(rows[j].GroupKey, ",")
	})
	return rows, err
}

func (f *fleetVM) QueryPromQLInstant(_ context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	rows, err := f.sorted(q, at)
	return rows[:min(len(rows), promapi.MaxSeriesParsed)], err
}

func (f *fleetVM) QueryPromQLInstantUpTo(_ context.Context, q string, at time.Time, maxSeries int) ([]chstore.SpanMetricSeries, bool, error) {
	rows, err := f.sorted(q, at)
	if f.hardCap > 0 {
		maxSeries = f.hardCap
	}
	n := min(len(rows), maxSeries)
	return rows[:n], n < len(rows), err
}

func fleetFake(n int) *fleetVM {
	f := standardFake()
	svcs := make([]string, n)
	for i := range svcs {
		svcs[i] = fmt.Sprintf("svc-%04d", i)
	}
	f.members = map[string][]string{"http": svcs}
	f.status = map[string][]string{"http": svcs}
	return &fleetVM{alertFakeVM: f}
}

func TestAlertVMReadsWholeFleet(t *testing.T) {
	vm := fleetFake(1400)
	tick := newTestAlertReader(vm, "auto").Prepare(context.Background(), []AlertVMNeed{
		{Metric: "p95_ms", WindowSec: 300}, {Metric: "p99_ms", WindowSec: 300},
		{Metric: "error_rate", WindowSec: 300}, {Metric: "request_rate", WindowSec: 300},
	}, alertTestNow)
	want := map[string]float64{"p95_ms": 950, "p99_ms": 990, "error_rate": 5, "request_rate": 2}
	for metric, v := range want {
		for _, svc := range []string{"svc-0000", "svc-0999", "svc-1000", "svc-1399"} {
			m := tick.Measure(svc, metric, 300)
			if !m.Source.VM || !m.Present || m.Value != v {
				t.Errorf("%s %s: kaynak=%+v var=%v değer=%v, beklenen VM %v", svc, metric, m.Source, m.Present, m.Value, v)
			}
		}
	}
}

// Tavana sığmayan cevap ölçü SAYILMAZ: "istek yok" / "gecikme yok" yerine span
// kaynağına, gerekçeyle düşülür.
func TestAlertVMCutAnswerIsNotAMeasurement(t *testing.T) {
	vm := fleetFake(1400)
	r := newTestAlertReader(vm, "auto")
	r.Prepare(context.Background(), []AlertVMNeed{{Metric: "p99_ms", WindowSec: 300}}, alertTestNow) // keşif tam
	vm.hardCap = 1200
	tick := r.Prepare(context.Background(), []AlertVMNeed{{Metric: "p99_ms", WindowSec: 300}, {Metric: "request_rate", WindowSec: 300}}, alertTestNow.Add(time.Minute))
	for _, metric := range []string{"p99_ms", "request_rate"} {
		if m := tick.Measure("svc-1399", metric, 300); m.Source.VM || m.Source.Reason == "" {
			t.Errorf("%s: kesik cevap ölçü sayıldı: %+v", metric, m)
		}
	}
}

// Anomali dedektörünün değer okumaları hâlâ kesik: durum kümesi de aynı
// tavanda kalır, ölçülmeyen servis VM'e geçip 0 okunmaz.
func TestREDStatusSetKeepsDetectorCap(t *testing.T) {
	vm := fleetFake(1400)
	r := newTestAlertReader(vm, "auto")
	r.Prepare(context.Background(), nil, alertTestNow)
	if n := len(r.src.meta[0].statusSvc); n != 1400 {
		t.Fatalf("alarm okuyucusu tam okumalı: %d", n)
	}
	r.src.meta[0].statusSvc = nil
	r.src.refreshStatus(context.Background(), vm, 0, alertTestNow)
	if n := len(r.src.meta[0].statusSvc); n != promapi.MaxSeriesParsed {
		t.Errorf("anomali dedektörünün kümesi: %d", n)
	}
}
