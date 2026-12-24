package api

// cluster_namespace_search.go — v0.10.2691 (operatör: "tüm cluster'larda
// namespace araması"): /clusters genel görünümünün arama kutusu.
//
//	GET /api/clusters/namespace-search?q=chat
//
// Kaynak entity syncer'ının cluster başına canlı dizini (Redis, 60 sn'de bir
// tazelenir; kapsama haritasıyla aynı okuyucu). Neden Thanos DEĞİL: arama
// bütün cluster'lara yayılır, tuş başına cluster sayısı kadar PromQL turu
// demektir. Dizini olmayan ya da yalnız span'den bilinen cluster sessizce
// boş sayılmaz: `unread`'de adıyla döner, sayfa onu yazar.
// Rol kapısı YOK: salt okur, viewer görür; mutasyon yok → audit yok.

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/nsglob"
)

func init() {
	registerRoutesExtra("cluster-namespace-search", (*Server).registerClusterNamespaceSearchRoutes)
}

func (s *Server) registerClusterNamespaceSearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clusters/namespace-search", s.getClusterNamespaceSearch)
}

const (
	nsSearchTTL      = 30 * time.Second // LiveLocalTTL ile aynı
	nsSearchLimit    = 200
	nsSearchQMax     = 100
	nsSearchParallel = 4
)

type nsSearchRow struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	Pods      int    `json:"pods"`
}

type nsSearchResult struct {
	Rows []nsSearchRow `json:"rows"`
	// Total — kesimden önceki eşleşme sayısı.
	Total  int      `json:"total"`
	Unread []string `json:"unread"`
}

type nsSearchCluster struct {
	name  string
	view  *entity.LiveView
	allow func(string) bool
}

// nsSearchPattern — SAF; "chat" → "*chat*", jokerli değer olduğu gibi.
func nsSearchPattern(q string) string {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || nsglob.IsPattern(q) {
		return q
	}
	return "*" + q + "*"
}

func nsSearchKey(digest, pattern string) string {
	return "cluster-ns-search:" + fnvStr(digest, pattern)
}

// searchNamespaces — SAF; adı aranan metinle başlayanlar önce, sonra ad, sonra cluster.
func searchNamespaces(pattern string, clusters []nsSearchCluster) nsSearchResult {
	res := nsSearchResult{Rows: []nsSearchRow{}, Unread: []string{}}
	for _, c := range clusters {
		if c.view == nil || c.view.SpanOnly || (c.view.KSM != nil && c.view.KSM.PodInfo == 0) {
			res.Unread = append(res.Unread, c.name)
		}
		if c.view == nil {
			continue
		}
		pods := map[string]int{}
		for _, p := range c.view.Pods {
			pods[p.Namespace]++
		}
		for ns, n := range pods {
			if ns != "" && nsglob.Match(pattern, ns) && c.allow(ns) {
				res.Rows = append(res.Rows, nsSearchRow{Cluster: c.name, Namespace: ns, Pods: n})
			}
		}
	}
	text := strings.Trim(pattern, "*")
	sort.Slice(res.Rows, func(i, j int) bool {
		a, b := res.Rows[i], res.Rows[j]
		if ap, bp := strings.HasPrefix(a.Namespace, text), strings.HasPrefix(b.Namespace, text); ap != bp {
			return ap
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Cluster < b.Cluster
	})
	res.Total = len(res.Rows)
	if len(res.Rows) > nsSearchLimit {
		res.Rows = res.Rows[:nsSearchLimit]
	}
	return res
}

func (s *Server) getClusterNamespaceSearch(w http.ResponseWriter, r *http.Request) {
	if s.thanos == nil || !s.thanos.HasEnabledClusters() {
		writeJSONError(w, http.StatusNotFound, "no thanos clusters configured")
		return
	}
	pattern := nsSearchPattern(r.URL.Query().Get("q"))
	if pattern == "" || !nsglob.Valid(pattern) || len(pattern) > nsSearchQMax {
		writeJSONError(w, http.StatusBadRequest, "q needs 2 to 98 characters")
		return
	}
	cfgs, digest := s.clusterFleetConfigs()
	s.serveCached(w, r, nsSearchKey(digest, pattern), nsSearchTTL, func(ctx context.Context) (any, error) {
		live := entity.LiveIndexFor(s.cache)
		in := make([]nsSearchCluster, len(cfgs))
		sem := make(chan struct{}, nsSearchParallel)
		var wg sync.WaitGroup
		for i, c := range cfgs {
			in[i] = nsSearchCluster{name: c.Name, allow: c.NamespaceAllowed()}
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				in[i].view, _ = live.View(ctx, c.EffectiveID())
			}()
		}
		wg.Wait()
		return searchNamespaces(pattern, in), nil
	})
}
