package api

// cluster_pod_charts.go — v0.10.2696 (entity denetimi D3): pod grafiklerinin ek katmanı.
//
//	GET /api/clusters/pods/resources?cluster=&namespace=&pod=&from=&to=
//	    container başına CPU serisi + istek / limit
//	GET /api/clusters/pods/throttle?…  (aynı parametreler)
//	    container başına CPU kısıtlaması (%) + koşan sorgunun metni
//
// NEDEN pods/detail'e eklenmedi: o uç CPU ve belleği besler. Kube-state-metrics ya da CFS sorgusu
// yavaşladığında ana grafik onu beklemez; her biri ayrı istek, ayrı önbellek.
//
// Rol kapısı yok: pods/detail ile aynı salt-okunur duruş (viewer görür). Kısmi cevap (bir sorgu düştü)
// önbelleğe YAZILMAZ; yoksa geçici bir hata 60 sn boyunca "limit okunamadı" gösterirdi.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/thanos"
)

func init() { registerRoutesExtra("cluster-pod-charts", (*Server).registerClusterPodChartRoutes) }

func (s *Server) registerClusterPodChartRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clusters/pods/resources", s.getClusterPodResources)
	mux.HandleFunc("GET /api/clusters/pods/throttle", s.getClusterPodThrottle)
}

const podChartTimeout = 10 * time.Second

// clusterPodChartKey — SAF: kimlik parçaları tek özete girer (ad sınırları kaybolmaz); pencere 30 sn ızgarada.
func clusterPodChartKey(kind, cfgDigest, namespace, pod string, from, to time.Time) string {
	return fmt.Sprintf("cluster-pod-%s:%s:%s:%s", kind, cfgDigest, fnvStr(namespace, pod), cacheBucket(from, to))
}

type clusterPodChartArgs struct {
	cfg            thanos.ClusterConfig
	namespace, pod string
	from, to       time.Time
}

// clusterPodChartRequest — iki ucun ortak doğrulaması; ok=false ise cevap yazılmıştır.
func (s *Server) clusterPodChartRequest(w http.ResponseWriter, r *http.Request) (a clusterPodChartArgs, ok bool) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		writeJSONError(w, http.StatusNotFound, "no thanos clusters configured")
		return a, false
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	a.namespace, a.pod = strings.TrimSpace(q.Get("namespace")), strings.TrimSpace(q.Get("pod"))
	if name == "" || a.namespace == "" || a.pod == "" {
		writeJSONError(w, http.StatusBadRequest, "cluster, namespace, pod query params required")
		return a, false
	}
	if len(a.namespace) > 253 || len(a.pod) > 253 {
		writeJSONError(w, http.StatusBadRequest, "namespace or pod too long")
		return a, false
	}
	if a.cfg, ok = s.thanos.ClusterByRef(name); !ok {
		writeJSONError(w, http.StatusNotFound, "unknown or disabled cluster")
		return a, false
	}
	a.from, a.to = parseFromTo(r, time.Hour)
	a.from, a.to, _ = clampThanosWindow(a.from, a.to)
	return a, true
}

func (s *Server) getClusterPodResources(w http.ResponseWriter, r *http.Request) {
	a, ok := s.clusterPodChartRequest(w, r)
	if !ok {
		return
	}
	// "2": v0.10.2696 kaydında `running` yok; eski biçim okunmasın.
	key := clusterPodChartKey("resources2", tracePodCfgDigest(a.cfg), a.namespace, a.pod, a.from, a.to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		res, err := s.thanos.PodResources(qctx, a.cfg, a.namespace, a.pod, a.from, a.to)
		if err != nil {
			return nil, err
		}
		if res.Partial() {
			return uncacheable(res), nil
		}
		return res, nil
	})
}

func (s *Server) getClusterPodThrottle(w http.ResponseWriter, r *http.Request) {
	a, ok := s.clusterPodChartRequest(w, r)
	if !ok {
		return
	}
	key := clusterPodChartKey("throttle", tracePodCfgDigest(a.cfg), a.namespace, a.pod, a.from, a.to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		series, query, err := s.thanos.PodThrottle(qctx, a.cfg, a.namespace, a.pod, a.from, a.to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"series": series, "query": query}, nil
	})
}
