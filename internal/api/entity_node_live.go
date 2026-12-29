package api

// entity_node_live.go — envanterde kaydı olmayan node'un canlı metrikten kaydı.
//
// Hosts ve Clusters listeleri node'u doğrudan metrikten çizer; node sayfası ise
// yalnız envanter satırını okurdu. Envanter eşitlemesi beş sorgudan biri düşünce o
// cluster için hiçbir satır yazmaz (entity/thanos_source.go Fetch), listedeki node'un
// sayfası da "kayıt bulunamadı" derdi. Satır yoksa burada tek küçük sorgu sorulur.
// Yazma yok; cevap çağıranın serveCached anahtarıyla (15 sn).

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/thanos"
)

const nodeLiveTimeout = 5 * time.Second

// nodeLiveQuery — SAF: node'un kendi serisi; kube_node_info yoksa üstündeki bir pod'un serisi.
func nodeLiveQuery(node string) string {
	m := "{node=" + strconv.Quote(node) + "}"
	return "kube_node_info" + m + " or topk(1, kube_pod_info" + m + ")"
}

// nodeLiveRecord — SAF: örnekler → kayıt; örnek yoksa false. Etiketler yalnız
// kube_node_info serisinden (pod serisi node adını kanıtlar, etiketini değil).
func nodeLiveRecord(ref entity.Ref, samples []thanos.Sample, now time.Time) (chstore.EntityRecord, bool) {
	if len(samples) == 0 {
		return chstore.EntityRecord{}, false
	}
	rec := chstore.EntityRecord{Type: entity.TypeNode, ClusterID: ref.ClusterID, ID: entity.NodeID(ref.ClusterID, ref.Name), Name: ref.Name,
		ParentID: entity.ClusterID(ref.ClusterID), Source: entity.SourceThanos, ValidFrom: now, FirstSeen: now, LastSeen: now, NameStable: true}
	for _, s := range samples {
		if s.Labels["pod"] != "" && s.Labels["kernel_version"] == "" {
			continue
		}
		rec.UID = s.Labels["system_uuid"]
		rec.Labels = entity.AllowedLabels(map[string]string{"internal_ip": s.Labels["internal_ip"],
			"kernel_version": s.Labels["kernel_version"], "os_image": s.Labels["os_image"]})
		break
	}
	return rec, true
}

// nodeLiveDetail — envanterde olmayan node'un ayrıntısı. Metrikte de yoksa errNotFound;
// metrik okunamadıysa "yok" denmez, kaynağın hatası döner (502).
func (s *Server) nodeLiveDetail(ctx context.Context, ref entity.Ref, at time.Time) (any, error) {
	if s.thanos == nil {
		return nil, errNotFound
	}
	cfg, ok := s.thanos.ClusterByID(ref.ClusterID)
	if !ok {
		return nil, errNotFound
	}
	qctx, cancel := context.WithTimeout(ctx, nodeLiveTimeout)
	defer cancel()
	samples, err := s.thanos.InstantSamples(qctx, cfg, nodeLiveQuery(ref.Name))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", errUpstream, cfg.Name, err)
	}
	rec, ok := nodeLiveRecord(ref, samples, time.Now().UTC())
	if !ok {
		return nil, errNotFound
	}
	return map[string]any{"entity": rec, "parents": []chstore.EntityRecord{}, "children": map[string]int{},
		"lifetimes": []chstore.EntityRecord{}, "atMatch": at.IsZero(), "liveOnly": true,
		"cluster": map[string]any{"id": cfg.EffectiveID(), "name": cfg.Name}}, nil
}
