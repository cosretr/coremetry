import { isUnread } from '@/lib/unreadParts';
import { useMemo, useState } from 'react';
import { Combobox } from '@/components/Combobox';
import { Button } from '@/components/shadcn/button';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { Pill } from '@/components/coremetry/metrics';
import { t, tf, useLang } from '@/lib/i18n';
import { useServicesMetadata } from '@/lib/queries/services';
import { teamOptionsCI } from '@/lib/teamOptions';
import { SEVERITIES } from '@/pages/alerts/constants';
import { NOTIFY_MAX_TEAMS, addNotifyTeam, notifyTeamOptions, removeNotifyTeam } from '@/pages/alerts/notifyTeams';
import { InlineSelect, RuleHint, RuleLine, RuleRow } from './RuleInline';
import { priorityKey, recipientMode, type Draft, type RecipientMode } from './ruleForm';
import { hasOwnerTeam } from './ruleText';

// RuleRecipients — "Kime gitsin": ekipler ve öncelik. Ekip adresleri Settings →
// Team routing'dedir; katalogda olmayan ekip elle yazılır.
export function RuleRecipients({ draft, setDraft }: { draft: Draft; setDraft: (fn: (d: Draft) => Draft) => void }) {
  const lang = useLang();
  const notify = draft.notify;
  const teams = notify?.teams ?? [];
  // Ekip seçilmeden "yalnız şu ekipler" yazılamaz: kip ilk ekibe kadar burada bekler.
  const [pending, setPending] = useState<RecipientMode>('owner');
  const mode = teams.length ? recipientMode(notify) : pending;
  const [text, setText] = useState('');
  const catalogQ = useServicesMetadata();
  const catalog = useMemo(() => {
    const metas = Object.values(catalogQ.data ?? {});
    return teamOptionsCI([...metas.map(m => m.ownerTeam), ...metas.map(m => m.sreTeam)]);
  }, [catalogQ.data]);

  const setMode = (m: RecipientMode) => {
    setPending(m);
    if (teams.length) setDraft(d => ({ ...d, notify: m === 'owner' ? undefined : { teams, mode: m } }));
  };
  const add = () => {
    if (!text.trim() || mode === 'owner') return;
    setDraft(d => ({ ...d, notify: addNotifyTeam(d.notify ?? { teams: [], mode }, text) }));
    setText('');
  };
  const severity = draft.severity ?? 'warning';
  const order = [...SEVERITIES].reverse();
  const base = hasOwnerTeam(draft) ? 'owner' : 'default';
  return (
    <RuleRow name="who" label={t('alertsP.x.q.who', lang)}>
      <RuleLine>
        <InlineSelect label={t('alertsP.x.q.who', lang)} value={mode} onChange={e => setMode(e.target.value as RecipientMode)}>
          <option value="owner">{t(`alertsP.x.to.${base}`, lang)}</option>
          <option value="add">{t(`alertsP.x.to.${base}Add`, lang)}</option>
          <option value="only">{t('alertsP.x.to.only', lang)}</option>
        </InlineSelect>
        <InlineSelect label={t('alertsP.x.priority', lang)} value={severity}
          onChange={e => { const v = e.target.value; setDraft(d => ({ ...d, severity: v })); }}>
          {(order.includes(severity) ? order : [...order, severity]).map(s => (
            <option key={s} value={s}>{order.includes(s) ? t(priorityKey(s), lang) : s}</option>
          ))}
        </InlineSelect>
        <HelpTip text={t('alertsP.x.priorityHelp', lang)} />
      </RuleLine>
      {mode !== 'owner' && (
        <RuleLine>
          {teams.map(tm => (
            <Pill key={tm} removeLabel={tf('ui.g.removeTeam', lang, { a: tm })} onRemove={() => { setPending(mode); setDraft(d => ({ ...d, notify: removeNotifyTeam(d.notify, tm) })); }}>
              {tm}
            </Pill>
          ))}
          {teams.length < NOTIFY_MAX_TEAMS && (
            <>
              <div className="w-56">
                <Combobox value={text} onChange={setText} options={notifyTeamOptions(catalog, teams)} status={isUnread(catalogQ) ? 'error' : undefined} width="100%"
                  placeholder={t('ui.g.addATeam', lang)} onEnter={add} ariaLabel={t('ui.g.notificationTeam', lang)} />
              </div>
              <Button type="button" variant="outline" size="sm" onClick={add} disabled={!text.trim()}>{t('exploreP.dims.add', lang)}</Button>
            </>
          )}
        </RuleLine>
      )}
      {mode !== 'owner' && teams.length === 0 && <RuleHint>{t('alertsP.x.to.pick', lang)}</RuleHint>}
    </RuleRow>
  );
}
