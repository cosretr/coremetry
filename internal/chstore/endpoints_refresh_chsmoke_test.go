//go:build chsmoke

package chstore

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"
)

// 2026-12-28 — /endpoints'in ucuz yenilenmesi GERÇEK ClickHouse'ta: iki adımlı
// liste okuması ve dakika dakika saklanan durum hapları eski okumalarla aynı
// satırları vermeli.

// smokeWeightedSince — örnekleme kipi ve ağırlıkların başladığı an, test
// boyunca. An ayara da YAZILIR: kip açıkken Store'un arka plan turu (30 sn)
// kayıtsız MV'ye "şimdi" damgası basıp sonraki okumaları ağırlıksız bırakırdı.
func smokeWeightedSince(t *testing.T, st *Store, mode string, since time.Time) {
	t.Helper()
	ctx := context.Background()
	prev, prevMarkers := CurrentIngestSampling(), WeightedSinceMarkers()
	put := func(m map[string]time.Time) {
		if m == nil {
			m = map[string]time.Time{}
		}
		b, err := json.Marshal(m)
		if err == nil {
			err = st.PutSetting(ctx, SamplingWeightedSinceKey, b)
		}
		if err != nil {
			t.Errorf("ağırlık damgası: %v", err)
		}
		setWeightedSince(m)
	}
	t.Cleanup(func() { SetIngestSampling(prev); put(prevMarkers) })
	since = since.UTC().Truncate(time.Second)
	put(map[string]time.Time{"spanmetrics_1m": since, "spanmetrics_10s": since})
	next := prev
	next.Mode = mode
	SetIngestSampling(next)
}

// sameEndpointRows — sıra, sayılar ve mini grafikler birebir; yüzdelikler
// tdigest'in birleştirme sırasına bağlı olduğu için %2 payla. Örnek trace'lerde
// eşit süreli iki span'den hangisinin seçileceği belirsizdir: varlığı kıyaslanır.
func sameEndpointRows(t *testing.T, label string, got, want []EndpointRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d satır, eski okuma %d", label, len(got), len(want))
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 0.02*math.Max(math.Abs(a), math.Abs(b))+1e-9 }
	for i := range got {
		g, w := got[i], want[i]
		for _, p := range [][2]*float64{{&g.P50Ms, &w.P50Ms}, {&g.P90Ms, &w.P90Ms}, {&g.P95Ms, &w.P95Ms}, {&g.P99Ms, &w.P99Ms}} {
			if !near(*p[0], *p[1]) {
				t.Errorf("%s satır %d %s %s: yüzdelik %v ≠ %v", label, i, g.Service, g.Path, *p[0], *p[1])
			}
			*p[0] = *p[1]
		}
		for _, p := range [][2][]float64{{g.P99Sparkline, w.P99Sparkline}, {g.P50Sparkline, w.P50Sparkline}, {g.P95Sparkline, w.P95Sparkline}} {
			if len(p[0]) != len(p[1]) {
				t.Fatalf("%s satır %d: mini grafik boyu", label, i)
			}
			for j := range p[0] {
				if !near(p[0][j], p[1][j]) {
					t.Errorf("%s satır %d dilim %d: %v ≠ %v", label, i, j, p[0][j], p[1][j])
				}
			}
			copy(p[0], p[1])
		}
		if (g.SlowTraceID == "") != (w.SlowTraceID == "") || (g.ErrorTraceID == "") != (w.ErrorTraceID == "") {
			t.Errorf("%s satır %d: örnek trace %q/%q ≠ %q/%q", label, i, g.SlowTraceID, g.ErrorTraceID, w.SlowTraceID, w.ErrorTraceID)
		}
		g.SlowTraceID, g.ErrorTraceID, g.SettledToSec = w.SlowTraceID, w.ErrorTraceID, w.SettledToSec
		if !reflect.DeepEqual(g, w) {
			t.Fatalf("%s satır %d:\n yeni %+v\n eski %+v", label, i, g, w)
		}
	}
}

// TestCHSmokeEndpointsTwoStep — eski okuma = sınırı endpointsTopKeysMaxLimit'in
// üstünde tek adım, ilk N'i kesilmiş (sıra tam olduğu için LIMIT N ile aynı).
// Tohumda çağrı sayıları bilerek eşit (sınır eşitliğin ortasına düşer) ve
// ağırlıklar kesirlidir (dilim başına yuvarlama farkı).
func TestCHSmokeEndpointsTwoStep(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	stamp := fmt.Sprintf("tk%d", time.Now().UnixNano())
	base := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	// 12 servis × 40 rota: çağrı sayısı yalnız 6 farklı değer. Rotaların dörtte
	// biri kimlik taşır (şekil kipi), RPC sekmesi için rotasız span'ler de var.
	if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
		http_route, http_method, http_status, sample_weight)
		SELECT concat('%[1]s', toString(number)), concat('%[1]s', toString(number)),
		       concat('%[1]s op ', toString(r %% 9)), concat('%[1]s-', toString(number %% 12)), 'server',
		       toDateTime64(%[2]d + cityHash64(number) %% 6600, 9, 'UTC'), 1000000 * (1 + cityHash64(number, 1) %% 900),
		       if(cityHash64(number, 2) %% 17 = 0, 'error', 'ok'),
		       multiIf(r %% 10 = 9, '', r %% 4 = 0, concat('/%[1]s/orders/', toString(1000 + r)), concat('/%[1]s/r', toString(r))),
		       'GET', 200, 1 + (cityHash64(number, 3) %% 7) / 10
		FROM (SELECT number, intDiv(number, 12) %% 40 AS r FROM numbers(120000))
		WHERE number < 12 * 40 * (180 + 10 * (r %% 6))`, stamp, base.Unix())); err != nil {
		t.Fatalf("tohum: %v", err)
	}
	prevMode := CurrentIngestSampling()

	run := func(label string, q EndpointsQuery) {
		t.Helper()
		q.From, q.To, q.SkipStatus = base.Add(-4*time.Minute+17*time.Second), base.Add(112*time.Minute+3*time.Second), true
		if q.Search == "" {
			q.Search = stamp
		}
		if !endpointsTwoStep(q) {
			t.Fatalf("%s: iki adımlı yola girmiyor", label)
		}
		got, err := st.GetEndpoints(ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		old := q
		old.Limit = 10000
		if endpointsTwoStep(old) {
			t.Fatal("karşılaştırma eski yolu koşmuyor")
		}
		want, err := st.GetEndpoints(ctx, old)
		if err != nil {
			t.Fatalf("%s eski: %v", label, err)
		}
		if len(want) > q.Limit {
			want = want[:q.Limit]
		} else if q.Search == stamp && q.Limit <= 100 {
			t.Fatalf("%s: sınır ısırmıyor (%d satır)", label, len(want))
		}
		sameEndpointRows(t, label, got, want)
	}
	for _, weighted := range []string{"ağırlıksız", "ağırlıklı", "ağırlık pencerenin ortasında"} {
		t.Run(weighted, func(t *testing.T) {
			mode, marker := prevMode, base.Add(-2*time.Hour)
			mode.Mode = SamplingModeOn
			if weighted == "ağırlıksız" {
				mode.Mode = SamplingModeOff
			} else if weighted != "ağırlıklı" {
				marker = base.Add(50 * time.Minute)
			}
			smokeWeightedSince(t, st, mode.Mode, marker)
			for _, sort := range []string{"calls", "errors", "errorRate", "avgMs", "totalTime", "service", "path"} {
				for _, dir := range []string{"desc", "asc"} {
					run(sort+" "+dir, EndpointsQuery{Limit: 37, Sort: sort, Dir: dir})
				}
			}
			run("şekil", EndpointsQuery{Limit: 37, Sort: "calls", BySignature: true})
			run("rpc", EndpointsQuery{Limit: 7, Sort: "calls", Entry: EntryRPC})
			run("sınırdan az satır", EndpointsQuery{Limit: 500, Sort: "calls", Dir: "desc"})
			run("boş", EndpointsQuery{Limit: 100, Search: stamp + "-yok"})
		})
	}
}

// TestCHSmokeEndpointsStatusMinutes — art arda yenilemeler; her birinde haplar
// ve method kümesi eski tek okumanınkiyle aynı. Arada liste değişir, geç span
// yazılır, saati geride bir pod okur.
func TestCHSmokeEndpointsStatusMinutes(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	base := time.Now().UTC().Add(-90 * time.Minute).Truncate(time.Minute)
	const window = 30 * time.Minute

	seed := func(stamp string, at time.Time, spreadSec, n, salt int) {
		t.Helper()
		if err := st.conn.Exec(ctx, fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			http_route, http_method, http_status, sample_weight)
			SELECT concat('%[1]s-%[5]d-', toString(number)), concat('%[1]s-%[5]d-', toString(number)), 'x', concat('%[1]s-', toString(number %% 3)), 'server',
			       addMilliseconds(toDateTime64(%[2]d, 9, 'UTC'), cityHash64(number, %[5]d) %% (%[3]d * 1000)), 1000000, 'ok',
			       concat('/r/', toString(cityHash64(number, 1) %% 9)),
			       if(cityHash64(number, 2) %% 10 < 7, 'GET', ['POST', 'PUT', ''][1 + cityHash64(number, 4) %% 3]),
			       [0, 200, 200, 201, 302, 404, 500][1 + cityHash64(number, 3) %% 7], 1 + (cityHash64(number, 5) %% 7) / 10
			FROM numbers(%[4]d)`, stamp, at.Unix(), spreadSec, n, salt)); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	prevMode := CurrentIngestSampling()

	for _, tc := range []struct {
		name          string
		sig, weighted bool
	}{{"düz", false, false}, {"şekil", true, false}, {"ağırlıklı", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			stamp := fmt.Sprintf("sm%d", time.Now().UnixNano())
			seed(stamp, base.Add(-window-5*time.Minute), int((window+20*time.Minute)/time.Second), 20000, 0)
			mode := prevMode
			mode.Mode = SamplingModeOff
			if tc.weighted {
				mode.Mode = SamplingModeOn
			}
			smokeWeightedSince(t, st, mode.Mode, base.Add(-24*time.Hour))

			paths := make([]string, 9)
			for i := range paths {
				paths[i] = fmt.Sprintf("/r/%d", i)
			}
			if tc.sig {
				paths = []string{"/r/:id"}
			}
			var stored *EndpointStatusMinutes
			clock := base.Add(20*time.Second + 400*time.Millisecond)
			for step, gap := range []time.Duration{0, 25 * time.Second, 25 * time.Second, -4 * time.Second, 2 * time.Minute, 25 * time.Second, 5 * time.Minute} {
				clock = clock.Add(gap)
				if step > 0 {
					// Son dört dakikaya geç gelenler; saklanan dakikalara değmez.
					seed(stamp, clock.Add(-4*time.Minute), 200, 300, step)
				}
				var rows []EndpointRow
				for i := 0; i < 3; i++ {
					for j, p := range paths {
						if (i+j+step)%4 != 0 || tc.sig { // liste her adımda değişir
							rows = append(rows, EndpointRow{Service: fmt.Sprintf("%s-%d", stamp, i), Path: p})
						}
					}
				}
				old := append([]EndpointRow(nil), rows...)
				q := EndpointsQuery{From: clock.Add(-window), To: clock, BySignature: tc.sig}
				if err := st.endpointStatusSidecar(ctx, q, old, tc.weighted && st.rawSpansWeighted()); err != nil {
					t.Fatal(err)
				}
				next, err := st.EndpointStatusIncremental(ctx, q, rows, stored, clock)
				if err != nil {
					t.Fatal(err)
				}
				for i := range rows {
					if rows[i].Http2xx == 0 {
						t.Fatalf("adım %d: boş satır %+v", step, rows[i])
					}
					if !reflect.DeepEqual(rows[i], old[i]) {
						t.Fatalf("adım %d %s %s:\n yeni %+v\n eski %+v", step, rows[i].Service, rows[i].Path, rows[i], old[i])
					}
				}
				b, err := json.Marshal(next)
				if err != nil {
					t.Fatal(err)
				}
				if stored != nil && next.FullAt != stored.FullAt {
					t.Errorf("adım %d: pencere baştan okundu", step)
				}
				stored = &EndpointStatusMinutes{}
				if err := json.Unmarshal(b, stored); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
