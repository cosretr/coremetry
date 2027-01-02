// Traces.tsx — the trace explorer (Phase 1 Task B, Tempo/Datadog-grade).
//
// Rebuilt on the Phase-0 perf primitives + the OTel correlation layer:
//   • Header viz: Volume (stacked ok+error bars + response-time line, p99 default (v0.10.1524) + TOTAL/ERRORS/
//     ERROR RATE/P99 MAX stats) ↔ Latency (duration-vs-time scatter, log y,
//     hover/click/drag-brush). Both derive from the live, filtered rows.
//   • RED-from-traces panel (rate/errors/p99) over the same filtered set.
//   • The trace table renders through VirtualTable (windowed) with a Duration
//     BAR, service-coloured badges, error tints, every cell a real <Link> to
//     the trace (v0.10.216 — middle-click opens a tab, no preview frame),
//     j/k/Enter/"/" keyboard nav.
//   • Quick-filter chips (Errors / Slow>1s / per-top-service), the advanced
//     FilterBuilder ("+ Add filter" → attribute/op/value, with a grouped
//     AND/OR mode), "+ Column" via ColumnManager, full filter row.
//   • Aggregated + Shapes tabs preserved.
//
// Range is the SINGLE-source-of-truth via useUrlRange; timeRangeToNs(range)
// only ever runs inside a useMemo([range]) (the v0.5.184 trap).

import { dslService } from '@/lib/entrySpans';
import { useReturnSnapshot } from '@/lib/returnMemory';
import { ErrRate } from '@/components/coremetry/ErrRate';
import { useCallback, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, Suspense, Fragment, lazy } from 'react';
import { ownedParamSig, nextUrlRemountKey, type UrlKeyState } from '@/lib/urlRemountKey';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { rowActivation } from '@/lib/a11y';
import { attrKeyWindowParams } from '@/lib/attrKeyWindow';
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Spinner } from '@/components/Spinner';
import { FilterGroupBuilder } from '@/components/FilterGroupBuilder';
// Filtre çubuğu FAZ 3 — süzgeç satırı coremetry/FilterBar ailesiyle; taslak / uygulanmış (karar 5 "B").
import { TracesFilterRow } from './traces/TracesFilterRow';
import {
  FILTER_SUGGESTED_VALUES, appliedFilters, fromApplied, netEqual, patchBasic, pendingMarks, withEnabledFilters,
  EMPTY_BASIC, type TracesBasic, type TracesFilterState,
} from './traces/filterDraft';
import { applyRowAction, cellFilter } from './traces/rowFilterActions';
import { CellFilterMenu, opShort } from '@/components/coremetry/FilterBar';
import { toast } from '@/lib/toast';
import { copyToClipboard } from '@/lib/clipboard';
import { duration as durationText } from '@/lib/format/duration';
// v0.10.1951 — shadcn Traces dilimi 1 (karar g = B: tablo motoru değişmez): ui Button → shadcn Button.
// Eşleme: primary→default, secondary→outline, ghost→ghost; ui sm/xs (24 px) → shadcn xs (24 px) — yoğunluk birebir.
import { Button } from '@/components/shadcn/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/coremetry/overlay'; // Traces shadcn S4 — ikon düğmesi ipucu
import { SegmentedControl } from '@/components/coremetry/SegmentedControl'; // v0.10.1993 — Traces dilimi 2 (shadcn; API aynı)
import { Chip } from '@/components/ui/Chip';
import { Pager } from '@/components/Pager';
import { ColumnManager } from '@/components/ColumnManager';
import { stepForPoints, traceStripMaxDataPoints, traceStripLinePoints } from '@/lib/chartStep';
import { VirtualTable, ROW_H } from '@/components/ui/DataTable';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState } from '@/components/ui/DataTable';
import type { DataTable, DataTableStateProps, VirtualTableProps } from '@/components/ui/DataTable';
import { stickyLeftOffsets, formatSortParam, type DataTableColumn } from '@/lib/dataTable';
import { type AggSort, toAggSort, decodeLegacyAggSort } from './traces/aggSort';
import { parseRootOnlyParam, rootOnlyUrlValue, shouldDropRootOnly } from './traces/rootOnlyFallback';
import { tracesEmptyReason } from './traces/emptyReason';
import { api, isCanceled } from '@/lib/api';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { tsCompact, tsDateTime, tsLong, timeRangeToNs } from '@/lib/utils';
import { alignTraceWindow } from '@/lib/traceWindow';
import { suggestAttrKey, type AttrKeySuggestion } from '@/lib/attrKeySuggest';
import { TraceCountLine } from './traces/TraceCountLine';
import { t as tl, tf, currentLang, useLang, type Lang, useT } from '@/lib/i18n'; // v0.10.2314 — sayfa metni arayüz dilinde (trc.*; TR aynı)
import { effectiveTraceSearch } from '@/lib/traceSearchTerm';
import { lastReachablePage, reverseEndSort } from '@/lib/traceReach';
import type { TraceCountResponse } from '@/lib/types';
import { encodeRange, encodeFilters, decodeFilters, encodeFilterGroup, decodeFilterGroup, buildQuery, rebuildPreserving } from '@/lib/urlState';
import { parseHavingParam, encodeHavingParam, HAVING_METRICS, HAVING_OPS, type HavingRow, type HavingMetric, type HavingOp } from '@/lib/havingParam';
import { upsertAttrFilter } from '@/lib/aggDrill';
import { useAttributeKeys } from '@/lib/useAttributeKeys';
import { Combobox } from '@/components/Combobox';
import { mergeTraceExtras, missingExtraKeys } from '@/lib/traceExtrasMerge';
// v0.9.841 — kolon SIRASI ve varsayılan attr seti tek yerde, saf ve
// testli (traceColumns.ts). İkisi de karar; mekanik değil.
import { DEFAULT_TRACE_COLUMNS, FIXED_COLS, MAX_TRACE_EXTRA_COLS, decodeTraceCols, encodeTraceCols, isDefaultTraceOrder, resolveTraceOrder, splitTraceOrder, traceColumnOrder } from '@/lib/traceColumns';
import { TracesColumnPicker } from './traces/TracesColumnPicker'; // v0.10.1516 — sütun sırası
import { opChipFor, opCellText, opCellTitle } from './traces/opPick'; // v0.10.752
import { TracesPartialNote } from './traces/TracesPartialNote'; // v0.10.2466 — kısmi sonuç + "Daha uzun bekle"
import { TracesBusyChip } from './traces/TracesBusyChip'; // sorgu sürerken görünür gösterge
import { ColumnFilter, type ColumnFilterScope } from './traces/ColumnFilter'; // v0.10.1511 — header column filters
import { applyColFilter, colFilterKind, colFilterStatus, type ColFilterAction, type ColFilterState } from './traces/colFilter';
import { aggRowsOf, aggErrorHeadline } from './traces/aggResult'; // v0.10.1505 — boş cevap ≠ hata
import { httpStatusCell, httpStatusGroupLabel } from '@/lib/httpStatusDisplay'; // v0.10.1519
import { traceIdIdentityText } from './traces/emptyReason'; // v0.10.753
import { legacyTraceIdRedirect, traceIdJump } from './traces/traceIdJump'; // v0.10.1423
import { opDisplayName } from '@/lib/opDisplayName'; // v0.10.756
import { useContextParams, type ContextPatch } from '@/hooks/useContextParams';
import { useTablePrefs } from '@/lib/queries/prefs';
import { parseColsParam } from '@/lib/columnModel';
import type { ContextDim } from '@/lib/contextParams';
import { useAuth } from '@/components/AuthProvider';
import { TraceAlertButton } from '@/components/coremetry/alerts/TraceAlertButton';
import { tracesExplainUrl } from '@/lib/tracesExplainUrl';
import type { TracesParams } from '@/lib/api';
import type { TracesResponse, TraceRow, TimeRange, SortColumn, SortOrder, AggregateRow, FilterExpr, FilterGroup, SpanMetricSeries } from '@/lib/types';
import { traceHref } from '@/lib/traceHref';

import { useThinnedNote } from '@/components/traces/thinnedNote';
import { VolumeChart } from '@/components/traces/VolumeChart';
import { STRIP_STATS, STRIP_STAT_DEFAULT, parseStripStat, type StripStat } from '@/components/traces/stripStat';
import { scatterSpan, scatterTimeLabels } from '@/components/traces/scatterAxis';
import { stripUnapplied } from './traces/heatmapQuery';
import { volumeHint, stripScope, stripRootOnly, volumeEmptyNote, volumeUnitFor, stripHeaderStats, errorStripUnit, errorStripHint, stripReadState, stripStateNote } from '@/components/traces/volumeSeries';
import { traceScopeParams, errorStripEligible, errorStripScopeOnly, chipStripEligible } from './traces/scopeParams'; // v0.10.1082; v0.10.1101 çipsiz; v0.10.1801 çip-trace
import { groupLeaves } from '@/lib/urlState';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { LatencyScatter } from '@/components/traces/LatencyScatter';
import { ShapesView } from '@/components/traces/ShapesView';
import { SvcBadge, DurationBar } from '@/components/traces/shared';
import { useEntityEnabled, useTraceRootDef } from '@/lib/queries';
import { isTraceK8sCol, withK8sColumns, canAddK8sColumns } from '@/lib/traceK8sLinks';
import { businessCodeKindOfKey, pageBusinessCodes } from '@/lib/oracleFunctionOps'; // v0.10.2525
import { useBusinessCodeLabels } from '@/components/coremetry/BusinessCode';
import { compact, count, fixed } from '@/lib/format/number'; // v0.10.2525
import { percent } from '@/lib/format/percent';

// Pahalı ham sorgu: yalnız sekmesi seçilince yüklenir ve sorar.
const TracesHeatmap = lazy(() => import('./traces/TracesHeatmap'));

// v0.9.304 (operatör) — 'relations' kaldırıldı. Yapısal self-join
// sorgusu ham spans üzerinde koşuyordu, yani sayfadaki en pahalı okuma
// yoluydu ve kullanılmıyordu.
type View = 'list' | 'aggregate' | 'shapes';
const STRIP_COLLAPSED_KEY = 'traces-strip-collapsed'; // v0.10.724
// 2026-12-18 — strip request failed: no series, counts unknown (stripReadState).
const STRIP_FAILED = { count: null, errors: null, rt: null, failed: true } as const;
type GroupBy =
  | 'operation' | 'service' | 'kind' | 'status'
  | 'http_method' | 'http_route' | 'http_status'
  | 'host' | 'deploy_env' | 'scope' | 'attr';

// label = katalog anahtarı (render'da tl ile çevrilir)
const GROUP_OPTIONS: { value: GroupBy; label: string }[] = [
  { value: 'operation',   label: 'tracesP.group.operation' },
  { value: 'service',     label: 'tracesP.group.service' },
  { value: 'kind',        label: 'tracesP.group.kind' },
  { value: 'status',      label: 'tracesP.group.status' },
  { value: 'http_method', label: 'tracesP.group.http_method' },
  { value: 'http_route',  label: 'tracesP.group.http_route' },
  { value: 'http_status', label: 'tracesP.group.http_status' },
  { value: 'host',        label: 'tracesP.group.host' },
  { value: 'deploy_env',  label: 'tracesP.group.deploy_env' },
  { value: 'scope',       label: 'tracesP.group.scope' },
  { value: 'attr',        label: 'tracesP.group.attr' },
];

// v0.9.878 — AGG_NATURAL SİLİNDİ: doğal yön artık kolon tanımındaki
// `naturalDir` (name: 'asc', sayısal kolonlar varsayılan 'desc').

// Fixed list columns. The trace list is SERVER-paged (50/page), so per the
// useDataTable contract it keeps its SERVER sort (header click → server sort)
// and adopts only the resize half of the primitive. We give the data columns
// no `sortValue` (client-sorting a 50-row server page would scramble server
// order); the header click routes to the server sort below.
// v0.10.217 (Dynatrace düzeni) — id'ler sabit, ETİKET değişti:
// operation → "Name" (ilk, baskın kolon), time → "Start time" (en sonda).
const COL_LABEL: Record<string, string> = {
  time: 'tracesP.col.time', service: 'tracesP.group.service', operation: 'tracesP.col.name',
  duration: 'tracesP.col.duration', spans: 'tracesP.col.spans', status: 'tracesP.group.status',
  // v0.10.251 — kimlik küçük harf (prod yazımı: channel_code), ETİKET
  // operatörün yazımı (audit soru 5, önerilen varsayılan).
  channel_code: 'CHANNEL_CODE', function_code: 'FUNCTION_CODE',
};
// tracesP.* değerler katalog anahtarı; geri kalanı (CHANNEL_CODE…) olduğu gibi.
function colLabel(id: string, lang: Lang): string {
  const v = COL_LABEL[id];
  if (!v) return id;
  return v.startsWith('tracesP.') ? tl(v, lang) : v;
}
// v0.10.251 — ContextBar'ın bu sayfada uyguladığı boyutlar; namespace/compare
// uygulanmıyor (backend FilterExpr yok — audit soru 8 açık) → çubukta devre dışı.
// v0.10.257 (operatör): service sayfanın kendi picker'ında — çubukta İKİ KEZ çizilmez.
const TRACES_CONTEXT_DIMS: ContextDim[] = ['range', 'env', 'cluster'];
const TRACES_CONTEXT_HIDDEN: ContextDim[] = ['service'];
// Default widths are tuned so the fixed columns PLUS the attribute columns
// fit a 1440px laptop without horizontal scroll (v0.9.243 — operator-reported:
// "columns don't fit, I always have to scroll right"). Budget at 1440px:
// ~220 sidebar + ~40 page padding leaves ~1180 for columns (the 30px
// leading row-marker went with the preview column in v0.10.216).
//
// v0.9.1360 — BÜTÇE YENİDEN DAĞITILDI. Operatör `function_id`'yi de
// varsayılan istedi (DEFAULT_TRACE_COLUMNS artık BEŞ öznitelik) ve "kolonlar
// sayfaya sığsın" dedi. Eski değerlerle aritmetik tutmuyordu ve zaten
// tutmuyormuş: şerh "fixed 864 + 2×130 attrs = 1154" diyordu ama varsayılan
// v0.9.841'den beri DÖRT öznitelik taşıyor → 864+30+520 = 1414, yani bütçeyi
// 264px aşıyordu. Yani "sığmıyor" şikâyeti yeni değil, ölçülmemiş bir
// regresyondu.
//
// Yeni dağıtım, hepsi İÇERİĞE bakılarak kısıldı (canlı ekran görüntüsünden):
//   time     168 → 150  "2026-08-24 21:33:32…" zaten kırpılıyor
//   duration 150 → 104  en uzun değer "44.36ms" / "4.14s"
//   spans     72 →  58  tek haneli
//   status    84 →  80  "ERROR" rozeti (53 px) + dolgu; 74'te rozet 3 px kırpılıyordu
//   operation 260 → 210 "log.servi…" zaten kırpık; kimliği service taşıyor
// Toplam kazanç 148px. Yeni sabit toplam 716 + 30 + 5×130 = 1396 — hâlâ
// 1180'in üstünde, AMA v0.9.1334'ün kaba-sığdırması artık CANLI: aşan küme
// minWidth tabanlarına saygılı oransal küçültmeyle sığdırılıyor, yani
// yatay kayma yerine sıkışma. Kısıntı o sıkışmanın okunabilir kalması için.
//
// Her hücre zaten ellipsis + title tooltip taşıyor (globals.css tbody td),
// yani dar olmak "sessizce kayboldu" demek DEĞİL. Genişlikler kullanıcı
// tarafından sürüklenebilir ve tarayıcı başına kalıcı; bunlar yalnız hiç
// sürüklememiş operatörün başlangıç noktası.
const COL_W: Record<string, number> = {
  time: 150, service: 190, operation: 210, duration: 104, spans: 58, status: 80, // v0.10.752 service 130→190 (operatör: alan dar)
  // v0.10.187 (görsel inceleme F11) — K8s kolonları ATTR_W'de kırpılıyordu (pod adı 40+ karakter)
  // v0.10.330 — çip kalkınca düz metin + üç nokta; başlangıç genişlikleri tablo
  // 1440 px'e sığsın diye daraltıldı (sürüklenebilir, tarayıcı başına kalıcı).
  'k8s.pod.name': 220, 'k8s.namespace.name': 130, 'k8s.node.name': 170, cluster: 90,
};
// Başlık yazısı + huni + ok bu genişliğin altında "St…" / "Sp…" diye kırpılıyordu.
const HEAD_PX: Record<string, number> = { time: 126, duration: 104, status: 95, spans: 74 };
const ATTR_W = 130;
const EXTRA_COLS_LS_KEY = 'traces-extra-cols';
// v0.10.1516 — kullanıcı sütun sırası (tam sıra; varsayılandayken anahtar yok).
// Attribute listesi EXTRA_COLS_LS_KEY'de aynen kalır (geri dönüş güvenli).
const COL_ORDER_LS_KEY = 'traces-col-order';
// Değer tohumları ve hızlı süzgeçler: pages/traces/filterDraft (düz çubuk ve
// gruplu kurucu aynı listeyi kullanır).
// Which fixed columns map to a server SortColumn (others aren't server-sortable).
const SERVER_SORTABLE: Partial<Record<string, SortColumn>> = {
  time: 'time', service: 'service', operation: 'operation',
  duration: 'duration', spans: 'spans', status: 'status',
};
// v0.10.831 — primitife verilen KABUL EDİLEBİLİR kimlikler kümesi. Tek kaynak
// SERVER_SORTABLE: çevirici efektin tanıdığı ile tablonun kabul ettiği aynı
// listeden gelsin, aksi hâlde bayat bir `?s_traces-list` kimliği sıralama
// durumu olur, hiçbir başlık aktif görünmez ve sunucu kendi varsayılanıyla
// çeker (operatör-bildirimli sessiz ıraksama).
const SERVER_SORTABLE_IDS = Object.keys(SERVER_SORTABLE);

// sortAccessor — the client-side sort value matching each server sort column.
// On a server-paged list this is a no-op (the server already returns rows in
// this order), but it keeps the shared primitive's local sort consistent with
// the server order rather than scrambling the page.
function sortAccessor(col: SortColumn): (r: TraceRow) => number | string {
  switch (col) {
    case 'time':      return r => r.startTime;
    case 'duration':  return r => r.durationMs;
    case 'spans':     return r => r.spanCount;
    case 'service':   return r => r.serviceName;
    case 'operation': return r => r.rootName;
    case 'status':    return r => (r.hasError ? 1 : 0);
    default:          return r => r.startTime;
  }
}

// HeaderStat — one mono stat in the header group right of the Volume|Latency
// toggle (TOTAL · ERRORS · ERR RATE · P99 MAX). Replaces the deleted standalone
// RED panel; `tone` colours the value (err → red).
// v0.10.922 (sade palet adım 1) — 'warn' tonu kalktı: tek kullanıcısı yanıt
// süresiydi ve eşiksiz, HER ZAMAN amber'di (sapma değil, sabit boya). Değer
// artık nötr --text; renk yalnız gerçek sapmada (hata > 0).
// 2027-01-01 — hata ADEDİ nötr, yanında çubuğun kırmızısıyla aynı kare; kırmızı yazı yalnız hata payında.
function HeaderStat({ label, value, tone, mark, title }: { label: string; value: string; tone?: 'err'; mark?: boolean; title?: string }) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  return (
    <div title={title} className="trl-hstat">
      <span className={tone === 'err' ? 'trl-hstat-v is-err' : 'trl-hstat-v'}>{value}</span>
      <span className="trl-hstat-l">{mark && <><span className="trl-dot is-err" aria-hidden="true" />{' '}</>}{label}</span>
    </div>
  );
}

// localStorage'daki boş olmayan id dizisi; yoksa / bozuksa null. (Modül
// düzeyinde: React Compiler try/catch içinde `??` gibi değer bloklarını
// derleyemiyor.)
function storedTraceIds(key: string): string[] | null {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(key) ?? 'null');
    if (Array.isArray(stored)) {
      const ids = stored.filter((c): c is string => typeof c === 'string' && c !== '');
      if (ids.length) return ids;
    }
  } catch { /* corrupt storage → default */ }
  return null;
}

function TracesPageInner({ onSelfWrite }: { onSelfWrite: (search: string) => void }) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const navigate = useNavigate();
  const lang = useLang();
  // v0.10.219 — satır Link'i listenin O ANKİ URL'sini state olarak taşır;
  // /trace breadcrumb'ı onunla geri döner (lib/traceBackHref.ts).
  const loc = useLocation();
  const [searchParams] = useSearchParams();

  const [page, setPage] = useState(() => parseInt(searchParams.get('page') ?? '0', 10) || 0);
  // v0.9.430 — zoom-yığını hook'u; sayfalama her zoom/geri adımında
  // sıfırlanır (onChange). setPage yukarıda: React Compiler bildirimden önce
  // erişimi kabul etmez.
  const { range, setRange, handleZoom, handleZoomReset, zoomDepth } = usePageZoomRange(DEFAULT_RANGE_PRESET, () => setPage(0));
  // v0.10.251 — ContextBar (Topbar yuvası). Aralık sahibi usePageZoomRange
  // KALIR (sayfa sıfırlama + zoom); çubuğun set()'i aralığı oraya, kalanı
  // URL'ye (cluster) yönlendirir. İki yazıcı aynı useUrlRange kanalından
  // geçer → hemfikir. v0.10.257: service çubukta YOK (sayfanın picker'ı).
  const ctx = useContextParams({ defaultPreset: '30m', applies: TRACES_CONTEXT_DIMS });
  const ctxForBar = useMemo(() => ({
    ...ctx,
    set: (patch: ContextPatch) => {
      if (patch.range !== undefined) setRange(patch.range);
      const { range: _r, ...rest } = patch;
      if (Object.keys(rest).length) ctx.set(rest);
    },
  }), [ctx, setRange]);
  // Global env filter (v0.8.383) — written by the Topbar EnvPicker,
  // consumed here as a first-class server param on the list/aggregate
  // fetches (+ volume strip + CSV). /traces is the Phase-1 consumer;
  // it applies to List + Aggregated — Relations/Shapes follow with
  // env-separation Phase 2+.
  const [env] = useUrlEnv();
  // v0.9.943 (B3/Ö5) — `?cluster=`. /endpoints ve EndpointDetail'in
  // "Traces →" pivotu bu paramı v0.9.307'den beri yazıyordu; bu sayfa
  // onu OKUMUYORDU, yani cluster=A altında bakılan bir satırın pivotu
  // TÜM cluster'ların trace'lerini listeliyordu — pivot soruyu sessizce
  // GENİŞLETİYORDU.
  //
  // env gibi state'e KOPYALANMIYOR: bu sayfanın kurduğu bir filtre değil,
  // gelen linkin taşıdığı kapsam. A7'nin rebuildPreserving'i sahiplenmediği
  // parametreleri zaten koruyor, yani URL tek kaynak olarak yeterli.
  const clusterScope = searchParams.get('cluster') ?? '';
  const [view, setView] = useState<View>(() => {
    const v = searchParams.get('view');
    // Kayıtlı bir görünüm ?view=relations taşıyorsa listeye düşer —
    // ölü bir sekmeye değil.
    return v === 'aggregate' || v === 'shapes' ? v : 'list';
  });

  // List view server sort.
  const [sort, setSort] = useState<SortColumn>(() => (searchParams.get('sort') as SortColumn) || 'time');
  const [order, setOrder] = useState<SortOrder>(() => (searchParams.get('order') === 'asc' ? 'asc' : 'desc'));
  // v0.10.733 — Root kutusunun başlığı hangi kök tanımının geçerli olduğunu
  // yazar (strict | entry; Settings'te, viewer görür değiştiremez).
  const rootDefQ = useTraceRootDef();
  const rootDefLabel = tl(rootDefQ.data?.def === 'entry' ? 'trc.root.entry' : 'trc.root.strict', lang);
  // v0.10.724 (operatör onayı "A", 2026-09-13) — üst şerit katlanabilir;
  // durum tarayıcıya özel (localStorage), URL'e YAZILMAZ: paylaşılan link
  // görünümü değil, kişisel yer tasarrufu. v0.10.513 expand/shrink'i
  // kaldırmıştı (tek yükseklik 130 px); bu, büyütme değil katlama — kutu
  // kaydırıcı olunca (722) çerçevenin her pikseli satır sayısıdır.
  const [stripCollapsed, setStripCollapsed] = useState<boolean>(() => {
    try { return localStorage.getItem(STRIP_COLLAPSED_KEY) === '1'; } catch { return false; }
  });
  const toggleStrip = () => setStripCollapsed(v => {
    const next = !v;
    const stored = next ? '1' : '0';
    try { localStorage.setItem(STRIP_COLLAPSED_KEY, stored); } catch { /* özel pencere / kota */ }
    return next;
  });

  // Aggregate view sort + group-by.
  const [groupBy, setGroupBy] = useState<GroupBy>(() => {
    const v = searchParams.get('groupBy') as GroupBy | null;
    return GROUP_OPTIONS.some(o => o.value === v) ? (v as GroupBy) : 'operation';
  });
  const [groupAttr, setGroupAttr] = useState<string>(() => searchParams.get('groupAttr') ?? '');
  // v0.9.933 (Ö14) — aggregate anahtar kutusunun keşif kaynağı. Bağlam
  // filtresi VERİLMİYOR: gruplama anahtarı seçilirken operatör henüz
  // daraltmadı, ve dilim-içi liste burada erken bir kısıtlama olurdu.
  // v0.9.953 (F3/Ö14c) — keşif penceresi SAYFANIN aralığından, basamaklı
  // (attrKeyWindow.snapSince). Sabit '1h' iken 7 günlük pencereye bakan
  // operatör son bir saatte görülmemiş bir anahtarı öneride bulamıyordu;
  // ham pencere geçirmek ise sunucunun 60 sn'lik cache'ini hiç ısıtmazdı
  // (v0.8.270).
  const attrWindow = useMemo(() => attrKeyWindowParams(range), [range]);
  const { keys: attrKeys, failed: attrKeysFailed } = useAttributeKeys(undefined, attrWindow);
  const [aggSort, setAggSort] = useState<AggSort>(() => (searchParams.get('aggSort') as AggSort) || 'count');
  const [aggOrder, setAggOrder] = useState<SortOrder>(() => (searchParams.get('aggOrder') === 'asc' ? 'asc' : 'desc'));
  // v0.8.453 (B2-c) — genel HAVING koşulları. URL-first (?having=,
  // codec lib/havingParam.ts); post-aggregate olduğundan MV fast-path
  // hızını korur. Fetch + URL, 250ms debounce'lu kopyayı okur (sayfanın
  // draft auto-apply sözleşmesi) — değer alanına "1500" yazmak tuş
  // başına ayrı cache-key'li CH sorgusu ateşlemesin (review bulgusu;
  // operatör şartı: performans).
  const [having, setHaving] = useState<HavingRow[]>(() => parseHavingParam(searchParams.get('having')));
  const [debouncedHaving, setDebouncedHaving] = useState<HavingRow[]>(having);
  useEffect(() => {
    const t = setTimeout(() => setDebouncedHaving(having), 250);
    return () => clearTimeout(t);
  }, [having]);

  const [filter, setFilter] = useState<TracesBasic>(() => ({
    service:  searchParams.get('service') ?? '',
    search:   searchParams.get('search')  ?? '',
    // v0.10.752 — seçiciden SEÇİLEN operasyon: tam eşleşme çipi (opPick.ts).
    op:       searchParams.get('op')      ?? '',
    minMs:    searchParams.get('minMs')   ?? '',
    maxMs:    searchParams.get('maxMs')   ?? '',
    hasError: searchParams.get('hasError') === 'true',
    // v0.9.78 — Operator-reported: default OFF. A root-only default hid every
    // non-root operation pick (DB call, internal-service span…), so a fresh
    // /traces + service/operation returned zero rows. URL stays source of
    // truth: an explicit ?rootOnly=true keeps it on; ?rootOnly=false (the
    // existing deep-links) and absence both mean off.
    rootOnly: parseRootOnlyParam(searchParams.get('rootOnly')).rootOnly,
    requireServices: (searchParams.get('services') ?? '').split(',').map(s => s.trim()).filter(Boolean),
  }));
  // v0.9.1372 — sessiz root geri dönüşü KURULUMU. `?rootOnly=auto` ile gelen
  // pivotlar (endpoint / database) root seçili açılır; liste boş dönerse
  // filtre kendiliğinden düşer. Kurulum tek kullanımlık, aşağıdaki efekt
  // tetiklendiğinde iniyor.
  const [rootOnlyAuto, setRootOnlyAuto] = useState(
    () => parseRootOnlyParam(searchParams.get('rootOnly')).auto);
  const [advFilters, setAdvFilters] = useState<FilterExpr[]>(() => decodeFilters(searchParams.get('filters')));
  // v0.10.752 — istek çipleri = operatörün çipleri + seçilen operasyon (?op=).
  // URL'e advFilters yazılır (op kendi paramında); sunucuya bu gider.
  const advFiltersEff = useMemo<FilterExpr[]>(() => [...advFilters, ...opChipFor(filter.op)], [advFilters, filter.op]);
  // Filtre çubuğu FAZ 3 — süzgeç satırının TASLAĞI. `filter` + `advFilters`
  // UYGULANMIŞ durumdur: URL, sorgular ve CSV yalnız ondan okur. 2026-12-18:
  // tamamlanmış her seçim taslağa yazılır ve aynı olayda uygulanır
  // (commitDraft); Ara / ⌘Enter bekleyeni uygular ya da yeniler (apply). Anında yazan dış yazıcılar (Aggregated satır tıkı,
  // kök geri dönüşü, requireServices bandı, Sıfırla) ikisini birlikte yazar.
  // Ref: ⌘Enter açık parçanın taslağını bitirip AYNI olayda uygular — apply
  // en son taslağı state'in yerleşmesini beklemeden okur.
  const [fdraft, setFdraftState] = useState<TracesFilterState>(() => fromApplied(filter, advFilters));
  const fdraftRef = useRef(fdraft);
  const updateDraft = (fn: (d: TracesFilterState) => TracesFilterState) => {
    const next = fn(fdraftRef.current);
    fdraftRef.current = next;
    setFdraftState(next);
  };
  // v0.8.x gap-2 — grouped AND/OR builder. null = flat chip mode (the DEFAULT,
  // and what every existing saved view / shared URL decodes to). Non-null only
  // when the URL carries a real OR / nested `filterGroup`, or when the operator
  // toggles grouped mode on. When grouped, `advGroup` is the source of truth
  // and `filterGroup` supersedes `filters` server-side (flat-AND is byte-
  // identical, so the round-trip never changes a flat query's results).
  const [advGroup, setAdvGroup] = useState<FilterGroup | null>(() => decodeFilterGroup(searchParams.get('filterGroup')));
  // grouped mode is active whenever a FilterGroup is mounted. The encoded form
  // is '' for a flat-AND group, so a grouped session that the operator empties
  // back to flat-AND naturally falls back to the legacy `filters=` param.
  const grouped = advGroup !== null;
  const advGroupParam = useMemo(() => encodeFilterGroup(advGroup), [advGroup]);
  // v0.10.143 — Kubernetes kolonları/linkleri yalnız entity katmanı açıkken.
  const { enabled: k8sOn } = useEntityEnabled();
  const [extraCols, setExtraCols] = useState<string[]>(() => {
    // URL ?cols= wins; then the persisted per-browser selection; then
    // DEFAULT_TRACE_COLUMNS (v0.9.841 — no longer empty; see the
    // constant for the two operator decisions behind it). This
    // precedence chain is UNCHANGED: the URL-write effect below
    // re-serialises whichever source won, so the URL stays the
    // shareable source of truth after mount.
    // v0.10.1516 — `cols=` tam sıra da taşıyabilir (yerleşik id içerir);
    // attribute listesi decodeTraceCols'tan, sıra aşağıdaki colOrder'da.
    const url = (searchParams.get('cols') ?? '').split(',').map(s => s.trim()).filter(Boolean);
    if (url.length) return decodeTraceCols(url).extras;
    return storedTraceIds(EXTRA_COLS_LS_KEY)?.slice(0, MAX_TRACE_EXTRA_COLS) ?? DEFAULT_TRACE_COLUMNS;
  });
  // v0.10.1516 — kullanıcı sütun sırası (null = varsayılan traceColumnOrder).
  // Öncelik extraCols ile AYNI: URL `cols=` (tam sıra biçimi) > sunucu >
  // localStorage > varsayılan. Çizilen sıra `colOrderIds` (resolveTraceOrder:
  // kaldırılan attribute düşer, yeni eklenen varsayılan komşusunun yanına).
  const [colOrder, setColOrder] = useState<string[] | null>(() => {
    const url = (searchParams.get('cols') ?? '').split(',').map(s => s.trim()).filter(Boolean);
    if (url.length) return decodeTraceCols(url).order;
    return storedTraceIds(COL_ORDER_LS_KEY);
  });
  const colOrderIds = useMemo(() => resolveTraceOrder(extraCols, colOrder), [extraCols, colOrder]);
  // Tek yazım yolu (başlık sürükle-bırak, Sütunlar ▾, sıfırla): çizilen sıradan
  // attribute listesi + (varsayılan değilse) tam sıra.
  // (useCallback / useMemo yok: React Compiler memoize eder — elle memo
  // derleyicinin kapsamıyla korunamıyordu.)
  const applyColOrder = (next: readonly string[]) => {
    const st = splitTraceOrder(resolveTraceOrder(extraCols, next));
    setExtraCols(prev => (prev.join(',') === st.extras.join(',') ? prev : st.extras));
    setColOrder(st.order);
  };
  // Persist every column-selection change (add AND remove) so the next
  // fresh /traces visit restores it without a URL.
  useEffect(() => {
    try { localStorage.setItem(EXTRA_COLS_LS_KEY, JSON.stringify(extraCols)); } catch { /* private mode */ }
  }, [extraCols]);
  useEffect(() => {
    try {
      if (isDefaultTraceOrder(colOrderIds)) localStorage.removeItem(COL_ORDER_LS_KEY);
      else localStorage.setItem(COL_ORDER_LS_KEY, JSON.stringify(colOrderIds));
    } catch { /* private mode */ }
  }, [colOrderIds]);
  // v0.10.251 — sunucu tercihi (/api/preferences/traces-list, audit §11).
  // Öncelik: URL ?cols= > sunucu > localStorage > varsayılan. URL'de cols
  // yokken sunucu modeli BİR KEZ benimsenir (prefs çözülünce); değişimler
  // debounce'lu PUT ile sunucuya (genişlikler hariç). `cols=` kendi-kendine-
  // yazım yarışı: prefs bekliyorken ve URL'de cols yokken URL effect'i
  // cols yazmaz — aksi hâlde URL > sunucu önceliği sunucu tercihini sonsuza
  // dek erişilmez kılardı.
  const prefs = useTablePrefs('traces-list');
  // İlk render'ın URL'i; sabit (render'da okunduğu için ref değil state).
  const [urlHadCols] = useState(() => !!parseColsParam(searchParams.get('cols')));
  const prefsAdopted = useRef(false);
  const colsOwned = prefs.model !== undefined || urlHadCols;
  // useEffectEvent: benimseme yalnız prefs.model çözülünce koşar, o anki
  // extraCols'u okur (bağımlılık değil).
  const adoptPrefsModel = useEffectEvent((model: NonNullable<typeof prefs.model>) => {
    const fixed = new Set<string>(FIXED_COLS);
    const extras = model.order.filter(id => !fixed.has(id) && !model.hidden.includes(id)).slice(0, MAX_TRACE_EXTRA_COLS);
    if (extras.length) setExtraCols(extras);
    // v0.10.1516 — sunucu modelinin `order`ı tam sıradır (v0.10.251'den beri
    // traceColumnOrder yazılıyordu → eski kayıtlar varsayılana çözülür).
    setColOrder(splitTraceOrder(resolveTraceOrder(extras.length ? extras : extraCols, model.order)).order);
  });
  useEffect(() => {
    if (prefs.model === undefined || prefsAdopted.current) return;
    prefsAdopted.current = true;
    if (urlHadCols || !prefs.model) return;
    adoptPrefsModel(prefs.model);
  }, [prefs.model, urlHadCols]);
  // Yalnız sıra değişiminde koşar; prefs'in o anki modeli/save'i okunur.
  const savePrefsOrder = useEffectEvent((ids: string[]) => {
    if (!prefsAdopted.current) return;
    // v0.10.1516 — karşılaştırma TAM sıra üzerinden (attribute kümesi + sıra).
    if (prefs.model && prefs.model.order.join(',') === ids.join(',')) return;
    prefs.save({ v: 1, order: ids, hidden: [], sig: 'traces-list' });
  });
  useEffect(() => { savePrefsOrder(colOrderIds); }, [colOrderIds]);


  // Header viz mode + interaction state.
  // v0.9.301 — overview-chart height was persisted with a shrink/expand
  // toggle. v0.10.513 (operatör: "expand'e gerek yok, default shrink
  // kalsın") — toggle KALDIRILDI, şerit hep kompakt (130 px): Dynatrace
  // keeps this strip thin because the TABLE is the page.
  // v0.10.513 — yanıt-süresi çizgisinin istatistiği (p50/p95/p99), URL
  // `?rt=`; varsayılan (p99, v0.10.1524; önce p50 v0.10.725) URL'ye yazılmaz (stripStat.ts).
  const [stripStat, setStripStat] = useState<StripStat>(() => parseStripStat(searchParams.get('rt')));
  const [viz, setViz] = useState<'volume' | 'latency' | 'heatmap'>(() => {
    const v = searchParams.get('viz');
    return v === 'latency' || v === 'heatmap' ? v : 'volume';
  });


  // Trace'ten geri dönünce son satırlar hemen durur, okuma arkada yenilenir.
  const [back, keepForReturn] = useReturnSnapshot<{ data?: TracesResponse | null; agg?: AggregateRow[] | null }>('traces');
  const [data, setData] = useState<TracesResponse | null | undefined>(back?.data);
  const { user: authUser } = useAuth();
  // v0.8.478 (perf dalga-3) — refetch'te ekran boşalmaz: önceki sonuç
  // solgunlaştırılarak ekranda kalır (keepPreviousData semantiği),
  // skeleton yalnız İLK yüklemede. hasListRows / hasAggRows (useEffectEvent)
  // effect'lere dep eklemeden "elimde veri var mı" sorusunu cevaplar.
  const [refreshing, setRefreshing] = useState(false);
  const hasListRows = useEffectEvent(() => !!data?.traces?.length);
  const [aggRefreshing, setAggRefreshing] = useState(false);
  const [agg, setAgg] = useState<AggregateRow[] | null | undefined>(back?.agg);
  useEffect(() => { keepForReturn({ data: data ?? undefined, agg: agg ?? undefined }); }, [data, agg, keepForReturn]);
  // v0.9.858 (UX denetimi K6) — aggregate sorgusunun hata metni. Liste
  // dalının listErr'ının kardeşi; ikisi de aynı Retry nonce'ını kullanır.
  const [aggErr, setAggErr] = useState<string | null>(null);
  const hasAggRows = useEffectEvent(() => !!agg?.length);
  const [listErr, setListErr] = useState<string | null>(null);
  const [retryNonce, setRetryNonce] = useState(0);
  // v0.10.654 (operatör: "Show total gerek yok, direkt göstersin") — toplam
  // her listede otomatik: sayım ayrı, tavanlı ve MV tabanlı (v0.9.638),
  // listeyi yavaşlatmaz; tıklama affordance'ı kalktı.

  // ── State → URL (replaceState; restores filters/sort/page on back). ──────────
  // `range` is included via encodeRange so the URL stays the single source of
  // truth even when useUrlRange's own writer and this effect both touch it.
  useEffect(() => {
    // v0.9.940 (A7) — rebuildPreserving: bu efekt sorgu dizesini SIFIRDAN
    // kuruyor, yani aşağıdaki listede olmayan her parametreyi bir render
    // sonra silerdi. `?env=` (v0.8.383/K4) ve `?s_traces-agg` (v0.9.878/K9)
    // tam olarak böyle kayboldu ve ikisi de tek tek listeye eklenerek
    // yamandı. Artık varsayım tersine: efekt yalnız KENDİ parametrelerine
    // sahip, tanımadığını taşır. İkisi listede KALIYOR — sahiplik ancak
    // adı geçen anahtarı temizleme (boş değer) hakkı verir.
    const qs = rebuildPreserving(window.location.search, [
      ['range',    encodeRange(range)],
      // Global env filter rides this page's URL like range does — this
      // effect rebuilds the whole query string, so omitting it here
      // would wipe the Topbar picker's ?env= on any local state write
      // (v0.8.383; the useUrlEnv localStorage mirror would survive, but
      // the URL must stay the shareable source of truth).
      // Açıkça boş `env=` (bütün ortamlar) korunur; silinseydi sonraki çizim
      // hatırlanan ortam seçimine geri dönerdi.
      ...(env === '' && new URLSearchParams(window.location.search).get('env') === '' ? [] : [['env', env] as [string, string]]),
      ['view',     view !== 'list' ? view : ''],
      ['viz',      viz !== 'volume' ? viz : ''],
      ['rt',       stripStat !== STRIP_STAT_DEFAULT ? stripStat : ''],
      ['sort',     sort !== 'time' ? sort : ''],
      ['order',    order !== 'desc' ? order : ''],
      ['page',     page > 0 ? page : ''],
      ['groupBy',  view === 'aggregate' && groupBy !== 'operation' ? groupBy : ''],
      ['groupAttr', view === 'aggregate' && groupBy === 'attr' ? groupAttr : ''],
      // v0.9.878 (tutarlılık denetimi BT6, risk R1) — aggregate sıralaması
      // artık primitifin KENDİ kanalından gidiyor: `s_traces-agg`.
      //
      // Bu effect sorgu dizesini SIFIRDAN kuruyor, yani listede olmayan her
      // parametreyi bir render sonra SİLER. Primitif `s_traces-agg`i kendisi
      // yazıyor; burada üretmezsek yazdığı an siliniyor ve paylaşılan
      // sıralama linki sessizce kayboluyor — alıcı kendi localStorage'ıyla
      // açar, BAŞLIK p99 der ama sunucu count'a göre sıralar.
      //
      // Tek kaynak aggSort/aggOrder durumu; primitif onu okuyor, biz onu
      // yazıyoruz. Eski `?aggSort=`/`?aggOrder=` linkleri artık ÜRETİLMİYOR
      // ama decodeLegacyAggSort köprüsüyle hâlâ OKUNUYOR.
      ['s_traces-agg', view === 'aggregate'
        ? (formatSortParam({ id: aggSort, dir: aggOrder }) ?? '')
        : ''],
      ['having',   view === 'aggregate' ? encodeHavingParam(debouncedHaving) : ''],
      ['service',  filter.service],
      ['search',   filter.search],
      ['op',       filter.op],
      ['minMs',    filter.minMs],
      ['maxMs',    filter.maxMs],
      ['hasError', filter.hasError ? 'true' : ''],
      // Default is OFF now, so only serialize when explicitly ON. buildQuery
      // drops '' → a fresh (off) session keeps the URL clean; ?rootOnly=true
      // round-trips back to the reader above (=== 'true').
      ['rootOnly', rootOnlyUrlValue(filter.rootOnly)],
      ['services', filter.requireServices.join(',')],
      // Grouped (OR / nested) → filterGroup param; flat → legacy filters param.
      // Never both: a non-empty filterGroup suppresses filters so the URL has a
      // single source of truth and the backend's prefer-filterGroup rule is moot.
      ['filters',  advGroupParam ? '' : encodeFilters(advFilters)],
      ['filterGroup', advGroupParam],
      // v0.10.1516 — varsayılan sırada yalnız attribute'lar (eski biçim), özel
      // sırada tam sıra (encodeTraceCols); yeni parametre yok.
      ['cols',     colsOwned ? encodeTraceCols(colOrderIds).join(',') : (new URLSearchParams(window.location.search).get('cols') ?? '')],
    ]);
    const target = qs ? `?${qs}` : '';
    if (typeof window !== 'undefined' && target !== window.location.search) {
      onSelfWrite(target); // v0.10.1218 — kendi yankımız remount etmesin
      navigate(`/traces${target}`, { preventScrollReset: true, replace: true });
    }
  // v0.10.1524 — stripStat bağımlılıkta: yoksa p50/p95 seçimi ?rt='ye ancak başka
  // bir durum yazımıyla düşüyordu (paylaşılan link / kayıtlı görünüm p99 açardı).
  }, [range, env, view, viz, stripStat, sort, order, page, groupBy, groupAttr, aggSort, aggOrder, debouncedHaving, filter, advFilters, advGroupParam, extraCols, colOrderIds, colsOwned, navigate, onSelfWrite]);

  // ── List fetch ───────────────────────────────────────────────────────────
  // v0.9.636 — pencere TEK yerde hizalanıyor: liste, hacim şeridi ve
  // x ekseni üçü de buradan besleniyor, dolayısıyla üçü de AYNI
  // pencereyi görüyor. Gerekçe + bedel: lib/traceWindow.ts.
  const listRangeNs = useMemo(() => {
    const r = timeRangeToNs(range);
    return alignTraceWindow(r.from, r.to);
  }, [range]);
  // v0.10.328 — boş sonuç ekranındaki "Teşhis (explain)" linki SON isteğin
  // parametrelerini kullanır (URL cerrahisi yok; yalnız admin görür). Effect
  // içinde ref'e yazılıyordu; artık türetilmiş değer — effect aynısını yollar.
  // v0.10.2466 — "Daha uzun bekle": YALNIZ tıklandığı andaki sorguya
  // (imza eşleşmesi) wait=long eklenir; aralık/filtre/sayfa değişince
  // kendiliğinden düşer (ayrı sıfırlama efekti = çift istek olurdu).
  const [longWaitSig, setLongWaitSig] = useState<string | null>(null);
  const baseListParams = useMemo<TracesParams>(() => {
    const { from, to } = listRangeNs;
    return {
      limit: 50, offset: page * 50, from, to, sort, order,
      // v0.10.1082 — süzgeç alanları TEK kaynaktan (pages/traces/scopeParams.ts):
      // Errors şeridi (/api/traces/error-histogram) aynı fonksiyonu çağırır.
      // env/cluster birinci-sınıf (v0.8.383 / v0.9.943 — FilterRoot düz
      // filtreleri supersede eder); gruplu kök düz çipleri supersede eder.
      ...traceScopeParams({ filter, env, cluster: clusterScope, filtersEff: advFiltersEff, groupParam: advGroupParam }),
      // FAZ 2 — the list fetch is ALWAYS narrow (no extraAttrs): attribute
      // columns arrive via the phase-2 enrichment effect below, so a column
      // toggle never re-runs this (window-wide) query. extraCols is
      // deliberately NOT a dep here for the same reason.
      // v0.9.638 — liste ARTIK sayım istemiyor. ?count=exact tek başına
      // countModeAllowsMV'yi kapatıp listeyi ham spans yoluna düşürüyordu
      // (çift ceza). Sayı ayrı endpoint'ten geliyor; liste SQL'i bayt bayt
      // aynı kaldığı için "toplamı göster" listeyi MV'de BIRAKIYOR.
      count: 'skip',
    };
  }, [listRangeNs, sort, order, page, filter, env, clusterScope, advFiltersEff, advGroupParam]);
  const baseListSig = useMemo(() => JSON.stringify(baseListParams), [baseListParams]);
  const listParams = useMemo<TracesParams>(
    () => (longWaitSig === baseListSig ? { ...baseListParams, wait: 'long' } : baseListParams),
    [baseListParams, baseListSig, longWaitSig]);
  const explainHref = authUser?.role === 'admin' ? tracesExplainUrl(listParams) : null;
  useEffect(() => {
    if (view !== 'list') return;
    // Önceki sayfa/sıralama/filtre sonucu ekranda kalır; yalnız ilk
    // yüklemede skeleton (v0.8.478).
    if (hasListRows()) {
      setRefreshing(true);
    } else {
      setData(undefined);
    }
    setListErr(null);
    // v0.8.300 (quality bar S3) — stale-overwrite guard, same pattern as the
    // volume-strip effect below.
    //
    // v0.9.603 (traces D2) — bayrağın YANINDA gerçek iptal.
    //
    // Bayrak tek başına YANITI atıyordu, İSTEĞİ değil: aralığı hızlı
    // değiştiren operatör ClickHouse'ta üst üste binen sorgular
    // bırakıyordu ve her biri max_execution_time'a kadar koşuyordu.
    // Bayrak yine gerekli (iptal yarışı kazanmayabilir); ikisi birlikte.
    let cancelled = false;
    const ctl = new AbortController();
    // v0.10.1423 — Trace ID kutusu kalktı: liste her zaman pencereli. Tam
    // 32-hex id operasyon kutusunda yazılınca apply() trace'e atlar
    // (traceIdJump); başka bir kimlik (function_id) `search` terimidir ve
    // sunucunun kimlik-önce yolunu koşar (v0.10.342). Dört yüzeyin tek terimi
    // lib/traceSearchTerm.effectiveTraceSearch (v0.10.523).
    api.traces(listParams, ctl.signal).then(d => { if (!cancelled) { setData(d); setRefreshing(false); } }).catch((e: unknown) => {
      // İptal HATA DEĞİL — operatörün kendi eylemi. Yutulmazsa aralık
      // her değiştiğinde ekrana kırmızı bir kutu düşerdi.
      if (cancelled || isCanceled(e)) return;
      setListErr(e instanceof Error ? e.message : tl('trc.reqFailed', currentLang()));
      setData(null);
      setRefreshing(false);
    });
    return () => { cancelled = true; ctl.abort(); };
  }, [view, listParams, retryNonce]);

  // ── Extras enrichment (FAZ 2 — docs/audit/traces-attribute-columns.md
  // §6B). Fires when the page rows are in and attribute columns are
  // selected: ONE light call fetches the still-missing keys for exactly the
  // visible trace ids, time-bounded by the rows' REAL min/max timestamps
  // (the server pads the upper bound). Column REMOVAL never fetches — the
  // column simply leaves colIds. mergeTraceExtras stamps every requested
  // key ('' fallback), so missingExtraKeys converges to [] and this effect
  // can never re-fire in a loop.
  useEffect(() => {
    if (view !== 'list') return;
    if (!extraCols.length) return;
    const rows = data?.traces;
    if (!rows?.length) return;
    const missing = missingExtraKeys(rows, extraCols);
    if (!missing.length) return;
    let from = Infinity, to = -Infinity;
    for (const r of rows) {
      if (r.startTime < from) from = r.startTime;
      const end = r.startTime + r.durationMs * 1e6;
      if (end > to) to = end;
    }
    let cancelled = false;
    // v0.9.195 review-fix: istek kapsamındaki id seti closure'da sabitlenir —
    // bayat bir yanıt, bu arada DEĞİŞMİŞ bir sayfanın satırlarını asla
    // fetched-empty ('') damgalayamaz (kapsam-dışı satırlar dokunulmaz kalır,
    // sonraki turda yeniden istenir).
    const requestedIds = new Set(rows.map(r => r.traceId));
    api.tracesExtras({
      traceIds: rows.map(r => r.traceId).join(','),
      extraAttrs: missing.join(','),
      // -1ms guard: startTime ns exceed Number's integer precision, so the
      // rounded `from` could land a hair above the true earliest span.
      from: Math.floor(from - 1e6),
      to: Math.ceil(to),
      // v0.10.1806 — the list's service filter: the server ranks that
      // service's entry span right after the root (v0.10.1805 rule
      // root > service entry > earliest); without it rank 2 never applies.
      service: filter.service || undefined,
    }).then(res => {
      if (cancelled) return;
      setData(d => d ? { ...d, traces: mergeTraceExtras(d.traces, missing, res.extras ?? {}, requestedIds) } : d);
    }).catch(() => {
      // Non-fatal: cells keep their "—" placeholder; the next list load retries.
    });
    return () => { cancelled = true; };
  }, [view, data, extraCols, filter.service]);


  // v0.8.72 — TRUE span volume over the selected window (not the 50-row table
  // page). Aggregated count/errors/<stat> (v0.10.2477: line at its own finer
  // step, ≤240 points; bars summed client-side to ≤100 buckets), mirroring the table's
  // filter (service→dsl, search, advFilters), so the header chart + the
  // TOTAL/ERRORS/P99 stats reflect REAL traffic. The table still
  // carries the drill-in sample.
  const [volSeries, setVolSeries] = useState<{
    count: SpanMetricSeries[] | null;
    errors: SpanMetricSeries[] | null;
    rt: SpanMetricSeries[] | null;
    // v0.10.1082 — Errors şeridi (error-histogram) cevabının kipi; yoksa metric-batch.
    // v0.10.1101 — scopeOnly: çipsiz Errors (yalnız servis / ortam / küme).
    errStrip?: { mode: 'span' | 'trace' | 'chip'; capped: boolean; scopeOnly: boolean };
    // v0.10.2477 — seriler ince çizgi adımında (sunucunun stepSeconds'u);
    // çubuklar barStepSec'e istemcide toplanır (volumeSeries stripBarStep).
    grid?: { lineStepSec: number; barStepSec: number };
    // 2026-12-18 — the request failed: counts are unknown, not zero
    // (stripReadState; null = no answer yet).
    failed?: boolean;
    // Bu cevabın penceresi (unix sn): aralık değişince yeni cevap gelene dek eksen ESKİ sayılarınkidir;
    // yoksa henüz okunmamış saatler 0 çizilirdi.
    win?: { from: number; to: number };
  } | null>(null);
  // Şeridin kapsamı TEK yerde: istek ve başlıktaki birim aynı karardan (operasyon ve gruplu süzgeç dahil).
  const batchScope = stripScope([...(!grouped ? advFiltersEff : []), ...groupLeaves(grouped ? advGroup : null)], effectiveTraceSearch(filter) ?? '');
  useEffect(() => {
    if (view !== 'list') return;
    const { from, to } = listRangeNs;
    const win = { from: from / 1e9, to: to / 1e9 };
    const windowSec = Math.max(60, Math.round((to - from) / 1e9));
    // v0.9.707 (parite dilim 3) — sabit 30 kova, 1100px şeritte 0.03
    // nokta/px demekti (taban çizgisinin en kötü ihlalcisi). Bütçe artık
    // piksel-türevi + rung-kuantalı; step sunucu cache anahtarına sınırlı
    // kardinaliteyle biner.
    // v0.9.715 (operatör: "barlar çok küçülmüş") — bar bütçesi: ~12px/bar.
    // v0.10.1007 (operatör: "histogram bar sayısı … çok") — tavan 100 çubuk.
    const step = stepForPoints(windowSec, traceStripMaxDataPoints());
    // v0.10.2477 (operator-reported: "süre çizgisi daha granüler olabilir") —
    // TEK sorgu ince çizgi adımında (linePoints → sunucu chstore.StripLineStep:
    // ≤240 nokta, dar rollup tabanının katı); `step` çubuk adımıdır ve
    // istemcide toplama hedefi olarak kalır.
    const linePoints = traceStripLinePoints();
    const gridFor = (lineStepSec: number) => ({ lineStepSec, barStepSec: step });
    // v0.10.1082 (operator-reported, prod: "Error seçildiğinde histogram
    // gelmiyor") — Errors + span-düzeyi çip: şerit metric-batch'te hatayı
    // SAYILAN span'de arıyordu (`status = error` çipi; giriş kapsamında bir de
    // kind), liste ise iki basamakta (çipe uyan hatalı span ↔ trace düzeyi).
    // Bu sınıfta şerit listenin süzgecini AYNEN yollar, sunucu listenin kip
    // kararını paylaşır (chstore/trace_error_histogram.go). Diğer hâller aşağıda.
    // v0.10.1101 — çipsiz Errors (yalnız servis / ortam / küme) da bu uçta:
    // metric-batch giriş span'lerinin hatasını sayıyordu (kind kısıtı), liste
    // herhangi bir span'i hatalı trace'leri; başlık sayıları da bu cevaptan.
    const scopeP = traceScopeParams({ filter, env, cluster: clusterScope, filtersEff: advFiltersEff, groupParam: advGroupParam });
    // v0.10.1801 (operator-reported: servis + http.route + channel_code → liste
    // dolu, şerit 0) — Errors kapalı + servis + ≥2 çip (spans kapsamı): liste
    // çipleri trace düzeyinde keser, metric-batch aynı span'de AND'liyordu.
    // Şerit listenin kümesini aynı uçtan okur (④ çip-trace, birim traces).
    if (errorStripEligible(scopeP) || chipStripEligible(scopeP)) {
      let cancelledE = false;
      const ctlE = new AbortController();
      const scopeOnly = errorStripScopeOnly(scopeP);
      api.tracesErrorHistogram({ ...scopeP, from, to, step, stat: stripStat, linePoints }, ctlE.signal)
        .then(r => {
          if (cancelledE) return;
          setVolSeries({
            count: r.series.count ?? [], errors: r.series.errors ?? [], rt: r.series.rt ?? [],
            errStrip: { mode: r.mode, capped: r.capped, scopeOnly },
            grid: gridFor(r.stepSeconds), win,
          });
        })
        .catch((e: unknown) => { if (!cancelledE && !isCanceled(e)) setVolSeries(STRIP_FAILED); });
      return () => { cancelledE = true; ctlE.abort(); };
    }
    // v0.10.655 (operatör, prod: "filtreli sorguda 34 trace, histogram milyon")
    // — metric-batch artık filterGroup alıyor: gruplu kipte grup olduğu gibi
    // gider (düz advFilters DEĞİL, çünkü grup onların üst kümesi), bağlam
    // çipleri (env/cluster/kind) düz filters'ta kalır ve sunucu ikisini AND'ler.
    // Öncesi: gruplu kipte düz filtreler bilerek atlanıyordu ve şerit servisin
    // tüm evrenini çiziyordu.
    // v0.8.383 — the env context ALWAYS rides the chart's flat filters
    // (spanMetric's filter compiler maps deployment.environment →
    // deploy_env): env is global context like service/search, not part
    // of the operator's ad-hoc predicate group, so it applies even in
    // grouped mode where the group itself is omitted (see above).
    const chartFilters: FilterExpr[] = (!grouped && advFiltersEff.length) ? [...advFiltersEff] : [];
    // v0.10.268 (operatör onayı, mockup A) — şerit GİRİŞ span'ı kapsamlı:
    // istek ≈ trace (Dynatrace "trace count"), medyan = giriş span'ı p50.
    // Dar rollup (service_name, span_kind, status_code) bu şekli MV'den
    // servis eder (rollup_fastpath.go başlığı); attribute filtresi varsa
    // zaten ham yol. Geri alma: bu satır + volumeSeries eksen takası.
    // v0.10.323 (operatör, prod: "db.statement seçildiğinde histogram
    // gelmiyor") — kind kısıtı YALNIZ filtre giriş span'ında yaşayan
    // anahtarlardaysa; db./messaging./… ya da serbest metin varsa şerit
    // eşleşen span'leri sayar (volumeSeries.ts stripScope başlığı).
    const scope = batchScope;
    if (scope === 'entry') {
      chartFilters.push({ k: 'kind', op: 'IN', v: ['server', 'consumer'] });
    }
    if (env) chartFilters.push({ k: 'deployment.environment', op: '=', v: [env] });
    // v0.9.943 (B3) — hacim şeridi de aynı kapsamı çizmeli, yoksa grafik
    // tablonun saymadığı trace'leri gösterirdi. `cluster` v0.9.942'den beri
    // spans tarafında da well-known bir filtre anahtarı.
    if (clusterScope) chartFilters.push({ k: 'cluster', op: '=', v: [clusterScope] });
    const common = {
      from, to, step,
      // v0.10.523 — listeyle AYNI terim (kimlik kutusundaki değer dahil).
      search: effectiveTraceSearch(filter),
      filters: chartFilters.length ? JSON.stringify(chartFilters) : undefined,
      filterGroup: grouped ? (advGroupParam || undefined) : undefined, // v0.10.655
      dsl: filter.service ? dslService(filter.service) : undefined,
    };
    let cancelled = false;
    const ctl = new AbortController();
    // v0.9.601 — üç ayrı /api/spans/metric yerine TEK metric-batch.
    //
    // Endpoint tam bu iş için vardı (api.go:735, yorumu: "dropping
    // cold-cache time from ~3× to ~1×") ve servis detay sayfası
    // kullanıyordu; /traces kullanmıyordu. Üç sorgu AYNI WHERE'i
    // paylaşıyor, yani ClickHouse aynı span kümesini üç kez tarıyordu.
    //
    // search bu turda batch yüzeyine eklendi: olmadan geçseydik arama
    // sessizce düşer, grafik filtrelenmemiş hacmi gösterirken tablo
    // filtreli sonucu gösterirdi.
    api.spanMetricBatch({
      from: common.from, to: common.to, step: common.step,
      search: common.search, filters: common.filters, filterGroup: common.filterGroup, dsl: common.dsl,
      // v0.10.484 (operatör: "Root seçince histogram değişmiyor") — tablonun
      // iki bayrağı şeride de gider; effect bağımlılığında da (yeniden çekim).
      // v0.10.1008 — spans kapsamında (çip giriş span'inde yaşamıyor) Root
      // bayrağı gitmez: kök yüklemi çiple aynı span'de AND'lenir → sıfır.
      rootOnly: stripRootOnly(scope, filter.rootOnly) || undefined,
      hasError: filter.hasError || undefined,
      linePoints, // v0.10.2477 — ince çizgi adımı sunucuda (step yok sayılır)
      aggs: [
        { name: 'count', agg: 'count' },
        { name: 'errors', agg: 'errors' },
        // v0.10.513 — istatistik seçime bağlı (avg varsayılan, v0.10.2477; önce p99
        // v0.10.1524); op-MV / dar rollup fast-path avg'yi Σsüre/Σsayı'dan,
        // p50/p95/p99'u aynı tDigest'ten servis eder.
        { name: 'rt', agg: stripStat, field: 'duration_ms' },
      ],
    }, ctl.signal)
      .then(r => {
        if (cancelled) return;
        setVolSeries({
          count: r.series.count ?? [],
          errors: r.series.errors ?? [],
          rt: r.series.rt ?? [],
          grid: gridFor(r.stepSeconds), win,
        });
      })
      .catch((e: unknown) => { if (!cancelled && !isCanceled(e)) setVolSeries(STRIP_FAILED); });
    return () => { cancelled = true; ctl.abort(); };
  }, [view, listRangeNs, filter, env, clusterScope, advFiltersEff, grouped, advGroupParam, batchScope, stripStat, retryNonce]); // 2026-12-18 retryNonce (Ara = yenile) // v0.10.655 advGroupParam // v0.10.484, v0.10.513 stripStat, v0.10.523 traceId; v0.10.1082 filter (Errors şeridi uygunluğu süre/services'i de okur)

  // v0.9.637 — anahtar önerisi YALNIZ boş sonuçta çekilir. CLAUDE.md
  // ES/CH maliyet disiplini: liste boyunca prefetch yok, poll yok —
  // boş kırılım nadir bir durum, o an bir kez sormak makul.
  const [attrSuggestion, setAttrSuggestion] = useState<AttrKeySuggestion | null>(null);
  useEffect(() => {
    setAttrSuggestion(null);
    if (view !== 'aggregate' || groupBy !== 'attr') return;
    const key = groupAttr.trim();
    if (!key || !agg || agg.length > 0) return;
    let cancelled = false;
    api.attributeKeys(attrWindow, 500)
      .then(res => {
        if (cancelled) return;
        setAttrSuggestion(suggestAttrKey(key, (res ?? []).map(r => r.key)));
      })
      .catch(() => { /* öneri saf ek fayda — sessizce vazgeç */ });
    return () => { cancelled = true; };
  }, [view, groupBy, groupAttr, agg, attrWindow]);

  // ── Aggregate fetch ──────────────────────────────────────────────────────
  const aggRangeNs = useMemo(() => timeRangeToNs(range), [range]);
  const thinnedNote = useThinnedNote('list', aggRangeNs.from); // trace inceltme
  useEffect(() => {
    if (view !== 'aggregate') return;
    if (hasAggRows()) {
      setAggRefreshing(true);
    } else {
      setAgg(undefined);
    }
    let cancelled = false; // v0.8.300 — stale-overwrite guard
    const { from, to } = aggRangeNs;
    const safeGroup = groupBy === 'attr' ? 'operation' : groupBy;
    const safeAttr  = groupBy === 'attr' ? groupAttr.trim() : '';
    api.tracesAggregate({
      groupBy: safeGroup, sort: aggSort, order: aggOrder, limit: 200, from, to,
      groupAttr: safeAttr || undefined,
      service: filter.service || undefined,
      search: effectiveTraceSearch(filter),
      hasError: filter.hasError || undefined,
      minMs: filter.minMs || undefined,
      maxMs: filter.maxMs || undefined,
      // Global Topbar env filter (v0.8.383).
      env: env || undefined,
      // v0.9.943 (B3) — toplu görünüm listeyle AYNI kapsamı okur; sekme
      // değiştirmek soruyu genişletemez.
      cluster: clusterScope || undefined,
      filterGroup: advGroupParam || undefined,
      filters: advGroupParam ? undefined : (advFiltersEff.length ? JSON.stringify(advFiltersEff) : undefined),
      having: debouncedHaving.length ? encodeHavingParam(debouncedHaving) : undefined,
    }).then(a => { if (!cancelled) { setAgg(aggRowsOf(a)); setAggErr(null); setAggRefreshing(false); } })
      // v0.9.858 (UX denetimi K6) — agg null HİÇBİR render dalına
      // girmiyordu: sorgu hatası BOŞ EKRAN demekti (spinner yok, mesaj yok).
      .catch(e => {
        if (cancelled) return;
        setAgg(null); setAggRefreshing(false);
        setAggErr(e instanceof Error ? e.message : String(e));
      });
    return () => { cancelled = true; };
  }, [view, aggRangeNs, groupBy, groupAttr, aggSort, aggOrder, debouncedHaving, filter, env, clusterScope, advFiltersEff, advGroupParam, retryNonce]);

  // apply commits the draft as the live filter (overrideService sidesteps the
  // picker auto-commit race).
  // v0.10.1423 — operasyon kutusuna yazılan TAM 32-hex trace id arama değil
  // atlayış: trace'e gider (eski Trace ID kutusunun işi; traceIdJump.ts).
  // 2026-12-18 (operator-reported: "every time I have to press Search") —
  // FAZ 3 karar 5 "B: hepsi Ara ile" GERİ ALINDI. Süzgeç satırındaki her
  // TAMAMLANMIŞ seçim (servis / operasyon seçimi ya da Enter, süre ön ayarı
  // ya da formun onayı, Yalnız hata / Yalnız kök, hızlı çip, "+ Süzgeç"
  // çipinin onayı, çip düzenleme / kaldırma / devre dışı, ×, Geri al, satır
  // ve sütun başlığı süzgeçleri) commitDraft ile taslağa yazılır VE aynı
  // olayda uygulanır: tek tur, net değişiklik yoksa istek yok. Yazılan metin
  // (operasyon arama metni, süre sayıları, çip değeri) açık parçanın yerel
  // durumunda kalır; Enter / onay / seçim olmadan taslağa bile girmez.
  // Taslak ref'i eşzamanlı güncellendiği için seçim hemen ardından gelen
  // uygulamada eski değeri değil seçilen değeri okur (auto-commit yarışı).
  // Ara / ⌘Enter / Ctrl+Enter: bekleyen varsa uygular, yoksa aynı sorguyu
  // yeniden koşar (yenile). Gruplu kipte çipler kurucuda anında uygulanır
  // (taslak yalnız temel alanlar için karşılaştırılır).
  // Uygulanmış durumun EN SON hâli: Geri al gibi önceki bir render'da
  // yakalanmış geri çağrılar da bayat `filter` ile karşılaştırıp istek
  // atlamasın (ya da aynı olaydaki ikinci uygulama çift yazmasın).
  const appliedRef = useRef({ filter, advFilters });
  useLayoutEffect(() => { appliedRef.current = { filter, advFilters }; }, [filter, advFilters]);
  // Ara'nın tek tıkta ikinci tur atmaması için: net uygulama sayacı ve
  // "bu olayda zaten uygulandı" işareti (bir sonraki görevde söner).
  const appliedSeqRef = useRef(0);
  const appliedThisTickRef = useRef(false);
  const applyDraft = (commit: boolean) => {
    const d = fdraftRef.current;
    const cur = appliedRef.current;
    const tid = traceIdJump(d.basic.search);
    // Bir çip ya da düğme seçimi, URL'den gelmiş (uygulanmış) 32-hex terimle
    // sayfadan atlamaz: atlayış yalnız yeni yazılan terimde ya da Ara'da.
    if (tid && (!commit || d.basic.search !== cur.filter.search)) { navigate(traceHref(tid, { pageRange: range })); return; }
    const nextFilters = appliedFilters(d);
    if (netEqual(d, cur.filter, grouped ? nextFilters : cur.advFilters)) {
      if (!commit) setRetryNonce(n => n + 1);
      return;
    }
    const nextBasic = { ...d.basic, requireServices: [...d.basic.requireServices] };
    appliedSeqRef.current += 1;
    appliedThisTickRef.current = true;
    window.setTimeout(() => { appliedThisTickRef.current = false; }, 0);
    appliedRef.current = { filter: nextBasic, advFilters: grouped ? cur.advFilters : nextFilters };
    setPage(0);
    setFilter(nextBasic);
    if (!grouped) setAdvFilters(nextFilters);
  };
  // Ara aynı olayda açık bir parçanın onayıyla birlikte gelebilir:
  //   · Ara tıkı: Radix Popover dışarı tıkı click'e erteler ve belgedeki
  //     dinleyicide onaylar (onClose('commit')) — Ara'nın onClick'inden SONRA;
  //   · ⌘Enter kutuda: kutu yazılanı ÖNCE uygular, olay sonra çubuğa çıkar.
  // Ara hemen koşsaydı ikisi tek tıkta iki tur atardı (eski sorguyu yenile +
  // yeni sorgu). Karar olayın sonuna ertelenir; aynı olayda (önce ya da
  // sonra) bir onay uygulandıysa Ara ayrıca yenilemez.
  const apply = () => {
    if (appliedThisTickRef.current) return;
    const seq = appliedSeqRef.current;
    window.setTimeout(() => { if (appliedSeqRef.current === seq) applyDraft(false); }, 0);
  };
  const commitDraft = (fn: (d: TracesFilterState) => TracesFilterState) => {
    updateDraft(fn);
    applyDraft(true);
  };
  const reset = () => {
    const empty: TracesBasic = { ...EMPTY_BASIC, requireServices: [] };
    setFilter(empty); setPage(0);
    setAdvFilters([]); setAdvGroup(null);
    updateDraft(() => fromApplied(empty, []));
  };
  // requireServices bandı (× / Tümünü temizle) anında; taslak da aynı listeyle
  // (yoksa Ara kaldırılan servisi geri yazardı).
  const setRequireServices = (list: string[]) => {
    setFilter(f => ({ ...f, requireServices: list }));
    updateDraft(d => patchBasic(d, { requireServices: list }));
  };
  // Bekleyen değişiklik: taslak uygulanmıştan NET olarak farklı.
  const draftChipsApplied = grouped ? appliedFilters(fdraft) : advFilters;
  const filterPending = !netEqual(fdraft, filter, draftChipsApplied);
  const filterMarks = pendingMarks(fdraft, filter, draftChipsApplied);
  // v0.9.878 (tutarlılık denetimi BT6) — aggregate tablosu paylaşılan
  // primitife, `serverSort` kipinde. Sıralama bir görüntüleme tercihi DEĞİL:
  // `sort` API'ye gidiyor ve backend LIMIT 200 ile en ağır grupları
  // döndürüyor, yani sıralama HANGİ 200 SATIRIN geldiğini belirliyor.
  // serverSort kipinde primitif satırları yeniden sıralamaz; sayfa yeni
  // sırayla re-fetch eder (Services'in v0.8.251 emsali).
  //
  // Kolon KÜMESİ groupBy'a bağlı (Service kolonu yalnız groupBy !== 'service'
  // iken var), bu yüzden memo. storageKey SABİT tutuldu: sıralama paylaşılan
  // bir link parametresi, groupBy'a göre adı değişirse link taşınamaz.
  // Genişlikler zaten columnLayoutSig ile korunuyor — Service kolonu gelip
  // gidince imza değişir ve bayat genişlikler DÜŞER (istenen davranış).
  // v0.10.945 (tablo standardı) — sortValue'lar dürüst erişimci: serverSort
  // kipinde primitif onları hiç çağırmaz (satırlar sunucu sırasında), yani
  // davranış aynı; `() => 0` yalnız "sıralanabilir" işaretiydi.
  const aggCols = useMemo<DataTableColumn<AggregateRow>[]>(() => [
    { id: 'name', label: groupLabel(groupBy, groupAttr, lang), sortValue: r => r.groupKey, naturalDir: 'asc', flex: true },
    // Service sıralanabilir DEĞİL (sunucu bu eksende sıralamıyor) — sortValue
    // yok, dolayısıyla başlık tıklanmaz. Eski elle <th>Service</th> ile aynı.
    ...(groupBy !== 'service'
      ? [{ id: 'service', label: tl('tracesP.group.service', lang), width: 170 } as DataTableColumn<AggregateRow>]
      : []),
    { id: 'count',     label: tl('tracesP.agg.traces', lang), sortValue: r => r.traceCount, numeric: true, width: 190 },
    { id: 'perMin',    label: tl('tracesP.agg.perMin', lang), sortValue: r => r.perMin,     numeric: true, width: 100, priority: 3 },
    { id: 'errorRate', label: tl('tracesP.agg.errPct', lang), sortValue: r => r.errorRate,  numeric: true, width: 100 },
    { id: 'avg',       label: tl('tracesP.agg.avg', lang), sortValue: r => r.avgMs,      numeric: true, width: 95, minWidth: 84, priority: 3 },
    { id: 'p50',       label: 'P50',     sortValue: r => r.p50Ms,      numeric: true, width: 95, minWidth: 84, priority: 3 },
    { id: 'p95',       label: 'P95',     sortValue: r => r.p95Ms,      numeric: true, width: 95, minWidth: 84 },
    { id: 'p99',       label: 'P99',     sortValue: r => r.p99Ms,      numeric: true, width: 95, minWidth: 84 },
    { id: 'max',       label: tl('tracesP.agg.max', lang), sortValue: r => r.maxMs,      numeric: true, width: 95, minWidth: 84, priority: 3 },
  ], [groupBy, groupAttr, lang]);

  // Eski link köprüsü: `?aggSort=p99&aggOrder=asc`. Önceliği `s_traces-agg`in
  // ALTINDA, localStorage'ın ÜSTÜNDE — paylaşılan linkin niyeti alıcının
  // kişisel varsayılanını yenmeli (primitifin resolveInitialSort sözleşmesi).
  // Yalnız İLK okuma anlamlı (useState başlatıcısı); searchParams her yazımda
  // değişiyor ve izlemek köprüyü canlı bir kanala çevirirdi.
  const [legacyAggSort] = useState(
    () => decodeLegacyAggSort(searchParams.get('aggSort'), searchParams.get('aggOrder')));

  const aggDt = useDataTable<AggregateRow>({
    storageKey: 'traces-agg',
    columns: aggCols,
    rows: agg ?? [],
    serverSort: true,
    initialSort: { id: aggSort, dir: aggOrder },
    urlSortFallback: legacyAggSort,
    onSortChange: s => {
      const id = toAggSort(s.id);
      // Tanınmayan id sunucuya gitmemeli (400). Primitif yalnız kendi
      // kolonlarını üretir, ama URL'den gelen çöp de bu yolu kullanıyor.
      if (!id) return;
      setAggSort(id);
      setAggOrder(s.dir);
    },
  });

  const traces = data?.traces ?? [];
  // v0.9.638 — tavanlı sayım, AYRI istek; sayfa değiştikçe DEĞİŞMEDİĞİ için
  // sayfalama turları 20sn önbelleğe biniyor. v0.10.654: her liste için
  // otomatik koşar (eskiden yalnız "Show total" tıklanınca).
  const [countRes, setCountRes] = useState<TraceCountResponse | null>(null);
  useEffect(() => {
    if (view !== 'list') { setCountRes(null); return; }
    const ctl = new AbortController();
    let cancelled = false;
    const { from, to } = listRangeNs;
    api.tracesCount({
      limit: 50, offset: 0, from, to,
      service: filter.service || undefined,
      // v0.10.520 (operatör, prod: "2.4M span diyor ama 5 trace getirdi,
      // 10,000+ demesine rağmen diğerleri gelmiyor") — arama sayıma
      // GİTMİYORDU: sayım servisin tüm evrenini (≥10k) sayıyor, liste
      // aramayla 5 trace buluyordu. Arama listeyle aynı evren; MV'yi
      // düşürdüğünde sunucu dürüstçe "sayılamıyor" der, liste bitmişse
      // kesin toplam listeden (aşağıda).
      search: effectiveTraceSearch(filter),
      minMs: filter.minMs || undefined,
      maxMs: filter.maxMs || undefined,
      hasError: filter.hasError || undefined,
      rootOnly: filter.rootOnly || undefined,
      env: env || undefined,
      // v0.9.943 (B3) — sayım listeyle AYNI evreni saymak ZORUNDA
      // (v0.9.638 sözleşmesi); cluster düşerse rozet listeden fazlasını
      // söyler.
      cluster: clusterScope || undefined,
      filterGroup: advGroupParam || undefined,
      filters: advGroupParam ? undefined : (advFiltersEff.length ? JSON.stringify(advFiltersEff) : undefined),
    }, ctl.signal)
      .then(r => { if (!cancelled) setCountRes(r); })
      .catch((e: unknown) => { if (!cancelled && !isCanceled(e)) setCountRes(null); });
    return () => { cancelled = true; ctl.abort(); };
  }, [view, listRangeNs, filter.service, filter.search, filter.minMs, filter.maxMs,
      filter.hasError, filter.rootOnly, env, clusterScope, advFiltersEff, advGroupParam]);
  // v0.9.1372 — sessiz geri dönüş. Koşul, aşağıdaki "no traces found" boş
  // durumunun GÖRÜNME koşuluyla aynı: liste görünümü, hata yok, veri geldi,
  // sıfır satır. Operatör o boşluğu görüp root kutusunu elle kaldıracaktı;
  // ürün onun yerine yapıyor ve sonucu gösteriyor — uyarı şeridi YOK
  // (operatör direktifi: "geri dönüş sessiz olsun").
  useEffect(() => {
    if (!shouldDropRootOnly({
      auto: rootOnlyAuto,
      rootOnly: filter.rootOnly,
      loaded: view === 'list' && !!data,
      errored: !!listErr,
      rowCount: traces.length,
    })) return;
    setRootOnlyAuto(false);
    setFilter(f => ({ ...f, rootOnly: false }));
    // Taslak da inmeli, yoksa kutu açık görünür ama sorgu kapalı koşar —
    // ekranın kendi hakkında yalan söylediği hâl.
    updateDraft(d => patchBasic(d, { rootOnly: false }));
  }, [rootOnlyAuto, filter.rootOnly, view, data, listErr, traces.length]);

  const hasMore = data?.hasMore ?? false;

  // Quick-filter chips narrow the CURRENT page client-side (instant).
  // v0.9.304 — istemci-taraflı hızlı kısayol şeridi kaldırıldı, yani
  // görüntülenen satırlar artık her zaman sunucunun döndürdükleri.
  const displayRows = traces;
  const visibleMax = useMemo(() => displayRows.reduce((m, t) => Math.max(m, t.durationMs), 0), [displayRows]);
  // v0.10.2525 — iş kodu kolonları (function_code / channel_code yazımları,
  // oracleFunctionOps anahtar listeleri) sözlük adıyla: "KOD · Ad". Sayfadaki
  // TEKİL kodlar tek toplu çözümde (businessCodes batcher, aynı sorgu anahtarı;
  // önbellekteki kod yeniden istenmez). Ad yalnız sunum: sıralama / süzgeç
  // değeri çıplak kod; ad yoksa ya da gelmediyse hücre bugünkü gibi.
  const pageBiz = useMemo(() => pageBusinessCodes(displayRows, extraCols), [displayRows, extraCols]);
  const fnNames = useBusinessCodeLabels('function', pageBiz.function);
  const chNames = useBusinessCodeLabels('channel', pageBiz.channel);
  const bizName = (col: string, v: string | undefined): string => {
    const kind = businessCodeKindOfKey(col);
    if (!kind || !v) return '';
    const i = pageBiz[kind].indexOf(v.trim());
    return i < 0 ? '' : (kind === 'function' ? fnNames : chNames)[i] ?? '';
  };
  // v0.10.1807 — tek servis süzgeci: sunucu rootName'e o servisin giriş span'ini yazar.
  const serviceScoped = !!filter.service && filter.requireServices.length === 0;

  // Header RED stats over the live filtered rows (the stat group right of the
  // Volume|Latency toggle). Replaces the deleted standalone RED panel — the
  // filtered Rate/Errors/Duration numbers ride here + in the table.
  // Header TOTAL/ERRORS/ERR RATE/<stat> AVG — derived from the TRUE-volume series
  // (whole window), so they describe the whole window, not the 50-row page. With ingest
  // sampling these are STORED spans (all errors, part of the successes): the labels say so.
  // v0.10.660 (operatör): süre istatistiği artık kovaların MAX'ı değil,
  // istek-ağırlıklı ortalaması (weightedStatAvg) — tek sıçrayan kova pencereyi tanımlamasın.
  // v0.10.1082 — Errors şeridinde birim sunucunun kipinden: 'span' → çipe uyan
  // hatalı span'ler, 'trace' → listenin trace'leri (başlangıç kovasında).
  const errStrip = volSeries?.errStrip;
  const volumeUnit = errStrip
    ? errorStripUnit(errStrip.mode)
    : volumeUnitFor(!!filter.service, batchScope);
  // v0.10.1101 — saf yardımcıya taşındı (stripHeaderStats, vitest'li): sayılar
  // şeridin KENDİ cevabından (Errors şeridinde error-histogram).
  const headerStats = useMemo(() => stripHeaderStats(volSeries), [volSeries]);
  // 2026-12-18 (operator-reported, prod) — a failed / unanswered strip was
  // drawn as "No traces in view" + zeros while the list had rows. Numbers
  // are shown only when the strip answered; otherwise "—" and a state note.
  const stripState = stripReadState(volSeries);
  const stripKnown = stripState === 'ok';

  // Errors şeridi listenin süzgecini aynen kullanır; metric-batch yolunda uygulanmayanlar yazılır.
  const stripNote = (() => {
    const un = stripKnown && !errStrip ? stripUnapplied(filter, batchScope) : [];
    return un.length ? tf('tracesP.heat.unapplied', lang, { list: un.map(u => tl(`tracesP.heat.un.${u}`, lang)).join(', ') }) : undefined;
  })();

  const openTrace = (t: TraceRow) => navigate(traceHref(t.traceId, { pageRange: range }));

  // v0.9.430 — TAM geri-yığını (audit kriteri 1): eski tek-slot
  // brushPrev yalnız İLK brush öncesini tutuyordu, ardışık zoom
  // adımları kayboluyordu. Artık N brush → N çift-tık LIFO geri sarar;
  // sayfalama her iki yönde sıfırlanır (hook onChange, v0.7.81 kuralı).
  // Isı haritası kutusu en az süreyi de verir (Süre süzgeci, tek tıkla kalkar); üst sınır asla yazılmaz.
  // Yeni alt sınırı karşılamayan eski üst sınır düşer, yoksa liste hep boş kalırdı.
  const applyBrush = (fromMs: number, toMs: number, minMs?: string) => {
    if (toMs - fromMs < 1) return;
    if (minMs) commitDraft(d => patchBasic(d, { minMs, ...(d.basic.maxMs && Number(d.basic.maxMs) <= Number(minMs) ? { maxMs: '' } : {}) }));
    handleZoom(fromMs / 1000, toMs / 1000);
  };
  // v0.10.813 — "veriye sığdır" düğmesi (v0.10.738) KALDIRILDI (operatör:
  // "böyle bir seçeneğe gerek yok; her trace gelsin"). Düğme, aday tavanı
  // hatasını (v0.10.812) maskeleyen bir geçici çareydi; sürükle-seçim ve
  // çift-tık geri aynen kalır. dataExtent yardımcısı volumeSeries'te durur.
  const clearBrush = handleZoomReset;

  const exportRangeNs = listRangeNs;

  // ── useDataTable: the shared sortable + resizable + j/k/Enter + "/" focus
  // primitive, rendered through VirtualTable. The list is SERVER-paged, so the
  // header sort drives the SERVER query (we sync dt.sort → sort/order below).
  // The local client sort by the same accessor is a no-op on already-server-
  // sorted rows, so the table never disagrees with the server order. Only the
  // server-sortable fixed columns get a sortValue; attribute columns resize but
  // don't sort (the backend doesn't sort by a projected attr). ──
  // v0.9.542 (operatör) — özel attribute kolonları TIME ile SERVICE
  // ARASINA giriyor, en sağa değil. Gerekçe: channel_code /
  // function_code operatörün satırı TANIMLAMAK için okuduğu alanlar
  // (hangi kanal, hangi işlem) — servis/operasyondan ÖNCE gelmeleri
  // okuma sırasına uyuyor. En sağda kaldıklarında yatay kaydırmanın
  // ardında kalıyorlardı.
  //
  // Sıra tek yerden değişiyor: hem başlık (DataTableHead) hem hücreler
  // (renderTraceCell) colIds üzerinden çiziliyor, yani ikisi ayrışamaz.
  // Genişlik/sıralama durumu id'ye bağlı olduğu için kalıcı ayarlar
  // (localStorage) bu değişiklikten etkilenmiyor.
  // v0.9.841 — sıra artık saf yardımcıda (operatör isteği 2026-08-09:
  // attr kolonları, satırı KİMLİKLEYEN Service/Operation'ın sağına).
  // v0.10.217 — Dynatrace düzeni: Name · Service · <attr kolonları> ·
  // Duration · Status · Spans · Start time (mockup onayı 2026-09-01;
  // attr'ların kimlik alanlarından hemen sonra durması korundu).
  // v0.10.220 — operatör: Start time EN SOLDA; kalan sıra aynen.
  // v0.10.1516 — kullanıcı sırası columnModel'den (aşağıda); BİLDİRİLEN
  // kolonlar varsayılan sırada kalır ki genişlik imzası (columnLayoutSig,
  // sıraya duyarlı) sürüklemede değişmesin — genişlikler sırayla birlikte
  // taşınır, sıfırlanmaz.
  // Hücreler renderRow'da `dt.visibleColumns` üzerinden çizilir (başlıkla aynı
  // kullanıcı sırası; v0.10.1511 huni başlıkla birlikte taşınır).
  const colIds = useMemo(() => traceColumnOrder(extraCols), [extraCols]);
  const colModel = {
    value: { v: 1 as const, order: colOrderIds, hidden: [], sig: 'traces-list' },
    onChange: (m: { order: string[] }) => applyColOrder(m.order),
  };
  const columns: DataTableColumn<TraceRow>[] = useMemo(() =>
    colIds.map(id => {
      const server = SERVER_SORTABLE[id];
      return {
        id,
        label: colLabel(id, lang),
        width: COL_W[id] ?? ATTR_W,
        headPx: HEAD_PX[id],
        ...(id === 'status' ? { minWidth: COL_W.status } : {}), // rozet sığdırmada kırpılmasın
        // v0.9.542 (operatör: "boşluklar güzel durmuyor, fit olsun") —
        // artan genişliği Operation emsin. table-layout:fixed artanı
        // aksi hâlde TÜM kolonlara serpiyor ve tablo dağılmış görünüyor
        // (v0.9.501 Trend kolonu sınıfı). Emici olarak Operation seçildi:
        // içerik olarak en uzun alan o ("INSERT db0p.TUK_TURUN_SEPET_
        // HEADER" gibi), yani fazladan piksel en çok orada işe yarıyor.
        flex: id === 'operation',
        // v0.10.723 (operatör onayı "A", 2026-09-13) — Start time sola
        // sabit: ek kolonlar (channel_code, function_code, function_id…)
        // tabloyu genişletip yatay kaydırınca zaman bağlamı kaybolmasın.
        // Yalnız Start time (Service'i de sabitlemek yatay alanın 280 px'ini
        // yerdi). Mekanizma /endpoints ile aynı: stickyLeft + kümülatif
        // left ofsetleri (lib/dataTable stickyLeftOffsets, CSS th/td.sticky-left).
        stickyLeft: id === 'time',
        numeric: id === 'spans',
        naturalDir: (id === 'service' || id === 'operation' ? 'asc' : 'desc') as SortOrder,
        sortValue: server ? sortAccessor(server) : undefined,
      };
    }), [colIds, lang]);

  const dt = useDataTable<TraceRow>({
    storageKey: 'traces-list',
    columns,
    rows: displayRows,
    initialSort: { id: sort, dir: order },
    // v0.10.831 — bu tablonun kabul ettiği sıralama kimlikleri; bayat bir
    // `?s_traces-list=<bilinmeyen>` artık sıralama durumu olamaz (opt-in:
    // kümeyi yalnız sunucunun ne kabul ettiğini bilen sayfa verir).
    sortIds: SERVER_SORTABLE_IDS,
    // v0.10.669 (operatör: "liste start time desc olsun") — trace gezgini için
    // "en yeni önce" bir tercih değil sayfanın anlamı: localStorage'daki eski
    // başlık tıklaması yeni ziyareti ezmesin. URL `s_traces-list` yine kazanır.
    persistSort: false,
    // v0.10.1516 — başlık sürükle-bırak (opt-in primitif bayrağı); Start time
    // stickyLeft olduğu için primitif onu sabit sayar.
    columnModel: colModel,
    reorderable: true,
    onOpen: (t) => openTrace(t),
    // v0.10.251 — sunucu demeti: j son satırda sonraki sayfa, k ilk satırda
    // önceki (onPageBoundary v0.9.1018 — bu sayfa hiç bağlamamıştı).
    server: { page, pageSize: 50, hasMore, onPage: setPage },
    // v0.9.1003 (etkileşim denetimi C3) — `searchRef` BİLEREK verilmiyor.
    // useDataTable, onOpen + searchRef birlikte geldiğinde İKİNCİ bir `/`
    // bindingi kaydediyor (DataTable.tsx:213) ve kısayol yığınının tepesi
    // "en son kaydolan" olduğu için sayfa mount'unda gelen o kayıt,
    // AppShell'de daha önce mount olan GlobalShortcuts'ı yeniyordu.
    // Sonuç: v0.9.951'in düzelttiği bug (yanlış kutu) hedefi değiştirerek
    // yaşıyordu — `/` servis picker'ına değil "Min ms" SAYI kutusuna
    // iniyordu ve ShortcutsHelp de "Focus filter" diye yanlış vaat
    // ediyordu. Bu satır geri gelirse ikisi de geri gelir; kapı
    // components/shortcutSearchTarget.test.ts.
  });
  // v0.10.723 — sola sabit kolonların kümülatif ofsetleri (görünür kolonlar +
  // resize'lı genişlikler; saf çekirdek, Endpoints ile aynı).
  const leftOffs = stickyLeftOffsets(dt.visibleColumns, { ...dt.colWidths, ...dt.fit?.widths }, ATTR_W);

  // ── v0.10.1511 — header column filters (Excel-style ▾; prod user request,
  // operator approval 2026-10-24). The popover writes into the EXISTING
  // filter model through the pure applyColFilter (pages/traces/colFilter.ts):
  // service / op / hasError / minMs / maxMs + the chip list (grouped mode:
  // the group's top-level leaves). No new URL params — the URL effect above
  // serialises the result, so chips and share links are the filter bar's own.
  // Filtre çubuğu FAZ 3 (mockup: "B'de sütun süzgeci de Ara'yı bekler") —
  // düz kipte durum ve eylem TASLAKTAN: başlıktaki etkin işaret ve değer
  // listesinin kapsamı bekleyen değişikliği de görür (açık soru 21). Gruplu
  // kipte bugünkü gibi anında (kurucu anında uygular).
  const colBasic = grouped ? filter : fdraft.basic;
  const colState: ColFilterState = {
    service: colBasic.service, op: colBasic.op, hasError: colBasic.hasError,
    minMs: colBasic.minMs, maxMs: colBasic.maxMs,
    filters: grouped ? (advGroup?.filters ?? []) : appliedFilters(fdraft),
  };
  const onColAction = (colId: string, a: ColFilterAction) => {
    const next = applyColFilter(colState, colId, a);
    const patch = { service: next.service, op: next.op, hasError: next.hasError, minMs: next.minMs, maxMs: next.maxMs };
    if (!grouped) { commitDraft(d => withEnabledFilters(patchBasic(d, patch), next.filters)); return; }
    setFilter(f => ({ ...f, ...patch }));
    updateDraft(d => patchBasic(d, patch));
    setAdvGroup(g => (g ? { ...g, filters: next.filters } : g));
    setPage(0);
  };
  // Excel semantics: a column's value list is scoped by every OTHER filter —
  // its own predicate is cleared first, so the operator can widen a pick.
  const colScope = (colId: string): ColumnFilterScope => {
    const sc = applyColFilter(colState, colId, { kind: 'clear' });
    const leaves = [...sc.filters, ...opChipFor(sc.op)];
    const groupParam = grouped && advGroup ? encodeFilterGroup({ ...advGroup, filters: sc.filters }) : '';
    return {
      from: listRangeNs.from, to: listRangeNs.to,
      service: sc.service || undefined,
      search: effectiveTraceSearch(colBasic),
      hasError: sc.hasError || undefined,
      minMs: sc.minMs || undefined,
      maxMs: sc.maxMs || undefined,
      env: env || undefined,
      cluster: clusterScope || undefined,
      filterGroup: groupParam || undefined,
      filters: groupParam ? undefined : (leaves.length ? JSON.stringify(leaves) : undefined),
    };
  };
  // A grouped OR builder can't take a top-level AND leaf without changing
  // its meaning — the chip-writing columns say so instead of guessing.
  const colChipBlocked = grouped && advGroup?.join === 'OR';
  const renderColHead = (c: { id: string; label: string }) => {
    if (!colFilterKind(c.id)) return c.label;
    const kind = colFilterKind(c.id);
    return (
      <span className="tcf-th">
        <span className="tcf-th-l">{c.label}</span>
        <ColumnFilter colId={c.id} label={c.label} status={colFilterStatus(colState, c.id)}
          scope={colScope(c.id)} onAction={a => onColAction(c.id, a)}
          chipBlocked={(kind === 'service' || kind === 'operation' || kind === 'attr') && colChipBlocked}
          durationMin={colBasic.minMs} durationMax={colBasic.maxMs} />
      </span>
    );
  };

  // Sync the shared table's sort → the SERVER query. The header click flips
  // dt.sort; we translate it into the server sort/order + reset the page. Guard
  // on a genuine difference so we don't loop with our own initialSort.
  // Yalnız başlık sıralaması değişince; o anki sort/order useEffectEvent'ten.
  const syncServerSort = useEffectEvent((id: string | null | undefined, dir: SortOrder) => {
    if (!id) return;
    const server = SERVER_SORTABLE[id];
    if (!server) return;
    if (server !== sort || dir !== order) {
      setSort(server);
      setOrder(dir);
      setPage(0);
    }
  });
  useEffect(() => { syncServerSort(dt.sort.id, dt.sort.dir); }, [dt.sort.id, dt.sort.dir]);

  // v0.10.967 — tablo standardı T12 (dilim 5, P-1): liste ve toplu görünüm
  // tablolarının yükleniyor / hata / boş hâlleri tablonun İÇİNDE, başlık
  // kalır. Koşullar ve sıra eskisiyle aynı: `data`/`agg` undefined yalnız
  // İLK yüklemede (yenilemede satırlar solgun kalır), hata anında ikisi de
  // null'a iner (bayat satır hatanın üstünde kalmaz). Eski kutuların
  // CTA'ları `detail` yuvasında: "↻ Retry" (aynı nonce),
  // TracesEmptyDetail teşhisleri (Aggregate düğmesi, system stats ve teşhis
  // linkleri), anahtar önerisi düğmesi. Boş liste "eşleşme yok" DEĞİL:
  // süzgeçsiz evrenin dolu olduğunu bilmiyoruz; ayrımı teşhis satırı yapar.
  const retry = () => setRetryNonce(n => n + 1);
  const listState: NonNullable<VirtualTableProps<TraceRow>['state']> =
    data === undefined ? { kind: 'loading', skeletonRows: 10 }
    : data === null || listErr ? {
      kind: 'error',
      error: listErr,
      onRetry: retry,
    }
    : {
      kind: 'empty',
      message: tl(data.partial ? 'trc.partial.label' : data.narrowedFromNs ? 'trc.list.emptyNarrowed' : 'trc.list.empty', lang),
      detail: data.partial ? ( // v0.10.2466 — boş kısmi sonuç: "bulunamadı" değil, süre sınırı
        <TracesPartialNote partial={data.partial} lang={lang} busy={refreshing}
          onLongWait={() => setLongWaitSig(baseListSig)} />
      ) : (
        <TracesEmptyDetail service={filter.service} search={filter.search} range={range} onSwitchView={() => setView('aggregate')}
          explainHref={explainHref ?? undefined}
          matchingSpans={data?.emptyDiag?.matchingSpans}
          matchingCapped={data?.emptyDiag?.matchingCapped}
          serviceSpans={data?.emptyDiag?.serviceSpans}
          promotedDiag={data?.emptyDiag}
          identity={data?.identity}
          narrowedFromNs={data?.narrowedFromNs} />
      ),
    };
  const aggState: Omit<DataTableStateProps<AggregateRow>, 'dt'> =
    agg === undefined ? {
      kind: 'loading',
      message: tl('trc.agg.loading', lang),
    }
    : agg === null ? {
      kind: 'error',
      // v0.10.1505 — başlık hatanın sınıfını söyler (zaman aşımı / bellek / geçersiz / genel).
      message: aggErrorHeadline(aggErr, lang),
      onRetry: retry,
      error: aggErr,
    }
    : attrSuggestion ? {
      kind: 'empty',
      message: tl('trc.agg.noGroups', lang),
      detail: (
        <>
          {/* v0.9.637 — yanlış yazılmış anahtar SESSİZCE boş tablo
              veriyordu: "bu attribute yok" ile "yazımı yanlış" ayırt
              edilemiyordu. Sorgu harf DUYARLI kalıyor (bilinçli, bkz.
              lib/attrKeySuggest.ts); açıklanan yalnız boşluk. */}
          <b>{groupAttr}</b>{tl('trc.agg.attrMissing', lang)}{' '}
          {tl(attrSuggestion.reason === 'case' ? 'trc.agg.sugCase' : 'trc.agg.sugNear', lang)}{' '}
          <Button
            variant="ghost"
            size="xs"
            onClick={() => setGroupAttr(attrSuggestion.key)}
          >{attrSuggestion.key}</Button>
          {' '}{tl('trc.agg.caseSensitive', lang)}
        </>
      ),
    }
    : {
      kind: 'empty',
      message: tl('trc.agg.emptyFull', lang),
    };

  // v0.9.304 (operatör) — "Errors N / Slow >1s / servis pill'leri" şeridi
  // kalktı, Reset + CSV "Save current view" satırına taşınmıştı.
  // v0.10.1524 (operatör, 2026-10-24: "'Saved: (none yet…) + Save current view'
  // satırı kalksın, gereksiz yer alıyor") — o satır da kalktı: kayıtlı
  // görünümler /logs'taki gibi tek "Saved ▾" menü düğmesi (SavedViewsBar
  // variant="compact", v0.10.1498; liste, 1-9 kısayolları, ＋ Save current
  // view…, ● modified aynı çekirdekten) ve Reset + CSV ile birlikte grafik
  // başlığının SAĞ ucunda. Grafik başlığı olmayan görünümlerde (Aggregated /
  // Shapes) aynı küme filtre şeridinin sonunda — her yetenek ≤ 1 tık
  // (Traces.savedViewsReach.test.tsx).
  // Liste şablonu FAZ 4 — Saved ▾ ListPage `saved` yuvasında, Reset + CSV `actions`
  // yuvasında: üç görünümde de filtre satırının sağ kümesi (grafik başlığından indi).
  const savedNode = <SavedViewsBar page="traces" variant="compact" size="sm" />;
  const pageActions = (
    <>
      <TraceAlertButton search={{
        service: filter.service, services: filter.requireServices, operation: filter.op, search: filter.search,
        minMs: filter.minMs, maxMs: filter.maxMs, onlyErrors: filter.hasError, rootOnly: filter.rootOnly, env, cluster: clusterScope,
        // Gruplu süzgeç varken sunucuya düz çipler gitmez.
        ...(advGroupParam ? { advanced: tl('alertsP.t.orGroup', lang) } : { filters: advFilters }),
      }} />
      <Button variant="outline" size="xs" onClick={reset}>{tl('tracesP.reset', lang)}</Button>
      <a className="sec trl-csv"
      href={`/api/traces/export.csv?${(() => {
        const { from, to } = exportRangeNs;
        const p = new URLSearchParams();
        p.set('from', String(from)); p.set('to', String(to));
        if (filter.service)  p.set('service',  filter.service);
        if (filter.search)   p.set('search',   filter.search);
        if (filter.minMs)    p.set('minMs',    filter.minMs);
        if (filter.maxMs)    p.set('maxMs',    filter.maxMs);
        if (filter.hasError) p.set('hasError', 'true');
        if (filter.rootOnly) p.set('rootOnly', 'true');
        if (env) p.set('env', env); // v0.8.383 — export matches the on-screen env filter
        if (clusterScope) p.set('cluster', clusterScope); // v0.9.943 (B3) — aynı gerekçe
        if (filter.requireServices.length) p.set('services', filter.requireServices.join(','));
        if (advFilters.length) p.set('filters', JSON.stringify(advFilters));
        if (extraCols.length)  p.set('extraAttrs', extraCols.join(','));
        if (sort)  p.set('sort', sort);
        if (order) p.set('order', order);
        return p.toString();
      })()}`}
      download title={tl('tracesP.csvTip', lang)}>
        {/* i18n-exempt: file format name */}
        ⬇ CSV
      </a>
    </>
  );

  // Liste şablonu FAZ 4 (audit §5.1) — grafik kartı ListPage `header` yuvasında: filtre
  // satırının ÜSTÜNDE, bugünkü sıra (yalnız Traces görünümünde).
  const chart = view === 'list' && (() => {
    const span = scatterSpan(displayRows);
    const pageSpan = span && scatterTimeLabels(span.from, span.to);
    const vizToggle = (
      <>
        {/* v0.10.724 — katla/aç; şerit başlığının en solunda. */}
        {/* Traces shadcn S4 — ui/IconButton → shadcn Button + coremetry Tooltip
            (tek tip focus-visible halkası); 24 px, glif kabuğu aynı. */}
        <Tooltip>
          <TooltipTrigger asChild>
            <Button variant="ghost" size="icon-xs" aria-label={tl(stripCollapsed ? 'trc.strip.expandAria' : 'trc.strip.collapseAria', lang)}
              aria-expanded={!stripCollapsed} onClick={toggleStrip}>
              <span className="btn-icon-glyph" aria-hidden="true"><span aria-hidden="true">{stripCollapsed ? '▸' : '▾'}</span></span>
            </Button>
          </TooltipTrigger>
          <TooltipContent>{tl(stripCollapsed ? 'trc.strip.showTip' : 'trc.strip.collapseTip', lang)}</TooltipContent>
        </Tooltip>
        <SegmentedControl aria-label={tl('trc.strip.vizAria', lang)} value={viz} onChange={setViz} options={[
          { value: 'volume', label: tl('tracesP.viz.volume', lang) }, { value: 'latency', label: tl('tracesP.viz.latency', lang) },
          { value: 'heatmap', label: tl('tracesP.viz.heatmap', lang) },
        ]} />
        {zoomDepth > 0 && (
          <Button variant="outline" size="xs" onClick={clearBrush}
            title={tl('tracesP.zoomBackTip', lang)}>
            {tl('tracesP.zoomBack', lang)}{zoomDepth > 1 ? ` (${zoomDepth})` : ''}
          </Button>
        )}
      </>
    );
    // RED stat group — mono, right-aligned, over the filtered rows.
    const withNote = (tip: string) => (stripNote ? `${tip} ${stripNote}` : tip);
    const errTip = withNote(errStrip ? errorStripHint(errStrip.mode, errStrip.capped, errStrip.scopeOnly, lang)
      : tl(volumeUnit === 'spans' ? 'trc.strip.errTipSpans' : 'trc.strip.errTip', lang));
    const vizStats = (
      <>
        {/* v0.10.268 — giriş span'ı sayımı: servisli pencerede trace, servissiz istek. */}
        {/* v0.10.1101 — Errors şeridinde başlık giriş span'i SAYMAZ; ipucu şeridin kendi tanımı. */}
        <HeaderStat label={tl(`trc.strip.unit.${volumeUnit}`, lang)} value={stripKnown ? compact(headerStats.total, lang) : '—'}
          title={withNote(errStrip ? errorStripHint(errStrip.mode, errStrip.capped, errStrip.scopeOnly, lang)
            : volumeUnit === 'spans' ? volumeHint(volumeUnit, lang) : tl('trc.strip.totalTip', lang))} />
        {/* v0.9.222 — scope spelled out. This counts error SPANS
            across the whole window; the "Errors N" quick-chip below
            counts error TRACES on the loaded page. Both were right
            and both said "Errors", so 12.4k sitting a few hundred
            pixels above 3 read as a broken number. */}
        <HeaderStat label={tl(`trc.strip.err.${volumeUnit}`, lang)} value={stripKnown ? compact(headerStats.err, lang) : '—'}
          mark={headerStats.err > 0} title={errTip} />
        <HeaderStat label={tl('tracesP.strip.errRate', lang)} value={stripKnown ? percent(headerStats.errRate, lang, { from: 'pct', digits: 2 }) : '—'} tone={headerStats.errRate > 0 ? 'err' : undefined} title={errTip} />
        <HeaderStat label={tl(`trc.strip.rt.${stripStat}`, lang)} value={headerStats.rtAvg ? durationText(headerStats.rtAvg, lang) : '—'}
          title={withNote(tf('trc.strip.rtTip', lang, { stat: stripStat }))} />
      </>
    );
    return data === undefined ? (
      // v0.9.301 — the skeleton must match the real card, or the
      // table jumps on every load. Tracks the persisted height
      // (.trl-strip--skel 187px; katlı 40px — v0.10.486/513/724).
      <div className={stripCollapsed ? 'trl-strip trl-strip--skel is-collapsed' : 'trl-strip trl-strip--skel'}>
        <Spinner />
      </div>
    ) : viz === 'volume' ? ( // i18n-exempt: JSX ternary, not text
      // slimmer + recedes — it's the brush/overview "tool", not the
      // headline chart; the RED strip below carries the filtered numbers.
      <VolumeChart count={volSeries?.count ?? null} errors={volSeries?.errors ?? null} latency={volSeries?.rt ?? null}
        stat={stripStat} grid={volSeries?.grid}
        // v0.10.268 — Dynatrace ölçeği (mockup A: 200 px).
        // v0.10.486 (operatör: "histogram biraz daha shrink edilebilir") — kompakt 170 → 130.
        // v0.10.513 — shrink/expand kaldırıldı; tek yükseklik.
        // v0.10.1082 — "hata başka span'de" cümlesi yalnız DOĞRU olduğunda:
        // metric-batch yolu (span düzeyi) + liste dolu. Errors şeridi listeyle
        // aynı kümeyi saydığı için orada boş şerit = boş liste.
        height={130} unit={volumeUnit} emptyNote={stripStateNote(stripState, lang) ?? volumeEmptyNote(volumeUnit, filter.hasError, traces.length > 0, !!errStrip, lang)}
        hint={errStrip ? errorStripHint(errStrip.mode, errStrip.capped, errStrip.scopeOnly, lang) : undefined} onBrush={applyBrush} onZoomReset={clearBrush}
        collapsed={stripCollapsed} note={stripNote ?? (errStrip?.capped ? tl('trc.vol.hint.capped', lang).trim() : undefined)}
        xRange={volSeries?.win} cut={!!errStrip?.capped}
        header={vizToggle}
        headerRight={<>{vizStats}
          {/* v0.10.513 (operatör: "seçilebilir olsun, çok yer kaplamasın,
              expand yerinde") — yanıt-süresi istatistiği seçici, eski
              expand düğmesinin yerinde; `.segmented.sg-sm` yoğun rung. */}
          <SegmentedControl size="sm" aria-label={tl('trc.strip.statAria', lang)} value={stripStat} onChange={setStripStat}
            title={tl('trc.strip.statTip', lang)}
            options={STRIP_STATS.map(st => ({ value: st, label: st }))} />
        </>} />
    ) : (
      <div className="trl-strip trl-strip--lat">
        <div className="trl-lat-head">
          {vizToggle}
          {viz === 'heatmap' && <HelpTip text={tl('tracesP.heat.full', lang)} />}
          {/* Noktalar yalnız bu sayfanın satırları: kaç trace, hangi aralık. */}
          {viz === 'latency' && pageSpan && <span className="trl-lat-legend">
            {tf('tracesP.legend.page', lang, { n: count(displayRows.length, lang), from: pageSpan[0], to: pageSpan[2] })}
          </span>}
          <span className="trl-lat-right">
            {vizStats}
          </span>
        </div>
        {!stripCollapsed && viz === 'heatmap' && (
          <Suspense fallback={<Spinner />}>
            <TracesHeatmap basic={filter} chips={advFilters} env={env || undefined} cluster={clusterScope || undefined} grouped={grouped}
              range={listRangeNs} onOpenTrace={id => navigate(traceHref(id, { pageRange: range }))} onBrush={applyBrush} />
          </Suspense>
        )}
        {!stripCollapsed && viz === 'latency' && <>
          <LatencyScatter rows={displayRows} onOpen={openTrace} onBrush={applyBrush} onZoomReset={clearBrush} />
          {/* Lejant ısı haritasındaki gibi grafiğin altında: başlık tek satır kalır. Renkler
              LatencyScatter noktalarıyla aynı ton: ok nötr (--text3), hata kırmızı. */}
          <div className="hm-legend">
            <span>{tl('tracesP.legend.hint', lang)}</span>
            <span className="trl-lat-legend">
              <span className="trl-dot" /> {tl('tracesP.legend.ok', lang)}
              <span className="trl-dot is-err" /> {tl('tracesP.legend.err', lang)}
            </span>
          </div>
        </>}
      </div>
    );
  })();

  // Liste şablonu FAZ 4 — "N total · sorted by" + dürüstlük rozetleri Pager'ın `extras`
  // yuvasından ListPage `resultInfo` yuvasına (tablo üstü sol); koşul Pager'la aynı.
  const resultInfo = view === 'list' && data && traces.length > 0 && (
    <>
      {/* 2026-12-18 — trace + span sayısı (dallar ve metin TraceCountLine'da). */}
      <TraceCountLine countRes={countRes} rows={traces} page={page} hasMore={hasMore} lang={lang} />
      {/* v0.10.522 (operatör: "steps rows göremedim") — teşhis linki
          yalnız boş sonuçta vardı; dolu listede de admin'e (aynı
          lastListParams, yeni sekme). */}
      {explainHref && (
        <>{' · '}<a href={explainHref} target="_blank" rel="noreferrer"
          title={tl('trc.explainTip', lang)}>{tl('trc.explain', lang)}</a></>
      )}
      {' · '}{tl('trc.sortedBy', lang)} <b>{sortWord(sort, lang)}</b> {sortWord(order, lang)}
      {/* v0.10.124 — MV boşluğu: ham yoldan okundu, dürüstçe söyle. */}
      {data?.mvGap && (
        <span className="trl-mvgap"
          title={tl('trc.mvGapTip', lang)}>
          {tl('trc.mvGap', lang)}
        </span>
      )}
      {/* v0.8.369 — Dynatrace-style honesty hint: non-time
          sorts rank within the newest-N slice, not the
          whole window. */}
      {/* v0.9.297 — the backend could not afford the window
          the operator picked and halved it. Loud, not a
          footnote: these rows answer a DIFFERENT question. */}
      {data?.partial ? (
        <TracesPartialNote partial={data.partial} lang={lang} busy={refreshing}
          onLongWait={() => setLongWaitSig(baseListSig)} />
      ) : null}
      {data?.narrowedFromNs ? (
        <span className="badge b-err trl-ml6"
          title={tl('trc.narrowedTip', lang)}>
          {tf('trc.narrowed', lang, { from: tsLong(data.narrowedFromNs) })}
        </span>
      ) : null}
      {/* v0.10.342 — kimlik-önce arama tuttu: liste o trace'ler. */}
      {data?.identity?.hits ? (
        <span className="badge b-info trl-ident"
          title={tf('trc.ident.tip', lang, { key: data.identity.matchedKey ?? '?', search: filter.search, hits: count(data.identity.hits, lang), cap: data.identity.bounded ? tl('trc.ident.cap', lang) : '', keys: data.identity.keys.join(', ') })}>
          {tl('trc.ident.label', lang)}{data.identity.matchedKey ?? '?'}{data.identity.traceId ? '' : ` (${count(data.identity.hits, lang)})`}
          {data.identity.anchorMs ? tf('trc.ident.anchor', lang, { t: tsLong(data.identity.anchorMs * 1e6) }) : ''}
          {/* v0.10.753 — trace id: pencere trace zamanına çıpalandı (1 saat varsayılanı değil). */}
          {data.identity.traceId && data.identity.windowFromNs ? tf('trc.ident.win', lang, { from: tsLong(data.identity.windowFromNs), to: tsLong(data.identity.windowToNs ?? data.identity.windowFromNs) }) : ''}
        </span>
      ) : null}
      {data?.rankedWithinRecent ? (
        <span title={sort === 'time'
          /* v0.10.265 — servisli + filtreli liste en yeni N trace içinde süzülür.
             v0.10.812 — Errors'ta N artık EŞLEŞEN hatalı trace'ler üzerinde (aday = hatalı + çip). */
          ? tf(filter.service ? 'trc.rankedTimeSvc' : 'trc.rankedTimeWin', lang, { n: count(data.rankedWithinRecent, lang) })
          : tf('trc.rankedOther', lang, { sort: sortWord(sort, lang), n: count(data.rankedWithinRecent, lang) })}
          className="trl-ranked">
          {tf('trc.ranked', lang, { n: count(data.rankedWithinRecent, lang) })}
        </span>
      ) : null}
    </>
  );

  return (
    <>
      {/* v0.9.430 — Topbar seçimi out-of-band: hook yığını kendisi
          geçersizleştirir, elle temizlik gerekmez. */}
      <Topbar title={tn('nav.traces')} context={{ ctx: ctxForBar, envApplies: true, hidden: TRACES_CONTEXT_HIDDEN }} />
      {/* v0.10.1423 (operatör: "Sağ üst köşedeki trace ID / function ID
          kısmına gerek yok artık. Search'ten zaten aranabiliyor.") — sağ
          üstteki Trace ID kutusu kalktı; operasyon kutusu trace id'ye atlar,
          function_id gibi kimlikleri arar (pages/traces/traceIdJump.ts). */}
      {/* Liste şablonu FAZ 4 (audit §5.1) — TracesFilterRow coremetry/ListPage'i çizer
          (kabuk + filtre çubuğu FAZ 3, Logs emsali). header = grafik kartı (Volume /
          Latency, v0.9.246 panel-başlığı deseni; çubuğun üstünde), saved = Saved ▾,
          actions = Reset · ⬇ CSV, primaryAction = ● uygulanmadı · Ara, resultInfo =
          sayım + sıralama + rozetler, viewOptions = görünüm anahtarı + Aggregated
          alanları (anında — karar 5) + Sütunlar (N) ▾. Gövde = bantlar, gruplu kurucu,
          üç görünümün tablosu. */}
      <TracesFilterRow draft={fdraft} marks={filterMarks} pending={filterPending} onDraft={commitDraft} onApply={apply}
          onTraceJump={id => navigate(traceHref(id, { pageRange: range }))} grouped={grouped} rootDefLabel={rootDefLabel}
          attrWindow={attrWindow} rangeNs={listRangeNs}
          header={chart} saved={savedNode} actions={pageActions} resultInfo={thinnedNote ? <>{resultInfo}{resultInfo && <span> · </span>}<span>{thinnedNote}</span></> : resultInfo}
          viewOptions={<>
              <SegmentedControl aria-label={tl('trc.viewAria', lang)} value={view} onChange={setView} options={[
                { value: 'list', label: tl('nav.traces', lang) },
                { value: 'aggregate', label: tl('tracesP.view.agg', lang) },
                { value: 'shapes', label: tl('tracesP.view.shapes', lang), title: tl('tracesP.view.shapesTip', lang) },
              ]} />
              {view === 'aggregate' && (
                <>
                  <span className="trl-groupby-l">{tl('tracesP.groupBy', lang)}</span>
                  <select value={groupBy} onChange={e => setGroupBy(e.target.value as GroupBy)}>
                    {GROUP_OPTIONS.map(o => <option key={o.value} value={o.value}>{tl(o.label, lang)}</option>)}
                  </select>
                  {/* v0.9.933 (UX denetimi Ö14) — anahtar kutusu artık KEŞİF
                      yapıyor. Çıplak bir <input>tü: operatör tam da "hangi
                      attribute'a göre gruplasam?" diye sorarken anahtarı
                      ezberden yazmak zorundaydı, oysa aynı sayfadaki
                      FilterBuilder yirmi satır ötede o listeyi zaten çekiyordu.
                      Yanlış yazımın bedeli sessiz: sorgu koşuyor, boş dönüyor
                      ve aşağıdaki "bu pencerede hiçbir span'de yok" cümlesi
                      "böyle veri yok" diye okunuyor, "adı farklı" diye değil.
                      Liste sunucuda 500'e kapalı — eager katalog değil. */}
                  {groupBy === 'attr' && (
                    <Combobox value={groupAttr} onChange={setGroupAttr}
                      options={attrKeys} status={attrKeysFailed ? 'error' : undefined}
                      placeholder={tl('tracesP.attrKeyPh', lang)} width={200} />
                  )}
                  {/* v0.8.453 (B2-c) — genel HAVING: grup metriği eşiği.
                      Post-aggregate (MV fast-path hızını korur); koşullar
                      AND'lenir, URL'de ?having= taşınır. */}
                  {having.map((h, i) => (
                    <span key={i} className="trl-having">
                      <span className="trl-having-l">
                        {i === 0 ? 'HAVING' : 'AND'}
                      </span>
                      <select value={h.metric} className="trl-fs12"
                        onChange={e => setHaving(p => p.map((x, j) =>
                          j === i ? { ...x, metric: e.target.value as HavingMetric } : x))}>
                        {HAVING_METRICS.map(m => <option key={m.value} value={m.value}>{m.label}</option>)}
                      </select>
                      <select value={h.op} className="trl-fs12 trl-w52"
                        onChange={e => setHaving(p => p.map((x, j) =>
                          j === i ? { ...x, op: e.target.value as HavingOp } : x))}>
                        {HAVING_OPS.map(o => <option key={o} value={o}>{o}</option>)}
                      </select>
                      <input type="number" value={Number.isFinite(h.value) ? h.value : 0}
                        onChange={e => setHaving(p => p.map((x, j) =>
                          j === i ? { ...x, value: Number(e.target.value) } : x))}
                        className="trl-fs12 trl-w76" />
                      <Button variant="outline" size="xs" aria-label={tl('trc.having.removeAria', lang)}
                        onClick={() => setHaving(p => p.filter((_, j) => j !== i))}>✕</Button>
                    </span>
                  ))}
                  {having.length < 8 && (
                    <Button variant="outline" size="xs"
                      title={tl('trc.having.addTip', lang)}
                      onClick={() => setHaving(p => [...p, { metric: 'errorRate', op: '>', value: 1 }])}>
                      {having.length === 0 ? '＋ Having' : '＋'}
                    </Button>
                  )}
                </>
              )}
              {view === 'list' && (
                // Filtre çubuğu FAZ 3 — tek "Sütunlar (N) ▾": sıra, eklenen sütunu
                // kaldırma (×), "+ Sütun" ve K8s sütunları menüde; eski araç satırı
                // (.trl-coltools: düğmeler + sütun çipleri) buraya taşındı.
                <TracesColumnPicker order={colOrderIds} labelOf={id => colLabel(id, lang)} count={extraCols.length}
                  onChange={applyColOrder}
                  onRemove={id => setExtraCols(extraCols.filter(x => x !== id))}>
                  <div className="trl-colmenu-add">
                    <ColumnManager inline cols={extraCols}
                      onAdd={k => { if (!extraCols.includes(k) && extraCols.length < MAX_TRACE_EXTRA_COLS) setExtraCols([...extraCols, k]); }} />
                    {/* v0.10.143 (DETAY SAYFALARI adım 6) — Kubernetes kolon seti tek tıkla;
                        yalnız entity katmanı açıkken (hücreler entity sayfalarına link olur). */}
                    {k8sOn && canAddK8sColumns(extraCols) && (
                      <Button type="button" variant="ghost" size="xs" title={tl('trc.k8sColsTip', lang)}
                        onClick={() => setExtraCols(withK8sColumns(extraCols))}>{tl('tracesP.k8sCols', lang)}</Button>
                    )}
                  </div>
                </TracesColumnPicker>
              )}
          </>}>
        {/* requireServices banner. */}
        {filter.requireServices.length > 0 && (
          <div className="trl-require">
            <span className="trl-require-l">{tl('tracesP.require', lang)}</span>
            {filter.requireServices.map((s) => (
              <Chip key={s} className="mono" removeLabel={tf('tracesP.requireRemove', lang, { svc: s })}
                onRemove={() => setRequireServices(filter.requireServices.filter(x => x !== s))}>
                {s}
              </Chip>
            ))}
            <Button variant="outline" size="xs" onClick={() => setRequireServices([])} className="trl-push">
              {tl('tracesP.clearAll', lang)}
            </Button>
          </div>
        )}

        {/* Advanced filters — flat chip row by default; the operator can switch
            to the grouped AND/OR builder for (A OR B) AND C queries (gap-2).
            flat→grouped seeds the group's top-level leaves from the current
            chips; grouped→flat flattens them back (OR / nested structure has no
            flat representation). v0.8.x. */}
          <div className="row gap-2 trl-flatten-row">
            {/* v0.10.659 (operatör: "Group and/or'a gerek yok, filtre zaten yapıyor")
                — gruplu kurucuya GİRİŞ düğmesi kaldırıldı; tek satır filtre çubuğu
                AND/OR'u alıyor. Gruplu kip yalnız URL/kayıtlı görünümden
                (?filterGroup=) gelir ve düz çiplere dönülebilir. */}
            {grouped && (
              <Button variant="ghost" size="xs"
                title={tl('tracesP.flattenTip', lang)}
                onClick={() => {
                  const flat = (advGroup?.filters ?? []).filter(f => f.k && f.k.trim());
                  setAdvFilters(flat);
                  setAdvGroup(null);
                  // Düz çiplere dönüş anında (bugünkü gibi); taslak da aynı çiplerle.
                  updateDraft(d => ({ ...d, chips: flat.map(expr => ({ expr })) }));
                }}>
                {tl('tracesP.flatten', lang)}
              </Button>
            )}
          </div>
          {/* Filtre çubuğu FAZ 3 — düz kipte çipler çubuğun İÇİNDE (TracesFilterRow);
              gruplu kip (?filterGroup=) bugünkü gibi kurucuyla, anında. */}
          {grouped && (
            <FilterGroupBuilder value={advGroup ?? { join: 'AND', filters: [] }}
              onChange={setAdvGroup}
              suggestedValues={FILTER_SUGGESTED_VALUES} />
          )}

        {/* v0.10.967 — tablo standardı T12 (dilim 5): liste görünümünde tablo
            (başlık + sütun araç çubuğu) HER durumda; iskelet / hata / boş
            teşhis satırı tablonun içinde (listState). Terfi bandı, Pager ve
            sayı etiketleri eskisi gibi yalnız satır varken. */}
        {/* v0.10.1336 — data-tour="traces-table": rehberli tur adım 4 (ilk satır, yedek: tablo). */}
        {view === 'list' && (
          <div data-tour="traces-table" className={'soft-wait trl-busy' + (filterPending ? ' trl-stale' : '')}
            aria-busy={refreshing || data === undefined}>
            {(refreshing || data === undefined) && <TracesBusyChip lang={lang} />}
            {/* Filtre çubuğu FAZ 3 (B) — sonuç UYGULANMIŞ süzgeçlere göre; bekleyen değişiklik bandı. */}
            {filterPending && <div className="trl-stale-band" role="status">{tl('tracesP.stale', lang)}</div>}
            {/* v0.10.339 — Operator-reported: terfi kolonu uyuşmazlığı. Bu
                satırlar dizi yolundan geldi (sunucu kolonun yalan söylediğini
                ölçtü ve haritayı askıya aldı); host = onarım hedefi. */}
            {data && traces.length > 0 && data.emptyDiag?.promotedFallback && (
              <div className="trl-promoted">
                <b>{tl('trc.promoted.head', lang)}</b> {(data.emptyDiag.promotedKeys ?? []).join(', ')}{tl('trc.promoted.a', lang)}{' '}
                {(data.emptyDiag.promotedHosts ?? []).map(h => `${h.host}: ${count(h.arr, lang)}`).join(' · ')}{tl('trc.promoted.b', lang)}
              </div>
            )}
              {/* v0.9.645 — operatör-bildirimli: "traceleri iframe içinde gibi
                aşağıya çekmek yerine farklı bir çözüm olabilir mi?"

                560px'lik tavan, SUNUCU TARAFINDA 50 satıra sayfalanmış bir
                listeyi ~15 satırlık bir kutuya sıkıştırıyordu: 35 satır iç
                kaydırma çubuğunun ardında kalıyor ve sayfa iki ayrı dikey
                eksen taşıyordu. Operatörün kendi kuralı bunu yasaklıyor
                ("iç çerçeve yok"), ve uygulamadaki tek ihlal burasıydı —
                diğer 20+ tablo 10.000 satıra kadar content-visibility ile
                iç çerçevesiz idare ediyor.

                Tavan kalktı, yükseklik İÇERİĞE eşit: dikey kaydırma
                çubuğu kaybolur (kaydıracak bir şey yok), sayfa tek eksene
                döner. Sanallaştırma makinesi yerinde kalıyor — 50 satırda
                hiçbir şeyi pencerelemiyor ama diğer çağıranlar (Inbox,
                Incidents) onu kullanmaya devam ediyor.

                YATAY kaydırma tabloda KALIYOR: sayfaya taşımak, geniş
                tabloda #content'i yana kaydırır. */}
            {/* v0.10.216 (operatör-bildirimli: "trace'e orta tuşla basınca
                yeni sekmede açılsın; frame içinde olmasın, sayfaya entegre
                olsun") — SATIR = LİNK. Her hücre aynı /trace href'ini taşıyan
                bir <Link className="row-link">; orta tık / ⌘-tık / sağ tık
                "yeni sekmede aç" tarayıcının kendi davranışı, JS'te navigate
                yok (eski `td onClick → navigate` DOM'a <a> basmadığı için
                orta tık ölüydü). ▸ ön-izleme kolonu ve satır-altı
                MiniWaterfall kutusu — v0.9.645'in "iç çerçeve yok" ilkesinin
                yarım kalan yarısı — silindi; sol tık tam-sayfa /trace'e gider.
                Klavye yolu aynen: j/k + Enter → useDataTable onOpen
                (openTrace). K8s entity hücreleri KENDİ linklerini taşır —
                <a> içinde <a> geçersiz HTML, o hücreler satır linkine
                sarılmaz (ownLink). */}
            {/* v0.10.722 → v0.10.726 (operatör, test ortamı ekran görüntüsü,
                2026-09-13): 722 kutuyu sayfanın tek kaydırıcısı yapmıştı
                (chart + filtreler sabit); 6 satır sığdı, operatör "Dynatrace
                gibi olmamış — Dynatrace'te tüm sayfa sağdan kayar, listeye
                inersin" dedi. Sayfa-kaydırma modeline dönüldü (v0.9.645 +
                v0.9.1078 aynen) ama iki çubuğun kökü de gitti: v0.9.645'in
                "yükseklik = içerik" FORMÜLÜ (44 + n×36) gerçek satır/başlık
                yüksekliğiyle uyuşmuyor ve iç kaydırma üretiyordu; artık
                height='auto' — kutu içerik kadar, dikeyde hiç kaydırmaz,
                #content tek kaydırıcı. Yatay kaydırma kutuda. Sayfa/sıralama
                değişince liste başa gelir (scrollResetKey). */}
            <VirtualTable<TraceRow>
              dt={dt}
              state={listState}
              height="auto"
              scrollResetKey={`${page}|${sort}|${order}`}
              rowHeight={ROW_H}
              renderHeadLabel={renderColHead}
              getRowKey={(t) => t.traceId}
              renderRow={(t) => {
                const href = traceHref(t.traceId, { pageRange: range });
                return (
                  <Fragment>
                    {dt.visibleColumns.map(({ id }) => {
                      // v0.10.330 — K8s hücreleri artık düz metin (kendi <a>'sı yok) → satır
                      // linkine diğer hücreler gibi sarılır; ölü hücre kalmaz (her hücre
                      // satır linkli; sabit "kendi linki yok" dalı React Compiler için söküldü).
                      const cell = renderTraceCell(id, t, visibleMax, k8sOn, filter.op, serviceScoped, lang, bizName(id, t.extras?.[id]));
                      // v0.10.723 — sola sabit hücre: sınıf + kümülatif left (Endpoints deseni).
                      const stickyL = leftOffs[id];
                      // Filtre çubuğu FAZ 3 — sonuç satırından ekleme: hücre "+" menüsü
                      // (= / ≠) TASLAĞA yazar, Ara ile uygulanır. Gruplu kipte yok.
                      const cf = grouped ? null : cellFilter(id, t, fdraft);
                      return (
                        <td key={id} className={(stickyL !== undefined ? 'row-cell sticky-left' : 'row-cell') + (cf ? ' cellf-host' : '') + (id === 'spans' ? ' num' : '')}
                          // v0.10.922 (sade palet adım 1) — hatalı satırın kırmızı zemin
                          // tonu SÖKÜLDÜ: aynı gerçeği STATUS'taki ERROR rozeti zaten
                          // söylüyor (bir gerçek = bir sinyal). Sabit hücrenin opak
                          // zemini globals.css td.sticky-left (--bg1) kuralından gelir.
                          style={{ left: stickyL }}>
                          <Link to={href} state={{ from: loc.pathname + loc.search }} className={id === 'operation' ? 'row-link row-link--name' : 'row-link'}>{cell}</Link>
                          {cf && (
                            <CellFilterMenu header={`${cf.key}: ${cf.value}`} ariaLabel={tf('trc.rowf.menu', lang, { v: cf.value })}
                              items={[...cf.actions.map((a, ai) => ({
                                key: `${ai}`,
                                label: a.kind === 'merge' ? tl('trc.rowf.merge', lang)
                                  : id === 'status' ? tl('trc.rowf.errOnly', lang)
                                  : a.kind === 'basic' && a.op !== '=' ? `${a.op === '>=' ? '≥' : '≤'} ${durationText(Number(a.op === '>=' ? a.patch.minMs : a.patch.maxMs), lang)}`
                                  : `${a.kind === 'exclude' ? '≠' : '='} ${cf.value}`,
                                meta: a.kind === 'merge' ? `${opShort('in', lang)}: ${a.values.join(', ')}` : a.kind === 'exclude' ? opShort(a.op, lang) : a.kind === 'chip' ? cf.key : undefined,
                                onSelect: () => commitDraft(d => applyRowAction(d, a)),
                              })), ...(id === 'status' ? [] : [{
                                key: 'copy', label: tl('trc.rowf.copy', lang), separated: true,
                                onSelect: () => { void copyToClipboard(cf.value).then(ok => { if (ok) toast.success(tl('fb.undo.copied', lang)); }); },
                              }])]} />
                          )}
                          {/* v0.10.2116 (operatör kararı 2026-11-13) — satır-içi kiosk ⧉
                              düğmesi KALDIRILDI; kiosk girişi yalnız trace detayında
                              (Trace.tsx kimlik menüsü). */}
                        </td>
                      );
                    })}
                  </Fragment>
                );
              }}
            />
            {/* v0.9.638 — total Pager'a GEÇMİYOR. Pager lastPage/atEnd'i
                total'dan türetiyor; tavanlı bir sayı verirsek operatörü
                listenin ULAŞAMAYACAĞI sayfalara yollar (aşama-1 kimlik
                bütçesi 5.000-6.000). Gezinme hasMore üzerinde kalıyor;
                sayı yalnız bir etiket. */}
            {/* v0.9.645 — Pager sayfanın dibine yapışıyor (uzun listede
                "Next" ekran dışında kalıyordu) ve sayı hem KESİN hem
                sunulabilir tavanın içindeyse "Last" çiziliyor.
                Gerekçe + sınır: lib/traceReach.ts */}
            {/* v0.9.1014 — count="skip": Pager'a total GEÇMİYOR (yukarıdaki
                v0.9.638 gerekçesi). Sayı bir ETİKET olarak (FAZ 4: Pager
                `extras`'tan ListPage `resultInfo`'ya, tablo üstü sol)
                yaşıyor ve tavanlı olduğunda "+" ile öyle olduğunu söylüyor;
                gezinme hasMore + lastReachablePage üzerinde. Artık bu bir
                yorum değil, tipin kendisi: 'skip' `total`ı YASAKLIYOR. */}
            {data && traces.length > 0 && (
              <Pager mode="offset" count="skip"
                page={page} pageSize={50} hasMore={hasMore} onPage={setPage}
                lastReachablePage={lastReachablePage(countRes?.value, countRes?.atLeast ?? false, 50)}
                onEnd={() => {
                  // v0.10.711 — kesin son sayfa sunulamıyorsa (sayım 10.000+
                  // tavanlı ya da 6.000 id bütçesi ötesinde) listenin sonu =
                  // ters sıranın ilk sayfası. Sıra DataTable üzerinden de
                  // çevriliyor ki başlık okları ve `s_traces-list` senkron kalsın.
                  //
                  // v0.10.827 (operatör-bildirimli: "Last'a basınca gösterge
                  // hâlâ 1 diyor") — hedef sıra artık SAF ve tip düzeyinde
                  // SortColumn (lib/traceReach.ts reverseEndSort). Öncesinde
                  // `dt.sort.id ?? 'startTime'` yazılıyordu ve 'startTime' bir
                  // kolon kimliği DEĞİL: aşağıdaki sunucu-sırası efekti onu
                  // SERVER_SORTABLE'da bulamayıp sessizce dönüyor, `order` hiç
                  // değişmiyor, etiket "Page" kalıyordu. Ayrıca `order`/`sort`
                  // burada DOĞRUDAN yazılıyor — göstergenin okuduğu kaynak
                  // tıkla aynı turda değişsin, bir efektin erken-dönüşüne
                  // asılı kalmasın.
                  const next = reverseEndSort(sort, order);
                  dt.setSort(next);
                  setSort(next.id);
                  setOrder(next.dir);
                  setPage(0);
                }}
                endLabel={tl(order === 'desc' ? 'trc.pager.last' : 'trc.pager.first', lang)}
                // v0.10.727 (operator-reported) — ters sırada girdideki sayı
                // SONDAN sayılır; "Page 1" listenin başı sanılıyordu.
                // v0.10.831 (operator-reported, İKİNCİ kez) — etiket yetmedi:
                // kutu yine "1" yazıyordu. Ters kipte Pager artık kutuyu hiç
                // çizmiyor, konumu yazıyor ("Son sayfa" / "Sondan 2.").
                //
                // Koşul v0.10.727'den DAR: yalnız DOĞAL EKSEN dönünce. Bu
                // sayfanın doğal sırası zaman/desc; süreye ya da ada göre ARTAN
                // sıralamanın "sondan N." diye bir anlamı yok. Sadece `order`a
                // bakmak, operatör Service'e A→Z tıkladığında 1. sayfaya "Son
                // sayfa" dedirtir ve numara kutusunu kaldırırdı — etiket eklemek
                // zararsızdı (727), kutuyu KALDIRMAK olurdu (inceleme bulgusu).
                reverse={order === 'asc' && sort === 'time'}
                // Metin SIRA-NÖTR: ters kip artan sıralamanın her türünde
                // (zaman, süre, ad…) geçerli — "en eski önce" yalnız zamana
                // göre sıralarken doğru olurdu.
                reverseTitle={tl('trc.pager.reverseTip', lang)}
                endTitle={tl(order === 'desc' ? 'trc.pager.endTip' : 'trc.pager.startTip', lang)} />
            )}
          </div>
        )}

        {/* Aggregate view. v0.10.967 — tablo HER durumda; yükleniyor / hata /
            boş (anahtar önerisi düğmesiyle) tablonun içinde (aggState). */}
        {view === 'aggregate' && (
          <div className={'soft-wait trl-busy' + (filterPending ? ' trl-stale' : '')} aria-busy={aggRefreshing || agg === undefined}>
          {(aggRefreshing || agg === undefined) && <TracesBusyChip lang={lang} />}
          {filterPending && <div className="trl-stale-band" role="status">{tl('tracesP.stale', lang)}</div>}
          <AggregateTable agg={agg ?? []} groupBy={groupBy} dt={aggDt} state={aggState}
            onDrill={(a) => {
              // Filtre çubuğu FAZ 3 — anında (bugünkü gibi); uygulanmış durum ve taslak birlikte.
              if (groupBy === 'service') { setFilter({ ...filter, service: a.groupKey }); updateDraft(d => patchBasic(d, { service: a.groupKey })); }
              else if (groupBy === 'operation') { setFilter({ ...filter, search: a.groupKey, service: a.groupExtra ?? filter.service }); updateDraft(d => patchBasic(d, { search: a.groupKey, service: a.groupExtra ?? d.basic.service })); }
              else {
                // v0.9.856 (UX denetimi K11) — attribute grubunda tıklanan
                // DEĞER düşüyordu: yalnız servis taşınıyor, liste o servisin
                // TÜM trace'lerini gösteriyordu. Satır sayısı grup sayısıyla
                // tutmuyor, kullanıcı "X100'ün trace'leri bunlar" sanıyordu —
                // sessizce GENİŞLEYEN soru. Değer artık FilterBuilder çipine
                // dönüşüyor: URL'de görünür, kaldırılabilir, paylaşılabilir.
                if (groupBy === 'attr') {
                  if (grouped) setAdvGroup(g => (g ? { ...g, filters: upsertAttrFilter(g.filters, groupAttr, a.groupKey) } : g));
                  else {
                    setAdvFilters(f => upsertAttrFilter(f, groupAttr, a.groupKey));
                    updateDraft(d => withEnabledFilters(d, upsertAttrFilter(appliedFilters(d), groupAttr, a.groupKey)));
                  }
                }
                if (a.groupExtra) { setFilter({ ...filter, service: a.groupExtra }); updateDraft(d => patchBasic(d, { service: a.groupExtra! })); }
              }
              setView('list'); setPage(0);
            }} />
          </div>
        )}

        {/* Shapes view. */}
        {view === 'shapes' && <ShapesView range={range} service={filter.service || undefined} />}
      </TracesFilterRow>
    </>
  );
}

// Per-column cell content for a trace row. k8s: v0.10.143 — entity katmanı
// açıkken Kubernetes kolonları entity sayfalarına link (traceK8sLinks).
// op (v0.10.752) — seçili operasyon; Name hücresi onu yazar (opPick.ts).
// bizName (v0.10.2525) — iş kodu kolonunda sözlük adı ('' = yok).
function renderTraceCell(id: string, t: TraceRow, visibleMax: number, k8s = false, op = '', serviceScoped = false, lang: Lang = 'tr', bizName = '') {
  if (k8s && isTraceK8sCol(id)) {
    const v = t.extras?.[id] ?? '';
    if (!v) return <span className="mono trl-c3">—</span>;
    // v0.10.330 (operatör, prod): "pod ismi / cluster seçilebilir olmasına
    // gerek yok; çok satır olduğu için sayfada taşıyor". v0.10.143'ün
    // entity-sayfası çipi (a.sec: kutu + 5×14 px dolgu + 13 px) hücreyi
    // iki-üç satıra sarıp tabloyu taşırıyordu. Artık DÜZ tek satır metin,
    // taşan kısım üç nokta, tam değer title'da; entity pivotu trace
    // sayfasında ve satır linkinde duruyor (v0.10.2233: yol çipleri span
    // detayında, POST /api/entity/paths).
    return <span className="mono cell-ellipsis" style={{ color: 'var(--text2)' }} title={v}>{v}</span>;
  }
  switch (id) {
    case 'time':      return <span className="mono" title={tsDateTime(t.startTime)}>{tsCompact(t.startTime)}</span>;
    case 'service':   return <SvcBadge name={t.serviceName} />;
    // v0.10.658 (operatör): diğer hücrelerle AYNI yazı tipi (.mono 12 px) — sınıfsız span orantılı yazıyla büyük görünüyordu.
    case 'operation': return <span className="mono cell-ellipsis" title={opCellTitle(op, opDisplayName(t.rootName, t.rootRoute), serviceScoped, lang)}>{opCellText(op, opDisplayName(t.rootName, t.rootRoute))}</span>;
    case 'duration':  return <DurationBar ms={t.durationMs} err={t.hasError} max={visibleMax} />;
    case 'spans':     return <>{t.spanCount}</>;
    // v0.10.218 (D3) — hata rozetinin yanında hatalı span SAYISI (Dynatrace
    // düzeni); alan yoksa (0 ya da eski önbellek yanıtı) yalnız rozet.
    // v0.10.922 (sade palet adım 1) — K5: sağlıklı satır NÖTR; her satırdaki
    // yeşil "OK" rozeti kalktı, hücre görsel olarak boş (sapma olmayan satır
    // sinyal taşımaz). Kelime ekran okuyucuya kalır (sr-only).
    case 'status':    return t.hasError
      ? <><span className="badge b-err" title={t.errorSpans ? tf(t.errorSpans === 1 ? 'traceD.errSpan' : 'traceD.errSpans', lang, { n: t.errorSpans }) : undefined}>ERROR</span>{t.errorSpans ? <span className="cell-hint">{t.errorSpans} span</span> : null}</> // i18n-exempt: OTel status code (ERROR/OK)
      : <span className="sr-only">OK</span>;
    default: {
      // Attribute-column values render at the SAME size as every other cell
      // (v0.9.243 — operator-reported: channel_code / function_code looked
      // smaller than OPERATION). `.mono` and `table` are both 12px; the old
      // inline fontSize:11 was the only thing making these cells odd.
      // v0.10.1519 — http.status_code: durumsuz span (0 / boş) "—" + ipucu.
      const c = httpStatusCell(id, t.extras?.[id], lang);
      // v0.10.2525 — iş kodu: ad kodun SAĞINA eklenir (BusinessCode görünümü);
      // kod yerinde kalır, hücre genişliği kolonun (taşan üç nokta).
      if (bizName && !c.missing) {
        return (
          <span className="mono trl-c2" title={`${c.text} · ${bizName}`} data-business-code-cell="">
            {c.text}<span className="trl-c3" data-business-code-name="">{` · ${bizName}`}</span>
          </span>
        );
      }
      return <span className={c.missing ? 'mono trl-c3' : 'mono trl-c2'} title={c.title}>{c.text}</span>;
    }
  }
}

// v0.9.878 — AggHeader SİLİNDİ. Elle basılan sıralanabilir başlık artık
// DataTableHead'in işi; bırakılsaydı iki başlık anatomisi ve iki ok glifi
// yan yana yaşardı (bu dalganın kapatmaya çalıştığı şeyin ta kendisi).

function AggregateTable({ agg, groupBy, dt, onDrill, state }: {
  agg: AggregateRow[]; groupBy: GroupBy;
  // v0.9.878 — sıralama durumu artık primitifte; sayfa `dt`yi kuruyor
  // (serverSort kipi) ve buraya veriyor. aggSort/aggOrder/onSort propları
  // düştü: üçü de dt.sort ve dt.toggleSort'un kopyasıydı.
  dt: DataTable<AggregateRow>;
  onDrill: (a: AggregateRow) => void;
  // v0.10.967 — tablo standardı T12 (P6, VirtualTable `state` emsali): grup
  // yokken tablonun İÇİNDE çizilecek durum (sayfanın aggState'i).
  state: Omit<DataTableStateProps<AggregateRow>, 'dt'>;
}) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const lang = useLang(); // v0.10.2317 — durumsuz grup ipucu arayüz dilinde
  return (
    <>
      <div className="table-wrap">
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...state} /> : dt.sortedRows.map(a => {
              const drillable = a.withRawAvailable ?? a.traceCount;
              const missingRaw = a.traceCount - drillable;
              return (
                <tr key={`${a.groupKey}|${a.groupExtra}`} {...rowActivation(() => onDrill(a))}>
                  {/* v0.10.1519 — HTTP status grubunda '0' = durumsuz span'ler: "—" + ipucu (drill yine = 0). */}
                  {groupBy === 'http_status'
                    ? (() => { const l = httpStatusGroupLabel(a.groupKey, lang); return <td title={l.title}><b>{l.text}</b></td>; })()
                    : <td><b>{a.groupKey || '—'}</b></td>}
                  {groupBy !== 'service' && <td><SvcBadge name={a.groupExtra ?? ''} /></td>}
                  <td className="num">
                    {compact(a.traceCount, lang)}
                    {missingRaw > 0 && (
                      <span className="badge b-warn trl-drill"
                        title={tf('tracesP.agg.drillTip', lang, { n: compact(drillable, lang), total: compact(a.traceCount, lang) })}>
                        {tf('tracesP.agg.drillable', lang, { n: compact(drillable, lang) })}
                      </span>
                    )}
                  </td>
                  <td className="num" title={tl('tracesP.agg.perMinTip', lang)}>{fmtPerMin(a.perMin, lang)}</td>
                  <td className="num"><ErrRate pct={a.errorRate}>{percent(a.errorRate, lang, { from: 'pct', digits: 2 })}</ErrRate></td>
                  <td className="num">{durationText(a.avgMs, lang)}</td>
                  <td className="num">{durationText(a.p50Ms, lang)}</td>
                  <td className="num">{durationText(a.p95Ms, lang)}</td>
                  <td className="num">{durationText(a.p99Ms, lang)}</td>
                  <td className="num">{durationText(a.maxMs, lang)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {/* v0.10.967 — sayı satırı satırlardan türer: yalnız grup varken. */}
      {agg.length > 0 && (
        <div className="trl-aggfoot">
          {tf('tracesP.agg.footGroups', lang, { n: agg.length })} <b className="trl-ca2">{sortWord(groupBy, lang)}</b> {tl('tracesP.agg.footSorted', lang)} <b>{sortWord(dt.sort.id ?? 'count', lang)}</b> {sortWord(dt.sort.dir, lang)} {tl('tracesP.agg.footClick', lang)}
        </div>
      )}
    </>
  );
}

// Sıra / gruplama kimliğinin gösterimi; katalogda yoksa (p95, http_route…) kimlik aynen.
function sortWord(id: string, lang: Lang): string {
  const key = `trc.sort.${id}`;
  const w = tl(key, lang);
  return w === key ? id : w;
}

function groupLabel(g: GroupBy, attr: string, lang: Lang): string {
  if (g === 'attr') return attr ? tf('tracesP.group.attrNamed', lang, { attr }) : tl('tracesP.group.attr', lang);
  const key = GROUP_OPTIONS.find(o => o.value === g)?.label;
  return key ? tl(key, lang) : tl('tracesP.group.fallback', lang);
}

function fmtPerMin(n: number, lang: Lang): string {
  const u = tl('ui.m.perMin', lang);
  if (!n || n < 0) return `0${u}`;
  return `${n >= 1000 ? compact(n, lang) : fixed(n, n >= 10 ? 0 : 2, lang)}${u}`;
}

// v0.10.1218 — Traces URL'i mount başına bir kez okuyor; sayfa açıkken gelen
// dış değişim (saved view, derin link, geri/ileri) eski state'le eziliyordu.
// Sahip olunan paramların imzası key'e katılır; kendi yazımımız bildirilir
// ve remount etmez (exploreRouteKey deseni, lib/urlRemountKey.ts).
// range/env/cluster/s_* canlı okunuyor — imzada YOK.
const TRACES_OWNED_PARAMS = [
  'view', 'viz', 'rt', 'sort', 'order', 'page', 'groupBy', 'groupAttr', 'aggSort', 'aggOrder',
  'having', 'service', 'search', 'op', 'minMs', 'maxMs', 'hasError', 'rootOnly',
  'services', 'filters', 'filterGroup', 'cols',
] as const;

export default function TracesPage() {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const { search } = useLocation();
  // Ref yerine state: render'da okunuyor. İç sayfa onSelfWrite'ı navigate'ten
  // hemen önce aynı effect'te çağırır → konum güncellemesiyle aynı yığında
  // işlenir (ref'in "bir sonraki render görür" sözleşmesinin aynısı).
  const [selfWriteSig, setSelfWriteSig] = useState<string | null>(null);
  const onSelfWrite = useCallback((next: string) => {
    setSelfWriteSig(ownedParamSig(next, TRACES_OWNED_PARAMS));
  }, []);
  // Önceki render'ın anahtar durumu (React'in "önceki prop'u sakla" kalıbı:
  // render sırasında koşullu setState, ref değil).
  const sig = ownedParamSig(search, TRACES_OWNED_PARAMS);
  const [keyState, setKeyState] = useState<UrlKeyState>(() => nextUrlRemountKey(null, sig, null));
  let key = keyState;
  if (keyState.sig !== sig) {
    key = nextUrlRemountKey(keyState, sig, selfWriteSig);
    setKeyState(key);
  }
  // v0.10.1423 — eski Trace ID kutusunun `?traceId=` derin bağlantısı BİR KEZ
  // okunur: 32-hex → /trace?id=…, başka kimlik → `?search=`; param düşer
  // (replace — geri tuşu bu ara durağa dönmez). İç sayfa onu hiç görmez.
  const legacy = legacyTraceIdRedirect(search);
  if (legacy) return <Navigate to={legacy} replace />;
  return (
    <Suspense fallback={<Spinner />}>
      <TracesPageInner key={key.key} onSelfWrite={onSelfWrite} />
    </Suspense>
  );
}

// TracesEmptyDetail — distinguishes "aged out of raw spans (MV still has it)"
// from "search matched nothing" so the operator gets the right next step.
// v0.10.967 — tablo standardı T12 (dilim 5, P-1): eskiden tablonun YERİNE
// çizilen bir <Empty> kutusuydu; artık liste tablosunun boş satırının
// `detail` yuvası. Başlık ("No traces found" / "…shortened window") sayfada
// Türkçe `message`; teşhis metni, "Switch to Aggregate view" düğmesi,
// system stats ve teşhis (explain) linkleri AYNEN burada. Yuva yalnız boş
// satır çizilirken bağlanır, yani MV sayım isteği eskisi gibi yalnız boş
// sonuçta koşar. Düğmeyi değiştiren her girdi (servis / pencere) listeyi
// yeniden çekip satırı 'loading'e döndürür — yuva bağlıyken düğme kalkmaz,
// `detailKey` gerekmez.
function TracesEmptyDetail({ service, search, range, onSwitchView, narrowedFromNs, explainHref, matchingSpans, matchingCapped, serviceSpans, promotedDiag, identity }: {
  service: string; search: string; range: TimeRange; onSwitchView: () => void;
  // v0.10.339 — terfi kolonu probu (host başına kolon/dizi sayımı) — boş kaldıysa da göster.
  promotedDiag?: TracesResponse['emptyDiag'];
  // v0.10.342 — kimlik-önce arama denendiyse (tek parçalı terim) sonucu.
  identity?: TracesResponse['identity'];
  // v0.10.307 — arka uç pencereyi daralttıysa (kaynak bütçesi) "yok" değil "bakılamadı".
  narrowedFromNs?: number;
  // v0.10.328 — admin: aynı sorgunun ?explain=1 çıktısı (yol + SQL + süre) yeni sekmede.
  explainHref?: string;
  // v0.10.329 — sunucu öz-teşhisi: aynı filtreyle eşleşen span sayısı (boş listede).
  matchingSpans?: number;
  // v0.10.852 — sayım tavana çarptı (trace-düzeyi, 10.000): "≥" ile dürüst göster.
  matchingCapped?: boolean;
  // v0.10.530 — servisin YÜKLEMSİZ ham span sayısı; "TTL" ile "yüklem"i ayırır.
  serviceSpans?: number;
}) {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const lang = useLang();
  const [mvSpans, setMvSpans] = useState<number | null | undefined>(undefined);
  const rangeNs = useMemo(() => timeRangeToNs(range), [range]);
  useEffect(() => {
    if (!service) { setMvSpans(null); return; }
    let cancelled = false;
    api.servicesPage(rangeNs, { name: service, limit: 1 })
      .then(d => {
        if (cancelled) return;
        const hit = (d?.services ?? []).find(s => s.name === service);
        setMvSpans(hit ? hit.spanCount : 0);
      })
      .catch(() => { if (!cancelled) setMvSpans(null); });
    return () => { cancelled = true; };
  }, [service, rangeNs]);
  // v0.10.530 — Operator-reported (prod, 1h): "TTL'i aştı" denildi, oysa
  // pencere saklama içindeydi ve arama metni span'lerde geçmiyordu. Karar
  // saf (pages/traces/emptyReason.ts): ham sayım ayırır, yoksa iddia yok.
  const reason = tracesEmptyReason({ narrowed: !!narrowedFromNs, service, search, mvSpans, serviceSpans });
  return (
    <>
      <div className="trl-empty">
        {reason === 'narrowed' ? (
          <>
            {/* v0.10.307 — Operator-reported: "3 saat seçince no traces". Sorgu kaynak
                sınırına takılınca arka uç pencereyi kısaltır; bu boş sonuç "yok" değil
                "bakılamadı"dır ve öyle söylenir. */}
            {tl('tracesP.empty.narrowedA', lang)} <b>{tsLong(narrowedFromNs!)}</b>{tl('tracesP.empty.narrowedB', lang)}{/* 'narrowed' yalnız narrowedFromNs doluyken döner (emptyReason.ts) */}
            {tl('tracesP.empty.narrowedC', lang)} <b>{tl('tracesP.empty.not', lang)}</b>{tl('tracesP.empty.narrowedD', lang)}
          </>
        ) : reason === 'predicate' ? ( // i18n-exempt: JSX ternary, not text
          <>
            <b>{count(mvSpans!, lang)}</b>{tl('tracesP.empty.recordedFor', lang)}<code>{service}</code>{tl('tracesP.empty.predB', lang)}<b>{count(serviceSpans!, lang)}</b>{tl('tracesP.empty.predC', lang)}<span className="mono">{search}</span>{tl('tracesP.empty.predD', lang)}
          </>
        ) : reason === 'aged' ? ( // i18n-exempt: JSX ternary, not text
          <>
            <b className="trl-cwarn">{count(mvSpans!, lang)}</b>{tl('tracesP.empty.recordedFor', lang)}<code>{service}</code>{tl('tracesP.empty.agedB', lang)}<b>{tl('tracesP.empty.none', lang)}</b>{tl('tracesP.empty.agedC', lang)}{' '}
            <Button variant="outline" size="xs" onClick={onSwitchView} className="trl-ml4">{tl('tracesP.empty.toAgg', lang)}</Button>
          </>
        ) : reason === 'unmeasured' ? ( // i18n-exempt: JSX ternary, not text
          <>
            <b className="trl-cwarn">{count(mvSpans!, lang)}</b>{tl('tracesP.empty.recordedFor', lang)}<code>{service}</code>{tl('tracesP.empty.unmeasuredB', lang)}{' '}
            <Button variant="outline" size="xs" onClick={onSwitchView} className="trl-ml4">{tl('tracesP.empty.toAgg', lang)}</Button>
          </>
        ) : (
          <>{tl('tracesP.empty.default', lang)} <Link to="/system/stats" className="trl-ca2">{tl('tracesP.empty.sysStats', lang)}</Link>.</>
        )}
      </div>
      {identity?.traceId && (
        <div className="trl-diag">
          {/* v0.10.753 kimlik çıpası; v0.10.1423 — 32-hex terim artık `search`te. */}
          {traceIdIdentityText(identity, search, ns => tsLong(ns), lang)}
        </div>
      )}
      {identity && !identity.traceId && (
        <div className="trl-diag">
          {tl('trc.idq.a', lang)}<span className="mono">{search}</span>{tl('trc.idq.b', lang)}{identity.keys.join(', ') || '—'}:{' '}
          {identity.error
            ? <span className="trl-cerr">{tl('trc.idq.err', lang)}{identity.error}</span>
            : identity.hits > 0 ? `${identity.hits} trace (${identity.matchedKey})` : tl('trc.idq.none', lang)}.
          {(identity.skipped?.length ?? 0) > 0 && <>{tl('trc.idq.skipped', lang)}{identity.skipped!.join(', ')}.</>}
          {identity.anchorMs
            ? <>{tl('trc.idq.anchorA', lang)}<b>{tsLong(identity.anchorMs * 1e6)}</b>{tl('trc.idq.anchorB', lang)}</>
            : <>{tl('trc.idq.noAnchor', lang)}</>}
        </div>
      )}
      {promotedDiag?.promotedKeys && (
        <div className="trl-diag">
          {tl('trc.probe.a', lang)}{promotedDiag.promotedKeys.join(', ')}):{' '}
          {promotedDiag.promotedProbeError
            ? <span className="trl-cerr">{promotedDiag.promotedProbeError}</span>
            : (promotedDiag.promotedHosts ?? []).length === 0
              ? tl('trc.probe.none', lang)
              : (promotedDiag.promotedHosts ?? []).map(h => tf('trc.probe.host', lang, { host: h.host, col: count(h.col, lang), arr: count(h.arr, lang) })).join(' · ')}
          {promotedDiag.promotedFallbackError && <>{tl('trc.probe.fbErr', lang)}<span className="trl-cerr">{promotedDiag.promotedFallbackError}</span></>}
        </div>
      )}
      {matchingSpans !== undefined && (
        <div className={matchingSpans > 0 ? 'trl-diag is-warn' : 'trl-diag'}>
          {matchingSpans > 0
            // i18n-exempt: backend log marker ([traces] EMPTY list)
            ? <>{tl('tracesP.diag.label', lang)} <b>{matchingCapped ? '≥ ' : ''}{count(matchingSpans, lang)}</b>{tl('tracesP.diag.matchB', lang)}<span className="mono">[traces] EMPTY list</span>).</>
            : <>{tl('tracesP.diag.nothing', lang)}</>}
        </div>
      )}
      {explainHref && (
        <div className="trl-diag-plain">
          <a href={explainHref} target="_blank" rel="noreferrer" title={tl('trc.explainTip', lang)}>
            {tl('trc.explainLink', lang)}
          </a>
        </div>
      )}
    </>
  );
}
