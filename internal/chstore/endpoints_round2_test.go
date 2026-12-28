package chstore

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// endpoints_round2_test.go — 2026-12-18 (Endpoints tur 2).
//
//   - EP-3: detay okumaları method kapsamını taşır (http_method = ?).
//   - EP-4 / EP-12: OnlyServices / OnlyPaths anahtar süzgeci (prior okuma ve
//     detayın tam yol araması) iki yolda da aynı yardımcıdan.
//   - EP-9: satır method KÜMESİNİ taşır (sidecar + ham yol).

func TestEndpointsKeyFilter(t *testing.T) {
	sql, args := endpointsKeyFilter("http_route", false, nil, nil)
	if sql != "" || len(args) != 0 {
		t.Fatalf("boş liste koşul eklememeli: %q %v", sql, args)
	}
	sql, args = endpointsKeyFilter("http_route", false, []string{"orders-api"}, []string{"/"})
	if sql != " AND service_name IN (?) AND http_route IN (?)" {
		t.Errorf("ham: %q", sql)
	}
	if !reflect.DeepEqual(args, []any{[]string{"orders-api"}, []string{"/"}}) {
		t.Errorf("ham arg: %v", args)
	}
	sql, args = endpointsKeyFilter("http_route", true, []string{"orders-api"}, []string{"/orders/:id"})
	if !strings.Contains(sql, opSigWrap("http_route")+" IN (?)") {
		t.Errorf("şekil kipi opSigWrap üzerinde karşılaştırmalı: %q", sql)
	}
	// Bağ sırası metindeki ? sırası: servis, regex'ler, yollar.
	if strings.Count(sql, "?") != len(args) {
		t.Errorf("? %d ≠ arg %d", strings.Count(sql, "?"), len(args))
	}
	if !reflect.DeepEqual(args[len(args)-1], []string{"/orders/:id"}) {
		t.Errorf("son arg yol listesi olmalı: %v", args)
	}
}

func TestSortEndpointMethods(t *testing.T) {
	got := sortEndpointMethods("POST", []string{"GET", "", "POST", "DELETE", "GET"})
	if !reflect.DeepEqual(got, []string{"POST", "DELETE", "GET"}) {
		t.Errorf("birincil önce, kalan alfabetik, boş/tekrar yok: %v", got)
	}
	if sortEndpointMethods("", []string{""}) != nil {
		t.Error("boş küme nil olmalı")
	}
	many := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"}
	if n := len(sortEndpointMethods("Z", many)); n != endpointMethodsCap {
		t.Errorf("tavan %d, gelen %d", endpointMethodsCap, n)
	}
}

func TestEndpointSidecarCarriesMethodSet(t *testing.T) {
	for _, w := range []bool{false, true} {
		sql := endpointStatusSidecarSQL("http_route", w)
		if !strings.Contains(sql, "groupUniqArray("+endpointMethodsCapSQL+")(http_method) AS methods") {
			t.Errorf("sidecar method kümesini döndürmeli (weighted=%v):\n%s", w, sql)
		}
	}
}

// funcBody — summary_bucket_bound_test.go (aynı paket).

func TestEndpointsReadsHonourKeyFilterAndMethodSet(t *testing.T) {
	raw := funcBody(t, "endpoints.go", "func (s *Store) getEndpointsRaw(")
	if !strings.Contains(raw, "endpointsKeyFilter(pathExpr, bySignature, q.OnlyServices, q.OnlyPaths)") {
		t.Error("ham yol OnlyServices/OnlyPaths süzgecini uygulamalı")
	}
	if !strings.Contains(raw, "groupUniqArrayArray(") || !strings.Contains(raw, "sortEndpointMethods(r.Method, methods)") {
		t.Error("ham yol method kümesini döndürmeli")
	}
	mv := funcBody(t, "endpoints.go", "func (s *Store) readEndpointsMV(")
	if !strings.Contains(mv, "endpointsKeyFilter(dimCol, q.BySignature, q.OnlyServices, q.OnlyPaths)") {
		t.Error("MV yolu OnlyServices/OnlyPaths süzgecini uygulamalı")
	}
	for _, fn := range []string{
		"func (s *Store) EndpointLatencyHistogram(",
		"func (s *Store) EndpointTopExceptions(",
	} {
		if !strings.Contains(funcBody(t, "endpoints_detail.go", fn), "endpointMethodPred(&wc, q.Method)") {
			t.Errorf("%s method kapsamını taşımalı", fn)
		}
	}
}

func TestEndpointDetailWhereMethod(t *testing.T) {
	st := &Store{}
	q := EndpointDetailQuery{Service: "orders-api", Path: "/orders", From: time.Unix(0, 0), To: time.Unix(60, 0)}
	w0 := st.endpointDetailWhere(q)
	if strings.Contains(w0.sql(), "http_method") {
		t.Error("method yokken koşul eklenmemeli")
	}
	q.Method = "GET"
	wc := st.endpointDetailWhere(q)
	if !strings.Contains(wc.sql(), "http_method = ?") {
		t.Fatalf("method koşulu yok: %s", wc.sql())
	}
	if wc.args[len(wc.args)-1] != "GET" {
		t.Errorf("son arg GET olmalı: %v", wc.args)
	}
	oc := opCardWhere(OpCallTreeQuery{EndpointDetailQuery: q}, "cluster")
	if !strings.Contains(oc.sql(), "http_method = ?") {
		t.Errorf("operasyon kartı da method'a daralmalı: %s", oc.sql())
	}
	oc = opCardWhere(OpCallTreeQuery{EndpointDetailQuery: q, Entry: EntryRPC}, "cluster")
	if strings.Contains(oc.sql(), "http_method") {
		t.Errorf("RPC girişinde HTTP fiili uygulanmaz: %s", oc.sql())
	}
}
