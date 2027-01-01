// pages/metrics/WhyStrip — ani artış ve nereden geldiği. Artış grafiğin kendi
// verisinden bulunur (ek sorgu yok). Nedeni ancak sorulunca: en çok 6 etiket,
// etiket başına bir sorgu, aynı anda 2, yalnız artışın çevresindeki aralık.
import { Link } from 'react-router';
import { useQueries, useQuery } from '@tanstack/react-query';
import { TrendingUp, X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { fmtSmart } from '@/lib/chartFmt';
import { tsMinute } from '@/lib/format/time';
import { fmtPctLang, t, tf, useLang } from '@/lib/i18n';
import { requestQueue } from '@/lib/perf/requestQueue';
import { compileMxQuery, substituteIntervals } from '@/lib/metricsExplorer/compile';
import type { MxQuery } from '@/lib/metricsExplorer/model';
import { pointPivot } from '@/lib/metricsExplorer/pointPivot';
import { CAUSE_LABELS, causeIn, causeWindow, isAdditive, rankCauses, valueLevels, type Cause } from '@/lib/metricsExplorer/spikeCause';
import { BREAKDOWN_LIMIT, breakdownLabels, breakdownQuery, withValueFilter } from '@/lib/metricsExplorer/tiles';
import { labelsOptions } from './tileRun';
import { isUnread } from '@/lib/unreadParts';

const runCause = requestQueue(2);

export interface Spike {
  /** unix sn. */
  startSec: number;
  endSec: number;
  before: number;
  after: number;
}

export function SpikeOffer({ spike, unit, onAsk }: { spike: Spike; unit?: string; onAsk(): void }) {
  const lang = useLang();
  return (
    <div role="status" className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
      <TrendingUp aria-hidden="true" className="size-4 flex-none" />
      <span>{tf('mxWhy.found', lang, { time: tsMinute(spike.startSec * 1e9), before: fmtSmart(spike.before, unit), after: fmtSmart(spike.after, unit) })}</span>
      <Button type="button" variant="outline" size="xs" onClick={onAsk}>{t('mxWhy.ask', lang)}</Button>
    </div>
  );
}

export function WhyStrip({ query: q, spike, stepSec, cluster, scopeLabel, unit, onQuery, onClose }: {
  query: MxQuery; spike: Spike; stepSec: number; cluster: string; scopeLabel: string; unit?: string;
  onQuery(q: MxQuery): void; onClose(): void;
}) {
  const lang = useLang();
  const clusterArg = cluster || undefined;
  const w = causeWindow(q, spike.startSec, spike.endSec, stepSec);
  const labelsQ = useQuery(labelsOptions(q.metric, clusterArg));
  const found = labelsQ.data?.supported ? labelsQ.data.labels.filter(l => l.valueCount !== 1) : [];
  const labels = breakdownLabels(found, q.filters, scopeLabel, !!cluster).slice(0, CAUSE_LABELS);
  const runs = useQueries({
    queries: labels.map(label => {
      const query = substituteIntervals(compileMxQuery(breakdownQuery(q, label)), stepSec);
      return {
        queryKey: ['mx-why', query, w.beforeFrom, w.duringTo, stepSec, cluster],
        queryFn: ({ signal }: { signal: AbortSignal }) => runCause(() => api.metricPromql({
          query, from: w.beforeFrom * 1e9, to: w.duringTo * 1e9, step: stepSec, limit: BREAKDOWN_LIMIT, rank: 'max', cluster: clusterArg,
        }, signal), signal),
        staleTime: Infinity,
        retry: false,
        refetchOnWindowFocus: false,
      };
    }),
  });
  const pending = labelsQ.isLoading || runs.some(r => r.isLoading);
  const failed = labels.filter((_, i) => runs[i].isError);
  const causes = rankCauses(labels.map((label, i) => (runs[i].data
    ? causeIn(label, valueLevels(runs[i].data!.series, label, w), isAdditive(q), spike) : null)));

  const sentence = (c: Cause) => {
    const vars = {
      label: c.label, value: c.value || t('mxBrk.noValue', lang), before: fmtSmart(c.before, unit), after: fmtSmart(c.during, unit),
      pct: c.share === undefined ? '' : fmtPctLang(c.share * 100, lang), others: c.others, steady: c.steady,
    };
    return `${tf(c.share === undefined ? 'mxWhy.most' : 'mxWhy.share', lang, vars)} ${tf(c.steady === c.others ? 'mxWhy.restSteady' : 'mxWhy.restSome', lang, vars)}`;
  };
  const line = (c: Cause) => {
    const only = { ...q, filters: withValueFilter(q.filters, c.label, c.value, '=') };
    const pivot = pointPivot(only, { fromNs: w.duringFrom * 1e9, toNs: w.duringTo * 1e9 }, cluster, scopeLabel);
    return (
      <li key={c.label} className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span>{sentence(c)}</span>
        <Button type="button" variant="outline" size="xs" onClick={() => onQuery(only)}>{tf('mxBrk.only', lang, { v: c.value || t('mxBrk.noValue', lang) })}</Button>
        <Button asChild variant="outline" size="xs"><Link to={pivot.traces}>{t('mxChart.traces', lang)}</Link></Button>
        {pivot.skipped.length > 0 && <span className="text-xs text-muted-foreground">{tf('mxChart.skipped', lang, { list: pivot.skipped.join(', ') })}</span>}
      </li>
    );
  };
  const verdict = () => {
    if (pending) return <Spinner label={labels.length ? tf('mxWhy.looking', lang, { n: labels.length }) : t('mxWhy.lookingLabels', lang)} />;
    if (isUnread(labelsQ)) return <span>{tf('readErr.short', lang, { name: t('unread.labels', lang) })}</span>;
    if (labels.length === 0) return <span>{t('mxWhy.noLabels', lang)}</span>;
    if (causes.length === 0) return <span>{t(failed.length === labels.length ? 'mxWhy.failed' : 'mxWhy.spread', lang)}</span>;
    return <ul className="m-0 flex list-none flex-col gap-1 p-0">{causes.slice(0, 3).map(line)}</ul>;
  };
  return (
    <div role="status" aria-label={t('mxWhy.ask', lang)} className="flex items-start gap-2 rounded-md border bg-muted/40 px-3 py-2 text-sm">
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        {verdict()}
        {!pending && labels.length > 0 && (
          <span className="text-xs text-muted-foreground">
            {tf('mxWhy.looked', lang, { list: labels.filter(l => !failed.includes(l)).join(', ') || '—' })}
            {failed.length > 0 && ` · ${tf('mxWhy.unread', lang, { list: failed.join(', ') })}`}
          </span>
        )}
      </div>
      <Button type="button" variant="ghost" size="icon-xs" aria-label={t('mxWhy.close', lang)} onClick={onClose}><X aria-hidden="true" /></Button>
    </div>
  );
}
