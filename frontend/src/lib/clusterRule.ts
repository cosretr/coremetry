// clusterRule — Explore'un cluster adı kuralı (docs/frontend/explore-ab-plan.md
// S3). Kuralın kendisi sunucuda (internal/chstore/cluster_rule.go): açık ad,
// yoksa bilinen adla eşleşen ortam adı, yoksa boş.
import type { FilterExpr, FilterGroup } from './types';

/** Sunucunun sanal anahtarı (chstore ClusterRuleKey). */
export const CLUSTER_RULE_KEY = 'cluster.resolved';

const CLUSTER_KEYS = new Set(['cluster', 'resource.k8s.cluster.name', 'resource.openshift.cluster.name']);

// clusterRuleParam — Explore isteğinin `clusterRule` bayrağı. Çeviriyi sunucu
// yapar (DSL dahil); cluster geçmeyen istek değişmez.
export function clusterRuleParam(...parts: (string | undefined)[]): 1 | undefined {
  return parts.some(p => p?.includes('cluster')) ? 1 : undefined;
}

export const toClusterRuleKey = (k: string): string => (CLUSTER_KEYS.has(k) ? CLUSTER_RULE_KEY : k);

export const toClusterRuleFilters = (fs: FilterExpr[]): FilterExpr[] =>
  fs.map(f => (CLUSTER_KEYS.has(f.k) ? { ...f, k: CLUSTER_RULE_KEY } : f));

export function toClusterRuleGroup(g: FilterGroup): FilterGroup {
  return {
    ...g,
    filters: toClusterRuleFilters(g.filters ?? []),
    ...(g.groups ? { groups: g.groups.map(toClusterRuleGroup) } : {}),
  };
}
