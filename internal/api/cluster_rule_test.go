package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestRewriteClusterRule(t *testing.T) {
	q := url.Values{
		"clusterRule": {"1"}, "groupBy": {"cluster,service.name"}, "agg": {"p95"},
		"filters":     {`[{"k":"resource.k8s.cluster.name","op":"=","v":["ocp-a"]}]`},
		"dsl":         {`resource.openshift.cluster.name = "ocp-b"`},
		"selFilters":  {`[{"k":"http.route","op":"=","v":["/a"]}]`},
		"filterGroup": {`{"join":"OR","filters":[{"k":"cluster","op":"=","v":["ocp-a"]}],"groups":[]}`},
	}
	rewriteClusterRule(q)
	if q.Has("clusterRule") || q.Get("groupBy") != "cluster.resolved,service.name" || q.Get("agg") != "p95" {
		t.Errorf("%v", q)
	}
	fs, err := parseFiltersAndDSL(q.Get("filters"), q.Get("dsl"))
	if err != nil || len(fs) != 2 || fs[0].Key != chstore.ClusterRuleKey || fs[1].Key != chstore.ClusterRuleKey || fs[1].Values[0] != "ocp-b" || q.Get("dsl") != "" {
		t.Errorf("filters = %v %v dsl=%q", fs, err, q.Get("dsl"))
	}
	if q.Get("selFilters") != `[{"k":"http.route","op":"=","v":["/a"]}]` {
		t.Errorf("cluster anahtarı olmayan süzgeç değişti: %s", q.Get("selFilters"))
	}
	if g, err := parseFilterGroup(q.Get("filterGroup")); err != nil || g.Filters[0].Key != chstore.ClusterRuleKey || g.Join != "OR" {
		t.Errorf("group = %v %v", g, err)
	}
}

// Bozuk süzgeç olduğu gibi kalır: 400'ü handler verir.
func TestRewriteClusterRuleBadInput(t *testing.T) {
	q := url.Values{"clusterRule": {"1"}, "filters": {`[{"k":"cluster"`}, "filterGroup": {`{`}, "dsl": {`cluster = = x`}}
	rewriteClusterRule(q)
	if q.Get("filters") != `[{"k":"cluster"` || q.Get("filterGroup") != "{" || q.Get("dsl") != "cluster = = x" {
		t.Errorf("%v", q)
	}
}

func TestWithClusterRuleOnlyWhenAsked(t *testing.T) {
	calls := 0
	l := &clusterRuleLoader{fetch: func(context.Context) ([]string, error) { calls++; return nil, nil }, set: func([]string) {}}
	var got string
	h := l.middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.RawQuery }))
	for _, c := range []struct {
		raw, want string
		calls     int
	}{
		{"groupBy=cluster&agg=p95", "groupBy=cluster&agg=p95", 0}, // Explore dışı: bayt bayt aynı
		{"groupBy=service.name&clusterRule=1", "groupBy=service.name", 0},
		{"groupBy=cluster&clusterRule=1", "groupBy=cluster.resolved", 1},
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/spans/metric?"+c.raw, nil))
		if got != c.want || calls != c.calls {
			t.Errorf("%s → %s (%d okuma)", c.raw, got, calls)
		}
	}
}

func TestClusterRuleLoader(t *testing.T) {
	now := time.Now()
	calls := 0
	var fail error
	var last []string
	l := &clusterRuleLoader{
		registry: func() []string { return []string{"reg"} },
		fetch:    func(context.Context) ([]string, error) { calls++; return []string{"seen"}, fail },
		set:      func(n []string) { last = n },
		now:      func() time.Time { return now },
	}
	ctx := context.Background()
	// Okunamadı: yalnız kayıt adları; 30 sn boyunca yeniden denenmez.
	fail = errors.New("ch yok")
	l.ensure(ctx)
	l.ensure(ctx)
	if calls != 1 || strings.Join(last, ",") != "reg" {
		t.Fatalf("calls=%d last=%v", calls, last)
	}
	fail, now = nil, now.Add(31*time.Second)
	l.ensure(ctx)
	l.wait()
	if calls != 2 || strings.Join(last, ",") != "reg,seen" {
		t.Fatalf("calls=%d last=%v", calls, last)
	}
	// Taze: okuma yok. Bayat + hata: önceki ad listesi korunur.
	l.ensure(ctx)
	fail, now = errors.New("ch yok"), now.Add(6*time.Minute)
	l.ensure(ctx)
	l.wait()
	if calls != 3 || strings.Join(last, ",") != "reg,seen" {
		t.Fatalf("calls=%d last=%v", calls, last)
	}
}

// Yavaş okuma isteği bekletmez.
func TestClusterRuleLoaderBounded(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	l := &clusterRuleLoader{maxWait: 20 * time.Millisecond, set: func([]string) {},
		fetch: func(context.Context) ([]string, error) { <-block; return nil, nil }}
	start := time.Now()
	l.ensure(context.Background())
	if time.Since(start) > time.Second {
		t.Error("bekletti")
	}
}

func TestClusterRuleKeyTag(t *testing.T) {
	defer chstore.SetKnownClusters(nil)
	chstore.SetKnownClusters([]string{"a", "b"})
	plain, rule := "groupBy=cluster", "groupBy=cluster.resolved"
	if clusterRuleKeyTag(plain) != "" {
		t.Error("kural yokken anahtar değişti")
	}
	one := clusterRuleKeyTag(rule)
	chstore.SetKnownClusters([]string{"a", "c"})
	if one == "" || clusterRuleKeyTag(rule) == one {
		t.Error("anahtar ad kümesini taşımıyor")
	}
}
