// coremetry/FilterBar/FilterSlot — filtre çubuğu FAZ 3. Sabit yuvalar (mockup:
// "beş sabit yuva solda"): etiket + değer (ya da "tümü") + ▾, ayrı bir ×.
//   · FilterSlot — kap: tetik düğmesi + açılır parça (PartPopover) + ×.
//   · FilterSlotPicker — tek seçimli, SUNUCU aramalı liste (hard constraint:
//     asla tam katalog). Seçimde kapanır (karar 11). Enter yalnız okla
//     seçileni uygular; ok yoksa yazılanı (onTyped), kutu boşken hiçbir şey
//     (karar 1 / 2). Yazarken durmak uygulamaz.
//   · FilterRangeForm — en az / en çok + hazır değerler; Enter = Tamam.
//   · FilterToggle — aç / kapa (aria-pressed).
// `data-*` öznitelikleri (data-tour, data-shortcut-search) tetiğe geçer:
// çağıranda LİTERAL yazılır (tur çapası sözleşmesi).
import { useState, type KeyboardEvent, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { Toggle } from '@/components/shadcn/toggle';
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/shadcn/command';
import { usePickerSearch } from '@/components/usePickerSearch';
import { getPickerRecents, recordPickerRecent } from '@/lib/pickerRecents';
import { t as tl, tf, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';
import { PartPopover } from './partShared';
import { ENTER_KEY } from './fbParts';

type DataAttrs = { [k: `data-${string}`]: string | boolean | undefined };
const dataAttrs = (p: Record<string, unknown>) =>
  Object.fromEntries(Object.entries(p).filter(([k]) => k.startsWith('data-'))) as DataAttrs;

const PENDING = 'border-(--warn-solid) shadow-[0_0_0_2px_var(--warn-bg)]';

export type FilterSlotProps = DataAttrs & {
  label: string;
  /** Seçili değerin özeti; '' = tümü. */
  value: string;
  pending?: boolean;
  open: boolean;
  onOpen(): void;
  onClose(how: 'commit' | 'cancel'): void;
  /** × — yuvayı temizler (çağıran Geri al sunar). */
  onClear?(): void;
  dialogLabel: string;
  contentClassName?: string;
  children: ReactNode;
};

export function FilterSlot({ label, value, pending, open, onOpen, onClose, onClear, dialogLabel, contentClassName, children, ...rest }: FilterSlotProps) {
  const lang = useLang();
  return (
    <span data-pending={pending ? 'true' : undefined}
      className={cn('fb-slot inline-flex h-7 max-w-full items-stretch overflow-hidden rounded-sm border border-(--border-control) bg-(--field-bg) text-xs', pending && PENDING)}>
      <PartPopover open={open} onOpen={onOpen} onClose={onClose} ariaLabel={dialogLabel} className={contentClassName}
        trigger={
          <Button size="xs" variant="ghost" {...dataAttrs(rest)}
            className="h-full min-w-0 rounded-none bg-transparent px-2 font-normal shadow-none hover:bg-(--bg3) aria-expanded:bg-(--bg3)">
            <span className="text-(--text3)">{label}</span>
            <span className={cn('max-w-56 truncate', value ? 'font-medium text-(--text)' : 'text-(--text3)')}>{value || tl('fb.slot.all', lang)}</span>
            <span className="text-(--text3)" aria-hidden="true">▾</span>
          </Button>
        }>
        {children}
      </PartPopover>
      {value && onClear && (
        <Button size="icon-xs" variant="ghost" aria-label={tf('fb.slot.clear', lang, { label })} onClick={onClear}
          className="h-full w-7 rounded-none border-l border-(--divider) bg-transparent text-(--text3) shadow-none hover:text-(--text)"><X /></Button>
      )}
    </span>
  );
}

export interface SlotExtraItem { key: string; label: ReactNode; onSelect(): void }

export interface FilterSlotPickerProps {
  value: string;
  /** Sunucu araması (gecikmeli; ortak kanca usePickerSearch). */
  search(q: string): Promise<{ items: string[]; total: number }>;
  /** Arama kapsamı (ör. operasyonlar için servis). */
  scope?: string;
  recentKey?: string;
  placeholder: string;
  /** Yazılan metin öğesi ("“q” adıyla ara"); null = yok. */
  typedLabel?(q: string): string | null;
  /** Listenin başına (ör. 32 haneli kimlik → "Trace'e git"). */
  extraItems?(q: string): SlotExtraItem[];
  /** Seçim (liste, son kullanılan, "Tümü" = ''). */
  onPick(value: string): void;
  /** Yazılan metin: ok kullanılmadan Enter / ⌘Enter ya da yazılan öğesi. */
  onTyped(q: string): void;
  /** Kutudaki metin her değiştiğinde (dışarı tıkla onayda yazılanı uygulamak için). */
  onQuery?(q: string): void;
  footer?: string;
}

export function FilterSlotPicker(p: FilterSlotPickerProps) {
  const lang = useLang();
  const [q, setQ] = useState('');
  const [nav, setNav] = useState(false);
  const search = usePickerSearch(q, p.scope ?? '', p.search);
  const typed = q.trim();
  const recents = p.recentKey && !typed ? getPickerRecents(p.recentKey) : [];
  const extra = p.extraItems?.(typed) ?? [];
  const typedLabel = typed ? p.typedLabel?.(typed) ?? null : null;
  const pick = (v: string) => {
    if (v && p.recentKey) recordPickerRecent(p.recentKey, v);
    p.onPick(v);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // İlk ok tuşu cmdk'nin gizlice seçtiği İLK öğeyi görünür kılar (ikinciye atlamaz).
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Home' || e.key === 'End') { if (!nav) { e.preventDefault(); setNav(true); } return; }
    if (e.key !== 'Enter') return;
    // ⌘Enter / Ctrl+Enter çubuğun Ara'sıdır: cmdk gizli seçili öğeyi seçmesin, olay çubuğa gitsin.
    // Ara bekleyeni uygular: ok yoksa yazılan metin önce uygulanır (yoksa Ara onu düşürürdü).
    if (e.metaKey || e.ctrlKey) { e.preventDefault(); if (!nav && typed) p.onTyped(typed); return; }
    if (nav) return;
    e.preventDefault();
    if (typed) p.onTyped(typed); // ok yoksa yazılan (karar 1); boşsa hiçbir şey (karar 2)
  };
  const more = search.total - search.items.length;
  return (
    <div className="grid text-sm">
      <Command shouldFilter={false} disablePointerSelection onKeyDown={onKeyDown}
        className={cn('rounded-none bg-transparent', !nav && '**:data-[selected=true]:bg-transparent')}>
        <CommandInput value={q} onValueChange={v => { setQ(v); setNav(false); p.onQuery?.(v); }} placeholder={p.placeholder} aria-label={p.placeholder} />
        <CommandList>
          {extra.length > 0 && (
            <CommandGroup>
              {extra.map(x => <CommandItem key={x.key} value={`x:${x.key}`} onSelect={x.onSelect}>{x.label}</CommandItem>)}
            </CommandGroup>
          )}
          {!typed && (
            <CommandGroup>
              <CommandItem value="all" onSelect={() => pick('')}><span className="text-muted-foreground">{tl('fb.slot.allItem', lang)}</span></CommandItem>
            </CommandGroup>
          )}
          {recents.length > 0 && (
            <CommandGroup heading={tl('fb.slot.recent', lang)}>
              {recents.map(r => (
                <CommandItem key={`r:${r}`} value={`r:${r}`} onSelect={() => pick(r)}>
                  <span className="truncate font-mono">{r}</span>
                  {r === p.value && <span className="ml-auto text-xs" aria-hidden="true">✓</span>}
                </CommandItem>
              ))}
            </CommandGroup>
          )}
          {typedLabel && (
            <CommandGroup>
              <CommandItem value={`typed:${typed}`} onSelect={() => p.onTyped(typed)}>
                <span className="truncate">{typedLabel}</span><span className="ml-auto text-xs text-muted-foreground">{ENTER_KEY}</span>
              </CommandItem>
            </CommandGroup>
          )}
          <CommandGroup>
            {search.items.map(v => (
              <CommandItem key={`i:${v}`} value={`i:${v}`} onSelect={() => pick(v)}>
                <span className="truncate font-mono">{v}</span>
                {v === p.value && <span className="ml-auto text-xs" aria-hidden="true">✓</span>}
              </CommandItem>
            ))}
          </CommandGroup>
          {!search.items.length && (
            <div className="px-3 py-3 text-center text-xs text-muted-foreground">
              {search.status === 'loading' ? tl('fb.slot.loading', lang) : search.status === 'error' ? tl('fb.slot.error', lang) : tl('fb.slot.none', lang)}
            </div>
          )}
        </CommandList>
      </Command>
      <div className="flex items-center gap-2 border-t px-3 py-1.5 text-xs text-muted-foreground">
        {more > 0 && <span>{tf('fb.slot.more', lang, { n: more })}</span>}
        {p.footer && <span className="ml-auto">{p.footer}</span>}
      </div>
    </div>
  );
}

export interface RangeValue { min: string; max: string }

export interface FilterRangeFormProps {
  value: RangeValue;
  onChange(v: RangeValue): void;
  onDone(v: RangeValue): void;
  presets?: Array<{ label: string; min: string }>;
  /** Hazır değer tıkı formu onaylar (onDone) — yalnız değeri doldurmak yerine (Traces, 2026-12-18). */
  presetCommits?: boolean;
  hint?: string;
}

/** Ondalık kabul edilir (bugünkü number kutusu gibi; açık soru 22). */
const num = (s: string) => s.replace(/[^\d.]/g, '');

export function FilterRangeForm({ value, onChange, onDone, presets = [], presetCommits, hint }: FilterRangeFormProps) {
  const lang = useLang();
  return (
    <form className="grid gap-2 p-3 text-xs" onSubmit={e => { e.preventDefault(); onDone(value); }}>
      <div className="flex gap-2">
        <label className="grid flex-1 gap-1 text-muted-foreground">{tl('fb.range.min', lang)}
          <Input className="h-8 bg-field font-mono dark:bg-field" inputMode="decimal" value={value.min}
            onChange={e => onChange({ ...value, min: num(e.target.value) })} />
        </label>
        <label className="grid flex-1 gap-1 text-muted-foreground">{tl('fb.range.max', lang)}
          <Input className="h-8 bg-field font-mono dark:bg-field" inputMode="decimal" value={value.max}
            onChange={e => onChange({ ...value, max: num(e.target.value) })} />
        </label>
      </div>
      {presets.length > 0 && (
        <div className="flex flex-wrap gap-1">
          {presets.map(pr => (
            <Button key={pr.min} type="button" size="xs" variant="outline" aria-pressed={value.min === pr.min}
              onClick={() => (presetCommits ? onDone({ ...value, min: pr.min }) : onChange({ ...value, min: pr.min }))}>{pr.label}</Button>
          ))}
        </div>
      )}
      <div className="flex items-center gap-2">
        {hint && <span className="text-muted-foreground">{hint}</span>}
        <Button type="button" size="xs" variant="ghost" className="ml-auto" onClick={() => onDone({ min: '', max: '' })}>{tl('fb.value.clear', lang)}</Button>
        <Button type="submit" size="xs">{tl('fb.value.done', lang)}</Button>
      </div>
    </form>
  );
}

export type FilterToggleProps = DataAttrs & {
  pressed: boolean;
  onPressedChange(v: boolean): void;
  label: string;
  title?: string;
  pending?: boolean;
  tone?: 'accent' | 'err';
};

export function FilterToggle({ pressed, onPressedChange, label, title, pending, tone = 'accent', ...rest }: FilterToggleProps) {
  return (
    <Toggle size="sm" variant="outline" pressed={pressed} onPressedChange={onPressedChange} title={title} {...dataAttrs(rest)}
      data-pending={pending ? 'true' : undefined}
      className={cn('fb-toggle h-7 min-w-0 gap-1.5 rounded-sm border-(--border-control) bg-(--field-bg) px-2 text-xs font-normal text-(--text2) shadow-none',
        'data-[state=on]:font-semibold',
        tone === 'err'
          ? 'data-[state=on]:border-status-critical data-[state=on]:bg-status-critical-bg data-[state=on]:text-status-critical data-[state=on]:hover:bg-status-critical-bg data-[state=on]:hover:text-status-critical'
          : 'data-[state=on]:border-(--accent-border) data-[state=on]:bg-(--accent-bg) data-[state=on]:text-(--accent2) data-[state=on]:hover:bg-(--accent-bg) data-[state=on]:hover:text-(--accent2)',
        pending && PENDING)}>
      <span aria-hidden="true" className={cn('inline-flex size-3.5 items-center justify-center rounded-[3px] border border-(--border-control) text-[10px] leading-none',
        pressed && 'border-current')}>{pressed ? '✓' : ''}</span>
      {label}
    </Toggle>
  );
}
