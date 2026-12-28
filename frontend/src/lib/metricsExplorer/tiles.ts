// lib/metricsExplorer/tiles.ts — küçük grafiklerin (Keşif › Grafikler ve
// Sorgu › Kırılım) sorgusu, penceresi ve değerleri. SAF.
import { stepForPoints } from '@/lib/chartStep';
import type { SpanMetricSeries } from '@/lib/types';
import { compileMxQuery, labelsOf, substituteIntervals } from './compile';
import { blankMxQuery, defaultAggFor, kindOf, withMetric, type MxFilter, type MxKind, type MxQuery } from './model';
import { queryUnit } from './run';
import { seriesStats } from './result';

/** 240 px'lik karoya 4 px'te bir nokta. */
export const TILE_POINTS = 60;
/** Kırılımda çizilen değer sayısı (sunucunun izinli seri sınırlarından). */
export const BREAKDOWN_LIMIT = 20;
/**
 * isHeavy — kendiliğinden çizilmeyecek kadar çok okuyan karo. Ölçüm (tek
 * düğümlü VM v1.110, 4 çekirdek, dakikada bir örnek): 100 bin seri × 1 saat
 * ~0,25 sn; süre seri ve saatle orantılı. Sınır karo başına ~1 sn.
 */
export function isHeavy(series: number, rangeSec: number): boolean {
  return series >= 100_000 || series * (rangeSec / 3600) >= 500_000;
}

export interface TileWindow {
  /** unix ns, adıma yuvarlı. */
  from: number;
  to: number;
  stepSec: number;
}

/**
 * tileWindow — uçlar adımın katına iner. Aralık yenileme saatiyle her an
 * kayar; yuvarlanmasa bütün karolar her tikte yeniden sorgulanırdı. Yarım
 * kalan son dilim de böylece çizilmez.
 */
export function tileWindow(from: number, to: number): TileWindow {
  const stepSec = stepForPoints((to - from) / 1e9, TILE_POINTS);
  const floor = (ns: number) => Math.floor(ns / 1e9 / stepSec) * stepSec * 1e9;
  return { from: floor(from), to: floor(to), stepSec };
}

/** Metriğin türüne göre tek çizgilik sorgusu; servis seçiliyse süzgeciyle. */
export function tileQuery(m: { name: string; kind: MxKind; estimated: boolean; unit?: string }, service: string): MxQuery {
  const q = withMetric(blankMxQuery('A'), m.name, m.estimated ? undefined : m.kind, m.unit || undefined);
  return service ? { ...q, filters: [{ k: 'service_name', op: '=', v: service }] } : q;
}

/** Sorgunun aynısı, seçilen etikete bölünmüş. */
export function breakdownQuery(q: MxQuery, label: string): MxQuery {
  const kind = q.metricKind ?? kindOf(q.metric).kind;
  return { ...q, by: [label], agg: q.agg === 'none' ? defaultAggFor(kind) : q.agg };
}

export function tileRequest(q: MxQuery, w: TileWindow): { query: string; unit?: string } {
  return { query: substituteIntervals(compileMxQuery(q), w.stepSec), unit: queryUnit(q) };
}

export interface TileSeries {
  /** Kırılım değeri; bölünmemiş grafikte ''. */
  value: string;
  values: (number | null)[];
  avg: number | null;
  peak: number | null;
}

/** Pencerenin bütün adımları, unix ns. */
export function tileTimes(w: TileWindow): number[] {
  const out: number[] = [];
  for (let t = w.from; t <= w.to; t += w.stepSec * 1e9) out.push(t);
  return out;
}

/** Seriyi ortak zaman adımlarına oturtur; boş adım null (çizgi kesilir). */
export function tileSeries(series: SpanMetricSeries[], w: TileWindow, label = ''): TileSeries[] {
  const times = tileTimes(w);
  const at = new Map(times.map((t, i) => [Math.round(t / 1e9), i]));
  return series.map(s => {
    const values: (number | null)[] = new Array<number | null>(times.length).fill(null);
    for (const p of s.points) {
      const i = at.get(Math.round(p.time / 1e9));
      if (i !== undefined && Number.isFinite(p.value)) values[i] = p.value;
    }
    const { avg, max } = seriesStats(s.points);
    return { value: label ? labelsOf(s.groupKey)[label] ?? '' : '', values, avg, peak: max };
  });
}

/** Ortak tavan; eksiye inen değer varsa ortak ölçek yok (taban 0 onu keserdi). */
export function sharedMax(tiles: TileSeries[]): number | undefined {
  let top = 0;
  for (const t of tiles) {
    for (const v of t.values) {
      if (v === null) continue;
      if (v < 0) return undefined;
      if (v > top) top = v;
    }
  }
  return top || undefined;
}

/** Kırılımdan süzgeç: `=` etiketin eski süzgeçlerinin yerine geçer, `!=` birikir. */
export function withValueFilter(filters: MxFilter[], k: string, v: string, op: '=' | '!='): MxFilter[] {
  const next: MxFilter = { k, op, v };
  if (op === '=') return [...filters.filter(f => f.k !== k), next];
  return filters.some(f => f.k === k && f.op === op && f.v === v) ? filters : [...filters, next];
}

// Kırılımda işe yaramayan etiketler: histogramın kovaları ve seri kimliği.
const NEVER = new Set(['__name__', 'le', 'vmrange', 'quantile']);
const FIRST = ['k8s_cluster_name', 'cluster', 'service_name', 'http_route', 'http_request_method', 'http_response_status_code',
  'rpc_method', 'messaging_destination_name', 'topic', 'db_system', 'k8s_namespace_name', 'deployment_environment', 'area', 'state'];

/**
 * breakdownLabels — öneri sırası: cluster etiketi, bilinen etiketler, kalanı ada
 * göre; tek değerli olduğu bilinenler sonda. `=` ile süzülmüş ya da sayfa
 * kapsamının sabitlediği etiket çıkar: onda tek değer kalmıştır.
 */
export function breakdownLabels(labels: { name: string; valueCount?: number }[], filters: MxFilter[], scopeLabel?: string, scoped = false): string[] {
  const fixed = new Set(filters.filter(f => f.op === '=').map(f => f.k));
  if (scoped && scopeLabel) fixed.add(scopeLabel);
  const order = scopeLabel ? [scopeLabel, ...FIRST] : FIRST;
  const rank = (l: { name: string; valueCount?: number }) => {
    const i = order.indexOf(l.name);
    return (l.valueCount === 1 ? 1000 : 0) + (i < 0 ? 500 : i);
  };
  return labels.filter(l => !NEVER.has(l.name) && !fixed.has(l.name))
    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name)).map(l => l.name);
}
