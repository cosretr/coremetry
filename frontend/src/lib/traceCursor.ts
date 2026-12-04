// traceCursor.ts — v0.10.2548: kısmi trace'te dilim imleci, URL'de `?tp=`
// (lib/urlSchema; Trace.tsx'in history.replaceState yazıcısı kodlar).
// Biçim sunucunun (chstore.ParseTraceCursor) aynası:
//   f:<ns>          — o andan itibaren (şerit kovası, örnek span)
//   a:<ns>:<span>   — (zaman, span_id)'den sonra ("Sonraki")
//   b:<ns>:<span>   — (zaman, span_id)'den önce ("Önceki")
// Geçersiz / elle kurcalanmış değer varsayılana ('' = ilk dilim) düşer.
import { z, zParam } from './urlSchema';

export const TRACE_CURSOR_RE = /^(?:f:\d{1,19}|[ab]:\d{1,19}:[0-9a-f]{1,64})$/;

export const traceCursorCodec = zParam<string>(z.string().check(z.regex(TRACE_CURSOR_RE)), '');

/** Şerit kovası / örnek span: o andan itibaren. */
export function cursorFrom(ns: number): string {
  return `f:${Math.max(1, Math.floor(ns))}`;
}
