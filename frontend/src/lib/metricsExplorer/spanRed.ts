// lib/metricsExplorer/spanRed.ts — Keşif › Trace'lerden: istek, hata oranı ve
// p95'in iki kaynağı. SAF.
//
//   collector — collector'ın span metrics'i: örneklemeden önce sayar, sıradan
//               metriktir (VictoriaMetrics), Sorgu sekmesinde açılır.
//   traces    — Coremetry'nin sakladığı trace'lerden (GET /api/metrics/span-red):
//               trace'ler örnekleniyorsa sayılar da örneklenmiştir.
//
// İkisinde de istek = giriş span'i (server + consumer; lib/entrySpans.ts).
import type { SpanREDLine, SpanREDResult } from '@/lib/types';
import { enumParam, type ParamSpec } from '@/lib/urlParams';
import { compileMxFormula, compileMxQuery, substituteIntervals } from './compile';
import { blankMxFormula, blankMxQuery, defaultMxModel, encodeMx, MX_PARAM, type MxFilter, type MxQuery } from './model';
import { seriesStats } from './result';
import type { TileSeries } from './tiles';

export type RedMeasure = 'rate' | 'error_rate' | 'p95';
export type RedBy = 'service' | 'operation' | 'route';
export type RedSource = 'collector' | 'traces';
export const RED_MEASURES: RedMeasure[] = ['rate', 'error_rate', 'p95'];

export interface SpanRedParams {
  dmeas: RedMeasure;
  dby: 'operation' | 'route';
  /** '' = otomatik: collector ölçüyorsa o, yoksa trace kayıtları. */
  dsrc: '' | RedSource;
}
export const SPAN_RED_URL: ParamSpec<SpanRedParams> = {
  dmeas: enumParam(['rate', 'error_rate', 'p95'] as const, 'rate'),
  dby: enumParam(['operation', 'route'] as const, 'operation'),
  dsrc: enumParam(['', 'collector', 'traces'] as const, ''),
};

/** Collector'ın ölçtüğü histogramın taban adı ve birimi. */
export interface SpanMetricsBase {
  name: string;
  unit: 's' | 'ms';
}

// spanmetrics connector'ının ad boşlukları × süre birimi; ilk bulunan seçilir.
const BASES: SpanMetricsBase[] = ['traces_span_metrics', 'traces_spanmetrics', 'spanmetrics'].flatMap(ns => [
  { name: `${ns}_duration_seconds`, unit: 's' as const },
  { name: `${ns}_duration_milliseconds`, unit: 'ms' as const },
]);
/** `/api/metrics/browse` araması: bütün taban adlarda geçen parça. */
export const SPAN_METRICS_SEARCH = 'span';

export function findSpanMetrics(labels: readonly string[]): SpanMetricsBase | null {
  const have = new Set(labels);
  return BASES.find(b => have.has(b.name)) ?? null;
}

const ENTRY: MxFilter = { k: 'span_kind', op: '=~', v: 'SPAN_KIND_SERVER|SPAN_KIND_CONSUMER' };
const FAILED: MxFilter = { k: 'status_code', op: '=', v: 'STATUS_CODE_ERROR' };
/** Bölünen boyutun collector etiketi. */
export const RED_LABEL: Record<RedBy, string> = { service: 'service_name', operation: 'span_name', route: 'http_route' };

export interface RedScope {
  service: string;
  /** Tek değere inilmiş boyut (karonun kendisi). */
  only?: { by: RedBy; value: string };
}

/** Ölçünün Sorgu sekmesindeki sorguları; hata oranı iki gizli sorgu + formül. */
export function redQueries(base: SpanMetricsBase, measure: RedMeasure, scope: RedScope, by?: RedBy): MxQuery[] {
  const filters: MxFilter[] = [ENTRY];
  if (scope.service) filters.push({ k: 'service_name', op: '=', v: scope.service });
  if (scope.only) filters.push({ k: RED_LABEL[scope.only.by], op: '=', v: scope.only.value });
  if (by === 'route') filters.push({ k: RED_LABEL.route, op: '!=', v: '' });
  const split = by ? [RED_LABEL[by]] : [];
  if (measure === 'p95') {
    return [{ ...blankMxQuery('A'), metric: `${base.name}_bucket`, metricKind: 'histogram', unit: base.unit, filters, fn: 'p95', agg: 'sum', by: split }];
  }
  const all: MxQuery = { ...blankMxQuery('A'), metric: `${base.name}_count`, metricKind: 'counter', filters, fn: 'rate', agg: 'sum', by: split };
  if (measure === 'rate') return [all];
  return [
    { ...all, hidden: true },
    { ...all, id: 'B', hidden: true, filters: [...filters, FAILED] },
    { ...blankMxFormula('F1'), expr: 'B / A * 100', unit: '%' },
  ];
}

/**
 * Karonun sorgu metni. Hiç hata yoksa bölüm boş döner; toplam çizgide bu
 * "veri yok" değil %0'dır, `or` bunu tamamlar (bölünmüş okumada hatasız değer
 * zaten çizilmez).
 */
export function redPromql(base: SpanMetricsBase, measure: RedMeasure, scope: RedScope, stepSec: number, by?: RedBy): string {
  const qs = redQueries(base, measure, scope, by);
  if (measure !== 'error_rate') return substituteIntervals(compileMxQuery(qs[0]), stepSec);
  const f = compileMxFormula(qs[2].expr, qs);
  const text = f.ok ? f.expr : '';
  return substituteIntervals(by ? text : `${text} or ${compileMxQuery(qs[0])} * 0`, stepSec);
}

/** Karo birimi (fmtSmart): istek hızı birimsiz, oran yüzde, süre kaynağın birimi. */
export function redUnit(measure: RedMeasure, duration: 's' | 'ms'): string | undefined {
  return measure === 'p95' ? duration : measure === 'error_rate' ? '%' : undefined;
}

/** Bu okumanın dokunduğu seri adı: ağır mı diye bakılır. */
export function redSeriesName(base: SpanMetricsBase, measure: RedMeasure): string {
  return `${base.name}${measure === 'p95' ? '_bucket' : '_count'}`;
}

/** Collector karosunun Sorgu sekmesindeki adresi (`keep` = taşınan parametreler). */
export function redQuerySearch(keep: URLSearchParams, queries: MxQuery[]): string {
  keep.set(MX_PARAM, encodeMx({ ...defaultMxModel(), queries }));
  return `?${keep.toString()}`;
}

const VALUES: Record<RedMeasure, (l: SpanREDLine) => (number | null)[] | undefined> = {
  rate: l => l.rate, error_rate: l => l.errorRate, p95: l => l.p95Ms,
};

/** Trace çizgisi → karo; ölçülmemiş (toplam p95) → undefined. */
export function redTile(line: SpanREDLine, measure: RedMeasure, times: number[]): TileSeries | undefined {
  const values = VALUES[measure](line);
  if (!values) return undefined;
  const pts = values.flatMap((value, i) => (value === null ? [] : [{ time: times[i], value }]));
  if (measure === 'error_rate') {
    // Oranın ortalaması adımların ortalaması değil: isteği çok olan adım ağır basar.
    let failed = 0, all = 0;
    values.forEach((v, i) => { if (v !== null) { failed += v * line.rate[i]; all += line.rate[i]; } });
    return { value: line.key, values, avg: all > 0 ? failed / all : null, peak: seriesStats(pts).max };
  }
  const { avg, max } = seriesStats(pts);
  return { value: line.key, values, avg, peak: max };
}

/** Bir özet "hiç istek yok" mu: grafikler yerine tek cümle. */
export function redEmpty(r: SpanREDResult): boolean {
  return r.total.calls === 0;
}
