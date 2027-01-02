export interface Service {
  name: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  // 2026-12-18 (operatör: Services'e P50) — span medyanı; metrik-yalnız
  // satırda ve eski önbellek yanıtında yok (hücre "—").
  p50DurationMs?: number;
  p99DurationMs: number;
  apdex: number;            // 0..1 user-satisfaction score
  apdexThresholdMs: number; // T (default 200)
  // Auto-scored health badge (v0.5.274). Computed at READ time
  // on the backend from errorRate + open-problem counts;
  // missing on rows where the problem-count lookup failed
  // (renderer treats missing as no badge).
  health?: 'green' | 'yellow' | 'red';
  healthReason?: string;
  openProblems?: number;
  // 2026-12-18 — açık Problem'lerin en yüksek önceliği (openProblems ile aynı
  // anlık görüntüden); açık Problem yoksa alan yok.
  worstPriority?: 'P1' | 'P2' | 'P3';
  // v0.9.1111 (Faz 5) — ?compare=prior açıkken bir önceki eş-uzunluk
  // pencerenin değerleri; kıyas kapalıyken backend alanları hiç yazmaz.
  priorSpanCount?: number;
  priorErrorRate?: number;
  priorAvgMs?: number;
  priorP99Ms?: number;
  // v0.9.1317 (entity-model A2) — service_seen MV'sinden yaşam döngüsü
  // çifti, ikisi de unix ns.
  //
  // lastSeen: MV servisi tanıyorsa hep gelir.
  //
  // firstSeen: YALNIZ gerçek bir doğum gözlemi olduğunda gelir. Bir MV
  // yalnız ileri doldurur, dolayısıyla onu ekleyen sürümde her servisin
  // en eski verisi aslında "bunu ne zaman deploy ettik" demektir; backend
  // o durumda alanı HİÇ yazmaz. Yani "bilinmiyor" burada `undefined`
  // olarak temsil edilir — uydurma bir tarih alıp gösterme ihtimali
  // tipte yok.
  lastSeen?: number;
  firstSeen?: number;
  // v0.10.1140 — yalnız ?namespace= açıkken ve servis pencerede >1
  // namespace'te koşuyorsa gelir; satırın metrikleri tüm namespace'lerin
  // toplamıdır (service_summary_5m'de namespace boyutu yok).
  namespaceCount?: number;
  // v0.10.2451 — penceredeki span'lerde yok, yalnız VictoriaMetrics RED'i var
  // (tail sampling / trace'lenmiyor). Yalnız /api/services-metric-rank sıralı
  // yolunda; span alanları 0 — hücreler metrik değerini /services-red-metric'ten alır.
  metricOnly?: boolean;
  // 2026-12-25 — yalnız sunucu metriği gönderen servis (ajanlı sunucunun kendi
  // adı): ne span ne istek metriği var. metricOnly da true gelir.
  serverOnly?: boolean;
}

// GET /api/services/{name}/servers — bu adı kendi servis adı olarak kullanan
// ajanlı sunucular. total > hosts.length = liste kesik.
export interface ServiceServers {
  service: string;
  hosts: string[];
  total: number;
  /** Depo cevabı kesti: total alt sınır. */
  more?: boolean;
}

// OTel-native service graph (v0.8.10 — topology rebuild). One compact
// {nodes,edges} payload from /api/servicegraph, built server-side off the
// topology_edges_5m MV (no raw-span scan). Node kind is decoded from the MV's
// structured node_kind (db.system/messaging.system origin) — the client never
// does the old "db:h2" prefix-strip. Consumed by the canonical ServiceGraph.
export type GraphNodeKind = 'service' | 'database' | 'queue' | 'external' | 'internal';
export interface GraphNode {
  id: string;          // canonical id (raw MV name, e.g. "payments" / "db:h2")
  name: string;        // display name, prefix-decoded
  kind: GraphNodeKind;
  system?: string;     // db.system / messaging.system
  dbName?: string;     // db.name (schema/instance) — database nodes only
  env?: string;
  calls: number;
  errors: number;
  errorRate: number;   // (errors/calls)*100 — health color
  rate: number;        // calls per minute over the window — node-size encoding
  // v0.9.367 — 'outbound' = giriş-servis fallback'i: enstrümante çağıranı
  // yok, sayılar bağımlılıklarının döndürdükleri. UI etiketi ayırır.
  callsBasis?: 'inbound' | 'outbound';
  // v0.9.1026 — kuyruk düğümünün messaging cluster'ı (yalnız kind==='queue').
  // /messaging çekmecesinin kimliği (system, cluster, destination) üçlüsü;
  // bu alan gelmeden GERÇEK derin link kurulamıyordu.
  //
  // undefined/boş MEŞRU bir hâl (kolonun inmediği kurulum, v0.9.1025
  // öncesi kovalar, kuyruk olmayan düğüm) ve '(default)' diye
  // TAMAMLANMAMALI: çok-cluster kurulumda uydurma bir cluster çekmeceyi
  // sessizce BOŞ açar (v0.9.973). O hâlde katalog köprüsü kullanılır.
  cluster?: string;
  // v0.10.2240 (Entity S5) — düğümün entity kimliği (ek alan; `id` aynen):
  // svc:<ad> | db:… | queue:… | ext:… ; diğer düğümlerde yok.
  entityId?: string;
}
export interface GraphEdge {
  source: string;
  target: string;
  calls: number;
  errors: number;
  errorRate: number;
  rate: number;        // calls per minute over the window
  avgMs: number;
  p99Ms: number;
  protocol?: string;   // http | grpc | db | kafka — SpanKind proxy
  // v0.9.1112 (Faz 5) — ?compare=prior açıkken önceki pencerenin p99'u.
  priorP99Ms?: number;
  // v0.10.1344 — kenar `ext:<host>` kenarlarının gerçek servise katlanmasıyla
  // oluştuysa o host'lar ("ext:" öneksiz, sıralı, ≤8). Hover: "via <host>".
  viaHosts?: string[];
}
export interface ServiceGraphResponse {
  nodes: GraphNode[];
  edges: GraphEdge[];
  scope: string;       // 'global' | 'neighborhood'
  focus?: string;
  // v0.8.295 (global render budget): shownNodes < totalNodes ⇒ the server
  // trimmed the global graph to the topN heaviest — "showing X of Y".
  totalNodes?: number;
  shownNodes?: number;
}

// One row of the system status grid on /status. Mirrors the
// componentStatus / systemStatus types in internal/api.
// ── Incident management ──────────────────────────────────────────────────────

export type IncidentStatus = 'open' | 'acknowledged' | 'resolved';

export interface Incident {
  id: string;
  title: string;
  severity: 'info' | 'warning' | 'critical';
  status: IncidentStatus;
  service?: string;
  summary?: string;
  assignee?: string;
  postmortem?: string;
  startedAt: number;
  ackAt?: number;
  resolvedAt?: number;
  updatedAt: number;
  // k8s/openshift clusters the service was active in around
  // the incident — enriched at read time on the server.
  clusters?: string[];
  // v0.10.698 — bağlı problemlerin hipotezlerinden en yüksek güvenli
  // TopSuspect (server, okuma-anı). Yok = "—" (uydurma yok).
  rootCause?: RootCauseSummary;
  // v0.10.796 — ilan edilen şiddetten P1/P2/P3 (server, Inbox ile aynı
  // merdiven; acknowledged bir basamak düşer) + gerekçe. Eski sunucu
  // göndermezse rozet çizilmez.
  priority?: 'P1' | 'P2' | 'P3';
  priorityReason?: string;
  // v0.10.797 — yalnız liste ucu: bağlı problem toplamı / çözülmemişi
  // (server, LEFT JOIN — yaşı geçmiş problem sayılmaz). Yok = "—".
  problemCount?: number;
  unresolvedProblems?: number;
}

// ── Runtime settings ─────────────────────────────────────────────────────────

// Data-retention override per signal, expressed as "<n>h" or "<n>d".
// Empty / unset field = preserve the existing value (config default
// or prior override). Server validates the format on PUT.
export interface RetentionSpec {
  spans?: string;
  logs?: string;
  metrics?: string;
  profiles?: string;
  /** Sunucu ajanlarının logları (server_logs tablosu); kayıt yoksa 3 gün. */
  serverLogs?: string;
  /** Kubernetes olayları (k8s_events tablosu); kayıt yoksa 14 gün. */
  k8sEvents?: string;
}

// ServerLogsStatus — /api/settings/server-logs. Go: api.serverLogsSettingsResponse.
// `pod` sayaçları yalnız cevap veren podundur.
export interface ServerLogsStatus {
  settings: { enabled: boolean; enabledSince?: string; updatedBy?: string; updatedAt?: string };
  /** failed: süre okunamadı, `value` kayıtlı değer DEĞİL. */
  retention: { value: string; isDefault: boolean; defaultDays: number; failed?: boolean };
  /** checked=false: okunamadı, "tablo yok" DEĞİL. */
  table: { ready: boolean; replicas: number; withTable: number; checked: boolean };
  logsBackend: string;
  pod: {
    host: string; ingestRole: boolean; routing: boolean;
    queued: number; capacity: number; accepted: number; queueFull: number; writeFailed: number;
    tooOld: number; future: number; fallback: number;
    topHosts: { host: string; records: number }[]; hostOverflow: number;
  };
}

/** Cluster'ın okuma durumu (Go: k8sevents.State*); '' = bu cluster'dan artık okunmuyor. */
export type K8sEventsClusterState = 'listening' | 'no_permission' | 'unreachable' | 'api_error' | 'store' | 'waiting' | 'disabled' | '';
/** Okuma hatasının kodu; metni katalogda (`ui.m.k8sErr.*`). Sunucunun Türkçe cümlesi yalnız yedek. */
export type KubeErrorCode = 'disabled' | 'off' | 'table' | 'store' | 'waiting' | 'api_error' | 'unreachable' | 'no_permission'
  | 'token_expired' | 'unknown_ca' | 'redirect' | 'token_ref' | 'no_address'
  | 'cert_host' | 'cert_expired' | 'not_tls' | 'dns' | 'timeout' | 'refused' | 'bad_token' | 'bad_ca';

// K8sEventsStatus — /api/settings/k8s-events. Go: api.k8sEventsSettingsResponse.
// `reader` ve cluster durumları lider işçiden gelir; satır sayıları tablodan, son 24 saat.
export interface K8sEventsStatus {
  settings: { enabled: boolean; updatedBy?: string; updatedAt?: string };
  /** checked=false: süre okunamadı, `value` gerçek değer DEĞİL. */
  retention: { value: string; isDefault: boolean; defaultDays: number; checked?: boolean };
  /** checked=false: okunamadı, "tablo yok" DEĞİL. */
  table: { ready: boolean; replicas: number; withTable: number; checked: boolean };
  /** known=false: okuyan işçiden hiç durum gelmedi; stale: bir süredir gelmiyor. */
  reader: {
    known: boolean; stale: boolean; updatedAt?: string; host?: string;
    queued: number; capacity: number; lost: number; writeFailing: boolean;
  };
  clusters: {
    id: string; name: string; state: K8sEventsClusterState; error?: string; errorCode?: KubeErrorCode; status?: number;
    lastContact?: string; since?: string;
    received: number; flooded: number; outOfRange: number;
    rows: number; warnings: number; lastAt?: string;
  }[];
  /** false: son 24 saat okunamadı, "olay yok" DEĞİL. */
  statsChecked: boolean;
  perMinute: number;
}

// RepeatedSpanRow — one row of the "N+1 / fan-out finder" view.
// Each row is a (trace, group-by-values) pair where the same
// span shape occurred Count times within the same trace.
// Surfaces "I called the same SQL 50× in one request" or
// "ServiceA → ServiceB happened 30× in one trace" patterns.
export interface RepeatedSpanRow {
  traceId: string;
  service: string;
  rootName: string;
  groupValues: string[];
  count: number;
  totalDurationMs: number;
  startedAt: number;
}

// DBInstance — one row of /databases (Dynatrace "Technologies →
// Databases" equivalent). Distinct (db_system, instance) seen in
// span traffic over the window, with RED-metrics + the top-5
// callers. The system + instance discriminate the actual physical
// DB while the callers list answers "which services depend on
// this DB" without leaving the page.
export interface DBInstance {
  system: string;
  instance: string;
  // v0.5.315 — db.name split. One host can serve many DBs;
  // row identity is (system, instance, dbName). 'default'
  // means the OTel SDK didn't emit db.name on this span.
  dbName?: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  // v0.9.262 — same TDigest state as p99, indices 1 and 2. Optional: a warm
  // cached payload from a pre-v0.9.262 backend lacks them mid-rolling-deploy,
  // and receiver-discovered rows (source='receiver') have no quantiles at all.
  p50DurationMs?: number;
  p95DurationMs?: number;
  p99DurationMs: number;
  // v0.9.433 — ?compare=prior ikiz-pencere sayaçları; yalnız prior
  // ikizi eşleşen satırlarda gelir (omitempty sözleşmesi).
  priorSpanCount?: number;
  priorErrorCount?: number;
  priorAvgMs?: number;
  priorP50Ms?: number;
  priorP99Ms?: number;
  callers: string[];
  // Source: empty / 'spans' = derived from application traffic
  // (the default). 'receiver' = discovered via an OpenTelemetry
  // database receiver (e.g. oracledb) with no application spans
  // yet — RED stats are zero, drill-down opens the receiver
  // panel directly.
  source?: 'spans' | 'receiver';
}

// DBTrendPoint — one 5-minute bucket of a database's RED trend,
// aligned to the db_summary_5m time_bucket grid. t is unix ns at
// the bucket start. rps is spans/sec (span_count / 300), errorRate
// is 0..100, p99Ms is the merged p99 in milliseconds.
export interface DBTrendPoint {
  t: number;          // unix ns — bucket start
  rps: number;        // call rate: span_count / 300
  errorRate: number;  // 0..100
  p99Ms: number;      // p99 duration, ms
}

// DBDetailTrend — v0.10.1095 — /database detay grafiklerinin yükü
// (chstore.DBDetailTrend, GET /api/databases/detail/trend). Pencere ≤ 3 sa
// ve db_summary_1m kapsıyorsa bucketSec=60 (source 'db_summary_1m'), aksi
// 300 (db_summary_5m). v0.10.2672 — pencere ≤ 3 sa, başı son 24 sa içinde
// ve db_summary_10s kapsıyorsa bucketSec=10 (source 'db_summary_10s'). points'te rps = kova çağrısı / bucketSec.
// 2026-12-18 — nokta Avg ve P50'yi de taşır (aynı okuma; süre grafiği
// Avg · P50 · P99). Çağrısız kova yükte YOK; ızgarayı istemci kurar
// (pages/databases/trendGrid.ts).
export interface DBDetailTrendPoint extends DBTrendPoint {
  avgMs?: number;
  p50Ms?: number;
}
export interface DBDetailTrend {
  bucketSec: number;
  source: 'db_summary_10s' | 'db_summary_1m' | 'db_summary_5m';
  points: DBDetailTrendPoint[];
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
}

// SecondTrend — ≤ 10 dk pencerenin 1 saniyelik çağrı / hata sayısı
// (/api/trend/seconds). points boşsa reason dolu; çağrısız saniye yoktur.
export interface SecondTrend {
  fromSec: number;
  toSec: number;
  settledToSec: number;
  points: { s: number; c: number; e: number }[];
  reason?: 'window' | 'sparse' | 'heavy';
}

// DBTrend — per-row sparkline (#1) + latest-bucket health snapshot
// (#6) for the /databases + /messaging overview grid. Keyed
// identically to DBInstance / the DepRow join key:
// (dbSystem, instance, dbName, cluster). cluster is empty for
// DB rows (no cluster dimension); it rides the shape so the same
// type can serve the messaging grid join. The component joins
// trends → rows by matching (system, instance, dbName).
//
// points is ascending-time (one entry per 5-minute bucket the
// window covers). The cur* fields are the latest non-empty
// bucket's snapshot — the per-row gauge source.
export interface DBTrend {
  dbSystem: string;
  instance: string;
  dbName: string;
  cluster: string;
  points: DBTrendPoint[];
  // v0.9.820 — cur* artık son TAM kovadan. Eskiden son kovaydı ve canlı
  // bir pencerede o kova DOLUYOR: rozet her yenilemede "trafik durdu /
  // gecikme düzeldi" diye parlıyor, operatör kendi kendine düzelen bir
  // sistem görüyordu.
  curRps: number;
  curErrorRate: number;  // 0..100
  curP99Ms: number;
  /** Pencerede tek bir TAM kova bile yoktu — rozet dolmakta olandan. */
  curFromPartial?: boolean;
  /** v0.10.2450 — kova genişliği (sn); messaging 60 | 300; /databases liste
   *  trendi 2026-12-18'den beri pencereden türer (300 … 86400). Yok → 300. */
  bucketSec?: number;
  /** 2026-12-18 (tur 2 inceleme) — cur* kovası bucketSec'ten farklıysa (liste
   *  trendi uzun pencerede; çip yine son TAM 5 dk kovadan) 300. Yok → bucketSec. */
  curBucketSec?: number;
}

/** 2026-12-18 (Databases tur 2) — /api/databases/trends zarfı: seriler, kova
 *  adımı ve satır tavanı bayrağı (capped iken bazı satırların trendi yok). */
export interface DBTrendsResult {
  trends: DBTrend[] | null;
  bucketSec: number;
  capped: boolean;
}

/** useDepTrends'in iki kind için ortak yükü. */
export interface DepTrends {
  list: DBTrend[] | null;
  capped: boolean;
}

// DBCallerBreakdown — one row of the per-(service, pod)
// breakdown shown in the DB / messaging detail drawer. Pod is
// the resource.host.name on the calling span — k8s pod name on
// Kubernetes, VM hostname elsewhere.
export interface DBCallerBreakdown {
  service: string;
  pod: string;
  /** v0.10.2693 — pod'un kimliği (yalnız /database); yok = bilinmiyor / belirsiz → bağlantısız ad. */
  cluster?: string;
  namespace?: string;
  // Role is set only for messaging breakdowns (span.kind:
  // producer / consumer / client / server / internal). Empty
  // string for DB rows since DB spans are always CLIENT.
  role?: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  // v0.9.273 — p50 completes the grid; it was missed when p95 landed, so the
  // drawer showed three percentiles in its aggregate strip and two per row.
  p50DurationMs?: number;
  // v0.9.263 — p95 off the same merge. Optional: BOTH producer queries
  // (databases + messaging callers) project it, but a warm cached
  // payload from an older backend will not.
  p95DurationMs?: number;
  p99DurationMs: number;
}

// DBOpStat — one top-operations row. For DBs the Statement is
// the first 80 chars of db_statement (so unparameterised SQL
// collapses). For messaging it's the span name (publish /
// consume / process).
export interface DBOpStat {
  statement: string;
  count: number;
  avgDurationMs: number;
  // v0.10.553 — yalnız messaging: messaging.operation.type → .name →
  // .operation coalesce'u (publish / receive / process …); SDK yaymadıysa yok.
  operation?: string;
}

// ServiceClusterStat — one row of the per-cluster RED
// breakdown on the Service detail page. Surfaced only when a
// service's traffic spans more than one cluster.
export interface ServiceClusterStat {
  cluster: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  p99DurationMs: number;
  /** v0.10.883 — yalnız MV yolunda (service_env_summary_5m). */
  p50DurationMs?: number;
  p95DurationMs?: number;
  /** çağrı sayısı kova serisi (5 dk katı adım, ≤288 nokta). */
  series?: number[];
}

/** v0.10.887 (paritesi #4 dilim 1) — anomaly.HeapBand: pod başına heap-after-GC
 *  (% limit) adaptif bant; status no_baseline → bant yok (lower/upper 0, çizilmez). */
export type HeapBandStatus = 'no_baseline' | 'ok' | 'deviating' | 'critical';
export interface HeapBand {
  status: HeapBandStatus; current: number; median: number; mad: number;
  lower: number; upper: number; z: number; n: number; dwell: number; need?: number;
}
/** lastTs = verisi olan son tam kovanın başı (unix s) — bayatlık rozeti buradan. */
export interface HeapBaselinePod { pod: string; band: HeapBand; series: { t: number; v: number }[]; lastTs: number }
/** api.HeapBaselineResponse — pods boş = kart yok (metrik akmıyor / JVM pod yok);
 *  capped = kaynak satır tavanı (bazı pod'lar eksik olabilir). */
export interface HeapBaselineResponse {
  source: string; metric: string; historyHours: number; bucketSec: number; needBuckets: number;
  from: number; to: number; pods: HeapBaselinePod[]; truncated: number; capped: boolean; worst?: string; reason?: string;
  /** v0.10.891 — dedektörün kipi ve (varsa) gölge/canlı hükmü (Redis, 15 dk). */
  mode?: 'off' | 'shadow' | 'on';
  verdict?: HeapVerdict;
}
/** anomaly.HeapVerdict — dedektör fazının servis hükmü (kart rozeti). */
export interface HeapVerdict {
  service: string; status: HeapBandStatus; pod?: string; z: number; current: number; median: number;
  mode: string; source: string; at: number; wouldOpen: boolean; wouldP1: boolean; livePods: number;
}

// DBDetail / MessagingDetail — full payloads for the drawer
// behind a /databases or /messaging row click.
/** v0.10.19 — bkz. DBDetail.physicalAddrs. */
export interface PhysicalAddrs {
  probed: boolean;
  addrs?: string[];
  capped?: boolean;
}

/** v0.10.1020 — veritabanı hata kırılımı (Go chstore.DBErrorGroup / DBErrors).
 *  kind: imzanın nereden geldiği — code = Oracle hata kodu (ORA-/PLS-/TNS-),
 *  type = exception tipi, message = hata mesajının başı, none = mesajsız hata. */
export type DBErrorKind = 'code' | 'type' | 'message' | 'none';
export interface DBErrorGroup {
  signature: string;
  kind: DBErrorKind;
  count: number;
  services: number;
  topService: string;
  sample: string;
  /** unix ns */
  lastSeen: number;
  sampleTraceId: string;
}
export interface DBErrors {
  system: string;
  instance: string;
  dbName?: string;
  total: number;
  groups: DBErrorGroup[];
  truncated: boolean;
  callersCapped: boolean;
}

/** v0.10.1027 — /databases listesinde satır başına açık problem işareti
 *  (Go api.dbProblemCount / dbProblemForms / dbProblemsResponse,
 *  GET /api/databases/problems). subjects anahtarı problem öznesi (DBSubjectID
 *  biçimi db:<system>@<X>); X'in instance mı (kapasite) db.name mi (yavaş ifade,
 *  hedefli kural) olduğu kuraldan türer ve özet o BİÇİMİN altında gelir. Satırla
 *  eşleştirme pages/databases/databaseProblems.ts rowProblemSummary. Önem
 *  (saklanan kolon), öncelik DEĞİL. truncated: sunucu taraması tavana dayandı. */
export type DBProblemSeverity = 'critical' | 'warning' | 'info';
export interface DBProblemCount {
  open: number;
  topSeverity: DBProblemSeverity;
}
export interface DBProblemForms {
  instance?: DBProblemCount;
  dbName?: DBProblemCount;
}
export interface DBProblemsResponse {
  subjects: Record<string, DBProblemForms>;
  truncated: boolean;
}

export interface DBDetail {
  /** Okunamayan bölümler: callers | prior. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  system: string;
  instance: string;
  // v0.9.821 — kimlik üçlü (system, instance, dbName); boş/yok = "bu
  // instance'ın tüm veritabanları". Go tarafı omitempty — v0.10.1025'te
  // tipe eklendi (payload'da v0.9.821'den beri vardı).
  dbName?: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  // v0.9.263 — same merge as p99, indices 1 and 2. Optional for the
  // same rolling-deploy reason as MessagingDetail below.
  p50DurationMs?: number;
  p95DurationMs?: number;
  p99DurationMs: number;
  callers: DBCallerBreakdown[];
  // 2026-12-18 (D3) — db detayında HER ZAMAN [] (ham tarama kaldırıldı);
  // alan telde kalır, eski yük / rolling deploy için.
  topOps: DBOpStat[];
  /**
   * v0.10.19 (F0.8) — bu kimlik KAÇ FİZİKSEL ADRESİ kapsıyor.
   *
   * `instance` aslında peer_service; MV aynı peer.service'i paylaşan
   * farklı server.address değerlerini TEK satıra çöküyor. Çökme kasıtlı
   * (topolojide çekirdek DB tek düğüm), ama sayfa bunu söylemiyordu.
   *
   * probed=false → ölçüm YAPILMADI; hiçbir şey ilan etme. Boş sonucu
   * "tek adres" diye okumak tekilliği yanlış yere iddia etmek olur.
   */
  physicalAddrs?: PhysicalAddrs;
  /**
   * v0.10.1025 (Databases dilim 3) — ÖNCEKİ EŞİT PENCERE. Sunucu aynı
   * agregeyi chstore.PriorWindow üzerinde her istekte bir kez daha okur.
   * Go'da omitempty YOK (sıfır bir ölçüm: "önce 0 hata"); ayrımı hasPrior
   * taşır — true yalnız prior okuması başarılı VE çağrılıyken. false ya da
   * yok (rolling deploy'da eski yük) iken prior* alanları OKUNMAZ.
   * Opsiyonel tipler yalnız o deploy penceresi için.
   */
  hasPrior?: boolean;
  /** Sayaçlar (çağrı, hata) priorScale ile ÖLÇEKLİ gelir — canlı
   *  pencerenin son kovası henüz doluyor (v0.10.1025 R1). */
  priorSpanCount?: number;
  priorErrorCount?: number;
  /** Prior sayaçlarına uygulanan kapsama oranı (0, 1]; 1 = ölçek yok. */
  priorScale?: number;
  /** 0..100, errorRate ile aynı birim — karo farkı YÜZDE PUAN gösterir. */
  priorErrorRate?: number;
  priorAvgDurationMs?: number;
  priorP50DurationMs?: number;
  priorP95DurationMs?: number;
  priorP99DurationMs?: number;
}

// DBWaitLock (v0.8.391) v0.9.852'de SİLİNDİ — /api/databases/waitlock
// ucu, chstore okuyucusu ve WaitLockStrip bileşeniyle birlikte. Operatör:
// "wait lock'ı kaldırabilirsin — db metriklerini almıyorum". Geri dönüş
// git geçmişinden.

// MsgOperationStat — messaging_summary_5m'in OPERATION boyutundan tek
// satır (v0.10.563). `operation` MV'de saklanan ham değer değil, OKUMA
// ANINDA coalesce edilmiş tür: messaging.operation.type →
// messaging.operation.name → messaging.operation (publish / receive /
// process / settle / create …).
//
// '' (boş dize) MEŞRU BİR DEĞER ve "0 çağrı" DEMEK DEĞİL: SDK hiçbir
// operation niteliği yaymamış demek. UI bunu "(yaymıyor)" diye yazar —
// boş hücre, eksik ölçümü sıfır gibi okutur.
export interface MsgOperationStat {
  operation: string;
  spanCount: number;
  errorCount: number;
  /** Yüzde (0-100), sunucudan hazır gelir. */
  errorRate: number;
  avgDurationMs: number;
  p50DurationMs: number;
  p95DurationMs: number;
  p99DurationMs: number;
}

export interface MessagingDetail {
  /** Okunamayan bölümler: callers | e2e | operations | topOps. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  system: string;
  cluster: string;
  destination: string;
  // v0.9.973 — cluster GÖNDERİLMEDİ, sunucu "(default)" VARSAYDI.
  // Cluster yüklemi tam eşitlik olduğu için çok-cluster kurulumda bu
  // varsayım, canlı bir topic için SIFIRLANMIŞ çekmece üretir — ve
  // sıfırlanmış çekmece "bu topic boşta" ile ayırt edilemez. Bayrak
  // ikisini ayırt ettirir. omitempty: yokluğu "varsayım yok" demek.
  assumedCluster?: boolean;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  // v0.9.263 — same merge as p99. Optional: a pre-v0.9.263 backend
  // omits them mid-rolling-deploy, and the drawer renders "—".
  p50DurationMs?: number;
  p95DurationMs?: number;
  p99DurationMs: number;
  callers: DBCallerBreakdown[];
  topOps: DBOpStat[];
  // v0.8.364 (Stage-2 M1) — per-5-min produce/consume counts from
  // messaging_caller_summary_5m (kind × time_bucket dimensions).
  // Optional so a stale pre-M1 cached payload can't crash the
  // drawer mid-rolling-deploy.
  // v0.8.372 (Stage-2 M2) — span_links-correlated end-to-end
  // produce→consume latency. Absent when the backend read failed
  // (or on a stale pre-M2 cached payload); present with
  // linkless=true when no links correlated in the window, so the
  // drawer can say "SDKs aren't emitting span links" instead of a
  // misleading 0ms.
  e2e?: MsgE2E;
  // v0.10.563 (Faz 4b) — messaging_summary_5m'in operation boyutu:
  // publish/receive/process kırılımı, çağıran servis boyutundan BAĞIMSIZ.
  // Okuma anında coalesce: messaging.operation.type → .name → .operation.
  // Optional + boş-dilime toleranslı: rolling deploy sırasında ısınmış
  // önbellekten gelen pre-563 payload'da alan YOK, ve Go nil → JSON null
  // ihtimaline karşı okuyan taraf `?? []` yapar.
  operations?: MsgOperationStat[];
}


// MsgE2E — end-to-end produce→consume latency for one messaging
// destination (v0.8.372, Stage-2 M2). Correlated via span_links:
// consumer spans link back to the producer span of the message they
// processed; lag = consumer start − producer end, clamped ≥ 0
// server-side (clock skew). slowest* carry the drawer's one exemplar
// pivot (→ /trace?id=<consumer trace>).
export interface MsgE2E {
  count: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  // True when zero pairs correlated in the window — the SDKs aren't
  // emitting messaging span links (honest empty state, not "0ms").
  linkless?: boolean;
  series: MsgE2EPoint[];
  slowestLagMs?: number;
  slowestConsumerTraceId?: string;
  slowestProducerTraceId?: string;
}

// MsgE2EPoint — one 5-minute bucket of the e2e series: correlated
// pair count + the bucket's average lag in ms (v0.8.372).
export interface MsgE2EPoint {
  timeS: number;
  count: number;
  avgMs: number;
}

// OracleMetrics — payload of /api/databases/oracle. Mirrors the
// oracledb receiver's metric shape: gauges with limit, derived
// per-second rates, and a per-tablespace usage table. When the
// receiver isn't wired up, backend fills these with deterministic
// synthetic values and flips synthetic=true so the UI shows a
// "demo data" badge.
/** v0.10.909 (parite #6 dilim 3) — chstore.DBForecast: DB kapasite göstergesinin
 *  "kaç saat kaldı" projeksiyonu (istek anında, son 2 saat, doğrusal). */
export interface DBForecast {
  status: 'ok' | 'at_limit' | 'none';
  hours?: number;
  loHours?: number;
  hiHours?: number;
  hiOpen?: boolean;
  wide?: boolean;
  r2?: number;
  points: number;
  reason?: string;
  reasonMsg?: StdMsg; // Go server_text.go
  source: string;   // vm | ch
  windowH: number;
}

export interface OracleMetrics {
  /**
   * v0.10.11 — okuma BOZULDU. true iken aşağıdaki sayılar EKSİK, "sıfır"
   * DEĞİL: en az bir alt-sorgu düştü ve backend eskiden bunu sessizce
   * yutup sıfırlarla dolu, inandırıcı bir ızgara döndürüyordu ("hata →
   * sakin veritabanı gibi"). Panel bu bayrağı görünce ızgarayı olduğu
   * gibi çizmemeli.
   */
  degraded?: boolean;
  /** Hangi okumaların düştüğü — tek satır; SQL/host ayrıntısı TAŞIMAZ. */
  degradedReason?: string;
  instance: string;
  // synthetic: previously flagged demo fallback. Removed in
  // v0.5.8 — backend now returns zeros (and status=down) when
  // the receiver isn't shipping. Field kept optional for one
  // release for backwards compat with cached responses.
  synthetic?: boolean;
  windowSeconds: number;
  status: 'up' | 'down';
  sessions:  { usage: number; limit: number; active: number; inactive: number; forecast?: DBForecast };
  processes: { usage: number; limit: number; forecast?: DBForecast };
  cpuTimeSec: number;
  pgaMemoryBytes: number;
  sgaMemoryBytes: number;
  logicalReadsPerSec: number;
  physicalReadsPerSec: number;
  cacheHitPct: number;
  hardParsesPerSec: number;
  parseCallsPerSec: number;
  executionsPerSec: number;
  userCommitsPerSec: number;
  userRollbacksPerSec: number;
  transactionsPerSec: number;
  rowLockWaitsPerSec: number;
  waitClasses: { name: string; perSec: number }[];
  topSQL: { sql: string; elapsedSec: number; executions: number; avgElapsedMs: number }[];
  tablespaces: { name: string; usedBytes: number; maxBytes: number; usedPct: number }[];
}

// PostgresMetrics — receiver drill-down for one Postgres
// instance. Sourced from OTel postgresql receiver
// metric_points (`postgresql.*`). Empty receiver = zeros +
// status="down" (no synthetic fallback).
export interface PostgresMetrics {
  /**
   * v0.10.11 — okuma BOZULDU. true iken aşağıdaki sayılar EKSİK, "sıfır"
   * DEĞİL: en az bir alt-sorgu düştü ve backend eskiden bunu sessizce
   * yutup sıfırlarla dolu, inandırıcı bir ızgara döndürüyordu ("hata →
   * sakin veritabanı gibi"). Panel bu bayrağı görünce ızgarayı olduğu
   * gibi çizmemeli.
   */
  degraded?: boolean;
  /** Hangi okumaların düştüğü — tek satır; SQL/host ayrıntısı TAŞIMAZ. */
  degradedReason?: string;
  instance: string;
  status: 'up' | 'down';
  windowSeconds: number;
  backends: { usage: number; limit: number; forecast?: DBForecast };
  commitsPerSec: number;
  rollbacksPerSec: number;
  deadlocksPerSec: number;
  blocksReadPerSec: number;
  blocksHitPerSec: number;
  cacheHitPct: number;
  tempFilesPerSec: number;
  tempBytesPerSec: number;
  walAgeSec: number;
  walLagBytes: number;
  replicationDelaySec: number;
  bgwriter: {
    buffersAllocatedPerSec: number;
    buffersCheckpointPerSec: number;
    buffersBgwriterPerSec: number;
    buffersBackendPerSec: number;
  };
  databases: { name: string; sizeBytes: number; commitsPerSec: number;
                rollbacksPerSec: number; backendCount: number }[];
  locks: { mode: string; count: number }[];
  // topSQL — engine-authoritative heaviest statements from
  // pg_stat_statements (receiver-side parity with Oracle's V$SQL
  // TopSQL). Same row shape as OracleMetrics.topSQL so the
  // shared TopSQLTable renders all three engines. Empty when the
  // operator hasn't enabled the pg_stat_statements scrape.
  topSQL: { sql: string; elapsedSec: number; executions: number; avgElapsedMs: number }[];
}

// MySQLMetrics — receiver drill-down for one MySQL instance.
export interface MySQLMetrics {
  /**
   * v0.10.11 — okuma BOZULDU. true iken aşağıdaki sayılar EKSİK, "sıfır"
   * DEĞİL: en az bir alt-sorgu düştü ve backend eskiden bunu sessizce
   * yutup sıfırlarla dolu, inandırıcı bir ızgara döndürüyordu ("hata →
   * sakin veritabanı gibi"). Panel bu bayrağı görünce ızgarayı olduğu
   * gibi çizmemeli.
   */
  degraded?: boolean;
  /** Hangi okumaların düştüğü — tek satır; SQL/host ayrıntısı TAŞIMAZ. */
  degradedReason?: string;
  instance: string;
  status: 'up' | 'down';
  windowSeconds: number;
  threads: { connected: number; running: number; createdPerSec: number };
  connections: { usage: number; limit: number; forecast?: DBForecast };
  questionsPerSec: number;
  slowQueriesPerSec: number;
  rowLockWaitsPerSec: number;
  rowLockTimeSec: number;
  tmpDiskTablesPerSec: number;
  openedTablesPerSec: number;
  bufferPool: {
    pagesData: number; pagesDirty: number; pagesFree: number;
    pagesTotal: number; usagePct: number; dirtyPct: number;
  };
  handlers: {
    readFirstPerSec: number; readKeyPerSec: number;
    readNextPerSec: number; readRndNextPerSec: number; writePerSec: number;
  };
  rowOps: {
    insertPerSec: number; updatePerSec: number;
    deletePerSec: number; selectPerSec: number;
  };
  replicaDelaySec: number;
  // topSQL — engine-authoritative heaviest statements from
  // performance_schema (events_statements_summary_by_digest).
  // Same row shape as OracleMetrics.topSQL so the shared
  // TopSQLTable renders it. Empty when the operator hasn't
  // enabled the performance_schema statement scrape.
  topSQL: { sql: string; elapsedSec: number; executions: number; avgElapsedMs: number }[];
}

// RedisMetrics — receiver drill-down for one Redis instance.
export interface RedisMetrics {
  /**
   * v0.10.11 — okuma BOZULDU. true iken aşağıdaki sayılar EKSİK, "sıfır"
   * DEĞİL: en az bir alt-sorgu düştü ve backend eskiden bunu sessizce
   * yutup sıfırlarla dolu, inandırıcı bir ızgara döndürüyordu ("hata →
   * sakin veritabanı gibi"). Panel bu bayrağı görünce ızgarayı olduğu
   * gibi çizmemeli.
   */
  degraded?: boolean;
  /** Hangi okumaların düştüğü — tek satır; SQL/host ayrıntısı TAŞIMAZ. */
  degradedReason?: string;
  instance: string;
  status: 'up' | 'down';
  role: 'master' | 'replica' | 'unknown' | string;
  windowSeconds: number;
  uptimeSec: number;
  clients: {
    connected: number; blocked: number;
    maxInputBufferBytes: number; maxOutputBufferBytes: number;
  };
  memory: {
    usedBytes: number; rssBytes: number; peakBytes: number; maxBytes: number;
    fragmentationRatio: number; luaBytes: number; usagePct: number;
  };
  commandsPerSec: number;
  netInputBytesPerSec: number;
  netOutputBytesPerSec: number;
  keyspaceHitsPerSec: number;
  keyspaceMissesPerSec: number;
  hitRatePct: number;
  keysEvictedPerSec: number;
  keysExpiredPerSec: number;
  replicationLagBytes: number;
  changesSinceLastSave: number;
  slowlogEntries: number;
  connectionsRejectedPerSec: number;
  keyspaces: { name: string; keys: number; expires: number }[];
}

// MessagingInstance — same structure for queues / topics. The
// destination field tries messaging.destination.name first, then
// messaging.destination, then peer.service, then 'unknown'.
export interface MessagingInstance {
  system: string;
  // Physical cluster identifier — bootstrap host /
  // messaging.kafka.cluster.name / "(default)" when no
  // cluster-discriminating attribute is on the span. Allows a
  // single Coremetry to track multiple Kafka / MQ clusters
  // under the same msg_system tag.
  cluster: string;
  destination: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  p99DurationMs: number;
  // v0.8.364 (Stage-2 M1) — full quantile grid off the existing
  // TDigest state (0.5/0.95/0.99). Optional: a warm cached payload
  // from a pre-M1 backend may lack them mid-rolling-deploy.
  p50DurationMs?: number;
  p95DurationMs?: number;
  // v0.8.364 — producer/consumer split (raw window counts; the
  // page divides by window minutes for the /min columns). Spans of
  // other kinds count toward spanCount but neither bucket.
  produceCount?: number;
  consumeCount?: number;
  produceErrors?: number;
  consumeErrors?: number;
  // v0.9.816 — gecikme ayrışması. Satırın tek P95'i üretici ve tüketici
  // span'lerini TEK dağılımda topluyordu; bunlar farklı işler (publish
  // vs process) ve karışık p95 yavaş tüketiciyi hızlı üreticinin içinde
  // saklıyordu. Kaynak messaging_caller_summary_5m'in zaten taşıdığı
  // TDigest state — ana MV'ye dokunulmadı, ek tur atılmadı.
  // omitempty: 0 ms ölçüm değil ölçüm YOKLUĞU → alan düşer, hücre '—'.
  produceP95Ms?: number;
  consumeP95Ms?: number;
  // Prior equal-length window — present only with compare=prior.
  priorSpanCount?: number;
  priorErrorCount?: number;
  priorProduceCount?: number;
  priorConsumeCount?: number;
  priorAvgMs?: number;
  priorP50Ms?: number;
  priorP99Ms?: number;
  callers: string[];
}

// MessagingOverview — /api/messaging'in zarfı (v0.9.813).
//
// Uç ÇIPLAK DİZİ döndürüyordu ve bir dizi "kesildim" diyemez: sunucu
// tarafındaki LIMIT 200 tamamen görünmez bir kesme noktasıydı, 1000
// topic'li bir kurulumda operatör 200 satır görüp listeyi TAM sanıyordu.
// rowsCapped o kesmeyi İLAN eder; rowLimit sayıyı taşır ki UI şeridi
// 200'ü hardcode etmesin.
// KafkaMetricBlock / MessagingClients — internal/api/messaging_metric.go
// (v0.10.550, Faz 1). Bir soru = bir blok; `error` doluysa o soru gelmedi,
// diğerleri geçerli. `available` false = hiç seri yok → FE bölümü tek satıra
// düşürür (audit §3.4 graceful degrade). Lag = bu istemcinin gördüğü partition
// lag'i; consumer group lag'i DEĞİL (audit §3.1-3.2).
export interface KafkaMetricBlock {
  metric: string;
  label: string;
  unit: string;
  kind: string;      // gauge | counter
  agg: string;       // sum | avg | max | rate
  groupBy: string[];
  series: SpanMetricSeries[];
  error?: string;
  // v0.10.1097 — pod görünümünde SON serinin ("diğer N") içine katlanan seri
  // sayısı; 0/yok = katlama yok.
  folded?: number;
}
// v0.10.1097 — "Kafka istemcileri" sekmesi (messaging_kafka_tab.go). Etiket
// keşfi tek /api/v1/labels; `detected` false = kaynak keşif yapamadı → FE
// denetimleri hiç çizmez (ölü denetim yok).
export interface KafkaTabLabels {
  detected: boolean;
  topic: boolean;
  clientId: boolean;
  pod?: string;      // kaynağın kendi yazımı (k8s_pod_name | pod)
}
// UYGULANAN süzgeç (istenen değil) — etiket yoksa sunucu boş döner.
export interface KafkaTabFilter {
  topic?: string;
  clientId?: string;
}
// v0.10.1102 — seçici önerilerinin SAYFA kapsamı: /api/messaging/clients'in
// anahtarları (sunucu üretici/tüketici kümelerini panellerle AYNI yoldan
// türetir; servis listesi istemciden gitmez) + UYGULANMIŞ süzgeç (sunucu
// aranan etiketin kendisini düşürür, karşı süzgeci uygular).
export interface KafkaLabelScope {
  system: string;
  cluster: string;
  destination: string;
  topic?: string;
  clientId?: string;
}
// "Bağlantılar" paneli — connection_count, pod başına (üretici + tüketici).
export interface KafkaConnections {
  podLabel?: string;           // boş = pod etiketi yok, seriler servis · istemci
  series: SpanMetricSeries[];  // ≤ 12 + "diğer N"
  folded?: number;
  total: number;               // katlamadan önceki seri sayısı
  activePods?: number;         // son adımda ≥ 1 bağlantı; yalnız pod etiketi varken
  error?: string;
}
export interface MessagingClients {
  /** Servis kapsamı metrikten okunamayan taraf: producers | consumers. */
  scopeFailed?: string[];
  system: string;
  cluster: string;
  destination: string;
  source: string;    // vm | ch
  // v0.10.575 — İSTENEN SORU KÜMESİNİN KAPSAMI. `set=chart|topic` topic'e
  // daraltılabilen metrikler ('topic'); `set=clients` bağlantı/gecikme/
  // rebalance aileleri ('services') — bunlar Kafka istemcisinde topic
  // ETİKETİ TAŞIMIYOR, yani gösterilen seriler "bu topic'e dokunan
  // SERVİSLERİN" tamamı. UI bunu yazmak zorunda: topic'e daraltılmış
  // sanılan bir servis grafiği, yanlış bir suçlu gösterir.
  // Opsiyonel: pre-575 sunucu (ve ısınmış önbellek) alanı taşımaz.
  scope?: 'topic' | 'services';
  available: boolean;
  envAmbiguous?: boolean;
  note: string;
  noteMsg?: StdMsg; // Go server_text.go
  producers: string[];
  consumers: string[];
  // v0.10.609 — span'de görünmeyip topic etiketli metrikten keşfedilenler
  // (producers/consumers bunları da içerir); scopeTruncated = kapsam tavana kırpıldı.
  discoveredProducers?: string[];
  discoveredConsumers?: string[];
  scopeTruncated?: boolean;
  blocks: Record<string, KafkaMetricBlock>;
  // v0.10.1097 — yalnız set=clients.
  labels?: KafkaTabLabels;
  filter?: KafkaTabFilter;
  view?: '' | 'pod';
  stepSeconds?: number;
  connections?: KafkaConnections;
}
// ServiceKafkaClients — GET /api/services/{name}/kafka-clients (v0.10.550);
// servis sayfası Infra sekmesi "Kafka client" paneli (v0.10.552).
export interface ServiceKafkaClients {
  service: string;
  source: string;
  available: boolean;
  envAmbiguous?: boolean;
  note: string;
  noteMsg?: StdMsg; // Go server_text.go
  blocks: Record<string, KafkaMetricBlock>;
}

export interface MessagingOverview {
  /** Önceki pencere okunamadı: delta yokluğu "değişmedi" demek değil. */
  priorFailed?: boolean;
  rows: MessagingInstance[];
  rowsCapped?: boolean;
  rowLimit?: number;
  /** 2026-12-19 (Messaging tur 4, M12) — 'raw' = ortam süzgeçli ham spans okuması; yoksa MV. */
  source?: 'raw';
  /** Ham yolun ufku (span saklaması, gün); 0 / yok = bilinmiyor. */
  spanHorizonDays?: number;
  /** Ham okuma süre / bellek sınırını aştı; satır yok. */
  timedOut?: boolean;
}

/** 2026-12-19 (Messaging tur 4, M5) — GET /api/messaging/problems (Go internal/api/messaging_problems.go
 *  msgProblemsResponse). subjects anahtarı chstore.QueueSubjectID (`queue:<system>@<destination>`, cluster yok).
 *  subjectOwned: öznenin bütün problemleri özne kimliğiyle yazılmış (Problems listesi özneyle süzülebilir). */
export interface MsgProblemSummary {
  open: number;
  topSeverity: DBProblemSeverity;
  problemId: string;
  subjectOwned: boolean;
}
export interface MsgProblemsResponse {
  subjects: Record<string, MsgProblemSummary>;
  truncated: boolean;
  /** ["lag"]: gecikme Problem'leri okunamadı, rozet yokluğu "sorun yok" değil. */
  failed?: string[];
}

// DatabasesOverview — /api/databases zarfı (v0.9.821).
//
// ZARF NEDEN: eski uç ÇIPLAK DİZİ döndürüyordu ve bir dizi "kesildim"
// diyemez. Bu sayfada ÜÇ ayrı kesme noktası var (satırlar, receiver
// keşfi, çağıranlar) ve üçü de tamamen görünmezdi: tavan kadar satır
// dönen bir sayfa "estate'in tamamı bu" diye okunuyordu.
export interface DatabasesOverview {
  /** Önceki pencere okunamadı: delta yokluğu "değişmedi" demek değil. */
  priorFailed?: boolean;
  rows: DBInstance[];
  /** Satır okuması tavana dayandı — liste EKSİK olabilir. */
  rowsCapped?: boolean;
  rowLimit?: number;
  /** Receiver keşfi motor başına tavana dayandı. */
  receiversCapped?: boolean;
  receiverLimit?: number;
  /** "" = MV (varsayılan), "raw" = ham spans (env filtresi). */
  source?: string;
  /** Receiver paneli neden hiç doldurulmadı ("env"). Boş = doldu. */
  receiversSkipped?: string;
  /** 2026-12-18 — receiver keşfi bir motorda HATA verdi: panelin boşluğu "veri yok" değil. */
  receiversFailed?: boolean;
  /**
   * v0.10.18 (F0.9a) — İKİ PANELİN VERİ UFKU FARKLI.
   *
   * receiverHorizonDays: ham metric_points saklaması (ayarlanabilir).
   * spanHorizonDays: MV modunda 90 (sabit), env/raw modunda spans saklaması.
   *
   * Sunucudan geliyor çünkü etkin değer system_settings'ten okunuyor;
   * burada sabit yazmak operatör saklamayı değiştirdiği an yalan olurdu.
   * 0/undefined = BİLİNMİYOR → hiçbir şey ilan etme.
   */
  receiverHorizonDays?: number;
  spanHorizonDays?: number;
}

// ChangedService — one row of the causal-correlation report (what
// services moved the most around the time a problem fired). Powers
// the "Why did this fire?" expandable on Problems and the future
// Watchdog-style auto-investigation panel.
export interface ChangedService {
  service: string;
  baselineRate: number;       // spans/sec, baseline window
  currentRate: number;        // spans/sec, current window
  rateDeltaPct: number;
  baselineErrorRate: number;  // 0..1
  currentErrorRate: number;
  errDeltaPct: number;
  baselineP99Ms: number;
  currentP99Ms: number;
  p99DeltaPct: number;
  score: number;
  reasons: string[];          // pre-formatted human bullets, render verbatim
  // v0.10.1063 — değişimin yönü (skor yönsüz büyüklük). worse = hata/p99 ↑
  // ya da trafik sıçraması; lost = trafik ≥%90 düştü; better = hata ya da p99
  // gerçekten düştü; quieter = yalnız trafik düştü (%25–%90); unknown = okunamadı.
  direction?: 'worse' | 'lost' | 'better' | 'quieter' | 'unknown';
  // v0.10.1063 — yalnız /rootcause demeti: özneyle topoloji kenarı ve
  // "olası neden" uygunluğu (kötüleşen/kesilen VE kenarlı).
  relation?: 'upstream' | 'downstream' | 'both';
  causeEligible?: boolean;
}

// RootCause — the assembled "what changed / likely cause" bundle for one
// Problem (v0.7.51 backend, v0.7.52 panel). The /api/problems/{id}/rootcause
// endpoint orchestrates signals that already exist but were scattered across
// pages — recent deploy, correlated service changes, dimension bubble-up,
// blast radius, an exemplar trace — into ONE cached read so the triage drawer
// shows a single root-cause surface. Every sub-field is best-effort: a partial
// bundle still helps triage, so the panel renders whatever is present.
export interface RootCause {
  problemId: string;
  service: string;
  metric: string;
  startedAt: number;          // unix ns
  fromNs: number;             // analysis window start (= startedAt)
  toNs: number;               // analysis window end (clamped 10m..1h)
  recentDeploy?: {
    version: string;
    timeUnixNs: number;
    ageSeconds: number;
  };
  correlations: ChangedService[];   // always present (possibly empty)
  // v0.10.1063 — correlations'ın kenar işaretlemesi için topoloji okundu mu.
  // false/yok = "bağlantı doğrulanamadı" (bağlı değil DEMEK DEĞİL).
  topologyKnown?: boolean;
  blastRadius?: BlastRadius;
  // v0.9.1063 — hata problemlerinde aynı-pencere hata alt-kümesi;
  // gecikme/diğer ailelerde ZAMAN-KAYDIRMALI kıyas (baseline = önceki
  // eş-boy pencere).
  bubbleUp?: BubbleUpResult;
  // v0.10.1495 — attribute kıyası bölümünün türü, problem türünden (Go
  // rootCauseBubbleMode): errors = hatalı span'ler / window = önceki eş-boy
  // pencereye karşı / none = kıyas anlamsız (runtime, db, monitor) — bölüm yok.
  bubbleMode?: RootCauseBubbleMode;
  exemplar?: SpanExemplar;
  // v0.9.1066 (Faz 3.1) — sentezleyicinin kalıcı hipotezi tek pakette
  // (adaylar+gerekçeler, deploy etkisi, temsilî trace, Deep + "neye
  // bakıldı" izi). Yok = worker henüz sentezlemedi.
  hypothesis?: RootCauseHypothesis;
}

// AnomalyRootCause — the anomaly-anchored sibling of RootCause. The
// /api/anomalies/{id}/rootcause endpoint embeds the SAME root-cause fan-out
// (deploy / correlations / blast-radius / bubble-up / exemplar) and stamps the
// AnomalyEvent anchor (id / kind / pattern) instead of a Problem. The
// RootCauseRibbon fetches this ON EXPAND for an anomaly row (the collapsed chip
// rides the list summary — no fetch on mount). Mirrors the Go AnomalyRootCause.
export interface AnomalyRootCause extends RootCause {
  anomalyId: string;
  anomalyKind: string;   // log_pattern | log_template_new | trace_op
  pattern: string;       // log pattern name OR operation name (trace_op)
}

// RootCauseBubbleUp — v0.10.1119: /api/problems/{id}/rootcause/bubbleup gövdesi
// (Go RootCauseBubbleUp). Demetin tek ham-spans adımı ayrı uçta; panel
// /rootcause/core'u (bubbleUp'sız RootCause) hemen çizer, bunu gelince ekler.
export interface RootCauseBubbleUp {
  fromNs: number;
  toNs: number;
  bubbleUp?: BubbleUpResult;
  /** v0.10.1495 — kıyasın türü (çekirdekteki bubbleMode ile aynı). */
  mode?: RootCauseBubbleMode;
}
export type RootCauseBubbleMode = 'errors' | 'window' | 'none';

// ── Root-cause hypothesis (rc #2/#3) ────────────────────────────────────────
// The PERSISTED, pre-computed root-cause ranking the worker synthesizes per
// anchor and the /anomalies + /problems lists join as a compact summary.

// ScoredCause — one ranked candidate cause. Mirrors the Go chstore.ScoredCause
// (and correlator.ScoredCause): service + blended score + hop distance + the
// optional propagation path + the human "why this rank" reason line.
export interface ScoredCause {
  service: string;
  score: number;
  hops: number;
  path?: string[];
  reason?: string;
  // v0.10.94 node kinds; v0.10.242 'rollout' = özne bir rollout kaydı
  // ("rollout:<cluster>/<ns>/<workload>@<rev>"), servis değil.
  kind?: string;
  // v0.10.700 — zamansal çarpan (gölge): structural = çarpan öncesi skor,
  // temporal = t (0..1, 0.5 nötr), temporalReason = gerekçe. temporalReason
  // yoksa ölçülmedi (temporal=0 "uyum yok" ile karışmasın).
  structural?: number;
  temporal?: number;
  temporalReason?: string;
}

// RootCauseHypothesis — the full persisted ranking for one anchor (mirrors Go
// chstore.RootCauseHypothesis). Not fetched directly by the ribbon; the expand
// reads the live /rootcause fan-out (AnomalyRootCause) instead. Defined here so
// the shape is documented + available if a future surface reads the raw row.
export interface RootCauseHypothesis {
  anchorKind: string;          // "anomaly" | "problem"
  anchorId: string;
  service: string;
  computedAt: number;          // unix ns
  topSuspect: string;          // "" = no clear cause
  topScore: number;
  confidence: number;          // 0..1
  candidates: ScoredCause[];
  recentDeploy?: {
    version: string;
    timeUnixNs: number;
    ageSeconds: number;
    // v0.9.1059 — deploy'un önce/sonra RED kıyası (yalnız hipotez yolu).
    impact?: DeployImpact;
  };
  // v0.9.1057 — anchor penceresinin temsilî trace'i.
  exemplarTraceId?: string;
  // v0.9.1066 — P1/deploy soruşturmasının kanıtı + denetim izi.
  deep?: DeepEvidence;
  version: number;
}

// CheckedSignal — "neye bakıldı" denetim izinin bir satırı (mirrors Go
// chstore.CheckedSignal). found=false bir kanıt DEĞİLDİR: bakıldı ve
// bulunamadı demektir — UI bu asimetriyi korumak zorunda.
export interface CheckedSignal {
  family: string;
  found: boolean;
  detail: string;
  records: number;
}

// DeepEvidence — P1/deploy soruşturmasının topladığı kanıt paketi
// (mirrors Go chstore.DeepEvidence; yalnız panelin okuduğu alanlar —
// aile dizileri büyük ve şimdilik yalnız checked + sayımlar çizilir).
export interface DeepEvidence {
  checked?: CheckedSignal[];
  exceptions?: unknown[];
  // v0.10.452 (C3) — servis kapsamlı kalıcı Drain şablonları (sayım ömür boyu).
  templates?: LogTemplate[];
  heap?: unknown[];
  gcPause?: unknown[];
  slowOps?: unknown[];
  business?: Record<string, unknown[]>;
  codeMeaning?: Record<string, string>;
  // v0.10.230 (Influx D5) — dış kaynak kanıtı (Go chstore.DeepEvidence
  // +4 alan, v0.10.229); yalnız kind=external anchor'larda dolu.
  external?: ExternalMetricEvidence;
  traceIds?: string[];
  affectedPods?: PodHit[];
  logSignatures?: LogSignature[];
  // v0.10.242 — Problem↔Rollout korelasyonu: puanlanmış rollout adayları
  // (≤3); chstore.RolloutEvidence aynası. D3 RootCausePanel okur.
  rollouts?: RolloutEvidence[];
}

// RolloutEvidence — chstore.RolloutEvidence aynası (v0.10.242).
export interface RolloutEvidence {
  clusterId: string;
  namespace: string;
  workload: string;
  kind?: string;
  revision: string;
  startedAtNs: number;
  status: string;
  imageTag?: string;
  prevImageTag?: string;
  detectedBy?: string;
  matchedBy: 'service' | 'pod';
  ageMin: number;
  band: 'high' | 'low';
  score: number;
  reason: string;
}

// ExternalMetricEvidence — Go chstore.ExternalMetricEvidence aynası.
export interface ExternalMetricEvidence {
  source: string;
  query: string;
  labels?: Record<string, string>;
  current: number;
  median: number;
  mad: number;
  z: number;
  windowFromNs: number;
  windowToNs: number;
  rows: number;
  invalidIds?: number;
  /** v0.10.904 — satırların temsil ettiği hata sayısı (Oracle özel SQL: Adet). */
  errors?: number;
  notes?: string[];
  spanSummary?: TraceSpanSummary[];
  /** v0.10.1004 — kanıt trace'lerinin geçtiği endpoint'ler (en çok trace'li
   *  önce, ≤5). Problem'in öznesi (servis) değişmez; bu "hangi endpoint"
   *  sorusunun kanıtı. Go chstore.TraceEndpointHit aynası. */
  endpoints?: TraceEndpointHit[];
  updatedNs: number;
  /** v0.10.898 — Oracle kanıtı: alan başına top-N dağılım + özne kaynağı. */
  distributions?: Record<string, { value: string; count: number }[]>;
  subjectSource?: 'trace' | 'pod' | 'learned' | 'function_code' | 'unknown' | string;
  subjectNote?: string;
}

/** v0.10.1004 — Go chstore.TraceEndpointHit: yol = http_route (HTTP) ya da
 *  server/consumer span adı (rpc). */
export interface TraceEndpointHit {
  service: string;
  path: string;
  rpc?: boolean;
  traces: number;
  errorTraces: number;
}

// TraceSpanSummary — Go chstore.TraceSpanSummary aynası.
export interface TraceSpanSummary {
  traceId: string;
  startNs: number;
  durationNs: number;
  spans: number;
  errorSpans: number;
  rootService?: string;
  rootOp?: string;
  errorService?: string;
  errorOp?: string;
  slowestService?: string;
  slowestOp?: string;
}

export interface PodHit { pod: string; count: number; lastSeenNs: number }

export interface LogSignature {
  hash: string;
  template: string;
  count: number;
  severity: string;
  sample: string;
  traceCount: number;
}

// ShiftSummary — GET /api/shift cevabı (v0.9.1072, Faz 3.2). Üç blok
// tek okumada; pencere sunucu-rung'lu (8h/12h/24h).
export interface ShiftSummary {
  /** Okunamayan bölümler: okunamayan liste adı. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  windowSec: number;
  fromNs: number;
  toNs: number;
  problems: Problem[];               // pencerede açılan + çözülen (enriched)
  worsened: ChangedService[];        // pencere vs önceki eş-boy pencere; v0.10.1090 yalnız direction=worse
  lost?: ChangedService[];           // v0.10.1090 — trafiği kesilen (direction=lost)
  improved?: ChangedService[];       // v0.10.1090 — iyileşen / trafiği azalan (better | quieter)
  newExceptions: ExceptionGroup[];   // first_seen pencerede (≤20)
  newExceptionsTotal: number;        // kesme ifşası
  problemsTotal: number;             // v0.9.1073 — kesme ifşası (≤100 gösterilir)
}

// GET /api/now cevabı (internal/api/now_page.go, now_rows.go). Zamanlar unix ns.
export interface NowDelta { before?: number; now: number }
export interface NowPoint { t: number; rate: number; err: number | null; p99: number | null }
export interface NowProblem { id: string; title: string; headline?: string; headlineMsg?: StdMsg; startedAt: number }
export interface NowRelease {
  service?: string; workload: string; namespace: string; version?: string; startedAt: number;
  /** Bu yayından sonraki yarım saatte bozulan servis ve anı. */
  brokeService?: string; brokeAt?: number;
}
export interface NowRow {
  service: string;
  /** Boş = servis; db | external. */
  subjectKind?: string;
  state: 'problem' | 'lost' | 'worse';
  team?: string;
  /** Kıyasta değişen ölçü; kıyas satırı yoksa boş. */
  signal?: 'err' | 'p99' | 'rate';
  problems?: NowProblem[];
  sinceNs?: number;
  /** Pencere başladığında zaten bozuktu. */
  sinceEdge?: boolean;
  endedNs?: number;
  err?: NowDelta; p99?: NowDelta; rate?: NowDelta;
  points?: NowPoint[];
  release?: NowRelease;
  releases?: number[];
}
export interface NowTraffic { service: string; before: number; now: number }
export interface NowError { fingerprint: string; type: string; service: string; firstSeen: number; lastSeen: number; occurrences: number }
export interface NowPage {
  window: string; fromNs: number; toNs: number; slotSec: number;
  rows: NowRow[]; total: number;
  recovered: NowRow[]; trafficUp: NowTraffic[];
  errors: NowError[]; errorsTotal: number;
  releasesOn: boolean; releases: NowRelease[]; releasesTotal: number;
  /** Okunamayan parçalar: problems | changes | points | errors | releases. */
  partial: string[];
}

// RootCauseSummary — the COMPACT slice each /anomalies + /problems list row
// carries (mirrors Go chstore.RootCauseSummary) so the collapsed ribbon renders
// "Root cause: <suspect> (NN%)" without a per-row fetch. Backend omits it when
// the worker hasn't synthesized a hypothesis for the anchor (→ honest "no clear
// cause yet" ribbon).
export interface RootCauseSummary {
  topSuspect: string;
  topScore: number;
  confidence: number;          // 0..1 — low/zero ⇒ muted honest state
}

// RootCauseExplain — the optional Copilot PROSE narration on top of the
// deterministic ranking (rc #4). The ✨ Explain button in the expanded ribbon
// fetches this lazily on click (Copilot calls cost — never on mount/expand);
// the backend renders the PERSISTED hypothesis into 2-4 advisory sentences via
// s.copilotExplain. 404 when no hypothesis is synthesized yet (honest "no
// narration available" state — never fabricated).
export interface RootCauseExplain {
  /** v0.9.559 — null OLABİLİR: model hakemi yanıt üretemediyse sunucu
   *  prose'u DOLDURMAZ, deterministik cümleyi verdict.summary'ye yazar.
   *  Böylece "anlatım yok" dalı ulaşılabilir kalır; yedek cümleyi
   *  gerçek anlatımla aynı kutuda çizmek operatörü yanıltırdı. */
  prose: string | null;
  /** Kalkanlardan geçmiş yapılandırılmış karar (v0.9.559).
   *  Yoksa eski davranış: yalnız prose. */
  verdict?: RCAVerdict;
  /** v0.9.592 — bu CEVABIN kimliği; 👍/👎 bununla
   *  POST /api/ai/feedback'e gider (v0.8.399'dan beri çalışan ray).
   *
   *  Yoksa derecelendirme affordance'ı HİÇ ÇİZİLMEZ: 30dk'lık önbellek
   *  penceresi yüzünden eski bir gövde kimliksiz gelebilir ve tıklanınca
   *  hiçbir yere yazmayan bir düğme göstermek, bu dilimin düzeltmek için
   *  var olduğu hatanın ta kendisi olurdu. */
  exchangeId?: string;
}

/** RCA verdict — deterministik kalkanlardan geçmiş kök-neden kararı.
 *  Tasarım: docs/cosre-verdict-design.md */
export interface RCAVerdict {
  verdict: 'root_cause_identified' | 'probable_cause' | 'insufficient_evidence';
  title: string;
  summary: string;
  rootCause: {
    entity: string;
    failure_mode: string;
    trigger: string;
    latent_weakness: string;
    evidence: string[];
  };
  causalChain?: { entity: string; effect: string; evidence: string[] }[];
  rejectedHypotheses?: { hypothesis: string; refuted_by: string[]; reason: string }[];
  missingEvidence?: string[];
  remediation?: { kind: 'mitigate' | 'fix'; action: string; target: string; risk: 'low' | 'medium' | 'high' }[];
  /** Tavanlanmış nihai güven. */
  confidence: number;
  /** Modelin kendi beyanı — tavanın ne kadar indirdiği görünsün diye ayrı. */
  modelConfidence: number;
  /** Deterministik korelasyon motorunun güveni. Üçü FARKLI şeyler. */
  hypothesisConfidence: number;
  /** Atıf yapılan kanıtların SUNUCU metni (model metni değil). */
  evidence?: { id: string; kind: 'E' | 'N'; entity?: string; text: string }[];
  impact?: {
    entity: string;
    anchorService?: string;
    /** null = ÖLÇEMEDİK (sıfır DEĞİL). */
    errorCount: number | null;
    requestCount: number | null;
    errorShare: number | null;
    windowFromNs: number;
    windowToNs: number;
    note?: string;
  };
  shields: {
    /** false ⇒ deterministik düşüş. UI'DA GÖSTERİLMELİ, yoksa sahte bir
     *  "kanıt yetersiz" gerçeğinden ayırt edilemez. */
    parsed: boolean;
    repaired?: boolean;
    rejectedEvidence?: string[];
    unknownEntities?: string[];
    refutationInvalid?: boolean;
    confidenceCapped?: boolean;
    notes?: string[];
  };
}

/** PersistedRCAVerdict — rca_verdicts'teki KALICI verdict satırı (v0.9.1281).
 *
 *  RCAVerdict'in kopyası DEĞİL ve bu bilinçli: kalıcı satır kararın ÖZETİNİ
 *  taşıyor (enum, imza, güven, kalkan notları, gövde metni) — nedensel zincir,
 *  reddedilen hipotezler ve kanıt referansları KAYDEDİLMEDİ. Aynı tipi
 *  kullansaydık doldurulmamış alanlar "yok" gibi okunurdu; oysa onlar
 *  üretildi ve saklanmadı. Ayrı tip, farkı görünür kılıyor.
 *
 *  Bu satırı OKUMAK üretimsizdir — model çağırmaz. "Kart/panel otomatik LLM
 *  ateşlemez" (A2) kararı aynen geçerli. */
export interface PersistedRCAVerdict {
  /** 👍/👎 bu kimlikle POST /api/ai/feedback'e gider. Otomatik üretilmiş bir
   *  verdict de oylanabilmeli — oylanamayan karar LEARN'e giremez. */
  exchangeId?: string;
  verdict: 'root_cause_identified' | 'probable_cause' | 'insufficient_evidence';
  /** Operatöre GÖSTERİLMİŞ metin (prose; model çözümlenemediyse deterministik
   *  özet). Boş olabilir — gövdesiz kayıt dürüst bir hâl, uydurulmaz. */
  body?: string;
  /** 'operator' = ✨ Explain tıklaması · 'auto' = derin soruşturma kapısı. */
  source?: 'operator' | 'auto' | string;
  service?: string;
  rootCauseEntity?: string;
  rootCauseFailureMode?: string;
  confidence: number;
  shieldNotes?: string[];
  /** unix ns — provenance satırındaki "ne zaman üretildi". */
  createdAt: number;
}

/** found=false: bu ankor için henüz verdict üretilmemiş. 404 DEĞİL çünkü
 *  yokluk bu uçta normal hâl; 404 olsaydı frontend'in catch dalı gerçek
 *  hatalarla yokluğu ayırt edemezdi. */
export interface PersistedRCAVerdictResponse {
  found: boolean;
  verdict?: PersistedRCAVerdict;
}

// ── Correlated Signals (task #6) ────────────────────────────────────────────
// One pivot surface: given any single signal (trace / log / metric) the
// /api/correlate/context endpoint assembles the correlated OTHER two —
// trace ↔ logs ↔ metrics — joined on trace_id → service.name → time-window.
// This is synthesis over existing reads (mirrors RootCause's bundle-fan-out),
// not new capability. Drawer-first (no /correlate route in v1).
//
// HONESTY: the join key the drawer surfaces tells the operator which join the
// bundle used — exact (`trace_id`), a real representative `exemplar` (the
// metric→trace pivot for latency/error: the actual slow/error trace from the
// spanmetrics rollup), or the genuinely-fuzzy `service+window` (throughput/count
// metric, no representative span). The metric anchor is no longer deferred.
export type CorrelationKind = 'trace' | 'log' | 'metric';

// PivotAnchor — discriminated union on `kind`, the shape the drawer is opened
// with. Each variant carries enough context to derive the other two lenses.
export type PivotAnchor =
  | { kind: 'trace'; traceId: string; service?: string; fromNs?: number; toNs?: number }
  | { kind: 'log'; traceId?: string; service?: string; tsNs: number; fromNs?: number; toNs?: number }
  | { kind: 'metric'; service: string; tsNs?: number; metricKind?: 'error' | 'latency' | 'throughput'; fromNs?: number; toNs?: number };

// CorrelationAnchor — what the operator pivoted FROM, echoed back by the
// backend with the resolved window + the strongest join key it actually used.
export interface CorrelationAnchor {
  kind: CorrelationKind;
  traceId?: string;
  service?: string;
  tsNs?: number;
  fromNs: number;
  toNs: number;
  // joinKey, rendered as a visible chip by the drawer:
  //   'trace_id'       = exact cross-signal join (no time fuzz)
  //   'exemplar'       = a real representative trace (metric→trace pivot for
  //                      latency/error — exact-enough to pivot into)
  //   'service+window' = genuinely-fuzzy fallback (throughput/count metric)
  joinKey: 'trace_id' | 'exemplar' | 'service+window';
}

// CorrelationTrace — condensed trace lens (the timeline mini-waterfall reads
// `spans`; the header reads the scalars). Same shape TracePeekDrawer derives,
// but computed server-side so the drawer is one round-trip.
export interface CorrelationTrace {
  traceId: string;
  rootName: string;
  service: string;
  durationMs: number;
  spanCount: number;
  services: string[];
  errSpans: number;
  startTimeNs: number;
  endTimeNs: number;
  spans: SpanRow[];          // capped server-side
}

// CorrelationContext — the assembled pivot bundle. Every lens is best-effort:
// `logs`/`metrics` are always present (possibly empty); `trace`/`exemplar` are
// omitted when not derivable. Mirrors RootCause's partial-bundle posture.
export interface CorrelationContext {
  anchor: CorrelationAnchor;
  trace?: CorrelationTrace;
  logs: LogRow[];                 // trace_id join when present, else service+window
  metrics: SpanMetricSeries[];    // anchor service RED series (rate / error_rate / p99)
  exemplar?: SpanExemplar;        // metric anchor: a REAL representative trace to pivot INTO (rollup slow/error exemplar, raw-span fallback)
}

// RedisStats matches cache.RedisStats — INFO + DBSIZE snapshot
// rendered on the System page. version=="" means Redis is not
// configured (Noop cache active); the UI shows a "wire it up for HA"
// banner instead of the metrics grid.
export interface RedisStats {
  version: string;
  mode: string;
  uptimeSec: number;
  connectedClients: number;
  keys: number;
  usedMemoryBytes: number;
  usedMemoryPeakBytes: number;
  maxMemoryBytes: number;
  hitRate: number;        // 0..1, keyspace_hits / (hits+misses)
  opsPerSec: number;      // instantaneous_ops_per_sec
  netInputKbps: number;
  netOutputKbps: number;
  evictedKeys: number;
  expiredKeys: number;
}

// CacheStats matches api.CacheStatsSnapshot — per-tier hit
// counters and hottest keys for the multi-tier API cache (L1 +
// Redis + singleflight + SWR). counts keys: HIT-L1, HIT,
// STALE, HIT-LEGACY, MISS, BYPASS.
export interface CacheStats {
  sinceUnixNano: number;
  counts: Record<string, number>;
  topKeys: { key: string; hits: number }[];
  l1Size: number;
  l1Cap: number;
}

// AI Copilot config edited from Settings. apiKey is write-only — the
// GET response never includes it; hasKey is the masked indicator.
// baseUrl is provider-specific (only "openai" reads it) and is the
// non-secret pointer at a self-hosted OpenAI-compatible endpoint
// (Ollama, LM Studio, vLLM, etc.) — echoed back so the form shows
// what's wired.
export type AIProvider = 'anthropic' | 'github' | 'openai';
export interface AISettings {
  provider: AIProvider;
  model: string;
  baseUrl: string;
  hasKey: boolean;
  /** v0.10.253 — sağlayıcı başına sunucu varsayılanı (AiTab yer tutucu etiketi; tek kaynak). */
  defaultModel?: Partial<Record<AIProvider, string>>;
  // v0.5.360 — InsecureSkipVerify on the outbound HTTP client.
  // Operator-opt-in for self-hosted LLMs behind an enterprise
  // CA Go's default trust store doesn't know about.
  skipTls?: boolean;
  // wf — master on/off toggle, DISTINCT from hasKey. Unchecking +
  // saving disables the Copilot (stops the background explainer,
  // hides AI affordances, 503s AI endpoints) WITHOUT clearing the
  // stored key. Backend defaults a missing field to true.
  enabled?: boolean;
  // v0.9.1120 (Faz 0.4) — LLM call tuning. THESE ARE OVERRIDES, NOT
  // EFFECTIVE VALUES. 0 / null means "no override — running the
  // built-in default" (4096 tokens / 0.2 / 180s). The form must
  // render those defaults as PLACEHOLDER text and never as values:
  // echoing an effective value back into the input would make the
  // next Save freeze today's default into the stored blob, and a
  // future default change would silently not reach this install.
  maxTokens?: number;
  // Temperature is number|null (Go *float64) rather than an
  // omitempty number because 0 is a LEGAL temperature — only null
  // can mean "unset".
  temperature?: number | null;
  timeoutS?: number;
  // v0.9.1138 — arka plan otomatik açıklayıcılar (problem/exception
  // worker'ları). Kapatmak yalnız OTOMATİK LLM harcamasını durdurur;
  // tıklamalı ✨ yüzeyleri etkilenmez. Eksik alan = açık.
  autoExplain?: boolean;
  // v0.10.172 — serbest soru → kılavuz niyeti sınıflandırıcısı (copilot_intent.go).
  // 'on_no_loop' = none'da tool'suz genel bilgi cevabı + not + öneri çipleri
  // (v0.10.194), tool döngüsü YOK (yerel küçük model varsayılanı); 'on' =
  // none'da serbest döngü; 'on_loop' (v0.10.2472 varsayılanı) = none'da serbest
  // döngü, yalnız saf genel bilgi araçsız; 'off' = kapalı. Eksik = on_loop.
  intentClassify?: AIIntentClassify;
  // v0.10.175 — model profilleri (ai_settings_profiles.go): her profil kendi
  // sağlayıcı/endpoint/anahtar/model'iyle; düz alanlar VARSAYILAN profilin
  // aynası. Anahtar asla dönmez (hasKey).
  profiles?: AIModelProfile[];
  defaultProfile?: string;
  surfaceMap?: AISurfaceMap;
}
export type AIIntentClassify = 'off' | 'on' | 'on_no_loop' | 'on_loop';
/** v0.10.534 (modelcaps) — profil düşünme anahtarı: '' dokunma, off/on ailenin gövde anahtarına çevrilir (Qwen3). */
export type AIThinking = '' | 'off' | 'on';
/** v0.10.1302 — CoSRE araç seti: '' otomatik (model adı ≤12B → simple, aksi/bilinmeyen → full), simple = serbest-sorgu araçları gizli, full = tam katalog. */
export type AIToolset = '' | 'simple' | 'full';
/** v0.10.2495, üç değer v0.10.2499 — profil textToolCalls: '' = otomatik (ayrıştırıcı emniyet ağı, akışta bekletme yok), 'on' = ayrıştırıcı + akış satır muhafızı, 'off' = ikisi de yok. */
export type AITextToolCalls = '' | 'on' | 'off';
/** v0.10.2656 — ucun anladığı düşünme anahtarı: '' otomatik (model ailesi), şablon alanı, üst düzey reasoning nesnesi ya da üst düzey enable_thinking alanı. */
export type AIThinkingSwitchKind = '' | 'chat_template_kwargs' | 'reasoning' | 'enable_thinking';
export interface AIModelProfile {
  id: string;
  label?: string;
  provider: AIProvider;
  baseUrl?: string;
  model?: string;
  skipTls?: boolean;
  hasKey: boolean;
  // profil başına tuning; eksik = küresel değer
  maxTokens?: number;
  temperature?: number | null;
  timeoutS?: number;
  thinking?: AIThinking; // v0.10.534
  /** v0.10.2458 — admin beyanı: uç Qwen3 enable_thinking anahtarını kabul eder (geçit takma adı) */
  thinkingSwitch?: boolean;
  /** v0.10.2656 — ucun düşünme anahtarı türü; yok = otomatik */
  thinkingSwitchKind?: AIThinkingSwitchKind;
  toolset?: AIToolset; // v0.10.1302 — ayarın kendisi; yok = otomatik
  /** v0.10.1302 — yürürlükteki araç seti (otomatik kural dahil; sunucu çözer) */
  effectiveToolset?: Exclude<AIToolset, ''>;
  default?: boolean;
  /** v0.10.1138 — sohbet model seçicisindeki kısa açıklama */
  description?: string;
  /** v0.10.1138 — profili açıkça seçebilecek roller; boş/yok = herkes */
  roles?: Role[];
  /** v0.10.1150 — "Derin düşün" profili (tek; sohbette Derin açıkken, açık seçim yoksa) */
  deep?: boolean;
  /** v0.10.1238 — her LLM isteğine eklenen HTTP başlıkları (ör. x-cluster) */
  headers?: Record<string, string>;
  /** v0.10.1451 (karar 8) — "Yerel (self-hosted) model": kod/wiki içeriği yalnız bu profile gider */
  localOnly?: boolean;
  /** v0.10.2495 — metinden araç çağrısı yedeği: yok/'' = açık (bugünkü), 'off' = kapalı (sunucu tool_calls üretiyor) */
  textToolCalls?: AITextToolCalls;
  /** 2026-12-19 — sunucuya aynı anda en çok etkileşimli çağrı (1..32); yok = 2; aynı host'u kullanan profillerin en büyüğü geçerli */
  maxConcurrent?: number;
  /** QA 2026-12-19 — doğrudan (düşünme kapalı) kip presence_penalty ezmesi (-2..2); yok = model kartı */
  presencePenalty?: number | null;
  /** QA 2026-12-19 — ayar bu profilde uygulanmıyor / koşullu ise sunucunun notu */
  presencePenaltyNote?: string;
}
/** v0.10.1451 — /api/copilot/config kod okuma durumu (yalnız DevOps bağlıyken; adres yok). */
export interface CopilotCodeRead { available: boolean; reason?: string; profileLabel?: string }
/** v0.10.1138 — /api/copilot/config profil seçeneği (sırsız: id/label/model/açıklama). */
export interface CopilotProfileOption { id: string; label?: string; model?: string; description?: string }
/** Yüzey grubu → profil kimliği ('' = varsayılan). intent = chat-intent; background = *-auto-explain. */
/** v0.10.2365 (S6) — research: sohbetin araçlı araştırma turları (chat-research); boş = tek profil. */
export interface AISurfaceMap { intent?: string; background?: string; research?: string }
export interface AIModelProfileInput {
  label?: string;
  provider: AIProvider;
  baseUrl?: string;
  /** boş = mevcut anahtar korunur */
  apiKey?: string;
  model?: string;
  skipTls?: boolean;
  maxTokens?: number;
  temperature?: number | null;
  timeoutS?: number;
  thinking?: AIThinking; // v0.10.534
  thinkingSwitch?: boolean; // v0.10.2458
  thinkingSwitchKind?: AIThinkingSwitchKind; // v0.10.2656 — '' otomatik (gönderilir: eski beyan temizlenebilsin)
  toolset?: AIToolset;  // v0.10.1302 — '' otomatik | simple | full
  description?: string; // v0.10.1138
  roles?: Role[];       // v0.10.1138 — boş = herkes
  deep?: boolean;       // v0.10.1150 — "Derin düşün" profili (tek)
  headers?: Record<string, string>; // v0.10.1238 — tam liste; gönderilmeyen başlık silinir
  localOnly?: boolean;  // v0.10.1451 — admin beyanı; yalnız openai-uyumlu + özel host
  textToolCalls?: AITextToolCalls; // v0.10.2495 — '' otomatik | on | off
  maxConcurrent?: number; // 2026-12-19 — 0 = varsayılan (2); yok = saklanan korunur
  presencePenalty?: number | null; // QA 2026-12-19 — yok = saklanan korunur; null = temizle (model kartı)
}
/** v0.10.2458 — yüzey başına düşünme kipi (GET/PUT /api/settings/ai/thinking). */
export type AIThinkMode = 'off' | 'on' | 'inherit';
export interface AIThinkingSurface {
  id: string; label: string; hint: string; mode: AIThinkMode;
  // v0.10.2658 — saved by an admin, and the unsaved default + its source ('model' = model card, e.g. Qwen 3.8 Flash loop off).
  stored?: boolean; default?: AIThinkMode; defaultSource?: 'surface' | 'model'; model?: string;
}
/** Bu pod, açılıştan beri: yüzey × düşünme etiketi (on | off | model_default | unsupported). */
export interface AIThinkingStat { surface: string; thinking: string; calls: number; errors: number; avgMs: number }
export interface AIThinkingProfile { id: string; label?: string; model?: string; thinking?: AIThinking; switch: boolean }
export interface AIThinkingPayload { surfaces: AIThinkingSurface[]; stats: AIThinkingStat[]; profiles: AIThinkingProfile[] }
export interface AIProfilesPayload { profiles: AIModelProfile[]; defaultProfile: string; surfaceMap: AISurfaceMap }
export interface AIProfileTestResult { ok: boolean; ms: number; profile: string; error?: string; sample?: string }
// v0.10.2504 — POST /api/settings/ai/profiles/{id}/tool-check (ai_settings_tool_check.go).
// Yanıt anahtar ya da uç adresi taşımaz; `detail` sunucu hata gövdesinin temizlenmiş özetidir.
export type AIToolCheckVerdict = 'works' | 'tools_rejected' | 'tools_dropped' | 'text_embedded' | 'thinking_budget' | 'plain_text' | 'bad_args' | 'error';
export interface AIToolCheckProbe {
  id: 'single' | 'parallel' | 'low_budget';
  status: number; // HTTP durumu; 0 = cevap yok
  ms: number;
  finishReason: string;
  source: 'struct' | 'text' | 'none';
  calls: number;
  argsValid: boolean;
  reasoningLen: number; // bayt
  textLen: number;
  promptTokens: number;
  completionTokens: number;
  error?: 'http' | 'timeout' | 'request';
  detail?: string;
  skipped?: boolean;
}
export interface AIToolCheckResult { profile: string; probes: AIToolCheckProbe[]; verdict: AIToolCheckVerdict; instruction: string }
// v0.10.2496 — POST /api/settings/ai/key-reveal gövdesi ve yanıtı (ai_settings_key_reveal.go).
// Kayıtlı anahtar YALNIZ bu uçtan, admin isteyince gelir; AISettings / AIModelProfile taşımaz.
export type AIKeyRevealTarget = { scope: 'global' } | { scope: 'profile'; profile: string };
export interface AIKeyRevealResult { apiKey: string }
export interface AISettingsInput {
  provider: AIProvider;
  apiKey: string;
  model?: string;
  baseUrl?: string;
  skipTls?: boolean;
  // wf — see AISettings.enabled. Always sent by the Settings form;
  // omitting it defaults to true on the backend (*bool nil⇒true).
  enabled?: boolean;
  // See AISettings — sending 0 / null RESETS the knob to the built-in
  // default. An empty input in the form must send exactly that, not
  // the default number.
  maxTokens?: number;
  temperature?: number | null;
  timeoutS?: number;
  // v0.9.1138 — bkz. AISettings.autoExplain; form her zaman gönderir.
  autoExplain?: boolean;
  // v0.10.172 — bkz. AISettings.intentClassify; form her zaman gönderir.
  intentClassify?: AIIntentClassify;
  // v0.10.175 — boş apiKey = mevcut korunur; anahtarı silmek yalnız clearKey:true ile.
  clearKey?: boolean;
}

// External Tempo backend (v0.5.208) — fallback for trace-by-id
// when Coremetry sampled the trace out. GET returns the snapshot
// (no token); PUT saves a new config. Empty `token` on PUT
// preserves the previously stored token so the operator can
// toggle Enabled / change orgId without retyping the key.
export type TempoAuthType = '' | 'none' | 'bearer' | 'basic';
export interface TempoSnapshot {
  enabled: boolean;
  baseUrl: string;
  authType?: TempoAuthType;
  hasToken: boolean;
  username?: string;
  orgId?: string;
  // v0.5.218 — operators with self-signed Tempo certs in POC
  // can flip this on to skip TLS chain verification. Default off.
  insecureSkipVerify?: boolean;
  // v0.10.271 — token referansı (`env:NAME` | `file:/path`); referans
  // görünür, secret değil. tokenResolved/tokenError Settings rozeti.
  tokenRef?: string;
  tokenResolved?: boolean;
  tokenError?: string;
}
export interface TempoSettingsInput {
  enabled: boolean;
  baseUrl: string;
  authType?: TempoAuthType;
  token?: string;
  username?: string;
  orgId?: string;
  insecureSkipVerify?: boolean;
  tokenRef?: string;
}

// OIDC / SSO ayarı (v0.10.1067, Settings > SSO). Go aynası:
// auth.OIDCSnapshot (GET/PUT cevabı), auth.OIDCSettings (PUT/test gövdesi),
// auth.OIDCDiscovery (test sonucu) — internal/auth/oidc_settings.go, oidc.go.
// Secret sözleşmesi: clientSecret hiçbir cevapta yok (clientSecretStored);
// PUT'ta boş clientSecret kayıtlıyı korur. v0.10.1110 — aynı blob merkezi
// login yetki servisini (POST /api/auth/permissions) taşır; anahtarı da
// secret: cevapta yalnız permissionServiceKeySet, boş PUT kayıtlıyı korur.
export type OidcSettingsSource = 'settings' | 'config';
export interface OidcSettingsSnapshot {
  enabled: boolean;
  issuerUrl: string;
  clientId: string;
  clientSecretStored: boolean;
  redirectUrl: string;
  defaultRedirectUrl?: string;
  scopes: string[];
  displayName: string;
  defaultRole: string;
  allowedDomains: string[];
  permissionServiceEnabled: boolean;
  permissionServiceKeySet: boolean;
  permissionTTLSeconds: number;
  permissionsClaim: string;
  roleFromClaim: boolean;
  // v0.10.1111 — anahtarsız kip (başlık hiç denetlenmez) + IP/CIDR izin
  // listesi + XFF'in okunacağı güvenilen vekiller. Secret değil.
  permissionServiceAllowNoKey: boolean;
  permissionServiceAllowedCIDRs: string[];
  permissionServiceTrustedProxies: string[];
  // v0.10.1112 — IdP TLS güveni: kurum içi CA (PEM, sistem havuzuna eklenir)
  // ve son çare doğrulamayı kapat. Secret değil (açık sertifika), aynen döner.
  tlsCACertPEM: string;
  tlsInsecureSkipVerify: boolean;
  // v0.10.1120 — email_verified=false'u kabul et; YALNIZ izinli alan adı
  // listesi doluyken geçerli (sunucu boş listeyle 400 döner).
  trustUnverifiedEmail: boolean;
  // v0.10.1121 — id_token/UserInfo'da e-posta yoksa kullanıcı adıyla eşleştir
  // (AD/LDAP dizini → e-posta; yoksa users.ldap_username). Varsayılan kapalı.
  usernameFallback: boolean;
  usernameClaim: string;
  // Kullanıcı adıyla eşleşen giriş admin hesabını açabilir mi (ayrı açık-seçim,
  // varsayılan kapalı; usernameFallback kapalıyken sunucu false yapar).
  usernameFallbackAllowAdmin: boolean;
  // v0.10.1403 — güven anahtarıyla (email_verified=false) gelen girişi mevcut
  // LDAP hesabına imzalı kullanıcı adı + e-posta eşleşmesiyle bağla (hesap
  // oidc'ye taşınır). Varsayılan kapalı; trustUnverifiedEmail kapalıyken sunucu
  // false yapar. Admin hesabı yalnız ayrı açık-seçimle.
  linkLdapByUsername: boolean;
  linkLdapByUsernameAllowAdmin: boolean;
  source: OidcSettingsSource;
  active: boolean;
  lastError?: string;
}
export interface OidcSettingsInput {
  enabled: boolean;
  issuerUrl: string;
  clientId: string;
  clientSecret?: string;
  redirectUrl: string;
  scopes: string[];
  displayName: string;
  defaultRole: string;
  allowedDomains: string[];
  permissionServiceEnabled: boolean;
  permissionServiceKey?: string;
  permissionTTLSeconds: number;
  permissionsClaim: string;
  roleFromClaim: boolean;
  permissionServiceAllowNoKey: boolean;
  permissionServiceAllowedCIDRs: string[];
  permissionServiceTrustedProxies: string[];
  tlsCACertPEM: string;
  tlsInsecureSkipVerify: boolean;
  trustUnverifiedEmail: boolean;
  usernameFallback: boolean;
  usernameClaim: string;
  usernameFallbackAllowAdmin: boolean;
  linkLdapByUsername: boolean;
  linkLdapByUsernameAllowAdmin: boolean;
}
export interface OidcDiscovery {
  issuer: string;
  authorizationEndpoint: string;
  tokenEndpoint: string;
  userinfoEndpoint?: string;
  jwksUri: string;
  scopesSupported?: string[];
  unsupportedScopes?: string[];
}
export interface OidcTestResult {
  ok: boolean;
  error?: string;
  discovery?: OidcDiscovery;
}

// External VictoriaMetrics READ backend (v0.9.1150, Faz 1). When
// enabled, the metric discovery/query surfaces (catalogue + picker,
// Explore, dashboard metric panels, MCP query_metric, label values,
// attribute keys) read VM over its Prometheus-compatible API instead of
// ClickHouse. Span-derived surfaces and the fixed-name internal readers
// (hosts / infra / JVM / db capacity) stay on ClickHouse.
//
// Tempo secret contract: the token never round-trips (hasToken is the
// stored indicator) and an empty `token` on PUT preserves the stored one,
// so toggling Enabled does not require retyping it.
//
// No basic auth: VM itself has none, and bearer covers the vmauth /
// ingress-JWT deployments operators actually run.
export type VMAuthType = '' | 'none' | 'bearer';
//
// The two v0.9.1164 knobs shape QUERIES rather than the connection:
//
//	rateWindowFloorS — overrides the 300s rate/last lookbehind floor. 0 (or
//	  absent, since the backend omits it) = "use the default". Never applies
//	  to increase() or the histogram heatmap: those windows are totals, and
//	  widening a total multiplies the number.
//	allowUnfilteredPercentiles — lifts the bucket-scan guard. ABSENT/false is
//	  the PROTECTED state, so an old snapshot shape reads as guarded.
export interface VMSnapshot {
  enabled: boolean;
  baseUrl: string;
  authType?: VMAuthType;
  hasToken: boolean;
  // v0.10.292 — çift yazım (VM tek metrik deposu Dilim 1a).
  writeUrl?: string;
  writeEnabled?: boolean;
  insecureSkipVerify?: boolean;
  rateWindowFloorS?: number;
  allowUnfilteredPercentiles?: boolean;
  // v0.10.273 — token referansı (`env:NAME` | `file:/path`); görünür, secret değil.
  tokenRef?: string;
  tokenResolved?: boolean;
  tokenError?: string;
  // v0.10.948 — etiket eşlemesi tam tur (secret değil; vmetrics.Snapshot.LabelMap).
  labelMap?: VMLabelMap;
  // v0.10.1422 — Coremetry'nin KENDİ metrikleri bu VM'e (vmetrics/selfmetrics.go).
  selfMetrics?: VMSelfMetricsMode;
  selfMetricsActive?: boolean;
  selfMetricsReason?: string;
  /** Cevabı veren POD'un dışa aktarım durumu (selfobs.VMExportStatus). */
  selfMetricsStatus?: VMSelfMetricsStatus;
}
// v0.10.1422 — '' gelmez (sunucu boşu "auto"ya çevirir); auto = okuma açık + hedef varken.
export type VMSelfMetricsMode = 'auto' | 'on' | 'off';
export interface VMSelfMetricsStatus {
  running: boolean;
  active: boolean;
  /** Unix ms. */
  lastOkAt?: number;
  lastError?: string;
  lastErrorAt?: number;
  exported: number;
  failed: number;
  skipped?: number;
  gatedDrops?: number;
}
// VMLabelMap — v0.10.948: rol → VM etiket adı (vmetrics.LabelMap aynası).
// Boş alan = konvansiyon (service_name) / canlı keşif. Adlar MetricsQL
// dilbilgisinde ([a-zA-Z_][a-zA-Z0-9_]*); noktalı ad sunucuda 400.
export interface VMLabelMap {
  service?: string;
  env?: string;
  cluster?: string;
  namespace?: string;
  pod?: string;
  version?: string;
}
export interface VMSettingsInput {
  enabled: boolean;
  baseUrl: string;
  authType?: VMAuthType;
  token?: string;
  tokenRef?: string;
  insecureSkipVerify?: boolean;
  // Sent on every PUT, unlike `token`: 0 and false are MEANINGFUL values
  // here ("default floor", "guard on"), so there is no preserve-on-empty
  // rule to respect — omitting them would silently reset, which is exactly
  // what the string-state form prevents (see vmForm.ts).
  rateWindowFloorS?: number;
  allowUnfilteredPercentiles?: boolean;
  // v0.10.292 — çift yazım alanları (boş writeUrl = baseUrl'e yaz).
  writeUrl?: string;
  writeEnabled?: boolean;
  // v0.10.948 — İŞARETÇİ sözleşme (vmetrics_handlers.go): alan yoksa saklı
  // eşleme korunur, `{}`/boş alan = temizle. Form artık altısını da bilir ve
  // her kayıtta tam nesneyi yollar.
  labelMap?: VMLabelMap;
  // v0.10.1422 — İŞARETÇİ sözleşme: alan yoksa saklı mod korunur.
  selfMetrics?: VMSelfMetricsMode;
}
// A failed probe answers HTTP 200 with ok:false — a connection failure is
// a successful ANSWER to "is this URL right?", not a request error.
export interface VMTestResult {
  ok: boolean;
  error?: string;
}

// ── Oracle hata tablosu dış kaynakları (v0.10.580, internal/oracle) ──
// Go aynası: oracle.SourceConfig / SourceSnapshot / Snapshot / Settings /
// TestResult / SourceStatus. AŞAMA 1: yalnız datasource tanımı, credential
// ve bağlantı testi — poller / metrik yazımı / Problem üretimi Aşama 2-3'te
// (audit: docs/audit/oracle-error-log-2026-09-09.md §7).
//
// Şifre sözleşmesi (v0.10.224 operatör kararı, eski Influx token'ından
// devralındı): düz şifre saklanır ama GET ASLA geri vermez (hasPassword rozeti),
// boş girdi saklıyı KORUR; alternatif REFERANS `env:NAME` | `file:/path`
// (passwordRef) — bir referans secret DEĞİLDİR, GET aynen döndürür.
/** oracle.SourceConfig — PUT gövdesi elemanı; id sunucu sahipli ("o-"+8 hex).
 *  Bağlantı İKİ biçimden biri: ya tek parça `dsn` ya host+port+serviceName
 *  üçlüsü — ikisi birden sunucuda reddedilir. */
/** v0.10.999 — Oracle özne kapsamı (GET /api/settings/oracle/{id}/subject-coverage;
 *  internal/oracle/coverage.go): satırların ne kadarı bir servise bağlanıyor,
 *  bağlanmayan NEDEN bağlanmıyor. */
export type OracleCoverageReason = 'dead_service' | 'multi_service' | 'unconfirmed' | 'no_operation' | 'no_trace_id' | 'trace_not_found';
export interface OracleCoverageOp {
  operation: string;
  rows: number;
  withTrace: number;
  status: 'learned' | 'pod' | 'unresolved';
  reason?: OracleCoverageReason;
  service?: string;
  /** Harita girdisinin oyları "isabet/toplam". */
  votes?: string;
  instance?: string;
  /** instance bir pod adı biçiminde mi (host adı değil). */
  podLike?: boolean;
  host?: string;
  /** v0.10.1000 — bu operasyonun fonksiyon kodundan servise bağlanan satırları
   *  ve en çok bağlandıkları servis. */
  fnRows?: number;
  fnService?: string;
}
export interface OracleSubjectCoverage {
  sourceId: string;
  sourceName: string;
  hours: number;
  rowsTotal: number;
  /** Sınıflanan (en çok satırlı ≤200) operasyonların satırları. */
  rowsListed: number;
  rowsResolved: number;
  rowsLearned: number;
  rowsPod: number;
  opsTotal: number;
  opsListed: number;
  opsResolved: number;
  byReason: Partial<Record<OracleCoverageReason, number>>;
  unresolved: OracleCoverageOp[];
  /** false = canlı servis listesi okunamadı; pod basamağı doğrulanamadı. */
  aliveKnown: boolean;
  /** v0.10.1000 — fonksiyon kodu basamağı. fnChecked=false: ölçülmedi
   *  (fnError nedenini söyler). fnSource boş = okuma yolu yok (geniş rollup
   *  da FUNCTION_CODE terfi kolonu da yok). rowsFunctionCode: diğer
   *  basamaklarla bağlanmayan operasyonların fonksiyon kodundan bağlanan
   *  satırları — fnEnabled ise rowsResolved'a DAHİL, değilse potansiyel. */
  fnChecked: boolean;
  fnEnabled: boolean;
  fnSource?: 'rollup' | 'spans' | '';
  rowsFunctionCode: number;
  /** v0.10.1001 — pencerede görülen tekil fonksiyon kodu sayısı; 0 = satırlarda
   *  fonksiyon kodu yok (FUNCTIONCODE kolonu sorgu çıktısında olmalı). */
  fnCodes: number;
  fnError?: string;
  learnedEntries: number;
  generatedAt: number;
}

/** v0.10.1002 — Oracle operasyon adı araması (GET /api/oracle/operations;
 *  internal/api/oracle_operations.go). Komut paleti bununla operasyon adından
 *  trace'e gider: functionCodes span'lerdeki FUNCTION_CODE değerleridir. */
export interface OracleOperationHit {
  operation: string;
  rows: number;
  /** ms */
  lastSeen: number;
  functionCodes: string[];
  /** Hata satırındaki en yeni trace kimliği (varsa). */
  lastTraceId?: string;
  /** Öğrenilmiş op → servis eşlemesi, yalnız onaylıysa. */
  service?: string;
  source?: string;
}
export interface OracleOperationsResponse {
  /** false = etkin Oracle kaynağı yok. */
  enabled: boolean;
  /** Traces süzgecinin anahtar yazımı (prod'un yazdığı: FUNCTION_CODE / function_code). */
  spanAttrKey: string;
  operations: OracleOperationHit[];
}

/** v0.10.1003 — fonksiyon kodu → Oracle operasyon adları sözlüğü (GET
 *  /api/oracle/function-codes). Trace sayfası span'deki FUNCTION_CODE değerini
 *  bununla operasyon adına çevirir. */
export interface OracleFunctionCodesResponse {
  enabled: boolean;
  /** kod → en çok satırlı ≤3 operasyon adı + koda bağlı toplam ad sayısı. */
  codes: Record<string, { ops: string[]; total: number }>;
  truncated?: boolean;
}

/** v0.10.998 — Oracle kaynağı canlıya geçiş önizlemesi (GET
 *  /api/settings/oracle/{id}/live-preview; internal/api/oracle_live_preview.go).
 *  Sayılar gölgede AÇILAN Problem'lerdir: canlı kip bildirimi yalnız açılışta
 *  gönderir, yani bu sayı gidecek bildirim sayısının ölçüsüdür. */
export interface OracleLivePreview {
  sourceId: string;
  sourceName: string;
  mode: 'off' | 'shadow' | 'live';
  opened24h: number;
  opened7d: number;
  critical7d: number;
  /** Küme satırı — kimlik anahtara sabit olduğundan ALT SINIR. */
  clusters7d: number;
  openNow: number;
  top: { subject: string; opened: number }[];
  /** Bildirim türü (kanal / ekip maili "olay türü" süzgeci): anomaly. */
  notifyKind: string;
  channelsEnabled: number;
  channelsAccepting: number;
  channelNames: string[];
  teamMail: boolean;
  openCapPerTick: number;
  generatedAt: number;
}

export interface OracleSource {
  id?: string;
  name: string;
  /** `oracle://kullanıcı:şifre@host:port/servis` — verilirse port ayrıca verilmez. */
  dsn?: string;
  host?: string;
  port?: number;
  serviceName?: string;
  user: string;
  /** Yalnız YENİ değer; boş = saklıyı koru (sourceForSave anahtarı HİÇ koymaz). */
  password?: string;
  /** `env:NAME` | `file:/path` — doluysa saklı şifreye tercih edilir. */
  passwordRef?: string;
  schema: string;
  table: string;
  /** Boş = sunucu varsayılanı ERR_TIMESTAMP / ERR_TYPE. Şema-tablo
   *  gibi bunlar da SQL'e identifier olarak girer (bind edilemez). */
  timestampColumn?: string;
  typeColumn?: string;
  /** Sorguya `AND (…)` olarak girer; `;` `--` `/*` YASAK, ≤500 karakter. */
  extraWhere?: string;
  /** Tip kolonunun değerleri (BIND edilir); boş = ["T"]. */
  typeFilter?: string[];
  /** 1-16, varsayılan 4. */
  maxOpenConns?: number;
  /** 5-120 sn, varsayılan 20. */
  queryTimeoutSec?: number;
  /** 10-3600 sn, varsayılan 60 — poll aralığı (v0.10.601 işçisi). */
  intervalSec?: number;
  /** v0.10.600 — dilimsiz TIMESTAMP'in yorumlandığı IANA dilimi; boş =
   *  Europe/Istanbul. Kolon TIMESTAMP WITH TIME ZONE ise timestampHasZone. */
  timezone?: string;
  timestampHasZone?: boolean;
  /** v0.10.600 — alan → Oracle kolonu geçersiz kılmaları (oracle.DefaultColumns
   *  tabanı); "" = alan tabloda yok. timestamp/type kendi kutularından gelir. */
  columns?: Record<string, string>;
  /** v0.10.843 — SELECT listesi `*` yerine eşlenen kolonlar (zaman + tip +
   *  açık alanlar). Eşlenmeyen kolonlar bu kipte attribute olmaz. */
  selectMappedOnly?: boolean;
  /** v0.10.897 — Problem üretimi: kip (boş = gölge), jenerik kodlar (ikincil ayırt edici), sayılmayan kodlar. */
  problemMode?: 'off' | 'shadow' | 'live';
  genericCodes?: string[];
  ignoreCodes?: string[];
  /** v0.10.1083 — hata serisinin Problem açması için gereken ARDIŞIK 1 dk'lık
   *  ihlal kovası (3-30, boş = 10). */
  dwellMinutes?: number;
  /** v0.10.1000 — satırın fonksiyon kodu span'lerdeki FUNCTION_CODE ile aynı
   *  değerdir: servisi bulunamayan satır o kodu taşıyan span'lerin servisine
   *  bağlanır, eşleme zamanla öğrenilir. v0.10.1001: kod, `code` alanı bir
   *  FUNCTIONCODE kolonuna eşliyse oradan, değilse satırın FUNCTIONCODE
   *  kolonundan (eşlenmeyen kolon = attribute) okunur. */
  functionCodeMatch?: boolean;
  /** v0.10.902 — ÖZEL SQL kipi: poller şema/tablo sorgusu üretmez, customSql'i
   *  salt-okunur sarmalayıcıda koşar (tek SELECT/WITH; bind yok — sorgu kendi
   *  penceresini SYSDATE ile tanımlar). windowMin = sayaç/özet penceresi (dk),
   *  sorgunun INTERVAL'iyle aynı tutulur. Boş kip = tablo. */
  queryMode?: 'table' | 'custom';
  customSql?: string;
  windowMin?: number;
  /** v0.10.1092 — özel SQL kipinde poll başına okunan en çok sayfa (5000
   *  satır/sayfa; boş = 10 → 50k satır, 1–20). Tavan dolarsa pencere kesik. */
  maxPages?: number;
  enabled: boolean;
}
/** oracle.SourceSnapshot — GET görünümü: password MASKELİ, rozet alanları eklidir. */
export interface OracleSourceSnapshot extends OracleSource {
  hasPassword: boolean;
  passwordResolved: boolean;
  passwordError?: string;
}
export interface OracleSnapshot { sources: OracleSourceSnapshot[] }
export interface OracleSettingsInput { sources: OracleSource[] }
/** oracle.TestResult — BAŞARISIZLIK 200 + ok:false ile döner (influx test
 *  ucu sözleşmesi): bağlantının kurulamaması, operatörün sorusuna verilmiş
 *  BAŞARILI bir cevaptır — HTTP hatası değil. */
export interface OracleTestResult {
  ok: boolean;
  error?: string;
  passwordResolved: boolean;
  columns?: string[];
  sample?: Record<string, string>[];
  rowCount: number;
  latencyMs?: number;
  /** Koşan SELECT'in metni (şifre/DSN içermez; yalnız identifier + bind). */
  query?: string;
  /** v0.10.768 — test penceresi (5/15/60 dk), poller'ın koşacağı sorgu + bind
   *  değerleri, sözlükten tam-tarama kanıtı, pencere özeti. */
  windowMin?: number;
  pollQuery?: string;
  pollBinds?: string[];
  scan?: OracleScanCheck;
  summary?: OracleWindowSummary;
  /** v0.10.845 — LONG/LONG RAW kolon ön kontrolü (örnek sorgudan ÖNCE koşar;
   *  hata durumunda da dolu gelir). */
  long?: OracleLongCheck;
  /** v0.10.886 — eşlenen kolonlar tabloda var mı; önekli öneri (APP_ERR_*). */
  mapping?: OracleMappingCheck;
  /** "hata yok + satır yok" açıklaması (tablo kipi geniş pencere / özel kip). */
  hint?: string;
  wideWindow?: boolean;
}
export interface OracleMappingMiss { field: string; column: string; suggest?: string }
export interface OracleMappingCheck {
  checked: boolean; error?: string; present: number; missing: OracleMappingMiss[]; prefix?: string;
  /** v0.10.902 — "query": özel SQL kipinde sorgunun çıktı kolonlarına karşı (sözlük değil). */
  source?: 'query';
}
/** oracle.LongCheck — selected = sorgunun select listesine giren LONG kolonlar;
 *  mappedOnly = kontrolün baktığı kip. checked=false → sözlük okunamadı. */
export interface OracleLongCheck {
  checked: boolean; error?: string; mappedOnly: boolean; columns: string[]; selected: string[];
}
/** oracle.ScanCheck — zaman kolonu indeksli / partition anahtarı mı (ALL_IND_COLUMNS,
 *  ALL_PART_KEY_COLUMNS, ALL_TABLES). checked=false → sözlük okunamadı, hüküm yok. */
export interface OracleScanCheck {
  checked: boolean; error?: string; tsColumn: string; found: boolean;
  indexed: boolean; indexName?: string; partitioned: boolean; partitionKey?: string;
  numRows: number; lastAnalyzed?: string;
  /** v0.10.885 — zaman kolonunun sözlük tipi + pencere bind fonksiyonu. */
  tsType?: string; tsBind?: string;
}
export interface OracleNameCount { name: string; count: number }
/** oracle.WindowSummary — pencerede ne geldi; "servis" = eşleşen trace'te hata veren span'ın servisi (yoksa kök; v0.10.892). */
export interface OracleWindowSummary {
  windowMin: number; rows: number; capped: boolean; mapped: number; noTimestamp: number; badTraceId: number;
  operations: OracleNameCount[]; errorCodes: OracleNameCount[];
  traceIds: number; lookupDone: boolean; lookupError?: string; tracesFound: number; services: OracleNameCount[];
  error?: string;
  /** v0.10.902 — trace listesinden patlatılan satır sayısı (özel SQL kipi). */
  expanded?: number;
  /** v0.10.908 — instance (pod adı) → canlı doğrulanmış servis; ayrık pod sayıları. */
  podServices?: OracleNameCount[];
  podsSeen?: number;
  podsUnmatched?: number;
}
/** oracle.SourceStatus — GET /api/oracle/status satırı. ŞİFRESİZ. Aşama 1'de
 *  poller YOK: "son kontrol" o pod'da koşmuş bağlantı testinin izidir. */
export interface OracleSourceStatus {
  id: string;
  name: string;
  enabled: boolean;
  passwordResolved: boolean;
  passwordError?: string;
  lastCheckAt?: number; // unix ms
  lastCheckOK: boolean;
  lastError?: string;
}
/** oracle.PollStatus — v0.10.601 işçisinin kaynak başına son tiki. */
export interface OraclePollStatus {
  sourceId: string;
  name: string;
  watermarkNs: number;
  lastPollAt: number; // unix ms
  nextDueAt: number;  // unix ms
  lastRows: number;
  lastMapped: number;
  lastNoTimestamp: number;
  lastBadTraceId: number;
  /** v0.10.902 — trace listesinden patlatılan satır (özel SQL kipi); lastMapped = yazılan satır. */
  lastExpanded?: number;
  /** v0.10.905 — özel SQL: değişmediği için yeniden yazılmayan satır; patlatma tavanı doldu. */
  lastSkipped?: number;
  expandCapped?: boolean;
  capped?: boolean;
  lastError?: string;
  /** v0.10.1092 — özel SQL: satır tavanı (sayfa = 5000 satır), pencerenin
   *  tamamı okunamadı (satır > tavan), eşlenen sıralama kolonları çıktıda
   *  olmadığı için SIRASIZ okundu. Özel kipte capped = truncated || unordered. */
  pages?: number;
  truncated?: boolean;
  unordered?: boolean;
}
/** oracle.WorkerStatusSnapshot — lider pod'un yayınladığı blob. */
export interface OraclePollSnapshot {
  pod: string;
  updatedAt: number; // unix ms
  sources: OraclePollStatus[];
}
export interface OracleStatusPayload {
  sources: OracleSourceStatus[];
  /** v0.10.601 — yok = işçi henüz yayın yapmadı (worker lideri koşmuyor olabilir). */
  poll?: OraclePollSnapshot;
  generatedAt: number; // unix ms
}

// Azure DevOps Server / TFS connection (v0.9.829). Tempo secret
// contract: the PAT never round-trips (hasPat is the stored
// indicator), and an empty `pat` on submit preserves the stored one.
//
// flavor picks the api-version: azure-devops-server → 6.0,
// tfs → 4.1, auto → probe. detectedFlavor/detectedApiVersion
// report what the last successful probe actually spoke; they are
// in-memory on the server and never persisted, so they may be
// absent until someone hits "Test connection".
//
// v0.9.830 — repoPrefixes / branchOrder: the service→repo naming
// convention the source-window fetcher applies. Unlike the PAT these
// are NOT secrets and DO round-trip; the snapshot echoes them
// RESOLVED, i.e. the bundled defaults appear when nothing was saved.
// AICodeContext (v0.9.831) — "Kodu da incele" isteğinin yanıtındaki
// kaynak-kod KÜNYESİ. Kodun KENDİSİ burada YOKTUR ve olmamalıdır:
// kaynak modele gider, tarayıcıya değil. Buradaki alanlar yalnız
// cevabın altındaki kaynak satırını ("core-service / release,
// 2 dosya") ve kod bulunamadığında gösterilen dürüst notu besler.
//
// files boş + reason dolu = kod okunamadı; UI bunu cevabın BAŞINDA
// tek satır olarak söyler, çünkü "kodu da incele" kutusunu işaretleyip
// kodsuz bir cevap almak sessizce yanıltıcıdır.
export interface AICodeContext {
  repo?: string;
  branch?: string;
  /** 'pin' = service_metadata.repository, 'convention' = önek/ek soyma. */
  source?: string;
  files?: { path: string; fromLine: number; toLine: number; line?: number;
    /** v0.10.353 — pencerenin gerçek deposu ve DevOps dosya+satır linki (varsa). */
    repo?: string; url?: string;
    /** v0.10.1330 — operasyon yolunda pencere türü: giriş metodu | çağrılan yönetici metodu. */
    kind?: 'operation' | 'callee'
    /** v0.10.2683 — yığında uygulama çerçevesi yok; desen aramasıyla bulunan OLASI yer (line = aranan çağrı). */
    | 'pattern' }[];
  reason?: string;
  /** Tarayıcıda açılabilir depo linki — depo bir TAHMİN olabilir, operatör
   *  onu ancak bakarak doğrulayabilir (v0.10.60). */
  browseUrl?: string;
  /** v0.10.1044 — kod ÇALIŞAN SÜRÜMÜN commit'inden okunduysa o sürüm ve
   *  commit; yoksa kod `branch`'in ucundan (sürüm bulunamadıysa neden `reason`'da). */
  version?: string;
  commit?: string;
  /** v0.10.1330 — stack yokken kod trace'in ANA operasyonundan arandıysa:
   *  operasyon kodu, kaynağı, OKUNMAYAN diğer operasyonlar ve aramanın hâli
   *  ('off' = Code Search kapalı). `source` bu yolda 'operation'. */
  operation?: string;
  /** v0.10.1349 — + 'log' (trace'in kendi log kaydı, kesin) ve 'function-code'
   *  (kesin kaynak yok; FUNCTION_CODE sözlüğünden ADAY — kesin DEĞİL). */
  operationSource?: 'oracle' | 'span' | 'log' | 'function-code';
  otherOperations?: string[];
  /** v0.10.1349 — + 'none' = ne kesin operasyon ne fonksiyon kodu adayı var. */
  operationLookup?: 'ok' | 'off' | 'failed' | 'none';
  /** v0.10.1349 — fonksiyon kodu sözlüğünden DENENEN aday operasyonlar (≤2). */
  operationCandidates?: string[];
}

export type DevOpsFlavor = 'auto' | 'azure-devops-server' | 'tfs';
export interface DevOpsSnapshot {
  baseUrl: string;
  collection?: string;
  project?: string;
  username?: string;
  hasPat: boolean;
  flavor?: DevOpsFlavor;
  insecureSkipVerify?: boolean;
  detectedFlavor?: DevOpsFlavor;
  detectedApiVersion?: string;
  repoPrefixes?: string[];
  branchOrder?: string[];
  versionRef?: string; // v0.10.590 — tags/{version} | heads/…/{version}
  /** Organizasyon geneli kod araması açık mı (v0.10.75). */
  codeSearch?: boolean;
  /** v0.10.112 — uygulama paket önekleri; kod çekicisi bunları kurum-içi
   *  çerçeve frame'lerinden ÖNCE dener. Boş = eski davranış. */
  appPrefixes?: string[];
  /** v0.10.112 — deneme tavanı (dosya çekimi); 0/yok = varsayılan. */
  codeLookupLimit?: number;
  /** v0.10.353 — organizasyon geneli kod araması tavanı (frame / hata-kodu); 0/yok = varsayılan 6. */
  codeSearchLimit?: number;
  /** Yürürlükteki tavan (varsayılan dahil) — kutu boşken de gösterilir. */
  effectiveLookupLimit?: number;
  /** v0.10.1038 — modele giden kodun karakter (rune) tavanı; 0/yok = varsayılan 10000. */
  codeBudgetRunes?: number;
  /** v0.10.1038 — yürürlükteki kod bütçesi (varsayılan ve 2000–20000 sıkıştırması dahil). */
  effectiveCodeBudgetRunes?: number;
}
export interface DevOpsSettingsInput {
  baseUrl: string;
  collection?: string;
  project?: string;
  username?: string;
  pat?: string;
  flavor?: DevOpsFlavor;
  insecureSkipVerify?: boolean;
  repoPrefixes?: string[];
  branchOrder?: string[];
  versionRef?: string; // v0.10.590 — tags/{version} | heads/…/{version}
  appPrefixes?: string[];
  codeLookupLimit?: number;
  /** v0.10.1038 — 0 = varsayılan (10000); sunucu 2000–20000'e sıkıştırır. */
  codeBudgetRunes?: number;
}
// SchemaCatalogSummary (v0.10.115) — uygulama DB şema kataloğu anlık
// görüntüsünün ÖZETİ; kolon içeriği tarayıcıya dönmez. snapshotSql
// flavor → operatörün kendi tarafında koşturacağı salt-okunur SELECT.
export interface SchemaCatalogSummary {
  tables: number;
  columns: number;
  /** unix ms; 0 = hiç yüklenmedi */
  importedAt: number;
  source?: string;
  flavor?: string;
  snapshotSql: Record<string, string>;
}
export interface SchemaCatalogImportInput {
  csv: string;
  source?: string;
  flavor?: string;
}
// DevOpsResolveStep / DevOpsResolveDryRun (v0.9.1242) — "çözümü dene".
//
// Konvansiyonu (önek, branş sırası, proje) test etmenin tek yolu, stack
// taşıyan gerçek bir exception bulup "Kodu da incele"yi tıklamak ve TAM
// BİR LLM turu ödemekti. Bu uç aynı zinciri sağlayıcıya hiç uğramadan
// koşar ve her adımın sonucunu ayrı ayrı döner.
//
// `steps` SIRALI ve zincir nerede durduysa orada biter: koşmamış bir
// adım listede YOKTUR (kırmızı gösterilmez — olmayan bir arıza olurdu).
// `detail` her iki hâlde de dolu: yeşilde ne bulunduğu, kırmızıda
// nedeni. `fileCount` ağaçtaki dosya sayısı; dosya ADLARI dönmez.
export interface DevOpsResolveStep {
  /** connection | pin | repo | project | branch | tree */
  key: string;
  label: string;
  ok: boolean;
  detail: string;
  /** DevOps'a sorulmadan türetildi — doğrulanmış DEĞİL (v0.10.58). */
  derived?: boolean;
}
export interface DevOpsResolveDryRun {
  service: string;
  /** Zincirin TAMAMI yürüdü mü (ağaç dahil). */
  ok: boolean;
  steps: DevOpsResolveStep[];
  repo?: string;
  project?: string;
  branch?: string;
  /** 'pin' = katalogdaki Repository, 'convention' = önek/ek soyma. */
  source?: string;
  fileCount?: number;
}

// StackFrameLink / StackFramesResult (v0.10.581) — exception stack
// trace'inin TIKLANABİLİR hâli.
//
// Ayrıştırma KANONİK olarak Go tarafında (internal/stackparse): bir
// Java/Go/.NET stack'ini frame'lere bölmek dil başına ayrı bir gramer
// ve iki ayrı uygulama iki ayrı doğruluk demek. Bu yüzden frontend
// stack'i HAM gönderir ve sunucudan künye alır — TS'te ikinci bir
// FRAME_RE açılmaz (`lib/codeQuote.ts`teki desen AI markdown'ına
// aittir, bu yüzeye DEĞİL).
//
// `lineIndex` gönderilen stack'in `\n` ile bölünmüş 0-TABANLI satır
// indeksi. Süsleme buna göre yapılır, metin eşleştirmesine göre değil:
// aynı frame bir stack'te ("Caused by:" zincirleri) birden çok kez
// geçebilir ve metinden eşleştirme hepsini birden boyardı.
//
// Kod GÖVDESİ dönmez — yalnız künye + `url`. Snippet operatör kararıyla
// kapsam dışı.
export interface StackFrameLink {
  /** Gönderilen stack'in 0-tabanlı satır indeksi. */
  lineIndex: number;
  class: string;
  method: string;
  file: string;
  line: number;
  /** Uygulama kodu mu (true) yoksa kütüphane/framework mü (false). */
  isApp: boolean;
  /** Uygulama-yakınlık kademesi; küçük = daha yakın. */
  tier: number;
  /** DevOps'ta dosya+satır bağlantısı. Yoksa link ÇİZİLMEZ. */
  url?: string;
  /** url yoksa NEDEN yok (hover'da gösterilir). */
  reason?: string;
}

export interface StackFramesResult {
  /** false = DevOps ayarlanmamış → yüzey bugünkü düz metinde kalır. */
  configured: boolean;
  repo?: string;
  project?: string;
  branch?: string;
  /** 'pin' = katalog pini, 'convention' = ad konvansiyonu (TAHMİN). */
  repoSource?: 'pin' | 'convention';
  /**
   * Link ÜRETİLDİYSE DAİMA dolu: linkin işaret ettiği branş, exception'ın
   * koştuğu sürümle aynı olmayabilir. Bölümün ÜSTÜNDE bir kez gösterilir.
   */
  revisionWarning: string;
  // v0.10.590 — olay anındaki sürümün VCS'e bağlanması. verified=true ise
  // bağlantılar ve dosya yolu o commit'ten (GC<sha>); false ise branş ucu ve
  // uyarı kalır, note nedenini söyler (ör. "tags/release.X bulunamadı").
  revision?: { version: string; ref?: string; sha?: string; verified: boolean; note?: string };
  frames: StackFrameLink[];
}

// Kod yeri (2026-12-30) — Go: internal/api/code_origin.go. Dosya, satır ve
// sürüm gönderilmez: sunucu onları kayıtlı span'den okur.
export interface CodeLinkInput { traceId: string; spanId: string }
/** Kodun line. satırı ve ±1 komşusu; from ilk satırın numarası. */
export interface CodeLinkCode { from: number; line: number; lines: string[] }
export interface CodeLinkResult {
  /** devops.CodeOutcome; 'ok' iken url dolu. */
  outcome: string;
  url: string;
  path: string;
  repo: string;
  branch: string;
  /** Boş = çalışan sürüm bilinmiyor. */
  version: string;
  /** Dolu = bağlantı o sürümün commit'ine; boş = dalın son hâline gider. */
  commit: string;
  /** Dosyanın tam yolu doğrulanamadı, başka bir dosya olabilir. */
  uncertain: boolean;
  /** Depo eksik okundu, dosyaların tamamına bakılmadı. */
  capped: boolean;
  reason: string;
  code: CodeLinkCode | null;
  /** code null iken nedeni: devops.NoCode* (line, version, path, denied, read). */
  noCode: string;
}
/** likely = uygulama öneki ayarlı ama hiçbir çerçeve tutmadı. */
export interface StackOriginResult { frame: { class: string; method: string; file: string; line: number; likely: boolean } | null }

export interface DevOpsTestResult {
  ok: boolean;
  detectedFlavor?: DevOpsFlavor;
  apiVersion?: string;
  projectCount: number;
  // True when a project name was supplied and the project lookup
  // actually ran — so the UI can say what it verified rather than
  // implying more than it checked.
  projectChecked?: boolean;
  error?: string;
}

// Thanos multi-cluster config (v0.8.577, audit: docs/audit/
// thanos-multicluster-metrics-audit.md). Snapshot masks tokens
// per cluster (hasToken); input's empty token preserves the
// stored one server-side, matched by cluster NAME. name is the
// APM join key — must equal the k8s.cluster.name /
// openshift.cluster.name value spans report.
export type ThanosAuthType = 'none' | 'bearer';
export interface ThanosClusterSnapshot {
  /** v0.10.128 — opaque, immutable; entity hierarchy root (server-owned). */
  id?: string;
  name: string;
  url: string;
  /** v0.10.128 — external label binding series to this cluster on a shared querier; empty = no matcher. */
  thanosLabelName?: string;
  thanosLabelValue?: string;
  /** v0.10.128 — value of the span `cluster` column for this cluster; empty = name. v0.10.139: listenin ilki. */
  spanClusterValue?: string;
  /** v0.10.139 — tüm span cluster değerleri (bir değer aynı anda tek kayda; sunucu reddeder). */
  spanClusterValues?: string[];
  /** v0.10.139 — 'auto' (algılandı) | 'manual' | undefined (eski kayıt). */
  thanosLabelSource?: 'auto' | 'manual';
  thanosLabelDetectedAt?: number;
  labelCheck?: ThanosLabelCheck;
  authType?: ThanosAuthType;
  hasToken: boolean;
  // v0.10.272 — token referansı (`env:NAME` | `file:/path`); görünür, secret değil.
  tokenRef?: string;
  tokenResolved?: boolean;
  tokenError?: string;
  namespaceFilter?: string;
  insecureSkipVerify?: boolean;
  enabled: boolean;
  /** v0.10.956 — Rollouts v2 P1.3: Kubernetes API server adresleri (Argo `dest_server`), sunucuda kanonik
   *  (küçük harf, sondaki / yok, port yoksa :6443). Yeni sunucu hep dizi basar; eski sunucu göndermez. */
  apiServerUrls?: string[];
  /** v0.10.956 — Argo uygulama adının cluster son eki (tek; cluster'lar arası tekil, harf duyarsız). */
  argoSuffix?: string;
  /** v0.10.956 — aktif-aktif çift anahtarı (serbest metin). */
  pairGroup?: string;
  /** Kubernetes / OpenShift API erişimi (adres: apiServerUrls[0]). Yeni sunucu `kubeApiEnabled`'ı hep basar;
   *  yokluğu = yanıtı eski pod verdi. Token hiç gelmez, yalnız var/yok. */
  kubeApiEnabled?: boolean;
  kubeApiHasToken?: boolean;
  kubeApiTokenRef?: string;
  kubeApiTokenResolved?: boolean;
  kubeApiTokenError?: string;
  kubeApiCaCert?: string;
  kubeApiInsecure?: boolean;
}
export interface ThanosSnapshot {
  clusters: ThanosClusterSnapshot[];
}
export interface ThanosClusterInput {
  id?: string;
  name: string;
  url: string;
  thanosLabelName?: string;
  thanosLabelValue?: string;
  spanClusterValue?: string;
  spanClusterValues?: string[];
  /** göndermeyince sunucu saklı kaynağı korur; etiket elle değişirse 'manual'a düşer. */
  thanosLabelSource?: 'auto' | 'manual';
  authType?: ThanosAuthType;
  token?: string;
  tokenRef?: string;
  namespaceFilter?: string;
  insecureSkipVerify?: boolean;
  enabled: boolean;
  /** v0.10.956 — ANAHTAR VARSA (boş dizi dahil) gövde yetkilidir: [] ve '' temizler. Anahtarı göndermeyen
   *  gövdede sunucu saklı listeyi ve boş metinlerin saklı değerini korur, dolu metni uygular
   *  (thanos.ReconcileClusterSettings) — eski istemci ve eski pod'dan yüklenmiş ClustersTab satırı. */
  apiServerUrls?: string[];
  argoSuffix?: string;
  pairGroup?: string;
  /** ANAHTAR VARSA kubeApi* alanlarında gövde yetkilidir (boş = temizle); yoksa sunucu saklı değerleri korur.
   *  Boş token her durumda saklıyı korur; silmek `kubeApiClearToken: true`. */
  kubeApiEnabled?: boolean;
  kubeApiToken?: string;
  kubeApiClearToken?: boolean;
  kubeApiTokenRef?: string;
  kubeApiCaCert?: string;
  kubeApiInsecure?: boolean;
}
/** POST /api/settings/clusters/kube-api-test (cluster_kubeapi_test_route.go). Boş token = saklı, yalnız url kayıtlıysa. */
export interface ClusterKubeApiTestInput {
  id: string;
  url: string;
  token: string;
  tokenRef: string;
  caCert: string;
  insecure: boolean;
}
export interface ClusterKubeApiTestResult {
  access: { resource: string; ok: boolean; status?: number; error?: string; errorCode?: KubeErrorCode }[];
  error?: string; errorCode?: KubeErrorCode; status?: number;
}
/** Mirrors api.probeClusterSource (thanos_identity.go, v0.10.128). */
export interface ThanosClusterProbe {
  cluster: string;
  name: string;
  label: string;
  value: string;
  series: number;
  ok: boolean;
  error?: string;
  labelSource?: 'auto' | 'manual';
  /** v0.10.140 — etiket boşken test anında algılanan öneri (yazılmaz). */
  detected?: ThanosLabelDetection;
}
/** thanos.Detection (v0.10.140) */
export interface ThanosLabelDetection {
  label: string;
  value: string;
  ambiguous: boolean;
  candidates?: Record<string, string[]>;
  series: number;
}
export interface ThanosDetectResponse {
  cluster: string;
  name: string;
  applied: boolean;
  detection?: ThanosLabelDetection;
  error?: string;
}
/** chstore.SeenClusterValue + sahip (v0.10.141). */
export interface ThanosSpanClusterRow {
  value: string;
  spans: number;
  firstSeen: string;
  lastSeen: string;
  ownerId?: string;
  ownerName?: string;
}
export interface ThanosSpanClustersResponse {
  rows: ThanosSpanClusterRow[];
  unmapped: number;
  source: string;
  since: string;
}
export interface ThanosAssignSpanClusterResponse {
  ok: boolean;
  conflict?: boolean;
  ownerId?: string;
  ownerName?: string;
  error?: string;
  clusterId?: string;
  clusterName?: string;
  values?: string[];
  backfill?: string;
}
/** thanos.LabelCheck (v0.10.140) — periyodik doğrulama. */
export interface ThanosLabelCheck { ok: boolean; series: number; checkedAt: string; error?: string }
export interface ThanosSettingsInput {
  clusters: ThanosClusterInput[];
}

// ── v0.10.1306 — PromQL konsolu range cevabı (/metrics PromQL sekmesi, src=thanos) ──
/** v0.10.1306 — Prometheus range matrisinin tek serisi: values [unixSaniye, "değer"]. */
export interface PromMatrixSample {
  metric: Record<string, string>;
  values: [number, string][];
}
/** v0.10.1306 — api.promqlQueryMeta (promql_console_handlers.go). step/requestedStep saniye. */
export interface PromQLConsoleMeta {
  clusterId: string;
  effectiveQuery: string;
  step?: number;
  stepRaised: boolean;
  requestedStep?: number;
  series: number;
  totalSeries: number;
  truncated: boolean;
  durationMs: number;
}
/** v0.10.1306 — api.promqlQueryResponse: GET|POST /api/promql/query_range (editor+). */
export interface PromQLConsoleResponse {
  status: string;
  data: { resultType: string; result: PromMatrixSample[] | null };
  warnings?: string[];
  infos?: string[];
  meta: PromQLConsoleMeta;
}
// ── /v0.10.1306 ──

// One (cluster, namespace, pod) sample from a remote cluster's
// Thanos Querier. CPU is CORES (not the 0-1 ratio HostRow uses);
// pct fields are 0/absent when the cluster doesn't expose
// kube-state-metrics limits (HostRow.MemPct "0 = unknown"
// contract).
export interface ClusterPodRow {
  cluster: string;
  namespace: string;
  pod: string;
  cpuCores: number;
  memBytes: number;
  cpuPct?: number;
  memPct?: number;
  // v0.8.580 — request-based axis (provisioning accuracy); can
  // exceed 100 by design (overshoot IS the signal). Absent =
  // requests not exposed on the cluster.
  cpuPctOfReq?: number;
  memPctOfReq?: number;
  // v0.9.3 — raw limit/request values for threshold reference
  // lines (absolute cores/bytes; absent = unknown).
  cpuLimitCores?: number;
  memLimitBytes?: number;
  cpuRequestCores?: number;
  memRequestBytes?: number;
  // v0.9.10 — pod network rate (cAdvisor; absent = not exposed).
  netInBps?: number;
  netOutBps?: number;
  // v0.9.12 — Coremetry service match (host_name = pod bridge);
  // absent = uninstrumented / infra pod / ambiguous.
  service?: string;
  // v0.9.37 (B4) — faz + restart (best-effort; absent = kube-state yok).
  phase?: string;
  restarts?: number;
  // v0.9.371 — restart SERİSİ yok (KSM yok / 1000-seri parse tavanı):
  // 0 değil BİLİNMİYOR; UI '—' çizer. restarts artık gerçek 0'da da gelir.
  restartsUnknown?: boolean;
  // v0.9.1276 (Dynatrace-parite #5) — son sonlanma sebebi
  // (kube_pod_container_status_last_terminated_reason), restart
  // hücresinin yanında rozet. Absent = hiç sonlanmamış YA DA KSM
  // yok — restartsUnknown'dan BAĞIMSIZ best-effort. Çok container'lı
  // pod'da sunucu en kötü sebebi seçer (worseTermReason).
  lastTermReason?: string;
  // v0.10.2176 (Clusters S8) — pod'un node'u (kube_pod_info); yok = bilinmiyor / atanmadı.
  node?: string;
  // v0.10.2182 (Clusters S13) — zamanlanamıyor (probe; yok = false / bilinmiyor).
  unschedulable?: boolean;
  // v0.10.2245 — Ready kolonu (hazır / toplam container). Yalnız
  // namespace-kapsamlı envanterde gelir; containers yok = bilinmiyor.
  readyContainers?: number;
  containers?: number;
  // v0.10.2622 — hazır olma süresi, saniye (kube_pod_status_ready_time −
  // kube_pod_start_time; doğrudan metrik). Yok = bilinmiyor / restart etmiş.
  readySeconds?: number;
}
// v0.9.3 — multi-pod trend serisi (top-10, sunucu keser).
export interface ClusterPodSeriesTrend {
  pod: string;
  trend: ClusterPodTrendPoint[];
}
export interface ClusterPodsTrendResponse {
  cluster: string;
  namespace: string;
  pods: ClusterPodSeriesTrend[] | null;
  totalPods: number;
}
// Minute-bucket trend point (HostTrendPoint bucket contract:
// unix SECONDS on minute boundaries).
export interface ClusterPodTrendPoint {
  bucket: number;
  cpuCores: number;
  memBytes: number;
}
export interface ClusterPodsResponse {
  cluster: string;
  pods: ClusterPodRow[] | null;
  count: number;
  // v0.9.369 — sunucu topk(500) tavanına dayandı: liste cluster'ın tamamı
  // değil, istemci süzmesi "yok" sonucunu kanıtlamaz.
  truncated?: boolean;
}
// v0.8.583 — node CPU/memory (dar kapsam). node = kube_node_info
// eşleşirse gerçek ad, yoksa instance (ip:port). Pct'ler kendi
// paydalarına oran; cpuPct çekirdek sayısı best-effort'una bağlı
// (0/absent = bilinmiyor).
export interface ClusterNodeRow {
  cluster: string;
  node: string;
  cpuCores: number;
  memBytes: number;
  cpuPct?: number;
  memPct?: number;
  // v0.9.32 — node rolü (master/control-plane/worker); heatmap dot
  // rengi. B4'te kube_node_role/labels'tan doldurulur, o gelene dek
  // absent (nötr dot).
  role?: string;
  // v0.9.10 — node network rate (node-exporter; absent = not exposed).
  netInBps?: number;
  netOutBps?: number;
  // Node başına çalışan pod sayısı (cAdvisor, yedek kube_pod_info;
  // cluster namespace filtresine tabi). Yok = ölçülemedi; 0 gerçek değer.
  pods?: number;
  // v0.10.2168 (Clusters S3) — kapasite ailesi (node_capacity.go); hepsi
  // best-effort, absent = bilinmiyor. cpuPct / memPct paydası DEĞİŞMEDİ.
  cpuCapacityCores?: number;
  memCapacityBytes?: number;
  podCapacity?: number;
  cpuAllocatableCores?: number;
  memAllocatableBytes?: number;
  cpuRequestCores?: number;
  memRequestBytes?: number;
  cpuLimitCores?: number;
  memLimitBytes?: number;
  /** Ready koşulu; absent = KSM koşul serisi yok. */
  ready?: 'true' | 'false' | 'unknown';
  /** Etkin baskı koşulları (MemoryPressure / DiskPressure / PIDPressure). */
  pressure?: string[];
  kubeletVersion?: string;
  osImage?: string;
  kernelVersion?: string;
  containerRuntime?: string;
  // v0.10.2182 (Clusters S13) — probe'lu; yok = seri yok.
  /** `/` ya da `/sysroot`un dolu olanının kullanılan yüzdesi. */
  diskUsedPct?: number;
  /** "key=value:effect" */
  taints?: string[];
  createdUnix?: number;
  /** v0.10.2566 — cordon (kube_node_spec_unschedulable == 1); yok = zamanlanabilir ya da seri yok. */
  unschedulable?: boolean;
}
// GET /api/clusters/nodes/top-pods (thanos.NodeTopPods): CPU'da ya da bellekte
// ilk 5'e giren pod'lar. null = ölçülemedi; sınır null = yok (limitsFailed değilse).
export interface NodePodUsage {
  namespace: string;
  pod: string;
  /** Cluster pod listesiyle aynı eşleme; yok = eşlenemedi. */
  service?: string;
  cpuCores: number | null;
  memBytes: number | null;
  cpuLimitCores: number | null;
  memLimitBytes: number | null;
  /** Sınır yalnız bazı konteynerlerde tanımlı: podun sınırı değil. */
  cpuLimitPartial?: boolean;
  memLimitPartial?: boolean;
}
export interface NodeTopPods {
  pods: NodePodUsage[];
  measured: number;
  cpuFailed?: boolean;
  memFailed?: boolean;
  limitsFailed?: boolean;
}
// GET /api/clusters/nodes/disk (thanos.NodeDisk): kök disk, kullanılan yüzde.
// recent = sayfanın aralığından bağımsız son 6 saat, 5 dk adım.
export interface NodeDisk {
  sizeBytes?: number;
  freeBytes?: number;
  trend: { bucket: number; value: number }[];
  recent: { bucket: number; value: number }[];
  sizeFailed?: boolean;
  trendFailed?: boolean;
  recentFailed?: boolean;
}
export interface ClusterNodesResponse {
  cluster: string;
  nodes: ClusterNodeRow[] | null;
  count: number;
}
// v0.8.588 — namespace rollup satırı (ayrı sorgudan; pod topk
// kesmesinden bağımsız TAM toplamlar).
export interface ClusterNamespaceRow {
  cluster: string;
  namespace: string;
  pods?: number;
  cpuCores: number;
  memBytes: number;
  // v0.9.37 (B4) — restart toplamı + failing pod (best-effort).
  restarts?: number;
  failing?: number;
}
/** /api/clusters/namespace-search (nsSearchResult) — bütün cluster'larda namespace. */
export interface ClusterNamespaceMatch { cluster: string; namespace: string; pods: number }
export interface ClusterNamespaceSearch {
  rows: ClusterNamespaceMatch[];
  /** Kesimden önceki eşleşme sayısı. */
  total: number;
  /** Envanteri okunamayan ya da eksik cluster'lar. */
  unread: string[];
}
export interface ClusterNamespacesResponse {
  cluster: string;
  namespaces: ClusterNamespaceRow[] | null;
  count: number;
}
// v0.8.587 — genel görünüm kartı (skaler özet; alanlar best-effort:
// tenancy-kısıtlı token'da node alanları 0/absent kalabilir).
export interface ClusterSummary {
  cluster: string;
  nodes?: number;
  pods?: number;
  cpuUsedCores?: number;
  memUsedBytes?: number;
  netInBps?: number;
  netOutBps?: number;
  // v0.9.30 (design handoff B1) — kapasite (%), pod-fazı (donut),
  // firing-alert sayısı. Best-effort: yoksa alan absent, UI gizler.
  cpuCapacityCores?: number;
  memCapacityBytes?: number;
  podsRunning?: number;
  podsPending?: number;
  podsFailed?: number;
  alertsCritical?: number;
  alertsWarning?: number;
  /** v0.10.912 (parite #6 dilim 4 Karar 2) — "kaç gün kaldı" (son 7 gün, Thanos). */
  cpuForecast?: CapacityForecastDays;
  memForecast?: CapacityForecastDays;
  /** v0.10.2566 — cordon'lu / taint'li node sayısı (rutin control-plane rol taint'i hariç). */
  nodesCordoned?: number;
  nodesTainted?: number;
}

/** v0.10.2185 — /api/clusters/fleet-summary: tüm kartlar tek yanıtta (sunucu
 *  anlık görüntüsü). Kayıt `error` taşıyorsa kart "yanıt vermiyor". */
export interface ClusterFleetSummary {
  generated_at: string;
  refresh_seconds: number;
  clusters: { name: string; summary?: ClusterSummary; error?: string }[];
}

/** api.CapacityForecastDays — kapasite projeksiyonu (gün). */
export interface CapacityForecastDays {
  status: 'ok' | 'at_limit' | 'none';
  days?: number; loDays?: number; hiDays?: number; hiOpen?: boolean; wide?: boolean;
  r2?: number; points: number; stepMin?: number; windowDays: number; reason?: string; reasonMsg?: StdMsg;
}
// v0.9.23 — namespace içi iş yükü rollup satırı (Deployment/STS/DS;
// "(unassigned)" = eşlenemeyen pod'lar). podNames pod tablosunun
// ?deployment= süzgecinin üyelik kaynağı.
export interface ClusterDeploymentRow {
  cluster: string;
  namespace: string;
  deployment: string;
  pods: number;
  cpuCores: number;
  memBytes: number;
  podNames: string[];
  // v0.9.39 — KSM replicas/status (best-effort; status boş = aile yok,
  // ready/desired yalnız status doluyken anlamlı).
  desiredReplicas: number;
  readyReplicas: number;
  status?: string;
  // v0.10.2176 (Clusters S8) — iş yükü türü (owner zinciri); yok = ad sezgiseli.
  kind?: string;
  // v0.10.2191 — iş yükünün servisi (sunucu entity çözümü); yok = eşleşme yok.
  service?: string;
}
export interface ClusterDeploymentsResponse {
  cluster: string;
  namespace: string;
  deployments: ClusterDeploymentRow[] | null;
  count: number;
}
// v0.10.2176 (Clusters S8) — /api/clusters/namespaces/detail `summary`:
// namespace detayının anlık alanları (hepsi best-effort; yok = bilinmiyor).
export interface ClusterNamespaceSummary {
  cpuRequestCores?: number;
  cpuLimitCores?: number;
  memRequestBytes?: number;
  memLimitBytes?: number;
  restarts24h?: number;
  /** pod → şu anki bekleme sebebi (CrashLoopBackOff, ImagePullBackOff …). */
  waiting?: Record<string, string>;
}
export interface ClusterNamespaceDetailResponse {
  cluster: string;
  namespace: string;
  trend: ClusterPodTrendPoint[] | null;
  summary?: ClusterNamespaceSummary;
}
// v0.9.36 — firing alert (panel). ageSec best-effort (0 = bilinmiyor).
export interface ClusterAlertRow {
  alertName: string;
  severity: string;
  namespace?: string;
  pod?: string;
  ageSec?: number;
}
export interface ClusterAlertsResponse {
  cluster: string;
  alerts: ClusterAlertRow[] | null;
  count: number;
}
// v0.9.50 — deployment-kapsamlı CPU/Mem trendi (Service→Infra §8).
export interface ClusterDeployTrendResponse {
  cluster: string;
  namespace: string;
  deployment: string;
  metric: 'cpu' | 'mem';
  byPod: boolean;
  series: ClusterNamedSeries[] | null;
  // v0.9.539 — kesme ÖNCESİ pod sayısı; yalnız kesme olduğunda gelir.
  // MetricArea "N / M pod" rozetini bununla çizer (operator-reported:
  // "17 pod var ama 7 tane gösteriyor" — kesme sessizdi).
  totalSeries?: number;
}
// v0.9.534 — Service→Infrastructure "Router / HAProxy" (OpenShift router
// backend metrikleri; seri adı = route). kind cache anahtarına girdiği
// için sunucuda üç değere sabitli.
export interface ClusterHaproxyTrendResponse {
  cluster: string;
  namespace: string;
  kind: '2xx' | '5xx' | 'latency';
  series: ClusterNamedSeries[] | null;
}
// v0.9.140/144 — Service→Infrastructure JBoss/JVM JMX (Thanos auto-discovery).
// metric = ham keşfedilmiş ad (jvm_*/jboss_*).
export interface ClusterJMXMetricsResponse {
  cluster: string;
  namespace: string;
  deployment: string;
  metrics: string[];
  /** v0.10.2517 — keşfedilen adların runtimesig RuntimeJVM eşlemesiyle çözülen
   *  heap_used / heap_limit / gc_time kaynakları (runtimesig.ResolveJMX). */
  resolved?: RuntimeResolvedSignal[];
}
export interface ClusterJMXTrendResponse {
  cluster: string;
  namespace: string;
  deployment: string;
  metric: string;
  byPod: boolean;
  series: ClusterNamedSeries[] | null;
  // v0.9.370 — kesme ÖNCESİ toplam seri; series.length'ten büyükse
  // "By pod" top-8'e kesilmiştir ve UI bunu söyler.
  seriesTotal?: number;
}
// v0.9.35 — cluster/per-node kaynak trendi (Overview CPU/Mem area).
export interface ClusterNamedSeries {
  name: string;
  points: { bucket: number; value: number }[];
}
export interface ClusterResourceTrendResponse {
  cluster: string;
  metric: string;
  byNode: boolean;
  series: ClusterNamedSeries[] | null;
}
// v0.9.10 — cluster toplam ağ hızı trendi (Overview throughput).
export interface ClusterNetTrendPoint {
  bucket: number;
  inBps: number;
  outBps: number;
}
export interface ClusterNetworkTrendResponse {
  cluster: string;
  trend: ClusterNetTrendPoint[] | null;
}
export interface ClusterPodDetail {
  cluster: string;
  namespace: string;
  pod: string;
  trend: ClusterPodTrendPoint[] | null;
  /** CPU çizgisinin hız penceresi (sn); 7 / 30 günde adımın tamamı (v0.10.2697). */
  rateWindowSec?: number;
  /** v0.10.2182 (Clusters S13) — ?restarts=1 ile: yeniden başlamanın görüldüğü kova anları (unix sn). */
  restarts?: number[];
  /** restarts=1 istendi ama işaretler okunamadı ("yeniden başlama yok" değil). */
  restartsFailed?: boolean;
}

// GET /api/clusters/pods/resources (thanos.PodResources, v0.10.2696): container başına CPU + istek / limit.
// *Failed = o parça okunamadı ("tanımlı değil" ile karışmaz).
export interface ClusterPodContainerResources {
  container: string;
  cpuLimitCores?: number;
  memLimitBytes?: number;
  cpuRequestCores?: number;
  memRequestBytes?: number;
}
export interface ClusterPodResources {
  cpu: ClusterNamedSeries[] | null;
  containers: ClusterPodContainerResources[] | null;
  /** Pencerenin sonunda hâlâ ölçülen container'lar. */
  running?: string[] | null;
  /** Container başına bellek (working set). */
  mem?: ClusterNamedSeries[] | null;
  cpuFailed?: boolean;
  memFailed?: boolean;
  limitsFailed?: boolean;
  requestsFailed?: boolean;
}
// GET /api/clusters/pods/memory-trend (thanos.PodMemoryTrend): SABİT son 6 saat.
export interface ClusterPodMemoryTrend {
  kind: 'growing' | 'cycling' | 'steady' | 'changed' | 'unknown';
  reason?: 'restart' | 'young' | 'gone' | 'gap' | 'rising-floor';
  windowSec: number;
  fromBytes?: number;
  toBytes?: number;
  lowBytes?: number;
  highBytes?: number;
  /** yok = düzensiz */
  periodSec?: number;
  limitBytes?: number;
  etaHours?: number | null;
  /** yok = pod toplamı */
  etaContainer?: string;
  etaLimitBytes?: number;
}
// GET /api/clusters/pods/siblings-memory: aynı iş yükünün öteki pod'ları.
export interface ClusterPodSiblingsMemory {
  /** '' = iş yükü bilinmiyor, karşılaştırma yok */
  workload: string;
  pods: number;
  count: number;
  /** Tavana çarptı: ortalama öteki pod'ların yalnız bir kısmından. */
  truncated?: boolean;
  avg: { bucket: number; value: number }[];
}
// GET /api/clusters/pods/network: bayt/sn, adlar 'in' | 'out'.
export interface ClusterPodNetwork { series: ClusterNamedSeries[] | null }
// GET /api/clusters/pods/throttle: container başına kısıtlama (%), query = sunucunun koştuğu PromQL.
export interface ClusterPodThrottle {
  series: ClusterNamedSeries[] | null;
  query: string;
}

// External Kibana deep-link config (v0.5.236). Operator-curated
// link target so Logs page rows can offer an "Open in Kibana
// Discover" jump. Empty / disabled = no link rendered.
export interface KibanaSettings {
  enabled: boolean;
  baseUrl: string;
  // Optional Kibana data view id to pin the Discover panel to a
  // specific index pattern. Empty = let Kibana pick the default.
  dataView?: string;
}

// Unified triage inbox (v0.5.211) — merges Problems + Exception
// groups + Anomaly events into one ranked list with a normalised
// priority bucket so operators stop tab-hopping. Each kind keeps
// its own drill-down ref (only one populated per row).
// v0.9.321 — 'incident' joins the union. A declared Incident is the one
// triage object a HUMAN created on purpose, and it was the only source the
// merged queue never showed: an operator working from /inbox could miss an
// open incident entirely while the sidebar's own /incidents badge counted it.
export type InboxKind = 'problem' | 'exception' | 'httperror' | 'anomaly' | 'incident';

/** v0.10.1015 — Problems sekmesinde öğretme: bir satır İMZASININ kararı (Go
 *  chstore.ProblemVerdict). real = gerçek problem, noise = problem değil. */
export type ProblemVerdictKind = 'real' | 'noise';
export interface ProblemVerdict {
  signature: string;
  verdict: ProblemVerdictKind;
  label?: string;
  kind?: string;
  service?: string;
  by?: string;
  /** unix ns */
  at: number;
  /** v0.10.1531 (Problem standardı R3, D5) — yalnız "noise"te: gerekçe, not,
   *  yönetici kalıcı gizlemesi; işaret anındaki öncelik / büyüklük (baypas kıyası). */
  reason?: NoiseReason;
  note?: string;
  permanent?: boolean;
  priority?: string;
  magnitude?: number;
}
/** v0.10.1531 — "Problem değil" gerekçeleri (Go chstore.NoiseReasons, kapalı küme). */
export type NoiseReason = 'expected' | 'too_sensitive' | 'known_accepted' | 'wrong_attribution' | 'other';
/** v0.10.1016 — kararların görünüm DIŞINDAKİ etkisi (Go chstore.ProblemVerdictPolicy).
 *  muteNotifications açıkken "problem değil" imzaları mail / kanal bildirimi de üretmez. */
export interface ProblemVerdictPolicy {
  muteNotifications: boolean;
  updatedBy?: string;
  /** unix ns */
  updatedAt?: number;
}
export interface ProblemVerdictsResponse { verdicts: ProblemVerdict[]; policy?: ProblemVerdictPolicy }
/** PUT gövdesi; verdict '' = kararı kaldır. */
export interface ProblemVerdictInput {
  signature: string;
  verdict: ProblemVerdictKind | '';
  label?: string;
  kind?: string;
  service?: string;
  /** v0.10.1531 (R3) — yalnız "noise"; permanent yalnız admin (sunucu 403). */
  reason?: NoiseReason;
  note?: string;
  permanent?: boolean;
  priority?: string;
  magnitude?: number;
}
/** v0.10.747 — kanal başına olay türü süzgeci; sunucu chstore.NotifyKindsAll ile birebir (Inbox grameri). */
export type NotifyKind = 'problem' | 'anomaly' | 'incident' | 'exception'; // exception: v0.10.782, kanal başına opt-in
// v0.10.706 — Dynatrace paritesi #5: satır kategorisi (okuma-anı, sunucu türetir).
export type ProblemCategory = 'AVAILABILITY' | 'ERROR' | 'SLOWDOWN' | 'RESOURCE' | 'CUSTOM';
/** v0.9.1342 — ÖZNE ŞERİDİ. `InboxKind` ile aynı şey DEĞİL:
 *  InboxKind satırın KAYNAĞI, bu satırın NEYİ anlattığı. Ayrı bir tip
 *  olması bilinçli — ikisi de string olsaydı derleyici karışıklığı
 *  yakalayamazdı ve v0.9.1339 tam olarak o yüzden bir bug üretti.
 *  `problemSubject.ts`'in `SubjectKind`i ile aynı evren; orası satır
 *  SINIFLANDIRIR, bu URL/API şeridini adlandırır. */
export type SubjectLane = 'service' | 'db' | 'external';
/** GET /api/inbox/count — v0.10.1086: `count` Problems listesinin VARSAYILAN
 *  görünümünün satır sayısı (open, yalnız P1, incident katlaması dahil;
 *  sunucu aynı derlemeden okur). `scanCapped` listeyle aynı yaklaşıklık
 *  bayrağı. exceptions + httpErrors Exceptions girişinin sönük rozeti. */
export interface InboxCountResponse {
  count: number;
  scanCapped?: boolean;
  /** Listede P1 yazan, üstlenilmemiş açık Problem sayısı (CoSRE düğmesi). */
  p1Problems?: number;
  exceptions: number;
  httpErrors: number;
}
/** v0.10.2341 (entity grafı S4) — katlanan küme (inbox_graph_fold.go). */
export interface InboxCluster {
  ownerId: string;
  /** Kümenin TAMAMI (süzgeçten bağımsız): varlık sayısı. */
  entities: number;
  /** v0.10.2473 — kümedeki farklı servis varlığı; 0/yok = bilinmiyor (üye tavanı kesti). */
  services?: number;
  /** v0.10.2473 — kümedeki üye Problem sayısı (tamamı). */
  problems?: number;
  /** Bu görünümde (süzgeçlerden sonra) bulunan üyeler. */
  members: { problemId: string; name: string; type?: string; title?: string; priority?: string; startedAt: number; owner?: boolean; link?: string; late?: boolean }[];
}

export interface InboxItem {
  id: string;             // composite "<kind>:<nativeId>"
  // Satırın KAYNAĞI: problem | exception | anomaly.
  // ⚠️ `subjectKind` ile karıştırma — o, `service` alanının NE OLDUĞUNU
  // söyler. İkisi de string, derleyici ayırt etmez (v0.9.1339).
  kind: InboxKind;
  source: string;         // "Alert rule" | "Exception" | "Anomaly" | "Incident"
  priority: 'P1' | 'P2' | 'P3';
  priorityReason: string;
  /** v0.10.2300 (S3) — gerekçenin metin anahtarı (Go chstore.StdMsg); TR arayüz metni aynen çizer. */
  priorityReasonMsg?: StdMsg;
  severity: string;
  // Öznenin TÜRÜ (v0.9.1339): 'service' | 'db' | 'external' (v0.10.1017). Boş/yok = service.
  // lib/problemSubject.ts subjectKind() ile sınıflandır.
  subjectKind?: SubjectLane;
  service: string;
  title: string;
  description: string;
  startedAt: number;
  lastSeen: number;
  assignee?: string;
  // v0.10.706 — kategori (her tür) + görüntü kimliği "P-xxxxx" (yalnız problem).
  category?: ProblemCategory;
  displayId?: string;
  // Team chips from service_metadata. OwnerTeam = product
  // owners (auto-assigned on Problem open), SRETeam = on-call
  // group. Either / both can be empty when no catalog row.
  ownerTeam?: string;
  sreTeam?: string;
  // teamsVia (v0.9.1345) — Problem.teamsVia ile AYNI anlam: takımlar
  // DOLAYLI çözüldüyse hangi servisin katalog satırından geldikleri.
  // Yalnız db konularında dolar; dolduğunda rozet çekince koymak
  // zorunda (türetim veritabanı SİSTEMİ düzeyinde, tekil örnek
  // düzeyinde değil).
  teamsVia?: string;
  /** v0.10.2121 — Go InboxItem.Teams: farklı ekipler, yalnız ≥ 2 ise (çok servisli exception). */
  teams?: string[];
  /** v0.10.2476 — Go InboxItem.ResolvedAt: kapanış anı (unix ns; yalnız kapanmış problem satırı). */
  resolvedAt?: number;
  status: string;
  clusters?: string[];
  // v0.9.255 — enrichment sonuçları. Backend bunları ZATEN hesaplıyordu
  // (EnrichProblemsWithRunbooks / WithDeploys, poll başına üç CH turu) ama
  // satıra kopyalamıyordu: sorgu faturalanıp cevap çöpe gidiyordu.
  runbookUrl?: string;
  // v0.10.1055 — tel şekli chstore.RecentDeploy (version / timeUnixNs /
  // ageSeconds); `service` alanı HİÇ gelmedi, tip yalan söylüyordu ve çip
  // ipucu "undefined v…" basıyordu. Deploy'un servisi satırın `service`'i.
  recentDeploy?: PriorDeploy;
  /** v0.10.1054 — Problem.priorDeploy ile aynı: yinelenen kuralının "olası
   *  neden" saymadığı deploy, nötr (satır işaretinin ipucunda). */
  priorDeploy?: PriorDeploy;
  // v0.9.530 — arka plan işçilerinin proaktif kök-sebep cümlesi.
  // Sunucuda 240 bayta kırpılır (satırın işi tarama; tam metin detay
  // yüzeyinde). aiSummaryAt olmadan çizilmez — özet tek yazımlık ama
  // satırın gövdesi değişmeye devam eder, yaşsız çıkarım taze görünür.
  aiSummary?: string;
  aiSummaryAt?: number; // unix ns, 0/absent = özet yok
  problem?: {
    id: string; ruleId: string; metric: string;
    value: number; threshold: number;
    /** v0.10.1054 — Problem.episodeCount / firstStartedAt ile aynı anlam
     *  (yalnız anomaliden terfi etmiş Problem). */
    episodeCount?: number; firstStartedAt?: number;
  };
  exception?: {
    fingerprint: string; type: string; message: string;
    occurrences: number;
    /** v0.10.949 — ExceptionGroup.spread / spreadServices ile aynı anlam. */
    spread?: number; spreadServices?: string[];
  };
  anomaly?: {
    id: string; kind: string; pattern: string;
    peakRatio: number; currentRatio: number;
    /** v0.10.1049 — AnomalyEvent.episodeCount / firstStartedAt ile aynı anlam. */
    episodeCount?: number; firstStartedAt?: number;
  };
  /** v0.10.1084 — problemCount: açık incident'ın bağlı problem sayısı; o
   *  problemlerin satırları sunucuda bu satıra katlanır (inbox_incident_fold.go).
   *  Yok = bilinmiyor / bağlı problem yok. */
  incident?: { id: string; severity: string; status: string; problemCount?: number };
  /** v0.10.2341 (entity grafı S4) — bağlı kümenin üyeleri bu satıra katlandı
   *  (Go api.InboxClusterRef). Yalnız S4 açıkken gelir; yoksa bugünkü satır. */
  cluster?: InboxCluster;
  /** v0.10.2163 (Davis tarzı tek Problem D4) — bu Problem'e birleşen olay
   *  sayısı (Go api.InboxItem.EventCount; sahibin kendi sinyali dahil). Yalnız
   *  kind=problem ve üyesi varsa; satır "N olay"ı N ≥ 2'de gösterir. */
  eventCount?: number;
  /** v0.10.1529 (Problem standardı R2) — satırın standart biçimi
   *  (Go chstore.ProblemStandard). Yok = hesaplanmadı; satır eski hücreye düşer. */
  std?: ProblemStandard;
}

// ── Problem standardı (v0.10.1529, R2) ──────────────────────────────────
// Go: internal/chstore/problem_standard.go + signal_gates.go. Tek biçim:
// Inbox satırı ve üç detay sayfasının başlığı bunu çizer.
export type StdConfidenceLevel = 'high' | 'medium' | 'low';
/** pass | fail | unknown | na | context | flag */
export type SignalGateStatus = 'pass' | 'fail' | 'unknown' | 'na' | 'context' | 'flag';
// v0.10.2299 (sunucu metinleri S2) — Türkçe metnin YANINDAKİ anahtar + ham argümanlar (Go chstore.StdMsg).
// v0.10.2300 (S3) — …M argümanı iç içe mesaj taşır.
export type StdMsgArg = string | number | boolean | StdMsg;
export interface StdMsg { k: string; a?: Record<string, StdMsgArg> }
export interface SignalGate { id: string; name: string; status: SignalGateStatus; note?: string; noteMsg?: StdMsg }
export interface StdMeasure { text: string; value: number; normal: number; unit?: string; ratio?: number; msg?: StdMsg }
/** v0.10.2380 — dakikada başarısız / başarılı istek (Go chstore.StdRequestSplit;
 *  tam sayı). `minute` ölçülen dakikanın başı (unix sn); olağan düzey taban
 *  trafiği bilinmiyorsa yok. */
export interface StdRequestSplit {
  minute?: number;
  failedPerMin: number;
  okPerMin: number;
  normalFailedPerMin?: number;
  normalOkPerMin?: number;
}
export interface StdImpact {
  primary: StdMeasure;
  failedPerMin?: number;
  /** Yalnız topolojiyle doğrulanmış çağıranlar. */
  callers?: string[];
  known: boolean;
  /** v0.10.2380 — hata oranı Problem'i / olayında istek bölümü; yoksa sayılar bilinmiyor. */
  requests?: StdRequestSplit;
}
export interface StdSince {
  startedAt: number; lastSeen?: number; durationSec: number; ongoing: boolean; episode?: number;
}
/** vm | span | db_mv | probe | exception | oracle | self | external | rule */
export interface StdEvidence {
  sentence: string; source: string; sampled: boolean; msg?: StdMsg;
  /** v0.10.2383 — "Neden" satırları (etki kuralı olayının gerçekleri; yalnız detay ucu) + aynı sıradaki anahtarlar. */
  reasons?: string[]; reasonMsgs?: StdMsg[];
}
export interface ProblemStandard {
  family: string;
  kind: string;
  subject: string;
  operation?: string;
  headline: string;
  headlineMsg?: StdMsg;
  impact: StdImpact;
  since: StdSince;
  evidence: StdEvidence;
  confidence: { level: StdConfidenceLevel; gates: SignalGate[] };
  nextStep: { text: string; href?: string; msg?: StdMsg };
  context?: string[];
  /** Context ile aynı sıra / uzunluk. */
  contextMsgs?: StdMsg[];
  /** v0.10.2300 (S3) — yalnız detay ucu (problem ref'i): satırdaki gerekçe + anahtarı. */
  priorityReason?: string;
  priorityReasonMsg?: StdMsg;
  /** v0.10.2473 — bağlı kümenin kökeni (Go chstore.StdOrigin); yalnız görünüm kipi `on`, yoksa etiket yok. */
  origin?: StdOrigin;
  /** v0.10.2475 — consumer lag Problem'i (Go chstore.StdLag); yoksa lag değil. */
  lag?: StdLag;
  /** v0.10.2482 — etki özeti (Go chstore.StdImpactSummary); yoksa bu kuralın etki ölçüsü yok. */
  impactSummary?: StdImpactSummary;
}

/** v0.10.2482 — Go chstore.StdImpactSummary: kaç istek / mesaj / pod etkileniyor (kanıttan). */
export interface StdImpactSummary {
  kind: 'errors' | 'latency' | 'lag' | 'oom';
  scope?: 'service' | 'route';
  route?: string;
  perMin?: number;
  sharePct?: number;
  delayMs?: number;
  measure?: string;
  backlog?: number;
  growthPerMin?: number;
  killed?: number;
  pods?: number;
  rank: number;
  /** Türkçe tek satır (sunucu; TR arayüz bunu aynen çizer). */
  text: string;
}

/** v0.10.2475 — Go chstore.StdLag: açıklamadaki lag cümlesinin gerçekleri (mesaj). */
export interface StdLag {
  /** Yok = servis düzeyi seri. */
  topic?: string;
  observed: number;
  baseline: number;
  /** Lag'i açık diğer topic sayısı. */
  more?: number;
  /** v0.10.2476 — beklenen günlük desen: önceki 7 günden kaçında benzer saatte; cümle (TR, sunucu). */
  patternDays?: number;
  pattern?: string;
}

/** v0.10.2473 — Go chstore.StdOrigin. Bağlantı entity kimliğinden (entity), ad yalnız metin. */
export interface StdOrigin {
  entity: string;
  type: string;
  name: string;
  rule: 'K-ROLLOUT' | 'K-SHARED' | 'K-DEEP' | 'K-FIRST';
  confidence: 'strong' | 'weak';
  entities: number;
  self?: boolean;
}

/** v0.10.2473 — GET/PUT /api/admin/problem-graph-merge. */
export interface ProblemGraphMergeSetting {
  mode: 'off' | 'shadow' | 'on';
  updatedBy?: string;
  updatedAt?: number;
}

// Role hierarchy used everywhere. `editor` was introduced for the
// LDAP enterprise rollout — admin/users/system-settings stay admin-
// only, dashboards/monitors/alerts/incidents are open to editor too.
export type Role = 'admin' | 'editor' | 'viewer';

// LDAP / AD enterprise auth — config edited from Settings, persisted
// in system_settings. BindPassword is sent as the literal string
// "__SET__" by the GET endpoint when one is saved (so the form can
// show a masked placeholder); leaving the field empty on PUT keeps
// the saved value.
export interface LDAPGroupRoleMapping {
  group: string;
  role: Role;
}
export interface LDAPConfig {
  enabled: boolean;
  host: string;
  port: number;
  useTLS: boolean;
  startTLS: boolean;
  skipVerify: boolean;
  caCert?: string;
  // v0.8.527 — dosya/env referansları (grup senkron audit kararı):
  // doluysa inline caCert / bindPassword'u EZER. Değer yolun kendisidir,
  // sır değil — sanitize edilmez, geri döner.
  caFile?: string;
  bindPasswordFile?: string;
  bindPasswordEnv?: string;
  bindDN: string;
  bindPassword: string;
  baseDN: string;
  userSearchFilter: string;
  userAttribute: string;
  emailAttribute: string;
  displayAttribute: string;
  // v0.8.430 — users.team kaynağı: '' = department→ou; 'dn-ou' = DN'deki
  // en derin OU; başka değer = o attribute (legacy zincir fallback).
  teamAttribute?: string;
  // v0.8.434 — kaynak değerden ekip çıkarımı: ilk yakalama grubu ekip
  // olur (ör. displayName "…ÜNVAN-Ekip" için `-([^-]+)$`); eşleşme
  // yoksa ekip BOŞ kalır (kompozit sızmaz), geçersiz desen yok sayılır.
  teamRegex?: string;
  groupSearchBase: string;
  groupFilter: string;
  // Workaround toggle for AD's MaxValRange / MaxReceiveBuffer
  // caps — drops memberOf from the user-search attrs so the
  // separate group search is authoritative. Required when
  // senior users with thousands of nested groups can't log in.
  skipMemberOfFetch?: boolean;
  defaultRole: Role;
  groupRoleMap: LDAPGroupRoleMapping[];
  // v0.8.527 — periyodik AD grup→üye senkronu yapılandırması.
  groupSync?: LDAPGroupSyncConfig;
  // v0.10.1732 — kullanıcı detay sayfasının dizin öznitelik ADLARI; her alan
  // virgüllü geri-düşme listesi ("employeeID,employeeNumber"), boş = okunmaz.
  directoryAttrs?: LDAPDirectoryAttrs;
}
export interface LDAPDirectoryAttrs {
  title: string;
  department: string;
  division: string;
  employeeId: string;
  mobile: string;
  office: string;
  manager: string;
  level: string;
}
// v0.8.527 — LDAP/AD grup senkron ayarları (mevcut ldap blob'unun içinde).
export interface LDAPGroupSyncConfig {
  enabled: boolean;
  syncInterval: string;   // '30m'
  timeout: string;        // '60s'
  pageSize: number;       // 500
  usersBaseDN: string;
  userFilter: string;     // '(objectClass=user)'
  userNameAttribute: string; // 'sAMAccountName'
  groupsBaseDN: string;
  groupFilter: string;    // '(objectClass=group)'
  includePrefixes: string[];
  excludePrefixes: string[];
  maxGroupMembers: number; // 50000
}
// v0.8.527 — grup senkron durum özeti (GET /api/admin/ldap/groupsync).
export interface LDAPGroupSyncStats {
  groups: number; users: number; pages: number; truncated: number;
  tombstoned: number; matched: number; totalAlias: number;
  matchRatio: number; durationMs: number;
}
export interface LDAPGroupSyncGroupSummary { uid: string; cn: string; dn: string; memberCount: number; }
export interface LDAPGroupSyncSummary {
  configured: boolean;
  enabled: boolean;
  interval: string;
  synced: boolean;
  syncedAt?: string;
  groups: LDAPGroupSyncGroupSummary[];
  stats: LDAPGroupSyncStats;
}
// v0.8.527 — dry-run önizleme (GET /api/admin/ldap/groupsync/preview).
export interface LDAPGroupSyncPreviewGroup { uid: string; cn: string; dn: string; memberCount: number; sampleMembers: string[]; }
export interface LDAPGroupSyncPreview {
  totalGroupsInScope: number;
  sampledGroups: number;
  groups: LDAPGroupSyncPreviewGroup[];
  matched: number;
  totalAliases: number;
  matchRatio: number;
  warning?: string;
}
export interface LDAPDirectoryUser {
  dn: string;
  username: string;
  email: string;
  displayName: string;
  groups?: string[];
}

// ── Public status page (admin types) ─────────────────────────────────────────

export interface StatusPageConfig {
  title: string;
  description?: string;
  supportUrl?: string;
}

export interface StatusComponent {
  id: string;
  name: string;
  description?: string;
  monitorId?: string;
  serviceName?: string;
  displayOrder: number;
  createdAt: number;
}

// AI observability (v0.5.163). One row per Copilot LLM call —
// surfaced on the /ai page with KPIs + timeseries + a drill-in
// modal showing prompt + response samples (capped at 4KB each
// at insert time).
export interface AICall {
  id: string;
  createdAt: number;
  surface: string;
  provider: string;
  model: string;
  baseUrl?: string;
  durationMs: number;
  inputTokens: number;
  outputTokens: number;
  /** v0.10.807 — önek önbelleğinden okunan giriş token'ı (inputTokens'ın alt kümesi); yok/ölçülmedi = alan yok. */
  cachedTokens?: number;
  status: 'ok' | 'error';
  errorMsg?: string;
  promptChars: number;
  responseChars: number;
  userId?: string;
  userEmail?: string;
  promptSample?: string;
  responseSample?: string;
  /** v0.10.1463 (CoSRE D1) — Coremetry'nin kendi self-telemetri trace'i (yalnız örneklenmişse; sohbet → ai.chat, arka plan anlatımı → sre.investigation). */
  traceId?: string;
  /** v0.10.1470 — yalnız GET /api/ai/calls/{id}: self-obs trace'leri bu Coremetry'de sorgulanabilir mi (uç nokta kendi alıcısı / aynı kurulum). false → trace dış collector'da, link yok. Go: api.aiCallDetail. */
  traceQueryable?: boolean;
  /** v0.10.2297 — serbest döngü: tur sayısı ve en büyük tek tur giriş token'ı (0/yok = bilinmiyor). Go: chstore.AICall. */
  modelRounds?: number;
  peakInputTokens?: number;
  /** v0.10.2318 — döngü kırılımı (TTFT ttftMs alanında); 0/yok = bilinmiyor. Go: chstore.AICall Loop*. */
  loopModelMs?: number;
  loopToolMs?: number;
  loopToolCalls?: number;
  loopMaxRoundToolCalls?: number;
  /** v0.10.2340 — proaktif tur bütçesinin tek çağrıda tam göstermediği araç sonucu; 0/yok = daraltma yok. Go: chstore.AICall. */
  loopCompactedResults?: number;
}

export interface AIStats {
  totalCalls: number;
  okCalls: number;
  errorCalls: number;
  errorRate: number;
  avgDurationMs: number;
  p50DurationMs: number;
  p99DurationMs: number;
  inputTokens: number;
  outputTokens: number;
  distinctUsers: number;
  // feedbackCount / thumbsUpRate (v0.8.399) — thumbs up/down verdicts
  // merged from ai_feedback; omitempty server-side, so absent = no
  // ratings in the window (thumbsUpRate only meaningful when
  // feedbackCount > 0; an omitted rate with count > 0 means 0%).
  bySurface: Array<{ surface: string; calls: number; errorRate: number; avgMs: number; feedbackCount?: number; thumbsUpRate?: number }>;
  // v0.10.400 — model başına hata sayısı ve gecikme (ms) (CoSRE denetimi O5/E3).
  byProvider: Array<{ provider: string; model: string; calls: number; inputTokens: number; outputTokens: number; errors: number; avgMs: number; p95Ms: number; cachedTokens?: number }>;
  /** v0.10.409 — hata sınıfı kırılımı + TTFT; yalnız genişletilmiş kolonlar varken (extended). */
  byErrorClass?: Array<{ class: string; calls: number }>;
  avgTtftMs?: number;
  /** v0.10.421 — kalkan isabeti: en az bir uydurma ad taşıyan çağrı sayısı + toplam ad. */
  shieldHitCalls?: number;
  shieldHits?: number;
  extended: boolean;
  /** v0.10.807 — önek önbelleği toplamı; yalnız cached_tokens kolonu varken (cachedCol). */
  cachedTokens?: number;
  cachedCol?: boolean;
}

// AI cost rates (v0.5.167). USD per 1M tokens, per model.
// Bundled defaults live frontend-side (see lib/ai-rates.ts);
// admins can override via /api/ai/rates which the UI merges
// over the bundle. Local-model endpoints stay at 0/0 = free.
// NegativeFeedbackCall (v0.9.423) — 👎 madenciliği satırı: düşük
// puanlı cevabın yüzeyi + soru/cevap örnekleri.
export interface NegativeFeedbackCall {
  /** v0.10.423 — satır kimliği (evalset export / vakaya çevir). */
  exchangeId?: string;
  surface: string;
  createdAt: number; // unix ns
  userEmail?: string;
  prompt: string;
  response?: string;
  // v0.9.1193 (Faz 5.1) — operatörün 👎'ye eklediği neden. Madenciliğin
  // asıl sinyali: prompt neyin sorulduğunu, yorum neyin EKSİK olduğunu
  // söyler.
  comment?: string;
  /** v0.10.1280 — hazır neden + oylanan çağrının kimliği. */
  reason?: AIFeedbackReason;
  callId?: string;
}

// KBCandidate (v0.9.1195, AI Faz 5.2) — 👍 almış, henüz KB'ye alınmamış
// cevap adayı. Terfi işareti ayrı tablo değil: rag_chunks'ta
// source='curated' + source_ref=exchangeId varlığı — chunk silinirse aday
// listeye geri düşer (bilerek: yanlışlıkla silinen küratörlük yeniden
// terfi edilebilir kalmalı).
export interface KBCandidate {
  exchangeId: string;
  surface: string;
  createdAt: number; // unix ns
  userEmail?: string;
  prompt: string;
  response: string;
}

export interface AIRate {
  inputPer1M: number;
  outputPer1M: number;
}

/** v0.10.411 — AI bütçesi (system_settings ai.budget). 0 = tavan yok. */
export interface AIBudget {
  dailyTokens: number;
  dailyCostUsd: number;
  p95Ms: number;
}

/** v0.10.411 — son 24 saat kullanımı; dolar istemcide (ai-rates) hesaplanır. */
export interface AIBudgetUsage {
  calls: number;
  inputTokens: number;
  outputTokens: number;
  p95Ms: number;
  byModel: Array<{ provider: string; model: string; inputTokens: number; outputTokens: number }>;
}

/** v0.10.1604 — GET /api/admin/cosre-v2 (system_settings "cosre_v2"). */
export interface CosreV2Flag {
  enabled: boolean;
}

export interface AIBudgetStatus {
  budget: AIBudget;
  configured: boolean;
  windowS: number;
  usage: AIBudgetUsage;
}

export interface AICallsTimePoint {
  time: number;
  calls: number;
  errors: number;
  avgMs: number;
  inputTokens: number;
  outputTokens: number;
}

/** v0.10.1153 — bir CoSRE etkileşiminin altındaki ai_calls satırı (örneksiz;
 *  tam satır `api.aiCall(id)`). `llm: false` = model koşmadan yazılan işaret
 *  satırı (chat-offtopic, chat-intent-none). Go: chstore.AIExchangeCall. */
export interface AIExchangeCall {
  id: string;
  createdAt: number;
  surface: string;
  provider: string;
  model: string;
  durationMs: number;
  inputTokens: number;
  outputTokens: number;
  status: string;
  llm: boolean;
  /** v0.10.2297 — serbest döngü satırının model gidiş-dönüşü sayısı (tavan turu ve yeniden deneme dahil); yok/0 = bilinmiyor (eski satır / döngü dışı). */
  modelRounds?: number;
  /** v0.10.2297 — en büyük tek tur giriş token'ı; yok/0 = bilinmiyor. */
  peakInputTokens?: number;
  /** v0.10.2318 — döngü satırı: cevap turunun ilk token'ı (ms); yok/0 = bilinmiyor. */
  ttftMs?: number;
  /** v0.10.2318 — döngü satırı: turların / yürüyen araçların toplam süresi (ms); yok/0 = bilinmiyor. */
  loopModelMs?: number;
  loopToolMs?: number;
  /** v0.10.2318 — modelin istediği araç çağrısı ve tek turda en çok çağrı; yok/0 = bilinmiyor. */
  loopToolCalls?: number;
  loopMaxRoundToolCalls?: number;
  /** v0.10.2340 — proaktif tur bütçesinin tek çağrıda tam göstermediği araç sonucu; yok/0 = daraltma yok. */
  loopCompactedResults?: number;
}

/** v0.10.1153 — /api/ai/exchanges: bir CoSRE kullanıcı turu (LLM'siz
 *  cevaplar dahil; `llmCalls: 0` = "LLM yok"). `exchangeId` 👍/👎 anahtarı.
 *  Go: chstore.AIExchange. */
export interface AIExchange {
  exchangeId: string;
  createdAt: number;
  tier: string;
  route?: string;
  deep?: boolean;
  question: string;
  answer?: string;
  /** v0.10.1280 — `aborted`: istemci cevap gelmeden ayrıldı (arıza değil). */
  /** v0.10.2201 — `not_found`: özne (trace / grup) dürüstçe bulunamadı (hata değil). */
  status: 'ok' | 'error' | 'aborted' | 'not_found';
  errorMsg?: string;
  durationMs: number;
  userId?: string;
  userEmail?: string;
  profileId?: string;
  llmCalls: number;
  inputTokens: number;
  outputTokens: number;
  models: string[];
  calls: AIExchangeCall[];
  feedback?: 1 | -1;
  feedbackComment?: string;
  /** v0.10.1280 — 👎'nin hazır nedeni ve oyun bağlandığı çağrı (calls[].id). */
  feedbackReason?: AIFeedbackReason;
  feedbackCallId?: string;
  /** v0.10.1280 — konuşma arşivi (/cosre?chat=<id>, sahibine açılır) + tur no. */
  conversationId?: string;
  turn?: number;
  /** v0.10.1645 — turun bağlam kimlikleri (cosre_interactions trace_id /
   *  exception_id / problem_id): eski açıklama turlarında tam kimlik. */
  traceId?: string;
  exceptionId?: string;
  problemId?: string;
}

/** v0.10.1280 — 👎 hazır nedenleri (Go: chstore.AIFeedbackReasons; kapalı küme). */
export type AIFeedbackReason = 'wrong' | 'incomplete' | 'irrelevant';

/** v0.10.1280 — /api/ai/exchanges `?feedback=` süzgeci; '' = hepsi. */
export type AIExchangeFeedbackFilter = '' | 'down' | 'up' | 'rated';

/** v0.10.1646 — /api/ai/exchanges yanıtı: bir sunucu sayfası + süzgece
 *  uyan kesin tur sayısı. Go: api.AIExchangesPage. */
export interface AIExchangesPage {
  rows: AIExchange[];
  total: number;
  hasMore: boolean;
}

/** v0.10.1646 — /api/ai/exchanges/users kullanıcı seçicisi satırı
 *  (değer = e-posta, yoksa kullanıcı kimliği). Go: chstore.AIExchangeUser. */
export interface AIExchangeUser {
  user: string;
  turns: number;
}

/** v0.10.940 — /api/ai/{stats,series,calls} `?source=`. Parametre YOK =
 *  üretim (evalset koşularının `evalset-*` yüzeyli satırları HARİÇ); `evalset`
 *  = YALNIZ o satırlar. Tek değerli birlik bilerek: "üretim" tel üstünde bir
 *  değer değil, parametrenin yokluğu — `qs()` undefined'ı zaten atar. */
export type AICallSource = 'evalset';

/** v0.10.940 — evalset koşularının ai_calls `surface` öneki; Go aynası
 *  chstore.AICallEvalsetSurfacePrefix (sunucu `?source=` koşulunu bununla
 *  kurar). /ai Kaynak değişince öbür kaynağa ait yüzey süzgecini temizlemek
 *  için tek yerde: süzgeç kaynak koşuluyla AND'lenir, uyuşmazsa hep 0 satır. */
export const EVALSET_SURFACE_PREFIX = 'evalset-';

// ── Evalset paneli (v0.10.940, Settings › CoSRE › Değerlendirme) ──────────
// Go aynası: internal/api/ai_evalset_core.go — evalCatalog(+Surface),
// evalRunSummary (+ evalSurfaceSummary), evalCaseResult ve evalrubric.Diff'i
// saran evalCompare (+Side/Case/Delta); uçlar ai_evalset_runs.go'da. Sözleşme evalset-panel spec'inin HTTP bölümü; boş listeler `[]`,
// asla null (sunucu garantisi — yine de okuma yerleri `?? []` ile korunur,
// v0.10.811 /ai null kırılım dersi). Zamanlar RFC3339 UTC dizgesi (ns değil:
// koşu kaydı bir iş kaydı, telemetri noktası değil).

/** Koşu durumu. `abandoned` sunucuda OKUMADA türetilir: 20 dk'dır
 *  (v0.10.1316; önce 15) güncellenmeyen, bu sürecin sahiplenmediği `running` satırı. */
export type EvalRunStatus = 'running' | 'done' | 'cancelled' | 'failed' | 'abandoned';

/** Katalogdaki bir yüzey + üretimin o yüzey için kullanacağı profil
 *  (eşleme > grup kardeşi > varsayılan). Anahtar / hasKey ASLA gelmez. */
export interface EvalsetCatalogSurface {
  surface: string;
  cases: number;
  profileId: string;
  profileLabel: string;
  provider: string;
  model: string;
  baseUrl: string;
}

/** GET /api/ai/evalset/catalog — yüzeyler vaka sayısına göre azalan, sonra ad. */
export interface EvalsetCatalog {
  /** copilotReady(): false iken Koş kapalı (POST 503 döner). */
  ready: boolean;
  appVersion: string;
  promptVersion: string;
  total: number;
  /** v0.10.940 — üretimin o an VARSAYILAN profili (Go evalCatalog.DefaultProfileID).
   *  Başlığın "Profil" satırı bununla seçilir; son koşunun profileId'si
   *  bugünkü yönlendirmeyi söylemez. */
  defaultProfileId: string;
  surfaces: EvalsetCatalogSurface[];
  /** v0.10.1311 — OTOMATİK araç setinin bugünkü çözümü (serbest döngü
   *  yüzeyinin üretim profili; Go evalCatalog.Toolset). '' = kümede döngü
   *  yüzeyi yok. Yok = v0.10.1311 öncesi sunucu. */
  toolset?: AIToolset;
  /** v0.10.1316 — kümedeki ajan kipi vaka sayısı (Go evalCatalog.AgentCases). */
  agentCases?: number;
  /** v0.10.2110 — rubrik eşiği (Go evalrubric.Threshold); günlük koşu "eşik altı" rozeti. */
  rubricThreshold?: number;
  /** v0.10.2322 — konuşma kipi (akıcılık) kümesi; yalnız açık seçimle koşar,
   *  total / surfaces'e girmez. Yok = küme yok ya da eski sunucu. */
  conversation?: EvalsetConversation;
  /** v0.10.2496 — döngü-önce ölçüm seti; yalnız conversationSet "loopfirst" ile koşar. */
  loopFirst?: EvalsetConversation;
  /** Çekimserlik seti; gece koşusunun parçası, elle yalnız conversationSet "abstain" ile tek başına koşar. */
  abstain?: EvalsetConversation;
  /** v0.10.2468 — gerçek sorular (tohum + terfi edilen turlar); yalnız açık seçimle. */
  real?: EvalsetReal;
}

/** v0.10.2468 — Go evalCatalogReal. */
export interface EvalsetReal {
  surface: string;
  cases: number;
  seed: number;
  promoted: number;
  maxConcurrency: number;
  profiles: { id: string; label: string; model: string }[];
  /** düşünme yüzeyi → off | on | inherit */
  thinking?: Record<string, string>;
  error?: string;
}

/** v0.10.2468 — GET /api/ai/failed-turns (cosrelearn.FailedTurn). */
export interface FailedTurn {
  exchangeId: string;
  conversationId?: string;
  userEmail?: string;
  at: string;
  tier?: string;
  question: string;
  reasons: string[];
  nextQuestion?: string;
  errorMsg?: string;
}

export interface FailedReasonCount { reason: string; count: number }

export interface FailedCluster {
  week: string;
  label: string;
  count: number;
  users: number;
  samples: string[];
  reasons: FailedReasonCount[];
  exchangeIds: string[];
}

export interface FailedTurnsView {
  days: number;
  turns: FailedTurn[];
  total: number;
  scanned: number;
  truncated: boolean;
  byReason: FailedReasonCount[];
  clusters: FailedCluster[];
  generatedAt: number;
}

/** v0.10.2468 — POST /api/ai/failed-turns/promote gövdesi. */
export interface PromoteTurnRequest {
  exchangeId: string;
  question?: string;
  expectTier?: string;
  expectRoute?: string;
  anyOfTools?: string[];
  mustContain?: string[];
  mustNotContain?: string[];
  anonymize?: { from: string; to: string }[];
  bindService?: string;
  reasons?: string[];
  note?: string;
}

/** v0.10.2322/2323 — akıcılık kümesi + seçilebilir profiller (Go evalCatalogConversation). */
export interface EvalsetConversation {
  surface: string;
  /** v0.10.2496 — koşu isteğinin conversationSet değeri (yok = akıcılık kümesi). */
  set?: string;
  cases: number;
  turns: number;
  profiles?: { id: string; label: string; model: string }[];
}

/** Koşunun yüzey başına özeti (koşu sürerken her vakadan sonra güncellenir). */
export interface EvalSurfaceSummary {
  surface: string;
  cases: number;
  pass: number;
  fail: number;
  skipped: number;
  /** null = bu yüzeyin HİÇBİR vakası maxUnknownEntities taşımıyor (ölçülmedi);
   *  aksi hâlde taşıyan vakaların toplamı. 0 ile null ayrı şeyler. */
  unknownEntities: number | null;
  avgLatencyMs: number;
  /** v0.10.1316 — plandaki ajan kipi vaka sayısı; ortalamalar biten ajan
   *  vakalarından (atlanan hariç). null = yüzeyde ajan vakası yok / henüz
   *  biten yok (ölçülmedi ≠ 0); yok = v0.10.1316 öncesi koşu. */
  agentCases?: number;
  avgToolCalls?: number | null;
  avgTokens?: number | null;
  /** v0.10.1476 — atlananların altyapı hatası (sağlayıcı 5xx / zaman aşımı /
   *  kota) olanları; skipped'in alt kümesi, geçme oranına girmez. */
  infra?: number;
}

/** Koşu özeti — liste satırı ve detayın `run` alanı. */
export interface EvalRunSummary {
  id: string;
  status: EvalRunStatus;
  startedAt: string;
  updatedAt: string;
  /** Koşu sürerken ''. */
  finishedAt: string;
  startedBy: string;
  appVersion: string;
  promptVersion: string;
  /** Başlangıçtaki VARSAYILAN profilin modeli/kimliği; vaka başı profil/model vakada. */
  model: string;
  profileId: string;
  /** [] = tümü. */
  surfaces: string[];
  total: number;
  done: number;
  pass: number;
  fail: number;
  skipped: number;
  /** Hiç puanlanmamışken 0. */
  rubricMean: number;
  error: string;
  bySurface: EvalSurfaceSummary[];
  /** v0.10.1311 — serbest döngü yüzeylerinin araç seti ('' = planda döngü
   *  yüzeyi yok / eski koşu); toolsetPinned: koşu isteğinde açık seçildi. */
  toolset?: AIToolset;
  toolsetPinned?: boolean;
  /** v0.10.1476 — altyapı hatasıyla atlanan vaka sayısı (skipped'in alt kümesi). */
  infra?: number;
  /** v0.10.2106 — ajan vakalarının sohbet yolu (eski koşu 'v1'). */
  path?: EvalRunPath;
  /** v0.10.2110 — worker'ın günlük koşusu (started_by system:daily). */
  daily?: boolean;
  /** v0.10.2513 — "servislerim" vakalarının takımı; teamAuto: kurulumdan otomatik
   *  seçildi; teamNote: takım seçilemediyse neden (vakalar atlandı). */
  team?: string;
  teamAuto?: boolean;
  teamNote?: string;
  /** v0.10.2513 — sohbet döngüsü vakalarının düşünme seçimi (yok = canlı davranış). */
  thinking?: EvalThinking;
  /** v0.10.2533 — döngü-önce geçme ve "doğru araç" / argüman sayımı (yok = ölçülmedi). */
  pathScore?: EvalPathScore;
  /** replay dilim 1 — başarısız tur yeniden koşusunun özeti (yok = replay koşusu değil). */
  replay?: EvalReplaySummary;
}

/** replay dilim 1 — Go: api.evalReplayTurn (tur × profil, tekrarların toplamı). */
export type EvalReplayVerdict = 'pass' | 'fail' | 'not_gradable';
export interface EvalReplayTurn {
  exchangeId: string;
  profile: string;
  verdict: EvalReplayVerdict;
  runs: number;
  pass: number;
  fail: number;
  notGradable: number;
  lossy?: boolean;
  calls: number;
  divergences: number;
  /** replay dilim 2 (v0.10.2581) — aynı tur × profilin gürültülü kolu (yok = gürültüsüz koşu). */
  noise?: EvalReplayArm;
}

/** replay dilim 2 (v0.10.2581) — Go: api.evalReplayArm (gürültülü kol, tekrarların toplamı). */
export interface EvalReplayArm {
  verdict: EvalReplayVerdict;
  runs: number;
  pass: number;
  fail: number;
  notGradable: number;
  calls: number;
  divergences: number;
  /** modele giden gürültü parçası */
  noise: number;
}

/** replay dilim 2 (v0.10.2581) — Go: api.evalReplayNoiseSummary (gürültülü kol; seed koşunun tohumu). */
export interface EvalReplayNoiseSummary {
  seed: number;
  pass: number;
  fail: number;
  notGradable: number;
  calls: number;
  divergences: number;
  divergenceRate: number;
  noise: number;
}

/** replay dilim 1 — Go: api.evalReplaySummary (sayaçlar koşu düzeyinde; lossy = tur). */
export interface EvalReplaySummary {
  pass: number;
  fail: number;
  notGradable: number;
  lossy: number;
  calls: number;
  divergences: number;
  divergenceRate: number;
  turns: EvalReplayTurn[];
  /** replay dilim 2 (v0.10.2581) — gürültülü kol (yok = gürültü istenmedi); üst sayaçlar gürültüsüz kol. */
  noise?: EvalReplayNoiseSummary;
}

/** replay dilim 1 — Go: api.evalReplayCase (vakanın kararı). */
export interface EvalReplayCase {
  exchangeId: string;
  repeat: number;
  verdict: EvalReplayVerdict;
  reasons: string[];
  gradable: string[];
  observed: string[];
  recurred?: string[];
  lossy?: boolean;
  calls: number;
  divergences: number;
  /** replay dilim 2 (v0.10.2581) — gürültülü kol, tohum, modele giden gürültü parçası. */
  noisy?: boolean;
  seed?: number;
  noise?: number;
}

/** replay dilim 1 — POST /api/ai/failed-turns/replay cevabı (202). */
export interface ReplayStartResponse {
  run: EvalRunSummary;
  missing: string[];
  lossy: number;
  notGradable: number;
  /** replay dilim 2 (v0.10.2581) — noise=true isteğinde: tohum, havuz boyu, planlanan parça. */
  noise?: { seed: number; pool: number; planned: number };
}

/** v0.10.2533 — koşu özetinin döngü-önce ve araç sayımı (pay / payda). */
export interface EvalPathScore {
  loopFirstPass: number;
  loopFirstN: number;
  toolOk: number;
  toolN: number;
  argsOk: number;
  argsN: number;
  /** v0.10.2553 — çekimserlik seti: beklentisi tutan tur / taşıyan tur (yok = ölçülmedi). */
  abstainOk?: number;
  abstainN?: number;
}

/** v0.10.2513 — koşu başına düşünme seçimi ('' = canlı davranış). */
export type EvalThinking = '' | 'on' | 'off';

/** Koşu başına kanıt kipi; canlı ayarı değiştirmez ('' = dokunma). */
export type EvalEvidence = '' | 'off' | 'shadow' | 'on';

/** v0.10.2513 — koşu isteğinin ek seçimleri (yalnız dolu alanlar gövdeye girer). */
export interface EvalRunOptions {
  /** "Servislerim" vakalarının takımı; boş = otomatik. */
  team?: string;
  thinking?: EvalThinking;
  /** v0.10.2510 — bütün vakalar klasik yoldan. */
  classicPath?: boolean;
  /** Koşu başına kanıt kipi ('' = vakanın / canlı ayarın kipi). */
  evidence?: EvalEvidence;
}

/** v0.10.2111 (kalite döngüsü D6) — gece kalite işinin önerdiği aday vaka
 *  (Go evalsetCandidate). Kabul edilmemiş aday `ttlDays` gün sonra listeden düşer. */
export interface EvalsetCandidate {
  id: string;
  exchangeId: string;
  /** Puanlanan gün (YYYY-MM-DD, UTC). */
  day: string;
  answeredAt: string;
  question: string;
  answer: string;
  score: number;
  signals: string[];
  tier: string;
  model: string;
  anyOfTools: string[];
  mustNotContain: string[];
  createdAt: string;
  accepted: boolean;
  acceptedBy?: string;
  acceptedAt?: string;
  /** v0.10.2468 — 'promoted' = admin'in terfi ettirdiği tur (günlük koşuya girmez). */
  source?: string;
  expectTier?: string;
  expectRoute?: string;
  mustContain?: string[];
  anonymized?: boolean;
}

/** GET /api/ai/evalset/candidates */
export interface EvalsetCandidateList {
  candidates: EvalsetCandidate[];
  ttlDays: number;
}

/** Araç dizisi örneğinin adımı (Go cosrelearn.ToolExampleStep): araç adı + şablonlanmış argümanlar. */
export interface ToolExampleStep {
  tool: string;
  args?: Record<string, string>;
}

/** Araç dizisi örneği (Go cosrelearn.ToolExample; saved_views page='cosre_tool_example'). */
export interface ToolExample {
  v: number;
  id: string;
  team: string;
  questionTpl: string;
  tokens: string[];
  answerClass?: string;
  skills?: string[];
  steps: ToolExampleStep[];
  model?: string;
  catalogVer?: string;
  /** Kaynak turun anı (unix ms). */
  at: number;
  builtAt: number;
  hidden?: boolean;
  fromEx?: boolean;
  grounded?: boolean;
}

/** GET /api/ai/tool-examples (Go api toolExampleList). */
export interface ToolExampleList {
  mode: 'off' | 'shadow' | 'on';
  poolMax: number;
  examples: ToolExample[];
}

/** v0.10.2106 — evalset koşusunun sohbet yolu (ai_eval_runs.path). */
export type EvalRunPath = 'v1' | 'v2';

/** Fikstürün `expect` nesnesi AYNEN (evalExpect JSON etiketleri). */
export interface EvalExpect {
  mustContain?: string[];
  mustNotContain?: string[];
  knownEntities?: string[];
  knownTeams?: string[];
  maxUnknownEntities?: number;
  intent?: string;
  intentService?: string;
  /** Ölçü, kapı değil: aşılması vakayı KALDIRMAZ. */
  maxLatencyMs?: number;
  verdicts?: string[];
  minEvidenceCitationRate?: number;
  /** v0.10.1316 — ajan kipi (mode "agent") beklentileri. expectedTools ajan
   *  kipinde KAPI (her biri en az bir kez başarıyla), tek çağrıda bilgi;
   *  maxTokens ölçü (aşılması kaldırmaz). */
  expectedTools?: string[];
  keyFacts?: string[];
  anyOfTools?: string[];
  forbiddenTools?: string[];
  maxToolCalls?: number;
  expectTier?: string;
  maxTokens?: number;
  /** v0.10.1476 — intent'e ek kabul edilen niyetler; cevap uzunluk tavanı (rune). */
  intentAnyOf?: string[];
  maxAnswerRunes?: number;
  /** v0.10.2533 — beklenen argümanlar: satırın araçlarından biri bu argümanlarla çağrılmalı. */
  expectArgs?: { tools: string[]; args: Record<string, string> }[];
}

/** v0.10.1316 — ajan vakası izinin bir adımı (Go evalAgentStep). Argüman
 *  ≤256 B, önizleme ≤512 B (rune-güvenli). origin: '' model · 'guided'
 *  sunucu ön-yüklemesi. */
export interface EvalAgentStep {
  i: number;
  tool: string;
  origin?: string;
  args: string;
  ok: boolean;
  skipped: boolean;
  ms: number;
  bytes: number;
  preview: string;
}

/** v0.10.1316 — ajan vakasının izi (Go evalAgentTrail, ≤8 KiB JSON).
 *  tier: aisurface kademesi (loop, guided, intent …); calls = denenen araç
 *  çipi (executed + skipped); steps en çok 12 (stepsTruncated). overruns:
 *  ölçü aşımları (token / süre) — vakayı kaldırmaz. */
export interface EvalAgentTrail {
  tier: string;
  /** v0.10.1476 — "sentetik → canlı" servis bağlaması (sentetik ad katalogda yoksa). */
  bound?: string;
  route?: string;
  rounds: number;
  calls: number;
  executed: number;
  skipped: number;
  modelCalls: number;
  inputTokens: number;
  outputTokens: number;
  cachedTokens: number;
  capped: boolean;
  deep?: boolean;
  overruns?: string[];
  steps: EvalAgentStep[];
  stepsTruncated?: boolean;
  /** v0.10.2468 — gölge doğrulama özeti ve alıntı denetimi (yoksa ölçülmedi). */
  verify?: { checked: number; verified: number; derived: number; mismatch: number; mismatches?: string[] };
  quoteChecked?: number;
  quoteMismatch?: number;
}

/** Bir vakanın sonucu (GET /runs/{id} `cases`). Girdi 8 KiB, cevap 16 KiB'de
 *  rune-güvenli kırpılır; kırpıldıysa *Truncated true. */
export interface EvalCaseResult {
  id: string;
  surface: string;
  why: string;
  ok: boolean;
  skipped: boolean;
  skipReason: string;
  latencyMs: number;
  fails: string[];
  unknownEntities: number;
  rubricTotal: number;
  profileId: string;
  model: string;
  input: string;
  inputTruncated: boolean;
  answer: string;
  answerTruncated: boolean;
  /** Taşıma / sağlayıcı hatası metni (varsa). */
  error: string;
  expect: EvalExpect;
  /** v0.10.1311 — vakanın araç seti; döngü dışı yüzey ''. */
  toolset?: AIToolset;
  /** v0.10.1316 — 'agent' = canlı ajan döngüsünde koştu (iz `agent`'ta); yok = tek çağrı. */
  mode?: 'agent' | 'conversation';
  agent?: EvalAgentTrail;
  /** v0.10.1476 — altyapı hatası sınıfı (skipped ile; vaka puanlanmadı). */
  infraError?: string;
  /** v0.10.2468 — ajan vakasının düşünme yüzeyi ve kipi ("guided=off"). */
  thinking?: string;
  /** v0.10.2496 — döngü-önce setinin kullanım alanı (karne satırı); yok = setsiz vaka. */
  useCase?: string;
  /** replay dilim 1 — başarısız tur yeniden koşusunun kararı. */
  replay?: EvalReplayCase;
  /** Konuşma vakasının turları (Go evalConvTurnResult); burada yalnız
   *  cevaplayan kademe / rota okunur. Eski koşuda alanlar boş. */
  turns?: { tier?: string; route?: string }[];
}

/** Karşılaştırmanın bir tarafı (koşu künyesi). */
export interface EvalCompareSide {
  id: string;
  startedAt: string;
  model: string;
  promptVersion: string;
  appVersion: string;
  pass: number;
  fail: number;
  total: number;
  /** v0.10.1311 — koşunun araç seti ('' = döngü yüzeyi yok / eski koşu). */
  toolset?: AIToolset;
  /** v0.10.2106 — ajan vakalarının sohbet yolu; farklı yollu iki koşu kıyaslanamaz. */
  path?: EvalRunPath;
  /** v0.10.1316 — ajan vakalarının araç çağrısı / token ortalaması; null = ajan vakası yok. */
  toolCallsMean?: number | null;
  tokensMean?: number | null;
}

export interface EvalCompareCase {
  id: string;
  surface: string;
}

export interface EvalCompareDelta extends EvalCompareCase {
  /** Rubrik toplamı (0..1). */
  before: number;
  after: number;
}

/** GET /api/ai/evalset/compare?base=&head= — evalrubric.Diff sarmalı.
 *  `note` FormatDiff anlamını Türkçe taşır (model farkı, aynı prompt
 *  sürümü gürültü tabanı …). */
export interface EvalCompare {
  comparable: boolean;
  note: string;
  base: EvalCompareSide;
  head: EvalCompareSide;
  rubricMeanDelta: number;
  newlyFailing: EvalCompareCase[];
  /** v0.10.2628 — iki koşuda da kalan vakalar (kalıcı). Eski sunucuda yok. */
  stillFailing?: EvalCompareCase[];
  newlyPassing: EvalCompareCase[];
  regressed: EvalCompareDelta[];
  improved: EvalCompareDelta[];
  onlyInBase: string[];
  onlyInHead: string[];
}

export interface StatusSubscriber {
  id: string;
  email: string;
  verified: boolean;
  // Unix-ns timestamp of the last confirmation-email send. 0 =
  // never sent (e.g. operator-added verified subscriber).
  confirmSentAt?: number;
  createdAt: number;
}

// ── Synthetic monitoring ─────────────────────────────────────────────────────

export type MonitorType = 'http' | 'tcp' | 'ssl-cert' | 'keyword' | 'heartbeat';

export interface Monitor {
  id: string;
  name: string;
  type: MonitorType;
  url?: string;               // http + keyword
  method?: string;
  expectedStatus?: number;
  timeoutSec?: number;
  intervalSec: number;        // active probe period or heartbeat grace window
  enabled: boolean;
  heartbeatToken?: string;    // returned by the API on heartbeat-type monitors
  target?: string;            // tcp + ssl-cert (host:port)
  certWarnDays?: number;      // ssl-cert warn threshold (days), default 14
  keyword?: string;           // keyword type: substring asserted in the body
  keywordInvert?: boolean;    // keyword type: must NOT contain
  createdAt: number;
}

export interface MonitorResult {
  monitorId: string;
  time: number;               // unix ns
  status: 'up' | 'down' | 'degraded';
  latencyMs: number;
  httpCode?: number;
  message?: string;
  detail?: number;            // type-specific number (ssl-cert: days remaining)
}

// Per-monitor rollup over the last 1h / 24h windows. Returned by
// the list endpoint so the page can render uptime % + avg latency
// next to each card without a per-row round-trip. Missing on a
// monitor that hasn't produced a probe in the last 24h.
export interface MonitorStats {
  uptime1h: number;        // 0..100
  uptime24h: number;       // 0..100
  avgLatencyMs1h: number;
  avgLatencyMs24h: number;
  probes24h: number;       // sample size for the 24h numbers
}

// List API rolls the latest result + stats into the row so the list
// page renders without an extra round-trip per monitor.
export interface MonitorRow extends Monitor {
  /** Son sonuç / istatistik okunamadı. */
  statsFailed?: boolean;
  lastResult?: MonitorResult;
  stats?: MonitorStats;
}

export type ComponentHealth = 'operational' | 'degraded' | 'outage';
export interface StatusComponent {
  name: string;
  status: ComponentHealth;
  message?: string;
  latencyMs?: number;
  // Free-form extras shown alongside the row — version, address, db
  // name, queue depth, etc. Values are strings so the UI doesn't need
  // per-component formatting logic.
  info?: Record<string, string>;
  // Per-second ingest rate; only set on ingest queue components.
  ratePerSec?: number;
}
export interface SystemStatus {
  status: ComponentHealth;
  checkedAt: string;       // RFC 3339
  components: StatusComponent[];
}

// One row of the per-operation aggregate on the service detail page.
// Matches chstore.OperationSummary.
export interface OperationSummary {
  name: string;
  // v0.10.1023 — yalnız /api/services/{name}/operations/routes doldurur
  // (Go OperationSummary.Route, omitempty): çıplak HTTP fiili adlı span'in
  // http_route'u. `name` gerçek span adı olarak kalır; bundle satırlarında yok.
  route?: string;
  spanCount: number;
  errorCount: number;
  errorRate: number;
  avgDurationMs: number;
  p50DurationMs: number;
  p95DurationMs: number;
  p99DurationMs: number;
  apdex: number;
  // Call-rate buckets over the same window as the aggregate — up to
  // chstore.SparklineBuckets (120) slots; the MV-grain floor makes
  // short windows ship fewer, real slots, so derive the axis from
  // array length (M4 granular sparklines). Rendered inline in
  // the table as a small SVG so the operator can spot a slow-burn
  // vs. spike pattern without leaving the page.
  sparkline?: number[];
  // v0.5.392 — companion error + p99 sparklines on the same
  // bucket grid. Drives the per-row metric drill-in modal on
  // the service detail page; both are optional (older backends
  // / raw-spans path may omit them).
  errorsSparkline?: number[];
  p99Sparkline?: number[];
  /** Dizilerin ızgarası (lib/sparkline SparkGrid): i. dilim sparkFromSec + i × sparkStepSec'te başlar. */
  sparkFromSec?: number;
  sparkStepSec?: number;
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan dilim çizilmez. */
  settledToSec?: number;
  // v0.9.60 (Elastic-parity Operations) — latency hücresinin
  // percentile-seçicili sparkline'ı + compare=prior alanları.
  avgSparkline?: number[];
  p50Sparkline?: number[];
  p95Sparkline?: number[];
  hasPrior?: boolean;
  priorSpanCount?: number;
  priorErrorCount?: number;
  priorErrorRate?: number;
  priorAvgDurationMs?: number;
  priorP50DurationMs?: number;
  priorP95DurationMs?: number;
  priorP99DurationMs?: number;
  priorSparkline?: number[];
  priorErrorsSparkline?: number[];
}

// v0.10.1023 — Operations tablosunun satır modeli (yalnız FE). Çıplak fiil
// satırı rota satırlarına bölündüğünde rotasız span'leri taşıyan artık satır
// `route: ''` + splitResidual ile işaretlenir: Traces/Explore bağlantısı ona
// `http.route NOT EXISTS` ekler (bölünmemiş ham satır eklemez).
export interface OperationRow extends OperationSummary {
  splitResidual?: boolean;
}

// GET /api/services/{name}/operations/routes — Go opRoutesResponse
// (internal/api/service_operation_routes.go). covered=false: bölme yok
// (env seçili, pencere spanmetrics_1m kapsamı dışında ya da 5 dk'dan kısa).
// truncated: satır tavanına ulaşıldı — tarayıcı bölme yapmaz.
export interface OperationRoutesResponse {
  rows: OperationSummary[];
  covered: boolean;
  truncated?: boolean;
}

// v0.10.1023 (inceleme R1/R2) — rota okumasının KİMİN için yapıldığı: servis +
// bundle'ın çekildiği pencere + env. Yanıt bu damgayla saklanır; tablo yalnız
// damgası bundle'ın (servis, pencere, env) üçlüsüyle birebir eşleşen yanıtı
// kullanır (pages/service/operationRoutes.ts routeRowsForBundle).
export interface OperationRoutesFor {
  svc: string;
  from: number;
  to: number;
  env: string;
}

export interface OperationRoutesResult {
  for: OperationRoutesFor;
  resp: OperationRoutesResponse;
}

// One 5-minute bucket from the service_summary_5m MV — used to render
// the sparkline thumbnails next to each service row.
export interface SparklineBucket {
  t: number;       // unix ns (bucket start)
  spans: number;
  errs: number;
  avgMs: number;
  p99Ms: number;
}

export interface Exception {
  type: string;
  message: string;
  service: string;
  count: number;
  lastSeen: number;         // unix nanoseconds
  sampleTraceId: string;
  sampleSpanId: string;
}

export interface ServiceEdge {
  source: string;
  target: string;
  callCount: number;
  errorRate: number;
  avgMs: number;
}

export interface TraceRow {
  traceId: string;
  rootName: string;
  /** v0.10.756 — kök span'ın http_route'u; çıplak fiil adı için gösterim adı (lib/opDisplayName). */
  rootRoute?: string;
  serviceName: string;
  startTime: number;     // unix nanoseconds
  durationMs: number;
  spanCount: number;
  hasError: boolean;
  // v0.10.218 — hatalı span sayısı (omitempty: 0 iken yok). Status
  // hücresi "ERROR · N span" ipucu; eski (önbellekli) yanıtlarda alan
  // yoksa yalnız rozet çizilir.
  errorSpans?: number;
  // User-requested attribute values (one per `extraAttrs` query
  // param key). Missing/empty values surface as ""; the UI renders
  // them as "—" so empty rows still align visually.
  extras?: Record<string, string>;
}

export interface TracesResponse {
  // v0.10.2466 — okuma bütçesi aşıldı: liste KISMİ (500 yerine). coveredFromNs
  // = bu andan sonra başlayan trace'ler eksiksiz (yoksa hiçbir basamak bitmedi).
  // longWaitSec > 0 → "Daha uzun bekle" düğmesi o bütçeyle sunulur.
  partial?: TracesPartial;
  // v0.10.329 — boş liste öz-teşhisi: aynı filtreyle eşleşen SPAN sayısı (yalnız boş sonuçta).
  emptyDiag?: {
    matchingSpans: number; error?: string;
    /** v0.10.852 — trace-düzeyi sayım tavana (10.000) çarptı; matchingSpans kırpılmış, "≥" göster. */
    matchingCapped?: boolean;
    // v0.10.530 — servisin YÜKLEMSİZ ham span sayısı (yalnız servis seçili ∧
    // matchingSpans=0): >0 = yüklem (arama/çip) eşleşmiyor, 0 = ham veri bu
    // pencerede yok (saklama/ingest). undefined = ölçülmedi.
    serviceSpans?: number; serviceSpansError?: string;
    // v0.10.339 — terfi kolonu uyuşmazlığı: filtre terfi kolonuna derlenmiş
    // ama kolon bu değeri taşımıyor (host = replika). promotedFallback: aynı
    // istek dizi yoluyla yeniden koştu ve satırlar ondan geldi; sunucu
    // haritayı askıya aldı.
    promotedKeys?: string[];
    promotedHosts?: { host: string; col: number; arr: number }[];
    promotedFallback?: boolean;
    promotedProbeError?: string;
    promotedFallbackError?: string;
  };
  // Absent in the default ("skip") count mode — clients should treat
  // missing-or-undefined as "unknown" and rely on `hasMore` for paging.
  total?: number;
  traces: TraceRow[];
  // True when the backend pulled Limit+1 rows and the extra row was
  // dropped — i.e. "there's at least one more page after this one".
  hasMore?: boolean;
  // v0.8.369 (Dynatrace-style sort): present when a non-time sort was
  // ranked within the newest-N recency slice instead of the whole
  // window — the UI shows a "ranked within newest N" hint. Absent =
  // exact/global ordering.
  rankedWithinRecent?: number;
  // v0.10.342 — kimlik-önce arama: arama terimi tek parçalı bir kimlikse
  // (function_id, trace id) önce terfi/facet anahtarlarında eşitlik denendi.
  // hits>0 → liste o trace'ler; 0 → alt-dize araması eskisi gibi koştu.
  identity?: {
    keys: string[]; skipped?: string[]; matchedKey?: string; hits: number; bounded?: boolean; traceId?: boolean; error?: string;
    // v0.10.344 — kimlik değerindeki zaman (yyyyMMddHHmmss) çapa: arama ±12 s
    // penceresinde koştu (seçili aralıktan bağımsız); bulunamadıysa alt-dize
    // taramasına düşülmedi.
    anchorMs?: number; windowFromNs?: number; windowToNs?: number;
  };
  /** v0.10.124 — pencere trace_summary_5m'de boş bir güne değiyor; liste
   *  ham span'lerden okundu (daha yavaş). Tarihçe sihirbazı doldurunca
   *  kaybolur. */
  mvGap?: boolean;
  // v0.9.297 — present when the backend could NOT afford the requested
  // window and halved it to answer at all. The rows below describe
  // [narrowedFromNs, to], not the range the operator picked; a top-N
  // over a smaller window is a different answer, not a slower one.
  narrowedFromNs?: number;
}

// FAZ 2 (traces attribute columns) — response of the phase-2-only
// GET /api/traces?traceIds= enrichment call: attribute values keyed by
// trace id, then by requested attribute key. Every requested key is
// present per trace ('' when the trace doesn't carry it) so the client
// can mark it fetched and never refetch in a loop.
export interface TracesExtrasResponse {
  extras: Record<string, Record<string, string>>;
}

export interface SpanEvent {
  name: string;
  timeNano: number;
  attributes: Record<string, string>;
}

export interface SpanRow {
  traceId: string;
  spanId: string;
  parentSpanId: string;
  name: string;
  kind: string;
  serviceName: string;
  hostName: string;
  startTime: number;     // unix nanoseconds
  endTime: number;       // unix nanoseconds
  durationMs: number;
  statusCode: string;    // 'ok' | 'error' | 'unset'
  statusMessage: string;
  attributes: Record<string, string>;
  resourceAttributes: Record<string, string>;
  events: SpanEvent[] | null;
  scopeName: string;
  dbSystem?: string;
  dbStatement?: string;
  httpMethod?: string;
  httpRoute?: string;
  httpStatus?: number;
  peerService?: string;
  // v0.10.1525 — DB span kimliği (chstore.StampDBSpanIdentity, yalnız trace
  // yükünde): Databases sayfalarının üçlüsü (dbSystem + dbInstance + dbName)
  // ve ifade kimliği (stmt_hash, ondalık dizge). DB olmayan span'de yok.
  dbInstance?: string;
  dbName?: string;
  dbStmtHash?: string;
}

// v0.10.275 — chstore.TraceNode / TraceServiceSummary / TraceAnalysis birebir.
export interface TraceNode {
  spanId: string; parentSpanId?: string;
  depth: number; order: number;
  childCount: number; subtreeCount: number; subtreeErrors: number;
  subtreeNs: number; selfNs: number; critical?: boolean;
}
export interface TraceServiceSummary {
  service: string; spanCount: number; errorCount: number;
  selfNs: number; selfPct: number; entryCount: number;
}
export interface TraceAnalysis {
  v: number; nodes: TraceNode[];
  criticalNs: number; criticalIds: string[];
  services: TraceServiceSummary[];
  rootSpanId: string; orphanCount: number; truncated: boolean;
  /** v0.10.2544 — kısmi trace'te toplamlar MV'den (tam trace'te yok). */
  totals?: TraceTotals;
}

/** v0.10.2544 — trace toplamları toplu kaynaktan (trace_summary_5m). */
export interface TraceTotals { spans: number; errors: number; startNs: number; endNs: number; durationMs: number }

/** v0.10.2544 — çok büyük trace kısmi açıldı (Go chstore.TraceDetailPartial).
 *  total 0 = toplam bilinmiyor (kısmi kip okuma hatasından geldi). */
export interface TraceDetailPartial {
  total: number; shown: number; errorsShown: number; firstN: number;
  reason: 'too_large' | 'read_timeout' | 'read_memory' | 'read_failed' | 'trimmed';
  totals?: TraceTotals;
  /** v0.10.2548 — gösterilen dilim (Go chstore.TracePage); Tempo kırpmasında yok. */
  page?: TracePage;
}

/** v0.10.2548 — dilim künyesi: 1 tabanlı sıra (zaman, span_id), zaman aralığı,
 *  gezinme imleçleri ("b:<ns>:<span>" / "a:<ns>:<span>"). */
export interface TracePage { from: number; to: number; startNs: number; endNs: number; prev?: string; next?: string; cursor?: string }

/** v0.10.2548 — GET /api/traces/{id}/timeline (Go chstore.TraceTimeline). */
export interface TraceTimelineBucket { startNs: number; spans: number; errors: number }
export interface TraceTimeline { startNs: number; endNs: number; bucketNs: number; total: number; errors: number; buckets: TraceTimelineBucket[];
  /** v0.10.2551 — bütün trace'in servis sayısı; servicesCapped → alt sınır. */
  services?: number; servicesCapped?: boolean }

/** v0.10.2548 — GET /api/traces/{id}/steps (Go chstore.TraceSteps). */
export interface TraceStep { service: string; name: string; calls: number; totalNs: number; avgNs: number; p95Ns: number; maxNs: number; errors: number }
export interface TraceSteps { steps: TraceStep[]; groups: number; groupsCapped: boolean; total: number }
/** v0.10.2548 — GET /api/traces/{id}/steps/samples (Go chstore.TraceStepSamples). */
export interface TraceStepSample { spanId: string; timeNs: number; durationNs: number; error: boolean }
export interface TraceStepSamples { slowest: TraceStepSample[]; errors: TraceStepSample[] }

/** v0.10.2549 — GET /api/traces/{id}/groups (Go chstore.TraceGroups): yolun
 *  çocuk grupları. Grup = adım özetinin satırı (ORTAK tip) + çubuk aralığı. */
export interface TraceGroupKey { service: string; name: string; /** v0.10.2553 — yalnız ilk halka: yetim dalı. */ orphan?: boolean }
export interface TraceGroup extends TraceStep { firstNs: number; lastEndNs: number; hasChildren: boolean; /** v0.10.2553 — kök düzeyin yetim düğümü. */ orphan?: boolean }
export interface TraceGroups { path: TraceGroupKey[]; groups: TraceGroup[]; total: number; groupsCapped: boolean; traceTotal: number }

/** v0.10.2525 — kod + span'de görülen anahtar yazımı (Go traceHeaderCode). */
export interface TraceHeaderCode { key: string; code: string }

/**
 * v0.10.2525 — trace başlığı çiplerinin kodları, SUNUCUDA seçilir (Go
 * trace_header_codes.go; kod biçimi kuralı traceBizCode, trace açıklamasıyla
 * tek tanım). function / channel: kök → giriş → kalan span'lerdeki ilk kod;
 * functionCodes: span sırasıyla tekil fonksiyon kodları (≤5).
 */
export interface TraceHeaderCodes {
  function?: TraceHeaderCode;
  channel?: TraceHeaderCode;
  functionCodes: TraceHeaderCode[];
}

export interface TraceDetailResponse {
  traceId: string;
  spans: SpanRow[];
  /** v0.10.2525 — span'li gövdelerde; mv_only / boş gövdede yok. */
  headerCodes?: TraceHeaderCodes;
  // v0.9.457 (dürüstlük A2) — 50k span tavanı doldu; spanTotal MV
  // stub'ından gerçek sayı (best-effort, yoksa yalnız capped bilinir).
  spanCapped?: boolean;
  spanTotal?: number;
  /** v0.10.2544 — çok büyük trace kısmi (ilk N + kök/hata span'leri). */
  partial?: TraceDetailPartial;
  /** v0.10.2546 — tel biçimi: tekil kaynak sözlükleri (span.resIdx). api.trace /
   *  api.traceBundle çözer (lib/traceWire.ts); çözülmüş gövdede YOK. */
  resources?: Array<Record<string, string>>;
  // v0.5.208 — "clickhouse" when the trace was resolved from
  // Coremetry's own store, "tempo" when it came from the
  // external Tempo backend fallback (Coremetry sampled it out).
  // v0.6.34 — "mv_only" when raw spans aged out past the 30-day
  // TTL but trace_summary_5m still holds the aggregate stats
  // (90-day retention). The frontend renders an honest "trace
  // aged out, only aggregates remain" pane instead of a blank
  // waterfall in that case. `stub` carries the aggregate stats.
  // v0.10.810 — "clickhouse_all_replicas": Distributed okuma 0 span döndü,
  // spanlar tüm replikalardan toplandı (replika ıraksaması); replicaMiss=true.
  source?: 'clickhouse' | 'tempo' | 'mv_only' | 'clickhouse_all_replicas';
  replicaMiss?: boolean;
  /** v0.10.810 — mv_only sebebi: TTL dışı (aged_out) ya da TTL içinde ama ham span hiçbir replikada yok (replica_miss). */
  stubReason?: 'aged_out' | 'replica_miss';
  // v0.10.275 (trace view Dilim 1b) — ağaç + kritik yol + öz süre + servis
  // özeti sunucuda (chstore.BuildTraceAnalysis). Eski gövdelerde yok.
  analysis?: TraceAnalysis;
  stub?: {
    rootService: string;
    rootName: string;
    startTimeNs: number;
    endTimeNs: number;
    spanCount: number;
    errorCount: number;
    durationMs: number;
  };
}

// v0.10.1883 (Log Search Faz 3 dilim 3.4) — POST /api/logs/trace-preview
// (internal/api/logs_trace_preview.go tracePreview). Beş durum; servis sayısı yok.
export type TracePreviewState = 'found' | 'pending' | 'sampled' | 'unrecognized' | 'error';
export interface TracePreview {
  state: TracePreviewState;
  rootService?: string;
  rootName?: string;
  startNs?: number;
  durationMs?: number;
  spanCount?: number;
  errorCount?: number;
}
export interface TracePreviewResponse {
  /** İstemcinin gönderdiği yazımla anahtarlı. */
  traces: Record<string, TracePreview>;
  window?: { fromNs: number; toNs: number };
}

// v0.10.1882 (Log Search Faz 3 dilim 3.3) — satırın exception GÖSTERİM özeti
// (internal/logstore/exception_summary.go ExceptionSummary; yalnız ES log yolu).
export interface LogException {
  type: string;
  message?: string;
  cause?: string;
  /** resource | timeout | connectivity | database | null | auth */
  class?: string;
  /** "Yalnız kritik hatalar": kaynak tükenmesi ya da FATAL. */
  critical?: boolean;
  /** Stack'in okunduğu öznitelik; yoksa gövde. */
  stackField?: string;
  frames: number;
  appFrames: number;
  /** Stack metninin uygulama çerçevesi satır indeksleri. */
  appLines?: number[];
  /** En üstteki ≤3 uygulama çerçevesi (kısa). */
  top?: string[];
}

export interface LogRow {
  id: number;
  timestamp: number;     // unix nanoseconds
  severity: number;
  severityText: string;
  body: string;
  serviceName: string;
  traceId: string;
  spanId: string;
  attributes: Record<string, string>;
  resourceAttributes: Record<string, string>;
  // origin (v0.8.407, frontend-only) — 'span-event' marks a pseudo
  // log row synthesized from an OTel span EVENT (exception /
  // log-bridge record) already loaded with the trace from ClickHouse.
  // Never set on backend rows; <LogTable> renders a small chip so
  // operators can tell the two sources apart when merged.
  // v0.10.602 — 'oracle': Oracle hata tablosundan (oracle_error_log) gelen
  // satır; TEK istisna olarak backend basar (/api/oracle/errors), çünkü satır
  // logstore'dan değil kendi tablosundan gelir ve rozet bunu söylemeli.
  origin?: 'span-event' | 'oracle';
  // v0.10.1831 (Log Search Faz 1 dilim 1.8) — dar `_source` ile okunan satır
  // (yalnız ES, /logs listesi): öznitelikler yalnız görünen kolonlar + satır
  // çizim alanları. docRef ("<index>/<_id>") tam dokümanı /api/logs/doc ile
  // getirir (satır açılınca).
  partial?: boolean;
  docRef?: string;
  /** v0.10.1882 — exception özeti (yalnız ES log yolu). */
  exception?: LogException;
}

// v0.10.1831 — GET/PUT /api/settings/logs-search (internal/api/logs_search_settings.go
// logsSearchSettingsResponse). maxSample = /logs örnek boyu üst sınırı.
export interface LogsSearchSettings {
  maxSample: number;
  /** v0.10.1853 — alan kenar çubuğu "İş alanları": etiket → ES alan adayları (ilk eşleşen). */
  businessFields: LogsBusinessField[];
  /** v0.10.1896 (Faz 4 dilim 4.2) — Desenler: eğilim + "ilk kez görüldü" (ek ES sorgusu); varsayılan kapalı. */
  patternInsights?: boolean;
  defaults: { maxSample: number };
  min: number;
  hardCap: number;
  sampleDefault: number;
}

// v0.10.1853 (Log Search Faz 2 dilim 2.2) — system_settings logs_search.businessFields girdisi.
export interface LogsBusinessField {
  label: string;
  fields: string[];
}

// OracleLogsResponse — v0.10.602: GET /api/oracle/errors (oracle_logs_routes.go).
// enabled:false = etkin Oracle kaynağı yok (CH'ye gidilmedi) — "satır yok"
// DEĞİL; panel bunu ayırt eder.
export interface OracleLogsResponse {
  enabled: boolean;
  logs: LogRow[];
  total: number;
}

// TraceBundleResponse — v0.10.672: GET /api/traces/{id}/bundle
// (trace_bundle.go, kiosk modu). /api/traces/{id} alanları + log ve Oracle
// bacakları TEK gövdede; log penceresi sunucuda span'lerden kuruldu
// (`window`, unix ns) — istemci penceresiz istek atmaz. `logs` /api/logs
// tel şekliyle aynı (degraded/reason dahil); `oracle` /api/oracle/errors
// şekli + kendi degraded/reason'ı. `truncated` dürüstlük bayrakları:
// spans = 50k tavanı, logs = total > sayfa ya da alt-sınır, oracle = limit
// doldu (Oracle ucu kesilme sinyali taşımadığı için sezgisel).
export interface TraceBundleResponse extends TraceDetailResponse {
  logs: LogsResponse;
  oracle: OracleLogsResponse & { degraded?: boolean; reason?: string };
  truncated: { spans: boolean; logs: boolean; oracle: boolean };
  window?: { from: number; to: number };
  logLimit: number;
}

export interface LogsResponse {
  total: number;
  logs: LogRow[];
  // nextCursor = opaque keyset cursor for the next page. Empty /
  // omitted (Go `omitempty`) on the last page — the UI stops
  // paging when it's absent. Pass it back verbatim as LogsParams.after.
  nextCursor?: string;
  // v0.8.332 (pivot Phase 3) — the trace-logs path (?traceId=) degrades to
  // HTTP 200 {degraded:true, reason} + empty lists instead of a 5xx when the
  // log backend is slow/unreachable (api_logs.go, pivot Phase 2). The Trace
  // Logs tab renders a warning chip; the tab never blocks.
  degraded?: boolean;
  reason?: string;
  // v0.8.400 (env-separation Phase 4) — the ES backend's honest signal
  // that ?env= was requested but NO environment field resolved in the
  // mapping (self-discovery came up empty and none is configured). The
  // results are env-UNFILTERED; /logs renders a warning chip instead of
  // silently implying a narrowed view (v0.8.398 honesty pattern).
  envUnapplied?: boolean;
  hasTraceUnapplied?: boolean; // v0.9.1084 — ES'te yapısal trace alanı yok, with-trace filtresi uygulanamadı
  // ── Honesty envelope (v0.9.288), ES backend only ────────────────
  // partial — ES hit its 10s SOFT timeout or lost shards, so it
  // returned what it had computed. Every count here is a subset. At
  // 10B docs/day this is the realistic outcome of a heavy search, not
  // an edge case, and it used to be presented as a complete answer.
  partial?: boolean;
  // shardsFailed — how many shards did not answer.
  shardsFailed?: number;
  // totalIsLowerBound — `total` is "at least", not "exactly". ES is
  // asked for track_total_hits: 10000 and answers relation "gte" past
  // that cap. The identical field from the CH backend IS exact, so the
  // label has to say which one it is.
  totalIsLowerBound?: boolean;
  // v0.10.944 / v0.10.1477 — backend'in uygulayamadığı istenmiş süzgeçler
  // (logstore.Page.UnappliedFilters): 'team' = takım alanı yapılandırılmamış
  // ya da CH backend'i; sonuçlar o boyutta SÜZÜLMEMİŞTİR.
  unappliedFilters?: string[];
  // v0.10.1819 (Log Search Faz 1 dilim 1.3) — aramanın ES'te çalıştığı dil:
  // 'kql' = KQL yazımları kanonik Lucene'e çevrildi; 'lucene' = metin aynen
  // gitti (Lucene'e özgü sözdizimi ya da URL `lang=lucene`). CH backend'i
  // her zaman 'kql'. Arama boşsa yok.
  queryLang?: LogsQueryLang;
  // v0.10.1834 — İSTEMCİ doldurur (useLogs queryFn): bu yanıtın Server-Timing'i
  // + tarayıcı ölçümü. Sunucu göndermez.
  loadTiming?: LoadTiming;
}

// LogsNotices'in okuduğu dürüstlük bayrakları. Canlı akışın `notes` olayı
// yalnız *Unapplied alanlarını taşır (logstream_broker.go tailNotes).
export type LogsNoticeFlags = Partial<Pick<LogsResponse,
  'envUnapplied' | 'hasTraceUnapplied' | 'unappliedFilters' | 'partial' | 'shardsFailed' | 'degraded' | 'reason'>>;

// v0.10.1819 — sorgu çubuğu dil rozeti (KQL / Lucene).
export type LogsQueryLang = 'kql' | 'lucene';

// v0.10.1820 (Log Search Faz 1 dilim 1.4) — /logs yerel sorgu geçmişi girdisi
// (lib/logsQueryHistory.ts; localStorage, kullanıcı + tarayıcı başına son 20).
export interface LogsQueryHistoryEntry {
  q: string;
  /** Son uygulanma anı (unix ms). */
  at: number;
}

// v0.10.1830 (Log Search Faz 1 dilim 1.7) — doküman tablosu görünüm seçenekleri
// (lib/logsDisplay.ts; URL `rh`, `hh`, `den`, `pp`). Satır/başlık yüksekliği
// satır sayısı (1 = tek satır + …, 2/3 = kırpma, 'auto' = tam sarma).
export type LogsLines = 1 | 2 | 3 | 'auto';
export type LogsDensity = 'compact' | 'normal' | 'expanded';
export type LogsPageSize = 50 | 100 | 250 | 500;
export interface LogsDisplay {
  rowLines: LogsLines;
  headerLines: LogsLines;
  density: LogsDensity;
  pageSize: LogsPageSize;
}

// v0.10.1834 — akışlı yükleme göstergesi (lib/serverTiming.ts): sunucunun
// Server-Timing'i (total / es / cache — v0.10.1817) + tarayıcı ölçümü.
export interface LoadTiming {
  totalMs?: number;
  esMs?: number;
  cache?: string;
  clientMs: number;
}
export interface LoadPhase {
  state: 'loading' | 'done' | 'error' | 'canceled';
  timing?: LoadTiming;
}

// v0.10.1833 — /logs çoklu alan sıralama anahtarı (URL `sort`; lib/logsSort.ts).
export interface LogsSortKey {
  field: string;
  desc: boolean;
}

// v0.10.1832 — GET/PUT /api/preferences/{key}/display gövdesi
// (internal/api/preferences_display.go displayPrefBody). Sunucu şekli:
// değerler URL yazımında (rh/hh "1|2|3|auto"); bilinmeyen değer okumada düşer.
export interface DisplayPref {
  v: 1;
  rh?: string;
  hh?: string;
  den?: string;
  pp?: number;
  smp?: number;
}

// v0.10.1818 (Log Search Faz 1 dilim 1.2) — log sorgusu sözdizimi reddinin
// 400 gövdesi (internal/api/logs_query_error.go logQueryErrorBody). pos =
// kullanıcının yazdığı sorguda 0 tabanlı KARAKTER indeksi; yalnız güvenilirken
// gelir. detail = arka ucun gerekçe cümlesi; raw yalnız admin'e.
export interface LogQueryError {
  error: string;
  pos?: number;
  detail?: string;
  raw?: string;
  // v0.10.1821 — 'precheck' = sorgu arka uca hiç gitmedi; 'backend' = arka ucun reddi.
  stage?: 'precheck' | 'backend';
  // v0.10.1833 — sıralama reddinde sıralanamayan alan (logs_sort.go).
  field?: string;
}

// v0.10.1477 — /api/logs/my-team (internal/api/logs_team.go logsMyTeamPayload).
// team '' = kullanıcının takımı yok / kimliksiz; available = takım alanı
// yapılandırılmış VE log backend'i Elasticsearch (otomatik varsayılan yalnız o
// zaman devreye girer).
export interface LogsMyTeam {
  team: string;
  available: boolean;
  fields: string[];
}

// v0.10.1855 (Log Search Faz 2 dilim 2.4) — GET /api/logs/scope
// (internal/api/logs_scope.go logsScopePayload). available=false → log yolu
// ES değil (CH): kapsam özelliği kapalı. scoped=false → reason (no_team /
// no_services / no_identity / error) ve /logs servis seçimi ister.
export interface LogsScopeService {
  name: string;
  /** green | yellow | red; yoksa son 5 dk span yok. */
  health?: 'green' | 'yellow' | 'red';
  healthReason?: string;
  errorRate?: number;
  openProblems?: number;
}
export interface LogsScope {
  /** Okunamayan bölümler: red | problems. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  available: boolean;
  scoped: boolean;
  reason: string;
  team?: string;
  services: LogsScopeService[];
  trimmed?: number;
}

// /api/notifications/log (v0.8.247 backend, v0.8.263 UI) — one sent
// notification (email / Slack / Teams / Zoom / webhook / …) as the
// worker's notify funnel recorded it. Target carries the real
// recipient (full fidelity per operator policy); webhook URLs are
// stored host-only because the full URL embeds a live credential.
export interface NotificationLogEntry {
  id: string;
  sentAt: number;       // unix ns
  channelKind: string;  // email|slack|mattermost|teams|zoomchat|webhook|whatsapp
  channelName: string;
  target: string;
  subject: string;
  bodyPreview: string;
  relatedKind: string;  // problem|test|runbook|incident|alert|monitor|…
  relatedId: string;
  ok: boolean;
  error: string;
}

// /api/logs/fieldstats (v0.8.255) — top values of one field in the
// current slice, for the fields-panel accordion. total = docs the
// top values were drawn from (buckets + remainder) → % denominators.
/** Alan listesi neden okunamadı — internal/api/logs_fields_search.go logsFieldsError. */
export interface LogFieldsError { kind: 'unauthorized' | 'timeout' | 'unreachable' | 'error'; message: string }

/** GET /api/logs/fields. error doluysa liste okunamamıştır (HTTP 200, saklanmaz). */
export interface LogFieldsResponse {
  fields: string[];
  total?: number;
  types?: Record<string, string>;
  /** Üst değeri sayılamayan alanlar (düz metin …): değer isteği atılmaz. */
  noValues?: string[];
  backend: string;
  error?: LogFieldsError;
}

/** GET /api/logs/fields/search — kırpılmamış listede arama, en çok 100 sonuç. */
export interface LogFieldSearchResponse {
  fields: string[];
  matched: number;
  types?: Record<string, string>;
  noValues?: string[];
  error?: LogFieldsError;
}

export interface LogFieldStats {
  field: string;
  total: number;
  // selPct/basePct/lift — v0.10.509 (C5), yalnız ?errorLift=1 ile.
  values: { value: string; count: number; selPct?: number; basePct?: number; lift?: number }[];
  errorLift?: { severityMin: number; selectionTotal: number; baselineTotal: number; degraded?: boolean; reason?: string };
  // v0.8.350 (HA 🟡6) — slow/unreachable log backend degrades to HTTP 200
  // {degraded:true, reason} + empty values instead of a 5xx, same contract
  // as LogsResponse (v0.8.332). The accordion renders its empty state.
  degraded?: boolean;
  reason?: string;
  /** v0.10.413 — ES kısmi cevap (yumuşak zaman aşımı / kayıp shard): üst değerler ve payda alt küme. */
  partial?: boolean;
  shardsFailed?: number;
  /** v0.10.1852 — ES random_sampler ile sayıldı (sayımlar örnek içi, yüzdeler tutarlı); CH yolunda hiç gelmez. */
  sampled?: boolean;
  probability?: number;
  /** Üst değer neden hesaplanmadı (metin alanı …); boş `values` "değer yok" demek değildir. */
  noValues?: 'text' | 'type' | 'unknown';
}

/** v0.10.415 — GET /api/logs/context. degraded: yavaş/erişilemeyen backend → 200 + boş yarılar (api_logs.go). */
export interface LogsContextResponse {
  pivotTs: number;
  service: string;
  before: LogRow[];
  after: LogRow[];
  degraded?: boolean;
  reason?: string;
}

export interface MetricInfo {
  name: string;
  description: string;
  unit: string;
  type: string;
  // v0.9.833 — katalog satırı zenginliği. İkisi de metric_catalog
  // MV'sinden şema değişikliği OLMADAN geliyor (last_seen zaten
  // HAVING'de okunuyordu, service_name MV'nin ilk ORDER BY kolonu).
  // `?:` — v0.9.833 öncesi bir sunucuya bakan arayüz alanları
  // görmez; kolonlar o durumda "—" basar, sıfır basmaz.
  lastSeenNs?: number;
  // Sorgunun kapsamındaki farklı servis sayısı. Servis filtresi
  // açıkken tanım gereği 1'dir (satır ZATEN o çift), o yüzden kolon
  // servis seçiliyken gizlenir.
  serviceCount?: number;
  // v0.10.1837 — metadata merdiveni (Go metric_names_meta.go metricNameRow):
  // help = açıklama (CH: description, VM: /api/v1/metadata HELP);
  // typeSource = tür/birimin NEREDEN geldiği — 'inferred' "tahmini" yazılır.
  help?: string;
  typeSource?: 'catalog' | 'vm-metadata' | 'inferred';
  // Yalnız admin + includeHidden=1: pipeline drop kuralıyla listeden gizli.
  hiddenByRule?: boolean;
}

// GET /api/metrics/span-red (Go chstore/span_red_groups.go SpanREDResult aynası).
export interface SpanREDLine {
  key: string;
  calls: number;
  /** Saniyedeki istek; isteksiz adım 0. */
  rate: number[];
  /** Yüzde; isteksiz adım null. */
  errorRate: (number | null)[];
  p95Ms?: (number | null)[];
}
export interface SpanREDResult {
  tier: string;
  stepSeconds: number;
  /** unix ns; çizgiler bununla hizalı. */
  times: number[];
  total: SpanREDLine;
  groups: SpanREDLine[];
  groupsTotal: number;
  /** p95 sıralaması bu kadar aday arasında yapıldı. */
  rankPool?: number;
  minCalls?: number;
  /** Veri pencerenin başını kapsamıyorsa başladığı an (unix ns). */
  since?: number;
}

// GET /api/metrics/browse (Go metrics_browse.go browseResponse aynası).
export interface MetricsBrowseRow {
  /** Sorgunun okuduğu ad (histogramda `_bucket` serisi). */
  name: string;
  /** Ekrandaki ad (histogramda taban ad). */
  label: string;
  kind: 'counter' | 'gauge' | 'histogram' | 'summary';
  /** Tür yalnız ad son ekinden. */
  estimated: boolean;
  unit?: string;
  help?: string;
}
export interface MetricsBrowseResult {
  metrics: MetricsBrowseRow[];
  total: number;
  families: { name: string; count: number }[];
  source: 'vm' | 'clickhouse';
}

// MetricsCapabilities — v0.10.1837 GET /api/metrics/capabilities (Go
// metrics_capabilities.go metricsCapabilities aynası).
export interface MetricsCapabilityFeature {
  supported: boolean;
  reason?: string;
  reasonMsg?: StdMsg; // Go server_text.go
}
export interface MetricsCapabilities {
  source: 'vm' | 'clickhouse';
  backend: 'victoriametrics' | 'clickhouse';
  language: 'metricsql' | 'promql-subset';
  metricsql: boolean;
  instantQuery: boolean;
  metadata: { ladder: string[]; vmMetadata?: 'available' | 'unavailable' };
  /** topN · clusterScope · discoverLabels · discoverLabelValues · cardinality ·
   *  seriesSample · topQueries · queryTrace · instantQuery · hiddenByRule */
  features: Record<string, MetricsCapabilityFeature>;
  limits: {
    maxQueryLength: number; maxDataPoints: number; maxSeries?: number; maxRows?: number;
    namesPageMax: number; labelValuesMax: number; attrKeysMax: number; labelWindowMaxHours: number;
    // v0.10.1840 — keşif tavanları (audit §3.2)
    discoverLabelsMax: number; cardinalityTopNMax: number; seriesSampleMax: number; topQueriesMax: number;
  };
  /** v0.10.1838 — mode: 'topk' (VM MetricsQL pushdown) | 'post-rank' (CH, Go'da sıralama). */
  topN: { limits: number[]; default: number; max: number; ranks: string[]; mode: 'topk' | 'post-rank' };
  /** v0.10.1839 — ?cluster= neyi daraltır (CH: yalnız builder sorgusu). */
  clusterScope: { label?: string; query: boolean; selectors: boolean; promql: boolean; reason?: string; reasonMsg?: StdMsg };
}

/**
 * MetricSourceKind — hangi store cevapladı (v0.9.1150).
 * 'ch' = ClickHouse (varsayılan), 'vm' = dış VictoriaMetrics.
 */
export type MetricSourceKind = 'ch' | 'vm';

/**
 * /api/metrics/names'in sayfalı zarfı (q veya limit/offset verildiğinde).
 *
 * `source` gövdeyle BİRLİKTE geliyor — katalog rozeti bunu okur, ayrı bir
 * /api/settings çağrısı YAPMAZ: o uç admin-only (viewer rozeti hiç
 * göremezdi) ve iki istek arasında ayar değişirse rozet ekrandaki
 * satırların kaynağı hakkında yalan söylerdi.
 *
 * `?:` — v0.9.1150 öncesi bir sunucuya bakan arayüz alanı görmez ve
 * rozeti hiç basmaz (yanlış "ClickHouse" yazmaz).
 */
export interface MetricNameSearchResult {
  names: MetricInfo[];
  total: number;
  hasMore: boolean;
  source?: MetricSourceKind;
}

export interface HealthInfo {
  status: string;
  // v0.9.238 — which roles the answering pod runs. Absent on pre-v0.9.238
  // servers, so every consumer must treat `undefined` as "unknown", never
  // as "false" (main.tsx's RUM gate fails open on it).
  roles?: { ingest: boolean; api: boolean };
  spans_queued: number;
  logs_queued: number;
  metrics_queued: number;
  spans_dropped: number;
  // v0.5.280 — cumulative accepted counters for the Topbar
  // live activity ticker (client computes per-sec delta).
  spans_accepted?: number;
  logs_accepted?: number;
  metrics_accepted?: number;
}

export type SortColumn = 'time' | 'duration' | 'spans' | 'service' | 'operation' | 'status';

// ── Advanced filter expressions ─────────────────────────────────────────────

export type FilterOp =
  | '=' | '!='
  | 'LIKE' | 'NOT LIKE'
  | 'IN' | 'NOT IN'
  // Trace-level exclusion (/traces only): "the trace has NO span with k ∈ v".
  // `!=` / NOT IN stay span-level. Server: chstore/trace_exclude.go.
  | 'NOT HAS'
  | '>' | '>=' | '<' | '<='
  | 'EXISTS' | 'NOT EXISTS';

export interface FilterExpr {
  k: string;        // attribute key — well-known or custom
  op: FilterOp;
  v: string[];      // single value for most ops, multiple for IN/NOT IN
}

// FilterGroup — grouped AND/OR boolean builder (v0.8.x trace-query gap-2).
// Additive, default-off upgrade over the flat conjunction-only FilterExpr[]
// path: lets an operator express `(http.status >= 500 OR db.system = oracle)
// AND env = prod`. Sent to the backend as the `filterGroup` query param
// (JSON), which SUPERSEDES the legacy `filters` param when present.
//
// Depth cap: v1 supports exactly ONE level of nested `groups`. A flat-AND
// group — `{ join: 'AND', filters: <leaves> }` with no `groups` — is treated
// byte-identically to the legacy FilterExpr[] by the backend, so the default
// flat-chip-row render keeps every existing saved view / shared URL working.
export type FilterJoin = 'AND' | 'OR';

export interface FilterGroup {
  join: FilterJoin;
  filters: FilterExpr[];
  groups?: FilterGroup[]; // ≤1 level of nesting in v1
}

// ── Span metrics (Tempo span-metrics + Dynatrace MDA) ────────────────────────

export type SpanAgg =
  | 'count' | 'rate' | 'per_min' | 'errors' | 'error_rate' | 'apdex'
  | 'avg' | 'sum' | 'min' | 'max'
  | 'p50' | 'p90' | 'p95' | 'p99' | 'p999'
  // band (v0.8.411) — the whole p50/p90/p95/p99 percentile band from
  // ONE resolver call (agg=band); four series per group key, the
  // quantile label folded into groupKey's last element.
  | 'band';

// ServiceMetricThroughput — servis throughput'unu METRİKTEN okuma
// (v0.9.665, operatör isteği). Prometheus biçimli sayaç metriği; servis
// kimliği `job` etiketinin son bölümünde (`<namespace>/<servis>`).
//
// Cevap boş bir seriyle YETİNMİYOR: metrik kurulumda var mı, hangi `job`
// değerleri mevcut, hangi desen denendi — hepsi dönüyor. Boş bir grafik
// "metrik yok" ile "desen tutmadı"yı aynı gösterirdi.
// v0.10.1350 — metrik kipinde HTTP durum-kodu etiketinin hâli (backend
// internal/api/http_labels.go statusLabelState): present = hata 5xx'ten;
// absent = veride etiket yok; unknown = durum sorgusu başarısız (statusReason).
export type HttpStatusLabelState = 'present' | 'absent' | 'unknown';

// ServiceMetricRED — v0.10.337: /api/services/{name}/metric-red. Overview'un
// RED üçlüsü METRİKTEN (VM | CH, dikiş). `series` anahtarları spanMetricBatch
// ile aynı (rate · error_rate · p50 · p95 · p99 · avg) — aynı tüketiciler.
// error_rate YÜZDE; süreler ms. Etiket/birim bilinmiyorsa ilgili seri HİÇ
// gelmez ve bayrak + not söyler; istemci tahmin etmez.
export interface ServiceMetricRED {
  service: string;
  source: string;
  metric?: string;
  rtMetric?: string;
  instrument?: string;
  matchedBy?: string;
  metricExists: boolean;
  stepSeconds: number;
  statusKey?: string;
  errorsUnknown?: boolean;
  // v0.10.1350 — durum-kodu etiketi VERİDEN çözülür (present | absent |
  // unknown); unknown = durum sorgusu başarısız, "etiket yok" DEĞİL.
  statusState?: HttpStatusLabelState;
  statusReason?: string;
  latencyUnit?: string;
  latencyUnitKnown: boolean;
  latencyUnitFrom?: string;
  envAmbiguous?: boolean;
  /** v0.10.1377 — VM'de env'in canlı değerlere çözümü (CH'de yok). */
  envScope?: HttpEnvScope;
  tried?: string[];
  partial?: string[];
  note: string;
  noteMsg?: StdMsg; // Go server_text.go
  series: Record<string, SpanMetricSeries[] | undefined>;
  /** v0.10.1429 — aile: 'grpc' = gRPC sunucu histogramı (?family=grpc); yok = HTTP. */
  family?: 'http' | 'grpc';
  familyId?: string;
  /** Route eşdeğeri OTel anahtarı (http.route / rpc.method). */
  routeLabel?: string;
}

// HttpEnvTerm / HttpEnvScope — v0.10.1377: GET /api/metrics/http-env-scope
// (v0.10.1437'de kaldırıldı; şekil artık RedFamilyResolution aile envScope'u)
// (Go internal/api/http_env_scope.go httpEnvTerm / httpEnvScope). Span'in
// ortam adı ("eu-a") VM HTTP histogramının ortam ETİKETİNE ve o etiketin canlı
// değer(ler)ine ("prod-eu-a") çözülür. applied=false → süzgeç UYGULANMAZ,
// reason söyler; failed=true → etiket okuması başarısız ("yok" değil).
// matcher = PromQL seçici parçası (service_name'den hemen sonra girer).
export type HttpEnvTier = 'exact' | 'ci' | 'prefix' | 'entity' | 'none'; // v0.10.2211: entity = cluster varlığının span ortamları
export interface HttpEnvTerm {
  role: 'env' | 'cluster';
  want: string;
  label?: string;
  values?: string[];
  tier: HttpEnvTier;
}
export interface HttpEnvScope {
  label: string;
  source: 'configured' | 'default' | 'discovered' | '';
  terms: HttpEnvTerm[] | null;
  matcher?: string;
  applied: boolean;
  partial?: boolean;
  reason?: string;
  reasonMsg?: StdMsg; // Go server_text.go
  failed?: boolean;
}

// RedFamilyPresence / RedFamilyResolution — v0.10.1429: GET
// /api/services/{name}/red-family (Go internal/api/red_family.go
// redFamilyPresence / redFamilyResolution). Servisin VM'de yazdığı RED
// aileleri: http (http_server_request_duration_seconds_*) ve/veya grpc
// (grpc_legacy = rpc_server_duration_milliseconds_* ms, grpc_stable =
// rpc_server_call_duration_seconds_* s). primary: http | grpc | none —
// HTTP birincil, ikisi varsa both (toplanmaz, iki bölüm). state unknown =
// okunamadı ≠ yok (sayfa HTTP sorgularını koşar). envScope aile başına
// (o ailenin metriğine karşı çözülmüş ortam eşleyicisi).
export type RedFamilyId = 'http' | 'grpc_legacy' | 'grpc_stable' | 'http_legacy' | 'spanmetrics';
export type RedFamilyKind = 'http' | 'grpc';
export interface RedFamilyPresence {
  id: RedFamilyId;
  kind: RedFamilyKind;
  statusLabel?: string;
  envScope?: HttpEnvScope;
}
/** v0.10.2434 — GET /api/services-red-metric satırı (örneklenmemiş RED). */
export interface ServiceRedMetricRow {
  source: RedFamilyId;
  requests: number;
  ratePerSec: number;
  errorRate?: number; // yüzde; yoksa durum etiketi yok (0 değil)
  avgMs?: number;
  p99Ms?: number;
}
export interface ServicesRedMetric {
  source: string;
  windowSec: number;
  services: Record<string, ServiceRedMetricRow>;
  queries: number;
  notes?: string[];
}
/**
 * v0.10.2444 — GET /api/services-metric-rank: /api/services sayfası, RED
 * sütununda filo geneli örneklenmemiş metrik sırasıyla. ranked=false → sıra
 * span (örneklenmiş) değerinden, notes nedenini söyler. Önce metricRanked
 * servis (metrik değeriyle), sonra metrik değeri olmayanlar span sırasıyla.
 */
export interface ServicesMetricRankPage {
  /** Okunamayan bölümler: problems | prior | seen | namespace | namespaceCounts | servers. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  services: Service[];
  hasMore: boolean;
  offset: number;
  limit: number;
  total?: number;
  ranked: boolean;
  metricRanked: number;
  windowSec: number;
  queries: number;
  notes?: string[];
  notesMsgs?: (StdMsg | null)[]; // Go server_text.go
  /** v0.10.2451 — listeye eklenen metrik-yalnız (span'siz) servis sayısı. */
  metricOnly?: number;
}
/** v0.10.2437 — metrik kaynaklı servisin mini-grafik kovaları (SparklineBucket biçimi). */
export interface ServiceRedSparkRow {
  source: RedFamilyId;
  buckets: SparklineBucket[];
  hasErrors: boolean;
  hasLatency: boolean;
}
export interface ServicesRedSpark {
  source: string;
  stepSec: number;
  services: Record<string, ServiceRedSparkRow>;
  queries: number;
  notes?: string[];
}

export interface RedFamilyResolution {
  service: string;
  state: 'known' | 'unknown';
  reason?: string;
  primary: RedFamilyKind | 'none';
  /** v0.10.2434 — seçilen kaynak: birincil aile ya da 'spans' (örneklenmiş span verisi). */
  source?: RedFamilyId | 'spans';
  http?: RedFamilyPresence;
  grpc?: RedFamilyPresence;
  both?: boolean;
  tried: string[] | null;
}

// v0.10.345 — trace sayfası dış link şablonları (system_settings['external_links']).
// v0.10.566 — `group`: aynı gruptaki linklerden AYARDAKİ SIRAYLA yalnız ilk
// ÇÖZÜLEN çizilir (birincil = {{requestId}}, yedek = {{attr.function_id}}…).
// Boş grup = link tek başına (bugünkü davranış).
export interface ExternalLink { label: string; urlTemplate: string; requires?: string[]; color?: string; group?: string } // color: #rrggbb dolgu (v0.10.346)
export interface ExternalLinkSettings { links: ExternalLink[] }

// TraceLinkIdentity — v0.10.566: dış link kimliği için trace'in KAZANAN
// span'i (seçili span → ilk hatalı span → root) ve o span'in loglarının
// gövdesinden çıkarılan request_id.
//
// Operatör kuralı: request_id varsa link ONUNLA üretilir (channelCode
// gönderilmez); yoksa bugünkü span-attribute yolu (function_id +
// channel_code) çalışır. Bir trace'te birden fazla request_id / function_id
// olabildiği için seçim span önceliğiyle yapılır, `candidates` ile
// `distinctRequestIds` operatöre kaç aday olduğunu dürüstçe söyler.
// TraceLinkCandidate — v0.10.568 (operatör): "farklı function_id'ler alt
// span'lerde ama aynı trace'te olabilir… kullanıcıya hangi function_id'ye
// gitmek istersin diye seçenek verelim."
//
// v0.10.566'da kazanan kimliği SUNUCU seçiyordu ve seçim ekranda hiç
// görünmüyordu: operatör linke basıyor, üç adaydan birine gidiyor, hangisine
// gittiğini bilmiyordu. Aday listesi o sessiz seçimi görünür kılar — kazanan
// `used` ile işaretli, ötekiler tek tıkla açılabilir.
//
// `role` adayın NEDEN listede olduğunu söyler (seçili span / ilk hatalı span /
// root / öteki alt span); `source` ise değerin nereden geldiğini: log gövdesi
// (`request_id`) mi, span attribute'u mu — ikisi farklı şablon değişkenine
// (`{{requestId}}` / `{{attr.KEY}}`) bağlanır.
export interface TraceLinkCandidate {
  value: string;
  /** 'request_id' (log gövdesi) ya da span attribute anahtarı (ör. function_id). */
  key: string;
  source: 'log' | 'span';
  spanId?: string;
  spanName?: string;
  service?: string;
  role: 'selected' | 'error' | 'root' | 'span';
  isError?: boolean;
  /** Bugünkü linkte kullanılan değer (sunucunun seçtiği kazanan). */
  used?: boolean;
  /** v0.10.569 — biçim doğrulanamadı (gevşek eşleşme); link üretilir ama iddia taşımaz. */
  loose?: boolean;
}

export interface TraceLinkIdentity {
  traceId: string;
  requestId?: string;
  /** Kimliğin nereden geldiği: log gövdesi, span attribute'u ya da hiç. */
  source: 'log' | 'span' | 'none';
  /** Kimliği veren span. */
  spanId?: string;
  /** Span önceliğiyle birleştirilmiş attribute'lar (kazanan span önce). */
  attrs: Record<string, string>;
  candidates: string[];
  distinctRequestIds: number;
  /**
   * v0.10.568 — kimlik seçim menüsünün adayları. ASLA null: sunucu aday
   * bulamazsa BOŞ dilim döner, böylece istemci `?? []` yazmadan da
   * `.length` okuyabilir ve "menü yok" kararı tek yerde verilir.
   */
  identities?: TraceLinkCandidate[];
  /** v0.10.567 — {{time}}/{{endTime}} bu IANA diliminde biçimlenir (reqid.timezone; varsayılan Europe/Istanbul). */
  tz?: string;
  /** v0.10.569 — kullanılan request_id gevşek eşleşmeyle bulundu (biçim doğrulanamadı). */
  requestIdLoose?: boolean;
  /** Arama kapsamı kırpıldıysa (log penceresi / span limiti). */
  partial?: boolean;
  note: string;
  noteMsg?: StdMsg; // Go server_text.go
}

export interface ServiceMetricThroughput {
  service: string;
  metric: string;
  // v0.9.1274 — DEĞER okuyan panellerin adı (avg / latency), yani `metric`in
  // ait olduğu ailenin soneksiz hâli.
  //
  // İki alan çünkü iki AYRI soru var ve aynı metrikte farklı cevapları oluyor:
  // bir histogramın THROUGHPUT'u `rate(<aile>_count)` olduğu için `metric`
  // VictoriaMetrics kurulumunda meşru olarak `…_seconds_count` çözülür, ama
  // aynı adı `agg=avg` ile sormak kümülatif bir SAYACIN ortalamasını çizer —
  // operatörün ekseninde "14.2 weeks" yazmasının sebebi tam buydu.
  //
  // `?:` çünkü eski (deploy öncesi) cache gövdelerinde YOK. Okuyan taraf
  // `rtMetric || metric` yazmalı; ClickHouse kurulumunda ikisi zaten aynıdır.
  rtMetric?: string;
  jobLabel: string;
  pattern: string;
  metricExists: boolean;
  matched?: number;
  series?: SpanMetricSeries[];
  // Yalnız eşleşme YOKKEN dolu: kurulumda gerçekten bulunan job değerleri
  // ve onlardan çözülen servis adları.
  sampleJobs?: string[];
  sampleServices?: string[];
  // Yalnız metrik BULUNAMADIĞINDA dolu: katalogda yakın adlar. Prometheus
  // ve OTLP aynı ölçümü farklı adlandırıyor, doğru adı aramayı operatöre
  // yıkmamak için.
  suggestions?: string[];
  // v0.9.668 — çözüm süreci görünür olsun: hangi adlar denendi, hangisi
  // tuttu, instrument ne, eşleşme job'dan mı service_name'den mi geldi.
  tried?: string[];
  instrument?: string;
  matchedBy?: string;
  // v0.9.671 — hangi kimlik etiketleri denendi (job/service/name/kolon).
  triedLabels?: string[];
  // v0.9.682 — denenen adaylardan HANGİLERİ bu kurulumda gerçekten var.
  // "anahtar yok" ile "anahtar var, değer tutmadı" bambaşka eylemler
  // gerektiriyor; boş bir grafik ikisini de aynı gösteriyordu.
  presentKeys?: string[];
  // v0.10.1358 — presentKeys'in güvenilirliği. 'unknown' = tarama hata verdi
  // ya da kısmi döndü (gerekçe presentKeysReason): boş liste "anahtar yok"
  // DEĞİL. Scope 'fleet' = servis kapsamı bilinen-boş döndü, filo geneline
  // bakıldı. `?:` çünkü eski gövdelerde yok (yok ⇒ eski 'known' okuması).
  presentKeysState?: 'known' | 'unknown';
  presentKeysReason?: string;
  presentKeysScope?: 'service' | 'fleet';
  // Cluster kırılımı istendiyse kullanılan etiket; '' = metrikte cluster etiketi yok, seri bölünmedi.
  clusterLabel?: string;
  // v0.9.683 — teknik olarak PATLAYAN adaylar. "Eşleşme yok" ile
  // "sorgu hata verdi" bambaşka şeyler; ikincisi sessiz kalırsa
  // operatör sonsuza kadar deseni kovalar.
  candidateErrors?: string[];
  // v0.9.774 — çözülen metriğin OTLP birimi ("s" / "ms" / …).
  //
  // v0.9.676-773 arası burada latency/latencyUnit/latencyUnitKnown/
  // latencyDiag vardı: uç histogram KOVALARINDAN P50/P95/P99 hesaplayıp
  // ms'ye çevirerek gönderiyordu. Prod'da metric_points satırları
  // bucket_counts taşıyıp bucket_bounds taşımadığı için o yol sessizce
  // boş dönüyordu. Panel artık Explore'un çalışan avg yolundan
  // (/api/metrics/query) besleniyor; bu uçtan yalnız KİMLİK isteniyor —
  // metriğin adı ve birimi. Ölçekleme yok: birim display processor'a
  // gidiyor (dataFrame.ts sözleşmesi).
  metricUnit?: string;
  // v0.9.679 — eşleşme ORTAMLA ayrıştırılamadı. Metrik tarafında servis
  // adı eksiz olduğu için `-uat`/`-prod` aynı ada iniyor; ortam kısıtı
  // tutmazsa seri birden çok ortamın verisini taşıyor OLABİLİR.
  // Sessiz kalmamalı: sayı makul göründüğü için kimse fark etmez.
  envAmbiguous?: boolean;
  /** v0.10.2721 — VM'de ortam + cluster'ın canlı etiket değerlerine çözümü (CH'de yok). */
  envScope?: HttpEnvScope;
  /** v0.10.2721 — metrik servise bağlı ama seçili ortam / cluster'da seri yok. */
  scopeEmpty?: boolean;
  unsupportedInstrument?: boolean;
  // v0.9.1268 — HANGİ DEPODA ARANDI ("ch" | "vm").
  //
  // Operatör-bildirimi: panel "bu servise eşleşen seri yok" diyordu, oysa
  // metrik VictoriaMetrics'te VARDI ve aynı metriği okuyan komşu panel
  // çiziyordu. Eşleyici ClickHouse'a çakılıydı; cevap doğruydu ama YANLIŞ
  // deponun hakkındaydı — ve not bunu söyleyemediği için hata görünmez
  // kaldı.
  //
  // Alan CEVAPTAN geliyor, ayardan değil (Metrics.tsx rozetinin emsali):
  // ayrı bir /api/settings okuması hem admin-only, hem iki istek arasında
  // ayrışabilir. Cevabın kendisi hangi depodan geldiğini bilir.
  //
  // MetricSourceKind — /api/metrics/names zarfının kullandığı AYNI tip.
  // İkinci bir yazım açmak, iki alanın aynı backend'i farklı adlandırdığı
  // bir gelecek demekti.
  source?: MetricSourceKind;
  // v0.10.2530 — yalnız ?pod= ile: istenen pod ve seri döndüren pod etiketi
  // (Go runtimesig.PodGroupBy sırası; ör. resource.host.name). Kapsamsız
  // istekte ikisi de yok.
  pod?: string;
  podLabel?: string;
}

export interface SpanMetricSeries {
  groupKey: string[];                  // raw tuple, joined for label
  points: { time: number; value: number }[]; // time = unix nanoseconds
  // v0.9.1369 — KISALTILMAMIŞ etiket. groupKey lejantta okunabilirlik
  // için kırpılmış olabilir (bkz. namedSeriesToSeries/shortSeriesLabel);
  // fullKey doluysa tooltip ve lejant title'ı BUNU gösterir. Operatörün
  // kubectl'e yapıştıracağı ad kaybolmasın diye var — kırpma yoksa
  // alan hiç doldurulmaz ve davranış bayt-bayt eskisi.
  fullKey?: string[];
  // window — bütün aralığın tek değeri (?window=1, explore-ab S4 / Y2). Yoksa
  // (band, ilk-N ayarı kapalıyken bölünmüş seri) dilimlerden hesap geçerlidir.
  window?: number;
  // calls — grubun aralıktaki kayıt sayısı; window ile gelir, ilk-N yolunda.
  calls?: number;
}

// SpanMetricResult — /api/spans/metric envelope (v0.8.x). The backend trims a
// high-cardinality groupBy to the top ≤TOP_N_MAX series by area (the exact set
// the UI renders) to keep the wire payload small. `totalSeries` is the pre-trim
// count so PanelStack's "+N more" stays accurate; it is OMITTED when no trim
// happened — consumers default it to `series.length`. The resolver + batch
// paths return the bare series slice and never set totalSeries, so it stays
// optional and they keep working unchanged.
// TailPoint (v0.10.147) — sunucu top-N kırpmasının DIŞINDA kalan serilerin
// bir bucket'taki ham toplamı + o bucket'ta değeri olan seri sayısı
// (chstore.TailPoint aynası). foldTopN bunu kendi kuyruğuna ekler → "others"
// çizgisi kırpmadan bağımsız kesin. Birim kararı FE'de (foldTopN).
export interface TailPoint {
  time: number;  // unix ns, SpanMetricSeries.points ile aynı eksen
  sum: number;
  count: number;
}

export interface SpanMetricResult extends SpanMetricExactFields {
  series: SpanMetricSeries[];
  totalSeries?: number;
  // v0.10.147 — yalnız kırpma olduysa gelir; foldTopN(…, tail).
  tail?: TailPoint[];
  // v0.9.458 (dürüstlük A1) — 50k satır tavanı doldu: alfabetik-son
  // seriler eksik olabilir (top-N kırpmasından AYRI sinyal).
  rowsCapped?: boolean;
}

// SpanMetricExactFields — sorgu güvenilirliği FAZ 1 (api/span_metric.go
// topNExactFields; tekil uç + dashboard bundle slot'u). Ayar açıkken iki
// aşamalı ilk-N: seriler SEÇİLEN metriğe göre (rankBy) sunucuda seçilir.
// others = ilk-N dışındaki HER ŞEYİN aynı agregatla doğru serisi (Diğer
// toplamı; yüzdelikte Diğer'in kendi span'lerinin yüzdeliği, ortalama değil).
// belowMinCalls = en az çağrı eşiğini (minCalls) geçemeyip Diğer'e giden grup
// sayısı. othersReason = kırpma var ama Diğer boş: neden. Ayar kapalıyken
// hiçbiri gelmez (tail yolu aynen).
// type (interface değil): bundle slot'unun indeks imzalı tel tipiyle kesişir.
export type SpanMetricExactFields = {
  exact?: boolean;
  rankBy?: string;
  others?: SpanMetricSeries['points'];
  othersGroups?: number;
  belowMinCalls?: number;
  minCalls?: number;
  othersReason?: string;
  /** Diğer'in bütün aralıktaki değeri (?window=1). */
  othersWindow?: number;
};

// SpansCompareResult — GET /api/spans/compare (chstore/spans_compare.go):
// boyut birleşimi başına bir satır. `keys` kanonik sıradadır ve cluster
// `cluster.resolved` döner; satır değerleri ADLA eşlenir (explore/dims.ts).
export interface SpansCompareSide {
  stored: number;      // saklanan kayıt
  count: number;       // örnekleme düzeltmesi açıksa ağırlıklı, değilse saklanan
  effective: number;   // etkin kayıt sayısı (yeterlilik ölçütü)
  errors: number;
  durationMs: number;
  // null = bu yüzdelik için kayıt az (ya da hiç yok); 0 değil.
  avgMs: number | null;
  p50Ms: number | null;
  p95Ms: number | null;
  p99Ms: number | null;
}
export interface SpansCompareRow {
  key: string[];
  class: 'enough' | 'oneSided' | 'low';
  a: SpansCompareSide;
  b?: SpansCompareSide; // yalnız A/B isteğinde
}
export interface SpansCompareResult {
  keys: string[];
  rows: SpansCompareRow[];
  others?: { groups: number; a: SpansCompareSide; b?: SpansCompareSide };
  total: { groups: number; a: SpansCompareSide; b?: SpansCompareSide };
  rankBy: string;
  minSamples: { p50: number; p95: number; p99: number };
  weight: { mode: string; applied: boolean; rules: number; since?: string; coversRange: boolean };
}

// SpansContributionResult — GET /api/spans/contribution (chstore/
// spans_contribution.go). `contribution` toplamı her boyutta `difference`tır;
// süre ms, `slow` ölçüsünde değer ve katkı 0..1 paydır.
export interface SpansContributionSide {
  count: number;
  effective: number;
  share: number;
  value: number | null;
}
export interface SpansContributionRow {
  value: string;
  a?: SpansContributionSide; // yok = bu tarafta kayıt yok
  b?: SpansContributionSide;
  contribution: number;
  own?: number;              // kendi ölçüsü değişti
  mix?: number;              // istek payı değişti
  slowShare?: number;        // yalnız yoğunlaşma: yavaş isteklerdeki payı
}
export interface SpansContributionDim {
  key: string;
  groups: number;
  common: number;            // iki tarafta da olan değer sayısı
  rows: SpansContributionRow[];
  others?: { groups: number; contribution: number; slowShare?: number };
}
export interface SpansContributionResult {
  mode: 'diff' | 'concentration';
  measure: 'duration' | 'slow' | 'count' | 'errors'; // count ve errors: değer adettir
  population: 'success' | 'all'; // success = yalnız başarılı istekler
  thresholdMs?: number;
  a: SpansContributionSide;
  b?: SpansContributionSide;
  difference: number | null;
  dims: SpansContributionDim[];
  minSamples: number;
  weight: SpansCompareResult['weight'];
}

// SpanMetricTopNSettings — GET/PUT /api/settings/span-metric-topn (FAZ 1).
export interface SpanMetricTopNSettings {
  exact: boolean;
  minCalls: number;
  defaultMinCalls: number;
  maxMinCalls: number;
}

// MetricQueryResult — /api/metrics/query zarfı (v0.9.458 {series, rowsCapped},
// v0.9.1157 + note).
//
// KARDEŞİNDEN AYRI bir tip, çünkü ayrı bir uç: SpanMetricResult span-türevli
// /api/spans/metric'i tanımlıyor ve `totalSeries` (top-N kırpması) taşıyor,
// bu uçta ise öyle bir kırpma HİÇ yaşanmıyor. Tek tip yapmak, olmayan bir
// alanı olabilir gibi göstermek olurdu.
//
// Adlandırılmış olmasının sebebi tip disiplini: şekil api.ts'te iki metotta
// satır içi duruyordu ve v0.9.1157'nın `note` alanı onu ÜÇ yere kopyalamak
// demekti (bundle dahil). types.ts tek kaynak.
export interface MetricQueryResult {
  series: SpanMetricSeries[];
  // v0.9.458 — 50k satır tavanı doldu (alfabetik kesim).
  rowsCapped?: boolean;
  // v0.9.1157 (VM Faz 2) — sonuç neden BOŞ döndü.
  //
  // Yalnız VictoriaMetrics yolu ve yalnız YÜZDELİK sorgularda dolu olur:
  // orada p50/p95/p99, operatörün yazmadığı `<ad>_bucket` serisine gider,
  // yani boş bir grafik "pencerede veri yok", "bu metrik histogram değil"
  // ve "write yolu kovaları başka adla yazıyor" hâllerini ayırt edilemez
  // kılıyor — üçünün düzeltmesi farklı. Sıradan boş sonuçlarda BİLEREK
  // yok: orada bizim operatörden fazla bildiğimiz bir şey olmadığı için
  // not, her sessiz metriğin üstünde gürültü olurdu.
  note?: string;
  // v0.10.1835 — meta zarfı (MetricResultMeta). Eski gövdede yok → `?:`.
  meta?: MetricResultMeta;
}

// MetricResultMeta — v0.10.1835 (Metrics Explorer Faz 1 dilim 1.1): Go
// internal/api/metric_meta.go `metricMeta` aynası. /api/metrics/query,
// /api/metrics/histogram, bundle metric slot'u ve /api/metrics/promql?meta=1
// taşır. Her alan opsiyonel değil: source/tookMs/seriesShown/truncated/partial
// her zaman gelir; omitempty olanlar `?:`.
export interface MetricResultMeta {
  source: 'vm' | 'clickhouse';
  /** Gerçekten koşan MetricsQL/PromQL (CH builder'da yok). */
  executed?: string;
  /** Sunucu hesaplama süresi; önbellek isabetinde ilk hesaplamanınki. */
  tookMs: number;
  /** Kırpma öncesi seri sayısı; bilinmiyorsa yok. */
  seriesTotal?: number;
  seriesShown: number;
  truncated: boolean;
  partial: boolean;
  stepSec?: number;
  note?: string;
  noteMsg?: StdMsg; // Go server_text.go
  /** v0.10.1838 — sunucu tarafı top-N (yalnız istek ?limit/?rank ile açtıysa). */
  limit?: number;
  rank?: 'avg' | 'max' | 'last';
  /** v0.10.1839 — UYGULANAN cluster kapsamı (?cluster=); yoksa kapsamsız. */
  cluster?: string;
}

// ── Metric discovery (v0.10.1840, Go internal/api/metrics_discovery.go) ────
// Her uç ClickHouse'ta ve VM API'yi sunmadığında 200 {supported:false, reason}
// döner; supported:true gövdeleri aşağıdaki alanları taşır.
export interface MetricsDiscoverUnsupported { supported: false; reason: string; reasonMsg?: StdMsg }
export interface MetricsDiscoverLabelRow { name: string; valueCount?: number }
export type MetricsDiscoverLabels = MetricsDiscoverUnsupported | {
  supported: true; labels: MetricsDiscoverLabelRow[]; hasMore: boolean; partial: boolean;
  limit: number; valueCounts: boolean; windowSec: number; cluster?: string;
};
export type MetricsDiscoverLabelValues = MetricsDiscoverUnsupported | {
  supported: true; label: string; values: string[]; hasMore: boolean; partial: boolean;
  limit: number; windowSec: number; cluster?: string;
};
export interface MetricsTSDBEntry { name: string; value: number }
export interface MetricsTSDBStatus {
  totalSeries: number; totalLabelValuePairs: number;
  seriesCountByMetricName: MetricsTSDBEntry[]; seriesCountByLabelName: MetricsTSDBEntry[];
  seriesCountByFocusLabelValue: MetricsTSDBEntry[]; seriesCountByLabelValuePair: MetricsTSDBEntry[];
  labelValueCountByLabelName: MetricsTSDBEntry[];
}
export type MetricsDiscoverCardinality = MetricsDiscoverUnsupported | {
  supported: true; stats: MetricsTSDBStatus; topN: number; date: string; focusLabel: string; cluster?: string;
};
export type MetricsDiscoverSeriesSample = MetricsDiscoverUnsupported | {
  supported: true; series: Record<string, string>[]; limit: number; sampleFull: boolean; partial: boolean;
  windowSec: number; cluster?: string;
};
export interface MetricsTopQuery {
  query: string; timeRangeSeconds: number; count?: number; avgDurationSeconds?: number; sumDurationSeconds?: number;
}
export type MetricsDiscoverTopQueries = MetricsDiscoverUnsupported | {
  supported: true; topN: number; maxLifetime: string;
  queries: { topByCount: MetricsTopQuery[]; topByAvgDuration: MetricsTopQuery[]; topBySumDuration: MetricsTopQuery[] };
};

// PromqlErrorBody — v0.10.1841 /api/metrics/promql hata gövdesi (Go
// promql_error_pos.go). `error` eskisiyle aynı metin; pos 0 tabanlı karakter,
// line/col 1 tabanlı — yalnız güvenilir konum varsa gelir.
// v0.10.1864 — Metrics Explorer sorgu geçmişi (Go internal/api/metrics_history.go
// metricsHistoryEntry / metricsHistoryResponse). Kişisel, sunucuda son 50.
export interface MetricsHistoryEntry {
  q: string;
  cluster?: string;
  status: 'ok' | 'error';
  series: number;
  durationMs: number;
  line?: number;
  col?: number;
  /** unix ms (sunucu damgası) */
  at: number;
  star?: boolean;
}
export interface MetricsHistoryResponse { entries: MetricsHistoryEntry[]; enabled: boolean; maxEntries: number }

export interface PromqlErrorBody { error: string; pos?: number; line?: number; col?: number; detail?: string }

// /api/metrics/promql?meta=1 zarfı (v0.10.1835). Param yokken uç eski
// çıplak SpanMetricSeries[] dizisini döner.
export interface PromqlResult {
  series: SpanMetricSeries[];
  meta: MetricResultMeta;
}

// v0.8.53 ("every metric is a doorway" D4) — result of server-side descriptor
// resolution (/api/metrics/resolve). `tier` reports which store served it
// (1s|10s|1m for spanmetrics, trace_summary_5m for tracemetrics, spans for the
// dual-read fallback) so the UI can surface the resolution if it wants.
export interface MetricExemplar {
  time: number;                        // bucket start, unix nanoseconds
  groupKey: string[];                  // matches the series it annotates
  slowTraceId?: string;
  errorTraceId?: string;
  // v0.9.313 (brief N1) — the entry span's kind on the RPC surface
  // ("server" for gRPC, "consumer" for a queue). Absent on the HTTP
  // surface, where the kind is implied by the route.
  kind?: string;
}

/** v0.9.594 — RCA hakem motorunun kalite özeti (GET /api/ai/rca-quality).
 *  Kardeş /ai uçları TRANSPORT sağlığını ölçüyor (kaç çağrı, kaç hata,
 *  kaç token); bu, cevabın KENDİSİNE bakan tek ölçüm. */
export interface RCAVerdictQuality {
  total: number;
  rootCauseIdentified: number;
  probableCause: number;
  insufficientEvidence: number;
  /** Model şemaya uymadı → deterministik düşüş. Bu karar MODELİN değil bizim. */
  unparsed: number;
  /** Bir onarım turu gerekti (```json çitleri, önsöz). Kalite sinyali. */
  repaired: number;
  /** En az bir kalkan devreye girdi — model uydurulmuş kanıt/varlık kullandı. */
  shielded: number;
  avgConfidence: number;
  thumbsUp: number;
  thumbsDown: number;
  /** v0.10.410 — güven kovası × 👍/👎 (yalnız çözümlenmiş verdict'ler); sınırlar sunucudan. */
  calibration: RCAConfidenceBucket[];
}

/** v0.10.410 — bir güven aralığındaki verdict ve oy sayıları. `hi` yalnız high'da dahil (1.0). */
export interface RCAConfidenceBucket {
  bucket: 'low' | 'mid' | 'high';
  lo: number;
  hi: number;
  total: number;
  thumbsUp: number;
  thumbsDown: number;
}

/** v0.9.613 — dağıtık DDL kuyruğu teşhisi (GET /api/admin/clickhouse/ddl-queue).
 *  Verdict DAVRANIŞTAN türer (chstore/ddl_queue_health.go başlığı):
 *  kuyruk dolu + host geride = worker takılı (restart çözer);
 *  kuyruk dolu + kimse geride değil = worker'lar girdileri ATLIYOR
 *  (hostname/IP uyuşmazlığı). */
export interface DDLQueueHealth {
  clusterMode: boolean;
  verdict: 'healthy' | 'worker_stuck' | 'worker_skipping' | 'unreachable' | 'probe_failed' | 'single_node';
  detail: string;
  stuckCount: number;
  /** Sayım probe'u düştü — stuckCount alt sınır ("en az N"). */
  stuckCountApprox?: boolean;
  oldestAgeSeconds?: number;
  queueHead?: number;
  hosts?: { host: string; processed: number; behind: number }[];
  unreachableHosts?: string[];
  entries?: { entry: string; host: string; status: string; ageSeconds: number; query: string }[];
  queueHosts?: string[];
  clusterHosts?: string[];
  probeErrors?: string[];
  generated: number;
}

/** v0.9.770 — rollup kurulum sihirbazı (/api/admin/rollup/*).
 *  0001 (dar span zinciri) + 0003 (metrik zinciri) migration'ları
 *  operatörün elle SQL koşmasına gerek kalmadan uygulanır. OTOMATİK
 *  DEĞİL: boot'ta asla koşmaz, tek tetikleyici admin'in butonu.
 *  Gerekçe: internal/chstore/rollup_admin.go başlığı.
 *
 *  v0.9.777 — 'route' (0008: endpoint kırılımlı metrik zinciri) AYRI bir
 *  hedef. 'both' bilerek 0001+0003 olarak KALDI: bugüne kadar "Her ikisi"ni
 *  seçmiş bir operatörün geri-alma düğmesi, hiç kurmadığı bir zinciri
 *  düşürmeye kalkmamalı. */
export type RollupTarget = 'narrow' | 'metrics' | 'route' | 'both';

/** Tek bir DDL ifadesinin sonucu. Head = ifadenin ilk 90 karakteri. */
export interface RollupStmtResult {
  head: string;
  ok: boolean;
  err?: string;
}

/** Kurulum ÖNCESİ hüküm. Supported=false iken "Kur" butonu KAPALI —
 *  yarım uygulanmış bir zincir hiç kurulmamış olandan kötüdür. */
export interface RollupPreflightResult {
  /** system.clusters'taki adlar. UI <select>'e döker; elle yazdırmıyoruz
   *  çünkü yanlış ad DDL'i kuyrukta süresiz bekletir (v0.9.613). */
  clusters: string[];
  /** Coremetry'nin kendi yapılandırmasındaki ad — ön-seçili gelir. */
  suggestedCluster?: string;
  spansLocal: boolean;
  metricPointsLocal: boolean;
  /** Zincirin TABANI zaten kurulu mu (DDL'ler IF NOT EXISTS). */
  narrowInstalled: boolean;
  metricsInstalled: boolean;
  /** 0008 (route kırılımlı metrik zinciri) tabanı var mı — v0.9.777. */
  routeInstalled: boolean;
  /** "tablo.kolon" biçiminde; boş = tam. */
  missingColumns: string[];
  probeErrors?: string[];
  supported: boolean;
  detail: string;
  generated: number;
}

/** Tek bir rollup tablosunun canlı durumu. minTsMs=0 → boş ya da okunamadı. */
export interface RollupTableStatus {
  table: string;
  family: 'narrow' | 'metrics' | 'route';
  exists: boolean;
  rows: number;
  minTsMs: number;
  err?: string;
}

export interface RollupStatusResult {
  cluster: string;
  tables: RollupTableStatus[];
  generated: number;
}

/** apply / rollback yanıtı — ifade-ifade sonuç + toplu hüküm. */
export interface RollupActionResult {
  statements: RollupStmtResult[];
  ok: boolean;
}

// CHMeasureResponse — v0.10.683: GET /api/admin/clickhouse/measure
// (clickhouse_measure.go; mimari denetim 646 öneri 1/2/8). Host bazında
// parça baskısı, system.events sayaçları (kümülatif + uptime), async insert
// tamponları ve query_log'dan insert boyutu (queryLogAvailable=false →
// prod'da log_queries=0, slot kullanılamıyor). batchSize = yürürlükteki
// consumer BatchSize (A/B bağlamı).
export interface CHMeasurePartsRow { host: string; table: string; partitions: number; parts: number; rows: number; maxPartsPerPartition: number; }
export interface CHMeasureEventsRow { host: string; uptimeS: number; delayedInserts: number; rejectedInserts: number; insertedRows: number; mergedRows: number; }
export interface CHMeasureAsyncRow { host: string; buffers: number; bytes: number; }
export interface CHMeasureInsertRow { host: string; rowsPerInsert: number; inserts: number; }
// v0.10.712 — trace kök kapsaması (admin teşhisi; mirrors Go chstore.TraceRootCoverageRow).
export interface CHRootCoverageRow { entryService: string; traces: number; withRoot: number; }
export interface CHRootCoverageResponse {
  rangeS: number;
  generatedAt: number;
  // v0.10.713 — 5 dk altı pencere ham spans'ten, üstü MV'den okunur.
  source: 'spans' | 'mv';
  totalTraces: number;
  totalWithRoot: number;
  // v0.10.733 — "giriş kökü" tanımıyla köklü sayı (giriş servisli satırın tamamı +
  // giriş servisi olmayan satırın tam köklüleri) ve ETKİN tanım.
  totalWithEntryRoot: number;
  def: TraceRootDef;
  rows: CHRootCoverageRow[];
  capped: boolean;
}
/** v0.10.762 — Sarkan MV onarımı (Go chstore.DanglingMV): view var, `.inner_id.<uuid>` yok. */
/** uuid = eksik iç tablonun ADINDAKİ uuid = VIEW'ın uuid'si (hata metnindeki ad); iç tablonun KENDİ
 *  nesne uuid'si (MV'nin `TO INNER UUID`'si) AYRI bir değerdir ve burada taşınmaz — v0.10.832.
 *  peerHost = aynı shard'da sağlam eş (onarım oradan, tarihçe korunur) — v0.10.780. */
export interface CHDanglingMV { host: string; addr?: string; shard?: number; replica?: number; view: string; uuid: string; canonical: boolean; peerHost?: string; peerAddr?: string }
/** v0.10.825 — MV kapsaması (Go chstore.MVHostState). ok = view + iç tablo (kümede Replicated);
 *  plain = iç tablo var ama Replicated DEĞİL; dangling = iç tablo yok; missing = view o host'ta yok. */
export type CHMVState = 'ok' | 'plain' | 'dangling' | 'missing';
/** v0.10.833 — hedef uuid kararı (Go MVTarget*). State'e DİK bir soru: MV gizli iç tablosunu ADLA değil
 *  `TO INNER UUID` ile çözer, yani ad doğruyken hedef yanlış olabilir ve kapsama yine `ok` der.
 *  ok = iki uuid de okundu ve aynı; mismatch = ikisi de okundu ve FARKLI (BULGU); byname = hedef ADLA
 *  çözülür (to_inner_uuid Nil / TO'lu MV) — bulgu DEĞİL; unmeasured = ölçülemedi (ayar uzak düğümde
 *  sessizce kırpılmış, okuma düşmüş ya da karşılaştırmanın bir tarafı yok). BOŞ ASLA uyuşmazlık değildir. */
export type CHMVTarget = 'ok' | 'mismatch' | 'byname' | 'unmeasured';
export interface CHMVHostState {
  host: string; addr?: string; view: string; state: CHMVState;
  /** yalnız plain'de dolu: iç tablonun motoru (neden düz). */
  innerEngine?: string;
  /** iç tablonun ADINDAKİ uuid = VIEW'ın uuid'si (v0.10.832). */
  uuid?: string;
  /** o adı taşıyan tablonun KENDİ nesne uuid'si (envanterden). */
  innerUUID?: string;
  /** MV'nin `TO INNER UUID`'si — hedef olarak ÇÖZDÜĞÜ nesne. */
  targetUUID?: string;
  target: CHMVTarget;
  /** düğüm-yerel ÖLÇÜM (`SELECT 1 FROM <view> LIMIT 0`): MV hedefini gerçekten çözüyor mu.
   *  ÜÇ HÂL: true = çözüyor, veri akıyor (gerçek CH 24.8'de uyuşmazlık MV'yi durdurmayabiliyor);
   *  false = kod 60, ingest bu host'ta düşüyor; undefined = ölçülmedi (kapak/bütçe/adres yok).
   *  YIKICI EYLEM UYGUNLUĞU buna bağlı — `true` olan satırda düğme çizilmez. */
  targetResolves?: boolean;
  /** ölçülememe ya da bulgu sebebi, operatör diliyle (satırda düğme YOK, detayda okunur). */
  targetNote?: string;
  /** aynı shard'da iç tablosu Replicated olan eş host (düz eşten kurmak düz tabloyu çoğaltır, başka
   *  shard'daki eş başka veriyi tutar). v0.10.835'e kadar YALNIZ dangling satırında doluydu; hedef uuid
   *  onarımı adı VAR olan bir hücrede koştuğu için artık iç tablosu okunabilen her hücrede dolar.
   *  "Eşten kur" düğmesinin kapısı hâlâ state === 'dangling' — düğme yayılmaz. */
  peerHost?: string; peerAddr?: string;
}
/** v0.10.830 — MV artığı (Go chstore.MVLeftover). `artik` = terfi öncesi ÇIPLAK MV (kendi iç tablosuyla;
 *  kümede kanonik depolama adı `<mv>_local` olduğu için hiçbir terfi/sarmalayıcı yolu onu taşımaz —
 *  YAPISAL olarak kalıcı). `oksuz` = küme genelinde hiçbir view'ın adreslemediği iç tablo. */
export type CHMVLeftoverKind = 'artik' | 'oksuz';
export interface CHMVLeftover {
  host: string; addr?: string; kind: CHMVLeftoverKind;
  /** gizli iç tablonun adı (`.inner_id.<uuid>`). */
  inner: string; uuid: string; innerEngine?: string;
  /** yalnız artik: o host'taki çıplak view (düşürülecek nesne) ve kanonik depolama adı (çalışmaya devam eder). */
  view?: string; storage?: string;
  /** iç tablonun aktif parçaları; okunamazsa 0 (boyut süs, sınıflandırma ona bağlı değil). */
  rows?: number; bytes?: number;
  /** kanonik `<base>_local`'in iç tablosu ve boyutu — "ne siliniyor" kadar "ne HAYATTA KALIYOR" (v0.10.830 inceleme). */
  storageInner?: string; storageRows?: number; storageBytes?: number;
  /** doluysa satırın EYLEMİ YOK (guarded MV: kanonik `_local` bu kurulumda hiç doğmaz); metin sunucunun reddiyle aynı. */
  blocked?: string;
}
export interface CHMVLeftoverResult { ok: boolean; host: string; target: string; steps: string[] }
/** targetError — v0.10.833: hedef uuid okuması düştü. Kapsama sınıfları DURUR (hücreler `unmeasured`
 *  olur); yeşil rozet bu alan doluyken BASILMAZ — ölçülmemiş bir şey sağlıklı ilan edilemez. */
export interface CHDanglingMVResponse { cluster: string; rows: CHDanglingMV[]; generatedAt: number; coverage?: CHMVHostState[]; coverageError?: string; targetError?: string; leftovers: CHMVLeftover[]; leftoverError?: string }
export interface CHDanglingMVRepairResult { ok: boolean; host: string; view: string; steps: string[] }
/** v0.10.825 — host'a özel yeniden kurulum (DROP + kanonik DDL, ON CLUSTER'sız). */
export interface CHMVRebuildResult { ok: boolean; host: string; view: string; steps: string[] }
/** v0.10.835 — hedef uuid onarımı (ŞEKİL-1: `targetResolves === false`, MV hedefini ÇÖZEMİYOR ve
 *  ingest o host'ta düşüyor). Şekil-2'de (`targetResolves === true`) MV topluyor ve bu uç REDDEDER;
 *  ölçülmemiş (`undefined`) satır da REDDEDİLİR — fail-closed. `dropEmpty`, `.inner_id.<view uuid>`
 *  adını tutan BOŞ tablonun düşürülmesine verilen AYRI onaydır (dolu tabloda etkisiz). */
export interface CHMVTargetRepairResult { ok: boolean; host: string; view: string; steps: string[] }
/** ClickHouse sağlık kontrolü (Go internal/api/clickhouse_healthcheck*.go). Cümleler ve sıra sunucudan. */
export type CHHealthcheckState = 'bad' | 'warn' | 'unmeasured' | 'info' | 'ok';
export interface CHHealthcheckItem {
  id: string; title: string; state: CHHealthcheckState; sentence: string; todo?: string;
  details?: string[]; sql?: string[]; link?: string; linkLabel?: string;
}
export interface CHHealthcheckResponse {
  summary: string; state: CHHealthcheckState; mode: 'cluster' | 'standalone';
  checks: CHHealthcheckItem[]; generatedAt: number;
}
/** v0.10.791 — Replika tutarlılığı (Go chstore.ReplicaConsistencyReport). Salt okuma; karar shard başına sunucuda (replicaVerdict). */
// v0.10.846 — 'removed' | 'unmanaged': ürün kataloğu kararları. Kapsama ölçüsü
// ("shard'ın her host'unda olmalı") yalnız ürünün kurduğu tablolar için
// tanımlı; bu ikisi KIRMIZI değil bilgi kararıdır ve satırda eylem çizilmez.
export type CHReplicaVerdict = 'ok' | 'removed' | 'unmanaged' | 'single' | 'unmapped' | 'lagging' | 'divergent' | 'readonly' | 'session_expired' | 'missing_replica' | 'not_replicated' | 'no_replication';
/** v0.10.818 — shard'ın erişilebilir host'u tabloyu kayıtlı göstermiyor; engine boş = tablo yok, dolu = Replicated değil. */
export interface CHReplicaMissingHost { host: string; engine?: string }
export interface CHReplicaHost { host: string; shard: number; replica: number; macros?: Record<string, string> }
export interface CHReplicaState {
  host: string; shard: number; replica: number; zkPath: string; replicaName: string;
  totalReplicas: number; activeReplicas: number; readonly: boolean; sessionExpired: boolean;
  delayS: number; queue: number; lastException?: string;
  rows: Record<string, number>; // partition → aktif parçalardaki satır
  totalRows: number;
  /** v0.10.818 — system.tables motoru; runbook eksik host'ta aynı aileyi kurar. */
  engine?: string;
}
export interface CHReplicaShard { shard: number; replicas: CHReplicaState[]; verdict: CHReplicaVerdict; hint: string; divergentPartition?: string; divergencePct?: number; /** eksik olan replika */ divergentHost?: string; missing?: CHReplicaMissingHost[] }
// v0.10.824 — inner: ad `.inner_id.` önekli (combined MV'nin gizli hedefi);
// view: çözülebildiyse MV'nin adı. Tablo düzeyi onarım merdiveni (ATTACH
// PARTITION + EXCHANGE) burada UYGULANMAZ — EXCHANGE uuid'yi taşımaz.
/** v0.10.830 — orphan = küme genelinde hiçbir MV bu uuid'yi adreslemiyor (roster eksikse HİÇ doldurulmaz);
 *  viewHosts = sahibin gerçekten bulunduğu host'lar — "view: X" satırı X'in O HOST'ta durduğunu kanıtlamaz. */
/** v0.10.846 — catalog: tablonun ÜRÜN KATALOĞUNDAKİ yeri. 'removed' = ürünün
 *  kaldırdığı tablo (removedSince o sürüm), bir sonraki boot küme genelinde
 *  siler; 'unmanaged' = Coremetry yönetmiyor. İkisinde de kapsama ölçüsü
 *  koşmaz (shard.missing boş gelir) ve satırda onarım/seed çizilmez. */
export type CHReplicaCatalog = 'removed' | 'unmanaged';
/** v0.10.846 — seedable: sunucu bu ad için KANONİK bir tanım bulabiliyor mu
 *  (chstore.seedCanonicalArgs)? "İlk replikayı kur" düğmesi bu ÖLÇÜLMÜŞ
 *  cevaba bakar. Önceden FE ada bakıp tahmin ediyordu ve `<ürün>_old` gibi
 *  göç yedeklerinde düğmeyi çiziyordu, sunucu ise reddediyordu. */
/** v0.10.965 — statePath: state tablosunun tablo düzeyi ZK yolu türü (birleşikse yok). Shard kararı değişmez. */
export interface CHReplicaTable { table: string; shards: CHReplicaShard[]; verdict: CHReplicaVerdict; view?: string; inner?: boolean; orphan?: boolean; viewHosts?: string[]; catalog?: CHReplicaCatalog; removedSince?: string; seedable?: boolean; statePath?: 'legacy' | 'mixed' }
/** v0.10.965 — statePaths: state tablolarının ZK yolu denetimi + boot kilidi (tek düğümde yok). */
export interface CHReplicaConsistencyResponse { cluster: string; database: string; loadBalancing: string; hosts: CHReplicaHost[]; tables: CHReplicaTable[]; generatedAt: number; notes?: string[]; warnings?: string[]; lossError?: string; lossUnjudged?: number; statePaths?: CHStatePathCheck }
/**
 * v0.10.820 — Replika onarımı (Go chstore.ReplicaRepairPlan / ReplicaRepairResult).
 * blocked dolu = Uygula reddedilir; mode plain = düz tablo (_fix + ATTACH +
 * EXCHANGE), missing = tablo yok (eşten klon), seed = shard'da HİÇ Replicated
 * replika yok, bu host İLK replika olur (v0.10.829; eş yok → peer/peerReplica
 * boş, peerBytes 0), seed_empty = shard hiç tablo taşımıyor (veri TAŞINMAZ:
 * _fix/ATTACH/EXCHANGE/Temizle yok, tek CREATE + SYNC).
 */
export interface CHReplicaRepairPartition { id: string; parts: number; rows: number; bytes: number }
/** v0.10.829 — istek kipi: boş/undefined = eşe katıl, 'seed' = ilk replikayı kur. */
export type CHReplicaRepairMode = 'seed';
export interface CHReplicaRepairPlan {
  table: string; shard: number; host: string; database: string; mode: 'missing' | 'plain' | 'seed' | 'seed_empty';
  peer: string; zkPath: string; peerReplica: string; targetReplica: string; engine: string;
  partitions: CHReplicaRepairPartition[]; totalRows: number; totalBytes: number;
  steps: string[]; cleanup?: string[]; blocked?: string[]; warnings?: string[]; checks: string[];
  /** Hedefte `<t>_fix` duruyor (yarım kalmış onarım / EXCHANGE sonrası eski düz tablo) → Temizle sunucu durumundan. */
  fixExists: boolean;
  /** Eşin tablo boyutu (klonlanacak) ve hedefin boş alanı; 0 = okunamadı. */
  peerBytes: number; targetFreeBytes: number;
}
export interface CHReplicaRepairVerify { registered: boolean; zkPath?: string; replicaName?: string; totalReplicas: number; activeReplicas: number; readonly: boolean; engine?: string }
export interface CHReplicaRepairResult { ok: boolean; table: string; shard: number; host: string; mode: string; steps: string[]; syncPending: boolean; verify: CHReplicaRepairVerify; verifyError?: string }
/**
 * v0.10.965 — State tablolarının ZK yolu (Go chstore.StatePathCheck /
 * StatePathRebuildPlan / StatePathRebuildResult). Operatör kararı 2026-09-27:
 * on state tablosu (ingest_ledger, ai_eval_runs + sekiz Rollouts v2) birleşik
 * yolda DROP + CREATE, veri taşınmaz. v0.10.971 — boot'un kural 3'ü kalktı
 * (hiç var olmayan state tablosu her zaman birleşik yola kurulur): kilit
 * alanları (lockOpen / lockReason / lockOpensAfter / partialOK) yok;
 * stillLegacyAfter / stillLegacy yalnız bilgi (bölünmüş kalan eski tablolar).
 */
export interface CHStatePathGroup { path: string; hosts: string[]; rows: number; unified: boolean }
export type CHStatePathClass = 'derived' | 'operator_exception' | 'empty_only';
export interface CHStatePathTable {
  table: string; kind: 'legacy' | 'mixed' | 'absent'; groups: CHStatePathGroup[]; rows: number;
  rebuildable: boolean; class?: CHStatePathClass; classNote?: string;
}
export interface CHStatePathCheck {
  zkPrefix: string;
  /** Küme tanımındaki her host cevap verdi mi; unreachable = tanımdaki − cevap veren. */
  complete: boolean; unreachable: number; unified: number; legacy: CHStatePathTable[];
}
export type CHStatePathState = 'legacy' | 'absent' | 'unified' | 'legacy_partial' | 'unified_partial' | 'mixed' | 'unknown';
export type CHStatePathAction = 'rebuild' | 'create' | 'skip' | 'blocked';
export interface CHStatePathRebuildTable {
  table: string; state: CHStatePathState; action: CHStatePathAction; rows: number; groups: CHStatePathGroup[];
  class: CHStatePathClass; classNote: string; detail?: string;
  /** Yalnız apply: çalıştırma sonrası ölçülen durum ve doğrulama. */
  after?: CHStatePathState; verified: boolean;
}
export interface CHStatePathRebuildPlan {
  cluster: string; database: string; zkPrefix: string; hosts: number;
  /** unix ms — onayın parmak izi (sunucu 30 dk'dan eski onayı reddeder). */
  measuredAt: number;
  tables: CHStatePathRebuildTable[]; drops: string[]; creates: string[];
  /** Bilgi: çalıştırmadan sonra eski yolda (bölünmüş) kalacak state tabloları. */
  stillLegacyAfter: string[];
  blocked: string[]; checks: string[]; warnings: string[];
}
export interface CHStatePathAckTable { table: string; state: CHStatePathState; rows: number }
export interface CHStatePathRebuildRequest {
  cluster: string; tables: string[];
  ack: { measuredAt: number; tables: CHStatePathAckTable[] };
}
export type CHStatePathPhase = 'drop' | 'drop_wait' | 'create' | 'verify' | 'done';
export interface CHStatePathRebuildResult {
  ok: boolean; phase: CHStatePathPhase; tables: CHStatePathRebuildTable[]; statements: RollupStmtResult[];
  /** Bilgi: son ölçümde eski yolda kalan state tabloları. */
  stillLegacy: string[]; resume: string; note: string;
}
/** v0.10.757 — Admin "Trace hattı sağlığı" (Go traceHealthResponse). Sayaçlar POD-İÇİ (pod.host). */
export interface CHTraceHealthResponse {
  generatedAt: number;
  rangeS: number;
  pod: {
    host: string; ingestRole: boolean; accepted: number; dropped: number; writeFailed: number; queued: number; capacity: number;
    rejects: Record<string, number>; degrades: Record<string, number>;
  };
  spool?: { measured: boolean; probeError?: string; partial?: boolean; files: number; bytes: number; brokenFiles: number; errorCount: number } | null;
  spoolDegraded: boolean;
  spoolDetail?: string;
  stored: { t: number; spans: number }[];
  storedTotal: number;
  /** v0.10.767 — Faz B: ingest_ledger filo toplamı; toplamlar ve storedSettled yerleşmiş pencere [settledFrom, settledTo). */
  fleet: {
    pods: { pod: string; accepted: number; dropped: number; writeFailed: number; lastSampleAt: number; boots: number }[];
    buckets: { t: number; accepted: number }[];
    accepted: number; dropped: number; writeFailed: number;
    storedSettled: number; storedKnown: boolean; settledFrom: number; settledTo: number;
    /** v0.10.770 — oran [coveredFrom, settledTo) üzerinden; coveredFrom defterin ilk örneğinden. */
    coveredFrom: number; acceptedSettled: number;
    empty: boolean; detail?: string;
  };
  coverage: { def: TraceRootDef; gapDays: string[]; rangeS: number; source?: string; traces: number; withRoot: number; withEntryRoot: number };
  names: { totalSpans: number; bareMethodSpans: number; emptyNameSpans: number; distinctNames: number; topCardinality: { service: string; distinctNames: number }[] };
  /**
   * v0.10.823 — YALNIZ raw=1 istendiğinde gelir: ham span sayımı.
   * total = Distributed (shard başına BİR replika); byHost = her replika ayrı
   * (sağlıklı RF=2'de toplamı total'in iki katıdır — normal). Ayrışma sinyali
   * şard İÇİ yayılım (byShard.spreadPct); notes onu ve Distributed toplamın
   * shard bandı dışına düşmesini anlatır. byHostError = fan-out düştü ama
   * total geçerli (kısmi sonuç).
   */
  raw?: {
    total: number;
    byHost: { host: string; shard: number; count: number }[];
    byShard: { shard: number; hosts: number; min: number; max: number; spreadPct: number }[];
    windowS: number; source: string; notes?: string[]; byHostError?: string;
  };
  errors?: Record<string, string>;
}
// v0.10.733 — kök tanımı ayarı (Go chstore.TraceRootDef; system_settings trace_root_def).
// strict = tam kök (parent boş + ad + servis); entry = tam kök YA DA giriş span'i (server/consumer).
export type TraceRootDef = 'strict' | 'entry';
export interface TraceRootDefSettings { def: TraceRootDef }
/** v0.10.2466 — /api/traces `partial` zarfı. */
export interface TracesPartial {
  reason: 'timeout';
  elapsedMs: number;
  limitSec: number;
  longWaitSec: number;
  coveredFromNs?: number;
}
/** v0.10.2466 — /api/settings/traces-long-wait. */
export interface TracesLongWaitSettings {
  maxSec: number;
  effectiveSec: number;
  minSec: number;
  limitSec: number;
  defaultSec: number;
}
export interface CHMeasureResponse {
  mode: 'cluster' | 'standalone';
  cluster?: string;
  generatedAt: number;
  batchSize: number;
  parts: CHMeasurePartsRow[];
  partsNote?: string;
  events: CHMeasureEventsRow[];
  eventsNote?: string;
  async: CHMeasureAsyncRow[];
  asyncNote?: string;
  insertSize: CHMeasureInsertRow[];
  insertSizeNote?: string;
  queryLogAvailable: boolean;
}

// ── 0011 entity katmanı şeması sihirbazı (v0.10.134) — chstore/entity_layer_admin.go ──
export interface EntityLayerObjectStatus {
  name: string;
  kind: 'column' | 'index' | 'table' | 'mv' | 'distributed';
  table?: string;
  hosts: number;
  haveHosts: number;
  state: 'ok' | 'partial' | 'missing' | 'unknown';
  err?: string;
}
export interface EntityLayerStatusResult {
  cluster: string;
  objects: EntityLayerObjectStatus[];
  /** entity_seen_5m son 15 dk satır — MV gerçekten yazıyor mu. */
  seenRows: number;
  generated: number;
}
/** v0.10.197 — 0012 rollouts katmanı sihirbazı (chstore.RolloutLayer*). */
export interface RolloutLayerStatusResult {
  cluster: string;
  objects: EntityLayerObjectStatus[];
  /** workload_revision_activity_1m son 15 dk satır — MV yazıyor mu. */
  activityRows: number;
  generated: number;
}
/** total = tam pencere sayımı; sampled = hash örneklemi (oranların paydası); total>0 && sampled=0 → kapı kapalı. */
export interface RolloutLayerClusterCoverage { cluster: string; total: number; sampled: number; replicaset: number; image: number; namespace: number }
export interface RolloutLayerPreflightResult {
  clusters: string[];
  suggestedCluster?: string;
  spansLocal: boolean;
  /** 0011 kolonları (cluster / k8s_namespace) var mı — MV onları okur. */
  layer0011: boolean;
  /** span cluster değeri başına kapsama (son 15 dk örneklem). */
  coverage: RolloutLayerClusterCoverage[] | null;
  /** her cluster'da replicaset ≥ %95 → MV (ADIM 6) uygulanabilir. */
  mvGate: boolean;
  uniqRs1h: number;
  uniqImage1h: number;
  probeErrors?: string[];
  supported: boolean;
  detail: string;
  generated: number;
}
/** v0.10.960 — 0015 Rollouts v2'nin sekiz state tablosu, §10.3 sırasıyla (Go:
 *  rollout_v2_schema.go → rolloutV2TableNames). Durum ucu bunları 0012'nin
 *  nesnelerinin ARDINA ekler; kart listeyi bu adlarla 0012 / 0015 diye böler
 *  (tek rozet 0012'yi EKSİK gösteriyordu — inceleme F2). Kayma kapısı:
 *  rolloutV2Layer.contract.test.ts (migrations/0015_rollouts_v2.sql). */
export const ROLLOUT_V2_TABLES = [
  'rollout_events', 'rollout_workload_state', 'argocd_app_status', 'argocd_sync_events',
  'argocd_app_mapping', 'rollout_classification', 'ado_commit_enrichment', 'rollout_worker_runs',
] as const;
/** v0.10.960 — GET /api/admin/rollout-layer/preflight-0015 (chstore.RolloutV2LayerPreflightResult). */
export interface RolloutV2LayerPreflightResult {
  clusters: string[];
  suggestedCluster?: string;
  /** Çakışma probe'unun koştuğu küme: istenen, boşsa önerilen. */
  cluster: string;
  spansLocal: boolean;
  /** cluster_name dolu: boot sekiz tabloyu kendisi kurar; 0015 yalnız eksik host'ları tamamlar. */
  bootManaged: boolean;
  /** Host başına motor (Replicated değil) / ZK yolu çakışmaları; probe koşmadıysa boş. */
  conflicts: string[];
  probeErrors?: string[];
  supported: boolean;
  /** v0.10.975 — her host'ta sekiz tablo, Replicated, birleşik ZK yolunda: uygulama gerekmez. supported yine true (zorla apply no-op); kart Uygula'yı kapatır. */
  installed: boolean;
  /** v0.10.975 — yalnız uygulanabilir kısmi kurulumda host başına eksikler ("host-3: rollout_events, …"); aksi hâlde []. */
  missing: string[];
  detail: string;
  generated: number;
}
/** v0.10.960 — POST apply-0015 cevabı; note her zaman dolu (doğrulama sorgusu). Rollback-0015 = RollupActionResult. */
export interface RolloutV2LayerApplyResult extends RollupActionResult {
  note: string;
}
/** v0.10.252 — 0013 attr_function_id terfi kolonu sihirbazı (chstore.FunctionIDColumn*). */
export interface FunctionIDColumnStatusResult {
  cluster: string;
  objects: EntityLayerObjectStatus[];
  /** spans uygulama yönetimli: boot kolonu kendisi ekler, sihirbaz gerekmez. */
  bootManaged: boolean;
  /** son 10 dk: kolon dolu mu ("kolon var" ≠ "dolu"). */
  filled: number;
  total: number;
  generated: number;
}
export interface FunctionIDKeyCount { key: string; count: number }
// ── 0017 attr_kvh ALIAS sihirbazı (v0.10.2410) — chstore/attr_kvh_alias_admin.go ──
export interface AttrKVHObjectStatus {
  name: string; kind: 'column' | 'index'; table: string;
  want: 'present' | 'absent' | 'alias';
  hosts: number; haveHosts: number;
  state: 'ok' | 'partial' | 'missing' | 'unknown'; err?: string;
}
export interface AttrKVHStep {
  id: 'columns' | 'indexes' | 'switch' | 'legacy' | 'materialize';
  title: string;
  state: 'done' | 'pending' | 'partial' | 'unknown' | 'optional';
  detail?: string;
  objects: AttrKVHObjectStatus[];
  sql: string[];
}
export interface AttrKVHCheck { name: string; ok: boolean; blocking: boolean; detail: string }
export interface AttrKVHPod { id: string; hostname: string; version: string; mode: string; isThisPod: boolean }
export interface AttrKVHPartition { id: string; partition: string; parts: number; rows: number; bytes: number; materialized: boolean }
export interface AttrKVHJob {
  running: boolean; cluster?: string; startedBy?: string; startedAt?: number; doneAt?: number;
  materialize: boolean; step?: string; failedStep?: string; err?: string;
  log: RollupStmtResult[];
}
export interface AttrKVHAliasStatus {
  cluster: string; hosts: number; bootManaged: boolean; spansLocal: boolean;
  thisPodMode: string; bloomUsed: number;
  checks: AttrKVHCheck[];
  hostInfo: { host: string; version: string; freeBytes: number; totalBytes: number }[];
  steps: AttrKVHStep[];
  pods: AttrKVHPod[];
  partitions: AttrKVHPartition[];
  pendingMutations: number;
  /** zorunlu dört adımdan biri bitmemiş — kart yalnız o zaman görünür. */
  pending: boolean;
  blocker?: string;
  job: AttrKVHJob;
  generated: number;
}
// v0.10.2424 — arka plan MATERIALIZE INDEX|PROJECTION işleri (skipidx_materialize.go).
export interface SkipMatPartition {
  id: string; state: 'pending' | 'running' | 'done' | 'failed' | 'dropped' | string;
  attempts?: number; nextAt?: number; issuedAt?: number; doneAt?: number; err?: string;
}
export interface SkipMatJob {
  id: string; table: string; local: string; cluster: string; kind: string; name: string;
  state: 'pending' | 'running' | 'paused' | 'done' | 'failed' | 'cancelled' | 'declined' | string;
  createdAt: number; createdBy?: string; updatedAt: number; note?: string;
  partitions: SkipMatPartition[];
  counts: { total: number; done: number; pending: number; running: number; failed: number; dropped: number };
  sql?: string;
}
export interface SkipMatStatus {
  jobs: SkipMatJob[]; active: boolean; failing: boolean; health?: string; generated: number;
}
// Trace inceltme (chstore/trace_thinning*.go): shadow yalnız ölçer, on eski trace'leri siler.
export interface TraceThinningSettings { mode: 'off' | 'shadow' | 'on'; keepPercent: number; fullDays: number; confirmDelete?: boolean }
export interface TraceThinningClassCount { traces: number; spans: number }
export type TraceThinningClass = 'hash' | 'error' | 'ref' | 'slow';
export interface TraceThinningDay {
  day: string; measuredAt: number; keepPercent: number;
  spans: number; bytes: number; traces: number; keepTraces: number; keepSpans: number; bytesSaved: number;
  byClass: Partial<Record<TraceThinningClass, TraceThinningClassCount>>;
  sampledTraces: number; sampleDen: number; bucketFraction: number;
  refsInDay: number; refsTruncated?: boolean; elapsedMs: number; note?: string; failed?: boolean;
}
export interface TraceThinningTotals {
  days: number; spans: number; bytes: number; traces: number; keepTraces: number; keepSpans: number; bytesSaved: number;
  byClass: Partial<Record<TraceThinningClass, TraceThinningClassCount>>;
}
export interface TraceThinningStatus {
  settings: TraceThinningSettings; days: TraceThinningDay[]; totals: TraceThinningTotals;
  bandDays: number; pending: number; lastRunAt?: number; lastError?: string; generated: number;
  run: TraceThinningRun; retentionDays: number;
}
export interface TraceThinningRunDay {
  partition: string; percent: number; stage: 'keep' | 'delete' | 'done' | 'failed';
  err?: string; doneAt?: number;
  spansBefore?: number; bytesBefore?: number; spansAfter?: number; bytesAfter?: number;
}
export interface TraceThinningRun {
  days: TraceThinningRunDay[]; active?: string; doneDays: number; bytesSaved: number; note?: string; lastError?: string;
}
/** fullSince (unix ms) öncesinde en az bir gün inceltildi; 0 = hiç. */
export interface TraceThinningCoverage { fullSince: number; keepPercent: number }
// v0.10.2425 — spans.db_statement n-gram indeksi kartı (spans_ngram_admin.go).
export interface SpansNgramStatus {
  cluster: string; local: string; hosts: number; haveHosts: number;
  indexState: 'ok' | 'partial' | 'missing' | 'unknown' | string;
  addSql: string; partitions: number; job?: SkipMatJob;
  pending: boolean; blocker?: string; err?: string; generated: number;
}
export interface FunctionIDColumnPreflightResult {
  clusters: string[];
  suggestedCluster?: string;
  spansLocal: boolean;
  bootManaged: boolean;
  /** son 10 dk'da gelen yazımlar (function_id / FUNCTION_ID), örneklemden ölçeklenmiş. */
  keyCounts: FunctionIDKeyCount[];
  columnExists: boolean;
  indexExists: boolean;
  filled: number;
  total: number;
  probeErrors?: string[];
  supported: boolean;
  detail: string;
  generated: number;
}
export interface EntityLayerPreflightResult {
  clusters: string[];
  suggestedCluster?: string;
  spansLocal: boolean;
  /** 0..1 — son 15 dk span'lerinde k8s.pod.name taşıyan oran. */
  podAttrCoverage: number;
  uniqPods1h: number;
  probeErrors?: string[];
  supported: boolean;
  detail: string;
  generated: number;
}

export interface MetricResolveResult {
  series: SpanMetricSeries[];
  tier: string;
  stepSeconds: number;
  // v0.9.809 (dürüstlük) — 50k satır tavanı doldu: ORDER BY gk alfabetik
  // olduğundan geç harfli seriler KOMPLE düşmüş olabilir. Kardeş zarflar
  // (SpanMetricResult, /api/metrics/query) bunu v0.9.458'den beri
  // taşıyordu; resolver yolu şeritsizdi. totalSeries YOK ve olmayacak:
  // bu yolda top-N kırpması hiç yaşanmıyor, tavan ısırdığında da gerçek
  // toplam sorgudan bilinemiyor (bkz. chstore/metricresolve.go).
  rowsCapped?: boolean;
  exemplars?: MetricExemplar[];
}

// v0.6.56 — explicit OTel histogram over a window: shared bucket bounds,
// one summed bucket-count vector per time bucket, and p50/p95/p99 estimated
// from those vectors at read time. Drives the /metrics histogram heatmap
// (the avg line can't show the distribution; this does).
export interface HistogramResult {
  bounds: number[];     // explicit upper bounds (len N)
  times: number[];      // ns epoch, one per time bucket
  counts: number[][];   // [timeBucket][bucket] summed (len N+1, last = +Inf)
  p50: number[];
  p95: number[];
  p99: number[];
  skipped: number;      // series dropped for a mismatched bucket layout
  // v0.9.473 (dürüstlük A13) — 200k satır tavanı doldu: pencerenin SAĞ
  // kenarı kesik olabilir ("trafik düştü" yanılsaması).
  rowCapped?: boolean;
  // v0.9.1157 (VM Faz 2) — ısı haritası neden BOŞ döndü.
  //
  // Yalnız VictoriaMetrics yolu doldurur: orada sorgu, operatörün
  // YAZMADIĞI bir seri adına gidiyor (`<ad>_bucket`), yani boş bir panel
  // "pencerede veri yok" ile "bu metrik histogram değil"i ayırt
  // edilemez kılıyor. ClickHouse yolu hiç set etmez (kova düzeni satırın
  // kendisinde), o yüzden alan bir CH kurulumunda hiç görünmez.
  note?: string;
  // v0.10.1835 — meta zarfı (MetricResultMeta).
  meta?: MetricResultMeta;
}

// ── Alerts & Problems ───────────────────────────────────────────────────────

// v0.10.331 — hedefli kural: belirli bir DB ifadesi (stmt_hash) için eşik.
// Ölçü db_statement_summary_5m (tüm çağıranlar); metrik db_stmt_{p95,p99,max,avg}_ms.
export interface RuleTarget {
  // v0.10.554 — kafka_client: servisin Kafka istemcisi (topic/clientId isteğe
  // bağlı daraltma); değer VM'den. db_statement: stmtHash zorunlu.
  // v0.10.705 — http_route: bir servisin tek http.route'u (service + route);
  // ölçü spanmetrics_1m, metrik http_route_* ailesi.
  // vm_metric: VictoriaMetrics'teki herhangi bir metrik (metricName …; servis
  // süzgeçle verilir, kuralın service alanı boş).
  // trace_query: trace araması — servisin giriş istekleri (service zorunlu);
  // ölçü trace_* ailesi (components/coremetry/alerts/traceRule.ts).
  // condition: sabit sınır dışındaki koşul. Neyin ölçüldüğü `base`te, koşul
  // `when`de; log sorgusu kuralın değil hedefin alanındadır
  // (internal/chstore/alert_condition.go).
  kind: 'db_statement' | 'kafka_client' | 'http_route' | 'vm_metric' | 'trace_query' | 'condition';
  base?: 'service' | 'log_query' | 'db_statement' | 'kafka_client' | 'http_route' | 'vm_metric' | 'trace_query';
  when?: 'normal' | 'no_data';
  /** when = normal: sınır = o saatin normali × factor ("<" ise ÷ factor). */
  factor?: number;
  logQuery?: string;
  dbSystem?: string;
  dbName?: string;
  stmtHash?: string;
  sample?: string;
  service?: string;
  topic?: string;
  clientId?: string;
  route?: string;
  metricName?: string;
  aggregation?: MetricRuleAgg;
  metricFilters?: RuleMetricFilter[];
  groupBy?: string[];
  /** Veri gelmeyince açık Problem: 'keep' (boşsa da bu) açık kalır, 'resolve' kapanır. */
  noData?: 'keep' | 'resolve';
  operation?: string;
  onlyErrors?: boolean;
  minDurationMs?: number;
  env?: string;
  cluster?: string;
  traceFilters?: FilterExpr[];
}
// POST /api/alert-rules/week-preview — kural son 7 günde kaç kez çalardı.
export interface RuleWeekEvent { from: number; to: number; open: boolean; peak: number; name?: string } // ns
export interface RuleWeekSeries { name: string; points: { t: number; v: number | null; limit?: number }[] }
export interface RuleWeekPreview {
  code: string; // ok | no_data | learning | needs_service | too_many_series | too_many_groups | unread | no_source | sampling | too_expensive
  message?: string;
  /** Gerçekten ölçülen aralık (ns); kaynak 7 günü kaldırmıyorsa kısadır. */
  from: number;
  to: number;
  stepSec: number;
  /** Adım, kuralın bakma sıklığından kaba. */
  approx: boolean;
  source?: string;
  opened: number;
  openNow: boolean;
  /** Kaç an vardı; kaçı ölçüldü, okunamadı, az istekliydi, normali bilinmiyordu, normali alt sınırın altındaydı. */
  points: number;
  measured: number;
  unread: number;
  few: number;
  learning: number;
  quiet: number;
  groups: number;
  warnings?: string[]; // counter_needs_rate | rate_on_gauge
  events: RuleWeekEvent[];
  series: RuleWeekSeries[];
}
// GET /api/alert-rules/condition-status — koşullu kuralların son değerlendirmesi (at 0 = yok).
export interface ConditionRuleStatus { code: string; message?: string; value?: number; normal?: number; limit?: number; days?: number }
export interface ConditionRuleStatuses { at: number; rules: Record<string, ConditionRuleStatus> }
// GET /api/alert-rules/trace-status — son değerlendirmenin durumu (at 0 = yok).
export interface TraceRuleStatus { code: string; message?: string; value?: number; samples: number }
export interface TraceRuleStatuses {
  at: number;
  rules: Record<string, TraceRuleStatus>;
  /** Başarılı istekleri de sayan ölçüler bu kurulumda doğru hesaplanabiliyor mu. */
  weightReady: boolean;
}
export type MetricRuleAgg = 'avg' | 'sum' | 'max' | 'min' | 'rate';
export interface RuleMetricFilter {
  key: string;
  op: '=' | '!=';
  value: string;
}
// GET /api/alert-rules/metric-status — son değerlendirmenin durumu (at 0 = yok).
export interface MetricRuleStatus {
  code: string;
  message?: string;
  series: number;
  breached: number;
  open: number;
}
export interface MetricRuleStatuses {
  at: number;
  rules: Record<string, MetricRuleStatus>;
}
// /api/db/statements/search satırı (SQL arama seçici).
export interface StatementSearchRow {
  dbSystem: string;
  dbName: string;
  stmtHash: string;
  sample: string;
  execs: number;
  p95Ms: number;
  services: string[];
}
// v0.10.519 — kuralın ekip-maili hedefi. mode: 'add' = sahip + SRE'ye ek
// (varsayılan), 'only' = yalnız bu ekipler. Adresler Settings → Team routing.
export interface RuleNotify {
  teams: string[];
  mode?: 'add' | 'only';
}

export interface AlertRule {
  id: string;
  name: string;
  service: string;
  metric: string;
  comparator: string;
  threshold: number;
  windowSec: number;
  severity: string;     // info | warning | critical
  enabled: boolean;
  builtIn: boolean;
  // Optional URL to the team's runbook for this rule. When set,
  // a "Runbook ↗" button surfaces on Problem detail / alerts
  // notifications so the oncall lands on the playbook in one
  // click instead of digging through Confluence.
  runbookUrl?: string;
  // v0.10.331 — hedefli kural (DB ifadesi); yoksa sıradan servis kuralı.
  target?: RuleTarget;
  // v0.10.519 — kural bazında ekip bildirimi; yoksa sahip + SRE (varsayılan).
  notify?: RuleNotify;
  // Noise-dampening knobs (v0.5.127-129). All default to 0 =
  // legacy fire-immediately behaviour; operators opt in per rule.
  forSec?: number;       // sustained breach gate
  minSamples?: number;   // sample-count floor
  cooldownSec?: number;  // post-resolution silence
  // Saved-search log alert (v0.5.242). When populated, the
  // evaluator counts log matches via the logstore in this
  // window and compares to threshold via comparator — instead
  // of running the span-derived Metric path. Operator-defined
  // anomaly coverage to complement the curated regex detector.
  logQuery?: string;
  // Imported ES Watcher definition (Faz-1). When set the evaluator
  // runs the watcher path instead of the metric/log-query paths;
  // metric === 'watcher' by convention. Stored verbatim server-side.
  watcherJson?: string;
  createdAt: number;
}

// ── ES Watcher import (Faz-1) ───────────────────────────────────────────────
// POST /api/watchers/import — dry-run returns the mapping report only;
// live import adds imported/ruleId. Findings mirror internal/watcher.

export type WatcherSupport = 'supported' | 'partial' | 'unsupported';

export interface WatcherFinding {
  field: string;
  status: WatcherSupport;
  reason: string;
}

// Projection preview — the exact fields the imported rule will run with.
export interface WatcherRulePreview {
  name: string;
  comparator: string;
  threshold: number;
  windowSec: number;
  cooldownSec: number;
}

export interface WatcherImportReport {
  findings: WatcherFinding[];
  enabled: boolean;
  disabledReason?: string;
  rule: WatcherRulePreview;
}

export interface WatcherImportResult {
  report: WatcherImportReport;
  imported?: boolean;
  ruleId?: string;
}

// ── /watchers page (v0.9.196) ───────────────────────────────────────────────
// GET /api/watchers/summary — rule_id → rollup, ONE bounded problems
// GROUP BY for the whole fleet (never per-row history calls).
export interface WatcherSummaryEntry {
  lastFire: number;   // unix ns of the newest fire; 0 = never fired
  fires24h: number;   // problems opened in the trailing 24h
  openNow: boolean;   // an open/acknowledged problem exists right now
  // M4 granular sparklines — the same trailing-24h fires split into 24
  // one-hour slots, oldest→newest (slot 23 = the last hour). Absent
  // for rules that never fired; the list cell degrades to the count.
  firesHourly?: number[];
  // Structural can't-run reason recomputed from the stored definition
  // for DISABLED rules (script condition, no executable search, …).
  // Absent for enabled rules and for hand-disabled runnable watches.
  disabledReason?: string;
}

// GET /api/watchers/{id}/history — one rule's drawer timeline: recent
// problems (fire = startedAt, resolve = resolvedAt) + the notification
// rows recorded for those problem ids (related_kind='watcher').
export interface WatcherHistory {
  problems: Problem[];
  notifications: NotificationLogEntry[];
  // v0.9.197 — bu watcher'ın bir fire'ı ŞU AN hangi kanallara giderdi
  // (enabled + minSeverity + match-rule süzgeçlerinden geçenler).
  channels: WatcherChannelInfo[];
}

export interface WatcherChannelInfo {
  name: string;
  kind: string;
}

// ── Runbooks (v0.7.0) ───────────────────────────────────────────────────────
// Operator-authored executable procedures (OneUptime model). A Runbook is an
// ordered list of steps; automated steps (http/javascript/bash) run on the
// coremetry-agent, manual/query resolve server-side. See
// docs/runbooks-agent-design.md.
export type RunbookStepKind = 'manual' | 'query' | 'http' | 'javascript' | 'bash';

export interface RunbookStep {
  id: string;
  order: number;
  kind: RunbookStepKind;
  title: string;
  instructions?: string;             // markdown
  expected?: string;                 // expected outcome (manual)
  query?: string;                    // kind=query — CH SQL / Explore DSL
  url?: string;                      // kind=http
  method?: string;                   // kind=http
  headers?: Record<string, string>;  // kind=http
  body?: string;                     // kind=http
  timeoutMs?: number;                // kind=http|bash
  script?: string;                   // kind=javascript
  command?: string;                  // kind=bash
}

export interface Runbook {
  id: string;
  title: string;
  description?: string;              // markdown — the "knowledge"
  steps: RunbookStep[];
  enabled: boolean;
  labels?: string[];
  createdBy?: string;
  createdAt: number;
  updatedAt: number;
  notifyOnComplete?: boolean;  // fire a completion notification (v0.7.7)
  notifyChannels?: string[];   // which channel TYPES (email/slack/teams/zoomchat/webhook/whatsapp); empty = email (v0.7.22)
}

export type RunbookExecStatus =
  | 'running' | 'waiting_for_user' | 'completed' | 'failed' | 'cancelled';
export type RunbookStepStatus =
  | 'pending' | 'running' | 'waiting_for_user' | 'completed' | 'skipped' | 'failed';

// StepState is a step's snapshot + live status within an execution. Steps
// are frozen at execution start (snapshot-on-start) so template edits never
// rewrite a historical run — this IS the audit trail.
export interface RunbookStepState {
  stepId: string;
  order: number;
  kind: RunbookStepKind;
  title: string;
  instructions?: string;
  status: RunbookStepStatus;
  by?: string;        // user (manual) or agent id (automated)
  note?: string;
  output?: string;    // stdout / returnValue / HTTP body
  error?: string;
  startedAt?: number;
  endedAt?: number;
}

export interface RunbookExecution {
  id: string;
  runbookId: string;
  titleSnapshot: string;
  status: RunbookExecStatus;
  startedBy?: string;
  startedAt: number;
  completedAt?: number;
  problemId?: string;
  stepStates: RunbookStepState[];
  updatedAt: number;
}

// Noisy-rules report row (v0.5.131). Pairs a rule's open-rate
// stats with a heuristic suggestion + the current knob values
// so the UI can render a one-click "Apply" affordance.
export interface NoisyRule {
  ruleId: string;
  ruleName: string;
  severity: string;
  openCount: number;
  medianDurSec: number;
  lastFiredNs: number;
  totalDurSec: number;
  suggestion: string;
  suggestedForSec?: number;
  suggestedMinSamples?: number;
  suggestedCooldownSec?: number;
  currentForSec: number;
  currentMinSamples: number;
  currentCooldownSec: number;
}

// v0.9.550 — evaluator kalp atışı. Boş bir Problems sayfasının
// "sorun yok" mu yoksa "evaluator ölü" mü olduğunu ayırt eder.
// status='unknown' ÖLÇEMEDİK demektir; asla iyi haber olarak
// gösterilmemeli (backend: internal/api/evaluator_health.go).
export interface EvaluatorHealth {
  status: 'ok' | 'stale' | 'failing' | 'unknown';
  reason: string;
  /** Son tikten bu yana geçen saniye; unknown iken -1. Sunucu hesaplar
   *  (tarayıcı saati kaymış olabilir). */
  ageSec: number;
  durationMs: number;
  rules: number;
  opened: number;
  resolved: number;
  err?: string;
  version?: string;
}

/** v0.10.1054 — yinelenen kuralının "olası neden" saymadığı, nötr kalan
 *  deploy (chstore.RecentDeploy şekli; Problem / AnomalyEvent / InboxItem). */
export interface PriorDeploy {
  version: string;
  timeUnixNs: number;
  ageSeconds: number;
}

export interface Problem {
  id: string;
  // v0.10.706 — okuma-anı: kategori + görüntü kimliği ("P-xxxxx", türetilmiş,
  // sıralı değil; /api/problems/{id} ve palet bunu çözer).
  category?: ProblemCategory;
  displayId?: string;
  // Runbook URL — composed at read time on the backend from
  // the firing alert rule (preferred) or the service catalog
  // metadata (fallback). Empty when neither carries one.
  runbookUrl?: string;
  ruleId: string;
  ruleName: string;
  severity: string;
  // Problemin ÖZNESİ — `kind`'a göre okunur. kind='service' ise bir
  // servis adı, kind='db' ise `db:<system>@<instance>` biçiminde bir
  // veritabanı kimliği. Alanın adı `service` KALDI (v0.9.1338): tel
  // sözleşmesi geriye dönük, yeni olan tür etiketi.
  service: string;
  // Özne TÜRÜ (v0.9.1338, entity-model Faz 4b). Alan YOKSA ya da boşsa
  // 'service' demektir — eski satırlar ve kolonun eklendiği boot bu
  // daldan geçer. Sınıflandırmayı elle yapma, lib/problemSubject.ts'in
  // subjectKind()'ını çağır.
  kind?: string;
  metric: string;
  value: number;
  threshold: number;
  // v0.9.976 — ihlalin yönü, kuraldan açılışta kopyalanır (> >= < <=); eski
  // satırlarda yok. v0.10.1064: alarm grafiğinin eşik etiketi.
  comparator?: string;
  // v0.9.403 — runtime pod alarmının pod kimliği (401: service artık
  // birleşik ad taşımaz); diğer üreticilerde boş.
  pod?: string;
  status: string;       // open | resolved
  description: string;
  // v0.10.2163 (Davis tarzı tek Problem D4) — okuma-anı: bu Problem'e
  // birleşen olay ve farklı dedektör sayısı (yalnız üyesi olan açık sahipte).
  eventCount?: number;
  eventDetectors?: number;
  // Triage assignee (v0.5.209). Two shapes:
  //   • team name auto-set on open from service_metadata.ownerTeam
  //   • email of an operator after manual claim
  // Empty = unassigned.
  assignee?: string;
  // Priority bucket (v0.5.210) — computed at read time from
  // severity + breach magnitude + deploy proximity. P1 = handle
  // now, P2 = handle today, P3 = handle when convenient. UI
  // filter defaults to "P1 + P2 only" so the inbox surfaces
  // signal first. priorityReason is the short string that
  // explains the bucket pick ("critical + deploy 4m before",
  // "2.5x threshold").
  priority?: 'P1' | 'P2' | 'P3';
  priorityReason?: string;
  startedAt: number;
  resolvedAt?: number;
  // k8s/openshift clusters the firing service was active in
  // around the problem time — read-time enriched.
  clusters?: string[];
  // Owning team + SRE/reliability team for the firing service,
  // read-time enriched from the service catalog (NOT stored on the
  // problems row — a catalog edit reflects on the next refresh).
  // Empty when the service has no catalog entry. Powers the
  // owner/SRE team filters on /problems (v0.8.290), mirroring the
  // inbox + Services pattern.
  ownerTeam?: string;
  sreTeam?: string;
  // teamsVia (v0.9.1345) — takımlar DOLAYLI çözüldüyse, hangi servisin
  // katalog satırından geldikleri. BOŞ = doğrudan (özne bir servis ve
  // takımlar kendi satırından geliyor).
  //
  // Yalnız db konularında dolar (kind='db'): onların `service` alanı bir
  // `db:<system>@<instance>` kimliği ve kataloğda satırı YOK, o yüzden
  // sahiplik "bu veritabanını EN ÇOK ÇAĞIRAN servisin takımı" kuralıyla
  // türetilir (operatör kararı 2026-08-24).
  //
  // Alan dolduğunda YÜZEY ÇEKİNCE KOYMAK ZORUNDA: türetim veritabanı
  // SİSTEMİ düzeyinde yapılıyor, tekil örnek düzeyinde değil, yani aynı
  // sistemden birden çok küme varsa hepsi aynı takıma yazılır. Yalnız
  // takım adını göstermek bunu kesin bir atıf gibi gösterirdi.
  teamsVia?: string;
  // Most recent service.version deploy observed in the 30 min
  // before this problem opened, or undefined. Surfaced as a
  // "deployed v1.2 · 6m before" tag so operators see the
  // "regression coincides with deploy" pattern instantly.
  recentDeploy?: {
    version: string;
    timeUnixNs: number;
    ageSeconds: number;
  };
  // v0.10.1054 — "hiçbir şey kaybolmaz": yinelenen kuralı deploy'u "olası
  // neden" saymadığında (recentDeploy yok) o deploy burada, NÖTR. Ekran onu
  // renksiz yazar: satır ipucu, "ne zaman" eki, zaman çizelgesinde düz satır.
  // Ölçülen gerilemede sunucu onu yeniden recentDeploy yapar (bu alan boşalır).
  priorDeploy?: PriorDeploy;
  // v0.10.1054 — yalnız anomaliden terfi etmiş Problem'de (ruleId
  // "anomaly-auto:…") ve kaynak olay hâlâ bu Problem'in bölümündeyken:
  // olayın bölüm sayacı (> 1) ve ilk başlangıcı (AnomalyEvent.episodeCount /
  // firstStartedAt ile aynı anlam). Satır anomali satırıyla aynı "yinelenen"
  // işaretini çizer; kural tutarsa recentDeploy zaten gelmez.
  episodeCount?: number;
  firstStartedAt?: number;
  // v0.10.1054 — yalnız deploy raporu / rollout çekmecesi: kaynak olay o
  // deploy'dan önce de DÜZENLİ görülüyordu (AnomalyEvent.predatesDeploy ikizi).
  // Satır listede kalır, "yinelenen" işaretli.
  predatesDeploy?: boolean;
  // AI auto-explain summary (v0.5.254) — populated by the
  // background problemExplainer goroutine within ~30s of a critical
  // problem opening. Empty when Copilot isn't configured or the
  // problem hasn't been processed yet. The UI shows a small chip;
  // clicking it expands the full blurb inline.
  aiSummary?: string;
  aiSummaryAt?: number;
  // Root-cause ribbon summary (rc #3) — the worker's persisted top-suspect
  // for this problem, joined at read time by the /problems list handler.
  // Absent until the worker synthesizes a hypothesis (→ honest "no clear
  // cause yet" ribbon). Powers RootCauseRibbon's collapsed chip with no
  // per-row fetch; the expand reads the full /rootcause fan-out.
  rootCause?: RootCauseSummary;
  /** Kök neden okuması düştü; "belli değil" denmez. */
  rootCauseUnread?: boolean;
}

// ── Errors Inbox ────────────────────────────────────────────────────────────

export type ExceptionGroupState =
  | 'new'
  | 'acknowledged'
  | 'resolved'
  | 'regressed'    // auto-flipped from resolved when it occurs again
  | 'ignored';

export interface ExceptionGroup {
  fingerprint: string;
  type: string;
  message: string;
  service: string;
  /** v0.10.364 — liste ucu doldurur (Triage Inbox kuralı); tekil GET'te yok. */
  priority?: 'P1' | 'P2' | 'P3';
  priorityReason?: string;
  /** v0.10.2303 — gerekçenin metin anahtarı (yalnız liste ucu); TR arayüz metni aynen çizer. */
  priorityReasonMsg?: StdMsg;
  state: ExceptionGroupState;
  assignee: string;       // user id; '' = unassigned
  firstSeen: number;      // unix ns
  lastSeen: number;       // unix ns
  resolvedAt?: number;    // unix ns, present only when state was/is resolved
  occurrences: number;
  /** v0.10.1072 — grubun en son resolve edildiği andaki occurrences (regressed
   *  grubun P1 kapısı bunun üstündeki hacme bakar). Yok/0 = anlık görüntü yok. */
  occurrencesAtResolve?: number;
  notes: string;
  // v0.9.415 — ExceptionExplainer'ın proaktif kök-sebep özeti (P1
  // gruplara arka planda dolar); boş/yok = henüz üretilmedi.
  aiSummary?: string;
  /** v0.10.949 — aynı exception (tür + normalize mesaj) aynı anda kaç
   *  serviste görüldü (kendisi dahil); ≥2 ise varsayılan 5 tabanından muaf.
   *  spreadServices: diğer servisler (≤5, sıralı). Yoksa/1 = tek servis. */
  spread?: number;
  spreadServices?: string[];
  /** v0.10.1092 — Oracle hata tablosu grubu (`ora:` parmak izi): kaynak +
   *  kanal / servis kırılımı. Span grubunda yok. */
  oracle?: OracleGroupInfo;
}

/** v0.10.1092 — chstore.OracleGroupInfo: Oracle grubunun kimliği + kırılımı
 *  (tazeleyicinin blob'u). type = hata kodu, message = operasyon kodu. */
export interface OracleGroupInfo {
  sourceId?: string;
  sourceName: string;
  code: string;
  operation: string;
  channels: { name: string; count: number }[];
  services: { name: string; count: number }[];
  /** kırılımdaki ayrık servis sayısı ("N servis") */
  serviceCount: number;
  /** kaynak çözüldü (false: kaynak silinmiş — kırılım boş) */
  known: boolean;
  /** last_seen'in yapısal gecikmesi (yalnız kapanmış dakikalar sayılır), sn */
  lagSec?: number;
  /** son 1 sa / önceki 1 sa ağırlığı (Oracle öncelik kuralının girdisi) */
  lastHour?: number;
  prevHour?: number;
}

export interface ExceptionSample {
  traceId: string;
  spanId: string;
  time: number;          // unix ns
  message: string;       // per-sample exception message — varies within a group
  stacktrace: string;    // raw, may be empty
  spanName: string;      // operation that errored
  statusMsg: string;
  // v0.10.1048 — BU örneğin kendi span'inin çalışan sürümü (sunucuda
  // devops.RunningVersion; kod incelemesiyle aynı yardımcı). Yoksa/boşsa
  // bilinmiyor → frame linkleri bugünkü gibi dal ucunda.
  runningVersion?: string;
  // v0.10.1104 — yalnız Oracle (`ora:`) grubunda dolar: Oracle satırının trace
  // id'si spans'ta bulundu mu. false → link YOK ("Coremetry'de yok");
  // true / undefined (bilinmiyor; span grubu) → link.
  traceInCoremetry?: boolean;
  // v0.10.1369 — "tempo": CH'de yoktu ama Grafana Tempo'da bulundu; sunucu
  // traceInCoremetry=true yapar (/trace sayfası Tempo'dan açar) → link +
  // "Tempo" rozeti. Yok = CH'de (ya da bakılmadı).
  traceSource?: 'tempo';
}

// v0.10.2529 — GET /api/exception-groups/{fp}/samples-page (Go
// chstore.ExceptionSamplePage): grubun oluşumları en yeni önce, keyset imleci
// (nextBefore unix ns + nextBeforeId: span_id ya da Oracle row_id).
export interface ExceptionSamplePage {
  samples: ExceptionSample[];
  scanned: number;
  scanCapped: boolean;
  hasMore: boolean;
  nextBefore?: number;
  nextBeforeId?: string;
}

// One time-bucket of the "occurrences over time" histogram on the
// problem detail page — a real server-side, gap-filled COUNT (v0.8.309),
// not derived from sampled timestamps.
export interface OccurrencePoint {
  time: number;          // unix ns, bucket start
  count: number;
}

// ── Settings + notifications ─────────────────────────────────────────────────

// TeamAliases (v0.9.427) — LDAP↔telemetri takım adı eşleme tablosu:
// alias → kanonik ad ("dijitalsy" → "SY-Dijital Altyapı").
export interface TeamAliases { aliases: Record<string, string> }

// TeamContacts (v0.8.429) — problem-open → team e-mail routing config.
// Contacts maps a catalog team name (owner/SRE) to address(es);
// comma-separated values fan out to multiple recipients.
export interface TeamContacts {
  enabled: boolean;
  minSeverity?: 'info' | 'warning' | 'critical';
  contacts: Record<string, string>;
  /** v0.10.814 — ekip mailinin olay türü süzgeci (kanal matchRules.kinds ile aynı gramer); boş = hepsi. */
  kinds?: NotifyKind[];
}

export interface SMTPSettings {
  host: string;
  port: number;
  username: string;
  password: string;       // sentinel "********" on read; empty on submit = keep existing
  from: string;
  fromName: string;
  startTLS: boolean;
  skipVerify: boolean;
  configured?: boolean;   // server-side derived
}

export type ChannelType = 'email' | 'slack' | 'mattermost' | 'teams' | 'zoomchat' | 'webhook' | 'whatsapp';

// Per-channel dispatch verdict derived from notification_log
// (v0.9.1278) — powers the "Health" column on Settings → Channels.
// Identity is (channelKind, channelName): the log carries no channel
// id, so a RENAMED channel starts its history over.
export interface ChannelHealthRow {
  channelKind: string;
  channelName: string;
  lastAt: number;   // unix ns of the most recent send
  lastOk: boolean;
  lastError?: string;
  // Failures counted back from the newest send until the most recent
  // success. 0 while healthy; with no success in the window it is every
  // failure the window holds.
  consecFails: number;
  // True on EVERY row when the 5000-row cover-fetch hit its cap — the
  // counts are then a lower bound, not the whole 30-day truth.
  capped: boolean;
}

export interface NotificationChannel {
  id: string;
  name: string;
  type: ChannelType;
  // Routing predicates — empty / zero-value lists mean
  // "catch-all" (fire for every problem). Populated arrays
  // AND together; e.g. {services:["payments"],sreTeams:["platform"]}
  // = "fire only when the problem is on `payments` AND its
  // catalog SRE team is `platform`". Keeps the channel a
  // first-class routing target — different teams can each
  // wire their own Zoom Chat / email and only see their
  // services' alerts.
  matchRules?: {
    services?: string[];
    sreTeams?: string[];
    ownerTeams?: string[];
    clusters?: string[];
    quietHours?: string;    // "HH:MM-HH:MM"; window may cross midnight
    quietHoursTz?: string;  // IANA tz; empty = UTC
    // v0.9.828 — en düşük triyaj basamağı. Boş = hepsi. "P2" seçilen
    // kanal P1 ve P2 alır, P3 almaz (BU BASAMAK VE ÜSTÜ).
    //
    // minSeverity'den AYRI: ciddiyet "ne kadar kötü", öncelik "ne kadar
    // acil" diyor ve ikisi ayrışabiliyor — bir critical problem P2
    // olabilir, bir monitor DOWN ise tam kayıp olduğu için P1'dir.
    minPriority?: 'P1' | 'P2' | 'P3' | '';
    /** v0.10.747 — olay türü allow-list'i; boş/yok = hepsi. */
    kinds?: NotifyKind[];
  };
  // Type-specific union. Optional fields keep the existing email/slack/
  // webhook callers happy; new channels (mattermost shares slack's
  // shape; whatsapp adds Twilio creds) only fill the fields they need.
  config: {
    recipients?: string[];   // email + whatsapp 'to' list
    webhookUrl?: string;     // slack / mattermost / teams (legacy zoomchat for migration only)
    url?: string;            // generic webhook
    headers?: Record<string, string>; // webhook (v0.8.445) — özel başlıklar (write-only; geri echo edilmez)
    bodyTemplate?: string;   // webhook (v0.8.445) — opsiyonel Go template gövde
    verificationToken?: string; // legacy zoomchat (kept so old configs still serialise; new flow ignores)
    // Zoom Chat Server-to-Server OAuth fields.
    accountId?: string;      // zoomchat — Zoom account UUID
    clientId?: string;       // zoomchat — OAuth client id from the S2S app
    clientSecret?: string;   // zoomchat — OAuth client secret (write-only; never echoed back)
    channelId?: string;      // zoomchat — JID for the target chat channel
    toContact?: string;      // zoomchat — fallback DM contact email
    apiBaseUrl?: string;     // zoomchat — optional proxy host for api.zoom.us (chat messages)
    oauthBaseUrl?: string;   // zoomchat — optional proxy host for zoom.us (OAuth token)
    insecureSkipVerify?: boolean; // zoomchat — skip TLS cert verification (corp MITM proxies with private CA)
    accountSid?: string;     // whatsapp (Twilio)
    authToken?: string;      // whatsapp (Twilio)
    from?: string;           // whatsapp sender (with or without 'whatsapp:' prefix)
    to?: string[];           // whatsapp recipient list
  };
  enabled: boolean;
  minSeverity: 'info' | 'warning' | 'critical';
  createdAt: number;
}

// ── Time range ───────────────────────────────────────────────────────────────
//
// `preset` is one of the strings in PRESET_SECONDS (lib/utils.ts) — '1h',
// '24h', etc. — OR the literal 'custom' to indicate fromMs/toMs are set.

export interface TimeRange {
  preset: string;
  fromMs?: number;   // unix ms (only when preset === 'custom')
  toMs?: number;     // unix ms
}

// ── Aggregation ──────────────────────────────────────────────────────────────

// v0.10.1511 — /traces header column filter popover (GET /api/traces/column-values).
// Mirrors chstore.TraceColumnValue: one value of a list column with the number
// of traces carrying it inside the current window + filters. Never null
// (server returns []).
export interface TraceColumnValue {
  value: string;
  count: number;
  /** Counted over the newest 500 matching traces only (cap reached). */
  sampled?: boolean;
}

// Query of one popover read. Scope fields are the Aggregated tab's params
// (same names, same server parsing); col/key/q/limit pick the column.
export interface TraceColumnValuesParams {
  col: 'service' | 'operation' | 'attr';
  key?: string;
  q?: string;
  limit?: number;
  from: number;
  to: number;
  service?: string;
  search?: string;
  hasError?: boolean;
  minMs?: string;
  maxMs?: string;
  env?: string;
  cluster?: string;
  filters?: string;
  filterGroup?: string;
}

export interface AggregateRow {
  groupKey: string;
  groupExtra?: string;
  traceCount: number;
  // v0.6.39 — count of TraceCount trace_ids that still have raw
  // spans in the window. Lower than `traceCount` when some traces
  // have aged out of raw `spans` (30d TTL) but still live in
  // trace_summary_5m (90d). The aggregate row shows a chip to
  // make the disparity visible — clicking will drill to those
  // that ARE drillable, the rest only have aggregate stats.
  withRawAvailable: number;
  perMin: number; // traces per minute (Uptrace-style perMin(count()))
  errorCount: number;
  errorRate: number;
  avgMs: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  maxMs: number;
  lastSeen: number; // unix nanoseconds
}

// ── SLO ─────────────────────────────────────────────────────────────────────

export type SLIType = 'availability' | 'latency';

export interface SLO {
  id: string;
  name: string;
  service: string;
  sliType: SLIType;
  target: number;        // 0..1
  windowDays: number;
  thresholdMs: number;   // latency only
  operation: string;     // optional span-name filter
  createdAt: number;
}
export interface SLOStatus {
  total: number;
  good: number;
  bad: number;
  sli: number;
  budgetRemaining: number; // 0..1
  burnRate: number;        // > 1 means consuming faster than budget allows
  healthy: boolean;        // NoData'da false
  // v0.10.801 — pencerede olay yok (ne sağlıklı ne ihlal: gri "Olay yok") ve
  // SLI tanım ipucu (olay yok / hiç başarısız olmuyor / her olay başarısız).
  noData?: boolean;
  hint?: string;
  hintMsg?: StdMsg;
}
export interface SLORow extends SLO {
  status?: SLOStatus | null;
  /** Durum okunamadı (status yokluğu "olay yok" değil). */
  statusFailed?: boolean;
}

// ── Dashboards ───────────────────────────────────────────────────────────────

export type PanelType = 'metric' | 'spanmetric' | 'stat' | 'gauge' | 'markdown' | 'row' | 'heatmap' | 'promql' | 'topn';
export type PanelWidth = 1 | 2 | 3 | 4;  // 1=quarter … 4=full (12-col grid)
// v0.9.778 — panel body height. Three rungs rather than a free pixel number:
// a dashboard reads as a grid, and arbitrary heights turn it into a ragged
// wall. The pixel map lives in components/dashboard/panelChrome.ts (one
// constant, two families — a chart needs more room than a number tile).
export type PanelHeight = 's' | 'm' | 'l';

// Each panel type has a different config shape. Kept as a tagged union so
// the renderer can switch on `type` exhaustively.
// v0.10.314 (chart-layer Dilim 2.2) — dashboard çizgi panellerinin yatay
// eşik bantları (stat/gauge ile AYNI editör ve şekil). Çizim tek kapıdan:
// lib/chart/thresholdLines.ts (amber = warn, red = err çizgi; green taban).
export type PanelThresholdBand = { value: number; color: 'green' | 'amber' | 'red' };
export interface MetricPanelConfig {
  thresholds?: PanelThresholdBand[]; // v0.10.314 — yatay eşik çizgileri
  metricName: string;
  service?: string;
  agg?: string;            // avg | sum | p95 | p99 | …
  groupBy?: string;        // comma-sep keys
  // v0.9.121 (F4) — when set, the panel is driven by this raw PromQL query
  // (/api/metrics/promql) INSTEAD of the metricName/agg/groupBy builder; the
  // editor toggles Builder ↔ PromQL. Empty/absent = builder mode (unchanged).
  promql?: string;
  // Bucket seconds. Absent/0 = auto — width-aware since GRAN-C (v0.8.248):
  // resolved from the panel's pixel budget (panelStep.ts), floored by the
  // backend's min-step clamp (v0.8.243). Optional on purpose: dashboards
  // saved before v0.8.248 have no step field and decode straight to auto.
  step?: number;
  filters?: string;        // JSON FilterExpr[]
  // Madde 4 sweep — y-ekseni/tooltip birimi ("ms", "%", "rps", "bytes"…).
  // PanelRenderer MultiLineChart'a geçirir (eskiden yalnız promql panelinde
  // vardı); Metrics builder'ın "Add to dashboard"u metriğin katalog
  // birimiyle doldurur. Yokluğu = birimsiz (eski davranış).
  unit?: string;
  // v0.9.790 — çizim markı. SpanMetricPanelConfig.viz'in ikizi ve aynı
  // sözleşme: YOKLUĞU = 'line'. `?:` bilinçli — bugüne dek kaydedilmiş her
  // metric paneli viz alanı taşımıyor ve alansız config'in çizgi çizmesi
  // gerekiyor; alan zorunlu olsaydı eski dashboard'lar decode edilemezdi.
  //
  // v0.9.786'da viz yalnız spanmetric için taşınmıştı çünkü BURASI yoktu:
  // Explore'da bars/area seçip metric-kaynaklı bir sorguyu pinleyen operatör
  // çizgi paneli alıyordu. Alan hem builder hem PromQL modunda geçerli —
  // MetricPanel'in çizim dalı ikisinde de aynı (cfg.unit gibi).
  viz?: PanelVizType;
}
export interface SpanMetricPanelConfig {
  thresholds?: PanelThresholdBand[]; // v0.10.314 — yatay eşik çizgileri
  agg: string;             // count | error_rate | p95 | …
  field?: string;          // duration_ms (default) or attribute
  groupBy?: string;
  dsl?: string;            // multi-line DSL (AND-joined)
  filters?: string;        // JSON FilterExpr[]
  step?: number;           // bucket seconds; absent/0 = width-aware auto (see MetricPanelConfig.step)
  // Madde 4 sweep — y-ekseni/tooltip birimi (MetricPanelConfig.unit ikizi).
  unit?: string;
  // Visualization shape. Grafana-style: 'line' is the default,
  // 'bar' / 'stacked-bar' for discrete buckets (good for counts
  // per period), 'area' / 'stacked-area' for cumulative-style
  // breakdown (e.g. % of time spent per category). Stacked
  // variants only meaningful with a group-by.
  viz?: PanelVizType;
}
export type PanelVizType = 'line' | 'bar' | 'stacked-bar' | 'area' | 'stacked-area';
export interface StatPanelConfig {
  source: 'metric' | 'spanmetric';
  metric?: MetricPanelConfig;
  span?: SpanMetricPanelConfig;
  unit?: string;            // ms | % | rps | (free text)
  decimals?: number;
  // v0.5.486 — Grafana-style threshold colouring.
  //
  //   thresholds = [
  //     { value: 0,   color: 'green' },
  //     { value: 80,  color: 'amber' },
  //     { value: 95,  color: 'red'   },
  //   ]
  //
  // current value 92 → amber band (the highest threshold ≤ value
  // wins). When `colorMode` is 'value', the big number text picks
  // up the threshold colour; 'background' tints the whole panel
  // body; 'none' keeps the legacy delta-direction colour only.
  thresholds?: { value: number; color: 'green' | 'amber' | 'red' }[];
  colorMode?: 'none' | 'value' | 'background';
}
// v0.6.19 — Gauge panel. Grafana-parity semicircle dial with
// threshold zones painted along the arc. Best for "% of SLO
// budget consumed", "CPU utilisation", "queue depth vs cap" —
// any bounded number where the operator wants the at-a-glance
// "where am I in the safe / warning / breached bands".
//
// Same data-fetch as StatPanel (source = 'metric' | 'spanmetric'
// + the matching config); the only differences are: min/max
// bounds for the arc, an optional threshold list that paints
// coloured zones along the arc, and the visualisation itself.
export interface GaugePanelConfig {
  source: 'metric' | 'spanmetric';
  metric?: MetricPanelConfig;
  span?: SpanMetricPanelConfig;
  unit?: string;
  decimals?: number;
  min?: number;             // arc start value (default 0)
  max?: number;             // arc end value (default 100)
  // Same shape as StatPanelConfig.thresholds (v0.5.486); the
  // gauge paints each band as an arc segment so the operator
  // sees the green/amber/red zones directly.
  thresholds?: { value: number; color: 'green' | 'amber' | 'red' }[];
}

// v0.9.109 (C2) — Heatmap panel. Renders an explicit/exponential-
// histogram METRIC's latency distribution as a time×bucket density grid
// (reuses LatencyHeatmap viz + the /api/metrics/histogram machine that F3
// works on — the first dashboard surface for the metric histogram path).
// Global distribution (no agg/groupBy — a heatmap blends the whole
// distribution, PromQL histogram-heatmap default). Bucket bounds come
// from the metric's own explicit bounds; the y-axis is the metric unit.
export interface HeatmapPanelConfig {
  metricName: string;      // histogram-instrument metric (e.g. http.server.duration)
  service?: string;
  unit?: string;           // bounds unit for the y-axis label ('ms' default; 's' → ×1000)
  step?: number;           // bucket seconds; absent/0 = width-aware auto (see MetricPanelConfig.step)
  filters?: string;        // JSON FilterExpr[]
}

// v0.9.117 (F4) — PromQL panel. A dashboard chart driven by a raw PromQL
// query against the OTel metric store (/api/metrics/promql, Phases 1-3) —
// Grafana-style. Renders line/area like the metric panel. Dashboard variables
// (${service}) expand into the query at render time.
export interface PromqlPanelConfig {
  thresholds?: PanelThresholdBand[]; // v0.10.314 — yatay eşik çizgileri
  query: string;
  unit?: string;           // y-axis unit override (ms | % | rps | free text)
  step?: number;           // bucket seconds; absent/0 = width-aware auto
  // v0.10.2017 (Faz 3 dilim 3.7 kalanı) — 'table' / 'toplist' YENİ PANEL TİPİ
  // DEĞİL, bu panelin görünümü (audit §5.4). Yokluğu = çizgi (eski panel aynen).
  viz?: PanelVizType | 'table' | 'toplist';
  /** table / toplist: sunucu top-N satır sayısı (toplist 5/10/20/50, tablo tavanı 50). */
  limit?: number;
  /** table / toplist: sıralama ölçütü (sunucu top-N rank). Yok = son değer. */
  rank?: 'last' | 'avg' | 'max';
  /**
   * v0.10.1443 — kaynak pini: sohbetten gelen VM-only MetricsQL
   * (histogram_quantiles …) CH yolunda kırılır, bu yüzden panel kaynağını
   * taşır. Yok = kurulum varsayılanı (eski paneller bayt-aynı).
   */
  source?: 'vm' | 'ch';
}

// v0.9.781 — Top-N bar panel. The "which N are worst right now" surface every
// APM has (Datadog's Top List, Grafana's Bar gauge): one horizontal bar per
// group, ranked by the aggregation over the WHOLE window — not a time series.
//
// Same data source as the spanmetric panel (/api/spans/metric), but asked a
// different way: the panel requests a bucket size that collapses the window
// into ONE bucket (components/dashboard/topN.ts `topNStep`), so each series
// carries exactly one point and that point is the exact window aggregate. Any
// other framing ranks partial buckets, which is a silent lie on p99 /
// error_rate; the rationale + the live-ClickHouse evidence live in topN.ts.
//
// `limit` is capped at the server's own 50-series trim; `linkTo` is opt-in and
// deliberately offers only pivots that can be built EXACTLY from the row's
// group-key tuple.
export interface TopNPanelConfig {
  agg: string;             // count | error_rate | p95 | … (SpanMetricPanelConfig twin)
  field?: string;          // duration_ms (default) or attribute
  groupBy: string;         // comma-sep keys; the bars ARE these groups
  dsl?: string;            // multi-line DSL (AND-joined)
  filters?: string;        // JSON FilterExpr[]
  unit?: string;           // value formatting ('ms' | '%' | 'rps' | free text)
  limit?: number;          // rows to render; clamped to ≤50 (server trim)
  // Row click target. 'service' expects the FIRST group-by key to be a
  // service name; 'traces' rebuilds the row's exact population as span
  // filters. 'none' (default) leaves the row unclickable rather than
  // guessing a destination.
  linkTo?: 'none' | 'service' | 'traces';
}

export interface MarkdownPanelConfig {
  text: string;
}
// Row panels are pure layout markers — they start a new (collapsible)
// row group. Title comes from Panel.title; no extra config needed.
export interface RowPanelConfig {
  collapsed?: boolean;
}

export interface Panel {
  id: string;
  type: PanelType;
  title: string;
  // v0.9.773 — optional operator note ("what does this panel actually
  // measure / when should I care"). Rendered as a hoverable ⓘ next to the
  // title, never as body text — a dashboard is scanned, not read. Optional
  // on purpose: every panel saved before v0.9.773 has no field and decodes
  // unchanged. The backend stores panels as opaque JSON
  // (chstore/dashboard.go), so this round-trips with no migration.
  description?: string;
  width: PanelWidth;
  // v0.10.1999 (Dashboards Faz 3 dilim 3.5; operatör S8) — 12 kolon akış
  // ızgarasında genişlik (2..12). Yoksa `width × 3`: eski panolar piksel
  // yakın aynı dizilir, göç yok (panel dizisi opak JSON). Okuyucu tek:
  // components/coremetry/dashboard/grid.ts panelSpan.
  span?: number;
  // v0.9.778 — optional body height (s / m / l). Deliberately NOT in the
  // per-type config: StatPanel's fetch effect keys on JSON.stringify(cfg), so
  // a height stored there would re-run the ClickHouse query on every resize.
  // Absent → 'm', which is the pre-v0.9.778 hard-coded 220 / 280 — every
  // dashboard saved before this release decodes byte-identical.
  height?: PanelHeight;
  // v0.6.20 — optional per-panel time-range override
  // (Grafana-parity). When set, this panel's data fetch ignores
  // the dashboard-level Topbar range and uses this preset
  // instead. Useful for "60-day baseline" tiles sitting next to
  // a "last 15min" incident chart on the same dashboard.
  // undefined / missing → fall back to the dashboard's range.
  rangeOverride?: TimeRange;
  config: MetricPanelConfig | SpanMetricPanelConfig | StatPanelConfig | GaugePanelConfig | MarkdownPanelConfig | RowPanelConfig | HeatmapPanelConfig | PromqlPanelConfig | TopNPanelConfig;
}

// DashboardVariable — Grafana-style variable. Referenced as ${name} in
// any panel's DSL / service / groupBy / metricName field. Substituted at
// render time with the picker's current value.
//
// Types:
//   - service  populated from /api/service-names; UI is a service picker.
//   - custom   options array; UI is a dropdown of those values.
export interface DashboardVariable {
  name: string;          // e.g. "service" — used as ${service} in panels
  label?: string;        // display label (default: name)
  // v0.9.759 — 'database': /api/databases kataloğundan (system/instance/
  // dbName) ad seçici; DB sayısı küçük küme (≤~10) → düz select ev kuralı.
  // v0.10.2001 (Faz 3 dilim 3.8) — 'label': metrik etiketinin değeri, sunucu
  // aramalı (/api/metrics/discover/label-values). 'database' de sunucu
  // aramasına geçti (eager katalog kalktı).
  type: 'service' | 'database' | 'custom' | 'label';
  options?: string[];    // custom-type only
  defaultValue?: string; // empty → "all" / no override
  /** label tipi: etiket adı (ör. deployment_environment). */
  labelName?: string;
  /** label tipi: değer önerilerini daraltan metrik adı (boş = tüm metrikler). */
  metric?: string;
  /** Çoklu seçim (label): MetricsQL'de =~"a|b"; diğer alanlarda ilk değer. */
  multi?: boolean;
}

export interface DashboardSummary {
  id: string;
  name: string;
  description: string;
  // v0.9.780 — panoya ait, PAYLAŞILAN serbest-metin etiketler. Liste
  // yanıtında da geliyor (panels/variables'ın aksine: etiketler küçük
  // ve /dashboards tablosu onları çiziyor). Eski kayıtlarda yok → `?`.
  tags?: string[];
  /** v0.10.1996 — yalnız liste yanıtında (JSONLength(panels)); tek pano GET'inde yok. */
  panelCount?: number;
  createdAt: number;
  updatedAt: number;
}
// v0.10.1996 (Dashboards Faz 3 dilim 3.2) — GET /api/dashboards/editors
// (internal/chstore/dashboard_editors.go DashboardEditor): audit_log'dan
// türetilen son düzenleyen.
export interface DashboardEditor { dashboardId: string; actor: string; at: number /* unix ns */ }
// GET /api/dashboards/recent (internal/api/dashboard_list_meta.go) — kişisel
// son görüntülenen panolar, en yeni önce; `at` unix ms.
export interface DashboardRecentEntry { id: string; at: number }
export interface DashboardRecentResponse { entries: DashboardRecentEntry[]; enabled: boolean }
// v0.10.1997 (Faz 3 dilim 3.3) — GET /api/dashboards/templates
// (internal/api/dashboard_templates.go dashTemplateSummary). `missing` =
// ön kontrolde bulunamayan metrikler; `checked:false` = denetlenemedi.
export interface DashboardTemplate {
  id: string; name: string; description: string; tags: string[];
  panelCount: number; required: string[]; missing: string[]; checked: boolean;
}
export interface DashboardTemplatesResponse { templates: DashboardTemplate[]; backend: string }
export interface Dashboard extends DashboardSummary {
  // Optional because list responses skip the heavy fields; only
  // the single-dashboard endpoint guarantees them. Renderer
  // normalises via normalizePanels().
  panels?: Panel[];
  variables?: DashboardVariable[];
}
// v0.10.1443 — POST /api/dashboards/{id}/panels + /api/dashboards/from-chat
// (internal/api/dashboard_panels_routes.go dashPanelsReq / dashPanelsResult).
export interface DashboardPanelsRequest {
  panels: Panel[];
  /** yalnız from-chat: yeni panonun adı (çakışırsa sunucu "ad (2)" yapar). */
  dashboard?: { name: string };
  /** sohbet kökeni: verilirse (boş nesne de) sunucu PromQL'i sohbet izin listesiyle doğrular;
   *  audit satırına girer (panolar paylaşılan; kim hangi konuşmadan ekledi). Explore göndermez. */
  origin?: { conversation?: string; exchangeId?: string };
}
export interface DashboardPanelSkip { title: string; reason: 'duplicate' | 'invalid' | 'cap' | 'size' | string; detail?: string; detailMsg?: StdMsg }
export interface DashboardPanelsResult { id: string; name: string; added: number; skipped: DashboardPanelSkip[]; href: string }

// ── Profiling ────────────────────────────────────────────────────────────────

export interface ProfileRow {
  profileId: string;
  serviceName: string;
  hostName: string;
  profileType: string;     // "cpu" | "heap" | ...
  startTime: number;       // unix nanoseconds
  durationMs: number;
  sampleCount: number;
}

export interface FlameNode {
  name: string;
  file?: string;
  line?: number;
  value: number;
  self?: number;
  children?: FlameNode[];
}

// Mirrors profileconv.FrameKind on the backend. Used both for
// per-row badges in the hotspot tables and for the top-level
// breakdown bar (CPU vs Lock vs IO vs Sleep vs GC). Stays in
// sync with frontend/src/lib/flameHotspots.ts:classifyFrame
// and internal/profileconv/profileconv.go:ClassifyFrame.
export type ProfileFrameKind = 'cpu' | 'lock' | 'io' | 'sleep' | 'gc';

export interface ProfileCategoryBreakdown {
  cpu: number;
  lock: number;
  io: number;
  sleep: number;
  gc: number;
}

export type ProfileUnit = 'count' | 'nanoseconds' | 'bytes';

export interface ProfileDetail {
  meta: ProfileRow;
  flame: FlameNode;
  unit?: ProfileUnit;
  // Added v0.5.333 — leaf-time split by FrameKind, mirroring
  // Dynatrace's Suspension panel. Optional for forwards-compat
  // (the field is missing on responses from older backends).
  breakdown?: ProfileCategoryBreakdown;
}

// Service-level hotspot aggregation — N profiles in a window
// merged into one virtual flame tree, then rolled up by method.
// The shape mirrors the per-profile hotspots the frontend
// computes locally (flameHotspots.ts) so the same row component
// renders both.
export interface ProfileHotspotRow {
  name: string;
  file?: string;
  line?: number;
  self: number;
  total: number;
  paths: number;
  kind: ProfileFrameKind;
}

export interface ProfileHotspotSlot extends ProfileCategoryBreakdown {
  start: number; // unix ns
  profiles: number;
}

export interface ProfileHotspotsResponse {
  service: string;
  profileType: string;
  unit: ProfileUnit | '';
  /** Penceredeki bütün profiller; `profilesUsed` eşit yayılmış örneklem. */
  profilesTotal: number;
  timeline: ProfileHotspotSlot[];
  /** Birleşik çağrı ağacı; binde birden küçük dallar atılmış. */
  flame: FlameNode;
  profilesUsed: number;
  profilesFailed: number;
  totalSamples: number;
  earliest: number; // unix ns; 0 when no profiles
  latest: number;
  hotspots: ProfileHotspotRow[];
  breakdown: ProfileCategoryBreakdown;
}

// Span-window-scoped hotspots — what the trace-detail panel
// asks for when an operator selects a span. Same row shape,
// smaller cap (top 10) since it lives in the side panel.
export interface SpanHotspotsResponse {
  /** Örneklerin kapsamı: span'in kendisi, isteğin tamamı ya da zaman penceresi. */
  match: 'span' | 'trace' | 'window';
  profilesUsed: number;
  profilesFailed: number;
  totalSamples: number;
  hotspots: ProfileHotspotRow[];
  breakdown: ProfileCategoryBreakdown;
}
export type SortOrder = 'asc' | 'desc';

// EndpointRow — per (service, http.route|url.path) RED rollup
// surfaced on /endpoints. Mirrors the backend chstore.EndpointRow
// shape. Path falls back through the four OTel HTTP attribute
// candidates server-side; the row carries the resolved value so
// the UI doesn't repeat the priority logic.
export interface EndpointRow {
  service: string;
  path: string;
  method?: string;
  /** 2026-12-18 (Endpoints tur 2, EP-9) — rotanın penceredeki method KÜMESİ
   *  (en çok 8; `method` önde). Span satırı tüm methodları toplar. */
  methods?: string[];
  /** v0.10.1429 — metrik kipi gRPC satırı: path = rpc_method, method = rpc_service;
   *  sınıf sütunları ok→2xx, istemci→4xx, sunucu→5xx. Detay linki ?family=grpc taşır. */
  family?: 'grpc';
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p99Ms: number;
  // v0.8.356 — MV-backed columns (spanmetrics_1m): true window
  // quantiles + req/min throughput. Optional so a mid-rolling-
  // deploy page against an older backend renders "—" instead of
  // crashing on undefined.toFixed.
  p50Ms?: number;
  // v0.9.305 — the percentile between "typical" and "tail". The MV
  // already produced it; the raw path's quantile family was widened
  // to expose it. Optional for the same rolling-deploy reason.
  p90Ms?: number;
  p95Ms?: number;
  reqPerMin?: number;
  // v0.9.310 (brief N3) — the slowest / worst-error trace for this
  // (service, route, window), resolved from the MV's argMax exemplar
  // states. ABSENT means "no exemplar in this window", not "none
  // exists": the states are forward-only and the error one is empty
  // for a healthy window. Render no link rather than a placeholder.
  slowTraceId?: string;
  errorTraceId?: string;
  // v0.5.371 — 30-bucket call-rate sparkline across the
  // requested window. Same shape as OperationSummary.sparkline
  // and the spanmetrics sparkline — the operator learns the
  // mental model once and reads it across surfaces.
  sparkline?: number[];
  // v0.5.387 — companion sparklines aligned to the same 30
  // buckets as `sparkline`. Drives the per-row "✱" drill-in
  // modal that shows all three RED dimensions side-by-side
  // without a second round-trip. Each is 0-padded for buckets
  // that had no spans.
  errorsSparkline?: number[];
  p99Sparkline?: number[];
  /** Dizilerin ızgarası: i. dilim sparkFromSec + i × sparkStepSec'te başlar (yoksa pencere eşit bölünür). */
  sparkFromSec?: number;
  sparkStepSec?: number;
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
  // v0.10.1199 — Endpoint detayı gecikme seçicisi (aynı kovalar).
  avgSparkline?: number[];
  p50Sparkline?: number[];
  p95Sparkline?: number[];
  // v0.5.403 — HTTP status class counts. Drives the "Status"
  // column on /endpoints so the operator reads 2xx/4xx/5xx
  // distribution without drilling into traces. Zero values
  // when http.status_code attr is missing (non-HTTP endpoints).
  http2xx?: number;
  http3xx?: number;
  http4xx?: number;
  http5xx?: number;
  // v0.5.404 — prior-window comparison values, populated when
  // the caller asked for trend deltas (compare=prior). Frontend
  // derives the % change + colour-coded arrow. Zero when the
  // (service, path) didn't exist in the prior window — UI
  // renders "NEW" instead of dividing by zero.
  priorCalls?: number;
  priorErrors?: number;
  priorAvgMs?: number;
  priorP99Ms?: number;
}

// EndpointsListResponse — v0.9.812. /api/endpoints artık çıplak dizi
// değil zarf döndürüyor: "kötüleşenler önce" (sort=p99Delta) sıralaması
// SUNUCUDA, çağrıya göre ilk `pool` aday üzerinde yapılır ve bu gerçeğin
// UI'ya taşınacak bir yeri yoktu — sayfa onu sabit "~1000" metniyle
// TAHMİN ediyordu, havuz limit'e göre değiştiği anda da yalan oluyordu.
export interface EndpointsListResponse {
  /** Okunamayan bölümler: okunamayan sütun adı. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  rows: EndpointRow[] | null;
  /** Sıralama evreninin boyutu (en çok çağrılan ilk N). Yalnız p99Delta. */
  pool?: number;
  /**
   * Havuz tasarım niyetinden (limit×5) kısıldı VE gerçekten doldu:
   * evrenin dışında kalan endpoint'ler var, liste eksik olabilir.
   * Havuza her şey sığdıysa gelmez — false alarm basmak, bu zarfın
   * kaldırmak için var olduğu sessiz yanlışın aynısı olurdu.
   */
  poolCapped?: boolean;
  /** 2026-12-18 (EP-11) — listelenen servislerden açık Problem'i olanların
   *  SERVİS düzeyi işareti (Services listesiyle aynı kaynak ve ton). */
  serviceProblems?: Record<string, EndpointServiceProblems>;
}

/** 2026-12-18 (EP-11) — servisin açık Problem özeti (rota düzeyi değil). */
export interface EndpointServiceProblems {
  openProblems: number;
  worstPriority?: 'P1' | 'P2' | 'P3';
  /** 'red' | 'yellow' — Services `health` ile aynı kural. */
  health: string;
}

// EndpointWhereTheTimeGoes — v0.9.311 (brief N4). Where one route's
// latency actually goes, plus who calls it.
//
// SAMPLED, not measured: no MV carries route→downstream, so the
// backend walks the route's SLOWEST traces in the window and splits
// their time. sampledFrom is the trace count behind every number here
// and the UI is required to show it — a share derived from 200 traces
// must never read as a window-wide measurement.
export interface EndpointEdge {
  name: string;
  /** service | db | messaging | external (v0.10.1196, S3/HTTP hedefi) | self — drives the icon. */
  kind: string;
  calls: number;
  avgMs: number;
  p99Ms: number;
  errors: number;
  /** Total ms this edge accounts for across the sample. */
  shareMs: number;
}

export interface EndpointDownstream {
  /** Direct children of the route's span — these sum to totalMs. */
  downstream: EndpointEdge[];
  callers: EndpointEdge[];
  /**
   * Database / broker time at ANY depth, deliberately OUTSIDE the
   * share arithmetic: a grandchild's time is already inside its
   * parent's, so listing it as a sibling would double-count the same
   * milliseconds. Rendered as a nested breakdown, labelled as one.
   */
  backends: EndpointEdge[];
  sampledFrom: number;
  /** The sampled entry spans' total duration — the share denominator. */
  totalMs: number;
}

// OperationCardPayload — v0.10.1491 (operasyon kartı R3, trace yarısı).
// Go: internal/api/operation_card.go operationCardPayload +
// internal/chstore/operation_calltree.go OpCallTree / OpCallNode /
// OpCallEdge / OpBizCode / OpWindowEdge. ÖRNEKLEM: son ≤200 trace;
// yüzdelikler örneklem üzerinden (UI "örneklem · N trace" der). Değer yok:
// db_statement / http.url hiç okunmaz.
export interface OpCallNode {
  service: string;
  op: string;
  kind: string;
  calls: number;
  errors: number;
  errPct: number;
  p50Ms: number;
  p95Ms: number;
  maxMs: number;
}
export interface OpCallEdge {
  depth: number;
  /** Üst satırın key'i; derinlik 1'de 'entry'. */
  parentKey: string;
  key: string;
  /** service | db | messaging | external */
  kind: string;
  /** http | grpc | db | kafka | messaging | '' */
  protocol: string;
  /** servis adı | db:<sys> | queue:<sys>[:<dest>] | ext:<host> */
  target: string;
  op: string;
  calls: number;
  errors: number;
  errPct: number;
  p50Ms: number;
  p95Ms: number;
  maxMs: number;
  /** ≤3: en yavaş, bir hatalı, medyan. */
  sampleTraceIds: string[];
}
export interface OpBizCode {
  kind: 'function_code' | 'channel_code' | string;
  code: string;
  count: number;
}
export interface OpWindowEdge {
  childService: string;
  childOp: string;
  calls: number;
}
export interface OpCallTree {
  entry: OpCallNode;
  operationCode: string;
  version: string;
  /** Ağaç sırası (üst, sonra çocukları çağrıya göre). */
  children: OpCallEdge[];
  others: number;
  codes: OpBizCode[];
  sampledTraces: number;
  sampled: boolean;
  sampleOrder: 'slow' | 'random' | string;
  truncated: boolean;
  windowEdges: OpWindowEdge[];
}
export interface OperationCardPayload {
  service: string;
  path: string;
  sig: boolean;
  entry: 'http' | 'rpc';
  fromNs: number;
  toNs: number;
  windowClamped?: boolean;
  /** null = ağaç okunamadı (treeError). */
  tree: OpCallTree | null;
  treeError?: string;
  treeErrorMsg?: StdMsg;
  windowEdgesNote?: string;
  windowEdgesNoteMsg?: StdMsg;
  /** Kod yarısı (v0.10.1506, R4) — yalnız `code=1` isteğinde dolu, aksi hâlde null. */
  code: OperationCardCode | null;
}

// OperationCardCode — v0.10.1506 (operasyon kartı R4, kod yarısı).
// Go: internal/api/operation_card_code.go operationCardCodeDTO +
// internal/devops/operation_card*.go OperationCardEntry / DTOField /
// CallSite. Kod GÖVDESİ YOK (karar 8): yalnız konum (dosya:satır, DevOps
// linki), imza, DTO alan adı + tipi, çağrı yerinin alıcı.metot'u ve koddaki
// literal rota / topic.
export interface OperationCardEntry {
  path: string;
  fromLine: number;
  toLine: number;
  /** Tek satırlık imza (gövde değil). */
  signature: string;
  url?: string;
  /** operation (op kodu anotasyonu) | route (HTTP mapping) | rpc (gRPC ImplBase). */
  found: 'operation' | 'route' | 'rpc' | string;
}
export interface DTOField {
  owner: string;
  name: string;
  type: string;
  /** Tipi bir uygulama tipi: alanları ayrıca (owner = o tip) listelenir. */
  nested?: boolean;
}
export interface CallSite {
  path: string;
  line: number;
  kind: 'http' | 'grpc' | 'db' | 'messaging' | string;
  /** alıcı.metot — "paymentsClient.authorize". */
  callee: string;
  /** Koddaki LİTERAL rota / topic (yoksa yok). */
  target?: string;
  /** @FeignClient(name) — servis adı ipucu. */
  service?: string;
  /** tree.children indeksi; -1 = trace'te eşleşen çağrı yok. */
  matchedChild: number;
  url?: string;
}
export interface OperationCardCode {
  /** devops CodeOutcome (ok | partial | tree-miss | repo-unresolved | catalog-error |
   *  unconfigured | deadline | …) ya da 'search-off' (Code Search kapalı). */
  outcome: string;
  reason?: string;
  reasonMsg?: StdMsg;
  repo?: string;
  branch?: string;
  source?: string;
  browseUrl?: string;
  version?: string;
  commit?: string;
  entry: OperationCardEntry | null;
  request: DTOField[];
  response: DTOField[];
  callSites: CallSite[];
  stats: { fetched: number; searches: number };
  /** v0.10.1509 — "Bu metodu kim kullanıyor?"; giriş bulunamadıysa null. */
  usages?: MethodUsages | null;
}

// MethodUsages — v0.10.1509 (Go: internal/devops/method_usages.go). Code
// Search `ref:<metot>` koleksiyon geneli; YALNIZ konum, AD bazlı ("olası").
export interface MethodUsage {
  repo: string;
  path: string;
  line?: number;
  url?: string;
  /** Depo trace'te bu operasyonu çağıran bir servisin. */
  caller?: boolean;
  /** Giriş servisinin kendi deposu. */
  sameRepo?: boolean;
}
export interface MethodUsages {
  method: string;
  /** ok | no_hits | skipped | search-off | error */
  outcome: string;
  reason?: string;
  reasonMsg?: StdMsg;
  hits: MethodUsage[];
  /** Eleme sonrası toplam (hits ≤10 kesilmiş olabilir). */
  total: number;
}

// EndpointCallers — v0.9.839. "Who calls this endpoint", the panel the
// operator asked for on the /endpoint page in the /databases caller
// table's exact shape (service · calls · error % · p95 · impact).
//
// SAMPLED BY CONSTRUCTION, like EndpointDownstream: no MV carries the
// pair (route, caller) — service_callers_5m keys on the receiving
// SERVICE and topology_op_edges_5m keys on the span NAME, which is not
// this page's identity. The backend reads a bounded, unbiased sample of
// the route's entry spans and resolves their parents.
export interface EndpointCaller {
  service: string;
  calls: number;
  errors: number;
  errorRate: number;
  /** p95 of THIS route's duration when called by this service. */
  p95Ms: number;
  shareMs: number;
  sharePct: number;
}

export interface EndpointCallersResponse {
  callers: EndpointCaller[] | null;
  /** Entry spans behind every number above. */
  sampledSpans: number;
  /**
   * true = the window held MORE entry spans than were read, so these
   * are estimates. false = the sample IS the window, and the UI must
   * not label a complete answer "sampled".
   */
  sampled: boolean;
  /** Sampled entry spans with no parent at all — entered from outside. */
  directEntries: number;
  /**
   * Sampled entry spans whose parent id resolved to nothing. "We could
   * not see the caller" — deliberately NOT folded into directEntries,
   * which is a different and much stronger claim.
   */
  unresolved: number;
  /** The sample's total entry duration — the share denominator. */
  totalMs: number;
}

// EndpointDetail — v0.8.360 (Stage-2 slice E2). One payload for the
// /endpoints detail drawer, mirroring internal/api/endpoints_detail.go's
// endpointDetailPayload. Sections are NULL-TOLERANT by contract: a
// failed backend section arrives as null and the drawer renders the
// rest — never gate the whole drawer on one section.
export interface EndpointDetail {
  /** Okunamayan bölümler: okunamayan kart adı. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  service: string;
  path: string;
  fromNs: number;
  toNs: number;
  // 1-D latency distribution over the heatmap's log-scale duration
  // bins (bin = upper bound in ms). samplingRate < 1 ⇒ counts are
  // extrapolated from a trace-ID sample (>1h windows).
  histogram: {
    bins: number[];
    counts: number[];
    samplingRate?: number;
  } | null;
  // Per-status-CODE counts + the class rollup the table pills use.
  statusBreakdown: {
    http2xx: number;
    http3xx: number;
    http4xx: number;
    http5xx: number;
    codes: Record<string, number>;
  } | null;
  topExceptions: EndpointExceptionRow[] | null;
  failingTraces: EndpointFailingTrace[] | null;
  exemplars: { slowTraceId?: string; errorTraceId?: string } | null;
  /** 2026-12-18 (EP-3) — bölümlerin okunduğu method kapsamı (yoksa tüm methodlar). */
  method?: string;
  /** EP-3 — örnek trace bağlantıları spanmetrics_1m'den: method boyutu yok, rota geneli. */
  exemplarsAllMethods?: boolean;
  /** EP-11 — servisin açık Problem'leri (servis düzeyi). */
  serviceProblems?: EndpointServiceProblems;
}

// One exception type observed on the endpoint's spans; fingerprint is
// the inbox group id for the /problems?exception= deep link.
export interface EndpointExceptionRow {
  type: string;
  message: string;
  fingerprint: string;
  count: number;
  lastSeenNs: number;
}

// One failing trace on the endpoint (direct /trace?id= pivot).
// durationMs is the worst ENDPOINT-span duration inside the trace.
export interface EndpointFailingTrace {
  traceId: string;
  durationMs: number;
  spanName: string;
  statusMsg?: string;
  httpStatus?: number;
  errorSpans: number;
  timeNs: number;
}

// EndpointSplitResponse — v0.8.360. Top-10 values of one whitelisted
// attribute with RED each (the drawer's split-by section).
export interface EndpointSplitResponse {
  by: string;
  values: EndpointSplitValue[];
}

export interface EndpointSplitValue {
  value: string;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  // v0.10.785 eklendi; v0.10.786 isteğe bağlı: yanıt 30 sn cache'li (SWR
  // 90 sn), deploy sonrası eski gövdelerde alan yok — okuyan "—" basar.
  p50Ms?: number;
  p99Ms: number;
}


// One node in the multi-trace path-aggregated structure tree
// returned by GET /api/services/{name}/structure. Each node
// represents a unique `(parent_path → service → operation)` triple
// observed across the sampled traces; siblings repeating the exact
// same triple collapse into a single row carrying count + avg/max
// duration + error count.
// SQL playground response shape.
export interface SQLResult {
  columns: string[];
  rows: unknown[][];
  rowCount: number;
  tookMs: number;
  error?: string;
}

export interface SchemaTable {
  table: string;
  engine: string;
  columns: { name: string; type: string }[];
}

// One curated runtime / process timeseries for the infra
// correlation panel on /service?name=…. Slot is the canonical
// SRE bucket ("cpu" | "memory" | "rps" | "runtime"); source is
// the raw OTel metric the server actually selected (e.g.
// jvm.cpu.recent_utilization for Java, process.runtime.cpu.
// utilization for Go).
export interface InfraMetricSeries {
  metric: string; // canonical slot
  source: string; // raw OTel metric name
  unit: string;
  points: { t: number; v: number }[];
}

// ServiceInstance — one pod/host emitting metrics for a service, the
// per-pod row in the Overview "Instances" card. cpuPct is 0-100; memPct is
// 0-100 only when the runtime reports a memory limit (JVM), else 0 (the UI
// gauges memory relative to the busiest pod).
export interface ServiceInstance {
  id: string;        // host_name (pod identity)
  zone: string;      // availability zone, '' if absent
  cpuPct: number;    // 0-100
  memBytes: number;  // latest RSS / used bytes
  memPct: number;    // 0-100, or 0 when no limit reported
  up: boolean;       // saw a sample within the freshness window
  lastSeen: number;  // unix ns
}

// AnomalySilence mutes a single anomaly fingerprint until UntilAt.
// Driven by the Snooze buttons on /anomalies; queryable via the
// page header "X muted" indicator.
export interface AnomalySilence {
  id: string;
  fingerprint: string;
  /** v0.10.162 — servis sayfası her türü susturabilir; sunucu string alır. */
  kind: AnomalyEvent['kind'] | string;
  pattern: string;
  service: string;
  createdBy: string;
  createdAt: number;
  untilAt: number;
  reason: string;
  active: boolean;
}

// v0.10.1731 — GET /api/users/{id} (internal/api/user_detail.go). `user` Go
// chstore.User'ın JSON'u; UserRow ile yapısal olarak uyumlu (satır editörleri
// ikisini de alır). Şifre özeti ve foto baytları hiç gelmez.
export interface UserDetailUser {
  id: string;
  email: string;
  role: string;
  disabled: boolean;
  blocked?: boolean;
  authProvider: string;      // local | ldap | oidc | trusted
  team: string;
  customRole?: string;
  createdAt: number;         // unix ns
  hasPhoto: boolean;
  fullName?: string;
  org?: string;
  lastLoginAt: number;       // unix ns, 0 = hiç
  ldapUsername?: string;
  // Admin bu LDAP hesabının rolünü elle verdi; giriş AD eşlemesiyle ezmez.
  roleLocked?: boolean;
  // v0.10.1732 — LDAP dizin öznitelikleri (Go ldap.DirectoryInfo); yerel/OIDC
  // hesapta ya da hiç okunmadıysa yok.
  directory?: UserDirectory;
}
// v0.10.1732 — users.directory JSON'u. Boş alan gelmez (omitempty).
export interface UserDirectory {
  title?: string;
  department?: string;
  division?: string;
  employeeId?: string;
  mobile?: string;
  office?: string;
  managerDn?: string;
  managerName?: string;
  level?: string;
  syncedAt?: number;   // v0.10.1741 — dizinden son okuma (unix ns)
}
export interface UserLdapGroup {
  cn: string;
  dn: string;
}
// v0.10.1734 — GET /api/users/{id}/access (Yetkiler + Bildirimler sekmeleri).
export interface UserPermissions {
  role: string;
  customRole?: string;
  // all = tüm izinler (admin/editor) · viewer = tüm sayfalar salt-okunur ·
  // pages = yalnız `pages` (özel rol) · missing = özel rol katalogda yok.
  scope: 'all' | 'viewer' | 'pages' | 'missing';
  pages: string[];   // sidebar rota yolları (AvailablePage.id)
}
export interface UserNotifyChannel {
  id: string;
  name: string;
  type: string;
  enabled: boolean;
  minSeverity?: string;
}
export interface UserTeamRoute {
  team: string;
  addresses: string[];
  direct: boolean;   // adres listesinde bu e-posta var; false = birincil takım
}
export interface UserAccess {
  permissions: UserPermissions;
  notifications: {
    channels: UserNotifyChannel[];
    teamRoutes: UserTeamRoute[];
    teamRoutingEnabled: boolean;
    teamMinSeverity?: string;
  };
}

// v0.10.1733 — POST /api/users/{id}/directory-check ("AD ile denetle").
export interface UserFieldDiff {
  field: string;     // fullName | team | directory.title …
  label: string;     // Türkçe alan adı (sunucu)
  before: string;
  after: string;
}
export interface UserDirectoryCheck {
  before: UserDetailUser;
  after: UserDetailUser;
  diff: UserFieldDiff[];
  written: boolean;  // satır yazıldı (fark ya da bayat dizin tazelendi)
  // v0.10.1741 — after = YAZILAN satır (yeniden okuma). false = okunan dizin
  // öznitelikleri saklanamadı (sunucuda users.directory henüz görünmüyor).
  directoryStored: boolean;
}
// v0.10.1733 — GET /api/users/{id}/directory (Dizin sekmesi): ham
// öznitelikler; ikili değerler "[N bytes]" özeti.
export interface UserDirectoryAttributes {
  dn: string;
  attributes: Record<string, string[]>;
}
// v0.10.1736 — GET /api/presence/online (her rol): son 5 dk'da görülen
// kullanıcılar. Dar satır — e-posta / rol / dizin alanı YOK; `name` =
// fullName, yoksa e-postanın yerel kısmı. Ada göre sıralı, ≤200.
export interface OnlineUser {
  id: string;
  name: string;
  team?: string;
  lastSeenAt: number;  // unix ns
}
/** v0.10.2601 — GET /api/presence/pages (yalnız admin): kullanıcı → son açık sayfa. */
export interface PresencePage {
  page: string;
  at: number; // unix ns
}
// v0.10.1733 — GET /api/users/{id}/org (Organizasyon kartı).
export interface UserOrgPerson {
  dn: string;
  name: string;
  title?: string;
  department?: string;
  email?: string;
  username?: string;
  employeeId?: string;
  accountId?: string;  // eşleşen Coremetry hesabı → /users/:accountId
  otherAccounts?: string[]; // aynı kişinin dizindeki öteki hesapları
}
export interface UserOrgChart {
  self: UserOrgPerson;
  managers: UserOrgPerson[];   // en yakın önce, ≤4
  reports: UserOrgPerson[];    // ≤50
  reportsTruncated?: boolean;
  chainError?: string;
}
export interface UserDetail {
  user: UserDetailUser;
  groups: UserLdapGroup[];
  groupSyncEnabled: boolean;
  groupsSyncedAt?: number;   // unix ns
  // v0.10.1735 — varlık: son kimlikli API isteği (unix ns) + çevrimiçi
  // (< 5 dk; Users listesinin "online" rozetiyle aynı eşik).
  lastSeenAt?: number;
  online: boolean;
  // v0.10.1741 — saklı managerDn'in görünen adı + sicili (Kuruluş kartı;
  // ham DN yalnız Dizin sekmesinde). Yönetici yoksa alan yok.
  manager?: UserManager;
}
export interface UserManager {
  name: string;
  employeeId?: string;
}

// AuditEntry — append-only audit row consumed by /admin/audit.
export interface AuditEntry {
  id: string;
  time: number;
  actorId: string;
  actorEmail: string;
  actorRole: string;
  action: string;
  targetKind: string;
  targetId: string;
  ip: string;
  details: string;
}

// SavedView — per-user named filter combo for filter-heavy pages.
export interface SavedView {
  id: string;
  ownerId: string;
  name: string;
  page: string;          // "traces" | "logs" | "anomalies" | …
  queryString: string;
  pinned: boolean;
  createdAt: number;
}

// One row of the anomaly history — every log-pattern + trace-op
// detection the recorder has observed in the requested window.
// Status is derived in the backend query from last_seen freshness:
// "active" while still firing in the last 10 min, "cleared"
// otherwise. Lets the operator answer "did this fire today, even
// if it has stopped".
// v0.6.29 — Service dependency impact ("blast radius"). When an
// open Problem fires on service X, this surfaces the callers
// that depend on X — so the operator sees "this is local" vs
// "this is cascading up the call graph" at a glance.
export interface BlastRadiusCaller {
  service: string;
  calls: number;
  errors: number;
  rps: number;
  errorRate: number;
  hasOpenProblem: boolean;
}
export interface BlastRadius {
  /** Çağıranların açık Problem'leri okunamadı: cascadingCallers 0 "yayılmıyor" demek değil. */
  problemsFailed?: boolean;
  service: string;
  windowSec: number;
  totalCallers: number;
  cascadingCallers: number;
  totalRps: number;
  totalErrorsPerSec: number;
  callers: BlastRadiusCaller[];
}

export interface AnomalyEvent {
  id: string;
  // v0.6.27 added `log_template_new` — Drain-discovered log shape
  // appearing for the first time in the lookback window.
  // v0.9.936 added `behavior_change` — davranış motorunun (haftanın
  // saati baseline'ı, 28 gün) bulduğu KALICI kayma. Diğerlerinden farkı:
  // `sample` alanı serbest metin değil, BehaviorChangeDetails JSON'u.
  // v0.10.162 — `trace_op_latency`: recorder.go:187 (v0.9.1064) bu türü yazıyor,
  // birleşimde yoktu (tablo rengi/etiketi boş kalırdı).
  // v0.10.1483 — `calendar_traffic_drop`: takvim günü (tatil / yarım gün)
  // bastırılan istek hızı düşüşü; Problem açılmadı, bildirim gitmedi.
  // v0.10.1792 — `subject_red`: özne tabanı (endpoint / db / queue, Davis F1.4);
  // iç sinyal, Problem'e terfi etmez.
  // v0.10.2080 — `ml:<dedektör>`: ML olayı aynı satır şeklinde (sunucu
  // chstore.ListAnomalyFeed); kimlik ML olay kimliği (lib/anomalyRegions isMLAnomaly).
  kind: 'log_pattern' | 'trace_op' | 'trace_op_latency' | 'elastic_ml' | 'log_template_new' | 'behavior_change' | 'calendar_traffic_drop' | 'subject_red' | `ml:${string}`;
  pattern: string;
  service: string;
  startedAt: number;     // unix ns — first observation of the CURRENT episode (v0.10.1045)
  lastSeen: number;      // unix ns — most recent observation
  peakRatio: number;
  currentRatio: number;
  currentCount: number;
  sample: string;
  status: 'active' | 'cleared';
  // v0.10.1049 — yinelenen anomali ayrımı (chstore MergeAnomalyCarry).
  // episodeCount: satırın ömründe bu kaçıncı bölüm (yok / ≤ 1 = yinelenmemiş);
  // firstStartedAt: İLK bölümün başlangıcı, unix ns (yok / 0 = bilinmiyor —
  // sütundan önce yazılmış satır). Satır son bölümden 30 gün sonra düştüğü
  // için "yinelenen" = o ömür içinde yeniden tetiklenmiş.
  episodeCount?: number;
  firstStartedAt?: number;
  // v0.10.1080 — yalnız log_pattern + ES: token sayımının örneklemle regex'e
  // karşı doğrulanma oranı (0 < r ≤ 1). Yok / 0 = örneklenmedi (CH sayımı
  // regex'i zaten içerir). r < 1 → grafik alt başlığında not.
  verifiedRatio?: number;
  // v0.10.1792 — Davis F1.4 yönlü olay. Yok = eski satır (bilinmiyor);
  // baselineKind 'none' = taban yok (ilk görülme / yalnız sayım — peakRatio 0
  // bir oran DEĞİL). Eski satırda tabansızlık peakRatio 0'dan okunur.
  direction?: 'up' | 'down';
  baselineValue?: number;
  baselineKind?: 'seasonal' | 'consecutive' | 'none';
  subjectKind?: 'service' | 'endpoint' | 'db' | 'queue';
  subjectId?: string;
  // v0.10.1797 — Davis FAZ 3 terfi izi: 'shadow' = gölge kipinde kapıyı
  // geçti (Problem açılmadı), 'live' = Problem açtı. Yok = değerlendirilmedi.
  promotion?: 'shadow' | 'live';
  // v0.10.1799 — SAKLANMAZ: terfi izli endpoint olayının adayındaki rota
  // sayısı (yalnız GET /api/anomalies/event doldurur).
  promotionGroupSize?: number;
  /** v0.10.2026 — SAKLANMAZ: log_template_new olayının /logs arama metni (sunucu, logstore.PatternSearchQuery). */
  logQuery?: string;
  // v0.10.1049 — yalnız deploy raporu / rollout çekmecesinin "deploy sonrası
  // anomaliler" satırında: anomali o deploy'dan önce de DÜZENLİ görülüyordu
  // (chstore.AnomalyPredatesDeploy). Satır listede kalır, "yinelenen" işaretli.
  predatesDeploy?: boolean;
  // k8s/openshift clusters where the anomaly's service was
  // active around the detection — read-time enriched.
  clusters?: string[];
  // v0.5.286 — most recent deploy of this service observed
  // in the 30 min preceding startedAt, or absent. Read-time
  // enriched from the v0.5.283 effective-version chain
  // (service.version → image.tag → Helm labels). The page
  // renders a "deployed v1.2.3 · 4m before" chip so the
  // operator can answer "is this a deploy-induced regression?"
  // without leaving /anomalies.
  recentDeploy?: {
    version: string;
    timeUnixNs: number;
    ageSeconds: number;
  };
  // v0.10.1054 — Problem.priorDeploy ile aynı: yinelenen kuralının "olası
  // neden" saymadığı deploy, nötr; ölçülen gerilemede sunucu onu yeniden
  // recentDeploy yapar.
  priorDeploy?: PriorDeploy;
  // Root-cause ribbon summary (rc #3) — the worker's persisted top-suspect
  // for this anomaly, joined at read time by the /anomalies events handler.
  // Absent until synthesized (→ honest "no clear cause yet" ribbon). Powers
  // RootCauseRibbon's collapsed chip; the expand reads the full
  // /anomalies/{id}/rootcause fan-out.
  rootCause?: RootCauseSummary;
  // v0.10.181 — operatör kararı (anomaly_verdicts; PUT /api/anomalies/{id}/verdict),
  // okuma zamanı eklenir. Susturmadan bağımsız: «değil» kararı bandı soluk çizer,
  // akışı kapatmaz (onu susturma yapar).
  verdict?: AnomalyVerdictKind;
  verdictBy?: string;
  verdictAt?: number; // unix ns
}
export type AnomalyVerdictKind = 'anomaly' | 'not_anomaly';
// PromotedSourceEvent — GET /api/problems/{id}/source-event (v0.10.1106; Go:
// chstore.PromotedSourceEvent). Terfi Problem'inin (`anomaly-auto:`) kaynak
// olayının yalnız "Desen sayısı" grafiğinin okuduğu alanları — anlamları
// AnomalyEvent'tekiyle birebir (sahte alan yok: sample / oranlar okunmaz).
export type PromotedSourceEvent = Pick<AnomalyEvent,
  'id' | 'kind' | 'pattern' | 'service' | 'startedAt' | 'lastSeen' | 'status' | 'verifiedRatio'>;
// Go: api.problemSourceEventResponse. sourceEvent yalnız terfi Problem'inin
// kaynak olayı okunabildiyse var (terfi değil / olay TTL ile düşmüş → yok).
export interface ProblemSourceEventResponse {
  sourceEvent?: PromotedSourceEvent;
}
// ProblemLogTemplateEvidence — GET /api/problems/{id}/log-templates (v0.10.1113;
// Go: anomaly.LogTemplateEvidence). Problemin başlangıcı çevresinde (−10 dk …
// +5 dk) özne servisinde ya da RCA şüphelilerinde DOĞAN, gerçekten yeni aileye
// ait (dedektörün aile süzgeci) Drain şablonu. template dedektörle aynı kesimde
// (160 bayt + "…"); query KESİLMEMİŞ şablondan /logs arama metni (Şablonlar
// sekmesiyle aynı türetici); offsetSec = firstSeen − başlangıç (negatif = önce).
export interface ProblemLogTemplateEvidence {
  templateId: string;
  template: string;
  service: string;
  firstSeen: number; // unix ns
  lastSeen: number;  // unix ns
  totalCount: number;
  offsetSec: number;
  query: string;
  sample?: string;
}
// Go: api.problemLogTemplatesResponse. services = bakılan küme (özne önce, ≤5;
// boş = okuma yok); templates ≤5, başlangıca en yakın önce.
export interface ProblemLogTemplatesResponse {
  services: string[];
  startedAt: number;
  fromNs: number;
  toNs: number;
  templates: ProblemLogTemplateEvidence[];
}
// LogPatternSeries — GET /api/anomalies/log-pattern-series (v0.10.1060; Go:
// api.logPatternSeriesResponse). Log deseni anomalisinin zaman içindeki
// eşleşme sayısı, dedektörün kendi yüklemiyle. from/to kovaya hizalı unix ns
// (to dahil değil); points sıfırla doldurulmuş, her kova bir nokta (t = kova
// başı, unix ns). partial: ES zaman aşımı / düşen shard — sayımlar alt küme.
export interface LogPatternSeries {
  pattern: string;
  bucketSec: number;
  from: number;
  to: number;
  points: { t: number; v: number }[];
  partial?: boolean;
  // v0.10.1062 — penceredeki en çok ≤5 servis, sayı azalan (yalnız ES; CH yok).
  topServices?: { service: string; count: number }[];
}

// AlertRuleSeries — GET /api/alert-rules/{id}/series (v0.10.1064; Go:
// api.alertRuleSeriesResponse). Alarm kuralının metriği, değerlendiricinin
// kayan penceresiyle (windowSec) kova kova: t = değerlendirme anı (kova sonu,
// şimdiyle kırpık, unix ns), v = o andaki pencere değeri; null = pencerede
// veri yok. from/to kovaya hizalı unix ns (to dahil değil).
export interface AlertRuleSeries {
  metric: string;
  service: string;
  windowSec: number;
  stepSec: number;
  from: number;
  to: number;
  /** belowFloor (v0.10.1495): penceredeki örnek sayısı kuralın minSamples
   *  tabanının altında — değerlendirici ölçmedi, v null (boşluk). */
  points: { t: number; v: number | null; belowFloor?: boolean }[];
  /** v0.10.1091 — grafiğin eşik çizgisi; varsa problemin threshold'unu EZER
   *  (yalnız sentetik kural: yaygın yavaşlamada ayardaki minP99Ms). */
  threshold?: number;
  /** v0.10.1489 — dizinin kaynağı = değerlendiricinin kaynağı (VM örneklenmemiş / span + gerekçe). */
  source?: AlertSourceInfo;
}

/** v0.10.1489 — alarm kuralı ölçüsünün kaynağı (Go: api.alertSourceView). evidence
 *  Problem açıklamasındaki satırla aynı metin. */
export interface AlertSourceInfo {
  vm: boolean;
  family?: string;
  reason?: string;
  evidence: string;
}

export interface AnomalyVerdict { eventId: string; fingerprint: string; kind: string; pattern: string; service: string; verdict: AnomalyVerdictKind; note?: string; createdBy: string; createdAt: number }

// ── Deployment analysis report ──────────────────────────────────────────────
// Fleet-wide, read-only, generated on demand from an operator-supplied
// deploy timestamp — see GET /api/deployment-report. A service appears
// here only if it has a still-open Problem that started at/after the
// deploy; anomalies/newErrors are supporting evidence for that SAME
// service, also gated to "started after deploy AND still active/open".

export interface REDStats {
  errorRate: number;
  p99Ms: number;
  throughput: number; // spans/sec over the comparison window
}

export interface ServiceReportSection {
  service: string;
  health: 'red' | 'yellow' | 'green' | '';
  before: REDStats;
  after: REDStats;
  problems: Problem[];
  anomalies: AnomalyEvent[];
  newErrors: ExceptionGroup[];
}

// One curated log-shape anomaly — either brand new in the
// detection window or up 2x+ over baseline. Pattern + regex
// match the server-side definitions in internal/anomaly/log_patterns.go.
export interface LogPatternAnomaly {
  pattern: string;        // human-readable name
  regex: string;          // re2 used for matching
  kind: 'new' | 'spike';
  currentCount: number;
  baselineCount: number;
  ratio: number;
  service: string;
  sample: string;
  lastSeenNs: number;
  // v0.5.287 — per-service breakdown of current-window hits.
  // Top 5, count desc. LogPatternStrip renders this as a
  // rosette under the chip so operators see "fires on these
  // N services" without expanding.
  topServices?: { service: string; count: number }[];
  // v0.5.306 — lowercase body substrings the regex implies.
  // Used by /anomalies + /logs deep-links to build a precise
  // OR query that lands the operator on the actual matching
  // log lines (vs. v0.5.305 which only filtered by service).
  tokens?: string[];
}

// One entry in the service-level neighbours response — a single
// upstream caller or downstream callee of the inspected service.
// v0.10.1408 — topology_edges_5m'den (Topology sekmesiyle aynı okuma):
// kimlik alanları GraphNode'unki (db:/queue:/ext: düğümleri dahil), sayılar
// odakla arasındaki KENARIN. Örneklem yok (eski traceCount/spanCount gitti).
export interface NeighborStat extends Pick<GraphNode, 'id' | 'name' | 'kind' | 'system' | 'env' | 'cluster'> {
  calls: number;
  errors: number;
  errorRate: number;   // (errors/calls)*100
  avgMs: number;
  p99Ms: number;
  protocols?: string[];
}

// v0.10.1408 — GET /api/services/{svc}/neighbors yanıtı.
export interface ServiceNeighborsResponse {
  service: string;
  from: number;        // ns
  to: number;          // ns
  source: string;      // "topology_edges_5m"
  upstream: NeighborStat[];
  downstream: NeighborStat[];
  upstreamTotal: number;
  downstreamTotal: number;
}

// Technology fingerprint of a service. Derived from OTel
// resource attributes on the latest span. Every field is
// optional — many SDKs only set a subset; the badge component
// renders whatever is non-empty.
export interface ServiceRuntime {
  service: string;
  language?: string;        // "go" / "java" / "dotnet" / "nodejs" / "python"
  sdkVersion?: string;
  runtimeName?: string;     // "OpenJDK Runtime Environment" / "go" / ".NET"
  runtimeVersion?: string;  // "21.0.1+12" / "go1.22.5" / "8.0.4"
  runtimeDesc?: string;
  host?: string;
  os?: string;
}

// 2026-11-21 — GET /api/services/{name}/runtime-signals (Go internal/runtimesig
// Report / Profile / Resolved / Signal).
export type RuntimeKind = '' | 'jvm' | 'dotnet' | 'go' | 'nodejs' | 'python';
export interface RuntimeResolvedSignal {
  signal: string;
  metric: string;
  kind: 'gauge' | 'counter';
  agg: 'avg' | 'rate';
  scale: number;
  genLabel?: string;
  filterKey?: string;
  filterValue?: string;
  gen?: string;
  /** Follow-up 2026-11-21 — seri service_name taşımaz (HikariCP): servis yerine
   *  servisin varlık pod'larıyla (host_name ∈ podEntities) sorulur. */
  podScoped?: boolean;
}
export interface RuntimeSignal {
  check: string;
  level: 'info' | 'warning' | 'critical';
  service: string;
  pod?: string;
  pods: number;
  value: number;
  baseline: number;
  threshold: number;
  unit: string;
  rising: boolean;
  extra?: Record<string, number>;
  summary: string;
  /** 2026-11-21 — en kötü pod'un varlık kaydı (sunucu entity katmanından çözer). */
  podEntity?: RuntimePodEntity;
}
export interface RuntimePodEntity { id: string; clusterId?: string; namespace?: string; pod: string }
export interface RuntimeSignalReport {
  service: string;
  mode: 'off' | 'shadow' | 'on';
  profile: { runtime: RuntimeKind; dotnetGen?: string; signals: RuntimeResolvedSignal[] };
  pods: number;
  signals: RuntimeSignal[];
  notes?: string[];
  atNs: number;
  /** Follow-up 2026-11-21 — servisin varlık pod'ları (pod adı = host_name → entity). */
  podEntities?: Record<string, RuntimePodEntity>;
  /** Follow-up 2026-11-21 — uygulanmış ortam / küme kapsamı (grafik sorgularına aynen). */
  scopeFilters?: FilterExpr[];
  /** İstendi ama uygulanamadı (tüm ortamlar gösteriliyor). */
  scopeNote?: string;
  /** v0.10.2443 — operatörün runtime_alerts eşikleri (zero-patch'li; grafik "eşik üstü pod" seçimi). */
  runtimeAlerts?: RuntimeAlertConfig;
}

/** chstore.RuntimeAlertConfig (system_settings runtime_alerts). */
export interface RuntimeAlertConfig {
  gcPauseWarnMs: number;
  gcPauseCritMs: number;
  /** İhlal bu kadar dakika sürmeden GC Problem'i açılmaz (varsayılan 5). */
  gcPauseSustainMin?: number;
  gcShareWarnPct: number;
  gcShareCritPct: number;
  heapPostGCWarnPct: number;
  heapPostGCCritPct: number;
  heapRawWarnPct: number;
  heapRawCritPct: number;
}

// Follow-up 2026-11-21 — GET /api/services/{name}/downstream-red (Go
// runtimesig.DownstreamReport; VM HTTP client histogramı, örnekleme öncesi).
export interface DownstreamTarget {
  address: string;
  service?: string;
  rps: number;
  /** < 0 = ölçülemedi */
  p95Ms: number;
  errorPct: number;
  dominantError?: string;
  dominantErrorPct?: number;
}
export interface DownstreamREDReport {
  available: boolean;
  reason?: string;
  service: string;
  metric: string;
  windowSec: number;
  atNs: number;
  targets: DownstreamTarget[];
  pool?: { leased: number; max: number; pending: number };
  errorSource: 'error_type' | 'status_code' | 'none';
  scope?: string;
  notes?: string[];
}

export interface ServiceMapNode {
  service: string;
  spanCount: number;
  errorRate: number;
  // Discriminator for synthesised infrastructure dep nodes.
  // "" / undefined = real OTel service emitting data; "db" =
  // database (subkind = redis / postgresql / oracle …);
  // "queue" = messaging system (subkind = kafka / rabbitmq …);
  // "external" = peer.service'd HTTP target outside the OTel mesh
  // (subkind = peer.service value). Frontend renders the two
  // shapes differently so an operator can tell at a glance
  // whether a node is "your code" or "your dependency".
  kind?: string;
  subkind?: string;
  // v0.8.297 — dominant db.name for a db node's system (best-effort
  // enrichment on both the sampled and MV paths); the pill sub-line
  // shows it so "oracle" reads "oracle · COREBANK".
  dbName?: string;
  // True when the diff endpoint reports this node didn't exist
  // in the baseline window (e.g. yesterday's same slot). Pulses
  // green in the graph + flagged "NEW" in the changes panel.
  isNew?: boolean;
  // k8s/openshift cluster this service ran in during the
  // sampled window. Read-time enriched server-side. Empty
  // for SDKs that don't ship cluster resource attrs;
  // "multi" when the service spans more than one cluster.
  cluster?: string;
  // v0.8.383 — deployment environment chip (deploy_env-led derive,
  // v0.8.380). Carried only on the MV-backed paths (serviceGraph
  // adapters); the sampled /api/service-map response doesn't compute
  // it, so it stays undefined there and no chip renders. A service
  // live in several envs carries the edge-dominant value — strict
  // per-env node separation is a deferred slice (env-separation §5).
  env?: string;
  // v0.10.2491 — çağrı/dk (GraphNode.rate; yalnız MV yolu). Odak kipi düğüm özeti.
  rate?: number;
}

export interface ServiceMapEdge {
  caller: string;
  callee: string;
  traceCount: number;
  spanCount: number;
  errorCount: number;
  isNew?: boolean;
  // v0.8.281 — per-edge RED, present ONLY on the MV path (the focus view's
  // serviceGraphAdapter enriches them from GraphEdge; the sampled global
  // /api/service-map never computes latency, so they stay undefined there
  // and the renderer draws no label). errorRate follows the ServiceMap shape
  // convention: a 0..1 fraction, like ServiceMapNode.errorRate.
  rate?: number;      // calls per minute over the window
  errorRate?: number; // 0..1
  avgMs?: number;
  p99Ms?: number;
  // v0.9.1112 (Faz 5) — compare=prior'da önceki pencerenin p99'u
  // (yalnız MV yolu; adapter taşır). Kenar chip'inde Δ% olarak okunur.
  priorP99Ms?: number;
  // v0.10.1344 — GraphEdge.viaHosts (yalnız MV yolu; adapter taşır).
  viaHosts?: string[];
}

export interface ServiceMap {
  nodes: ServiceMapNode[];
  edges: ServiceMapEdge[];
  // Populated only when ?diff=<duration> is requested. Lists the
  // nodes / edges present in the baseline window but missing
  // from the current one — surfaces silently-dropped
  // dependencies before they become an incident.
  removedNodes?: ServiceMapNode[];
  removedEdges?: ServiceMapEdge[];
  sampledFrom: number;
  totalSpans: number;
  // Echoed value of the ?diff param (e.g. "24h") so the UI can
  // label "vs yesterday" / "vs 1h ago" without the page tracking
  // it separately.
  baselineAgo?: string;
  // Overview top-N cap (v0.8.215). totalNodes = services in the full sampled
  // graph; shownNodes = how many survived the cap. shownNodes < totalNodes ⇒
  // the map is the heaviest subgraph, not the whole truth — UI shows "X of Y".
  totalNodes?: number;
  shownNodes?: number;
}

// CardinalityReport powers /admin/cardinality — answers "what
// is eating my ClickHouse?" Each row carries a bytes / row count
// figure so the operator can correlate the offender with the
// system.parts top-tables view.
export interface CardinalityTopRow {
  name: string;
  rows: number;
}
export interface CardinalityAttrKeyRow {
  key: string;
  distinctValues: number;
  occurrences: number;
  source: string;     // "spans" / "logs" / "metric_points"
}
export interface CardinalityColumnRow {
  table: string;
  column: string;
  compressedBytes: number;
  uncompressedBytes: number;
  compressionRatio: number;
}
export interface CardinalityReport {
  /** Okunamayan bölümler: services | metrics | attrKeys | columns. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  services: CardinalityTopRow[];
  metrics:  CardinalityTopRow[];
  attrKeys: CardinalityAttrKeyRow[];
  columns:  CardinalityColumnRow[];
  generatedAt: number;
}


// One row of the inbound-callers backtrace — a unique
// (caller service × caller pod / instance × client IP × user agent)
// combination calling the inspected service over the window.
export interface CallerRow {
  callerService: string;
  callerHost: string;
  callerInstance: string;
  /** v0.10.2584 — çağıranın cluster'ı ('' = bilinmiyor; eski sunucuda alan yok). */
  callerCluster?: string;
  clientAddress: string;
  userAgent: string;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  /** Penceredeki 5 dakikalık dilimlerin en yüksek p95 / p99'u; pencerenin yüzdeliği değil. */
  max5mP95Ms: number;
  max5mP99Ms: number;
  lastSeenNs: number;
}

/** Çağıran servis başına toplam (sunucuda; kırılım listesinin sınırından bağımsız). */
export interface CallerServiceSummary {
  callerService: string;
  clusters: string[];
  instances: number;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  max5mP95Ms: number;
  max5mP99Ms: number;
  lastSeenNs: number;
  /** Kırılım satırı sayısı ve kaçında hata olduğu. */
  rows: number;
  errorRows: number;
}

/** GET /api/services/{name}/backtrace. */
export interface ServiceBacktrace {
  service: string;
  from: number;
  to: number;
  /** En çok çağrı yapan `limit` kırılım satırı. */
  callers: CallerRow[];
  services: CallerServiceSummary[];
  totals: { calls: number; errors: number; services: number; instances: number; rows: number };
  /** `callers` kesildi: `totals.rows` satırın bir kısmı geldi. */
  truncated: boolean;
}

// Meta-observability snapshot — what /admin/stats renders. All
// fields are optional so a partial / lagging payload still parses.
export interface SystemStats {
  snapshot: {
    spans24h: number;
    spans7d: number;
    spansAllTime: number;
    errors24h: number;
    logs24h: number;
    logsAllTime: number;
    metrics24h: number;
    metricsAllTime: number;
    profiles24h: number;
    profilesAllTime: number;
    services24h: number;
    operations24h: number;
    totalDiskBytes: number;
  };
  tables: {
    table: string;
    rows: number;
    bytesOnDisk: number;
    compressedBytes: number;
    uncompressedBytes: number;
    parts: number;
    oldestNs: number;
    newestNs: number;
  }[];
  // v0.9.289 (operator ask) — capacity of the volumes ClickHouse writes
  // to, from system.disks. Distinct from `tables` above: that says how
  // much room Coremetry's data OCCUPIES, this says how much is LEFT,
  // including everything else on the same filesystem. Retention only
  // means something against the second number. Absent when the
  // credential cannot read system.disks — the panel hides, the page
  // does not break.
  disks?: {
    host?: string;   // set only on a cluster() fan-out
    name: string;
    path: string;
    totalBytes: number;
    freeBytes: number;
    // free space minus what in-flight merges/inserts already claimed —
    // the honest "can I write another part right now" figure
    unreservedBytes: number;
    // operator-configured reserve CH refuses to dip into
    keepFreeBytes: number;
    // v0.10.901 (parite #6 dilim 2) — açık self-disk-eta probleminden
    // "kaç gün kaldı"; satır yoksa alan yok (chip çizilmez)
    forecast?: {
      days: number;            // 0 = projeksiyon tavanda ("dolu")
      critical: boolean;       // days < 2 (rozet tonu; severity yaş-eskalasyonlu, ton için değil)
      severity: string;        // satırın anlık ciddiyeti (Inbox ile aynı)
      thresholdDays?: number;  // problemin açıldığı eşik (gün)
      note?: string;           // diskReason cümlesi (tooltip)
      problemId?: string;      // boş = tarihçe tahmini (v0.10.911, problem yok)
      // v0.10.911 (parite #6 dilim 4) — 7 günlük kalıcı tarihçeden tahmin
      status?: 'ok' | 'at_limit' | 'none';
      reason?: string;
      r2?: number;
      loDays?: number;
      hiDays?: number;
      hiOpen?: boolean;
      wide?: boolean;
      points?: number;
      windowDays?: number;
    };
  }[];
  // v0.9.290 (operator ask) — live per-node pressure, from
  // system.asynchronous_metrics / system.metrics / system.server_settings.
  // In-memory counters, so the read is independent of data volume.
  servers?: {
    host?: string;   // set only on a cluster() fan-out
    osMemoryTotal: number;
    osMemoryAvailable: number;
    memoryResident: number;   // the ClickHouse process's RSS
    memoryTracking: number;   // what CH's own allocator accounting sees
    // The two ceilings that produce a code-241 "Query memory limit
    // exceeded". 0 = unlimited. Surfaced because that error quotes a
    // number the operator otherwise has to go find on the node.
    maxServerMemory: number;
    maxQueryMemory: number;
    // configuredQueryMemory (v0.9.975) — the per-query cap BEFORE the
    // server-ratio clamp. Larger than maxQueryMemory means the
    // configured value exceeded the node's own ceiling and could never
    // have fired: CH hits its server-wide OvercommitTracker first, and
    // that kills a VICTIM query rather than the greedy one. Invisible
    // until it kills something innocent, so the panel says it out loud.
    configuredQueryMemory: number;
    // queryMemoryProbeFailed (v0.9.984) — the boot probe never read the
    // server ceiling, so the per-query numbers were NOT proportioned.
    // Different from "nothing needed clamping": with no measurement
    // there is nothing to clamp against, so the clamp warning stays
    // silent even when the configured cap sits above this node's
    // ceiling and can therefore never fire.
    queryMemoryProbeFailed?: boolean;
    // Normalised per core (1.0 = every core saturated). Sampled
    // independently, so the three can sum past 1.0 — show them
    // separately rather than as one clamped total.
    cpuUser: number;
    cpuSystem: number;
    cpuIoWait: number;
    /** v0.10.2434 — mantıksal çekirdek; 0 = bilinmiyor. */
    cpuCores?: number;
    /** v0.10.2434 — ClickHouse sürecinin son 60 sn'de kullandığı çekirdek (metric_log). */
    processCpuCores?: number;
    loadAvg1: number;
    runningQueries: number;
    runningMerges: number;
    uptimeSec: number;
  }[];
  history: {
    day: string;
    spans: number;
    errors: number;
    traces: number;
    services: number;
  }[];
  ingest: {
    spansPerSec: number;
    logsPerSec: number;
    metricsPerSec: number;
  };
  // OTLP metric-exemplar ingest totals (cumulative since process start,
  // v0.8.328; UI card v0.8.431 — audit Faz A). droppedNoTrace is the
  // require-trace-context policy gate: INTENTIONAL, not loss.
  exemplars?: {
    ingested: number;
    droppedNoTrace: number;
    // v0.8.433 (Faz C) — per-series×minute ingest cap drops; 0 unless armed.
    droppedCapped?: number;
  };
  // Cumulative ingest data-loss counters since process start (v0.8.x).
  // queueFull = receiver buffer overflow; writeFailed = ClickHouse insert
  // errored and the batch was dropped (not retried). pipeline = records
  // discarded by an operator drop/sample rule (INTENTIONAL, not loss;
  // shown separately from the loss alarm) — v0.8.282.
  drops: {
    spansQueueFull: number;
    logsQueueFull: number;
    metricsQueueFull: number;
    spansWriteFailed: number;
    logsWriteFailed: number;
    metricsWriteFailed: number;
    spansPipeline: number;
    logsPipeline: number;
    metricsPipeline: number;
    /** Ayrı sunucu logu kuyruğu; yalnız kayıp varsa gelir. */
    serverLogsQueueFull?: number;
    serverLogsWriteFailed?: number;
  };
  // Config/boot conditions that silently degrade reads (v0.8.211).
  health: {
    // `spans` is an external Distributed table but COREMETRY_CH_CLUSTER_NAME is
    // unset → MV insert-triggers never fire, summary MVs stay EMPTY, reads
    // return no/partial results.
    externalDistributedSpansUnset: boolean;
    // The cluster the external `spans` fans to — set COREMETRY_CH_CLUSTER_NAME
    // to this to fix the empty-MV state.
    suggestedClusterName?: string;
    // Redis configured but unreachable → always-leader fallback. In a multi-pod
    // deployment every pod becomes leader → duplicate alerts/notifications.
    lockDegraded: boolean;
  };
  // v0.9.1241 — "Kodu da incele" kod-çekme sonuçları (backend:
  // devops.CodeStats → chstore.CodeFetchStats).
  //
  // NEDEN VAR: bu yol FAIL-OPEN — kod gelmezse açıklama kodsuz üretilir
  // ve hiçbir yerde iz kalmaz. Süresi dolmuş bir PAT tüm filoda kod
  // bağlamını sessizce kapatabilirdi; "gerçekte ne sıklıkla isabet
  // ediyor" sorusunun cevabı yalnız burada.
  //
  // TÜM SAYAÇLAR SÜREÇ BAŞLANGICINDAN BERİ; restart sıfırlar (panel
  // aynen böyle yazıyor). OPSİYONEL: bu sürümden eski bir backend
  // alanı hiç döndürmez.
  codeFetch?: {
    attempts: number;      // kod bağlamı istenen deneme (isabet + çıkmaz)
    ok: number;            // tam isabet (kayıpsız)
    partial: number;       // pencere geldi ama eksik
    // Çıkmaz kovaları, ÇOKTAN AZA sıralı; sıfır olan kova hiç gelmez.
    // Sınıflar: unconfigured · repo-unresolved · repo-not-found · project-dead-end ·
    // no-stack · catalog-error · empty-tree · tree-miss ·
    // window-failed · deadline · cancelled · backend-error · other.
    misses?: { class: string; count: number }[];
    lastUnix: number;      // son denemenin anı (0 = hiç denenmedi)
    lastOutcome?: string;  // son denemenin sınıfı
    // Son BAŞARISIZ denemenin gerekçesi. YAPIŞKAN: sonraki bir başarı
    // silmez (flap eden arızayı tek şanslı isabet ekrandan silmesin);
    // tazeliği lastErrorUnix anlatır.
    lastError?: string;
    lastErrorUnix?: number;
  };
  // v0.9.1344 — bildirim yönlendirmesinin sonucu (backend:
  // notify.RoutingStats → chstore.NotifyRoutingStats).
  //
  // NEDEN VAR: hiçbir kanalla eşleşmeyen bir problem SESSİZCE
  // düşüyordu. Ne sayaç, ne log, ne işaret; "Oracle doluyor ve kimse
  // haber almıyor" ancak olay olduktan SONRA fark ediliyordu.
  //
  // DÖRT KOVA BİRBİRİNİ DIŞLAR ve `unconfigured` ile `unmatched`
  // ayrımı özelliğin kendisi kadar önemli:
  //   unconfigured — probleme hiçbir yol TEKLİF EDİLMEDİ (bu ciddiyeti
  //     alan etkin kanal yok + ekip-yönlendirme devrede değil). KUSUR
  //     DEĞİL; kanalsız bir kurulumda her problem buraya düşer.
  //   unmatched    — yol teklif edildi, HİÇBİRİ almadı. KUSUR.
  //
  // TÜM SAYAÇLAR SÜREÇ BAŞLANGICINDAN BERİ; restart sıfırlar. Kalıcı
  // defter notification_log (bkz. /events + problem detayı → Bildirim).
  // OPSİYONEL: bu sürümden eski bir backend alanı hiç döndürmez.
  notifyRouting?: {
    delivered: number;
    suppressed: number;
    unconfigured: number;
    unmatched: number;
    lastUnmatchedUnix: number;
    lastUnmatchedId?: string;
    lastUnmatchedService?: string;
    lastUnmatchedReason?: string;
  };
  // v0.9.985 — dağıtık kipte Distributed tabloların spool derinliği.
  //
  // NEDEN VAR: Distributed motoru INSERT'i diske spool'layıp HEMEN OK
  // döner; asıl gönderim arka planda *_local'a olur. O gönderici
  // takıldığında uygulama katmanı "yazdım" sanır ve veri hiç inmez —
  // 2026-08-12'de lokal küme 3s39d boyunca tek span yazamazken
  // spans_write_failed 0, spans_accepted tırmanıyordu. Cevap yalnız
  // system.distribution_queue'da.
  //
  // OPSİYONEL: tek-düğüm kurulumunda alan HİÇ GELMEZ (orada Distributed
  // tablo da spool da yok) → panel çizilmez. Eski bir backend de
  // döndürmez.
  distributionQueue?: {
    // measured=false → ölçüm YAPILAMADI. "Temiz" ile karıştırılmamalı:
    // düşen bir probe de files=0 gösterir (v0.9.984 fail-open dersi).
    measured: boolean;
    // v0.9.986 — küme geneli okuma düştü, sayılar YALNIZ bu düğümün
    // spool'u. Yaklaşıklık itiraf edilir; sessiz kırpma "hepsi bu" diye
    // okunurdu. (Fan-out tam da ölçmek istediğimiz arızada yavaşlıyor.)
    partial?: boolean;
    probeError?: string;
    files: number;
    bytes: number;
    brokenFiles: number;
    errorCount: number;
    tables?: {
      table: string;
      files: number;
      bytes: number;
      // CH'nin gönderemeyip kalıcı olarak kenara koyduğu dosyalar —
      // bir daha denenmez, yani gerçek veri kaybı.
      brokenFiles: number;
      // Sunucu açılışından beri KÜMÜLATİF; tek başına "şu an bozuk"
      // demek değildir.
      errorCount: number;
      lastError?: string;
      lastErrorAtNs?: number; // v0.9.1077 — istisnanın zamanı (yaş etiketi)
      /** v0.10.773 — gönderici en az bir düğümde durmuş (is_blocked); düğüm kırılımı. */
      blocked?: boolean;
      hosts?: { host: string; files: number; blocked: boolean; errorCount: number }[];
    }[];
    generated: number;
  };
}

// ServiceMetadata — operator-curated per-service catalog.
// Owner team / oncall / runbook / repo / description; joins
// on service name. Empty fields surface as "not yet curated"
// CTA on the UI rather than 404.
export interface CustomLink {
  label: string;
  url: string;
}

export interface ServiceMetadata {
  // v0.8.436 — deriver-filled logical namespace (service.namespace /
  // k8s.namespace.name); flow-graph gruplandırmanın veri kaynağı.
  namespace?: string;
  // v0.9.25 — deriver-filled workload adı (k8s.deployment.name);
  // Servis→Cluster pivotunun &deployment= hassasiyeti.
  deployment?: string;
  service: string;
  ownerTeam?: string;
  // SRE team — platform / reliability owners (often distinct
  // from the product owner team). Surfaces as a second chip
  // on the catalog pill so the oncall knows who to escalate
  // to for infra issues vs feature regressions.
  sreTeam?: string;
  description?: string;
  repository?: string;
  runbookUrl?: string;
  oncallUrl?: string;
  // chatChannel — Zoom Chat / Mattermost / Slack channel for
  // the team. Renamed from slackChannel; the backend back-
  // fills from the legacy column on read so existing curation
  // keeps showing.
  chatChannel?: string;
  // customLinks — operator-bolted-on per-service links
  // (Grafana board, Kibana saved search, Sensei, internal
  // SRE app, status page, etc.). Each renders as an
  // additional chip on the catalog pill.
  customLinks?: CustomLink[];
  updatedAt?: number;
}

// BubbleUp — Honeycomb-style attribute investigator. Compares
// a "selection" subset (e.g. slow / failing spans, a heatmap
// cell) against a "baseline" population and surfaces the
// attribute values over-represented in the selection.
// Score = selection_pct − baseline_pct (range −1..+1, sorted
// desc); positive = over-represented; the top row is the
// "smoking gun" attribute.
export interface BubbleUpValue {
  value: string;
  selectionCount: number;
  baselineCount: number;
  selectionPct: number;  // 0..1
  baselinePct: number;   // 0..1
  score: number;         // −1..+1
}
export interface BubbleUpAttribute {
  key: string;
  values: BubbleUpValue[];
}
export interface BubbleUpResult {
  selectionTotal: number;
  baselineTotal: number;
  attributes: BubbleUpAttribute[];
  // 2026-11-21 — /bubbleup/compare zaman-dilimi örnekleme oranı (yalnız <1'de gelir).
  selectionSampleRate?: number;
  baselineSampleRate?: number;
}

// LatencyHeatmap — Honeycomb-style 2D density grid.
// Counts[time_idx][dur_idx] is the span count in the cell
// formed by the time bucket and the (log-scale) duration bin.
// MaxCount lets the renderer pick a colour scale without a
// full re-scan.
export interface LatencyHeatmap {
  times: number[];          // unix nanoseconds, len = N time buckets
  durationBins: number[];   // upper bound in ms per bin, len = M
  counts: number[][];       // [N][M] grid
  // v0.9.393 — hücrenin temsilci trace_id'si (en yavaş span'in trace'i;
  // '' = boş). Tık→trace garantisi + ◆ overlay bunun üstünden.
  exemplars?: string[][];
  maxCount: number;
  // v0.9.110 (C2 review fix) — when the TOP bin is a +Inf overflow (a
  // histogram's ">highest explicit bound" bucket), its durationBins entry is
  // synthetic. Set true so the viz labels it "> {prev}" / "+∞" instead of
  // asserting a fabricated finite ceiling ("≤ 1.5s") — the top band lights up
  // during a latency incident and the axis is the only magnitude cue.
  overflowTop?: boolean;
  // Noun for the per-cell count in the tooltip ('spans' default for the
  // span-derived heatmap; 'samples' for a metric-histogram heatmap).
  countNoun?: string;
  // Fraction of trace IDs the backend actually scanned to
  // produce this heatmap (v0.5.238). 1.0 = full pass; <1.0 =
  // hash-sampled to keep wide-window queries under the
  // 30s execution cap. UI surfaces a "sampled at 10%" tag
  // when this drops below 1 so the operator knows the
  // absolute counts are extrapolated.
  samplingRate?: number;
}

// Deploy — one observed (service, service.version) entry.
// Used to paint dashed vertical "deploy marker" lines on
// metric / latency / error charts so an operator can read at
// a glance whether a regression coincides with a deploy.
export interface Deploy {
  service: string;
  version: string;
  timeUnixNs: number;
  spanCount: number;
  // v0.9.1204 — bkz. RecentDeployEntry.source.
  source?: string;
}

// ChartAnnotation (v0.8.284, A7) — one operator-event marker rendered as a
// vertical annotation line on a uPlot time-series chart. Produced by
// annotationsInWindow (lib/chartAnnotations.ts) from /api/operator-events and
// consumed by the TimeSeriesPanel draw hook. timeUnixNs is unix nanoseconds;
// kind (deploy|config|incident|maintenance|custom) drives the marker colour.
export interface ChartAnnotation {
  timeUnixNs: number;
  kind: string;
  label: string;
}

// DBQueryStat — one row in the database query analyzer panel.
// One per normalised DB statement seen on the service in the
// time window (literals replaced with "?" so a hot query
// doesn't appear as thousands of unique rows). SampleStatement
// keeps a real example so the operator sees what literals
// were involved without losing the aggregation.
export interface DBQueryStat {
  statement: string;
  sampleStatement: string;
  dbSystem: string;
  count: number;
  // v0.9.272 — the actual database (Oracle service name / SID, PostgreSQL or
  // MongoDB db name). The DB column showed dbSystem, i.e. the engine word, so
  // every Oracle row read "oracle" while the real databases are named
  // COREBANK / CARDS / DWH. dbNameCount > 1 means this (service, statement)
  // pair touched more than one database in the window and dbName is one of
  // them — grouping still folds db_name, so the count is shown rather than
  // silently picking a winner.
  dbName: string;
  dbNameCount: number;
  avgMs: number;
  // v0.9.265 — P50 separates "slow for everyone" from "slow in the tail",
  // which avg alone cannot: avg is dragged upward by the same tail. All
  // three producing queries project it (see the alignment guard in
  // internal/chstore/quantile_ordinal_test.go).
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  maxMs: number;
  errorCount: number;
  totalMs: number;
  // stmtHash — persistent statement identity (v0.8.375, Stage-2 D1):
  // spans.db_stmt_hash as a DECIMAL STRING (a uint64 in a JSON number
  // loses precision past 2^53). The statement detail drawer keys on it.
  // Optional: absent on responses served from a pre-D1 cache entry, so
  // every consumer must degrade to "no detail link", never render a
  // link to `undefined`.
  //
  // v0.9.963 (UX denetimi G1-b) — moved up from SlowQueryRow. The
  // per-service DB panel fills this same interface and had no identity,
  // so its rows dead-ended at /traces.
  stmtHash?: string;
}

// In-app AI chatbot (v0.6.53). Conversation is ephemeral — held in
// the CopilotChat component, sent whole to /api/copilot/chat each
// turn. The backend runs an agentic loop over the 7 MCP telemetry
// tools and streams progress via SSE.
//
// ChatMessage mirrors the Go copilot.ChatMessage wire shape: a user
// turn carries `text`; an assistant turn carries `text` and/or the
// tool calls it made (kept so the next request replays full context
// to the model). The UI only ever SENDS role+text (tool plumbing is
// server-internal) but the type allows the richer shape for replay.
export interface ChatMessage {
  role: 'user' | 'assistant';
  text?: string;
  /**
   * v0.10.1272 — asistan cevabının kanıt çipleri (answer.evidence[]). Arşive
   * yazılır (sunucu sanitize eder: internal/api/ai_conversations.go
   * sanitizeChatEvidence) — geri yüklenen cevap çiplerini korur.
   */
  evidence?: ChatQueryEvidence[];
  /**
   * v0.10.1400 — açıklama turunun künyesi (answer.explain; trace / exception ✨
   * sohbet içinde). Arşive yazılır (sunucu sanitize eder: ai_conversations.go
   * sanitizeChatExplain) — Geçmiş'ten açılan konuşma açıklamayı yine
   * ExplainBody ile çizer ve takip bağlamını kurar.
   */
  explain?: ChatExplainMeta;
  /**
   * v0.10.1444 — asistan turunun kimliği (cosre_interactions satırının
   * exchange_id'si; sunucu 32-hex sanitize eder). Arşive yazılır: Geçmiş'ten
   * açılan konuşmada sunucu turun blok zarfını bununla bulur.
   */
  exchangeId?: string;
  /**
   * v0.10.1444 — turun zengin blokları (charts_signals / log_spike / metric_panel /
   * service_report / kanıt grafikleri …). YALNIZ sunucu → istemci: GET
   * /api/ai/conversations/{id} cosre_interactions.blocks zarfından doldurur;
   * istemcinin gönderdiği her zaman düşer (internal/api/chat_turn_blocks.go).
   */
  blocks?: ChatTypedBlock[];
  /** v0.10.1444 — blok zarfının damgası (unix ms) — "Arşiv anlık görüntüsü" notu. */
  blocksAt?: number;
  /** v0.10.1444 — 256 KiB tavanına sığmayıp düşen blok türleri. */
  blocksDropped?: string[];
  /**
   * v0.10.1465 — bu asistan turunda konuşma kod okunmuş (yapışkan) idi (SSE
   * `code-lock`; internal/api/chat_code_sticky.go). Arşive yazılır (yalnız
   * asistan): Geçmiş'ten açılan konuşma "Kod" kilidini bundan kurar.
   */
  codeRead?: boolean;
  /**
   * CoSRE v2 araç seti dilim 1 — `data-tool-result` kayıtları (yalnız asistan,
   * yalnız v2). Sunucu kompakt saklar: `text` düşer, ≤ 12 kayıt / 4 KB
   * (internal/api/ai_conversations_v2parts.go).
   */
  toolResults?: { id: string; data: CosreToolResult }[];
  /** CoSRE v2 araç seti dilim 1 — `data-stop` (yalnız asistan, yalnız v2). */
  stop?: CosreStop;
  /** v0.10.2104 (experience-audit D5) — `data-links` (link çipleri + özet kartı);
   *  kaydedildiği andaki hedefler, yeniden hesaplanmaz. Yalnız asistan, yalnız v2
   *  (sunucu sanitize: internal/api/ai_conversations_v2parts.go). */
  linksPart?: { links: ChatAnswerLink[]; title?: string; summary?: string };
  /** v0.10.2104 (D5) — `data-question` + seçilen seçenek (chosen). Yalnız asistan, yalnız v2. */
  question?: CosreQuestion;
  /** v0.10.2491 — inline akışın araç grupları (data-narration + adımlar, sırayla).
   *  Yalnız asistan, yalnız v2 (sunucu sanitize: ai_conversations_v2parts.go). */
  flow?: CosreFlowGroup[];
}

/** v0.10.2491 — tek araç grubu: sunucunun anlatım satırı + gruptaki adımlar. */
export interface CosreFlowGroup {
  text?: string;
  /** Ekran bağlamı cümlesi (yalnız alışverişin ilk anlatımında). */
  context?: string;
  steps?: { id: string; tool: string; purpose?: string }[];
}

/** v0.10.2491 — data-narration parçası {text, context?}. */
export interface CosreNarration { text: string; context?: string }

/**
 * v0.10.1618 (CoSRE v2 Faz 2a) — v2 sohbet mesajının metadata'sı
 * (`UIMessage<CosreMessageMetadata>`, lib/cosre/useCosreChat.ts). İlk dördü
 * sunucunun `message-metadata` parçası (internal/cosre/uistream); kalanı
 * istemcinin onFinish sonrası yazdığı durum.
 */
export interface CosreMessageMetadata {
  allowedLinks?: string[];
  callId?: string;
  evidenceSpanIds?: string[];
  exchangeId?: string;
  turnId?: string;
  /** Operatör durdurdu (onFinish isAbort) — metin yarım. */
  partial?: boolean;
  /** Akış hatayla bitti (onFinish isError) — kalıcılığa girmez. */
  error?: boolean;
  /** Kaldırılmış text parçalarının ÖZGÜN sıraları (resetReducer idempotansı). */
  resetApplied?: number[];
  /** v0.10.1660 (B5) — sunucunun "bu sayfayı aç" yönergesi (v1 answer.open, D7b); istemci isSafeAppPath kapısından SPA ile gider. */
  open?: string;
  /** v0.10.1664 (B6) — Geçmiş'ten açılan tur kimliği (v1 ChatTurn.archiveExchangeId):
   *  sinyal düğmeleri kapalı, yeniden kayıtta exchangeId olarak geri yazılır. */
  archiveExchangeId?: string;
  /** v0.10.1664 (B6) — arşiv blok zarfının damgası / sığmayan türler (v1 ChatMessage). */
  blocksAt?: number;
  blocksDropped?: string[];
  /** v0.10.1664 (B6) — açıklama turunun künyesi (sunucu answer.explain → message-metadata;
   *  arşivden de). v1 ChatBubble ExplainBody / charts / log-spike / metric-panel kipini buradan seçer. */
  explain?: ChatExplainMeta;
  /** v0.10.1672 (B7) — kullanıcı turunun açıklama niyeti (fresh'siz) ve sabit penceresi:
   *  yeniden dene aynısını yollar, bekleyen cevap baştan açıklama turu çizilir. */
  explainAsk?: ChatExplainAsk;
  window?: ChatSendWindow;
  /** v0.10.2104 (D5) — kullanıcı turu bir soru kartı tıkıysa seçeneğin kimliği
   *  (context.clarifyOption ile aynı); soru kartının seçimi buradan kaydedilir. */
  clarifyOption?: string;
}

/**
 * ChatExplainAsk — v0.10.1400: context.explainAsk, sohbete yapısal açıklama
 * niyeti (internal/api/chat_explain_turn.go chatExplainAsk). `src` yalnız
 * ölçüm (button | nudge | deeplink | chip | starter).
 */
export interface ChatExplainAsk {
  /** v0.10.1405 — açıklama kaydının türleri (internal/api/chat_explain_registry.go). */
  kind: ChatExplainKind;
  id: string;
  /**
   * v0.10.1405 — kanonik `?ai=` kodeği (lib/aiSubject formatAiParam). span /
   * service-health / log türünde ZORUNLU (kimlik tek alana sığmaz); basit
   * türlerde yok.
   */
  subject?: string;
  src?: string;
  /**
   * v0.10.1406 — "Kodu da incele": ✨ düğmesinin kod dalı (yalnız trace ve span
   * exception; sunucu diğerlerinde düşürür). Anahtar düğmenin kod anahtarı.
   */
  code?: boolean;
  /**
   * v0.10.1406 — "↻ Yeniden üret": önbellek okunmaz (cevap yine yazılır).
   * YALNIZ istekte: kullanıcı turunda saklanmaz (withoutFresh), arşive girmez.
   */
  fresh?: boolean;
  /**
   * v0.10.1435 — metric_panel niyetinin yapısal yükü (Go metricPanelAsk, ≤8 KiB):
   * panelin sorgusu ✨ anında sayfadan. Dashboard panelinde sunucu yalnız
   * `vars`'a güvenir (kayıtlı paneli kendisi yükler). Arşive girmez.
   */
  panel?: MetricPanelAsk;
  /**
   * v0.10.2201 — trace türü: ekranda yüklü trace'in başlangıcı (unix ms).
   * Sunucu CH pencere aramasının ilk probe'u yapar (lib/traceStartHint).
   */
  startMs?: number;
  /**
   * 2026-12-19 (S16) — "Logları açıkla" niyetinin yükü (Go chat_explain_logs.go
   * logsExplainAsk, ≤64 KiB): kapsam + ekranın süzgeci (+ seçili satırlar).
   * Kodekte yok; arşive girmez.
   */
  logs?: LogsExplainAsk;
}

/** S16 — "Logları açıkla" kapsamı (lib/logsExplainScope). */
export type LogsExplainScope = 'rows' | 'pattern' | 'query' | 'service';
/** S16 — niyetin yükü; alan adları LogsParams'la aynı (`mine` = scope "mine"). */
export interface LogsExplainAsk {
  scope: LogsExplainScope;
  service?: string;
  cluster?: string;
  env?: string;
  search?: string;
  lang?: string;
  team?: string;
  mine?: boolean;
  traceId?: string;
  spanId?: string;
  /** dedektör deseni adı (Sinyaller / `?pattern=`) */
  pattern?: string;
  /** Desenler satırının şablonu (görünen) */
  patternLabel?: string;
  severity?: number;
  fromNs?: number;
  toNs?: number;
  rows?: ExplainLogsRow[];
}

// ── v0.10.1435 — panelden "Bu grafiği açıkla" ──────────────────────────────
/** Panel sorgusunun yapısal yükü (Go explain_metric_panel.go metricPanelAsk). Alanlar HTTP uçlarının parametreleri. */
export interface MetricPanelAsk {
  src: 'promql' | 'builder' | 'span';
  promql?: string;
  metricName?: string;
  service?: string;
  agg?: string;
  groupBy?: string;
  /** JSON FilterExpr[] (HTTP `filters=` ile aynı). */
  filters?: string;
  filterGroup?: string;
  dsl?: string;
  field?: string;
  /** span: Explore cluster adı kuralı (lib/clusterRule). */
  clusterRule?: boolean;
  unit?: string;
  title?: string;
  /** Dashboard değişkenleri — sunucunun güvendiği TEK istemci girdisi. */
  vars?: Record<string, string>;
  /** Takip çipinin kırılımı (sunucu çözer; yalnız PromQL). */
  by?: 'pod' | 'env';
}
/** `metric_panel` bloğu (Go metricPanelBlockPayload; MetricPanelCard). */
export interface MetricPanelBlockPayload {
  title: string;
  loc: string;
  src: 'promql' | 'builder' | 'span';
  query?: string;
  unit?: string;
  fromNs: number;
  toNs: number;
  brushFromNs?: number;
  brushToNs?: number;
  cmp?: boolean;
  selected?: string[];
  missing?: string[];
  chart: ChatEvidenceChartPayload;
  stats: string[];
  notes?: string[];
  href?: string;
}
// ── v0.10.1435 END

/**
 * ChatExplainKind — v0.10.1405 (Tek CoSRE adım 2; operatör: "Trace ve exception
 * üzerinden çalışan Ask CoSRE açıklamaları güzel ama sanki ayrı drawer hissi,
 * CoSRE bütünselliğine uymuyor."): sohbet turu olarak açıklanan türler. Go
 * aynası: chat_explain_registry.go explainTurnKinds. endpoint burada YOK (ayrı
 * explain yüzeyi yok — görünür soru + pencere). v0.10.1407 — charts / log-spike
 * eklendi (log-spike'ta boş `id` = filo geneli).
 */
/** 2026-12-19 (S15, D8 a) — kaldırılan açıklama türleri; yalnız arşiv künyesinde görülür. */
export type LegacyExplainKind = 'span' | 'incident' | 'charts' | 'log-spike';

export type ChatExplainKind =
  | 'trace' | 'exception' | 'problem' | 'anomaly'
  | 'service-health' | 'runbook' | 'log'
  | 'metric_panel' // v0.10.1435
  | 'profile'
  | 'logs'; // 2026-12-19 (S16) — tek "Logları açıkla"; (S15) — span / incident / charts / log-spike kalktı

/**
 * v0.10.1405 — künyenin çizim kipi (yok = body). v0.10.1407 — 'charts' /
 * 'log-spike': balon cevabın kanıt bloğundan (charts_signals / log_spike) kartı
 * çizer; blok yoksa ExplainBody'ye düşer. v0.10.1444 — bloklar arşivde
 * (cosre_interactions.blocks): Geçmiş'ten açılan tur da kartı çizer; zarfsız
 * eski tur ExplainBody'de kalır.
 */
export type ChatExplainRenderer = 'body' | 'charts' | 'log-spike' | 'metric-panel' // v0.10.1435 — metric-panel
  | 'trace-narrative'; // v0.10.2480 — trace açıklaması anlatım biçimi (TraceNarrativeBody)

/** v0.10.2480 — `trace_evidence` bloğu (Go traceEvidenceView): trace açıklamasının sunucu-hesaplı kanıtı. */
export interface TraceEvidenceHop {
  spanId: string; service: string; kind?: string; call: string; status?: number; error?: string;
  failed: boolean; durMs: number; p50Ms?: number;
}
/** v0.10.2483 — modele giden log deseninin künyesi (UI çizmez; KARAR saat eşleşmesi). */
export interface TraceEvidenceLogRef { tsNs: number; lastTsNs?: number; service: string; level: string; key: string; /** v0.10.2511 — zincir biçiminde kanıttaki satır kimliği ("L3") */ id?: string }
/** v0.10.2511 — zincir kartının İSTEK KİMLİĞİ (Go traceIdentity). */
export interface TraceEvidenceIdentity {
  operation?: string; otherOps?: number; functionCodes?: string[]; channelCodes?: string[];
  /** v0.10.2514 — iş kodları sözlüğü adları, kodlarla aynı sıra ("" = ad yok); hiç ad yoksa alan yok. */
  functionNames?: string[]; channelNames?: string[];
  /** v0.10.2519 — kodun kaynağı (span | oracle | log); UI göstermez. */
  functionSource?: string; channelSource?: string;
  errorCode?: string; errorMsg?: string; errorSource?: string;
  failed: boolean; http?: number; durMs?: number; env?: string; endpoint?: string; service?: string; version?: string;
}
/** v0.10.2511 — NE OLDU satırı (Go traceEvFlow): çağıran → çağrılan, çağrı sırasıyla. */
export interface TraceEvidenceFlow {
  spanId: string; from?: string; to?: string; op: string; result: string; failed: boolean; durMs: number;
  errOrigin?: boolean; skip?: number; sharePct?: number;
  /** v0.10.2519 — bu çağrı başarılı döndü ama onu yapan istek (errOrigin satırı) hata döndü. */
  okUnderFail?: boolean;
  /** çağıranın ana yolda olmayan çağrıları */
  others?: TraceEvidenceOthers;
  /** kaçıncı deneme; yalnız başka hatalı denemesi varsa */
  attempt?: number;
}
/** Aynı hedefe ve işleme giden çağrılar (Go traceEvTarget). */
export interface TraceEvidenceTarget { to: string; op?: string; result: string; count: number; maxMs: number; ok: boolean }
/** Go traceEvOthers: calls başarılı, client 4xx (ve sunucu hatası olmayan gRPC kodu), failed kollarda çizilen; more = targets'a sığmayan. */
export interface TraceEvidenceOthers {
  calls: number; maxMs?: number; client?: number; failed?: number; failedTo?: string; targets?: TraceEvidenceTarget[]; more?: number;
}
/** Hatalı kol (Go traceEvArm). fromSpanId = kolun ayrıldığı duraktan çıkan flow satırı; yoksa durak çizgide görünmüyor. */
export interface TraceEvidenceArm { fromSpanId?: string; row: TraceEvidenceFlow; count: number; maxMs: number }
/** v0.10.2483 — kritik yol satırı (en büyük paylı adım önce, kök son). */
export interface TraceEvidenceStep {
  spanId: string; service: string; kind?: string; call: string; status?: number; durMs: number;
  sharePct?: number; p50Ms?: number; root?: boolean;
}
/** v0.10.2483 — yaygınlık satırı (Go traceEvPrevalence; operation_summary_5m, tek sınırlı okuma). */
export interface TraceEvidencePrevalence {
  kind: 'error' | 'op'; service: string; op: string; fromNs: number; toNs: number; windowMin: number;
  calls: number; errors?: number; over?: number; overMs?: number; p95Ms?: number; wide: boolean; endsAtTrace: boolean;
}
export interface TraceEvidenceView {
  spans: number; totalSpans: number; logRows: number;
  logState: 'rows' | 'none' | 'failed' | ''; logReason?: 'timeout' | 'error' | 'nostore';
  oracleRows: number;
  chain?: TraceEvidenceHop[]; chainSkipped?: number;
  critical?: { spanId: string; service: string; kind?: string; target: string; durMs: number; sharePct: number; mode: 'external' | 'dependent' | 'internal'; child?: string; p50Ms?: number };
  origin?: { service: string; pod?: string };
  critPath?: TraceEvidenceStep[];
  logIndex?: TraceEvidenceLogRef[];
  logsReviewed?: { total: number; sent: number };
  prevalence?: TraceEvidencePrevalence;
  frame?: { service?: string; exType?: string; frame: string };
  fields?: { k: string; v: string }[];
  oracle?: { tsNs: number; operation?: string; errorCode?: string; message?: string; count?: number }[];
  others?: TraceEvidenceHop[]; othersMore?: number;
  rootMs?: number;
  fallback: string;
  /** v0.10.2511 — "zincir" ise zincir kartı çizilir (TraceChainBody). */
  style?: 'zincir';
  identity?: TraceEvidenceIdentity;
  flow?: TraceEvidenceFlow[];
  slowest?: TraceEvidenceFlow & { sharePct: number };
  flowArms?: TraceEvidenceArm[];
  flowArmsMore?: { calls: number; targets: TraceEvidenceTarget[] };
  /** trace'in bir kısmı okundu */
  partial?: boolean;
  // Kod İÇERİĞİ alanı yok (v0.9.1254): kod turunun künyesi ChatExplainMeta.code (dosya/satır/link).
}

/** v0.10.1407 — `charts_signals` bloğu (Go chartsSignalsBlockPayload): ölçülmüş sinyaller + pencere/kapsam. */
export interface ChartsSignalsBlockPayload {
  service: string;
  fromNs: number;
  toNs: number;
  scope: string;
  signals: ServiceChartsSignals;
}

/** v0.10.1407 — `log_spike` bloğu (Go logSpikeBlockPayload): deterministik kanıt + kapsam. */
export interface LogSpikeBlockPayload {
  service: string;
  env?: string;
  q?: string;
  level: 'all' | 'error';
  mode: 'sel' | 'auto';
  fromNs: number;
  toNs: number;
  spike: LogSpikeResult;
}

/**
 * ChatSendWindow — v0.10.1405: TEK gönderimin sabit penceresi (endpoint "CoSRE'ye
 * sor" — düğmeye basılan pencere; v0.10.1367'de çekmecenin epWin'iydi). O
 * gönderimde rangeS/toMs'i ezer; kullanıcı turunda durur ki yeniden dene / üret
 * aynı pencereyi yollasın. Arşiv taşımaz.
 */
export interface ChatSendWindow {
  rangeS: number;
  toMs: number;
}

/**
 * ChatExplainMeta — v0.10.1400: answer.explain (Go chatExplainMeta aynası).
 * Kanıt kimlikleri sayfaya duyurulur (waterfall / örnek trace kutulaması);
 * `cached` ✨ düğmesiyle paylaşılan önbellek isabeti.
 */
export interface ChatExplainMeta {
  /** 2026-12-19 (S15) — LegacyExplainKind: Geçmiş'teki kaldırılmış türlerin künyesi (yeni tur üretmez). */
  kind: ChatExplainKind | LegacyExplainKind;
  id: string;
  /** v0.10.1405 — kanonik `?ai=` kodeği (span / service-health / log); takip bağlamı bundan kurulur. */
  subject?: string;
  surface?: string;
  /** v0.10.1405 — çizim kipi (yok = body). */
  renderer?: ChatExplainRenderer;
  /** exception: grup kodu / tipi; runbook: "RUNBOOK"; diğerleri: öznenin adı (kural, olay başlığı, span, servis) */
  label?: string;
  /** v0.10.1405 — künye satırı (runbook: "Based on N past resolved instances…"). */
  note?: string;
  /**
   * v0.10.1406 — "Kodu da incele" turunun kod künyesi (✨ düğmesinin `code`
   * alanıyla aynı şekil); balon CodeStatusNote + CodeSourceFooter çizer.
   * İstemci arşive YAZAMAZ (sunucu düşürür); v0.10.1444 — Geçmiş'ten açılan
   * turda sunucu turun blok zarfından doldurur.
   */
  code?: AICodeContext;
  cached?: boolean;
  cachedAtMs?: number;
  evidenceSpanIds?: string[];
  evidenceTraceIds?: string[];
  oracleRows?: number;
  /** v0.10.1742 — trace açıklamasının log okuması (Kanıt satırı). */
  logs?: TraceLogOutcome;
}

/** v0.10.1742 — "Bu trace'i açıkla" log okumasının sonucu: rows (N satır) ·
 *  none (depo 0 satır döndü) · failed (+ neden; okunamama "log yok" değildir). */
export interface TraceLogOutcome {
  state: 'rows' | 'none' | 'failed';
  rows?: number;
  reason?: 'timeout' | 'error' | 'nostore';
  /** v0.10.2456 — requestId / correlationId ek araması satır kattı. */
  via?: 'request_id';
  reqIdRows?: number;
}

/**
 * ChatQueryEvidence — v0.10.1272 (CoSRE adım 3): kanıt zarflı araçların
 * (query_metrics / query_traces / query_logs) okuduğu sorgunun künyesi.
 * Go aynası: internal/mcptools/evidence_link.go ChatEvidence. `href` sunucunun
 * tek eşlemesinden (EvidenceHref) — aynı sorgu + pencere + env/cluster;
 * yoksa çip tıklanmaz.
 */
export interface ChatQueryEvidence {
  tool: string;
  /** Thanos | VictoriaMetrics | ClickHouse | Elasticsearch */
  source: string;
  /** Çalışan sorgu metni (PromQL / SQL / okuyucu özeti). */
  query: string;
  /** promql | sql | summary */
  queryKind: string;
  window: { fromMs: number; toMs: number };
  env?: string;
  cluster?: string;
  rows?: number;
  series?: number;
  durationMs: number;
  href?: string;
  /** v0.10.1272 — sohbet içi bloğa bağ (blok yükünün `evidenceRef`i); yoksa bloksuz kanıt. */
  ref?: string;
  /** v0.10.1274 — sunucunun bu çağrıya ekrandan koyduğu kapsam; yoksa ekran kapsamı uygulanmadı. */
  ctxApplied?: ChatCtxApplied;
  /**
   * v0.10.1275 (CoSRE adım 6) — bileşik aracın (pivot_from_trace) zincir halkası:
   * trace | pods | jvm | logs | op_baseline. Atomik araçta yok; çip "Trace › Pod" etiketi bundan.
   */
  hop?: string;
}

/**
 * ChatCtxApplied — v0.10.1274 (CoSRE adım 5): sunucunun araç argümanına
 * EKRANDAN koyduğu (env/service/rangeS/traceId), modelin açıkça farklı verip
 * korunan (envKept/serviceKept, ekrandaki screenEnv) ya da env'siz araçta
 * uygulanamayan (envNotApplied) kapsam. Go aynası: mcptools.ScopeApplied.
 */
export interface ChatCtxApplied {
  env?: string;
  service?: string;
  rangeS?: number;
  traceId?: string;
  envKept?: string;
  serviceKept?: string;
  screenEnv?: string;
  envNotApplied?: string;
}

/**
 * v0.10.1272 — kanıt bloklarının yükü (internal/mcptools/evidence_blocks.go).
 * `chart` veri kipi: service/agg YOK (eski istemcinin sorgu-spec süzgeci atlar),
 * noktalar [unixMs, değer]. `table`: sohbet kanıt tablosu (≤50 satır).
 * İkisi de `evidenceRef` ile çipe bağlı; `deepLink` = Explore'da aç.
 */
export interface ChatEvidenceChartSeries {
  name: string; group?: string; unit: string; points: [number, number][];
  /**
   * v0.10.1299 — isteğe bağlı çizim stili: 'dashed' = referans çizgisi (önceki
   * pencere p99'u), 'secondary' = soluk ikincil çizgi (p50'nin yanında p99).
   * Eski sunucu göndermez → düz çizgi.
   */
  style?: 'dashed' | 'secondary' | string;
}
/** v0.10.1284 — grafik x-bölgesi (explain_log_spike: taban / artış). Tone FE token'ına eşlenir. */
export interface ChatEvidenceChartRegion { fromMs: number; toMs: number; label?: string; tone?: 'err' | 'warn' | 'muted' | string }
export interface ChatEvidenceChartPayload {
  title: string; evidenceRef: string; deepLink?: string;
  window: { fromNs: number; toNs: number };
  series: ChatEvidenceChartSeries[]; truncated?: boolean;
  regions?: ChatEvidenceChartRegion[];
}
// v0.10.1275 — 'level': crit/warn/ok rozeti (eski istemci düz metin çizer).
export type ChatEvidenceColumnKind = 'time' | 'num' | 'severity' | 'trace' | 'text' | 'level';
export interface ChatEvidenceTablePayload {
  title: string; evidenceRef: string; deepLink?: string;
  columns: { key: string; label: string; kind: ChatEvidenceColumnKind | string }[];
  rows: (string | number | null)[][]; truncated?: boolean;
  /**
   * v0.10.1291 — rows ile PARALEL satır başına ✨ öznesi (`log:` kodeği,
   * lib/aiSubject.ts); '' = o satırda buton yok. Yalnız log satırı tabloları
   * (query_logs, log artışı örnekleri) taşır; eski sunucu göndermez.
   */
  rowSubjects?: string[];
}

/**
 * v0.10.1291 — kural-türevli takip çipi (internal/api/chat_followup_chips.go
 * chatFollowup). Metin çipi tıklanınca `text` yeni mesaj olarak, `scope` /
 * `command` yapısal kapsam olarak gider; `action` doluysa çip mesaj GÖNDERMEZ,
 * aksiyonu çalıştırır (bugün yalnız sre_hypothesis — editor+, tık-only).
 */
export interface ChatFollowup {
  text: string;
  kind: 'slow' | 'errors' | 'pod' | 'trace' | 'deploy' | 'hypothesis' | string;
  scope?: ChatScope;
  command?: ChatCommand;
  action?: { kind: 'sre_hypothesis'; problemId: string; hypothesis: string; label: string };
  /** v0.10.1331 — link çipi (uygulama-içi yol, isSafeAppPath kapısından); doluysa mesaj gönderilmez. */
  href?: string;
  /**
   * v0.10.1383 — çipte GÖRÜNEN kısa metin ("Operasyonları göster"); yoksa
   * `text` görünür. Tık yine `text`i (router'a yönlenen tam cümle) gönderir.
   */
  label?: string;
  /** v0.10.1400 — AÇIKLAMA çipi: tık `text`i + bu niyeti (context.explainAsk) gönderir; açıklama sohbet içinde. */
  explainAsk?: ChatExplainAsk;
  /** v0.10.2466 — "daha uzun bekle" çipi: tık `text`i + context.longWait gönderir (okumalar 60 sn bütçeyle). */
  longWait?: boolean;
  /**
   * v0.10.1515 — SEÇİCİ çipi: tık mesaj göndermez, satır içi servis seçicisi
   * açar (`services` önce, arama tüm servislerde); seçim `template`deki
   * "{service}"i doldurup o cümleyi gönderir (components/ai/followupPick.ts).
   */
  pick?: { kind: 'service' | string; template: string; services?: string[] };
  /** v0.10.2503 — sonraki adım çipinin (tür `next_*`) öznesi: servis adı ya da trace kimliği; katalog sorusundaki "{subject}"i doldurur (components/ai/nextStepChip.ts). */
  subject?: string;
  /** kind 'code' sorusunun verisi (Go codeOfferHint): hata satırı ya da ana operasyon. */
  codeHint?: { file?: string; line?: number; method?: string; exType?: string; service?: string; operation?: string };
}

// One streamed event from the chat SSE. `step` = a tool the model
// called (render as a progress chip); `delta` = a live answer token
// chunk (v0.8.404, guided path only — append into the pending bubble);
// `answer` = final prose (REPLACES any streamed deltas — it is the
// source of truth, so old backends that never send delta and new
// backends falling back to buffered both render identically);
// `error` = failure; `done` = stream closed.
// exchangeId (v0.8.399) — server-minted correlation key for the
// thumbs up/down feedback POST; optional for rolling-deploy safety
// (an old backend's answer events lack it → thumbs row just hides).
// RagSource (v0.8.438) — RAG cevabının kaynak atfı: doküman adı +
// chunk sırası (+ url kaynağında sayfa adresi).
export interface RagSource {
  doc: string;
  ref?: string;
  chunk: number;
  score: number;
  /** v0.10.1127 — sunucunun hedef başına tekilleştirdiği çip etiketi ("Kaynak 1"); eski cevaplarda yok. */
  label?: string;
  /** v0.10.1127 — birleşen parçaların bölüm numaraları (ipucu "§1, §3"). */
  sections?: number[];
  /** v0.10.1170 — kaynak türü rozeti; eski cevaplarda yok. */
  kind?: 'upload' | 'wiki' | 'url';
}

// ChatAnswerLink (v0.9.419) — guided cevabın altındaki derin-link çipi;
// sunucu rotadan deterministik üretir (LLM biçimlemesine güvenilmez).
export interface ChatAnswerLink { label: string; href: string }

/**
 * AIAnswerLink — sunucunun bir AI cevabına iliştirdiği link (v0.10.77).
 *
 * `guidedAnswerLink`in wire karşılığı. ChatAnswerLink'ten farkı `id`:
 * kimlik-avlayan üreticiler (request_id köprüsü) linkin türediği HAM
 * kimliği de gönderiyor ve arayüz onu cevap METNİNDE bulup satır içi
 * link olarak sarıyor (v0.10.35).
 */
export interface AIAnswerLink {
  label: string;
  href: string;
  /** Linkin türediği ham kimlik; yalnız kimlik-avlayan üreticiler doldurur. */
  id?: string;
}

/**
 * ExplainAnswerBase — HER ✨ Explain yanıtının ortak gövdesi (v0.10.77).
 *
 * ⚠ `links` buraya yazılmadan önce her çağrı yerinde `as { links?… }`
 * cast'iyle okunuyordu (CopilotExplain.tsx'te DÖRT kez). Cast, tipin
 * yalan söylemesine izin veriyor: sunucu alanı kaldırsa ya da adını
 * değiştirse tsc hiçbir şey söylemez ve satır içi linkler sessizce
 * kaybolurdu — tam olarak v0.10.35'te düzeltilen kusurun geri gelmesi.
 *
 * Sunucu tarafında `links`i deliverExplain HER yüzeye ekliyor, o yüzden
 * tek bir taban tip doğru şekil.
 */
export interface ExplainAnswerBase {
  explanation: string;
  exchangeId?: string;
  links?: AIAnswerLink[];
  /** v0.10.83 — cevap sunucu önbelleğinden geldi (LLM çağrılmadı). */
  cached?: boolean;
  /** İsabette: cevabın ÜRETİLDİĞİ an (ms) — arayüz yaş gösterir. */
  cachedAtMs?: number;
}

// ChatTurn (v0.9.479) — ekranda çizilen bir sohbet turu: wire shape'i
// (ChatMessage) + yalnız UI'ın bildiği alanlar. İKİ yüzey paylaşır —
// global CoSRE penceresi (CopilotChat) ve AI çekmecesi içindeki sohbet
// (AIDrawer) — bu yüzden bileşen dosyasında değil burada yaşar.
export type ChatBlockType = 'text' | 'table' | 'chart' | 'trace_list' | 'link' | 'action' | 'evidence' | 'operation' | 'service_report' | 'topology' // v0.10.1388 — topology
  | 'charts_signals' | 'log_spike' // v0.10.1407 — açıklama turunun kanıt kartları (ChartsSignalsCard / LogSpikeCard)
  | 'metric_panel' // v0.10.1435 — panel açıklaması (MetricPanelCard)
  | 'trace_evidence' // v0.10.2480 — trace açıklamasının kanıtı (TraceNarrativeBody)
  | 'exception' | 'trace' | 'logs' | 'anomaly'; // v0.10.2360 — S3 kanıt blokları (çizici S5)
// ChatOperationPayload — operasyon adı ön-getirmesinin kartı (internal/api/
// chat_operation_prefetch.go opPrefetch). measured=false → RED ölçülemedi.
export interface ChatOperationRED { calls: number; errors: number; p99Ms: number; measured: boolean }
export interface ChatOperationPayload {
  operation: string;
  matchKind: string;
  services?: string[];
  functionCodes?: string[];
  rangeS: number;
  current: ChatOperationRED;
  previous: ChatOperationRED;
  /** v0.10.2213 — startTime (ns) / rootName: kartın tek trace tablosu. */
  traces: Array<{ traceId: string; service: string; durationMs: number; error: boolean; startTime?: number; rootName?: string }> | null;
  oracleErrors: Array<{ code: string; count: number; sample: string; channel?: string }> | null;
  tracesHref: string;
  /** v0.10.1331 — operasyonun Exceptions grupları (yok = bakılmadı). */
  exceptions?: ChatOperationExceptions;
  // ── v0.10.1343 — endpoint hedefi (chat_endpoint_prefetch.go); endpoint dışı operasyonda yok.
  route?: string;
  method?: string;
  /** /endpoint?service=&path=&range= — yalnız isSafeAppPath ise çizilir. */
  endpointHref?: string;
  /** endpoint span'lerindeki exception tipleri (yok = bakılmadı ya da boş). */
  endpointExceptions?: ChatOperationEndpointException[];
  /** endpoint exception okuması başarısız (OKUNAMADI ≠ yok). */
  endpointExceptionsError?: string;
  /** endpoint exception'larına bakıldı (boş liste sunucuda düşer; "yok" ≠ "bakılmadı"). */
  endpointExceptionsChecked?: boolean;
  /** ≥3× kuralıyla geri planda kalan servisler. */
  alternatives?: ChatOperationAlternative[];
  /** v0.10.1783 — v2 endpoint turunda RED değişiminin deterministik cümlesi (Go endpointDeltaTR); cevabın üstünde çizilir. */
  deltaText?: string;
}
/** v0.10.1343 — Go opEndpointException. */
export interface ChatOperationEndpointException { type: string; message?: string; count: number; lastSeenNs: number; href: string }
/** v0.10.1343 — Go opAlternative. */
export interface ChatOperationAlternative { service: string; op: string; calls: number }
/** v0.10.1331 — Go exceptionGroupsEvidence (internal/api/chat_exception_groups.go). */
export interface ChatOperationExceptions {
  groups: ChatOperationException[] | null;
  more?: number;
  moreAtMin?: boolean;
  error?: string;
  lookbackS: number;
}
/** v0.10.1331 — Go exGroupLine. */
export interface ChatOperationException {
  fingerprint: string;
  type: string;
  message: string;
  service?: string;
  state: string;
  priority?: string;
  priorityReason?: string;
  oracle: boolean;
  code?: string;
  operation?: string;
  hourKnown: boolean;
  lastHour: number;
  prevHour: number;
  occurrences: number;
  firstSeen: number;
  lastSeen: number;
  services?: string[];
  serviceCount?: number;
  sampleTraceIds?: string[];
  sample?: string;
  href: string;
  explainHref: string;
}
/** v0.10.1337 — servis raporu operasyon satırı (Go reportOp; errorRate yüzde, ratio 0 = kıyas yok). */
export interface ChatServiceReportOp { name: string; calls: number; errors: number; errorRate: number; p99Ms: number; priorP99Ms?: number; ratio?: number; hasPrior: boolean }
/** v0.10.1337 — kırılan trace'in log satırı (Go reportLogLine; ts unix ns). */
export interface ChatServiceReportLog { ts: number; severity: string; service: string; body: string }
/** v0.10.1337 — Go traceDrillView: bir trace kırılımı + o trace'in logları. */
export interface ChatServiceReportDrill {
  traceId: string;
  label: string;
  source?: string;
  ok: boolean;
  text: string;
  span?: string;
  kind?: string;
  target?: string;
  path?: string;
  service?: string;
  selfMs?: number;
  wallMs?: number;
  sharePct?: number;
  httpCode?: number;
  error?: string;
  baseP50Ms?: number;
  /** ok | empty | no_store | error | none — "depo yok" / "OKUNAMADI" / "log yok" ayrı. */
  logsState: string;
  logs: ChatServiceReportLog[] | null;
}
/** v0.10.1337 — `service_report` bloğu (internal/api/copilot_service_report.go serviceReportPayload). */
export interface ChatServiceReportPayload {
  service: string;
  env?: string;
  rangeS: number;
  verdict: string;
  reasons: string[] | null;
  red?: { spans: number; errorRate: number; p99Ms: number; baseErrorRate: number; baseP99Ms: number; unavailable?: string };
  ops: { slow: ChatServiceReportOp[] | null; erroring: ChatServiceReportOp[] | null; err?: string };
  exceptions: ChatOperationException[] | null;
  exceptionsError?: string;
  drills: ChatServiceReportDrill[] | null;
  logBackend?: string;
  links: ChatAnswerLink[] | null;
  /** v0.10.1415 — VictoriaMetrics HTTP grafikleri (throughput · yanıt süresi · 5xx); kart özetten hemen sonra çizer. */
  httpCharts?: ChatServiceReportHTTPChart[] | null;
  /** v0.10.1415 — grafik çizilmediyse gerekçe (VM yok / histogram yok / servis serisi yok / okunamadı). */
  httpChartsNote?: string;
}
/** v0.10.1415 — servis raporu kartının VM HTTP grafiği (service_vm_red_charts.go serviceReportHTTPChart). */
export interface ChatServiceReportHTTPChart extends ChatEvidenceChartPayload {
  /** rate | latency | 5xx */
  kind: string;
  unit: string;
  /** VictoriaMetrics'e giden PromQL ("PromQL kopyala"). */
  query: string;
}
/**
 * v0.10.1388 — `topology` bloğu (internal/api/copilot_service_topology.go
 * topologyBlockPayload): CoSRE servis topolojisi (scope 'neighborhood',
 * topology_edges_5m) ya da örnek trace topolojisi (scope 'trace', tek trace'in
 * span ağacı). Düğüm/kenar Service Map tipleri (GraphNode / GraphEdge).
 */
export interface ChatTopologyPayload {
  focus: string;
  scope: 'neighborhood' | 'trace';
  /** 1 | 2 (neighborhood); trace kipinde 0. */
  hops: number;
  window: { fromNs: number; toNs: number };
  rangeS: number;
  nodes: GraphNode[];
  edges: GraphEdge[];
  /** Topology sekmesi (pencereli) — yalnız isSafeAppPath ise çizilir. */
  deepLink: string;
  traceId?: string;
  traceHref?: string;
  operation?: string;
  /** dışarıda bırakılanlar (0 = kesilmedi). Trace kipi: ≤15 düğüm / ≤30 kenar
   *  bütçesi. v0.10.1392 — servis komşuluğu: Topology sekmesinin sütun tavanı
   *  (MAX_PER_COL); callers/callees = "+N more" altına inen çağıran/bağımlılık. */
  truncated: { nodes: number; edges: number; callers?: number; callees?: number };
  errorsOnly?: boolean;
  note?: string;
}
/** chart bloğunun gövdesi — components/cosreChartSpec.ts CosreChartSpec ile aynı alanlar (Go guidedChartSpec). */
export interface CosreChartSpecLike { title?: string; service: string; operation?: string; agg: string; unit?: string; rangeS?: number; groupBy?: string; fromNs?: number; toNs?: number; compare?: { kind?: string; shiftS: number }; source?: 'span' | 'metric' | 'route' | 'error_rate';
  /** 2026-12-19 — source 'error_rate': gömülü hata oranı grafiği (api/chat_error_rate_chart.go). */
  points?: { time: number; value: number }[]; baseline?: { time: number; value: number }[]; current?: number; baselineValue?: number; deltaPt?: number; href?: string; stepS?: number; allEnvs?: boolean; spanHalfS?: number; unequal?: boolean;
  /** v0.10.1738 — source 'route': rota RED grafiği (GET /api/cosre/v2/route-red); src okunan kaynağın etiketi. */
  route?: string; method?: string; env?: string; src?: 'VM' | 'CH' }

/** v0.10.1738 — tek çizgi (lejant adı + nokta, zaman unix ns). */
export interface CosreRouteREDLine { name: string; points: { time: number; value: number }[] }

/** v0.10.1738 — GET /api/cosre/v2/route-red (api cosre_route_red.go). */
export interface CosreRouteRED {
  source: 'VM' | 'CH';
  stepS: number;
  /** "toplam" + "5xx" req/s. */
  throughput: CosreRouteREDLine[] | null;
  /** "p50" + "p95" ms. */
  latency: CosreRouteREDLine[] | null;
  notes?: string[];
  /** Çizilemez gerekçesi (VM'de rota etiketi yok, gRPC ailesi…). */
  skip?: string;
}
export interface ChatTypedBlock { id: string; type: ChatBlockType; seq: number; final: boolean; payload: unknown }
// ChatTraceListPayload — v0.10.688: `trace_list` bloğu (internal/api/
// endpoint_traces.go traceListPayload). Deterministik trace tablosu (D6):
// satır = trace linki, deepLink aynı süzgeçle /traces, truncated = limit dolu.
export interface ChatTraceListRow { traceId: string; startTime: number; serviceName: string; rootName: string; durationMs: number; spanCount: number; hasError: boolean }
export interface ChatTraceListPayload { query: string; window: { fromNs: number; toNs: number }; traces: ChatTraceListRow[]; deepLink: string; truncated: boolean; /** v0.10.1272 — kanıt çipine bağlı liste (çipin altında açılır). */ evidenceRef?: string }

// ProblemInsight — GET /api/problems/{id}/insight (v0.10.562, internal/api/problem_insight.go):
// deterministik insight şeridi; hücre bilinmiyorsa null (şerit "—" basar).
export interface ProblemInsight {
  /** Okunamayan bölümler: hypothesis | anomalies | similar. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  problemId: string;
  service: string;
  kind: string;
  status: string;
  startedAt: number;
  hypothesisComputed: boolean;
  topSuspect?: string;
  confidence?: number;
  firstAnomaly: { at: number; kind: string; service: string } | null;
  rollout: { workload: string; version: string; timeUnixNs: number; cluster?: string; namespace?: string; matchedBy?: string; band?: string; deltaS: number } | null;
  similar: { count: number; lastId: string; lastResolvedAt: number; lastDurationS: number; lastAssignee?: string } | null;
  note: string;
}

// AIChatRetention — /api/ai/chat-retention (v0.10.561): sohbet arşivi saklama; days 0 = süpürme kapalı.
/** CoSRE kişi başı sohbet turu sınırı (Go chstore.AITurnLimits; 0 = varsayılan). */
export interface AITurnLimits {
  perHour: number;
  perDay: number;
  disabled?: boolean;
  exemptAdmins?: boolean;
  updatedBy?: string;
  updatedAt?: string;
}
export interface AIChatRetention { days: number }

/** v0.10.2430 — upstream-sampling weight rules (Go chstore.IngestSampling). */
export interface SamplingRule {
  name: string;
  attr?: string;
  value?: string;
  status?: '' | 'error';
  traceError?: boolean;
  /** tail_sampling probabilistic bucket: percentage, salt, in/out. */
  hashPercent?: number;
  hashSalt?: string;
  hashBucket?: 'in' | 'out';
  weight: number;
}
export interface IngestSampling {
  mode: 'off' | 'shadow' | 'on';
  defaultWeight: number;
  honorTracestate?: boolean;
  honorAttributes?: boolean;
  rules: SamplingRule[];
  updatedBy?: string;
  updatedAt?: string;
}
export interface IngestSamplingStatus {
  settings: IngestSampling;
  columnStored: boolean;
  pod: { host: string; ingestRole: boolean; tally: { source: string; weight: number; spans: number }[]; overflow: number };
}
export interface IngestSamplingStored { windowS: number; rows: { weight: number; spans: number }[] }
// IngestSamplingRuleShadow — /api/admin/ingest-sampling/rule-shadow (v0.10.2441).
// Go: api.ingestSamplingRuleShadowResponse / chstore.RuleShadowState.
export interface SamplingShadowModel { errWeight: number; okWeight: number; basis: string }
export interface RuleShadowRow {
  family: 'alert' | 'anomaly'; ruleId: string; name?: string; metric: string; comparator?: string;
  threshold: number; retune: number; evals: number; todayFires: number; weightedFires: number;
  todayOnly: number; weightedOnly: number; lastService?: string; lastToday: number; lastWeighted: number;
}
export interface RuleRetuneHint { ruleId: string; name: string; metric: string; comparator: string; threshold: number; retune: number; note: string }
// v0.10.2457 — span-count floors under the same two-class model (chstore.CountFloorHint).
export interface CountFloorHint { id: string; name: string; floor: number; healthy: number; failing: number; weightedRead: boolean; note: string }
export interface IngestSamplingRuleShadow {
  mode: 'off' | 'shadow' | 'on'; modelOk: boolean; model: SamplingShadowModel;
  state: { since: string; updatedAt: string; model: SamplingShadowModel; rows: RuleShadowRow[]; overflow?: number };
  hints: RuleRetuneHint[];
  floors?: CountFloorHint[];
}
// AIGeneralQuestions — /api/ai/general-questions (v0.10.1458): konu dışı sorulara
// kısa genel cevap anahtarı; blob yokken allow=true. Go: chstore.AIGeneralQuestions.
export interface AIGeneralQuestions {
  allow: boolean;
  /** v0.10.1553 — CoSRE kaynak keşfi; yok/undefined = açık. */
  sourceDiscovery?: boolean;
  updatedBy?: string;
  updatedAt?: string; // RFC3339
}

// ChatEvidence — v0.10.558: guided kök-neden rotasının yapısal kanıt bloğu
// (internal/api/copilot_guided.go guidedEvidencePayload, v0.10.557). Listeler
// sunucuda tavanlı (problems ≤5, changes ≤8, logPatterns ≤5).
export interface ChatEvidenceRED { spans: number; rate: number; errorRate: number; p95Ms: number; p99Ms: number }
export interface ChatEvidence {
  question: string;
  service: string;
  rangeS: number;
  /** Geçmiş pencerenin saatleri (sunucu yazar); yoksa pencere canlıdır. */
  window?: string;
  // v0.10.944 — okunamayan pencere sıfır ölçüm olarak gelmez: current/baseline
  // yoksa *Unavailable hata sınıfını taşır (timeout / unreachable …).
  red?: { current?: ChatEvidenceRED; baseline?: ChatEvidenceRED; currentUnavailable?: string; baselineUnavailable?: string };
  problems: Array<{ id: string; ruleName: string; severity: string; status: string; startedAt: number; metric: string; value: number; threshold: number; topSuspect?: string; confidence?: number }>;
  changes: Array<{ source: string; timeUnixNs: number; workload?: string; service?: string; version?: string; status?: string; namespace?: string }>;
  logPatterns: Array<{ pattern: string; kind: string; currentCount: number; baselineCount: number; ratio: number; service: string }>;
  verdict: string;
}

export interface ChatTurn extends ChatMessage {
  /** v0.10.541 — tipli bloklar (seq sıralı, id tekil). v0.10.1444 — arşive istemci yazmaz; Geçmiş'te sunucu doldurur (ChatMessage.blocks). */
  blocks?: ChatTypedBlock[];
  /**
   * v0.10.1444 — Geçmiş'ten geri yüklenen asistan turunun kimliği. `exchangeId`
   * BİLEREK boş kalır (👍/👎, sinyal ve kanıt duyurusu canlı-tur sözleşmesi);
   * bu alan yalnız yeniden kaydetmede kimliği korur + arşiv notu / dashboard
   * köprüsü içindir.
   */
  archiveExchangeId?: string;
  /**
   * v0.10.1444 — cevabın `turnId`si: önbellek isabetinde `exchangeId` saklanan
   * üretimin kimliği, turnId bu turun kendi kimliği (blok zarfı ona yazılır).
   * Arşive turnId ?? exchangeId gider.
   */
  turnId?: string;
  steps?: string[];
  // v0.9.1181 (Faz 4.3) — çiplerin arkasındaki kanıt. `steps` (etiketler)
  // AYRI kalıyor ve bilerek: arşivden geri yüklenen turlar detay taşımaz
  // (chatPersist yalnız {role,text} saklar), dolayısıyla çip TIKLANABİLİR
  // olup olmadığını bu alanın varlığından öğrenir. Tek diziye katsaydım
  // geri yüklenen bir konuşmada boş bir "veriyi göster" affordance'ı
  // kalırdı — ölü affordance (v0.9.592 dersi).
  stepDetails?: ChatStepDetail[];
  pending?: boolean;
  /** v0.10.2333 (CoSRE v2, F1) — akan turun geçici ara durum cümlesi
   *  (transient data-status); yalnız metin gelmeden "Düşünüyor…" yerine. */
  statusLine?: string;
  error?: string;
  /**
   * v0.10.23 — kullanıcı akışı DURDURDU. `error` DEĞİL, bilerek: bu bir
   * arıza değil, operatörün kararı; kırmızı bir hata balonu ona "bir şey
   * bozuldu" derdi. Akan metin korunuyor (bkz. chatAbort.ts), bayrak
   * yalnız "cevap yarım" bilgisini taşıyor.
   */
  stopped?: boolean;
  exchangeId?: string;
  /** v0.10.1150 — cevap "Derin düşün" açıkken istendi (adım satırında rozet). Arşiv taşımaz. */
  deep?: boolean;
  sources?: RagSource[];
  // v0.9.411 — sunucunun rotadan türettiği konuya-duyarlı takip
  // önerileri; varsa statik liste yerine bunlar çizilir.
  suggestions?: string[];
  /** v0.10.1291 — araç sonuçlarından KURALLA türeyen takip çipleri (kapsamlı); varsa suggestions yerine. Arşiv taşımaz. */
  followups?: ChatFollowup[];
  // v0.9.419 — rotadan türetilen derin-link çipleri.
  links?: ChatAnswerLink[];
  /**
   * v0.10.1137 — sunucunun "kaynakta gerçekten vardı" dediği bağlantılar
   * (modele verilen wiki/doküman bağlamındaki URL'ler + çip/kaynak href'leri +
   * aynı-köken yollar). Cevap metnindeki dış link YALNIZ buradaysa ya da host'u
   * kaynak/çip host'uysa tıklanır (components/ai/chatLinks.ts). Arşiv taşımaz.
   */
  allowedLinks?: string[];
  /**
   * v0.10.1138 — kullanıcı turunun yapısal kapsamı ve /komutu (gönderimde
   * composer'dan çözülür; yeniden üret/düzenle aynı kapsamı yeniden yollar).
   * Arşiv taşımaz: geri yüklenen metin anmaları zaten içerir.
   */
  scope?: ChatScope;
  command?: ChatCommand;
  /**
   * v0.10.1138 — "↻ Yeniden üret" ile yerine yenisi gelen ÖNCEKİ cevaplar
   * (eskiden yeniye). Ekranda "önceki cevap (1/2)" geçişi; geri bildirim her
   * cevabın KENDİ exchangeId'sine yazılır (çift sayım yok). Arşiv yalnız
   * görünen cevabı saklar.
   */
  alternatives?: ChatTurn[];
  /**
   * v0.10.1384 — büyük parça VARIŞI (tüm cevap tek seferde ya da ≥240
   * karakterlik delta): `at` = Date.now(), `from` = o ana dek ekranda olan
   * önek uzunluğu. Yalnız CANLI turda yazılır (useChatThread); arşivden geri
   * yüklenen / devralınan tur taşımaz → yazma efekti yalnız canlı cevapta
   * (components/ai/revealSchedule.ts, useTypewriter.ts).
   */
  arrivedAt?: ChatArrival;
  /**
   * v0.10.1400 — kullanıcı turunun yapısal açıklama niyeti (yeniden dene /
   * yeniden üret aynı niyeti yeniden yollar). Arşiv taşımaz.
   */
  explainAsk?: ChatExplainAsk;
  /** v0.10.1405 — kullanıcı turunun sabit penceresi (ChatSendWindow); arşiv taşımaz. */
  window?: ChatSendWindow;
  /**
   * v0.10.1656 (CoSRE v2 B3) — araştırma bütçesi (v2 `data-budget`; lib/cosre/
   * toChatTurn). Adım açılırının başlığında özet + "bütçe doldu" rozeti.
   * v1 akışı doldurmaz; arşiv taşımaz.
   */
  budget?: CosreStepBudget;
}

/** CoSRE v2 araç seti dilim 1 — `data-tool-result.data.kind` kapalı kümesi
 *  (Go uistream.ToolResultKinds; lib/cosre/protocol.ts TOOL_RESULT_KINDS). */
export type CosreToolResultKind = 'text' | 'evidence' | 'error' | 'skipped';

/** CoSRE v2 araç seti dilim 1 — `data-tool-result{id:"s<i>"}` (≤ 2 KB; Go
 *  internal/cosre/uistream/tool_result.go). Bilinmeyen kind ayrıştırılmaz. */
export interface CosreToolResult {
  /** toolCallId ile aynı `s<i>`. */
  id: string;
  kind: CosreToolResultKind;
  tool?: string;
  ok: boolean;
  page_url?: string;
  duration_ms?: number;
  bytes?: number;
  truncated?: boolean;
  /** text / error: önizleme (arşivde yok — sunucu kompakt tutar). */
  text?: string;
  /** skipped: yürütülmeme nedeni. */
  reason?: string;
  /** evidence: kanıt zarfının özeti. */
  source?: string;
  query?: string;
  query_kind?: string;
  rows?: number;
  series?: number;
  hop?: string;
  env?: string;
  cluster?: string;
  window?: unknown;
  evidence_count?: number;
}

/** CoSRE v2 araç seti dilim 1 — `data-stop.data.reason` kapalı kümesi (Go uistream.StopReasons). */
export type CosreStopReason =
  | 'stop' | 'round_cap' | 'call_cap' | 'cancelled' | 'deadline' | 'approval_pending' | 'error' | 'token_budget';

/** CoSRE v2 araç seti dilim 1 — `data-stop`: döngünün neden durduğu (her çıkışta). */
export interface CosreStop {
  reason: CosreStopReason;
  calls: number;
  rounds: number;
  elapsed_ms: number;
  /** v0.10.2480 — bütçeden düşmeyen çağrı (kayıttan / aynı tur önbelleği); calls yalnız harcanan. */
  free?: number;
}

/** CoSRE v2 araç seti dilim 2 — `data-scope.data.reason` kapalı kümesi (Go uistream.ScopeReasons).
 *  'team' = kapsamlı; gerisi unscoped (sessiz genişleme yok, rozet gösterilir).
 *  v0.10.2471 — 'pattern' = kapsamlı: servis adı kalıbının kümesi ("harvester-*"). */
export type CosreScopeReason =
  | 'team' | 'no_identity' | 'no_team' | 'no_services' | 'disabled' | 'escape' | 'error' | 'pattern';

/** CoSRE v2 araç seti dilim 2 — `data-scope`: alışverişin kullanıcı kapsamı
 *  (users.team → ownerTeam VEYA sreTeam servisleri). services ≤ 20 ad; count tamamı. */
/** v0.10.2325 — `data-state` (Go api chatStateWire): CoSRE v2 konuşma durumunun
 *  kapsamı; defter değerleri yok. İstemci Redis'siz kurulum için context.state
 *  olarak geri yollar. */
export interface CosreConvState {
  service?: string;
  services?: string[];
  env?: string;
  cluster?: string;
  window?: { rangeS: number; toMs?: number; label?: string; explicit?: boolean };
  channelCode?: string;
  functionCode?: string;
  problem?: string;
  trace?: string;
  operation?: string;
  /** v0.10.2356 (investigation-design S2, karar 12) — aramanın istemci IP'si (tam adres ya da IPv4 öneki). */
  clientIp?: string;
  /** Konuşmanın takımı; sunucu yankıdan geri okur (internal/api/chat_team_state.go). */
  team?: string;
  teamOwn?: boolean;
  teamPick?: string;
  myTeam?: string;
  address?: 'sen' | 'siz';
  offer?: { kind: string; label?: string; at?: number; rangeS?: number; toMs?: number };
  updatedAt: number;
}

export interface CosreScope {
  unscoped: boolean;
  reason: CosreScopeReason;
  count: number;
  team?: string;
  /** v0.10.2471 — reason 'pattern': kalıbın glob yazımı ("harvester-*"). */
  pattern?: string;
  services?: string[];
  trimmed?: number;
  /** v0.10.1725 — sunucu "Takımını seç" kartını istiyor (no_team + takım biçimli soru). */
  teamPick?: boolean;
}

/** v0.10.1737 — CoSRE v2 "Endpoint seç" kartının satırı (data-pick items[]). */
export interface CosreEndpointPickItem {
  /** http_route ("/v1/orders/{id}"); fiil biliniyorsa "POST /v1/orders". */
  route: string;
  rps: number;
  p95Ms: number;
  /** Hata yüzdesi (0–100). */
  errPct: number;
}

/** v0.10.1737 — data-pick yükü (kind=endpoint; api chat_endpoint_pick.go). */
export interface CosreEndpointPick {
  kind: 'endpoint';
  service: string;
  env?: string;
  rangeS: number;
  /** Servisin pencerede trafikli endpoint sayısı. */
  total: number;
  /** total sıralama evreninin tavanına takıldı ("200+"). */
  capped?: boolean;
  /** Hata % sonra p95'e göre sıralı ilk satırlar (kart aramasızken). */
  items: CosreEndpointPickItem[];
}

/** v0.10.2102 — data-question kind kapalı kümesi (Go uistream.QuestionKinds). */
export type CosreQuestionKind = 'source' | 'doc_or_entity' | 'trace_synth' | 'entity_pick' | 'slot' | 'code_offer' | 'code_target'; // v0.10.2139 entity_pick; v0.10.2332 slot; v0.10.2540 code_offer; v0.10.2542 code_target

/** v0.10.2102 — CoSRE v2 kapalı netleştirme sorusu (data-question; api chat_question.go).
 *  text = akıştaki düz metin sorunun aynısı; options ≤3, id = sunucunun cevap sınıfı. */
export interface CosreQuestion {
  kind: CosreQuestionKind;
  text: string;
  options: { id: string; label: string }[];
  allowFree: boolean;
  /** v0.10.2104 (D5) — arşivden: seçilen seçeneğin kimliği (pasif kartın işareti). */
  chosen?: string;
  /** v0.10.2540 — kartın öznesi (code_offer: servis adı; katalogdaki {service}). */
  subject?: string;
  /** v0.10.2542 — code_target: kartta gösterilmeyen aday sayısı ("+N daha"). */
  more?: number;
}

/** v0.10.2101 — CoSRE v2 kısa özet + link kartı: data-links'in opsiyonel
 *  title/summary alanları (api chat_summary_card.go, deterministik; ≤3 iç link). */
export interface CosreLinkCard {
  title: string;
  summary: string;
  links: ChatAnswerLink[];
}

/** GET /api/copilot/scope-names?kind=team — services[i] names[i]'nin servis sayısı (v0.10.1725). */
export interface CopilotScopeNames {
  names: string[];
  services?: number[];
}

/** CoSRE v2 araç seti dilim 2 — system_settings `ai.userScope` (GET /api/ai/user-scope; PUT admin). */
export interface AIUserScopeSetting {
  enabled: boolean;
}

/** CoSRE v2 araç seti dilim 4 — system_settings `ai.loopBudget`; 0 = koddaki sabit (ayar yalnız daraltır). */
export interface AILoopBudget {
  maxCalls: number;
  maxRounds: number;
  /** 0 = token tavanı kapalı. */
  maxTokens: number;
  maxSeconds: number;
  toolTextBytes: number;
  /** QA 2026-12-19 — değer bu sürümden sonra yazıldı: varsayılanın üstü yükseltme sayılır (bayraksız eski değer yalnız daraltır). */
  toolTextRaise?: boolean;
  updatedBy?: string;
  updatedAt?: string;
}

/** GET /api/ai/loop-budget — kayıtlı ayar + tavanlar (Derin kapalı; maxTokens 0 = sabit yok). */
export interface AILoopBudgetResponse {
  setting: AILoopBudget;
  ceilings: Pick<AILoopBudget, 'maxCalls' | 'maxRounds' | 'maxTokens' | 'maxSeconds' | 'toolTextBytes'> & {
    /** QA 2026-12-19 — admin yükseltmesinin sert tavanı (≤64 KiB, pencerenin ≈1/16'sı) */
    toolTextBytesMax: number;
    /** ayar uygulanmış yürürlükteki araç metni tavanı */
    toolTextBytesEffective: number;
    /** araçların kendi alan tavanlarının çarpanı (en çok 8) */
    toolScale: number;
  };
}

/** PUT /api/ai/loop-budget — gönderilmeyen alan mevcut değeri korur. */
export type AILoopBudgetPut = Partial<Pick<AILoopBudget, 'maxCalls' | 'maxRounds' | 'maxTokens' | 'maxSeconds' | 'toolTextBytes'>>;

/** CoSRE Login Briefing Faz 1 — kalem kimliği (Go internal/cosre/briefing ItemOrder; kart sırası). */
export type CosreBriefingItem = 'red' | 'client' | 'exception' | 'log' | 'oracle' | 'problem' | 'rollout';

/** briefing.Finding — tek kanıt satırı; sayılar okumadan aynen (LLM'den geçmez). */
export interface CosreBriefingFinding {
  item: CosreBriefingItem;
  kind: string;
  service?: string;
  label?: string;
  now: number;
  prev: number;
  unit?: string;
  score: number;
  text: string;
  page_url: string;
  /** v0.10.1718 — 'fleet' = takım dışı filo bulgusu (Q6 çözülmemiş Oracle öznesi). */
  scope?: 'fleet';
  /** v0.10.1718 — örnek trace (32 hex; Oracle satırının üst bulgusu). */
  trace_id?: string;
}

/** briefing.Line — kalem başına bir satır; rows ≤ 3, total kalemdeki tüm bulgu. */
export interface CosreBriefingLine {
  item: CosreBriefingItem;
  text: string;
  page_url: string;
  total: number;
  rows: CosreBriefingFinding[];
  /** v0.10.1718 — 'fleet' = takım satırından ayrı filo satırı (Q6). */
  scope?: 'fleet';
}

/** briefing.Briefing — takım × env kartı (cosre_briefings.payload). */
export interface CosreBriefing {
  id: string;
  team: string;
  team_key: string;
  env: string;
  window_s: number;
  generated_at_ms: number;
  scope_hash: string;
  services: number;
  /** MaxTeamServices tavanı dışında kalan servis (Q12 "N servis dışarıda"). */
  trimmed: number;
  lines: CosreBriefingLine[];
  silence: boolean;
  summary: string;
  phrasing: 'template' | 'llm';
  /** Okunamayan kalemler — "yok" değil "okunamadı". */
  partial?: CosreBriefingItem[];
  /** Bu kurulumda / dilimde kaynağı olmayan kalemler. */
  skipped?: CosreBriefingItem[];
}

export type CosreBriefingStatus = 'ready' | 'pending' | 'disabled' | 'unscoped' | 'unavailable';

/** GET /api/cosre/v2/briefing · POST …/refresh (Go api/cosre_briefing.go briefingResponse). */
export interface CosreBriefingResponse {
  status: CosreBriefingStatus;
  reason?: string;
  /** unscoped → "Ekibin tanımlı değil — hangi takımdasın?" */
  line?: string;
  scope?: CosreScope;
  env: string;
  ttl_s: number;
  scope_changed?: boolean;
  briefing?: CosreBriefing;
}

/** v0.10.2324 — system_settings `cosre_conversation` (Go chstore.CosreConversation):
 *  state = konuşma durumu (A); style = üslup (B, v0.10.2331; varsayılan kapalı); verification off | shadow
 *  (v0.10.2327, E1 gölge doğrulayıcı, varsayılan shadow); v0.10.2339'dan beri enforce (E2, işaretleme). */
export interface CosreConversationSettings {
  state: boolean;
  style: boolean;
  verification: 'off' | 'shadow' | 'enforce';
  /** v0.10.2338 (D) — varsayılan kalıp açılış/kapanış listesine ek ifadeler (≤40, her biri ≤80 bayt). */
  bannedPhrases?: string[];
  /** v0.10.2353 (interaction-audit I5) — onaylı aksiyon kartı; varsayılan off. */
  interaction: 'off' | 'on';
  /** v0.10.2355 (investigation-design S1, karar 25) — kanıt alanı: off | shadow | on (varsayılan off). */
  evidence?: 'off' | 'shadow' | 'on';
  /** v0.10.2473 — araç turu ara durum cümlesi (style'dan ayrı; varsayılan açık, eski sunucu alanı göndermez). */
  statusLine?: boolean;
  /** v0.10.2480 — trace açıklaması biçimi: anlatim | bolumlu (v0.10.2456 şablonu); v0.10.2511 — zincir (varsayılan). */
  traceExplainStyle?: 'zincir' | 'anlatim' | 'bolumlu';
  /** v0.10.2491 — sohbet akışı: inline (varsayılan; araç grupları cevabın içinde) | block (tek adım bloğu). */
  flow?: 'inline' | 'block';
  /** v0.10.2493 (yakınsama audit'i C3) — araç açıklaması: v1 | v2 ("ne zaman / ne zaman değil"); v0.10.2494: yok = v2. */
  toolDescriptions?: 'v1' | 'v2';
  /** v0.10.2493 — C8 kanıt disiplini istem eki, C4 tıkanma ipucu, C5 saklanan sonuç, C6 eşzamanlı salt-okur araçlar; v0.10.2494: yok = AÇIK (false = kapalı). */
  evidenceRules?: boolean;
  stuckHint?: boolean;
  storedResults?: boolean;
  parallelTools?: boolean;
  /** v0.10.2494 (C7) — araç sonucu güvenilmez veri çitine sarılır; v0.10.2494: yok = AÇIK. */
  toolResultFence?: boolean;
  /** v0.10.2494 (C7) — dış MCP aracı salt-okur değilse onaya bağlı; yok = KAPALI. Liste: salt-okur sayılan önekli adlar. */
  externalToolApproval?: boolean;
  externalReadOnlyTools?: string[];
  /** v0.10.2494 (K14 a) — hata sinyali okunmadan neden söylenmesin ipucu (v0.10.2494: yok = AÇIK) ve eşiği (0..1, varsayılan 0.10). */
  errorSignalHint?: boolean;
  errorSignalThreshold?: number;
  /** v0.10.2499 — basit sınıflanan turda model turları düşünme kapalı (anahtarı olan profilde); yok = AÇIK. */
  fastThinking?: boolean;
  /** v0.10.2495 (loop-first audit dilim 1) — araç taşıma: v1 (varsayılan) | v2 (kesik / boş tur cevap sayılmaz). */
  toolTransport?: 'v1' | 'v2';
  /** v0.10.2497 (loop-first audit dilim 3) — döngü-önce tur kipinin kitlesi; yok = all (v0.10.2497 varsayılanı). `team` kitlesi loopFirstTeams listesindeki takımlardır (boş = kimse). */
  loopFirst?: 'off' | 'admin' | 'team' | 'all';
  loopFirstTeams?: string[];
  /** v0.10.2497 (loop-first audit dilim 4) — döngü-önce turun istem varyantı; v2 = en çok 10 kural + dört örnek diyalog. Yalnız döngü-önce turda okunur. */
  loopPrompt?: 'v1' | 'v2';
  /** v0.10.2503 — döngü-önce turun skill kipi; yok = server. server: sunucu skill'i seçer, model load_skill ile başka skill açabilir; model: yalnız load_skill; off: 12 araçlık katalog. */
  skillMode?: 'off' | 'server' | 'model';
  /** v0.10.2503 — döngü-önce cevabın altında sunucunun kuralla ürettiği en çok üç "sonraki adım" çipi; yok = AÇIK. */
  followUps?: boolean;
  /** v0.10.2535 — off | on anahtarları (Go chstore.CosreConversation; sunucu her zaman yazar, yok = on):
   *  argFill yuva çıkarma + kapsamdan doldurma, toolRetry yeniden denenebilir hatada tek tekrar,
   *  deadlineSummary süre dolunca modelsiz kanıt özeti, linkCheck cevaptaki uygulama içi link denetimi. */
  argFill?: 'off' | 'on';
  toolRetry?: 'off' | 'on';
  deadlineSummary?: 'off' | 'on';
  linkCheck?: 'off' | 'on';
  /** v0.10.2540 — kod inceleme teklifi (api chat_code_offer.go); yok = on. */
  codeOffer?: 'off' | 'on';
  /** v0.10.2564 — ayrıntı devri (api chat_detail_route.go); yok = on. Ekranda v0.10.2582'ten beri. */
  detailRoute?: 'off' | 'on';
  /** v0.10.2600 — trace takibi döngü-önce; alan yok = on. */
  loopFirstTraceFollowUp?: 'off' | 'on';
  /** Araç dizisi örnekleri (docs/cosre/tool-sequence-examples-spec.md dilim 1); yok = off. shadow: yalnız loop_stop künyesi, istem aynı. */
  toolExamples?: 'off' | 'shadow' | 'on';
  updatedBy?: string;
  updatedAt?: string;
}

/** v0.10.2353 — onaylı aksiyon kartı türleri (Go uistream.ActionKinds). */
export type CosreActionKind = 'share_link' | 'problem_note';

/** v0.10.2353 — kartın düzenlenebilir alanları (sunucu doldurur). */
export interface CosreActionFields {
  title: string;
  service?: string;
  window?: string;
  summary: string;
  evidence?: string[];
}

/** v0.10.2353 — data-action (api chat_action_card.go). */
export interface CosreActionCard {
  kind: CosreActionKind;
  token: string;
  exchangeId: string;
  expiresAt: number;
  label: string;
  fields: CosreActionFields;
  problemId?: string;
  cluster?: string;
  namespace?: string;
}

/** v0.10.2353 — data-action-result (POST /api/cosre/actions/confirm cevabı). */
export interface CosreActionResult {
  kind: CosreActionKind;
  status: 'done' | 'needs_save';
  link?: string;
  noteId?: string;
  exchangeId?: string;
}

/** v0.10.2363 (interaction-audit I1) — data-step adım sözleşmesi (Go api chat_step_contract.go). */
export type CosreStepState = 'running' | 'done' | 'failed' | 'skipped';
export type CosreStepSignal = 'metric' | 'trace' | 'log' | 'knowledge';
export interface CosreStepContract {
  id: string;
  order: number;
  title: string;
  state: CosreStepState;
  signal?: CosreStepSignal;
  result?: string;
  evidenceRef?: string;
  spent: { calls: number; rounds: number };
  tool?: string;
  /** I2 yönlendirmesinin adımı adlandırdığı imzalı jeton (Redis yoksa yok). */
  token?: string;
}

/** system_settings `cosre.briefing` (GET /api/ai/briefing her rol; PUT admin + audit). */
export interface CosreBriefingSettings {
  enabled: boolean;
  window_s: number;
  refresh_interval_s: number;
  ttl_s: number;
  envs: string[];
  llm_phrasing: boolean;
  thresholds: {
    err_rate_x: number;
    err_rate_min_pct: number;
    latency_x: number;
    traffic_drop_pct: number;
    min_spans: number;
    client_x: number;
    log_level_x: number;
    log_min_count: number;
    oracle_code_x: number;
    oracle_min_count: number;
    deploy_err_delta_pts: number;
  };
}

/** agent-core S5 — `data-approval{id:"a<i>"}`: onay bekleyen araç çağrısı
 *  (Go api/chat_approval_resume.go; eşli dynamic-tool parçası input-available). */
export interface CosreApproval {
  /** Eşli araç parçası (`s<i>`). */
  toolCallId: string;
  tool: string;
  /** HMAC tek-kullanım jetonu (cosre-approval). */
  token: string;
  argsDigest: string;
  /** Unix ms; geçince karar RET (zaman aşımı = ret). */
  expiresAt: number;
  /** Onayı isteyen alışveriş (jetonun `x`i). */
  exchangeId?: string;
}

/** agent-core S5 — devam isteğinin `approvals[]` kalemi (Go approvalAnswer). */
export interface CosreApprovalAnswer {
  stepId: string;
  tool: string;
  /** Çalışacak argüman (tool-input-available `input.args`, sunucu digest'i). */
  args: unknown;
  token: string;
  approved: boolean;
  exchangeId?: string;
  /** Asistan mesajındaki en büyük `s<i>` (devam kimlikleri çakışmasın). */
  stepBase?: number;
}

/** v0.10.1656 — `data-budget` (internal/cosre/uistream; Go chat döngüsü bütçesi). */
export interface CosreStepBudget {
  executed: number;
  maxCalls: number;
  roundsUsed: number;
  maxRounds: number;
  skipped: number;
  exhausted: boolean;
}

/** v0.10.1384 — yazma efekti varış damgası (ChatTurn.arrivedAt). */
export interface ChatArrival { at: number; from: number }

/** v0.10.1138 — composer @-anmalarının yapısal hâli (context.scope). */
export interface ChatScope {
  services?: string[];
  trace?: string;
  problem?: string;
  env?: string;
  team?: string;
  wiki?: boolean;
  /**
   * v0.10.1139 — services içinden YALNIZ biçimce eşleşen (tamamlamadan
   * seçilmemiş) adlar. Sunucu bilinmeyen biçim-eşleşmesini sessizce düşürür
   * ("@john.doe" sert "servis yok" cevabı almaz); yoksa her ad açık seçimdir.
   */
  shaped?: string[];
}
/** v0.10.1138 — mesaj başı eğik komutları (context.command). */
// CoSRE öğrenme Faz 3 — vaka hafızası (internal/chstore/incident_cases.go).
// Taslak olgu DEĞİLDİR; nihai alanları yalnız insan onayı doldurur.
export interface IncidentCase {
  caseId: string;
  source: 'problem' | 'exception';
  sourceId: string;
  title: string;
  service: string;
  severity?: string;
  openedAt: string;
  closedAt: string;
  errorCodes: string[] | null;
  functionCodes: string[] | null;
  channelCodes: string[] | null;
  errRateBefore: number;
  errRateDuring: number;
  p99BeforeMs: number;
  p99DuringMs: number;
  rateBefore: number;
  rateDuring: number;
  deployInWindow: boolean;
  deployVersion?: string;
  suggestedCause: string;
  suggestedSource?: string;
  finalCause: string;
  category: string;
  resolution: string;
  /** -1 bilinmiyor, 0 yanlış, 1 doğru (CoSRE önerisi nihai nedenle örtüştü mü). */
  cosreCorrect: number;
  correctNote?: string;
  status: 'draft' | 'confirmed';
  provenance: string;
  createdAt: string;
  confirmedBy?: string;
  confirmedAt: string;
}
export interface IncidentCaseLookup {
  case: IncidentCase | null;
  categories: string[];
}
// Problem "Kök neden" etiketi (GET/PUT /api/problems/{id}/root-cause-label).
// Go aynası: internal/api/problem_rootcause_label.go rootCauseLabel / rootCauseLabelResponse.
export interface RootCauseLabel {
  problemId: string;
  caseId: string;
  cause: string;
  category: string;
  culprit?: string;
  link?: string;
  resolution?: string;
  by?: string;
  /** unix ms — son yazım */
  at: number;
}
export interface RootCauseLabelResponse {
  label: RootCauseLabel | null;
  /** Taslak vakanın CoSRE önerisi (olgu değil). */
  suggested?: string;
  categories: string[];
}
export interface RootCauseLabelInput {
  cause: string;
  category: string;
  culprit: string;
  link: string;
  resolution: string;
}
// v0.10.1475 — /ai "Onay bekleyen vakalar" (GET /api/cases/pending). Go aynası:
// internal/api/cosre_cases_pending.go pendingCasesResponse / pendingCaseCounts.
export interface PendingCaseCounts {
  draftProblem: number;
  draftException: number;
  confirmedProblem: number;
  confirmedException: number;
  /** Onaylı problem vakalarından öneriyi aynen kabul ETMEYENLER (eval manşeti). */
  independentProblem: number;
  independentCapped?: boolean;
}
export type PendingCaseSource = 'problem' | 'exception' | 'all';
export interface PendingCasesPage {
  items: IncidentCase[];
  /** Süzgeçteki taslak sayısı (sayfalama). */
  total: number;
  counts: PendingCaseCounts;
  categories: string[];
  days: number;
  offset: number;
  limit: number;
  evalMinConfirmed: number;
}

// v0.10.1289 — CoSRE operatör kuralları ("bunu hatırla"). Go aynası:
// internal/ai/cosrerules Rule / Scope / Doc ve internal/api/cosre_rules.go
// cosreRulesResponse. Damgalar unix ns.
export type CosreRuleScopeKind = 'global' | 'service' | 'team';
export interface CosreRuleScope {
  kind: CosreRuleScopeKind;
  value?: string;
}
export interface CosreRule {
  id: string;
  text: string;
  scope: CosreRuleScope;
  author: string;
  authorEmail?: string;
  createdAt: number;
  updatedAt?: number;
  updatedBy?: string;
}
export interface CosreRulesLimits {
  maxRules: number;
  maxPerScope: number;
  minText: number;
  maxText: number;
}
/** GET /api/ai/rules */
export interface CosreRulesPayload {
  rules: CosreRule[];
  rev: number;
  limits: CosreRulesLimits;
}
/** POST/PUT/DELETE /api/ai/rules[/{id}] — yazımdan sonra güncel liste. */
export interface CosreRuleMutation {
  rule: CosreRule;
  rev: number;
  rules: CosreRule[];
}
export interface CosreRuleInput {
  text: string;
  scope: CosreRuleScope;
}

// CoSRE Faz E — ekip notları (hafıza). Go aynası: internal/ai/cosrememory
// Item / Source ve internal/api/cosre_memory.go. Damgalar unix ns.
export type CosreMemorySourceKind = 'correction' | 'rootcause' | 'manual';
export interface CosreMemorySource {
  kind: CosreMemorySourceKind;
  by?: string;
  byEmail?: string;
  at: number;
  conversationId?: string;
  exchangeId?: string;
  problemId?: string;
  displayId?: string;
}
export interface CosreMemoryItem {
  id: string;
  statement: string;
  scope: CosreRuleScope;
  source: CosreMemorySource;
  status: 'active' | 'retired';
  expiresAt?: number;
  updatedAt?: number;
  updatedBy?: string;
}
/** GET /api/ai/memory[?service=] */
export interface CosreMemoryPayload {
  items: CosreMemoryItem[];
  limits: { maxItems: number; minStatement: number; maxStatement: number; promptItems: number };
}
/** POST /api/ai/memory — yalnız correction | manual (rootcause etiket PUT'undan). */
export interface CosreMemoryCreate {
  statement: string;
  scope: CosreRuleScope;
  expiresAt?: number;
  source: { kind: 'correction' | 'manual'; conversationId?: string; exchangeId?: string };
}
/** PUT /api/ai/memory/{id} */
export interface CosreMemoryUpdate {
  statement: string;
  scope: CosreRuleScope;
  status: 'active' | 'retired';
  expiresAt: number;
}

// CoSRE öğrenme Faz 2 — istemcinin örtük sinyalleri (POST /api/ai/signal;
// internal/cosrelearn ClientSignalKinds). Türetilenler sunucuda hesaplanır.
export type CosreSignalKind = 'copy' | 'link_click' | 'evidence_click' | 'problem_note' | 'followup_click' // v0.10.1291 — takip çipi
  | 'evidence_relevant' | 'evidence_irrelevant' | 'note' // v0.10.1659 (CoSRE v2 B4) — kanıt başına ilgili/ilgisiz + mesaj notu (Go cosrelearn ClientSignalKinds)
  | 'suggestion_click' | 'suggestion_ignored'; // v0.10.2364 (interaction-audit §5, I4) — öneri çipi; ağırlık 0, etiket değil

/** v0.10.2364 (interaction-audit §6 I3) — data-suggestions çipi (Go api chatSuggestion).
 *  Niyet yalnız gösterim/sinyal içindir: tık sunucuya {id, token} yollar, sunucu niyeti jetondan yürütür. */
export interface CosreSuggestion {
  id: string;
  label: string;
  rule: string;
  intent: { tool: string; args: Record<string, string> };
  token: string;
}

/** v0.10.2364 — data-suggestions yükü. */
export interface CosreSuggestions {
  exchangeId?: string;
  chips: CosreSuggestion[];
}

/** v0.10.2368 (I2) — adım yönlendirmesinin yönergesi (Go redirectDirectives). */
export type CosreStepDirective = 'continue' | 'metric' | 'trace' | 'log' | 'skip' | 'summarize';

/** v0.10.2368 (I2) — istek gövdesi alanı `stepRedirect`: data-step jetonu + yönerge. */
export interface CosreStepRedirect {
  stepToken: string;
  directive: CosreStepDirective;
}

/** v0.10.2364 — çip tıkının istek gövdesi alanı (`suggestion`). */
export interface CosreSuggestionPick {
  id: string;
  token: string;
}

// GET /api/ai/quality — gece kalite puanı (internal/chstore/cosre_quality.go).
export interface CosreWorstAnswer {
  exchangeId: string;
  createdAt: string;
  tier: string;
  score: number;
  positives: number;
  negatives: number;
  reasons: string[];
  question: string;
  answer: string;
  userEmail?: string;
  page?: string;
  service?: string;
  problemId?: string;
  model?: string;
  tools: string[];
}
export interface CosreWorstTool {
  tool: string;
  calls: number;
  successRate: number;
  avgMs: number;
  p95Ms: number;
  rephraseRate: number;
  score: number;
  /** v0.10.2201 — yürütülmeyen çağrı sayısı (tekrar / kapsam / şema reddi); `calls`'a girmez. */
  skipped?: number;
}
// v0.10.1637 — trace açıklamasının "dış bağımlılık bekleme" satırını sunucu
// kaç kez ekledi / düzeltti (oran payda = kuralın uygulandığı açıklamalar).
export interface CosrePrefixStats {
  applied: number;
  added: number;
  corrected: number;
  addedRate: number;
  correctedRate: number;
}
export interface CosreQualityView {
  days: number;
  answers: CosreWorstAnswer[];
  tools: CosreWorstTool[];
  prefix?: CosrePrefixStats;
}

// v0.10.1464 — GET /api/ai/routing-report: haftalık yanlış-yönlendirme adayları
// (internal/api/ai_routing_report.go RoutingReport). Deterministik puan; 👎
// yalnız ikincil kolon (downvote), puana girmez.
export interface RoutingReportItem {
  exchangeId: string;
  conversationId?: string;
  turn?: number;
  createdAt: string;
  userEmail?: string;
  question: string;
  answer?: string;
  tier: string;
  route?: string;
  service?: string;
  page?: string;
  score: number;
  reasons: string[];
  downvote?: boolean;
}
export interface RoutingReportTier {
  tier: string;
  route?: string;
  turns: number;
  suspicious: number;
}
export interface RoutingReport {
  days: number;
  turns: number;
  suspicious: number;
  truncated: boolean;
  tiers: RoutingReportTier[];
  items: RoutingReportItem[];
  generatedAt: number;
}

// v0.10.2134 (router boşlukları D1) — GET /api/ai/router-gaps. kind: loop =
// serbest döngü, general = sınıflandırıcı none → genel cevap. Toplamlar
// penceredeki gerçek sayılar (liste en çok 50 grup). Go: chstore.RouterGap.
// v0.10.2465 — clarify = netleştirme kademesi turu (kaynak sorusu, LLM'siz).
export type RouterGapKind = 'loop' | 'general' | 'clarify';
export interface RouterGap {
  question: string;
  count: number;
  lastAt: number;
  users: number;
  kind: RouterGapKind;
  /** v0.10.2448 — soran kullanıcıların e-postaları (en çok 10; uç yalnız admin). */
  emails?: string[];
  /** v0.10.2448 — kaç tur önce «none» (genel) deyip sonra serbest döngüye düştü. */
  viaGeneral?: number;
}
export interface RouterGapsView {
  gaps: RouterGap[];
  days: number;
  totalFallbacks: number;
  totalGeneral: number;
  /** v0.10.2465 — netleştirme turları (kaynak sorusu); eski önbellek cevabında yok. */
  totalClarify?: number;
  generatedAt: number;
}

// CoSRE öğrenme Faz 1 — istemcinin deneme beyanı (chat context.attempt;
// internal/api/chat_exchange.go normalizeChatAttempt). Yeni soru = yok.
export type ChatAttempt = 'retry' | 'regenerate' | 'edit';

// v0.10.1553 — + kaynak komutları (excel / telemetri / exceptions / genel).
export type ChatCommand = 'wiki' | 'trace' | 'rca' | 'logs' | 'excel' | 'telemetri' | 'exceptions' | 'genel' | 'help';

/** v0.10.773 — start-sends cevabı düğüm başına (komut düğüm-yerel). error = ilk hata; hosts kısmi başarıyı taşır. */
export interface SpoolStartResult {
  ok: boolean;
  table: string;
  hosts?: { host: string; ok: boolean; error?: string }[];
  error?: string;
}
// SpoolState (v0.9.1191) — /api/admin/clickhouse/spool: Distributed spool
// runbook'unun otomatik yarısı. `queue` null = tek düğüm (kavram yok).
// `flights` süreç-yerel flush uçuş defteri — doneAt yokken koşuyor demek.
export interface SpoolFlight {
  table: string;
  startedBy: string;
  startedAt: number; // unix ns
  doneAt?: number;
  error?: string;
}
export interface SpoolState {
  queue: SystemStats['distributionQueue'] | null;
  disks: { host: string; disk: string; free: number; total: number }[] | null;
  disksError?: string;
  tables: string[] | null;
  tablesError?: string;
  flights: SpoolFlight[];
  /** v0.10.888 — chstore.BatchingState: Distributed gönderici batch modu gerçek durumu. */
  batching?: SpoolBatching;
}
export interface SpoolBatching {
  profileValue: number; profileError?: string; tablesTotal: number; tablesWithSetting: number;
  effective: boolean; hint: string;
}

// AiConversationSummary (v0.9.1139, AI Faz 4.1) — FAB çekmecesindeki
// "Geçmiş" listesinin bir satırı. MESAJ GÖVDESİ TAŞIMAZ: `messages`
// bir SAYI. Gövdeyi listeye koymak 50 threadlik arşivi her çekmece
// açılışında tele bindirirdi.
//
// Kalıcılık saved_views(page='ai-chat') satırlarında yaşıyor — yeni
// tablo yok (invariant #5, operatör onayı A1).
export interface AiConversationSummary {
  id: string;
  title: string;
  updatedAt: number; // unix ns (tsRel)
  messages: number;  // mesaj SAYISI
  subject?: string;
  /** v0.10.1168 — bağlı problem / servis (elle ya da bağlamdan türemiş). */
  link?: AiConversationLink;
}
/** v0.10.1169 — problem notu (internal/api/problem_notes.go). at = unix ns. */
export interface ProblemNote { id: string; problemId: string; text: string; tool?: string; by?: string; at: number }
/** v0.10.1168 — Go aynası: internal/api/ai_conversation_link.go aiChatLink. */
export interface AiConversationLink { kind: 'problem' | 'service'; id: string; manual?: boolean }

// AiConversation (v0.9.1139) — tekil okuma + kaydetme yanıtı; turların
// kendisini taşır. `id` SUNUCU tarafından basılır, istemci devralır.
/** v0.10.1167 — salt-okunur paylaşılan sohbet (GET /api/ai/shared/{id}?t=). */
export interface AiSharedConversation {
  id: string;
  title: string;
  updatedAt: number;
  subject?: string;
  messages: { role: string; text: string }[];
  readOnly: boolean;
}
/** v0.10.1167 — POST /api/ai/conversations/{id}/share cevabı (path = uygulama içi yol). */
export interface AiConversationShare { id: string; token: string; path: string }
export interface AiConversation {
  id: string;
  title: string;
  updatedAt: number;
  subject?: string;
  // v0.10.944 (CoSRE Faz A) — konuşmanın BAĞLAM anlık görüntüsü (≤2 KB). Go
  // aynası: internal/api/ai_conversations.go aiChatBlob.Context
  // (agentctx.PageContext). v0.10.1413 — FE artık yazmıyor ve okumuyor (eski
  // çekmece konuşmalarında sunucu döndürür).
  context?: PageContext;
  messages: ChatMessage[];
}

// ChatStepDetail (v0.9.1181, AI Faz 4.3) — bir ⚙ çipinin arkasındaki KANIT.
//
// `preview` modelin GÖRDÜĞÜ tool çıktısının ta kendisidir (uydurulmuş bir
// özet değil — özetlenmiş kanıt, kanıt değildir), 4 KB tavanıyla kırpılmış.
// `truncated` kırpmayı İLAN eder ve `bytes` kırpılmamış gerçek boyu verir,
// yani "ne kadarını görmüyorum" cevaplanabilir kalır.
//
// `i`, `step` ile `step-result` olaylarını eşler; istek boyunca tekildir
// (çipler tur döngüsü boyunca birikiyor, tur-içi indeks çakışırdı).
// v0.10.944 — ChatStepSourceState: sunucunun araç çıktısının TAMAMINDAN
// okuduğu kaynak durumu (internal/sourcestate.Status'un rozet alt kümesi).
// 4 KB önizleme Go map anahtar sırasında `source`tan önce kırpılabildiği
// için rozet önizlemeden değil öncelikle bundan çizilir.
export interface ChatStepSourceState {
  source: string;
  state: string;
  flags?: string[];
  detail?: string;
}

export interface ChatStepDetail {
  i: number;
  tool: string;
  args?: string;
  ok?: boolean;
  preview?: string;
  truncated?: boolean;
  bytes?: number;
  // v0.9.1228 — çağrının ürün görünümü (sunucu K4-denetimli haritadan
  // üretir; model metninden asla). Yoksa köprü çizilmez.
  href?: string;
  /** v0.10.161 — aracın çalışma süresi (sunucu ölçümü); yoksa panel «—» çizer. */
  durationMs?: number;
  /** v0.10.161 — çip kökeni: 'guided' = sunucu ön-yüklemesi (model araç çağırmadı); v0.10.172 'intent' = niyet sınıflandırma çağrısı. */
  origin?: string;
  /** v0.10.161 — etiket adımı (araç değil): `tool` boş, panel bu satırı çizmez. */
  label?: string;
  /** v0.10.944 — sunucu çağrıyı YÜRÜTMEDİ (bilinmeyen ad, tekrar koruması, kapsam reddi); hata değil, «yürütülmedi». */
  skipped?: boolean;
  /** v0.10.944 — tam çıktıdan okunan kaynak durumları (varsa önizlemeden önce gelir). */
  sources?: ChatStepSourceState[];
  /** v0.10.1272 — kanıt zarflı aracın kanıtı (kaynak · sorgu · pencere · satır · süre + href). */
  evidence?: ChatQueryEvidence;
  /** v0.10.1275 — bileşik aracın hop başına kanıtları (yalnız >1 kalemde; ilki = evidence). */
  evidenceList?: ChatQueryEvidence[];
  /** v0.10.1273 — aracın evresi (Metrik/Log/Trace…); cevabın üstündeki akış kırıntısı bundan. */
  phase?: string;
  /** v0.10.1274 — ekrandan uygulanan kapsam (step-result.ctxApplied); eski sunucu göndermez. */
  ctxApplied?: ChatCtxApplied;
}

// ChatBudget (v0.10.1594) — internal/api chatBudget aynası: serbest döngünün
// araç/tur bütçesi. Başlangıç adımında yalnız tavanlar dolu; tükenince
// exhausted=true ve harcanan/yürütülen/yürütülmeyen sayılar.
export interface ChatBudget {
  maxCalls: number;
  maxRounds: number;
  slotsUsed: number;
  executed: number;
  skipped: number;
  roundsUsed: number;
  exhausted: boolean;
  // agent-core S2 — döngünün durma nedeni; yalnız exhausted=true iken gelir.
  stopReason?: 'round_cap' | 'call_cap' | (string & {});
}

export type ChatStreamEvent =
  // v0.10.161 — `tool`suz etiket adımları da gelir (ekran bağlamı / pencere
  // çapası / taşma yeniden denemesi: {label}); şeffaflık paneli onları saymaz.
  // phase (v0.10.1273) — aracın insan-okur evresi ("Metrik"/"Log"/"Trace"…); eski sunucu ve bilinmeyen araç göndermez.
  // budget / argsJson (v0.10.1594, CoSRE v2 Faz 1 R6) — yapısal bütçe sayacı ve
  // geçerli JSON argüman; v2 akış çevirici (internal/cosre/uistream) içindir,
  // v1 UI okumaz (useChatThread alanları tek tek seçer).
  | { kind: 'step'; i?: number; tool?: string; label?: string; args?: string; origin?: string; phase?: string; budget?: ChatBudget; argsJson?: unknown }
  // skipped (v0.10.944, Faz B sunucusu) — çağrı yürütülmedi; süre ölçüm değildir.
  // sources (v0.10.944) — sunucunun TAM çıktıdan okuduğu kaynak durumları (kırpık önizlemeden bağımsız).
  // evidence (v0.10.1272) — query_metrics/traces/logs kanıtı; eski sunucu göndermez.
  // evidenceList (v0.10.1275) — bileşik aracın (pivot_from_trace) hop kanıtları; yalnız >1 kalemde.
  | { kind: 'step-result'; i: number; tool: string; ok: boolean; preview: string; truncated: boolean; bytes: number; href?: string; durationMs?: number; skipped?: boolean; sources?: ChatStepSourceState[]; evidence?: ChatQueryEvidence; evidenceList?: ChatQueryEvidence[]; ctxApplied?: ChatCtxApplied }
  // reset (v0.10.1273) — o ana dek akan metin geri alınır (tool'lu turun önsözü / düşünce bloğu); `text` yerine geçer.
  | { kind: 'delta'; text: string; reset?: boolean }
  // suggestions (v0.9.411) — guided cevabın rotasından türetilen
  // konuya-duyarlı takip önerileri; yoksa frontend statik listesine düşer.
  // links (v0.9.419) — rotadan türetilen deterministik derin linkler.
  // open (v0.10.434, D7b) — "sayfasını aç": sunucunun seçtiği uygulama-içi
  // href; frontend SPA içinde oraya gider, sohbet açık kalır.
  // evidenceSpanIds / cached (v0.10.453) — trace açıklaması Explain çekirdeğinden:
  // kanıt span'leri ve önbellek isabeti (sohbet ile ✨ Explain aynı cevabı paylaşır).
  // evidence (v0.10.1272) — alışverişin kanıt çipleri (step-result.evidence'ların listesi).
  // followups (v0.10.1291) — kural-türevli takip çipleri (internal/api/chat_followup_chips.go); suggestions yalnız metinlerini taşır (eski istemci).
  // explain (v0.10.1400) — açıklama turunun künyesi (chat_explain_turn.go).
  | { kind: 'answer'; text: string; exchangeId?: string; turnId?: string; sources?: RagSource[]; suggestions?: string[]; followups?: ChatFollowup[]; links?: ChatAnswerLink[]; open?: string; evidenceSpanIds?: string[]; cached?: boolean; allowedLinks?: string[]; evidence?: ChatQueryEvidence[]; explain?: ChatExplainMeta }
  // v0.10.541 (Faz 3.3a) — tipli blok: model yalnız metin üretir; chart/link
  // (ileride trace_list/table/action/evidence) deterministik, tool sonucundan.
  | { kind: 'block'; id: string; type: ChatBlockType; seq: number; final: boolean; payload: unknown }
  | { kind: 'error'; error: string }
  // v0.10.1465 — konuşmada kod okundu: konuşma yerel modelde kalır (chat_code_sticky.go).
  | { kind: 'code-lock'; locked: boolean }
  | { kind: 'done'; ok: boolean };

// AIStreamFrame (v0.9.1127, Faz 1.5) — bir SSE çerçevesinin HAM şekli:
// `kind` (event: satırı) + çözümlenmiş data gövdesi. ChatStreamEvent bu
// akışın SOHBET yüzeyindeki daraltılmış hâli; tek-atış ✨ Explain aynı
// taşımayı BAŞKA alanlarla (evidenceSpanIds, code, similarCount…)
// kullandığı için ayrıştırıcı katman dar birleşim yerine bu açık şekli
// konuşur ve tüketici kendi daraltmasını yapar.
export interface AIStreamFrame {
  kind: string;
  [k: string]: unknown;
}

// ── Gömülü insight kartı (v0.9.1130, AI Faz 2.2) ─────────────────────
//
// internal/ai/insight/contract.go'nun AYNASI. Sunucu sözleşmesinin tek
// fikri tipte de duruyor: kanıt DÖRT dik yoldan gelir ve prose'un boş
// olması bir HATA DEĞİL (AI kapalı / kota / model hatası). Kart o hâlde
// de tam değerli çizilir — bu yüzden `prose` ile `signals`/`links` ayrı
// alanlar, biri diğerinden türetilemez.
//
// WIRE ALANLARI `string`, birleşimler AYRI export: `kind`/`severity`
// tel üstünden geliyor ve bir gün sunucu YENİ bir tür eklerse
// `InsightSignalKind` birleşimi o gövdeyi tip hatası yapardı — düzeltmesi
// de `as` olurdu (yasak). Wire gevşek, TÜKETİM dar: insightTone bilinmeyen
// şiddeti nötre düşürür, yani tanımadığımız bir değer yanlış RENK yerine
// hiç renk almaz.
// v0.9.1137 (Faz 2.4) — dört yuva. Değerler internal/ai/insight/
// contract.go'nun Kinds() listesiyle BİREBİR; sunucu bilinmeyen türe 404
// veriyor, yani buradaki bir yazım hatası "kart hiç açılmıyor" olarak
// görünür. Runtime kümesi + derleyici kapısı:
// components/ai/insightRow.tsx KIND_GATE.
export type InsightKind = 'exception' | 'problem' | 'log-pattern' | 'slow-query';

/** Sinyal türü — FE'nin görsel dili için kapalı küme (contract.go). */
export type InsightSignalKind =
  | 'deploy' | 'problem' | 'opdelta' | 'blast' | 'exception' | 'generic';

// Signal.Value bir DİZE ve kart onu OLDUĞU GİBİ çizer: birim/biçim
// kararı sunucuda verilmiş (mutlak saat yasağı dahil — sunucu UTC basar,
// sayfa tarayıcı saatini basar, iki damga yan yana çelişir).
export interface InsightSignal {
  kind: string;
  label: string;
  value: string;
  severity?: string;
}

/** Sunucu-üretimi derin link. FE yalnız Label+Href çizer, href KURMAZ. */
export interface InsightLink {
  label: string;
  href: string;
}

export interface InsightChartSpec {
  title: string;
  service: string;
  operation?: string;
  agg: string;
  rangeS: number;
}

export interface InsightResponse {
  /** Modelin anlatısı. Boş olabilir — bkz. aiOff. */
  prose: string;
  /** DAİMA dizi (sunucu Normalize eder); istemci de null'a karşı korur. */
  signals: InsightSignal[];
  links: InsightLink[];
  charts?: InsightChartSpec[];
  /** Bu CEVABIN ai_calls kimliği; 👍/👎 buna asılı. AI kapalıyken BOŞ. */
  exchangeId?: string;
  /** "AI yapılandırılmamış" — 503 değil, 200 + bayrak (cevabın kalanı geçerli). */
  aiOff?: boolean;
  /** Deterministik yarının kırpıldığı işareti (çipler tavana takıldı). */
  truncated?: boolean;
  model?: string;
  /**
   * v0.9.1207 (Faz 6.3) — ÖNCEDEN üretilmiş, kalkanlı RCA verdict'i.
   * Yalnız rootcause-explain önbelleğinde hazırsa dolar; kart LLM
   * ateşlemez (A2). Kanıt-ID'li anlatı RCAVerdictPanel ile çizilir.
   */
  verdict?: RCAVerdict;
}

// RAG doküman katalog satırı + config görünümü (v0.8.438).
export interface RagDocument {
  docId: string;
  docName: string;
  source: string;
  sourceRef?: string;
  uploadedBy?: string;
  chunks: number;
  bytes: number;
  updatedAt: number;
}
// APIToken (v0.8.444) — harici agent platformları için servis kimliği.
// Düz token yalnız create yanıtında bir kez görünür.
export interface APIToken {
  id: string;
  name: string;
  role: string;
  prefix: string;
  createdBy: string;
  createdAt: number;
  revoked: boolean;
}

// v0.10.1122 — Azure DevOps wiki bilgisi (Ayarlar → Bilgi (RAG) → Azure DevOps Wiki).
// Kimlik bilgisi YOK: bağlantı Kod entegrasyonu'ndaki DevOps ayarından gelir.
export interface WikiConfig {
  enabled: boolean;
  projects?: string[];
  wikis?: string[];
  intervalMin?: number;
  maxPages?: number;
  disableLiveSearch?: boolean;
  /** v0.10.1124 — hybrid (varsayılan) | live (senkron yok) | sync (yalnız yerel). */
  mode?: WikiMode;
  /** v0.10.1136 — sohbetin wiki bağlam bütçesi (karakter); 0/yok = otomatik (modelden). [4000, 48000]. */
  contextChars?: number;
  /** v0.10.1136 — iki aşamalı okuma (sayfa seçimi) KAPALI; yok/false = açık. */
  disablePageSelect?: boolean;
}

export type WikiMode = 'hybrid' | 'live' | 'sync';

/** v0.10.1124 — son canlı aramanın paylaşılan özeti (hangi pod aradıysa). */
export interface WikiSearchLast {
  state: 'available' | 'unavailable' | 'error';
  at: number; // unix ms
  class?: string;
  httpStatus?: number;
  apiVersion?: string;
  hits: number;
  mode?: 'and' | 'or';
}

export interface WikiSyncStatus {
  lastStartedAt?: number;  // unix ms
  lastFinishedAt?: number; // unix ms
  lastOk: boolean;
  durationMs?: number;
  projects: number;
  wikis: number;
  pages: number;
  fetched: number;
  unchanged: number;
  deleted: number;
  truncated?: boolean;
  embedded?: boolean;
  indexedPages: number;
  indexedChunks: number;
  errors?: string[];
  requestedAt?: number;
  requestedBy?: string;
  search?: 'unknown' | 'available' | 'unavailable';
  searchLast?: WikiSearchLast;
  running: boolean;
  /** v0.10.1129 — atlanan (hata DEĞİL): içeriksiz klasör / çok büyük sayfa; liste ≤20. */
  skippedEmpty?: number;
  skippedLarge?: number;
  skipped?: WikiSkippedPage[];
}

/** v0.10.1129 — senkronda atlanan tek sayfa ("Proje/Wiki/yol"). */
export interface WikiSkippedPage {
  page: string;
  reason: 'empty' | 'large';
}

export interface WikiConfigView {
  available: boolean;
  config?: WikiConfig;
  devopsConfigured?: boolean;
  embedding?: boolean;
  status?: WikiSyncStatus;
  defaults?: {
    intervalMin: number; minIntervalMin: number; maxPages: number;
    /** v0.10.1136 — wiki bağlam boyutu aralığı + şu anki otomatik değer (karakter). */
    contextCharsMin?: number; contextCharsMax?: number; contextCharsAuto?: number;
  };
  /** v0.10.1124 — yürürlükteki mod + canlı mod uyarısı (Search yok / doğrulanmadı). */
  mode?: WikiMode;
  modeWarning?: string;
}

/** v0.10.1124 — POST /api/wiki/test-search isabeti (içerik yok, ≤160 rune kesit). */
export interface WikiTestHit {
  project: string;
  wiki: string;
  path: string;
  title: string;
  url?: string;
  score: number;
  live?: boolean;
  snippet?: string;
  passesRag: boolean;
  passesWikiTier: boolean;
}

export interface WikiTestSearchResult {
  mode: WikiMode;
  terms: string[];
  liveQueries: string[] | null;
  stale: boolean;
  local: WikiTestHit[];
  live: {
    attempted: boolean;
    skipped?: string;
    query?: string;
    queryMode?: 'and' | 'or';
    info: { class: string; httpStatus?: number; apiVersion?: string; hits: number; tried: number };
    results: number;
    read: number;
    hits: number;
    unavailable?: boolean;
    note?: string;
    /** Hata ayrıntısı (yalnız tanıda; sohbet genel not görür). */
    error?: string;
  };
  final: WikiTestHit[];
  floors: { rag: number; wikiTier: number };
  verdict: string;
  /** v0.10.1126 — testten sonra tazelenmiş paylaşılan durum (wiki_search_status dahil). */
  status?: WikiSyncStatus;
}

/** v0.10.1124 — GET /api/wiki/pages satırı; preview yalnız yöneticiye. */
export interface WikiPageRow {
  project: string;
  wiki: string;
  wikiId: string;
  path: string;
  title: string;
  url: string;
  chunks: number;
  updatedAt: string; // RFC3339
  preview?: string;
}

export interface WikiPagesPage {
  rows: WikiPageRow[];
  total: number;
  offset: number;
  limit: number;
  preview: boolean;
  mode?: WikiMode;
}

/** v0.10.1173 — arkada indekslenen ya da başarısız belge (yükleyen pod'un belleği). */
export interface RagPendingDoc { docId: string; docName: string; state: 'indexing' | 'failed'; error?: string; at: number }
export interface RagConfigView {
  endpoint: string;
  model: string;
  enabled: boolean;
  /** v0.10.1172 — belge yükleme açık mı (RAG açık YA DA wiki bilgisi açık). Eski sunucuda yok → enabled. */
  uploadAllowed?: boolean;
  topK?: number;
  hasKey: boolean;
  // v0.9.23 — self-signed embedding/wiki endpoint'leri için (sır değil).
  insecureSkipVerify?: boolean;
  // v0.8.442 — wiki/URL kaynakları (authHeader asla geri dönmez).
  // v0.8.451 — Basic auth: username görünür döner, password yalnız
  // "********" varlık sentineli olarak (on-prem Azure DevOps; PAT'te
  // username boş bırakılır).
  sources?: { url: string; authHeader?: string; username?: string; password?: string }[];
}

// Deploy impact (v0.5.189) — before/after RED + signed deltas
// for one service.version transition. Powers the "Recent
// deploys" panel on the service detail page.
export interface DeployImpactStats {
  count: number;
  rps: number;
  errorRate: number;  // 0..1
  p99Ms: number;
  avgMs: number;
}
export interface DeployImpact {
  service: string;
  version: string;
  deployTimeNs: number;
  windowSec: number;
  before: DeployImpactStats;
  after: DeployImpactStats;
  p99DeltaPct: number;
  avgDeltaPct: number;
  errorRateDeltaPct: number;
}
// Rollout (v0.8.x) — one detected pod-churn event: a time bucket
// where the service's active instance set turned over (old pods
// gone + new in) = a rollout / restart. Replaces version-bump deploy
// markers when service.version is constant. `impact` reuses the same
// before/after RED shape as a version deploy.
export interface Rollout {
  timeUnixNs: number;
  // v0.8.405 — "deploy" (version changed) vs "restart" (pods replaced
  // at the SAME version: reschedule/crash/HPA wave). Deploy chips and
  // markers key on "deploy"; restarts render muted.
  kind?: 'deploy' | 'restart';
  podsAdded: number;
  podsRemoved: number;
  activePods: number;
  addedPods?: string[];
  removedPods?: string[];
  versionBefore?: string;
  versionAfter?: string;
  impact?: DeployImpact | null;
  // v0.10.717 — rollout'un cluster'ı (span türevi); kademeli çıkışta cluster
  // başına satır. Boş = türetilemedi.
  cluster?: string;
  // v0.10.984 (Rollouts v2 P2.3) — source "ksm": satır pod değişiminden değil
  // rollout_events'ten (rollouts.source=v2). podsAdded = güncel şablondaki
  // replika, podsRemoved = 0 (KSM emekli pod saymaz); etiketler serviceRolloutLabel.ts.
  source?: 'ksm' | string;
  workloadKind?: string; namespace?: string; workload?: string;
  /** v1 sözlüğü (in_progress | completed | rolled_back | superseded | stalled). */
  status?: string;
  specReplicas?: number; updatedReplicas?: number;
}
// v0.9.435 — filo Deploys/Rollouts geçmişi (/deploys sayfası).
export interface RecentDeployEntry {
  service: string;
  version: string;
  firstSeenNs: number;
  spanCount: number;
  // v0.9.436 — en yeni N deploy için önce/sonra RED deltası (opsiyonel).
  impact?: DeployImpact;
  // v0.9.1204 — kaydın kaynağı: yok = span çıkarımı, 'event' =
  // operatör/pipeline kaydı (events kind='deploy').
  source?: string;
}
export interface RolloutsResult {
  service: string;
  rollouts: Rollout[];
  // versionConstant — the effective service.version never changed
  // across the window; the UI hides the version chip so "1.0.0"
  // isn't rendered on every surface.
  versionConstant: boolean;
  // instancesTracked — false when the service emits no pod identity
  // (k8s.pod.name / service.instance.id / host.name), so churn
  // can't be computed.
  instancesTracked: boolean;
  // v0.10.984 — "ksm" = satırlar rollout_events'ten (v2 okuma yolu); yoksa pod-churn.
  source?: 'ksm' | string;
  // v0.10.984 — v2 okumasının sınırı (iş yükü listesi kesildi, eşlenmeyen span cluster değeri…).
  note?: string;
}

// SlowQueryRow — same as DBQueryStat plus the originating
// service. Drives the global slow-query catalog (v0.5.165) on
// /databases/slow-queries — operator-facing answer to "what
// query class is burning the most DB time across the whole
// install?".
/** v0.10.1162 — GET /api/databases/statements: bir veritabanının TÜM ifadeleri, sayfalı. */
export interface DBStatementsPage { rows: SlowQueryRow[]; hasMore: boolean }
export interface SlowQueryRow extends DBQueryStat {
  service: string;
  // stmtHash is inherited from DBQueryStat since v0.9.963 — both catalogs
  // key the statement detail drawer off the same field.
}

// DBStmtDetail — v0.8.378 (Stage-2 slice D2). One payload for the
// /slow-queries statement detail drawer (/api/databases/statements/
// detail): window summary, 5m-grain trend, per-service caller breakdown,
// true exemplar trace pivots. Every section is null when its backend
// read failed — the drawer renders per-section fallbacks, never blanks.
export interface DBStmtSummary {
  sampleStatement: string;
  dbSystem: string;
  dbName: string;
  calls: number;
  errors: number;
  totalMs: number;
  avgMs: number;
  /** v0.10.1958 — medyan (eski sunucuda yok). */
  p50Ms?: number;
  p95Ms: number;
  p99Ms: number;
  maxMs: number;
  // Prior-window values — present only on ?compare=prior responses
  // (Endpoints v0.5.404 pattern). Absent = statement is NEW.
  priorCalls?: number;
  priorErrors?: number;
  priorAvgMs?: number;
  priorP95Ms?: number;
  priorP50Ms?: number;
}

export interface DBStmtTrendPoint {
  tsNs: number;
  calls: number;
  errors: number;
  avgMs: number;
  p95Ms: number;
  /** v0.10.1958 — medyan. */
  p50Ms?: number;
}

export interface DBStmtCaller {
  service: string;
  calls: number;
  errors: number;
  avgMs: number;
  p95Ms: number;
  totalMs: number;
  priorCalls?: number;
  priorErrors?: number;
  priorAvgMs?: number;
  priorP95Ms?: number;
}

export interface DBStmtDetail {
  /** Okunamayan bölümler: okunamayan kart adı. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  // The v0.8.375 stmt_hash echoed back as a decimal string.
  stmtHash: string;
  // '?'-normalized display form (re-derived from the bucket sample);
  // absent when the summary section missed — fall back to the row.
  statement?: string;
  fromNs: number;
  toNs: number;
  summary: DBStmtSummary | null;
  trend: DBStmtTrendPoint[] | null;
  // Bucket width of the trend series in seconds (5m-grain multiple) —
  // densify sparse buckets against [fromNs, toNs] with this step.
  trendBucketSec?: number;
  // v0.10.1525 — kaynağın kova ızgarası (10 = db_statement_summary_10s, ≤ 3 sa
  // canlı; 60 = db_statement_summary_1m, ≤ 6 sa; 300 = 5m) — ızgara başı buna hizalanır. Yoksa (eski sunucu) 300.
  trendGrainSec?: number;
  trendSource?: 'db_statement_summary_10s' | 'db_statement_summary_1m' | 'db_statement_summary_5m';
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
  callers: DBStmtCaller[] | null;
  exemplars: { slowTraceId?: string; errorTraceId?: string } | null;
  /** v0.10.1960 — son 7 günün aynı saat dilimlerinden normal aralık; offsetSec = pencere başına (5 dk hizalı) göre. */
  baseline?: Array<{ offsetSec: number; p50Ms: number; p95Ms: number }>;
}

// Exemplar — single representative span looked up to bridge a
// metric chart point to a sample trace (Datadog / Honeycomb /
// Grafana exemplar pattern). Returned by /api/spans/exemplar.
export interface SpanExemplar {
  traceId: string;
  spanId: string;
  service: string;
  name: string;
  durationNs: number;
  statusCode: string;
  timeUnixNs: number;
}

// v0.8.332 (pivot Phase 3) — a REAL OTLP exemplar from GET /api/exemplars:
// the SDK-recorded {value, trace} sample attached to a metric data point at
// ingest (pivot Phase 1), as opposed to the span-DERIVED SpanExemplar /
// MetricExemplar above. `ts` is unix ns; `attrs` are the exemplar's filtered
// attributes (Go omitempty).
export interface OtlpExemplar {
  ts: number;
  value: number;
  traceId: string;
  spanId: string;
  attrs?: Record<string, string>;
  // v0.8.432 (audit Faz B) — /api/exemplars/by-series items carry the
  // chart series' groupKey so grouped charts attribute each ◆ to the
  // right line; absent on the legacy single-series endpoint.
  groupKey?: string[];
}

// v0.8.332 — one OTel span-link row from GET /api/traces/{id}/links
// (chstore.SpanLink JSON verbatim). Both directions project the same
// columns: an OUTGOING row belongs to the viewed trace (linkedTraceId is the
// other trace); an INCOMING row belongs to the OTHER trace (traceId is the
// other trace, linkedTraceId is the one being viewed).
export interface SpanLink {
  traceId: string;
  spanId: string;
  linkedTraceId: string;
  linkedSpanId: string;
  timeUnixNs: number;
  serviceName: string;
  attrs?: Record<string, string>;
}

export interface TraceLinks {
  outgoing: SpanLink[];
  incoming: SpanLink[];
}

// v0.8.232 — UI-managed logstore (Settings → Elasticsearch). Snapshot
// is the secret-free GET view; input's empty password/apiKey preserves
// the stored value (tempo-token contract).
export interface ESLogstoreFieldMap {
  timestamp?: string;
  traceId?: string;
  spanId?: string;
  service?: string;
  body?: string;
  severityNo?: string;
  severityTx?: string;
  // v0.8.400 — deployment-environment field for the ?env= filter.
  // Empty = self-discover via a cached field_caps over the candidate
  // shapes (backend es_env_field.go).
  env?: string;
  // v0.10.948 — çapraz-kaynak eşleme (Faz A backend'i, Faz B formu): cluster /
  // namespace / pod / sürüm rollerinin belge alanı. Boş dize = temizle →
  // aday listeleri + field_caps keşfi; anahtarın HİÇ gitmemesi = saklı olanı
  // koru (logstore_es_handlers.go esFieldMapInput işaretçileri).
  cluster?: string;
  namespace?: string;
  pod?: string;
  version?: string;
  // v0.10.1473 — takım etiketi alan(lar)ı (virgülle ≤3); CoSRE takım cevabının
  // son-log kontrolü. Boş = kapalı; aynı işaretçi sözleşmesi.
  team?: string;
  // v0.10.2665 — seviye çözümü ekleri (boş = yerleşik prod biçimleri):
  // ek metin seviye alanları (virgülle ≤8), severityNo ölçeği
  // ('' = otel | logback | syslog), ERROR işaret alanları ("-" = yerleşik
  // throwable kapalı). Aynı işaretçi sözleşmesi.
  severityFields?: string;
  severityNumScale?: string;
  errorMarkerFields?: string;
}

export interface ESLogstoreSnapshot {
  backend: 'clickhouse' | 'elasticsearch';
  addresses: string[];
  username: string;
  hasPassword: boolean;
  hasApiKey: boolean;
  insecureSkipVerify: boolean;
  index: string;
  indexTemplate: string;
  fields: ESLogstoreFieldMap;
  source: 'env' | 'ui'; // env/YAML bootstrap vs persisted UI override
}

export interface ESLogstoreInput {
  backend: string;
  addresses: string[];
  username?: string;
  password?: string;
  apiKey?: string;
  insecureSkipVerify?: boolean;
  index?: string;
  indexTemplate?: string;
  fields?: ESLogstoreFieldMap;
}

/** Bir pod olayı; tekrarlar tek satırda, `count` en yüksek sayı. Zamanlar unix-ns. */
export interface PodEventRow {
  first?: number; last: number; type: string; reason: string; message: string;
  count: number; component?: string;
}
/** Yeni olay neden okunamıyor (Go: pod_events.go podEventsReason* + k8sevents durumları). */
export type PodEventsReason = 'off' | 'disabled' | 'table' | 'store' | 'stale' | 'unknown' | 'write' | 'no_permission' | 'unreachable' | 'tls' | 'api_error' | 'waiting';
/** GET /api/clusters/pods/events. `events` her durumda tabloda bulunanlardır. */
export interface PodEventsResponse {
  /** not_configured: bu cluster'da API okuması kurulu değil; unavailable: kurulu ama şu an okunamıyor. */
  state: 'ok' | 'not_configured' | 'unavailable';
  reason?: PodEventsReason;
  /** Bu andan beri kesintisiz dinleniyor; öncesinde olay eksik olabilir. */
  since?: number;
  events: PodEventRow[];
  truncated?: boolean;
  /** Okunan aralığın başı; saklama süresiyle kırpılmış olabilir. */
  from?: number;
  /** Ayarlı saklama süresi (gün). */
  retentionDays?: number;
  /** İstenen aralıkta bu cluster'ın bazı olayları yazılamadı. */
  dropped?: boolean;
}

// v0.8.230 — one failed ES query captured by the logstore diagnostics
// ring (backend `recordQueryError`). `query` is the exact request body
// Coremetry sent (truncated at 4 KiB) so the operator can replay it
// with curl against their cluster.
export interface ESQueryError {
  at: number;     // unix ms
  op: string;     // search | tail search | histogram | msearch count-patterns | eql search
  index: string;  // resolved concrete index list the query targeted
  query: string;
  status: number; // HTTP status; 0 = transport error (ES unreachable)
  error: string;
}

// v0.10.1878 — Admin → Elasticsearch "giden istekler"
// (GET /api/admin/elastic/requests; internal/api/es_request_meter.go).
export interface ESRequestPoint {
  t: number;       // kova başı, unix saniye
  count: number;
  errors: number;
  avgMs: number;
}
export interface ESRequestOp {
  op: string;      // search | msearch | count | field_caps | mapping | pit | async_search | sql | meta | other
  count: number;
}
export interface ESRequestSurface {
  surface: string; // route:<kalıp> | worker:<ad> | diğer | diğerleri
  count: number;
  errors: number;
  avgMs: number;
  recentPerMin: number;
  basePerMin: number;
}
export interface ESRequestStats {
  windowMin: number;
  stepSec: number;
  recentMin: number;
  total: number;
  errors: number;
  recentPerMin: number;
  basePerMin: number;
  points: ESRequestPoint[];
  byOp: ESRequestOp[];
  bySurface: ESRequestSurface[];
}

// v0.8.348 — pivot Phase 1c: logstore trace-context SELF-DISCOVERY
// (GET /api/admin/logstore/trace-context). The system verifies its OWN
// configured backend: trace-id field mapping verdict + 24h coverage.
// One candidate trace-id field shape as the backend maps it.
export interface TraceContextField {
  name: string;
  types: string[];      // mapping types found (sorted); empty = absent
  searchable: boolean;
  aggregatable: boolean;
  configured: boolean;  // the operator-configured TraceID field
}

export interface TraceContextServiceCoverage {
  service: string;
  total: number;
  withTrace: number;
}

export interface TraceContextReport {
  available: boolean;
  reason?: string;      // set on failure; may accompany available:true when only coverage failed
  effectiveField: string;
  effectiveType: string; // 'keyword' | 'text' | … | 'absent' (ES); 'String' (CH)
  pivotReady: boolean;
  fields: TraceContextField[];
  windowHours: number;
  total: number;
  withTrace: number;
  services: TraceContextServiceCoverage[];
}

export interface TraceContextPayload {
  backend: string;
  report: TraceContextReport;
}

// Result of the admin "purge telemetry data" factory-reset.
export interface PurgeResult {
  tablesPurged: string[];
  skipped?: string[]; // absent on this install (e.g. op_group MV)
  errors?: string[];  // per-table failures (best-effort: purge continued)
  // v0.10.2631 — the purge stopped early: this ClickHouse node cannot run
  // ON CLUSTER DDL. One reason for all tables; notAttempted were never tried.
  aborted?: string;
  notAttempted?: string[];
}

// v0.10.2632 — the purge runs detached from the request: the POST starts it
// and answers at once, the Danger zone reads progress and the final result
// from the status endpoint. Times are unix nanoseconds. "interrupted" = the
// pod that ran it stopped mid-run (nothing is running any more).
export interface PurgeStatus {
  state: 'idle' | 'running' | 'done' | 'interrupted';
  startedAt?: number;
  updatedAt?: number;
  finishedAt?: number;
  by?: string;
  done: number;
  total: number;
  result?: PurgeResult;
}

// v0.8.446 — /external third-party API inventory (Wave 3 / A1).
// v0.10.2669/2671 (External / giden çağrı audit'i Dilim 3–4): satırlar
// outbound_summary_{1m,5m} MV'lerinden (pencere başını kapsamıyorsa eski
// topology_edges_5m okuması — `ExternalHostsPage.source` söyler).
// display/category sunucu vendor kataloğundan; tanınmayan hostta yok.
export interface ExternalHost {
  host: string;
  display?: string;
  category?: string;
  callers: number;
  callerNames: string[];
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p99Ms: number;
  topLabels: string[];
  /** Yalnız MV yolu (TDigest). Eski kaynakta yok. */
  p50Ms?: number;
  p95Ms?: number;
  /** Satır sparkline'ı: yalnız çağrı olan adımlar (adım = sayfanın sparkStepSec'i). */
  spark?: ExternalSparkPoint[];
}

/** Liste sparkline noktası; t = unix sn (adımın başı). */
export interface ExternalSparkPoint {
  t: number;
  calls: number;
  errors: number;
}

/** /external kapsamı (operatör kararı 2026-12-20 soru 3): external = Dış (varsayılan), all = Tümü. */
export type OutboundScope = 'external' | 'all';

/** /api/external yanıtı (v0.10.2671: tek biçim; çıplak dizi kaldırıldı). */
export interface ExternalHostsPage {
  hosts: ExternalHost[];
  /** outbound_summary_1m | outbound_summary_5m | topology_edges_5m (eski kaynak). */
  source: string;
  bucketSec: number;
  sparkStepSec?: number;
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
  scope: OutboundScope;
  env?: string;
  /** Kaynak ortam süzgecini ifade edemedi (eski kaynak): satırlar TÜM ortamlar. */
  envIgnored?: boolean;
  /** Kaynak "Tümü"nü ifade edemedi (eski kaynak): satırlar yalnız Dış. */
  scopeIgnored?: boolean;
  /** v0.10.2687 — yalnız view=grouped: `hosts` kendi satırında kalanlardır. */
  groups?: ExternalGroup[];
  /** Aramaya uyan bütün hedefler (gruplardakiler dahil). */
  targets?: number;
  /** Tekil satırlar 500'de kesildi. */
  hostsCapped?: boolean;
  /** Hedef sayısı okuma tavanında kesildi. */
  targetsTruncated?: boolean;
  /** Kaynak gruplayamıyor (eski kaynak): düz liste. */
  groupIgnored?: boolean;
}

/** /external grubu: tek servisin çağırdığı küçük hedefler. RED alanları
 *  gruptaki bütün çağrılardan (satır ortalaması değil). */
export interface ExternalGroup {
  /** `caller:<servis>` | `rest` (diğer tekil hedefler). */
  key: string;
  caller?: string;
  targets: number;
  /** Aramaya uyan hedef; arama yoksa = targets. */
  matched: number;
  errTargets: number;
  callers: number;
  callerNames: string[];
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
  spark?: ExternalSparkPoint[];
  /** Yalnız aramada: uyan hedefler. */
  hosts?: ExternalHost[];
}

/** /api/external/group yanıtı: açılan grubun hedefleri (≤ 500). */
export interface ExternalGroupPage {
  key: string;
  hosts: ExternalHost[];
  targets: number;
  sparkStepSec?: number;
  hostsCapped?: boolean;
}

/** /api/external/group/paths yanıtı (v0.10.2689): grubun bütün hedeflerinin yolları. */
export interface ExternalGroupPathsPage {
  key: string;
  /** "rest"te yok. */
  caller?: string;
  /** 0 = grup bu pencerede yok. */
  targets: number;
  source: string;
  bucketSec: number;
  scope: OutboundScope;
  /** Grubun bütün metotları (süzgeç seçenekleri). */
  methodOptions?: string[];
  /** Kaynak gruplayamıyor (eski kaynak): satır okunmadı. */
  groupIgnored?: boolean;
  sort: string;
  order: 'asc' | 'desc';
  limit: number;
  offset: number;
  total: number;
  rows: ExternalPathRow[];
  focus?: { path: string; total: number; hosts: ExternalGroupHost[] };
}

/** Grup yol odağının tek hedefi: RED yalnız o yoldan. */
export interface ExternalGroupHost {
  host: string;
  caller: string;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p50Ms: number;
  p95Ms: number;
  p99Ms: number;
}

export interface ExternalCaller {
  service: string;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p99Ms: number;
  topLabels: string[];
  p50Ms?: number;
  p95Ms?: number;
}

// One bucket of a host's RED trend; bucket = unix seconds (1m ya da 5m —
// detayın bucketSec'i söyler).
export interface ExternalTrendPoint {
  bucket: number;
  calls: number;
  errors: number;
  avgMs: number;
  p99Ms: number;
  p50Ms?: number;
  p95Ms?: number;
  /** Çağrı / sn (kovanın kendi genişliğine bölünmüş). */
  rps?: number;
  /** 0..100 */
  errorRate?: number;
}

// v0.9.1255 — bir dış hostun NORMALIZE yol grubu. `path` ham url.full
// değil: /orders/12345 ve /orders/67890 tek satırdır ({id}). Ham değer
// tek bir span'ın değeri olurdu ve "hangi uç sıcak" sorusuna cevap
// vermezdi. avg/p50/p95/methods yalnız MV yolunda dolar.
export interface ExternalPathRow {
  path: string;
  calls: number;
  errors: number;
  errorRate: number;
  p99Ms: number;
  avgMs?: number;
  p50Ms?: number;
  p95Ms?: number;
  /** Yolda görülen metotlar (http_method | rpc.system; en çok 5). */
  methods?: string[];
  /** Yalnız grup yol tablosu: yolun çağrıldığı hedef sayısı. */
  targets?: number;
}

/** Detay RED karoları (pencere toplamı). p50/p95 yalnız MV yolu. */
export interface ExternalHostSummary {
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  p50Ms?: number;
  p95Ms?: number;
  p99Ms: number;
  callers: number;
}

export interface ExternalHostDetail {
  host: string;
  display?: string;
  category?: string;
  callers: ExternalCaller[];
  trend: ExternalTrendPoint[];
  // v0.9.1255 — üçü birlikte okunur: paths boş + pathsError boş = bu
  // pencerede URL taşıyan istemci span'i yok (dürüst boşluk);
  // pathsError dolu = okuma denendi, başarısız (timeout'u "yol yok"
  // diye göstermemek için); pathsWindowS = yol kırılımının GERÇEKTEN
  // kapsadığı saniye (ham spans okuması sunucuda kırpılıyor).
  paths?: ExternalPathRow[];
  pathsWindowS?: number;
  pathsError?: string;
  // v0.10.2669 — kaynak ve kapsam beyanları.
  source?: string;
  bucketSec?: number;
  scope?: OutboundScope;
  env?: string;
  envIgnored?: boolean;
  scopeIgnored?: boolean;
  /** Host seçilen kapsamda değil (ör. "Dış"ta küme içi adres). */
  outOfScope?: boolean;
  summary?: ExternalHostSummary;
  /**
   * v0.10.2673 — trend serisinin kendi kaynağı ve kovası: ≤ 3 sa pencere,
   * başı son 24 sa içinde ve 10s tablo kapsıyorsa outbound_summary_10s / 10;
   * aksi source / bucketSec ile aynı. Eski topoloji kaynağında yok.
   */
  trendSource?: OutboundTrendSource;
  trendBucketSec?: number;
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
}

/** v0.10.2673 — host detay trendinin okunduğu outbound MV. */
export type OutboundTrendSource = 'outbound_summary_10s' | 'outbound_summary_1m' | 'outbound_summary_5m';

/** /api/external/host/paths yanıtı (sunucu sayfalı). */
export interface ExternalPathsPage {
  host: string;
  /** outbound_summary_1m | outbound_summary_5m | spans (ham, ≤ 6 sa, en çok 100 yol). */
  source: string;
  bucketSec: number;
  windowS: number;
  scope: OutboundScope;
  env?: string;
  envIgnored?: boolean;
  outOfScope?: boolean;
  /** v0.10.2671 — metot süzgeci; ham kaynakta uygulanamaz (methodIgnored). */
  method?: string;
  methodIgnored?: boolean;
  /** Hostun bütün metotları (süzgeç seçenekleri; ham kaynakta yok). */
  methodOptions?: string[];
  sort: string;
  order: 'asc' | 'desc';
  limit: number;
  offset: number;
  total: number;
  rows: ExternalPathRow[];
  focus?: ExternalPathFocus;
  /** Sayısı tamam sayılan son an (unix sn); bitişi bunu aşan kova çizilmez. */
  settledToSec?: number;
}

/** ?path= ile tek yol odaklı trend. */
export interface ExternalPathFocus {
  path: string;
  points: ExternalTrendPoint[];
  /** Odak serisinin kovası (10 = ham 10 sn; yoksa sayfanın bucketSec'i). 2026-12-20. */
  bucketSec?: number;
}

// v0.8.449 — /hosts inventory (Wave 3 / A4): one row per host/pod
// emitting metrics in the window; the global sibling of the Service
// Overview Instances card.
export interface HostRow {
  host: string;
  zone?: string;
  services: string[];
  cpuPct: number;
  hasCpu?: boolean; // false = no CPU metric (cpuPct 0 is then not a reading)
  memBytes: number; // 0 = no memory metric
  memPct: number; // 0 when no memory limit is reported
  memTotalBytes?: number; // host physical memory (system.memory.usage); absent = no host-level reading
  memLimitBytes?: number; // memPct's denominator when it is not the machine
  memLimitKind?: 'heap' | 'container';
  up: boolean;
  lastSeen: number; // unix ns
  hostLevel?: boolean; // cpu / mem are the whole machine's (system.*)
  app?: HostAppUsage; // what the processes measured, when hostLevel replaced it
  batch?: boolean; // only batch jobs run here: data ends with the job
}
export interface HostAppUsage {
  cpuPct: number; hasCpu: boolean; memBytes: number; memPct: number;
  memLimitBytes?: number; memLimitKind?: 'heap' | 'container';
}
// GET /api/hosts (internal/api/hosts_list.go HostList).
export type HostListGap = 'series_cap' | 'older_unread'
  | 'cpu_unread' | 'memory_unread' | 'limit_unread' | 'system_unread' | 'seen_unread' | 'partial';
export interface HostList {
  hosts: HostRow[];
  /** Host sayısı; series_cap varsa alt sınır. Satır tavanı yok. */
  total: number;
  truncated: boolean;
  gaps?: HostListGap[];
  /** Yeni okuma tamamlanamadı; bu, eldeki son tam liste. */
  stale?: { ageSec: number };
}
// GET /api/hosts/problems (internal/api/hosts_problems.go): açık servis
// problemleri. pod doluysa problem yalnız o pod'undur.
export interface HostProblem { id: string; service: string; pod?: string; rule: string; severity: string; priority?: string; description?: string }
export interface HostProblems { items: HostProblem[]; truncated: boolean }

export interface HostServiceRow {
  service: string;
  cpuPct: number;
  memBytes: number;
  lastSeen: number;
}

// One minute of a host's trend; bucket = unix seconds.
// null = no sample that minute (drawn as a gap, never 0). trendSource
// 'system' = cpu/mem are host-level system.* and proc* the per-service
// process sum; 'process' = cpu/mem are the process sum.
export interface HostTrendPoint {
  bucket: number;
  cpuPct: number | null;
  memBytes: number | null;
  memPct?: number | null;
  memTotalBytes?: number | null;
  procCpuPct?: number | null;
  procMemBytes?: number | null;
}

export interface HostNow {
  cpuPct?: number;
  memBytes?: number;
  memPct?: number;
  memTotalBytes?: number;
  /** Sunucunun KENDİ ölçümünün son noktası (unix sn); servis süreçleri sayılmaz. */
  lastSeen?: number;
}

export interface HostDetail {
  host: string;
  zone?: string;
  services: HostServiceRow[];
  trend: HostTrendPoint[];
  trendSource?: 'system' | 'process';
  now?: HostNow;
  /** Okunamayan bölümler (hostsrv.part.*): boş değil, bilinmiyor. */
  failed?: string[];
}

// GET /api/hosts/stack (internal/api/host_stack.go) — sunucudan gelen
// metriğe göre bölümler; gelmeyen aile yanıtta yok. null = sayaç gelmedi.
export interface IISSite {
  name: string;
  requestsPerSec: number | null;
  getPerSec: number | null;
  postPerSec: number | null;
  connections: number | null;
  sentPerSec: number | null;
  recvPerSec: number | null;
}
export interface IISPool {
  name: string;
  state: 'running' | 'idle' | 'starting' | 'stopping' | 'stopped' | 'unknown';
  sinceSec: number | null;
  sinceAtLeast: boolean;
  queue: number | null;
  oldestMs: number | null;
  rejected: number | null;
}
export interface HostIIS {
  sites: IISSite[];
  pools: IISPool[];
  requests: SpanMetricSeries[];
  connections: SpanMetricSeries[];
  rejectedPerMin: SpanMetricSeries[];
  /** Havuz başına bekleyen istek; yayın sırasında eski podun cevabında yok. */
  queue?: SpanMetricSeries[];
  network: SpanMetricSeries[];
}
/** readMs / writeMs: son 15 dk'da işlem başına süre; yoksa ölçülemedi ya da işlem olmadı. */
export interface HostDisk { name: string; usedPct: number; freeBytes: number; totalBytes: number; readMs?: number; writeMs?: number }
export interface HostWindows { processorQueue: SpanMetricSeries[]; pageFilePct: SpanMetricSeries[]; committedBytes: SpanMetricSeries[] }
export interface HostStack {
  host: string;
  /** Sunucunun kendi servis adı (olay günlüğü bu adla yazılır); yoksa host adı. */
  service?: string;
  kind: 'iis' | 'windows' | '';
  iis?: HostIIS;
  windows?: HostWindows;
  disks: HostDisk[];
  /** Disk başına doluluk yüzdesi, aralık boyunca. */
  diskUsed?: SpanMetricSeries[];
  diskIO: SpanMetricSeries[];
  network: SpanMetricSeries[];
  /** Ajanın bildirdiği işletim sistemi metni. */
  osText?: string;
  /** Sunucuya kurulu Coremetry ajanının sürümü; kayıtlı ajan yoksa yok. */
  agentVersion?: string;
  /** Doluysa bu ad bir pod; ref yalnız tek kesin eşleşmede. */
  pod?: { matches: number; ref?: HostPodRef };
  /** Okunamayan aileler; boş gelen bölüm bunlardaysa "yok" değil "denetlenemedi". */
  failed?: HostStackPart[];
}
/** GET /api/hosts/services — Windows servisleri; sıra: hatayla durmuş, durmuş, geçişte, çalışan. Go: internal/api/host_services.go. */
export interface HostService {
  name: string;
  display: string;
  state: 'running' | 'stopped' | 'failed' | 'paused' | 'changing';
  /** Windows onu sunucuyla birlikte başlatır. */
  auto: boolean;
  /** Yalnız failed: Windows hata kodu ve en az ne kadardır. */
  exitCode?: string;
  sinceSec?: number;
  /** Problem açılan duruş. */
  alarming?: boolean;
}
export type HostStackPart = 'iis' | 'disks' | 'diskIO' | 'network' | 'windows' | 'diskLatency';
/** GET /api/hosts/logs — /api/logs biçimi + satırların kaynağı. Go: internal/api/host_logs.go. */
export interface HostLogsResponse extends LogsResponse {
  /** server_logs = ayrı sunucu logları tablosu; logs = ana log deposu. */
  source: 'server_logs' | 'logs';
  logsBackend: string;
  /** server_logs iken: tablo pencerenin başını örtmüyor, bu andan eski olaylar listede eksik olabilir. */
  completeFrom?: string;
  /** Ayrı tablo açık ve hazır, ama bu sunucudan hiç kayıt gelmemiş. */
  neverSeen?: boolean;
}
/** GET /api/hosts/events — önemli Windows olayları. Go: internal/api/windows_events.go. */
export interface WindowsEvent {
  time: number; // ns
  host: string;
  kind: string;
  reason?: string;
  provider: string;
  eventId: number;
  /** Yalnız kanıtlıysa dolu. */
  pool?: string;
  app?: string;
  module?: string;
  winService?: string;
  exceptionType?: string;
  text: string;
  textCut?: boolean;
  /** İstenen havuzun ya da servisin olayı. */
  belongs: boolean;
}
export interface WindowsEvents {
  /** off = sunucu logları kapalı; no_table = tablo hazır değil; degraded = okunamadı ("olay yok" değil). */
  status: 'off' | 'no_table' | 'none' | 'ok' | 'degraded';
  events: WindowsEvent[];
  truncated?: boolean;
  completeFrom?: string;
  /** Henüz hiç kayıt yollamamış sunucular. */
  neverSeen?: string[];
}
export interface HostAttentionItem { kind: 'pool_stopped' | 'disk_full' | 'service_failed'; name: string; pct?: number }
/** diskRead false = disk temiz değil, okunmadı. */
export interface HostAttention { host: string; kind: 'iis' | 'windows' | ''; items: HostAttentionItem[]; diskRead: boolean; /** Windows hizmetleri okunamadı. */ servicesUnread?: boolean }
// GET /api/hosts/kinds (internal/api/host_kinds.go HostKinds) — yalnız
// bildirilen değer; boş alan = bilinmiyor. pod yalnız tek kesin eşleşmede dolar.
export interface HostPodRef { clusterId: string; cluster: string; namespace: string; name: string; node?: string }
export interface HostKind {
  host: string;
  osType?: string;
  osText?: string;
  /** Sunucuya kurulu Coremetry ajanının sürümü; kayıtlı ajan yoksa yok. */
  agentVersion?: string;
  podMatches?: number;
  pod?: HostPodRef;
  /** Eşleşme yokken: metrik pod olduğunu bildirdi / pod mu sunucu mu belirsiz (osType, osText boş). */
  podState?: 'reported' | 'unknown';
  middleware?: 'jboss'[];
}
export interface HostKindsGap { source: 'pods' | 'os' | 'jboss' | 'agents'; cluster?: string; reason: 'timeout' | 'error' | 'empty' }
export interface HostKinds { hosts: HostKind[]; missing: HostKindsGap[] }
// GET /api/hosts/app-usage (internal/api/host_app.go HostAppUsage): sürecin kendi
// ölçümü, son 1 saatin son değeri. null = uygulama o ölçümü göndermiyor.
export interface HostAppService {
  service: string;
  runtime?: 'jvm' | 'dotnet' | 'process';
  cpuPct: number | null;
  /** cpuPct'in paydası: uygulamanın gördüğü çekirdek. */
  cpuCount: number | null;
  memBytes: number | null;
  heapBytes: number | null;
  nonHeapBytes: number | null;
  heapLimitBytes: number | null;
  lastSeen: number; // unix ns
}
export interface HostAppReading {
  host: string;
  services: HostAppService[];
  /** Bu adı taşıyan ayrı pod sayısı (yalnız 1'den çoksa). */
  places?: number;
  /** Hangisinin sorulduğu ayırt edilemedi: services boş döner. */
  ambiguous?: boolean;
  /** Okunamayan parçalar. */
  failed?: ('cpu' | 'memory' | 'limits' | 'cores' | 'place')[];
}
// GET /api/hosts/place (HostPlace): bu ad bir pod mu, hangi cluster'da.
export interface HostPlace { host: string; matches: number; pod: HostPodRef | null; reported: boolean; /** Pod listesi okunamayan cluster'lar. */ unread?: string[] }

// GET /api/entity/neighbours (mcptools.EntityNeighbours) — yalnız önyüzün
// okuduğu alanlar. hosts = servisi koşturan K8s dışı host'lar (host: id'leri).
export interface EntityNeighbours {
  services?: string[];
  pods?: string[];
  pod_count?: number;
  hosts?: string[];
  note?: string;
}

// AnnotationItem — v0.9.394/395 annotation şeridi olay modeli
// (backend api/annotation_routes.go ile birebir).
export interface AnnotationItem {
  ts: number; // unix ns
  kind: 'deploy' | 'rollout' | 'alert_fired' | 'alert_resolved' | 'anomaly' | 'event';
  title: string;
  service?: string;
  targetType?: 'problem' | 'anomaly' | 'event' | 'rollout';
  targetId?: string;
  link?: string;
  version?: string; // v0.10.2721 — deploy / rollout'un getirdiği sürüm (yeniden başlatmada yok)
}
export interface AnnotationsResponse {
  /** Okunamayan bölümler: problems | anomalies | events. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  items: AnnotationItem[] | null;
  truncated: boolean;
  changesPending?: boolean; // deploy okuması sunucuda sürüyor: birazdan yeniden sor
  changesFailed?: boolean;  // deploy ya da rollout okunamadı: liste eksik
}

// v0.9.638 — /traces "Toplamı göster" sayısı.
//
// reason DOLU ise sayı YOK ve sebebi var: bazı şekiller (süre filtresi,
// servis+post-agg, MV'yi kapatan filtreler) trace_summary_5m'de ucuza
// sayılamıyor. "Yanlış sayı, sayı yokluğundan kötüdür" ilkesinin
// devamı — pahalı bir sayı da dürüst bir retten kötüdür.
//
// atLeast: tavana değildi, gerçek sayı DAHA BÜYÜK ("10.000+").
export interface TraceCountResponse {
  value: number;
  atLeast: boolean;
  reason?: 'raw-path-filter' | 'duration-filter' | 'service+filter' | 'trace-exclude';
  // 2026-12-18 — sayılan trace'lerin span toplamı (atLeast onu da kapsar).
  // YOK = bu yolda gerçek toplam yok (servis / hata / kök filtresi, eski
  // sunucu): satır ekrandaki trace'lerin spanCount toplamını yazar.
  spans?: number;
}

// v0.10.1082 — GET /api/traces/error-histogram zarfı (Go:
// api/trace_error_histogram.go traceErrorHistogramPayload). Errors + span-düzeyi
// çipte /traces şeridi listeyle AYNI kümeyi sayar. Seri şekli metric-batch'inki;
// mode 'span' = çipe uyan hatalı span'ler, 'trace' = listenin aday trace'leri
// (başlangıç kovasında). capped: aday kümesi tavana çarptı (en yeni N trace).
export interface TraceErrorHistogramResponse {
  series: { count: SpanMetricSeries[]; errors: SpanMetricSeries[]; rt: SpanMetricSeries[] };
  stepSeconds: number;
  /** v0.10.1801 — 'chip': Errors kapalı, servis + ≥2 çip; listenin trace'leri. */
  mode: 'span' | 'trace' | 'chip';
  capped: boolean;
  /** v0.10.1101 — "rollup" (dar rollup) | "spans" (ham); teşhis. */
  source?: 'rollup' | 'spans';
}

// v0.9.657 — dış log sistemi köprü şablonları (v0.9.655 backend'i).
//
// Ortam → URL şablonu. "default" soneksiz (prod) servisler için; int/uat/
// prep servis adının SONEKİNDEN çözülüyor. Şablon {value} yer tutucusunu
// taşımak zorunda — backend doğruluyor.
export interface CorrelationLinkSettings {
  templates: Record<string, string>;
  placeholder: string;
  envs: string[];
  // v0.9.1142 — OPSİYONEL zaman yer tutucuları ({from}/{to}/{from_ms}/
  // {to_ms}). Liste SUNUCUDAN geliyor ki ekrandaki ipucu ile gerçek
  // çözümleyici ayrışmasın (placeholder ile aynı doktrin).
  timePlaceholders?: string[];
  // reqidTz — yapılandırılmış request kimliğinin İÇİNDEKİ zamanın saat
  // dilimi (IANA adı). Boş = reqidTzDefault.
  reqidTz?: string;
  reqidTzDefault?: string;
}

// v0.9.775 — exception triyaj basamağının pencereleri (backend:
// chstore.ExceptionTriageConfig / system_settings key "exception_triage").
//
// Sabit olarak üç kez öteledikten sonra (v0.9.627, v0.9.699, 2026-08-08)
// operatörün eline verildi: "ne kadar taze hâlâ acildir" filoya ve nöbet
// devrine göre değişiyor, kodda tahmin edilecek bir şey değil.
export interface ExceptionTriageConfig {
  // Patlamanın P1 kaldığı tazelik penceresi (saat). Aynı pencere,
  // patlama olmayan ama ≥100 hacimli grupların P2 kapısı için de
  // kullanılır — iki kapı ayrı sabitlere bağlıysa satır P2'yi atlayıp
  // P3'e düşüyor (v0.9.699).
  p1FreshHours: number;
  // Patlamanın P2 ("bugün") kaldığı pencere; sonrası P3. p1FreshHours'tan
  // küçük olamaz.
  p2SameDayHours: number;
  // Yeni olay görmeyen açık/ack'li bir grubun kendiliğinden resolved'a
  // geçmesi için gereken sessizlik (saat).
  staleResolveHours: number;
  // v0.9.1188 — PATLAMA kapıları. Öncesi kodda gömülüydü (200/dk, 1000) ve
  // bu sınıfın DÖRDÜNCÜ bildirimi tam oradan geldi: 2.374 olay / 13dk =
  // 180,5/dk kapıyı %10 farkla kaçırdı. Pencereleri ayarlanabilir yapıp
  // eşiği gömülü bırakmak duvarı kaldırmadı, yerini değiştirdi.
  burstMinRate: number;
  burstMinTotal: number;
  // v0.9.1189 — patlama SAYILMAYAN ama hacimli bir grubun P1 eşiği.
  // Öncesi 5 DAKİKALIK bir uçurumun ardındaydı; artık p1FreshHours
  // penceresini kullanıyor (888 olaylık grup 1sa12dk sonra P1 olamıyordu).
  p1MinOccurrences: number;
  // true: P1'e giriş kuralı kapalı, eski kural geçerli. Yok / false = yeni kural.
  p1OldRule?: boolean;
  // v0.9.1194 — FIRTINA: bu pencerede (dk) bu kadar FARKLI servis yeni
  // exception grubu açarsa tek bir P1 problemi açılır (25 sn'de 9 servis
  // vakası — hiçbiri tek başına eşik geçmiyordu).
  stormWindowMinutes: number;
  stormMinServices: number;
  // v0.10.1092 — Oracle hata tablosu gruplarının (ora:) hacim P1 eşiği
  // (p1MinOccurrences'ın Oracle ikizi). 2026-12-05: son 1 sa > eşik VE
  // (≥ 3 × olağan saat ya da yeni grup) = P1, durgun akış P2; varsayılan 30.
  oracleP1MinOccurrences?: number;
}

// Eski ve yeni P1 kuralının sayımı (backend: api.exceptionP1Preview,
// GET /api/settings/exception-triage/p1-preview). now = eski kuralda P1; chronic
// dışındaki nedenler yeni kuralda P1 kalanlar. active: yeni kural uygulanıyor.
export interface ExceptionP1Counts {
  now: number; new: number; returned: number; burst: number; surge: number; chronic: number;
}
export interface ExceptionP1Preview {
  exceptions: ExceptionP1Counts;
  httpErrors: ExceptionP1Counts;
  active: boolean;
  tracked: boolean;
  capped: boolean;
  p1MinOccurrences: number;
  entryDays: number;
  surgeFactor: number;
  surgeMinHour: number;
}

// v0.9.838 — ALERT PROBLEMİ öncelik merdiveninin vidaları (backend:
// chstore.ProblemPriorityConfig / system_settings key "problem_priority").
//
// ExceptionTriageConfig'ten AYRI hat: o exception gruplarının, bu alert
// kurallarının (threshold + SLO burn) P1/P2/P3 basamağı. Operatör-
// bildirimli: "hâlâ çok fazla alert rule'dan P1 geliyor" — prod'da 29
// critical'in 22'si P1'di. Varsayılanlar v0.9.838 öncesi sabitlerin
// birebir aynısı; bu sürüm davranış değil VİDA getirdi.
export interface ProblemPriorityConfig {
  // Büyük ihlal kapısı: değer eşiğin bu kadar katına çıktığında
  // (">" kuralları) ya da bu kadar katı altına düştüğünde ("<" kuralları,
  // oran ters çevrilir) ihlal büyük sayılır. critical + büyük ihlal = P1,
  // warning + büyük ihlal = P2. Varsayılan 2.0, alt sınır 1.1.
  bigBreachRatio: number;
  // Bir critical problem bu kadar saattir AÇIKSA tek başına P1'e terfi
  // eder. Varsayılan 4. 0 = terfi tamamen kapalı.
  staleCriticalHours: number;
  // v0.10.1072 — BİLDİRİM önceliğinin istisna listesi: kaynak kimliği (Problem
  // ruleId; incident için "incident:<severity>") bu glob'lardan birine uyan
  // Problem bildirimde kendi P1/P2'sini korur, gerisi P3 sayılır (ekran hep
  // kaynağın önceliğini gösterir, 2027-01-01). Sunucu her zaman somut liste
  // döner; boş liste = istisna kapalı. Ayar ekranında salt-okunur.
  inboxKeepSourcePriority?: string[];
  // v0.10.1081 — SLO burn-rate alarmı Problem (ve incident / bildirim) üretsin
  // mi. Yok / null / false = KAPALI (varsayılan; operatör: "SLO burn rate
  // problem olmasın"). SLO sayfası ve burn grafikleri bundan bağımsız.
  sloBurnProblems?: boolean | null;
}

// v0.9.797 — metrik route dışlama kuralı (backend:
// chstore.MetricExclusionRule / system_settings key "metric_exclusions").
//
// Healthcheck / probe route'ları grafiklerden düşürmek için. İki kademe:
// okuma filtresi HER ZAMAN (geçmiş dahil, geri alınabilir) ve opsiyonel
// ingest drop'u (kural başına çekbox — yazılmayan datapoint geri gelmez).
export interface MetricExclusionRule {
  // Tam metrik adı ya da '*' (her metrik).
  metric: string;
  // Bugün yalnız 'http.route'. Alan modelde: genişletme bir şema
  // değişikliği değil bir doğrulama gevşetmesi olsun.
  attrKey?: string;
  // RE2 deseni, ANKORSUZ: '/health' yolun herhangi bir yerinde eşleşir.
  // Tam eşleşme için ^...$ yazılır.
  pattern: string;
  // Datapoint hiç yazılmasın. Türetilmiş bir Pipeline kuralı olarak
  // uygulanır (tek drop motoru) — Settings → Pipeline'da da görünür.
  dropAtIngest?: boolean;
}

export interface MetricExclusions {
  rules: MetricExclusionRule[];
}

// v0.9.800 — anomali dedektörünün İZLEDİĞİ metrik seti (backend:
// chstore.AnomalyTrackedConfig / system_settings key "anomaly_tracked").
//
// Anahtarlar metrik ADLARI (error_rate / p99_ms / request_rate), alan
// adları değil — o yüzden snake_case: aynı kimlikler alarm kurallarında
// da bu yazımla geçiyor (alerts/constants.ts). Sunucu her zaman kanonik
// üçlüyü döndürür; bilinmeyen anahtar okuma yolunda düşürülür.
//
// Varsayılan: error_rate + p99_ms açık, request_rate KAPALI (operatör
// 2026-08-09: request_rate anomalileri false-pozitif).
export type AnomalyTrackedConfig = Record<string, boolean>;

// v0.9.826 — anomali dedektörünün EŞİKLERİ (backend:
// chstore.AnomalySensitivityConfig / system_settings key
// "anomaly_sensitivity").
//
// anomaly_tracked'in kardeşi: o hangi metriğin ÖLÇÜLECEĞİNİ ayarlar,
// bu ölçülenin ne zaman OLAY sayılacağını.
//
// Beş alan da BİRLİKTE "bu sapma bir olay mı" sorusunu cevaplıyor ama
// farklı boşlukları kapatıyorlar; biri diğerinin yerine geçmez. 0 =
// vida kapalı (meşru bir istek); negatif değer sunucuda varsayılana
// döner.
export interface AnomalyMetricSensitivity {
  // Göreli değişim tabanı: |current-median|/|median|.
  floorPct: number;
  // Mutlak DEĞER tabanı — current bunun altındaysa yükseliş yönlü
  // anomali açılmaz. Düşüşleri etkilemez.
  absFloor: number;
  // Mutlak FARK tabanı — |current-median| bunun altındaysa açılmaz.
  minAbsDelta: number;
  // MAD'in alt sınırı, MAX olarak uygulanır. Sıkı baseline'da z'nin
  // patlamasını engeller.
  minMAD: number;
  // Hacim kapısı (istek/sn) — son bucket bunun altındaysa AÇILMAZ.
  // Çözülmeye uygulanmaz.
  minBaselineRate: number;
}

/** v0.10.1091 — yaygın yavaşlama hızlı yolunun vidaları (Go
 *  chstore.ServiceSlowdownConfig). Aralık dışı değer sunucuda varsayılana döner. */
// v0.10.1518 — sürekli teknik hata (5xx) yükselişi kuralının vidaları
// (backend: chstore.ErrorRampConfig). Aralıklar chstore.NormalizeErrorRamp ile
// birebir (aralık dışı değer sunucuda VARSAYILANA döner, kelepçelenmez) —
// tek kaynak pages/settings/errorRamp.ts ERROR_RAMP_BOUNDS (Go pin testi var).
export interface ErrorRampConfig {
  /** Yok = AÇIK; okuma `!== false`. */
  enabled?: boolean;
  /** Oranın eşik üstünde kalması gereken ardışık tamamlanmış 5 dk kova (vars. 6, 2–24). */
  windowBuckets: number;
  /** Kova oranı ≥ bu kat × taban medyanı (vars. 2, 1.2–50). */
  ratioFactor: number;
  /** Kova oranının mutlak tabanı, yüzde (vars. 0.2, 0.01–50). */
  minRatioPct: number;
  /** Kova başına teknik hata hızı tabanı, hata/sn (vars. 1, 0.05–100000). */
  minErrorsPerSec: number;
}

export interface ServiceSlowdownConfig {
  /** Yok = AÇIK; okuma `!== false`. */
  enabled?: boolean;
  /** Aynı kovada tabanları geçen en az operasyon (vars. 3, 2–20). */
  minOps: number;
  /** Operasyon başına kovadaki en az çağrı (vars. 30). */
  minCallsPerOp: number;
  /** Operasyon p99 mutlak tabanı, ms (vars. 5000) — grafik çizgisi ve yavaş
   *  trace süzgeci (Problem'in threshold'u en yavaş operasyonun kendi tabanı). */
  minP99Ms: number;
  /** p99 ≥ bu kat × operasyonun 24 sa tabanı (vars. 20). */
  riseFactor: number;
  /** Servisin kovadaki toplam çağrısı (vars. 100). */
  minCallsTotal: number;
  /** Trafik çöküşü kolu: önceki saatin ortalamasına göre düşüş yüzdesi (vars. 40). */
  dropPct: number;
  /** Kapanış için ardışık temiz kova (vars. 2). */
  clearBuckets: number;
  /** Tik başına en çok yeni Problem (vars. 10). */
  maxNewPerTick: number;
}

// v0.10.1483 — özel gün türü ve satırı (tarihler UTC günü, YYYY-MM-DD).
export type AnomalySpecialDayKind = 'holiday' | 'half-day' | 'month-end-like';
export interface AnomalySpecialDay {
  from: string;
  to?: string;
  label: string;
  kind: AnomalySpecialDayKind;
}
export interface AnomalyCalendarConfig {
  days: AnomalySpecialDay[];
  monthEndAuto: boolean;
  monthEndBusinessDays: number;
  // v0.10.1490 — özel günlerin yerel günü (IANA adı); boş/yok = UTC.
  timezone?: string;
  // v0.10.1750 — Türkiye ön ayarı: sabit resmi tatiller her yıl otomatik; ay sonu benzeri otomatik kurallar.
  fixedHolidaysTR?: boolean;
  autoRules?: { mid15: boolean; lastBusinessDay: boolean; yearEnd: boolean; preHolidayLastBusinessDay: boolean };
}

// v0.10.1826 — Incidents emekliliği (operatör kararı 2026-11-05). Go
// api.shellFeatures aynası: /api/auth/session · /api/auth/me kullanıcı
// gövdesinin `features` alanı (kabuk bir kez yükler, polling yok).
export interface ShellFeatures {
  /** Eski Incidents akışı açık mı — v0.10.2024'den beri sunucu hep false gönderir. */
  incidents?: boolean;
  /** v0.10.2498 — servis / endpoint / pod yeni görünümü (system_settings ui.entityView; sunucu varsayılanı açık, v0.10.2503); alan yoksa kapalı. */
  entityTrio?: boolean;
  /** Yeni Problem motoru devrede mi (problem_engine kipi `on`): Problems varsayılanı yalnız Problem. */
  problemEngine?: boolean;
}

// EntityTrioPodResponse — GET /api/entity-trio/pod (v0.10.2498). Go: api.entityTrioPodResp;
// kova = chstore.PodSeenBucket (entity_seen_5m; süre ORTALAMA, yüzdelik değil).
export interface EntityTrioPodResponse {
  cluster: string; namespace: string; pod: string;
  services: EntitySeenAgg[];
  buckets: { t: string; spans: number; errors: number; avgMs: number }[];
  stepSec: number; source: string;
}

// EntityViewSettings — /api/settings/entity-view (v0.10.2498). Go: chstore.EntityViewSettings.
export interface EntityViewSettings {
  newView: boolean;
  updatedBy?: string;
  updatedAt?: string;
}

// Anomali terfi ayarları (GET/PUT /api/settings/anomaly-promotion).
// v0.10.1587 — countOnlyMinCount: tabanı olmayan (yalnız sayım) olayların
// (operasyonda yeni hata, yeni log deseni) terfi sayım tabanı; yok = 20.
export interface AnomalyPromotionConfig {
  enabled: boolean;
  minPeakRatio: number;
  criticalPeakRatio: number;
  minSustainedSec: number;
  minCount: number;
  countOnlyMinCount?: number;
}

/** v0.10.1790 — chstore.AnomalySubjectKindConfig: tek özne türünün vidaları. */
export interface AnomalySubjectKindConfig {
  enabled: boolean;
  /** Servis başına en çok özne (trafiğe göre üst-N). 1–200, varsayılan 20. */
  topN: number;
  /** Tik başına toplam seri tavanı; aşımda tür o tik atlanır. 1–50000, varsayılan 2000. */
  maxSeriesPerTick: number;
  /** v0.10.1804 — YALNIZ queue: Kafka consumer lag olayının mutlak tabanı
   *  (kayıt). Cari lag altındaysa olay yok. 1–1e9, varsayılan 1000. */
  lagMinRecords?: number;
}

/** v0.10.1804 — özne olayının metriği (`pattern` = metrik ya da "metrik @ kimlik").
 *  consumer_lag: queue öznesinin VM Kafka lag'i (kayıt). */
export type SubjectMetric = 'error_rate' | 'p95_ms' | 'p99_ms' | 'request_rate' | 'consumer_lag';

/** v0.10.1790 — chstore.AnomalySubjectsConfig. */
export interface AnomalySubjectsConfig {
  endpoint: AnomalySubjectKindConfig;
  db: AnomalySubjectKindConfig;
  queue: AnomalySubjectKindConfig;
  /** v0.10.1797 (Davis FAZ 3) — özne olayının Problem'e terfi kipi. Yok /
   *  bilinmeyen = 'off'; sunucu bilinmeyeni PUT'ta reddeder. */
  promotionMode?: SubjectPromotionMode;
  /** v0.10.1798 — terfi kapısı: en az sürme (sn, 60–86400, varsayılan 600)
   *  ve bölüm tepesinin tabana oranı (1–1000, varsayılan 2). */
  promotionMinSustainedSec?: number;
  promotionMinRatio?: number;
}

/** v0.10.1797 — chstore.SubjectPromotion*: off (terfi yok) | shadow (Problem
 *  açılmaz, olaya iz düşer) | live (Problem açılır). */
export type SubjectPromotionMode = 'off' | 'shadow' | 'live';

export interface AnomalySensitivityConfig {
  metrics: Record<string, AnomalyMetricSensitivity>;
  // Açılmak için üst üste ateşlemesi gereken 5-dk bucket sayısı.
  dwellBuckets: number;
  // v0.10.587 — dış seri hattında (Oracle) tek tikte açılabilecek
  // YENİ Problem sayısı; aşımda tek özet Problem. 0 = varsayılan (20).
  externalOpenCapPerTick?: number;
  // Bu |z|'nin üstü critical. Dedektör YALNIZ critical verdict'te
  // Problem açtığı için (v0.9.193) bu fiilen açılma eşiğidir.
  criticalZ: number;
  // v0.10.2087 — opLatency / opLatencyDwellBuckets / opLatencyMinAffected
  // trace_op_latency dedektörüyle birlikte silindi (operatör kararı 2026-11-13).
  // v0.10.2270 — traceOpDwellBuckets / logPatternDwellBuckets / behavior
  // eski log_pattern, trace_op ve davranış motoru dedektörleriyle silindi.
  // v0.10.1091 — yaygın yavaşlama hızlı yolu (`svc-slowdown:<servis>`, operatör
  // onaylı). Bölüm yoksa sunucu varsayılanlarla doldurur; enabled okuması
  // `!== false` (backend *bool, yok = AÇIK).
  serviceSlowdown?: ServiceSlowdownConfig;
  // v0.10.1518 — teknik hata (5xx) oranının SÜREKLİ yükselişi kuralı
  // (`anomaly:<svc>:error_rate` satırını açar). Bölüm yoksa (eski backend)
  // sunucu varsayılanları; enabled okuması `!== false` (backend *bool, yok = AÇIK).
  errorRamp?: ErrorRampConfig;
  // v0.10.1483 — mevsimsel baseline'ların takvim etkileri (özel günler +
  // otomatik ay sonu). Bölüm yoksa (eski backend) takvim yok.
  calendar?: AnomalyCalendarConfig;
  // v0.10.700 — kök neden hipotezinde zamansal çarpan: 'shadow' (varsayılan,
  // yok dahil) yalnız yazar, 'on' skoru çarpar. Okuma `=== 'on'`.
  temporalRanking?: 'shadow' | 'on';
  // v0.10.1478 — metrik dedektörünün RED serisi kaynağı:
  // 'auto' (varsayılan, yok dahil) = VictoriaMetrics yapılandırılmışsa ve
  // servisin OTel HTTP/gRPC sunucu histogramı varsa ÖRNEKLENMEMİŞ VM serisi,
  // yoksa span; 'span' = eski davranış (geri alma). Okuma `=== 'span'`.
  redSource?: 'auto' | 'span';
  // v0.10.1478 — VM serisinin ortam kapsamı ('' = tüm ortamlar).
  redSourceEnv?: string;
  // v0.10.1489 — ALARM KURALLARININ ölçü kaynağı: 'auto' (varsayılan, yok
  // dahil) = VM varsa ve servisin HTTP/gRPC sunucu histogramı varsa örneklenmemiş
  // pencere, yoksa span; 'span' = eski davranış (geri alma). Okuma `=== 'span'`.
  alertSource?: 'auto' | 'span';
  // v0.10.1790 — Davis FAZ 1.2: endpoint / db / queue özne tabanları. Bölüm
  // yoksa (eski backend) üçü kapalı; enabled okuması `=== true`.
  subjects?: AnomalySubjectsConfig;
  // v0.10.1790 — mevsimsel gün sınıfının IANA dilimi; yoksa Europe/Istanbul
  // (karar 3). Bilinmeyen ad PUT'ta 400.
  seasonalTimezone?: string;
  /** v0.10.890 (paritesi #4 dilim 2) — JVM heap bandı → Problem vidaları
   *  (chstore.AnomalyRuntimeConfig). heapMode varsayılan 'off'; 'on' Problem'i
   *  v0.10.892'den itibaren açar (öncesinde gölge gibi). */
  runtime?: AnomalyRuntimeConfig;
  /** v0.10.1039 — batch servis ad kalıpları (backend *[]string): adında biri
   *  geçen (ASCII büyük-küçük duyarsız alt dizgi) servislerde yük artışı
   *  anomali sayılmaz. YOK = varsayılan ['-batch']; BOŞ dizi = kural KAPALI —
   *  ikisi farklı, boş liste `[]` olarak gönderilmeli (alanı atlamak
   *  varsayılanı geri getirir). Sunucu normalize eder (küçük harf, tekrar,
   *  <3 karakter, tavan 10). Metin ↔ liste: pages/settings/batchPatterns.ts. */
  batchServicePatterns?: string[];
}

export interface AnomalyRuntimeConfig {
  heapMode?: 'off' | 'shadow' | 'on';
  heapSource?: 'auto' | 'vm' | 'ch';
  heapMinMAD: number;        // puan (varsayılan 2)
  heapFloorPct: number;      // 0..1 (varsayılan 0.10)
  heapMinAbsDelta: number;   // puan (varsayılan 5)
  heapSilentBuckets: number; // kova (varsayılan 3)
  heapMaxPods: number;       // halka/okuma tavanı (varsayılan 5000)
}

// BehaviorChangeDetails — `behavior_change` kindli bir AnomalyEvent'in
// `sample` alanındaki JSON. Backend: (silinen, v0.10.2270) davranış motoru;
// yalnız geçmiş satırların çekmecesi için kalır.
//
// Neden `sample`: yeni kolon/tablo açmamak için (invariant #5 ile aynı
// duruş). Alan zaten "tespit anında yakalanan kanıt" demek; log/trace
// kindlerinde serbest metin, burada yapılandırılmış kanıt.
//
// Ayrıştırma DAİMA try/catch ile: eski bir satır ya da elle düzenlenmiş
// bir kayıt geçerli JSON olmayabilir ve çekmece ham metne düşmeli,
// patlamamalı.
export interface BehaviorChangeDetails {
  metric: string;
  signal: 'seasonal' | 'regime';
  direction: 'up' | 'down';
  ratio: number;
  z: number;
  baseline: number;
  current: number;
  unit: string;
  hourOfWeek: number;   // 0..167, UTC, pazartesi=0
  dwell: number;        // kaç 5-dk dilim sürdü
  onsetNs: number;      // kaymanın başlangıcı
  deploy?: { version: string; ageSeconds: number };
}

// ── ServiceCharts AI çekmecesi (v0.9.1031, onaylı mockup) ──────────────
// Eski /api/copilot/explain-charts yanıtı (uç 2026-12-19'da silindi; tipler
// arşivdeki charts_signals bloğunu çizen ChartsSignalsCard için). Anlatım ile KANIT
// (signals) AYRI yollardan gelir: sinyaller CH'den deterministik toplanır,
// yalnız düzyazı LLM'den. Model hata verse bile tablo doğru kalır.

export interface ChartDeploySignal {
  timeUnixNs: number;
  /** "deploy" (sürüm değişti) | "restart" (aynı sürüm, pod değişti) */
  kind: string;
  versionBefore?: string;
  versionAfter?: string;
  podsReplaced: number;
}

export interface ChartProblemSignal {
  id: string;
  title: string;
  severity: string;
  priority?: string;
  startedAt: number;
  metric?: string;
  value: number;
  threshold: number;
}

export interface ChartAnomalySignal {
  id: string;
  kind: string;
  pattern: string;
  startedAt: number;
  peakRatio: number;
  status: string;
}

/** Bir operasyonun pencere vs bir-önceki-eş-pencere değişimi. */
export interface OpDelta {
  name: string;
  calls: number;
  /** cur.p95 / prior.p95 — 1 = değişim yok, 0 = ölçülemedi (asla Infinity). */
  p95Ratio: number;
  /** Hata oranı farkı YÜZDE PUANI (backend ErrorRate 0..100 ölçeğinde). */
  errDeltaPp: number;
  /** Önceki pencerede hiç görülmemiş operasyon. */
  isNew?: boolean;
}

export interface ServiceChartsSignals {
  deploy?: ChartDeploySignal;
  problems?: ChartProblemSignal[];
  anomalies?: ChartAnomalySignal[];
  opDeltas?: OpDelta[];
  /** "En kötü N" listesine girmeyen operasyon sayısı ("diğer M: değişim yok"). */
  otherOps: number;
}

// v0.10.1407 — ServiceChartsExplain (HTTP yanıtının istemci tipi) silindi: ✨
// grafik açıklaması sohbet turu, sinyaller `charts_signals` bloğunda
// (ChartsSignalsBlockPayload).

// ── LOG ARTIŞI (v0.10.1284, AI SRE Faz 1a) — mcptools.LogSpikeResult ──
/** Tespit edilen / verilen artış + taban (unix ms). factor 0 = taban hızı 0 (oran tanımsız). */
export interface LogSpikeWindow {
  fromMs: number; toMs: number; source: 'given' | 'detected' | 'level_shift' | string;
  factor: number; ratePerMinSpike: number; ratePerMinBase: number;
  baseFromMs: number; baseToMs: number; spikeCount: number; baseCount: number; bucketS: number;
}
/** Artışın fazlasını taşıyan değer (sunucu sıralı, ≤5). */
export interface LogSpikeContributor {
  rank: number; dim: string; value: string; spikeCount: number; baseCount: number;
  sharePct: number; spikePct: number; basePct: number; liftPts: number;
  new?: boolean; baseUnknown?: boolean; reason: string;
}
/** Boyut durumu: okunamadı (error/timeout/degraded) ≠ yok (empty). */
export interface LogSpikeDim { dim: string; field?: string; state: string; note?: string }
export interface LogSpikeSample { tsMs: number; severity: string; service?: string; pod?: string; traceId?: string; body: string }
export interface LogSpikeResult {
  tool: string; ok: boolean; partial: boolean; empty?: boolean; message?: string;
  error?: { code: string; message: string };
  warnings?: string[];
  request: Record<string, unknown>;
  spike?: LogSpikeWindow;
  contributors: LogSpikeContributor[];
  contributorsHasMore?: boolean;
  dims: LogSpikeDim[];
  data: {
    /** [kova başı unix ms, toplam, ERROR] */
    histogram: [number, number, number][];
    samples: LogSpikeSample[];
  };
}
// v0.10.1407 — LogSpikeExplainRequest / LogSpikeExplain (HTTP istemci tipleri)
// silindi: log artışı açıklaması sohbet turu, kanıt `log_spike` bloğunda
// (LogSpikeBlockPayload).

// ── ROLLOUTS (v0.10.201) — chstore.RolloutRow / RolloutStats / rollout.Run ──
/** workload_rollouts satırı; zamanlar ms (0 = yok). Ad WorkloadRollout:
 * eski `Rollout` (pod-churn deploy/restart marker'ı, v0.8.405) ile çakışmasın. */
/** 2026-12-18 — GET /api/services-last-deploy (Go servicesLastDeployResponse):
 *  servis → en son rollout satırı (rollout'u bilinmeyen servis anahtarda yok).
 *  enabled=false: Rollouts kapalı. from/to ms (rollout penceresi). */
export interface ServicesLastDeploy {
  enabled: boolean;
  from: number;
  to: number;
  services: Record<string, WorkloadRollout>;
}

export interface WorkloadRollout {
  clusterId: string; namespace: string; workload: string; kind: string; revision: string;
  startedAt: number; status: 'in_progress' | 'completed' | 'rolled_back' | 'superseded' | 'stalled' | string;
  prevRevision: string; image: string; imageTag: string; prevImage: string; prevImageTag: string;
  firstSpanAt: number; trafficConfirmedAt: number; ksmStartedAt: number; podsReadyAt: number; ksmNotReadySince: number; completedAt: number;
  detectedBy: string; spanCount: number; note: string; updatedAt: number;
  /** v0.10.244 — başlangıçtan beri açık ∩ rollout'un servisleri (liste yükleyicisi; çekmece sayımıyla aynı). */
  problemsCaused?: number;
  /** v0.10.1420 — iş yükünün span'lerde görülen servisi (Workload hücresinin birincil tıkı; ad = workload kazanır, yoksa alfabetik ilk)
   *  ve tüm servisleri (alfabetik, ≤20). Eşleşme yoksa ikisi de YOK → hücre entity sayfasına düşer. */
  service?: string; services?: string[];
  /** v0.10.984 — Rollouts v2 P2.3: satır rollout_events'ten geldiyse (chstore.RolloutV2Fields; v1 satırında YOK).
   *  generation + incarnationAt (ms) + kind = 6 parçalı ?rollout= anahtarı. `status` yine v1 sözlüğünde; ham v2 durumu v2Status. */
  incarnationAt?: number; generation?: number;
  v2Status?: 'progressing' | 'succeeded' | 'stuck' | 'rolled_back' | 'superseded' | string;
  /** rollout | config | rollback | initial (KSM dedektörü, §10.3.1). */
  changeType?: 'rollout' | 'config' | 'rollback' | 'initial' | string;
  observedGeneration?: number; specReplicas?: number; updatedReplicas?: number; availableReplicas?: number;
  /** Tam imaj referansları (sıralı); image/imageTag bunların ilkinden. */
  images?: string[]; prevImages?: string[];
  versionTag?: string;
  /** progress_deadline | timeout | '' */
  stuckReason?: string;
  succeededAt?: number; stuckAt?: number; finishedAt?: number;
  /** v0.10.1445 — git kaynağı (Argo CD senkron webhook'u; okuma anında). Yalnız v2 satırında ve Argo entegrasyonu açıkken. */
  origin?: RolloutOrigin;
}
/** v0.10.1445 — rollout.RolloutOrigin aynası. rollback = Argo daha önce senkronlanmış bir revizyona döndü;
 *  redeploy_older = iki kaynaktan yalnız biri "geri" diyor: YENİ git revizyonu ama yapı eski sürüme döndü, ya da Argo daha
 *  önce senkronlanmış bir revizyona döndü ama Kubernetes türü rollback değil (rollout / config: imaj aynı olabilir);
 *  Argo kanıtı yoksa her zaman unknown. Zamanlar ms. */
export interface RolloutOrigin {
  kind: 'rollback' | 'redeploy_older' | 'forward' | 'unknown' | string;
  confidence: number;
  reason: string;
  basis: 'argocd_webhook' | 'none' | string;
  app?: { instanceId: string; appNamespace: string; appName: string; matchMethod?: string; matchClass?: string };
  prevRevision?: string; newRevision?: string;
  prevRevisionAt?: number; newRevisionAt?: number;
  /** rollback ve Argo'nun eski bir senkron revizyonuna döndüğü redeploy_older: yeni revizyonun daha önceki (ilk) senkronu. */
  firstSyncedAt?: number;
  prevTag?: string; newTag?: string;
  tagOrder?: 'older' | 'newer' | 'equal' | 'unordered' | string;
  automated?: boolean; initiator?: string;
  historyDepth?: number;
}
/** v2: true — v0.10.984, sunucu rollout_events okudu (rollouts.source="v2"); v1 cevabında anahtar yok. */
export interface RolloutListResponse { rollouts: WorkloadRollout[]; from: number; to: number; limit: number; capped?: boolean; note?: string; noteMsg?: StdMsg; disabled?: boolean; v2?: boolean;
  /** v0.10.1262 — sunucuda gizlenen platform namespace glob'ları (system_settings["rollouts"].excludeNamespaces; viewer de görür)
   *  ve bu cevapta uygulandı mı (açık ?namespace= süzgecinde false — açık süzgeç kazanır). */
  excludeNamespaces?: string[]; excludeApplied?: boolean }
export interface RolloutWorkloadN { clusterId: string; namespace: string; workload: string; n: number }
/** v0.10.1420 — GET /api/rollouts/workloads: Workload seçicisinin sunucu araması (alfabetik; capped = tavandan fazlası var). */
export interface RolloutWorkloadNamesResponse { names: string[]; capped?: boolean; disabled?: boolean }
export interface RolloutStats {
  total: number; completed: number; rolledBack: number; inProgress: number; stalled: number; superseded: number;
  from: number; to: number;
  perDay: number; rollbackRate: number; meanDurationSec: number; p95DurationSec: number;
  topRollback: RolloutWorkloadN[]; topDeploy: RolloutWorkloadN[]; byDay: { day: string; total: number; rolledBack: number }[];
  /** 404 {disabled:true} sentineli (queries/rollouts.ts) — hata değil, kapalı bayrak. */
  disabled?: boolean;
  /** v0.10.984 — rollout_events'ten sayıldı (completed = succeeded, inProgress = progressing, stalled = stuck). */
  v2?: boolean;
  /** v0.10.1262 — RolloutListResponse ile aynı: gizlenen platform namespace desenleri + uygulandı mı. */
  excludeNamespaces?: string[]; excludeApplied?: boolean;
}
/** rollout.Run — sunucu MarshalJSON'u camelCase + epoch-ms yazar (reconciler.go); istemci normalize ETMEZ.
 *  v0.10.984 — source=v2'de satırlar rollout_worker_runs'tan (worker="rollout-detector"): clusters = kapsam,
 *  rolloutsWritten = yazılan satır, spanMs/ksmMs 0; ek alanlar yalnız v2'de. */
export interface RolloutRun { startedAt: number; finishedAt: number; host?: string; status: string; clusters: number; rolloutsWritten: number; spanMs: number; ksmMs: number; error?: string;
  worker?: string; scopesOk?: number; seriesRead?: number; truncated?: boolean; partialResponse?: boolean; unmapped?: number; apiCalls?: number; durationMs?: number }
export interface RolloutRunsResponse { runs: RolloutRun[] }
export interface RolloutSettings { enabled: boolean; interval?: string; bucket?: string; threshold?: number; hysteresis?: number; exitHysteresis?: number; overlapMax?: string; lookback?: string; weakSignal?: boolean; stalledMin?: string; updatedAt?: number;
  /** v0.10.957 — Rollouts v2 (P1.5) vidaları. v0.10.984 (P2.3): `source` "v2" (+ enabled) iken /api/rollouts*, SSE tail,
   *  GitOps sekmesi ve servis rollout okuması rollout_events'ten; varsayılan v1. */
  source?: 'v1' | 'v2'; detectorIntervalS?: number; stuckAfter?: string; ignoreScale?: boolean; kinds?: string[]; initialEvents?: boolean; observedGenWaitTicks?: number; incarnationAbsentTicks?: number; knownRevisionsMax?: number;
  /** v0.10.1262 — liste/Toplu'dan sunucuda gizlenen namespace glob'ları; alan yok = varsayılan (openshift, openshift-*, kube-*), [] = hiçbiri. */
  excludeNamespaces?: string[] }
/** GET/PUT /api/settings/rollouts cevabı: settings + resolved (uygulanan) + defaults. */
export interface RolloutSettingsResponse { settings: RolloutSettings; resolved: Record<string, unknown>; defaults: RolloutSettings }
/** GET /api/rollout/detail (v0.10.203) — çekmece. since/generatedAt NANOSANİYE (rollout.startedAt ms'tir). */
export interface RolloutDetail { rollout: WorkloadRollout; services: ServiceReportSection[]; since: number; generatedAt: number; note?: string; noteMsg?: StdMsg }

// ── SERVİS GITOPS SEKMESİ (v0.10.981) — api/service_gitops.go serviceGitOpsResponse
// + argocd.ServiceApp / AppStatus / ServiceWorkload aynası. Zamanlar ms.
export interface ServiceGitOpsWorkload { clusterId: string; namespace: string; workload: string; clusterName?: string }
/** argocd.ServiceApp — argocd_app_info satırı + eşleme. match: manual (pin, 100) | name (tahmini). */
export interface ArgoServiceApp {
  hubClusterId: string; instanceNamespace?: string; job?: string; appNamespace: string; name: string;
  project?: string; repo?: string; destServer?: string; destNamespace?: string;
  syncStatus?: string; healthStatus?: string; operation?: string;
  /** Yoksa etiket yok (Argo < 2.9). */
  autoSync?: boolean;
  instanceId?: string; instanceName?: string;
  /** dest_server → Remote Cluster id; yoksa çözülemedi. */
  destClusterId?: string;
  match: 'manual' | 'name' | string; confidence: number;
  workloads: { clusterId: string; namespace: string; workload: string }[];
  /** Son 24 saatte tamamlanan senkronlar, faz → adet. null = okunmadı (hata / kesik sonuç); {} = senkron yok. */
  syncs24h: Record<string, number> | null;
}
export interface ServiceGitOpsHub { hubClusterId: string; hubName?: string; status: 'ok' | 'error' | 'skipped' | string; error?: string; errorMsg?: StdMsg; apps: number; truncated?: boolean }
export interface ServiceGitOpsResponse {
  service: string; rolloutsFrom: number; workloadsFrom: number; to: number;
  workloads: ServiceGitOpsWorkload[]; workloadsCapped?: boolean; unmappedClusters?: string[];
  argo: {
    configured: boolean; note?: string; noteMsg?: StdMsg; hubs: ServiceGitOpsHub[]; apps: ArgoServiceApp[]; otherInNamespace: number;
    /** v0.10.985 (Rollouts v2 P3.2) — uygulamaların kaynağı: "mapper" = argocd-metrics işçisinin eşleme tablosu
     *  (argocd_app_mapping + argocd_app_status), "live" = istek anında hub Thanos'u (v0.10.981). Argo aranmadıysa yok. */
    source?: 'mapper' | 'live';
  };
  rollouts: { enabled: boolean; note?: string; noteMsg?: StdMsg; rows: WorkloadRollout[]; capped?: boolean };
}

// K8sCoverageRow / K8sCoverage (v0.10.36) — K8s bağlam kapsama kartı,
// entity katmanı Faz 0. Bir servisin hangi k8s resource alanını YAYDIĞI.
//
// ⚠ Sayılar bir ÖRNEKLEM üzerinden (sunucu iç LIMIT uyguluyor). `sampled`
// zarfta çünkü "0 gördüm" ile "örneklem yetmedi" ayrımı operatörün
// elinde olmalı — kart sonraki fazın kabul testi olacak ve "ölçmedim"i
// "yok" diye okumak o testi çürütür.
export interface K8sCoverageRow {
  service: string;
  sampled: number;
  namespace: number;
  deployment: number;
  pod: number;
  podUid: number;
  node: number;
  container: number;
  cluster: number;
  /** v0.10.192 — rollout girdileri + cluster anahtarı ayrımı (eski önbellek yükünde yok → ?) */
  replicaset?: number;
  image?: number;
  clusterK8s?: number;
  clusterOpenshift?: number;
  /** v0.10.964 — Rollouts v2 P5.3 (docs/rollouts/v2-audit.md §9): sürüm/ortam
   *  sayaçları. Yükte yoksa (eski sunucu / eski önbellek) "ölçülmedi", 0 DEĞİL.
   *  Üçü de res_keys'te anahtar VAR mı (§11.8 T1). serviceVersion:
   *  service.version. imageTag: container.image.tag | k8s.container.image.tag
   *  (terfi kolonu okunmaz). envName: res_keys'te deployment.environment.name
   *  (eski deployment.environment sayılmaz). */
  serviceVersion?: number;
  imageTag?: number;
  envName?: number;
}

export interface K8sCoverage {
  rows: K8sCoverageRow[];
  /** İç taramanın tavanı — kapsama yargısının sınırı. */
  sampleRows: number;
  windowSec: number;
  /** Dış tavan ısırdı — bazı servisler örnekleme hiç girmemiş olabilir (v0.10.62). */
  capped?: boolean;
}

// PodRow / PodInventory (v0.10.41) — K8s entity katmanı Faz 1, okuma
// tarafı. Kimlik (namespace, pod adı); k8s.pod.uid prod'da gelmiyor.
//
// ⚠ nameStable: pod adı SABİT desende (StatefulSet, `svc-0`). true ise
// firstSeen/lastSeen İKİ ayrı pod ömrünü kapsıyor olabilir — restart'tan
// sonra aynı ad döndüğü için ömürler tek satırda birleşir. Arayüz bunu
// İLAN ETMEK zorunda; sessiz bırakmak "bu pod 40 gündür ayakta" gibi
// yanlış bir cümle üretir.
export interface PodRow {
  namespace: string;
  pod: string;
  service: string;
  node?: string;
  spans: number;
  /** ÖRNEKLEMDEKİ ilk/son span (ns) — gerçek pod ömrü değil. */
  firstSeen: number;
  lastSeen: number;
  nameStable: boolean;
}

export interface PodInventory {
  rows: PodRow[];
  sampleRows: number;
  windowSec: number;
}

// ── MCP istemcisi (v0.10.87, dilim ②) — Go: mcpclient.Snapshot ────────────
// Sunucu satırı sır taşımaz: token yerine hasToken sinyali.
export interface McpServerSnapshot {
  name: string;
  transport: string; // 'http' | 'stdio'
  url?: string;
  command?: string;
  args?: string[];
  enabled: boolean;
  hasToken: boolean;
  allowTools?: string[];
  denyTools?: string[];
  insecureSkipVerify?: boolean;
  // v0.10.803 — stdio ortam anahtarları; değerler asla dönmez.
  envKeys?: string[];
}
export interface McpServerStatus {
  server: string;
  tools: number;
  truncated?: boolean;
  fetchedAt?: string;
  err?: string;
}
export interface McpServersSnapshot {
  servers: McpServerSnapshot[];
  status?: McpServerStatus[];
}
// PUT/test gövdesindeki sunucu — token düz alan; boş/"********" saklıyı korur.
export interface McpServerInput {
  name: string;
  transport: string;
  url?: string;
  token?: string;
  command?: string;
  args?: string[];
  enabled: boolean;
  allowTools?: string[];
  denyTools?: string[];
  insecureSkipVerify?: boolean;
  // v0.10.803 — stdio ortamı KEY→VALUE; "********" saklıyı korur, boş düşürür.
  env?: Record<string, string>;
}
export interface McpServerTestResult {
  ok: boolean;
  tools: number;
  truncated?: boolean;
  error?: string;
}

// ── /traces tarihçe geri doldurma sihirbazı (v0.10.103) — Go:
// chstore.TraceBackfillDay + api.traceBackfillRun ────────────────────────
export interface TraceBackfillDay {
  day: string;        // "2026-08-26"
  // v0.10.529 — İKİSİ DE system.parts aktif satır sayısı, trace sayısı değil
  // (bir trace onlarca span satırı; MV satırı = 5 dk kovası × servis × trace).
  spanRows: number;   // ham spans partition satırı
  mvRows: number;     // trace_summary_5m iç tablosu partition satırı
  gap: boolean;       // MV ham veriye göre boş/zayıf
}
export interface TraceBackfillRun {
  running: boolean;
  startedBy?: string;
  startedAt?: number;
  doneAt?: number;
  days: string[];
  done: number;
  current?: string;
  errors?: string[];
  /** v0.10.119 — dilim sayıları ve ETA (ms). */
  parallel?: number;
  sliceSize?: string;
  sliceDone?: number;
  sliceTotal?: number;
  lastSliceMs?: number;
  avgSliceMs?: number;
  dayEtaMs?: number;
  runEtaMs?: number;
  dayStartedAt?: number;
  /** v0.10.120 — system.processes'taki koşan backfill sorguları (canlı). */
  live?: TraceBackfillProc[];
  liveError?: string;
  /** v0.10.123 — merdiven/eşzamanlılık kararları; Durdur ile iptal. */
  notes?: string[];
  cancelled?: boolean;
}
export interface TraceBackfillProc {
  host: string;
  initial: boolean;
  elapsedS: number;
  readRows: number;
  readBytes: number;
  memoryBytes: number;
  peakBytes: number;
}

// ── K8s entity katmanı (v0.10.131) — mirrors internal/api/entities.go,
// entity_routes.go, chstore/entity_queries.go, entity/syncer.go ──────────
// 2026-12-20 — Go entity.StableTypes'ın tamamı: db / queue / external çağrı
// grafiğinden (internal/entity/calls.go) gelir; ön yüz tipinde eksikti.
export type EntityType = 'cluster' | 'node' | 'namespace' | 'workload' | 'pod' | 'container' | 'service' | 'host' | 'database' | 'queue' | 'external';
/** chstore.EntityRecord */
export interface EntityRecord {
  type: EntityType;
  clusterId: string;
  id: string;
  namespace?: string;
  name: string;
  uid?: string;
  parentId?: string;
  labels?: Record<string, string>;
  source: 'thanos' | 'span';
  validFrom: string;
  validTo?: string;
  firstSeen: string;
  lastSeen: string;
  stale?: boolean;
  /** pod without uid → lifetime split relies on podGap (UI must say so). */
  nameStable?: boolean;
}
/** chstore.EntityRelationRow */
export interface EntityRelationRow {
  type: 'parent' | 'runs_on' | 'runs';
  parentId: string;
  childId: string;
  source: string;
  validFrom: string;
  validTo?: string;
  lastSeen: string;
}
/** chstore.EntitySeenAgg — entity_seen_5m özeti (pod × servis). */
export interface EntitySeenAgg {
  cluster: string;
  namespace: string;
  pod: string;
  node?: string;
  service: string;
  spans: number;
  errors: number;
  avgMs: number;
  firstSeen: string;
  lastSeen: string;
}
/** entity.Run — Go alan adları (json tag yok). */
export interface EntitySyncRun {
  ClusterID: string;
  Status: 'ok' | 'partial' | 'failed' | 'skipped';
  StartedAt: string;
  FinishedAt: string;
  EntitiesWritten: number;
  RelationsWritten: number;
  Closed: number;
  UnmappedKeys: string[] | null;
  UnmappedCounts: number[] | null;
  ThanosMs: number;
  CHMs: number;
  Error: string;
}
export interface EntityObservability {
  Ticks: number;
  ClustersOK: number;
  ClustersFailed: number;
  EntitiesWritten: number;
  RelationsWritten: number;
  LastTickMs: number;
  LastTickAt: string;
  /** v0.10.2214 (S1) — okunan satır + kısılan tazeleme, kümülatif. */
  RowsRead: number;
  RefreshSkipped: number;
}
export interface EntitySyncResponse {
  disabled?: boolean;
  runs?: EntitySyncRun[];
  workerOnThisPod?: boolean;
  observability?: EntityObservability;
}
export interface EntityClusterInfo {
  id: string;
  name: string;
  spanClusterValue: string;
  /** v0.10.139 — tüm değerler; eşleşme bunlara karşı. */
  spanClusterValues?: string[];
  lastRun?: EntitySyncRun;
}
export interface EntityClustersResponse {
  /** ["runs"]: eşleme geçmişi okunamadı, lastRun yokluğu "hiç eşlenmedi" değil. */
  failed?: string[];
  disabled?: boolean;
  clusters?: EntityClusterInfo[];
  unmapped?: EntitySyncRun;
}
export interface EntityListResponse { cluster: string; items: EntityRecord[] }
/** v0.10.2263 (Entity S6 parça 4) — GET /api/entity/log-coverage: tembel,
 *  entity başına tek sınırlı log sorgusu (son 1 saat), 15 dk önbellek.
 *  hasLogs null = bilinmiyor (note söyler). */
export interface EntityLogCoverage {
  id: string;
  hasLogs: boolean | null;
  window: string;
  checkedAt: string;
  backend?: string;
  note?: string;
}
export interface EntityDetailResponse {
  /** ["children"]: alt varlık sayıları okunamadı. */
  failed?: string[];
  entity: EntityRecord;
  /** null: eski sunucu, üstü olmayan (ör. namespace'siz servis) varlıkta. */
  parents: EntityRecord[] | null;
  children: Record<string, number>;
  lifetimes: EntityRecord[];
  node?: string;
  cluster?: { id: string; name: string };
  /** v0.10.135 — dönen ömür istenen anı KAPSIYOR mu; false = o an geçerli değildi / artık yok (en yeni ömür döner, 404 değil). */
  atMatch?: boolean;
  /** v0.10.135 — pod: aynı workload'ın diğer pod'ları (kaydın zamanında geçerli, ≤50). */
  siblings?: EntityRecord[];
  /** v0.10.135 — pod: konteyner çocukları (entity kayıtları; durum için EntityContainersResponse). */
  containers?: EntityRecord[];
  /** v0.10.1420 — istenen wl: kimliği birebir yoktu; aynı cluster/namespace/ad'ın envanter kaydına düşüldü (entity.id çözülen kimlik). */
  resolvedFrom?: string;
  /** Node envanterde yok; kayıt yalnız canlı metrikten (ömür bilgisi yok). */
  liveOnly?: boolean;
  /** host: host → servis ilişkisi (entity modeli; entity_hosts.go). */
  services?: string[];
  /** host: canlı blob'da görüldü mü / kalıcı satır var mı. */
  live?: boolean;
  stable?: boolean;
  clusterValue?: string;
}
/** thanos.ContainerStatus (v0.10.135) — KSM anlık konteyner durumu. */
export interface EntityContainerStatus {
  name: string;
  ready: boolean;
  /** kube_pod_container_status_ready serisi geldi mi; false = ready bilinmiyor. */
  readyKnown: boolean;
  restarts: number;
  waitingReason?: string;
  lastTermReason?: string;
}
export interface EntityContainersResponse {
  entity: string;
  containers: EntityContainerStatus[];
  /** Thanos hatası: 5xx değil, 200 + bu alan (panel "bilinmiyor" der). */
  error?: string;
}
export interface EntityServiceRow { service: string; pods: number; spans: number; errors: number; avgMs: number }
export interface EntityServicesResponse {
  entity: string;
  cluster?: string;
  pods: EntityRecord[];
  services: EntityServiceRow[];
  rows?: EntitySeenAgg[];
  /** v0.10.190 — namespace'siz MV satırı sayısı (collector k8s.namespace.name basmıyor; pod adıyla eşlendi). */
  nsMissingRows?: number;
}
/** chstore.EntityLatency (v0.10.139) — node/namespace giriş-span latency özeti. */
export interface EntityLatency { entrySpans: number; errors: number; p50Ms: number; p95Ms: number; p99Ms: number }
export interface EntityLatencyResponse { entity: string; cluster: string; latency: EntityLatency; /** pencere 24 saate kelepçelendi (ham spans; servis öneki yok) */ clamped?: boolean; from?: number; to?: number }
export interface EntityMetricsResponse { entity: string; cluster: string; points: ClusterPodTrendPoint[] }
export interface ServicePodRow extends EntitySeenAgg {
  clusterId?: string;
  entityId?: string;
  entity?: EntityRecord;
  /** v0.10.136 — Thanos KSM anlık durum; statusKnown=false → hücre '—'. */
  phase?: string;
  /** v0.10.190 — namespace span'de yoktu, Thanos pod listesinden tamamlandı. */
  namespaceFromThanos?: boolean;
  restarts?: number;
  restartsUnknown?: boolean;
  lastTermReason?: string;
  cpuCores?: number;
  memBytes?: number;
  statusKnown?: boolean;
  /** v0.10.2721 — gelen istek sayısı biliniyor mu; yoksa okuma düştü ya da pod ilk 200'ün dışında ("—", 0 değil). */
  entryKnown?: boolean;
  /** v0.10.136 — giriş-span latency (ham spans, pencere sınırlı); yoksa 0/undefined. */
  entrySpans?: number;
  entryErrors?: number;
  entryAvgMs?: number;
  p50Ms?: number;
  p95Ms?: number;
  p99Ms?: number;
}
/** v0.10.136 — pod'ların entity ebeveynleri (workload/namespace), pod sayısıyla. */
export interface ServicePodsChainItem {
  id: string;
  type: EntityType;
  name: string;
  kind?: string;
  namespace?: string;
  clusterId: string;
  pods: number;
}
/** chstore.ExceptionPodRow + Remote Cluster eşlemesi (v0.10.138). */
export interface ExceptionPodRow {
  cluster: string;
  namespace: string;
  pod: string;
  node?: string;
  occurrences: number;
  lastSeen: string;
  /** pod adı host.name yedeğinden (namespace yok) — Kubernetes pod'u değil, link yok. */
  hostOnly?: boolean;
  clusterId?: string;
  clusterName?: string;
}
export interface ExceptionPodsResponse {
  fingerprint: string;
  rows: ExceptionPodRow[];
  /** k8s.pod.name taşımayan oluşumlar — pivot yok, açık ilan. */
  noContext: number;
  /** gruba ait taranan oluşum (pay paydası). */
  total: number;
  /** taranan satır; sampled=true → en yeni N satır üzerinden. */
  scanned: number;
  sampled: boolean;
  truncated: boolean;
  /** k8s_* kolonları yok (0011 uygulanmamış) — hata değil, ilan. */
  schemaMissing?: boolean;
  from: string;
  to: string;
  unmappedClusters?: string[];
}
export interface ServicePodsResponse {
  service: string;
  pods: ServicePodRow[];
  clusterAmbiguous?: string[];
  unmappedClusters?: string[];
  chain?: ServicePodsChainItem[];
  /** kısmilik ilanları: durum (seçici tavanı / Thanos hatası) + latency (200 pod tavanı / sorgu hatası). */
  statusNotes?: string[];
  statusNotesMsgs?: (StdMsg | null)[]; // Go server_text.go
}

// ── UI tercihleri (v0.10.248, DataTable/ContextBar audit §11) ────────────────
/** GET /api/preferences/{key} — model null = kayıt yok/silinmiş. updatedAt unix ns. */
export interface PreferenceResponse<M = unknown> { key: string; model: M | null; updatedAt?: number }

// v0.10.1334 — rehberli tur durumu (internal/api/tour_routes.go aynası).
// 'none' = satır yok (hiç bitirilmedi/atlanmadı); at unix ns (0 = yok).
export type TourPersistedStatus = 'none' | 'completed' | 'skipped';
/** GET /api/tour/state — newUser: hesap ≤7 gün; enabled: branding.onboardingTour ≠ 'off'. */
export interface TourStateResponse {
  status: TourPersistedStatus;
  version: number;
  at: number;
  newUser: boolean;
  enabled: boolean;
}

// /api/logs/patterns (v0.10.296/297, log-search Dilim 2) — pencere içi log
// desenleri: NormalizeSignature imzasıyla gruplanmış, ÖRNEKLEMELİ (≤cap
// satır, en yeniden eskiye). Sayımlar örneğe göredir; sampled/total/
// truncated bunu ilan eder. sample VERBATİM (redaksiyon yok).
export interface LogPatternGroup {
  hash: string;
  template: string;
  count: number;
  sample: string;
  severity: number;
  severityText?: string;
  firstSeen: number; // unix ns
  lastSeen: number;
  services: string[];
  serviceCount: number;
  query: string; // "Ara" — şablondan türetilen tırnaklı AND sorgusu ('' = yok)
  // v0.10.508 (C6) — yalnız ?baseline=1 ile: önceki eşit pencerenin
  // örneklemesindeki sayı, oran ve "örneklemede yeni" ipucu.
  prevCount?: number;
  ratio?: number;
  new?: boolean;
  /** v0.10.1896 (Faz 4 dilim 4.2) — yalnız `logs_search.patternInsights` açıkken,
   *  ilk 20 desende: pencere kovaları (insights.bucketSec), ES kısmi yanıt
   *  bayrağı ve 7 günlük ilk görülme ("first" = ilk kez görüldü, "seen" =
   *  7 günde görülmüş, "unknown" = ölçülemedi). */
  trend?: number[];
  trendPartial?: boolean;
  firstSeen7d?: 'first' | 'seen' | 'unknown';
}
/** v0.10.1896 — Desenler ek sorularının durum zarfı (Go logstore.PatternInsightsMeta). */
export interface LogPatternInsights {
  bucketSec: number;
  fromNs: number;
  toNs: number;
  trend: 'ok' | 'partial' | 'error' | 'unsupported';
  firstSeen: 'ok' | 'partial' | 'error' | 'unsupported' | 'no-service' | 'no-baseline' | 'none';
  lookbackDays: number;
}
// v0.10.1897 (Faz 4 dilim 4.4) — GET /api/logs/patterns/compare (Go
// api/logs_patterns_compare.go patternsCompareResult). verified: yalnız
// yeni / kaybolan — "yes" öbür aralıkta gerçek sayım 0, "no" satır var
// (örneklem kaçırmış), "unknown" doğrulanamadı, yok = doğrulanmadı.
export interface LogPatternsCompareRow {
  hash: string;
  template: string;
  query: string;
  sample: string;
  severity: number;
  severityText?: string;
  countA: number;
  countB: number;
  shareA: number;
  shareB: number;
  ratio?: number;
  verified?: 'yes' | 'no' | 'unknown';
}
export interface LogPatternsCompareWindow {
  fromNs: number;
  toNs: number;
  sampled: number;
  total: number;
  truncated: boolean;
  distinct: number;
}
export interface LogPatternsCompareResult {
  a: LogPatternsCompareWindow;
  b: LogPatternsCompareWindow;
  new: LogPatternsCompareRow[];
  rising: LogPatternsCompareRow[];
  gone: LogPatternsCompareRow[];
  verify: 'ok' | 'partial' | 'error' | 'unsupported' | 'none';
  degraded?: boolean;
  reason?: string;
}
// Log Search Faz 6 dilim 6.3 — "Logları açıkla" satırı (2026-12-19: HTTP ucu
// kalktı; LogsExplainAsk.rows, Go copilot_explain_logs.go explainLogsRow).
// Satır = kullanıcının açtığı log; tsNs ondalık metin (2^53 üstü), gövde
// sunucuda ≤1000 rune'a kesilir, ≤12 satır.
export interface ExplainLogsRow {
  tsNs: string;
  service: string;
  severity: string;
  body: string;
  traceId: string;
}
// Log Search Faz 6 dilim 6.6 — POST /api/copilot/logs-nl-query (Go
// copilot_logs_nl_query.go). Sorgu GÖSTERİLİR; çalıştırılmaz.
export interface LogsNLQueryResponse {
  query: string;
  /** OTel severity tabanı (5/9/13/17/21); 0 = öneri yok. */
  severityMin: number;
  /** Önerilen aralık ('1h', '24h' …); '' = öneri yok. */
  range: string;
  explain: string;
  valid: boolean;
  error?: string;
}
export interface LogPatternsBaseline {
  fromNs: number;
  toNs: number;
  sampled: number;
  distinct: number;
  truncated?: boolean;
  degraded?: boolean;
  reason?: string;
}
export interface LogPatternsResult {
  groups: LogPatternGroup[];
  baseline?: LogPatternsBaseline; // v0.10.508 (C6)
  insights?: LogPatternInsights; // v0.10.1896 (4.2)
  sampled: number;
  total: number;
  cap: number;
  truncated: boolean;
  distinct: number;
  // v0.10.441 (C4) — örneklemenin gerçekten kapsadığı alt pencere (ns);
  // isteğe bağlı: 30 sn önbellekten gelen eski gövdelerde yok.
  coveredFromNs?: number;
  coveredToNs?: number;
  // v0.10.452 (C1) — Page dürüstlük zarfı: ES'te total ≥ alt sınır olabilir.
  partial?: boolean;
  shardsFailed?: number;
  totalIsLowerBound?: boolean;
  degraded?: boolean;
  reason?: string;
}

// /api/logs/templates (v0.10.310, log-search Dilim 2c) — Drain şablonları.
// Templater 5 dk'da bir ≤1000 satır ÖRNEKLER ve kalıcı yazar (log_templates,
// ReplacingMergeTree). totalCount = örneklenen gözlem toplamı, pencere
// sayımı DEĞİL. query = "Ara" sorgusu (PatternSearchQuery; '' = yok).
export interface LogTemplate {
  id: string;
  template: string;
  firstSeen: number; // unix ns
  lastSeen: number;
  totalCount: number;
  services: string[];
  exceptionType?: string;
  sample: string;
  query: string;
}

// /api/settings/db-slow-query (v0.10.325) — yavaş SQL dedektörü: statement
// 5 dk p95'i eşiği ≥forBuckets ardışık kovada aşınca Problem (Kind=db →
// sahibi + SRE maili). cooldownSec = çözülmeden önce tutma süresi.
export interface DBSlowQueryConfig {
  enabled: boolean;
  thresholdMs: number;
  criticalMs: number;
  minExecutions: number;
  forBuckets: number;
  cooldownSec: number;
  /** v0.10.1073 — veritabanı sağlık kuralı (db-health) vidaları; sunucu daima doldurur. */
  health?: DBHealthConfig;
}

// v0.10.1073 — db-health: 2 ardışık 5 dk kovada db hata % ≥ errorPct YA DA
// p99 ≥ p99Ms VE ≥ p99RiseFactor × dünkü aynı kova (göreli; dünkü kova yoksa
// p99 boyutu kapalı); kova başına ≥ minCalls çağrı ve ≥ minCallers etkilenen
// (batch olmayan, kovada ≥ minCallerCalls çağrılı) çağıran. maxNewPerTick =
// tik başına yeni açılış tavanı. v0.10.1083 — mutlak hata SAYISI kolu: kova
// hata sayısı ≥ minErrorCount VE ≥ errorRiseFactor × dünkü aynı kova (dünkü
// kova yoksa kapalı) VE ≥ minCallers çağıranın her biri ≥ minCallerErrors hata.
export interface DBHealthConfig {
  enabled: boolean;
  errorPct: number;
  p99Ms: number;
  p99RiseFactor: number;
  minCallerCalls: number;
  minCalls: number;
  minCallers: number;
  maxNewPerTick: number;
  minErrorCount: number;
  errorRiseFactor: number;
  minCallerErrors: number;
  /** v0.10.1084 — hata oranı anlamsız olan db.system'ler (varsayılan ['couchbase']:
   *  SDK KV "bulunamadı" cevabını ERROR işaretliyor). Sunucu küçük harfe çevirir,
   *  kırpar, tekrarı atar; ≤ 20 ad. Yok = eski sunucu (varsayılan uygulanır). */
  excludeSystems?: string[];
}

// /api/settings/trace-facets (v0.10.302/303, trace arama Dilim 2) — operatör
// facet kaydı: yaygın-değerli attribute'lar için terfi kolonu + set index.
export interface TraceFacet {
  key: string;
  spellings?: string[];
  scope?: 'span' | 'resource';
  type?: 'lc' | 'string';
}
export interface TraceFacetStatus {
  key: string;
  column: string;
  columnExists: boolean;
  indexExists: boolean;
  routed: boolean;
}
export interface TraceFacetsResponse {
  facets: TraceFacet[];
  status: TraceFacetStatus[];
  bootManaged: boolean;
  migrationSql: string;
  note?: string;
}

// ── Sayfa bağlamı protokolü (v0.10.538/539, CoSRE v2 Faz 3) — Go aynası:
// internal/ai/agent/context.PageContext. Üretici lib/pageContext.ts (saf);
// tüketici sohbet isteği context.page / context.pinnedPage.
export type PageId =
  | 'home' | 'trace' | 'trace-compare' | 'traces' | 'service' | 'service-backtrace' | 'services'
  | 'problems' | 'anomalies' | 'inbox' | 'exceptions' | 'errors' | 'logs' | 'explore' | 'metrics'
  | 'clusters' | 'pod' | 'entity' | 'hosts' | 'rollouts' | 'events'
  | 'endpoints' | 'endpoint' | 'databases' | 'database' | 'slow-queries' | 'statement'
  | 'dashboards' | 'dashboard' | 'service-map' | 'topology' | 'messaging' | 'external' | 'profiling'
  | 'slos' | 'alerts' | 'monitors' | 'watchers' | 'incidents' | 'incident' | 'runbooks' | 'runbook'
  | 'runbook-exec' | 'now' | 'shift' | 'status' | 'system' | 'admin' | 'ai' | 'settings' | 'users' | 'profile'
  | 'login' | 'public-trace' | 'public-status' | 'design' | 'cosre' | 'unknown'
  | 'search'; // v0.10.1335 — birleşik arama sayfası (/search)
/** Kodek bağımsız filtre: op FilterOp ya da EXISTS / NOT EXISTS. */
export interface PageFilter { k: string; op: string; v: string[] }

/**
 * GET /api/cosre/greeting — v0.10.1278 (operatör 2026-10-17: eski sayı tüm
 * hatalı span'lerdi). failedRequests1h = hatalı GİRİŞ isteği (server+consumer);
 * openExceptionGroups1h = açık (new/ack/regressed) ve son 1 saatte görülen
 * grup; newExceptionGroups1h = bunlardan son 1 saatte doğan. env "" = tüm
 * ortamlar; envApplied / exceptionsEnvApplied ortamın gerçekten uygulanıp
 * uygulanmadığı (internal/api/cosre_greeting.go).
 */
export interface CosreGreeting {
  failedRequests1h: number;
  openExceptionGroups1h: number;
  newExceptionGroups1h: number;
  env: string;
  envApplied: boolean;
  exceptionsEnvApplied: boolean;
}
export interface PageContext {
  page: PageId;
  path: string;
  env?: string;
  cluster?: string;
  namespace?: string;
  service?: string;
  workload?: string;
  pod?: string;
  operation?: string;
  traceId?: string;
  spanId?: string;
  problemId?: string;
  exceptionId?: string;
  /** v0.10.2484 — ML / anomali olayı sayfası (/anomalies/ml/:id → 'ml:<id>', /anomalies/:id → id). Yalnız ölçüm (cosre_interactions.anomaly_id). */
  anomalyId?: string;
  /** Yalnız ?range= varsa. */
  timeRange?: TimeRange;
  activeFilters?: PageFilter[];
  search?: string;
  /** v0.10.1435 — sayfanın yayınladığı grafik brush'ı (mutlak ms; lib/pageContextOverlay.ts). */
  brush?: { fromMs: number; toMs: number };
  /** v0.10.1435 — grafikte seçili seriler (≤5 × 120). */
  selectedSeries?: string[];
  /** 2026-12-19 (AI girişleri denetimi S14) — Databases / DB ayrıntısı:
   *  `<sistem>://<instance>[/<db adı>]` (instance yoksa `<sistem>://*`). */
  database?: string;
  /** S14 — yavaş sorgu ifadesi: `<stmt_hash>[ · <sistem>]` (ifade ayrıntısı / katalog çekmecesi). */
  statement?: string;
  /** S14 — Messaging çekmecesi / topic sayfası: `<destination> · <sistem> · <cluster>`. */
  topic?: string;
}

// ── CoSRE başlangıç veri çipleri (v0.10.702, mirrors Go api.copilotStarter) ──
// `question` kullanıcı turunun metni (copilot_starters_test).
// v0.10.1382 — gruplu: yetenek satırlarının altındaki seçilebilir seçenekler
// (Go api.starterGroup). `fleet` → takım çözülemedi, öğeler filo genelinden.
// v0.10.1390 — servis/operasyon grupları kalktı (yerlerinde arama kutuları);
// yanıtta rangeS yok. v0.10.1402 — deploys grubu da kalktı;
// `team` = kullanıcının sunucuda çözülen takımı → Takımım kartının varsayılanı.
// v0.10.1404 (operatör: "P1 yerine en son exception'lara yönlendirsin.") — p1
// grubu (ve öğesinin `scope`'u) kalktı; yerinde `exceptions`: en son açık
// exception grupları. Öğe `explainAsk` (sohbet içi açıklama turu, v0.10.1400
// yolu) + `title` (tam etiket) taşır; `envScope: 'exceptions'` → env exception
// grubunun servis kümesine uygulandı.
export type CopilotStarterKind = 'exception';
export interface CopilotStarter {
  chip: string;
  title?: string;
  question: string;
  kind: CopilotStarterKind;
  explainAsk?: ChatExplainAsk;
}
export type CopilotStarterGroupKind = 'exceptions';
export interface CopilotStarterGroup {
  kind: CopilotStarterGroupKind;
  fleet?: boolean;
  items: CopilotStarter[];
}
export interface CopilotStartersResponse {
  groups: CopilotStarterGroup[];
  team?: string;
  env?: string;
}

// ── Problem affected entities (v0.10.707, mirrors Go api.affectedEntity) ──
export interface AffectedEntity {
  kind: 'service' | 'pod' | 'cluster';
  id: string;
  /** v0.10.1495 — özneye doğrulanmış bağ (Go affectedEntity.Relation). */
  relation?: 'caller' | 'subject-pod' | 'evidence-pod' | 'cluster';
  calls?: number;
  errors?: number;
  errorRate?: number;
  hasOpenProblem?: boolean;
  count?: number;
}
// v0.10.2163 (Davis tarzı tek Problem D4) — GET /api/problems/{id}/events.
// Go: internal/api/problem_events.go problemEventRow. Servis başına tek
// Problem'e katılan sinyaller, zaman sırasıyla; üyesi olmayan Problem'de
// items boş.
export interface ProblemEvent {
  /** ml_events dedektörü; eski aileler: svc_slowdown | metric_anomaly | anomaly_promotion. */
  detector: string;
  /** Üyenin kendi kuralı (eski dedektör); ML olayında yok. */
  ruleId?: string;
  /** ML olayının kimliği (/anomalies/ml/<id>); üye olayında ve sahip satırında yok. */
  eventId?: string;
  startedAt: number; // unix ns
  lastSeen: number;  // unix ns
  observed: number;
  baseline: number;
  direction: string; // up | down
  live: boolean;
  /** Sahibin KENDİ sinyali (Problem'i açan dedektör). */
  own?: boolean;
  /** v0.10.2380 — servis hata oranı olayının kaydı (istek grafiği); yalnız en yeni uygun olayda. */
  record?: MLRecordView;
  /** v0.10.2475 — consumer lag olayı ("consumer_lag") ve topic'i. */
  measure?: string;
  topic?: string;
}
export interface ProblemEventsResponse {
  problemId: string;
  items: ProblemEvent[];
  total: number;
  detectors: number;
}

// v0.10.2388 — "Hata nerede" (GET /api/problems/{id}/breakdown; Go
// api.problemBreakdownResponse). Oranlar 0–1. Verisi olmayan blok gövdede YOK;
// `failed` = okunamadı. Kaynaklar blok başına: endpoints / versions
// örneklenmemiş sunucu metriği, exceptions hata durumlu span kayıtları (sayım),
// dependencies bağımlılık dedektörü olayları.
export interface ProblemBreakdownRoute {
  route: string;
  /** Olağan hata oranı (mevsimsel taban); yok = bilinmiyor. */
  normal?: number;
  current: number;
  failedPerMin: number;
  requestsPerMin: number;
  /** Şimdiki oran olağana göre etki eşiğinin üstünde (renk yalnız bu hücrede). */
  deviates?: boolean;
}
export interface ProblemBreakdownVersion {
  version: string;
  current: number;
  failedPerMin: number;
  requestsPerMin: number;
  deviates?: boolean;
}
export interface ProblemBreakdownException {
  type: string;
  count: number;
  /** Penceredeki kayıtlar içindeki pay; toplam bilinmiyorsa yok. */
  share?: number;
  message?: string;
  fingerprint?: string;
  groups?: number;
}
export interface ProblemBreakdownDependency {
  eventId: string;
  family: string; // http | db | messaging
  target: string;
  measure: 'error_rate' | 'latency'; // oran 0–1 | p95 ms
  baseline: number;
  observed: number;
  startedAt: number; // unix ns
  lastSeen: number;  // unix ns
  live: boolean;
}
// v0.10.2478 — Problems kaynak dökümü (GET /api/problems/breakdown); Go
// api/problems_breakdown.go problemsBreakdownResponse'un aynası. Severity
// KAYITLI önem (P1/P2/P3 değil; liste önceliği agregatta hesaplanmıyor).
export type ProblemSourceWindow = '24h' | '7d' | '30d';
export interface ProblemSourceStats {
  count: number;
  sharePct: number;
  services: number;
  openNow: number;
  critical: number;
  warning: number;
  otherSev: number;
  medianSec: number;
  short15: number;
  short15Pct: number;
  long1h: number;
  /** v0.10.2484 — onaylı kök neden vakası olan / vakası doğru (category ≠ noise) Problem. Eski sunucu → yok. */
  caseLabelled?: number;
  caseCorrect?: number;
}
export interface ProblemSourceMetric extends ProblemSourceStats { metric: string }
export interface ProblemSourceFamily extends ProblemSourceStats {
  family: string;
  churnPairs: number;
  churnCount: number;
  topServices: { service: string; count: number }[];
  metrics: ProblemSourceMetric[];
}
export interface ProblemSourceBreakdownResponse {
  since: ProblemSourceWindow;
  from: number; // unix sn
  to: number;
  bucketSec: number;
  total: number;
  openNow: number;
  short15: number;
  series: { t: number; n: number }[];
  families: ProblemSourceFamily[];
  severityBasis: 'severity';
  capped?: boolean;
  partial?: boolean;
}

export interface ProblemBreakdownResponse {
  problemId: string;
  applicable: boolean;
  service?: string;
  open?: boolean;
  windowFrom?: number; // unix ns
  windowTo?: number;   // unix ns
  endpoints?: {
    failed?: boolean;
    rows: ProblemBreakdownRoute[];
    other?: ProblemBreakdownRoute;
    otherCount?: number;
    failedPerMin: number;
    requestsPerMin: number;
    normalFailed?: boolean;
  };
  versions?: { rows: ProblemBreakdownVersion[]; more?: number; label: string };
  exceptions?: {
    failed?: boolean;
    rows: ProblemBreakdownException[];
    total?: number;
    capped?: boolean;
    otherTypes?: number;
    otherCount?: number;
    otherShare?: number;
  };
  dependencies?: { failed?: boolean; rows: ProblemBreakdownDependency[]; more?: number };
}

export interface ProblemAffectedResponse {
  /** Okunamayan bölümler: callers | callerProblems | pods. Boşluğu "yok" demek DEĞİL. */
  failed?: string[];
  problemId: string;
  displayId: string;
  service: string;
  windowFromNs: number;
  windowToNs: number;
  entities: AffectedEntity[];
  total: number;
  /** v0.10.1495 — bağı doğrulanmış ama pencerede etkisi görülmeyen çağıranlar
   *  ("etkilenen" sayılmaz; ayrı, kapalı grup). */
  linked?: AffectedEntity[];
  linkedTotal?: number;
  /** false = çağıran (topoloji) okuması düştü — liste yalnız doğrulanabilen. */
  topologyKnown?: boolean;
  podScoped?: boolean;
  /** pod kapsamlı problemde servis birden çok cluster'da — pod'unki doğrulanamadı. */
  clustersUnverified?: boolean;
}

// ── v0.10.1335 — birleşik arama, GET /api/search ─────────────────────────
// Go aynası (v0.10.1333): internal/api/search_query.go SearchResult /
// sourceStatus / typeFacet / searchFacets / searchResponse; payload'lar
// searchProblemLite / searchExceptionLite / searchTraceLite / searchLogLite,
// endpoint payload'ı chstore.OperationHit (summary.go). Sunucu DÜZ METİN
// döner; vurgulama istemcide (lib/logFilters highlightSegments).
export type SearchResultType = 'service' | 'endpoint' | 'problem' | 'exception' | 'trace' | 'log';
export type SearchSev = 'critical' | 'warning' | 'info';
export type SearchSort = 'relevance' | 'newest' | 'oldest' | 'severity';
export type SearchStatus = 'open' | 'all';
export interface SearchEndpointLite { service: string; name: string }
export interface SearchProblemLite {
  id: string; displayId: string; ruleName: string; severity: string; status: string;
  service: string; kind?: string; description: string; startedAt: number;
}
export interface SearchExceptionLite {
  fingerprint: string; type: string; message: string; service: string; state: string;
  firstSeen: number; lastSeen: number; occurrences: number; priority?: 'P1' | 'P2' | 'P3' | '';
}
export interface SearchTraceLite {
  traceId: string; rootName: string; rootRoute?: string; serviceName: string; startTime: number;
  durationMs: number; spanCount: number; hasError: boolean; errorSpans?: number;
}
export interface SearchLogLite {
  timestamp: number; severity: number; severityText: string; body: string;
  serviceName: string; traceId?: string; spanId?: string;
}
interface SearchResultBase {
  id: string; title: string; subtitle: string; service: string;
  env?: string; severity?: string; ts?: number; href: string;
}
export type SearchResult =
  | (SearchResultBase & { type: 'service'; payload?: undefined })
  | (SearchResultBase & { type: 'endpoint'; payload: SearchEndpointLite })
  | (SearchResultBase & { type: 'problem'; payload: SearchProblemLite })
  | (SearchResultBase & { type: 'exception'; payload: SearchExceptionLite })
  | (SearchResultBase & { type: 'trace'; payload: SearchTraceLite })
  | (SearchResultBase & { type: 'log'; payload: SearchLogLite });
export interface SearchTypeFacet { count: number; truncated: boolean }
export interface SearchFacets {
  type: Partial<Record<SearchResultType, SearchTypeFacet>>;
  service: Record<string, number>;
  env: Record<string, number>;
  sev: Partial<Record<SearchSev, number>>;
  scope: string; // "within shown results"
}
export type SearchSourceState = 'ok' | 'unavailable' | 'skipped' | 'timeout';
export interface SearchSourceStatus { status: SearchSourceState; ms: number; reason?: string; truncated: boolean }
export interface SearchResponse {
  results: SearchResult[];
  facets: SearchFacets;
  sources: Partial<Record<SearchResultType, SearchSourceStatus>>;
  total: number;
  queryKind: 'trace_id' | 'identity' | 'text';
  fromNs: number;
  toNs: number;
}
/** İstek parametreleri — `types` kanonik sıralı CSV; boş alan gönderilmez. */
export interface SearchQueryParams {
  q: string; types?: string; service?: string; env?: string; sev?: SearchSev | '';
  status?: SearchStatus; sort?: SearchSort; from: number; to: number; limit?: number;
}
// ── v0.10.1335 END ───────────────────────────────────────────────────────

// v0.10.968 — GET /api/trace-pods/metrics (internal/api/trace_pod_metrics.go
// tracePodMetricsResponse + internal/thanos/trace_pods.go TracePodSeries birebir).
export type TracePodSampleState = 'ok' | 'no_samples' | 'ambiguous';
export type TracePodInventory = 'present' | 'absent' | 'unknown';
export interface TracePodSeriesRow {
  ns: string;
  nsFilled?: boolean;
  pod: string;
  state: TracePodSampleState;
  cpu?: (number | null)[];   // cores; length === points
  mem?: (number | null)[];   // bytes
  cpuLimit?: number; memLimit?: number; cpuRequest?: number; memRequest?: number;
  inventory: TracePodInventory;
  phase?: string;
  restarts?: number;
  lastTermReason?: string;
  lastTermAt?: number;       // unix s
}
export interface TracePodMetricsResponse {
  thanos: boolean;
  clusterValue: string;
  mapped: boolean;
  unmappedReason?: 'no_cluster_value' | 'no_remote_cluster';
  cluster?: { id: string; name: string };
  start?: number;            // unix s
  step?: number;             // s
  points?: number;
  instant?: 'ok' | 'partial' | 'failed';
  pods: TracePodSeriesRow[];
}
export interface TracePodMetricsQuery {
  clusterValue: string;
  from: number;              // unix ns
  to: number;                // unix ns
  mdp: number;
  pods: { ns: string; pod: string }[];
}

// ── v0.10.974 — Argo CD ayarları ──────────────────────────────────────────
// GET/PUT /api/settings/argocd + POST /api/settings/argocd/discover
// (internal/api/argocd_settings_routes.go, internal/argocd/{settings,discover,put}.go).
// Tek sahip bu bölge (lane F); ClustersTab yalnız import eder. `settings.hubs`,
// `instances`, `envList`, `pins` gelmeyebilir (= []), `hubs[].injectClusterLabel`
// gelmeyebilir (= true), `updatedAt` nanosaniye.
export interface ArgoCDHub { clusterId: string; injectClusterLabel?: boolean }
export interface ArgoCDInstance { id: string; hubClusterId: string; name?: string; hubNamespace: string; metricsJob?: string; apiUrl?: string; tokenRef?: string; insecureSkipVerify?: boolean; enabled: boolean; discovered?: boolean; appsAnyNamespace?: boolean }
/** v0.10.974 — PUT'a özgü: `clearTokenRef` İSTEK-YALNIZ (saklanmaz, geri dönmez). Boş tokenRef + bayraksız = kayıtlı ref korunur. */
export interface ArgoCDInstanceInput extends ArgoCDInstance { clearTokenRef?: boolean }
export interface ArgoCDPin { clusterId: string; namespace: string; workloadKind: string; workload: string; instanceId: string; appNamespace: string; appName: string }
export interface ArgoCDSettings { enabled: boolean; /** v0.10.983 — argocd-metrics işçisinin AYRI bayrağı (varsayılan kapalı; `enabled` tek başına işçi başlatmaz). */ metricsWorker?: { enabled?: boolean }; /** v0.10.1013 — keşfedilen instance'ların kendiliğinden kaydı (varsayılan kapalı; yalnız ekler). */ autoRegister?: { enabled?: boolean }; hubs?: ArgoCDHub[]; envList?: string[]; instances?: ArgoCDInstance[]; apiWorker: { rps?: number; burst?: number; maxConcurrent?: number }; classification: { windowMin?: number; outOfBandLookbackMin?: number; metricsOnlyMode?: '' | 'estimate' | 'unknown' }; pins?: ArgoCDPin[]; reader: { maxSeries?: number; maxBodyMiB?: number; timeoutS?: number }; intervals: { metricsS?: number; inventoryMin?: number; mapperMin?: number; classifierReevalH?: number }; mapping: { nameConfidence?: number; namespaceConfidence?: number }; updatedAt?: number }
/** v0.10.978 — `expectedUpdatedAt` İSTEK-YALNIZ iyimser ön koşul: GET'te görülen `settings.updatedAt` (kayıtsız blob = 0). Tutmazsa PUT 409 `{error, errorType: 'stale', updatedAt}`; gönderilmezse kabul (API/token çağıranlar). */
export interface ArgoCDSettingsInput extends Omit<ArgoCDSettings, 'instances' | 'updatedAt'> { instances: ArgoCDInstanceInput[]; expectedUpdatedAt?: number }
export interface ArgoCDBound { min: number; max: number; default: number }
export interface ArgoCDTokenStatus { tokenRef: string; resolved: boolean; error?: string }
export interface ArgoCDHubStatus { id: string; name?: string; enabled: boolean; found: boolean; injectClusterLabel: boolean }
export interface ArgoCDSettingsResponse { settings: ArgoCDSettings; resolved: ArgoCDSettings; defaults: ArgoCDSettings; bounds: Record<string, ArgoCDBound>; tokens: Record<string, ArgoCDTokenStatus>; hubs: ArgoCDHubStatus[] }
export interface ArgoCDCandidate { id: string; hubClusterId: string; name: string; hubNamespace: string; metricsJob: string; appsAnyNamespace: boolean; discovered: boolean; namespaceCase?: 'A' | 'B' | 'C'; appNamespaces?: string[]; configuredId?: string; note?: string; error?: string; appCount?: number; shardCount?: number; shardCountTruncated?: boolean; countNote?: string }
export interface ArgoCDDiscoverRequest { hubClusterId: string; injectClusterLabel?: boolean }
export interface ArgoCDDiscoverResult { hubClusterId: string; hubName: string; injectClusterLabel: boolean; window: { start: number; end: number }; candidates: ArgoCDCandidate[]; jobsTruncated: boolean; incomplete?: boolean; countsIncomplete?: boolean; warnings?: string[]; calls: number; saved: false }

/** GET /api/admin/function-code-shape (v0.10.1226) — function_code biçim ölçümü (son 1 saat). */
export interface FunctionCodeShapeRow { conforms: boolean; len: number; distinct: number; spans: number; example: string }
export interface FunctionCodeShapeReport { source: 'rollup' | 'spans' | ''; from: number; to: number; rows: FunctionCodeShapeRow[] }

// ── AI SRE (v0.10.1282, Faz 0a) ─────────────────────────────────────────────
// Go: sre.Investigation (saved_views page='sre-investigation' gövdesi).
export type SREInvestigationState = 'none' | 'queued' | 'running' | 'done' | 'partial' | 'shared' | 'error' | 'skipped';
export interface SREInvestigationStep {
  name: string;
  state: 'ok' | 'partial' | 'error' | 'skipped';
  summary?: string;
  durationMs: number;
  at: number; // unix ns
  evidenceRefs?: string[];
  // v0.10.1287 — Faz 1b: adımın kanıt künyeleri (sohbet çipiyle aynı şekil, ≤6).
  evidence?: ChatQueryEvidence[];
  /** v0.10.2301 (S4) — atlama / veri-yok özetinin metin anahtarı (yalnız yeni kayıtlarda). */
  summaryMsg?: StdMsg;
}
export interface SREInvestigationFinding {
  kind: string;
  name: string;
  level: string;
  reasons?: string[];
  evidenceRefs?: string[];
  /** v0.10.1287 — bulguyu üreten adım (evidenceRefs "evidences[i]" o adımın evidence'ına bakar); yok = sweep. */
  step?: string;
}
export interface SREInvestigation {
  problemId: string;
  displayId?: string;
  service: string;
  env?: string;
  kind: 'auto' | 'manual' | 'verify' | 'replay' | 'resolve';
  state: SREInvestigationState;
  priority?: string;
  attempts: number;
  run: number;
  claimedBy?: string;
  enqueuedAt: number; // unix ns
  claimedAt?: number;
  startedAt?: number;
  finishedAt?: number;
  sharedFrom?: string;
  requestBy?: string;
  problemStartedAt: number;
  anchor: { from: number; to: number; symptom?: string; families?: string[] }; // v0.10.1287 — families
  steps: SREInvestigationStep[];
  findings: SREInvestigationFinding[];
  error?: string;
  warnings?: string[];
  // v0.10.1287 — Faz 1b: AI anlatımı + sentezleyici hipotezinin salt-okunur kopyası.
  summary?: SRENarration;
  synthRef?: SRESynthRef;
  // v0.10.1288 — Faz 2: hipotez kartları (kod skoru, azalan; kartta ilk 3),
  // zaman çizelgesi (≤30), doğrulama koşusunun hipotezi. `facts` (skorun
  // girdisi) FE'de okunmaz.
  hypothesis?: SREHypothesisKind;
  hypotheses?: SREHypothesis[];
  timeline?: SRETimelineEvent[];
  /** v0.10.1293 — Faz 4: öneriler (YALNIZ METİN; ajan hiçbir şeyi uygulamaz). */
  recommendations?: SRERecommendation[];
  /** v0.10.1494 — Context Pack: koşu paketli mi + anlatım paketinin künyesi (UI PR 6). */
  pack?: boolean;
  contextPack?: SREPackMeta;
  /** CoSRE Faz B — plain: değerlendirme varyantı (B kapalı); playbook: problem
   *  türünün sıralı kontrolleri; reach: bakılan / bakılamayan kaynaklar;
   *  coverage: kanıt kapısı (mode shadow = kayıtta, GÖSTERİLMEZ). Eski kayıt: yok. */
  plain?: boolean;
  playbook?: SREPlaybook;
  reach?: SREReachEntry[];
  coverage?: SRECoverageGate;
}
// CoSRE Faz B — Go: sre.Playbook / ReachEntry / CoverageGate (playbook.go, reach.go, coverage.go).
export type SREPlaybookType = 'failure_rate' | 'latency' | 'consumer_lag' | 'generic';
export interface SREPlaybookCheck { id: string; label: string; sources: string[]; hypotheses?: SREHypothesisKind[] }
export interface SREPlaybook { type: SREPlaybookType; label: string; checks: SREPlaybookCheck[] }
export type SREReachStatus = 'checked' | 'partial' | 'no_data' | 'not_configured' | 'timed_out' | 'error' | 'not_run';
export interface SREReachEntry { source: string; status: SREReachStatus; note?: string }
export interface SREGateGap { code: 'no_supported' | 'single_source' | 'blind_source'; source?: string; status?: SREReachStatus }
export interface SRECoverageGate {
  mode: 'shadow' | 'show' | 'off';
  verdict: 'sufficient' | 'insufficient';
  top?: SREHypothesisKind;
  sources?: string[];
  missing?: SREGateGap[];
  /** "confirmed" — top'u ekip doğruladı (hypothesis_ruling.go). */
  ruling?: 'confirmed';
}
// v0.10.1494 — Go: sre.PackMeta / PackSectionMeta (metin değil, künye).
export interface SREPackSectionMeta {
  key: string;
  bytes: number;
  rows: number;
  trimmedRows?: number;
  dropped?: boolean;
}
export interface SREPackMeta {
  mode: 'legacy' | 'priority';
  bytes: number;
  estTokens: number;
  capped?: boolean;
  sections: SREPackSectionMeta[];
  maxBytes?: number;
  trimmed?: boolean;
}
// v0.10.1293 — Go: sre.Recommendation (AI SRE Faz 4: yalnız öneri — runbook
// eşleme + geri alma metni). state: ajan hiçbir şeyi uygulamaz; ack =
// operatörün "Uygulandı" beyanı, dismissed = "Ele" (yalnız etiket).
export type SRERecommendationState = 'öneri — uygulanmadı' | 'ack' | 'dismissed';
export interface SRERecommendation {
  id: string;
  text: string;
  /** v0.10.2301 (S4) — metnin anahtarı (yalnız yeni kayıtlarda); gerekçe özgün dilde kalır. */
  textMsg?: StdMsg;
  rationale: string;
  hypothesisKind?: SREHypothesisKind;
  /** url: UI yolu (/runbook?id=…&problemId=…) ya da problemin dış runbook bağlantısı; id yok = dış bağlantı. */
  runbook?: { id?: string; title: string; url: string };
  argo?: { app: string; status: string; prevRevision?: string };
  rollout?: { workload: string; from: string; to: string };
  state: SRERecommendationState;
  ackBy?: string;
  ackAt?: number; // unix ns
}
// v0.10.1288 — Go: sre.Hypothesis (SAF Score; LLM / oy / operatör işareti skora girmez).
export type SREHypothesisKind = 'deploy' | 'config' | 'saturation' | 'dependency' | 'external' | 'db_slow' | 'traffic_surge' | 'code_regression';
export type SREHypothesisBand = 'yüksek' | 'orta' | 'düşük';
export interface SREHypothesisCheck {
  name: string;
  outcome: -1 | 0 | 1; // +1 doğrular · −1 çürütür · 0 bilinmiyor
  weight: number;
  reason: string;
  /** "<adım>" ya da "<adım>.evidences[i]" — adımın kanıt çipi. */
  evidenceRef?: string;
}
export interface SREHumanState {
  state: 'dismissed' | 'confirmed';
  note?: string;
  by?: string;
  at: number; // unix ns
}
export interface SREHypothesis {
  kind: SREHypothesisKind;
  category: string; // incident_cases kategorisi
  label: string;
  score: number; // 0..1
  band: SREHypothesisBand;
  prior: number;
  checks: SREHypothesisCheck[];
  humanState?: SREHumanState;
  /** CoSRE Faz B2 — açık durum (skoru değiştirmez) + durumu belirleyen kanıt künyeleri. */
  state?: SREHypothesisState;
  stateRefs?: string[];
  stateReason?: string;
}
export type SREHypothesisState = 'supported' | 'ruled_out' | 'tested' | 'untested';
// v0.10.1288 — Go: sre.TimelineEvent.
export type SRETimelineKind = 'problem_start' | 'deploy' | 'spike_start' | 'first_error' | 'alert' | 'alert_resolved' | 'incident_attach';
export interface SRETimelineEvent {
  at: number; // unix ns
  kind: SRETimelineKind;
  label: string;
  ref?: string;
  /** v0.10.2301 (S4) — etiketin anahtarı (yalnız yeni kayıtlarda). */
  labelMsg?: StdMsg;
}
// v0.10.1287 — Go: sre.Narration (tek LLM çağrısı; gated = arka plan AI kapısı kapalı).
// (v0.10.1393 — sunucunun callId / exchangeId alanları yalnız özetin 👍/👎
// rayını besliyordu; ray kalktı, FE okumaz.)
export interface SRENarration {
  text: string;
  model?: string;
  at: number; // unix ns
  gated?: boolean;
  reason?: string;
  /** v0.10.2301 (S4) — kapalı kapı satırının ("text — reason") anahtarı. */
  gateMsg?: StdMsg;
}
// v0.10.1287 — Go: sre.SynthRef (root_cause_hypotheses okunur, yazılmaz).
export interface SRESynthRef {
  topSuspect?: string;
  confidence: number; // 0..1
  computedAt: number; // unix ns
}
// Go: api.problemInvestigationResponse — GET /api/problems/{id}/investigation.
export interface ProblemInvestigationResponse {
  state: SREInvestigationState;
  position?: number; // 1 tabanlı kuyruk sırası (yalnız queued)
  enabled: boolean;
  investigation?: SREInvestigation;
}
// Go: sre.Heartbeat.
export interface SREHeartbeat {
  pod: string;
  version: string;
  mode: string; // sre | all
  startedAt: number;
  at: number;
  inFlight: number;
  drained: number;
  idleExitSec: number;
}
// Go: api.sreStatusResponse — GET /api/sre/status.
export interface SREStatus {
  enabled: boolean;
  launcher: 'deployment' | 'inprocess' | 'none';
  roleSeen: boolean;
  pods: SREHeartbeat[];
  queueDepth: number;
  running: number;
}
// Go: sre.EnqueueResult — POST /api/problems/{id}/investigation.
export interface SREEnqueueResult {
  state: SREInvestigationState;
  created: boolean;
  reason?: string;
}
// v0.10.1301 — AI SRE Faz 5: geçmiş problemlerle doğruluk ölçümü. Go:
// sre.EvalHyp / EvalCoverage / EvalCase / EvalRun / EvalScore / EvalLive,
// api.sreEvalRunItem (EvalRun + score düz), api.sreEvalListResponse,
// chstore.SREReviewDownvote, api.sreEvalReviewResponse. Doğruluk etiketi
// YALNIZ onaylı incident_cases; 👎 listesi inceleme adayı, puan girdisi değil.
export type SREEvalCaseState = 'queued' | 'running' | 'done' | 'partial' | 'error' | 'skipped' | 'unmapped';
export interface SREEvalHyp {
  kind: SREHypothesisKind;
  category: string;
  score: number; // 0..1
  band: SREHypothesisBand;
  /** hipotezin öznesi (bağımlılık / DB / dış servis düğümü ya da problemin servisi). */
  subject?: string;
}
export interface SREEvalCoverage {
  data: number;
  noData: number;
  failed: number;
  noDataSteps?: string[];
}
export interface SREEvalCase {
  caseId: string;
  problemId: string;
  displayId?: string;
  service: string;
  /** beklenen — onaylı vakanın kategorisi. */
  category: string;
  finalCause: string;
  startedAt: number; // unix ns — çıpa
  state: SREEvalCaseState;
  reason?: string;
  top?: SREEvalHyp[];
  coverage?: SREEvalCoverage;
  finishedAt?: number;
  /** v0.10.1450 — onaylayan CoSRE önerisini değiştirmeden kabul etti (etiket ajandan bağımsız değil). */
  acceptedSuggestion?: boolean;
  /** v0.10.1494 — paketli tekrarın Context Pack özeti (Go: sre.EvalPackStat). */
  pack?: SREEvalPackStat;
}
// v0.10.1494 — Go: sre.EvalPackStat.
export interface SREEvalPackStat {
  bytes: number;
  estTokens: number;
  trimmed?: boolean;
  trimmedRows?: number;
  dropped?: number;
  readerData: number;
  readerNoData: number;
  readerFailed: number;
}
export interface SREEvalLive {
  runs: number;
  p50Ms: number | null;
  p90Ms: number | null;
}
export interface SREEvalScore {
  cases: number;
  pending: number;
  unmapped: number;
  skipped: number;
  errored: number;
  noData: number;
  scored: number;
  top1Hits: number;
  top3Hits: number;
  top1Acc: number | null; // 0..1; payda 0 → null
  top3Acc: number | null;
  entityScored: number;
  entityHits: number;
  entityAcc: number | null;
  coveragePct: number | null; // 0..100
  live: SREEvalLive;
  // v0.10.1450 — "bağımsız" vakalar (MANŞET; operatör kararı 2). Bayrak
  // bilinmiyorsa (eski koşu, suggestionKnown yok) oranlar null.
  acceptedSuggestion?: number;
  independentScored?: number;
  independentTop1Hits?: number;
  independentTop3Hits?: number;
  independentTop1Acc?: number | null;
  independentTop3Acc?: number | null;
}
export interface SREEvalRun {
  runId: string;
  state: 'running' | 'done';
  from: number; // unix ns
  to: number;
  limit: number;
  by?: string;
  createdAt: number;
  finishedAt?: number;
  found: number;
  /** yalnız GET /api/sre/eval/runs/{id} ve POST cevabında. */
  cases?: SREEvalCase[];
  score: SREEvalScore;
  /** v0.10.1450 — taban koşusunun dondurulmuş kümesinin yeniden koşusu. */
  rerunOf?: string;
  /** döngü açık değerlendirme (sürüm 2c). */
  loop?: boolean;
  /** koşuyu başlatan sunucu sürümü. */
  build?: string;
  /** vakaların öneri bayrağı hesaplandı (v0.10.1450+). */
  suggestionKnown?: boolean;
  /** v0.10.1494 — tekrarlar Context Pack okuyucularıyla (deterministik) koştu. */
  contextPack?: boolean;
}
// v0.10.1450 — Go: sre.EvalCompare (GET /api/sre/eval/compare?base=&cand=).
export type SREEvalHit = 'top1' | 'top3' | 'miss' | 'unscored';
export type SREEvalDetOutcomeValue = 'confirmed' | 'likely' | 'ambiguous' | 'inconclusive' | 'no_data' | 'error';
export interface SREEvalDetOutcome {
  value: SREEvalDetOutcomeValue;
  reason?: string;
  confidence: number;
  coverage: number; // 0..1
}
export interface SREEvalPairSide {
  state: SREEvalCaseState;
  top1?: SREEvalHyp;
  hit: SREEvalHit;
  coverage?: SREEvalCoverage;
  detOutcome?: SREEvalDetOutcome;
}
export interface SREEvalPair {
  caseId: string;
  problemId: string;
  displayId?: string;
  service: string;
  category: string;
  finalCause: string;
  acceptedSuggestion?: boolean;
  base: SREEvalPairSide;
  cand: SREEvalPairSide;
  coverageDrift?: boolean;
}
export interface SREEvalSideScore {
  scored: number;
  top1Hits: number;
  top3Hits: number;
  entityScored: number;
  entityHits: number;
  top1Acc: number | null;
  top3Acc: number | null;
  entityAcc: number | null;
  coveragePct: number | null;
}
export interface SREEvalCompareBlock {
  cases: number;
  base: SREEvalSideScore;
  cand: SREEvalSideScore;
  deltaTop1: number | null;
  deltaTop3: number | null;
  deltaEntity: number | null;
  deltaCoverage: number | null; // yüzde puanı
}
export interface SREEvalRatio { n: number; d: number; v: number | null }
export interface SREEvalCalibration {
  outcomes: Record<string, number>;
  decisive: SREEvalRatio;
  confirmedPrecision: SREEvalRatio;
  abstainOnMiss: SREEvalRatio;
  confidentWrong: number;
}
export interface SREEvalCost { llmFree: boolean; llmCalls: number; replayed: number; wallMs?: number }
export interface SREEvalCompareRun {
  runId: string;
  state: 'running' | 'done';
  rerunOf?: string;
  loop: boolean;
  /** v0.10.1494 — Go her zaman gönderir; eski önbellek / test gövdesi için opsiyonel. */
  contextPack?: boolean;
  build?: string;
  createdAt: number;
  finishedAt?: number;
}
// v0.10.1494 — Go: sre.EvalPackSide.
export interface SREEvalPackSide {
  on: boolean;
  cases: number;
  avgTokens: number | null;
  maxTokens: number;
  trimmedCases: number;
  readerData: number;
  readerNoData: number;
  readerFailed: number;
}
export interface SREEvalCompare {
  base: SREEvalCompareRun;
  cand: SREEvalCompareRun;
  pairs: SREEvalPair[];
  headline: 'independent';
  independentKnown: boolean;
  independent: SREEvalCompareBlock;
  control: SREEvalCompareBlock;
  driftCases: string[];
  calibration: { base: SREEvalCalibration; cand: SREEvalCalibration };
  cost: { base: SREEvalCost; cand: SREEvalCost };
  agreement: { top1Same: SREEvalRatio; detOutcomeSame: SREEvalRatio };
  /** v0.10.1494 — Context Pack özeti (taban / aday). */
  pack?: { base: SREEvalPackSide; cand: SREEvalPackSide };
  note: string;
}
// CoSRE doğruluk ölçümü A2 — replay notlaması. Go aynası: internal/sre/replay_report.go
// (ReplayReport / ReplayItem / ReplayRun), replay_grade.go ReplaySummary, api/sre_replay.go.
export type SREReplayGrade = 'bullseye' | 'on_target' | 'miss' | 'nowhere';
/** plain — CoSRE Faz B kapalı (oyun kitabı / hipotez durumu / kanıt kapısı; B öncesi). */
/** CoSRE Faz E — noMemory: ekip notları kapalı (hafıza açık/kapalı kıyası). */
export interface SREReplayVariant { contextPack?: boolean; plain?: boolean; noMemory?: boolean; noKnown?: boolean }
export interface SREReplayRun {
  rep: number;
  state: string;
  reason?: string;
  conclusion?: string;
  top?: SREEvalHyp[];
  grade?: SREReplayGrade;
  score?: number;
  why?: string;
  reach?: boolean;
  reachBy?: 'evidence' | 'judge';
  /** CoSRE Faz B3 — kanıt kapısı "yetersiz" dedi (kök neden iddia edilmedi). */
  inconclusive?: boolean;
  gradeErr?: string;
  gradeAttempts?: number;
  finishedAt?: number;
  /** CoSRE ölçüm — yol notu (sre.ReplayPath; deterministik, biten tekrardan). */
  path?: SREReplayPath;
}
/** Go: sre.ReplayPath — wasted = sonucu hiçbir hipotez künyesine / bulguya girmeyen okuma. */
export interface SREReplayPath {
  steps: number;
  toolCalls: number;
  rounds: number;
  wasted: number;
  wastedSteps?: string[];
  capHit?: boolean;
  cap?: 'budget' | 'step';
}
export interface SREReplayItem {
  problemId: string;
  caseId: string;
  service: string;
  cause: string;
  category: string;
  culprit?: string;
  startedAt: number;
  state?: 'skipped';
  reason?: string;
  runs: SREReplayRun[];
  /** okuma anında: notlu koşuların ortalaması (yoksa null), yayılım = en yüksek − en düşük */
  mean: number | null;
  spread: number;
  unstable?: boolean;
}
export interface SREReplaySummary {
  problems: number;
  skipped: number;
  runs: number;
  pending: number;
  graded: number;
  errored: number;
  score: number | null;
  dist: Record<string, number>;
  reachKnown: number;
  reached: number;
  reachRate: number | null;
  multiRun: number;
  unstable: number;
  meanSpread: number | null;
  maxSpread: number;
  /** CoSRE Faz B3 — kapının "kanıt yetersiz" dediği koşu sayısı (eski rapor: yok). */
  inconclusive?: number;
  /** CoSRE ölçüm — yol notu medyanları (eski rapor: pathRuns 0 / null). */
  pathRuns?: number;
  capHits?: number;
  medSteps?: number | null;
  medToolCalls?: number | null;
  medRounds?: number | null;
  medWasted?: number | null;
}
export interface SREReplayReportBase {
  reportId: string;
  state: 'running' | 'done';
  trigger: 'manual' | 'schedule';
  by?: string;
  build?: string;
  /** notlayıcı tikin sunucu sürümü (sürüm geçişinde build'den ayrışır) */
  gradeBuild?: string;
  days: number;
  repeats: number;
  limit: number;
  from: number;
  to: number;
  variant: SREReplayVariant;
  createdAt: number;
  finishedAt?: number;
  found: number;
  judge?: string;
}
export interface SREReplayListItem extends SREReplayReportBase { summary: SREReplaySummary }
export interface SREReplayDetail extends SREReplayReportBase { summary: SREReplaySummary; items: SREReplayItem[] }
/** Go: sre.ReplayCompareSide / ReplayCompareItem / ReplayCompare (GET /api/sre/replay/compare). */
export interface SREReplayCompareSide {
  reportId: string;
  state: string;
  build?: string;
  gradeBuild?: string;
  createdAt: number;
  days: number;
  repeats: number;
  variant: SREReplayVariant;
  judge?: string;
  summary: SREReplaySummary;
}
export type SREReplayVerdict = 'improved' | 'regressed' | 'same' | 'ungraded' | 'only_base' | 'only_cand';
export interface SREReplayCompareItem {
  problemId: string;
  service: string;
  cause?: string;
  baseMean: number | null;
  candMean: number | null;
  delta: number | null;
  baseGrades: SREReplayGrade[];
  candGrades: SREReplayGrade[];
  verdict: SREReplayVerdict;
}
export interface SREReplayCompare {
  base: SREReplayCompareSide;
  cand: SREReplayCompareSide;
  scoreDelta: number | null;
  reachDelta: number | null;
  distDelta: Record<string, number>;
  medToolCallsDelta: number | null;
  medRoundsDelta: number | null;
  medWastedDelta: number | null;
  capHitsDelta: number;
  improved: number;
  regressed: number;
  same: number;
  ungraded: number;
  onlyBase: number;
  onlyCand: number;
  items: SREReplayCompareItem[];
}
export interface SREReplaySchedule { weekly: boolean; days: number; repeats: number; updatedBy?: string; updatedAt?: number }
export interface SREReplayListResponse {
  reports: SREReplayListItem[];
  schedule: SREReplaySchedule;
  enabled: boolean;
  grades: Record<string, number>;
}
export interface SREEvalRunsResponse {
  runs: SREEvalRun[];
  live: SREEvalLive;
  categories: Record<string, string>;
  unmapped: Record<string, string>;
  enabled: boolean;
}
export interface SREReviewDownvote {
  exchangeId: string;
  callId?: string;
  surface: string;
  createdAt: number; // unix ns
  userEmail?: string;
  reason?: string;
  comment?: string;
  prompt?: string;
  response?: string;
}
export interface SREEvalReviewResponse {
  days: number;
  items: SREReviewDownvote[];
  note: string;
}
// v0.10.1286 — Go: sre.Settings — GET/PUT /api/settings/sre (admin;
// system_settings["sre_agent"]). Sunucu NormalizeSettings'ten geçirir: 0 =
// varsayılan, aralık dışı tavana kırpılır (sınırlar: settings/sreSettingsForm.ts).
export type SREPriority = 'P1' | 'P2' | 'P3';
/** v0.10.1494 — Context Pack baseline referans türleri (Go sre.Baseline*; sunucu
 *  bilinmeyeni düşürür). */
export type SREContextPackBaseline = 'previous' | 'day_before' | 'week_before';

/** v0.10.1494 — system_settings["sre_agent.contextpack"] (Go sre.ContextPackSettings);
 *  GET/PUT /api/settings/sre/contextpack (admin, PUT audit'li). */
export interface SREContextPackSettings {
  enabled: boolean;
  /** 512–8000 (≈ 4 bayt/token); 0/eksik = 2000. */
  maxTokens: number;
  /** sıra korunur, tekrarsız; boş = [previous, week_before]. */
  baselines: SREContextPackBaseline[];
  /** 1–10; 0/eksik = 5. */
  topAnomalies: number;
  updatedBy?: string;
  updatedAt?: number; // unix ns
}

export interface SRESettings {
  /** yok = açık (varsayılan). */
  enabled?: boolean;
  /** yok = varsayılan [P1, P2]; [] = otomatik kuyruk KAPALI (elle "Araştır" çalışır). */
  autoPriorities?: SREPriority[];
  maxPerTick: number;
  maxPerHour: number;
  serviceCooldownMin: number;
  maxConcurrent: number;
  itemBudgetSec: number;
  maxAttempts: number;
  maxQueue: number;
  maxLLMCallsPerHour: number;
  /** CoSRE Faz B3 — kanıt kapısı kipi: yok = shadow (varsayılan: kayda yazılır, gösterilmez) | show | off. */
  evidenceGate?: SREEvidenceGateMode;
  /** CoSRE Faz C1 — Problem bildirimine araştırma özeti; yok = açık (varsayılan). */
  notifySummary?: boolean;
  /** v0.10.2477 — araştırma adımları: Problem grafı kökeni / etki olayları / onaylı benzer vakalar; yok = açık. */
  graphOrigin?: boolean;
  impactEvents?: boolean;
  similarCases?: boolean;
  /** v0.10.2493 — hata ayrıntısı okuması Context Pack'ten bağımsız; v0.10.2494: yok = AÇIK, false = kapalı. */
  errorDetailRead?: boolean;
  /** v0.10.2493 — gölge karar kaydı (mesaj sınıfı, boş kaynak, güven tavanı); v0.10.2494: yok = AÇIK, false = kapalı. */
  shadowVerdict?: boolean;
  updatedBy?: string;
  updatedAt?: number; // unix ns
}
export type SREEvidenceGateMode = '' | 'show' | 'off';

// v0.10.1434 — CoSRE araştırma programı PR 1: AI araç setleri (toolset).
// Go aynası: internal/mcptools/toolset.go ToolsetState + ToolsetHealth,
// internal/api/ai_toolsets.go aiToolsetsResponse (GET/PUT /api/ai/toolsets).
// health.state = sourcestate.State sözlüğü (yeni durum yok). Ad "Source" öneki:
// AIToolset (v0.10.1302) modele göre simple|full katalog varyantıdır — başka kavram.
export type AISourceToolsetHealthState =
  | 'ok' | 'empty' | 'unreachable' | 'unauthorized' | 'timeout' | 'partial'
  | 'delayed' | 'truncated' | 'not_configured' | 'error';
export interface AISourceToolsetHealth {
  state: AISourceToolsetHealthState;
  backend?: string;
  detail?: string;
  notes?: string[];
  usable: boolean;
}
export interface AISourceToolset {
  name: string;
  source: string;
  /** Kapatılamaz (services / traces / problems / meta). */
  required: boolean;
  enabled: boolean;
  health: AISourceToolsetHealth;
  tools: string[];
}
export interface AISourceToolsetsPayload {
  toolsets: AISourceToolset[];
  disabled: string[];
  updatedBy?: string;
  updatedAt?: string; // RFC3339
  rev: number;
  /** Yalnız PUT cevabı: bilinmediği için düşen adlar. */
  ignored?: string[];
}
// v0.10.1434 END

/** v0.10.1478 — GET /api/settings/anomaly-red-source/status (Go:
 *  anomaly.REDSourceStats / REDSourceFamilyStats). Dedektörün son tikinin
 *  ölçümü; lider olmayan pod boş döner (lastUnix 0). */
export interface AnomalyREDSourceFamilyStats {
  id: string;
  present: boolean;
  usable: boolean;
  reason?: string;
  serviceLabel?: string;
  envMatcher?: string;
  statusLabels?: string;
  statusServices: number;
  readyDetector: string;
}
export interface AnomalyREDSourceStats {
  mode: string;
  configured: boolean;
  reason?: string;
  lastUnix: number;
  lastMs: number;
  lastQueries: number;
  lastQueryErrors: number;
  lastBucketsFetched: number;
  pendingBuckets: number;
  frames: number;
  services: number;
  droppedServices?: number;
  lastError?: string;
  families: AnomalyREDSourceFamilyStats[];
  sources?: Record<string, Record<string, number>>;
  /** v0.10.1489 — alarm kuralı okuyucusunun son evaluator tiki (Go: anomaly.AlertVMStats). */
  alert?: AlertVMSourceStats;
  /** v0.10.1799 — özne bloğunun terfi sayacı (Go: api.subjectsStatus; diğer alanlar okunmuyor). */
  subjects?: { promotion?: SubjectPromotionCounts; promotionError?: string };
}

/** v0.10.1799 — chstore.SubjectPromotionCounts: son 24 sa iz taşıyan aday sayısı. */
export interface SubjectPromotionCounts {
  shadowCandidates: number;
  liveOpened: number;
  lastUnix: number;
  /** false: kolon görülmedi — sayılar "bilinmiyor". */
  measured: boolean;
}
export interface AlertVMSourceStats {
  mode: string;
  configured: boolean;
  reason?: string;
  lastUnix: number;
  lastMs: number;
  lastQueries: number;
  lastQueryErrors: number;
  lastSkipped: number;
  lastDiscoveryQueries: number;
  lastError?: string;
  families: { id: string; usable: boolean; reason?: string; services: number }[];
  sources?: Record<string, Record<string, number>>;
}

// ── Bildirim politikası (v0.10.1533, Problem standardı R5) ────────────────
// Go: internal/chstore/notify_policy.go (+ notify_policy_replay.go,
// notify_digest.go). Admin-only uçlar: /api/admin/notify-policy(/replay),
// /api/admin/notify-digest.
export type NotifyPolicyMode = 'off' | 'shadow' | 'enforce';
export type NotifyP3Mode = 'digest' | 'off' | 'immediate';
export interface NotifyImpactFloors {
  errorFailed5m: number; errorPct: number; minCalls5m: number;
  latencyP99DeltaMs: number; trafficDropPct: number; trafficMinBaselineCalls5m: number;
}
export interface NotifyPolicy {
  mode: NotifyPolicyMode;
  p3: NotifyP3Mode;
  digestTimes: string[];
  quietHours?: { from: string; to: string } | null;
  noiseDedupeHours: number;
  noiseMuteHours: number;
  template?: 'tr' | 'legacy';
  impactFloors: NotifyImpactFloors;
  /** v0.10.2540 — Problem bildirimlerinin sonundaki soru kanalı linki; boş = satır yok. */
  questionChannelUrl?: string;
  /** Açılış bekletmesi: ilk açılış bildirimi openHoldSec bekletilir; içinde kapanan gitmez. Varsayılan shadow / 90. */
  openHold?: NotifyPolicyMode;
  openHoldSec?: number;
  updatedBy?: string;
  updatedAt?: number;
}
export interface NotifyReplayOpenHoldDrop {
  id: string; ruleId: string; family: string; headline: string; priority: string; startedAt: number;
  livedSec: number; reopened: boolean; reopenAfterSec?: number; escalated: boolean; real: boolean;
}
export interface NotifyReplayOpenHold {
  mode: NotifyPolicyMode; holdSec: number; eligible: number; wouldDrop: number;
  byPriority: Record<string, number>; byFamily: Record<string, number>;
  p1Exempt: number; reopened: number; escalated: number; real: number; drops: NotifyReplayOpenHoldDrop[];
}
export interface NotifyReplayFamily {
  family: string; opened: number; sentBefore: number; sendRowsBefore: number; wouldSendAfter: number;
  holds: Record<string, number>; flapReopens: number; noiseMarked: number;
}
export interface NotifyReplayRecallCase {
  reason: 'real_mark' | 'confirmed_case'; id: string; caseId?: string; signature?: string;
  family: string; headline: string; priority: string; hold: string; startedAt: number;
}
export interface NotifyReplayReport {
  from: number; to: number; days: number; policy: NotifyPolicy;
  families: NotifyReplayFamily[]; totals: NotifyReplayFamily;
  recall: { checked: number; held: number; pass: boolean; cases: NotifyReplayRecallCase[]; outOfFunnel: number; notFound: number };
  shadow: Record<string, number>;
  truncated: { problems: boolean; sends: boolean; traffic: boolean };
  notes: string[];
  openHold?: NotifyReplayOpenHold;
  /** v0.10.2579 — SLO'suz servislerde VARSAYILAN hedefle burn ölçütü gölgesi; kip off ise yok. */
  burnDefault?: NotifyReplayBurnDefault;
}
export interface NotifyReplayBurnEpisode {
  service: string; severity: string; startedAt: number; endedAt: number; hours: number;
  fastRate: number; sloSource: string; notified: boolean;
}
export interface NotifyReplayBurnDefault {
  sloSource: string; mode: SLODefaultSetting['mode']; availabilityTarget: number; windowDays: number;
  evaluated: boolean; error?: string; servicesMeasured: number; servicesExplicit: number;
  breachHours: number; episodes: number; episodesBySeverity: Record<string, number>; extra: number;
  sentMeasured: number; fewer: number; fewerByPriority: Record<string, number>;
  sentUnmeasured: number; sentExplicit: number; truncated: boolean; list: NotifyReplayBurnEpisode[];
}
/** v0.10.2579 — GET/PUT /api/admin/slo-default (yalnız gölge). */
export interface SLODefaultSetting {
  mode: 'off' | 'shadow';
  availabilityTarget: number;
  latencyTarget: number;
  latencyBaselineFactor: number;
  updatedBy?: string;
  updatedAt?: number;
}
export interface NotifyDigestItem {
  signature: string; problemId: string; service: string; severity: string; priority: string; kind: string;
  headline: string; impact: string; confidence: string; startedAt: number; queuedAt: number; count: number;
}

// ── Log ML (ES log ML katmanı, dilim 0; docs/audits/ml-audit.md) ──────
// anomaly_events'ten AYRI tablo; stage=shadow Problem üretmez.
export interface MLEvent {
  id: string; detector: string; signal: 'log' | 'trace' | string; stage: 'shadow' | 'promoted' | string;
  service: string; level?: string; pod?: string; code?: string;
  startedAt: number; lastSeen: number; windowSec: number;
  baseline: number; observed: number; score: number; direction: 'up' | 'down' | string;
  evidence?: string; dupOf?: string;
  /** v0.10.2199 — ml_events olay-kaydı kolonları (liste satırı taşır; '' = eski kayıt). v0.10.2257: grup üyeleri bloğu okur. */
  class?: string; record?: string;
  /** v0.10.2272 — ml_events.publish_state ('invalid' = kayıt kullanılmaz). */
  publishState?: string;
  verdict?: 'anomaly' | 'not_anomaly'; verdictBy?: string; verdictAt?: number; note?: string; verdictReason?: string;
  /** v0.10.1843 — tek satır özet, sunucudaki ml.ExplainSummary'den (liste ucu doldurur). */
  summary?: string;
  /** v0.10.1874 — "Seyir": ≤ 24 nokta (olay anı kaydından), a = başlangıç indeksi; kayıt yoksa yok. */
  spark?: { v: number[]; a: number };
  /** v0.10.1874 — "Servis tipi": profil (always_on | business_hours | low_traffic | batch | unknown) + Türkçe etiket. */
  profile?: string; profileLabel?: string;
  /** v0.10.2013 (anomali tekilleştirme D2) — dedektörler arası grup: aynı servis, örtüşen pencere (okuma anında). */
  groupId?: string; groupSize?: number; groupDetectors?: string[];
  /** v0.10.2021 — grubun aralığı (unix ns) ve sinyalleri, grubun TÜM üyelerinden (liste satırı = grup). */
  groupStart?: number; groupEnd?: number; groupSignals?: string[];
  /** v0.10.2015 (D3) — grubun en son gölge terfi kararı (Problem AÇILMAZ; yalnız "açardı" kaydı). */
  groupShadow?: MLGroupDecision;
  /** v0.10.2089 — servis düzeyi olayın (svc_error_rate / svc_breadth) gölge Problem kararı (ml.SvcShadow). */
  svcShadow?: MLSvcShadow;
}
/** v0.10.2089 — internal/ml/svc_shadow.go SvcShadow aynası: anomaly-auto:svc:<svc> kapı kararı.
 *  v0.10.2130: canlı — live + problemId dolu ise Problem açıldı / tazelendi (grup sahipliğinde grup Problem'i). */
export interface MLSvcShadow {
  wouldOpen: boolean; owner?: boolean; rule: string; joinsRule?: string;
  priority?: string; priorityReason?: string; value: number; threshold: number; reason: string; at: number;
  live?: boolean; problemId?: string;
  /** v0.10.2528 — reason'ın metin anahtarı (Go chstore.StdMsg); TR arayüz reason'ı aynen çizer, yoksa reason. */
  reasonMsg?: StdMsg;
}
/** v0.10.2089 — ml.SvcCompareRow aynası: eski servis düzeyi Problem ↔ yeni gölge kararı. diff: matched | missed | extra | late. */
export interface MLSvcCompareRow {
  service: string; oldRule?: string; oldStart?: number; oldPriority?: string;
  newDetector?: string; newStart?: number; newPriority?: string; diff: 'matched' | 'missed' | 'extra' | 'late' | string;
}
/** v0.10.2089 — GET /api/ml/svc-shadow-compare (api/ml_svc_shadow.go svcShadowCompareResponse). */
export interface MLSvcShadowCompare { days: number; rows: MLSvcCompareRow[]; counts: Record<string, number>; truncated: boolean }
/** GET /api/ml/measure-gaps (chstore.MLMeasureGap): servis alarmının ölçülemediği süre, unix sn; open = sürüyor. */
export interface MLMeasureGap { detector: string; from: number; to: number; open?: boolean }
/** v0.10.2310 — ml.EngineSubjectStats aynası (Davis özne kolu). */
export interface EngineCompareSubjectStats {
  series: number; episodes: number; episodesExact: boolean; matched: number; only: number; noCounterpart: number;
  wouldOpen: number; withProblem: number; medianSec: number; short: number; perDay: number;
}
/** v0.10.2310 — ml.EngineMLStats aynası (ML kolu). */
export interface EngineCompareMLStats {
  events: number; matched: number; only: number; indeterminate: number; wouldOpen: number; liveOpened: number;
  withProblem: number; medianSec: number; short: number; perDay: number;
}
/** v0.10.2310 — ml.EngineCompareRow aynası. family: latency | errors | throughput | consumer_lag. */
export interface EngineCompareRow {
  service: string; family: string; source: 'metric' | 'sampled_trace' | string; biased: boolean;
  subject: EngineCompareSubjectStats; ml: EngineCompareMLStats;
  examples: { onlySubject: string[]; onlyMl: string[] };
}
/** v0.10.2310 — GET /api/anomalies/engine-compare (api/anomaly_engine_compare.go engineCompareResponse). */
export interface AnomalyEngineCompare {
  days: number; fromNs: number; toNs: number; toleranceSec: number; shortSec: number;
  config: { subjects: { endpoint: boolean; queue: boolean; promotionMode: string }; ml: { enabled: boolean; groupProblems: boolean; detectorsOff: string[] } };
  refProblems: number;
  totals: { subject: EngineCompareSubjectStats; ml: EngineCompareMLStats };
  rows: EngineCompareRow[];
  caveats: string[];
  truncated: { subject: boolean; ml: boolean; problems: boolean; rows: boolean };
}
/** v0.10.2051 — /api/anomalies/unified satırı (internal/api/anomalies_unified.go
 *  unifiedAnomalyRow): ML grupları + eski dedektör olayları sunucuda birleşir.
 *  Liste kipinde yalnız lider (mlLead YA DA legacyLead; ML liderinde kanıt yok),
 *  olay kipinde (`?event=`) üyeler de (ml / legacy). */
export interface UnifiedAnomalyRow {
  key: string; service: string;
  start: number; end: number; // unix ns
  signals: ('trace' | 'log' | 'metric')[];
  status: 'running' | 'watching' | 'done' | 'rejected';
  mlLead?: MLEvent; legacyLead?: AnomalyEvent;
  mlCount: number; legacyCount: number;
  ml?: MLEvent[]; legacy?: AnomalyEvent[];
  /** v0.10.2473: yalnız held görünümünde — satırın kaldığı gürültü kapıları (elenme nedeni). */
  heldGates?: HeldGate[];
  /** v0.10.2482: yalnız bağlanmamış listede — "neden Problem değil (henüz)" (lib/whyNotProblem.ts). */
  whyNot?: import('./whyNotProblem').WhyNotProblem;
}
/** v0.10.2473 — gürültü kapısı kipi (ml ayarı publishGates; yok = on). */
export type MLGatesMode = 'off' | 'shadow' | 'on';
/** v0.10.2473 — kalan gürültü kapısı: ad, gözlenen değer, eşik. */
export interface HeldGate { name: 'min_volume' | 'min_abs_diff' | 'visible_deviation' | (string & {}); value: number; threshold: number }
/** v0.10.2051 — unifiedAnomaliesResponse. total = bu bölümün kesin satır sayısı
 *  (süzgeç sonrası); truncated = bir kaynak okuma tavanına değdi (son 24 saat);
 *  partial = o kaynak okunamadı. */
/** v0.10.2243 (anomali kartı Dilim C) — /anomalies görünümü: '' servis listesi, platform = telemetry_volume, held = gürültü kapılarında elenenler. */
/** v0.10.2476 — load = "Yük ve yapı" (Problem açmayan yük / yapı dedektörleri). */
export type AnomalyView = '' | 'platform' | 'load' | 'held';
export interface UnifiedAnomaliesPage {
  items: UnifiedAnomalyRow[]; total: number; openTotal: number; doneTotal: number;
  offset: number; limit: number; truncated: boolean; partial?: 'ml' | 'legacy' | 'problems'; // v0.10.2481 problems: bağ süzgeci uygulanamadı
  row?: UnifiedAnomalyRow;
  /** v0.10.2473: yalnız held görünümünde — gürültü kapısı kipi ve sayaç (son 24 sa: elenen olay + kapı başına olay). */
  gatesMode?: MLGatesMode;
  held?: { events: number; byGate: Record<string, number> };
}
/** v0.10.2015 — ml.GroupDecision aynası (internal/ml/group_gate.go). */
export interface MLGroupDecision {
  group: string; wouldOpen: boolean; rule: string; severity?: string; priority?: string; reason: string; detectors: string[]; at: number;
  /** v0.10.2052 (D4): batch sonrası farklı sinyaller; bitmiş grup; canlı Problem (açtı/tazeledi) ve kimliği. */
  signals?: string[]; finished?: boolean; live?: boolean; problemId?: string;
  /** v0.10.2058 Davis tek-olay kolu; v0.10.2092 CANLI: tek sinyalin güçlü + uzun kötüleşmesi Problem açar (wouldOpen da true). */
  singleWouldOpen?: boolean; singleEvent?: string;
  /** v0.10.2476 — consumer lag beklenen günlük desen (P3): gün sayısı + cümle (TR, sunucu). */
  patternDays?: number; pattern?: string;
  /** v0.10.2528 — reason'ın metin anahtarı (Go chstore.StdMsg); TR arayüz reason'ı aynen çizer, yoksa reason. */
  reasonMsg?: StdMsg;
}
/** v0.10.1843 — ml.ExplainCard aynası (internal/ml/explain_card.go). Boş impact = satır yok. */
export interface ExplainLink { label: string; href?: string }
export interface ExplainItem { text: string; link?: ExplainLink }
export interface ExplainTechnical { detector: string; score: string; signature: string; thresholds: string; expected: string; revision: string; series?: string;
  /** v0.10.2044 — "Dedektörün ölçtüğü" (metrik olayı). */
  measured?: string }
/** v0.10.2044 — ml.ExplainValue: metrik özetinin değer parçası (cümlede birebir). */
export interface ExplainValue { text: string; measured: string; unit?: string; direction?: string }
export interface ExplainHeader {
  kind: 'metric' | 'trace' | 'log' | string; detector: string; service: string; serviceHref: string; open: boolean; status: string;
  profile: string; profileLabel?: string; subject?: ExplainLink;
  /** v0.10.2528 — status cümlesinin kodu + süresi (dk); TR arayüz status'u aynen çizer, yoksa status. */
  statusCode?: 'chronic' | 'promoted' | 'running' | 'noData' | 'done' | string; statusMin?: number;
}
/** v0.10.1846 — ml.ExplainPlay (internal/ml/explain_play.go): adımlar + kova başına cümle (sunucuda kurulur). */
export interface PlayStep { key: 'first' | 'detect' | 'peak' | 'end' | 'open' | string; label: string; t: number }
export interface PlayFrame { t: number; clock: string; text: string }
export interface ExplainPlay { steps: PlayStep[]; frames: PlayFrame[]; from: number }
export interface ExplainCard {
  summary: string; what: string; howMuch: string; since: string; impact?: string; whyItMatters: string;
  whatChanged: ExplainItem[]; whereToLook: ExplainLink[]; technical: ExplainTechnical; header: ExplainHeader;
  play?: ExplainPlay;
  value?: ExplainValue;
}
export interface MLDetectorScore {
  detector: string; signal?: string; events: number;
  /** v0.10.2484 — TEK tanım: samples = kurala girebilen etiket n (olay oyu + onaylı vaka), hits = doğru, hitRate = precision. */
  samples: number; hits: number; hitRate: number;
  // v0.10.2484 — precision programı B.1 (Go chstore.MLDetectorScore; tek CH toplaması). Eski sunucu → alanlar yok.
  linked?: number; wrong?: number; precision?: number; wilsonLo?: number; wilsonHi?: number; coverage?: number;
  bySource?: { vote: number; case: number; caseCorrect: number };
  notActionable?: number;
  notAnomalyReasons?: { noDeviation: number; noImpact: number; expected: number; other: number; none: number };
  /** Problem triyajı (D4) — KURAL DIŞI, eligible her zaman false. */
  triage?: { n: number; real: number; eligible: boolean };
  /** Haftalık etiket kuyruğundan verilen oylar (organikten ayrı). */
  queue?: { n: number; correct: number; wilsonLo: number; wilsonHi: number };
  medianLabelSec?: number; labellers?: number; worstSvc?: string; worstSvcShare?: number;
  /** v0.10.2486 — kurala girebilen etiketlerin farklı gün sayısı (B.2 ≥ 5 gün). */
  labelDays?: number;
  linkedShortAuto?: number; shortAutoShare?: number;
  /** n < 20 ya da kapsama < %5 → "karar için yetersiz" (gri). */
  insufficient?: boolean;
  /** Muaf: etki kuralı aileleri ve metric_kafka. */
  exempt?: boolean;
}
/** v0.10.2484 — GET /api/ml/label-queue (Go api.mlLabelQueueResponse). */
export interface MLLabelQueueItem { id: string; detector: string; service: string; startedAt: number }
export interface MLLabelQueue { week: string; size: number; doneWeek: number; items: MLLabelQueueItem[]; truncated: boolean }
/** Yerleşik dedektörler görünümü (v0.10.1766): own = anomaly_sensitivity içindeki eski anahtarlar. */
// v0.10.2087: kendi-anahtar görünümü (own) silindi — son üye op_latency de gitti.
export interface NativeDetectorsView { names: string[]; detectors: Record<string, boolean> }
/** Kalite çerçevesi (v0.10.1751, üç sinyal ortak; v0.10.2269 hygieneOff kalktı — kararlar tabanı değiştirmez). */
export interface MLQuality {
  impactMinRel: number; impactMinAbs: number; regimeHours: number; confirmWindowMin: number;
}
/** Replay kaydı (v0.10.1752, ml_event_snapshots): JSON alanlar ham string. */
/** v0.10.2036 — ml.SourceQuery + /api/ml/source-series yanıtı (metrik / bağımlılık olayının detay grafiği). */
/** panel (v0.10.2060): Thanos grafiğinin eşi Pods paneli — 'pods-resource' (CPU/Bellek, aynı sorgu) | 'pods' (aynı pod kümesi). */
export interface MLSourceQuery { expr: string; cluster?: string; unit?: string; label: string; by?: string; panel?: 'pods-resource' | 'pods' }
/** reason (v0.10.2061): canlı seri yokken neden (tek düz cümle; sunucu ml_source_series.go). */
/** v0.10.2480 — reasonCode: canlı seri yokken nedenin sınıfı; detail: kaynağın hata metni (URL'siz); labels: ifadenin etiketleri olay kanıtından mı keşiften mi. */
export interface MLSourceSeries { query: MLSourceQuery; stepSec: number; series: SpanMetricSeries[]; truncated?: boolean; reason?: string; reasonCode?: string; detail?: string; labels?: 'event' | 'discovery' | string;
  /** CPU throttle grafiği (2026-12-18): çizilmeyen pod sayısı ve eşik (%). */
  more?: number; threshold?: number }
/** v0.10.2035 — logstore.LogSeries aynası (/api/anomalies/log-chart; seviye bandı başına bir seri). */
export interface LogHistogramSeries { name: string; points: { t: number; v: number }[] }
export interface MLSnapshot {
  eventId: string; detector: string; signal: string; service: string; part: string;
  detectedAt: number; lastSeen: number; bucketSec: number; series: string;
  baselineMed: number; baselineMad: number; thresholds: string; configHash: string; dayClass: string;
  dwell: string; confirmIds: string[] | null; evidence: string; samples: string; deploys: string; complete: boolean;
}
export interface MLSample { t: number; traceId?: string; body?: string; kind: 'span' | 'log' | string }
/** v0.10.1843 — snapshot null: kayıt yok/düşmüş, kart canlı olay satırından. */
/** v0.10.1845 — olay satırının etiketi (anomaly_verdicts 'ml:'); yoksa null. */
export interface MLReplayVerdict { verdict: 'anomaly' | 'not_anomaly' | string; by?: string; at?: number; note?: string; /** v0.10.2256 — "Sorun değil" nedeni (yalnız karne etiketi). */ reason?: string }
/** v0.10.1870 — "Olayın seyri" ek katmanı: referans çizgisi (ms) + Go'da kurulmuş etiket. */
export interface CourseLine { ms: number; label: string }
/** v0.10.1870 — endpoint'li trace olayının ısı haritası penceresi (ns) ve süzgeci (ml.TraceCourse). */
export interface TraceCourse {
  view: 'heatmap' | 'dots' | string; service: string; route?: string;
  fromNs: number; toNs: number; onsetNs: number; endNs: number; line?: CourseLine;
  /** v0.10.1872 — az çağrılan servis: ısı haritası yerine tek tek çağrılar (view 'dots'). */
  dots?: CallPoint[]; dotsCapped?: boolean; dotsUnread?: boolean; dotsSummary?: string;
}
/** v0.10.1873 — ml.EndpointEvidenceRow: olay penceresi vs önceki eşit pencere (spanmetrics MV). */
export interface EndpointEvidenceRow { route: string; calls: number; p95Ms: number; prevP95Ms?: number; deviates?: boolean; focus?: boolean; href: string }
/** v0.10.1873 — ml.PatternEvidenceRow: yeni ve artan mesaj kalıbı (örneklem içi sayı; compare sunucuda kurulur). */
export interface PatternEvidenceRow { template: string; count: number; compare: string; new?: boolean; firstSeen?: string; sample?: string; href: string }
/** v0.10.1873 — ml.MetricNeighbor: dedektörün aynı servis için izlediği başka bir metrik ifadesi (ml_series). */
export interface MetricNeighbor { part: string; label: string; unit?: string; times: number[]; values: number[]; text: string }
/** v0.10.1873 — GET /api/ml/{id}/evidence/{kind} gövdesi (pencere ns; satır türü kind'a göre). */
export interface MLEvidence<R> {
  rows: R[]; from?: number; to?: number; prevFrom?: number;
  prevOK?: boolean; baseOK?: boolean; sampled?: number; cap?: number; degraded?: boolean;
}
export type MLEvidenceKind = 'endpoints' | 'patterns' | 'metrics';
/** v0.10.1872 — chstore.MLCallPoint: tek giriş çağrısı (t unix ms, süre ms). */
export interface CallPoint { t: number; ms: number; err?: boolean; traceId?: string }
/** v0.10.1871 — yığılı çubuk katmanı (ml.LogStack); values times ile hizalı, etiket sunucudan. */
export interface LogStack { key: string; label: string; new?: boolean; values: number[] }
/** v0.10.1871 — log olayının yığılı grafiği (ml.LogCourse): times = olay anı kaydının kovaları; shadow = beklenen üst (null = bantsız kova). */
export interface LogCourse { times: number[]; shadow?: (number | null)[]; byPattern: LogStack[]; byLevel?: LogStack[] }
/** v0.10.1870 — replay yanıtının `course` alanı (ml.ExplainCourse); sinyale göre biri dolu. */
export interface ExplainCourse { trace?: TraceCourse; log?: LogCourse }
/** v0.10.2247 (anomali kartı G) — ml.EventRecord + kimlik (ml.RecordView). Zamanlar unix ns, snapshot t0 unix sn. */
export interface MLRecordSnapshot { t0: number; step: number; aggregation: string; v: number[]; lo?: number[]; hi?: number[]; n?: number[] }
export interface MLRecordGate { name: string; passed: boolean; value: number; threshold: number; reason?: string; notEvaluable?: boolean }
export interface MLRecordEvidence { kind: string; source: string; summary: string; link?: string; independent: boolean }
export interface MLRecordContext { measure: string; source: string; query: string; unit: string; method: string; snapshot: MLRecordSnapshot }
export interface MLRecordView {
  v: number;
  subject: { entityId?: string; service: string; operation?: string; pod?: string; resolved: boolean };
  series: { source: string; query: string; aggregation: string; unit: string; stepSec: number; kind?: string };
  baseline: { expected: number; lo: number; hi: number; method: string; stepSec: number };
  direction: string; onsetAt: number; detectedAt: number; endedAt?: number;
  /** v0.10.2359: '' = banda döndü; 'no_data' = veri gelmedi, izlenemedi. */
  endReason?: string;
  peakValue: number; valueAtDetection: number; expectedValue: number;
  volume: number | null; volumeReason?: string;
  evidence: MLRecordEvidence[] | null; class: string; gates?: MLRecordGate[];
  snapshot: MLRecordSnapshot; context?: MLRecordContext[]; title: string;
  detector: string; publishState?: string; metricId?: string; metricLabel?: string;
  /** v0.10.2380 — hata oranı kaydında en yeni ölçülen dakikanın istek bölümü. */
  requests?: StdRequestSplit;
}
export interface MLReplay { snapshot: MLSnapshot | null; related: MLSnapshot[]; card: ExplainCard; verdict?: MLReplayVerdict | null; course?: ExplainCourse; record?: MLRecordView | null }
export interface MLBacktestDetector { detector: string; fired: number; tp: number; fp: number; unlabeled: number; positives: number; covered: number; precision: number; recall: number }
export interface MLBacktestHit { detector: string; part: string; from: number; to: number; peakZ: number; label?: string }
export interface MLBacktestResult {
  signal: string; service: string; from: number; to: number; series: number; buckets: number; configHash: string;
  detectors: MLBacktestDetector[]; hits: MLBacktestHit[]; truncated: boolean;
}
export interface MLConfig {
  enabled: boolean;
  detectors: Record<string, boolean>;
  bucketSec: number; tickSec: number; timeoutMs: number; maxServices: number; maxEsQueriesPerTick: number;
  baselineDays: number; minBaselineRate: number; dwellBuckets: number; dailyEventCap: number;
  ingestLagSec: number; minBaselineSamples: number; criticalZ: number; influencerField: string; errorLevels: string[];
  backfillTimeoutMs: number; backfillIntervalMs: number; vmTargetCardinality: number; vmServiceBatch: number;
  slowRequestSec: number; minAffectedRequests: number; chronicEpisodes: number;
  metricFamilies: Record<string, MLMetricExpr[]>;
  quality: MLQuality;
  /** v0.10.1814: günlük baseline gözlem işi (`ml.baseline.enabled`); yok = kapalı. */
  baseline?: { enabled: boolean };
  /** v0.10.2052 (D4): ≥ 2 sinyalli ML grubu Problem açar; yok = açık. */
  groupProblems?: boolean;
  /** v0.10.2473: gürültü kapısı kipi; yok = on (varsayılan). */
  publishGates?: MLGatesMode;
  /** v0.10.2476: günlük tekrarlayan consumer lag Problem'i P3; yok = açık. */
  lagDailyPattern?: boolean;
  /** v0.10.2486: otomatik gölge kuralı (precision B.2); yok = varsayılan (shadow). */
  precisionShadow?: MLPrecisionShadow;
  /** v0.10.2517 — `ml.memLeak` (Go chstore.MLMemLeakSettings); mode yok = signal. */
  memLeak?: { mode?: 'signal' | 'problem'; lookbackHours?: number; evalEveryMin?: number; minGrowthPct?: number; minGrowthMiB?: number; minR2?: number; horizonHours?: number };
  /** CPU throttle dilim 2 — `ml.cpuThrottle` (Go chstore.MLCPUThrottleSettings); mode yok / tanınmayan = problem. */
  cpuThrottle?: { mode?: 'signal_only' | 'problem'; evalEveryMin?: number };
}
/** v0.10.2486 — `ml.precisionShadow` (Go chstore.MLPrecisionShadow). */
export type MLPrecisionMode = 'off' | 'shadow' | 'on';
export interface MLPrecisionShadow {
  mode: MLPrecisionMode; minLabels: number; demoteUpper: number; restoreLower: number;
  windowDays: number; maxPerDay: number; maxShare: number; pins: Record<string, 'on' | 'shadow'>;
}
/** v0.10.2486 — günlük değerlendirme kaydı (Go chstore.MLPrecisionRecord). */
export interface MLPrecisionRecord {
  day: string; at: number; detector: string; outcome: string; reason: string;
  n: number; correct: number; wrong: number; lower: number; upper: number; window: number; mode: string;
  problemsFed: number; problemsReal: number;
}
export type MLPrecisionStatus = 'on' | 'would_demote' | 'shadow' | 'pinned';
/** v0.10.2486 — karne zarfındaki gölge kuralı bloğu (Go api.mlPrecisionView). */
export interface MLPrecisionView {
  mode: MLPrecisionMode; settings: MLPrecisionShadow;
  detectors: Record<string, { status: MLPrecisionStatus; pin?: string; since?: number; reason?: string }>;
  records: MLPrecisionRecord[] | null;
  fed: Record<string, { fed: number; real: number }>;
  wouldDemote: string[] | null;
  lastEvalAt?: number; lastError?: string;
}
/** v0.10.1886 — önerilen ML kurulumu (GET /api/admin/ml/recommended; salt-okunur). */
export interface MLSourceCheck { id: string; label: string; checked: boolean; present: boolean; note?: string }
/** key: "enabled" (ana anahtar) ya da dedektör adı. */
export interface MLRecommendChange { key: string; from: boolean; to: boolean; reason: string }
export interface MLRecommended { vmConfigured: boolean; checks: MLSourceCheck[]; changes: MLRecommendChange[]; config: MLConfig }
/** load (v0.10.1811): seri servisin yükünü ölçer; batch kalıbına giren serviste değerlendirilmez. */
export interface MLMetricExpr { id: string; label: string; expr: string; direction: 'up' | 'down' | 'both'; unit?: string; load?: boolean }
/** Geçmiş doldurma ilerlemesi (v0.10.1763, system_settings ml_backfill:<signal>). */
export interface MLBackfillProgress {
  signal: string; total: number; done: number; missing: number[] | null; doneUntil: number; planEnd: number;
  complete: boolean; running: boolean; startedAt: number; updatedAt: number; lastError?: string;
}
export interface MLBackoffEntry { family: string; until: number; failures: number; lastError?: string }
export interface MLSignalTick { ran: boolean; services: number; sourceMs: number; candidates: number; suppressed: number; written: number; partial: number; batchCut?: number; error?: string;
  /** v0.10.2063: dedektör → "ölçülemedi" gerekçesi (kaynak / etiket yok; sağlıklı da anomali de değil). */
  unmeasured?: Record<string, string> }
/** Son tik durumu (v0.10.1764, system_settings ml_tick_status). */
export interface MLTickStatus {
  at: number; durationMs: number; events: number; steps?: Record<string, number>; signals?: Record<string, MLSignalTick>;
  backoff: MLBackoffEntry[]; partial?: number; docs?: number; lastError?: string;
  /** v0.10.1811: batch kuralının bu tikte kestiği aday (ml_events'e yazılmadı). */
  batchCut?: number;
  /** v0.10.1812: sinyal türü başına ölçüm + tik toplam sorgu sayıları. */
  kinds?: Record<string, MLKindTick>;
  es?: number; vm?: number; ch?: number;
  /** v0.10.2015 (D3): bu tikte gölge karar verilen grup / Problem "açardı" sayısı. */
  shadowGroups?: number; shadowWouldOpen?: number;
  /** v0.10.2058: tek sinyal kolu (yalnız gölge) — "Tek sinyal: Problem açardı" sayısı. */
  shadowSingleWouldOpen?: number;
  /** v0.10.2089: servis düzeyi gölge kapısı — "Problem açardı" servis sayısı + bunların P1 olanları. */
  shadowSvcWouldOpen?: number; shadowSvcP1?: number;
  /** v0.10.2130 — bu tikte servis düzeyi kararla AÇILAN ML Problem'i (groupOpened bunları da sayar). */
  svcOpened?: number;
  /** v0.10.2052 (D4): grup → Problem canlı mı; bu tikte açılan / tazelenen / kapanan grup Problem'i. */
  groupLive?: boolean; groupOpened?: number; groupRefreshed?: number; groupResolved?: number;
  /** v0.10.2092: bu tikte tek sinyal kolundan AÇILAN grup Problem'i. */
  groupSingleOpened?: number;
  /** v0.10.2037: suçlu seri kırılım sorgusu (yeni açılan / tepesi büyüyen metrik olayı). */
  contribQueries?: number;
  /** v0.10.2045: katalogda olmayan log servis adı — çözülemedi (yazılmadı) / pod'dan çözüldü. */
  logSvcUnmatched?: number; logSvcViaPod?: number;
  /** v0.10.2019: metrik ailesi başına otomatik seçilen kaynak (ayar değil) + tikin Thanos ölçümü. */
  metricSources?: Record<string, MLMetricSource>;
  thanos?: MLThanosTick;
  /** v0.10.2241 (A1) + v0.10.2343 (K16): yayın kapısı gölge raporu (dedektör başına, son publishGatesWindowH sa). */
  publishGates?: Record<string, MLGateShadow>;
  publishGatesWindowH?: number;
  /** v0.10.2473: tikin okuduğu gürültü kapısı kipi (off | shadow | on), on mu ve ölçüt metni (sunucu, TR). */
  publishGatesMode?: string; publishGatesEnforced?: boolean; publishGatesCriterion?: string;
}
/** chstore.MLGateShadow aynası (internal/chstore/ml_status.go). */
export interface MLGateShadow {
  evaluated: number; wouldPublish: number; wouldDrop: number; wouldInfo: number; wouldTelemetryVolume: number;
  notEvaluated: number; invalid: number;
  failedByGate?: Record<string, number>; notEvaluableByGate?: Record<string, number>;
  /** v0.10.2343: tutulacak olaylardan açık Problem'le çakışan / ML Problem kararına giren; örnek kimlikler (≤ 3). */
  wouldDropProblem: number; wouldDropEscalated: number; dropExamples?: string[];
}
/** v0.10.2019 — chstore.MLMetricSource aynası. source: vm | thanos | none | '' (ölçülemedi). */
export interface MLMetricSource { source: string; clusters?: string[]; checkedAt?: number; note?: string }
/** v0.10.2019 — chstore.MLThanosTick aynası. */
export interface MLThanosTick { queries: number; ms: number; maxMs: number; errors: number; budgetCut?: number; unmatched?: number; failed?: string[] }
/** Sinyal türünün son tik ölçümü (v0.10.1812, audit §10 dilim 1.1). dropped = ES terms tavanı dışında kalan servis (yalnız log). */
export interface MLKindTick { services: number; series: number; seriesRows: number; es: number; vm: number; ch: number; dropped: number; durationMs: number }
/** Baseline günü koşusu (v0.10.1814, Go chstore.MLBaselineRun). */
export interface MLBaselineRun {
  day: string; trigger: 'auto' | 'manual'; rows: number; series: number; slices: number; truncated?: number;
  durationMs: number; error?: string; at: number;
}
/** Günlük baseline işinin durumu (v0.10.1814, system_settings ml_baseline_status; Go chstore.MLBaselineStatus). */
export interface MLBaselineStatus {
  lastDay?: string; running?: string; last?: MLBaselineRun; manual?: MLBaselineRun; updatedAt?: number;
  /** v0.10.1816: haftalık profil koşusu. */
  profileWeek?: string; profiles?: MLProfileRun;
}
/** Baseline geçmiş doldurma planı (v0.10.1815, Go ml.BaselineBackfillPlan; ?estimate=1). */
export interface MLBaselineBackfillPlan {
  days: number; signals: string[]; es: number; vm: number; ch: number; intervalMs: number; timeoutMs: number; estimatedSec: number;
  perSignal: Record<string, { days: number; es: number; vm: number; skipped?: string }>;
  notCovered: string[];
}
/** Sinyal başına ilerleme (Go chstore.MLBaselineBackfillSignal). */
export interface MLBaselineBackfillSignal {
  daysTotal: number; daysDone: number; rows: number; errors: number; lastError?: string; skipped?: string; done?: string[];
}
/** Geçmiş doldurma durumu (system_settings ml_baseline_backfill; Go chstore.MLBaselineBackfillStatus). */
export interface MLBaselineBackfillStatus {
  id: string; days: number; signals: string[]; planDays: string[]; by?: string; startedAt: number; updatedAt: number;
  running: boolean; complete: boolean; cancelled: boolean; stopped?: string;
  perSignal: Record<string, MLBaselineBackfillSignal>;
}
export interface MLBaselineBackfillRequest { id: string; days: number; signals: string[]; by?: string; at: number; cancel?: boolean }
/** Profil kanıtı (v0.10.1816, Go ml.ProfileEvidence): kuralın kullandığı sayılar; tanımsız oran yok. */
export interface MLProfileEvidence { dailyMedianCalls: number; emptyBizShare: number; offOnRatio?: number; weekendRatio?: number; weeks: number }
/** Servis profili (v0.10.1816, Go ml.ServiceProfile; ml_learned kind=profile etkin revizyonu). */
export interface MLServiceProfile {
  service: string; profile: string; pinned: boolean; reason?: string; source: 'auto' | 'manual'; by?: string;
  changedAt: number; rev: number; auto?: string; evidence?: MLProfileEvidence;
}
export interface MLServiceProfilePage { items: MLServiceProfile[]; total: number; offset: number; limit: number }
/** Haftalık profil koşusu özeti (Go chstore.MLProfileRun). */
export interface MLProfileRun { week: string; services: number; changed: number; durationMs: number; error?: string; at: number }
/** GET /api/ml/baseline/backfill yanıtı. */
export interface MLBaselineBackfillView { status: MLBaselineBackfillStatus | null; request: MLBaselineBackfillRequest | null }
/** v0.10.1829: system_settings `log_masker_version` (Go chstore.LogMaskerState); zamanlar unix ns. */
export interface LogMaskerState { version: number; from?: number; changedAt?: number; quietUntil?: number }
export interface MLScorecard {
  tick?: MLTickStatus;
  /** v0.10.1814: günlük baseline işi durumu. */
  baseline?: MLBaselineStatus;
  /** v0.10.1829: log kalıbı maskesi sürümü + yeni-şablon sessiz penceresi (Go chstore.LogMaskerState). */
  logMasker?: LogMaskerState;
  windowDays: number; detectors: MLDetectorScore[]; bySignal?: MLDetectorScore[]; backfill?: MLBackfillProgress[];
  /** v0.10.2067: dedektör → açık mı (ana anahtar VE dedektör); eski terfi kapısı (gates/promotion) kalktı. */
  enabled?: Record<string, boolean>; signals: Record<string, string>;
  /** v0.10.2486: otomatik gölge kuralı (yalnız rapor kipi varsayılan). */
  precisionShadow?: MLPrecisionView;
}

// ── Login özeti (v0.10.1907) — GET /api/public/login-summary (kimliksiz; Go
// internal/loginsummary.Response). Özet kapalıyken {enabled:false,ready:false};
// anlık görüntü yok/eski iken {enabled:true,ready:false}. Seri zamanları unix ns.
export interface LoginSummaryHttpSummary {
  now_rps: number;          // HTTP istek/sn (son kova)
  grpc_now_rps?: number;    // v0.10.1923 — gRPC istek/sn
  kafka_now_mps?: number;   // v0.10.1923 — Kafka tüketilen mesaj/sn
  avg_now_s?: number;       // HTTP ortalama yanıt (sn)
}
export interface LoginSummaryHttp {
  from: number; to: number; step_s: number; // from/to unix ms
  throughput?: SpanMetricSeries;            // HTTP istek/sn, tek seri
  grpc?: SpanMetricSeries;                  // v0.10.1923 — gRPC istek/sn
  kafka?: SpanMetricSeries;                 // v0.10.1923 — Kafka mesaj/sn
  avg?: SpanMetricSeries;                   // saniye (HTTP ortalama = toplam süre / istek sayısı)
  summary: LoginSummaryHttpSummary;
}
export interface LoginSummaryActivity {
  logins: number; cosre_questions: number; // v0.10.1915: rollouts_tracked + traces_viewed kaldırıldı
}
export interface LoginSummaryNode { id: string; tier: 'gw' | 'bff' | 'svc' | 'db' | 'queue'; weight: number; name?: string }
export interface LoginSummaryEdge { from: string; to: string; weight: number }
// v0.10.1937 — stars: siluet dışındaki her servis ADSIZ yıldız: [yoğunluk 0..1, en yakın düğümün `nodes` dizini ya da -1].
export interface LoginSummaryTopology { window_s: number; named: boolean; nodes: LoginSummaryNode[]; edges: LoginSummaryEdge[]; stars?: [number, number][];
  /** v0.10.1947 — yıldız adları (yalnız isimli kipte); `stars` ile aynı sıra. */
  star_names?: string[] }
export interface LoginSummaryComponents { state: 'ok' | 'degraded' | string; checked_at: number; clickhouse_uncompressed_bytes?: number;
  /** v0.10.2165 — saklama süresindeki toplam span (Sistem sayfasındaki "all time" span sayısıyla aynı kaynak); okunamadıysa alan yok. */
  spans_stored?: number;
  /** 2026-12-31 — node + sunucu sayısı (pod değil); okunamadıysa alan yok. */
  hosts_monitored?: number }
export interface LoginSummary {
  enabled: boolean; ready: boolean;
  generated_at?: number; // unix ms
  spans_today?: number; traces_today?: number; services_monitored?: number;
  endpoints_monitored?: number; // v0.10.1915 — son 1 saatte istek alan endpoint sayısı
  http_24h?: LoginSummaryHttp;
  activity_24h?: LoginSummaryActivity;
  topology?: LoginSummaryTopology;
  components?: LoginSummaryComponents;
}

// v0.10.2039 — servis sağlık kontrolü (Go: mcptools.HealthcheckResult /
// HealthcheckRow; GET /api/services/{name}/healthcheck). Hüküm kurallardan;
// 'unknown' = Ölçülemedi (asla İyi sayılmaz).
export type HealthcheckState = 'ok' | 'warn' | 'crit' | 'unknown';

export interface HealthcheckRow {
  check: string;
  title: string;
  subject?: string;   // cluster / datasource
  state: HealthcheckState;
  seen: string;
  link?: string;
  linkLabel?: string;
  evidence?: string;  // PromQL / SQL — kapalı ayrıntıda
  short?: string;
}

export interface HealthcheckResult {
  service: string;
  env?: string;
  window: string;
  verdict: HealthcheckState;
  sentence: string;
  rows: HealthcheckRow[];
  counts: { ok: number; warn: number; crit: number; unknown: number };
  measuredAt: number; // unix ms
  partial: boolean;
  durationMs: number;
  notApplicable?: string[]; // v0.10.2046 — bu serviste verisi olmayan kontroller (satır değil, dipnot)
}

/** v0.10.2195 — GET /api/pods/trace-scope (entity.Resolver yolu). */
// v0.10.2232 (S2) — workload: pod'un iş yükü (wl:<cid>/<ns>/<Kind>/<ad>; canlı dizin / KSM sahibi).
export interface PodTraceScope { mode: 'pod' | 'service' | 'none'; clusterValue?: string; service?: string; workload?: string }
// v0.10.2233 (Entity S3) — POST /api/entity/paths: span k8s alanları → entity yolu.
export interface EntityPathHint { cluster?: string; namespace?: string; pod?: string; node?: string; service?: string }
export type EntityPathReason = 'ok' | 'no-k8s' | 'no-cluster' | 'unmapped-cluster' | 'no-namespace';
export interface EntityPath {
  reason: EntityPathReason; clusterValue?: string; clusterId?: string; clusterName?: string;
  cluster?: string; namespace?: string; node?: string; pod?: string; workload?: string; service?: string;
}
export interface EntityPathsResponse { paths: EntityPath[] }
// v0.10.2232 (Entity S2) — /api/services/{name}/workloads.
export interface ServiceWorkload { id: string; clusterId: string; cluster?: string; namespace: string; kind: string; name: string }
export interface ServiceWorkloads { workloads: ServiceWorkload[]; source: 'serves' | 'pods' | 'none' }

// v0.10.2392 — etki kuralı geri oynatma (Go: ml.ImpactReplayResult,
// internal/ml/impact_replay.go; uç GET /api/ml/impact-replay, yalnız admin).
export type ImpactReplayDetector = 'failure_rate' | 'response_time' | 'consumer_lag';
export interface ImpactReplayEpisode {
  service: string;
  subject?: string;     // lag: topic part'ı
  measure: string;      // failure_rate | response_median | response_slow | consumer_lag
  start: number;        // unix sn
  end: number;          // unix sn
  durationSec: number;
  peak: number;
  normal: number;
  threshold: number;
  priority: string;
  priorityReason: string;
  open: boolean;
}
export interface ImpactReplaySkip { service: string; subject?: string; reason: string }
export interface ImpactReplayTotals { problems: number; p1: number; p2: number; p3: number; services: number; medianSec: number }
export interface ImpactReplayResult {
  detector: ImpactReplayDetector;
  days: number;
  from: number;
  to: number;
  bucketSec: number;
  candidates: number;
  totals: ImpactReplayTotals;
  episodes: ImpactReplayEpisode[];
  skipped: ImpactReplaySkip[];
  skippedTotal: number;
  truncated: boolean;
  episodesTruncated: boolean;
  partial: boolean;
  notes: string[];
}

// ── İş kodları sözlüğü (v0.10.2514) — Go internal/bizcodes + api/business_codes.go ──
/** Kodun türü (Go bizcodes.Kind). */
export type BusinessCodeKind = 'channel' | 'function';
/** Sözlük kaydı (Go bizcodes.Entry). */
export interface BusinessCodeEntry { kind: BusinessCodeKind; code: string; name: string; note?: string }
/** Toplu çözüm satırı (Go bizcodes.Resolved): code istenen yazım, stored kayıtlı yazım. */
export interface BusinessCodeResolved { kind: BusinessCodeKind; code: string; found: boolean; name?: string; stored?: string }
/** GET /api/settings/business-codes (Go bizListResponse). */
export interface BusinessCodeList {
  items: BusinessCodeEntry[]; total: number; offset: number; limit: number;
  count: number; channels: number; functions: number; cap: number; bytes: number; byteCap: number; updatedAt?: number;
}
/** Toplu içe aktarma satırı (Go bizcodes.ParsedLine). */
export interface BusinessCodeParsedLine { line: number; kind?: BusinessCodeKind; code?: string; name?: string; note?: string; error?: string }
/** POST /api/settings/business-codes/import (Go bizImportResponse). */
export interface BusinessCodeImportResult {
  applied: boolean; mode: 'merge' | 'replace'; lines: number; valid: number; invalid: number;
  counts: { added: number; updated: number; unchanged: number; removed: number; total: number };
  preview: BusinessCodeParsedLine[]; truncated?: boolean; error?: string;
}
/** Go bizImportInput. */
export interface BusinessCodeImportInput { text: string; mode?: 'merge' | 'replace'; confirmReplace?: boolean; skipInvalid?: boolean; dryRun?: boolean }

// LoopHealthReport — v0.10.2532 (chat-improvement dilim 1): GET
// /api/ai/loop-health. Go aynası: api/ai_loop_health.go LoopHealthReport +
// gömülü cosrelearn.LoopHealth (loop_health.go). Anahtarlar kapalı kümeler.
export interface LoopHealthCount { key: string; count: number }
export interface LoopHealthSize { turns: number; avg: number; max: number }
export interface LoopHealthDay { day: string; turns: number; cap: number; truncated: number; empty: number }
export interface LoopHealthVerifyKind { kind: string; checked: number; verified: number; derived: number; mismatch: number }
export interface LoopHealthVerify {
  turns: number; ran: number; read: number; mismatchTurns: number; truncated: number;
  checked: number; verified: number; derived: number; mismatch: number;
  kinds: LoopHealthVerifyKind[]; tiers: LoopHealthCount[]; enforce: LoopHealthCount[];
  /** v0.10.2533 — cevaptaki uygulama içi link denetimi toplamları. */
  links?: { turns: number; checked: number; replaced: number; dropped: number; bare: number };
  /** v0.10.2535 — olumsuz iddia denetimi: turns = "yok" iddiası taşıyan tur, flagged = dayanaksız. */
  negClaim?: { turns: number; flagged: number };
}
/** v0.10.2533 — kapsam kararı (scope_check): eval = kararın koştuğu çağrı, out = kapsam dışı. */
export interface LoopHealthScopeDay { day: string; eval: number; out: number }
export interface LoopHealthScope { turns: number; eval: number; out: number; daily: LoopHealthScopeDay[] }
export interface LoopHealthReport {
  days: number;
  truncated: boolean;
  turns: number;
  clipped: number;
  lengthTurns: number;
  noCallTurns: number;
  rounds: LoopHealthCount[];
  calls: LoopHealthCount[];
  cats: Record<string, LoopHealthCount[]>;
  sums: Record<string, number>;
  sizes: Record<string, LoopHealthSize>;
  daily: LoopHealthDay[];
  /** null: verify kolonu yok ya da okunamadı. */
  verify: LoopHealthVerify | null;
  /** null: scope_check okunamadı. */
  scope: LoopHealthScope | null;
  /** v0.10.2553 — sohbetin araç argümanı doğrulama kipi (off | warn | enforce). */
  argMode?: string;
  generatedAt: number;
}

// ── OpAMP ajanları (dilim 1d) — Go: internal/api/opamp_routes.go ──────────
/** S5 ajan durumu (opamp.HealthState). */
export type OpampHealth = 'offline' | 'config_error' | 'unhealthy' | 'no_data' | 'applying' | 'healthy' | 'unknown';
export type OpampAgentKind = 'collector' | 'windows-agent' | 'collector-gateway';

/** GET /api/opamp/agents sorgusu; boş değerler qs() ile düşer. */
export interface OpampAgentQuery {
  env?: string;
  kind?: OpampAgentKind | '';
  health?: OpampHealth | '';
  connected?: '1' | '0' | '';
  q?: string;
  forgotten?: '1' | '';
  /** Kurulum paketinin kimliği (pkg_…, sır değil): yalnız o paketle eklenen sunucular. */
  token?: string;
  offset: number;
  limit: number;
}

/** opamp.DeliveryState aynası: merkezi Collector ajanın verisini alıyor mu; yok = bilinmiyor. */
export type OpampDelivery = 'waiting' | 'ok' | 'failing';

/** opampAgentItem aynası. Zamanlar unix ms. */
export interface OpampAgent {
  uid: string;
  host: string;
  kind: string;
  env: string;
  fleet?: string;
  serviceName: string;
  version: string;
  health: OpampHealth;
  delivery?: OpampDelivery;
  connected: boolean;
  forgotten?: boolean;
  issueCount: number;
  configStatus?: string;
  effectiveHash?: string;
  k8sCluster?: string;
  k8sNamespace?: string;
  k8sPod?: string;
  pod?: string;
  transport?: string;
  firstSeen: number;
  lastSeen: number;
}

export interface OpampAgentList {
  items: OpampAgent[];
  total: number;
  counts: Partial<Record<OpampHealth, number>>;
  capped?: boolean;
  ready: boolean;
  /** Bu API sürecinde :4320 dinleyicisi: on / off (all modu, opt-in yok) / unknown (ayrık rol). */
  listener?: 'on' | 'off' | 'unknown';
}

export interface OpampIssue { code: string; key: string; blocking: boolean }
export interface OpampAgentEvent { time: number; kind: string; pod?: string; detail?: Record<string, unknown> }

/** buildOpampAgentDetail aynası; found=false → kayıt yok. */
export interface OpampAgentDetail {
  found: boolean;
  ready: boolean;
  agent?: OpampAgent;
  identifying?: Record<string, string> | null;
  nonIdentifying?: Record<string, string> | null;
  issues?: OpampIssue[];
  lastError?: string;
  /** Yalnız delivery = failing: Collector'ın ham hatası ve ilk başarısızlık (unix ms). */
  deliveryError?: string;
  deliverySince?: number;
  healthDetail?: unknown;
  hostId?: string;
  tokenId?: string;
  capabilities?: number;
  desiredHash?: string;
  appliedHash?: string;
  events?: OpampAgentEvent[];
  config?: OpampAgentConfig | null;
}

// ── Sunucu ekle (kurulum paketi) — Go: internal/api/opamp_packages.go ─────
/** opampInstallView aynası; sertifikanın içeriği dönmez, yalnız adı ve bitişi. */
export interface OpampInstallSettings {
  collectorEndpoint: string;
  allowedDomains: string[];
  coremetryEndpoint: string;
  proxy: string;
  noProxy: string;
  certificates: { subject: string; notAfter: number }[];
  /** Adresler girilmiş: paket hazırlanabilir. */
  ready: boolean;
}
/** PUT gövdesi; caPem yok = kayıtlı sertifika kalır, '' = kaldır. */
export type OpampInstallInput = Pick<OpampInstallSettings,
  'collectorEndpoint' | 'allowedDomains' | 'coremetryEndpoint' | 'proxy' | 'noProxy'> & { caPem?: string };
/** opampPackageView aynası. Zamanlar unix ms. */
export interface OpampPackage {
  id: string;
  env: string;
  fleet?: string;
  createdBy: string;
  createdAt: number;
  expiresAt: number;
  revoked: boolean;
  servers: number;
}
export interface OpampInstall {
  settings: OpampInstallSettings;
  packages: OpampPackage[];
  /** OpAMP tabloları hazır mı. */
  ready: boolean;
  /** Ajan dosyası bu Coremetry imajında var mı. */
  agentIncluded: boolean;
  listener?: OpampAgentList['listener'];
}

// ── OpAMP remote config (dilim 2a) — Go: internal/api/opamp_config*.go ────
/** opamp.ConfigState aynası. */
export type OpampConfigState = 'none' | 'pending' | 'applying' | 'stalled' | 'applied' | 'rolled_back';
export type OpampLayerScope = 'base' | 'env' | 'fleet' | 'host';
export type OpampOnOff = 'on' | 'off';

/** Ajan çekmecesinin konfig bölümü (opampAgentConfigView). */
export interface OpampAgentConfig {
  managed: boolean;
  state: OpampConfigState;
  wantHash?: string;
  agentSwitch?: OpampOnOff;
  layers: { id: string; name: string; scope: OpampLayerScope; fileKey: string; revision: number }[];
  hostPending: boolean;
  error?: string;
}

/** Niyet belgesi (opamp.Intent). Alan yok = yerel değer; boş liste = açıkça boş. */
export interface OpampIntent {
  agent?: OpampOnOff;
  instrumentation?: 'auto' | 'off';
  collectionInterval?: string;
  receivers?: { hostmetrics?: OpampOnOff; windowsperfcounters?: OpampOnOff; iis?: OpampOnOff; windowseventlog?: string[] };
  exclude?: string[];
  serviceNames?: Record<string, string>;
}

export interface OpampImpact { affected: number; connected: number; byEnv: Record<string, number>; hosts: string[]; needsApproval: boolean }

export interface OpampPendingChange {
  action: 'publish' | 'rollback' | 'remove'; sourceRev?: number; author: string; comment?: string; at: number; mine: boolean; body?: string;
}

export interface OpampLayer {
  id: string; name: string; scope: OpampLayerScope; env?: string; fleet?: string; uid?: string; fileKey: string;
  revision: number; active: boolean; updatedBy?: string; updatedAt: number; impact: OpampImpact; pending?: OpampPendingChange;
}

export interface OpampRevision {
  revision: number; action: 'publish' | 'rollback' | 'remove'; sourceRev?: number; author: string; approvedBy?: string;
  comment?: string; createdAt: number; current: boolean; body: string;
  neverLive?: boolean; // yazım yarıda kaldı, hiç yayına girmedi
}

export interface OpampLayerDetail { layer: OpampLayer; revisions: OpampRevision[]; intent: OpampIntent | null }
export interface OpampLayerReview extends OpampLayerDetail { token: string; expiresAt: number }

export interface OpampConfigForm {
  scope: OpampLayerScope; name: string; env: string; fleet: string; uid?: string; intent: OpampIntent; comment: string;
  expectedRevision?: number; remove?: boolean;
}
export interface OpampConfigResult { layerId: string; status: 'published' | 'pending' | 'rejected'; revision: number; affected: number; notified: boolean }

/** opampTokenView aynası — sır ya da hash yok. */
export interface OpampToken {
  id: string;
  name: string;
  prefix: string;
  scopeEnv: string;
  scopeFleet?: string;
  createdBy: string;
  createdAt: number;
  expiresAt?: number;
  revoked: boolean;
}

// ── Kapsama haritası dilim 1 (docs/specs/coverage-map-spec.md) ────────────
// Go: internal/entity/coverage.go (WorkloadCoverage, CoverageGroup,
// CoverageSource) + internal/api/coverage.go yanıt zarfları.
export type CoverageStatus = 'none' | 'partial' | 'full' | 'unknown';
export type CoverageSignal = 'yes' | 'no' | 'stale' | 'unknown';
export type CoverageGroupBy = 'cluster' | 'namespace' | 'team';

export interface CoverageWorkload {
  id: string;
  clusterId: string;
  cluster: string;
  namespace: string;
  kind: string;
  name: string;
  pods: number;
  signals: { trace: CoverageSignal; metric: CoverageSignal; log: CoverageSignal };
  services: string[];
  team?: string;
  lastTraceAt?: number; // unix ms
  status: CoverageStatus;
  system?: boolean;
  derived?: boolean;
}

export interface CoverageGroup {
  key: string;
  clusterId?: string;
  namespace?: string;
  team?: string;
  total: number;
  none: number;
  partial: number;
  full: number;
  unknown: number;
}

export interface CoverageSource {
  clusterId: string;
  cluster: string;
  spanCluster?: string; // span'lerin taşıması gereken k8s.cluster.name değeri
  state: 'ok' | 'no-data' | 'no-ksm' | 'span-only';
  gen?: number;
  ksm?: { pi: number; po: number; rs: number; jo: number };
  workloads: number;
  derived: number;
  derivedRatio: number;
}

export interface CoverageSummary {
  groups: CoverageGroup[];
  totals: CoverageGroup;
  sources: CoverageSource[];
  groupBy: CoverageGroupBy;
  window: { traceSeconds: number; serveFreshSeconds: number };
}

export interface CoverageSummaryQuery {
  cluster?: string;
  namespace?: string;
  groupBy?: CoverageGroupBy;
  includeSystem?: '1';
}

export interface CoverageWorkloadQuery {
  cluster?: string;
  namespace?: string;
  team?: string;
  status?: CoverageStatus | '';
  q?: string;
  includeSystem?: '1';
  offset: number;
  limit: number;
}

export interface CoverageWorkloadPage {
  items: CoverageWorkload[];
  total: number;
  offset: number;
  limit: number;
}

// Problem motoru v2 gölge raporu (internal/chstore/problem_engine_setting.go).
export interface ProblemEngineRow {
  id: string; status: 'analysis' | 'open'; priority?: string; title?: string; startedAt: number;
  root?: string; confidence?: string; reason?: string; affectedN: number; affected?: string[];
  oldN: number; wouldSend?: boolean; verdict: 'both' | 'new_only';
}
export interface ProblemEngineOldRow {
  id: string; ruleId: string; service?: string; severity?: string; startedAt: number;
  verdict: 'old_only' | 'unmeasured';
}
export interface ProblemEngineSetting {
  mode: 'off' | 'shadow' | 'on';
  detect?: 'legacy' | 'own'; // yok = own
  notify?: boolean; // yok = kapalı; yalnız kip on iken anlamlı
}
/** Motorun kendi ölçümünün kapsaması; yalnız detect own iken gelir. */
export interface ProblemEngineCoverage {
  services: number; measured: number; learning: number; queries: number; pending: number;
  routes: number; routesMeasured: number; routesLearning: number; routesDropped: number;
  routesNarrow: number; routesUnasked: number; routeScanAgeSec: number;
  unmeasured?: string[]; skipped?: string[]; errors?: string[];
}
/** Bugünkü motorun P1 dediği, yeni motorun açmadığı kayıt. */
export interface ProblemEngineMissed {
  id: string; ruleId: string; service?: string; reason?: string; startedAt: number; p1At: number; closed?: boolean;
  why?: string; // yeni motor neden açmadı; yoksa bilinmiyor
  pending?: boolean; // yeni motora hâlâ süre var, kaçırılmış sayılmaz
}
/** Geçiş kararının verisi; yalnız motor kendisi ölçerken gelir. */
export interface ProblemEngineTransition {
  ownSince: number; lastAt: number;
  missed: ProblemEngineMissed[]; missedDropped?: number;
  days: {
    day: string; old: number; oldP1: number; new: number; minutes: number; would?: number; wouldP1?: number;
    newBy?: Record<string, number>; oldBy?: Record<string, number>; // yeni: kök olayın "tür:ölçü" adı; eski: kural ailesi
  }[];
  clusters?: { services: number; extra: number; series: number };
}
export interface ProblemEngineReport {
  live?: { since: number; notifySince?: number; rows: number; rowFailures: number; waiting: number; dropped: number }; // yalnız kip on
  detect?: string; coverage?: ProblemEngineCoverage; transition?: ProblemEngineTransition;
  at: number; mode: string; oldOpen: number; newOpen: number; newAnalysis: number; both: number;
  oldOnly: number; newOnly: number; oldUnmeasured: number; wouldSend: number;
  rows: ProblemEngineRow[]; oldRows: ProblemEngineOldRow[]; rowsDropped: number; oldRowsDropped: number;
  read: { durationMs: number; mlTruncated: boolean; resolvedTruncated: boolean; topologyTruncated: boolean; failedTicks: number };
}
