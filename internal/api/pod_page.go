package api

// pod_page.go — pod sayfasının okumaları (operatör onayı 2026-12-25;
// docs/frontend/hosts-page-plan.md §1.3).
//
//	GET /api/clusters/pods/memory-trend?cluster=&namespace=&pod=
//	    bellek cümlesi: SABİT son 6 saat, sayfanın aralığı değil
//	GET /api/clusters/pods/siblings-memory?cluster=&namespace=&pod=&from=&to=
//	    aynı iş yükünün öteki pod'larının bellek ortalaması
//	GET /api/clusters/pods/network?…  (aynı parametreler)
//	    podun gelen / giden trafiği; bölüm açılınca istenir
//
// NEDEN pods/resources'a eklenmedi: üçü de ek bilgi. Yavaşlayan bir sorgu ana
// grafiği bekletmez, düşen uç yalnız kendi satırını boş bırakır.
//
// Rol kapısı yok: pods/detail ile aynı salt-okunur duruş (viewer görür).

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/entity/wlkind"
	"github.com/cilcenk/coremetry/internal/thanos"
	leaktrend "github.com/cilcenk/coremetry/internal/trend"
)

func init() { registerRoutesExtra("pod-page", (*Server).registerPodPageRoutes) }

func (s *Server) registerPodPageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/clusters/pods/memory-trend", s.getPodMemoryTrend)
	mux.HandleFunc("GET /api/clusters/pods/siblings-memory", s.getPodSiblingsMemory)
	mux.HandleFunc("GET /api/clusters/pods/network", s.getPodNetwork)
}

// podMemoryTrendTTL — dedektörle aynı adım (5 dk).
const podMemoryTrendTTL = 5 * time.Minute

// podLeakLimits — artış eşikleri bellek dedektörünün ayarından; tek kural.
func (s *Server) podLeakLimits(ctx context.Context) leaktrend.LeakLimits {
	c := chstore.DefaultMLMemLeak()
	if s.store != nil {
		c = chstore.NormalizeMLMemLeak(s.store.GetMLConfig(ctx).MemLeak)
	}
	return c.TrendLimits()
}

// podMemoryTrendKey — SAF: eşikler anahtarda, ayar değişince eski karar okunmaz.
func podMemoryTrendKey(cfgDigest, namespace, pod string, l leaktrend.LeakLimits) string {
	return fmt.Sprintf("cluster-pod-memtrend:v2:%s:%s:%g:%g:%g", cfgDigest, fnvStr(namespace, pod), l.MinR2, l.MinGrowthPct, l.MinGrowthB)
}

func (s *Server) getPodMemoryTrend(w http.ResponseWriter, r *http.Request) {
	a, ok := s.clusterPodChartRequest(w, r)
	if !ok {
		return
	}
	lim := s.podLeakLimits(r.Context())
	key := podMemoryTrendKey(tracePodCfgDigest(a.cfg), a.namespace, a.pod, lim)
	s.serveCached(w, r, key, podMemoryTrendTTL, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		return s.thanos.PodMemoryTrend(qctx, a.cfg, a.namespace, a.pod, time.Now(), lim)
	})
}

// podSiblingsMemory — GET /api/clusters/pods/siblings-memory.
type podSiblingsMemory struct {
	// Workload — ortak iş yükünün adı; boş = bilinmiyor, karşılaştırma yok.
	Workload string `json:"workload"`
	Pods     int    `json:"pods"`  // aynı iş yükündeki öteki pod'lar
	Count    int    `json:"count"` // ortalamaya son anda giren pod sayısı
	// Truncated — pod sayısı sorguya sığmadı; ortalama Count pod'dan.
	Truncated bool                `json:"truncated,omitempty"`
	Avg       []thanos.ValuePoint `json:"avg"`
}

type podLister interface {
	PodsNamed(ctx context.Context, pod string, cids []string, at time.Time) ([]entity.ResolvedPod, error)
	Pods(ctx context.Context, cid string, q entity.PodQuery, at time.Time) ([]entity.ResolvedPod, error)
}

// podSiblings — aynı cluster, namespace ve iş yükündeki öteki pod'lar. Yalnız
// aynı ada güvenilmez: başka cluster'daki aynı uygulama başka yük görür.
func podSiblings(ctx context.Context, l podLister, cid, namespace, pod string, at time.Time) (workload string, names []string, err error) {
	found, err := l.PodsNamed(ctx, pod, []string{cid}, at)
	id := ""
	for _, p := range found {
		if p.Namespace == namespace {
			id = p.Workload
		}
	}
	if id == "" {
		return "", nil, err
	}
	pods, err := l.Pods(ctx, cid, entity.PodQuery{Namespace: namespace, Workload: id}, at)
	if err != nil {
		return "", nil, err
	}
	for _, p := range pods {
		if p.Name != pod {
			names = append(names, p.Name)
		}
	}
	if _, name, ok := wlkind.FromPod(pod); ok {
		workload = name
	}
	return workload, names, nil
}

func (s *Server) getPodSiblingsMemory(w http.ResponseWriter, r *http.Request) {
	a, ok := s.clusterPodChartRequest(w, r)
	if !ok {
		return
	}
	key := clusterPodChartKey("siblings", tracePodCfgDigest(a.cfg), a.namespace, a.pod, a.from, a.to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		workload, names, err := podSiblings(qctx, s.entityResolver(), a.cfg.EffectiveID(), a.namespace, a.pod, a.to)
		if err != nil {
			return nil, err
		}
		out := podSiblingsMemory{Workload: workload, Pods: len(names), Avg: []thanos.ValuePoint{}}
		if len(names) == 0 {
			return out, nil
		}
		mem, err := s.thanos.PodsMemoryAvg(qctx, a.cfg, a.namespace, names, a.from, a.to)
		if err != nil {
			return nil, err
		}
		if mem.Avg != nil {
			out.Avg = mem.Avg
		}
		out.Count, out.Truncated = mem.Count, mem.Truncated
		return out, nil
	})
}

func (s *Server) getPodNetwork(w http.ResponseWriter, r *http.Request) {
	a, ok := s.clusterPodChartRequest(w, r)
	if !ok {
		return
	}
	key := clusterPodChartKey("network", tracePodCfgDigest(a.cfg), a.namespace, a.pod, a.from, a.to)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		qctx, cancel := context.WithTimeout(ctx, podChartTimeout)
		defer cancel()
		series, err := s.thanos.PodNetwork(qctx, a.cfg, a.namespace, a.pod, a.from, a.to)
		if err != nil {
			return nil, err
		}
		return map[string]any{"series": series}, nil
	})
}
