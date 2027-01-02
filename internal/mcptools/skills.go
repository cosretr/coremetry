package mcptools

// skills.go — v0.10.2494 (docs/audit/cosre-convergence-audit.md dilim C9,
// kararlar K1 a ve K13 a; GÖLGE): sohbet kataloğunu GÖREVE göre bölen skill
// kaydı. Şema yok, ayar tablosu yok: kayıt bu dosyadaki Go değeridir.
//
// Skill = {ad, açıklama, araçlar, talimat, kaynak}. v0.10.2501'den beri
// döngü-önce turun skill kipi (api/chat_skill_mode.go) bu kayıtla katalog
// daraltır; api/chat_skill_select.go sorudan skill sıralar. İlk sürümdeki
// gölge ölçüm kaydı (cosre_conversation.skillShadow) v0.10.2535'da kalktı;
// SkillToolSet / SkillKeeps bugün yalnız çevrimdışı ölçüm testlerinde
// okunur (api/chat_skill_select_test.go).
//
// Toolset'ten (toolset.go) farkı: toolset bir veri KAYNAĞIDIR ve her araç
// tam bir sette durur (operatör aç/kapa birimi); skill bir GÖREVDİR ve bir
// araç birden çok skill'de olabilir (ör. get_logs_for_trace hem trace hem log
// işidir). Gruplama araçların WhenToUse alanlarından ve sohbetin evre
// ailelerinden (api/chat_step_phase.go stepPhaseByTool) türetildi.
//
// Sözleşme (skills_test.go): sohbette görünen her yerli araç çekirdekte ya da
// en az bir skill'de; kayıtta bilinmeyen ad yok; çekirdek ve her
// çekirdek+skill boyu (CatalogSize tanımıyla) testte pinli.

// Skill — görev bazlı araç demeti.
type Skill struct {
	Name        string
	Description string
	Tools       []string
	// Instructions — skill yüklendiğinde isteme girecek kısa talimat. Bu
	// sürümde OKUNMAZ (yalnız gölge seçim).
	Instructions string
	// Source — kaydın kökeni: "builtin" (bu dosya). Operatör skill'i ileride
	// ayrı kaynak adıyla gelir; içeriği güvenilmez veri sayılır (audit 4.4).
	Source string
	// v0.10.2501 — döngü-önce turun skill kipi (skill_mode.go;
	// docs/cosre/loop-first-spec.md Bölüm 1). Trigger: load_skill açıklamasına
	// giren tek satır (≤ 100 B, "<ad>: " önekiyle). ChatTools: 12 araçlık
	// döngü-önce tablosundan, çekirdek dışı alt küme. Extra: aynı alanın eski
	// sohbet kataloğundaki uzman SALT-OKUR araçları, ÖNCELİK sırasıyla
	// (tamamlayıcı olan önde, döngü-önce aracının ikizi sonda); her araç tek
	// skill'in Extra listesindedir. Talimat belgesi skilldocs/<ad>.txt.
	Trigger   string
	ChatTools []string
	Extra     []string
}

// SkillSourceBuiltin — bu dosyadaki kayıtların kaynağı.
const SkillSourceBuiltin = "builtin"

// Skill adları — api seçicisi, span özniteliği ve loop_stop künyesi aynı
// dizeleri kullanır (kapalı küme, kardinalite sınırlı).
const (
	SkillHealth    = "health"
	SkillTraces    = "traces"
	SkillLogs      = "logs"
	SkillMetrics   = "metrics"
	SkillChanges   = "changes"
	SkillTopology  = "topology"
	SkillProblems  = "problems"
	SkillKnowledge = "knowledge"
)

// CoreTools — skill seçiminden bağımsız HEP açık kalacak araçlar. Her üye
// her görevde gerekebilen bir temel işlemdir:
var CoreTools = []string{
	"get_capabilities", // hangi katmanların açık olduğunu tek kez sorar; 121 B, araç seçiminden önce
	"get_context",      // konuşmanın çalışma kümesinden boş argüman doldurur — her skill'in argümanı
	"set_context",      // çözülen varlığı çalışma kümesine yazar — konu değişse de kalmalı
	"clear_context",    // kullanıcı konu değiştirdi: kümeyi temizler (skill'e bağlı değil)
	"resolve_entity",   // serbest adı kesin servis / namespace / workload / pod'a çevirir: her görevin ilk adımı
	"list_services",    // filo kısa listesi + servis adı doğrulama; "hangisi bozuk" her görevin girişi
	"get_service_health",
	// ↑ "X nasıl" tek çağrı; eval beklentilerinde en sık ad (status / triage
	// her görevin başında), skill seçicisi ıskalasa bile cevap verilebilsin.
	"list_environments", // env argümanından önce kesin ad — trace, log, metrik ve sağlık araçlarının ortak argümanı
	"list_clusters",     // cluster argümanından önce kesin ad — aynı gerekçe
	"list_operations",   // operasyon adını doğrular; trace, metrik ve sağlık araçlarının ortak argümanı
	"build_link",        // her görevin cevabı süzülmüş sayfa bağlantısıyla biter; v1 araçları page_url taşımaz
	ReadStoredResultToolName,
	// ↑ yalnız storedResults açıkken katalogda; kırpılan HER sonucun devamı
	// (hangi skill'in aracı kırpıldıysa), skill'e bağlanamaz.
}

// Skills — sabit sıra (seçici çıktısı ve künye bu sırayla).
var Skills = []Skill{
	{
		Name:      SkillHealth,
		Trigger:   "takım ve genel sağlık, en çok hata veren servis ya da operasyon, iki pencere kıyası",
		ChatTools: []string{LFTeamOverviewName, LFTopErrorsName, LFCompareWindowsName},
		Extra: []string{"get_operation_health", EndpointMetricsName, EndpointLookupName, "list_slo_status", ServiceHealthSweepName,
			"list_operations", "list_services", "list_teams", "get_team_services", ListMyServicesName, "get_service_health"},
		Description:  "Servis / operasyon / endpoint sağlığı, takım ve SLO durumu, RED kıyası (triage).",
		Instructions: "Önce tek çağrılık sağlık özetini al; derin tarama yalnız istenince ya da özet sorun gösterince.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			ServiceHealthSweepName, "get_operation_health", "list_teams", "get_team_services", ListMyServicesName,
			"list_slo_status", EndpointLookupName, EndpointMetricsName, "render_chart", "compare_periods",
			CompareBaselineName, "trace_stats",
		},
	},
	{
		Name:      SkillTraces,
		Trigger:   "trace bulma, yavaş ya da hatalı istek, tek trace açıklaması",
		ChatTools: []string{FindTracesName, ExplainTraceName},
		Extra: []string{"trace_stats", "get_trace", PivotFromTraceName, TraceWhereName, "get_linked_traces", "get_metrics_for_span",
			"get_exemplar_traces", "describe_attributes", "find_attribute_by_value", OracleOperationToolName,
			"find_trace_by_span", "find_trace_by_request_id", TracesSearchName, queryTracesName},
		Description:  "Trace bulma, açma ve açıklama; öznitelik / değer çözümü; trace'ten pod, log ve metriğe geçiş.",
		Instructions: "Önce sayıları (trace_stats) sonra örnek trace'i al; tek trace için kritik yol ve hata span'i.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"describe_attributes", "find_attribute_by_value", "get_trace", tsSearchTraces, queryTracesName, "trace_stats",
			"find_trace_by_span", "find_trace_by_request_id", TracesSearchName, PivotFromTraceName, TraceWhereName,
			"get_exemplar_traces", "get_linked_traces", "get_metrics_for_span", FindTracesName, ExplainTraceName,
			"get_logs_for_trace", OracleOperationToolName, "resolve_business_code",
		},
	},
	{
		Name:         SkillLogs,
		Trigger:      "log satırı, hata logu, istek ya da trace kimliğinin logları",
		ChatTools:    []string{SearchLogsV2Name, ExplainTraceName},
		Extra:        []string{"get_log_histogram", "log_patterns", ExplainLogSpikeName, "get_logs_for_trace", "list_log_fields", GetLogAnomaliesName, queryLogsName},
		Description:  "Log satırları, log alanları, histogram, log desenleri ve log artışı açıklaması.",
		Instructions: "Alan adını önce doğrula; sayı için histogram, mesaj için satır ya da desen.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			queryLogsName, tsSearchLogs, "list_log_fields", "get_log_histogram", ExplainLogSpikeName, "log_patterns",
			"get_logs_for_trace", "find_trace_by_request_id", GetLogAnomaliesName,
		},
	},
	{
		Name:      SkillMetrics,
		Trigger:   "CPU, bellek, disk, sunucu, pod ve JVM metriği, grafik, PromQL",
		ChatTools: []string{LFMetricChartName, LFCompareWindowsName},
		Extra: []string{"get_pod_health", "list_metric_names", "cluster_metric", "list_pods", "list_workloads", "list_namespaces",
			"list_clusters", "render_chart", queryMetricsName, ListHostsName},
		Description:  "Metrik serileri, pod / JVM / küme kaynak kullanımı, Kubernetes envanteri ve grafik.",
		Instructions: "Metrik adını ve etiketlerini önce doğrula; aile sorgusu PromQL'siz yeterliyse onu kullan.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_pod_health", ListHostsName, queryMetricsName, tsQueryMetric, "list_metric_names", tsListMetricLabels, "cluster_metric",
			"render_chart", "compare_periods", "get_exemplar_traces", "list_namespaces", "list_workloads", "list_pods",
		},
	},
	{
		Name:         SkillChanges,
		Trigger:      "deploy, sürüm, öncesi-sonrası kıyas, vardiyada ne oldu",
		ChatTools:    []string{LFCompareWindowsName, LFProblemsName},
		Extra:        []string{"list_deploys", "get_deploy_diff", "get_correlated_changes", "list_deployments", CompareBaselineName, "compare_periods", "list_environments"},
		Description:  "Deploy / sürüm / rollout geçmişi, deploy öncesi-sonrası kıyas, olay anındaki değişiklikler.",
		Instructions: "Sürüm dizesini listeden al, sonra öncesi-sonrası RED kıyası.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_correlated_changes", "get_deploy_diff", "list_deploys", "list_deployments", CompareBaselineName, "compare_periods",
		},
	},
	{
		Name:      SkillTopology,
		Trigger:   "bağımlılık, kim kimi çağırıyor, çağrı yolu ve yayılma",
		ChatTools: []string{LFDependenciesName, FindTracesName},
		Extra: []string{"get_blast_radius", DependencyPathName, "get_db_health", "get_messaging_health", MessagingFlowName, RepoLookupName,
			"get_topology", DownstreamCallsName},
		Description:  "Bağımlılıklar, çağıran / çağrılan, etki alanı, veritabanı ve kuyruk sağlığı, Kubernetes yerleşimi.",
		Instructions: "Önce doğrudan kenarlar; bozulan kaynak için en çok 3 atlamalı yol.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_topology", "get_blast_radius", "get_db_health", "get_messaging_health", MessagingFlowName, DownstreamCallsName,
			DependencyPathName, "list_namespaces", "list_workloads", "list_pods", RepoLookupName,
		},
	},
	{
		Name:      SkillProblems,
		Trigger:   "açık problem, kök neden, exception, hata grubu",
		ChatTools: []string{LFProblemsName, LFTopErrorsName},
		Extra: []string{"get_problem", "get_problem_root_cause", "list_exception_groups", "get_exception_samples", "similar_problems",
			"list_problem_window_events", "get_correlation_evidence", "list_anomalies", "similar_incidents", ExplainMLEventName,
			OpenProblemsName, "list_problems"},
		Description:  "Açık problemler, olay penceresi, kök neden önerisi, anomaliler, exception grupları ve örnekleri, benzer olaylar.",
		Instructions: "Hata oranı belirtidir; neden söylemeden önce exception örneğini ya da kök neden kanıtını oku.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"list_problems", "list_problem_window_events", "get_problem_root_cause", "list_anomalies", "list_exception_groups",
			"get_exception_samples", "get_problem", "get_correlation_evidence", "similar_problems", "similar_incidents",
			OpenProblemsName, GetLogAnomaliesName, ExplainMLEventName,
		},
	},
	{
		Name:         SkillKnowledge,
		Trigger:      "runbook, doküman, nasıl yapılır, terim",
		ChatTools:    []string{"search_knowledge"},
		Extra:        []string{"get_runbook", "product_guide", "resolve_business_code", "get_capabilities", "build_link"},
		Description:  "Runbook, doküman ve wiki araması, ürün rehberi, kaynak kod araması / okuma, iş kodu çözümü.",
		Instructions: "Bilgi sorusunda telemetri aracı çağırma; kaynağı adıyla göster.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_runbook", "search_knowledge", "product_guide", WikiSearchToolName, WikiReadToolName, SearchCodeToolName,
			SourceCodeToolName, RepoOverviewToolName, "resolve_business_code", RepoLookupName,
		},
	},
}

// SkillNames — kayıt sırasıyla adlar.
func SkillNames() []string {
	out := make([]string, 0, len(Skills))
	for _, s := range Skills {
		out = append(out, s.Name)
	}
	return out
}

// IsSkillName — kapalı küme denetimi.
func IsSkillName(n string) bool {
	for _, s := range Skills {
		if s.Name == n {
			return true
		}
	}
	return false
}

// skillKnownTools — kayıttaki her ad (çekirdek + tüm skill'ler).
var skillKnownTools = func() map[string]bool {
	m := map[string]bool{}
	for _, n := range CoreTools {
		m[n] = true
	}
	for _, s := range Skills {
		for _, n := range s.Tools {
			m[n] = true
		}
	}
	return m
}()

// SkillRegistered — ad kayıtta (çekirdek ya da bir skill) var mı. Kayıtta
// olmayan araç (dış MCP, api'nin onay aracı) skill daraltmasının konusu
// değildir: daraltma onu düşürmez, ıska sayılmaz.
func SkillRegistered(tool string) bool { return skillKnownTools[tool] }

// SkillToolSet — SAF: çekirdek + seçili skill'lerin araç kümesi. Bilinmeyen
// skill adı yok sayılır.
func SkillToolSet(selected []string) map[string]bool {
	out := make(map[string]bool, len(CoreTools)+32)
	for _, n := range CoreTools {
		out[n] = true
	}
	for _, sel := range selected {
		for _, s := range Skills {
			if s.Name == sel {
				for _, n := range s.Tools {
					out[n] = true
				}
			}
		}
	}
	return out
}

// SkillKeeps — SAF: daraltma açık olsaydı araç katalogda kalır mıydı: kayıtta
// yoksa (dış / api aracı) evet, varsa çekirdek+seçimde olmalı.
func SkillKeeps(set map[string]bool, tool string) bool {
	return !skillKnownTools[tool] || set[tool]
}
