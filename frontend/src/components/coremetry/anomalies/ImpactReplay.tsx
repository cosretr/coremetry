// ImpactReplay — v0.10.2392: etki kuralı geri oynatma (GET /api/ml/impact-replay,
// api/ml_impact_replay.go). Anomalies › ML › Teknik detay içinde, Davis ↔ ML
// karşılaştırmasının yanında kapalı bölüm; YALNIZ admin (operatör aracı,
// MLTab kapıyı tutar) ve tembel parça (bundle). Seçim (gün, dedektör) +
// "Oynat" düğmesi: istek yalnız düğmeyle, yoklama yok. Admin ekranı:
// çevrilmez (proje kuralı). Yaklaşıklık uyarısı her zaman görünür.
import { useMemo, useState } from 'react';
import { DataTable } from '@/components/coremetry/DataTable';
import type { ColumnDef } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Button } from '@/components/shadcn/button';
import { Empty, Spinner } from '@/components/Spinner';
import { useImpactReplay } from '@/lib/queries';
import type { ImpactReplayDetector, ImpactReplayEpisode, ImpactReplayResult } from '@/lib/types';
import { fmtDateTime, fmtDurShort } from '@/lib/utils';
import { SearchX } from 'lucide-react';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { currentLang, t, tf, useLang, type Lang } from '@/lib/i18n';

type Days = '1' | '3' | '7' | '14';
const DAYS: readonly Days[] = ['1', '3', '7', '14'];
const DET_KEYS: { value: ImpactReplayDetector; key: string }[] = [
  { value: 'failure_rate', key: 'aiObs.kpi.errorRate' }, { value: 'response_time', key: 'exploreP.cfg.m.latency' }, { value: 'consumer_lag', key: 'mlRecord.metric.consumer_lag' },
];
const MEASURE_KEY: Record<string, string> = {
  failure_rate: 'mlRecord.measure.errRate', response_median: 'ui.g.medianResponse', response_slow: 'ui.g.slowest10', consumer_lag: 'mlRecord.measure.consumerLag',
};

/** SAF (test): ölçünün değeri biriminde. */
export function replayValue(measure: string, v: number, lang: Lang = currentLang()): string {
  const loc = lang === 'tr' ? 'tr-TR' : 'en-US';
  if (measure === 'failure_rate') {
    const n = (v * 100).toLocaleString(loc, { maximumFractionDigits: 2 });
    return lang === 'tr' ? `%${n}` : `${n}%`;
  }
  if (measure === 'response_median' || measure === 'response_slow') return `${Math.round(v).toLocaleString(loc)} ms`;
  return Math.round(v).toLocaleString(loc);
}

/** SAF (test): özet cümlesi. */
export function replaySummary(d: ImpactReplayResult, lang: Lang = currentLang()): string {
  const n = d.totals;
  if (n.problems === 0) return tf('ui.g.inTheLastDaysThis', lang, { d: d.days, c: d.candidates });
  return tf('ui.g.inTheLastDaysIt', lang, { d: d.days, p: n.problems, p1: n.p1, p2: n.p2, p3: n.p3 ? `, P3 ${n.p3}` : '', s: n.services, m: fmtDurShort(n.medianSec), c: d.candidates });
}

const prioRank: Record<string, number> = { P1: 3, P2: 2, P3: 1 };

const replayCols = (lang: Lang): ColumnDef<ImpactReplayEpisode>[] => [
  { id: 'service', label: t('search.facet.service', lang), width: 200, minWidth: 120, flex: true, priority: 1, sortValue: r => r.service, naturalDir: 'asc' },
  { id: 'measure', label: t('ui.t.measure', lang), width: 130, priority: 2, sortValue: r => r.measure, naturalDir: 'asc' },
  { id: 'start', label: t('trace.hdr.start', lang), width: 130, priority: 1, numeric: true, sortValue: r => r.start },
  { id: 'duration', label: t('aiObs.col.duration', lang), width: 90, priority: 1, numeric: true, sortValue: r => r.durationSec },
  { id: 'peak', label: t('ui.g.peakUsual', lang), width: 170, priority: 1, numeric: true, sortValue: r => (r.normal > 0 ? r.peak / r.normal : r.peak) },
  { id: 'priority', label: t('inbox.f.priority', lang), width: 80, keepWidth: true, priority: 1, sortValue: r => prioRank[r.priority] ?? 0 },
];

export default function ImpactReplaySection() {
  const lang = useLang();
  const cols = useMemo(() => replayCols(lang), [lang]);
  const dayOpts = DAYS.map(value => ({ value, label: tf('ui.g.d', lang, { n: value }) }));
  const detOpts = DET_KEYS.map(o => ({ value: o.value, label: t(o.key, lang) }));
  const [days, setDays] = useState<Days>('7');
  const [det, setDet] = useState<ImpactReplayDetector>('failure_rate');
  const [req, setReq] = useState<{ days: number; detector: string } | null>(null);
  const q = useImpactReplay(req);
  const d = q.data;
  return (
    <details data-testid="impact-replay" className="rounded-md border border-border px-3 py-2">
      <summary className="cursor-pointer text-[length:var(--fs-sm)] font-semibold text-muted-foreground">
        {t('ui.t.impactRuleReplay', lang)}
      </summary>
      <div className="mt-2 flex flex-col gap-2">
        <p className="m-0 text-xs text-muted-foreground">
          {t('ui.t.whichServicesSelectedImpact', lang)}
        </p>
        <div className="flex flex-wrap items-center gap-2">
          <SegmentedControl<Days> value={days} onChange={setDays} options={dayOpts} aria-label={t('ui.t.days', lang)} size="sm" />
          <SegmentedControl<ImpactReplayDetector> value={det} onChange={setDet} options={detOpts} aria-label={t('ui.t.detector', lang)} size="sm" />
          <Button size="sm" variant="outline" loading={q.isFetching}
            onClick={() => setReq({ days: Number(days), detector: det })}>{t('ui.g.replay', lang)}</Button>
        </div>
        {q.isLoading && <Spinner />}
        {q.error && <Empty icon={<SearchX size={28} strokeWidth={1.5} />} title={t('ui.t.replayCouldNotBe', lang)}>{t('ui.t.tryAgainWhile', lang)}</Empty>}
        {d && (
          <>
            <p className="m-0 text-sm" data-testid="impact-replay-summary">{replaySummary(d, lang)}</p>
            {d.notes.length > 0 && (
              <ul className="m-0 flex list-none flex-col gap-0.5 p-0 text-xs text-muted-foreground" data-testid="impact-replay-notes">
                {d.notes.map(n => <li key={n}>{n}</li>)}
              </ul>
            )}
            {d.skippedTotal > 0 && (
              <p className="m-0 text-xs text-muted-foreground" data-testid="impact-replay-skipped"
                title={d.skipped.map(s => `${s.service}${s.subject ? ` (${s.subject})` : ''}: ${s.reason}`).join('\n')}>
                {tf('ui.g.candidatesCouldNotBeJudged', lang, { c: d.skippedTotal, l: `${d.skipped.slice(0, 5).map(s => s.service).join(', ')}${d.skippedTotal > 5 ? '…' : ''}` })}
              </p>
            )}
            <DataTable<ImpactReplayEpisode>
              storageKey="anomalies-impact-replay" columns={cols} rows={d.episodes} contentVisibility={d.episodes.length > 100}
              state={{ kind: 'empty', message: t('ui.g.theRuleWouldNeverHave', lang) }} sort={{ initial: { id: 'start', dir: 'desc' } }}
              getRowKey={r => `${r.service}|${r.subject ?? ''}|${r.start}`} ariaLabel={t('ui.t.replayEpisodes', lang)}
              renderCell={(r, c) => {
                switch (c.id) {
                  case 'service': return (
                    <EntityLink to={{ kind: 'service', name: r.service, opts: { range: { fromNs: (r.start - 1800) * 1e9, toNs: (r.end + 1800) * 1e9 } } }} title={r.subject || r.service}>
                      {r.subject ? `${r.service} · ${r.subject.split('#')[1] ?? r.subject}` : r.service}
                    </EntityLink>
                  );
                  case 'measure': return MEASURE_KEY[r.measure] ? t(MEASURE_KEY[r.measure], lang) : r.measure;
                  case 'start': return fmtDateTime(r.start * 1000);
                  case 'duration': return `${fmtDurShort(r.durationSec)}${r.open ? t('ui.g.ongoing', lang) : ''}`;
                  case 'peak': return (
                    <span title={tf('ui.g.threshold', lang, { v: replayValue(r.measure, r.threshold, lang) })}>
                      <span className="cell-err">{replayValue(r.measure, r.peak, lang)}</span>{` / ${replayValue(r.measure, r.normal, lang)}`}
                    </span>
                  );
                  case 'priority': return <span title={r.priorityReason} className={r.priority === 'P1' ? 'cell-err' : undefined}>{r.priority}</span>;
                  default: return null;
                }
              }} />
          </>
        )}
      </div>
    </details>
  );
}
