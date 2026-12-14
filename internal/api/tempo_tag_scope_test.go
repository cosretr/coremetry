package api

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// v0.10.2635 — operator-reported: Grafana Tempo aramasında servis seçilince
// Span Name listesi yine bütün span adlarını gösteriyordu; uç, Grafana'nın
// `q` parametresinde yolladığı servis süzgecini okumuyordu.
func TestTempoQueryServices(t *testing.T) {
	for _, c := range []struct {
		q    string
		want []string
	}{
		{`{resource.service.name="checkout"}`, []string{"checkout"}},
		{`{ resource.service.name = "checkout" && span.http.method = "GET" }`, []string{"checkout"}},
		{`{.service.name="a"}`, []string{"a"}},
		{`{span.http.route="/a=b" && resource.service.name="svc-1"}`, []string{"svc-1"}},
		{`{duration>100ms && resource.service.name="x"}`, []string{"x"}},
		{`{resource.service.name=~"b|a"}`, []string{"a", "b"}},
		{`{resource.service.name=~"a\\.b|c"}`, []string{"a.b", "c"}},
		{`{resource.service.name=~"pay.*"}`, nil}, // gerçek düzenli ifade: daraltma yok
		{`{resource.service.name!="a"}`, nil},
		{`{resource.service.name!~"a|b"}`, nil},
		{`{resource.service.name="a" || resource.service.name="b"}`, nil},
		// Grafana çoklu seçim ("=" işleci): parantezli VEYA grubu.
		{`{(resource.service.name="b" || resource.service.name="a") && name="x"}`, []string{"a", "b"}},
		{`{(span.x="1" || span.x="2") && resource.service.name="s"}`, []string{"s"}},
		{`{(resource.service.name="a" || span.foo="b")}`, nil},
		{`{(resource.service.name!="a" && resource.service.name!="b")}`, nil},
		{`{name="GET /x"}`, nil},
		{`{}`, nil},
		{``, nil},
	} {
		if got := tempoQueryServices(c.q); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, beklenen %v", c.q, got, c.want)
		}
	}
}

func TestTempoScopedNamesSQL(t *testing.T) {
	sql, args := tempoScopedNamesSQL([]string{"a", "b"})
	for _, h := range []string{"FROM operation_summary_5m", "service_name IN (?, ?)", "INTERVAL 24 HOUR", "LIMIT 500", "max_execution_time = 5"} {
		if !strings.Contains(sql, h) {
			t.Errorf("SQL'de %q yok:\n%s", h, sql)
		}
	}
	if strings.Contains(sql, "FROM spans") {
		t.Errorf("span adları ham spans'ten okunmamalı:\n%s", sql)
	}
	if !reflect.DeepEqual(args, []any{"a", "b"}) {
		t.Errorf("args %v", args)
	}
}

func TestTempoAttrValuesSQLScopedToService(t *testing.T) {
	win := int64(time.Hour / time.Second)
	sql, args := tempoAttrValuesSQL(tempoTagValuePlan("span.http.route"), "checkout")
	if n := strings.Count(sql, "service_name IN (?)"); n != 1 {
		t.Errorf("tek bacakta bir servis süzgeci bekleniyordu, %d:\n%s", n, sql)
	}
	if want := []any{"http.route", win, "checkout", "http.route"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args %v, beklenen %v", args, want)
	}
	sql, args = tempoAttrValuesSQL(tempoTagValuePlan("http.route"), "a", "b")
	if n := strings.Count(sql, "service_name IN (?, ?)"); n != 2 {
		t.Errorf("iki bacağın ikisi de süzülmeli, %d", n)
	}
	if len(args) != 10 {
		t.Errorf("args %v", args)
	}
	// Servis yokken sorgu değişmez.
	if sql, _ := tempoAttrValuesSQL(tempoTagValuePlan("span.http.route")); strings.Contains(sql, "service_name") {
		t.Errorf("servissiz sorguda servis süzgeci olmamalı:\n%s", sql)
	}
}

func TestTempoTagScopeKey(t *testing.T) {
	if tempoTagScopeKey([]string{"a", "b"}) != tempoTagScopeKey([]string{"b", "a"}) {
		t.Error("anahtar sıradan bağımsız olmalı")
	}
	seen := map[string]string{}
	for _, set := range [][]string{nil, {"a"}, {"b"}, {"a", "b"}, {"ab"}} {
		k := tempoTagScopeKey(set)
		if prev, dup := seen[k]; dup {
			t.Errorf("%v ile %s aynı anahtarı aldı", set, prev)
		}
		seen[k] = strings.Join(set, ",")
	}
}
