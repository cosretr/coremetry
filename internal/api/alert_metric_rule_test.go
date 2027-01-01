package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/evaluator"
	"github.com/cilcenk/coremetry/internal/vmetrics"
)

const metricDraft = `{"metric":"vm_metric","comparator":">","threshold":10,"windowSec":300,"forSec":60,
 "target":{"kind":"vm_metric","metricName":"jobs_total","aggregation":"max","groupBy":["service.name"]}}`

func metricRuleServer(t *testing.T, h http.HandlerFunc) *Server {
	t.Helper()
	s := &Server{cache: newMemCache(), l1: newL1Cache(16), stats: newCacheStats()}
	if h != nil {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		s.vmetrics = vmetrics.New()
		s.vmetrics.Configure(vmetrics.Settings{BaseURL: srv.URL})
	}
	return s
}

func postMetricWeek(t *testing.T, s *Server, body, role string) (*httptest.ResponseRecorder, evaluator.RuleWeekPreview) {
	t.Helper()
	oldS, oldT := ruleWeekSensitivity, traceRuleStoreOf
	ruleWeekSensitivity = func(*Server) chstore.AnomalySensitivityConfig { return chstore.AnomalySensitivityConfig{} }
	traceRuleStoreOf = func(*Server) traceRuleStore { return &fakeTraceRules{} }
	t.Cleanup(func() { ruleWeekSensitivity, traceRuleStoreOf = oldS, oldT })
	w := callWeek(s, "POST", "/api/alert-rules/week-preview", body, role)
	var got evaluator.RuleWeekPreview
	if w.Code == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
	}
	return w, got
}

// matrixAt — query_range cevabı; rows aralığın başlangıcına göre kurulur.
func matrixAt(ranges *atomic.Int64, rows func(start, end int64) []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !strings.HasSuffix(r.URL.Path, "query_range") {
			fmt.Fprint(w, `{"status":"success","data":{}}`) // metadata yok
			return
		}
		ranges.Add(1)
		start, _ := strconv.ParseFloat(r.Form.Get("start"), 64)
		end, _ := strconv.ParseFloat(r.Form.Get("end"), 64)
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`, strings.Join(rows(int64(start), int64(end)), ","))
	}
}

func TestMetricRuleWeek(t *testing.T) {
	var ranges atomic.Int64
	s := metricRuleServer(t, matrixAt(&ranges, func(start, _ int64) []string {
		var vals []string
		for i, v := range []int{5, 11, 11, 11, 5, 11, 11, 5} { // iki açılış
			vals = append(vals, fmt.Sprintf(`[%d,"%d"]`, start+int64(i)*evaluator.RuleSeriesStep, v))
		}
		return []string{fmt.Sprintf(`{"metric":{"service_name":"quiet"},"values":[[%d,"1"]]}`, start),
			`{"metric":{"service_name":"orders"},"values":[` + strings.Join(vals, ",") + `]}`}
	}))
	var got evaluator.RuleWeekPreview
	for range 2 {
		_, got = postMetricWeek(t, s, metricDraft, auth.RoleEditor)
	}
	if ranges.Load() != 1 {
		t.Errorf("aynı taslak önbellekten gelmeli, sorgu=%d", ranges.Load())
	}
	if got.Code != evaluator.RuleWeekOK || got.Opened != 2 || got.OpenNow || got.Groups != 2 || !got.Approx || got.Events[0].Name != "orders" || got.Series[0].Name != "orders" {
		t.Fatalf("%+v", got)
	}
	if len(got.Warnings) != 1 || got.Warnings[0] != vmetrics.AlertWarnCounterNeedsRate {
		t.Errorf("sayaç uyarısı: %v", got.Warnings)
	}
}

func TestMetricRuleWeekAnswers(t *testing.T) {
	one := func(name string, at int64) string {
		return fmt.Sprintf(`{"metric":{"service_name":"%s"},"values":[[%d,"1"]]}`, name, at)
	}
	// groups: aralıkta n grup, adım başına perStep; 24 saat ve altında n/7.
	groups := func(n, perStep int) func(start, end int64) []string {
		return func(start, end int64) []string {
			m := n
			if end-start < 7*86400 {
				m = n / 7
			}
			rows := make([]string, m)
			for i := range rows {
				rows[i] = one(fmt.Sprintf("p%d", i), start+int64(i/perStep)*evaluator.RuleSeriesStep)
			}
			return rows
		}
	}
	var n atomic.Int64
	for _, c := range []struct {
		name string
		h    http.HandlerFunc
		want string
		days int
	}{
		{"gün boyu yenilenen pod'lar", matrixAt(&n, groups(180, 1)), evaluator.RuleWeekOK, 7},
		{"aynı anda 51 grup: kural da çalışmaz", matrixAt(&n, groups(180, 51)), evaluator.RuleWeekGroups, 7},
		{"haftada 700 grup: aralık kısalır", matrixAt(&n, groups(700, 1)), evaluator.RuleWeekOK, 1},
		{"hep çok grup", matrixAt(&n, func(start, _ int64) []string { return groups(7*300, 1)(start, start) }), evaluator.RuleWeekManyGroups, 0},
		{"veri yok", matrixAt(&n, func(_, _ int64) []string { return nil }), evaluator.RuleWeekNoData, 7},
		{"VM hatası", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, evaluator.CondRuleUnread, 0},
		{"VM kurulu değil", nil, "no_source", 0},
	} {
		w, got := postMetricWeek(t, metricRuleServer(t, c.h), metricDraft, auth.RoleAdmin)
		if got.Code != c.want || c.days > 0 && time.Duration(got.To-got.From) != time.Duration(c.days)*24*time.Hour {
			t.Errorf("%s: %d %s, %v, beklenen %s", c.name, w.Code, got.Code, time.Duration(got.To-got.From), c.want)
		}
	}
}

func TestMetricRuleStatus(t *testing.T) {
	s := metricRuleServer(t, nil)
	get := func() string {
		w := httptest.NewRecorder()
		s.metricRuleStatus(w, httptest.NewRequest("GET", "/x", nil))
		return w.Body.String()
	}
	if b := get(); !strings.Contains(b, `"at":0`) || !strings.Contains(b, `"rules":{}`) {
		t.Fatalf("boş: %s", b)
	}
	_ = s.cache.Set(context.Background(), evaluator.VMRuleStatusKey, []byte(`{"at":5,"rules":{"r1":{"code":"timeout"}}}`), 0)
	if b := get(); !strings.Contains(b, `"code":"timeout"`) {
		t.Fatalf("durum: %s", b)
	}
}

func TestAlertRuleAudit(t *testing.T) {
	plain := chstore.AlertRule{Name: "n", Service: "a", Metric: "error_rate", Threshold: 5}
	if got := alertRuleAudit(plain); got != `{"metric":"error_rate","name":"n","notify":null,"service":"a"}` {
		t.Errorf("hedefsiz kuralın kaydı değişti: %s", got)
	}
	var in chstore.AlertRule
	if err := json.Unmarshal([]byte(metricDraft), &in); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"metricName":"jobs_total"`, `"aggregation":"max"`, `"groupBy":["service.name"]`, `"comparator":"\u003e"`, `"threshold":10`} {
		if got := alertRuleAudit(in); !strings.Contains(got, want) {
			t.Errorf("%s yok: %s", want, got)
		}
	}
}
