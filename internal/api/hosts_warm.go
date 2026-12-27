package api

// hosts_warm.go — operatör 2026-12-27: prod'da 2000'den fazla host var, /hosts
// yavaş açılıyor. Liste zaten Redis'te duruyordu ama en çok 3 dakika; o süre
// geçince sayfayı ilk açan kişi bütün okumayı bekliyordu.
//
// Sayfa ısıtıcısı (page_warm.go) artık /hosts'un varsayılan görünümünü de önden
// tazeler. Services / Endpoints / Databases'ten iki farkı var:
//
//   - KOŞULLU: yalnız sayfa son 24 saatte açıldıysa. Bu okumalar bütün filoyu
//     tarar; kimsenin bakmadığı kurulumda koşmaz (hosts_list_last.go kuralı).
//   - KISA BAYAT UFKU: anahtarları pageWarmStaleFamilies'te YOK. Isıtıcı
//     durursa 10 dakikalık liste, yaşı yazılmadan güncel gibi gösterilirdi;
//     "son tam liste" (hosts_list_last.go) o işi yaşını söyleyerek yapıyor.
//
// Isıtılmayan: başka aralıklar ve node satırları (/api/clusters/nodes; cluster
// başına Thanos okuması, prod maliyeti ölçülmedi, docs/DECISIONS.md).

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	hostsWarmWindow     = 15 * time.Minute // Hosts.tsx useUrlRange('15m') (pin: hosts_warm_test.go)
	pageWarmVisitPrefix = "coremetry:warm:visit:"
	pageWarmVisitTTL    = 24 * time.Hour
)

// hostsWarmReqs — Hosts.tsx'in ilk istekleri. Sıra önemli: liste satır atarken
// problem ve dikkat yuvalarını, tür okuması da listeyi okur; önce onlar ısınır,
// hiçbir okuma aynı tikte iki kez yapılmaz.
func hostsWarmReqs(_, to time.Time, _ string) []pageWarmReq {
	q := pageWarmRange(to.Add(-hostsWarmWindow), to)
	return []pageWarmReq{
		{Route: "GET /api/hosts/problems", Query: url.Values{}, Handle: (*Server).getHostProblems},
		{Route: "GET /api/hosts/attention", Query: q, Handle: (*Server).getHostAttention},
		{Route: "GET /api/hosts", Query: q, Handle: (*Server).getHosts},
		{Route: "GET /api/hosts/kinds", Query: q, Handle: (*Server).getHostKinds},
	}
}

// pageWarmVisitSeen — sayfa adı → son iz (pod içi): dakikada en çok bir Redis yazımı.
var pageWarmVisitSeen sync.Map

// notePageVisit — sayfa açıldı: 24 saatlik iz. Isıtıcının kendi isteği iz
// bırakmaz, yoksa sayfa bir kez açılınca sonsuza dek ısıtılırdı.
func (s *Server) notePageVisit(r *http.Request, page string) {
	if s.cache == nil || pageWarmFrom(r.Context()) != nil {
		return
	}
	now := time.Now()
	if v, ok := pageWarmVisitSeen.Load(page); ok && now.Sub(v.(time.Time)) < pageWarmEnvNoteGap {
		return
	}
	pageWarmVisitSeen.Store(page, now)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.cache.Set(ctx, pageWarmVisitPrefix+page, []byte("1"), pageWarmVisitTTL)
	}()
}

// pageVisited — iz duruyor mu. Redis okunamazsa hayır: paylaşılan katman yokken
// ısıtılan liste 5 saniyede düşer, okuma boşa giderdi.
func (s *Server) pageVisited(ctx context.Context, page string) bool {
	_, ok, err := s.cache.Get(ctx, pageWarmVisitPrefix+page)
	return err == nil && ok
}
