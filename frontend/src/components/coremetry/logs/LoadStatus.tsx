// LoadStatus — v0.10.1834 (Log Search Faz 1 dilim 1.11). 2026-12-31 (Discover
// düzeni): dört çip yerine TEK özet. Yüklenirken "2/4 yükleniyor · İptal",
// bitince "✓ 0,4 sn" (en uzun iş; işler birbirini beklemez), hatada işin adı
// açıkta. Tıklayınca her işin kendi süresi (Server-Timing `total`, yoksa
// tarayıcı ölçümü; ipucunda kırılım). "İptal" uçuştaki her isteği iptal eder
// (v0.10.1822 sinyalleri). En küçük genişlik sabit: yazı değişince satır kaymaz.
import { useState } from 'react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { Button } from '@/components/shadcn/button';
import type { LoadPhase } from '@/lib/types';
import { formatLoadSec, loadTimingMs, loadTimingTitle } from '@/lib/serverTiming';
import { t, tf, useLang, type Lang } from '@/lib/i18n';

export interface LoadStatusItem {
  key: string;
  label: string;
  /** null = bu iş bu aramada yok (listede çizilmez). */
  phase: LoadPhase | null;
}

export interface LoadStatusProps {
  items: LoadStatusItem[];
  onCancel?: () => void;
}

function itemText(label: string, p: LoadPhase, lang: Lang): string {
  switch (p.state) {
    case 'loading': return `◌ ${label}…`;
    case 'error': return `⚠ ${tf('cosre.flow.errors', lang, { n: label })}`;
    case 'canceled': return `⊘ ${tf('ui.g.canceled', lang, { n: label })}`;
    default: {
      const s = formatLoadSec(loadTimingMs(p.timing), lang);
      return s ? `✓ ${label} ${s}` : `✓ ${label}`;
    }
  }
}

/** Özet yazısı — SAF. Sıra: hata (işin adıyla) > yükleniyor > iptal > süre. */
export function loadSummary(items: readonly LoadStatusItem[], lang: Lang): { text: string; tone: 'busy' | 'error' | 'canceled' | 'done' } | null {
  const shown = items.filter((i): i is LoadStatusItem & { phase: LoadPhase } => i.phase !== null);
  if (shown.length === 0) return null;
  const failed = shown.filter(i => i.phase.state === 'error');
  if (failed.length > 0) return { tone: 'error', text: `⚠ ${tf('cosre.flow.errors', lang, { n: failed.map(i => i.label).join(', ') })}` };
  const left = shown.filter(i => i.phase.state === 'loading').length;
  if (left > 0) return { tone: 'busy', text: tf('logs.ls.busy', lang, { n: shown.length - left, total: shown.length }) };
  if (shown.some(i => i.phase.state === 'canceled')) return { tone: 'canceled', text: `⊘ ${t('logs.ls.canceled', lang)}` };
  const ms = shown.map(i => (i.phase.state === 'done' ? loadTimingMs(i.phase.timing) : undefined)).filter((v): v is number => v !== undefined);
  return { tone: 'done', text: ms.length > 0 ? `✓ ${formatLoadSec(Math.max(...ms), lang)}` : '✓' };
}

const TONE = { busy: 'text-(--text2)', error: 'text-destructive', canceled: 'text-(--text2)', done: 'text-status-ok' } as const;

export function LoadStatus({ items, onCancel }: LoadStatusProps) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const sum = loadSummary(items, lang);
  const busy = items.some(i => i.phase?.state === 'loading');
  return (
    <span className="inline-flex min-w-40 items-center justify-end whitespace-nowrap" data-testid="logs-load-status">
      <span role="status" aria-live="polite" className="sr-only">{sum?.text}</span>
      {sum && (
        <Popover open={open} onOpenChange={setOpen}>
          <PopoverTrigger asChild>
            <Button variant="ghost" size="xs" className={`tabular-nums ${TONE[sum.tone]}`} title={t('logs.ls.title', lang)}
              data-testid="logs-load-summary" data-tone={sum.tone}>{sum.text}</Button>
          </PopoverTrigger>
          <PopoverContent align="end" aria-label={t('logs.ls.title', lang)} className="grid w-auto gap-1 p-3 text-[length:var(--fs-sm)] tabular-nums">
            {items.map(i => i.phase && (
              <span key={i.key} data-phase={i.phase.state} data-testid={`load-${i.key}`}
                title={i.phase.state === 'done' ? loadTimingTitle(i.phase.timing, lang) : undefined}
                className={i.phase.state === 'error' ? 'text-destructive' : undefined}>
                {itemText(i.label, i.phase, lang)}
              </span>
            ))}
          </PopoverContent>
        </Popover>
      )}
      {busy && onCancel && (
        <Button variant="ghost" size="xs" onClick={onCancel} title={t('logs.x.cancelQuery', lang)} data-testid="logs-load-cancel">
          {t('logs.qb.cancel', lang)}
        </Button>
      )}
    </span>
  );
}
