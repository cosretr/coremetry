// CosreQualityPanel — CoSRE öğrenme Faz 2: haftanın en kötü 20 cevabı ve en
// kötü tool'ları (gece puanı, GET /api/ai/quality). Kullanıcı 👍/👎'si seyrek;
// puan çoğunlukla örtük sinyallerden (yeniden sorma, iptal, kanıtsız cevap,
// tool hatası / kopya, kanıt açma, probleme not, problem çözülmesi) gelir.
// Sunucu LIMIT 20: kayıt listesi, useDataTable; initialSort yok (sunucu sırası).
import { useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { Button } from '@/components/ui';
import { tsLong, fmtNum } from '@/lib/utils';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import type { CosrePrefixStats, CosreWorstAnswer, CosreWorstTool } from '@/lib/types';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, type ColumnDef, type DataTableStateProps } from '@/components/ui/DataTable';
import { reasonLabel, reasonIsPositive, pct, scoreTone, prefixStatsLine } from './cosreQualityView';

const answerCols = (lang: Lang): ColumnDef<CosreWorstAnswer>[] => [
  { id: 'score',    label: t('rcp.rollouts.score', lang),     sortValue: r => r.score, numeric: true, width: 70, tone: r => scoreTone(r.score) },
  { id: 'question', label: t('aiObs.gapCol.question', lang),     sortValue: r => r.question, naturalDir: 'asc', flex: true },
  { id: 'reasons',  label: t('anomalies.col.signals', lang), sortValue: r => r.reasons.join(','), naturalDir: 'asc', width: 260 },
  { id: 'tier',     label: t('loopH.f.tier', lang),   sortValue: r => r.tier, naturalDir: 'asc', width: 90, keepWidth: true, tone: () => 'faint' },
  { id: 'tools',    label: t('ui.ai.q.col.tools', lang), sortValue: r => r.tools.length, numeric: true, width: 80 },
  { id: 'when',     label: t('aiObs.negCol.when', lang), sortValue: r => r.createdAt, width: 165, keepWidth: true, tone: () => 'faint' },
  { id: 'who',      label: t('aiObs.gapCol.who', lang),      sortValue: r => r.userEmail ?? '', naturalDir: 'asc', width: 175, tone: () => 'faint' },
];

const toolCols = (lang: Lang): ColumnDef<CosreWorstTool>[] => [
  { id: 'tool',     label: 'Tool',            sortValue: r => r.tool, naturalDir: 'asc', flex: true, mono: true },
  { id: 'score',    label: t('rcp.rollouts.score', lang),            sortValue: r => r.score, numeric: true, width: 80, tone: r => scoreTone(r.score) },
  { id: 'calls',    label: t('aiObs.bd.calls', lang),           sortValue: r => r.calls, numeric: true, width: 80 },
  // v0.10.2201 — yürütülmeyen çağrılar (tekrar / kapsam / şema reddi) ayrı; başarı paydasında yok.
  { id: 'skipped',  label: t('ui.ai.q.col.skipped', lang),         sortValue: r => r.skipped ?? 0, numeric: true, width: 80, tone: () => 'faint' },
  { id: 'success',  label: t('ui.ai.q.col.success', lang),          sortValue: r => r.successRate, numeric: true, width: 80, tone: r => (r.successRate < 0.9 ? 'warn' : undefined) },
  { id: 'rephrase', label: t('ui.ai.q.col.rephrase', lang), sortValue: r => r.rephraseRate, numeric: true, width: 170, tone: r => (r.rephraseRate > 0.3 ? 'warn' : undefined) },
  { id: 'avg',      label: t('aiObs.bd.avgMs', lang),         sortValue: r => r.avgMs, numeric: true, width: 90 },
  { id: 'p95',      label: 'p95 ms',          sortValue: r => r.p95Ms, numeric: true, width: 90 },
];

export function CosreQualityPanel() {
  const lang = useLang();
  const aCols = useMemo(() => answerCols(lang), [lang]);
  const tCols = useMemo(() => toolCols(lang), [lang]);
  const [answers, setAnswers] = useState<CosreWorstAnswer[] | null | undefined>(undefined);
  const [tools, setTools] = useState<CosreWorstTool[] | null | undefined>(undefined);
  const [prefix, setPrefix] = useState<CosrePrefixStats | undefined>(undefined); // v0.10.1637
  useEffect(() => {
    let cancelled = false;
    api.cosreQuality(7)
      .then(r => { if (!cancelled) { setAnswers(r.answers); setTools(r.tools); setPrefix(r.prefix); } })
      .catch(() => { if (!cancelled) { setAnswers(null); setTools(null); } });
    return () => { cancelled = true; };
  }, []);
  const aDt = useDataTable<CosreWorstAnswer>({ storageKey: 'ai-cosre-worst-answers', columns: aCols, rows: answers ?? [] });
  const tDt = useDataTable<CosreWorstTool>({ storageKey: 'ai-cosre-worst-tools', columns: tCols, rows: tools ?? [] });
  const aState: Omit<DataTableStateProps<CosreWorstAnswer>, 'dt'> =
    answers === undefined ? { kind: 'loading' }
    : answers === null ? { kind: 'error' }
    : { kind: 'empty', message: t('ui.ai.q.empty', lang) };
  const tState: Omit<DataTableStateProps<CosreWorstTool>, 'dt'> =
    tools === undefined ? { kind: 'loading' }
    : tools === null ? { kind: 'error' }
    : { kind: 'empty', message: t('ui.ai.q.toolsEmpty', lang) };
  return (
    <div className="card" style={{ marginTop: 16 }}>
      <div className="ov-card-h">
        <h3>{t('ui.ai.q.title', lang)}</h3>
        <span className="ov-sub">{t('ui.ai.q.sub', lang)}</span>
        {answers && answers.length > 0 && (
          <Button variant="secondary" size="sm" style={{ marginLeft: 'auto' }}
            onClick={() => { api.cosreQualityEvalset(7).catch(() => { /* hata: indirme olmaz, sayfa bozulmaz */ }); }}
            title={t('ui.ai.q.exportTitle', lang)}>
            ↓ Evalset (JSON)
          </Button>
        )}
      </div>
      <div className="ov-card-b">
        <div className="table-wrap">
          <table {...aDt.tableProps}>
            <DataTableColgroup dt={aDt} />
            <DataTableHead dt={aDt} />
            <tbody>
              {aDt.sortedRows.length === 0 ? <DataTableState dt={aDt} {...aState} /> : aDt.sortedRows.map(r => (
                <tr key={r.exchangeId}>
                  <DataTableCell dt={aDt} col="score" row={r} value={pct(r.score, lang)} />
                  <DataTableCell dt={aDt} col="question" row={r} value={r.question || null}
                    title={r.answer ? tf('aiObs.neg.answerTitle', lang, { text: r.answer }) : undefined} />
                  <DataTableCell dt={aDt} col="reasons" row={r}>
                    {r.reasons.length === 0 ? '—' : r.reasons.map(k => (
                      <span key={k} className={`badge ${reasonIsPositive(k) ? 'b-ok' : 'b-err'}`} style={{ marginRight: 4 }}>{reasonLabel(k, lang)}</span>
                    ))}
                  </DataTableCell>
                  <DataTableCell dt={aDt} col="tier" row={r} value={r.tier || null} />
                  <DataTableCell dt={aDt} col="tools" row={r} value={fmtNum(r.tools.length)}
                    title={r.tools.length ? r.tools.join(', ') : undefined} />
                  <DataTableCell dt={aDt} col="when" row={r} value={tsLong(Date.parse(r.createdAt) * 1e6)} className="mono" />
                  <DataTableCell dt={aDt} col="who" row={r} value={r.userEmail || null} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
      {tools !== undefined && tools !== null && ( /* v0.10.1637 — tek satır; yükleme/hata tablo durumlarında */
        <div className="ov-card-b ov-sub"
          title={t('ui.ai.prefix.title', lang)}>
          {prefixStatsLine(prefix, lang)}
        </div>
      )}
      <div className="ov-card-h" style={{ marginTop: 12 }}>
        <h3>{t('ui.ai.q.toolsTitle', lang)}</h3>
        <span className="ov-sub">{t('ui.ai.q.toolsSub', lang)}</span>
      </div>
      <div className="ov-card-b">
        <div className="table-wrap">
          <table {...tDt.tableProps}>
            <DataTableColgroup dt={tDt} />
            <DataTableHead dt={tDt} />
            <tbody>
              {tDt.sortedRows.length === 0 ? <DataTableState dt={tDt} {...tState} /> : tDt.sortedRows.map(r => (
                <tr key={r.tool}>
                  <DataTableCell dt={tDt} col="tool" row={r} value={r.tool} />
                  <DataTableCell dt={tDt} col="score" row={r} value={pct(r.score, lang)} />
                  <DataTableCell dt={tDt} col="calls" row={r} value={fmtNum(r.calls)} />
                  <DataTableCell dt={tDt} col="skipped" row={r} value={fmtNum(r.skipped ?? 0)} />
                  <DataTableCell dt={tDt} col="success" row={r} value={pct(r.successRate, lang)} />
                  <DataTableCell dt={tDt} col="rephrase" row={r} value={pct(r.rephraseRate, lang)} />
                  <DataTableCell dt={tDt} col="avg" row={r} value={fmtNum(Math.round(r.avgMs))} />
                  <DataTableCell dt={tDt} col="p95" row={r} value={fmtNum(r.p95Ms)} />
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
