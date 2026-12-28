// SpanModeSections — v0.10.2695. Endpoint sayfasının SPAN kipi: sekiz karo +
// önceki pencere farkı ve üç RED grafiği (gecikme avg / p95 / p99 seçicili).
// EndpointDetail.tsx'in yerel parçalarıydı; yeni görünüm (entityTrio) düğmesiz
// tek görünüm olunca (v0.10.2694) oradan ulaşılamıyordu. İki sayfa AYNI
// bileşeni ve AYNI satır okumasını (spanRow.ts) kullanır. Metrik kipinin
// ikizi: MetricModeSections.tsx.
//
// Ek seri okuması YOK: grafikler satırın kendi sparkline dizilerinden (series.ts).
import { useMemo } from 'react';
import { LinkButton, StatTile } from '@/components/ui';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { Spinner } from '@/components/Spinner';
import { TrendDelta } from '@/components/TrendDelta';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { decimal } from '@/lib/format/number';
import { errorTone } from '@/lib/format/tone';
import { fmtNum, timeRangeToNs } from '@/lib/utils';
import { secondSeries, useSecondTrend } from '@/lib/secondTrend';
import { LAT_QS, type LatQ } from '@/lib/httpMetrics';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { EndpointRow, SpanMetricSeries, TimeRange } from '@/lib/types';
import { spanChartHref, type SpanChartAgg } from '@/pages/explore/spanChartHref';
import { t, tf, useLang } from '@/lib/i18n';
import { endpointScopeMethod, type EndpointRef } from './endpointParam';
import { endpointIdentityFilter } from './links';
import { MetricTile } from './MetricTile';
import { bucketsToSeries } from './series';
import { dbTrendPanelTitle } from '@/pages/databases/trendBucket';
import { dbTrendBridgeBuckets } from '@/pages/databases/trendGrid';
import type { SpanFailKey } from './spanRow';

/** Span kipinin RED şeridi. Satır yoksa nedenini söyler, sayı uydurmaz. Yüzeyi (kart) çağıran verir. */
export function SpanREDStrip({ row, pending, fail, compare, onToggleCompare }: {
  row: EndpointRow | undefined; pending: boolean; fail?: SpanFailKey; compare: boolean; onToggleCompare: () => void;
}) {
  const lang = useLang();
  if (pending && !row) return <Spinner />;
  if (!row) return <div className="field-hint" role={fail ? 'alert' : undefined}>{t(fail ?? 'ep.span.noRow', lang)}</div>;
  const tone = errorTone(row.errorRate);
  const delta = (cur: number, prior: number | undefined, kind: 'neutral' | 'lowerBetter' = 'lowerBetter') =>
    (compare ? <TrendDelta cur={cur} prior={prior} kind={kind} zeroPrior="new" /> : null);
  return (
    <div style={{ marginBottom: 14 }}>
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(104px, 1fr))', gap: 8 }}>
        <StatTile label={t('ep.tile.calls', lang)}>{fmtNum(row.calls)}{delta(row.calls, row.priorCalls, 'neutral')}</StatTile>
        {/* v0.10.2210 (operatör) — "listede yeni" rozeti yok: önceki 0 / yoksa delta çizilmez. */}
        <StatTile label={t('ep.tile.errors', lang)} tone={tone}>{fmtNum(row.errors)}{delta(row.errors, row.priorErrors || undefined)}</StatTile>
        <StatTile label={t('ep.tile.errRate', lang)} tone={tone}>{percent(row.errorRate, lang, { from: 'pct', digits: 2 })}</StatTile>
        {row.reqPerMin != null && <StatTile label={t('ep.tile.rpm', lang)}>{decimal(row.reqPerMin, lang)}</StatTile>}
        <StatTile label={t('ep.tile.avg', lang)}>{duration(row.avgMs, lang)}{delta(row.avgMs, row.priorAvgMs)}</StatTile>
        {row.p50Ms != null && <StatTile label={'P50'}>{duration(row.p50Ms, lang)}</StatTile>}
        {row.p95Ms != null && <StatTile label={'P95'}>{duration(row.p95Ms, lang)}</StatTile>}
        <StatTile label={'P99'}>{duration(row.p99Ms, lang)}{delta(row.p99Ms, row.priorP99Ms)}</StatTile>
      </div>
      <LinkButton onClick={onToggleCompare} title={t('ep.compareNumTitle', lang)} style={{ fontSize: 11, marginTop: 6 }}>
        {t(compare ? 'ep.compareOn' : 'ep.compareOff', lang)}
      </LinkButton>
    </div>
  );
}

/** Span kipinin üç grafiği: istek, hata yüzdesi, seçicili gecikme. Grafiğe tık → Explore (aynı kimlik süzgeci). */
export function SpanCharts({ row, pending, fail, refObj, entry, range, env, cluster, latQ, onLatQ, regions, onZoom, onZoomReset }: {
  row: EndpointRow | undefined; pending: boolean; fail?: SpanFailKey;
  refObj: EndpointRef; entry?: 'rpc'; range: TimeRange; env: string; cluster: string;
  latQ: LatQ; onLatQ: (v: LatQ) => void;
  regions?: ChartTimeRegion[]; onZoom?: (fromUnixSec: number, toUnixSec: number) => void; onZoomReset?: () => void;
}) {
  const lang = useLang();
  const series = useMemo(
    () => (row ? bucketsToSeries(row, range) : { calls: [], errors: [], p99: [], avg: [], p50: [], p95: [] }),
    [row, range]);
  const method = endpointScopeMethod(refObj, entry);
  // ≤ 10 dk: istek ve hata 1 saniyelik (lib/secondTrend.ts). Şekil grubu ve cluster
  // süzgeci ham okumada karşılıksız; o hâlde satırın kendi kovaları çizilir.
  // Pencere satırla birlikte tazelenir (göreli aralık her çağrıda kayar).
  const win = useMemo(() => { void row; return timeRangeToNs(range); }, [row, range]);
  const seconds = useSecondTrend(row && !refObj.sig && !cluster
    ? { kind: 'endpoint', service: refObj.service, path: refObj.path, env, rpc: entry === 'rpc', method } : null, win.from, win.to);
  const sec = useMemo(() => secondSeries(seconds), [seconds]);
  const one = (key: string, points: SpanMetricSeries['points']): SpanMetricSeries[] => [{ groupKey: [key], points }];
  const href = (agg: SpanChartAgg) => spanChartHref({
    aggs: [agg], service: refObj.service, range, env, cluster,
    root: { join: 'AND', filters: [endpointIdentityFilter({ service: refObj.service, path: refObj.path, sig: !!refObj.sig, entry }),
      ...(method ? [{ k: 'http.method', op: '=' as const, v: [method] }] : [])] },
  });
  // Kova genişliği başlıkta (/database ve /external detayıyla aynı).
  const title = (base: string, fine = false) => dbTrendPanelTitle(base, fine ? 1 : row?.sparkStepSec, lang);
  const common = { range, regions, pending, emptyLabel: row ? undefined : t(fail ?? 'ep.span.notInWindow', lang), onZoom, onZoomReset };
  return (
    <div className="ov-grid ov-charts-3 ov-mb red-cards">
      <MetricTile label={title(t('ep.tile.calls', lang), !!sec)} storageKey="calls" series={sec ? one('calls', sec.calls) : series.calls} unit="reqps" exploreHref={href('rate')} {...common} />
      <MetricTile label={title(t('ep.tile.errors', lang), !!sec?.errorPct)} storageKey="errors" series={sec?.errorPct ? one('errors', sec.errorPct) : series.errors} unit="percent" role="error" exploreHref={href('error_rate')} {...common} />
      <MetricTile label={title(tf('ep.span.lat', lang, { q: latQ === 'avg' ? t('ep.tile.avg', lang) : latQ.toUpperCase() }))} storageKey={latQ}
        chartPicker={<SegmentedControl<LatQ> size="sm" aria-label={t('hm.latQ', lang)} value={latQ} onChange={onLatQ}
          options={LAT_QS.map(value => ({ value, label: value === 'avg' ? t('login.http.avg', lang) : value }))} />}
        series={series[latQ]} bridgeNullRuns={dbTrendBridgeBuckets(row?.sparkStepSec)} unit="ms" exploreHref={href(latQ)} {...common} />
    </div>
  );
}
