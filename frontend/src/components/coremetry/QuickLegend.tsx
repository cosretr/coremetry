// QuickLegend — grafik altındaki kısa, tıklanır lejant (servis sekmeleri, 2027-01-02 onaylı örnek).
// Tık yalnız o seriyi bırakır, Ctrl/Cmd-tık gizler / gösterir; tam ad ipucunda. Sayılar "Seri (N)" tablosunda.
import type { ReactNode } from 'react';
import { Button } from '@/components/shadcn/button';
import { shortSeriesName } from '@/lib/chart/shortSeriesName';
import { t, useLang } from '@/lib/i18n';

/** En çok bu kadar seri; kalanı "+N" ile tabloda. */
export const QUICK_LEGEND_MAX = 8;

export function QuickLegend({ names, fullNames, vis, namePrefix, swatch, onPick, onHover, onMore }: {
  names: string[]; fullNames: (string | undefined)[]; vis: boolean[]; namePrefix?: string;
  swatch: (i: number) => ReactNode;
  onPick: (i: number, toggle: boolean) => void;
  onHover: (name: string | null, leaving?: string) => void;
  /** Tabloyu açar; verilmezse "+N" çizilmez (tablo zaten açık). */
  onMore?: () => void;
}) {
  const lang = useLang();
  const isolated = vis.some(v => v === false);
  const rest = names.length - QUICK_LEGEND_MAX;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 mb-2" role="group" aria-label={t('legend.series', lang)}>
      {names.slice(0, QUICK_LEGEND_MAX).map((n, i) => (
        <Button key={`${i}:${n}`} variant="link" size="xs" className="h-5 px-0 min-w-0 max-w-full font-normal"
          title={fullNames[i] || n} aria-pressed={isolated && vis[i] !== false}
          style={{ opacity: vis[i] === false ? 0.35 : 1, color: 'var(--text)' }}
          onMouseEnter={() => onHover(n)} onMouseLeave={() => onHover(null, n)}
          onFocus={() => onHover(n)} onBlur={() => onHover(null, n)}
          onClick={e => onPick(i, e.ctrlKey || e.metaKey)}>
          {swatch(i)}
          <span className="truncate">{shortSeriesName(n, namePrefix)}</span>
        </Button>
      ))}
      {rest > 0 && onMore && <Button variant="link" size="xs" className="h-5 px-0" style={{ color: 'var(--accent2)' }} onClick={onMore}>+{rest}</Button>}
    </div>
  );
}
