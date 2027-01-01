import { useRef } from 'react';
import { Plus, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Textarea } from '@/components/shadcn/textarea';
import { CheckboxField } from '@/components/coremetry/Field';
import { FilterPopover } from '@/components/coremetry/metrics';
import { MetricNamePicker } from '@/components/MetricNamePicker';
import { OperationPicker } from '@/components/OperationPicker';
import { ServicePicker } from '@/components/ServicePicker';
import { t, tf, useLang } from '@/lib/i18n';
import type { MxFilter } from '@/lib/metricsExplorer/model';
import type { FilterExpr, MetricInfo, MetricRuleAgg, RuleMetricFilter, RuleTarget } from '@/lib/types';
import { StatementPicker } from '@/pages/alerts/StatementPicker';
import { ExploreFilterChips } from '@/pages/explore/ExploreFilterChips';
import { exprPlainText } from '@/pages/traces/chipText';
import { MAX_METRIC_FILTERS, METRIC_RULE_AGGS, METRIC_RULE_OPS, defaultAggFor } from './metricRule';
import { EndpointPicker, KafkaLabelPicker } from './RemotePickers';
import { InlineSelect, RuleError, RuleHint, RuleLine, RuleRow } from './RuleInline';
import { ALERT_WHATS, logQueryOf, measureLabel, measuresOf, ruleServiceOf, toWhat, whatOf, whenOf, withLogQuery, withMeasure, withRoute, withService, withStatement, type AlertWhat, type Draft, type RuleIssue } from './ruleForm';
import { capital } from './ruleText';
import { MAX_TRACE_FILTERS, errorsOnlyApplies, filterFits, isAnySpanKey, needsWeight, withTraceMetric, type TraceMetric } from './traceRule';

const SUGGEST: Readonly<Record<string, readonly string[]>> = {};
const toMx = (f: RuleMetricFilter): MxFilter => ({ k: f.key, op: f.op, v: f.value });
const fromMx = (f: MxFilter): RuleMetricFilter => ({ key: f.k, op: f.op === '!=' ? '!=' : '=', value: f.v });

export interface RulePartProps {
  draft: Draft;
  setDraft: (fn: (d: Draft) => Draft) => void;
  /** Kaydetme denendiyse o alanın eksiği. */
  err: (issue: RuleIssue, key: string) => string | undefined;
}

// RuleSubject — "Ne izlensin": tür, sonra o türün kendi seçicileri, sonra ölçü.
export function RuleSubject({ draft, setDraft, err, weightReady, onMetricUnit }: RulePartProps & {
  weightReady: boolean | undefined;
  onMetricUnit: (unit: string) => void;
}) {
  const lang = useLang();
  const what = whatOf(draft);
  const when = whenOf(draft);
  const tg = draft.target;
  const service = ruleServiceOf(draft);
  const kind: AlertWhat = what === 'endpoint' ? 'service' : what;
  const setTarget = (p: Partial<RuleTarget>) => setDraft(d => ({ ...d, target: { ...(d.target as RuleTarget), ...p } }));
  const unfit = (tg?.traceFilters ?? []).filter(f => !filterFits(f));
  const filterErr = what !== 'trace' ? '' : (tg?.traceFilters?.length ?? 0) > MAX_TRACE_FILTERS ? tf('alertsP.t.err.filterMax', lang, { n: MAX_TRACE_FILTERS })
    : unfit.length ? tf('alertsP.t.err.filter', lang, { f: unfit.map(f => exprPlainText(f, lang)).join(', ') }) : '';

  const servicePick = (placeholder: string, value = service, onChange = (v: string) => setDraft(d => withService(d, v))) => (
    <div className="w-56"><ServicePicker value={value} placeholder={placeholder} width="100%" onChange={onChange} /></div>
  );
  // Ölçü listede yoksa (yerleşik kural) kendi adıyla durur: kayıt sessizce değişmez.
  const measures = measuresOf(what);
  const measurePick = when !== 'no_data' && measures.length > 0 && (
    <InlineSelect label={t('alertsP.t.measure', lang)} value={draft.metric}
      onChange={e => { const m = e.target.value; setDraft(d => (what === 'trace' ? withTraceMetric(d, m as TraceMetric) : withMeasure(d, m))); }}>
      {(measures.includes(draft.metric ?? '') ? measures : [...measures, draft.metric ?? '']).map(m => (
        <option key={m} value={m} disabled={what === 'trace' && weightReady === false && m !== draft.metric && needsWeight(m, errorsOnlyApplies(m) && tg?.onlyErrors)}>
          {capital(measureLabel(m, lang), lang)}
        </option>
      ))}
    </InlineSelect>
  );

  return (
    <RuleRow name="what" label={t('alertsP.x.q.what', lang)}>
      <RuleLine>
        <InlineSelect label={t('alertsP.x.kind', lang)} value={kind} disabled={what === 'watcher' || draft.builtIn}
          onChange={e => { const w = e.target.value as AlertWhat; onMetricUnit(''); setDraft(d => toWhat(d, w)); }}>
          {(what === 'watcher' ? ['watcher' as const] : ALERT_WHATS).map(w => <option key={w} value={w}>{t(`alertsP.x.what.${w}`, lang)}</option>)}
        </InlineSelect>
        {kind === 'service' && (
          <>
            {servicePick(t(when === 'fixed' && what === 'service' ? 'alertsP.x.anyService' : 'alertsP.f.servicePh', lang))}
            {!!service && !draft.builtIn && (
              <div className="w-64">
                <EndpointPicker service={service} value={tg?.route ?? ''} label={t('alertsP.what.endpoint', lang)}
                  placeholder={t('alertsP.x.anyEndpoint', lang)} onChange={route => setDraft(d => withRoute(d, route))} />
              </div>
            )}
          </>
        )}
        {what === 'trace' && (
          <>
            {servicePick(t('alertsP.f.servicePh', lang))}
            <div className="w-64">
              <OperationPicker service={service} value={tg?.operation ?? ''} placeholder={t('alertsP.t.operationPh', lang)} width="100%"
                onChange={operation => setTarget({ operation })} />
            </div>
          </>
        )}
        {what === 'kafka' && (
          <>
            {servicePick(t('alertsP.f.servicePh', lang))}
            <div className="w-48">
              <KafkaLabelPicker labelKey="topic" producer={draft.metric === 'kafka_producer_error_rate'} value={tg?.topic ?? ''}
                label="topic" placeholder={t('alertsP.x.anyTopic', lang)} // i18n-exempt: Kafka terimi
                onChange={v => setTarget({ topic: v || undefined })} />
            </div>
          </>
        )}
        {what === 'sql' && !tg?.stmtHash && servicePick(t('alertsP.f.serviceNarrow', lang), draft.service ?? '', v => setDraft(d => ({ ...d, service: v })))}
        {what === 'metric' && <MetricSubject draft={draft} setDraft={setDraft} setTarget={setTarget} onUnit={onMetricUnit} />}
        {measurePick}
      </RuleLine>
      {what === 'sql' && (
        <StatementPicker value={tg?.stmtHash ? tg : undefined} service={draft.service ?? ''} onChange={s => setDraft(d => withStatement(d, s))} />
      )}
      {what === 'log' && (
        <Textarea rows={2} aria-label={t('alertsP.x.logQuery', lang)} placeholder={t('alertsP.x.logQueryPh', lang)}
          className="min-h-0 bg-field font-mono text-xs md:text-xs dark:bg-field" value={logQueryOf(draft)}
          onChange={e => { const q = e.target.value; setDraft(d => withLogQuery(d, q)); }} />
      )}
      {what === 'watcher' && <RuleHint>{t('alertsP.x.watcherHint', lang)}</RuleHint>}
      {what === 'metric' && <MetricFilters draft={draft} setTarget={setTarget} />}
      {what === 'trace' && (
        <>
          <ExploreFilterChips value={tg?.traceFilters ?? []} service={tg?.service} suggestedValues={SUGGEST} recentKey="explore-recent-filters"
            onChange={(traceFilters: FilterExpr[]) => setTarget({ traceFilters })} />
          {errorsOnlyApplies(draft.metric) && (
            <CheckboxField label={t('alertsP.t.onlyErrors', lang)} checked={!!tg?.onlyErrors}
              onCheckedChange={v => setTarget({ onlyErrors: v || undefined })} />
          )}
          <RuleHint>
            {t('alertsP.t.counted', lang)}{tg?.traceFilters?.some(f => isAnySpanKey(f.k)) && ` ${t('alertsP.t.countedAttrs', lang)}`}
          </RuleHint>
        </>
      )}
      <RuleError>{filterErr}</RuleError>
      <RuleError>{err('service', 'alertsP.t.err.service')}</RuleError>
      <RuleError>{err('statement', 'alertsP.err.statement')}</RuleError>
      <RuleError>{err('logQuery', 'alertsP.x.err.logQuery')}</RuleError>
      <RuleError>{err('metric', 'alertsP.m.err.metric')}</RuleError>
      <RuleError>{err('bucket', 'alertsP.m.err.bucket')}</RuleError>
      <RuleError>{weightReady === false && what === 'trace' && needsWeight(draft.metric, tg?.onlyErrors) ? t('alertsP.t.err.sampling', lang) : undefined}</RuleError>
    </RuleRow>
  );
}

function MetricSubject({ draft, setDraft, setTarget, onUnit }: Omit<RulePartProps, 'err'> & {
  setTarget: (p: Partial<RuleTarget>) => void;
  onUnit: (unit: string) => void;
}) {
  const lang = useLang();
  // Toplama elle seçildiyse (ya da kayıtlı kuraldan geldiyse) metrik seçimi onu değiştirmez.
  const aggChosen = useRef(!!draft.target?.metricName);
  const label = t('alertsP.f.metric', lang);
  const picked = (m: MetricInfo) => {
    onUnit(m.unit);
    if (!aggChosen.current) setDraft(d => ({ ...d, target: { ...(d.target as RuleTarget), aggregation: defaultAggFor(m) } }));
  };
  return (
    <>
      <div className="min-w-64 flex-1">
        <MetricNamePicker service="" src="vm" value={draft.target?.metricName ?? ''} width="100%" ariaLabel={label} placeholder={t('alertsP.m.metricPh', lang)}
          onChange={v => { onUnit(''); setTarget({ metricName: v }); }} onPick={picked} />
      </div>
      <InlineSelect label={t('alertsP.m.agg', lang)} value={draft.target?.aggregation}
        onChange={e => { aggChosen.current = true; setTarget({ aggregation: e.target.value as MetricRuleAgg }); }}>
        {METRIC_RULE_AGGS.map(a => <option key={a} value={a}>{t(`alertsP.m.agg.${a}`, lang)}</option>)}
      </InlineSelect>
    </>
  );
}

function MetricFilters({ draft, setTarget }: { draft: Draft; setTarget: (p: Partial<RuleTarget>) => void }) {
  const lang = useLang();
  const metric = draft.target?.metricName ?? '';
  const filters = draft.target?.metricFilters ?? [];
  const save = (f: MxFilter, at?: number) => {
    if (!f.v.trim()) return; // sunucu boş değer kabul etmez
    setTarget({ metricFilters: at === undefined ? [...filters, fromMx(f)] : filters.map((x, i) => (i === at ? fromMx(f) : x)) });
  };
  return (
    <div role="group" aria-label={t('alertsP.m.filters', lang)} className="flex flex-wrap items-center gap-1.5">
      {filters.map((f, i) => (
        <span key={`${f.key}${f.op}${f.value}${i}`} className="inline-flex items-center">
          <FilterPopover metric={metric} src="vm" ops={METRIC_RULE_OPS} value={toMx(f)}
            triggerLabel={tf('mx.x.editFilter', lang, { f: `${f.key} ${f.op} ${f.value}` })}
            triggerClassName="h-6 rounded-r-none border border-r-0 bg-muted px-1.5 font-mono"
            trigger={<span className="max-w-[18rem] truncate">{f.key} {f.op} {f.value}</span>}
            onSave={nf => save(nf, i)} />
          <Button type="button" variant="ghost" size="icon-xs" className="h-6 rounded-l-none border border-l-0 bg-muted"
            aria-label={tf('mx.x.removeFilter', lang, { k: f.key })}
            onClick={() => setTarget({ metricFilters: filters.filter((_, j) => j !== i) })}>
            <X aria-hidden="true" />
          </Button>
        </span>
      ))}
      {filters.length < MAX_METRIC_FILTERS && (
        <FilterPopover metric={metric} src="vm" ops={METRIC_RULE_OPS}
          triggerLabel={t('alertsP.m.addFilter', lang)} trigger={<><Plus aria-hidden="true" />{t('alertsP.m.addFilter', lang)}</>}
          onSave={f => save(f)} />
      )}
    </div>
  );
}
