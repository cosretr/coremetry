package api

// replica_health.go — operatör isteği 2026-12-18 (bir replikada
// sorun varsa System › Overview'da da görünsün).
//
//	GET /api/system/replica-health
//
// Neden system-stats yükünün parçası DEĞİL: o uç admin-only, 60 sn cache'li
// ve system.parts tarar; Overview sekmesi ise her role açık ve replika
// durumu 30 sn'de tazelenmeli. Ayrı, ucuz uç (chstore.ReplicaHealth: yalnız
// system.clusters + system.replicas) kendi TTL'iyle; system-stats ağırlığını
// paylaşmaz, onun hatası bu bölümü boş bırakmaz (ve tersi).
//
// Rol: kayıt satırında kapı YOK — viewer durumu GÖRMELİ (CLAUDE.md #7). Ama
// "ClickHouse node pressure" host adlarını yalnız admin görür (system-stats
// RequireRole admin), o yüzden admin dışı role DARALTILMIŞ yanıt gider:
// durum + sayılar, host adı / shard-replika numarası / ham hata metni yok
// (viewerReplicaHealth). Viewer altyapı hakkında bugünden fazlasını görmez.
//
// Cache: 30 sn serveCached; anahtar tek girdiyi (kapsam: admin|limited)
// taşır — küme adı sunucu yapılandırması, istek girdisi değil.

import (
	"context"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("replica-health", (*Server).registerReplicaHealthRoutes) }

func (s *Server) registerReplicaHealthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/replica-health", s.getReplicaHealth)
}

// replicaHealthKey — SAF: tek girdi kapsam; admin yanıtı daraltılmış
// yanıtla aynı anahtarı paylaşırsa viewer host adlarını görür.
func replicaHealthKey(full bool) string {
	if full {
		return "system:replica-health:scope=admin"
	}
	return "system:replica-health:scope=limited"
}

// viewerReplicaHealth — SAF: admin dışı rol için daraltma. Durum ve sayılar
// kalır; host listesi ve ham gerekçe (host/port taşıyabilir) gider.
func viewerReplicaHealth(in *chstore.ReplicaHealth) *chstore.ReplicaHealth {
	out := *in
	out.Hosts = []chstore.ReplicaHealthHost{}
	if out.State == chstore.ReplicaHealthUnknown {
		out.Reason = "the replica status query failed"
	}
	out.Limited = true
	return &out
}

func (s *Server) getReplicaHealth(w http.ResponseWriter, r *http.Request) {
	c := auth.FromContext(r.Context())
	full := c != nil && c.Role == auth.RoleAdmin
	s.serveCached(w, r, replicaHealthKey(full), 30*time.Second, func(ctx context.Context) (any, error) {
		rh := s.store.ReplicaHealth(ctx)
		if !full {
			rh = viewerReplicaHealth(rh)
		}
		return rh, nil
	})
}
