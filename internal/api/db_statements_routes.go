package api

// db_statements_routes.go — v0.10.1162: bir veritabanının TÜM ifadeleri.
// GET /api/databases/statements?from&to&db_system&db_name[&service][&q][&limit][&offset][&sort][&dir]
// (service: 2026-12-18, D1 — çağıran servis süzgeci, MV ORDER BY öneki)
// → {rows, hasMore}. /api/databases/slow-queries ile aynı MV okuması ve satır
// şekli; fark sayfalama + örnek SQL'de arama (operatör: "sadece slow queries
// değil, bir veritabanının tüm sorgularına ulaşabilmeliyim"). Kimlikli her rol.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("db-statements", (*Server).registerDBStatementsRoutes) }

func (s *Server) registerDBStatementsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/databases/statements", auth.RequireAnyRole([]string{auth.RoleAdmin, auth.RoleEditor, auth.RoleViewer}, s.getDBStatements))
}

// dbStatementsSearchMax — arama metni tavanı (önbellek anahtarına girer).
const dbStatementsSearchMax = 200

func (s *Server) getDBStatements(w http.ResponseWriter, r *http.Request) {
	from, to := parseFromTo(r, time.Hour)
	q := r.URL.Query()
	dbSystem := strings.TrimSpace(q.Get("db_system"))
	dbName := strings.TrimSpace(q.Get("db_name"))
	service := strings.TrimSpace(q.Get("service"))
	search := strings.TrimSpace(q.Get("q"))
	if rs := []rune(search); len(rs) > dbStatementsSearchMax {
		search = string(rs[:dbStatementsSearchMax])
	}
	limit, offset := chstore.ClampDBStatementsPage(parseInt(q.Get("limit"), 100), parseInt(q.Get("offset"), 0))
	// v0.10.1525 — sunucu sırası (DataTable serverSort); beyaz listeye anahtardan
	// ÖNCE indirgenir, crafted ?sort= ayrı önbellek yuvası basamaz.
	sort := chstore.NormalizeDBStatementsSort(strings.TrimSpace(q.Get("sort")), strings.TrimSpace(q.Get("dir")))
	key := dbStatementsKey(from, to, dbSystem, dbName, service, search, limit, offset, sort)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		return s.store.GetDBStatements(ctx, from, to, dbSystem, dbName, service, search, limit, offset, sort)
	})
}

// dbStatementsKey — SAF: anahtar TÜM girdileri taşır (v0.5.187 çapraz
// zehirlenme sınıfı); sıra v0.10.1525'de girdi oldu.
// 2026-12-18 (D1) — service da girdi.
func dbStatementsKey(from, to time.Time, dbSystem, dbName, service, search string, limit, offset int, sort chstore.DBStatementsSort) string {
	return fmt.Sprintf("db-statements:from=%d:to=%d:sys=%q:db=%q:svc=%q:q=%q:limit=%d:offset=%d:sort=%s:desc=%v",
		from.UnixNano()/int64(time.Minute), to.UnixNano()/int64(time.Minute),
		dbSystem, dbName, service, strings.ToLower(search), limit, offset, sort.Key, sort.Desc)
}
