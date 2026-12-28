//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestCHSmokeEndpointsRound1 — 2026-12-18 (Endpoints tur 1): değişen
// okumalar GERÇEK ClickHouse'ta.
//
//   - EP-1: durum yalnız yeni semconv özniteliğinde (http.response.status_code;
//     http_status kolonu dolu, 'http.status_code' yok) → env süzgeçli ham yol
//     hapları da süzgeçsiz MV yolu gibi dolu.
//   - EP-5: ağırlık açıkken haplar Calls ile aynı ölçekte: Σ hap = Calls,
//     ham yolda ağırlık 3 → üç katı.
func TestCHSmokeEndpointsRound1(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	svc1 := fmt.Sprintf("orders-api-%d", stamp)
	svc3 := fmt.Sprintf("content-api-%d", stamp)
	env1 := fmt.Sprintf("smoke-env-w1-%d", stamp)
	env3 := fmt.Sprintf("smoke-env-w3-%d", stamp)
	const route = "/orders/{id}"
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)

	// n span, durum st, ağırlık w; durum YALNIZ yeni öznitelik adında.
	seed := func(svc, env string, status, n, offset int, w float64) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			deploy_env, http_route, http_method, http_status, attr_keys, attr_values, sample_weight)
			SELECT concat('%[1]s', toString(number + %[2]d)), concat('%[1]s', toString(number + %[2]d)), 'GET %[3]s', '%[1]s', 'server',
			       toDateTime64(%[4]d + number + %[2]d, 9, 'UTC'), 5000000, if(%[5]d >= 500, 'error', 'ok'),
			       '%[6]s', '%[3]s', 'GET', %[5]d, ['http.response.status_code'], ['%[5]d'], %[7]g
			FROM numbers(%[8]d)`, svc, offset, route, base.Unix(), status, env, w, n)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed(svc1, env1, 200, 10, 0, 1)
	seed(svc1, env1, 500, 2, 100, 1)
	seed(svc3, env3, 200, 10, 0, 3)
	seed(svc3, env3, 500, 2, 100, 3)

	from, to := base.Add(-time.Hour), time.Now().UTC().Add(time.Minute)
	read := func(label string, q EndpointsQuery) EndpointRow {
		t.Helper()
		q.From, q.To = from, to
		rows, err := st.GetEndpoints(ctx, q)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		for _, r := range rows {
			if r.Service == q.Service && r.Path == route {
				return r
			}
		}
		t.Fatalf("%s: satır yok: %+v", label, rows)
		return EndpointRow{}
	}
	pills := func(r EndpointRow) uint64 { return r.Http2xx + r.Http3xx + r.Http4xx + r.Http5xx }

	t.Run("EP-1 ham yol http_status kolonu", func(t *testing.T) {
		raw := read("ham", EndpointsQuery{Service: svc1, Env: env1})
		if raw.Http2xx != 10 || raw.Http5xx != 2 {
			t.Errorf("env süzgeçli ham yol: 2xx=%d 5xx=%d (10 / 2 beklendi)", raw.Http2xx, raw.Http5xx)
		}
		mv := read("mv", EndpointsQuery{Service: svc1})
		if mv.Http2xx != raw.Http2xx || mv.Http5xx != raw.Http5xx {
			t.Errorf("MV hapları %d/%d ≠ ham %d/%d", mv.Http2xx, mv.Http5xx, raw.Http2xx, raw.Http5xx)
		}
		st5 := read("status 5xx", EndpointsQuery{Service: svc1, StatusClass: "5xx"})
		if st5.Calls != 2 || st5.Http5xx != 2 {
			t.Errorf("Status 5xx hunisi: calls=%d 5xx=%d (2 / 2 beklendi)", st5.Calls, st5.Http5xx)
		}
	})

	t.Run("EP-5 ağırlık", func(t *testing.T) {
		if !st.hasSampleWeightCol.Load() {
			t.Skip("sample_weight kolonu yok — ağırlıklı yol bu sunucuda kapalı")
		}
		// Damga pencereden önce: pencerenin ortasındaki damgada Calls yalnız
		// sonrasını, haplar hepsini ağırlıklar (endpointPillsWeighted).
		smokeWeightedSince(t, st, SamplingModeOn, from.Add(-time.Hour))
		raw := read("ham", EndpointsQuery{Service: svc3, Env: env3})
		if raw.Calls != 36 || raw.Http2xx != 30 || raw.Http5xx != 6 {
			t.Errorf("ham ağırlık 3: calls=%d 2xx=%d 5xx=%d (36 / 30 / 6 beklendi)", raw.Calls, raw.Http2xx, raw.Http5xx)
		}
		mv := read("mv", EndpointsQuery{Service: svc3})
		if pills(mv) != mv.Calls || mv.Calls != 36 {
			t.Errorf("MV: Σ hap %d ≠ Calls %d (36 beklendi)", pills(mv), mv.Calls)
		}
		cov := weightedCoverage(SamplingModeOn, WeightedSinceMarkers(), from.Truncate(time.Minute), "spanmetrics_1m").on()
		t.Logf("mv calls=%d Σhap=%d (MV ağırlık kapsamı=%v) · ham calls=%d Σhap=%d", mv.Calls, pills(mv), cov, raw.Calls, pills(raw))
	})
}
