package api

// operation_names.go — operatör 2026-12-18 (/traces: "operasyon seçince bazen
// boş geliyor, `name = …` çipi çalışıyor"). getOperationNames api.go'dan
// buraya taşındı (api.go büyümez, /api-route) ve isteğe bağlı pencere aldı.
//
//   GET /api/operation-names?service=&q=&limit=&offset=&from=&to=
//
// from/to (unix ns) İKİSİ de geçerliyse (to > from) liste seçili pencerede
// koşmuş operasyonlarla sınırlanır: /traces'in öteki değer seçicileri
// (attribute-values) zaten pencereliydi, Operation kutusu ise tüm saklama
// süresini listeliyordu — 48 saat önce koşmuş bir operasyonu seçmek "son 3
// saat"te boş liste veriyordu. Pencereliyken Redis autocomplete hızlı yolu
// ATLANIR (o önbellekte pencere yok). Pencere yoksa davranış birebir eskisi:
// paylaşılan OperationPicker ve arama paleti penceresiz çağırıyor.
//
// Rol kapısı YOK — salt-okunur seçici (viewer görmeli). serveCached 30s;
// anahtar TÜM girdileri taşır, pencere MV'nin 5 dk kova ızgarasına yuvarlı.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func init() { registerRoutesExtra("operation-names", (*Server).registerOperationNamesRoutes) }

func (s *Server) registerOperationNamesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/operation-names", s.getOperationNames)
}

// operationNamesBucket — operation_summary_5m time_bucket ızgarası; anahtar
// penceresi buna yuvarlanır (MV bundan ince ayrım yapamaz).
const operationNamesBucket = 5 * time.Minute

// operationNamesWindow — SAF: ?from=&to= ikisi de geçerli ve to > from ise
// pencere; değilse (sıfır, sıfır, false) — penceresiz eski davranış.
func operationNamesWindow(fromRaw, toRaw string) (time.Time, time.Time, bool) {
	from, to := parseTime(fromRaw), parseTime(toRaw)
	if from.IsZero() || to.IsZero() || !to.After(from) {
		return time.Time{}, time.Time{}, false
	}
	return from, to, true
}

// operationNamesKey — SAF (operation_names_test.go): penceresiz anahtar eski
// biçimin aynısı; pencereli anahtar 5 dk kovalara yuvarlı from/to taşır.
func operationNamesKey(service, pattern string, limit, offset int, from, to time.Time, windowed bool) string {
	key := fmt.Sprintf("op-names:svc=%s:q=%s:limit=%d:offset=%d", service, pattern, limit, offset)
	if windowed {
		key += fmt.Sprintf(":w=%d_%d",
			from.Truncate(operationNamesBucket).Unix(), to.Truncate(operationNamesBucket).Unix())
	}
	return key
}

// getOperationNames — operations-picker counterpart to getServiceNames
// (v0.5.180). Server-side substring / wildcard search over
// operation_summary_5m so a 10k-operation service stays usable in a
// dropdown. Same wildcard semantics as /api/service-names: bare query =
// substring, `*` and `?` honoured.
func (s *Server) getOperationNames(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	service := strings.TrimSpace(q.Get("service"))
	pattern := strings.TrimSpace(q.Get("q"))
	limit := parseInt(q.Get("limit"), 200)
	if limit > 1000 {
		limit = 1000
	}
	offset := parseInt(q.Get("offset"), 0)
	from, to, windowed := operationNamesWindow(q.Get("from"), q.Get("to"))

	// acache fast path (v0.8.80) — keyed by service, so cross-service search
	// (no service) and deeper paging fall through to the CH path below.
	// Pencereli istek de düşer: önbellekte pencere yok.
	if service != "" && offset == 0 && !windowed {
		if names, total, hit := s.autocomplete.GetOperations(r.Context(), service, pattern, limit); hit {
			w.Header().Set("X-Cache", "HIT-ACACHE")
			writeJSON(w, map[string]any{"names": names, "total": total, "hasMore": len(names) < total})
			return
		}
	}

	key := operationNamesKey(service, pattern, limit, offset, from, to, windowed)
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		names, total, err := s.store.ListOperationNamesInWindow(ctx, service, pattern, from, to, limit, offset)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"names":   names,
			"total":   total,
			"hasMore": offset+len(names) < total,
		}, nil
	})
}
