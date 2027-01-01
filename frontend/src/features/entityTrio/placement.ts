// entityTrio/placement — endpoint'i sunan pod'ların node ve workload adları. SAF;
// veri servisin pod listesinden (node: span ya da varlık kaydı, workload: kaydın üstü).
import type { ServicePodRow } from '@/lib/types';
import { workloadOf } from '@/pages/service/podsMerge';

export interface PlaceRef { name: string; clusterId?: string; id?: string }
/** Tek pod seçiliyken: aynı ad başka cluster ya da namespace'te de olabilir (statefulset); boş alan ayırt etmez. */
export interface PodAt { clusters: readonly string[]; namespace: string }
const isAt = (r: ServicePodRow, at: PodAt) => (!r.namespace || !at.namespace || r.namespace === at.namespace)
  && ((!r.cluster && !r.clusterId) || [r.cluster, r.clusterId].some(c => !!c && at.clusters.includes(c)));
export interface Placement { nodes: PlaceRef[]; workloads: PlaceRef[] }

export function placementOf(rows: readonly ServicePodRow[], podNames: ReadonlySet<string>, at?: PodAt): Placement {
  const nodes = new Map<string, PlaceRef>(), workloads = new Map<string, PlaceRef>();
  for (const r of rows) {
    if (!podNames.has(r.pod) || (at && !isAt(r, at))) continue;
    const node = r.node || r.entity?.labels?.node;
    if (node) nodes.set(`${r.clusterId || r.cluster}/${node}`, { name: node, clusterId: r.clusterId });
    const wl = workloadOf(r.entity?.parentId);
    if (wl) workloads.set(wl.id, { name: `${wl.kind}/${wl.name}`, clusterId: wl.clusterId, id: wl.id });
  }
  const sorted = (m: Map<string, PlaceRef>) => [...m.values()].sort((a, b) => a.name.localeCompare(b.name));
  return { nodes: sorted(nodes), workloads: sorted(workloads) };
}
