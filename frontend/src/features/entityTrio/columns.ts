// entityTrio/columns — TÜR BAŞINA TEK tablo tanımı (mockup "Pod tablosu: 7
// sütun, her yerde aynı"; "Endpoint tablosu (6 sütun)"; servis satırı aynı
// sütunlar). Pod tablosu servis ve endpoint sayfasında + pod sayfasının
// İlişkiler sekmesinde; endpoint tablosu servis sayfasında + pod sayfasında
// açılan servis satırının içinde — hepsi buradan. Kardeş kıyası sütunu
// (rozet `ratioView`) yalnız tek-pod bağlamında (mockup: "Son sütun yalnız tek
// pod bağlamında görünür"); pod tablosunda her zaman. En çok 7 varsayılan
// sütun; hücre başına tek değer; satır düğmesi yok (ad bağlantı, satır yan
// panel açar). SAF; columns.test.ts pinler.
import type { ColumnDef } from '@/components/coremetry/DataTable';
import type { TrioKey } from './i18n';

export interface PodRowT {
  id: string; name: string; cluster: string; namespace: string;
  /** span etkinliği: son span (unix ns) — Thanos durum yoksa durum sözcüğü bundan. */
  lastSeenNs: number | null;
  phase: string | null;
  rps: number | null; errPct: number | null; p95Ms: number | null; avgMs: number | null;
  memBytes: number | null;
  ratio: RatioValue;
  self?: boolean;
  /** Bütün span'ler (DB çağrıları dahil); tabloda yok, yan panelde. */
  all?: { rps: number; errPct: number | null; avgMs: number | null };
}
export interface RedRowT {
  id: string; name: string;
  rps: number | null; errPct: number | null; avgMs: number | null; p95Ms: number | null;
  trend: (number | null)[] | null;
  ratio?: RatioValue;
}
/** number = oran; 'nosib' = kardeş yok; null = hesaplanamadı. */
export type RatioValue = number | 'nosib' | null;

type L = (k: TrioKey) => string;
const num = <T>(f: (r: T) => number | null) => (r: T) => f(r) ?? -1;

export const POD_COLUMN_IDS = ['name', 'cluster', 'state', 'req', 'err', 'p95', 'mem', 'ratio'] as const;
export const RED_COLUMN_IDS = ['name', 'req', 'err', 'avg', 'p95', 'trend'] as const;

/** Satırların türü: K8s dışı serviste örnek host'tur (hostStack.ts), karışıkta ikisi de. */
export type InstanceKind = 'k8s' | 'host' | 'mixed';

export function podColumns(s: L, of: InstanceKind = 'k8s'): ColumnDef<PodRowT>[] {
  return [
    { id: 'name', label: s(of === 'host' ? 'kind.host' : of === 'mixed' ? 'col.podHost' : 'col.pod'), width: 280, minWidth: 172, sortValue: r => r.name, naturalDir: 'asc', mono: true, truncate: 'middle' },
    // v0.10.2501 — operatör: pod hangi cluster'da (span'in cluster değeri; satırda zaten var).
    { id: 'cluster', label: s('col.cluster'), width: 150, sortValue: r => r.cluster, naturalDir: 'asc', mono: true, truncate: 'middle' },
    { id: 'state', label: s('col.state'), width: 148, keepWidth: true, sortValue: r => r.phase ?? (r.lastSeenNs ?? 0) },
    { id: 'req', label: s('col.reqTrace'), width: 116, numeric: true, priority: 3, sortValue: num<PodRowT>(r => r.rps) },
    { id: 'err', label: s('col.errPct'), width: 90, numeric: true, sortValue: num<PodRowT>(r => r.errPct), tone: r => errTone(r.errPct) },
    { id: 'p95', label: s('col.p95'), width: 110, numeric: true, sortValue: num<PodRowT>(r => r.p95Ms) },
    { id: 'mem', label: s('col.mem'), width: 100, numeric: true, sortValue: num<PodRowT>(r => r.memBytes) },
    { id: 'ratio', label: s(of === 'host' ? 'col.ratioHeadHost' : 'col.ratioHead') /* tam metin başlığın title'ında */, width: 168, numeric: true, sortValue: r => (typeof r.ratio === 'number' ? r.ratio : -1) },
  ];
}

/** Endpoint ve servis satırları: aynı RED sütunları, ad sütunu türe göre. */
export function redColumns(kind: 'endpoint' | 'service', s: L, withRatio: boolean): ColumnDef<RedRowT>[] {
  const cols: ColumnDef<RedRowT>[] = [
    { id: 'name', label: s(kind === 'endpoint' ? 'col.endpoint' : 'col.service'), width: 320, sortValue: r => r.name, naturalDir: 'asc', mono: kind === 'endpoint', truncate: 'middle' },
    { id: 'req', label: s('col.req'), width: 100, numeric: true, sortValue: num<RedRowT>(r => r.rps) },
    { id: 'err', label: s('col.errPct'), width: 90, numeric: true, sortValue: num<RedRowT>(r => r.errPct), tone: r => errTone(r.errPct) },
    { id: 'avg', label: s('col.avg'), width: 110, numeric: true, sortValue: num<RedRowT>(r => r.avgMs) },
    { id: 'p95', label: s('col.p95'), width: 110, numeric: true, sortValue: num<RedRowT>(r => r.p95Ms) },
    { id: 'trend', label: s('col.trend'), width: 110, keepWidth: true },
  ];
  if (withRatio) cols.push({ id: 'ratio', label: s('col.ratio'), width: 200, numeric: true, sortValue: r => (typeof r.ratio === 'number' ? r.ratio : -1) });
  return cols;
}

/** Hata % tonu (lib/format errorTone ile aynı eşikler: ≥5 err, ≥1 warn). */
export function errTone(pct: number | null): 'err' | 'warn' | undefined {
  if (pct == null || !Number.isFinite(pct)) return undefined;
  return pct >= 5 ? 'err' : pct >= 1 ? 'warn' : undefined;
}

// ── kardeş kıyası (karar 8-A) ──
export const RATIO_WARN = 1.5;
export const RATIO_ERR = 2.5;

function median(a: number[]): number {
  const s = [...a].sort((x, y) => x - y);
  const n = s.length >> 1;
  return s.length % 2 ? s[n] : (s[n - 1] + s[n]) / 2;
}

/**
 * Pod'un ortalama süresinin kardeşlerin medyanına oranı. Küme: aynı cluster +
 * namespace'teki diğer pod'lar (workload ilişkisi entity katmanında; çözümsüz
 * kurulumda ad eşlemesi YAPILMAZ — sapma ⓘ panelinde). Değeri olmayan pod
 * kümeye girmez; kardeş yoksa 'nosib'.
 */
export function siblingRatio<T extends { id: string; cluster: string; namespace: string }>(rows: T[], id: string, val: (r: T) => number | null): RatioValue {
  const me = rows.find(r => r.id === id);
  if (!me) return null;
  const v = val(me);
  if (v == null || !Number.isFinite(v) || v <= 0) return null;
  const others = rows.filter(r => r.id !== id && r.cluster === me.cluster && r.namespace === me.namespace)
    .map(val).filter((x): x is number => x != null && Number.isFinite(x) && x > 0);
  if (!others.length) return 'nosib';
  return v / median(others);
}

/** Rozet görünümü — her tabloda aynı. */
export function ratioView(r: RatioValue): { kind: 'none' | 'nosib' | 'plain' | 'warn' | 'err'; value: number | null } {
  if (r == null) return { kind: 'none', value: null };
  if (r === 'nosib') return { kind: 'nosib', value: null };
  return { kind: r >= RATIO_ERR ? 'err' : r >= RATIO_WARN ? 'warn' : 'plain', value: r };
}
