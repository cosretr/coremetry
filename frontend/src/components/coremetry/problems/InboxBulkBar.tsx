// InboxBulkBar — Problemler listesi toplu eylem çubuğu (liste şablonu K24 (a), operatör
// onayı 2026-12-18; mockup docs/frontend/mockups/liste-sablonu.html `ttop bulk`).
//
// Seçim varken tablo üstü şeridinin (sayım cümlesi + rozetler) YERİNE geçer —
// ListPage `bulkBar` yuvası; seçim boşalınca şerit geri gelir. Eskiden süzgeç satırı
// ile sayım cümlesi arasında ayrı bir satırdı (v0.9.252).
//
// Tek dolu düğme "Onayla (N)" (tablo standardı T8: çubukta tek birincil). Kalıcı sil
// sessiz yıkıcı katman (`ghost-danger`, mockup `b gh sm dng`; eskiden dolu `danger`)
// ve onay diyaloğu arkasında. Dar ekranda (≤640 px, Tailwind `max-sm`) "Gerçek problem",
// "Problem değil" ve "Kalıcı sil" tek "⋯" menüsüne katlanır; Onayla ve Kapat görünür
// kalır. Roller bugünküyle aynı: karar + Kapat editor / admin, Kalıcı sil yalnız admin.
//
// Kapsam bugünkü gibi açık: problem ve exception grubunun onay durumu var, anomali
// susturma ister — atlanacak satır sayısı yüksek sesle söylenir (v0.9.252 gerekçesi).
import { useRef, useState } from 'react';
import { MoreHorizontal } from 'lucide-react';
import { Button } from '@/components/ui';
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription,
  AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { NoiseReasonButton, NoiseReasonPopover, type NoiseReasonChoice } from '@/components/NoiseReasonButton';
import { t, tf, type Lang } from '@/lib/i18n';

export interface InboxBulkBarProps {
  lang: Lang;
  /** Seçili satır sayısı (> 0 iken çizilir). */
  count: number;
  /** Onaylanabilen (problem + exception grubu) satır sayısı. */
  ackable: number;
  /** Kapat / Kalıcı sil kapsamı. */
  closeable: number;
  /** Karar yazılabilen (imzalı) satır sayısı. */
  verdictable: number;
  busy: boolean;
  note: string | null;
  /** editor / admin: karar + Kapat. */
  canTriage: boolean;
  /** yalnız admin: Kalıcı sil, "kalıcı gizle". */
  isAdmin: boolean;
  onAck: () => void;
  onVerdict: (v: 'real' | 'noise', noise?: NoiseReasonChoice) => void;
  onResolve: () => void;
  onDelete: () => void;
  onClear: () => void;
}

export function InboxBulkBar(p: InboxBulkBarProps) {
  const { lang } = p;
  const [delOpen, setDelOpen] = useState(false); // v0.10.1777 kalıcı sil onayı
  const [moreOpen, setMoreOpen] = useState(false);
  const [noiseOpen, setNoiseOpen] = useState(false);
  const moreRef = useRef<HTMLButtonElement>(null);
  const toDialog = useRef(false);
  const skipped = p.count - p.ackable;
  const verdictOff = p.verdictable === 0 || p.busy;
  const closeOff = p.closeable === 0 || p.busy;
  const realLabel = tf('inbox.bulk.real', lang, { c: p.verdictable });
  const noiseLabel = tf('inbox.bulk.noise', lang, { c: p.verdictable });
  const delLabel = tf('inbox.bulk.delete', lang, { c: p.closeable });
  const hasMore = p.canTriage || p.isAdmin;
  return (
    <div className="bulk-bar" role="group" aria-label={tf('inbox.bulk.selected', lang, { c: p.count })} data-testid="inbox-bulk-bar">
      <span className="bulk-bar-count">{tf('inbox.bulk.selected', lang, { c: p.count })}</span>
      <span className="bulk-bar-meta">
        {tf('inbox.bulk.ackable', lang, { c: p.ackable })}
        {/* Onay yolu yalnız problem + exception grubunda; anomali susturma ister, eski incident emekli (v0.10.2075). */}
        {skipped > 0 && tf('inbox.bulk.skipped', lang, { c: skipped })}
      </span>
      <span className="flex flex-wrap items-center gap-2">
        <Button variant="primary" size="sm" disabled={p.ackable === 0} onClick={p.onAck} loading={p.busy}>
          {tf('inbox.bulk.ack', lang, { c: p.ackable })}
        </Button>
        {/* v0.10.1531 (R3, D1) — toplu triyaj; yalnız editor/admin (sunucu da kapalı). */}
        {p.canTriage && (
          <span className="contents max-sm:hidden" data-bulk-wide="">
            <Button variant="secondary" size="sm" disabled={verdictOff} onClick={() => p.onVerdict('real')}>{realLabel}</Button>
            <NoiseReasonButton label={noiseLabel} isAdmin={p.isAdmin} disabled={verdictOff}
              onConfirm={c => p.onVerdict('noise', c)} />
          </span>
        )}
        {p.canTriage && (
          <Button variant="secondary" size="sm" disabled={closeOff} onClick={p.onResolve} data-testid="bulk-resolve">
            {tf('inbox.bulk.close', lang, { c: p.closeable })}
          </Button>
        )}
        {p.isAdmin && (
          <span className="contents max-sm:hidden" data-bulk-wide="">
            <Button variant="ghost-danger" size="sm" disabled={closeOff} onClick={() => setDelOpen(true)} data-testid="bulk-delete">
              {delLabel}
            </Button>
          </span>
        )}
        {/* Dar ekran: katlanan eylemler tek ⋯ menüsünde (mockup `only-n`). */}
        {hasMore && (
          <span className="contents sm:hidden" data-bulk-narrow="">
            <DropdownMenu open={moreOpen} onOpenChange={setMoreOpen} modal={false}>
              <DropdownMenuTrigger asChild>
                <Button ref={moreRef} variant="secondary" size="sm" aria-label={t('inbox.bulk.more', lang)} title={t('inbox.bulk.more', lang)}>
                  <MoreHorizontal size={14} aria-hidden="true" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end"
                onCloseAutoFocus={e => { if (toDialog.current) { e.preventDefault(); toDialog.current = false; } }}>
                {p.canTriage && (
                  <>
                    <DropdownMenuItem disabled={verdictOff} onSelect={() => p.onVerdict('real')}>{realLabel}</DropdownMenuItem>
                    <DropdownMenuItem disabled={verdictOff} onSelect={() => { toDialog.current = true; setNoiseOpen(true); }}>{noiseLabel}</DropdownMenuItem>
                  </>
                )}
                {p.isAdmin && (
                  <DropdownMenuItem variant="destructive" disabled={closeOff} onSelect={() => { toDialog.current = true; setDelOpen(true); }}>{delLabel}</DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
            {p.canTriage && (
              <NoiseReasonPopover anchorRef={moreRef} open={noiseOpen} isAdmin={p.isAdmin}
                onClose={() => setNoiseOpen(false)} onConfirm={c => p.onVerdict('noise', c)} />
            )}
          </span>
        )}
      </span>
      <span className="ml-auto flex items-center gap-2">
        {p.note && <span className="bulk-bar-meta">{p.note}</span>}
        <Button variant="ghost" size="sm" disabled={p.busy} onClick={p.onClear}>
          {t('inbox.bulk.clear', lang)}
        </Button>
      </span>
      <AlertDialog open={delOpen} onOpenChange={setDelOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{tf('inbox.del.title', lang, { c: p.closeable })}</AlertDialogTitle>
            <AlertDialogDescription>{t('inbox.del.body', lang)}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('inbox.del.cancel', lang)}</AlertDialogCancel>
            <AlertDialogAction onClick={p.onDelete} data-testid="bulk-delete-confirm">{t('inbox.del.confirm', lang)}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
