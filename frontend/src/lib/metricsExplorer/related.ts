// lib/metricsExplorer/related — bir metriğin yakınındaki metrikler. SAF.
import type { MetricsBrowseRow } from '@/lib/types';
import { histogramBase } from './compile';
import { type Jump, roseWith } from './jump';

const words = (name: string) => histogramBase(name).split(/[_.:]/);

/** Adın ilk parçası; sunucudaki metricFamilyOf'un aynısı. */
export function familyOf(name: string): string {
  return /^[^_.:]+/.exec(name)?.[0] ?? name;
}

/** Adının başı bu metriğe en çok benzeyenler önce; metriğin kendisi çıkar. */
export function nearest(rows: MetricsBrowseRow[], metric: string, max: number): MetricsBrowseRow[] {
  const own = words(metric);
  const shared = (r: MetricsBrowseRow) => {
    const w = words(r.name);
    let n = 0;
    while (n < own.length && own[n] === w[n]) n++;
    return n;
  };
  return rows.filter(r => histogramBase(r.name) !== histogramBase(metric))
    .map(r => ({ r, n: shared(r) })).sort((a, b) => b.n - a.n || a.r.label.localeCompare(b.r.label))
    .slice(0, max).map(x => x.r);
}

/** Sıçramayla aynı anda artanlar, en çok artan önce. */
export function roseTogether<T extends { values?: (number | null)[] }>(tiles: T[], jump: Jump | null): (T & { times: number })[] {
  if (!jump) return [];
  return tiles.flatMap(x => {
    const times = x.values ? roseWith(x.values, jump) : null;
    return times === null ? [] : [{ ...x, times }];
  }).sort((a, b) => b.times - a.times);
}
