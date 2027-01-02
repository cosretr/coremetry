// backtraceGroups — Backtrace'in çağıran servis satırları (saf).
//
// Kural: sunucunun servis toplamı, servisin bütün satırları aramaya uyduğunda
// aynen kullanılır. Arama satırların bir kısmını seçerse toplam GELEN satırlardan
// hesaplanır; o servisin satırları eksik geldiyse sonuç `partial`dır (≥ / ≈).
import type { CallerRow, ServiceBacktrace } from '@/lib/types';

export interface CallerGroup {
  service: string;
  clusters: string[];
  instances: number;
  calls: number;
  errors: number;
  errorRate: number;
  avgMs: number;
  max5mP95Ms: number;
  max5mP99Ms: number;
  lastSeenNs: number;
  /** Gelen (ve aramaya uyan) kırılım satırları. */
  rows: CallerRow[];
  /** Servisin bütün kırılım satırı sayısı (sunucu). */
  rowsTotal: number;
  /** Sunucudan gelmeyen satır sayısı (liste kesildi). */
  rowsMissing: number;
  errorRows: number;
  /** Arama servisin satırlarının yalnız bir kısmında buldu: servis kendisi açılır. */
  hit: boolean;
  partial: boolean;
}

export interface BacktraceView {
  groups: CallerGroup[];
  totals: { calls: number; errors: number; services: number; instances: number; partial: boolean };
  /** Kırılım listesi kesildi. */
  cut: { total: number; shown: number } | null;
  /** Servis listesi sunucu tavanında kesildi. */
  servicesCut: { total: number; shown: number } | null;
}

/** Host ve instance; aynıysa bir kez. */
export function callerIdentity(r: CallerRow): string[] {
  return [...new Set([r.callerHost, r.callerInstance].filter(Boolean))];
}

const uniq = (xs: string[]) => [...new Set(xs.filter(Boolean))].sort();
const sum = (rows: CallerRow[], f: (r: CallerRow) => number) => rows.reduce((a, r) => a + f(r), 0);
const max = (rows: CallerRow[], f: (r: CallerRow) => number) => rows.reduce((a, r) => Math.max(a, f(r)), 0);

function fromRows(rows: CallerRow[]) {
  const calls = sum(rows, r => r.calls), errors = sum(rows, r => r.errors);
  return {
    clusters: uniq(rows.map(r => r.callerCluster ?? '')),
    instances: uniq(rows.map(r => r.callerHost || r.callerInstance)).length,
    calls, errors,
    errorRate: calls > 0 ? errors * 100 / calls : 0,
    avgMs: calls > 0 ? sum(rows, r => r.avgMs * r.calls) / calls : 0,
    max5mP95Ms: max(rows, r => r.max5mP95Ms),
    max5mP99Ms: max(rows, r => r.max5mP99Ms),
    lastSeenNs: max(rows, r => r.lastSeenNs),
    errorRows: rows.filter(r => r.errors > 0).length,
  };
}

const EMPTY: BacktraceView = {
  groups: [], totals: { calls: 0, errors: 0, services: 0, instances: 0, partial: false }, cut: null, servicesCut: null,
};

export function backtraceView(data: ServiceBacktrace | undefined, filter: string): BacktraceView {
  if (!data) return EMPTY;
  const f = filter.trim().toLowerCase();
  const byService = new Map<string, CallerRow[]>();
  for (const r of data.callers) {
    const rows = byService.get(r.callerService);
    if (rows) rows.push(r); else byService.set(r.callerService, [r]);
  }
  const matches = (r: CallerRow) => [r.callerHost, r.callerInstance, r.callerCluster ?? '', r.clientAddress, r.userAgent]
    .some(v => v.toLowerCase().includes(f));

  const groups: CallerGroup[] = [];
  let unseen = false; // aramanın bakamadığı satırlar var
  for (const s of data.services) {
    const loaded = byService.get(s.callerService) ?? [];
    const rowsMissing = data.truncated ? Math.max(0, s.rows - loaded.length) : 0;
    const base = { service: s.callerService, rowsTotal: s.rows, rowsMissing };
    const nameHit = !f || s.callerService.toLowerCase().includes(f);
    const rows = nameHit ? loaded : loaded.filter(matches);
    if (!nameHit && rowsMissing > 0) unseen = true;
    if (nameHit || (rowsMissing === 0 && rows.length > 0 && rows.length === loaded.length)) {
      groups.push({
        ...base, rows, hit: false, partial: false,
        clusters: s.clusters, instances: s.instances, calls: s.calls, errors: s.errors, errorRate: s.errorRate,
        avgMs: s.avgMs, max5mP95Ms: s.max5mP95Ms, max5mP99Ms: s.max5mP99Ms, lastSeenNs: s.lastSeenNs, errorRows: s.errorRows,
      });
    } else if (rows.length > 0) {
      groups.push({ ...base, rows, hit: true, partial: rowsMissing > 0, ...fromRows(rows) });
    }
  }
  const add = (pick: (g: CallerGroup) => number) => groups.reduce((a, g) => a + pick(g), 0);
  return {
    groups,
    totals: f
      ? { calls: add(g => g.calls), errors: add(g => g.errors), services: groups.length, instances: add(g => g.instances), partial: unseen }
      : { ...data.totals, partial: false },
    cut: data.truncated ? { total: data.totals.rows, shown: data.callers.length } : null,
    servicesCut: data.totals.services > data.services.length ? { total: data.totals.services, shown: data.services.length } : null,
  };
}
