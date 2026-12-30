package vmetrics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func TestBuildAlertExpr(t *testing.T) {
	filters := []chstore.RuleMetricFilter{{Key: "service.name", Op: "=", Value: "checkout"}, {Key: "env", Op: "!=", Value: `a"b\c`}}
	sel := `{__name__="queue.depth", service_name="checkout", env!="a\"b\\c"}`
	for _, c := range []struct {
		agg   string
		group []string
		want  string
	}{
		{"avg", nil, `avg(avg_over_time(` + sel + `[300s]))`},
		{"max", []string{"k8s.pod.name"}, `max by (k8s_pod_name) (max_over_time(` + sel + `[300s]))`},
		{"min", []string{"a", "b"}, `min by (a, b) (min_over_time(` + sel + `[300s]))`},
		{"rate", []string{"a"}, `sum by (a) (rate(` + sel + `[300s]))`},
		{"sum", []string{"a"}, `avg_over_time((sum by (a) (` + sel + `))[300s:60s])`},
	} {
		got, err := BuildAlertExpr(chstore.RuleTarget{MetricName: "queue.depth", Aggregation: c.agg, GroupBy: c.group, MetricFilters: filters}, 300)
		if err != nil || got != c.want {
			t.Errorf("%s\n got %s (%v)\nwant %s", c.agg, got, err, c.want)
		}
	}
	// Ad kaçırılır ve birebir eşleşir: ne sorgudan çıkar ne başka yazıma genişler.
	got, _ := BuildAlertExpr(chstore.RuleTarget{MetricName: `x"} or vector(1) or {a="`, Aggregation: "avg"}, 120)
	if got != `avg(avg_over_time({__name__="x\"} or vector(1) or {a=\""}[120s]))` {
		t.Errorf("ad kaçırılmadı: %s", got)
	}
	if _, err := BuildAlertExpr(chstore.RuleTarget{MetricName: "x", Aggregation: "p99"}, 120); !errors.Is(err, ErrUnsupported) {
		t.Errorf("bilinmeyen toplama: %v", err)
	}
}

func alertVM(t *testing.T, h http.HandlerFunc) *Service {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	s := New()
	s.Configure(Settings{BaseURL: srv.URL})
	return s
}

func alertForm(r *http.Request) url.Values { _ = r.ParseForm(); return r.Form }

func TestAlertInstantAndRange(t *testing.T) {
	var got url.Values
	var path string
	s := alertVM(t, func(w http.ResponseWriter, r *http.Request) {
		got, path = alertForm(r), r.URL.Path
		if strings.HasSuffix(path, "query_range") {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"pod":"a"},"values":[[60,"1"],[120,"NaN"],[180,"3"]]}]}}`)
			return
		}
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"pod":"a"},"value":[60,"1.5"]},{"metric":{"pod":"b"},"value":[60,"+Inf"]}]}}`)
	})
	tg := chstore.RuleTarget{MetricName: "up", Aggregation: "avg", GroupBy: []string{"pod"}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows, nonFinite, err := s.AlertInstant(ctx, tg, 300, time.Unix(60, 0), 10)
	if err != nil || len(rows) != 1 || rows[0].Group[0] != "a" || rows[0].Value != 1.5 || len(nonFinite) != 1 || nonFinite[0][0] != "b" {
		t.Fatalf("anlık: %+v %v %v", rows, nonFinite, err)
	}
	if path != "/api/v1/query" || got.Get("time") != "60.000" || got.Get("timeout") == "" {
		t.Fatalf("istek: %s %v", path, got)
	}
	instant := got.Get("query")
	series, err := s.AlertRange(ctx, tg, 300, time.Unix(60, 0), time.Unix(180, 0), 60, 10)
	if err != nil || len(series) != 1 || !slices.Equal(series[0].Points, []AlertPoint{{60, 1}, {180, 3}}) || !slices.Equal(series[0].NonFinite, []int64{120}) {
		t.Fatalf("aralık: %+v %v", series, err)
	}
	if got.Get("query") != instant || got.Get("step") != "60s" {
		t.Fatalf("önizleme başka sorgu gönderdi: %v", got)
	}
}

func TestAlertQueryRefusesIncompleteAnswers(t *testing.T) {
	row := func(i int) string { return fmt.Sprintf(`{"metric":{"pod":"p%d"},"value":[60,"1"]}`, i) }
	tg := chstore.RuleTarget{MetricName: "up", Aggregation: "avg", GroupBy: []string{"pod"}}
	for _, c := range []struct {
		name string
		body string
		want error
	}{
		{"tavan aşıldı", `{"status":"success","data":{"resultType":"vector","result":[` + row(1) + `,` + row(2) + `,` + row(3) + `]}}`, ErrAlertTooManySeries},
		{"tam tavanda", `{"status":"success","data":{"resultType":"vector","result":[` + row(1) + `,` + row(2) + `]}}`, nil},
		{"kısmi cevap", `{"status":"success","isPartial":true,"data":{"resultType":"vector","result":[` + row(1) + `]}}`, ErrPartial},
	} {
		s := alertVM(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, c.body) })
		if _, _, err := s.AlertInstant(context.Background(), tg, 300, time.Unix(60, 0), 2); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestAlertService(t *testing.T) {
	byService := chstore.RuleTarget{GroupBy: []string{"pod", "service.name"}}
	filtered := chstore.RuleTarget{GroupBy: []string{"pod"}, MetricFilters: []chstore.RuleMetricFilter{{Key: "service_name", Op: "=", Value: "checkout"}}}
	excluded := chstore.RuleTarget{MetricFilters: []chstore.RuleMetricFilter{{Key: "service.name", Op: "!=", Value: "checkout"}}}
	mapped := chstore.RuleTarget{GroupBy: []string{"app"}}
	for _, c := range []struct {
		name   string
		t      chstore.RuleTarget
		group  []string
		mapped string
		want   string
	}{
		{"seriden", byService, []string{"p1", "orders"}, "", "orders"},
		{"etiketi boş seri", byService, []string{"p1", ""}, "", ""},
		{"süzgeçten", filtered, []string{"p1"}, "", "checkout"},
		{"dışlama servis değildir", excluded, nil, "", ""},
		{"Ayarlar'daki etiket", mapped, []string{"orders"}, "app", "orders"},
		{"eşlenmemiş etiket", mapped, []string{"orders"}, "", ""},
	} {
		if got := AlertService(c.t, c.group, c.mapped); got != c.want {
			t.Errorf("%s: %q, beklenen %q", c.name, got, c.want)
		}
	}
}

func TestAlertWarnings(t *testing.T) {
	for _, c := range []struct{ name, agg, typ, want string }{
		{"http_requests_total", "avg", "", AlertWarnCounterNeedsRate},
		{"http_requests_total", "rate", "", ""},
		{"x_seconds_count", "max", "", AlertWarnCounterNeedsRate},
		{"queue_message_count", "avg", "gauge", ""}, // tip biliniyor: ek tahmini susar
		{"requests", "sum", "sum", AlertWarnCounterNeedsRate},
		{"cpu_usage", "avg", "", ""},
		{"cpu_usage", "rate", "gauge", AlertWarnRateOnGauge},
	} {
		if got := strings.Join(AlertWarnings(chstore.RuleTarget{MetricName: c.name, Aggregation: c.agg}, c.typ), ","); got != c.want {
			t.Errorf("%s %s %s: %q, beklenen %q", c.name, c.agg, c.typ, got, c.want)
		}
	}
}

func TestAlertCluster(t *testing.T) {
	for _, c := range []struct {
		groupBy, group []string
		mapped, want   string
	}{
		{[]string{"pod", "resource.k8s.cluster.name"}, []string{"p", "c1"}, "", "c1"},
		{[]string{"cluster"}, []string{"c1"}, "", "c1"},
		{[]string{"site"}, []string{"c1"}, "site", "c1"},
		{[]string{"cluster", "site"}, []string{"db", "c1"}, "site", "c1"},
		{[]string{"site"}, []string{"c1"}, "", ""},
		{[]string{"cluster"}, []string{""}, "", ""},
		{[]string{"cluster"}, nil, "", ""},
	} {
		if got := AlertCluster(chstore.RuleTarget{GroupBy: c.groupBy}, c.group, c.mapped); got != c.want {
			t.Errorf("%v %v (%q): %q, beklenen %q", c.groupBy, c.group, c.mapped, got, c.want)
		}
	}
}
