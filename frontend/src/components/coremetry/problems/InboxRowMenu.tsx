// InboxRowMenu — Problemler listesi satır ⋯ menüsü (liste şablonu K27 (a), operatör
// onayı 2026-12-18; mockup docs/frontend/mockups/liste-sablonu.html "Problemler").
//
// Bugüne dek satırda dağınık duran altı eylem tek menüde (tablo standardı: eylemler
// tek sağ sütunda, en çok ⋯):
//   Üstlen (+ Atananı değiştir…)  ← İlgilenen hücresindeki AssigneeCell "Take it" /
//                                    rozete tıkla-yeniden ata
//   Gerçek problem · Problem değil ← İlgilenen hücresindeki hover düğmeleri (pv-row)
//   Sinyalleri göster / gizle      ← Kanıt hücresindeki ProblemSignalsToggle
//   Servise git                    ← Servis hücresindeki bağlantı (hücre bağlantısı da kalır)
//   Bu takıma süz                  ← Ekip hücresindeki tıkla-süz çipi (TeamCell)
// Rol kuralı bugünküyle aynı: Üstlen / yeniden ata ve karar eylemleri yalnız editor+
// (sunucu da kapalı); viewer okuma eylemlerini (sinyaller, servis, takım süzgeci) görür.
// Karar durumu ve atanan hücrede yazı olarak kalır (viewer durumu oradan okur).
//
// Satır tıkı tetiklenmez: menü kabı click / keydown / mousedown / auxclick olaylarını
// durdurur (portal içeriği de React ağacında buradan geçer — CellFilterMenu emsali);
// Esc hariç (aşağıda stopKey).
// Klavye: tetik gerçek bir düğme (Tab durağı, Enter / Space / ↓ açar, Esc kapatır).
import { Fragment, useRef, useState, type KeyboardEvent, type SyntheticEvent } from 'react';
import { Link } from 'react-router';
import { MoreHorizontal } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import { NoiseReasonPopover } from '@/components/NoiseReasonButton';
import type { InboxRowAction } from './inboxRowActions';

const stop = (e: SyntheticEvent) => e.stopPropagation();
// Esc geçer: gerekçe diyaloğu (ui/Popover kind="dialog") bu kabın içinde ve kendi Esc'i
// yok — kapanış document'taki tek Esc katmanından (lib/keyboard) gelir; burada durdurulan
// Esc oraya hiç ulaşmaz ve diyalog açık kalırdı. Radix menünün Esc'i yakalama fazında
// koşar ve preventDefault çağırır, katman yığını onu yok sayar.
const stopKey = (e: KeyboardEvent) => { if (e.key !== 'Escape') e.stopPropagation(); };

export function InboxRowMenu({ label, actions, signalsControls, signalsOpen, isAdmin }: {
  /** Erişilebilir ad: "Satır eylemleri: <başlık>". */
  label: string;
  actions: InboxRowAction[];
  /** Sinyal satırının kimliği (aria-controls). */
  signalsControls?: string;
  signalsOpen?: boolean;
  /** Gerekçe diyaloğunda "kalıcı gizle" yalnız admin'e. */
  isAdmin: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [noiseOpen, setNoiseOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  // Gerekçe diyaloğu açılacaksa Radix'in kapanışta odağı tetiğe döndürmesi engellenir:
  // diyalog (ui/Popover kind="dialog") odak dışarı çıkınca kapanır.
  const toNoise = useRef(false);
  const noise = actions.find(a => a.key === 'noise');
  if (actions.length === 0) return <span className="cell-faint">—</span>;
  return (
    <span className="inline-flex" onClick={stop} onKeyDown={stopKey} onMouseDown={stop} onAuxClick={stop} data-row-menu="">
      <DropdownMenu open={open} onOpenChange={setOpen} modal={false}>
        <DropdownMenuTrigger asChild>
          <Button ref={trigger} size="icon-xs" variant="ghost" aria-label={label} title={label}>
            <MoreHorizontal aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56"
          onCloseAutoFocus={e => { if (toNoise.current) { e.preventDefault(); toNoise.current = false; } }}>
          {actions.map(a => (
            <Fragment key={a.key}>
              {a.separated && <DropdownMenuSeparator />}
              {a.href ? (
                <DropdownMenuItem asChild disabled={a.disabled} data-action={a.key}>
                  <Link to={a.href}>{a.label}</Link>
                </DropdownMenuItem>
              ) : (
                <DropdownMenuItem disabled={a.disabled} data-action={a.key}
                  {...(a.key === 'signals' && signalsControls ? { 'aria-controls': signalsControls, 'aria-expanded': !!signalsOpen } : {})}
                  onSelect={() => {
                    if (a.key === 'noise') { toNoise.current = true; setNoiseOpen(true); return; }
                    a.run?.();
                  }}>
                  {a.label}
                </DropdownMenuItem>
              )}
            </Fragment>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {noise && (
        <NoiseReasonPopover anchorRef={trigger} open={noiseOpen} isAdmin={isAdmin}
          onClose={() => setNoiseOpen(false)} onConfirm={c => noise.run?.(c)} />
      )}
    </span>
  );
}
