// hostRows — /hosts satırları: host listesi + tür + pod'ların koştuğu
// sunucular (node). SAF (operatör 2026-12-25: "Podların da sunucularında
// metrikleri olsun").
//
// Node satırı Clusters sayfasının verisidir (/api/clusters/nodes, aynı
// önbellek). Aynı makine iki satır olmaz: host adı TEK cluster'daki bir node
// adına birebir eşitse satırlar birleşir. Benzetme (FQDN / kısa ad) yok; aynı
// ad iki cluster'da node ise hangisi olduğu bilinmez, birleşmez. "Tek" demek için
// BÜTÜN cluster'lar cevap vermiş olmalı (clustersRead): okunamayan cluster'da da
// aynı adlı node olabilir, o zaman host ve node ayrı satır kalır.
import type { ClusterNodeRow, HostAttention, HostAttentionItem, HostKind, HostRow, TimeRange } from '@/lib/types';
import { t, type Lang } from '@/lib/i18n';
import { isPod, rowKinds } from './hostKinds';
import { nodeStatus } from '../clusters/nodeColumns';

export interface HostCluster { id: string; name: string; nodes: readonly ClusterNodeRow[] }

export interface HostServer {
  clusterId: string;
  cluster: string;
  /** Koştuğu node; yok = yalnız cluster biliniyor ya da satır node'un kendisi. */
  node?: string;
  /** Eldeki node ölçüsü (hover kartı; istek yok). */
  nodeRow?: ClusterNodeRow;
}

export interface HostListRow extends HostRow {
  key: string;
  kinds: string[];
  /** Bildirilen işletim sistemi metni, birebir; belirsiz satırda nedeni. */
  osText: string;
  attention: HostAttentionItem[];
  podMatches: number;
  server?: HostServer;
  /** Satırın kendisi olan node (birleşmiş ya da yalnız node). */
  node?: ClusterNodeRow;
  /** Yalnız node olarak bilinen satır: hedefi node sayfası. */
  nodeOnly?: { clusterId: string; row: ClusterNodeRow };
}

/** Node ölçüsü anlıktır; geçmiş aralıkta node satırı gösterilmez. */
export function rangeEndsNow(range: TimeRange, nowMs: number): boolean {
  return range.preset !== 'custom' || !range.toMs || nowMs - range.toMs < 5 * 60_000;
}

/** node-exporter `ip:port`: adı çözülememiş node, kimlik değil. */
const unresolved = (node: string) => /:\d+$/.test(node);

function nodeValues(n: ClusterNodeRow): Pick<HostRow, 'cpuPct' | 'hasCpu' | 'memBytes' | 'memPct' | 'memTotalBytes'> {
  return {
    cpuPct: n.cpuPct ?? 0, hasCpu: n.cpuPct != null,
    memBytes: n.memBytes, memPct: n.memPct ?? 0, memTotalBytes: n.memCapacityBytes,
  };
}

export function buildHostRows({ hosts, attention, kinds, clusters, clustersRead, lang }: {
  hosts: readonly HostRow[];
  attention: readonly HostAttention[];
  kinds: readonly HostKind[];
  clusters: readonly HostCluster[];
  /** Bütün cluster'ların node listesi geldi (düşen ya da bekleyen yok). */
  clustersRead: boolean;
  lang: Lang;
}): HostListRow[] {
  const attBy = new Map(attention.map(a => [a.host, a]));
  const kindBy = new Map(kinds.map(k => [k.host, k]));
  const nodeBy = new Map<string, ClusterNodeRow>();
  const byName = new Map<string, { cluster: HostCluster; row: ClusterNodeRow }[]>();
  for (const c of clusters) {
    for (const n of c.nodes) {
      // Aynı node'un iki exporter'ı iki satır döndürür; ilki yeter.
      if (nodeBy.has(`${c.id}/${n.node}`)) continue;
      nodeBy.set(`${c.id}/${n.node}`, n);
      if (!unresolved(n.node)) byName.set(n.node, [...(byName.get(n.node) ?? []), { cluster: c, row: n }]);
    }
  }
  const done = new Set<string>();
  const out: HostListRow[] = hosts.map(h => {
    const att = attBy.get(h.host);
    const kind = kindBy.get(h.host);
    const podMatches = kind?.podMatches ?? 0;
    const pod = isPod(kind);
    const same = clustersRead && !pod ? byName.get(h.host) ?? [] : [];
    const node = same.length === 1 ? same[0] : undefined;
    if (node) done.add(`${node.cluster.id}/${node.row.node}`);
    let server: HostServer | undefined;
    if (node) server = { clusterId: node.cluster.id, cluster: node.cluster.name, node: node.row.node, nodeRow: node.row };
    else if (kind?.pod) {
      const p = kind.pod;
      server = { clusterId: p.clusterId, cluster: p.cluster, node: p.node, nodeRow: p.node ? nodeBy.get(`${p.clusterId}/${p.node}`) : undefined };
    }
    return {
      ...h,
      // Host düzeyi okuması olmayan host yalnız süreçlerinin toplamını bildirir;
      // makinenin kendi değeri node'dan gelir.
      ...(node && h.memTotalBytes == null ? nodeValues(node.row) : {}),
      key: `host:${h.host}`,
      kinds: rowKinds({ attention: att?.kind, kind, node: node ? { osImage: node.row.osImage } : undefined }, lang),
      osText: pod ? '' : node?.row.osImage || kind?.osText || kind?.osType
        || (kind?.podState === 'unknown' ? t('hoststack.podUnknown', lang) : ''),
      attention: att?.items ?? [],
      podMatches,
      server,
      node: node?.row,
    };
  });
  for (const c of clusters) {
    for (const n of c.nodes) {
      if (done.has(`${c.id}/${n.node}`)) continue;
      done.add(`${c.id}/${n.node}`);
      out.push({
        host: n.node, services: [], up: true, lastSeen: 0, ...nodeValues(n),
        key: `node:${c.id}/${n.node}`,
        kinds: rowKinds({ node: { osImage: n.osImage } }, lang),
        osText: n.osImage ?? '',
        attention: [], podMatches: 0,
        server: { clusterId: c.id, cluster: c.name },
        node: n,
        nodeOnly: { clusterId: c.id, row: n },
      });
    }
  }
  return out;
}

export interface HostStatus {
  /** '' = bilinmiyor. */
  word: string;
  tone?: 'err' | 'warn';
  title?: string;
  /** Sıralama: 0 dikkat ister, 1 bilinmiyor, 2 sağlıklı. */
  rank: 0 | 1 | 2;
}

/** Durum hücresi. Node'un NotReady / baskı / cordon'u host'un "up"ını ezer: metrik gelmesi node'un sağlıklı olduğunu göstermez. */
export function hostStatus(r: Pick<HostListRow, 'up' | 'node' | 'nodeOnly'>, lang: Lang): HostStatus {
  const n = r.node ? nodeStatus(r.node, lang) : undefined;
  const stale = !r.nodeOnly && !r.up;
  if (n?.attention) {
    return { word: n.word, tone: n.tone === 'err' ? 'err' : 'warn', title: [n.title, stale ? 'stale' : ''].filter(Boolean).join(', ') || undefined, rank: 0 };
  }
  if (r.nodeOnly) return { word: n?.word ?? '', title: n?.title, rank: n?.word ? 2 : 1 };
  return stale ? { word: 'stale', tone: 'warn', rank: 0 } : { word: 'up', rank: 2 };
}

/** "Sunucu · küme" sıralaması: node, pod'larının yanında durur. */
export function serverSort(r: HostListRow): string {
  if (!r.server) return '';
  const node = r.nodeOnly ? r.nodeOnly.row.node : r.server.node ?? '';
  return `${r.server.cluster}/${node}`;
}
