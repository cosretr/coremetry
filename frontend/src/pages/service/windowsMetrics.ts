// windowsMetrics — Windows sunucusundaki servisin Metrics sekmesi: SAF yardımcılar
// (docs/frontend/mockups/windows-servis-metrikleri.html).
import type { HostDetail, HostStack, IISPool, SpanMetricSeries } from '@/lib/types';
import { hostTrendSeries, seriesList } from '@/pages/host/hostPage';
import { iisServiceOf, siteSeries } from '@/pages/host/hostStackView';
import { currentSum, hasData } from '@/pages/host/serverPage';

/** Aynı anda okunan sunucu tavanı: sunucu başına iki istek (stack + detail). */
export const SERVERS_READ_MAX = 5;
/** Sunucu ölçümleri backend'de son 6 saate kırpılır (chstore.ClampHostWindow). */
const HOST_WINDOW_NS = 6 * 3600e9;

export const hostWindowClipped = (w: { from: number; to: number }): boolean => w.to - w.from > HOST_WINDOW_NS;

/** Seçim listede yoksa "Hepsi"; süzülmüş gibi gösterilmez. */
export function shownServers(hosts: readonly string[], wanted: string): { selected: string; shown: string[] } {
  const selected = hosts.length > 1 && hosts.includes(wanted) ? wanted : '';
  return { selected, shown: selected ? [selected] : hosts.slice(0, SERVERS_READ_MAX) };
}

/** Bir sunucunun okuması: undefined = okunuyor, null = okunamadı. */
export interface ServerRead<T> { host: string; data: T | undefined | null }

export interface ServiceIIS {
  pools: { host: string; pool: IISPool }[];
  connections: SpanMetricSeries[];
  rejected: SpanMetricSeries[];
  waiting: SpanMetricSeries[];
  connectionsNow: number | null;
  queue: number | null;
  /** Aralıkta aynı anda en çok bekleyen istek (sunucuların toplamı) ve zamanı; hiç beklemediyse null. */
  queuePeak: { value: number; time: number } | null;
  /** Penceredeki toplam. */
  rejectedTotal: number | null;
  /** IIS ölçümü okunamayan sunucular. */
  unread: string[];
}

const sum = (v: readonly (number | null)[]): number | null => {
  const known = v.filter(x => x != null);
  return known.length ? known.reduce((a, b) => a + b, 0) : null;
};

/** Serilerin aynı andaki toplamının en yükseği. */
function peakSum(series: readonly SpanMetricSeries[]): { value: number; time: number } | null {
  const at = new Map<number, number>();
  for (const s of series) for (const p of s.points) at.set(p.time, (at.get(p.time) ?? 0) + p.value);
  let best: { value: number; time: number } | null = null;
  for (const [time, value] of at) if (value > (best?.value ?? 0)) best = { value, time };
  return best;
}

/** Çizgi adı: sunucu; bir sunucuda birden çok site / havuz eşlenirse adı da yazılır. */
function labelled(host: string, names: readonly string[], series: readonly SpanMetricSeries[]): SpanMetricSeries[] {
  return names.flatMap(n => siteSeries(series, n).map(x => ({ ...x, groupKey: [names.length > 1 ? `${host} · ${n}` : host] })));
}

/** Yalnız BU servise eşlenen havuz ve siteler; hiçbiri yoksa ve hepsi okunduysa null. */
export function serviceIIS(service: string, reads: readonly ServerRead<HostStack>[], toNs: number): ServiceIIS | null {
  const own = (name: string) => iisServiceOf(name, [service]) !== undefined;
  const pools: ServiceIIS['pools'] = [];
  const connections: SpanMetricSeries[] = [];
  const rejected: SpanMetricSeries[] = [];
  const waiting: SpanMetricSeries[] = [];
  const unread: string[] = [];
  let matched = false;
  for (const { host, data } of reads) {
    if (data === null || data?.failed?.includes('iis')) unread.push(host);
    const iis = data?.iis;
    if (!iis) continue;
    const mine = iis.pools.filter(p => own(p.name));
    const sites = iis.sites.map(s => s.name).filter(own);
    if (!mine.length && !sites.length) continue;
    matched = true;
    pools.push(...mine.map(pool => ({ host, pool })));
    connections.push(...labelled(host, sites, iis.connections));
    rejected.push(...labelled(host, mine.map(p => p.name), iis.rejectedPerMin));
    waiting.push(...labelled(host, mine.map(p => p.name), iis.queue ?? []));
  }
  if (!matched && !unread.length) return null;
  return {
    pools, connections, rejected, waiting, unread,
    connectionsNow: currentSum(connections, toNs),
    queue: sum(pools.map(p => p.pool.queue)),
    queuePeak: peakSum(waiting),
    rejectedTotal: sum(pools.map(p => p.pool.rejected)),
  };
}

const POOL_ORDER: readonly IISPool['state'][] = ['stopped', 'stopping', 'starting', 'unknown', 'idle', 'running'];

/** En kötü havuz durumu ve o durumdaki sunucular (hepsi aynıysa `same`). */
export function worstPool(pools: ServiceIIS['pools']): { state: IISPool['state']; hosts: string[]; same: boolean } | null {
  const state = POOL_ORDER.find(s => pools.some(p => p.pool.state === s));
  if (!state) return null;
  const at = pools.filter(p => p.pool.state === state);
  return { state, hosts: [...new Set(at.map(p => p.host))], same: at.length === pools.length };
}

export interface ServerCharts {
  cpu: SpanMetricSeries[];
  memory: SpanMetricSeries[];
  disk: SpanMetricSeries[];
  /** Bütün sunucularda aynıysa toplam bellek. */
  totalMem: number | undefined;
  unread: string[];
  /** Okundu ama hiç ölçüm yok. */
  silent: string[];
}

const lastValue = (s: SpanMetricSeries) => s.points[s.points.length - 1]?.value ?? -1;

/** Sunucu başına CPU / bellek; disk tek sunucuda bütün diskler, çok sunucuda her birinin en dolusu.
 *  Sunucu toplamı ölçülmüyorsa (yalnız süreçler) çizgi adı bunu söyler. */
export function serverCharts(stacks: readonly ServerRead<HostStack>[], details: readonly ServerRead<HostDetail>[], processLabel: string): ServerCharts {
  const cpu: SpanMetricSeries[] = [];
  const memory: SpanMetricSeries[] = [];
  const disk: SpanMetricSeries[] = [];
  const unread: string[] = [];
  const silent: string[] = [];
  const totals: (number | undefined)[] = [];
  stacks.forEach(({ host, data: stack }, i) => {
    const detail = details[i]?.data;
    const trend = detail?.trend ?? [];
    const name = detail?.trendSource === 'process' ? `${host} · ${processLabel}` : host;
    const c = seriesList(hostTrendSeries(trend, 'cpuPct', name));
    const m = seriesList(hostTrendSeries(trend, 'memBytes', name));
    const full = (stack?.diskUsed ?? []).filter(d => d.points.length > 0).sort((a, b) => lastValue(b) - lastValue(a));
    const d = (stacks.length > 1 ? full.slice(0, 1) : full).map(x => ({ ...x, groupKey: [`${host} · ${x.groupKey[0] ?? ''}`] }));
    cpu.push(...c);
    memory.push(...m);
    disk.push(...d);
    totals.push(detail?.now?.memTotalBytes);
    if (stack === null || detail === null || stack?.failed?.includes('disks') || detail?.failed?.length) unread.push(host);
    else if (stack && detail && !hasData([...c, ...m, ...d])) silent.push(host);
  });
  const same = totals.length > 0 && totals.every(x => x === totals[0]);
  return { cpu, memory, disk, totalMem: same ? totals[0] : undefined, unread, silent };
}
