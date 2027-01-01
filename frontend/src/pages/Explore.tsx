import { apiErrorText } from '@/lib/apiErrorText';
import { queryErrorMessage, readErrorRaw } from '@/lib/readError';
import { unreadParts } from '@/lib/unreadParts';
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTablePrefs } from '@/lib/queries/prefs';
import type { CSSProperties } from 'react';
import { Navigate, useLocation, useNavigate, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { HeatmapCellExemplars, type HeatmapCellRef } from '@/components/HeatmapCellExemplars';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { useAuth } from '@/components/AuthProvider';
import { TraceAlertButton } from '@/components/coremetry/alerts/TraceAlertButton';
import { LatencyHeatmap } from '@/components/LatencyHeatmap';
import { BubbleUpPanel } from '@/components/BubbleUpPanel';
import { ShareButton } from '@/components/ShareButton';
import { CorrelationContextDrawer } from '@/components/CorrelationContextDrawer';
import type { PivotAnchor } from '@/lib/types';
import { api } from '@/lib/api';
import { heatmapBucketCount } from '@/lib/chartStep';
import { timeRangeToNs, fmtNum, fmtClock, fmtFixed, fmtMs } from '@/lib/utils';
import { raceGuard } from '@/lib/raceGuard';
import { encodeRange, encodeFilters, decodeFilters, buildQuery, rebuildPreserving } from '@/lib/urlState';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { pushZoom, popZoom } from '@/lib/chart/zoomHistory';
import type { FilterExpr, LatencyHeatmap as Heatmap } from '@/lib/types';
import {
  REPEAT_PRESETS, EXPLORE_STATIC_SEEDS,
  READY_VIEWS, type ReadyView, type ResultMode,
} from './explore/presets';
import { NLQueryBox } from './explore/NLQueryBox';
import { exploreLegacySourceHref } from './explore/legacySource';
import { TracesResult } from './explore/TracesResult';
import { MAX_TRACE_EXTRA_COLS } from '@/lib/traceColumns';
import { RepeatsResult } from './explore/RepeatsResult';
import { useQueryHistory } from './explore/useQueryHistory';
import { RecentQueries } from './explore/RecentQueries';
import {
  type BuilderState, type ExploreViz, type PivotPair, defaultBuilderState, blankQuery, nextLetter,
  duplicateQueryAt,
  produces, effectiveFilters, builderDesc, MAX_QUERIES,
  vizDisabledFor, queryDesc, queryUnit, serviceOfFilters } from './explore/model';
import { encodeBuilder, seedFromLegacyParams } from './explore/urlCodec';
import {
  hasMeaningfulParams, exploreQuerySig, nextExploreKey, type ExploreKeyState,
} from './explore/exploreRouteKey';
import { useExploreQueries, useExploreOverlays } from './explore/useExploreQueries';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { applyGlobalScope, scopeChips } from './explore/globalScope';
import { metricsNeedingUnit, useMetricUnits, withMetricUnits } from './explore/metricUnits';
import { PanelStack, buildPanels, type PanelMarks } from './explore/PanelStack';
import { whyDrillKey } from './explore/contribution';
import { queryToPanel, isPinnable } from './explore/pinToDashboard';
import { PinToDashboardModal } from './explore/PinToDashboardModal';
import { GroupTable, groupTableState, rowName, type GroupRow } from './explore/GroupTable';
import { pivotQuery, type PivotMode } from './explore/pivotQuery';
import { clusterRuleParam } from '@/lib/clusterRule';
import type { SourceTarget } from './explore/sourceHref';
import { exploreTracesTarget, type CameFrom } from './explore/tracesLink';
import { edgeTime, findSpike, spikeDrill, spikeMeasure, type Span, type SpikeLead } from './explore/spike';
import { SpikeBand } from './explore/SpikeBand';
import { TraceQuery } from './explore/TraceQuery';
import { SummaryViz } from './explore/SummaryViz';
import { SeriesGridView } from './explore/SeriesGridView';
import { RowsCappedNote } from './explore/RowsCappedNote';
import { PanelNotes } from './explore/PanelNotes';
import { DimensionBar } from './explore/DimensionBar';
import { dimsChartState, dimsEdit, dimsTarget, drillQuery, enterDims, dimValue, excludeQuery, readyState, undoDrill, valueFilter } from './explore/dims';
import {
  AB_URL_SPEC, abChartState, abReady, closeAb, drillAb, mergeAbPanels, pickSides, sideName, sidePins, unknownCluster, type Ab,
} from './explore/ab';
import { readUrlParams } from '@/lib/urlSchema';
import { heatmapQuerySig } from './explore/heatmapSig';
import { histogramResultToHeatmap } from '@/components/dashboard/histogramHeatmap';
import { QueryRow } from './explore/QueryRow';
import { ExploreFilterChips } from './explore/ExploreFilterChips';
import { FormulaRow } from './explore/FormulaRow';
import { VizRail } from './explore/VizRail';
import { ChartSettings, changedSettings } from './explore/ChartSettings';
import './explore/explore.css';
import { SplitByPicker } from './explore/SplitByPicker';
import { Button } from '@/components/ui/Button';
import { SegmentedControl } from '@/components/ui'; // v0.10.914 dilim 2 (buton bütünlüğü)
import { PageShell } from '@/components/coremetry/PageShell';
// v0.10.1435 — panelden "Bu grafiği açıkla"
import { metricPanelSubject, useMetricPanelAsk } from '@/components/ai/metricPanelAsk';
import { usePublishPageOverlay } from '@/lib/pageContextOverlay';
import { exploreQueryAsk, exploreSelectedSeries } from './explore/panelAsk';
import { tf, useLang, useT } from '@/lib/i18n';
import { isAdditiveUnit } from '@/lib/chart/legendStats';
import { fmtSmart } from '@/lib/chartFmt';
import { serverText } from '@/lib/serverText';
import { fmtInt } from '@/lib/format/number';
import { QueryError, QueryErrorInline } from '@/components/QueryError';

// Explore (explore-v2 Phase 2) — the metric result mode is now the
// multi-query builder: up to four queries A–D (span signals or catalogue
// metrics) + one formula, rendered as a stack of cursor-synced
// TimeSeriesPanels with a combined group table. Builder state rides ?q=
// (compact JSON; urlCodec.ts); every legacy param shape stays decodable
// forever via seedFromLegacyParams (SavedViews + inbound links).
//
// Traces + repeats result modes keep their pre-v2 console (filter zone,
// presets) and URL shapes — those params remain the canonical form there.
// v0.10.1867 (Metrics Explorer Faz 2 dilim 2.7) — eski `source=metrics|logs`
// panelleri KALKTI: /explore span analitiği; metrik /metrics'e, log /logs'a
// yönlenir (exploreLegacySourceHref, ExplorePage).

// Boyutlar görünümü kendi paketinde: açmayan operatör indirmez.
const DimsView = lazy(() => import('./explore/DimsView'));
const NO_HIDDEN: Set<string> = new Set();

// drillDepth — bu geçmiş kaydına kaç inme adımıyla gelindi (location.state).
// Ekrandaki "Geri" buna bakar: 0 = link ya da yenileme, geçmişe basılmaz.
const drillDepth = (state: unknown): number => {
  const d = (state as { exploreDrill?: unknown } | null)?.exploreDrill;
  return typeof d === 'number' && d > 0 ? d : 0;
};
// Geçmiş kaydında ayrıca iki şey durur: Trace sekmesine nereden gelindi ve
// "nereden geliyor?" sorulan aralık. Adrese yazılmazlar: paylaşılan link ek bir
// ham tarama başlatmasın, "geri dön" de olmayan bir sayfayı göstermesin.
type Asked = Span & { letter?: string };
interface KeptState { exploreFrom?: CameFrom; exploreSpike?: Asked }
const kept = (state: unknown): KeptState => {
  const x = state as KeptState | null;
  const at = x?.exploreSpike;
  return {
    ...(typeof x?.exploreFrom?.label === 'string' ? { exploreFrom: x.exploreFrom } : {}),
    ...(at && at.to > at.from ? { exploreSpike: at } : {}),
  };
};
const historyState = (drill: number, k: KeptState) =>
  (drill || k.exploreFrom || k.exploreSpike ? { ...(drill ? { exploreDrill: drill } : {}), ...k } : null);

// The pristine builder's ?q= encoding — used to suppress the param entirely
// so a paramless /explore keeps showing the entry cards.
const DEFAULT_Q = encodeBuilder(defaultBuilderState());

function ExploreInner({ onSelfWrite }: {
  // v0.9.805 — "state şu an bu URL'i kodluyor" bildirimi. ExplorePage bunu
  // kullanarak KENDİ yazımımızı dışarıdan gelen bir navigasyondan ayırıyor;
  // olmasaydı sorgu imzasını anahtara katmak her düzenlemede remount
  // tetiklerdi.
  onSelfWrite: (search: string) => void;
}) {
  const lang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  // State→URL efekti geçmiş kaydını ezerken derinliği taşır; efekt konumu
  // dinlemez, o yüzden ref.
  const { state: navState, search: navSearch } = useLocation();
  const depth = drillDepth(navState);
  const depthRef = useRef(depth); depthRef.current = depth;
  // Mount başına bir kez: sonra bileşenin durumu gerçek.
  const [cameFrom] = useState<CameFrom | undefined>(() => kept(navState).exploreFrom);
  const [spikeAt, setSpikeAt] = useState<Asked | null>(() => kept(navState).exploreSpike ?? null);
  // "Yalnız X'i göster"den önceki sorgu; banttaki Geri ona döner.
  const [spikeBack, setSpikeBack] = useState<BuilderState | null>(null);
  const navStateRef = useRef(navState); navStateRef.current = navState;
  // Bir sonraki state→URL yazımı YENİ geçmiş kaydı mı (yalnız inme adımı, karar 6).
  const pushNextRef = useRef(false);

  // ── Decode the URL ONCE per mount (the page-level key remounts us on the
  // entry↔workspace boundary; state owns the truth afterwards). ───────────
  const builderSeed = useRef<BuilderState | null | undefined>(undefined);
  if (builderSeed.current === undefined) {
    builderSeed.current = seedFromLegacyParams(searchParams);
  }

  const [resultMode, setResultMode] = useState<ResultMode>(() => {
    const r = searchParams.get('result');
    if (r === 'traces' || r === 'repeats') return r;
    return 'metric';
  });
  // v0.10.1219 — aralık URL'den CANLI (useUrlRange). Yerel kopya iken
  // yalnız-aralık değişimi (geri/ileri, link) remount etmiyor (imza range'i
  // hashlemiyor) ve state→URL efekti eski aralığı geri yazıyordu; oturum
  // aralığı da hiç kaydedilmiyordu.
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);

  // ── Builder state (metric result mode) ───────────────────────────────────
  const [builder, setBuilder] = useState<BuilderState>(
    () => builderSeed.current ?? defaultBuilderState());
  // A / B tarafları (explore-ab S6): `?q=`nun yanında kendi parametresi.
  const [ab, setAb] = useState<Ab | null>(() => readUrlParams(searchParams, AB_URL_SPEC).ab);
  // Debounced copy drives BOTH the fetch fan-out and the ?q= write, so
  // typing in a filter doesn't fire a query per keystroke (plan: 300ms).
  const [debounced, setDebounced] = useState(builder);
  useEffect(() => {
    const t = window.setTimeout(() => setDebounced(builder), 300);
    return () => clearTimeout(t);
  }, [builder]);

  // v0.9.801 — KATALOG BİRİMİ GEÇ DOLDURMA. Picker dışındaki her tohum
  // yolu (metricCatalogueHref, ?metric= legacy dalı, dashboard panelinden
  // geçiş, v0.9.801 öncesi paylaşılmış ?q=) metrik-kaynaklı sorguyu
  // birimsiz kuruyordu; süre metrikleri o yüzden çıplak saniye basıyordu.
  // Halka burada kapanıyor: birimi eksik olan metriklerin katalog birimi
  // çözülüp STATE'e yazılıyor — böylece bir sonraki ?q= yazımı da 'u'
  // taşır ve link birimli paylaşılır. Katalog boşsa alan boş kalır.
  const unitPending = useMemo(() => metricsNeedingUnit(builder), [builder]);
  const resolvedUnits = useMetricUnits(unitPending);
  useEffect(() => {
    // withMetricUnits hiçbir şey değişmediyse AYNI referansı döndürür →
    // setBuilder bail-out eder, döngü yok.
    setBuilder(b => withMetricUnits(b, resolvedUnits));
  }, [resolvedUnits]);

  // Ephemeral interaction state — NOT in the URL (plan state model).
  const [zoomWindow, setZoomWindow] = useState<{ from: number; to: number } | null>(null);
  // Grafana-parite M1 — lokal zoom GERİ-YIĞINI (çift-tık = bir adım geri).
  // zoomWindow URL'e taşınmıyor (o ayrı karar); yığın da aynı efemer sınıfta.
  // zoomWindowRef: TSP'nin setSelect hook'u build anındaki onZoom closure'ını
  // tutar — zoom öncesi pencereyi ref'ten okumak stale-push'u önler.
  const zoomStackRef = useRef<Array<{ from: number; to: number } | null>>([]);
  const zoomWindowRef = useRef(zoomWindow); zoomWindowRef.current = zoomWindow;
  const handlePanelZoom = useCallback((f: number, t: number) => {
    zoomStackRef.current = pushZoom(zoomStackRef.current, zoomWindowRef.current);
    setZoomWindow({ from: f, to: t });
  }, []);
  const handlePanelZoomReset = useCallback(() => {
    const { stack, view } = popZoom(zoomStackRef.current);
    zoomStackRef.current = stack;
    // Yığın boşsa (ya da ilk zoom'un öncesi itilmişse) view null → tam
    // görünüme dön; zoom yokken zaten null → state değişmez (no-op).
    setZoomWindow(view ?? null);
  }, []);
  const [hiddenKeys, setHiddenKeys] = useState<Set<string>>(() => new Set());
  const [focusKey, setFocusKey] = useState<string | null>(null);
  // Açılır satırlar: soru kutusu, formül, grafik ayarları.
  const [askOpen, setAskOpen] = useState(false);
  const [formulaOpen, setFormulaOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const changed = changedSettings(builder);
  // Correlated Signals (task #6) — the exemplar ◆ click opens the pivot drawer
  // anchored on that trace instead of navigating away to /trace, keeping the
  // operator in Explore. This is the single highest-traffic cross-signal pivot.
  const [correlateAnchor, setCorrelateAnchor] = useState<PivotAnchor | null>(null);
  // v0.8.419 (DE4) — pin-to-dashboard modal state: the Panel converted
  // from a builder query, ready to append to a chosen dashboard.
  const [pinPanel, setPinPanel] = useState<import('@/lib/types').Panel | null>(null);
  // v0.9.236 — the pin button was rendered for EVERY role. A viewer could
  // open the modal, fill it in, and get the editor-gated 403 back as raw
  // text in the error line. Every other mutation surface in the app gates
  // on role (Alerts, Watchers, Slos, Monitors, Dashboards, Incidents,
  // Runbooks, the ⌘K registry); Explore had no useAuth at all. Empty set →
  // PanelStack passes onPin={undefined} → no button.
  const { user } = useAuth();
  const canPin = user?.role === 'admin' || user?.role === 'editor';
  const pinnableLetters = useMemo(
    () => (canPin
      ? new Set(builder.queries.filter(isPinnable).map(q => q.letter))
      : new Set<string>()),
    [builder.queries, canPin]);

  // ── Traces / repeats console state (pre-v2, unchanged shapes) ────────────
  const [filters, setFilters] = useState<FilterExpr[]>(
    () => decodeFilters(searchParams.get('filters')));
  const [mode, setMode] = useState<'builder' | 'advanced'>(
    () => (searchParams.get('mode') === 'advanced' ? 'advanced' : 'builder'));
  const [dsl, setDsl] = useState(() => searchParams.get('dsl') ?? '');
  // v0.9.270 — debounced copy, mirroring the builder's own 300ms above.
  //
  // The textarea fed `dsl` STRAIGHT into the fetch effect's dep list, so every
  // keystroke fired what this app's own handler calls "the heaviest uncached
  // read" (internal/api/api.go:3429). Server-side caching cannot absorb it:
  // the key is "traces:" + r.URL.RawQuery (api.go:3442), so each prefix is a
  // distinct key — a guaranteed MISS, and singleflight has nothing to
  // deduplicate. Worse, ANY filter disqualifies the trace_summary_5m fast
  // path (repo.go:1949 requires len(f.Filters) == 0), so each of those misses
  // is a raw GROUP BY trace_id.
  //
  // The damage is not "one wasted query per character" — it is filling the
  // ClickHouse read pool while an operator types, which is what starves the
  // hot endpoints that share it. The builder was given this exact treatment
  // when it was written; the advanced console predates it (v0.8.113) and was
  // never covered.
  const [dslDebounced, setDslDebounced] = useState(dsl);
  useEffect(() => {
    const t = window.setTimeout(() => setDslDebounced(dsl), 300);
    return () => clearTimeout(t);
  }, [dsl]);
  const [queryError, setQueryError] = useState<string | null>(null);
  // v0.9.867 (tutarlılık denetimi MT1) — queryError YALNIZ DSL sözdizimi
  // hatasını taşır (textarea'nın altındaki alan-seviyesi kutu). Okuma
  // hatasının sunucu metni ayrı tutuluyor, yoksa non-DSL hatalarda
  // atılıyordu ve sonuç alanı sessizce boş kalıyordu.
  const [readErr, setReadErr] = useState<string | null>(null);
  // Retry kaynağı: bu iki okuma elle fetch, react-query refetch'i yok.
  const [retryNonce, setRetryNonce] = useState(0);
  const [repeatGroupBy, setRepeatGroupBy] = useState<string[]>(
    () => (searchParams.get('groupBy') ?? '').split(',').filter(Boolean));
  const [repeatMin, setRepeatMin] = useState(
    () => parseInt(searchParams.get('minRepeats') ?? '5', 10) || 5);
  const [repeats, setRepeats] = useState<import('@/lib/types').RepeatedSpanRow[] | null | undefined>(undefined);
  const [traces, setTraces] = useState<import('@/lib/types').TraceRow[] | null | undefined>(undefined);
  const [traceTotal, setTraceTotal] = useState<number | undefined>(undefined);
  const [traceHasMore, setTraceHasMore] = useState(false);
  // v0.9.284 — the counting mode is a QUERY, not a decoration. It used
  // to be pinned to 'approx' so the footer could render "of ~M", and
  // that single field held the trace_summary_5m fast path shut
  // (repo.go gates the MV on CountMode skip/""): the same unfiltered
  // search /traces answered from the MV, /explore answered from raw
  // spans. Default 'skip'; the exact count is opt-in behind the same
  // "Show total" affordance /traces uses, and lives in the URL so a
  // shared view keeps the choice.
  const [showTotal, setShowTotal] = useState(
    () => searchParams.get('count') === 'exact');
  const [traceLimit, setTraceLimit] = useState(
    () => parseInt(searchParams.get('limit') ?? '50', 10) || 50);
  const [extraCols, setExtraCols] = useState<string[]>(
    () => (searchParams.get('cols') ?? '').split(',').map(s => s.trim()).filter(Boolean));
  // v0.10.320 (DataTable/ContextBar audit dilim 8, Explore) — trace sonuç
  // tablosunun öznitelik kolonları için SUNUCU tercihi (useTablePrefs
  // 'explore-traces'; Traces v0.10.251 ile aynı sözleşme, ayrı anahtar —
  // Explore geçici bir çalışma yüzeyi, Traces'ın tercihini ezmemeli).
  // Öncelik URL cols= (deep link) > sunucu > varsayılan (boş). URL'de cols
  // yokken sunucu modeli BİR KEZ benimsenir; sonrası operatör değişikliği
  // (ColumnManager → setExtraCols) sunucu modelinden farklıysa kaydedilir.
  const prefs = useTablePrefs('explore-traces');
  const urlHadCols = useRef(!!(searchParams.get('cols') ?? '').trim());
  const prefsAdopted = useRef(false);
  useEffect(() => {
    if (prefs.model === undefined || prefsAdopted.current) return;
    prefsAdopted.current = true;
    if (urlHadCols.current || !prefs.model) return;
    const hidden = new Set(prefs.model.hidden);
    const extras = prefs.model.order.filter(id => !hidden.has(id)).slice(0, MAX_TRACE_EXTRA_COLS);
    if (extras.length) setExtraCols(extras);
  }, [prefs.model]);
  useEffect(() => {
    if (!prefsAdopted.current) return;
    const server = prefs.model ? prefs.model.order.filter(id => !prefs.model!.hidden.includes(id)) : null;
    if (server && server.join(',') === extraCols.join(',')) return;
    if (!server && extraCols.length === 0) return;
    prefs.save({ v: 1, order: extraCols, hidden: [], sig: 'explore-traces' });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [extraCols]);

  const [services, setServices] = useState<string[]>([]);
  const [heatmap, setHeatmap] = useState<Heatmap | null | undefined>(undefined);
  // v0.9.1202 — metrik-histogram ısı haritasının "neden boş" notu (VM
  // Faz 2 note alanı: "_bucket serisi bulunamadı — histogram olmayabilir").
  const [heatmapNote, setHeatmapNote] = useState<string | null>(null);
  const [heatmapErr, setHeatmapErr] = useState<unknown>(null);
  // busy — veri EKRANDA kalırken süren okuma (v0.9.939, C2 keep-previous).
  // `undefined` ilk yükleme, `busy` yenileme; ikisi ayrı sorular ve tek
  // bayrakla anlatılamaz.
  const [busy, setBusy] = useState(false);
  const [cellExemplar, setCellExemplar] = useState<HeatmapCellRef | null>(null);
  // Phase 4.2 — heatmap box-select → BubbleUp. The dragged (time × latency)
  // rectangle becomes the selection; query A's filters/DSL are the baseline.
  const [boxSel, setBoxSel] = useState<
    { timeFromNs: number; timeToNs: number; lowDurMs: number; highDurMs: number; count: number } | null
  >(null);
  // v0.9.1113 (Faz 5 BubbleUp keşfedilebilirliği) — tek-tık hata diff'i:
  // sürükleme öğrenmeden "hatalarda ne farklı?" sorusu. Baseline aynı
  // (sorgu A), seçim status=error; pencere tam sorgu penceresi. Kutu
  // seçimi gibi geçici analiz durumu — bilinçli URL dışı (boxSel emsali).
  const [errDiff, setErrDiff] = useState(false);

  const exploreRange = useMemo(() => timeRangeToNs(range), [range]);
  // v0.9.83 — panellerin x-ekseni sorgu penceresine sabit (madde 2).
  const xRangeSec = useMemo(() => ({ from: exploreRange.from / 1e9, to: exploreRange.to / 1e9 }), [exploreRange]);

  // Recent-queries ring + entry-screen gate (Phase-1 behaviour preserved).
  const { history, save: saveHistory } = useQueryHistory();
  // v0.9.849 — halkadan geri yükleme. Kayıt TAM arama dizesini saklıyor,
  // yani geri dönüş builder state'ini elle kurmak değil o URL'e GİTMEK.
  // ExplorePage'in imza-anahtarı (v0.9.805) bu navigasyonu kendi
  // yazımızdan ayırıp remount tetikliyor; ExploreInner de URL'i mount'ta
  // bir kez okuyor — mekanizma zaten yerindeydi, eksik olan listeydi.
  //
  // PUSH (replace DEĞİL): sayfanın kendi state→URL yazımı geçmişi
  // kirletmemek için replace kullanır, ama bu bir operatör navigasyonudur
  // ve tarayıcının geri düğmesi onu geri alabilmeli.
  const applyHistory = useCallback((search: string) => {
    navigate(`/explore${search}`, { preventScrollReset: true });
  }, [navigate]);
  const [hasParams, setHasParams] = useState(() => hasMeaningfulParams(searchParams));
  const seedNextRef = useRef<string | null>(null);

  // ── State → URL ───────────────────────────────────────────────────────────
  // Metric mode writes the canonical ?q=; traces/repeats keep writing their
  // legacy shapes (those params ARE the canonical form for those surfaces). replace keeps history clean.
  useEffect(() => {
    let queryEntries: Array<[string, string | number | undefined | null | false]>;
    if (resultMode === 'metric') {
      // A pristine default builder writes NO params so the paramless
      // /explore entry screen (question cards) survives — the exact
      // old-workspace semantics where all-defaults produced an empty qs.
      const enc = encodeBuilder(debounced);
      queryEntries = [['q', enc !== DEFAULT_Q ? enc : ''], ['ab', debounced.viz === 'dims' ? AB_URL_SPEC.ab.encode(ab) : '']];
    } else {
      queryEntries = [
        ['result',  resultMode],
        ['filters', mode === 'builder' ? encodeFilters(filters) : ''],
        ['dsl',     mode === 'advanced' ? dslDebounced : ''],
        ['mode',    mode === 'advanced' ? 'advanced' : ''],
        ['limit',   resultMode === 'traces' && traceLimit !== 50 ? traceLimit : ''],
        // v0.9.284 — the count choice is part of the shared view. Only
        // the non-default is written, so an ordinary URL stays clean and
        // the MV fast path is what a fresh link gets.
        ['count',   resultMode === 'traces' && showTotal ? 'exact' : ''],
        ['cols',    resultMode === 'traces' ? extraCols.join(',') : ''],
        ['groupBy', resultMode === 'repeats' ? repeatGroupBy.join(',') : ''],
        ['minRepeats', resultMode === 'repeats' && repeatMin !== 5 ? repeatMin : ''],
      ];
    }
    // queryQs — SAHİP OLUNAN parametrelerin dizesi; `meaningful` bunun
    // uzunluğundan çıkıyor. rebuildPreserving KULLANILMAZ: yabancı bir
    // parametre (ör. `?ai=`) boş bir sorguyu "anlamlı" gösterir ve
    // paramsız /explore giriş ekranı (soru kartları) kaybolurdu.
    const queryQs = buildQuery(queryEntries);
    // v0.9.940 (A7) — asıl URL yazımı yabancı parametreleri KORUR. Bu
    // efekt dizeyi sıfırdan kuruyordu, yani AI çekmecesinin `?ai=`i bir
    // filtre düzenlemesinde siliniyor, çekmece kendiliğinden kapanıyordu
    // (K4/K9 ile aynı sınıfın üçüncü doğuşu).
    const qs = rebuildPreserving(window.location.search,
      [...queryEntries, ['range', encodeRange(range)]]);
    const next = qs ? `?${qs}` : '';
    // v0.9.805 — navigate'ten ÖNCE ve KOŞULSUZ. Bu satır "ekrandaki state
    // şu URL'e karşılık geliyor" diyor; ExplorePage gelen bir URL'i bununla
    // karşılaştırıp kendi yankımızı remount etmiyor. Koşulsuz, çünkü
    // navigate atlanan durumda da (next zaten adres çubuğundaysa) bildirim
    // güncel olmalı — remount sonrası kanonikleşen URL bunun tipik hâli.
    onSelfWrite(next);
    const push = pushNextRef.current;
    pushNextRef.current = false;
    const keep: KeptState = {
      ...(cameFrom ? { exploreFrom: cameFrom } : {}),
      ...(spikeAt && resultMode === 'metric' ? { exploreSpike: spikeAt } : {}),
    };
    const d = depthRef.current + (push ? 1 : 0);
    if (next !== window.location.search || keep.exploreSpike?.from !== kept(navStateRef.current).exploreSpike?.from) {
      navigate(`/explore${next}`, { preventScrollReset: true, replace: !push, state: historyState(d, keep) });
    }
    const meaningful = queryQs.length > 0;
    setHasParams(meaningful);
    // Seed-skip (Phase-1): the first canonical URL of a mount is the seed a
    // card / deep link / saved view produced — only divergence is recorded.
    if (seedNextRef.current === null) {
      seedNextRef.current = next;
    }
    if (meaningful && next !== seedNextRef.current) {
      const desc = resultMode === 'metric'
          ? builderDesc(debounced)
          // dslDebounced, not dsl: the history entry must describe the query
          // that actually ran, and this effect now wakes on the debounced
          // value. Reading the live one would label the entry with a keystroke
          // that was never sent.
          : legacyHistoryDesc({ resultMode, mode, dsl: dslDebounced, filters, repeatMin, repeatGroupBy });
      saveHistory(desc, next);
    }
  }, [resultMode, debounced, ab, filters, dslDebounced, mode, range, traceLimit, showTotal, extraCols, repeatMin, repeatGroupBy, navigate, saveHistory, onSelfWrite, cameFrom, spikeAt]);

  // Service options for the traces/repeats filter suggestions. Gated on
  // hasParams (entry screen fires no workspace fetches — Phase-1 finding).
  // v0.9.134 (scale-audit 2026-07-20 CHECK 1) — bounded to top-500 by
  // traffic: this list is only a SEED for FilterBuilder's service.name
  // autocomplete; the builder already runs a debounced live server search
  // (api.attributeValues, substring-aware) for the long tail, so at 1000s
  // of services an unbounded all-window catalogue was pure waste.
  useEffect(() => {
    if (!hasParams || resultMode === 'metric') return;
    api.services(timeRangeToNs(range), 500)
      .then(s => setServices((s ?? []).map(x => x.name)))
      .catch(() => setServices([]));
  }, [range, hasParams, resultMode]);

  // Değer önerisi tohumları (istemcide süzülür; canlı öneri sunucudan).
  // Kimliği yalnız servis listesiyle değişir.
  const suggestedValues = useMemo(() => ({
    'service.name': services,
    'resource.service.name': services,
    ...EXPLORE_STATIC_SEEDS,
  }), [services]);

  // ── Global daraltmalar (UX denetimi B2/K9, v0.9.942) ─────────────────────
  //
  // env: Topbar EnvPicker'ın `?env=`i (global, yapışkan). cluster:
  // EndpointDetail→Explore pivotunun taşıdığı sayfa-yerel `?cluster=`
  // (pages/endpoints/links.ts). İkisi de bugüne dek adres çubuğunda
  // DURUYOR ama sorguya GİRMİYORDU — picker'ın VARLIĞI yalan söylüyordu.
  //
  // searchParams'tan okunuyor, state'e KOPYALANMIYOR: ikisi de bu sayfanın
  // sahip olmadığı paramlar (env'in sahibi Topbar, cluster'ın sahibi gelen
  // link). A7'nin rebuildPreserving'i sayesinde artık silinmiyorlar, o
  // yüzden URL tek kaynak olarak yeterli.
  const [env] = useUrlEnv();
  const clusterScope = searchParams.get('cluster') ?? '';
  const scoped = useMemo(
    () => applyGlobalScope(debounced, env, clusterScope),
    [debounced, env, clusterScope]);

  // Boyutlar görünümünde grafik tek sorgunun bağlamıdır; öteki görünümlerde
  // nesneler AYNEN (kimlik dahil) geçer.
  const dimsOn = debounced.viz === 'dims';
  // A/B seçiliyken grafik iki tarafın çizgisidir. Gruplu süzgeç çiple
  // birleşmiyorsa (null) tek sorgunun grafiği kalır ve sebebi yazılır.
  const sides = dimsOn && abReady(ab) ? ab : null;
  const [chartState, chartScoped] = useMemo(() => {
    if (!dimsOn) return [debounced, scoped];
    const pair = sides && ([abChartState(debounced, sides), abChartState(scoped, sides)] as const);
    return pair && pair[0] && pair[1] ? [pair[0], pair[1]] : [dimsChartState(debounced), dimsChartState(scoped)];
  }, [dimsOn, debounced, scoped, sides]);
  const abChart = sides !== null && chartState.queries.length === 2;
  // Toplanabilir ölçüde ilk değerler ve "Diğer" yığılır: tepe, genel toplamdır.
  const dimsStacked = dimsOn && !abChart && chartState.queries.length > 0 && isAdditiveUnit(queryUnit(chartState.queries[0]));
  const dimsQ = useMemo(() => (dimsOn ? dimsTarget(scoped) : undefined), [dimsOn, scoped]);
  const dimsBase = useMemo(() => (dimsOn ? dimsTarget(debounced) : undefined), [dimsOn, debounced]); // kapsamsız: bağlantılar kapsamı ayrı taşır

  // ── Builder fan-out (react-query; inactive modes pass from=0 → disabled) ──
  const builderActive = hasParams && resultMode === 'metric';
  const builderFrom = builderActive && debounced.viz !== 'heatmap' ? exploreRange.from : 0;
  // D5 — eligible span queries fetch series + exemplars in ONE resolver call;
  // exemplarsByLetter (◆ glyphs) comes from the same hook now. v0.8.332
  // (pivot Phase 3): otlpExemplarsByLetter adds REAL OTLP exemplar ◆ for
  // single-service catalogue-metric queries; clicks ride the same
  // onExemplarClick → CorrelationContextDrawer path as the span-derived ones.
  const {
    byLetter, totalByLetter, cappedByLetter, othersByLetter, noteByLetter, stepByLetter,
    exemplarsByLetter, otlpExemplarsByLetter,
    anyLoading, errorByLetter,
    // v0.9.824 — önceki dönem (hayalet). Karşılaştırma kapalıyken üçü de
    // boş/0 döner ve ikinci fan-out HİÇ koşmaz.
    compareByLetter, compareStepByLetter, compareOffsetNs, exemplarReads,
  } = useExploreQueries(
    chartScoped,
    builderFrom,
    exploreRange.to,
  );
  // Phase 3.3 — deploy markers + SLO thresholds for pinned-service queries.
  //
  // `debounced`, `scoped` DEĞİL (v0.9.942): bu kanca yalnız pinnedService /
  // pinnedOperation okuyor ve env/cluster çipleri servis pinini
  // DEĞİŞTİRMİYOR. Kapsanmış state'i vermek aynı deploy/SLO listesini ikinci
  // bir memo kimliği altında yeniden hesaplatırdı, tek kazancı olmadan.
  const { byLetter: overlaysByLetter, deployReads, eventReads } = useExploreOverlays(chartState, builderFrom, exploreRange.to);
  const overlayUnread = unreadParts([
    ...deployReads.map(q => [tn('svc.unread.deploys'), q] as const),
    ...eventReads.map(q => [tn('nav.events'), q] as const),
    ...exemplarReads.map(q => [tn('unread.exemplars'), q] as const),
  ], lang);
  const panels = useMemo(
    () => buildPanels(chartState, {
      byLetter,
      // v0.9.804 — builderFrom, AYNEN fetch'e giden değer. 0 = fan-out
      // devre dışı (paramsız /explore) ve paneller "idle" olur; bu ayrım
      // olmadan A paneli sonsuza dek dönüyordu.
      from: builderFrom,
      errorByLetter,
      exemplarsByLetter, overlaysByLetter, totalByLetter,
      otlpExemplarsByLetter, cappedByLetter, othersByLetter, lang, noteByLetter, stepByLetter,
      compareByLetter, compareStepByLetter, compareOffsetNs,
    }),
    [chartState, byLetter, builderFrom, errorByLetter, exemplarsByLetter,
     overlaysByLetter, totalByLetter, otlpExemplarsByLetter, cappedByLetter, othersByLetter, lang, noteByLetter,
     stepByLetter, compareByLetter, compareStepByLetter, compareOffsetNs],
  );
  const dimsPanels = useMemo(() => (abChart && sides && dimsBase
    ? mergeAbPanels(panels, queryDesc({ ...dimsBase, splitBy: [] }), { a: sideName(sides.a, lang), b: sideName(sides.b, lang) })
    : panels), [abChart, sides, dimsBase, panels, lang]);
  // v0.10.1435 — panelden "Bu grafiği açıkla": panelin ⋯ menüsündeki ✨ harfin
  // FETCH edilen sorgusunu (scoped: env/cluster kapsamı dahil) yük olarak bırakır;
  // pencere sayfa aralığı, brush yerel zoomWindow, seçili seri GroupTable
  // izolasyonu / odağı. Aynı seçimler sohbet bağlamına da yayınlanır.
  const { enabled: askOn, ask: askPanel } = useMetricPanelAsk();
  const askLetter = useCallback((letter: string) => {
    const q = scoped.queries.find(x => x.letter === letter);
    const payload = q ? exploreQueryAsk(q) : null;
    const p = panels.find(x => x.letter === letter);
    if (!payload || !p) return;
    const sel = exploreSelectedSeries(letter, p.series.map(x => x.label), hiddenKeys, focusKey);
    const subj = metricPanelSubject(`x.${letter}`, { fromNs: exploreRange.from, toNs: exploreRange.to },
      zoomWindow ? { fromNs: zoomWindow.from * 1e9, toNs: zoomWindow.to * 1e9 } : null, sel);
    if (subj) askPanel(subj, payload);
  }, [scoped, panels, hiddenKeys, focusKey, exploreRange, zoomWindow, askPanel]);
  const overlaySeries = useMemo(
    () => panels.flatMap(p => exploreSelectedSeries(p.letter, p.series.map(x => x.label), hiddenKeys, focusKey)),
    [panels, hiddenKeys, focusKey]);
  usePublishPageOverlay({
    brush: zoomWindow ? { fromMs: zoomWindow.from * 1000, toMs: zoomWindow.to * 1000 } : undefined,
    selectedSeries: overlaySeries,
  });
  // Harf başına hata bandı — panellerin İÇİNDEKİ mesajın üstünde, sayfa
  // seviyesinde bir özet. Eskiden yalnız ilk hatayı basıyordu.
  const builderErrors = useMemo(
    () => Object.entries(errorByLetter).sort(([a], [b]) => a.localeCompare(b)),
    [errorByLetter]);
  const anyProduces = debounced.queries.some(produces);
  // v0.10.967 — tablo standardı T12: GroupTable seri yokken durumunu
  // (yükleniyor / hata / boş) panellerin durumundan tablonun İÇİNDE çizer;
  // başlık kalır. undefined = hiç sorgu istenmedi (giriş ekranı kapısı).
  const groupState = useMemo(() => groupTableState(panels), [panels]);

  // Heatmap viz — the LatencyHeatmap path, driven by query A (panel header
  // states it). Gated exactly like the pre-v2 heatmap fetch.
  //
  // v0.9.810 — bağımlılık DARALDI. Eskiden `debounced` (tüm builder state)
  // ve `exploreRange` nesnesi dep'teydi; oysa istek yalnız ÜRETEN İLK
  // SORGUNUN filtrelerini + DSL'ini + pencereyi + bucket sayısını
  // taşıyor. B'nin agg'ini değiştirmek ya da formülü yazmak, girdisine hiç
  // dokunmadan sayfanın en pahalı taramasını (ham spans log-ölçek ızgarası)
  // yeniden tetikliyordu. İmza SAF ve testli (heatmapSig.ts) — bir alan
  // isteğe girerse imzaya da girmek zorunda.
  const heatmapBuckets = heatmapBucketCount(1);
  const heatmapSig = heatmapQuerySig(
    debounced, exploreRange.from, exploreRange.to, heatmapBuckets);
  useEffect(() => {
    // Any query / range / viz change invalidates a pending box-select — the
    // dragged rectangle no longer maps onto the heatmap about to render.
    setBoxSel(null);
    if (!builderActive || debounced.viz !== 'heatmap') return;
    const a = debounced.queries.find(produces);
    if (!a) { setHeatmap(null); return; }
    // v0.9.939 (UX denetimi C2/Ö18) — BLANK YOK. `setHeatmap(undefined)`
    // her ayarlanmış düzenlemede sayfanın EN pahalı sorgusunu (ham spans
    // log-ölçek ızgarası, ≤3s bütçe) sıfırdan çizdiriyordu: operatör her
    // filtre dokunuşunda grafiğini kaybediyor, aynı sayfadaki ÇİZGİ modu
    // ise keepPreviousData ile akıcı kalıyordu. Artık eldeki ızgara
    // ekranda kalır, başlıkta "yenileniyor" izi belirir; ilk yüklemede
    // (veri yok) davranış aynı — spinner.
    setBusy(true);
    // v0.8.300 (quality bar S3) — the debounced builder still fires on every
    // settled edit; without cancellation an older heatmap can land last.
    // v0.9.939 (C3) — bayrağa GERÇEK İPTAL eklendi: superseded tarama
    // aksi halde max_execution_time'a kadar CH'de koşuyordu.
    const g = raceGuard();
    const fs = effectiveFilters(a);
    const { from, to } = exploreRange;
    // v0.9.1202 — metrik-kaynak sorgu A: ısı haritası ham span taraması
    // değil, metriğin KENDİ explicit-histogram kovaları
    // (/api/metrics/histogram — metricsource seam'i, VM Faz 2'den beri
    // sunucuda hazırdı ama Explore'dan erişilemiyordu). Dönüştürücü
    // panolarınkiyle AYNI (histogramResultToHeatmap) — iki yüzey tek
    // le-düzeni yorumu taşır.
    if (a.source === 'metric') {
      if (!a.metric) { setHeatmap(null); setBusy(false); return g.cancel; }
      const stepS = Math.max(1, Math.round((to - from) / 1e9 / heatmapBuckets));
      api.metricHistogram({
        name: a.metric, service: a.scope || undefined,
        filters: fs.length ? JSON.stringify(fs) : undefined,
        from, to, step: stepS,
      })
        .then(h => {
          if (!g.ok()) return;
          setHeatmapErr(null);
          setHeatmap(h ? histogramResultToHeatmap(h, a.unit) : null);
          setHeatmapNote(serverText(h?.note, h?.meta?.noteMsg) ?? null);
          setBusy(false);
        })
        .catch((e: unknown) => { if (!g.ok()) return; setHeatmap(null); setHeatmapErr(e); setHeatmapNote(null); setBusy(false); });
      return g.cancel;
    }
    setHeatmapNote(null);
    api.spanHeatmap({
      filters: fs.length ? JSON.stringify(fs) : undefined,
      dsl: a.dsl.trim() || undefined,
      // v0.9.707 — sabit 80 → genişlik-türevi (~12px/sütun, 40..240).
      from, to, buckets: heatmapBuckets,
      clusterRule: clusterRuleParam(JSON.stringify(fs), a.dsl),
    }, g.signal)
      .then(h => { if (!g.ok()) return; setHeatmapErr(null); setHeatmap(h ?? null); setBusy(false); })
      .catch((e: unknown) => { if (!g.ok()) return; setHeatmap(null); setHeatmapErr(e); setBusy(false); });
    return g.cancel;
    // debounced/exploreRange BİLEREK dep değil: ikisinin de heatmap'e
    // giden parçaları heatmapSig'in İÇİNDE ve effect gövdesi her koşuda
    // güncel değerleri okuyor. Kimliklerini dep'e koymak daraltmayı
    // geçersiz kılardı.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [builderActive, heatmapSig]);

  // ── Traces / repeats fetches (pre-v2 behaviour, scoped to their modes) ───
  useEffect(() => {
    if (!hasParams || resultMode === 'metric') return;
    setQueryError(null);
    setReadErr(null);
    // v0.9.939 (C2/C3) — bayrak + GERÇEK İPTAL (raceGuard) ve BLANK YOK:
    // liste/repeats modları her düzenlemede ekranı boşaltıyordu, çizgi modu
    // boşaltmıyordu. Superseded ham-spans taraması artık iptal ediliyor.
    const g = raceGuard();
    const cancelledRef = { get v() { return !g.ok(); } };
    const { from, to } = timeRangeToNs(range);
    // Sayfa kapsamı (ortam, gelen ?cluster=) burada da uygulanır: grafikten
    // açılan liste grafiğin saydığından geniş olmasın.
    const chips = scopeChips(env, clusterScope);
    const all = mode === 'builder' ? [...chips, ...filters] : chips;
    const filterArg = all.length ? JSON.stringify(all) : undefined;
    const dslArg    = mode === 'advanced' && dslDebounced.trim() ? dslDebounced : undefined;

    setBusy(true);
    if (resultMode === 'traces') {
      api.traces({
        filters: filterArg, dsl: dslArg,
        clusterRule: clusterRuleParam(filterArg, dslArg),
        from, to,
        sort: 'time', order: 'desc',
        limit: traceLimit,
        count: showTotal ? 'exact' : 'skip',
        extraAttrs: extraCols.length ? extraCols.join(',') : undefined,
      }, g.signal)
        .then(r => {
          if (cancelledRef.v) return;
          setBusy(false);
          setTraces(r.traces ?? []);
          setTraceTotal(r.total);
          setTraceHasMore(r.hasMore ?? false);
        })
        .catch(err => {
          if (cancelledRef.v) return;
          setBusy(false);
          setTraces(null);
          const msg = String(err?.message ?? err);
          // DSL sözdizimi hatası textarea'nın ALTINDA (alan-seviyesi); her
          // okuma hatasının metni ise sonuç alanındaki QueryError'a iner.
          // v0.9.867 öncesi ikincisi ATILIYORDU ve null hiçbir dala girmediği
          // için sonuç alanı bomboş kalıyordu (MT1).
          setQueryError(msg.includes('DSL') ? apiErrorText(msg) : null);
          setReadErr(msg);
        });
    } else {
      api.spanRepeats({
        filters: filterArg, dsl: dslArg,
        from, to,
        groupBy: repeatGroupBy.length ? repeatGroupBy : ['db.statement'],
        clusterRule: clusterRuleParam(filterArg, dslArg, repeatGroupBy.join(',')),
        minRepeats: repeatMin,
      }, g.signal)
        .then(r => { if (cancelledRef.v) return; setBusy(false); setRepeats(r ?? []); })
        .catch(err => {
          if (cancelledRef.v) return;
          setBusy(false);
          setRepeats(null);
          const msg = String(err?.message ?? err);
          setQueryError(msg.includes('DSL') ? apiErrorText(msg) : null);
          setReadErr(msg);
        });
    }
    return g.cancel;
  }, [resultMode, range, filters, dslDebounced, mode, traceLimit, showTotal, extraCols, repeatMin, repeatGroupBy, hasParams, retryNonce, env, clusterScope]);

  // ── Builder mutators ──────────────────────────────────────────────────────
  const setQuery = (i: number, q: BuilderState['queries'][number]) =>
    setBuilder(b => ({ ...b, queries: b.queries.map((x, j) => (j === i ? (b.viz === 'dims' ? dimsEdit(x, q) : q) : x)) }));
  const addQuery = () => setBuilder(b => {
    const l = nextLetter(b.queries);
    return l ? { ...b, queries: [...b.queries, blankQuery(l)] } : b;
  });
  // v0.9.847 — çoğaltma. Karar SAF (model.duplicateQueryAt): harf tahsisi,
  // konum ve DERİN kopya tek yerde ve tabloyla test'li. Dolu havuzda helper
  // GİRDİYİ AYNEN döndürdüğü için setBuilder bail-out eder (yeni state
  // nesnesi bile kurulmaz), render tetiklenmez.
  const duplicateQuery = (i: number) => setBuilder(b => {
    const queries = duplicateQueryAt(b.queries, i);
    return queries === b.queries ? b : { ...b, queries };
  });
  const removeQuery = (i: number) =>
    setBuilder(b => ({ ...b, queries: b.queries.filter((_, j) => j !== i) }));

  // v0.9.848 — GroupTable satırından pivot. Tablo hangi HARFTEN hangi
  // çiftlerle istendiğini söylüyor; sorguyu bulup düzenlemek sayfanın işi.
  // pivotQuery null döndüğünde (uygulanamaz ya da sonuç bugünkünün AYNISI)
  // state'e dokunulmuyor — aynı çipi silip yeniden eklemek `filters`
  // dizisinin sırasını, dolayısıyla querySignature'ı değiştirir ve veri hiç
  // değişmemişken garanti bir cache MISS + yeni fan-out üretirdi.
  const pivotFromRow = useCallback((
    letter: string, pairs: PivotPair[], mode: PivotMode,
  ) => setBuilder(b => {
    const i = b.queries.findIndex(x => x.letter === letter);
    if (i < 0) return b;
    const next = pivotQuery(b.queries[i], pairs, mode);
    if (!next) return b;
    return { ...b, queries: b.queries.map((x, j) => (j === i ? next : x)) };
  }), []);

  // ── Boyutlar görünümü (explore-ab S5) ───────────────────────────────────
  const editTarget = useMemo(() => dimsTarget(builder), [builder]);
  const scopeFilters = useMemo(() => scopeChips(env, clusterScope), [env, clusterScope]);
  const withTarget = (q: BuilderState['queries'][number]): BuilderState =>
    ({ ...builder, queries: builder.queries.map(x => (x === editTarget ? q : x)) });
  // İnme = yeni geçmiş kaydı. Henüz adrese yazılmamış düzenleme (300 ms) önce
  // bugünkü kayda işlenir, yoksa Geri onu da silerdi.
  const flushEdit = () => {
    if (builder === debounced) return;
    const qs = `?${rebuildPreserving(window.location.search, [['q', encodeBuilder(builder)], ['range', encodeRange(range)]])}`;
    onSelfWrite(qs);
    navigate(`/explore${qs}`, { preventScrollReset: true, replace: true, state: historyState(depth, kept(navState)) });
  };
  const drill = (k: string, v: string) => {
    const nq = editTarget && (sides ? drillAb(editTarget, k, v, scopeFilters, sides) : drillQuery(editTarget, k, v, scopeFilters));
    if (!nq) return;
    flushEdit();
    pushNextRef.current = true;
    const next = withTarget(nq);
    setBuilder(next);
    setDebounced(next);
  };
  const excludeValue = (k: string, v: string) => {
    const nq = editTarget && excludeQuery(editTarget, k, v);
    if (nq) setBuilder(withTarget(nq));
  };
  // A/B: iki satırdan seçmek ve kapatmak inme gibi yeni geçmiş kaydıdır;
  // tarafları elle düzenlemek değildir.
  const goAb = (nq: BuilderState['queries'][number], next: Ab | null) => {
    flushEdit();
    pushNextRef.current = true;
    const nb = withTarget(nq);
    setBuilder(nb);
    setDebounced(nb);
    setAb(next);
  };
  const pickAb = (a: (string | undefined)[], b: (string | undefined)[]) => {
    const r = editTarget && pickSides(editTarget, a, b, scopeFilters);
    if (r) goAb(r.q, r.ab);
  };
  const undone = useMemo(() => (dimsOn && editTarget ? undoDrill(editTarget) : null), [dimsOn, editTarget]);
  const dimsBack = depth > 0 ? () => navigate(-1) : undone ? () => setBuilder(withTarget(undone)) : undefined;

  // v0.9.930 — GroupTable satırından KAYNAĞA iniş. Karar saf
  // (explore/sourceHref.ts); burası yalnız harfi sorguya çeviriyor ve
  // pencereyi veriyor. Pencere `range` — panellerin fetch edildiği aralığın
  // ta kendisi; ayrı bir "şimdi" hesaplamak pivotHref'in var olma sebebi
  // olan kaymayı geri getirirdi.
  //
  // Formül satırının (ƒ) tek bir kaynağı YOK: birden çok harfin aritmetiği
  // hangi span kümesine iner sorusunun dürüst cevabı "hiçbirine".
  // Hedef Trace sekmesidir (tracesLink.ts); gruplu süzgeç /traces'e gider.
  const tracesTarget = useCallback((
    q: BuilderState['queries'][number], from: CameFrom, o: { pairs?: PivotPair[]; filters?: FilterExpr[]; at?: Span } = {},
  ): SourceTarget => exploreTracesTarget(q, {
    ...o, window: o.at ?? range, scope: { env, cluster: clusterScope }, search: navSearch, from,
  }), [range, env, clusterScope, navSearch]);
  // Satırın değeri yoksa (bölünmemiş sorgu) geldiği yer servisin kendisidir.
  const whole = useCallback((q: BuilderState['queries'][number]) => q.scope || tn('exploreP.cfg.serviceAll'), [tn]);
  const sourceTargetFor = useCallback((letter: string, pairs: PivotPair[]): SourceTarget => {
    const q = builder.queries.find(x => x.letter === letter);
    if (!q) {
      return { ok: false, why: tn('exploreP.formulaNoSource') };
    }
    return tracesTarget(q, { kind: 'table', label: pairs.map(p => dimValue(p.k, p.v, lang)).join(' · ') || whole(q) }, { pairs });
  }, [builder.queries, tracesTarget, whole, lang, tn]);

  const openTarget = useCallback((t: SourceTarget) => {
    if (t.ok) navigate(t.href, { state: t.state ?? null });
  }, [navigate]);
  const openSourceFromRow = useCallback((letter: string, pairs: PivotPair[]) => openTarget(sourceTargetFor(letter, pairs)),
    [sourceTargetFor, openTarget]);

  // ── Sıçrama nereden geliyor? (spike.ts) ──────────────────────────────────
  // İşaret ekrandaki noktalardan bulunur, ek istek yok; okuma yalnız basınca.
  const spike = useMemo(() => (dimsOn ? null : findSpike(panels, debounced.queries)), [dimsOn, panels, debounced.queries]);
  // Sorulan sorgu: yer cümlesi tek sorgunundur (ilk uygun span sorgusu).
  // Bant açıkken harf sabittir: daraltma başka sorguda yeni bir işaret çıkarsa da cümle yerinde kalır.
  const spikeLetter = spikeAt?.letter ?? (spike ? debounced.queries.find(q => q.letter === spike.letter) : debounced.queries.find(q => produces(q) && spikeMeasure(q)))?.letter;
  const spikeQ = scoped.queries.find(q => q.letter === spikeLetter);
  // Serinin adı değeridir ("west"); alan adı grafiğin kendi lejantında yazıyor.
  const seriesName = useCallback((s: { label: string; pivot?: { pairs: PivotPair[] } }) =>
    s.pivot?.pairs.map(p => dimValue(p.k, p.v, lang)).join(' · ') || rowName({ label: s.label }, lang), [lang]);
  const spikeSeries = spike && panels.find(p => p.letter === spike.letter)?.series.find(s => s.label === spike.label);
  const spikeName = spikeSeries ? seriesName(spikeSeries) : '';
  const askSpike = useCallback((at: Asked) => {
    setSpikeAt({ from: at.from, to: at.to, letter: at.letter });
    setSpikeBack(null);
    setPoint(null);
    zoomStackRef.current = [];
    setZoomWindow(null);
    setBuilder(b => (b.viz === 'grid' ? { ...b, viz: 'line' } : b));
    setDebounced(d => (d.viz === 'grid' ? { ...d, viz: 'line' } : d));
  }, []);
  const closeSpike = () => { setSpikeAt(null); setSpikeBack(null); };
  const spikeBase = builder.queries.find(q => q.letter === spikeLetter);
  const onlyLead = (lead: SpikeLead, all: readonly SpikeLead[]) => {
    const nq = spikeBase && spikeDrill(spikeBase, lead, all, scopeFilters);
    if (!nq) return;
    setSpikeBack(prev => prev ?? builder);
    const next = { ...builder, queries: builder.queries.map(x => (x === spikeBase ? nq : x)) };
    setBuilder(next);
    setDebounced(next);
  };
  const undoLead = () => {
    if (!spikeBack) return;
    setBuilder(spikeBack);
    setDebounced(spikeBack);
    setSpikeBack(null);
  };
  const spikeTraces = (lead?: SpikeLead) => {
    if (!spikeBase || !spikeAt) return;
    const errors: FilterExpr[] = spikeMeasure(spikeBase) === 'errors' ? [{ k: 'status_code', op: '=', v: ['error'] }] : [];
    const name = lead ? dimValue(lead.key, lead.value, lang) : whole(spikeBase);
    openTarget(tracesTarget(spikeBase,
      { kind: 'chart', label: `${name}, ${edgeTime(spikeAt.from)} – ${edgeTime(spikeAt.to)}` },
      { at: spikeAt, filters: [...(lead ? [valueFilter(whyDrillKey(lead.key), lead.value)] : []), ...errors] }));
  };
  // Grafikte bir zaman dilimine basınca: o dilimdeki en yüksek seriler ve trace'leri.
  const [point, setPoint] = useState<{ letter: string; at: Span } | null>(null);
  const openPoint = useCallback((letter: string, from: number, to: number) => setPoint({ letter, at: { from, to } }), []);
  const pointRows = useMemo(() => {
    const p = point && panels.find(x => x.letter === point.letter);
    if (!p) return [];
    return p.series.filter(s => !s.others && !hiddenKeys.has(`${p.letter}:${s.label}`))
      .map(s => ({ s, v: s.points.find(x => x.time >= point.at.from && x.time < point.at.to)?.value ?? null }))
      .filter((x): x is { s: typeof x.s; v: number } => x.v != null)
      .sort((a, b) => b.v - a.v).slice(0, 3)
      .map(({ s, v }) => ({ name: seriesName(s), value: fmtSmart(v, p.unit), pairs: s.pivot?.pairs ?? [] }));
  }, [point, panels, hiddenKeys, seriesName]);
  const marks = useMemo((): PanelMarks | undefined => {
    if (!spikeLetter) return undefined;
    if (spikeAt) {
      const len = spikeAt.to - spikeAt.from;
      const band = (from: number, to: number, key: string, color: string) =>
        ({ fromSec: from / 1e9, toSec: to / 1e9, label: tn(`exploreP.spike.${key}`), color, subtle: true });
      return { [spikeLetter]: { regions: [
        band(spikeAt.from - len, spikeAt.from, 'before', 'var(--text3)'), band(spikeAt.from, spikeAt.to, 'chosen', 'var(--accent)'),
      ] } };
    }
    if (!spike) return undefined;
    return { [spike.letter]: {
      regions: [{ fromSec: spike.from / 1e9, toSec: spike.to / 1e9, label: tn('exploreP.spike.mark'), color: 'var(--accent)', id: 'spike', subtle: true }],
      onClick: () => askSpike(spike),
    } };
  }, [spikeLetter, spikeAt, spike, askSpike, tn]);
  const tracesOfTile = (row: GroupRow) => {
    const q = !row.others && !row.isFormula ? builder.queries.find(x => x.letter === row.letter) : undefined;
    if (!q || !row.pivot) return undefined;
    const t = tracesTarget(q, { kind: 'chart', label: seriesName(row) }, { pairs: row.pivot.pairs });
    return t.ok ? () => openTarget(t) : undefined;
  };
  // Hazır görünüm: sorgu satırının tamamı dolar, Boyutlar tablosu açılır.
  const applyReady = (v: ReadyView) => {
    const next = readyState(builder, v);
    closeSpike();
    setAb(null);
    setResultMode('metric');
    setBuilder(next);
    setDebounced(next);
  };
  const applyRepeats = () => {
    const p = REPEAT_PRESETS.find(x => x.key === 'sql')!;
    // Önceki sorgunun süzgeci (hata türü, kind …) taşınmaz: tekrar eden ifade onda yok, liste boş gelirdi.
    const svc = resultMode === 'metric' ? dimsTarget(builder)?.scope ?? '' : serviceOfFilters(filters);
    setFilters(svc ? [{ k: 'service.name', op: '=', v: [svc] }] : []);
    setDsl('');
    setMode('builder');
    setRepeatGroupBy(p.groupBy);
    setRepeatMin(p.minRepeats);
    setResultMode('repeats');
  };
  const readyMenu = {
    title: tn('exploreP.ready'), savedTitle: tn('exploreP.ready.saved'),
    items: [...READY_VIEWS.map(v => ({ key: v.key, onPick: () => applyReady(v) })), { key: 'repeats', onPick: applyRepeats }]
      .map(x => ({ ...x, label: tn(`exploreP.ready.${x.key}`), tip: tn(`exploreP.ready.${x.key}Tip`) })),
  };

  // Result-mode switch — entering traces/repeats from the builder carries
  // query A's narrowing along when the legacy console is still empty.
  const switchResultMode = (m: ResultMode) => {
    // Deliberately the LIVE dsl, not the debounced copy: this is an event
    // handler, and "is the console empty?" must answer for what the operator
    // has typed right now, not for what has been sent yet.
    if (m !== 'metric' && resultMode === 'metric' && filters.length === 0 && !dsl.trim()) {
      const a = builder.queries.find(produces);
      if (a) {
        const fs = effectiveFilters(a);
        if (fs.length) setFilters(fs);
        if (a.dsl.trim()) { setDsl(a.dsl); setMode('advanced'); }
      }
    }
    setResultMode(m);
  };

  const toggleHidden = (rowKey: string) => setHiddenKeys(prev => {
    const next = new Set(prev);
    if (next.has(rowKey)) next.delete(rowKey); else next.add(rowKey);
    return next;
  });

  // v0.9.757 — düz tık İZOLE: yalnız tıklanan görünür (CorePanel lejant
  // semantiği). Zaten izoleyse ikinci tık hepsini geri açar. Anahtar
  // evreni panels'ten (tüm seriler), gizli kümesi "diğerleri".
  const isolateHidden = (rowKey: string) => setHiddenKeys(prev => {
    const all: string[] = [];
    for (const p of panels) for (const s of p.series) all.push(`${p.letter}:${s.label}`);
    const others = all.filter(k => k !== rowKey);
    const isIsolated = prev.size === others.length && others.every(k => prev.has(k));
    return isIsolated ? new Set() : new Set(others);
  });

  // Küçük grafikten tek seriye: çizgi görünümü, yalnız o seri açık.
  const openSeries = (rowKey: string) => {
    setHiddenKeys(new Set(panels.flatMap(p => p.series.map(s => `${p.letter}:${s.label}`)).filter(k => k !== rowKey)));
    setBuilder(b => ({ ...b, viz: 'line' }));
    setDebounced(d => ({ ...d, viz: 'line' })); // 300 ms beklemeden: arada tek karo görünmesin
  };
  const chooseViz = (v: ExploreViz) => {
    if (v === 'grid') setHiddenKeys(new Set()); // tek seriden dönüş: hepsi yine görünür
    setBuilder(b => (v === 'dims' ? enterDims(b, scopeFilters) : { ...b, viz: v }));
  };

  // "Fetch this window" — promote the visual zoom into the page range so the
  // backend re-buckets at the finer step (plan chart-wrapper addition #1).
  const fetchZoomWindow = () => {
    if (!zoomWindow) return;
    setRange({
      preset: 'custom',
      fromMs: Math.floor(zoomWindow.from * 1000),
      toMs: Math.ceil(zoomWindow.to * 1000),
    });
    // Pencere sayfa aralığına terfi etti — lokal zoom yığını artık eski
    // aralığa işaret eder, temizle (çift-tık bayat pencereye dönmesin).
    zoomStackRef.current = [];
    setZoomWindow(null);
  };

  // ── Query-console zone styling (unchanged visual language) ───────────────
  // v0.10.928 — bölge ayraçları (ZONE üst çizgisi, VDIV) iç ayraç: --divider;
  // konsolun dış çerçevesi --border'da kalır.
  const ZONE: CSSProperties = {
    display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap',
    padding: '9px 12px', borderTop: '1px solid var(--divider)',
  };
  const ZONE_LABEL: CSSProperties = {
    width: 64, flexShrink: 0, fontSize: 10.5, fontWeight: 700,
    letterSpacing: '.5px', color: 'var(--text3)', textTransform: 'uppercase',
  };
  const VDIV: CSSProperties = {
    width: 1, alignSelf: 'stretch', background: 'var(--divider)', margin: '0 2px',
  };

  const dslBox = (
    <div className="adv-query">
        <textarea value={dsl}
          onChange={e => setDsl(e.target.value)}
          spellCheck={false}
          placeholder={`# Examples — one condition per line
duration > 500ms
service.name = "frontend"
http.status_code >= 500
status_code = error
peer.service = "payment-service"
db.system in [postgresql, redis]
exception.type exists
name ~ checkout`}
          rows={Math.max(4, dsl.split('\n').length + 1)} />
        {queryError && <div className="trp-error" style={{ marginTop: 6 }}>{queryError}</div>}
        <div style={{ marginTop: 4, fontSize: 11, color: 'var(--text3)' }}
          title={tn('exploreP.dsl.tip')}>
          {tn('exploreP.dsl.prefix')} <code>resource.</code> {tn('exploreP.dsl.or')} <code>span.</code> {tn('exploreP.dsl.scope')}{/* i18n-exempt: DSL tokens in <code> */}
          <code>duration</code> {tn('exploreP.dsl.accepts')} <code>500ms</code>, <code>1.5s</code>, <code>2m</code>
        </div>
      </div>
  );

  // Çizgi ailesi ve Boyutlar görünümü aynı zoom şeridini ve aynı sabitlemeyi kullanır.
  // "Bu aralığa git" sayfa aralığını değiştirir (tablo ve kartlar da o aralığı okur).
  const zoomStrip = zoomWindow && (
    <div className="xp-zoom">
      <span>{tn('exploreP.zoom.active')} <b>{edgeTime(zoomWindow.from * 1e9)} – {edgeTime(zoomWindow.to * 1e9)}</b></span>
      <Button variant="primary" size="sm" onClick={fetchZoomWindow} title={tn('exploreP.zoom.fetchTip')}>
        {tn('exploreP.zoom.fetch')}
      </Button>
      {!dimsOn && spikeQ && (
        <Button variant="secondary" size="sm" title={tn('exploreP.spike.askTip')}
          onClick={() => askSpike({ from: zoomWindow.from * 1e9, to: zoomWindow.to * 1e9, letter: spikeLetter })}>{tn('exploreP.spike.ask')}</Button>
      )}
      <Button variant="secondary" size="sm"
        onClick={() => { zoomStackRef.current = []; setZoomWindow(null); }}>{tn('exploreP.zoom.reset')}</Button>
    </div>
  );
  const pointQ = point && builder.queries.find(q => q.letter === point.letter);
  const pointStrip = point && pointQ && pointRows.length > 0 && (
    <div className="xp-zoom" data-testid="point-strip">
      <span><b>{edgeTime(point.at.from)} – {edgeTime(point.at.to)}</b> {tn('exploreP.point.traces')}</span>
      {pointRows.map(x => {
        const t = tracesTarget(pointQ, { kind: 'chart', label: `${x.name}, ${edgeTime(point.at.from)} – ${edgeTime(point.at.to)}` }, { pairs: x.pairs, at: point.at });
        return (
          <Button key={x.name} variant="secondary" size="sm" disabled={!t.ok} title={t.ok ? undefined : t.why}
            onClick={() => openTarget(t)}>{x.name} · {x.value}</Button>
        );
      })}
      <Button variant="ghost" size="sm" aria-label={tn('exploreP.why.close')} onClick={() => setPoint(null)}>✕</Button>
    </div>
  );
  const pinLetter = (letter: string) => {
    const q = builder.queries.find(x => x.letter === letter);
    // v0.9.786 — viz de gider. builder.viz (debounced değil): debounce yalnız
    // SORGU alanları için; mark bir menü seçimi, son niyet anında geçerlidir.
    const p = q && queryToPanel(q, { step: builder.step || undefined, viz: builder.viz });
    if (p) setPinPanel(p);
  };

  // v0.9.562 — GİRİŞ EKRANI KALDIRILDI (operatör: "Explore'da 'hangi
  // neden yavaş' gibi şeyler kullanışsız… ben Dynatrace data explorer
  // gibi düşünmüştüm", ardından "soru kartlarına gerek yok").
  //
  // Paramsız /explore artık doğrudan sorgu builder'ına iniyor. Kartlar
  // bir soru listesiydi; Data Explorer bir ARAÇTIR — operatör metriği
  // seçer, böler, toplar, çizer.
  //
  // Boş durumda HİÇBİR SORGU ATILMIYOR ve bu tesadüf değil: hasParams
  // false iken builderFrom 0 kalıyor (yukarıda), react-query devre dışı.
  // Yani builder görünür ama sessiz — Dynatrace'in boş metrik
  // seçicisiyle aynı davranış. Operatör builder'a dokununca param
  // yazılıyor (setHasParams) ve sorgu o zaman açılıyor. Kartları
  // kaldırmanın bedava olmasının sebebi bu kapının ZATEN doğru yerde
  // durması.

  return (
    <>
      <Topbar title={tn('nav.explore')} range={range} onRangeChange={setRange} envApplies />
      <PageShell>
        {/* v0.9.942 (B2) — GÖRÜNÜR KAPSAM. Enjekte edilen çipler bilerek
            çip satırında değil (silinebilir olsalardı picker'la yalana
            düşerdi), ama GÖRÜNMEZ de olamazlar: EndpointDetail'in aynı
            rozeti ("geldiğin liste bu kapsama daraltılmıştı") burada da
            bulunmalı, yoksa operatör neden az veri gördüğünü bilemez. */}
        {scopeChips(env, clusterScope).length > 0 && (
          <div style={{ fontSize: 12, color: 'var(--text3)', marginBottom: 8 }}>
            {tn('exploreP.scope.label')}{' '}
            {env && <span className="mono">env={env}</span>}
            {env && clusterScope && ' · '}
            {clusterScope && <span className="mono">cluster={clusterScope}</span>}
            {' '}{tn('exploreP.scope.note')}
          </div>
        )}
        <div style={{
          background: 'var(--bg2)', border: '1px solid var(--border)',
          borderRadius: 'var(--radius)', marginBottom: 12,
        }}>

          {/* Üst satır: ne arandığı + yardımcılar (soru, son sorgular, kayıtlılar, paylaş) */}
          <div className="xp-top">
            <SegmentedControl aria-label={tn('exploreP.resultMode')} value={resultMode} onChange={switchResultMode} options={[
              { value: 'traces', label: tn('exploreP.mode.traces') },
              { value: 'metric', label: tn('exploreP.mode.metric') },
              { value: 'repeats', label: tn('exploreP.mode.repeats'), title: tn('exploreP.mode.repeatsTip') },
            ]} />
            <span style={{ flex: 1 }} />
            {resultMode === 'metric' && (
              <Button variant="secondary" size="sm" aria-expanded={askOpen} onClick={() => setAskOpen(o => !o)}>
                {tn('exploreP.zone.ask')}
              </Button>
            )}
            {/* v0.9.849 — halka artık GÖRÜNÜR. Kayıtlı görünümlerin yanı,
                çünkü ikisi de "daha önce kurduğum sorguya dön" ailesinden;
                fark kalıcılık (saved_views, paylaşılabilir) ile bu
                tarayıcıya özgü son 4 kayıt arasında. */}
            <RecentQueries history={history} onApply={applyHistory} />
            <SavedViewsBar page="explore" variant="compact" size="sm" label={tn('exploreP.views')} ready={readyMenu} />
            <ShareButton size="sm" label={tn('logs.dv.share')} copiedLabel={tn('exploreP.share.copied')} title={tn('exploreP.share.tip')} />
          </div>

          {/* ASK — NL query box stays in the builder (D5). Applies its
              filter set to query A + the page range. */}
          {resultMode === 'metric' && askOpen && (
            <div className="xp-ask">
              <NLQueryBox
                onApply={(nlFilters, preset) => {
                  setBuilder(b => ({
                    ...b,
                    queries: b.queries.map((q, i) =>
                      i === 0 ? { ...q, filters: nlFilters as FilterExpr[] } : q),
                  }));
                  setRange({ preset });
                }} />
            </div>
          )}

          {/* QUERY rows — the A–D builder (metric mode) */}
          {resultMode === 'metric' && (
            <>
              {builder.queries.map((q, i) => (
                <QueryRow key={q.letter} q={q}
                  canRemove={builder.queries.length > 1}
                  canDuplicate={builder.queries.length < MAX_QUERIES}
                  onChange={nq => setQuery(i, nq)}
                  onDuplicate={() => duplicateQuery(i)}
                  onRemove={() => removeQuery(i)}
                  splitSlot={builder.viz === 'dims' && q === editTarget
                    ? <DimensionBar value={q.splitBy} filters={[...scopeFilters, ...effectiveFilters(q), ...(sides ? sidePins(sides) : [])]}
                      onChange={by => setQuery(i, { ...q, splitBy: by })} />
                    : undefined} />
              ))}
              <div className="xp-foot">
                <Button variant="ghost" size="sm" onClick={addQuery}
                  disabled={builder.queries.length >= MAX_QUERIES}
                  title={builder.queries.length >= MAX_QUERIES ? tn('exploreP.addQuery.max') : tn('exploreP.addQuery.tip')}>
                  {tn('exploreP.addQuery')}
                </Button>
                {/* Formül satırı istenince açılır; dolu formül hep görünür. */}
                {formulaOpen || builder.formula !== '' ? (
                  <FormulaRow value={builder.formula}
                    onChange={f => setBuilder(b => ({ ...b, formula: f }))}
                    onClose={() => { setFormulaOpen(false); setBuilder(b => ({ ...b, formula: '' })); }}
                    letters={builder.queries.filter(produces).map(q => q.letter)} />
                ) : (
                  <Button variant="ghost" size="sm" onClick={() => setFormulaOpen(true)}>{tn('exploreP.addFormula')}</Button>
                )}
              </div>
            </>
          )}

          {/* TRACE sekmesi: servis · operasyon · süre · durum tek satırda. */}
          {resultMode === 'traces' && mode === 'builder' && (
            <TraceQuery filters={filters} onChange={setFilters} suggestedValues={suggestedValues}
              end={<>
                <Button variant="ghost" size="sm" title={tn('exploreP.dsl.tip')} onClick={() => setMode('advanced')}>{tn('exploreP.trace.asText')}</Button>
                <TraceAlertButton size="sm" search={{ filters, env, cluster: clusterScope }} />
              </>} />
          )}
          {resultMode === 'traces' && mode === 'advanced' && (
            <div className="xp-ask">
              <div className="xp-push">{dslBox}</div>
              <Button variant="secondary" size="sm" onClick={() => setMode('builder')}>{tn('exploreP.trace.asFields')}</Button>
              <TraceAlertButton size="sm" search={{ advanced: dsl, env, cluster: clusterScope }} />
            </div>
          )}

          {/* FILTER zone — repeats console (pre-v2 shape) */}
          {resultMode === 'repeats' && (
            <div style={{ ...ZONE, alignItems: 'flex-start' }}>
              <span style={{ ...ZONE_LABEL, marginTop: 5 }}>{tn('exploreP.zone.filter')}</span>
              <div style={{ marginTop: 1 }}>
                <SegmentedControl aria-label={tn('exploreP.filterMode')} value={mode} onChange={setMode}
                  options={[{ value: 'builder', label: tn('exploreP.filterMode.builder') }, { value: 'advanced', label: tn('exploreP.filterMode.advanced') }]} />
              </div>
              <div style={{ flex: 1, minWidth: 240 }}>
                {mode === 'builder' && (
                  /* Filtre çubuğu FAZ 4 — FilterBar ailesinin çipleri (alan / değer
                     seçicisi, düzenle / tersine çevir / devre dışı, Geri al, son
                     kullanılanlar). Sorgu bugünkü gibi ANINDA. */
                  <ExploreFilterChips value={filters} onChange={setFilters}
                    recentKey="explore-recent-filters" suggestedValues={suggestedValues} />
                )}
                {mode === 'advanced' && dslBox}
              </div>
            </div>
          )}

          {/* REPEATS zone — presets + shape key + Min repeats. */}
          {resultMode === 'repeats' && (
            <div style={ZONE}>
              <span style={ZONE_LABEL}>{tn('exploreP.zone.repeats')}</span>
              {REPEAT_PRESETS.map(p => {
                const active = p.minRepeats === repeatMin
                  && p.groupBy.length === repeatGroupBy.length
                  && p.groupBy.every((k, i) => repeatGroupBy[i] === k);
                return (
                  <Button key={p.key}
                    title={p.hint}
                    onClick={() => {
                      setRepeatGroupBy(p.groupBy);
                      setRepeatMin(p.minRepeats);
                      if (p.filters && p.filters.length > 0) {
                        const extra = p.filters.filter(pf =>
                          !filters.some(x => x.k === pf.k && x.op === pf.op &&
                                              (x.v?.[0] ?? '') === (pf.v?.[0] ?? '')));
                        if (extra.length > 0) setFilters([...filters, ...extra]);
                      }
                    }}
                    // v0.10.1342 (K3 dilim B) — preset bir KOMUT (birkaç durumu
                    // birden yazar, filtre ekleyebilir); eşleşme yalnız durumu
                    // söyler → ikincil + `active` (tint + aria-pressed).
                    variant="secondary" active={active} size="sm">
                    {p.label}
                  </Button>
                );
              })}
              <span style={VDIV} />
              <span style={{ color: 'var(--text2)', fontSize: 12 }}>{tn('exploreP.shape')}</span>
              <SplitByPicker value={repeatGroupBy} service={serviceOfFilters(filters)} onChange={setRepeatGroupBy} />
              <span style={{ color: 'var(--text2)', fontSize: 12 }}>{tn('exploreP.minRepeats')}</span>
              <select value={repeatMin} onChange={e => setRepeatMin(Number(e.target.value))}>
                {[2, 3, 5, 10, 20, 50, 100].map(n => <option key={n} value={n}>≥ {n}</option>)}
              </select>
            </div>
          )}
        </div>

          <div style={{ display: 'flex', gap: 14, alignItems: 'flex-start' }}>
            <div style={{ flex: 1, minWidth: 0 }}>

        {/* Görünüm seçimi sonucun üstünde; seyrek ayarlar "Ayarlar" satırında. */}
        {resultMode === 'metric' && (
          <>
            <div className="xp-view">
              <VizRail value={builder.viz} onChange={chooseViz}
                disabled={vizDisabledFor(builder.queries.map(queryUnit), lang)} />
              <Button variant="secondary" aria-expanded={settingsOpen} onClick={() => setSettingsOpen(o => !o)}>
                {tn('exploreP.settings')}{changed > 0 && ` (${changed})`} ▾
              </Button>
            </div>
            {settingsOpen && <ChartSettings value={builder} onChange={p => setBuilder(b => ({ ...b, ...p }))} />}
          </>
        )}

        {resultMode === 'metric' && debounced.viz !== 'heatmap' && overlayUnread && <QueryErrorInline {...overlayUnread} />}

        {/* ── Metric mode · panel stack ─────────────────────────────────────── */}
        {resultMode === 'metric' && debounced.viz !== 'heatmap' && !dimsOn && (
          <>
            {/* v0.9.804 — HER başarısız harf listelenir. Tek satır yalnız
                ilkini basıyordu; iki sorgu birlikte patladığında ikincinin
                sebebi hiçbir yerde görünmüyordu. */}
            {builderErrors.length > 0 && (
              <div className="trp-error" style={{ marginBottom: 10 }}>
                {builderErrors.map(([letter, message]) => (
                  <div key={letter} title={readErrorRaw(message)}>{tn('exploreP.queryFailed').replace('{letter}', letter).replace('{msg}', () => queryErrorMessage(message, lang))}</div>
                ))}
              </div>
            )}
            {!anyProduces && (
              <Empty icon="◎" title={tn('exploreP.noActive')}>
                {tn('exploreP.noActiveBody')}
              </Empty>
            )}
            {anyProduces && (
              <>
                {zoomStrip}
                {spikeAt && spikeQ && spikeMeasure(spikeQ) ? (
                  <SpikeBand q={spikeQ} at={spikeAt} onOnly={onlyLead} onTraces={spikeTraces} onClose={closeSpike}
                    onBack={spikeBack ? undoLead : undefined}
                    onRange={() => {
                      setRange({ preset: 'custom', fromMs: Math.floor(spikeAt.from / 1e6), toMs: Math.ceil(spikeAt.to / 1e6) });
                      closeSpike();
                    }} />
                ) : spike && !zoomWindow && (
                  <div className="xp-zoom">
                    <Button variant="secondary" size="sm" title={tn('exploreP.spike.askTip')} onClick={() => askSpike(spike)} data-testid="spike-mark">
                      ▲ {tf('exploreP.spike.found', lang, { name: spikeName, at: edgeTime(spike.from) })}
                    </Button>
                  </div>
                )}
                {pointStrip}
                {panels.length === 0 && anyLoading && <Spinner />}
                {(debounced.viz === 'line' || debounced.viz === 'area' || debounced.viz === 'bars' || debounced.viz === 'stacked') && (
                  <PanelStack panels={panels}
                    viz={debounced.viz}
                    logScale={debounced.viz !== 'stacked' && !!debounced.logY}
                    hiddenKeys={hiddenKeys}
                    focusKey={focusKey}
                    zoomWindow={zoomWindow}
                    xRange={xRangeSec}
                    onZoom={handlePanelZoom}
                    onZoomReset={handlePanelZoomReset}
                    onExemplarClick={(id) => setCorrelateAnchor({ kind: 'trace', traceId: id })}
                    pinnableLetters={pinnableLetters}
                    onAsk={askOn && builderActive ? askLetter : undefined}
                    marks={marks} onBucket={openPoint}
                    onPin={pinLetter} />
                )}
                {/* v0.9.809 — satır tavanı şeridi GRAFİKSİZ görünümlerde de.
                    Çizgi ailesinde her QueryPanel kendi başlığında zaten
                    söylüyor; table/stat/toplist/pie'da panel yok, uyarı da
                    yoktu. Şerit yalnız o dallarda çizilir — çizgi ailesinde
                    iki kez söylemek gürültü olurdu. */}
                {debounced.viz !== 'line' && debounced.viz !== 'area'
                  && debounced.viz !== 'bars' && debounced.viz !== 'stacked' && (
                  <RowsCappedNote panels={panels} />
                )}
                {debounced.viz === 'grid' && (
                  <SeriesGridView panels={panels} queries={debounced.queries} hiddenKeys={hiddenKeys} onOpen={openSeries} tracesOf={tracesOfTile} />
                )}
                {(debounced.viz === 'stat' || debounced.viz === 'toplist' || debounced.viz === 'pie') && (
                  <SummaryViz panels={panels} mode={debounced.viz} />
                )}
                {/* 'table' viz: no primary panel — the GroupTable below IS the view. */}
                <PanelNotes panels={panels} />
                <GroupTable panels={panels}
                  hiddenKeys={hiddenKeys}
                  onToggleHidden={toggleHidden}
                  onIsolate={isolateHidden}
                  onFocus={setFocusKey}
                  onPivot={pivotFromRow}
                  sourceTarget={sourceTargetFor}
                  onOpenSource={openSourceFromRow}
                  state={groupState} />
              </>
            )}
          </>
        )}

        {/* ── Metric mode · boyut sütunlu tablo (explore-ab S5) ─────────────── */}
        {resultMode === 'metric' && dimsOn && !dimsQ && (
          <Empty icon="◎" title={tn('exploreP.noActive')}>{tn('exploreP.dims.spanOnly')}</Empty>
        )}
        {resultMode === 'metric' && dimsOn && dimsQ && dimsBase && (
          <Suspense fallback={<Spinner />}>
            <DimsView q={dimsQ} from={builderFrom} to={exploreRange.to}
              onlyLetter={debounced.queries.filter(produces).length > 1}
              onBack={dimsBack} onDrill={drill} onExclude={excludeValue}
              sourceFor={fs => tracesTarget(dimsBase,
                { kind: 'table', label: fs.map(f => f.v.join(', ') || f.k).join(' · ') || whole(dimsBase) }, { filters: fs })}
              ab={ab} onAb={setAb} onPick={pickAb}
              onAbClose={() => { if (editTarget && ab) { if (abReady(ab)) goAb(closeAb(editTarget, ab), null); else setAb(null); } }}
              onUnknownCluster={() => { if (editTarget) goAb(unknownCluster(editTarget), null); }}
              onSplit={k => { if (editTarget) goAb({ ...editTarget, splitBy: [k] }, ab); }}
              chart={(<>
                {zoomStrip}
                {sides && !abChart && <div className="explore-band" role="note">{tn('exploreP.ab.chartGrouped')}</div>}
                <PanelStack panels={dimsPanels} legend={abChart || dimsStacked} viz={dimsStacked ? 'stacked' : 'line'} logScale={false}
                  hiddenKeys={NO_HIDDEN} focusKey={null}
                  zoomWindow={zoomWindow} xRange={xRangeSec}
                  onZoom={handlePanelZoom} onZoomReset={handlePanelZoomReset}
                  onExemplarClick={(id) => setCorrelateAnchor({ kind: 'trace', traceId: id })}
                  pinnableLetters={abChart ? undefined : pinnableLetters} onPin={abChart ? undefined : pinLetter}
                  onAsk={askOn && builderActive && !abChart ? askLetter : undefined} />
              </>)} />
          </Suspense>
        )}

        {/* v0.9.939 (C2) — YENİLEME İZİ. Sonuç artık her düzenlemede
            boşalmıyor (keep-previous), dolayısıyla operatöre "bu hâlâ ESKİ
            pencerenin cevabı" demenin bir yolu gerekiyor: sessiz bir
            keep-previous, bayat veriyi taze gibi gösterirdi. */}
        {busy && (
          (resultMode === 'metric' && debounced.viz === 'heatmap' && heatmap !== undefined)
          || (resultMode === 'repeats' && repeats !== undefined)
        ) && (
          <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 6 }}>
            {tn('exploreP.refreshing')}
          </div>
        )}

        {/* ── Metric mode · heatmap viz (query A drives it) ────────────────── */}
        {resultMode === 'metric' && debounced.viz === 'heatmap' && (
          <>
            {heatmap === undefined && <Spinner />}
            {heatmap === null && heatmapErr != null && <QueryError error={heatmapErr} data />}
            {heatmap === null && heatmapErr == null && (
              <Empty icon="◎" title={tn('exploreP.noData')}>
                {heatmapNote ?? tn('exploreP.noDataHint')}
              </Empty>
            )}
            {heatmap && heatmap.maxCount === 0 && (
              // v0.9.1202 — metrik-histogram yolunda sunucunun "neden boş"
              // notu varsa varsayılan cümlenin yerine geçer (VM: "_bucket
              // serisi bulunamadı — histogram olmayabilir").
              <Empty icon="◎" title={heatmapNote ? tn('exploreP.noSamples') : tn('exploreP.noSpans')}>
                {heatmapNote ?? undefined}
              </Empty>
            )}
            {heatmap && heatmap.maxCount > 0 && (() => {
              // Jest kapısı: hücre tıkı (örnek trace) ve kutu seçimi
              // (BubbleUp) SPAN yüzeyinin kavramları. Metrik histogramında
              // hücre bir örnekleme kovasıdır — "2-4 ms'lik trace'ler"
              // modali yanlış modal olurdu (pano panelinin v0.9.947 kapısı
              // ile aynı gerekçe).
              const aQ = debounced.queries.find(produces);
              const isMetricHeat = aQ?.source === 'metric';
              const noun = heatmap.countNoun ?? 'spans';
              return (
              <div style={{
                background: 'var(--bg1)', border: '1px solid var(--border)',
                borderRadius: 8, padding: 14,
              }}>
                <div style={{ fontSize: 11, color: 'var(--text2)', marginBottom: 8 }}>
                  {tn(isMetricHeat ? 'exploreP.heat.histDensity' : 'exploreP.heat.latDensity')}{tn('exploreP.heat.timeBuckets').replace('{n}', String(heatmap.times.length))}
                  {' '}{heatmap.durationBins.length} {tn(isMetricHeat ? 'exploreP.heat.bucketBins' : 'exploreP.heat.latBins')}
                  {tn('exploreP.heat.peak')} {fmtInt(heatmap.maxCount)} {noun}
                </div>
                <LatencyHeatmap data={heatmap}
                  onCellClick={isMetricHeat ? undefined : (cell) => setCellExemplar({
                    timeNs: cell.timeNs,
                    lowDurMs: cell.lowDurMs,
                    highDurMs: cell.highDurMs,
                    count: cell.count,
                    exemplarTraceId: cell.exemplarTraceId,
                  })}
                  onBoxSelect={isMetricHeat ? undefined : setBoxSel} />
                {!isMetricHeat && (
                <div style={{
                  display: 'flex', alignItems: 'center', gap: 10,
                  fontSize: 10, color: 'var(--text3)', marginTop: 6,
                }}>
                  <span>{tn('exploreP.heat.hint')}</span>
                  {/* v0.9.1113 — Honeycomb çekirdek döngüsünün tek-tık kapısı. */}
                  <Button variant="ghost" size="sm" onClick={() => setErrDiff(v => !v)}
                    title={tn('exploreP.errDiff.tip')}>
                    {tn('exploreP.errDiff.btn')}
                  </Button>
                </div>
                )}
                {!isMetricHeat && errDiff && (() => {
                  const a = debounced.queries.find(produces);
                  const baseline = a ? effectiveFilters(a) : [];
                  const baselineDsl = a && a.dsl.trim() ? a.dsl : undefined;
                  return (
                    <div style={{ marginTop: 12 }}>
                      <div style={{
                        display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                        fontSize: 11, color: 'var(--text2)',
                      }}>
                        <span>{tn('exploreP.errDiff.head')}</span>
                        <Button variant="ghost" size="sm" onClick={() => setErrDiff(false)}
                          title={tn('exploreP.errDiff.close')}>✕</Button>
                      </div>
                      <BubbleUpPanel clusterRule
                        baseline={baseline}
                        baselineDsl={baselineDsl}
                        selection={[{ k: 'status', op: '=', v: ['error'] }]}
                        from={exploreRange.from}
                        to={exploreRange.to}
                        onApplyFilter={(f) => {
                          if (a) {
                            setBuilder(b => ({
                              ...b,
                              queries: b.queries.map(q =>
                                q.letter === a.letter ? { ...q, filters: [...q.filters, f] } : q),
                            }));
                          }
                          setErrDiff(false);
                        }} />
                    </div>
                  );
                })()}
                {boxSel && (() => {
                  const a = debounced.queries.find(produces);
                  const baseline = a ? effectiveFilters(a) : [];
                  const baselineDsl = a && a.dsl.trim() ? a.dsl : undefined;
                  // Latency band → duration_ms filter pair (well-known field →
                  // (duration / 1e6) in chstore/filterexpr.go). Time bounds ride
                  // the BubbleUp from/to. Selection narrows the same-window
                  // baseline to the dragged latency band.
                  const selection: FilterExpr[] = [
                    { k: 'duration_ms', op: '>=', v: [String(Math.max(0, boxSel.lowDurMs))] },
                    { k: 'duration_ms', op: '<=', v: [String(boxSel.highDurMs)] },
                  ];
                  const tFmt = (ns: number) => fmtClock(ns / 1e6);
                  return (
                    <div style={{ marginTop: 12 }}>
                      <div style={{
                        display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                        fontSize: 11, color: 'var(--text2)',
                      }}>
                        <span>
                          {tn('exploreP.sel.head').replace('{n}', fmtNum(boxSel.count))} {tFmt(boxSel.timeFromNs)}–{tFmt(boxSel.timeToNs)}
                          {' '}· {fmtMs(boxSel.lowDurMs)}–{fmtMs(boxSel.highDurMs)}
                        </span>
                        <Button variant="ghost" size="sm" onClick={() => setBoxSel(null)}
                          title={tn('exploreP.sel.close')}>✕</Button>
                      </div>
                      <BubbleUpPanel clusterRule
                        baseline={baseline}
                        baselineDsl={baselineDsl}
                        selection={selection}
                        from={boxSel.timeFromNs}
                        to={boxSel.timeToNs}
                        onApplyFilter={(f) => {
                          if (a) {
                            setBuilder(b => ({
                              ...b,
                              queries: b.queries.map(q =>
                                q.letter === a.letter ? { ...q, filters: [...q.filters, f] } : q),
                            }));
                          }
                          setBoxSel(null);
                        }} />
                    </div>
                  );
                })()}
              </div>
              );
            })()}
          </>
        )}

        {/* ── Traces mode ──────────────────────────────────────────────────── */}
        {resultMode === 'traces' && cameFrom && (
          <div className="xp-zoom" data-testid="came-from">
            <Button variant="secondary" size="sm" onClick={() => navigate(-1)}>{tn(`exploreP.from.${cameFrom.kind}Back`)}</Button>
            <span>{tn(`exploreP.from.${cameFrom.kind}`)} <b>{cameFrom.label}</b></span>
          </div>
        )}
        {resultMode === 'traces' && (
          <TracesResult
            limit={traceLimit} onLimit={setTraceLimit}
            note={busy && traces !== undefined ? <span className="cell-faint">{tn('exploreP.refreshing')}</span> : undefined}
            traces={traces}
            traceTotal={traceTotal}
            traceHasMore={traceHasMore}
            onShowTotal={() => setShowTotal(true)}
            extraCols={extraCols}
            setExtraCols={setExtraCols}
            // Çift-render koruması: DSL hatası zaten textarea'nın altında
            // harfi harfine gösteriliyor; aynı metni sonuç alanında ikinci
            // kez basmayalım — QueryError genel cümlesiyle kalsın.
            errorText={queryError ? null : readErr}
            onRetry={() => setRetryNonce(n => n + 1)} />
        )}

        {/* ── Repeats mode ─────────────────────────────────────────────────── */}
        {resultMode === 'repeats' && (
          <RepeatsResult
            repeats={repeats}
            repeatMin={repeatMin}
            groupBy={repeatGroupBy}
            // Çift-render koruması: DSL hatası zaten textarea'nın altında
            // harfi harfine gösteriliyor; aynı metni sonuç alanında ikinci
            // kez basmayalım — QueryError genel cümlesiyle kalsın.
            errorText={queryError ? null : readErr}
            onRetry={() => setRetryNonce(n => n + 1)} />
        )}
            </div>
          </div>

        {/* Heatmap cell-click exemplars modal (query A's filter context). */}
        {cellExemplar && (() => {
          const bucketWidthNs = (heatmap && heatmap.times.length >= 2)
            ? heatmap.times[1] - heatmap.times[0]
            : 60 * 1e9;
          const a = debounced.queries.find(produces);
          return (
            <HeatmapCellExemplars clusterRule
              cell={cellExemplar}
              exemplarTraceId={cellExemplar.exemplarTraceId}
              bucketWidthNs={bucketWidthNs}
              filters={a ? effectiveFilters(a) : []}
              dsl={a && a.dsl.trim() ? a.dsl : undefined}
              onClose={() => setCellExemplar(null)} />
          );
        })()}

        {/* Correlated Signals pivot drawer (task #6) — anchored on the exemplar
            ◆ the operator clicked. Keeps them in Explore instead of navigating
            to /trace. */}
        <CorrelationContextDrawer
          anchor={correlateAnchor}
          onClose={() => setCorrelateAnchor(null)} />
        {pinPanel && (
          <PinToDashboardModal panels={[pinPanel]}
            onClose={() => setPinPanel(null)} />
        )}
      </PageShell>
    </>
  );
}

// hasMeaningfulParams — true when the URL carries a real query (any param
// other than `range`). Unchanged from Phase-1 — tanım v0.9.805'te
// exploreRouteKey.ts'e taşındı (remount kararıyla AYNI kural olmak
// zorunda; iki kopya sessizce ayrışırdı).

// legacyHistoryDesc — recent-queries label for the traces/repeats console.
function legacyHistoryDesc(s: {
  resultMode: ResultMode; mode: 'builder' | 'advanced'; dsl: string;
  filters: FilterExpr[]; repeatMin: number; repeatGroupBy: string[];
}): string {
  const where = s.mode === 'advanced'
    ? (s.dsl.trim() ? s.dsl.trim().replace(/\s+/g, ' ').slice(0, 60) : 'all spans')
    : (s.filters.length
        ? s.filters.map(f => `${f.k}${f.op}${(f.v ?? []).join('|')}`).join(' · ').slice(0, 60)
        : 'all spans');
  if (s.resultMode === 'repeats') {
    const shape = s.repeatGroupBy.length ? s.repeatGroupBy.join(' + ') : 'db.statement';
    return `Repeats ≥${s.repeatMin} · ${shape} · ${where}`;
  }
  return `Traces · ${where}`;
}

export default function ExplorePage() {
  // v0.9.805 — anahtar artık yalnız giriş↔workspace SINIRINI değil, SORGUYU
  // da taşıyor. Eskiden çalışan bir Explore'da saved view / derin link
  // uygulamak URL'i değiştiriyor ama anahtar sabit kaldığı için remount
  // olmuyordu: ExploreInner URL'i mount başına bir kez okur, dolayısıyla
  // ekran eski sorguda kalıyor ve ilk düzenlemede state→URL yazımı saved
  // view'i tamamen eziyordu (one-way-read sınıfının 4. vakası).
  //
  // Kendi yazımımız remount ETMEZ: ExploreInner navigate'ten önce URL'ini
  // bildiriyor, nextExploreKey o imzayı görünce anahtarı sabit tutuyor.
  // Karar saf ve tablo-testli (exploreRouteKey.ts).
  const { search } = useLocation();
  const selfWriteSigRef = useRef<string | null>(null);
  const keyRef = useRef<ExploreKeyState | null>(null);
  const onSelfWrite = useCallback((next: string) => {
    selfWriteSigRef.current = exploreQuerySig(next);
  }, []);
  // Render sırasında türetiliyor: aynı search ile ikinci kez çağrılmak
  // sonucu değiştirmez (prev.sig === sig → prev döner), o yüzden StrictMode
  // çift render'ı güvenli.
  keyRef.current = nextExploreKey(keyRef.current, search, selfWriteSigRef.current);
  const legacy = exploreLegacySourceHref(search);
  if (legacy) return <Navigate replace to={legacy} />;
  return (
    <Suspense fallback={<Spinner />}>
      <ExploreInner key={keyRef.current.key} onSelfWrite={onSelfWrite} />
    </Suspense>
  );
}
