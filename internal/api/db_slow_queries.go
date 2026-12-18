package api

// db_slow_queries.go — GET /api/databases/slow-queries handler'ı (2026-12-18,
// Databases tur 1 D1: api.go'dan taşındı; rota api.go'da kalır).
//
//	?from&to&db_system&db_name[&service][&limit]
//
// service (yeni): çağıran servis süzgeci — /databases ?dbcaller= ifade
// kartına da uygulansın diye. db_statement_summary_5m ORDER BY
// (db_system, db_name, service_name, stmt_hash, time_bucket): service_name
// yalnız db_system ve db_name de verilince dizinli önektir; ikisi yoksa
// (liste sayfasında yalnız ?dbcaller=) aynı MV tarama aralığında satır
// süzgecidir — süzgeçsiz kartın taramasından pahalı değil, ama budamaz.
// Mevcut ham yolda (MV yokken) spans birincil anahtarına gider. Yeni pahalı
// okuma yok.

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// getSlowQueriesGlobal — cross-service slow-query catalog
// (v0.5.165). One row per (service, normalized statement) pair
// ordered by total wall-clock time. Filterable by db_system,
// db_name and (2026-12-18) calling service.
// 60s cache because operators tend to refresh this page when
// hunting "what's hot today" and the underlying GROUP BY is
// expensive at billion-span scale.
func (s *Server) getSlowQueriesGlobal(w http.ResponseWriter, r *http.Request) {
	from, to := parseFromTo(r, time.Hour)
	q := r.URL.Query()
	dbSystem := strings.TrimSpace(q.Get("db_system"))
	// v0.9.272 — narrow by the actual database (Oracle service name / SID,
	// PostgreSQL or MongoDB database name), not just the engine.
	dbName := strings.TrimSpace(q.Get("db_name"))
	service := strings.TrimSpace(q.Get("service"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	key := slowQueriesGlobalKey(cacheBucket(from, to), dbSystem, dbName, service, limit)
	s.serveCached(w, r, key, 60*time.Second, func(ctx context.Context) (any, error) {
		return s.store.GetSlowQueriesGlobal(ctx, from, to, dbSystem, dbName, service, limit)
	})
}

// slowQueriesGlobalKey — SAF: anahtar TÜM girdileri taşır (v0.5.187 çapraz
// zehirlenme sınıfı). Alanlar %q ile: "a:b"+"c" ile "a"+"b:c" ayrışır.
// v0.10.2469 — dakika damgası yerine cacheBucket: canlı pencere sabit
// anahtar (ısıtılabilir; page_warm handler'ın kendisini çağırır).
func slowQueriesGlobalKey(bucket, dbSystem, dbName, service string, limit int) string {
	return fmt.Sprintf("slow-queries-global:v2:%s:sys=%q:db=%q:svc=%q:limit=%d",
		bucket, dbSystem, dbName, service, limit)
}
