package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/thanos"
)

func TestClusterNodePageKeysDistinct(t *testing.T) {
	from := time.Unix(1790496000, 0)
	to := from.Add(time.Hour)
	seen := map[string]string{}
	for name, k := range map[string]string{
		"pod: temel":    nodeTopPodsKey("d1", "worker-1"),
		"pod: cluster":  nodeTopPodsKey("d2", "worker-1"),
		"pod: node":     nodeTopPodsKey("d1", "worker-2"),
		"disk: temel":   nodeDiskKey("d1", []string{"10.0.1.5"}, from, to),
		"disk: cluster": nodeDiskKey("d2", []string{"10.0.1.5"}, from, to),
		"disk: node":    nodeDiskKey("d1", []string{"10.0.1.6"}, from, to),
		"disk: iki ad":  nodeDiskKey("d1", []string{"10.0.1.5", "worker-1"}, from, to),
		"disk: pencere": nodeDiskKey("d1", []string{"10.0.1.5"}, from.Add(-time.Hour), to),
	} {
		if prev, dup := seen[k]; dup {
			t.Errorf("%s ile %s aynı anahtar: %s", name, prev, k)
		}
		seen[k] = name
	}
	// Namespace süzgeci değişince eski liste okunmaz.
	a := thanos.ClusterConfig{Name: "c", URL: "http://t", NamespaceFilter: "shop"}
	b := a
	b.NamespaceFilter = "shop|jobs"
	if tracePodCfgDigest(a) == tracePodCfgDigest(b) {
		t.Error("özet namespace süzgecini taşımıyor")
	}
}

func TestClusterNodePageEndpoints(t *testing.T) {
	f := newTPMFake(t, func(_, q string) (int, string) {
		if strings.Contains(q, "container_cpu_usage") {
			return 200, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"namespace":"shop","pod":"cart-0"},"value":[1790496000,"0.5"]}]}}`
		}
		return 200, `{"status":"success","data":{"resultType":"vector","result":[]}}`
	})
	s, _ := newTPMServer(t, f)
	get := func(path string, q url.Values, h http.HandlerFunc) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil))
		return rec
	}
	rec := get("/api/clusters/nodes/top-pods", url.Values{"cluster": {tpmCluster}, "node": {"worker-1"}}, s.getClusterNodeTopPods)
	var top thanos.NodeTopPods
	if err := json.Unmarshal(rec.Body.Bytes(), &top); err != nil || rec.Code != 200 || len(top.Pods) != 1 || top.Pods[0].MemBytes != nil {
		t.Fatalf("code=%d err=%v %+v", rec.Code, err, top)
	}
	for _, c := range []struct {
		name string
		q    url.Values
		h    http.HandlerFunc
		code int
	}{
		{"node yok", url.Values{"cluster": {tpmCluster}}, s.getClusterNodeTopPods, 400},
		{"instance yok", url.Values{"cluster": {tpmCluster}, "node": {"worker-1"}}, s.getClusterNodeDisk, 400},
		{"bilinmeyen cluster", url.Values{"cluster": {"yok"}, "node": {"worker-1"}}, s.getClusterNodeTopPods, 404},
		{"uzun ad", url.Values{"cluster": {tpmCluster}, "node": {strings.Repeat("a", 254)}}, s.getClusterNodeTopPods, 400},
	} {
		if rec := get("/api/clusters/nodes/x", c.q, c.h); rec.Code != c.code {
			t.Errorf("%s: %d, want %d", c.name, rec.Code, c.code)
		}
	}
}
