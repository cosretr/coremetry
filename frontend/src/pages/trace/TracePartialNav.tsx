// TracePartialNav.tsx — v0.10.2548 (operatör onayı 2026-12-04): kısmi açılan
// dev trace'te kalan span'lere ulaşım. Zaman şeridi (kova başına span / hata,
// GET /api/traces/{id}/timeline) + dilim gezinmesi ("Önceki N" / "Sonraki N",
// imleç sunucudan). Kovaya tıklamak o anın dilimini açar. Trace.tsx tembel
// yükler; 50.000 altı trace'te hiç mount edilmez (istek de atılmaz).
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { Button } from '@/components/ui/Button';
import { useT, useLang, tf } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { tsShort } from '@/lib/format/time';
import { cursorFrom } from '@/lib/traceCursor';
import type { TraceDetailPartial } from '@/lib/types';
import { bucketInPage, pageRangeText } from './tracePartial';

const BAR_H = 40;

export default function TracePartialNav({ traceId, partial, onCursor }: {
  traceId: string;
  partial: TraceDetailPartial;
  onCursor: (cursor: string) => void;
}) {
  const tr = useT();
  const lang = useLang();
  const q = useQuery({
    queryKey: ['trace-timeline', traceId],
    queryFn: ({ signal }) => api.traceTimeline(traceId, signal),
    staleTime: 60_000,
  });
  const tl = q.data;
  let max = 1;
  for (const b of tl?.buckets ?? []) if (b.spans > max) max = b.spans;
  const page = partial.page;
  const n = count(partial.firstN, lang);
  return (
    <div className="trace-nav" data-testid="trace-partial-nav">
      <div className="trace-nav__strip" role="group" aria-label={tr('traceD.nav.stripAria')} data-testid="trace-timeline">
        {q.isError && <span className="trace-nav__note">{tr('traceD.nav.error')}</span>}
        {tl?.buckets.map(b => {
          const h = b.spans > 0 ? Math.max(2, Math.round((b.spans / max) * BAR_H)) : 0;
          const he = b.errors > 0 ? Math.max(2, Math.round((b.errors / max) * BAR_H)) : 0;
          const label = tf('traceD.nav.bucket', lang, { time: tsShort(b.startNs), n: count(b.spans, lang), e: count(b.errors, lang) });
          return (
            <Button key={b.startNs} variant="ghost" size="xs" className="trace-nav__bucket"
              active={bucketInPage(b.startNs, tl.bucketNs, page)}
              aria-label={label} title={label} disabled={b.spans === 0}
              onClick={() => onCursor(cursorFrom(b.startNs))}>
              <svg viewBox={`0 0 4 ${BAR_H}`} preserveAspectRatio="none" aria-hidden="true" focusable="false">
                <rect className="trace-nav__bar" x="0" y={BAR_H - h} width="4" height={h} />
                {he > 0 && <rect className="trace-nav__err" x="0" y={BAR_H - he} width="4" height={he} />}
              </svg>
            </Button>
          );
        })}
      </div>
      <div className="trace-nav__pager">
        <Button variant="secondary" size="sm" disabled={!page?.prev} data-testid="trace-page-prev"
          onClick={() => page?.prev && onCursor(page.prev)}>
          {tr('traceD.nav.prev').replace('{n}', n)}
        </Button>
        <span className="trace-nav__range" data-testid="trace-page-range">{pageRangeText(partial, tr, lang)}</span>
        <Button variant="secondary" size="sm" disabled={!page?.next} data-testid="trace-page-next"
          onClick={() => page?.next && onCursor(page.next)}>
          {tr('traceD.nav.next').replace('{n}', n)}
        </Button>
        {page?.cursor && (
          <Button variant="ghost" size="sm" data-testid="trace-page-first" onClick={() => onCursor('')}>
            {tr('traceD.nav.first')}
          </Button>
        )}
      </div>
    </div>
  );
}
