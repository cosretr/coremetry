import { useState, type ReactNode } from 'react';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { t, useLang, useT } from '@/lib/i18n';
import { RuleLimit } from './RuleLimit';
import { RuleHint, RuleRow } from './RuleInline';
import { RuleMore } from './RuleMore';
import { RuleRecipients } from './RuleRecipients';
import { RuleSubject, type RulePartProps } from './RuleSubject';
import { RuleWeekPreview } from './RuleWeekPreview';
import { RULE_WHENS, ruleIssues, whenBlocked, whenOf, withWhen, type Draft, type RuleIssue } from './ruleForm';
import { ruleSentence } from './ruleText';

/** Ayrıntısı "Diğer ayarlar"da duran eksikler: kaydetme denenince bölüm açılır. */
const MORE_ISSUES = new Set<RuleIssue>(['minDuration']);

// AlertRuleForm — alarm formu: dört soru (ne izlensin, ne olursa, sınır, kime gitsin),
// kuralın tek cümlesi, son 7 gün ve kapalı "Diğer ayarlar". Bütün hedefler aynı
// dört soruyla kurulur. Taslak dışında durum yoktur; kararlar ruleForm.ts'te.
export function AlertRuleForm({ draft, setDraft, showIssues, weightReady, children }: {
  draft: Draft;
  setDraft: (fn: (d: Draft) => Draft) => void;
  showIssues: boolean;
  weightReady: boolean | undefined;
  /** Formun altı: düzenleme notu, hata ve düğmeler. */
  children: ReactNode;
}) {
  const lang = useLang();
  const [metricUnit, setMetricUnit] = useState('');
  const issues = ruleIssues(draft, weightReady);
  const err: RulePartProps['err'] = (issue, key) => (showIssues && issues.includes(issue) ? t(key, lang) : undefined);
  const part = { draft, setDraft, err };
  const when = whenOf(draft);
  const blocked = RULE_WHENS.map(w => (w === when ? '' : whenBlocked(draft, w, weightReady)));
  const below = draft.comparator === '<' && when === 'normal';
  return (
    <div className="flex flex-col gap-4" data-rule-form>
      <div className="flex flex-col gap-3">
        <RuleSubject {...part} weightReady={weightReady} onMetricUnit={setMetricUnit} />
        <RuleRow name="when" label={t('alertsP.x.q.when', lang)}>
          <SegmentedControl aria-label={t('alertsP.x.q.when', lang)} size="sm" value={when} className="max-w-full flex-wrap"
            onChange={w => setDraft(d => withWhen(d, w))}
            options={RULE_WHENS.map((w, i) => ({
              value: w, label: t(`alertsP.x.when.${w}${w === 'normal' && below ? '.below' : ''}`, lang), disabled: !!blocked[i],
              title: blocked[i] ? t(`alertsP.x.blocked.${blocked[i]}`, lang) : undefined,
            }))} />
          {[...new Set(blocked.filter(Boolean))].map(b => <RuleHint key={b}>{t(`alertsP.x.blocked.${b}`, lang)}</RuleHint>)}
        </RuleRow>
        <RuleLimit {...part} metricUnit={metricUnit} />
        <RuleRecipients draft={draft} setDraft={setDraft} />
      </div>
      <div className="rounded-lg bg-muted px-4 py-3 text-base font-semibold" data-rule-sentence>{ruleSentence(draft, lang)}</div>
      <RuleWeekPreview draft={draft} setDraft={setDraft} weightReady={weightReady} metricUnit={metricUnit} />
      <RuleMore {...part} openForIssue={showIssues && issues.some(i => MORE_ISSUES.has(i))} />
      <div>{children}</div>
    </div>
  );
}

/** "Alarm kur" ile gelen aramada kurala taşınamayan süzgeçler: sessizce düşmez, yazılır. */
export function SkippedFilters({ items }: { items: string[] }) {
  const tn = useT();
  if (items.length === 0) return null;
  return <div role="status" data-seed-skipped className="mb-3 text-sm"><b>{tn('alertsP.t.skipped')}</b> {items.join(' · ')}</div>;
}
