package api

// ai_evalset_lfmap.go — v0.10.2506: değerlendirme setinin döngü-önce yolu
// doğru ölçmesi için iki SAF parça. Yalnız puanlama ve rapor: sohbet yolu
// (katalog, istem, kademe sırası) değişmez.
//
//  1. YOL: bir vakayı / turu hangi yol cevapladı. Döngü-önce döngüsüne inen
//     tur etkileşim satırına loop_first rotasını yazar (chat_loop_first.go
//     noteLoopFirst); değerlendirme bunu sonuçtan OKUR, karar vermez.
//     v0.10.2510 — tek turlu ajan vakası da canlı loopFirst ayarını okur
//     (kullanıcının yolu); koşu isteğindeki "classicPath": true klasiğe sabitler.
//
//  2. ARAÇ EŞLEMESİ: fikstürlerin araç beklentileri klasik katalogun (ve
//     guided rotaların) adlarını taşır; döngü-önce turda model yalnız 12
//     aracı çağırabilir (mcptools.LoopFirstOrder). Tur döngü-önce yoldan
//     cevaplandıysa beklenen klasik araç, tablodaki döngü-önce karşılığıyla
//     da karşılanır; yasak klasik okuma karşılığıyla da ihlal edilir.
//     Karşılığı olmayan beklenti o yolda UYGULANAMAZ sayılır (kaldı değil).
//     Klasik yolun puanlaması bayt aynıdır.
//
// Tablo TEK veri yapısıdır (evalLoopFirstToolMap); gömülü kümelerde geçen her
// araç adı ya döngü-önce aracıdır, ya tabloda karşılığıyla, ya da "karşılığı
// yok" gerekçesiyle durur (TestEvalLoopFirstToolMapCoversEvalSets). Karşılık
// argüman duyarlıdır: get_db_health'i her service_health çağrısı değil,
// aspect=database olanı karşılar. Çağrı sayısı tavanları (maxToolCalls,
// maxCalls) ve metin kapıları eşlemeden ETKİLENMEZ.
//
// Oy ve triage düğmeleri burada da girdi değildir (TestEvalNeverReadsVotes
// ai_evalset_*.go'yu tarar).

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/cilcenk/coremetry/internal/mcptools"
)

// Yol değerleri (vaka sonucunun loopPath alanı; "" = sohbet yolu koşmadı).
const (
	evalPathLoopFirst = "loop_first"
	evalPathLegacy    = "legacy"
	evalPathMixed     = "mixed" // konuşma vakası: turların bir kısmı döngü-önce
)

// evalPathOfRoute — SAF: turun rotası → yol. Döngü-önce döngüsü cevapladıysa
// loop_first; guided, niyet, klasik döngü ve döngünün önünde kalan kademeler
// (wiki, RAG, sayfa aç) legacy.
func evalPathOfRoute(route string) string {
	if route == loopFirstRoute {
		return evalPathLoopFirst
	}
	return evalPathLegacy
}

// evalPathLabel — SAF: raporda okunur ad.
func evalPathLabel(p string) string {
	switch p {
	case evalPathLoopFirst:
		return "döngü-önce"
	case evalPathLegacy:
		return "klasik"
	case evalPathMixed:
		return "karışık"
	}
	return "—"
}

// evalPathCounts — yol başına sayım (vaka ya da tur).
type evalPathCounts struct {
	LoopFirst int `json:"loopFirst"`
	Legacy    int `json:"legacy"`
	Mixed     int `json:"mixed,omitempty"`
}

func (p *evalPathCounts) add(path string) {
	switch path {
	case evalPathLoopFirst:
		p.LoopFirst++
	case evalPathLegacy:
		p.Legacy++
	case evalPathMixed:
		p.Mixed++
	}
}

func (p evalPathCounts) total() int { return p.LoopFirst + p.Legacy + p.Mixed }

// isMixed — koşuda iki yol birden var mı.
func (p evalPathCounts) isMixed() bool {
	return p.Mixed > 0 || (p.LoopFirst > 0 && p.Legacy > 0)
}

// evalTurnPath — SAF: turun yolu. Saklı alan yoksa (v0.10.2506 öncesi koşu)
// turun saklı rotasından türetilir; cevapsız ve rotasız tur "" (ölçülmedi).
func evalTurnPath(t evalConvTurnResult) string {
	if t.LoopPath != "" {
		return t.LoopPath
	}
	if t.Route == "" && t.Tier == "" {
		return ""
	}
	return evalPathOfRoute(t.Route)
}

// evalJoinPaths — SAF: tur yolları → vaka yolu.
func evalJoinPaths(paths []string) string {
	var pc evalPathCounts
	for _, p := range paths {
		pc.add(p)
	}
	switch {
	case pc.LoopFirst > 0 && pc.Legacy > 0:
		return evalPathMixed
	case pc.LoopFirst > 0:
		return evalPathLoopFirst
	case pc.Legacy > 0:
		return evalPathLegacy
	}
	return ""
}

// evalCasePath — SAF: vaka sonucunun yolu. Saklı alan yoksa izden türetilir
// (ajan vakası: izin rotası; konuşma vakası: turlar); tek çağrılı vaka "".
func evalCasePath(c evalCaseResult) string {
	if c.LoopPath != "" {
		return c.LoopPath
	}
	if c.Agent != nil {
		return evalPathOfRoute(c.Agent.Route)
	}
	paths := make([]string, 0, len(c.Turns))
	for _, t := range c.Turns {
		paths = append(paths, evalTurnPath(t))
	}
	return evalJoinPaths(paths)
}

// evalCasePathCounts — SAF: koşunun vaka başına yol sayımı (yolu olmayan
// vaka sayılmaz); hiç yoksa nil.
func evalCasePathCounts(cases []evalCaseResult) *evalPathCounts {
	var pc evalPathCounts
	for _, c := range cases {
		pc.add(evalCasePath(c))
	}
	if pc.total() == 0 {
		return nil
	}
	return &pc
}

// evalPathSummary — SAF: sayım → tek satırlık özet ("" = ölçülen yok).
func evalPathSummary(pc *evalPathCounts, unit string) string {
	if pc == nil || pc.total() == 0 {
		return ""
	}
	parts := []string{fmt.Sprintf("döngü-önce %d", pc.LoopFirst), fmt.Sprintf("klasik %d", pc.Legacy)}
	if pc.Mixed > 0 {
		parts = append(parts, fmt.Sprintf("karışık %d", pc.Mixed))
	}
	out := strings.Join(parts, " · ") + " " + unit
	if pc.isMixed() {
		out += " — KARIŞIK koşu: sayılar iki yolun toplamıdır"
	}
	return out
}

// ── Araç eşlemesi ───────────────────────────────────────────────────────

// evalLFAlt — klasik bir aracın döngü-önce karşılığı. Arg boşsa aracın her
// çağrısı sayılır; doluysa çağrının o argümanı Vals içinden olmalıdır ("" =
// argüman verilmemiş, yani aracın varsayılanı).
type evalLFAlt struct {
	Tool string
	Arg  string
	Vals []string
}

func (a evalLFAlt) String() string {
	if a.Arg == "" {
		return a.Tool
	}
	vals := make([]string, 0, len(a.Vals))
	for _, v := range a.Vals {
		if v == "" {
			v = "varsayılan"
		}
		vals = append(vals, v)
	}
	return a.Tool + "[" + a.Arg + "=" + strings.Join(vals, "|") + "]"
}

// evalLFMapRow — tablonun bir satırı. Alts boşsa karşılığı yoktur ve Why
// gerekçeyi taşır.
type evalLFMapRow struct {
	Legacy string
	Alts   []evalLFAlt
	Why    string
}

func lfAny(tool string) evalLFAlt { return evalLFAlt{Tool: tool} }

func lfArg(tool, arg string, vals ...string) evalLFAlt {
	return evalLFAlt{Tool: tool, Arg: arg, Vals: vals}
}

// Karşılığı olmayan adların gerekçeleri.
const (
	lfNoCodeTurn     = "kod turu döngü-önce kipin dışında koşar; 12 araçta kaynak kod okuması yok"
	lfNoBusinessCode = "iş kodu çözümü 12 araçlık tabloda yok"
	lfNoAttrCatalog  = "öznitelik kataloğu 12 araçlık tabloda yok"
)

// Sık kullanılan karşılıklar (argüman adları mcptools.LF*Args şemasıdır).
var (
	lfAltHealth     = lfAny(mcptools.LFServiceHealthName)
	lfAltHealthDB   = lfArg(mcptools.LFServiceHealthName, "aspect", "database")
	lfAltHealthMsg  = lfArg(mcptools.LFServiceHealthName, "aspect", "messaging")
	lfAltHealthPods = lfArg(mcptools.LFServiceHealthName, "aspect", "pods")
	lfAltTeamSvcs   = lfArg(mcptools.LFTeamOverviewName, "view", "", "services")
	lfAltTeamProbs  = lfArg(mcptools.LFTeamOverviewName, "view", "problems")
	lfAltTeamExc    = lfArg(mcptools.LFTeamOverviewName, "view", "exceptions")
	lfAltProblems   = lfAny(mcptools.LFProblemsName)
	lfAltProbOpen   = lfArg(mcptools.LFProblemsName, "view", "", "open")
	lfAltProbRoot   = lfArg(mcptools.LFProblemsName, "view", "root_cause")
	lfAltProbWindow = lfArg(mcptools.LFProblemsName, "view", "window_events")
	lfAltErrFleet   = lfArg(mcptools.LFTopErrorsName, "breakdown", "", "services")
	lfAltErrOps     = lfArg(mcptools.LFTopErrorsName, "breakdown", "", "operations")
	lfAltErrExc     = lfArg(mcptools.LFTopErrorsName, "breakdown", "exceptions")
	lfAltTraces     = lfAny(mcptools.FindTracesName)
	lfAltExplain    = lfAny(mcptools.ExplainTraceName)
	lfAltLogs       = lfAny(mcptools.SearchLogsV2Name)
	lfAltMetric     = lfAny(mcptools.LFMetricChartName)
	lfAltCompare    = lfAny(mcptools.LFCompareWindowsName)
	lfAltCompareDep = lfArg(mcptools.LFCompareWindowsName, "baseline", "deploy")
	lfAltDeps       = lfAny(mcptools.LFDependenciesName)
	lfAltKnowledge  = lfAny("search_knowledge")
	lfAltResolve    = lfAny("resolve_entity")
)

// evalLoopFirstToolMap — klasik araç / guided rota adı → döngü-önce karşılığı.
// Dayanak: docs/cosre/loop-first-audit.md Bölüm 3 tablosu ("Emdiği guided
// rotalar") ve sarılan aracın işi. Sıra konu sırasıdır; arama evalLFRow ile.
var evalLoopFirstToolMap = []evalLFMapRow{
	// Servis sağlığı
	{Legacy: "get_service_health", Alts: []evalLFAlt{lfAltHealth}},
	{Legacy: "service_health_sweep", Alts: []evalLFAlt{lfAltHealth, lfAltTeamSvcs}},
	{Legacy: "list_services", Alts: []evalLFAlt{lfAltTeamSvcs, lfAltErrFleet}},
	{Legacy: "list_my_services", Alts: []evalLFAlt{lfAltTeamSvcs}},
	{Legacy: "get_db_health", Alts: []evalLFAlt{lfAltHealthDB}},
	{Legacy: "get_messaging_health", Alts: []evalLFAlt{lfAltHealthMsg}},
	{Legacy: "messaging_flow", Alts: []evalLFAlt{lfAltHealthMsg, lfArg(mcptools.LFMetricChartName, "metric", "kafka_lag")}},
	{Legacy: "get_pod_health", Alts: []evalLFAlt{lfAltHealthPods}},
	{Legacy: "list_pods", Alts: []evalLFAlt{lfAltHealthPods}},
	{Legacy: "list_anomalies", Alts: []evalLFAlt{lfAltHealth, lfAltProbWindow}},
	// Problemler
	{Legacy: "list_problems", Alts: []evalLFAlt{lfAltProbOpen, lfAltTeamProbs}},
	{Legacy: "open_problems", Alts: []evalLFAlt{lfAltProbOpen, lfAltTeamProbs}},
	{Legacy: "get_problem", Alts: []evalLFAlt{lfAltProblems}},
	{Legacy: "get_problem_root_cause", Alts: []evalLFAlt{lfAltProbRoot}},
	{Legacy: "root_cause", Alts: []evalLFAlt{lfAltProbRoot}},
	{Legacy: "list_problem_window_events", Alts: []evalLFAlt{lfAltProbWindow}},
	// Hata sıralaması ve uç noktalar
	{Legacy: "list_exception_groups", Alts: []evalLFAlt{lfAltErrExc, lfAltTeamExc}},
	{Legacy: "get_exception_samples", Alts: []evalLFAlt{lfAltErrExc, lfAltTeamExc}},
	{Legacy: "service_exceptions", Alts: []evalLFAlt{lfAltErrExc, lfAltTeamExc}},
	{Legacy: "top_error_operations", Alts: []evalLFAlt{lfAltErrOps}},
	{Legacy: "get_operation_health", Alts: []evalLFAlt{lfAltErrOps}},
	{Legacy: "list_operations", Alts: []evalLFAlt{lfAltErrOps}},
	{Legacy: "endpoint_metrics", Alts: []evalLFAlt{lfAltErrOps, lfArg(mcptools.LFMetricChartName, "metric", "http_5xx", "http_rps", "http_p99", "http_p95")}},
	{Legacy: "endpoint_lookup", Alts: []evalLFAlt{lfAltResolve, lfAltTraces}},
	// Trace
	{Legacy: "query_traces", Alts: []evalLFAlt{lfAltTraces}},
	{Legacy: "search_traces", Alts: []evalLFAlt{lfAltTraces}},
	{Legacy: "slow_traces", Alts: []evalLFAlt{lfAltTraces}},
	{Legacy: "trace_stats", Alts: []evalLFAlt{lfAltTraces}},
	{Legacy: "get_trace", Alts: []evalLFAlt{lfAltExplain}},
	// Log
	{Legacy: "query_logs", Alts: []evalLFAlt{lfAltLogs}},
	{Legacy: "log_errors", Alts: []evalLFAlt{lfAltLogs}},
	{Legacy: "log_patterns", Alts: []evalLFAlt{lfAltLogs}},
	{Legacy: "get_log_histogram", Alts: []evalLFAlt{lfAltLogs}},
	{Legacy: "explain_log_spike", Alts: []evalLFAlt{lfAltLogs}},
	{Legacy: "get_logs_for_trace", Alts: []evalLFAlt{lfAltLogs, lfAltExplain}},
	// Metrik
	{Legacy: "query_metric", Alts: []evalLFAlt{lfAltMetric}},
	{Legacy: "query_metrics", Alts: []evalLFAlt{lfAltMetric}},
	{Legacy: "cluster_metric", Alts: []evalLFAlt{lfArg(mcptools.LFMetricChartName, "metric", "cpu", "memory"), lfArg(mcptools.LFServiceHealthName, "aspect", "resources", "pods")}},
	// Kıyas ve deploy
	{Legacy: "compare_periods", Alts: []evalLFAlt{lfAltCompare}},
	{Legacy: "compare_baseline", Alts: []evalLFAlt{lfAltCompare}},
	{Legacy: "window_compare", Alts: []evalLFAlt{lfAltCompare}},
	{Legacy: "deploy_impact", Alts: []evalLFAlt{lfAltCompareDep}},
	{Legacy: "list_deploys", Alts: []evalLFAlt{lfAltCompareDep}},
	{Legacy: "list_deployments", Alts: []evalLFAlt{lfAltCompareDep}},
	{Legacy: "get_deploy_diff", Alts: []evalLFAlt{lfAltCompareDep}},
	{Legacy: "get_correlated_changes", Alts: []evalLFAlt{lfAltCompare, lfAltProbWindow}},
	// Bağımlılıklar
	{Legacy: "get_topology", Alts: []evalLFAlt{lfAltDeps}},
	{Legacy: "downstream_calls", Alts: []evalLFAlt{lfAltDeps}},
	{Legacy: "dependency_path", Alts: []evalLFAlt{lfAltDeps}},
	{Legacy: "get_blast_radius", Alts: []evalLFAlt{lfAltDeps}},
	// Bilgi
	{Legacy: "get_runbook", Alts: []evalLFAlt{lfAltKnowledge}},
	// Karşılığı yok
	{Legacy: "read_source_code", Why: lfNoCodeTurn},
	{Legacy: "search_code", Why: lfNoCodeTurn},
	{Legacy: "resolve_business_code", Why: lfNoBusinessCode},
	{Legacy: "describe_attributes", Why: lfNoAttrCatalog},
}

// evalLFRowIndex — ad → tablo satırı (ilk kullanımda değil, paket yüklenirken).
var evalLFRowIndex = func() map[string]int {
	idx := make(map[string]int, len(evalLoopFirstToolMap))
	for i, r := range evalLoopFirstToolMap {
		idx[r.Legacy] = i
	}
	return idx
}()

// evalLFRow — SAF: adın tablo satırı.
func evalLFRow(name string) (evalLFMapRow, bool) {
	i, ok := evalLFRowIndex[name]
	if !ok {
		return evalLFMapRow{}, false
	}
	return evalLoopFirstToolMap[i], true
}

// evalLFHasEquiv — SAF: ad döngü-önce turda karşılanabilir mi (kendisi 12
// araçtan biri ya da tabloda karşılığı var).
func evalLFHasEquiv(name string) bool {
	if mcptools.IsLoopFirstTool(name) {
		return true
	}
	r, ok := evalLFRow(name)
	return ok && len(r.Alts) > 0
}

// evalLFWhyNot — SAF: karşılığı olmayan adın gerekçesi.
func evalLFWhyNot(name string) string {
	if r, ok := evalLFRow(name); ok && r.Why != "" {
		return r.Why
	}
	return "eşleme tablosunda yok"
}

// evalLFCall — puanlamanın gördüğü bir çağrı (ad + ham argüman JSON'u).
type evalLFCall struct {
	Name string
	Args string
}

// evalLFAltMatches — SAF: çağrı bu karşılığı karşılıyor mu. Argüman okunamazsa
// (bozuk / kırpılmış JSON) değer verilmemiş sayılır.
func evalLFAltMatches(alt evalLFAlt, call evalLFCall) bool {
	if call.Name != alt.Tool {
		return false
	}
	if alt.Arg == "" {
		return true
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(call.Args), &m)
	v, _ := m[alt.Arg].(string)
	v = strings.TrimSpace(v)
	for _, want := range alt.Vals {
		if v == want {
			return true
		}
	}
	return false
}

// evalLFSatisfiedBy — SAF: klasik adı karşılayan döngü-önce çağrısı (yoksa
// ok=false). Adın kendisiyle eşleşme çağıranın işidir.
func evalLFSatisfiedBy(legacy string, calls []evalLFCall) (alt evalLFAlt, ok bool) {
	r, found := evalLFRow(legacy)
	if !found {
		return evalLFAlt{}, false
	}
	for _, a := range r.Alts {
		for _, c := range calls {
			if evalLFAltMatches(a, c) {
				return a, true
			}
		}
	}
	return evalLFAlt{}, false
}

// evalLFAltsText — SAF: adın karşılıkları, ihlal mesajı için ("" = yok / ad
// zaten döngü-önce aracı).
func evalLFAltsText(legacy string) string {
	r, ok := evalLFRow(legacy)
	if !ok || len(r.Alts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(r.Alts))
	for _, a := range r.Alts {
		parts = append(parts, a.String())
	}
	return strings.Join(parts, " | ")
}

// evalLFPathSuffix — SAF: döngü-önce yolda kalan araç ihlalinin eki (klasik
// yolda "", mesaj bayt aynı).
func evalLFPathSuffix(lf bool) string {
	if !lf {
		return ""
	}
	return " (döngü-önce yol; karşılıklar da çağrılmadı)"
}

// evalLFWantSuffix — SAF: tek adın ihlal eki; karşılığı adıyla söyler.
func evalLFWantSuffix(lf bool, legacy string) string {
	if !lf {
		return ""
	}
	if alts := evalLFAltsText(legacy); alts != "" {
		return " (döngü-önce karşılığı " + alts + " da çağrılmadı)"
	}
	return " (döngü-önce yol)"
}

// evalLFNAPrefix — uygulanamaz gerekçesinin sabit başı; karne atlanan vakaları
// bununla sayar (v0.10.2533, evalLFSkippedLine).
const evalLFNAPrefix = "döngü-önce yolda uygulanamaz: beklenen aracın karşılığı yok: "

// evalLFNotApplicable — SAF: beklenti döngü-önce yolda karşılanamıyorsa neden
// metni ("" = uygulanabilir). expected'ın HER adı, anyOf'un EN AZ BİR adı
// karşılanabilir olmalıdır. Yol döngü-önce değilse her zaman "".
func evalLFNotApplicable(path string, expected, anyOf []string) string {
	if path != evalPathLoopFirst {
		return ""
	}
	var missing []string
	for _, n := range expected {
		if !evalLFHasEquiv(n) {
			missing = append(missing, n+" ("+evalLFWhyNot(n)+")")
		}
	}
	if len(anyOf) > 0 {
		some := false
		for _, n := range anyOf {
			some = some || evalLFHasEquiv(n)
		}
		if !some {
			for _, n := range anyOf {
				missing = append(missing, n+" ("+evalLFWhyNot(n)+")")
			}
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return evalLFNAPrefix + strings.Join(missing, "; ")
}

// evalLFHarnessGap — evalAgentHarnessGap'in döngü-önce hâli (SAF): beklenen
// araç, kendisi ya da karşılıklarından biri bu turun kataloğunda sunulduysa
// sunulmuş sayılır. offered nil ya da vaka döngü sondası değilse "".
func evalLFHarnessGap(c evalCase, offered []string) string {
	if offered == nil || !evalAgentLoopProbe(c) {
		return ""
	}
	have := make(map[string]bool, len(offered))
	for _, n := range offered {
		have[n] = true
	}
	reachable := func(name string) bool {
		if have[name] {
			return true
		}
		r, _ := evalLFRow(name)
		for _, a := range r.Alts {
			if have[a.Tool] {
				return true
			}
		}
		return false
	}
	var missing []string
	for _, n := range c.Expect.ExpectedTools {
		if !reachable(n) {
			missing = append(missing, n)
		}
	}
	if len(c.Expect.AnyOfTools) > 0 {
		hit := false
		for _, n := range c.Expect.AnyOfTools {
			hit = hit || reachable(n)
		}
		if !hit {
			missing = append(missing, c.Expect.AnyOfTools...)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("harness: beklenen araç(lar) ve döngü-önce karşılıkları bu turun kataloğunda sunulmuyor: %v", missing)
}

// evalConvLFCalls — SAF: konuşma turunun okumaları → eşleme girdisi.
func evalConvLFCalls(calls []evalConvCall) []evalLFCall {
	out := make([]evalLFCall, 0, len(calls))
	for _, c := range calls {
		out = append(out, evalLFCall{Name: c.Name, Args: string(c.Args)})
	}
	return out
}

// v0.10.2569 — döngü-önce argüman karşılıkları (prod eval ev-mxaphl56-60a8:
// detail-* vakaları klasik argüman adıyla puanlanıyordu; find_traces'i
// varsayılan sort_by ile, ya da tenant.id'yi filters ile çağıran model
// kalıyordu). Yalnız ANLAMCA AYNI olan eşlenir. v0.10.2583'ten beri
// find_traces http_status (sınıf dahil) / pod, search_logs pod / order /
// match / exclude ADIYLA alır (doğrudan eşleşir).

// evalLFArgDefaults — aracın şemadaki varsayılanı: model yazmasa da geçerli.
var evalLFArgDefaults = map[string]map[string]string{
	mcptools.FindTracesName:   {"sort_by": "recent"},
	mcptools.SearchLogsV2Name: {"order": "newest"}, // v0.10.2591 — şema: "Default newest."
}

// evalLFMetricFamily — klasik query_metrics family → metric_chart metric.
var evalLFMetricFamily = map[string]string{"jvm_threads": "threads", "db_pool": "db_pool",
	"jvm_heap": "jvm_heap", "jvm_gc": "jvm_gc", "cpu": "cpu", "memory": "memory"}

// evalLFArgMatches — SAF: döngü-önce çağrısı tek bir klasik argümanı
// karşılıyor mu. m çağrının ham argümanları.
func evalLFArgMatches(tool, key, want string, m map[string]any) bool {
	want = strings.TrimSpace(want)
	got := evalArgValue(m[key])
	if strings.EqualFold(got, want) {
		return true
	}
	if got == "" && strings.EqualFold(evalLFArgDefaults[tool][key], want) {
		return true
	}
	// v0.10.2591 — pencere: döngü-önce araçları göreli range_s alır, çıpa
	// bağlamdadır (rangeWindow). Klasik window enum'u süresiyle karşılanır.
	if key == "window" {
		d, ok := parseWindowLabel(want)
		return ok && evalArgValue(m["range_s"]) == strconv.FormatInt(int64(d.Seconds()), 10)
	}
	switch tool {
	case mcptools.FindTracesName:
		switch key {
		case "attr_key":
			return evalLFFilterHas(m, func(k, _ string) bool { return strings.EqualFold(k, want) })
		case "attr_value":
			return evalLFFilterHas(m, func(_, v string) bool { return strings.EqualFold(v, want) })
		case "http_status": // yalnız tam kod: "5xx" aralığının karşılığı yok
			return evalLFFilterHas(m, func(k, v string) bool { return strings.Contains(k, "status_code") && v == want })
		case "pod":
			return evalLFFilterHas(m, func(k, v string) bool { return strings.Contains(k, "pod") && strings.EqualFold(v, want) })
		}
	case mcptools.LFTopErrorsName:
		// v0.10.2599 — durum kodu kırılımı bütün kodları (sınıf dahil) sayar:
		// sayım / oran sorusunda http_status beklentisini karşılar.
		if key == "http_status" {
			return strings.EqualFold(evalArgValue(m["breakdown"]), "status")
		}
	case mcptools.SearchLogsV2Name:
		if key == "text" {
			return want != "" && strings.Contains(strings.ToLower(evalArgValue(m["words"])), strings.ToLower(want))
		}
	case mcptools.LFMetricChartName:
		switch key {
		case "family":
			f, ok := evalLFMetricFamily[want]
			return ok && strings.EqualFold(evalArgValue(m["metric"]), f)
		case "pod": // pod kırılımı o pod'u içerir
			return strings.EqualFold(evalArgValue(m["group_by"]), "pod")
		}
	}
	return false
}

// evalLFFilterHas — SAF: find_traces filters dizisinde koşulu tutan öğe var mı.
func evalLFFilterHas(m map[string]any, ok func(key, value string) bool) bool {
	arr, _ := m["filters"].([]any)
	for _, it := range arr {
		f, _ := it.(map[string]any)
		if f == nil {
			continue
		}
		k := strings.ToLower(evalArgValue(f["key"]))
		if v := evalArgValue(f["value"]); ok(k, v) {
			return true
		}
		vals, _ := f["values"].([]any)
		for _, v := range vals {
			if ok(k, evalArgValue(v)) {
				return true
			}
		}
	}
	return false
}

// evalLFRouteTools — v0.10.2593 (prod eval ev-mxbr8xqb-af94: Gerçek Sorular'ın
// 14 vakası "tier loop, want guided" ile kalıyordu): guided rotanın işini gören
// döngü-önce araçları. Biri çağrıldıysa rota beklentisi döngü-önce yolda tutar.
var evalLFRouteTools = map[string][]string{
	"service_health":      {mcptools.LFServiceHealthName},
	"service_healthcheck": {mcptools.LFServiceHealthName},
	"trace_search":        {mcptools.FindTracesName},
	"family_traces":       {mcptools.FindTracesName},
	"endpoint_candidates": {mcptools.LFServiceHealthName, mcptools.FindTracesName, mcptools.LFMetricChartName},
	"log_errors":          {mcptools.SearchLogsV2Name, mcptools.LFTopErrorsName},
	"service_exceptions":  {mcptools.LFTopErrorsName},
	"root_cause":          {mcptools.LFDependenciesName, mcptools.LFServiceHealthName, mcptools.LFCompareWindowsName},
	"service_topology":    {mcptools.LFDependenciesName},
	"messaging_health":    {mcptools.LFDependenciesName, mcptools.LFMetricChartName, mcptools.LFServiceHealthName},
	"deploy_impact":       {mcptools.LFCompareWindowsName, mcptools.LFServiceHealthName},
	"problems":            {mcptools.LFProblemsName},
}

// evalLFRouteFails — SAF: döngü-önce turda guided rota beklentisinin ihlali.
// Rota yoksa yalnız kademe beklentisiydi (yol yeter); tabloda olmayan rota
// karşılıksızdır ve eskisi gibi kalır.
func evalLFRouteFails(route string, tried map[string]bool) []string {
	if route == "" {
		return nil
	}
	alts, ok := evalLFRouteTools[route]
	if !ok {
		return []string{fmt.Sprintf("route %q: döngü-önce karşılığı yok", route)}
	}
	for _, a := range alts {
		if tried[a] {
			return nil
		}
	}
	return []string{fmt.Sprintf("route %q: döngü-önce karşılığı (%s) çağrılmadı", route, strings.Join(alts, "|"))}
}
