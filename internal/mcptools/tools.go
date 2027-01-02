// Package mcptools wires Coremetry's telemetry surfaces as MCP
// tools (v0.6.5). Lives in its own package — not inside `mcp` —
// so the protocol layer stays storage-agnostic and we don't risk
// a chstore↔mcp import dance.
//
// Each tool closes over a Deps struct containing the chstore +
// logstore handles. Register(srv, deps) is called once at boot
// after the MCP server is constructed, before SetMCP is called
// on the api.Server.
//
// Design choices:
//
//   - Args are decoded into a typed struct per tool. JSON Schema
//     in the registration matches that struct field-for-field so
//     a Claude Desktop-style inspector renders the right form.
//
//   - Time windows are expressed as `range_s` (seconds back from
//     now) instead of from/to nanoseconds. LLMs are notoriously
//     bad at constructing big nanosecond integers; "give me the
//     last 30 minutes" → range_s=1800 is a much more reliable
//     prompt for them than two unix-nano timestamps.
//
//   - Every tool caps Limit at a tool-specific sane default. The
//     LLM can ask for 10 or 100 but not 10000 — context windows
//     are precious and an oversized list_problems response
//     trashes downstream reasoning. Server-side cap is the
//     backstop.
//
//   - Errors are returned as Go errors; the mcp package wraps
//     them into MCP isError=true content. No need to format
//     them here.
//
//   - Yetki (v0.9.1136, AI Faz 3.1): her tool mcp.Tool.MinRole
//     taşır ve BUGÜN 24'ünün tamamı "" (viewer tabanı) — hepsi
//     salt-okunur ve hepsinin REST eşi viewer'a açık. Tek sapma
//     list_anomalies↔GET /api/anomalies/active idi (REST editor,
//     tool kapısız); A7 kararıyla REST viewer'a indi, tool ""
//     kaldı — sapma sıfır. read_source_code v0.10.1050'de editor'dü;
//     v0.10.1052 (operatör: viewer'lara da açılsın) "" — istisna yok
//     (SourceCodeMinRole; sohbet-yalnız, REST eşi yok, token'a sunulmaz).
//     YENİ TOOL EKLERKEN: REST eşinin kapısına bak. auth.RequireRole
//     /RequireAnyRole ile sarılıysa MinRole'ü aynı role AYARLA;
//     yazma tool'u eklenirse (bu tasarımda yok) MinRole en az
//     "editor" + audit satırı şart. Zorlama api/mcp_gate.go'daki
//     kapıdadır; buradaki alan tek gerçek kaynak olduğu için MCP
//     dispatch'i ve in-app sohbet spec listesi ayrışamaz.
//
//   - Kompakt görünüm (v0.9.1230): her tool AYRICA bir
//     mcp.Tool.ShortDescription taşır — 2-3 cümlelik TÜRKÇE sözleşme.
//     Aynı kayıt defterinin iki tüketicisinin bağlam bütçesi zıt: dış
//     MCP istemcisi kataloğu bir kez okur (tam İngilizce metni görür,
//     tools/list DEĞİŞMEDİ), in-app sohbetteki gemma4 ise onu HER TUR
//     yeniden yutuyordu — ölçüm: 33 tool = 24.268 B açıklama +
//     17.672 B şema, döngü 5 tura kadar. Sohbet yolu artık
//     ChatDescription()'ı okur (kompakt toplam 5.671 B).
//     YENİ TOOL EKLERKEN: kompakt metni de yaz — ikisi aynı literal'de
//     yan yana durur ve short_desc_test.go boş bırakılmasına izin
//     vermez. Şemalar bilinçli olarak KISALTILMAZ: arg adı/varsayılanı
//     doğru çağrının koşulu, orada kazanılan bayt yanlış argümanla
//     harcanan bir tura değmez.
//
// Tool catalogue (84 tools · 12 toolsets — 2026-12-29 — 83 → 84: db_table_usage.go (tablo adı → uygulama / bağlantı / çağrı sayısı; salt okuma, YALNIZ dış MCP); v0.10.2540 — 82 → 83: repo_overview.go (kod turunun depo özeti; koşullu, YALNIZ sohbet — dış MCP'de yok); v0.10.2465 — 81 → 82: traces_search.go (çıplak değer → cluster/env/namespace çözümü + Traces toplamları + deep link; salt okuma, sohbet + MCP); v0.10.2453 — 80 → 81: dependency_path.go (çok-atlamalı bağımlılık yolu, taban kıyası, olası kaynak; salt okuma, sohbet + MCP); v0.10.2449 — 75 → 80: endpoint_lookup.go, trace_where.go, repo_lookup.go, flow_tools.go messaging_flow + downstream_calls (endpoint / trace-nerede / repo / Kafka / aşağı bağımlılık soruları; salt okuma, sohbet + MCP); CoSRE faz D — 74 → 75: compare_baseline.go (yalnız-MV taban kıyası + grafik bloğu; salt okuma, sohbet + MCP); v0.10.1434: kaynak bazlı gruplama + operatör aç/kapa
// toolset.go'da, sayı DEĞİŞMEDİ; v0.10.1284 — 73 → 74: log_spike.go explain_log_spike (AI SRE Faz 1a,
// log artışını ne açıklıyor: tepe tespiti + önceki pencereyle pod / seviye / desen payı kıyası; salt okuma, sohbet + MCP);
// v0.10.1276 — 72 → 73: service_sweep.go service_health_sweep (CoSRE adım 7,
// servisin pod / operasyon / fonksiyon / JVM taraması + sorunluların logları, tek bileşik çağrı; salt okuma, sohbet + MCP);
// v0.10.1275 — 71 → 72: pivot_trace.go pivot_from_trace (CoSRE adım 6,
// trace → pod → JVM → log + playbook, tek deterministik bileşik çağrı, hop başına kanıt; salt okuma, sohbet + MCP);
// v0.10.1271 — 68 → 71: query_metrics.go / query_traces.go /
// query_logs.go (CoSRE adım 2, aile/enum tabanlı, kanıt zarflı; sohbet + MCP, salt okuma);
// v0.10.1208 — 67 → 68: search_code.go, koşullu + yalnız sohbet; v0.10.1207 — 66 → 67: business_code.go resolve_business_code, salt okuma; v0.10.1189 — 65 → 66: similar_incidents.go, vaka hafızası (onaylı önce), salt okuma; v0.10.1133 — 64 → 65: oracle_operation.go resolve_oracle_operation, salt okuma, sohbette yalnız etkin Oracle kaynağı varken; v0.10.1122 — 62 → 64: wiki_tools.go search_wiki / read_wiki_page, yalnız uygulama içi sohbet ve yalnız wiki bilgisi açık + DevOps bağlıyken; v0.10.1050 — 61 → 62: source_code.go read_source_code, yalnız uygulama içi sohbet ve yalnız DevOps bağlıyken; v0.10.993 — 60 → 61: bubble_up.go, yalnız dış MCP; v0.10.944 — 57 → 60: logs_tools.go list_log_fields, metrics_tools.go list_metric_labels, compare_periods.go; search_logs / query_metric / get_trace yeni dosyalarında; v0.10.809 — 56 → 57: product_guide.go; v0.10.559 — 54 → 56: knowledge_tools.go get_runbook / search_knowledge; v0.10.556 — 52 → 54: signal_tools.go log_patterns / cluster_metric; v0.10.555 — 48 → 52: problem_tools.go get_problem / get_correlation_evidence / similar_problems / get_capabilities; v0.10.545 — 47 → 48: list_deployments.go; v0.10.478 — 44 → 47: context_tools.go; v0.10.475 — 43 → 44: build_link.go; v0.10.474 — 42 → 43: trace_stats.go; v0.10.472 — 40 → 42: attr_discovery.go; v0.10.469 — 39 → 40: resolve_entity.go; v0.10.468 — 36 → 39: entity_catalog.go list_namespaces / list_workloads / list_pods; sayım v0.9.1050'de düzeltildi — blok
// v0.6.5'te kalmıştı, get_problem_root_cause/render_chart sayılmıyordu;
// v0.9.1227'de get_operation_health ile 33; v0.9.1233'te
// get_exception_samples ile 34; v0.9.1244'te list_teams +
// get_team_services ile 36; v0.9.1141'ta beş keşif
// tool'uyla 19 → 24; v0.9.1142'de
// find_trace_by_request_id ile 25; v0.9.1146'da üç analiz tool'uyla 28;
// v0.9.1147'de dört guided-parite tool'uyla 32):
//   - list_services
//   - service_health_sweep (v0.10.1276, service_sweep.go — pod/operasyon/fonksiyon/JVM taraması + sorunluların logları)
//   - get_service_health
//   - get_operation_health (v0.9.1227 — endpoint-bazlı RED, spanmetrics_1m)
//   - list_problems
//   - get_problem_root_cause (v0.9.160)
//   - get_problem / get_correlation_evidence / similar_problems / get_capabilities (v0.10.555, problem_tools.go)
//   - log_patterns / cluster_metric (v0.10.556, signal_tools.go)
//   - get_runbook / search_knowledge (v0.10.559, knowledge_tools.go)
//   - list_anomalies
//   - search_logs
//   - get_trace
//   - search_traces (v0.9.1087 — id'siz giriş, zincirin ilk halkası)
//   - list_slo_status (v0.9.1089 — durum + deterministik yörünge)
//   - query_metric
//   - list_metric_names (v0.9.1090 — query_metric'in eşi)
//   - list_exception_groups (v0.9.1091 — Exceptions sayfasının okuması)
//   - get_exception_samples (v0.9.1233 — grubun stack'i + trace pivotu;
//     zincirin ikinci yarısı, tarama penceresi GRUBUN kendi ömrü)
//   - get_correlated_changes (v0.9.1092 — MV'li "başka ne değişti")
//   - get_deploy_diff (v0.9.1092 — deploy önce/sonra RED kıyası)
//   - render_chart (v0.9.520)
//   - read_source_code (v0.10.1050 — sohbet-yalnız, koşullu; source_code.go)
//   - search_wiki / read_wiki_page (v0.10.1122 — sohbet-yalnız, koşullu; wiki_tools.go)
//   - resolve_oracle_operation (v0.10.1133 — Oracle operasyon adı → FUNCTION_CODE; oracle_operation.go)
//
// Keşif tool'ları (v0.9.1141, AI Faz 3.2 — discovery.go). Hepsi bir
// ARG'ın eşi: arg'ı kabul edip listesini vermeyen tool = kimlik
// uydurmaya davet (v0.9.1087-1092 dalgasının aynı gerekçesi):
//   - list_operations (render_chart'ın `operation` arg'ı; katalog, pencere YOK)
//   - list_environments (list_services/get_service_health/list_problems `env`)
//   - list_clusters (search_logs'un `cluster` arg'ı; 1h sabit pencere)
//   - list_deploys ("dün gece ne çıktı" + get_deploy_diff'e sürüm)
//   - find_trace_by_span (yapıştırılan 16-hex span id → trace id)
//
// Yapıştırılan KURUMSAL kimlik (v0.9.1142, find_trace_by_request_id.go):
//   - find_trace_by_request_id (sabit yapılı istek numarası → trace id;
//     pencere kimliğin İÇİNDEKİ damgadan gelir, o yüzden range_s YOK)
//
// Analiz tool'ları (v0.9.1146, AI Faz 3.3 — analysis.go). Bunlar bir
// ARG'ın değil bir SORUNUN eşi: model üçüne de cevap üretemiyordu ve
// üçü de olay anlatısının merkezinde. Hepsi mevcut okuyucuyu köprüler
// (yeni SQL yok):
//   - get_topology ("yukarımda/aşağımda ne var" — topology_edges_5m MV)
//   - get_blast_radius ("bu bozulursa kim bozulur" — service_callers_5m)
//   - get_log_histogram ("log hacmi zamanla nasıl" — severity kırılımı)
//   - explain_log_spike (v0.10.1284, log_spike.go — "bu artışı ne açıklıyor":
//     tepe + önceki pencereyle pod / seviye / desen payı; histogramın yanında)
//
// Guided-parite tool'ları (v0.9.1147, AI Faz 3.4 — guided_parity.go). D6:
// guided router 16 intent tanıyordu ve yedisinin MCP karşılığı YOKTU.
// Dördü indi ve guided AYNI veri katmanını çağırıyor (ReadX → yapısal
// veri; tool JSON'a, guided Türkçe metne çeviriyor — okumanın ikinci
// kopyası kalmadı):
//   - get_db_health ("hangi db yavaş" — db_summary_5m)
//   - get_messaging_health ("kuyruk tarafı nasıl" — messaging_summary_5m)
//   - get_pod_health ("hangi pod'un heap'i dolu" — OTel runtime)
//   - list_problem_window_events ("dün gece neler oldu" — açılan+ÇÖZÜLEN)
//
// Takım/sahiplik (v0.9.1244, team_ownership.go). D6'nın kalan üç
// intent'inden ikisi: guided sahiplik sorularını cevaplıyordu ama
// katalogda TAKIM okuyan tek bir tool yoktu, yani guided regex'lerinin
// dışına düşen her sahiplik sorusu çıkmazdı. Çözümleme guided ile ORTAK
// (TeamCatalogue / TeamServiceNames / ReadTeamServicesRED — api artık
// buradan besleniyor, iki uygulama yok):
//   - list_teams ("hangi takımlar var" — service_metadata kataloğu)
//   - get_team_services ("ödeme takımı nasıl" — takımın servisleri + RED)
//
// KİMLİK KAPSAM DIŞI: "benim servislerim" guided'da (CallMeta → users →
// User.Team) çalışmaya devam ediyor; MCP'de karşılığı YOK ve bilinçli —
// cmk_ token'ı ROL taşır, kullanıcı değil. Ayrıntı team_ownership.go
// başlığında.
//
// Cross-signal pivot tools (v0.8.333, pivots.go):
//   - get_logs_for_trace
//   - pivot_from_trace (v0.10.1275, pivot_trace.go — bileşik zincir)
//   - get_exemplar_traces
//   - get_linked_traces
//   - get_metrics_for_span
//
// CoSRE Faz-2 (structured chart cards):
//   - render_chart — the model PICKS which live RED chart to show;
//     the chat server emits the deterministic ```chart``` block
//     (copilot_chat.go), the UI draws it from real telemetry.
//
// Env-awareness (v0.8.398, AI audit): list_services, get_service_health
// and list_problems accept an OPTIONAL `env` arg (deployment
// environment, spans.deploy_env — int/uat/prep style values) because
// their underlying reads already support it (GetServicesFilteredIn's
// env conjunct v0.8.385; ProblemFilter.Env service-scoped semantics
// v0.8.387). Results echo the applied env.
// v0.10.944 — search_logs (logs_tools.go) ve query_metric (metrics_tools.go)
// da isteğe bağlı env alır: backend'in alan/etiket eşlemesiyle uygulanır ya
// da uygulanamazsa notla partial raporlanır (asla sessizce düşmez);
// compare_periods env alır ve servis birden çok ortamdaysa ZORUNLU tutar.
// list_anomalies ile kimlik-çapalı get_trace/pivot araçları BİLEREK env'siz
// kalır — sessiz yarım destek yok.
//
// v0.9.1141 — keşif tool'larında env kararı tool başına gözden geçirildi:
// list_environments/list_clusters env boyutunun KENDİSİNİ listeler (arg
// alamaz); list_operations'ın okuması operation_summary_5m'dir ve o MV'de
// deploy_env YOK (operationsUseMV env'i görünce MV'yi diskalifiye eder) →
// env arg'ı yok; list_deploys'un deploy işaretçileri env taşımıyor;
// find_trace_by_span id-çapalı. Gerekçeler discovery.go başlığında.
package mcptools

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/cilcenk/coremetry/internal/ai/modelcaps"
	"github.com/cilcenk/coremetry/internal/anomaly"
	"github.com/cilcenk/coremetry/internal/chstore"
	"github.com/cilcenk/coremetry/internal/entity"
	"github.com/cilcenk/coremetry/internal/logstore"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/runtimesig"
)

// Deps bundles the data-access handles concrete tools close over.
// Kept here (rather than passed through Register) so test setups
// can construct a Deps with mocks for just the surfaces under
// test instead of building a full chstore.
type Deps struct {
	Store    *chstore.Store
	LogStore logstore.Store
	// ReadTrace — kimlikle trace okuması, trace sayfası ve ✨ Açıkla ile AYNI
	// çözüm (Tempo → ClickHouse; trace_read.go). nil → yalnız Store.
	ReadTrace TraceReader
	// TraceWindow — v0.10.895 (operatör: CoSRE 36 saatlik trace'in logunu
	// bulamadı): get_logs_for_trace penceresini TRACE'İN KENDİ zamanına
	// oturtur (Trace › Logs sekmesinin traceLogWindow'u gibi). nil → Store.
	// TraceWindow; o da yoksa sohbet çıpasından geriye range_s (eski davranış).
	TraceWindow func(ctx context.Context, traceID string) (lo, hi time.Time, ok bool)
	// RuntimePods — v0.10.374 (VM dilim 3c): JVM heap / GC pod reads;
	// nil → Store. api.mcpDeps hands metricsrc Resolver.RuntimePods (v0.10.1270) so a
	// VictoriaMetrics-primary install's pod-health tool is not empty.
	RuntimePods chstore.RuntimePodReader
	// RuntimeSignals — 2026-11-21: servisin runtime raporu (tespit + .NET sinyalleri;
	// runtime_signals.go). nil = tarama eski JVM halkasını koşar.
	RuntimeSignals RuntimeSignalsFunc
	// DownstreamRED — follow-up 2026-11-21: hedef başına giden çağrı RED'i (VM
	// HTTP client histogramı, örnekleme öncesi tam sayım; downstream_red.go).
	// nil = CoSRE bağımlılık adımı yalnız topoloji okur.
	DownstreamRED func(ctx context.Context, service string, from, to time.Time) (runtimesig.DownstreamReport, error)
	// MetricServiceNames — v0.10.2451: VictoriaMetrics RED'i olan servis adları
	// (api filo sıralaması, 60 sn önbellek, son 24 sa). Servis çözümü span
	// kataloğuyla BİRLEŞTİRİR — span'i olmayan (tail sampling / trace'lenmeyen)
	// servis "bulunamadı" almaz. nil = yalnız span kataloğu.
	MetricServiceNames func(ctx context.Context) []string
	// Metrics — v0.9.1150. The METRIC read router (ClickHouse or an
	// external VictoriaMetrics), for the two tools whose reads the
	// operator can repoint from Settings: query_metric and
	// list_metric_names.
	//
	// A narrow OPTIONAL field rather than turning Store into an
	// interface: ~30 other tools read *chstore.Store for span-derived
	// data that has no VM equivalent and never will, so widening Store
	// would be a large mechanical change that buys nothing. See
	// MetricSource for the nil contract.
	Metrics MetricSource
	// v0.10.468 (Faz 2, F2-1) — varlık kataloğu tool'ları için: etkin Remote
	// Cluster'lar (id/ad/span değerleri) ve entity_layer bayrağı; nil = kapalı /
	// yapılandırılmamış (tool dürüst disabled döner). api/mcp_deps.go doldurur.
	Clusters      func() []ClusterRef
	EntityEnabled func() bool
	// v0.10.2225 (entity-storage-cost-note C + R1b) — pod'lar CH satırı değil:
	// api'nin entity.Resolver.Pods'u (canlı dizin, yoksa entity_seen_5m).
	// nil = pod kaynağı yok (pod listeleri boş döner).
	EntityPods func(ctx context.Context, cid string, q entity.PodQuery, at time.Time) ([]entity.ResolvedPod, error)
	// v0.10.478 (Faz 4, F4-1) — sohbet bağlamı kapanışları (api/chat_context.go);
	// nil = konuşma yok (dış MCP) → tool'lar dürüst hata.
	CtxGet   func(ctx context.Context) (map[string]any, error)
	CtxSet   func(ctx context.Context, patch map[string]any) (map[string]any, error)
	CtxClear func(ctx context.Context, fields []string) (map[string]any, error)
	// v0.10.555 (Faz 4a) — get_capabilities probları; nil = bilinmiyor (ilan
	// edilir). api/mcp_deps.go doldurur.
	RolloutsEnabled func() bool
	MetricsName     func() string // seam adı: "vm" | "ch"
	RAGReady        func() bool
	CopilotModel    func() string // "" = yapılandırılmamış
	// v0.10.556 (Faz 4b) — cluster_metric: Thanos sabit handler aynası; nil =
	// Thanos yok (tool disabled döner). api/mcp_deps.go mcpClusterMetrics.
	ClusterMetrics ClusterMetricReader
	// v0.10.1050 — read_source_code okuyucusu (source_code.go; api/chat_source_code.go
	// doldurur). nil = DevOps bağlantısı yok → ChatToolList aracı HİÇ sunmaz.
	SourceCode SourceCodeReader
	// v0.10.2540 — repo_overview okuyucusu (repo_overview.go; api/chat_repo_overview.go
	// doldurur). nil = DevOps bağlantısı yok → ChatToolList aracı HİÇ sunmaz.
	RepoOverview RepoOverviewReader
	// TraceNarrative — v0.10.2482: explain_trace'in anlatım eki
	// (explain_trace_narrative.go; api/mcp_trace_narrative.go). nil = ek yok.
	TraceNarrative TraceNarrativeSource
	// v0.10.1208 — search_code (search_code.go; api/chat_code_search.go). nil =
	// DevOps ya da Code Search kapalı → sohbete SUNULMAZ.
	CodeSearch CodeSearcher
	// v0.10.1122 — search_wiki / read_wiki_page okuyucusu (wiki_tools.go; api
	// doldurur). nil = wiki bilgisi kapalı ya da DevOps yok → ChatToolList
	// araçları HİÇ sunmaz; dış MCP'de hiç kayıtlı değiller (chatOnlyTools).
	Wiki WikiSource
	// v0.10.1271 — query_metrics'in aile yönlendiricisi (*metricsrc.Resolver;
	// api/mcp_deps.go doldurur). nil = Thanos/VM yok: span RED aileleri yine
	// ClickHouse'tan okunur, pod_* aileleri dürüst not_configured döner.
	MetricRouter MetricRouter
	// v0.10.1271 — Service Overview METRİK kipinin RED okuması (api
	// buildServiceMetricRED + httpMetricIdentity; api/mcp_deps.go doldurur).
	// query_metrics red/latency/throughput/errors aileleri metricsrc VM derken
	// bunu okur; nil = yok → ClickHouse span RED.
	ServiceMetricRED ServiceMetricREDReader
	// ServiceMetricREDScoped — AYNI okuma + pod kapsamı / route kırılımı
	// (query_metrics pod= / group_by=route). nil → o istekler span RED'e düşer.
	ServiceMetricREDScoped ServiceMetricREDScopedReader
	// dilim 3b (CoSRE v2) — endpoint_metrics okuması (api/copilot_endpoint_metrics.go;
	// servis RED çözümü + v0.10.1481 rota sorguları). nil = VM yok → araç skipped.
	EndpointMetricRED EndpointMetricREDReader
	// KafkaFamily — v0.10.2454: servisin Kafka istemci metriği ailesi
	// (api resolveServiceKafkaFamily, /kafka-family ile tek gövde); nil →
	// get_service_health raporunda aile "missing".
	KafkaFamily KafkaFamilyFunc
	// v0.10.1133 — resolve_oracle_operation çözümleyicisi (oracle_operation.go;
	// api/oracle_op_resolve.go doldurur). nil ya da Enabled()=false = etkin
	// Oracle kaynağı yok → sohbete SUNULMAZ; dış MCP'de araç dürüst enabled=false döner.
	OracleOps OracleOpSource
	// v0.10.1274 — env → servis üyeliği (screen_scope.go resolveEnvMembers);
	// yalnız test dikişi. nil → Store.EnvMemberServices (mcpDeps doldurmaz).
	EnvMembers func(ctx context.Context, env string) ([]string, error)
	// v0.10.1275 (CoSRE adım 6) — pivot_from_trace'in pod halkası (Thanos
	// TracePodMetrics; cluster eşlemesi GET /api/trace-pods/metrics ile aynı,
	// api/mcp_trace_pods.go). nil = Thanos yok → halka dürüst skipped.
	TracePods TracePodReader
	// v0.10.1275 — bileşik araç önbelleği (api cachedJSON: L1 → L2 + SWR +
	// singleflight). fn'in bool'u false → gövde döner ama SAKLANMAZ (kısmi
	// sonuç). nil = önbelleksiz (testler, doğrudan Deps kurulumu).
	Memo func(ctx context.Context, key string, ttl time.Duration, fn func(context.Context) (any, bool, error)) ([]byte, error)
	// InboxOpen — briefing Faz 1 (operatör kararı 2026-10-31): open_problems ve
	// list_my_services açık-konu sayısı /api/inbox çekirdeğinden okur (Service
	// şeridiyle aynı boru hattı; api/cosre_inbox_open.go). nil = araç adlı hata döner.
	InboxOpen InboxOpenReader
	// v0.10.1276 (CoSRE adım 7) — service_health_sweep'in pod bölümü (Thanos
	// PodMetrics + penceredeki restart artışı; api/mcp_service_pods.go,
	// guidedThanosPods ile aynı pod seçicisi). nil = Thanos yok → bölüm skipped.
	ServicePods ServicePodsFunc
	// v0.10.2239 (Entity S4) — query_metrics pod ailelerinin seçicisi: servisin
	// cluster'daki pod'ları entity.Resolver komşularından (tam adlar; api
	// servicePodSelector). "" = depoda pod yok → Thanos sorgulanmaz. nil = yok.
	ServicePodSelector func(ctx context.Context, service, clusterID string, at time.Time) string
	// EntityNeighbours — resolve_entity'nin yol + komşu cevabı (api
	// entityNeighboursFor). nil = entity katmanı yok → alan yazılmaz.
	EntityNeighbours func(ctx context.Context, c EntityCandidate) (*EntityNeighbours, error)
	// v0.10.1287 (AI SRE Faz 1b) — problemin kayıtlı AI SRE araştırmasının
	// özeti (get_problem `investigation`; api/mcp_deps.go sre kaydından doldurur).
	// Tip burada: sre → mcptools importu var, ters yön döngü olurdu. nil = yok.
	Investigation func(ctx context.Context, problemID string) (*InvestigationSummary, error)
	// v0.10.1293 (AI SRE Faz 4) — servisin Argo CD uygulamalarının SALT-OKUNUR
	// senkron / sağlık durumu (api/sre_argo.go: GET /api/services/{name}/gitops
	// ile AYNI kurucu, buildServiceGitOps — eşleyici tablosu ya da canlı sorgu).
	// Servis → Argo eşlemesi api katmanında; internal/sre api'yi import edemez,
	// bu dar okuma dikişi tek köprü. v0.10.1293: öneri metnine girer (geri
	// alma önerisinin "Argo: OutOfSync" eki). v0.10.1310: AYNI okuma koşu
	// başına TEK kez yapılır ve sre.Facts.Argo'ya yazılır — konfigürasyon
	// hipotezinin argo_sync kontrolü (SAF Score) ve öneri eki oradan okur;
	// tekrar (Kind=replay) koşusu bu dikişi HİÇ çağırmaz (durum "şimdi"dir,
	// as-of değil). nil = yok.
	ArgoApps func(ctx context.Context, service string) ([]ArgoAppStatus, error)
	// v0.10.2449 — repo_lookup'un api tarafı: katalog pini, Azure DevOps
	// (ResolveDryRun ile doğrulanmış depo + tarayıcı linki), Argo CD repoURL
	// (yalnız bağlıysa). nil = yalnız resource öznitelikleri okunur.
	RepoSources RepoSourcesFunc
	// v0.10.2449 — pod adı → sahibi servis(ler), entity.Resolver.PodsNamed
	// (ad öneki tahmini yok). nil = pod girişi adlandırılmış hata döner.
	// Hosts — Host'lar sayfasının okuması (list_hosts; api/chat_hosts.go).
	Hosts       func(ctx context.Context, from, to time.Time) (HostsRead, error)
	PodServices func(ctx context.Context, pod string) ([]string, error)
	// v0.10.2465 — traces_search değer çözümünün aday listeleri: span cluster
	// değerleri, değeri içeren deploy_env'ler, görülen namespace'ler (api:
	// picker okumaları, LC kolon / MV, memo'lu). nil = çözüm yalnız Remote
	// Cluster adlarıyla.
	TraceValueDims func(ctx context.Context, value string) (TraceValueDims, error)
	// v0.10.1297 (operatör 2026-10-17: model linke coremetry.io yazdı) — kurulumun
	// COREMETRY_PUBLIC_URL origin'i ("" = yapılandırılmamış). build_link yalnız bu
	// doluysa mutlak `url` döner; boşken yalnız kök-göreli `href` — host UYDURULMAZ.
	PublicURL func() string
	// v0.10.1434 (CoSRE araştırma PR 1) — operatörün kapattığı toolset adları
	// (system_settings `ai.toolsets`; api/mcp_deps.go chstore.CurrentAIToolsets
	// okur). nil ya da boş küme = hepsi açık → katalog bayt-bayt eski. Bilinmeyen
	// ve kapatılamaz (Required/meta) adlar yok sayılır (toolset.go
	// effectiveDisabled). ChatToolList süzer; Register süzmez (dış çağrı
	// api/mcp_gate.go'da adlandırılmış retle döner).
	ToolsetsDisabled func() map[string]bool
	// RolloutOrigin — v0.10.1494 (CoSRE 2d): rollout satırlarına git kaynağı
	// (rollback | redeploy_older | forward | unknown) YERİNDE ekler — api
	// attachRolloutOrigin (Argo ayar kapısı + chstore.AttachRolloutOriginWith).
	// list_deployments (→ SRE deploy adımı DeployFacts) okur; nil = ek yok,
	// çıktı bayt bayt eski. Hata yutulur (sarmalayıcı loglar), liste döner.
	RolloutOrigin func(ctx context.Context, rows []chstore.RolloutRow)
	// MetricNameHidden — v0.10.1809: Pipeline metrik DROP kuralıyla gizlenen
	// ad (api metricNameHidden; /api/metrics/names ile AYNI karar).
	// list_metric_names süzer; query_metric SÜZMEZ (açık sorgu çalışır).
	// nil = süzgeç yok.
	MetricNameHidden func(name string) bool
	// ServiceRef — v0.10.2355 (investigation-design S1, karar 11): servis →
	// {service, cluster, namespace, ambiguous} VARLIK MODELİNDEN (api
	// mcpServiceRef: entity.Resolver.ServiceWorkloads + ServiceRefFromWorkloads,
	// süreç içi 60 sn memo). nil = yalnız ad (ResolveServiceRef).
	ServiceRef func(ctx context.Context, service string) ServiceRef
	// ResolveEndpoint — v0.10.2356 (investigation-design S2, karar 5):
	// find_traces `endpoint` argümanı → tam operasyon, api'nin mevcut
	// matchEndpoint kuralıyla (api/chat_endpoint_prefetch.go mcpResolveEndpoint;
	// mcptools api'yi göremez). service "" = ipucu yok. nil = endpoint argümanı
	// adlandırılmış hata döner.
	ResolveEndpoint func(ctx context.Context, service, endpoint string) (EndpointResolution, error)
}

// ArgoAppStatus — v0.10.1293: Deps.ArgoApps satırı (uygulama + durum + iş
// yükleri). Revizyon geçmişi Argo metriklerinde yok — geri alma hedefi rollout
// satırından gelir.
type ArgoAppStatus struct {
	App       string   `json:"app"`
	Sync      string   `json:"sync,omitempty"`   // Synced | OutOfSync | Unknown
	Health    string   `json:"health,omitempty"` // Healthy | Degraded | Progressing …
	Workloads []string `json:"workloads,omitempty"`
	// Syncs24h — v0.10.1310: okuma anından geriye 24 saatte tamamlanan
	// senkron sayısı (GitOps sekmesinin syncs24h fazlarının toplamı). nil =
	// okunmadı (senkron sorgusu düştü / kesildi); 0 = okundu, senkron yok.
	// Zaman damgası YOK — argo_sync kontrolü pencereyi okuma anıyla kapsar.
	Syncs24h *int `json:"syncs24h,omitempty"`
}

// MetricSource is the metric-read half of Deps, satisfied by
// *chstore.Store itself AND by internal/api's backend router. Declared
// HERE so the import direction stays api → mcptools (mcptools must never
// import api; that cycle is why /topology's hidden-pattern matcher could
// not move — see analysis.go).
type MetricSource interface {
	ListMetricNames(ctx context.Context, service, pattern string, limit, offset int) ([]chstore.MetricInfo, int, error)
	QueryMetric(ctx context.Context, f chstore.MetricQueryFilter) ([]chstore.SpanMetricSeries, error)
}

// metrics returns the metric read source, falling back to Store.
//
// The fallback is safe because *chstore.Store IS the default backend —
// a nil Metrics yields byte-identical reads to pre-v0.9.1150, which is
// what test setups and any direct Deps construction want. It is NOT a
// fail-open that could silently un-apply the operator's choice: the API
// has exactly one Deps constructor (mcp_deps.go, exported as MCPDeps for
// main.go's external server) and it always sets Metrics, pinned by a
// test there (which also scans main.go). If a second construction site
// ever appears, that test is the thing that has to be argued with.
func (d Deps) metrics() MetricSource {
	if d.Metrics != nil {
		return d.Metrics
	}
	return d.Store
}

// Register installs every v0.6.5/v0.6.6 tool and resource on
// the given MCP server. Idempotent — calling twice overwrites
// with the latest closures, but that's a logic-error pattern
// the mcp package logs about.
// ToolList returns the full telemetry tool set as plain mcp.Tool values
// closed over the given Deps, WITHOUT registering them on an MCP
// server. v0.6.53 — the in-app chatbot reuses this exact set as its
// function-calling backend: it maps each tool's Name / Description /
// InputSchema into a copilot.ToolSpec for the LLM, and invokes
// Handler(ctx, args) directly (the handler signature is transport-
// agnostic — no JSON-RPC envelope needed). Register() delegates here
// so the MCP server and the chatbot can never drift to different
// tool sets.
func ToolList(d Deps) []mcp.Tool {
	return []mcp.Tool{
		listServicesTool(d),
		// v0.9.1244 (D6 kalanı) — SAHİPLİK ekseni, filo listesinin hemen
		// yanında: "ne var" sorusunun ardından gelen "kimin" sorusu.
		// list_teams, get_team_services'in `team` arg'ının keşif eşi
		// (Faz 3.2 doktrini), o yüzden ikisi bitişik.
		listTeamsTool(d),
		getTeamServicesTool(d),
		// v0.10.1276 (CoSRE adım 7) — tek servis RED'inin hemen ÖNÜNDE TAM
		// tarama: pod · operasyon · fonksiyon · JVM + sorunluların logları
		// (service_sweep.go; tek deterministik bileşik çağrı). Önde, çünkü
		// get_service_health → get_topology komşuluğu (≤3) pinli.
		serviceHealthSweepTool(d),
		getServiceHealthTool(d),
		// v0.9.1227 (CoSRE denetimi) — servis-seviyesi RED'in hemen
		// ardındaki İÇERİ kazı: "bu servisin HANGİ endpoint'i?". Bugüne
		// dek katalogda sayı taşıyan endpoint okuması yoktu
		// (list_operations bilinçli ad kataloğu).
		getOperationHealthTool(d),
		// v0.9.1147 (Faz 3.4) — servis RED'inin hemen ardındaki ALTYAPI
		// sorusu: "trafik tamam, pod'lar ne durumda". Guided'da zaten
		// service_health'in komşusuydu (aynı soru dizisi).
		getPodHealthTool(d),
		// v0.9.1146 (Faz 3.3) — servis kazısının iki YAPISAL sorusu, tek
		// servisin RED'inin hemen ardında: grafiğin kendisi ve yukarı-akış
		// etkisi. İkisi yan yana çünkü iş bölümleri birbirine referans
		// veriyor (downstream get_topology'de, upstream burada).
		getTopologyTool(d),
		getBlastRadiusTool(d),
		// v0.9.1147 (Faz 3.4) — topolojinin database/queue DÜĞÜMLERİNİN
		// sağlık ikizleri, grafın hemen ardında: model kenarı görüp
		// "peki o db nasıl" diye sorduğunda cevabı yanında bulsun.
		getDBHealthTool(d),
		dbTableUsageTool(d), // 2026-12-29 — tablo adı → uygulama, bağlantı, çağrı sayısı (yalnız dış MCP)
		getMessagingHealthTool(d),
		// v0.10.2449 (operatör eki) — Kafka/MQ topic → üretici/tüketici + lag, servis →
		// aşağı hedefler RED (flow_tools.go); kuyruk/db sağlığının yanında.
		messagingFlowTool(d),
		downstreamCallsTool(d),
		// v0.10.2453 — "neden yavaş, zincir / kim çağırıyor / etki alanı": çok-atlamalı
		// kenar RED vs taban + olası kaynak (dependency_path.go); downstream_calls'ın yanında.
		dependencyPathTool(d),
		// v0.9.1141 (Faz 3.2) — yukarıdaki üçlünün + list_problems'in
		// `env` arg'ının keşif eşi; hemen yanında duruyor ki model
		// katalogda arg'ı görünce listesini de görsün.
		listEnvironmentsTool(d),
		listProblemsTool(d),
		// v0.9.1147 (Faz 3.4) — list_problems'in ZAMAN ikizi: o ŞU ANKİ
		// kümeyi verir (varsayılan status=open), bu pencerede açılan VE
		// çözülenleri. Yan yana durmaları şart, yoksa model kapanmış bir
		// olayı "yok" sanır (vardiya sorusunun sessiz yanlış cevabı).
		listProblemWindowEventsTool(d),
		getProblemRootCauseTool(d),
		listAnomaliesTool(d),
		// v0.10.944 (CoSRE araştırma asistanı) — search_logs kaynak durumlu sürüm
		// + list_log_fields: alan adı VARSAYILMAZ, canlı log arka ucundan okunur.
		// v0.10.1271 (CoSRE adım 2) — sorgu dilsiz log okuma (metin düz ifade olarak
		// süzülür); search_logs'un ÖNÜNDE ki küçük model önce yapısal yolu görsün
		// (search_logs ↔ get_log_histogram komşuluğu korunur).
		queryLogsTool(d),
		searchLogsV2Tool(d),
		listLogFieldsTool(d),
		// v0.9.1141 (Faz 3.2) — search_logs'un `cluster` arg'ının eşi;
		// env keşfi list_services üçlüsünün yanında, cluster keşfi TEK
		// tüketicisinin yanında duruyor.
		listClustersTool(d),
		// v0.9.1146 (Faz 3.3) — search_logs SATIR döndürür, bu ŞEKİL:
		// "hata ne zaman başladı" sorusu log ailesinin içinde dursun.
		getLogHistogramTool(d),
		// v0.10.1284 (AI SRE Faz 1a) — histogramın SORUSU: "bu artışı ne açıklıyor"
		// (log_spike.go; tepe + önceki pencereyle pod/seviye/desen payı, tek çağrı).
		explainLogSpikeTool(d),
		// v0.10.468 (Faz 2, F2-1) — varlık kataloğu: list_clusters'ın ailesi
		// (log ailesi araya girmesin diye histogramdan sonra) — namespace →
		// workload → pod yürüyüşü (entity_catalog.go).
		listNamespacesTool(d),
		listWorkloadsTool(d),
		listPodsTool(d),
		// v0.10.469 (Faz 2, F2-2) — serbest metin → aday (resolve_entity.go); kataloğun hemen ardında.
		resolveEntityTool(d),
		resolveBusinessCodeTool(d), // kod / operasyon / endpoint → servis (kapsamsız)
		// v0.10.472 (Faz 3, F3-1) — attribute keşfi (attr_discovery.go): search_traces süzgecinden ÖNCE.
		describeAttributesTool(d),
		findAttributeByValueTool(d),
		getTraceAnalyzedTool(d), // v0.10.944 — analizli get_trace (trace_tools.go)
		// v0.10.1133 — Oracle operasyon adı → FUNCTION_CODE (oracle_operation.go): search_traces
		// süzgecinden ÖNCE; KOŞULLU (etkin Oracle kaynağı varsa sohbete sunulur).
		resolveOracleOperationTool(d),
		// v0.9.1087 (Faz 4) — id'siz giriş: trace ID'yi BULMANIN yolu.
		searchTracesTool(d),
		// v0.10.1271 (CoSRE adım 2) — yapısal trace örneklemesi (enum'lu, kanıt zarflı).
		queryTracesTool(d),
		// v0.10.474 (Faz 3, F3-3) — ham listeden ÖNCE sayı: trace_stats (trace_stats.go), aramanın hemen yanında.
		traceStatsTool(d),
		// v0.9.1141 (Faz 3.2) — trace ID'ye İKİNCİ giriş: yapıştırılan
		// çıplak span id. in-app guided yolda (v0.9.548) çalışıyordu,
		// MCP'de karşılığı yoktu.
		findTraceBySpanTool(d),
		// v0.9.1142 — trace ID'ye ÜÇÜNCÜ giriş: operatörün kurumsal
		// YAPILANDIRILMIŞ request kimliği. Elde olan kimlik bir span/trace
		// id değil; pencereyi kimliğin kendi damgası veriyor.
		findTraceByRequestIDTool(d),
		// v0.9.1089 (Faz 4) — SLO durum+yörünge; tükenme uydurması biter.
		listSLOStatusTool(d),
		// v0.10.1271 (CoSRE adım 2) — aile tabanlı, PromQL'siz metrik okuma;
		// serbest adlı query_metric'in hemen önünde ki küçük model önce bunu görsün.
		queryMetricsTool(d),
		queryMetricInvestigateTool(d), // v0.10.944 — etiket eşlemeli query_metric (metrics_tools.go)
		// v0.9.1090 (Faz 4) — query_metric'in eşi: ad uydurmayı bitirir.
		listMetricNamesTool(d),
		// v0.10.944 — etiket adı da uydurulmaz: canlı etiket kümesi (metrics_tools.go).
		listMetricLabelsTool(d),
		// v0.9.1141 (Faz 3.2) — katalog ikizi: render_chart'ın
		// `operation` arg'ının (ve "hangi endpoint'ler var" sorusunun) eşi.
		listOperationsTool(d),
		// v0.10.2449 — "bu servisin url'i / endpoint'i ne, bu domain hangi pod":
		// giriş rotaları + gözlenen host/yol + RED + domain → servis → pod
		// (endpoint_lookup.go); endpoint kataloğunun hemen ardında.
		endpointLookupTool(d),
		// v0.10.2465 — "X'te / X içeren trace / çağrı var mı": değer çözümü
		// (cluster → env → namespace → url) + Traces toplamları + link
		// (traces_search.go); endpoint_lookup'ın yanında (url yorumu ona gider).
		tracesSearchTool(d),
		// v0.9.1091 (Faz 4) — parmak-izine gruplu istisnalar.
		listExceptionGroupsTool(d),
		// v0.9.1233 — grubun DEVAMI: stack + trace pivotu. Zincir burada
		// bitiyordu (grup satırında ne stacktrace ne trace id var), o
		// yüzden hemen yanında: model kataloğu okurken "sayıyı gördüm,
		// peki neden" sorusunun cevabını komşu satırda bulsun.
		getExceptionSamplesTool(d),
		// v0.10.1050 — stack'in DEVAMI: frame'deki dosya/satırın kaynak kodu
		// (source_code.go). SOHBET-YALNIZ ve KOŞULLU (DevOps bağlıysa sunulur);
		// stack taşıyan örneklerin hemen yanında ki model frame'i görünce okuyucuyu
		// da görsün.
		searchCodeTool(d), // v0.10.1208 — Code Search (koşullu, yalnız sohbet)
		readSourceCodeTool(d),
		repoOverviewTool(d), // v0.10.2540 — depo özeti (koşullu, yalnız sohbet)
		// v0.10.2449 — "reponun linki": servis / pod → depo URL'i (repo_lookup.go);
		// kod okuyucularının yanında, KOŞULSUZ (DevOps yoksa dürüst unknown).
		repoLookupTool(d),
		// CoSRE faz D — "ne değişti / neden yavaşladı": ucuz, yalnız-MV taban kıyası +
		// satır içi grafik (compare_baseline.go); kıyas ailesinin başı.
		compareBaselineTool(d),
		// v0.9.1092 (Faz 4) — "o anda başka ne değişti" (MV okuması).
		getCorrelatedChangesTool(d),
		// v0.9.1092 (Faz 4) — deploy önce/sonra RED kıyası.
		getDeployDiffTool(d),
		// v0.10.944 (CoSRE araştırma asistanı) — sorunlu dönem ↔ referans dönem:
		// trafik, hata, tüm-pencere yüzdelikleri, trafik karışımı, bağımlılık,
		// pod/sürüm farkı (compare_periods.go). Deploy kıyasının genel ikizi.
		comparePeriodsTool(d),
		// v0.10.993 (dış skill denetimi V1 dilim 3) — BubbleUp: "bu serviste
		// hatalı span'lerde ne özel". Kıyas ailesinin yanında; YALNIZ dış MCP
		// (externalOnlyTools) — uygulama içi sohbette kök-neden demetinin
		// hazır adımı (bubble_up.go başlığı).
		bubbleUpTool(d),
		// v0.9.1141 (Faz 3.2) — get_deploy_diff'in eşi: sürümü tool
		// kendisi seçiyordu, model "dün gece ne çıktı"yı soramıyordu.
		listDeploysTool(d),
		listDeploymentsTool(d), // v0.10.545 — namespace/pencere değişiklik listesi
		// v0.10.555 (Faz 4a) — problem_tools.go: tekil problem, kanıt bölümleri,
		// benzer geçmiş, yetenek probu.
		getProblemTool(d),
		getCorrelationEvidenceTool(d),
		similarProblemsTool(d),
		similarIncidentsTool(d), // CoSRE öğrenme Faz 3 — vaka hafızası
		getCapabilitiesTool(d),
		// v0.10.556 (Faz 4b) — signal_tools.go: log desenleri + Thanos trend aynası.
		logPatternsTool(d),
		clusterMetricTool(d),
		// v0.10.559 (Faz 5) — knowledge_tools.go: runbook içeriği + lexical bilgi araması.
		getRunbookTool(d),
		searchKnowledgeTool(d),
		// v0.10.1122 — kurum wiki'leri (wiki_tools.go): bilgi aramasının yanında;
		// SOHBET-YALNIZ ve KOŞULLU (wiki bilgisi açık + DevOps bağlıysa sunulur).
		searchWikiTool(d),
		readWikiPageTool(d),
		// v0.8.333 — cross-signal pivot tools (pivots.go, pivot Phase 4):
		// trace↔log↔metric moves at MCP/copilot parity with the UI.
		getLogsForTraceTool(d),
		// v0.10.1275 (CoSRE adım 6) — trace → pod → JVM → log zinciri tek
		// deterministik çağrıda (pivot_trace.go); trace→log pivotunun hemen ardında.
		pivotFromTraceTool(d),
		// v0.10.2449 — "hangi pod / hangi MQ / hata X'ten mi / dış çağrı var mı":
		// span başına nerede (trace_where.go); trace → pod pivotunun yanında.
		traceWhereTool(d),
		getExemplarTracesTool(d),
		getLinkedTracesTool(d),
		getMetricsForSpanTool(d),
		// CoSRE Faz-2 — structured chart cards (chart selection is the
		// model's, rendering is the server's — see copilot_chat.go).
		renderChartTool(d),
		// v0.10.475 (Faz 3, F3-4) — UI deep-link üretici (build_link.go); cevabın son halkası.
		buildLinkTool(d),
		// v0.10.809 — ürün yol tarifi (product_guide.go): "nasıl bakarım / nereden
		// görürüm" → sunucu adımları + tıklanır bağlantı; sayfa otomatik açılmaz.
		productGuideTool(d),
		// v0.10.478 (Faz 4, F4-1) — sohbet bağlamı (context_tools.go): link üreticinin ardında, döngünün sonu.
		setContextTool(d),
		getContextTool(d),
		clearContextTool(d),
	}
}

// chatOnlyTools — uygulama içi konuşma durumuna muhtaç; düz MCP üzerinden
// yalnız hata dönebilirler (gizlemek reddetmekten iyi — mcp.go MinRole notu).
// v0.10.1050 — read_source_code: kaynak kodu dış istemciye açmak operatörün
// onayladığı kapsamın dışında ("kod tarayıcıya gitmez" sözleşmesi sohbet içi).
// v0.10.1122 — search_wiki / read_wiki_page: wiki içeriği MCP üzerinden dışarı çıkmaz.
var chatOnlyTools = map[string]bool{"set_context": true, "get_context": true, "clear_context": true, SourceCodeToolName: true, SearchCodeToolName: true,
	RepoOverviewToolName: true, // v0.10.2540 — depo özeti de sohbet-yalnız
	WikiSearchToolName:   true, WikiReadToolName: true}

// chatOffered — v0.10.1050 — KOŞULLU sohbet araçları: bağımlılığı
// yapılandırılmadıkça sohbete SUNULMAZ (şema bedeli yok, ölü araç yok).
// Koşulsuz araçlar için true.
func chatOffered(d Deps, name string) bool {
	switch name {
	case SourceCodeToolName:
		return d.SourceCode != nil
	case RepoOverviewToolName: // v0.10.2540
		return d.RepoOverview != nil
	case SearchCodeToolName:
		return d.CodeSearch != nil
	case WikiSearchToolName, WikiReadToolName:
		return d.Wiki != nil
	case OracleOperationToolName: // v0.10.1133
		return d.OracleOps != nil && d.OracleOps.Enabled()
	}
	return true
}

// externalOnlyTools — v0.10.993 — yalnız DIŞ MCP istemcilerine açık araçlar:
// Register kaydeder, uygulama içi sohbet (ChatToolList) görmez. Gerekçe araç
// başına kendi dosyasında; ortak neden kompakt katalog bütçesi (sohbet onu
// her tur yeniden yutar — short_desc_test.go) ve küçük modele ikinci, pahalı
// bir yol açmamak.
var externalOnlyTools = map[string]bool{"bubble_up": true, "find_db_table_usage": true}

// ChatToolList — uygulama içi sohbetin gördüğü katalog: ToolList eksi
// externalOnlyTools, sıra aynı. Sohbet yollarında ToolList DEĞİL bu çağrılır
// (api/copilot_chat.go; kaynak pini mcptools/bubble_up_test.go). v0.10.1065 —
// ikinci okuyucu (api/trace_investigate.go, sunucu-yürütmeli inceleme) silindi.
// v0.10.1050 — koşullu araçlar (chatOffered) bağımlılıkları yoksa düşer.
func ChatToolList(d Deps) []mcp.Tool {
	all := ToolList(d)
	out := make([]mcp.Tool, 0, len(all))
	for _, t := range all {
		if !externalOnlyTools[t.Name] && chatOffered(d, t.Name) {
			out = append(out, t)
		}
	}
	// v0.10.1434 — operatörün kapattığı toolset'ler EN SON düşer (bugünkü
	// süzgeçlerden sonra; ChatToolListFor bunu okuduğu için iki varyant da
	// süzülür). Kapalı küme boşsa dilim aynen döner (toolset.go).
	return filterByToolsets(out, d.disabledToolsets())
}

// simpleHiddenTools — v0.10.1302 — CoSRE: modele göre araç seti (küçük
// modelde serbest-sorgu araçları gizli; operatör kararı 2026-10-17). simple
// varyantta (profil ayarı ya da ≤12B otomatik kuralı; copilot.ToolsetFor)
// sohbet bu dördünü görmez; yapısal karşılıkları kalır:
//
//	query_metric       → query_metrics (aile tabanlı, PromQL/ad yok)
//	search_logs        → query_logs (sorgu dili yok)
//	search_traces      → query_traces (servis + durum + sıralama)
//	list_metric_labels → — (yalnız query_metric'i besliyordu)
//
// list_metric_names, trace_stats, describe_attributes/find_attribute_by_value,
// cluster_metric KALIR (telemetriden sonra aday). Register (dış MCP) ve
// guided/niyet kademeleri etkilenmez; gizli ada çağrı byName'de yoktur →
// "unknown tool".
var simpleHiddenTools = map[string]bool{
	"query_metric":       true,
	"search_logs":        true,
	"search_traces":      true,
	"list_metric_labels": true,
}

// ChatToolListFor — v0.10.1302: araç setine göre sohbet kataloğu. toolset
// "simple" → ChatToolList eksi simpleHiddenTools (sıra aynı); başka her değer
// (full, "", bilinmeyen) → ChatToolList aynen. Serbest döngü bunu okur
// (api/copilot_chat.go; kaynak pini mcptools/bubble_up_test.go).
func ChatToolListFor(d Deps, toolset string) []mcp.Tool {
	all := ChatToolList(d)
	if toolset != modelcaps.ToolsetSimple {
		return all
	}
	out := make([]mcp.Tool, 0, len(all))
	for _, t := range all {
		if !simpleHiddenTools[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// WithToolset — v0.10.1302: serbest döngünün araç setini araç YÜRÜTMESİNE
// taşır (ctx). simple iken araç sonuçlarındaki ve şemalardaki ⟦full|simple⟧
// işaretleri simple tarafıyla basılır (mcp.ToolsetText); işaretsiz ctx (dış
// MCP, guided/niyet ön-getirmeleri) full kalır.
func WithToolset(ctx context.Context, toolset string) context.Context {
	return mcp.WithSimpleToolset(ctx, toolset == modelcaps.ToolsetSimple)
}

func Register(srv *mcp.Server, d Deps) {
	// v0.10.1434 — toolset süzgeci BURADA YOK: tools/list boot'ta sabit bir
	// anlık görüntü; kapalı toolset'in aracına çağrı api/mcp_gate.go'da
	// adlandırılmış retle döner (toolset.go başlığı).
	for _, t := range ToolList(d) {
		if chatOnlyTools[t.Name] {
			continue
		}
		// v0.10.1302 — dış istemci şemayı full varyantla görür (işaret sızmaz).
		t.InputSchema = mcp.RenderSchemaToolsetMarkers(t.InputSchema, false)
		srv.RegisterTool(t)
	}
	// v0.6.6 — resources: pinned references the LLM can attach
	// to its context or browse. Same data tools surface, but
	// addressable by stable URI so an inspector / Claude Desktop
	// can show "open problems" as a single pin instead of
	// re-issuing the tool call every time.
	registerResources(srv, d)
	// v0.6.7 — prompts: curated system+user message pairs that
	// surface Coremetry's in-app ✨ Explain templates over MCP.
	// Client invokes prompts/get with an id, server fetches the
	// data and returns a complete prompt the LLM can run.
	registerPrompts(srv, d)
}

// registerResources installs concrete + templated resources.
// Concrete URIs are pinned summaries; templates expose per-id
// fetches (one trace, one service, one problem). Reader closures
// share the same Deps the tools do — no new dependency wires.
func registerResources(srv *mcp.Server, d Deps) {
	// ── Static resources ───────────────────────────────────
	srv.RegisterResource(mcp.Resource{
		URI:         "coremetry://services",
		Name:        "Services",
		Description: "All Coremetry services with current RED metrics over the last 30 minutes. Refreshes on each read.",
		MimeType:    "application/json",
		Reader: func(ctx context.Context, _ string) (string, error) {
			from, to := rangeWindow(ctx, 1800)
			rows, err := d.Store.GetServicesFiltered(ctx, 0, from, to, "", "rps", "desc", 200, 0)
			if err != nil {
				return "", err
			}
			return marshalJSON(map[string]any{"services": rows, "window_s": 1800})
		},
	})
	srv.RegisterResource(mcp.Resource{
		URI:         "coremetry://problems/open",
		Name:        "Open problems",
		Description: "Currently-open Coremetry Problems (alerts that have fired and not been resolved). Sorted by priority then recency.",
		MimeType:    "application/json",
		Reader: func(ctx context.Context, _ string) (string, error) {
			rows, err := d.Store.ListProblems(ctx, chstore.ProblemFilter{Limit: 100}.Ongoing())
			if err != nil {
				return "", err
			}
			// v0.9.554 — bu kaynağın açıklaması "Sorted by priority then
			// recency" diyor ama öncelik HİÇ HESAPLANMIYORDU: Priority
			// boş kalıyor, omitempty ile JSON'dan düşüyor ve liste
			// yalnız started_at DESC geliyordu. Yani açıklama yanlıştı
			// ve modeli yanlış bilgilendiriyordu. Artık zincir koşuyor
			// ve sıralama gerçekten önceliğe göre.
			rows = d.Store.EnrichProblemsForRead(ctx, rows, mcpDeployLookback)
			rows = chstore.SortProblemsByPriority(rows)
			// v0.8.394 — attach the persisted root-cause hypothesis summary
			// (one batched read, soft-fails to unenriched rows).
			rows = d.Store.EnrichProblemsWithRootCause(ctx, rows)
			return marshalJSON(map[string]any{"problems": rows, "count": len(rows)})
		},
	})
	srv.RegisterResource(mcp.Resource{
		URI:         "coremetry://anomalies/recent",
		Name:        "Recent anomalies",
		Description: "Anomaly events from the last hour — log patterns + trace operations + ML detectors that exceeded their baseline.",
		MimeType:    "application/json",
		Reader: func(ctx context.Context, _ string) (string, error) {
			from, _ := rangeWindow(ctx, 3600)
			// v0.10.2081 — ML olayları da (chstore.ListAnomalyFeed, kind "ml:<dedektör>").
			rows, err := d.Store.ListAnomalyFeedStrict(ctx, chstore.ListAnomalyEventsFilter{
				SinceNs: from.UnixNano(),
				Limit:   100,
			})
			partial := errors.Is(err, chstore.ErrAnomalyFeedPartial)
			if err != nil && !partial {
				return "", err
			}
			return marshalJSON(stampAnomalyPartial(map[string]any{"anomalies": rows, "count": len(rows)}, partial))
		},
	})

	// ── Templated resources ─────────────────────────────────
	// Service detail by name.
	const serviceTpl = "coremetry://service/{name}"
	srv.RegisterResourceTemplate(mcp.ResourceTemplate{
		URITemplate: serviceTpl,
		Name:        "Service detail",
		Description: "RED summary + open-problem count for one service over the last 30 minutes.",
		MimeType:    "application/json",
		Reader: func(ctx context.Context, uri string) (string, error) {
			name := mcp.ExtractURITemplateValue(serviceTpl, uri)
			if name == "" {
				return "", fmt.Errorf("missing service name in URI %q", uri)
			}
			from, to := rangeWindow(ctx, 1800)
			// Tam ad (get_service_health ile aynı): GetServicesFiltered'ın ad
			// argümanı alt-dizedir ve en yoğun eşleşmeyi döndürürdü.
			rows, _, err := readServicesIn(ctx, d, from, to, []string{name}, "", 1)
			if err != nil {
				return "", err
			}
			if len(rows) == 0 {
				return marshalJSON(map[string]any{"found": false, "service": name})
			}
			res := map[string]any{"found": true, "summary": rows[0]}
			stampOpenProblems(ctx, d, res, chstore.ProblemFilter{Service: name})
			return marshalJSON(res)
		},
	})

	// Trace detail by trace_id.
	const traceTpl = "coremetry://trace/{trace_id}"
	srv.RegisterResourceTemplate(mcp.ResourceTemplate{
		URITemplate: traceTpl,
		Name:        "Trace detail",
		Description: "Spans for one trace ID as a waterfall. Bounded exactly like the get_trace tool: at most 200 spans (all ERROR spans first, then the slowest); truncated=true + total_span_count carry the real size when the trace is larger.",
		MimeType:    "application/json",
		Reader: func(ctx context.Context, uri string) (string, error) {
			tid := mcp.ExtractURITemplateValue(traceTpl, uri)
			if tid == "" {
				return "", fmt.Errorf("missing trace_id in URI %q", uri)
			}
			spans, _, err := d.readTrace(ctx, tid)
			if err != nil {
				return "", err
			}
			// v0.9.1136 — get_trace ile AYNI gövde üreticisi: bu
			// resource GetTrace'i tavansız döndürüyordu (50k span'e
			// dek), yani tool 200'de kapılıyken URI yan kapısı model
			// bağlamını patlatabiliyordu.
			return marshalJSON(traceBodyPayload(tid, spans))
		},
	})
}

// marshalJSON keeps the resource Reader closures one-liner-ish.
func marshalJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// rangeWindow turns a range_s argument (seconds back from now)
// into a (from, to) pair. Used by every list/query tool below.
// Caps the lookback at 7 days so an over-eager LLM can't ask for
// 90 days of spans and trigger a CH scan timeout.
// cacheNow — v0.10.469: süreç içi CACHE TTL saati (resolve_entity.go katalog
// indeksi). Sorgu penceresi DEĞİL — pencereler rangeWindow'dan geçer; bu
// yüzden yalnız bu dosyada (anchor kapısının muaf tuttuğu tek dosya) yaşar
// ve adı bilerek "pencere" çağrıştırmaz.
func cacheNow() time.Time { return time.Now() }

func rangeWindow(ctx context.Context, rangeS int) (from, to time.Time) {
	// v0.10.50 — pencerenin SONU çıpadan gelir. Operatör geçmişe zoom
	// yaptıysa (mutlak pencere) araçlar da o ana bakmalı; yoksa sunucu
	// operatöre ve modele bir pencere İLAN edip başka bir pencereyi okur.
	to = anchorOf(ctx)
	if to.IsZero() {
		to = time.Now()
	}
	if rangeS <= 0 {
		rangeS = 1800 // default: last 30 min
	}
	if rangeS > 7*86400 {
		rangeS = 7 * 86400
	}
	from = to.Add(-time.Duration(rangeS) * time.Second)
	return
}

// clampLimit makes the LLM's `limit` request stay inside a
// per-tool reasonable band.
func clampLimit(req, defaultLim, maxLim int) int {
	if req <= 0 {
		return defaultLim
	}
	if req > maxLim {
		return maxLim
	}
	return req
}

// ─── list_services ─────────────────────────────────────────────

type listServicesArgs struct {
	NameContains string `json:"name_contains,omitempty"`
	Env          string `json:"env,omitempty"` // v0.8.398 — deploy_env narrowing
	RangeS       int    `json:"range_s,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

func listServicesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "list_services",
		ShortDescription: "Servisleri canlı RED'iyle listele (rps, hata oranı, p99). Olay araştırmasının giriş noktası: 'şu an hangi servis sağlıksız'. env ile tek ortama daralt.",
		WhenToUse:        "Finding which services are unhealthy right now (fleet RED shortlist).",
		WhenNot:          "One known service's health; use get_service_health.",
		Description:      "List Coremetry services with their current RPS, error rate, and p99 latency. COST: reads the 5-minute pre-aggregate when range_s >= 300 and no env filter is set — cheap, call it freely. With an env filter or a shorter window it falls back to a bounded raw-span scan, which is far more expensive: widen range_s and drop env when you just need the unhealthy-service shortlist. Use this as the entry point when investigating an incident: 'which services are unhealthy right now?'. Pass env to scope the numbers to one deployment environment.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name_contains": map[string]any{
					"type":        "string",
					"description": "Case-insensitive substring of the service name. Pass the operator's phrase VERBATIM (e.g. \"mobile bff\"): when the substring matches nothing, the server falls back to token/fuzzy matching against the live catalogue and reports matched_names (resolved exact names) or candidates (ambiguous — ask the operator which one). Empty = all services.",
				},
				"env": map[string]any{
					"type":        "string",
					"description": "Deployment environment to narrow to (spans' deploy_env, e.g. 'int', 'uat', 'prep', 'prod'). RED numbers are then computed from that environment's spans only. Empty = all environments.",
				},
				"range_s": map[string]any{
					"type":        "integer",
					"description": "Lookback window in seconds. Default 1800 (30min), max 604800 (7d).",
					"minimum":     0,
					"maximum":     604800,
				},
				"limit": map[string]any{
					"type":        "integer",
					"description": "Max services to return. Default 50, max 500.",
					"minimum":     1,
					"maximum":     500,
				},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a listServicesArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			from, to := rangeWindow(ctx, a.RangeS)
			if servicePlacesOn(ctx) {
				return readServicePlaces(ctx, d, from, to)
			}
			limit := clampLimit(a.Limit, 50, 500)
			// v0.8.398 — same read, env-capable variant (GetServicesFiltered
			// delegates here with env=""; an env-less call stays byte-
			// identical). Non-empty env adds the typed deploy_env conjunct.
			// v0.10.25 — MV yolu. Açıklama "ön-toplam okur" diyordu ama
			// handler KOŞULSUZ ham spans tarıyordu (services_read.go).
			readLimit := limit
			if _, asc := sortHint(chatReadHintsFrom(ctx).serviceSort); asc {
				readLimit = serviceCatalogueMax
			}
			thr, over := ServiceThresholdAsk(chatQuestionFrom(ctx).Text) // "%5 üstü servisler": eşik bütün servislerde uygulanır
			if over {
				readLimit = serviceCatalogueMax
				if len([]rune(strings.TrimSpace(a.NameContains))) < 3 { // model listeyi harf harf geziyordu ("i", "t")
					a.NameContains = ""
				}
			}
			rows, src, err := readServices(ctx, d, from, to, a.NameContains, a.Env, readLimit)
			if err != nil {
				return nil, err
			}
			res := map[string]any{"services": rows, "count": len(rows), "source": src, "has_more": len(rows) >= limit} // v0.10.407 — sayfa doluysa "hepsi bu" değil (CoSRE denetimi M3)
			if ChatReadsOn(ctx) {                                                                                      // kesik liste hangi ölçüye göre kesildi
				key, asc := sortHint(cmp.Or(chatReadHintsFrom(ctx).serviceSort, "span_count"))
				res["sorted_by"] = key + " desc"
				if asc {
					shown, zero := leastServices(rows, key, limit)
					res["services"], res["count"], res["has_more"] = shown, len(shown), len(rows) > limit
					res["sorted_by"], res["sort_note"] = key+sortAscSuffix, leastNoteTR(len(rows), zero, len(shown))
				}
				if over {
					hit, low := servicesOver(rows, thr)
					shown := hit[:min(50, len(hit))]
					res["services"], res["count"], res["has_more"] = shown, len(hit), len(hit) > len(shown)
					res["sorted_by"], res["sort_note"] = thr.Key+" desc", thresholdNoteTR(thr, len(rows), len(hit), len(shown), low, len(rows) >= serviceCatalogueMax, ThresholdScoped(chatQuestionFrom(ctx).Text))
					if a.NameContains != "" {
						res["name_filter_note"] = "Yalnız adında \"" + a.NameContains + "\" geçen servisler okundu; sayılar onlarındır."
					}
				}
				res["apdex_note"] = apdexNoteTR
			}
			// v0.10.464 (D3) — alt-dize eşleşmedi ("mobile bff" tireli adla asla
			// eşleşmez): canlı katalogda jeton/bulanık eşleşme. Çözülen adlar
			// pencerede trafiksiz olsa bile matched_names'te döner — model tam
			// adı bir sonraki çağrıda kullanır; 2+ aday → candidates (sor).
			if len(rows) == 0 && strings.TrimSpace(a.NameContains) != "" {
				if exact, cands, ferr := resolveServiceFuzzy(ctx, d, a.NameContains); ferr == nil {
					switch {
					case exact != "":
						frows, fsrc, rerr := readServicesIn(ctx, d, from, to, []string{exact}, a.Env, limit)
						if rerr == nil {
							res["services"], res["count"], res["source"], res["has_more"] = frows, len(frows), fsrc, false
						}
						res["matched_by"], res["matched_names"] = "fuzzy", []string{exact}
					case len(cands) > 0:
						res["matched_by"], res["candidates"] = "fuzzy", cands
						res["hint"] = "name_contains birden çok servise oturuyor — operatöre hangisini kastettiğini sor ya da tam adla yeniden çağır"
					case ChatReadsOn(ctx):
						res["hint"] = rankWithoutNameHint
					}
				}
			}
			if mo := metricOnlyMatches(ctx, d, a.NameContains, res["services"], 20); len(mo) > 0 { // v0.10.2451
				res["metric_only"] = mo
				res["metric_only_note"] = metricOnlyNote
			}
			if a.Env != "" {
				res["env"] = a.Env // echo the applied narrowing
			}
			return res, nil
		},
	}
}

// ─── get_problem_root_cause ────────────────────────────────────
// v0.9.160 — expose the worker-synthesized RootCauseHypothesis (the same
// correlation intelligence the UI shows on the problem row) to external MCP
// agents AND the in-app copilot (ToolList feeds both). Read-only, one
// pre-computed lookup; never re-synthesizes on read (honest computed:false).

type getProblemRootCauseArgs struct {
	ProblemID string `json:"problem_id"`
	// v0.10.1275 (CoSRE adım 6) — saklı derin kanıt yoksa playbook'u CANLI koş
	// (anomaly.GatherDeepEvidenceOnDemand); sonuç YALNIZ cevapta, kalıcı yazılmaz.
	Investigate bool `json:"investigate,omitempty"`
}

// rootCauseOnDemandBudget — investigate:true canlı okumasının bütçesi.
const rootCauseOnDemandBudget = 15 * time.Second

// rootCauseEvidenceWindow — canlı okumanın penceresi; sentezleyicinin kanıt
// penceresiyle (anomaly/fusion.go evidenceWindow) aynı.
const rootCauseEvidenceWindow = 3600

// rootCausePlaybook — v0.10.1275: get_problem_root_cause'un `playbook` alanı.
type rootCausePlaybook struct {
	Families []string                `json:"families"`
	Source   string                  `json:"source"` // stored | on_demand | none
	Checked  []chstore.CheckedSignal `json:"checked"`
	Note     string                  `json:"note,omitempty"`
}

// buildRootCausePlaybook — SAF karar: saklı denetim izi varsa o (stored);
// yoksa investigate + plan + okuyucu → canlı (on_demand); aksi none + neden.
// gather yalnız on_demand dalında çağrılır; hiçbir dal yazmaz.
func buildRootCausePlaybook(families []string, stored *chstore.DeepEvidence, investigate bool, gather func() chstore.DeepEvidence) rootCausePlaybook {
	if families == nil {
		families = []string{}
	}
	pb := rootCausePlaybook{Families: families, Source: "none", Checked: []chstore.CheckedSignal{}}
	switch {
	case stored != nil && len(stored.Checked) > 0:
		pb.Source, pb.Checked = "stored", stored.Checked
	case len(families) == 0:
		pb.Note = "bu problem şekli için derin playbook yok (trafik/hacim kuralı ya da bilinmeyen metrik)"
	case !investigate:
		pb.Note = "saklı derin kanıt yok; investigate:true ile aileler şimdi canlı okunur (kalıcı yazılmaz)"
	case gather == nil:
		pb.Note = "canlı okuma yapılamadı: ClickHouse okuyucusu bağlı değil"
	default:
		de := gather()
		pb.Source = "on_demand"
		if len(de.Checked) > 0 {
			pb.Checked = de.Checked
		}
		pb.Note = "son 60 dakikada canlı okundu; hipoteze YAZILMADI"
	}
	return pb
}

func getProblemRootCauseTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "get_problem_root_cause",
		ShortDescription: "Bir Problem'in sentezlenmiş kök-neden hipotezi: baş şüpheli, güven skoru, aday sıralaması, ilgili deploy. checked'de found=false olan sinyali ASLA sebep gösterme.",
		WhenToUse:        "Getting the synthesized root-cause suspect for a known problem id.",
		WhenNot:          "The problem record itself; use get_problem.",
		Description:      "Return Coremetry's synthesized root-cause hypothesis for a Problem: the #1 suspect service, a confidence score (0-1, honestly low when evidence is thin), the full ranked list of candidate causes (each with a blended score and the topology hop-path from the anchor), and the recent deploy the correlator weighted (if any). This is the SAME correlation intelligence the UI shows on the problem row — call it after list_problems to answer 'what caused problem X?' without manually cross-referencing deploys, error spikes, and downstream timeouts. Read-only and cheap (one pre-computed lookup). Returns computed=false when the worker has not synthesized a hypothesis for this problem yet.\n\nWhen the anchor was a P1, the result also carries the INVESTIGATION: `checked` lists every signal family the worker actually inspected (pods/saturation, logs, exceptions, business dimensions) with found=true/false, and `business` breaks the failure down by channel/function code. A `checked` entry with found=false means that family was inspected and nothing was found; it is not evidence for a cause. When every entry is found=false the honest answer is 'evidence insufficient'.\n\nEvery result carries `playbook{families, source: stored|on_demand|none, checked}`: the signal families this problem shape calls for. With investigate=true and no stored investigation the families are read live over the last 60 minutes (bounded, ≤15 s) and returned only — never persisted.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"problem_id": map[string]any{
					"type":        "string",
					"description": "The Problem id (the 'id' field from list_problems) or its display id 'P-xxxxx'. Required.",
				},
				"investigate": map[string]any{
					"type":        "boolean",
					"description": "When no stored investigation exists, run the problem's signal-family playbook live over the last 60 minutes (≤15 s; returned only, never persisted). Default false.",
				},
			},
			// v0.9.1050 — []any → []string: telde aynı ama tools_test'in
			// additive taraması .([]string) assert ediyor ve bu tool
			// sessizce atlanıyordu.
			"required": []string{"problem_id"},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a getProblemRootCauseArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			if a.ProblemID == "" {
				return nil, fmt.Errorf("problem_id is required")
			}
			pid, err := resolveProblemRef(ctx, d, a.ProblemID)
			if err != nil {
				return nil, err
			}
			h, err := d.Store.GetHypothesis(ctx, "problem", pid)
			if err != nil {
				return nil, err
			}
			// v0.10.1275 (CoSRE adım 6) — playbook her cevapta: aileler problemin
			// şeklinden (anomaly.PlanFamilies), denetim izi saklıysa ondan, yoksa
			// investigate:true ile canlı. Kalıcı yazım YOK (tek yazıcı: sentezleyici).
			var families []string
			var prob *chstore.Problem
			if p, perr := d.Store.GetProblem(ctx, pid); perr == nil {
				if p == nil && h == nil {
					return problemNotFound(ctx, d, a.ProblemID), nil
				}
				prob = p
			}
			if prob != nil {
				families = anomaly.PlanFamilies(*prob)
			}
			var stored *chstore.DeepEvidence
			if h != nil {
				stored = h.Deep
			}
			var gather func() chstore.DeepEvidence
			if prob != nil {
				gather = func() chstore.DeepEvidence {
					gctx, cancel := context.WithTimeout(ctx, rootCauseOnDemandBudget)
					defer cancel()
					from, to := rangeWindow(ctx, rootCauseEvidenceWindow)
					var rt chstore.RuntimePodReader
					if d.RuntimePods != nil {
						rt = d.RuntimePods
					}
					return anomaly.GatherDeepEvidenceOnDemand(gctx, d.Store, rt, *prob, from, to)
				}
			}
			playbook := buildRootCausePlaybook(families, stored, a.Investigate, gather)
			if h == nil {
				return map[string]any{
					"problemId": a.ProblemID,
					"computed":  false,
					"note":      "No root-cause hypothesis synthesized yet — the correlator worker computes these shortly after a problem opens. Retry later, or investigate manually with list_problems / get_service_health.",
					"playbook":  playbook,
				}, nil
			}
			out := map[string]any{
				"problemId":    a.ProblemID,
				"computed":     true,
				"service":      h.Service,
				"topSuspect":   h.TopSuspect,
				"topScore":     h.TopScore,
				"confidence":   h.Confidence,
				"candidates":   h.Candidates,
				"recentDeploy": h.RecentDeploy,
				"computedAt":   h.ComputedAt,
				"playbook":     playbook,
			}
			// v0.9.1061 — temsilî trace MCP'ye de iner. v0.9.1057 kolonu
			// ekledi ama bu handler struct'ı serialize etmiyor, map'i elle
			// kuruyor — alan burada anılmadıkça DÜŞÜYOR (canlı doğrulama
			// yakaladı: CH satırında dolu, MCP gövdesinde yok). get_trace
			// ile zincirlenebilsin diye problem satırının anahtarıyla aynı
			// adla.
			if h.ExemplarTraceID != "" {
				out["exemplarTraceId"] = h.ExemplarTraceID
			}
			// v0.9.520 — P1 soruşturmasının (v0.9.510-516) sonucu serbest
			// tool döngüsüne de açılıyor. Bunsuz tanınmayan sorular
			// guided'ın gördüğü kanıtı GÖREMİYORDU: aynı problem, chat
			// yoluna göre farklı derinlikte cevap — operatörün fark
			// edeceği bir tutarsızlık.
			//
			// KOMPAKT izdüşüm, hipotezin tamamı DEĞİL: denetim izi + iş
			// kırılımı + tek smoking-gun exception. Heap örnek dizileri ve
			// log şablonları BİLEREK dışarıda — tool sonucu döngüye geri
			// besleniyor, hacimli diziler bağlamı şişirip asıl sinyali
			// bastırır.
			if h.Deep != nil {
				if len(h.Deep.Checked) > 0 {
					out["checked"] = h.Deep.Checked
				}
				if len(h.Deep.Business) > 0 {
					out["business"] = h.Deep.Business
					if len(h.Deep.CodeMeaning) > 0 {
						out["businessCodeMeaning"] = h.Deep.CodeMeaning
					}
				}
				if len(h.Deep.Exceptions) > 0 {
					e := h.Deep.Exceptions[0]
					out["topException"] = map[string]any{
						"type": e.Type, "message": e.Message, "occurrences": e.Occurrences,
					}
				}
			}
			return out, nil
		},
	}
}

// ─── get_service_health ────────────────────────────────────────

type getServiceHealthArgs struct {
	Service string `json:"service"`
	Env     string `json:"env,omitempty"` // v0.8.398 — deploy_env narrowing
	RangeS  int    `json:"range_s,omitempty"`
}

func getServiceHealthTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "get_service_health",
		ShortDescription: "Servis sağlığı (\"X nasıl / ne durumda\"): TEK çağrıda report — metrik RED, trace hatası, hatalı operasyon, teknik hata, exception, Kafka, problem/deploy.",
		WhenToUse:        "Answering 'how is service X doing' in one call.",
		WhenNot:          "Fleet-wide shortlist (list_services) or per-endpoint numbers (get_operation_health).",
		Description: "Get ONE service's health in one call: `summary` (span RED row) + `open_problems` + `report`, the health answer's sections in `report.order`: " +
			"metrics (unsampled RED from VictoriaMetrics — rps, error_pct, p95/p99 window means, infra routes excluded — with prior-window delta), " +
			"trace_errors (error share among STORED spans; upstream keeps all errors + 5% so this is NOT the true error rate; error trace count; trend vs prior window), " +
			"error_operations (top 5 by error count: error %, dominant error.type / HTTP / gRPC / DB class, sample trace id), " +
			"technical_errors (error.type / HTTP status / gRPC status / DB distribution + erroring downstream targets), " +
			"exceptions (top exception groups: type, message, count, first/last seen, new|recurring), " +
			"messaging (the service's Kafka/MQ topics, error % and p95, consumer lag — lag_status 'ölçülmüyor' when no lag metric), " +
			"context (open problems, anomalies, last deploy). Each section has status ok | none | missing | unread and its source; quote missing/unread as such, never fill a value. " +
			"`service` is matched by exact name as list_services returns it; a case variant or single near-match is resolved and echoed as matched_name, an ambiguous name returns found=false with candidates. " +
			"COST: 5-minute pre-aggregates + one raw read of the service's ERROR spans only (≤1 h, row-capped) + a few VictoriaMetrics queries; cached 60 s. " +
			"Pass env to scope span numbers to one deployment environment. For a pod / function sweep use service_health_sweep.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "Exact service name. Required.",
				},
				"env": map[string]any{
					"type":        "string",
					"description": "Deployment environment to narrow to (deploy_env, e.g. 'int', 'uat', 'prep'). The RED summary is computed from that environment's spans; the open-problem count uses service-scoped env semantics (problems carry no env dimension). found=false with env set can mean 'service exists but not in this env'. Empty = all environments.",
				},
				"range_s": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"maximum":     604800,
					"description": "Lookback window seconds. Default 1800.",
				},
			},
			"required": []string{"service"},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a getServiceHealthArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, fmt.Errorf("decode args: %w", err)
			}
			if a.Service == "" {
				return nil, fmt.Errorf("service is required")
			}
			from, to := rangeWindow(ctx, a.RangeS)
			// v0.10.25 — aynı MV kapısı; tek servis de olsa okuma yolu
			// list_services ile AYNI olmalı, yoksa aynı soru iki farklı
			// maliyetle cevaplanır.
			// TAM ad: readServices'in ad argümanı büyük/küçük harf duyarsız
			// ALT-DİZEDİR ve en yoğun eşleşme kazanır — "checkout" sorusu
			// checkout-worker'ın RED'ini checkout adıyla döndürüyordu.
			name := strings.TrimSpace(a.Service)
			rows, _, err := readServicesIn(ctx, d, from, to, []string{name}, a.Env, 1)
			if err != nil {
				return nil, err
			}
			if len(rows) == 0 {
				// Yazım/takma ad varyantı katalogdan çözülür — asla alt-dize seçimiyle.
				if exact, cands, ferr := resolveServiceFuzzy(ctx, d, name); ferr == nil {
					switch {
					case exact != "" && exact != name:
						name = exact
						if rows, _, err = readServicesIn(ctx, d, from, to, []string{name}, a.Env, 1); err != nil {
							return nil, err
						}
					case len(cands) > 0:
						return map[string]any{"found": false, "service": a.Service, "candidates": cands}, nil
					}
				}
			}
			if len(rows) == 0 {
				// v0.10.2451 — span'siz metrik servisi VAR (env'siz: env daraltmasında
				// found=false "bu ortamda yok" anlamını korur; metrik kataloğu env'siz).
				if mo := metricOnlyService(ctx, d, name); mo != "" && a.Env == "" {
					res := metricOnlyHealth(mo, 0)
					stampOpenProblems(ctx, d, res, chstore.ProblemFilter{Service: mo})
					if mo != a.Service {
						res["matched_name"] = mo
					}
					return res, nil
				}
				res := map[string]any{"found": false, "service": a.Service}
				if a.Env != "" {
					res["env"] = a.Env
				}
				return res, nil
			}
			res := map[string]any{"found": true, "summary": rows[0]}
			stampOpenProblems(ctx, d, res, chstore.ProblemFilter{
				Service: name,
				Env:     a.Env, // v0.8.398 — service-scoped env semantics (env_members.go)
			})
			if name != a.Service {
				res["matched_name"] = name
			}
			if a.Env != "" {
				res["env"] = a.Env // echo the applied narrowing
			}
			// v0.10.2454 — sağlık raporu (service_health_report.go): operatörün
			// altı bölümü + bağlam, sırayla ve kaynaklı. Rapor okunamazsa RED
			// satırı yine döner; neden `report_error`'da (sessiz düşüş yok).
			if rep, rerr := ReadServiceHealthReport(ctx, d, name, a.Env, from, to); rerr == nil {
				res["report"] = rep
			} else {
				res["report_error"] = rerr.Error()
			}
			return res, nil
		},
	}
}

// ─── list_problems ─────────────────────────────────────────────

type listProblemsArgs struct {
	Status   string `json:"status,omitempty"`
	Service  string `json:"service,omitempty"`
	Env      string `json:"env,omitempty"` // v0.8.398 — service-scoped env narrowing
	Severity string `json:"severity,omitempty"`
	Priority string `json:"priority,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

func listProblemsTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "list_problems",
		ShortDescription: "Problem'leri (patlamış alarmlar) listele; varsayılan status=open, priority=P1 en acil. Satır rootCause taşıyorsa birincil kök-neden sinyali odur, tahmin etme.",
		WhenToUse:        "Listing currently open alerts, most urgent first.",
		WhenNot:          "Problems that already resolved in a window; use list_problem_window_events.",
		Description:      "List Coremetry Problems (alerts that fired). Default filters to status=open. Use priority=P1 for the most urgent. Each problem has rule_id + service + severity + first_seen + a priority reason explaining why it's at its current P1/P2/P3 tier. When Coremetry's deterministic correlation engine has synthesized a root-cause verdict for a problem, the row also carries rootCause {topSuspect, topScore, confidence} — treat it as the primary root-cause signal instead of guessing. Pass env to narrow to one deployment environment (service-scoped: problems of services that ran in that env).",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"status":  map[string]any{"type": "string", "enum": []string{"", "open", "resolved"}, "description": "Default 'open'."},
				"service": map[string]any{"type": "string", "description": "Filter to one service."},
				"env": map[string]any{
					"type":        "string",
					"description": "Deployment environment filter (e.g. 'int', 'uat', 'prep'). Problems carry no env dimension, so this is SERVICE-scoped: keeps problems whose service emitted spans in that env within the last hour, plus global service-less rules. Empty = all environments.",
				},
				"severity": map[string]any{"type": "string", "enum": []string{"", "critical", "warning", "info"}, "description": "Severity filter. Empty = all severities."},
				"priority": map[string]any{"type": "string", "enum": []string{"", "P1", "P2", "P3"}, "description": "Triage tier. P1=handle now."},
				"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Default 25."},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a listProblemsArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			// v0.9.576 — SAYFA BOYUTU ile CH TARAMASI ayrı.
			//
			// Öncesi: f.Limit = sayfa boyutu ve öncelik daraltması Go'da
			// SONRA yapılıyordu. Yani priority=P1 + limit=25 istemek "en
			// yeni 25 problemi tara, içinden P1'leri tut" demekti —
			// filoda yüzlerce P1 varken SIFIR sonuç dönebiliyordu.
			// make audit CHECK 8'in kovaladığı "LIMIT'ten sonra
			// filtrele" sınıfı; sayfa yolu bunu zaten doğru yapıyordu,
			// bu araç v0.9.554'te tuzağa düştü.
			page := clampLimit(a.Limit, 25, 200)
			f := chstore.ProblemFilter{
				Service:  a.Service,
				Env:      a.Env, // v0.8.398 — service-scoped env semantics (env_members.go)
				Severity: a.Severity,
				Limit:    page,
			}
			// "open" = çözülmemiş; üstlenilen satır status=acknowledged ile gelir.
			if a.Status == "" || a.Status == "open" {
				f = f.Ongoing()
			} else {
				f.Status = a.Status
			}
			// v0.9.583 — öncelik daraltması AÇIKÇA iki adım. Eskiden
			// ProblemFilter.Priority alanına yazılıyordu ama mağaza o
			// alana HİÇ bakmıyordu; alan silindi (bkz. problem.go).
			var prios []string
			if a.Priority != "" {
				prios = []string{a.Priority}
				// Daraltma Go'da olduğu için tarama genişler (kanonik
				// kural, sayfa yoluyla AYNI fonksiyondan).
				f.Limit = chstore.ProblemScanLimit(page, true)
			}
			rows, err := d.Store.ListProblems(ctx, f)
			if err != nil {
				return nil, err
			}
			// v0.9.554 — ÖNCELİK ZENGİNLEŞTİRMESİ. Öncesi: bu yol yalnız
			// EnrichProblemsWithRootCause çağırıyordu, yani dönen
			// satırlarda Priority BOŞ kalıyor ve omitempty ile JSON'dan
			// düşüyordu. Araç açıklaması ise modele P1/P2/P3
			// tier'larından bahsediyor — model de tier'ı UYDURUYORDU.
			// Operatörün "P1 alertleri karıştırıyor" şikâyetinin en
			// doğrudan kolu buydu: uydurulan tier hiçbir yüzeyle
			// eşleşmiyor, çünkü hiçbir yerden gelmiyor.
			rows = d.Store.EnrichProblemsForRead(ctx, rows, mcpDeployLookback)
			// priority argümanı SQL'de UYGULANMAZ (öncelik okuma anı
			// hesabı, CH satırında yok — problem.go:594-605). Daraltma
			// Go'da yapılmazsa argüman sessizce yok sayılır.
			rows = chstore.FilterProblemsByPriority(rows, prios)
			rows = chstore.SortProblemsByPriority(rows)
			// Genişletilmiş tarama SAYFAYA kırpılır — model 25 satır
			// istediyse 125 satır almasın.
			hasMore := len(rows) > page
			if len(rows) > page {
				rows = rows[:page]
			}
			// v0.8.394 (AI audit A1) — attach the persisted deterministic
			// root-cause hypothesis summary (rootCause {topSuspect, topScore,
			// confidence}) so the chat/MCP caller sees the same verdict the
			// /problems ribbon shows. One batched GetHypotheses read;
			// soft-fails to unenriched rows. Additive, omitempty field.
			rows = d.Store.EnrichProblemsWithRootCause(ctx, rows)
			res := map[string]any{"problems": rows, "count": len(rows), "has_more": hasMore} // v0.10.407 — sayfa doluysa "hepsi bu" değil (CoSRE denetimi M3)
			if ChatReadsOn(ctx) && len(rows) > 0 {                                           // kayıttaki değer ile şu anki ölçüm ayrı
				now, live := problemClock(ctx)
				res["problems"] = problemChatRows(rows, problemNowFor(ctx, d, rows, now, live), now)
				res["value_note"] = problemChatValueNote
			}
			if a.Env != "" {
				res["env"] = a.Env // echo the applied narrowing (v0.8.398)
			}
			return res, nil
		},
	}
}

// ─── list_anomalies ────────────────────────────────────────────

type listAnomaliesArgs struct {
	Service string `json:"service,omitempty"`
	Env     string `json:"env,omitempty"` // v0.10.1274 — servis-üyeliği env kapsamı
	RangeS  int    `json:"range_s,omitempty"`
	Limit   int    `json:"limit,omitempty"`
}

func listAnomaliesTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "list_anomalies",
		ShortDescription: "Son anomali olayları — 'baseline'a göre bir şey değişti' bildirimleri, sert alarm değil. service/env ile daralt (env servis üyeliğiyle).",
		WhenToUse:        "Behaviour-change notices for a service whose RED looks normal.",
		WhenNot:          "Fired alerts; use list_problems.",
		Description:      "List recent anomaly events (log-pattern + trace-op + ML detectors). Anomalies are 'something changed against baseline' notices — not hard alerts. Use this when investigating a service whose RED metrics look normal but the operator suspects a behavior shift. The service and env filters are applied in SQL before the limit; env is service-scoped (anomaly rows have no env column) and the result says so.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{"type": "string", "description": "Exact service name. Applied in SQL before the limit. Empty = whole fleet."},
				"env":     map[string]any{"type": "string", "description": "Deployment environment (deploy_env, e.g. 'int', 'uat', 'prep'). Anomaly events carry no env dimension, so this is SERVICE-SCOPED: only services that ran in that env (env_scope=service_membership in the result). Empty = all environments."},
				"range_s": map[string]any{"type": "integer", "minimum": 0, "maximum": 604800, "description": "Lookback seconds. Default 3600 (1h)."},
				"limit":   map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Default 25."},
			},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a listAnomaliesArgs
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &a); err != nil {
					return nil, fmt.Errorf("decode args: %w", err)
				}
			}
			rs := a.RangeS
			if rs == 0 {
				rs = 3600
			}
			from, _ := rangeWindow(ctx, rs)
			lim := clampLimit(a.Limit, 25, 200)
			// v0.10.1274 — servis ve env SQL'de (Services yuvası, v0.9.353):
			// eski yol filonun 4×'ini çekip Go'da süzüyordu (LIMIT'ten SONRA
			// süzme sınıfı — boş sonuç "bu serviste yok" demek değildi).
			es := resolveEnvMembers(ctx, d, a.Env)
			// v0.10.2081 — ML olayları da (chstore.ListAnomalyFeed; açıklama zaten "ML detectors" diyordu).
			rows, err := d.Store.ListAnomalyFeedStrict(ctx, anomalyToolFilter(from.UnixNano(), lim, a.Service, es))
			partial := errors.Is(err, chstore.ErrAnomalyFeedPartial)
			if err != nil && !partial {
				return nil, err
			}
			res := map[string]any{"anomalies": rows, "count": len(rows), "has_more": len(rows) >= lim} // v0.10.407 — sayfa doluysa "hepsi bu" değil (CoSRE denetimi M3)
			if len(rows) > 0 {
				res = withFieldLabels(res, "peakRatio", "currentRatio") // v0.10.2480 (G)
			}
			es.stamp(res)
			return stampAnomalyPartial(res, partial), nil
		},
	}
}

// stampAnomalyPartial — SAF: ML olayları okunamadıysa cevap "anomali yok"
// diye okunmasın.
func stampAnomalyPartial(out map[string]any, partial bool) map[string]any {
	if partial {
		out["ml_events_unread"] = true
	}
	return out
}

// anomalyToolFilter — list_anomalies'in store filtresi (saf, tablo testli):
// servis ve env-üyeliği Services yuvasında KESİŞİR; ikisi de yoksa nil.
func anomalyToolFilter(sinceNs int64, limit int, service string, es envScope) chstore.ListAnomalyEventsFilter {
	return chstore.ListAnomalyEventsFilter{
		SinceNs:  sinceNs,
		Limit:    limit,
		Services: scopeServices(service, es),
	}
}

// ─── search_logs ───────────────────────────────────────────────

// v0.10.944 — search_logs artık logs_tools.go'da (searchLogsV2Tool): kaynak
// durumu, ortam/cluster/namespace/pod süzgeci, eşleme raporu, UTC ISO zaman.

// ─── get_trace ─────────────────────────────────────────────────

// getTraceSpanCap — get_trace'in gövde tavanı (v0.9.1050, Faz 0.10).
// GetTrace LIMIT 50000'e dek span döndürür ve her span attr+resource
// map'leri + events JSON'u taşır: tek çağrı LLM bağlamını patlatabilir
// (setteki tek "get_* body bounded" ihlaliydi). 200 span tavanı ≈ makul
// bağlam; seçim capTraceSpans'te (hata-koruyan — v0.9.414 dersi: düz
// head-cap derindeki hatayı düşürür).
const getTraceSpanCap = 200

// capTraceSpans — saf, tablo-testli. len<=max ise aynen döner. Aşınca:
// ÖNCE tüm hata span'leri (waterfall'ın anlattığı şey), sonra süresi en
// uzun span'ler; sonuç başlangıç zamanına göre yeniden sıralanır ki
// kırpılmış şelale kronolojik okunur kalsın.
func capTraceSpans(spans []chstore.SpanRow, max int) ([]chstore.SpanRow, bool) {
	if max <= 0 || len(spans) <= max {
		return spans, false
	}
	picked := make([]chstore.SpanRow, 0, max)
	for _, sp := range spans {
		if sp.StatusCode == "error" {
			picked = append(picked, sp)
			if len(picked) == max {
				break
			}
		}
	}
	if len(picked) < max {
		rest := make([]chstore.SpanRow, 0, len(spans))
		for _, sp := range spans {
			if sp.StatusCode != "error" {
				rest = append(rest, sp)
			}
		}
		sort.SliceStable(rest, func(i, j int) bool { return rest[i].DurationMs > rest[j].DurationMs })
		need := max - len(picked)
		if need > len(rest) {
			need = len(rest)
		}
		picked = append(picked, rest[:need]...)
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].StartTime < picked[j].StartTime })
	return picked, true
}

// traceBodyPayload — get_trace tool'unun VE coremetry://trace/{id}
// resource'unun ortak gövde üreticisi (v0.9.1136). Tek üretici =
// iki yol tavanda/alan adlarında asla ayrışmaz; resource'un tavansız
// kaldığı yan kapı bu yüzden vardı.
func traceBodyPayload(traceID string, spans []chstore.SpanRow) map[string]any {
	total := len(spans)
	capped, truncated := capTraceSpans(spans, getTraceSpanCap)
	return map[string]any{
		"trace_id":         traceID,
		"spans":            capped,
		"span_count":       len(capped),
		"total_span_count": total,
		"truncated":        truncated,
	}
}

// v0.10.944 — get_trace artık trace_tools.go'da (getTraceAnalyzedTool): aynı 200
// span tavanı + analiz (öz süre, kritik yol toplanmadan, bağlam) + kaynak durumu.

// ─── query_metric ──────────────────────────────────────────────

// v0.10.944 — query_metric artık metrics_tools.go'da (queryMetricInvestigateTool):
// ortam/cluster/namespace/pod etiket eşlemesi, keşifle doğrulanan etiketler,
// trace_id etiket reddi, kaynak durumu, UTC ISO zaman.

// ─── render_chart ──────────────────────────────────────────────
// CoSRE Faz-2 — MCP-backed structured chart cards. The model calls
// this to show the operator a LIVE chart; the handler only validates
// + acknowledges. The chart itself is emitted server-side: the chat
// loop (internal/api/copilot_chat.go) turns the validated spec into a
// deterministic ```chart``` fence, and the frontend (CosreChart.tsx)
// draws it from real telemetry via spanMetricBatch. A gemma4-class
// small model never formats chart JSON itself.
//
// The metric whitelist MUST stay 1:1 with CosreChart's AGG_META keys
// (rate|error_rate|p50|p95|p99) — an unknown agg silently falls back
// to 'rate' on the frontend.

// renderChartMetrics is the agg whitelist — mirror of CosreChart's
// AGG_META keys.
var renderChartMetrics = map[string]bool{
	"rate": true, "error_rate": true, "p50": true, "p95": true, "p99": true,
}

type renderChartArgs struct {
	Service   string `json:"service"`
	Operation string `json:"operation,omitempty"`
	Metric    string `json:"metric,omitempty"`
	RangeS    int    `json:"range_s,omitempty"`
	// v0.9.1186 (Faz 4.4) — kırılım anahtarı. TEK anahtar ve KISA bir
	// beyaz liste: sohbet balonundaki ~560px kartta iki anahtarlı kırılım
	// seri sayısını çarpar, kırılım ise tam da okunabilirlik için var.
	GroupBy string `json:"group_by,omitempty"`
	// v0.10.545 (CoSRE v2 Faz 3.5) — karşılaştırma: aynı pencere bir gün /
	// bir hafta önce, KESİKLİ ikinci seri. Source: "span" (CH rollup) |
	// "metric" (VictoriaMetrics / metrik deposu, metric-red ucu). Operatör
	// kararı 2026-09-07: karşılaştırma VM'den → compare verilince source
	// varsayılanı "metric".
	Compare string `json:"compare,omitempty"`
	Source  string `json:"source,omitempty"`
}

// renderChartCompare — spec çıktısındaki compare nesnesi (nil = yok).
func renderChartCompare(a renderChartArgs) any {
	if a.Compare == "" {
		return nil
	}
	return map[string]any{"kind": a.Compare, "shiftS": renderChartCompareShift[a.Compare]}
}

// renderChartCompareShift — compare enum → saniye kaydırma.
var renderChartCompareShift = map[string]int64{"prev_day": 86400, "prev_week": 604800}

// renderChartGroupKeys — kırılım beyaz listesi.
//
// Motor (chstore.groupKeyExpr) çok daha fazlasını anlıyor (resource.*,
// span.*, op_group…) ama BURASI bir sohbet kartı: listeyi geniş tutmak,
// modele okunmaz bir kırılım seçme fırsatı vermek olurdu. Beşi de "bu
// grafikte NEDEN farklı davranıyor" sorusunun gerçek cevapları:
// hangi endpoint, hangi operasyon, hangi span türü, ok/hata, hangi komşu.
var renderChartGroupKeys = map[string]bool{
	"http.route": true, "name": true, "kind": true,
	"status": true, "peer": true,
}

// normalizeRenderChart applies the metric default + whitelist and the
// range_s clamp (default 30min, cap 7d — same band as rangeWindow).
// Pure — table-tested in tools_test.go. errMsg != "" means the metric
// is not chartable; the caller returns it as {ok:false, error} so the
// LLM can self-correct instead of getting an opaque tool error.
func normalizeRenderChart(a renderChartArgs) (norm renderChartArgs, errMsg string) {
	if a.Metric == "" {
		a.Metric = "error_rate"
	}
	if !renderChartMetrics[a.Metric] {
		return a, fmt.Sprintf("unknown metric %q — must be one of rate, error_rate, p50, p95, p99", a.Metric)
	}
	if a.RangeS <= 0 {
		a.RangeS = 1800
	}
	if a.RangeS > 7*86400 {
		a.RangeS = 7 * 86400
	}
	// v0.9.1186 — kırılım: boş serbest, tanınmayan REDDEDİLİR.
	//
	// Sessizce yok saymak (metric'in aksine, ki o da reddediyor) modelin
	// istediği kırılımı çizmeden "çizdim" demek olurdu ve operatör kartı
	// kırılımlı sanıp okurdu. Hata mesajı geçerli listeyi sayar ki model
	// kendini düzeltebilsin.
	if a.GroupBy != "" && !renderChartGroupKeys[a.GroupBy] {
		return a, fmt.Sprintf("unknown group_by %q — must be one of http.route, name, kind, status, peer", a.GroupBy)
	}
	if a.Compare != "" {
		if _, ok := renderChartCompareShift[a.Compare]; !ok {
			return a, fmt.Sprintf("unknown compare %q — must be prev_day or prev_week", a.Compare)
		}
		if a.Source == "" {
			a.Source = "metric" // v0.10.545 — karşılaştırma metrik deposundan (VM)
		}
		a.GroupBy = "" // kırılım + karşılaştırma aynı grafikte okunmaz
	}
	switch a.Source {
	case "", "span", "metric":
	default:
		return a, fmt.Sprintf("unknown source %q — must be span or metric", a.Source)
	}
	return a, ""
}

func renderChartTool(d Deps) mcp.Tool {
	return mcp.Tool{
		Name:             "render_chart",
		ShortDescription: "Operatöre CANLI grafik göster (istek hızı / hata oranı / gecikme yüzdeliği), servis + isteğe bağlı operasyon. 'Grafiğini göster' dendiğinde çağır; veri noktalarını sen anlatma.",
		WhenToUse:        "The user asks to see a chart of request rate, error rate or latency.",
		WhenNot:          "Answering with numbers; the chart data is not returned to you.",
		Description:      "Show the operator a LIVE chart of one RED metric (request rate, error rate, or a latency percentile) for a service, optionally narrowed to one operation. Call this when the operator asks to SEE a graph ('grafiğini göster', 'çiz', 'plot the error rate') or when a visual trend answers better than numbers. The server validates the service name and acknowledges. Inside the Coremetry chat the UI draws the chart from live telemetry, so restating the data points is redundant; plain MCP clients get only the validated spec (nothing is rendered) — fetch numbers with get_service_health / get_operation_health when the user needs them. Cheap: one service-name lookup, no span scan.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"service": map[string]any{
					"type":        "string",
					"description": "Exact service name to chart. Required. Must be an existing service — check with list_services if unsure.",
				},
				"operation": map[string]any{
					"type":        "string",
					"description": "Optional operation (span name) to narrow the chart to one endpoint, e.g. 'GET /orders/:id'. Empty = whole service.",
				},
				"metric": map[string]any{
					"type":        "string",
					"enum":        []string{"rate", "error_rate", "p50", "p95", "p99"},
					"description": "Which series to chart: rate (req/s), error_rate (%), or a latency percentile (ms). Default error_rate.",
				},
				"range_s": map[string]any{
					"type":        "integer",
					"minimum":     0,
					"maximum":     604800,
					"description": "Chart window in seconds. Default 1800 (30min), max 604800 (7d).",
				},
				"compare": map[string]any{
					"type":        "string",
					"enum":        []string{"prev_day", "prev_week"},
					"description": "Overlay the SAME window one day (prev_day) or one week (prev_week) earlier as a dashed second line. Use when the operator asks 'dün bu saatte de böyle miydi?', 'geçen haftaya göre', 'was it like this yesterday'. Reads the metrics store (VictoriaMetrics); group_by is ignored with compare.",
				},
				"source": map[string]any{
					"type":        "string",
					"enum":        []string{"span", "metric"},
					"description": "Data source: span (trace-derived rollups, default) or metric (metrics store / VictoriaMetrics — the same numbers Grafana shows). compare defaults to metric.",
				},
				"group_by": map[string]any{
					"type":        "string",
					"enum":        []string{"http.route", "name", "kind", "status", "peer"},
					"description": "Optional breakdown: draw ONE line per distinct value instead of a single total. Use it when the question is 'which one is different' — http.route (which endpoint), name (which operation), kind (server/client/producer/consumer), status (ok vs error), peer (which downstream). Omit for a single total line.",
				},
			},
			"required": []string{"service"},
		},
		Handler: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var a renderChartArgs
			if err := json.Unmarshal(raw, &a); err != nil {
				return nil, fmt.Errorf("decode args: %w", err)
			}
			if a.Service == "" {
				return nil, fmt.Errorf("service is required")
			}
			a, emsg := normalizeRenderChart(a)
			if emsg != "" {
				return map[string]any{"ok": false, "error": emsg}, nil
			}
			// Validate the service EXISTS under its exact name so the UI
			// never renders an empty chart for a hallucinated one. Same
			// picker-backed MV read the ServicePicker uses (cheap DISTINCT);
			// the ILIKE-substring result is exact-matched in Go — "checkout"
			// must not pass on the strength of "checkout-v2" existing.
			names, _, err := d.Store.ListServiceNames(ctx, a.Service, 50, 0)
			if err != nil {
				return nil, err
			}
			found := false
			for _, n := range names {
				if n == a.Service {
					found = true
					break
				}
			}
			if !found && metricOnlyService(ctx, d, a.Service) == a.Service {
				found = true // v0.10.2451 — span'siz metrik servisi: grafik metrik RED'den çizilir
			}
			if !found {
				// v0.10.464 (D3) — yakın adlar hatanın içinde: model bir sonraki
				// çağrıda tam adı kullanabilsin (tek aday → doğrudan onu öner).
				msg := fmt.Sprintf("service %q not found — check the exact name with list_services", a.Service)
				if exact, cands, ferr := resolveServiceFuzzy(ctx, d, a.Service); ferr == nil {
					if exact != "" {
						msg = fmt.Sprintf("service %q not found — did you mean %q? call again with the exact name", a.Service, exact)
					} else if len(cands) > 0 {
						msg = fmt.Sprintf("service %q not found — candidates: %s (ask the operator which one, then call again with the exact name)", a.Service, strings.Join(cands, ", "))
					}
				}
				return map[string]any{"ok": false, "error": msg}, nil
			}
			// spec keys mirror the frontend CosreChartSpec (service /
			// operation / agg / rangeS) — copilot_chat.go re-parses this
			// exact shape to build the ```chart``` fence.
			spec := map[string]any{"service": a.Service, "agg": a.Metric, "rangeS": a.RangeS}
			if a.Operation != "" {
				spec["operation"] = a.Operation
			}
			if a.GroupBy != "" {
				spec["groupBy"] = a.GroupBy
			}
			if c := renderChartCompare(a); c != nil { // v0.10.545 — karşılaştırma + kaynak
				spec["compare"] = c
			}
			if a.Source != "" {
				spec["source"] = a.Source
			}
			note := "grafik render edildi — operatörün sohbetine canlı veriyle gömülecek; veriyi ayrıca metinle tarif etme, ASCII grafik çizme."
			if !chatRendersCharts(ctx, d) {
				// Dış MCP istemcisi hiçbir şey çizmez: "çizildi, veriyi anlatma"
				// demek kullanıcıyı ne grafikli ne sayılı bırakırdı.
				note = "validated chart spec only — this client renders nothing; give numbers from get_service_health / get_operation_health if the user needs the data."
			}
			return map[string]any{
				"ok":   true,
				"spec": spec,
				"note": note,
			}, nil
		},
	}
}

// chatRendersCharts — çağrı uygulama içi CoSRE sohbetinden mi geliyor (grafik
// yalnız orada çizilir). Sohbet bağlamı ctx'te yoksa (dış MCP istemcisi)
// CtxGet hata döner.
func chatRendersCharts(ctx context.Context, d Deps) bool {
	if d.CtxGet == nil {
		return false
	}
	_, err := d.CtxGet(ctx)
	return err == nil
}

// runtimePods — the JVM pod reader, Store when none was injected.
func (d Deps) runtimePods() chstore.RuntimePodReader {
	if d.RuntimePods != nil {
		return d.RuntimePods
	}
	return d.Store
}

// renderToolsetFields — v0.10.1302: sonuç gövdesindeki işaretli metin
// alanlarını (string ya da []string) ctx'in araç setine göre basar; gövdeyi
// yerinde günceller ve döndürür. Saf üreticiler (ör. oracleOperationResult)
// işaretli metni taşır, handler basar — tek mekanizma mcp.ToolsetText.
func renderToolsetFields(ctx context.Context, body map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		switch v := body[k].(type) {
		case string:
			body[k] = mcp.ToolsetText(ctx, v)
		case []string:
			out := make([]string, len(v))
			for i, s := range v {
				out[i] = mcp.ToolsetText(ctx, s)
			}
			body[k] = out
		}
	}
	return body
}
