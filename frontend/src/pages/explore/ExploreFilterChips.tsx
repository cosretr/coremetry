// ExploreFilterChips — filtre çubuğu FAZ 4 (Explore). Explore'un düz süzgeç
// satırı (traces / repeats kipinin "Builder" süzgeci ve metrik oluşturucunun
// span sorgusu satırı) coremetry/FilterBar ailesiyle: üç parçalı çip (alan |
// işleç | değer; alan menüsünde Değerleri düzenle, Alanı değiştir, Tersine
// çevir, Kopyala, Devre dışı bırak, Kaldır), "+ Süzgeç" (alan → değer;
// satır içi "anahtar işleç değer" de), × / Backspace / Delete sonrası Geri al,
// son kullanılanlar satırı.
//
// Explore'da sorgu ANINDA koşar (Run düğmesi yok; traces / repeats hemen,
// metrik 300 ms gecikmeyle): her çip değişikliği doğrudan onChange'e gider,
// taslak ve "Ara" yok (Traces'in B modeli burada yok). Sözleşme:
// value / onChange = FilterExpr[]; URL ve istek biçimi sayfanındır.
//
// Devre dışı çip yalnız bu satırda tutulur (FilterExpr'de bayrak yok): sorguya
// ve URL'e girmez; dışarıdan gelen değer (NL kutusu, satırdan pivot, kip
// geçişi) satırı yeniden kurar, devre dışı çipler sonda kalır.
// Servis belliyse (`service`, ya da tek `service.name =` çipi) alan adları,
// değerler ve son kullanılanlar satırı yalnız o servisindir.
// Gruplu AND/OR oluşturucu (FilterGroupBuilder) bu bileşenin dışında, aynen.
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { api } from '@/lib/api';
import {
  FilterChipParts, FilterFieldPicker, FilterQuickRow, FilterUndo, FilterValuePicker, PartPopover, opShort, typeName, useFilterUndo,
  type FilterFieldSource, type FilterPartChip, type ValueDraft,
} from '@/components/coremetry/FilterBar';
import { Button } from '@/components/shadcn/button';
import {
  chipToExpr, chipWith, exprToChip, fieldType, formatInline, isNoValuePartOp, normalizeArity, opsForField, parseExpression,
} from '@/lib/filterChipExpr';
import { OP_SHORT, chipDisplay, chipValueLabel, filterKey, parseRecent, pushRecent, upsertFilter } from '@/lib/filterQuery';
import { useAttributeKeys } from '@/lib/useAttributeKeys';
import { CLUSTER_RULE_KEY, toClusterRuleKey } from '@/lib/clusterRule';
import { attrKeyWindowParams } from '@/lib/attrKeyWindow';
import { useUrlRange } from '@/lib/useUrlRange';
import { isHttpStatusKey } from '@/lib/httpStatusDisplay';
import { timeRangeToNs } from '@/lib/utils';
import { t as tl, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { exprPlainText } from '../traces/chipText';
import { SERVICE_KEYS, serviceContext, serviceOfFilters } from './model';

const COMMON_KEYS = ['service.name', 'http.method', 'http.status_code', 'http.route', 'status_code', 'kind', 'db.system'];

interface Row { expr: FilterExpr; disabled?: boolean }
type AddState = { step: 'field' } | { step: 'value'; key: string; draft: ValueDraft };

export interface ExploreFilterChipsProps {
  value: FilterExpr[];
  onChange(next: FilterExpr[]): void;
  /** Anahtar başına tohum değerler (kind, status_code, servisler …); istemcide süzülür. */
  suggestedValues?: Readonly<Record<string, readonly string[]>>;
  /** localStorage anahtarı; son kullanılanlar satırı. */
  recentKey?: string;
  /** Sorgunun servisi: öneriler ona göre gelir. */
  service?: string;
  /** "+ Süzgeç"ten sonra çizilir (VE / VEYA düğmesi). */
  end?: ReactNode;
}

const sameList = (a: FilterExpr[], b: FilterExpr[]) =>
  a.length === b.length && a.every((x, i) => filterKey(x) === filterKey(b[i]));
const enabledOf = (rows: Row[]) => rows.filter(r => !r.disabled).map(r => r.expr);

function loadRecent(key?: string): FilterExpr[] {
  if (!key) return [];
  try { return parseRecent(localStorage.getItem(key)); } catch { return []; }
}

export function ExploreFilterChips({ value, onChange, suggestedValues, recentKey: recentBase, service: serviceProp, end }: ExploreFilterChipsProps) {
  const lang = useLang();
  const service = serviceProp || serviceOfFilters(value);
  // Son kullanılanlar servis BAŞINA (OperationPicker emsali): başka servisin
  // süzgeci burada boş sonuç verirdi. Servis yokken bugünkü ortak liste.
  const recentKey = recentBase && service ? `${recentBase}:${service}` : recentBase;
  const [rows, setRows] = useState<Row[]>(() => value.map(expr => ({ expr })));
  // Dışarıdan gelen değer (çizim sırasında türetme): satır, uygulanan listeyle
  // aynı değilse yeniden kurulur; devre dışı çipler sonda korunur.
  const [seen, setSeen] = useState(value);
  if (seen !== value) {
    setSeen(value);
    if (!sameList(enabledOf(rows), value)) {
      const keep = rows.filter(r => r.disabled && !value.some(v => filterKey(v) === filterKey(r.expr)));
      setRows([...value.map(expr => ({ expr })), ...keep]);
    }
  }
  // Geri al kapanışı eski çizimden çağrılır: karşılaştırma güncel değerle.
  const valueRef = useRef(value);
  valueRef.current = value;
  const commit = (next: Row[]) => {
    setRows(next);
    const en = enabledOf(next);
    if (!sameList(en, valueRef.current)) onChange(en);
  };

  const [open, setOpen] = useState(false);
  const [add, setAdd] = useState<AddState>({ step: 'field' });
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [recent, setRecent] = useState<FilterExpr[]>(() => loadRecent(recentKey));
  const [recentOf, setRecentOf] = useState(recentKey);
  if (recentOf !== recentKey) { setRecentOf(recentKey); setRecent(loadRecent(recentKey)); }
  const undo = useFilterUndo();
  const groupRef = useRef<HTMLSpanElement>(null);
  const focusAfterRemove = useRef<number | null>(null);

  const [range] = useUrlRange();
  const rangeNs = useMemo(() => timeRangeToNs(range), [range]);
  const attrWindow = useMemo(() => attrKeyWindowParams(range), [range]);
  // Anahtar keşfi yalnız alan seçicisi açıkken (öneri isteği; sorgu turu değil).
  const { keys, observed, failed } = useAttributeKeys(serviceContext(service, value), attrWindow, fieldsOpen);
  const source = useMemo<FilterFieldSource>(() => {
    const counts = new Map(observed.map(o => [o.key, o.count]));
    return {
      fields: keys.map(k => ({ key: k, count: counts.get(k) })),
      fieldsFailed: failed,
      commonKeys: COMMON_KEYS,
      onFieldsOpen: setFieldsOpen,
      opsFor: opsForField,
      typeOf: fieldType,
      // Sunucu araması (FilterValuePicker 200 ms gecikme + iptal).
      suggest: (key, q, signal) => {
        const k = toClusterRuleKey(key);
        return (service && !SERVICE_KEYS.has(key)
          ? api.serviceAttributeValues(service, k, attrWindow, q || undefined, signal)
          : api.attributeValues(k === CLUSTER_RULE_KEY ? 'cluster' : key, '1h', 200, q || undefined, rangeNs))
          .then(r => (r ?? []).map(x => ({ value: x.value, count: x.count })));
      },
      // Sabit tohumlar servisi bilmez: servis belliyken yalnız gerçek değerler.
      seeds: key => (service && !SERVICE_KEYS.has(key) ? [] : suggestedValues?.[key] ?? []),
      valueLabel: (key, v) => (isHttpStatusKey(key) && v === '0' ? `0 — ${tl('trc.noHttpStatus', lang)}` : undefined),
      parse: parseExpression,
    };
  }, [keys, observed, failed, rangeNs, attrWindow, service, lang, suggestedValues]);

  // × sonrası odak: aynı konumdaki (sonraki) çipin ×'i, yoksa "+ Süzgeç".
  useEffect(() => {
    const i = focusAfterRemove.current;
    if (i === null) return;
    focusAfterRemove.current = null;
    const g = groupRef.current;
    const next = g?.querySelector<HTMLElement>(`[data-chip-index="${i}"] [data-part="x"]`) ?? g?.querySelector<HTMLElement>('[data-part="add"]');
    next?.focus();
  }, [rows.length]);

  const record = (f: FilterExpr) => {
    if (!recentKey) return;
    const r = pushRecent(recent, f);
    setRecent(r);
    try { localStorage.setItem(recentKey, JSON.stringify(r)); } catch { /* özel pencere */ }
  };
  // Aynı anahtar + işleç varsa yerinde değişir (upsertFilter sözleşmesi).
  const addExpr = (f: FilterExpr) => {
    const en = upsertFilter(enabledOf(rows), f);
    const off = rows.filter(r => r.disabled && filterKey(r.expr) !== filterKey(f));
    commit([...en.map(expr => ({ expr })), ...off]);
    record(f);
  };
  const removeAt = (i: number) => {
    const removed = rows[i];
    if (!removed) return;
    const before = rows;
    commit(rows.filter((_, j) => j !== i));
    focusAfterRemove.current = i;
    undo.show({ message: tl('fb.undo.removed', lang), text: exprPlainText(removed.expr, lang), undo: () => commit(before) });
  };
  const copyChip = (f: FilterExpr) => {
    const r = exprToChip(f);
    const out = r.ok ? formatInline(r.chip) : { text: exprPlainText(f, lang), exact: false };
    void navigator.clipboard?.writeText(out.text).catch(() => undefined);
    undo.show({ message: tl(out.exact ? 'fb.undo.copied' : 'fb.undo.copiedShown', lang), text: out.text });
  };

  const closeAdd = () => { setOpen(false); setAdd({ step: 'field' }); };
  const commitAdd = (key: string, d: ValueDraft) => {
    closeAdd();
    const op = normalizeArity(d.op, d.values.length);
    if (!isNoValuePartOp(op) && d.values.length === 0) return;
    addExpr(chipToExpr(chipWith(key, op, d.values)));
  };
  const addGhost = add.step === 'value' && open ? add : null;

  const chips = rows.map((row, i) => {
    const r = exprToChip(row.expr);
    const disp = chipDisplay(row.expr);
    const special = disp.key !== row.expr.k;
    const chip: FilterPartChip = r.ok
      ? { ...r.chip, ...(row.disabled ? { disabled: true } : {}) }
      : { key: row.expr.k, op: '=', ...(row.disabled ? { disabled: true } : {}) };
    return (
      <FilterChipParts key={`${i}:${filterKey(row.expr)}`} index={i} chip={chip} source={source}
        raw={r.ok ? undefined : { opText: OP_SHORT[row.expr.op] ?? String(row.expr.op), valueText: row.expr.v.join(', '), reason: tl(`fb.reason.${r.reason}`, lang) }}
        display={special ? { key: disp.key, value: disp.value } : undefined}
        title={tf('fq.chipTip', lang, { k: row.expr.k, op: row.expr.op, v: chipValueLabel(row.expr) })}
        onChange={next => {
          const expr = chipToExpr(next);
          // Yalnız bayrak değiştiyse ifade nesnesi aynen kalır (bayt-aynı istek).
          const kept = filterKey(row.expr) === filterKey(expr) ? row.expr : expr;
          commit(rows.map((x, j) => (j === i ? { expr: kept, ...(next.disabled ? { disabled: true } : {}) } : x)));
          if (kept !== row.expr) record(expr);
        }}
        onRemove={() => removeAt(i)} onCopy={() => copyChip(row.expr)} />
    );
  });

  const quick = recent.map(f => ({
    key: `r:${filterKey(f)}`, label: exprPlainText(f, lang),
    title: tl('fq.recentTip', lang), onSelect: () => addExpr(f),
  }));

  return (
    <div className="xpf">
      <span ref={groupRef} className="trl-chips xpf-chips" role="group" aria-label={tl('fb.chips', lang)}>
        {chips}
        {addGhost && (
          <span className="trl-ghost" aria-hidden="true">
            <span className="mono">{addGhost.key}</span> <span>{opShort(normalizeArity(addGhost.draft.op, addGhost.draft.values.length), lang)}</span>{' '}
            <span className="mono">{addGhost.draft.values.join(', ') || tl('fb.chip.valuePh', lang)}</span>
          </span>
        )}
        <PartPopover open={open} onOpen={() => { setAdd({ step: 'field' }); setOpen(true); }}
          onClose={how => {
            if (how === 'commit' && add.step === 'value') { commitAdd(add.key, add.draft); return; }
            closeAdd();
          }}
          ariaLabel={add.step === 'value' ? tf('fb.value.dialog', lang, { k: add.key }) : tl('fb.field.dialog', lang)}
          className={add.step === 'value' ? 'w-[22rem]' : 'w-[26rem]'}
          trigger={<Button size="xs" variant="ghost" className="trl-add" data-part="add">{tl('fb.add', lang)}</Button>}>
          {add.step === 'field' ? (
            <FilterFieldPicker fields={source.fields} failed={source.fieldsFailed} commonKeys={source.commonKeys} typeOf={fieldType} parse={parseExpression}
              onActive={setFieldsOpen}
              onPick={key => setAdd({ step: 'value', key, draft: { op: '=', values: [] } })}
              onExpression={c => { closeAdd(); addExpr(chipToExpr(c)); }} />
          ) : (
            <FilterValuePicker field={add.key} draft={add.draft} opGroups={opsForField(add.key, add.draft.op)}
              typeLabel={typeName(fieldType(add.key), lang)}
              suggest={(q, s) => source.suggest!(add.key, q, s)} seeds={source.seeds?.(add.key)}
              valueLabel={v => source.valueLabel?.(add.key, v)}
              onChange={d2 => setAdd({ step: 'value', key: add.key, draft: d2 })}
              onDone={d2 => commitAdd(add.key, d2)} />
          )}
        </PartPopover>
        {end}
      </span>
      <div className="trl-undo-wrap">
        <FilterUndo entry={undo.entry} onDismiss={undo.dismiss} className="trl-undo" />
      </div>
      {quick.length > 0 && <FilterQuickRow label={tl(service ? 'exploreP.quickService' : 'fq.quick', lang)} items={quick} />}
    </div>
  );
}
