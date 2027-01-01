import { localize } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import { COMPARATORS } from '@/pages/alerts/constants';
import { LimitSuggest } from './LimitSuggest';
import { InlineNumber, InlineSelect, RuleError, RuleLine, RuleRow } from './RuleInline';
import type { RulePartProps } from './RuleSubject';
import { CMP_KEY, forOptions, withValue } from './metricRule';
import { minSamplesApplies, unitOf, whatOf, whenOf, withDirection } from './ruleForm';
import { belowPercent, spanWords } from './ruleText';

const FACTORS = [1.5, 2, 3, 5, 10];
const SILENCES = [300, 600, 900, 1800, 3600, 7200, 21600, 43200, 86400];

// RuleLimit — "Sınır": sayı ve ne kadar sürerse. Normale göre kuralda kat, sınırın
// inebileceği en düşük değer ve en az istek de burada durur; veri kesildi kuralında
// yalnız süre sorulur.
export function RuleLimit({ draft, setDraft, err, metricUnit }: RulePartProps & { metricUnit: string }) {
  const lang = useLang();
  const what = whatOf(draft);
  const when = whenOf(draft);
  const set = (p: Partial<typeof draft>) => setDraft(d => ({ ...d, ...p }));
  const u = unitOf(draft.metric);
  const unit = what === 'metric' ? metricUnit : u === '/s' ? t('alertsP.x.perSecUnit', lang) : u;

  if (when === 'no_data') {
    return (
      <RuleRow name="limit" label={t('alertsP.x.q.limit', lang)}>
        <RuleLine>
          <InlineSelect label={t('alertsP.x.silence', lang)} value={draft.windowSec} onChange={e => set({ windowSec: Number(e.target.value) })}>
            {withValue(SILENCES, draft.windowSec).map(v => <option key={v} value={v}>{spanWords(v, lang)}</option>)}
          </InlineSelect>
          <span>{t(`alertsP.x.silent.${what}`, lang)}</span>
        </RuleLine>
      </RuleRow>
    );
  }

  const below = draft.comparator === '<' || draft.comparator === '<=';
  const factor = draft.target?.factor ?? 0;
  const forPick = (
    <>
      <span>{t('alertsP.x.and', lang)}</span>
      <InlineSelect label={t('alertsP.m.for', lang)} value={draft.forSec ?? 0} onChange={e => set({ forSec: Number(e.target.value) })}>
        {forOptions(draft.forSec ?? 0).map(v => <option key={v} value={v}>{v === 0 ? t('alertsP.x.atOnce', lang) : spanWords(v, lang)}</option>)}
      </InlineSelect>
      {!!draft.forSec && <span>{t('alertsP.x.lasts', lang)}</span>}
    </>
  );

  if (when === 'normal') {
    return (
      <RuleRow name="limit" label={t('alertsP.x.q.limit', lang)}>
        <RuleLine>
          <InlineSelect label={t('alertsP.x.direction', lang)} value={below ? '<' : '>'}
            onChange={e => { const c = e.target.value; setDraft(d => withDirection(d, c)); }}>
            <option value=">">{t('alertsP.x.dir.above', lang)}</option>
            <option value="<">{t('alertsP.x.dir.below', lang)}</option>
          </InlineSelect>
          <InlineSelect label={t('alertsP.x.factor', lang)} value={factor}
            onChange={e => { const f = Number(e.target.value); setDraft(d => ({ ...d, target: { ...d.target!, factor: f } })); }}>
            {withValue(FACTORS, factor || undefined).map(f => (
              <option key={f} value={f}>
                {below ? tf('alertsP.x.factor.below', lang, { p: belowPercent(f) }) : tf('alertsP.x.factor.above', lang, { f: localize(String(f), lang) })}
              </option>
            ))}
          </InlineSelect>
          {forPick}
        </RuleLine>
        <RuleLine>
          <span>{t(below ? 'alertsP.x.floor.below' : 'alertsP.x.floor.above', lang)}</span>
          <InlineNumber label={t('alertsP.x.floor', lang)} value={draft.threshold} unit={unit} unitFirst={unit === '%' && lang === 'tr'} min={0} className="w-20" onValue={threshold => set({ threshold })} />
          {minSamplesApplies(what, draft.metric) && (
            <>
              <span>{t('alertsP.x.minReq.before', lang)}</span>
              <InlineNumber label={t('alertsP.t.minSamples', lang)} value={draft.minSamples ?? 0} min={0} step={10} className="w-20"
                unit={t('alertsP.x.minReq.after', lang)} onValue={v => set({ minSamples: Math.max(0, Math.round(v ?? 0)) })} />
            </>
          )}
        </RuleLine>
        <RuleError>{err('factor', 'alertsP.x.err.factor')}</RuleError>
        <RuleError>{err('threshold', 'alertsP.x.err.floor')}</RuleError>
      </RuleRow>
    );
  }

  // Sayı Türkçede karşılaştırmadan önce okunur: "%5 üstünde" · "above 5%".
  const compare = (
    <InlineSelect label={t('alertsP.f.comparator', lang)} value={draft.comparator} onChange={e => set({ comparator: e.target.value })}>
      {COMPARATORS.map(c => <option key={c} value={c}>{t(`alertsP.m.cmp.${CMP_KEY[c]}`, lang)}</option>)}
    </InlineSelect>
  );
  const number = (
    <InlineNumber label={t('alertsP.f.threshold', lang)} value={draft.threshold} unit={unit} unitFirst={unit === '%' && lang === 'tr'} onValue={threshold => set({ threshold })} />
  );
  return (
    <RuleRow name="limit" label={t('alertsP.x.q.limit', lang)}>
      <RuleLine>
        {lang === 'tr' ? <>{number}{compare}</> : <>{compare}{number}</>}
        {forPick}
        {what === 'service' && (
          <LimitSuggest draft={draft} onPick={(threshold, severity) => set({ threshold, ...(severity && { severity }) })} />
        )}
      </RuleLine>
      <RuleError>{err('threshold', what === 'trace' ? 'alertsP.t.err.threshold' : 'alertsP.m.err.threshold')}</RuleError>
    </RuleRow>
  );
}
