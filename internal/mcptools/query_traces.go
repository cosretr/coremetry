package mcptools

// query_traces.go — v0.10.1271 (CoSRE adım 2): yapısal trace örneklemesi.
// search_traces'ten (serbest metin + attribute süzgeçleri + çok seçenek)
// farkı: dar, enum'lu şema (status any|error, sort_by slowest|recent) ve
// kanıt zarfı. Okuma iki parça, ikisi de mevcut sınırlı okuyucular:
//
//   - servis toplamı: ServiceWindowRED / ServiceEnvWindowRED — service_summary_5m
//     / service_env_summary_5m (MV; çalışan SQL kanıtta birebir).
//   - örnek liste: GetTraces (trace_summary_5m uygunsa MV, değilse LIMIT +
//     max_execution_time + zaman sınırlı ham yol); operasyon süzgeci
//     search_traces'in pencere kapısından (applySearchGate) geçer.
//
// Tavanlar: limit ≤20, pencere ≤24 saat (spanScanMaxRangeS), bütçe 10 s.
//
// CoSRE araç derinleştirme: simple araç setinde (search_traces gizli) bu araç
// küçük modelin tek trace arama yüzü. Yapısal süzgeçler eklendi — pod
// (k8s.pod.name terfi kolonu, yedeği host_name), tek attr_key=attr_value ve
// http_status (kod ya da sınıf; tipli http_status kolonu). Hepsi FilterExpr
// olarak search_traces'in kapısından (applySearchGate) geçer; ham SQL metni
// birleştirilmez. Boş sonuçta: servis toplamı varsa "N span var ama süzgece
// uyan yok" / "hiç trace yok" ayrımı; servis katalogda yoksa ya da operasyon
// adı servisin kataloğunda yoksa ≤5 aday (ön-toplam kataloglarından, NearNames)
// — yalnız öneri, yeniden sorgu yok.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/mcp"
)

const (
	queryTracesName     = "query_traces"
	qtDefaultLimit      = 10
	qtMaxLimit          = 20
	qtMaxNameRunes      = 200
	qtMaxMinDurationMs  = 3_600_000
	qtSortSlowest       = "slowest"
	qtSortRecent        = "recent"
	qtStatusAny         = "any"
	qtStatusError       = "error"
	qtEvidenceQueryJoin = "\n"
	// qtMaxCandidates — boş sonuçta "şunu mu demek istedin" aday tavanı.
	qtMaxCandidates = 5
	// qtOpCatalogMax — operasyon adayları için okunan katalog sayfası
	// (list_operations'ın ön-toplamı; ham spans yok).
	qtOpCatalogMax = 500
	// qtPodKey — pod kimliği: terfi kolonu k8s_pod (resource k8s.pod.name,
	// yoksa host_name yedeği — promoted_attr.go); trace sayfasının pod çipi.
	qtPodKey = "k8s.pod.name"
	// qtHTTPStatusKey — tipli http_status kolonuna düşen anahtar (filterexpr.go wellKnown).
	qtHTTPStatusKey = "http.status_code"
)

var qtStatusEnum = []string{qtStatusAny, qtStatusError}

var qtStatusSynonyms = map[string]string{
	"all": "any", "ok": "any", "hepsi": "any", "tümü": "any",
	"errors": "error", "failed": "error", "fail": "error", "hata": "error", "hatalı": "error", "err": "error",
}

var qtSortEnum = []string{qtSortSlowest, qtSortRecent}

var qtSortSynonyms = map[string]string{
	"duration": "slowest", "slow": "slowest", "yavaş": "slowest", "en_yavaş": "slowest", "longest": "slowest",
	"time": "recent", "newest": "recent", "latest": "recent", "son": "recent", "yeni": "recent",
}

// qtBackends — okuma dikişleri (testte sahte).
type qtBackends struct {
	traces    func(ctx context.Context, f chstore.TraceFilter) ([]chstore.TraceRow, uint64, bool, error)
	windowRED func(ctx context.Context, service, env string, from, to time.Time) (chstore.ServiceWindowRED, error)
	envCovers func(ctx context.Context, from time.Time) bool
	// oracleOps — v0.10.1297: operation bir Oracle operasyon adıysa (span'lerde
	// yok) fonksiyon kodu süzgecine çevirir; nil = çeviri yok.
	oracleOps OracleOpSource
	// services / opNames — boş sonuçta aday önerisi (servis kataloğu ve
	// list_operations'ın operation_summary_5m kataloğu); nil = aday yok.
	services func(ctx context.Context) ([]string, error)
	opNames  func(ctx context.Context, service string) ([]string, error)
}

func qtBackendsFrom(d Deps) qtBackends {
	var b qtBackends
	if d.Store != nil {
		st := d.Store
		b.traces = st.GetTraces
		b.windowRED = func(ctx context.Context, service, env string, from, to time.Time) (chstore.ServiceWindowRED, error) {
			if env != "" {
				return st.ServiceEnvWindowRED(ctx, service, env, from, to)
			}
			return st.ServiceWindowRED(ctx, service, from, to)
		}
		b.envCovers = st.EnvSummaryCovers
		b.services = func(ctx context.Context) ([]string, error) { return serviceCatalogue(ctx, d) }
		b.opNames = func(ctx context.Context, service string) ([]string, error) {
			names, _, err := st.ListOperationNames(ctx, service, "", qtOpCatalogMax, 0)
			return names, err
		}
	}
	b.oracleOps = d.OracleOps
	return b
}

type qtTrace struct {
	TraceID    string  `json:"traceId"`
	Root       string  `json:"root"`
	Service    string  `json:"service"`
	StartMs    int64   `json:"startMs"`
	DurationMs float64 `json:"durationMs"`
	Spans      uint64  `json:"spans"`
	Error      bool    `json:"error"`
	ErrorSpans uint64  `json:"errorSpans,omitempty"`
}

type qtSummary struct {
	Spans        uint64  `json:"spans"`
	Errors       uint64  `json:"errors"`
	ErrorRatePct float64 `json:"errorRatePct"`
	AvgMs        float64 `json:"avgMs"`
	P50Ms        float64 `json:"p50Ms"`
	P95Ms        float64 `json:"p95Ms"`
	P99Ms        float64 `json:"p99Ms"`
}

func queryTracesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "query_traces",
		ShortDescription: "Servisin trace örnekleri + toplamı: status, sort_by, pod, attr_key=attr_value, http_status (500|5xx), ≤20.⟦ Metin: search_traces.| Gruplu sayım: trace_stats.⟧",
		WhenToUse:        "Trace ids + totals for one service; pod, attr, HTTP status.",
		WhenNot:          "Free text or multi-attribute filters; use traces_search.", // v0.10.1302 — ⟦full|simple⟧
		Description: "Structured trace sampling for ONE service — no query syntax. Returns trace ids with a summary " +
			"(root operation, start, duration ms, span count, error flag) plus the service's window totals " +
			"(spans, errors, error %, avg/p50/p95/p99 ms) read from the 5-minute service summary pre-aggregate " +
			"(env-scoped variant when env is given). The sample list uses the bounded trace reader " +
			"(trace-summary pre-aggregate when eligible, else LIMIT + time-bounded raw scan). " +
			"Args: service (required unless operation is an Oracle operation name that resolves to function codes — then the search runs fleet-wide on the code filter), " +
			"operation (exact span/operation name, optional), status any|error, " +
			"pod (exact pod name: k8s.pod.name, else host.name), attr_key + attr_value (ONE exact attribute match; key from describe_attributes), " +
			"http_status (exact code like 500 or class 4xx/5xx), " +
			"min_duration_ms, sort_by slowest|recent, limit (default 10, max 20), window 15m|1h|6h|24h (default 1h, max 24h) " +
			"or from_ms+to_ms, env. Any filter (operation, pod, attribute, http_status) narrows the window (≤6h; ≤1h with slowest or a non-indexed key); an operation filter also drops the totals. " +
			"Unknown enum values fall back to defaults with a `warnings` note. `evidence` carries the executed SQL / reader summary; " +
			"empty=true + 'veri yok: …' means no trace matched; the message says whether the service had spans in the window, " +
			"and data.candidates lists ≤5 close service / operation names when the given name is not in the catalogue (suggestions only — not re-queried). " +
			"Next step: get_trace with a returned traceId. For free text or several attribute filters use search_traces; for grouped stats trace_stats.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service":         map[string]any{"type": "string", "description": "Exact name (list_services); optional for an Oracle operation name."}, // v0.10.1302
				"operation":       map[string]any{"type": "string", "description": "Exact span name (list_operations) or Oracle operation name."},
				"status":          map[string]any{"type": "string", "enum": qtStatusEnum, "description": "error = traces with an error span. Default any."},
				"min_duration_ms": map[string]any{"type": "number", "minimum": 0, "description": "Minimum ms."},
				"sort_by":         map[string]any{"type": "string", "enum": qtSortEnum, "description": "Default recent."},
				"limit":           map[string]any{"type": "integer", "minimum": 1, "maximum": qtMaxLimit, "description": "Default 10."},
				"window":          map[string]any{"type": "string", "enum": []string{"15m", "1h", "6h", "24h"}, "description": "Default 1h."},
				"from_ms":         map[string]any{"type": "integer", "description": "Unix ms."},
				"to_ms":           map[string]any{"type": "integer", "description": "Unix ms."},
				"env":             map[string]any{"type": "string", "description": "e.g. prod, uat."},
				"pod":             map[string]any{"type": "string", "description": "Exact pod name (k8s.pod.name, else host.name)."},
				"attr_key":        map[string]any{"type": "string", "description": "Key from describe_attributes; needs attr_value."},
				"attr_value":      map[string]any{"type": "string", "description": "Exact value."},
				"http_status":     map[string]any{"type": "string", "description": "Code (500) or class (4xx, 5xx)."},
			},
			"required": []string{"service"},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			return runQueryTraces(ctx, qtBackendsFrom(d), raw)
		},
	}
}

func runQueryTraces(ctx context.Context, b qtBackends, raw json.RawMessage) (cosreResult, error) {
	a, warnings := parseCosreArgs(raw)
	service := a.str("service", "service_name", "servis")
	operation := truncateRunes(a.str("operation", "op", "name", "endpoint"), qtMaxNameRunes)
	env := a.str("env", "environment", "ortam")
	status, w := coerceEnum("status", a.str("status", "errors"), qtStatusEnum, qtStatusSynonyms, qtStatusAny)
	if w != "" {
		warnings = append(warnings, w)
	}
	// errors_only:true / status:true gibi mantıksal biçimler.
	if v := a.str("errors_only", "error_only", "only_errors"); v == "true" {
		status = qtStatusError
	}
	sortBy, w := coerceEnum("sort_by", a.str("sort_by", "sort", "order_by"), qtSortEnum, qtSortSynonyms, qtSortRecent)
	if w != "" {
		warnings = append(warnings, w)
	}
	limF, okLim, wl := a.num("limit")
	if wl != "" {
		warnings = append(warnings, wl)
	}
	limit := qtDefaultLimit
	if okLim {
		limit = clampLimit(int(limF), qtDefaultLimit, qtMaxLimit)
		if int(limF) > qtMaxLimit {
			warnings = append(warnings, fmt.Sprintf("limit %d → %d (tavan)", int(limF), qtMaxLimit))
		}
	}
	minMs, okMin, wm := a.num("min_duration_ms", "min_ms", "min_duration")
	if wm != "" {
		warnings = append(warnings, wm)
	}
	if okMin && (minMs < 0 || minMs > qtMaxMinDurationMs) {
		warnings = append(warnings, fmt.Sprintf("min_duration_ms %.0f geçersiz (0..%d) — yok sayıldı", minMs, qtMaxMinDurationMs))
		minMs = 0
	}
	from, to, label, ww := cosreWindow(ctx, a, spanScanMaxRangeS, "1h")
	warnings = append(warnings, ww...)

	req := map[string]any{"service": service, "status": status, "sort_by": sortBy, "limit": limit, "window": label,
		"from_ms": from.UnixMilli(), "to_ms": to.UnixMilli()}
	if operation != "" {
		req["operation"] = operation
	}
	if minMs > 0 {
		req["min_duration_ms"] = minMs
	}
	if env != "" {
		req["env"] = env
	}
	// Yapısal süzgeçler (pod, tek attribute, HTTP durumu) — hepsi isteğe bağlı;
	// verilmezse süzgeç listesi ve istek eskisiyle bayt-bayt aynı.
	sf, sw := qtParseStructFilters(a)
	warnings = append(warnings, sw...)
	sf.echo(req)
	// v0.10.1302 — Oracle operasyon adı fonksiyon koduna çevrilirse servis
	// gerekmez: kod süzgeci terfi etmiş tek kolona iner (search_traces kapısının
	// "kapsam çipi" sayımı, isBusinessCodeScopeFilter) — simple araç setinde
	// resolve_oracle_operation → query_traces zinciri böyle tamamlanır.
	tr, translated := translateOperationSearch(ctx, b.oracleOps, operation)
	if service == "" && !translated {
		r := cosreFail(queryTracesName, req, warnings, cosreErrBadArgs, mcp.ToolsetText(ctx,
			"service gerekli (list_services ile tam adı bul; Oracle operasyon adı operation ile servissiz çalışır)⟦; tüm servislerde arama için search_traces|⟧"))
		r.Error.Need = []string{"service"}
		return r, nil
	}
	if b.traces == nil {
		return cosreFail(queryTracesName, req, warnings, cosreErrNotConfigured, "ClickHouse trace okuyucusu bağlı değil"), nil
	}

	var filters []chstore.FilterExpr
	if translated {
		// v0.10.1297 — operasyon adı span'lerde yok: name süzgeci sıfır trace
		// bulurdu; fonksiyon kodu süzgeci (kanıt href'i de aynısını taşır).
		filters = append(filters, tr.Filter())
		req[qtCodeFilterKey] = tr.Filter()
		req["operation_translated"] = tr
	} else if operation != "" {
		filters = append(filters, chstore.FilterExpr{Key: "name", Op: "=", Values: []string{operation}})
	}
	filters = append(filters, sf.filters()...)
	gate, err := applySearchGate(int(to.Sub(from)/time.Second), limit, filters, true, sortBy == qtSortSlowest, chstore.AttrIndexAvailable())
	if err != nil {
		return cosreFail(queryTracesName, req, warnings, cosreErrBadArgs, err.Error()), nil
	}
	if gate.Reason != "" {
		from = to.Add(-time.Duration(gate.RangeS) * time.Second)
		warnings = append(warnings, "pencere daraltıldı: "+gate.Reason)
		req["from_ms"] = from.UnixMilli()
	}
	limit = gate.Limit

	elapsed := stopwatch()
	rctx, cancel := context.WithTimeout(ctx, cosreBudget)
	defer cancel()

	// 1) Servis toplamı (MV) — operasyon süzgeci yokken.
	var summary *qtSummary
	var queries []string
	kind := evKindSummary
	if operation == "" && b.windowRED != nil {
		useEnv := env
		if env != "" && b.envCovers != nil && !b.envCovers(rctx, from) {
			useEnv = ""
			warnings = append(warnings, "ortam ön-toplamı bu pencerenin başını kapsamıyor — servis toplamı atlandı (örnek liste env ile süzüldü)")
		}
		if env == "" || useEnv != "" {
			red, err := b.windowRED(rctx, service, useEnv, from, to)
			if err != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					return cosreResult{}, ctx.Err()
				}
				warnings = append(warnings, cosreErrMsg("servis toplamı okunamadı", err))
			} else {
				summary = qtSummaryOf(red)
			}
			queries = append(queries, qtSummarySQL(service, useEnv, from, to))
			kind = evKindSQL
		}
	} else if operation != "" {
		warnings = append(warnings, "operation verildiği için servis toplamı döndürülmedi (toplam servis düzeyindedir)")
	}

	// 2) Örnek liste (sınırlı okuyucu).
	sortCol := "time"
	if sortBy == qtSortSlowest {
		sortCol = "duration"
	}
	f := chstore.TraceFilter{
		Service: service, From: from, To: to, HasError: status == qtStatusError,
		Sort: sortCol, Order: "desc", Limit: limit, CountMode: "skip",
		Filters: filters, Env: env, MinMs: minMs,
	}
	rows, _, hasMore, err := b.traces(rctx, f)
	queries = append(queries, qtListQueryText(f))
	ev := &cosreEvidence{Source: evSourceCH, QueryKind: kind, Query: strings.Join(queries, qtEvidenceQueryJoin), Window: evWin(from, to), Env: env}
	ev.DurationMs = elapsed()
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return cosreResult{}, ctx.Err()
		}
		r := cosreFail(queryTracesName, req, warnings, cosreClassify(err), cosreErrMsg("ClickHouse trace okuması başarısız", err))
		r.Evidence = ev
		return r, nil
	}
	traces := make([]qtTrace, 0, len(rows))
	for _, t := range rows {
		traces = append(traces, qtTrace{TraceID: t.TraceID, Root: t.RootName, Service: t.ServiceName, StartMs: t.StartTime / 1e6,
			DurationMs: round4(t.DurationMs), Spans: t.SpanCount, Error: t.HasError, ErrorSpans: t.ErrorSpans})
	}
	if len(traces) > limit {
		traces = traces[:limit]
	}
	ev.Rows = intPtr(len(traces))
	out := cosreResult{Tool: queryTracesName, OK: true, Request: req, Warnings: warnings, Evidence: ev}
	data := map[string]any{"hasMore": hasMore, "traces": traces}
	if summary != nil {
		data["serviceTotals"] = summary
	}
	if len(traces) == 0 {
		out.Empty = true
		st := ""
		if status == qtStatusError {
			st = "hatalı"
		}
		minTxt := ""
		if minMs > 0 {
			minTxt = fmt.Sprintf("%.0f ms+", minMs)
		}
		out.Message = "veri yok: " + scopeTR([2]string{"servis", service}, [2]string{"operasyon", operation}, [2]string{"durum", st},
			[2]string{"süre", minTxt}, [2]string{"env", env}, [2]string{"pod", sf.Pod}, [2]string{"attr", sf.attrText()},
			[2]string{"http", sf.HTTPStatus}) + " için " + windowTR(from, to) + " penceresinde trace bulunamadı (ClickHouse)"
		// Boş sonucun nedeni: servis toplamı (zaten okundu) + katalog adayları.
		eh := qtExplainEmpty(rctx, b, service, operation, translated, summary)
		out.Message += eh.hint
		if len(eh.candidates) > 0 {
			data["candidates"] = eh.candidates
			data["candidatesFor"] = eh.candidatesFor
		}
		for _, q := range eh.queries {
			ev.Query += qtEvidenceQueryJoin + q
		}
	}
	out.Data = data
	return out, nil
}

// qtSummaryOf — SAF.
func qtSummaryOf(r chstore.ServiceWindowRED) *qtSummary {
	s := &qtSummary{Spans: r.Spans, Errors: r.Errors, AvgMs: round4(r.AvgMs), P50Ms: round4(r.P50Ms), P95Ms: round4(r.P95Ms), P99Ms: round4(r.P99Ms)}
	if r.Spans > 0 {
		s.ErrorRatePct = round4(100 * float64(r.Errors) / float64(r.Spans))
	}
	return s
}

// qtSummarySQL — SAF: servis toplamının ÇALIŞAN SQL'i, bind'ler yerinde.
func qtSummarySQL(service, env string, from, to time.Time) string {
	if env != "" {
		return inlineSQL(chstore.ServiceWindowREDSQL(true), service, env, chstore.AlignBucketStart(from), to)
	}
	return inlineSQL(chstore.ServiceWindowREDSQL(false), service, chstore.AlignBucketStart(from), to)
}

// qtListQueryText — SAF: örnek liste okumasının deterministik özeti.
func qtListQueryText(f chstore.TraceFilter) string {
	var where []string
	if f.Service != "" { // v0.10.1302 — çevrilmiş operasyon adı servissiz koşar
		where = append(where, "service_name = "+sqlQuote(f.Service))
	}
	if fs := filtersSummary(f.Filters); fs != "" {
		where = append(where, fs)
	}
	if f.Env != "" {
		where = append(where, "deploy_env = "+sqlQuote(f.Env))
	}
	if f.HasError {
		where = append(where, "has_error")
	}
	if f.MinMs > 0 {
		where = append(where, fmt.Sprintf("duration_ms >= %s", sqlLiteral(f.MinMs)))
	}
	where = append(where, "time >= "+sqlLiteral(f.From), "time < "+sqlLiteral(f.To))
	return fmt.Sprintf("-- örnekler: GetTraces[trace_summary_5m → spans] WHERE %s ORDER BY %s DESC LIMIT %d",
		strings.Join(where, " AND "), f.Sort, f.Limit)
}

// qtCodeFilterKey — normalize istekte çevrilmiş operasyonun kod süzgeci
// (EvidenceHref name süzgeci yerine bunu yazar).
const qtCodeFilterKey = "code_filter"

// ── yapısal süzgeçler (pod, tek attribute, HTTP durumu) ─────────────────

// qtStructFilters — normalize edilmiş yapısal süzgeç girdisi. Boş alan =
// süzgeç yok.
type qtStructFilters struct {
	Pod        string
	AttrKey    string
	AttrValue  string
	HTTPStatus string // normalize: "500" ya da "5xx"
}

// qtParseStructFilters — SAF: argümanlardan pod / attr_key+attr_value /
// http_status. Geçersiz ya da yarım girdi süzgece dönüşmez, uyarıya yazılır.
func qtParseStructFilters(a cosreArgs) (qtStructFilters, []string) {
	var s qtStructFilters
	var warnings []string
	s.Pod = truncateRunes(a.str("pod", "pod_name", "k8s_pod"), qtMaxNameRunes)
	key := truncateRunes(a.str("attr_key", "attribute_key"), qtMaxNameRunes)
	val := truncateRunes(a.str("attr_value", "attribute_value"), qtMaxNameRunes)
	switch {
	case key != "" && val != "":
		if err := chstore.ValidateFilters([]chstore.FilterExpr{{Key: key, Op: "=", Values: []string{val}}}); err != nil {
			warnings = append(warnings, fmt.Sprintf("attr_key %q geçersiz (%v) — yok sayıldı", key, err))
		} else {
			s.AttrKey, s.AttrValue = key, val
		}
	case key != "" || val != "":
		warnings = append(warnings, "attr_key ve attr_value birlikte verilmeli — attribute süzgeci yok sayıldı")
	}
	if raw := a.str("http_status", "http_status_code", "http_code"); raw != "" {
		if norm, ok := qtNormHTTPStatus(raw); ok {
			s.HTTPStatus = norm
		} else {
			warnings = append(warnings, fmt.Sprintf("http_status %q geçersiz (ör. 500, 4xx, 5xx) — yok sayıldı", raw))
		}
	}
	return s, warnings
}

// qtNormHTTPStatus — SAF: "500" → "500"; "5xx"/"5XX"/"5**" → "5xx".
// Kod 100..599, sınıf 1..5.
func qtNormHTTPStatus(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if len(v) != 3 || v[0] < '1' || v[0] > '5' {
		return "", false
	}
	if tail := v[1:]; tail == "xx" || tail == "**" {
		return v[:1] + "xx", true
	}
	if v[1] < '0' || v[1] > '9' || v[2] < '0' || v[2] > '9' {
		return "", false
	}
	return v, true
}

// qtHTTPStatusFilters — SAF: normalize değer → tipli http_status kolonu
// süzgeci (tam kod: eşitlik; sınıf: [N00, N+1 00) aralığı).
func qtHTTPStatusFilters(norm string) []chstore.FilterExpr {
	if norm == "" {
		return nil
	}
	if strings.HasSuffix(norm, "xx") {
		lo := int(norm[0]-'0') * 100
		return []chstore.FilterExpr{
			{Key: qtHTTPStatusKey, Op: ">=", Values: []string{strconv.Itoa(lo)}},
			{Key: qtHTTPStatusKey, Op: "<", Values: []string{strconv.Itoa(lo + 100)}},
		}
	}
	return []chstore.FilterExpr{{Key: qtHTTPStatusKey, Op: "=", Values: []string{norm}}}
}

// filters — SAF: sabit sıra pod → attribute → HTTP durumu. Boş girdi = nil
// (parametresiz çağrının süzgeç listesi değişmez).
func (s qtStructFilters) filters() []chstore.FilterExpr {
	var out []chstore.FilterExpr
	if s.Pod != "" {
		out = append(out, chstore.FilterExpr{Key: qtPodKey, Op: "=", Values: []string{s.Pod}})
	}
	if s.AttrKey != "" && s.AttrValue != "" {
		out = append(out, chstore.FilterExpr{Key: s.AttrKey, Op: "=", Values: []string{s.AttrValue}})
	}
	return append(out, qtHTTPStatusFilters(s.HTTPStatus)...)
}

// echo — normalize isteğe yalnız dolu alanları yazar (kanıt href'i bunları okur).
func (s qtStructFilters) echo(req map[string]any) {
	if s.Pod != "" {
		req["pod"] = s.Pod
	}
	if s.AttrKey != "" {
		req["attr_key"], req["attr_value"] = s.AttrKey, s.AttrValue
	}
	if s.HTTPStatus != "" {
		req["http_status"] = s.HTTPStatus
	}
}

func (s qtStructFilters) attrText() string {
	if s.AttrKey == "" {
		return ""
	}
	return s.AttrKey + "=" + s.AttrValue
}

// qtReqStructFilters — normalize istekten süzgeçler (EvidenceHref: link
// aracın uyguladığı süzgecin AYNISINI taşır).
func qtReqStructFilters(req map[string]any) []chstore.FilterExpr {
	s := qtStructFilters{Pod: reqString(req, "pod")}
	if k, v := reqString(req, "attr_key"), reqString(req, "attr_value"); k != "" && v != "" {
		s.AttrKey, s.AttrValue = k, v
	}
	if norm, ok := qtNormHTTPStatus(reqString(req, "http_status")); ok {
		s.HTTPStatus = norm
	}
	return s.filters()
}

// ── boş sonuç açıklaması ───────────────────────────────────────────────

type qtEmptyExplain struct {
	hint          string
	candidates    []string
	candidatesFor string // "service" | "operation"
	queries       []string
}

// qtExplainEmpty — boş sonucun nedeni. Servis toplamı zaten okunduysa
// "N span var ama süzgece uyan yok" / "hiç trace yok" ayrımı (ek sorgu yok).
// Ad katalogda yoksa ≤5 aday: servis kataloğu (service_summary_5m ∪ metrik
// servis adları) ve list_operations'ın operation_summary_5m kataloğu. Aday
// yalnız önerilir; yeniden sorgu atılmaz. Katalog tavanı doluysa (ad sayfanın
// dışında kalmış olabilir) "katalogda yok" denmez.
func qtExplainEmpty(ctx context.Context, b qtBackends, service, operation string, translated bool, summary *qtSummary) qtEmptyExplain {
	var e qtEmptyExplain
	if service == "" {
		return e
	}
	if (summary == nil || summary.Spans == 0) && b.services != nil {
		names, err := b.services(ctx)
		e.queries = append(e.queries, fmt.Sprintf("-- adaylar: ListServiceNames[service_summary_5m] + metrik servis adları LIMIT %d", serviceCatalogueMax))
		if err == nil && len(names) > 0 && len(names) < serviceCatalogueMax && !qtHasExact(names, service) {
			e.candidates = NearNames(service, names, qtMaxCandidates)
			if len(e.candidates) == 0 {
				e.hint = "; servis adı katalogda yok (list_services ile tam adı bul)"
				return e
			}
			e.candidatesFor = "service"
			e.hint = "; servis adı katalogda yok — şunu mu demek istedin: " + strings.Join(e.candidates, ", ") + " (yeniden sorgulanmadı)"
			return e
		}
	}
	if summary != nil {
		if summary.Spans > 0 {
			e.hint = fmt.Sprintf("; serviste bu pencerede %d span var ama süzgece uyan trace yok", summary.Spans)
		} else {
			e.hint = "; serviste bu pencerede hiç trace yok"
		}
	}
	if operation == "" || translated || b.opNames == nil {
		return e
	}
	ops, err := b.opNames(ctx, service)
	e.queries = append(e.queries, fmt.Sprintf("-- adaylar: ListOperationNames[operation_summary_5m] WHERE service_name = %s ORDER BY name LIMIT %d", sqlQuote(service), qtOpCatalogMax))
	if err != nil || qtHasExact(ops, operation) {
		return e
	}
	if c := NearNames(operation, ops, qtMaxCandidates); len(c) > 0 {
		e.candidates, e.candidatesFor = c, "operation"
		e.hint += "; operasyon adı bu serviste yok — şunu mu demek istedin: " + strings.Join(c, ", ") + " (yeniden sorgulanmadı)"
	}
	return e
}

func qtHasExact(names []string, n string) bool {
	for _, x := range names {
		if x == n {
			return true
		}
	}
	return false
}
