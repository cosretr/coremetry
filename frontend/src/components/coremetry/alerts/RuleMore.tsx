import { useState } from 'react';
import { Plus } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { Field, SelectField } from '@/components/coremetry/Field';
import { LabelNamePick, Pill } from '@/components/coremetry/metrics';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { ServicePicker } from '@/components/ServicePicker';
import { t, tf, useLang } from '@/lib/i18n';
import { appLinkKind } from '@/lib/safeAppPath';
import type { RuleTarget } from '@/lib/types';
import { RunbookUrlHint } from '@/pages/alerts/RuleSaveError';
import { MAX_METRIC_GROUPS, cooldownOptions, windowOptions, withValue } from './metricRule';
import { ClusterValuePicker, EnvValuePicker, KafkaLabelPicker } from './RemotePickers';
import type { RulePartProps } from './RuleSubject';
import { autoName, minSamplesApplies, moreFilled, whatOf, whenOf } from './ruleForm';
import { spanWords } from './ruleText';
import { TRACE_WINDOWS, minDurationApplies } from './traceRule';

const CAP = 'text-[length:var(--fs-sm)] leading-tight text-(--text2)';

// RuleMore — az kullanılan alanlar, kapalı. Dolu olanların adı kapalıyken de yazar.
export function RuleMore({ draft, setDraft, err, openForIssue }: RulePartProps & { openForIssue: boolean }) {
  const lang = useLang();
  // Sunucunun kabul etmeyeceği runbook adresi kapalı bölümde gizli kalmasın.
  const [open, setOpen] = useState(() => !!draft.runbookUrl?.trim() && !appLinkKind(draft.runbookUrl.trim()));
  const what = whatOf(draft);
  const when = whenOf(draft);
  const tg = draft.target;
  const set = (p: Partial<typeof draft>) => setDraft(d => ({ ...d, ...p }));
  const setTarget = (p: Partial<RuleTarget>) => setDraft(d => ({ ...d, target: { ...(d.target as RuleTarget), ...p } }));
  const filled = moreFilled(draft);
  const windows = what === 'trace' ? withValue(TRACE_WINDOWS, draft.windowSec)
    : windowOptions(draft.windowSec).filter(v => when !== 'normal' || v >= 300);
  return (
    <CollapsedSection title={t('alertsP.x.more', lang)} open={open || openForIssue} onOpenChange={setOpen}
      summary={filled.length ? tf('alertsP.x.more.filled', lang, { l: filled.map(f => t(`alertsP.x.f.${f}`, lang)).join(', ') }) : undefined}>
      <div className="flex flex-col gap-3" data-rule-more>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('alertsP.m.name', lang)} value={draft.name ?? ''} placeholder={autoName(draft, lang)} onChange={e => set({ name: e.target.value })} />
          <div>
            <Field label={t('alertsP.f.runbook', lang)} value={draft.runbookUrl ?? ''} placeholder="https://wiki.internal/runbook/high-error-rate" // i18n-exempt: örnek URL
              onChange={e => set({ runbookUrl: e.target.value })} />
            <RunbookUrlHint url={draft.runbookUrl} />
          </div>
        </div>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {when !== 'no_data' && (
            <SelectField label={t('alertsP.x.window', lang)} value={draft.windowSec} onChange={e => set({ windowSec: Number(e.target.value) })}>
              {windows.map(v => <option key={v} value={v}>{spanWords(v, lang)}</option>)}
            </SelectField>
          )}
          <SelectField label={t('alertsP.m.cooldown', lang)} value={draft.cooldownSec ?? 0} onChange={e => set({ cooldownSec: Number(e.target.value) })}>
            {cooldownOptions(draft.cooldownSec).map(v => <option key={v} value={v}>{v === 0 ? t('alertsP.m.none', lang) : spanWords(v, lang)}</option>)}
          </SelectField>
          {when === 'fixed' && (minSamplesApplies(what, draft.metric) || !!draft.minSamples) && (
            <Field label={t(what === 'kafka' ? 'alertsP.x.minPoints' : 'alertsP.t.minSamples', lang)} type="number" min={0} step={10} value={draft.minSamples ?? 0}
              onChange={e => set({ minSamples: Math.max(0, Math.round(Number(e.target.value) || 0)) })} />
          )}
          {what === 'metric' && when === 'fixed' && (
            <SelectField label={t('alertsP.m.noData', lang)} value={tg?.noData || 'keep'}
              hint={!!tg?.groupBy?.length && tg.noData !== 'resolve' ? t('alertsP.m.noData.keepHint', lang) : undefined}
              onChange={e => setTarget({ noData: e.target.value === 'resolve' ? 'resolve' : 'keep' })}>
              <option value="keep">{t('alertsP.m.noData.keep', lang)}</option>
              <option value="resolve">{t('alertsP.m.noData.resolve', lang)}</option>
            </SelectField>
          )}
          {what === 'trace' && minDurationApplies(draft.metric) && (
            <Field label={t('alertsP.t.minDur', lang)} type="number" min={0} step={100} placeholder={t('alertsP.t.minDurPh', lang)}
              value={tg?.minDurationMs || ''} error={err('minDuration', 'alertsP.t.err.minDur')}
              onChange={e => setTarget({ minDurationMs: Number(e.target.value) || undefined })} />
          )}
        </div>
        {what === 'trace' && (
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-1">
              <span className={CAP}>{t('alertsP.t.env', lang)}</span>
              <EnvValuePicker value={tg?.env ?? ''} label={t('alertsP.t.env', lang)} placeholder={t('alertsP.t.allEnvs', lang)}
                onChange={v => setTarget({ env: v || undefined })} />
            </div>
            <div className="flex min-w-0 flex-col gap-1">
              <span className={CAP}>{t('alertsP.t.cluster', lang)}</span>
              <ClusterValuePicker value={tg?.cluster ?? ''} label={t('alertsP.t.cluster', lang)} placeholder={t('alertsP.t.allClusters', lang)}
                onChange={v => setTarget({ cluster: v || undefined })} />
            </div>
          </div>
        )}
        {(what === 'kafka' || (when === 'fixed' && (what === 'log' || what === 'watcher'))) && (
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-1">
              <span className={CAP}>{t(what === 'kafka' ? 'alertsP.x.clientId' : 'alertsP.x.logService', lang)}</span>
              {what === 'kafka'
                ? <KafkaLabelPicker labelKey="client_id" producer={draft.metric === 'kafka_producer_error_rate'} value={tg?.clientId ?? ''}
                    label={t('alertsP.x.clientId', lang)} placeholder={t('alertsP.x.anyClient', lang)} onChange={v => setTarget({ clientId: v || undefined })} />
                : <ServicePicker value={draft.service ?? ''} placeholder={t('alertsP.f.servicePh', lang)} width="100%" onChange={service => set({ service })} />}
            </div>
          </div>
        )}
        {what === 'metric' && when === 'fixed' && <GroupBy draft={draft} setTarget={setTarget} />}
      </div>
    </CollapsedSection>
  );
}

function GroupBy({ draft, setTarget }: { draft: RulePartProps['draft']; setTarget: (p: Partial<RuleTarget>) => void }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const groups = draft.target?.groupBy ?? [];
  return (
    <div role="group" aria-label={t('alertsP.m.groupBy', lang)} className="flex flex-col gap-1">
      <span className={CAP}>{t('alertsP.m.groupBy', lang)}</span>
      <div className="flex flex-wrap items-center gap-1.5">
        {groups.map(g => (
          <Pill key={g} onRemove={() => setTarget({ groupBy: groups.filter(x => x !== g) })} removeLabel={tf('mx.x.ungroup', lang, { b: g })}>
            <span className="truncate">{g}</span>
          </Pill>
        ))}
        {groups.length < MAX_METRIC_GROUPS && (
          <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
              <Button type="button" variant="ghost" size="xs"><Plus aria-hidden="true" />{t('alertsP.m.addGroup', lang)}</Button>
            </PopoverTrigger>
            <PopoverContent align="start" className="w-[22rem] max-w-[calc(100vw-2rem)] p-0">
              <LabelNamePick metric={draft.target?.metricName ?? ''} src="vm" exclude={groups} label={t('mx.x.searchGroup', lang)}
                onPick={g => { if (!groups.includes(g)) setTarget({ groupBy: [...groups, g] }); setOpen(false); }} />
            </PopoverContent>
          </Popover>
        )}
      </div>
    </div>
  );
}
