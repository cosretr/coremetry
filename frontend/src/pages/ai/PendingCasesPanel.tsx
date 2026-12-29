// PendingCasesPanel — v0.10.1475 — /ai "Onay bekleyen vakalar". AI SRE
// doğruluk ölçümü (SREEvalPanel) yalnız insan ONAYLI vakaları okur; taslaklar
// Problem sayfalarında tek tek bekliyordu. Bu panel taslakları tek listede
// verir; satır açılımı Problem kartının AYNI formu (IncidentCaseCard
// ConfirmForm — çatal yok) ve AYNI onay ucu (POST /api/cases/{id}/confirm,
// audit orada).
//
//   - Sayaç: onaylı / taslak (problem vakaları — eval yalnız onları sayar),
//     bağımsız onay sayısı, ≥N eşiği ipucu.
//   - Tablo: DataTable, sunucu-sayfalı → resize-only (tablo standardı).
//   - Akış: Onayla → satır düşer, sıradaki açılır; "Atla" yalnız bu oturumda
//     geçer (sunucuya hiçbir şey yazılmaz). Gürültü = formdaki kategori,
//     yine Onayla ister. Hiçbir şey otomatik onaylanmaz; 👍/👎 bu panele girmez.
//   - Viewer satırı açar, öneriyi salt-okunur görür.
import { Fragment, useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { useAuth } from '@/components/AuthProvider';
import { Button, DisclosureButton, SegmentedControl, SelectField, StatTile } from '@/components/ui';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef } from '@/components/ui/DataTable';
import { usePendingCases } from '@/lib/queries/cases';
import { keys } from '@/lib/queries/keys';
import { tsCompact, tsLong } from '@/lib/utils';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import type { IncidentCase, PendingCaseSource } from '@/lib/types';
import { CaseSignals, ConfirmForm } from '@/features/anomalies/IncidentCaseCard';
import { caseHref } from '@/features/anomalies/incidentCaseView';
import { evalReadinessHint, isoToNs, nextCaseId, pendingCounterText, suggestionSourceLabel } from './pendingCasesView';

const PAGE_SIZE = 25;
const DAY_RUNGS = [7, 30, 90, 180, 365];

const caseCols = (lang: Lang): ColumnDef<IncidentCase>[] => [
  { id: 'ref',       label: t('aiObs.source', lang),       width: 150, minWidth: 120, priority: 1 },
  { id: 'service',   label: t('extd.col.service', lang),       width: 150, minWidth: 110, priority: 1 },
  { id: 'title',     label: t('runbookP.f.title', lang),       width: 220, minWidth: 140, priority: 2 },
  { id: 'suggested', label: t('ui.ai.p.col.suggested', lang), flex: true, minWidth: 220, priority: 1 },
  { id: 'from',      label: t('ui.ai.p.col.from', lang), width: 110, minWidth: 90, priority: 3 },
  { id: 'opened',    label: t('ui.ai.p.col.opened', lang),       width: 130, minWidth: 110, priority: 3 },
  { id: 'closed',    label: t('inbox.col.closedAt', lang),      width: 130, minWidth: 110, priority: 3 },
  { id: 'actions',   label: '',             width: 80, minWidth: 70, priority: 1 },
];

export function PendingCasesPanel() {
  const lang = useLang();
  const cols = useMemo(() => caseCols(lang), [lang]);
  const { user } = useAuth();
  const isEditor = user?.role === 'admin' || user?.role === 'editor';
  const qc = useQueryClient();
  const [source, setSource] = useState<PendingCaseSource>('problem');
  const [days, setDays] = useState(90);
  const [page, setPage] = useState(0);
  const [open, setOpen] = useState<string | null>(null);
  const [skipped, setSkipped] = useState<ReadonlySet<string>>(() => new Set());
  const [done, setDone] = useState<ReadonlySet<string>>(() => new Set());

  const q = usePendingCases({ source, days, offset: page * PAGE_SIZE, limit: PAGE_SIZE });
  const data = q.data;
  // Onaylanan satır sunucu cevabı tazelenene dek de görünmesin.
  const rows = (data?.items ?? []).filter(c => !done.has(c.caseId));
  const hasMore = !!data && data.offset + data.items.length < data.total;
  const dt = useDataTable<IncidentCase>({
    storageKey: 'ai-pending-cases', columns: cols, rows,
    server: { page, pageSize: PAGE_SIZE, hasMore, onPage: setPage },
  });
  const locked = q.isPlaceholderData; // önceki süzgecin satırı onaylanmasın

  const resetPaging = () => { setPage(0); setOpen(null); };
  const advance = (from: string, skip: ReadonlySet<string>) => setOpen(nextCaseId(rows, from, skip));
  const onConfirmed = (c: IncidentCase) => {
    const nextDone = new Set(done).add(c.caseId);
    setDone(nextDone);
    advance(c.caseId, new Set([...skipped, ...nextDone]));
    void qc.invalidateQueries({ queryKey: keys.cases.all });
  };
  const skip = (id: string) => {
    const next = new Set(skipped).add(id);
    setSkipped(next);
    advance(id, new Set([...next, ...done]));
  };

  const counts = data?.counts;
  const ready = counts ? evalReadinessHint(counts, data.evalMinConfirmed, lang) : null;
  const [helpBefore, helpAfter] = t('ui.ai.p.help', lang).split('{b}');

  return (
    <div className="card sre-eval" data-testid="pending-cases">
      <div className="ov-card-h">
        <h3>{t('ui.ai.p.title', lang)}</h3>
        <span className="ov-sub">{t('ui.ai.p.sub', lang)}</span>
      </div>
      <div className="ov-card-b">
        <div className="stat-grid">
          <StatTile label={t('ui.ai.p.problems', lang)} tone={ready && !ready.ready ? 'warn' : undefined}>
            <span className="mono" data-testid="pending-counter">{counts ? pendingCounterText(counts, lang) : '—'}</span>{' '}
            <span className="field-hint">{counts ? tf('ui.ai.p.problemsHint', lang, { d: data.days, a: counts.confirmedException, b: counts.draftException }) : ''}</span>
          </StatTile>
          <StatTile label={t('ui.ai.p.indep', lang)}>
            <span className="mono">{counts ? `${counts.independentProblem}${counts.independentCapped ? '+' : ''}` : '—'}</span>{' '}
            <span className="field-hint">{t('ui.ai.p.indepHint', lang)}</span>
          </StatTile>
        </div>
        {ready && <p className="field-hint" data-testid="pending-eval-hint">{ready.text}.</p>}
        <p className="field-hint">
          {helpBefore}<b>{t('ui.ai.p.helpB', lang)}</b>{helpAfter}
          {!isEditor && ` ${t('ui.ai.p.readonly', lang)}`}
        </p>

        <div className="pending-cases-counter">
          <SegmentedControl aria-label={t('ui.ai.p.sourceAria', lang)} value={source} size="sm"
            onChange={v => { setSource(v); resetPaging(); }}
            options={[{ value: 'problem', label: 'Problem' }, { value: 'exception', label: 'Exception' }, { value: 'all', label: t('search.status.all', lang) }]} />
          <SelectField label={t('ui.ai.p.window', lang)} value={String(days)} onChange={e => { setDays(Number(e.target.value)); resetPaging(); }}>
            {DAY_RUNGS.map(d => <option key={d} value={d}>{tf('ui.ai.lastDays', lang, { d })}</option>)}
          </SelectField>
          <span className="field-hint">
            {data ? `${tf('ui.ai.p.count', lang, { n: data.total })}${data.total > PAGE_SIZE ? ` · ${data.offset + 1}–${Math.min(data.total, data.offset + PAGE_SIZE)}` : ''}` : ''}
          </span>
        </div>

        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {rows.length === 0
                ? <DataTableState dt={dt} {...(q.isError ? { kind: 'error' as const, message: t('ui.ai.p.error', lang), onRetry: () => { void q.refetch(); } }
                  : data === undefined ? { kind: 'loading' as const }
                  : { kind: 'empty' as const, message: t('ui.ai.p.empty', lang) })} />
                : rows.map(c => {
                  const expanded = open === c.caseId;
                  const opened = isoToNs(c.openedAt);
                  const closed = isoToNs(c.closedAt);
                  return (
                    <Fragment key={c.caseId}>
                      <tr className={skipped.has(c.caseId) ? 'pending-cases-skipped' : undefined} data-testid="pending-case-row">
                        <DataTableCell dt={dt} col="ref" row={c} title={c.sourceId}>
                          <DisclosureButton expanded={expanded} aria-label={tf('ui.ai.p.formAria', lang, { x: c.title || c.caseId })}
                            onClick={() => setOpen(expanded ? null : c.caseId)} style={{ marginRight: 4 }} />
                          <Link to={caseHref(c)} className="mono">{c.source === 'exception' ? 'Exception' : 'Problem'} {c.sourceId.slice(0, 10)}</Link>
                        </DataTableCell>
                        <DataTableCell dt={dt} col="service" row={c} value={c.service || null} />
                        <DataTableCell dt={dt} col="title" row={c} value={c.title || null} title={c.title || undefined} />
                        <DataTableCell dt={dt} col="suggested" row={c} value={c.suggestedCause || null} title={c.suggestedCause || undefined} />
                        <DataTableCell dt={dt} col="from" row={c} value={suggestionSourceLabel(c.suggestedSource, lang)} />
                        <DataTableCell dt={dt} col="opened" row={c} value={tsCompact(opened)} title={tsLong(opened)} className="mono" />
                        <DataTableCell dt={dt} col="closed" row={c} value={tsCompact(closed)} title={tsLong(closed)} className="mono" />
                        <DataTableCell dt={dt} col="actions" row={c}>
                          {isEditor && !skipped.has(c.caseId)
                            ? <Button variant="ghost" size="sm" onClick={() => skip(c.caseId)} title={t('ui.ai.p.skipTitle', lang)}>{t('ui.ai.p.skip', lang)}</Button>
                            : <span className="cell-empty">{skipped.has(c.caseId) ? t('inv.state.skipped', lang) : ''}</span>}
                        </DataTableCell>
                      </tr>
                      {expanded && (
                        <tr data-testid="pending-case-form">
                          <td colSpan={dt.shownColumns.length} className="pending-cases-form">
                            <CaseSignals c={c} />
                            {locked
                              ? <p className="field-hint">{t('ui.ai.p.refreshing', lang)}</p>
                              : <ConfirmForm c={c} categories={data?.categories ?? []} onConfirmed={onConfirmed} />}
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
            </tbody>
          </table>
        </div>
        {(page > 0 || hasMore) && (
          <div style={{ display: 'flex', gap: 8, marginTop: 6 }}>
            <Button variant="secondary" size="sm" disabled={page === 0} onClick={() => { setPage(p => Math.max(0, p - 1)); setOpen(null); }}>{t('coverage.prev', lang)}</Button>
            <Button variant="secondary" size="sm" disabled={!hasMore} onClick={() => { setPage(p => p + 1); setOpen(null); }}>{t('coverage.next', lang)}</Button>
          </div>
        )}
      </div>
    </div>
  );
}
