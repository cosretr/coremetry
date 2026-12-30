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

const metricDraft = `{"comparator":">","threshold":10,"windowSec":300,"forSec":60,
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

func postMetricPreview(s *Server, body, role string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	s.registerAlertMetricRuleRoutes(mux)
	req := httptest.NewRequest("POST", "/api/alert-rules/metric-preview", strings.NewReader(body))
	req = req.WithContext(auth.ContextWithClaims(req.Context(), &auth.Claims{Email: "a@example.com", Role: role}))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func TestMetricRulePreview(t *testing.T) {
	var ranges atomic.Int64
	s := metricRuleServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if !strings.HasSuffix(r.URL.Path, "query_range") {
			fmt.Fprint(w, `{"status":"success","data":{}}`) // metadata yok
			return
		}
		ranges.Add(1)
		start, _ := strconv.ParseFloat(r.Form.Get("start"), 64)
		var vals []string
		for i, v := range []int{5, 11, 11, 11, 5, 11, 11, 5} { // iki açılış
			vals = append(vals, fmt.Sprintf(`[%d,"%d"]`, int64(start)+int64(i)*60, v))
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"service_name":"quiet"},"values":[[%d,"1"]]},
			{"metric":{"service_name":"orders"},"values":[%s]}]}}`, int64(start), strings.Join(vals, ","))
	})
	var got metricRulePreviewResponse
	for range 2 {
		w := postMetricPreview(s, metricDraft, auth.RoleEditor)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	if ranges.Load() != 1 {
		t.Errorf("aynı taslak önbellekten gelmeli, sorgu=%d", ranges.Load())
	}
	if got.Code != evaluator.VMRuleOK || got.Opened != 2 || got.OpenNow != 0 || got.MaxOpen != 1 || len(got.Series) != 2 {
		t.Fatalf("%+v", got)
	}
	top := got.Series[0]
	if top.Service != "orders" || top.Opened != 2 || top.Max != 11 || top.Min != 5 || top.Last != 5 || len(top.Points) != 8 || top.Group[0].Key != "service.name" {
		t.Fatalf("en çok açılan grup önce: %+v", top)
	}
	if len(got.Warnings) != 1 || got.Warnings[0] != vmetrics.AlertWarnCounterNeedsRate {
		t.Errorf("sayaç uyarısı: %v", got.Warnings)
	}
	if time.Duration(got.To-got.From) != 24*time.Hour || got.StepSec != 60 {
		t.Errorf("pencere: %+v", got)
	}
}

// Ayarlar'daki cluster eşlemesi önizlemenin kararına ulaşır: kesilen cluster'ın
// Problem'i açık kalır, eşleme yoksa "site" sıradan etikettir ve 1 saatte kapanır.
func TestMetricRulePreviewClusterLabel(t *testing.T) {
	for mapped, open := range map[string]int{"site": 1, "": 0} {
		s := metricRuleServer(t, func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			if !strings.HasSuffix(r.URL.Path, "query_range") {
				fmt.Fprint(w, `{"status":"success","data":{}}`)
				return
			}
			start, _ := strconv.ParseFloat(r.Form.Get("start"), 64)
			var lost, other []string
			for i := range 120 {
				at := int64(start) + int64(i)*60
				if i < 3 {
					lost = append(lost, fmt.Sprintf(`[%d,"11"]`, at))
				}
				other = append(other, fmt.Sprintf(`[%d,"1"]`, at))
			}
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[
				{"metric":{"site":"c1","pod":"a"},"values":[%s]},
				{"metric":{"site":"c2","pod":"b"},"values":[%s]}]}}`, strings.Join(lost, ","), strings.Join(other, ","))
		})
		cfg := s.vmetrics.CurrentSettings()
		cfg.LabelMap.Cluster = mapped
		s.vmetrics.Configure(cfg)
		var got metricRulePreviewResponse
		w := postMetricPreview(s, strings.Replace(metricDraft, `"service.name"`, `"site","pod"`, 1), auth.RoleEditor)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Opened != 1 || got.OpenNow != open {
			t.Errorf("eşleme %q: %d, açılan %d, şu an açık %d, beklenen 1 ve %d", mapped, w.Code, got.Opened, got.OpenNow, open)
		}
	}
}

func TestMetricRulePreviewAnswers(t *testing.T) {
	reply := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); fmt.Fprint(w, body) }
	}
	rows := make([]string, evaluator.VMRuleMaxSeries+1)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"metric":{"service_name":"s%d"},"values":[[60,"1"]]}`, i)
	}
	many := `{"status":"success","data":{"resultType":"matrix","result":[` + strings.Join(rows, ",") + `]}}`
	for _, c := range []struct {
		name, body, role string
		h                http.HandlerFunc
		status           int
		want             string
	}{
		{"tavan bir cevaptır", metricDraft, auth.RoleAdmin, reply(200, many), 200, `"code":"too_many_series","message"`},
		{"veri yok", metricDraft, auth.RoleAdmin, reply(200, `{"status":"success","data":{"resultType":"matrix","result":[]}}`), 200, `"code":"no_data"`},
		{"VM hatası", metricDraft, auth.RoleAdmin, reply(500, `x`), 502, "error"},
		{"VM kurulu değil", metricDraft, auth.RoleAdmin, nil, 200, `"code":"vm_not_configured"`},
		{"izleyici", metricDraft, auth.RoleViewer, nil, 403, ""},
		{"bozuk gövde", `{`, auth.RoleAdmin, nil, 400, "invalid JSON"},
		{"başka hedef", `{"target":{"kind":"http_route"}}`, auth.RoleAdmin, nil, 400, "vm_metric"},
		{"geçersiz taslak", strings.Replace(metricDraft, `"max"`, `"p99"`, 1), auth.RoleAdmin, nil, 400, "aggregation"},
	} {
		w := postMetricPreview(metricRuleServer(t, c.h), c.body, c.role)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
}

// Gün içinde yenilenen pod'lar: toplam çok, aynı anda bir → önizleme hesaplanır.
func TestMetricRulePreviewChurn(t *testing.T) {
	churn := func(n, perMinute int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			if !strings.HasSuffix(r.URL.Path, "query_range") {
				fmt.Fprint(w, `{"status":"success","data":{}}`)
				return
			}
			start, _ := strconv.ParseFloat(r.Form.Get("start"), 64)
			rows := make([]string, n)
			for i := range rows {
				rows[i] = fmt.Sprintf(`{"metric":{"service_name":"p%d"},"values":[[%d,"1"]]}`, i, int64(start)+int64(i/perMinute)*60)
			}
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`, strings.Join(rows, ","))
		}
	}
	for _, c := range []struct {
		name         string
		n, perMinute int
		want         string
	}{
		{"gün boyu 80 pod, dakikada 1", 80, 1, evaluator.VMRuleOK},
		{"aynı anda 51", 80, 51, evaluator.VMRuleTooMany},
		{"günlük tavan", 201, 1, metricRuleTooManyDay},
	} {
		var got metricRulePreviewResponse
		w := postMetricPreview(metricRuleServer(t, churn(c.n, c.perMinute)), metricDraft, auth.RoleAdmin)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Code != c.want {
			t.Errorf("%s: %d %s, beklenen %s", c.name, w.Code, got.Code, c.want)
		}
	}
}

func TestMetricRulePreviewKey(t *testing.T) {
	var in chstore.AlertRule
	if err := json.Unmarshal([]byte(metricDraft), &in); err != nil {
		t.Fatal(err)
	}
	to := time.Unix(1_700_000_100, 0)
	key := func(r chstore.AlertRule) string {
		return metricRulePreviewKey(metricRuleDraft(r), "http://vm", "", "", to)
	}
	base := key(in)
	named := in
	named.Name, named.ID, named.Severity = "ad", "x", "critical"
	if key(named) != base {
		t.Error("ad ve şiddet sonucu değiştirmez")
	}
	for name, mut := range map[string]func(*chstore.AlertRule){
		"eşik":    func(r *chstore.AlertRule) { r.Threshold = 11 },
		"for":     func(r *chstore.AlertRule) { r.ForSec = 0 },
		"bekleme": func(r *chstore.AlertRule) { r.CooldownSec = 60 },
		"noData":  func(r *chstore.AlertRule) { tg := *r.Target; tg.NoData = "resolve"; r.Target = &tg },
	} {
		r := in
		mut(&r)
		if key(r) == base {
			t.Errorf("%s anahtarda yok", name)
		}
	}
	if metricRulePreviewKey(metricRuleDraft(in), "http://vm2", "", "", to) == base || metricRulePreviewKey(metricRuleDraft(in), "http://vm", "app", "", to) == base ||
		metricRulePreviewKey(metricRuleDraft(in), "http://vm", "", "app", to) == base {
		t.Error("VM adresi / servis etiketi anahtarda yok")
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
