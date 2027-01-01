// coremetry/FilterBar/FilterValuePicker — filtre çubuğu FAZ 3. Bir çipin değer
// listesi (açılır parçanın İÇERİĞİ; kabı PartPopover). Denetimli: taslak
// ({ op, values }) çağıranda; bu bileşen yalnız onChange / onDone der.
//
// Kurallar (FAZ 1'in dört hatası + operatör kararları):
//   · açılışta öneriler eski değere göre SÜZÜLMEZ (arama kutusu boş açılır);
//   · Enter yalnız OKLA seçileni uygular (karar 1); fareyle üzerine gelmek
//     seçim değil (cmdk disablePointerSelection); ok yoksa yazılanı ekler;
//   · kutu boşken Enter hiçbir şey yapmaz, liste açık kalır (karar 2);
//   · çoklu seçim listeye EKLER (Checkbox); ikinci değerde = → şunlardan
//     biri, ≠ → şunlardan hiçbiri; tek değere inince geri döner (karar 8);
//   · dışarı tık / Tab / Tamam uygular, Esc atar (kap; karar 9);
//   · açıkken sorgu yok: değişiklik yalnız taslağa (çağıranın işi).
// Öneriler YALNIZ çağıranın sunucu ucundan (200 ms gecikme + iptal); tohumlar
// istemcide. ⌘Enter / Ctrl+Enter taslağı bitirir ve olayı çubuğa bırakır.
import { useEffect, useEffectEvent, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Command, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/shadcn/command';
import { Checkbox } from '@/components/shadcn/checkbox';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { splitListValues } from '@/lib/filterQuery';
import { isMultiValuePartOp, isNoValuePartOp } from '@/lib/filterChipExpr';
import { fmtNum } from '@/lib/utils';
import { t as tl, tf, useLang } from '@/lib/i18n';
import { cn } from '@/lib/cn';
import { ENTER_KEY, opName, shownOp, type FilterPartOp, type ValueDraft, type ValueOption } from './fbParts';

const SUGGEST_DEBOUNCE_MS = 200;
const SUGGEST_MAX = 12;
const NAV_KEYS = new Set(['ArrowDown', 'ArrowUp', 'Home', 'End']);

export interface FilterValuePickerProps {
  field: string;
  draft: ValueDraft;
  opGroups: FilterPartOp[][];
  typeLabel?: string;
  suggest?(q: string, signal: AbortSignal): Promise<ValueOption[]>;
  seeds?: readonly string[];
  valueLabel?(v: string): string | undefined;
  hint?: string;
  onChange(next: ValueDraft): void;
  /** Kapat ve uygula (Tamam, Enter tek değerli kipte, var / yok seçimi). */
  onDone(final: ValueDraft): void;
}


export function FilterValuePicker(p: FilterValuePickerProps) {
  const lang = useLang();
  // Açık parçanın içeriği alan adımından buraya geçebilir ("+ Süzgeç"): odak kutuya.
  const rootRef = useRef<HTMLDivElement>(null);
  useEffect(() => { rootRef.current?.querySelector('input')?.focus(); }, []);
  const [opMenu, setOpMenu] = useState(false);
  const op = shownOp(p.draft);
  const body = isMultiValuePartOp(p.draft.op) ? <ValueList {...p} /> : <SingleValue {...p} />;
  return (
    <div ref={rootRef} className="grid text-sm" data-testid="fb-value">
      <div className="flex items-center gap-2 border-b px-3 py-1.5">
        <span className="truncate font-mono text-xs font-medium">{p.field}</span>
        <Button size="xs" variant="ghost" aria-haspopup="menu" aria-expanded={opMenu}
          aria-label={tf('fb.value.opAria', lang, { op: opName(op, lang) })} onClick={() => setOpMenu(v => !v)}>
          {opName(op, lang)} ▾
        </Button>
        {p.typeLabel && <span className="ml-auto text-xs text-muted-foreground">{p.typeLabel}</span>}
      </div>
      {opMenu
        ? <OpList groups={p.opGroups} current={op} onPick={o => {
            setOpMenu(false);
            if (isNoValuePartOp(o)) { p.onDone({ op: o, values: [] }); return; }
            p.onChange({ op: o, values: isMultiValuePartOp(o) ? p.draft.values : p.draft.values.slice(0, 1) });
          }} />
        : body}
    </div>
  );
}

function OpList({ groups, current, onPick }: { groups: FilterPartOp[][]; current: FilterPartOp; onPick(op: FilterPartOp): void }) {
  const lang = useLang();
  return (
    <div role="menu" className="grid p-1">
      {groups.map((g, gi) => (
        <div key={gi} role="group" className={gi ? 'mt-1 border-t pt-1' : ''}>
          {g.map(o => (
            <Button key={o} size="xs" variant="ghost" role="menuitemradio" aria-checked={o === current}
              className="w-full justify-start" onClick={() => onPick(o)}>
              <span className="w-3 text-center" aria-hidden="true">{o === current ? '✓' : ''}</span>{opName(o, lang)}
            </Button>
          ))}
        </div>
      ))}
    </div>
  );
}

function useSuggestions(field: string, q: string, suggest: FilterValuePickerProps['suggest']) {
  const [rows, setRows] = useState<ValueOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  // `suggest` kimliği üst bileşenin her çiziminde değişir: bağımlılık olursa her
  // çizim isteği iptal edip yeniden atar (Logs'ta her biri ES araması). Yalnız
  // alan ya da yazılan metin değişince sorulur.
  const ask = useEffectEvent((text: string, signal: AbortSignal) => suggest?.(text, signal) ?? Promise.resolve([]));
  const enabled = !!suggest;
  useEffect(() => {
    if (!enabled || !field) { setRows([]); return; }
    const ac = new AbortController();
    setLoading(true);
    setFailed(false);
    const t = window.setTimeout(() => {
      ask(q.trim(), ac.signal)
        .then(r => { if (!ac.signal.aborted) setRows(r); })
        .catch(() => { if (!ac.signal.aborted) { setRows([]); setFailed(true); } })
        .finally(() => { if (!ac.signal.aborted) setLoading(false); });
    }, SUGGEST_DEBOUNCE_MS);
    return () => { ac.abort(); window.clearTimeout(t); };
  }, [field, q, enabled]);
  return { rows, loading, failed };
}

function ValueList(p: FilterValuePickerProps) {
  const lang = useLang();
  const [q, setQ] = useState('');
  const [nav, setNav] = useState(false);
  const { rows, loading, failed } = useSuggestions(p.field, q, p.suggest);
  const values = p.draft.values;
  const t = q.trim().toLowerCase();
  const options = useMemo(() => {
    const seen = new Set<string>();
    const out: ValueOption[] = [];
    const seeds = (p.seeds ?? []).filter(v => !t || v.toLowerCase().includes(t)).map(v => ({ value: v }));
    for (const r of [...rows, ...seeds]) {
      if (seen.has(r.value)) continue;
      seen.add(r.value);
      out.push(r);
    }
    return out.slice(0, SUGGEST_MAX);
  }, [rows, p.seeds, t]);
  // Seçili ama öneride olmayan değerler başta ("yazıldı").
  const typedSel = values.filter(v => !options.some(o => o.value === v) && (!t || v.toLowerCase().includes(t)));
  const showTyped = !!q.trim() && !options.some(o => o.value.toLowerCase() === t) && !typedSel.some(v => v.toLowerCase() === t);

  const toggle = (v: string) => p.onChange({ ...p.draft, values: values.includes(v) ? values.filter(x => x !== v) : [...values, v] });
  // Virgüllü yazım bugünkü gibi bölünür (açık soru 20).
  const addTyped = () => {
    const add = splitListValues(q).filter(v => !values.includes(v));
    if (add.length) p.onChange({ ...p.draft, values: [...values, ...add] });
    setQ('');
    setNav(false);
  };
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // İlk ok tuşu cmdk'nin gizlice seçtiği İLK öğeyi görünür kılar (ikinciye atlamaz).
    if (NAV_KEYS.has(e.key)) { if (!nav) { e.preventDefault(); setNav(true); } return; }
    if (e.key !== 'Enter') return;
    if (e.metaKey || e.ctrlKey) { e.preventDefault(); p.onDone(p.draft); return; } // çubuk Ara'yı çalıştırır
    if (nav) return; // okla seçilen: cmdk onSelect (karar 1)
    e.preventDefault();
    if (q.trim()) addTyped(); // ok yoksa yazılan (FAZ 1)
    // kutu boş: hiçbir şey (karar 2)
  };
  const label = (v: string) => p.valueLabel?.(v) ?? (v === '' ? tl('hm.empty', lang) : v);

  return (
    <>
      <Command shouldFilter={false} disablePointerSelection loop={false} onKeyDown={onKeyDown}
        className={cn('rounded-none bg-transparent', !nav && '**:data-[selected=true]:bg-transparent **:data-[selected=true]:text-inherit')}>
        <CommandInput value={q} onValueChange={v => { setQ(v); setNav(false); }} placeholder={tl('fb.value.ph', lang)}
          aria-label={tl('fb.value.aria', lang)} />
        <CommandList aria-label={tl('fb.value.list', lang)} aria-multiselectable="true">
          <CommandGroup>
            {showTyped && (
              <CommandItem value={`typed:${q}`} onSelect={addTyped}>
                <span>{tl('fb.value.typed', lang)}</span><span className="truncate font-mono">{q.trim()}</span>
                <span className="ml-auto text-xs text-muted-foreground">{ENTER_KEY}</span>
              </CommandItem>
            )}
            {typedSel.map(v => (
              <CommandItem key={`s:${v}`} value={`sel:${v}`} onSelect={() => toggle(v)} aria-checked="true">
                <Checkbox checked tabIndex={-1} aria-hidden="true" className="pointer-events-none" />
                <span className="truncate font-mono">{label(v)}</span>
                <span className="ml-auto text-xs text-muted-foreground">{tl('fb.value.typedMeta', lang)}</span>
              </CommandItem>
            ))}
            {options.map(o => {
              const on = values.includes(o.value);
              return (
                <CommandItem key={`o:${o.value}`} value={`opt:${o.value}`} onSelect={() => toggle(o.value)} aria-checked={on}>
                  <Checkbox checked={on} tabIndex={-1} aria-hidden="true" className="pointer-events-none" />
                  <span className="truncate font-mono" title={o.value}>{label(o.value)}</span>
                  {o.count ? <span className="ml-auto text-xs text-muted-foreground tabular-nums">{fmtNum(o.count)}</span> : null}
                </CommandItem>
              );
            })}
          </CommandGroup>
          {!showTyped && !typedSel.length && !options.length && (
            <div className="px-3 py-4 text-center text-xs text-muted-foreground">
              {tl(loading ? 'fb.value.loading' : failed ? 'unread.suggest' : 'fb.value.none', lang)}
            </div>
          )}
        </CommandList>
      </Command>
      <div className="flex items-center gap-2 border-t px-3 py-1.5 text-xs text-muted-foreground">
        <span>{tf('fb.value.selected', lang, { n: values.length })}</span>
        {values.length > 0 && (
          <Button size="xs" variant="ghost" onClick={() => p.onChange({ ...p.draft, values: [] })}>{tl('fb.value.clear', lang)}</Button>
        )}
        <span className="ml-auto">{p.hint}</span>
        <Button size="xs" onClick={() => p.onDone(p.draft)}>{tl('fb.value.done', lang)}</Button>
      </div>
    </>
  );
}

function SingleValue(p: FilterValuePickerProps) {
  const lang = useLang();
  const num = p.draft.op === '>=' || p.draft.op === '<=';
  const v = p.draft.values[0] ?? '';
  const set = (s: string) => p.onChange({ ...p.draft, values: s === '' ? [] : [s] });
  const finish = () => p.onDone({ ...p.draft, values: v.trim() ? [v.trim()] : [] });
  return (
    <form className="grid gap-2 p-3" onSubmit={e => { e.preventDefault(); finish(); }}>
      <label className="grid gap-1 text-xs text-muted-foreground">
        {opName(p.draft.op, lang)}
        <Input className="h-8 bg-field font-mono dark:bg-field" value={v} inputMode={num ? 'decimal' : undefined}
          placeholder={tl(num ? 'fb.value.number' : 'fb.value.single', lang)} onChange={e => set(e.target.value)} />
      </label>
      <div className="flex justify-end">
        <Button size="xs" type="submit">{tl('fb.value.done', lang)}</Button>
      </div>
    </form>
  );
}
