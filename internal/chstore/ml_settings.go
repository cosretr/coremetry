package chstore

// log_ml_settings.go — ES log ML katmanı ayarı (system_settings `log_ml`
// blobu; invariant 6). Operatör (2026-10-31): ana anahtar (kapalıyken ES'e
// HİÇ sorgu yok), dedektör başına anahtar (hepsi varsayılan KAPALI),
// dedektör başına Problem'e terfi anahtarı (ayrı, varsayılan KAPALI; açılsa
// bile karne eşiği geçilmeden terfi yok, K3), temel eşikler aynı ekrandan.
// Config dosyası yalnız varsayılanı verir; blob her tikte yeniden okunur,
// restart gerekmez. Değişiklik audit'e eski/yeni değerle düşer (api/ml.go).

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
)

const mlSettingsKey = "ml"

// Dedektör adları sinyal başına (Settings gruplu, karne, terfi ortak).
// Hepsi varsayılan kapalı; kod dilimlerle gelir, ad burada hazır. Trace
// adları mevcut anomaly dedektörleriyle (trace_ops, op_latency, error_ramp,
// exception_storm) ÇAKIŞMAZ: ml_events ayrı ad alanı, eski kod dokunulmaz.
// SAHİPLİK (operatör 2026-10-31): exception sinyalinin sahibi mevcut exception
// akışı; trace ML'de rare_exception YOK. op_error_rate olayı aynı servis ±5 dk'da
// exception kaydı bulursa en sık 3 tip + Oracle bağlamı KANITA ID ile bağlanır,
// veri kopyalanmaz (T1).
var (
	MLLogDetectorNames = []string{"log_volume", "error_rate", "service_silent", "template_spike", "rare_template", "rare_error_code", "pod_outlier", "change_point",
		"new_template"} // v0.10.2069: eski log_template_new kararı (ilk kez görülen Drain kalıbı)
	MLTraceDetectorNames = []string{"op_latency", "op_error_rate", "throughput_drop", "dependency_latency", "trace_pod_outlier", "trace_change_point",
		"trace_error_count",     // v0.10.2018 T-err: CH spanmetrics_1m mutlak hata span sayısı (oran DEĞİL)
		"dependency_error_rate", // v0.10.2063 Davis S2: VM DB/messaging client hata oranı (error_type)
		"svc_error_rate",        // v0.10.2077: servis düzeyi hata oranı (VM RED; spec-ml-service-level dilim 1)
		"svc_breadth",           // v0.10.2086: yaygın yavaşlama, op_latency olaylarından türetilir (dilim 2)
		"svc_response_time",     // v0.10.2385: servis yanıt süresi (medyan + en yavaş %10; etki olayı I4)
		"endpoint_impact",       // v0.10.2474: uç nokta hata oranı + yanıt süresi (etki kuralı; servisin tek Problem'ine üye)
		"endpoint_tail",         // v0.10.2590: uç nokta yavaş istek payı + 4xx patlaması (GÖLGE; spec-impact-tail-4xx)
		"svc_downstream_error"}  // GÖLGE: spanmetrics CLIENT span hata oranı (Problem / bildirim yok; ml/svc_downstream.go)
	// Metrik aileleri = dedektörler (M1): her aile ayrı anahtar + ayrı terfi.
	MLMetricDetectorNames = []string{"metric_jvm", "metric_pool", "metric_kafka", "metric_http_client", "metric_k8s"}
	// MLInfraDetectorNames — v0.10.2476: tek güçlü altyapı olayları (aile
	// DEĞİL: ifade / kaynak tespiti yok). pod_oom = OOMKilled pod (Remote
	// Cluster kube-state-metrics; servisin tek Problem'ine üye). Sinyal metric.
	// v0.10.2515: pod_mem_leak = belleği düzenli artan pod (container
	// working set eğilimi; OOM'dan ÖNCE; ml/pod_mem_leak.go).
	// pod_cpu_throttle = CPU limitine uzun süre takılan pod (cAdvisor CFS
	// periyotları; dilim 1 yalnız sinyal; ml/pod_cpu_throttle.go).
	MLInfraDetectorNames = []string{MLDetPodOOM, MLDetPodMemLeak, MLDetPodCPUThrottle}
	MLDetectorNames      = append(append(append(append([]string{}, MLLogDetectorNames...), MLTraceDetectorNames...), MLMetricDetectorNames...), MLInfraDetectorNames...)
)

// MLDetPodOOM — v0.10.2476: OOMKilled pod dedektörü (ml/pod_oom.go).
const MLDetPodOOM = "pod_oom"

// MLDetectorSignal — SAF: dedektör → 'log' | 'trace' (bilinmeyen → 'log').
func MLDetectorSignal(detector string) string {
	if detector == MLDetSvcVolumeSpike || detector == MLDetSvcTelemetryVolume {
		return MLSignalTrace // v0.10.2118: evaluator yazar, ML motoru değil (listeye girmez)
	}
	if detector == MLDetMemberSvcSlowdown || detector == MLDetMemberMetricAnomaly {
		return MLSignalTrace // v0.10.2156: üye olayı (span RED kaynaklı eski dedektörler)
	}
	for _, n := range MLTraceDetectorNames {
		if n == detector {
			return MLSignalTrace
		}
	}
	for _, n := range MLMetricDetectorNames {
		if n == detector {
			return MLSignalMetric
		}
	}
	if detector == MLDetPodOOM || detector == MLDetPodMemLeak || detector == MLDetPodCPUThrottle { // v0.10.2476 / v0.10.2515 / CPU throttle: Remote Cluster kaynaklı
		return MLSignalMetric
	}
	return MLSignalLog
}

// MLMetricExpr — bir ailenin bir serisi. Expr MetricsQL; `{svc}` servis etiketi
// (VM LabelMap'ten), `{win}` kova penceresi ile değiştirilir. Pod etiketi
// ifadede servis düzeyine toplanır (sum/avg/max by ({svc})); counter'lar
// rate/increase ile (reset güvenli). Direction: up | down | both.
type MLMetricExpr struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Expr      string `json:"expr"`
	Direction string `json:"direction"`
	Unit      string `json:"unit,omitempty"`
	// Load — v0.10.1811: seri servisin YÜKÜNÜ ölçer (istek/mesaj hızı); batch
	// kalıbına giren serviste değerlendirilmez (klasik request_rate kuralının
	// aynası, internal/ml/batch.go). Varsayılan serilerin hiçbiri yük değil.
	Load bool `json:"load,omitempty"`
	// VolumeExpr — operatör hatası 2026-11-21: quantile / oran serisinin
	// eşlik eden çağrı sayısı ifadesi (aynı {svc}/{win}); kovada çağrı <
	// MLMetricMinVolume ise kova yazılmaz ve yargılanmaz. Boş = türet
	// (MLMetricVolumeExpr), türetilemezse kapı yok.
	VolumeExpr string `json:"volumeExpr,omitempty"`
}

// DefaultMLMetricFamilies — OTel/Prometheus yaygın adlar; operatör Settings'ten düzenler.
func DefaultMLMetricFamilies() map[string][]MLMetricExpr {
	return map[string][]MLMetricExpr{
		"metric_jvm": {
			{ID: "heap_used", Label: "Heap kullanımı", Expr: "avg by ({svc}) (jvm_memory_used_bytes{jvm_memory_type=\"heap\"})", Direction: "up", Unit: "bytes"},
			{ID: "gc_time", Label: "GC süresi", Expr: "sum by ({svc}) (rate(jvm_gc_duration_seconds_sum[{win}]))", Direction: "up", Unit: "s/s"},
			{ID: "threads", Label: "Thread sayısı", Expr: "avg by ({svc}) (jvm_thread_count)", Direction: "up"},
		},
		"metric_pool": {
			{ID: "pool_used", Label: "Havuz kullanımı", Expr: "avg by ({svc}) (db_client_connection_count{state=\"used\"})", Direction: "up"},
			{ID: "pool_wait", Label: "Bağlantı bekleme", Expr: "sum by ({svc}) (rate(db_client_connection_wait_time_sum[{win}]))", Direction: "up", Unit: "s/s"},
		},
		"metric_kafka": {
			{ID: "consumer_lag", Label: "Consumer lag", Expr: "max by ({svc}) (kafka_consumer_records_lag_max)", Direction: "up"},
			{ID: "fetch_throttle", Label: "Fetch throttle", Expr: "max by ({svc}) (kafka_consumer_fetch_throttle_time_max)", Direction: "up", Unit: "ms"},
		},
		"metric_http_client": {
			{ID: "client_p95", Label: "HTTP client p95", Expr: "histogram_quantile(0.95, sum by ({svc}, le) (rate(http_client_request_duration_seconds_bucket[{win}])))", Direction: "up", Unit: "s", VolumeExpr: httpClientVolumeExpr},
			{ID: "client_5xx", Label: "HTTP client 5xx oranı", Expr: "sum by ({svc}) (rate(http_client_request_duration_seconds_count{http_response_status_code=~\"5..\"}[{win}])) / sum by ({svc}) (rate(http_client_request_duration_seconds_count[{win}]))", Direction: "up", VolumeExpr: httpClientVolumeExpr},
		},
		// v0.10.2020 — cAdvisor pod toplam satırı (container="") ve duraklatma
		// kabı (container="POD") süzülür; clusters katmanının süzgeciyle aynı
		// (thanos/pod_family.go). Süzgeçsiz toplam pod'u iki kez sayıyordu.
		"metric_k8s": {
			{ID: "cpu", Label: "CPU kullanımı", Expr: "sum by ({svc}) (rate(container_cpu_usage_seconds_total{container!=\"\",container!=\"POD\"}[{win}]))", Direction: "up", Unit: "core"},
			{ID: "memory", Label: "Bellek (working set)", Expr: "sum by ({svc}) (container_memory_working_set_bytes{container!=\"\",container!=\"POD\"})", Direction: "up", Unit: "bytes"},
			{ID: "restarts", Label: "Pod restart", Expr: "sum by ({svc}) (increase(kube_pod_container_status_restarts_total[{win}]))", Direction: "up"},
		},
	}
}

// MLQuality — kalite çerçevesi (üç sinyal ortak; operatör 2026-10-31).
// Dedektör olayı yazılmadan önce recorder bu kapılardan geçirir; bastırılan
// olay sayacı self-obs'ta (sebep başına). Operatör kararları hiçbir alanı
// sürmez (v0.10.2269).
type MLQuality struct {
	// ImpactMinRel — etki eşiği: |gözlenen − taban| / taban en az bu (0..10, varsayılan 0.2).
	ImpactMinRel float64 `json:"impactMinRel"`
	// ImpactMinAbs — etki eşiği mutlak fark (birim serinin birimi; 0 = yok).
	ImpactMinAbs float64 `json:"impactMinAbs"`
	// RegimeHours — aynı olay bu kadar saat kesintisiz sürerse rejim değişimi
	// sayılır: yeni normal, olay uzatılmaz (1..168, varsayılan 6).
	RegimeHours int `json:"regimeHours"`
	// ConfirmWindowMin — teyit penceresi: aynı servisin başka dedektör/sinyal
	// olayı ± bu kadar dakikadaysa teyit (1..120, varsayılan 10).
	ConfirmWindowMin int `json:"confirmWindowMin"`
	// Geri bildirim alanları (feedbackOff/MinNegatives/ZStep/MaxBoost)
	// v0.10.2218'de kalktı (K3): kararlar eşik değiştirmez; eski blob'daki
	// anahtarlar okunurken yok sayılır. hygieneOff (taban hijyeni) da
	// v0.10.2269'da kalktı: kararlar tabanı da değiştirmez; eski blob'daki
	// anahtar aynı şekilde yok sayılır (TestMLConfigIgnoresRemovedKeys).
}

// MLKafkaLagImpactFloor — v0.10.2041 (Operator-reported: "Consumer lag
// 12'ye çıkması sorun değil"): Kafka consumer lag ML olayının MUTLAK etki
// tabanı (kayıt). Ürünün Messaging "Genel bakış eşiği" ile AYNI sayı:
// frontend/src/lib/kafkaMetrics.ts `max_lag` tonu ge(1000, 10000) — "1.000
// üstü sarı" (frontend/src/lib/kafkaLagFloor.pin.test.ts bu sabiti bu
// dosyadan okuyup karşılaştırır). Ayar alanı değil; tek yer.
const MLKafkaLagImpactFloor = 1000

// DefaultMLQuality — makul varsayılanlar.
func DefaultMLQuality() MLQuality {
	return MLQuality{ImpactMinRel: 0.2, RegimeHours: 6, ConfirmWindowMin: 10}
}

// NormalizeMLQuality — SAF: sınır dışı = varsayılan.
func NormalizeMLQuality(q MLQuality) MLQuality {
	d := DefaultMLQuality()
	if q == (MLQuality{}) { // eski blob: quality alanı yok
		return d
	}
	if q.ImpactMinRel < 0 || q.ImpactMinRel > 10 {
		q.ImpactMinRel = d.ImpactMinRel
	}
	if q.ImpactMinAbs < 0 || q.ImpactMinAbs > 1e12 {
		q.ImpactMinAbs = 0
	}
	q.RegimeHours = clampInt(q.RegimeHours, 1, 168, d.RegimeHours)
	q.ConfirmWindowMin = clampInt(q.ConfirmWindowMin, 1, 120, d.ConfirmWindowMin)
	return q
}

// MLConfig — blob.
type MLConfig struct {
	// Enabled — ana anahtar. false: tik yalnız sayaç günceller, ES'e sorgu yok.
	Enabled bool `json:"enabled"`
	// Detectors — dedektör adı → açık mı (eksik = kapalı).
	Detectors map[string]bool `json:"detectors"`
	// v0.10.2067 — eski `promotion` (dedektör başına terfi kopyası) alanı
	// kaldırıldı: Problem'i yalnız ML grubu açar (GroupProblems). Kayıtlı
	// blobdaki alan okunmaz; json.Unmarshal bilinmeyen alanı yok sayar.
	// BucketSec — ES date_histogram kovası (60..3600, varsayılan 300).
	BucketSec int `json:"bucketSec"`
	// TickSec — alt sistem tiki (60..3600, varsayılan 300).
	TickSec int `json:"tickSec"`
	// TimeoutMs — tik içi ES isteği zaman aşımı (1000..60000, varsayılan 10000).
	TimeoutMs int `json:"timeoutMs"`
	// MaxServices — tek agregasyonun terms tavanı (10..5000, varsayılan 500).
	MaxServices int `json:"maxServices"`
	// MaxESQueriesPerTick — ES tik tavanı (1..20, varsayılan 4: log RED 1 +
	// şablon sayımı 1 + yeni aile backfill'i 1 (v0.10.1755, kararı C) + kod/pod
	// kırılımı 1 (v0.10.1756); backfill'ler seyrek, çoğu tik 3).
	MaxESQueriesPerTick int `json:"maxEsQueriesPerTick"`
	// BaselineDays — hacim/hata tabanı için geriye bakış (3..28, varsayılan 21;
	// v0.10.1767: 7 günde tek cumartesi → sınıf eşleşmesi <3, taban tüm günlere
	// düşüyordu, cumartesi sahte düşüş üretirdi).
	BaselineDays int `json:"baselineDays"`
	// MinBaselineRate — tabanı bu kadar satır/kova altında olan servis için
	// hacim/susma dedektörü sessiz (0..1e6, varsayılan 5).
	MinBaselineRate float64 `json:"minBaselineRate"`
	// DwellBuckets — olay açılmadan önce art arda kaç kova sapmalı (1..12, varsayılan 2).
	DwellBuckets int `json:"dwellBuckets"`
	// DailyEventCap — dedektör başına günlük yeni olay tavanı (10..10000, varsayılan 200).
	DailyEventCap int `json:"dailyEventCap"`
	// IngestLagSec — ES ingest gecikme payı (0..3600, varsayılan 120): son kova
	// ancak kova sonu + pay geçince değerlendirilir (kalite çerçevesi, log).
	IngestLagSec int `json:"ingestLagSec"`
	// SlowRequestSec — op_latency (B2, v0.10.1769): "yavaş istek" eşiği, saniye
	// (0.05..60, varsayılan 1). p99 yerine yavaş istek ORANI değerlendirilir.
	SlowRequestSec float64 `json:"slowRequestSec"`
	// MinAffectedRequests — kovada etkilenen istek sayısı bundan azsa olay yok (1..10000, varsayılan 5).
	MinAffectedRequests int `json:"minAffectedRequests"`
	// ChronicEpisodes — son 7 günde ≥ bu kadar epizot → yeni olay yerine tek "kronik" kaydı (2..100, varsayılan 5).
	ChronicEpisodes int `json:"chronicEpisodes"`
	// VMTargetCardinality — bağımlılık: servis başına en çok K hedef (topk; 1..200, varsayılan 20; v0.10.1764).
	VMTargetCardinality int `json:"vmTargetCardinality"`
	// VMServiceBatch — ham histogram sorgusunda bir gruptaki servis sayısı (5..500, varsayılan 50).
	VMServiceBatch int `json:"vmServiceBatch"`
	// BackfillTimeoutMs — geçmiş doldurma isteği zaman aşımı (5000..120000, varsayılan 30000; v0.10.1763).
	BackfillTimeoutMs int `json:"backfillTimeoutMs"`
	// BackfillIntervalMs — geçmiş doldurma istekleri arası bekleme (200..60000, varsayılan 2000).
	BackfillIntervalMs int `json:"backfillIntervalMs"`
	// MinBaselineSamples — eksik veri kuralı: taban örneği bundan azsa sessiz (5..500, varsayılan 20).
	MinBaselineSamples int `json:"minBaselineSamples"`
	// CriticalZ — robust z eşiği (1..20, varsayılan 4).
	CriticalZ float64 `json:"criticalZ"`
	// InfluencerField — kanal kodu alanı (ES keyword); boş = adaylardan keşfet.
	InfluencerField string `json:"influencerField"`
	// ErrorLevels — hata sayılan seviye değerleri (küçük harf).
	ErrorLevels []string `json:"errorLevels"`
	// MetricFamilies — aile (dedektör adı) → MetricsQL serileri (M1; varsayılan + düzenlenebilir).
	MetricFamilies map[string][]MLMetricExpr `json:"metricFamilies"`
	// Quality — kalite çerçevesi (etki, rejim, teyit).
	Quality MLQuality `json:"quality"`
	// Baseline — v0.10.1814 (öğrenme döngüsü Faz 1, audit §4.2): günlük
	// baseline gözlem işi `ml.baseline.enabled`. nil = kapalı (varsayılan).
	// İşaretçi + omitempty: ConfigHash'e girmez (olay kanıtındaki hash bu
	// anahtarla değişmez — tespit davranışı aynı).
	Baseline *MLBaselineSettings `json:"baseline,omitempty"`
	// GroupProblems — v0.10.2052 (anomali tekilleştirme D4, operatör onayı
	// 2026-11-12): ≥ 2 farklı sinyalli ML grubu gerçek Problem açar. TEK
	// anahtar; nil = AÇIK (varsayılan), false = yalnız gölge kaydı. İşaretçi
	// + omitempty: ConfigHash'e girmez (tespit ayarı değil).
	GroupProblems *bool `json:"groupProblems,omitempty"`
	// PublishGates — v0.10.2473 (operatör kararı 2026-11-26): gürültü
	// kapılarının kipi, off | shadow | on. "" = varsayılan (on); kayıtlı açık
	// değer kazanır. omitempty: ConfigHash'e girmez (tespit ayarı değil —
	// olay aynı üretilir, yalnız liste ve Problem adaylığı değişir).
	PublishGates string `json:"publishGates,omitempty"`
	// LagDailyPattern — v0.10.2476 (operatör kararı): önceki 7 günün ≥ 3'ünde
	// benzer saatte tekrarlayan consumer lag olayının Problem'i P3 açılır
	// ("beklenen günlük desen"; ml_lag_pattern.go). nil = AÇIK (varsayılan),
	// false = v0.10.2396 önceliği aynen. omitempty: ConfigHash'e girmez.
	LagDailyPattern *bool `json:"lagDailyPattern,omitempty"`
	// PrecisionShadow — v0.10.2486 (precision programı B.2): otomatik gölge
	// kuralı (ml_precision_shadow.go). nil = varsayılan (mode shadow = yalnız
	// rapor). ConfigHash'e girmez (tespit ayarı değil).
	PrecisionShadow *MLPrecisionShadow `json:"precisionShadow,omitempty"`
	// MemLeak — v0.10.2515: pod_mem_leak eşikleri (ml_mem_leak.go). Tespit
	// ayarıdır: ConfigHash'e girer.
	MemLeak MLMemLeakSettings `json:"memLeak"`
	// CPUThrottle — pod_cpu_throttle ayarı (problem_standard_cputhrottle.go).
	// Tespit ayarıdır: ConfigHash'e girer.
	CPUThrottle MLCPUThrottleSettings `json:"cpuThrottle"`
}

// Gürültü kapısı kipleri (MLConfig.PublishGates). off: kapılar hiç
// değerlendirilmez; shadow: sonuç yalnız kayda ve rapora yazılır; on: hacim /
// mutlak fark / görünür sapma kapısında kalan olay ana listede görünmez ve
// Problem adayı olmaz (Elenenler'de nedeniyle okunur).
const (
	MLGatesOff    = "off"
	MLGatesShadow = "shadow"
	MLGatesOn     = "on"
)

// NormalizeMLGatesMode — SAF: tanınmayan / boş değer "" (= varsayılan).
func NormalizeMLGatesMode(m string) string {
	switch m {
	case MLGatesOff, MLGatesShadow, MLGatesOn:
		return m
	}
	return ""
}

// PublishGatesMode — SAF: yürürlükteki kip; kayıtlı değer yoksa on.
func (c MLConfig) PublishGatesMode() string {
	if m := NormalizeMLGatesMode(c.PublishGates); m != "" {
		return m
	}
	return MLGatesOn
}

// GroupProblemsOn — SAF: ana anahtar VE grup → Problem anahtarı (nil = açık).
func (c MLConfig) GroupProblemsOn() bool {
	return c.Enabled && (c.GroupProblems == nil || *c.GroupProblems)
}

// LagDailyPatternOn — SAF: lag günlük desen kuralı (nil = açık).
func (c MLConfig) LagDailyPatternOn() bool {
	return c.LagDailyPattern == nil || *c.LagDailyPattern
}

// MLGroupRulePrefix — ML grubunun açtığı Problem'in kural kimliği öneki
// (v0.10.2015 gölge, v0.10.2052 canlı). `anomaly-auto:` ailesi: bildirim
// türü "anomaly", kategori ve incident yolu değişmez (audit §6 B). Kuyruk:
// grubun ilk üyesinin olay kimliği → detay bağlantısı /anomalies/ml/<id>.
const MLGroupRulePrefix = PromotedAnomalyRulePrefix + "group:"

// MLSvcRulePrefix — v0.10.2130 (spec-ml-service-level dilim 4, operatör
// kararı 2026-11-14 "Yenileri canlıya al"): servis düzeyi ML Problem'i
// (`anomaly-auto:svc:<servis>`; svc_error_rate / svc_breadth). Grup
// Problem'iyle AYNI tekilleştirme anahtarını (servis) paylaşır; yaşam
// döngüsünün sahibi yine ML kaydedicisi (ml/group_live.go).
const MLSvcRulePrefix = PromotedAnomalyRulePrefix + "svc:"

// MLBaselineSettings — günlük baseline işi ayarı (system_settings `ml.baseline`).
type MLBaselineSettings struct {
	Enabled bool `json:"enabled"`
}

// BaselineOn — SAF: ana anahtar VE baseline anahtarı.
func (c MLConfig) BaselineOn() bool { return c.Enabled && c.Baseline != nil && c.Baseline.Enabled }

// mlDefaultOnDetectors — v0.10.2059 (operatör 2026-11-12: "Davis
// yetenekleri varsayılan AÇIK"): ML'e taşınan Davis özne yetenekleri.
// Varsayılan blobda ve blobda HİÇ yazılmamış anahtarda açık; operatörün
// kaydettiği değer (true/false) aynen korunur. Ana anahtar (Enabled) ayrı.
var mlDefaultOnDetectors = map[string]bool{"op_latency": true, "dependency_error_rate": true, "metric_kafka": true,
	"dependency_latency":   true, // v0.10.2091: operatör kararı 2026-11-13 (boş blob / yeni kurulum)
	"new_template":         true, // v0.10.2069: eski log_template_new taşıması (birleşik yetenek, varsayılan açık)
	"svc_error_rate":       true, // v0.10.2077: eski anomaly:*:error_rate işinin ML karşılığı (birleşik yetenek)
	"svc_breadth":          true, // v0.10.2086: eski svc-slowdown işinin ML karşılığı (birleşik yetenek)
	"svc_response_time":    true, // v0.10.2385: etki olayı (operatör kararı 2026-11-19: etki olayları varsayılan açık)
	"endpoint_impact":      true, // v0.10.2474: uç nokta etki olayı (operatör 2026-11-26; kapatılabilir, deploy gerekmez)
	"endpoint_tail":        true, // v0.10.2590: gölge (operatör 2026-12-06 "varsayılan açık"; Problem açmaz)
	"svc_downstream_error": true, // gölge (operatör 2026-12-15: BFF timeout patlaması; Problem açmaz)
	MLDetPodOOM:            true, // v0.10.2476: OOMKilled pod → Problem (operatör 2026-11-26; Settings › ML'den kapatılır)
	MLDetPodMemLeak:        true, // v0.10.2515: belleği düzenli artan pod (operatör 2026-11-30; Settings › ML'den kapatılır)
	MLDetPodCPUThrottle:    true} // uzun süren CPU throttle (spec 2026-12-05; dilim 2 2026-12-18: varsayılan problem kipi; Settings › ML'den kapatılır)

// MLDetectorDefaultOn — SAF: dedektörün varsayılan durumu.
func MLDetectorDefaultOn(name string) bool { return mlDefaultOnDetectors[name] }

// DefaultMLConfig — ana anahtar kapalı; dedektörler kapalı (Davis
// yetenekleri hariç, mlDefaultOnDetectors); eşikler makul.
func DefaultMLConfig() MLConfig {
	d := map[string]bool{}
	for _, n := range MLDetectorNames {
		d[n] = MLDetectorDefaultOn(n)
	}
	return MLConfig{Enabled: false, Detectors: d,
		BucketSec: 300, TickSec: 300, TimeoutMs: 10000, MaxServices: 500, MaxESQueriesPerTick: 4,
		BaselineDays: 21, MinBaselineRate: 5, DwellBuckets: 2, DailyEventCap: 200,
		IngestLagSec: 120, BackfillTimeoutMs: 30000, BackfillIntervalMs: 2000, VMTargetCardinality: 20, VMServiceBatch: 50, SlowRequestSec: 1, MinAffectedRequests: 5, ChronicEpisodes: 5, MinBaselineSamples: 20, CriticalZ: 4, MetricFamilies: DefaultMLMetricFamilies(), Quality: DefaultMLQuality(),
		MemLeak:     DefaultMLMemLeak(),
		CPUThrottle: DefaultMLCPUThrottle(),
		ErrorLevels: []string{"error", "err", "fatal", "critical", "severe", "emerg", "alert"}}
}

func clampInt(v, lo, hi, def int) int {
	if v < lo || v > hi {
		return def
	}
	return v
}

// NormalizeMLConfig — SAF: sınırlar + eksik/bilinmeyen dedektör anahtarları.
func NormalizeMLConfig(c MLConfig) MLConfig {
	d := DefaultMLConfig()
	c.BucketSec = clampInt(c.BucketSec, 60, 3600, d.BucketSec)
	c.TickSec = clampInt(c.TickSec, 60, 3600, d.TickSec)
	c.TimeoutMs = clampInt(c.TimeoutMs, 1000, 60000, d.TimeoutMs)
	c.MaxServices = clampInt(c.MaxServices, 10, 5000, d.MaxServices)
	c.MaxESQueriesPerTick = clampInt(c.MaxESQueriesPerTick, 1, 20, d.MaxESQueriesPerTick)
	c.BaselineDays = clampInt(c.BaselineDays, 3, 28, d.BaselineDays)
	c.DwellBuckets = clampInt(c.DwellBuckets, 1, 12, d.DwellBuckets)
	c.DailyEventCap = clampInt(c.DailyEventCap, 10, 10000, d.DailyEventCap)
	c.IngestLagSec = clampInt(c.IngestLagSec, 0, 3600, d.IngestLagSec)
	if c.SlowRequestSec < 0.05 || c.SlowRequestSec > 60 {
		c.SlowRequestSec = d.SlowRequestSec
	}
	c.MinAffectedRequests = clampInt(c.MinAffectedRequests, 1, 10000, d.MinAffectedRequests)
	c.ChronicEpisodes = clampInt(c.ChronicEpisodes, 2, 100, d.ChronicEpisodes)
	c.VMTargetCardinality = clampInt(c.VMTargetCardinality, 1, 200, d.VMTargetCardinality)
	c.VMServiceBatch = clampInt(c.VMServiceBatch, 5, 500, d.VMServiceBatch)
	c.BackfillTimeoutMs = clampInt(c.BackfillTimeoutMs, 5000, 120000, d.BackfillTimeoutMs)
	c.BackfillIntervalMs = clampInt(c.BackfillIntervalMs, 200, 60000, d.BackfillIntervalMs)
	c.MinBaselineSamples = clampInt(c.MinBaselineSamples, 5, 500, d.MinBaselineSamples)
	c.Quality = NormalizeMLQuality(c.Quality)
	c.MemLeak = NormalizeMLMemLeak(c.MemLeak)
	c.CPUThrottle = NormalizeMLCPUThrottle(c.CPUThrottle)
	if c.CriticalZ < 1 || c.CriticalZ > 20 {
		c.CriticalZ = d.CriticalZ
	}
	if len(c.ErrorLevels) == 0 {
		c.ErrorLevels = d.ErrorLevels
	}
	if c.MetricFamilies == nil {
		c.MetricFamilies = map[string][]MLMetricExpr{}
	}
	for fam, def := range d.MetricFamilies {
		if _, ok := c.MetricFamilies[fam]; !ok {
			c.MetricFamilies[fam] = def
		}
	}
	for fam, list := range c.MetricFamilies {
		if _, ok := d.MetricFamilies[fam]; !ok {
			delete(c.MetricFamilies, fam)
			continue
		}
		kept := list[:0]
		for _, e := range list {
			if e.ID == "" || e.Expr == "" {
				continue
			}
			if e.Direction != "up" && e.Direction != "down" && e.Direction != "both" {
				e.Direction = "up"
			}
			kept = append(kept, e)
		}
		c.MetricFamilies[fam] = kept
	}
	if c.MinBaselineRate < 0 || c.MinBaselineRate > 1e6 {
		c.MinBaselineRate = d.MinBaselineRate
	}
	c.PublishGates = NormalizeMLGatesMode(c.PublishGates)
	ps := c.PrecisionShadowSettings() // v0.10.2486: her zaman dolu (UI eşikleri görür)
	c.PrecisionShadow = &ps
	if c.Detectors == nil {
		c.Detectors = map[string]bool{}
	}
	known := map[string]bool{}
	for _, name := range MLDetectorNames {
		known[name] = true
		if _, ok := c.Detectors[name]; !ok {
			c.Detectors[name] = MLDetectorDefaultOn(name)
		}
	}
	for name := range c.Detectors {
		if !known[name] {
			delete(c.Detectors, name)
		}
	}
	return c
}

// DetectorOn — SAF: ana anahtar VE dedektör anahtarı.
func (c MLConfig) DetectorOn(name string) bool { return c.Enabled && c.Detectors[name] }

// ConfigHash — SAF: normalize blob'un FNV-64 özeti (olay kanıtı + backtest:
// hangi ayarla üretildi; replay/what-if karşılaştırması).
func (c MLConfig) ConfigHash() string {
	n := NormalizeMLConfig(c)
	n.Baseline = nil        // v0.10.1814: gözlem işi tespit ayarı değil
	n.GroupProblems = nil   // v0.10.2052: Problem anahtarı tespit ayarı değil
	n.PublishGates = ""     // v0.10.2473: kapı kipi tespit ayarı değil
	n.LagDailyPattern = nil // v0.10.2476: öncelik anahtarı tespit ayarı değil
	n.PrecisionShadow = nil // v0.10.2486: gölge kuralı tespit ayarı değil
	raw, _ := json.Marshal(n)
	h := fnv.New64a()
	_, _ = h.Write(raw)
	return fmt.Sprintf("%016x", h.Sum64())
}

// GetMLConfig — kayıtlı blob ya da varsayılan (CH hatasında varsayılan =
// kapalı: geçici kesinti ES'e sorgu açmaz).
func (s *Store) GetMLConfig(ctx context.Context) MLConfig {
	c, _ := s.ReadMLConfig(ctx)
	return c
}

// ReadMLConfig — GetMLConfig'in okuma hatasını SÖYLEYEN hâli. Ayar formu bunu kullanır:
// okunamayan ayar varsayılan gibi gösterilip kaydedilirse kayıtlının üstüne
// yazılırdı. Hatada değer yine yumuşak düşüş değeridir.
func (s *Store) ReadMLConfig(ctx context.Context) (MLConfig, error) {
	raw, err := s.GetSetting(ctx, mlSettingsKey)
	if err != nil {
		return DefaultMLConfig(), err
	}
	if len(raw) == 0 {
		return DefaultMLConfig(), nil
	}
	var c MLConfig
	if err := json.Unmarshal(raw, &c); err != nil {
		return DefaultMLConfig(), nil
	}
	return NormalizeMLConfig(c), nil
}

// SaveMLConfig — admin PUT; çağıran audit düşer (eski/yeni).
func (s *Store) SaveMLConfig(ctx context.Context, c MLConfig) error {
	raw, err := json.Marshal(NormalizeMLConfig(c))
	if err != nil {
		return err
	}
	return s.PutSetting(ctx, mlSettingsKey, raw)
}

// MLStats — alt sistemin /admin/stats görüntüsü (self-obs). Alan adları
// internal/ml ile birebir; ayrı tip (döngü). Süreç-içi; lider dışı
// pod'da sıfır = doğru cevap. Bellek yalnız bilgi amaçlı (operatör).
type MLStats struct {
	Placement      string `json:"placement"` // sre | worker | off
	Enabled        bool   `json:"enabled"`   // ana anahtar (son okunan blob)
	Leader         bool   `json:"leader"`
	TableReady     bool   `json:"tableReady"`
	Ticks          int64  `json:"ticks"`
	Skipped        int64  `json:"skipped"`
	LastUnix       int64  `json:"lastUnix"`
	LastDurationMs int64  `json:"lastDurationMs"`
	LastESMs       int64  `json:"lastEsMs"`
	ESP95Ms        int64  `json:"esP95Ms"`
	ESQueries      int64  `json:"esQueries"`
	VMQueries      int64  `json:"vmQueries"`
	Partial        int64  `json:"partial"`  // v0.10.1765: kısmi ES sonucuyla atlanan dedektör tiki (kümülatif)
	LastDocs       int64  `json:"lastDocs"` // son log RED penceresinde toplanan belge // v0.10.1758: VM sorguları ES bütçesinden ayrı
	LastCHMs       int64  `json:"lastChMs"` // taban CH sorgusu (trace T1)
	Events         int64  `json:"events"`
	SeriesInMemory int64  `json:"seriesInMemory"`
	// Kalite süzgeci bastırmaları (kümülatif, süreç-içi).
	SuppressedImpact int64 `json:"suppressedImpact"`
	SuppressedRegime int64 `json:"suppressedRegime"`
	SuppressedBatch  int64 `json:"suppressedBatch"` // v0.10.1811: batch kuralının kestiği aday (kümülatif)
	// SuppressedVolume — 2026-11-21: metrik ailesi hacim kapısının (quantile /
	// oran serisi, kovada < MLMetricMinVolume çağrı) yazmadığı kova (kümülatif).
	SuppressedVolume int64 `json:"suppressedVolume"`
	// EarlyTicks / Probes — v0.10.2377 (etki olayı I2): dakikalık etki
	// yoklaması ve yoklamanın açtığı erken tam tik (kümülatif, süreç-içi).
	// Ticks yalnız ZAMANLI tiki sayar.
	EarlyTicks int64 `json:"earlyTicks"`
	Probes     int64 `json:"probes"`
	// LastKinds — v0.10.1812: son tikin sinyal türü ölçümü (lider pod belleği).
	LastKinds map[string]MLKindTick `json:"lastKinds,omitempty"`
	// RecordInvalid — v0.10.2199 (anomali kartı H1, ölçüt 11): olay-kaydı
	// doğrulayıcısından kalan kayıt, dedektör başına (kümülatif, süreç-içi).
	RecordInvalid map[string]int64 `json:"recordInvalid,omitempty"`
	LastError     string           `json:"lastError,omitempty"`
}
