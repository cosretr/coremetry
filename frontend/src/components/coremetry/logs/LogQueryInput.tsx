// coremetry/logs/LogQueryInput — v0.10.1821 (Log Search Faz 1 dilim 1.5;
// audit §6 "Sorgu çubuğu + tamamlama + geçmiş", mockup görünüm 1).
//
// /logs sorgu kutusu: shadcn Input + `command` (cmdk) listesi. TEK liste,
// üç bölüm — Değerler / Alanlar / Geçmiş:
//   · Değerler: imleç `alan:` sonrasındaysa SUNUCU araması (`/api/logs/
//     field-values`, ES `_terms_enum`; 180 ms debounce, önceki istek
//     iptal) — katalog önden çekilmez (hard constraint).
//   · Alanlar: imleç bir kelime konumundaysa sayfanın ZATEN çektiği alan
//     listesi (/api/logs/fields — ek ES turu yok, v0.9.955) + operatörler.
//   · Geçmiş: yerel son aramalar (lib/logsQueryHistory), yazılanla eşleşen.
// Klavye (2026-12-31, Kibana davranışı): liste SEÇİMSİZ açılır; Enter yazılanı
// arar, yalnız ok tuşuyla seçilmiş öneri varsa onu yerleştirir; Tab seçili (yoksa
// ilk) öneriyi tamamlar; fareyle üstüne gelmek seçmez, tık yerleştirir; Esc kapat (escLayer katmanı); `/` kutuya odaklanır (data-shortcut-search).
// Dil rozeti KQL / Lucene: tık `?lang=lucene` (zorla geçiş) ⇄ otomatik.
// Erişilebilirlik: input role=combobox + aria-expanded/-controls/
// -activedescendant (cmdk'nin seçili öğesi), liste role=listbox; odak HEP
// kutuda kalır (seçim ve Esc odağı taşımaz).
//
// Açılır liste kutunun KENDİ kabında (absolute, portal yok) — sayfa düzeyi
// yüzen şerit değil (feedback-no-floating-strips).
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { Search } from 'lucide-react';
import { Command, CommandGroup, CommandItem, CommandList } from '@/components/shadcn/command';
import { Input } from '@/components/shadcn/input';
import { Button } from '@/components/shadcn/button';
import { api, isCanceled } from '@/lib/api';
import { kqlLint } from '@/lib/kqlLint';
import {
  detectFieldNameToken, detectFieldValueToken, rankFieldNames, applyFieldName, applyFieldValue,
  applyOperator, fieldNameHint, mergeOperatorSuggestions, KQL_OPERATORS,
} from '@/lib/kqlFieldToken';
import { useEscLayer } from '@/lib/escLayer';
import { cn } from '@/lib/cn';
import type { LogsQueryLang } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { fmtInt } from '@/lib/format/number';

export interface LogQueryInputProps {
  value: string;
  onChange(v: string): void;
  /** Enter (liste kapalıyken) — taslağı uygula. */
  onSubmit(): void;
  /** Değer tamamlamasının pencere sınırı (Go süresi, ör. "6h"). */
  since?: string;
  /** Sayfanın zaten çektiği alan adları (ek istek YOK). */
  fields?: string[];
  /** Mapping'in gerçek alan sayısı — kırpık katalog uyarısı. */
  fieldsTotal?: number;
  /** Alan listesi okunamadı: öneri yokluğu "alan yok" sanılmasın. */
  fieldsFailed?: boolean;
  /** Yerel geçmiş, en yeni önde. */
  history?: string[];
  /** Rozet: aramanın çalıştığı dil (sunucu `queryLang` ya da zorla). */
  lang: LogsQueryLang;
  /** Zorla Lucene açık mı (`?lang=lucene`). */
  forcedLucene: boolean;
  onToggleLang(): void;
  /** Gönderim öncesi istemci denetimi mesajı (kqlLint) yukarı iletilir. */
  onLint?(msg: string | null): void;
  placeholder?: string;
  className?: string;
  'data-pc-lead'?: boolean;
}

// cmdk boş değerde ilk öğeyi kendisi seçer; seçimsizlik bu yüzden iki nöbetçi
// değerle anlatılır (biri diğerine geçince cmdk'nin iç deposu da sıfırlanır).
const NONE = ['__none_a', '__none_b'] as const;
const isNone = (v: string) => v === NONE[0] || v === NONE[1];
const otherNone = (v: string) => (v === NONE[0] ? NONE[1] : NONE[0]);

type Row = { kind: 'value' | 'field' | 'op' | 'history'; text: string; key: string };

export function LogQueryInput({
  value, onChange, onSubmit, since, fields, fieldsTotal, fieldsFailed, history, lang, forcedLucene, onToggleLang, onLint,
  placeholder, className, 'data-pc-lead': pcLead,
}: LogQueryInputProps) {
  const uiLang = useLang();
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const [cursor, setCursor] = useState(0);
  const [focused, setFocused] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const [values, setValues] = useState<string[]>([]);
  const [loading, setLoading] = useState(false);
  const [valuesFailed, setValuesFailed] = useState(false);
  const [selected, setSelected] = useState<string>(NONE[0]);
  // Seçimi yalnız klavye değiştirir: cmdk'nin öğe eklenip çıkarken kendiliğinden
  // yaptığı seçim yok sayılır.
  const keyNav = useRef(false);
  const onSelectedChange = (v: string) => setSelected(prev => (keyNav.current ? v : otherNone(prev)));
  const [activeId, setActiveId] = useState<string | undefined>(undefined);

  const valueTok = useMemo(() => detectFieldValueToken(value, cursor), [value, cursor]);
  const nameTok = useMemo(() => (valueTok ? null : detectFieldNameToken(value, cursor)), [valueTok, value, cursor]);
  const names = useMemo(
    () => (nameTok ? mergeOperatorSuggestions(fields?.length ? rankFieldNames(fields, nameTok.prefix) : [], nameTok.prefix) : []),
    [nameTok, fields]);
  const hint = useMemo(
    () => (nameTok ? fieldNameHint(names.length, fields?.length ?? 0, fieldsTotal) : ({ kind: 'none' } as const)),
    [nameTok, names.length, fields?.length, fieldsTotal]);
  const hist = useMemo(() => {
    const t = value.trim().toLowerCase();
    return (history ?? [])
      .filter(h => h.toLowerCase() !== t && (!t || h.toLowerCase().includes(t)))
      .slice(0, t ? 5 : 8);
  }, [history, value]);

  // Değer önerileri — sunucu araması, debounce + önceki isteği iptal.
  useEffect(() => {
    setValuesFailed(false);
    if (!valueTok) { setValues([]); setLoading(false); return; }
    const ctl = new AbortController();
    setLoading(true);
    const t = window.setTimeout(() => {
      api.logsFieldValues(valueTok.field, valueTok.valuePrefix, 12, since, ctl.signal)
        .then(r => { if (!ctl.signal.aborted) setValues(r?.values ?? []); })
        .catch(e => { if (!ctl.signal.aborted && !isCanceled(e)) { setValues([]); setValuesFailed(true); } })
        .finally(() => { if (!ctl.signal.aborted) setLoading(false); });
    }, 180);
    return () => { ctl.abort(); clearTimeout(t); };
  }, [valueTok?.field, valueTok?.valuePrefix, since]); // eslint-disable-line react-hooks/exhaustive-deps -- token alanları yeter

  const rows: { heading: string; note?: string; items: Row[] }[] = [];
  if (valueTok && values.length > 0) {
    rows.push({ heading: tf('logs.x.valuesOf', uiLang, { field: valueTok.field }), items: values.map(v => ({ kind: 'value', text: v, key: `v:${v}` })) });
  }
  if (nameTok && (names.length > 0 || hint.kind === 'clipped-no-match')) {
    const note = hint.kind === 'clipped' || hint.kind === 'clipped-no-match'
      ? tf('ui.g.catalogFirstFields', uiLang, { a: fmtInt(hint.shown), b: fmtInt(hint.total) }) : undefined;
    rows.push({
      heading: t('fb.field.list', uiLang), note,
      items: names.map(n => ({ kind: (KQL_OPERATORS as readonly string[]).includes(n) ? 'op' : 'field', text: n, key: `f:${n}` })),
    });
  }
  if (hist.length > 0) {
    rows.push({ heading: t('logs.x.history', uiLang), items: hist.map((h, i) => ({ kind: 'history', text: h, key: `h:${i}:${h}` })) });
  }
  const itemCount = rows.reduce((a, r) => a + r.items.length, 0);
  // Liste içeriği değişince (yazım / imleç) seçim kalkar — yoksa cmdk önceki
  // seçimi (ör. hâlâ eşleşen bir Geçmiş satırı) korur ve Enter aramak yerine
  // operatörün beklemediği satırı yerleştirirdi.
  const signature = rows.map(g => g.items.map(i => i.key).join('\u0001')).join('\u0002');
  useEffect(() => { setSelected(prev => (isNone(prev) ? prev : NONE[0])); }, [signature]);
  const unread = valueTok ? valuesFailed : !!nameTok && !!fieldsFailed && !fields?.length;
  const open = focused && !dismissed && (itemCount > 0 || hint.kind === 'clipped-no-match' || unread || (!!valueTok && loading));
  const close = () => setDismissed(true);
  useEscLayer(open, close);

  // aria-activedescendant — cmdk'nin seçili öğesinin DOM kimliği; liste
  // kimliğini cmdk üretir (aria-controls onu gösterir).
  // cmdk seçimi kendi deposundan öğelere yazar (bu bileşen yeniden çizilmeden),
  // bu yüzden aria-selected değişimi DOM'dan izlenir.
  const [listDomId, setListDomId] = useState<string | undefined>(undefined);
  useLayoutEffect(() => {
    setListDomId(listRef.current?.id || undefined);
    const list = listRef.current;
    if (!open || !list) { setActiveId(undefined); return; }
    const read = () => setActiveId(list.querySelector<HTMLElement>('[cmdk-item][aria-selected="true"]')?.id || undefined);
    read();
    const mo = new MutationObserver(read);
    mo.observe(list, { subtree: true, childList: true, attributes: true, attributeFilter: ['aria-selected'] });
    return () => mo.disconnect();
  }, [open]);

  const moveCaret = (pos: number) => {
    requestAnimationFrame(() => {
      inputRef.current?.focus();
      inputRef.current?.setSelectionRange(pos, pos);
      setCursor(pos);
    });
  };
  const pick = (row: Row) => {
    let next: { text: string; cursor: number } | null = null;
    if (row.kind === 'value' && valueTok) next = applyFieldValue(value, valueTok, row.text);
    else if (row.kind === 'field' && nameTok) next = applyFieldName(value, nameTok, row.text);
    else if (row.kind === 'op' && nameTok) next = applyOperator(value, nameTok, row.text);
    else if (row.kind === 'history') { next = { text: row.text, cursor: row.text.length }; setDismissed(true); }
    if (!next) return;
    onChange(next.text);
    onLint?.(null);
    moveCaret(next.cursor);
  };
  const rowByKey = (key: string) => {
    for (const g of rows) for (const it of g.items) if (it.key === key) return it;
    return undefined;
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return; // IME onayı arama değildir
    keyNav.current = true;
    queueMicrotask(() => { keyNav.current = false; });
    // Home / End imleci oynatır, listede gezmez (cmdk kökü yakalamasın).
    if (e.key === 'Home' || e.key === 'End') { e.stopPropagation(); return; }
    if (open && itemCount > 0 && !(e.key === 'Enter' && !rowByKey(selected))) {
      if (e.key === 'Escape') { e.preventDefault(); close(); return; }
      if (e.key === 'Tab') {
        const r = rowByKey(selected) ?? rows[0]?.items[0];
        if (r) { e.preventDefault(); pick(r); }
        return;
      }
      // ↑ ↓ Enter: cmdk kökü işler (olay köke kabarır); Enter = ok tuşuyla seçili öğe.
      return;
    }
    if (e.key === 'Escape' && open) { e.preventDefault(); close(); return; }
    if (e.key === 'ArrowDown' && dismissed) { setDismissed(false); return; }
    if (e.key === 'Enter') {
      e.preventDefault();
      const msg = kqlLint(value);
      onLint?.(msg);
      if (msg) return;
      setDismissed(true);
      onSubmit();
    }
  };
  const syncCursor = (el: HTMLInputElement) => setCursor(el.selectionStart ?? el.value.length);
  const langLabel = lang === 'lucene' ? 'Lucene' : 'KQL';

  return (
    <Command shouldFilter={false} loop disablePointerSelection value={selected} onValueChange={onSelectedChange} label={t('logs.x.queryLabel', uiLang)}
      className={cn('relative h-auto overflow-visible bg-transparent', className)}>
      <div className="flex w-full items-center gap-1.5">
        <Button type="button" variant="outline" size="xs" onClick={onToggleLang}
          className="shrink-0 font-mono" aria-pressed={forcedLucene} data-testid="log-query-lang"
          aria-label={`${tf('logs.x.langAria', uiLang, { lang: langLabel })} ${t(forcedLucene ? 'logs.x.toAuto' : 'logs.x.toLucene', uiLang)}`}
          title={forcedLucene
            ? t('logs.x.forcedTitle', uiLang)
            : lang === 'lucene'
              ? t('logs.x.luceneTitle', uiLang)
              : t('logs.x.kqlTitle', uiLang)}>
          {langLabel}
        </Button>
        <div className="relative min-w-0 flex-1">
        <Search aria-hidden="true" className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
        <Input ref={inputRef} type="text" value={value}
          role="combobox" aria-autocomplete="list" aria-expanded={open} aria-controls={listDomId}
          aria-activedescendant={open ? activeId : undefined} aria-label={placeholder ?? t('logs.x.queryLabel', uiLang)}
          placeholder={placeholder} spellCheck={false} autoComplete="off"
          data-shortcut-search="" {...(pcLead ? { 'data-pc-lead': '' } : {})}
          className="h-8 bg-field pl-7 dark:bg-field font-mono text-sm"
          onChange={e => { onChange(e.target.value); onLint?.(null); setDismissed(false); syncCursor(e.target); }}
          onSelect={e => syncCursor(e.currentTarget)}
          onClick={e => syncCursor(e.currentTarget)}
          onKeyDown={onKeyDown}
          onFocus={() => { setFocused(true); setDismissed(false); }}
          onBlur={() => setFocused(false)} />
        </div>
      </div>
      <CommandList ref={listRef} hidden={!open} aria-label={t('logs.x.suggestions', uiLang)}
        onMouseDown={e => e.preventDefault()}
        className="absolute top-full left-0 z-50 mt-1 w-full min-w-64 rounded-md border bg-popover shadow-md">
        {open && unread && <div role="alert" className="px-2 py-1.5 text-xs text-status-warn">{t('unread.suggest', uiLang)}</div>}
        {open && itemCount === 0 && !unread && (
          <CommandItem disabled value="__state" className="text-muted-foreground">
            {loading ? t('logs.x.searching', uiLang) : t('logs.x.noPrefix', uiLang)}
          </CommandItem>
        )}
        {open && rows.map(g => (
          <CommandGroup key={g.heading} heading={g.note ? `${g.heading} · ${g.note}` : g.heading}>
            {g.items.map(it => (
              <CommandItem key={it.key} value={it.key} onSelect={() => pick(it)} className="font-mono hover:bg-accent/60" data-kind={it.kind}>
                <span className="min-w-0 flex-1 truncate" title={it.text}>{it.text}</span>
              </CommandItem>
            ))}
          </CommandGroup>
        ))}
        {open && (
          <div aria-hidden="true" className="flex flex-wrap gap-3 border-t px-2 py-1 text-xs text-muted-foreground">
            <span><kbd className="kbd">↑</kbd> <kbd className="kbd">↓</kbd> {t('logs.x.kbSelect', uiLang)}</span>
            <span><kbd className="kbd">Tab</kbd> {t('logs.x.kbComplete', uiLang)}</span>
            <span><kbd className="kbd">Enter</kbd> {t('logs.x.kbSelectSearch', uiLang)}</span>
            <span><kbd className="kbd">Esc</kbd> {t('logs.x.close', uiLang)}</span>
          </div>
        )}
      </CommandList>
    </Command>
  );
}
