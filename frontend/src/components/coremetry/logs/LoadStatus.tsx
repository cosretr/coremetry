// LoadStatus — v0.10.1834 (Log Search Faz 1 dilim 1.11; audit §5 "akışlı
// yükleme: satırlar / histogram / alan istatistikleri ayrı").
//
// Her iş kendi çipinde: "◌ Satırlar…" → "✓ Satırlar 0,4 sn" (Server-Timing
// `total`, yoksa tarayıcı ölçümü; ipucunda kırılım) / "⚠ … hata" /
// "⊘ … iptal". İşler birbirini BEKLEMEZ — ilk satırlar histogramdan önce
// gelir. "Sorguyu iptal et" uçuştaki her isteği iptal eder (v0.10.1822
// sinyalleri). Düzen kaymaz: çipler sabit en küçük genişlikte, düğme boşta
// `invisible` (yer tutar, odak/okuyucu dışı). aria-live="polite": durum
// değişimi okunur, kesmez. Servis Logs sekmesi kompakt kipte aynı bileşeni
// bağlayacak (dilim 3.10) — /logs'a özgü bilgi taşımaz.
import { Button } from '@/components/shadcn/button';
import type { LoadPhase } from '@/lib/types';
import { formatLoadSec, loadTimingMs, loadTimingTitle } from '@/lib/serverTiming';
import { t, tf, useLang, type Lang } from '@/lib/i18n';

export interface LoadStatusItem {
  key: string;
  label: string;
  /** null = bu iş bu aramada yok (çip çizilmez). */
  phase: LoadPhase | null;
}

export interface LoadStatusProps {
  items: LoadStatusItem[];
  onCancel?: () => void;
}

function chipText(label: string, p: LoadPhase, lang: Lang): string {
  switch (p.state) {
    case 'loading': return `◌ ${label}…`;
    case 'error': return `⚠ ${tf('cosre.flow.errors', lang, { n: label })}`;
    case 'canceled': return `⊘ ${tf('ui.g.canceled', lang, { n: label })}`;
    default: {
      const t = formatLoadSec(loadTimingMs(p.timing), lang);
      return t ? `✓ ${label} ${t}` : `✓ ${label}`;
    }
  }
}

export function LoadStatus({ items, onCancel }: LoadStatusProps) {
  const lang = useLang();
  const shown = items.filter(i => i.phase);
  const busy = shown.some(i => i.phase!.state === 'loading');
  return (
    <span className="inline-flex items-center gap-1.5" data-testid="logs-load-status">
      <span role="status" aria-live="polite" className="inline-flex items-center gap-1.5 text-xs text-muted-foreground">
        {/* v0.10.24xx (CLS) — fazı henüz olmayan iş de YERİNİ tutar (görünmez,
            aynı min-genişlik): çipler sırayla belirdikçe araç çubuğu iki-üç
            satıra sarılıp tabloyu aşağı itiyordu (/logs CLS 0,81). */}
        {items.map(i => !i.phase ? (
          <span key={i.key} aria-hidden className="invisible inline-block min-w-[8.5em] whitespace-nowrap">{chipText(i.label, { state: 'done' }, lang)}</span>
        ) : (
          <span key={i.key} data-phase={i.phase!.state} data-testid={`load-${i.key}`}
            title={i.phase!.state === 'done' ? loadTimingTitle(i.phase!.timing, lang) : undefined}
            className={[
              'inline-block min-w-[8.5em] whitespace-nowrap tabular-nums',
              i.phase!.state === 'error' ? 'text-destructive' : '',
              i.phase!.state === 'loading' ? 'motion-safe:animate-pulse' : '',
            ].filter(Boolean).join(' ')}>
            {chipText(i.label, i.phase!, lang)}
          </span>
        ))}
      </span>
      {onCancel && (
        <Button variant="ghost" size="sm" className={busy ? 'h-6 px-2 text-xs' : 'invisible h-6 px-2 text-xs'}
          aria-hidden={busy ? undefined : true} tabIndex={busy ? undefined : -1}
          onClick={onCancel}>
          {t('logs.x.cancelQuery', lang)}
        </Button>
      )}
    </span>
  );
}
