package api

// service_metric_red_scope_test.go — 2026-12-03: buildServiceMetricRED'in
// CoSRE query_metrics kapsamları (plan Pod / ByRoute). HTTP ucu bunları
// doldurmaz: kapsamsız gövde ve sorgu dizisi aynı kalır.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func redScopeIdentity() httpMetricIdentity {
	return httpMetricIdentity{Metric: "http_server_request_duration_seconds_count", RTMetric: "http_server_request_duration_seconds",
		Instrument: "histogram", Service: "svc-alpha", MatchedBy: "service_name"}
}

// Kapsamsız plan: yeni alanlar JSON'a çıkmaz, sorgu dizisi eski testle aynı.
func TestBuildServiceMetricREDUnscopedUnchanged(t *testing.T) {
	from, to := epFixtureWindow()
	src := redFixtureSource("s", []string{"http.response.status_code"})
	resp, err := buildServiceMetricRED(context.Background(), src, redScopeIdentity(), serviceMetricREDPlan{Service: "svc-alpha", From: from, To: to, Mdp: 300, RateWin: 180})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(resp)
	for _, k := range []string{"podLabel", "podUnresolved", "groupedBy"} {
		if strings.Contains(string(b), `"`+k+`"`) {
			t.Errorf("unscoped body carries %s", k)
		}
	}
	if len(src.calls) != 5 || src.calls[0] != "countrate:rate" {
		t.Fatalf("calls = %v", src.calls)
	}
	for _, q := range src.queries {
		if len(q.GroupBy) != 0 {
			t.Errorf("unscoped latency query grouped: %v", q.GroupBy)
		}
	}
}

// Pod: etiket /metric-throughput ?pod= ile AYNI sırayla çözülür; kazanan
// etiket sonraki HER sorguya eşleyici olarak eklenir. Hiçbiri tutmazsa
// PodUnresolved ve başka sorgu yok.
func TestBuildServiceMetricREDPodScope(t *testing.T) {
	from, to := epFixtureWindow()
	pod := `svc-alpha-6d8f9c7b5-x1y2z`
	for _, c := range []struct {
		name      string
		carrier   string // seri döndüren pod etiketi ("" = hiçbiri)
		wantLabel string
		wantCalls int
	}{
		{"k8s.pod.name wins after host.name empty", "resource.k8s.pod.name", "resource.k8s.pod.name", 2 + 1 + 4},
		{"nothing carries the pod", "", "", 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := redFixtureSource("s", []string{"http.response.status_code"})
			inner := src.rateFn
			src.rateFn = func(f chstore.MetricQueryFilter, mode string) ([]chstore.SpanMetricSeries, error) {
				for _, fe := range f.Filters {
					if fe.Op == "=" && len(fe.Values) == 1 && fe.Values[0] == pod {
						if fe.Key != c.carrier {
							return nil, nil
						}
					}
				}
				return inner(f, mode)
			}
			p := serviceMetricREDPlan{Service: "svc-alpha", From: from, To: to, Mdp: 300, RateWin: 180, Pod: pod}
			resp, err := buildServiceMetricRED(context.Background(), src, redScopeIdentity(), p)
			if err != nil {
				t.Fatal(err)
			}
			if resp.PodLabel != c.wantLabel || resp.PodUnresolved != (c.wantLabel == "") || len(src.calls) != c.wantCalls {
				t.Fatalf("label=%q unresolved=%v calls=%v", resp.PodLabel, resp.PodUnresolved, src.calls)
			}
			if c.wantLabel == "" {
				if len(resp.Series) != 0 {
					t.Errorf("unresolved pod must not return series: %v", resp.Series)
				}
				return
			}
			want := metricREDPodFilter(c.wantLabel, pod)
			has := func(fs []chstore.FilterExpr) bool {
				for _, f := range fs {
					if f.Key == want.Key && f.Op == "=" && f.Values[0] == pod {
						return true
					}
				}
				return false
			}
			for i, fs := range src.filters[2:] { // çözüm denemelerinden sonraki rate sorguları
				if !has(fs) {
					t.Errorf("rate query %d lacks pod matcher: %+v", i, fs)
				}
			}
			for _, q := range src.queries {
				if !has(q.Filters) {
					t.Errorf("latency query %s lacks pod matcher: %+v", q.Aggregation, q.Filters)
				}
			}
		})
	}
}

// ByRoute: route × durum kırılımlı TEK ek rate sorgusu; seriler route
// başına (rate = durumların toplamı, error_rate = 5xx payı), yüzdelikler
// route ekseninde (Overview route kırılımının breakdownGroupBy seçimi).
func TestBuildServiceMetricREDByRoute(t *testing.T) {
	from, to := epFixtureWindow()
	src := redFixtureSource("s", []string{"http.response.status_code"})
	inner, innerQ := src.rateFn, src.queryFn
	src.rateFn = func(f chstore.MetricQueryFilter, mode string) ([]chstore.SpanMetricSeries, error) {
		if len(f.GroupBy) == 2 {
			return []chstore.SpanMetricSeries{
				epConst([]string{"/orders", "200"}, from, 60, 60, 3),
				epConst([]string{"/orders", "503"}, from, 60, 60, 1),
				epConst([]string{"/health-free", "200"}, from, 60, 60, 2),
			}, nil
		}
		return inner(f, mode)
	}
	src.queryFn = func(f chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error) {
		if len(f.GroupBy) == 1 {
			return []chstore.SpanMetricSeries{epConst([]string{"/orders"}, from, 60, 60, 0.4), epConst([]string{"/health-free"}, from, 60, 60, 0.1)}, nil
		}
		return innerQ(f)
	}
	p := serviceMetricREDPlan{Service: "svc-alpha", From: from, To: to, Mdp: 300, RateWin: 180, ByRoute: true}
	resp, err := buildServiceMetricRED(context.Background(), src, redScopeIdentity(), p)
	if err != nil {
		t.Fatal(err)
	}
	if resp.GroupedBy != "http.route" || strings.Join(src.groupBys[1], ",") != "http.route,http.response.status_code" {
		t.Fatalf("groupedBy=%q groupBys=%v", resp.GroupedBy, src.groupBys)
	}
	rate, er := resp.Series["rate"], resp.Series["error_rate"]
	if len(rate) != 2 || rate[0].GroupKey[0] != "/health-free" || rate[1].GroupKey[0] != "/orders" || rate[1].Points[0].Value != 4 {
		t.Fatalf("rate = %+v", rate)
	}
	if len(er) != 2 || len(er[0].Points) == 0 || er[0].Points[0].Value != 0 || er[1].Points[0].Value != 25 {
		t.Fatalf("error_rate = %+v", er)
	}
	if len(resp.Series["p99"]) != 2 || resp.Series["p99"][0].Points[0].Value != 400 {
		t.Fatalf("p99 by route (s → ms) = %+v", resp.Series["p99"])
	}
	for _, q := range src.queries {
		if strings.Join(q.GroupBy, ",") != "http.route" {
			t.Errorf("latency %s grouped by %v", q.Aggregation, q.GroupBy)
		}
	}
	// gRPC ailesinde route ekseni rpc.method (breakdownGroupBy("rpc_method")).
	if g := metricREDRouteGroupBy(redFamily{Kind: redKindGRPC}); strings.Join(g, ",") != "rpc.method" {
		t.Errorf("grpc route axis = %v", g)
	}
}
