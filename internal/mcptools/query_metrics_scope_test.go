package mcptools

// query_metrics_scope_test.go — 2026-12-03: query_metrics pod / VM route
// kırılımı / db_pool / jvm_threads / seri özeti. Arka uçlar sahte; Thanos
// PromQL metni (etiket değeri kaçışı dahil) birebir karşılaştırılır.

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/runtimesig"
	"github.com/cilcenk/coremetry/internal/thanos"
)

// ── saf yardımcılar ─────────────────────────────────────────────────────

func qmPts(vals ...float64) []chstore.SpanMetricPoint {
	out := make([]chstore.SpanMetricPoint, len(vals))
	for i, v := range vals {
		out[i] = chstore.SpanMetricPoint{Time: int64(i) * 60e9, Value: v}
	}
	return out
}

func TestQMSeriesStatsSummary(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		name  string
		pts   []chstore.SpanMetricPoint
		want  qmStats
		trend *float64
	}{
		{"empty", nil, qmStats{}, nil},
		{"rising", qmPts(1, 1, 3, 3), qmStats{Avg: 2, Max: 3, Last: 3, Min: 1, PeakAtMs: 120000}, f(200)},
		{"falling, peak first", qmPts(4, 2, 1, 1), qmStats{Avg: 2, Max: 4, Last: 1, Min: 1, PeakAtMs: 0}, f(-66.67)},
		{"<4 points no trend", qmPts(1, 5, 2), qmStats{Avg: 2.667, Max: 5, Last: 2, Min: 1, PeakAtMs: 60000}, nil},
		{"first half zero, second non-zero → no trend", qmPts(0, 0, 2, 2), qmStats{Avg: 1, Max: 2, Last: 2, Min: 0, PeakAtMs: 120000}, nil},
		{"all zero → 0%", qmPts(0, 0, 0, 0), qmStats{}, f(0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := qmSeriesStats(c.pts)
			tr := got.TrendPct
			got.TrendPct = nil
			if got != c.want {
				t.Errorf("stats = %+v, want %+v", got, c.want)
			}
			if (tr == nil) != (c.trend == nil) || (tr != nil && *tr != *c.trend) {
				t.Errorf("trendPct = %v, want %v", tr, c.trend)
			}
		})
	}
}

func TestQMParsePod(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true}, {"  svc-alpha-6d8f9c7b5-x1y2z ", "svc-alpha-6d8f9c7b5-x1y2z", true},
		{"a\nb", "", false}, {strings.Repeat("p", 254), "", false}, {`a"b`, `a"b`, true},
	} {
		got, ok := qmParsePod(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("qmParsePod(%q) = %q,%v want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// ── geriye uyumluluk ────────────────────────────────────────────────────

// Parametresiz çağrı: kapsamlı okuyucu hiç çağrılmaz, eski okuyucu aynı
// argümanlarla; span süzgeci / grup / zarf anahtarları değişmez; seri `stats`
// eski üç alanı aynen taşır.
func TestQueryMetricsBackCompatNoScope(t *testing.T) {
	e := newCQEnv(true)
	scopedCalls, plainCalls := 0, 0
	e.b.metricREDScoped = func(context.Context, string, string, time.Time, time.Time, int, MetricREDOpts) (MetricREDResult, error) {
		scopedCalls++
		return MetricREDResult{}, nil
	}
	e.b.metricRED = func(context.Context, string, string, time.Time, time.Time, int) (MetricREDResult, error) {
		plainCalls++
		return cqVMRED(1, false, true), nil
	}
	r := e.run(t, map[string]any{"service": "checkout"})
	if scopedCalls != 0 || plainCalls != 1 || !r.OK || r.Evidence.Source != evSourceVM {
		t.Fatalf("scoped=%d plain=%d ok=%v ev=%+v", scopedCalls, plainCalls, r.OK, r.Evidence)
	}
	if _, has := r.Request["pod"]; has {
		t.Error("request echo gained pod without the argument")
	}
	data := r.Data.(map[string]any)
	if _, has := data["podLabel"]; has {
		t.Error("data gained podLabel without pod")
	}
	if _, has := data["groupedBy"]; has {
		t.Error("data gained groupedBy without route")
	}
	b, _ := json.Marshal(data["series"].([]qmSeries)[0].Stats)
	for _, k := range []string{`"avg":`, `"max":`, `"last":`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("stats lost %s: %s", k, b)
		}
	}
	// Span yolu: pod yokken süzgeçler bugünkü gibi yalnız servis (+ env).
	e = newCQEnv(false)
	e.spanRes = cqSeries(1, 5)
	e.run(t, map[string]any{"service": "checkout", "env": "prod", "group_by": "route"})
	if got := filtersSummary(e.spanF[0].Filters); got != "service.name = 'checkout' AND deployment.environment = 'prod'" {
		t.Errorf("span filters = %s", got)
	}
	if strings.Join(e.spanF[0].GroupBy, ",") != "http.route" {
		t.Errorf("span group = %v", e.spanF[0].GroupBy)
	}
}

// ── pod ─────────────────────────────────────────────────────────────────

func TestQueryMetricsPodVMAndSpanFallback(t *testing.T) {
	pod := "checkout-7d9f6c5b4-a1b2c"
	cases := []struct {
		name       string
		res        MetricREDResult
		wantSource string
		wantWarn   string
		wantFilter string // span yolu süzgeci
	}{
		{"pod label resolved on VM", func() MetricREDResult {
			r := cqVMRED(1, false, true)
			r.PodLabel = "resource.host.name"
			return r
		}(), evSourceVM, "", ""},
		{"pod unresolved → span host.name", MetricREDResult{Source: "vm", Found: true, Metric: "http_server_request_duration_seconds_count", PodUnresolved: true},
			evSourceCH, "pod \"checkout-7d9f6c5b4-a1b2c\" için seri yok (denenen pod etiketleri: resource.host.name, resource.k8s.pod.name, resource.service.instance.id)",
			"service.name = 'checkout' AND host.name = 'checkout-7d9f6c5b4-a1b2c'"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCQEnv(true)
			e.spanRes = cqSeries(1, 5)
			var got MetricREDOpts
			e.b.metricREDScoped = func(_ context.Context, svc, _ string, _, _ time.Time, _ int, o MetricREDOpts) (MetricREDResult, error) {
				got = o
				return c.res, nil
			}
			r := e.run(t, map[string]any{"service": "checkout", "pod": pod})
			if got.Pod != pod || got.GroupBy != "" {
				t.Fatalf("opts = %+v", got)
			}
			if !r.OK || r.Evidence.Source != c.wantSource || r.Request["pod"] != pod {
				t.Fatalf("ok=%v source=%s req=%v", r.OK, r.Evidence.Source, r.Request)
			}
			if c.wantWarn != "" && !strings.Contains(strings.Join(r.Warnings, "|"), c.wantWarn) {
				t.Errorf("warnings %v lack %q", r.Warnings, c.wantWarn)
			}
			if c.wantFilter != "" {
				if len(e.spanF) != 1 || filtersSummary(e.spanF[0].Filters) != c.wantFilter {
					t.Fatalf("span filter = %+v", e.spanF)
				}
				if !strings.Contains(r.Evidence.Query, "host.name = 'checkout-7d9f6c5b4-a1b2c'") {
					t.Errorf("evidence query = %s", r.Evidence.Query)
				}
			} else if r.Data.(map[string]any)["podLabel"] != "resource.host.name" {
				t.Errorf("podLabel missing: %v", r.Data)
			}
		})
	}
	// Kapsamlı okuyucu yoksa sessizce düşmez: span yolu + uyarı.
	e := newCQEnv(true)
	e.spanRes = cqSeries(1, 5)
	e.b.metricRED = func(context.Context, string, string, time.Time, time.Time, int) (MetricREDResult, error) {
		t.Error("plain reader must not serve a pod-scoped request")
		return MetricREDResult{}, nil
	}
	r := e.run(t, map[string]any{"service": "checkout", "pod": pod})
	if r.Evidence.Source != evSourceCH || !strings.Contains(strings.Join(r.Warnings, "|"), "servis düzeyindedir") {
		t.Fatalf("no scoped reader: source=%s warnings=%v", r.Evidence.Source, r.Warnings)
	}
	// Geçersiz pod → bad_args.
	r = e.run(t, map[string]any{"service": "checkout", "pod": "a\x00b"})
	if r.OK || r.Error.Code != cosreErrBadArgs {
		t.Fatalf("invalid pod: %+v", r.Error)
	}
	// Boş span sonucunda pod süzgeci açıkça yazılır.
	e = newCQEnv(false)
	r = e.run(t, map[string]any{"service": "checkout", "pod": pod})
	if !r.Empty || !strings.Contains(r.Message, "pod="+pod) || !strings.Contains(r.Message, "span host.name etiketinde") {
		t.Fatalf("empty span message = %q", r.Message)
	}
}

// qmOffsetRe — duvar saatine bağlı `offset Ns` (çıpa geçmişte) karşılaştırmadan çıkar.
var qmOffsetRe = regexp.MustCompile(` offset [0-9]+s`)

func TestQueryMetricsPodThanosQueryText(t *testing.T) {
	cases := []struct {
		name     string
		args     map[string]any
		wantExpr string
		wantMsg  string
	}{
		{"service pod in entity selector", map[string]any{"service": "checkout", "family": "pod_cpu", "cluster": "cluster-a", "pod": "checkout-7d9f6c5b4-a1b2c"},
			`topk(20, sum by (namespace, pod) (rate(container_cpu_usage_seconds_total{container!="",container!="POD",pod=~"^(checkout-7d9f6c5b4-a1b2c)$"}[3600s])))`, ""},
		{"cluster-wide, value escaped", map[string]any{"family": "pod_restarts", "cluster": "cluster-a", "pod": `a"b.c\d`},
			`topk(20, sum by (namespace, pod) (increase(kube_pod_container_status_restarts_total{pod=~"^(a\"b\\.c\\\\d)$"}[3600s])))`, ""},
		{"pod outside service selector → no query", map[string]any{"service": "checkout", "family": "pod_memory", "cluster": "cluster-a", "pod": "other-5c4b3a2d1-zzzzz"},
			"", "entity deposunda checkout servisinin cluster-a cluster'ındaki pod'ları arasında değil"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newCQEnv(false)
			e.th.samples = []thanos.Sample{{Labels: map[string]string{"namespace": "shop", "pod": "p"}, Value: 1}}
			r := e.run(t, c.args)
			if c.wantMsg != "" {
				if !r.Empty || len(e.th.exprs) != 0 || !strings.Contains(r.Message, c.wantMsg) {
					t.Fatalf("msg=%q exprs=%v", r.Message, e.th.exprs)
				}
				return
			}
			if len(e.th.exprs) != 1 || qmOffsetRe.ReplaceAllString(e.th.exprs[0], "") != c.wantExpr {
				t.Fatalf("expr =\n%v\nwant\n%s", e.th.exprs, c.wantExpr)
			}
		})
	}
}

func TestQueryMetricsJVMPodFilter(t *testing.T) {
	e := newCQEnv(false)
	e.ch.heap = []chstore.CapacitySample{
		{Instance: "checkout", Subkey: "checkout-a", Usage: 100, Limit: 200},
		{Instance: "checkout", Subkey: "checkout-b", Usage: 150, Limit: 200},
	}
	r := e.run(t, map[string]any{"service": "checkout", "family": "jvm_heap", "pod": "checkout-b"})
	rows := r.Data.(map[string]any)["rows"].([]qmRow)
	if len(rows) != 1 || rows[0].Pod != "checkout-b" || !strings.Contains(r.Evidence.Query, "pod = 'checkout-b' (satır süzgeci)") {
		t.Fatalf("rows=%+v query=%s", rows, r.Evidence.Query)
	}
	r = e.run(t, map[string]any{"service": "checkout", "family": "jvm_heap", "pod": "checkout-z"})
	if !r.Empty || !strings.Contains(r.Message, "pod=checkout-z") {
		t.Fatalf("missing pod: %q", r.Message)
	}
}

// ── VM route kırılımı ───────────────────────────────────────────────────

func TestQueryMetricsRouteOnVM(t *testing.T) {
	routeSeries := func(n int) MetricREDResult {
		r := MetricREDResult{Source: "vm", Found: true, Metric: "http_server_request_duration_seconds_count", LatencyUnitKnown: true,
			GroupedBy: "http.route", Series: map[string][]chstore.SpanMetricSeries{}, Queries: []string{`sum by (http_route) (rate(x[180s]))`}}
		for i := 0; i < n; i++ {
			g := []string{"/r" + string(rune('a'+i))}
			r.Series["rate"] = append(r.Series["rate"], chstore.SpanMetricSeries{GroupKey: g, Points: qmPts(float64(i+1), float64(i+1), float64(i+1), float64(i+1))})
			r.Series["error_rate"] = append(r.Series["error_rate"], chstore.SpanMetricSeries{GroupKey: g, Points: qmPts(1, 1, 1, 1)})
			r.Series["p99"] = append(r.Series["p99"], chstore.SpanMetricSeries{GroupKey: g, Points: qmPts(10, 10, 10, 10)})
		}
		return r
	}
	for _, c := range []struct {
		name     string
		routes   int
		wantSer  int
		wantWarn string
	}{
		{"3 routes × 3 aggs", 3, 9, ""},
		{"10 routes cut to 6 (≤20 series)", 10, 18, "30 seriden en büyük 18'si döndü (tavan 20)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCQEnv(true)
			var got MetricREDOpts
			e.b.metricREDScoped = func(_ context.Context, _, _ string, _, _ time.Time, _ int, o MetricREDOpts) (MetricREDResult, error) {
				got = o
				return routeSeries(c.routes), nil
			}
			r := e.run(t, map[string]any{"service": "checkout", "group_by": "route"})
			if got.GroupBy != "route" || got.Pod != "" || r.Evidence.Source != evSourceVM || len(e.spanF) != 0 {
				t.Fatalf("opts=%+v source=%s span=%d", got, r.Evidence.Source, len(e.spanF))
			}
			data := r.Data.(map[string]any)
			ser := data["series"].([]qmSeries)
			if len(ser) != c.wantSer || data["groupedBy"] != "http.route" {
				t.Fatalf("series=%d groupedBy=%v", len(ser), data["groupedBy"])
			}
			if c.routes == 10 && ser[0].Group != "/rj" {
				t.Errorf("busiest route first, got %s", ser[0].Group)
			}
			if c.wantWarn != "" && !strings.Contains(strings.Join(r.Warnings, "|"), c.wantWarn) {
				t.Errorf("warnings %v lack %q", r.Warnings, c.wantWarn)
			}
		})
	}
}

// ── runtimesig profil aileleri ──────────────────────────────────────────

type qmFakeMetrics struct {
	name    string
	queries []chstore.MetricQueryFilter
	byName  map[string][]chstore.SpanMetricSeries
}

func (f *qmFakeMetrics) Name() string { return f.name }
func (f *qmFakeMetrics) ListMetricNames(context.Context, string, string, int, int) ([]chstore.MetricInfo, int, error) {
	return nil, 0, nil
}
func (f *qmFakeMetrics) QueryMetric(_ context.Context, q chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
	f.queries = append(f.queries, q)
	return f.byName[q.Name], nil
}

func qmSer(gk []string, vals ...float64) chstore.SpanMetricSeries {
	return chstore.SpanMetricSeries{GroupKey: gk, Points: qmPts(vals...)}
}

func TestQueryMetricsJVMThreads(t *testing.T) {
	prof := runtimesig.Resolve(runtimesig.RuntimeJVM, []string{"jvm_thread_count"})
	m := &qmFakeMetrics{name: "vm", byName: map[string][]chstore.SpanMetricSeries{
		"jvm_thread_count": {qmSer([]string{"svc-alpha-1", "", ""}, 50, 50, 80, 80), qmSer([]string{"svc-alpha-2", "", ""}, 40, 40, 40, 40)},
	}}
	e := newCQEnv(true)
	e.b.metrics = m
	e.b.runtimeReport = func(context.Context, string) (runtimesig.Report, error) {
		return runtimesig.Report{Service: "svc-alpha", Profile: prof}, nil
	}
	r := e.run(t, map[string]any{"service": "svc-alpha", "family": "threads"})
	if !r.OK || r.Request["family"] != "jvm_threads" || r.Request["group_by"] != "pod" {
		t.Fatalf("synonym / default group: %+v", r.Request)
	}
	q := m.queries[0]
	if q.Name != "jvm_thread_count" || q.Service != "svc-alpha" || strings.Join(q.GroupBy, ",") != strings.Join(runtimesig.PodGroupBy, ",") || q.StepSeconds != 60 || q.MaxDataPoints > mtMaxPoints {
		t.Fatalf("query = %+v", q)
	}
	ser := r.Data.(map[string]any)["series"].([]qmSeries)
	if len(ser) != 2 || ser[0].Group != "svc-alpha-1" || ser[0].Stats.TrendPct == nil || *ser[0].Stats.TrendPct != 60 {
		t.Fatalf("series = %+v", ser)
	}
	if r.Evidence.Source != evSourceVM || !strings.Contains(r.Evidence.Query, "avg(jvm_thread_count) BY pod WHERE service = 'svc-alpha'") {
		t.Errorf("evidence = %+v", r.Evidence)
	}
	// pod süzgeci
	r = e.run(t, map[string]any{"service": "svc-alpha", "family": "jvm_threads", "pod": "svc-alpha-2"})
	if ser := r.Data.(map[string]any)["series"].([]qmSeries); len(ser) != 1 || ser[0].Group != "svc-alpha-2" {
		t.Fatalf("pod filter: %+v", ser)
	}
	// Profil thread çözmediyse adayları söyleyen "veri yok".
	e.b.runtimeReport = func(context.Context, string) (runtimesig.Report, error) {
		return runtimesig.Report{Profile: runtimesig.Profile{Runtime: runtimesig.RuntimeJVM}}, nil
	}
	r = e.run(t, map[string]any{"service": "svc-alpha", "family": "jvm_threads"})
	if !r.Empty || !strings.Contains(r.Message, "jvm_thread_count") || !strings.Contains(r.Message, "runtime=jvm") {
		t.Fatalf("empty: %q", r.Message)
	}
}

func hikariProfile() runtimesig.Profile {
	return runtimesig.Profile{Runtime: runtimesig.RuntimeJVM, Signals: runtimesig.ResolveHikari(
		[]string{"hikaricp_connections_active", "hikaricp_connections_max", "hikaricp_connections_pending"})}
}

func TestQueryMetricsDBPoolHikari(t *testing.T) {
	m := &qmFakeMetrics{name: "vm", byName: map[string][]chstore.SpanMetricSeries{
		"hikaricp_connections_active":  {qmSer([]string{"svc-alpha-1", "", "", "OrdersPool"}, 2, 4, 9, 8), qmSer([]string{"svc-alpha-2", "", "", "OrdersPool"}, 1, 1, 1, 1)},
		"hikaricp_connections_max":     {qmSer([]string{"svc-alpha-1", "", "", "OrdersPool"}, 10, 10, 10, 10), qmSer([]string{"svc-alpha-2", "", "", "OrdersPool"}, 10, 10, 10, 10)},
		"hikaricp_connections_pending": {qmSer([]string{"svc-alpha-1", "", "", "OrdersPool"}, 0, 0, 3, 1)},
	}}
	e := newCQEnv(true)
	e.b.metrics = m
	e.b.runtimeReport = func(context.Context, string) (runtimesig.Report, error) {
		return runtimesig.Report{Profile: hikariProfile(), PodNames: []string{"svc-alpha-2", "svc-alpha-1"}}, nil
	}
	e.b.servicePods = func(context.Context, string, []string, time.Time, time.Time, ServicePodsOpts) (ServicePodsResult, error) {
		t.Fatal("Hikari resolved — Thanos JBoss must not be read")
		return ServicePodsResult{}, nil
	}
	r := e.run(t, map[string]any{"service": "svc-alpha", "family": "hikari"})
	if !r.OK || r.Request["family"] != "db_pool" {
		t.Fatalf("%+v", r)
	}
	q := m.queries[0]
	if q.Service != "" || filtersSummary(q.Filters) != "resource.host.name IN ('svc-alpha-1', 'svc-alpha-2')" || q.GroupBy[len(q.GroupBy)-1] != "pool" {
		t.Fatalf("hikari query must be pod-scoped, no service filter: %+v", q)
	}
	data := r.Data.(map[string]any)
	rows := data["rows"].([]qmDBPoolRow)
	if len(rows) != 2 || rows[0].Pod != "svc-alpha-1" || rows[0].Datasource != "OrdersPool" || *rows[0].UtilPct != 80 || *rows[0].PeakUtilPct != 90 || *rows[0].Pending != 1 || *rows[0].PeakPending != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	if data["pool"] != "hikaricp" || data["summary"].(map[string]any)["worstUtilPct"] != 80.0 {
		t.Errorf("data = %+v", data)
	}
	if !strings.Contains(r.Evidence.Query, "avg(hikaricp_connections_active) BY pod, pool; ") || !strings.Contains(r.Evidence.Query, " WHERE resource.host.name IN ('svc-alpha-1', 'svc-alpha-2') AND time >= ") || strings.Contains(r.Evidence.Query, "service =") {
		t.Errorf("evidence = %s", r.Evidence.Query)
	}
	// pod: yalnız entity pod'u; pod dışındaki ad sorgulanmaz.
	m.queries = nil
	r = e.run(t, map[string]any{"service": "svc-alpha", "family": "db_pool", "pod": "svc-alpha-2"})
	if filtersSummary(m.queries[0].Filters) != "resource.host.name IN 'svc-alpha-2'" || len(r.Data.(map[string]any)["rows"].([]qmDBPoolRow)) != 1 {
		t.Fatalf("pod scope: %+v", m.queries[0].Filters)
	}
	m.queries = nil
	r = e.run(t, map[string]any{"service": "svc-alpha", "family": "db_pool", "pod": "foreign-pod"})
	if !r.Empty || len(m.queries) != 0 || !strings.Contains(r.Message, "entity deposunda") {
		t.Fatalf("foreign pod: %q queries=%d", r.Message, len(m.queries))
	}
}

func TestQueryMetricsDBPoolJBoss(t *testing.T) {
	smp := func(name, pod, ds string, v float64) thanos.Sample {
		return thanos.Sample{Labels: map[string]string{"__name__": name, "pod": pod, "data_source": ds}, Value: v}
	}
	cl := ServicePodsCluster{ID: "c-a", Name: "cluster-a", Query: `sum by (__name__, pod, data_source, xa_data_source) ({__name__=~"jboss_datasources_pool_in_use_count"})`,
		DSDiscoveryOK: true, DSNames: []string{"jboss_datasources_pool_available_count", "jboss_datasources_pool_in_use_count"},
		DSSamples: []thanos.Sample{
			smp("jboss_datasources_pool_in_use_count", "svc-beta-1", "OrdersDS", 19), smp("jboss_datasources_pool_available_count", "svc-beta-1", "OrdersDS", 1),
			smp("jboss_datasources_pool_in_use_count", "svc-beta-2", "OrdersDS", 5), smp("jboss_datasources_pool_available_count", "svc-beta-2", "OrdersDS", 15),
		},
		DS: []DatasourcePool{{Name: "OrdersDS", Pods: 2}}}
	e := newCQEnv(true)
	e.b.metrics = &qmFakeMetrics{name: "vm"}
	e.b.runtimeReport = func(context.Context, string) (runtimesig.Report, error) {
		return runtimesig.Report{Profile: runtimesig.Profile{Runtime: runtimesig.RuntimeJVM}, PodNames: []string{"svc-beta-1", "svc-beta-2"}}, nil
	}
	var gotOpts ServicePodsOpts
	var gotRefs []string
	e.b.servicePods = func(_ context.Context, _ string, refs []string, _, _ time.Time, o ServicePodsOpts) (ServicePodsResult, error) {
		gotOpts, gotRefs = o, refs
		return ServicePodsResult{Thanos: true, Clusters: []ServicePodsCluster{cl}}, nil
	}
	r := e.run(t, map[string]any{"service": "svc-beta", "family": "datasource", "cluster": "cluster-a"})
	if !gotOpts.JBossDS || strings.Join(gotRefs, ",") != "cluster-a" || !r.OK || r.Evidence.Source != evSourceThanos || r.Evidence.Query != cl.Query {
		t.Fatalf("opts=%+v refs=%v r=%+v", gotOpts, gotRefs, r.Evidence)
	}
	rows := r.Data.(map[string]any)["rows"].([]qmDBPoolRow)
	if len(rows) != 2 || rows[0].Pod != "svc-beta-1" || *rows[0].UtilPct != 95 || *rows[0].Max != 20 || *rows[0].Available != 1 || rows[0].Cluster != "cluster-a" {
		t.Fatalf("rows = %+v", rows)
	}
	r = e.run(t, map[string]any{"service": "svc-beta", "family": "db_pool", "pod": "svc-beta-2"})
	if rows := r.Data.(map[string]any)["rows"].([]qmDBPoolRow); len(rows) != 1 || rows[0].Pod != "svc-beta-2" {
		t.Fatalf("pod filter rows = %+v", rows)
	}
	// Aile yoksa: neyin yoklandığı söylenir.
	cl.DSNames, cl.DSSamples, cl.DS = nil, nil, nil
	r = e.run(t, map[string]any{"service": "svc-beta", "family": "db_pool"})
	for _, want := range []string{"HikariCP: profil çözmedi (servisin 2 entity pod'unda hikaricp_ serisi yok; VictoriaMetrics)", "cluster-a: servis pod'larında jboss_/wildfly_ datasources_pool ailesi yok"} {
		if !r.Empty || !strings.Contains(r.Message, want) {
			t.Errorf("message %q lacks %q", r.Message, want)
		}
	}
}

func TestQueryMetricsDBPoolNonJVMNotConfigured(t *testing.T) {
	e := newCQEnv(true)
	e.b.metrics = &qmFakeMetrics{name: "ch"}
	e.b.runtimeReport = func(context.Context, string) (runtimesig.Report, error) {
		return runtimesig.Report{Profile: runtimesig.Profile{Runtime: runtimesig.RuntimeDotnet}}, nil
	}
	e.b.servicePods = func(context.Context, string, []string, time.Time, time.Time, ServicePodsOpts) (ServicePodsResult, error) {
		t.Fatal(".NET profile must not read JBoss datasources")
		return ServicePodsResult{}, nil
	}
	r := e.run(t, map[string]any{"service": "svc-gamma", "family": "db_pool"})
	if !r.Empty || !strings.Contains(r.Message, "runtime=dotnet") {
		t.Fatalf("%q", r.Message)
	}
	e = newCQEnv(true)
	r = e.run(t, map[string]any{"service": "svc-gamma", "family": "db_pool"})
	if r.OK || r.Error.Code != cosreErrNotConfigured {
		t.Fatalf("no readers: %+v", r.Error)
	}
}
