package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/acache"
	"github.com/cilcenk/coremetry/internal/chstore"
)

// service_name_search.go — v0.10.2685: servis adı araması (seçiciler, ⌘K,
// genel arama, /services). Kural chstore/service_name_match.go'da: alt-dize
// önce, ardından sıralı harf eşleşmesi. getServiceNames api.go'dan taşındı.
//
// Sıralı harf eşleşmesi ClickHouse'a YENİ sorgu açmaz: acache (Redis) ya da
// bellekteki ad kümesi (knownServiceNames, 60 sn) üstünde Go'da yapılır.

// serviceNameFetch — bir kalıbın eşleşmeleri; ok=false = kaynak cevap veremedi.
type serviceNameFetch func(pattern string, limit int) (names []string, total int, ok bool)

const serviceNameFuzzyPool = 1000 // sıralı harf adayları (acache clampLimit tavanı)

// appendFuzzyServiceNames — alt-dize sonuçlarının ARDINA sıralı harf
// eşleşmeleri. Joker / kısa sorguda ve dolu sayfada girdi aynen döner.
func appendFuzzyServiceNames(fetch serviceNameFetch, q string, limit int, names []string, total int) ([]string, int) {
	pattern := chstore.ServiceNameFuzzyPattern(q)
	if pattern == "" || len(names) >= limit {
		return names, total
	}
	cands, _, ok := fetch(pattern, serviceNameFuzzyPool)
	if !ok {
		return names, total
	}
	extra := slices.DeleteFunc(slices.Clone(cands), func(n string) bool { return slices.Contains(names, n) })
	chstore.SortServiceNamesByFuzzy(extra, q)
	total += len(extra)
	return append(slices.Clone(names), extra[:min(len(extra), limit-len(names))]...), total
}

// memServiceNames — bellekteki ad listesi üstünde serviceNameFetch.
func memServiceNames(all []string) serviceNameFetch {
	return func(pattern string, limit int) ([]string, int, bool) {
		var m []string
		for _, n := range all {
			if acache.MatchName(n, pattern) {
				m = append(m, n)
			}
		}
		return m[:min(len(m), limit)], len(m), len(all) > 0
	}
}

// cachedServiceNames — ilk sayfa, ClickHouse'suz. acache sıcak ama eşleşme
// yoksa (Redis yeniden başlamış, servis henüz span göndermemiş) son 1 günün
// ad kümesine bakılır; önceden boş liste kesin cevap sayılıyordu.
func (s *Server) cachedServiceNames(ctx context.Context, q string, limit int) ([]string, int, bool) {
	fetch := func(p string, lim int) ([]string, int, bool) { return s.autocomplete.GetServices(ctx, p, lim) }
	names, total, hit := fetch(q, limit)
	if hit {
		names, total = withServerNames(serverServiceNames(s.serverServicesLive()), q, limit, names, total, func() []string {
			all, _, _ := fetch(q, serviceNameFuzzyPool)
			return all
		})
	}
	if !hit || q == "" {
		return names, total, hit
	}
	if names, total = appendFuzzyServiceNames(fetch, q, limit, names, total); total > 0 {
		return names, total, true
	}
	mem := memServiceNames(s.knownServiceNames(ctx))
	names, total, _ = mem(q, limit)
	names, total = appendFuzzyServiceNames(mem, q, limit, names, total)
	return names, total, true
}

// storedServiceNames — acache soğukken ClickHouse yolu; sıralı harf
// eşleşmeleri yalnız ilk sayfaya eklenir.
func (s *Server) storedServiceNames(ctx context.Context, q string, limit, offset int) ([]string, int, error) {
	names, total, err := s.store.ListServiceNames(ctx, q, limit, offset)
	if err != nil || offset > 0 {
		return names, total, err
	}
	names, total = withServerNames(serverServiceNames(s.serverServicesLive()), q, limit, names, total, func() []string { return s.knownServiceNames(ctx) })
	if chstore.ServiceNameFuzzyPattern(q) == "" {
		return names, total, nil
	}
	names, total = appendFuzzyServiceNames(memServiceNames(s.knownServiceNames(ctx)), q, limit, names, total)
	return names, total, nil
}

// serviceListNameMatch — /services `name=` değeri. Liste trafiğe göre sıralı,
// alt-dize ve harf eşleşmesi orada ayrılamaz; bu yüzden harf eşleşmesine
// yalnız alt-dizeyle uyan HİÇBİR servis yokken geçilir.
func serviceListNameMatch(known []string, q string) string {
	pattern := chstore.ServiceNameFuzzyPattern(q)
	if pattern == "" {
		return q
	}
	mem := memServiceNames(known)
	if _, n, _ := mem(q, 1); n > 0 {
		return q
	}
	if _, n, _ := mem(pattern, 1); n > 0 {
		return pattern
	}
	return q
}

func (s *Server) resolveServiceListName(ctx context.Context, q string) string {
	if chstore.ServiceNameFuzzyPattern(q) == "" {
		return q
	}
	return serviceListNameMatch(append(serverServiceNames(s.serverServicesLive()), s.knownServiceNames(ctx)...), q)
}

// namePage — seçici cevabı. Eşleşme yokken names boş DİZİ olur, null değil:
// null arama kutusunda bütün sayfayı düşürüyordu (2026-12-31).
func namePage(names []string, total, offset int) map[string]any {
	return map[string]any{"names": nonNilSlice(names), "total": total, "hasMore": offset+len(names) < total}
}

// getServiceNames is the lookup endpoint behind every service-name picker
// in the UI. Distinct service names from the MV (cheap — already
// per-service grouped), with wildcard substring search and paging.
//
// Why a dedicated endpoint instead of /api/services?
//
//	/api/services is top-N capped (50 by default) so the dashboard can
//	render in sub-second on 10k-service installs. That cap leaks into
//	any picker that scraped the names from the same response — users
//	couldn't pick a less-busy service. This endpoint exists purely for
//	pickers and never aggregates anything beyond DISTINCT.
//
// Wildcard:
//   - "pay"     → substring match (LIKE '%pay%'), case-insensitive
//   - "pay*"    → prefix match (LIKE 'pay%')
//   - "*pay"    → suffix match (LIKE '%pay')
//   - "*pay*"   → explicit substring (same as plain "pay")
//   - "p?y"     → '?' becomes single-char wildcard (LIKE 'p_y')
//   - "shpbff"  → letters in order, listed after the substring matches (v0.10.2685)
func (s *Server) getServiceNames(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pattern := strings.TrimSpace(q.Get("q"))
	limit := parseInt(q.Get("limit"), 200)
	if limit > 1000 {
		limit = 1000
	}
	offset := parseInt(q.Get("offset"), 0)

	// acache fast path (v0.8.80) — frequency-ranked, served from Redis in
	// microseconds. Only the first page (offset 0) comes from the cache; deeper
	// paging and a cold cache fall through to the CH-backed path below.
	if offset == 0 {
		if names, total, hit := s.cachedServiceNames(r.Context(), pattern, limit); hit {
			w.Header().Set("X-Cache", "HIT-ACACHE")
			writeJSON(w, namePage(names, total, 0))
			return
		}
	}

	key := fmt.Sprintf("svc-names:v2:q=%s:limit=%d:offset=%d", pattern, limit, offset)
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		names, total, err := s.storedServiceNames(ctx, pattern, limit, offset)
		if err != nil {
			return nil, err
		}
		return namePage(names, total, offset), nil
	})
}
