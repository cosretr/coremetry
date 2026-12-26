package thanos

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// PromQL builders for the /clusters surface. One query per
// (cluster, signal) — grouped by (namespace, pod), NEVER a query
// per pod (audit §4). All list queries wear two cardinality
// shields: the per-cluster namespace regex and a topk cap.
//
// Metric names are the platform-monitoring (cAdvisor +
// kube-state-metrics) conventions:
//   container_cpu_usage_seconds_total      — CPU, counter (cores·s)
//   container_memory_working_set_bytes     — memory, gauge (bytes)
//   kube_pod_container_resource_limits     — limits (kube-state-metrics)
// Their availability on a given Thanos tenancy is VERIFIED at
// integration time (audit §4/§8 — count() probe), not assumed;
// limits are best-effort at query time.

// podListLimit caps the list-view result set per cluster — the
// clampLimit spirit applied to PromQL. maxSeriesParsed backstops
// it on the parse side.
const podListLimit = 500

// escapeLabelValue escapes a value for use inside a PromQL label
// matcher string: backslashes first, then quotes. The namespace
// filter is a REGEX by contract, so regex metacharacters are the
// operator's to use — only string-literal framing is escaped.
func escapeLabelValue(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return v
}

// nsMatcher renders the optional namespace=~ conjunct. Empty
// filter → empty string (all namespaces; topk still caps).
func nsMatcher(nsFilter string) string {
	if nsFilter == "" {
		return ""
	}
	return fmt.Sprintf(`,namespace=~"%s"`, escapeLabelValue(nsFilter))
}

// NamespaceMatcher — v0.10.955 — nsMatcher'ın dışa açık İNCE sarmalayıcısı
// (Rollouts v2 P1.2; docs/rollouts/v2-audit.md §3.4, §4.9): işçi sorguları
// da cluster'ın NamespaceFilter kalkanını taşısın. Çıktı sözleşmesi
// nsMatcher'ın AYNISI: boş filtre → ""; aksi hâlde BAŞTA VİRGÜLLÜ
// `,namespace=~"<regex>"` bağlacı. Mevcut bir matcher'ın arkasına eklenir
// (`kube_x{pod!=""` + NamespaceMatcher(f) + `}`); PromQL baştaki virgülü
// kabul etmez, seçicide başka matcher yoksa çağıran bir tane koyar.
// Regex operatöründür; yalnız dize çerçevesi kaçışlanır.
func NamespaceMatcher(nsFilter string) string { return nsMatcher(nsFilter) }

// podCPUQuery — per-pod CPU in cores: 5m rate over the cAdvisor
// counter, container!="" drops the pause/aggregate rows,
// pod!="" drops node-level series.
// podMatcher — v0.9.536. Envanter sorgularının pod seçicisi. podRe
// boşken eski davranış (pod!=""); doluyken pod=~"<re>" — PromQL =~
// TAM eşleşir (kısmi değil), regex istemcinin "(aday1|aday2)-.*"
// önek kalıbıdır.
//
// Neden var (operator-reported, prod): envanter topk(500) cluster
// GENELİNDE en işlekleri döndürür; 0.001 core'luk BFF pod'ları büyük
// prod cluster'ında ilk 500'e hiç giremiyordu → istemci eşleştirmesi
// ne kadar doğru olursa olsun hiç gelmeyen pod'u eşleştiremez ve
// Pods/Infrastructure "No pods matched" gösteriyordu. Hedefli seçici
// topk'u servisin KENDİ pod'ları içinde işletir — kesme fiilen kalkar.
func podMatcher(podRe string) string {
	if podRe == "" {
		return `pod!=""`
	}
	return fmt.Sprintf(`pod=~"%s"`, escapeLabelValue(podRe))
}

func podCPUQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (namespace, pod) (rate(container_cpu_usage_seconds_total{container!="",%s%s}[5m])))`,
		podListLimit, podMatcher(podRe), nsMatcher(nsFilter))
}

// podMemQuery — per-pod working-set bytes (the OOM-relevant
// number, matching `kubectl top pod`).
func podMemQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (namespace, pod) (container_memory_working_set_bytes{container!="",%s%s}))`,
		podListLimit, podMatcher(podRe), nsMatcher(nsFilter))
}

// podLimitQuery — per-pod resource limits from kube-state-metrics.
// resource is "cpu" (cores) or "memory" (bytes). Best-effort: the
// caller tolerates this series being entirely absent.
func podLimitQuery(resource, nsFilter, podRe string) string {
	return fmt.Sprintf(
		`sum by (namespace, pod) (kube_pod_container_resource_limits{resource="%s",%s%s})`,
		escapeLabelValue(resource), podMatcher(podRe), nsMatcher(nsFilter))
}

// podRequestQuery — podLimitQuery's sibling for resource REQUESTS
// (v0.8.580, audit: clusters-requests-nodes-audit.md §3). Same
// best-effort contract; the two percentages answer different
// questions — limit = throttle/OOM proximity, request =
// provisioning accuracy — so both ride the row.
func podRequestQuery(resource, nsFilter, podRe string) string {
	return fmt.Sprintf(
		`sum by (namespace, pod) (kube_pod_container_resource_requests{resource="%s",%s%s})`,
		escapeLabelValue(resource), podMatcher(podRe), nsMatcher(nsFilter))
}

// singlePodCPUQuery / singlePodMemQuery — the drawer's range-query
// variants, pinned to one (namespace, pod). No topk: one pod by
// construction.
//
// win (v0.10.2697) — hız penceresi, podRateWindow'dan: 7 / 30 günlük aralıkta adım 30 dk / 2 sa'tir; sabit
// 5 dk her adımın küçük bir örneğini okuyor, seyreltilmiş (downsampled) blokta hiç nokta üretemiyordu.
func singlePodCPUQuery(namespace, pod, win string) string {
	return fmt.Sprintf(
		`sum(rate(container_cpu_usage_seconds_total{container!="",namespace="%s",pod="%s"}[%s]))`,
		escapeLabelValue(namespace), escapeLabelValue(pod), win)
}

func singlePodMemQuery(namespace, pod string) string {
	return fmt.Sprintf(
		`sum(container_memory_working_set_bytes{container!="",namespace="%s",pod="%s"})`,
		escapeLabelValue(namespace), escapeLabelValue(pod))
}

// singleNamespaceCPUQuery / singleNamespaceMemQuery — namespace-trend
// drawer'ının range-query'leri (v0.9.2, namespace-trend audit §3):
// singlePod* sorgularının pod pini kalkmış aynası — namespace'in TÜM
// pod'larının toplamı tek seri olarak döner.
func singleNamespaceCPUQuery(namespace string) string {
	return fmt.Sprintf(
		`sum(rate(container_cpu_usage_seconds_total{container!="",pod!="",namespace="%s"}[5m]))`,
		escapeLabelValue(namespace))
}

func singleNamespaceMemQuery(namespace string) string {
	return fmt.Sprintf(
		`sum(container_memory_working_set_bytes{container!="",pod!="",namespace="%s"})`,
		escapeLabelValue(namespace))
}

// ── node-scope queries (v0.8.582, audit: clusters-node-metrics-
// audit.md §2) ──────────────────────────────────────────────────
//
// Dar kapsam: CPU / memory / sayı — hepsi node-exporter ailesinden,
// kube-state-metrics'e ZORUNLU bağımlılık yok (MemPct paydası
// MemTotal, aynı aile). Satır anahtarı `instance`; kube_node_info
// yalnız görünen adı güzelleştiren best-effort join. nsMatcher
// UYGULANMAZ (node namespace'siz); topk kalkanı kalır — node
// ölçeğinde neredeyse hiç tetiklenmez ama bedava ve deseni tekdüze
// tutar. Cluster başına sabit 5 sorgu, node sayısından bağımsız.

// nodeCPUQuery — kullanılan çekirdek (idle-dışı cpu-saniye oranı).
func nodeCPUQuery() string {
	return fmt.Sprintf(
		`topk(%d, sum by (instance) (rate(node_cpu_seconds_total{mode!="idle"}[5m])))`,
		podListLimit)
}

// nodeMemTotalQuery / nodeMemAvailQuery — used = Total − Avail;
// MemPct = used/Total. Payda zorunlu aileden geldiği için memory
// yüzdesi best-effort'a MUHTAÇ DEĞİL.
func nodeMemTotalQuery() string {
	return fmt.Sprintf(
		`topk(%d, sum by (instance) (node_memory_MemTotal_bytes))`, podListLimit)
}

func nodeMemAvailQuery() string {
	return fmt.Sprintf(
		`topk(%d, sum by (instance) (node_memory_MemAvailable_bytes))`, podListLimit)
}

// nodeCPUCountQuery — çekirdek sayısı (CPU% paydası): her çekirdek
// tam olarak bir idle serisi taşır. BEST-EFFORT: dönmezse CPUPct 0
// kalır (HostRow.MemPct "0 = bilinmiyor" sözleşmesi).
func nodeCPUCountQuery() string {
	return fmt.Sprintf(
		`topk(%d, count by (instance) (node_cpu_seconds_total{mode="idle"}))`, podListLimit)
}

// nodeInfoQuery — instance→node adı güzelleştirmesi (BEST-EFFORT):
// kube_node_info'nun internal_ip label'ı, instance'ın port'suz
// haliyle eşleşir. kube-state-metrics yoksa satır adı instance kalır.
const nodeInfoQuery = `kube_node_info`

// nodePodCountQuery — node başına ÇALIŞAN pod sayısı (BEST-EFFORT).
// Kaynak, summary/namespace pod sayılarıyla AYNI aile (cAdvisor
// container_cpu_usage_seconds_total) → üç sayı tutarlı; nsFilter'a tabi
// (cluster'ın namespace kalkanı). cAdvisor `node` label'ı taşımıyorsa
// (scrape relabel'ına bağlı) boş döner → nodePodInfoCountQuery.
func nodePodCountQuery(nsFilter string) string {
	return fmt.Sprintf(
		`count by (node) (count by (node, namespace, pod) (container_cpu_usage_seconds_total{container!="",pod!="",node!=""%s}))`,
		nsMatcher(nsFilter))
}

// nodePodInfoCountQuery — yedek: kube-state-metrics kube_pod_info'nun
// `node` label'ı (zamanlanmış her pod; tamamlanmış Job pod'ları dahil
// olabilir — birincil kaynak yoksa).
func nodePodInfoCountQuery(nsFilter string) string {
	return fmt.Sprintf(`count by (node) (kube_pod_info{node!=""%s})`, nsMatcher(nsFilter))
}

// ── node kapasite ailesi (v0.10.2168, Clusters S3) ──────────────
//
// Node başına kapasite / ayrılabilir / istek-limit toplamı / koşul; hepsi
// kube-state-metrics, anahtar KSM `node` etiketi. BEST-EFFORT (aile yoksa
// alan boş). Tüketici ve bütçe gerekçesi node_capacity.go'da.
//
// Namespace kalkanı UYGULANMAZ: bunlar node TOPLAMI (summary kapasite
// sorgularıyla aynı duruş — nsFilter pod listesini daraltır, node toplamını
// değil); süzülmüş istek toplamı "ayrılabilirin yüzde kaçı verildi"
// sorusunu yanlış cevaplardı.
//
// Seri sayısı: cpu|memory çiftli sorgular node başına 2 seri → node
// tablosunun 500 tavanında (podListLimit) 1000 = maxSeriesParsed. pods
// kapasitesi bu yüzden AYRI sorgu (üçlü tek sorgu 334. node'da kırpılırdı).
// topk kalkanı yok: karışık birimli (çekirdek / bayt) vektörde topk yalnız
// bayt serilerini bırakırdı.

// nodeCapacityQuery — kapasite (cpu çekirdek, memory bayt). `max`: node'un
// tek kapasite serisi var; çift scrape toplamı ikiye katlamasın.
func nodeCapacityQuery() string {
	return `max by (node, resource) (kube_node_status_capacity{resource=~"cpu|memory"})`
}

// nodePodCapacityQuery — node'un taşıyabileceği pod sayısı (kubelet maxPods).
func nodePodCapacityQuery() string {
	return `max by (node) (kube_node_status_capacity{resource="pods"})`
}

// nodeAllocatableQuery — ayrılabilir (kapasite − sistem/kubelet ayrımı):
// zamanlayıcının gördüğü tavan.
func nodeAllocatableQuery() string {
	return `max by (node, resource) (kube_node_status_allocatable{resource=~"cpu|memory"})`
}

// nodeRequestsQuery / nodeLimitsQuery — node'a zamanlanmış pod'ların istek /
// limit TOPLAMI. `node!=""`: zamanlanmamış (Pending) pod'un serisi node
// taşımaz. Pod listesindeki istek/limit sorgularıyla (podRequestQuery) aynı
// metrik; yalnız gruplama node.
func nodeRequestsQuery() string {
	return `sum by (node, resource) (kube_pod_container_resource_requests{resource=~"cpu|memory",node!=""})`
}

func nodeLimitsQuery() string {
	return `sum by (node, resource) (kube_pod_container_resource_limits{resource=~"cpu|memory",node!=""})`
}

// nodeConditionQuery — Ready'nin geçerli durumu (true | false | unknown) +
// yalnız ETKİN baskı koşulları. `== 1` KSM'nin 0 değerli kardeş serilerini
// eler (NodeReadyQuery gerekçesi); baskıda status="true" süzgeci sağlıklı
// node'ların "baskı yok" serilerini hiç getirmez → sonuç ≈ node sayısı.
func nodeConditionQuery() string {
	return `max by (node, condition, status) (` +
		`kube_node_status_condition{condition="Ready"} == 1` +
		` or kube_node_status_condition{condition=~"MemoryPressure|DiskPressure|PIDPressure",status="true"} == 1)`
}

// ── cluster-summary queries (v0.8.586, redesign audit §3.1) ─────
//
// Genel görünüm kartları için SKALER cevaplı sorgular — topk'li tam
// vektörler değil (kart için yüzlerce KB pod listesi çekilmez; pod
// SAYISI da topk kesmesine uğramadan TAM sayılır). Tek örneklemli
// vektör döner (metric{} boş); parser ilk örneği okur.

// summaryNodeCountQuery — çekirdek-idle serisi taşıyan instance sayısı.
const summaryNodeCountQuery = `count(count by (instance) (node_cpu_seconds_total{mode="idle"}))`

// summaryPodCountQuery — nsFilter'a tabi TAM pod sayısı.
func summaryPodCountQuery(nsFilter string) string {
	return fmt.Sprintf(
		`count(count by (namespace, pod) (container_cpu_usage_seconds_total{container!="",pod!=""%s}))`,
		nsMatcher(nsFilter))
}

// summaryCPUUsedQuery / summaryMemUsedQuery — cluster toplamı,
// node-exporter ailesinden (sistem yükü dahil — Nodes bölümüyle
// tutarlı; nsFilter pod sayısını daraltır, node toplamını değil).
const summaryCPUUsedQuery = `sum(rate(node_cpu_seconds_total{mode!="idle"}[5m]))`
const summaryMemUsedQuery = `sum(node_memory_MemTotal_bytes) - sum(node_memory_MemAvailable_bytes)`

// ── table enrichment queries (v0.9.37, design handoff B4) ───────
// Hepsi best-effort (kube-state-metrics yoksa alan boş, UI hücresi
// "—" / rozet gizli).

// Pod fazı (Pods tab Status): kube_pod_status_phase==1 → (ns,pod,phase).
// v0.10.136 — podRe: hedefli kip (entity katmanı servis pod'ları). Boş =
// cluster geneli (eski davranış). İnceleme bulgusu: CPU/Mem hedefliyken
// faz/restart/sebep cluster-geneli kalınca 1000-seri tavanında kırpılıp
// tam da sorulan pod'ları düşürebiliyordu.
func podPhaseQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(`kube_pod_status_phase{%s%s} == 1`, podMatcher(podRe), nsMatcher(nsFilter))
}

// Pod restart sayısı (Pods tab Restarts): container restart toplamı.
func podRestartsQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`sum by (namespace, pod) (kube_pod_container_status_restarts_total{%s%s})`,
		podMatcher(podRe), nsMatcher(nsFilter))
}

// v0.10.2245 — Ready kolonu (OpenShift Console "2/2"): hazır container
// sayısı ve toplam container sayısı. İç max by container: HA Prometheus /
// çift KSM kopyası aynı container'ı iki kez saydırmasın.
func podReadyQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`sum by (namespace, pod) (max by (namespace, pod, container) (kube_pod_container_status_ready{%s%s}))`,
		podMatcher(podRe), nsMatcher(nsFilter))
}

// v0.10.2622 — pod'un hazır olma süresi (saniye): Ready koşulunun son
// geçiş zamanı − pod başlangıç zamanı (status.startTime: node pod'u kabul
// ettiği an; planlanma beklemesi HARİÇ), ikisi de kube-state-metrics'ten
// DOĞRUDAN (türetme yok; operatör kararı 2026-12-10). kube_pod_created
// kullanılmaz: OpenShift KSM'i ^kube_.+_created$ serilerini atar ve kolon
// her pod'da "—" kalıyordu (operator-reported 2026-12-14). Her iki tarafta
// max by (namespace, pod): HA Prometheus / çift KSM kopyası seriyi
// çiftlemesin, sonra on (namespace, pod) ile birebir çıkarma. Pod başına
// tek seri — restart sorgusuyla aynı kardinalite, aynı seçici sözleşmesi.
func podReadySecondsQuery(nsFilter, podRe string) string {
	sel := podMatcher(podRe) + nsMatcher(nsFilter)
	return fmt.Sprintf(
		`max by (namespace, pod) (%s{%s}) - on (namespace, pod) max by (namespace, pod) (%s{%s})`,
		MetricPodStatusReadyTime, sel, MetricPodStartTime, sel)
}

func podContainerCountQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`count by (namespace, pod) (max by (namespace, pod, container) (kube_pod_container_status_ready{%s%s}))`,
		podMatcher(podRe), nsMatcher(nsFilter))
}

// Pod son-sonlanma sebebi (v0.9.1276, Dynatrace-parite #5): restart
// SAYISI vardı ama SEBEBİ yoktu — OOMKilled'ı operatör yalnız
// kubectl'de görüyordu. KSM (ns,pod,container,reason) etiketli seri
// basar; container ekseni satırda toplanır (worseTermReason).
//
// `== 1` ŞART: kube-state-metrics son sebep DIŞINDAKİ reason
// serilerini de 0 DEĞERLE basar (aynı container için Completed=0,
// OOMKilled=1 gibi). Filtresiz okumak 0'lı bir seriyi "sebep" sanıp
// yanlış rozet bastırır.
func podLastTermQuery(nsFilter, podRe string) string {
	return fmt.Sprintf(
		`max by (namespace, pod, reason) (kube_pod_container_status_last_terminated_reason{%s%s} == 1)`,
		podMatcher(podRe), nsMatcher(nsFilter))
}

// Node rolü (heatmap dot + Nodes tab): kube_node_role → (node,role).
const nodeRoleQuery = `kube_node_role`

// Namespace restart toplamı + failing pod sayısı (Namespaces tab).
func nsRestartsQuery(nsFilter string) string {
	return fmt.Sprintf(
		`sum by (namespace) (kube_pod_container_status_restarts_total{pod!=""%s})`,
		nsMatcher(nsFilter))
}

func nsFailingQuery(nsFilter string) string {
	return fmt.Sprintf(
		`count by (namespace) (kube_pod_status_phase{phase=~"Failed|Unknown"%s} == 1)`,
		nsMatcher(nsFilter))
}

// ── summary enrichment queries (v0.9.30, design handoff B1) ─────
// Hepsi BEST-EFFORT skaler (kube-state-metrics / Alertmanager rule
// serileri yoksa 0 kalır, UI ilgili kartı/bölümü render etmez).

// Kapasite (CPU% / Mem% paydası): kube_node_status_capacity.
const summaryCPUCapacityQuery = `sum(kube_node_status_capacity{resource="cpu"})`
const summaryMemCapacityQuery = `sum(kube_node_status_capacity{resource="memory"})`

// Pod fazı (donut + KPI): kube_pod_status_phase == 1. nsFilter'a
// tabi (pod sayısı semantiğiyle tutarlı).
func summaryPodPhaseQuery(phase, nsFilter string) string {
	return fmt.Sprintf(`count(kube_pod_status_phase{phase="%s"%s} == 1)`,
		escapeLabelValue(phase), nsMatcher(nsFilter))
}

// v0.10.2567 — kart satırı "N node zamanlamaya kapalı · M node
// taint'li". Cordon: spec.unschedulable. Taint'li: rutin control-plane rol
// taint'i (master / control-plane, NoSchedule) dışında en az bir taint'i
// olan node; `unless` tam etiket kümesiyle eşler, yalnız o seriler düşer.
// Ön yüzdeki sınıflandırma (nodeColumns.ts classifyTaints) aynı kural.
const summaryCordonedQuery = `count(kube_node_spec_unschedulable == 1)`
const summaryTaintedQuery = `count(count by (node) (kube_node_spec_taint unless kube_node_spec_taint{key=~"node-role.kubernetes.io/(master|control-plane)",effect="NoSchedule"}))`

// Firing alert sayısı (banner + KPI): ALERTS metriği (cluster-wide).
func summaryAlertCountQuery(severity string) string {
	return fmt.Sprintf(`count(ALERTS{severity="%s",alertstate="firing"})`,
		escapeLabelValue(severity))
}

// ── namespace-rollup queries (v0.8.588, redesign audit §3.3) ────
//
// Rollup AYRI sorgudur, topk(500)'lük pod listesinden client-side
// türetilmez: kesilmiş listeden toplanan namespace toplamı SESSİZCE
// eksik kalırdı. Satır sayısı = namespace sayısı (≤yüzler); topk
// kalkanı yine bedava tekdüzelik olarak durur.

func nsCPUQuery(nsFilter string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (namespace) (rate(container_cpu_usage_seconds_total{container!="",pod!=""%s}[5m])))`,
		podListLimit, nsMatcher(nsFilter))
}

func nsMemQuery(nsFilter string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (namespace) (container_memory_working_set_bytes{container!="",pod!=""%s}))`,
		podListLimit, nsMatcher(nsFilter))
}

// nsPodCountQuery — namespace başına TAM pod sayısı (iç count
// pod'ları teker sayar, dış count namespace'e toplar).
func nsPodCountQuery(nsFilter string) string {
	return fmt.Sprintf(
		`topk(%d, count by (namespace) (count by (namespace, pod) (container_cpu_usage_seconds_total{container!="",pod!=""%s})))`,
		podListLimit, nsMatcher(nsFilter))
}

// ── resource trend queries (v0.9.35, design handoff B2) ─────────
// Overview CPU/Mem area chart'ları. Total = tek seri (cluster
// toplamı); byNode = per-instance (top-N Go'da). node-exporter
// ailesi (lo/idle hariç); metrik yoksa boş → UI grafiği gizler.

func resourceTrendQuery(metric string, byNode bool) string {
	var expr string
	switch metric {
	case "mem":
		expr = `(node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes)`
	default: // cpu
		expr = `rate(node_cpu_seconds_total{mode!="idle"}[5m])`
	}
	if byNode {
		return fmt.Sprintf(`topk(%d, sum by (instance) (%s))`, maxTrendSeries, expr)
	}
	return "sum(" + expr + ")"
}

// nodeInstanceMatcher — tek node'un node-exporter seçicisi: `instance`, verilen
// adlardan biri, portlu ya da portsuz.
func nodeInstanceMatcher(hosts ...string) string {
	alt := make([]string, 0, len(hosts))
	for _, h := range hosts {
		if q := regexp.QuoteMeta(h); h != "" && !slices.Contains(alt, q) {
			alt = append(alt, q)
		}
	}
	re := strings.Join(alt, "|")
	if len(alt) > 1 {
		re = "(" + re + ")"
	}
	return `instance=~"^` + escapeLabelValue(re) + `(:\\d+)?$"`
}

// nodeResourceTrendQuery — v0.10.142 (DETAY SAYFALARI adım 5): TEK node'un
// CPU/Mem trendi, topk YOK (topk(8) cluster-genel "en yoğun" içindi; 9.
// node'un grafiği boş kalıyordu — inceleme). Seçici node-exporter
// `instance` host'u (port'suz; kube_node_info internal_ip ile aynı) ya da
// relabel'lı kurulumlarda node adı: `^<host>(:\d+)?$`.
// Birden çok host = aynı node'un öteki adı (IP ve node adı): hangisiyle
// etiketlendiği kuruluma göre değişir, liste ikisini de tanır.
func nodeResourceTrendQuery(metric string, hosts ...string) string {
	m := nodeInstanceMatcher(hosts...)
	switch metric {
	case "mem":
		return fmt.Sprintf(`sum by (instance) (node_memory_MemTotal_bytes{%s} - node_memory_MemAvailable_bytes{%s})`, m, m)
	default:
		return fmt.Sprintf(`sum by (instance) (rate(node_cpu_seconds_total{mode!="idle",%s}[5m]))`, m)
	}
}

// ── multi-pod trend queries (v0.9.3, trend-upgrade audit §2.3) ──
//
// topk BİLEREK YOK: query_range'te topk her adım için ayrı
// değerlendirilir — adımlar arasında pod seti değişir ve seriler
// kırılır. Bunun yerine sum by (pod) ham döner (maxSeriesParsed
// 1000 + 8MB gövde kalkanları), top-N seçimi Go'da ortalama CPU'ya
// göre TUTARLI tek sette yapılır (cpu ve mem aynı pod setine
// filtrelenir).
func nsPodsCPUTrendQuery(namespace string) string {
	return fmt.Sprintf(
		`sum by (pod) (rate(container_cpu_usage_seconds_total{container!="",pod!="",namespace="%s"}[5m]))`,
		escapeLabelValue(namespace))
}

func nsPodsMemTrendQuery(namespace string) string {
	return fmt.Sprintf(
		`sum by (pod) (container_memory_working_set_bytes{container!="",pod!="",namespace="%s"})`,
		escapeLabelValue(namespace))
}

// ── network queries (v0.9.9, tabbed-detail audit L2) ────────────
//
// İki aile, hepsi BEST-EFFORT (probe operatörde — kod hiçbirinin
// varlığını varsaymaz; seri yoksa alan 0 kalır ve UI hiç göstermez):
//   pod'lar:  container_network_{receive,transmit}_bytes_total
//             (cAdvisor; pod+namespace label'lı, container label'ı
//             taşımaz — pod!="" yeter)
//   node/cluster: node_network_*_bytes_total{device!="lo"}
//             (node-exporter; loopback dışlanır)

func podNetQuery(direction, nsFilter, podRe string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (namespace, pod) (rate(container_network_%s_bytes_total{%s%s}[5m])))`,
		podListLimit, escapeLabelValue(direction), podMatcher(podRe), nsMatcher(nsFilter))
}

func nodeNetQuery(direction string) string {
	return fmt.Sprintf(
		`topk(%d, sum by (instance) (rate(node_network_%s_bytes_total{device!="lo"}[5m])))`,
		podListLimit, escapeLabelValue(direction))
}

// summaryNetQuery — cluster toplamı (kart + throughput grafiği aynı
// node-exporter ailesinden: hostNetwork pod'ları da kapsar).
func summaryNetQuery(direction string) string {
	return fmt.Sprintf(
		`sum(rate(node_network_%s_bytes_total{device!="lo"}[5m]))`,
		escapeLabelValue(direction))
}

// ── deployment-rollup queries (v0.9.22, deployment audit §3) ────
//
// Pod→Deployment eşlemesi kube-state-metrics'in İKİ ailesinden
// Go'da join'lenir (PromQL label_replace cambazlığı yerine —
// NamespacePodsTrend'in Go-tarafı top-N emsali): kube_pod_owner
// pod→ReplicaSet, kube_replicaset_owner ReplicaSet→Deployment.
// İkisi de BEST-EFFORT: aileler yoksa ad-sezgiseli fallback
// (wlkind.FromPod), o da tutmazsa satır "(unassigned)" altında
// toplanır — katman hiç veri bulamazsa UI kademeyi göstermez.

func nsPodOwnerQuery(namespace string) string {
	return fmt.Sprintf(
		`kube_pod_owner{owner_kind=~"ReplicaSet|StatefulSet|DaemonSet|Job",pod!="",namespace="%s"}`,
		escapeLabelValue(namespace))
}

func nsReplicaSetOwnerQuery(namespace string) string {
	return fmt.Sprintf(
		`kube_replicaset_owner{owner_kind="Deployment",namespace="%s"}`,
		escapeLabelValue(namespace))
}

// ── deployment replicas/status (v0.9.39, design handoff §5) ─────────
// kube-state-metrics aileleri; best-effort — aile yoksa satırın
// Status'u boş kalır ve UI '—' basar. max by: HA'lı KSM çiftlerinin
// (iki replika aynı seriyi basar) dublikasyonunu düzler.

func nsDeployDesiredQuery(namespace string) string {
	return fmt.Sprintf(
		`max by (deployment) (kube_deployment_spec_replicas{namespace="%s"})`,
		escapeLabelValue(namespace))
}

func nsDeployReadyQuery(namespace string) string {
	return fmt.Sprintf(
		`max by (deployment) (kube_deployment_status_replicas_ready{namespace="%s"})`,
		escapeLabelValue(namespace))
}

// nsDeployAvailFalseQuery — Available koşulu status="false" değerinde
// 1 olan (yani kubelet'in "kapasite altında" dediği) deployment'lar.
func nsDeployAvailFalseQuery(namespace string) string {
	return fmt.Sprintf(
		`max by (deployment) (kube_deployment_status_condition{condition="Available",status="false",namespace="%s"} == 1)`,
		escapeLabelValue(namespace))
}

// ── deployment-scoped trend queries (v0.9.50, design handoff §8) ────
// Servis → Infrastructure sekmesinin CPU/Mem grafiği. Pod eşleşmesi
// README sözleşmesi: pod adı "<deploy>-" öneklidir (Deployment→RS→Pod
// adlandırması). Deploy adı =~ matcher'ına girdiğinden önce regex
// meta'ları, sonra label kaçışı uygulanır. topk BİLEREK YOK (v0.9.3
// notu: query_range'te topk adım-başına ayrı değerlendirilir, set
// kayması serileri kırar) — top-N seçimi Go'da.

// DeployTrendQuery — v0.10.2060: deployTrendQuery'nin dışa açık adı (anomali
// detay grafiği Pods sekmesinin CPU/Bellek paneliyle AYNI sorguyu çizer). Saf.
func DeployTrendQuery(namespace, deploy, metric string, byPod bool) string {
	return deployTrendQuery(namespace, deploy, metric, byPod)
}

func deployTrendQuery(namespace, deploy, metric string, byPod bool) string {
	sel := fmt.Sprintf(`container!="",namespace="%s",pod=~"%s-.*"`,
		escapeLabelValue(namespace), escapeLabelValue(regexp.QuoteMeta(deploy)))
	var expr string
	switch metric {
	case "mem":
		expr = fmt.Sprintf(`container_memory_working_set_bytes{%s}`, sel)
	// v0.9.546 (operatör: "jvm metrikleri yoksa cpu memory NETWORK
	// grafikleri gözükebilir") — ağ, pod envanterinde zaten anlık
	// kolon olarak vardı (podNetQuery); trend hâli eksikti.
	//
	// container!="" seçicisi ağda KULLANILMAZ: cAdvisor ağ sayaçlarını
	// pod'un altyapı (pause) container'ına yazar, yani container adı
	// boştur — CPU/Mem seçicisiyle aynı kalıbı kullansaydık ağ serisi
	// HİÇ dönmezdi. Bu yüzden seçici burada yeniden kuruluyor.
	case "netin", "netout":
		dir := "receive"
		if metric == "netout" {
			dir = "transmit"
		}
		netSel := fmt.Sprintf(`namespace="%s",pod=~"%s-.*"`,
			escapeLabelValue(namespace), escapeLabelValue(regexp.QuoteMeta(deploy)))
		expr = fmt.Sprintf(`rate(container_network_%s_bytes_total{%s}[5m])`, dir, netSel)
	default: // cpu
		expr = fmt.Sprintf(`rate(container_cpu_usage_seconds_total{%s}[5m])`, sel)
	}
	if byPod {
		return fmt.Sprintf(`sum by (pod) (%s)`, expr)
	}
	return "sum(" + expr + ")"
}

// ── HAProxy router trend (v0.9.534, operatör Grafana probe'u) ───────
// OpenShift router'ı HAProxy'dir ve backend metriklerini route +
// exported_namespace etiketleriyle basar (operatörün OCP HAProxy
// Grafana panosundan birebir doğrulandı, 2026-08-02). Servis sayfası
// namespace-kapsamlı sorar: Coremetry servisin ROUTE'unu bilmez,
// namespace'ini bilir (katalog); pano da aynı kapsamda çalışıyor.
//
// `code` etiketi SINIF-şekillidir ("2xx"/"5xx") — sayısal kod regex'i
// gerekmez. Gecikmede `> 0` operatörün panosundaki hile: trafiksiz
// backend 0 basar, ortalamayı sahte aşağı çeker. Yanıt oranında >0
// YOK — sıfır oran dürüst veridir, seriyi pencere ortasında düşürmek
// grafikte sahte boşluk yaratır. topk bilinçli yok (v0.9.3 adım-kayması
// notu) — top-N seçimi Go'da.
func haproxyTrendQuery(namespace, kind string) string {
	ns := escapeLabelValue(namespace)
	switch kind {
	case "2xx", "5xx":
		return fmt.Sprintf(
			`sum by (route) (rate(haproxy_backend_http_responses_total{code="%s",exported_namespace="%s",route!=""}[5m]))`,
			kind, ns)
	default: // latency
		return fmt.Sprintf(
			`avg by (route) (haproxy_backend_http_average_response_latency_milliseconds{exported_namespace="%s",route!=""} > 0)`,
			ns)
	}
}

// ── JMX/JVM discovery + trend (v0.9.140, auto-discovery v0.9.144) ───────
// Operatör: Thanos'ta servisin jvm_/jboss_ metriklerini AUTO-DISCOVER edip
// Infrastructure sekmesi altında göster. SABİT metrik-adı listesi YOK —
// __name__=~"(jvm|jboss)_.*" keşfi + metrik başına generic trend. SELECTOR
// (operatör 2026-07-21, kesin): kube-prometheus/cAdvisor düzlemi
// (deployTrendQuery ile aynı): container=~".*",namespace="<ns>",
// pod=~"<deploy>-.*". Ham metrik adı DIŞARIDAN gelir → jmxMetricNameRe ile
// doğrulanır (PromQL enjeksiyonuna karşı; yalnız jvm_/jboss_ + [a-z0-9_]).

// v0.10.2517 — wildfly_ öneki de (WildFly'ın yerleşik /metrics'i;
// jboss_ds.go datasource okuyucusu iki yazımı zaten tanıyordu, keşif ve
// trend uçları tanımıyordu). [a-z0-9_] kalkanı aynen.
var jmxMetricNameRe = regexp.MustCompile(`^(jvm|jboss|wildfly)_[a-z0-9_]+$`)

// ValidJMXMetric — ham metrik adının güvenli JMX adı olup olmadığı.
func ValidJMXMetric(m string) bool { return jmxMetricNameRe.MatchString(m) }

// JMXLabelFilter — v0.10.2517: trend sorgusuna tek eşitlik süzgeci
// (runtimesig kaynağının tanımı: area="heap", jvm_memory_type="heap"). Boş
// Key = süzgeç yok. Anahtar noktalıysa Prometheus yazımına çevrilir
// (jvm.memory.type → jvm_memory_type); ValidJMXLabel kalkanından geçer,
// değer escapeLabelValue ile kaçışlanır.
type JMXLabelFilter struct{ Key, Value string }

var jmxLabelRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`)

// PromLabelKey — noktalı OTel öznitelik anahtarının Prometheus etiket yazımı.
func PromLabelKey(k string) string { return strings.ReplaceAll(k, ".", "_") }

// ValidJMXLabel — süzgeç anahtarı güvenli Prometheus etiket adı mı (enjeksiyon kalkanı).
func ValidJMXLabel(k string) bool { return jmxLabelRe.MatchString(k) }

// jmxSelector — servisin JMX serilerinin cAdvisor-düzlem selector'ı.
func jmxSelector(namespace, deploy string) string {
	return fmt.Sprintf(`container=~".*",namespace="%s",pod=~"%s-.*"`,
		escapeLabelValue(namespace), escapeLabelValue(regexp.QuoteMeta(deploy)))
}

// jmxDiscoveryQuery — servisin taşıdığı jvm_/jboss_ metrik ADLARINI say
// (count by (__name__)). Boş dönerse cluster'da servisin JMX'i yok.
func jmxDiscoveryQuery(namespace, deploy string) string {
	return fmt.Sprintf(`count by (__name__) ({__name__=~"(jvm|jboss|wildfly)_.*",%s})`,
		jmxSelector(namespace, deploy))
}

// jmxGrouping — (metric, byPod) → PromQL "sum by (...)" grouping ifadesi ve
// seri adının okunacağı label listesi (v0.9.145/146). jboss_ datasource
// metrikleri HER ZAMAN data_source taşır (operatör: bir projede 5-10+
// datasource); toggle POD boyutunu EKLER:
//
//	jboss + off (By datasource) → by (data_source)       ad = data_source
//	jboss + on  (By pod)        → by (pod, data_source)   ad = "data_source · pod"
//	jvm   + off (Total)         → sum()                   ad = ""
//	jvm   + on  (By pod)        → by (pod)                ad = pod
//
// byClause boş = total (sum). nameLabels boş = tek toplam seri.
func jmxGrouping(metric string, byPod bool) (byClause string, nameLabels []string) {
	if strings.HasPrefix(metric, "jboss_") || strings.HasPrefix(metric, "wildfly_") { // v0.10.2517 — iki yazım
		// WildFly regular datasource'u `data_source`, XA datasource'u
		// `xa_data_source` label'ında taşır (operatör: XA'lar bulunmuyordu,
		// sadece SQL geliyordu). İKİSİNİ birden grupla; ad non-empty olanı
		// (coalesce) alır — böylece regular + XA aynı panelde ayrı seriler.
		if byPod {
			return "pod, data_source, xa_data_source", []string{"data_source", "xa_data_source", "pod"}
		}
		return "data_source, xa_data_source", []string{"data_source", "xa_data_source"}
	}
	if byPod {
		return "pod", []string{"pod"}
	}
	return "", nil
}

// jmxTrendQuery — keşfedilen bir metriğin trendi. Sayaç (_total/_sum)
// rate'lenir, gerisi gauge; grouping jmxGrouping'e göre. podFilter dolu
// ise (Grafana $pod, v0.9.149) selector deploy-prefix yerine o tek pod'a
// daralır — panel seçili pod'un JMX'ini gösterir.
func jmxTrendQuery(namespace, deploy, metric string, byPod bool, podFilter string) string {
	return jmxTrendQueryF(namespace, deploy, metric, byPod, podFilter, JMXLabelFilter{})
}

// jmxTrendQueryF — jmxTrendQuery + tek etiket süzgeci (v0.10.2517). Geçersiz
// anahtar süzgeci DÜŞÜRMEZ, sorguyu boşa çıkarır: çağıran (handler) zaten
// ValidJMXLabel ile 400 döner; burası ikinci kalkan.
func jmxTrendQueryF(namespace, deploy, metric string, byPod bool, podFilter string, lf JMXLabelFilter) string {
	sel := jmxSelector(namespace, deploy)
	if podFilter != "" {
		sel = fmt.Sprintf(`container=~".*",namespace="%s",pod="%s"`,
			escapeLabelValue(namespace), escapeLabelValue(podFilter))
	}
	if lf.Key != "" {
		k := PromLabelKey(lf.Key)
		if !ValidJMXLabel(k) {
			k, lf.Value = "__coremetry_invalid_label__", "x"
		}
		sel += fmt.Sprintf(`,%s="%s"`, k, escapeLabelValue(lf.Value))
	}
	var expr string
	if strings.HasSuffix(metric, "_total") || strings.HasSuffix(metric, "_sum") {
		expr = fmt.Sprintf(`rate(%s{%s}[5m])`, metric, sel)
	} else {
		expr = fmt.Sprintf(`%s{%s}`, metric, sel)
	}
	if byClause, _ := jmxGrouping(metric, byPod); byClause != "" {
		return fmt.Sprintf(`sum by (%s) (%s)`, byClause, expr)
	}
	return "sum(" + expr + ")"
}

// ── sample decoding ─────────────────────────────────────────────

// sampleValue decodes an instant-vector sample pair [ts, "v"] and
// returns the value. Prometheus encodes sample values as STRINGS
// ("NaN" and "+Inf" are legal) — non-finite parses are dropped by
// the ok=false return, mirroring sanitizeFloats' JSON discipline.
func sampleValue(pair []json.RawMessage) (float64, bool) {
	v, _, ok := samplePair(pair)
	return v, ok
}

// samplePair decodes [ts, "v"] into (value, unix-second ts).
func samplePair(pair []json.RawMessage) (float64, int64, bool) {
	if len(pair) != 2 {
		return 0, 0, false
	}
	// Timestamp arrives as a JSON number (possibly fractional).
	var tsf float64
	if err := json.Unmarshal(pair[0], &tsf); err != nil {
		return 0, 0, false
	}
	var vs string
	if err := json.Unmarshal(pair[1], &vs); err != nil {
		return 0, 0, false
	}
	v, err := strconv.ParseFloat(vs, 64)
	if err != nil || v != v || v > 1e308 || v < -1e308 { // NaN / ±Inf guard
		return 0, 0, false
	}
	return v, int64(tsf), true
}

// ── v0.10.135 — pod detay konteyner durumları (DETAY SAYFALARI adım 1) ──
// Tek pod: (namespace,pod) TAM eşleşme, topk gereksiz (bir pod ≤ onlarca
// container). reason serileri `== 1` ŞART — podLastTermQuery gerekçesi:
// KSM sebep dışı reason'ları da 0 değerle basar.
func containerStatusMatcher(ns, pod string) string {
	return fmt.Sprintf(`{namespace="%s",pod="%s"}`, escapeLabelValue(ns), escapeLabelValue(pod))
}

func containerReadyQuery(ns, pod string) string {
	return "kube_pod_container_status_ready" + containerStatusMatcher(ns, pod)
}

func containerRestartsQuery(ns, pod string) string {
	return "kube_pod_container_status_restarts_total" + containerStatusMatcher(ns, pod)
}

func containerWaitingQuery(ns, pod string) string {
	return "kube_pod_container_status_waiting_reason" + containerStatusMatcher(ns, pod) + " == 1"
}

func containerLastTermQuery(ns, pod string) string {
	return "kube_pod_container_status_last_terminated_reason" + containerStatusMatcher(ns, pod) + " == 1"
}

// PodNamesRegex — v0.10.136 (adım 2): entity katmanının pod listesi için
// hedefli pod=~ seçicisi; adlar QuoteMeta ile kaçışlanır, ^(a|b)$ ile
// çevrelenir. Tavan 200 ad (seçici uzunluğu / Thanos URL sınırı); fazlası
// düşer ve truncated=true — çağıran bunu İLAN eder.
const podNamesRegexMax = 200

// podNamesRegexMaxLen — seçici GET URL'sine gömülür (doQuery); ara vekiller /
// OpenShift route'ları ~8 KB'de keser, PromQL'in kalanı + kaçışlar için pay
// bırakılır. İnceleme bulgusu: 200 × 45 karakter ≈ 9 KB tek başına aşıyordu.
const podNamesRegexMaxLen = 4000

func PodNamesRegex(names []string) (re string, truncated bool) {
	q := make([]string, 0, len(names))
	total := 0
	for _, n := range names {
		if n == "" {
			continue
		}
		qn := regexp.QuoteMeta(n)
		if len(q) >= podNamesRegexMax || total+len(qn)+1 > podNamesRegexMaxLen {
			truncated = true
			break
		}
		q = append(q, qn)
		total += len(qn) + 1
	}
	if len(q) == 0 {
		return "", truncated
	}
	return "^(" + strings.Join(q, "|") + ")$", truncated
}
