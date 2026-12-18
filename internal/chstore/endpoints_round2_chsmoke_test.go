//go:build chsmoke

package chstore

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"
	"time"
)

// TestCHSmokeEndpointsRound2 — 2026-12-18 (Endpoints tur 2): değişen okumalar
// GERÇEK ClickHouse'ta.
//
//   - EP-9: GET + POST taşıyan rota satırı method KÜMESİNİ döndürür (MV yolu
//     sidecar'dan, env süzgeçli ham yoldan).
//   - EP-4 / EP-12: OnlyServices / OnlyPaths ile çağrıya göre ilk 1'e girmeyen
//     kısa "/" rotası da tam yolla bulunur (iki yolda).
//   - EP-3: detay durum dağılımı ve hatalı trace'ler method'a daralır.
func TestCHSmokeEndpointsRound2(t *testing.T) {
	st := smokeStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	stamp := time.Now().UnixNano()
	svc := fmt.Sprintf("orders-api-r2-%d", stamp)
	env := fmt.Sprintf("smoke-env-r2-%d", stamp)
	base := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Minute)

	seed := func(route, method string, status, n, offset int) {
		t.Helper()
		q := fmt.Sprintf(`INSERT INTO spans (trace_id, span_id, name, service_name, kind, time, duration, status_code,
			deploy_env, http_route, http_method, http_status)
			SELECT concat('%[1]s-%[9]d-', toString(number)), concat('%[1]s-%[9]d-', toString(number)), '%[3]s %[2]s', '%[1]s', 'server',
			       toDateTime64(%[4]d + number + %[9]d, 9, 'UTC'), 5000000, if(%[5]d >= 500, 'error', 'ok'),
			       '%[6]s', '%[2]s', '%[3]s', %[5]d
			FROM numbers(%[7]d)`, svc, route, method, base.Unix(), status, env, n, 0, offset)
		if err := st.conn.Exec(ctx, q); err != nil {
			t.Fatalf("tohum: %v", err)
		}
	}
	seed("/", "GET", 200, 10, 0)
	seed("/", "POST", 500, 3, 100)
	seed("/orders", "GET", 200, 50, 200)
	seed("/orders/123", "GET", 200, 2, 300)
	seed("/orders/456", "GET", 200, 2, 400)

	from, to := base.Add(-time.Hour), time.Now().UTC().Add(time.Minute)
	find := func(rows []EndpointRow, path string) *EndpointRow {
		for i := range rows {
			if rows[i].Service == svc && rows[i].Path == path {
				return &rows[i]
			}
		}
		return nil
	}

	for _, tc := range []struct {
		name string
		env  string
	}{{"mv", ""}, {"ham", env}} {
		t.Run("EP-9 method kümesi "+tc.name, func(t *testing.T) {
			rows, err := st.GetEndpoints(ctx, EndpointsQuery{From: from, To: to, Service: svc, Env: tc.env, Limit: 10})
			if err != nil {
				t.Fatal(err)
			}
			r := find(rows, "/")
			if r == nil {
				t.Fatalf("/ satırı yok: %+v", rows)
			}
			// Birincil önce, kalanı alfabetik (sortEndpointMethods). Ham yolda
			// birincil kova başına anyHeavy'nin anyHeavy'si: GET ve POST ayrı
			// dakikalarda tek kova olunca eşit, hangisinin seçileceği belirsiz.
			// Bu yüzden sırayı birincile göre, kümeyi sıralı karşılaştır.
			if len(r.Methods) == 0 || r.Methods[0] != r.Method {
				t.Errorf("methods=%v birincil %q ile başlamalı", r.Methods, r.Method)
			}
			got := append([]string(nil), r.Methods...)
			sort.Strings(got)
			if !reflect.DeepEqual(got, []string{"GET", "POST"}) {
				t.Errorf("methods=%v (GET, POST beklendi; birincil %q)", r.Methods, r.Method)
			}
		})
		t.Run("EP-12 tam yol "+tc.name, func(t *testing.T) {
			top, err := st.GetEndpoints(ctx, EndpointsQuery{From: from, To: to, Service: svc, Env: tc.env, Limit: 1, Sort: "calls", Dir: "desc"})
			if err != nil {
				t.Fatal(err)
			}
			if find(top, "/") != nil {
				t.Fatalf("ön koşul: / ilk 1'de olmamalı: %+v", top)
			}
			rows, err := st.GetEndpoints(ctx, EndpointsQuery{From: from, To: to, Service: svc, Env: tc.env, Limit: 1,
				OnlyServices: []string{svc}, OnlyPaths: []string{"/"}})
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 || find(rows, "/") == nil || rows[0].Calls != 13 {
				t.Errorf("tam yol / tek satır, 13 çağrı beklendi: %+v", rows)
			}
		})
	}

	t.Run("EP-12 şekil kipi tam yol", func(t *testing.T) {
		for _, e := range []string{"", env} {
			rows, err := st.GetEndpoints(ctx, EndpointsQuery{From: from, To: to, Service: svc, Env: e, Limit: 5, BySignature: true,
				OnlyServices: []string{svc}, OnlyPaths: []string{"/orders/:id"}})
			if err != nil {
				t.Fatalf("env=%q: %v", e, err)
			}
			if len(rows) != 1 || rows[0].Path != "/orders/:id" || rows[0].Calls != 4 {
				t.Errorf("env=%q: /orders/:id tek satır, 4 çağrı beklendi: %+v", e, rows)
			}
		}
	})

	t.Run("EP-3 detay method kapsamı", func(t *testing.T) {
		q := EndpointDetailQuery{Service: svc, Path: "/", From: from, To: to}
		all, err := st.EndpointStatusBreakdown(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		q.Method = "GET"
		get, err := st.EndpointStatusBreakdown(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if all.Http5xx != 3 || get.Http5xx != 0 || get.Http2xx != 10 {
			t.Errorf("tüm: 5xx=%d (3); GET: 2xx=%d (10) 5xx=%d (0)", all.Http5xx, get.Http2xx, get.Http5xx)
		}
		ft, err := st.EndpointFailingTraces(ctx, q, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(ft) != 0 {
			t.Errorf("GET kapsamında hatalı trace olmamalı: %+v", ft)
		}
	})
}
