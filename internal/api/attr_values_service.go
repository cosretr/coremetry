package api

// attr_values_service.go — GET /api/attribute-values?service=X: değerler yalnız
// o servisten (chstore/attr_values_service.go). service yoksa bugünkü yol
// (getAttributeValues) aynen.
//
// Redis'teki filo geneli değer listesi (acache) burada okunmaz: servis
// bilmez. Yerine cevap servis başına önbelleğe girer; arama metni yokken
// 5 dakika, çünkü bir servisin değer kümesi dakikalar içinde değişmez.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const (
	attrValuesServiceTTL       = 5 * time.Minute
	attrValuesServiceSearchTTL = time.Minute
)

func (s *Server) attributeValues(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	service := strings.TrimSpace(q.Get("service"))
	if service == "" {
		s.getAttributeValues(w, r)
		return
	}
	key := strings.TrimSpace(q.Get("key"))
	if key == "" {
		http.Error(w, "key required", http.StatusBadRequest)
		return
	}
	if !isSafeAttrKey(strings.TrimPrefix(strings.TrimPrefix(key, "resource."), "span.")) {
		http.Error(w, "invalid key", http.StatusBadRequest)
		return
	}
	limit := min(parseInt(q.Get("limit"), 200), 1000)
	win := chstore.AttrWindow{
		From: parseTime(q.Get("from")), To: parseTime(q.Get("to")), Since: parseDuration(q.Get("since"), time.Hour),
	}
	pattern := strings.TrimSpace(q.Get("q"))
	like, ttl := "", attrValuesServiceTTL
	if pattern != "" {
		like, ttl = attrValuesLike(pattern), attrValuesServiceSearchTTL
	}
	s.serveCached(w, r, serviceAttrValuesKey(service, key, win, limit, pattern), ttl, func(ctx context.Context) (any, error) {
		return s.store.ServiceAttrValues(ctx, service, key, like, win, limit)
	})
}

// attrValuesLike — SAF: `*` / `?` joker, joker yoksa içinde geçen.
func attrValuesLike(pattern string) string {
	like := strings.NewReplacer(`*`, `%`, `?`, `_`).Replace(pattern)
	if !strings.ContainsAny(pattern, "*?") {
		like = "%" + like + "%"
	}
	return like
}

// serviceAttrValuesKey — SAF: cevabı değiştiren her girdi, tırnaklı (servis ve
// arama metni ayırıcı taşıyabilir). Mutlak pencere attrValuesKey ile aynı ızgarada.
func serviceAttrValuesKey(service, key string, win chstore.AttrWindow, limit int, pattern string) string {
	return fmt.Sprintf("svc=%q:", service) + attrValuesKey(fmt.Sprintf("%q", key), win.Since.String(), win.From, win.To, limit, fmt.Sprintf("%q", pattern)) + clusterRuleKeyTag(key)
}
