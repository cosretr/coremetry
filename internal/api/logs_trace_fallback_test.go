package api

// logs_trace_fallback_test.go — karar 11 (docs/logs/log-search-v2-audit.md §4,
// Soru 11; operatör 2026-12-16): örneklenmiş trace + GÖRELİ aralık + traceId
// süzgeci ES'e ZAMAN SÜZGEÇSİZ arama gönderiyordu (tüm saklama süresi).
//
// SÖZLEŞME:
//  1. traceId seçili, istemci from/to göndermemiş (göreli aralık) ve trace'in
//     kendi penceresi çözülemiyorsa (CH'de yok: örneklenmiş / saklama dışı),
//     istemcinin göreli aralığı (fallbackFrom/fallbackTo) uygulanır — liste,
//     histogram ve alan istatistiği aynı kuralla.
//  2. Trace'in kendi penceresi biliniyorsa O kazanır (v0.10.690; göreli aralığa
//     genişletilmez, kırpılmaz) — eski trace'ler kaybolmaz (v0.5.223).
//  3. İstemcinin gönderdiği pencere (mutlak aralık / derin bağlantı) asla ezilmez.
//
// ES yolu httptest ile kanıtlanır: sahte ES'e giden HER _search gövdesi
// zaman damgası alanında range taşımalı. Adlar sentetik.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cilcenk/coremetry/internal/logstore"
)

// esBodyRecorder — sahte ES: her _search gövdesini saklar, boş sonuç döner.
type esBodyRecorder struct {
	mu     sync.Mutex
	bodies []string
}

func (c *esBodyRecorder) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Elastic-Product", "Elasticsearch")
	w.Header().Set("Content-Type", "application/json")
	p := r.URL.Path
	switch {
	case p == "/":
		_, _ = io.WriteString(w, `{"name":"n1","cluster_name":"logs-a","version":{"number":"8.13.0"},"tagline":"You Know, for Search"}`)
	case strings.HasSuffix(p, "/_search"):
		raw, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.bodies = append(c.bodies, string(raw))
		c.mu.Unlock()
		_, _ = io.WriteString(w, `{"took":1,"timed_out":false,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]},"aggregations":{}}`)
	case strings.HasPrefix(p, "/_cat/"):
		_, _ = io.WriteString(w, `[]`)
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

func (c *esBodyRecorder) searches() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.bodies...)
}

func traceFallbackTestServer(t *testing.T) (*Server, *esBodyRecorder) {
	t.Helper()
	rec := &esBodyRecorder{}
	srv := httptest.NewServer(http.HandlerFunc(rec.handler))
	t.Cleanup(srv.Close)
	es, err := logstore.NewES(logstore.ESConfig{Addresses: []string{srv.URL}, Fields: logstore.ESFieldMap{Body: "message", Timestamp: "@timestamp"}})
	if err != nil {
		t.Fatalf("NewES: %v", err)
	}
	// store nil = trace CH'de bulunamadı (örneklenmiş trace) yolu.
	return &Server{logs: es, cache: &fakeCache{}, l1: newL1Cache(8), stats: newCacheStats()}, rec
}

// esRange — _search gövdesindeki @timestamp aralığı (yoksa ok=false).
func esRange(t *testing.T, body string) (gte, lte string, ok bool) {
	t.Helper()
	var q struct {
		Query struct {
			Bool struct {
				Filter []map[string]json.RawMessage `json:"filter"`
			} `json:"bool"`
		} `json:"query"`
	}
	if err := json.Unmarshal([]byte(body), &q); err != nil {
		t.Fatalf("ES gövdesi çözülemedi: %v — %s", err, body)
	}
	for _, c := range q.Query.Bool.Filter {
		raw, has := c["range"]
		if !has {
			continue
		}
		var rng map[string]struct {
			Gte string `json:"gte"`
			Lte string `json:"lte"`
		}
		if json.Unmarshal(raw, &rng) == nil {
			if v, has := rng["@timestamp"]; has {
				return v.Gte, v.Lte, true
			}
		}
	}
	return "", "", false
}

// SAF seam: etkin pencere kuralı (sözleşme 1-3).
func TestTraceLogsWindowResolve(t *testing.T) {
	lo, hi := time.Unix(1_700_000_000, 0), time.Unix(1_700_000_600, 0)
	rel := logsWindow{From: lo.Add(-time.Hour), To: lo.Add(-30 * time.Minute)}
	var zero time.Time
	tr := logstore.Filter{TraceID: "t"}
	cases := []struct {
		name             string
		f                logstore.Filter
		found            bool
		fb               logsWindow
		wantFrom, wantTo time.Time
		wantSrc          string
	}{
		{"trace CH'de yok + göreli aralık → göreli aralık", tr, false, rel, rel.From, rel.To, traceWinRange},
		{"trace bulundu → kendi penceresi, göreli aralığa genişletilmez", tr, true, rel, lo, hi, traceWinTrace},
		{"trace bulundu, aralık yok → kendi penceresi", tr, true, logsWindow{}, lo, hi, traceWinTrace},
		{"trace yok + aralık yok → değişmez", tr, false, logsWindow{}, zero, zero, ""},
		{"istemci penceresi ezilmez", logstore.Filter{TraceID: "t", From: lo, To: hi}, false, rel, lo, hi, ""},
		{"tek sınırlı istemci penceresi ezilmez", logstore.Filter{TraceID: "t", From: lo}, false, rel, lo, zero, ""},
		{"traceId yok → dokunulmaz", logstore.Filter{}, false, rel, zero, zero, ""},
		{"ters göreli aralık uygulanmaz", tr, false, logsWindow{From: rel.To, To: rel.From}, zero, zero, ""},
		{"yarım göreli aralık uygulanmaz", tr, false, logsWindow{From: rel.From}, zero, zero, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, src := traceLogsWindowResolve(c.f, lo, hi, c.found, c.fb)
			if !got.From.Equal(c.wantFrom) || !got.To.Equal(c.wantTo) || src != c.wantSrc {
				t.Fatalf("got [%v, %v] %q, want [%v, %v] %q", got.From, got.To, src, c.wantFrom, c.wantTo, c.wantSrc)
			}
		})
	}
}

// Parametre + önbellek anahtarı: yalnız traceId seçili ve istemci penceresi
// boşken okunur; anahtar iki farklı göreli aralığı ayırır (v0.5.187 sınıfı);
// canlı uçtaki aralık ucun TTL'ine oturtulur (from/to ile aynı kural).
func TestLogsTraceFallbackParam(t *testing.T) {
	ns := func(tm time.Time) string { return strconv.FormatInt(tm.UnixNano(), 10) }
	lo := time.Date(2026, 10, 17, 11, 0, 0, 0, time.UTC)
	hi := lo.Add(30 * time.Minute)
	q := url.Values{"fallbackFrom": {ns(lo)}, "fallbackTo": {ns(hi)}}
	tr := logstore.Filter{TraceID: "t"}

	w, key := logsTraceFallbackParam(tr, q, 15*time.Second)
	if !w.From.Equal(lo) || !w.To.Equal(hi) || key == "" {
		t.Fatalf("geçmiş aralık aynen okunmalı: %+v %q", w, key)
	}
	q2 := url.Values{"fallbackFrom": {ns(lo.Add(-time.Hour))}, "fallbackTo": {ns(hi)}}
	if _, key2 := logsTraceFallbackParam(tr, q2, 15*time.Second); key2 == key {
		t.Fatalf("farklı göreli aralık aynı anahtarı almamalı: %q", key)
	}
	for _, f := range []logstore.Filter{{}, {TraceID: "t", From: lo, To: hi}} {
		if w, key := logsTraceFallbackParam(f, q, 15*time.Second); !w.From.IsZero() || key != "" {
			t.Errorf("okunmamalı (%+v): %+v %q", f, w, key)
		}
	}
	if w, key := logsTraceFallbackParam(tr, url.Values{}, 15*time.Second); !w.From.IsZero() || key != "" {
		t.Errorf("parametresiz istek anahtarı değiştirmemeli: %+v %q", w, key)
	}
	now := time.Now()
	live := url.Values{"fallbackFrom": {ns(now.Add(-time.Hour))}, "fallbackTo": {ns(now)}}
	w, _ = logsTraceFallbackParam(tr, live, 15*time.Second)
	if w.To.After(now) || now.Sub(w.To) > 15*time.Second || w.To.Sub(w.From) != time.Hour {
		t.Fatalf("canlı uç TTL'e oturmalı, süre korunmalı: %+v", w)
	}
}

// Göreli aralık (geçmişte sabit, TTL oturtması devreye girmez) + traceId,
// pencere yok, trace CH'de yok → üç ucun ES araması da göreli aralıkla sınırlı.
func TestTraceLogsSampledTraceBoundToRelativeRange(t *testing.T) {
	lo := time.Date(2026, 10, 17, 11, 0, 0, 0, time.UTC)
	hi := lo.Add(30 * time.Minute)
	fb := url.Values{
		"traceId":      {"4bf92f3577b34da6a3ce929d0e0e4736"},
		"fallbackFrom": {strconv.FormatInt(lo.UnixNano(), 10)},
		"fallbackTo":   {strconv.FormatInt(hi.UnixNano(), 10)},
	}
	wantGte, wantLte := lo.Format(time.RFC3339Nano), hi.Format(time.RFC3339Nano)
	cases := []struct {
		name string
		call func(s *Server, w http.ResponseWriter)
	}{
		{"timeseries", func(s *Server, w http.ResponseWriter) {
			s.getLogsTimeseries(w, httptest.NewRequest("GET", "/api/logs/timeseries?groupBy=severity&"+fb.Encode(), nil))
		}},
		{"fieldstats", func(s *Server, w http.ResponseWriter) {
			s.getLogsFieldStats(w, httptest.NewRequest("GET", "/api/logs/fieldstats?field=service_name&"+fb.Encode(), nil))
		}},
		{"search", func(s *Server, w http.ResponseWriter) {
			s.getLogs(w, httptest.NewRequest("GET", "/api/logs/search?limit=100&"+fb.Encode(), nil))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, rec := traceFallbackTestServer(t)
			w := httptest.NewRecorder()
			c.call(s, w)
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			bodies := rec.searches()
			if len(bodies) == 0 {
				t.Fatal("ES'e _search gitmedi")
			}
			for _, b := range bodies {
				gte, lte, ok := esRange(t, b)
				if !ok {
					t.Fatalf("ES araması zaman süzgeçsiz gitti (tüm saklama süresi): %s", b)
				}
				if gte != wantGte || lte != wantLte {
					t.Errorf("range = [%s, %s], want göreli aralık [%s, %s]", gte, lte, wantGte, wantLte)
				}
			}
		})
	}
}
