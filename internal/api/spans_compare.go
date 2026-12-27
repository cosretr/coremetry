package api

// spans_compare.go — explore-ab S4 (docs/frontend/explore-ab-plan.md).
//
//	GET /api/spans/compare?from=&to=&groupBy=k1,k2,k3
//	    &filters=&dsl=&filterGroup=      ortak süzgeç (/api/spans/metric ile aynı)
//	    &aFilters=[…]&bFilters=[…]       taraflar; bFilters yoksa tek nüfus
//	    &clusterRule=1                   cluster adı kuralı (cluster_rule.go)
//	    &rank=count|errors               tek nüfusta listeye seçim; yoksa toplam süre
//
// Yanıt chstore.SpansCompareResult. Boyut sırası ne cevabı ne anahtarı
// değiştirir: `keys` kanonik sıradadır, satırların `key` dizisi ona uyar;
// istemci sütunları ADLA eşler (kural açıkken cluster `cluster.resolved` döner).
//
// Rol kapısı YOK: salt okunur, /api/spans/metric duruşu. Yarım liste dönmez:
// bellek ya da süre sınırı aşılınca iki dilli hata gövdesi (writeSpansCompareErr).
// api.go'ya satır girmez (route_registry.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

const spansComparePath = "/api/spans/compare"

func init() { registerRoutesExtra("spans-compare", (*Server).registerSpansCompareRoutes) }

func (s *Server) registerSpansCompareRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+spansComparePath, s.spansCompare)
}

// spansCompareErrBody — `error` İngilizce, `errorTr` Türkçe; `code` sabittir.
type spansCompareErrBody struct {
	Code    string `json:"code"`
	Error   string `json:"error"`
	ErrorTr string `json:"errorTr"`
}

var (
	errCompareRange = spansCompareErrBody{"range", "A time range (from and to) is required.",
		"Zaman aralığı (from ve to) gerekli."}
	errCompareSides = spansCompareErrBody{"sides", "Side B is given without side A.",
		"A tarafı olmadan B tarafı verildi."}
	errCompareMemory = spansCompareErrBody{"memory",
		"Memory limit exceeded: this breakdown needs more memory than one query may use. No rows are shown because a partial list would be misleading. Shorten the time range, add a filter, or split by fewer fields.",
		"Bellek sınırı aşıldı: bu bölme, tek sorguya ayrılan bellekten fazlasını istiyor. Eksik liste yanıltacağı için satır gösterilmiyor. Zaman aralığını kısaltın, süzgeç ekleyin ya da daha az alana bölün."}
	errCompareTimeout = spansCompareErrBody{"timeout",
		"Timeout exceeded: this breakdown did not finish in time. No rows are shown because a partial list would be misleading. Shorten the time range or add a filter.",
		"Süre sınırı aşıldı: bu bölme zamanında bitmedi. Eksik liste yanıltacağı için satır gösterilmiyor. Zaman aralığını kısaltın ya da süzgeç ekleyin."}
)

func errCompareKeys(n int) spansCompareErrBody {
	return spansCompareErrBody{"keys", fmt.Sprintf("A table can be split by at most %d fields (got %d).", chstore.SpansCompareMaxKeys, n),
		fmt.Sprintf("Tablo en çok %d alana bölünebilir (%d alan istendi).", chstore.SpansCompareMaxKeys, n)}
}

func errCompareFilter(err error) spansCompareErrBody {
	return spansCompareErrBody{"filter", "Invalid filter: " + err.Error(), "Geçersiz süzgeç: " + err.Error()}
}

func writeSpansCompareBody(w http.ResponseWriter, status int, b spansCompareErrBody) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(b)
}

// parseSpansCompare — SAF: sorgu dizesi → okuma. nil gövde = geçerli.
func parseSpansCompare(r *http.Request) (chstore.SpansCompareQuery, *spansCompareErrBody) {
	q := r.URL.Query()
	out := chstore.SpansCompareQuery{
		Keys: chstore.SpansCompareKeys(splitNonEmpty(q.Get("groupBy"), ',')),
		From: parseTime(q.Get("from")), To: parseTime(q.Get("to")),
		Rank: q.Get("rank"),
	}
	fail := func(b spansCompareErrBody) (chstore.SpansCompareQuery, *spansCompareErrBody) { return out, &b }
	if out.From.IsZero() || !out.To.After(out.From) {
		return fail(errCompareRange)
	}
	if out.Rank != "" && out.Rank != chstore.SpansRankCount && out.Rank != chstore.SpansRankErrors {
		return fail(errCompareFilter(fmt.Errorf("unknown rank %q", out.Rank)))
	}
	if len(out.Keys) > chstore.SpansCompareMaxKeys {
		return fail(errCompareKeys(len(out.Keys)))
	}
	var err error
	if out.Filters, err = parseFiltersAndDSL(q.Get("filters"), q.Get("dsl")); err != nil {
		return fail(errCompareFilter(err))
	}
	if out.FilterRoot, err = parseFilterGroup(q.Get("filterGroup")); err != nil {
		return fail(errCompareFilter(err))
	}
	if out.A, err = parseFilters(q.Get("aFilters")); err != nil {
		return fail(errCompareFilter(err))
	}
	if out.B, err = parseFilters(q.Get("bFilters")); err != nil {
		return fail(errCompareFilter(err))
	}
	if len(out.B) > 0 && len(out.A) == 0 {
		return fail(errCompareSides)
	}
	return out, nil
}

// spansCompareKey — SAF: önbellek anahtarı. Bütün girdiler özete girer
// (v0.5.187): pencere, boyutlar, ortak süzgeç, grup, iki taraf ve ağırlık durumu
// (kip değişince sayılar değişir). Boyutların ve AND'lenen süzgeçlerin SIRASI
// girmez; A ile B yer değiştirince anahtar değişir. Bilinen cluster adlarının
// payını serveCached ekler (clusterRuleKeyTag).
func spansCompareKey(q chstore.SpansCompareQuery, weight chstore.SpansCompareWeight, now time.Time) string {
	h := fnv.New64a()
	write := func(parts ...string) {
		for _, p := range parts {
			_, _ = fmt.Fprintf(h, "%d:%s", len(p), p)
		}
	}
	filters := func(name string, fs []chstore.FilterExpr) {
		set := make([]string, 0, len(fs))
		for _, f := range fs {
			b, _ := json.Marshal(f)
			set = append(set, string(b))
		}
		sort.Strings(set)
		write(append([]string{name, fmt.Sprint(len(set))}, set...)...)
	}
	keys := chstore.SpansCompareKeys(q.Keys)
	write(append([]string{"keys", fmt.Sprint(len(keys))}, keys...)...)
	filters("filters", q.Filters)
	filters("a", q.A)
	filters("b", q.B)
	group, _ := json.Marshal(q.FilterRoot)
	since := ""
	if weight.Since != nil {
		since = weight.Since.Format(time.RFC3339Nano)
	}
	write("before", fmt.Sprint(q.Before), "rank", q.Rank, "group", string(group), "weight", weight.Mode, fmt.Sprint(weight.Applied), fmt.Sprint(weight.Rules), since)
	return fmt.Sprintf("spans-compare:v1:w=%s:h=%x", cacheBucketAt(q.From, q.To, now), h.Sum64())
}

func (s *Server) spansCompare(w http.ResponseWriter, r *http.Request) {
	q, bad := parseSpansCompare(r)
	if bad != nil {
		writeSpansCompareBody(w, http.StatusBadRequest, *bad)
		return
	}
	key := spansCompareKey(q, s.store.SpansCompareWeightInfo(q.From), time.Now())
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		return s.store.QuerySpansCompare(ctx, q)
	})
}

// writeSpansCompareErr — serveCached hata kancası: yalnız bu uçta ve
// /api/spans/contribution'da (metni kendi dosyasında). Hata METNE
// göre sınıflanır, çünkü zaman aşımı kısa süre olumsuz önbellekten yalnız
// metniyle döner (cache_dsf.go negCachedErr). true = yanıt yazıldı.
func writeSpansCompareErr(w http.ResponseWriter, r *http.Request, err error) bool {
	memory, timeout := errCompareMemory, errCompareTimeout
	switch r.URL.Path {
	case spansComparePath:
	case spansContributionPath:
		memory, timeout = errContributionMemory, errContributionTimeout
	default:
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, chstore.ErrSpansCompareInput) {
		writeSpansCompareBody(w, http.StatusBadRequest, errCompareFilter(err))
		return true
	}
	var status int
	var body spansCompareErrBody
	switch m := err.Error(); {
	case strings.Contains(m, "code: 241") || strings.Contains(m, "MEMORY_LIMIT_EXCEEDED"):
		status, body = http.StatusRequestEntityTooLarge, memory
	case isTimeoutClass(err) || strings.Contains(m, "code: 159"):
		status, body = http.StatusGatewayTimeout, timeout
	default:
		return false
	}
	log.Printf("[api] error%s: %v%s", reqTagSuffix(w), err, chResourceQuerySuffix(w, err))
	writeSpansCompareBody(w, status, body)
	return true
}
