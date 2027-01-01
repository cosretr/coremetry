// pages/metrics/DiscoverTab — v0.10.1865 (Metrics Explorer Faz 2 dilim 2.5;
// mockup görünüm 3 "Keşif / kardinalite"; operatör S3 + S10).
//
// Üç bölge:
//   1. Özet satırı + "Yüksek kardinalite." uyarısı (tek metrik ≥ %30).
//   2. Metrikler (seri sayısına göre, ilk 50): ad araması SUNUCUDA
//      (kardinalite `match[]` + ad zarfı), tür süzgeci; satır → Sorgu
//      sekmesinde açılır (S3 — Explore v2 P5 aşıldı; gerçek bağlantı, yeni
//      sekme çalışır).
//   3. Etikete göre gez (etiket → değerler → "bu değerle süz") + en pahalı
//      sorgular (admin / editor; açılınca okunur).
// Herkes okur (S10): kardinalite paylaşılan 10 dk önbellekten. ClickHouse'ta
// kardinalite uçları {supported:false} → neden yazılır, metrik listesi ad
// aramasıyla sürer, CH kardinalitesi için Sistem › Cardinality bağlantısı.
// Polling yok; staleTime = sunucu TTL'i.
//
// 2026-12-28 — varsayılan görünüm Grafikler (BrowseCharts); tablolar "Liste ve
// kardinalite" görünümünde aynen. Seri ya da etiket süzgeci taşıyan bağlantı
// listeyi açar: o süzgeçler yalnız orada geçerli.
import { readErrorMessage } from '@/lib/readError';
import { useMemo, useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { Badge } from '@/components/shadcn/badge';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { KindBadge } from '@/components/coremetry/metrics';
import { api } from '@/lib/api';
import { useDebouncedValue } from '@/lib/perf/useDebouncedValue';
import type { MetricsCapabilities, MetricsTSDBEntry, MetricsTopQuery } from '@/lib/types';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { readUrlParams } from '@/lib/urlParams';
import { CARDINALITY_TOPN, cardinalityOptions } from './tileRun';
import { BrowseCharts } from './BrowseCharts';
import { SpanCharts } from './SpanCharts';
import {
  applyBrowse, applyDiscover, BROWSE_URL, decodeDiscover, fmtCount, fmtShare, highCardinality, labelRows, metricRows, openInExplorerSearch, searchMatch,
  type DiscoverKind, type DiscoverView, type DiscoverLabelRow, type DiscoverMetricRow,
} from '@/lib/metricsExplorer/discover';
import { serverText } from '@/lib/serverText';

const CARD_TTL = 10 * 60_000;
const TOPN = CARDINALITY_TOPN;

const VIEWS: DiscoverView[] = ['charts', 'spans', 'list'];

const KIND_OPTS: { value: DiscoverKind; label: string }[] = [
  { value: 'all', label: 'mx.x.kindAll' }, { value: 'counter', label: 'mx.x.kindCounter' }, { value: 'gauge', label: 'mx.x.kindGauge' }, { value: 'histogram', label: 'mx.x.kindHist' },
];

const METRIC_COLS = (lang: Lang): ColumnDef<DiscoverMetricRow>[] => [
  { id: 'name', label: t('mx.x.cMetric', lang), width: 340, minWidth: 180, priority: 1, sortValue: r => r.name },
  { id: 'kind', label: t('mx.x.cKind', lang), width: 130, minWidth: 90, priority: 2, sortValue: r => r.kind },
  { id: 'unit', label: t('mx.x.cUnit', lang), width: 70, minWidth: 56, priority: 3, sortValue: r => r.unit },
  { id: 'series', label: t('mx.x.cSeries', lang), width: 100, minWidth: 80, numeric: true, priority: 1, sortValue: r => r.series ?? -1 },
  { id: 'share', label: t('mx.x.cShare', lang), width: 120, minWidth: 90, numeric: true, priority: 2, sortValue: r => r.share ?? -1 },
  { id: 'help', label: t('mx.x.cHelp', lang), width: 320, minWidth: 140, flex: true, priority: 3, sortValue: r => r.help },
];
const LABEL_COLS = (lang: Lang): ColumnDef<DiscoverLabelRow>[] => [
  { id: 'name', label: t('mx.x.cLabel', lang), width: 200, minWidth: 120, flex: true, priority: 1, sortValue: r => r.name },
  { id: 'values', label: t('mx.x.cValue', lang), width: 90, minWidth: 70, numeric: true, priority: 1, sortValue: r => r.values ?? -1 },
  { id: 'series', label: t('mx.x.cSeries', lang), width: 110, minWidth: 80, numeric: true, priority: 2, sortValue: r => r.series ?? -1 },
];
const VALUE_COLS = (lang: Lang): ColumnDef<MetricsTSDBEntry>[] => [
  { id: 'name', label: t('mx.x.cValue', lang), width: 220, minWidth: 120, flex: true, priority: 1, sortValue: r => r.name },
  { id: 'value', label: t('mx.x.cSeries', lang), width: 110, minWidth: 80, numeric: true, priority: 1, sortValue: r => r.value },
  { id: 'act', label: '', width: 120, minWidth: 100, priority: 1, kind: 'actions' },
];
const TOPQ_COLS = (lang: Lang): ColumnDef<MetricsTopQuery>[] => [
  { id: 'query', label: t('mx.x.cQuery', lang), width: 420, minWidth: 200, flex: true, priority: 1, sortValue: r => r.query },
  { id: 'count', label: t('mx.x.cCount', lang), width: 80, minWidth: 64, numeric: true, priority: 1, sortValue: r => r.count ?? 0 },
  { id: 'avg', label: t('mx.x.cAvg', lang), width: 90, minWidth: 72, numeric: true, priority: 1, sortValue: r => r.avgDurationSeconds ?? 0 },
];

export interface DiscoverTabProps {
  /** Sayfa aralığı, unix ns (yalnız Grafikler görünümü okur). */
  from: number;
  to: number;
  cluster: string;
  caps?: MetricsCapabilities;
  canEdit: boolean;
}

export function DiscoverTab({ from, to, cluster, caps, canEdit }: DiscoverTabProps) {
  const lang = useLang();
  const metricCols = useMemo(() => METRIC_COLS(lang), [lang]);
  const labelCols = useMemo(() => LABEL_COLS(lang), [lang]);
  const valueCols = useMemo(() => VALUE_COLS(lang), [lang]);
  const topqCols = useMemo(() => TOPQ_COLS(lang), [lang]);
  const [sp, setSearchParams] = useSearchParams();
  const p = decodeDiscover(sp);
  const set = (patch: Parameters<typeof applyDiscover>[1]) => setSearchParams(prev => applyDiscover(prev, patch), { replace: true });
  const { dview } = readUrlParams(sp, BROWSE_URL);
  const view: DiscoverView = p.match || p.label ? 'list' : dview;
  const charts = view !== 'list';
  const setView = (v: DiscoverView) =>
    setSearchParams(prev => applyBrowse(prev, v === 'list' ? {} : { match: '', label: '' }, { dview: v, dfam: '' }), { replace: true });
  const [search, setSearch] = useState(p.q);
  useEffect(() => { setSearch(p.q); }, [p.q]);
  const dq = useDebouncedValue(search.trim(), 300);
  useEffect(() => { if (!charts && dq !== p.q) set({ q: dq }); }, [dq]); // eslint-disable-line react-hooks/exhaustive-deps -- yalnız debounce sonucu yazılır
  const clusterArg = cluster || undefined;
  // Grafikler ağır metriği bu listeden tanır: arama yazdıkça yeniden okunmasın.
  const match = charts ? undefined : searchMatch(p.q, p.match);

  const card = useQuery(cardinalityOptions(match, clusterArg));
  const names = useQuery({
    queryKey: ['mx-disc-names', p.q, p.service, clusterArg ?? ''],
    queryFn: ({ signal }) => api.metricNamesSearch(p.service, p.q || undefined, TOPN, 0, undefined, { cluster: clusterArg, signal }),
    staleTime: 60_000,
  });
  const focus = useQuery({
    queryKey: ['mx-disc-focus', p.label, p.match, clusterArg ?? ''],
    queryFn: ({ signal }) => api.metricsDiscoverCardinality({ topN: TOPN, focusLabel: p.label, match: p.match || undefined, cluster: clusterArg }, signal),
    enabled: !!p.label,
    staleTime: CARD_TTL,
  });
  const [topOpen, setTopOpen] = useState(false);
  const topq = useQuery({
    queryKey: ['mx-disc-topq'],
    queryFn: ({ signal }) => api.metricsDiscoverTopQueries({ topN: 10 }, signal),
    enabled: topOpen && canEdit,
    staleTime: 30_000,
  });

  const cd = card.data;
  const stats = cd && cd.supported ? cd.stats : undefined;
  const unsupported = cd && !cd.supported ? serverText(cd.reason, cd.reasonMsg, lang) ?? null : null;
  const rows = metricRows(stats, names.data?.names ?? [], p.kind);
  const hc = !p.q && !p.match ? highCardinality(stats) : null;
  const labels = labelRows(stats);
  const seriesCounts = new Map((stats?.seriesCountByMetricName ?? []).map(e => [e.name, e.value]));
  const fd = focus.data;
  const values = fd && fd.supported ? fd.stats.seriesCountByFocusLabelValue : [];
  // undefined = seri sayıları yüklenmedi: ağır metrik bilinmeden çizilmez.
  const seriesOf = card.isLoading ? undefined : (name: string) => seriesCounts.get(name) ?? 0;
  const source = caps?.source === 'clickhouse' ? 'ClickHouse' : 'VictoriaMetrics';
  const tq = topq.data && topq.data.supported ? (topq.data.queries.topByAvgDuration.length ? topq.data.queries.topByAvgDuration : topq.data.queries.topByCount) : [];

  // v0.10.2589 (operator-reported) — gövde gri sayfa zemininde çıplak kalıyordu;
  // Query sekmesindeki gibi beyaz kart yüzeyi (tab gövdesi beyaz yüzeyde kuralı).
  return (
    <div className="flex flex-col gap-3 rounded-lg border bg-card px-3 py-3">
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
      <SegmentedControl<DiscoverView> size="sm" aria-label={t('mxBrowse.view', lang)} value={view} onChange={setView}
        options={VIEWS.map(v => ({ value: v, label: t(`mxBrowse.view.${v}`, lang) }))} />
      <p className="text-sm">
        {stats ? (
          <>
            <b className="tabular-nums">{fmtCount(stats.totalSeries)}</b> {t('mx.x.activeSeries', lang)} · <b className="tabular-nums">{fmtCount(names.data?.total)}</b> {t('mx.x.metricNames', lang)} ·{' '}
            <b className="tabular-nums">{fmtCount(stats.totalLabelValuePairs)}</b> {t('mx.x.pairs', lang)}
            <span className="text-muted-foreground"> · {(cd?.supported && cd.date) || t('mx.x.today', lang)} · {tf('mx.x.cacheSrc', lang, { source })}{cluster ? tf('mx.x.scope', lang, { c: cluster }) : ''}</span>
          </>
        ) : unsupported ? (
          <span className="text-muted-foreground">{t('mx.x.noCard', lang)} {unsupported}. {t('mx.x.listGoesOn', lang)}{caps?.source === 'clickhouse' ? <>{t('mx.x.chCard', lang)} <Link className="text-[var(--accent2)] hover:underline" to="/system/cardinality">{t('mx.x.sysCard', lang)}</Link></> : null}.</span>
        ) : card.isError ? (
          <span className="text-status-critical">{t('mx.x.cardFail', lang)} {readErrorMessage(card.error, lang, true, true)}</span>
        ) : <span className="text-muted-foreground">{t('mx.x.cardLoading', lang)}</span>}
      </p>
      </div>
      {hc && (
        <div role="status" className="flex flex-wrap items-center gap-2 rounded-md border border-status-warn-border bg-status-warn-bg px-3 py-1.5 text-xs">
          <b>{t('mx.x.highCard', lang)}</b>
          <span><span className="font-mono">{hc.metric}</span> {tf('mx.x.aloneSeries', lang, { n: fmtCount(hc.series), share: fmtShare(hc.share) })}</span>
          <span className="flex-1" />
          <Button type="button" variant="link" size="xs" className="h-auto px-0"
            onClick={() => set({ match: `{__name__="${hc.metric}"}`, label: '' })}>{t('mx.x.openLabels', lang)}</Button>
        </div>
      )}

      {view === 'charts' && <BrowseCharts from={from} to={to} cluster={cluster} seriesOf={seriesOf} />}
      {view === 'spans' && <SpanCharts from={from} to={to} cluster={cluster} caps={caps} seriesOf={seriesOf} />}
      {view === 'list' && (
      <div className="grid gap-3 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <div className="flex min-w-0 flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <Input value={search} onChange={e => setSearch(e.target.value)} placeholder={t('mx.x.searchMetricPh', lang)} aria-label={t('mx.x.searchMetric', lang)} className="h-8 w-64 bg-field dark:bg-field" />
            <SegmentedControl<DiscoverKind> size="sm" aria-label={t('mx.x.cKind', lang)} value={p.kind} onChange={kind => set({ kind })} options={KIND_OPTS.map(o => ({ ...o, label: t(o.label, lang) }))} />
            {p.service && (
              <Badge variant="outline" className="gap-1">{t('mx.x.svcChip', lang)} {p.service}
                <Button type="button" variant="ghost" size="icon-xs" className="size-4" aria-label={t('mx.x.rmSvc', lang)} onClick={() => set({ service: '' })}><X aria-hidden="true" /></Button>
              </Badge>
            )}
            {p.match && (
              <Badge variant="outline" className="gap-1 font-mono">{p.match}
                <Button type="button" variant="ghost" size="icon-xs" className="size-4" aria-label={t('mx.x.rmSeries', lang)} onClick={() => set({ match: '' })}><X aria-hidden="true" /></Button>
              </Badge>
            )}
            <span className="flex-1" />
            <span className="text-xs text-muted-foreground">{stats ? tf('mx.x.byCountTop', lang, { n: TOPN }) : tf('mx.x.byNameTop', lang, { n: TOPN })}</span>
          </div>
          {/* v0.10.2589 — dar ekranda sütunlar ızgara hücresini aşıp sağdaki etiket tablosunun üstüne biniyordu: kaydırma kabı. */}
          <div className="min-w-0 overflow-x-auto">
          <DataTable<DiscoverMetricRow> storageKey="metrics-discover-metrics" columns={metricCols} rows={rows} ariaLabel={t('mx.x.metricsByCount', lang)}
            getRowKey={r => r.name}
            getRowHref={r => `/metrics${openInExplorerSearch(sp, r)}`}
            sort={{ initial: stats ? { id: 'series', dir: 'desc' } : { id: 'name', dir: 'asc' } }}
            state={card.isLoading || names.isLoading ? { kind: 'loading' }
              : names.isError && !stats ? { kind: 'error', onRetry: () => void names.refetch(), error: names.error }
                : p.q || p.kind !== 'all' || p.match || p.service ? { kind: 'no-match', message: t('mx.x.noMatchRelax', lang) }
                  : { kind: 'empty', message: t('mx.x.noMetricApps', lang) }}
            renderCell={(r, c) => {
              switch (c.id) {
                case 'name': return <span className="font-mono" title={r.name}>{r.name}</span>;
                case 'kind': return <KindBadge kind={r.kind} estimated={r.estimated} />;
                case 'unit': return r.unit || '—';
                case 'series': return fmtCount(r.series);
                case 'share': return r.share === undefined ? '—' : (
                  <span className="inline-flex items-center gap-1.5">
                    <meter min={0} max={1} value={r.share} className="h-1.5 w-12" aria-hidden="true" />{fmtShare(r.share)}
                  </span>
                );
                case 'help': return r.help ? <span title={r.help}>{r.help}</span> : <span className="text-muted-foreground">{t('mx.x.noDesc', lang)}</span>;
              }
              return null;
            }} />
          </div>
        </div>

        <div className="flex min-w-0 flex-col gap-2">
          <DataTable<DiscoverLabelRow> storageKey="metrics-discover-labels" columns={labelCols} rows={labels} ariaLabel={t('mx.x.byLabel', lang)}
            getRowKey={r => r.name}
            openRow={{ isOpen: r => r.name === p.label, onActivate: r => set({ label: r.name === p.label ? '' : r.name }) }}
            sort={{ initial: { id: 'series', dir: 'desc' } }}
            state={card.isLoading ? { kind: 'loading' } : card.isError ? { kind: 'error', error: card.error, onRetry: () => { void card.refetch(); } } : { kind: 'empty', message: unsupported ? tf('mx.x.noLabelNav', lang, { r: unsupported }) : t('mx.x.noLabel', lang) }}
            renderCell={(r, c) => {
              switch (c.id) {
                case 'name': return <span className="inline-flex items-center gap-1.5 font-mono">{r.name}{r.high && <Badge variant="outline" className="border-status-warn-border text-status-warn">{t('mx.x.high', lang)}</Badge>}</span>;
                case 'values': return fmtCount(r.values);
                case 'series': return fmtCount(r.series);
              }
              return null;
            }} />
          {p.label && (
            <section aria-label={tf('mx.x.valuesOfLabel', lang, { l: p.label })} className="flex flex-col gap-1.5">
              <h3 className="text-sm font-semibold"><span className="font-mono">{p.label}</span> {t('mx.x.valuesWord', lang)} <span className="font-normal text-muted-foreground">{t('mx.x.byCount', lang)}</span></h3>
              <DataTable<MetricsTSDBEntry> storageKey="metrics-discover-values" columns={valueCols} rows={values} ariaLabel={tf('mx.x.valuesOfLabel', lang, { l: p.label })}
                getRowKey={r => r.name}
                sort={{ initial: { id: 'value', dir: 'desc' } }}
                state={focus.isLoading ? { kind: 'loading' } : focus.isError ? { kind: 'error', onRetry: () => void focus.refetch(), error: focus.error } : { kind: 'empty', message: t('mx.x.noValue', lang) }}
                renderCell={(r, c) => {
                  switch (c.id) {
                    case 'name': return <span className="font-mono" title={r.name}>{r.name}</span>;
                    case 'value': return fmtCount(r.value);
                    case 'act': return (
                      <Button type="button" variant="link" size="xs" className="h-auto px-0"
                        onClick={() => set({ match: `{${p.label}=${JSON.stringify(r.name)}}` })}>{t('mx.x.filterByValue', lang)}</Button>
                    );
                  }
                  return null;
                }} />
            </section>
          )}
          {canEdit ? (
            <details className="rounded-md border px-3 py-2 text-sm" onToggle={e => setTopOpen((e.target as HTMLDetailsElement).open)}>
              <summary className="cursor-pointer">{t('mx.x.topq', lang)} <span className="text-muted-foreground">(admin / editor)</span></summary>
              <div className="mt-2">
                {topq.data && !topq.data.supported ? <p className="text-xs text-muted-foreground">{tf('mx.x.none', lang, { r: serverText(topq.data.reason, topq.data.reasonMsg, lang) ?? '' })}</p> : (
                  <DataTable<MetricsTopQuery> storageKey="metrics-discover-topq" columns={topqCols} rows={tq} ariaLabel={t('mx.x.topq', lang)}
                    getRowKey={(r, i) => `${i}:${r.query}`}
                    sort={{ initial: { id: 'avg', dir: 'desc' } }}
                    state={topq.isLoading ? { kind: 'loading' } : topq.isError ? { kind: 'error', onRetry: () => void topq.refetch(), error: topq.error } : { kind: 'empty', message: t('mx.x.noRecord', lang) }}
                    renderCell={(r, c) => {
                      switch (c.id) {
                        case 'query': return <span className="font-mono" title={r.query}>{r.query}</span>;
                        case 'count': return fmtCount(r.count);
                        case 'avg': return r.avgDurationSeconds !== undefined ? `${Math.round(r.avgDurationSeconds * 1000)} ms` : '—';
                      }
                      return null;
                    }} />
                )}
              </div>
            </details>
          ) : (
            <p className="text-xs text-muted-foreground">{t('mx.x.topqRole', lang)}</p>
          )}
        </div>
      </div>
      )}
    </div>
  );
}
