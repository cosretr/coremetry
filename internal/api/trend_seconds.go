package api

// trend_seconds.go — kısa pencerenin 1 saniyelik çağrı ve hata serisi. Kavram,
// sınırlar ve SQL: internal/chstore/trend_seconds.go.
//
//	GET /api/trend/seconds?kind=service|endpoint|db&from=&to=
//	    service : service, env, entry=1
//	    endpoint: service, path, env, method, rpc=1
//	    db      : system, instance, dbName
//
// Ek okuma: sayfanın kendi grafik uçları değişmez, onlar 10 sn'yi verir; bu
// cevap gelirse ve doluysa istek ve hata çizgisi bundan çizilir. Rol kapısı
// yok (detay uçlarıyla aynı, viewer görür).

import (
	"context"
	"fmt"
	"hash/fnv"
	"net/http"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() {
	registerRoutesExtra("trend-seconds", (*Server).registerTrendSecondsRoutes)
}

func (s *Server) registerTrendSecondsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/trend/seconds", s.getTrendSeconds)
}

// trendSecondsKey — SAF: anahtar TÜM girdileri taşır (v0.5.187); pencere 10
// sn'ye yuvarlanır (dakika kovası 10 dk'lık pencerede sonu bir dakika bayatlatırdı).
func trendSecondsKey(q chstore.SecondTrendQuery) string {
	h := fnv.New64a()
	for _, p := range []string{q.Kind, q.Service, q.Env, fmt.Sprint(q.EntryOnly), q.Path, fmt.Sprint(q.RPC), q.Method, q.System, q.Instance, q.DBName} {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return fmt.Sprintf("trend-seconds:v1:%x:%d-%d", h.Sum64(), q.From.Unix()/10, q.To.Unix()/10)
}

func (s *Server) getTrendSeconds(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	from, to := parseFromTo(r, 5*time.Minute)
	q := chstore.SecondTrendQuery{Kind: v.Get("kind"), From: from, To: to,
		Service: v.Get("service"), Env: v.Get("env"), EntryOnly: v.Get("entry") == "1",
		Path: v.Get("path"), RPC: v.Get("rpc") == "1", Method: v.Get("method"),
		System: v.Get("system"), Instance: v.Get("instance"), DBName: v.Get("dbName")}
	ok := false
	switch q.Kind {
	case "service":
		ok = q.Service != ""
	case "endpoint":
		ok = q.Service != "" && q.Path != ""
	case "db":
		ok = q.System != ""
	}
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "kind and its identity fields required")
		return
	}
	s.serveCached(w, r, trendSecondsKey(q), 10*time.Second, func(ctx context.Context) (any, error) {
		return s.store.GetSecondTrend(ctx, q)
	})
}
