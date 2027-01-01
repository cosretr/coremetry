// TracesFilterRow — filtre çubuğu FAZ 3 (mockup onaylı: docs/frontend/mockups/
// filtre-cubugu.html). /traces'in süzgeç satırı coremetry/FilterBar ailesiyle:
//   Servis · Operasyon · Süre · Yalnız hata · Yalnız kök | çipler · + Süzgeç | ● uygulanmadı · Ara
// Kardeşler (DOM sırası = Tab sırası): Geri al bildirimi, hızlı / son
// kullanılan satırı.
//
// Liste şablonu FAZ 4 (audit §5.1 Traces satırı) — çubuk artık coremetry/ListPage'i
// çizer (LogsQueryBar emsali; kabuk + çubuk, sayfa gövdesi `children`):
//   header        grafik kartı (Volume / Latency; çubuğun ÜSTÜNDE, bugünkü sıra)
//   search        Servis yuvası (`/` hedefi ve ≤640px'te ana yüzeyde kalan; FAZ 3
//                 mockup'ındaki sıra korunur — §5.1'in "OperationPicker" önerisi
//                 FAZ 3'ten önceydi)
//   filters       Operasyon · Süre · Yalnız hata · Yalnız kök · çipler · + Süzgeç
//   saved         Saved ▾          actions  Reset · ⬇ CSV       primaryAction  ● uygulanmadı · Ara
//   belowControls Geri al bildirimi + hızlı süzgeç satırı (çubuğa bitişik kalır)
//   resultInfo    "N total · sorted by" + dürüstlük rozetleri (Pager'dan)
//   viewOptions   Traces / Aggregated / Shapes · Aggregated alanları · Sütunlar (N) ▾
// ⌘Enter kapsamı bugünkü sarmalayıcıyla aynı: çubuk, hızlı satır, sağ küme ve
// görünüm seçenekleri; grafik ve tablo değil. Her yuva içeriği kutu üretmeyen
// `.trl-fbwrap` (display: contents) ile sarılır.
//
// 2026-12-18 (operatör: "her seferinde Ara'ya basmak zorundayım") — karar 5
// "B" geri alındı: `onDraft` yalnız TAMAMLANMIŞ seçimlerde çağrılır ve sayfa
// onu aynı olayda uygular (Traces.tsx commitDraft; tek tur, net değişiklik
// yoksa istek yok). Yazılan metin (arama metni, süre sayıları, çip değeri)
// açık parçanın yerel durumunda kalır; Enter / onay / seçim olmadan onDraft
// çağrılmaz. Ara / ⌘Enter bekleyeni uygular, yoksa yeniler. Bu bileşen sorgu
// atmaz; yalnız öneri uçlarını (servis / operasyon adları, anahtar ve değer
// önerileri) çağırır — açılır parça açıkken.
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { ListPage } from '@/components/coremetry/ListPage';
import { api } from '@/lib/api';
import {
  FilterApply, FilterChipParts, FilterFieldPicker, FilterRangeForm, FilterSlot, FilterSlotPicker,
  FilterQuickRow, FilterToggle, FilterUndo, FilterValuePicker, PartPopover, opShort, typeName, useApplyShortcut, useFilterUndo,
  type FilterFieldSource, type RangeValue, type ValueDraft,
} from '@/components/coremetry/FilterBar';
import { Button } from '@/components/shadcn/button';
import {
  chipToExpr, chipWith, exprToChip, fieldType, formatInline, isNoValuePartOp, normalizeArity,
  opsForField, parseExpression, type FilterPartChip,
} from '@/lib/filterChipExpr';
import {
  OP_SHORT, TRACES_EXTRA_FILTER_KEYS, chipDisplay, chipValueLabel, filterKey, parseRecent, pushRecent, withExtraKeys,
} from '@/lib/filterQuery';
import { useAttributeKeys } from '@/lib/useAttributeKeys';
import type { AttrKeyWindow } from '@/lib/attrKeyWindow';
import { isHttpStatusKey } from '@/lib/httpStatusDisplay';
import { duration } from '@/lib/format/duration';
import { t as tl, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { SERVICE_RECENT_KEY } from '@/components/ServicePicker';
import { traceIdJump } from './traceIdJump';
import { exprPlainText } from './chipText';
import {
  FILTER_SUGGESTED_VALUES, TRACES_QUICK_FILTERS, appliedFilters, patchBasic, pickService, removeChipAt, replaceChip, restoreChip, upsertChip,
  type PendingMarks, type TracesFilterState,
} from './filterDraft';

const COMMON_KEYS = ['http.method', 'http.status_code', 'http.route', 'status_code', 'status', 'kind', 'duration_ms'];
const RECENT_KEY = 'traces-recent-filters';
const DURATION_PRESETS = ['100', '500', '1000', '5000'];

type Slot = 'service' | 'op' | 'duration' | 'add' | null;
type AddState = { step: 'field' } | { step: 'value'; key: string; draft: ValueDraft };

export interface TracesFilterRowProps {
  draft: TracesFilterState;
  marks: PendingMarks;
  pending: boolean;
  /** Tamamlanmış seçim: sayfa taslağa yazar ve aynı olayda uygular. */
  onDraft(update: (d: TracesFilterState) => TracesFilterState): void;
  onApply(): void;
  onTraceJump(id: string): void;
  /** Gruplu AND/OR kipinde çip satırı çubukta yok (FilterGroupBuilder altta). */
  grouped: boolean;
  rootDefLabel: string;
  /** Grafik kartı (yalnız Traces görünümünde) — çubuğun üstü. */
  header?: ReactNode;
  /** Saved ▾ (SavedViewsBar compact). */
  saved: ReactNode;
  /** Reset · ⬇ CSV. */
  actions: ReactNode;
  /** Sonuç sayısı + sıralama + rozetler (yalnız satır varken). */
  resultInfo?: ReactNode;
  /** Görünüm anahtarı, Aggregated alanları, "Sütunlar (N) ▾". */
  viewOptions: ReactNode;
  /** Sayfa gövdesi (bantlar, gruplu kurucu, tablo + Pager). */
  children: ReactNode;
  attrWindow: AttrKeyWindow;
  rangeNs: { from: number; to: number };
}

function loadRecent(): FilterExpr[] {
  try { return parseRecent(localStorage.getItem(RECENT_KEY)); } catch { return []; }
}

const sameExpr = (a: FilterExpr, b: FilterExpr) => filterKey(a) === filterKey(b);

export function TracesFilterRow(p: TracesFilterRowProps) {
  const lang = useLang();
  const { draft, marks, onDraft } = p;
  const b = draft.basic;
  const [open, setOpen] = useState<Slot>(null);
  const [add, setAdd] = useState<AddState>({ step: 'field' });
  const [range, setRange] = useState<RangeValue>({ min: '', max: '' });
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [recent, setRecent] = useState<FilterExpr[]>(loadRecent);
  const undo = useFilterUndo();
  const groupRef = useRef<HTMLSpanElement>(null);
  const focusAfterRemove = useRef<number | null>(null);
  const onKeyDown = useApplyShortcut(p.onApply);

  // Anahtar keşfi yalnız alan seçicisi açıkken (öneri isteği; sorgu turu değil).
  const exprs = useMemo(() => appliedFilters(draft), [draft]);
  const { keys, observed, failed } = useAttributeKeys(exprs, p.attrWindow, fieldsOpen);
  const source = useMemo<FilterFieldSource>(() => {
    const counts = new Map(observed.map(o => [o.key, o.count]));
    return {
      fields: withExtraKeys(keys, TRACES_EXTRA_FILTER_KEYS).map(k => ({ key: k, count: counts.get(k) })),
      fieldsFailed: failed,
      commonKeys: COMMON_KEYS,
      onFieldsOpen: setFieldsOpen,
      opsFor: opsForField,
      typeOf: fieldType,
      suggest: (key, q) => api.attributeValues(key, '1h', 200, q || undefined, p.rangeNs)
        .then(rows => (rows ?? []).map(r => ({ value: r.value, count: r.count }))),
      seeds: key => FILTER_SUGGESTED_VALUES[key] ?? [],
      valueLabel: (key, v) => (isHttpStatusKey(key) && v === '0' ? `0 — ${tl('trc.noHttpStatus', lang)}` : undefined),
      parse: parseExpression,
      // 2026-12-18 — "Ara ile gönderilir" ipucu düştü: onay anında uygular.
    };
  }, [keys, observed, failed, p.rangeNs, lang]);

  // × sonrası odak: aynı konumdaki (sonraki) çipin ×'i, yoksa "+ Süzgeç".
  useEffect(() => {
    const i = focusAfterRemove.current;
    if (i === null) return;
    focusAfterRemove.current = null;
    const g = groupRef.current;
    const next = g?.querySelector<HTMLElement>(`[data-chip-index="${i}"] [data-part="x"]`) ?? g?.querySelector<HTMLElement>('[data-part="add"]');
    next?.focus();
  }, [draft.chips.length]);

  const record = (f: FilterExpr) => {
    const r = pushRecent(recent, f);
    setRecent(r);
    try { localStorage.setItem(RECENT_KEY, JSON.stringify(r)); } catch { /* özel pencere */ }
  };
  const addExpr = (f: FilterExpr) => { onDraft(d => upsertChip(d, f)); record(f); };

  const chipText = (f: FilterExpr) => exprPlainText(f, lang);
  const removeChip = (i: number) => {
    const { removed } = removeChipAt(draft, i);
    if (!removed) return;
    onDraft(d => removeChipAt(d, i).state);
    focusAfterRemove.current = i;
    undo.show({ message: tl('fb.undo.removed', lang), text: chipText(removed.chip.expr), undo: () => onDraft(d => restoreChip(d, removed)) });
  };
  const copyChip = (f: FilterExpr) => {
    const r = exprToChip(f);
    const out = r.ok ? formatInline(r.chip) : { text: chipText(f), exact: false };
    void navigator.clipboard?.writeText(out.text).catch(() => undefined);
    undo.show({ message: tl(out.exact ? 'fb.undo.copied' : 'fb.undo.copiedShown', lang), text: out.text });
  };
  const clearSlot = (slot: 'service' | 'op' | 'duration') => {
    const prev = { ...b };
    const patch = slot === 'service' ? { service: '' } : slot === 'op' ? { op: '', search: '' } : { minMs: '', maxMs: '' };
    const label = tl(slot === 'service' ? 'tracesP.slot.service' : slot === 'op' ? 'tracesP.slot.op' : 'tracesP.slot.duration', lang);
    const text = slot === 'service' ? prev.service : slot === 'op' ? (prev.op || prev.search) : durationSummary(prev.minMs, prev.maxMs);
    onDraft(d => patchBasic(d, patch));
    const back = slot === 'service' ? { service: prev.service } : slot === 'op' ? { op: prev.op, search: prev.search } : { minMs: prev.minMs, maxMs: prev.maxMs };
    undo.show({ message: tl('fb.undo.removed', lang), text: `${label}: ${text}`, undo: () => onDraft(d => patchBasic(d, back)) });
  };

  // Servis A → B: A'dan seçilmiş operasyon aynı uygulamada düşer (pickService);
  // sessiz kalmasın diye Geri al'lı bildirim (Geri al servis + op'u birlikte döndürür).
  const pickServiceSlot = (v: string) => {
    const prevService = b.service;
    const { droppedOp } = pickService(draft, v);
    onDraft(d => pickService(d, v).state);
    setOpen(null);
    if (droppedOp) {
      undo.show({ message: tl('fb.undo.removed', lang), text: `${tl('tracesP.slot.op', lang)}: ${droppedOp}`,
        undo: () => onDraft(d => patchBasic(d, { service: prevService, op: droppedOp })) });
    }
  };

  const msText = (v: string) => duration(Number(v), lang);
  const durationSummary = (min: string, max: string) =>
    min && max ? `${msText(min)} – ${msText(max)}` : min ? `≥ ${msText(min)}` : max ? `≤ ${msText(max)}` : '';

  // "+ Süzgeç": alan → değer (işleç "=" başlar); ifade doğrudan çip olur.
  const closeAdd = () => { setOpen(null); setAdd({ step: 'field' }); };
  const commitAdd = (key: string, d: ValueDraft) => {
    closeAdd();
    const op = normalizeArity(d.op, d.values.length);
    if (!isNoValuePartOp(op) && d.values.length === 0) return;
    addExpr(chipToExpr(chipWith(key, op, d.values)));
  };
  const addGhost = add.step === 'value' && open === 'add' ? add : null;

  const chipParts = draft.chips.map((c, i) => {
    const r = exprToChip(c.expr);
    const disp = chipDisplay(c.expr);
    const special = disp.key !== c.expr.k;
    const chip: FilterPartChip = r.ok
      ? { ...r.chip, ...(c.disabled ? { disabled: true } : {}), ...(c.pinned ? { pinned: true } : {}) }
      : { key: c.expr.k, op: '=', ...(c.disabled ? { disabled: true } : {}) };
    return (
      <FilterChipParts key={`${i}:${filterKey(c.expr)}`} index={i} chip={chip} source={source} pending={marks.chips[i]}
        raw={r.ok ? undefined : { opText: OP_SHORT[c.expr.op] ?? String(c.expr.op), valueText: c.expr.v.join(', '), reason: tl(`fb.reason.${r.reason}`, lang) }}
        display={special ? { key: disp.key, value: disp.value } : undefined}
        title={tf('fq.chipTip', lang, { k: c.expr.k, op: c.expr.op, v: chipValueLabel(c.expr) })}
        onChange={next => {
          const expr = chipToExpr(next);
          onDraft(d => replaceChip(d, i, {
            expr: d.chips[i] && sameExpr(d.chips[i].expr, expr) ? d.chips[i].expr : expr,
            ...(next.disabled ? { disabled: true } : {}), ...(next.pinned ? { pinned: true } : {}),
          }));
          if (!sameExpr(c.expr, expr)) record(expr);
        }}
        onRemove={() => removeChip(i)} onCopy={() => copyChip(c.expr)} />
    );
  });

  const quick = [...TRACES_QUICK_FILTERS, ...recent.filter(r => !TRACES_QUICK_FILTERS.some(q => sameExpr(q, r)))];

  // ⌘Enter dinleyicisi: kutu üretmeyen sarmalayıcı (`.trl-fbwrap`, display: contents).
  // Operasyon kutusunda yazılan (henüz Enter'lanmamış) metin; açılışta sıfırlanır.
  const opTypedRef = useRef('');
  const onOpTyped = (q: string) => {
    const tid = traceIdJump(q);
    if (tid) { p.onTraceJump(tid); return; }
    onDraft(d => patchBasic(d, { search: q, op: '' }));
    setOpen(null);
  };
  const kd = (n: ReactNode) => <div className="trl-fbwrap" onKeyDown={onKeyDown}>{n}</div>;

  return (
    <ListPage
      header={p.header}
      search={kd(
        <FilterSlot data-pc-lead data-shortcut-search data-tour="traces-service" label={tl('tracesP.slot.service', lang)} value={b.service}
          pending={marks.service} open={open === 'service'} onOpen={() => setOpen('service')} onClose={() => setOpen(null)}
          onClear={() => clearSlot('service')} dialogLabel={tl('tracesP.slot.service', lang)}>
          <FilterSlotPicker value={b.service} placeholder={tl('tracesP.slot.serviceSearch', lang)} recentKey={SERVICE_RECENT_KEY}
            search={q => api.serviceNames(q, 200).then(r => ({ items: r.names, total: r.total }))}
            typedLabel={q => tf('tracesP.slot.serviceTyped', lang, { q })} footer={tl('tracesP.slot.foot', lang)}
            onPick={v => pickServiceSlot(v)}
            onTyped={q => pickServiceSlot(q)} />
        </FilterSlot>
      )}
      filtersActive={[b.op || b.search, b.minMs || b.maxMs, b.hasError, b.rootOnly].filter(Boolean).length
        + (p.grouped ? 0 : draft.chips.filter(c => !c.disabled).length)}
      filters={kd(<>
        <FilterSlot label={tl('tracesP.slot.op', lang)} value={b.op || b.search} pending={marks.operation}
          open={open === 'op'} onOpen={() => { opTypedRef.current = ''; setOpen('op'); }}
          onClose={how => {
            // Dışarı tık / Ara tıkı (onay): okla seçim yapılmadan yazılan metin
            // uygulanır, düşmez (Esc = vazgeç).
            const q = opTypedRef.current.trim();
            opTypedRef.current = '';
            setOpen(null);
            if (how === 'commit' && q) onOpTyped(q);
          }}
          onClear={() => clearSlot('op')} dialogLabel={tl('tracesP.slot.op', lang)} contentClassName="w-96">
          <FilterSlotPicker value={b.op} placeholder={tl('tracesP.slot.opSearch', lang)} scope={b.service}
            recentKey={`operation:${b.service || '*'}`}
            search={q => api.operationNames(b.service || undefined, q, 200, 0, p.rangeNs).then(r => ({ items: r.names, total: r.total }))}
            typedLabel={q => (traceIdJump(q) ? null : tf('tracesP.slot.opTyped', lang, { q }))}
            extraItems={q => {
              const tid = traceIdJump(q);
              return tid ? [{ key: 'trace', label: tf('tracesP.slot.traceGo', lang, { id: `${tid.slice(0, 12)}…` }), onSelect: () => p.onTraceJump(tid) }] : [];
            }}
            footer={tl('tracesP.slot.foot', lang)}
            onPick={v => { onDraft(d => patchBasic(d, { op: v, search: '' })); setOpen(null); }}
            onQuery={q => { opTypedRef.current = q; }}
            onTyped={q => { opTypedRef.current = ''; onOpTyped(q); }} />
        </FilterSlot>
        <FilterSlot data-tour="traces-min-ms" label={tl('tracesP.slot.duration', lang)} value={durationSummary(b.minMs, b.maxMs)}
          pending={marks.duration} open={open === 'duration'}
          onOpen={() => { setRange({ min: b.minMs, max: b.maxMs }); setOpen('duration'); }}
          onClose={how => {
            setOpen(null);
            if (how === 'commit') onDraft(d => patchBasic(d, { minMs: range.min, maxMs: range.max }));
          }}
          onClear={() => clearSlot('duration')} dialogLabel={tl('tracesP.slot.duration', lang)} contentClassName="w-72">
          <FilterRangeForm value={range} onChange={setRange} presetCommits
            presets={DURATION_PRESETS.map(v => ({ min: v, label: `≥ ${msText(v)}` }))}
            onDone={v => { setOpen(null); onDraft(d => patchBasic(d, { minMs: v.min, maxMs: v.max })); }} />
        </FilterSlot>
        <FilterToggle label={tl('tracesP.f.errorsOnly', lang)} title={tl('trc.f.errorsTip', lang)} tone="err"
          pressed={b.hasError} pending={marks.hasError} onPressedChange={v => onDraft(d => patchBasic(d, { hasError: v }))} />
        <FilterToggle label={tl('tracesP.f.rootOnly', lang)} title={tf('trc.f.rootTip', lang, { def: p.rootDefLabel })}
          pressed={b.rootOnly} pending={marks.rootOnly} onPressedChange={v => onDraft(d => patchBasic(d, { rootOnly: v }))} />
        {!p.grouped && (
          <span ref={groupRef} className="trl-chips" role="group" aria-label={tl('fb.chips', lang)} data-tour="traces-active-chips">
            {chipParts}
            {addGhost && (
              <span className="trl-ghost" aria-hidden="true">
                <span className="mono">{addGhost.key}</span> <span>{opShort(normalizeArity(addGhost.draft.op, addGhost.draft.values.length), lang)}</span>{' '}
                <span className="mono">{addGhost.draft.values.join(', ') || tl('fb.chip.valuePh', lang)}</span>
              </span>
            )}
            <PartPopover open={open === 'add'} onOpen={() => { setAdd({ step: 'field' }); setOpen('add'); }}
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
                  typeLabel={typeName(fieldType(add.key), lang)} hint={source.applyHint}
                  suggest={(q, s) => source.suggest!(add.key, q, s)} seeds={source.seeds?.(add.key)}
                  valueLabel={v => source.valueLabel?.(add.key, v)}
                  onChange={d2 => setAdd({ step: 'value', key: add.key, draft: d2 })}
                  onDone={d2 => commitAdd(add.key, d2)} />
              )}
            </PartPopover>
          </span>
        )}
      </>)}
      saved={kd(p.saved)}
      actions={kd(p.actions)}
      primaryAction={kd(<FilterApply data-pc-pin pending={p.pending} onApply={p.onApply} />)}
      belowControls={kd(<>
        <div className="trl-undo-wrap">
          <FilterUndo entry={undo.entry} onDismiss={undo.dismiss} className="trl-undo" />
        </div>
        {/* Hızlı süzgeçler tek satır, sarmaz (FilterQuickRow). "Sütunlar (N) ▾" FAZ 4'te
            görünüm seçeneklerinde (tablo üstü sağ). */}
        {!p.grouped && quick.length > 0 && (
          <FilterQuickRow data-tour="traces-quick-chips" label={tl('fq.quick', lang)}
            items={quick.map((f, i) => {
              const isQuick = i < TRACES_QUICK_FILTERS.length;
              return {
                key: `q:${filterKey(f)}`, label: `${isQuick ? '' : '⟲ '}${exprPlainText(f, lang)}`,
                title: tl(isQuick ? 'fq.addTip' : 'fq.recentTip', lang), onSelect: () => addExpr(f),
              };
            })} />
        )}
      </>)}
      resultInfo={p.resultInfo}
      viewOptions={kd(p.viewOptions)}>
      {p.children}
    </ListPage>
  );
}
