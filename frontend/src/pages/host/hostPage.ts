// hostPage — host entity sayfasının SAF yardımcıları (HostEntityPage.tsx).
//
// Operatör (2026-12-16): host birinci sınıf entity, pod gibi kendi sayfası
// var (/entity?id=host:<ad>); /hosts çekmecesi kalktı. Değerler iki kaynaktan:
// entity API (kimlik, görülme, host → servis ilişkisi) ve /api/hosts/detail
// (system.* / process.* trendi, "şimdi" bloğu, servis başına süreç CPU /
// bellek). Hepsi tablo testli (hostPage.test.ts).
import type { HostDetail, HostTrendPoint, SpanMetricSeries } from '@/lib/types';
import { isStale } from './hostAttention';

const HOST_PREFIX = 'host:';

/** host:<ad> kimliği mi. */
export function isHostEntityId(id: string): boolean {
  return id.startsWith(HOST_PREFIX) && id.length > HOST_PREFIX.length;
}

/** host:<ad> → ad; host kimliği değilse ''. */
export function hostNameFromId(id: string): string {
  return isHostEntityId(id) ? id.slice(HOST_PREFIX.length) : '';
}

type TrendField = 'cpuPct' | 'memBytes' | 'memPct' | 'procCpuPct' | 'procMemBytes';

/** Trend alanı → tek seri (bucket sn → ns). Örneksiz dakika (null / yok)
 *  noktası YAZILMAZ: grafik boşluk çizer, 0 uydurmaz. Hiç örnek yoksa null. */
export function hostTrendSeries(trend: readonly HostTrendPoint[], field: TrendField, label: string): SpanMetricSeries | null {
  const points: { time: number; value: number }[] = [];
  for (const p of trend) {
    const v = p[field];
    if (v == null || !Number.isFinite(v)) continue;
    points.push({ time: p.bucket * 1e9, value: v });
  }
  return points.length ? { groupKey: [label], points } : null;
}

/** null'ları atıp seri listesi. */
export function seriesList(...s: (SpanMetricSeries | null)[]): SpanMetricSeries[] {
  return s.filter((x): x is SpanMetricSeries => x != null);
}

export type HostState = 'up' | 'stale' | 'gone' | 'unknown';

/**
 * Host durumu. Metrik örneği varsa /hosts listesinin kuralı: son örnek
 * pencere sonundan ≤ 5 dk önce → up, değilse stale (bucket dakika başı →
 * +60 sn). Metrik yoksa (yalnız span'li host) entity canlılığı: live → up,
 * stale → stale, gone → gone; entity de yoksa unknown.
 */
export function hostState(trend: readonly HostTrendPoint[], toNs: number, entityLive?: 'live' | 'stale' | 'gone'): HostState {
  const last = lastMetricBucket(trend);
  if (last != null) return isStale((last + 60) * 1000, toNs / 1e6) ? 'stale' : 'up';
  if (entityLive === 'live') return 'up';
  if (entityLive === 'stale') return 'stale';
  if (entityLive === 'gone') return 'gone';
  return 'unknown';
}

/** Herhangi bir metrik değeri olan son bucket (unix sn); yoksa null. */
export function lastMetricBucket(trend: readonly HostTrendPoint[]): number | null {
  let last: number | null = null;
  for (const p of trend) {
    if (p.cpuPct != null || p.memBytes != null || p.memPct != null || p.procCpuPct != null || p.procMemBytes != null) {
      if (last == null || p.bucket > last) last = p.bucket;
    }
  }
  return last;
}

/** Son görülme (ms): metrik son örneği ile entity lastSeen'inin büyüğü; ikisi de yoksa null. */
export function hostLastSeenMs(trend: readonly HostTrendPoint[], entityLastSeen?: string): number | null {
  const b = lastMetricBucket(trend);
  const m = b != null ? (b + 60) * 1000 : null;
  const e = entityLastSeen ? Date.parse(entityLastSeen) : NaN;
  const ev = Number.isFinite(e) && e > 0 ? e : null;
  if (m == null) return ev;
  if (ev == null) return m;
  return Math.max(m, ev);
}

export interface HostServiceItem {
  service: string;
  /** Servisin bu host'taki süreç CPU %'si — metrik yoksa null (0 uydurulmaz). */
  cpuPct: number | null;
  memBytes: number | null;
  /** Süreç ölçümünün son görülmesi (ms); ölçüm yoksa null. */
  lastSeenMs: number | null;
}

/**
 * Host üstündeki servisler: entity modelinin host → servis ilişkisi
 * (entity API `services`) ile metrik tarafının servis satırlarının BİRLEŞİMİ
 * (span'siz ama süreç metriği olan servis de, metriksiz ama span'li servis
 * de görünür). Süreç değeri 0 = eşleşmesiz argMaxIf → null. Ad sırası.
 */
export function hostServiceItems(entityServices: readonly string[] | undefined, detailServices: HostDetail['services'] | undefined): HostServiceItem[] {
  const by = new Map<string, HostServiceItem>();
  for (const s of entityServices ?? []) {
    if (s) by.set(s, { service: s, cpuPct: null, memBytes: null, lastSeenMs: null });
  }
  for (const r of detailServices ?? []) {
    if (!r.service) continue;
    by.set(r.service, {
      service: r.service,
      cpuPct: r.cpuPct > 0 ? r.cpuPct : null,
      memBytes: r.memBytes > 0 ? r.memBytes : null,
      lastSeenMs: r.lastSeen > 0 ? r.lastSeen / 1e6 : null,
    });
  }
  return [...by.values()].sort((a, b) => a.service.localeCompare(b.service));
}

/** Süreç değeri güncel mi; değilse sayı yerine son görülmesi yazılır (durmuş
 *  havuzun süreci gibi). Pencere sonuna göre: geçmiş pencerede "şimdi" değil. */
export function staleProcess(s: Pick<HostServiceItem, 'cpuPct' | 'memBytes' | 'lastSeenMs'>, toNs: number): boolean {
  return (s.cpuPct != null || s.memBytes != null) && s.lastSeenMs != null && isStale(s.lastSeenMs, toNs / 1e6);
}

/** Host'un hiçbir izi yok mu (bilinmeyen host → boş durum). */
export function hostHasData(detail: HostDetail | null | undefined): boolean {
  if (!detail) return false;
  return (detail.trend?.length ?? 0) > 0 || (detail.services?.length ?? 0) > 0 || detail.now != null;
}
