package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/thanos"
)

const podChartsBody = `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`

func podChartsOK(_, q string) (int, string) {
	res := ""
	switch {
	case strings.Contains(q, "container_cpu_usage"), strings.Contains(q, "cfs_periods"):
		res = `{"metric":{"container":"app"},"values":[[1790496000,"0.5"]]}`
	case strings.Contains(q, "resource_limits"):
		res = `{"metric":{"container":"app","resource":"cpu"},"values":[[1790496000,"2"]]}`
	}
	return 200, strings.Replace(podChartsBody, "%s", res, 1)
}

func podChartsGet(t *testing.T, s *Server, path string, mod func(url.Values)) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerClusterPodChartRoutes(mux)
	q := url.Values{"cluster": {tpmCluster}, "namespace": {"shop"}, "pod": {"api-1"},
		"from": {strconv.FormatInt(tpmFromNs, 10)}, "to": {strconv.FormatInt(tpmToNs, 10)}}
	if mod != nil {
		mod(q)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/clusters/pods/"+path+"?"+q.Encode(), nil))
	return rec
}

func TestClusterPodResources(t *testing.T) {
	f := newTPMFake(t, podChartsOK)
	s, _ := newTPMServer(t, f)
	rec := podChartsGet(t, s, "resources", nil)
	var got thanos.PodResources
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("code=%d err=%v body=%s", rec.Code, err, rec.Body)
	}
	if len(got.CPU) != 1 || len(got.Containers) != 1 || got.Containers[0].CPULimitCores != 2 || got.Partial() {
		t.Fatalf("got %+v", got)
	}
	podChartsGet(t, s, "resources", nil)
	if ranges, instant := f.calls(); ranges != 3 || instant != 0 {
		t.Fatalf("ikinci istek önbellekten gelmeli: range=%d instant=%d", ranges, instant)
	}
}

// Kısmi cevap döner ama önbelleğe yazılmaz: ikinci istek kaynağa yeniden sorar.
func TestClusterPodResourcesPartialNotCached(t *testing.T) {
	f := newTPMFake(t, func(p, q string) (int, string) {
		if strings.Contains(q, "resource_requests") {
			return 500, `{"status":"error"}`
		}
		return podChartsOK(p, q)
	})
	s, _ := newTPMServer(t, f)
	for i := 0; i < 2; i++ {
		rec := podChartsGet(t, s, "resources", nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"requestsFailed":true`) {
			t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
		}
	}
	if ranges, _ := f.calls(); ranges != 6 {
		t.Fatalf("range = %d, want 6", ranges)
	}
}

func TestClusterPodThrottle(t *testing.T) {
	f := newTPMFake(t, podChartsOK)
	s, _ := newTPMServer(t, f)
	rec := podChartsGet(t, s, "throttle", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"name":"app"`) || !strings.Contains(rec.Body.String(), "cfs_throttled") {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	if ranges, _ := f.calls(); ranges != 1 {
		t.Fatalf("range = %d, want 1", ranges)
	}
}

func TestClusterPodChartValidation(t *testing.T) {
	f := newTPMFake(t, podChartsOK)
	s, _ := newTPMServer(t, f)
	for _, c := range []struct {
		name string
		mod  func(url.Values)
		code int
	}{
		{"pod yok", func(q url.Values) { q.Del("pod") }, 400},
		{"uzun namespace", func(q url.Values) { q.Set("namespace", strings.Repeat("a", 254)) }, 400},
		{"bilinmeyen cluster", func(q url.Values) { q.Set("cluster", "yok") }, 404},
		{"kapalı cluster", func(q url.Values) { q.Set("cluster", "dc-east-2") }, 404},
	} {
		for _, path := range []string{"resources", "throttle"} {
			if rec := podChartsGet(t, s, path, c.mod); rec.Code != c.code {
				t.Errorf("%s %s: code=%d want %d", c.name, path, rec.Code, c.code)
			}
		}
	}
}

func TestClusterPodChartKeyDistinct(t *testing.T) {
	from := time.Unix(1790496000, 0)
	to := from.Add(time.Hour)
	seen := map[string]string{}
	for name, k := range map[string]string{
		"temel":     clusterPodChartKey("resources", "d1", "shop", "api-1", from, to),
		"tür":       clusterPodChartKey("throttle", "d1", "shop", "api-1", from, to),
		"cluster":   clusterPodChartKey("resources", "d2", "shop", "api-1", from, to),
		"namespace": clusterPodChartKey("resources", "d1", "shop2", "api-1", from, to),
		"pod":       clusterPodChartKey("resources", "d1", "shop", "api-2", from, to),
		"ad sınırı": clusterPodChartKey("resources", "d1", "shopapi", "-1", from, to),
		"pencere":   clusterPodChartKey("resources", "d1", "shop", "api-1", from.Add(-time.Hour), to),
	} {
		if prev, dup := seen[k]; dup {
			t.Errorf("%s ile %s aynı anahtar: %s", name, prev, k)
		}
		seen[k] = name
	}
}

// v0.10.2697 — başlık ve kopyalanır sorgu pencereyi çizgiyle aynı cevaptan okur: bildirilen = koşan.
func TestClusterPodDetailRateWindow(t *testing.T) {
	for days, want := range map[int]int{1: 300, 30: 7200} {
		var win atomic.Bool
		f := newTPMFake(t, func(p, q string) (int, string) {
			if strings.Contains(q, "container_cpu_usage") && strings.Contains(q, "["+strconv.Itoa(want)+"s]") {
				win.Store(true)
			}
			return podChartsOK(p, q)
		})
		s, _ := newTPMServer(t, f)
		q := url.Values{"cluster": {tpmCluster}, "namespace": {"shop"}, "pod": {"api-1"},
			"from": {strconv.FormatInt(tpmToNs-int64(days)*24*int64(time.Hour), 10)}, "to": {strconv.FormatInt(tpmToNs, 10)}}
		rec := httptest.NewRecorder()
		s.getClusterPodDetail(rec, httptest.NewRequest(http.MethodGet, "/api/clusters/pods/detail?"+q.Encode(), nil))
		var got struct {
			RateWindowSec int `json:"rateWindowSec"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || got.RateWindowSec != want || !win.Load() {
			t.Errorf("%d gün: code=%d err=%v rateWindowSec=%d want %d, sorguda=%v", days, rec.Code, err, got.RateWindowSec, want, win.Load())
		}
	}
}
