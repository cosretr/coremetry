package api

// presence_page.go — v0.10.2601 (operatör 2026-12-06: "online userların
// nereye baktıklarını da görebilir miyim"; karar: yalnız admin görür,
// kullanıcıya ayrıca belirtilmez).
//
// Önyüz her API isteğinde açık sayfanın yolunu `X-Coremetry-Page` başlığında
// taşır (lib/api.ts request). Presence ara katmanı (presence.go) damgayla
// birlikte bu yolu da Redis'e yazar: `coremetry:presence:page:<uid>` =
// {"p":"<yol>","at":<unix ns>}. Yazma yangın-ve-unut ve kısıtlı: sayfa
// değişince en erken presencePageEvery sonra, değişmezse damgayla (dakikada
// bir). Geçmiş tutulmaz; yalnız son sayfa, TTL presenceTTL.
//
// Okuma ayrı uç ve YALNIZ admin: GET /api/presence/pages → userID → {page,
// at}. /api/presence/online her role açık ve alan kümesi bilinçli dar
// (presence_online.go) — sayfa oraya EKLENMEZ.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cilcenk/coremetry/internal/auth"
)

const (
	presencePageHeader    = "X-Coremetry-Page"
	presencePageKeyPrefix = "coremetry:presence:page:"
	presencePageMaxBytes  = 200
	// presencePageEvery — sayfa değişikliğinin en sık yazımı (kullanıcı başına, pod başına).
	presencePageEvery = 10 * time.Second
)

func init() { registerRoutesExtra("presence-pages", (*Server).registerPresencePageRoutes) }

func (s *Server) registerPresencePageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/presence/pages", auth.RequireRole(auth.RoleAdmin, s.getPresencePages))
}

// presencePage — Redis değeri ve uç satırı.
type presencePage struct {
	Page string `json:"p"`
	At   int64  `json:"at"` // unix ns
}

// sanitizePresencePage — SAF: başlık değeri → saklanacak yol. "/" ile
// başlamayan, kontrol karakterli ya da boş değer "" (yazılmaz); uzun değer
// rune sınırında kesilir.
func sanitizePresencePage(raw string) string {
	v := strings.TrimSpace(raw)
	if !strings.HasPrefix(v, "/") || !utf8.ValidString(v) {
		return ""
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return ""
		}
	}
	if len(v) > presencePageMaxBytes {
		cut := presencePageMaxBytes
		for cut > 0 && !utf8.RuneStart(v[cut]) {
			cut--
		}
		v = v[:cut]
	}
	return v
}

// pageTracker — kullanıcı başına son yazılan sayfa ve zamanı (pod içi kısıt).
type pageTracker struct {
	last map[string]presencePage
}

// shouldWritePage — SAF karar (kilit çağıranda): sayfa değiştiyse son
// yazımdan en az presencePageEvery sonra; değişmediyse presenceStampEvery'de
// bir (tazelik: okuma çevrimiçi penceresine bakar).
func (pt *pageTracker) shouldWritePage(userID, page string, now time.Time) bool {
	if userID == "" || page == "" {
		return false
	}
	prev, ok := pt.last[userID]
	age := now.UnixNano() - prev.At
	switch {
	case !ok:
	case prev.Page != page && age >= int64(presencePageEvery):
	case age >= int64(presenceStampEvery):
	default:
		return false
	}
	if len(pt.last) >= presenceMaxTracked {
		pt.last = make(map[string]presencePage)
	}
	pt.last[userID] = presencePage{Page: page, At: now.UnixNano()}
	return true
}

// stampPage — sayfa yazımı; yangın-ve-unut, hata yutulur (presence gibi).
func (p *presenceTracker) stampPage(userID, raw string) {
	page := sanitizePresencePage(raw)
	now := p.now()
	p.mu.Lock()
	if p.pages.last == nil {
		p.pages.last = make(map[string]presencePage)
	}
	ok := p.pages.shouldWritePage(userID, page, now)
	p.mu.Unlock()
	if !ok {
		return
	}
	val, _ := json.Marshal(presencePage{Page: page, At: now.UnixNano()})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = p.cache.Set(ctx, presencePageKeyPrefix+userID, val, presenceTTL)
	}()
}

// pagesOf — kullanıcıların son sayfaları (MGET, 256'lık parçalar). Okunamayan
// ya da bozuk değer yok sayılır.
func (p *presenceTracker) pagesOf(ctx context.Context, userIDs []string) map[string]presencePage {
	out := map[string]presencePage{}
	if p == nil || p.cache == nil {
		return out
	}
	for start := 0; start < len(userIDs); start += presenceMGetChunk {
		chunk := userIDs[start:min(start+presenceMGetChunk, len(userIDs))]
		keys := make([]string, len(chunk))
		for i, id := range chunk {
			keys[i] = presencePageKeyPrefix + id
		}
		vals, err := p.cache.MGet(ctx, keys)
		if err != nil || len(vals) != len(keys) {
			continue
		}
		for i, v := range vals {
			var pg presencePage
			if len(v) == 0 || json.Unmarshal(v, &pg) != nil || pg.Page == "" {
				continue
			}
			out[chunk[i]] = pg
		}
	}
	return out
}

// presencePageRow — uç satırı.
type presencePageRow struct {
	Page string `json:"page"`
	At   int64  `json:"at"` // unix ns
}

// getPresencePages — admin: çevrimiçi kullanıcıların son sayfası. Önbelleksiz
// (admin ekranı, tek MGET).
func (s *Server) getPresencePages(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	ids := make([]string, 0, len(users))
	for _, u := range users {
		if !u.Disabled {
			ids = append(ids, u.ID)
		}
	}
	writeJSON(w, shapePresencePages(s.presence.pagesOf(r.Context(), ids), time.Now().UnixNano()))
}

// shapePresencePages — SAF: yalnız çevrimiçi penceresindeki sayfalar.
func shapePresencePages(pages map[string]presencePage, nowNs int64) map[string]presencePageRow {
	out := make(map[string]presencePageRow, len(pages))
	for id, pg := range pages {
		if presenceOnline(pg.At, nowNs) {
			out[id] = presencePageRow(pg)
		}
	}
	return out
}
