// externalRows — v0.10.2687: /external gruplu listesinin satır modeli. SAF;
// test externalRows.test.ts. Grup satırı ExternalHost biçimine bürünür ki aynı
// kolonlar (sıralama, ton, hücre) iki satır türünde de çalışsın.
import type { ExternalGroup, ExternalHost, ExternalHostsPage } from '@/lib/types';

export interface ExternalRow extends ExternalHost {
  /** Dolu = grup satırı (gezinmez, açılır). */
  group?: ExternalGroup;
  /** Grubun içindeki hedef satırı. */
  child?: boolean;
}

/** Üst düzey satırlar: kendi satırındaki hedefler + gruplar (tablo sıralar). */
export function externalRows(page: ExternalHostsPage | undefined, restLabel: string): ExternalRow[] {
  if (!page) return [];
  return [...page.hosts, ...(page.groups ?? []).map(g => groupRow(g, restLabel))];
}

function groupRow(g: ExternalGroup, restLabel: string): ExternalRow {
  return {
    host: g.caller || restLabel, callers: g.callers, callerNames: g.callerNames,
    calls: g.calls, errors: g.errors, errorRate: g.errorRate,
    avgMs: g.avgMs, p50Ms: g.p50Ms, p95Ms: g.p95Ms, p99Ms: g.p99Ms,
    topLabels: [], spark: g.spark, group: g,
  };
}

export function childRowsOf(hosts: readonly ExternalHost[]): ExternalRow[] {
  return hosts.map(h => ({ ...h, child: true }));
}

/** Satır anahtarı — bir servis adı bir host adıyla aynı olabilir. */
export function externalRowKey(r: ExternalRow): string {
  return r.group ? `g:${r.group.key}` : r.host;
}

/** Sayım satırı: hedef, grup ve gruplardaki hedef (aramada uyanlar). */
export function externalCounts(page: ExternalHostsPage): { targets: number; groups: number; inGroups: number } {
  const groups = page.groups ?? [];
  return {
    targets: page.targets ?? page.hosts.length,
    groups: groups.length,
    inGroups: groups.reduce((n, g) => n + g.matched, 0),
  };
}
