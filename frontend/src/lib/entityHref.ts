// entityHref — v0.10.135 (DETAY SAYFALARI ortak kural). Her entity adı DOĞRU
// entity'ye götürür (id cluster'ı taşır: aynı pod adı iki cluster'da iki ayrı
// link) ve bağlamı korur (range + at). Pod → /pod (mevcut sayfa, entity
// paneliyle), cluster → /clusters, diğerleri → /entity (host dahil: host
// birinci sınıf entity, kendi sayfası /entity?id=host:<ad> — operatör
// 2026-12-16; /hosts çekmecesi kalktı). Saf; vitest'li.
import type { EntityRecord, TimeRange } from './types';
import { windowRangeParam } from './urlState';
import { podDetailPath } from '@/pages/service/podDetailPath';
import { externalHostHref } from '@/pages/external/externalHostHref';
import { clusterNamespaceHref } from '@/pages/clusters/clusterSearch';

export type EntityLinkRecord = Pick<EntityRecord, 'type' | 'id' | 'name' | 'clusterId'> & { namespace?: string };

export interface EntityHrefOpts {
  range?: TimeRange | { fromNs: number; toNs: number } | string | null;
  /** ms epoch — tarihsel bağlam (trace zamanı); hedef sayfa o an geçerli kaydı çözer. */
  at?: number;
  /** Remote Cluster adı — /pod ve /clusters isim de kabul eder (ClusterByRef); yoksa id. */
  clusterName?: string;
  /** Pod linki için servis bağlamı: /pod geri-linki + servis-kapsamlı RED (inceleme, v0.10.136). */
  service?: string;
}

function encRange(r: EntityHrefOpts['range']): string | undefined {
  if (!r) return undefined;
  return typeof r === 'string' ? r : windowRangeParam(r);
}

export function entityHref(rec: EntityLinkRecord, opts: EntityHrefOpts = {}): string {
  const range = encRange(opts.range);
  if (rec.type === 'pod') {
    return podDetailPath({ pod: rec.name, cluster: opts.clusterName || rec.clusterId, namespace: rec.namespace, service: opts.service, range, at: opts.at });
  }
  // 2026-12-20 — dış host (`ext:<host>`) kendi tam sayfasına; kimlik kayıttan
  // (ad = topoloji düğümünün öneksiz hâli). Genel kayıt görünümü
  // (/entity?id=ext:…) o sayfanın başlığından açılır.
  if (rec.type === 'external' && rec.name) {
    return externalHostHref(rec.name, { range });
  }
  const q = new URLSearchParams();
  if (rec.type === 'cluster') {
    q.set('cluster', rec.name);
    if (range) q.set('range', range);
    return `/clusters?${q.toString()}`;
  }
  q.set('id', rec.id);
  if (opts.at) q.set('at', String(opts.at));
  if (range) q.set('range', range);
  return `/entity?${q.toString()}`;
}

/** Cluster sayfası; `cluster` = Remote Cluster adı, kimliği ya da span cluster değeri (sunucu ClusterByRef). */
export function clusterHref(cluster: string, range?: EntityHrefOpts['range']): string {
  return entityHref({ type: 'cluster', id: cluster, name: cluster, clusterId: cluster }, { range });
}

/** v0.10.2693 — namespace'in tek sayfası: cluster detayının namespace görünümü. */
export function namespaceHref(cluster: string, namespace: string, range?: EntityHrefOpts['range']): string {
  const enc = encRange(range);
  return clusterNamespaceHref(new URLSearchParams(enc ? { range: enc } : {}), cluster, namespace);
}

/** Node sayfası. Ad çözülememiş satır (node-exporter `ip:port`) envanterde yok: null → düz metin. */
export function nodeHref(clusterId: string | undefined, node: string, range?: EntityHrefOpts['range']): string | null {
  if (!clusterId || !node || /:\d+$/.test(node)) return null;
  return entityHref({ type: 'node', id: `node:${clusterId}/${node}`, name: node, clusterId }, { range });
}

export type EntityLiveness = 'live' | 'stale' | 'gone';

/** Ömür kapalı → gone (artık mevcut değil); açık ama son senkronda görülmedi → stale. */
export function entityLiveness(rec: Pick<EntityRecord, 'validTo' | 'stale'>): EntityLiveness {
  if (rec.validTo) return 'gone';
  if (rec.stale) return 'stale';
  return 'live';
}
