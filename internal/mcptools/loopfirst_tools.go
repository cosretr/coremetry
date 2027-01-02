package mcptools

// loopfirst_tools.go — v0.10.2497 (docs/cosre/loop-first-audit.md Bölüm 3,
// dilim 3): döngü-önce sohbet kataloğunun TANIMLARI.
//
// Audit tablosu 49 guided rotayı en çok 12 sohbet aracına indirir. Beşi
// kayıt defterinde zaten var (resolve_entity, find_traces, explain_trace,
// search_logs, search_knowledge); yedisi burada tanımlanır ve mevcut guided
// demet kurucularını SARAR: yürütücüler api paketindedir
// (api/chat_loopfirst_tools.go), burada yalnız ad, açıklama ve şema durur
// (read_stored_result emsali, stored_result_tool.go).
//
// Bu araçlar kayıt defterine (ToolList) GİRMEZ: dış MCP sunucusu (Register),
// v1 sohbeti (ChatToolList) ve v2 görünümü (V2ToolList) onları görmez; mevcut
// katalog pinleri ve altın dosyalar değişmez. Yalnız döngü-önce turun listesi
// (LoopFirstCatalog) onları taşır.
//
// Tavan (audit ratchet'i): en çok 12 araç ve 12.288 B; sayım tanımı
// CatalogSize (api/chat_loop_catalog.go ile aynı). Pin api tarafındadır
// (gerçek spec listesi üzerinde, iki açıklama görünümünde).

import (
	"context"
	"time"

	"github.com/cilcenk/coremetry/internal/mcp"
)

// Yeni yedi aracın adları.
const (
	LFServiceHealthName  = "service_health"
	LFTeamOverviewName   = "team_overview"
	LFProblemsName       = "problems"
	LFTopErrorsName      = "top_errors"
	LFMetricChartName    = "metric_chart"
	LFCompareWindowsName = "compare_windows"
	LFDependenciesName   = "dependencies"
)

// Katalog tavanı (audit Bölüm 3 ve "Dilim planı" satır 3). v0.10.2583:
// 12288 → 13312 B — search_logs pod / order / match / exclude ve
// find_traces pod argümanları (prod eval detay soruları) 12 KiB'ı aştı; tavan
// aşılınca loopFirstOffer araç DÜŞÜRÜR. Operatör: araçlar iyileşsin
// (2026-12-06), prod'da token tek başına maliyet değil (2026-11-30).
const (
	LoopFirstMaxTools = 12
	LoopFirstMaxBytes = 13312
)

// Pencere sınırları: 5 dakikalık ön-toplam tabanı, 7 gün tavanı.
const (
	lfDefaultRangeS = 3600
	lfMinRangeS     = 300
	lfMaxRangeS     = 604800
)

// loopFirstOrder — audit tablosunun sırası (modelin gördüğü sıra).
var loopFirstOrder = []string{
	"resolve_entity", LFServiceHealthName, LFTeamOverviewName, LFProblemsName, LFTopErrorsName,
	FindTracesName, ExplainTraceName, SearchLogsV2Name,
	LFMetricChartName, LFCompareWindowsName, LFDependenciesName, "search_knowledge",
}

// LoopFirstOrder — sıranın kopyası.
func LoopFirstOrder() []string { return append([]string(nil), loopFirstOrder...) }

// LoopFirstNewNames — yalnız bu dosyada tanımlanan yedi ad (tablo sırasıyla).
func LoopFirstNewNames() []string {
	return []string{LFServiceHealthName, LFTeamOverviewName, LFProblemsName, LFTopErrorsName,
		LFMetricChartName, LFCompareWindowsName, LFDependenciesName}
}

// Kapalı değer kümeleri (şema enum'u ve api doğrulaması aynı dilimi okur).
var (
	LFServiceAspects  = []string{"general", "pods", "database", "messaging", "resources", "checklist", "report"}
	LFTeamViews       = []string{"services", "problems", "exceptions", "top_errors"}
	LFProblemViews    = []string{"open", "root_cause", "window_events"}
	LFErrorBreakdowns = []string{"services", "operations", "exceptions", "status", "db_users", "log_patterns"} // v0.10.2587 — status: HTTP kod × route × pod (VM)
	LFMetricFamilies  = []string{"jvm_heap", "jvm_gc", "cpu", "memory", "threads", "db_pool", "kafka_lag", "http_5xx", "http_rps", "http_p99", "http_p95", "error_rate"}
	LFMetricGroupBys  = []string{"env", "pod"}
	LFBaselines       = []string{"previous", "yesterday", "last_week", "deploy"}
	LFDependencyViews = []string{"topology", "outbound", "fanout", "call_period", "trace_topology"}
)

// Argüman yapıları (api yürütücüleri bunları çözer; şema birebir aynası).
type LFServiceHealthArgs struct {
	Service string   `json:"service"`
	Others  []string `json:"others,omitempty"`
	Aspect  string   `json:"aspect,omitempty"`
	Env     string   `json:"env,omitempty"`
	RangeS  int      `json:"range_s,omitempty"`
}

type LFTeamOverviewArgs struct {
	Team   string `json:"team,omitempty"`
	View   string `json:"view,omitempty"`
	Env    string `json:"env,omitempty"`
	RangeS int    `json:"range_s,omitempty"`
}

type LFProblemsArgs struct {
	Service string `json:"service,omitempty"`
	View    string `json:"view,omitempty"`
	Env     string `json:"env,omitempty"`
	RangeS  int    `json:"range_s,omitempty"`
}

type LFTopErrorsArgs struct {
	Service   string `json:"service,omitempty"`
	Breakdown string `json:"breakdown,omitempty"`
	// Exception — tek exception grubunun detayı (breakdown=exceptions'ın
	// verdiği tip adı aynen; service zorunlu).
	Exception string `json:"exception,omitempty"`
	// Contains — span hata mesajında (status_msg, exception tip / mesajı) harf
	// duyarsız metin araması; service boş = kapsam kuralları (api).
	Contains string `json:"contains,omitempty"`
	// Database / DBUser — breakdown=db_users (api/chat_db_users.go).
	Database string `json:"database,omitempty"`
	DBUser   string `json:"db_user,omitempty"`
	RangeS   int    `json:"range_s,omitempty"`
}

type LFMetricChartArgs struct {
	Service string `json:"service,omitempty"`
	// Others — aynı grafikte karşılaştırılacak öteki servisler.
	Others  []string `json:"others,omitempty"`
	Metric  string   `json:"metric,omitempty"`
	PromQL  string   `json:"promql,omitempty"`
	GroupBy string   `json:"group_by,omitempty"`
	Env     string   `json:"env,omitempty"`
	RangeS  int      `json:"range_s,omitempty"`
}

type LFCompareWindowsArgs struct {
	Service  string `json:"service"`
	Baseline string `json:"baseline,omitempty"`
	Env      string `json:"env,omitempty"`
	RangeS   int    `json:"range_s,omitempty"`
}

type LFDependenciesArgs struct {
	Service string `json:"service"`
	View    string `json:"view,omitempty"`
	Target  string `json:"target,omitempty"`
	Then    string `json:"then,omitempty"`
	Env     string `json:"env,omitempty"`
	RangeS  int    `json:"range_s,omitempty"`
}

// LFExplainTraceArgs — explain_trace'in döngü-önce görünümü: trace kimliği
// yanında span ya da istek kimliği de kabul eder (tablonun emdiği span_by_id
// ve request_id rotaları; kayıt defterindeki araç yalnız trace_id alır).
type LFExplainTraceArgs struct {
	TraceID   string   `json:"trace_id,omitempty"`
	SpanID    string   `json:"span_id,omitempty"`
	RequestID string   `json:"request_id,omitempty"`
	Services  []string `json:"services,omitempty"`
	RangeS    int      `json:"range_s,omitempty"`
}

// LFRangeS — SAF: pencere (sn); 0 / eksi → varsayılan, sınırlar kırpılır.
func LFRangeS(v int) int {
	switch {
	case v <= 0:
		return lfDefaultRangeS
	case v < lfMinRangeS:
		return lfMinRangeS
	case v > lfMaxRangeS:
		return lfMaxRangeS
	}
	return v
}

// LoopFirstWindow — araçların ortak penceresi: sohbetin zaman çıpası (varsa)
// rangeWindow ile aynı kuralla uygulanır.
func LoopFirstWindow(ctx context.Context, rangeS int) (from, to time.Time) {
	return rangeWindow(ctx, rangeS)
}

func lfStr(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func lfEnum(vals []string, desc string) map[string]any {
	return map[string]any{"type": "string", "enum": vals, "description": desc}
}

func lfRange() map[string]any {
	return map[string]any{"type": "integer", "minimum": 0, "maximum": lfMaxRangeS, "description": "Seconds back. Default 3600."}
}

func lfObject(required []string, props map[string]any) map[string]any {
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

const lfServiceDesc = "Exact service name (from resolve_entity)."

// LoopFirstNewTools — yedi yeni araç, tablo sırasıyla. h adına göre yürütücüyü
// verir (api doldurur); nil dönen ad atlanır.
func LoopFirstNewTools(h func(name string) mcp.ToolHandler) []mcp.Tool {
	defs := []mcp.Tool{
		{
			Name: LFServiceHealthName,
			ShortDescription: "Servisin sağlığı: RED, sapmalar, açık problem, hatalı trace ve hata logu. aspect ile pod, veritabanı, mesajlaşma, kaynak, kontrol listesi ya da rapor. " +
				"telemetry=none ise servis bu pencerede veri göndermiyor (sağlıklı demek değildir).",
			WhenToUse: "Health of one named service, or up to five side by side (others).",
			WhenNot:   "A whole team or the fleet; use team_overview or top_errors.",
			InputSchema: lfObject([]string{"service"}, map[string]any{
				"service": lfStr(lfServiceDesc),
				"others":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 4, "description": "Side-by-side services (aspect general)."},
				"aspect":  lfEnum(LFServiceAspects, "Default general."),
				"env":     lfStr("Empty = all."),
				"range_s": lfRange(),
			}),
		},
		{
			Name: LFTeamOverviewName,
			ShortDescription: "Bir takımın servisleri: sağlık, açık problemler, exception grupları ya da en çok hata verenler. " +
				"team boşsa çağıranın takımı (sunucu çözer); takım bilinmiyorsa hata döner, kullanıcıya sor.",
			WhenToUse: "'My services', 'my team's problems', or a named team's services.",
			WhenNot:   "One named service; use service_health.",
			InputSchema: lfObject(nil, map[string]any{
				"team":    lfStr("Team name. Empty = the caller's own team."),
				"view":    lfEnum(LFTeamViews, "Default services."),
				"env":     lfStr("Empty = all."),
				"range_s": lfRange(),
			}),
		},
		{
			Name: LFProblemsName,
			ShortDescription: "Açık problemler (kimlik, öncelik, servis, neden), kök neden kanıtı ya da penceredeki olayların özeti. " +
				"Liste boşsa açık problem yoktur; bunu söyle.",
			WhenToUse: "Open problems, 'why is it failing' root cause, or what happened in a window (shift summary).",
			WhenNot:   "Ranking services or operations by errors; use top_errors.",
			InputSchema: lfObject(nil, map[string]any{
				"service": lfStr("Exact service name. Empty = all services."),
				"view":    lfEnum(LFProblemViews, "Default open."),
				"env":     lfStr("Empty = all."),
				"range_s": lfRange(),
			}),
		},
		{
			Name: LFTopErrorsName,
			ShortDescription: "Hata sıralaması: servis, operasyon, exception grubu, HTTP kod × route × pod, veritabanı kullanıcısı, log deseni. " +
				"exception=<ad> grubu açar; contains=<metin> hata mesajı arar.",
			WhenToUse: "'Which service / operation / exception fails most', '4xx rate', 'pod with most 500s'. " +
				"'Any X error / timeout, since when': contains=<keyword> before logs. " +
				"Who connects to a database: db_users. Analyse logs: log_patterns.",
			WhenNot: "Individual failing requests; use find_traces.",
			InputSchema: lfObject(nil, map[string]any{
				"service":   lfStr("Exact service name; needed except services, contains. Empty = fleet."),
				"breakdown": lfEnum(LFErrorBreakdowns, "Default services, or operations with service."),
				"exception": lfStr("Group name from breakdown=exceptions."),
				"contains":  lfStr("Keyword or code (ORA-nnnnn) in error messages."),
				"database":  lfStr("For db_users."),
				"db_user":   lfStr("One database user."),
				"range_s":   lfRange(),
			}),
		},
		{
			Name:             LFMetricChartName,
			ShortDescription: "Metrik grafiği ve sayıları (en az, ortalama, tepe, son). Grafiği sunucu çizer; sen yalnız sayıları yorumla.",
			WhenToUse:        "Any metric or error rate chart, or a PromQL the user pasted.",
			WhenNot:          "A service's overall health; use service_health.",
			InputSchema: lfObject(nil, map[string]any{
				"service":  lfStr(lfServiceDesc),
				"others":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 4, "description": "Same-chart services."},
				"metric":   lfEnum(LFMetricFamilies, "Omit only with promql. Failure rate = error_rate."),
				"promql":   lfStr("PromQL exactly as pasted; never write one."),
				"group_by": lfEnum(LFMetricGroupBys, "Breakdown."),
				"env":      lfStr("Empty = all."),
				"range_s":  lfRange(),
			}),
		},
		{
			Name:             LFCompareWindowsName,
			ShortDescription: "Servisin iki penceresini kıyaslar (RED farkı) ya da son deploy'un öncesi ile sonrasını verir.",
			WhenToUse:        "'Compared to yesterday / last week / before the deploy'.",
			WhenNot:          "A single window; use service_health.",
			InputSchema: lfObject([]string{"service"}, map[string]any{
				"service":  lfStr(lfServiceDesc),
				"baseline": lfEnum(LFBaselines, "previous = the window just before; deploy = around the last deploy. Default previous."),
				"env":      lfStr("Empty = all."),
				"range_s":  lfRange(),
			}),
		},
		{
			Name:             LFDependenciesName,
			ShortDescription: "Servisin bağımlılıkları: topoloji komşuları, bir dış hedefe giden çağrı, a→b→c yayılımı ya da iki düğüm arasındaki çağrı periyodu.",
			WhenToUse:        "'Who calls whom', calls to an external host or path, call frequency between two nodes.",
			WhenNot:          "The spans of one request; use explain_trace.",
			InputSchema: lfObject(nil, map[string]any{
				"service": lfStr(lfServiceDesc + " Required, except outbound without target."),
				"view":    lfEnum(LFDependencyViews, "Default topology."),
				"target":  lfStr("outbound: URL path (starts with /) or exact host; empty = all external hosts ranked by errors. fanout, call_period: the called service or node. trace_topology: operation or trace ID; draws one sample trace."),
				"then":    lfStr("fanout only: the third node."),
				"env":     lfStr("Empty = all."),
				"range_s": lfRange(),
			}),
		},
	}
	out := make([]mcp.Tool, 0, len(defs))
	for _, t := range defs {
		t.Handler = h(t.Name)
		if t.Handler == nil {
			continue
		}
		t.Description = t.ShortDescription // dış MCP'ye hiç gitmez; tek metin
		t.MinRole = ""                     // sarılan guided rotalar rol kapısı taşımaz
		out = append(out, t)
	}
	return out
}

// LoopFirstExplainTrace — explain_trace'in döngü-önce görünümü: kayıt
// defterindeki aracın (base) adı, rolü ve trace gövdesi aynen; şema span ve
// istek kimliğini de alır, yürütücü api'nin sarmalayıcısıdır.
func LoopFirstExplainTrace(base mcp.Tool, h mcp.ToolHandler) mcp.Tool {
	t := base
	t.ShortDescription = base.ShortDescription + " Tek kimlik ver: trace_id, span_id ya da request_id; span ve istek kimliğini sunucu trace'e çevirir."
	t.InputSchema = lfObject(nil, map[string]any{
		"trace_id":   lfStr("32-char hex trace ID."),
		"span_id":    lfStr("16-char hex span ID; searched within range_s."),
		"request_id": lfStr("Structured request ID exactly as pasted."),
		"services":   servicesSchema("Used only to mark which of them the trace touches."),
		"range_s":    lfRange(),
	})
	t.Handler = h
	return t
}

// LoopFirstCatalog — döngü-önce turun yerli listesi (SAF): `chat` bugünkü v2
// sohbet listesidir (rol ve araç seti süzgeçlerinden geçmiş); beş mevcut araç
// oradan ADIYLA alınır (süzülmüşse o tur da yoktur), yedi yeni araç `added`
// içinden. Sıra tablo sırasıdır. explain != nil ise explain_trace onun
// döndürdüğü görünümle değişir.
func LoopFirstCatalog(chat, added []mcp.Tool, explain func(base mcp.Tool) mcp.Tool) []mcp.Tool {
	by := make(map[string]mcp.Tool, len(chat)+len(added))
	for _, t := range chat {
		by[t.Name] = t
	}
	for _, t := range added {
		by[t.Name] = t
	}
	out := make([]mcp.Tool, 0, len(loopFirstOrder))
	for _, n := range loopFirstOrder {
		t, ok := by[n]
		if !ok {
			continue
		}
		if n == ExplainTraceName && explain != nil {
			t = explain(t)
		}
		out = append(out, t)
	}
	return out
}

// LoopFirstNames — döngü-önce tablosunun adları, tablo sırasıyla (kopya).
func LoopFirstNames() []string { return append([]string(nil), loopFirstOrder...) }

// IsLoopFirstTool — ad döngü-önce tablosunda mı (SAF).
func IsLoopFirstTool(name string) bool {
	for _, n := range loopFirstOrder {
		if n == name {
			return true
		}
	}
	return false
}
