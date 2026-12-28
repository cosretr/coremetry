// pages/metrics/BreakdownPanel — Sorgu › Kırılım: metriğin seçilen etiketteki
// her değeri ayrı küçük grafik, hepsi aynı ölçekte. TEK sorgu (`by` etiket,
// sunucuda ilk 20); bölüm görünür olunca koşar.
import { useMemo, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ChevronDown } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/coremetry/overlay';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { LabelNamePick, labelMatch } from '@/components/coremetry/metrics';
import { MiniChartGrid, MiniChartTile } from '@/components/coremetry/MiniChartTile';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { fmtSmart, seriesColorsFor } from '@/lib/chartFmt';
import { t, tf, useLang } from '@/lib/i18n';
import { strParam, useUrlParams, type ParamSpec } from '@/lib/urlParams';
import type { MxQuery } from '@/lib/metricsExplorer/model';
import { parseRunError } from '@/lib/metricsExplorer/run';
import { BREAKDOWN_LIMIT, breakdownLabels, breakdownQuery, sharedMax, tileRequest, tileSeries, tileTimes, tileWindow, withValueFilter } from '@/lib/metricsExplorer/tiles';

const BRK_URL: ParamSpec<{ brk: string }> = { brk: strParam() };
const CHIPS = 5;

export interface BreakdownPanelProps {
  query: MxQuery;
  onQuery(q: MxQuery): void;
  from: number;
  to: number;
  cluster?: string;
  scopeLabel?: string;
  /** Başlık yerine çizilen bölüm seçimi. */
  head?: ReactNode;
}

export function BreakdownPanel({ query: q, onQuery, from, to, cluster, scopeLabel, head }: BreakdownPanelProps) {
  const lang = useLang();
  const [{ brk }, setUrl] = useUrlParams(BRK_URL);
  const labelsQ = useQuery({
    queryKey: ['mx-brk-labels', q.metric, cluster ?? ''],
    queryFn: ({ signal }) => api.metricsDiscoverLabels({ match: labelMatch(q.metric), limit: 200, cluster }, signal),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
  });
  const ld = labelsQ.data;
  const found = ld?.supported ? ld.labels : [];
  const labels = breakdownLabels(found, q.filters, scopeLabel, !!cluster);
  // Bağlantıdaki etiket bu metrikte yoksa ya da tek değere süzülmüşse ilk öneri.
  // Liste eksikse (sunucu tavanı, ClickHouse) elle yazılan ad olduğu gibi denenir.
  const partial = !!ld && (!ld.supported || ld.hasMore);
  const label = brk && (labels.includes(brk) || (partial && !found.some(l => l.name === brk))) ? brk : labels[0] ?? '';
  const chips = labels.slice(0, CHIPS);
  if (label && !chips.includes(label)) chips.splice(CHIPS - 1, 1, label);

  const w = useMemo(() => tileWindow(from, to), [from, to]);
  const req = tileRequest(breakdownQuery(q, label), w);
  const run = useQuery({
    queryKey: ['mx-brk', req.query, w.from, w.to, w.stepSec, cluster ?? ''],
    queryFn: ({ signal }) => api.metricPromql({ query: req.query, from: w.from, to: w.to, step: w.stepSec, limit: BREAKDOWN_LIMIT, rank: 'max', cluster }, signal),
    enabled: !!label && w.from > 0,
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    placeholderData: (prev, prevQ) => (prevQ?.queryKey[1] === req.query ? prev : undefined),
  });
  const tiles = useMemo(() => tileSeries(run.data?.series ?? [], w, label).sort((a, b) => (b.peak ?? -Infinity) - (a.peak ?? -Infinity)), [run.data, w, label]);
  const max = sharedMax(tiles);
  const colors = useMemo(() => seriesColorsFor(tiles.map(x => x.value)), [tiles]);
  const times = tileTimes(w);
  const total = run.data?.meta?.seriesTotal;
  const filter = (v: string, op: '=' | '!=') => onQuery({ ...q, filters: withValueFilter(q.filters, label, v, op) });

  const failed = (title: string, message: string, refetch: () => unknown) => (
    <Empty compact icon={null} title={title}
      action={<Button type="button" variant="outline" size="sm" onClick={() => void refetch()}>{t('mxTile.retry', lang)}</Button>}>
      {message}
    </Empty>
  );
  const body = () => {
    if (run.isError) return failed(t('mxBrk.error', lang), parseRunError(run.error).message, run.refetch);
    if (labelsQ.isError) return failed(t('mxBrk.labelsError', lang), parseRunError(labelsQ.error).message, labelsQ.refetch);
    if (labelsQ.isLoading || (label && !run.data)) return <Spinner label={t('mxTile.loading', lang)} />;
    if (!label) return <Empty compact icon={null} title={t('mxBrk.noLabel', lang)}>{t('mxBrk.noLabelHint', lang)}</Empty>;
    if (tiles.length === 0) return <Empty compact icon={null} title={t('mxTile.empty', lang)}>{t('mxBrk.emptyHint', lang)}</Empty>;
    return (
      <MiniChartGrid label={tf('mxBrk.grid', lang, { label })}>
        {width => tiles.map(x => {
          const name = x.value || t('mxBrk.noValue', lang);
          const only = tf('mxBrk.only', lang, { v: name });
          return (
            <MiniChartTile key={x.value} name={name} hint={only} color={colors.get(x.value) ?? ''}
              onOpen={() => filter(x.value, '=')} width={width} times={times} values={x.values} avg={x.avg} peak={x.peak}
              unit={req.unit} domainMax={max}
              footer={(
                <span className="ml-auto flex gap-3">
                  <Button type="button" variant="link" size="xs" className="h-auto px-0" aria-label={only}
                    onClick={() => filter(x.value, '=')}>{t('mxBrk.filter', lang)}</Button>
                  <Button type="button" variant="link" size="xs" className="h-auto px-0" aria-label={tf('mxBrk.except', lang, { v: name })}
                    onClick={() => filter(x.value, '!=')}>{t('mxBrk.exclude', lang)}</Button>
                </span>
              )} />
          );
        })}
      </MiniChartGrid>
    );
  };

  return (
    <section aria-label={t('mxBrk.title', lang)} className="flex flex-col gap-3 rounded-lg border bg-card px-3 py-3">
      <div className="flex flex-wrap items-center gap-2">
        {head ?? <h2 className="text-sm font-semibold">{t('mxBrk.title', lang)}</h2>}
        {chips.length > 0 && (
          <SegmentedControl<string> size="sm" aria-label={t('mxBrk.label', lang)} value={label} onChange={v => setUrl({ brk: v })}
            options={chips.map(l => ({ value: l, label: <span className="font-mono">{l}</span> }))} />
        )}
        {(partial || labels.length > chips.length) && <LabelMenu q={q} cluster={cluster} exclude={chips} onPick={v => setUrl({ brk: v })} />}
        {run.isFetching && <Spinner />}
        <span className="flex-1" />
        {tiles.length > 0 && (
          <span role="status" className="text-xs text-muted-foreground tabular-nums">
            {max !== undefined ? tf('mxBrk.scale', lang, { max: fmtSmart(max, req.unit) }) : t('mxBrk.ownScale', lang)}
            {total !== undefined && total > tiles.length ? ` · ${tf('mxBrk.top', lang, { total, n: tiles.length })}` : ''}
          </span>
        )}
      </div>
      {body()}
    </section>
  );
}

function LabelMenu({ q, cluster, exclude, onPick }: { q: MxQuery; cluster?: string; exclude: string[]; onPick(v: string): void }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="outline" size="xs">{t('mxBrk.other', lang)}<ChevronDown aria-hidden="true" /></Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 max-w-[calc(100vw-2rem)] p-0" aria-label={t('mxBrk.other', lang)}>
        <LabelNamePick metric={q.metric} cluster={cluster} exclude={exclude} onPick={v => { onPick(v); setOpen(false); }} />
      </PopoverContent>
    </Popover>
  );
}
