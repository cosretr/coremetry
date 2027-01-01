import { isUnread } from '@/lib/unreadParts';
import { QueryErrorInline } from '@/components/QueryError';
import { Suspense, useEffect, useEffectEvent, useMemo, useRef, useState } from 'react';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import type { ReactNode } from 'react';
import { Link, useNavigate } from 'react-router';
import { useSearchParams } from 'react-router';
import { useQuery, useIsFetching } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { SavedViewsBar } from '@/components/SavedViewsBar';
import { Spinner } from '@/components/Spinner';
import { Combobox } from '@/components/Combobox';
import { LogTable, DEFAULT_LOG_COLUMNS, isRemovableLogColumn } from '@/components/LogTable';
import { noteFieldUse } from '@/lib/logFieldUsage';
import type { DataTableStateProps } from '@/components/ui/DataTable';
import { CorrelationContextDrawer } from '@/components/CorrelationContextDrawer';
import {
  LogsHistogram, parseBreakdown, histogramFeedsChips, type LogsBreakdown,
} from '@/components/LogsHistogram';
import { LogPatternsPanel } from '@/components/LogPatternsPanel';
import { useLogsMarkers } from './logs/useLogsMarkers';
import { logsMarkerZoom } from '@/lib/logsMarkers';
import { parsePatternCompare, type PatternCompareMode } from '@/lib/logsPatternCompare';
import { PanelLeft } from 'lucide-react';
import { Button } from '@/components/ui/Button';
import { Button as ShadcnButton } from '@/components/shadcn/button';
import { Chip } from '@/components/ui/Chip';
import { SegmentedControl } from '@/components/ui/SegmentedControl';
import { IconSparkles } from '@/components/icons';
import { Pager } from '@/components/Pager';
import { buildKibanaURL } from '@/lib/kibanaLink';
import { buildKibanaQuery, kibanaColumns } from '@/lib/kibanaQuery';
import { logsRequestWindow, type LogsRequestWindow } from '@/lib/logsTraceWindow'; // v0.10.690; karar 11 — göreli aralık geri düşüşü
import type { KibanaSettings } from '@/lib/types';
import { useLogs, useLogsMyTeam, useLogsScope, useLogsSearchSettings, useLogsTracePreview, logsDocQuery } from '@/lib/queries';
import { useQueryClient } from '@tanstack/react-query';
import { useClusters } from '@/lib/queries/services';
import { cancelLogSearches, logFieldsStatus, useLogsContext, useLogsFields, useKibanaSettings, type LogsContextParams } from '@/lib/queries/logs';
import { readLogsSample, logsSourceFieldsParam, windowCountAtFloor, LOGS_SAMPLE_MAX_FALLBACK, LOGS_SAMPLE_MIN } from '@/lib/logsSample';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useTablePrefs, useDisplayPref } from '@/lib/queries/prefs';
import { mergeBase, prefParamsMissingFromUrl, prefToView, viewToPref } from '@/lib/logsDisplayPrefs';
import { parseLogsSort, serializeLogsSort, logsSortClick } from '@/lib/logsSort';
import { parseColsParam } from '@/lib/columnModel';
import { getRaw, setRaw } from '@/lib/storage';
import { useTableNav } from '@/lib/useTableNav';
import { useShortcuts } from '@/lib/keyboard';
import { api } from '@/lib/api';
import { logsBucketSec } from '@/lib/chartStep';
import { tsShort, sevName, sevClass, rangeToSince } from '@/lib/utils';
import { severityBandOf } from '@/lib/severityBand';
import { accumulatePage, narrowLoaded } from '@/lib/logAccumulate';
import { logsToCSV, logsToNDJSON, downloadText, exportFilename } from '@/lib/logsExport';
import {
  compileSearch, toggleFilter, mergePatternQuery,
  extractHighlightTerms, toggleExistsFilter, encodePillParams, importPills, keepPinned,
} from '@/lib/logFilters';
import type { LogFilter } from '@/lib/logFilters';
import { logsUrlSig, writeLogsParams, readLogsUrlState, buildDocPermalink, parseDocParam, logsUrlHasFilterState, parseLogsLang, logsHref } from '@/lib/logsUrl';
import { decideLogsScope, parseLogsScope, logsScopeRequestParam, logsScopeGate, scopeHealthLabel } from '@/lib/logsScope'; // v0.10.1855 (dilim 2.4)
import { useAuth } from '@/components/AuthProvider';
import { t, tf, useLang, useT, uiTIn } from '@/lib/i18n';
import type { LogsResponse, LogsNoticeFlags, LogRow, TimeRange, LogsQueryHistoryEntry, LogsDisplay, LoadPhase } from '@/lib/types';
import { LogsQueryBar } from './logs/LogsQueryBar';
import { parseLogQueryError } from '@/lib/logQueryError';
import { readErrorKind } from '@/lib/readError';
import { readLogsQueryHistory, recordLogsQuery } from '@/lib/logsQueryHistory';
import { LOGS_DEFAULT_DISPLAY, readLogsDisplay, writeLogsDisplay, pageSlice } from '@/lib/logsDisplay';
import { traceHref } from '@/lib/traceHref'; // v0.10.1968 — trace çipi trace sayfasına
import { DisplayOptions, LoadStatus, FieldSidebar, useFieldsPanel, LogDetailSheet, LogContextSection, LogExceptionSection, TraceChip, TraceLogsView, fmtTraceDuration, HistogramMarkers } from '@/components/coremetry/logs';
import { useSheetParam } from '@/components/coremetry/DetailSheet';
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { logLineSubjectOf } from '@/lib/logLineSubject';
import { neighborRow } from '@/lib/logDetail'; // v0.10.1880 (dilim 3.1)
import { groupRowsByTrace, parseLogsGroup, traceGroupSummary, NO_TRACE_GROUP } from '@/lib/logsGroup'; // v0.10.1884 (dilim 3.5)
import { absoluteShareHref } from '@/lib/shareUrl';
import { resolveBusinessFields } from '@/lib/logBusinessFields'; // v0.10.1853 (dilim 2.2)
import { businessCandidates, requestColumns, smartBusinessColumns, withSmartColumns } from '@/lib/logsSmartColumns'; // v0.10.1856 (dilim 2.5)
import { canonicalLogColumns, logColumnIdOf, toggleLogColumn } from '@/lib/logColumnAlias';
import { LogsFilterRow } from './logs/LogsFilterRow';
import { LogsNotices } from './logs/LogsNotices';
import { LogsTraceErrorGap } from './logs/LogsTraceErrorGap'; // 2026-12-19 audit S10
import { LogsKeyHints } from './logs/LogsKeyHints';
import { logRowKeyAction } from './logs/logsKeys';
import { LogsAddFilterMenu, LogsShareMenu } from './logs/LogsActionsMenus';
import { isDraftDirty, bareTraceIdOf } from './logs/logsQuery';
import { pendingPills, samePills } from './logs/logsChips';
import { LogsTableTools, LogsLoadedRow } from './logs/LogsTableToolbar';
import { useLongSearch } from './logs/useLongSearch';
import './logs/logsPage.css';
import { useAutoLoadMore } from './logs/useAutoLoadMore'; // v0.10.2238
import { LogsExplainControl } from '@/components/coremetry/logs/LogsExplainControl'; // 2026-12-19 (S16) — tek "Logları açıkla"
import { explainRowsOf } from '@/lib/logsExplain';
import type { LogsExplainContext, LogsPatternPick } from '@/lib/logsExplainScope';
import { LogsNLToggle, LogsNLQueryRow } from './logs/LogsNLQuery'; // Log Search 6.6
import { applyNLToDraft } from '@/lib/logsNLQuery';
import { parseLogsView, effectiveLogsView, writeLogsView, writeTraceView, readTraceViewTarget, logsListEnabled, type LogsView } from './logs/logsView';
import { compact as compactText, count as countText } from '@/lib/format/number';

// v0.10.1498 — Share affordance (Copy link) moved into pages/logs/LogsActionsMenus.tsx (Share ▾).

// Level facet chips (prototype LogsView .facet/.lvl) — each chip
// drives the EXISTING min-severity filter (filter.severity). The
// `min` is the OTel severity-number floor that the severity <select>
// used: All=0, DEBUG=5, INFO=9, WARN=13, ERROR=17. Clicking a chip
// sets that floor; clicking the active chip again returns to All.
// `bucket` is the canonical severity-band name (matches the names
// the /api/logs/timeseries?groupBy=severity backend returns, see
// LogsHistogram) that we sum counts into for this chip's badge.
// ACC_CAP — ceiling on rows held by the static list's "Load more"
// accumulation (v0.9.292). The live tail has had LIVE_CAP since it
// shipped; the static list accumulated without limit, so twenty clicks
// meant two thousand live rows whose React tree and per-row highlight
// transform both scale linearly. 2000 is generous — past that the
// answer is a narrower filter, not more scrolling.
// Sabit boş değerler: hook verisi yokken useMemo bağımlılıkları her
// çizimde değişmesin (2026-11-21, effect-fetch → lib/queries).
const HIST_HIDDEN_KEY = 'logs.hist.hidden';
const EMPTY_CLUSTERS: string[] = [];
const EMPTY_FIELDS: string[] = [];
const EMPTY_FIELD_TYPES: Record<string, string> = {};
const ACC_CAP = 10000; // v0.10.1831 — örnek 500 (≤ 5000) × "Load more"; DOM yalnız bir sayfa çizer (pp)
// v0.10.967 — tablo standardı T12: veri yokken / okunamadığında tabloya
// verilen SABİT boş dizi (her render'da yeni [] j/k gezinmesini tazelerdi).
const NO_LOGS: LogRow[] = [];
// v0.10.1880 — /logs satır içi genişleme kullanmaz (detay çekmecesi); sabit boş küme.

const LVL_FACETS: Array<{ key: string; label: string; min: number }> = [
  { key: 'error', label: 'ERROR', min: 17 },
  { key: 'warn',  label: 'WARN',  min: 13 },
  { key: 'info',  label: 'INFO',  min: 9  },
  { key: 'debug', label: 'DEBUG', min: 5  },
];

// Map a backend severity-band name (ERROR / FATAL / WARN / INFO /
// DEBUG / TRACE / OTHER, any casing) to one of the four chip
// buckets. FATAL folds into ERROR; TRACE + OTHER fold into DEBUG —
// so the four chips always sum to the grand total.
// v0.8.377 — routes through severityBandOf so NUMERIC series names
// ('17', '9', …) from pre-fix cached payloads / exotic backends band
// by their OTel range instead of all falling into debug (the
// operator-reported bug: severity_number-only SDKs showed ERRORS as
// DEBUG). The fixed backends emit canonical names, which the prefix
// logic recognises trivially.
function bandToFacet(name: string): 'error' | 'warn' | 'info' | 'debug' {
  switch (severityBandOf(name)) {
    case 'ERROR': return 'error';
    case 'WARN':  return 'warn';
    case 'INFO':  return 'info';
    default:      return 'debug'; // DEBUG / TRACE / OTHER
  }
}

type SevSeries = { name: string; points: { t: number; v: number }[] };

// pickVolumeBucket — same window→bucket heuristic LogsHistogram
// uses, so the Logs-local stacked-bar volume row and the shared
// histogram below it agree on resolution. Returns seconds.
function pickVolumeBucket(from?: number, to?: number): number {
  if (!from || !to) return 30;
  // v0.9.707 — iki kopya merdiven (burada + LogsHistogram) tek kaynağa
  // indi: logsBucketSec piksel bütçeli, ES-disiplinli (≤240 kova, ≥5 sn).
  return logsBucketSec((to - from) / 1_000_000_000);
}

// Compose a KQL clause from the current filter state so the
// Kibana deep-link lands on the same slice. service / trace_id
// become per-field clauses; the free-text search string passes
// through verbatim (it's already KQL on this page). Returned
// string may be empty — Kibana handles "no query" cleanly.

type DocRemote = { raw: string; id: number; params: LogsContextParams };

// Liste penceresi (ns). `_refresh` (↻ sayacı) yalnız yeniden hesap anahtarı.
function logsWindowNs(traceId: string, range: TimeRange, _refresh: number): LogsRequestWindow {
  return logsRequestWindow(traceId, range);
}

function LogsInner() {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  const uiLang = useLang();
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [searchParams, setSearchParams] = useSearchParams();

  // v0.9.1220 (Kibana dilim 3) — histogram kırılımı. URL tek kaynak
  // (yerel state YOK — sig-guard gerektirmez, Share/SavedViews bedava);
  // varsayılan seviye hiç yazılmaz ki eski linkler bayt-bayt kalsın.
  // v0.9.1250 — değer kümesi cluster + namespace ile genişledi; daraltma
  // parseBreakdown'da tek kaynakta (bilinmeyen → seviye).
  const breakdown: LogsBreakdown = parseBreakdown(searchParams.get('breakdown'));
  const setBreakdown = (b: LogsBreakdown) => {
    setSearchParams(prev => {
      const next = new URLSearchParams(prev);
      if (b === 'severity') next.delete('breakdown');
      else next.set('breakdown', b);
      return next;
    }, { replace: true });
  };

  // Cursor accumulation (v0.8.260 — "Load more" replaced the
  // Back/Next pager; v0.7.22 keyset cursor mechanics unchanged).
  // `cursor` is the opaque `after` token of the page most recently
  // FETCHED ('' = first). Fetched pages append into `accRows`; a
  // filter / range / query change resets both (a cursor from the
  // old result set is meaningless against a new one — v0.7.81).
  // Sayfalama durumu + resetPaging zoom hook'undan ÖNCE: React Compiler
  // bildirimden önce erişimi kabul etmez.
  const [cursor, setCursor] = useState('');
  const [accRows, setAccRows] = useState<LogRow[]>([]);
  // v0.9.292 — how many rows the accumulation cap has dropped off the
  // top in this browsing session. Surfaced, never silent.
  const [accDropped, setAccDropped] = useState(0);
  // İstemci sayfalaması: yüklenen örnek `pp` satırlık sayfalara bölünür.
  const [page, setPage] = useState(0);
  // Dar `_source` satırının tam dokümanı (satır açılınca): id → tam satır |
  // 'error' (okunamadı; yüklenen alanlar kalır).
  const [fullDocs, setFullDocs] = useState<Record<number, LogRow | 'error'>>({});
  const resetPaging = () => { setCursor(''); setAccRows([]); setAccDropped(0); setPage(0); setFullDocs({}); };
  // Effect'lerden çağrılan kopya (useEffectEvent — bağımlılık değil).
  const resetPagingFx = useEffectEvent(() => resetPaging());

  // v0.9.431 — v0.9.390'ın sayfa-yerel yığını paylaşılan
  // usePageZoomRange hook'una taşındı. İki boşluk da kapandı:
  // (1) out-of-band Topbar seçimi artık yığını geçersizleştiriyor
  // (bayat pre-zoom girdisi geri yazılamaz), (2) boş yığın + custom
  // pencerede çift-tık default preset'e dönüyor (diğer sayfalarla
  // aynı sözleşme). resetPaging her iki yönde (v0.7.81 kuralı) —
  // closure çağrı anında değerlendirilir.
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET, () => resetPaging());
  // v0.9.291 — the window handed to the KQL autocomplete. Memoised on
  // the range, never computed bare in JSX (v0.5.184: a bare
  // range→duration call in the tree is a new object each render and
  // refetches forever). The server clamps this to 7d and snaps it to
  // the hour, so it is a hint about what the operator is looking at,
  // not a contract.
  const autocompleteSince = useMemo(() => rangeToSince(range).since, [range]);
  // v0.8.400 (env-separation Phase 4) — /logs consumes the GLOBAL
  // Topbar ?env= picker. Read-only here (the picker writes); every
  // backend round-trip below (list, histogram, facet counts, fields
  // panel, live tail, context modal) narrows to the selected env. The
  // ES backend answers envUnapplied:true when no environment field
  // resolves — surfaced as the honest chip next to the toolbar.
  const [env] = useUrlEnv();
  // v0.10.440 (log arama denetimi B3) — sayfa-yerel ↻. Göreli preset'in
  // penceresi timeRangeToNs ile SON range değişiminde donuyor ("son 30 dk"
  // bir saat sonra bir saat önceki 30 dakikayı sorguluyordu, ekranda hiçbir
  // şey bunu söylemiyordu). Sayaç memo bağımlılığında: bir tık pencereyi
  // şimdiye taşır, her from/to tüketicisi (liste, çipler, histogram —
  // histogram React Query değil, o yüzden invalidate yetmezdi) yeniden
  // sorgular. NEDEN setRange değil: preset range'in kimliği değişmez
  // (Dashboard.tsx gerekçesi) ve setRange zoom yığınını siler. Otomatik
  // aralık YOK (ES maliyet disiplini, lib/queries/logs.ts) — yalnız tık.
  const [nowTick, setNowTick] = useState(0);
  // v0.10.1076 — süzgeç durumu İLK render'da URL'den kurulur (aşağıdaki
  // filters / logCols / lastUrlSigRef de aynı okumadan). Eskiden boş
  // varsayılanla başlıyordu ve içe aktarma efekti ilk commit'ten SONRA
  // koştuğu için her derin link (anomali "Logları aç", kayıtlı görünüm,
  // paylaşılan link) önce süzgeçsiz bir liste + histogram isteği atıyordu.
  // Alanlar (LogsUrlFilter): service, cluster, search, severity, traceId,
  // spanId, hasTrace (v0.8.406 — yalnız trace'li satırlar), pattern
  // (v0.10.1071 — küratörlü desen adı; kutuya YAZILMAZ, çip).
  const [initialUrl] = useState(() => readLogsUrlState(searchParams));
  const [filter, setFilter] = useState(initialUrl.filter);
  const [draft, setDraft] = useState(filter);
  // Log Search 6.6 — "Doğal dille" satırı (yerel; açılış isteği yok).
  const [nlOpen, setNlOpen] = useState(false);
  // v0.10.1855 (Log Search Faz 2 dilim 2.4; §9-4 kararı) — servis odaklı
  // başlangıç: varsayılan kapsam `scope=mine` (kullanıcının servisleri, sunucu
  // çözer). v0.10.1477'nin otomatik "Takımım" (team=) varsayılanının YERİNE
  // geçer; team= elle süzgeç olarak kalır (+ Filter ▾ › Takımım). Karar SAF
  // çekirdekte (lib/logsScope.ts). Karar beklenirken ve servis seçilmesi
  // gerekirken liste/histogram/desen okuması ATILMAZ.
  const tr = useT();
  const userId = useAuth().user?.id;
  // v0.10.1820 (Log Search Faz 1 dilim 1.4) — yerel sorgu geçmişi (kullanıcı +
  // tarayıcı başına son 20; lib/logsQueryHistory). Kimlik gelince yeniden okunur.
  const [queryHistory, setQueryHistory] = useState<LogsQueryHistoryEntry[]>(() => readLogsQueryHistory(userId));
  useEffect(() => { setQueryHistory(readLogsQueryHistory(userId)); }, [userId]);
  const historyTexts = useMemo(() => queryHistory.map(e => e.q), [queryHistory]);
  const myTeamQ = useLogsMyTeam();
  const myTeam = myTeamQ.isError ? null : myTeamQ.data;
  const [urlHadFilters] = useState(() => logsUrlHasFilterState(searchParams));
  const myTeamName = myTeam?.available ? (myTeam.team ?? '').trim() : '';
  const [teamPickerOpen, setTeamPickerOpen] = useState(false);
  const [teamDraft, setTeamDraft] = useState('');
  const scopeQ = useLogsScope();
  const scopeData = scopeQ.isError ? null : scopeQ.data;
  const urlScope = parseLogsScope(searchParams.get('scope'));
  const scopeDecision = decideLogsScope({ urlScope, urlHadFilters, service: filter.service, scope: scopeData });
  // İstek parametresi AYNI render'da (apply'da URL yazımı efektte; istek beklemez).
  // Literal ternary: React Compiler değeri ilkel (string) bilir; aşağıdaki
  // prevScopeRef'e yazım onu "sonradan değişebilir" saydırıp memoları bozmasın.
  const scopeParam = logsScopeRequestParam(scopeDecision) === 'mine' ? 'mine' as const : undefined;
  const scopeGate = logsScopeGate(scopeDecision);
  useEffect(() => {
    if (scopeDecision.kind !== 'apply') return;
    setSearchParams(prev => { const p = new URLSearchParams(prev); p.set('scope', 'mine'); return p; }, { replace: true });
  }, [scopeDecision.kind, setSearchParams]);
  const setScopeMode = (mode: 'mine' | 'all') => {
    setSearchParams(prev => { const p = new URLSearchParams(prev); p.set('scope', mode); return p; }, { replace: true });
  };
  // Seçici: "Servislerim" grubu (önde) + satır sonunda sağlık (yeni istek yok).
  const scopeServices = useMemo(() => scopeData?.available && scopeData.scoped ? scopeData.services : [], [scopeData]);
  const scopeNames = useMemo(() => scopeServices.map(s => s.name), [scopeServices]);
  const serviceMeta = useMemo(() => {
    const by = new Map(scopeServices.map(s => [s.name, s] as const));
    return (name: string) => { const s = by.get(name); return s ? scopeHealthLabel(s, uiLang, scopeData?.failed) : undefined; };
  }, [scopeServices, scopeData?.failed, uiLang]);
  // v0.10.298 — "Desenler" paneli (log-search Dilim 2b); v0.10.448 (C8) —
  // `?panel=patterns|templates` URL'den adreslenir (görünüm ipucu; süzgeç
  // kimliğine GİRMEZ — logsUrlSig'e girse her tık sayfalamayı sıfırlardı).
  // v0.10.1499 (Discover dilim 2) — panel bir GÖRÜNÜM oldu: Logs | Desenler |
  // Şablonlar (pages/logs/logsView.ts). URL tek kaynak; yok = Logs. Eski
  // desen paneli açık/kapalı localStorage yedeği KALDIRILDI: param yokken sayfa
  // her zaman satırlarla açılır (paylaşılan link ne gösteriyorsa o).
  // v0.10.1889 (dilim 3.6) — `panel=trace&trace=<id>&th=<sn>`: birleşik görünüm.
  const urlView = parseLogsView(searchParams.get('panel'), searchParams.get('trace'));
  const traceTarget = useMemo(() => readTraceViewTarget(searchParams), [searchParams]);
  // v0.10.417 (log arama denetimi B5) — satır sarma; okuma yardımı, URL'e
  // girmez (narrow gibi), kalıcı (localStorage). Varsayılan KAPALI: tek
  // satır + … bugünkü davranış.
  // v0.10.1830 (Log Search Faz 1 dilim 1.7) — "⤶ sar" düğmesi Görünüm ▾'e
  // katıldı (gövde satır yüksekliği Otomatik); eski tarayıcı tercihi URL'de
  // `rh` yokken varsayılanı belirler (sarılı → auto, değilse 1).
  const wrapLines = useMemo(() => getRaw('logs.wrap') === '1', []);
  // v0.10.1832 (dilim 1.9) — kullanıcı görünüm tercihi (sunucu, saved_views
  // page='table:logs'). Öncelik: URL > tercih > varsayılan (lib/logsDisplayPrefs).
  const displayPref = useDisplayPref('logs');
  const displayBase = useMemo<LogsDisplay>(
    () => mergeBase({ ...LOGS_DEFAULT_DISPLAY, rowLines: wrapLines ? 'auto' : 1 }, displayPref.pref),
    [wrapLines, displayPref.pref]);
  // Tercihte olup URL'de olmayan anahtarlar URL'ye yazılır (replace) — Share /
  // Kaydet gönderenin gördüğü görünümü taşır. Tercih yoksa URL'ye dokunulmaz.
  useEffect(() => {
    const missing = prefParamsMissingFromUrl(searchParams, displayPref.pref);
    if (Object.keys(missing).length === 0) return;
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      for (const [k, v] of Object.entries(missing)) if (!p.has(k)) p.set(k, v);
      return p;
    }, { replace: true });
  }, [searchParams, displayPref.pref, setSearchParams]);
  // Görünüm seçenekleri (rh / hh / den / pp) — URL eklenen parametreler;
  // yokken bugünkü görünüm (lib/logsDisplay).
  const display = useMemo(() => readLogsDisplay(searchParams, displayBase).display, [searchParams, displayBase]);
  // v0.10.1831 (Log Search Faz 1 dilim 1.8; açık soru §9-6) — örnek boyu
  // `smp` (varsayılan 500, 10 … Settings üst sınırı). İstek boyu budur;
  // "Load more" sonraki `smp` satırı search_after ile getirir.
  const searchSettingsQ = useLogsSearchSettings();
  const maxSample = searchSettingsQ.data?.maxSample ?? LOGS_SAMPLE_MAX_FALLBACK;
  // v0.10.1832 — URL'de smp yoksa tercihin örnek boyu AYNI render'da kullanılır
  // (URL'ye yazım efektten önce ilk istek 500 ile kaçmasın — tek istek).
  const prefSample = prefToView(displayPref.pref).sample;
  const sample = useMemo(
    () => readLogsSample(searchParams.get('smp') ?? (prefSample !== undefined ? String(prefSample) : null), maxSample).sample,
    [searchParams, maxSample, prefSample]);
  const qc = useQueryClient();
  const setDisplay = (patch: Partial<LogsDisplay>) => {
    if (patch.pageSize !== undefined) setPage(0);
    setSearchParams(prev => writeLogsDisplay(prev, patch), { replace: true });
    displayPref.save(viewToPref({ ...display, ...patch }, sample)); // v0.10.1832
  };
  // v0.9.1100 (F3.5) — ✨ desen anlatımı durumu (Shift emsali).
  // 2026-12-19 (S16) — Desenler görünümünde seçili desen ("Logları açıkla › Bu desen").
  const [patternPick, setPatternPick] = useState<LogsPatternPick | null>(null);

  // Structured field filters (Kibana Discover pill model) — separate
  // from the free-text `search`. Compiled together right before any
  // query goes out (compiledSearch below), so the backend contract
  // is unchanged. Pills live in the ?filters= URL param so Copy link
  // and SavedViewsBar reproduce them.
  // v0.10.1854 (dilim 2.3) — sabit haplar `pins`ten (pinned:true), ardından `filters`.
  const [filters, setFilters] = useState<LogFilter[]>(() => importPills(initialUrl.filtersRaw, initialUrl.pinsRaw, [])); // v0.10.1076 — ilk render URL'den
  // Filtre çubuğu FAZ 4 — çip düzenlemelerinin TASLAĞI (null = uygulanan küme). Search /
  // ⌘Enter uygular; `filters` (uygulanan) her tüketicinin (liste, histogram, alan, canlı,
  // Kibana) tek kaynağı olarak kalır. Alan paneli değeri, satır + / − ve f / e anında uygular.
  const [pillDraft, setPillDraft] = useState<LogFilter[] | null>(null);
  // Dynamic table columns (Discover revamp step 3). localStorage is
  // the operator's standing preference; the ?cols= URL param (only
  // written when non-default) wins on deep links so a shared view
  // reproduces its columns WITHOUT clobbering the recipient's
  // stored preference.
  const COLS_STORE_KEY = 'dt.logs.columns';
  const [logCols, setLogCols] = useState<string[]>(() => {
    // v0.10.1076 — derin linkin cols'u ilk render'dan (içe aktarma efektiyle aynı kural).
    if (initialUrl.colsRaw) return initialUrl.colsRaw.split(',').filter(Boolean);
    const raw = getRaw(COLS_STORE_KEY);
    if (raw) {
      try {
        const a: unknown = JSON.parse(raw);
        if (Array.isArray(a)) return a.filter((x): x is string => typeof x === 'string');
      } catch { /* fall through to defaults */ }
    }
    return DEFAULT_LOG_COLUMNS;
  });
  // v0.10.1856 (dilim 2.5) — akıllı varsayılan kolonlar YALNIZ kayıtlı kolon
  // tercihi yokken: URL `cols`, tarayıcı tercihi ve sunucu kolon modeli yok.
  // Operatörün ilk kolon değişikliği (changeCols) görünen kümeyi açık tercihe çevirir.
  const [colsExplicit, setColsExplicit] = useState(() => !!initialUrl.colsRaw || !!getRaw(COLS_STORE_KEY));
  // '' when the current set matches the defaults → param omitted.
  const colsParam = (cols: string[]) =>
    cols.join(',') === DEFAULT_LOG_COLUMNS.join(',') ? '' : cols.join(',');
  const [expanded, setExpanded] = useState<Set<number>>(new Set());
  // v0.5.471 — cluster list for the inline selector. /api/clusters
  // returns the distinct k8s/openshift cluster names seen in the
  // last 24h; small list, fetched once on mount.
  // 2026-11-21 — effect-fetch → useClusters; pencere mount'ta bir kez sabitlenir.
  const [clusterWin] = useState(() => {
    const toNs = Date.now() * 1_000_000;
    return { fromNs: toNs - 24 * 3600 * 1_000_000_000, toNs };
  });
  const clustersQ = useClusters(clusterWin.fromNs, clusterWin.toNs);
  const clusters = clustersQ.data ?? EMPTY_CLUSTERS;
  // v0.5.399 — trace peek state. Clicking the "👁" button next to a
  // trace_id in the log row sets this. Task #6: the peek now opens the
  // CorrelationContextDrawer anchored on that trace_id — the SAME trace + sibling
  // logs the old TracePeekDrawer showed, plus the service's RED metrics lens, all
  // joined on the exact trace_id. No page change, page filter/search untouched.
  const [peekTraceId, setPeekTraceId] = useState<string | null>(null);
  // v0.9.1248 — kalıcı doküman linki (?doc=<ts>.<id>): mevcut context
  // ucundan tek sınırlı sorguyla çözülür (yeni uç yok); bulunan satır
  // context modalını pivot'lar. Ref sig-guard: aynı değer bir kez
  // çözülür — range/filtre yazımları efekti yeniden tetiklemez.
  // v0.10.1880 (Log Search Faz 3 dilim 3.1; §9-13) — `?doc=` artık satır
  // detayı ÇEKMECESİNİ açar (useSheetParam: açılış geçmişe girer, Geri kapatır).
  // Satır yüklü listedeyse istek yok; değilse eskisi gibi tek sınırlı context
  // okumasıyla çözülür. Dar okunmuş satırın tam dokümanı açılınca TEK `ids` isteği.
  const [docParam, setDocParam] = useSheetParam('doc');
  const docRaw = docParam;
  const docResolvedRef = useRef('');
  const [docRow, setDocRow] = useState<LogRow | null>(null);
  const ensureFullDoc = (row: LogRow) => {
    if (!row.partial || !row.docRef || fullDocs[row.id]) return;
    qc.fetchQuery(logsDocQuery(row.docRef))
      .then(full => setFullDocs(m => ({ ...m, [row.id]: { ...full, id: row.id } })))
      .catch(() => setFullDocs(m => ({ ...m, [row.id]: 'error' })));
  };
  // v0.10.420 — 'degraded': backend yavaş (200 {degraded}); 'miss': kayıt yok.
  const [docMiss, setDocMiss] = useState<false | 'miss' | 'degraded'>(false);
  // Live tail (HyperDX-style): poll, prepend new rows. Cadence is 10s — the
  // ≥10s polling budget, and at the operator's ES scale the ingest pipeline
  // (collector batch + ES exporter flush + index refresh) lags ~10s, so a
  // faster poll just burns ES queries without surfacing data any sooner.
  // (v0.7.17 — the v0.7.15 SSE push tailer was reverted: its LIMIT-per-tick
  // fetch dropped logs on a busy service at 10B logs/day.)
  const [live, setLive] = useState(false);
  // v0.10.1499 — görünüm (Logs | Desenler | Şablonlar). Canlı kuyruk Logs'u
  // zorlar; desen görünümü seçmek kuyruğu durdurur, kuyruğu açmak Logs'a döner.
  const view = effectiveLogsView(urlView, live);
  const setView = (v: LogsView) => {
    if (v !== 'logs') setLive(false);
    setSearchParams(prev => writeLogsView(prev, v), { replace: true });
  };
  // v0.10.1897 (Faz 4 dilim 4.4) — Desenler "Karşılaştır" (URL `cmp`: prev | 1d | 7d).
  const patternCompare = parsePatternCompare(searchParams.get('cmp'));
  const setPatternCompare = (m: PatternCompareMode | null) => setSearchParams(prev => {
    const n = new URLSearchParams(prev);
    if (m) n.set('cmp', m); else n.delete('cmp');
    return n;
  }, { replace: true });
  const toggleLive = () => {
    if (!live && urlView !== 'logs') setSearchParams(prev => writeLogsView(prev, 'logs'), { replace: true });
    setLive(v => !v);
  };
  // v0.10.1889 (dilim 3.6) — birleşik görünümü aç: GEÇMİŞE girer (Geri önceki
  // aramaya döner); süzgeç değişmez (histogram/liste anahtarları aynı kalır).
  // tsNs = çağıran satırın log zamanı → bundle `hint`.
  const openTraceView = (tid: string, tsNs?: number) => {
    setLive(false);
    setSearchParams(prev => writeTraceView(prev, tid, tsNs) ?? prev);
  };
  // v0.9.294 — "narrow within results". Ephemeral on purpose: it is a
  // reading aid over the current buffer, not part of the query, so it
  // does NOT go in the URL (a shared link must reproduce the QUERY, and
  // the recipient's buffer is a different set of rows).
  const [narrow, setNarrow] = useState('');
  // v0.9.295 — sort direction. Both backends have honoured oldest-first
  // since v0.7.83, but only the Context modal ever asked; the list had
  // no control. In the URL so a shared link reproduces the order.
  const [asc, setAsc] = useState(() => searchParams.get('asc') === '1');
  // v0.10.1220 — dış URL değişimi (geri/ileri, kayıtlı görünüm) yönü de
  // içe alır; toggleAsc state'i ve URL'i birlikte yazdığı için yankı no-op.
  const urlAsc = searchParams.get('asc') === '1';
  // v0.10.1819 (Log Search Faz 1 dilim 1.3) — `?lang=lucene`: arama ES'e
  // aynen (zorla Lucene). Görünüm parametresi; süzgeç imzasına girmez.
  const lang = parseLogsLang(searchParams.get('lang'));
  // v0.10.1821 (dilim 1.5) — dil rozeti tıkı: otomatik ⇄ zorla Lucene
  // (`?lang=lucene`, replace:true; süzgeç imzası değişmez). Sayfalama
  // sıfırlanır: aynı metin farklı ES sorgusu → farklı satır kümesi.
  const toggleLang = () => {
    setSearchParams(prev => {
      const n = new URLSearchParams(prev);
      if (lang) n.delete('lang'); else n.set('lang', 'lucene');
      return n;
    }, { replace: true });
    resetPaging();
  };
  // İstemci sözdizimi denetimi (kqlLint, Enter'da) — çubuğun altındaki satır.
  const [queryLint, setQueryLint] = useState<string | null>(null);
  // Yalnız URL değişiminde; o anki asc useEffectEvent'ten.
  const importUrlAsc = useEffectEvent((u: boolean) => {
    if (u !== asc) { setAsc(u); resetPaging(); }
  });
  useEffect(() => { importUrlAsc(urlAsc); }, [urlAsc]);
  // v0.10.1833 (dilim 1.10) — çoklu alan SUNUCU sıralaması (URL `sort`,
  // lib/logsSort). Cursor sıralama imzasını taşır → her değişimde (geri/ileri
  // dahil) sayfalama sıfırlanır.
  const sortParam = serializeLogsSort(parseLogsSort(searchParams.get('sort')));
  const sortKeys = useMemo(() => parseLogsSort(sortParam), [sortParam]);
  const prevSortRef = useRef(sortParam);
  useEffect(() => {
    if (prevSortRef.current !== sortParam) { prevSortRef.current = sortParam; resetPagingFx(); }
  }, [sortParam]);
  const setSortKeys = (next: ReturnType<typeof parseLogsSort>) => {
    setSearchParams(prev => {
      const p = new URLSearchParams(prev);
      const v = serializeLogsSort(next);
      if (v) p.set('sort', v); else p.delete('sort');
      return p;
    }, { replace: true });
  };
  // Flipping direction MUST reset paging: the keyset cursor is a strict
  // inequality tied to its direction, so a token minted newest-first is
  // meaningless oldest-first. The backend drops a mismatched token
  // rather than obeying it (v0.9.295), so without this the operator
  // would silently bounce back to page one — resetting here makes that
  // the intended behaviour instead of a surprise.
  const toggleAsc = () => {
    setAsc(v => {
      const next = !v;
      setSearchParams(prev => {
        const p = new URLSearchParams(prev);
        if (next) p.set('asc', '1'); else p.delete('asc');
        return p;
      }, { replace: true });
      return next;
    });
    resetPaging();
  };

  // Sync filter state from URL params. Covers (a) static-prerender →
  // CSR hydration, where useState initializes against empty
  // searchParams; (b) in-app navigations that update the URL without
  // remounting the page. Anomaly + service drill-down links rely on
  // this — they pass ?service=<svc>&q=<token> and expect the page to
  // land already scoped.
  //
  // Sig-guarded (Discover revamp step 1): the page now WRITES filter
  // params back to the URL (apply / pill actions / clearTraceLock),
  // and useUrlRange writes ?range=. Without the guard, every URL
  // write re-ran this import and wiped locally-applied state (a
  // range change used to clear an applied-but-not-in-URL filter).
  // The sig hashes only the filter-bearing params, so range-only
  // changes no-op and self-writes (which pre-store their own sig)
  // don't double-apply.
  // v0.8.546 — sig/write/read all come from lib/logsUrl so they cannot
  // drift apart. `severity` used to be missing from all three: the chip
  // changed the filter, the URL never learned, and Share handed out a link
  // that opened on All levels.
  // v0.10.318 (DataTable/ContextBar audit dilim 8, Logs) — SUNUCU sütun
  // tercihi (useTablePrefs 'logs', saved_views page='table:logs'); Traces
  // v0.10.251 sözleşmesinin aynısı. Öncelik: URL cols= (deep link, sunucuyu
  // EZMEZ) > sunucu > localStorage > varsayılan. URL'de cols yokken sunucu
  // modeli BİR KEZ benimsenir (prefs çözülünce); yalnız operatörün kendi
  // değişikliği (changeCols) sunucuya yazılır — deep-link'in kolonları
  // alıcının tercihini bozmaz (v0.9.4xx tasarımı korunur). Kendi-kendine-
  // yazım yarışı: prefs bekliyorken ve URL'de cols yokken writeUrl cols
  // yazmaz — aksi hâlde URL > sunucu önceliği sunucu tercihini gömerdi.
  const prefs = useTablePrefs('logs');
  const urlHadCols = useRef(!!parseColsParam(searchParams.get('cols')));
  const prefsAdopted = useRef(false);
  useEffect(() => {
    if (prefs.model === undefined || prefsAdopted.current) return;
    prefsAdopted.current = true;
    if (prefs.model) setColsExplicit(true); // v0.10.1856 — sunucuda kayıtlı kolon modeli = tercih var
    if (urlHadCols.current || !prefs.model) return;
    const hidden = new Set(prefs.model.hidden);
    const visible = prefs.model.order.filter(id => !hidden.has(id));
    if (visible.length) setLogCols(visible);
  }, [prefs.model]);
  const urlSig = logsUrlSig;
  // v0.10.1076 — ilk sig önceden yazılı: durum zaten URL'den kuruldu, bağlama
  // anındaki içe aktarma no-op'tur (ikinci, aynı dilimli set yok). Sonraki
  // URL değişimleri (SPA gezinmesi, kayıtlı görünüm) sig farkıyla içe aktarılır.
  const lastUrlSigRef = useRef<string | null>(initialUrl.sig);
  // v0.10.1854 — içe aktarma mevcut sabitleri okur; useEffectEvent: effect
  // yalnız URL değişiminde koşar, o anki filters / setSearchParams okunur.
  const importUrlState = useEffectEvent((sp: URLSearchParams) => {
    const { filter: next, filtersRaw, colsRaw, pinsRaw, sig } = readLogsUrlState(sp);
    if (sig === lastUrlSigRef.current) return;
    lastUrlSigRef.current = sig;
    setFilter(next);
    setDraft(next);
    // v0.10.1854 (dilim 2.3) — `pins` yoksa mevcut sabitler KALIR (servis
    // değişimi / SPA gezinmesi / kayıtlı görünüm) ve URL'ye geri yazılır ki
    // paylaşılan link gördüğünü taşısın.
    const pills = importPills(filtersRaw, pinsRaw, filters);
    setFilters(pills);
    setPillDraft(null);
    if (!pinsRaw && keepPinned(pills).length > 0) {
      const enc = encodePillParams(pills);
      lastUrlSigRef.current = urlSig(next, enc.filtersRaw, colsRaw, enc.pinsRaw);
      setSearchParams(prev => writeLogsParams(prev, next, enc.filtersRaw, colsRaw, enc.pinsRaw), { replace: true });
    }
    // Deep-linked columns override the view; absence means "keep
    // whatever the operator prefers" (localStorage init), so a plain
    // /logs link never resets their column setup.
    if (colsRaw) setLogCols(colsRaw.split(',').filter(Boolean));
    resetPaging();
  });
  useEffect(() => { importUrlState(searchParams); }, [searchParams]);

  // State → URL. Writes every filter-bearing param (replace:true — a
  // filter tweak refines the view, no history entry per click) and
  // pre-stores the sig so the import effect above treats the
  // resulting searchParams change as a no-op.
  // v0.10.1499 — `view` verilirse görünüm (?panel=) AYNI yazımda değişir:
  // aynı tikte iki setSearchParams birbirinin `prev`ini görmez.
  const writeUrl = (f: typeof filter, pills: LogFilter[], cols?: string[], view?: LogsView) => {
    const { filtersRaw, pinsRaw } = encodePillParams(pills); // v0.10.1854 — sabitler `pins`te
    const colsRaw = (prefs.model === undefined && !urlHadCols.current) ? '' : colsParam(cols ?? logCols);
    lastUrlSigRef.current = urlSig(f, filtersRaw, colsRaw, pinsRaw);
    setSearchParams(prev => {
      const next = writeLogsParams(prev, f, filtersRaw, colsRaw, pinsRaw);
      return view ? writeLogsView(next, view) : next;
    }, { replace: true });
  };

  // Column mutations: state + standing preference + URL in one step.
  const changeCols = (next: string[]) => {
    setColsExplicit(true); // v0.10.1856 — görünen küme (akıllı kolonlar dahil) artık açık tercih
    setLogCols(next);
    setRaw(COLS_STORE_KEY, JSON.stringify(next));
    // v0.10.318 — operatörün kendi değişikliği sunucuya (debounce'lu PUT,
    // BroadcastChannel ile diğer sekmeler). Genişlikler tarayıcı-yerel kalır.
    prefs.save({ v: 1, order: next, hidden: [], sig: 'logs' });
    writeUrl(filter, filters, next);
  };
  // Uygunken iş alanı ADAYLARI dar `_source`a girer (doluluk ölçülebilsin);
  // aday listesi ayardan — satırdan değil (istek ↔ kolon geri beslemesi yok).
  const smartEligible = !colsExplicit && !prefs.model;
  const bizDefs = searchSettingsQ.data?.businessFields;
  const smartCandidates = useMemo(() => (smartEligible ? businessCandidates(bizDefs) : []), [smartEligible, bizDefs]);

  // Build the params for the static-window query. When live
  // tail is on, we don't run this query (the live useQuery
  // below takes over instead) — `enabled: !live` gates it.
  //
  // CRITICAL: `from` / `to` are computed via timeRangeToNs which
  // reads Date.now() for non-custom presets. Without memoising,
  // every render produces a NEW from/to (Date.now() advanced by
  // a few ms), the React Query key hashes differently, RQ
  // starts a fresh query and discards the previous — isLoading
  // stays true forever and the page is stuck on the skeleton.
  // Memoise on the range / traceId-filter so the values only
  // refresh when the operator actually changes the inputs.
  // v0.10.690 — traceId + mutlak aralık → pencere gönderilir (derin bağlantı);
  // göreli aralıkta sunucu trace'in penceresini çözer (lib/logsTraceWindow.ts).
  // Karar 11 — trace bulunamazsa (örneklenmiş) sunucu fallbackFrom/fallbackTo'yu
  // (sayfanın göreli aralığı) uygular; liste, histogram, çipler, alanlar aynı.
  // nowTick: ↻ tıkı göreli pencereyi şimdiye taşır (v0.10.440, B3) — argüman
  // olarak geçer ki React Compiler'ın çıkardığı bağımlılıkta da bulunsun.
  const { from, to, fallbackFrom, fallbackTo } = useMemo(
    () => logsWindowNs(filter.traceId, range, nowTick),
    [filter.traceId, range, nowTick],
  );
  // Pills + free text → the single query string every consumer
  // (table, facets, histogram, live tail, Kibana link) sends to the
  // backend. Disabled pills drop out here — no backend round-trip
  // knows pills exist.
  const compiledSearch = useMemo(
    () => compileSearch(filters, filter.search),
    [filters, filter.search],
  );
  // v0.10.1895 (Log Search Faz 4 dilim 4.1) — histogram işaretleri (rollout /
  // anomali / Problem): ClickHouse'tan tek önbellekli istek, yalnız tek servis
  // seçiliyken; ES isteği eklemez. Tık = pencereyi olayın çevresine daralt.
  const marks = useLogsMarkers({ service: filter.service, fromNs: from, toNs: to, enabled: !live && !scopeGate && !filter.traceId });
  const zoomToMarker = (tsNs: number) => {
    if (!from || !to) return;
    const [a, b] = logsMarkerZoom(tsNs, from, to);
    handleZoom(a, b);
  };
  // <mark> terms for the message cell — the APPLIED free-text
  // query's bare terms + quoted phrases only (field clauses and
  // pills excluded; a level:error clause must not light unrelated
  // "error" text). Client-side matching only.
  const highlightTerms = useMemo(
    () => extractHighlightTerms(filter.search),
    [filter.search],
  );
  // Slice for the fields-panel accordion fetches — stable identity
  // so the panel's useQuery keys only change when the slice does.
  const fieldStatsScope = useMemo(() => ({
    from, to,
    fallbackFrom, fallbackTo, // karar 11 — örneklenmiş trace → göreli aralık
    service: filter.service || undefined,
    cluster: filter.cluster || undefined,
    env: env || undefined, // v0.8.400 — global env filter
    search: compiledSearch || undefined,
    pattern: filter.pattern || undefined, // v0.10.1071
    team: filter.team || undefined, // v0.10.1477
    scope: scopeParam, // v0.10.1855
    severity: filter.severity > 0 ? filter.severity : undefined,
    traceId: filter.traceId || undefined,
    spanId: filter.spanId || undefined,
    lang: lang || undefined, // v0.10.1819
  }), [from, to, fallbackFrom, fallbackTo, filter.service, filter.cluster, env, compiledSearch, filter.pattern, filter.team, scopeParam, filter.severity, filter.traceId, filter.spanId, lang]);
  const staticQ = useLogs({
    limit: sample, after: cursor || undefined, from, to,
    fallbackFrom, fallbackTo, // karar 11 — örneklenmiş trace → göreli aralık
    // v0.10.1831 — görünen kolon alanları (ES dar _source) + sayım yok
    // (pencere toplamı histogramdan / seviye sayımından).
    fields: logsSourceFieldsParam(requestColumns(logCols, smartCandidates)) || undefined, // v0.10.1856 — + iş alanı adayları (uygunken)
    skipTotal: true,
    service: filter.service || undefined,
    cluster: filter.cluster || undefined,
    env: env || undefined, // v0.8.400 — global env filter
    search: compiledSearch || undefined,
    pattern: filter.pattern || undefined, // v0.10.1071 — desen süzgeci (sunucuda dedektörün yüklemi)
    team: filter.team || undefined, // v0.10.1477 — takım süzgeci (sunucu ham yazımlara açar)
    scope: scopeParam, // v0.10.1855 — servislerim (sunucu çözer)
    severity: filter.severity > 0 ? filter.severity : undefined,
    traceId: filter.traceId || undefined,
    spanId:  filter.spanId  || undefined,
    hasTrace: filter.hasTrace || undefined, // v0.8.406 — trace-only filter
    asc: asc || undefined, // v0.9.295 — oldest-first
    sort: sortParam ?? undefined, // v0.10.1833 — çoklu alan sıralama
    lang: lang || undefined, // v0.10.1819 — zorla Lucene
  }, { enabled: logsListEnabled(view, live, scopeGate) && displayPref.settled && (!smartEligible || searchSettingsQ.status !== 'pending') }); // v0.10.1856 — aday listesi bilinmeden ilk istek gitmez (çift istek yok); // v0.10.420 — canlıyken statik sorgu koşmaz; v0.10.1855 — kapsam kararı beklenirken / servis seçilmeden de; v0.10.1499 — desen görünümünde de (tablo çizilmez)

  // Level-facet counts. A per-severity timeseries query feeds the
  // toolbar facet chip badges (the duplicate Logs-local stacked-bar
  // volume row was removed in v0.8.115 — the Elastic-style
  // LogsHistogram below is the one volume viz). Scoped
  // to the current applied filter (service / search / trace) and
  // the active window, but deliberately WITHOUT severity — the
  // chips must show counts for every level, otherwise selecting
  // ERROR would zero out the other chips (Kibana/Datadog facet
  // behaviour). `from`/`to` come from the already-memoised window
  // (no bare timeRangeToNs — v0.5.184). Needs a bounded window OR a
  // trace pin; the query key carries from/to so a preset's Date.now
  // drift doesn't thrash it (the parent memo already froze them).
  const volumeEnabled = (from !== undefined && to !== undefined) || !!filter.traceId;
  const volumeBucket = useMemo(() => pickVolumeBucket(from, to), [from, to]);
  // v0.10.502 (B6) — mode: 'replace' (Ara / satır tıkı, eski davranış) |
  // 'and' (⊕ mevcut metne ekle) | 'not' (⊖ hariç tut, NOT). Ekleme
  // mevcut serbest metni EZMEZ (mergePatternQuery).
  const searchFromPattern = (qStr: string, mode: 'replace' | 'and' | 'not' = 'replace') => {
    const search = mode === 'replace' ? qStr : mergePatternQuery(filter.search, qStr, mode === 'not');
    const next = { ...filter, search };
    // v0.10.1499 — satır / "Ara" (replace) sorguyu yazar VE Logs görünümüne
    // geçer (tek URL yazımı); ⊕ / ⊖ desen görünümünde kalır (süzmeye devam).
    setFilter(next); setDraft(next); resetPaging(); writeUrl(next, filters, undefined, mode === 'replace' ? 'logs' : undefined);
  };
  // v0.9.1220 — çift-fetch katlaması: severity=0 + seviye-kırılımında bu
  // sorgu LogsHistogram'ın iç fetch'iyle BAYT-BAYT aynıydı (aynı uç, aynı
  // parametreler) — her /logs açılışında iki özdeş ES _search. O durumda
  // çipler histogramın onSeries'inden beslenir; bu sorgu yalnız seviye
  // tabanı aktifken (histogram alt-küme çeker, çipler TAM sayım ister —
  // yukarıdaki "chips must show counts for every level" sözleşmesi) veya
  // seviye dışı kırılımdayken (seriler artık bant değil) koşar.
  // v0.9.1250 — kural histogramın kendi onSeries koşuluyla tek kaynakta
  // (histogramFeedsChips): cluster/namespace eksenlerinde grafik bant
  // yaymaz, çipler otomatik olarak bu sorguya döner.
  const chipsFromHistogram = histogramFeedsChips(breakdown, filter.severity);
  // Tri-state: undefined = yükleniyor · null = histogram fetch'i HATA verdi
  // (v0.9.1220 review bulgusu — sonsuz '·' yerine hata rozeti) · dizi = veri.
  const [histTotals, setHistTotals] =
    useState<{ name: string; total: number }[] | null | undefined>(undefined);
  useEffect(() => {
    // Pencere/filtre değişti → histogram yeniden çekiyor; bayat toplamları
    // taze diye göstermemek için çipleri yükleniyor'a döndür. severity da
    // dep: ERROR tabanındayken onSeries ALT-KÜME toplamları vermişti;
    // All'a dönüşte o alt-küme "tüm seviyelerin sayımı" gibi görünmesin.
    setHistTotals(undefined);
  }, [from, to, filter.service, filter.cluster, env, compiledSearch, filter.pattern, filter.team, filter.severity, filter.traceId, filter.hasTrace, breakdown]);
  const volumeQ = useQuery({
    // v0.9.216 — cluster joins the key AND the request: without it the chips
    // counted every cluster while the table below showed one.
    queryKey: ['logs', 'sev-volume', from, to, fallbackFrom, fallbackTo, filter.service, filter.cluster, env, compiledSearch, filter.pattern, filter.team, scopeParam, filter.traceId, filter.hasTrace, volumeBucket, lang],
    // v0.10.1822 — RQ sinyali: anahtar değişince / çıkışta ES işi iptal.
    queryFn: ({ signal }) => api.logsTimeseries({
      from, to,
      fallbackFrom, fallbackTo, // karar 11
      service: filter.service || undefined,
      cluster: filter.cluster || undefined,
      env:     env || undefined, // v0.8.400 — global env filter
      search:  compiledSearch || undefined,
      pattern: filter.pattern || undefined, // v0.10.1071
      team:    filter.team || undefined, // v0.10.1477
      scope:   scopeParam, // v0.10.1855
      traceId: filter.traceId || undefined,
      hasTrace: filter.hasTrace || undefined, // v0.8.406 — trace-only filter
      groupBy: 'severity',
      bucketSec: volumeBucket,
      lang: lang || undefined, // v0.10.1819
    }, signal),
    enabled: volumeEnabled && !chipsFromHistogram && !scopeGate,
    staleTime: 30_000,
  });
  const sevSeries: SevSeries[] = volumeQ.data ?? [];
  // Per-chip counts (summed across all buckets), keyed by facet.
  // v0.9.1220 — kaynak ikili: katlama modunda histogramın zaten çektiği
  // seviye toplamları, aksi hâlde bu sayfanın kendi sorgusu.
  const facetCounts = useMemo(() => {
    const c: Record<string, number> = { all: 0, error: 0, warn: 0, info: 0, debug: 0 };
    const totals = chipsFromHistogram
      ? (histTotals ?? []).map(t => ({ name: t.name, sum: t.total }))
      : sevSeries.map(s => ({ name: s.name, sum: s.points.reduce((a, p) => a + p.v, 0) }));
    for (const t of totals) {
      c[bandToFacet(t.name)] += t.sum;
      c.all += t.sum;
    }
    return c;
  }, [sevSeries, histTotals, chipsFromHistogram]);
  const facetLoading = chipsFromHistogram
    ? (volumeEnabled && histTotals === undefined)
    : volumeQ.isLoading;

  // Live-tail (v0.8.x) — server-pushed SSE replaces the old 10s poll. The
  // table renders a bounded, newest-first client buffer fed by
  // /api/logs/stream: each `event: log` prepends a row (dedup by id, capped
  // at LIVE_CAP); an `event: gap` flags that a busy service outran the
  // per-tick read. The stream closes on document.hidden and reopens on show,
  // catching up via `since` = the newest row we hold (mirrors the SSE
  // reconnect catch-up shipped in eventStream.ts). A filter change starts a
  // fresh stream.
  const LIVE_CAP = 1000;
  const [liveBuffer, setLiveBuffer] = useState<LogRow[]>([]);
  const [liveGap, setLiveGap] = useState(false);
  const [liveNotes, setLiveNotes] = useState<LogsNoticeFlags>(); // akışın uygulayamadığı süzgeçler
  const newestNsRef = useRef(0);

  useEffect(() => {
    // v0.10.1857 — kapsam kapısı canlı kuyruğa da: servis seçilmeden akış açılmaz (risk #2).
    if (!live || scopeGate || typeof EventSource === 'undefined') return;
    setLiveBuffer([]); setLiveGap(false); setLiveNotes(undefined); newestNsRef.current = 0;
    let es: EventSource | null = null;
    const open = () => {
      const p = new URLSearchParams();
      if (filter.service) p.set('service', filter.service);
      if (filter.cluster) p.set('cluster', filter.cluster);
      if (env) p.set('env', env); // v0.8.400 — global env filter
      if (compiledSearch) p.set('search', compiledSearch);
      if (filter.severity > 0) p.set('severity', String(filter.severity));
      if (filter.hasTrace) p.set('hasTrace', '1'); // v0.8.406 — trace-only filter
      if (filter.pattern) p.set('pattern', filter.pattern); // v0.10.1071 — desen süzgeci canlı kuyrukta da
      if (filter.team) p.set('team', filter.team); // v0.10.1477 — takım süzgeci canlı kuyrukta da
      if (scopeParam) p.set('scope', scopeParam); // v0.10.1855 — kapsam canlı kuyrukta da
      // v0.10.416 (log arama denetimi B2) — trace kilidi canlı kuyruğa da
      // taşınır; eskiden "Filtered to trace" şeridi dururken kuyruk tüm
      // servisi akıtıyordu. Sunucu zaten okuyor (streamLogs traceId/spanId).
      if (filter.traceId) p.set('traceId', filter.traceId);
      if (filter.spanId) p.set('spanId', filter.spanId);
      if (newestNsRef.current) p.set('since', String(newestNsRef.current)); // reconnect catch-up
      es = new EventSource('/api/logs/stream?' + p.toString(), { withCredentials: true });
      es.addEventListener('log', (e) => {
        let row: LogRow;
        try { row = JSON.parse((e as MessageEvent).data) as LogRow; } catch { return; }
        if (row.timestamp > newestNsRef.current) newestNsRef.current = row.timestamp;
        setLiveBuffer(buf => {
          if (buf.some(r => r.id === row.id)) return buf; // dedup (boundary / reconnect overlap)
          const next = [row, ...buf];
          if (next.length > LIVE_CAP) next.length = LIVE_CAP;
          return next;
        });
      });
      es.addEventListener('gap', () => setLiveGap(true));
      es.addEventListener('notes', (e) => {
        try { setLiveNotes(JSON.parse((e as MessageEvent).data) as LogsNoticeFlags); } catch { /* bozuk olay: rozet eskisi gibi */ }
      });
      // EventSource auto-reconnects on transport 'error'; the next 'open'
      // catches up forward via newestNsRef — nothing to do here.
    };
    open();
    const onVis = () => {
      if (document.hidden) { es?.close(); es = null; }
      else if (!es) { open(); }
    };
    document.addEventListener('visibilitychange', onVis);
    return () => {
      document.removeEventListener('visibilitychange', onVis);
      es?.close();
    };
  }, [live, filter.service, filter.cluster, env, compiledSearch, filter.pattern, filter.team, scopeParam, scopeGate, filter.severity, filter.hasTrace, filter.traceId, filter.spanId]); // v0.10.416 — kilit değişince akış yeniden açılır

  // When live, the table renders the SSE buffer; otherwise the static
  // windowed query. Live has no loading/error gate — rows fill in as they
  // arrive (an empty buffer shows the "waiting" empty state).
  // v0.10.1834 (dilim 1.11) — akışlı yükleme: satırlar / histogram / alan
  // istatistikleri ayrı evreler; "Sorguyu iptal et" uçuştaki her isteği keser.
  const [rowsCanceled, setRowsCanceled] = useState(false);
  useEffect(() => { if (staticQ.isFetching) setRowsCanceled(false); }, [staticQ.isFetching]);
  const [histPhase, setHistPhase] = useState<LoadPhase | null>(null);
  const [histCancel, setHistCancel] = useState(0);
  const fieldStatsFetching = useIsFetching({ queryKey: ['logs', 'fieldstats'] });
  const [fieldsPhase, setFieldsPhase] = useState<LoadPhase | null>(null);
  const fieldsT0 = useRef<number | null>(null);
  useEffect(() => {
    if (fieldStatsFetching > 0) {
      if (fieldsT0.current === null) fieldsT0.current = performance.now();
      setFieldsPhase({ state: 'loading' });
    } else if (fieldsT0.current !== null) {
      const ms = performance.now() - fieldsT0.current;
      fieldsT0.current = null;
      setFieldsPhase(p => (p?.state === 'canceled' ? p : { state: 'done', timing: { clientMs: ms } }));
    }
  }, [fieldStatsFetching]);
  const rowsPhase: LoadPhase | null = live || view !== 'logs' ? null
    : rowsCanceled ? { state: 'canceled' }
    : staticQ.isFetching ? { state: 'loading' }
    : staticQ.isError ? { state: 'error' }
    : staticQ.data && !staticQ.isPlaceholderData ? { state: 'done', timing: staticQ.data.loadTiming }
    : null;
  // 2026-12-31 — uzun aramada ana düğme "İptal" ("daha fazla yükle" hariç: onun kendi göstergesi var).
  const longSearch = useLongSearch(!live && ((rowsPhase?.state === 'loading' && !cursor) || histPhase?.state === 'loading'));
  // Grafik ve alan listesi: tarayıcıda hatırlanan görünüm tercihi, URL'ye girmez.
  const [chartHidden, setChartHidden] = useState(() => getRaw(HIST_HIDDEN_KEY) === '1');
  const hideChart = (hidden: boolean) => { setRaw(HIST_HIDDEN_KEY, hidden ? '1' : '0'); setChartHidden(hidden); };
  const [fieldsOpen, setFieldsOpen] = useFieldsPanel();
  const cancelAll = () => {
    if (staticQ.isFetching && !cursor) { setRowsCanceled(true); resetPaging(); }
    if (fieldStatsFetching > 0) setFieldsPhase({ state: 'canceled' });
    setHistCancel(n => n + 1);
    cancelLogSearches(qc);
  };

  const data: LogsResponse | undefined | null = live
    ? { total: liveBuffer.length, logs: liveBuffer, nextCursor: '' }
    : rowsCanceled ? undefined // v0.10.1834 — iptal: eski (placeholder) satırlar yeni süzgeç altında gösterilmez
    : staticQ.isLoading ? undefined
    : staticQ.isError ? null
    : staticQ.data;

  // Accumulate fetched pages into accRows (v0.8.260 Load more).
  // First page replaces (covers fresh views AND a staleTime
  // refetch of page 1); later cursors append with id-dedup so the
  // keyset boundary can't duplicate a row. isPlaceholderData
  // guards against ingesting the keep-previous stand-in while the
  // next page is still in flight.
  useEffect(() => {
    if (live || !staticQ.data || staticQ.isPlaceholderData) return;
    const page = staticQ.data.logs ?? [];
    setAccRows(prev => {
      if (!cursor) { setAccDropped(0); return page; }
      const { rows, dropped } = accumulatePage(prev, page, ACC_CAP);
      // v0.9.292 — accumulation was UNCAPPED: 20 "Load more" clicks =
      // 2000 live rows, and while content-visibility keeps painting
      // cheap (LogTable), the React tree and the per-row highlight
      // transform (highlightSegments) grow linearly. The live tail has
      // had LIVE_CAP since it shipped; the static list never got one.
      //
      // The window slides FORWARD, dropping from the front. The
      // operator clicking "Load more" is reading downward, so the rows
      // they just asked for are the ones to keep — but rows leaving the
      // top is exactly the kind of silent disappearance this page keeps
      // getting wrong, so the count is surfaced below the table.
      if (dropped > 0) setAccDropped(d => d + dropped);
      return rows;
    });
  }, [staticQ.data, staticQ.isPlaceholderData, cursor, live]);

  // Reset expansion state when the filter / range changes —
  // opening row #5 in one window doesn't translate to the next.
  // NOT on cursor: Load more appends below, existing expansions
  // must survive the append.
  useEffect(() => { setExpanded(new Set()); }, [range, filter, filters]);

  // v0.8.400 — an env change is a NEW result set: a keyset cursor from
  // the old set is meaningless (the v0.7.81 cursor rule) and row
  // expansion doesn't carry over.
  useEffect(() => { resetPagingFx(); setExpanded(new Set()); }, [env]);

  // Backend mapping fields (v0.5.136 → fields panel v0.8.255).
  // Feeds the left FieldSidebar's "Available fields" group. CH
  // backend returns an empty list (its shape is fixed).
  // 2026-11-21 — effect-fetch → useLogsFields (CompactLogSearch ile aynı
  // anahtar). Hata = boş liste / tip yok / backend ''; sebebi panel yazar (logFieldsStatus).
  const fieldsQ = useLogsFields();
  const fieldsData = fieldsQ.isError ? undefined : fieldsQ.data;
  const fields = fieldsData?.fields ?? EMPTY_FIELDS;
  // v0.9.292 — the mapping's REAL path count. The backend caps
  // the list; the rail says "first N of M" rather than implying
  // the cap is the whole mapping.
  const fieldsTotal = fieldsData?.total;
  const fieldsStatus = logFieldsStatus(fieldsQ);
  const fieldsFailed = fieldsStatus.error != null && fields.length === 0;
  // v0.10.280 — alan → mapping tipi (panel tip rozeti); CH'de sabit şema.
  const fieldTypes = fieldsData?.types ?? EMPTY_FIELD_TYPES;
  // v0.10.1856 — akıllı kolonlar yalnız ES log yolunda (CH'de sessizce kapalı).
  const fieldsBackend = fieldsData && !fieldsData.error ? fieldsData.backend : '';

  // Kibana deep-link config (v0.5.236). Loaded on mount;
  // when disabled or unconfigured, buildKibanaURL returns null
  // and the button doesn't render.
  const kibanaQ = useKibanaSettings();
  const kibana: KibanaSettings | null = (!kibanaQ.isError && kibanaQ.data) || null;
  // v0.10.447 (B3 ikinci yarı, operatör kararı 2026-09-06) — Search her
  // zaman ARAR: eskiden aynı taslakla tık React'te bail-out ediyor,
  // aynı parametreler aynı RQ anahtarına düşüp 15 sn staleTime içinde
  // hiç istek atmıyordu ("Search" düğmesi aramıyordu). Sayaç göreli
  // pencereyi şimdiye taşır (özel aralıkta refetch); maliyet tık başına
  // bir sorgu — otomatik aralık yok.
  // v0.10.1890 (Log Search 3.8; operatör kararı §9-8) — kutuda YALNIZ bir
  // trace_id (32-hex / 0x / tireli UUID) varsa arama ATILMAZ: birleşik
  // görünüm açılır (geçmişe girer, Geri önceki aramaya döner). Kutu
  // uygulanan aramaya geri döner; süzgeç / liste / histogram değişmez.
  const openPastedTrace = (): boolean => {
    const pasted = bareTraceIdOf(draft.search);
    if (!pasted) return false;
    setDraft(d => ({ ...d, search: filter.search }));
    openTraceView(pasted);
    return true;
  };
  const apply = () => {
    if (openPastedTrace()) return; // v0.10.1890
    // v0.10.1820 — uygulanan arama yerel geçmişe (son 20, tekil).
    if (draft.search.trim()) setQueryHistory(recordLogsQuery(userId, draft.search));
    // FAZ 4 — çip taslağı da aynı tıkta uygulanır (tek URL yazımı, istek sayısı aynı).
    const pills = pillDraft ?? filters;
    const changed = isDraftDirty(draft, filter) || !samePills(pills, filters);
    if (pillDraft) { setFilters(pills); setPillDraft(null); }
    resetPaging(); setFilter(draft); writeUrl(draft, pills);
    // Özel aralıkta refetch ESKİ anahtarı yeniden çeker: arama değiştiyse yeni
    // anahtar zaten sorgular, refetch log backend'ine boşa bir liste araması olurdu.
    if (range.preset !== 'custom') setNowTick(t => t + 1);
    else if (!changed) void staticQ.refetch();
  };
  const reset = () => {
    const empty = { service: '', cluster: '', search: '', severity: 0, traceId: '', spanId: '', hasTrace: false, pattern: '', team: '' };
    const kept = keepPinned(filters); // v0.10.1854 — sabit haplar sıfırlamada kalır
    setDraft(empty); setFilter(empty); setFilters(kept); setPillDraft(null); resetPaging();
    writeUrl(empty, kept);
  };
  // v0.10.440 (B3) — sayfa-yerel ↻: göreli preset'in penceresi SON range
  // değişiminde donar; tık pencereyi şimdiye taşır (nowTick memo bağımlılığı),
  // özel aralıkta pencere sabittir → yalnız yeniden sorgular. Cursor sıfırlanır
  // (v0.7.81). Otomatik aralık YOK — yalnız tık. v0.10.1498: Search ile aynı
  // düğmede (LogsQueryBar), taslak = uygulanan iken; canlı kuyrukta çizilmez.
  const refresh = () => {
    resetPaging(); if (range.preset === 'custom') void staticQ.refetch(); else setNowTick(t => t + 1);
  };
  const draftPills = pillDraft ?? filters;
  const pillsDirty = pillDraft !== null && !samePills(pillDraft, filters);
  const draftDirty = isDraftDirty(draft, filter) || pillsDirty;
  // v0.10.1498 — KQL kutusunda çıplak bir trace id → "trace olarak süz"
  // önerisi (Trace ID kutusu artık + Filter ▾ içinde). Tık kutuyu boşaltır,
  // id'yi trace kilidine yazar ve uygular (Search ile aynı yol).
  const traceHint = bareTraceIdOf(draft.search);
  const applyTraceHint = () => {
    const next = { ...draft, search: '', traceId: traceHint, spanId: '' };
    resetPaging(); setDraft(next); setFilter(next); writeUrl(next, filters);
  };

  // Commit a new pill set: state + paging + URL in one step. Every
  // pill mutation (add/negate/disable/remove) is an auto-apply —
  // same as the old toggleSearchClause behaviour.
  const applyPills = (next: LogFilter[]) => {
    setFilters(next);
    resetPaging();
    writeUrl(filter, next);
  };
  // Filtre çubuğu FAZ 4 — ANINDA uygulayan yollar (alan paneli, satır + / −, f / e,
  // + Filter ▾ Takımım …) uygulanan kümeye yazar; bekleyen bir çip taslağı varsa aynı
  // değişiklik taslağa da işlenir (taslak kaybolmaz, uygulanmadı işareti sürer).
  const applyPillsNow = (fn: (cur: LogFilter[]) => LogFilter[]) => {
    applyPills(fn(filters));
    if (pillDraft) setPillDraft(fn(pillDraft));
  };
  // Hap satırındaki çip düzenlemeleri (ters / kapat / sabitle / sil / düzenle /
  // Tümünü temizle) ve + Filter ▾ → alan süzgeci TASLAĞA.
  const editPills = (fn: (cur: LogFilter[]) => LogFilter[]) => setPillDraft(d => fn(d ?? filters));

  // Expanded-row KvRow click-to-filter handlers (v0.5.229 →
  // Discover pills). Operator clicks ⊕ on any attribute → adds a
  // pill; ⊖ → adds a negated pill. Toggle semantics (same polarity
  // removes, opposite flips) live in lib/logFilters.ts.
  const addFromRow      = (key: string, value: string) => { noteFieldUse(key); applyPillsNow(fs => toggleFilter(fs, key, value, false)); };
  // v0.9.1217 — varlık pill'i (alan paneli ∃ düğmeleri).
  const existsFromPanel = (key: string, negated: boolean) => { noteFieldUse(key); applyPillsNow(fs => toggleExistsFilter(fs, key, negated)); };
  const excludeFromRow  = (key: string, value: string) => { noteFieldUse(key); applyPillsNow(fs => toggleFilter(fs, key, value, true)); };
  // v0.8.406 — trace-only toggle. Auto-applies (facet-chip semantics,
  // not draft/Search): state + paging + URL in one step so Copy link
  // reproduces the view.
  const toggleHasTrace = () => {
    const next = { ...filter, hasTrace: !filter.hasTrace };
    setFilter(next); setDraft(d => ({ ...d, hasTrace: next.hasTrace }));
    resetPaging();
    writeUrl(next, filters);
  };
  const clearTraceLock = () => {
    const next = { ...filter, traceId: '', spanId: '' };
    setFilter(next); setDraft(d => ({ ...d, traceId: '', spanId: '' }));
    writeUrl(next, filters);
  };
  // v0.10.1071 — desen çipinin ×'i: yalnız deseni kaldırır; serbest metin,
  // pill'ler ve pencere durur (trace kilidinin "✕ Clear"ı gibi oto-uygula).
  const clearPattern = () => {
    const next = { ...filter, pattern: '' };
    setFilter(next); setDraft(d => ({ ...d, pattern: '' }));
    resetPaging();
    writeUrl(next, filters);
  };
  // v0.10.1477 — takım süzgeci (oto-uygula, desen çipiyle aynı). v0.10.1855 —
  // otomatik varsayılan kalktı (yerine scope=mine); elle süzgeç olarak kalır.
  const setTeam = (team: string) => {
    const t = team.trim();
    const next = { ...filter, team: t };
    setFilter(next); setDraft(d => ({ ...d, team: t }));
    resetPaging();
    writeUrl(next, filters);
  };
  const clearTeam = () => {
    setTeamPickerOpen(false);
    setTeam('');
  };
  // v0.10.1855 — kapsam değişince (mine ⇄ all, servis seçimi) yeni sonuç kümesi:
  // cursor sıfırlanır (v0.7.81 kuralı).
  const prevScopeRef = useRef(scopeParam);
  useEffect(() => {
    if (prevScopeRef.current !== scopeParam) { prevScopeRef.current = scopeParam; resetPagingFx(); }
  }, [scopeParam]);
  // v0.10.1880 (dilim 3.1) — satır tıkı / Enter detay ÇEKMECESİNİ açar (satır
  // içi genişleme /logs'ta kalktı; servis sekmesi / pod / trace panelleri aynen).
  // Log Search v2 S2 — `withContext`: satır içi açılımın "Çevre loglar" düğmesi;
  // çekmece o kaydın çevre bölümü AÇIK açılır (istek yalnız bu tıkla, uç aynı).
  // Başka her açılış (j/k, ↑/↓, çevre satırı) bölümü kapalı başlatır.
  const [ctxPivotKey, setCtxPivotKey] = useState<string | null>(null);
  const openRow = (l: LogRow, withContext = false) => {
    const key = `${l.timestamp}.${l.id}`;
    docResolvedRef.current = key; setDocMiss(false);
    setDocRow(l); ensureFullDoc(l);
    setCtxPivotKey(withContext ? key : null);
    setDocParam(key);
  };
  const openContext = (l: LogRow) => openRow(l, true);
  // v0.10.1970 (operatör: "logs sayfasında drawer açılıyor, inline'dı eskiden, daha iyi") — satır tıkı /
  // Enter yeniden SATIR İÇİ genişlemedir (1880 öncesi). Dar okunmuş satır açılınca tam doküman (tek `ids`
  // sorgusu). Çekmece yalnız paylaşılan `?doc=` bağlantısı ve çevre loglardan açılan kayıt için kalır.
  const toggleRow = (id: number) => {
    const opening = !expanded.has(id);
    setExpanded(prev => { const n = new Set(prev); if (n.has(id)) n.delete(id); else n.add(id); return n; });
    const row = opening ? loadedRows.find(r => r.id === id) : undefined;
    if (row) ensureFullDoc(row);
  };
  const closeRow = () => {
    setCtxPivotKey(null);
    setSearchParams(prev => { const n = new URLSearchParams(prev); n.delete('doc'); n.delete('docsvc'); return n; }, { replace: true });
  };

  // Static view renders the ACCUMULATED rows; the raw page in
  // `data` only feeds total/nextCursor/empty-state checks. Falls
  // back to the page rows in the one render before the
  // accumulator effect fills (or while a placeholder shows the
  // previous slice during a filter change).
  const loadedRows = live ? (data?.logs ?? []) : (accRows.length > 0 ? accRows : (data?.logs ?? []));
  // v0.9.294 — "narrow within results": a LOCAL filter over the rows
  // already in the page. Zero backend calls; today every narrowing is a
  // full round trip, and at 10B docs/day the cheapest query is the one
  // you don't send. Labelled explicitly below — a local subset read as
  // a window-wide answer would be the worst kind of wrong here.
  // v0.10.1882 (dilim 3.3) — "Yalnız kritik hatalar": yüklenen örnek içinde
  // (kaynak tükenmesi ya da FATAL; sunucu özeti `exception.critical`). Yeni sorgu
  // yok — narrow gibi okuma yardımı, URL'ye girmez.
  const [critOnly, setCritOnly] = useState(false);
  // v0.10.1884 (dilim 3.5) — "Trace'e göre grupla" (URL `group=trace`): yüklenen
  // örnek içinde, istemcide; canlı kuyrukta yok. Gruplar ilk satır sırasıyla,
  // trace'siz satırlar en sonda.
  const groupMode = live ? '' : parseLogsGroup(searchParams.get('group'));
  const setGroupMode = (on: boolean) => {
    setPage(0);
    setSearchParams(prev => { const n = new URLSearchParams(prev); if (on) n.set('group', 'trace'); else n.delete('group'); return n; }, { replace: true });
  };
  const grouped = useMemo(() => {
    const n = narrowLoaded(loadedRows, narrow);
    const f = critOnly ? n.filter(r => r.exception?.critical) : n;
    return groupMode === 'trace' ? groupRowsByTrace(f) : { rows: f, counts: null };
  }, [loadedRows, narrow, critOnly, groupMode]);
  const logs = grouped.rows;
  const hasExceptions = useMemo(() => loadedRows.some(r => r.exception), [loadedRows]);
  // v0.10.1880 — `?doc=` çözümü liste yerleşince (yüklü satırda istek yok).
  const docListSettled = live || data !== undefined || !logsListEnabled(view, live, scopeGate);
  // 2026-11-21 — uzak çözüm useLogsContext'e taşındı: effect yalnız KARAR
  // verir (yerel satır mı, uzak istek mi); istek RQ'da, doc değişince
  // uçuştaki istek kesilir ve eski cevap yeni doc'un çekmecesine düşemez.
  const [docRemote, setDocRemote] = useState<DocRemote | null>(null);
  // Yalnız doc / liste-yerleşti değişiminde koşar; o anki satırlar, URL ve env
  // useEffectEvent'ten okunur.
  const resolveDoc = useEffectEvent((docRaw: string | null, docListSettled: boolean) => {
    if (!docRaw) { docResolvedRef.current = ''; setDocRow(null); setDocRemote(null); return; }
    // Liste henüz yükleniyorsa bekle: satır listedeyse İSTEK YOK (v0.10.1880).
    if (!docListSettled || docResolvedRef.current === docRaw) return;
    docResolvedRef.current = docRaw;
    setDocRemote(null);
    const parsed = parseDocParam(docRaw);
    if (!parsed) { setDocMiss('miss'); return; }
    const local = loadedRows.find(r => r.id === parsed.id && r.timestamp === parsed.ts);
    if (local) { setDocMiss(false); setDocRow(local); ensureFullDoc(local); return; }
    const svc = searchParams.get('docsvc') || undefined;
    setDocRemote({ raw: docRaw, id: parsed.id, params: { ts: parsed.ts, service: svc, env: env || undefined, n: 5 } });
  });
  useEffect(() => { resolveDoc(docRaw, docListSettled); }, [docRaw, docListSettled]);
  const docCtxQ = useLogsContext(docRemote?.params ?? null);
  const docHandledRef = useRef<object | null>(null);
  // Yalnız cevap gelince; o anki docRaw useEffectEvent'ten.
  const handleDocContext = useEffectEvent((docRemote: DocRemote | null, r: typeof docCtxQ.data, isError: boolean) => {
    if (!docRemote || docRemote.raw !== docRaw || docHandledRef.current === docRemote) return;
    if (isError) { docHandledRef.current = docRemote; setDocMiss('degraded'); return; } // okunamadı, "kayıt yok" değil
    if (!r) return;
    docHandledRef.current = docRemote;
    if (r.degraded) { setDocMiss('degraded'); return; } // v0.10.420 — "kayıt yok" değil "backend yavaş"
    const rows = [...(r.before ?? []), ...(r.after ?? [])];
    const hit = rows.find(x => x.id === docRemote.id);
    if (hit) { setDocMiss(false); setDocRow(hit); ensureFullDoc(hit); } else setDocMiss('miss');
  });
  useEffect(() => { handleDocContext(docRemote, docCtxQ.data, docCtxQ.isError); }, [docRemote, docCtxQ.data, docCtxQ.isError]);
  // v0.10.1856 (dilim 2.5) — yüklenen örnekte doluluğu ≥ %80 olan iş alanları
  // kolon olur (yalnız kayıtlı tercih yokken, yalnız ES). Görünüm-yerel: URL'ye
  // ve tercihe yazılmaz; operatör kolonlara dokununca açık tercihe dönüşür.
  const smartCols = useMemo(
    () => (smartEligible && fieldsBackend === 'elasticsearch' ? smartBusinessColumns(bizDefs, loadedRows) : []),
    [smartEligible, fieldsBackend, bizDefs, loadedRows]);
  const viewCols = useMemo(() => canonicalLogColumns(withSmartColumns(logCols, smartCols)), [logCols, smartCols]);
  // v0.10.1856 — düzenleme GÖRÜNEN küme üzerinde (akıllı kolon kaldırılabilir).
  const removeColumn = (id: string) => changeCols(viewCols.filter(c => c !== id));
  // Eklenen sütun "Popüler alanlar" sayacına yazılır (lib/logFieldUsage).
  const editCols = (next: string[]) => {
    for (const c of next) if (!viewCols.includes(c)) noteFieldUse(c);
    changeCols(next);
  };
  const toggleColumn = (id: string) => {
    if (!viewCols.includes(logColumnIdOf(id))) noteFieldUse(id);
    changeCols(toggleLogColumn(viewCols, id));
  };
  // v0.9.302 — export what is ALREADY loaded (⋯ menüsünde, v0.10.1498). Zero
  // backend calls; exports what the operator SEES, local narrow included.
  const exportLoaded = (kind: 'csv' | 'ndjson') => {
    // 2026-12-31 — ekrandaki sütunlar; açılmış satırın tam dokümanı varsa o yazılır.
    const rows = logs.map(r => { const f = fullDocs[r.id]; return f && f !== 'error' ? f : r; });
    if (kind === 'csv') downloadText(logsToCSV(rows, viewCols), exportFilename('csv'), 'text/csv;charset=utf-8');
    else downloadText(logsToNDJSON(rows), exportFilename('ndjson'), 'application/x-ndjson');
  };
  // v0.9.574 — Kibana derin linki: servis / trace-id / arama + pencere.
  // v0.10.1071 / v0.10.1477 — desen ve takım süzgeci taşınamaz (yüklem/değerler
  // sunucuda); "aynı dilim" sözü tutmayacaksa bağlantı yok. Settings → Kibana
  // boşsa buildKibanaURL null döner. 2026-12-31 — bağlantının kendi yazıcısı
  // (KQL ya da Lucene) ve tablonun sütunları; Coremetry sorgusu değişmez.
  const kibanaHref = useMemo(() => {
    if (filter.pattern || filter.team || scopeParam) return null;
    const { language, query } = buildKibanaQuery({ ...filter, pills: filters, lucene: lang === 'lucene' });
    return buildKibanaURL(kibana, {
      fromNs: from ?? undefined, toNs: to ?? undefined, kql: query, language,
      columns: kibanaColumns(viewCols, loadedRows, fields),
    });
  }, [filter, filters, scopeParam, lang, kibana, from, to, viewCols, loadedRows, fields]);
  // v0.10.1899 (Log Search Faz 5 dilim 5.2) — paylaşılan link göndericinin
  // gördüğü tabloyu taşır (URL'de olmayan görünüm anahtarları linke eklenir).
  const shareView = useMemo(() => ({ display, sample, cols: viewCols, range }), [display, sample, viewCols, range]);
  // v0.10.1831 — liste satırları SAYMAZ (skipTotal, ES track_total_hits:false):
  // pencere toplamı histogramın seviye bantlarından (aynı süzgeç), kırılım
  // seviye değilse seviye sayımından tabana göre. Bilinmiyorsa undefined —
  // "N hits" yerine "≥ yüklenen" yazılır (uydurulmaz).
  const windowTotal = useMemo<number | undefined>(() => {
    if (breakdown === 'severity' && histTotals) return histTotals.reduce((a, t) => a + t.total, 0);
    if (!chipsFromHistogram && !facetLoading && volumeQ.data) return windowCountAtFloor(facetCounts, filter.severity);
    return undefined;
  }, [breakdown, histTotals, chipsFromHistogram, facetLoading, volumeQ.data, facetCounts, filter.severity]);
  const total = windowTotal ?? 0;
  // v0.10.1853 (dilim 2.2) — kenar çubuğu "İş alanları": Settings tanımları
  // eşlemedeki gerçek alana çözülür (CH log yolunda eşleme boş → bölüm gizli).
  const businessDefs = searchSettingsQ.data?.businessFields;
  const businessFields = useMemo(() => resolveBusinessFields(businessDefs, fields, fieldsTotal),
    [businessDefs, fields, fieldsTotal]);

  // j/k row navigation — same pattern as /services and /traces.
  // Enter / o on the selected row toggles the expansion
  // (matches the existing click behaviour), Esc clears the
  // selection. The hook scrolls the active row into view via
  // [data-row-idx], which we set on the LogRowR below.
  // v0.10.967 — tablo standardı T12 (dilim 5): tabloda GÖRÜNEN satırlar.
  // Yükleniyor / hata anında boş: başarısız bir yenilemede birikmiş eski
  // satırlar (accRows) hatanın üstünde sessizce kalmaz — eskiden de tablo
  // o anda hiç çizilmiyordu. j/k aynı diziyi gezer (görünmeyen satır seçilmez).
  // v0.10.1830 — canlı kuyruk sayfalanmaz (kendi kayan tamponu); statik
  // listede yalnız geçerli sayfa çizilir (j/k da onu gezer).
  const paged = useMemo(() => pageSlice(data ? logs : NO_LOGS, live ? 0 : page, live ? Number.MAX_SAFE_INTEGER : display.pageSize),
    [data, logs, live, page, display.pageSize]);
  // v0.10.2238 — "Load more" düğmesi ve kaydırma nöbetçisi AYNI işleyici
  // (aynı imleç, aynı `sample`). Otomatik yalnız geçmiş (sayfalı) görünümde;
  // canlı kuyruk kendi tamponunu yürütür, burada hiç tetik yok.
  const nextCursor = data?.nextCursor ?? '';
  const loadNext = () => { if (nextCursor) { setPage(Math.floor(logs.length / display.pageSize)); setCursor(nextCursor); } };
  const { active: autoLoadActive, capped: autoLoadCapped, sentinelRef: autoLoadSentinelRef } = useAutoLoadMore({
    enabled: !live && view === 'logs' && !!nextCursor && paged.page === paged.pages - 1,
    busy: staticQ.isFetching, failed: staticQ.isError, loaded: logs.length, onLoad: loadNext,
  });
  const shownLogs = useMemo(
    () => paged.rows.map(r => { const f = fullDocs[r.id]; return f && f !== 'error' ? f : r; }),
    [paged.rows, fullDocs]);
  const tableNav = useTableNav<LogRow>(shownLogs, {
    onOpen: (l) => toggleRow(l.id),
    pageId: 'logs',
  });
  // Çekmece açıkken j/k seçimi çekmeceyi taşır (mockup ↑/↓ "Önceki (k) / Sonraki (j)").
  const navSel = tableNav.selectedItem;
  const navSelId = navSel?.id;
  // Yalnız seçim değişiminde; o anki doc / satır useEffectEvent'ten.
  const followNavSelection = useEffectEvent(() => {
    if (!docRaw || !navSel || navSel.id === docRow?.id) return;
    openRow(navSel);
  });
  useEffect(() => { followNavSelection(); }, [navSelId]);
  // v0.10.1883 (dilim 3.4) — görünen sayfanın trace çipleri: TEK önizleme
  // isteği (ClickHouse MV), satırlar geldikten sonra; canlı kuyrukta yok.
  const tracePreviewItems = useMemo(() => {
    if (live) return [];
    const latest = new Map<string, number>();
    for (const r of shownLogs) if (r.traceId && (latest.get(r.traceId) ?? 0) < r.timestamp) latest.set(r.traceId, r.timestamp);
    return [...latest].map(([id, tsNs]) => ({ id, tsNs }));
  }, [shownLogs, live]);
  const previewQ = useLogsTracePreview(tracePreviewItems, !!data && !scopeGate);
  const tracePreviews = previewQ.data?.traces;
  const previewT0 = useRef<number | null>(null);
  const [tracePhase, setTracePhase] = useState<LoadPhase | null>(null);
  useEffect(() => {
    if (previewQ.isFetching) { if (previewT0.current === null) previewT0.current = performance.now(); setTracePhase({ state: 'loading' }); return; }
    if (previewT0.current === null) return;
    const ms = performance.now() - previewT0.current;
    previewT0.current = null;
    setTracePhase(previewQ.isError ? { state: 'error' } : { state: 'done', timing: { clientMs: ms } });
  }, [previewQ.isFetching, previewQ.isError]);
  // v0.10.1889 — `view` verilirse görünüm aynı URL yazımında değişir
  // (birleşik görünümden "Bu trace'e filtrele" → Logs).
  const filterToTrace = (tid: string, view?: LogsView) => {
    const next = { ...filter, traceId: tid, spanId: '' };
    resetPaging(); setFilter(next); setDraft(d => ({ ...d, traceId: tid, spanId: '' })); writeUrl(next, filters, undefined, view);
  };
  const sheetFull = docRow ? fullDocs[docRow.id] : undefined;
  const sheetRow = sheetFull && sheetFull !== 'error' ? sheetFull : docRow;
  const sheetFullState: 'loading' | 'error' | undefined = docRow?.partial
    ? (sheetFull === 'error' ? 'error' : sheetFull ? undefined : 'loading') : undefined;
  // Log Search 6.3 — "Bu logları açıkla": kullanıcının AÇTIĞI satırlar (satır
  // içi + çekmece) seçim sayılır; istek yalnız tıkla (LogsExplainControl, S16).
  const openedRows = useMemo(() => {
    const out: LogRow[] = sheetRow ? [sheetRow] : [];
    if (expanded.size > 0) {
      for (const r of loadedRows) {
        if (!expanded.has(r.id)) continue;
        const full = fullDocs[r.id];
        out.push(full && full !== 'error' ? full : r);
      }
    }
    return out;
  }, [sheetRow, expanded, loadedRows, fullDocs]);
  // 2026-12-19 (S16) — "Logları açıkla" bağlamı: süzgeç + pencere + açılan
  // satırlar (eski "Bu logları açıkla"nın seçimi) + seçili desen. İstek yalnız tıkla.
  const explainCtx = useMemo<LogsExplainContext>(() => ({
    service: filter.service || undefined, cluster: filter.cluster || undefined, env: env || undefined,
    search: compiledSearch || undefined, lang: lang || undefined, team: filter.team || undefined,
    mine: scopeParam === 'mine', traceId: filter.traceId || undefined, spanId: filter.spanId || undefined,
    pattern: filter.pattern || undefined, severity: filter.severity > 0 ? filter.severity : undefined,
    fromNs: from ?? undefined, toNs: to ?? undefined,
    rows: explainRowsOf(openedRows), patternPick,
  }), [filter.service, filter.cluster, env, compiledSearch, lang, filter.team, scopeParam, filter.traceId, filter.spanId, filter.pattern, filter.severity, from, to, openedRows, patternPick]);
  const sheetStep = (dir: -1 | 1) => {
    if (!docRow) return;
    const n = neighborRow(shownLogs, docRow.id, dir);
    if (!n) return;
    tableNav.setSelected(shownLogs.indexOf(n));
    openRow(n);
  };
  const sheetSubject = useMemo(() => (sheetRow && !sheetRow.origin ? logLineSubjectOf(sheetRow) : null), [sheetRow]);
  // v0.10.1857 (Log Search Faz 2 dilim 2.6) — seçili satırda f / e / t
  // (pages/logs/logsKeys.ts). Yalnız /logs bağlıyken kayıtlı (sayfa ömrü);
  // satır seçili değilse no-op ve tuş tarayıcıya kalır. `?` yardım ekranı
  // bu kayıtları listeler (lib/keyboard listShortcuts).
  const navigate = useNavigate();
  const runRowKey = (key: 'f' | 'e' | 't', e: KeyboardEvent) => {
    const a = logRowKeyAction(key, tableNav.selectedItem, filters);
    if (a.kind === 'none') return;
    e.preventDefault();
    if (a.kind === 'pills') {
      const row = tableNav.selectedItem;
      applyPillsNow(fs => { const r = logRowKeyAction(key, row, fs); return r.kind === 'pills' ? r.next : fs; });
    }
    // v0.10.1889 (3.6) — t: trace sayfası yerine birleşik görünüm (trace + loglar).
    else openTraceView(a.traceId, tableNav.selectedItem?.timestamp);
  };
  useShortcuts([
    { keys: 'f', label: t('logs.x.sc.filterSvc', uiLang), group: 'Logs', handler: e => runRowKey('f', e) },
    { keys: 'e', label: t('logs.x.sc.excludeSvc', uiLang), group: 'Logs', handler: e => runRowKey('e', e) },
    { keys: 't', label: t('logs.x.sc.openTrace', uiLang), group: 'Logs', handler: e => runRowKey('t', e) },
  ], [tableNav.selectedItem, filters, pillDraft, uiLang]);
  // "Filtreleri temizle" (yerel daraltma) kendini kaldırınca odak kutuya döner.
  const narrowRef = useRef<HTMLInputElement>(null);

  // v0.10.967 — tablo standardı T12 (dilim 5, P-1): yükleniyor / hata /
  // yavaş backend / boş / yerel daraltma "eşleşme yok" tablonun İÇİNDE,
  // başlık kalır. Kapılar ve sıra eskisiyle aynı (v0.10.415/416/420
  // yorumları aşağıda yerinde). Eski kutuların eylemleri kaybolmadı:
  // "↻ Retry" → onRetry (aynı staticQ.refetch), "Clear filters" / sunucu
  // metni / KQL örneği / span filtresini kaldır bağlantısı / system stats
  // linki `detail` yuvasında. Yavaş backend bandı (rozet) tablonun üstünde
  // kalır; boş satırı artık hata türü (⚠ + Retry, "boş sonuç değil").
  const queryErr = parseLogQueryError(staticQ.error); // v0.10.1818
  const logsState: Omit<DataTableStateProps<LogRow>, 'dt' | 'leading' | 'trailing'> =
    !live && rowsCanceled ? {
      kind: 'error',
      message: t('logs.x.canceled', uiLang),
      onRetry: () => { setRowsCanceled(false); void staticQ.refetch(); },
    }
    : data === undefined ? { kind: 'loading', skeletonRows: 12 }
    // v0.9.215 — the error leg of the tri-state used to render NOTHING:
    // data===null fell through every branch, so a rejected query (malformed
    // KQL, ES timeout, backend down) left a blank page under the toolbar.
    // The operator reads that as "no logs", not "your query didn't run".
    : data === null ? {
      kind: 'error',
      // v0.10.1818 — sözdizimi reddi artık 400 {error, pos, detail}: başlık
      // operatör cümlesi, kutuda arka ucun gerekçe cümlesi (ham JSON değil).
      // Başka hata: türüne göre düz cümle, ham metin altta (lib/readError).
      message: queryErr?.error,
      error: queryErr ? undefined : staticQ.error,
      onRetry: () => void staticQ.refetch(),
      detail: (
        <div style={{ color: 'var(--text2)' }}>
          {queryErr && (
            <div className="mono" style={{
              marginTop: 8, padding: '6px 9px', fontSize: 11.5,
              background: 'var(--bg2)', border: '1px solid var(--border)',
              borderRadius: 6, color: 'var(--err)', whiteSpace: 'pre-wrap',
              overflowWrap: 'anywhere',
            }}>
              {[queryErr.detail, queryErr.raw].filter(Boolean).join('\n') || queryErr.error}
            </div>
          )}
          <div style={{ marginTop: 8 }}>
            {queryErr?.field && sortKeys.some(k => k.field === queryErr.field) ? (
              // v0.10.1833 — sıralama reddi: sözdizimi öğüdü değil, kaldırma eylemi.
              <Button variant="ghost" size="sm"
                onClick={() => setSortKeys(sortKeys.filter(k => k.field !== queryErr.field))}>
                {tf('logs.x.removeSort', uiLang, { field: queryErr.field })}
              </Button>
            ) : readErrorKind(staticQ.error) === 'other' && (<>
            {uiTIn(uiLang, 'ui.m.mostOftenTheSearchTextIsnt')}<code>level:error AND service.name:"checkout"</code>{uiTIn(uiLang, 'ui.m.orClearTheSearchBoxTo')}
            </>)}
          </div>
          <div style={{ marginTop: 8 }}>
            <Button variant="ghost" size="sm" onClick={reset}>{uiTIn(uiLang, 'ui.m.clearFilters')}</Button>
          </div>
        </div>
      ),
    }
    // v0.10.415 (B1) — degraded boş durum: "No logs found" YALAN olurdu.
    // v0.10.420 — kapı YÜKLENEN satırlar: narrow her şeyi süzdüyse kendi
    // durumu var (aşağıdaki no-match); burada boş durum çizilmez.
    : data && loadedRows.length === 0 && !live && !!staticQ.data?.degraded ? {
      kind: 'error',
      message: tf('logs.x.slowList', uiLang, { reason: staticQ.data?.reason ?? 'log backend slow/unreachable' }),
      onRetry: () => void staticQ.refetch(),
    }
    : data && loadedRows.length === 0 && (live || !staticQ.data?.degraded) ? (
      // v0.10.416 (B2) — canlı kuyruk ileri-yönlü: tamamlanmış bir trace
      // yeni satır üretmez; "backend'de kaydı yok" teşhisi burada yalan olurdu.
      filter.traceId && live ? {
        kind: 'empty',
        message: t('logs.x.liveTrace', uiLang),
      }
      // v0.10.420 — canlı kuyruk ileri-yönlü; "pencereyi genişlet" öğüdü
      // burada anlamsız (akış from/to taşımaz).
      : live ? {
        kind: 'empty',
        message: t('logs.x.liveWait', uiLang),
      }
      : filter.traceId ? {
        kind: 'empty',
        message: t('logs.x.noTraceLogs', uiLang),
        // "removing the span filter" kendini kaldıran bir eylem: tık spanId'yi
        // boşaltır, detail (açıklama) yerinde kalır ama bağlantı gider —
        // yuva yeniden bağlansın ki odak <body>'ye düşmesin.
        detailKey: filter.spanId ? 'span' : 'trace',
        detail: (
          <div style={{ color: 'var(--text2)' }}>
            {uiTIn(uiLang, 'ui.m.theTraceExistsInCoremetryBut')}
            <ul style={{ marginTop: 8, paddingLeft: 18, lineHeight: 1.6, textAlign: 'left', display: 'inline-block' }}>
              <li>{uiTIn(uiLang, 'ui.m.theApplicationEmittedNoLogLines')}</li>
              <li>{uiTIn(uiLang, 'ui.m.theLogShipperFilebeatOtelCollector')}</li>
            </ul>
            {filter.spanId && <div>{uiTIn(uiLang, 'ui.m.youAlsoFilteredBySpanTry')} <a href="#" onClick={e => { e.preventDefault(); const next = { ...filter, spanId: '' }; setFilter(next); setDraft(d => ({ ...d, spanId: '' })); }}>{uiTIn(uiLang, 'ui.m.removingTheSpanFilter')}</a> {uiTIn(uiLang, 'ui.m.toSeeAllLogsForThe')}</div>}
          </div>
        ),
      }
      : {
        kind: 'empty',
        message: t('logs.x.noLogs', uiLang),
        detail: (
          <div style={{ color: 'var(--text2)' }}>
            {uiTIn(uiLang, 'ui.m.widenTheTimeRangeDropThe')}<code>COREMETRY_LOGS_BACKEND</code>{uiTIn(uiLang, 'ui.m.mayBeMisconfiguredCheck')} <Link to="/system/stats" style={{ color: 'var(--accent2)' }}>{uiTIn(uiLang, 'ui.m.systemStats')}</Link>.
          </div>
        ),
      }
    )
    // A local filter that hides everything must not read as "no logs
    // exist" — that state belongs to the query, not to this reading aid.
    // no-match yalnız YÜKLENEN satırlar varken (kaynak dolu, süzgeç eledi).
    : {
      kind: 'no-match',
      message: tf('logs.x.narrowNone', uiLang, { n: countText(loadedRows.length, uiLang), term: narrow.trim() }),
      onClearFilters: () => setNarrow(''),
      returnFocusRef: narrowRef,
    };

  // v0.10.1501 — "N hits": liste sorgusunun toplamı (ES track_total_hits
  // tavanında alt sınır → "10,000+"; CH'de gerçek count()). Pager'ın `count`
  // beyanıyla aynı kaynak. Desen görünümünde ve canlı kuyrukta liste koşmaz →
  // sayı yok (uydurulmaz).
  const hitsLabel = !live && staticQ.data && view === 'logs'
    ? (windowTotal !== undefined
      ? uiTIn(uiLang, 'ui.m.hitsN', { n: (windowTotal >= 1e6 ? compactText : countText)(windowTotal, uiLang) }) // tam sayı ipucunda
      : `≥ ${uiTIn(uiLang, 'ui.m.hitsN', { n: countText(loadedRows.length, uiLang) })}`)
    : '';

  // Level facet chips (prototype LogsView .logbar/.facet/.lvl).
  // Each chip drives the EXISTING min-severity filter
  // (filter.severity) and carries a live count from the
  // per-severity timeseries query. Clicking a chip commits
  // its severity floor immediately + resets paging (facet =
  // a filter action, Kibana-style); clicking the active chip
  // (or All) returns to All severities. Active chip = accent
  // ring. The level label renders as the canonical severity
  // badge so the operator's colour memory carries over from
  // the table + histogram. (Replaces the old severity
  // <select> in the toolbar.)
  // v0.10.1501 (Discover dilim 3) — ayrı seviye satırı kalktı: çipler histogram
  // başlığının sol yuvasında (headerLeft), "N hits" ile yan yana.
  const levelChips = (() => {
    // The active chip = the highest-severity chip whose floor
    // is ≤ the current severity floor, so e.g. severity=17
    // lights ERROR, severity=9 lights INFO. 0 = All.
    const activeKey = filter.severity <= 0 ? 'all'
      : (LVL_FACETS.find(f => filter.severity >= f.min)?.key ?? 'all');
    const setSeverity = (min: number) => {
      const next = min === filter.severity ? 0 : min; // toggle off → All
      setFilter(f => ({ ...f, severity: next }));
      setDraft(d => ({ ...d, severity: next }));
      // v0.8.546 — the chip has to reach the URL like every other
      // filter does; without this the level lives only in memory and
      // Share copies a link that opens on All levels.
      writeUrl({ ...filter, severity: next }, filters);
      resetPaging();
    };
    // v0.10.924 — buton bütünlüğü Faz 2: elle boyanan
    // `span role=button` (chipBase/onStyle) yerine Chip atomu —
    // `active` aria-pressed'i de basıyor, Enter/Space yerel.
    // v0.10.925 — bileşen DEĞİL, render fonksiyonu: render içinde
    // tanımlanan bileşen her render'da yeni tiptir → çip yeniden
    // bağlanır ve klavyeyle seçince odak kaybolurdu.
    const levelChip = (keyName: string, count: number, title: string, children: ReactNode) => {
      const on = activeKey === keyName;
      return (
        <Chip key={keyName} pill active={on} className="ld-lv"
          title={facetLoading ? title : `${title} · ${countText(count, uiLang)}`}
          onClick={() => setSeverity(keyName === 'all' ? 0 : LVL_FACETS.find(f => f.key === keyName)!.min)}>
          {children}
          {/* 2026-12-31 — kısa sayı (tek başlık satırı); tam sayı ipucunda. "Tümü" yanındaki kayıt sayısını yinelemez. */}
          {!(keyName === 'all' && hitsLabel) && (
            <span className={`ld-lv-n ld-lv-n-${keyName}`}>{facetLoading ? '·' : compactText(count, uiLang)}</span>
          )}
        </Chip>
      );
    };
    return (
      <div role="group" aria-label={uiTIn(uiLang, 'ui.m.filterByLogLevel')} className="ld-levels">
        {levelChip('all', facetCounts.all, uiTIn(uiLang, 'ui.m.showAllSeverities'),
          <span>{uiTIn(uiLang, 'ui.m.all')}</span>)}
        {LVL_FACETS.map(f => levelChip(f.key, facetCounts[f.key] ?? 0,
          uiTIn(uiLang, 'ui.m.showLevelAbove', { a: f.label, b: f.min }),
          <span className={`ld-lv-${f.key}`}>{f.label}</span>))}
        {!volumeEnabled && (
          <span className="ld-levels-note">
            {uiTIn(uiLang, 'ui.m.countsNeedABoundedTimeRange')}
          </span>
        )}
        {(chipsFromHistogram ? histTotals === null : volumeQ.isError) && (
          <span className="ld-levels-note is-err">
            {uiTIn(uiLang, 'ui.m.levelCountsUnavailable')}
          </span>
        )}
      </div>
    );
  })();

  return (
    <>
      {/* Changing the time range MUST reset the keyset cursor: a token
          from the old window encodes time < staleCursorTime, so paging
          into a new (wider/shifted) window with a stale cursor silently
          drops every row newer than it from page 1. resetPaging mirrors
          the apply/reset/search/URL-sync handlers. (v0.7.81 fix) */}
      <Topbar title={tn('nav.logs')} range={range} onRangeChange={(r) => { setRange(r); resetPaging(); }} envApplies />
        {/* Liste şablonu FAZ 4 — LogsQueryBar = coremetry/ListPage (kabuk + sorgu çubuğu
            yuvaları, pages/logs/LogsQueryBar.tsx); sayfa gövdesi çocuk olarak aynen akar:
            hata satırı → doğal dil satırı → süzgeç satırı → rozetler → alan paneli +
            histogram + görünüm anahtarı + tablo (v0.10.1498 Discover sırası). */}
        <LogsQueryBar
          draft={draft} onDraft={setDraft}
          preferredServices={scopeNames} serviceMeta={serviceMeta}
          clusters={clusters} clustersPending={clustersQ.isLoading} onRetryClusters={isUnread(clustersQ) ? () => { void clustersQ.refetch(); } : undefined} autocompleteSince={autocompleteSince}
          fields={fields} fieldsTotal={fieldsTotal} fieldsFailed={fieldsFailed} history={historyTexts}
          queryLang={lang === 'lucene' ? 'lucene' : (staticQ.data?.queryLang ?? 'kql')}
          forcedLucene={lang === 'lucene'} onToggleLang={toggleLang}
          queryError={staticQ.isError ? queryErr : null} sentQuery={compiledSearch}
          lint={queryLint} onLint={setQueryLint}
          onApply={apply} onRefresh={refresh} dirty={draftDirty} to={to}
          live={live} onToggleLive={toggleLive} liveGap={liveGap}
          longSearch={longSearch} onCancel={cancelAll}
          filterRow={(
            <LogsFilterRow
              filter={filter}
              onClearTrace={clearTraceLock} onClearPattern={clearPattern} onToggleHasTrace={toggleHasTrace}
              myTeamName={myTeamName} teamGate={scopeGate || scopeParam === 'mine'}
              scope={scopeData?.available && scopeData.scoped && !filter.service && urlScope !== '' ? {
                mode: scopeParam === 'mine' ? 'mine' : 'all', count: scopeData.services.length + (scopeData.trimmed ?? 0), team: scopeData.team,
                onMine: () => setScopeMode('mine'), onAll: () => setScopeMode('all'),
              } : undefined}
              teamPickerOpen={teamPickerOpen} teamDraft={teamDraft} onTeamDraft={setTeamDraft}
              onToggleTeamPicker={() => { setTeamDraft(filter.team); setTeamPickerOpen(o => !o); }}
              onSetTeam={t => { setTeam(t); setTeamPickerOpen(false); }}
              onClearTeam={clearTeam}
              filters={draftPills} pending={pendingPills(draftPills, filters)} unapplied={pillsDirty} onPills={editPills} onApply={apply}
              fields={fields} types={fieldTypes} fieldsFailed={fieldsFailed}
              since={autocompleteSince}
              compiledSearch={compiledSearch}
              traceHint={traceHint} onUseTraceHint={applyTraceHint} />
          )}
          addFilter={(
            <LogsAddFilterMenu
              traceIdDraft={draft.traceId} onTraceIdDraft={v => setDraft({ ...draft, traceId: v })}
              onApply={apply}
              hasTrace={filter.hasTrace} onToggleHasTrace={toggleHasTrace}
              myTeamName={scopeGate ? '' : myTeamName} teamActive={!!filter.team}
              onApplyMyTeam={() => setTeam(myTeamName)}
              onAddPill={f => editPills(cur => [...cur, f])}
              since={autocompleteSince} fields={fields} types={fieldTypes} fieldsFailed={fieldsFailed} />
          )}
          saved={<SavedViewsBar page="logs" variant="compact" />}
          menus={(
            <>
              <LogsNLToggle open={nlOpen} onOpenChange={setNlOpen} />
              <LogsShareMenu kibanaHref={kibanaHref} view={shareView} /* v0.10.1899 (5.2) — link alıcıda aynı tabloyu açar */ />
              <Button variant="secondary" onClick={reset} title={t('logs.am.resetTitle', uiLang)}>{t('logs.am.reset', uiLang)}</Button>
            </>
          )}>
        {nlOpen && !live && (
          <LogsNLQueryRow fields={fields} onClose={() => setNlOpen(false)}
            onUse={(q, sev) => setDraft(d => applyNLToDraft(d, q, sev))} />
        )}
        <LogsNotices live={live} env={env} team={filter.team} severity={filter.severity} hasTrace={filter.hasTrace}
          scopeFallback={scopeDecision.kind === 'fallback-all' ? scopeDecision.reason : ''} /* v0.10.1868 */
          data={live ? liveNotes : staticQ.data} />
        {/* 2026-12-19 audit S10 (D7 a) — trace'te hata var, logda 0 ERROR: tek bilgi rozeti.
            Kapsam log sayımıyla aynı olmalı: tek servis, arama / desen / trace / cluster / takım yok. */}
        <LogsTraceErrorGap service={filter.service} env={env} from={from} to={to}
          errorLogs={facetCounts.error} totalLogs={facetCounts.all}
          enabled={!live && !scopeGate && !facetLoading && !compiledSearch && !filter.pattern && !filter.traceId
            && !filter.hasTrace && !filter.cluster && !filter.team} />

        {/* Fields panel (Discover revamp step 2) to the left of the
            histogram + table. Replaces the old "ƒ Fields" chip row —
            same discovery source (/api/logs/fields), but with
            Selected/Available grouping, per-field top-5 accordion
            (lazy fieldstats fetch on expand only), pill actions and
            add/remove-column. The right side keeps everything that
            was here before, unchanged. */}
        <div className="ld-body">
          <FieldSidebar
            open={fieldsOpen} onOpenChange={setFieldsOpen} externalToggle /* ☰ görünüm satırında */
            paused={scopeGate} /* v0.10.1857 — servis seçilmeden alan istatistiği yok (risk #2) */
            businessFields={businessFields}
            fields={fields}
            fieldsTotal={fieldsTotal}
            types={fieldTypes}
            noValues={fieldsData?.noValues}
            status={fieldsStatus}
            rows={loadedRows}
            canToggleColumn={isRemovableLogColumn}
            columns={viewCols}
            scope={fieldStatsScope}
            onToggleColumn={toggleColumn}
            onPillAdd={addFromRow}
            onPillExclude={excludeFromRow}
            onExists={existsFromPanel}
            windowTotal={total} />
          <div className="ld-main">

        {/* v0.9.1248 — kalıcı link çözülemedi notu: sessiz düşme yok. */}
        {docMiss && (
          <div style={{ fontSize: 11, color: 'var(--warn)', marginBottom: 8, display: 'flex', alignItems: 'center', gap: 8 }}>
            <span>{docMiss === 'degraded'
              ? t('logs.x.docDegraded', uiLang)
              : t('logs.x.docMissing', uiLang)}</span>
            <Button variant="secondary" size="sm" onClick={() => setDocMiss(false)}>×</Button>
          </div>
        )}
        {/* Severity-stacked histogram (v0.5.235) — spike of errors
            stands out against the background INFO traffic without
            reading the count column. Hidden when neither a time
            range nor a trace pin is set; renders nothing on
            empty data. */}
        {/* v0.9.431 — brush/çift-tık hook üzerinden; ns→sn çeviri burada
            (LogsHistogram sınır sözleşmesi ns, hook saniye alır). */}
        <LogsHistogram range={{ from, to, fallbackFrom, fallbackTo }} filter={{ ...filter, env, search: compiledSearch, lang: lang || undefined, scope: scopeParam }}
          onRangeSelect={(fromNs, toNs) => handleZoom(fromNs / 1e9, toNs / 1e9)}
          onZoomReset={handleZoomReset}
          breakdown={breakdown} onBreakdown={setBreakdown}
          onSeries={setHistTotals}
          onPhase={setHistPhase} cancelToken={histCancel} /* v0.10.1834 — akışlı yükleme */
          onSeriesPick={addFromRow} /* v0.10.503 (B8) — lejant ⊕ → pill */
          paused={scopeGate} /* v0.10.1855 — kapsam kararı beklenirken / servis seçilmeden fetch yok */
          regions={marks.regions} /* v0.10.1895 — işaretler */
          onRegionClick={rg => { const mk = marks.markers.find(x => x.key === rg.id); if (mk) zoomToMarker(mk.tsNs); }}
          chartHidden={chartHidden} onChartHidden={hideChart}
          height={96} /* v0.10.1501 — Discover yoğunluğu; diğer çağıranlar 140 */
          headerLeft={(
            <>
              {hitsLabel && <span className="ld-hits" data-testid="logs-hits" title={windowTotal !== undefined ? countText(windowTotal, uiLang) : undefined}>{hitsLabel}</span>}
              {levelChips}
            </>
          )} />
        {!chartHidden && marks.unread && <QueryErrorInline {...marks.unread} />}
        {!chartHidden && <HistogramMarkers markers={marks.markers} truncated={marks.truncated} onPick={mk => zoomToMarker(mk.tsNs)} />}

        {/* v0.10.1499 (Discover dilim 2) — görünüm anahtarı: Logs | Desenler |
            Şablonlar, mevcut `?panel=` üzerinde (yeni param yok, replace:true).
            Desen görünümleri satır tablosunun YERİNE oturur ve liste sorgusu
            o arada KOŞMAZ (logsListEnabled); histogram + seviye çipleri her
            görünümde bağlamdır. Canlı kuyrukta desen görünümleri kapalı. */}
        <div className="ld-viewbar">
          <ShadcnButton variant="outline" size="icon-sm" aria-pressed={fieldsOpen} onClick={() => setFieldsOpen(!fieldsOpen)}
            aria-label={t(fieldsOpen ? 'logs.x.hideFields' : 'logs.x.showFields', uiLang)} title={t(fieldsOpen ? 'logs.x.hideFields' : 'logs.x.showFields', uiLang)}
            data-testid="logs-fields-toggle"><PanelLeft /></ShadcnButton>
          <SegmentedControl<LogsView> aria-label={t('logs.x.view', uiLang)} size="sm"
            value={view} onChange={setView}
            options={[
              { value: 'logs', label: uiTIn(uiLang, 'ui.m.logs'), title: t('logs.x.rowsTable', uiLang) },
              { value: 'patterns', label: t('logs.x.patterns', uiLang), disabled: live, title: live ? t('logs.x.livePat', uiLang) : t('logs.x.patternsTitle', uiLang) },
              { value: 'templates', label: t('logs.x.templates', uiLang), disabled: live, title: live ? t('logs.x.liveTpl', uiLang) : t('logs.x.templatesTitle', uiLang) },
              // v0.10.1889 (3.6) — yalnız bir trace açıkken (URL `trace=`).
              ...(traceTarget ? [{ value: 'trace' as const, label: 'Trace', title: t('logs.x.waterfall', uiLang) }] : []),
            ]} />
          {/* Tablo araçları yalnız Logs görünümünde; desen görünümünün kendi "Açıkla"sı var. */}
          {view === 'logs' && (
            <LogsTableTools
              explain={<LogsExplainControl ctx={explainCtx} surface="logs" disabled={live || scopeGate} slim />}
              columns={viewCols} fields={fields} fieldsTotal={fieldsTotal} onColumns={editCols} fieldsStatus={fieldsStatus}
              display={<DisplayOptions value={display} onChange={setDisplay}
                order={live ? undefined : { asc, onToggleAsc: toggleAsc }}
                group={live ? undefined : { on: groupMode === 'trace', disabled: !data || loadedRows.length === 0, onChange: setGroupMode }}
                sample={{ value: sample, min: LOGS_SAMPLE_MIN, max: maxSample, onChange: n => {
                  resetPaging();
                  setSearchParams(prev => { const p = new URLSearchParams(prev); p.set('smp', String(n)); return p; }, { replace: true });
                  displayPref.save(viewToPref(display, n)); // v0.10.1832
                } }} />}
              exportCount={data ? logs.length : 0} onExport={exportLoaded} />
          )}
        </div>
        {view === 'trace' ? (
          traceTarget && (
            <TraceLogsView traceId={traceTarget.id} hintSec={traceTarget.hintSec}
              onFilter={tid => filterToTrace(tid, 'logs')}
              onClose={() => setView('logs')} />
          )
        ) : view !== 'logs' ? (
          <LogPatternsPanel embedded open={!scopeGate && searchSettingsQ.status !== 'pending'} onSearch={searchFromPattern} tab={view} insights={!!searchSettingsQ.data?.patternInsights} /* v0.10.1896 (4.2) — ayar açıkken eğilim + ilk görülme */
            compare={patternCompare} onCompare={setPatternCompare} /* v0.10.1897 (4.4) */
            params={{ ...filter, env, search: compiledSearch, lang: lang || undefined, scope: scopeParam, from: from ?? undefined, to: to ?? undefined }}
            picked={patternPick?.query} onPick={setPatternPick} /* S16 — "Bu desen" kapsamının seçimi */
            toolbar={(
              /* 2026-12-19 (S16) — eski "✨ Desenleri anlat" + AI DESEN ANLATIMI kutusu
                 yerine tek denetim; cevap CoSRE sohbet turu. */
              <LogsExplainControl ctx={explainCtx} surface="patterns" disabled={live || scopeGate} />
            )} />
        ) : (<>

        <LogsLoadedRow
          loadedCount={data ? loadedRows.length : 0} shownCount={data ? logs.length : 0}
          narrow={narrow} onNarrow={v => { setNarrow(v); setPage(0); }} narrowRef={narrowRef}
          critOnly={critOnly} critAvailable={hasExceptions || critOnly} onCritOnly={v => { setCritOnly(v); setPage(0); }}
          grouped={groupMode === 'trace'} onUngroup={() => setGroupMode(false)}>
          {!live && (
            <LoadStatus onCancel={cancelAll} items={[
              { key: 'rows', label: t('logs.x.rows', uiLang), phase: rowsPhase },
              { key: 'histogram', label: 'Histogram', phase: histPhase },
              { key: 'trace', label: t('logs.x.tracePreviewLoad', uiLang), phase: tracePhase },
              { key: 'fields', label: t('logs.x.fieldStats', uiLang), phase: fieldsPhase },
            ]} />
          )}
          <LogsKeyHints />
        </LogsLoadedRow>
        {/* v0.10.967 — tablo HER durumda (başlık kalır); durum satırı
            logsState'ten. Pager eskisi gibi yalnız satır varken. */}
        <LogTable logs={shownLogs} nav={tableNav} state={logsState}
          busy={!live && !cursor && staticQ.isPlaceholderData}
          display={display}
          columns={viewCols}
          onRemoveColumn={removeColumn}
          // v0.10.1833 — sunucu sıralaması (canlı kuyrukta yok: akış varış sırası)
          // + sürükle-bırak kolon sırası (changeCols: URL cols + sunucu tercihi).
          sort={live ? undefined : {
            keys: sortKeys, timeAsc: asc,
            onClick: (id, shift) => {
              if (!shift && id === 'time') {
                if (sortKeys.length > 0) setSortKeys([]); else toggleAsc();
                return;
              }
              setSortKeys(logsSortClick(sortKeys, id, shift));
            },
          }}
          onReorderColumns={changeCols}
          highlightTerms={highlightTerms}
          exceptions /* v0.10.1882 — rozet + satır içi katlı stack */
          groupHeader={grouped.counts ? (l, prev) => {
            const k = l.traceId || NO_TRACE_GROUP;
            if (prev && (prev.traceId || NO_TRACE_GROUP) === k) return null;
            const count = grouped.counts?.get(k) ?? 0;
            return k === NO_TRACE_GROUP ? (
              <span className="lt-group-text">{tf('logs.x.noTraceGroup', uiLang, { n: countText(count, uiLang) })}</span>
            ) : (
              <span className="lt-group-text">
                <TraceChip traceId={k} preview={tracePreviews?.[k]} href={traceHref(k)} onFilter={tid => filterToTrace(tid)} onOpen={tid => openTraceView(tid, l.timestamp)} />
                <span>{traceGroupSummary(tracePreviews?.[k], count, fmtTraceDuration, uiLang)}</span>
              </span>
            );
          } : undefined}
          renderTrace={l => (
            <TraceChip traceId={l.traceId} preview={tracePreviews?.[l.traceId]} href={traceHref(l.traceId)} /* v0.10.1968 — tık trace sayfasına */
              onFilter={tid => filterToTrace(tid)} onOpen={tid => openTraceView(tid, l.timestamp)} />
          )}
          expandedIds={expanded}
          onToggleExpand={toggleRow}
          extraExpanded={l => (l.partial ? (
            <span className="ld-note" role="status">
              {fullDocs[l.id] === 'error'
                ? t('logs.x.fullPartial', uiLang)
                : t('logs.x.fullLoadingShort', uiLang)}
            </span>
          ) : null)}
          onFilterAdd={addFromRow}
          onFilterExclude={excludeFromRow}
          onToggleColumn={toggleColumn}
          discover /* 2026-12-31 — ms'li zaman, satır içi alan süzme, açık kaynak alanları */
          onFieldExists={key => existsFromPanel(key, false)}
          onTracePeek={tid => setPeekTraceId(tid)}
          onContextOpen={openContext}
          permalink={l => buildDocPermalink(l, env)}
          />
        {/* Load more (v0.8.260 — replaced the Back/Next pager;
            keyset cursor mechanics unchanged underneath). Rows
            accumulate in accRows; the button advances the cursor
            to the response's nextCursor and the new page appends.
            Hidden during live tail (the live buffer owns its own
            moving window). v0.10.2238 — the sentinel above auto-loads
            the next page on scroll (useAutoLoadMore: one request in
            flight, not while hidden / after an error, stops at
            AUTO_LOAD_MAX_ROWS — then this button is the only way). */}
        {/* v0.9.1016 — paylaşılan sözleşme (v0.9.1014), cursor
            kipi. Kip bir görünüm tercihi DEĞİL veri modeli beyanı:
            bu sayfa keyset imleçle yürüyor, "sayfa 7'ye git"
            ifade edilemez (7'nin imleci ancak 6 çekilerek bilinir)
            ve satırlar BİRİKİYOR. v0.8.260'ın Back/Next'i
            "Load more" ile değiştirme kararı korunuyor —
            sözleşme onu geri almıyor, tarif ediyor.
            v0.9.288 — "of 10,000" ES tarafında YALANDI:
            track_total_hits 10.000'de duruyor (milyar-belge
            ölçeğinde her eşleşmeyi saymak tam da kaçındığın şey),
            ES relation "gte" dönüyor. Aynı etiket ClickHouse'ta
            gerçek bir count(). Backend hangisi olduğunu söylüyor;
            artık "+"yı `count` beyanı basıyor. */}
        {/* v0.10.1830 (dilim 1.7, mockup görünüm 1) — yüklenen örnek istemcide
            `pp` satırlık sayfalarda; tek sayfaya sığarken eski "Load more"
            görünümü aynen (bugünkü ilk açılış). Birden çok sayfada sayfa
            gezgini; "Load more" SON sayfada ve yeni satırların sayfasına iner. */}
        {data && logs.length > 0 && !live && paged.pages > 1 && (
          <Pager mode="offset" count="exact" total={logs.length}
            page={paged.page} pageSize={display.pageSize}
            hasMore={paged.page < paged.pages - 1}
            lastReachablePage={paged.pages - 1}
            onPage={setPage} />
        )}
        {data && logs.length > 0 && autoLoadActive && (
          <div ref={autoLoadSentinelRef} aria-hidden data-testid="logs-autoload-sentinel" style={{ height: 1 }} />
        )}
        {data && logs.length > 0 && !live && paged.page === paged.pages - 1 && (
          <Pager mode="cursor"
            {...(windowTotal !== undefined ? { count: 'exact' as const, total: windowTotal } : { count: 'skip' as const })}
            loaded={logs.length}
            hasMore={!!data.nextCursor}
            moreLabel={tf('logs.x.loadMore', uiLang, { n: countText(sample, uiLang) })}
            onMore={loadNext}
            loading={staticQ.isFetching}
            extras={accDropped === 0 && autoLoadCapped ? (
              <span title={tr('logs.autoLoad.cappedTitle')}>{tr('logs.autoLoad.capped')}</span>
            ) :
              /* v0.9.292 — the accumulation window slid forward. Rows
                 leaving the top without a word is the silent-loss
                 class this page keeps producing; say it and say the
                 remedy. */
              accDropped > 0 ? (
                <span style={{ color: 'var(--warn)' }}
                  title={uiTIn(uiLang, 'ui.m.loadMoreKeepsAtMostRows', { a: countText(ACC_CAP, uiLang), b: countText(accDropped, uiLang) })}>
                  {countText(accDropped, uiLang)} {uiTIn(uiLang, 'ui.m.earlierRowsDroppedFromTheBuffer')}
                </span>
              ) : undefined
            } />
        )}
        </>)}
          </div>
        </div>
      </LogsQueryBar>
      <CorrelationContextDrawer
        anchor={peekTraceId ? { kind: 'trace', traceId: peekTraceId } : null}
        onClose={() => setPeekTraceId(null)} />
      {/* v0.10.1880 (dilim 3.1) — satır detayı çekmecesi (`?doc=`). */}
      <LogDetailSheet row={sheetRow} onClose={closeRow} fullDoc={sheetFullState}
        columns={viewCols} onFilter={addFromRow} onExclude={excludeFromRow} onToggleColumn={toggleColumn}
        onPrev={() => sheetStep(-1)} onNext={() => sheetStep(1)}
        exception={sheetRow?.exception ? <LogExceptionSection row={sheetRow} /> : undefined}
        onOpenTrace={tid => openTraceView(tid, sheetRow?.timestamp) /* v0.10.1889 — birleşik görünüm; çekmece kapanır */}
        permalink={sheetRow ? absoluteShareHref(window.location.origin + buildDocPermalink(sheetRow, env), Date.now()) : undefined}
        actions={sheetSubject ? (
          <AIExplainButton subject={sheetSubject} title={tr('ai.askCosreLogHint')}
            label={<><IconSparkles /> <span>{tr('ai.askCosre')}</span></>} />
        ) : undefined}
        // v0.10.1881 (dilim 3.2) — çevre loglar çekmecenin içinde (uç değişmez;
        // kapalı başlar, istek açılınca; ±5 → ±50 → ±200; pod / servis kapsamı).
        context={sheetRow && !sheetRow.origin ? (
          <LogContextSection key={`${sheetRow.timestamp}.${sheetRow.id}`} pivot={sheetRow} env={env}
            defaultOpen={ctxPivotKey === `${sheetRow.timestamp}.${sheetRow.id}`}
            onOpenRow={openRow}
            onOpenWindow={(fromNs, toNs, service) => navigate(logsHref({ window: { fromNs, toNs: toNs + 1_000_000 }, service }))} />
        ) : undefined} />
    </>
  );
}

// LogRowR moved to components/LogTable.tsx (shared between
// /logs and the trace detail Logs tab).

export default function LogsPage() {
  'use memo'; // React Compiler pilotu (annotation modu, vite.config.ts)
  return (
    <Suspense fallback={<Spinner />}>
      <LogsInner />
    </Suspense>
  );
}
