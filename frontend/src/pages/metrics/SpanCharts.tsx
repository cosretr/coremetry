// pages/metrics/SpanCharts — Keşif › Trace'lerden: istek, hata oranı ve p95.
// Üstte seçili kapsamın üç grafiği, altta servis (servis seçiliyse operasyon
// ya da route) başına küçük grafikler, ortak ölçekte.
//
// Kaynak: collector'ın span metrics'i varsa o (örneklenmemiş), yoksa
// Coremetry'nin sakladığı trace'lerin hazır özetleri; hangisi olduğu yazar.
// Yük: collector'da ölçü başına bir sorgu, çok serili metrik servis seçilmeden
// kendiliğinden çizilmez; trace'lerde tek istek, ham span okunmaz.
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Badge } from '@/components/shadcn/badge';
import { Button } from '@/components/shadcn/button';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { MiniChartGrid, MiniChartTile, TileState } from '@/components/coremetry/MiniChartTile';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { ServicePicker } from '@/components/ServicePicker';
import { Empty, Spinner } from '@/components/Spinner';
import { api } from '@/lib/api';
import { fmtSmart, seriesColor } from '@/lib/chartFmt';
import { ENTRY_SPAN_KINDS } from '@/lib/entrySpans';
import { tsShort } from '@/lib/format/time';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr, MetricsCapabilities, SpanREDLine } from '@/lib/types';
import { decodeRange } from '@/lib/urlState';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useUrlParams } from '@/lib/urlParams';
import { applyDiscover, decodeDiscover, fmtCount, withoutDiscover } from '@/lib/metricsExplorer/discover';
import { parseRunError } from '@/lib/metricsExplorer/run';
import {
  findSpanMetrics, RED_LABEL, RED_MEASURES, redEmpty, redPromql, redQueries, redQuerySearch, redSeriesName, redTile, redUnit,
  SPAN_METRICS_SEARCH, SPAN_RED_URL, type RedBy, type RedMeasure, type RedScope, type RedSource, type SpanMetricsBase,
} from '@/lib/metricsExplorer/spanRed';
import { BREAKDOWN_LIMIT, isHeavy, sharedMax, tileSeries, tileTimes, tileWindow, type TileSeries, type TileWindow } from '@/lib/metricsExplorer/tiles';
import { spanChartHref } from '../explore/spanChartHref';
import { tileRunOptions } from './tileRun';
import { isUnread } from '@/lib/unreadParts';
import { QueryErrorInline } from '@/components/QueryError';

const TOTAL_HEIGHT = 110;

export interface SpanChartsProps {
  from: number;
  to: number;
  cluster: string;
  caps?: MetricsCapabilities;
  /** Metriğin seri sayısı; undefined = liste yüklenmedi, çizim bekler. */
  seriesOf?: (name: string) => number;
}

export function SpanCharts({ from, to, cluster, caps, seriesOf }: SpanChartsProps) {
  const lang = useLang();
  const [sp, setSearchParams] = useSearchParams();
  const { service } = decodeDiscover(sp);
  const [p, setUrl] = useUrlParams(SPAN_RED_URL);
  const setService = (v: string) => setSearchParams(prev => applyDiscover(prev, { service: v }), { replace: true });
  const [svc, setSvc] = useState(service);
  useEffect(() => { setSvc(service); }, [service]);

  // ClickHouse metrik kaynağında PromQL yok: yalnız trace kayıtları.
  const names = useQuery({
    queryKey: ['mx-red-names', cluster],
    queryFn: ({ signal }) => api.metricsBrowse({ q: SPAN_METRICS_SEARCH, kind: 'histogram', limit: 48, cluster: cluster || undefined }, signal),
    enabled: !!caps && caps.source !== 'clickhouse',
    staleTime: 5 * 60_000,
    retry: false,
  });
  const base = findSpanMetrics((names.data?.metrics ?? []).map(m => m.label));
  const looking = !caps || names.isLoading;
  const source: RedSource = base && p.dsrc !== 'traces' ? 'collector' : 'traces';
  const by: RedBy = service ? p.dby : 'service';
  const w = useMemo(() => tileWindow(from, to), [from, to]);
  const view: ViewProps = {
    service, by, measure: p.dmeas, w, cluster, sp, onService: setService,
    controls: (
      <>
        {service && (
          <SegmentedControl<'operation' | 'route'> size="sm" aria-label={t('mxRed.by', lang)} value={p.dby} onChange={dby => setUrl({ dby })}
            options={(['operation', 'route'] as const).map(v => ({ value: v, label: t(`mxRed.by.${v}`, lang) }))} />
        )}
        <SegmentedControl<RedMeasure> size="sm" aria-label={t('mxRed.measure', lang)} value={p.dmeas} onChange={dmeas => setUrl({ dmeas })}
          options={RED_MEASURES.map(v => ({ value: v, label: t(`mxRed.${v}`, lang) }))} />
      </>
    ),
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <ServicePicker value={svc} width={220} placeholder={t('mxRed.scope.all', lang)}
          onChange={v => { setSvc(v); if (!v && service) setService(''); }} onEnter={v => setService((v ?? svc).trim())} />
        {!looking && (
          <SegmentedControl<RedSource> size="sm" aria-label={t('mxRed.source', lang)} value={source} onChange={dsrc => setUrl({ dsrc })}
            options={[
              { value: 'collector', label: t('mxRed.source.collector', lang), disabled: !base, title: base ? undefined : t('mxRed.source.missing', lang) },
              { value: 'traces', label: t('mxRed.source.traces', lang) },
            ]} />
        )}
        {!looking && (
          <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
            {source === 'collector' && base ? tf('mxRed.note.collector', lang, { metric: base.name }) : t('mxRed.note.traces', lang)}
            {source === 'traces' && <Badge variant="outline">{t('mxRed.sampled', lang)}</Badge>}
            <HelpTip text={t(`mxRed.help.${source}`, lang)} />
          </span>
        )}
      </div>
      {looking && <Spinner label={t('mxTile.loading', lang)} />}
      {isUnread(names) && <QueryErrorInline text={tf('readErr.parts', lang, { list: t('unread.metricNames', lang) })} onRetry={() => { void names.refetch(); }} />}
      {!looking && source === 'collector' && base && <CollectorView key={`${service}|${cluster}`} {...view} base={base} seriesOf={seriesOf} />}
      {!looking && source === 'traces' && <TraceView {...view} />}
    </div>
  );
}

interface ViewProps {
  service: string;
  by: RedBy;
  measure: RedMeasure;
  w: TileWindow;
  cluster: string;
  sp: URLSearchParams;
  onService(v: string): void;
  /** Bölünmüş grafiklerin ölçü ve boyut seçimi. */
  controls: ReactNode;
}

/** Bir okumanın durumu; `tile` doluysa grafik, değilse `state`. */
interface TotalChart {
  measure: RedMeasure;
  tile?: TileSeries;
  unit?: string;
  href: string;
  state?: ReactNode;
}

function Totals({ service, charts, times }: { service: string; charts: TotalChart[]; times: number[] }) {
  const lang = useLang();
  return (
    <MiniChartGrid label={service || t('mxRed.scope.all', lang)} maxCols={charts.length}>
      {width => charts.map(c => (
        <MiniChartTile key={c.measure} name={t(`mxRed.${c.measure}`, lang)} hint={t('mxRed.open', lang)} color={seriesColor(service || c.measure)}
          href={c.href} width={width} height={TOTAL_HEIGHT} times={times} values={c.tile?.values} avg={c.tile?.avg} peak={c.tile?.peak} unit={c.unit}
          domainMax={c.tile && sharedMax([c.tile])} state={c.tile ? undefined : c.state} />
      ))}
    </MiniChartGrid>
  );
}

interface GroupsProps extends ViewProps {
  tiles: TileSeries[];
  times: number[];
  unit?: string;
  total?: number;
  /** Sıralamanın koşulları (en az istek, aday havuzu). */
  notes?: string[];
  hrefOf(value: string): string;
  /** Grafik yerine: yükleniyor, hata, ağır metrik. */
  state?: ReactNode;
  busy: boolean;
}

function Groups({ by, measure, tiles, times, unit, total, notes = [], hrefOf, state, busy, onService, controls }: GroupsProps) {
  const lang = useLang();
  const max = sharedMax(tiles);
  const info = [
    max !== undefined ? tf('mxRed.scale', lang, { max: fmtSmart(max, unit) }) : '',
    total !== undefined && total > tiles.length ? tf('mxRed.top', lang, { n: tiles.length, total: fmtCount(total) }) : '',
    ...notes,
  ].filter(Boolean);
  const noErrors = measure === 'error_rate';
  return (
    <section aria-label={t(`mxRed.groups.${by}`, lang)} className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-sm font-semibold">{t(`mxRed.groups.${by}`, lang)}</h2>
        {controls}
        {busy && <Spinner />}
        <span className="flex-1" />
        {!state && tiles.length > 0 && <span role="status" className="text-xs text-muted-foreground tabular-nums">{info.join(' · ')}</span>}
      </div>
      {state}
      {!state && tiles.length === 0 && (
        <Empty compact icon={null} title={t(noErrors ? 'mxRed.noErrors' : 'mxRed.noGroups', lang)}>{noErrors ? null : t('mxRed.noGroupsHint', lang)}</Empty>
      )}
      {!state && tiles.length > 0 && (
        <MiniChartGrid label={t(`mxRed.groups.${by}`, lang)}>
          {width => tiles.map(x => (
            <MiniChartTile key={x.value} name={x.value || t('mxBrk.noValue', lang)} color={seriesColor(x.value)}
              hint={by === 'service' ? tf('mxRed.only', lang, { v: x.value }) : t('mxRed.open', lang)}
              onOpen={by === 'service' ? () => onService(x.value) : undefined} href={by === 'service' ? undefined : hrefOf(x.value)}
              width={width} times={times} values={x.values} avg={x.avg} peak={x.peak} unit={unit} domainMax={max}
              footer={by === 'service' && <Link className="ml-auto text-[var(--accent2)] hover:underline" to={hrefOf(x.value)}>{t('mxRed.open', lang)}</Link>} />
          ))}
        </MiniChartGrid>
      )}
    </section>
  );
}

const scopeOf = (service: string, by: RedBy, value: string): RedScope =>
  by === 'service' ? { service: value } : { service, only: { by, value } };

// ── Collector span metrics ──────────────────────────────────────────────────

function CollectorView({ base, seriesOf, ...v }: ViewProps & { base: SpanMetricsBase; seriesOf?: (name: string) => number }) {
  const { service, by, measure, w, cluster, sp } = v;
  const lang = useLang();
  // Servis seçilmeden çok serili metrik: bir düğme ikisini birden açar.
  const [forced, setForced] = useState(false);
  const clusterArg = cluster || undefined;
  const seriesFor = (m: RedMeasure) => (service ? 0 : seriesOf?.(redSeriesName(base, m)));
  const heavy = (m: RedMeasure) => !forced && isHeavy(seriesFor(m) ?? 0, (w.to - w.from) / 1e9);
  const ready = (m: RedMeasure) => seriesFor(m) !== undefined && !heavy(m) && w.from > 0;
  const total = (m: RedMeasure) => ({
    ...tileRunOptions(redPromql(base, m, { service }, w.stepSec), w, clusterArg), enabled: ready(m), placeholderData: keepPreviousData,
  });
  const runs = { rate: useQuery(total('rate')), error_rate: useQuery(total('error_rate')), p95: useQuery(total('p95')) };
  const query = redPromql(base, measure, { service }, w.stepSec, by);
  const groups = useQuery({
    queryKey: ['mx-red', query, w.from, w.to, w.stepSec, cluster],
    queryFn: ({ signal }) => api.metricPromql({ query, from: w.from, to: w.to, step: w.stepSec, limit: BREAKDOWN_LIMIT, rank: 'avg', cluster: clusterArg }, signal),
    enabled: ready(measure),
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    placeholderData: (prev, prevQ) => (prevQ?.queryKey[1] === query ? prev : undefined),
  });
  const tiles = useMemo(() => tileSeries(groups.data?.series ?? [], w, RED_LABEL[by]).sort((a, b) => (b.avg ?? -Infinity) - (a.avg ?? -Infinity)), [groups.data, w, by]);
  const href = (m: RedMeasure, scope: RedScope) => `/metrics${redQuerySearch(withoutDiscover(sp), redQueries(base, m, scope))}`;
  const stopped = (m: RedMeasure) => (
    <TileState>
      <span className="line-clamp-2">{tf('mxTile.heavy', lang, { n: fmtCount(seriesFor(m)) })}</span>
      <Button type="button" variant="link" size="xs" className="h-auto px-0" onClick={() => setForced(true)}>{t('mxTile.draw', lang)}</Button>
    </TileState>
  );
  const totalState = (m: RedMeasure) => {
    const run = runs[m];
    if (heavy(m)) return stopped(m);
    if (run.isError) return <Failed message={parseRunError(run.error).message} onRetry={() => void run.refetch()} />;
    return <TileState>{t(run.data ? 'mxTile.empty' : 'mxTile.loading', lang)}</TileState>;
  };
  const groupState = () => {
    if (heavy(measure)) return stopped(measure);
    if (groups.isError) return <Failed message={parseRunError(groups.error).message} onRetry={() => void groups.refetch()} />;
    return groups.data ? undefined : <Spinner label={t('mxTile.loading', lang)} />;
  };
  return (
    <>
      <Totals service={service} times={tileTimes(w)} charts={RED_MEASURES.map(m => ({
        measure: m, tile: heavy(m) ? undefined : tileSeries(runs[m].data?.series ?? [], w)[0], unit: redUnit(m, base.unit),
        href: href(m, { service }), state: totalState(m),
      }))} />
      <Groups {...v} tiles={tiles} times={tileTimes(w)} unit={redUnit(measure, base.unit)} total={groups.data?.meta?.seriesTotal}
        hrefOf={value => href(measure, scopeOf(service, by, value))} state={groupState()} busy={groups.isFetching && !!groups.data} />
    </>
  );
}

// ── Coremetry'nin trace kayıtları ───────────────────────────────────────────

const FILTER_KEY: Record<Exclude<RedBy, 'service'>, string> = { operation: 'name', route: 'http.route' };

function TraceView(v: ViewProps) {
  const { service, by, measure, w, cluster, sp } = v;
  const lang = useLang();
  const run = useQuery({
    queryKey: ['mx-span-red', service, by, measure, w.from, w.to, w.stepSec],
    queryFn: ({ signal }) => api.metricsSpanRed({ service: service || undefined, by, rank: measure, from: w.from, to: w.to, step: w.stepSec }, signal),
    enabled: w.from > 0,
    staleTime: 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    // Ölçü değişince üstteki üç grafik yerinde kalır; kapsam değişince eskisi yanıltır.
    placeholderData: (prev, prevQ) => (prevQ?.queryKey[1] === service && prevQ?.queryKey[2] === by ? prev : undefined),
  });
  const d = run.data;
  const range = decodeRange(sp.get('range'), { preset: DEFAULT_RANGE_PRESET });
  const href = (m: RedMeasure, scope: RedScope) => {
    const only = scope.only && scope.only.by !== 'service' ? [{ k: FILTER_KEY[scope.only.by], op: '=' as const, v: [scope.only.value] }] : [];
    const filters: FilterExpr[] = [{ k: 'kind', op: 'IN', v: [...ENTRY_SPAN_KINDS] }, ...only];
    return spanChartHref({ aggs: [m], root: { join: 'AND', filters }, service: scope.service || undefined, range, cluster });
  };
  if (run.isError) return <Failed message={parseRunError(run.error).message} onRetry={() => void run.refetch()} />;
  if (!d) return <Spinner label={t('mxTile.loading', lang)} />;
  const notes = [
    cluster ? tf('mxRed.allClusters', lang, { cluster }) : '',
    d.since ? tf('mxRed.since', lang, { time: tsShort(d.since) }) : '',
  ].filter(Boolean);
  const tile = (l: SpanREDLine, m: RedMeasure) => redTile(l, m, d.times);
  return (
    <>
      {notes.length > 0 && <div role="status" className="text-xs text-status-warn">{notes.join(' · ')}</div>}
      {redEmpty(d) ? <Empty compact icon={null} title={t('mxRed.noTraffic', lang)}>{t('mxRed.noTrafficHint', lang)}</Empty> : (
        <>
          <Totals service={service} times={d.times} charts={RED_MEASURES.map(m => ({
            measure: m, tile: tile(d.total, m), unit: redUnit(m, 'ms'), href: href(m, { service }),
            state: <TileState>{t('mxRed.pickService', lang)}</TileState>,
          }))} />
          <Groups {...v} tiles={d.groups.flatMap(l => tile(l, measure) ?? [])} times={d.times} unit={redUnit(measure, 'ms')} total={d.groupsTotal}
            notes={[
              d.minCalls ? tf('mxRed.minCalls', lang, { n: fmtCount(d.minCalls) }) : '',
              d.rankPool ? tf('mxRed.pool', lang, { n: fmtCount(d.rankPool) }) : '',
            ]}
            hrefOf={value => href(measure, scopeOf(service, by, value))} busy={run.isFetching} />
        </>
      )}
    </>
  );
}

function Failed({ message, onRetry }: { message: string; onRetry: () => void }) {
  const lang = useLang();
  return (
    <Empty compact icon={null} title={t('mxRed.error', lang)}
      action={<Button type="button" variant="outline" size="sm" onClick={onRetry}>{t('mxTile.retry', lang)}</Button>}>
      {message}
    </Empty>
  );
}
