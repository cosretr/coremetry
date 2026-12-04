// traceSpanFilter.ts — v0.10.2555 (operatör: Grafana'nın süzgeç alanı daha
// iyi): trace içi span süzgecinin SAF mantığı. Koşullar VE ile birleşir:
// metin (ad, servis, görünen ad, öznitelik değeri, kategori, pod), "Hatalar"
// (hatalı span) ve "Yavaşlar" (yüklü span'lerin en uzun %10'u, p90 eşiği).
// "Yalnız eşleşenler" eşleşenleri ATALARIYLA birlikte bırakır (ağaç bozulmaz;
// atalar soluk kalır). Durum adreste: ?sf= (metin) ve ?sfk= (e / s / o
// bayrakları) — paylaşılan bağlantı aynı süzgeci açar.
import type { SpanRow } from '@/lib/types';
import { displaySpanName } from '@/lib/utils';
import { spanHasError } from '@/lib/otel';
import { z, zParam, zText } from '@/lib/urlSchema';

export interface SpanFilter { q: string; errors: boolean; slow: boolean }

/** "Yavaşlar" en az bu kadar span'de anlamlıdır (altında %10 tek span eder). */
export const SLOW_MIN_SPANS = 10;

function spanCategoryTag(s: SpanRow): string {
  const a = s.attributes ?? {};
  if (a['db.system'])        return 'db';
  if (a['messaging.system']) return 'mq';
  if (a['rpc.system'])       return 'rpc';
  if (a['http.method'] || a['http.request.method']) return 'http';
  return '';
}

/** Metin eşleşmesi (q küçük harf, kırpılmış). Pod adı: resource önce, sonra
 *  span özniteliği (Metrics sekmesinin "Span'ları Trace'te göster"i). */
export function spanMatchesQuery(s: SpanRow, q: string): boolean {
  const pod = s.resourceAttributes?.['k8s.pod.name'] || s.attributes?.['k8s.pod.name'];
  if (pod && pod.toLowerCase().includes(q)) return true;
  if (s.name.toLowerCase().includes(q)
    || s.serviceName.toLowerCase().includes(q)
    || displaySpanName(s).toLowerCase().includes(q)
    || spanCategoryTag(s).includes(q)) {
    return true;
  }
  for (const v of Object.values(s.attributes ?? {})) {
    if (String(v).toLowerCase().includes(q)) return true;
  }
  return false;
}

export function spanFilterActive(f: SpanFilter): boolean {
  return f.q.trim() !== '' || f.errors || f.slow;
}

/** p90 süre eşiği (ns): süresi buna eşit ya da uzun span "yavaş". Az span'de null. */
export function slowThresholdNs(spans: readonly SpanRow[]): number | null {
  if (spans.length < SLOW_MIN_SPANS) return null;
  const d = spans.map(s => s.endTime - s.startTime).sort((a, b) => a - b);
  return d[Math.min(d.length - 1, Math.floor(d.length * 0.9))];
}

/** Eşleşen span kimlikleri; süzgeç boşsa undefined (şelale: süzgeç yok). */
export function spanFilterMatchIds(spans: readonly SpanRow[] | null | undefined, f: SpanFilter): Set<string> | undefined {
  if (!spans || !spanFilterActive(f)) return undefined;
  const q = f.q.trim().toLowerCase();
  const slowNs = f.slow ? slowThresholdNs(spans) : null;
  const hits = new Set<string>();
  for (const s of spans) {
    if (q && !spanMatchesQuery(s, q)) continue;
    if (f.errors && !spanHasError(s)) continue;
    // Eşik hesaplanamıyorsa (az span) "Yavaşlar" hiçbir şeyi elemez.
    if (slowNs !== null && s.endTime - s.startTime < slowNs) continue;
    hits.add(s.spanId);
  }
  return hits;
}

/** Kümeyi atalarıyla kapatır (şelalenin `onlyIds` sözleşmesi: ata-kapalı). */
export function withAncestors(ids: ReadonlySet<string>, spans: readonly SpanRow[]): Set<string> {
  const parent = new Map<string, string>();
  for (const s of spans) parent.set(s.spanId, s.parentSpanId ?? '');
  const out = new Set<string>();
  for (const id of ids) {
    let cur: string | undefined = id;
    // Döngülü ebeveyn zinciri (bozuk veri) `out` denetimiyle kesilir.
    while (cur && parent.has(cur) && !out.has(cur)) {
      out.add(cur);
      cur = parent.get(cur);
    }
  }
  return out;
}

/** İki "yalnız" kümesinin birleşimi: ikisi de varsa kesişim (ikisi de
 *  ata-kapalı olduğundan kesişim de ata-kapalı). */
export function intersectOnly(a: Set<string> | undefined, b: Set<string> | undefined): Set<string> | undefined {
  if (!a) return b;
  if (!b) return a;
  const out = new Set<string>();
  for (const id of a) if (b.has(id)) out.add(id);
  return out;
}

/** Sıradaki / önceki eşleşme (şelale sırasıyla); uçta başa / sona sarar. */
export function stepMatch(order: readonly string[], current: string | null, dir: 1 | -1): string | null {
  if (order.length === 0) return null;
  const i = current ? order.indexOf(current) : -1;
  if (i < 0) return dir === 1 ? order[0] : order[order.length - 1];
  return order[(i + dir + order.length) % order.length];
}

// ── adres ──
export const spanFilterTextCodec = zParam<string>(zText(200), '');

export interface SpanFilterFlags { errors: boolean; slow: boolean; only: boolean }
const NO_FLAGS: SpanFilterFlags = { errors: false, slow: false, only: false };
const FLAGS_RE = /^(?:e?s?o?)$/;

/** ?sfk= — sabit sırayla e (hatalar), s (yavaşlar), o (yalnız eşleşenler). */
export const spanFilterFlagsCodec = {
  decode(raw: string | null): SpanFilterFlags {
    const r = z.string().check(z.minLength(1), z.regex(FLAGS_RE)).safeParse(raw ?? '');
    if (!r.success) return NO_FLAGS;
    return { errors: r.data.includes('e'), slow: r.data.includes('s'), only: r.data.includes('o') };
  },
  encode(f: SpanFilterFlags): string {
    return (f.errors ? 'e' : '') + (f.slow ? 's' : '') + (f.only ? 'o' : '');
  },
};
