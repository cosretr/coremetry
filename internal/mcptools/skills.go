package mcptools

// skills.go — v0.10.2494 (docs/audit/cosre-convergence-audit.md dilim C9,
// kararlar K1 a ve K13 a; GÖLGE): sohbet kataloğunu GÖREVE göre bölen skill
// kaydı. Şema yok, ayar tablosu yok: kayıt bu dosyadaki Go değeridir.
//
// Skill = {ad, açıklama, araçlar, talimat, kaynak}. Bugün YALNIZ ölçüm için
// okunur: api/chat_skill_select.go sorudan skill seçer ve seçimin kataloğu ne
// kadar küçülteceğini + modelin seçim dışına çıkan çağrılarını (ıska) kaydeder
// (cosre_conversation.skillShadow). Modelin gördüğü katalog DEĞİŞMEZ;
// Instructions isteme yüklenmez (sonraki dilim, operatör kararı).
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
		Name:         SkillHealth,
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
		Name:         SkillTraces,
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
		Description:  "Log satırları, log alanları, histogram, log desenleri ve log artışı açıklaması.",
		Instructions: "Alan adını önce doğrula; sayı için histogram, mesaj için satır ya da desen.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			queryLogsName, tsSearchLogs, "list_log_fields", "get_log_histogram", ExplainLogSpikeName, "log_patterns",
			"get_logs_for_trace", "find_trace_by_request_id", GetLogAnomaliesName,
		},
	},
	{
		Name:         SkillMetrics,
		Description:  "Metrik serileri, pod / JVM / küme kaynak kullanımı, Kubernetes envanteri ve grafik.",
		Instructions: "Metrik adını ve etiketlerini önce doğrula; aile sorgusu PromQL'siz yeterliyse onu kullan.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_pod_health", queryMetricsName, tsQueryMetric, "list_metric_names", tsListMetricLabels, "cluster_metric",
			"render_chart", "compare_periods", "get_exemplar_traces", "list_namespaces", "list_workloads", "list_pods",
		},
	},
	{
		Name:         SkillChanges,
		Description:  "Deploy / sürüm / rollout geçmişi, deploy öncesi-sonrası kıyas, olay anındaki değişiklikler.",
		Instructions: "Sürüm dizesini listeden al, sonra öncesi-sonrası RED kıyası.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_correlated_changes", "get_deploy_diff", "list_deploys", "list_deployments", CompareBaselineName, "compare_periods",
		},
	},
	{
		Name:         SkillTopology,
		Description:  "Bağımlılıklar, çağıran / çağrılan, etki alanı, veritabanı ve kuyruk sağlığı, Kubernetes yerleşimi.",
		Instructions: "Önce doğrudan kenarlar; bozulan kaynak için en çok 3 atlamalı yol.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_topology", "get_blast_radius", "get_db_health", "get_messaging_health", MessagingFlowName, DownstreamCallsName,
			DependencyPathName, "list_namespaces", "list_workloads", "list_pods", RepoLookupName,
		},
	},
	{
		Name:         SkillProblems,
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
		Description:  "Runbook, doküman ve wiki araması, ürün rehberi, kaynak kod araması / okuma, iş kodu çözümü.",
		Instructions: "Bilgi sorusunda telemetri aracı çağırma; kaynağı adıyla göster.",
		Source:       SkillSourceBuiltin,
		Tools: []string{
			"get_runbook", "search_knowledge", "product_guide", WikiSearchToolName, WikiReadToolName, SearchCodeToolName,
			SourceCodeToolName, "resolve_business_code", RepoLookupName,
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
