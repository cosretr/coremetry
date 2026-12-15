package api

// entity_hosts.go — K8s dışı host entity'leri entity API'sinde, salt-okunur.
//
// Fikstür bulgusu (Windows host'u, span + hostmetrics): canlı blob
// coremetry:entity:v1:live:(host) host'u taşıyordu ama
// /api/entity?id=host:<ad> 404 (yalnız ≥ 24 sa terfi etmiş kalıcı satır
// okunuyordu) ve /api/entities?cluster=(host) "cluster zorunlu" ile
// reddediliyordu ((host) bir Remote Cluster değil, sahte cluster_id).
//
// Kaynak sırası pod'larınkiyle aynı: "şimdi" → canlı blob (kanıtlanmamış
// aday dahil), kalıcı satır varsa ömür/tarihçe ondan; geçmiş an → yalnız
// kalıcı katman. host → servis ilişkisi Resolver.HostServices (canlı blob,
// yoksa kalıcı runs). Rol kapısı yok (viewer görür), yazma yok; cevaplar
// çağıranların serveCached anahtarlarıyla (entity_keys.go, tüm girdiler).

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
)

// hostRecord — SAF: canlı host → liste/detay yanıtlarının EntityRecord
// şekli (PodRecord emsali; ömür = görülme penceresi, ValidTo yok).
func hostRecord(h entity.LiveHost) chstore.EntityRecord {
	rec := chstore.EntityRecord{Type: entity.TypeHost, ClusterID: entity.HostClusterID, ID: entity.HostID(h.Name),
		Name: h.Name, Source: h.Source, NameStable: true}
	if h.FirstSeen > 0 {
		rec.FirstSeen = time.Unix(h.FirstSeen, 0).UTC()
		rec.ValidFrom = rec.FirstSeen
	}
	if h.LastSeen > 0 {
		rec.LastSeen = time.Unix(h.LastSeen, 0).UTC()
	}
	return rec
}

// mergeHostRecords — SAF: kalıcı satırlar + canlı adaylar, id başına tek
// kayıt (kalıcı satır kazanır: ömür bilgisi onda), ad sırası, ≤ limit.
func mergeHostRecords(stable []chstore.EntityRecord, live []entity.LiveHost, limit int) []chstore.EntityRecord {
	out := make([]chstore.EntityRecord, 0, len(stable)+len(live))
	seen := map[string]bool{}
	for _, r := range stable {
		if r.Type != entity.TypeHost || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		out = append(out, r)
	}
	for _, h := range live {
		rec := hostRecord(h)
		if seen[rec.ID] {
			continue
		}
		seen[rec.ID] = true
		out = append(out, rec)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// listHostEntities — /api/entities?cluster=(host)[&type=host][&q=]. Başka
// bir tür (pod, node …) bu sahte cluster'da yoktur → boş liste.
func (s *Server) listHostEntities(w http.ResponseWriter, r *http.Request, typ, search string, limit int, at time.Time) {
	key := entityListKey(entity.HostClusterID, typ, "", search, limit, at)
	s.serveCached(w, r, key, 15*time.Second, func(ctx context.Context) (any, error) {
		if typ != "" && typ != entity.TypeHost {
			return map[string]any{"cluster": entity.HostClusterID, "items": []chstore.EntityRecord{}}, nil
		}
		stable, err := s.store.EntityList(ctx, chstore.EntityListQuery{ClusterID: entity.HostClusterID, Type: entity.TypeHost, Search: search, At: at, Limit: limit})
		live, liveOK := s.entityResolver().LiveHosts(ctx, search, limit, at)
		if err != nil && !liveOK {
			return nil, err
		}
		return map[string]any{"cluster": entity.HostClusterID, "items": mergeHostRecords(stable, live, limit), "live": liveOK}, nil
	})
}

// hostEntityDetail — /api/entity?id=host:<ad>. Kalıcı satır varsa ömür ve
// tarihçe ondan; yalnız canlı aday ise tek kayıt (atMatch=true, stable=false).
// services = host → servis ilişkisi (Resolver.HostServices).
func (s *Server) hostEntityDetail(ctx context.Context, id string, ref entity.Ref, at time.Time) (any, error) {
	res := s.entityResolver()
	live, liveOK := res.LiveHost(ctx, ref.Name, at)
	cur, match, all, err := s.store.EntityLifetimesAt(ctx, id, at)
	if cur == nil && !liveOK {
		if err != nil {
			return nil, err
		}
		return nil, errNotFound
	}
	var rec chstore.EntityRecord
	if cur != nil {
		rec = *cur
	} else {
		rec = hostRecord(live)
		all, match = []chstore.EntityRecord{rec}, true
	}
	services, _ := res.HostServices(ctx, ref.Name, at)
	if services == nil {
		services = []string{}
	}
	out := map[string]any{
		"entity": rec, "parents": []chstore.EntityRecord{}, "children": map[string]int{}, "lifetimes": all,
		"atMatch": match, "live": liveOK, "stable": cur != nil, "services": services,
	}
	if liveOK && live.ClusterValue != "" {
		out["clusterValue"] = live.ClusterValue
	}
	return out, nil
}

// isHostClusterRef — ?cluster= sahte host cluster'ı mı.
func isHostClusterRef(ref string) bool { return strings.TrimSpace(ref) == entity.HostClusterID }

// hostDetailOrNull — SAF: bulunamayan host 404 yerine 200 + null döner
// (getEntity'deki gerekçe: host sayfasının kendi boş durumu var, tarayıcı
// 404'ü konsol hatası basıyordu). Diğer hatalar olduğu gibi geçer.
func hostDetailOrNull(d any, err error) (any, error) {
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	return d, err
}
