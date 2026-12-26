package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

// v0.10.2720 — keşifte okunamayan sorgu "bu serviste metrik yok" diye
// saklanmaz; cluster eşlemesi başlık oranında da karolarla aynı.

// bindSpyCache — yazılanı tutan önbellek (bağ yazımı görülsün diye).
type bindSpyCache struct {
	fakeCache
	mu sync.Mutex
	m  map[string][]byte
}

func (c *bindSpyCache) Set(_ context.Context, k string, v []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string][]byte{}
	}
	c.m[k] = append([]byte(nil), v...)
	return nil
}

func (c *bindSpyCache) keys(prefix string) (out []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

// discoveryRun — ?env=uat ile ilk açılış. failIf: hangi aralık sorgusu 500 döner.
func discoveryRun(t *testing.T, identity bool, failIf func(q string) bool) (*httptest.ResponseRecorder, *bindSpyCache) {
	t.Helper()
	fv := newFakeVM(t, func(path string, v url.Values) (int, string) {
		switch {
		case path == "/api/v1/label/deployment_environment_name/values":
			return 200, `{"status":"success","data":["prod","uat"]}`
		case path == "/api/v1/label/__name__/values":
			return 200, `{"status":"success","data":["http_server_request_duration_seconds_count","http_server_request_duration_seconds_bucket","http_server_request_duration_seconds_sum"]}`
		case path == "/api/v1/query":
			return 200, vmVector([]vmSeries{{labels: map[string]string{}, values: []float64{1}}}, false)
		case path == "/api/v1/query_range":
			q := v.Get("query")
			if failIf(q) {
				return 500, `{"status":"error","errorType":"internal","error":"zaman aşımı"}`
			}
			if identity && strings.Contains(q, "service_name") && !strings.Contains(q, `="uat"`) {
				return 200, vmMatrix([]vmSeries{{labels: map[string]string{"http_route": "/a"}, values: []float64{1, 2}}}, false)
			}
			return 200, vmMatrix(nil, false)
		}
		return fakeVMDefault(path, v)
	})
	s := fv.server()
	c := &bindSpyCache{}
	s.cache = c
	clusterEnvMemos.Store(s, &clusterEnvMemo{exp: time.Now().Add(time.Hour)}) // ClickHouse'a gitmesin
	r := httptest.NewRequest("GET", "/api/services/orders-api/metric-throughput?env=uat&breakdown=route&from=1700000000000000000&to=1700003600000000000", nil)
	r = r.WithContext(chstore.WithSettingsSnapshot(r.Context(), chstore.NewSettingsSnapshot(nil))) // ayar okuması yok
	r.SetPathValue("name", "orders-api")
	rec := httptest.NewRecorder()
	s.getServiceMetricThroughput(rec, r)
	return rec, c
}

func onlyBinding(t *testing.T, c *bindSpyCache) *tputBinding {
	t.Helper()
	ks := c.keys("cm:tputbind:")
	if len(ks) == 0 {
		return nil
	}
	var b tputBinding
	if err := json.Unmarshal(c.m[ks[0]], &b); err != nil || len(ks) != 1 {
		t.Fatalf("bağ: %v %v", ks, err)
	}
	return &b
}

func TestThroughputDiscoveryReadErrors_v0102720(t *testing.T) {
	// Kimlik okundu, ortam süzgeçli okuma düştü: hata söylenir, kimlik bağı DOĞRU yazılır.
	rec, c := discoveryRun(t, true, func(q string) bool { return strings.Contains(q, `="uat"`) })
	if b := onlyBinding(t, c); rec.Code < 500 || b == nil || b.None || b.Metric == "" {
		t.Errorf("süzgeçli okuma düştü: kod=%d bağ=%+v gövde=%s", rec.Code, b, rec.Body)
	}
	// Adayın kendisi okunamadı, kimse tutmadı: negatif bağ da gövde de saklanmaz, hata yazar.
	rec, c = discoveryRun(t, false, func(q string) bool { return strings.Contains(q, "service_name") })
	if b := onlyBinding(t, c); rec.Code != 200 || b != nil || !strings.Contains(rec.Body.String(), "candidateErrors") {
		t.Errorf("aday okunamadı: kod=%d bağ=%+v gövde=%s", rec.Code, b, rec.Body)
	}
	if ks := c.keys("svc-metric-tput"); len(ks) != 0 {
		t.Errorf("okunamayan gövde saklandı: %v", ks)
	}
	// Okuma temiz, metrik gerçekten yok: negatif bağ sürer.
	rec, c = discoveryRun(t, false, func(string) bool { return false })
	if b := onlyBinding(t, c); rec.Code != 200 || b == nil || !b.None {
		t.Errorf("metrik yok: kod=%d bağ=%+v gövde=%s", rec.Code, b, rec.Body)
	}
}

// scopedListReader — ortam etiketinin canlı değerleri olan liste okuyucusu.
type scopedListReader struct {
	redListReader
	live []string
}

func (r *scopedListReader) MetricLabelValuesIn(_ context.Context, _, label string, _, _ time.Time, _ int) ([]string, bool, error) {
	if label == httpEnvLabelDefault {
		return r.live, false, nil
	}
	return nil, false, nil
}

func (r *scopedListReader) QueryPromQLInstant(ctx context.Context, q string, at time.Time) ([]chstore.SpanMetricSeries, error) {
	if !strings.Contains(q, `deployment_environment_name="prod-cl-a"`) {
		return nil, nil // bu servisin serileri yalnız prod-cl-a taşıyor
	}
	return r.redListReader.QueryPromQLInstant(ctx, q, at)
}

// Etikette hem "cl-a" hem "prod-cl-a" canlı; servis prod-cl-a yazıyor.
func TestServicesREDMetricClusterMapped_v0102720(t *testing.T) {
	to := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	rd := &scopedListReader{live: []string{"cl-a", "prod-cl-a"},
		redListReader: redListReader{fams: map[string]map[string]map[string]float64{redFamilyHTTP: {"orders-api": {"200": 88, "503": 12}}}}}
	run := func(envs []string) (serviceREDMetricRow, bool) {
		r, ok := (&Server{}).buildServicesREDMetric(context.Background(), rd, []string{"orders-api"}, "", "cl-a", envs, to.Add(-time.Hour), to, false).Services["orders-api"]
		return r, ok
	}
	if r, ok := run([]string{"prod-cl-a"}); !ok || r.ErrorRate == nil || *r.ErrorRate != 12 {
		t.Errorf("cluster ortamla eşlenmeli: %+v %v", r, ok)
	}
	if _, ok := run(nil); ok {
		t.Error("eşlemesiz ham ad bu servisi bulmamalı (testin ayırt ediciliği)")
	}
	src := readFileT(t, "services_metric_red_list.go")
	if !strings.Contains(src, "s.singleServiceClusterEnvs(ctx, names, cluster, to)") {
		t.Error("uç cluster eşlemesini geçirmiyor")
	}
}
