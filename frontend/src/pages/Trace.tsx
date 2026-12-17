import { absoluteShareHref } from '@/lib/shareUrl';
import { appLinkKind } from '@/lib/safeAppPath';
import { rememberTraceStart } from '@/lib/traceStartHint';
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { TabStrip } from '@/components/ui/TabStrip'; // v0.10.457 (D5 dilim B)
import { useEscLayer } from '@/lib/escLayer';
import { Link, useLocation, useSearchParams } from 'react-router';
import { windowRangeParam } from '@/lib/urlState';
import { operationCardHref } from './endpoints/links'; // v0.10.1491
import { pickTraceOpCard } from './endpoints/traceOpCardPick'; // v0.10.1503 — gateway kökü → ilk iç servis
import { useQuery } from '@tanstack/react-query';
import { useTraceShares } from '@/lib/queries/trace';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { perSpanLogSignals, spanEventLogRows, splitGrpcMessageEvents } from '@/lib/traceEventLogs';
import { STORAGE_KEYS, getRaw, setRaw } from '@/lib/storage';
import { computeCriticalPath } from '@/lib/criticalPath';
import { useCriticalSegments } from '@/lib/useCriticalSegments'; // dalga 3 — kesitler worker'da
import { traceCritView } from '@/lib/traceCritView'; // v0.10.2459 — boya yalnız "Kritik yol" açıkken
import { traceZoomCodec, type TraceZoom } from '@/lib/traceZoom'; // dalga 3 — ?wz= şelale yakınlaştırması
import { traceRepeatGroups, type TraceRepeatGroup } from '@/lib/traceRepeats';
import { CopyButton } from '@/components/CopyButton';
import { TraceLogsPanel } from './trace/TraceLogsPanel'; // v0.10.675 — kiosk ile paylaşılan panel
import { traceJumps, type TraceJumps } from '@/lib/traceJumps'; // v0.10.1953 — hızlı atlama hedefleri
import { TraceMetricsPanel } from './trace/TraceMetricsPanel'; // v0.10.913 — pod metrikleri sekmesi
import { tracePods } from './trace/traceMetrics';
import { readTracePod, podSpanIds } from './trace/tracePodParam'; // v0.10.2530 — ?pod= vurgusu
import { TRACE_METRICS_URL_PARAMS } from './trace/traceMetricsModel'; // v0.10.968 — sekmeden çıkınca silinecek parametreler
import { toggleSpanSelection } from './trace/kioskModel'; // v0.10.693
import { TraceKiosk } from './TraceKiosk'; // v0.10.675 — ?kiosk=1 dalı
import { AIExplainButton } from '@/components/ai/AIExplainButton';
import { renderExternalLink, collectLinkCtx, pickGroupedLinks, identityKeysFromLinks, identityOverrideCtx, shortIdentity, identityRoleTR, type ExternalLinkCtx } from '@/lib/externalLinks';
import { useAiEvidence } from '@/components/ai/aiEvents';
import { IconLink, IconCheck, IconDownload, IconSparkles } from '@/components/icons';
import { Button } from '@/components/ui/Button';
import { IconButton, MenuItem } from '@/components/ui'; // v0.10.568 — kimlik menüsü tetiği + satırları
import { Chip } from '@/components/ui/Chip'; // v0.10.924 — buton bütünlüğü Faz 2
import { useAuth } from '@/components/AuthProvider';
import { useShortcuts } from '@/lib/keyboard';
import { api } from '@/lib/api';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { raceGuard } from '@/lib/raceGuard';
import { useOutsideClose } from '@/lib/useOutsideClose';
import { useCorrelatedLogs, useOracleTraceLogs, spanHasError, traceLogWindow } from '@/lib/otel';
import { fmtNs, tsLong, tsRel, displaySpanName } from '@/lib/utils';
import { traceBackHref } from '@/lib/traceBackHref';
import { SvcBadge } from '@/components/traces/shared';
import type { ExternalLink, LogRow, SpanRow, TimeRange, TraceAnalysis, TraceDetailPartial, TraceHeaderCodes, TraceLinkCandidate } from '@/lib/types';
import { TraceWaterfall, TraceServiceBreakdown } from '@/components/TraceWaterfall';
import { serviceFocus } from '@/lib/traceServiceFocus'; // v0.10.1556
import { SpanDetail } from '@/components/SpanDetail';
import { useThinnedNote } from '@/components/traces/thinnedNote';
import { TraceHonesty } from '@/components/traces/TraceHonesty';
import { OracleOperationChip, TraceEntryCodes } from '@/components/traces/OracleOperationChip';
import { TraceMeasures } from '@/components/traces/TraceMeasures'; // v0.10.1514
// v0.8.550 — this file used to OWN the strongest of the three hand-rolled
// clipboard copies (it alone fell back when writeText rejected). That
// version is now lib/clipboard, and the two local functions are gone.
import { copyToClipboard } from '@/lib/clipboard';
import { indexSpanLinks, linkedSpanIds } from '@/lib/spanLinks';
import { traceHref } from '@/lib/traceHref';
import { PageShell } from '@/components/coremetry/PageShell';
import { useConfirm } from '@/components/ui/ConfirmDialog';
import { useT, useLang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { traceHeaderServices, traceTabCounter, partialBannerText, traceHeaderTotals, traceLoadFailureKind, TRACE_LOAD_FAILURE_KEY, canNavigatePartial, type TraceLoadFailure } from './trace/tracePartial'; // v0.10.2544
import { traceCursorCodec } from '@/lib/traceCursor'; // v0.10.2548 — ?tp= dilim imleci
import {
  intersectOnly, slowThresholdNs, spanFilterFlagsCodec, spanFilterMatchIds, spanFilterTextCodec, stepMatch, withAncestors,
  type SpanFilterFlags,
} from './trace/traceSpanFilter'; // v0.10.2555 — süzgeç mantığı + ?sf= / ?sfk=
// v0.10.2548 — kısmi dev trace gezinmesi: yalnız kısmi trace'te mount edilir (tembel parça).
const TracePartialNav = lazy(() => import('./trace/TracePartialNav'));
const TraceStepsPanel = lazy(() => import('./trace/TraceStepsPanel'));
// v0.10.2549 — kısmi dev trace'te ×N açıkken bütün trace için sunucu gruplu şelale.
const TraceGroupedWaterfall = lazy(() => import('./trace/TraceGroupedWaterfall'));
import { clearTraceAiContext, publishTraceAiContext, traceChatContext } from '@/lib/traceAiContext'; // v0.10.944

function TraceDetailInner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  // v0.10.219 — breadcrumb'ın "Traces" halkası: /traces satırının Link
  // state'i ile taşıdığı liste URL'si (filtre + sayfa + range); yeni
  // sekmede / paylaşılan linkte state yok → çıplak /traces (traceBackHref).
  const location = useLocation();
  const [searchParams] = useSearchParams();
  const id = searchParams.get('id') ?? '';
  const tr = useT();
  const thinnedNote = useThinnedNote('missing');
  const lang = useLang(); // v0.10.2544 — kısmi bildirim sayıları

  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  const [spans, setSpans] = useState<SpanRow[] | null | undefined>(undefined);
  // v0.10.276 (Dilim 1c) — sunucu analizi (ağaç/kritik yol/öz süre/servis özeti).
  const [analysis, setAnalysis] = useState<TraceAnalysis | undefined>(undefined);
  const [headerCodes, setHeaderCodes] = useState<TraceHeaderCodes | undefined>(undefined); // v0.10.2525
  // v0.5.208 — "clickhouse" when the trace lives in Coremetry's
  // store, "tempo" when getTrace fell back to the external Tempo
  // backend (Coremetry sampled it out). Drives the small banner
  // above the waterfall so the operator doesn't mistake "trace
  // resolved" for "Coremetry has full retention".
  const [source, setSource] = useState<'clickhouse' | 'tempo' | 'mv_only' | 'clickhouse_all_replicas' | undefined>(undefined);
  // v0.10.810 — mv_only sebebi: aged_out (TTL dışı) | replica_miss (TTL içinde, replika ıraksaması).
  const [stubReason, setStubReason] = useState<'aged_out' | 'replica_miss' | undefined>(undefined);
  const [spanCap, setSpanCap] = useState<{ capped: boolean; total?: number }>({ capped: false });
  // v0.10.2544 — çok büyük trace kısmi açıldı (ilk N + kök/hata span'leri) + yükleme hatasının nedeni.
  const [partial, setPartial] = useState<TraceDetailPartial | undefined>(undefined);
  const [loadFailure, setLoadFailure] = useState<TraceLoadFailure>('other');
  // v0.10.2548 — kısmi trace'te dilim imleci (URL ?tp=, lib/traceCursor). Trace
  // id'sine bağlı: başka trace'e geçince ilk dilim.
  const [cur, setCur] = useState<{ id: string; c: string }>(() => ({ id, c: traceCursorCodec.decode(searchParams.get('tp')) }));
  const cursor = cur.id === id ? cur.c : '';
  // v0.6.34 — aged-out stub: present only when source === 'mv_only'.
  // Carries the aggregate stats trace_summary_5m still holds for
  // traces whose raw spans have aged past the 30-day TTL.
  const [stub, setStub] = useState<NonNullable<import('@/lib/types').TraceDetailResponse['stub']> | undefined>(undefined);
  // selectedId + tab are URL-bound so a Share-button copy round-
  // trips: "open trace X with the rpc-call span focused on the Logs
  // tab" comes back identical when pasted in another browser.
  const [selectedId, setSelectedId] = useState<string | null>(
    () => searchParams.get('span'));
  // v0.9.408 — explain'in deterministik kanıt span'leri; waterfall kutular.
  const [evidenceIds, setEvidenceIds] = useState<Set<string>>(new Set());
  // v0.10.274 (Dilim 1a) — span link'leri span düzeyine: LinkedTracesSection
  // ile AYNI query anahtarı (react-query tekilleştirir, ikinci istek yok).
  const linksQuery = useQuery({
    queryKey: ['trace-links', id],
    queryFn: () => api.traceLinks(id),
    enabled: !!id,
    staleTime: 30_000,
  });
  const linkIndex = useMemo(() => indexSpanLinks(id, linksQuery.data), [id, linksQuery.data]);
  const linkedIds = useMemo(() => linkedSpanIds(linkIndex), [linkIndex]);
  // v0.10.2530 — ?pod= (pod sayfasından açılan trace): o pod'un span'leri şelalede vurgulu.
  // Yüklü span'lerin resource özniteliklerinden; parametre yoksa undefined (şelale aynen).
  const fromPod = useMemo(() => readTracePod(searchParams), [searchParams]);
  const hereIds = useMemo(() => podSpanIds(spans, fromPod), [spans, fromPod]);
  // v0.9.477 — kanıt artık AppShell'deki AI çekmecesinden window köprüsüyle
  // geliyor (eski onEvidence prop'unun yerine); kutulama sözleşmesi aynı.
  // v0.10.1033 — çekmecedeki "Kanıt span'leri" listesi (ve satır tıklamasının
  // useAiFocus → span seçimi köprüsü) kaldırıldı; kanıtın görünür olduğu tek
  // yer bu kutulama. Operatör: "Kanıt span'lere gerek yok."
  useAiEvidence(d => { if (d.spanIds?.length) setEvidenceIds(new Set(d.spanIds)); });
  // Side-tab state — Trace (waterfall + detail) vs Logs (entries
  // matching this trace_id, Uptrace-style). Logs are fetched lazily
  // on first tab click so the trace page stays fast for users who
  // never need them.
  // v0.10.913 — 'metrics': trace'in geçtiği pod'ların CPU/bellek grafikleri.
  const [tab, setTab] = useState<'trace' | 'logs' | 'metrics' | 'steps'>(
    () => { const t = searchParams.get('tab'); return t === 'logs' || t === 'metrics' || t === 'steps' ? t : 'trace'; });
  // v0.9.1277 (Dynatrace-parite #6) — ×N gruplama. URL'de yaşıyor (?xn=1)
  // çünkü paylaşılan bir trace linki "şu N+1 desenine bak" demek zorunda:
  // gruplama kapalı gelen bir link, göndereni ikna eden görüntüyü ALMAZ.
  // Aşağıdaki span/tab yazıcısıyla AYNI efektte URL'e iniyor.
  const [groupSimilar, setGroupSimilar] = useState(
    () => searchParams.get('xn') === '1');
  // v0.10.2555 — span süzgeci (?sf= metin, ?sfk= bayraklar); mantığı aşağıda.
  const [spanFilter, setSpanFilter] = useState(() => spanFilterTextCodec.decode(searchParams.get('sf')));
  const [fltFlags, setFltFlags] = useState(() => spanFilterFlagsCodec.decode(searchParams.get('sfk')));
  // v0.10.1556 — servis odağı (?svc=); ayrıntı aşağıda svcFocusInfo'da.
  const [svcFocus, setSvcFocus] = useState<string | null>(() => searchParams.get('svc'));
  // Dalga 3 (Grafana 13 minimap) — şelale zaman yakınlaştırması; ?wz= (ns ofset,
  // lib/traceZoom codec'i) aşağıdaki tek URL yazıcısından iner.
  const [wfZoom, setWfZoom] = useState<TraceZoom>(() => traceZoomCodec.decode(searchParams.get('wz')));

  // Trace-anchored log lookup window (Unix ns) — min(span.startTime)-1min ..
  // max(span.endTime)+1min. Bounds the trace→logs ES query to the trace's own
  // time window instead of a full-index scan by trace_id (v0.8.180). Anchored
  // to span times, NOT now(), so it doesn't reintroduce the v0.5.223 "old
  // traces vanish" bug. Stable per trace → no refetch churn from the key.
  const logWin = useMemo(() => traceLogWindow(spans), [spans]);

  // v0.8.407 — trace↔log correlation, zero-ES leg. Span events
  // (exceptions + log-bridge records) already ride the CH trace load;
  // they become pseudo log rows for the Logs tab and, combined with
  // whatever the lazy ES fetch has cached, per-span waterfall chips.
  const eventRows = useMemo(() => spanEventLogRows(spans ?? []), [spans]);
  // v0.10.913 — Metrics sekmesi etiketi: trace'in geçtiği pod sayısı (span'lardan).
  const tracePodCount = useMemo(() => tracePods(spans ?? []).length, [spans]);
  // v0.10.2551 — kısmi (gezinilebilir) trace'te başlığın servis sayısı bütün
  // trace'ten: şerit ucu zaten çağrılıyor (TracePartialNav ile aynı anahtar,
  // tek istek). 50.000 altı trace'te kapalı.
  const navTimeline = useQuery({
    queryKey: ['trace-timeline', id],
    queryFn: ({ signal }) => api.traceTimeline(id, signal),
    staleTime: 60_000,
    enabled: !!id && canNavigatePartial(partial),
  });

  // v0.10.577 — gRPC per-message event'leri (SENT/RECEIVED) Logs sekmesinde
  // VARSAYILAN GİZLİ. Operatörün getirdiği trace'te 253 tanesi 11 gerçek log
  // satırını görünmez yapıyordu.
  //
  // Tercih localStorage'da ve KÜRESEL (trace başına değil): bunu her trace'te
  // yeniden kapatmak zorunda kalmasın — svcDetailsOpen emsali.
  const [showGrpcMsgs, setShowGrpcMsgs] = useState(
    () => getRaw(STORAGE_KEYS.traceShowGrpcMsgs) === '1');
  const toggleGrpcMsgs = () => setShowGrpcMsgs(v => {
    setRaw(STORAGE_KEYS.traceShowGrpcMsgs, v ? '0' : '1');
    return !v;
  });
  // TÜRETİLMİŞ liste — ham `eventRows` DEĞİŞMEDEN kalır. Filtre ham listeye
  // uygulansaydı waterfall'ın satır-içi log çipleri (perSpanLogSignals,
  // hemen aşağıda) de sessizce değişirdi; oysa kapsam yalnız Logs sekmesi.
  const { visible: shownEventRows, hidden: hiddenGrpcMsgs } = useMemo(
    () => (showGrpcMsgs
      ? { visible: eventRows, hidden: 0 }
      : splitGrpcMessageEvents(eventRows)),
    [eventRows, showGrpcMsgs]);

  // Correlated logs ride the shared OTel hook — every log line sharing this
  // trace_id, react-query-cached. Enabled lazily (only when the Logs tab is
  // open) so the trace page stays fast for operators who never need them.
  const logsQuery = useCorrelatedLogs(
    tab === 'logs' ? id : undefined, undefined,
    { limit: 500, from: logWin?.from, to: logWin?.to });
  // v0.10.602 — Oracle Aşama 2: trace'in Oracle hata tablosu satırları, aynı
  // span-ankrajlı pencere; yalnız Logs sekmesi açıkken çekilir (ES-maliyet
  // disiplini burada CH için de korunur: liste boyunca prefetch yok).
  // v0.10.1329 (operatör-bildirimli) — trace bir FUNCTION_CODE taşıyorsa satırlar
  // Logs sekmesi kapalıyken de çekilir: özet şeridindeki operasyon çipinin KESİN
  // kaynağı bu trace'in kendi Oracle satırları (sözlük yalnız etiketli yedek).
  // Maliyet sınırlı: trace başına tek istek, aynı span-ankrajlı pencere, 200
  // satır, sunucu 30 s önbellek (+ aynı staleTime), CH tarafında trace_id bloom
  // indeksi + LIMIT + max_execution_time; Oracle kaynağı kapalıysa CH'ye hiç
  // gidilmez. Kod taşımayan trace bugünkü gibi yalnız Logs sekmesinde çeker.
  const traceHasFunctionCodes = (headerCodes?.functionCodes.length ?? 0) > 0; // v0.10.2525 — sunucu headerCodes
  const oracleWanted = tab === 'logs' || traceHasFunctionCodes;
  const oracleQuery = useOracleTraceLogs(oracleWanted ? id : undefined, { from: logWin?.from, to: logWin?.to, enabled: oracleWanted });
  const oracleRows = useMemo(() => oracleQuery.data?.logs ?? [], [oracleQuery.data]);
  // Çip için: undefined = hâlâ yükleniyor (çip bekler, önce tahmini çizmez).
  const chipOracleRows = oracleQuery.isLoading ? undefined : oracleRows;
  // v0.8.407 — per-span correlated-row counts for the waterfall chips
  // (span events always; ES logs once the lazy fetch has cached them).
  const logSignals = useMemo(
    () => perSpanLogSignals(logsQuery.data?.logs, eventRows),
    [logsQuery.data, eventRows]);
  const logs: LogRow[] | null | undefined =
    tab !== 'logs' ? undefined
    : logsQuery.isLoading ? undefined
    : logsQuery.isError ? null
    : (logsQuery.data?.logs ?? []);
  // v0.8.332 (pivot Phase 3) — a slow/unreachable log backend answers HTTP
  // 200 {degraded:true, reason} with empty lists instead of an error; the
  // Logs tab shows a warning chip over the (partial/empty) table and never
  // blocks on the backend.
  const logsDegraded: string | null =
    tab === 'logs' && logsQuery.data?.degraded
      ? (logsQuery.data.reason || 'log backend slow/unreachable')
      : null;

  // v0.9.857 (UX denetimi K7) — YARIŞ: bu effect'te ne cancelled bayrağı ne
  // cleanup ne AbortController vardı. Büyük/yavaş bir trace (A) açıp
  // beklemeden küçük bir trace (B) açan operatör B'nin URL'inde A'nın
  // waterfall'unu görebiliyordu — ekranda spanların BAŞKA bir trace'e ait
  // olduğunu söyleyen hiçbir şey yok. Deponun kendi v0.8.300 + v0.9.603
  // ikilisi (bayrak + gerçek iptal) bu dosyaya uygulanmamıştı.
  useEffect(() => {
    if (!id) return;
    setSpans(undefined);
    setSource(undefined);
    setStub(undefined);
    setAnalysis(undefined);
    setHeaderCodes(undefined);
    setPartial(undefined);
    const g = raceGuard();
    api.trace(id, g.signal, cursor || undefined)
      .then(d => {
        if (!g.ok()) return;
        setSpans(d.spans ?? []);
        rememberTraceStart(id, d.spans); // v0.10.2201 — açıklama turuna pencere ipucu
        setSource(d.source);
        setStub(d.stub);
        setStubReason(d.stubReason);
        setAnalysis(d.analysis);
        setHeaderCodes(d.headerCodes);
        setSpanCap({ capped: d.spanCapped ?? false, total: d.spanTotal });
        setPartial(d.partial);
        if (!canNavigatePartial(d.partial)) setTab(t => (t === 'steps' ? 'trace' : t)); // v0.10.2548
      })
      // İptal de reject eder: guard'sız catch, operatörün kendi
      // gezinmesini hata durumuna çevirirdi.
      .catch(e => { if (g.ok()) { setLoadFailure(traceLoadFailureKind(e)); setSpans(null); } });
    return g.cancel;
  }, [id, cursor]);

  // Mirror selectedId + tab to the URL via replaceState so the Share
  // button captures the current view exactly. We don't push history
  // — selecting a span shouldn't add a back-button stop.
  //
  // v0.9.1277 — `xn` (×N gruplama) BU yazıcıya katıldı, ayrı bir
  // `setSearchParams(prev => …)` açılmadı. Gerekçe kayıtlı: bu sayfa
  // URL'ini ham `history.replaceState` ile yazıyor ve router'ı HİÇ
  // haberdar etmiyor, dolayısıyla router'ın `prev`i bayat bir ALT
  // KÜME — prev'i kopyalayan bir yazıcı operatörün seçili span'ini
  // (?span=) sessizce silerdi (v0.8.256/.265/.267 sınıfı). Buradaki
  // `new URL(window.location.href)` her zaman üst küme.
  useEffect(() => {
    if (typeof window === 'undefined' || !id) return;
    const url = new URL(window.location.href);
    if (selectedId) url.searchParams.set('span', selectedId);
    else url.searchParams.delete('span');
    if (tab === 'logs' || tab === 'metrics' || tab === 'steps') url.searchParams.set('tab', tab);
    else url.searchParams.delete('tab');
    // v0.10.968 — Metrics sekmesinin BÜTÜN parametreleri (mpod, mwin, mf, mq,
    // mgrp; v0.10.2207 — msib / mview kalktı) sekmeden çıkınca düşer; liste
    // traceMetricsModel'de.
    if (tab !== 'metrics') { for (const k of TRACE_METRICS_URL_PARAMS) url.searchParams.delete(k); }
    if (groupSimilar) url.searchParams.set('xn', '1');
    else url.searchParams.delete('xn');
    if (svcFocus) url.searchParams.set('svc', svcFocus); // v0.10.1556
    else url.searchParams.delete('svc');
    const wz = traceZoomCodec.encode(wfZoom); // dalga 3
    if (wz) url.searchParams.set('wz', wz);
    else url.searchParams.delete('wz');
    const tp = traceCursorCodec.encode(cursor); // v0.10.2548 — paylaşılan link aynı dilimi açar
    if (tp) url.searchParams.set('tp', tp);
    else url.searchParams.delete('tp');
    const sf = spanFilterTextCodec.encode(spanFilter); // v0.10.2555 — paylaşılan link aynı süzgeci açar
    if (sf) url.searchParams.set('sf', sf);
    else url.searchParams.delete('sf');
    const sfk = spanFilterFlagsCodec.encode(fltFlags);
    if (sfk) url.searchParams.set('sfk', sfk);
    else url.searchParams.delete('sfk');
    window.history.replaceState({}, '', url.toString());
  }, [selectedId, tab, id, groupSimilar, svcFocus, wfZoom, cursor, spanFilter, fltFlags]);

  // v0.10.944 (CoSRE Faz A) — CoSRE çekmecesinin "Bağlam" şeridi + her
  // takip turunun page/env/pencere alanları: yüklü span'lerden ve seçili
  // span'den türer (EK İSTEK YOK). Çekmece AppShell'de, sayfanın çocuğu
  // değil — prop yerine küçük bir depo (lib/traceAiContext). Sayfa
  // ayrılırken yuva yalnız hâlâ bu trace'inse boşalır.
  useEffect(() => {
    publishTraceAiContext(traceChatContext(spans, { traceId: id, spanId: selectedId }));
  }, [spans, id, selectedId]);
  useEffect(() => () => clearTraceAiContext(id), [id]);

  // Visible-order span list for j/k navigation. Same DFS the
  // waterfall renders — sort all spans by parent + start
  // time, then walk depth-first so j/k step through rows in
  // the order an operator's eye scans them.
  // Hoisted above the `if (!id)` early return so every hook
  // (this + useShortcuts + the criticalPath/spanFilter pair
  // below) runs unconditionally. The bodies already no-op on
  // an empty `spans` list, so the missing-id render is
  // unchanged.
  const orderedSpanIds = useMemo<string[]>(() => {
    if (!spans || spans.length === 0) return [];
    const byParent = new Map<string, SpanRow[]>();
    for (const sp of spans) {
      const pid = sp.parentSpanId || '';
      const list = byParent.get(pid);
      if (list) list.push(sp);
      else byParent.set(pid, [sp]);
    }
    for (const list of byParent.values()) {
      list.sort((a, b) => a.startTime - b.startTime);
    }
    const out: string[] = [];
    const walk = (parentId: string) => {
      for (const sp of byParent.get(parentId) ?? []) {
        out.push(sp.spanId);
        walk(sp.spanId);
      }
    };
    // Roots first: any span whose parent is empty OR refers to
    // a parent not in the trace. Sorted by start time so the
    // order is deterministic across multi-root edge cases.
    const ids = new Set(spans.map(s => s.spanId));
    const roots = spans
      .filter(s => !s.parentSpanId || !ids.has(s.parentSpanId))
      .sort((a, b) => a.startTime - b.startTime);
    for (const r of roots) {
      out.push(r.spanId);
      walk(r.spanId);
    }
    return out;
  }, [spans]);

  // j/k step + g g / G + Enter / Esc — the same vocabulary
  // useTableNav installs for list pages; the waterfall has
  // its own row layout so it gets a hand-rolled binding rather
  // than the hook.
  // Critical path — synchronous longest chain through the
  // span DAG. Cheap O(N) DFS; useMemo only recomputes when
  // the span list identity changes (i.e., when a new trace
  // is loaded). Operator can hide the highlight via the
  // toolbar toggle.
  // v0.10.2459 (operatör 2026-11-22) — çubuklar varsayılan DÜZ; kritik yol
  // boyası (şerit + kesit + odak/süzgeç çipleri) yalnız "Kritik yol" çipiyle.
  const [showCritical, setShowCritical] = useState(false);
  const criticalPath = useMemo(() => {
    if (!spans || spans.length === 0) return null;
    return computeCriticalPath(spans.map(s => ({
      spanId: s.spanId,
      parentId: s.parentSpanId ?? '',
      startTime: s.startTime,
      duration: s.endTime - s.startTime,
    })));
  }, [spans]);

  // Dalga 3 (Grafana 12.4) — kritik yol KESİTLERİ (worker) + "Yalnız kritik
  // yol" süzgeci. Kesit kümesi zinciri kapsar (her seviyede sıralı çağrıların
  // hepsi); worker yanıtı gelene dek şerit/odak zincirle çizilir.
  const critSegments = useCriticalSegments(spans);
  const critSet = useMemo<Set<string> | undefined>(
    () => (critSegments ? new Set(critSegments.keys()) : criticalPath?.ids),
    [critSegments, criticalPath]);
  const [critOnly, setCritOnly] = useState(false);
  const critView = traceCritView(showCritical, critSet, critSegments, critOnly);
  // v0.5.383 — span filter within ONE trace: substring across span name,
  // service, displayed name and attribute values; the waterfall highlights
  // matches and dims the rest (tree shape intact).
  // v0.10.2555 (operatör: Grafana'nın süzgeç alanı daha iyi) — koşullar VE
  // ile: metin + "Hatalar" + "Yavaşlar" (en uzun %10); "Yalnız eşleşenler"
  // eşleşenleri atalarıyla bırakır; durum adreste (?sf=, ?sfk=).
  const spanMatchIds = useMemo(
    () => spanFilterMatchIds(spans, { q: spanFilter, errors: fltFlags.errors, slow: fltFlags.slow }),
    [spans, spanFilter, fltFlags.errors, fltFlags.slow]);
  const matchOnlyIds = useMemo(
    () => (fltFlags.only && spanMatchIds && spans ? withAncestors(spanMatchIds, spans) : undefined),
    [fltFlags.only, spanMatchIds, spans]);
  // "Yalnız kritik yol" ile "Yalnız eşleşenler" birlikteyse kesişim.
  const critOnlyIds = useMemo(() => intersectOnly(critView.onlyIds, matchOnlyIds), [critView.onlyIds, matchOnlyIds]);
  // Eşleşmeler şelale sırasıyla (önceki / sonraki okları).
  const matchOrder = useMemo(
    () => (spanMatchIds ? orderedSpanIds.filter(sid => spanMatchIds.has(sid)) : []),
    [orderedSpanIds, spanMatchIds]);
  const fltCounts = useMemo(() => {
    let errors = 0;
    for (const sp of spans ?? []) if (spanHasError(sp)) errors++;
    return { errors, slowNs: spans ? slowThresholdNs(spans) : null };
  }, [spans]);
  // Dalga 3 — "Yalnız …" açıkken j/k yalnız görünen satırlarda gezer.
  const navIds = useMemo(
    () => (critOnlyIds ? orderedSpanIds.filter(sid => critOnlyIds.has(sid)) : orderedSpanIds),
    [orderedSpanIds, critOnlyIds]);
  useShortcuts([
    {
      keys: 'j', label: 'Next span', group: 'Trace',
      handler: () => {
        if (navIds.length === 0) return;
        const i = selectedId ? navIds.indexOf(selectedId) : -1;
        const next = Math.min(navIds.length - 1, i + 1);
        setSelectedId(navIds[next] ?? null);
      },
    },
    {
      keys: 'k', label: 'Previous span', group: 'Trace',
      handler: () => {
        if (navIds.length === 0) return;
        const i = selectedId ? navIds.indexOf(selectedId) : 0;
        const prev = Math.max(0, i - 1);
        setSelectedId(navIds[prev] ?? null);
      },
    },
    {
      keys: 'g g', label: 'Jump to first span', group: 'Trace',
      handler: () => {
        if (navIds.length > 0) setSelectedId(navIds[0]);
      },
    },
    {
      keys: 'shift+g', label: 'Jump to last span', group: 'Trace',
      handler: () => {
        if (navIds.length > 0) {
          setSelectedId(navIds[navIds.length - 1]);
        }
      },
    },
    {
      keys: 'Escape', label: 'Close span detail', group: 'Trace',
      evenInInputs: true,
      handler: () => setSelectedId(null),
    },
  ], [navIds, selectedId]);


  // Critical-path FOCUS mode (distinct from the stripe show/hide
  // checkbox): when on, every row off the critical path dims so
  // the dominant latency chain reads as the only bright thing on
  // screen. Composes with the span filter's own dimming.
  const [critFocus, setCritFocus] = useState(false);
  // v0.10.1556 (operatör: "Üzerine tıkladığım servisin alt span'lerine
  // götürsün, göstersin") — servis lejantından odak: o servisin span'leri
  // vurgulu (diğerleri soluk), en erken span'ine kaydırılır. URL'de (?svc=);
  // kritik yol odağıyla karşılıklı dışlayan.
  const svcFocusInfo = useMemo(() => serviceFocus(spans, svcFocus), [spans, svcFocus]);
  // Operatör servis odağına bir kez dokunduysa ?span= derin bağlantı kaydırması
  // bir daha devreye girmez (odak kalkınca ilk span'e geri sıçramasın).
  const [svcTouched, setSvcTouched] = useState(false);
  const pickSvcFocus = (svc: string | null) => { setSvcTouched(true); setSvcFocus(svc); setJumpId(null); if (svc) setCritFocus(false); };
  const pickCritFocus = (on: boolean) => { setCritFocus(on); if (on) setSvcFocus(null); };
  // v0.10.2459 — kritik yol kapanınca odak + "yalnız kritik" de kapanır.
  const pickCritShow = (on: boolean) => { setShowCritical(on); if (!on) { setCritFocus(false); setCritOnly(false); } };
  // Trace'in TAMAMINDAKİ tekrar desenleri. Ham `spans` kimliğine bağlı —
  // seçim / sekme değişimi yeniden hesaplatmaz.
  const repeatGroups = useMemo(
    () => traceRepeatGroups(spans ?? []), [spans]);
  // v0.10.1953 — hızlı atlama hedefleri (saf). v0.10.1954: düz cümle özeti kaldırıldı (operatör).
  const jumpTargets = useMemo(() => (spans && spans.length > 0 ? traceJumps(spans) : null), [spans]);

  // v0.8.332 (pivot Phase 3) — log→trace deep-link scroll. selectedId is
  // already URL-seeded from ?span= (the wf-sel row style applies through the
  // existing selection state); what was missing is bringing that row into
  // view on a long waterfall. Fires ONCE, only when the page OPENED with
  // ?span= (LogTable's trace link now appends it) — user clicks never scroll.
  const urlSpanRef = useRef<string | null>(searchParams.get('span'));
  // v0.10.278 — sanal modda hedef satır mount olmayabilir; kaydırmayı şelale yapar.
  const [revealSpanId] = useState<string | null>(() => searchParams.get('span'));
  // v0.10.1953 — hızlı atlama çipi: hedef span (seç + şelalede göster). Aynı çipe tekrar
  // tıklama da kaydırsın diye önce boşaltılır, sonraki karede yeniden verilir.
  const [jumpId, setJumpId] = useState<string | null>(null);
  const jumpTo = (id: string) => {
    setSelectedId(id); setSvcFocus(null); setCritFocus(false); setJumpId(null);
    // v0.10.2555 — hedef "Yalnız eşleşenler"in dışındaysa süzgeç satırı gizlemesin.
    if (matchOnlyIds && !matchOnlyIds.has(id)) setFltFlags(f => ({ ...f, only: false }));
    requestAnimationFrame(() => setJumpId(id));
  };
  useEffect(() => {
    const want = urlSpanRef.current;
    if (!want || !spans || spans.length === 0) return;
    urlSpanRef.current = null; // once per page load
    if (!spans.some(s => s.spanId === want)) return;
    // rAF: the waterfall rows render in this same commit — scroll after paint.
    // On ?tab=logs the waterfall isn't mounted and the selector finds nothing.
    requestAnimationFrame(() => {
      document.querySelector('.wf-sel')?.scrollIntoView({ block: 'center' });
    });
  }, [spans]);

  // Operator-reported (v0.8.361): pressing the page background closes
  // the span panel — before this, only ✕/Esc dismissed it. The ref
  // wraps waterfall + panel together so a row press stays a re-select
  // (no close→reopen remount losing panel scroll + refetching).
  // Hooks, so hoisted above the `if (!id)` early return; active keys
  // off selectedId (a dangling id without a matching span renders no
  // panel, and nulling it is a no-op).
  const spanAreaRef = useRef<HTMLDivElement>(null);
  const closeSpanPanel = useCallback(() => setSelectedId(null), []);
  // v0.10.968 — Metrics sekmesinden Trace'e dönüş: "Span'ları Trace'te göster"
  // pod adını span süzgecine yazar (spanMatchesQuery k8s.pod.name'i de
  // eşler); span bağlantısı span'i seçer. İkisi de sekmeyi Trace'e çevirir.
  const showPodSpans = useCallback((pod: string) => { setSpanFilter(pod); setTab('trace'); }, []);
  const openSpanFromMetrics = useCallback((spanId: string) => { setSelectedId(spanId); setTab('trace'); }, []);
  useOutsideClose(spanAreaRef, !!selectedId, closeSpanPanel);

  // Early return AFTER every hook so the hook call order is
  // stable across renders (react-hooks/rules-of-hooks). When
  // there's no id we render the missing-id placeholder — same
  // output as before, just relocated below the hooks.
  if (!id) {
    return (
      <>
        <Topbar title={tn('page.trace')} range={range} onRangeChange={setRange} />
        <PageShell><Empty icon="⚠" title={tr('traceD.missingId')} /></PageShell>
      </>
    );
  }

  // Plain derived values (not hooks) — fine to compute after the
  // early return since they only feed the render below.
  const sel = spans?.find(s => s.spanId === selectedId) ?? null;
  const root = spans?.find(s => !s.parentSpanId) ?? spans?.[0];
  // v0.10.1491 — operasyon kartı çipinin kimliği. v0.10.1503 — kök gateway /
  // proxy ise arkasındaki İLK İÇ servis (SAF: endpoints/traceOpCardPick.ts).
  const opCardPick = pickTraceOpCard(spans);
  const opCardRef = opCardPick?.ref ?? null;
  // v0.10.2544 — süre / span / hata sayısı: kısmi trace'te MV toplamından
  // (kırpılmış listeden değil); döngüyle (50k span'de spread yığını taşırmaz).
  const hdrTotals = traceHeaderTotals(spans ?? [], partial);
  // v0.10.2549 — kısmi (gezinilebilir) trace'te ×N = bütün trace için sunucu grupları.
  const serverGrouped = groupSimilar && canNavigatePartial(partial);
  const totalNs = hdrTotals.totalNs;
  // spanHasError is the honest "is this a failure" — error status OR a recorded
  // exception event (matches the waterfall tint + the trace-level badge).
  const hasErr = spans?.some(s => spanHasError(s)) ?? false;
  // v0.10.219 (D4 özet şeridi) — servis sayısı + hatalı span sayısı; ikisi de
  // yüklü span listesinden türer, ek istek yok.
  const svcCount = spans ? new Set(spans.map(s => s.serviceName)).size : 0;
  // v0.10.2551 — başlık: kısmi trace'te bütün trace'in servis sayısı (tavanlıysa "N+").
  const hdrSvc = traceHeaderServices(svcCount, canNavigatePartial(partial) ? navTimeline.data : undefined);
  // Sekme sayacı: kısmi trace'te "5.000 / 842.617", gruplu kipte toplam; tam trace'te aynen.
  const traceTabCount = traceTabCounter(spans?.length ?? 0, partial, serverGrouped, lang);
  const errSpans = hdrTotals.errSpans;


  // v0.10.360 (operatör: "en yukarı koy demedim") — Compare / Logs / Share /
  // Export JSON + kritik yol özeti breadcrumb satırının SAĞINDA, gri alanda;
  // v0.10.354'ün topbar yuvası geri alındı.
  // v0.10.676 — kiosk href tek yerde (Trace.identityMenu.pin testi ham
  // window.open çağrılarını dar pencerede tarar; uzun argüman sığmıyordu).
  const kioskHref = traceHref(id, { kiosk: true, span: selectedId, pageRange: range });
  const traceActions = spans && spans.length > 0 ? (

              <>
                {/* v0.10.1514 (trace başlığı A) — kritik yol özeti gri alandan
                    başlığın ölçü kümesine (KRİTİK YOL, TraceMeasures) taşındı;
                    ipucu metni aynen orada. */}
                {/* Compare button — bumped to primary-accent in
                    v0.4.96 because the secondary-style version
                    blended into the action chip row and
                    operators kept asking "how do I diff two
                    traces". Same destination, just visually
                    promoted. */}
                <Link to={`/trace/compare?a=${encodeURIComponent(id)}`}
                      title={tr('traceD.compareTip')}
                      style={{
                        fontSize: 12, padding: '4px 12px',
                        display: 'inline-flex', alignItems: 'center', gap: 6,
                        textDecoration: 'none', fontWeight: 600,
                        background: 'var(--accent-soft)',
                        color: 'var(--accent2)',
                        border: '1px solid color-mix(in oklab, var(--accent) 45%, transparent)',
                        borderRadius: 6,
                      }}>
                  {tr('traceD.compare')}
                </Link>
                {/* v0.10.1969 (operatör: "Logs, Metrics düğmelerine gerek yok; Share en sağda, Export ve
                    Kiosk menünün içinde") — eylem satırında yalnız Compare + Share kalır. */}
                <SharePopover traceId={id}
                  onExport={() => exportTraceJSON(id, spans)}
                  onKiosk={() => window.open(kioskHref, '_blank', 'noopener,noreferrer')} />
              </>
  ) : null;

  return (
    <>
      <Topbar title={tn('page.trace')} range={range} onRangeChange={setRange} />
      <PageShell>
        {/* v0.10.219 (mockup onayı 2026-09-01, D4) — "← Back" (navigate(-1))
            yerine breadcrumb: Traces › <kök işlem>. Liste halkası, satırın
            Link state'iyle gelen liste URL'sini korur; tarayıcı geçmişi
            olmayan yeni sekmede de çalışır. Altında özet şeridi: servis
            rozeti, durum (+hatalı span sayısı), span · servis sayısı, süre,
            başlangıç, id — Dynatrace trace başlığı düzeni. */}
        {/* v0.10.1514 (trace başlığı A, operatör onayı "A iyi" 2026-10-24) — Compare /
            Logs / Metrics / Share / Export / Kiosk gri alanda AYNEN kalır (yalnız
            breadcrumb başlık kartına girdi). */}
        {/* v0.10.1528 (operatör, prod 2026-10-24: "Trace id beyaz alanda değil. Sol üstte
            Compare trace ile aynı hizada gri alanda olabilir") — trace id grubu gri eylem
            satırının SOL ucunda; düğmeler sağa dayalı kalır (.crumbs-actions margin-left:auto).
            Satır id URL'den bilindiği an çizilir (yükleniyor / bulunamadı / yaşlandı dahil);
            ERROR rozeti ve hatalı span sayısı yalnız span yüklendiğinde. "Trace ID: <ilk 12
            hex>…", tam id title'da, kopyala TAM id'yi kopyalar. ≤640px satır sarar, id önce
            kendi satırında. */}
        <div className="crumbs-row trace-hdr__actions">
          <div className="trace-hdr__trace" role="group" data-testid="trace-hdr-traceid" aria-label={tr('trace.hdr.traceStatus')}>
            <span className="trace-hdr__idlabel">{tr('trace.hdr.traceId')}:</span>
            {/* v0.10.1965 (operatör: "trace id tam gözükmüyor, kırpmışsın") — TAM id; 1527'deki 12 karakter kırpması kalktı. */}
            <code className="trace-hdr__id" title={id}>{id}</code>
            <CopyButton value={id} title={tr('traceD.copyId')} />
            {spans && spans.length > 0 && (
              <>
                {/* v0.10.922 (sade palet adım 1) — K5: sağlıklı trace NÖTR; yeşil
                    "OK" rozeti kalktı, görsel sinyal yalnız sapmada (ERROR). Kelime
                    ekran okuyucuya kalır (sr-only) — bilgi renge/yokluğa bırakılmaz. */}
                {hasErr
                  ? <span className="badge b-err">ERROR</span> // i18n-exempt: OTel status code (ERROR/OK)
                  : <span className="sr-only">OK</span>}
                {errSpans > 0 && <span className="cell-hint">{tr(errSpans === 1 ? 'traceD.errSpan' : 'traceD.errSpans').replace('{n}', String(errSpans))}</span>}
              </>
            )}
          </div>
          {traceActions && <span className="crumbs-actions">{traceActions}</span>}
        </div>
        {/* Başlık kartı. Satır 1: solda breadcrumb · servis rozeti + operasyon/rota
            başlığı (mono, ellipsis + title, tek satır); sağda ölçü kümesi
            (TraceMeasures; ≤1280px'te başlığın altına iner). Satır 2 (ince çizgi):
            kimlik çipleri (OPERASYON / FUNCTION / CHANNEL — ui/IdentityChip), altında
            eylem satırı. Trace id + kopyala + durum kartta DEĞİL: v0.10.1528'den beri
            gri eylem satırının solunda (1527'deki sekme satırı yerleşimi geri alındı).
            v0.10.1522 (operatör, prod: "üstteki bar çok büyük… Ask CoSRE solda, Log
            İzleme sağda") — kart sıkıştı (başlık + meta tek satır, küçük ölçüler) ve
            kartın altındaki ayrı dış link satırı kalktı: TEK eylem satırı, solda
            birincil "CoSRE'ye sor" + operasyon kartı çipleri, sağda dış link düğmeleri. */}
        <section className="trace-summary trace-hdr" aria-label={tr('trace.hdr.summary')}>
          <div className="trace-hdr__row1">
            <div className="trace-hdr__ident">
              {/* v0.10.219 (D4) — "← Back" yerine breadcrumb; liste halkası satırın
                  Link state'iyle gelen liste URL'sini korur. */}
              <nav className="crumbs trace-hdr__crumbs" aria-label={tr('traceD.crumbs')}>
                <Link to={traceBackHref(location.state)}>{tr('nav.traces')}</Link>
                <span className="crumbs__sep" aria-hidden="true">›</span>
                {/* i18n-exempt: technical term (trace) */}
                <span className="crumbs__cur">trace</span>
              </nav>
              {/* v0.10.1526 (operatör, prod 2026-10-24: "Service ismi POST yan yana olsun")
                  — servis rozeti başlığın SOLUNDA, aynı satırda (sarmaz; başlık ellipsis).
                  Trace id + kopyala + durum kimlik satırının sağına taşındı. */}
              <div className="trace-hdr__headline">
                {root && <span className="trace-hdr__svc"><SvcBadge name={root.serviceName} /></span>}
                <h2 className="trace-hdr__title" title={root ? displaySpanName(root) : id}>{root ? displaySpanName(root) : 'Trace'}</h2>
              </div>
            </div>
            {/* v0.10.678 / v0.10.1347 — süre şeridin okunan sayısı, ölçüler sağa dayalı;
                v0.10.1514 — büyük mono sayılar, kritik yol (kök duvar süresi) dahil. */}
            {spans && spans.length > 0 && (
              <TraceMeasures totalNs={totalNs}
                criticalNs={!serverGrouped && criticalPath && criticalPath.spanCount > 0 ? criticalPath.rootWallNs : null}
                criticalSpans={criticalPath?.spanCount ?? 0}
                spanCount={hdrTotals.spanCount} svcCount={hdrSvc.n} svcCapped={hdrSvc.capped} startNs={root?.startTime} />
            )}
          </div>
          {spans && spans.length > 0 && (
          <div className="trace-hdr__row2">
            {/* v0.10.1527 (operatör, prod 2026-10-24: "Traceid … Trace / Logs / Metrics
                başlıkları ile aynı hizada solda olabilir … Log İzleme üstünde boşu boşuna
                bir satır kaplıyor") — trace id grubu kimlik satırından sekme satırına
                taşındı; kartta yalnız çipler ve eylem satırı kalır (boş sarma satırı yok). */}
            {/* v0.10.1003 / v0.10.1329 — Oracle operasyon adı: önce bu trace'in kendi
                Oracle satırları / span attribute'u (kesin), yoksa FUNCTION_CODE
                sözlüğü etiketli yedek; hiçbiri yoksa hiçbir şey çizilmez (:empty
                gizler). v0.10.1497 — fonksiyon/kanal kodu çipleri yanında. */}
            <div className="trace-summary__ops" role="list" aria-label={tr('trace.hdr.identity')}>
              <OracleOperationChip spans={spans} headerCodes={headerCodes} pageRange={range} oracleRows={chipOracleRows} />
              <TraceEntryCodes headerCodes={headerCodes} pageRange={range} />{/* v0.10.1497 */}
            </div>
              <div className="trace-hdr__actrow" data-testid="trace-hdr-actions">
                <div className="trace-hdr__ask">
                  {/* v0.9.477 — tek sağ-kenar AI çekmecesi (?ai=trace:<id>). v0.9.1166 —
                      sayfanın TEK ana eylemi (dolu aksan). v0.10.944 — görünen ad
                      "CoSRE'ye sor" / "Ask CoSRE" (i18n); ipucu title'da. v0.10.1522 —
                      eylem satırının EN SOLUNDA. */}
                  <AIExplainButton subject={{ kind: 'trace', id }} emphasis="strong"
                    title={tr('ai.askCosreTraceHint')}
                    label={<><IconSparkles /> <span className="trace-hdr__ask-label">{tr('ai.askCosre')}</span></>} />
                  {/* v0.10.1491 — operasyon kartı çipi: kök span'in rotası (yoksa
                      span adı, entry=rpc) → /endpoint#opcard, trace başlangıcı ±30 dk
                      penceresiyle. Sohbet değil, sayfa; istemci/üretici kökte yok. */}
                  {/* v0.10.1503 — çip seçilen servisi yazar; gateway atlandıysa ipucu
                      bunu söyler ve ikincil "gateway: <op>" bağlantısı gateway'in kartına gider. */}
                  {opCardRef && opCardPick && root && (
                    <Link className="chip" data-testid="trace-opcard-chip"
                      to={operationCardHref(opCardRef, { range: windowRangeParam({ fromNs: root.startTime - 18e11, toNs: root.startTime + 18e11 }) })}
                      title={opCardPick.gateway
                        ? tr('endpoint.opcard.chipInnerHint').replace('{svc}', opCardPick.service).replace('{gw}', opCardPick.gateway.service)
                        : tr('endpoint.opcard.chipHint')}>
                      <span className="k">⇄</span><b>{tr('endpoint.opcard.chip')}</b>
                      <span data-testid="trace-opcard-svc"> · {opCardPick.service}</span>
                    </Link>
                  )}
                  {opCardPick?.gateway && root && (
                    <Link className="chip" data-testid="trace-opcard-gateway"
                      to={operationCardHref(opCardPick.gateway, { range: windowRangeParam({ fromNs: root.startTime - 18e11, toNs: root.startTime + 18e11 }) })}
                      title={tr('endpoint.opcard.gatewayHint').replace('{gw}', opCardPick.gateway.service)}>
                      {tr('endpoint.opcard.gatewayChip').replace('{op}', opCardPick.gateway.path)}
                    </Link>
                  )}
                </div>
                {/* v0.10.345 — dış link düğmeleri (Settings → Dış linkler): şablon
                    trace'in span attribute'larından çözülürse etkin, değilse eksikleri
                    söyleyen pasif düğme. Yeni sekmede açılır. v0.10.346 — satırın EN
                    SAĞINDA; renk ayardan (aracın marka rengi), yazı --on-accent.
                    v0.10.1522 — kartın altındaki ayrı satırdan eylem satırının sağına
                    taşındı (boşsa :empty gizler). */}
                <div className="trace-extlinks">
                  <ExternalLinkButtons spans={spans ?? []} traceId={id} selectedSpanId={selectedId} />
                </div>
              </div>
          </div>
          )}
        </section>

        {spans === undefined && <Spinner />}
        {spans === null && <Empty icon="⚠" title={tr(TRACE_LOAD_FAILURE_KEY[loadFailure])} />}
        {spans && spans.length > 0 && partial && !serverGrouped && (
          <div className="trace-partial-banner" role="status" data-testid="trace-partial-banner">
            {partialBannerText(partial, tr, lang)}
          </div>
        )}
        {spans && canNavigatePartial(partial) && (
          <Suspense fallback={null}>
            <TracePartialNav traceId={id} partial={partial} onCursor={c => { setCur({ id, c }); setGroupSimilar(false); }} />
          </Suspense>
        )}
        {spans && spans.length === 0 && source === 'mv_only' && stub && (
          // v0.6.34 — aged-out stub. trace_summary_5m still has
          // the aggregates but raw spans dropped past the 30-day
          // TTL. Render what we know so the operator gets context
          // instead of a blank "Trace not found".
          <div style={{
            padding: 16, border: '1px solid var(--border)',
            borderLeft: '3px solid var(--warn)',
            borderRadius: 6, background: 'var(--bg2)',
          }}>
            {stubReason === 'replica_miss' ? (
              /* v0.10.810 — TTL içinde ama ham span hiçbir replikada yok: "yaşlandı" demek yalan olurdu. */
              <>
                <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 4 }}>
                  {tr('traceD.replicaMiss.title')}
                </div>
                <p style={{ fontSize: 12, color: 'var(--text2)', margin: '4px 0 12px', lineHeight: 1.5 }}>
                  {tr('traceD.replicaMiss.body')}{' '}
                  <Link to="/system/clickhouse">{tr('traceD.replicaMiss.link')}</Link>.
                </p>
              </>
            ) : (
              <>
                <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 4 }}>
                  {tr('traceD.aged.title')}
                </div>
                <p style={{ fontSize: 12, color: 'var(--text2)', margin: '4px 0 12px', lineHeight: 1.5 }}>
                  {tr('traceD.aged.body')}
                  {/* i18n-exempt: file name */}
                  <code> config.yaml</code>.
                </p>
              </>
            )}
            <div style={{
              display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(140px, 1fr))',
              gap: 8, marginTop: 8,
            }}>
              <KPI label={tr('traceD.kpi.rootService')} value={stub.rootService || '—'} />
              <KPI label={tr('traceD.kpi.rootOp')} value={stub.rootName || '—'} />
              <KPI label={tr('traceD.kpi.spanCount')} value={stub.spanCount.toLocaleString()} />
              <KPI label={tr('traceD.kpi.errors')} value={stub.errorCount.toLocaleString()}
                   tone={stub.errorCount > 0 ? 'err' : undefined} />
              <KPI label={tr('traceD.kpi.duration')}
                   value={stub.durationMs.toFixed(stub.durationMs < 10 ? 2 : 0) + ' ms'} />
              <KPI label={tr('traceD.kpi.started')}
                   value={tsLong(stub.startTimeNs)} />
            </div>
          </div>
        )}
        {spans && spans.length === 0 && source !== 'mv_only' && (
          <Empty icon="⋮" title={tr('traceD.notFound')}>{thinnedNote}</Empty>
        )}
        {spans && spans.length > 0 && (
          <>
            {/* v0.10.351 (operatör) — "Source: Tempo fallback" şeridi KALDIRILDI:
                aynı bilgi PROVENANCE satırındaki "source: Tempo fallback" çipinde
                zaten var; iki yerde yazması yalnız yer yiyordu. */}
            {/* v0.8.332 (pivot Phase 3) — OTel span links, both directions.
                Renders NOTHING for the (vast) majority of traces that carry
                no links; see LinkedTracesSection. */}
            <LinkedTracesSection id={id} pageRange={range} />
            {/* v0.10.163 — pod şeridi (v0.10.137 TracePodsStrip) KALDIRILDI.
                Operatör (prod, 16 pod'lu trace): "üstte pod çok yer kaplıyor,
                gereksiz; kullanıcı isterse span'lerden pod'lara gider". Pod
                pivotu span detayındaki k8s attribute linklerinde (v0.10.150,
                SpanDetail k8sAttrHref + SpanK8sSection) — kapı:
                pages/traceNoPodsStrip.test.ts. */}
            {/* v0.10.1522 — dış link düğmeleri başlık kartının eylem satırına
                (sağda, "CoSRE'ye sor" ile aynı hizada) taşındı; burada ayrı satır yok. */}

            {/* Trace vs Logs (Uptrace-style) — uses the shared
                .tab-strip pattern so it visually matches Settings,
                Exceptions inbox, and Status Page admin tabs. */}
            <TabStrip ariaLabel={tr('traceD.tabsAria')} value={tab} onChange={setTab} style={{ marginBottom: 10 }} tabs={[
              { key: 'trace', label: <>{tn('tab.trace')} <span style={{ color: 'var(--text3)', marginLeft: 4 }} data-testid="trace-tab-count">{traceTabCount}</span></> },
              // v0.8.407 — count covers ES logs + span-event rows once fetched;
              // before the lazy ES fetch a ● hints that the trace already
              // carries log-like span events (zero-cost signal — no ES query
              // fires until the tab opens).
              { key: 'logs', label: <>{tn('tab.logs')} {logs
                ? <span style={{ color: 'var(--text3)', marginLeft: 4 }}>{logs.length + shownEventRows.length}</span>
                : shownEventRows.length > 0
                  ? <span style={{ color: 'var(--text3)', marginLeft: 4 }} title={tr('traceD.eventsHint').replace('{n}', String(shownEventRows.length))}>●</span>
                  : null}</> },
              // v0.10.913 — pod sayısı span'lardan (ek sorgu yok); pod'suz trace'te "—".
              { key: 'metrics', label: <>{tn('tab.metrics')} <span style={{ color: 'var(--text3)', marginLeft: 4 }}>{tracePodCount > 0 ? `${tracePodCount} pod` : '—'}</span></> },
              // v0.10.2548 — yalnız kısmi dev trace'te: bütün trace için adım özeti.
              ...(canNavigatePartial(partial) ? [{ key: 'steps' as const, label: tr('traceD.steps.tab') }] : []),
            ]} />

            {tab === 'trace' && (
              <>
                {/* Honest OTel provenance: W3C tracecontext linkage + sampling +
                    dropped-span counts so the operator never mistakes a partial
                    trace for a complete one. */}
                <TraceHonesty spans={spans} source={source} capped={!serverGrouped && spanCap.capped} totalSpans={spanCap.total} />
                <div ref={spanAreaRef} style={{ display: 'flex', alignItems: 'stretch', gap: 10, minHeight: 240 }}>
                  <div style={{ flex: 1, minWidth: 0 }}>
                    {/* v0.10.2551 — gruplu kipte dilime özgü şerit / süzgeç / atlama / kritik yol
                        gizli (bütün trace'i anlatmıyorlar); sayfalı kipte hepsi aynen. */}
                    {!serverGrouped && partial && canNavigatePartial(partial) && (
                      <span className="cell-hint" data-testid="trace-slice-scope">{tr('traceD.slice.scope')}</span>
                    )}
                    {!serverGrouped && <TraceServiceBreakdown spans={spans} services={analysis?.services}
                      active={svcFocusInfo.ids.size > 0 ? svcFocus : null} onPick={pickSvcFocus} />}
                    {!serverGrouped && <SpanFilterBar spans={spans} value={spanFilter} onChange={setSpanFilter}
                      matchCount={spanMatchIds ? spanMatchIds.size : null}
                      flags={fltFlags} onFlags={setFltFlags} errorCount={fltCounts.errors} slowNs={fltCounts.slowNs}
                      onStep={dir => { const next = stepMatch(matchOrder, selectedId, dir); if (next) jumpTo(next); }}
                      critCount={critSet?.size ?? 0}
                      critShow={showCritical} onCritShow={pickCritShow}
                      critFocus={critFocus} onCritFocus={pickCritFocus}
                      critOnly={critOnly} onCritOnly={critSegments ? setCritOnly : undefined}
                      repeatGroups={repeatGroups}
                      onRepeatChip={g => { setSpanFilter(g.name); setGroupSimilar(true); }}
                      jumps={jumpTargets} onJump={jumpTo} />}
                    {serverGrouped && partial ? (
                      <Suspense fallback={<Spinner />}>
                        <TraceGroupedWaterfall traceId={id} partial={partial} onGroupOff={() => setGroupSimilar(false)}
                          onJump={(c, sid) => { setGroupSimilar(false); setCur({ id, c }); setSelectedId(sid); setJumpId(sid); }} />
                      </Suspense>
                    ) : (
                    <TraceWaterfall spans={spans} selectedId={selectedId}
                      onSelect={id => setSelectedId(prev => toggleSpanSelection(prev, id))} // v0.10.693 — tekrar tık kapatır (kiosk 685)
                      evidenceIds={evidenceIds}
                      // v0.10.2549 — kısmi trace'te istemci ×N (yüklü dilim üzerinde) yanıltıcı:
                      // orada ×N sunucu gruplarını açar (serverGrouped); tam trace'te aynen.
                      groupSimilar={groupSimilar && !canNavigatePartial(partial)}
                      onGroupSimilarChange={setGroupSimilar}
                      criticalPathIds={critView.criticalPathIds} matchIds={spanMatchIds}
                      criticalSegments={critView.criticalSegments} onlyIds={critOnlyIds}
                      zoom={wfZoom} onZoom={setWfZoom}
                      focusIds={critFocus && critSet ? critSet
                        : svcFocusInfo.ids.size > 0 ? svcFocusInfo.ids : undefined}
                      linkedSpanIds={linkedIds} analysis={analysis} hereIds={hereIds}
                      revealSpanId={jumpId ?? svcFocusInfo.first ?? (svcTouched ? null : revealSpanId)}
                      logSignals={logSignals} onLogsClick={() => setTab('logs')}
                      /* v0.10.691 (operatör: "inline gösterim trace'te iyiymiş, Coremetry
                         içindeki trace'lerde de yapalım") — span detayı sağda yüzen panel
                         yerine TIKLANAN SATIRIN ALTINDA (kiosk 682 deseni; TraceWaterfall
                         renderDetail). Aynı SpanDetail, inline kipi. */
                      renderDetail={id => (sel && sel.spanId === id ? (
                        <SpanDetail inline span={sel} onClose={closeSpanPanel} traceSpans={spans ?? undefined}
                          logsFrom={logWin?.from} logsTo={logWin?.to} pageRange={range}
                          links={linkIndex.get(sel.spanId)} onSelectSpan={setSelectedId} />
                      ) : null)} />
                    )}
                  </div>
                </div>
              </>
            )}

            {/* v0.10.968 — gruplu pod tablosu + seçili pod paneli; analiz, kritik yol ve
                kırpılma bayrağı sayfadan (yeniden hesaplanmaz). */}
            {tab === 'steps' && canNavigatePartial(partial) && (
              <Suspense fallback={<Spinner />}>
                <TraceStepsPanel traceId={id} onJump={(c, sid) => {
                  setCur({ id, c }); setSelectedId(sid); setJumpId(sid); setTab('trace');
                }} />
              </Suspense>
            )}

            {tab === 'metrics' && (
              <TraceMetricsPanel traceId={id} spans={spans} analysis={analysis} criticalPath={criticalPath}
                spanCapped={spanCap.capped || !!analysis?.truncated}
                onShowPodSpans={showPodSpans} onOpenSpan={openSpanFromMetrics} />
            )}

            {tab === 'logs' && (
              <TraceLogsPanel logs={logs} degraded={logsDegraded}
                logsTotal={logsQuery.data?.total}
                eventRows={shownEventRows}
                oracleRows={oracleRows}
                oracleError={oracleQuery.isError}
                hiddenGrpcMsgs={hiddenGrpcMsgs}
                showGrpcMsgs={showGrpcMsgs}
                onToggleGrpcMsgs={toggleGrpcMsgs}
                traceServices={[...new Set((spans ?? []).map(sp => sp.serviceName).filter(Boolean))]} />
            )}
          </>
        )}
      </PageShell>
    </>
  );
}

// SpanFilterBar — v0.5.383. In-trace substring search input
// + match count badge. Operator types → matching spans glow
// in the waterfall, non-matches dim. Tree structure stays
// intact so the call hierarchy around each match remains
// readable. Also hosts the critical-path focus chip so the
// waterfall's two dimming modes live on one toolbar row.
// Eşleşme mantığı ve sayaç tek yerde: ./trace/traceSpanFilter (v0.10.2555).

// Uzun bir işlem adını çipe sığdır. Tam ad her zaman `title`da.
function shortName(n: string, max = 38): string {
  return n.length <= max ? n : n.slice(0, max - 1) + '…';
}

// Süre etiketi — çip "· 4.8s" gibi TEK bir sayı taşır; ms altına inen
// toplamlar zaten N+1 sayılmaz, ama fmtNs ölçeği kendi seçsin.
function repeatTotalLabel(totalMs: number): string {
  return fmtNs(totalMs * 1e6);
}

function SpanFilterBar({ spans, value, onChange, matchCount, flags, onFlags, errorCount, slowNs, onStep,
  critCount, critShow, onCritShow, critFocus, onCritFocus, critOnly, onCritOnly,
  repeatGroups, onRepeatChip, jumps, onJump }: {
  spans: SpanRow[];
  value: string;
  onChange: (v: string) => void;
  // v0.10.2555 — eşleşen span sayısı (null = süzgeç yok); sayım sayfanın
  // eşleşme kümesinden gelir (tek eşleştirici, ./trace/traceSpanFilter).
  matchCount: number | null;
  flags: SpanFilterFlags;
  onFlags: (f: SpanFilterFlags) => void;
  errorCount: number;
  /** "Yavaşlar" eşiği (p90, ns); null = az span, çip çizilmez. */
  slowNs: number | null;
  /** Sonraki (1) / önceki (-1) eşleşmeye git. */
  onStep: (dir: 1 | -1) => void;
  critCount?: number;
  // v0.10.2459 — "Kritik yol" anahtarı; kapalıyken odak/süzgeç çipleri gizli.
  critShow?: boolean;
  onCritShow?: (v: boolean) => void;
  critFocus?: boolean;
  onCritFocus?: (v: boolean) => void;
  // Dalga 3 — "Yalnız kritik yol" süzgeci (kesitler hazır olunca verilir).
  critOnly?: boolean;
  onCritOnly?: (v: boolean) => void;
  // v0.9.1277 — trace'in tekrar desenleri (traceRepeatGroups, toplam
  // süreye göre sıralı). Boşsa çip HİÇ çizilmez: sağlıklı bir trace'te
  // "0 desen" rozeti taşımak, kritik-yol çipinin critCount>0 disiplinini
  // bozardı ve uyarı rengini enflasyona uğratırdı.
  repeatGroups?: TraceRepeatGroup[];
  onRepeatChip?: (g: TraceRepeatGroup) => void;
  // v0.10.1953 (operatör: mockup "hızlı atlama") — kök hata ve en uzun dış çağrı (lib/traceJumps).
  jumps?: TraceJumps | null;
  onJump?: (spanId: string) => void;
}) {
  const t = useT();
  const lang = useLang();
  return (
    // v0.9.1277 — flexWrap: bu satır artık ÜÇ çip taşıyabiliyor (sayaç +
    // kritik yol + N+1) ve tekrar çipi bir işlem adı taşıyor. Sarmasız
    // hâlde dar ekranda input'u eziyordu.
    <div style={{ marginBottom: 8, display: 'flex', alignItems: 'center',
      gap: 8, flexWrap: 'wrap' }}>
      <input value={value} onChange={e => onChange(e.target.value)}
        aria-label={t('traceD.filter.aria')}
        placeholder={t('traceD.filter.ph')}
        style={{ flex: 1, maxWidth: 360, padding: '4px 10px', fontSize: 12,
                 background: 'var(--field-bg)', color: 'var(--text)',
                 border: '1px solid var(--border)', borderRadius: 4 }} />
      <span style={{ fontSize: 11, color: 'var(--text3)' }}>
        {matchCount !== null
          ? t('traceD.filter.matching').replace('{m}', count(matchCount, lang)).replace('{n}', count(spans.length, lang))
          : t(spans.length === 1 ? 'traceD.filter.span' : 'traceD.filter.spans').replace('{n}', count(spans.length, lang))}
      </span>
      {/* v0.10.2555 — eşleşmeler arası gezinme (şelale sırasıyla, uçta sarar) ve
          "Yalnız eşleşenler": eşleşenler atalarıyla kalır. Yalnız süzgeç varken. */}
      {matchCount !== null && matchCount > 0 && (
        <>
          <Chip pill size="xs" data-testid="trace-match-prev" aria-label={t('traceD.filter.prev')} title={t('traceD.filter.prev')}
            onClick={() => onStep(-1)}>↑</Chip>
          <Chip pill size="xs" data-testid="trace-match-next" aria-label={t('traceD.filter.next')} title={t('traceD.filter.next')}
            onClick={() => onStep(1)}>↓</Chip>
        </>
      )}
      {matchCount !== null && (
        <Chip pill active={flags.only} data-testid="trace-match-only" title={t('traceD.filter.only.tip')}
          onClick={() => onFlags({ ...flags, only: !flags.only })}>
          {t('traceD.filter.only')}
        </Chip>
      )}
      {/* Hızlı süzgeçler (metinle VE): hatalı span'ler; en uzun %10. Çip yalnız
          karşılığı varsa çizilir (hatasız trace'te "Hatalar 0" taşınmaz). */}
      {(errorCount > 0 || flags.errors) && (
        <Chip pill active={flags.errors} data-testid="trace-flt-errors" title={t('traceD.filter.errors.tip')}
          onClick={() => onFlags({ ...flags, errors: !flags.errors })}>
          {t('traceD.filter.errors')} <span className="mono">{count(errorCount, lang)}</span>
        </Chip>
      )}
      {(slowNs !== null || flags.slow) && (
        <Chip pill active={flags.slow} data-testid="trace-flt-slow"
          title={slowNs !== null ? t('traceD.filter.slow.tip').replace('{d}', fmtNs(slowNs)) : undefined}
          onClick={() => onFlags({ ...flags, slow: !flags.slow })}>
          {t('traceD.filter.slow')}
        </Chip>
      )}
      {/* v0.10.924 — buton bütünlüğü Faz 2: `.facet` + role=button
          taklidi yerine gerçek düğme (Chip); Enter/Space'i tarayıcı verir,
          `active` aria-pressed basar. */}
      {/* v0.10.1953 — hızlı atlama: tıkla → span seçilir, ataları açılır, satıra kayılır. Emoji yok (operatör). */}
      {onJump && jumps?.firstError && (
        <Chip pill data-testid="trace-jump-error" title={jumps.firstError.message || undefined}
          onClick={() => onJump(jumps.firstError!.spanId)}>
          {t('trace.jump.err').replace('{svc}', jumps.firstError.service)}
        </Chip>
      )}
      {onJump && jumps?.hot && (
        <Chip pill data-testid="trace-jump-slow" onClick={() => onJump(jumps.hot!.spanId)}>
          {t('trace.jump.slow').replace('{d}', fmtNs(jumps.hot.ms * 1e6))}
        </Chip>
      )}
      {onCritShow && (critCount ?? 0) > 0 && (
        <Chip pill active={!!critShow} data-testid="trace-crit-show"
          title={t('trace.critShow.tip')}
          onClick={() => onCritShow(!critShow)}>
          {t('trace.critShow')}
        </Chip>
      )}
      {critShow && onCritFocus && (critCount ?? 0) > 0 && (
        <Chip pill active={!!critFocus}
          title={t('traceD.critFocus.tip')}
          onClick={() => onCritFocus(!critFocus)}>
          {t('traceD.critFocus')} <span className="mono">{critCount}</span>
        </Chip>
      )}
      {critShow && onCritOnly && (critCount ?? 0) > 0 && (
        <Chip pill active={!!critOnly} data-testid="trace-crit-only"
          title={t('trace.critOnly.tip')}
          onClick={() => onCritOnly(!critOnly)}>
          {t('trace.critOnly')}
        </Chip>
      )}
      {/* v0.9.1277 — N+1 uyarı çipi. En pahalı tekrar desenini adıyla
          söyler; tıklayınca span filtresini o ada kurar VE ×N gruplamayı
          açar, yani tek tıkla "20 satırlık gürültü → tek ×20 satırı".
          Uyarı tonu at rest ⚠ glifinde (v0.10.924: Chip'te warn tonu yok,
          gövde nötr); `active` verilmez — çip bir anahtar değil, bir
          SIÇRAMA (filtre alanı zaten dolar). */}
      {onRepeatChip && repeatGroups && repeatGroups.length > 0 && (() => {
        const top = repeatGroups[0];
        const extra = repeatGroups.length - 1;
        const tip = [
          t('traceD.repeat.tipHead'),
          '',
          ...repeatGroups.slice(0, 5).map(g =>
            t('traceD.repeat.tipRow').replace('{n}', String(g.count)).replace('{svc}', g.service).replace('{name}', g.name).replace('{total}', repeatTotalLabel(g.totalMs))),
          ...(repeatGroups.length > 5 ? [t('traceD.repeat.tipMore').replace('{n}', String(repeatGroups.length - 5))] : []),
        ].join('\n');
        return (
          <Chip pill title={tip} onClick={() => onRepeatChip(top)}>
            <span className="s-warn">⚠</span> {shortName(top.name)} <span className="mono">×{top.count}</span>
            <span className="mono">· {repeatTotalLabel(top.totalMs)}</span>
            {extra > 0 && <span className="mono">{t('traceD.repeat.extra').replace('{n}', String(extra))}</span>}
          </Chip>
        );
      })()}
    </div>
  );
}

// LinkedTracesSection — v0.8.332 (pivot Phase 3). OTel span links for this
// trace, BOTH directions, from /api/traces/{id}/links (span_links +
// span_links_reverse PK scans, pivot Phase 2). Lazy fetch-on-render with
// staleTime = the endpoint's 30s serveCached TTL. Space discipline: renders
// NOTHING until data arrives AND at least one link exists — most traces
// carry no links and the header must not grow a permanent empty section
// (no spinner either, for the same reason).
// `pageRange` v0.9.1350 — bu şerit trace→trace atlıyor ve hedef yine bir
// /trace sayfası; operatörün İÇİNDE DURDUĞU pencere (sayfanın range'i)
// taşınır, bağlantılı trace'in kendi süresi DEĞİL. traceHref'in imzası
// zaten olay-penceresi şeklini reddediyor (lib/traceHref.ts).
function LinkedTracesSection({ id, pageRange }: { id: string; pageRange: TimeRange }) {
  const t = useT();
  const q = useQuery({
    queryKey: ['trace-links', id],
    queryFn: () => api.traceLinks(id),
    enabled: !!id,
    staleTime: 30_000,
  });
  // Flatten both directions into display rows, deduped by (direction, other
  // trace): a batch consumer declares one link per consumed span, but the
  // operator pivots per TRACE. Self-links (spans linking within this same
  // trace) are skipped — "links to itself" is noise on this surface.
  const rows = useMemo(() => {
    const d = q.data;
    if (!d) return [];
    const seen = new Set<string>();
    const out: { dir: 'out' | 'in'; other: string; attrs: number }[] = [];
    for (const l of d.outgoing ?? []) {
      const key = `out:${l.linkedTraceId}`;
      if (!l.linkedTraceId || l.linkedTraceId === id || seen.has(key)) continue;
      seen.add(key);
      out.push({ dir: 'out', other: l.linkedTraceId, attrs: Object.keys(l.attrs ?? {}).length });
    }
    for (const l of d.incoming ?? []) {
      const key = `in:${l.traceId}`;
      if (!l.traceId || l.traceId === id || seen.has(key)) continue;
      seen.add(key);
      out.push({ dir: 'in', other: l.traceId, attrs: Object.keys(l.attrs ?? {}).length });
    }
    return out;
  }, [q.data, id]);
  // v0.9.470 (dürüstlük A18) — yön başına 100 tavanı: len==cap tavan
  // işaretidir; batch fan-in'de gerçek producer listede olmayabilir.
  const linksCapped = (q.data?.outgoing?.length ?? 0) >= 100 || (q.data?.incoming?.length ?? 0) >= 100;
  if (rows.length === 0) return null;
  return (
    <div style={{
      marginBottom: 10, padding: '6px 10px',
      background: 'var(--bg2)',
      border: '1px solid var(--border)',
      borderLeft: '3px solid var(--accent2)',
      borderRadius: 4,
      fontSize: 12, display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap',
    }}>
      <span style={{
        fontSize: 11, fontWeight: 600, color: 'var(--text2)',
        textTransform: 'uppercase', letterSpacing: '0.3px',
      }} title={t('traceD.links.tip')}>
        {t('traceD.links.title')}
      </span>
      {linksCapped && (
        <span style={{ fontSize: 11, color: 'var(--warn)' }}
          title={t('traceD.links.capTip')}>
          {t('traceD.links.cap')}
        </span>
      )}
      {rows.map(r => (
        <span key={`${r.dir}:${r.other}`}
          style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
          <span style={{ color: 'var(--text3)', fontSize: 11 }}
            title={r.dir === 'out' ? t('traceD.links.outTip') : t('traceD.links.inTip')}>
            {r.dir === 'out' ? t('traceD.links.out') : t('traceD.links.in')}
          </span>
          {/* v0.10.977 — T5 tek monospace yığını: `var(--font-mono)` (tablo dışı
              öğelerde yazı boyu olduğu gibi kalır, yalnız yüz birleşti). */}
          <Link to={traceHref(r.other, { pageRange })}
            style={{ fontFamily: 'var(--font-mono)', fontSize: 11 }}>
            {r.other.slice(0, 8)}…
          </Link>
          <CopyButton value={r.other} title={t('traceD.links.copy')} />
          {r.attrs > 0 && (
            <span style={{ fontSize: 10, color: 'var(--text3)' }}
              title={t('traceD.links.attrsTip')}>
              · {t(r.attrs === 1 ? 'traceD.links.attr' : 'traceD.links.attrs').replace('{n}', String(r.attrs))}
            </span>
          )}
        </span>
      ))}
    </div>
  );
}

// Severity-helpers + per-log time formatter used to live
// here for the legacy custom .trace-logs grid. After v0.5.62
// the panel renders through the shared <LogTable> which
// handles all of that itself, so the helpers are gone.


export default function TraceDetailPage() {
  // v0.10.675 — trace kiosk modu (audit §3): aynı rota, ?kiosk=1 → kromsuz
  // TraceKiosk (şelale + loglar, bundle ucu). Kabuk dalı AppShell'de
  // (v0.10.673, lib/kioskMode.ts); TraceDetailInner'a dokunulmadı.
  const [sp] = useSearchParams();
  const kiosk = sp.get('kiosk') === '1';
  return (
    <Suspense fallback={<Spinner />}>
      {kiosk ? <TraceKiosk /> : <TraceDetailInner />}
    </Suspense>
  );
}


// SharePopover — Grafana-style two-tab share popover. Internal link
// is the current URL (preserves span/tab/range from the page state
// mirror). Public link mints a 24h time-boxed token via
// /api/traces/{id}/share that resolves to a no-auth /public/trace
// page; useful for handing a trace to support, customers, or anyone
// outside Coremetry without giving them an account.
function SharePopover({ traceId, onExport, onKiosk }: {
  traceId: string;
  /** v0.10.1969 — eylem satırından menüye taşınan iki eylem (dosya indirme, kiosk penceresi). */
  onExport?: () => void;
  onKiosk?: () => void;
}) {
  const confirm = useConfirm();
  const t = useT();
  const { user } = useAuth();
  // v0.8.102 — minting a public link is now open to any authenticated
  // user, viewers included (operator request: viewers hand traces to
  // support/vendors too; the backend audits every mint with the
  // actor's email). Revoke stays editor+ so a viewer can't nuke the
  // shared pool of active links — hence the separate canRevoke gate
  // on the per-share Revoke button below.
  const canShare = !!user;
  const canRevoke = user?.role === 'admin' || user?.role === 'editor';
  const wrapRef = useRef<HTMLDivElement>(null);
  // v0.8.551 — Esc hands focus back here; without it the keyboard lands on
  // <body> and the operator has to tab from the top of the page.
  const triggerRef = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const [internalCopied, setInternalCopied] = useState(false);
  const [publicURL, setPublicURL] = useState<string | null>(null);
  const [publicCopied, setPublicCopied] = useState(false);
  const [publicExpiresAt, setPublicExpiresAt] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // TTL picker — operator picks the share-link lifetime
  // instead of always getting 24h. Banking-scale operators
  // sharing with vendors / support tickets routinely want
  // 7-30d; in-team handoffs default to 24h.
  const [ttlHours, setTtlHours] = useState(24);
  // Active shares for this trace. Loaded when the popover
  // opens; refreshed after mint / revoke. 2026-11-21 — effect-fetch →
  // useTraceShares (yalnız açıkken; her açılış tazeler; hata = boş liste).
  const sharesQ = useTraceShares(traceId, open);
  const shares = (!sharesQ.isError && sharesQ.data) || [];
  const reloadShares = () => sharesQ.refetch();

  // v0.8.551 — was a hand-rolled copy of useOutsideClose (same mousedown
  // logic, same reasoning) sitting in a file that already imports the hook's
  // sibling behaviour. Now it uses the hook.
  const close = useCallback(() => setOpen(false), []);
  useOutsideClose(wrapRef, open, close);

  // Esc closes, and focus returns to the trigger — a popover that traps the
  // keyboard is worse than one that never opened. This file already binds
  // Escape for the span-detail panel, so the popover NOT honouring it was
  // the odd one out. Capture phase + stopPropagation so Esc dismisses the
  // popover WITHOUT also clearing the span selection underneath.
  // v0.9.950 (E2/Ö28) — KATMAN. Öncesi CAPTURE fazında dinleyip
  // stopPropagation çağıran EL YAPIMI bir öncelik yamasıydı ve tam da
  // katman modelinin genelleştirdiği şeydi: her yeni yüzey kendi
  // yamasını yazmak zorunda kalıyordu. Yığın "en son açılan en üstte"
  // dediği için popover span seçimini artık kendiliğinden gölgeliyor.
  useEscLayer(open, () => {
    setOpen(false);
    triggerRef.current?.focus();
  });


  // v0.8.551 — all three copy paths used to flash "Copied" unconditionally,
  // ignoring whether the write landed. On a plain-HTTP install that was a
  // false positive: the popover claimed success and the operator pasted
  // nothing. copyToClipboard reports the truth, so the flash now follows it.
  // Failure leaves the URL visible in the field to select by hand.
  // Flash is 1500ms to match every other copy surface (was 2000).
  const copyInternal = async () => {
    if (typeof window === 'undefined') return;
    // v0.10.1235 — göreli aralık sabitlenir (ShareButton sözleşmesi).
    if (!await copyToClipboard(absoluteShareHref(window.location.href, Date.now()))) return;
    setInternalCopied(true);
    setTimeout(() => setInternalCopied(false), 1500);
  };

  const generatePublic = async () => {
    setBusy(true); setError(null);
    try {
      const res = await api.shareTrace(traceId, ttlHours);
      setPublicURL(res.url);
      setPublicExpiresAt(res.expiresAt);
      // Auto-copy on generate so the common case is one-click. The token is
      // minted either way — a failed copy just means no flash; the URL is
      // on screen to take by hand.
      if (await copyToClipboard(res.url)) {
        setPublicCopied(true);
        setTimeout(() => setPublicCopied(false), 1500);
      }
      void reloadShares();
    } catch (e) {
      setError(e instanceof Error ? e.message : t('traceD.share.mintFailed'));
    } finally {
      setBusy(false);
    }
  };

  const copyPublic = async () => {
    if (!publicURL) return;
    if (!await copyToClipboard(publicURL)) return;
    setPublicCopied(true);
    setTimeout(() => setPublicCopied(false), 1500);
  };

  const revoke = async (token: string) => {
    // v0.9.1010 (C4) — bu site ONAYSIZDI. Tek tık, sunucuya yazan,
    // geri alınamayan bir iptal: linki elinde tutan HERKES anında 404
    // görüyordu ve operatörün geri dönüş yolu yoktu (token yeniden
    // üretilemez, yenisi başka bir URL'dir).
    if (!await confirm({
      title: t('traceD.share.revokeTitle'),
      body: <>…<code>{token.slice(-8)}</code> {t('traceD.share.revokeBody1')} <b>{t('traceD.share.revokeNow')}</b>
        {t('traceD.share.revokeBody2')}</>,
      confirmLabel: t('traceD.share.revokeConfirm'),
      danger: true,
    })) return;
    try {
      await api.revokeTraceShare(token);
      // If we revoked the one just minted, clear the URL slot
      // so the popover returns to the "generate" affordance.
      if (publicURL && publicURL.includes(token)) {
        setPublicURL(null);
        setPublicExpiresAt(null);
      }
      void reloadShares();
    } catch (e) {
      setError(e instanceof Error ? e.message : t('traceD.share.revokeFailed'));
    }
  };

  return (
    <div ref={wrapRef} style={{ position: 'relative' }}>
      {/* v0.8.543 — same accent tint + leftIcon as ShareButton, so the
          Share control reads the same on /trace as on /problems, /logs and
          /explore. Operator-reported: it was the lone `secondary` grey.
          The atom's leftIcon already does the inline-flex/gap this used to
          hand-roll. Trigger only — the popover behind it stays a share
          MANAGER (public token mint, TTL, revoke), which is why it isn't
          folded into ShareButton. */}
      <Button variant="accent"
        ref={triggerRef}
        onClick={() => setOpen(o => !o)}
        title={t('traceD.share.tip')}
        aria-haspopup="dialog"
        aria-expanded={open}
        leftIcon={<IconLink />}>
        {t('traceD.share.btn')}
      </Button>
      {/* aria-label: role="dialog" without an accessible name is announced
          as a bare "dialog". Not aria-modal — focus is deliberately NOT
          trapped; this is a popover, and Esc/outside-click dismiss it. */}
      {open && (
        <div role="dialog" aria-label={t('traceD.share.tip')} style={{
          position: 'absolute', right: 0, top: 'calc(100% + 6px)', zIndex: 'var(--z-popover)',
          width: 380, padding: 12,
          background: 'var(--bg2)', border: '1px solid var(--border)',
          borderRadius: 6, boxShadow: '0 8px 24px rgba(0,0,0,0.30)',
        }}>
          {/* Internal link section */}
          <div style={{ fontSize: 11, fontWeight: 600, color: 'var(--text2)',
                        textTransform: 'uppercase', letterSpacing: '0.3px', marginBottom: 6 }}>
            {t('traceD.share.internal')}
          </div>
          <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 8, lineHeight: 1.5 }}>
            {t('traceD.share.internalHint')}
          </div>
          <Button variant="secondary" onClick={copyInternal}
            leftIcon={internalCopied ? <IconCheck /> : <IconLink />}
            style={{ width: '100%', display: 'inline-flex', justifyContent: 'center',
                     color: internalCopied ? 'var(--ok)' : undefined }}>
            {internalCopied ? t('traceD.share.copied') : t('traceD.share.copyUrl')}
          </Button>

          {canShare && (
            <>
          {/* Divider */}
          <div style={{ borderTop: '1px solid var(--divider)', margin: '14px -12px' }} />

          {/* Public link section */}
          <div style={{ fontSize: 11, fontWeight: 600, color: 'var(--text2)',
                        textTransform: 'uppercase', letterSpacing: '0.3px', marginBottom: 6 }}>
            {t('traceD.share.public')}
          </div>
          <div style={{ fontSize: 11, color: 'var(--text3)', marginBottom: 8, lineHeight: 1.5 }}>
            {t('traceD.share.publicHint')}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 8, fontSize: 11 }}>
            <span style={{ color: 'var(--text2)' }}>{t('traceD.share.expiresIn')}</span>
            <select value={ttlHours}
              onChange={e => setTtlHours(Number(e.target.value))}
              style={{ fontSize: 11, padding: '2px 4px' }}>
              <option value={1}>{t('traceD.share.ttl.h1')}</option>
              <option value={24}>{t('traceD.share.ttl.h24')}</option>
              <option value={24 * 7}>{t('traceD.share.ttl.d7')}</option>
              <option value={24 * 30}>{t('traceD.share.ttl.d30')}</option>
            </select>
          </div>
          {!publicURL ? (
            <Button variant="primary" onClick={generatePublic} loading={busy}
              leftIcon={<IconLink />}
              style={{ width: '100%', display: 'inline-flex', justifyContent: 'center' }}>
              {t('traceD.share.generate')}
            </Button>
          ) : (
            <>
              <div style={{ display: 'flex', gap: 6 }}>
                <input value={publicURL} readOnly
                  onClick={e => (e.target as HTMLInputElement).select()}
                  style={{ flex: 1, fontSize: 11, fontFamily: 'var(--font-mono)' }} />
                <Button variant="secondary" size="sm" onClick={copyPublic}
                  leftIcon={publicCopied ? <IconCheck /> : <IconLink />}
                  className={publicCopied ? 'is-ok' : undefined}>
                  {publicCopied ? t('traceD.share.copied') : t('traceD.share.copy')}
                </Button>
              </div>
              {publicExpiresAt && (
                <div style={{ fontSize: 10, color: 'var(--text3)', marginTop: 6 }}
                     title={tsLong(publicExpiresAt)}>
                  {t('traceD.share.expires').replace('{when}', tsRel(publicExpiresAt))}
                </div>
              )}
            </>
          )}
          {error && (
            <div style={{ marginTop: 8, fontSize: 11, color: 'var(--err)' }}>{error}</div>
          )}
          {/* Active shares for this trace — operator audits
              what's already out there + revokes leaks
              without having to remember tokens. Empty list
              hides the whole block so the popover stays
              tidy when there's nothing to manage. */}
          {shares.length > 0 && (
            <div style={{ marginTop: 14, paddingTop: 12, borderTop: '1px solid var(--divider)' }}>
              <div style={{ fontSize: 11, fontWeight: 600, color: 'var(--text2)',
                            textTransform: 'uppercase', letterSpacing: '0.3px', marginBottom: 6 }}>
                {t('traceD.share.active').replace('{n}', String(shares.length))}
              </div>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
                {shares.map(s => (
                  <div key={s.token} style={{
                    display: 'flex', alignItems: 'center', gap: 6,
                    fontSize: 11, color: 'var(--text2)',
                  }}>
                    <span style={{
                      fontFamily: 'var(--font-mono)',
                      flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap',
                    }} title={t('traceD.share.rowTip').replace('{who}', s.createdBy || t('traceD.share.unknown')).replace('{when}', tsLong(s.expiresAt))}>
                      …{s.token.slice(-8)} · {s.createdBy || t('traceD.share.unknown')}
                    </span>
                    <span style={{ fontSize: 10, color: 'var(--text3)', whiteSpace: 'nowrap' }}
                          title={tsLong(s.expiresAt)}>
                      {tsRel(s.expiresAt)}
                    </span>
                    {canRevoke && (
                      <Button variant="ghost-danger" size="sm"
                        onClick={() => void revoke(s.token)}>
                        {t('traceD.share.revoke')}
                      </Button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          )}
            </>
          )}
          {(onExport || onKiosk) && (
            <div className="trace-share__more">
              <div className="trace-share__more-h">{t('traceD.share.more')}</div>
              <div className="trace-share__more-row">
                {/* v0.10.1969 — eskiden eylem satırındaki ayrı düğmeler. */}
                {onExport && (
                  <Button variant="secondary" size="sm" leftIcon={<IconDownload />}
                    onClick={() => { setOpen(false); onExport(); }}
                    title={t('traceD.share.exportTip')}>
                    {t('traceD.share.export')}
                  </Button>
                )}
                {onKiosk && (
                  <Button variant="secondary" size="sm"
                    onClick={() => { setOpen(false); onKiosk(); }}
                    title={t('traceD.share.kioskTip')}>
                    {/* i18n-exempt: product mode name */}
                    ⧉ Kiosk
                  </Button>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}


// exportTraceJSON triggers a browser download of the full trace as a
// pretty-printed JSON file. Filename includes a short trace-id prefix
// so a folder of exports stays scannable. Pure client-side — no
// extra round-trip; the spans are already loaded.
function exportTraceJSON(traceId: string, spans: unknown[]) {
  const payload = JSON.stringify({ traceId, spans }, null, 2);
  const blob = new Blob([payload], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `trace-${traceId.slice(0, 12)}.json`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}

// v0.6.34 — small inline KPI tile for the aged-out stub panel.
// Kept here rather than reusing /admin/clickhouse's KPI because
// that one carries the page's specific styling assumptions and
// would tangle the import graph.
function KPI({ label, value, tone }: {
  label: string;
  value: string;
  tone?: 'err';
}) {
  return (
    <div style={{
      padding: '8px 10px', borderRadius: 4,
      background: 'var(--bg)', border: '1px solid var(--border)',
    }}>
      <div style={{
        fontSize: 10, color: 'var(--text3)', textTransform: 'uppercase',
        letterSpacing: 0.4, marginBottom: 2,
      }}>{label}</div>
      <div style={{
        fontSize: 13, fontWeight: 600,
        color: tone === 'err' ? 'var(--err)' : 'var(--text)',
        fontFamily: 'var(--font-mono)',
      }}>{value}</div>
    </div>
  );
}

// ExternalLinkButtons — v0.10.345. Şablonlar 5 dk taze (admin değiştirince
// sayfa yenilemesi yeter); render saf (lib/externalLinks.ts, test).
//
// v0.10.566 (operatör) — kimlik ARTIK ÖNCE LOG GÖVDESİNDEN: trace'in
// loglarında request_id varsa link onunla üretilir (channelCode gönderilmez),
// yoksa bugünkü span-attribute yolu (function_id + channel_code) aynen çalışır.
// Bir trace'te birden fazla request_id / function_id olabildiği için kazanan
// span'i sunucu seçer (seçili span → ilk hatalı span → root); seçili span
// değişince sorgu anahtarı da değişir, yani operatörün baktığı span kimliği
// belirler. Descriptor yoksa/hata verirse eski yola düşülür (geriye dönük).
function ExternalLinkButtons({ spans, traceId, selectedSpanId }: { spans: SpanRow[]; traceId: string; selectedSpanId: string | null }) {
  const t = useT();
  const q = useQuery({ queryKey: ['external-links'], queryFn: () => api.externalLinks(), staleTime: 5 * 60_000 });
  const links = q.data?.links ?? [];
  // v0.10.568 — sunucuya HANGİ attribute anahtarlarını arayacağını söyleriz:
  // şablonların `requires` alanı. Anahtar kümesi sorgu ANAHTARINA da girer;
  // girmezse admin bir şablona yeni bir `requires` eklediğinde React Query
  // eski (dar) cevabı taze sayar ve menü o anahtarı ASLA göstermezdi —
  // "kural var, ekranda yok" sınıfı.
  const idKeys = identityKeysFromLinks(links);
  const keysParam = idKeys.join(',');
  const identQ = useQuery({
    queryKey: ['trace-link-identity', traceId, selectedSpanId ?? '', keysParam],
    queryFn: ({ signal }) => api.traceLinkIdentity(traceId, selectedSpanId ?? undefined, idKeys, signal),
    enabled: !!traceId,
    staleTime: 30_000,
  });
  const base = collectLinkCtx(spans);
  const ident = identQ.data;
  // Descriptor attrs BASE'i EZER: sunucu kazanan span önceliğiyle birleştirdi,
  // istemci ise kök-span önceliğiyle. Yalnız DOLU değerler ezer — boş bir
  // sunucu değeri, çözülen bir attribute'u sessizce düşürmesin.
  const ctx = base && ident
    ? {
        ...base,
        attrs: Object.entries(ident.attrs ?? {}).reduce(
          (acc, [k, v]) => (v ? { ...acc, [k]: v } : acc), { ...base.attrs } as Record<string, string>),
        requestId: ident.requestId,
        // v0.10.567 — tarih dilimi sunucudan (reqid.timezone); descriptor
        // yoksa renderer varsayılana (Europe/Istanbul) düşer.
        tz: ident.tz,
      }
    : base;
  if (links.length === 0) return null;
  // v0.10.566 — grup: aynı gruptan yalnız ÇÖZÜLEN ilk link çizilir (birincil
  // {{requestId}}, yedek {{attr.function_id}}); grupsuz link bugünkü gibi tekil.
  const rows = pickGroupedLinks(links, l => (ctx ? renderExternalLink(l.urlTemplate, ctx) : { url: undefined, missing: [t('traceD.ext.noSpan')] as string[] }));
  // Kimliğin nereden geldiğini tooltip söyler — operatör "neden bu link?"
  // sorusunu ekranda cevaplasın (log gövdesi mi, span attribute'u mu).
  const srcNote = ident ? t('traceD.ext.srcNote').replace('{src}', ident.source === 'log' ? t('traceD.ext.srcLog') : ident.source === 'span' ? t('traceD.ext.srcSpan') : t('traceD.ext.srcNone')) + (ident.note ? ` — ${ident.note}` : '') : '';
  // ASLA null sözleşmesi sunucuda; istemci yine de eski (identities taşımayan)
  // bir sürüme karşı dayanıklı: `?? []` → aday yok → bugünkü tek düğme.
  const identities = ident?.identities ?? [];
  return (
    <>
      {rows.map(({ link: l, url, missing }) => (
        <ExternalLinkRow key={l.label} link={l} url={url} missing={missing}
          ctx={ctx} identities={identities} srcNote={srcNote} />
      ))}
    </>
  );
}

// ExternalLinkRow — v0.10.568 (operatör, 2026-09-08): "Farklı function_id'ler
// alt span'lerde ama aynı trace'te olabilir… kullanıcıya hangi function_id'ye
// gitmek istersin diye seçenek verelim."
//
// v0.10.566'da kazananı sunucu seçiyordu ve seçim EKRANDA GÖRÜNMÜYORDU:
// operatör düğmeye basıyor, üç adaydan birine gidiyor, hangisine gittiğini
// bilmiyordu. Menü o sessiz seçimi görünür kılar.
//
// İki kural bilinçli:
//   • Aday ≤ 1 ise BUGÜNKÜ tek düğme, ok YOK — tek seçenekli bir menü,
//     operatöre olmayan bir karar sordurur.
//   • Ana tık DEĞİŞMEZ: kazanan kimliğin linkini açar. Ok ayrı bir hedef,
//     yani bugünkü kas hafızası bozulmaz.
//
// Satır tıklaması AYNI şablonu çözer, yalnız ctx'in kimlik alanı değişir
// (identityOverrideCtx) — düğme ile menü zamanla ayrışamaz, çünkü tek
// render yolu var.
function ExternalLinkRow({ link: l, url, missing, ctx, identities, srcNote }: {
  link: ExternalLink;
  url?: string;
  missing: string[];
  ctx: ExternalLinkCtx | null;
  identities: TraceLinkCandidate[];
  srcNote: string;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const close = useCallback(() => setOpen(false), []);
  useOutsideClose(wrapRef, open, close);
  // v0.9.950 KATMAN disiplini: menü en son açılan katman olarak yığına girer,
  // yani Esc span seçimini değil MENÜYÜ kapatır. Odak tetiğe döner.
  useEscLayer(open, () => { setOpen(false); triggerRef.current?.focus(); });

  const ok = !!url;
  // Renk AYARDAN gelir (veri), token değil: marka rengi araca özgü; yazı --on-accent.
  const fill = l.color ? { background: l.color, borderColor: l.color, color: 'var(--on-accent)' } : undefined;
  const tip = ok
    ? t('traceD.ext.openTip').replace('{label}', l.label).replace('{url}', url)
    : t('traceD.ext.missingTip').replace('{label}', l.label).replace('{fields}', missing.join(', '));
  const title = srcNote ? `${tip}\n${srcNote}` : tip;
  // v0.10.348 (operatör) — "Explain this trace" ile aynı boyut (md).
  const mainBtn = (withArrow: boolean) => {
    // Ok bitişikse ana düğmenin SAĞ köşeleri düzleşir: iki ayrı hedef ama
    // tek bir kontrol gibi okunur (split button).
    const joined = withArrow ? { borderTopRightRadius: 0, borderBottomRightRadius: 0 } : undefined;
    return ok
      ? <Button variant="secondary" size="md" title={title} style={{ ...fill, ...joined }}
          // v0.10.1315 — şablon linki appLinkKind'den geçer (javascript: açılmaz);
          // iç yol da YENİ sekmede kalır (düğme "yeni sekmede" vaat ediyor).
          onClick={() => { if (appLinkKind(url)) window.open(url, '_blank', 'noopener,noreferrer'); }}>{l.label} ↗</Button>
      : <Button variant="secondary" size="md" disabled title={title}
          style={fill ? { ...fill, opacity: 0.55, ...joined } : joined}>{l.label} ↗</Button>;
  };

  if (identities.length <= 1) return mainBtn(false);

  // Her aday, düğmenin ÇİZDİĞİ şablonla çözülür (grup seçimi v0.10.566
  // korunur: `l` zaten o grupta çizilen link). Çözülmeyen aday PASİF satır
  // olur ve title eksikleri söyler — sessizce kaybolmaz.
  const resolved = identities.map(cand => {
    const octx = identityOverrideCtx(ctx, cand);
    const r = octx ? renderExternalLink(l.urlTemplate, octx) : { url: undefined, missing: [t('traceD.ext.noSpan')] as string[] };
    return { cand, url: r.url, missing: r.missing };
  });
  // request_id adayları üstte (birincil yol), span adayları anahtar anahtar altta.
  // v0.10.572 (operatör: "bazen requestid AcmRequestId olarak logta yazıyor")
  // — log başlığı sunucunun okuduğu GERÇEK alan adını taşır ve log tarafı da
  // anahtara göre gruplanır: aynı trace'te iki farklı ad geçebilir.
  const logSections: Array<{ title: string; items: typeof resolved }> = [];
  const spanSections: Array<{ title: string; items: typeof resolved }> = [];
  for (const r of resolved) {
    const isLog = r.cand.source === 'log';
    const bucket = isLog ? logSections : spanSections;
    const key = r.cand.key || (isLog ? 'request_id' : 'span attribute');
    const title = isLog ? t('traceD.ext.fromLog').replace('{key}', key) : key;
    const g = bucket.find(x => x.title === title);
    if (g) g.items.push(r); else bucket.push({ title, items: [r] });
  }
  const sections = [...logSections, ...spanSections];

  return (
    // v0.10.928 — .btn-split: hover/odak eden yarı öne gelir (dolgusuz
    // ikincil butonun koyulaşan kenarı -1px bindirmede örtülmesin).
    <span ref={wrapRef} className="btn-split" style={{ position: 'relative', display: 'inline-flex' }}>
      {mainBtn(true)}
      <IconButton
        ref={triggerRef}
        aria-label={t('traceD.ext.pickAria').replace('{label}', l.label).replace('{n}', String(identities.length))}
        aria-haspopup="menu"
        aria-expanded={open}
        icon="▾"
        variant="secondary"
        size="md"
        tooltip={t('traceD.ext.pickTip').replace('{n}', String(identities.length))}
        onClick={() => setOpen(o => !o)}
        // v0.10.570 (operatör: "üst üste bindi sanki") — .btn-icon.ib-md SABİT
        // 28×28 kare; yanındaki Button md dolgudan daha uzun, yani ok kısa
        // kalıp basamak yapıyordu ve dolgulu renkte iki parça üst üste binmiş
        // gibi okunuyordu. Yükseklik KARDEŞTEN gelsin: alignSelf stretch +
        // height auto sınıfın height:28px'ini ezer (satır içi stil > sınıf).
        // Genişlik kare kalır, ok dar bir şerit olarak durur.
        style={{
          borderTopLeftRadius: 0, borderBottomLeftRadius: 0, marginLeft: -1,
          alignSelf: 'stretch', height: 'auto', ...fill,
        }}
      />
      {open && (
        <div
          role="menu"
          aria-label={t('traceD.ext.menuAria').replace('{label}', l.label)}
          style={{
            position: 'absolute', top: '100%', right: 0, marginTop: 4,
            minWidth: 300, maxWidth: 420, background: 'var(--bg2)',
            border: '1px solid var(--border)', borderRadius: 'var(--radius-sm)',
            boxShadow: 'var(--shadow-pop)', padding: 4, zIndex: 'var(--z-dropdown)',
            textAlign: 'left',
          }}>
          <div style={{
            display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', gap: 12,
            padding: '4px 10px 6px', borderBottom: '1px solid var(--divider)', marginBottom: 4,
          }}>
            <span style={{ fontSize: 12, fontWeight: 600, color: 'var(--text)' }}>{t('traceD.ext.which')}</span>
            {/* v0.10.568 — sunucu aday listesini 10'da kesebilir; sayıyı "tamam"
                sanmasın diye kesilme notu BAŞLIKTA (tooltip'te kalsa menü açıkken
                görünmezdi). */}
            <span style={{ fontSize: 11, color: 'var(--text3)' }} title={srcNote || undefined}>
              {t('traceD.ext.count').replace('{n}', String(identities.length))}{srcNote.includes('gösterilmiyor') ? t('traceD.ext.truncated') : ''}
            </span>
          </div>
          {sections.map((sec, si) => (
            <div key={sec.title}>
              {si > 0 && <div style={{ height: 1, background: 'var(--divider)', margin: '4px 6px' }} />}
              <div style={{ fontSize: 10.5, color: 'var(--text3)', padding: '4px 10px 2px', letterSpacing: .3 }}>{sec.title}</div>
              {sec.items.map(({ cand, url: cu, missing: cm }) => (
                <MenuItem
                  key={`${cand.key}:${cand.spanId ?? ''}:${cand.value}`}
                  disabled={!cu}
                  // Boş dize de yuvayı çizdirir: bazı satırlarda girinti olup
                  // bazılarında olmaması menüyü bozuk gösterirdi (.menuitem-icon).
                  icon={cand.used ? '●' : cand.isError ? '⚠' : ''}
                  // TAM değer title'da — kısaltma bilgi saklamaz.
                  title={cu ? `${cand.value}\n${t('traceD.ext.openTip').replace('{label}', l.label).replace('{url}', cu)}` : `${cand.value}\n${t('traceD.ext.candMissing').replace('{fields}', cm.join(', '))}`}
                  onClick={() => {
                    if (!cu) return;
                    setOpen(false);
                    if (appLinkKind(cu)) window.open(cu, '_blank', 'noopener,noreferrer'); // v0.10.1315
                  }}>
                  <span style={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
                    <span style={{ display: 'flex', gap: 8, alignItems: 'baseline', minWidth: 0 }}>
                      {/* v0.10.977 — T5: 12px + monospace = `.mono` sınıfı (tablo dışında 12px). */}
                      <span className="mono" style={{ color: 'var(--text)' }}>{shortIdentity(cand.value)}</span>
                      {/* v0.10.569 — gevşek eşleşme İLAN EDİLİR: "buldum" ile
                          "doğruladım" ayrı şeyler; operatör tıklamadan önce bilsin. */}
                      <span style={{ fontSize: 11, color: cand.loose ? 'var(--warn)' : 'var(--text3)' }}>
                        {identityRoleTR(cand.role)}{cand.loose ? t('traceD.ext.loose') : ''}
                      </span>
                    </span>
                    <span style={{ fontSize: 11, color: 'var(--text3)', overflow: 'hidden', textOverflow: 'ellipsis' }}>
                      {[cand.service, cand.spanName].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                </MenuItem>
              ))}
            </div>
          ))}
        </div>
      )}
    </span>
  );
}
