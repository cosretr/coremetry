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
import type { ClusterNodeRow, HostAttention, HostAttentionItem, HostKind, HostPodRef, HostRow, TimeRange } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { durationCoarse } from '@/lib/format/duration';
import { isPod, rowKinds } from './hostKinds';
import { nodeUsage, usageOf, type HostUsage } from './hostUsage';

export interface HostCluster { id: string; name: string; nodes: readonly ClusterNodeRow[] }

export interface HostServer {
  clusterId: string;
  cluster: string;
  /** Koştuğu node; yok = yalnız cluster biliniyor ya da satır node'un kendisi. */
  node?: string;
  /** Eldeki node ölçüsü (hover kartı; istek yok). */
  nodeRow?: ClusterNodeRow;
}

/** Süzgecin türü; unk = pod mu sunucu mu bilinmiyor. */
export type HostClass = 'pod' | 'node' | 'server' | 'unk';

export interface HostListRow extends HostRow {
  key: string;
  cls: HostClass;
  usage: HostUsage;
  /** Kesin bilinen pod: /pod sayfasının adresi. */
  pod?: HostPodRef;
  /** Dikkat okuması bu host'u gördü (Windows sunucusu); diskRead = diski de okundu. */
  att?: HostAttention;
  kinds: string[];
  /** Bildirilen işletim sistemi metni, birebir; bilinmiyorsa ''. */
  osText: string;
  /** "Tür" hücresinin ipucu: işletim sistemi ya da neden belli olmadığı. */
  kindTitle: string;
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

/** Pod → node → (belirsiz) → sunucu. "belirsiz" pod da olabilir: sunucu diye yazılmaz. */
function classOf(pod: boolean, node: boolean, kind: HostKind | undefined, windows: boolean, kinds: readonly string[], hostLevel: boolean, kindsRead: boolean): HostClass {
  if (pod) return 'pod';
  if (node) return 'node';
  if (windows) return 'server';
  if (!kindsRead || kind?.podState === 'unknown') return 'unk';
  return kinds.length > 0 || kind?.osType || hostLevel ? 'server' : 'unk';
}

export function buildHostRows({ hosts, attention, kinds, clusters, clustersRead, kindsRead, lang }: {
  hosts: readonly HostRow[];
  attention: readonly HostAttention[];
  kinds: readonly HostKind[];
  clusters: readonly HostCluster[];
  /** Bütün cluster'ların node listesi geldi (düşen ya da bekleyen yok). */
  clustersRead: boolean;
  /** Tür okuması geldi. Gelmediyse türü bilinmeyen satır sunucu sayılmaz. */
  kindsRead: boolean;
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
    const labels = rowKinds({ attention: att?.kind, kind, node: node ? { osImage: node.row.osImage } : undefined }, lang);
    const cls = classOf(pod, !!node, kind, !!att?.kind, labels, !!h.hostLevel, kindsRead);
    const osText = pod ? '' : node?.row.osImage || kind?.osText || kind?.osType || '';
    return {
      ...h,
      key: `host:${h.host}`,
      cls,
      usage: usageOf(h, pod, node?.row),
      kinds: labels,
      osText,
      kindTitle: osText || (cls !== 'unk' ? '' : t(!kindsRead ? 'hosts.kind.unread' : kind?.podState === 'unknown' ? 'hoststack.podUnknown' : 'hosts.kind.unk.title', lang)),
      attention: att?.items ?? [],
      att,
      podMatches,
      pod: kind?.pod,
      server,
      node: node?.row,
    };
  });
  for (const c of clusters) {
    for (const n of c.nodes) {
      if (done.has(`${c.id}/${n.node}`)) continue;
      done.add(`${c.id}/${n.node}`);
      out.push({
        host: n.node, services: [], up: true, lastSeen: 0,
        cpuPct: n.cpuPct ?? 0, hasCpu: n.cpuPct != null, memBytes: n.memBytes, memPct: n.memPct ?? 0, memTotalBytes: n.memCapacityBytes,
        key: `node:${c.id}/${n.node}`,
        cls: 'node',
        usage: nodeUsage(n),
        kinds: rowKinds({ node: { osImage: n.osImage } }, lang),
        osText: n.osImage ?? '',
        kindTitle: n.osImage ?? '',
        attention: [], podMatches: 0,
        server: { clusterId: c.id, cluster: c.name },
        node: n,
        nodeOnly: { clusterId: c.id, row: n },
      });
    }
  }
  return out;
}

/** Son verinin yaşı (sn), pencere sonuna göre. */
export const lastAge = (r: Pick<HostRow, 'lastSeen'>, toNs: number): number => Math.max(0, (toNs - r.lastSeen) / 1e9);

/** Susmuş host: aralıkta görüldü, veri kesildi. Yalnız node olarak bilinen satırın son görülmesi yoktur. */
export const isSilent = (r: Pick<HostListRow, 'up' | 'nodeOnly'>): boolean => !r.nodeOnly && !r.up;

export interface HostStatus {
  /** '' = bilinmiyor. */
  word: string;
  tone?: 'err' | 'warn';
  title?: string;
  /** Sıralama: 0 dikkat ister, 1 bilinmiyor, 2 sağlıklı. */
  rank: 0 | 1 | 2;
}

const PRESSURE: readonly (readonly [string, string])[] = [
  ['MemoryPressure', 'hosts.node.memPressure'], ['DiskPressure', 'hosts.node.diskPressure'], ['PIDPressure', 'hosts.node.pidPressure'],
];

/** Node'un kendi durumu: tek sözcük + dikkat notları. Aynı kural "Durum" ve "Dikkat"te. */
export function nodeIssues(n: Pick<ClusterNodeRow, 'ready' | 'pressure' | 'unschedulable'>, lang: Lang): { text: string; tone: 'err' | 'warn' }[] {
  const out: { text: string; tone: 'err' | 'warn' }[] = [];
  if (n.ready === 'false') out.push({ text: t('hosts.node.notReady', lang), tone: 'err' });
  if (n.ready === 'unknown') out.push({ text: t('hosts.node.unknown', lang), tone: 'warn' });
  for (const [k, key] of PRESSURE) if (n.pressure?.includes(k)) out.push({ text: t(key, lang), tone: 'warn' });
  if (n.unschedulable) out.push({ text: t('hosts.node.cordon', lang), tone: 'warn' });
  return out;
}

/** Durum hücresi. Node'un hazır olmaması / baskı / cordon host'un "ayakta"sını ezer: metrik gelmesi node'un sağlıklı olduğunu göstermez. */
export function hostStatus(r: Pick<HostListRow, 'up' | 'lastSeen' | 'node' | 'nodeOnly'>, toNs: number, lang: Lang): HostStatus {
  const silent = isSilent(r);
  const since = r.lastSeen > 0 ? durationCoarse(lastAge(r, toNs), lang) : '';
  const silentWord = since ? tf('hosts.st.silent', lang, { since }) : t('hosts.st.silent0', lang);
  const issues = r.node ? nodeIssues(r.node, lang) : [];
  if (issues.length) {
    return { word: issues[0].text, tone: issues[0].tone, title: [...issues.map(i => i.text), ...(silent ? [silentWord] : [])].join(', '), rank: 0 };
  }
  if (silent) return { word: silentWord, tone: 'warn', rank: 0 };
  if (r.nodeOnly) return r.node?.ready === 'true' ? { word: t('hosts.st.ready', lang), rank: 2 } : { word: '', title: t('hosts.st.noReady', lang), rank: 1 };
  return { word: since ? tf('hosts.st.up', lang, { since }) : t('hosts.st.up0', lang), rank: 2 };
}

/** "Nerede" sıralaması: node, pod'larının yanında durur. */
export function serverSort(r: HostListRow): string {
  if (!r.server) return '';
  const node = r.nodeOnly ? r.nodeOnly.row.node : r.server.node ?? '';
  return `${r.server.cluster}/${node}`;
}
