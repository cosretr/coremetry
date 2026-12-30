// coremetry/metrics/QueryRow — v0.10.1862 (Metrics Explorer Faz 2 dilim 2.2;
// audit §1 öneri 3 "tek sorgu bileşeni", §4 satır anatomisi; mockup görünüm 1
// `#qrowA`).
//
// Soldan sağa SABİT anatomi: harf · metrik (tür rozeti) · kapsam çipi
// (kilitli, bağlam çubuğundan) · süzgeç çipleri · + süzgeç | fonksiyon ·
// "sayaç → rate" notu · topla + by çipleri | lejant · göster/gizle · ⋯.
// Metrics Explorer, Explore metrik satırı (2.6) ve panel editörü (Faz 3) bu
// bileşeni kullanır; model lib/metricsExplorer/model.ts (MxQuery).
//
// Seçicilerin hepsi sunucu araması (MetricPicker, LabelPick); `fnOptions` /
// `aggOptions` bir tüketicinin arka ucu desteklemediği seçenekleri kapatır
// (Explore'un /api/metrics/query yolu: irate, count, none yok).
import { useState } from 'react';
import { t, tf, useLang, useT, uiT } from '@/lib/i18n';
import { Eye, EyeOff, MoreHorizontal, Plus, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger,
  Popover, PopoverContent, PopoverTrigger,
} from '@/components/coremetry/overlay';
import { cn } from '@/lib/cn';
import type { MetricSourceParam } from '@/lib/metricSource';
import {
  defaultFnFor, isHistogramFn, isPercentileFn, withMetric, MX_AGGS, type MxAgg, type MxFn, type MxQuery,
} from '@/lib/metricsExplorer/model';
import { MetricPicker } from './MetricPicker';
import { FilterPopover } from './FilterPopover';
import { LabelNamePick } from './LabelPick';
import { AGG_LABEL, FN_LABEL, KIND_LABEL, fnHint, fnsForKind } from './labels';

export interface QueryRowScope {
  label: string;
  value: string;
}

export interface QueryRowProps {
  query: MxQuery;
  onChange(q: MxQuery): void;
  onRemove?(): void;
  onDuplicate?(): void;
  /** Bağlam çubuğunun cluster kapsamı (kilitli çip); null = kapsam yok. */
  scope?: QueryRowScope | null;
  /** Çipin ✕'i: bu sorgu tüm cluster'larda (tek tıkla kapanır, S6). */
  onScopeOff?(): void;
  /** Seçicilere geçen cluster (kapsam açıkken). */
  cluster?: string;
  src?: MetricSourceParam;
  fnOptions?: MxFn[];
  aggOptions?: MxAgg[];
  /** Lejant biçimi alanı (Explore satırında yok). */
  showLegend?: boolean;
  /** Toplaması sabit `sum` olan fonksiyonlar (Explore: rate / increase — sunucu sum ile toplar). */
  fixedSumFns?: MxFn[];
  /** Kapsayıcı satırda kalan genişliği doldur (Explore satırı). */
  grow?: boolean;
  className?: string;
}

export function Pill({ children, onRemove, removeLabel, className }: {
  children: React.ReactNode; onRemove?(): void; removeLabel?: string; className?: string;
}) {
  const lang = useLang();
  return (
    <span className={cn('inline-flex h-6 max-w-[22rem] items-center gap-1 rounded-md border bg-muted px-1.5 font-mono text-xs', className)}>
      {children}
      {onRemove && (
        <Button type="button" variant="ghost" size="icon-xs" className="size-4" aria-label={removeLabel ?? t('mx.x.remove', lang)} onClick={onRemove}>
          <X aria-hidden="true" />
        </Button>
      )}
    </span>
  );
}

export function QueryRow({
  query: q, onChange, onRemove, onDuplicate, scope, onScopeOff, cluster, src, fnOptions, aggOptions, showLegend = true, fixedSumFns, grow, className,
}: QueryRowProps) {
  const [fnOpen, setFnOpen] = useState(false);
  const [aggOpen, setAggOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [byOpen, setByOpen] = useState(false);
  const kind = q.metricKind;
  const fns = fnsForKind(kind).filter(f => !fnOptions || fnOptions.includes(f));
  const fnList = fns.includes(q.fn) ? fns : [q.fn, ...fns];
  const aggs = MX_AGGS.filter(a => !aggOptions || aggOptions.includes(a));
  const pct = isPercentileFn(q.fn);
  const fixedSum = isHistogramFn(q.fn) || !!fixedSumFns?.includes(q.fn);
  const autoNote = kind && kind !== 'unknown' && q.metric && q.fn === defaultFnFor(kind) && q.fn !== 'raw'
    ? `${KIND_LABEL[kind]} → ${FN_LABEL[q.fn].text}` : '';
  const set = (p: Partial<MxQuery>) => onChange({ ...q, ...p });
  const lang = useLang();
  const tn = useT();

  return (
    <div role="group" aria-label={tf('mx.x.queryN', lang, { id: q.id })} data-testid={`query-row-${q.id}`}
      className={cn('flex flex-wrap items-end gap-x-3 gap-y-1.5 border-b py-1.5 last:border-b-0', grow && 'min-w-0 flex-1 border-b-0 py-0', q.hidden && '[&>*:not([data-keep])]:opacity-60', className)}>
      <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-md bg-muted font-mono text-xs font-semibold" title={tf('mx.x.queryN', lang, { id: q.id })}>{q.id}</span>
      <Cap label={tn('mxRow.cap.metric')}>
      <MetricPicker value={q.metric} kind={kind} kindEstimated={q.kindEstimated} cluster={cluster} src={src}
        onPick={m => onChange(withMetric(q, m.name, m.typeSource === 'inferred' ? undefined : m.type, m.unit))} />
      </Cap>
      <Cap label={tn('mxRow.cap.filters')}>
      {scope && (
        <Pill className="border-dashed" onRemove={onScopeOff} removeLabel={t('mx.x.scopeRemove', lang)}>
          <span className="font-sans text-[10px] uppercase text-muted-foreground" title={t('mx.x.scopeTitle', lang)}>{t('mx.x.scopeWord', lang)}</span>
          <span className="truncate">{scope.label} = {scope.value}</span>
        </Pill>
      )}
      {q.filters.map((f, i) => (
        <span key={`${f.k}${f.op}${f.v}${i}`} className="inline-flex items-center">
          <FilterPopover metric={q.metric} cluster={cluster} value={f}
            triggerLabel={tf('mx.x.editFilter', lang, { f: `${f.k} ${f.op} ${f.v}` })}
            triggerClassName="h-6 rounded-r-none border border-r-0 bg-muted px-1.5 font-mono"
            trigger={<span className="max-w-[18rem] truncate">{f.k} {f.op} <span className="text-foreground">{f.v === '' ? '""' : f.v}</span></span>}
            onSave={nf => set({ filters: q.filters.map((x, j) => (j === i ? nf : x)) })} />
          <Button type="button" variant="ghost" size="icon-xs" className="h-6 rounded-l-none border border-l-0 bg-muted"
            aria-label={tf('mx.x.removeFilter', lang, { k: f.k })} onClick={() => set({ filters: q.filters.filter((_, j) => j !== i) })}>
            <X aria-hidden="true" />
          </Button>
        </span>
      ))}
      <FilterPopover metric={q.metric} cluster={cluster} triggerLabel={uiT('ui.m.addFilter2')} trigger={uiT('ui.m.plusFilter')}
        onSave={f => set({ filters: [...q.filters, f] })} />
      </Cap>

      <Cap label={tn('mxRow.cap.function')}>
      <DropdownMenu open={fnOpen} onOpenChange={setFnOpen}>
        <DropdownMenuTrigger asChild>
          <Button type="button" variant="outline" size="xs" aria-label={tf('mx.x.fnAria', lang, { f: FN_LABEL[q.fn].text })}>
            <span className="font-mono">{FN_LABEL[q.fn].text}</span>
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="min-w-56">
          <DropdownMenuRadioGroup value={q.fn} onValueChange={v => set({ fn: v as MxFn })}>
            {fnList.map(f => (
              <DropdownMenuRadioItem key={f} value={f} className="gap-3">
                <span className="font-mono">{FN_LABEL[f].text}</span>
                <span className="ml-auto text-xs text-muted-foreground">{fnHint(f, kind)}</span>
              </DropdownMenuRadioItem>
            ))}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
      {autoNote && (
        <span className="text-xs text-muted-foreground"
          title={tf('mx.x.autoTitle', lang, { kind: KIND_LABEL[kind!], est: q.kindEstimated ? t('mx.x.estParen', lang) : '', fn: FN_LABEL[q.fn].text })}>
          {autoNote}{q.kindEstimated ? t('mx.x.estimated', lang) : ''}
        </span>
      )}
      </Cap>

      <Cap label={tn('mxRow.cap.aggregation')}>
      {fixedSum ? (
        <span className="text-xs text-muted-foreground" title={pct ? t('mx.x.pctSum', lang) : t('mx.x.fixedSum', lang)}><span className="font-mono">sum</span></span>
      ) : (
        <DropdownMenu open={aggOpen} onOpenChange={setAggOpen}>
          <DropdownMenuTrigger asChild>
            <Button type="button" variant="outline" size="xs" aria-label={tf('mx.x.aggAria', lang, { a: AGG_LABEL[q.agg] })}>
              <span className="font-mono">{AGG_LABEL[q.agg]}</span>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            <DropdownMenuRadioGroup value={q.agg} onValueChange={v => set({ agg: v as MxAgg })}>
              {aggs.map(a => <DropdownMenuRadioItem key={a} value={a} className="font-mono">{AGG_LABEL[a]}</DropdownMenuRadioItem>)}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      </Cap>
      {(fixedSum || q.agg !== 'none') && (
        <Cap label={tn('mxRow.cap.split')}>
          {q.by.map(b => (
            <Pill key={b} onRemove={() => set({ by: q.by.filter(x => x !== b) })} removeLabel={tf('mx.x.ungroup', lang, { b })}>
              <span className="truncate">{b}</span>
            </Pill>
          ))}
          <Popover open={byOpen} onOpenChange={setByOpen}>
            <PopoverTrigger asChild>
              <Button type="button" variant="ghost" size="icon-xs" aria-label={t('mx.x.addGroup', lang)}><Plus aria-hidden="true" /></Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-[22rem] max-w-[calc(100vw-2rem)] p-0">
              <LabelNamePick metric={q.metric} cluster={cluster} exclude={q.by} label={t('mx.x.searchGroup', lang)}
                onPick={name => { if (!q.by.includes(name)) set({ by: [...q.by, name] }); setByOpen(false); }} />
            </PopoverContent>
          </Popover>
        </Cap>
      )}

      {showLegend && (
        <Cap label={tn('mxRow.cap.legend')}>
            <Input value={q.legend} onChange={e => set({ legend: e.target.value })} placeholder="{{service_name}}"
              className="h-6 w-44 px-1.5 font-mono text-xs md:text-xs bg-field dark:bg-field" aria-label={tf('mx.x.queryLegend', lang, { id: q.id })} />
        </Cap>
      )}
      <span className="flex-1" />
      <Button type="button" variant="ghost" size="icon-xs" data-keep
        aria-label={q.hidden ? tf('mx.x.queryShow', lang, { id: q.id }) : tf('mx.x.queryHide', lang, { id: q.id })}
        aria-pressed={q.hidden} onClick={() => set({ hidden: !q.hidden })}>
        {q.hidden ? <EyeOff aria-hidden="true" /> : <Eye aria-hidden="true" />}
      </Button>
      {(onDuplicate || onRemove) && (
        <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
          <DropdownMenuTrigger asChild>
            <Button type="button" variant="ghost" size="icon-xs" data-keep aria-label={tf('mx.x.queryMenu', lang, { id: q.id })}><MoreHorizontal aria-hidden="true" /></Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {onDuplicate && <DropdownMenuItem onSelect={onDuplicate}>{t('mx.x.duplicate', lang)}</DropdownMenuItem>}
            {onRemove && <DropdownMenuItem onSelect={onRemove} variant="destructive">{t('mx.x.delete', lang)}</DropdownMenuItem>}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}

// Cap — v0.10.2610 (Explore mockup kararı 1; operatör 2026-12-07 "A query
// kısmı daha okunur olsun, Dynatrace gibi"): her denetim kümesinin üstünde
// küçük başlık — Metric / Filters / Function / Aggregation / Split by / Legend.
// Metrics sayfası ile Explore metrik kaynağı aynı satırı kullanır.
function Cap({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div role="group" aria-label={label} className="flex min-w-0 flex-col gap-0.5">
      <span className="text-[10px] font-medium uppercase tracking-wide text-muted-foreground">{label}</span>
      <div className="flex flex-wrap items-center gap-1.5">{children}</div>
    </div>
  );
}
