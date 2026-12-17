package api

// logs_severity_unapplied_test.go — Log Search v2 audit §5 yan bulgu,
// operatör kararı 9 (2026-12-16). ES yolunun tel sözleşmesi: sayısal seviye
// alanı (fields.severityNo) boşken /logs'un liste isteği seviye tabanıyla
// gelirse ES'e seviye yan tümcesi GİTMEZ ve yanıt
// `unappliedFilters:["severity"]` der (LogsNotices bu listeyi okuyup rozet
// çizer — FE regresyonu Logs.scopeDefault.test.tsx). Yerel yığında ES yok:
// sahte ES httptest ile, gerçek ESStore + gerçek POST /api/logs/search
// işleyicisi. Servis adları SENTETİK.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cilcenk/coremetry/internal/logstore"
)

type sevUnappliedES struct {
	mu       sync.Mutex
	searches []string
}

func (st *sevUnappliedES) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.URL.Path == "/":
		_, _ = w.Write([]byte(`{"name":"n1","cluster_name":"c","version":{"number":"8.13.0"}}`))
	case strings.HasPrefix(r.URL.Path, "/_cat/indices"):
		_, _ = w.Write([]byte(`[]`))
	case strings.HasSuffix(r.URL.Path, "/_pit") && r.Method == http.MethodPost:
		_, _ = w.Write([]byte(`{"id":"pit-1"}`))
	case r.URL.Path == "/_pit" && r.Method == http.MethodDelete:
		_, _ = w.Write([]byte(`{"succeeded":true,"num_freed":1}`))
	case strings.HasSuffix(r.URL.Path, "/_search"):
		st.mu.Lock()
		st.searches = append(st.searches, string(body))
		st.mu.Unlock()
		_, _ = w.Write([]byte(`{"took":1,"timed_out":false,"_shards":{"total":1,"successful":1,"failed":0},"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`))
	default:
		_, _ = w.Write([]byte(`{}`))
	}
}

func TestLogsSearchES_SeverityUnappliedOnWire(t *testing.T) {
	const reqBody = `{"severity":17,"service":"orders-api","from":"1759489200000000000","to":"1759492800000000000","limit":500,"paging":true,"skipTotal":true}`
	for _, c := range []struct {
		name          string
		fields        logstore.ESFieldMap
		wantUnapplied bool
	}{
		{"severityNo boş (varsayılan) → yan tümce yok, unappliedFilters:[severity]", logstore.ESFieldMap{}, true},
		{"severityNo dolu → range gte 17 gider, liste yok", logstore.ESFieldMap{SeverityNo: "severity_number"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := &sevUnappliedES{}
			srv := httptest.NewServer(http.HandlerFunc(st.handler))
			t.Cleanup(srv.Close)
			es, err := logstore.NewES(logstore.ESConfig{Addresses: []string{srv.URL}, Index: "app-*", Fields: c.fields})
			if err != nil {
				t.Fatalf("NewES: %v", err)
			}
			s := &Server{logs: es, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}
			w := httptest.NewRecorder()
			s.postLogsSearch(w, httptest.NewRequest("POST", "/api/logs/search", strings.NewReader(reqBody)))
			if w.Code != 200 {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			var out struct {
				UnappliedFilters []string `json:"unappliedFilters"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatalf("yanıt JSON değil: %v — %s", err, w.Body.String())
			}
			st.mu.Lock()
			searches := append([]string(nil), st.searches...)
			st.mu.Unlock()
			if len(searches) != 1 {
				t.Fatalf("liste tek _search atmalı, %d: %v", len(searches), searches)
			}
			hasRange := strings.Contains(searches[0], `"severity_number":{"gte":17}`)
			if c.wantUnapplied {
				if len(out.UnappliedFilters) != 1 || out.UnappliedFilters[0] != logstore.FilterSeverity {
					t.Fatalf("unappliedFilters = %v, want [severity] — yanıt: %s", out.UnappliedFilters, w.Body.String())
				}
				if hasRange || strings.Contains(searches[0], `"gte":17`) {
					t.Fatalf("seviye uygulanmadığı söylenirken ES gövdesinde seviye yan tümcesi var: %s", searches[0])
				}
				return
			}
			if len(out.UnappliedFilters) != 0 {
				t.Fatalf("seviye uygulandı, liste boş olmalı: %v", out.UnappliedFilters)
			}
			if !hasRange {
				t.Fatalf("severityNo dolu: range gte 17 gitmeli: %s", searches[0])
			}
		})
	}
}
