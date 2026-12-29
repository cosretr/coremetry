import { useRef, useState, type ReactNode } from 'react';
import { Plus, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { Field, SelectField } from '@/components/coremetry/Field';
import { FilterPopover, LabelNamePick, Pill } from '@/components/coremetry/metrics';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { MetricNamePicker } from '@/components/MetricNamePicker';
import { durationSec } from '@/lib/format/duration';
import type { MxFilter } from '@/lib/metricsExplorer/model';
import { t, tf, useLang } from '@/lib/i18n';
import type { AlertRule, MetricInfo, MetricRuleAgg, RuleMetricFilter, RuleTarget } from '@/lib/types';
import { COMPARATORS, SEVERITIES } from '@/pages/alerts/constants';
import { MetricRulePreview } from './MetricRulePreview';
import {
  CMP_KEY, MAX_METRIC_FILTERS, MAX_METRIC_GROUPS, METRIC_RULE_AGGS, METRIC_RULE_OPS,
  cooldownOptions, defaultAggFor, forOptions, metricRuleAutoName, metricRuleDetails, metricRuleIssues, windowOptions,
} from './metricRule';

type Draft = Partial<AlertRule>;

const CAP = 'text-[length:var(--fs-sm)] leading-tight text-(--text2)';
const toMx = (f: RuleMetricFilter): MxFilter => ({ k: f.key, op: f.op, v: f.value });
const fromMx = (f: MxFilter): RuleMetricFilter => ({ key: f.k, op: f.op === '!=' ? '!=' : '=', value: f.v });

// MetricRuleFields — "Başka bir metrik" kuralının formu. Önce metrik ve eşik;
// gerisi varsayılanla dolu, kapalı "Ayrıntılar"da. `children`: bütün kuralların
// ortak alanları (runbook, bildirim), yine ayrıntılarda.
export function MetricRuleFields({ draft, setDraft, showIssues, onBack, children }: {
  draft: Draft;
  setDraft: (fn: (d: Draft) => Draft) => void;
  /** Kaydetme denendi: eksikler alanlarında yazılır. */
  showIssues: boolean;
  onBack: () => void;
  children: ReactNode;
}) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const [groupOpen, setGroupOpen] = useState(false);
  const [unit, setUnit] = useState('');
  // Toplama elle seçildiyse (ya da kayıtlı kuraldan geldiyse) metrik seçimi onu değiştirmez.
  const aggChosen = useRef(!!draft.target?.metricName);

  const tg = draft.target ?? { kind: 'vm_metric' };
  const metricName = tg.metricName ?? '';
  const filters = tg.metricFilters ?? [];
  const groups = tg.groupBy ?? [];
  const issues = metricRuleIssues(draft);
  const err = (k: typeof issues[number], key: string) => (showIssues && issues.includes(k) ? t(key, lang) : undefined);
  const bucketErr = err('bucket', 'alertsP.m.err.bucket');

  const set = (p: Draft) => setDraft(d => ({ ...d, ...p }));
  const setTarget = (p: Partial<RuleTarget>) => setDraft(d => ({ ...d, target: { ...(d.target as RuleTarget), ...p } }));
  const setAgg = (aggregation: MetricRuleAgg) => { aggChosen.current = true; setTarget({ aggregation }); };
  const saveFilter = (f: MxFilter, at?: number) => {
    if (!f.v.trim()) return; // sunucu boş değer kabul etmez
    setTarget({ metricFilters: at === undefined ? [...filters, fromMx(f)] : filters.map((x, i) => (i === at ? fromMx(f) : x)) });
  };
  const picked = (m: MetricInfo) => {
    setUnit(m.unit);
    if (!aggChosen.current) setTarget({ aggregation: defaultAggFor(m) });
  };
  const secs = (v: number) => (v === 0 ? t('alertsP.m.none', lang) : durationSec(v, lang));
  const metricErr = err('metric', 'alertsP.m.err.metric');

  return (
    <div className="flex flex-col gap-3" data-metric-rule-form>
      <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-baseline justify-between gap-x-2">
            <span className={CAP}>{t('alertsP.f.metric', lang)}</span>
            <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={onBack}>{t('alertsP.m.back', lang)}</Button>
          </div>
          <MetricNamePicker service="" src="vm" value={metricName} width="100%"
            ariaLabel={t('alertsP.f.metric', lang)} placeholder={t('alertsP.m.metricPh', lang)}
            onChange={v => { setUnit(''); setTarget({ metricName: v }); }} onPick={picked} />
          {metricErr && <span role="alert" className="field-error">{metricErr}</span>}
        </div>
        <SelectField label={t('alertsP.f.comparator', lang)} value={draft.comparator}
          onChange={e => set({ comparator: e.target.value })}>
          {COMPARATORS.map(c => <option key={c} value={c}>{t(`alertsP.m.cmp.${CMP_KEY[c]}`, lang)}</option>)}
        </SelectField>
        <Field label={unit ? tf('alertsP.f.thresholdUnit', lang, { unit: tg.aggregation === 'rate' ? `${unit}/s` : unit }) : t('alertsP.f.threshold', lang)}
          type="number" step="any" value={draft.threshold ?? ''} error={err('threshold', 'alertsP.m.err.threshold')}
          onChange={e => set({ threshold: e.target.value === '' ? undefined : Number(e.target.value) })} />
      </div>
      <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
        <Field label={t('alertsP.m.name', lang)} value={draft.name ?? ''} placeholder={metricRuleAutoName(draft)}
          onChange={e => set({ name: e.target.value })} />
        <SelectField label={t('alertsP.col.severity', lang)} value={draft.severity}
          onChange={e => set({ severity: e.target.value })}>
          {SEVERITIES.map(s => <option key={s} value={s}>{s}</option>)}
        </SelectField>
      </div>

      <CollapsedSection title={t('alertsP.m.details', lang)} summary={metricRuleDetails(draft, lang)}
        open={open || !!bucketErr} onOpenChange={setOpen}>
        <div className="flex flex-col gap-3">
          <div role="group" aria-label={t('alertsP.m.filters', lang)} className="flex flex-col gap-1">
            <span className={CAP}>{t('alertsP.m.filters', lang)}</span>
            <div className="flex flex-wrap items-center gap-1.5">
              {filters.map((f, i) => (
                <span key={`${f.key}${f.op}${f.value}${i}`} className="inline-flex items-center">
                  <FilterPopover metric={metricName} src="vm" ops={METRIC_RULE_OPS} value={toMx(f)}
                    triggerLabel={tf('mx.x.editFilter', lang, { f: `${f.key} ${f.op} ${f.value}` })}
                    triggerClassName="h-6 rounded-r-none border border-r-0 bg-muted px-1.5 font-mono"
                    trigger={<span className="max-w-[18rem] truncate">{f.key} {f.op} {f.value}</span>}
                    onSave={nf => saveFilter(nf, i)} />
                  <Button type="button" variant="ghost" size="icon-xs" className="h-6 rounded-l-none border border-l-0 bg-muted"
                    aria-label={tf('mx.x.removeFilter', lang, { k: f.key })}
                    onClick={() => setTarget({ metricFilters: filters.filter((_, j) => j !== i) })}>
                    <X aria-hidden="true" />
                  </Button>
                </span>
              ))}
              {filters.length < MAX_METRIC_FILTERS && (
                <FilterPopover metric={metricName} src="vm" ops={METRIC_RULE_OPS}
                  triggerLabel={t('alertsP.m.addFilter', lang)} trigger={<><Plus aria-hidden="true" />{t('alertsP.m.addFilter', lang)}</>}
                  onSave={f => saveFilter(f)} />
              )}
            </div>
            {bucketErr && <span role="alert" className="field-error">{bucketErr}</span>}
          </div>
          <div role="group" aria-label={t('alertsP.m.groupBy', lang)} className="flex flex-col gap-1">
            <span className={CAP}>{t('alertsP.m.groupBy', lang)}</span>
            <div className="flex flex-wrap items-center gap-1.5">
              {groups.map(g => (
                <Pill key={g} onRemove={() => setTarget({ groupBy: groups.filter(x => x !== g) })} removeLabel={tf('mx.x.ungroup', lang, { b: g })}>
                  <span className="truncate">{g}</span>
                </Pill>
              ))}
              {groups.length < MAX_METRIC_GROUPS && (
                <Popover open={groupOpen} onOpenChange={setGroupOpen}>
                  <PopoverTrigger asChild>
                    <Button type="button" variant="ghost" size="xs"><Plus aria-hidden="true" />{t('alertsP.m.addGroup', lang)}</Button>
                  </PopoverTrigger>
                  <PopoverContent align="start" className="w-[22rem] max-w-[calc(100vw-2rem)] p-0">
                    <LabelNamePick metric={metricName} src="vm" exclude={groups} label={t('mx.x.searchGroup', lang)}
                      onPick={g => { if (!groups.includes(g)) setTarget({ groupBy: [...groups, g] }); setGroupOpen(false); }} />
                  </PopoverContent>
                </Popover>
              )}
            </div>
          </div>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
            <SelectField label={t('alertsP.m.agg', lang)} value={tg.aggregation} onChange={e => setAgg(e.target.value as MetricRuleAgg)}>
              {METRIC_RULE_AGGS.map(a => <option key={a} value={a}>{t(`alertsP.m.agg.${a}`, lang)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.col.window', lang)} value={draft.windowSec} onChange={e => set({ windowSec: Number(e.target.value) })}>
              {windowOptions(draft.windowSec).map(v => <option key={v} value={v}>{durationSec(v, lang)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.m.for', lang)} value={draft.forSec ?? 0} onChange={e => set({ forSec: Number(e.target.value) })}>
              {forOptions(draft.forSec).map(v => <option key={v} value={v}>{secs(v)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.m.cooldown', lang)} value={draft.cooldownSec ?? 0} onChange={e => set({ cooldownSec: Number(e.target.value) })}>
              {cooldownOptions(draft.cooldownSec).map(v => <option key={v} value={v}>{secs(v)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.m.noData', lang)} value={tg.noData || 'keep'}
              hint={groups.length > 0 && tg.noData !== 'resolve' ? t('alertsP.m.noData.keepHint', lang) : undefined}
              onChange={e => setTarget({ noData: e.target.value === 'resolve' ? 'resolve' : 'keep' })}>
              <option value="keep">{t('alertsP.m.noData.keep', lang)}</option>
              <option value="resolve">{t('alertsP.m.noData.resolve', lang)}</option>
            </SelectField>
          </div>
          {children}
        </div>
      </CollapsedSection>
      <MetricRulePreview draft={draft} onUseRate={() => setAgg('rate')} />
    </div>
  );
}
