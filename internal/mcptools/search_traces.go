package mcptools

// search_traces (v0.9.1087, Faz 4) — id'siz giriş: zincirin ilk halkası.
//
// get_trace bir trace ID ister; ID'yi bulmanın MCP'de yolu yoktu —
// model ya get_exemplar_traces'in dar penceresine sıkışıyor ya da ID
// uyduruyordu. Bu tool /traces sayfasının okumasına (GetTraces — MV
// fast-path + ham fallback, sınırlar içeride) ince köprüdür.
//
// Dürüstlük zarfları aynen taşınır (no-silent-caps): sonuç dolu geldiyse
// has_more; MV top-N'i yenilik dilimi içinde sıraladıysa ranked_within;
// kaynak yetmeyip pencere yarılandıysa narrowed_from_iso — üçü de
// sessiz kalsaydı model "hepsini gördüm" sanırdı.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

type searchTracesArgs struct {
	Service    string `json:"service,omitempty"`
	Search     string `json:"search,omitempty"`
	ErrorsOnly bool   `json:"errors_only,omitempty"`
	RootOnly   bool   `json:"root_only,omitempty"`
	Sort       string `json:"sort,omitempty"`
	RangeS     int    `json:"range_s,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	// v0.10.473 (F3-2) — attribute süzgeçleri + kapsam + süre aralığı.
	Filters   []SearchFilter `json:"filters,omitempty"`
	Namespace string         `json:"namespace,omitempty"`
	Cluster   string         `json:"cluster,omitempty"`
	Env       string         `json:"env,omitempty"`
	MinMs     float64        `json:"min_ms,omitempty"`
	MaxMs     float64        `json:"max_ms,omitempty"`
}

func searchTracesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "search_traces",
		ShortDescription: "ID'SİZ trace arama → özet liste (trace_id, kök operasyon, giriş servisi, süre, hata). Zincirin ilk halkası: önce trace id'yi BUL, sonra get_trace. sort=duration en yavaşlar.",
		WhenToUse:        "Finding trace ids with attribute filters or text, slowest or failed first.",
		WhenNot:          "Counts and percentiles; use trace_stats.",
		Description: "Search traces WITHOUT a trace id and get summaries " +
			"(trace_id, root operation, entry service, start time, duration ms, span count, error flag). " +
			"This is the entry point of the trace chain: use it to FIND a trace id, then drill with get_trace / get_logs_for_trace. " +
			"sort=duration surfaces the slowest traces first (use with errors_only=false to hunt latency); " +
			"errors_only=true narrows to failed traces. " +
			"Reads the trace-summary pre-aggregate when possible, falls back to bounded raw scans — keep range_s modest (default 1800s). " +
			"Honesty envelope: has_more (page full), ranked_within (duration sort ranked inside the newest-N slice only), " +
			"narrowed_from_iso (window was halved under resource pressure — the answer covers LESS than you asked). " +
			"ATTRIBUTE FILTERS (filters[]): keys MUST come from describe_attributes / find_attribute_by_value — never invent one; a filter requires a scope " +
			"(service, namespace or cluster; a FUNCTION_CODE / CHANNEL_CODE equality filter is itself a scope). Filtered searches are the slow path, so the window is clamped: indexed keys ≤ 6h, non-indexed keys ≤ 1h, " +
			"sort=duration with filters ≤ 1h, ≤ 50 rows; without attribute filters a namespace/cluster scope is still a raw scan and is clamped to ≤ 24h. " +
			"window_clamped_reason says when. `deep_link` reproduces the exact search in the Traces UI (root-relative, same rule as build_link).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "Exact service name (from list_services). Empty = all services.",
				},
				"search": map[string]any{
					"type":        "string",
					"description": "Free-text match on span/operation names inside the trace. Empty = no text filter. An Oracle operation name (UPPER_CASE_WITH_UNDERSCORES) with an exact match is searched by its FUNCTION_CODE instead (operation_translated).",
				},
				"errors_only": map[string]any{
					"type":        "boolean",
					"description": "Only traces containing at least one error span. Default false.",
				},
				"root_only": map[string]any{
					"type":        "boolean",
					"description": "Only traces whose root span was ingested (hides fragmented traces). Default false.",
				},
				"sort": map[string]any{
					"type":        "string",
					"enum":        []string{"time", "duration"},
					"description": "time = newest first (default); duration = slowest first.",
				},
				"range_s": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"maximum":     604800,
					"description": "Lookback seconds. Default 1800 (30 min).",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     50,
					"description": "Max traces to return. Default 20, max 50 — beyond that, hand over deep_link.",
				},
				"filters": map[string]any{
					"type":        "array",
					"description": "Attribute filters, AND-joined. Each: {key, op, value|values}. op: eq (default) | ne | in (values) | contains | prefix | regex (anchored full match) | exists | not_exists. Keys from describe_attributes / find_attribute_by_value only.",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"key":    map[string]any{"type": "string"},
							"op":     map[string]any{"type": "string", "enum": []string{"eq", "ne", "in", "contains", "prefix", "regex", "exists", "not_exists"}},
							"value":  map[string]any{"type": "string"},
							"values": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						},
						"required": []string{"key"},
					},
				},
				"namespace": map[string]any{"type": "string", "description": "Exact k8s namespace (k8s.namespace.name) to scope to."},
				"cluster":   map[string]any{"type": "string", "description": "Remote Cluster id / name / span value (list_clusters) to scope to."},
				"env":       map[string]any{"type": "string", "description": "deploy_env value to narrow to."},
				"min_ms":    map[string]any{"type": "number", "description": "Only traces slower than this (ms)."},
				"max_ms":    map[string]any{"type": "number", "description": "Only traces faster than this (ms)."},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a searchTracesArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			sortBy := "time"
			if a.Sort == "duration" {
				sortBy = "duration"
			}
			// v0.10.473 (F3-2) — süzgeçler + kapsam + kapı.
			var filters []chstore.FilterExpr
			for _, sf := range a.Filters {
				fe, err := toFilterExpr(sf)
				if err != nil {
					return nil, err
				}
				filters = append(filters, fe)
			}
			// v0.10.1297 — fonksiyon/kanal kodu eşitliği terfi kolonuna iner (guided ve
			// ön-getirme kapsamsız koşar): kapsam çipi sayılır, kapı servis istemez.
			filters = partitionScopeFilters(filters)
			userFilters := 0 // v0.10.491 — kapı yalnız operatör süzgeçlerine bakar
			for userFilters < len(filters) && !isBusinessCodeScopeFilter(filters[userFilters]) {
				userFilters++
			}
			// v0.10.1297 — operasyon adı span'lerde yok: search → fonksiyon kodu süzgeci.
			search := a.Search
			translated, isTranslated := translateOperationSearch(ctx, d.OracleOps, search)
			if isTranslated {
				search = ""
				filters = append(filters, translated.Filter())
			}
			bizScope := len(filters) > userFilters // kod süzgeci servis kadar dar bir kapsamdır
			ns := strings.TrimSpace(a.Namespace)
			if ns != "" {
				filters = append(filters, chstore.FilterExpr{Key: "k8s.namespace.name", Op: "=", Values: []string{ns}})
			}
			clusterVal := ""
			if c := strings.TrimSpace(a.Cluster); c != "" {
				cs, ok := clustersFor(d, c)
				if !ok || len(cs) == 0 {
					return nil, unknownClusterErr(d, c)
				}
				switch vals := cs[0].SpanValues; len(vals) {
				case 0:
					clusterVal = cs[0].Name
				case 1:
					clusterVal = vals[0]
				default:
					filters = append(filters, chstore.FilterExpr{Key: "cluster", Op: "IN", Values: vals})
				}
			}
			if err := chstore.ValidateFilters(filters); err != nil {
				return nil, fmt.Errorf("filters: %w", err)
			}
			hasScope := strings.TrimSpace(a.Service) != "" || ns != "" || clusterVal != "" || strings.TrimSpace(a.Cluster) != "" || bizScope
			gate, err := applySearchGate(a.RangeS, clampLimit(a.Limit, 20, 50), filters[:userFilters], hasScope, sortBy == "duration", chstore.AttrIndexAvailable(), len(filters)-userFilters)
			if err != nil {
				return nil, err
			}
			from, to := rangeWindow(ctx, gate.RangeS)
			limit := gate.Limit
			var ranked int
			var narrowed time.Time
			f := chstore.TraceFilter{
				Service: a.Service, Search: search,
				From: from, To: to,
				HasError: a.ErrorsOnly, RootOnly: a.RootOnly,
				Sort: sortBy, Order: "desc",
				Limit:        limit,
				CountMode:    "skip", // sayım pahalı ve modele gerekmez; has_more yeter
				RankedWithin: &ranked,
				NarrowedFrom: &narrowed,
				Filters:      filters, Env: strings.TrimSpace(a.Env), Cluster: clusterVal,
				MinMs: a.MinMs, MaxMs: a.MaxMs,
			}
			// v0.10.2466 — bütçe aşımı hata değil kısmi sonuç; CoSRE turu
			// "daha uzun bekleyeyim mi?" sorusunu buna bakarak sorar.
			var partial chstore.TracePartial
			f.Partial = &partial
			rows, _, hasMore, err := d.Store.GetTraces(ctx, f)
			if err != nil {
				return nil, err
			}
			out := map[string]any{
				"traces":    rows,
				"count":     len(rows),
				"window_s":  int(to.Sub(from).Seconds()),
				"has_more":  hasMore,
				"deep_link": TracesDeepLink(f, from, to),
			}
			if len(filters) > 0 {
				out["filters_applied"] = filters
			}
			if isTranslated {
				out["operation_translated"] = translated
			}
			if gate.Reason != "" {
				out["window_clamped_reason"] = gate.Reason
			}
			if ranked > 0 {
				out["ranked_within"] = ranked
			}
			if !narrowed.IsZero() {
				out["narrowed_from_iso"] = narrowed.UTC().Format(time.RFC3339)
			}
			st := searchTracesSource(len(rows), limit, hasMore, ranked, from, to, gate.Reason, narrowed)
			if partial.Hit {
				out["partial_timeout"] = true
				note := "okuma süresi bütçesi aşıldı; sonuç kısmi"
				if !partial.CoveredFrom.IsZero() {
					out["covered_from_iso"] = partial.CoveredFrom.UTC().Format(time.RFC3339)
					note += ", yalnız " + partial.CoveredFrom.UTC().Format(time.RFC3339) + " sonrası kesin"
				}
				st = st.WithNote(note, true)
			}
			out["source"] = st
			return out, nil
		},
	}
}

// searchTracesSource — v0.10.944 (CoSRE kaynak durumu): mevcut dürüstlük
// zarflarının (has_more, ranked_within, window_clamped_reason,
// narrowed_from_iso) TEK sözlükteki karşılığı. SAF. Dolu sayfa = truncated
// (limitte kesildi); kapı ya da kaynak baskısı pencereyi daralttıysa cevap
// istenenden AZ zamanı kapsar = partial; sıralama/süzme yalnız en yeni N aday
// trace'lik yenilik dilimi içinde yapıldıysa da partial (sort=duration'ın
// "en yavaşlar"ı pencerenin değil dilimin en yavaşlarıdır). Boş sonuç empty:
// "bu filtre + pencerede trace yok", "hata yok" değil. Davranış değişmedi —
// alan yalnız eklendi. WithWindow İSTENEN pencere; taranan dilim notta.
func searchTracesSource(returned, limit int, hasMore bool, ranked int, from, to time.Time, clampReason string, narrowed time.Time) sourcestate.Status {
	st := sourcestate.Result("traces", "clickhouse", sourcestate.Outcome{Returned: returned, Limit: limit, Truncated: hasMore}).WithWindow(from, to)
	if clampReason != "" {
		st = st.WithNote("pencere kapı tarafından daraltıldı: "+clampReason, true)
	}
	// v0.10.944 — RankedWithin sort=time'ın hata-önce / kimlik-önce
	// tavanlarında da dolar (chstore/repo.go): not bu yüzden genel, "süre
	// sıralaması" demez.
	if ranked > 0 {
		st = st.WithNote(fmt.Sprintf("sıralama/süzme yalnız en yeni %d aday trace içinde yapıldı; pencerenin tamamı değil", ranked), true)
	}
	if !narrowed.IsZero() {
		st = st.WithNote("kaynak baskısıyla pencere daraltıldı; yalnız "+narrowed.UTC().Format(time.RFC3339)+" sonrası tarandı", true)
	}
	return st
}

// partitionScopeFilters — v0.10.1297, SAF: operatör süzgeçleri önde, fonksiyon/
// kanal kodu kapsam süzgeçleri (isBusinessCodeScopeFilter) sonda; göreli sıra
// korunur. Kapı yalnız öndeki dilime bakar (applySearchGate filters[:user]).
func partitionScopeFilters(in []chstore.FilterExpr) []chstore.FilterExpr {
	out := make([]chstore.FilterExpr, 0, len(in))
	var scope []chstore.FilterExpr
	for _, f := range in {
		if isBusinessCodeScopeFilter(f) {
			scope = append(scope, f)
			continue
		}
		out = append(out, f)
	}
	return append(out, scope...)
}
