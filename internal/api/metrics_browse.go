package api

// metrics_browse.go — Metrics › Keşif "Grafikler" görünümünün listesi.
//
//	GET /api/metrics/browse?q=&service=&kind=&family=&limit=&offset=&cluster=
//
// /api/metrics/names'ten farkı: bir satır = çizilecek BİR metrik.
//   - Histogramın `_bucket` / `_sum` / `_count` adları tek satırdır; adı
//     `_bucket` serisi (sorgunun okuduğu), etiketi taban ad.
//   - Tür ve aile süzgeci sayfalamadan ÖNCE uygulanır; istemcide süzülseydi
//     24'lük sayfalar yarı boş gelirdi.
//   - `q` ad ya da açıklamada geçer; boşlukla ayrılan her parça aranır.
//
// Maliyet: süzme ve sayfalama bellekte. Depoya giden tek okuma ad listesi;
// /api/metrics/names'in parametresiz cevabıyla AYNI önbellek girdisi (60 sn,
// metricCatalogKey), yani tuş, sayfa ve süzgeç başına yeni okuma yok.
//
// Grafikler burada çizilmez: karo görünür olunca kendi sorgusunu
// /api/metrics/promql'e atar.

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
)

func init() { registerRoutesExtra("metrics-browse", (*Server).registerMetricsBrowseRoutes) }

func (s *Server) registerMetricsBrowseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/metrics/browse", s.browseMetrics)
}

const (
	browseLimitDefault = 24
	browseLimitMax     = 48
	browseFamilyMax    = 12
	metricCatalogTTL   = 60 * time.Second
)

type browseMetric struct {
	// Name — sorgunun okuduğu ad (histogramda `_bucket` serisi).
	Name string `json:"name"`
	// Label — ekrandaki ad (histogramda taban ad).
	Label string `json:"label"`
	Kind  string `json:"kind"` // counter | gauge | histogram | summary
	// Estimated — tür yalnız ad son ekinden.
	Estimated bool   `json:"estimated"`
	Unit      string `json:"unit,omitempty"`
	Help      string `json:"help,omitempty"`
}

type browseFamily struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type browseResponse struct {
	Metrics []browseMetric `json:"metrics"`
	Total   int            `json:"total"`
	// Families — adın ilk parçasına göre gruplar; `q` ve `kind` uygulanmış,
	// `family` uygulanmamış hâlin sayıları (seçim ötekileri sıfırlamasın).
	Families []browseFamily `json:"families"`
	Source   string         `json:"source"`
}

type browseFilter struct {
	Q, Kind, Family string
	Limit, Offset   int
}

// metricCatalogKey — bütün ad listesinin önbellek anahtarı; getMetricNames'in
// parametresiz zarfıyla ortak. suffix = drop kuralı + kapsam ekleri.
func metricCatalogKey(src, service, suffix string) string {
	return "metric-names:v3:src=" + src + ":svc=" + service + suffix
}

// browseKind — SAF: bildirilen tür, yoksa ad son eki. Aynası:
// lib/metricsExplorer/model.ts kindOf.
func browseKind(row metricNameRow) (kind string, estimated bool) {
	if row.TypeSource != typeSourceInferred {
		switch strings.ToLower(strings.TrimSpace(row.Type)) {
		case "counter", "sum":
			return "counter", false
		case "gauge":
			return "gauge", false
		case "histogram", "exponentialhistogram", "exponential_histogram":
			return "histogram", false
		case "summary":
			return "summary", false
		}
	}
	switch {
	case strings.HasSuffix(row.Name, "_bucket"):
		return "histogram", true
	case strings.HasSuffix(row.Name, "_total"), strings.HasSuffix(row.Name, "_count"), strings.HasSuffix(row.Name, "_sum"):
		return "counter", true
	}
	return "gauge", true
}

// metricFamilyOf — SAF: adın ilk `_` / `.` / `:` öncesi parçası.
func metricFamilyOf(name string) string {
	if i := strings.IndexAny(name, "_.:"); i > 0 {
		return name[:i]
	}
	return name
}

// foldHistogramParts — SAF: `x_bucket` varken `x_sum`, `x_count` ve taban
// `x` ayrı satır olmaz. `_bucket`'ı olmayan `_count` / `_sum` durur: gerçek
// bir sayaç olabilir.
func foldHistogramParts(rows []metricNameRow) []browseMetric {
	hist := map[string]bool{}
	for _, r := range rows {
		if base, ok := strings.CutSuffix(r.Name, "_bucket"); ok && base != "" {
			hist[base] = true
		}
	}
	out := make([]browseMetric, 0, len(rows))
	for _, r := range rows {
		label := r.Name
		if base, ok := strings.CutSuffix(r.Name, "_bucket"); ok && base != "" {
			label = base
		} else if hist[r.Name] || hist[strings.TrimSuffix(r.Name, "_sum")] || hist[strings.TrimSuffix(r.Name, "_count")] {
			continue
		}
		kind, est := browseKind(r)
		out = append(out, browseMetric{Name: r.Name, Label: label, Kind: kind, Estimated: est, Unit: r.Unit, Help: r.Help})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

func matchesAll(m browseMetric, words []string) bool {
	hay := strings.ToLower(m.Name + " " + m.Help)
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// topFamilies — SAF: en kalabalık aileler (eşitlikte ada göre); seçili aile
// her zaman listede. Tek metrikli aile süzgeç olarak işe yaramaz.
func topFamilies(counts map[string]int, selected string) []browseFamily {
	out := make([]browseFamily, 0, len(counts))
	for n, c := range counts {
		if c > 1 || n == selected {
			out = append(out, browseFamily{Name: n, Count: c})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].Name == selected) != (out[j].Name == selected) {
			return out[i].Name == selected
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > browseFamilyMax {
		out = out[:browseFamilyMax]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// browsePage — SAF: süz, aileleri say, sayfayı kes.
func browsePage(rows []metricNameRow, f browseFilter) browseResponse {
	words := strings.Fields(strings.ToLower(f.Q))
	counts := map[string]int{}
	kept := []browseMetric{}
	for _, m := range foldHistogramParts(rows) {
		if (f.Kind != "" && m.Kind != f.Kind) || !matchesAll(m, words) {
			continue
		}
		fam := metricFamilyOf(m.Name)
		counts[fam]++
		if f.Family == "" || fam == f.Family {
			kept = append(kept, m)
		}
	}
	total := len(kept)
	from := min(f.Offset, total)
	return browseResponse{
		Metrics: kept[from:min(from+f.Limit, total)], Total: total,
		Families: topFamilies(counts, f.Family),
	}
}

func parseBrowseFilter(get func(string) string) browseFilter {
	f := browseFilter{
		Q: strings.TrimSpace(get("q")), Family: strings.TrimSpace(get("family")),
		Limit: discClampInt(get("limit"), browseLimitDefault, browseLimitMax),
	}
	switch k := get("kind"); k {
	case "counter", "gauge", "histogram":
		f.Kind = k
	}
	if n, err := strconv.Atoi(get("offset")); err == nil && n > 0 {
		f.Offset = n
	}
	return f
}

func (s *Server) browseMetrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	src, err := s.metricSourceFor(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	drop, dropTag := s.metricNameDrop()
	cs := s.clusterScopeFor(r, src)
	svc := q.Get("service")
	tag := chstore.RouteQueryTag(r.Pattern, r.URL.Path)
	raw, tier, err := s.cachedJSON(r.Context(), metricCatalogKey(src.Name(), svc, dropTag+cs.keyTag(true)), metricCatalogTTL, q.Get("refresh") == "1",
		func(ctx context.Context) (any, error) {
			return s.metricCatalog(chstore.WithQueryTag(ctx, tag), src, cs, svc, drop, nil)
		})
	if err != nil {
		writeErr(w, err)
		return
	}
	var rows []metricNameRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		writeErr(w, err)
		return
	}
	resp := browsePage(rows, parseBrowseFilter(q.Get))
	resp.Source = src.Name()
	w.Header().Set("X-Cache", tier)
	writeJSON(w, resp)
}

// metricCatalog — bütün adlar, drop kuralı ve metadata merdiveninden geçmiş.
// Kapsam yalnız ad okumasına: metadata önbelleği cluster'dan bağımsız.
func (s *Server) metricCatalog(ctx context.Context, src metricSource, cs clusterScope, service string, drop, hidden func(string) bool) ([]metricNameRow, error) {
	names, _, err := src.ListMetricNames(cs.withCtx(ctx), service, "", 0, 0)
	if err != nil {
		return nil, err
	}
	return s.ladderRows(ctx, src, filterDroppedMetricNames(names, drop), hidden), nil
}
