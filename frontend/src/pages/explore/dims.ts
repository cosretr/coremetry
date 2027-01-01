// pages/explore/dims.ts — boyut sütunlu tablonun saf kuralları (explore-ab S5,
// docs/frontend/explore-ab-plan.md): öncelik sırası, inme, geri adım, sütunların
// ADLA eşlenmesi, "istek az", CSV. Ağ ve React yok.
import { readErrorMessage } from '@/lib/readError';
import type { FilterExpr, SpansCompareResult, SpansCompareSide } from '@/lib/types';
import type { SpansCompareParams } from '@/lib/api';
import { t, tf, type Lang } from '@/lib/i18n';
import { clusterRuleParam, toClusterRuleKey } from '@/lib/clusterRule';
import { MAX_SPLIT_KEYS } from '@/lib/splitKeys';
import { encodeFilterGroup } from '@/lib/urlState';
import { csvField } from './exploreCsv';
import { pivotQuery } from './pivotQuery';
import { spanMetricOf } from './spanMetric';
import type { ReadyView } from './presets';
import {
  type BuilderQuery, type BuilderState, bareKey, blankQuery, dimensionLabels, effectiveFilterGroup,
  effectiveFilters, hasGroupedFilter, produces, spanNeedsField,
} from './model';

// ── Boyutlar ────────────────────────────────────────────────────────────────
// Sıra operatörün öncelik sırasıdır.
export const PRIORITY_DIMS = [
  'cluster', 'resource.k8s.namespace.name', 'service.name', 'resource.k8s.pod.name', 'name',
] as const;
export type PriorityDim = typeof PRIORITY_DIMS[number];

const ALIAS: Record<string, PriorityDim> = {
  cluster: 'cluster', 'cluster.resolved': 'cluster', 'k8s.cluster.name': 'cluster', 'openshift.cluster.name': 'cluster',
  'k8s.namespace.name': 'resource.k8s.namespace.name',
  'service.name': 'service.name', service_name: 'service.name',
  'k8s.pod.name': 'resource.k8s.pod.name',
  name: 'name', operation: 'name', op_group: 'name',
};

/** Aynı boyutun yazımları tek ada iner; bilinmeyen anahtar olduğu gibi kalır. */
export const canonDim = (k: string): string => ALIAS[bareKey(k)] ?? k;
const isPriority = (k: string): boolean => (PRIORITY_DIMS as readonly string[]).includes(canonDim(k));

const DIM_LABEL: Record<PriorityDim, string> = {
  cluster: 'exploreP.dims.cluster', 'resource.k8s.namespace.name': 'exploreP.dims.namespace',
  'service.name': 'exploreP.dims.service', 'resource.k8s.pod.name': 'exploreP.dims.pod', name: 'exploreP.dims.endpoint',
};

/** Hata türü boyutu (sunucu: chstore/exception_key.go). */
export const EXCEPTION_TYPE_KEY = 'exception.resolved';

const NAMED: Record<string, string> = {
  [EXCEPTION_TYPE_KEY]: 'exploreP.dims.exception', 'db.statement': 'exploreP.dims.statement', 'db.system': 'exploreP.dims.dbSystem',
};

export function dimLabels(keys: string[], lang: Lang): string[] {
  const plain = dimensionLabels(keys);
  return keys.map((k, i) => (isPriority(k) ? t(DIM_LABEL[canonDim(k) as PriorityDim], lang)
    : NAMED[k] ? t(NAMED[k], lang) : plain[i]));
}

// Seçilen değerin zaten belirlediği boyutlar: sıradaki boyut aranırken atlanır.
const IMPLIED: Record<string, string[]> = {
  'service.name': ['resource.k8s.namespace.name'],
  'resource.k8s.pod.name': ['resource.k8s.namespace.name', 'service.name', 'cluster'],
};
// İnince bölmeden de düşenler. Cluster düşmez: aynı pod adı birden çok
// cluster'da olabilir, sütun kalkarsa farklı pod'lar tek satırda birleşirdi.
const droppedWith = (k: string): string[] => (IMPLIED[k] ?? []).filter(d => d !== 'cluster');

/** Tek değere sabitlenmiş boyutlar (çip, servis alanı, sayfa kapsamı). */
export function pinnedDims(filters: FilterExpr[]): Set<string> {
  return new Set(filters.filter(f => f.op === '=' && f.v.length === 1).map(f => canonDim(f.k)));
}

/** Eklenebilecek öncelikli boyutlar: bölmede ya da süzgeçte olmayanlar. */
export function freeDims(splitBy: string[], filters: FilterExpr[]): PriorityDim[] {
  const used = new Set([...splitBy.map(canonDim), ...pinnedDims(filters)]);
  return PRIORITY_DIMS.filter(d => !used.has(d));
}

/** `after`dan sonraki ilk serbest boyut (sona gelince baştan). `last`: yalnız
 *  başka boyut kalmadıysa seçilir (A/B'de pod: iki tarafta ortak pod olmaz). */
export function nextDim(after: string, splitBy: string[], filters: FilterExpr[], last: readonly string[] = []): PriorityDim | undefined {
  const skip = new Set<string>();
  for (const d of pinnedDims(filters)) for (const x of IMPLIED[d] ?? []) skip.add(x);
  const all = freeDims(splitBy, filters).filter(d => !skip.has(d));
  const kept = all.filter(d => !last.includes(d));
  const free = kept.length > 0 ? kept : all;
  const i = (PRIORITY_DIMS as readonly string[]).indexOf(canonDim(after));
  return free.find(d => PRIORITY_DIMS.indexOf(d) > i) ?? free[0];
}

export function moveLeft(splitBy: string[], i: number): string[] {
  if (i <= 0 || i >= splitBy.length) return splitBy;
  const out = splitBy.slice();
  [out[i - 1], out[i]] = [out[i], out[i - 1]];
  return out;
}

// ── Süzgeç ve inme ──────────────────────────────────────────────────────────

// valueFilter — hücre değerinin süzgeci. Boş değer bilinen boyutlarda boş
// kolondur; başka öznitelikte "alan yok" demektir (sunucunun özet indeksi
// yazılmamış anahtarı bulamaz, `= ''` hiç satır getirmezdi).
export function valueFilter(k: string, v: string, exclude = false): FilterExpr {
  if (v === '' && !isPriority(k)) return { k, op: exclude ? 'EXISTS' : 'NOT EXISTS', v: [] };
  return { k, op: exclude ? '!=' : '=', v: [v] };
}

export const ENTRY_FILTER: FilterExpr = { k: 'kind', op: 'IN', v: ['server', 'consumer'] };
const isKind = (f: FilterExpr) => bareKey(f.k) === 'kind';
/** Sorgu yalnız giriş isteklerini mi sayıyor ("istek" yazılabilir mi)? */
export function entryOnly(filters: FilterExpr[]): boolean {
  return filters.some(f => isKind(f) && (f.op === '=' || f.op === 'IN') && f.v.length > 0
    && f.v.every(v => v === 'server' || v === 'consumer'));
}

/** Değerin süzgeci sorguya eklenir. null = değişiklik yok ya da gruplu süzgeç. */
export function withValue(q: BuilderQuery, k: string, v: string): BuilderQuery | null {
  if (hasGroupedFilter(q)) return null;
  const f = valueFilter(k, v);
  return f.op === '=' ? pivotQuery(q, [{ k, v }], 'only') : { ...q, filters: [...q.filters.filter(x => x.k !== k), f] };
}

// drillQuery — değere basınca: süzgeç eklenir, boyut (ve belirlediği üst
// boyutlar) bölmeden çıkar; geriye yeni bilgi veren boyut kalmadıysa sıradaki
// gelir. null = değişiklik yok ya da gruplu süzgeçte ifade edilemez.
// scope: sayfa kapsamından gelen süzgeçler (yalnız sıradaki boyut seçimi için).
export function drillQuery(q: BuilderQuery, k: string, v: string, scope: FilterExpr[] = [], last: readonly string[] = []): BuilderQuery | null {
  const base = withValue(q, k, v);
  if (!base) return null;
  const c = canonDim(k);
  const gone = new Set([c, ...droppedWith(c)]);
  const splitBy = q.splitBy.filter(x => !gone.has(canonDim(x)));
  const implied = new Set(IMPLIED[c] ?? []);
  if (splitBy.every(x => implied.has(canonDim(x)))) {
    const n = nextDim(c, splitBy, [...scope, ...effectiveFilters(base)], last);
    if (n) splitBy.push(n);
  }
  return { ...base, splitBy };
}

export function excludeQuery(q: BuilderQuery, k: string, v: string): BuilderQuery | null {
  const f = valueFilter(k, v, true);
  if (f.op === '!=') return pivotQuery(q, [{ k, v }], 'exclude');
  return hasGroupedFilter(q) ? null : { ...q, filters: [...q.filters.filter(x => x.k !== k), f] };
}

const withDim = (splitBy: string[], k: string): string[] =>
  (splitBy.length >= MAX_SPLIT_KEYS || splitBy.some(x => canonDim(x) === canonDim(k)) ? splitBy : [k, ...splitBy]);

const isDrillChip = (f: FilterExpr) => f.op === '=' && f.v.length === 1 && isPriority(f.k);

/** Geçmiş yokken (paylaşılan link) "Geri": son boyut süzgeci kalkar, boyut döner. */
export function undoDrill(q: BuilderQuery): BuilderQuery | null {
  if (hasGroupedFilter(q)) return null;
  const i = q.filters.map(isDrillChip).lastIndexOf(true);
  if (i < 0) return null;
  return { ...q, filters: q.filters.filter((_, j) => j !== i), splitBy: withDim(q.splitBy, q.filters[i].k) };
}

// dimsEdit — bu görünümde yapılan sorgu düzenlemesi. İki kural: kaldırılan
// boyut süzgecinin boyutu bölmeye döner; YENİ seçilen "Yanıt süresi" ölçüsü
// yalnız giriş isteklerini ölçer (karar 4) — görünür, kaldırılabilir çip.
export function dimsEdit(prev: BuilderQuery, next: BuilderQuery): BuilderQuery {
  if (next.source !== 'span' || hasGroupedFilter(next)) return next;
  let out = next;
  if (prev.source === 'span' && prev.filters !== next.filters && prev.splitBy === next.splitBy) {
    const left = new Set(next.filters.map(f => canonDim(f.k)));
    for (const f of prev.filters) {
      if (isDrillChip(f) && !left.has(canonDim(f.k))) out = { ...out, splitBy: withDim(out.splitBy, f.k) };
    }
  }
  const toLatency = spanMetricOf(next) === 'latency' && !(prev.source === 'span' && spanMetricOf(prev) === 'latency');
  if (toLatency && !out.filters.some(isKind)) out = { ...out, filters: [...out.filters, ENTRY_FILTER] };
  return out;
}

/** Görünümün okuduğu sorgu: ilk üreten span sorgusu. */
export const dimsTarget = (s: BuilderState): BuilderQuery | undefined =>
  s.queries.find(q => q.source === 'span' && produces(q));

// enterDims — görünüme geçiş. Dokunulmamış sorgu yanıt süresi sorusuna döner;
// kurulmuş ya da kayıtlı sorguya yalnız (boşsa) ilk boyut eklenir.
export function enterDims(s: BuilderState, scope: FilterExpr[] = []): BuilderState {
  const a = dimsTarget(s);
  const out: BuilderState = { ...s, viz: 'dims' };
  if (!a || a.splitBy.length > 0) return out;
  const pristine = JSON.stringify(a) === JSON.stringify(blankQuery(a.letter));
  const q: BuilderQuery = pristine ? { ...a, agg: 'p95', filters: [ENTRY_FILTER] } : a;
  const first = freeDims([], [...scope, ...effectiveFilters(q)])[0];
  return { ...out, queries: s.queries.map(x => (x === a ? { ...q, splitBy: first ? [first] : [] } : x)) };
}

/** Hazır görünüm: sorgu satırının tamamı dolar, seçili servis kalır. */
export function readyState(s: BuilderState, v: ReadyView): BuilderState {
  const scope = dimsTarget(s)?.scope ?? '';
  const q: BuilderQuery = { ...blankQuery('A'), scope, agg: v.agg, filters: v.filters.map(f => ({ ...f })), splitBy: [...v.splitBy] };
  return { ...s, queries: [spanNeedsField(v.agg) ? { ...q, metric: 'duration_ms' } : q], formula: '', viz: 'dims', cmp: undefined };
}

// Grafik, tablonun bağlamıdır: tek sorgu, az çizgi, önceki dönem yok.
export const DIMS_CHART_TOP = 5;
export function dimsChartState(s: BuilderState): BuilderState {
  const a = dimsTarget(s);
  return { ...s, queries: a ? [a] : [], formula: '', cmp: undefined, topN: s.topN ?? DIMS_CHART_TOP };
}

// ── İstek ve yanıt ──────────────────────────────────────────────────────────

export function compareParams(q: BuilderQuery, from: number, to: number, ab?: { a: FilterExpr[]; b: FilterExpr[] } | null): SpansCompareParams {
  const groupBy = q.splitBy.join(',') || undefined;
  const fs = effectiveFilters(q);
  const grouped = hasGroupedFilter(q);
  const filters = !grouped && fs.length ? JSON.stringify(fs) : undefined;
  const filterGroup = grouped ? (encodeFilterGroup(effectiveFilterGroup(q)) || undefined) : undefined;
  const dsl = q.dsl.trim() || undefined;
  const aFilters = ab ? JSON.stringify(ab.a) : undefined;
  const bFilters = ab ? JSON.stringify(ab.b) : undefined;
  return {
    from, to, groupBy, filters, filterGroup, dsl, aFilters, bFilters, rank: ab || !groupBy ? undefined : rankOf(q),
    clusterRule: clusterRuleParam(groupBy, filters, filterGroup, dsl, aFilters, bFilters),
  };
}

// Uzun aralıkta önce son 1 saat okunur (explore-ab S8, karar 5): o bölümün KENDİ
// sonucu, tahmin değil. Kısa aralıkta ek okuma yapılmaz.
const HOUR_NS = 3_600e9;
const HEAD_FROM_NS = 3 * HOUR_NS;
/** Son 1 saatin parametreleri; null = aralık tek seferde okunur. */
export function headParams(p: SpansCompareParams): SpansCompareParams | null {
  return p.to - p.from >= HEAD_FROM_NS ? { ...p, from: p.to - HOUR_NS } : null;
}

export type LatencyAgg = 'avg' | 'p50' | 'p95' | 'p99';
const LATENCY_FIELD: Record<LatencyAgg, 'avgMs' | 'p50Ms' | 'p95Ms' | 'p99Ms'> = {
  avg: 'avgMs', p50: 'p50Ms', p95: 'p95Ms', p99: 'p99Ms',
};
/** Süre sütununun ölçüsü; tabloda karşılığı olmayan süre ölçüsünde p95 + bayrak. */
export function latencyAgg(q: Pick<BuilderQuery, 'agg' | 'metric'>): { agg: LatencyAgg; replaced: boolean } {
  const onDuration = !q.metric || q.metric === 'duration_ms';
  if (onDuration && q.agg in LATENCY_FIELD) return { agg: q.agg as LatencyAgg, replaced: false };
  return { agg: 'p95', replaced: spanNeedsField(q.agg) };
}

// ── Pay ─────────────────────────────────────────────────────────────────────
// Satırın toplamdaki payı, seçili ölçüde: istek, hata ya da toplam süre. Yüzdelik
// ve ortalamanın payı olmaz; orada istek payı yazılır.
export type ShareOf = 'count' | 'errors' | 'duration';
export function shareOf(q: Pick<BuilderQuery, 'agg' | 'metric'>): ShareOf {
  if (spanMetricOf(q) === 'failures') return 'errors';
  return q.agg === 'sum' && spanMetricOf(q) === 'latency' ? 'duration' : 'count';
}
const SHARE_FIELD = { count: 'count', errors: 'errors', duration: 'durationMs' } as const;
/** 0..1; toplam sıfırsa null. */
export function rowShare(a: SpansCompareSide, total: SpansCompareSide, of: ShareOf): number | null {
  const all = total[SHARE_FIELD[of]];
  return all > 0 ? a[SHARE_FIELD[of]] / all : null;
}
/** Sayım ölçülerinde liste de o sayıya göre seçilir: kısa süren yoğun istek düşmesin. */
const rankOf = (q: BuilderQuery): 'count' | 'errors' | undefined => {
  const m = spanMetricOf(q);
  return m === 'requests' ? 'count' : m === 'failures' ? 'errors' : undefined;
};

export interface DimRow {
  id: string;
  values: (string | undefined)[];   // splitBy sırasıyla; undefined = sunucu bu alanı döndürmedi
  latency: number | null;
  low: boolean;                     // "istek az": sıralamada sona, renksiz
  a: SpansCompareSide;
}

// isLow — bu ölçü için kayıt az mı? Sunucu az kayıtta da yüzdelik döndürür;
// eşik (etkin kayıt) burada uygulanır. Ortalama p95 eşiğiyle ölçülür.
export function isLow(a: SpansCompareSide, agg: LatencyAgg, min: SpansCompareResult['minSamples']): boolean {
  return a[LATENCY_FIELD[agg]] == null || a.effective < min[agg === 'avg' ? 'p95' : agg];
}

// dimRows — sunucu `keys`i KANONİK sırada döndürür ve cluster'ın adı değişir:
// değer konumla değil adla alınır.
export function rowValues(res: SpansCompareResult, splitBy: string[]): (key: string[]) => (string | undefined)[] {
  const at = splitBy.map(k => {
    const i = res.keys.indexOf(toClusterRuleKey(k));
    return i >= 0 ? i : res.keys.indexOf(k);
  });
  return key => at.map(i => (i < 0 ? undefined : key[i]));
}

export function dimRows(res: SpansCompareResult, splitBy: string[], agg: LatencyAgg): DimRow[] {
  const values = rowValues(res, splitBy);
  return res.rows.map(r => ({
    id: JSON.stringify(r.key), values: values(r.key), latency: r.a[LATENCY_FIELD[agg]], a: r.a,
    low: isLow(r.a, agg, res.minSamples) || (agg === 'avg' && r.class === 'low'),
  }));
}

export const sideLatency = (a: SpansCompareSide, agg: LatencyAgg): number | null => a[LATENCY_FIELD[agg]];
/** Hata oranı (%); yalnız düzeltilmiş sayılarda gösterilir (karar 7). */
export const errorRate = (a: SpansCompareSide): number | null => (a.count > 0 ? (a.errors / a.count) * 100 : null);

export function dimValue(k: string, v: string | undefined, lang: Lang): string {
  if (v === undefined) return '—';
  if (v !== '') return v;
  return t(canonDim(k) === 'cluster' ? 'exploreP.clusterUnknown' : 'exploreP.dims.empty', lang);
}

// compareErrorText — sunucunun iki dilli hata gövdesi (request() gövdeyi
// "HTTP 413: {json}" metnine gömer). Gövde yoksa ham metin.
export function compareErrorText(e: unknown, lang: Lang): string {
  const raw = e instanceof Error ? e.message : String(e);
  const at = raw.indexOf('{');
  if (at < 0) return readErrorMessage(e, lang, false, true);
  try {
    const b = JSON.parse(raw.slice(at)) as { error?: unknown; errorTr?: unknown };
    const s = lang === 'tr' ? b.errorTr ?? b.error : b.error;
    return typeof s === 'string' && s ? s : readErrorMessage(e, lang, false, true);
  } catch { return readErrorMessage(e, lang, false, true); }
}

// dimsCSV — ekrandaki satırlar + "Diğer". Süre ms, sayılar ham.
export function dimsCSV(res: SpansCompareResult, rows: DimRow[], splitBy: string[], agg: LatencyAgg, lang: Lang): string {
  const { applied } = res.weight;
  const num = (v: number | null) => (v == null || !Number.isFinite(v) ? '' : String(v));
  const cells = (a: SpansCompareSide, latency: number | null, low: boolean) => [
    num(latency), num(a.count), num(a.stored), num(a.errors), ...(applied ? [num(errorRate(a))] : []), low ? '1' : '',
  ];
  const lines: string[] = [];
  if (res.others) lines.push(`# ${rows.length} of ${res.total.groups} combinations; the last row combines the rest`);
  if (!applied) lines.push('# counts are stored spans, not corrected for sampling');
  lines.push([...splitBy.map(csvField), `${agg}_ms`, 'count', 'stored', 'errors', ...(applied ? ['error_rate_pct'] : []), 'low_sample'].join(','));
  for (const r of rows) lines.push([...r.values.map(v => csvField(v ?? '')), ...cells(r.a, r.latency, r.low)].join(','));
  if (res.others) {
    const l = sideLatency(res.others.a, agg);
    const name = csvField(tf('exploreP.dims.others', lang, { n: res.others.groups }));
    lines.push([name, ...splitBy.slice(1).map(() => ''), ...cells(res.others.a, l, isLow(res.others.a, agg, res.minSamples))].join(','));
  }
  return lines.join('\n') + '\n';
}
