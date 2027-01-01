import type { ClusterPodRow, ServicePodRow } from '@/lib/types';

// podsMerge — v0.10.720 (servis sekmeleri etüdü, Pods dilimi; mockup 3b03fe22
// Pods şerh 1; operatör onayı 2026-09-13). Entity katmanı (span'lerin
// gördüğü pod'lar, entity_seen_5m) ∪ Thanos envanteri (kube-state/cAdvisor)
// TEK satır kümesi: aynı pod iki kaynakta da varsa alanlar birleşir, tek
// kaynakta varsa kaynağı satırda ilan edilir. SAF; vitest'li.
//
// Anahtar: cluster ADI + namespace + pod (2027-01-02: aynı cluster'da iki
// namespace'te aynı adlı StatefulSet pod'u tek satıra iniyordu). Namespace'i
// boş satır yalnız o ad cluster'da TEK namespace'te görülüyorsa oraya sayılır
// (sunucudaki matchThanosPod kuralı); birden çoksa ayrı kalır. Entity satırı clusterId taşır → Remote
// Cluster adı (nameOf) Thanos'un cluster adıyla aynı kayıt defterinden gelir
// (ClusterByRef); eşlenmemiş cluster'da span'in ham cluster değeri kullanılır
// (o zaman Thanos ile birleşmez, satır "entity" olarak kalır — dürüst).
//
// Dürüstlük: entity satırında Thanos durumu yoksa (statusKnown=false) faz /
// restart / CPU "bilinmiyor" (0 değil); Thanos satırında span yoksa spans
// "—" (entity katmanı görmedi), 0 değil.

export type PodSource = 'entity' | 'thanos' | 'both';

export interface PodWorkload { id: string; clusterId: string; namespace: string; kind: string; name: string }

export interface MergedPodRow {
  key: string;
  pod: string;
  cluster: string;
  clusterId?: string;
  namespace: string;
  node?: string;
  workload: PodWorkload | null;
  phase?: string;
  statusKnown: boolean;
  restarts?: number;
  restartsUnknown: boolean;
  lastTermReason?: string;
  cpuCores?: number;
  memBytes?: number;
  netInBps?: number;
  netOutBps?: number;
  spans?: number;
  errors?: number;
  p50Ms?: number;
  p95Ms?: number;
  p99Ms?: number;
  lastSeen?: string;
  source: PodSource;
  entity?: ServicePodRow;
  thanos?: ClusterPodRow;
}

const WL_RE = /^wl:([^/]+)\/([^/]+)\/([^/]+)\/(.+)$/;

/** `wl:<clusterId>/<ns>/<kind>/<name>` → yapı; başka önek (ns:…) → null. */
export function workloadOf(parentId: string | undefined | null): PodWorkload | null {
  if (!parentId) return null;
  const m = WL_RE.exec(parentId);
  return m ? { id: parentId, clusterId: m[1], namespace: m[2], kind: m[3], name: m[4] } : null;
}

export function mergePods(
  entity: ServicePodRow[],
  thanos: ClusterPodRow[],
  nameOf: (clusterId: string) => string,
): MergedPodRow[] {
  const map = new Map<string, MergedPodRow>();
  const clusterOf = (e: ServicePodRow) => (e.clusterId ? nameOf(e.clusterId) : e.cluster);
  const nsSeen = new Map<string, Set<string>>();
  const see = (cluster: string, p: { namespace: string; pod: string }) => {
    if (!p.namespace) return;
    const k = `${cluster}|${p.pod}`;
    nsSeen.set(k, (nsSeen.get(k) ?? new Set()).add(p.namespace));
  };
  for (const e of entity) see(clusterOf(e), e);
  for (const t of thanos) see(t.cluster, t);
  const keyOf = (cluster: string, p: { namespace: string; pod: string }) => {
    const seen = nsSeen.get(`${cluster}|${p.pod}`);
    return `${cluster}|${p.namespace || (seen?.size === 1 ? [...seen][0] : '')}|${p.pod}`;
  };
  for (const e of entity) {
    const cluster = clusterOf(e);
    const key = keyOf(cluster, e);
    const known = !!e.statusKnown;
    const dup = map.get(key);
    if (dup) { // namespace'li + namespace'siz kova: sayılar toplanır, durum bilinenden gelir
      dup.spans = (dup.spans ?? 0) + e.spans; dup.errors = (dup.errors ?? 0) + e.errors;
      dup.namespace ||= e.namespace; dup.clusterId ??= e.clusterId;
      if (e.lastSeen > (dup.lastSeen ?? '')) dup.lastSeen = e.lastSeen;
      if (known && !dup.statusKnown) {
        Object.assign(dup, { phase: e.phase, statusKnown: true, restarts: e.restarts, restartsUnknown: !!e.restartsUnknown,
          lastTermReason: e.lastTermReason, cpuCores: e.cpuCores, memBytes: e.memBytes });
      }
      continue;
    }
    map.set(key, {
      key, pod: e.pod, cluster, clusterId: e.clusterId, namespace: e.namespace,
      node: e.node ?? e.entity?.labels?.node,
      workload: workloadOf(e.entity?.parentId),
      phase: known ? e.phase : undefined, statusKnown: known,
      restarts: known ? e.restarts : undefined, restartsUnknown: !known || !!e.restartsUnknown,
      lastTermReason: known ? e.lastTermReason : undefined,
      cpuCores: known ? e.cpuCores : undefined, memBytes: known ? e.memBytes : undefined,
      spans: e.spans, errors: e.errors, p50Ms: e.p50Ms, p95Ms: e.p95Ms, p99Ms: e.p99Ms, lastSeen: e.lastSeen,
      source: 'entity', entity: e,
    });
  }
  for (const t of thanos) {
    const key = keyOf(t.cluster, t);
    const cur = map.get(key);
    if (cur) {
      cur.source = 'both';
      cur.thanos = t;
      if (!cur.namespace) cur.namespace = t.namespace;
      if (t.phase) { cur.phase = t.phase; cur.statusKnown = true; }
      if (cur.restartsUnknown && !t.restartsUnknown && t.restarts != null) { cur.restarts = t.restarts; cur.restartsUnknown = false; }
      if (!cur.lastTermReason && t.lastTermReason) cur.lastTermReason = t.lastTermReason;
      if (cur.cpuCores == null) cur.cpuCores = t.cpuCores;
      if (cur.memBytes == null) cur.memBytes = t.memBytes;
      cur.netInBps = t.netInBps; cur.netOutBps = t.netOutBps;
      continue;
    }
    map.set(key, {
      key, pod: t.pod, cluster: t.cluster, namespace: t.namespace,
      workload: null,
      phase: t.phase, statusKnown: !!t.phase,
      restarts: t.restarts, restartsUnknown: !!t.restartsUnknown, lastTermReason: t.lastTermReason,
      cpuCores: t.cpuCores, memBytes: t.memBytes, netInBps: t.netInBps, netOutBps: t.netOutBps,
      source: 'thanos', thanos: t,
    });
  }
  return [...map.values()];
}

/** Yalnız trace'lerde görülen pod: Thanos listesinde yok ve sunucu adıyla sorunca da durum gelmedi. */
export function isTraceOnly(p: Pick<MergedPodRow, 'statusKnown' | 'thanos'> | { statusKnown?: boolean; thanos?: ClusterPodRow }): boolean {
  return !p.thanos && !p.statusKnown;
}

/** `?jpod=` değeri: pod adı ya da `namespace/pod` (aynı adlı iki pod'u ayırır). */
export function isPodRef(p: { namespace: string; pod: string }, ref: string): boolean {
  return !!ref && (p.pod === ref || `${p.namespace}/${p.pod}` === ref);
}

/**
 * Yalnız trace'lerde görülenler, ikiye ayrılır: `more` gerçekten ek pod; `unmapped` span'in
 * cluster adı hiçbir kayıtlı cluster'a eşlenmemiş ve aynı adlı pod bilinenlerde de var.
 * İkincisi büyük olasılıkla aynı pod'dur: "daha" diye ikinci kez sayılmaz.
 */
export function traceOnlyCounts(merged: readonly MergedPodRow[]): { more: number; unmapped: number } {
  const known = merged.filter(p => !isTraceOnly(p));
  const out = { more: 0, unmapped: 0 };
  for (const p of merged) {
    if (!isTraceOnly(p)) continue;
    const twin = !p.clusterId && known.some(k => k.pod === p.pod && (!p.namespace || !k.namespace || k.namespace === p.namespace));
    out[twin ? 'unmapped' : 'more']++;
  }
  return out;
}

/**
 * Durumu bilinen pod'lar, TEK küme. İki okuma var: Thanos listesi pod'u servis / iş
 * yükü ADIYLA arar, /services/{ad}/pods trace'lerde görülen pod'ların durumunu TAM
 * adıyla sorar. Adı servise benzemeyen pod yalnız ikincisinde çıkar; eskiden üst
 * cümle ve CPU / bellek toplamı yalnız ilkini, tablo ikisini de sayıyordu
 * (14 pod derken 17 çalışan satır). Limit yalnız ilk okumada gelir.
 */
export function knownPods(merged: readonly MergedPodRow[]): ClusterPodRow[] {
  return merged.filter(p => !isTraceOnly(p)).map(p => ({
    ...p.thanos,
    cluster: p.cluster, namespace: p.namespace, pod: p.pod,
    cpuCores: p.cpuCores ?? 0, memBytes: p.memBytes ?? 0,
    phase: p.phase, restarts: p.restarts, restartsUnknown: p.restartsUnknown, lastTermReason: p.lastTermReason,
  }));
}
