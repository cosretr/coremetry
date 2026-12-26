//go:build chsmoke

package chstore

// spanmetric_whole_range_chsmoke_test.go — explore-ab S4 / Y2 gerçek ClickHouse'ta:
// klasik tablonun üç yolu da (iki aşamalı ilk-N, bölünmemiş, spanmetrics
// kademesi) bütün aralığın p95'ini verir; dakikalık p95 ortalaması değil.

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestCHSmokeSpanMetricWindow(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	at := time.Now().UTC().Truncate(time.Minute).Add(-15 * time.Minute)
	id := time.Now().UnixNano()
	// Dört sakin dakika (100'er istek, 10 ms) ve bir yoğun dakika (4.000 istek,
	// 100 ms). Bütün aralığın p95'i 100 ms; dakika ortalaması 28 ms.
	svc := fmt.Sprintf("win-%d", id)
	for m := 0; m < 5; m++ {
		n, ms := 100, 10
		if m == 4 {
			n, ms = 4000, 100
		}
		for _, s := range []string{svc, svc + "-b"} {
			if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans %s SELECT hex(cityHash64('%s', %d, number)), hex(number), 'op', '%s', 'server', 'ok',
				toDateTime64(%d + number %% 50, 9, 'UTC'), %d * 1000000, ['tenant.id'], ['%s'], [], [] FROM numbers(%d)`,
				compareCols, s, m, s, at.Unix()+int64(60*m), ms, svc, n)); err != nil {
				t.Fatalf("tohum: %v", err)
			}
		}
	}
	from, to := at, at.Add(5*time.Minute)
	check := func(what string, v *float64, want float64) {
		if v == nil || math.Abs(*v-want) > 0.02*want {
			t.Errorf("%s: %v, beklenen %v", what, v, want)
		}
	}
	mean := func(s SpanMetricSeries) float64 {
		var sum float64
		for _, p := range s.Points {
			sum += p.Value
		}
		return sum / float64(len(s.Points))
	}
	for _, c := range []struct {
		agg  string
		want float64
	}{{"p95", 100}, {"avg", (400*10 + 4000*100) / 4400.0}, {"count", 4400}, {"rate", 4400 / 300.0}} {
		f := SpanMetricFilter{Filters: []FilterExpr{eq("tenant.id", svc)}, Aggregation: c.agg, GroupBy: []string{"service.name"}, From: from, To: to, StepSeconds: 60, WindowValues: true}
		res, err := st.QuerySpanMetricTopNResult(ctx, f, 1)
		if err != nil || len(res.Series) != 1 || len(res.Others) == 0 {
			t.Fatalf("%s ilk-N: %v %+v", c.agg, err, res)
		}
		check(c.agg+" grup", res.Series[0].Window, c.want)
		check(c.agg+" Diğer", res.OthersWindow, c.want)
		if c.agg == "p95" && mean(res.Series[0]) > 50 {
			t.Errorf("tohum Y2'yi göstermiyor: nokta ortalaması %v", mean(res.Series[0]))
		}
		f.GroupBy = nil
		f.Filters = append(f.Filters, eq("service.name", svc))
		one, err := st.QuerySpanMetricTopNResult(ctx, f, 50)
		if err != nil || len(one.Series) != 1 {
			t.Fatalf("%s bölünmemiş: %v %+v", c.agg, err, one)
		}
		check(c.agg+" bölünmemiş", one.Series[0].Window, c.want)
		f.WindowValues = false
		if one, err = st.QuerySpanMetricTopNResult(ctx, f, 50); err != nil || one.Series[0].Window != nil {
			t.Errorf("%s: istenmeden değer geldi (%v)", c.agg, err)
		}

		// İki yol: ilk kademe verisi pencereyi kapsıyorsa kademe, yoksa ham.
		for _, cov := range []time.Time{from.Add(-time.Hour), to.Add(time.Hour)} {
			st.smCovMu.Lock()
			st.smCovAt, st.smCovVal = time.Now(), cov
			st.smCovMu.Unlock()
			r, err := st.ResolveMetricQuery(ctx, MetricResolveQuery{Metric: "duration", Agg: c.agg, Filters: map[string]string{"service.name": svc}, GroupBy: []string{"name"}, From: from, To: to, StepSeconds: 60, WindowValues: true})
			if err != nil || len(r.Series) != 1 {
				t.Fatalf("%s resolver: %v %+v", c.agg, err, r)
			}
			if fine := r.Tier != "spans"; fine != cov.Before(from) {
				t.Errorf("%s: kademe %s", c.agg, r.Tier)
			}
			check(c.agg+" resolver "+r.Tier, r.Series[0].Window, c.want)
		}
	}
}
