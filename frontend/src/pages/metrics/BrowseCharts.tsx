// pages/metrics/BrowseCharts — Keşif › Grafikler: adını bilmeden metriğe
// bakarak gezmek. Karo başına tek çizgi; sayaçta saniyedeki hız, histogramda
// p95, göstergede ortalama.
//
// Yük: karo görünür olunca sorgular, aynı anda en çok 4 sorgu; çok serili
// metrik (isHeavy) servis seçilmeden kendiliğinden çizilmez.
import { useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { MiniChartGrid, MiniChartTile, TileState } from '@/components/coremetry/MiniChartTile';
import { KIND_LABEL } from '@/components/coremetry/metrics';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { LazyMount } from '@/components/LazyMount';
import { Pager } from '@/components/Pager';
import { ServicePicker } from '@/components/ServicePicker';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { seriesColor } from '@/lib/chartFmt';
import { t, tf, useLang } from '@/lib/i18n';
import { requestQueue } from '@/lib/perf/requestQueue';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';
import type { MetricsBrowseRow } from '@/lib/types';
import { applyBrowse, BROWSE_URL, decodeDiscover, fmtCount, openInExplorerSearch, type DiscoverKind } from '@/lib/metricsExplorer/discover';
import { parseRunError } from '@/lib/metricsExplorer/run';
import { isHeavy, sharedMax, tileQuery, tileRequest, tileSeries, tileTimes, tileWindow, type TileWindow } from '@/lib/metricsExplorer/tiles';
import { readUrlParams } from '@/lib/urlParams';

const PAGE = 24;
const KINDS: DiscoverKind[] = ['all', 'counter', 'gauge', 'histogram'];
const runTile = requestQueue(4);

export interface BrowseChartsProps {
  from: number;
  to: number;
  cluster: string;
  /** Metriğin seri sayısı (kardinalite listesinde varsa); undefined = liste yüklenmedi. */
  seriesOf?: (name: string) => number;
}

export function BrowseCharts({ from, to, cluster, seriesOf }: BrowseChartsProps) {
  const lang = useLang();
  const [sp, setSearchParams] = useSearchParams();
  const p = decodeDiscover(sp);
  const { dfam, dpage } = readUrlParams(sp, BROWSE_URL);
  const set = (...patch: Parameters<typeof applyBrowse> extends [unknown, ...infer R] ? R : never) =>
    setSearchParams(prev => applyBrowse(prev, ...patch), { replace: true });

  const [search, setSearch] = useState(p.q);
  useEffect(() => { setSearch(p.q); }, [p.q]);
  const dq = useDebouncedValue(search.trim(), 300);
  useEffect(() => { if (dq !== p.q) set({ q: dq }); }, [dq]); // eslint-disable-line react-hooks/exhaustive-deps -- yalnız debounce sonucu yazılır
  const [svc, setSvc] = useState(p.service);
  useEffect(() => { setSvc(p.service); }, [p.service]);

  const clusterArg = cluster || undefined;
  const kind = p.kind === 'all' ? '' : p.kind;
  const list = useQuery({
    queryKey: ['mx-browse', p.q, p.service, kind, dfam, dpage, clusterArg ?? ''],
    queryFn: ({ signal }) => api.metricsBrowse({ q: p.q, service: p.service, kind, family: dfam, limit: PAGE, offset: dpage * PAGE, cluster: clusterArg }, signal),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
  const w = useMemo(() => tileWindow(from, to), [from, to]);
  const d = list.data;
  const filtered = !!(p.q || p.service || kind || dfam);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <Input value={search} onChange={e => setSearch(e.target.value)} placeholder={t('mxBrowse.search', lang)} aria-label={t('mxBrowse.search', lang)}
          className="h-8 w-64 bg-field dark:bg-field" />
        <ServicePicker value={svc} width={200} placeholder={t('mxBrowse.service', lang)}
          onChange={v => { setSvc(v); if (!v && p.service) set({ service: '' }); }} onEnter={v => set({ service: (v ?? svc).trim() })} />
        <SegmentedControl<DiscoverKind> size="sm" aria-label={t('mxBrowse.kind', lang)} value={p.kind} onChange={k => set({ kind: k })}
          options={KINDS.map(k => ({ value: k, label: t(`mxBrowse.kind.${k}`, lang) }))} />
      </div>
      {!!d?.families.length && (
        <div className="flex flex-wrap items-center gap-1" role="group" aria-label={t('mxBrowse.family', lang)}>
          {d.families.map(f => (
            <Button key={f.name} type="button" size="xs" variant={f.name === dfam ? 'secondary' : 'ghost'} aria-pressed={f.name === dfam}
              onClick={() => set({}, { dfam: f.name === dfam ? '' : f.name })}>
              <span className="font-mono">{f.name}</span> <span className="text-muted-foreground tabular-nums">{f.count}</span>
              {f.name === dfam && <X aria-hidden="true" />}
            </Button>
          ))}
        </div>
      )}
      <div className="flex items-center gap-1 text-sm">
        <b className="tabular-nums">{d ? tf('mxBrowse.total', lang, { n: fmtCount(d.total) }) : t('mxBrowse.loading', lang)}</b>
        <HelpTip text={t('mxBrowse.help', lang)} />
        {list.isFetching && <Spinner />}
      </div>

      {list.isError ? (
        <Empty compact icon={null} title={t('mxBrowse.error', lang)}
          action={<Button type="button" variant="outline" size="sm" onClick={() => void list.refetch()}>{t('mxTile.retry', lang)}</Button>}>
          {parseRunError(list.error).message}
        </Empty>
      ) : d && d.metrics.length === 0 ? (
        <Empty compact icon={null} title={t(filtered ? 'mxBrowse.noMatch' : 'mxBrowse.none', lang)}>
          {t(filtered ? 'mxBrowse.noMatchHint' : 'mxBrowse.noneHint', lang)}
        </Empty>
      ) : d && (
        <MiniChartGrid label={t('mxBrowse.grid', lang)}>
          {width => d.metrics.map(m => (
            <LazyMount key={m.name} minHeight={132}>
              <BrowseTile metric={m} service={p.service} cluster={clusterArg} w={w} width={width}
                href={`/metrics${openInExplorerSearch(sp, m)}`} series={p.service ? 0 : seriesOf?.(m.name)} />
            </LazyMount>
          ))}
        </MiniChartGrid>
      )}
      {d && d.total > PAGE && (
        <Pager mode="offset" count="exact" total={d.total} page={dpage} pageSize={PAGE} hasMore={(dpage + 1) * PAGE < d.total}
          onPage={n => set({}, { dpage: n })} />
      )}
    </div>
  );
}

function BrowseTile({ metric: m, service, cluster, w, width, href, series }: {
  metric: MetricsBrowseRow; service: string; cluster?: string; w: TileWindow; width: number; href: string;
  /** undefined = henüz bilinmiyor; çizim bekler. */
  series?: number;
}) {
  const lang = useLang();
  const [forced, setForced] = useState(false);
  const heavy = !forced && isHeavy(series ?? 0, (w.to - w.from) / 1e9);
  const q = tileQuery(m, service);
  const req = tileRequest(q, w);
  const run = useQuery({
    queryKey: ['mx-tile', req.query, w.from, w.to, w.stepSec, cluster ?? ''],
    queryFn: ({ signal }) => runTile(() => api.metricPromql({ query: req.query, from: w.from, to: w.to, step: w.stepSec, cluster }, signal), signal),
    enabled: series !== undefined && !heavy && w.from > 0,
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    placeholderData: keepPreviousData,
  });
  const tile = useMemo(() => tileSeries(run.data?.series ?? [], w)[0], [run.data, w]);
  const stopped = (text: string, action: string, onClick: () => void) => (
    <TileState>
      <span className="line-clamp-2 break-words" title={text}>{text}</span>
      <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={onClick}>{action}</Button>
    </TileState>
  );
  const state = () => {
    if (heavy) return stopped(tf('mxTile.heavy', lang, { n: fmtCount(series) }), t('mxTile.draw', lang), () => setForced(true));
    if (run.isError) return stopped(parseRunError(run.error).message, t('mxTile.retry', lang), () => void run.refetch());
    if (!run.data) return <TileState>{t('mxTile.loading', lang)}</TileState>;
    return tile ? undefined : <TileState>{t('mxTile.empty', lang)}</TileState>;
  };
  return (
    <MiniChartTile name={m.label} hint={m.help ? `${m.label}\n${m.help}` : m.label} color={seriesColor(m.label)} href={href}
      width={width} times={tileTimes(w)}
      values={tile?.values} avg={tile?.avg} peak={tile?.peak} unit={req.unit} domainMax={tile && sharedMax([tile])} state={state()}
      footer={<span className="ml-auto" title={`${KIND_LABEL[m.kind]}${m.estimated ? ` · ${t('mxTile.estimated', lang)}` : ''}`}>{t(`mxTile.fn.${q.fn}`, lang)}</span>} />
  );
}
