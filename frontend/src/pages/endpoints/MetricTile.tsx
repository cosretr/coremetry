import { lazy, Suspense, useMemo, type ReactNode } from 'react';
import { msSyncKey } from '@/lib/chart/syncNamespace';
import { Spinner } from '@/components/Spinner';
import { timeRangeToNs } from '@/lib/utils';
import { RED_CHART_HEIGHT, redSeriesColor } from '@/lib/chart/redChart';
import type { ChartTimeRegion } from '@/lib/chart/overlays';
import type { SpanMetricSeries, TimeRange } from '@/lib/types';
import { ChartHeadSlot } from '@/components/coremetry/SeriesKey';
import { useChartExplore } from '@/lib/chart/useChartExplore';
import { t, useLang } from '@/lib/i18n'; // v0.10.2305 — boş durum arayüz dilinde

// MetricTile — one of the /endpoint page's three RED series cards
// (v0.9.839; promoted verbatim from the retired sparkline modal in
// Endpoints.tsx, where it was added in v0.5.391 / v0.9.819). Its data
// comes from series.ts, which explains why there is no fetch here.
//
// v0.9.819 — chart engine is CorePanel, not the v1 uPlot body: two
// engines on one screen means two tooltips, two legends and — worse —
// two crosshair-sync namespaces (v0.9.789: the v1 body keeps x in
// SECONDS, CorePanel in MILLISECONDS; a mixed group puts the cursor
// 1000× off).
//
// LAZY: a static @grafana/* import would add ~1MB to this route's
// vendor chunk.
const CorePanelMultiLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));

export function MetricTile({
  label, series, unit, role, storageKey, range,
  emptyLabel, onZoom, onZoomReset, regions, chartPicker, bridgeNullRuns, pending, exploreHref,
}: {
  /** Kartın TEK başlığı (grafik paneli başlığı). 2026-12-19 (tasarım turu E2): büyük sayı + alt
   *  satır + dış çerçeve kalktı — aynı sayılar hemen üstteki RED karo şeridinde. */
  label: string;
  series: SpanMetricSeries[]; unit?: string;
  /** Role comes from the CALLER, never guessed from the label. */
  role?: 'data' | 'error' | 'success' | 'muted';
  storageKey: string;
  range?: TimeRange;
  /** Empty-state override — says WHY there is nothing to draw. */
  emptyLabel?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  // v0.9.1044 (Ş3 paritesi) — operatör olayları chart-İÇİ bölge olarak
  // gelir (sayfa TEK fetch atar, eventRegions çevirir).
  regions?: ChartTimeRegion[];
  /** v0.10.1199 — grafik başlık satırında seçici (gecikme kartı: p50/p95/p99). */
  chartPicker?: ReactNode;
  /** v0.10.2673 — ≤ bu kadar ardışık değersiz kova köprülenir (CorePanel
   *  bridgeNullRuns); verilmezse SIKI doktrin (her null kırar). */
  bridgeNullRuns?: number;
  /** v0.10.2689 — ilk yükleme: "veri yok" yazısı yerine yükleniyor (Overview kartlarıyla aynı). */
  pending?: boolean;
  /** v0.10.2689 — grafiğe tık / ⋯ menüsü: aynı seri Explore'da (Service Overview ile aynı jest). */
  exploreHref?: string;
}) {
  const lang = useLang();
  const explore = useChartExplore(exploreHref);
  const bounds = useMemo(() => {
    if (!range) return null;
    return timeRangeToNs(range);
  }, [range]);
  // The x axis is pinned to the QUERY window (v0.9.725): with sparse
  // data the axis would otherwise shrink to fit and the three tiles
  // would show three different time spans — at which point the synced
  // crosshair lies.
  const xRange = useMemo(
    () => (bounds ? { from: bounds.from / 1e9, to: bounds.to / 1e9 } : null),
    [bounds]);
  // 2026-12-21 — sabit seri renkleri (redSeriesColor); çok serili kart (P50 · P95 · P99)
  // seri başına bir öğe, tek serili kart eskisi gibi kart adıyla.
  const items = useMemo(() => (series.length > 1
    ? series.map(s => ({ name: s.groupKey[0] ?? label, role: role ?? ('data' as const), color: redSeriesColor(s.groupKey[0]), series: [s] }))
    : [{ name: label, role: role ?? ('data' as const), color: redSeriesColor(series[0]?.groupKey[0]), series }]), [series, label, role]);
  const hasData = series.length > 0 && series[0].points.length > 0;
  // 2026-12-19 (E2) — kart TEK yüzey: panelin kendi kartı (.card), başlığı ve ⋯ menüsü. Seçici
  // panelin başlık satırına, ⋯ düğmesinin soluna oturur (CorePanel'de başlık yuvası yok).
  return (
    <div className="red-card">
      <Suspense fallback={<div className="card" style={{ height: RED_CHART_HEIGHT, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
        <CorePanelMultiLazy
          title={label}
          storageKey={`endpoint-detail-${storageKey}`}
          height={RED_CHART_HEIGHT}
          unit={unit}
          xRange={xRange}
          // The '-ms' suffix is the ENGINE NAMESPACE (v0.9.789).
          syncKey={msSyncKey('endpoint-detail')}
          emptyReason={hasData ? undefined : (emptyLabel ?? t('ep.tileEmpty', lang))}
          items={items}
          regions={regions}
          onZoom={onZoom}
          onZoomReset={onZoomReset}
          bridgeNullRuns={bridgeNullRuns}
          loading={pending}
          // v0.10.2689 — her RED kartında: eksen 0'dan (18–24 ms oynama dalga gibi
          // görünmesin), tek serili kartta işe yaramayan "Series (1)" düğmesi yok.
          zeroBase
          hideLegend={series.length <= 1}
          {...explore} />
      </Suspense>
      {chartPicker && (
        <ChartHeadSlot>{chartPicker}</ChartHeadSlot>
      )}
    </div>
  );
}
