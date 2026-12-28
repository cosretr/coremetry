package api

// span_red_groups.go — Metrics › Keşif › "Trace'lerden" görünümünün verisi.
//
//	GET /api/metrics/span-red?service=&by=service|operation|route&rank=rate|error_rate|p95&from=&to=&step=&limit=
//
// Bir istek = toplam çizgi + ilk-N değerin istek, hata oranı ve p95 çizgileri;
// ölçü değiştirmek yalnız sıralama değişirse yeniden okur. Kaynak hazır
// özetler (chstore/span_red_groups.go), ham span taranmaz.
//
// Collector'ın span metrics'i ayrı kaynaktır ve sıradan metrik olarak
// /api/metrics/promql'den okunur; burada yalnız Coremetry'nin sakladığı
// trace'lerden hesaplanan sayı var. Trace'ler örnekleniyorsa bu sayılar da
// örneklenmiştir; bunu ekran yazar.

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("span-red-groups", (*Server).registerSpanREDGroupsRoutes) }

func (s *Server) registerSpanREDGroupsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/metrics/span-red", s.getSpanREDGroups)
}

// parseSpanREDQuery — SAF (saat dışında): istek → sorgu.
func parseSpanREDQuery(r *http.Request) (chstore.SpanREDQuery, error) {
	p := r.URL.Query()
	from, to := parseFromTo(r, time.Hour)
	step, _ := strconv.Atoi(p.Get("step"))
	limit, _ := strconv.Atoi(p.Get("limit"))
	if limit <= 0 || limit > chstore.REDGroupsMax {
		limit = chstore.REDGroupsMax
	}
	q := chstore.SpanREDQuery{
		Service: strings.TrimSpace(p.Get("service")), By: p.Get("by"), Rank: p.Get("rank"),
		From: from, To: to, Step: max(step, 0), Limit: limit,
	}
	if q.By == "" {
		q.By = "service"
	}
	if q.Rank == "" {
		q.Rank = "rate"
	}
	if err := q.Validate(); err != nil {
		return q, fmt.Errorf("%w: %s", errBadRequest, err.Error())
	}
	return q, nil
}

// spanREDKey — SAF: TÜM girdiler; en az istek eşiği ayardan geldiği için dahil.
func spanREDKey(q chstore.SpanREDQuery, minCalls int) string {
	return "span-red:v1:" + fnvStr(q.Service, q.By, q.Rank, fmt.Sprint(q.From.UnixNano()), fmt.Sprint(q.To.UnixNano()),
		fmt.Sprint(q.Step), fmt.Sprint(q.Limit), fmt.Sprint(minCalls))
}

func (s *Server) getSpanREDGroups(w http.ResponseWriter, r *http.Request) {
	q, err := parseSpanREDQuery(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	s.serveCached(w, r, spanREDKey(q, chstore.CurrentSpanMetricTopN().MinCalls), 30*time.Second, func(ctx context.Context) (any, error) {
		return s.store.SpanREDGroups(ctx, q)
	})
}
