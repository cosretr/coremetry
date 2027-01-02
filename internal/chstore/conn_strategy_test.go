package chstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stateTables — RoundRobin okuma havuzunda ASLA görünmemesi gereken FROM
// yazımları. İKİ kapı da (dosya-yüzeyi + paket-yüzeyi) bunu okur.
//
// v0.9.1306 — liste TEK KAYNAĞA indirildi çünkü iki kopya IRAKSAMIŞTI:
// paket-yüzeyi testi `FROM anomaly_events`, `FROM service_metadata` ve
// `FROM ai_calls` satırlarını taşımıyordu. Iraksama önemsiz değildi —
// beyaz listedeki `anomaly` paketi anomaly_events'i YAZAN pakettir. O
// paketteki bir okuma RoundRobin havuzuna kayarsa taşıma SELECT'i her
// çağrıda başka bir shard'a düşer ve started_at'in "asla tazelenmez"
// sözleşmesi her tikte bozulur (v0.9.1306 teşhisi: aynı arıza saatte bir
// failover penceresinde bile 185 anomali id'sinin 28'ini kaydırmıştı —
// partition_dedup_test.go'daki ölçüm bloğu).
var stateTables = []string{
	"FROM users", "FROM teams", "FROM system_settings", "FROM alert_rules",
	"FROM saved_views", "FROM dashboards", "FROM problems", "FROM audit_events",
	"FROM incidents", "FROM incident_events", "FROM incident_problems",
	"FROM anomaly_events", "FROM service_metadata", "FROM ai_calls",
	// v0.9.1306 — anomali durumunun geri kalanı: silences okuma-filtresi,
	// tracked ise terfi defteri. İkisi de ReplacingMergeTree + FINAL.
	"FROM anomaly_silences", "FROM anomaly_tracked",
	// v0.10.767 — ingest_ledger: pod sayaç defteri, RMT + FINAL; ana bağlantı.
	"FROM ingest_ledger",
	// v0.10.959 — ROLLOUTS: v1 olay tablosu listede EKSİKTİ (v2-audit §10.5)
	// + v2'nin sekiz state tablosu. Hepsi RMT + FINAL, birleşik state grubu;
	// okumaları in-order ana bağlantıda kalmalı.
	"FROM workload_rollouts",
	"FROM rollout_events", "FROM rollout_workload_state", "FROM argocd_app_status",
	"FROM argocd_sync_events", "FROM argocd_app_mapping", "FROM rollout_classification",
	"FROM ado_commit_enrichment", "FROM rollout_worker_runs",
	// v0.10.969 — v1 reconciler koşu kaydı da EKSİKTİ: rollout_schema.go
	// ReplacingMergeTree(version) + TTL, shard listelerinde yok (cluster.go
	// highVolumeTables / tablesWithoutTraceID / defaultShardPolicy) → birleşik
	// state grubu; iki okuması da (rollouts.go RolloutLastRun, RolloutRuns)
	// FINAL ile s.conn'dan, yani in-order ana bağlantıdan. v2 kardeşi
	// rollout_worker_runs zaten listede.
	"FROM rollout_reconcile_runs",
}

// Tek kaynağa indirgeme, kapıyı SESSİZCE boşaltmanın da yoludur: liste
// bir yerde budanırsa iki kapı birden kör olur. Bu test listenin kendisini
// pinler — v0.9.1306'nın eklediği satırlar ve kapının tabanı.
func TestStateTableGuardListIsIntact(t *testing.T) {
	for _, must := range []string{
		"FROM problems", "FROM anomaly_events", "FROM anomaly_silences",
		"FROM users", "FROM system_settings",
		"FROM rollout_reconcile_runs", // v0.10.969 — v1 koşu kaydı listede eksikti
	} {
		found := false
		for _, s := range stateTables {
			if s == must {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("stateTables listesinden %q düşmüş — iki havuz kapısı da "+
				"bu tabloyu ölçmeyi bırakır (v0.9.1306)", must)
		}
	}
	if len(stateTables) < 14 {
		t.Errorf("stateTables yalnız %d satır — liste budanmış görünüyor; "+
			"kapı kapsamı göçte erimemeli", len(stateTables))
	}
}

// v0.9.486 (operator-reported, prod: "/users her refresh'te farklı sayıda
// kullanıcı — 2, sonra 205") — v0.9.481 RoundRobin'i ANA bağlantıya koydu;
// admin/state tabloları her kurulumda replicate olmadığından her refresh
// farklı node'un kopyasını okudu. Sözleşme bu testle pinli:
//
//  1. Ana bağlantı stratejisiz açılır (driver varsayılanı ConnOpenInOrder)
//     → state okuma/yazmaları hep aynı node'da, v481 öncesi tutarlılık.
//  2. RoundRobin YALNIZ ingest havuzundadır → v481'in gerçek amacı
//     (insert koordinasyonunun 4 node'a dağılması) korunur.
//  3. ingestWriteConn() yalnız yüksek hacimli telemetri INSERT dosyalarında
//     çağrılır — bir state tablosu yazımı bu havuza kayarsa test patlar.
func TestConnStrategySplit(t *testing.T) {
	b, err := os.ReadFile("store.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, "ingestOpts.ConnOpenStrategy = clickhouse.ConnOpenRoundRobin") {
		t.Error("ingest havuzu RoundRobin değil — insert koordinasyonu yine tek node'da birikir (v0.9.481 gerilemesi)")
	}
	if strings.Contains(src, "ConnOpenStrategy: clickhouse.ConnOpenRoundRobin") {
		t.Error("ana bağlantı options literal'inde RoundRobin var — state tabloları node-lokal olabilir; /users tutarsızlığı (v0.9.486) geri gelir")
	}
	// v0.9.496 — okuma havuzu eklendi, sayı 1'den 2'ye BİLİNÇLİ olarak
	// çıktı (ingest + read). 3'e çıkarsa yeni bir havuz gelmiş demektir
	// ve o havuzun hangi trafiği taşıdığı bu testte gerekçelendirilmeli;
	// 1'e düşerse dilimlerden biri geri alınmış demektir.
	if !strings.Contains(src, "readOpts.ConnOpenStrategy = clickhouse.ConnOpenRoundRobin") {
		t.Error("okuma havuzu RoundRobin değil — analitik SELECT koordinasyonu yine tek node'da birikir (v0.9.496 gerilemesi)")
	}
	if strings.Count(src, "ConnOpenStrategy") != 2 {
		t.Error("store.go'da tam 2 ConnOpenStrategy ataması beklenir (ingest + read havuzları); ana bağlantı stratejisiz kalmalı")
	}

	// v0.9.505 — RoundRobin TEK BAŞINA yükü dağıtmaz: bağlantı açılışını
	// dağıtır, sorguyu değil. Bağlantı ömrü kısaltılmazsa açılışta düştüğü
	// host'u sürücü varsayılanı olan 1 SAAT boyunca taşır ve Go havuzunun
	// LIFO yeniden kullanımı trafiği birkaç sıcak bağlantıya yığar.
	// Ölçüldü: v0.9.504 sonrası lokalde giriş sorgularının %83'ü hâlâ tek
	// node'daydı. İki havuzun da kısa ömrü bu yüzden sözleşmenin parçası.
	for _, pool := range []string{"ingestOpts", "readOpts"} {
		if !strings.Contains(src, pool+".ConnMaxLifetime = roundRobinConnLifetime") {
			t.Errorf("%s.ConnMaxLifetime kısaltılmamış — bağlantılar açıldıkları host'ta 1 saat çakılı kalır, RoundRobin kağıt üzerinde kalır (v0.9.505)", pool)
		}
	}
	// Ana bağlantı bilinçli olarak uzun ömürlü: zaten in-order, hep ilk
	// host'a gidiyor, çevrimden kazanacağı bir şey yok.
	if !strings.Contains(src, "ConnMaxLifetime: time.Hour") {
		t.Error("ana bağlantının 1 saatlik ömrü kaldırılmış — in-order havuzda çevrim gereksiz bağlantı çöpü üretir")
	}
}

// telemetryReadConn'un çağrı yüzeyi: yalnız Distributed sarmalayıcı /
// MV okuyan dosyalar. Dilim dilim büyüyecek liste — yeni bir dosya
// eklenirken o dosyanın HİÇBİR state tablosu okumadığı doğrulanmalı,
// yoksa RoundRobin her çağrıda başka node'un kopyasına düşer ve
// v0.9.486'nın /users tutarsızlığı geri gelir.
func TestTelemetryReadConnCallSurface(t *testing.T) {
	allowed := map[string]bool{
		"messaging_clients.go": true, // v0.10.550 — messaging_caller_summary_5m (telemetri MV) servis+rol okuması
		// v0.10.810 — SAF telemetri: clusterAllReplicas(spans_local) yedek okuması
		// (replika ıraksaması); state yok.
		"trace_all_replicas.go": true,
		// v0.10.563 — SAF telemetri: tek FROM'u messaging_summary_5m
		// (AggregatingMergeTree telemetri MV'si, state tablosu DEĞİL).
		// dependencies.go'daki kardeş messaging okumalarıyla aynı havuz —
		// aynı çekmecenin iki yarısı farklı replikadan okunmasın.
		"messaging_operations.go": true,
		// v0.10.2450 — SAF telemetri: messaging_caller_summary_{1m,5m} (Service →
		// Messaging span yedeği); state tablosu yok.
		"service_messaging_spans.go":   true,
		"store.go":                     true, // tanım + fallback
		"rollout_problem_telemetry.go": true, // workload_revision_activity_1m + spans pod→revizyon (v0.10.241 Problem↔Rollout)
		"summary.go":                   true, // service_summary_5m / operation_summary_5m / spans (v0.9.496 dilim 1)
		"service_cluster_mv.go":        true, // v0.10.883 — service_env_summary_5m (telemetri MV), state yok
		// v0.9.497 dilim 2 — üçü de SAF telemetri (aşağıdaki testle pinli):
		"repo.go":                 true, // spans / logs / metric_points / trace_*_5m / topology_edges_5m
		"server_logs_read.go":     true, // server_logs (sunucu ajanı logları), state yok
		"k8s_events.go":           true, // k8s_events (Kubernetes olayları), state yok
		"server_events.go":        true, // server_logs (Windows olayları), state yok
		"logs_sort.go":            true, // v0.10.1833 — logs (kullanıcı sıralamalı liste), state yok
		"self_es_series.go":       true, // v0.10.1878 — metric_points (ES istek sayacı serisi), state yok
		"login_summary.go":        true, // v0.10.1903 — service_summary_5m / trace_summary_1d (MV); cosre_interactions + system.parts ana bağlantıda (s.conn)
		"self_activity_series.go": true, // v0.10.1902 — metric_points (giriş / trace görüntüleme sayacı), state yok
		"topology.go":             true, // topology_*_5m / service_summary_5m / spans / root_traces
		"dependencies.go":         true, // db_*_summary_5m / messaging_*_summary_5m / metric_points / spans
		"problem_telemetry.go":    true, // spans — problem.go'dan ayrılan telemetri yarısı (v0.9.507)
		// v0.9.712 — SAF telemetri: rollup_metrics_* (metric_points'in
		// AggregatingMergeTree türevi) + coverage min(ts) probu. State yok.
		"metric_rollup_read.go": true,
		// v0.9.751 — histogram rollup okuyucusu: rollup_metrics_* telemetri
		// SELECT'i, RoundRobin havuzu doğru adres.
		"metric_rollup_hist_read.go": true,
		// v0.10.136 — SAF telemetri: spans üzerinde pod başına giriş-span
		// latency (servis detay). State okumaz; entity_queries.go'dan bu
		// yüzden ayrı dosya.
		"entity_pod_latency.go": true,
		// v0.9.777 — 0008 route tier'ı. Tek FROM'u rollup_metrics_route_*
		// (AggregatingMergeTree telemetri rollup'ı, state DEĞİL); coverage
		// probu da aynı tablolara min(ts) atıyor.
		"metric_rollup_route_read.go": true,
		// v0.9.580 — SAF telemetri: tek FROM'u spans. State tablosu
		// okumuyor (aşağıdaki FROM testi de pinliyor).
		"correlation_ids.go": true, // spans'ten örnek request_id/correlation_id'ler
		// v0.9.508 dilim 5 — yedisi de saf telemetri, FROM listeleri tek tek doğrulandı:
		"deploys.go": true, // service_version_5m / spans
		// v0.9.1317 — SAF telemetri: tek FROM'u service_seen
		// (AggregatingMergeTree telemetri MV'si, spans'ten beslenir; state
		// tablosu DEĞİL). deploys.go'nun service_version_5m okumasıyla aynı
		// sınıf, aynı havuz. Aşağıdaki pozitif test de pinliyor.
		"service_seen.go": true,
		"oracle.go":       true, // metric_points
		"profile.go":      true, // profiles (yazma yarısı ingest havuzunda)
		"spanmetric.go":   true, // service_summary_5m / operation_summary_5m / spans
		// FAZ 1 sorgu güvenilirliği — SAF telemetri: iki aşamalı ilk-N, spanmetric.go'nun
		// kaynaklarıyla aynı (servis/operasyon MV + spans telemetri havuzunda; dar
		// rollup bugünkü gibi ana bağlantıda, sourceConn). State tablosu okumaz.
		"spanmetric_topn.go":    true,
		"trace_error_causes.go": true, // spans — hatalı trace nedenleri (trace_id IN, ≤50)
		"spans_by_trace.go":     true, // spans — trace_id IN (...) özetleri (Influx D4, v0.10.229)
		"trace_services.go":     true, // spans — trace id → servis (Oracle test özeti, v0.10.768)
		// v0.10.1010 — SAF telemetri: tek FROM'u spans (çip ∩ hata trace kesişimi,
		// tavanlı sayım + GLOBAL IN). Liste sorgusuyla aynı havuz.
		"trace_error_tracelevel.go": true,
		// v0.10.1005 — SAF telemetri: tek FROM'u spans (sayfa id'leri PREWHERE'de;
		// çipli listenin satır onarımı). Liste sorgusuyla aynı havuz.
		"trace_row_repair.go": true,
		// v0.10.1000 — SAF telemetri: rollup_spans_wide_* (AggregatingMergeTree
		// telemetri rollup'ı) ya da spans; fonksiyon kodu → servis dağılımı.
		"function_code_services.go": true,
		"function_code_shape.go":    true, // v0.10.1227 — biçim ölçümü: rollup/spans telemetri SELECT
		"fleet_errors.go":           true, // v0.10.1255 — service_summary_5m filo hata sayısı
		"slow_span_corroborate.go":  true, // v0.10.1299 — SAF telemetri: tek FROM'u spans (gecikme adayının ham doğrulaması)
		"top_errors.go":             true, // v0.10.1256 — service/operation_summary_5m hata sıralaması
		"db_errors.go":              true, // v0.10.1020 — db_caller_summary_5m + spans (hata kırılımı)
		"external_seasonal.go":      true, // metric_points — dış seri mevsimsel dilim (Influx D6, v0.10.231)
		"dbstmt_detail.go":          true, // db_statement_summary_5m / spans
		"outbound_path_raw.go":      true, // 2026-12-20 — odak yolunun ham 10 sn serisi (spans + outbound_summary_1m); state yok
		"outbound_read.go":          true, // v0.10.2669 — outbound_summary_{1m,5m} + topology_edges_5m / service_summary_5m kapsam alt sorgusu; state yok
		"outbound_groups.go":        true, // v0.10.2687 — yalnız outbound_summary_* okur
		"outbound_group_paths.go":   true, // v0.10.2689 — yalnız outbound_summary_* okur
		"db_capacity.go":            true, // metric_points
		"endpoints_detail.go":       true, // spans
		// v0.9.839 — SAF telemetri: iki FROM'u da spans (rotanın giriş
		// span'leri + ebeveynlerinin service_name'i). endpoints_detail.go
		// ile aynı kaynak, aynı havuz.
		"endpoints_callers.go": true, // spans
		"business_dims.go":     true, // spans — kanal/fonksiyon kodu kırılımı (v0.9.511)
		"compare_periods.go":   true, // v0.10.944 — SAF telemetri: spans + spanmetrics_1m + service_version_5m + service_env_summary_5m + service_summary_5m (ServiceWindowRED/ServiceEnvWindowRED); state tablosu okumaz
		// v0.9.1290 — SAF telemetri: tek FROM'u spans (N+1 bulucunun
		// GROUP BY taraması + aynı tabloya GLOBAL join). endpoints_detail.go
		// ile aynı kaynak, aynı havuz; bağlantı seçimi repeats_conn_test.go
		// ile POZİTİF olarak da pinli (bu liste yalnız tek yönlü kapı).
		"repeats.go":              true, // spans
		"trace_count.go":          true, // trace_summary_5m / trace_service_index_5m — tavanlı sayım (v0.9.638)
		"trace_groups.go":         true, // v0.10.2549 SAF telemetri: gruplu şelale (spans dar okuma)
		"trace_nav.go":            true, // v0.10.2548 SAF telemetri: sayfa / şerit / adım özeti (spans + trace_summary_5m)
		"trace_detail_partial.go": true, // v0.10.2544 SAF telemetri: spans dar/geniş okuma + trace_summary_5m toplamı
		"trace_id_ts.go":          true, // SAF telemetri: trace_id_ts MV nokta araması; kapsama probu sourceCovers'ta (s.conn)
		// v0.9.814 — SAF telemetri: iki FROM'u messaging_summary_5m ve
		// messaging_caller_summary_5m (ikisi de AggregatingMergeTree
		// telemetri MV'si, state tablosu DEĞİL). dependencies.go'daki
		// kardeş okumalarla aynı havuz.
		"messaging_series.go": true,
		// v0.9.819 — SAF telemetri: tek FROM'u spanmetrics_1m /
		// spanmetrics_10s (doorway AggregatingMergeTree rollup'ları, state
		// tablosu DEĞİL). endpoints.go'daki kardeş okumayla aynı kaynak,
		// aynı tier seçimi (endpointsSparkGrid).
		"endpoints_series.go": true,
		// v0.9.820 — SAF telemetri: tek FROM'u db_summary_5m
		// (AggregatingMergeTree telemetri MV'si, state tablosu DEĞİL).
		// dependencies.go / db_trends.go'daki kardeş okumalarla aynı havuz.
		"databases_series.go": true,
		// v0.10.1095 — SAF telemetri: tek FROM'u db_summary_1m ya da
		// db_summary_5m (AggregatingMergeTree telemetri MV'leri, state
		// tablosu DEĞİL). Kapsama probu sourceCovers'tan (s.conn, ayrı dosya).
		"db_detail_trend.go": true,
		// v0.9.1345 — SAF telemetri: tek FROM'u db_caller_summary_5m
		// (AggregatingMergeTree telemetri MV'si, state tablosu DEĞİL).
		// dependencies.go'daki kardeş okumalarla aynı kaynak, aynı havuz.
		// Sonucu bir katalog okumasıyla (ListServiceMetadata) BİRLEŞTİRİYOR
		// ama o okuma bu dosyada DEĞİL — state tarafı ana bağlantıda kalır.
		"db_ownership.go": true,
		// v0.10.19 — SAF telemetri: tek FROM'u ham `spans` (state tablosu
		// DEĞİL). Yüklemi dependencies.go'daki ifade taramasıyla BİREBİR
		// aynı ve o tarama da bu havuzda; ikisini ayrı havuzlara koymak,
		// aynı çekmecenin iki yarısını farklı replikadan okumak olurdu.
		"db_addresses.go": true,
		// v0.10.36 — SAF telemetri: tek FROM'u ham `spans` (state tablosu
		// DEĞİL) ve okuma ÖRNEKLEMELİ (iç LIMIT). Kapsama kartı bir teşhis
		// yüzeyi; kardeş span okumalarıyla aynı havuzda kalması doğru.
		"k8s_coverage.go": true,
		// v0.10.40 — SAF telemetri: tek FROM'u ham `spans`, örneklemeli.
		// Kapsama kartıyla aynı sınıf, aynı havuz.
		"pod_inventory.go": true,
		// v0.10.223 — SAF telemetri: tek FROM'u metric_points (`ext:` önekli
		// Influx dış serileri; state tablosu DEĞİL). Kaynak ayar blobu
		// (system_settings) influx.go'da AYRI tutuldu ki bu kapı dosya
		// bazında kalsın; ana bağlantı orada.
		"influx_status.go": true,
		// v0.10.307 — SAF telemetri: tek FROM'u ham `spans` (hata-önce aday
		// id'leri, status_code='error' + PK). State okumaz; repo.go'nun
		// GetTraces yardımcısı, aynı havuz doğru adres.
		"trace_error_first.go": true,
		// v0.10.342 — kimlik-önce aday sorgusu: spans üzerinde telemetri SELECT'i.
		"trace_identity_first.go":  true,
		"trace_root_verify_raw.go": true, // v0.10.755 — gap gününde ham kök doğrulaması (spans SELECT)
		"trace_health.go":          true, // v0.10.757 — MV ölçüleri (service/operation_summary_5m SELECT)
		// v0.10.823 — SAF telemetri: isteğe bağlı ham sayımın Distributed
		// TOPLAMI (count() FROM spans). Havuz BİLİNÇLİ: karşılaştırılan MV
		// sayısı da aynı havuzdan okunuyor ve teşhisin konusu tam olarak
		// "Distributed okuma rastgele replika seçiyor" — operatörün gördüğü
		// yolu taklit etmeli. Host başına okuma (clusterAllReplicas +
		// hostName()) ise ana bağlantıda, system.* okumalarıyla aynı
		// gerekçeyle; pini TestRawSpanCountsChecksRowsErr.
		"trace_health_raw.go": true,
		// v0.10.472 — SAF telemetri: attribute değer probu, tek FROM'u spans
		// (kolon eşitliği ya da kvh bloom count). State okumaz.
		"attr_discovery.go": true,
		// v0.10.329 — SAF telemetri: boş liste öz-teşhisi, tek FROM'u spans
		// (count). State okumaz; liste sorgusuyla aynı havuz doğru adres.
		"trace_explain.go": true,
		// v0.10.331 — SAF telemetri: db_statement_summary_5m pencere ölçüsü + SQL
		// arama (hedefli kural). Kural satırları problem.go ana bağlantıda kalır.
		"alert_target.go": true,
		// v0.10.705 — SAF telemetri: spanmetrics_1m route pencere ölçüsü
		// (http_route hedefli kural). Kural satırları problem.go'da kalır.
		"alert_target_route.go": true,
		// v0.10.1064 — SAF telemetri: alarm metriği dizisi (service_summary_5m /
		// spanmetrics_1m / ham spans; değerlendiricinin ölçümüyle aynı havuz).
		// Kural satırı (alert_rules) problem.go'da, ana bağlantıda kalır.
		"alert_metric_series.go": true,
		// v0.10.1073 — SAF telemetri: db-health okuması, tek FROM'u
		// db_caller_summary_5m (Databases detayıyla aynı MV ve havuz). Problem
		// satırları evaluator → problem.go'da, ana bağlantıda kalır.
		"db_health.go": true,
		// v0.10.1091 — SAF telemetri: yaygın yavaşlama okumaları, FROM'ları
		// operation_summary_5m + service_summary_5m. Problem satırları evaluator
		// → problem.go'da, ana bağlantıda kalır.
		"service_slowdown.go": true,
		// 2026-12-19 — SAF telemetri: CoSRE hata oranı grafiğinin kova okuması,
		// FROM service_summary_5m / service_env_summary_5m. State okumaz.
		"service_error_buckets.go": true,
		// v0.10.1118 — SAF telemetri: operasyon pivotunun üç okuması (eski tek
		// geçiş, cari kovalar, 24 sa taban önbelleği tazelemesi), tek FROM'ları
		// operation_summary_5m. State okumaz/yazmaz; önbellek süreç belleğinde.
		"op_p99_cache.go": true,
		// v0.10.1023 — SAF telemetri: tek FROM'u spanmetrics_1m (Operations çıplak fiil → rota kırılımı); ops MV okumasıyla aynı havuz.
		"operation_routes.go": true,
		// v0.10.712 — SAF telemetri: trace_summary_5m kök kapsaması (admin teşhisi).
		"trace_root_coverage.go": true,
		// v0.10.979 — SAF telemetri: Rollouts v2 §11.8 T paketi, tek FROM'u spans
		// (15 dk örneklem, res_keys has() varlık sayaçları; k8s_coverage.go ile
		// aynı sınıf). State okumaz.
		"rollout_probe_spans.go": true,
		// v0.10.1082 — SAF telemetri: /traces Errors şeridi, tek FROM'u spans
		// (listenin kip probu trace_error_tracelevel.go ile aynı havuz). State okumaz.
		"trace_error_histogram.go": true,
		// v0.10.1276 — SAF telemetri: service_health_sweep derin kipinin code.*
		// örneklemi, tek FROM'u spans (iç LIMIT 5000, zaman-sınırlı). State okumaz.
		"code_function_sample.go": true,
		// v0.10.1344 — SAF telemetri: ext-peer bilinen-servis yedeği, tek FROM'u
		// service_summary_5m (1 gün, LIMIT 20000). State okumaz.
		"known_services.go": true,
		// v0.10.1511 — SAF telemetri: /traces başlık kolon filtresi, FROM'u spans
		// (ham yol) ya da trace_summary_5m (MV yolu). State okumaz.
		"trace_column_values.go": true,
		// Trace-level NOT HAS — SAF telemetri: MV yolunun aday probu, tek FROM'u
		// spans (trace_id IN aday listesi, zaman sınırlı). State okumaz.
		"trace_exclude.go": true,
		// v0.10.1738 — SAF telemetri: CoSRE rota RED grafiği (VM yokken), tek
		// FROM'u spanmetrics_1m (zaman sınırlı, LIMIT). SlowestCallees
		// topology_edges_5m FINAL'i ana bağlantıdan okur (telemetryReadConn DEĞİL).
		"route_red.go": true,
		// CoSRE faz D — SAF telemetri: compare_baseline RED / seri / endpoint
		// okumaları service_summary_5m + operation_summary_5m (zaman sınırlı,
		// LIMIT). topology_edges_5m FINAL ve deploy okumaları ana bağlantıda.
		"compare_baseline.go": true,
		// v0.10.2449 — SAF telemetri: CoSRE endpoint_lookup / trace_where /
		// repo_lookup okumaları, FROM'ları spanmetrics_1m + spans (zaman sınırlı,
		// LIMIT, satır tavanı). argocd_sync_events (state) ana bağlantıda.
		"cosre_lookup.go": true,
		// v0.10.2449 — SAF telemetri: messaging_flow (messaging_caller_summary_5m);
		// downstream_calls topology_edges_5m FINAL ana bağlantıda.
		"cosre_lookup_flow.go": true,
		// v0.10.2453 — SAF telemetri: dependency_path deploy (service_version_5m),
		// çağıran RED (service_summary_5m) ve tek örnek trace (spans, satır tavanlı);
		// atlama okuması topology_edges_5m FINAL ana bağlantıda.
		"cosre_dependency_path.go": true,
		// v0.10.2454 — SAF telemetri: get_service_health raporu — hatalı span
		// profili (spans, PREWHERE servis + status_code, ≤1 sa, satır tavanı)
		// + operation_summary_5m operasyon toplamları.
		"service_health_report.go": true,
		// v0.10.2018 — SAF telemetri: ML trace_error_count, tek FROM'u
		// spanmetrics_1m (zaman sınırlı, LIMIT). Taban okuması ml_series.go'da (ana bağlantı).
		"ml_trace_errors.go": true,
		// v0.10.1807 — SAF telemetri: servis süzgeçli /traces satırının
		// Name/route'u, tek FROM'u spans (trace_id IN sayfa, zaman sınırlı).
		"trace_row_op.go": true,
		// v0.10.2430 — SAF telemetri: sample_weight dağılımı, tek FROM'u spans
		// (≤ 15 dk, LIMIT). Kolon probu metadata'dan (columnPresentAllHosts).
		"sample_weight.go": true,
		// 2026-12-19 (Messaging tur 4, M12) — SAF telemetri: /messaging env yolu, tek FROM'u spans
		// (zaman sınırlı, LIMIT, max_execution_time); ufuk okuması (system_settings) ana bağlantıda.
		"messaging_env.go": true,
		// 2026-12-19 (CoSRE QA d3) — SAF telemetri: DB hedefinin çağıranları, tek
		// FROM'u db_caller_summary_5m (zaman sınırlı, LIMIT, max_execution_time).
		"db_target_callers.go": true,
		// 2026-12-20 (CoSRE QA live6, top_errors contains) — SAF telemetri: span hata
		// mesajı araması, tek FROM'u spans (zaman sınırlı + tavan, LIMIT, max_execution_time).
		"error_message_search.go": true,
		// SAF telemetri: db_caller_summary_5m + spans (veritabanı kullanıcıları).
		"db_user_activity.go": true,
		// 2026-12-26 (Explore S4) — SAF telemetri: /api/spans/compare'in iki okuması, tek
		// FROM'ları spans (zaman sınırlı, LIMIT, max_execution_time).
		"spans_compare.go":      true,
		"spans_contribution.go": true,
		// 2026-12-27 (Explore) — SAF telemetri: bir servisin değer önerileri, tek FROM'u
		// spans (zaman sınırlı, örneklem LIMIT'i, max_rows_to_read, max_execution_time).
		"attr_values_service.go": true,
		// 2026-12-28 (1 saniyelik grafik) — SAF telemetri: spans + db_caller_summary_5m
		// (zaman sınırlı, LIMIT, satır ve süre tavanı).
		"trend_seconds.go": true,
		// 2026-12-29 (MCP find_db_table_usage) — SAF telemetri: db_statement_summary_5m +
		// spans (zaman, trace kimliği, LIMIT ve süre sınırlı).
		"db_table_usage.go": true,
		// v1.0.2 (başlık süzgeci) — SAF telemetri: spans (zaman sınırlı, LIMIT 500).
		"trace_column_lookup.go": true,
		// 2026-12-31 (Kod yeri) — SAF telemetri: spans'te tek span (zaman sınırlı, LIMIT 1).
		"trace_span.go": true,
		// 2027-01-01 (trace araması kuralı) — SAF telemetri: spans / spanmetrics_1m
		// (zaman sınırlı, LIMIT, satır, bellek ve süre tavanı).
		"alert_trace_read.go": true,
		// 2027-01-01 (7 günlük önizleme, normaline göre kural) — SAF telemetri:
		// spanmetrics_1m / db_statement_summary_5m / service_summary_5m (ön özet,
		// zaman sınırlı, LIMIT, satır ve süre tavanı).
		"alert_target_series.go": true,
		// 2027-01-02 (Problem'in şu anki ölçümü) — SAF telemetri: service_summary_5m /
		// spanmetrics_1m (ön özet, zaman sınırlı, LIMIT ve süre tavanı).
		"problem_now.go": true,
		// TAŞINMAZ ÜÇÜNCÜ SINIF: sysstats.go + cluster.go system.* okuyor.
		// Bunlar NODE-LOKAL tablolar; RoundRobin'e verilirse disk/utilizasyon
		// panelleri her çağrıda BAŞKA node'u raporlar (SQL konsolunun in-order
		// tutulma gerekçesiyle aynı).
		// BİLİNÇLİ DIŞARIDA: problem.go (alert_rules + problems) ve
		// incident.go (incidents/incident_events/incident_problems) STATE
		// tablosu okuyor — ReplacingMergeTree + FINAL, her kurulumda
		// replicate DEĞİL. Bu dosyalar dosya bazında taşınamaz; taşınacaksa
		// fonksiyon fonksiyon ayrıştırılmalı.
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || allowed[f] {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "telemetryReadConn") {
			t.Errorf("%s: telemetryReadConn çağrısı — RoundRobin okuma havuzu yalnız telemetri SELECT'leri için; state tabloları in-order ana bağlantıda kalmalı (v0.9.486)", f)
		}
	}
}

// v0.9.504 — TelemetryReadConn() paket DIŞI erişimci. Aynı sözleşme
// chstore dışında da geçerli olmalı, ama dosya-yüzeyi testi yalnız bu
// dizini tarıyordu. Bu test internal/ altındaki TÜM paketleri tarar:
// havuzu kullanan her paket bilinçli beyaz listede olmalı VE hiçbir state
// tablosu okumamalı.
func TestTelemetryReadConnPackageSurface(t *testing.T) {
	allowedPkgs := map[string]bool{
		"anomaly":   true, // spans + service_summary_5m — saf telemetri (v0.9.504)
		"evaluator": true, // spans + service_summary_5m + operation_summary_5m
	}
	files, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		pkg := filepath.Base(filepath.Dir(f))
		if pkg == "chstore" {
			continue // kendi dizini; dosya-yüzeyi testi onu ayrıca kapsıyor
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if !strings.Contains(src, "TelemetryReadConn") {
			continue
		}
		if !allowedPkgs[pkg] {
			t.Errorf("%s: paket %q RoundRobin okuma havuzunu kullanıyor ama beyaz listede değil — o paketin HİÇBİR state tablosu okumadığı doğrulanmadan eklenmemeli (v0.9.486)", f, pkg)
			continue
		}
		for _, tbl := range stateTables {
			if strings.Contains(src, tbl) {
				t.Errorf("%s: %q — bu paket RoundRobin okuma havuzunu kullanıyor, state tablosu okuyamaz (v0.9.486 /users tutarsızlığı)", f, tbl)
			}
		}
	}
}

// Beyaz listedeki dosyalar GERÇEKTEN state tablosu okumamalı. Yukarıdaki
// test yeni dosyaların havuza sızmasını engelliyor; bu test ise izin
// verilmiş dosyaya sonradan bir state okuması EKLENMESİNİ yakalıyor —
// asıl sinsi olan bu.
func TestTelemetryReadFilesTouchNoStateTables(t *testing.T) {
	for _, f := range []string{
		"summary.go", "repo.go", "topology.go", "dependencies.go", "problem_telemetry.go",
		"deploys.go", "oracle.go", "profile.go", "spanmetric.go", "dbstmt_detail.go",
		"db_capacity.go", "endpoints_detail.go", "business_dims.go",
		"endpoints_callers.go", "repeats.go", "service_seen.go", "compare_periods.go",
		"service_error_buckets.go",
		"logs_sort.go",
		"server_logs.go",
		"server_logs_read.go",
		"server_events.go",
		"k8s_events.go",
		"self_es_series.go",
		"self_activity_series.go",
		"login_summary.go",
	} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, tbl := range stateTables {
			if strings.Contains(src, tbl) {
				t.Errorf("%s: %q — bu dosya RoundRobin okuma havuzunu kullanıyor, state tablosu okuyamaz (v0.9.486 /users tutarsızlığı)", f, tbl)
			}
		}
	}
}

// ingestWriteConn'un çağrı yüzeyi: yalnız Distributed-sarmalı yüksek hacim
// tablolarına yazan dosyalar. Yeni bir dosya bu havuzu kullanacaksa buraya
// bilinçli eklenir — state tabloları (users, system_settings, problems…)
// ASLA (in-order ana bağlantı tutarlılığı bunların tek garantisi).
func TestIngestConnCallSurface(t *testing.T) {
	allowed := map[string]bool{
		"store.go":         true, // tanım + fallback
		"repo.go":          true, // spans / logs / metric_points
		"profile.go":       true, // profiles
		"exemplar_otlp.go": true, // exemplars
		"span_links.go":    true, // span_links
		"server_logs.go":   true, // server_logs
		"k8s_events.go":    true, // k8s_events
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || allowed[f] {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "ingestWriteConn") {
			t.Errorf("%s: ingestWriteConn çağrısı — RoundRobin havuzu yalnız yüksek hacimli telemetri INSERT'leri için; state tabloları in-order ana bağlantıda kalmalı (v0.9.486)", f)
		}
	}
}
