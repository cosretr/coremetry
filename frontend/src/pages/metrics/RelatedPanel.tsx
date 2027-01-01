// pages/metrics/RelatedPanel — Sorgu › İlişkili metrikler: aynı aileden
// olanlar ve bu metrikte ani artış varsa aynı anda artanlar.
//
// Yük: yalnız sekme açılınca; aynı anda en çok 4 küçük sorgu. Servisin öteki
// metriklerine (en çok 48) ancak artış bulununca bakılır; servis seçili
// değilken çok serili metrik çizilmez.
import { useMemo } from 'react';
import { useSearchParams } from 'react-router';
import { useQueries, useQuery } from '@tanstack/react-query';
import { MiniChartGrid, MiniChartTile, TileState } from '@/components/coremetry/MiniChartTile';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { seriesColor } from '@/lib/chartFmt';
import { tsMinute } from '@/lib/format/time';
import { fixed } from '@/lib/format/number';
import { t, tf, useLang } from '@/lib/i18n';
import type { MetricsBrowseRow } from '@/lib/types';
import { fmtCount } from '@/lib/metricsExplorer/discover';
import { findJump } from '@/lib/metricsExplorer/jump';
import { decodeMx, defaultMxModel, encodeMx, MX_PARAM, type MxQuery } from '@/lib/metricsExplorer/model';
import { familyOf, nearest, roseTogether } from '@/lib/metricsExplorer/related';
import { parseRunError } from '@/lib/metricsExplorer/run';
import { isHeavy, sharedMax, tileQuery, tileRequest, tileSeries, tileTimes, tileWindow } from '@/lib/metricsExplorer/tiles';
import { cardinalityOptions, tileRunOptions } from './tileRun';
import { isUnread } from '@/lib/unreadParts';
import { QueryErrorInline } from '@/components/QueryError';

const FAMILY_MAX = 12;
const LIST_MAX = 48;

export interface RelatedPanelProps {
  query: MxQuery;
  from: number;
  to: number;
  cluster?: string;
}

export function RelatedPanel({ query: q, from, to, cluster }: RelatedPanelProps) {
  const lang = useLang();
  const [sp] = useSearchParams();
  const service = q.filters.find(f => f.k === 'service_name' && f.op === '=')?.v ?? '';
  const w = useMemo(() => tileWindow(from, to), [from, to]);
  const times = tileTimes(w);

  const own = useQuery(tileRunOptions(tileRequest({ ...q, by: [], agg: q.agg === 'none' ? 'avg' : q.agg }, w).query, w, cluster));
  const jump = useMemo(() => findJump(tileSeries(own.data?.series ?? [], w)[0]?.values ?? []), [own.data, w]);

  const family = familyOf(q.metric);
  const list = (args: { family?: string; service?: string }) => ({
    queryKey: ['mx-related', args.family ?? '', args.service ?? '', cluster ?? ''],
    queryFn: ({ signal }: { signal: AbortSignal }) => api.metricsBrowse({ ...args, limit: LIST_MAX, cluster }, signal),
    staleTime: 60_000,
  });
  const familyQ = useQuery(list({ family, service: service || undefined }));
  const serviceQ = useQuery({ ...list({ service }), enabled: !!service && !!jump });
  const card = useQuery({ ...cardinalityOptions(undefined, cluster), enabled: !service });
  const counts = card.data?.supported ? card.data.stats.seriesCountByMetricName : [];
  const heavy = (m: MetricsBrowseRow) => !service && isHeavy(counts.find(c => c.name === m.name)?.value ?? 0, (w.to - w.from) / 1e9);

  const same = nearest(familyQ.data?.metrics ?? [], q.metric, FAMILY_MAX);
  const others = jump ? nearest(serviceQ.data?.metrics ?? [], q.metric, LIST_MAX).filter(m => !same.some(s => s.name === m.name)) : [];
  const metrics = [...same, ...others];
  const runs = useQueries({
    queries: metrics.map(m => ({
      ...tileRunOptions(tileRequest(tileQuery(m, service), w).query, w, cluster),
      enabled: w.from > 0 && (!!service || !card.isLoading) && !heavy(m),
    })),
  });
  const tiles = metrics.map((metric, i) => ({ metric, run: runs[i], tile: tileSeries(runs[i].data?.series ?? [], w)[0] }));
  const rose = roseTogether(tiles.map(x => ({ ...x, values: x.tile?.values })), jump);
  const pending = tiles.filter(x => x.run.isLoading).length;

  const hrefFor = (m: MetricsBrowseRow) => {
    const next = new URLSearchParams(sp);
    for (const k of ['brk', 'mthr']) next.delete(k);
    const scopeOff = decodeMx(sp.get(MX_PARAM))?.scopeOff ?? false;
    next.set(MX_PARAM, encodeMx({ ...defaultMxModel(), scopeOff, queries: [tileQuery(m, service)] }));
    return `/metrics?${next.toString()}`;
  };
  const draw = ({ metric: m, run, tile, times: grew }: (typeof tiles)[number] & { times?: number }) => {
    const state = () => {
      if (heavy(m)) return <TileState>{t('mxRel.heavy', lang)}</TileState>;
      if (run.isError) return <TileState><span className="line-clamp-2 break-words">{parseRunError(run.error).message}</span></TileState>;
      if (!run.data) return <TileState>{t('mxTile.loading', lang)}</TileState>;
      return tile ? undefined : <TileState>{t('mxTile.empty', lang)}</TileState>;
    };
    const grewText = grew === undefined ? null : grew === Infinity ? t('mxRel.fromZero', lang) : tf('mxRel.times', lang, { x: fixed(grew, 1, lang) });
    return (width: number) => (
      <MiniChartTile key={m.name} name={m.label} hint={m.help ? `${m.label}\n${m.help}` : m.label} color={seriesColor(m.label)} href={hrefFor(m)}
        width={width} times={times} values={tile?.values} avg={tile?.avg} peak={tile?.peak} unit={tileRequest(tileQuery(m, service), w).unit}
        domainMax={tile && sharedMax([tile])} state={state()}
        footer={<span className="ml-auto">{grewText ?? t(`mxTile.fn.${tileQuery(m, service).fn}`, lang)}</span>} />
    );
  };

  const looked = tf(service ? 'mxRel.lookedService' : 'mxRel.lookedFamily', lang, {
    n: metrics.length, total: fmtCount(service ? serviceQ.data?.total : familyQ.data?.total), service,
  });
  const together = () => {
    if (own.isError) return <Empty compact icon={null} title={t('mxRel.ownError', lang)}>{parseRunError(own.error).message}</Empty>;
    if (!own.data) return <Spinner label={t('mxRel.looking', lang)} />;
    if (!jump) return <Empty compact icon={null} title={t('mxRel.noJump', lang)}>{t('mxRel.noJumpHint', lang)}</Empty>;
    const title = tf('mxRel.together', lang, { time: tsMinute(times[jump.start]) });
    return (
      <div className="flex flex-col gap-2">
        <h3 className="flex flex-wrap items-center gap-2 text-sm font-semibold">{title}
          <span className="text-xs font-normal text-muted-foreground">{looked}</span>{pending > 0 && <Spinner />}
        </h3>
        {rose.length > 0
          ? <MiniChartGrid label={title}>{width => rose.map(x => draw(x)(width))}</MiniChartGrid>
          // i18n-exempt: kod (koşullu ifade), kullanıcı metni değil
          : isUnread(serviceQ) ? <QueryErrorInline text={tf('readErr.parts', lang, { list: t('unread.metricNames', lang) })} onRetry={() => { void serviceQ.refetch(); }} />
          : pending === 0 && !serviceQ.isLoading && <Empty compact icon={null} title={t('mxRel.noneRose', lang)} />}
      </div>
    );
  };
  const relatives = () => {
    if (familyQ.isError) return <Empty compact icon={null} title={t('mxBrowse.error', lang)}>{parseRunError(familyQ.error).message}</Empty>;
    if (!familyQ.data) return <Spinner label={t('mxBrowse.loading', lang)} />;
    if (same.length === 0) return <Empty compact icon={null} title={t('mxRel.noFamily', lang)} />;
    return <MiniChartGrid label={t('mxRel.family', lang)}>{width => tiles.slice(0, same.length).map(x => draw(x)(width))}</MiniChartGrid>;
  };

  return (
    <div className="flex flex-col gap-4">
      {together()}
      <div className="flex flex-col gap-2">
        <h3 className="text-sm font-semibold">{t('mxRel.family', lang)} <span className="font-mono text-xs font-normal text-muted-foreground">{family}</span></h3>
        {relatives()}
      </div>
    </div>
  );
}
