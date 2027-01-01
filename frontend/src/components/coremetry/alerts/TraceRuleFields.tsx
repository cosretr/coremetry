import { useState, type ReactNode } from 'react';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { CheckboxField, Field, SelectField } from '@/components/coremetry/Field';
import { OperationPicker } from '@/components/OperationPicker';
import { ServicePicker } from '@/components/ServicePicker';
import { durationSec } from '@/lib/format/duration';
import { t, tf, useLang } from '@/lib/i18n';
import type { AlertRule, FilterExpr, RuleTarget } from '@/lib/types';
import { COMPARATORS, SEVERITIES } from '@/pages/alerts/constants';
import { ExploreFilterChips } from '@/pages/explore/ExploreFilterChips';
import { exprPlainText } from '@/pages/traces/chipText';
import { CMP_KEY, cooldownOptions, forOptions } from './metricRule';
import { ClusterValuePicker, EnvValuePicker } from './RemotePickers';
import { TraceRulePreview } from './TraceRulePreview';
import {
  MAX_TRACE_FILTERS, TRACE_METRICS, TRACE_WINDOWS, errorsOnlyApplies, filterFits, isAnySpanKey, minDurationApplies,
  needsWeight, traceRuleAutoName, traceRuleIssues, withTraceMetric, type TraceMetric,
} from './traceRule';

type Draft = Partial<AlertRule>;

const CAP = 'text-[length:var(--fs-sm)] leading-tight text-(--text2)';
const SUGGEST: Readonly<Record<string, readonly string[]>> = {};

// TraceRuleFields — "Trace araması" kuralının formu: hangi istekler, hangi ölçü,
// hangi eşik. Gerisi varsayılanla dolu, kapalı "Ayrıntılar"da. `children`: bütün
// kuralların ortak alanları (runbook, bildirim).
export function TraceRuleFields({ draft, setDraft, showIssues, weightReady, children }: {
  draft: Draft;
  setDraft: (fn: (d: Draft) => Draft) => void;
  /** Kaydetme denendi: eksikler alanlarında yazılır. */
  showIssues: boolean;
  /** false: başarılı istekleri de sayan ölçüler bu kurulumda hesaplanamaz. undefined: henüz bilinmiyor. */
  weightReady: boolean | undefined;
  children: ReactNode;
}) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const tg = draft.target ?? { kind: 'trace_query' };
  const filters = tg.traceFilters ?? [];
  const issues = traceRuleIssues(draft, weightReady);
  const err = (k: typeof issues[number], key: string) => (showIssues && issues.includes(k) ? t(key, lang) : undefined);

  const set = (p: Draft) => setDraft(d => ({ ...d, ...p }));
  const setTarget = (p: Partial<RuleTarget>) => setDraft(d => ({ ...d, target: { ...(d.target as RuleTarget), ...p } }));
  const secs = (v: number) => (v === 0 ? t('alertsP.m.none', lang) : durationSec(v, lang));
  const unfit = filters.filter(f => !filterFits(f));
  const filterErr = filters.length > MAX_TRACE_FILTERS ? tf('alertsP.t.err.filterMax', lang, { n: MAX_TRACE_FILTERS })
    : unfit.length ? tf('alertsP.t.err.filter', lang, { f: unfit.map(f => exprPlainText(f, lang)).join(', ') }) : '';
  const serviceErr = err('service', 'alertsP.t.err.service');
  const unit = draft.metric?.endsWith('_ms') ? 'ms' : draft.metric === 'trace_error_rate' ? '%' : '';
  const isCount = draft.metric === 'trace_count' || draft.metric === 'trace_error_count';
  const details = [
    durationSec(draft.windowSec, lang),
    draft.forSec ? tf('alertsP.m.forPart', lang, { d: durationSec(draft.forSec, lang) }) : '',
    tg.env ? tf('alertsP.t.envPart', lang, { v: tg.env }) : t('alertsP.t.allEnvs', lang),
    tg.cluster ? tf('alertsP.t.clusterPart', lang, { v: tg.cluster }) : t('alertsP.t.allClusters', lang),
  ].filter(Boolean).join(' · ');

  return (
    <div className="flex flex-col gap-3" data-trace-rule-form>
      <div className="grid gap-3 md:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-1">
          <span className={CAP}>{t('alertsP.col.service', lang)}</span>
          <ServicePicker value={tg.service ?? ''} placeholder={t('alertsP.f.servicePh', lang)} width="100%"
            onChange={service => setTarget({ service })} />
          {serviceErr && <span role="alert" className="field-error">{serviceErr}</span>}
        </div>
        <div className="flex min-w-0 flex-col gap-1">
          <span className={CAP}>{t('alertsP.t.operation', lang)}</span>
          <OperationPicker service={tg.service} value={tg.operation ?? ''} placeholder={t('alertsP.t.operationPh', lang)} width="100%"
            onChange={operation => setTarget({ operation })} />
        </div>
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        <span className={CAP}>{t('alertsP.t.filters', lang)}</span>
        <ExploreFilterChips value={filters} service={tg.service} suggestedValues={SUGGEST} recentKey="explore-recent-filters"
          onChange={(traceFilters: FilterExpr[]) => setTarget({ traceFilters })} />
        {filterErr && <span role="alert" className="field-error">{filterErr}</span>}
        <span className="text-xs text-(--text3)">
          {t('alertsP.t.counted', lang)}{filters.some(f => isAnySpanKey(f.k)) && ` ${t('alertsP.t.countedAttrs', lang)}`}
        </span>
      </div>
      <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
        <SelectField label={t('alertsP.t.measure', lang)} value={draft.metric}
          error={issues.includes('metric') ? t('alertsP.t.err.sampling', lang) : undefined}
          onChange={e => setDraft(d => withTraceMetric(d, e.target.value as TraceMetric))}>
          {TRACE_METRICS.map(m => (
            <option key={m} value={m} disabled={weightReady === false && m !== draft.metric && needsWeight(m, errorsOnlyApplies(m) && tg.onlyErrors)}>
              {t(`alertsP.t.m.${m}`, lang)}
            </option>
          ))}
        </SelectField>
        <SelectField label={t('alertsP.f.comparator', lang)} value={draft.comparator} onChange={e => set({ comparator: e.target.value })}>
          {COMPARATORS.map(c => <option key={c} value={c}>{t(`alertsP.m.cmp.${CMP_KEY[c]}`, lang)}</option>)}
        </SelectField>
        <Field label={unit ? tf('alertsP.f.thresholdUnit', lang, { unit }) : t('alertsP.f.threshold', lang)}
          type="number" min={0} step="any" value={draft.threshold ?? ''} error={err('threshold', 'alertsP.t.err.threshold')}
          onChange={e => set({ threshold: e.target.value === '' ? undefined : Number(e.target.value) })} />
      </div>
      {(errorsOnlyApplies(draft.metric) || minDurationApplies(draft.metric)) && (
        <div className="flex flex-wrap items-end gap-x-6 gap-y-3">
          {minDurationApplies(draft.metric) && (
            <Field small label={t('alertsP.t.minDur', lang)} type="number" min={0} step={100} placeholder={t('alertsP.t.minDurPh', lang)}
              value={tg.minDurationMs || ''} error={err('minDuration', 'alertsP.t.err.minDur')}
              onChange={e => setTarget({ minDurationMs: Number(e.target.value) || undefined })} />
          )}
          {errorsOnlyApplies(draft.metric) && (
            <CheckboxField className="pb-2" label={t('alertsP.t.onlyErrors', lang)} checked={!!tg.onlyErrors}
              onCheckedChange={v => setTarget({ onlyErrors: v || undefined })} />
          )}
        </div>
      )}
      <div className="grid gap-3 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
        <Field label={t('alertsP.m.name', lang)} value={draft.name ?? ''} placeholder={traceRuleAutoName(draft, lang)}
          onChange={e => set({ name: e.target.value })} />
        <SelectField label={t('alertsP.col.severity', lang)} value={draft.severity} onChange={e => set({ severity: e.target.value })}>
          {SEVERITIES.map(s => <option key={s} value={s}>{s}</option>)}
        </SelectField>
      </div>

      <CollapsedSection title={t('alertsP.m.details', lang)} summary={details} open={open} onOpenChange={setOpen}>
        <div className="flex flex-col gap-3">
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <SelectField label={t('alertsP.col.window', lang)} value={draft.windowSec} onChange={e => set({ windowSec: Number(e.target.value) })}>
              {TRACE_WINDOWS.map(v => <option key={v} value={v}>{durationSec(v, lang)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.m.for', lang)} value={draft.forSec ?? 0} onChange={e => set({ forSec: Number(e.target.value) })}>
              {forOptions(draft.forSec).map(v => <option key={v} value={v}>{secs(v)}</option>)}
            </SelectField>
            <SelectField label={t('alertsP.m.cooldown', lang)} value={draft.cooldownSec ?? 0} onChange={e => set({ cooldownSec: Number(e.target.value) })}>
              {cooldownOptions(draft.cooldownSec).map(v => <option key={v} value={v}>{secs(v)}</option>)}
            </SelectField>
            {!isCount && (
              <Field label={t('alertsP.t.minSamples', lang)} type="number" min={0} step={10} value={draft.minSamples ?? 0}
                onChange={e => set({ minSamples: Math.max(0, Math.round(Number(e.target.value) || 0)) })} />
            )}
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-1">
              <span className={CAP}>{t('alertsP.t.env', lang)}</span>
              <EnvValuePicker value={tg.env ?? ''} label={t('alertsP.t.env', lang)} placeholder={t('alertsP.t.allEnvs', lang)}
                onChange={v => setTarget({ env: v || undefined })} />
            </div>
            <div className="flex min-w-0 flex-col gap-1">
              <span className={CAP}>{t('alertsP.t.cluster', lang)}</span>
              <ClusterValuePicker value={tg.cluster ?? ''} label={t('alertsP.t.cluster', lang)} placeholder={t('alertsP.t.allClusters', lang)}
                onChange={v => setTarget({ cluster: v || undefined })} />
            </div>
          </div>
          {children}
        </div>
      </CollapsedSection>
      <TraceRulePreview draft={draft} weightReady={weightReady} />
    </div>
  );
}
