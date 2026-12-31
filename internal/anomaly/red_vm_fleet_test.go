package anomaly

// v1.0.32 — metric_anomaly 1.000'den çok serviste: değer ve durum kümesi
// okumaları 1.000 seride sessizce kesiliyordu; kalan servisler yargılanmıyor,
// hata satırı kesilen servis 0 hata okunuyordu.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/promapi"
)

// redFleetVM — vmetrics.Service'in kesme davranışı fakeREDVM üstünde. maxPoints:
// bu kadar noktayı aşan aralık cevabı gövde sınırına takılır (0 = sınırsız).
type redFleetVM struct {
	*fakeREDVM
	maxPoints int
}

func (f *redFleetVM) QueryPromQLInstant(ctx context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	rows, err := f.fakeREDVM.QueryPromQLInstant(ctx, q, at)
	return rows[:min(len(rows), promapi.MaxSeriesParsed)], err
}

func (f *redFleetVM) QueryPromQLRange(ctx context.Context, q string, from, to time.Time, step, pts int) ([]chstore.SpanMetricSeries, error) {
	rows, err := f.fakeREDVM.QueryPromQLRange(ctx, q, from, to, step, pts)
	return rows[:min(len(rows), promapi.MaxSeriesParsed)], err
}

func (f *redFleetVM) QueryPromQLInstantUpTo(ctx context.Context, q string, at time.Time, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	rows, err := f.fakeREDVM.QueryPromQLInstant(ctx, q, at)
	n := min(len(rows), limit)
	return rows[:n], n < len(rows), err
}

func (f *redFleetVM) QueryPromQLRangeUpTo(ctx context.Context, q string, from, to time.Time, step, pts, limit int) ([]chstore.SpanMetricSeries, bool, error) {
	rows, err := f.fakeREDVM.QueryPromQLRange(ctx, q, from, to, step, pts)
	total := 0
	for _, r := range rows {
		total += len(r.Points)
	}
	if f.maxPoints > 0 && total > f.maxPoints {
		return nil, false, promapi.TooManySeries("vm", limit)
	}
	n := min(len(rows), limit)
	return rows[:n], n < len(rows), err
}

func redFleet(n int) *redFleetVM {
	svcs := make([]string, n)
	for i := range svcs {
		svcs[i] = fmt.Sprintf("svc-%04d", i)
	}
	return &redFleetVM{fakeREDVM: &fakeREDVM{
		labels:     map[string][]string{vmREDFamilies[0].Probe: {"service_name", "http_response_status_code", "le"}},
		statusSvcs: svcs, svcs: svcs,
		val: func(_, probe string, k vmREDKind, b int64) (float64, bool) {
			return steadyVal("orders-api", probe, k, b)
		},
	}}
}

func TestREDSourceReadsWholeFleet(t *testing.T) {
	now := time.Date(2026, 10, 22, 14, 31, 0, 0, time.UTC)
	sens := chstore.DefaultAnomalySensitivity()
	src := newVMREDSource()
	src.wire.Store(&vmREDBox{vm: redFleet(1400)})
	var v *vmREDView
	for range 40 {
		if v = src.prepare(context.Background(), now, sens, 1, 0); v.pending == 0 {
			break
		}
	}
	for _, svc := range []string{"svc-0000", "svc-1000", "svc-1399"} {
		for metric, want := range map[string]float64{"error_rate": 1, "p99_ms": 120, "request_rate": 10} {
			s, u := v.seriesFor(svc, metric, sens.DwellBuckets)
			if !u.VM || len(s.Values) == 0 || s.Values[len(s.Values)-1] != want {
				t.Errorf("%s %s: %+v değerler=%v, beklenen VM %v", svc, metric, u, s.Values, want)
			}
		}
	}
}

func redBuckets(st *vmREDStore) (out []int64) {
	for b := range st.frames {
		if st.has(0, vmKindErr, b) {
			out = append(out, b)
		}
	}
	slices.Sort(out)
	return out
}

// Sığmayan cevap bölünür: aynı kovalar okunur, hata ve bekleme yoktur. Hiçbir
// parçası sığmazsa kova okunmuş SAYILMAZ (0 hata yazılmaz) ve tür bekler.
func TestREDExecuteSplitsOversizedAnswer(t *testing.T) {
	now := time.Date(2026, 10, 22, 14, 30, 0, 0, time.UTC)
	run := func(maxPoints int) (*vmREDSource, int, int, string) {
		vm := redFleet(10)
		vm.maxPoints = maxPoints
		s := newVMREDSource()
		s.meta[0] = vmFamMeta{ok: true, scope: vmQueryScope{SvcLabel: "service_name", StatusLabels: []string{"http_response_status_code"}}}
		g := vmQueryGroup{RefStart: now.Unix() - 12*vmStepS, Len: 12, Offsets: []int64{0, 86400, 172800}}
		q, _ := vmREDQuery(vmREDFamilies[0], vmKindErr, s.meta[0].scope, g.Offsets)
		n, errs, _, last := s.execute(context.Background(), vm, []vmPlanned{{kind: vmKindErr, group: g, query: q}}, now)
		return s, n, errs, last
	}
	key := [2]int{0, int(vmKindErr)}

	whole, n, errs, _ := run(0) // 10 servis × 3 ofset × 12 kova = 360 nokta
	if n != 1 || errs != 0 || len(redBuckets(whole.store)) != 36 {
		t.Fatalf("bütün cevap: sorgu %d, hata %d, kova %d", n, errs, len(redBuckets(whole.store)))
	}
	split, n, errs, last := run(130)
	if errs != 0 || n < 3 || !split.backoff[key].IsZero() {
		t.Errorf("bölünen cevap: sorgu %d, hata %d (%s), bekleme %v", n, errs, last, split.backoff[key])
	}
	if !reflect.DeepEqual(redBuckets(split.store), redBuckets(whole.store)) {
		t.Errorf("bölününce kovalar değişti: %d", len(redBuckets(split.store)))
	}
	if v, ok := split.store.get(0, vmKindErr, now.Unix()-vmStepS-172800, "svc-0009"); !ok || v != 30 {
		t.Errorf("son ofsetin değeri: %v %v", v, ok)
	}
	if split.runLen[key] != vmMaxRunBuckets/2 {
		t.Errorf("sonraki koşu kısalmalı: %d", split.runLen[key])
	}
	none, n, errs, last := run(5)
	if errs == 0 || last == "" || none.backoff[key].IsZero() || len(redBuckets(none.store)) != 0 {
		t.Errorf("sığmayan cevap ölçü sayıldı: hata %d, kova %d", errs, len(redBuckets(none.store)))
	}
	if n > 1<<(vmMaxSplits+1) {
		t.Errorf("bölme sınırsız: %d sorgu", n)
	}
}

// Kesik ya da kestiği bilinemeyen cevap ölçü değildir.
func TestRangeWholeRefusesCutAnswer(t *testing.T) {
	at := time.Unix(1_800_000_000, 0)
	vm := redFleet(1400)
	q := `label_set(x, "cm_off", "0")`
	if rows, err := rangeWhole(context.Background(), vm, q, at, at.Add(5*time.Minute), vmStepS, vmMaxPoints); err != nil || len(rows) != 1400 {
		t.Errorf("tam okuma: %d satır, %v", len(rows), err)
	}
	if _, err := rangeWhole(context.Background(), vm.fakeREDVM, q, at, at.Add(5*time.Minute), vmStepS, vmMaxPoints); !errors.Is(err, promapi.ErrTooLarge) {
		t.Errorf("UpTo'suz kaynakta 1.000'e değen cevap kesik sayılmalı: %v", err)
	}
}
