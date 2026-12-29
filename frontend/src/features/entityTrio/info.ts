// entityTrio/info — ⓘ "Veri kaynakları" paneli: her öğe için gerçek kaynak,
// eşleşme ve sınır (mockup INFO listesi; durumlar bu prototipte ölçülen).
// docs/frontend/entity-trio-prototype-notes.md ile aynı içerik.
import type { Kind } from './model';

export type InfoState = 'real' | 'span' | 'new' | 'empty';
export interface InfoRow { item: [string, string]; src: [string, string]; state: InfoState }
export interface InfoGroup { title: [string, string]; rows: InfoRow[] }

const r = (trItem: string, enItem: string, trSrc: string, enSrc: string, state: InfoState): InfoRow =>
  ({ item: [trItem, enItem], src: [trSrc, enSrc], state });

const SHARED_HEAD: InfoRow[] = [
  r('Sağlık noktası ve Problem şeridi', 'Health dot and Problem strip',
    "GET /api/problems?status=open&service=… — servis öznesi; pod için Problem.pod. Endpoint'e bağlayan alan yok: servisteki açık Problem 'serviste açık Problem var' olarak gösterilir.",
    "GET /api/problems?status=open&service=… — service subject; pod via Problem.pod. No field binds a Problem to an endpoint: the service's open Problem shows as 'open Problem on the service'.", 'real'),
  r('Sahip', 'Owner', 'GET /api/services/{name}/metadata ownerTeam (servis kataloğu). Pod / endpoint servisten devralır.',
    'GET /api/services/{name}/metadata ownerTeam (service catalog). Pod / endpoint inherit from the service.', 'real'),
  r('İz yolu ve kapsam çipleri', 'Breadcrumb and scope chips', "Adreste (scope / trail, lib/urlSchema). Çip, yalnız kaynağı o kırılımı taşıyan bölümlere uygulanır; uygulanamayan yerde görünür not çıkar.",
    'In the URL (scope / trail, lib/urlSchema). A chip is applied only where the source carries that breakdown; elsewhere a visible note says so.', 'real'),
];

export const INFO: Record<Kind, InfoGroup[]> = {
  service: [
    { title: ['Başlık ve şeritler', 'Header and strips'], rows: [
      ...SHARED_HEAD,
      r('Üç ölçü ve İstek · Hata · Süre şeridi', 'Three measures and RED strip',
        "VictoriaMetrics HTTP sunucu histogramı (GET /api/metrics/promql, /red-family ailesi): rate, 5xx payı, 95. yüzdelik + medyan. 'yalnız endpoint' çipi route süzgeci olur. 'yalnız pod' çipinde bu sayfa pod etiketini henüz kullanmıyor → şerit /api/entity-trio/pod (span türevli, ortalama süre); pod sayfası pod etiketli VM serisini okur.",
        "VictoriaMetrics HTTP server histogram (GET /api/metrics/promql, /red-family): rate, 5xx share, p95 + median. 'only endpoint' becomes a route filter. With 'only pod' this page does not use the pod label yet → strip comes from /api/entity-trio/pod (span-derived, average duration); the pod page reads the pod-labelled VM series.", 'real'),
      r('Rollout işaretleri', 'Rollout markers', 'GET /api/annotations?service= (deploy / rollout).', 'GET /api/annotations?service= (deploy / rollout).', 'real'),
    ] },
    { title: ['Genel', 'Overview'], rows: [
      r('Operasyonlar', 'Operations', 'GET /api/services/{name}/operations (operation_summary MV) — span sayımı, örnekleme oranı etkiler.', 'GET /api/services/{name}/operations (operation_summary MV) — span counts, biased by sampling.', 'span'),
      r('Endpoint tablosu', 'Endpoint table', "VM pencere sorguları (method, route): istek, 5xx %, ortalama, 95. yüzdelik; eğilim = p95ByRoute. VM ailesi yoksa GET /api/endpoints (span; eğilim p99).",
        'VM window queries by (method, route): requests, 5xx %, average, p95; trend = p95ByRoute. Without a VM family GET /api/endpoints (span; trend p99).', 'real'),
      r('Pod tablosu: istek, hata, 95. yüzdelik', 'Pod table: requests, errors, p95', "GET /api/services/{name}/pods — yalnız gelen istekler (server / consumer span'leri, ham spans, en yoğun 200 pod; dışındakiler ve okunamayan sayı \"—\"). Bütün span'lerin sayısı (entity_seen_5m, DB çağrıları dahil) satırın yan panelinde. Trace'ler örnekleniyorsa sayılar metrikten düşük çıkar.",
        'GET /api/services/{name}/pods — incoming requests only (server / consumer spans, raw spans, busiest 200 pods; the rest and an unreadable count show "—"). The count of all spans (entity_seen_5m, DB calls included) is in the row\'s side panel. When traces are sampled the numbers are lower than the metrics.', 'span'),
      r('Pod tablosu: durum, bellek', 'Pod table: status, memory', 'Aynı uç, Thanos KSM anlık değerleri; Thanos yoksa durum = son span zamanı, bellek "—".', 'Same endpoint, Thanos KSM instant values; without Thanos status = last span time, memory "—".', 'real'),
      r("Diğer pod'ların medyanına göre", 'vs. sibling median', "Gelen isteklerin ortalama süresi ÷ aynı cluster + namespace'teki diğer pod'ların medyanı (karar 8-A 'aynı workload' ister; workload ilişkisi entity katmanı olmadan çözülmüyor, ad eşlemesi yapılmadı).",
        "Average duration of incoming requests ÷ median of the other pods in the same cluster + namespace (decision 8-A wants 'same workload'; without the entity layer the workload is unresolved and no name matching is done).", 'span'),
    ] },
    { title: ['Öbür sekmeler', 'Other tabs'], rows: [
      r('Trace / Log', 'Traces / Logs', 'GET /api/traces (service + filters k8s.pod.name / http.route) · POST /api/logs/search (service ya da entity=pod:…).', 'GET /api/traces (service + filters k8s.pod.name / http.route) · POST /api/logs/search (service or entity=pod:…).', 'real'),
      r('İlişkiler', 'Relations', 'GET /api/services/{name}/neighbors (topology_edges_5m).', 'GET /api/services/{name}/neighbors (topology_edges_5m).', 'real'),
      r('Değişiklikler', 'Changes', 'GET /api/annotations?service=.', 'GET /api/annotations?service=.', 'real'),
      r('Metrik: klasik Metrics sekmesi', 'Metrics: classic Metrics tab', 'Klasik bileşenler aynen: DetailsPropsStrip, ServiceRuntimeSection, DetailsMetricsSection, ServiceClusterBreakdown, DBQueriesPanel, DetailsEndpointsSection, DeployHistoryPanel, ServiceCosreNotes.', 'Classic components as-is: DetailsPropsStrip, ServiceRuntimeSection, DetailsMetricsSection, ServiceClusterBreakdown, DBQueriesPanel, DetailsEndpointsSection, DeployHistoryPanel, ServiceCosreNotes.', 'real'),
      r('Metrik: Windows sunucusundaki servis', 'Metrics: service on a Windows server', 'GET /api/hosts/stack ve /api/hosts/detail, gösterilen her sunucu için (en çok 5): IIS havuzu / sitesi, CPU, bellek, disk. Ötekiler klasik bileşenler.', 'GET /api/hosts/stack and /api/hosts/detail for every server shown (at most 5): IIS pool / site, CPU, memory, disk. The rest are the classic components.', 'real'),
      r('RED kaynağı', 'RED source', "Klasik Overview: /metric-red (aile parametreli); seri yoksa giriş span'leri (spanMetricBatch). ?src= ile zorlanır.", 'Classic Overview: /metric-red (family param); without series, entry spans (spanMetricBatch). Forced with ?src=.', 'real'),
    ] },
  ],
  endpoint: [
    { title: ['Başlık ve şeritler', 'Header and strips'], rows: [
      ...SHARED_HEAD,
      r('Servis çipi', 'Service chip', 'Kimliğin parçası (karar 7-A): sabit, kaldırılamaz.', 'Part of the identity (decision 7-A): fixed, not removable.', 'real'),
      r('Üç ölçü ve şerit', 'Three measures and strip', "VM HTTP histogramı, route süzgeçli (endpoint sayfasının metrik kipi). 'yalnız pod' çipi bu sayfada şeride uygulanmıyor — görünür not.",
        "VM HTTP histogram with route filter (the endpoint page's metric mode). 'only pod' is not applied to the strip on this page — visible note.", 'real'),
    ] },
    { title: ['Genel', 'Overview'], rows: [
      r('Servis satırı', 'Service row', 'Servisin VM penceresi (servis sayfasıyla aynı sorgu).', "The service's VM window (same query as the service page).", 'real'),
      r("Bu endpoint'i sunan pod'lar", 'Pods serving this endpoint', 'GET /api/endpoints/split?by=k8s.pod.name (ham spans, servis+route+zaman sınırlı, en çok 50 pod) + /api/services/{name}/pods (cluster, durum, bellek). 95. yüzdelik yok (uç p50/p99 verir) → "—".',
        'GET /api/endpoints/split?by=k8s.pod.name (bounded raw spans, top 50 pods) + /api/services/{name}/pods (cluster, status, memory). No p95 (endpoint gives p50/p99) → "—".', 'span'),
      r('Süre dağılımı, yanıt kodları', 'Duration distribution, response codes', 'Klasik HistogramSection + StatusSection (GET /api/endpoints/detail).', 'Classic HistogramSection + StatusSection (GET /api/endpoints/detail).', 'real'),
      r('RED kaynağı', 'RED source', "Klasik kural: RPC girişi span; aile kaynağı 'spans' ise span; metrik boşsa span; ?src= zorlar. Span: /api/endpoints satırı + bucketsToSeries.", "Classic rule: RPC entry → spans; family source 'spans' → spans; empty metric → spans; ?src= forces. Spans: /api/endpoints row + bucketsToSeries.", 'real'),
    ] },
    { title: ['Öbür sekmeler', 'Other tabs'], rows: [
      r('Trace', 'Traces', 'GET /api/traces (service + http.route [+ k8s.pod.name]).', 'GET /api/traces (service + http.route [+ k8s.pod.name]).', 'real'),
      r('Log', 'Logs', "Endpoint'e bağlı log kaynağı yok: servis (+ pod çipi) logları, görünür notla.", 'No endpoint-bound log source: service (+ pod chip) logs with a visible note.', 'empty'),
      r('İlişkiler', 'Relations', 'GET /api/endpoints/callers (örneklenmiş giriş span\'leri).', 'GET /api/endpoints/callers (sampled entry spans).', 'span'),
      r('Zaman dağılımı', 'Time breakdown', 'GET /api/endpoints/downstream (en yavaş trace\'lerden örneklem).', 'GET /api/endpoints/downstream (sample of slowest traces).', 'span'),
      r('Değişiklikler', 'Changes', 'Servisin annotations kaydı.', "The service's annotations.", 'real'),
    ] },
  ],
  pod: [
    { title: ['Başlık ve şeritler', 'Header and strips'], rows: [
      ...SHARED_HEAD,
      r('Cümle', 'Sentence', "GET /api/clusters/pods?pod= (tek pod), GET /api/clusters/pods/memory-trend (sabit son 6 saat), siblings-memory (aynı iş yükü, aynı cluster ve namespace), konteyner durumu, açık Problem. Model yok, bildirim yok.", 'GET /api/clusters/pods?pod= (one pod), GET /api/clusters/pods/memory-trend (fixed last 6 hours), siblings-memory (same workload, same cluster and namespace), container status, open Problems. No model, no notification.', 'real'),
      r('Karolar: bellek, CPU, CPU beklemesi, yeniden başlama, istek', 'Tiles: memory, CPU, CPU waiting, restarts, requests', "Küme metrikleri (Thanos) TEK pod için. Orada yoksa ya da okunamazsa bellek ve CPU uygulamanın kendi ölçümünden (GET /api/hosts/app-usage, host.name = pod), bu yazılarak.", 'Cluster metrics (Thanos) for the ONE pod. When missing or unreadable, memory and CPU come from the application itself (GET /api/hosts/app-usage, host.name = pod), and the page says so.', 'real'),
      r('İstek · Hata · Süre şeridi (karar 6-A)', 'RED strip (decision 6-A)', "Servis/endpoint ile aynı kaynak kuralı (pickRedSrc, Kaynak: Otomatik / Metrik / Span). Metrik: VictoriaMetrics HTTP sunucu histogramı (/red-family ailesi) pod'un tek servisi + pod kimliği eşleyicisi (lib/podIdentity sırası: host_name → k8s_pod_name → service_instance_id; seri döndüren ilk aday; namespace / cluster eşleyicisi yok); rate, 5xx payı, 95. yüzdelik + medyan; endpoint çipi route süzgeci olur. Yedek (hiçbir pod etiketi seri döndürmüyor ya da seri boş): servis Overview'un span grafikleriyle aynı istek (giriş span'leri + k8s.pod.name, 300 nokta, 180 sn hız penceresi; örneklenmiş span'ler, düzeltmesiz). Pod'un tek servisi yoksa ya da endpoint çipi varsa GET /api/entity-trio/pod — entity_seen_5m 5 dk kovaları (dolmamış son kova çizilmez), span/sn, hata payı, ORTALAMA süre; endpoint çipi uygulanamaz.",
        "Same source rule as service/endpoint (pickRedSrc, Source: Auto / Metrics / Spans). Metrics: VictoriaMetrics HTTP server histogram (/red-family) for the pod's single service + pod identity matcher (lib/podIdentity order: host_name → k8s_pod_name → service_instance_id; first candidate with series; no namespace / cluster matcher); rate, 5xx share, p95 + median; the endpoint chip becomes a route filter. Fallback (no pod label returns series, or empty series): the same request as the service Overview span charts (entry spans + k8s.pod.name, 300 points, 180 s rate window; sampled spans, uncorrected). No single service or an endpoint chip: GET /api/entity-trio/pod — entity_seen_5m 5-min buckets (unfinished last bucket not drawn), spans/s, error share, AVERAGE duration; endpoint chip cannot apply.", 'real'),
      r('Kimlik', 'Identity', "Pod kimliği span tarafı cluster değeri / namespace / pod (servisin pod satırından). Entity kaydı (uid, workload, node) Remote Cluster eşlemesi ister.",
        'Pod identity = span-side cluster value / namespace / pod (from the service pod row). The entity record (uid, workload, node) needs a Remote Cluster mapping.', 'real'),
    ] },
    { title: ['Genel', 'Overview'], rows: [
      r('Servis satırları', 'Service rows', '/api/entity-trio/pod servis listesi (entity_seen_5m) + her servis için /api/services/{name}/pods satırı (95. yüzdelik, kardeş oranı).', '/api/entity-trio/pod service list (entity_seen_5m) + /api/services/{name}/pods row per service (p95, sibling ratio).', 'span'),
      r('Pod × servis × endpoint', 'Pod × service × endpoint', 'Hazır özet yok: açılan satırdaki endpoint tablosu servis geneli sayıları gösterir, görünür notla.', 'No ready summary: the expanded endpoint table shows service-wide numbers with a visible note.', 'empty'),
      r('Uygulamanın ölçtüğü CPU / bellek', 'CPU / memory measured by the application', "GET /api/hosts/app-usage: sürecin son 1 saatteki son ölçümü; JVM'de heap + heap dışı.", 'GET /api/hosts/app-usage: latest process measurement within the last hour; for a JVM heap + non-heap.', 'real'),
      r('Konteynerler', 'Containers', 'Klasik PodContainersTable — GET /api/entity/containers (varlık kaydı: span cluster değeri → Remote Cluster); bellek, CPU, CPU beklemesi pods/resources ve pods/throttle son değeri.', 'Classic PodContainersTable — GET /api/entity/containers (entity record via span cluster value → Remote Cluster); memory, CPU, CPU waiting = last value of pods/resources and pods/throttle.', 'real'),
    ] },
    { title: ['Trace, Log, Metrik', 'Traces, Logs, Metrics'], rows: [
      r('Trace listesi', 'Trace list', 'GET /api/traces filters k8s.pod.name = pod (+ http.route çip varsa), span cluster değeri.', 'GET /api/traces filters k8s.pod.name = pod (+ http.route if chipped), span cluster value.', 'real'),
      r('Log satırları', 'Log lines', 'POST /api/logs/search entity=pod:<span cluster>/<ns>/<pod> (alan süzgeci), en çok 100 satır; seviye sunucuda.', 'POST /api/logs/search entity=pod:<span cluster>/<ns>/<pod> (field filter), max 100 lines; level server-side.', 'real'),
      r('Container seçici', 'Container selector', 'Gelen satırların k8s.container.name kaynağı üzerinde istemci süzgeci (sunucuda süzgeç yok).', 'Client filter on k8s.container.name of fetched lines (no server filter).', 'real'),
      r('Canlı takip, restart öncesi', 'Live tail, before restart', 'Çizilmedi — restart anları için kaynak yok.', 'Not drawn — no source for restart moments.', 'empty'),
      r('CPU ve bellek panelleri', 'CPU and memory panels', 'ThanosTrendPanel (Thanos range sorguları); nokta yoksa ya da okunamazsa GET /api/hosts/detail (uygulamanın kendi ölçümü).', 'ThanosTrendPanel (Thanos range queries); without points, or when unreadable, GET /api/hosts/detail (the application\'s own measurement).', 'real'),
      r('Container kırılımı, request / limit çizgileri', 'Container breakdown, request / limit lines', 'GET /api/clusters/pods/resources (Thanos: cAdvisor CPU + kube-state-metrics istek / limit, penceredeki son değer).', 'GET /api/clusters/pods/resources (Thanos: cAdvisor CPU + kube-state-metrics requests / limits, last value in the window).', 'real'),
      r('CPU kısıtlaması', 'CPU throttling', 'GET /api/clusters/pods/throttle (cAdvisor CFS sayaçları; oran pod_cpu_throttle dedektörüyle aynı).', 'GET /api/clusters/pods/throttle (cAdvisor CFS counters; same ratio as the pod_cpu_throttle detector).', 'real'),
      r('Ağ, öteki pod\'ların bellek çizgisi', 'Network, memory line of the other pods', 'GET /api/clusters/pods/network (cAdvisor, gelen / giden bayt/sn) ve GET /api/clusters/pods/siblings-memory (ortalama).', 'GET /api/clusters/pods/network (cAdvisor, in / out bytes/s) and GET /api/clusters/pods/siblings-memory (average).', 'real'),
      r('JVM heap / GC', 'JVM heap / GC', 'Mevcut PodRuntimeSection (/runtime-signals + metricQuery host.name = pod).', 'Existing PodRuntimeSection (/runtime-signals + metricQuery host.name = pod).', 'real'),
      r('Restart / OOMKill işaretleri', 'Restart / OOMKill markers', 'GET /api/clusters/pods/detail?restarts=1 (Thanos KSM kova anları) + rollout annotations.', 'GET /api/clusters/pods/detail?restarts=1 (Thanos KSM bucket moments) + rollout annotations.', 'real'),
      r('JMX, PromQL, kimlik zinciri, meta, etiketler, ömürler, workload kardeşleri', 'JMX, PromQL, identity chain, meta, labels, lifetimes, workload siblings', 'Klasik Pod bileşenleri aynen (PodJmxInline, PromQLList, PodIdentityLine, PodMetaRow, PodLabelsTable, PodLifetimesTable, PodSiblingsTable).', 'Classic Pod components as-is (PodJmxInline, PromQLList, PodIdentityLine, PodMetaRow, PodLabelsTable, PodLifetimesTable, PodSiblingsTable).', 'real'),
    ] },
    { title: ['İlişkiler, Olaylar', 'Relations, Events'], rows: [
      r("Kardeş pod'lar", 'Sibling pods', "Pod'un servis(ler)inin /api/services/{name}/pods satırları, aynı cluster + namespace.", "Rows of the pod's service(s) from /api/services/{name}/pods, same cluster + namespace.", 'span'),
      r('Olaylar', 'Events', 'Türetilmiş: ilk / son span (entity_seen_5m) + servis annotation\'ları. Bekleme / sonlanma / faz geçmişi kaynağı yok.', 'Derived: first / last span (entity_seen_5m) + service annotations. No waiting / termination / phase history source.', 'span'),
      r('Değişiklikler', 'Changes', "Pod'un servislerinin annotations kaydı.", "Annotations of the pod's services.", 'real'),
    ] },
  ],
};
