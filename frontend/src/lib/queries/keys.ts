// Centralised query-key registry. Every useQuery call in the app
// derives its key from these factories, so:
//
//  1. Cache invalidation is type-safe — `qc.invalidateQueries({
//     queryKey: keys.problems.all })` doesn't drift away from the
//     hook's actual key.
//
//  2. Query keys form a tree where invalidating a parent ('problems')
//     invalidates every child ('problems open', 'problems for svc=x'),
//     so a mutation that creates a new problem can blow away every
//     problem-related cache without enumerating them.
//
// This pattern is the React Query "Query Key Factory" idiom — see
// https://tkdodo.eu/blog/effective-react-query-keys for full
// rationale. Keys are arrays; the first element is the namespace
// the rest are filters.

export const keys = {
  health:        ['health'] as const,

  services: {
    all:         ['services'] as const,
    list:        (range: { from: number; to: number }, opts?: { limit?: number; name?: string }) =>
                   ['services', 'list', range, opts ?? {}] as const,
    page:        (range: { from: number; to: number }, opts: { limit?: number; offset?: number; name?: string }) =>
                   ['services', 'page', range, opts] as const,
    names:       (q?: string, limit?: number, offset?: number) =>
                   ['services', 'names', q ?? '', limit ?? 200, offset ?? 0] as const,
    sparklines:  (range: { from: number; to: number }, names?: string[]) =>
                   ['services', 'sparklines', range, names ?? []] as const,
    structure:   (svc: string, since: string, samples: number) =>
                   ['services', 'structure', svc, since, samples] as const,
    // v0.10.1408 — örneklem yok (topology_edges_5m); anahtar 'v2'.
    neighbors:   (svc: string, since: string) =>
                   ['services', 'neighbors', 'v2', svc, since] as const,
    infra:       (svc: string, since: string) =>
                   ['services', 'infra', svc, since] as const,
    runtime:     (svc: string) =>
                   ['services', 'runtime', svc] as const,
    servers:     (svc: string, toNs: number) =>
                   ['services', 'servers', svc, toNs] as const,
    map:         (since: string, samples: number, diff?: string, topN = 0, win?: { from: number; to: number }) =>
                   ['services', 'map', since, samples, diff ?? '', topN, win?.from ?? 0, win?.to ?? 0] as const,
    backtrace:   (svc: string, opts: { since?: string; from?: number; to?: number; limit?: number }) =>
                   ['services', 'backtrace', svc, opts] as const,
    // group_id rel C — per-operation aggregate keyed on the normalized
    // flag so the raw and op_group-shape tables cache as two distinct
    // entries (they return different row sets for the same window).
    // env (v0.9.1041, env(a)) — the global picker narrows the row set, so
    // it joins the key or an env-scoped table cross-poisons the all-env one.
    operations:  (svc: string, range: { from: number; to: number }, normalized: boolean, compare = false, env = '') =>
                   ['services', 'operations', svc, range, normalized, compare, env] as const,
    // v0.10.1023 — çıplak fiil → rota kırılımı; her girdi anahtarda.
    operationRoutes: (svc: string, range: { from: number; to: number }, env: string) =>
                   ['services', 'operation-routes', svc, range, env] as const,
    // Operator-curated catalog metadata (owner / SRE team / runbook
    // links) — one map for the whole install, joined locally by the
    // consumers (/services team filters, /admin/catalog editor).
    metadata:    ['services', 'metadata'] as const,
  },

  // v0.9.317 — the Inbox's keys were never registered here, only
  // inline in inbox.ts. That is why the Inbox was absent from every SSE
  // invalidation list and sat on a 30s poll while the per-source pages
  // it aggregates refreshed in under a second: the STALEST triage
  // surface was the one meant to be the daily landing page.
  inbox: {
    all:   ['inbox'] as const,
    count: (env?: string) => ['inbox', 'count', env ?? ''] as const,
  },
  problems: {
    all:         ['problems'] as const,
    insight:     (id: string) => ['problems', 'insight', id] as const, // v0.10.562
    standard:    (ref: string) => ['problems', 'standard', ref] as const, // v0.10.1529
    affected:    (id: string) => ['problems', 'affected', id] as const, // v0.10.707
    events:      (id: string) => ['problems', 'events', id] as const, // v0.10.2163 — birleşen olaylar
    graph:       (id: string) => ['problems', 'graph', id] as const, // v0.10.2275 — entity grafı gölge bağları
    breakdown:   (id: string) => ['problems', 'breakdown', id] as const, // v0.10.2388 — "Hata nerede" kırılımları
    sourceBreakdown: (since: string) => ['problems', 'source-breakdown', since] as const, // v0.10.2478 — kaynak dökümü
    graphSummary: () => ['problems', 'graph-summary'] as const, // v0.10.2279 — liste alt satırı (gölge özet)
    sourceEvent: (id: string) => ['problems', 'source-event', id] as const, // v0.10.1106
    logTemplates: (id: string) => ['problems', 'log-templates', id] as const, // v0.10.1113
    // v0.10.1282 — AI SRE araştırma kaydı; SSE 'sre.investigation' tüm dalı düşürür.
    investigationAll: ['problems', 'investigation'] as const,
    investigation: (id: string) => ['problems', 'investigation', id] as const,
    list:        (filter: { status?: string; service?: string; ownerTeam?: string; sreTeam?: string; env?: string; limit?: number }) =>
                   ['problems', 'list', filter] as const,
    // v0.9.825 — tekil kayıt (bildirim derin linki yedek yolu).
    // 'problems' ağacının altında, yani bir problem değiştiğinde
    // yapılan toplu invalidate bunu da tazeler. 'list' ile KARDEŞ
    // (alt dalı değil): AlertProblemHost cache'teki listeleri gezip
    // satır arıyor ve iki şeklin aynı dala düşmesi o taramayı
    // gereksizce şekil-ayırt etmeye zorlardı.
    byID:        (id: string) => ['problems', 'byid', id] as const,
  },

  // v0.10.1282 — AI SRE kuyruk / rol durumu (GET /api/sre/status).
  sre: {
    all:    ['sre'] as const,
    status: ['sre', 'status'] as const,
    // v0.10.1301 — değerlendirme (Faz 5); SSE 'sre.investigation' sre dalını düşürür.
    evalRuns: ['sre', 'eval', 'runs'] as const,
    evalRun:  (id: string) => ['sre', 'eval', 'run', id] as const,
    evalReview: (days: number) => ['sre', 'eval', 'review', days] as const,
    evalCompare: (base: string, cand: string) => ['sre', 'eval', 'compare', base, cand] as const, // v0.10.1450
    // CoSRE doğruluk ölçümü A2 — replay notlama raporları (sre dalı: tekrar SSE'si düşürür).
    replayReports: ['sre', 'replay', 'reports'] as const,
    replayReport:  (id: string) => ['sre', 'replay', 'report', id] as const,
    replayCompare: (base: string, cand: string) => ['sre', 'replay', 'compare', base, cand] as const, // CoSRE ölçüm
  },

  // v0.10.1475 — /ai onay bekleyen vakalar. sre dalının DIŞINDA: SSE
  // 'sre.investigation' her araştırmada bu listeyi düşürmesin.
  cases: {
    all:     ['cases'] as const,
    pending: (f: { source: string; days: number; offset: number; limit: number }) => ['cases', 'pending', f] as const,
  },

  anomalies: {
    all:         ['anomalies'] as const,
    ml:       ['anomalies', 'ml'] as const,          // log ML dilim 0
    mlScore:  ['anomalies', 'ml', 'scorecard'] as const,
    mlLabelQueue: ['anomalies', 'ml', 'label-queue'] as const, // v0.10.2484
    mlBackfill: ['anomalies', 'ml', 'baseline-backfill'] as const, // v0.10.1815
    mlProfiles: ['anomalies', 'ml', 'profiles'] as const, // v0.10.1816
    mlSvcShadow: ['anomalies', 'ml', 'svc-shadow'] as const, // v0.10.2089
    measureGaps: ['anomalies', 'ml', 'measure-gaps'] as const,
    engineCompare: ['anomalies', 'ml', 'engine-compare'] as const, // v0.10.2310
    impactReplay: ['anomalies', 'ml', 'impact-replay'] as const, // v0.10.2392
    graphShadow: ['anomalies', 'ml', 'problem-graph-shadow'] as const, // v0.10.2274
    logPatterns: ['anomalies', 'log-patterns'] as const,
    metrics:     ['anomalies', 'metrics'] as const,
    events:      ['anomalies', 'events'] as const,
    serviceEvents: (service: string, fromHour: number) => ['anomalies', 'events', service, fromHour] as const, // v0.10.2721
    // v0.10.2051 — birleşik liste (bölüm × süzgeç × sayfa) ve olayın birleşik satırı.
    unifiedAll:  ['anomalies', 'unified'] as const,
    unified:     (p: { section: string; signal: string; offset: number; limit: number; sort?: string; dir?: string; view?: string; unattached?: boolean; service?: string }) =>
      ['anomalies', 'unified', p.section, p.signal, p.offset, p.limit, p.sort ?? '', p.dir ?? '', p.view ?? '', p.unattached === true, p.service ?? ''] as const,
    unifiedRow:  (eventId: string) => ['anomalies', 'unified-row', eventId] as const,
    silences:    ['anomalies', 'silences'] as const,
    // v0.10.1032 — tekil olay (Problems kuyruğundaki tam sayfa anomali
    // detayı). 'anomalies' ağacının altında: susturma / karar / SSE ile
    // yapılan toplu invalidate bunu da tazeler. 'events' ile KARDEŞ (alt
    // dalı değil): events zarfı ile tek kayıt aynı dala düşmesin.
    event:       (id: string) => ['anomalies', 'event', id] as const,
    // v0.10.1060 — desen sayısı serisi; toNs 0 = "şimdi" (aktif olay).
    logPatternSeries: (pattern: string, fromNs: number, toNs: number) =>
      ['anomalies', 'log-pattern-series', pattern, fromNs, toNs] as const,
  },

  exceptions: {
    all:         ['exceptions'] as const,
    groups:      (filter: { state?: string; service?: string; limit?: number }) =>
                   ['exceptions', 'groups', filter] as const,
    samples:     (fingerprint: string, limit: number) =>
                   ['exceptions', 'samples', fingerprint, limit] as const,
  },

  admin: {
    systemStats: ['admin', 'system-stats'] as const,
    replicaHealth: ['admin', 'replica-health'] as const,
    cardinality: ['admin', 'cardinality'] as const,
    purgeStatus: ['admin', 'purge-telemetry-status'] as const,
  },

  spans: {
    exemplar:    (svc: string, op: string, from: number, to: number, kind: string) =>
                   ['spans', 'exemplar', svc, op, from, to, kind] as const,
    // 2026-11-21 — SpanDetail paneli (effect-fetch'ten taşındı).
    profiles:    (svc: string, start: number, end: number, hosts: string[]) =>
                   ['spans', 'profiles', svc, start, end, hosts] as const,
    hotspots:    (svc: string, start: number, end: number, top: number, hosts: string[], spanId = '', traceId = '') =>
                   ['spans', 'hotspots', svc, start, end, top, hosts, spanId, traceId] as const,
    baselineOps: (svc: string, end: number) =>
                   ['spans', 'baseline-ops', svc, end] as const,
  },

  // v0.10.672 — kiosk bundle (GET /api/traces/{id}/bundle). Limitler
  // anahtarda: 500'lük cevap 1000 isteyene servis edilmesin.
  traces: {
    // v0.10.1889 — hint (log zamanı, unix sn; 0 = yok) da girdi.
    bundle:      (id: string, logLimit: number, oracleLimit: number, hint = 0) =>
                   ['traces', 'bundle', id, logLimit, oracleLimit, hint] as const,
    // v0.10.968 — Trace › Metrics toplu uç: cluster değeri + pencere + mdp
    // basamağı + dilimin ns/pod listesi (sunucu anahtarıyla aynı girdiler).
    podMetrics:  (cv: string, from: number, to: number, mdp: number, podsParam: string) =>
                   ['traces', 'pod-metrics', cv, from, to, mdp, podsParam] as const,
    // v0.10.1511 — header column filter: EVERY request input is in the key
    // (the params object itself — col, key, q, limit, window, scope).
    columnValues: (p: import('@/lib/types').TraceColumnValuesParams) =>
                   ['traces', 'column-values', p] as const,
    // 2026-11-21 — paylaşım popover'ının aktif link listesi.
    shares:      (id: string) => ['traces', 'shares', id] as const,
  },

  deploys: {
    forService:  (svc: string, from: number, to: number) =>
                   ['deploys', svc, from, to] as const,
  },

  // The "auth" key is special — invalidating it on logout drops every
  // cached query that depends on the user, which is most of them.
  auth: {
    me:          ['auth', 'me'] as const,
  },

  users: {
    all:         ['users'] as const,
    list:        ['users', 'list'] as const,
    // Custom-role catalog rides under the users namespace so the
    // Users page's single `invalidateQueries(keys.users.all)` after
    // a mutation refreshes both the list and the role picker.
    customRoles: ['users', 'custom-roles'] as const,
    // v0.10.1731 — detay sayfası; users.all altında (aynı invalidate tazeler).
    detail:      (id: string) => ['users', 'detail', id] as const,
    audit:       (id: string) => ['users', 'audit', id] as const,
    // v0.10.1733 — LDAP okumaları (yalnız sekme/kart açılınca).
    directory:   (id: string) => ['users', 'directory', id] as const,
    org:         (id: string) => ['users', 'org', id] as const,
    // v0.10.1734 — Yetkiler / Bildirimler sekmeleri + sayfa kataloğu.
    access:      (id: string) => ['users', 'access', id] as const,
    pages:       ['users', 'available-pages'] as const,
    // v0.10.1736 — kim çevrimiçi (her rol); users.all altında.
    online:      ['users', 'presence-online'] as const,
    onlinePages: ['users', 'presence-pages'] as const, // v0.10.2601 — yalnız admin
  },

  // Explore v2 multi-query builder (Phase 2). `sig` is the stable
  // querySignature(...) digest of every fetch-relevant builder input —
  // two letters with identical inputs share one cache entry.
  explore: {
    all:         ['explore'] as const,
    query:       (sig: string, from: number, to: number) =>
                   ['explore', 'query', sig, from, to] as const,
    // v0.9.801 — bir metrik adının KATALOG birimi. Zaman aralığından
    // BAĞIMSIZ (birim metriğin özelliği, penceresinin değil): aralık
    // anahtara girseydi her zoom yeni bir arama isteği doğururdu.
    metricUnit:  (name: string) => ['explore', 'metric-unit', name] as const,
    // params isteğin KENDİSİDİR: bütün girdiler anahtarda (explore-ab S5).
    compare:     (params: object) => ['explore', 'compare', params] as const,
    contribution: (params: object) => ['explore', 'contribution', params] as const,
  },
  // v0.10.201 — ROLLOUTS (rollouts.ts). SSE `rollout` → listAll invalidation
  // (stats 60 s TTL'ini süpürmesin); catchup'ta all.
  rollouts: {
    all:     ['rollouts'] as const,
    listAll: ['rollouts', 'list'] as const,
    list:  (p: { from: number; to: number; cluster?: string; namespace?: string; workload?: string; status?: string; kind?: string; limit?: number; sort?: string; dir?: string }) =>
             ['rollouts', 'list', p] as const,
    stats: (p: { from: number; to: number; cluster?: string; namespace?: string; workload?: string; topN?: number }) => ['rollouts', 'stats', p] as const, // v0.10.1420 — + workload
    runs:  () => ['rollouts', 'runs'] as const,
    // v0.10.984 — p 5 (workload_rollouts) ya da 6 parçalı (rollout_events) kimlik; tüm alanlar anahtarda.
    detail: (p: import('../rolloutRow').RolloutIdParam) => ['rollouts', 'detail', p] as const,
    gitops: (svc: string) => ['rollouts', 'gitops', svc] as const, // v0.10.981 — servis GitOps sekmesi
  },
  // v0.10.2039 — servis sağlık kontrolü; anahtar sunucu anahtarının girdileri (servis, env, pencere).
  settings: {
    exceptionP1Preview: (rev: number) => ['settings', 'exception-p1-preview', rev] as const,
  },
  healthcheck: {
    run: (svc: string, env: string, window: string) => ['healthcheck', svc, env, window] as const,
  },
  // v0.10.131 — K8s entity katmanı (entities.ts). Her anahtar TÜM girdileri
  // taşır (cluster/tip/ns/arama/at/pencere) — sunucu anahtarının aynası.
  entities: {
    all:         ['entities'] as const,
    clusters:    () => ['entities', 'clusters'] as const,
    list:        (q: { cluster: string; type?: string; namespace?: string; q?: string; at?: number; limit?: number }) =>
                   ['entities', 'list', q] as const,
    get:         (id: string, at?: number) => ['entities', 'get', id, at ?? 0] as const,
    services:    (id: string, range: { from: number; to: number }) => ['entities', 'services', id, range] as const,
    metrics:     (id: string, range: { from: number; to: number }) => ['entities', 'metrics', id, range] as const,
    containers:  (id: string) => ['entities', 'containers', id] as const,
    logCoverage: (id: string) => ['entities', 'log-coverage', id] as const,
    latency:     (id: string, range: { from: number; to: number }) => ['entities', 'latency', id, range] as const,
    servicePods: (service: string, cluster: string, range: { from: number; to: number }) =>
                   ['entities', 'service-pods', service, cluster, range] as const,
    sync:        () => ['entities', 'sync'] as const,
  },
  // v0.10.248 — kullanıcı-kapsamlı UI tercihleri (prefs.ts). Anahtar
  // kullanıcıyı TAŞIMAZ: oturum değişince AuthProvider queryClient'ı temizler.
  prefs: {
    all: ['prefs'] as const,
    get: (key: string) => ['prefs', key] as const,
    // v0.10.1832 — görünüm tercihi (GET /api/preferences/{key}/display).
    display: (key: string) => ['prefs', key, 'display'] as const,
  },
  // v0.10.1335 — birleşik arama (search.ts). results: TÜM istek girdileri
  // (sunucu searchCacheKey'in aynası); detail: çekmece gövdesi, YALNIZ
  // açılışta (tür + kimlik + pencere/env gibi ek girdiler).
  search: {
    all:     ['search'] as const,
    results: (p: import('../types').SearchQueryParams) => ['search', 'results', p] as const,
    detail:  (type: string, id: string, extra: Record<string, string | number> = {}) =>
               ['search', 'detail', type, id, extra] as const,
  },
} as const;
