package api

// service_dbqueries.go — v0.10.2720: servisin en pahalı veritabanı sorguları.
// Uç api.go'dan buraya taşındı (api.go büyümez); yeni olan yalnız ?env=.
//
//   GET /api/services/{name}/db-queries?from=&to=&limit=&cluster=&env=
//
// Rol kapısı yok: salt okunur, viewer da görür. Ortam ve cluster aynı ham
// okumaya koşul olarak girer (yeni sorgu yok) ve önbellek anahtarındadır.

import (
	"context"
	"net/http"
	"time"
)

func init() { registerRoutesExtra("service-dbqueries", (*Server).registerServiceDBQueryRoutes) }

func (s *Server) registerServiceDBQueryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/services/{name}/db-queries", s.getServiceDBQueries)
}

func (s *Server) getServiceDBQueries(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		writeJSONError(w, http.StatusBadRequest, "service name required")
		return
	}
	q := r.URL.Query()
	from := parseTime(q.Get("from"))
	to := parseTime(q.Get("to"))
	if from.IsZero() || to.IsZero() {
		// Sensible default: last 15 minutes. The /service
		// detail page sets explicit `from`/`to` from its
		// own range picker; the default just keeps the
		// endpoint useful for direct API use.
		to = time.Now()
		from = to.Add(-15 * time.Minute)
	}
	limit, cluster, env := serviceDBQueriesScope(q)
	// v0.10.16 (F0.2a) — anahtar nanosaniye taşıdığı sürece `to`
	// şimdi-tabanlı olduğu için HER istek benzersizdi: cache'in dört
	// mekanizması da ölüydü. Pencere ve anahtar aynı dakika kovasından
	// türetiliyor ki veriyle adı uyuşsun (service_dbqueries_key.go).
	from, to = serviceDBQueriesWindow(from, to)
	key := serviceDBQueriesKey(name, from, to, limit, cluster, env)
	s.serveCached(w, r, key, time.Minute, func(ctx context.Context) (any, error) {
		return s.store.GetTopDBQueries(ctx, name, from, to, limit, cluster, env)
	})
}
