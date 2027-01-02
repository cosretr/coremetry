// 2026-12-18 — /traces sonuç satırı: trace sayısı + span sayısı.
//
// Trace sayısı ve dalları v0.9.638 / v0.10.520 / v0.10.654'teki gibi (kesin,
// tavanlı, sayılamıyor, yolda). Span kısmı:
//   - sunucu `spans` verdiyse (filtresiz trace_summary_5m yolu): pencere
//     toplamı, kısa biçim; kesin değer title'da; tavanda "(bunlarda N span)".
//   - vermediyse (servis / hata / kök filtresi, sayılamayan şekil, yolda,
//     eski sunucu): ekrandaki satırların spanCount toplamı — trace sayısı
//     pencere toplamıysa "bu sayfada" diye açıkça işaretli.
import { t as tl, tf, type Lang } from '@/lib/i18n';
import { compact, count } from '@/lib/format/number';
import { traceCountReasonHint } from '@/lib/traceCountReason';
import type { TraceCountResponse } from '@/lib/types';
import { pageSpanSum, realSpanTotal } from './traceCountSpans';

const PAGE_SIZE = 50;

interface Props {
  countRes: TraceCountResponse | null;
  rows: ReadonlyArray<{ spanCount?: number | null }>;
  page: number;
  hasMore: boolean;
  lang: Lang;
}

export function TraceCountLine({ countRes, rows, page, hasMore, lang }: Props) {
  const showing = `${rows.length}${hasMore ? '+' : ''}`;
  const pageSpans = pageSpanSum(rows);
  // Ekran toplamı: trace sayısı da ekrandansa düz "N span", pencere
  // toplamının yanındaysa "bu sayfada N span".
  const pagePart = (onPage: boolean) => {
    if (pageSpans === null) return null;
    return (
      <span data-trace-count-spans="page" title={tl('trc.count.pageSpansTip', lang)}>
        {' · '}{tf(onPage ? 'trc.count.pageSpans' : 'trc.count.spans', lang, { n: count(pageSpans, lang) })}
      </span>
    );
  };

  if (countRes?.reason && !hasMore) {
    /* v0.10.520 — liste bitti: kesin toplam listenin kendisinden
       (sayfa × 50 + bu sayfa); sunucu sayımı gerekmez. */
    return (
      <>
        <span title={tl('trc.count.exactTip', lang)}>
          {tf('trc.count.traces', lang, { n: count(page * PAGE_SIZE + rows.length, lang) })}
        </span>
        {pagePart(page > 0)}
      </>
    );
  }
  if (countRes?.reason) {
    return (
      <span title={traceCountReasonHint(countRes.reason, lang)}>
        {tf('trc.count.showingTraces', lang, { n: showing })}{pagePart(false)}{tl('trc.count.noTotal', lang)}
      </span>
    );
  }
  if (countRes) {
    const plus = countRes.atLeast ? '+' : '';
    const spans = realSpanTotal(countRes);
    return (
      <>
        <span title={countRes.atLeast
          ? tf('trc.count.capTip', lang, { n: count(countRes.value, lang) })
          : tl('trc.count.matchTip', lang)}>
          {tf('trc.count.traces', lang, { n: `${count(countRes.value, lang)}${plus}` })}
        </span>
        {spans === null ? pagePart(true) : (
          <span data-trace-count-spans="total"
            title={tf(countRes.atLeast ? 'trc.count.spansCapTip' : 'trc.count.spansTip', lang, { n: count(spans, lang) })}>
            {/* Tavanda span sayısı yalnız SAYILAN trace'lerindir; "+" ile pencere toplamı gibi okunuyordu. */}
            {countRes.atLeast ? ` ${tf('trc.count.spansIn', lang, { n: compact(spans, lang) })}` : ` · ${tf('trc.count.spans', lang, { n: compact(spans, lang) })}`}
          </span>
        )}
      </>
    );
  }
  /* v0.10.654 — sayım yolda (otomatik); link yok. */
  return (
    <span title={tl('trc.count.pending', lang)}>
      {tf('trc.count.showingTraces', lang, { n: showing })}{pagePart(false)}
    </span>
  );
}
