//go:build chsmoke

// exception_type_breakdown_chsmoke_test.go — top_errors exception=<ad>
// detayının operasyon × pod okuması GERÇEK ClickHouse'ta: alias'lı GROUP BY,
// Scan tipleri (count UInt64, ns Int64), error.type yolu, servis / tip /
// pencere süzgeci.
package chstore

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestCHSmokeExceptionTypeBreakdown(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tag := fmt.Sprintf("%d", now.UnixNano())
	svc, other := "orders-"+tag, "billing-"+tag
	typ := "java.net.SocketTimeoutException"
	type sp struct {
		trace, svc, name, pod, typ string
		ago                        time.Duration
	}
	seed := []sp{
		{"t1-" + tag, svc, "POST /api/orders", "orders-0", typ, 10 * time.Minute},
		{"t2-" + tag, svc, "POST /api/orders", "orders-0", typ, 5 * time.Minute},
		{"t3-" + tag, svc, "POST /api/orders", "orders-1", typ, 20 * time.Minute},
		{"t4-" + tag, svc, "GET /api/orders", "", typ, 30 * time.Minute},
		{"t5-" + tag, svc, "POST /api/orders", "orders-0", "java.lang.IllegalStateException", 10 * time.Minute}, // başka tip
		{"t6-" + tag, other, "POST /api/orders", "orders-0", typ, 10 * time.Minute},                             // başka servis
		{"t7-" + tag, svc, "POST /api/orders", "orders-0", typ, 3 * time.Hour},                                  // pencere dışı
	}
	for _, s := range seed {
		// k8s_pod MATERIALIZED terfi kolonu (promoted_attr.go): resource k8s.pod.name'den dolar.
		rk, rv := []string{}, []string{}
		if s.pod != "" {
			rk, rv = []string{"k8s.pod.name"}, []string{s.pod}
		}
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, kind, status_code, name, time, duration, attr_keys, attr_values, res_keys, res_values)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.trace, "s1", s.svc, "server", "error", s.name, now.Add(-s.ago), int64(800_000), []string{"error.type"}, []string{s.typ}, rk, rv); err != nil {
			t.Fatal(err)
		}
	}
	cells, err := st.ExceptionTypeBreakdown(ctx, svc, typ, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatalf("GERÇEK ClickHouse'ta hata: %v", err)
	}
	got := map[string]uint64{}
	var total uint64
	for _, c := range cells {
		got[c.Operation+"|"+c.Pod] = c.Count
		total += c.Count
		if c.LastSeen <= 0 || c.SampleTraceID == "" {
			t.Errorf("hücre son görülme / örnek trace taşımalı: %+v", c)
		}
	}
	want := map[string]uint64{"POST /api/orders|orders-0": 2, "POST /api/orders|orders-1": 1, "GET /api/orders|": 1}
	if total != 4 || len(got) != len(want) {
		t.Fatalf("hücreler %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %d, want %d", k, got[k], v)
		}
	}
}

// TestCHSmokeErrorMessageSearch — top_errors contains=<metin>: pencere
// fonksiyonlu GROUP BY, Scan tipleri, harf duyarsız eşleşme, servis süzgeci,
// istemci span'inin karşı tarafı, toplamın LIMIT'ten önce sayılması.
func TestCHSmokeErrorMessageSearch(t *testing.T) {
	st := smokeStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tag := fmt.Sprintf("%d", now.UnixNano())
	gw, bff := "gateway-"+tag, "web-bff-"+tag
	type sp struct {
		svc, name, kind, status, msg string
		ak, av                       []string
		ago                          time.Duration
	}
	seed := []sp{
		{gw, "Gateway.Establish", "server", "error", "jwt signature expired", nil, nil, 10 * time.Minute},
		{gw, "Gateway.Establish", "server", "error", "JWT signature expired", nil, nil, 20 * time.Minute},
		{gw, "Gateway.Establish", "server", "error", "pool exhausted", nil, nil, 20 * time.Minute},     // metin yok
		{gw, "Gateway.Establish", "server", "ok", "JWT fine", nil, nil, 20 * time.Minute},              // hata değil
		{gw, "Gateway.Establish", "server", "error", "JWT signature expired", nil, nil, 3 * time.Hour}, // pencere dışı
		{bff, "gateway/Establish", "client", "error", "JWT rejected", []string{"peer.service"}, []string{gw}, 5 * time.Minute},
	}
	for i, s := range seed {
		ak, av := s.ak, s.av
		if ak == nil {
			ak, av = []string{}, []string{}
		}
		if err := st.conn.Exec(ctx, `INSERT INTO spans (trace_id, span_id, service_name, kind, status_code, status_msg, name, time, duration, attr_keys, attr_values)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("m%d-%s", i, tag), "s1", s.svc, s.kind, s.status, s.msg, s.name, now.Add(-s.ago), int64(800_000), ak, av); err != nil {
			t.Fatal(err)
		}
	}
	res, err := st.ErrorMessageSearch(ctx, ErrorMessageQuery{Services: []string{gw, bff}, Text: "jwt", From: now.Add(-time.Hour), To: now.Add(time.Second)})
	if err != nil {
		t.Fatalf("GERÇEK ClickHouse'ta hata: %v", err)
	}
	if res.Total != 3 || res.GroupCount != 3 || res.FirstSeen <= 0 || res.LastSeen < res.FirstSeen {
		t.Fatalf("toplam / grup / zaman: %+v", res)
	}
	var client bool
	for _, g := range res.Groups {
		if g.Kind == "client" && g.Service == bff && g.Message == "JWT rejected" {
			client = true
		}
		if g.SampleTraceID == "" {
			t.Errorf("örnek trace yok: %+v", g)
		}
	}
	if !client {
		t.Fatalf("istemci span'i eşleşmeli: %+v", res.Groups)
	}
	one, err := st.ErrorMessageSearch(ctx, ErrorMessageQuery{Services: []string{gw}, Text: "JWT", From: now.Add(-time.Hour), To: now.Add(time.Second)})
	if err != nil || one.Total != 2 {
		t.Fatalf("servis süzgeci: %+v %v", one, err)
	}
	none, err := st.ErrorMessageSearch(ctx, ErrorMessageQuery{Services: []string{gw}, Text: "no-such-text-" + tag, From: now.Add(-time.Hour), To: now})
	if err != nil || none.Total != 0 || len(none.Groups) != 0 {
		t.Fatalf("eşleşme yok: %+v %v", none, err)
	}
	if _, err := st.ErrorMessageSearch(ctx, ErrorMessageQuery{Text: "jwt", From: now.Add(-2 * time.Hour), To: now}); err != nil {
		t.Fatalf("filo yolu: %v", err)
	}
}
