// tracePartial.ts — v0.10.2544 (operator-reported, prod 2026-12-04): çok
// büyük trace KISMİ açılır. Sunucu (chstore/trace_detail_partial.go) zamana
// göre ilk N span + kök/hata span'lerini döndürür ve `partial` künyesini
// taşır; toplamlar (span, hata, süre) MV'den gelir, kırpılmış listeden
// HESAPLANMAZ. Bu dosya SAF: bildirim metni, başlık toplamları ve yükleme
// hatasının nedeni.

import { count } from '@/lib/format/number';
import type { Lang } from '@/lib/format/lang';
import type { TraceDetailPartial, SpanRow } from '@/lib/types';
import { spanHasError } from '@/lib/otel';

/** Kısmi trace bildirimi (tek satır). Toplam bilinmiyorsa (MV probu yok,
 *  kısmi kip okuma hatasından geldi) ayrı metin. */
export function partialBannerText(p: TraceDetailPartial, tr: (k: string) => string, lang: Lang): string {
  const key = p.total > 0 ? 'traceD.partial.banner' : 'traceD.partial.bannerNoTotal';
  return tr(key)
    .replace('{total}', count(p.total, lang))
    .replace('{n}', count(p.firstN, lang));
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
