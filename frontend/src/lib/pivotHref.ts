import { windowRangeParam, encodeFilterGroup, encodeFilters } from '@/lib/urlState';
import type { TimeRange, FilterExpr, FilterGroup } from '@/lib/types';
import { STMT_HASH_FILTER_KEY } from '@/lib/filterQuery';

// pivotHref — cross-signal deep links that CANNOT drop the time window.
//
// Every pivot into /traces is an answer to "show me the spans behind what
// I'm looking at". /traces resolves its own window from the URL and falls
// back to the operator's sticky range (useUrlRange), so a pivot that omits
// the range silently re-asks the question over a different window. The
// failure is invisible in the worst way: the destination renders an empty
// list, which reads as "there are no such traces" rather than "you're
// looking at the wrong hour".
//
// That bug shipped four separate times (Explore pivot v0.9.208, anomaly
// drawer / slow-queries / backtrace v0.9.213), so the window is a REQUIRED
// argument here rather than an option a caller can forget.
export type TracesPivot = {
  /** Absolute window. Either a TimeRange or explicit unix-ns bounds. */
  window: TimeRange | { fromNs: number; toNs: number };
  service?: string;
  /** Multi-service co-occurrence (caller,callee) — /traces `services=`. */
  services?: string[];
  /** Free-text search (endpoint path, operation name…). */
  search?: string;
  /**
   * v0.10.160 — k8s/openshift cluster adı (/traces `?cluster=`, v0.9.943/B3).
   * Pod sayfası pivotları için eklendi; ExceptionPodsPanel/ServiceEntityPods
   * elle kurduğu URL'de aynı anahtarı yazıyordu.
   */
  cluster?: string;
  /**
   * v0.10.2530 — Topbar ortam kapsamı (/traces `?env=`, useUrlEnv). Varlık
   * başlığının servis / pod "Traces" düğmeleri bunu taşımıyordu; endpoint
   * düğmesi (pages/endpoints/links tracesLink) taşıyordu. Boş = yazılmaz.
   */
  env?: string;
  /** Pre-encoded FilterExpr[] JSON, as produced by encodeFilters(). */
  filters?: string;
  /**
   * Pre-encoded FilterGroup JSON (encodeFilterGroup) for pivots that need
   * OR / nesting — e.g. "this attribute under any of its three historical
   * names". /traces treats `filters` and `filterGroup` as mutually
   * exclusive, so setting this suppresses `filters` rather than emitting
   * both and letting the page pick.
   */
  filterGroup?: string;
  /**
   * Gecikme bandı, ms. /traces ikisini de okur (pages/Traces.tsx:238-239).
   * v0.9.1356 — heatmap kutu-seçimi pivotları için eklendi; onlar olmadan
   * aileye taşınamıyorlardı.
   *
   * ⚠ `!== undefined` ile yazılıyor, doğruluk (truthiness) ile DEĞİL:
   * `minMs: 0` GEÇERLİ ve anlamlı bir alt sınır (heatmap kutusu negatif
   * bandı 0'a kelepçeliyor). Doğruluk kontrolü onu sessizce düşürür ve
   * operatörün seçtiği bandı ALT UÇTAN genişletirdi.
   */
  minMs?: number;
  maxMs?: number;
  hasError?: boolean;
  /**
   * /traces defaults rootOnly to TRUE, but most error spans and most
   * caller→callee hops are mid-trace children — a pivot that leaves the
   * default on lists nothing (v0.8.585). Defaults to false here so the
   * safe choice is the one you get by not thinking about it.
   */
  rootOnly?: boolean;
  // v0.9.256 — was 'list' | 'aggregated'. /traces reads
  // 'list' | 'aggregate' | 'shapes' | 'relations'; 'aggregated' is not a
  // value it knows, so every caller asking for it silently landed on the
  // list view. Union corrected so the mistake is a type error.
  view?: 'list' | 'aggregate' | 'shapes' | 'relations';
  /**
   * v0.10.313 (chart-layer Dilim 2.4) — liste sıralaması. /traces `?sort=`
   * okur (Traces.tsx SortColumn); 'duration' = "bu kovanın en yavaşları"
   * pivotu için, tek exemplar yerine LİSTE. Yazılmazsa /traces varsayılanı.
   */
  sort?: 'time' | 'duration';
};

/**
 * Encode a window as the `range=` value /traces understands.
 *
 * v0.9.1355 — bu, `windowRangeParam`ın (urlState.ts:28) ELLE YAZILMIŞ
 * kopyasıydı: floor/ceil kuralını doğru taşıyordu ama kabul kuralını HİÇ
 * taşımıyordu. Yani /traces ailesinin tamamı — tracesPivotHref ve ondan
 * türeyen operation/messaging/db/statement üreticileri — deponun tek
 * pencere→`range=` üreticisinin DIŞINDAYDI. Kopyanın iki somut açığı:
 *   • sınırsız `{preset:'custom'}` → çıplak `range=custom` → sayfada
 *     sessizce 24 saat (utils.ts:17-25),
 *   • epoch-altı / ters pencere → decodeRange'in reddedeceği bir token.
 * İkisi de "adres çubuğu kendinden emin, sayfa başka pencere" sınıfı.
 *
 * Kural artık tek dosyada. '' = pencere REDDEDİLDİ; çağıran paramı hiç
 * yazmaz (serviceHref.ts:67 / logsUrl.ts:91 ile aynı sözleşme).
 */
function rangeParam(w: TracesPivot['window']): string {
  return windowRangeParam(w);
}

export function tracesPivotHref(p: TracesPivot): string {
  const q = new URLSearchParams();
  if (p.services?.length) q.set('services', p.services.join(','));
  else if (p.service) q.set('service', p.service);
  if (p.search) q.set('search', p.search);
  if (p.cluster) q.set('cluster', p.cluster);
  if (p.env) q.set('env', p.env);
  // Mutually exclusive by /traces' contract — never emit both.
  if (p.filterGroup) q.set('filterGroup', p.filterGroup);
  else if (p.filters) q.set('filters', p.filters);
  if (p.minMs !== undefined) q.set('minMs', String(p.minMs));
  if (p.maxMs !== undefined) q.set('maxMs', String(p.maxMs));
  if (p.hasError) q.set('hasError', 'true');
  q.set('rootOnly', p.rootOnly ? 'true' : 'false');
  if (p.view) q.set('view', p.view);
  if (p.sort) q.set('sort', p.sort);
  // '' = pencere reddedildi. `range=` boş yazmak, çıplak `custom` yazmakla
  // aynı yalanın başka bir hecesi olurdu: paramı ATLIYORUZ.
  const range = rangeParam(p.window);
  if (range) q.set('range', range);
  return `/traces?${q.toString()}`;
}


// allEnvsHref — /traces adresine "bütün ortamlar" yazar. `env` yazılmayan adres
// operatörün hatırlanan ortam seçimiyle açılır (useUrlEnv); ortam taşımayan bir
// özneden çıkan bağlantıda bu, listeyi sessizce daraltırdı. Açık boş değer seçimi yener.
export function allEnvsHref(href: string): string {
  return /[?&]env=/.test(href) ? href : `${href}&env=`;
}

// operationTracesHref — v0.9.855 (UX denetimi K4). Pivot into /traces scoped
// to ONE operation (span name).
//
// Two bugs this replaces, both "the destination silently answers a DIFFERENT
// question than the one asked":
//
//  1. DEAD PARAM (K4). ⌘K's endpoint results linked to
//     `/traces?operation=<name>`. /traces has no `operation` reader, and its
//     State→URL effect rebuilds the whole query string from a whitelist — so
//     the param was not merely ignored, it was DELETED on the first state
//     write. The operator typed an endpoint name and got an unfiltered trace
//     list with a clean URL: "search is broken".
//  2. SUBSTRING SEARCH (v0.8.488, operator-reported). `search=` matches ANY
//     span in a trace, so an operation pivot dragged in unrelated traces that
//     merely touched a similarly-named span.
//
// The correct scope is an EXACT span-name filter, which is what the fixed
// sibling (OperationsTable) already emits. `rootOnly:false` because an
// operation is not necessarily the trace root — the /traces default would
// list nothing (v0.8.585 class).
// v0.9.1372 — minMs/maxMs eklendi. Latency-heatmap'in bant seçimi bu
// kapsamı SÜRE ARALIĞIYLA daraltıyor ve o site kendi linkini elle
// kuruyordu (`search: operation`), yani düzeltilmiş kardeşin yanında
// hatalı bir ikiz olarak yaşıyordu. Parametreyi buraya almak ikizi
// siliyor: "operasyon kapsamı" tek yerde tanımlı.
export function operationTracesHref(p: {
  window: TracesPivot['window'];
  operation: string;
  service?: string;
  hasError?: boolean;
  minMs?: number;
  maxMs?: number;
}): string {
  const filters: FilterExpr[] = [{ k: 'name', op: '=', v: [p.operation] }];
  return tracesPivotHref({
    window: p.window,
    service: p.service,
    hasError: p.hasError,
    minMs: p.minMs,
    maxMs: p.maxMs,
    filters: encodeFilters(filters),
    view: 'list',
    rootOnly: false,
  });
}

// functionCodeTracesHref — v0.10.1002: bir iş fonksiyonunun trace'leri.
//
// Oracle operasyon adı trace'lerde yok; köprü fonksiyon kodu (span attribute
// FUNCTION_CODE). `attrKey` sunucudan gelir (GET /api/oracle/operations →
// spanAttrKey): kullanıcı süzgeci harf DUYARLI ve prod hangi yazımı
// yazıyorsa o olmalı — burada sabit bir yazım, v0.9.626 sınıfı sessiz boş
// listeydi. Tek kodda `=`, çok kodda `IN`. `rootOnly:false`: kodu taşıyan
// span kök olmak zorunda değil (v0.8.585 sınıfı).
export function functionCodeTracesHref(p: {
  window: TracesPivot['window'];
  attrKey: string;
  codes: string[];
  hasError?: boolean;
}): string {
  const filters: FilterExpr[] = [p.codes.length === 1
    ? { k: p.attrKey, op: '=', v: [p.codes[0]] }
    : { k: p.attrKey, op: 'IN', v: p.codes }];
  return tracesPivotHref({
    window: p.window,
    hasError: p.hasError,
    filters: encodeFilters(filters),
    view: 'list',
    rootOnly: false,
  });
}

// messagingTracesHref — pivot from a queue/topic row into /traces.
//
// v0.9.256, operator-reported: "messaging kısmında tracelere erişemiyorum."
// The old link was DEAD for two independent reasons, both verified against
// live ClickHouse:
//
//  1. WRONG ATTRIBUTE. The messaging MV derives `destination` through a
//     three-step coalesce (messaging.destination.name → messaging.destination
//     → peer_service). The link filtered on `.name` alone. In the last hour
//     of live data that attribute had ZERO rows while the older
//     `messaging.destination` had 1280 — all 17 topics reported
//     has_name_attr = 0. So the link could only ever return nothing.
//  2. NO WINDOW. It dropped `range=`, so the destination fell back to its
//     own 30m default — the exact class pivotHref exists to prevent.
//
// Hence the OR group: match the destination under ANY of the names the MV
// itself accepts. Filtering on one name while the MV coalesces three is how
// a link ends up pointing at rows that cannot exist.
//
// 2026-12-19 (Messaging tur 2, M7) — CLUSTER. Topic kimliği üçlü (system,
// cluster, destination) ama pivot cluster'ı düşürüyordu: çok-cluster kurulumda
// aynı adlı topic'in BÜTÜN cluster'larının span'leri listeleniyordu. Rollup
// cluster'ı da bir coalesce zinciriyle türetiyor (chstore msgClusterExpr):
//   server.address → messaging.kafka.bootstrap.servers → messaging.kafka.cluster.name
// Tek anahtarlı bir filtre (ya da üç adın düz OR'u) BAŞKA bir küme gösterir:
// server.address'i başka bir değer olan span, bootstrap.servers = X taşısa bile
// rollup'ta X DEĞİLDİR. /traces filtresi tek seviye OR grubu kaldırıyor
// (FilterGroup derinlik tavanı), o yüzden zincir CNF'ye açılıyor — kökteki AND
// altında üç OR grubu, X dolu ve "(default)" değilken birebir eşdeğer:
//   (sa = X ∨ sa boş) ∧ (sa = X ∨ bs = X ∨ bs boş) ∧ (sa = X ∨ bs = X ∨ cn = X)
// "boş" = coalesce'un nullIf(…, '')'i: anahtar YOK ya da değeri ''. İkisi ayrı
// yaprak, çünkü `= ''` bloom yolunda (attr_kvh) anahtarı olmayan span'i bulmaz
// ve NOT EXISTS boş değerli anahtarı bulmaz; ikisinin OR'u tam olarak "boş".
// "(default)" (rollup'un "cluster yok" kovası) için filtre BASILMAZ: o kova
// "üç anahtar da boş" demek ve bugünkü davranış (cluster daraltması yok) korunur.
/** Rollup'un "cluster türetilemedi" kovası (chstore msgClusterExpr son kademesi). */
export const MSG_DEFAULT_CLUSTER = '(default)';

export function msgClusterFilterGroups(cluster: string | undefined): FilterGroup[] {
  if (!cluster || cluster === MSG_DEFAULT_CLUSTER) return [];
  const eq = (k: string) => ({ k, op: '=' as const, v: [cluster] });
  const empty = (k: string) => [
    { k, op: 'NOT EXISTS' as const, v: [] as string[] },
    { k, op: '=' as const, v: [''] },
  ];
  const SA = 'server.address';
  const BS = 'messaging.kafka.bootstrap.servers';
  const CN = 'messaging.kafka.cluster.name';
  return [
    { join: 'OR', filters: [eq(SA), ...empty(SA)] },
    { join: 'OR', filters: [eq(SA), eq(BS), ...empty(BS)] },
    { join: 'OR', filters: [eq(SA), eq(BS), eq(CN)] },
  ];
}

export function messagingTracesHref(p: {
  window: TracesPivot['window'];
  system: string;
  destination: string;
  /**
   * 2026-12-19 (M7) — topic'in cluster'ı. Gerçek bir değerse /traces o
   * cluster'a daralır (msgClusterFilterGroups); boş / "(default)" → daraltma yok.
   */
  cluster?: string;
  /** 'producer' | 'consumer' — omit for both sides of the topic. */
  role?: 'producer' | 'consumer';
  service?: string;
  /** Span name, for the drawer's per-operation rows. */
  operation?: string;
  hasError?: boolean;
}): string {
  const destFilters = [
    { k: 'messaging.destination.name', op: '=', v: [p.destination] },
    { k: 'messaging.destination', op: '=', v: [p.destination] },
    { k: 'peer.service', op: '=', v: [p.destination] },
  ];
  const root = {
    join: 'AND',
    filters: [
      { k: 'messaging.system', op: '=', v: [p.system] },
      ...(p.role ? [{ k: 'kind', op: '=', v: [p.role] }] : []),
      ...(p.operation ? [{ k: 'name', op: '=', v: [p.operation] }] : []),
    ],
    // Only worth an OR group when the destination is real. 'unknown' is the
    // MV's own fallback for a row it could not name, and pinning it would
    // filter on a literal string no span carries.
    groups: [
      ...(p.destination && p.destination !== 'unknown'
        ? [{ join: 'OR', filters: destFilters }]
        : []),
      ...msgClusterFilterGroups(p.cluster),
    ],
  };
  // encodeFilterGroup returns '' for a FLAT-AND group by design (urlState:
  // back-compat — a group with no nested OR is carried by the legacy
  // `filters=` param instead). That is exactly the shape this builds when
  // the destination is 'unknown', so encoding into filterGroup alone would
  // silently drop `messaging.system` too and send the operator to an
  // UNFILTERED trace list. Fall back to the flat param in that case; a
  // regression test pins both branches.
  const grouped = encodeFilterGroup(root as never);
  return tracesPivotHref({
    window: p.window,
    service: p.service,
    hasError: p.hasError,
    // A messaging span is a CHILD span — the default rootOnly would list
    // nothing.
    rootOnly: false,
    ...(grouped
      ? { filterGroup: grouped }
      : { filters: encodeFilters(root.filters as never) }),
  });
}

// dbTracesHref — v0.9.268. The /databases sibling of messagingTracesHref, and
// it exists for the same reason: the row's `instance` is not one attribute,
// it is whichever of SIX the MV managed to find first.
//
// db_summary_5m resolves instance as (internal/chstore/store.go:2494-2502):
//   peer_service → server.address → net.peer.name → db.host → db.name
//   → service_name → 'unknown'
//
// The old link filtered `peer.service` alone, so any row whose name came from
// a later rung landed on an empty trace list — which reads as "this database
// has no traces" rather than "the filter missed". Proven on live data: the
// clickhouse row carried 2201 spans in a 30-minute window and its link
// matched 0, because that instance is named from service_name (Coremetry's
// own self-telemetry calling ClickHouse), never from peer_service.
//
// service.name is a well-known filter key (filterexpr.go:30 → service_name),
// so all six rungs fit in one OR group.
export function dbTracesHref(p: {
  window: TracesPivot['window'];
  system: string;
  instance: string;
  /** MV's db_name dimension; 'default' is its own not-found sentinel. */
  dbName?: string;
  service?: string;
  hasError?: boolean;
  /** 2026-12-18 (Databases tur 2, madde 5) — span süresi alt sınırı (ms).
   *  Filtreli liste ham yoldan okunur ve süre yüklemi SPAN düzeyindedir
   *  (repo.go `duration >= ?`, db.system süzgeciyle aynı WHERE): "P99'dan
   *  yavaş DB çağrıları" o DB'nin yavaş span'ini taşıyan trace'lere iner. */
  minMs?: number;
  sort?: TracesPivot['sort'];
}): string {
  const root = dbFilterRoot(p);
  // Same flat-AND trap as messagingTracesHref: encodeFilterGroup returns ''
  // for a group with no nested OR, which is exactly what this builds when the
  // instance is 'unknown'. Encoding into filterGroup alone would drop
  // db.system too and open an UNFILTERED trace list.
  const grouped = encodeFilterGroup(root);
  return tracesPivotHref({
    window: p.window,
    service: p.service,
    hasError: p.hasError,
    minMs: p.minMs,
    sort: p.sort,
    // A DB span is a CLIENT child — the rootOnly default would list nothing.
    rootOnly: false,
    view: 'list',
    ...(grouped
      ? { filterGroup: grouped }
      : { filters: encodeFilters(root.filters) }),
  });
}

/** Veritabanı kimliğinin span süzgeci (AND + instance OR grubu); trace ve Explore bağlantıları ortak. */
export function dbFilterRoot(p: { system: string; instance: string; dbName?: string }): FilterGroup {
  const instanceFilters: FilterExpr[] = [
    { k: 'peer.service', op: '=', v: [p.instance] },
    { k: 'server.address', op: '=', v: [p.instance] },
    { k: 'net.peer.name', op: '=', v: [p.instance] },
    { k: 'db.host', op: '=', v: [p.instance] },
    { k: 'db.name', op: '=', v: [p.instance] },
    { k: 'service.name', op: '=', v: [p.instance] },
  ];
  return {
    join: 'AND',
    filters: [
      { k: 'db.system', op: '=', v: [p.system] },
      // 'default' is the MV's fallback for a span with no db.name — pinning
      // it would filter on a literal no span carries.
      ...(p.dbName && p.dbName !== 'default'
        ? [{ k: 'db.name', op: '=' as const, v: [p.dbName] }]
        : []),
    ],
    // 'unknown' is likewise the MV's own not-found label, not a real value.
    ...(p.instance && p.instance !== 'unknown'
      ? { groups: [{ join: 'OR', filters: instanceFilters }] }
      : {}),
  };
}


// statementTracesHref — v0.7.67'de doğdu, v0.9.1324'te bu aileye TAŞINDI
// (§3.1 K2). "Bu ifadeyi çalıştıran trace'leri göster."
//
// Neden taşındı: eski hâli features/dependencies/panels/shared.tsx'te elle
// query string kuruyordu ve `range=` HİÇ yazmıyordu — yani bu dosyanın var
// oluş sebebinin (yukarıdaki dört-kez-gemiye-giden bug) birebir tekrarıydı.
// Daha da anlamlısı: aynı bileşen bir satır aşağıda HostLink'e pencereyi
// veriyordu (shared.tsx, v0.9.968), yani pencere ELDEYDİ, sadece bu linke
// ulaşmıyordu. Pencereyi zorunlu argüman yapmak o sınıfı imza düzeyinde
// kapatır.
//
// LIKE-öneki BİLİNÇLİ (v0.5.200 emsali, SlowQueries.tsx): Oracle V$SQL
// metni normalize edilmiş gelir, span'deki db.statement ise sürücünün
// bastığı ham metindir — tam eşleşme boş döner. İlk 60 karakter, en uzun
// güvenilir ortak önek. rootOnly=false çünkü db.statement'ı TAŞIYAN span
// çocuk CLIENT span'idir; /traces'in rootOnly varsayılanı hiçbir şey
// listelemezdi (v0.8.585 sınıfı).
//
// service isteğe bağlı: DetailDrawer'ın top-ops satırı DB tarafının
// toplamıdır ve tek bir servise ait değildir; orada kapsam yalnız
// ifadedir.
export const STATEMENT_LIKE_PREFIX_LEN = 60;

export function statementTracesHref(p: {
  window: TracesPivot['window'];
  statement: string;
  service?: string;
  /** Motorun db.system değeri (motor panelleri): receiver adresi bir servis değildir, kapsamı motor verir. */
  system?: string;
}): string {
  const filters: FilterExpr[] = [{ k: 'db.statement', op: 'LIKE', v: [p.statement.slice(0, STATEMENT_LIKE_PREFIX_LEN)] }];
  if (p.system) filters.push({ k: 'db.system', op: '=', v: [p.system] });
  return tracesPivotHref({
    window: p.window,
    service: p.service,
    filters: encodeFilters(filters),
    view: 'list',
    rootOnly: false,
  });
}


// stmtIdentityTracesHref — v0.10.1093. Operator-reported (prod, statement
// detayı): "Bu sayfada traces alanı yok, ilgili statement'ın trace'lerine
// gidemiyorum." Exemplar linkleri TEK trace'e gider; bu, sınıfın TÜM
// trace'leri.
//
// statementTracesHref'in (LIKE öneki) kardeşi DEĞİL, halefi de değil: o
// yüzey (Dependencies, Oracle V$SQL) elinde yalnız METİN tutar. Statement
// detayı ise kalıcı kimliği tutar ve exemplar okuması onu kullanır
// (spans.db_stmt_hash = ? [AND db_system = ?], dbStmtExemplarWhere) — bu link
// AYNI yüklemi /traces'e taşır: `db_stmt_hash = <id>` (+ sistem varsa
// `db.system = …`). Metin süzgece girmez (normalize ≠ ham, yukarıdaki iki
// başlık). rootOnly:false — ifadeyi taşıyan span çocuk CLIENT span'i
// (v0.8.585 sınıfı). Servis daraltması YOK: kimlik zaten kesin.
export function stmtIdentityTracesHref(p: {
  window: TracesPivot['window'];
  /** spans.db_stmt_hash, ondalık metin (stmtParam.ts). */
  hash: string;
  /** Kimliğin db.system yarısı (`?stmt=<hash>|<system>`); boşsa yazılmaz. */
  system?: string;
  hasError?: boolean;
}): string {
  const filters: FilterExpr[] = [{ k: STMT_HASH_FILTER_KEY, op: '=', v: [p.hash] }];
  if (p.system) filters.push({ k: 'db.system', op: '=', v: [p.system] });
  return tracesPivotHref({
    window: p.window,
    hasError: p.hasError,
    filters: encodeFilters(filters),
    view: 'list',
    rootOnly: false,
  });
}

// repeatsExploreHref — v0.9.1277 (Dynatrace-parite #6). Pivot into
// Explore's "Repeats" result mode: "hangi trace'lerde bu çağrı N+ kez
// tekrarlıyor".
//
// TUZAK — İFADE METNİ FİLTREYE GİRMEZ. Çağıran taraf (DB statement
// drawer) elinde NORMALİZE edilmiş SQL tutar (`SELECT * FROM t WHERE
// id = ?`); span'lerdeki `db.statement` ise sürücünün bastığı HAM
// metindir (bind placeholder'ları, whitespace, hint'ler). Tam-eşleşme
// bir filtre KESİNLİKLE boş döner — ve boş bir sonuç "bu desen yok"
// diye okunur, "yanlış anahtarla sordun" diye değil (v0.9.256 ile aynı
// yanılma sınıfı). Bu yüzden ifade FİLTREYE değil GRUPLAMAYA
// (`groupBy=db.statement`) girer: backend ham metni kendi gruplar,
// kapsamı ise servis + db.system daraltır.
//
// Zaman penceresi ZORUNLU argüman — bu dosyanın var oluş sebebi.
export function repeatsExploreHref(p: {
  window: TracesPivot['window'];
  /** Kapsam servisleri. Boş = servis filtresi yok (tüm servisler). */
  services?: string[];
  /** db.system daraltması (postgresql / oracle / …). */
  dbSystem?: string;
  /** Explore `groupBy=`; varsayılan db.statement (N+1 sorgu avcısı). */
  groupBy?: string[];
  /** Explore `minRepeats=`; varsayılan 5 (Explore'un kendi varsayılanı). */
  minRepeats?: number;
}): string {
  const filters: FilterExpr[] = [];
  const svcs = (p.services ?? []).filter(Boolean);
  // `=` backend'de TEK değer ister (filterexpr.go); çok servis IN olur.
  if (svcs.length === 1) filters.push({ k: 'service.name', op: '=', v: [svcs[0]] });
  else if (svcs.length > 1) filters.push({ k: 'service.name', op: 'IN', v: svcs });
  if (p.dbSystem) filters.push({ k: 'db.system', op: '=', v: [p.dbSystem] });

  const q = new URLSearchParams();
  q.set('result', 'repeats');
  if (filters.length) q.set('filters', encodeFilters(filters));
  q.set('groupBy', (p.groupBy ?? ['db.statement']).join(','));
  q.set('minRepeats', String(p.minRepeats ?? 5));
  const range = rangeParam(p.window);
  if (range) q.set('range', range);
  return `/explore?${q.toString()}`;
}

// attrTracesHref — v0.10.1555 (operatör: "Custom attribute'lara göre filtreleme
// yapabilmeli kullanıcılar"). Span detayındaki bir attribute satırından
// /traces'e: `key = value` (ya da `!=`, hariç tut) süzgeci, resource
// attribute'unda `resource.` öneki (filterexpr: res_keys/res_values yolu).
// Pencere span anının 24 sa öncesi → 1 sa sonrası (aynı değerin geçmişi).
// rootOnly:false — custom attribute çoğunlukla çocuk span'de.
export const ATTR_PIVOT_BEFORE_NS = 24 * 3600 * 1e9;
export const ATTR_PIVOT_AFTER_NS = 3600 * 1e9;
export const ATTR_PIVOT_MAX_VALUE = 500;

export function attrTracesHref(p: {
  key: string;
  value: string;
  atNs: number;
  exclude?: boolean;
  resource?: boolean;
}): string | null {
  const key = p.key.trim();
  if (!key || !p.value || p.value.length > ATTR_PIVOT_MAX_VALUE || !(p.atNs > 0)) return null;
  const k = p.resource && !key.startsWith('resource.') ? `resource.${key}` : key;
  return tracesPivotHref({
    window: { fromNs: p.atNs - ATTR_PIVOT_BEFORE_NS, toNs: p.atNs + ATTR_PIVOT_AFTER_NS },
    filters: encodeFilters([{ k, op: p.exclude ? '!=' : '=', v: [p.value] }]),
    view: 'list',
    rootOnly: false,
  });
}


// externalTracesHref / externalExploreLinks — v0.10.2671 (External / giden
// çağrı audit'i Dilim 4; çekmecenin F11 "Explore'da aç" işlevi + detay
// sayfasının örnek / hatalı trace pivotları).
//
// HOST KİMLİĞİ ÜÇ ÖZNİTELİKTEN BİRİ: outbound MV'nin host kolonu
// `peer.service → server.address → net.peer.name` zincirinin ilk dolusu
// (Dilim 2, topoloji ext: düğüm adıyla aynı). Eski çekmece linki yalnız
// `peer.service = <host>` süzüyordu; server.address ile adlanan (çoğu SDK)
// hostta boş liste dönüyordu (audit F11 [V]). /traces süzgeç grubu OR
// taşıyabildiği için trace pivotu üçünü TEK OR grubunda sorar.
//
// ÇIKIŞ GEÇİDİ: host `<Svc>@<ip>:<port>` biçimindeyse (gatewayExtExpr) span
// bu adı hiçbir öznitelikte taşımaz; çağrı url.full'un `/<ip>_<port>/<Svc>`
// önekinden tanınır → `url.full LIKE` (alt dizgi; `_` LIKE'ta tek karakter
// joker, yani süzgeç dar değil hafif GENİŞ — yanlış negatif yok).
//
// YOL: normalize yol (`/v1/orders/{id}`) span'de yok; ham url.full'da
// yalnız ilk `{`'den önceki LİTERAL önek aranabilir. Önek anlamsızsa
// (`/` ya da boş) ya da sondaki `/…` kesme işareti dışında bir şey kalmıyorsa
// yol süzgeci yazılmaz (host düzeyinde kalır) — `pathScoped` bunu söyler.
const EXTERNAL_GATEWAY_RE = /^([^@]+)@(.+):(\d+)$/;

/** Gateway düğüm adı → url.full alt dizgisi (`/<ip>_<port>/<Svc>`); değilse null. */
export function externalGatewayNeedle(host: string): string | null {
  const m = EXTERNAL_GATEWAY_RE.exec(host);
  return m ? `/${m[2]}_${m[3]}/${m[1]}` : null;
}

/** Normalize yolun span'de aranabilir literal öneki; anlamsızsa ''. */
export function externalPathNeedle(path: string): string {
  let p = path.replace(/\/…$/, '');
  const brace = p.indexOf('{');
  if (brace >= 0) p = p.slice(0, brace);
  return p.length > 1 ? p : '';
}

/** Hostun client span'lerine giden ortak süzgeç kökü (AND + OR grubu). */
export function externalHostRoot(host: string, extra: FilterExpr[]): FilterGroup {
  const gw = externalGatewayNeedle(host);
  const filters: FilterExpr[] = [{ k: 'kind', op: '=', v: ['client'] }, ...extra];
  if (gw) {
    filters.push({ k: 'url.full', op: 'LIKE', v: [gw] });
    return { join: 'AND', filters };
  }
  return {
    join: 'AND',
    filters,
    groups: [{
      join: 'OR',
      filters: [
        { k: 'peer.service', op: '=', v: [host] },
        { k: 'server.address', op: '=', v: [host] },
        { k: 'net.peer.name', op: '=', v: [host] },
      ],
    }],
  };
}

export function externalTracesHref(p: {
  window: TracesPivot['window'];
  host: string;
  /** Çağıran servis (satır pivotu). */
  service?: string;
  /** Normalize yol; literal öneki url.full LIKE olur (externalPathNeedle). */
  path?: string;
  hasError?: boolean;
  sort?: TracesPivot['sort'];
  env?: string;
}): { href: string; pathScoped: boolean } {
  const needle = p.path ? externalPathNeedle(p.path) : '';
  const extra: FilterExpr[] = needle ? [{ k: 'url.full', op: 'LIKE', v: [needle] }] : [];
  const root = externalHostRoot(p.host, extra);
  const grouped = encodeFilterGroup(root);
  const href = tracesPivotHref({
    window: p.window,
    service: p.service,
    env: p.env,
    hasError: p.hasError,
    sort: p.sort,
    // Giden çağrı CLIENT span'idir — rootOnly varsayılanı hiçbir şey listelemez.
    rootOnly: false,
    view: 'list',
    ...(grouped ? { filterGroup: grouped } : { filters: encodeFilters(root.filters) }),
  });
  return { href, pathScoped: !!needle };
}

/**
 * Explore (result=traces, gelişmiş DSL) bağlantıları. DSL yalnız AND bilir
 * (chstore/dsl.go), yani host kimliğinin üç özniteliği TEK sorguya sığmaz:
 * geçit hostunda tek link (url.full), diğerlerinde iki link (peer.service ·
 * server.address). net.peer.name eski semconv yazımı; ingest onu
 * server.address'e eşlemese de trace pivotu (yukarıda) üçünü birden kapsar.
 */
export function externalExploreLinks(host: string, window: TracesPivot['window']): Array<{ key: string; label: string; href: string }> {
  const range = rangeParam(window);
  const mk = (dsl: string) => {
    const q = new URLSearchParams();
    q.set('dsl', dsl);
    q.set('mode', 'advanced');
    q.set('result', 'traces');
    if (range) q.set('range', range);
    return `/explore?${q.toString()}`;
  };
  const quoted = (v: string) => `"${v.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}"`;
  const gw = externalGatewayNeedle(host);
  if (gw) return [{ key: 'url', label: 'url.full', href: mk(`kind = client\nurl.full ~ ${quoted(gw)}`) }];
  return [
    // 2026-12-20 operatör: peer.service kullanılmıyor — Explore bağlantısı yalnız server.address.
    { key: 'addr', label: 'server.address', href: mk(`kind = client\nserver.address = ${quoted(host)}`) },
  ];
}
