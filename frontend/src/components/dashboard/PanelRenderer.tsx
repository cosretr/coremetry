import { queryErrorMessage, readErrorRaw } from '@/lib/readError';
import { useKept } from '@/lib/useKept';
import { durationSec } from '@/lib/format/duration';
import { SPAN_SETTLE_NS, statWindow, type StatWindow } from './statWindow';
import { useEffect, useState, useMemo } from 'react';
import { bandThresholdLines } from '@/lib/chart/thresholdLines';
import type { PanelThresholdBand } from '@/lib/types';
import { api } from '@/lib/api';
import type {
  Panel, MetricPanelConfig, SpanMetricPanelConfig, StatPanelConfig, GaugePanelConfig, MarkdownPanelConfig,
  HeatmapPanelConfig, HistogramResult, LatencyHeatmap as HeatmapData, PromqlPanelConfig,
  SpanMetricSeries, TimeRange, PanelHeight, TopNPanelConfig, PanelVizType,
 TailPoint } from '@/lib/types';
import { timeRangeToNs, substituteVars, fmtFixed, fmtPct } from '@/lib/utils';
import { fmtSmart } from '@/lib/chartFmt';
import { wideSplitParam } from '@/lib/splitKeys';
import { normalizeUnit } from '@/lib/units'; // v0.10.506 (D9)
import type { MetricResultMeta, SpanMetricExactFields } from '@/lib/types';
import { useLang, t, tf, uiT } from '@/lib/i18n';
import { MetricResultNotice } from '@/components/coremetry/metrics/MetricResultNotice'; // v0.10.1836
import { lazy, Suspense } from 'react';

// v0.9.758 (operatör "önerinle devam" — Grafana deneyimi #1) — dashboard
// LINE panelleri CorePanel'de: "her yerde aynı grafik"in son büyük
// istisnası buydu; Explore'dan pinlenen panel artık pinlendiği gibi
// görünür.
//
// v0.9.796 (mockup onaylı) — BAR ve ALAN da bu hattan geçiyor. Ayrı SVG
// motorunda kalmalarının görünür bedeli vardı: eski SVG motorunda drag-zoom
// YOK, imleç senkronu YOK, lejant istatistiği YOK. Aynı dashboard'da bir
// çizgi panelini sürükleyip yakınlaştırmak çalışırken yanındaki bar paneli
// hiç tepki vermiyordu. Geçişle üçü birden GELİYOR — mockup'ın vaadi ise
// imleç-altı değer satırının kalkıp bilginin tooltip (üst-8, Shift+tık
// sabitler) + istatistik lejantına taşınması.
//
// v0.9.808 — YIĞIN AİLESİ de bu hattan geçiyor: stacked-area CorePanel'in
// 'stacked'ına, stacked-bar yeni 'stacked-bars' markına düşer. Beş markın
// beşi de v2'de, yani dashboard'da artık iki farklı grafik motoru YOK.
//
// v0.9.844 — MOTOR KAÇIŞ DALI ve onunla birlikte eski SVG motoru
// (DashboardViz.tsx) SİLİNDİ (operatör onayı: "eski motoru tamamen
// sök"). Bu fonksiyonda artık dallanma YOK: her mark, her panel tipi,
// tek motor.
// stat/gauge/heatmap/markdown hâlâ kapsam dışı — onlar zaman serisi değil.
const DashCorePanelLazy = lazy(() =>
  import('@/components/chart/corePanelEntry').then(m => ({ default: m.CorePanelMulti })));
// v0.9.946 (D3/Ö25) — MLC'nin kullandığı SAF katlama çekirdeği; ikinci
// bir kopya oran birimlerindeki ortalama/toplam ayrımını bir gün
// kaybederdi (foldTopN.ts sözleşmesi).
import { foldTopN, foldNote, isOthersSeries, exactOthersBlocked, DEFAULT_MAX_SERIES } from '@/lib/chart/foldTopN';

function DashChart({ series, tail, totalSeries, exact, viz = 'line', unit, syncKey, onZoom, onZoomReset, storageKey, height, bands, onFocusChange }: {
  series: import('@/lib/types').SpanMetricSeries[];
  // Sorgu güvenilirliği FAZ 1 — iki aşamalı ilk-N zarfı (sunucu sırası +
  // doğru Diğer); yoksa eski alan bazlı katlama + tail.
  exact?: import('@/lib/types').SpanMetricExactFields;
  // v0.10.1435 — lejantta seçili seriler → panel menüsünün ✨'ı (CorePanel onFocusChange).
  onFocusChange?: (names: string[]) => void;
  // v0.10.147 — sunucu kuyruğu (top-N dışı serilerin ham sum/count'u) +
  // kırpma öncesi toplam; foldTopN/foldNote kesin katlama için.
  tail?: TailPoint[];
  totalSeries?: number;
  // v0.9.808 — dashboard'ın BEŞ markı da buraya gelir; ayıklama yok.
  viz?: PanelVizType;
  unit?: string;
  syncKey?: string;
  onZoom?: (f: number, t: number) => void;
  onZoomReset?: () => void;
  storageKey: string;
  // v0.9.778 — resolved pixel height (panelChartHeight of Panel.height).
  // Absent → the pre-v0.9.778 280.
  height?: number;
  // v0.10.314 (Dilim 2.2) — config'in green/amber/red bantları → yatay
  // eşik çizgileri (tek kapı: bandThresholdLines). Dizi kimliği config
  // metniyle memo'lu: CorePanel inline thresholds dizisinde DESTROY+RECREATE
  // eder (CorePanel.tsx:281 dersi).
  bands?: PanelThresholdBand[];
}) {
  const h = height ?? panelChartHeight();
  // v0.10.1998 (Faz 3 dilim 3.4) — pano çerçevesinin eylemleri CorePanel'in
  // TEK ⋯'üne iner; çerçeve kendi menüsünü bu grafik yaşadıkça çizmez.
  const menuExtra = usePanelMenuHost();
  const frameTitle = usePanelFrameTitle();
  const bandsKey = JSON.stringify(bands ?? []);
  const thresholds = useMemo(() => {
    const lines = bandThresholdLines(JSON.parse(bandsKey) as PanelThresholdBand[]);
    return lines.length ? lines : undefined;
  }, [bandsKey]);
  // v0.9.946 (UX denetimi D3 / Ö25) — "others" KATLAMASI dashboard'a da.
  //
  // foldTopN v0.9.807'de MultiLineChart adaptöründe kalmıştı; DashChart
  // her seriyi çiziyordu. Group-by'lı yüksek-kardinaliteli bir panel
  // (route kırılımı, pod kırılımı) okunmaz bir spagetti + N satırlık
  // lejant oluyordu — ve DAHA KÖTÜSÜ: kırpma OLMADIĞI için dürüstlük
  // notu da yoktu, yani operatör panelin her şeyi gösterip
  // göstermediğini bilemiyordu. Aynı sorgu Explore'da 8 seri + "+N
  // katlandı" notu, dashboard'da 60 çizgi olarak görünüyordu.
  //
  // AYNI saf çekirdek (ikinci bir kopya, oran birimlerinde toplama/
  // ortalama ayrımını bir gün kaybederdi). ≤8 seride foldTopN girdiyi
  // AYNEN döndürür — mevcut panellerin çıktısı bayt-bayt aynı.
  // v0.10.147 — tail: sunucu top-N'in dışında bıraktığı kuyruğun ham
  // toplamı foldTopN'in kendi kuyruğuna eklenir; not GERÇEK toplamdan.
  unit = normalizeUnit(unit); // v0.10.506 (D9) — eksen/hover karo ile aynı sözlük
  // FAZ 1 — exact zarfta sunucunun Diğer'i aynen (yeniden sıralama ve
  // yüzdelik ortalaması yok); not ölçütü, eşik altını ve nedeni yazar.
  const lang = useLang();
  const isExact = !!exact?.exact;
  const folded = foldTopN(series, unit, undefined, isExact ? undefined : tail, isExact ? { points: exact?.others } : undefined);
  const note = isExact
    ? exactTopNNote(exact!, Math.min(series.length, DEFAULT_MAX_SERIES), exactOthersBlocked(series.length, unit), lang)
    : foldNote(totalSeries ?? series.length);
  return (
    <Suspense fallback={<div style={{ height: h, display: 'grid', placeItems: 'center' }}><Spinner /></div>}>
      <DashCorePanelLazy
        title=""
        fullscreenTitle={frameTitle}
        storageKey={storageKey}
        height={h}
        unit={unit}
        viz={toCoreViz(viz)}
        // Kırpma SESSİZ OLAMAZ: notu vermeden katlamak, spagettiyi
        // "temiz panel" sanmakla aynı sınıfa girerdi.
        note={note}
        items={folded.map((s0, i) => ({
          name: s0.groupKey?.length ? s0.groupKey.join(' · ') : `seri ${i + 1}`,
          // Katlanan kuyruk 'muted' rolde: uzun kuyruk sessiz gri kalır
          // (MLC yolundaki davranışın aynısı, seriesRoleColor üzerinden).
          role: isOthersSeries(s0) ? ('muted' as const) : ('data' as const),
          series: [s0],
        }))}
        syncKey={syncKey}
        onZoom={onZoom} onZoomReset={onZoomReset}
        onFocusChange={onFocusChange}
        thresholds={thresholds}
        menuExtra={menuExtra}
      />
    </Suspense>
  );
}
import { LatencyHeatmap } from '../LatencyHeatmap';
import { histogramResultToHeatmap } from './histogramHeatmap';
// v0.9.947 (D4/Ö24) — pano heatmap'inin jest kapısı + pivot linki.
import { heatmapPivotable, heatmapTracesHref } from './heatmapPivot';
import { HeatmapCellExemplars } from '@/components/HeatmapCellExemplars';
import { Spinner } from '../Spinner';
import { effectivePanelStep } from './panelStep';
import { usePanelWidth } from './usePanelWidth';
// v0.9.778 — band palette + the S/M/L pixel map. Shared with PanelEditor so
// the editor's swatch and the panel's paint can never drift apart.
import { THRESHOLD_COLOURS, thresholdTint, panelBoxHeight, panelChartHeight } from './panelChrome';
// v0.9.781 — Top-N bar panel's pure core (single-bucket step, limit clamp,
// row reduction, "+N more"). Lives in its own module so the arithmetic is
// unit-tested without mounting React.
import { topNStep, topNWindowSec, clampTopNLimit, topNRowFilters, exactTopNNote, topNBarView, belowMinCallsNote } from './topN';
// v0.9.796 — mark → motor kararı tek saf yerde (üç panel de aynı çekirdeği
// çağırır; kopya dallanma v0.9.790'da metric panelini geride bırakmıştı).
import { toCoreViz } from './panelViz';
import { tracesPivotHref } from '@/lib/pivotHref';
import { serviceHref } from '@/lib/serviceHref';
import { encodeFilters } from '@/lib/urlState';
import { Link } from 'react-router';
import { usePanelFrameTitle, usePanelMenuHost } from './panelMenuHost';
import { MULTI, plainVars } from '@/lib/dashboardVars';
import { resolvePanelQuery } from '@/lib/metricsExplorer/panelQuery';
import { PROMQL_TABLE_MAX, TOPLIST_DEFAULT, PromqlTableView, PromqlToplistView } from '@/components/coremetry/dashboard/PromqlTableViews';
import { fmtInt } from '@/lib/format/number';

// PanelRenderer dispatches on panel.type. Self-contained — fetches its
// own data, re-fetches when `range` changes. Errors are surfaced inline
// instead of crashing the whole dashboard.
// PanelDataOverride lets a parent (Dashboard.tsx) pre-fetch
// all panels' data in one bundle round-trip and pass each
// result down so the individual panel components skip their
// own fetch. When series is null AND error is undefined the
// override is treated as "not yet bundled — fall through to
// the panel's own fetch path" so partial bundles don't
// blank out the entire grid.
// FAZ 1 — bundle slot'u tekil uçla aynı ilk-N/Diğer alanlarını taşır (SpanMetricExactFields).
export type PanelDataOverride = SpanMetricExactFields & {
  series?: SpanMetricSeries[] | null;
  // v0.10.147 — bundle top-N (16) + kuyruk ön-toplamı: kırpma öncesi
  // toplam ve kırpılan kuyruğun zaman-başı sum/count'u. DashChart'ın
  // "others" katlaması ve notu bunlarla kırpmadan bağımsız kesin.
  totalSeries?: number;
  tail?: TailPoint[];
  // v0.9.459 (dürüstlük A1b) — 50k satır tavanı: alfabetik-son seriler
  // eksik olabilir; panel köşesinde ⚠ ipucu.
  rowsCapped?: boolean;
  // v0.10.1836 — tekil uçla aynı not + meta zarfı (bundle metric slot'u).
  note?: string;
  meta?: MetricResultMeta;
  error?: string;
} | undefined;

// CapHint — v0.9.459: 50k satır tavanı dolduğunda panel köşesi ⚠.
// Şerit değil ipucu: dashboard panelleri yoğun, tooltip nedeni anlatır.
function CapHint() {
  const lang = useLang();
  return (
    <span title={t('ui.t.queryHit50kRow', lang)}
      style={{
        position: 'absolute', top: 6, right: 8, zIndex: 2, cursor: 'help',
        fontSize: 11, color: 'var(--warn)',
      }}>⚠ {t('ui.g.truncated', lang)}</span>
  );
}

export function PanelRenderer({ panel, range, vars, syncKey, onZoom, onZoomReset, dataOverride, onFocusChange }: {
  panel: Panel;
  // v0.10.1435 — zaman serisi panellerinde lejant seçimi (Dashboard ✨ bağlamı).
  onFocusChange?: (names: string[]) => void;
  range: TimeRange;
  // Resolved values for the dashboard's variables (Grafana-style
  // ${name} references in DSL / service / groupBy fields). Empty
  // values cause the referenced predicate line to drop, so a panel
  // with `service.name = "${service}"` and no service picked behaves
  // as "no service filter" rather than failing.
  vars?: Record<string, string>;
  // Cursor-sync key. When set (one key per dashboard), every panel
  // on the page hovers in lockstep — Datadog / Grafana dashboard
  // pattern that turns 8 disconnected charts into one view.
  syncKey?: string;
  // onZoom — drag-to-zoom callback from the underlying chart.
  // Parent (Dashboard.tsx) re-points the global TimeRange so
  // every panel re-fetches for the new window. Receives unix
  // seconds.
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  // Grafana-parite M1 — çift-tık: Dashboard.tsx zoom geri-yığınını pop
  // eder (chart çizen panellere aynen iletilir).
  onZoomReset?: () => void;
  // v0.10.1430 — v0.9.779'un refreshTick sayacı KALDIRILDI: global
  // auto-refresh (lib/autoRefresh.ts) useUrlRange'in `range` kimliğini
  // yeniler; her panelin fetch effect'i zaten [range] bağımlı olduğu için
  // tik'te kendiliğinden yeniden koşar (bundle dışı stat/gauge/heatmap/
  // promql/topN dahil — v0.9.43'ün "donuk stat kutusu" dersi korunur).
  // Pre-fetched data from the dashboard bundle endpoint. When
  // provided, MetricPanel / SpanMetricPanel use it instead of
  // firing their own /api/{metrics,spans}/metric round trip.
  // Stat + markdown panels stay independent — they have their
  // own time-window semantics (stat doubles the window for the
  // prior-period delta) or no data at all.
  dataOverride?: PanelDataOverride;
}) {
  // v0.6.20 — per-panel time range override. When the panel has
  // its own rangeOverride set, it takes precedence over the
  // dashboard's Topbar range. A panel with a 60-day baseline can
  // sit beside a 15-min incident chart on the same dashboard.
  // dataOverride only applies when the panel is using the
  // dashboard's window (otherwise the bundled fetch was for the
  // wrong range); panels with their own override fall back to
  // their independent fetch.
  const effectiveRange = panel.rangeOverride ?? range;
  const effectiveDataOverride = panel.rangeOverride ? undefined : dataOverride;
  // v0.9.778 — S/M/L travels as a COMPONENT PROP, never inside `config`:
  // StatPanel / GaugePanel / HeatmapPanel key their fetch effect on
  // JSON.stringify(cfg), so a height living in config would fire a fresh
  // ClickHouse query every time the operator resized a tile.
  const h = panel.height;
  // v0.10.2001 (dilim 3.8) — çoklu değer yalnız MetricsQL'de =~ olur; diğer
  // alanlar (span DSL, servis, metrik adı) İLK değeri görür.
  const promVars = vars;
  vars = plainVars(vars);
  switch (panel.type) {
    case 'metric':
      return <MetricPanel cfg={applyVarsToMetric(panel.config as MetricPanelConfig, vars)} range={effectiveRange} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} dataOverride={effectiveDataOverride} height={h} onFocusChange={onFocusChange} />;
    case 'spanmetric':
      return <SpanMetricPanel cfg={applyVarsToSpan(panel.config as SpanMetricPanelConfig, vars)} range={effectiveRange} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} dataOverride={effectiveDataOverride} height={h} onFocusChange={onFocusChange} />;
    case 'stat':
      return <StatPanel cfg={applyVarsToStat(panel.config as StatPanelConfig, vars)} range={effectiveRange} height={h} dataOverride={effectiveDataOverride} />;
    case 'gauge':
      return <GaugePanel cfg={applyVarsToGauge(panel.config as GaugePanelConfig, vars)} range={effectiveRange} height={h} dataOverride={effectiveDataOverride} />;
    case 'heatmap':
      return <HeatmapPanel cfg={applyVarsToHeatmap(panel.config as HeatmapPanelConfig, vars)} range={effectiveRange} height={h} />;
    case 'promql':
      return <PromqlPanel cfg={applyVarsToPromql(panel.config as PromqlPanelConfig, promVars)} range={effectiveRange} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} height={h} onFocusChange={onFocusChange} dataOverride={effectiveDataOverride} />;
    // v0.9.781 — non-temporal (ranked bars, no time axis): no syncKey, no
    // onZoom — there is no cursor to sync and no x-range to drag. Carries
    // panelId instead so the dashboard's panel-actions menu can anchor to it
    // (frontend-dashboard-panel skill, step 9).
    case 'topn':
      return <TopNPanel cfg={applyVarsToTopN(panel.config as TopNPanelConfig, vars)} range={effectiveRange} height={h} panelId={panel.id} />;
    case 'markdown':
      // Markdown flows with its text — no fixed height to size.
      return <MarkdownPanel cfg={panel.config as MarkdownPanelConfig} />;
    case 'row':
      // Row markers are layout-only; the dashboard page intercepts them
      // before they get here. This branch is a defensive no-op so a
      // rogue render path doesn't crash the page.
      return null;
    default:
      return <PanelError msg={`Unknown panel type: ${(panel as Panel).type}`} height={panelChartHeight(h)} />;
  }
}

// Variable substitution per panel type. Each function returns a new
// config with ${name} expanded against `vars` in the relevant fields.

function expand(s: string | undefined, vars?: Record<string, string>): string | undefined {
  if (!s || !vars) return s;
  return substituteVars(s, vars);
}

export function applyVarsToMetric(cfg: MetricPanelConfig, vars?: Record<string, string>): MetricPanelConfig {
  if (!vars) return cfg;
  return {
    ...cfg,
    metricName: expand(cfg.metricName, vars) ?? '',
    service:    expand(cfg.service, vars),
    groupBy:    expand(cfg.groupBy, vars),
    filters:    expand(cfg.filters, vars),
    // PromQL mode uses the PromQL-aware expansion (matcher-strip on empty var).
    promql:     cfg.promql ? expandPromqlVars(cfg.promql, vars) : cfg.promql,
  };
}

export function applyVarsToSpan(cfg: SpanMetricPanelConfig, vars?: Record<string, string>): SpanMetricPanelConfig {
  if (!vars) return cfg;
  return {
    ...cfg,
    dsl:     expand(cfg.dsl, vars),
    groupBy: expand(cfg.groupBy, vars),
    filters: expand(cfg.filters, vars),
  };
}

export function applyVarsToStat(cfg: StatPanelConfig, vars?: Record<string, string>): StatPanelConfig {
  if (!vars) return cfg;
  if (cfg.source === 'metric') {
    return { ...cfg, metric: cfg.metric ? applyVarsToMetric(cfg.metric, vars) : cfg.metric };
  }
  return { ...cfg, span: cfg.span ? applyVarsToSpan(cfg.span, vars) : cfg.span };
}

// v0.6.19 — same logic as applyVarsToStat; gauge shares the
// metric/span source pattern. Separate function so future
// gauge-only fields (min/max/thresholds) can pick up variable
// substitution without contaminating the Stat code path.
export function applyVarsToGauge(cfg: GaugePanelConfig, vars?: Record<string, string>): GaugePanelConfig {
  if (!vars) return cfg;
  if (cfg.source === 'metric') {
    return { ...cfg, metric: cfg.metric ? applyVarsToMetric(cfg.metric, vars) : cfg.metric };
  }
  return { ...cfg, span: cfg.span ? applyVarsToSpan(cfg.span, vars) : cfg.span };
}

// v0.9.109 (C2) — expand ${vars} in the heatmap's metric/service/filters,
// same contract as the metric panel (empty var → the shared `expand` helper
// drops the predicate rather than producing service.name = "").
function applyVarsToHeatmap(cfg: HeatmapPanelConfig, vars?: Record<string, string>): HeatmapPanelConfig {
  if (!vars) return cfg;
  return {
    ...cfg,
    metricName: expand(cfg.metricName, vars) ?? '',
    service:    expand(cfg.service, vars),
    filters:    expand(cfg.filters, vars),
  };
}

// v0.9.117 (F4) — expand ${vars} inside a PromQL query. NOT the shared
// line-based `expand` (substituteVars): that DROPS any line whose vars all
// resolve empty, which for a single-line PromQL expression deletes the whole
// query (review MAJOR, v0.9.118). Instead:
//   1. A label matcher whose value IS an empty/unset variable is STRIPPED, so
//      an "(all)"/cleared dashboard variable selects everything — a literal
//      label="" would match only empty-label series, not all.
//   2. Remaining ${var} tokens are substituted in place.
//   3. Dangling commas from a stripped first/last matcher are tidied.
// expandPromqlVars — the PromQL-aware ${var} expansion shared by the PromQL
// panel and the metric panel's PromQL mode (see applyVarsToPromql's rationale).
export function expandPromqlVars(query: string, vars?: Record<string, string>): string {
  if (!vars || !query) return query;
  let q = query.replace(
    /,?\s*[\w.]+\s*(?:=~|!~|=|!=)\s*"\$\{([^}]+)\}"/g,
    (m, name: string) => {
      const v = vars[name];
      if (v == null || v === '') return '';
      // v0.10.2001 (dilim 3.8) — çoklu seçim: regex alternasyonu, = → =~, != → !~.
      if (v.startsWith(MULTI)) {
        return m.replace(/(!?)=(?!~)/, (_x, neg: string) => (neg ? '!~' : '=~'))
          .replace('${' + name + '}', v.slice(MULTI.length));
      }
      return m.replace('${' + name + '}', v);
    },
  );
  q = q.replace(/\$\{([^}]+)\}/g, (_, name: string) => plainVars(vars)?.[name] ?? '');
  return q.replace(/\{\s*,/g, '{').replace(/,\s*\}/g, '}').replace(/,\s*,/g, ',');
}

export function applyVarsToPromql(cfg: PromqlPanelConfig, vars?: Record<string, string>): PromqlPanelConfig {
  if (!vars || !cfg.query) return cfg;
  return { ...cfg, query: expandPromqlVars(cfg.query, vars) };
}

// v0.9.781 — the Top-N panel speaks the same span-query vocabulary as the
// spanmetric panel (dsl + groupBy + filters), so it expands the same three
// fields through the same shared `expand`: an empty variable DROPS its DSL
// line rather than producing service.name = "".
export function applyVarsToTopN(cfg: TopNPanelConfig, vars?: Record<string, string>): TopNPanelConfig {
  if (!vars) return cfg;
  return {
    ...cfg,
    dsl:     expand(cfg.dsl, vars),
    groupBy: expand(cfg.groupBy, vars) ?? '',
    filters: expand(cfg.filters, vars),
  };
}

// ── Metric line chart ───────────────────────────────────────────────────────

function MetricPanel({ cfg, range, syncKey, onZoom, onZoomReset, dataOverride, height, onFocusChange }: {
  cfg: MetricPanelConfig; range: TimeRange; syncKey?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  dataOverride?: PanelDataOverride;
  height?: PanelHeight;
  onFocusChange?: (names: string[]) => void; // v0.10.1435
}) {
  const boxPx = panelChartHeight(height);
  const [series, setSeries] = useState<SpanMetricSeries[] | null | undefined>(undefined);
  const [capped, setCapped] = useState(false);
  // v0.10.1836 — meta zarfı + not: kırpılma / kısmi sonuç / boş sonuç nedeni.
  const [meta, setMeta] = useState<{ meta?: MetricResultMeta; note?: string }>({});
  const [error, setError] = useState<string | null>(null);
  // GRAN-C (v0.8.248) — width-aware auto step. widthPx is the panel's OWN
  // container bucket (panels share a 4-col grid, so #content is the wrong
  // yardstick); null until the layout pass measures it.
  const { ref, widthPx } = usePanelWidth();

  // If the parent has supplied bundled data, route it through
  // local state shape and skip the per-panel fetch entirely.
  // Falls through to own-fetch when dataOverride is undefined
  // OR when the bundle returned neither series nor error for
  // this panel (e.g. the panel was added after the bundle
  // request was built — rare but real during edit flow).
  // PromQL mode (v0.9.121) — the panel is driven by a raw PromQL query instead
  // of the builder (config carries a `promql` string, even if empty while the
  // operator is switching modes). Own-fetch (the dashboard bundle only
  // prefetches builder metrics); takes precedence over any stale override.
  const promqlMode = cfg.promql !== undefined;
  // v0.10.2003 (dilim 3.6) — PromQL kipindeki metric paneli de bundle'da
  // (promql slotu); override varsa iki kipte de kendi isteği yok.
  const hasOverride = dataOverride && (dataOverride.series !== undefined || dataOverride.error);
  useEffect(() => {
    if (promqlMode && !hasOverride) {
      if (!cfg.promql!.trim()) { setSeries(undefined); setError(uiT('ui.m.configureAPromqlQuery')); return; }
      const { from, to } = timeRangeToNs(range);
      const step = effectivePanelStep(cfg.step, (to - from) / 1e9, widthPx);
      if (step === null) return;
      setSeries(undefined); setError(null); setMeta({});
      // v0.10.2016 — builder'ın $__rate_interval / $__interval yer tutucuları panelin adımıyla.
      api.metricPromql({ query: resolvePanelQuery(cfg.promql!, step, (to - from) / 1e9), from, to, step })
        .then(r => { setSeries(r?.series ?? []); setMeta({ meta: r?.meta }); }).catch(e => setError(e.message));
      return;
    }
    if (hasOverride) {
      if (dataOverride!.error) {
        setSeries(undefined);
        setError(dataOverride!.error);
      } else {
        setSeries(dataOverride!.series ?? []);
        setCapped(dataOverride!.rowsCapped ?? false);
        setMeta({ meta: dataOverride!.meta, note: dataOverride!.note });
        setError(null);
      }
      return;
    }
    if (!cfg.metricName) { setError(uiT('ui.m.configureAMetricName')); return; }
    // GRAN-C — cfg.step > 0 (operator-pinned) passes through; auto resolves
    // against the measured panel width. null = not measured yet → defer this
    // fetch one beat rather than firing at a guessed width. widthPx sits in
    // the deps so the request (and its server-side cache key, which hashes
    // the step param) tracks bucket crossings — no stale-step reuse.
    const { from, to } = timeRangeToNs(range);
    const step = effectivePanelStep(cfg.step, (to - from) / 1e9, widthPx);
    if (step === null) return;
    setSeries(undefined); setError(null);
    api.metricQueryFull({
      name: cfg.metricName, service: cfg.service, agg: cfg.agg,
      // v0.9.566 — FİLTRELER. Bu çağrı cfg.filters'ı geçirmiyordu:
      // panel config'inde duruyor, toplu (bundle) yol da geçirmiyordu
      // (api.go metric dalı), yani filtre HİÇBİR yoldan SQL'e inmiyordu.
      // Sonuç boş panel değil, sessizce YANLIŞ SAYI — bir
      // jvm.memory.type="heap" filtresi uygulanmayınca panel heap +
      // non-heap toplamını "heap" diye çiziyordu.
      filters: cfg.filters,
      groupBy: cfg.groupBy, from, to, step,
    }).then(r => { setSeries(r?.series ?? []); setCapped(r?.rowsCapped ?? false); setMeta({ meta: r?.meta, note: r?.note }); })
      .catch(e => setError(e.message));
  }, [JSON.stringify(cfg), range, hasOverride, JSON.stringify(dataOverride), widthPx]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  // v0.9.790 — markı da dispatch et. Bu dal v0.9.786'ya kadar KOŞULSUZ
  // DashLineChart çiziyordu: spanmetric ve promql panelleri viz'e göre
  // dallanırken metric paneli dallanmıyordu, yani Explore'dan bars/area
  // pinleyen operatörün config'indeki mark okunacak bir yer bulamıyordu.
  // Dallanma spanmetric dalının birebir ikizi (aşağıda), unit dahil.
  const viz = cfg.viz ?? 'line';
  return (
    <div ref={ref} style={{ position: 'relative' }}>
      {capped && <CapHint />}
      {series !== undefined && <MetricResultNotice meta={meta.meta} note={meta.note} />}
      {series === undefined ? <PanelLoading height={boxPx} />
        : !series || series.length === 0 ? <PanelEmpty height={boxPx} />
        // Madde 4 sweep — cfg.unit eksene/tooltip'e iner (promql paneli
        // pariteli; yokluğu = eski birimsiz davranış).
        // v0.9.808 — mark ayıklaması KALKTI: beş mark da DashChart'a gider.
        // v0.9.844 — DashChart'ın içindeki eski-motor dalı da yok; tek yol.
        : <DashChart series={series} viz={viz} unit={cfg.unit} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} bands={cfg.thresholds} storageKey={`dash-m-${cfg.metricName}`} height={boxPx} onFocusChange={onFocusChange} />}
    </div>
  );
}

// Panelin KONUSU: değişince eski veri düşer (servis A'nın dağılımı B'nin altında kalmaz).
// Aralık ve adım girmez; yalnız onlar değişirken eski çizim yerinde bekler.
const heatmapIdentity = (c: HeatmapPanelConfig) => JSON.stringify([c.metricName, c.unit, c.service, c.filters]);
const topNIdentity = (c: TopNPanelConfig) => JSON.stringify([c.agg, c.field, c.groupBy, c.filters, c.dsl]);

// ── Metric histogram heatmap (C2, v0.9.109) ─────────────────────────────────
// The first dashboard surface for the metric-histogram path: fetches
// /api/metrics/histogram (bounds + per-time bucket counts), adapts to the
// LatencyHeatmap viz. Global distribution (no agg/groupBy — a heatmap blends
// the whole distribution). Width-aware auto step like the metric panels.
function HeatmapPanel({ cfg, range, height }: {
  cfg: HeatmapPanelConfig; range: TimeRange; height?: PanelHeight;
}) {
  const lang = useLang();
  const boxPx = panelChartHeight(height);
  const { data, busy, begin } = useKept<HeatmapData>(heatmapIdentity(cfg));
  const [honesty, setHonesty] = useState<{ skipped: number; rowCapped: boolean }>({ skipped: 0, rowCapped: false });
  const [error, setError] = useState<string | null>(null);
  const { ref, widthPx } = usePanelWidth();
  // v0.9.947 (D4/Ö24) — jest durumu. Kapı için gerekçe render'da.
  const pivotable = heatmapPivotable(cfg.unit);
  const [cellExemplar, setCellExemplar] = useState<{
    timeNs: number; lowDurMs: number; highDurMs: number; count: number;
    exemplarTraceId?: string;
  } | null>(null);
  const [boxSel, setBoxSel] = useState<{
    timeFromNs: number; timeToNs: number; lowDurMs: number; highDurMs: number; count: number;
  } | null>(null);

  useEffect(() => {
    if (!cfg.metricName) { setError(uiT('ui.m.configureAMetricName')); return; }
    const { from, to } = timeRangeToNs(range);
    const step = effectivePanelStep(cfg.step, (to - from) / 1e9, widthPx);
    if (step === null) return; // panel width not measured yet — defer
    const run = begin();
    setError(null);
    api.metricHistogram({
      name: cfg.metricName, service: cfg.service,
      filters: cfg.filters, from, to, step,
    })
      .then(r => {
        if (!run.live()) return;
        run.done(r ? histogramResultToHeatmap(r, cfg.unit) : null);
        // v0.9.473 (dürüstlük A13) — backend'in dürüst alanları yere
        // düşmesin: skipped (uyumsuz bucket düzenli seriler hariç) +
        // rowCapped (sağ kenar kesik olabilir).
        setHonesty({ skipped: r?.skipped ?? 0, rowCapped: r?.rowCapped ?? false });
      })
      .catch(e => { if (run.live()) { setError(e.message); run.done(null); } });
    return run.cancel;
  }, [JSON.stringify(cfg), range, widthPx, begin]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  return (
    <div ref={ref} className="soft-wait" aria-busy={busy}>
      {(honesty.skipped > 0 || honesty.rowCapped) && (
        <span style={{ position: 'absolute', top: 6, right: 8, zIndex: 2, cursor: 'help', fontSize: 11, color: 'var(--warn)' }}
          title={[
            honesty.rowCapped ? t('ui.g.theRowLimit200kWas', lang) : '',
            honesty.skipped > 0 ? tf('ui.g.seriesWereLeftOutBecause', lang, { a: honesty.skipped }) : '',
          ].filter(Boolean).join(' ')}>
          ⚠ {honesty.rowCapped ? t('ui.g.cut', lang) : ''}{honesty.rowCapped && honesty.skipped > 0 ? ' · ' : ''}{honesty.skipped > 0 ? tf('ui.g.seriesLeftOut', lang, { a: honesty.skipped }) : ''}
        </span>
      )}
      {data === undefined ? <PanelLoading height={boxPx} />
        : !data || data.maxCount === 0 ? <PanelEmpty height={boxPx} />
        : (
          <>
            {/* v0.9.947 (UX denetimi D4 / Ö24) — panel artık SALT-OKUNUR
                DEĞİL. Aynı görselleştirme Service ve Explore'da hem
                örnek-trace tıkı hem kutu seçimi taşıyordu; panoda hiçbir
                jest yoktu.

                Jestler KOŞULSUZ bağlanmadı (heatmapPivot.ts): pano paneli
                bir METRİK HİSTOGRAMI çiziyor, span süresi değil.
                `jvm_memory_bytes` histogramında bir hücreye tıklayıp
                "süresi 2–4 ms olan trace'ler" listelemek boş modal değil
                YANLIŞ modal olurdu. Kapı birimde: yalnız süre birimli
                histogramlar pivot taşır. */}
            <LatencyHeatmap data={data} height={boxPx}
              onCellClick={pivotable ? setCellExemplar : undefined}
              onBoxSelect={pivotable ? setBoxSel : undefined} />
            {pivotable && (
              <div style={{ fontSize: 10, color: 'var(--text3)', marginTop: 4 }}>
                {t('ui.t.singleCellExampleTrace', lang)}
              </div>
            )}
            {boxSel && (
              <div style={{
                display: 'flex', gap: 10, alignItems: 'center', marginTop: 6,
                border: '1px solid var(--accent)', borderRadius: 'var(--radius)',
                padding: '4px 10px', fontSize: 12, width: 'fit-content',
                background: 'var(--bg1)',
              }}>
                <b>{tf('ui.f.samples', lang, { c: fmtInt(boxSel.count) })}</b>
                <Link to={heatmapTracesHref(boxSel, cfg.service)}
                  style={{ textDecoration: 'none' }}>{uiT('ui.m.traces')}</Link>
                <span onClick={() => setBoxSel(null)}
                  style={{ cursor: 'pointer', color: 'var(--text3)' }}>✕</span>
              </div>
            )}
            {cellExemplar && (
              <HeatmapCellExemplars
                cell={cellExemplar}
                exemplarTraceId={cellExemplar.exemplarTraceId}
                // Kova genişliği ızgaranın KENDİSİNDEN; modal aynı
                // pencereyi arar, tahmin etmez.
                bucketWidthNs={data.times.length >= 2 ? data.times[1] - data.times[0] : 60 * 1e9}
                // Panelin kendi kapsamı modale de iner: modal, tıklanan
                // yüzeyle tutarlı olmak zorunda.
                filters={cfg.service ? [{ k: 'service.name', op: '=', v: [cfg.service] }] : []}
                onClose={() => setCellExemplar(null)} />
            )}
          </>
        )}
    </div>
  );
}

// ── PromQL panel (F4, v0.9.117) ─────────────────────────────────────────────
// A dashboard chart driven by a raw PromQL query (/api/metrics/promql, the
// Phase 1-3 engine). Own-fetch, width-aware step, standard loading/empty/error
// states; a parse/eval error surfaces inline (the backend message).
function PromqlPanel({ cfg, range, syncKey, onZoom, onZoomReset, height, onFocusChange, dataOverride }: {
  cfg: PromqlPanelConfig; range: TimeRange; syncKey?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  height?: PanelHeight;
  onFocusChange?: (names: string[]) => void; // v0.10.1435
  // v0.10.2003 (Faz 3 dilim 3.6) — pano bundle'ının slotu; varsa kendi isteği yok.
  dataOverride?: PanelDataOverride;
}) {
  const boxPx = panelChartHeight(height);
  const [series, setSeries] = useState<SpanMetricSeries[] | null | undefined>(undefined);
  const [promMeta, setPromMeta] = useState<MetricResultMeta | undefined>(undefined); // v0.10.1836
  const [error, setError] = useState<string | null>(null);
  const { ref, widthPx } = usePanelWidth();

  // Debounce the (free-text) query so editing it in the panel editor doesn't
  // fire a CH-backed fetch per keystroke (review MINOR, v0.9.118). Starts equal
  // to cfg.query so the first paint fetches immediately; only edits wait 400ms.
  const [debouncedQuery, setDebouncedQuery] = useState(cfg.query);
  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedQuery(cfg.query), 400);
    return () => window.clearTimeout(t);
  }, [cfg.query]);

  const hasOverride = !!dataOverride && (dataOverride.series !== undefined || !!dataOverride.error);
  const tabular = cfg.viz === 'table' || cfg.viz === 'toplist';
  const tabularLimit = cfg.viz === 'toplist'
    ? Math.max(1, Math.min(PROMQL_TABLE_MAX, cfg.limit ?? TOPLIST_DEFAULT))
    : Math.max(1, Math.min(PROMQL_TABLE_MAX, cfg.limit ?? PROMQL_TABLE_MAX));
  useEffect(() => {
    if (hasOverride) {
      if (dataOverride!.error) { setSeries(undefined); setError(dataOverride!.error); return; }
      setError(null);
      setSeries(dataOverride!.series ?? []);
      setPromMeta(dataOverride!.meta);
      return;
    }
    if (!debouncedQuery || !debouncedQuery.trim()) {
      setSeries(undefined);
      setError(uiT('ui.m.configureAPromqlQuery'));
      return;
    }
    const { from, to } = timeRangeToNs(range);
    const step = effectivePanelStep(cfg.step, (to - from) / 1e9, widthPx);
    if (step === null) return; // panel width not measured yet — defer
    setSeries(undefined);
    setError(null);
    setPromMeta(undefined);
    // v0.10.1443 — cfg.source: kaynak pini (sohbetten gelen VM-only MetricsQL); yoksa kurulum varsayılanı.
    api.metricPromql({
      query: resolvePanelQuery(debouncedQuery, step, (to - from) / 1e9), from, to, step, src: cfg.source,
      // v0.10.2017 — tablo / sıralı liste sunucu top-N ile (tavan PROMQL_TABLE_MAX).
      ...(tabular ? { limit: tabularLimit, rank: cfg.rank ?? 'last' } : {}),
    })
      .then(r => { setSeries(r?.series ?? []); setPromMeta(r?.meta); })
      .catch(e => setError(e.message));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [debouncedQuery, cfg.step, cfg.source, range, widthPx, hasOverride, JSON.stringify(dataOverride), tabular, tabularLimit, cfg.rank]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  const viz = cfg.viz ?? 'line';
  return (
    <div ref={ref}>
      {series !== undefined && <MetricResultNotice meta={promMeta} />}
      {series === undefined ? <PanelLoading height={boxPx} />
        : !series || series.length === 0 ? <PanelEmpty height={boxPx} />
        : viz === 'table' ? <div style={{ height: boxPx, overflow: 'auto' }}><PromqlTableView series={series} unit={cfg.unit} /></div>
        : viz === 'toplist' ? <div style={{ height: boxPx, overflow: 'auto' }}><PromqlToplistView series={series} unit={cfg.unit} by={cfg.rank ?? 'last'} limit={tabularLimit} /></div>
        : <DashChart series={series} viz={viz} unit={cfg.unit} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} bands={cfg.thresholds} storageKey={`dash-q-${cfg.query.slice(0, 60)}`} height={boxPx} onFocusChange={onFocusChange} />}
    </div>
  );
}

// ── Top-N bars (v0.9.781) ───────────────────────────────────────────────────
// Ranked horizontal bars over the WHOLE window — Datadog's Top List shape.
// Non-temporal: no cursor sync, no drag-zoom, no bundle (the dashboard bundle
// only speaks 'metric' | 'spanMetric', and api.go's dashboardData would reject
// an unknown 'topn' request), so this panel owns its fetch like heatmap and
// promql do.
//
// The single-bucket step is the whole trick — see topN.ts for why anything
// else silently lies about p99 / error_rate.
function TopNPanel({ cfg, range, height, panelId }: {
  cfg: TopNPanelConfig; range: TimeRange;
  height?: PanelHeight; panelId?: string;
}) {
  const boxPx = panelBoxHeight(height);
  const { data: rows, busy, begin } = useKept<{ key: string[]; value: number | null }[]>(topNIdentity(cfg));
  const [more, setMore] = useState<string | null>(null);
  // F1 — eşik altı gruplar sunucuda Diğer'e katlanır; not onları sayar.
  const [note, setNote] = useState<string | null>(null);
  const [capped, setCapped] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const lang = useLang();

  const limit = clampTopNLimit(cfg.limit);

  useEffect(() => {
    if (!cfg.agg) { setError(uiT('ui.m.configureAnAggregation')); return; }
    if (!cfg.groupBy || !cfg.groupBy.trim()) { setError(uiT('ui.m.configureAGroupByKey')); return; }
    // timeRangeToNs ONLY inside the effect (v0.5.184) — bare in JSX it ticks
    // now() on every render and refetches forever.
    const { from, to } = timeRangeToNs(range);
    const step = topNStep(from, to);
    const windowSec = topNWindowSec(from, to);
    const run = begin();
    setError(null);
    api.spanMetricTopN({
      agg: cfg.agg, field: cfg.field, groupBy: cfg.groupBy, wideSplit: wideSplitParam(cfg.groupBy),
      filters: cfg.filters, dsl: cfg.dsl,
      from, to, step,
    }).then(r => {
      // Sıralama, "+N more" ve eşik notu tek saf yerde (topN.ts topNBarView).
      if (!run.live()) return;
      const v = topNBarView(r, cfg.agg, step, windowSec, limit, lang);
      run.done(v.rows);
      setMore(v.more);
      setNote(v.note);
      setCapped(r?.rowsCapped ?? false);
    }).catch(e => { if (run.live()) { setError(e.message); run.done(null); } });
    return run.cancel;
  }, [JSON.stringify(cfg), range, limit, lang, begin]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  if (rows == null) return <PanelLoading height={boxPx} />;
  // F1 — hiçbir grup eşiği geçmediyse boş panel değil, eşik notu.
  if (rows.length === 0) return <PanelEmpty height={boxPx} note={note} />;

  // Scale to the LARGEST VISIBLE bar, not to the untrimmed maximum: the panel
  // shows `limit` rows, so scaling to a row nobody can see would squash every
  // bar for no reason.
  const max = Math.max(...rows.map(r => Math.abs(r.value ?? 0)), 0);

  return (
    <div data-panel-id={panelId} className="soft-wait" aria-busy={busy}
      style={{ height: boxPx, overflowY: 'auto', padding: '4px 10px' }}>
      {capped && <CapHint />}
      {rows.map((r, i) => (
        <TopNRow key={i} row={r} max={max} cfg={cfg} range={range} />
      ))}
      {more && (
        <div style={{ fontSize: 11, color: 'var(--text3)', padding: '4px 2px 2px' }}
          title={t('ui.t.serverTrimsHighCardinality', lang)}>
          {more}
        </div>
      )}
      {note && (
        <div data-topn-below-note style={{ fontSize: 11, color: 'var(--text3)', padding: '4px 2px 2px' }}>
          {note}
        </div>
      )}
    </div>
  );
}

// TopNRow — one bar. Label (mono, ellipsised, full value in title) over a
// track+fill pair, value right-aligned. Colours are tokens / color-mix so the
// bar re-resolves per theme (dark / light / redhat) like everything else.
function TopNRow({ row, max, cfg, range }: {
  row: { key: string[]; value: number | null };
  max: number;
  cfg: TopNPanelConfig;
  range: TimeRange;
}) {
  const label = row.key.length ? row.key.join(' · ') : '(empty)';
  const share = max > 0 && row.value != null ? Math.abs(row.value) / max : 0;
  const href = topNRowHref(cfg, row.key, range);
  const body = (
    <>
      <div style={{ display: 'flex', alignItems: 'baseline', gap: 8, marginBottom: 3 }}>
        <span className="mono" title={label}
          style={{
            fontSize: 11, color: 'var(--text)', flex: 1, minWidth: 0,
            overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
          }}>{label}</span>
        <span className="mono" title={row.value != null ? String(row.value) : uiT('ui.m.noSingleBucketValue')}
          style={{ fontSize: 11, color: 'var(--text2)', flexShrink: 0 }}>
          {row.value != null ? fmtSmart(row.value, cfg.unit) : '—'}
        </span>
      </div>
      <div style={{ height: 7, borderRadius: 2, background: 'var(--bg2)' }}>
        <div style={{
          height: '100%', borderRadius: 2,
          width: `${Math.max(4, share * 100)}%`,
          background: 'linear-gradient(90deg, var(--teal, #2dd4bf), color-mix(in srgb, var(--teal, #2dd4bf) 35%, transparent))',
        }} />
      </div>
    </>
  );
  if (!href) return <div style={{ padding: '5px 0' }}>{body}</div>;
  return (
    <Link to={href} style={{ display: 'block', padding: '5px 0', textDecoration: 'none' }}>
      {body}
    </Link>
  );
}

// topNRowHref — the row's pivot, or null when the operator left linkTo at
// 'none'. Never guessed: 'service' reads the FIRST group-by value as a
// service name, 'traces' rebuilds the row's exact population as span filters
// (topNRowFilters) and carries the window, which tracesPivotHref requires
// precisely so a pivot can't silently re-ask the question over another hour.
function topNRowHref(cfg: TopNPanelConfig, groupKey: string[], range: TimeRange): string | null {
  const mode = cfg.linkTo ?? 'none';
  if (mode === 'none' || groupKey.length === 0) return null;
  if (mode === 'service') {
    if (!groupKey[0]) return null;
    // v0.9.967 — the window was already in this function's signature, used
    // by the sibling 'traces' branch two lines down (where pivotHref makes
    // it mandatory) and simply dropped here. A dashboard is the surface
    // most likely to be viewed on a brushed window.
    return serviceHref(groupKey[0], { range });
  }
  const filters = topNRowFilters(cfg.groupBy, groupKey);
  return tracesPivotHref({
    window: range,
    filters: filters.length ? encodeFilters(filters) : undefined,
  });
}

// ── Span metric line chart ──────────────────────────────────────────────────

// pickExact — FAZ 1 zarf alanlarını (tekil uç ya da bundle slot'u) ayıklar;
// eski yolda (ayar kapalı) undefined → DashChart alan bazlı katlama + tail.
function pickExact(r: SpanMetricExactFields): SpanMetricExactFields | undefined {
  if (!r.exact) return undefined;
  const { exact, rankBy, others, othersGroups, belowMinCalls, minCalls, othersReason } = r;
  return { exact, rankBy, others, othersGroups, belowMinCalls, minCalls, othersReason };
}

function SpanMetricPanel({ cfg, range, syncKey, onZoom, onZoomReset, dataOverride, height, onFocusChange }: {
  cfg: SpanMetricPanelConfig; range: TimeRange; syncKey?: string;
  onZoom?: (fromUnixSec: number, toUnixSec: number) => void;
  onZoomReset?: () => void;
  dataOverride?: PanelDataOverride;
  height?: PanelHeight;
  onFocusChange?: (names: string[]) => void; // v0.10.1435
}) {
  const boxPx = panelChartHeight(height);
  const [series, setSeries] = useState<SpanMetricSeries[] | null | undefined>(undefined);
  const [capped, setCapped] = useState(false);
  // v0.10.147 — sunucu kuyruğu + kırpma öncesi toplam (iki yoldan da).
  const [tail, setTail] = useState<TailPoint[] | undefined>(undefined);
  const [total, setTotal] = useState<number | undefined>(undefined);
  // FAZ 1 — iki aşamalı ilk-N zarfı (others, belowMinCalls, rankBy, neden).
  const [exact, setExact] = useState<SpanMetricExactFields | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const lang = useLang();
  // GRAN-C (v0.8.248) — same width-aware auto step as MetricPanel above.
  const { ref, widthPx } = usePanelWidth();

  const hasOverride = dataOverride && (dataOverride.series !== undefined || dataOverride.error);
  useEffect(() => {
    if (hasOverride) {
      if (dataOverride!.error) {
        setSeries(undefined);
        setError(dataOverride!.error);
      } else {
        setSeries(dataOverride!.series ?? []);
        setCapped(dataOverride!.rowsCapped ?? false);
        setTail(dataOverride!.tail);
        setTotal(dataOverride!.totalSeries);
        setExact(pickExact(dataOverride!));
        setError(null);
      }
      return;
    }
    if (!cfg.agg) { setError(uiT('ui.m.configureAnAggregation')); return; }
    const { from, to } = timeRangeToNs(range);
    const step = effectivePanelStep(cfg.step, (to - from) / 1e9, widthPx);
    if (step === null) return; // panel width not measured yet — defer
    setSeries(undefined); setError(null);
    api.spanMetricTopN({
      agg: cfg.agg, field: cfg.field, groupBy: cfg.groupBy, wideSplit: wideSplitParam(cfg.groupBy),
      filters: cfg.filters, dsl: cfg.dsl,
      from, to, step, top: DEFAULT_MAX_SERIES, // FAZ 1 — panelin çizdiği kadar; FE yeniden katlamaz
    }).then(r => { setSeries(r?.series ?? []); setCapped(r?.rowsCapped ?? false); setTail(r?.tail); setTotal(r?.totalSeries); setExact(r ? pickExact(r) : undefined); })
      .catch(e => setError(e.message));
  }, [JSON.stringify(cfg), range, hasOverride, JSON.stringify(dataOverride), widthPx]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  // Dispatch on the configured viz. v0.9.808'den beri BEŞ mark da v2
  // motoruna (CorePanel — uPlot + tooltip + istatistik lejantı +
  // zoom/senkron) gider; ad eşlemesi tek saf yerde (panelViz.toCoreViz).
  const viz = cfg.viz ?? 'line';
  return (
    <div ref={ref} style={{ position: 'relative' }}>
      {capped && <CapHint />}
      {series === undefined ? <PanelLoading height={boxPx} />
        : !series || (series.length === 0 && !exact?.others?.length) ? <PanelEmpty height={boxPx} note={exact ? belowMinCallsNote(exact, lang) : null} />
        // Madde 4 sweep — cfg.unit grafiğe iner. Eski SVG motoru o taramada
        // "ayrı motor" diye kapsam dışı bırakılmıştı (madde 13
        // notu) ama motor farkı bir GEREKÇE değildi: bileşen unit'i
        // zaten alıyor ve hem y-ekseni etiketlerinde hem hover
        // okumasında fmtSmart'a veriyor. Geçilmeyince aynı panelin
        // çizgi hali "142 ms", bar hali çıplak "142" yazıyordu.
        : <DashChart series={series} tail={tail} totalSeries={total} exact={exact} viz={viz} unit={cfg.unit} syncKey={syncKey} onZoom={onZoom} onZoomReset={onZoomReset} bands={cfg.thresholds} storageKey={`dash-s-${cfg.agg}-${cfg.groupBy ?? ''}`} height={boxPx} onFocusChange={onFocusChange} />}
    </div>
  );
}

// ── Single value with prior-period delta + sparkline ──────────────────────
//
// Datadog / New Relic stat-tile pattern: big number, small
// trendline underneath, "+12.3% vs prior 15m" delta chip
// coloured by direction-vs-better. The previous tile showed a
// raw decimal with no context — an operator looking at "234.56"
// can't tell if that's normal or a regression.
//
// Implementation: fetch the doubled time window in one query,
// split the points into two halves on the time midpoint. The
// recent half feeds the displayed value (last complete bucket),
// its average + sparkline; the older
// half computes the prior baseline. One round trip, no extra
// API surface.

// singleValueSeries — stat / gauge verisi. v0.10.2002 (Faz 3 dilim 3.9;
// audit §5.4 "Stat ve gauge'a MetricsQL kaynağı"): metric alt-konfiginde
// `promql` doluysa MetricsQL sorgusu (/api/metrics/promql) — Grafana içe
// aktarması stat / gauge'u bu yoldan getirir. Yoksa eski iki yol aynen.
// bundledOr — v0.10.2003 (dilim 3.6): bundle slotu doluysa onun serileri
// (hata slotu reddedilir), yoksa panelin kendi isteği.
function bundledOr(o: PanelDataOverride, own: () => Promise<SpanMetricSeries[] | null | undefined>): Promise<SpanMetricSeries[] | null | undefined> {
  if (o && o.error) return Promise.reject(new Error(o.error));
  if (o && o.series !== undefined) return Promise.resolve(o.series);
  return own();
}

function singleValueSeries(cfg: StatPanelConfig | GaugePanelConfig, from: number, to: number): Promise<SpanMetricSeries[] | null | undefined> {
  if (cfg.source !== 'spanmetric' && cfg.metric?.promql?.trim()) {
    return api.metricPromql({ query: resolvePanelQuery(cfg.metric.promql, cfg.metric.step, (to - from) / 1e9), from, to, step: cfg.metric.step }).then(r => r?.series ?? []);
  }
  return cfg.source === 'spanmetric'
    ? api.spanMetric({
        agg: cfg.span?.agg ?? 'count', field: cfg.span?.field,
        groupBy: cfg.span?.groupBy, wideSplit: wideSplitParam(cfg.span?.groupBy), filters: cfg.span?.filters, dsl: cfg.span?.dsl,
        from, to, step: cfg.span?.step,
      })
    : api.metricQuery({
        name: cfg.metric?.metricName ?? '', service: cfg.metric?.service,
        agg: cfg.metric?.agg, groupBy: cfg.metric?.groupBy,
        from, to, step: cfg.metric?.step,
      });
}

const settleOf = (cfg: StatPanelConfig | GaugePanelConfig) => cfg.source === 'spanmetric' ? SPAN_SETTLE_NS : 0;

function StatPanel({ cfg, range, height, dataOverride }: {
  cfg: StatPanelConfig; range: TimeRange; height?: PanelHeight;
  dataOverride?: PanelDataOverride; // v0.10.2003 — bundle slotu (iki kat pencere)
}) {
  const boxPx = panelBoxHeight(height);
  const lang = useLang();
  const [win, setWin] = useState<StatWindow | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setWin(undefined); setError(null);
    // Fetch DOUBLE the visible range so we have an equal-sized
    // prior period to compare against. The midpoint splits
    // recent (the operator's actual window) from prior.
    const { from, to } = timeRangeToNs(range);
    const span = to - from;
    const extendedFrom = from - span;
    const promise = bundledOr(dataOverride, () => singleValueSeries(cfg, extendedFrom, to));
    promise
      .then(s => setWin(statWindow((s ?? []).flatMap(x => x.points), from, to, settleOf(cfg))))
      .catch(e => setError(e.message));
  }, [JSON.stringify(cfg), range, JSON.stringify(dataOverride)]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  if (win === undefined) return <PanelLoading height={boxPx} />;

  const { value, avg, prior, points, fullStepSec } = win;
  const agg = cfg.source === 'spanmetric' ? (cfg.span?.agg ?? '') : (cfg.metric?.agg ?? '');
  const display = formatStatValue(value, cfg.unit, cfg.decimals);
  const valueNote = value === null ? null
    : fullStepSec === null ? t('ui.m.statLatest', lang)
    : fullStepSec === 60 ? t('ui.m.statLastFullMinute', lang)
    : tf('ui.m.statLastFull', lang, { a: durationSec(fullStepSec, lang) });
  // Delta = this period's average vs the prior period's average — only
  // when we have both numbers AND the prior wasn't zero (avoid
  // Infinity/-100% noise on rare empty earlier windows).
  const delta = (avg !== null && prior !== null && prior !== 0)
    ? ((avg - prior) / Math.abs(prior)) * 100
    : null;
  const tone = deltaTone(agg, delta);

  // v0.5.486 — threshold band lookup. Picks the highest
  // threshold whose `value` is ≤ the current value. Bands are
  // operator-defined per panel via PanelEditor.
  const band = pickThresholdBand(value, cfg.thresholds);
  const colorMode = cfg.colorMode ?? 'none';
  const bandColour = band ? THRESHOLD_COLOURS[band.color] : null;
  const valueColour = colorMode === 'value' && bandColour
    ? bandColour
    : 'var(--accent2)';
  const bgTint = colorMode === 'background' && bandColour
    ? thresholdTint(bandColour)
    : 'transparent';

  return (
    <div style={{
      display: 'flex', flexDirection: 'column',
      alignItems: 'center', justifyContent: 'center',
      height: boxPx, gap: 6,
      background: bgTint,
      // v0.9.778 — band stripe down the left edge. Independent of colorMode:
      // thresholds configured at all = the tile carries its status even when
      // the operator kept the number and the background neutral, so a wall of
      // stat tiles is scannable without reading a single number. No band
      // (no thresholds, or the value sits under the lowest floor) = no
      // border at all, i.e. the pre-v0.9.778 look — NOT a grey stripe, which
      // would read as "a status exists and it is muted".
      ...(bandColour ? { borderLeft: `3px solid ${bandColour}` } : null),
      borderRadius: 6,
      transition: 'background 120ms ease, border-color 120ms ease',
    }}>
      <div style={{ fontSize: 42, fontWeight: 600, color: valueColour, lineHeight: 1.05,
        transition: 'color 120ms ease' }}>
        {display}
      </div>
      {valueNote && <div style={{ color: 'var(--text2)', fontSize: 12, lineHeight: 1.2 }}>{valueNote}</div>}
      {/* Delta chip — colour-coded by direction-vs-better.
          Aggs where lower-is-better (latency / errors) flip
          red on increase; rate / count etc. stay neutral. */}
      {delta !== null && (
        <div className="mono" style={{
          // v0.10.929 (K5) — iyileşme ('good') nötr --text2; kötüleşme kırmızı kalır.
          color: tone === 'bad'  ? 'var(--err)'
               : 'var(--text2)',
          textAlign: 'center',
        }}
             title={uiT('ui.m.vsSameLengthPriorWindow')}>
          <span style={{ color: 'var(--text2)' }}>
            {tf('ui.m.statAvgPrior', lang, { a: formatStatValue(avg, cfg.unit, cfg.decimals), b: formatStatValue(prior, cfg.unit, cfg.decimals) })}
          </span>
          {' '}
          {/* dar kutuda ok ile yüzde ayrı satıra düşmesin */}
          <span style={{ whiteSpace: 'nowrap' }}>
            {delta > 0.05 ? '▲' : delta < -0.05 ? '▼' : '·'}
            {' '}
            {delta > 0 ? '+' : ''}{fmtPct(delta, Math.abs(delta) >= 100 ? 0 : 1)}
          </span>
        </div>
      )}
      {points.length > 1 && (
        <Sparkline points={points} tone={tone} />
      )}
    </div>
  );
}

// ── Gauge panel (v0.6.19) ───────────────────────────────────────
// Semicircle dial — Grafana-style. Coloured threshold zones run
// along the arc; a single tick + a centred big number show the
// current value. Best for bounded metrics where the operator
// wants "where am I in the safe / warning / breached bands" at
// a glance (CPU %, SLO budget %, queue cap %).
//
// Same data fetch and same rule as StatPanel — the last complete
// bucket (statWindow). No prior-period overlay (the gauge's
// visual job is "current state", not "trend"; the Stat panel
// covers the trend story).
function GaugePanel({ cfg, range, height, dataOverride }: {
  cfg: GaugePanelConfig; range: TimeRange; height?: PanelHeight;
  dataOverride?: PanelDataOverride; // v0.10.2003 — bundle slotu
}) {
  const boxPx = panelBoxHeight(height);
  const [value, setValue] = useState<number | null | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setValue(undefined); setError(null);
    const { from, to } = timeRangeToNs(range);
    const promise = bundledOr(dataOverride, () => singleValueSeries(cfg, from, to));
    promise
      .then(s => setValue(statWindow((s ?? []).flatMap(x => x.points), from, to, settleOf(cfg)).value))
      .catch(e => setError(e.message));
  }, [JSON.stringify(cfg), range]);

  if (error) return <PanelError msg={error} height={boxPx} />;
  if (value === undefined) return <PanelLoading height={boxPx} />;

  const min = cfg.min ?? 0;
  const max = cfg.max ?? 100;
  const safeVal = value ?? min;
  // Clamp to [min, max] for the arc geometry — out-of-range
  // values still display the raw number, but the needle sits
  // at the bounds.
  const clamped = Math.max(min, Math.min(max, safeVal));
  // SVG geometry: 200×120 viewBox, centre at (100, 100), radius
  // 80, semicircle from 180° (left) sweeping to 360° (right) —
  // i.e. the top half.
  const cx = 100, cy = 100, radius = 80;
  const trackW = 18;
  const valueAngle = valueToAngle(clamped, min, max);
  // Threshold band painter: each contiguous (start, end) range
  // gets an arc segment painted in its colour. Falls back to a
  // neutral track when no thresholds are set.
  const segs = computeGaugeSegments(cfg.thresholds, min, max);
  const band = pickThresholdBand(safeVal, cfg.thresholds);
  const valueColour = band ? THRESHOLD_COLOURS[band.color] : 'var(--accent2)';
  const display = formatStatValue(value, cfg.unit, cfg.decimals);

  return (
    <div style={{
      display: 'flex', flexDirection: 'column',
      alignItems: 'center', justifyContent: 'center',
      height: boxPx, gap: 4,
    }}>
      <svg width={220} height={130} viewBox="0 0 200 120">
        {/* Background track — paints the full arc in a soft
            neutral so empty space past the threshold zones
            still reads as a gauge, not a partial band. */}
        <path d={arcPath(cx, cy, radius, 180, 360)}
              fill="none"
              stroke="var(--border)"
              strokeWidth={trackW}
              strokeLinecap="butt" />
        {/* Threshold band segments — coloured zones. */}
        {segs.map((s, i) => (
          <path key={i}
                d={arcPath(cx, cy, radius,
                  valueToAngle(s.from, min, max),
                  valueToAngle(s.to, min, max))}
                fill="none"
                stroke={THRESHOLD_COLOURS[s.color]}
                strokeOpacity={0.6}
                strokeWidth={trackW}
                strokeLinecap="butt" />
        ))}
        {/* Current-value tick — narrow rectangle at the needle
            angle, anchored at the inner edge of the track. */}
        <line {...tickAt(cx, cy, radius, trackW, valueAngle)}
              stroke={valueColour}
              strokeWidth={3}
              strokeLinecap="round" />
        {/* Min / max axis labels under the arc ends. */}
        <text x={cx - radius} y={cy + 14} textAnchor="middle"
              fontSize={10} fill="var(--text3)">{fmtBound(min)}</text>
        <text x={cx + radius} y={cy + 14} textAnchor="middle"
              fontSize={10} fill="var(--text3)">{fmtBound(max)}</text>
      </svg>
      <div style={{
        fontSize: 28, fontWeight: 600, color: valueColour,
        marginTop: -22, lineHeight: 1,
      }}>
        {display}
      </div>
    </div>
  );
}

// valueToAngle — map [min, max] to the gauge's 180°→360° sweep.
// SVG angle convention: 0° = right, 90° = down. The semicircle
// occupies the top half so we use 180° (left) → 270° (top) →
// 360° (right).
function valueToAngle(v: number, min: number, max: number): number {
  if (max <= min) return 180;
  const t = (v - min) / (max - min);
  return 180 + t * 180;
}

// arcPath — SVG path string for an arc from startAngle to endAngle
// at the given radius, centred at (cx, cy). Angles in degrees,
// SVG convention.
function arcPath(cx: number, cy: number, r: number, startAngle: number, endAngle: number): string {
  if (Math.abs(endAngle - startAngle) < 0.01) return '';
  const start = polarToCart(cx, cy, r, startAngle);
  const end   = polarToCart(cx, cy, r, endAngle);
  const large = Math.abs(endAngle - startAngle) > 180 ? 1 : 0;
  return `M ${start.x} ${start.y} A ${r} ${r} 0 ${large} 1 ${end.x} ${end.y}`;
}

function polarToCart(cx: number, cy: number, r: number, angleDeg: number): { x: number; y: number } {
  const rad = (angleDeg * Math.PI) / 180;
  return { x: cx + r * Math.cos(rad), y: cy + r * Math.sin(rad) };
}

// tickAt — line2 endpoints for a needle at the given angle,
// drawn from the inner edge of the track to the outer edge so
// the tick visually intersects the band it represents.
function tickAt(cx: number, cy: number, r: number, trackW: number, angle: number) {
  const inner = polarToCart(cx, cy, r - trackW / 2, angle);
  const outer = polarToCart(cx, cy, r + trackW / 2, angle);
  return { x1: inner.x, y1: inner.y, x2: outer.x, y2: outer.y };
}

// computeGaugeSegments — for the threshold list, return a series
// of arc segments {from, to, color}. Each band starts at its
// `value` and runs to the next band's value (or max). The
// implicit "below the lowest threshold" zone keeps the neutral
// track colour (no segment).
type GaugeSeg = { from: number; to: number; color: 'green' | 'amber' | 'red' };
function computeGaugeSegments(
  thresholds: { value: number; color: 'green' | 'amber' | 'red' }[] | undefined,
  min: number,
  max: number,
): GaugeSeg[] {
  if (!thresholds || thresholds.length === 0) return [];
  // Sort + clamp into the [min, max] window.
  const sorted = [...thresholds]
    .map(t => ({ ...t, value: Math.max(min, Math.min(max, t.value)) }))
    .sort((a, b) => a.value - b.value);
  const segs: GaugeSeg[] = [];
  for (let i = 0; i < sorted.length; i++) {
    const start = sorted[i].value;
    const end = i + 1 < sorted.length ? sorted[i + 1].value : max;
    if (end > start) segs.push({ from: start, to: end, color: sorted[i].color });
  }
  return segs;
}

function fmtBound(v: number): string {
  return fmtSmart(v);
}

// formatStatValue — uses fmtSmart when we have a unit and the
// caller didn't pin decimals; otherwise honour the explicit
// decimals (preserving the old contract for stat tiles that
// were tuned to a specific precision).
function formatStatValue(value: number | null, unit: string | undefined, decimals: number | undefined): string {
  if (value === null || !isFinite(value as number)) return '—';
  // If unit is a known-smart kind (ms, %, rps, etc.), defer to
  // fmtSmart for the auto-promotion (ms→s past 1k, etc.).
  if (unit) {
    return fmtSmart(value, normalizeUnit(unit)); // v0.10.506 (D9) — karo ve eksen tek sözlük
  }
  const d = decimals ?? 2;
  return fmtFixed(value, d);
}

// deltaTone — direction-vs-better classifier. For aggs where
// lower is the goal (p50/p99/avg/max/error_rate/errors), an
// increase is "bad" → red. For traffic-shape aggs (rate /
// count / sum), there's no clear direction → neutral.
type Tone = 'good' | 'bad' | 'neutral';
function deltaTone(agg: string, delta: number | null): Tone {
  if (delta === null || Math.abs(delta) < 0.5) return 'neutral';
  const lowerIsBetter = /^(p\d+|avg|max|min|error_rate|errors)$/.test(agg);
  if (!lowerIsBetter) return 'neutral';
  return delta > 0 ? 'bad' : 'good';
}

// v0.5.486 — threshold band lookup for the Stat panel. Picks
// the highest threshold whose `value` is ≤ the current value.
// Configuration shape: [{value: 0, color: 'green'}, {value: 80,
// color: 'amber'}, {value: 95, color: 'red'}].
//   value=72 → green
//   value=92 → amber
//   value=99 → red
// Returns null when no thresholds are configured OR the value
// is below the lowest band's floor.
function pickThresholdBand(
  value: number | null,
  thresholds?: { value: number; color: 'green' | 'amber' | 'red' }[],
): { value: number; color: 'green' | 'amber' | 'red' } | null {
  if (value === null || !thresholds || thresholds.length === 0) return null;
  const sorted = [...thresholds].sort((a, b) => a.value - b.value);
  let pick = null as null | { value: number; color: 'green' | 'amber' | 'red' };
  for (const t of sorted) {
    if (value >= t.value) pick = t;
  }
  return pick;
}

// Sparkline tints to match the delta tone: bad → red; good/neutral →
// standard accent (v0.10.929 K5 — an improving trend is not a health
// signal, so it reads like the rest of the page's traffic charts).
function Sparkline({ points, tone = 'neutral' }: {
  points: { time: number; value: number }[];
  tone?: Tone;
}) {
  const w = 200, h = 40;
  const xs = points.map(p => p.time);
  const ys = points.map(p => p.value);
  const xmin = Math.min(...xs), xmax = Math.max(...xs);
  const ymin = Math.min(...ys), ymax = Math.max(...ys);
  const xr = xmax - xmin || 1, yr = ymax - ymin || 1;
  const path = points.map((p, i) => {
    const x = ((p.time - xmin) / xr) * w;
    const y = h - ((p.value - ymin) / yr) * h;
    return `${i === 0 ? 'M' : 'L'} ${x.toFixed(1)} ${y.toFixed(1)}`;
  }).join(' ');
  // Build a fill area that extends to the bottom of the spark
  // so the sparkline reads as an area chart, not a thin line —
  // visually closer to Datadog's stat tiles.
  const areaPath = path + ` L ${w} ${h} L 0 ${h} Z`;
  // v0.10.929 (K5) — 'good' (iyileşme) yeşil değil: nötr seri rengiyle aynı.
  const stroke = tone === 'bad' ? 'var(--err)' : 'var(--accent)';
  const fill   = tone === 'bad'  ? 'rgba(248,81,73,0.15)'
              : 'color-mix(in srgb, var(--accent) 12%, transparent)';
  return (
    <svg width={w} height={h} style={{ display: 'block' }}>
      <path d={areaPath} fill={fill} stroke="none" />
      <path d={path} fill="none" stroke={stroke} strokeWidth={1.5} />
    </svg>
  );
}

// ── Markdown (subset — bold/italic/code/links via simple regex) ─────────────

function MarkdownPanel({ cfg }: { cfg: MarkdownPanelConfig }) {
  // Tiny renderer: bold **, italic *, inline `code`, [links](url), and \n→<br>.
  // Full markdown would need a library — overkill for one-off panel notes.
  const html = (cfg.text ?? '')
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<b>$1</b>')
    .replace(/\*([^*]+)\*/g, '<i>$1</i>')
    .replace(/\[([^\]]+)\]\(([^)]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>')
    .replace(/\n/g, '<br>');
  return (
    <div style={{ padding: 12, color: 'var(--text)', fontSize: 13, lineHeight: 1.5, overflowWrap: 'anywhere' }}
         dangerouslySetInnerHTML={{ __html: html }} />
  );
}

// ── Helpers ─────────────────────────────────────────────────────────────────

// v0.9.778 — the three placeholder states take the SAME pixel height as the
// panel they stand in for. They were hard-coded 220 while a chart body was
// 280, so every dashboard load already shifted 60px when the data arrived;
// with S/M/L in play the mismatch would have grown to 180px on a tall chart.
// Absent height → 220, i.e. the old constant.
function PanelLoading({ height }: { height?: number }) {
  return <div style={{ height: height ?? panelBoxHeight(), display: 'grid', placeItems: 'center' }}><Spinner /></div>;
}
// note (F1) — veri VAR ama hiçbir grup en az çağrı eşiğini geçmedi: "No data"
// yerine eşik notu (grupların Diğer'de olduğunu söyler).
function PanelEmpty({ height, note }: { height?: number; note?: string | null }) {
  if (note) {
    return (
      <div data-topn-below-note style={{ height: height ?? panelBoxHeight(), display: 'grid', placeItems: 'center', color: 'var(--text3)', fontSize: 13, padding: 12, textAlign: 'center' }}>
        {note}
      </div>
    );
  }
  return <div style={{ height: height ?? panelBoxHeight(), display: 'grid', placeItems: 'center', color: 'var(--text3)', fontSize: 13 }}>{uiT('ui.m.noData2')}</div>;
}
function PanelError({ msg, height }: { msg: string; height?: number }) {
  const lang = useLang();
  return (
    <div title={readErrorRaw(msg)} style={{ height: height ?? panelBoxHeight(), display: 'grid', placeItems: 'center', padding: 12 }}>
      <div style={{ color: 'var(--err)', fontSize: 12, textAlign: 'center' }}>⚠ {queryErrorMessage(msg, lang)}</div>
    </div>
  );
}
