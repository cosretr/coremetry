// hostList — /hosts listesinin süzgeci, sayıları, sırası ve URL'si: SAF
// (Host'lar planı dilim 4, operatör onayı 2026-12-25). Süzgeç tamamen
// tarayıcıda çalışır; ek istek yok.
import { sortRows, type DataTableColumn, type SortState } from '@/lib/dataTable';
import { boolParam, enumParam } from '@/lib/urlParams';
import { urlSpec, zParam, zText } from '@/lib/urlSchema';
import { isSilent, type HostClass, type HostListRow } from './hostRows';
import type { RowAttention } from './hostListAttention';

export type KindFilter = HostClass | '';
export const HOST_CLASSES: readonly HostClass[] = ['pod', 'node', 'server', 'unk'];

export interface HostFilter { q: string; kind: KindFilter; att: boolean; silent: boolean; cluster: string }

export const HOSTS_URL_SPEC = urlSpec<HostFilter>({
  q: zParam(zText(200), ''),
  kind: enumParam<KindFilter>(['', ...HOST_CLASSES], ''),
  att: boolParam(false),
  silent: boolParam(false),
  cluster: zParam(zText(200), ''),
});

export const NO_FILTER: HostFilter = { q: '', kind: '', att: false, silent: false, cluster: '' };
/** Açık süzgeç sayısı (arama hariç: dar ekranda o hep görünür). */
export const activeFilters = (f: HostFilter): number => [f.kind, f.att, f.silent, f.cluster].filter(Boolean).length;

type Att = ReadonlyMap<string, RowAttention>;
export const needsAttention = (r: HostListRow, att: Att): boolean => (att.get(r.key)?.notes.length ?? 0) > 0;

const haystack = (r: HostListRow): string =>
  [r.host, ...r.services, r.server?.node, r.server?.cluster, r.pod?.namespace, r.pod?.name, r.zone, ...r.kinds, r.osText].join(' ').toLowerCase();

type Facet = 'kind' | 'att' | 'silent' | 'cluster';

function hit(r: HostListRow, f: HostFilter, words: readonly string[], att: Att, skip?: Facet): boolean {
  if (skip !== 'kind' && f.kind && r.cls !== f.kind) return false;
  if (skip !== 'att' && f.att && !needsAttention(r, att)) return false;
  if (skip !== 'silent' && f.silent && !isSilent(r)) return false;
  if (skip !== 'cluster' && f.cluster && r.server?.cluster !== f.cluster) return false;
  if (!words.length) return true;
  const h = haystack(r);
  return words.every(w => h.includes(w));
}

const wordsOf = (q: string) => q.toLowerCase().split(/\s+/).filter(Boolean);

/** Her kelime bir yerde geçmeli: "shop worker-07" = o node'daki shop pod'ları. */
export function filterHosts(rows: readonly HostListRow[], f: HostFilter, att: Att): HostListRow[] {
  const words = wordsOf(f.q);
  return rows.filter(r => hit(r, f, words, att));
}

export interface HostFacets { all: number; kind: Record<HostClass, number>; att: number; silent: number; clusters: string[] }

/** Düğmelerdeki sayılar: kendi süzgeci hariç öteki süzgeçler uygulanmış hali. */
export function hostFacets(rows: readonly HostListRow[], f: HostFilter, att: Att, sources: readonly string[]): HostFacets {
  const words = wordsOf(f.q);
  const out: HostFacets = { all: 0, kind: { pod: 0, node: 0, server: 0, unk: 0 }, att: 0, silent: 0, clusters: [] };
  const clusters = new Set([...sources, ...(f.cluster ? [f.cluster] : [])]);
  for (const r of rows) {
    if (hit(r, f, words, att, 'kind')) { out.all++; out.kind[r.cls]++; }
    if (needsAttention(r, att) && hit(r, f, words, att, 'att')) out.att++;
    if (isSilent(r) && hit(r, f, words, att, 'silent')) out.silent++;
    if (r.server?.cluster) clusters.add(r.server.cluster);
  }
  out.clusters = [...clusters].sort();
  return out;
}

/** Gösterilen CPU; susmuş satırda eski değer sıralamaya girmez. */
export const cpuSort = (r: HostListRow): number | null => (isSilent(r) && !r.node ? null : r.usage.cpuPct);

/** Bellek üç küme: yüzdesi olan, yalnız miktarı olan, hiçbiri. Yön kümelerin sırasını değiştirmez. */
function memGroup(r: HostListRow): { g: 0 | 1 | 2; v: number } {
  if (isSilent(r) && !r.node) return { g: 2, v: 0 };
  if (r.usage.memPct != null) return { g: 0, v: r.usage.memPct };
  if (r.usage.memUsed != null) return { g: 1, v: r.usage.memUsed };
  return { g: 2, v: 0 };
}

/** Önce CPU (varsayılan sıranın ikinci anahtarı), sonra seçilen kolon; ikisi de kararlı. */
export function sortHosts(rows: readonly HostListRow[], columns: DataTableColumn<HostListRow>[], sort: SortState): HostListRow[] {
  const base = [...rows].sort((a, b) => (cpuSort(b) ?? -1) - (cpuSort(a) ?? -1) || a.host.localeCompare(b.host));
  if (sort.id !== 'memPct') return sortRows(base, columns.find(c => c.id === sort.id), sort.dir);
  const mul = sort.dir === 'asc' ? 1 : -1;
  return base
    .map(r => ({ r, ...memGroup(r) }))
    .sort((a, b) => a.g - b.g || (a.v - b.v) * mul)
    .map(x => x.r);
}

/**
 * Satırlar ilk tam çizimden sonra kendiliğinden yer değiştirmez: eldeki
 * sıra korunur, yeni satır sona eklenir. changed = canlı sıra artık farklı.
 */
export function holdOrder(live: readonly HostListRow[], keys: readonly string[]): { rows: HostListRow[]; changed: boolean } {
  const by = new Map(live.map(r => [r.key, r]));
  const rows = keys.flatMap(k => { const r = by.get(k); return r ? [r] : []; });
  const known = new Set(keys);
  rows.push(...live.filter(r => !known.has(r.key)));
  return { rows, changed: rows.some((r, i) => r.key !== live[i].key) };
}
