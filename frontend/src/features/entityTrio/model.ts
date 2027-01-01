// entityTrio/model — servis / endpoint / pod yeni görünümünün SAF durum modeli
// (docs/frontend/mockups/entity-trio.html, "yönlendirici" bölümü).
//
// Kimlikler:
//   servis   → ad                                  ("api-gateway")
//   endpoint → "<servis> <METHOD> <route>"         ("api-gateway GET /v1/x/{id}"); method yoksa "-"
//   pod      → "<cluster>/<namespace>/<pod>" — cluster klasik /pod?cluster= değeri (varlık
//              cluster kimliği / adı; span cluster değerine sayfa varlık modelinden çevirir)
// Kapsam (scope) ve iz yolu (trail) adreste taşınır; geçiş kuralı `hop`:
// bulunulan varlık hedefte kapsam çipine dönüşür, aynı türdeki çipler düşer,
// iz yolu bir adım uzar (en çok 6); zaman aralığı / ortam / sabitlenen an
// sayfa adresinde kalır (çağıran `keep` ile taşır).

export type Kind = 'service' | 'endpoint' | 'pod';
export interface Ref { kind: Kind; id: string }
export interface Crumb extends Ref { scope: Ref[] }

export type TrioTab = 'genel' | 'problem' | 'trace' | 'log' | 'metrik' | 'iliski' | 'degisiklik' | 'olay' | 'operasyon' | 'zaman' | 'topoloji' | 'backtrace' | 'altyapi' | 'gitops' | 'http' | 'mesaj' | 'sunucu';
export const TABS_BY_KIND: Record<Kind, readonly TrioTab[]> = {
  // Servis: Trace sekmesi yok (operatör 2026-11-28) — operasyon / Traces bağlantıları klasik /traces'e.
  service: ['genel', 'operasyon', 'metrik', 'log', 'iliski', 'topoloji', 'backtrace', 'altyapi', 'gitops', 'http', 'mesaj', 'problem', 'sunucu'],
  endpoint: ['genel', 'zaman', 'trace', 'metrik', 'log', 'iliski', 'degisiklik', 'problem'],
  pod: ['genel', 'olay', 'trace', 'metrik', 'log', 'iliski', 'degisiklik', 'problem'],
};
export const ALL_TABS: readonly TrioTab[] = ['genel', 'problem', 'trace', 'log', 'metrik', 'iliski', 'degisiklik', 'olay', 'operasyon', 'zaman', 'topoloji', 'backtrace', 'altyapi', 'gitops', 'http', 'mesaj', 'sunucu'];

/** Servis sayfasının ana sekmeleri: her biri aynı satırda alt görünümlerini taşır (ilki
 *  varsayılan). Sıra operatörün (2027-01-01): Operasyonlar, Metrik, Log yan yana, Problemler ardından.
 *  Alt görünümün adresi değişmez (?tab=topology …); eski bağlantılar aynı gövdeyi açar. */
export const SERVICE_GROUPS: readonly (readonly TrioTab[])[] = [
  ['genel'], ['operasyon'], ['metrik', 'http', 'mesaj'], ['log'], ['problem'], ['iliski', 'topoloji', 'backtrace'], ['altyapi', 'gitops', 'sunucu'],
];
/** SAF: türün ana sekme grupları (endpoint / pod: sekme = grup); gizli görünüm düşer, boş grup kalmaz. */
export function tabGroups(kind: Kind, hidden: readonly TrioTab[] = []): TrioTab[][] {
  const all: readonly (readonly TrioTab[])[] = kind === 'service' ? SERVICE_GROUPS : TABS_BY_KIND[kind].map(t => [t]);
  return all.map(g => g.filter(t => !hidden.includes(t))).filter(g => g.length > 0);
}

/** Sayfa adresinin prototip parçası (yol + sorgu). range/env çağıranın `keep`i. */
export interface TrioState {
  kind: Kind;
  id: string;
  scope: Ref[];
  trail: Crumb[];
  tab: TrioTab;
  /** Sabitlenen an (unix saniye) ya da null. */
  t: number | null;
  /** Yan panel: 'info' | 'pod:<id>' | 'ep:<id>' | 'svc:<id>' | 'log:<n>' | ''.
   *  'trace:<id>' yalnız eski adres: index.tsx /trace'e yönlendirir (v0.10.2529). */
  panel: string;
  /** Pod sayfasında yerinde açılan servis satırı. */
  open: string;
  /** Log konteyner süzgeci. */
  c: string;
  lv: '' | 'error' | 'warn';
  f: '' | 'err' | 'all';
  /** RED kaynağı zorlaması (klasik ?src=): '' = otomatik (klasik kural). */
  src: '' | 'span' | 'metric';
}

export const MAX_TRAIL = 6;
const KIND_TOKEN: Record<Kind, string> = { service: 'svc', endpoint: 'ep', pod: 'pod' };
const TOKEN_KIND: Record<string, Kind> = { svc: 'service', ep: 'endpoint', pod: 'pod' };
const CRUMB_LETTER: Record<Kind, string> = { service: 's', endpoint: 'e', pod: 'p' };
const LETTER_KIND: Record<string, Kind> = { s: 'service', e: 'endpoint', p: 'pod' };
const ORDER: Record<Kind, number> = { service: 0, endpoint: 1, pod: 2 };
export const MAX_ID = 600;

// ── kimlikler ──
/**
 * Endpoint kimliği. Klasik EndpointDetail'in kaynak seçimini taşıyan iki
 * niteleyici method yuvasında kodlanır (boşluksuz): `@rpc` = RPC & Messaging
 * girişi (?entry=rpc — span adı, metrik yok, kaynak span); `@grpc` /
 * `@grpc:<rpc_service>` = gRPC RED ailesi (?family=grpc). Düz HTTP'de METHOD
 * ya da `-` (method yok).
 */
export interface EndpointKey { service: string; method: string; path: string; entry?: 'rpc'; family?: 'grpc' }
function methodToken(k: EndpointKey): string {
  const m = k.method.trim().toUpperCase();
  if (k.entry === 'rpc') return '@rpc';
  if (k.family === 'grpc') return m ? `@grpc:${k.method.trim()}` : '@grpc';
  return m || '-';
}
export function epId(k: EndpointKey): string {
  return `${k.service} ${methodToken(k)} ${k.path}`;
}
export function parseEpId(id: string): EndpointKey | null {
  const a = id.indexOf(' ');
  const b = a < 0 ? -1 : id.indexOf(' ', a + 1);
  if (a <= 0 || b < 0) return null;
  const m = id.slice(a + 1, b);
  const base = { service: id.slice(0, a), path: id.slice(b + 1) };
  if (m === '@rpc') return { ...base, method: '', entry: 'rpc' };
  if (m === '@grpc') return { ...base, method: '', family: 'grpc' };
  if (m.startsWith('@grpc:')) return { ...base, method: m.slice(6), family: 'grpc' };
  return { ...base, method: m === '-' ? '' : m };
}
/** Görünen ad: "GET /v1/x" (RPC / gRPC: yalnız ad). */
export function epLabel(id: string): string {
  const k = parseEpId(id);
  if (!k) return id;
  if (k.entry || k.family) return k.path;
  return k.method ? `${k.method} ${k.path}` : k.path;
}

export interface PodKey { cluster: string; namespace: string; pod: string }
export function podId(k: PodKey): string { return `${k.cluster}/${k.namespace}/${k.pod}`; }
export function parsePodId(id: string): PodKey | null {
  const a = id.indexOf('/');
  const b = a < 0 ? -1 : id.indexOf('/', a + 1);
  if (a <= 0 || b < 0 || b === id.length - 1) return null;
  return { cluster: id.slice(0, a), namespace: id.slice(a + 1, b), pod: id.slice(b + 1) };
}

export function validId(kind: Kind, id: string): boolean {
  if (!id || id.length > MAX_ID) return false;
  if (kind === 'endpoint') return parseEpId(id) !== null;
  if (kind === 'pod') return parsePodId(id) !== null;
  return !/\s/.test(id);
}

export function refName(r: Ref): string {
  if (r.kind === 'endpoint') return epLabel(r.id);
  if (r.kind === 'pod') return parsePodId(r.id)?.pod ?? r.id;
  return r.id;
}

// ── kapsam / iz yolu metin kodlaması ──
// Ayırıcılar (',' kapsam, '|' iz adımı, '~' adım içi kapsam) ve '%' öğe içinde
// kaçırılır; geri kalan metin okunur kalır.
const esc = (s: string) => s.replace(/[%,|~]/g, c => '%' + c.charCodeAt(0).toString(16).toUpperCase());
function unesc(s: string): string | null {
  try { return decodeURIComponent(s); } catch { return null; }
}

function refToken(r: Ref): string { return `${KIND_TOKEN[r.kind]}:${esc(r.id)}`; }
function parseRefToken(tok: string): Ref | null {
  const i = tok.indexOf(':');
  if (i <= 0) return null;
  const kind = TOKEN_KIND[tok.slice(0, i)];
  const id = unesc(tok.slice(i + 1));
  if (!kind || id === null || !validId(kind, id)) return null;
  return { kind, id };
}

export function sortScope(scope: Ref[]): Ref[] {
  const seen = new Set<string>();
  return scope
    .filter(r => { const k = `${r.kind}\u0000${r.id}`; if (seen.has(k)) return false; seen.add(k); return true; })
    .sort((a, b) => ORDER[a.kind] - ORDER[b.kind]);
}

export function encodeScope(scope: Ref[]): string { return sortScope(scope).map(refToken).join(','); }
/** Bozuk öğe sessizce düşer (elle kurcalanmış adres sayfayı kırmaz). */
export function decodeScope(raw: string): Ref[] {
  return sortScope(raw.split(',').filter(Boolean).map(parseRefToken).filter((r): r is Ref => r !== null));
}

export function encodeTrail(trail: Crumb[]): string {
  return trail.slice(-MAX_TRAIL).map(c => [`${CRUMB_LETTER[c.kind]}:${esc(c.id)}`, ...sortScope(c.scope).map(refToken)].join('~')).join('|');
}
export function decodeTrail(raw: string): Crumb[] {
  const out: Crumb[] = [];
  for (const step of raw.split('|').filter(Boolean)) {
    const [head, ...rest] = step.split('~');
    const i = head.indexOf(':');
    const kind = i > 0 ? LETTER_KIND[head.slice(0, i)] : undefined;
    const id = i > 0 ? unesc(head.slice(i + 1)) : null;
    if (!kind || id === null || !validId(kind, id)) continue;
    out.push({ kind, id, scope: sortScope(rest.map(parseRefToken).filter((r): r is Ref => r !== null)) });
  }
  return out.slice(-MAX_TRAIL);
}

// ── geçiş kuralı ──
/**
 * Başka bir varlığa geçiş (mockup `go()`): bulunulan varlık hedefte kapsam
 * çipine dönüşür (tür değişiyorsa; endpoint'ten ayrılırken servisi de), hedef türdeki çipler düşer, iz yolu
 * bulunulan adımı (kendi kapsamıyla) ekler ve en çok 6 adım tutar; sabitlenen
 * an taşınır, sekme Genel'e döner. Aynı varlığa "geçiş" yalnız paneli kapatır.
 */
export function hop(cur: TrioState, kind: Kind, id: string, extra: Partial<TrioState> = {}): TrioState {
  if (kind === cur.kind && id === cur.id) return { ...cur, panel: '', ...extra };
  const scope = cur.scope.filter(r => r.kind !== kind);
  if (kind !== cur.kind && !scope.some(r => r.kind === cur.kind && r.id === cur.id)) scope.push({ kind: cur.kind, id: cur.id });
  // Endpoint sayfasında servis kimliğin parçası (kapsamda tutulmaz): ayrılırken servis de çip olur.
  const epSvc = cur.kind === 'endpoint' ? parseEpId(cur.id)?.service : undefined;
  if (epSvc && kind !== 'service' && !scope.some(r => r.kind === 'service')) scope.push({ kind: 'service', id: epSvc });
  const trail = [...cur.trail, { kind: cur.kind, id: cur.id, scope: cur.scope }].slice(-MAX_TRAIL);
  return { kind, id, scope: sortScope(scope), trail, tab: 'genel', t: cur.t, panel: '', open: '', c: '', lv: '', f: '', src: '', ...extra };
}

/** İz yolunun i. adımına dönüş: o adımın kapsamı geri gelir, yol o adıma kısalır. */
export function crumbTarget(cur: TrioState, i: number): TrioState {
  const c = cur.trail[i];
  return { kind: c.kind, id: c.id, scope: c.scope, trail: cur.trail.slice(0, i), tab: 'genel', t: cur.t, panel: '', open: '', c: '', lv: '', f: '', src: '' };
}

export function scopeIds(s: Pick<TrioState, 'scope'>, kind: Kind): string[] {
  return s.scope.filter(r => r.kind === kind).map(r => r.id);
}

/**
 * Sayfaya göre geçerli kapsam (mockup `valid`): sayfanın kendi türündeki çip
 * düşer; endpoint sayfasında servis kimliğin parçasıdır (karar 7-A: çip sabit
 * gösterilir, kapsamda tutulmaz); başka servise ait endpoint çipi düşer.
 */
export function effectiveScope(kind: Kind, id: string, scope: Ref[]): Ref[] {
  const ep = kind === 'endpoint' ? parseEpId(id) : null;
  return scope.filter(r => {
    if (r.kind === kind) return false;
    if (ep && r.kind === 'service') return false;
    if (kind === 'service' && r.kind === 'endpoint') return parseEpId(r.id)?.service === id;
    return true;
  });
}

// ── adres ──
// v0.10.2498 — yeni görünüm KLASİK rotalarda yaşar (/service, /endpoint, /pod) ve
// kimliği klasik parametrelerden okur / yazar: aynı bağlantı iki görünümde de
// aynı varlığı açar. Sekme anahtarları da klasik sayfanınkiler (?tab=operations …).
const ROUTE: Record<Kind, string> = { service: '/service', endpoint: '/endpoint', pod: '/pod' };

/** Sekme → ?tab= değeri. Servis sekmeleri klasik Service.tsx anahtarlarıyla (Metrics = `details`). */
const TAB_URL: Record<TrioTab, string> = {
  genel: '', problem: 'problems', trace: 'traces', log: 'logs', metrik: 'metrics', iliski: 'relations',
  degisiklik: 'changes', olay: 'events', operasyon: 'operations', zaman: 'time', topoloji: 'topology',
  backtrace: 'backtrace', altyapi: 'infra', gitops: 'gitops', http: 'http', mesaj: 'messaging', sunucu: 'server',
};
/** Klasik servis sayfasının eş anahtarları (Service.tsx tab çözümü): metrics = details, pods = infra. */
const SERVICE_TAB_ALIAS: Record<string, TrioTab> = { metrics: 'metrik', details: 'metrik', pods: 'altyapi' };

export function tabToUrl(kind: Kind, tab: TrioTab): string {
  if (kind === 'service' && tab === 'metrik') return 'details';
  return TAB_URL[tab];
}
/** Bilinmeyen / o türde olmayan sekme → Genel (klasik sayfanın varsayılana düşmesiyle aynı). */
export function tabFromUrl(kind: Kind, raw: string): TrioTab {
  if (kind === 'service' && SERVICE_TAB_ALIAS[raw]) return SERVICE_TAB_ALIAS[raw];
  return TABS_BY_KIND[kind].find(t => t !== 'genel' && tabToUrl(kind, t) === raw) ?? 'genel';
}

/** Klasik adres parametreleri → kimlik ('' = bu adres yeni görünümde çizilemez). */
export function idFromSearch(kind: Kind, sp: URLSearchParams): string {
  const g = (k: string) => (sp.get(k) ?? '').trim();
  if (kind === 'service') return g('name') || g('service');
  if (kind === 'endpoint') {
    const service = g('service'), path = sp.get('path') ?? '';
    if (!service || !path || sp.get('sig') === '1') return '';
    return epId({ service, method: g('method'), path, ...(g('entry') === 'rpc' ? { entry: 'rpc' as const } : {}), ...(g('family') === 'grpc' ? { family: 'grpc' as const } : {}) });
  }
  const cluster = g('cluster'), namespace = g('namespace'), pod = g('pod');
  return cluster && namespace && pod ? podId({ cluster, namespace, pod }) : '';
}

/** Kimlik → klasik rota + kimlik parametreleri. */
export function entityQuery(kind: Kind, id: string): URLSearchParams {
  const q = new URLSearchParams();
  if (kind === 'service') q.set('name', id);
  else if (kind === 'endpoint') {
    const k = parseEpId(id);
    if (k) {
      q.set('service', k.service); q.set('path', k.path);
      if (k.method) q.set('method', k.method);
      if (k.family) q.set('family', k.family);
      if (k.entry) q.set('entry', k.entry);
    }
  } else {
    const k = parsePodId(id);
    if (k) { q.set('cluster', k.cluster); if (k.namespace) q.set('namespace', k.namespace); q.set('pod', k.pod); }
  }
  return q;
}
export function trioPath(kind: Kind): string { return ROUTE[kind]; }

/** Durum → adres (başka varlığa geçiş). `keep`: sayfa adresinden taşınan range / env / bands. */
export function trioHref(s: TrioState, keep: { range?: string | null; env?: string | null; bands?: string | null } = {}): string {
  const q = entityQuery(s.kind, s.id);
  const put = (k: string, v: string) => { if (v) q.set(k, v); };
  put('scope', encodeScope(s.scope));
  put('tab', tabToUrl(s.kind, s.tab));
  put('t', s.t == null ? '' : String(Math.round(s.t)));
  put('panel', s.panel);
  put('open', s.open);
  put('c', s.c);
  put('lv', s.lv);
  put('f', s.f);
  put('src', s.src);
  put('range', keep.range ?? '');
  put('env', keep.env ?? '');
  put('bands', keep.bands === '1' ? '1' : '');
  put('trail', encodeTrail(s.trail));
  return `${ROUTE[s.kind]}?${q.toString()}`;
}

/** v0.10.2529 — başlık meta satırının cluster listesi: kapsamı daraltan ilk değer (pod çipi,
 *  ?cluster=) varsa yalnız o; yoksa varlığın görüldüğü TÜM cluster'lar (tekil, sıralı). */
export function scopedClusters(all: readonly string[], narrow: readonly (string | null | undefined)[]): string[] {
  const one = narrow.find(Boolean);
  return one ? [one] : [...new Set(all.filter(Boolean))].sort();
}
