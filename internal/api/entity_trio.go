package api

// entity_trio.go — v0.10.2498: servis / endpoint / pod yeni görünümünün
// (frontend features/entityTrio) tek salt-okunur ucu. Mevcut pre-aggregate'in
// açıkça taşıdığı boyutu okur.
//
//   GET /api/entity-trio/pod?cluster=<kimlik | ad | span değeri>&namespace=&pod=&service=&from=&to=
//
// service (isteğe bağlı) seriyi o servisin span'lerine daraltır (servis
// sayfasındaki "yalnız pod X" çipi); servis listesi her zaman tam döner.
//
// Kaynak entity_seen_5m — ORDER BY (service_name, cluster, k8s_namespace,
// k8s_pod, time_bucket), günlük partition. İki okuma, ikisi de zaman sınırlı +
// LIMIT 2000 + max_execution_time 10:
//   (1) pod'un servisleri — mevcut EntitySeenForPods (klasik pod sayfasının
//       /api/entity/services okumasıyla aynı sorgu): cluster + pod süzgeci,
//       servis öneki yok → pencerenin günlük partition'larında toplam satırları
//       taranır (ham spans değil; satır = servis × pod × 5 dk).
//   (2) pod'un 5 dk serisi — chstore.PodSeenBuckets: (1)'in servis listesiyle
//       ORDER BY önekine oturur (servis × cluster × pod budanır).
// Yeni MV / şema / ham spans YOK. Pencere en çok 7 gün (5 dk × 2016 kova;
// 70 milyar span / 30 gün ölçeğinde de okunan satır sayısı pod × servis × kova
// ile sınırlı, span sayısından bağımsız).
//
// Neden mevcut uçlar değil: /api/entity/services pencere TOPLAMI verir; pod
// başına ZAMAN SERİSİ veren uç yok (/api/services/{name}/pods da toplam).
//
// cluster varlık modeliyle çözülür (resolveCluster: Remote Cluster kimliği /
// adı → span cluster değerleri, entities.go emsali); kayıt yoksa değer span
// cluster değeri sayılır. Pod ya da servis ADI eşleştirilmez.
// Rol kapısı yok (salt okunur; global auth middleware kimliksizi 401 yapar).
// serveCached 30 sn; anahtar TÜM girdileri ayrı ayrı özetler (fnvStr, ayırıcılı),
// pencere cacheBucket grid'inde.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const entityTrioMaxWindow = 7 * 24 * time.Hour

func (s *Server) registerEntityTrioRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/entity-trio/pod", s.getEntityTrioPod)
}

func init() { registerRoutesExtra("entity-trio", (*Server).registerEntityTrioRoutes) }

type entityTrioPodResp struct {
	Cluster   string                  `json:"cluster"`
	Namespace string                  `json:"namespace"`
	Pod       string                  `json:"pod"`
	Services  []chstore.EntitySeenAgg `json:"services"`
	Buckets   []chstore.PodSeenBucket `json:"buckets"`
	StepSec   int                     `json:"stepSec"`
	Source    string                  `json:"source"`
}

func entityTrioPodKey(cluster, namespace, pod, service string, from, to time.Time) string {
	return fmt.Sprintf("entity-trio:pod:%s:w=%s", fnvStr(cluster, namespace, pod, service), cacheBucket(from, to))
}

func (s *Server) getEntityTrioPod(w http.ResponseWriter, r *http.Request) {
	if !s.entityEnabled(w) {
		return
	}
	q := r.URL.Query()
	cluster := strings.TrimSpace(q.Get("cluster"))
	namespace := strings.TrimSpace(q.Get("namespace"))
	pod := strings.TrimSpace(q.Get("pod"))
	service := strings.TrimSpace(q.Get("service"))
	if cluster == "" || pod == "" || len(pod) > 253 || len(cluster) > 253 || len(namespace) > 253 || len(service) > 512 {
		writeJSONError(w, http.StatusBadRequest, "cluster and pod required")
		return
	}
	from, to := parseFromTo(r, time.Hour)
	if to.Sub(from) > entityTrioMaxWindow {
		from = to.Add(-entityTrioMaxWindow)
	}
	s.serveCached(w, r, entityTrioPodKey(cluster, namespace, pod, service, from, to), 30*time.Second, func(ctx context.Context) (any, error) {
		// Varlık modeli: cluster kimliği / adı → span cluster değerleri (birden çok olabilir).
		keys := []string{cluster}
		if c, ok := s.resolveCluster(cluster); ok {
			if k := c.SpanClusterKeys(); len(k) > 0 {
				keys = k
			}
		}
		svcs, err := s.store.EntitySeenForPods(ctx, keys, namespace, []string{pod}, from, to)
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(svcs))
		seen := map[string]bool{}
		for _, a := range svcs {
			if !seen[a.Service] && (service == "" || a.Service == service) {
				seen[a.Service] = true
				names = append(names, a.Service)
			}
		}
		buckets, err := s.store.PodSeenBuckets(ctx, names, keys, namespace, pod, from, to)
		if err != nil {
			return nil, err
		}
		return entityTrioPodResp{Cluster: cluster, Namespace: namespace, Pod: pod,
			Services: svcs, Buckets: buckets, StepSec: 300, Source: "entity_seen_5m"}, nil
	})
}
