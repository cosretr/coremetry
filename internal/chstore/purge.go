package chstore

import (
	"context"
	"fmt"
	"log"
	"strings"
)

// PurgeResult reports the outcome of a telemetry purge.
type PurgeResult struct {
	TablesPurged []string `json:"tablesPurged"`      // truncated successfully
	Skipped      []string `json:"skipped,omitempty"` // absent on this install (e.g. op_group MV)
	Errors       []string `json:"errors,omitempty"`  // per-table failures (best-effort: purge continues)
	// v0.10.2631 — set when the purge STOPPED early because this ClickHouse
	// node cannot run ON CLUSTER DDL at all (ddl_worker_down.go): one readable
	// reason instead of the same error once per table. NotAttempted lists the
	// tables that were never tried. Nothing is truncated after the stop.
	Aborted      string   `json:"aborted,omitempty"`
	NotAttempted []string `json:"notAttempted,omitempty"`
}

// newPurgeResult — v0.10.2628 (operator-reported: the Danger zone answered
// "Cannot read properties of null (reading 'length')"). TablesPurged starts as
// an EMPTY list, never nil: when no table truncates (every one failed or was
// absent) a nil slice went out as JSON `null`, the UI threw on `.length` and
// the per-table errors were never shown.
func newPurgeResult() PurgeResult { return PurgeResult{TablesPurged: []string{}} }

// abortOnDDLWorkerDown — SAF: e "node'un açılış DDL işçisi başlamadı" hatasıysa
// sonucu durdurulmuş olarak işaretler (tek neden + denenmeyen tablolar) ve true
// döner; başka her hatada sonuca dokunmaz, false döner (purge sürer).
func (r *PurgeResult) abortOnDDLWorkerDown(e error, rest []string) bool {
	if !ddlWorkerDown(e) {
		return false
	}
	r.Aborted = ddlWorkerDownReason(e)
	r.NotAttempted = append([]string{}, rest...)
	return true
}

// telemetryPurgeTables is the EXPLICIT allowlist of observability-DATA tables
// the "factory reset" empties. Fail-safe by construction: ONLY these are
// touched, so any table NOT listed — config, users, audit_log, alert rules,
// saved views, monitors, status page, LDAP/system_settings, … — is preserved.
// A future config table can never be wiped by accident. Keep in sync with the
// CREATE statements in store.go / chmigrate; TestPurgeAllowlistExcludesConfig
// pins that no config table leaks in.
var telemetryPurgeTables = []string{
	// v0.10.599 — Oracle Aşama 2: ERROR_LOG satırları TELEMETRİDİR (log);
	// purge silsin, poller watermark'tan devam eder (geçmiş yeniden gelmez —
	// Oracle tarafında hâlâ duruyorsa operatör watermark'ı geri alır).
	"oracle_error_log",
	// v0.10.767 — ingest_ledger: ingest podlarının sayaç deltaları (Faz B
	// mutabakat). Purge saklananı sıfırlar; defter de sıfırlansın ki oran
	// yalan söylemesin. Yazıcı bir dakika içinde yeniden doldurur.
	"ingest_ledger",
	// v0.10.127 — K8s entity katmanı: hepsi telemetriden/Thanos'tan
	// TÜRER ve syncer + MV ile yeniden doğar; operatör içeriği taşımaz.
	// entities/entity_relations ömür tarihçesi purge'la gider — purge
	// zaten "her şeyi sil" demek, span-türevli tarihçe (entity_seen) de
	// gidiyor.
	"entities", "entity_relations", "entity_sync_runs",
	"entity_seen_5m",
	// v0.10.193 — rollouts: span/KSM türevi olay tablosu + koşu kaydı
	// (started_at dondurulmuş tarihçe purge'la gider — audit §5(g),
	// operatör onayı 2026-08-30; preserve istenirse gerekçe satırıyla taşınır).
	"workload_rollouts", "rollout_reconcile_runs", "workload_revision_activity_1m",
	// v0.10.959 — ROLLOUTS v2 (karar 24, operatör onayı 2026-09-26): yedisi
	// KSM / Argo metrikleri / Azure DevOps'tan TÜRER, yeni ingest ve işçi
	// tikleriyle yeniden doğar. argocd_sync_events BİLİNÇLİ OLARAK YOK —
	// configPreserveTables'da, gerekçe orada.
	"rollout_events", "rollout_workload_state", "argocd_app_status",
	"argocd_app_mapping", "rollout_classification", "ado_commit_enrichment",
	"rollout_worker_runs",
	// raw signals (exemplars = OTLP metric exemplars, v0.8.328;
	// span_links + span_links_reverse = OTel span links, v0.8.329 — pure
	// telemetry, regenerates from new ingest. The reverse table is listed
	// EXPLICITLY: it's a real MergeTree filled by a TO-form MV, so
	// truncating span_links alone would leave stale backlinks behind.)
	"spans", "logs", "server_logs", "k8s_events", "metric_points", "profiles", "exemplars",
	"span_links", "span_links_reverse",
	// RED / aggregation MVs
	"service_summary_5m", "service_env_summary_5m", "operation_summary_5m", "operation_group_summary_5m",
	"db_summary_5m", "db_summary_1m", "db_summary_10s", "db_caller_summary_5m", // db_summary_10s v0.10.2672
	"messaging_summary_5m", "messaging_summary_1m", "messaging_caller_summary_5m", "messaging_caller_summary_1m",
	"outbound_summary_5m", "outbound_summary_1m", "outbound_summary_10s", // v0.10.2668; 10s v0.10.2673
	"spanmetrics_1s", "spanmetrics_10s", "spanmetrics_1m",
	"spanmetrics_calls_5m", "spanmetrics_duration_5m", "spanmetrics_hist_5m",
	"service_callers_5m",
	// topology
	"topology_edges_5m", "topology_op_edges_5m", "topology_root_flows_5m",
	// trace rollups
	"trace_summary_5m", "trace_summary_1d", "trace_service_index_5m", "trace_snapshots",
	// PURELY-mechanical generated analysis — written only by ingest / detector /
	// worker loops, no operator content, regenerates from new telemetry.
	// NOTE: problems, incidents, incident_events, incident_problems,
	// exception_groups, events and runbook_executions are DELIBERATELY excluded —
	// they carry operator-authored content (manual incidents, post-mortem notes,
	// acknowledgements, triage/assignment, deploy annotations, remediation
	// history). A telemetry purge must not erase operator work, so they are
	// preserved (see configPreserveTables) even though they reference telemetry
	// that is gone. Clear them from their own surfaces if a fuller reset is
	// wanted.
	"anomaly_events", "root_cause_hypotheses", "ai_calls", "cosre_interactions", "cosre_signals", "cosre_answer_quality", "cosre_tool_quality", "cosre_answer_grounding", "cosre_operation_catalog", "cosre_briefings", "ml_events", "ml_series", "ml_event_snapshots", "ml_baseline_obs", "business_code_summary_5m", "monitor_results",
	// v0.10.17 (F0.4) — beş aile listeden EKSİKTİ. Hepsi telemetriden
	// türeyen combined-form MV ya da model üretimi; hiçbiri operatör
	// içeriği taşımıyor, hepsi yeni ingest'ten yeniden doğar. Eksik
	// olmaları purge'ü sessizce yarım bırakıyordu: operatör "telemetriyi
	// sil" diyor, /database ve metrik kataloğu eski veriyle duruyordu.
	//
	// rca_verdicts'in `source` alanı 'operator' değeri alabiliyor ama bu
	// "operatör ✨ Explain'e TIKLADI" demek — içerik yine modelin. Zaten
	// derecelendirdiği ai_calls satırları da purge ediliyor; verdict'i
	// bırakmak öksüz kayıt üretirdi. Operatörün YAZDIĞI ai_feedback ise
	// preserve tarafında kalmaya devam ediyor.
	"db_statement_summary_5m", "db_statement_summary_1m", "db_statement_summary_10s", "metric_catalog", "service_seen",
	"service_version_5m", "rca_verdicts",
	// v0.10.2402 — ham-agregat MV ikizleri (telemetriden yeniden doğar).
	"service_meta_combo_5m", "db_receiver_instance_5m",
	// trace_id → zaman aralığı araması (spans'tan yeniden doğar).
	"trace_id_ts",
	// trace inceltmenin tutulacaklar listesi (trace özetinden türer).
	"trace_thin_keep",
}

// configPreserveTables is NOT consulted at runtime. It exists so the regression
// test can assert telemetryPurgeTables never intersects the operator-owned /
// config / operator-authored set — the safety contract of the feature.
var configPreserveTables = []string{
	// config / settings
	"system_settings", "alert_rules", "saved_views", "users", "service_metadata",
	"dashboards", "audit_log", "notification_channels", "anomaly_silences",
	"anomaly_verdicts", // v0.10.184 — operatör kararı, yeniden üretilmez (purge_coverage kapısı)
	"incident_cases",   // CoSRE öğrenme Faz 3 — insan onaylı vaka hafızası, yeniden üretilmez
	"maintenance_windows", "monitors", "runbooks", "slos", "service_contracts",
	"status_page_components", "status_page_config", "status_page_published",
	"status_page_subscribers", "log_templates",
	// operator-authored analysis content (manual records / notes / acks / triage)
	"problems", "incidents", "incident_events", "incident_problems",
	"exception_groups", "events", "runbook_executions",
	// v0.8.399 — thumbs up/down verdicts are operator-authored quality
	// signal; preserved even though the ai_calls rows they rate purge
	// (the 90d TTL bounds any orphans).
	"ai_feedback",
	// v0.10.940 — evalset koşu geçmişi (Değerlendirme paneli). Telemetriden
	// TÜREMEZ (girdi gömülü fikstür, çıktı o günkü model/prompt'un cevabı) ve
	// yeniden DOĞMAZ: eski sürümün skoru bir daha üretilemez, prompt
	// regresyon kıyasının tek tabanı bu satırlar. Operatörün başlattığı
	// kalite kaydı → ai_feedback'in yanında korunur; ürettiği ai_calls
	// satırları purge'la gider (öksüz kalan yalnız çağrı örneği, skor değil).
	// Büyüme 180g TTL'le sınırlı.
	"ai_eval_runs",
	// v0.10.959 — Argo CD senkron operasyon kaydı (ROLLOUTS v2, karar 24).
	// Telemetriden türer AMA YENİDEN DOĞMAZ: Argo her uygulama için yalnız
	// son 10 geçmiş kaydını (status.history) tutar ve API işçisi yalnız
	// değişimde okur — purge edilen senkron tarihçesi geri gelmez, Coremetry
	// o sınırın ötesindeki TEK kayıt. Büyüme 180g TTL'le sınırlı.
	"argocd_sync_events",
	// OpAMP dilim 1a — yönetim düzlemi, telemetri değil: ajan envanteri
	// (forgotten işareti operatörün), olay geçmişi (yeniden doğmaz; büyüme
	// OpampEventRetentionDays TTL'iyle sınırlı), konfig gövdeleri ve
	// operatörün ürettiği cma_ token'ları.
	"opamp_agents", "opamp_agent_events", "opamp_config_blobs", "opamp_agent_tokens",
	"opamp_config_layers", "opamp_config_revisions",
	// v0.10.17 (F0.4) — bunlar zaten purge EDİLMİYORDU (allowlist'te
	// yoklar) ama hiçbir listede de olmadıkları için güvenlik testi
	// onları KORUMUYORDU. Yani biri yarın allowlist'e eklese, hiçbir
	// kapı ısırmazdı. Sözleşme artık açık:
	//   api_tokens  — operatörün ürettiği erişim jetonları
	//   ldap_groups — dizin eşlemesi, yapılandırma
	//   rag_chunks  — operatörün YÜKLEDİĞİ dokümanlar; telemetri değil,
	//                 yeniden doğmaz, kaybı geri alınamaz
	"api_tokens", "ldap_groups", "rag_chunks",
	// v0.10.1122 — wiki bilgi deposu: telemetri değil, operatörün wiki'sinden
	// senkronlanan içerik; purge onu silerse sohbet bir sonraki senkrona dek
	// (≥15 dk) wiki'siz kalır.
	"wiki_pages", "wiki_chunks",
	// v0.10.1816 — ML öğrenilmiş ayar revizyonları (servis profili; admin
	// sabitlemesi operatör içeriği, revizyon geçmişi yeniden doğmaz).
	"ml_learned",
}

// PurgeTelemetry empties every observability-DATA table (telemetryPurgeTables),
// preserving all configuration. Best-effort: a per-table failure is recorded
// and the purge continues. Each table's storage is resolved by engine so it
// works across deployment modes:
//   - plain MergeTree/Replicated → TRUNCATE the table directly
//   - combined MaterializedView  → TRUNCATE its hidden `.inner_id.<uuid>`
//   - Distributed wrapper        → TRUNCATE the `<name>_local` shard table
//     ON CLUSTER (cluster derived from the engine def, or cfg.ClusterName);
//     if the local is itself an MV, its inner is truncated.
//
// Carries the volume-guard overrides (max_table_size_to_drop /
// max_partition_size_to_drop = 0) so a huge spans table truncates regardless of
// accumulated size — same guard dropCombinedMV uses.
//
// onStep (may be nil) is called before each table with the number of tables
// already handled, and once at the end with done == total: the caller's
// progress + liveness signal (v0.10.2632 — the purge runs detached from the
// HTTP request, the Danger zone reads progress from a status endpoint).
func (s *Store) PurgeTelemetry(ctx context.Context, onStep func(done, total int)) (PurgeResult, error) {
	res := newPurgeResult()
	total := len(telemetryPurgeTables)
	step := func(done int) {
		if onStep != nil {
			onStep(done, total)
		}
	}
	defer step(total)
	for i, t := range telemetryPurgeTables {
		step(i)
		// op_group MV is disabled when the spans table lacks op_group (external
		// Distributed, cluster_name unset) — it doesn't exist, nothing to purge.
		if t == "operation_group_summary_5m" && !s.hasOpGroupCol {
			res.Skipped = append(res.Skipped, t)
			continue
		}
		stmt, skip, err := s.truncateStmt(ctx, t)
		if skip {
			res.Skipped = append(res.Skipped, t)
			continue
		}
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", t, err))
			continue
		}
		if e := s.conn.Exec(ctx, stmt); e != nil {
			log.Printf("[chstore] purge: truncate %s failed: %v", t, e)
			// v0.10.2631 (operator-reported) — the node's startup DDL worker is
			// down: every remaining ON CLUSTER TRUNCATE would fail the same way
			// (72 identical errors, each with a full ATTACH TABLE dump). Stop
			// and say why once.
			if res.abortOnDDLWorkerDown(e, telemetryPurgeTables[i:]) {
				return res, fmt.Errorf("telemetry purge aborted: %s", res.Aborted)
			}
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %s", t, shortCHError(e.Error())))
			continue
		}
		res.TablesPurged = append(res.TablesPurged, t)
	}
	if len(res.Errors) > 0 {
		return res, fmt.Errorf("telemetry purge completed with %d error(s)", len(res.Errors))
	}
	return res, nil
}

const purgeGuard = " SETTINGS max_table_size_to_drop = 0, max_partition_size_to_drop = 0"

// truncateStmt resolves the correct TRUNCATE for one telemetry table by
// inspecting its engine. skip=true when the table is absent on this install.
func (s *Store) truncateStmt(ctx context.Context, name string) (stmt string, skip bool, err error) {
	engine, engineFull, uuid, found, qerr := s.lookupTable(ctx, name)
	if qerr != nil {
		return "", false, qerr
	}
	if !found {
		return "", true, nil
	}
	switch engine {
	case "Distributed":
		// Data is in <name>_local on the shards; truncate that ON CLUSTER.
		cluster := parseDistributedCluster(engineFull)
		if cluster == "" {
			cluster = strings.TrimSpace(s.cfg.ClusterName)
		}
		if cluster == "" {
			return "", false, fmt.Errorf("distributed table: no cluster to truncate shards (set clickhouse.cluster_name)")
		}
		onCluster := " ON CLUSTER `" + cluster + "`"
		local := name + "_local"
		lEngine, _, lUUID, lFound, lerr := s.lookupTable(ctx, local)
		if lerr != nil {
			return "", false, lerr
		}
		if !lFound {
			// Wrapper without a discoverable local on this node — best-effort
			// truncate the local name ON CLUSTER (exists on the shards).
			return "TRUNCATE TABLE IF EXISTS " + local + onCluster + purgeGuard, false, nil
		}
		if lEngine == "MaterializedView" {
			// v0.10.832 — AYNI kapı aşağıdaki MaterializedView dalında vardı,
			// burada YOKTU. Sıfır uuid'de `.inner_id.0000…` TRUNCATE edilir,
			// `IF EXISTS` yüzünden SESSİZ no-op olur ve purge "başarılı" yazar:
			// silinmeyen veri silinmiş sayılır. Hata daha ucuz.
			if !validUUID(lUUID) {
				return "", false, fmt.Errorf("MaterializedView %s has no inner storage uuid", local)
			}
			return "TRUNCATE TABLE IF EXISTS " + innerName(lUUID) + onCluster + purgeGuard, false, nil
		}
		return "TRUNCATE TABLE IF EXISTS " + local + onCluster + purgeGuard, false, nil
	case "MaterializedView":
		if !validUUID(uuid) {
			return "", false, fmt.Errorf("MaterializedView %s has no inner storage uuid", name)
		}
		return "TRUNCATE TABLE IF EXISTS " + innerName(uuid) + s.onCluster() + purgeGuard, false, nil
	default:
		return "TRUNCATE TABLE IF EXISTS " + name + s.onCluster() + purgeGuard, false, nil
	}
}

func (s *Store) lookupTable(ctx context.Context, name string) (engine, engineFull, uuid string, found bool, err error) {
	// count() makes this an aggregate so it ALWAYS returns exactly one row —
	// cnt=0 means absent (skip), a Scan error means a real query/connection
	// problem (surface it), and the two are never conflated.
	var cnt uint64
	e := s.conn.QueryRow(ctx,
		"SELECT any(engine), any(engine_full), any(toString(uuid)), count() FROM system.tables "+
			"WHERE database = currentDatabase() AND name = ?", name).Scan(&engine, &engineFull, &uuid, &cnt)
	if e != nil {
		return "", "", "", false, e
	}
	return engine, engineFull, uuid, cnt > 0, nil
}

// innerName — backtick'li iç tablo adı. Ad TEK GÖVDEDEN (innerTableName,
// v0.10.832): buradaki uuid zaten system.tables'ın VIEW satırının uuid
// KOLONU, yani adın doğru kaynağı.
func innerName(uuid string) string { return "`" + innerTableName(uuid) + "`" }

func validUUID(u string) bool {
	return u != "" && u != "00000000-0000-0000-0000-000000000000"
}
