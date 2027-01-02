package api

// chat_step_summary_tr.go — 2026-12-17 (prod dışa aktarımı, operatör onayı):
// modelsiz kanıt özetinin OKUNUR satırları. Model cevap yazmadığında (boş
// cevap, süre sınırı, yineleme düşüşü) kullanıcı araç adını ve ham JSON'u
// görüyordu; şimdi satır "neye bakıldı (kapsam) — ne çıktı" der.
//
// İlke: yorum yok, uydurma yok. Satır yalnız aracın adı, argümanı ve
// sonucunun ÜST düzey alanlarından kurulur; tanınmayan biçim "veri okundu"
// olur, ham JSON metne hiçbir hâlde girmez.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	agenttools "github.com/cilcenk/coremetry/internal/ai/agent/tools"
	"github.com/cilcenk/coremetry/internal/mcp"
	"github.com/cilcenk/coremetry/internal/mcptools"
	"github.com/cilcenk/coremetry/internal/sourcestate"
)

const (
	stepSummaryScopeRunes = 64 // kapsamdaki bir değerin tavanı
	stepSummaryNames      = 3  // ad çözümünde yazılan en çok aday
	stepSummaryFacts      = 4  // satırdaki en çok ölçüm
)

// stepOutcomeOpaque — okundu ama tek cümlelik sonucu yok; düz özette yazılmaz.
const stepOutcomeOpaque = "veri okundu"

// stepOutcomeKind — satırın sonucu (özetin baş cümlesini seçer).
type stepOutcomeKind int

const (
	stepOutcomeData  stepOutcomeKind = iota // veri döndü
	stepOutcomeEmpty                        // okundu, kayıt yok
	stepOutcomeError                        // okunamadı
)

// toolStepLine — bir çağrının özet satırı. "" Outcome = kurulmadı.
type toolStepLine struct {
	Tool    string
	Title   string // "Trace araması"
	Scope   string // "`orders-api`, son 3 saat" ya da ""
	Outcome string // "kayıt yok"
	Kind    stepOutcomeKind
	Href    string
}

// stepTitleByTool — aracın kullanıcıya okunan adı. Haritada olmayan araç
// evresinden ("Log okuması"), o da yoksa kendi adından okunur.
var stepTitleByTool = map[string]string{
	"find_traces": "Trace araması", "query_traces": "Trace araması", "search_traces": "Trace araması", "traces_search": "Trace araması",
	"trace_stats": "Trace istatistikleri", "get_trace": "Trace ayrıntısı", "explain_trace": "Trace ayrıntısı",
	"find_trace_by_request_id": "İstek kimliğiyle trace araması", "find_trace_by_span": "Span kimliğiyle trace araması",
	"search_logs": "Log araması", "query_logs": "Log araması", "get_logs_for_trace": "Trace'in logları",
	"log_patterns": "Log kalıpları", "get_log_histogram": "Log dağılımı", "explain_log_spike": "Log artışı incelemesi",
	"query_metrics": "Metrik sorgusu", "query_metric": "Metrik sorgusu", "endpoint_metrics": "Endpoint metrikleri",
	"compare_periods": "Dönem kıyası", "compare_baseline": "Normaliyle kıyas",
	"get_service_health": "Servis sağlığı", "explain_service_health": "Servis sağlığı", "service_health_sweep": "Servis taraması",
	"get_operation_health": "Operasyon sağlığı", "get_db_health": "Veritabanı sağlığı", "get_messaging_health": "Kuyruk sağlığı",
	"list_slo_status": "SLO durumu", "downstream_calls": "Giden çağrılar", "dependency_path": "Bağımlılık yolu",
	"list_services": "Servis listesi", "list_my_services": "Takımın servisleri", "list_operations": "Operasyon listesi",
	"list_problems": "Problem listesi", "open_problems": "Açık problemler", "get_problem": "Problem ayrıntısı",
	"get_problem_root_cause": "Problemin kök nedeni", "list_anomalies": "Anomali listesi",
	"list_exception_groups": "Exception grupları", "get_exception_samples": "Exception örnekleri",
	"get_topology": "Topoloji", mcptools.ListHostsName: "Sunucular", "list_pods": "Pod listesi", "get_pod_health": "Pod sağlığı",
	"list_deploys": "Deploy listesi", "list_deployments": "Deploy listesi", "deploy_impact": "Deploy etkisi",
	"search_knowledge": "Doküman araması", "search_wiki": "Wiki araması", "read_source_code": "Kaynak kod okuması",
	"resolve_entity": "Ad çözümü", "resolve_business_code": "İş kodu çözümü", "resolve_oracle_operation": "Oracle operasyonu çözümü",
	"render_chart": "Grafik", mcptools.TraceWhereName: "Trace'in koştuğu yer", mcptools.LFServiceHealthName: "Servis sağlığı",
	mcptools.LFTeamOverviewName: "Takım durumu", mcptools.LFProblemsName: "Açık problemler", mcptools.LFTopErrorsName: "En sık hatalar",
	mcptools.LFMetricChartName: "Metrik grafiği", mcptools.LFCompareWindowsName: "Dönem kıyası", mcptools.LFDependenciesName: "Bağımlılıklar",
	opPrefetchTool: "Operasyon özeti", opDrillTool: "En yavaş trace'ler", opEndpointExTool: "Endpoint hataları",
	opExceptionsTool: "Operasyon hataları", opClusterTool: "Cluster kıyası",
}

func stepTitleTR(tool string) string {
	if t := stepTitleByTool[tool]; t != "" {
		return t
	}
	if p := stepPhaseTR(tool); p != "" {
		return p + " okuması"
	}
	return "`" + strings.ReplaceAll(tool, "`", "'") + "`"
}

// stepScopeArgs — kapsamı anlatan argümanlar; ilk iki dolu alan yazılır
// (dar olan önce: kimlik, pod, servis, operasyon, aranan sözcük).
var stepScopeArgs = []string{"trace_id", "span_id", "problem_id", "request_id", "fingerprint", "pod", "database", "service", "endpoint", "operation",
	"workload", "namespace", "words", "query", "q", "code", "name", "text", "team"}

// stepScopeTR — SAF: "`orders-api`, `timeout`, son 3 saat".
func stepScopeTR(args json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(args, &m) != nil {
		return ""
	}
	var parts []string
	for _, k := range stepScopeArgs {
		if len(parts) == 2 {
			break
		}
		if v := oneLine(argStr(m, k)); v != "" {
			v = "`" + strings.ReplaceAll(clipRunes(v, stepSummaryScopeRunes), "`", "'") + "`"
			if !containsFold(parts, v) {
				parts = append(parts, v)
			}
		}
	}
	if r, ok := m["range_s"].(float64); ok && r >= 60 {
		parts = append(parts, fmtRangeTR(int64(r)))
	}
	return strings.Join(parts, ", ")
}

// stepErrorTR — hata sınıfının Türkçesi (mcp.ToolErr*; kapalı küme dışı → "okunamadı").
func stepErrorTR(class string) string {
	switch class {
	case mcp.ToolErrTimeout:
		return "zaman aşımına uğradı"
	case mcp.ToolErrBackendUnavailable:
		return "kaynağa ulaşılamadı"
	case mcp.ToolErrNotFound:
		return "bulunamadı"
	case mcp.ToolErrUnauthorized:
		return "kaynak erişim izni vermedi"
	case mcp.ToolErrCancelled:
		return "yarıda kesildi"
	case mcp.ToolErrBadArgs:
		return "sorgu geçersizdi"
	}
	return "okunamadı"
}

// summarizeStep — SAF: araç + argüman + TAM sonuç → özet satırı.
func summarizeStep(tool string, args json.RawMessage, content string, isErr bool) toolStepLine {
	s := toolStepLine{Tool: tool, Title: stepTitleTR(tool), Scope: stepScopeTR(args)}
	s.Outcome, s.Kind = stepOutcomeTR(content, isErr)
	return s
}

// summarizeLoopStep — döngü çağrısı: satır TAM sonuçtan; kaynak kod okuyan
// araçlarda yalnız referans önizlemesinden (kod metni özete girmez).
func summarizeLoopStep(tool string, args json.RawMessage, content, preview string, isErr bool) toolStepLine {
	if tool == mcptools.SourceCodeToolName || tool == mcptools.RepoOverviewToolName {
		s := summarizeStep(tool, args, preview, isErr)
		if ref := oneLine(preview); !isErr && ref != "" && ref[0] != '{' && ref[0] != '[' {
			s.Outcome = clipRunes(ref, stepSummaryScopeRunes) // önizleme yalnız dosya ve satırdır
		}
		return s
	}
	return summarizeStep(tool, args, content, isErr)
}

// stepOutcomeTR — SAF: sonucun tek cümlelik hâli. Kaynaklardan biri
// okunamadıysa satır bunu söyler; "kayıt yok" tek başına kalmaz.
func stepOutcomeTR(content string, isErr bool) (string, stepOutcomeKind) {
	out, kind := stepResultTR(content, isErr)
	if isErr || kind == stepOutcomeError {
		return out, kind
	}
	for _, src := range stepSourceStatuses(content) {
		if !(sourcestate.Status{State: sourcestate.State(src.State)}).Usable() {
			if kind == stepOutcomeEmpty {
				kind = stepOutcomeError
			}
			return out + "; bir kaynak okunamadı", kind
		}
	}
	return out, kind
}

func stepResultTR(content string, isErr bool) (string, stepOutcomeKind) {
	c := strings.TrimSpace(content)
	var m map[string]any
	isObj := json.Unmarshal([]byte(c), &m) == nil && m != nil
	if isErr {
		class, _ := m["error"].(string)
		if class == mcp.ToolErrNotFound {
			return stepErrorTR(class), stepOutcomeEmpty
		}
		return stepErrorTR(class), stepOutcomeError
	}
	if c == "" || c == "null" {
		return "kayıt yok", stepOutcomeEmpty
	}
	if !isObj {
		var arr []any
		if json.Unmarshal([]byte(c), &arr) == nil {
			return stepCountTR(len(arr), false)
		}
		if c[0] == '{' || c[0] == '[' { // kırpılmış önizleme: içerik yazılmaz
			return stepOutcomeOpaque, stepOutcomeData
		}
		return stepOutcomeOpaque, stepOutcomeData // düz metin araç çıktısı modele yazılmıştır; kullanıcıya gösterilmez
	}
	if stepSourcesAllFailed(stepSourceStatuses(c)) {
		return "kaynak okunamadı", stepOutcomeError
	}
	if f, ok := m["found"].(bool); ok && !f {
		return "bulunamadı", stepOutcomeEmpty
	}
	if tel, _ := m["telemetry"].(string); tel == "none" {
		return "bu pencerede telemetri yok", stepOutcomeEmpty
	}
	if names, ok := stepCandidateNames(m); ok {
		if len(names) == 0 {
			return "eşleşen ad yok", stepOutcomeEmpty
		}
		return "en yakın ad: " + strings.Join(names, ", "), stepOutcomeData
	}
	if e, _ := m["empty"].(bool); e || agenttools.IsEmptyToolResult(c) { // boşluk kuralı tek yerde (tools/stuck.go)
		return "kayıt yok", stepOutcomeEmpty
	}
	more, _ := m["has_more"].(bool)
	for _, k := range []string{"total", "count"} {
		if n, ok := m[k].(float64); ok && n >= 0 {
			return stepCountTR(int(n), more)
		}
	}
	if facts := stepFactsTR(m); facts != "" {
		return facts, stepOutcomeData
	}
	if n, ok := stepOnlyList(m); ok {
		return stepCountTR(n, more)
	}
	return stepOutcomeOpaque, stepOutcomeData
}

func stepCountTR(n int, more bool) (string, stepOutcomeKind) {
	switch {
	case n == 0:
		return "kayıt yok", stepOutcomeEmpty
	case more:
		return "en az " + strconv.Itoa(n) + " kayıt", stepOutcomeData
	}
	return strconv.Itoa(n) + " kayıt", stepOutcomeData
}

// stepCandidateNames — ad çözümü sonucunun adayları (ok=false: aday alanı yok).
func stepCandidateNames(m map[string]any) ([]string, bool) {
	list, ok := m["candidates"].([]any)
	if !ok {
		return nil, false
	}
	var out []string
	for _, x := range list {
		name, _ := x.(string)
		if o, isObj := x.(map[string]any); isObj {
			name = argStr(o, "name")
		}
		if name = oneLine(name); name == "" {
			continue
		}
		if name = "`" + strings.ReplaceAll(clipRunes(name, stepSummaryScopeRunes), "`", "'") + "`"; containsFold(out, name) {
			continue
		}
		if out = append(out, name); len(out) == stepSummaryNames {
			break
		}
	}
	if len(out) == 0 && len(list) > 0 {
		return nil, false // adı okunamayan adaylar: genel kural saysın
	}
	return out, true
}

// stepFactKeys — satıra yazılan ölçümler (sıra = yazım sırası; ad = alanın
// araçlardaki yazımları). Birimi adından belli olmayan alan (error_rate: oran
// mı yüzde mi) yazılmaz.
var stepFactKeys = []struct {
	format string
	keys   []string
}{
	{"%s çağrı", []string{"requests", "calls", "request_count"}},
	{"p50 %s ms", []string{"p50_ms"}},
	{"ortalama %s ms", []string{"avg_ms", "avgDurationMs"}},
	{"p95 %s ms", []string{"p95_ms"}},
	{"p99 %s ms", []string{"p99_ms", "p99DurationMs"}},
	{"süre %s ms", []string{"duration_ms"}},
	{"hata oranı %%%s", []string{"error_rate_pct", "error_pct"}},
	{"5xx %%%s", []string{"err5xx_pct"}},
	{"%s açık problem", []string{"open_problems"}},
}

// stepFactScopes — ölçümlerin durduğu yer ve (varsa) kıyas dönemi. İlk dolu
// yer yazılır; kıyas değeri yalnız adı belli dönem çiftinden gelir.
var stepFactScopes = []struct{ cur, ref []string }{
	{nil, nil},
	{[]string{"current"}, []string{"baseline"}},
	{[]string{"problem"}, []string{"reference"}},
	{[]string{"report", "metrics", "current"}, []string{"report", "metrics", "prior"}},
	{[]string{"summary"}, nil},
}

// stepFactsTR — SAF: "p95 140 ms (kıyas 110 ms), p99 431 ms (kıyas 340 ms)".
func stepFactsTR(m map[string]any) string {
	for _, sc := range stepFactScopes {
		var ref map[string]any
		if sc.ref != nil {
			ref = stepObjAt(m, sc.ref)
		}
		if s := stepFactsOf(stepObjAt(m, sc.cur), ref); s != "" {
			return s
		}
	}
	if rows, ok := m["rows"].([]any); ok && len(rows) == 1 { // tek satırlı tablo: satırın kendisi
		row, _ := rows[0].(map[string]any)
		return stepFactsOf(row, nil)
	}
	return ""
}

func stepObjAt(m map[string]any, path []string) map[string]any {
	for _, k := range path {
		m, _ = m[k].(map[string]any)
	}
	return m
}

func stepFactsOf(cur, ref map[string]any) string {
	var out []string
	for _, f := range stepFactKeys {
		for _, k := range f.keys {
			v, ok := cur[k].(float64)
			if !ok || len(out) == stepSummaryFacts {
				continue
			}
			s := fmt.Sprintf(f.format, stepNumTR(v))
			if r, ok := ref[k].(float64); ok {
				s += " (kıyas " + stepNumTR(r) + ")"
			}
			out = append(out, s)
			break
		}
	}
	return strings.Join(out, ", ")
}

func stepNumTR(v float64) string {
	return strings.Replace(strconv.FormatFloat(v, 'f', stepFactDecimals(v), 64), ".", ",", 1)
}

func stepFactDecimals(v float64) int {
	if v == float64(int64(v)) || v >= 100 || v <= -100 {
		return 0
	}
	return 2
}

// stepListNoise — kayıt sayılmayan üst düzey diziler.
var stepListNoise = map[string]bool{"sources": true, "warnings": true, "notes": true, "hints": true, "evidence": true, "suggestions": true, "next": true}

// stepOnlyList — tek bir kayıt dizisi varsa uzunluğu; birden çoksa sayı
// yazılmaz (hangisinin "kayıt" olduğu belli değil).
func stepOnlyList(m map[string]any) (int, bool) {
	n, seen := 0, 0
	for k, v := range m {
		if l, ok := v.([]any); ok && !stepListNoise[k] {
			n, seen = len(l), seen+1
		}
	}
	return n, seen == 1
}

// stepSummaryTextTR — SAF: okunanlardan düz bir kısmi cevap: ne bulundu, nerede
// kayıt çıkmadı, ne okunamadı. Sonucu olmayan okuma, iç araç adı ve ham çıktı
// yazılmaz. Aynı okuma bir kez geçer (son bağlantı kalır); en çok limit okuma.
func stepSummaryTextTR(steps []toolStepLine, limit int) string {
	type item struct{ name, scope, outcome, href string }
	var found, empty, failed []item
	at, more := map[string]int{}, 0
	for _, st := range steps {
		if strings.HasPrefix(st.Title, "`") || strings.HasPrefix(st.Outcome, stepOutcomeOpaque) {
			continue
		}
		list := &found
		switch st.Kind {
		case stepOutcomeEmpty:
			list = &empty
		case stepOutcomeError:
			list = &failed
		}
		it := item{st.Title, strings.ReplaceAll(st.Scope, "`", ""), strings.ReplaceAll(st.Outcome, "`", ""), st.Href}
		key := it.name + "\x00" + it.scope + "\x00" + it.outcome
		if i, ok := at[key]; ok {
			if it.href != "" {
				(*list)[i].href = it.href
			}
			continue
		}
		if len(at) == limit {
			more++
			continue
		}
		at[key] = len(*list)
		*list = append(*list, it)
	}
	join := func(items []item, sep string, outcome bool) string {
		parts := make([]string, 0, len(items))
		for _, it := range items {
			s := it.name
			if it.href != "" {
				s = "[" + it.name + "](" + it.href + ")"
			}
			if it.scope != "" {
				s += " (" + it.scope + ")"
			}
			if outcome {
				s += ": " + it.outcome
			}
			parts = append(parts, s)
		}
		return strings.Join(parts, sep)
	}
	var b strings.Builder
	if len(found) > 0 {
		b.WriteString(" Okuyabildiklerim: " + join(found, "; ", true) + ".")
	}
	if len(empty) > 0 {
		b.WriteString(" Kayıt çıkmayanlar: " + join(empty, ", ", false) + ".")
	}
	if len(failed) > 0 {
		b.WriteString(" Okuyamadıklarım: " + join(failed, "; ", true) + ".")
	}
	if more > 0 {
		fmt.Fprintf(&b, " %d okuma daha yapıldı.", more)
	}
	return b.String()
}

// stepNameTools — arama değil, ad çözen araçlar: "hiç kayıt çıkmadı"
// cümlesini bozmaz da kurmaz da.
var stepNameTools = map[string]bool{"resolve_entity": true, "resolve_business_code": true, "resolve_oracle_operation": true}

// stepsAllEmpty — SAF: en az bir okuma yapıldı ve hepsi kayıtsız döndü.
func stepsAllEmpty(steps []toolStepLine) bool {
	n := 0
	for _, s := range steps {
		if stepNameTools[s.Tool] {
			continue
		}
		if s.Kind != stepOutcomeEmpty {
			return false
		}
		n++
	}
	return n > 0
}
