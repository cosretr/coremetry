package ml

// v0.10.2590 — endpoint_tail (gölge): prod 2026-12-06 login vakaları.

import (
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func tailFam(t *testing.T) impFam {
	t.Helper()
	return impFam{idx: 0, pin: httpPin(t), fl: traceFamilyLabels{svc: "service_name", route: "http_route", status: "http_response_status_code", ok: true}}
}

// tailRows — 5 dakikalık nokta dizisi (unix ns; dakika sonları end−4dk … end).
func tailRows(end time.Time, svc, route string, vals [5]float64) chstore.SpanMetricSeries {
	s := chstore.SpanMetricSeries{GroupKey: []string{`service_name="` + svc + `"`, `http_route="` + route + `"`}}
	for i, v := range vals {
		s.Points = append(s.Points, chstore.SpanMetricPoint{Time: end.Add(time.Duration(i-4) * time.Minute).UnixNano(), Value: v})
	}
	return s
}

func TestEndpointTailLoginScenarios(t *testing.T) {
	f := tailFam(t)
	end := time.Date(2026, 12, 6, 0, 40, 0, 0, time.UTC)
	const svc, route = "login-svc", "/BSAWEB/BSAGatewayService"
	k := epKey{svc, route}
	cases := []struct {
		name      string
		count     [5]float64
		c4xx      [5]float64
		fastShare [5]float64 // ≤ SlowRequestSec payı
		base      map[string][]float64
		fire      bool
		measure   impactKind
	}{
		{"%3 istek zaman aşımı (yavaş pay)", [5]float64{1800, 1800, 1800, 1800, 1800}, [5]float64{}, [5]float64{1, 0.97, 0.97, 0.97, 0.97},
			nil, true, impactSlowShare},
		{"4xx patlaması (401)", [5]float64{600, 600, 600, 600, 600}, [5]float64{0, 400, 500, 500, 300}, [5]float64{1, 1, 1, 1, 1},
			nil, true, impact4xxRatio},
		{"normal gün", [5]float64{1800, 1800, 1800, 1800, 1800}, [5]float64{5, 4, 6, 5, 5}, [5]float64{0.999, 0.999, 0.998, 0.999, 0.999},
			nil, false, ""},
		{"düşük trafik (dakikada 8)", [5]float64{8, 8, 8, 8, 8}, [5]float64{8, 8, 8, 8, 8}, [5]float64{0.5, 0.5, 0.5, 0.5, 0.5},
			nil, false, ""},
		{"etkilenen < 30 (dakikada 12, %20 4xx)", [5]float64{12, 12, 12, 12, 12}, [5]float64{2, 3, 2, 3, 2}, [5]float64{1, 1, 1, 1, 1},
			nil, false, ""},
		{"tabanı yüksek serviste aynı 4xx payı normal", [5]float64{600, 600, 600, 600, 600}, [5]float64{120, 120, 120, 120, 120}, [5]float64{1, 1, 1, 1, 1},
			map[string][]float64{chstore.MLSeriesKey(svc, tracePart(route, tailPart4xx)): repeatF(0.2, 30)}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := tailWindow(f, end,
				[]chstore.SpanMetricSeries{tailRows(end, svc, route, c.count)},
				[]chstore.SpanMetricSeries{tailRows(end, svc, route, c.c4xx)},
				[]chstore.SpanMetricSeries{tailRows(end, svc, route, c.fastShare)})
			cands := tailCandidates(w, impactRules[impactSlowShare].MinLoad)
			if len(cands) == 0 {
				if c.fire {
					t.Fatal("aday olmalıydı")
				}
				return
			}
			dec, ok := tailDecide(w[k], c.base, k, 20, false)
			if ok != c.fire || (ok && (!dec.V.Fire || dec.Measure.kind != c.measure)) {
				t.Fatalf("ok=%v fire=%v measure=%s (beklenen %v %s) %+v", ok, dec.V.Fire, dec.Measure.kind, c.fire, c.measure, dec.V)
			}
			if ok {
				ev := tailEvent(k, dec, end, 0, chstore.DefaultMLConfig(), "workday")
				if ev.Detector != detEndpointTail || ev.Stage != chstore.MLStageShadow || !strings.Contains(ev.Evidence, `"shadowOnly":true`) {
					t.Errorf("gölge olay: %+v", ev)
				}
				if !groupExcluded(ev) || !impactRuleRun(ev) {
					t.Error("grup kapısı dışlamalı (Problem yok), gürültü kapısı muaf tutmalı")
				}
			}
		})
	}
}

func repeatF(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestEndpointTailQueries(t *testing.T) {
	cq, q4, sq := tailQueries(tailFam(t), 1)
	if !strings.Contains(q4, `40[0-35-9]|4[1-9][0-9]`) || strings.Contains(cq, "http_response_status_code") {
		t.Errorf("4xx (404 hariç) yalnız 4xx sorgusunda: %s / %s", cq, q4)
	}
	if !strings.HasPrefix(sq, "histogram_share(1, sum by (service_name, http_route, le)") {
		t.Errorf("yavaş pay: %s", sq)
	}
}
