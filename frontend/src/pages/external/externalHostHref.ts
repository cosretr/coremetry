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
import type { OutboundScope, TimeRange } from '@/lib/types';

export const EXTERNAL_HOST_PATH = '/external/host';
/** v0.10.2689 — grubun ortak yol tablosu. */
export const EXTERNAL_GROUP_PATH = '/external/group';
export const EXTERNAL_ENTITY_PREFIX = 'ext:';

export interface ExternalHostHrefOpts {
  range?: TimeRange | { fromNs: number; toNs: number } | string | null;
  env?: string | null;
  /** v0.10.2671 — "Tümü" kapsamı taşınır; varsayılan "Dış" URL'e yazılmaz. */
  scope?: OutboundScope | string | null;
  /** Yol odağı (`?path=`). */
  path?: string | null;
}

export function externalHostHref(host: string, opts: ExternalHostHrefOpts = {}): string {
  return `${EXTERNAL_HOST_PATH}?${windowParams('host', host, opts)}`;
}

/** Grup anahtarı (`caller:<servis>` | `rest`) → ortak yol tablosu. */
export function externalGroupHref(key: string, opts: ExternalHostHrefOpts = {}): string {
  return `${EXTERNAL_GROUP_PATH}?${windowParams('group', key, opts)}`;
}

function windowParams(id: 'host' | 'group', value: string, opts: ExternalHostHrefOpts): string {
  const q = new URLSearchParams();
  q.set(id, value);
  if (opts.range) {
    const enc = typeof opts.range === 'string' ? opts.range : windowRangeParam(opts.range);
    if (enc) q.set('range', enc);
  }
  if (opts.env) q.set('env', opts.env);
  if (opts.scope === 'all') q.set('scope', 'all');
  if (opts.path) q.set('path', opts.path);
  return q.toString();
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
