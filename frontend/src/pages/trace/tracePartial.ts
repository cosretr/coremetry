// tracePartial.ts — v0.10.2544 (operator-reported, prod 2026-12-04): çok
// büyük trace KISMİ açılır. Sunucu (chstore/trace_detail_partial.go) zamana
// göre ilk N span + kök/hata span'lerini döndürür ve `partial` künyesini
// taşır; toplamlar (span, hata, süre) MV'den gelir, kırpılmış listeden
// HESAPLANMAZ. Bu dosya SAF: bildirim metni, başlık toplamları ve yükleme
// hatasının nedeni.

import { count } from '@/lib/format/number';
import type { Lang } from '@/lib/format/lang';
import type { TraceDetailPartial, SpanRow, TraceGroup, TraceGroupKey } from '@/lib/types';
import { spanHasError } from '@/lib/otel';
import { tsShort } from '@/lib/format/time';
import { cursorFrom } from '@/lib/traceCursor';

/** Kısmi trace bildirimi (tek satır). Toplam bilinmiyorsa (MV probu yok,
 *  kısmi kip okuma hatasından geldi) ayrı metin. */
export function partialBannerText(p: TraceDetailPartial, tr: (k: string) => string, lang: Lang): string {
  // v0.10.2548 — ilk dilim dışında (imleçle gezinilmiş) dilimin sırası söylenir.
  if (p.page && p.page.from > 1 && p.total > 0) {
    return tr('traceD.partial.bannerPage')
      .replace('{total}', count(p.total, lang))
      .replace('{from}', count(p.page.from, lang))
      .replace('{to}', count(p.page.to, lang));
  }
  const key = p.total > 0 ? 'traceD.partial.banner' : 'traceD.partial.bannerNoTotal';
  return tr(key)
    .replace('{total}', count(p.total, lang))
    .replace('{n}', count(p.firstN, lang));
}

/** v0.10.2548 — gezinme (şerit / sayfa / adım özeti) yalnız CH'den okunan
 *  kısmi trace'te: Tempo kırpmasında (reason "trimmed") dilim CH'de olmayabilir. */
export function canNavigatePartial(p?: TraceDetailPartial): p is TraceDetailPartial & { page: NonNullable<TraceDetailPartial['page']> } {
  return !!p && p.reason !== 'trimmed' && !!p.page;
}

/** v0.10.2548 — dilim künyesi: "5.001–10.000 / 842.617 · 09:00:00.003–09:00:35.395". */
export function pageRangeText(p: TraceDetailPartial, tr: (k: string) => string, lang: Lang): string {
  const pg = p.page;
  if (!pg) return '';
  return tr('traceD.nav.range')
    .replace('{from}', count(pg.from, lang))
    .replace('{to}', count(pg.to, lang))
    .replace('{total}', p.total > 0 ? count(p.total, lang) : '?')
    .replace('{start}', tsShort(pg.startNs))
    .replace('{end}', tsShort(pg.endNs));
}

/** v0.10.2548 — şeritte dilimin kapsadığı kovalar (vurgu). */
export function bucketInPage(bucketStartNs: number, bucketNs: number, page?: { startNs: number; endNs: number }): boolean {
  if (!page) return false;
  return bucketStartNs <= page.endNs && bucketStartNs + bucketNs > page.startNs;
}

/** v0.10.2551 — başlığın servis sayısı: kısmi trace'te şeridin bütün-trace
 *  sayısı (tavanlıysa capped → "N+"); yoksa yüklü listeden (bugünkü). */
export function traceHeaderServices(local: number, tl?: { services?: number; servicesCapped?: boolean }): { n: number; capped: boolean } {
  if (!tl || !tl.services) return { n: local, capped: false };
  return { n: tl.services, capped: !!tl.servicesCapped };
}

/** v0.10.2551 — "Trace" sekme sayacı. Tam trace: yüklü span sayısı (bugünkü,
 *  ham sayı). Kısmi: "5.000 / 842.617"; gruplu kipte bütün trace (toplam). */
export function traceTabCounter(loaded: number, p: TraceDetailPartial | undefined, grouped: boolean, lang: Lang): string {
  if (!p || p.total <= 0) return String(loaded);
  if (grouped) return count(p.total, lang);
  return `${count(loaded, lang)} / ${count(p.total, lang)}`;
}

/** v0.10.2554 — sunucu grubunun yol halkası (yetim düğümü adsızdır). */
export function groupRowKey(g: { service: string; name: string; orphan?: boolean }): TraceGroupKey {
  return g.orphan ? { service: '', name: '', orphan: true } : { service: g.service, name: g.name };
}

/** v0.10.2554 — yolun satır kimliği (şelalede düğüm anahtarı). Ayırıcılar
 *  servis / span adında bulunmayan denetim karakterleri. */
export function groupPathId(path: TraceGroupKey[]): string {
  return ['g', ...path.map(k => (k.orphan ? '\u0001' : `${k.service}\u0000${k.name}`))].join('\u0002');
}

/** v0.10.2554 — sunucu grubu → klasik şelalenin satırı (sentetik SpanRow):
 *  çubuk grubun ilk başlangıcı – son bitişi; hata varsa satır hatalı. */
export function groupSpanRow(traceId: string, id: string, parentId: string, g: TraceGroup, orphanLabel: string): SpanRow {
  return {
    traceId, spanId: id, parentSpanId: parentId,
    name: g.orphan ? orphanLabel : g.name, kind: '', serviceName: g.service, hostName: '',
    startTime: g.firstNs, endTime: Math.max(g.lastEndNs, g.firstNs), durationMs: Math.max(0, g.lastEndNs - g.firstNs) / 1e6,
    statusCode: g.errors > 0 ? 'error' : 'unset', statusMessage: '',
    attributes: {}, resourceAttributes: {}, events: null, scopeName: '',
  };
}

/** v0.10.2549 — gruplu kipte bildirim: bütün trace gösteriliyor, kaç grupta. */
export function groupedBannerText(total: number, groups: number | undefined, tr: (k: string) => string, lang: Lang): string {
  if (groups === undefined) return tr('traceD.groups.bannerNoGroups').replace('{total}', count(total, lang));
  return tr('traceD.groups.banner').replace('{total}', count(total, lang)).replace('{g}', count(groups, lang));
}

/** v0.10.2548 — örnek span'e atlama imleci: JS sayısı ns'yi ~±128 ns
 *  yuvarlar; 1 µs geri çekilir ki örnek dilimin İÇİNDE kalsın. */
export function sampleCursor(timeNs: number): string {
  return cursorFrom(timeNs - 1_000);
}

export interface TraceHeaderTotals { totalNs: number; spanCount: number; errSpans: number }

/** Başlık ölçüleri. Kısmi trace'te ve MV toplamı varsa toplamlar ondan;
 *  yoksa yüklü listeden (bugünkü davranış). Döngüyle (spread yok). */
export function traceHeaderTotals(spans: SpanRow[], partial?: TraceDetailPartial): TraceHeaderTotals {
  let minT = Infinity;
  let maxT = -Infinity;
  let errs = 0;
  for (const s of spans) {
    if (s.startTime < minT) minT = s.startTime;
    if (s.endTime > maxT) maxT = s.endTime;
    if (spanHasError(s)) errs++;
  }
  const local: TraceHeaderTotals = {
    totalNs: spans.length && Number.isFinite(minT) && Number.isFinite(maxT) ? maxT - minT : 0,
    spanCount: spans.length,
    errSpans: errs,
  };
  const t = partial?.totals;
  if (!t || t.spans <= 0) return local;
  return {
    totalNs: t.endNs > t.startNs ? t.endNs - t.startNs : local.totalNs,
    spanCount: t.spans,
    errSpans: t.errors,
  };
}

export type TraceLoadFailure = 'timeout' | 'tooLarge' | 'other';

/** Yükleme hatasının nedeni (request() hata metninden): ClickHouse zaman
 *  aşımı / istemci süresi / ağ geçidi 504 → timeout; bellek sınırı (241) /
 *  413 → tooLarge; diğerleri ham "yüklenemedi". */
export function traceLoadFailureKind(e: unknown): TraceLoadFailure {
  const msg = (e instanceof Error ? e.message : String(e ?? '')).toLowerCase();
  if (msg.includes('code: 241') || msg.includes('memory limit') || msg.startsWith('http 413')) return 'tooLarge';
  if (msg.includes('code: 159') || msg.includes('timeout') || msg.includes('timed out') || msg.startsWith('http 504')) return 'timeout';
  return 'other';
}

export const TRACE_LOAD_FAILURE_KEY: Record<TraceLoadFailure, string> = {
  timeout: 'traceD.loadFailedTimeout',
  tooLarge: 'traceD.loadFailedTooLarge',
  other: 'traceD.loadFailed',
};
