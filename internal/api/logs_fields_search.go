package api

// logs_fields_search.go — Loglar alan araması (2026-12-31, Discover düzeni
// 10. madde).
//
//	GET /api/logs/fields/search?q=
//
// /api/logs/fields ilk 500 yolu döner; kalanı aransa da çıkmıyordu. Bu uç
// KIRPILMAMIŞ listede arar ve en çok logstore.FieldSearchMax yol döner.
// İstemci yalnız liste kesilmişse ve arama kutusuna yazılınca sorar.
//
// ES maliyeti: belge aranmaz. Depo eşlemeyi bellekte tutar
// (es_field_catalog.go); elde yoksa TEK eşleme isteği. Bu yüzden listeyi
// büyütmek (binlerce satır her açılışta) yerine ayrı uç.
//
// Rol kapısı YOK: alan listesiyle aynı salt okunur bilgi, viewer da arar.
// Hata sebebi /api/logs/fields ile aynı biçimde gövdede döner, saklanmaz.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

func init() { registerRoutesExtra("logs-fields-search", (*Server).registerLogsFieldsSearchRoutes) }

func (s *Server) registerLogsFieldsSearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/logs/fields/search", s.getLogsFieldsSearch)
}

const (
	logsFieldsSearchMaxQ   = 128
	logsFieldsErrorMaxText = 300
)

// logsFieldsError — alan listesinin neden okunamadığı. Kind: unauthorized |
// timeout | unreachable | error (sourcestate sözlüğü).
type logsFieldsError struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func logsFieldsErrorOf(err error) logsFieldsError {
	kind := "error"
	switch st := sourcestate.Classify(err); st {
	case sourcestate.Unauthorized, sourcestate.Timeout, sourcestate.Unreachable:
		kind = string(st)
	}
	msg := []rune(err.Error())
	if len(msg) > logsFieldsErrorMaxText {
		msg = append(msg[:logsFieldsErrorMaxText], '…')
	}
	return logsFieldsError{Kind: kind, Message: string(msg)}
}

// logsFieldsSearchQ — SAF: arama metni; harf ve boşluk farkı ayrı önbellek
// girdisi açmaz, uzunluk sınırlı.
func logsFieldsSearchQ(raw string) string {
	q := []rune(strings.ToLower(strings.TrimSpace(raw)))
	if len(q) > logsFieldsSearchMaxQ {
		q = q[:logsFieldsSearchMaxQ]
	}
	return string(q)
}

func (s *Server) getLogsFieldsSearch(w http.ResponseWriter, r *http.Request) {
	q := logsFieldsSearchQ(r.URL.Query().Get("q"))
	if q == "" {
		writeJSONError(w, http.StatusBadRequest, "q parametresi zorunlu")
		return
	}
	s.serveCached(w, r, fmt.Sprintf("logs-fields-search:q=%q", q), 60*time.Second, func(ctx context.Context) (any, error) {
		fs, ok := logstore.Unwrap(s.logs).(logstore.FieldSearcher)
		if !ok {
			return logstore.FieldSearchResult{Fields: []string{}, Types: map[string]string{}}, nil
		}
		res, err := fs.SearchFields(ctx, q, logstore.FieldSearchMax)
		if err != nil {
			if sourcestate.IsCancelled(err) {
				return nil, err
			}
			log.Printf("[logs] field search failed (backend=%s): %v", s.logs.Backend(), err)
			return uncacheable(map[string]any{
				"fields": []string{}, "matched": 0, "types": map[string]string{}, "error": logsFieldsErrorOf(err),
			}), nil
		}
		return res, nil
	})
}
