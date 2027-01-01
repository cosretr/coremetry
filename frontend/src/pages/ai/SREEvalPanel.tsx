// SREEvalPanel — v0.10.1301 — AI SRE Faz 5: geçmiş problemlerle doğruluk
// ölçümü (/ai). Ajan, insanın SONRADAN onayladığı kök nedenlerin (onaylı
// incident_cases) olduğu geçmiş problemlerde yeniden koşturulur (Kind=replay,
// çıpa problemin başlangıcı); hipotez sırası onaylı kategoriyle karşılaştırılır.
//
//   - Karolar: top-1 / top-3 isabeti, varlık eşleşmesi, kapsam (saklaması
//     dolmuş pencerede okuyucular "veri yok" döner), canlı koşularda ilk
//     hipoteze varış p50 / p90.
//   - Koşular: DataTable; satır seçimi URL'de (?evalRun=, replace).
//   - Vakalar: beklenen kategori vs ilk 3 hipotez.
//   - 👎 listesi: YALNIZ "incelemeye değer" adayları (admin). Operatör kuralı
//     "oylara çok güvenmeyelim": oy etiket değil, puan girdisi değil.
//   - Admin "Değerlendirme başlat" formu (POST /api/sre/eval/runs, audit).
//   - v0.10.1450 (program 2a): manşet karo "bağımsız top-1" (onaylayan CoSRE
//     önerisini aynen kabul etmediği vakalar — operatör kararı 2); koşu
//     tablosunda Kip + Taban; admin "Aynı kümeyi yeniden koş" ({rerunOf});
//     seçili koşu yeniden koşuysa taban ↔ bu koşu karşılaştırması
//     (SREEvalCompare).
import { apiErrorText } from '@/lib/apiErrorText';
import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useAuth } from '@/components/AuthProvider';
import { Badge, Button, Field, Row, StatTile } from '@/components/ui';
import { SREEvalCompare } from './SREEvalCompare';
import { rowActivation, stopRowClick } from '@/lib/a11y';
import { tsLong, fmtNum, fmtFixed } from '@/lib/utils';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { keys } from '@/lib/queries/keys';
import { useSREEvalRuns, useSREEvalRun, useSREEvalReview } from '@/lib/queries/sreEval';
import type { SREEvalCase, SREEvalRun, SREReviewDownvote } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps, type DataTable } from '@/components/ui/DataTable';
import {
  caseHit, caseStateLabel, caseUnscoredReason, categoryLabel, coveragePct, coverageText, defaultEvalWindow,
  evalDuration, evalPct, hitLabel, hypKindLabel, independentTop1, runMode, validateEvalForm,
} from './sreEvalView';
import { bandLabel } from '@/features/anomalies/hypothesisView';

const dayTR = (ns: number) => new Date(ns / 1e6).toISOString().slice(0, 10);

const runCols = (lang: Lang): ColumnDef<SREEvalRun>[] => [
  { id: 'when',     label: t('ui.ai.e.col.started', lang), sortValue: r => r.createdAt, width: 165, minWidth: 140, priority: 1 },
  { id: 'window',   label: t('ui.ai.e.col.window', lang), sortValue: r => r.from, naturalDir: 'asc', flex: true, minWidth: 170, priority: 1 },
  { id: 'state',    label: t('aiObs.col.status', lang),     sortValue: r => r.state, naturalDir: 'asc', width: 110, minWidth: 90, priority: 1 },
  { id: 'cases',    label: t('ui.ai.e.col.case', lang),      sortValue: r => r.found, numeric: true, width: 70, minWidth: 60, priority: 2 },
  { id: 'scored',   label: t('ui.ai.e.col.scored', lang),    sortValue: r => r.score.scored, numeric: true, width: 75, minWidth: 60, priority: 2 },
  { id: 'ind1',     label: t('ui.ai.e.col.ind1', lang), sortValue: r => r.score.independentTop1Acc ?? -1, numeric: true, width: 110, minWidth: 80, priority: 1 },
  { id: 'top1',     label: 'Top-1',     sortValue: r => r.score.top1Acc ?? -1, numeric: true, width: 75, minWidth: 60, priority: 1 },
  { id: 'top3',     label: 'Top-3',     sortValue: r => r.score.top3Acc ?? -1, numeric: true, width: 75, minWidth: 60, priority: 2 },
  { id: 'coverage', label: t('ui.ai.e.coverage', lang),    sortValue: r => r.score.coveragePct ?? -1, numeric: true, width: 80, minWidth: 64, priority: 2 },
  { id: 'mode',     label: t('ui.ai.e.col.mode', lang),       sortValue: r => runMode(r, lang), naturalDir: 'asc', width: 115, minWidth: 90, priority: 3 },
  { id: 'base',     label: t('chatEv.base', lang),     sortValue: r => r.rerunOf ?? '', naturalDir: 'asc', width: 120, minWidth: 90, priority: 2 },
  { id: 'by',       label: t('runbookP.col.triggeredBy', lang),  sortValue: r => r.by ?? '', naturalDir: 'asc', width: 170, minWidth: 110, priority: 3 },
];

const caseCols = (lang: Lang): ColumnDef<SREEvalCase>[] => [
  { id: 'problem',  label: 'Problem',   sortValue: c => c.displayId || c.problemId, naturalDir: 'asc', width: 110, minWidth: 90, priority: 1 },
  { id: 'service',  label: t('extd.col.service', lang),    sortValue: c => c.service, naturalDir: 'asc', width: 160, minWidth: 110, priority: 1 },
  { id: 'expected', label: t('mlRecord.card.expected', lang),  sortValue: c => c.category, naturalDir: 'asc', width: 120, minWidth: 90, priority: 1 },
  { id: 'top',      label: t('ui.ai.e.col.top', lang), sortValue: c => c.top?.[0]?.kind ?? '', naturalDir: 'asc', flex: true, minWidth: 220, priority: 1 },
  { id: 'hit',      label: t('ui.ai.e.col.hit', lang),    sortValue: c => hitRank(c), width: 100, minWidth: 80, priority: 1 },
  { id: 'subject',  label: t('inbox.f.subject', lang),      sortValue: c => c.top?.[0]?.subject ?? '', naturalDir: 'asc', width: 140, minWidth: 100, priority: 3 },
  { id: 'coverage', label: t('ui.ai.e.coverage', lang),    sortValue: c => c.coverage?.data ?? -1, numeric: true, width: 80, minWidth: 64, priority: 2 },
  { id: 'cause',    label: t('ui.ai.e.col.cause', lang), sortValue: c => c.finalCause, naturalDir: 'asc', width: 220, minWidth: 140, priority: 3 },
  { id: 'started',  label: t('ui.ai.e.col.start', lang), sortValue: c => c.startedAt, width: 165, minWidth: 140, priority: 3 },
];

const reviewCols = (lang: Lang): ColumnDef<SREReviewDownvote>[] => [
  { id: 'when',    label: t('aiObs.negCol.when', lang), sortValue: r => r.createdAt, width: 165, minWidth: 140, priority: 1 },
  { id: 'surface', label: t('aiObs.col.surface', lang),    sortValue: r => r.surface, naturalDir: 'asc', width: 150, minWidth: 110, priority: 2, mono: true },
  { id: 'reason',  label: t('ui.ai.e.col.reason', lang),    sortValue: r => r.reason ?? '', naturalDir: 'asc', width: 100, minWidth: 80, priority: 1 },
  { id: 'comment', label: t('ui.ai.e.col.comment', lang), sortValue: r => r.comment || r.response || '', naturalDir: 'asc', flex: true, minWidth: 200, priority: 1 },
  { id: 'who',     label: t('aiObs.gapCol.who', lang),      sortValue: r => r.userEmail ?? '', naturalDir: 'asc', width: 170, minWidth: 110, priority: 3 },
];

const HIT_TONE = { top1: 'success', top3: 'info', miss: 'warning' } as const;

function hitRank(c: SREEvalCase): number {
  const h = caseHit(c);
  return h === 'top1' ? 3 : h === 'top3' ? 2 : h === 'miss' ? 1 : 0;
}

function stateOf<T>(data: T[] | undefined, isError: boolean, empty: string): Omit<DataTableStateProps<T>, 'dt'> {
  if (isError) return { kind: 'error' };
  if (data === undefined) return { kind: 'loading' };
  return { kind: 'empty', message: empty };
}

export function SREEvalPanel() {
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const lang = useLang();
  const cols = useMemo(() => ({ runs: runCols(lang), cases: caseCols(lang), review: reviewCols(lang) }), [lang]);
  const [sp, setSp] = useSearchParams();
  const runsQ = useSREEvalRuns();
  const runs = runsQ.data?.runs;
  const selectedId = sp.get('evalRun') || runs?.[0]?.runId || '';
  const runQ = useSREEvalRun(selectedId);
  const reviewQ = useSREEvalReview(7, isAdmin);
  const select = (id: string) => setSp(prev => {
    const n = new URLSearchParams(prev);
    n.set('evalRun', id);
    return n;
  }, { replace: true });

  const selected = runQ.data ?? runs?.find(r => r.runId === selectedId);
  const score = selected?.score;
  const ind = selected ? independentTop1(selected, lang) : null;
  const live = runsQ.data?.live;
  // Sunucu notu sabit Türkçe metin (sreEvalReviewNote): TR'de o, EN'de katalog.
  const reviewNote = (lang === 'tr' ? reviewQ.data?.note : undefined) ?? t('ui.ai.e.reviewNote', lang);

  const runDt = useDataTable<SREEvalRun>({ storageKey: 'ai-sre-eval-runs', columns: cols.runs, rows: runs ?? [] });
  const cases = runQ.data?.cases;
  const caseDt = useDataTable<SREEvalCase>({ storageKey: 'ai-sre-eval-cases', columns: cols.cases, rows: cases ?? [] });
  const reviewDt = useDataTable<SREReviewDownvote>({ storageKey: 'ai-sre-eval-review', columns: cols.review, rows: reviewQ.data?.items ?? [] });

  return (
    <div className="card sre-eval">
      <div className="ov-card-h">
        <h3>{t('ui.ai.e.title', lang)}</h3>
        <span className="ov-sub">{t('ui.ai.e.sub', lang)}</span>
      </div>
      <div className="ov-card-b">
        {isAdmin && <StartForm onStarted={select} enabled={runsQ.data?.enabled ?? true} selected={selected} />}

        <div className="stat-grid">
          <StatTile label={t('ui.ai.e.t.ind1', lang)}>
            <span className="mono">{ind ? ind.pct : '—'}</span>{' '}
            <span className="field-hint">{ind ? ind.hint : selected ? t('ui.ai.e.t.oldRun', lang) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.e.t.top1', lang)}>
            <span className="mono">{evalPct(score?.top1Acc, lang)}</span>{' '}
            <span className="field-hint">{score ? tf('ui.ai.cases', lang, { n: `${score.top1Hits}/${score.scored}` }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.e.t.top3', lang)}>
            <span className="mono">{evalPct(score?.top3Acc, lang)}</span>{' '}
            <span className="field-hint">{score ? tf('ui.ai.cases', lang, { n: `${score.top3Hits}/${score.scored}` }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.e.t.entity', lang)}>
            <span className="mono">{evalPct(score?.entityAcc, lang)}</span>{' '}
            <span className="field-hint">{score ? tf('ui.ai.e.t.entityHint', lang, { a: score.entityHits, b: score.entityScored }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.e.coverage', lang)} tone={score?.coveragePct != null && score.coveragePct < 50 ? 'warn' : undefined}>
            <span className="mono">{coveragePct(score?.coveragePct, lang)}</span>{' '}
            <span className="field-hint">{score ? tf('ui.ai.e.t.covHint', lang, { a: score.noData, b: score.unmapped, c: score.pending }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.e.t.first', lang)}>
            <span className="mono">{evalDuration(live?.p50Ms, lang)} / {evalDuration(live?.p90Ms, lang)}</span>{' '}
            <span className="field-hint">{live ? tf('ui.ai.e.t.live', lang, { n: fmtNum(live.runs) }) : ''}</span>
          </StatTile>
        </div>

        <div className="table-wrap">
          <table {...runDt.tableProps}>
            <DataTableColgroup dt={runDt} />
            <DataTableHead dt={runDt} />
            <tbody>
              {runDt.sortedRows.length === 0
                ? <DataTableState dt={runDt} {...stateOf(runs, runsQ.isError, t(isAdmin ? 'ui.ai.e.emptyAdmin' : 'ui.ai.e.empty', lang))} />
                : runDt.sortedRows.map(r => (
                  <tr key={r.runId} className={r.runId === selectedId ? 'row-selected' : undefined}
                    aria-selected={r.runId === selectedId} {...rowActivation(() => select(r.runId))}>
                    <DataTableCell dt={runDt} col="when" row={r} value={tsLong(r.createdAt)} className="mono" />
                    <DataTableCell dt={runDt} col="window" row={r} value={tf('ui.ai.e.window', lang, { a: dayTR(r.from), b: dayTR(r.to), m: r.limit })} />
                    <DataTableCell dt={runDt} col="state" row={r} value={t(r.state === 'done' ? 'ui.ai.st.done' : 'mlTab.tile.running', lang)} />
                    <DataTableCell dt={runDt} col="cases" row={r} value={fmtNum(r.found)} />
                    <DataTableCell dt={runDt} col="scored" row={r} value={fmtNum(r.score.scored)} />
                    <DataTableCell dt={runDt} col="ind1" row={r} value={r.suggestionKnown ? evalPct(r.score.independentTop1Acc, lang) : null} />
                    <DataTableCell dt={runDt} col="top1" row={r} value={evalPct(r.score.top1Acc, lang)} />
                    <DataTableCell dt={runDt} col="top3" row={r} value={evalPct(r.score.top3Acc, lang)} />
                    <DataTableCell dt={runDt} col="coverage" row={r} value={coveragePct(r.score.coveragePct, lang)} />
                    <DataTableCell dt={runDt} col="mode" row={r}><Badge tone={r.loop || r.contextPack ? 'info' : 'neutral'}>{runMode(r, lang)}</Badge></DataTableCell>
                    <DataTableCell dt={runDt} col="base" row={r}>
                      {r.rerunOf
                        ? <Button variant="ghost" size="sm" className="mono" title={t('ui.ai.e.pickBase', lang)}
                          onClick={e => { stopRowClick(e); select(r.rerunOf!); }}>{r.rerunOf}</Button>
                        : <span className="cell-empty">—</span>}
                    </DataTableCell>
                    <DataTableCell dt={runDt} col="by" row={r} value={r.by || null} />
                  </tr>
                ))}
            </tbody>
          </table>
        </div>

        {selected?.rerunOf && <SREEvalCompare base={selected.rerunOf} cand={selected.runId} />}

        {selectedId && (
          <>
            <div className="ov-card-h sre-eval-sec">
              <h3>{t('ui.ai.e.cases', lang)}</h3>
              <span className="ov-sub">{t('ui.ai.e.casesSub', lang)}</span>
            </div>
            <div className="table-wrap">
              <table {...caseDt.tableProps}>
                <DataTableColgroup dt={caseDt} />
                <DataTableHead dt={caseDt} />
                <tbody>
                  {caseDt.sortedRows.length === 0
                    ? <DataTableState dt={caseDt} {...stateOf(runQ.data ? (cases ?? []) : undefined, runQ.isError, t('ui.ai.e.casesEmpty', lang))} />
                    : caseDt.sortedRows.map(c => <CaseRow key={c.caseId || c.problemId} c={c} dt={caseDt} />)}
                </tbody>
              </table>
            </div>
          </>
        )}

        <div className="ov-card-h sre-eval-sec">
          <h3>{t('ui.ai.e.review', lang)}</h3>
          <span className="ov-sub">{tf('ui.ai.e.reviewSub', lang, { x: reviewNote })}</span>
        </div>
        {isAdmin ? (
          <div className="table-wrap">
            <table {...reviewDt.tableProps}>
              <DataTableColgroup dt={reviewDt} />
              <DataTableHead dt={reviewDt} />
              <tbody>
                {reviewDt.sortedRows.length === 0
                  ? <DataTableState dt={reviewDt} {...stateOf(reviewQ.data?.items, reviewQ.isError, t('ui.ai.e.reviewEmpty', lang))} />
                  : reviewDt.sortedRows.map(r => (
                    <tr key={r.exchangeId + (r.callId ?? '')}>
                      <DataTableCell dt={reviewDt} col="when" row={r} value={tsLong(r.createdAt)} className="mono" />
                      <DataTableCell dt={reviewDt} col="surface" row={r} value={r.surface} />
                      <DataTableCell dt={reviewDt} col="reason" row={r} value={r.reason || null} />
                      <DataTableCell dt={reviewDt} col="comment" row={r} value={r.comment || r.response || null}
                        title={r.prompt ? tf('ui.ai.e.prompt', lang, { x: r.prompt }) : undefined} />
                      <DataTableCell dt={reviewDt} col="who" row={r} value={r.userEmail || null} />
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="field-hint">{t('ui.ai.e.reviewAdmin', lang)}</p>
        )}
      </div>
    </div>
  );
}

function CaseRow({ c, dt }: { c: SREEvalCase; dt: DataTable<SREEvalCase> }) {
  const lang = useLang();
  const hit = caseHit(c);
  const unscored = caseUnscoredReason(c, lang);
  return (
    <tr>
      <DataTableCell dt={dt} col="problem" row={c}>
        <Link to={`/problems?problem=${encodeURIComponent(c.problemId)}`} onClick={stopRowClick} className="mono">{c.displayId || c.problemId}</Link>
      </DataTableCell>
      <DataTableCell dt={dt} col="service" row={c} value={c.service || null} />
      <DataTableCell dt={dt} col="expected" row={c} value={categoryLabel(c.category, lang)} />
      <DataTableCell dt={dt} col="top" row={c}>
        {(c.top?.length ?? 0) === 0
          ? <span className="cell-empty">{caseStateLabel(c.state, lang)}</span>
          : <span className="dt-trunc">{(c.top ?? []).map((h, i) => (
            <Badge key={h.kind} className="sre-eval-hyp" tone={h.category === c.category ? 'success' : 'neutral'} title={tf('ui.ai.e.scoreBand', lang, { x: categoryLabel(h.category, lang), s: fmtFixed(h.score, 2), b: bandLabel(h.band, lang) })}>
              {i + 1}. {hypKindLabel(h.kind, lang)}
            </Badge>
          ))}</span>}
      </DataTableCell>
      <DataTableCell dt={dt} col="hit" row={c}>
        {hit ? <Badge tone={HIT_TONE[hit]}>{hitLabel(hit, lang)}</Badge> : <span className="cell-empty" title={unscored ?? undefined}>{unscored ?? '—'}</span>}
      </DataTableCell>
      <DataTableCell dt={dt} col="subject" row={c} value={c.top?.[0]?.subject || null} />
      <DataTableCell dt={dt} col="coverage" row={c} value={coverageText(c)}
        title={c.coverage?.noDataSteps?.length ? tf('ui.ai.e.noDataSteps', lang, { x: c.coverage.noDataSteps.join(', ') }) : undefined} />
      <DataTableCell dt={dt} col="cause" row={c} value={c.finalCause || null} title={c.finalCause || undefined} />
      <DataTableCell dt={dt} col="started" row={c} value={tsLong(c.startedAt)} className="mono" />
    </tr>
  );
}

function StartForm({ onStarted, enabled, selected }: { onStarted: (id: string) => void; enabled: boolean; selected?: SREEvalRun }) {
  const lang = useLang();
  const qc = useQueryClient();
  const init = useMemo(() => defaultEvalWindow(Date.now()), []);
  const [from, setFrom] = useState(init.from);
  const [to, setTo] = useState(init.to);
  const [limit, setLimit] = useState('20');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const submit = async (rerunOf?: string, contextPack?: boolean) => {
    const v = rerunOf ? { rerunOf, ...(contextPack ? { contextPack: true } : {}) } : validateEvalForm(from, to, Number(limit), lang);
    if (typeof v === 'string') { setErr(v); return; }
    setBusy(true);
    setErr(null);
    try {
      const run = await api.startSREEval(v);
      await qc.invalidateQueries({ queryKey: keys.sre.all });
      onStarted(run.runId);
    } catch (e) {
      setErr(apiErrorText(e, t('ui.ai.e.startFail', lang)));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="sre-eval-form">
      <Row gap={3} wrap>
        <Field label={t('ui.ai.e.f.from', lang)} type="date" value={from} onChange={e => setFrom(e.target.value)} />
        <Field label={t('ui.ai.e.f.to', lang)} type="date" value={to} onChange={e => setTo(e.target.value)} />
        <Field label={t('ui.ai.e.f.limit', lang)} type="number" min={1} max={50} value={limit} onChange={e => setLimit(e.target.value)} />
        <Button variant="primary" size="sm" loading={busy} disabled={busy || !enabled} onClick={() => { void submit(); }}
          title={t(enabled ? 'ui.ai.e.f.startTitle' : 'ui.ai.sreOff', lang)}>
          {t('ui.ai.e.f.start', lang)}
        </Button>
        {selected && (
          <Button variant="secondary" size="sm" disabled={busy || !enabled || selected.state !== 'done'} onClick={() => { void submit(selected.runId); }}
            title={selected.state === 'done'
              ? tf('ui.ai.e.f.rerunTitle', lang, { x: selected.runId })
              : t('ui.ai.e.f.rerunWait', lang)}>
            {t('ui.ai.e.f.rerun', lang)}
          </Button>
        )}
        {selected && (
          <Button variant="secondary" size="sm" disabled={busy || !enabled || selected.state !== 'done'} onClick={() => { void submit(selected.runId, true); }}
            title={selected.state === 'done'
              ? tf('ui.ai.e.f.packTitle', lang, { x: selected.runId })
              : t('ui.ai.e.f.rerunWait', lang)}>
            {t('ui.ai.e.f.pack', lang)}
          </Button>
        )}
      </Row>
      {err && <p className="field-error" role="alert">{err}</p>}
    </div>
  );
}
