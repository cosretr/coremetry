// SREEvalCompare — v0.10.1450 — AI SRE program 2a: seçili koşu bir yeniden
// koşuysa (rerunOf) taban ↔ bu koşu karşılaştırması (/ai › SREEvalPanel).
//
//   - Manşet satırı: "bağımsız" vakalar (onaylayan CoSRE önerisini aynen
//     kabul ETMEDİ — operatör kararı 2); ikinci satır tüm vakalar (kontrol:
//     deterministik yol aynı → Δ ≈ 0 beklenir, Δ ≠ 0 veri kayması / gerileme).
//   - Kalibrasyon: depolanan skor + kapsamdan deterministik sonuç; maliyet
//     (tekrar LLM'siz); uyum (top-1 türü / sonuç aynı mı).
//   - Vaka çifti tablosu (useDataTable, ≤50 satır); satır problemi açar.
// Hesap Go'da (sre.CompareEvalRuns); burada yalnız biçim. Kendi yoklaması yok.
import { apiErrorText } from '@/lib/apiErrorText';
import { useMemo } from 'react';
import { fmtNum } from '@/lib/utils';
import { Link } from 'react-router';
import { Badge, StatTile } from '@/components/ui';
import { stopRowClick } from '@/lib/a11y';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { useSREEvalCompare } from '@/lib/queries/sreEval';
import type { SREEvalCompareBlock, SREEvalPackSide, SREEvalPair, SREEvalPairSide } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTable } from '@/components/ui/DataTable';
import { categoryLabel, compareNote, coveragePct, detOutcomeText, evalDelta, evalDuration, evalPct, hitLabel, hypKindLabel, ratioText } from './sreEvalView';

// v0.10.1494 — paketli tarafın özeti: ort./en çok token, kırpılan vaka, okuyucu kapsamı.
function packSideText(s: SREEvalPackSide, lang: Lang): string {
  if (s.cases === 0) return t('ui.ai.c.packNone', lang);
  return tf('ui.ai.c.pack', lang, {
    c: s.cases, a: s.avgTokens == null ? '—' : fmtNum(s.avgTokens), m: s.maxTokens == null ? '—' : fmtNum(s.maxTokens), t: s.trimmedCases, d: s.readerData, e: s.readerNoData, f: s.readerFailed,
  });
}

const HIT_TONE = { top1: 'success', top3: 'info', miss: 'warning', unscored: 'neutral' } as const;
const hitRank = (s: SREEvalPairSide) => (s.hit === 'top1' ? 3 : s.hit === 'top3' ? 2 : s.hit === 'miss' ? 1 : 0);

const pairCols = (lang: Lang): ColumnDef<SREEvalPair>[] => [
  { id: 'problem',  label: 'Problem',  sortValue: p => p.displayId || p.problemId, naturalDir: 'asc', width: 110, minWidth: 90, priority: 1 },
  { id: 'service',  label: t('extd.col.service', lang),   sortValue: p => p.service, naturalDir: 'asc', width: 150, minWidth: 100, priority: 2 },
  { id: 'expected', label: t('mlRecord.card.expected', lang), sortValue: p => p.category, naturalDir: 'asc', width: 115, minWidth: 90, priority: 1 },
  { id: 'base',     label: t('ui.ai.c.col.base', lang), sortValue: p => hitRank(p.base), flex: true, minWidth: 170, priority: 1 },
  { id: 'cand',     label: t('ui.ai.c.col.cand', lang), sortValue: p => hitRank(p.cand), flex: true, minWidth: 170, priority: 1 },
  { id: 'outcome',  label: t('ui.ai.c.col.outcome', lang), sortValue: p => p.cand.detOutcome?.value ?? '', naturalDir: 'asc', width: 210, minWidth: 150, priority: 2 },
  { id: 'cause',    label: t('ui.ai.e.col.cause', lang), sortValue: p => p.finalCause, naturalDir: 'asc', width: 200, minWidth: 130, priority: 3 },
  { id: 'flags',    label: t('ro.col.note', lang), sortValue: p => (p.coverageDrift ? 2 : 0) + (p.acceptedSuggestion ? 1 : 0), width: 150, minWidth: 110, priority: 2 },
];

function BlockTiles({ title, b, hint }: { title: string; b: SREEvalCompareBlock; hint: string }) {
  const lang = useLang();
  const row = (label: string, base: number | null, cand: number | null, d: number | null, n: string, pct = evalPct) => (
    <StatTile label={`${title} · ${label}`}>
      <span className="mono">{pct(base, lang)} → {pct(cand, lang)}</span>{' '}
      <span className={d ? 'field-hint' : 'field-hint cell-empty'}>Δ {evalDelta(d, pct === evalPct ? 100 : 1, lang)} · {n}</span>
    </StatTile>
  );
  return (
    <div className="stat-grid" title={hint}>
      {row('Top-1', b.base.top1Acc, b.cand.top1Acc, b.deltaTop1, `${b.base.top1Hits}/${b.base.scored} → ${b.cand.top1Hits}/${b.cand.scored}`)}
      {row('Top-3', b.base.top3Acc, b.cand.top3Acc, b.deltaTop3, `${b.base.top3Hits}/${b.base.scored} → ${b.cand.top3Hits}/${b.cand.scored}`)}
      {row(t('pg.col.entity', lang), b.base.entityAcc, b.cand.entityAcc, b.deltaEntity, `${b.base.entityHits}/${b.base.entityScored} → ${b.cand.entityHits}/${b.cand.entityScored}`)}
      {row(t('ui.ai.e.coverage', lang), b.base.coveragePct, b.cand.coveragePct, b.deltaCoverage, tf('ui.ai.cases', lang, { n: b.cases }), coveragePct)}
    </div>
  );
}

function SideCell({ s, expected }: { s: SREEvalPairSide; expected: string }) {
  const lang = useLang();
  if (!s.top1) return <span className="cell-empty">{hitLabel(s.hit, lang)}</span>;
  return (
    <span className="dt-trunc">
      <Badge tone={s.top1.category === expected ? 'success' : 'neutral'} title={tf('ui.ai.e.scoreTitle', lang, { x: categoryLabel(s.top1.category, lang), s: s.top1.score.toFixed(2) })}>
        {hypKindLabel(s.top1.kind, lang)}
      </Badge>{' '}
      <Badge tone={HIT_TONE[s.hit]}>{hitLabel(s.hit, lang)}</Badge>
    </span>
  );
}

function PairRow({ p, dt }: { p: SREEvalPair; dt: DataTable<SREEvalPair> }) {
  const lang = useLang();
  return (
    <tr>
      <DataTableCell dt={dt} col="problem" row={p}>
        <Link to={`/problems?problem=${encodeURIComponent(p.problemId)}`} onClick={stopRowClick} className="mono">{p.displayId || p.problemId}</Link>
      </DataTableCell>
      <DataTableCell dt={dt} col="service" row={p} value={p.service || null} />
      <DataTableCell dt={dt} col="expected" row={p} value={categoryLabel(p.category, lang)} />
      <DataTableCell dt={dt} col="base" row={p}><SideCell s={p.base} expected={p.category} /></DataTableCell>
      <DataTableCell dt={dt} col="cand" row={p}><SideCell s={p.cand} expected={p.category} /></DataTableCell>
      <DataTableCell dt={dt} col="outcome" row={p} value={`${detOutcomeText(p.base.detOutcome, lang)} → ${detOutcomeText(p.cand.detOutcome, lang)}`} />
      <DataTableCell dt={dt} col="cause" row={p} value={p.finalCause || null} title={p.finalCause || undefined} />
      <DataTableCell dt={dt} col="flags" row={p}>
        {p.coverageDrift && <Badge tone="warning" title={t('ui.ai.c.driftTitle', lang)}>{t('ui.ai.c.drift', lang)}</Badge>}{' '}
        {p.acceptedSuggestion && <Badge tone="neutral" title={t('ui.ai.c.asIsTitle', lang)}>{t('ui.ai.c.asIs', lang)}</Badge>}
      </DataTableCell>
    </tr>
  );
}

export function SREEvalCompare({ base, cand }: { base: string; cand: string }) {
  const lang = useLang();
  const cols = useMemo(() => pairCols(lang), [lang]);
  const q = useSREEvalCompare(base, cand);
  const c = q.data;
  const dt = useDataTable<SREEvalPair>({ storageKey: 'ai-sre-eval-compare', columns: cols, rows: c?.pairs ?? [] });
  const cb = c?.calibration.base;
  const cc = c?.calibration.cand;
  return (
    <>
      <div className="ov-card-h sre-eval-sec">
        <h3>{t('ui.ai.c.title', lang)}</h3>
        <span className="ov-sub">{compareNote(c, lang)}</span>
      </div>
      {q.isError && <p className="field-error" role="alert">{apiErrorText(q.error, t('ui.ai.c.fail', lang))}</p>}
      {c && (
        <>
          <BlockTiles title={t(c.independentKnown ? 'ui.ai.c.indep' : 'ui.ai.c.indepUnknown', lang)} b={c.independent}
            hint={t('ui.ai.c.indepHint', lang)} />
          <BlockTiles title={t('ui.ai.c.control', lang)} b={c.control} hint={t('ui.ai.c.controlHint', lang)} />
          <div className="stat-grid">
            <StatTile label={t('ui.ai.c.precise', lang)}>
              <span className="mono">{ratioText(cb?.confirmedPrecision, lang)} → {ratioText(cc?.confirmedPrecision, lang)}</span>
            </StatTile>
            <StatTile label={t('ui.ai.c.abstain', lang)}>
              <span className="mono">{ratioText(cb?.abstainOnMiss, lang)} → {ratioText(cc?.abstainOnMiss, lang)}</span>
            </StatTile>
            <StatTile label={t('ui.ai.c.confWrong', lang)} tone={(cc?.confidentWrong ?? 0) > 0 ? 'warn' : undefined}>
              <span className="mono">{cb?.confidentWrong ?? 0} → {cc?.confidentWrong ?? 0}</span>
            </StatTile>
            <StatTile label={t('aiObs.col.cost', lang)}>
              <span className="mono">{c.cost.cand.llmFree ? 'LLM 0' : `LLM ${c.cost.cand.llmCalls}`}</span>{' '}
              <span className="field-hint">{tf('ui.ai.c.costHint', lang, { x: c.cost.cand.replayed, a: evalDuration(c.cost.base.wallMs, lang), b: evalDuration(c.cost.cand.wallMs, lang) })}</span>
            </StatTile>
            {c.pack && (c.pack.base.on || c.pack.cand.on) && (
              <StatTile label={t('ui.ai.c.packTile', lang)}>
                <span className="mono">{t(c.pack.base.on ? 'aiGeneralQ.on' : 'aiGeneralQ.off', lang)} → {t(c.pack.cand.on ? 'aiGeneralQ.on' : 'aiGeneralQ.off', lang)}</span>{' '}
                <span className="field-hint">
                  {packSideText(c.pack.cand.on ? c.pack.cand : c.pack.base, lang)}
                </span>
              </StatTile>
            )}
            <StatTile label={t('ui.ai.c.agree', lang)}>
              <span className="mono">{ratioText(c.agreement.top1Same, lang)} · {ratioText(c.agreement.detOutcomeSame, lang)}</span>{' '}
              <span className="field-hint">{c.driftCases.length ? tf('ui.ai.c.driftCases', lang, { x: c.driftCases.length }) : t('ui.ai.c.noDrift', lang)}</span>
            </StatTile>
          </div>
        </>
      )}
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0
              ? <DataTableState dt={dt} {...(q.isError ? { kind: 'error' as const } : c === undefined ? { kind: 'loading' as const } : { kind: 'empty' as const, message: t('ui.ai.c.empty', lang) })} />
              : dt.sortedRows.map(p => <PairRow key={p.caseId || p.problemId} p={p} dt={dt} />)}
          </tbody>
        </table>
      </div>
    </>
  );
}
