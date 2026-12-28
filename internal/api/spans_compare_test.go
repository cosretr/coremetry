package api

// spans_compare_test.go — explore-ab S4: istek çözümü, önbellek anahtarı ve
// sınır hatalarının iki dilli gövdesi. Okumanın kendisi:
// internal/chstore/spans_compare_*test.go.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func compareReq(kv ...string) *http.Request {
	q := url.Values{"from": {"1700000000000000000"}, "to": {"1700003600000000000"}}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return httptest.NewRequest("GET", spansComparePath+"?"+q.Encode(), nil)
}

const (
	fEast = `[{"k":"cluster","op":"=","v":["east-1"]}]`
	fWest = `[{"k":"cluster","op":"=","v":["west-2"]}]`
	fTwo  = `[{"k":"kind","op":"=","v":["server"]},{"k":"name","op":"=","v":["x"]}]`
	fTwoR = `[{"k":"name","op":"=","v":["x"]},{"k":"kind","op":"=","v":["server"]}]`
)

func TestParseSpansCompare(t *testing.T) {
	q, bad := parseSpansCompare(compareReq("groupBy", "service.name,cluster,service.name", "filters", fTwo, "dsl", `host.name = "h"`, "aFilters", fEast, "bFilters", fWest))
	if bad != nil || strings.Join(q.Keys, ",") != "cluster,service.name" || len(q.Filters) != 3 || q.A[0].Values[0] != "east-1" || q.B[0].Values[0] != "west-2" {
		t.Fatalf("%+v %+v", q, bad)
	}
	for name, c := range map[string]struct {
		r    *http.Request
		code string
	}{
		"aralık yok":    {compareReq("from", ""), "range"},
		"ters aralık":   {compareReq("to", "1"), "range"},
		"dört alan":     {compareReq("groupBy", "a,b,c,d"), "keys"},
		"B, A'sız":      {compareReq("bFilters", fWest), "sides"},
		"bozuk A":       {compareReq("aFilters", "[{"), "filter"},
		"bilinmeyen op": {compareReq("bFilters", `[{"k":"a","op":"contains","v":["x"]}]`, "aFilters", fEast), "filter"},
		"bozuk grup":    {compareReq("filterGroup", "{"), "filter"},
		"bozuk DSL":     {compareReq("dsl", "a"), "filter"},
		"bozuk seçim":   {compareReq("rank", "p95"), "filter"},
	} {
		_, bad := parseSpansCompare(c.r)
		if bad == nil || bad.Code != c.code || bad.Error == "" || bad.ErrorTr == "" || bad.Error == bad.ErrorTr {
			t.Errorf("%s: %+v", name, bad)
		}
	}
	w := httptest.NewRecorder()
	(&Server{}).spansCompare(w, compareReq("groupBy", "a,b,c,d"))
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"errorTr":"Tablo en çok 3 alana`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestSpansCompareKey(t *testing.T) {
	now := time.Unix(1700100000, 0) // pencere canlı değil: mutlak anahtar
	off := chstore.SpansCompareWeight{Mode: "off"}
	key := func(w chstore.SpansCompareWeight, kv ...string) string {
		t.Helper()
		q, bad := parseSpansCompare(compareReq(kv...))
		if bad != nil {
			t.Fatalf("%v: %+v", kv, bad)
		}
		return spansCompareKey(q, w, now)
	}
	base := []string{"groupBy", "cluster,name,service.name", "filters", fTwo, "aFilters", fEast, "bFilters", fWest}
	with := func(kv ...string) []string { return append(append([]string(nil), base...), kv...) }
	k0 := key(off, base...)

	// Aynı soru, başka yazım → aynı anahtar.
	for name, kv := range map[string][]string{
		"boyut sırası":  with("groupBy", "service.name,cluster,name"),
		"yinelenen":     with("groupBy", "name,name,service.name,cluster"),
		"süzgeç sırası": with("filters", fTwoR),
		"refresh":       with("refresh", "1"),
	} {
		if key(off, kv...) != k0 {
			t.Errorf("%s anahtarı değiştirdi", name)
		}
	}

	// Her girdi anahtara girer (v0.5.187).
	since := time.Unix(1, 0)
	seen := map[string]string{k0: "taban"}
	add := func(name, k string) {
		if prev, dup := seen[k]; dup {
			t.Errorf("%s ile %s aynı anahtar", name, prev)
		}
		seen[k] = name
	}
	add("boyut", key(off, with("groupBy", "cluster,name")...))
	add("listeye seçim", key(off, with("rank", "count")...))
	add("aynı sayıda başka boyut", key(off, with("groupBy", "cluster,kind,name")...))
	add("ortak süzgeç", key(off, with("filters", fEast)...))
	add("DSL", key(off, with("dsl", `host.name = "h"`)...))
	add("grup", key(off, with("filterGroup", `{"join":"OR","filters":`+fTwo+`}`)...))
	add("grup birleşimi", key(off, with("filterGroup", `{"join":"AND","filters":`+fTwo+`}`)...))
	add("A ile B yer değiştirdi", key(off, with("aFilters", fWest, "bFilters", fEast)...))
	add("B yok", key(off, with("bFilters", "")...))
	add("taraf ortak süzgeçte", key(off, with("bFilters", "", "aFilters", "", "filters", fEast)...))
	add("from", key(off, with("from", "1699990000000000000")...))
	add("to", key(off, with("to", "1700007200000000000")...))
	add("kip", key(chstore.SpansCompareWeight{Mode: "on", Applied: true}, base...))
	add("kural", key(chstore.SpansCompareWeight{Mode: "on", Applied: true, Rules: 1}, base...))
	add("açılış anı", key(chstore.SpansCompareWeight{Mode: "on", Applied: true, Rules: 1, Since: &since}, base...))
}

// Cluster adı kuralı iki tarafı da çevirir; bilinen adlar anahtara serveCached'te girer.
func TestSpansCompareClusterRule(t *testing.T) {
	r := compareReq("groupBy", "service.name,cluster", "aFilters", fEast, "bFilters", fWest, "clusterRule", "1")
	q := r.URL.Query()
	rewriteClusterRule(q)
	r.URL.RawQuery = q.Encode()
	got, bad := parseSpansCompare(r)
	if bad != nil || got.Keys[0] != chstore.ClusterRuleKey || got.A[0].Key != chstore.ClusterRuleKey || got.B[0].Key != chstore.ClusterRuleKey {
		t.Fatalf("%+v %+v", got, bad)
	}
	t.Cleanup(func() { chstore.SetKnownClusters(nil) })
	chstore.SetKnownClusters([]string{"east-1"})
	if clusterRuleKeyTag(r.URL.RawQuery) == "" {
		t.Error("bilinen adlar anahtara girmiyor")
	}
}

func TestWriteSpansCompareErr(t *testing.T) {
	here, other := compareReq(), httptest.NewRequest("GET", "/api/spans/metric", nil)
	memory := errors.New("spans compare (groups): code: 241, message: (total) memory limit exceeded")
	for name, c := range map[string]struct {
		r      *http.Request
		err    error
		status int
		code   string
	}{
		"bellek":             {here, memory, 413, "memory"},
		"süre":               {here, errors.New("code: 159, message: Timeout exceeded: elapsed 25001 ms"), 504, "timeout"},
		"istemci zamanı":     {here, fmt.Errorf("x: %w", context.DeadlineExceeded), 504, "timeout"},
		"olumsuz önbellek":   {here, negCachedErr{msg: "code: 159, message: Timeout exceeded"}, 504, "timeout"},
		"derlenmeyen süzgeç": {here, fmt.Errorf("%w: filter", chstore.ErrSpansCompareInput), 400, "filter"},
		"başka hata":         {here, errors.New("code: 47, unknown identifier"), 0, ""},
		"istemci gitti":      {here, context.Canceled, 0, ""},
		"başka uç":           {other, memory, 0, ""},
	} {
		w := httptest.NewRecorder()
		wrote := writeSpansCompareErr(w, c.r, c.err)
		if wrote != (c.status != 0) {
			t.Errorf("%s: yazıldı=%v", name, wrote)
			continue
		}
		if !wrote {
			continue
		}
		var b spansCompareErrBody
		if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || w.Code != c.status || b.Code != c.code || b.Error == "" || b.ErrorTr == "" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "elapsed") || strings.Contains(w.Body.String(), "code: ") {
			t.Errorf("%s: ham sunucu metni sızdı: %s", name, w.Body)
		}
	}
}
