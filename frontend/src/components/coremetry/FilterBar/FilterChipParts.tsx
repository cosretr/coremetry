// coremetry/FilterBar/FilterChipParts — filtre çubuğu FAZ 3 (mockup onaylı,
// docs/frontend/mockups/filtre-cubugu.html). Üç parçalı çip: alan | işleç |
// değer; her parça GERÇEK düğme, çipte görünen tek eylem ×.
//   · alan → eylem menüsü (karar 10): Değerleri düzenle, Alanı değiştir…,
//     Tersine çevir, Kopyala, Devre dışı bırak, (Sabitle), Kaldır;
//   · işleç → alanın türüne uyan işleçler, açık adla (menuitemradio; seçimde
//     kapanır). Alana uymayan işleç gösterilmez; çipin MEVCUT işleci hep var;
//   · değer → FilterValuePicker (çoklu seçim; Esc atar, dışarı / Tab / Tamam
//     uygular). Değer listesi boşaltılıp kapatılırsa çip kaldırılır (Geri al
//     çağıranın).
// Çevrilemeyen ifade ("ham" çip, lib/filterChipExpr exprToChip ret): parçalar
// metin, menüde yalnız Kopyala / Kaldır; ifade çağıranda AYNEN uygulanır.
// Durum çağıranda: her eylem onChange(yeni çip) / onRemove(). Menüden açılan
// parça (değer / alan) menü kapanışında açık kalır; menü odağı geri çalmaz.
import { useState, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import {
  DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel,
  DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/coremetry/overlay';
import {
  chipValues, chipWith, isMultiValuePartOp, isNoValuePartOp, negateOp, normalizeArity,
  type FilterPartChip, type FilterPartOp,
} from '@/lib/filterChipExpr';
import { t as tl, tf, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';
import { FilterFieldPicker } from './FilterFieldPicker';
import { FilterValuePicker } from './FilterValuePicker';
import { PartPopover } from './partShared';
import { keepFocusInLayer, opName, opShort, typeName, type FilterFieldSource, type ValueDraft } from './fbParts';

export type { FilterPartChip, FilterPartOp } from '@/lib/filterChipExpr';

export interface FilterChipRaw {
  /** İşlecin olduğu gibi metni (`>`, `=` …). */
  opText: string;
  valueText: string;
  /** Neden düzenlenemiyor (görünen metin). */
  reason: string;
}

export interface FilterChipPartsProps {
  chip: FilterPartChip;
  raw?: FilterChipRaw;
  /** Görünen ad eşlemesi (statement #…, operation shape); düzenleme ham değeri taşır. */
  display?: { key?: string; value?: string };
  title?: string;
  pending?: boolean;
  source: FilterFieldSource;
  canPin?: boolean;
  onChange(chip: FilterPartChip): void;
  onRemove(): void;
  onCopy?(): void;
  /** Odak yönetimi için (× sonrası sonraki çip). */
  index?: number;
}

type Open = null | 'menu' | 'op' | 'value' | 'field';

const PART = 'h-full rounded-none border-0 border-l border-(--divider) px-2 text-xs font-normal shadow-none first:border-l-0 hover:bg-(--bg3) aria-expanded:bg-(--bg3) bg-transparent';
const flagsOf = (c: FilterPartChip) => ({ ...(c.pinned ? { pinned: true } : {}), ...(c.disabled ? { disabled: true } : {}) });
const same = (a: FilterPartChip, b: FilterPartChip) =>
  a.key === b.key && a.op === b.op && chipValues(a).join('\u001f') === chipValues(b).join('\u001f');

export function FilterChipParts({ chip, raw, display, title, pending, source, canPin, onChange, onRemove, onCopy, index }: FilterChipPartsProps) {
  const lang = useLang();
  const [open, setOpen] = useState<Open>(null);
  const [vkey, setVkey] = useState(chip.key);
  const [vd, setVd] = useState<ValueDraft>({ op: chip.op, values: chipValues(chip) });

  const values = chipValues(chip);
  const neg = negateOp(chip.op);
  const keyText = display?.key ?? chip.key;
  const valueText = display?.value ?? (values.length ? values.join(', ') : '');
  const text = raw ? `${chip.key} ${raw.opText} ${raw.valueText}`.trim()
    : `${chip.key} ${opName(chip.op, lang)}${isNoValuePartOp(chip.op) ? '' : ' ' + values.join(', ')}`;
  const emit = (c: FilterPartChip) => { if (!same(c, chip) || !!c.disabled !== !!chip.disabled || !!c.pinned !== !!chip.pinned) onChange(c); };

  const openValue = (key: string, d: ValueDraft) => { setVkey(key); setVd(d); setOpen('value'); };
  const commitValue = (d: ValueDraft) => {
    setOpen(null);
    const op = normalizeArity(d.op, d.values.length);
    if (!isNoValuePartOp(op) && d.values.length === 0) { onRemove(); return; }
    emit({ ...chipWith(vkey, op, d.values), ...flagsOf(chip) });
  };
  const pickOp = (o: FilterPartOp) => {
    if (isNoValuePartOp(o)) { emit({ ...chipWith(chip.key, o, []), ...flagsOf(chip) }); return; }
    if ((o === 'in' || o === '!in') && values.length < 2) { openValue(chip.key, { op: o, values }); return; }
    const next = isMultiValuePartOp(o) ? values : values.slice(0, 1);
    if (!next.length) { openValue(chip.key, { op: o, values: [] }); return; }
    emit({ ...chipWith(chip.key, isMultiValuePartOp(o) ? normalizeArity(o, next.length) : o, next), ...flagsOf(chip) });
  };
  const pickField = (key: string) => {
    const allowed = source.opsFor(key, undefined).flat();
    const op: FilterPartOp = allowed.includes(chip.op) ? chip.op : '=';
    if (isNoValuePartOp(op)) { setOpen(null); emit({ ...chipWith(key, op, []), ...flagsOf(chip) }); return; }
    // Mockup: alan seçilince değer adımı açılır; mevcut değerler taslakta kalır (kayıp yok).
    openValue(key, { op, values: isMultiValuePartOp(op) ? values : values.slice(0, 1) });
  };

  const menuItems: ReactNode = raw ? (
    <>
      <DropdownMenuItem onSelect={() => onCopy?.()}>{tl('fb.menu.copy', lang)}</DropdownMenuItem>
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" onSelect={onRemove}>{tl('fb.menu.remove', lang)}</DropdownMenuItem>
    </>
  ) : (
    <>
      {!isNoValuePartOp(chip.op) && (
        <DropdownMenuItem onSelect={() => openValue(chip.key, { op: chip.op, values })}>{tl('fb.menu.edit', lang)}</DropdownMenuItem>
      )}
      <DropdownMenuItem onSelect={() => setOpen('field')}>{tl('fb.menu.field', lang)}</DropdownMenuItem>
      <DropdownMenuItem disabled={!neg} title={neg ? undefined : tl('fb.menu.negateNo', lang)}
        onSelect={() => neg && emit({ ...chipWith(chip.key, neg, values), ...(chip.pinned ? { pinned: true } : {}) })}>
        <span aria-hidden="true">≠</span>{tl('fb.menu.negate', lang)}
        {neg && <span className="ml-auto text-xs text-muted-foreground">{opShort(neg, lang)}</span>}
      </DropdownMenuItem>
      <DropdownMenuItem onSelect={() => onCopy?.()}>{tl('fb.menu.copy', lang)}</DropdownMenuItem>
      <DropdownMenuCheckboxItem checked={!!chip.disabled} onCheckedChange={v => onChange({ ...chip, disabled: v ? true : undefined })}>
        {tl('fb.menu.disable', lang)}
      </DropdownMenuCheckboxItem>
      {canPin && (
        <DropdownMenuCheckboxItem checked={!!chip.pinned} onCheckedChange={v => onChange({ ...chip, pinned: v ? true : undefined })}>
          {tl('fb.menu.pin', lang)}
        </DropdownMenuCheckboxItem>
      )}
      <DropdownMenuSeparator />
      <DropdownMenuItem variant="destructive" onSelect={onRemove}>{tl('fb.menu.remove', lang)}</DropdownMenuItem>
    </>
  );

  const keyButton = (
    <DropdownMenuTrigger asChild>
      <Button size="xs" variant="ghost" className={cn(PART, 'font-mono text-(--text2)')} data-part="key"
        aria-label={tf('fb.chip.menuAria', lang, { k: chip.key })}>
        {chip.pinned && <span className="text-(--accent2)" title={tl('fb.chip.pinTip', lang)} aria-hidden="true">⊙</span>}
        {keyText}
      </Button>
    </DropdownMenuTrigger>
  );

  return (
    <span role="group" aria-label={tf('fb.chip.aria', lang, { text }) + (chip.disabled ? tl('fb.chip.off', lang) : '')}
      title={raw ? tf('fb.chip.rawTip', lang, { reason: raw.reason }) : title} data-chip-index={index}
      onKeyDown={e => { if (isChipDeleteKey(e)) { e.preventDefault(); onRemove(); } }}
      data-pending={pending ? 'true' : undefined} data-off={chip.disabled ? 'true' : undefined} data-raw={raw ? 'true' : undefined}
      className={cn('fb-chip inline-flex h-7 max-w-full items-stretch overflow-hidden rounded-sm border border-(--border-control) bg-(--bg1) text-xs',
        chip.disabled && 'border-dashed bg-transparent [&_[data-part]]:text-(--text-faint) [&_[data-part]]:line-through',
        raw && 'border-(--warn-solid)',
        pending && 'border-(--warn-solid) shadow-[0_0_0_2px_var(--warn-bg)]')}>
      <DropdownMenu open={open === 'menu'} onOpenChange={o => setOpen(cur => (o ? 'menu' : cur === 'menu' ? null : cur))} modal={false}>
        {raw ? keyButton : (
          <PartPopover anchorOnly open={open === 'field'} onOpen={() => setOpen('field')} onClose={() => setOpen(null)}
            ariaLabel={tl('fb.field.change', lang)} trigger={keyButton}>
            <FilterFieldPicker fields={source.fields} failed={source.fieldsFailed} commonKeys={source.commonKeys} typeOf={source.typeOf} onPick={pickField}
              onActive={source.onFieldsOpen} />
          </PartPopover>
        )}
        <DropdownMenuContent align="start" className="w-64" onCloseAutoFocus={keepFocusInLayer}>
          <DropdownMenuLabel className="truncate font-mono text-xs">{text}</DropdownMenuLabel>
          {menuItems}
        </DropdownMenuContent>
      </DropdownMenu>
      {raw ? (
        <>
          <span data-part="op" className="inline-flex items-center border-l border-(--divider) px-2 text-(--text3)">{raw.opText}</span>
          {raw.valueText && <span data-part="value" className="inline-flex max-w-64 items-center truncate border-l border-(--divider) px-2 font-mono font-semibold">{raw.valueText}</span>}
        </>
      ) : (
        <>
          <DropdownMenu open={open === 'op'} onOpenChange={o => setOpen(cur => (o ? 'op' : cur === 'op' ? null : cur))} modal={false}>
            <DropdownMenuTrigger asChild>
              <Button size="xs" variant="ghost" className={cn(PART, 'text-(--text3)')} data-part="op"
                aria-label={tf('fb.value.opAria', lang, { op: opName(chip.op, lang) })}>{opShort(chip.op, lang)}</Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-56" onCloseAutoFocus={keepFocusInLayer}>
              <DropdownMenuLabel className="text-xs">{tf('fb.menu.opHead', lang, { type: typeName(source.typeOf(chip.key), lang) })}</DropdownMenuLabel>
              <DropdownMenuRadioGroup value={chip.op} onValueChange={v => pickOp(v as FilterPartOp)}>
                {source.opsFor(chip.key, chip.op).map((g, gi) => (
                  <div key={gi} role="group">
                    {gi > 0 && <DropdownMenuSeparator />}
                    {g.map(o => (
                      <DropdownMenuRadioItem key={o} value={o}>
                        {opName(o, lang)}
                        {(o === '=' || o === '!=') && <span className="ml-auto text-xs text-muted-foreground">{opShort(o, lang)}</span>}
                      </DropdownMenuRadioItem>
                    ))}
                  </div>
                ))}
              </DropdownMenuRadioGroup>
            </DropdownMenuContent>
          </DropdownMenu>
          {(!isNoValuePartOp(chip.op) || open === 'value') && (
            <PartPopover open={open === 'value'} onOpen={() => openValue(chip.key, { op: chip.op, values })}
              onClose={how => (how === 'cancel' ? setOpen(null) : commitValue(vd))}
              ariaLabel={tf('fb.value.dialog', lang, { k: vkey })}
              trigger={
                <Button size="xs" variant="ghost" data-part="value" title={values.join(', ')}
                  className={cn(PART, 'max-w-64 justify-start font-mono font-semibold text-(--text)')}
                  aria-label={tf('fb.chip.valueAria', lang, { v: values.join(', ') || tl('fb.chip.valuePh', lang) })}>
                  <ValueText text={valueText} values={display?.value ? [display.value] : values} />
                </Button>
              }>
              <FilterValuePicker field={vkey} draft={vd} opGroups={source.opsFor(vkey, vd.op)}
                typeLabel={typeName(source.typeOf(vkey), lang)} hint={source.applyHint}
                suggest={source.suggest ? (q, s) => source.suggest!(vkey, q, s) : undefined}
                seeds={source.seeds?.(vkey)} valueLabel={source.valueLabel ? v => source.valueLabel!(vkey, v) : undefined}
                onChange={setVd} onDone={commitValue} />
            </PartPopover>
          )}
        </>
      )}
      <Button size="icon-xs" variant="ghost" data-part="x" className={cn(PART, 'w-7 text-(--text3) hover:text-(--text)')}
        aria-label={tf('fb.chip.removeAria', lang, { text })} onClick={onRemove}><X /></Button>
    </span>
  );
}

function ValueText({ text, values }: { text: string; values: string[] }) {
  const lang = useLang();
  if (!values.length) return <span className="font-sans font-normal text-(--text3)">{tl('fb.chip.valuePh', lang)}</span>;
  if (values.length <= 2) return <span className="truncate">{text}</span>;
  return (
    <span className="truncate">
      {values.slice(0, 2).join(', ')} <span className="font-sans font-medium text-(--text3)">+{values.length - 2}</span>
    </span>
  );
}


/**
 * Odaktaki çipte Backspace / Delete çipi kaldırır (Geri al çağıranda). Yazı
 * alanında (çip içindeki giriş, düzenlenebilir alan) ve çipin DOM'unda
 * olmayan katmanlarda (portal ile açılan menü / seçici: React olayı yine de
 * buraya kabarcıklanır) tetiklenmez.
 */
export function isChipDeleteKey(e: { key: string; target: EventTarget | null; currentTarget: EventTarget | null; defaultPrevented?: boolean; altKey?: boolean; ctrlKey?: boolean; metaKey?: boolean }): boolean {
  if (e.key !== 'Backspace' && e.key !== 'Delete') return false;
  if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return false;
  const t = e.target as HTMLElement | null;
  const root = e.currentTarget as HTMLElement | null;
  if (!t || !root || typeof root.contains !== 'function' || !root.contains(t)) return false;
  if (t.isContentEditable) return false;
  return !t.closest('input, textarea, select, [contenteditable="true"], [role="textbox"], [role="combobox"]');
}
