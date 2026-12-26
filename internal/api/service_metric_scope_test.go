package api

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

// v0.10.2721 (H6/H19) — /metric-throughput ve /metric-red ortam + cluster
// kapsamı. Adlar sentetik.

func scopeVMSource() fakeVMRedSource {
	return fakeVMRedSource{redFixtureSource("s", []string{"http.response.status_code"}), &fakeVMReader{
		lm: vmetrics.LabelMap{Cluster: "k8s_cluster_name"},
		values: map[string][]string{
			"deployment_environment_name": {"prod", "uat"},
			"k8s_cluster_name":            {"cl-a", "cl-b"},
		}}}
}

var (
	wantScopeEnv = chstore.FilterExpr{Key: "deployment_environment_name", Op: "=", Values: []string{"uat"}}
	wantScopeClu = chstore.FilterExpr{Key: "k8s_cluster_name", Op: "=", Values: []string{"cl-a"}}
)

// VM'de throughput sorgusu ortamı ve cluster'ı canlı etiket değeriyle taşır.
func TestThroughputScopeFiltersReachQuery_v0102720(t *testing.T) {
	_, to := epFixtureWindow()
	s := &Server{}
	for _, tc := range []struct {
		env, cluster string
		want         []chstore.FilterExpr
		wider        bool
	}{
		{"", "", nil, false},
		{"uat", "", []chstore.FilterExpr{wantScopeEnv}, false},
		{"uat", "cl-a", []chstore.FilterExpr{wantScopeEnv, wantScopeClu}, false},
		{"", "cl-a", []chstore.FilterExpr{wantScopeClu}, false},
		{"yok", "", nil, true},
		{"", "cl-yok", nil, true},
	} {
		src := scopeVMSource()
		sc := s.resolveMetricPageScope(context.Background(), src, "orders-api", tc.env, tc.cluster, "", to)
		if sc.Wider != tc.wider {
			t.Errorf("env=%q cluster=%q wider=%v", tc.env, tc.cluster, sc.Wider)
		}
		empty := false
		base := chstore.MetricQueryFilter{Name: "m", Service: "orders-api"}
		if _, err := withPageScopeRate(src.QueryMetricCountRate, sc, true, &empty)(context.Background(), base, "rate"); err != nil {
			t.Fatal(err)
		}
		if got := src.filters[len(src.filters)-1]; !reflect.DeepEqual(got, tc.want) {
			t.Errorf("env=%q cluster=%q sorgu süzgeci %+v, beklenen %+v", tc.env, tc.cluster, got, tc.want)
		}
	}
	// ClickHouse: ortam withEnvFilter'ın işi (iki kez süzülmez), cluster burada.
	ch := redFixtureSource("s", nil)
	ch.name, ch.envOK = metricSourceCH, true
	sc := s.resolveMetricPageScope(context.Background(), ch, "orders-api", "uat", "cl-a", "", to)
	if sc.Wider || !reflect.DeepEqual(sc.Filters, []chstore.FilterExpr{{Key: "cluster", Op: "=", Values: []string{"cl-a"}}}) {
		t.Errorf("CH kapsamı: %+v", sc)
	}
}

// Etiket okunamadı → süzgeç yok ama "daha geniş" söylenir.
func TestThroughputScopeReadError_v0102720(t *testing.T) {
	_, to := epFixtureWindow()
	src := fakeVMRedSource{redFixtureSource("s", nil), &fakeVMReader{valuesErr: errors.New("x")}}
	sc := (&Server{}).resolveMetricPageScope(context.Background(), src, "orders-api", "uat", "cl-a", "", to)
	if !sc.Wider || len(sc.Filters) != 0 || sc.Env == nil || !sc.Env.Failed {
		t.Fatalf("okuma hatası: %+v", sc)
	}
}

// Kapsamda trafik yok ≠ kimlik yok: ilki eşleşmedir (negatif bağ yazılmaz).
func TestPageScopeRateIdentity_v0102720(t *testing.T) {
	scoped := metricPageScope{Filters: []chstore.FilterExpr{wantScopeEnv}}
	one := []chstore.SpanMetricSeries{{GroupKey: []string{"/a"}, Points: []chstore.SpanMetricPoint{{Time: 1, Value: 2}}}}
	for _, tc := range []struct {
		name                    string
		scopedHas, identityHas  bool
		scopedFirst             bool
		wantLen, wantCalls      int
		wantEmpty, wantScopedOK bool
	}{
		{"bağ: kapsamda veri → tek sorgu", true, true, true, 1, 1, false, true},
		{"bağ: kapsam boş, kimlik doğru", false, true, true, 1, 2, true, false},
		{"bağ: bayat", false, false, true, 0, 2, false, false},
		{"keşif: aday tutmuyor → tek sorgu", false, false, false, 0, 1, false, false},
		{"keşif: kapsamda veri", true, true, false, 1, 2, false, true},
		{"keşif: kapsam boş, kimlik doğru", false, true, false, 1, 2, true, false},
	} {
		calls := 0
		rate := func(_ context.Context, f chstore.MetricQueryFilter, _ string) ([]chstore.SpanMetricSeries, error) {
			calls++
			if (len(f.Filters) > 0 && tc.scopedHas) || (len(f.Filters) == 0 && tc.identityHas) {
				return one, nil
			}
			return nil, nil
		}
		empty := false
		ser, err := withPageScopeRate(rate, scoped, tc.scopedFirst, &empty)(context.Background(), chstore.MetricQueryFilter{}, "rate")
		if err != nil {
			t.Fatal(err)
		}
		if len(ser) != tc.wantLen || calls != tc.wantCalls || empty != tc.wantEmpty {
			t.Errorf("%s: seri=%d sorgu=%d boş=%v", tc.name, len(ser), calls, empty)
		}
		if tc.wantScopedOK && !reflect.DeepEqual(ser, one) {
			t.Errorf("%s: kapsamlı seri dönmeli", tc.name)
		}
	}
	out := map[string]any{"series": one}
	putPageScope(out, metricPageScope{Env: &httpEnvScope{Applied: true}}, true)
	if got := out["series"].([]chstore.SpanMetricSeries); len(got) != 0 || out["scopeEmpty"] != true || out["envScope"] == nil {
		t.Errorf("boş kapsam zarfı: %+v", out)
	}
}

// Anahtar: ortam, cluster ve etiket ayarı ayrışır; kapsamsız istek eski anahtar.
func TestMetricScopeCacheKeys_v0102720(t *testing.T) {
	from, to := time.Unix(1000, 0), time.Unix(4600, 0)
	tput := func(env, clu, lm string) string {
		return metricThroughputCacheKey("s", "", "", from, to, 0, "", 180, "0", env, "vm") + metricScopeKeySuffix(env, clu, lm)
	}
	red := func(env, clu, lm string) string {
		return serviceMetricREDKey(serviceMetricREDPlan{Service: "s", From: from, To: to, RateWin: 180, Env: env, Cluster: clu}, "vm", "0", lm)
	}
	for name, key := range map[string]func(a, b, c string) string{"throughput": tput, "red": red} {
		seen := map[string]bool{}
		for _, in := range [][3]string{{"", "", "1"}, {"prod", "", "1"}, {"uat", "", "1"}, {"uat", "", "2"}, {"uat", "cl-a", "1"}, {"uat", "cl-b", "1"}, {"", "cl-a", "1"}} {
			k := key(in[0], in[1], in[2])
			if seen[k] {
				t.Errorf("%s: %v anahtarı çakışıyor: %s", name, in, k)
			}
			seen[k] = true
		}
	}
	if metricScopeKeySuffix("", "", "x") != "" {
		t.Error("kapsamsız anahtar değişmemeli")
	}
}

// /metric-red cluster'ı her sorguda taşır (VM: canlı değer, CH: cluster ifadesi).
func TestServiceMetricREDClusterScope_v0102720(t *testing.T) {
	from, to := epFixtureWindow()
	id := httpMetricIdentity{Metric: "m_seconds_count", RTMetric: "m_seconds", Instrument: "histogram", Service: "orders-api", MatchedBy: "service_name"}
	p := serviceMetricREDPlan{Service: "orders-api", From: from, To: to, RateWin: 180, Cluster: "cl-a", ShowInfra: true}
	src := scopeVMSource()
	p.EnvScope = (&Server{}).serviceMetricREDPageScope(context.Background(), src, "orders-api", "", "cl-a", to, "")
	resp, err := buildServiceMetricRED(context.Background(), src, id, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, fs := range src.filters {
		if !reflect.DeepEqual(fs, []chstore.FilterExpr{wantScopeClu}) {
			t.Fatalf("VM sorgusu cluster taşımalı: %+v", fs)
		}
	}
	if resp.EnvAmbiguous || !strings.Contains(resp.Note, `cluster süzgeci metrikte k8s_cluster_name="cl-a" ile uygulandı`) {
		t.Fatalf("not: %s", resp.Note)
	}
	ch := redFixtureSource("s", []string{"http.response.status_code"})
	ch.name, ch.envOK = metricSourceCH, true
	p.Env, p.EnvScope = "uat", nil
	if _, err := buildServiceMetricRED(context.Background(), ch, id, p); err != nil {
		t.Fatal(err)
	}
	for _, fs := range ch.filters {
		if len(fs) != 2 || fs[0].Key != "deployment.environment" || fs[1].Key != "cluster" {
			t.Fatalf("CH sorgusu ortam + cluster taşımalı: %+v", fs)
		}
	}
}

// Uç bağlantısı: iki okuma yolu da kapsamlı, anahtar kapsamı içeriyor.
func TestThroughputScopeWiring_v0102720(t *testing.T) {
	src := readThroughputSource(t)
	for want, n := range map[string]int{
		"scope, true, &scopeEmpty)":  1,
		"scope, false, &scopeEmpty)": 1,
		"metricScopeKeySuffix(env, cluster, serviceMetricREDLabelDigest(src))":    1,
		"s.resolveMetricPageScope(ctx, src, name, env, cluster, scopeMetric, to)": 1,
		"envWiderThanAsked := scope.Wider":                                        1,
	} {
		if got := strings.Count(src, want); got != n {
			t.Errorf("%q %d kez (beklenen %d)", want, got, n)
		}
	}
}
