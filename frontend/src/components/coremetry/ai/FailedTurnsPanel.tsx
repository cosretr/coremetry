// FailedTurnsPanel — v0.10.2468 (operatör onayı 2026-11-22: "CoSRE istemlerini
// körlemesine değiştirmeyi bırak"). /ai admin: örtük sinyallerle işaretlenen
// CoSRE turları — İNCELEME KUYRUĞU, etiket değil (👍/👎 girdi değil). Tablo:
// ne zaman, kim, soru, gerekçeler, tura bağlantı; ikinci tablo haftalık
// benzer soru kümeleri. "Eval'e ekle" turu operatörün yazdığı beklentiyle
// "Gerçek sorular" değerlendirme kümesine terfi ettirir (Ayarlar › AI ›
// Değerlendirme; koşu yalnız oradaki düğmeyle). Anonimleştirme yalnız
// operatör işaretlerse.
// replay dilim 1 — "Yeniden koş": satır ya da listenin tamamı kayıtlı araç
// sonuçlarıyla her yerel modelde yeniden koşar (yalnız admin); sonuç satırda
// (geçti / kaldı / derecelendirilemez, kayıplı ve ayrışma çipleri) ve özet
// satırında; koşu Değerlendirme ekranında da "replay" setiyle listelenir.
// replay dilim 2 (v0.10.2581) — "Gürültülü kol da" seçiliyse her tur ayrıca
// başka turların gerçek kayıtlı sonuçları eklenerek koşar; özet iki kolun
// geçme oranını ve ayrışmasını yan yana, satır gürültülü kol çipini gösterir.
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { Badge, SegmentedControl } from '@/components/ui';
import { Spinner } from '@/components/Spinner';
import { useAuthRole } from '@/components/AuthProvider';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { Button } from '@/components/shadcn/button';
import { CheckboxField, Field, TextareaField } from '@/components/coremetry/Field';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/coremetry/overlay';
import { useEvalRuns, useFailedTurns, usePromoteTurn, useReplayFailedTurns } from '@/lib/queries';
import { tsLong } from '@/lib/utils';
import { t as tt, tf, useLang, type Lang } from '@/lib/i18n';
import type { EvalRunSummary, FailedCluster, FailedTurn, FailedTurnsView } from '@/lib/types';
import { emptyPromoteForm, failedSummary, latestReplayRun, promoteBody, reasonLabel, reasonsText, REPLAY_TURNS_MAX, replayIds, replayNoiseRowLabel, replayRowLabel, replayRowsFor, replaySummaryText, turnHref, type PromoteForm } from '@/pages/ai/failedTurnsView';

const turnCols = (lang: Lang): ColumnDef<FailedTurn>[] => [
  { id: 'at',       label: tt('aiObs.negCol.when', lang), sortValue: t => t.at, width: 165, keepWidth: true, tone: () => 'faint' },
  { id: 'who',      label: tt('aiObs.gapCol.who', lang),      sortValue: t => t.userEmail ?? '', naturalDir: 'asc', width: 190, tone: () => 'faint' },
  { id: 'question', label: tt('aiObs.gapCol.question', lang),     sortValue: t => t.question, naturalDir: 'asc', flex: true },
  { id: 'reasons',  label: tt('mlTab.shadow.col.reason', lang),  sortValue: t => reasonsText(t.reasons, lang), naturalDir: 'asc', width: 240 },
  { id: 'replay',   label: tt('ui.ai.f.col.replay', lang), width: 280 }, // v0.10.2581 — gürültülü kol çipi
  { id: 'action',   label: '',         width: 250 },
];

const clusterCols = (lang: Lang): ColumnDef<FailedCluster>[] => [
  { id: 'week',    label: tt('ui.ai.f.col.week', lang),     sortValue: c => c.week, width: 100, keepWidth: true, tone: () => 'faint' },
  { id: 'label',   label: tt('ui.ai.f.col.group', lang),      sortValue: c => c.label, naturalDir: 'asc', flex: true },
  { id: 'count',   label: tt('loopH.turns', lang),       sortValue: c => c.count, numeric: true, width: 70 },
  { id: 'users',   label: tt('aiObs.gapCol.users', lang), sortValue: c => c.users, numeric: true, width: 90 },
  { id: 'reasons', label: tt('mlTab.shadow.col.reason', lang),   sortValue: c => c.reasons.map(r => r.reason).join(','), naturalDir: 'asc', width: 260, tone: () => 'faint' },
];

export function FailedTurnsPanel() {
  const lang = useLang();
  const tCols = useMemo(() => turnCols(lang), [lang]);
  const cCols = useMemo(() => clusterCols(lang), [lang]);
  const [days, setDays] = useState<1 | 7 | 30>(7);
  const q = useFailedTurns(days);
  // undefined = yükleniyor, null = hata (RouterGapsPanel'in durum sözleşmesi).
  const data: FailedTurnsView | null | undefined = q.isError ? null : q.data?.days === days ? q.data : undefined;
  const [open, setOpen] = useState<FailedTurn | null>(null);
  const [flash, setFlash] = useState<string | null>(null);
  const turnDt = useDataTable<FailedTurn>({ storageKey: 'ai-failed-turns', columns: tCols, rows: data?.turns ?? [] });
  const clusterDt = useDataTable<FailedCluster>({ storageKey: 'ai-failed-clusters', columns: cCols, rows: data?.clusters ?? [] });
  const state: Omit<DataTableStateProps<FailedTurn>, 'dt'> =
    data === undefined ? { kind: 'loading' }
    : data === null ? { kind: 'error' }
    : { kind: 'empty', message: tt('ui.ai.f.empty', lang) };
  const clusterState: Omit<DataTableStateProps<FailedCluster>, 'dt'> =
    data === undefined ? { kind: 'loading' } : data === null ? { kind: 'error' } : { kind: 'empty', message: tt('ui.ai.f.noGroups', lang) };
  const byReason = useMemo(() => (data?.byReason ?? []).map(r => `${reasonLabel(r.reason, lang)} ${r.count}`).join(' · '), [data, lang]);
  // replay dilim 1 — en yeni replay koşusu (koşu sürerken liste 10 s'de bir tazelenir).
  const isAdmin = useAuthRole() === 'admin';
  const runs = useEvalRuns();
  const replay = useReplayFailedTurns();
  const replayRun: EvalRunSummary | undefined = latestReplayRun(runs.data);
  const replayRunning = replay.isPending || replayRun?.status === 'running';
  const replayLine = replaySummaryText(replayRun, lang);
  const multiProfile = new Set((replayRun?.replay?.turns ?? []).map(t => t.profile)).size > 1;
  const [noise, setNoise] = useState(false); // replay dilim 2 — gürültülü kol da
  const startReplay = (ids: string[]) => {
    setFlash(null);
    replay.mutate({ exchangeIds: ids, noise }, {
      onSuccess: r => { if (r.missing.length) setFlash(tf('ui.ai.f.missing', lang, { c: r.missing.length })); },
      onError: e => setFlash(e instanceof Error ? e.message : String(e)),
    });
  };
  const replayDisabledTitle = !isAdmin ? tt('ui.ai.f.adminOnly', lang) : undefined;

  return (
    <div className="card" style={{ marginTop: 16 }} data-failed-turns="">
      <div className="ov-card-h">
        <h3>{tt('ui.ai.f.title', lang)}</h3>
        <span className="ov-sub">
          {tt('ui.ai.f.sub', lang)}
        </span>
        <span style={{ marginLeft: 'auto', display: 'inline-flex', gap: 8, alignItems: 'center' }}>
          <span title={tt('ui.ai.f.noiseTitle', lang)}>
            <CheckboxField label={tt('ui.ai.f.noise', lang)} checked={noise} onCheckedChange={setNoise} disabled={!isAdmin || replayRunning} />
          </span>
          <Button size="sm" variant="outline" disabled={!isAdmin || replayRunning || !data?.turns.length}
            title={replayDisabledTitle ?? tf('ui.ai.f.rerunAllTitle', lang, { m: REPLAY_TURNS_MAX })} onClick={() => startReplay(replayIds(turnDt.sortedRows))}>
            {tt('ui.ai.f.rerunAll', lang)}
          </Button>
          <SegmentedControl size="sm" aria-label={tt('aiObs.gaps.window', lang)} value={String(days)}
            onChange={v => setDays(v === '30' ? 30 : v === '1' ? 1 : 7)}
            options={([1, 7, 30] as const).map(d => ({ value: String(d), label: tf('aiObs.gaps.days', lang, { d }) }))} />
        </span>
      </div>
      <div className="ov-card-b">
        {data && (
          <div style={{ fontSize: 11.5, color: 'var(--text2)', marginBottom: 8 }}>
            {failedSummary(data.total, data.scanned, data.days, data.truncated, lang)}
            {byReason && <> {byReason}.</>}
          </div>
        )}
        {replayLine && (
          <div role="status" style={{ fontSize: 11.5, color: 'var(--text2)', marginBottom: 8, display: 'flex', gap: 8, alignItems: 'center' }}>
            {replayRunning && <Spinner />}{replayLine}
          </div>
        )}
        {flash && <div className="field-hint" role="status" style={{ marginBottom: 8 }}>{flash}</div>}
        <div className="table-wrap">
          <table {...turnDt.tableProps}>
            <DataTableColgroup dt={turnDt} />
            <DataTableHead dt={turnDt} />
            <tbody>
              {turnDt.sortedRows.length === 0 ? <DataTableState dt={turnDt} {...state} /> : turnDt.sortedRows.map(t => (
                <tr key={t.exchangeId}>
                  <DataTableCell dt={turnDt} col="at" row={t} value={tsLong(Date.parse(t.at) * 1e6)} className="mono" />
                  <DataTableCell dt={turnDt} col="who" row={t} value={t.userEmail || null} title={t.userEmail || undefined} />
                  <DataTableCell dt={turnDt} col="question" row={t} value={t.question}
                    title={[t.question, t.nextQuestion ? tf('ui.ai.f.nextMsg', lang, { x: t.nextQuestion }) : '', t.errorMsg ?? ''].filter(Boolean).join('\n')}>
                    <Link to={turnHref(t, days)}>{t.question || '—'}</Link>
                  </DataTableCell>
                  <DataTableCell dt={turnDt} col="reasons" row={t} value={reasonsText(t.reasons, lang)} />
                  <DataTableCell dt={turnDt} col="replay" row={t} value={null}>
                    {replayRowsFor(replayRun, t.exchangeId).map(rt => (
                      <span key={rt.profile} style={{ display: 'inline-flex', gap: 4, alignItems: 'center', marginRight: 6 }}>
                        {replayRowLabel(rt, multiProfile, lang)}
                        {rt.lossy && <Badge tone="warning" title={tt('ui.ai.f.lossyTitle', lang)}>{tt('ui.ai.f.lossy', lang)}</Badge>}
                        {rt.divergences > 0 && <Badge tone="neutral" title={tt('ui.ai.f.divergenceTitle', lang)}>{tf('ui.ai.f.divergence', lang, { x: rt.divergences })}</Badge>}
                        {rt.noise && <Badge tone={rt.noise.verdict === 'fail' ? 'warning' : 'neutral'} title={tt('ui.ai.f.noiseChipTitle', lang)}>
                          {replayNoiseRowLabel(rt, lang) + (rt.noise.divergences > 0 ? ` · ${tf('ui.ai.f.divergence', lang, { x: rt.noise.divergences })}` : '')}
                        </Badge>}
                      </span>
                    ))}
                  </DataTableCell>
                  <DataTableCell dt={turnDt} col="action" row={t} value={null}>
                    <span style={{ display: 'inline-flex', gap: 6 }}>
                      <Button size="sm" variant="outline" disabled={!isAdmin || replayRunning}
                        title={replayDisabledTitle ?? tt('ui.ai.f.rerunTitle', lang)} onClick={() => startReplay([t.exchangeId])}>
                        {tt('ui.ai.f.rerun', lang)}
                      </Button>
                      <Button size="sm" variant="outline" onClick={() => { setFlash(null); setOpen(t); }}>{tt('ui.ai.f.addEval', lang)}</Button>
                    </span>
                  </DataTableCell>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div style={{ fontSize: 12, fontWeight: 600, margin: '16px 0 6px' }}>{tt('ui.ai.f.groupsTitle', lang)}</div>
        <div className="table-wrap">
          <table {...clusterDt.tableProps}>
            <DataTableColgroup dt={clusterDt} />
            <DataTableHead dt={clusterDt} />
            <tbody>
              {clusterDt.sortedRows.length === 0 ? <DataTableState dt={clusterDt} {...clusterState} /> : clusterDt.sortedRows.map(c => (
                <tr key={`${c.week}:${c.label}:${c.exchangeIds[0] ?? ''}`}>
                  <DataTableCell dt={clusterDt} col="week" row={c} value={c.week} className="mono" />
                  <DataTableCell dt={clusterDt} col="label" row={c} value={c.label} title={c.samples.join('\n')} />
                  <DataTableCell dt={clusterDt} col="count" row={c} value={c.count} />
                  <DataTableCell dt={clusterDt} col="users" row={c} value={c.users} />
                  <DataTableCell dt={clusterDt} col="reasons" row={c} value={c.reasons.map(r => `${reasonLabel(r.reason, lang)} ${r.count}`).join(' · ')} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
      {open && (
        <PromoteDrawer turn={open} onClose={() => setOpen(null)}
          onDone={caseId => { setOpen(null); setFlash(tf('ui.ai.f.added', lang, { x: caseId })); }} />
      )}
    </div>
  );
}

function PromoteDrawer({ turn, onClose, onDone }: { turn: FailedTurn; onClose: () => void; onDone: (caseId: string) => void }) {
  const lang = useLang();
  const [f, setF] = useState<PromoteForm>(() => emptyPromoteForm(turn));
  const promote = usePromoteTurn();
  const busy = promote.isPending;
  const err = promote.error ? (promote.error instanceof Error ? promote.error.message : String(promote.error)) : null;
  const set = <K extends keyof PromoteForm>(k: K, v: PromoteForm[K]) => setF(prev => ({ ...prev, [k]: v }));
  const submit = () => promote.mutate(promoteBody(turn, f), { onSuccess: r => onDone(r.caseId) });
  return (
    <Sheet open onOpenChange={o => { if (!o) onClose(); }}>
      <SheetContent side="right" aria-label={tt('ui.ai.f.addTitle', lang)} aria-describedby={undefined}
        className="w-full gap-0 overflow-y-auto p-0 sm:w-[560px] sm:max-w-[560px]">
      <SheetHeader className="border-b border-(--divider) px-4 py-3 pr-12">
        <SheetTitle className="text-[length:var(--fs-md)] font-semibold">{tt('ui.ai.f.addTitle', lang)}</SheetTitle>
      </SheetHeader>
      <div className="flex flex-col gap-2.5 px-4 py-4">
        <div className="field-hint" style={{ marginTop: 0 }}>
          {turn.nextQuestion
            ? tf('ui.ai.f.reasonNext', lang, { x: reasonsText(turn.reasons, lang), m: turn.nextQuestion })
            : tf('ui.ai.f.reasonLine', lang, { x: reasonsText(turn.reasons, lang) })}
        </div>
        <TextareaField label={tt('aiObs.gapCol.question', lang)} rows={3} value={f.question} onChange={e => set('question', e.target.value)} />
        <Field label={tt('ui.ai.f.expTier', lang)} placeholder="guided | loop | intent | clarify" value={f.expectTier} onChange={e => set('expectTier', e.target.value)} />
        <Field label={tt('ui.ai.f.expRoute', lang)} placeholder="service_health, log_errors, messaging_health …" value={f.expectRoute} onChange={e => set('expectRoute', e.target.value)} />
        <Field label={tt('ui.ai.f.anyTool', lang)} hint={tt('ui.ai.f.anyToolHint', lang)} value={f.tools} onChange={e => set('tools', e.target.value)} />
        <TextareaField label={tt('ui.ai.f.must', lang)} rows={2} value={f.mustContain} onChange={e => set('mustContain', e.target.value)} />
        <TextareaField label={tt('ui.ai.f.mustNot', lang)} rows={2} value={f.mustNotContain} onChange={e => set('mustNotContain', e.target.value)} />
        <CheckboxField label={tt('ui.ai.f.anon', lang)}
          checked={f.anonymize} onCheckedChange={v => set('anonymize', v)} />
        {f.anonymize && (
          <TextareaField label={tt('ui.ai.f.pairs', lang)} rows={2} placeholder={tt('ui.ai.f.pairsPh', lang)}
            hint={tt('ui.ai.f.pairsHint', lang)} value={f.anonPairs} onChange={e => set('anonPairs', e.target.value)} />
        )}
        <TextareaField label={tt('ro.col.note', lang)} rows={2} value={f.note} onChange={e => set('note', e.target.value)} />
        {err && <div className="is-err field-hint" role="alert">{err}</div>}
        <div style={{ display: 'flex', gap: 8 }}>
          <Button onClick={submit} loading={busy} disabled={busy || !f.question.trim()}>{tt('mx.x.add', lang)}</Button>
          <Button variant="outline" onClick={onClose}>{tt('logs.ai.cancel', lang)}</Button>
        </div>
      </div>
      </SheetContent>
    </Sheet>
  );
}
