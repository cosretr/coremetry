import { t, tf } from '@/lib/i18n';
import { useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react';
import { Chip } from '@/components/ui/Chip';
import { MenuItem } from '@/components/ui/Menu';
import { Popover } from '@/components/ui/Popover';
import { count } from '@/lib/format/number';
import '@/styles/cosreChat.css';
import { COSRE_LANG, tCosre } from './capabilityHints';
import {
  CHAT_RANGE_PRESETS, contextAddKeys, rangePresetChecked, rangePresetLabel,
  type ChatRequestContext, type ContextBarItem, type ContextKey,
} from './chatContextScope';

// ChatContextBar — v0.10.1274 (CoSRE adım 5): composer'daki aktif bağlam şeridi.
// Öğeler chatContextScope.contextBarItems'tan (saf); ✕ öğeyi bu konuşmanın
// isteklerinden çıkarır (durum cosreAsk'te). Öğe yoksa hiçbir şey çizilmez.
//
// v0.10.2536 (chat audit §5) — `picker` verilince aralık / Problem penceresi ve
// ortam çipleri tıklanır: hazır seçenekli menü (ui/Popover + MenuItem, model
// seçicisiyle aynı ilkel; klavye: Enter/Space/↑↓ açar, menüde ↑↓ Home End,
// Esc kapatır ve odak çipe döner; seçili satır ✓ ile işaretli). Seçim konuşmaya bağlı geçersiz kılma
// (cosreAsk pickCtxRange / pickCtxEnv). Bağlamda pencere ya da ortam yoksa
// (✕ ile çıkarılmış ya da tam sayfa kipi) "+ Zaman aralığı" / "+ Ortam"
// ekleme çipleri. Tek ortam varsa ortam çipi menüsüz (bugünkü gibi); ekleme
// çipi o ortamı doğrudan uygular.

export interface ContextBarPicker {
  /** Gönderilecek bağlam (menüde işaretli satır). */
  current: ChatRequestContext;
  envOptions: readonly string[];
  /** Sunucu listesinin dışında kalan ortam sayısı (0 = liste tam). */
  envTruncated?: number;
  envFailed?: boolean;
  onPickRange: (preset: string) => void;
  onPickEnv: (env: string) => void;
}

type MenuKind = 'range' | 'env';

function MenuChip({ kind, label, title, removeLabel, onRemove, picker, add, stale }: {
  stale?: boolean;
  kind: MenuKind;
  label: ReactNode;
  title: string;
  removeLabel?: string;
  onRemove?: () => void;
  picker: ContextBarPicker;
  add?: boolean;
}) {
  const ref = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const pick = (fn: () => void) => { setOpen(false); fn(); ref.current?.focus({ preventScroll: true }); };
  const onKeyDown = (e: ReactKeyboardEvent<HTMLButtonElement>) => {
    if (open) return;
    if (e.key === 'ArrowUp' || e.key === 'ArrowDown') { e.preventDefault(); setOpen(true); }
  };
  const menuLabel = tCosre(kind === 'range' ? 'cosre.ctx.rangeMenu' : 'cosre.ctx.envMenu');
  return (
    <>
      <Chip ref={ref} pill size="sm" title={title} onClick={() => setOpen(o => !o)} onKeyDown={onKeyDown}
        aria-haspopup="menu" aria-expanded={open} data-ctx-pick={kind} data-ctx-add={add ? '' : undefined}
        data-ctx-stale={stale ? '' : undefined}
        onRemove={onRemove} removeLabel={removeLabel}>
        {label}<span className="cm-context-bar__caret" aria-hidden="true">▾</span>
      </Chip>
      <Popover anchorRef={ref} open={open} onClose={() => setOpen(false)} kind="menu" ariaLabel={menuLabel}
        width={220} placement={{ prefer: 'top', align: 'start' }}
        initialFocus='[role="menuitemradio"][aria-checked="true"]'>
        {kind === 'range'
          ? CHAT_RANGE_PRESETS.map(p => (
            <MenuItem key={p} role="menuitemradio" aria-checked={rangePresetChecked(picker.current, p)}
              icon={rangePresetChecked(picker.current, p) ? '✓' : ''}
              data-range={p} onClick={() => pick(() => picker.onPickRange(p))}>
              {rangePresetLabel(p)}
            </MenuItem>
          ))
          : picker.envOptions.map(v => (
            <MenuItem key={v} role="menuitemradio" aria-checked={picker.current.env === v}
              icon={picker.current.env === v ? '✓' : ''}
              data-env={v} onClick={() => pick(() => picker.onPickEnv(v))}>
              <span className="mono">{v}</span>
            </MenuItem>
          ))}
        {kind === 'env' && (picker.envTruncated ?? 0) > 0 && (
          <div className="cell-hint cm-context-bar__more">
            {tCosre('cosre.ctx.envMore').replace('{n}', count(picker.envTruncated, COSRE_LANG))}
          </div>
        )}
      </Popover>
    </>
  );
}

export function ChatContextBar({ items, onRemove, picker }: {
  items: readonly ContextBarItem[];
  onRemove: (key: ContextKey) => void;
  /** v0.10.2536 — verilmezse şerit bugünkü gibi yalnız ✕'lı çipler. */
  picker?: ContextBarPicker;
}) {
  const envCount = picker?.envOptions.length ?? 0;
  const adds = picker ? contextAddKeys(items, envCount) : [];
  if (items.length === 0 && adds.length === 0) return null;
  const removeLabel = (it: ContextBarItem) => `${it.label} bağlamını bu konuşmadan çıkar`;
  return (
    <div className="cm-context-bar" role="group" aria-label="Aktif bağlam">
      <span className="cell-hint" aria-hidden="true">Bağlam:</span>
      {items.map(it => {
        const kind: MenuKind | null = !picker ? null
          : it.key === 'range' || it.key === 'problem' ? 'range'
            : it.key === 'env' && envCount > 1 ? 'env' : null;
        if (picker && kind) {
          return (
            <MenuChip key={it.key} kind={kind} label={it.label} picker={picker} stale={it.stale}
              title={`${it.title} — ${tCosre(kind === 'range' ? 'cosre.ctx.changeRange' : 'cosre.ctx.changeEnv')}`}
              onRemove={() => onRemove(it.key)} removeLabel={removeLabel(it)} />
          );
        }
        if (it.fixed) { // v0.10.2550 — salt okunur (konuşma kapsamı)
          return <Chip key={it.key} pill size="sm" title={it.title} data-ctx-key={it.key}>{it.label}</Chip>;
        }
        return (
          <Chip key={it.key} pill size="sm" title={it.title} onRemove={() => onRemove(it.key)}
            removeLabel={removeLabel(it)}>{it.label}</Chip>
        );
      })}
      {picker && adds.map(k => (k === 'env' && envCount === 1
        ? (
          <Chip key="add-env" pill size="sm" data-ctx-add="" data-ctx-pick="env" title={tCosre('cosre.ctx.addEnvTitle')}
            onClick={() => picker.onPickEnv(picker.envOptions[0])}>{tCosre('cosre.ctx.addEnv')}</Chip>
        )
        : (
          <MenuChip key={`add-${k}`} kind={k} add picker={picker}
            label={tCosre(k === 'range' ? 'cosre.ctx.addRange' : 'cosre.ctx.addEnv')}
            title={tCosre(k === 'range' ? 'cosre.ctx.addRangeTitle' : 'cosre.ctx.addEnvTitle')} />
        )))}
      {picker?.envFailed && <span className="cell-hint" role="alert">{tf('readErr.short', COSRE_LANG, { name: t('unread.envList', COSRE_LANG) })}</span>}
    </div>
  );
}
