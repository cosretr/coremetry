// nodeTiles — node doluluğu karolarının sırası ve kısa adları: SAF.
import { splitHostDomain } from '@/components/coremetry/hostNameSplit';
import type { ClusterNodeRow } from '@/lib/types';

const notReady = (n: ClusterNodeRow): boolean => n.ready === 'false' || n.ready === 'unknown';
const fullest = (n: ClusterNodeRow): number => Math.max(n.cpuPct ?? -1, n.memPct ?? -1);

/** Önce hazır olmayan, sonra yeni pod almayan (bilerek kapatılmış), sonra en dolu node. */
export function orderNodeTiles(nodes: readonly ClusterNodeRow[]): ClusterNodeRow[] {
  const off = (n: ClusterNodeRow) => (notReady(n) ? 2 : n.unschedulable ? 1 : 0);
  return [...nodes].sort((a, b) => off(b) - off(a) || fullest(b) - fullest(a) || a.node.localeCompare(b.node));
}

/** Node adı → alan adsız hali. Alan adı yalnız bütün karolarda aynıysa ve kısa adlar benzersizse düşer; yoksa null. */
export function shortNodeNames(nodes: readonly ClusterNodeRow[]): ReadonlyMap<string, string> | null {
  const parts = nodes.map(n => splitHostDomain(n.node));
  const domain = parts[0]?.[1];
  if (!domain || parts.some(p => p[1] !== domain) || new Set(parts.map(p => p[0])).size !== nodes.length) return null;
  return new Map(nodes.map((n, i) => [n.node, parts[i][0]]));
}

/** Karonun ipucu: tam ad, hazır değilse ve yeni pod almıyorsa nedeni. */
export const nodeTileFlags = (n: ClusterNodeRow): string[] => [
  ...(notReady(n) ? [n.ready === 'false' ? 'hosts.node.notReady' : 'hosts.node.unknown'] : []),
  ...(n.unschedulable ? ['clusters.node.cordonTitle'] : []),
];
