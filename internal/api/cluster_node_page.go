package api

// cluster_node_page.go — node sayfasının ek okumaları (operatör onayı
// 2026-12-25; docs/frontend/hosts-page-plan.md dilim 5).
//
//	GET /api/clusters/nodes/top-pods?cluster=&node=
//	    node'u CPU'da ya da bellekte en çok kullanan pod'lar, sınırlarıyla
//	GET /api/clusters/nodes/disk?cluster=&instance=&from=&to=
//	    kök disk: boyut, boş alan, aralık çizgisi ve son 6 saat
//
// NEDEN /api/clusters/nodes'a eklenmedi: o uç bütün cluster'ı okur ve liste ile
// paylaşılır; buradaki sorgular tek node'un sayfası açılınca koşar. İkisi ayrı
// uç: biri yavaşlarsa öteki beklemez.
//
// Rol kapısı yok: salt okunur, viewer görür (cluster_pod_charts.go duruşu).
// Kısmi cevap önbelleğe yazılmaz.

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/thanos"
)

func init() { registerRoutesExtra("cluster-node-page", (*Server).registerClusterNodePageRoutes) }

func (s *Server) registerClusterNodePageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clusters/nodes/top-pods", s.getClusterNodeTopPods)
	mux.HandleFunc("GET /api/clusters/nodes/disk", s.getClusterNodeDisk)
}

const nodeTopPodsK = 5

// nodeTopPodsKey / nodeDiskKey — SAF. cfgDigest URL'yi, cluster matcher'ını ve
// namespace süzgecini taşır: süzgeç değişince eski pod listesi okunmaz.
func nodeTopPodsKey(cfgDigest, node string) string {
	return "cluster-node-top-pods:" + cfgDigest + ":" + fnvStr(node)
}

func nodeDiskKey(cfgDigest, instance string, from, to time.Time) string {
	return "cluster-node-disk:" + cfgDigest + ":" + fnvStr(instance) + ":" + cacheBucket(from, to)
}

// clusterNodeRequest — ortak doğrulama; ok=false ise cevap yazılmıştır.
func (s *Server) clusterNodeRequest(w http.ResponseWriter, r *http.Request, param string) (cfg thanos.ClusterConfig, node string, ok bool) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		writeJSONError(w, http.StatusNotFound, "no thanos clusters configured")
		return cfg, "", false
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("cluster"))
	node = strings.TrimSpace(q.Get(param))
	if name == "" || node == "" || len(node) > 253 {
		writeJSONError(w, http.StatusBadRequest, "cluster and "+param+" query params required")
		return cfg, "", false
	}
	if cfg, ok = s.thanos.ClusterByRef(name); !ok {
		writeJSONError(w, http.StatusNotFound, "unknown or disabled cluster")
		return cfg, "", false
	}
	return cfg, node, true
}

func (s *Server) getClusterNodeTopPods(w http.ResponseWriter, r *http.Request) {
	cfg, node, ok := s.clusterNodeRequest(w, r, "node")
	if !ok {
		return
	}
	s.serveCached(w, r, nodeTopPodsKey(tracePodCfgDigest(cfg), node), 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		res, err := s.thanos.NodeTopPods(qctx, cfg, node, nodeTopPodsK)
		if err != nil {
			return nil, err
		}
		if res.Partial() {
			return uncacheable(res), nil
		}
		return res, nil
	})
}

func (s *Server) getClusterNodeDisk(w http.ResponseWriter, r *http.Request) {
	cfg, instance, ok := s.clusterNodeRequest(w, r, "instance")
	if !ok {
		return
	}
	from, to := parseFromTo(r, time.Hour)
	from, to, _ = clampThanosWindow(from, to)
	s.serveCached(w, r, nodeDiskKey(tracePodCfgDigest(cfg), instance, from, to), 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		res, err := s.thanos.NodeRootDisk(qctx, cfg, instance, from, to, time.Now())
		if err != nil {
			return nil, err
		}
		if res.Partial() {
			return uncacheable(res), nil
		}
		return res, nil
	})
}
