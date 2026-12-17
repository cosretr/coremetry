package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// ctxES — sahte ES: her isteğin yolunu, `_search` gövdelerini saklar.
type ctxES struct {
	mu     sync.Mutex
	paths  []string
	bodies []string
}

func (st *ctxES) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	st.mu.Lock()
	defer st.mu.Unlock()
	st.paths = append(st.paths, r.Method+" "+r.URL.Path)
	switch {
	case r.URL.Path == "/":
		_, _ = w.Write([]byte(`{"name":"n1","cluster_name":"c","version":{"number":"8.15.0"}}`))
	case strings.HasSuffix(r.URL.Path, "/_search"):
		b, _ := io.ReadAll(r.Body)
		st.bodies = append(st.bodies, string(b))
		_, _ = w.Write([]byte(`{"hits":{"hits":[]}}`))
	default:
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"type":"not_found","reason":"stub"},"status":404}`))
	}
}

func (st *ctxES) searches() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for _, p := range st.paths {
		if strings.HasSuffix(p, "/_search") {
			out = append(out, p)
		}
	}
	return out
}

// tsRange — gövdedeki zaman aralığı (gte, lte); timestamp alan adından bağımsız.
func tsRange(t *testing.T, body string) (string, string) {
	t.Helper()
	var q struct {
		Query struct {
			Bool struct {
				Filter []map[string]any `json:"filter"`
			} `json:"bool"`
		} `json:"query"`
	}
	if err := json.Unmarshal([]byte(body), &q); err != nil {
		t.Fatalf("gövde: %v\n%s", err, body)
	}
	for _, f := range q.Query.Bool.Filter {
		rngs, _ := f["range"].(map[string]any)
		for _, v := range rngs {
			rng, _ := v.(map[string]any)
			gte, _ := rng["gte"].(string)
			lte, _ := rng["lte"].(string)
			if gte != "" && lte != "" {
				return gte, lte
			}
		}
	}
	t.Fatalf("zaman aralığı yok: %s", body)
	return "", ""
}

// Log Search v2 S2 — satırın "Çevre loglar" tıkı TEK /api/logs/context isteği;
// ES yolunda bu tam İKİ `_search` (öncesi / sonrası, ±30 dk) demek, PIT ya da
// başka işlem yok. Aynı tık TTL içinde tekrarlanırsa ES'e istek gitmez.
func TestGetLogsContext_ESOneClickTwoSearches(t *testing.T) {
	st := &ctxES{}
	srv := httptest.NewServer(http.HandlerFunc(st.handler))
	t.Cleanup(srv.Close)
	es, err := logstore.NewES(logstore.ESConfig{Addresses: []string{srv.URL}, Index: "app-*"})
	if err != nil {
		t.Fatalf("NewES: %v", err)
	}
	s := &Server{logs: es, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}

	pivot := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	url := "/api/logs/context?ts=" + strconv.FormatInt(pivot.UnixNano(), 10) + "&service=orders-api&n=5"
	w := httptest.NewRecorder()
	s.getLogsContext(w, httptest.NewRequest("GET", url, nil))
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	got := st.searches()
	if len(got) != 2 {
		t.Fatalf("tık başına 2 `_search` beklenir, %d: %v", len(got), st.paths)
	}
	for _, p := range st.paths {
		if strings.Contains(p, "_pit") {
			t.Fatalf("context PIT açmamalı: %v", st.paths)
		}
	}
	want := map[[2]string]bool{
		{pivot.Add(-30 * time.Minute).Format(time.RFC3339Nano), pivot.Format(time.RFC3339Nano)}: false,
		{pivot.Format(time.RFC3339Nano), pivot.Add(30 * time.Minute).Format(time.RFC3339Nano)}:  false,
	}
	st.mu.Lock()
	bodies := append([]string(nil), st.bodies...)
	st.mu.Unlock()
	for _, b := range bodies {
		gte, lte := tsRange(t, b)
		k := [2]string{gte, lte}
		if _, ok := want[k]; !ok {
			t.Fatalf("beklenmeyen aralık %s … %s", gte, lte)
		}
		want[k] = true
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("yarı eksik: %s … %s", k[0], k[1])
		}
	}

	// Aynı tık sunucu önbelleği (15 sn) içinde: ES'e yeni `_search` yok.
	w2 := httptest.NewRecorder()
	s.getLogsContext(w2, httptest.NewRequest("GET", url, nil))
	if w2.Code != 200 {
		t.Fatalf("ikinci status %d", w2.Code)
	}
	if n := len(st.searches()); n != 2 {
		t.Fatalf("önbellek isabetinde ES'e gidilmemeli, toplam %d", n)
	}
}
