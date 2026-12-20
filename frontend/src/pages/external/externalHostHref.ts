// externalHostHref — 2026-12-20 (dış host tam sayfası). Tek dış hostun
// detay sayfasının (/external/host?host=<ad>) adresini kuran TEK yer.
//
// Dış host entity modelinde `ext:<host>` kimliğidir (internal/entity
// identity.go TypeExternal; ad topoloji düğümünün öneksiz hâli, verbatim).
// Bağlantılar bu üreticiye entity modeli üzerinden gelir
// (`entityTargetHref({ kind: 'external' })`, `entityHref` kaydı ve topoloji
// düğümü `nodeDetailHref`): ad eşleştirmesiyle kimlik uydurulmaz.
//
// Eski çekmece adresi `/external?host=` yaşamaya devam eder: liste sayfası
// onu aynı sorgu dizesiyle bu sayfaya yönlendirir (externalDrawerRedirect),
// yani paylaşılmış bağlantılar ve sunucunun CoSRE yanıt linkleri kırılmaz.
import { windowRangeParam } from '@/lib/urlState';
import type { ExternalTrendPoint, SpanMetricSeries, TimeRange } from '@/lib/types';

export const EXTERNAL_HOST_PATH = '/external/host';
export const EXTERNAL_ENTITY_PREFIX = 'ext:';

export interface ExternalHostHrefOpts {
  range?: TimeRange | { fromNs: number; toNs: number } | string | null;
  env?: string | null;
}

export function externalHostHref(host: string, opts: ExternalHostHrefOpts = {}): string {
  const q = new URLSearchParams();
  q.set('host', host);
  if (opts.range) {
    const enc = typeof opts.range === 'string' ? opts.range : windowRangeParam(opts.range);
    if (enc) q.set('range', enc);
  }
  if (opts.env) q.set('env', opts.env);
  return `${EXTERNAL_HOST_PATH}?${q.toString()}`;
}

/** `ext:<host>` → host; başka önek / boş ad → null. */
export function externalHostFromEntityId(id: string): string | null {
  if (!id.startsWith(EXTERNAL_ENTITY_PREFIX)) return null;
  const host = id.slice(EXTERNAL_ENTITY_PREFIX.length);
  return host ? host : null;
}

export function externalEntityId(host: string): string {
  return EXTERNAL_ENTITY_PREFIX + host;
}

/**
 * Eski çekmece adresi (`/external?host=…&…`) → yeni sayfa. Sorgu dizesi
 * AYNEN taşınır (range, env ve yabancı paramlar); host yoksa null.
 */
export function externalDrawerRedirect(search: string): string | null {
  const sp = new URLSearchParams(search);
  if (!sp.get('host')) return null;
  return `${EXTERNAL_HOST_PATH}?${sp.toString()}`;
}

/** 5 dk kova genişliği (sunucu topology_edges_5m ızgarası). */
export const EXTERNAL_BUCKET_SEC = 300;

/**
 * Sunucunun 5 dk kovaları → üç grafik serisi (zaman ns, kova ortası).
 * Çağrı kova genişliğine bölünüp req/s olur; hata çağrıya oranla yüzde
 * (çağrısız kovada değer yok — 0 % uydurulmaz); p99 ms olduğu gibi.
 * Endpoint sayfasının bucketsToSeries kuralının aynısı.
 */
export function externalTrendSeries(trend: ExternalTrendPoint[] | undefined): {
  calls: SpanMetricSeries[]; errors: SpanMetricSeries[]; p99: SpanMetricSeries[];
} {
  const pts = [...(trend ?? [])].sort((a, b) => a.bucket - b.bucket);
  if (pts.length === 0) return { calls: [], errors: [], p99: [] };
  const time = (b: number) => (b + EXTERNAL_BUCKET_SEC / 2) * 1e9;
  return {
    calls: [{ groupKey: ['calls'], points: pts.map(p => ({ time: time(p.bucket), value: p.calls / EXTERNAL_BUCKET_SEC })) }],
    errors: [{ groupKey: ['errors'], points: pts.filter(p => p.calls > 0)
      .map(p => ({ time: time(p.bucket), value: (p.errors / p.calls) * 100 })) }],
    p99: [{ groupKey: ['p99 ms'], points: pts.map(p => ({ time: time(p.bucket), value: p.p99Ms })) }],
  };
}
