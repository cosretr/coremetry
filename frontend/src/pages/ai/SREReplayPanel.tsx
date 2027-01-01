// SREReplayPanel — CoSRE doğruluk ölçümü Faz A, dilim A2 (/ai,
// SREEvalPanel'in yanında; tembel chunk). "Kök neden" etiketli Problem'lerde
// SRE araştırması problemin KENDİ penceresinde yeniden koşar (canlı kayıt
// yazılmaz, bildirim yok); yerel hakem sonucu etikete göre notlar:
// Tam isabet 100 · Hedefte 65 · Iska 35 · Çok uzak 0 + erişim (kanıt suçluya
// vardı mı). Problem başına N koşu → koşudan koşuya yayılım.
//
//   - Karolar: puan, dağılım, erişim, kararsızlık; rapor eğilimi.
//   - Raporlar: DataTable; seçim URL'de (?replayReport=, replace).
//   - Problem satırları: etiket ↔ koşuların notu (ipucunda gerekçe + sonuç).
//   - CoSRE ölçüm: rapor sürümü (başlatan → notlayan), yol notu (okuma /
//     dalga / boşa / tavan; deterministik), sürüm eğilimi (Sparkline) ve
//     iki raporun karşılaştırması (GET /api/sre/replay/compare).
//   - Admin: "Replay başlat" (gün / koşu / Problem / varyant) + haftalık
//     zamanlama aç/kapa (varsayılan kapalı).
import { apiErrorText } from '@/lib/apiErrorText';
import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useAuth } from '@/components/AuthProvider';
import { Badge, Button, Field, Row, SelectField, StatTile } from '@/components/ui';
import { stopRowClick, rowActivation } from '@/lib/a11y';
import { tsLong, fmtNum } from '@/lib/utils';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { keys } from '@/lib/queries/keys';
import { useSREReplayCompare, useSREReplayReport, useSREReplayReports } from '@/lib/queries/sreReplay';
import type { SREReplayCompareItem, SREReplayItem, SREReplayListItem, SREReplaySchedule } from '@/lib/types';
import { Sparkline } from '@/components/Sparkline';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { categoryLabel } from './sreEvalView';
import {
  GRADE_ORDER, GRADE_TONE, VERDICT_TONE, buildText, defaultBase, deltaText, gradeLabel, medText, pathCell, pathTitle,
  pctText, reachCell, reportMode, runLabel, runTitle, scoreText, scoreTrend, verdictLabel, versionTrend,
} from './sreReplayView';

const reportCols = (lang: Lang): ColumnDef<SREReplayListItem>[] => [
  { id: 'when',     label: t('ui.ai.e.col.started', lang), sortValue: r => r.createdAt, width: 165, minWidth: 140, priority: 1 },
  { id: 'window',   label: t('ui.ai.y.labelWindow', lang), sortValue: r => r.days, numeric: true, width: 120, minWidth: 100, priority: 2 },
  { id: 'state',    label: t('aiObs.col.status', lang), sortValue: r => r.state, naturalDir: 'asc', width: 100, minWidth: 80, priority: 1 },
  { id: 'problems', label: 'Problem', sortValue: r => r.summary.problems, numeric: true, width: 80, minWidth: 64, priority: 2 },
  { id: 'score',    label: t('rcp.rollouts.score', lang), sortValue: r => r.summary.score ?? -1, numeric: true, width: 80, minWidth: 64, priority: 1 },
  { id: 'reach',    label: t('ui.ai.y.reach', lang), sortValue: r => r.summary.reachRate ?? -1, numeric: true, width: 80, minWidth: 64, priority: 1 },
  { id: 'unstable', label: t('ui.ai.y.col.unstable', lang), sortValue: r => r.summary.unstable, numeric: true, width: 85, minWidth: 64, priority: 2 },
  { id: 'mode',     label: t('ui.ai.e.col.mode', lang), sortValue: r => reportMode(r, lang), naturalDir: 'asc', flex: true, minWidth: 120, priority: 2 },
  { id: 'build',    label: t('pbd.ver.only', lang), sortValue: r => r.build ?? '', naturalDir: 'asc', width: 130, minWidth: 90, priority: 2 },
  { id: 'by',       label: t('runbookP.col.triggeredBy', lang), sortValue: r => r.by ?? '', naturalDir: 'asc', width: 170, minWidth: 110, priority: 3 },
];

const itemCols = (lang: Lang): ColumnDef<SREReplayItem>[] => [
  { id: 'problem',  label: 'Problem', sortValue: i => i.problemId, naturalDir: 'asc', width: 120, minWidth: 90, priority: 1 },
  { id: 'service',  label: t('extd.col.service', lang), sortValue: i => i.service, naturalDir: 'asc', width: 150, minWidth: 100, priority: 2 },
  { id: 'label',    label: t('ui.ai.y.col.label', lang), sortValue: i => i.cause, naturalDir: 'asc', flex: true, minWidth: 220, priority: 1 },
  { id: 'culprit',  label: t('ui.ai.y.col.culprit', lang), sortValue: i => i.culprit ?? '', naturalDir: 'asc', width: 130, minWidth: 90, priority: 3 },
  { id: 'runs',     label: t('ui.ai.y.col.runs', lang), sortValue: i => i.mean ?? -1, width: 220, minWidth: 160, priority: 1 },
  { id: 'mean',     label: t('tracesP.agg.avg', lang), sortValue: i => i.mean ?? -1, numeric: true, width: 70, minWidth: 56, priority: 1 },
  { id: 'spread',   label: t('ui.ai.y.col.spread', lang), sortValue: i => i.spread, numeric: true, width: 80, minWidth: 64, priority: 2 },
  { id: 'reach',    label: t('ui.ai.y.reach', lang), sortValue: i => reachCell(i.runs) ?? '', naturalDir: 'asc', width: 75, minWidth: 60, priority: 2 },
  { id: 'path',     label: t('ui.ai.y.col.path', lang), sortValue: i => i.runs.reduce((n, r) => n + (r.path?.wasted ?? 0), 0), numeric: true, width: 230, minWidth: 160, priority: 2 },
];

const compareCols = (lang: Lang): ColumnDef<SREReplayCompareItem>[] => [
  { id: 'problem',  label: 'Problem', sortValue: i => i.problemId, naturalDir: 'asc', width: 120, minWidth: 90, priority: 1 },
  { id: 'service',  label: t('extd.col.service', lang), sortValue: i => i.service, naturalDir: 'asc', width: 150, minWidth: 100, priority: 2 },
  { id: 'verdict',  label: t('ui.ai.y.col.verdict', lang), sortValue: i => i.verdict, naturalDir: 'asc', width: 120, minWidth: 90, priority: 1 },
  { id: 'base',     label: t('chatEv.base', lang), sortValue: i => i.baseMean ?? -1, numeric: true, width: 80, minWidth: 64, priority: 1 },
  { id: 'cand',     label: t('ui.ai.y.col.cand', lang), sortValue: i => i.candMean ?? -1, numeric: true, width: 80, minWidth: 64, priority: 1 },
  { id: 'delta',    label: t('mlSvc.col.diff', lang), sortValue: i => i.delta ?? 0, numeric: true, width: 80, minWidth: 64, priority: 1 },
  { id: 'grades',   label: t('ui.ai.y.col.grades', lang), sortValue: i => i.candGrades.join(','), naturalDir: 'asc', flex: true, minWidth: 200, priority: 2 },
];

export function SREReplayPanel() {
  const { user } = useAuth();
  const isAdmin = user?.role === 'admin';
  const lang = useLang();
  const cols = useMemo(() => ({ reports: reportCols(lang), items: itemCols(lang) }), [lang]);
  const qc = useQueryClient();
  const [sp, setSp] = useSearchParams();
  const listQ = useSREReplayReports();
  const reports = listQ.data?.reports;
  const selectedId = sp.get('replayReport') || reports?.[0]?.reportId || '';
  const detailQ = useSREReplayReport(selectedId);
  const select = (id: string) => setSp(prev => {
    const n = new URLSearchParams(prev);
    n.set('replayReport', id);
    return n;
  }, { replace: true });
  const sm = detailQ.data?.summary ?? reports?.find(r => r.reportId === selectedId)?.summary;
  const reportDt = useDataTable<SREReplayListItem>({ storageKey: 'ai-sre-replay-reports', columns: cols.reports, rows: reports ?? [] });
  const items = detailQ.data?.items;
  const itemDt = useDataTable<SREReplayItem>({ storageKey: 'ai-sre-replay-items', columns: cols.items, rows: items ?? [] });
  const refresh = () => { void qc.invalidateQueries({ queryKey: keys.sre.all }); };

  return (
    <div className="card sre-eval" data-testid="sre-replay">
      <div className="ov-card-h">
        <h3>{t('ui.ai.y.title', lang)}</h3>
        <span className="ov-sub">
          {t('ui.ai.y.sub', lang)}
        </span>
      </div>
      <div className="ov-card-b">
        {isAdmin && <StartForm enabled={listQ.data?.enabled ?? true} schedule={listQ.data?.schedule} onStarted={select} />}

        <div className="stat-grid">
          <StatTile label={t('ui.ai.y.t.score', lang)}>
            <span className="mono">{scoreText(sm?.score, lang)}</span>{' '}
            <span className="field-hint">{sm ? tf('ui.ai.y.t.scoreHint', lang, { a: sm.graded, b: sm.pending, c: sm.errored }) : ''}</span>
          </StatTile>
          <StatTile label={t('hm.dist', lang)}>
            {sm
              ? <span className="dt-trunc">{GRADE_ORDER.map(g => (
                <Badge key={g} tone={GRADE_TONE[g]} className="sre-eval-hyp">{gradeLabel(g, lang)} {sm.dist[g] ?? 0}</Badge>
              ))}</span>
              : <span className="mono">—</span>}
          </StatTile>
          <StatTile label={t('ui.ai.y.t.reach', lang)}>
            <span className="mono">{pctText(sm?.reachRate, lang)}</span>{' '}
            <span className="field-hint">{sm ? tf('ui.ai.runs', lang, { n: `${sm.reached}/${sm.reachKnown}` }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.t.inconclusive', lang)}>
            <span className="mono">{sm?.inconclusive ?? '—'}</span>{' '}
            <span className="field-hint">{sm ? tf('ui.ai.runs', lang, { n: sm.runs }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.t.stability', lang)} tone={sm && sm.unstable > 0 ? 'warn' : undefined}>
            <span className="mono">{sm ? `${sm.unstable}/${sm.multiRun}` : '—'}</span>{' '}
            <span className="field-hint">{sm ? tf('ui.ai.y.t.stabilityHint', lang, { a: scoreText(sm.meanSpread, lang), b: sm.maxSpread }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.t.trend', lang)}>
            <span className="mono">{reports ? scoreTrend(reports, lang) : '—'}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.t.path', lang)} tone={sm && (sm.capHits ?? 0) > 0 ? 'warn' : undefined}>
            <span className="mono">{sm?.pathRuns ? tf('ui.ai.y.path', lang, { a: medText(sm.medToolCalls, lang), b: medText(sm.medRounds, lang), c: medText(sm.medWasted, lang) }) : '—'}</span>{' '}
            <span className="field-hint"
              title={t('ui.ai.y.t.pathTitle', lang)}>
              {sm?.pathRuns ? tf('ui.ai.y.t.pathHint', lang, { a: sm.pathRuns, b: sm.capHits ?? 0, c: medText(sm.medSteps, lang) }) : t('ui.ai.y.t.pathNone', lang)}
            </span>
          </StatTile>
          <VersionTrendTile reports={reports} />
        </div>

        <Row gap={2}>
          <Button variant="ghost" size="sm" onClick={refresh}>{t('inbox.bd.refresh', lang)}</Button>
        </Row>

        <div className="table-wrap">
          <table {...reportDt.tableProps}>
            <DataTableColgroup dt={reportDt} />
            <DataTableHead dt={reportDt} />
            <tbody>
              {reportDt.sortedRows.length === 0
                ? <DataTableState dt={reportDt} kind={listQ.isError ? 'error' : reports === undefined ? 'loading' : 'empty'}
                    message={listQ.isError ? undefined : t(isAdmin ? 'ui.ai.y.emptyAdmin' : 'ui.ai.y.empty', lang)} />
                : reportDt.sortedRows.map(r => (
                  <tr key={r.reportId} className={r.reportId === selectedId ? 'row-selected' : undefined}
                    aria-selected={r.reportId === selectedId} {...rowActivation(() => select(r.reportId))}>
                    <DataTableCell dt={reportDt} col="when" row={r} value={tsLong(r.createdAt)} className="mono" />
                    <DataTableCell dt={reportDt} col="window" row={r} value={tf('ui.ai.lastDays', lang, { d: r.days })} />
                    <DataTableCell dt={reportDt} col="state" row={r} value={t(r.state === 'done' ? 'ui.ai.st.done' : 'mlTab.tile.running', lang)} />
                    <DataTableCell dt={reportDt} col="problems" row={r} value={fmtNum(r.summary.problems)} />
                    <DataTableCell dt={reportDt} col="score" row={r} value={r.summary.score == null ? null : scoreText(r.summary.score, lang)} />
                    <DataTableCell dt={reportDt} col="reach" row={r} value={r.summary.reachRate == null ? null : pctText(r.summary.reachRate, lang)} />
                    <DataTableCell dt={reportDt} col="unstable" row={r} value={fmtNum(r.summary.unstable)} />
                    <DataTableCell dt={reportDt} col="mode" row={r} value={`${reportMode(r, lang)} · ${tf('ui.ai.runs', lang, { n: r.repeats })}`} />
                    <DataTableCell dt={reportDt} col="build" row={r} value={r.build || r.gradeBuild ? buildText(r) : null} className="mono" />
                    <DataTableCell dt={reportDt} col="by" row={r} value={r.by || null} />
                  </tr>
                ))}
            </tbody>
          </table>
        </div>

        {selectedId && (
          <>
            <div className="ov-card-h sre-eval-sec">
              <h3>{t('ui.ai.y.items', lang)}</h3>
              <span className="ov-sub">{t('ui.ai.y.itemsSub', lang)}</span>
            </div>
            <div className="table-wrap">
              <table {...itemDt.tableProps}>
                <DataTableColgroup dt={itemDt} />
                <DataTableHead dt={itemDt} />
                <tbody>
                  {itemDt.sortedRows.length === 0
                    ? <DataTableState dt={itemDt} kind={detailQ.isError ? 'error' : items === undefined ? 'loading' : 'empty'}
                        message={t('ui.ai.y.itemsEmpty', lang)} />
                    : itemDt.sortedRows.map(i => (
                      <tr key={i.problemId}>
                        <DataTableCell dt={itemDt} col="problem" row={i}>
                          <Link to={`/problems?problem=${encodeURIComponent(i.problemId)}`} onClick={stopRowClick} className="mono">{i.problemId}</Link>
                        </DataTableCell>
                        <DataTableCell dt={itemDt} col="service" row={i} value={i.service || null} />
                        <DataTableCell dt={itemDt} col="label" row={i} value={`${categoryLabel(i.category, lang)} · ${i.cause}`} title={i.cause} />
                        <DataTableCell dt={itemDt} col="culprit" row={i} value={i.culprit || null} className="mono" />
                        <DataTableCell dt={itemDt} col="runs" row={i}>
                          {i.state === 'skipped'
                            ? <span className="cell-empty" title={i.reason}>{tf('ui.ai.y.skipped', lang, { x: i.reason ?? '' })}</span>
                            : <span className="dt-trunc">{i.runs.map(r => (
                              <Badge key={r.rep} className="sre-eval-hyp" tone={r.grade ? GRADE_TONE[r.grade] : 'neutral'} title={runTitle(r, lang)}>
                                {r.rep}. {runLabel(r, lang)}
                              </Badge>
                            ))}</span>}
                        </DataTableCell>
                        <DataTableCell dt={itemDt} col="mean" row={i} value={i.mean == null ? null : scoreText(i.mean, lang)} />
                        <DataTableCell dt={itemDt} col="spread" row={i} value={i.mean == null ? null : String(i.spread)} />
                        <DataTableCell dt={itemDt} col="reach" row={i} value={reachCell(i.runs)} />
                        <DataTableCell dt={itemDt} col="path" row={i} value={pathCell(i.runs, lang)} title={pathTitle(i.runs, lang)} className="mono" />
                      </tr>
                    ))}
                </tbody>
              </table>
            </div>
            {reports && reports.length > 1 && <ComparePanel key={selectedId} reports={reports} candId={selectedId} />}
          </>
        )}
      </div>
    </div>
  );
}

function StartForm({ enabled, schedule, onStarted }: { enabled: boolean; schedule?: SREReplaySchedule; onStarted: (id: string) => void }) {
  const lang = useLang();
  const qc = useQueryClient();
  const [days, setDays] = useState('30');
  const [repeats, setRepeats] = useState('2');
  const [limit, setLimit] = useState('20');
  const [variant, setVariant] = useState('default');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    setErr(null);
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: keys.sre.all });
    } catch (e) {
      setErr(apiErrorText(e, t('ui.ai.y.fail', lang)));
    } finally {
      setBusy(false);
    }
  };
  const start = () => run(async () => {
    const rep = await api.startSREReplay({ days: Number(days), repeats: Number(repeats), limit: Number(limit),
      variant: variant === 'contextPack' ? { contextPack: true } : variant === 'plain' ? { plain: true }
        : variant === 'noMemory' ? { noMemory: true } : variant === 'noKnown' ? { noKnown: true } : {} });
    onStarted(rep.reportId);
  });
  const weekly = !!schedule?.weekly;
  const toggleWeekly = () => run(() => api.putSREReplaySchedule({ weekly: !weekly, days: Number(days), repeats: Number(repeats) }));
  return (
    <div className="sre-eval-form">
      <Row gap={3} wrap>
        <SelectField label={t('ui.ai.y.labelWindow', lang)} value={days} onChange={e => setDays(e.target.value)}>
          {['7', '30', '90', '180'].map(d => <option key={d} value={d}>{tf('ui.ai.lastDays', lang, { d })}</option>)}
        </SelectField>
        <SelectField label={t('ui.ai.y.f.repeats', lang)} value={repeats} onChange={e => setRepeats(e.target.value)}>
          {['1', '2', '3'].map(n => <option key={n} value={n}>{n}</option>)}
        </SelectField>
        <Field label={t('ui.ai.y.f.limit', lang)} type="number" min={1} max={30} value={limit} onChange={e => setLimit(e.target.value)} />
        <SelectField label={t('ui.ai.y.f.variant', lang)} value={variant} onChange={e => setVariant(e.target.value)}>
          <option value="default">{t('hm.env.src.default', lang)}</option>
          <option value="contextPack">{t('ui.ai.y.o.pack', lang)}</option>
          <option value="plain">{t('ui.ai.y.o.plain', lang)}</option>
          {/* CoSRE Faz E — hafıza ölçümü: aynı pencerede varsayılan + noMemory iki rapor. */}
          <option value="noMemory">{t('ui.ai.y.o.noMemory', lang)}</option>
          {/* v0.10.2477 — köken / etki / onaylı benzer vaka adımlarının ölçümü. */}
          <option value="noKnown">{t('ui.ai.y.o.noKnown', lang)}</option>
        </SelectField>
        <Button variant="primary" size="sm" loading={busy} disabled={busy || !enabled} onClick={() => { void start(); }}
          title={t(enabled ? 'ui.ai.y.f.startTitle' : 'ui.ai.sreOff', lang)}>
          {t('ui.ai.y.f.start', lang)}
        </Button>
        <Button variant="secondary" size="sm" disabled={busy} onClick={() => { void toggleWeekly(); }}
          title={t('ui.ai.y.f.weeklyTitle', lang)}>
          {weekly ? tf('ui.ai.y.f.weeklyOn', lang, { d: String(schedule?.days), r: String(schedule?.repeats) }) : t('ui.ai.y.f.weeklyOff', lang)}
        </Button>
      </Row>
      {err && <p className="field-error" role="alert">{err}</p>}
    </div>
  );
}

/** Sürüm eğilimi: başlatan sürüm başına ortalama puan (Sparkline, 0–100). */
function VersionTrendTile({ reports }: { reports?: SREReplayListItem[] }) {
  const lang = useLang();
  const pts = useMemo(() => versionTrend(reports ?? []), [reports]);
  const first = pts[0];
  const last = pts[pts.length - 1];
  return (
    <StatTile label={t('ui.ai.y.ver.title', lang)}>
      {pts.length >= 2
        ? <Sparkline values={pts.map(p => p.score)} width={140} height={24} domainMax={100}
            title={pts.map(p => tf('ui.ai.y.ver.point', lang, { v: p.build, s: scoreText(p.score, lang), c: p.reports })).join(' · ')} />
        : <span className="mono">{last ? scoreText(last.score, lang) : '—'}</span>}{' '}
      <span className="field-hint">
        {first && last ? (first === last ? last.build : tf('ui.ai.y.ver.span', lang, { a: first.build, b: last.build, c: pts.length })) : t('ui.ai.y.ver.none', lang)}
      </span>
    </StatTile>
  );
}

/** İki raporun karşılaştırması: aday = seçili rapor, taban = seçilen (varsayılan bir önceki). */
function ComparePanel({ reports, candId }: { reports: SREReplayListItem[]; candId: string }) {
  const lang = useLang();
  const cols = useMemo(() => compareCols(lang), [lang]);
  const [base, setBase] = useState(() => defaultBase(reports, candId));
  const q = useSREReplayCompare(base, candId);
  const c = q.data;
  const rows = c?.items;
  const dt = useDataTable<SREReplayCompareItem>({ storageKey: 'ai-sre-replay-compare', columns: cols, rows: rows ?? [] });
  const others = reports.filter(r => r.reportId !== candId);
  return (
    <>
      <div className="ov-card-h sre-eval-sec">
        <h3>{t('exploreP.cmp.label', lang)}</h3>
        <span className="ov-sub">{t('ui.ai.y.c.sub', lang)}</span>
      </div>
      <Row gap={3} wrap>
        <SelectField label={t('ui.ai.y.c.base', lang)} value={base} onChange={e => setBase(e.target.value)}>
          <option value="">{t('ui.ai.y.c.pick', lang)}</option>
          {others.map(r => <option key={r.reportId} value={r.reportId}>{tsLong(r.createdAt)} · {buildText(r)} · {reportMode(r, lang)}</option>)}
        </SelectField>
      </Row>
      {c && (
        <div className="stat-grid">
          <StatTile label={t('ui.ai.y.c.score', lang)} tone={c.scoreDelta != null && c.scoreDelta < 0 ? 'warn' : undefined}>
            <span className="mono">{deltaText(c.scoreDelta, false, lang)}</span>{' '}
            <span className="field-hint">{scoreText(c.base.summary.score, lang)} → {scoreText(c.cand.summary.score, lang)}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.c.reach', lang)}>
            <span className="mono">{deltaText(c.reachDelta, true, lang)}</span>{' '}
            <span className="field-hint">{pctText(c.base.summary.reachRate, lang)} → {pctText(c.cand.summary.reachRate, lang)}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.c.dist', lang)}>
            <span className="dt-trunc">{GRADE_ORDER.map(g => (
              <Badge key={g} tone={GRADE_TONE[g]} className="sre-eval-hyp">{gradeLabel(g, lang)} {deltaText(c.distDelta[g] ?? 0, false, lang)}</Badge>
            ))}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.c.verdict', lang)} tone={c.regressed > 0 ? 'warn' : undefined}>
            <span className="mono">{tf('ui.ai.y.c.verdictLine', lang, { a: c.improved, b: c.regressed, c: c.same })}</span>{' '}
            <span className="field-hint">{tf('ui.ai.y.c.verdictHint', lang, { a: c.ungraded, b: c.onlyBase, c: c.onlyCand })}</span>
          </StatTile>
          <StatTile label={t('ui.ai.y.c.path', lang)}>
            <span className="mono">{tf('ui.ai.y.path', lang, { a: deltaText(c.medToolCallsDelta, false, lang), b: deltaText(c.medRoundsDelta, false, lang), c: deltaText(c.medWastedDelta, false, lang) })}</span>{' '}
            <span className="field-hint">{tf('ui.ai.y.c.pathHint', lang, { x: deltaText(c.capHitsDelta, false, lang), a: buildText(c.base), b: buildText(c.cand) })}</span>
          </StatTile>
        </div>
      )}
      {base && (
        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {dt.sortedRows.length === 0
                ? <DataTableState dt={dt} kind={q.isError ? 'error' : rows === undefined ? 'loading' : 'empty'} message={t('ui.ai.y.c.empty', lang)} />
                : dt.sortedRows.map(i => (
                  <tr key={i.problemId}>
                    <DataTableCell dt={dt} col="problem" row={i}>
                      <Link to={`/problems?problem=${encodeURIComponent(i.problemId)}`} onClick={stopRowClick} className="mono">{i.problemId}</Link>
                    </DataTableCell>
                    <DataTableCell dt={dt} col="service" row={i} value={i.service || null} title={i.cause} />
                    <DataTableCell dt={dt} col="verdict" row={i}>
                      <Badge tone={VERDICT_TONE[i.verdict]}>{verdictLabel(i.verdict, lang)}</Badge>
                    </DataTableCell>
                    <DataTableCell dt={dt} col="base" row={i} value={i.baseMean == null ? null : scoreText(i.baseMean, lang)} />
                    <DataTableCell dt={dt} col="cand" row={i} value={i.candMean == null ? null : scoreText(i.candMean, lang)} />
                    <DataTableCell dt={dt} col="delta" row={i} value={i.delta == null ? null : deltaText(i.delta, false, lang)} />
                    <DataTableCell dt={dt} col="grades" row={i}
                      value={`${i.baseGrades.map(g => gradeLabel(g, lang)).join(', ') || '—'} → ${i.candGrades.map(g => gradeLabel(g, lang)).join(', ') || '—'}`} />
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}
