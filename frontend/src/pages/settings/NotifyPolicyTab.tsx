import { useState, type ReactNode } from 'react';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/shadcn/button';
import { Badge } from '@/components/shadcn/badge';
import { Field, SelectField } from '@/components/coremetry/Field';
import { StatusBadge } from '@/components/coremetry/StatusBadge';
import { ActionRow } from '@/components/coremetry/ActionRow';
import { useConfirm } from '@/components/coremetry/Confirm';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { api } from '@/lib/api';
import type { NotifyPolicy, NotifyReplayFamily, NotifyReplayReport, NotifyDigestItem } from '@/lib/types';
import { burnDefaultSummary, enforceReadiness, holdLabel, openHoldSummary, parseDigestTimes, questionUrlError, reductionPct } from '@/lib/notifyPolicyForm';
import { tsCompact } from '@/lib/utils';
import { FlashBox, SettingsSection, humanize, useSettingsLoad, SettingsLoadError } from './shared';
import { ProblemGraphMergeSection } from './ProblemGraphMergeSection';
import { SLODefaultSection } from './SLODefaultSection';
import { uiT } from '@/lib/i18n';

// ── Bildirim politikası (v0.10.1533, Problem standardı R5) ──────────────────
// Operatör kararları D2–D10 (docs/DECISIONS.md "Problem standardı + triage +
// bildirim politikası"). Bu ekran üç şey yapar:
//
//   1. Politikayı düzenler (kip, P3 özeti, sessiz saat, tekrar ve "problem
//      değil" pencereleri, etki tabanları, şablon) → PUT /api/admin/notify-policy.
//   2. Enforce'a geçişin kanıtını gösterir: 14 günlük replay (aile başına önce /
//      sonra, tutma kodları) ve recall (D8: "Gerçek problem" işaretleri + onaylı
//      vakalarda %100). Recall temiz değilse enforce seçimi açık bir onay ister.
//   3. Bekleyen P3 özet kuyruğunu gösterir (enforce + p3=digest).
//
// Replay ağır bir okuma (sunucu 5 dk önbellek): sekme açılınca DEĞİL, düğmeyle
// koşar (ES-maliyet disiplini: aç-üzerine-getir).

const MODE_HINT: Record<NotifyPolicy['mode'], string> = {
  get off() { return uiT('ui.m.npModeOff'); },
  get shadow() { return uiT('ui.m.npModeShadow'); },
  get enforce() { return uiT('ui.m.npModeEnforce'); },
};

const OPEN_HOLD_HINT: Record<NotifyPolicy['mode'], string> = {
  get off() { return uiT('ui.m.npHoldOff'); },
  get shadow() { return uiT('ui.m.npHoldShadow'); },
  get enforce() { return uiT('ui.m.npHoldEnforce'); },
};

const OPEN_HOLD_OPTIONS: Array<{ value: NotifyPolicy['mode']; label: string }> = [
  { value: 'off', get label() { return uiT('ui.m.offDoNotMeasure'); } },
  { value: 'shadow', get label() { return uiT('ui.m.shadowMeasureOnlyDefault'); } },
  { value: 'enforce', get label() { return uiT('ui.m.enforceHoldTheOpening'); } },
];

const FAMILY_TR: Record<string, string> = {
  get error() { return uiT('ui.m.errors'); }, get latency() { return uiT('ui.m.npFamLatency'); }, get traffic() { return uiT('ui.m.npFamTraffic'); }, get availability() { return uiT('ui.m.npFamAvail'); }, exception: 'Exception',
  get db() { return uiT('ui.m.npFamDb'); }, get external() { return uiT('ui.m.npFamExt'); }, runtime: 'Runtime', self: 'Coremetry', get incident() { return uiT('ui.m.npFamIncident'); },
  get cluster() { return uiT('ui.m.npFamCluster'); }, get rule() { return uiT('ui.m.npFamRule'); },
};

// Faz 2 dilim 1 R9 (shadcn): inline stil yok; `.np-*` sayfa sınıfları Tailwind
// utility'ye indi (globals.css'ten silindi); coremetry/Field + DataTable,
// shadcn Button/Badge, StatusBadge. Alanlar, kolonlar ve kaydetme gövdesi aynı.
const GRID = 'grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-x-4 gap-y-3';
const LIST = 'mt-1.5 mb-0 pl-[18px] text-[length:var(--fs-sm)]';
const ACTIONS = 'flex flex-wrap items-center gap-2.5';

const FAMILY_COLS: ColumnDef<NotifyReplayFamily>[] = [
  { id: 'family', label: 'Aile', sortValue: f => FAMILY_TR[f.family] ?? f.family, naturalDir: 'asc', flex: true, minWidth: 120, priority: 1 },
  { id: 'opened', label: 'Açılış', sortValue: f => f.opened, numeric: true, width: 90, minWidth: 80, priority: 1 },
  { id: 'sentBefore', label: 'Bugün giden', sortValue: f => f.sentBefore, numeric: true, width: 110, minWidth: 96, priority: 1 },
  { id: 'wouldSendAfter', label: 'Yeni barla', sortValue: f => f.wouldSendAfter, numeric: true, width: 110, minWidth: 96, priority: 1 },
  { id: 'reduction', label: 'Azalma', sortValue: f => reductionPct(f.sentBefore, f.wouldSendAfter) ?? -1, numeric: true, width: 90, minWidth: 80, priority: 2 },
  { id: 'holds', label: 'Tutma nedenleri', width: 300, minWidth: 200, priority: 2 },
  { id: 'noiseMarked', label: '“Problem değil”', sortValue: f => f.noiseMarked, numeric: true, width: 120, minWidth: 100, priority: 3 },
];

// Hücre içeriği (eski DataTableCell `value`ları aynen): boş azalma "—",
// tutma nedenleri tam listesi title'da.
function familyCell(f: NotifyReplayFamily, col: ColumnDef<NotifyReplayFamily>): ReactNode {
  switch (col.id) {
    case 'family': return FAMILY_TR[f.family] ?? f.family;
    case 'reduction': {
      const red = reductionPct(f.sentBefore, f.wouldSendAfter);
      return red == null ? <span className="cell-empty">—</span> : `%${red}`;
    }
    case 'holds': {
      const holds = Object.entries(f.holds ?? {}).sort((a, b) => b[1] - a[1]);
      if (holds.length === 0) return <span className="cell-empty">—</span>;
      return (
        <span title={holds.map(([k, n]) => `${k}: ${n}`).join('\n')}>
          {holds.map(([k, n]) => `${holdLabel(k)} ${n}`).join(' · ')}
        </span>
      );
    }
    default: return col.sortValue?.(f) ?? <span className="cell-empty">—</span>;
  }
}

const recallTitle = (r: NotifyReplayReport) =>
  r.recall.cases.map(c => `${c.headline} → ${holdLabel(c.hold)}`).join('\n') || undefined;

export function NotifyPolicyTab() {
  const confirm = useConfirm();
  const [pol, setPol] = useState<NotifyPolicy | null>(null);
  const [digestRaw, setDigestRaw] = useState('');
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ kind: 'ok' | 'err'; text: string } | null>(null);
  const [replay, setReplay] = useState<NotifyReplayReport | null>(null);
  const [replayBusy, setReplayBusy] = useState(false);
  const [replayErr, setReplayErr] = useState<string | null>(null);
  const [digest, setDigest] = useState<{ items: NotifyDigestItem[]; lastSlot: string } | null>(null);

  const { loaded, error: loadErr, retry } = useSettingsLoad(() => api.notifyPolicy(), p => {
    setPol(p);
    setDigestRaw((p.digestTimes ?? []).join(', '));
    api.notifyDigest().then(setDigest).catch(() => setDigest(null));
  });

  if (loadErr) return <SettingsLoadError error={loadErr} onRetry={retry} />;
  if (!loaded) return <Spinner />;
  if (!pol) return <Spinner />;

  const set = <K extends keyof NotifyPolicy>(k: K, v: NotifyPolicy[K]) => setPol({ ...pol, [k]: v });
  const setFloor = (k: keyof NotifyPolicy['impactFloors'], v: string) =>
    setPol({ ...pol, impactFloors: { ...pol.impactFloors, [k]: Number(v) } });
  const parsedDigest = parseDigestTimes(digestRaw);
  const ready = enforceReadiness(replay);
  const questionErr = questionUrlError(pol.questionChannelUrl ?? '');

  const save = async () => {
    if (parsedDigest.error) { setMsg({ kind: 'err', text: uiT('ui.m.digestHours', { a: parsedDigest.error }) }); return; }
    if (questionErr) { setMsg({ kind: 'err', text: uiT('ui.m.questionChannelLink', { a: questionErr }) }); return; }
    if (pol.mode === 'enforce') {
      const ok = await confirm({
        title: uiT('ui.m.switchToEnforceMode'),
        body: (
          <>
            {uiT('ui.m.theNewBarWillManageNotification')} <b>{uiT('ui.m.sending')}</b> {uiT('ui.m.p3GoesToTheDigestLow')} {ready.ok ? ready.text : <b>{ready.text}</b>}
          </>
        ),
        confirmLabel: uiT('ui.m.switchToEnforce'),
        danger: !ready.ok,
      });
      if (!ok) return;
    }
    setBusy(true); setMsg(null);
    try {
      const saved = await api.putNotifyPolicy({ ...pol, digestTimes: parsedDigest.times, questionChannelUrl: (pol.questionChannelUrl ?? '').trim() });
      setPol(saved);
      setDigestRaw(saved.digestTimes.join(', '));
      setMsg({ kind: 'ok', text: uiT('ui.m.savedModeReachesAllPodsWithin', { a: saved.mode }) });
    } catch (e) {
      setMsg({ kind: 'err', text: humanize(e) });
    } finally {
      setBusy(false);
    }
  };

  const runReplay = async () => {
    setReplayBusy(true); setReplayErr(null);
    try { setReplay(await api.notifyPolicyReplay(14)); } catch (e) { setReplayErr(humanize(e)); } finally { setReplayBusy(false); }
  };

  const num = (label: string, value: number, onChange: (v: string) => void, hint?: string) => (
    <Field label={label} hint={hint} type="number" min={0} value={Number.isFinite(value) ? value : 0}
      onChange={e => onChange(e.target.value)} />
  );

  return (
    <div className="flex flex-col gap-5">
      <SettingsSection title={uiT('ui.m.notificationPolicy')}
        description={uiT('ui.m.problemStandardD2D10NotificationPriority')}>
        <div className={GRID}>
          <SelectField label={uiT('ui.m.mode')} value={pol.mode} hint={MODE_HINT[pol.mode]}
            onChange={e => set('mode', e.target.value as NotifyPolicy['mode'])}>
            <option value="off">{uiT('ui.m.offDoNotMeasure')}</option>
            <option value="shadow">{uiT('ui.m.shadowMeasureOnlyDefault')}</option>
            <option value="enforce">{uiT('ui.m.enforceManageSending')}</option>
          </SelectField>
          <SelectField label={uiT('ui.m.npTemplate')} value={pol.template ?? 'tr'}
            hint={uiT('ui.m.trTurkishStandardLifecycleOneE')}
            onChange={e => set('template', e.target.value as 'tr' | 'legacy')}>
            <option value="tr">{uiT('ui.m.trTurkishStandard')}</option>
            <option value="legacy">{uiT('ui.m.legacyOldFormat')}</option>
          </SelectField>
          <SelectField label={uiT('ui.m.p3Notifications')} value={pol.p3}
            hint={uiT('ui.m.onlyInEnforceModeDigestOne')}
            onChange={e => set('p3', e.target.value as NotifyPolicy['p3'])}>
            <option value="digest">{uiT('ui.m.digestDefault')}</option>
            <option value="immediate">{uiT('ui.m.immediately2')}</option>
            <option value="off">{uiT('ui.m.doNotSend')}</option>
          </SelectField>
          <Field label={uiT('ui.m.digestHoursLocal')} value={digestRaw} placeholder="09:00, 16:00"
            error={parsedDigest.error} hint={uiT('ui.m.inTheCalendarTimeZoneAt')}
            onChange={e => setDigestRaw(e.target.value)} />
          <Field label={uiT('ui.m.quietHoursStartP2Only')} value={pol.quietHours?.from ?? ''} placeholder={uiT('ui.m.eG2200')}
            onChange={e => set('quietHours', e.target.value || pol.quietHours?.to ? { from: e.target.value, to: pol.quietHours?.to ?? '' } : null)} />
          <Field label={uiT('ui.m.quietHoursEnd')} value={pol.quietHours?.to ?? ''} placeholder={uiT('ui.m.eG0700')}
            onChange={e => set('quietHours', e.target.value || pol.quietHours?.from ? { from: pol.quietHours?.from ?? '', to: e.target.value } : null)} />
          {num(uiT('ui.m.npDedupe'), pol.noiseDedupeHours, v => set('noiseDedupeHours', Number(v)),
            uiT('ui.m.npDedupeHint'))}
          {num(uiT('ui.m.npMute'), pol.noiseMuteHours, v => set('noiseMuteHours', Number(v)),
            uiT('ui.m.npMuteHint'))}
          <SelectField label={uiT('ui.m.openingHold')} value={pol.openHold ?? 'shadow'} hint={OPEN_HOLD_HINT[pol.openHold ?? 'shadow']}
            onChange={e => set('openHold', e.target.value as NotifyPolicy['mode'])}>
            {OPEN_HOLD_OPTIONS.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
          </SelectField>
          {num(uiT('ui.m.npHoldSec'), pol.openHoldSec ?? 90, v => set('openHoldSec', Number(v)),
            uiT('ui.m.npHoldSecHint'))}
          {/* v0.10.2540 — Problem bildirimlerinin sonunda "Sorularınız için Zoom kanalı" linki. */}
          <Field label={uiT('ui.m.questionChannelLink2')} type="url" value={pol.questionChannelUrl ?? ''} placeholder="https://…"
            error={questionErr} hint={uiT('ui.m.addedToTheEndOfProblem')}
            onChange={e => set('questionChannelUrl', e.target.value)} />
        </div>
        <h3 className="mt-4 mb-2 text-[length:var(--fs-md)] font-semibold">{uiT('ui.m.impactFloorsD6NeverPercentageAlone')}</h3>
        <div className={GRID}>
          {num(uiT('ui.m.npFlErr'), pol.impactFloors.errorFailed5m, v => setFloor('errorFailed5m', v))}
          {num(uiT('ui.m.npFlErrPct'), pol.impactFloors.errorPct, v => setFloor('errorPct', v), uiT('ui.m.npFlErrPctHint'))}
          {num(uiT('ui.m.npFlCalls'), pol.impactFloors.minCalls5m, v => setFloor('minCalls5m', v))}
          {num(uiT('ui.m.npFlLat'), pol.impactFloors.latencyP99DeltaMs, v => setFloor('latencyP99DeltaMs', v))}
          {num(uiT('ui.m.npFlDrop'), pol.impactFloors.trafficDropPct, v => setFloor('trafficDropPct', v))}
          {num(uiT('ui.m.npFlDropCalls'), pol.impactFloors.trafficMinBaselineCalls5m, v => setFloor('trafficMinBaselineCalls5m', v))}
        </div>
        {pol.updatedBy && <div className="field-hint mt-3">{uiT('ui.m.lastChange')} {pol.updatedBy}{pol.updatedAt ? ` · ${tsCompact(pol.updatedAt)}` : ''}</div>}
        {msg && <FlashBox kind={msg.kind}>{msg.text}</FlashBox>}
        <ActionRow confirm={<Button onClick={() => { void save(); }} loading={busy}>{uiT('ui.m.save')}</Button>} />
      </SettingsSection>

      {/* v0.10.2473 — liste birleştirmesinin görünüm kipi (bildirimi değiştirmez; ayrı kayıt). */}
      <ProblemGraphMergeSection />

      {/* v0.10.2579 — SLO'suz servisler için varsayılan SLO; yalnız replay gölgesi. */}
      <SLODefaultSection />

      <SettingsSection title={uiT('ui.m.replayLast14Days')}
        description={uiT('ui.m.pastNotificationsAreReplayedAgainstThe')}>
        <div className={`mb-2.5 ${ACTIONS}`}>
          <Button variant="outline" onClick={() => { void runReplay(); }} loading={replayBusy}>
            {replay ? uiT('ui.m.runAgain') : uiT('ui.m.runReplay')}
          </Button>
          {replay && (ready.ok
            ? <Badge variant="secondary" title={recallTitle(replay)}>{ready.text}</Badge>
            : <StatusBadge status="warn" title={recallTitle(replay)}>{ready.text}</StatusBadge>)}
        </div>
        {replayErr && <FlashBox kind="err">{replayErr}</FlashBox>}
        {replay && (
          <>
            <div className="table-wrap">
              <DataTable<NotifyReplayFamily>
                storageKey="notify-replay-families" columns={FAMILY_COLS} rows={replay.families ?? []}
                sort={{ initial: { id: 'sentBefore', dir: 'desc' } }}
                getRowKey={f => f.family}
                state={{ kind: 'empty', message: uiT('ui.m.noNotificationsInThisWindow') }}
                renderCell={familyCell} />
            </div>
            {replay.recall.held > 0 && (
              <div className="mt-2.5 text-[length:var(--fs-sm)] text-(--text)" role="alert">
                <b>{uiT('ui.m.realEventsTheNewBarWould')}</b>
                <ul className={LIST}>
                  {replay.recall.cases.slice(0, 20).map(c => (
                    <li key={c.id}>{c.headline} — {c.priority} · {holdLabel(c.hold)}{c.reason === 'confirmed_case' ? ' ' + uiT('ui.m.confirmedCase') : ' ' + uiT('ui.m.markedRealProblem')}</li>
                  ))}
                </ul>
              </div>
            )}
            {replay.openHold && (
              <div className="mt-2.5 text-[length:var(--fs-sm)] text-(--text)">
                {openHoldSummary(replay.openHold, replay.days)}
                {replay.openHold.drops.length > 0 && (
                  <ul className={LIST}>
                    {replay.openHold.drops.slice(0, 20).map(d => (
                      <li key={d.id}>
                        {d.headline} — {d.priority} · {Math.round(d.livedSec)} sn
                        {d.reopened ? ' ' + uiT('ui.m.reopenedAfterMin', { a: Math.round((d.reopenAfterSec ?? 0) / 60) }) : ''}
                        {d.escalated ? ' ' + uiT('ui.m.escalated') : ''}{d.real ? ' ' + uiT('ui.m.real') : ''}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            {replay.burnDefault && (
              <div className="mt-2.5 text-[length:var(--fs-sm)] text-(--text)" data-testid="replay-burn-default">
                {burnDefaultSummary(replay.burnDefault, replay.days)}
              </div>
            )}
            {replay.notes.length > 0 && <div className="field-hint">{replay.notes.join(' · ')}</div>}
          </>
        )}
      </SettingsSection>

      <SettingsSection title={uiT('ui.m.p3DigestQueue')}
        description={uiT('ui.m.p3NotificationsThatWentToThe')}>
        {digest === null ? <div className="field-hint">{uiT('ui.m.couldNotReadTheQueue')}</div>
          : digest.items.length === 0 ? <div className="field-hint">{uiT('ui.m.nothingWaiting')}{digest.lastSlot ? ' ' + uiT('ui.m.lastDigest', { a: digest.lastSlot }) : ''}.</div>
            : (
              <>
                <div className="field-hint">{digest.items.length} {uiT('ui.m.waiting')}{digest.lastSlot ? ' ' + uiT('ui.m.lastDigest', { a: digest.lastSlot }) : ''}</div>
                <ul className={LIST}>
                  {digest.items.slice(0, 20).map(it => (
                    <li key={it.signature}>{it.headline} — {it.impact}{it.count > 1 ? ` (×${it.count})` : ''}</li>
                  ))}
                </ul>
              </>
            )}
      </SettingsSection>
    </div>
  );
}
