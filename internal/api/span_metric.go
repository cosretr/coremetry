package api

// span_metric.go — FAZ 1 sorgu güvenilirliği (docs/audit/query-reliability.md
// §2): /api/spans/metric api.go'dan buraya taşındı (api.go büyümez; zarf
// alanları eklendi) ve iki aşamalı ilk-N'in kapatma anahtarı buraya geldi.
//
// Neden: eski okuma `ORDER BY gk, bucket LIMIT 50000` ile alfabetik kesip
// ilk-N'i SONRA seçiyordu; en büyük seri yanıttan düşebiliyordu. Yeni yol
// (chstore/spanmetric_topn.go) zaman kovası olmadan ilk-N'i seçilen metriğe
// göre seçer, yalnız onların serisini + doğru "Diğer"i okur. Neden FE'de
// düzeltilmedi: FE eksik veriyi düzeltemez, kesik sonuç zaten yanlıştı.
//
//   GET /api/spans/metric                   (tüm roller)
//   GET /api/settings/span-metric-topn      (tüm roller: yanıt eşiği yazar)
//   PUT /api/settings/span-metric-topn      (admin; audit settings.update)
//
// Ayar system_settings 'span_metric_topn' blob'unda; boot'ta hidre edilir,
// 30 sn'de bir yenilenir (traces_long_wait kablosu). Kapalıyken her span-metric
// okuması bugünkü yolda ve önbellek anahtarı bugünküyle aynı.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/cilcenk/coremetry/internal/auth"
	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("span-metric", (*Server).registerSpanMetricRoutes) }

func (s *Server) registerSpanMetricRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spans/metric", s.spanMetric)
	mux.HandleFunc("GET /api/settings/span-metric-topn", s.getSpanMetricTopN)
	mux.Handle("PUT /api/settings/span-metric-topn",
		auth.RequireRole(auth.RoleAdmin, http.HandlerFunc(s.putSpanMetricTopN)))
}

// LoadSpanMetricTopN — boot hidrasyonu + yenileme tiki. Okuma hatasında canlı
// değer KORUNUR (kapatılmış anahtar geçici hatayla yeniden açılmasın).
func (s *Server) LoadSpanMetricTopN(ctx context.Context) {
	cfg, err := s.store.GetSpanMetricTopNSetting(ctx)
	if err != nil {
		log.Printf("[settings] span_metric_topn okunamadı, canlı değer korunuyor: %v", err)
		return
	}
	chstore.SetSpanMetricTopN(cfg)
}

// maxSplitKeys — bir sorguda birlikte bölünebilen boyut sayısı (explore-ab S1):
// her ek anahtar grup sayısını çarpar, bellek ve düğümler arası trafik büyür.
const maxSplitKeys = 3

// checkSplitKeys — SAF: 3'ten çok anahtar 400. wide = istemci "bu kayıtlı bir
// sorgu" dedi (?wideSplit=1: pano paneli, ya da 3 sınırından önce kaydedilmiş
// Explore görünümü); o sorgu eskisi gibi koşar, sessizce ilk 3'e inmez.
func checkSplitKeys(groupBy []string, wide bool) error {
	if wide || len(groupBy) <= maxSplitKeys {
		return nil
	}
	return fmt.Errorf("%w: a query can be split by at most %d keys (got %d)", errBadRequest, maxSplitKeys, len(groupBy))
}

func (s *Server) spanMetric(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	groupBy := splitNonEmpty(q.Get("groupBy"), ',')
	if err := checkSplitKeys(groupBy, q.Get("wideSplit") == "1"); err != nil {
		writeErr(w, err)
		return
	}
	step, _ := strconv.Atoi(q.Get("step"))
	filters, err := parseFiltersAndDSL(q.Get("filters"), q.Get("dsl"))
	if err != nil {
		http.Error(w, "invalid query DSL: "+err.Error(), http.StatusBadRequest)
		return
	}
	f := chstore.SpanMetricFilter{
		Filters:     filters,
		Aggregation: q.Get("agg"),
		Field:       q.Get("field"),
		GroupBy:     groupBy,
		From:        parseTime(q.Get("from")),
		To:          parseTime(q.Get("to")),
		StepSeconds: step,
		Search:      q.Get("search"), // v0.6.32 — push search down to histogram
		// ?window=1 — bütün aralığın değeri (Y2); anahtar ham sorgu dizesini taşır.
		WindowValues: q.Get("window") == "1",
	}
	// v0.8.x gap-2 (Explore) — grouped AND/OR builder. When the FE sends a
	// filterGroup it supersedes the flat filters= (a flat-AND group is
	// byte-identical; an OR / nested group disqualifies the MV fast-path and
	// falls to the bounded raw-spans GROUP BY). Same precedence getTraces uses.
	// The cache key (r.URL.RawQuery, below) already hashes filterGroup so
	// distinct group shapes don't poison each other.
	root, gerr := parseFilterGroup(q.Get("filterGroup"))
	if gerr != nil {
		writeErr(w, gerr)
		return
	}
	f.FilterRoot = root
	// v0.8.32 (Phase-2 #1) — 30s cache; key = full query string (from/to are
	// frontend-memoised, v0.5.184 class). v0.10.147 — v2: `tail` zarfı.
	// FAZ 1 — anahtar ayarı taşır (SpanMetricTopNKeyTag): kapalıyken soneki boş
	// (anahtar bugünküyle aynı), açıkken eşik dahil; eşik ya da anahtar
	// değişince eski gövde servis edilmez (v0.5.187).
	cfg := chstore.CurrentSpanMetricTopN()
	key := "span-metric:v2:" + cacheRawQuery(r) + chstore.SpanMetricTopNKeyTag(cfg)
	s.serveCached(w, r, key, 30*time.Second, func(ctx context.Context) (any, error) {
		// Wire payload trimmed to spanMetricTopN (Explore TOP_N_MAX); total is
		// the pre-trim count. Ayar açıkken ilk-N seçilen metriğe göre ve Diğer
		// doğru (QuerySpanMetricTopNResult); kapalıyken alan bazlı + tail.
		res, err := s.store.QuerySpanMetricTopNResult(ctx, f, spanMetricTopFor(cfg, q.Get("top")))
		if err != nil {
			return nil, err
		}
		resp := spanMetricResponse{Series: res.Series, RowsCapped: res.Capped}
		if res.Total > len(res.Series) {
			resp.TotalSeries = res.Total
			resp.Tail = res.Tail // v0.10.147 — eski yolda kırpılan kuyruğun ön-toplamı
		}
		resp.topNExactFields = topNExactEnvelope(res)
		return resp, nil
	})
}

// spanMetricTopParam — SAF: ?top= (FAZ 1). Boş/geçersiz → 50 (Explore
// TOP_N_MAX); 1..50'ye kelepçelenir. Dashboard paneli 8 ister: iki aşamalı
// yolda FE yeniden katlamaz. Anahtar ham sorgu dizesini taşıdığı için top
// önbellek anahtarına kendiliğinden girer.
func spanMetricTopParam(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || n > chstore.SpanMetricTopNDefault {
		return chstore.SpanMetricTopNDefault
	}
	return n
}

// spanMetricTopFor — SAF: bu istekte uygulanan ilk-N. Anahtar kapalıyken ?top
// YOK SAYILIR: dashboard paneli top=8 gönderse de eski yol (50 + tail) bayt
// bayt aynı kalır; ?top yalnız iki aşamalı yolun sözleşmesi.
func spanMetricTopFor(cfg chstore.SpanMetricTopNSettings, v string) int {
	if !cfg.Exact {
		return chstore.SpanMetricTopNDefault
	}
	return spanMetricTopParam(v)
}

// spanMetricResponse is the /api/spans/metric envelope. Series is the (possibly
// top-N-trimmed) list; TotalSeries is the pre-trim count, omitted when it equals
// len(Series).
type spanMetricResponse struct {
	Series      []chstore.SpanMetricSeries `json:"series"`
	TotalSeries int                        `json:"totalSeries,omitempty"`
	// Tail (v0.10.147) — top-N dışında kalan serilerin zaman-başı ham
	// sum/count'u; yalnız ESKİ yolda (ayar kapalı) kırpma olduysa.
	Tail []chstore.TailPoint `json:"tail,omitempty"`
	// RowsCapped (v0.9.458, dürüstlük A1) — satır tavanı doldu.
	RowsCapped bool `json:"rowsCapped,omitempty"`
	topNExactFields
}

// topNExactFields — FAZ 1 zarf alanları (tekil uç + dashboard bundle slot'u
// aynı alanları taşır; lib/types.ts SpanMetricResult). Ayar kapalıyken hepsi
// boş → JSON'da yok, zarf bugünküyle aynı.
type topNExactFields struct {
	// Exact — ilk-N seçilen metriğe göre seçildi (iki aşama koştu).
	Exact bool `json:"exact,omitempty"`
	// RankBy — sıralama ölçütü (agg adı).
	RankBy string `json:"rankBy,omitempty"`
	// Others — ilk-N dışındaki HER ŞEYİN aynı agregatla zaman serisi (Diğer
	// toplamı). Yüzdelikte Diğer'in kendi span'lerinin yüzdeliği.
	Others []chstore.SpanMetricPoint `json:"others,omitempty"`
	// OthersGroups — Diğer'e giden grup sayısı.
	OthersGroups int `json:"othersGroups,omitempty"`
	// BelowMinCalls — en az çağrı eşiğini geçemeyip Diğer'e giden grup sayısı.
	BelowMinCalls int `json:"belowMinCalls,omitempty"`
	// MinCalls — uygulanan eşik (0 = sayım ailesi, eşik yok).
	MinCalls int `json:"minCalls,omitempty"`
	// OthersReason — kırpma oldu ama Others boş: neden (değer uydurulmaz).
	OthersReason string `json:"othersReason,omitempty"`
	// OthersWindow — Diğer'in bütün aralıktaki değeri (?window=1).
	OthersWindow *float64 `json:"othersWindow,omitempty"`
}

// topNExactEnvelope — SAF: chstore sonucundan zarf alanları.
func topNExactEnvelope(res chstore.SpanMetricTopN) topNExactFields {
	if !res.Exact {
		return topNExactFields{}
	}
	return topNExactFields{
		Exact: true, RankBy: res.RankBy, Others: res.Others, OthersGroups: res.OthersGroups,
		BelowMinCalls: res.BelowMinCalls, MinCalls: res.MinCalls, OthersReason: res.OthersReason,
		OthersWindow: res.OthersWindow,
	}
}

type spanMetricTopNPayload struct {
	Exact           bool `json:"exact"`
	MinCalls        int  `json:"minCalls"`
	DefaultMinCalls int  `json:"defaultMinCalls"`
	MaxMinCalls     int  `json:"maxMinCalls"`
}

func spanMetricTopNResp(cfg chstore.SpanMetricTopNSettings) spanMetricTopNPayload {
	return spanMetricTopNPayload{
		Exact: cfg.Exact, MinCalls: cfg.MinCalls,
		DefaultMinCalls: chstore.DefaultTopNMinCalls, MaxMinCalls: chstore.TopNMinCallsMax,
	}
}

// getSpanMetricTopN — KAYITLI değer (bu pod henüz yenilememiş olabilir).
func (s *Server) getSpanMetricTopN(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetSpanMetricTopNSetting(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, spanMetricTopNResp(cfg))
}

func (s *Server) putSpanMetricTopN(w http.ResponseWriter, r *http.Request) {
	// Kısmi gövde KAYITLI değerin üstüne birleşir (F2); kayıt okunamazsa
	// yazmayız — eksik alanı neyle dolduracağımızı bilmeden kaydetmek, eşiği
	// sessizce sıfırlamanın aynısı olurdu.
	cur, err := s.store.GetSpanMetricTopNSetting(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	in, err := decodeSpanMetricTopNPut(cur, r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if err := validateSpanMetricTopN(in); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveSpanMetricTopNSetting(r.Context(), in); err != nil {
		writeErr(w, err)
		return
	}
	chstore.SetSpanMetricTopN(in) // bu pod anında; diğerleri yenileme tikinde
	s.audit(r, "settings.update", "span_metric_topn", "span_metric_topn",
		fmt.Sprintf(`{"exact":%t,"minCalls":%d}`, in.Exact, in.MinCalls))
	log.Printf("[settings] span_metric_topn: exact=%t minCalls=%d", in.Exact, in.MinCalls)
	writeJSON(w, spanMetricTopNResp(in))
}

// decodeSpanMetricTopNPut — SAF: PUT gövdesini KAYITLI değerin üstüne
// birleştirir. Eksik alan mevcut değeri korur: `{"exact":false}` eşiği
// sessizce 0'a (eşik kapalı) indirmez; eşiği kapatmak açık `"minCalls":0` ister.
func decodeSpanMetricTopNPut(cur chstore.SpanMetricTopNSettings, body io.Reader) (chstore.SpanMetricTopNSettings, error) {
	var in struct {
		Exact    *bool `json:"exact"`
		MinCalls *int  `json:"minCalls"`
	}
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		return cur, err
	}
	if in.Exact != nil {
		cur.Exact = *in.Exact
	}
	if in.MinCalls != nil {
		cur.MinCalls = *in.MinCalls
	}
	return cur, nil
}

// validateSpanMetricTopN — SAF: PUT aralık dışını REDDEDER (kelepçe yalnız okumada).
func validateSpanMetricTopN(in chstore.SpanMetricTopNSettings) error {
	if in.MinCalls < 0 || in.MinCalls > chstore.TopNMinCallsMax {
		return fmt.Errorf("minCalls must be between 0 and %d", chstore.TopNMinCallsMax)
	}
	return nil
}
