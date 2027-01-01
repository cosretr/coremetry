import { expandTraceResources } from './traceWire'; // v0.10.2546
import { requestErrorBody } from './serverText'; // sunucu hata metni arayüz dilinde (CoSRE hep Türkçe)
import type {
  LogRow, LogsSearchSettings, LogsBusinessField, DisplayPref, // v0.10.1831 / v0.10.1832 / v0.10.1853
  NativeDetectorsView, ShellFeatures,
OracleLogsResponse, CopilotScopeNames, CosreRouteRED,
  McpServersSnapshot, McpServerInput, McpServerTestResult,
  PurgeStatus,
  Service, ServiceEdge, TracesResponse, TracesExtrasResponse, TraceDetailResponse, TraceBundleResponse,
  CHMeasureResponse,
  LogsResponse, LogsMyTeam, LogsScope, LogFieldStats, NotificationLogEntry, MetricInfo, MetricNameSearchResult,
  HealthInfo, SortColumn, SortOrder,
  ProfileRow, ProfileDetail, ProfileHotspotsResponse, SpanHotspotsResponse, AggregateRow, SpanMetricSeries, SpanMetricResult, HistogramResult,
  MetricQueryResult,
  MetricResolveResult,
  EndpointRow, EndpointsListResponse, EndpointDetail, EndpointSplitResponse, EndpointDownstream, EndpointCallersResponse, OperationCardPayload,
  AlertRule, Problem, EvaluatorHealth, WatcherImportResult, WatcherSummaryEntry, WatcherHistory,
  Runbook, RunbookExecution,
  Dashboard, DashboardSummary, SLO, SLORow, SLOStatus,
  SMTPSettings, NotificationChannel, ChannelHealthRow,
  ExceptionGroup, ExceptionGroupState, ExceptionSample, OccurrencePoint, OracleGroupInfo,
  SparklineBucket, OperationSummary,
  SystemStatus,
  Monitor, MonitorResult, MonitorRow,
  StatusPageConfig, StatusComponent, StatusSubscriber,
  RetentionSpec,
  AISettings, AISettingsInput, AIModelProfileInput, AIProfilesPayload, AIProfileTestResult, AIKeyRevealTarget, AIKeyRevealResult, AISurfaceMap, AIThinkingPayload, AIThinkMode,
  AnomalyVerdict, AnomalyVerdictKind,
  TempoSnapshot, TempoSettingsInput,
  OidcSettingsSnapshot, OidcSettingsInput, OidcTestResult,
  VMSnapshot, VMSettingsInput, VMTestResult,
  OracleSnapshot, OracleSettingsInput, OracleSource, OracleTestResult, OracleStatusPayload,
  DevOpsSnapshot, DevOpsSettingsInput, DevOpsTestResult, DevOpsResolveDryRun, StackFramesResult, CodeLinkInput, CodeLinkResult, StackOriginResult,
  EntityClustersResponse, EntityListResponse, EntityDetailResponse, EntityLogCoverage, EntityServicesResponse, EntityMetricsResponse, EntityContainersResponse, EntityLatencyResponse,
  ServicePodsResponse, EntitySyncResponse,
  ThanosClusterProbe,
  ThanosSnapshot, ThanosSettingsInput, ClusterPodsResponse, ClusterPodDetail, ClusterPodResources, ClusterPodThrottle,
  ClusterNodesResponse, ClusterSummary, ClusterNamespacesResponse,
  ClusterPodsTrendResponse, ClusterNamespaceDetailResponse, ClusterNetworkTrendResponse, ClusterDeploymentsResponse, ClusterResourceTrendResponse, ClusterAlertsResponse, ClusterDeployTrendResponse, ClusterJMXTrendResponse, ClusterJMXMetricsResponse,
  KibanaSettings,
  Role, LDAPConfig, LDAPDirectoryUser,
  FilterExpr,
  ESQueryError, ESRequestStats, ESLogstoreSnapshot, ESLogstoreInput,
  OtlpExemplar, TraceLinks, TraceCountResponse, TraceErrorHistogramResponse, CorrelationLinkSettings,
  ExceptionTriageConfig, ExceptionP1Preview, ProblemPriorityConfig, MetricExclusions, AnomalyTrackedConfig,
  InsightKind, InsightResponse, InsightSignal, InsightLink, InsightChartSpec,
  AnomalyPromotionConfig, AnomalySensitivityConfig, AnomalyREDSourceStats, TailPoint, LogPatternsResult, LogTemplate, TraceFacet, TraceFacetsResponse, DBSlowQueryConfig, StatementSearchRow,
  CopilotStartersResponse, LoginSummary,
  ProblemEngineReport, ProblemEngineSetting,
} from './types';
import { encodeMetricQuery, type MetricQuery } from './metricQuery';
// withMetricSource — v0.9.1151 deneme modu. Sayfa URL'sindeki
// ?metricsrc=vm|ch işaretini metrik uçlarının sorgu dizesine basar. TEK
// yardımcı, çünkü yarısı param'lı yarısı param'sız bir sayfa (ör. grafik
// VM'den, picker CH'den) adları bir backend'den alıp öbürüne sorar: boş
// seri, ve operatör "VM'de veri yok" sonucuna varır. Gerekçenin tamamı
// lib/metricSource.ts başlığında.
import { withMetricSource } from './metricSource';
// readSSE — `event:`/`data:` çerçeve okuyucusu. v0.9.1127'de bu dosyanın
// içinden (copilotChat'in gövdesinden) çıkarıldı: ikinci tüketici (akan
// ✨ Explain) gelince gömülü ayrıştırıcı ikinci kopya demekti.
import { readSSE } from './sse';
import { currentLang, t as tl, uiT } from './i18n'; // v0.10.2292 — akış hata metni arayüz dilinde
// GoDuration — every `since` below is forwarded to Go's time.ParseDuration,
// which has no day unit; see the type's comment in utils.ts.
import type { GoDuration } from './utils';
import { decodeBundle, SERIES_ENC, type CompactSeries } from './seriesCompact';
import { withTzQuery } from './browserTz'; // v0.10.745 — kanıt damgaları operatör diliminde
import { buildCopilotChatContext } from './copilotChatContext'; // v0.10.1648 — v1/v2 ortak sohbet bağlamı

// Empty base = same origin (works in production where Go serves both UI and API).
// In dev, Next.js rewrites /api/* to http://localhost:8088 (see next.config.mjs).
const API_BASE = import.meta.env.VITE_API_BASE ?? '';

// Subclass so callers (and the AuthProvider) can detect "session expired"
// without string-matching error messages.
export class UnauthorizedError extends Error {
  constructor(msg = 'unauthorized') { super(msg); this.name = 'UnauthorizedError'; }
}

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: (() => void) | null) {
  onUnauthorized = fn;
}

// Default per-request timeout. CH queries that hit the
// max_execution_time guard return an error quickly, but a hung
// upstream (network blip, CH cluster restart) would otherwise
// leave the fetch pending forever — the UI surfaces this as a
// spinner that never resolves. 60s is generous enough for the
// heaviest read on prod scale (raw spans scan with filters) and
// short enough that the operator gets a real error instead of
// a stuck page. Callers that need longer can pass their own
// signal via init.
const DEFAULT_REQUEST_TIMEOUT_MS = 60_000;

/** Akan ✨ Explain'in çağıran tarafındaki isteğe bağlı kancaları. */
export interface ExplainStreamOpts {
  /** Verilirse istek `?stream=1` ile gider ve token'lar buradan akar. */
  onDelta?: (text: string) => void;
  /** "Yeniden sor" uçuştaki akışı iptal eder. */
  signal?: AbortSignal;
  /** v0.10.83 — true ise ?refresh=1 gider: sunucu explain önbelleğini
   *  ATLAR ve taze LLM cevabı üretip eskisinin üzerine yazar. Yalnız
   *  operatörün AÇIK "Yeniden sor" tıkı bunu geçer; otomatik koşular
   *  önbellekten faydalanır. */
  fresh?: boolean;
  /** v0.10.432 (D8) — açılış kaynağı (`?src=nudge`): sunucu yüzey etiketini
   *  "explain-trace:nudge" yapar; /ai baloncuk tıklarını ayrı sayar. */
  src?: string;
}

/**
 * explainStream — tek-atış ✨ Explain uçlarının AKAN çağrısı (v0.9.1127,
 * Faz 1.5).
 *
 * ÜÇ GERİ DÜŞÜŞ YOLU var ve üçü de sessiz olmak ZORUNDA — operatör
 * cevabını alır, taşımanın hangi yoldan geldiğini bilmez:
 *
 *  1. Sunucu SSE yerine düz JSON döndü. StreamText sözleşmesi bunu açıkça
 *     mümkün kılıyor: akıyamayan bir uçta (vLLM'in bazı build'leri)
 *     sunucu şeffaf biçimde buffered çağrıya düşer. `?stream=1` bir
 *     TALEP, garanti değil — gövdenin content-type'ına bakılır, isteğe
 *     bakılmaz.
 *  2. SSE ama sıfır delta. Aynı sebep, sunucu tarafında bir kademe
 *     yukarıda; `answer` çerçevesi tam metni taşır ve cevap tek seferde
 *     görünür.
 *  3. `error` çerçevesi. Akış başladıktan sonraki hata statü koduyla
 *     anlatılamaz; burada Error'a çevrilir ve çağıran hiç fark etmez.
 *
 * Cevabın kaynağı HER ZAMAN `answer` çerçevesidir, biriken delta'lar
 * değil: model reasoning bloğu üretip cevabı sonda toparlarsa delta
 * toplamı eksik kalır. Delta'lar yalnız ilerleme gösterimi.
 */
async function explainStream<T>(path: string, init: RequestInit, opts: ExplainStreamOpts): Promise<T> {
  const sep = path.includes('?') ? '&' : '?';
  const r = await fetch(API_BASE + path + sep + 'stream=1', {
    credentials: 'include', ...init, signal: opts.signal,
  });
  if (r.status === 401) {
    onUnauthorized?.();
    throw new UnauthorizedError(await r.text().catch(() => 'unauthorized'));
  }
  if (!r.ok) throw new Error(`HTTP ${r.status}: ${requestErrorBody(path, await r.text())}`);

  const ct = r.headers.get('content-type') ?? '';
  if (!r.body || !ct.includes('text/event-stream')) {
    // (1) Sunucu buffered cevap verdi — gövde ZATEN tam cevap.
    return await (r.json() as Promise<T>);
  }

  let answer: T | null = null;
  let failed: string | null = null;
  await readSSE(r.body, f => {
    if (f.kind === 'delta') {
      const t = f.text;
      if (typeof t === 'string' && t) opts.onDelta?.(t);
      return;
    }
    if (f.kind === 'answer') {
      // `answer` çerçevesi metni `text` alanında taşır (chat/drawer ile
      // aynı şekil); buffered gövdenin alan adı `explanation`. Tek şekle
      // indiriliyor ki çağıranın kip dalı OLMASIN.
      const { kind: _kind, text, ...extra } = f;
      answer = { explanation: typeof text === 'string' ? text : '', ...extra } as T;
      return;
    }
    if (f.kind === 'error') failed = typeof f.error === 'string' ? f.error : 'explain failed';
  });
  if (failed) throw new Error(failed);
  if (answer === null) throw new Error(tl('aiStream.noAnswer', currentLang()));
  return answer;
}

/**
 * explainCall — bir ✨ Explain ucunun TEK giriş noktası. `onDelta` yoksa
 * bugünkü buffered `request()` yolu (bayt bayt aynı), varsa akan yol.
 * Uç başına kip dalı YAZILMAZ: sekiz çağrı da bu tek fonksiyondan geçer.
 */
function explainCall<T>(path: string, init: RequestInit, opts?: ExplainStreamOpts): Promise<T> {
  // v0.10.83 — taze istek önbelleği atlar (sunucu ?refresh=1 okur).
  if (opts?.fresh) path += (path.includes('?') ? '&' : '?') + 'refresh=1';
  if (opts?.src) path += (path.includes('?') ? '&' : '?') + 'src=' + encodeURIComponent(opts.src); // v0.10.432 (D8)
  if (!opts?.onDelta) return request<T>(path, opts?.signal ? { ...init, signal: opts.signal } : init);
  return explainStream<T>(path, init, opts);
}

/** Gömülü insight kartının akan çağrısının kancaları (v0.9.1130, Faz 2.2). */
export interface InsightStreamOpts {
  /**
   * Deterministik yarı — akan kipte İLK çerçeve, prose'tan ÖNCE. Kartın
   * bütün fikri bu: sinyaller ve pivotlar modeli BEKLEMEZ.
   */
  onSignals?: (r: InsightResponse) => void;
  /** Anlatı token'ları. */
  onDelta?: (text: string) => void;
  /** "↺ Yeniden üret" uçuştaki akışı iptal eder. */
  signal?: AbortSignal;
}

// insightFrame — SSE çerçevesi / buffered gövde → InsightResponse.
//
// GÜVEN SINIRI burada: `JSON.parse` bilinmeyen bir şekil döndürüyor ve
// alanlar TEK yerde daraltılmalı. Diziler için fallback ŞART: sunucu
// Normalize() ile null göndermiyor ama eski bir sürüm ya da bir proxy
// gövdesi `null` bırakırsa kartın `.map`'i çökerdi — v0.9.836 (rootcause
// correlations) tam olarak bu sınıftı ve orada da "backend garanti ediyor"
// diye korunmamıştı.
function insightFrame(f: Record<string, unknown>): InsightResponse {
  const arr = <T,>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : []);
  const str = (v: unknown): string => (typeof v === 'string' ? v : '');
  const opt = (v: unknown): string | undefined => (typeof v === 'string' && v ? v : undefined);
  const out: InsightResponse = {
    prose: str(f.prose),
    signals: arr<InsightSignal>(f.signals),
    links: arr<InsightLink>(f.links),
    exchangeId: opt(f.exchangeId),
    aiOff: f.aiOff === true,
    truncated: f.truncated === true,
    model: opt(f.model),
  };
  const charts = arr<InsightChartSpec>(f.charts);
  if (charts.length) out.charts = charts;
  return out;
}

/**
 * insightStream — kart cevabının AKAN çağrısı.
 *
 * Çerçeve sırası sunucunun deliverInsight'ıyla aynı:
 *   `signals` → `delta`* → `answer` → `done`   (AI kapalıysa: signals → done)
 *
 * explainStream'in ÜÇ sessiz geri düşüşü burada da aynen geçerli
 * (düz JSON gövdesi · SSE ama sıfır delta · `error` çerçevesi) ve
 * DÖRDÜNCÜSÜ eklendi: **cevapsız kapanan akış AI KAPALIYKEN normaldir**.
 * O yolda `answer` çerçevesi HİÇ düşmez (sunucu LLM'e hiç gitmez), yani
 * explainStream'in "cevapsız kapandı" hatası burada YANLIŞ olurdu —
 * `aiOff` bayrağı taşıyan bir signals çerçevesi geçerli, tam bir cevaptır.
 * AI AÇIKken cevapsız kapanış hâlâ hata: biriken delta'ları "nihai cevap"
 * gibi göstermek, yarım bir anlatıyı tam sanmak demek olurdu.
 */
async function insightStream(path: string, opts: InsightStreamOpts): Promise<InsightResponse> {
  const sep = path.includes('?') ? '&' : '?';
  const r = await fetch(API_BASE + path + sep + 'stream=1', {
    credentials: 'include', signal: opts.signal,
  });
  if (r.status === 401) {
    onUnauthorized?.();
    throw new UnauthorizedError(await r.text().catch(() => 'unauthorized'));
  }
  if (!r.ok) throw new Error(`HTTP ${r.status}: ${requestErrorBody(path, await r.text())}`);

  const ct = r.headers.get('content-type') ?? '';
  if (!r.body || !ct.includes('text/event-stream')) {
    // (1) Sunucu buffered cevap verdi — gövde ZATEN tam cevap (prose
    // dahil). `onSignals` BİLEREK çağrılmaz: burada "sinyaller önce
    // geldi" diye bir şey yok, hepsi aynı anda geldi ve iki kez
    // bildirmek o yalanı söylemek olurdu.
    return insightFrame((await r.json()) as Record<string, unknown>);
  }

  // Toplayıcı bir NESNE, üç ayrı `let` değil: değerler geri-çağrının
  // içinde atanıyor ve TS o atamaları görmediği için düz değişkenler
  // akıştan sonra `null`a daralıyor (sonra da `never`). Alan erişimi bu
  // daraltmayı taşımaz — şekil, tip sistemine uymak için seçildi.
  const acc: {
    base: InsightResponse | null;
    answer: { text: string; exchangeId?: string } | null;
    failed: string | null;
  } = { base: null, answer: null, failed: null };

  await readSSE(r.body, f => {
    if (f.kind === 'signals') {
      acc.base = insightFrame(f);
      opts.onSignals?.(acc.base);
      return;
    }
    if (f.kind === 'delta') {
      const t = f.text;
      if (typeof t === 'string' && t) opts.onDelta?.(t);
      return;
    }
    if (f.kind === 'answer') {
      acc.answer = {
        text: typeof f.text === 'string' ? f.text : '',
        exchangeId: typeof f.exchangeId === 'string' && f.exchangeId ? f.exchangeId : undefined,
      };
      return;
    }
    if (f.kind === 'error') acc.failed = typeof f.error === 'string' ? f.error : 'insight failed';
  });
  if (acc.failed) throw new Error(acc.failed);

  // Sinyaller GELDİYSE kart onlarla tam: hata yolunda bile çağıran
  // (InsightCard) ekrandaki deterministik yarıyı KORUR, yalnız anlatı
  // yuvasına hatayı yazar.
  if (acc.answer) {
    const merged = acc.base ?? insightFrame({});
    return {
      ...merged,
      prose: acc.answer.text,
      exchangeId: acc.answer.exchangeId ?? merged.exchangeId,
    };
  }
  if (acc.base?.aiOff) return acc.base;
  throw new Error(tl(acc.base ? 'aiStream.noAnswer' : 'aiStream.empty', currentLang()));
}

// v0.8.413 — heavy, deliberate admin actions (telemetry purge) may
// legitimately outlive the 60s default; callers pass timeoutMs to
// keep the connection open while the server works.
// v0.10.1289 — kural yazımının başlıkları (rev → If-Match).
function cosreRuleHeaders(rev?: number): Record<string, string> {
  const h: Record<string, string> = { 'Content-Type': 'application/json' };
  if (typeof rev === 'number') h['If-Match'] = `"${rev}"`;
  return h;
}

/**
 * v0.10.2601 — açık sayfanın yolu `X-Coremetry-Page` başlığında (sunucu
 * presence_page.go; yalnız admin okur). location.pathname / search zaten
 * yüzde kodlu (başlık ASCII kalır); 200 karakterde kesilir. Çağıranın
 * başlığı varsa ezilmez.
 */
export function withPageHeader(h: HeadersInit | undefined, loc: Pick<Location, 'pathname' | 'search'> | undefined = typeof window === 'undefined' ? undefined : window.location): Headers {
  const out = new Headers(h);
  if (loc && !out.has('X-Coremetry-Page')) out.set('X-Coremetry-Page', (loc.pathname + loc.search).slice(0, 200));
  return out;
}

async function request<T>(path: string, init?: RequestInit & { timeoutMs?: number; onServerTiming?: (header: string | null) => void }): Promise<T> {
  const timeoutMs = init?.timeoutMs ?? DEFAULT_REQUEST_TIMEOUT_MS;
  // v0.9.603 (traces D2) — çağıranın signal'i ile timeout BİRLİKTE çalışır.
  //
  // Öncesi: `if (!signal)` — çağıran bir signal verdiği anda 60s timeout
  // KAYBOLUYORDU, yani iptal edilebilirlik kazanmanın bedeli asılı kalma
  // riskiydi. İkisi birbirinin alternatifi değil; biri kullanıcı niyeti,
  // öteki emniyet tavanı.
  //
  // AbortSignal.any() kullanılmadı: tarayıcı desteği yeni (Safari 17.4+)
  // ve bu depo eski istemcileri de destekliyor. Dinleyici deseni her
  // yerde çalışır.
  const ctl = new AbortController();
  let timedOut = false;
  const abortTimer = setTimeout(() => { timedOut = true; ctl.abort(); }, timeoutMs);
  const caller = init?.signal;
  const onCallerAbort = () => ctl.abort();
  if (caller) {
    if (caller.aborted) ctl.abort();
    else caller.addEventListener('abort', onCallerAbort, { once: true });
  }
  const signal = ctl.signal;
  try {
    const r = await fetch(API_BASE + path, { credentials: 'include', ...init, headers: withPageHeader(init?.headers), signal });
    if (r.status === 401) {
      onUnauthorized?.();
      throw new UnauthorizedError(await r.text().catch(() => 'unauthorized'));
    }
    if (!r.ok) throw new Error(`HTTP ${r.status}: ${requestErrorBody(path, await r.text())}`);
    // v0.10.1834 — akışlı yükleme göstergesi: Server-Timing yalnız isteyene.
    init?.onServerTiming?.(r.headers.get('Server-Timing'));
    // 204 / empty bodies → undefined
    const ct = r.headers.get('content-type') ?? '';
    if (!ct.includes('application/json')) return undefined as unknown as T;
    return await (r.json() as Promise<T>);
  } catch (err) {
    if ((err as Error)?.name === 'AbortError') {
      // İPTAL ile ZAMAN AŞIMI ayrı şeyler ve ayrı davranmalı.
      //
      // Öncesi ikisi de "Request timed out" oluyordu: operatör aralığı
      // değiştirdiğinde eski istek iptal edilse bile ekrana zaman aşımı
      // hatası düşerdi. Kullanıcının kendi eylemi hata gibi görünmemeli.
      if (!timedOut) throw new CanceledError();
      throw new Error(uiT('ui.m.requestTimedOutAfterSTry', { a: timeoutMs / 1000 }), { cause: err });
    }
    throw err;
  } finally {
    clearTimeout(abortTimer);
    caller?.removeEventListener('abort', onCallerAbort);
  }
}

/** v0.9.603 — çağıran isteği bilerek iptal etti. Hata DEĞİL: çağıranlar
 *  bunu sessizce yutmalı, yoksa operatörün kendi eylemi ekranda hata
 *  olarak görünür. `isCanceled` ile ayırt edilir. */
export class CanceledError extends Error {
  constructor() { super('request canceled'); this.name = 'CanceledError'; }
}

/** v0.10.1138 — sohbet isteği SSE açılmadan reddedildi (HTTP durum + sunucu
 *  kodu). Profil kapısı: 400 `profile_unknown`, 403 `profile_forbidden`. */
export class ChatRequestError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string) {
    super(message);
    this.name = 'ChatRequestError';
  }
}

/** Bir hatanın "çağıran iptal etti" olup olmadığını söyler. */
export function isCanceled(e: unknown): boolean {
  return e instanceof CanceledError || (e as Error)?.name === 'CanceledError';
}

/** v0.10.835 — request() hata gövdesini `HTTP 409: {json}` metnine GÖMER.
 *
 *  Yarım kalan bir yönetim işleminin (MV hedef uuid onarımı) KOŞAN DDL adımları
 *  o gövdededir ve ekranda görünmeden operatör nerede durduğunu bilemez. Bu
 *  ayrıştırıcı gövdeyi açar: `error` alanı varsa mesaj olarak onu döndürür
 *  (ham `HTTP 409: {"error":…}` gürültüsü yerine) ve `steps` dizisini taşır.
 *  Gövde JSON değilse ham mesaj aynen döner — hiçbir hata YUTULMAZ. */
export function apiErrorDetail(e: unknown): { message: string; steps?: string[] } {
  const raw = e instanceof Error ? e.message : String(e);
  const at = raw.indexOf('{');
  if (!raw.startsWith('HTTP ') || at < 0) return { message: raw };
  try {
    const body: unknown = JSON.parse(raw.slice(at));
    if (typeof body !== 'object' || body === null) return { message: raw };
    const rec = body as Record<string, unknown>;
    const msg = typeof rec.error === 'string' && rec.error ? rec.error : raw;
    const steps = Array.isArray(rec.steps) ? rec.steps.filter((s): s is string => typeof s === 'string') : undefined;
    return { message: msg, steps: steps?.length ? steps : undefined };
  } catch { return { message: raw }; }
}

/** v0.10.1341 — bir kaydetme hatasını formda gösterilecek TEK satıra indirir.
 *
 *  request() hatası `HTTP 400: {"error":"runbookUrl must be …"}` biçimindedir;
 *  operatöre `HTTP 400:` gürültüsü ya da ham JSON değil sunucunun cümlesi
 *  gerekir. Sıra: `^HTTP \d+: ` öneki atılır → gövde JSON ve dolu `error`
 *  taşıyorsa o → yoksa kalan düz metin (ör. http.Error gövdesi) → o da boşsa
 *  `fallback`. Hiçbir hata boş metne YUTULMAZ. */
export function apiErrorText(e: unknown, fallback = 'Request failed'): string {
  const raw = e instanceof Error ? e.message : typeof e === 'string' ? e : '';
  const body = raw.replace(/^HTTP \d+:\s*/, '').trim();
  if (body.startsWith('{')) {
    try {
      const j: unknown = JSON.parse(body);
      const msg = typeof j === 'object' && j !== null ? (j as Record<string, unknown>).error : undefined;
      if (typeof msg === 'string' && msg.trim()) return msg.trim();
    } catch { /* JSON değil — düz metin olarak göster */ }
  }
  return body || fallback;
}

/** OpAMP konfig yazmaları (dilim 2a) — hepsi JSON POST. */
function postOpamp<T>(path: string, body: unknown): Promise<T> {
  return request<T>(`/api/opamp/${path}`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
}

async function get<T>(path: string, signal?: AbortSignal): Promise<T> {
  return request<T>(path, signal ? { signal } : undefined);
}

export interface RangeParams { from: number; to: number }

/** /api/services sayfa parametreleri (servicesPage + servicesMetricRank, v0.10.2444). */
export interface ServicesPageOpts {
  limit?: number; offset?: number; name?: string;
  sort?: string; dir?: 'asc' | 'desc';
  // Catalog-driven team filters. Backend resolves the team
  // → service-name allowlist via the service_metadata
  // table; downstream spans query stays a microsecond
  // partition-pruned operation.
  ownerTeam?: string; sreTeam?: string;
  // Cluster filter (k8s.cluster.name / openshift.cluster.name
  // / cluster). Setting this forces the raw-span scan path
  // on the backend since the service MV doesn't carry the
  // cluster dim.
  cluster?: string;
  // Global env filter (spans.deploy_env — the Topbar picker,
  // v0.8.385). Same raw-fallback semantics as cluster, but the
  // conjunct is a typed LowCardinality column (cheaper).
  env?: string;
  // Namespace filter (v0.9.189) — derived service namespace
  // (service.namespace / k8s.namespace.name via service_metadata).
  // Resolved server-side into the service-name allowlist like the
  // team filters, so it keeps the MV fast path (unlike cluster/env).
  namespace?: string;
  // v0.10.2618 — teknoloji (telemetry.sdk.language); sunucu izin listesine çevirir.
  tech?: string;
  // v0.7.44 — opt-in distinct-service total for the First/Last pager.
  // Default off keeps the hot path count-free.
  withTotal?: '1';
  // v0.9.345 — display filters, now SERVER-side (HAVING on the grouped
  // aggregates). They used to run in the browser over the 50 rows of the
  // current page, so "Errors only" could empty page 1 while erroring
  // services sat on page 7. Both the MV and raw paths apply them, from one
  // shared predicate builder, so switching paths (by picking a cluster or
  // env) cannot change what they mean.
  errorsOnly?: '1';
  minSpans?: number;
  minP99?: number;
  // v0.9.1111 — önceki eş-uzunluk pencereyle kıyas; sort=p99Delta
  // sunucuda compare'i zaten zorlar, param yine de açık gönderilir.
  compare?: 'prior';
}

// Span'in pod / sunucu adları: tekrarlanan `host` parametresi.
const hostParams = (hosts: string[]) => hosts.map(h => `&host=${encodeURIComponent(h)}`).join('');

export const api = {
  // `name` is an optional case-insensitive substring filter applied
  // server-side BEFORE the limit clamp, so a service in the long
  // tail still surfaces when the user types it into the picker.
  // Backwards-compatible flat-array surface — unwraps the paged
  // response shape introduced for /services. Existing callers
  // (autocomplete pickers, slos, alerts, …) keep their array
  // contract.
  services: async (r: RangeParams, limit?: number, name?: string, signal?: AbortSignal): Promise<Service[] | null> => {
    const resp = await get<{ services: Service[]; hasMore: boolean } | null>(
      `/api/services?${qs({ ...r, limit, name })}`, signal);
    return resp ? resp.services : null;
  },
  // Page-aware variant — returns the full {services, hasMore,
  // offset, limit} payload so /services can drive prev/next.
  servicesPage: (r: RangeParams, opts: ServicesPageOpts = {}) =>
    get<{
      services: Service[];
      hasMore: boolean;
      offset: number;
      limit: number;
      total?: number; // present only when withTotal='1' (MV path)
    }>(`/api/services?${qs({ ...r, ...opts })}`),

  // List distinct clusters seen in the window. Drives the
  // cluster-filter dropdown on /services and per-cluster
  // selector on the service detail page.
  clusters: (fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<{ clusters: string[] }>(`/api/clusters?from=${fromNs}&to=${toNs}`, signal),
  // Distinct derived namespaces (service_metadata.Namespace) — options
  // for the /services namespace filter (v0.9.189). Catalog-sourced,
  // no span scan; 5-min cached server-side.
  namespaces: (fromNs: number, toNs: number) =>
    get<{ namespaces: string[] }>(`/api/namespaces?from=${fromNs}&to=${toNs}`),
  // Distinct deployment environments (spans.deploy_env) — options for
  // the global Topbar env picker (v0.8.383). Deliberately param-less:
  // the server defaults to a 24h window and clamps the enumeration
  // scan to the most recent hour anyway (env sets are deploy-stable),
  // so every caller shares ONE bounded cache rung.
  // v0.8.389 — optional substring search (?q=) + total for honest
  // truncation labelling; the list is count-ordered server-side.
  environments: (q?: string) =>
    get<{ environments: string[]; total?: number }>(
      `/api/environments${q ? `?q=${encodeURIComponent(q)}` : ''}`),
  // Per-cluster RED breakdown for one service. Used by the
  // Service detail page when traffic spans 2+ clusters.
  serviceClusters: (svc: string, fromNs: number, toNs: number) =>
    get<{ clusters: import('./types').ServiceClusterStat[]; source?: 'mv' | 'spans' } | null>( // v0.10.883 — source
      `/api/services/${encodeURIComponent(svc)}/clusters?from=${fromNs}&to=${toNs}`),

  /** v0.10.887 — heap-after-GC pod başına bant (paritesi #4 dilim 1). Her zaman 200; pods boş = kart yok. */
  serviceHeapBaseline: (svc: string, fromNs: number, toNs: number) =>
    get<import('./types').HeapBaselineResponse>(
      `/api/services/${encodeURIComponent(svc)}/heap-baseline?from=${fromNs}&to=${toNs}`),
  // Servis throughput'u METRİKTEN (v0.9.665). `metric` boş bırakılırsa
  // ayardaki ad kullanılıyor; operatör doğru adı ararken her denemede
  // ayar kaydetmek zorunda kalmasın diye sorgudan da geçilebiliyor.
  // v0.10.337 — Overview RED'i metrikten (?src=metric). withMetricSource:
  // ?metricsrc= deneme modu diğer metrik uçlarıyla aynı depoya gitsin.
  // v0.10.1429 — opts.family 'grpc': gRPC sunucu histogramı kimliği (aile çözücüsü gRPC derse).
  serviceMetricRED: (svc: string, fromNs: number, toNs: number, mdp?: number, opts?: { rateWindow?: number; env?: string; cluster?: string; family?: 'grpc' | 'http_legacy' | 'spanmetrics'; infra?: boolean }) =>
    get<import('./types').ServiceMetricRED>(withMetricSource(
      `/api/services/${encodeURIComponent(svc)}/metric-red?from=${fromNs}&to=${toNs}`
      + (mdp ? `&maxDataPoints=${mdp}` : '')
      + (opts?.rateWindow ? `&rateWindow=${opts.rateWindow}` : '')
      + (opts?.env ? `&env=${encodeURIComponent(opts.env)}` : '')
      + (opts?.cluster ? `&cluster=${encodeURIComponent(opts.cluster)}` : '') // v0.10.2721
      + (opts?.family ? `&family=${opts.family}` : '') + (opts?.infra ? '&infra=1' : ''))),
  // v0.10.1429 — breakdown 'rpc_method' + family 'grpc': gRPC ailesinin route kırılımı.
  serviceMetricThroughput: (svc: string, fromNs: number, toNs: number, metric?: string, mdp?: number, opts?: { breakdown?: 'route' | 'rpc_method' | 'route_cluster' | 'rpc_method_cluster'; rateWindow?: number; env?: string; cluster?: string; family?: 'grpc' | 'http_legacy'; infra?: boolean; pod?: string }) =>
    get<import('./types').ServiceMetricThroughput>(
      `/api/services/${encodeURIComponent(svc)}/metric-throughput?from=${fromNs}&to=${toNs}`
      + (metric ? `&metric=${encodeURIComponent(metric)}` : '')
      + (opts?.family ? `&family=${opts.family}` : '') + (opts?.infra ? '&infra=1' : '')
      // v0.9.706 — nokta bütçesi (parite px pilotu). panelMaxDataPoints
      // kuantalı üretir → sunucu cache anahtarı sınırlı kardinalitede.
      + (mdp ? `&maxDataPoints=${mdp}` : '')
      // v0.9.718 — route kırılımı + PromQL-eşdeğeri rate penceresi.
      + (opts?.breakdown ? `&breakdown=${opts.breakdown}` : '')
      + (opts?.rateWindow ? `&rateWindow=${opts.rateWindow}` : '')
      // env (v0.9.1041, env(a)) — deployment.environment conjunct so the
      // metric-derived Throughput tile+chart narrow with the span RED.
      + (opts?.env ? `&env=${encodeURIComponent(opts.env)}` : '')
      + (opts?.cluster ? `&cluster=${encodeURIComponent(opts.cluster)}` : '') // v0.10.2721
      // v0.10.2530 — pod kapsamı (yeni görünüm pod Overview'u); yoksa URL aynı.
      + (opts?.pod ? `&pod=${encodeURIComponent(opts.pod)}` : '')),
  // Coremetry meta-observability snapshot — drives /admin/stats.
  systemStats: () =>
    get<import('./types').SystemStats>('/api/admin/system-stats'),
  // System › Overview replika sağlığı — her role açık; admin dışına sayılar
  // (host adı yok). 30 s sunucu cache'i.
  replicaHealth: () =>
    get<import('./replicaHealth').ReplicaHealth>('/api/system/replica-health'),

  // Cardinality / cost report — drives /admin/cardinality. 5-min
  // server cache so a refresh-spamming admin doesn't trigger the
  // attribute-key uniqExact scan repeatedly.
  cardinality: () =>
    get<import('./types').CardinalityReport>('/api/admin/cardinality'),

  // Service-level upstream / downstream neighbours. v0.10.1408 — reads the
  // topology_edges_5m rollup (same read as the Topology tab), so db / queue /
  // external callees count too; no trace sampling. refresh=true bypasses the
  // server cache.
  serviceNeighbors: (svc: string, since: GoDuration = '1h', refresh = false) =>
    get<import('./types').ServiceNeighborsResponse>(
      `/api/services/${encodeURIComponent(svc)}/neighbors?since=${since}${refresh ? '&refresh=1' : ''}`),

  // Curated runtime / process timeseries (cpu / memory / rps /
  // runtime) for the inspected service's pods. Powers the infra
  // correlation panel on /service?name=…. 30s server-side cache.
  serviceInfraMetrics: (svc: string, since: GoDuration = '15m') =>
    get<import('./types').InfraMetricSeries[]>(
      `/api/services/${encodeURIComponent(svc)}/infra?since=${since}`),

  // Per-pod CPU/memory rows for the Overview "Instances" card — one row
  // per host_name emitting metrics for the service. 30s server-side cache.
  serviceInstances: (svc: string, since: GoDuration = '15m', win?: { from: number; to: number }) =>
    get<import('./types').ServiceInstance[] | null>(
      `/api/services/${encodeURIComponent(svc)}/instances?since=${since}${win ? `&from=${win.from}&to=${win.to}` : ''}`), // v0.10.2585

  // Technology fingerprint — language, SDK version, runtime
  // name + version, host, OS. Server-cached 5 min; UI shows a
  // small "Java OpenJDK 21" / "Go 1.22" badge above the infra
  // panel.
  serviceRuntime: (svc: string) =>
    get<import('./types').ServiceRuntime>(
      `/api/services/${encodeURIComponent(svc)}/runtime`),
  // 2026-11-21 — runtime profili (tespit + çözülmüş metrik adları) + akıllı sinyaller.
  // Follow-up 2026-11-21 — ?env= / ?cluster= kapsamı (yokken URL bayt-aynı).
  serviceRuntimeSignals: (svc: string, scope?: { env?: string; cluster?: string }) => {
    const q = qs({ env: scope?.env || undefined, cluster: scope?.cluster || undefined });
    return get<import('./types').RuntimeSignalReport>(withMetricSource(
      `/api/services/${encodeURIComponent(svc)}/runtime-signals${q ? `?${q}` : ''}`));
  },
  // Follow-up 2026-11-21 — giden çağrılar · hedefe göre (VM client histogramı).
  serviceDownstreamRED: (svc: string, from: number, to: number, scope?: { env?: string; cluster?: string }) =>
    get<import('./types').DownstreamREDReport>(withMetricSource(
      `/api/services/${encodeURIComponent(svc)}/downstream-red?${qs({ from, to, env: scope?.env || undefined, cluster: scope?.cluster || undefined })}`)),

  // Batch runtime fingerprints — { [serviceName]: ServiceRuntime }.
  // Single CH query (argMax) on the backend; replaces the
  // N-services × N-requests fan-out that a per-row badge on
  // the /services listing would otherwise trigger.
  allServiceRuntimes: () =>
    get<Record<string, import('./types').ServiceRuntime>>(
      '/api/services-runtimes'),

  // Global service-level topology graph — nodes + directed edges
  // derived from sampled recent traces. Powers the /service-map
  // page; 30s server-side cache.
  // v0.10.2585 — win: özel aralığın mutlak penceresi (ns); sunucu since yerine onu okur.
  serviceMap: (since: GoDuration = '15m', samples = 200, diff?: string, topN = 0, signal?: AbortSignal, win?: { from: number; to: number }) => {
    // diff is an optional "compare-to" duration (e.g. "24h"). When
    // set, the backend returns the current topology with new /
    // removed nodes/edges flagged against that baseline window.
    // topN > 0 caps the graph to the heaviest N services (overview mode);
    // 0 = the full sampled graph (default).
    const qs = `since=${since}&samples=${samples}`
      + (diff ? `&diff=${diff}` : '')
      + (topN > 0 ? `&topN=${topN}` : '')
      + (win ? `&from=${win.from}&to=${win.to}` : '');
    return get<import('./types').ServiceMap>(`/api/service-map?${qs}`, signal);
  },

  // v0.8.10 — OTel-native service graph (topology rebuild). Compact
  // {nodes,edges} from the topology_edges_5m MV; one endpoint serves both the
  // global map (scope=global) and a service neighborhood (focus + scope).
  // hops (v0.8.294, neighborhood only, server-clamped 1..3) walks callers/
  // dependencies server-side so clients stop downloading the global graph.
  // topN (v0.8.295, global only): render budget — the server clamps
  // absent/0/>500 to 500 and reports totalNodes/shownNodes.
  serviceGraph: (params: { focus?: string; scope?: 'neighborhood' | 'global'; hops?: number; topN?: number; from?: number; to?: number; compare?: 'prior' }) =>
    get<import('./types').ServiceGraphResponse>(`/api/servicegraph?${qs(params)}`),
  // v0.9.1114 — serviceTopology + serviceTopologyDrawIOURL istemci
  // metodları söküldü (tüketicisiz; /service-map v0.8.273'ten beri
  // /api/servicegraph okuyor). v0.10.1426 — /api/topology* ailesinin kalan
  // istemci metodları da söküldü (topology, topologyOps, topologyEdgeInstances,
  // topologyDrawIOURL, flowTopologyDrawIOURL, topologyFlows, topologyFlow,
  // get/putTopologyHidden; tüketicisiz). Backend uçları duruyor — MCP/dış
  // tüketiciler bu dosyanın kapsamı dışında.

  // Inbound-callers backtrace — Dynatrace-style consumer view.
  // Returns a row per (caller service × pod/instance × client IP ×
  // user-agent) with RED stats so the operator can pinpoint who
  // is driving load / errors. Range can be passed either as ?since
  // or as absolute from/to (ns).
  serviceBacktrace: (svc: string, opts: {
    since?: string;
    from?: number;
    to?: number;
    limit?: number;
  } = {}) => {
    const qs = new URLSearchParams();
    if (opts.since) qs.set('since', opts.since);
    if (opts.from)  qs.set('from', String(opts.from));
    if (opts.to)    qs.set('to', String(opts.to));
    if (opts.limit) qs.set('limit', String(opts.limit));
    return get<{
      service: string;
      callers?: import('./types').CallerRow[];
      from: number;
      to: number;
    }>(`/api/services/${encodeURIComponent(svc)}/backtrace?${qs.toString()}`);
  },

  // services: comma-separated allow-list — server caps to 200 to keep
  // the payload small even on 10k+ service installs.
  // v0.10.286 — maxSlots: istemci piksel bütçesi (lib/sparkline sparkMaxSlotsForWidth).
  serviceSparklines: (r: RangeParams, services?: string[], maxSlots?: number) =>
    get<Record<string, SparklineBucket[]> | null>(
      `/api/services/sparklines?${qs({ ...r, services: services?.join(','), maxSlots })}`),
  // 2026-12-18 — Services "Son deploy" sütunu: sayfadaki servislerin en son
  // rollout'u, sayfa başına TEK istek (sunucu 500 adda keser, 60 s önbellek).
  servicesLastDeploy: (services: string[]) =>
    get<import('./types').ServicesLastDeploy>(`/api/services-last-deploy?${qs({ services: services.join(',') })}`),
  // v0.10.2434 — Services listesi RED'i örneklenmemiş metrikten (görünen servisler, ≤100).
  servicesRedMetric: (r: RangeParams, services: string[], opts?: { env?: string; cluster?: string }) =>
    get<import('./types').ServicesRedMetric>(
      `/api/services-red-metric?${qs({ ...r, services: services.join(','), env: opts?.env || undefined, cluster: opts?.cluster || undefined })}`),
  // v0.10.2437 — metrik kaynaklı servislerin mini-grafikleri; sources[i] = services[i]'nin ailesi (aile başına 1 aralık sorgusu).
  servicesRedMetricSpark: (r: RangeParams, services: string[], sources: string[], slots: number, opts?: { env?: string; cluster?: string }) =>
    get<import('./types').ServicesRedSpark>(
      `/api/services-red-metric-spark?${qs({ ...r, services: services.join(','), sources: sources.join(','), slots, env: opts?.env || undefined, cluster: opts?.cluster || undefined })}`),
  // v0.10.2444 — RED sütununda sayfa: servicesPage ile aynı parametreler, sıra
  // filo geneli örneklenmemiş metrikten (ranked=false → span sırası + not).
  servicesMetricRank: (r: RangeParams, opts: ServicesPageOpts) =>
    get<import('./types').ServicesMetricRankPage>(`/api/services-metric-rank?${qs({ ...r, ...opts })}`),
  serviceNames: (q?: string, limit = 200, offset = 0) =>
    get<{ names: string[]; total: number; hasMore: boolean }>(
      `/api/service-names?${qs({ q, limit, offset })}`),
  // Operations picker counterpart (v0.5.180). Service filter
  // recommended at scale — a global op list across 10k services
  // is past the point of being useful in a dropdown.
  // window (ns) — /traces Operation kutusu yalnız seçili aralıkta koşmuş
  // operasyonları listeler (operatör 2026-12-18); öteki çağıranlar penceresiz.
  operationNames: (service?: string, q?: string, limit = 200, offset = 0, win?: { from: number; to: number }) =>
    get<{ names: string[]; total: number; hasMore: boolean }>(
      `/api/operation-names?${qs({ service, q, limit, offset, from: win?.from, to: win?.to })}`),
  // Metric names with server-side search (v0.5.181). When q
  // or limit/offset is present, the response shape switches to
  // {names: MetricInfo[], total, hasMore} for the
  // MetricNamePicker. The legacy api.metricNames() (no extra
  // params) still returns the old MetricInfo[] shape.
  // v0.9.1150 — zarf artık `source` da taşıyor (ch|vm); tip
  // lib/types.ts'te (MetricNameSearchResult).
  // v0.9.1151 — withMetricSource: ?metricsrc= deneme modu. Rozet
  // cevaptaki `source`'u okuduğu için param'lı istekte otomatik doğruyu
  // gösterir.
  // v0.10.1309 — `src`: PromQL editörünün ?src=vm|ch seçimi bu isteği de o
  // backend'e sabitler (öneri adları sorgunun koştuğu depodan gelsin); yoksa
  // sayfa URL'inin ?metricsrc= denemesi / kurulum varsayılanı.
  // v0.10.1862 — opts: cluster kapsamı (sunucu VM'de extra_filters[]) +
  // AbortSignal (Metrics Explorer seçicisi tuş başına önceki isteği iptal eder).
  metricNamesSearch: (service: string, q?: string, limit = 200, offset = 0, src?: import('./metricSource').MetricSourceParam,
    opts?: { cluster?: string; signal?: AbortSignal }) =>
    get<MetricNameSearchResult>(withMetricSource(
      `/api/metrics/names?${qs({ service, q, limit, offset, cluster: opts?.cluster })}`, src), opts?.signal),
  // Keşif › Grafikler listesi: histogram parçaları tek satır, tür ve aile süzgeci sunucuda.
  // Trace'lerden istek / hata oranı / p95: toplam + ilk 20 değer, tek istek.
  metricsSpanRed: (p: { service?: string; by: string; rank: string; from: number; to: number; step: number }, signal?: AbortSignal) =>
    get<import('./types').SpanREDResult>(`/api/metrics/span-red?${qs(p)}`, signal),
  metricsBrowse: (p: { q?: string; service?: string; kind?: string; family?: string; limit?: number; offset?: number; cluster?: string }, signal?: AbortSignal) =>
    get<import('./types').MetricsBrowseResult>(withMetricSource(`/api/metrics/browse?${qs(p)}`), signal),
  // v0.10.1837 — Metrics Explorer'ın sayfa başına BİR kez okuduğu yetenek
  // belgesi (backend, dil, keşif bayrakları, tavanlar). Sunucu 30 sn önbellek.
  metricsCapabilities: (src?: import('./metricSource').MetricSourceParam) =>
    get<import('./types').MetricsCapabilities>(withMetricSource('/api/metrics/capabilities', src)),
  // v0.10.1840 — metrik keşif uçları (sunucu tavanlı + önbellekli; CH'de
  // {supported:false}). top-queries admin/editor (sunucu 403).
  metricsDiscoverLabels: ({ src, ...p }: { match?: string; q?: string; limit?: number; since?: string; cluster?: string; src?: import('./metricSource').MetricSourceParam }, signal?: AbortSignal) =>
    get<import('./types').MetricsDiscoverLabels>(withMetricSource(`/api/metrics/discover/labels?${qs(p)}`, src), signal),
  // v0.10.2467 — `src`: isteği o depoya sabitler (Service → Messaging Topic seçicisi VM).
  metricsDiscoverLabelValues: ({ src, ...p }: { label: string; match?: string; q?: string; limit?: number; since?: string; cluster?: string; src?: import('./metricSource').MetricSourceParam }, signal?: AbortSignal) =>
    get<import('./types').MetricsDiscoverLabelValues>(withMetricSource(`/api/metrics/discover/label-values?${qs(p)}`, src), signal),
  metricsDiscoverCardinality: (p: { topN?: number; focusLabel?: string; match?: string; date?: string; cluster?: string }, signal?: AbortSignal) =>
    get<import('./types').MetricsDiscoverCardinality>(withMetricSource(`/api/metrics/discover/cardinality?${qs(p)}`), signal),
  metricsDiscoverSeriesSample: (p: { match: string; limit?: number; since?: string; cluster?: string }, signal?: AbortSignal) =>
    get<import('./types').MetricsDiscoverSeriesSample>(withMetricSource(`/api/metrics/discover/series-sample?${qs(p)}`), signal),
  // v0.10.1864 — Metrics Explorer kişisel sorgu geçmişi (sunucuda son 50;
  // istemci kod kipinde çalışan her sorgunun sonucunu ekler).
  metricsHistory: (signal?: AbortSignal) =>
    get<import('./types').MetricsHistoryResponse>('/api/metrics/history', signal),
  metricsHistoryAdd: (e: Omit<import('./types').MetricsHistoryEntry, 'at'>) =>
    request<{ ok: boolean; stored: boolean }>('/api/metrics/history', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(e),
    }),
  metricsHistoryStar: (e: { q: string; cluster?: string; star: boolean }) =>
    request<{ ok: boolean; stored: boolean }>('/api/metrics/history/star', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(e),
    }),
  metricsHistoryClear: () => request<{ ok: boolean }>('/api/metrics/history', { method: 'DELETE' }),
  metricsDiscoverTopQueries: (p: { topN?: number; maxLifetime?: string }, signal?: AbortSignal) =>
    get<import('./types').MetricsDiscoverTopQueries>(withMetricSource(`/api/metrics/discover/top-queries?${qs(p)}`), signal),
  // Distinct attribute keys observed on recent spans — drives the
  // FilterBuilder autocomplete so custom attrs (function_code etc.)
  // surface as suggestions in addition to the hardcoded list.
  // v0.9.638 — /traces "Toplamı göster" sayısı. AYRI endpoint, çünkü
  // ?count=exact liste isteğine binince countModeAllowsMV'yi kapatıp
  // listeyi ham spans yoluna düşürüyordu (çift ceza). Ayrı istek =
  // liste SQL'i bayt bayt aynı = liste MV'de kalıyor.
  //
  // reason dolu ise SAYI YOK: bazı şekiller MV'de ucuza sayılamıyor ve
  // pahalı bir sayı dürüst bir retten kötüdür.
  // v0.9.657 — dış log köprüsü şablonları (admin). Backend doğrulamayı
  // yapıyor: http(s) + {value} şartı ve hangi ortamın hatalı olduğu 400
  // gövdesinde döner.
  getCorrelationLink: () =>
    get<CorrelationLinkSettings>('/api/settings/correlation-link'),
  // v0.9.1142 — reqidTz OPSİYONEL 2. arg: GÖNDERİLMEZSE backend saklı
  // değere DOKUNMAZ (işaretçi semantiği). Boş string göndermek "varsayılana
  // dön" demek, yani ekran alanını temizlemek ayarı sıfırlar.
  putCorrelationLink: (templates: Record<string, string>, reqidTz?: string) =>
    request<{ templates: Record<string, string>; reqidTz?: string }>('/api/settings/correlation-link', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(reqidTz === undefined ? { templates } : { templates, reqidTz }),
    }),

  tracesCount: (params: TracesParams, signal?: AbortSignal) =>
    get<TraceCountResponse>(`/api/traces/count?${qs(params)}`, signal),
  // v0.10.1082 — Errors + span-düzeyi çipte /traces şeridi: listenin AYNI
  // süzgeç parametreleri (pages/traces/scopeParams.ts) + kova adımı + istatistik.
  // v0.10.2477 — linePoints: ince çizgi bütçesi; sunucu adımı kendisi seçer
  // (chstore.StripLineStep) ve stepSeconds'ta döndürür.
  tracesErrorHistogram: (params: TracesParams & { step: number; stat: string; linePoints?: number }, signal?: AbortSignal) =>
    // v0.10.1801 — genel yol (④ çip-trace kipi Errors'suz); eski yol sunucuda kalır.
    get<TraceErrorHistogramResponse>(`/api/traces/histogram?${qs(params)}`, signal),

  // v0.9.969 (Ö15) — window is now `{ since }` OR `{ fromNs, toNs }`
  // (lib/attrKeyWindow.attrKeyWindowParams). `since` can only say "the last
  // N", so a brushed window was unreachable: the client sent its LENGTH and
  // the server scanned that length ending NOW. Relative presets deliberately
  // stay on `since` — they ARE now-anchored, and one shared cache key per
  // preset beats one per tab.
  attributeKeys: (
    window: import('./attrKeyWindow').AttrKeyWindow = { since: '1h' },
    limit = 500, filters?: string, filterGroup?: string,
  ) => {
    // v0.5.261 — optional filter context. When the operator has
    // active filters in /explore, pass them through so the
    // suggester returns attribute keys with data UNDER those
    // filters (not the global top-N). Empty / undefined keeps
    // the old global-scan behaviour.
    // v0.8.x gap-2 — filterGroup (grouped AND/OR) supersedes `filters`
    // server-side when present; additive, default-off.
    // Exactly ONE window shape goes on the wire: the server treats a
    // half-specified absolute window as absent, and sending both would let a
    // stale `since` decide the answer.
    const qsParts = 'since' in window
      ? [`since=${window.since}`, `limit=${limit}`]
      : [`from=${window.fromNs}`, `to=${window.toNs}`, `limit=${limit}`];
    if (filterGroup) qsParts.push(`filterGroup=${encodeURIComponent(filterGroup)}`);
    else if (filters && filters !== '[]') qsParts.push(`filters=${encodeURIComponent(filters)}`);
    return get<{ scope: 'span' | 'resource'; key: string; count: number }[] | null>(
      `/api/attribute-keys?${qsParts.join('&')}`);
  },
  // Top-N values observed for a single attribute key. Powers the
  // FilterBuilder value autocomplete; cached server-side 60s with
  // a Redis fast-path (so 100 SREs opening the picker run 1 CH
  // query, not 100).
  // Optional `q` for server-side substring search on the
  // value (v0.5.182). Without it the picker is stuck on the
  // top-200 by count; with it, an operator hunting a long-tail
  // value (specific http.url, db.statement fragment) can find
  // it without scrolling.
  attributeValues: (key: string, since: GoDuration = '1h', limit = 200, q?: string, range?: { from: number; to: number }) =>
    get<{ value: string; count: number }[] | null>(
      `/api/attribute-values?${qs({ key, since, limit, q, from: range?.from, to: range?.to })}`),
  // Seçili servisin değerleri. Pencere attributeKeys ile aynı basamaklı biçimde
  // gider: göreli aralıkta aynı servise bakan herkes tek Redis girdisini paylaşır.
  serviceAttributeValues: (service: string, key: string, window: import('./attrKeyWindow').AttrKeyWindow, q?: string, signal?: AbortSignal) =>
    get<{ value: string; count: number }[] | null>(
      `/api/attribute-values?${qs({ service, key, limit: 200, q, ...('since' in window ? window : { from: window.fromNs, to: window.toNs }) })}`, signal),

  // v0.9.603 (traces D2) — signal ile İPTAL EDİLEBİLİR. Sayfanın en pahalı
  // isteği bu; operatör aralığı/filtreyi hızlı değiştirdiğinde eski sorgu
  // ClickHouse'ta koşmaya devam etmemeli.
  // v0.10.2466 — wait=long ("Daha uzun bekle"): sunucu 60 sn'ye kadar
  // bekler (birkaç basamak); varsayılan 60 sn istemci zaman aşımı yetmez.
  traces:    (params: TracesParams, signal?: AbortSignal) =>
    params.wait === 'long'
      ? request<TracesResponse>(`/api/traces?${qs(params)}`, { ...(signal ? { signal } : {}), timeoutMs: 150_000 })
      : get<TracesResponse>(`/api/traces?${qs(params)}`, signal),
  // FAZ 2 (traces attribute columns) — phase-2-only enrichment: fetch the
  // selected attribute columns for an EXPLICIT page of trace ids, bounded
  // by the visible rows' real min/max timestamps (ns). Same GET /api/traces
  // endpoint; the traceIds param makes the server skip phase-1 entirely and
  // switch the response shape to { extras }. Deliberately a separate method
  // (not a TracesParams field) so the response type stays honest.
  tracesExtras: (p: { traceIds: string; extraAttrs: string; from: number; to: number; service?: string }) =>
    get<TracesExtrasResponse>(`/api/traces?${qs(p)}`),
  // v0.10.1511 — /traces header column filter: top values of one list column in
  // the current window + filters, server-side `q` search (trace_column_values.go).
  // signal: the popover closing / the query changing cancels the CH read.
  traceColumnValues: (p: import('./types').TraceColumnValuesParams, signal?: AbortSignal) =>
    get<import('./types').TraceColumnValue[]>(`/api/traces/column-values?${qs(p)}`, signal),
  tracesAggregate: (params: AggregateParams) =>
    get<AggregateRow[] | null>(`/api/traces/aggregate?${qs(params)}`),
  // Span-relationship / structural query (Gap 3). Parent + child predicate
  // sets are JSON-encoded into the query string; the backend runs a bounded
  // self-join over raw spans and returns the resolved trace rows.
  // v0.9.857 (UX denetimi K7) — signal: hızlı trace geçişinde eski istek
  // gerçekten iptal edilsin (yanıtı atmak yetmez; süperseded sorgu CH'de
  // max_execution_time'a kadar koşuyordu).
  // v0.10.2546 — kaynak öznitelikleri tekil gelir; tek noktada açılır (lib/traceWire.ts).
  // v0.10.2548 — `cursor` (yalnız kısmi trace'te; lib/traceCursor) dilimi seçer.
  trace:     (id: string, signal?: AbortSignal, cursor?: string) =>
    get<TraceDetailResponse>(`/api/traces/${id}${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`, signal).then(expandTraceResources),
  // v0.10.2548 — kısmi trace gezinmesi (internal/api/trace_nav.go).
  traceTimeline: (id: string, signal?: AbortSignal) =>
    get<import('./types').TraceTimeline>(`/api/traces/${encodeURIComponent(id)}/timeline`, signal),
  traceSteps: (id: string, signal?: AbortSignal) =>
    get<import('./types').TraceSteps>(`/api/traces/${encodeURIComponent(id)}/steps`, signal),
  // v0.10.2549 — gruplu şelale: yolun çocuk grupları (boş yol = kökler).
  traceGroups: (id: string, path: import('./types').TraceGroupKey[], signal?: AbortSignal) =>
    get<import('./types').TraceGroups>(`/api/traces/${encodeURIComponent(id)}/groups${path.length ? `?path=${encodeURIComponent(JSON.stringify(path))}` : ''}`, signal),
  // v0.10.2553 — gruplu şelalede dala özel örnekler (grubun yolu).
  traceGroupSamples: (id: string, path: import('./types').TraceGroupKey[], signal?: AbortSignal) =>
    get<import('./types').TraceStepSamples>(`/api/traces/${encodeURIComponent(id)}/groups/samples?path=${encodeURIComponent(JSON.stringify(path))}`, signal),
  traceStepSamples: (id: string, service: string, name: string, signal?: AbortSignal) =>
    get<import('./types').TraceStepSamples>(`/api/traces/${encodeURIComponent(id)}/steps/samples?${qs({ service, name })}`, signal),
  // v0.10.672 — kiosk modu: span + log + Oracle tek istekte (trace_bundle.go).
  // logLimit varsayılan 500, tavan 1000 (sunucu clamp'ler); qs() boşları atar.
  traceBundle: (id: string, opts: { logLimit?: number; oracleLimit?: number; hint?: number } = {}, signal?: AbortSignal) => {
    const q = qs(opts);
    return get<TraceBundleResponse>(`/api/traces/${id}/bundle${q ? '?' + q : ''}`, signal).then(expandTraceResources);
  },
  // v0.10.968 — Trace › Metrics toplu ucu (internal/api/trace_pod_metrics.go):
  // bir span-cluster değeri + ≤64 pod'luk dilim için TEK istek (Thanos'ta 2
  // range + 6 instant sorgu; maliyet pod sayısından bağımsız). signal geçer
  // (cancellation.test.ts HEAVY): sekme/pencere değişince istek kesilir.
  tracePodMetrics: (q: import('./types').TracePodMetricsQuery, signal?: AbortSignal) =>
    get<import('./types').TracePodMetricsResponse>(`/api/trace-pods/metrics?cv=${encodeURIComponent(q.clusterValue)}` +
      `&from=${q.from}&to=${q.to}&mdp=${q.mdp}` +
      `&pods=${encodeURIComponent(q.pods.map(p => `${p.ns}/${p.pod}`).join(','))}`, signal),

  // v0.8.332 (pivot Phase 3) — real OTLP exemplars for a metric window
  // (GET /api/exemplars, pivot Phase 2). Either a comma-separated
  // `fingerprints` set (PK scan) or a `metric`(+`service`) fallback.
  // 30s server-side cache — client staleTime must stay ≥ that.
  // v0.9.1211 — exemplar çifti withMetricSource ile BİLİNÇLİ damgasız
  // (VM adaptasyon keşfinin 4. boşluğu, karar: kalıcı muafiyet).
  // Exemplar deposu YALNIZ ClickHouse'tur (metric_points kolonları);
  // VM okuma-backend'i açıkken de OTLP ingest CH'ye akmaya devam eder,
  // yani ◆ süslemesi aynı verinin tek meşru kaynağından gelir. Damga
  // eklemek sunucuda hiçbir şey değiştirmez; src=vm'de ◆'ları söndürmek
  // ise çalışan özelliği bozar. VM-ONLY (CH'siz) kurulum bu üründe yok.
  //
  // Grouped-chart variant (v0.8.432): send the chart's own query shape;
  // the server resolves series → fingerprints and tags each item with
  // the series groupKey. 30s server cache — staleTime must stay ≥ that.
  exemplarsBySeries: (params: {
    metric: string; service?: string; groupBy: string[];
    filters?: string; from: number; to: number; limit?: number;
  }) =>
    get<{ items: import('./types').OtlpExemplar[] }>(
      `/api/exemplars/by-series?${qs({
        metric: params.metric, service: params.service,
        groupBy: params.groupBy.join(','), filters: params.filters,
        from: params.from, to: params.to, limit: params.limit,
      })}`),
  exemplars: (params: {
    fingerprints?: string; metric?: string; service?: string;
    from: number; to: number; limit?: number;
  }) =>
    get<{ items: OtlpExemplar[] }>(`/api/exemplars?${qs(params)}`),
  // v0.8.332 — OTel span links for one trace, BOTH directions in one payload
  // (GET /api/traces/{id}/links, pivot Phase 2; 30s server-side cache).
  traceLinks: (id: string) =>
    get<TraceLinks>(`/api/traces/${encodeURIComponent(id)}/links`),

  // v0.10.566 — dış link kimliği: trace'in loglarının gövdesinde request_id
  // varsa onu, yoksa span attribute'larını (function_id/channel_code) döner.
  // `span` seçili span id'si: kazanan span önceliği (seçili → ilk hatalı →
  // root) sunucuda uygulanır, çünkü aynı trace'te birden fazla kimlik olabilir.
  // v0.10.568 — `keys`: menüde gösterilecek span attribute anahtarları
  // (şablonların `requires` alanından türer). BOŞSA parametre HİÇ
  // gönderilmez — sunucu kendi varsayılan kümesini kullanır ve boş bir
  // `keys=` dizesi "hiçbir anahtar istemiyorum" diye okunmaz.
  traceLinkIdentity: (traceId: string, spanId?: string, keys?: string[], signal?: AbortSignal) => {
    const parts: string[] = [];
    if (spanId) parts.push(`span=${encodeURIComponent(spanId)}`);
    if (keys && keys.length) parts.push(`keys=${encodeURIComponent(keys.join(','))}`);
    return get<import('./types').TraceLinkIdentity>(
      `/api/traces/${encodeURIComponent(traceId)}/link-identity${parts.length ? `?${parts.join('&')}` : ''}`,
      signal,
    );
  },

  // v0.9.1094 — liste POST gövdesiyle: ES keyset cursor'ı (PIT id)
  // KB'larca olabilir; GET URL'si prod ingress sınırını aşıp "Failed to
  // fetch" ile ölüyordu (Load more'un ilk sayfada değil 2. sayfada
  // patlamasının sebebi). Gövde, qs() ile aynı param adlarını taşır.
  logs:      (params: LogsParams, signal?: AbortSignal, onServerTiming?: (header: string | null) => void) =>
    request<LogsResponse>('/api/logs/search', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(params),
      signal,
      onServerTiming, // v0.10.1834
    }),

  metricNames: (service: string)     => get<MetricInfo[] | null>(withMetricSource(`/api/metrics/names${service ? '?service=' + encodeURIComponent(service) : ''}`)),
  // v0.9.464 (dürüstlük A12) — zarf {points, truncated}: nokta tavanı
  // dolduğunda pencerenin SON kısmı döner ve UI bunu söyler.

  // Logs timeseries — Histogram aggregation routed through
  // whichever backend is configured (CH or external ES). Powers
  // the Logs source on /explore. 30s server-side cache.
  // v0.10.602 — trace'in Oracle hata tablosu satırları (Aşama 2, /api/oracle/errors).
  // from/to unix ns ZORUNLU: sunucu now() varsayılanı yapmaz (eski trace boş dönmesin).
  oracleTraceLogs: (traceId: string, from: number, to: number, limit = 200) =>
    get<OracleLogsResponse>(`/api/oracle/errors?${qs({ trace_id: traceId, from, to, limit })}`),
  logsTimeseries: (params: {
    service?: string;
    cluster?: string; // v0.9.216 — toolbar cluster select; the table honoured it, this endpoint didn't
    env?: string; // v0.8.400 — global ?env= deployment-environment filter
    search?: string;
    pattern?: string; // v0.10.1071 — küratörlü log deseni adı (liste ile aynı süzgeç)
    team?: string; // v0.10.1477 — takım süzgeci (sunucu ham yazımlara açar)
    scope?: 'mine'; // v0.10.1855 — kullanıcının servisleri (sunucu çözer; yalnız ES)
    from?: number;
    to?: number;
    fallbackFrom?: number; // karar 11 — traceId + göreli aralık (LogsParams notu)
    fallbackTo?: number;
    severity?: number;
    traceId?: string;
    hasTrace?: boolean; // v0.8.406 — trace-only filter
    bucketSec?: number;
    groupBy?: string;
    lang?: 'lucene'; // v0.10.1819 — zorla Lucene geçişi (liste ile aynı)
  }, signal?: AbortSignal, onServerTiming?: (header: string | null) => void) => // v0.10.1822 — yeni arama / çıkış uçuştaki ES işini iptal eder
    request<{ name: string; points: { t: number; v: number }[] }[]>(
      `/api/logs/timeseries?${qs(params)}`, { signal, onServerTiming }), // v0.10.1834 — Server-Timing

  // Sent-notification log (v0.8.247 backend / v0.8.263 UI) — the
  // /events Notifications tab. from/to are unix-ns strings like the
  // logs endpoints; kind filters one channel type.
  notificationLog: (params: {
    from?: number; to?: number; kind?: string; limit?: number; offset?: number;
  }) =>
    get<NotificationLogEntry[]>(`/api/notifications/log?${qs(params)}`),

  // v0.9.1344 — TEK problemin bildirim geçmişi (problem detayı →
  // "Bildirim" paneli). Aynı notification_log defteri, related_id ile
  // daraltılmış.
  //
  // İki tür satır gelir: gerçek gönderimler ve channelKind='none' /
  // channelName='unmatched' işareti — "hiçbir kanal eşleşmedi VE
  // ekip-yönlendirme de kimseyi bulamadı", gerekçesi `error` alanında.
  //
  // BOŞ DİZİ ≠ KAYIP: yapılandırılmamış bir kurulumda işaret hiç
  // yazılmaz (backend decideRouting), yani boş sonuç "henüz bildirim
  // yok" demektir. Panel ikisini ayrı çiziyor.
  //
  // Talep üzerine çekilir (drawer/sayfa açılışı), asla liste ön-yükleme
  // ile değil; polling YOK.
  problemNotifications: (id: string) =>
    get<NotificationLogEntry[]>(`/api/problems/${encodeURIComponent(id)}/notifications`),

  // Fields-panel accordion (v0.8.255): top-5 values of one field
  // in the current slice, with counts for the % bars. Expand-
  // triggered only — never poll this (60s server-side cache).
  logsFieldStats: (params: {
    field: string;
    service?: string;
    cluster?: string;
    env?: string; // v0.8.400 — global ?env= deployment-environment filter
    search?: string;
    from?: number;
    to?: number;
    fallbackFrom?: number; // karar 11 — traceId + göreli aralık (LogsParams notu)
    fallbackTo?: number;
    severity?: number;
    traceId?: string;
    spanId?: string;
    pattern?: string; // v0.10.1071 — küratörlü log deseni adı (liste ile aynı süzgeç)
    team?: string; // v0.10.1477 — takım süzgeci (sunucu ham yazımlara açar)
    scope?: 'mine'; // v0.10.1855 — kullanıcının servisleri (sunucu çözer; yalnız ES)
    size?: number; // v0.9.1223 — yalnız 5|20 basamakları (sunucu kıskacı)
    errorLift?: 1; // v0.10.509 (C5) — hata seçimi vs taban lift'i (iki fieldstats)
    lang?: 'lucene'; // v0.10.1819 — zorla Lucene geçişi (liste ile aynı)
    est?: number; // v0.10.1852 — pencere toplamı (≥200.000) → ES random_sampler basamağı
  }, signal?: AbortSignal) => // v0.10.1822 — alan kapanınca / süzgeç değişince iptal
    get<LogFieldStats>(`/api/logs/fieldstats?${qs(params)}`, signal),

  health: ()                         => get<HealthInfo>(`/api/health`),
  status: ()                         => get<SystemStatus>(`/api/status`),
  // Build-tag — unauthenticated, so the login page can render it
  // before the operator has a session.
  version: ()                        => get<{ version: string }>(`/api/version`),

  // Log-pattern anomalies (ORA-, OOM, NPE, deadlock, panic, …) —
  // curated SRE-grade signal patterns that are either brand new
  // in the window or up 2x+ over baseline. Backed by a 60s cache
  // on the server side; no need to debounce client requests.
  logPatternAnomalies: () =>
    get<import('./types').LogPatternAnomaly[]>(`/api/anomalies/log-patterns`),
  metricAnomalies:     () =>
    get<import('./types').Problem[]>(`/api/anomalies/metric`),
  // Persistent anomaly history — every log-pattern + trace-op
  // detection the recorder has observed in the requested window
  // (default 24h). Each row carries an "active" or "cleared"
  // status, so the operator can tell at a glance whether an
  // event is ongoing or has subsided. Backed by the
  // anomaly_events ReplacingMergeTree.
  // v0.9.465 (dürüstlük A9) — zarf: sayımlar SQL'den, truncated = 200
  // penceresi doldu. anomalyEvent(id): deep-link kurtarma ucu.
  // v0.10.2721 — service: sunucuda süzer (200 satırlık tavan o servisin satırlarına iner).
  anomalyEvents:       (since: GoDuration = '24h', limit = 200, service = '') =>
    get<{ items: import('./types').AnomalyEvent[]; activeTotal: number; clearedTotal: number; truncated: boolean }>(`/api/anomalies/events?since=${since}&limit=${limit}${service ? `&service=${encodeURIComponent(service)}` : ''}`),
  // v0.9.471 — ?id= sorgu paramı: path-segment hali Go 1.22 ServeMux'ta
  // {id}/rootcause kalıbıyla çakışıp boot'u panic'letiyordu (v465-470).
  anomalyEvent:        (id: string) =>
    get<import('./types').AnomalyEvent | null>(`/api/anomalies/event?id=${encodeURIComponent(id)}`),
  // v0.10.1060 — log deseni anomalisinin desen sayısı (bar grafiği). toNs
  // verilmezse sunucu "şimdi" alır (aktif olay; sorgu anahtarı yoklamada sabit).
  anomalyLogPatternSeries: (p: { pattern: string; fromNs: number; toNs?: number }, signal?: AbortSignal) =>
    get<import('./types').LogPatternSeries>(
      `/api/anomalies/log-pattern-series?pattern=${encodeURIComponent(p.pattern)}&from=${p.fromNs}${p.toNs ? `&to=${p.toNs}` : ''}`,
      signal),

  // Active anomalies autocomplete — backs the Cmd-K silence
  // action's first param. Returns slim shape: id (fingerprint),
  // kind, pattern, service, status, and a display label. Editor-
  // gated server-side. v0.5.459.
  activeAnomalies: (q: string, limit = 20) =>
    get<Array<{
      id: string;
      kind: string;
      pattern: string;
      service: string;
      status: string;
      label: string;
    }>>(`/api/anomalies/active?q=${encodeURIComponent(q)}&limit=${limit}`),

  // Anomaly silences (mute / snooze).
  anomalySilences:     () =>
    get<import('./types').AnomalySilence[]>(`/api/anomalies/silences`),
  // v0.10.181 — «anomali / değil» kararı (editor+); events ucu kararı satıra ekler.
  putAnomalyVerdict: (id: string, body: { verdict: AnomalyVerdictKind; note?: string; kind: string; pattern: string; service: string }) =>
    request<AnomalyVerdict>(`/api/anomalies/${encodeURIComponent(id)}/verdict`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  createAnomalySilence: (body: {
    fingerprint: string; kind: string; pattern: string;
    service: string; reason?: string; durationSec: number;
  }) =>
    request<import('./types').AnomalySilence>(`/api/anomalies/silences`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  deleteAnomalySilence: (id: string) =>
    request<void>(`/api/anomalies/silences/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // v0.10.248 — kullanıcı-kapsamlı UI tercihi (kalıcı sütun modeli). Kişisel
  // FINAL nokta okuma: serveCached yok, cache'siz; signal ile iptal.
  // v0.10.1832 — tablo görünüm tercihi (satır yüksekliği, yoğunluk, sayfa boyu,
  // örnek boyu); kolon modelinden AYRI uç (preferences_display.go).
  getDisplayPref: (key: string, signal?: AbortSignal) =>
    get<{ key: string; display: DisplayPref | null; updatedAt?: number }>(`/api/preferences/${encodeURIComponent(key)}/display`, signal),
  putDisplayPref: (key: string, pref: DisplayPref) =>
    request<{ ok: boolean }>(`/api/preferences/${encodeURIComponent(key)}/display`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(pref),
    }),
  getPreference: <M = unknown>(key: string, signal?: AbortSignal) =>
    request<import('./types').PreferenceResponse<M>>(`/api/preferences/${encodeURIComponent(key)}`, { signal }),
  putPreference: (key: string, model: unknown) =>
    request<{ ok: true; key: string; updatedAt: number }>(`/api/preferences/${encodeURIComponent(key)}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(model),
    }),
  deletePreference: (key: string) =>
    request<{ ok: true; key: string }>(`/api/preferences/${encodeURIComponent(key)}`, { method: 'DELETE' }),
  // v0.10.1334 — rehberli tur durumu (kişisel saved_views satırı; serveCached yok).
  tourState: (signal?: AbortSignal) =>
    request<import('./types').TourStateResponse>('/api/tour/state', { signal }),
  putTourState: (body: { status: 'completed' | 'skipped'; version: number }) =>
    request<{ ok: true; status: string; version: number; at: number }>('/api/tour/state', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  bulkDeleteAnomalySilences: (ids: string[]) =>
    request<{ deleted: number }>(`/api/anomalies/silences/bulk-delete`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids }),
    }),

  // SQL playground — admin only, read-only by enforcement.
  sqlSchema: () =>
    get<import('./types').SchemaTable[]>(`/api/admin/sql/schema`),
  sqlQuery: (query: string) =>
    request<import('./types').SQLResult>(`/api/admin/sql/query`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query }),
    }),
  // Elastic SQL (v0.5.138). Same response shape as sqlQuery so the
  // playground's table renderer is single-codepath. 400 with a
  // useful body when the logs backend isn't ES.
  elasticSqlQuery: (query: string, fetchSize = 1000) =>
    request<import('./types').SQLResult>(`/api/admin/sql/elastic`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query, fetchSize }),
    }),
  // v0.10.742 — Oracle SQL konsolu (admin): tek SELECT/WITH, alt sorguya sarılı
  // FETCH FIRST 10k tavanı; hata 200 + error (redaksiyonlu), DML 400.
  oracleSqlQuery: (sourceId: string, query: string) =>
    request<import('./types').SQLResult>(`/api/admin/sql/oracle`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ sourceId, query }),
    }),

  // Audit log (admin-only read).
  auditLog: (since: GoDuration = '24h', filters: { actor?: string; action?: string; target?: string; targetId?: string; limit?: number } = {}) =>
    get<import('./types').AuditEntry[]>(`/api/admin/audit?${qs({ since, ...filters })}`),
  // Alert-tuning noisy-rules report (v0.5.131). Cached server-
  // side 5 min so a burst of operators viewing it during morning
  // triage doesn't re-run the GROUP BY.
  alertTuningNoisyRules: (since: GoDuration = '24h', limit = 30) =>
    get<{
      rules: Array<import('./types').NoisyRule>;
      from: number; to: number; sinceSec: number;
    }>(`/api/admin/alert-tuning/noisy-rules?${qs({ since, limit })}`),
  // Logs field discovery (v0.5.136). Returns the searchable field
  // paths the configured logs backend knows about. Empty array
  // for ClickHouse (shape is fixed); ES backend returns the
  // mapping leaves. Server caches 60s.
  // v0.10.297 — /api/logs/patterns: /api/logs filtre kümesi + limit (20/50/100).
  logsPatterns: (params: LogsParams & { limit?: number; sample?: number; baseline?: 1; insights?: 1 }, signal?: AbortSignal) => // insights (v0.10.1896): eğilim + ilk görülme (ayar kapalıysa sunucu yok sayar) // sample (v0.10.452): 500 | 2000; baseline (v0.10.508 C6): önceki pencere örneklemesi
    get<LogPatternsResult>(`/api/logs/patterns?${qs(params)}`, signal),
  // v0.10.1897 — iki aralık karşılaştırması (yeni / artan / kaybolan); yalnız
  // kullanıcı ikinci aralığı seçince. Sunucu 30 s önbellek.
  logsPatternsCompare: (params: LogsParams & { bfrom: number; bto: number }, signal?: AbortSignal) =>
    get<import('./types').LogPatternsCompareResult>(`/api/logs/patterns/compare?${qs(params)}`, signal),
  // v0.10.310 — /api/logs/templates: Drain kalıcı şablonları (+ türetilmiş
  // "Ara" sorgusu). Sunucu 30 s cache; yalnız Şablonlar sekmesi açıkken.
  logsTemplates: (params: LogsTemplatesParams, signal?: AbortSignal) =>
    get<LogTemplate[]>(`/api/logs/templates?${qs(params)}`, signal),
  // v0.10.1477 — giriş yapan kullanıcının takımı + takım süzgecinin açık olup
  // olmadığı (takım alanı yapılandırılmış VE ES backend). /logs otomatik
  // varsayılanı için; sunucu 60 s cache, kapalıyken kullanıcı satırı okunmaz.
  logsMyTeam: (signal?: AbortSignal) => get<LogsMyTeam>('/api/logs/my-team', signal),
  // v0.10.1855 — /logs kapsamı (kullanıcının servisleri + sağlık son 5 dk).
  logsScope: (signal?: AbortSignal) => get<LogsScope>('/api/logs/scope', signal),
  // v0.10.1883 — sayfa başına TEK trace önizlemesi (ClickHouse MV; ES yok).
  logsTracePreview: (items: { id: string; tsNs: number }[], signal?: AbortSignal) =>
    request<import('./types').TracePreviewResponse>('/api/logs/trace-preview', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ items }), signal,
    }),
  logsFields: (signal?: AbortSignal) => get<import('./types').LogFieldsResponse>(`/api/logs/fields`, signal),
  // Yalnız liste kesilmişse ve yazınca (useLogFieldSearch); belge aranmaz.
  logsFieldSearch: (q: string, signal?: AbortSignal) =>
    get<import('./types').LogFieldSearchResponse>(`/api/logs/fields/search?${qs({ q })}`, signal),
  // Top values of one keyword field prefix-matched against `q`.
  // Backs the /logs search box autocomplete (v0.5.464). Returns
  // an empty list on CH backend or invalid field — caller tolerates.
  // v0.9.291 — `since` bounds the term-dictionary walk. Without it the
  // ES backend prefix-scanned every index in retention on every
  // keystroke. Server clamps to 7d and snaps the window to the hour, so
  // passing the page's own range here is a hint, not a contract.
  // v0.10.1831 — dar `_source` satırının tam dokümanı (satır açılınca; yalnız ES).
  logsDoc: (ref: string, signal?: AbortSignal) =>
    get<LogRow>(`/api/logs/doc?ref=${encodeURIComponent(ref)}`, signal),
  // v0.10.1831 — /logs örnek boyu üst sınırı (system_settings logs_search).
  getLogsSearchSettings: (signal?: AbortSignal) => get<LogsSearchSettings>('/api/settings/logs-search', signal),
  putLogsSearchSettings: (s: { maxSample: number; businessFields: LogsBusinessField[]; patternInsights: boolean }) => // v0.10.1853 — TAM blob
    request<LogsSearchSettings>('/api/settings/logs-search', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(s),
    }),
  // v0.10.1821 — signal: sorgu çubuğu yeni tuşta önceki öneri isteğini iptal eder.
  logsFieldValues: (field: string, q: string, limit = 20, since?: string, signal?: AbortSignal) =>
    get<{ values: string[] }>(
      `/api/logs/field-values?field=${encodeURIComponent(field)}&q=${encodeURIComponent(q)}&limit=${limit}` +
      (since ? `&since=${encodeURIComponent(since)}` : ''), signal),
  // ES index inventory for /admin/elastic — per-index name, doc
  // count, size, health, ILM phase/policy. CH backend returns
  // empty indices list (page shows "not Elasticsearch" state).
  // v0.5.466.
  adminElasticIndices: () =>
    get<{
      backend: string;
      indices: Array<{
        name: string;
        docCount: number;
        sizeBytes: number;
        health: string;
        ilmPolicy: string;
        ilmPhase: string;
      }>;
    }>(`/api/admin/elastic/indices`),
  // Recent failed ES queries + cumulative counter (v0.8.230). Per-pod
  // in-memory ring; uncached so the panel reflects the error the
  // operator just triggered. CH backend returns an empty list.
  adminElasticErrors: () =>
    get<{ backend: string; queryErrors: number; recentErrors: ESQueryError[] }>(
      `/api/admin/elastic/errors`),
  // v0.10.1878 — Coremetry'nin ES'e gönderdiği istekler (tüm pod'lar toplamı;
  // ClickHouse'taki sayaç serisinden — bu çağrı ES'e gitmez). window: dakika
  // (60 | 180 | 360 | 1440).
  adminElasticRequests: (windowMin: number, signal?: AbortSignal) =>
    get<ESRequestStats>(`/api/admin/elastic/requests?window=${windowMin}`, signal),
  // Trace-context self-discovery (v0.8.348, pivot Phase 1c) — the
  // backend verifies its OWN configured logstore: trace-id field
  // mapping verdict (keyword ✓ / text ⚠ / absent) + % of last-24h
  // logs carrying trace context, overall and top-50 per service.
  // Server-cached 5m per backend; failures come back as a typed
  // {available:false, reason} report, never a 5xx.
  adminLogstoreTraceContext: () =>
    get<import('./types').TraceContextPayload>(`/api/admin/logstore/trace-context`),
  // v0.8.407 — viewer-safe twin for the Trace page's empty-Logs-tab
  // diagnostics (same cached report, no admin gate).
  logstoreTraceContext: () =>
    get<import('./types').TraceContextPayload>(`/api/logstore/trace-context`),
  // Kibana saved-search interop URLs — used as download / upload
  // anchors in /admin/elastic. v0.5.467.
  kibanaExportURL: () => `/api/admin/elastic/saved-search-export`,
  kibanaImportPost: (ndjson: string) =>
    request<{ imported: number; skipped: number; errors?: string[] }>(
      `/api/admin/elastic/saved-search-import`,
      { method: 'POST', headers: { 'Content-Type': 'application/x-ndjson' }, body: ndjson }),
  // Operator events (v0.5.476) — list + create + delete the
  // vertical markers operators drop on every time-series chart.
  listEvents: (params: { from?: number; to?: number; service?: string; kind?: string; limit?: number } = {}) =>
    get<Array<{
      id: string; kind: string; label: string;
      time: number; service: string; link: string;
      owner: string; createdAt: number;
    }> | null>(`/api/operator-events?${qs(params)}`),
  createEvent: (body: { kind?: string; label: string; time?: number; service?: string; link?: string }) =>
    request<{ id: string }>(`/api/operator-events`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  deleteEvent: (id: string) =>
    request<void>(`/api/operator-events/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  // v0.5.402 — surrounding context (±N logs around a pivot ts).
  // Datadog Context tab equivalent. Two parallel server-side
  // searches (before / after — v0.10.414: gerçekten paralel, toplam
  // sayılmaz); 30-min symmetric window, capped at n=200 per side.
  // v0.9.1249 — pod: bağlamı tek podun satırlarına daraltır (boş =
  // tüm podlar). Sunucu hem ES hem CH tarafında yapısal clause uygular.
  logsContext: (params: { ts: number; service?: string; env?: string; pod?: string; n?: number; search?: string }, signal?: AbortSignal) =>
    get<import('./types').LogsContextResponse>(`/api/logs/context?${qs(params)}`, signal), // v0.10.415 — degraded/reason da telde; v0.10.1881 — iptal sinyali


  // copilotExplainSlowQuery KALDIRILDI — v0.9.1137 (AI Faz 2.4).
  //
  // /slow-queries satırının satır-içi ✨ Explain'i insight kartına
  // evrildi (`?insight=slow-query:<hash>`): aynı sistem prompt'u
  // (SystemPromptSlowQuery) sunucuda çalışıyor ama artık kanıtı da
  // SUNUCU topluyor (MV özeti + çağıran kırılımı + exemplar), yani
  // istemcinin satır alanlarını POST etmesine gerek yok. Üstüne akan
  // anlatı, deterministik sinyaller, sunucu-üretimi pivotlar ve 👍/👎.
  // Shim BIRAKILMADI (ev kuralı). /api/copilot/explain-slow-query ucu
  // sunucudan da v0.9.1209'da söküldü (2026-12-19 denetim Ö3: grep 0).

  // Global slow-query catalog (v0.5.165). One row per
  // (service, normalised statement) ordered by total wall-clock
  // time. Optional db_system narrows to one engine.
  // 2026-12-18 (Databases tur 1, D1) — service: çağıran servis süzgeci (MV ORDER BY öneki).
  slowQueries: (params: { from?: number; to?: number; db_system?: string; db_name?: string; service?: string; limit?: number }) =>
    get<import('./types').SlowQueryRow[]>(`/api/databases/slow-queries?${qs(params)}`),
  // v0.10.1162 — bir veritabanının TÜM ifadeleri: slow-queries ile aynı satır
  // şekli, sayfalı (limit/offset) + örnek SQL'de arama (q).
  // v0.10.1525 — sort/dir: sunucu sırası (DataTable serverSort, kolon kimliği).
  dbStatements: (params: { from?: number; to?: number; db_system?: string; db_name?: string; service?: string; q?: string; limit?: number; offset?: number; sort?: string; dir?: 'asc' | 'desc' }) =>
    get<import('./types').DBStatementsPage>(`/api/databases/statements?${qs(params)}`),
  // v0.8.378 — statement detail drill-down (Stage-2 slice D2). One
  // payload with per-section null tolerance, keyed on the v0.8.375
  // stmt_hash decimal string; compare=prior adds prior* fields to the
  // summary + callers (Endpoints v0.5.404 pattern).
  dbStmtDetail: (params: { hash: string; system?: string; db?: string; from: number; to: number; compare?: 'prior' }) =>
    get<import('./types').DBStmtDetail>(`/api/databases/statements/detail?${qs(params)}`),

  // AI observability (v0.5.163). Admin-only read endpoints.
  // v0.10.940 — `source` (üçü de): yok = üretim (evalset satırları HARİÇ),
  // 'evalset' = yalnız Değerlendirme koşularının çağrıları. Sunucu önbellek
  // anahtarı kaynağı taşır; /api/ai/budget parametre ALMAZ (hep üretim).
  aiCalls: (params: { surface?: string; provider?: string; status?: string; from?: number; to?: number; limit?: number; source?: import('./types').AICallSource }) =>
    get<import('./types').AICall[]>(`/api/ai/calls?${qs(params)}`),
  aiCall: (id: string) =>
    get<import('./types').AICall>(`/api/ai/calls/${encodeURIComponent(id)}`),
  // v0.10.1153 — CoSRE etkileşimleri: her tur bir satır (LLM'siz dahil),
  // altında model çağrıları. Önbelleksiz (yeni tur hemen görünür).
  // v0.10.1280 — `feedback`: 👍/👎 süzgeci (down = yalnız 👎); yoksa hepsi.
  // v0.10.1646 — sunucu sayfası (`offset`) + arama (`q`) + kullanıcı/kademe
  // süzgeci; yanıt {rows,total,hasMore}. Sunucu 10 sn önbellekli.
  aiExchanges: (params: {
    from?: number; to?: number; limit?: number; offset?: number;
    feedback?: import('./types').AIExchangeFeedbackFilter; q?: string; user?: string; tier?: string;
  }) =>
    get<import('./types').AIExchangesPage>(`/api/ai/exchanges?${qs(params)}`),
  // v0.10.1646 — kullanıcı seçicisi: pencerede soru soranlar, sunucu araması.
  aiExchangeUsers: (params: { from?: number; to?: number; q?: string; limit?: number }) =>
    get<import('./types').AIExchangeUser[]>(`/api/ai/exchanges/users?${qs(params)}`),
  // v0.10.1646 — süzgeçli CSV (sunucu akıtır, sert tavan 50.000 satır).
  aiExchangesCSV: (params: {
    from?: number; to?: number; feedback?: import('./types').AIExchangeFeedbackFilter; q?: string; user?: string; tier?: string;
  }) => downloadFile(`/api/ai/exchanges/csv?${qs(params)}`, 'coremetry-ai-exchanges.csv'),
  aiStats: (params: { from?: number; to?: number; source?: import('./types').AICallSource }) =>
    get<import('./types').AIStats>(`/api/ai/stats?${qs(params)}`),
  aiSeries: (params: { from?: number; to?: number; source?: import('./types').AICallSource }) =>
    get<import('./types').AICallsTimePoint[]>(`/api/ai/series?${qs(params)}`),
  // CoSRE öğrenme Faz 3 — vaka kartı (taslak/onaylı) ve tek düğmeli onay (editor+).
  incidentCase: (source: 'problem' | 'exception', id: string) =>
    get<import('./types').IncidentCaseLookup>(`/api/cases/lookup?${qs({ source, id })}`),
  // v0.10.1475 — /ai onay bekleyen vakalar (taslak, sayfalı; yazma yukarıdaki onay ucu).
  pendingCases: (params: { source: import('./types').PendingCaseSource; days: number; offset: number; limit: number }, signal?: AbortSignal) =>
    get<import('./types').PendingCasesPage>(`/api/cases/pending?${qs(params)}`, signal),
  confirmIncidentCase: (caseId: string, body: { finalCause: string; category: string; resolution: string }) =>
    request<{ case: import('./types').IncidentCase }>(`/api/cases/${encodeURIComponent(caseId)}/confirm`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  // Problem "Kök neden" etiketi (viewer okur, editor+ yazar).
  rootCauseLabel: (problemId: string, signal?: AbortSignal) =>
    get<import('./types').RootCauseLabelResponse>(`/api/problems/${encodeURIComponent(problemId)}/root-cause-label`, signal),
  putRootCauseLabel: (problemId: string, body: import('./types').RootCauseLabelInput) =>
    request<import('./types').RootCauseLabelResponse>(`/api/problems/${encodeURIComponent(problemId)}/root-cause-label`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  // CoSRE öğrenme Faz 2 — örtük sinyal (kopya, link/kanıt tıkı, probleme not).
  // Ateşle-unut: keepalive (SPA gezinmesinde istek düşmesin), hata yutulur —
  // sinyal kaybı kullanıcı eylemini ASLA bozmaz.
  aiSignal: (exchangeId: string, kind: import('./types').CosreSignalKind, detail?: string): void => {
    fetch(API_BASE + '/api/ai/signal', {
      method: 'POST', credentials: 'include', keepalive: true,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(detail ? { exchangeId, kind, detail } : { exchangeId, kind }),
    }).catch(() => { /* sinyal kaybı sessiz */ });
  },
  // CoSRE öğrenme Faz 2 — haftanın en kötü cevapları + tool'ları (admin).
  cosreQuality: (days: 7 | 30 = 7) =>
    get<import('./types').CosreQualityView>(`/api/ai/quality?days=${days}`),
  // v0.10.1464 — haftalık yanlış-yönlendirme raporu (admin; days sabit basamak).
  aiRoutingReport: (days: 1 | 7 | 30 = 7) =>
    get<import('./types').RoutingReport>(`/api/ai/routing-report?days=${days}`),
  // v0.9.423 — 👎 madenciliği: düşük puanlı cevaplar prompt örnekleriyle.
  // v0.9.549 — guided router'ın yakalayamadığı sorular (serbest tool
  // döngüsüne düşenler). days sabit basamak: cache anahtarına giriyor.
  aiRouterGaps: (days: 1 | 7 | 30 = 7) =>
    get<import('./types').RouterGapsView>(`/api/ai/router-gaps?days=${days}`),
  // v0.9.594 — RCA hakem motorunun kalitesi. Kardeşleri transport
  // sağlığını ölçüyor; bu, cevabın kendisine bakan tek uç.
  // Pencere from/to ile geçer — kardeş aiStats/aiSeries ile AYNI
  // sözleşme. rangeS kullansaydım aynı sayfada iki ayrı pencere
  // kavramı olurdu ve karolar grafikle uyuşmazdı.
  aiRCAQuality: (params: { from?: number; to?: number }) =>
    get<import('./types').RCAVerdictQuality>(`/api/ai/rca-quality?${qs(params)}`),
  aiNegativeFeedback: (rangeS?: number) =>
    get<{ rows: import('./types').NegativeFeedbackCall[]; rangeS: number }>(
      `/api/ai/feedback/negative${rangeS ? `?rangeS=${rangeS}` : ''}`),
  // v0.10.423 — 👎 → evalset (JSON ek dosya; sunucu dosya yazmaz, operatör
  // indirir ve internal/copilot/evalset/ altına elle alır). exportConfig deseni.
  // v0.10.2568 — AI dışa aktarım paketi (ZIP, admin, audit'li): tablolar +
  // evalset'ler + manifest. Tarayıcının kendi indirmesine bırakılır: paket
  // yüzlerce MB olabilir, blob'a almak sekmeyi şişirirdi.
  aiExportBundle: (days: 7 | 30 | 90 = 30): void => {
    const a = document.createElement('a');
    a.href = `${API_BASE}/api/ai/export/bundle?days=${days}`;
    a.download = '';
    document.body.appendChild(a); a.click(); a.remove();
  },
  aiEvalsetExport: async (rangeS?: number): Promise<void> =>
    downloadEvalset(`/api/ai/evalset/export${rangeS ? `?rangeS=${rangeS}` : ''}`),
  // CoSRE öğrenme Faz 4 — en kötü cevaplardan regresyon vakası dosyası.
  cosreQualityEvalset: async (days: 7 | 30 = 7): Promise<void> =>
    downloadEvalset(`/api/ai/quality/evalset?days=${days}`),
  // v0.10.940 — Settings › CoSRE › Değerlendirme: evalset'i SUNUCUDA koşturan
  // panel (internal/api/ai_evalset_runs.go; hepsi admin, POST ayrıca
  // requireCopilot → AI kapalıyken 503). Okumalar signal alır: sekme/çekmece
  // kapanınca RQ iptal eder. Yazmalarda kısa tavan: POST yalnız işi BAŞLATIR
  // (202, koşu arka planda sürer) ve iptal yalnız bağlamı keser — ikisinin de
  // 60 s varsayılanı beklemesi için sebep yok; asılı bir istek düğmeyi
  // dakikalarca "yükleniyor"da tutardı.
  aiEvalsetCatalog: (signal?: AbortSignal) =>
    get<import('./types').EvalsetCatalog>(`/api/ai/evalset/catalog`, signal),
  aiEvalsetRuns: (signal?: AbortSignal) =>
    get<{ runs: import('./types').EvalRunSummary[] }>(`/api/ai/evalset/runs`, signal),
  aiEvalsetRun: (id: string, signal?: AbortSignal) =>
    get<{ run: import('./types').EvalRunSummary; cases: import('./types').EvalCaseResult[] }>(
      `/api/ai/evalset/runs/${encodeURIComponent(id)}`, signal),
  // surfaces [] = tümü (sunucu sözleşmesi). 409 gövdesi {error, run}:
  // çağıran humanize ile `error`u gösterir ve listeyi tazeler.
  // v0.10.1311 — toolset '' = otomatik (üretim profilinin araç seti) |
  // simple | full (açık seçim; yalnız serbest döngü yüzeylerine uygulanır).
  // v0.10.2323 — profiles: en çok iki profil, sırayla (akıcılık koşusu); boş = gövdeye girmez.
  // v0.10.2331 — style: konuşma turlarında üslup anahtarını yalnız bu koşu için zorlar (undefined = canlı ayar).
  // v0.10.2468 — concurrency: gerçek sorular koşusunda 1..3 eşzamanlı vaka (undefined = gövdeye girmez).
  // v0.10.2496 — conversationSet: 'loopfirst' = döngü-önce ölçüm seti, 'abstain' = çekimserlik seti (undefined = gövdeye girmez).
  // v0.10.2513 — opts: team ('' = otomatik), thinking ('' = canlı), classicPath; yalnız dolu alanlar gövdeye.
  aiEvalsetStartRun: (surfaces: string[], toolset: import('./types').AIToolset = '', profiles: string[] = [], style?: boolean, concurrency?: number, conversationSet?: string, opts?: import('./types').EvalRunOptions) =>
    request<{ run: import('./types').EvalRunSummary }>(`/api/ai/evalset/runs`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ surfaces, toolset, ...(profiles.length ? { profiles } : {}), ...(style === undefined ? {} : { style }),
        ...(concurrency === undefined ? {} : { concurrency }), ...(conversationSet ? { conversationSet } : {}),
        ...(opts?.team ? { team: opts.team } : {}), ...(opts?.thinking ? { thinking: opts.thinking } : {}),
        ...(opts?.classicPath ? { classicPath: true } : {}), ...(opts?.evidence ? { evidence: opts.evidence } : {}) }), timeoutMs: 30_000,
    }),
  // v0.10.2468 — koşunun vaka metrikli Markdown raporu + önceki koşuyla kıyas (ek dosya).
  aiEvalsetRunReport: (id: string) =>
    downloadFile(`/api/ai/evalset/runs/${encodeURIComponent(id)}/report`, 'cosre-eval.md'),
  // v0.10.2468 — başarısız tur inceleme kuyruğu (admin) + gerçek soruya terfi (admin, audit).
  // v0.10.2532 — /ai "Döngü sağlığı" (Go: api/ai_loop_health.go LoopHealthReport).
  aiLoopHealth: (days: 1 | 7 | 30 = 7, signal?: AbortSignal) =>
    get<import('./types').LoopHealthReport>(`/api/ai/loop-health?days=${days}`, signal),
  aiFailedTurns: (days: 1 | 7 | 30 = 7, signal?: AbortSignal) =>
    get<import('./types').FailedTurnsView>(`/api/ai/failed-turns?days=${days}`, signal),
  // replay dilim 1 — turları kayıtlı araç sonuçlarıyla yeniden koş (admin, audit; 202 + koşu).
  // replay dilim 2 (v0.10.2581) — noise: gürültülü kol da koşar (seed yok = sunucunun sabit tohumu).
  aiReplayFailedTurns: (exchangeIds: string[], opts: { repeats?: number; noise?: boolean; seed?: number } = {}) =>
    request<import('./types').ReplayStartResponse>(`/api/ai/failed-turns/replay`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ exchangeIds, ...(opts.repeats ? { repeats: opts.repeats } : {}), ...(opts.noise ? { noise: true } : {}),
        ...(opts.seed ? { seed: opts.seed } : {}) }), timeoutMs: 30_000,
    }),
  aiPromoteTurn: (body: import('./types').PromoteTurnRequest) =>
    request<{ candidate: import('./types').EvalsetCandidate; caseId: string }>(`/api/ai/failed-turns/promote`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), timeoutMs: 15_000,
    }),
  // v0.10.2323 — konuşma koşusunun yan yana Markdown raporu (ek dosya).
  aiEvalsetFluencyReport: (id: string) =>
    downloadFile(`/api/ai/evalset/runs/${encodeURIComponent(id)}/fluency-report`, 'fluency.md'),
  // v0.10.2496 — döngü-önce setinin kullanım alanı karnesi (ek dosya).
  aiEvalsetLoopFirstScorecard: (id: string) =>
    downloadFile(`/api/ai/evalset/runs/${encodeURIComponent(id)}/loop-first-scorecard`, 'loop-first-scorecard.md'),
  aiEvalsetCancelRun: (id: string) =>
    request<{ ok: boolean }>(`/api/ai/evalset/runs/${encodeURIComponent(id)}/cancel`, { method: 'POST', timeoutMs: 15_000 }),
  aiEvalsetCompare: (base: string, head: string, signal?: AbortSignal) =>
    get<import('./types').EvalCompare>(`/api/ai/evalset/compare?${qs({ base, head })}`, signal),
  // v0.10.2111 (kalite döngüsü D6) — aday vakalar: liste (admin) + tek eylem
  // "Kabul" (admin, audit evalset.candidate.accept).
  aiEvalsetCandidates: (signal?: AbortSignal) =>
    get<import('./types').EvalsetCandidateList>(`/api/ai/evalset/candidates`, signal),
  // Araç dizisi örnekleri dilim 1 — admin havuz listesi ve gizleme (Go api/cosre_tool_examples.go).
  aiToolExamples: (signal?: AbortSignal) =>
    get<import('./types').ToolExampleList>(`/api/ai/tool-examples`, signal),
  aiToolExampleHide: (id: string, hidden: boolean) =>
    request<{ example: import('./types').ToolExample }>(
      `/api/ai/tool-examples/${encodeURIComponent(id)}/hide`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ hidden }), timeoutMs: 15_000,
      }),
  aiEvalsetAcceptCandidate: (id: string) =>
    request<{ candidate: import('./types').EvalsetCandidate }>(
      `/api/ai/evalset/candidates/${encodeURIComponent(id)}/accept`, { method: 'POST', timeoutMs: 15_000 }),
  aiRates: () =>
    get<Record<string, import('./types').AIRate>>(`/api/ai/rates`),
  // v0.10.411 — AI bütçesi: tavanlar + son 24 saat kullanımı.
  aiBudget: () => get<import('./types').AIBudgetStatus>(`/api/ai/budget`),
  // v0.10.1604 — CoSRE v2 admin bayrağının durumu (Settings › CoSRE tek satır).
  cosreV2Flag: () => get<import('./types').CosreV2Flag>(`/api/admin/cosre-v2`),
  // v0.10.1647 (CoSRE v2 Faz 2b B1, Q10) — bayrağı çevir (admin; audit sunucuda).
  putCosreV2Flag: (body: import('./types').CosreV2Flag) =>
    request<import('./types').CosreV2Flag>(`/api/admin/cosre-v2`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // CoSRE v2 araç seti dilim 2 — v2 sohbetinin varsayılan kullanıcı kapsamı (GET her rol; PUT admin + audit).
  aiUserScope: () => get<import('./types').AIUserScopeSetting>(`/api/ai/user-scope`),
  putAIUserScope: (body: import('./types').AIUserScopeSetting) =>
    request<import('./types').AIUserScopeSetting>(`/api/ai/user-scope`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // CoSRE v2 araç seti dilim 4 — v2 döngü bütçesi (GET her rol; PUT admin + audit).
  aiLoopBudget: () => get<import('./types').AILoopBudgetResponse>(`/api/ai/loop-budget`),
  putAILoopBudget: (body: import('./types').AILoopBudgetPut) =>
    request<import('./types').AILoopBudget>(`/api/ai/loop-budget`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // CoSRE Login Briefing Faz 1 — kullanıcının takım kartı (GET her rol, 30 s cache;
  // refresh editor+ + audit). Kart UI'ı Faz 2 (welcome mockup + shadcn).
  cosreBriefing: (env: string, signal?: AbortSignal) =>
    get<import('./types').CosreBriefingResponse>(`/api/cosre/v2/briefing?env=${encodeURIComponent(env)}`, signal),
  refreshCosreBriefing: (env: string) =>
    request<import('./types').CosreBriefingResponse>(`/api/cosre/v2/briefing/refresh?env=${encodeURIComponent(env)}`, { method: 'POST', timeoutMs: 65_000 }),
  // v0.10.2324 — CoSRE konuşma kalitesi blobu (GET her rol; PUT admin + audit). `state`,
  // v0.10.2327'den beri `verification` (off | shadow) ve v0.10.2331'den beri `style` bağlı.
  cosreConversationSettings: () => get<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`),
  putCosreConversationState: (state: boolean) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ state }),
    }),
  putCosreConversationVerification: (verification: 'off' | 'shadow' | 'enforce') => // v0.10.2339 — E2 zorla
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ verification }),
    }),
  // v0.10.2331 — üslup anahtarı (B: cevap sınıfı ölçüsü; varsayılan kapalı).
  putCosreConversationStyle: (style: boolean) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ style }),
    }),
  // v0.10.2480 — trace açıklaması biçimi (anlatim | bolumlu); v0.10.2511 — zincir (varsayılan).
  putCosreConversationTraceStyle: (traceExplainStyle: 'zincir' | 'anlatim' | 'bolumlu') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ traceExplainStyle }),
    }),
  // v0.10.2491 — sohbet akışı (inline varsayılan | block).
  putCosreConversationFlow: (flow: 'inline' | 'block') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ flow }),
    }),
  // v0.10.2493 — yakınsama audit'i anahtarları (hepsi varsayılan kapalı / v1); tek alanlık PUT.
  putCosreConversationToolDescriptions: (toolDescriptions: 'v1' | 'v2') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ toolDescriptions }),
    }),
  // v0.10.2495 — loop-first audit dilim 1: araç taşıma kipi (v1 varsayılan | v2).
  putCosreConversationToolTransport: (toolTransport: 'v1' | 'v2') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ toolTransport }),
    }),
  // v0.10.2497 — loop-first audit dilim 3: döngü-önce tur kipinin kitlesi (off varsayılan).
  putCosreConversationLoopFirst: (loopFirst: 'off' | 'admin' | 'team' | 'all') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ loopFirst }),
    }),
  // v0.10.2497 — `team` kitlesinin takım kimlikleri (tam liste; boş dizi = kimse).
  putCosreConversationLoopFirstTeams: (loopFirstTeams: string[]) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ loopFirstTeams }),
    }),
  // v0.10.2497 — loop-first audit dilim 4: döngü-önce turun istem varyantı.
  putCosreConversationLoopPrompt: (loopPrompt: 'v1' | 'v2') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ loopPrompt }),
    }),
  // v0.10.2501 — döngü-önce turun skill kipi (off | server | model).
  putCosreConversationSkillMode: (skillMode: 'off' | 'server' | 'model') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ skillMode }),
    }),
  // Araç dizisi örnekleri (off | shadow | on; varsayılan off).
  putCosreConversationToolExamples: (toolExamples: 'off' | 'shadow' | 'on') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ toolExamples }),
    }),
  putCosreConversationSwitch: (field: 'evidenceRules' | 'stuckHint' | 'storedResults' | 'parallelTools' | 'toolResultFence' | 'externalToolApproval' | 'errorSignalHint' | 'fastThinking' | 'followUps', on: boolean) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ [field]: on }),
    }),
  // v0.10.2535 — off | on alanları (argFill, toolRetry, deadlineSummary, linkCheck; v0.10.2540 codeOffer; v0.10.2582 detailRoute); tek alanlık PUT.
  putCosreConversationOnOff: (field: 'argFill' | 'toolRetry' | 'deadlineSummary' | 'linkCheck' | 'codeOffer' | 'detailRoute' | 'loopFirstTraceFollowUp', value: 'off' | 'on') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ [field]: value }),
    }),
  // v0.10.2473 — araç turu ara durum cümlesi (style'dan ayrı; varsayılan açık).
  putCosreConversationStatusLine: (statusLine: boolean) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ statusLine }),
    }),
  // v0.10.2353 — I5: onaylı aksiyon kartı anahtarı (off | on; varsayılan off).
  putCosreConversationInteraction: (interaction: 'off' | 'on') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ interaction }),
    }),
  // v0.10.2353 — onaylı aksiyon kartı: onay (data-action-result parçası döner) ve iptal (yalnız sinyal).
  confirmCosreAction: (body: { token: string; kind: import('./types').CosreActionKind; idemKey: string; conversationId?: string; fields: import('./types').CosreActionFields }) =>
    request<{ type: string; id?: string; data?: unknown }>('/api/cosre/actions/confirm', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  cancelCosreAction: (body: { token: string; kind: import('./types').CosreActionKind }) =>
    request<{ ok: boolean }>('/api/cosre/actions/cancel', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // v0.10.2338 — D: kalıp açılış/kapanış listesine ek ifadeler (tam liste yazılır).
  putCosreConversationBannedPhrases: (bannedPhrases: string[]) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ bannedPhrases }),
    }),
  // v0.10.2494 (C7) — salt-okur sayılan dış MCP araçları (tam liste yazılır).
  putCosreConversationExternalReadOnlyTools: (externalReadOnlyTools: string[]) =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ externalReadOnlyTools }),
    }),
  // v0.10.2355 — S1: kanıt alanı (off | shadow | on; varsayılan off).
  putCosreConversationEvidence: (evidence: 'off' | 'shadow' | 'on') =>
    request<import('./types').CosreConversationSettings>(`/api/ai/cosre-conversation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ evidence }),
    }),
  cosreBriefingSettings: () => get<import('./types').CosreBriefingSettings>(`/api/ai/briefing`),
  putCosreBriefingSettings: (body: import('./types').CosreBriefingSettings) =>
    request<import('./types').CosreBriefingSettings>(`/api/ai/briefing`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // v0.10.562 — Problem detayı insight şeridi (deterministik, 30 s cache).
  // v0.10.1529 (Problem standardı R2) — detay başlığı; ref = InboxItem.id biçimi
  // (problem:/exception:/anomaly:/incident:). null = bulunamadı.
  problemStandard: (ref: string, signal?: AbortSignal) =>
    get<import('./types').ProblemStandard | null>(`/api/problem-standard?ref=${encodeURIComponent(ref)}`, signal),
  problemInsight: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemInsight>(`/api/problems/${encodeURIComponent(id)}/insight`, signal),
  // v0.10.707 — etkilenen varlıklar (çağıranlar ∪ pod'lar ∪ cluster'lar), 60 s cache; aç-üzerine-getir.
  problemAffected: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemAffectedResponse>(`/api/problems/${encodeURIComponent(id)}/affected`, signal),
  // v0.10.2163 — Problem'e birleşen olaylar (servis başına tek Problem), 15 s cache; aç-üzerine-getir.
  problemEvents: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemEventsResponse>(`/api/problems/${encodeURIComponent(id)}/events`, signal),
  // v0.10.2275 — entity grafı gölge bağları ("Neden tek Problem"), 15 s cache; aç-üzerine-getir.
  problemGraph: (id: string, signal?: AbortSignal) =>
    get<import('./problemGraph').ProblemGraphResponse>(`/api/problems/${encodeURIComponent(id)}/graph`, signal),
  // v0.10.2388 — "Hata nerede" kırılımları (endpoint / sürüm / exception / bağımlılık), 30 s cache; aç-üzerine-getir.
  problemBreakdown: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemBreakdownResponse>(`/api/problems/${encodeURIComponent(id)}/breakdown`, signal),
  // v0.10.2478 — Problems kaynak dökümü (hangi kural kaç Problem açıyor), 5 dk cache; refresh=1 önbelleği atlar.
  problemSourceBreakdown: (since: import('./types').ProblemSourceWindow, refresh: boolean, signal?: AbortSignal) =>
    get<import('./types').ProblemSourceBreakdownResponse>(`/api/problems/breakdown?${qs({ since, refresh: refresh ? '1' : undefined })}`, signal),
  // v0.10.2279 (entity grafı S2) — Problems listesi alt satırı (gölge özet).
  problemGraphSummary: (signal?: AbortSignal) =>
    get<import('./problemGraph').ProblemGraphSummaryResponse>(`/api/problems/graph-summary`, signal),
  // v0.10.1106 — terfi Problem'inin kaynak olay özeti (desen sayısı grafiği), 30 s cache.
  problemSourceEvent: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemSourceEventResponse>(`/api/problems/${encodeURIComponent(id)}/source-event`, signal),
  // v0.10.1113 — başlangıçta doğan log şablonları (kök neden kanıtı), 60 s cache.
  problemLogTemplates: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemLogTemplatesResponse>(`/api/problems/${encodeURIComponent(id)}/log-templates`, signal),
  // v0.10.1282 — AI SRE araştırma kaydı (10 s cache) + elle kuyruğa alma (editor+).
  problemInvestigation: (id: string, signal?: AbortSignal) =>
    get<import('./types').ProblemInvestigationResponse>(`/api/problems/${encodeURIComponent(id)}/investigation`, signal),
  // v0.10.1288 — gövde {kind:'verify', hypothesis} = "Doğrula" (hipotezin derin okumaları).
  enqueueProblemInvestigation: (id: string, body?: { kind: 'verify'; hypothesis: import('./types').SREHypothesisKind }) =>
    request<import('./types').SREEnqueueResult>(`/api/problems/${encodeURIComponent(id)}/investigation`,
      body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : { method: 'POST' }),
  // v0.10.1288 — "Ele / Onayla" (editor+, audit sre.hypothesis.mark); skor DEĞİŞMEZ.
  markProblemHypothesis: (id: string, kind: import('./types').SREHypothesisKind, body: { state: 'dismissed' | 'confirmed'; note?: string }) =>
    request<import('./types').SREHypothesis>(`/api/problems/${encodeURIComponent(id)}/investigation/hypotheses/${encodeURIComponent(kind)}`,
      { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  // Ekip kararını kaldır (editor+, audit sre.hypothesis.unmark).
  clearProblemHypothesis: (id: string, kind: import('./types').SREHypothesisKind) =>
    request<import('./types').SREHypothesis>(`/api/problems/${encodeURIComponent(id)}/investigation/hypotheses/${encodeURIComponent(kind)}`,
      { method: 'DELETE' }),
  // v0.10.1293 — AI SRE öneri işareti "Uygulandı" (ack) / "Ele" (dismissed) — editor+,
  // audit sre.recommendation.ack; yalnız etiket, sunucu hiçbir şeyi uygulamaz.
  ackProblemRecommendation: (id: string, rid: string, body: { state: 'ack' | 'dismissed' }) =>
    request<import('./types').SRERecommendation>(`/api/problems/${encodeURIComponent(id)}/investigation/recommendations/${encodeURIComponent(rid)}`,
      { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  // v0.10.1282 — AI SRE kuyruk / rol durumu (5 s cache).
  sreStatus: (signal?: AbortSignal) => get<import('./types').SREStatus>(`/api/sre/status`, signal),
  // v0.10.1301 — AI SRE Faz 5 değerlendirmesi: koşular (15 s cache), koşu
  // detayı, admin başlatma (audit sre.eval.run), 👎 inceleme adayları (admin).
  sreEvalRuns: (signal?: AbortSignal) => get<import('./types').SREEvalRunsResponse>(`/api/sre/eval/runs`, signal),
  sreEvalRun: (id: string, signal?: AbortSignal) =>
    get<import('./types').SREEvalRun>(`/api/sre/eval/runs/${encodeURIComponent(id)}`, signal),
  // v0.10.1450 — {rerunOf} = taban koşusunun dondurulmuş kümesi (pencere yok);
  // karşılaştırma viewer görür (15 s cache; 409 = vaka kümesi farklı).
  // v0.10.1494 — contextPack:true = tekrarlar Context Pack okuyucularıyla (deterministik).
  startSREEval: (body: ({ from: number; to: number; limit: number } | { rerunOf: string }) & { contextPack?: boolean }) =>
    request<import('./types').SREEvalRun>(`/api/sre/eval/runs`,
      { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  // CoSRE doğruluk ölçümü A2 — replay notlama raporları (okuma viewer; başlatma + zamanlama admin).
  sreReplayReports: (signal?: AbortSignal) => get<import('./types').SREReplayListResponse>(`/api/sre/replay/reports`, signal),
  sreReplayReport: (id: string, signal?: AbortSignal) =>
    get<import('./types').SREReplayDetail>(`/api/sre/replay/reports/${encodeURIComponent(id)}`, signal),
  startSREReplay: (body: { days: number; repeats: number; limit: number; variant: import('./types').SREReplayVariant }) =>
    request<import('./types').SREReplayDetail>(`/api/sre/replay/reports`,
      { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  putSREReplaySchedule: (body: { weekly: boolean; days: number; repeats: number }) =>
    request<import('./types').SREReplaySchedule>(`/api/sre/replay/schedule`,
      { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  sreReplayCompare: (base: string, cand: string, signal?: AbortSignal) =>
    get<import('./types').SREReplayCompare>(`/api/sre/replay/compare?base=${encodeURIComponent(base)}&cand=${encodeURIComponent(cand)}`, signal),
  sreEvalCompare: (base: string, cand: string, signal?: AbortSignal) =>
    get<import('./types').SREEvalCompare>(`/api/sre/eval/compare?base=${encodeURIComponent(base)}&cand=${encodeURIComponent(cand)}`, signal),
  sreEvalReview: (days: number, signal?: AbortSignal) =>
    get<import('./types').SREEvalReviewResponse>(`/api/sre/eval/review?days=${days}`, signal),
  // v0.10.1286 — AI SRE ayarı (admin; PUT audit settings.sre_agent.update).
  sreSettings: (signal?: AbortSignal) => get<import('./types').SRESettings>(`/api/settings/sre`, signal),
  putSRESettings: (c: import('./types').SRESettings) =>
    request<import('./types').SRESettings>(`/api/settings/sre`, { method: 'PUT', body: JSON.stringify(c) }),
  // v0.10.1494 — CoSRE Context Pack ayarı (admin; PUT audit settings.sre_agent_contextpack.update).
  sreContextPackSettings: (signal?: AbortSignal) =>
    get<import('./types').SREContextPackSettings>(`/api/settings/sre/contextpack`, signal),
  putSREContextPackSettings: (c: import('./types').SREContextPackSettings) =>
    request<import('./types').SREContextPackSettings>(`/api/settings/sre/contextpack`, { method: 'PUT', body: JSON.stringify(c) }),
  // v0.10.561 — sohbet arşivi saklama süresi (admin).
  aiChatRetention: () => get<import('./types').AIChatRetention>(`/api/ai/chat-retention`),
  putAIChatRetention: (c: import('./types').AIChatRetention) =>
    request<import('./types').AIChatRetention>(`/api/ai/chat-retention`, { method: 'PUT', body: JSON.stringify(c) }),
  // v0.10.2430 — upstream-sampling weight rules (admin + audit settings.ingest_sampling.update).
  ingestSampling: () => get<import('./types').IngestSamplingStatus>(`/api/admin/ingest-sampling`),
  putIngestSampling: (c: import('./types').IngestSampling) =>
    request<import('./types').IngestSampling>(`/api/admin/ingest-sampling`, { method: 'PUT', body: JSON.stringify(c) }),
  // v0.10.2435 — sampling-weight Phase 2: from when RED numbers are corrected.
  samplingCorrection: () => get<import('./samplingCorrection').SamplingCorrection>(`/api/sampling/correction`),
  ingestSamplingStored: (windowS = 300) =>
    get<import('./types').IngestSamplingStored>(`/api/admin/ingest-sampling/stored?window_s=${windowS}`),
  // v0.10.2441 — span error-rate rules: stored vs sampling-weighted firing (shadow) + retune values.
  ingestSamplingRuleShadow: () => get<import('./types').IngestSamplingRuleShadow>(`/api/admin/ingest-sampling/rule-shadow`),
  // CoSRE kişi başı tur sınırı (admin + audit settings.ai_turn_limits.update).
  aiTurnLimits: () => get<import('./types').AITurnLimits>(`/api/ai/turn-limits`),
  putAITurnLimits: (c: Partial<import('./types').AITurnLimits>) =>
    request<import('./types').AITurnLimits>(`/api/ai/turn-limits`, { method: 'PUT', body: JSON.stringify(c) }),
  // v0.10.1458 — konu dışı sorulara genel cevap anahtarı: GET her rol, PUT admin + audit.
  // v0.10.2498 — yeni görünüm pod şeridi: pod'un servisleri + 5 dk serisi (entity_seen_5m).
  entityTrioPod: (p: { cluster: string; namespace: string; pod: string; service?: string; from: number; to: number }, signal?: AbortSignal) =>
    get<import('./types').EntityTrioPodResponse>(`/api/entity-trio/pod?${qs({ cluster: p.cluster, namespace: p.namespace, pod: p.pod, service: p.service, from: Math.round(p.from), to: Math.round(p.to) })}`, signal),
  // v0.10.2498 — servis / endpoint / pod yeni görünüm anahtarı (Ayarlar › Branding).
  entityViewSettings: (signal?: AbortSignal) =>
    get<import('./types').EntityViewSettings>(`/api/settings/entity-view`, signal),
  putEntityViewSettings: (newView: boolean) =>
    request<import('./types').EntityViewSettings>(`/api/settings/entity-view`, { method: 'PUT', body: JSON.stringify({ newView }) }),
  // Sade tema bayrağı (Ayarlar › Branding): GET her rol, PUT admin + audit.
  aiGeneralQuestions: (signal?: AbortSignal) =>
    get<import('./types').AIGeneralQuestions>(`/api/ai/general-questions`, signal),
  putAIGeneralQuestions: (allow: boolean) =>
    request<import('./types').AIGeneralQuestions>(`/api/ai/general-questions`, { method: 'PUT', body: JSON.stringify({ allow }) }),
  // v0.10.1553 — CoSRE kaynak keşfi anahtarı (aynı blob; gelmeyen alan korunur).
  putAISourceDiscovery: (sourceDiscovery: boolean) =>
    request<import('./types').AIGeneralQuestions>(`/api/ai/general-questions`, { method: 'PUT', body: JSON.stringify({ sourceDiscovery }) }),
  // v0.10.1434 — AI araç setleri (toolset): durum + sağlık her rol; aç/kapa admin.
  aiToolsets: (signal?: AbortSignal) => get<import('./types').AISourceToolsetsPayload>(`/api/ai/toolsets`, signal),
  putAIToolsets: (disabled: string[]) =>
    request<import('./types').AISourceToolsetsPayload>(`/api/ai/toolsets`, { method: 'PUT', body: JSON.stringify({ disabled }) }),
  // v0.10.1434 END
  putAIBudget: (b: import('./types').AIBudget) =>
    request<import('./types').AIBudget>(`/api/ai/budget`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(b),
    }),

  // AI konuşma arşivi (v0.9.1139, Faz 4.1) — gövde
  // saved_views(page='ai-chat') blob'unda; rol kapısı yok (kişisel
  // durum) ve requireCopilot ARKASINDA DEĞİL: AI kapalıyken de geçmiş
  // okunur/silinir (internal/api/ai_conversations.go).
  aiConversations: () =>
    get<import('./types').AiConversationSummary[]>(`/api/ai/conversations`),
  aiConversation: (id: string) =>
    get<import('./types').AiConversation>(
      `/api/ai/conversations/${encodeURIComponent(id)}`),
  // Kimlik SUNUCU tarafından basılır: ilk kaydetmede `id` gönderilmez,
  // yanıttaki id sonraki yazımlarda taşınır. Başlığı sunucu ilk kullanıcı
  // mesajından türetir (ve sonraki kaydetmelerde DEĞİŞTİRMEZ).
  // v0.10.1413 — çekmecenin açık title / subject / context alanları (özne
  // kipi, v0.10.1407'de silindi) gövdeden düştü; sunucu hâlâ kabul eder,
  // gönderilmeyen alan satırdaki mevcut değeri korur.
  saveAiConversation: (body: {
    id?: string;
    messages: import('./types').ChatMessage[];
  }) =>
    request<import('./types').AiConversation>(`/api/ai/conversations`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  // v0.10.1167 — salt-okunur paylaşım bağlantısı (ai_conversation_share.go).
  shareAiConversation: (id: string) =>
    request<import('./types').AiConversationShare>(`/api/ai/conversations/${encodeURIComponent(id)}/share`, { method: 'POST' }),
  sharedAiConversation: (id: string, token: string) =>
    get<import('./types').AiSharedConversation>(`/api/ai/shared/${encodeURIComponent(id)}?t=${encodeURIComponent(token)}`),
  // v0.10.1289 — CoSRE operatör kuralları (GET her rol; yazım editör+, audit).
  // rev verilirse If-Match olarak gider: bayat liste 409 döner (HTTP 409: …).
  cosreRules: (signal?: AbortSignal) =>
    get<import('./types').CosreRulesPayload>('/api/ai/rules', signal),
  createCosreRule: (body: import('./types').CosreRuleInput, rev?: number) =>
    request<import('./types').CosreRuleMutation>('/api/ai/rules', {
      method: 'POST', headers: cosreRuleHeaders(rev), body: JSON.stringify(body),
    }),
  updateCosreRule: (id: string, body: import('./types').CosreRuleInput, rev?: number) =>
    request<import('./types').CosreRuleMutation>(`/api/ai/rules/${encodeURIComponent(id)}`, {
      method: 'PUT', headers: cosreRuleHeaders(rev), body: JSON.stringify(body),
    }),
  deleteCosreRule: (id: string, rev?: number) =>
    request<import('./types').CosreRuleMutation>(`/api/ai/rules/${encodeURIComponent(id)}`, {
      method: 'DELETE', headers: cosreRuleHeaders(rev),
    }),
  // CoSRE Faz E — ekip notları (cosre_memory.go; GET her rol, yazım editör+, audit).
  cosreMemory: (service?: string, signal?: AbortSignal) =>
    get<import('./types').CosreMemoryPayload>(`/api/ai/memory${service ? `?service=${encodeURIComponent(service)}` : ''}`, signal),
  createCosreMemory: (body: import('./types').CosreMemoryCreate) =>
    request<{ item: import('./types').CosreMemoryItem }>('/api/ai/memory', { method: 'POST', body: JSON.stringify(body) }),
  updateCosreMemory: (id: string, body: import('./types').CosreMemoryUpdate) =>
    request<{ item: import('./types').CosreMemoryItem }>(`/api/ai/memory/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) }),
  deleteCosreMemory: (id: string) =>
    request<{ ok: boolean }>(`/api/ai/memory/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  // v0.10.1169 — CoSRE bulgusu probleme not (editör+; jeton sunucudan, metni imzalar).
  saveProblemNote: (problemId: string, body: { token: string; text: string; tool: string }) =>
    request<import('./types').ProblemNote>(`/api/problems/${encodeURIComponent(problemId)}/notes`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  problemNotes: (problemId: string) =>
    get<import('./types').ProblemNote[]>(`/api/problems/${encodeURIComponent(problemId)}/notes`),
  // v0.10.1168 — çağıranın bu probleme bağlı konuşmaları.
  problemConversations: (problemId: string) =>
    get<import('./types').AiConversationSummary[]>(`/api/problems/${encodeURIComponent(problemId)}/conversations`),
  deleteAiConversation: (id: string) =>
    request<void>(`/api/ai/conversations/${encodeURIComponent(id)}`,
      { method: 'DELETE' }),

  // Saved views (per-user named filter combos).
  savedViews: (page: string) =>
    get<import('./types').SavedView[]>(`/api/views?page=${encodeURIComponent(page)}`),
  createSavedView: (body: {
    name: string; page: string; queryString: string;
    pinned?: boolean; shared?: boolean;
  }) =>
    request<import('./types').SavedView>(`/api/views`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  deleteSavedView: (id: string) =>
    request<void>(`/api/views/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Runtime settings: data retention
  getRetention: () => get<RetentionSpec>(`/api/settings/retention`),
  putRetention: (sp: RetentionSpec) =>
    request<RetentionSpec>(`/api/settings/retention`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(sp),
    }),

  // Sunucu logları tablosu: anahtar + durum (PUT admin + audit settings.server_logs.update).
  serverLogsSettings: () => get<import('./types').ServerLogsStatus>(`/api/settings/server-logs`),
  putServerLogsSettings: (enabled: boolean) =>
    request<import('./types').ServerLogsStatus>(`/api/settings/server-logs`, { method: 'PUT', body: JSON.stringify({ enabled }) }),

  // Kubernetes olayları tablosu: anahtar + durum (PUT admin + audit settings.k8s_events.update).
  k8sEventsSettings: () => get<import('./types').K8sEventsStatus>(`/api/settings/k8s-events`),
  putK8sEventsSettings: (enabled: boolean) =>
    request<import('./types').K8sEventsStatus>(`/api/settings/k8s-events`, { method: 'PUT', body: JSON.stringify({ enabled }) }),

  // Runtime settings: anomaly auto-promotion thresholds.
  // Server-side defaults match the legacy v0.5.59 constants
  // so an install that never PUTs the endpoint keeps the
  // pre-tunable behaviour.
  getAnomalyPromotion: () =>
    get<AnomalyPromotionConfig>(`/api/settings/anomaly-promotion`),
  // v0.9.248 — age-based escalation (escalateStaleProblems). Separate
  // key from anomaly promotion because it applies to EVERY Problem,
  // not just promoted anomalies.
  // v0.10.325 — yavaş SQL dedektörü ayarları (admin).
  // v0.10.331 — /alerts SQL arama seçici (son 24 saat, örnek SQL alt-dize).
  // v0.10.515 — service: kuralın servisi seçiliyse arama o servisle sınırlı.
  searchStatements: (q: string, limit = 20, signal?: AbortSignal, service = '') =>
    get<{ rows: StatementSearchRow[] }>(`/api/db/statements/search?${qs({ q, limit, service: service || undefined })}`, signal),
  getDBSlowQuery: () => get<DBSlowQueryConfig>(`/api/settings/db-slow-query`),
  putDBSlowQuery: (c: DBSlowQueryConfig) =>
    request<DBSlowQueryConfig>(`/api/settings/db-slow-query`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c),
    }),
  getProblemEscalation: () =>
    get<{ enabled: boolean; infoToWarningSec: number; warningToCriticalSec: number }>(
      `/api/settings/problem-escalation`),
  putProblemEscalation: (c: {
    enabled: boolean; infoToWarningSec: number; warningToCriticalSec: number;
  }) =>
    request<typeof c>(`/api/settings/problem-escalation`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.9.775 — exception triyaj pencereleri. problem-escalation'dan
  // ayrı anahtar: o HER Problem'e uygulanır, bu yalnız exception
  // gruplarının P1/P2/P3 basamağına.
  getExceptionTriage: () =>
    get<ExceptionTriageConfig>(`/api/settings/exception-triage`),
  exceptionP1Preview: (signal?: AbortSignal) =>
    get<ExceptionP1Preview>(`/api/settings/exception-triage/p1-preview`, signal),
  putExceptionTriage: (c: ExceptionTriageConfig) =>
    request<ExceptionTriageConfig>(`/api/settings/exception-triage`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.9.838 — ALERT problemi öncelik merdiveninin vidaları. Üçüncü ayrı
  // anahtar: problem-escalation yaşa göre TIRMANMA, exception-triage
  // exception GRUPLARI, bu ise alert kurallarının P1/P2/P3 basamağı.
  // Aynı vida bildirim min-öncelik süzgecini de besliyor.
  getProblemPriority: () =>
    get<ProblemPriorityConfig>(`/api/settings/problem-priority`),
  putProblemPriority: (c: ProblemPriorityConfig) =>
    request<ProblemPriorityConfig>(`/api/settings/problem-priority`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.9.797 — metrik route dışlamaları. Admin; PUT desenleri sunucuda
  // regexp.Compile ile doğrular (bozuk desen 400) ve dropAtIngest'li
  // kuralların Pipeline ikizlerini senkronlar.
  getMetricExclusions: () =>
    get<MetricExclusions>(`/api/settings/metric-exclusions`),
  putMetricExclusions: (c: MetricExclusions) =>
    request<MetricExclusions>(`/api/settings/metric-exclusions`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.9.800 — anomali dedektörünün izlediği metrik seti. Ayrı anahtar:
  // anomaly-promotion sinyalin Problem'e TERFİSİNİ ayarlar, bu ise
  // sinyalin hiç ÖLÇÜLÜP ölçülmeyeceğini. Sunucu "hepsi kapalı"yı 400
  // ile reddeder (motoru tümden kapatmanın yolu bu vida değil).
  getAnomalyTracked: () =>
    get<AnomalyTrackedConfig>(`/api/settings/anomaly-tracked`),
  putAnomalyTracked: (c: AnomalyTrackedConfig) =>
    request<AnomalyTrackedConfig>(`/api/settings/anomaly-tracked`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.9.826 — dedektörün EŞİKLERİ. anomaly-tracked'in kardeşi.
  //
  // Sunucu REDDETMEZ, KELEPÇELER: anlamsız bir alan (negatif, NaN,
  // aralık dışı) varsayılanına döner ve yanıt kaydedilenin TAMAMINI
  // taşır — çağıran dönen değeri state'e yazarak operatöre gerçekte
  // neyin kaydedildiğini gösterir.
  getAnomalySensitivity: () =>
    get<AnomalySensitivityConfig>(`/api/settings/anomaly-sensitivity`),
  // v0.10.1478 — RED kaynağının son tik ölçümü (admin).
  getAnomalyREDSourceStatus: () =>
    get<AnomalyREDSourceStats>(`/api/settings/anomaly-red-source/status`),
  putAnomalySensitivity: (c: AnomalySensitivityConfig) =>
    request<AnomalySensitivityConfig>(`/api/settings/anomaly-sensitivity`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  // v0.10.1746 — yerleşik dedektör anahtarları (internal/api/native_detectors.go).
  getNativeDetectors: () => get<NativeDetectorsView>(`/api/admin/native-detectors`),
  putNativeDetectors: (c: { detectors: Record<string, boolean> }) =>
    request<NativeDetectorsView>(`/api/admin/native-detectors`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c),
    }),
  // A3 (v0.10.1766): yerleşik dedektörlerin hepsi kapalı.
  offAllNativeDetectors: () => request<NativeDetectorsView>(`/api/admin/native-detectors/off-all`, { method: 'POST' }),
  // ML dilim 0 — ayrı tablo, ayrı uçlar (internal/api/ml.go).
  mlEvents: (p: { since?: GoDuration; signal?: string; detector?: string; service?: string; stage?: string } = {}) =>
    get<{ items: import('./types').MLEvent[]; truncated: boolean }>(
      `/api/ml/events?since=${p.since ?? '24h'}&signal=${encodeURIComponent(p.signal ?? '')}&detector=${encodeURIComponent(p.detector ?? '')}&service=${encodeURIComponent(p.service ?? '')}&stage=${encodeURIComponent(p.stage ?? '')}`),
  // v0.10.2051 — /anomalies birleşik listesi (sunucuda birleşir + sayfalanır).
  // v0.10.2083 — sort/dir: sunucu sırası (kolon kimliği; boş = bölüm varsayılanı).
  // v0.10.2243 — view: '' servis listesi | platform (telemetry_volume) | held (gölge kapı kararı, yalnız admin).
  // v0.10.2481 — unattached: yalnız açık bir Problem'e bağlı OLMAYAN satırlar (Sinyaller varsayılanı; yalnız servis görünümü).
  // v0.10.2482 — service: /inbox?tab=signals&service= (sunucu SQL süzgeci).
  anomaliesUnified: (p: { section: 'open' | 'done'; signal?: string; offset: number; limit: number; sort?: string; dir?: 'asc' | 'desc'; view?: import('./types').AnomalyView; unattached?: boolean; service?: string }, signal?: AbortSignal) =>
    get<import('./types').UnifiedAnomaliesPage>(
      `/api/anomalies/unified?section=${p.section}&signal=${encodeURIComponent(p.signal ?? '')}&offset=${p.offset}&limit=${p.limit}`
      + (p.sort ? `&sort=${encodeURIComponent(p.sort)}&dir=${p.dir ?? 'desc'}` : '')
      + (p.view ? `&view=${p.view}` : '')
      + (p.unattached ? '&unattached=1' : '')
      + (p.service ? `&service=${encodeURIComponent(p.service)}` : ''), signal),
  anomalyUnifiedRow: (eventId: string, signal?: AbortSignal) =>
    get<import('./types').UnifiedAnomaliesPage>(`/api/anomalies/unified?event=${encodeURIComponent(eventId)}`, signal),
  mlScorecard: () => get<import('./types').MLScorecard>(`/api/ml/scorecard`),
  // v0.10.2089 — servis düzeyi gölge ↔ eski Problem karşılaştırması (salt-okunur, 60 sn önbellek).
  mlMeasureGaps: () => get<{ gaps: import('./types').MLMeasureGap[] }>('/api/ml/measure-gaps'),
  mlSvcShadowCompare: (days = 14) => get<import('./types').MLSvcShadowCompare>(`/api/ml/svc-shadow-compare?days=${days}`),
  /** v0.10.2310 — Davis özneleri ↔ ML gölge karşılaştırması (api/anomaly_engine_compare.go). */
  /** v0.10.2392 — etki kuralı geri oynatma (api/ml_impact_replay.go; yalnız admin, 10 dk önbellek). */
  mlImpactReplay: (days: number, detector: string, signal?: AbortSignal) =>
    get<import('./types').ImpactReplayResult>(`/api/ml/impact-replay?days=${days}&detector=${encodeURIComponent(detector)}`, signal),
  anomalyEngineCompare: (days = 7) => get<import('./types').AnomalyEngineCompare>(`/api/anomalies/engine-compare?days=${days}`),
  // v0.10.2274 — entity grafı Problem birleştirme gölge raporu (yalnız admin, 15 sn önbellek).
  problemGraphShadow: () => get<import('./problemGraph').ProblemGraphShadowResponse>(`/api/admin/problem-graph-shadow`),
  /** v0.10.2484 — haftalık etiket kuyruğu (api/ml_label_queue.go; 5 dk önbellek). */
  mlLabelQueue: (signal?: AbortSignal) => get<import('./types').MLLabelQueue>(`/api/ml/label-queue`, signal),
  // v0.10.2484 — origin 'queue': oy haftalık kuyruktan verildi (karne ayrı sayar).
  putMlVerdict: (id: string, body: { verdict: 'anomaly' | 'not_anomaly'; note?: string; reason?: string; detector: string; service: string; origin?: 'queue' }) =>
    request<unknown>(`/api/ml/${encodeURIComponent(id)}/verdict`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  mlReplay: (id: string) => get<import('./types').MLReplay>(`/api/ml/${encodeURIComponent(id)}/replay`),
  // v0.10.2036 — metrik / bağımlılık olayının detay grafiği: dedektörün ifadesi, servis kapsamlı tek aralık sorgusu (VM ya da Thanos).
  // v0.10.2055 — family: trace_pod_outlier kanıtındaki RED ailesi (yoksa sunucu sırayla dener).
  mlSourceSeries: (params: { detector: string; service?: string; code?: string; id?: string; family?: string; measure?: string; svcLabel?: string; routeLabel?: string; statusLabel?: string; from: number; to?: number }, signal?: AbortSignal) =>
    request<import('./types').MLSourceSeries>(`/api/ml/source-series?${qs(params)}`, { signal }),
  // v0.10.2035 — ML log olayının canlı histogramı (Logs histogramıyla aynı okuma; kova sunucuda; ES sayacında kendi yüzeyi).
  anomalyLogChart: (params: { service: string; search?: string; pattern?: string; severity?: number; from: number; to: number }, signal?: AbortSignal) =>
    request<import('./types').LogHistogramSeries[]>(`/api/anomalies/log-chart?${qs(params)}`, { signal }),
  // v0.10.1873 — olay detayı kanıt bölümleri (endpoints: MV · patterns: logstore, yalnız açılınca · metrics: ml_series).
  mlEvidence: <R,>(id: string, kind: import('./types').MLEvidenceKind, signal?: AbortSignal) =>
    get<import('./types').MLEvidence<R>>(`/api/ml/${encodeURIComponent(id)}/evidence/${kind}`, signal),
  // Kalite çerçevesi backtest / what-if (v0.10.1751): salt hesap, yazmaz.
  mlBacktest: (body: { signal: string; service: string; from?: number; to?: number; config?: import('./types').MLConfig;
    overrides?: { criticalZ?: number; dwellBuckets?: number; impactMinRel?: number } }) =>
    request<import('./types').MLBacktestResult>(`/api/ml/backtest`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // v0.10.1815 — baseline geçmiş doldurma (elle; tahmin → onay → başlat → ilerleme / iptal)
  mlBaselineBackfill: () => get<import('./types').MLBaselineBackfillView>(`/api/ml/baseline/backfill`),
  mlBaselineBackfillEstimate: (body: { days: number; signals: string[] }) =>
    request<{ plan: import('./types').MLBaselineBackfillPlan }>(`/api/ml/baseline/backfill?estimate=1`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  mlBaselineBackfillStart: (body: { days: number; signals: string[] }) =>
    request<{ queued: boolean; requestId: string; plan: import('./types').MLBaselineBackfillPlan }>(`/api/ml/baseline/backfill`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  mlBaselineBackfillCancel: () => request<{ cancelled: boolean }>(`/api/ml/baseline/backfill`, { method: 'DELETE' }),
  // v0.10.1816 — servis profilleri (sunucu-sayfalı + arama + süzgeç; admin sabitleme)
  mlProfiles: (p: { q?: string; profile?: string; offset?: number; limit?: number }) =>
    get<import('./types').MLServiceProfilePage>(`/api/ml/profiles?${qs({ q: p.q, profile: p.profile, offset: p.offset, limit: p.limit })}`),
  mlProfilePin: (service: string, body: { profile: string; reason: string }) =>
    request<import('./types').MLServiceProfile>(`/api/ml/profiles/${encodeURIComponent(service)}/pin`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  mlProfileUnpin: (service: string) =>
    request<import('./types').MLServiceProfile>(`/api/ml/profiles/${encodeURIComponent(service)}/pin`, { method: 'DELETE' }),
  getMl: () => get<import('./types').MLConfig>(`/api/admin/ml`),
  // v0.10.1886 — önerilen ML kurulumu: VM'de kaynak ölçümü + aç/kapa önerisi (yazmaz).
  getMlRecommended: () => get<import('./types').MLRecommended>(`/api/admin/ml/recommended`),
  // v0.10.2486 — gölge kuralını on kipine almak açık onay ister (?confirmPrecisionOn=1; yoksa 409).
  putMl: (c: import('./types').MLConfig, opts?: { confirmPrecisionOn?: boolean }) =>
    request<import('./types').MLConfig>(`/api/admin/ml${opts?.confirmPrecisionOn ? '?confirmPrecisionOn=1' : ''}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c),
    }),
  putAnomalyPromotion: (c: AnomalyPromotionConfig) =>
    request<AnomalyPromotionConfig>(`/api/settings/anomaly-promotion`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),

  // Runtime settings: AI Copilot
  // /databases overview — one row per (db_system, instance) over
  // the window. Drives the Dynatrace-style Databases page.
  // v0.9.821 — zarf: çıplak dizi yerine {rows, rowsCapped, rowLimit,
  // receiversCapped, source, receiversSkipped}. Bir dizi "kesildim"
  // diyemez ve bu sayfada ÜÇ ayrı kesme noktası vardı (satırlar,
  // receiver keşfi, çağıranlar) — üçü de tamamen görünmezdi. Sunucu
  // anahtar öneki de v2'ye çıktı, yani rolling deploy sırasında eski
  // dizi payload'ı bu koda servis EDİLEMEZ.
  //
  // env: db_summary_5m'de deploy_env boyutu yok, o yüzden env okumayı
  // ham span'lere düşürüyor ve zarf source='raw' der.
  databases: (fromNs: number, toNs: number, compare?: 'prior', env?: string) =>
    get<import('./types').DatabasesOverview | null>(
      `/api/databases?from=${fromNs}&to=${toNs}${compare ? `&compare=${compare}` : ''}`
      + (env ? `&env=${encodeURIComponent(env)}` : '')),
  // Per-row RED sparklines + latest-bucket health snapshot for the
  // /databases + /messaging overview grid. One DBTrend per
  // (dbSystem, instance, dbName) — join to the overview rows by
  // (system, instance, dbName). Sourced from db_summary_5m, 30s
  // cached server-side.
  // v0.10.576 — `signal`: satır-içi trend sütunu React Query'ye taşındı;
  // aralık/kind değişince eski istek GERÇEKTEN iptal olmalı.
  // 2026-12-18 (Databases tur 2) — zarf: {trends, bucketSec, capped}.
  dbTrends: (fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').DBTrendsResult | null>(
      `/api/databases/trends?from=${fromNs}&to=${toNs}`, signal),
  // v0.9.434 — /messaging satır-içi trend (dbTrends'in ikizi; DBTrend
  // şekli paylaşılır: dbSystem=msg_system, instance=destination, cluster).
  msgTrends: (fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').DBTrend[] | null>(
      `/api/messaging/trends?from=${fromNs}&to=${toNs}`, signal),
  // /messaging overview — parallel shape for queues / topics
  // (Kafka / RabbitMQ / IBM MQ / NATS / etc.). compare='prior'
  // (v0.8.364) merges the immediately-preceding equal-length
  // window onto each row as prior* fields — opt-in, doubles the
  // backend scan.
  // v0.9.813 — zarf: çıplak dizi yerine {rows, rowsCapped, rowLimit}.
  // Sunucu anahtar öneki de v2'ye çıktı, yani rolling deploy sırasında
  // eski dizi payload'ı bu koda servis EDİLEMEZ.
  // 2026-12-19 (Messaging tur 4, M12) — env: ortam süzgeci (ham spans yolu); boşken URL bugünküyle aynı.
  messaging: (fromNs: number, toNs: number, compare?: 'prior', env?: string) =>
    get<import('./types').MessagingOverview | null>(
      `/api/messaging?from=${fromNs}&to=${toNs}${compare ? `&compare=${compare}` : ''}`
      + (env ? `&env=${encodeURIComponent(env)}` : '')),
  // 2026-12-19 (Messaging tur 4, M5) — satır başına açık problem (parametresiz, sunucu 15 sn önbellek).
  messagingProblems: (signal?: AbortSignal) =>
    get<import('./types').MsgProblemsResponse | null>('/api/messaging/problems', signal),
  // /external overview — one row per outbound destination in the window
  // (v0.8.446; v0.10.2671: outbound MV zarfı — source / envIgnored /
  // scopeIgnored beyanlarıyla; q = sunucu tarafı host araması).
  external: (params: { from: number; to: number; env?: string; scope?: import('./types').OutboundScope; q?: string; view?: 'grouped' }, signal?: AbortSignal) =>
    get<import('./types').ExternalHostsPage>(`/api/external?${qs(params)}`, signal),
  // v0.10.2687 — gruplu listede AÇILAN grubun hedefleri (önceden çekilmez).
  externalGroup: (params: { group: string; from: number; to: number; env?: string; scope?: import('./types').OutboundScope }, signal?: AbortSignal) =>
    get<import('./types').ExternalGroupPage>(`/api/external/group?${qs(params)}`, signal),
  // v0.10.2689 — grubun bütün hedeflerindeki yollar; path = o yolun hedefleri.
  externalGroupPaths: (params: {
    group: string; from: number; to: number; env?: string; scope?: import('./types').OutboundScope;
    q?: string; method?: string; sort?: string; order?: 'asc' | 'desc'; limit?: number; offset?: number; path?: string;
  }, signal?: AbortSignal) =>
    get<import('./types').ExternalGroupPathsPage>(`/api/external/group/paths?${qs(params)}`, signal),
  // Host detayı — RED özeti + trend (1m/5m; v0.10.2673: ≤ 3 sa canlı pencerede
  // 10 sn, trendBucketSec) + çağıranlar + ilk 10 yol.
  // /external/host sayfası ve topoloji düğüm kartı (yalnız açılınca).
  externalHost: (host: string, fromNs: number, toNs: number, opts: { env?: string; scope?: import('./types').OutboundScope } = {}, signal?: AbortSignal) =>
    get<import('./types').ExternalHostDetail | null>(
      `/api/external/host?${qs({ host, from: fromNs, to: toNs, env: opts.env, scope: opts.scope })}`, signal),
  // v0.10.2671 — sunucu sayfalı yol tablosu; path = odak trendi, method =
  // metot süzgeci (satırlar + odak).
  externalHostPaths: (params: {
    host: string; from: number; to: number; env?: string; scope?: import('./types').OutboundScope;
    q?: string; method?: string; sort?: string; order?: 'asc' | 'desc'; limit?: number; offset?: number; path?: string;
  }, signal?: AbortSignal) => {
    // path '' (URL'siz yol) da geçerli bir odak: qs boş değeri atar, elle eklenir.
    const { path, ...rest } = params;
    const tail = path !== undefined ? `&path=${encodeURIComponent(path)}` : '';
    return get<import('./types').ExternalPathsPage>(`/api/external/host/paths?${qs(rest)}${tail}`, signal);
  },
  // /hosts inventory — one row per host/pod emitting metrics in the
  // window (v0.8.449, Wave 3 A4). Window clamped to ≤6h server-side.
  hosts: (fromNs: number, toNs: number) =>
    get<import('./types').HostList>(
      `/api/hosts?from=${fromNs}&to=${toNs}`),
  /** Açık servis problemleri, ince satır ("Dikkat" sütunu). */
  hostProblems: () => get<import('./types').HostProblems>('/api/hosts/problems'),
  // Entity neighbours (entity modeli) — servis → host'lar, host → servisler.
  entityNeighbours: (id: string) =>
    get<import('./types').EntityNeighbours>(`/api/entity/neighbours?id=${encodeURIComponent(id)}`),
  // Host drawer — per-service breakdown + per-minute CPU/mem trend.
  hostDetail: (host: string, fromNs: number, toNs: number) =>
    get<import('./types').HostDetail | null>(
      `/api/hosts/detail?host=${encodeURIComponent(host)}&from=${fromNs}&to=${toNs}`),
  // Sunucu sayfasının metriğe göre bölümleri + listenin Tür / Dikkat sütunları.
  hostStack: (host: string, fromNs: number, toNs: number) =>
    get<import('./types').HostStack>(
      `/api/hosts/stack?host=${encodeURIComponent(host)}&from=${fromNs}&to=${toNs}`),
  hostServices: (host: string, fromNs: number, toNs: number) =>
    get<import('./types').HostService[]>(
      `/api/hosts/services?host=${encodeURIComponent(host)}&from=${fromNs}&to=${toNs}`),
  /** Uygulamanın KENDİ ölçtüğü CPU / bellek; pod sayfasının yedeği. */
  hostAppUsage: (host: string, toNs: number, place: { cluster?: string; namespace?: string }, signal?: AbortSignal) =>
    get<import('./types').HostAppReading>(
      `/api/hosts/app-usage?host=${encodeURIComponent(host)}&cluster=${encodeURIComponent(place.cluster ?? '')}&namespace=${encodeURIComponent(place.namespace ?? '')}&to=${toNs}`, signal),
  hostPlace: (host: string, toNs: number, signal?: AbortSignal) =>
    get<import('./types').HostPlace>(`/api/hosts/place?host=${encodeURIComponent(host)}&to=${toNs}`, signal),
  // Tek sunucunun son logları; kaynağı (server_logs ya da ana log deposu) sunucu seçer.
  hostLogs: (p: { host: string; service?: string; from: number; to: number; severity?: number; limit?: number }, signal?: AbortSignal) =>
    get<import('./types').HostLogsResponse>(`/api/hosts/logs?${qs(p)}`, signal),
  /** Önemli Windows olayları; en çok 5 sunucu, ayrı sunucu logları tablosundan. */
  windowsEvents: (p: { hosts: readonly string[]; pools: readonly string[]; service: string; from: number; to: number }, signal?: AbortSignal) => {
    const q = new URLSearchParams([...p.hosts.map(h => ['host', h]), ...p.pools.map(x => ['pool', x]), ['service', p.service], ['from', String(p.from)], ['to', String(p.to)]]);
    return get<import('./types').WindowsEvents>(`/api/hosts/events?${q}`, signal);
  },
  // Bu adı kendi servis adı olarak kullanan sunucular (servis sayfası "Sunucu" sekmesi).
  serviceServers: (service: string, toNs?: number, signal?: AbortSignal) =>
    get<import('./types').ServiceServers>(
      `/api/services/${encodeURIComponent(service)}/servers${toNs ? `?to=${toNs}` : ''}`, signal),
  hostAttention: (fromNs: number, toNs: number) =>
    get<import('./types').HostAttention[]>(`/api/hosts/attention?from=${fromNs}&to=${toNs}`),
  /** Tür (işletim sistemi, JBoss) ve pod'un koştuğu sunucu; listeyi bekletmez. */
  hostKinds: (fromNs: number, toNs: number) =>
    get<import('./types').HostKinds>(`/api/hosts/kinds?from=${fromNs}&to=${toNs}`),
  // Detail drawers — per-(service, pod) caller breakdown + top
  // operations for one (system, instance, dbName) TRIPLE. Drives the
  // row-click drawer on /databases and /messaging.
  //
  // v0.9.821 — dbName imzaya girdi. Öncesinde çekmece yalnız (system,
  // instance) soruyordu, oysa TABLO SATIRI üçlü kimlikteydi: bir
  // host'ta N veritabanı olan kurulumlarda hangi satıra tıklanırsa
  // tıklansın aynı çekmece açılıyor ve host'un TOPLAMINI gösteriyordu.
  // Boş dbName hâlâ geçerli ("tüm veritabanları") — eski derin linkler
  // ve messaging tarafı için; çekmece bu hâli açıkça yazıyor.
  //
  // v0.10.576 — `signal`: çekmece açılışı React Query'ye taşındı; operatör
  // çekmeceyi kapatınca ya da başka satıra geçince eski okuma iptal olur.
  // v0.10.1020 — başarısız çağrıların hata türüne göre kırılımı (detayla aynı kimlik + pencere).
  databaseErrors: (system: string, instance: string, dbName: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').DBErrors | null>(
      `/api/databases/errors?system=${encodeURIComponent(system)}&instance=${encodeURIComponent(instance)}`
      + (dbName ? `&dbName=${encodeURIComponent(dbName)}` : '')
      + `&from=${fromNs}&to=${toNs}`, signal),
  // v0.10.1027 — /databases listesinin satır başına açık problem işareti. Parametresiz:
  // açık problem "şimdi"dir (pencereye bağlı değil), db özneleri env'e bağlı değil.
  databaseProblems: (signal?: AbortSignal) =>
    get<import('./types').DBProblemsResponse | null>('/api/databases/problems', signal),
  // v0.10.1095 — /database detay grafikleri (Calls/s · Error % · P99): tek
  // veritabanının kova serisi. Sunucu kaynağı pencereye göre seçer (≤ 3 sa →
  // db_summary_1m, 1 dk kova; aksi db_summary_5m; v0.10.2672: ≤ 3 sa ve başı son
  // 24 sa içinde → db_summary_10s, 10 sn) ve yük bucketSec'i söyler.
  // 1 saniyelik çağrı / hata sayısı (≤ 10 dk, tek öğe; lib/secondTrend.ts).
  trendSeconds: (p: import('./secondTrend').SecondTrendParams, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').SecondTrend | null>(`/api/trend/seconds?${qs({
      kind: p.kind, service: p.service || undefined, env: p.env || undefined, entry: p.entry ? '1' : undefined,
      path: p.path || undefined, rpc: p.rpc ? '1' : undefined, method: p.method || undefined,
      system: p.system || undefined, instance: p.instance || undefined, dbName: p.dbName || undefined,
      from: fromNs, to: toNs })}`, signal),
  dbDetailTrend: (system: string, instance: string, dbName: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').DBDetailTrend | null>(
      `/api/databases/detail/trend?system=${encodeURIComponent(system)}&instance=${encodeURIComponent(instance)}`
      + (dbName ? `&dbName=${encodeURIComponent(dbName)}` : '')
      + `&from=${fromNs}&to=${toNs}`, signal),
  databaseDetail: (system: string, instance: string, dbName: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').DBDetail | null>(
      `/api/databases/detail?system=${encodeURIComponent(system)}&instance=${encodeURIComponent(instance)}`
      + (dbName ? `&dbName=${encodeURIComponent(dbName)}` : '')
      + `&from=${fromNs}&to=${toNs}`, signal),
  // cluster is the bootstrap host / messaging.kafka.cluster.name
  // — defaults to "(default)" when the SPA doesn't supply one.
  // Multi-cluster Kafka / MQ deployments need it set so the
  // drawer scopes to the correct physical cluster.
  //
  // v0.10.575 — `signal`: /messaging/topic sayfası bu okumayı SAYFA AÇILIŞINDA
  // yapıyor ve aralık değişimi onu iptal edebilmeli. Çekmece signal geçirmiyor
  // (mevcut davranış birebir korunuyor).
  messagingDetail: (system: string, cluster: string, destination: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').MessagingDetail | null>(
      `/api/messaging/detail?system=${encodeURIComponent(system)}&cluster=${encodeURIComponent(cluster)}&destination=${encodeURIComponent(destination)}&from=${fromNs}&to=${toNs}`, signal),
  // v0.10.551 — topic'in Kafka istemci metrikleri (VM seam; Faz 2). Kapsam
  // sunucuda span tarafından (caller MV) çıkar; çekmece açılınca çekilir.
  //
  // v0.10.575 — `set` SORU KÜMESİNİ seçer ve MALİYET DİSİPLİNİNİN kendisidir:
  //   • yok      → bugünkü davranış (çekmecenin 5 sorusu), tel değişmiyor
  //   • 'chart'  → yalnız producer_send_rate + consumer_consumed_rate
  //                (sayfa üstündeki tek grafik; iki soru, beş değil)
  //   • 'topic'  → çekmecenin 5 sorusu, açıkça istenmiş hâli
  //   • 'clients'→ bağlantı/gecikme/rebalance; kapsamı SERVİS (yanıtta
  //                scope='services'), yalnız o sekme seçilince istenir.
  //   • v0.10.1097 `tab` (yalnız 'clients'): topic/client_id süzgeci + görünüm;
  //     boş alan yazılmaz (qs), sunucu etiketi yoksa süzgeci uygulamaz.
  messagingClients: (system: string, cluster: string, destination: string, fromNs: number, toNs: number, signal?: AbortSignal, set?: 'chart' | 'topic' | 'clients' | 'partitions',
    tab?: { topicFilter?: string; clientFilter?: string; view?: string }) =>
    get<import('./types').MessagingClients | null>(
      `/api/messaging/clients?system=${encodeURIComponent(system)}&cluster=${encodeURIComponent(cluster)}&destination=${encodeURIComponent(destination)}&from=${fromNs}&to=${toNs}`
      + (set ? `&set=${encodeURIComponent(set)}` : '')
      + (tab ? amp(qs(tab)) : ''), signal),
  // v0.10.1097 — sekme süzgeçlerinin seçici araması (server-debounced, limitli;
  // tam katalog çekilmez). Etiket beyaz listesi sunucuda: topic | client_id.
  // v0.10.1102 — öneriler SAYFA kapsamında: yalnız sayfa anahtarları
  // (system / cluster / destination; servis kümeleri sunucuda türetilir) +
  // karşı süzgeç (topicFilter / clientFilter) — aranan etiketin kendisi gitmez.
  kafkaLabelValues: (label: 'topic' | 'client_id', q: string, fromNs: number, toNs: number,
    scope: import('./types').KafkaLabelScope, limit = 50) =>
    get<{ label: string; source: string; values: string[] }>(
      `/api/messaging/kafka-label-values?${qs({
        label, q, from: fromNs, to: toNs, limit,
        system: scope.system, cluster: scope.cluster, destination: scope.destination,
        topicFilter: label === 'client_id' ? scope.topic : undefined,
        clientFilter: label === 'topic' ? scope.clientId : undefined,
      })}`),
  // v0.10.552 — servisin Kafka istemci sağlığı (Infra sekmesi paneli). env
  // verilirse sunucu VM'de ifade edemezse envAmbiguous ilan eder.
  serviceKafkaClients: (svc: string, fromNs: number, toNs: number, env?: string, signal?: AbortSignal) =>
    get<import('./types').ServiceKafkaClients | null>(
      `/api/services/${encodeURIComponent(svc)}/kafka-clients?from=${fromNs}&to=${toNs}${env ? `&env=${encodeURIComponent(env)}` : ''}`, signal),
  // Oracle DB receiver drill-down — sessions, processes, cumulative
  // counter rates, tablespace usage. Backend falls back to
  // deterministic synthetic data when the oracledb receiver
  // isn't wired (Synthetic=true in the payload).
  oracleMetrics: (instance: string, fromNs: number, toNs: number) =>
    get<import('./types').OracleMetrics | null>(
      `/api/databases/oracle?instance=${encodeURIComponent(instance)}&from=${fromNs}&to=${toNs}`),
  postgresMetrics: (instance: string, fromNs: number, toNs: number) =>
    get<import('./types').PostgresMetrics | null>(
      `/api/databases/postgres?instance=${encodeURIComponent(instance)}&from=${fromNs}&to=${toNs}`),
  mysqlMetrics: (instance: string, fromNs: number, toNs: number) =>
    get<import('./types').MySQLMetrics | null>(
      `/api/databases/mysql?instance=${encodeURIComponent(instance)}&from=${fromNs}&to=${toNs}`),
  redisMetrics: (instance: string, fromNs: number, toNs: number) =>
    get<import('./types').RedisMetrics | null>(
      `/api/databases/redis?instance=${encodeURIComponent(instance)}&from=${fromNs}&to=${toNs}`),
  // spanRepeats — N+1 / fan-out finder. Picks per-(trace, group-by)
  // count + filters HAVING count >= minRepeats. Drives the
  // Explore "Repeats" result mode.
  spanRepeats: (params: {
    from: number; to: number; dsl?: string; filters?: string;
    groupBy?: string[]; minRepeats?: number; limit?: number; clusterRule?: 1;
    // v0.9.939 (C3) — signal: ham spans taraması, iptal edilmezse
    // superseded sorgu max_execution_time'a kadar koşar.
  }, signal?: AbortSignal) => {
    const q = new URLSearchParams();
    q.set('from', String(params.from));
    q.set('to',   String(params.to));
    if (params.dsl) q.set('dsl', params.dsl);
    if (params.filters) q.set('filters', params.filters);
    if (params.groupBy && params.groupBy.length) q.set('groupBy', params.groupBy.join(','));
    if (params.minRepeats) q.set('minRepeats', String(params.minRepeats));
    if (params.clusterRule) q.set('clusterRule', '1');
    if (params.limit) q.set('limit', String(params.limit));
    return get<import('./types').RepeatedSpanRow[] | null>(`/api/spans/repeats?${q}`, signal);
  },
  // v0.8.486 — sayfa-üstü duyuru şeridi (admin Settings'ten yönetir).
  getAnnouncement: () =>
    get<import('./announcement').AnnouncementView>(`/api/announcement`),
  putAnnouncement: (a: import('./announcement').AnnouncementView) =>
    request<import('./announcement').AnnouncementView>(`/api/admin/announcement`, {
      method: 'PUT', body: JSON.stringify(a),
    }),
  redisStats: () =>
    get<import('./types').RedisStats>(`/api/admin/redis-stats`),
  cacheStats: () =>
    get<import('./types').CacheStats>(`/api/admin/cache-stats`),
  // Root-cause bundle — one cached read assembling deploy / correlations /
  // blast-radius / bubble-up / exemplar for a Problem. Powers the triage
  // drawer's RootCausePanel. Backend clamps the window + soft-fails each
  // sub-signal, so the bundle is always returned (404 only if id unknown).
  // v0.10.1426 — the one-shot `problemRootCause` / `anomalyRootCause`
  // readers were removed: every surface moved to the core/bubbleup split
  // below (v0.10.1119) and nothing called the full-bundle methods any more.
  // v0.10.1119 — aşamalı kök-neden (soğuk açılış 30–45 sn → çekirdek ~sn).
  // core = tam demetin bubbleUp HARİÇ aynısı (MV / nokta okumaları, hızlı);
  // bubbleup = tek ham-spans kıyası, ayrı istek. Panel ikisini AYNI ANDA
  // ister, çekirdeği gelir gelmez çizer. Şerit + dış kanıt paneli bubbleUp
  // çizmediği için yalnız core okur.
  problemRootCauseCore: (id: string) =>
    get<import('./types').RootCause>(`/api/problems/${encodeURIComponent(id)}/rootcause/core`),
  // timeoutMs 95 s: sunucu bütçesi 90 s (+ yuva beklemesi isteğin içinde) —
  // 60 s'lik varsayılan uzun taramayı istemcide keser, sunucu yine bitirip
  // önbelleğe yazar ama panel "okunamadı" derdi.
  problemRootCauseBubbleUp: (id: string) =>
    request<import('./types').RootCauseBubbleUp>(
      `/api/problems/${encodeURIComponent(id)}/rootcause/bubbleup`, { timeoutMs: 95_000 }),
  anomalyRootCauseCore: (id: string) =>
    get<import('./types').AnomalyRootCause>(`/api/anomalies/${encodeURIComponent(id)}/rootcause/core`),
  // Optional Copilot PROSE narration on top of the deterministic ranking (rc
  // #4). The ✨ Explain button in the expanded ribbon fetches this LAZILY on
  // click — never on mount/expand (Copilot calls cost). Backend reads the
  // PERSISTED hypothesis, routes through s.copilotExplain (/ai attribution), and
  // caches the prose keyed on the hypothesis version. 404 (request throws) when
  // no hypothesis is synthesized yet → the ribbon shows "no narration available".
  rootCauseExplain: (id: string) =>
    get<import('./types').RootCauseExplain>(`/api/anomalies/${encodeURIComponent(id)}/rootcause/explain`),
  problemRootCauseExplain: (id: string) =>
    get<import('./types').RootCauseExplain>(`/api/problems/${encodeURIComponent(id)}/rootcause/explain`),
  // v0.9.1281 — KALICI verdict okuma. /rootcause/explain'in ÜRETİMSİZ ikizi:
  // model çağırmaz, rca_verdicts satırını okur, sunucuda 60s önbellekli.
  //
  // Bu yüzden ✨ Explain'in aksine GENİŞLETMEDE çağrılabilir — Copilot
  // maliyeti yok. Arka planda (derin soruşturma kapısı) üretilmiş bir
  // verdict operatöre ancak böyle ulaşır; explain önbelleği 10 dakikada
  // düşüyor ve düştükten sonra karar hiçbir yerde görünmüyordu.
  rootCauseVerdictPersisted: (anchorKind: 'problem' | 'anomaly', anchorId: string) =>
    get<import('./types').PersistedRCAVerdictResponse>(
      `/api/rootcause/verdict?anchorKind=${anchorKind}&anchorId=${encodeURIComponent(anchorId)}`),
  // Correlated Signals (task #6) — one cross-signal pivot bundle. Given any
  // anchor (trace / log / metric) the backend assembles the correlated other
  // two (trace ↔ logs ↔ metrics, joined on trace_id → service.name → window),
  // soft-failing each lens. Read-only, open. Drives CorrelationContextDrawer.
  correlateContext: (anchor: import('./types').PivotAnchor) => {
    const p: Record<string, string | number> = { kind: anchor.kind };
    if ('traceId' in anchor && anchor.traceId) p.traceId = anchor.traceId;
    if ('service' in anchor && anchor.service) p.service = anchor.service;
    if ('tsNs' in anchor && anchor.tsNs) p.tsNs = anchor.tsNs;
    if ('metricKind' in anchor && anchor.metricKind) p.metricKind = anchor.metricKind;
    if (anchor.fromNs) p.from = anchor.fromNs;
    if (anchor.toNs) p.to = anchor.toNs;
    return get<import('./types').CorrelationContext>(`/api/correlate/context?${qs(p)}`);
  },
  // Branding overlay — public GET (login page reads pre-auth),
  // admin-only PUT. The save endpoint accepts up to 256 KB so a
  // pasted logo data URI fits.
  getBranding: () =>
    get<import('./branding').BrandingSettings>(`/api/branding`),
  putBranding: (b: import('./branding').BrandingSettings) =>
    request<import('./branding').BrandingSettings>('/api/branding', {
      method: 'PUT',
      body: JSON.stringify(b),
    }),
  // GET/PUT both carry the v0.9.1120 tuning knobs (maxTokens /
  // temperature / timeoutS) as OVERRIDES: 0 / null on the wire means
  // "reset to the built-in default", which is also what an older
  // client that omits the fields sends. The PUT body is whole-blob —
  // every caller must carry the current knob values forward or the
  // save silently unsets them.
  getAISettings: () => get<AISettings>(`/api/settings/ai`),
  putAISettings: (s: AISettingsInput) =>
    request<AISettings>(`/api/settings/ai`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  // v0.10.175 — model profilleri (admin). Anahtar yanıtta yok; boş apiKey = korunur.
  putAIProfile: (id: string, body: AIModelProfileInput) =>
    request<AIProfilesPayload>(`/api/settings/ai/profiles/${encodeURIComponent(id)}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  deleteAIProfile: (id: string) =>
    request<AIProfilesPayload>(`/api/settings/ai/profiles/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  defaultAIProfile: (id: string) =>
    request<AIProfilesPayload>(`/api/settings/ai/profiles/${encodeURIComponent(id)}/default`, { method: 'POST' }),
  testAIProfile: (id: string) =>
    request<AIProfileTestResult>(`/api/settings/ai/profiles/${encodeURIComponent(id)}/test`, { method: 'POST', timeoutMs: 30_000 }),
  // v0.10.2504 — araç çağrısı sınaması: üç model isteği (sıralı), her çağrı audit satırı. React Query'e sarılmaz.
  toolCheckAIProfile: (id: string) =>
    request<import('./types').AIToolCheckResult>(`/api/settings/ai/profiles/${encodeURIComponent(id)}/tool-check`, { method: 'POST', cache: 'no-store', timeoutMs: 150_000 }),
  // v0.10.2496 — kayıtlı API anahtarını isteğe bağlı getirir (admin; her çağrı audit satırı).
  // React Query'e SARILMAZ: yanıt yalnız çağıranın yerel durumunda yaşar (AiKeyField).
  revealAIKey: (t: AIKeyRevealTarget) =>
    request<AIKeyRevealResult>('/api/settings/ai/key-reveal', {
      method: 'POST', cache: 'no-store', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(t),
    }),
  // v0.10.2539 — kayıtlı DevOps PAT'ini isteğe bağlı getirir (admin; her çağrı audit satırı).
  // revealAIKey gibi React Query'e SARILMAZ.
  revealDevOpsPat: () =>
    request<{ pat: string }>('/api/settings/devops/pat-reveal', { method: 'POST', cache: 'no-store' }),
  putAISurfaceMap: (m: AISurfaceMap) =>
    request<AIProfilesPayload>('/api/settings/ai/surface-map', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(m),
    }),
  // v0.10.2458 — yüzey başına Qwen düşünme kipi (admin + audit).
  aiThinking: () => get<AIThinkingPayload>('/api/settings/ai/thinking'),
  putAIThinking: (modes: Record<string, AIThinkMode>) =>
    request<AIThinkingPayload>('/api/settings/ai/thinking', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(modes),
    }),

  // Runtime settings: external Tempo backend (v0.5.208).
  // GET returns the snapshot (no token); PUT saves a new config.
  // An empty `token` in the PUT body preserves the previously
  // stored token — operators only paste a new one to rotate.
  getTempoSettings: () => get<TempoSnapshot>(`/api/settings/tempo`),
  putTempoSettings: (s: TempoSettingsInput) =>
    request<TempoSnapshot>(`/api/settings/tempo`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),

  // External VictoriaMetrics READ backend (v0.9.1150, admin). Tempo
  // contract: GET is masked (hasToken), PUT's empty `token` preserves the
  // stored one. The test endpoint probes the SUBMITTED form without
  // saving and answers 200 with {ok:false,error} on a failed connection —
  // a failed probe is a successful answer to the operator's question.
  //
  // The Metrics page does NOT call these to render its source badge: the
  // badge reads `source` off the /api/metrics/names body, so a viewer
  // (who gets 403 here) still sees which store answered.
  // v0.10.303 — trace facet kaydı (admin).
  // v0.10.345 — dış link şablonları: admin GET/PUT, her rol için GET.
  getExternalLinks: () => get<import('./types').ExternalLinkSettings>(`/api/settings/external-links`),
  putExternalLinks: (links: import('./types').ExternalLink[]) =>
    request<import('./types').ExternalLinkSettings>(`/api/settings/external-links`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ links }),
    }),
  externalLinks: () => get<import('./types').ExternalLinkSettings>(`/api/external-links`),
  getTraceFacets: () => get<TraceFacetsResponse>(`/api/settings/trace-facets`),
  putTraceFacets: (facets: TraceFacet[]) =>
    request<TraceFacetsResponse>(`/api/settings/trace-facets`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ facets }),
    }),
  getVMSettings: () => get<VMSnapshot>(`/api/settings/victoria-metrics`),
  putVMSettings: (s: VMSettingsInput) =>
    request<VMSnapshot>(`/api/settings/victoria-metrics`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  testVMSettings: (s: VMSettingsInput) =>
    request<VMTestResult>(`/api/settings/victoria-metrics/test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),

  // Oracle hata tablosu dış kaynakları (v0.10.580, AŞAMA 1) — oracle_routes.go.
  // Hiçbiri qs() kullanmıyor: dördü de gövde/parametresiz uçlar. qs()
  // `undefined | '' | false` ATAR, yani `enabled: false` gibi anlamlı bir
  // boolean sorgu dizesinden sessizce düşerdi — bu yüzden ayarlar tel'e
  // JSON gövdeyle gidiyor, sorgu dizesiyle değil.
  /** Snapshot: password MASKELİ (hasPassword rozeti), passwordRef görünür. */
  oracleSettings: () => get<OracleSnapshot>(`/api/settings/oracle`),
  /** v0.10.897 — öğrenilmiş op→servis haritası (admin). */
  oracleLearned: (id: string) =>
    get<{ sourceId: string; count: number; entries: Record<string, { service: string; hits: number; total: number; lastConfirmed: number; lastUsed?: number }> }>(
      `/api/settings/oracle/${encodeURIComponent(id)}/learned`),
  oracleLearnedReset: (id: string) =>
    request<{ ok: boolean }>(`/api/settings/oracle/${encodeURIComponent(id)}/learned/reset`, { method: 'POST' }),
  /** v0.10.1002 — Oracle operasyon adı araması (komut paleti): ad → fonksiyon kodları + son hata trace'i. */
  oracleOperations: (q: string, limit = 6) =>
    get<import('./types').OracleOperationsResponse>(`/api/oracle/operations?${qs({ q, limit })}`),
  /** v0.10.1003 — fonksiyon kodu → Oracle operasyon adları sözlüğü (trace sayfası çipi; 5 dk taze). */
  oracleFunctionCodes: () =>
    get<import('./types').OracleFunctionCodesResponse>(`/api/oracle/function-codes`),
  /** v0.10.2514 — iş kodları sözlüğü: (tür, kod) çiftlerini tek istekte ada çözer (≤100; tüm roller). */
  resolveBusinessCodes: (pairs: { kind: import('./types').BusinessCodeKind; code: string }[], signal?: AbortSignal) =>
    get<{ items: import('./types').BusinessCodeResolved[] }>(
      `/api/business-codes/resolve?${pairs.map(p => `c=${encodeURIComponent(`${p.kind}:${p.code}`)}`).join('&')}`, signal),
  /** v0.10.2514 — sözlük listesi (sunucu araması + sayfalama; tüm roller GÖRÜR). */
  businessCodes: (p: { q?: string; kind?: string; offset: number; limit: number }, signal?: AbortSignal) =>
    get<import('./types').BusinessCodeList>(`/api/settings/business-codes?${qs(p)}`, signal),
  createBusinessCode: (e: import('./types').BusinessCodeEntry) =>
    request<import('./types').BusinessCodeEntry>('/api/settings/business-codes', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(e),
    }),
  updateBusinessCode: (orig: { kind: string; code: string }, e: import('./types').BusinessCodeEntry) =>
    request<import('./types').BusinessCodeEntry>('/api/settings/business-codes', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...e, orig }),
    }),
  deleteBusinessCode: (kind: string, code: string) =>
    request<{ ok: boolean }>(`/api/settings/business-codes?${qs({ kind, code })}`, { method: 'DELETE' }),
  importBusinessCodes: (in_: import('./types').BusinessCodeImportInput) =>
    request<import('./types').BusinessCodeImportResult>('/api/settings/business-codes/import', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(in_),
    }),
  /** v0.10.999 — özne kapsamı (admin): satırların servise bağlanma oranı + bağlanmayanların nedeni. */
  oracleSubjectCoverage: (id: string) =>
    get<import('./types').OracleSubjectCoverage>(`/api/settings/oracle/${encodeURIComponent(id)}/subject-coverage`),
  /** v0.10.998 — canlıya geçiş önizlemesi (admin): gölgede açılan Problem sayıları + bildirimi alacak kanallar. */
  oracleLivePreview: (id: string) =>
    get<import('./types').OracleLivePreview>(`/api/settings/oracle/${encodeURIComponent(id)}/live-preview`),
  /** Tüm liste atomik; sunucu Normalize'dan geçirip yeni snapshot döndürür. */
  putOracleSettings: (s: OracleSettingsInput) =>
    request<OracleSnapshot>(`/api/settings/oracle`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  /** Formdaki TEK kaynağı KAYDETMEDEN dener. Başarısızlık 200 + {ok:false}
   *  ile gelir — çağıran bunu HATA olarak değil, CEVAP olarak çizmeli. */
  testOracleSource: (src: OracleSource, windowMin = 15) =>
    request<OracleTestResult>(`/api/settings/oracle/test?windowMin=${windowMin}`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(src),
    }),
  /** Kaynak başına durum (şifresiz); her rol — viewer state'i GÖRMELİ. */
  oracleStatus: () => get<OracleStatusPayload>(`/api/oracle/status`),

  // Azure DevOps Server / TFS connection (v0.9.829, admin).
  // Tempo contract: GET is masked (hasPat), PUT's empty `pat`
  // preserves the stored one. The test endpoint probes the
  // submitted values WITHOUT saving and answers 200 with
  // {ok:false, error} on a failed connection — a failed probe is
  // a successful answer to the operator's question, not an HTTP
  // error.
  // v0.10.115 — şema kataloğu (SQLCODE'lu Explain'lerde kolon tanımı).
  getSchemaCatalog: () => get<import('./types').SchemaCatalogSummary>(`/api/settings/schema-catalog`),
  putSchemaCatalog: (s: import('./types').SchemaCatalogImportInput) =>
    request<import('./types').SchemaCatalogSummary>(`/api/settings/schema-catalog`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  deleteSchemaCatalog: () =>
    request<import('./types').SchemaCatalogSummary>(`/api/settings/schema-catalog`, { method: 'DELETE' }),
  getDevOpsSettings: () => get<DevOpsSnapshot>(`/api/settings/devops`),
  putDevOpsSettings: (s: DevOpsSettingsInput) =>
    request<DevOpsSnapshot>(`/api/settings/devops`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  testDevOpsSettings: (s: DevOpsSettingsInput) =>
    request<DevOpsTestResult>(`/api/settings/devops/test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  // v0.10.87 — dış MCP sunucu listesi. DevOps sözleşmesinin aynısı:
  // GET sırsız (hasToken), PUT'ta boş/"********" token saklıyı korur,
  // test ucu kaydetmeden TEK sunucuyu prova eder ve başarısız bağlantı
  // {ok:false,error} ile 200 döner.
  getMcpServers: () => get<McpServersSnapshot>(`/api/settings/mcp-servers`),
  putMcpServers: (servers: McpServerInput[]) =>
    request<McpServersSnapshot>(`/api/settings/mcp-servers`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ servers }),
    }),
  testMcpServer: (s: McpServerInput) =>
    request<McpServerTestResult>(`/api/settings/mcp-servers/test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  // v0.9.1242 — servis → depo/branş/ağaç PROVASI. LLM'siz: aynı
  // çözüm zinciri (pin → depo → proje → branş → ağaç) sağlayıcıya
  // hiç uğramadan koşar ve her adımın {ok, detail} sonucunu döner.
  // KAYITLI ayarları okur (test ucunun aksine formdaki taslağı
  // değil): soru "kaydettiğim konvansiyon ne üretiyor". Cache YOK —
  // operatör konvansiyonu düzeltip hemen yeniden dener.
  resolveDevOpsDryRun: (service: string) =>
    request<DevOpsResolveDryRun>(`/api/devops/resolve-dryrun`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ service }),
    }),
  // v0.10.581 — exception stack trace'inin TIKLANABİLİR künyesi.
  //
  // POST, GET DEĞİL: stack gövdesi kilobaytlarca olabiliyor ve bir URL'ye
  // sığmaz. Sunucu HAM metni alır, `internal/stackparse` ile frame'lere
  // böler ve her frame için `lineIndex` + (varsa) DevOps dosya URL'si
  // döner — kod GÖVDESİ dönmez.
  //
  // `signal` çağırandan: çekmece kapanınca / operatör başka bir span'e
  // geçince istek GERÇEKTEN kesilsin (queries/cancellation.test.ts).
  //
  // Ayarsız kurulumda uç `{configured:false, frames:[]}` döner — HATA
  // değil. Çağıran yüzey o durumda bugünkü düz metinde kalır.
  stackFrameLinks: (service: string, stack: string, signal?: AbortSignal, version?: string) =>
    request<StackFramesResult>(`/api/devops/stack-frames`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ service, stack, ...(version ? { version } : {}) }), signal,
    }),
  // Kod yeri (2026-12-30): kurulu mu (ağ yok), span'in depo linki ve kod
  // satırları (yalnız tıklanınca), stack izinin ilk uygulama çerçevesi (ağ yok).
  codeLinkStatus: (signal?: AbortSignal) => request<{ configured: boolean }>(`/api/devops/code-link`, { signal }),
  codeLink: (b: CodeLinkInput) => request<CodeLinkResult>(`/api/devops/code-link`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b),
  }),
  stackOrigin: (stack: string, signal?: AbortSignal) => request<StackOriginResult>(`/api/devops/stack-origin`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ stack }), signal,
  }),
  // Thanos multi-cluster config (v0.8.577, admin). Tempo contract:
  // GET is masked (per-cluster hasToken), PUT's empty token
  // preserves the stored one (matched by cluster name).
  getThanosSettings: () => get<ThanosSnapshot>(`/api/settings/thanos`),
  putThanosSettings: (s: ThanosSettingsInput) =>
    request<ThanosSnapshot>(`/api/settings/thanos`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  /** Kubernetes API erişimini dener; hiçbir şey kaydetmez (admin). */
  clusterKubeApiTest: (b: import('./types').ClusterKubeApiTestInput) =>
    request<import('./types').ClusterKubeApiTestResult>(`/api/settings/clusters/kube-api-test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b),
    }),
  // v0.10.974 — Argo CD ayarları (admin; argocd_settings_routes.go). PUT boş
  // tokenRef'te kayıtlı referansı korur; kaldırmak istek-yalnız
  // `clearTokenRef: true`. Keşif hub başına tek POST ve sunucu bütçesi 60 sn
  // (≤2.000 çağrı, v0.10.990): istemci tavanı 75 sn, çağıranın signal'i (sekme sökülünce) keser.
  getArgoCDSettings: () => get<import('./types').ArgoCDSettingsResponse>(`/api/settings/argocd`),
  // v0.10.978 — PUT `expectedUpdatedAt` (GET settings.updatedAt) taşır; bayat
  // tabanda 409 {errorType: 'stale', updatedAt} — sekme yeniden yükleyip birleştirir.
  putArgoCDSettings: (s: import('./types').ArgoCDSettingsInput) =>
    request<import('./types').ArgoCDSettingsResponse>(`/api/settings/argocd`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  discoverArgoCD: (b: import('./types').ArgoCDDiscoverRequest, signal?: AbortSignal) =>
    request<import('./types').ArgoCDDiscoverResult>(`/api/settings/argocd/discover`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(b), signal, timeoutMs: 75_000,
    }),
  // Remote-cluster pod metrics (/clusters yüzeyi). Fan-out is the
  // CALLER's: one request per cluster so each rides its own cache
  // slot and fails independently (audit §6).
  clusterSources: () => get<{ clusters: string[]; entries?: { id: string; name: string }[] }>(`/api/clusters/sources`),
  // ── v0.10.1306 — PromQL konsolu range sorgusu (editor+, audit promql.query);
  // /metrics PromQL sekmesi src=thanos. POST form: sorgu 8 KiB'a kadar,
  // URL'de proxy sınırına takılır (promql_console_routes.go "NEDEN GET VE POST").
  promqlQueryRange: (p: { query: string; start: number; end: number; step?: number; cluster: string }, signal?: AbortSignal) =>
    request<import('./types').PromQLConsoleResponse>('/api/promql/query_range', {
      method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body: qs(p), signal,
    }),
  // ── /v0.10.1306 ──
  clusterNodes: (cluster: string) =>
    get<ClusterNodesResponse>(`/api/clusters/nodes?cluster=${encodeURIComponent(cluster)}`),
  /** Node sayfası: en çok kullanan pod'lar / kök disk. instance = node-exporter host'u (IP ya da node adı). */
  nodeTopPods: (cluster: string, node: string, signal?: AbortSignal) =>
    get<import('./types').NodeTopPods>(`/api/clusters/nodes/top-pods?cluster=${encodeURIComponent(cluster)}&node=${encodeURIComponent(node)}`, signal),
  /** nodeName: ölçüm IP yerine node adıyla etiketliyse o eşleşir. */
  nodeDisk: (cluster: string, instance: string, nodeName: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').NodeDisk>(`/api/clusters/nodes/disk?cluster=${encodeURIComponent(cluster)}` +
      `&instance=${encodeURIComponent(instance)}&nodeName=${encodeURIComponent(nodeName)}&from=${fromNs}&to=${toNs}`, signal),
  clusterSummary: (cluster: string) =>
    get<ClusterSummary>(`/api/clusters/summary?cluster=${encodeURIComponent(cluster)}`),
  /** v0.10.2185 — genel görünümün tüm kartları (sunucu anlık görüntüsü). */
  clusterFleetSummary: () =>
    get<import('./types').ClusterFleetSummary>(`/api/clusters/fleet-summary`),
  /** v0.10.128 — Settings "Test label": matcher'lı kube_node_info seri sayısı (200 + ok:false on failure). */
  thanosClusterProbe: (cluster: string) =>
    get<ThanosClusterProbe>(`/api/clusters/sources/probe?cluster=${encodeURIComponent(cluster)}`),
  // v0.10.141 — span cluster değerleri (sayaç + sahip) ve atama (admin).
  thanosSpanClusters: () => get<import('./types').ThanosSpanClustersResponse>(`/api/settings/thanos/span-clusters`),
  thanosAssignSpanCluster: (body: { value: string; clusterId: string; backfill: boolean }) =>
    request<import('./types').ThanosAssignSpanClusterResponse>('/api/settings/thanos/assign-span-cluster', { method: 'POST', body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } }),
  // v0.10.140 — etiket otomatik algılama; apply=true kaydeder (admin).
  thanosClusterDetect: (cluster: string, apply: boolean) =>
    request<import('./types').ThanosDetectResponse>(`/api/settings/thanos/detect?cluster=${encodeURIComponent(cluster)}${apply ? '&apply=1' : ''}`, { method: 'POST' }),
  // ── K8s entity katmanı (v0.10.131) — entities.go / entity_routes.go ──
  entityClusters: (signal?: AbortSignal) => get<EntityClustersResponse>(`/api/entities/clusters`, signal),
  entities: (q: { cluster: string; type?: string; namespace?: string; q?: string; at?: number; limit?: number }, signal?: AbortSignal) =>
    get<EntityListResponse>(`/api/entities?cluster=${encodeURIComponent(q.cluster)}${q.type ? `&type=${encodeURIComponent(q.type)}` : ''}${q.namespace ? `&namespace=${encodeURIComponent(q.namespace)}` : ''}${q.q ? `&q=${encodeURIComponent(q.q)}` : ''}${q.at ? `&at=${q.at}` : ''}${q.limit ? `&limit=${q.limit}` : ''}`, signal),
  entity: (id: string, at?: number, signal?: AbortSignal) =>
    get<EntityDetailResponse>(`/api/entity?id=${encodeURIComponent(id)}${at ? `&at=${at}` : ''}`, signal),
  entityLogCoverage: (id: string, signal?: AbortSignal) =>
    get<EntityLogCoverage>(`/api/entity/log-coverage?id=${encodeURIComponent(id)}`, signal),
  entityServices: (id: string, from: number, to: number, signal?: AbortSignal) =>
    get<EntityServicesResponse>(`/api/entity/services?id=${encodeURIComponent(id)}&from=${from}&to=${to}`, signal),
  entityMetrics: (id: string, from: number, to: number, signal?: AbortSignal) =>
    get<EntityMetricsResponse>(`/api/entity/metrics?id=${encodeURIComponent(id)}&from=${from}&to=${to}`, signal),
  // v0.10.139 — node/namespace giriş-span latency özeti (ham spans, terfi kolon).
  entityLatency: (id: string, from: number, to: number, signal?: AbortSignal) =>
    get<EntityLatencyResponse>(`/api/entity/latency?id=${encodeURIComponent(id)}&from=${from}&to=${to}`, signal),
  // v0.10.135 — pod konteyner durumları (Thanos KSM anlık; hata 200 + error).
  entityContainers: (id: string, signal?: AbortSignal) =>
    get<EntityContainersResponse>(`/api/entity/containers?id=${encodeURIComponent(id)}`, signal),
  servicePods: (service: string, cluster: string, from: number, to: number, signal?: AbortSignal) =>
    get<ServicePodsResponse>(`/api/services/${encodeURIComponent(service)}/pods?from=${from}&to=${to}${cluster ? `&cluster=${encodeURIComponent(cluster)}` : ''}`, signal),
  entitySync: () => get<EntitySyncResponse>(`/api/admin/entities/sync`),
  runEntitySync: () => request<{ ok: boolean; started: boolean }>(`/api/admin/entities/sync/run`, { method: 'POST' }),
  clusterNamespaces: (cluster: string) =>
    get<ClusterNamespacesResponse>(`/api/clusters/namespaces?cluster=${encodeURIComponent(cluster)}`),
  clusterNamespaceSearch: (q: string, signal?: AbortSignal) =>
    get<import('./types').ClusterNamespaceSearch>(`/api/clusters/namespace-search?${qs({ q })}`, signal),
  clusterDeployments: (cluster: string, namespace: string) =>
    get<ClusterDeploymentsResponse>(`/api/clusters/deployments?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}`),
  clusterAlerts: (cluster: string) =>
    get<ClusterAlertsResponse>(`/api/clusters/alerts?cluster=${encodeURIComponent(cluster)}`),
  // v0.9.1072 (Faz 3.2) — /shift vardiya özeti. w sunucu-rung'lu.
  shiftSummary: (w: string) =>
    get<import('./types').ShiftSummary>(`/api/shift?w=${encodeURIComponent(w)}`),
  // "Şu an" sayfası (internal/api/now_page.go). w sunucuda basamaklı.
  now: (w: string, signal?: AbortSignal) =>
    get<import('./types').NowPage>(`/api/now?w=${encodeURIComponent(w)}`, signal),
  serviceBlastRadius: (service: string, signal?: AbortSignal) =>
    get<import('./types').BlastRadius>(`/api/services/${encodeURIComponent(service)}/blast-radius`, signal),
  explainShift: (w: string) =>
    request<{ explanation: string; exchangeId?: string; window: string }>(
      `/api/copilot/explain-shift?w=${encodeURIComponent(w)}`, { method: 'POST' }),
  // v0.9.1080 (F3.3) — alert gürültüsü tek-atış anlatımı (admin).
  explainAlertNoise: () =>
    request<{ explanation: string; exchangeId?: string; window: string }>(
      '/api/copilot/explain-alert-noise?since=24h', { method: 'POST' }),
  // 2026-12-19 (S16, operatör kararı) — explainLogPatterns / explainLogs /
  // explainServiceLogs ve üç HTTP ucu kaldırıldı: tek "Logları açıkla" sohbet
  // turu (components/coremetry/logs/LogsExplainControl, Go chat_explain_logs.go).
  // Log Search 6.6 — cümle → KQL önerisi. Uç sorgu ÇALIŞTIRMAZ (ES isteği yok);
  // alan adları sayfanın zaten yüklediği listeden (≤80).
  logsNLQuery: (prompt: string, fields: readonly string[], signal?: AbortSignal) =>
    request<import('./types').LogsNLQueryResponse>('/api/copilot/logs-nl-query', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prompt, fields }),
      signal,
    }),

  clusterResourceTrend: (cluster: string, metric: 'cpu' | 'mem', byNode: boolean, fromNs: number, toNs: number, node?: string, nodeName?: string) =>
    get<ClusterResourceTrendResponse>(`/api/clusters/resource-trend?cluster=${encodeURIComponent(cluster)}` +
      `&metric=${metric}&byNode=${byNode ? 1 : 0}&from=${fromNs}&to=${toNs}${node ? `&node=${encodeURIComponent(node)}` : ''}${node && nodeName ? `&nodeName=${encodeURIComponent(nodeName)}` : ''}`),
  // v0.9.50 (handoff §8) — Service→Infra sekmesinin CPU/Mem grafiği.
  // v0.9.546 — netin/netout eklendi (operatör: JVM yokken CPU/Mem/Network
  // grafikleri). Sunucuda beyaz listeli: değer cache anahtarına giriyor.
  // maxDataPoints (v0.10.287) — istemci piksel bütçesi (lib/chartStep thanosMaxDataPoints).
  clusterDeployTrend: (cluster: string, ns: string, deploy: string, metric: 'cpu' | 'mem' | 'netin' | 'netout', byPod: boolean, fromNs: number, toNs: number, maxDataPoints?: number) =>
    get<ClusterDeployTrendResponse>(`/api/clusters/deploy-trend?cluster=${encodeURIComponent(cluster)}` +
      `&ns=${encodeURIComponent(ns)}&deploy=${encodeURIComponent(deploy)}` +
      `&metric=${metric}&byPod=${byPod ? 1 : 0}&from=${fromNs}&to=${toNs}` +
      (maxDataPoints ? `&maxDataPoints=${maxDataPoints}` : '')),
  // v0.9.534 — Service→Infra "Router / HAProxy": namespace'in route'larına
  // router gözünden trend (2xx/5xx oranı, backend gecikmesi).
  clusterHaproxyTrend: (cluster: string, ns: string, kind: '2xx' | '5xx' | 'latency', fromNs: number, toNs: number) =>
    get<import('./types').ClusterHaproxyTrendResponse>(`/api/clusters/haproxy-trend?cluster=${encodeURIComponent(cluster)}` +
      `&ns=${encodeURIComponent(ns)}&kind=${kind}&from=${fromNs}&to=${toNs}`),
  // v0.9.144 — Service→Infra JBoss/JVM JMX auto-discovery: servisin bir
  // cluster'da taşıdığı jvm_/jboss_ metrik adları.
  clusterJmxMetrics: (cluster: string, ns: string, deploy: string) =>
    get<ClusterJMXMetricsResponse>(`/api/clusters/jmx-metrics?cluster=${encodeURIComponent(cluster)}` +
      `&ns=${encodeURIComponent(ns)}&deploy=${encodeURIComponent(deploy)}`),
  // Keşfedilen bir JMX metriğinin trendi (metric = ham jvm_*/jboss_* ad).
  // pod dolu ise (Grafana $pod, v0.9.149) sorgu o tek pod'a daralır.
  // v0.10.2517 — filter: tek etiket süzgeci (runtimesig kaynağının tanımı, ör. area=heap).
  clusterJmxTrend: (cluster: string, ns: string, deploy: string, metric: string, byPod: boolean, fromNs: number, toNs: number, pod = '',
    filter?: { k: string; v: string }) =>
    get<ClusterJMXTrendResponse>(`/api/clusters/jmx-trend?cluster=${encodeURIComponent(cluster)}` +
      `&ns=${encodeURIComponent(ns)}&deploy=${encodeURIComponent(deploy)}` +
      `&metric=${encodeURIComponent(metric)}&byPod=${byPod ? 1 : 0}&from=${fromNs}&to=${toNs}` +
      (pod ? `&pod=${encodeURIComponent(pod)}` : '') +
      (filter?.k ? `&lk=${encodeURIComponent(filter.k)}&lv=${encodeURIComponent(filter.v)}` : '')),
  clusterNetworkTrend: (cluster: string, fromNs: number, toNs: number) =>
    get<ClusterNetworkTrendResponse>(`/api/clusters/network-trend?cluster=${encodeURIComponent(cluster)}` +
      `&from=${fromNs}&to=${toNs}`),
  // v0.10.2177 (Clusters S9) — namespace detayı: toplam trend + anlık özet
  // (istek / limit, son 24 sa restart, pod bekleme sebebi; S8).
  clusterNamespaceDetail: (cluster: string, namespace: string, fromNs: number, toNs: number) =>
    get<ClusterNamespaceDetailResponse>(`/api/clusters/namespaces/detail?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&from=${fromNs}&to=${toNs}`),
  clusterNamespacePodsTrend: (cluster: string, namespace: string, fromNs: number, toNs: number, maxDataPoints?: number) =>
    get<ClusterPodsTrendResponse>(`/api/clusters/namespaces/pods-trend?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&from=${fromNs}&to=${toNs}` +
      (maxDataPoints ? `&maxDataPoints=${maxDataPoints}` : '')),
  // podRe (v0.9.536, opsiyonel) — hedefli envanter: sunucu pod=~ ile
  // daraltır, topk(500) servisin kendi pod'ları içinde işler. Boş =
  // tüm cluster (/clusters sayfası, eski davranış).
  // namespace (v0.10.2192, opsiyonel) — namespace detayının kapsamlı
  // envanteri: faz / node / limit sorguları o namespace'e daralır
  // (cluster-geneli seri tavanı detayı "0/180 çalışıyor" bırakıyordu).
  // pod (opsiyonel) — TEK pod, tam adla: pod sayfası listeyi (ilk 500) okumaz.
  clusterPods: (cluster: string, podRe?: string, namespace?: string, pod?: string) =>
    get<ClusterPodsResponse>(`/api/clusters/pods?cluster=${encodeURIComponent(cluster)}` +
      (podRe ? `&podRe=${encodeURIComponent(podRe)}` : '') +
      (namespace ? `&namespace=${encodeURIComponent(namespace)}` : '') +
      (pod ? `&pod=${encodeURIComponent(pod)}` : '')),
  // v0.10.2195 — pod → trace kapsamı entity modelinden (pod kenarı / iş yükü servisi).
  // v0.10.2233 (Entity S3) — span k8s alanları → entity yolu (tek cluster çözümü sunucuda).
  entityPaths: (hints: import('./types').EntityPathHint[], at: number, workloads: boolean, signal?: AbortSignal) =>
    request<import('./types').EntityPathsResponse>('/api/entity/paths', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ hints, at, workloads }), signal,
    }),
  // v0.10.2232 (Entity S2) — servisin iş yükleri (kalıcı serves kenarı; yoksa pod'larının iş yükleri).
  serviceWorkloads: (service: string) =>
    get<import('./types').ServiceWorkloads>(`/api/services/${encodeURIComponent(service)}/workloads`),
  podTraceScope: (cluster: string, namespace: string, pod: string, deploy: string, toNs: number) =>
    get<import('./types').PodTraceScope>(`/api/pods/trace-scope?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}` +
      (deploy ? `&deploy=${encodeURIComponent(deploy)}` : '') + `&to=${toNs}`),
  // v0.10.2182 (Clusters S13) — restarts: restart dikey işaretleri (+1 range sorgu; yalnız restart>0).
  clusterPodDetail: (cluster: string, namespace: string, pod: string, fromNs: number, toNs: number, restarts = false) =>
    get<ClusterPodDetail>(`/api/clusters/pods/detail?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}&from=${fromNs}&to=${toNs}` +
      (restarts ? '&restarts=1' : '')),
  // v0.10.2696 — pod grafiklerinin ek katmanı; pods/detail'den ayrı istek (biri yavaşsa CPU / bellek beklemez).
  clusterPodResources: (cluster: string, namespace: string, pod: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<ClusterPodResources>(`/api/clusters/pods/resources?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}&from=${fromNs}&to=${toNs}`, signal),
  clusterPodThrottle: (cluster: string, namespace: string, pod: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<ClusterPodThrottle>(`/api/clusters/pods/throttle?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}&from=${fromNs}&to=${toNs}`, signal),
  // Bellek cümlesi: sabit son 6 saat, sayfanın aralığı gitmez.
  clusterPodMemoryTrend: (cluster: string, namespace: string, pod: string, signal?: AbortSignal) =>
    get<import('./types').ClusterPodMemoryTrend>(`/api/clusters/pods/memory-trend?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}`, signal),
  clusterPodSiblingsMemory: (cluster: string, namespace: string, pod: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').ClusterPodSiblingsMemory>(`/api/clusters/pods/siblings-memory?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}&from=${fromNs}&to=${toNs}`, signal),
  clusterPodNetwork: (cluster: string, namespace: string, pod: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').ClusterPodNetwork>(`/api/clusters/pods/network?cluster=${encodeURIComponent(cluster)}` +
      `&namespace=${encodeURIComponent(namespace)}&pod=${encodeURIComponent(pod)}&from=${fromNs}&to=${toNs}`, signal),
  podEvents: (entity: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./types').PodEventsResponse>(`/api/clusters/pods/events?entity=${encodeURIComponent(entity)}&from=${fromNs}&to=${toNs}`, signal),
  // UI-managed logstore backend (v0.8.232, admin). Test builds +
  // pings a candidate config WITHOUT touching the live backend —
  // the response carries the real ES error for the operator.
  getLogstoreSettings: () => get<ESLogstoreSnapshot>(`/api/settings/logstore`),
  putLogstoreSettings: (s: ESLogstoreInput) =>
    request<ESLogstoreSnapshot>(`/api/settings/logstore`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  testLogstoreSettings: (s: ESLogstoreInput) =>
    request<{ ok: boolean; error?: string }>(`/api/settings/logstore/test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  // External Kibana deep-link (v0.5.236). GET is open to every
  // signed-in user so the Logs page can render the link; PUT
  // is admin-only.
  getKibanaSettings: (signal?: AbortSignal) => get<KibanaSettings>(`/api/settings/kibana`, signal),
  putKibanaSettings: (s: KibanaSettings) =>
    request<KibanaSettings>(`/api/settings/kibana`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),

  // Config export / import — admin-only. Export streams a JSON
  // file (Content-Disposition: attachment). We fetch as blob so
  // the browser saves it with the server-supplied filename, and
  // so the auth cookie / 401 redirect flow stays consistent with
  // every other admin endpoint.
  exportConfig: async (): Promise<void> => {
    const r = await fetch(API_BASE + `/api/admin/config/export`, { credentials: 'include' });
    if (r.status === 401) { onUnauthorized?.(); throw new UnauthorizedError(); }
    if (!r.ok) throw new Error(`HTTP ${r.status}: ${requestErrorBody('/api/admin/config/export', await r.text())}`);
    const blob = await r.blob();
    // Server sends a dated filename via Content-Disposition; the
    // browser fetch API surfaces the header so we honour it.
    let fname = 'coremetry-config.json';
    const dispo = r.headers.get('content-disposition') ?? '';
    const m = /filename="([^"]+)"/.exec(dispo);
    if (m) fname = m[1];
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url; a.download = fname;
    document.body.appendChild(a); a.click();
    setTimeout(() => { URL.revokeObjectURL(url); a.remove(); }, 0);
  },
  importConfig: (file: File, mode: 'merge' | 'replace'): Promise<{
    mode: string; tables: Record<string, number>; rows: number;
    skippedUnknown?: string[];
  }> =>
    request(`/api/admin/config/import?mode=${mode}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: file,
    }),
  // v0.5.396 — dry-run preview before triggering import. Same
  // file payload, read-only on the server; returns per-table
  // {willAdd, willOverwrite, unchanged, onlyInDB} so the
  // operator can confirm scope before replaying anything.
  diffConfig: (file: File): Promise<{
    format: string; version: number;
    exportedAt: string; coremetryVersion?: string;
    tables: Record<string, {
      willAdd: string[];
      willOverwrite: string[];
      unchanged: number;
      onlyInDB: number;
    }>;
  }> =>
    request(`/api/admin/config/diff`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: file,
    }),

  // Runtime settings: LDAP / AD enterprise auth
  getLDAPSettings: () => get<LDAPConfig>(`/api/settings/ldap`),
  putLDAPSettings: (c: LDAPConfig) =>
    request<LDAPConfig>(`/api/settings/ldap`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  testLDAPConnection: (draft?: LDAPConfig) =>
    request<{ ok: boolean; error?: string }>(`/api/settings/ldap/test`, {
      method: 'POST',
      headers: draft ? { 'Content-Type': 'application/json' } : undefined,
      body: draft ? JSON.stringify(draft) : undefined,
    }),

  // OIDC / SSO (v0.10.1067, admin). GET secret taşımaz (clientSecretStored);
  // PUT'ta boş clientSecret kayıtlıyı korur; test yalnız keşif koşar, yazmaz
  // ve başarısız keşfi 200 + {ok:false, error} döner.
  getOidcSettings: () => get<OidcSettingsSnapshot>(`/api/settings/oidc`),
  putOidcSettings: (s: OidcSettingsInput) =>
    request<OidcSettingsSnapshot>(`/api/settings/oidc`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  testOidcSettings: (s: OidcSettingsInput) =>
    request<OidcTestResult>(`/api/settings/oidc/test`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  searchLDAPUsers: (q: string, limit = 25) =>
    get<{ users: LDAPDirectoryUser[] | null }>(`/api/settings/ldap/search?q=${encodeURIComponent(q)}&limit=${limit}`),
  // v0.8.527 — AD grup senkron: durum özeti (in-memory snapshot; cache'siz),
  // şimdi-senkronla (admin+audit), dry-run önizleme (CH'ye yazmaz).
  getLdapGroupSync: () =>
    get<import('./types').LDAPGroupSyncSummary>(`/api/admin/ldap/groupsync`),
  syncLdapGroupsNow: () =>
    request<import('./types').LDAPGroupSyncSummary>(`/api/admin/ldap/groupsync/sync`, { method: 'POST' }),
  previewLdapGroupSync: () =>
    get<import('./types').LDAPGroupSyncPreview>(`/api/admin/ldap/groupsync/preview`),
  provisionLDAPUser: (email: string, role: Role) =>
    request<AuthUser>(`/api/users/from-ldap`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, role }),
    }),

  // Public trace snapshot — Grafana-style "share publicly" link.
  // POST mints a token; the GET form is on the public page (no
  // auth) so we don't need a client method for the read side.
  shareTrace: (id: string, ttlHours = 24) =>
    request<{ token: string; url: string; expiresAt: number }>(
      `/api/traces/${id}/share?ttlHours=${ttlHours}`,
      { method: 'POST' }),
  listTraceShares: (id: string, signal?: AbortSignal) =>
    get<Array<{ token: string; traceId: string; createdBy: string; createdAt: number; expiresAt: number }> | null>(
      `/api/traces/${id}/shares`, signal),
  revokeTraceShare: (token: string) =>
    request<{ status: string }>(`/api/traces/share/${token}`, { method: 'DELETE' }),

  // AI Copilot
  // v0.9.1037 — `model` YALNIZ Copilot aktifken gelir (backend:
  // copilot.ActiveModel) ve uç kimlik ister, yani anonim /public/*
  // yüzeyleri bu alanı hiç göremez. baseUrl/apiKey burada YOK ve
  // olmayacak — o yüzey admin'e özel getAISettings.
  copilotConfig:         () => get<{ enabled: boolean; model?: string; wiki?: boolean; profiles?: import('./types').CopilotProfileOption[]; defaultProfile?: string; codeRead?: import('./types').CopilotCodeRead }>(`/api/copilot/config`),
  // v0.10.1138 — composer `@team:` tamamlaması (sunucu araması, ≤20).
  // v0.10.1738 — CoSRE v2 rota incelemesi grafikleri (VM varsa VM, yoksa route MV).
  cosreRouteRED: (params: { service: string; route: string; method?: string; env?: string; from: number; to: number }, signal?: AbortSignal) =>
    get<CosreRouteRED>(`/api/cosre/v2/route-red?${qs(params)}`, signal),
  copilotScopeNames:     (kind: 'team', q: string) =>
    get<CopilotScopeNames>(`/api/copilot/scope-names?kind=${kind}&q=${encodeURIComponent(q)}`),
  // v0.10.702 — boş sohbetin veri çipleri (takımın en kötü servisi + yolu).
  // v0.10.1382 — gruplu seçenekler + env (yalnız P1'e uygulanır). `?` eksikti:
  // qs önek koymaz, URL "/api/copilot/startersrange_s=…" oluyordu.
  // v0.10.1390 — range_s kalktı (pencere yalnız kaldırılan servis/operasyon
  // gruplarının girdisiydi; sunucu anahtarı v3).
  copilotStarters:       (env?: string, signal?: AbortSignal) =>
    get<CopilotStartersResponse>(`/api/copilot/starters?${qs({ env })}`, signal),
  // v0.10.1390 — CoSRE başlangıç kartının operasyon arama kutusu (sunucu
  // araması, ≤50; q < 2 karakterse sunucu CH'ye gitmez). Kaynak sohbet
  // ön-getirmesinin kataloğu (span + Oracle operasyon kodları).
  copilotOperationSearch: (q: string, limit = 20) =>
    get<{ names: string[]; total: number }>(`/api/copilot/operation-search?${qs({ q, limit })}`),
  // v0.6.53 — agentic chatbot stream. POST + SSE (EventSource is
  // GET-only, so we read the fetch body stream and parse SSE frames
  // by hand). onEvent fires per `event:`/`data:` frame; the promise
  // resolves when the stream closes (the `done` event) or rejects on
  // transport error. abort via the AbortSignal.
  // ── API tokens (v0.8.444) — servis kimlikleri ───────────────────────────
  listAPITokens: () => get<{ tokens: import('./types').APIToken[] }>('/api/admin/api-tokens'),
  createAPIToken: (name: string, role: string) =>
    request<{ token: string; record: import('./types').APIToken }>('/api/admin/api-tokens', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, role }),
    }),
  revokeAPIToken: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/api-tokens/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // ── Kapsama haritası dilim 1 — Clusters → Kapsama ─────────────────────
  coverageSummary: (p: import('./types').CoverageSummaryQuery, signal?: AbortSignal) =>
    get<import('./types').CoverageSummary>(`/api/coverage/summary?${qs(p)}`, signal),
  coverageWorkloads: (p: import('./types').CoverageWorkloadQuery, signal?: AbortSignal, refresh = false) =>
    get<import('./types').CoverageWorkloadPage>(`/api/coverage/workloads?${qs({ ...p, ...(refresh ? { refresh: 1 } : {}) })}`, signal),

  // ── OpAMP ajanları (dilim 1d) — Settings → Agents ──────────────────────
  opampAgents: (p: import('./types').OpampAgentQuery, signal?: AbortSignal) =>
    get<import('./types').OpampAgentList>(`/api/opamp/agents?${qs(p)}`, signal),
  opampAgent: (id: string, signal?: AbortSignal) =>
    get<import('./types').OpampAgentDetail>(`/api/opamp/agents/${encodeURIComponent(id)}`, signal),
  listOpampTokens: () => get<{ tokens: import('./types').OpampToken[]; ready: boolean }>('/api/admin/opamp/tokens'),
  createOpampToken: (b: { name: string; scopeEnv: string; scopeFleet: string; expiresDays: number }) =>
    request<{ token: string; record: import('./types').OpampToken }>('/api/admin/opamp/tokens', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(b),
    }),
  // Sunucu ekle: paket POST yanıtı dosya olarak kaydedilir; token yalnız ZIP'in içinde.
  opampInstall: (signal?: AbortSignal) => get<import('./types').OpampInstall>('/api/admin/opamp/install', signal),
  putOpampInstall: (b: import('./types').OpampInstallInput) =>
    request<{ settings: import('./types').OpampInstallSettings }>('/api/admin/opamp/install', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b),
    }),
  downloadOpampPackage: async (b: { env: string; fleet: string; days: number }): Promise<{ id: string; fileName: string }> => {
    const out = { id: '', fileName: '' };
    await downloadFile('/api/admin/opamp/packages', 'coremetry-agent.zip',
      (h, fileName) => { out.id = h.get('X-Coremetry-Package') ?? ''; out.fileName = fileName; },
      { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) });
    return out;
  },
  revokeOpampPackage: (id: string) =>
    request<{ ok: boolean }>(`/api/admin/opamp/packages/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  // Remote config (dilim 2a). Yazmalar admin; prod'a ulaşan yayın ikinci onay bekler.
  opampConfigs: (signal?: AbortSignal) => get<{ layers: import('./types').OpampLayer[]; ready: boolean }>('/api/opamp/configs', signal),
  opampConfig: (id: string, signal?: AbortSignal) =>
    get<import('./types').OpampLayerDetail>(`/api/opamp/configs/${encodeURIComponent(id)}`, signal),
  previewOpampConfig: (b: import('./types').OpampConfigForm) =>
    postOpamp<{ impact: import('./types').OpampImpact; body: string; fileKey: string }>('configs/preview', b),
  createOpampConfig: (b: import('./types').OpampConfigForm) => postOpamp<import('./types').OpampConfigResult>('configs', b),
  reviseOpampConfig: (id: string, b: Pick<import('./types').OpampConfigForm, 'intent' | 'comment' | 'expectedRevision' | 'remove'>) =>
    postOpamp<import('./types').OpampConfigResult>(`configs/${encodeURIComponent(id)}/revisions`, b),
  rollbackOpampConfig: (id: string, b: { expectedRevision: number; toRevision: number; comment: string }) =>
    postOpamp<import('./types').OpampConfigResult>(`configs/${encodeURIComponent(id)}/rollback`, b),
  reviewOpampConfig: (id: string) => postOpamp<import('./types').OpampLayerReview>(`configs/${encodeURIComponent(id)}/approval`, {}),
  approveOpampConfig: (id: string, token: string) =>
    postOpamp<import('./types').OpampConfigResult>(`configs/${encodeURIComponent(id)}/approve`, { token }),
  rejectOpampConfig: (id: string) => postOpamp<import('./types').OpampConfigResult>(`configs/${encodeURIComponent(id)}/reject`, {}),
  switchOpampAgent: (uid: string, agent: import('./types').OpampOnOff) =>
    postOpamp<import('./types').OpampConfigResult>(`agents/${encodeURIComponent(uid)}/switch`, { agent }),
  revokeOpampToken: (id: string) =>
    request<{ ok: boolean; published: boolean }>(`/api/admin/opamp/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // ── RAG (v0.8.438) — doküman soru-cevap yönetimi ────────────────────────
  getRagConfig: () => get<import('./types').RagConfigView>('/api/rag/config'),
  putRagConfig: (c: { endpoint: string; model: string; enabled: boolean; topK?: number; apiKey?: string; insecureSkipVerify?: boolean;
    sources?: { url: string; authHeader?: string }[] }) =>
    request<import('./types').RagConfigView>('/api/rag/config', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  listRagDocuments: () =>
    get<{ documents: import('./types').RagDocument[]; ready: boolean; pending?: import('./types').RagPendingDoc[] }>('/api/rag/documents'),
  uploadRagDocument: (file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<{ docId: string; chunks: number; status?: 'indexing' }>('/api/rag/documents', {
      method: 'POST', body: fd,
    });
  },
  // uploadRagText — yapıştırılan metni doküman olarak ekler (backend'in
  // JSON {name,text} yolu; readRAGUpload). OneNote/wiki gibi tarayıcıdan
  // kopyalanan içerik için — dosya/token/connector gerekmez (v0.9.176).
  uploadRagText: (name: string, text: string) =>
    request<{ docId: string; chunks: number; status?: 'indexing' }>('/api/rag/documents', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ name, text }),
    }),
  // v0.10.1122 — Azure DevOps wiki bilgisi: ayar + durum + "Şimdi senkronize et"
  // (admin; lider pod ≤15 sn içinde koşar).
  getWikiConfig: () => get<import('./types').WikiConfigView>('/api/wiki/config'),
  putWikiConfig: (c: import('./types').WikiConfig) =>
    request<import('./types').WikiConfigView>('/api/wiki/config', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c),
    }),
  getWikiStatus: () => get<import('./types').WikiSyncStatus>('/api/wiki/status'),
  syncWiki: () =>
    request<{ queued: boolean; status: import('./types').WikiSyncStatus }>('/api/wiki/sync', { method: 'POST' }),
  // v0.10.1124 — "Aramayı test et" (yönetici) + indeksteki sayfalar (sunucu-sayfalı).
  testWikiSearch: (query: string) =>
    request<import('./types').WikiTestSearchResult>('/api/wiki/test-search', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ query }),
    }),
  purgeWikiIndex: () =>
    request<{ purged: boolean; status: import('./types').WikiSyncStatus }>('/api/wiki/purge', { method: 'POST' }),
  getWikiPages: (q: string, offset: number, limit: number) =>
    get<import('./types').WikiPagesPage>(
      `/api/wiki/pages?q=${encodeURIComponent(q)}&offset=${offset}&limit=${limit}`),
  syncRagSources: () =>
    request<{ sources: number; pages: number; indexed: number; skipped: number; pruned: number; errors?: string[] }>(
      '/api/rag/sync', { method: 'POST' }),
  // v0.9.1195 (Faz 5.2) — KB terfi kuyruğu. Terfi içeriği LİSTEDEN değil
  // sunucuda ai_calls'tan okunur; buradan yalnız kimlik gider.
  listKBCandidates: (rangeS?: number) =>
    get<{ rows: import('./types').KBCandidate[]; rangeS: number }>(
      `/api/rag/candidates${rangeS ? `?rangeS=${rangeS}` : ''}`),
  curateKBCandidate: (exchangeId: string) =>
    request<{ docId: string; chunks: number }>('/api/rag/curate', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ exchangeId }),
    }),
  deleteRagDocument: (id: string) =>
    request<{ ok: boolean }>(`/api/rag/documents/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // v0.10.36 — K8s bağlam kapsama kartı (entity katmanı Faz 0). rangeS
  // sunucuda BASAMAĞA oturuyor; serbest değer cache anahtarını patlatır.
  // v0.10.41 — pod envanteri (K8s entity Faz 1, okuma yarısı).
  k8sPods: (rangeS?: number, limit?: number) =>
    request<import('./types').PodInventory>(
      `/api/k8s/pods?${qs({ rangeS, limit })}`),

  k8sCoverage: (rangeS?: number, limit?: number) =>
    request<import('./types').K8sCoverage>(
      `/api/k8s/coverage?${qs({ rangeS, limit })}`),

  copilotChat: async (
    messages: import('./types').ChatMessage[],
    onEvent: (e: import('./types').ChatStreamEvent) => void,
    signal?: AbortSignal,
    // v0.9.164 — context-awareness: bulunulan sayfanın servisi; mesaj servis
    // adı taşımıyorsa guided router bunu varsayılan alır.
    contextService?: string,
    // v0.9.184 — seçili operasyon (?op=); "bu operasyonun durumu" RED'i o
    // span-name'e daraltır (guided operation fallback).
    contextOperation?: string,
    // v0.9.479 — AI çekmecesindeki açıklamanın metni (+ kanıt id'leri).
    // Sunucu bunu narration bloğuna katar ve özneye oturmayan guided
    // rotayı bastırır; ALAN YOKKEN her yol bayt-bayt eski davranışta
    // (internal/api/copilot_drawer.go). Operatör raporu: çekmeceden
    // açılan sohbet ekrandaki exception'ı bilmiyordu.
    contextExplain?: string,
    // v0.9.482 — çekmecenin ÖZNESİ (`?ai=` kodeği: "trace:<id>",
    // "span:<trace>:<span>", "exception:<fp>"). Sunucu bundan ilgili
    // explain'in HAM KANITINI yeniden kurar (trace span'leri + ilişkili
    // loglar) ve anlatıma katar. Operatör raporu: açıklamanın metni
    // takiplere yetmiyordu — "logda ne yazıyor" kör cevaplanıyordu.
    contextSubject?: string,
    // v0.9.529 — EKRANDAKİ zaman aralığı (saniye). Soru açık bir pencere
    // TAŞIMIYORSA sunucu sabit 30dk yerine bunu kullanır: operatör 6
    // saatlik pencereye bakarken "hata oranı ne" diye sorunca cevap
    // baktığı pencereye ait olur. Açık pencere taşıyan soru ("son 24
    // saatte…") bunu EZER — soru her zaman ekrandan güçlüdür.
    contextRangeS?: number,
    // v0.9.537 — EKRANDAKİ trace ID'si (/trace?id=). Mesajda açık
    // 32-hex varsa sunucu onu tercih eder; bu yalnız ID'siz "bu trace
    // neden yavaş" şekilleri için.
    contextTrace?: string,
    // v0.9.1259 — Topbar'daki global env seçimi. Soru açık env adı
    // taşımıyorsa guided router bunu varsayılan alır (rangeS aynası).
    contextEnv?: string,
    // v0.10.33 — MUTLAK pencerenin BİTİŞ anı (ms). Yalnız operatör
    // custom/zoom aralık seçtiğinde gönderiliyor; göreli aralıkta BOŞ
    // kalır ve sunucu şimdiye çapalar. Sabitlemek uzun bir soruşturmada
    // cevabı DONDURURDU ("şimdi nasıl" sorusu hâlâ eski pencereyi
    // gösterirdi). Pre-fix: dün gece 03:00-04:00'a zoom yapıp soru
    // sorunca sohbet aynı UZUNLUKTA ama BUGÜNKÜ pencereyi cevaplıyordu.
    contextToMs?: number,
    contextProfile?: string, // v0.10.183 — istek başına model profili (çoklu model dilim C)
    // v0.10.478 (Faz 4) — konuşma kimliği: sunucu bağlam state'i buna bağlı.
    contextConversation?: string,
    // v0.10.539 (Faz 3.2) — sayfa bağlamı (lib/pageContext) + sabitlenmiş bağlam.
    contextPage?: import('./types').PageContext,
    contextPinnedPage?: import('./types').PageContext,
    // v0.10.1134 — önceki asistan turunun wiki kaynak href'leri (takip sorusu
    // önceki sayfayı yeniden okur; components/ai/chatWikiRefs.ts).
    contextWikiRefs?: string[],
    // v0.10.1138 — composer'ın yapısal @-kapsamı ve /komutu (chat_scope.go).
    // Yokken gövde bayt bayt eski.
    contextScope?: import('./types').ChatScope,
    contextCommand?: import('./types').ChatCommand,
    // v0.10.1150 — composer'ın "Derin düşün" anahtarı (internal/api/chat_deep.go).
    // Kapalıyken anahtar gövdede HİÇ yok (bayt bayt eski).
    contextDeep?: boolean,
    // CoSRE öğrenme Faz 1 — yeniden dene / üret / düzenle beyanı (örtük sinyal).
    contextAttempt?: import('./types').ChatAttempt,
    // v0.10.1400 — yapısal açıklama niyeti (trace / exception ✨ sohbet içinde;
    // internal/api/chat_explain_turn.go). Yokken gövde bayt bayt eski.
    contextExplainAsk?: import('./types').ChatExplainAsk,
    // v0.10.1461 — composer'ın "Kod" hapı (internal/api/chat_code_turn.go):
    // bağımsız sohbette kod turu. Kapalıyken anahtar gövdede HİÇ yok (bayt bayt eski).
    contextCode?: boolean,
    // v0.10.1465 — konuşma kod okunmuş (kilitli): sunucuya ipucu, yalnız sıkılaştırır
    // (internal/api/chat_code_sticky.go). Kilitsizken anahtar gövdede HİÇ yok.
    contextCodeLocked?: boolean,
    // v0.10.2466 — "daha uzun bekle" çipinin evet'i (internal/api/chat_long_wait.go).
    contextLongWait?: boolean,
    // v0.10.2480 (E) — Problem penceresi çipi açık (internal/api/chat_problem_scope.go).
    contextProblemWindow?: boolean,
  ): Promise<void> => {
    // v0.10.1648 — gövde lib/copilotChatContext'ten (v2 aynı kurucuyu kullanır; bayt bayt aynı).
    const context = buildCopilotChatContext({
      service: contextService, operation: contextOperation, explain: contextExplain, subject: contextSubject,
      rangeS: contextRangeS, trace: contextTrace, env: contextEnv, toMs: contextToMs, profile: contextProfile,
      conversation: contextConversation, page: contextPage, pinnedPage: contextPinnedPage, wikiRefs: contextWikiRefs,
      scope: contextScope, command: contextCommand, deep: contextDeep, attempt: contextAttempt,
      explainAsk: contextExplainAsk, code: contextCode, codeLocked: contextCodeLocked,
      longWait: contextLongWait, problemWindow: contextProblemWindow,
    });
    const r = await fetch(API_BASE + '/api/copilot/chat', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(context ? { messages, context } : { messages }),
      signal,
    });
    if (!r.ok || !r.body) {
      // v0.10.1138 — profil kapısı (400 profile_unknown / 403 profile_forbidden)
      // gövdede `code` taşır; useChatThread seçimi varsayılana döndürür.
      let code: string | undefined;
      try { code = ((await r.json()) as { code?: string } | null)?.code; } catch { /* gövde JSON değil */ }
      throw new ChatRequestError(`chat failed: ${r.status}`, r.status, code);
    }
    // v0.9.1127 — çerçeve ayrıştırma lib/sse.ts'e taşındı; akan ✨ Explain
    // AYNI okuyucuyu kullanıyor. Davranış birebir (tampon + boş-satır
    // sınırı + bozuk çerçeveyi atlama), yalnız yazılış tek.
    await readSSE<import('./types').ChatStreamEvent>(r.body, onEvent);
  },
  // v0.10.1407 (Tek CoSRE adım 4) — ✨ Explain uçlarının istemci yöntemleri
  // (copilotExplainTrace/Span/Problem/Exception/Incident/Anomaly/Log/
  // ServiceHealth/Charts/LogSpike, copilotRunbook) SİLİNDİ: son çağıranları
  // (CopilotExplain, ServiceChartsExplainBody, LogSpikeExplainBody) çekmecenin
  // özne kipiyle gitti; her ✨ artık CoSRE sohbetinin bir turu (copilotChat +
  // context.explainAsk). HTTP uçları sunucuda kalır (ortak kurucular, evalset,
  // make audit yüzeyi).
  // v0.9.1130 (AI Faz 2.2) — gömülü insight kartı.
  //
  // GET, POST DEĞİL: uç yalnız OKUYOR (deterministik projeksiyon +
  // opsiyonel anlatı) ve kendi namespace'inde yaşıyor (/api/insight/…);
  // /api/copilot/ altındaki "her şey LLM ister" kuralı istisnasız kalsın
  // diye — gerekçe internal/api/insight.go dosya başında.
  //
  // Kanca VERİLMEZSE buffered gövde (tek JSON, prose dahil); verilirse
  // `?stream=1` ve sinyaller İLK çerçevede. Uç başına kip dalı yok.
  //
  // v0.9.1137 (Faz 2.4) — `windowSec` opsiyonel pencere. YALNIZ pencereye
  // bağlı türler geçiriyor: `slow-query` sayfanın aralığını taşımalı (p95 /
  // çağrı sayısı pencere-kapsamlı). `log-pattern` BİLEREK geçirmiyor —
  // satırların geldiği uç (/api/anomalies/log-patterns) param'sız, yani
  // 5dk varsayılanıyla koşuyor; kart başka bir pencere isterse satırda ve
  // kartta FARKLI sayılar görünür. Sunucu değeri rung'lar/kelepçeler.
  insight: async (
    kind: InsightKind, id: string,
    opts?: InsightStreamOpts & { windowSec?: number },
  ): Promise<InsightResponse> => {
    let path = `/api/insight/${encodeURIComponent(kind)}/${encodeURIComponent(id)}`;
    if (opts?.windowSec && opts.windowSec > 0) {
      path += `?window=${Math.round(opts.windowSec)}s`;
    }
    // v0.10.745 — GET ucu gövde taşımaz: dilim çifti sorgu dizesinde
    // (kartın anlatısı da aynı kanıttan üretilir, damgalar yerel olmalı).
    path = withTzQuery(path);
    if (!opts?.onSignals && !opts?.onDelta) {
      // Kancasız yol da insightFrame'den GEÇER: iki kipin biri normalize
      // edip öteki etmezse `signals: null` taşıyan bir gövde yalnız
      // buffered çağıranı çökertir — sessiz, kipe bağlı bir hata sınıfı.
      return insightFrame((await get<Record<string, unknown>>(path, opts?.signal)) ?? {});
    }
    return insightStream(path, opts);
  },
  // v0.9.1198 (Faz 5.5) — probleme bağlı koşudan runbook güncelleme
  // önerisi; id = execution. Öneri saklanmaz, uygulamak operatörün
  // runbook düzenlemesi.
  runbookUpdateSuggestion: (execId: string, opts?: ExplainStreamOpts) =>
    explainCall<import('./types').ExplainAnswerBase & { runbookId: string; problemId: string }>(
      `/api/copilot/runbook-update/${encodeURIComponent(execId)}`, { method: 'POST' }, opts),
  // v0.10.1015 — Problems sekmesinde öğretme (imza → gerçek / problem değil).
  problemVerdicts: () =>
    get<import('./types').ProblemVerdictsResponse>(`/api/problem-verdicts`),
  putProblemVerdict: (body: import('./types').ProblemVerdictInput) =>
    request<import('./types').ProblemVerdictsResponse>(`/api/problem-verdicts`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // v0.10.1016 — "problem değil" bildirimi de sustursun mu (yalnız admin).
  // v0.10.1533 (Problem standardı R5) — bildirim politikası (admin).
  notifyPolicy: () => get<import('./types').NotifyPolicy>('/api/admin/notify-policy'),
  putNotifyPolicy: (body: Partial<import('./types').NotifyPolicy>) =>
    request<import('./types').NotifyPolicy>('/api/admin/notify-policy', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  notifyPolicyReplay: (days: number, signal?: AbortSignal) =>
    get<import('./types').NotifyReplayReport>(`/api/admin/notify-policy/replay?days=${days}`, signal),
  notifyDigest: () => get<{ items: import('./types').NotifyDigestItem[]; lastSlot: string }>('/api/admin/notify-digest'),
  // v0.10.2579 — SLO'suz servisler için varsayılan SLO (yalnız replay gölgesi, admin).
  sloDefault: () => get<import('./types').SLODefaultSetting>('/api/admin/slo-default'),
  putSLODefault: (body: Partial<import('./types').SLODefaultSetting>) =>
    request<import('./types').SLODefaultSetting>('/api/admin/slo-default', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    }),
  // v0.10.2473 — servisler arası Problem birleştirmesinin görünüm kipi (admin).
  problemGraphMerge: () => get<import('./types').ProblemGraphMergeSetting>('/api/admin/problem-graph-merge'),
  putProblemGraphMerge: (mode: import('./types').ProblemGraphMergeSetting['mode']) =>
    request<import('./types').ProblemGraphMergeSetting>('/api/admin/problem-graph-merge', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ mode }),
    }),
  putProblemVerdictPolicy: (muteNotifications: boolean) =>
    request<import('./types').ProblemVerdictsResponse>(`/api/problem-verdicts/policy`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ muteNotifications }),
    }),
  // v0.10.1777 — Inbox toplu kapat (editor+) / kalıcı sil (admin).
  resolveProblemsBulk: (b: { ids: string[]; fingerprints: string[] }) =>
    request<{ resolvedProblems: number; resolvedExceptions: number }>(`/api/problems/resolve`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b),
    }),
  deleteProblemsBulk: (b: { ids: string[]; fingerprints: string[] }) =>
    request<{ deletedProblems: number; deletedExceptions: number }>(`/api/problems/delete`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b),
    }),
  acknowledgeProblems: (ids: string[]) =>
    request<{ acknowledged: number }>(`/api/problems/acknowledge`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ids }),
    }),
  // Manual claim / reassign — empty string clears the assignee
  // (back to unassigned). Server audits each call.
  // Unified triage inbox (v0.5.211). Merges Problems +
  // Exception groups + Anomaly events server-side with a
  // common priority blend; returns at most `limit` items.
  // v0.10.2692 — listelerin CSV'si (internal/api/triage_export.go): ekrandaki süzgeçler,
  // sayfalama yok. true = sunucu tavanı aşıldı, dosya eksik.
  exportInboxCSV: (params: object) => downloadTriageCSV('/api/inbox/export.csv', params),
  exportExceptionGroupsCSV: (params: object) => downloadTriageCSV('/api/exception-groups/export.csv', params),
  // Süzgeçsiz 30 günlük paket (ZIP; admin). Akışlı: bağlantıyla iner, belleğe alınmaz.
  exportTriageBundle: (): void => {
    const a = document.createElement('a');
    a.href = `${API_BASE}/api/triage/export.zip`; a.download = '';
    document.body.appendChild(a); a.click(); a.remove();
  },
  inbox: (params: {
    // v0.9.254 — 'ignored' pivotu: susturulmuş exception grupları.
    // v0.10.2476 — 'closed' (Kapanan): pencerede kapanmış Problem'ler.
    status?: 'open' | 'chronic' | 'closed' | 'ignored' | 'all'; service?: string;
    // v0.9.251 — free-text triage search (service + title + source).
    // `service` stays the narrower service-only filter for older
    // shared links; the page's search box drives this.
    q?: string;
    ownerTeam?: string; sreTeam?: string;
    // v0.9.1246 — ?team=: owner VEYA SRE eşleşmesi (birleşim), sunucuda
    // servicesForUserTeam ile çözülür ve cache anahtarına KATLANMIŞ
    // hâliyle girer ("sy" ile "SY" tek girdi).
    team?: string;
    env?: string; // v0.8.387 — service-scoped, same semantics as /api/problems
    limit?: number;
    // v0.9.319 — server-side sort. Ranking happens over the whole candidate
    // set BEFORE the cap, so the sort decides which rows come back, not just
    // their order; it is part of the cache key server-side for that reason.
    sort?: string; dir?: 'asc' | 'desc';
    // v0.9.320 — occurrence floor; 0 means "show all" and is sent explicitly.
    minOcc?: number;
    // v0.9.330 — server-side facets (csv). Applied before the cap.
    kind?: string; prio?: string;
    // v0.9.525 — first-seen penceresi (2h/24h/7d); boş = hepsi.
    since?: string;
    old?: '1'; // yeni motor devredeyken eski motorun satırlarını da getir
    // v0.9.1342 — ÖZNE ŞERİDİ ('service' varsayılan | 'db'). `kind` ile
    // KARIŞTIRILMAZ: kind satırın KAYNAĞI (problem/exception/anomaly),
    // subject satırın NEYİ anlattığı (servis mi, db örneği mi). İkisi de
    // string olduğu için TypeScript çakışmayı yakalayamaz — tek koruma
    // ayrı ad (v0.9.1339 dersi).
    subject?: import('./types').SubjectLane;
  } = {}) =>
    // v0.9.221 — was a bare array; the page had no way to tell a full queue
    // from the top slice of a truncated one.
    get<{
      items: import('./types').InboxItem[];
      total: number; limit: number; truncated: boolean; scanCapped?: boolean;
      minOcc?: number; hiddenByMinOcc?: number;
      counts?: Record<string, number>;
      oldestFirstSeen?: number; // v0.10.2122 — counts kümesinin en eski başlangıcı (ns)
      // v0.9.1342 — db şeridindeki toplam. `counts`tan AYRI alan: orası
      // kind/prio evreni, bu özne evreni.
      dbSubjectCount?: number;
      // v0.10.1017 — dış kaynak şeridindeki toplam (Oracle / Influx özneleri).
      externalSubjectCount?: number;
      // Yeni motor devrede mi ve gizlenen eski satır sayısı (-1 = sayılmadı).
      engineOn?: boolean; engineOldHidden?: number;
      chronicCount?: number; chronicOn?: boolean; // Kronik görünümünün satır sayısı; kural açık mı
      subject?: import('./types').SubjectLane;
    } | null>(`/api/inbox?${qs(params)}`),
  // v0.8.288 — the single triage badge total (not-resolved problems + open
  // exception groups + active anomalies). COUNT-only, 10s server cache.
  // v0.9.219 — env-scoped like every other triage read; without it the badge
  // counted all environments while the page it links to showed one.
  // v0.10.1086 — `count` = varsayılan listenin satır sayısı (InboxCountResponse).
  inboxCount: (env?: string) =>
    get<import('./types').InboxCountResponse>(
      `/api/inbox/count${env ? `?env=${encodeURIComponent(env)}` : ''}`),
  setProblemAssignee: (id: string, assignee: string) =>
    request<{ id: string; assignee: string }>(`/api/problems/${encodeURIComponent(id)}/assignee`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ assignee }),
    }),
  copilotExplainSLO: (id: string) =>
    request<{
      explanation: string;
      exchangeId?: string;
      status: import('./types').SLOStatus | null;
      fastBurn: number;
      // v0.10.794 — evaluator critical bandının pencereleri/eşikleri (etiket için);
      // eski sunucu göndermez → etiketsiz düşer.
      fastWindowS?: number; slowWindowS?: number; fastRate?: number; slowRate?: number;
      slowBurn: number;
    }>(`/api/copilot/explain-slo/${id}`, { method: 'POST' }),
  copilotDeployImpact: (body: {
    service: string; version: string;
    deployTimeNs: number; windowSec?: number;
  }) =>
    request<{
      explanation: string;
      exchangeId?: string;
      before: { count: number; rps: number; errorRate: number; p99Ms: number; avgMs: number };
      after:  { count: number; rps: number; errorRate: number; p99Ms: number; avgMs: number };
      newOps: string[];
    }>(`/api/copilot/deploy-impact`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  copilotSuggestServiceTags: (service: string) =>
    request<{
      suggestions: {
        ownerTeam?:   string;
        sreTeam?:     string;
        description?: string;
        criticality?: string;
        confidence?:  string;
        reasoning?:   string;
      } | null;
      raw?: string;
      note?: string;
    }>(`/api/copilot/suggest-service-tags?service=${encodeURIComponent(service)}`,
       { method: 'POST' }),

  // Public status page admin
  statusPageGetConfig:    () => get<StatusPageConfig>(`/api/status-page/config`),
  statusPagePutConfig:    (c: StatusPageConfig) =>
    request<StatusPageConfig>(`/api/status-page/config`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) }),
  statusPageListComponents: () => get<StatusComponent[] | null>(`/api/status-page/components`),
  statusPageCreateComponent: (c: Partial<StatusComponent>) =>
    request<StatusComponent>(`/api/status-page/components`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) }),
  statusPageUpdateComponent: (id: string, c: Partial<StatusComponent>) =>
    request<StatusComponent>(`/api/status-page/components/${id}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(c) }),
  statusPageDeleteComponent: (id: string) =>
    request<void>(`/api/status-page/components/${id}`, { method: 'DELETE' }),
  statusPageListSubscribers: () => get<StatusSubscriber[] | null>(`/api/status-page/subscribers`),
  statusPageDeleteSubscriber: (email: string) =>
    request<void>(`/api/status-page/subscribers?email=${encodeURIComponent(email)}`, { method: 'DELETE' }),

  // Synthetic monitoring
  listMonitors:    ()              => get<MonitorRow[] | null>(`/api/monitors`),
  createMonitor:   (m: Partial<Monitor>) =>
    request<Monitor>(`/api/monitors`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(m),
    }),
  updateMonitor:   (id: string, m: Partial<Monitor>) =>
    request<Monitor>(`/api/monitors/${id}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(m),
    }),
  deleteMonitor:   (id: string) =>
    request<void>(`/api/monitors/${id}`, { method: 'DELETE' }),
  monitorTimeline: (id: string, limit = 200) =>
    get<MonitorResult[] | null>(`/api/monitors/${id}/timeline?limit=${limit}`),

  // spanMetric — bare series list for the legacy consumers (RED panel, Traces
  // volume strip, dashboard panels). The endpoint now returns a
  // { series, totalSeries? } envelope (v0.8.x top-N trim); this method unwraps
  // .series so those callers stay on SpanMetricSeries[] | null. Explore, which
  // needs the pre-trim total for its "+N more", uses spanMetricTopN below.
  spanMetric: (params: SpanMetricParams) =>
    get<SpanMetricResult | null>(`/api/spans/metric?${qs(params)}`)
      .then(r => (r ? r.series : null)),

  // spanMetricTopN — full { series, totalSeries? } envelope for the Explore
  // builder. The backend trims a high-cardinality groupBy to the top
  // ≤TOP_N_MAX series by area (the exact set PanelStack renders); totalSeries
  // is the pre-trim count (omitted when no trim happened) so the "+N more"
  // count stays accurate without shipping thousands of series over the wire.
  // v0.9.810 — opsiyonel signal (metricQueryFull deseninin ikizi: params
  // nesnesi + ikinci arg). Explore'un fan-out'undaki EN pahalı yol bu:
  // resolver dışı kalan her span sorgusu (DSL, off-dim filtre, p999/min/max)
  // buradan geçiyor ve ham spans GROUP BY'a düşebiliyor. Operatör aralığı
  // ya da filtreyi değiştirince uçuşan istek ClickHouse'ta sonuna kadar
  // koşmaya devam ediyordu. Mevcut çağıranlar argümansız kalır.
  spanMetricTopN: (params: SpanMetricParams, signal?: AbortSignal) =>
    get<SpanMetricResult | null>(`/api/spans/metric?${qs(params)}`, signal),

  // spansCompare — boyut sütunlu tablo (explore-ab S5). Yarım liste dönmez:
  // bellek / süre sınırında iki dilli hata gövdesi (dims.ts compareErrorText).
  spansCompare: (params: SpansCompareParams, signal?: AbortSignal) =>
    get<import('./types').SpansCompareResult>(`/api/spans/compare?${qs(params)}`, signal),
  // spansContribution — "Fark nereden geliyor?" (explore-ab S7): yalnız düğmeyle.
  spansContribution: (params: SpansContributionParams, signal?: AbortSignal) =>
    get<import('./types').SpansContributionResult>(`/api/spans/contribution?${qs(params)}`, signal),

  // resolveMetric — "every metric is a doorway" D4. Resolves a MetricQuery
  // descriptor server-side: the descriptor rides as ?m=<base64url(JSON)> (the
  // SAME codec metricExploreHref uses for deep links) and the backend picks
  // the spanmetrics tier / tracemetrics path. from/to are unix nanoseconds
  // (RangeParams convention). Pass exemplars to get per-bucket slow/error
  // trace_ids for "click a bucket → open the trace".
  // v0.9.810 — signal OPTS NESNESİNDE, dördüncü pozisyonel argüman olarak
  // değil: bu imzanın üçüncü argümanı zaten bir opsiyon çantası, yanına
  // dördüncüsünü koymak çağrı yerinde `undefined` dolgusu gerektirirdi.
  resolveMetric: (
    mq: MetricQuery,
    r: RangeParams,
    opts?: { step?: number; exemplars?: boolean; window?: boolean; signal?: AbortSignal },
  ) =>
    get<MetricResolveResult | null>(
      `/api/metrics/resolve?m=${encodeMetricQuery(mq)}&from=${r.from}&to=${r.to}` +
        (opts?.step ? `&step=${opts.step}` : '') +
        (opts?.exemplars ? `&exemplars=1` : '') +
        (opts?.window ? `&window=1` : ''),
      opts?.signal,
    ),

  // dashboardData — N panel requests in one HTTP round trip.
  // Server fans out to CH in parallel goroutines and returns
  // results keyed by request id. Each panel's underlying
  // store query still hits its own L1 + Redis cache so the
  // warm path is unchanged; the win is the network + the
  // server-side parallelism instead of N serial fetches
  // capped by the browser's concurrent-connection limit.
  dashboardData: (body: {
    from: number; to: number;
    requests: Array<{
      id: string; type: 'metric' | 'spanMetric' | 'promql';
      name?: string; service?: string;
      agg?: string; field?: string;
      groupBy?: string[]; step?: number;
      filters?: string; dsl?: string;
      // v0.10.2003 (Faz 3 dilim 3.6) — promql slotu + piksel bütçesi + slot
      // penceresi (stat'ın iki kat penceresi; unix ns, ikisi birlikte).
      query?: string; maxDataPoints?: number; from?: number; to?: number;
    }>;
  }) =>
    // v0.9.1157 — `note`: tekil /api/metrics/query zarfıyla AYNI alan. Bu
    // dalın kardeş handler'dan ayrışması bilinen bir bug sınıfı (v0.9.566),
    // o yüzden notu orada koyup burada atlamak, aynı yüzdeliğin Explore'da
    // SEBEBİYLE, dashboard panelinde SESSİZCE boş görünmesi olurdu.
    // v0.10.186 — sütunsal nokta kodlaması burada açılır (lib/seriesCompact.ts);
    // tüketiciler {time,value} görmeye devam eder; gövde enc:'col' opt-in.
    request<Record<string, import('./types').SpanMetricExactFields & { series?: SpanMetricSeries[] | null; totalSeries?: number; tail?: TailPoint[]; rowsCapped?: boolean; note?: string; meta?: import('./types').MetricResultMeta; error?: string; enc?: string; cols?: CompactSeries[] }>>(
      // v0.9.1151 — deneme modu POST'ta da geçerli. İşaret SORGU
      // DİZESİNDE taşınıyor, gövdede değil: aynı merkezî yardımcı hem GET
      // hem POST uçlarını damgalıyor ve sunucu tarafında tek bir
      // metricSourceFor(r) beşini de çözüyor.
      withMetricSource(`/api/dashboards/data`), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enc: SERIES_ENC, // v0.10.186 — sütunsal seri opt-in (lib/seriesCompact.ts çözer; 189: col2)
          from: body.from,
          to: body.to,
          // server takes filters as raw JSON; if a request
          // already has a stringified JSON pass it through,
          // else send undefined.
          requests: body.requests.map(r => ({
            ...r,
            filters: r.filters ? JSON.parse(r.filters) : undefined,
          })),
        }),
      }).then(decodeBundle),

  // spanMetricBatch — N aggregations over the SAME span
  // selection in one CH pass. Used by Service detail charts
  // (rate + error_rate + p99 share a WHERE) to drop cold-load
  // time from 3× to 1× a single-agg query. Returns a map
  // keyed by spec.name so callers address each series
  // without inspecting types.
  // v0.9.391 (grafik-audit Faz B) — yanıt zarfı {series, stepSeconds}:
  // bucket genişliği artık sözleşmede (bar genişliği/gap eşiği tahmin
  // değil); maxDataPoints panel nokta bütçesi (0/yok = sunucu 2000
  // emniyet tavanı). Rollup /api/rollup/red planıyla AYNI kontrat.
  spanMetricBatch: (body: {
    from?: number; to?: number; step?: number;
    maxDataPoints?: number;
    groupBy?: string[];
    filters?: string;
    /** v0.10.655 — gruplu (OR / iç içe) yüklem; /traces + count ile aynı kodek. Düz filters ile AND. */
    filterGroup?: string;
    dsl?: string;
    /** v0.9.601 — serbest metin yüklemi. spanMetric'in ?search='iyle AYNI
     *  alana gider; eksikliği /traces hacim şeridinin bu yüzeye
     *  geçmesini engelliyordu (arama sessizce düşerdi). */
    search?: string;
    /** v0.10.484 — /traces Root / Errors bayrakları: histogram tablonun
     *  kümesini çizer (kök span / hatalı span). */
    rootOnly?: boolean;
    hasError?: boolean;
    /** v0.9.723 — Prometheus rate[W] kayan penceresi (sn); 0/yok = kapalı.
     *  Sunucu step kafesine yuvarlar, [0,600] clamp. Sayım-sınıfı seriler
     *  sıfır-doldurulur; oran/gecikme pencerede istek yoksa boşluk kalır. */
    rateWindow?: number;
    /** v0.10.2477 — /traces şerit çizgisinin nokta bütçesi (sunucu tavanı 240);
     *  verilince sunucu adımı chstore.StripLineStep'le seçer (step/maxDataPoints
     *  yok sayılır), stepSeconds'ta döndürür. */
    linePoints?: number;
    aggs: { name: string; agg: string; field?: string }[];
  }, signal?: AbortSignal) =>
    request<{ stepSeconds: number; series: Record<string, SpanMetricSeries[] | null> }>('/api/spans/metric-batch', {
      signal,
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        from:    body.from,
        to:      body.to,
        step:    body.step,
        maxDataPoints: body.maxDataPoints,
        groupBy: body.groupBy,
        // server expects filters as raw JSON; we pass through
        // the same shape the GET endpoint does.
        filters: body.filters ? JSON.parse(body.filters) : undefined,
        dsl:     body.dsl,
        // v0.10.524 (operatör, prod: şerit 2,4M span sayarken liste 8 trace;
        // DevTools payload'ında `search` yoktu) — gövde alan alan kuruluyor
        // ve bu üçü HİÇ yazılmamıştı: v0.9.601'in "search batch'e eklendi"
        // notu ile v0.10.484'ün Root/Errors bayrakları tip'te vardı, tel'de
        // yoktu ([[feedback-tested-but-unreachable]]). Sunucu (api.go
        // spanMetricBatch) üçünü de okur.
        filterGroup: body.filterGroup, // v0.10.655
        search:  body.search,
        rootOnly: body.rootOnly,
        hasError: body.hasError,
        rateWindow: body.rateWindow,
        aggs:    body.aggs,
      }),
    }),

  // 2D latency density grid. Same filter shape as spanMetric
  // — a heatmap toggle on /explore swaps between "line trend"
  // and "density" without re-typing the predicate.
  // v0.9.939 (UX denetimi C3) — signal. Bu, sayfanın EN pahalı sorgusu
  // (ham spans log-ölçek ızgarası, ≤3s bütçe). İptal edilmeden bırakılan
  // bir tarama `max_execution_time`'a kadar CH'de koşmaya devam ediyor;
  // hızlı pencere/filtre değişimi üst üste tarama yığıp operatörün
  // GERÇEKTEN beklediği sorguyu yavaşlatıyordu.
  spanHeatmap: (params: {
    from?: number; to?: number; filters?: string; dsl?: string; buckets?: number; clusterRule?: 1;
  }, signal?: AbortSignal) =>
    get<import('./types').LatencyHeatmap>(`/api/spans/heatmap?${qs(params)}`, signal),

  // BubbleUp — attribute divergence between selection and
  // baseline. `filters`/`dsl` define the baseline population;
  // `selFilters`/`selDsl` narrow it to the selection subset.
  spanBubbleUp: (params: {
    from?: number; to?: number;
    filters?: string; dsl?: string;
    selFilters?: string; selDsl?: string; clusterRule?: 1;
  }) =>
    get<import('./types').BubbleUpResult>(`/api/spans/bubbleup?${qs(params)}`),
  // Dalga 3 (fırça → karşılaştır) — aynı süzgeç, iki PENCERE: seçim dilimi
  // vs taban (grafiğin penceresi). internal/api/bubbleup_compare.go; yanıt
  // spanBubbleUp ile aynı şekil (chstore.BubbleUpResult).
  spanBubbleUpCompare: (params: {
    selFrom: number; selTo: number; baseFrom: number; baseTo: number;
    filters?: string; dsl?: string;
  }) =>
    get<import('./types').BubbleUpResult>(`/api/spans/bubbleup/compare?${qs(params)}`),

  // /api/services/{name}/db-queries — top normalised DB
  // statements for a service in a time window. Powers the
  // DB query analyzer panel on /service.
  serviceDBQueries: (svc: string, params: { from?: number; to?: number; limit?: number; cluster?: string; env?: string }) => // v0.10.717 — ?cluster=, v0.10.2721 — ?env= daraltması
    get<import('./types').DBQueryStat[] | null>(
      `/api/services/${encodeURIComponent(svc)}/db-queries?${qs(params)}`),

  // /api/services/{name}/deploys — first-seen timestamps for
  // every service.version emitted in the window. Drives the
  // dashed deploy-marker overlay on charts.
  serviceDeploys: (svc: string, params: { from?: number; to?: number }) =>
    get<import('./types').Deploy[] | null>(
      `/api/services/${encodeURIComponent(svc)}/deploys?${qs(params)}`),

  // /api/services/{name}/rollouts (v0.8.x) — pod-churn rollout
  // events (instance-set turnover) + per-rollout RED impact, plus
  // versionConstant/instancesTracked flags. Replaces the version-
  // based deploy markers when service.version is constant.
  serviceRollouts: (svc: string, params: { from?: number; to?: number }) =>
    get<import('./types').RolloutsResult>(
      `/api/services/${encodeURIComponent(svc)}/rollouts?${qs(params)}`),

  // Service catalog — per-service owner / oncall / runbook /
  // repo metadata. Empty rows return as `{ service }` only
  // (no special 404 path — the UI renders an "Add metadata"
  // CTA inline).
  serviceMetadata: (svc: string) =>
    get<import('./types').ServiceMetadata>(
      `/api/services/${encodeURIComponent(svc)}/metadata`),
  putServiceMetadata: (svc: string, m: import('./types').ServiceMetadata) =>
    request<void>(`/api/services/${encodeURIComponent(svc)}/metadata`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(m),
    }),
  servicesMetadata: () =>
    get<Record<string, import('./types').ServiceMetadata>>(
      `/api/services-metadata`),

  // Exemplar lookup — picks a representative trace for a metric
  // chart point. 404 means "no span matched the bucket" (the
  // user clicked outside the actual data window) — swallow it
  // and return null so the caller can show a neutral toast
  // without surfacing a scary HTTP error.
  spanExemplar: async (params: {
    service: string; op?: string; from: number; to: number;
    kind?: 'slow' | 'error' | 'any';
  }): Promise<import('./types').SpanExemplar | null> => {
    try {
      return await get<import('./types').SpanExemplar>(`/api/spans/exemplar?${qs(params)}`);
    } catch (e) {
      if (e instanceof Error && e.message.startsWith('HTTP 404')) return null;
      throw e;
    }
  },

  // v0.9.105 (F1) — default maxDataPoints=1500 (geniş panel px'i yaklaşık;
  // tek sabit → cache-key parçalanmaz). Çağıran açıkça geçerse o kazanır.
  // v0.9.458 — endpoint artık {series, rowsCapped} zarfı döner; bu metot
  // .series'i açar ki 6 eski tüketici SpanMetricSeries[] üzerinde kalsın.
  // Dürüstlük şeridi gerekenler metricQueryFull kullanır.
  // v0.9.1151 — withMetricSource: bu iki metot PanelRenderer'ın
  // kaçış-yolu metrik çağrılarının da girdiği yer, yani dashboard
  // bundle'ını atlayan paneller de deneme modunu izler.
  metricQuery: (params: MetricQueryParams) =>
    get<MetricQueryResult | null>(withMetricSource(`/api/metrics/query?${qs({ maxDataPoints: 1500, ...params })}`))
      .then(r => (r ? r.series : null)),
  // v0.9.774 — opsiyonel signal: Service Overview'un RT paneli RQ v5
  // semantiğiyle ({ signal } destructure) çağırıyor, aralık/servis
  // değişince uçuşan istek iptal ediliyor. İptal isCanceled sınıfına
  // uyar (CanceledError) — hata DEĞİL, çağıranın kendi eylemi.
  // Mevcut çağıranlar (Explore, PanelRenderer) argümansız kalır.
  metricQueryFull: (params: MetricQueryParams, signal?: AbortSignal) =>
    get<MetricQueryResult | null>(withMetricSource(`/api/metrics/query?${qs({ maxDataPoints: 1500, ...params })}`), signal),
  // v0.6.56 — explicit-histogram heatmap + percentile bands. Reuses
  // MetricQueryParams (agg/groupBy ignored server-side for histograms).
  // v0.9.1157 — withMetricSource: bu uç VM Faz 2'de seam'e girdi. Stamp
  // ŞART, süs değil: aynı sayfada çizgi grafiği VM'den okurken ısı
  // haritası ClickHouse'tan okursa operatör iki store'un sayısını tek
  // panelde karşılaştırıyor olur ve bunu hiçbir şey söylemez.
  // v0.10.1863 — opsiyonel signal (Metrics Explorer ısı haritası: aralık /
  // sorgu değişince uçuştaki istek iptal).
  metricHistogram: (params: MetricQueryParams, signal?: AbortSignal) =>
    get<HistogramResult | null>(withMetricSource(`/api/metrics/histogram?${qs(params)}`), signal),
  // v0.9.116 (F4 Phase 5) — PromQL range query. Returns the same
  // SpanMetricSeries[] shape as metricQuery; a 400 body carries the parse
  // error, other errors bubble the eval message.
  // v0.9.1157 — withMetricSource + MetricsQL: VM yolunda sorgu dizesi
  // OLDUĞU GİBİ VM'e gider (ön-doğrulama parser'ı yok), yani MetricsQL
  // uzantıları da geçer. CH yolunda internal/promql'in PromQL alt kümesi
  // hâlâ ön-parse ediyor ve sözdizimi hatası temiz bir 400 dönüyor.
  // v0.10.1255 — CoSRE karşılaması: son 1 saat filo hata + exception grubu sayısı.
  // v0.10.1278 — hatalı GİRİŞ isteği + açık/yeni grup; global env (''=tümü).
  cosreGreeting: (env = '') =>
    get<import('./types').CosreGreeting>(`/api/cosre/greeting${env ? `?env=${encodeURIComponent(env)}` : ''}`),
  // v0.10.1244 — servis HTTP Metrics sekmesi: kaynak VictoriaMetrics'e SABİT
  // (operatör: pano VM'den okunsun); sayfanın deneme kaynağı seçimi uygulanmaz.
  // v0.10.1991 — profil başına bağlam penceresi (sunucudan / ad tahmini); fresh = önbelleği atla.
  aiContextWindow: (fresh: boolean) => get<{ profiles: { profileId: string; model: string; window: { tokens: number; source: string; modelMax?: number; detail?: string } }[] }>(`/api/settings/ai/context-window${fresh ? '?fresh=1' : ''}`),
  // v0.10.1976 — her rolün okuyabildiği route dışlama desenleri (servis HTTP sekmesi PromQL'i).
  metricRouteExclusions: () => get<{ patterns: string[]; digest: string }>('/api/metrics/route-exclusions'),
  httpMetricsPromql: (params: { query: string; from: number; to: number; maxDataPoints: number; instant?: '1' }) =>
    get<SpanMetricSeries[] | null>(withMetricSource(`/api/metrics/promql?${qs(params)}`, 'vm')),
  // v0.10.1429 — servisin RED ailesi (HTTP / gRPC) + aile başına ortam
  // eşleyicisi, TEK istekte (v0.10.1377 httpEnvScope'un yerine — o istemci
  // metodu kaldırıldı, GET /api/metrics/http-env-scope ucu da v0.10.1437'de; sunucu 60 sn önbellek).
  // Yalnız VM (metrik kipi yüzeyleri gibi sabit); `to` ns, sunucu 10 dk'ya yuvarlar.
  // v0.10.2450 — Service → Messaging metrik-önce: servisin Kafka istemci metrik
  // ailesi (OTel Java / Micrometer; yoksa state=spans). Yalnız VM; sunucu 60 sn.
  // 2026-12-19 (M6) — env/cluster yalnız doluysa eklenir (boşken istek bayt bayt eski).
  serviceKafkaFamily: (svc: string, toNs: number, signal?: AbortSignal, scope?: { env?: string; cluster?: string }) =>
    get<import('./kafkaTopics').KafkaFamilyResolution>(withMetricSource(`/api/services/${encodeURIComponent(svc)}/kafka-family?to=${toNs}${scope?.env ? `&env=${encodeURIComponent(scope.env)}` : ''}${scope?.cluster ? `&cluster=${encodeURIComponent(scope.cluster)}` : ''}`, 'vm'), signal),
  // v0.10.2450 — span yedeği: messaging_caller_summary_{1m,5m}, servis süzgeçli.
  serviceMessagingSpans: (svc: string, fromNs: number, toNs: number, signal?: AbortSignal) =>
    get<import('./kafkaTopics').ServiceMessagingSpans>(`/api/services/${encodeURIComponent(svc)}/messaging-spans?from=${fromNs}&to=${toNs}`, signal),
  serviceRedFamily: (svc: string, params: { env?: string; cluster?: string; to: number }, signal?: AbortSignal) =>
    get<import('./types').RedFamilyResolution>(withMetricSource(`/api/services/${encodeURIComponent(svc)}/red-family?${qs(params)}`, 'vm'), signal),
  // v0.10.1306 — `src` (/metrics PromQL sekmesi ?src=vm|ch): bu TEK isteği o
  // backend'e sabitler (aynı metricsrc değeri); yoksa sayfa URL'inin
  // ?metricsrc= denemesi / kurulum varsayılanı. signal: sekme/pencere değişince iptal.
  // v0.10.1836 — meta=1: zarf {series, meta} (kırpılma/kısmi/çalışan sorgu);
  // tüketiciler (MQE PromQL sekmesi, pano PromQL panelleri) .series okur.
  // v0.10.1863 — limit/rank (sunucu top-N, v0.10.1838) + cluster (kapsam,
  // v0.10.1839): Metrics Explorer gönderir; param yokken istek bayt-aynı.
  metricPromql: ({ src, ...params }: { query: string; from?: number; to?: number; step?: number; maxDataPoints?: number; src?: import('./metricSource').MetricSourceParam;
    limit?: number; rank?: 'avg' | 'max' | 'last'; cluster?: string }, signal?: AbortSignal) =>
    get<import('./types').PromqlResult | null>(withMetricSource(`/api/metrics/promql?${qs({ maxDataPoints: 1500, ...params, meta: '1' })}`, src), signal),
  // v0.8.356 — sort/dir: server-side global ordering (whitelisted
  // backend-side; ORDER BY runs before the LIMIT so "top by p95" is
  // the true global top-N, not the top-N-by-calls page reordered).
  // env (v0.8.385): the global Topbar picker — like cluster it forces
  // the backend's raw-spans path (spanmetrics_1m has no env dim).
  endpoints: (params: { from: number; to: number; service?: string; search?: string; cluster?: string; env?: string; limit?: number; compare?: 'prior'; groupBy?: 'signature'; sort?: string; dir?: 'asc' | 'desc';
    // v0.9.313 (brief N1) — which inbound surface. Omitted = http, the
    // pre-v0.9.313 table.
    entry?: 'rpc';
    // v0.10.2209 — başlık hunisi (HTTP sekmesi): metot ve durum sınıfı (2xx..5xx), sunucuda süzülür.
    method?: string; status?: string;
    // 2026-12-18 (EP-12) — TAM yol (service ile): detay sayfası satırını alt dize araması yerine bununla bulur.
    path?: string }, signal?: AbortSignal) =>
    // v0.9.812 — zarf: satırların yanında sıralama havuzunun boyutu ve
    // havuzun dolup dolmadığı (EndpointsListResponse).
    // v0.10.1361 — yalnız span türevli tablo; metrik kipi (liste + detay)
    // HTTP Metrics PromQL'inden, /api/endpoints/metric silindi.
    get<EndpointsListResponse | null>(`/api/endpoints?${qs(params)}`, signal),
  // v0.8.360 — endpoint detail drill-down (Stage-2 slice E2). One
  // payload with per-section null tolerance; sig=1 marks path as an
  // ID-collapsed signature (the table's "group by shape" mode).
  // v0.9.306 — env/cluster carry the SAME scope the table row was
  // computed under. Without them the drawer aggregated every env for
  // the route while the table showed one: two truths, one screen.
  endpointDetail: (params: { service: string; path: string; from: number; to: number; sig?: '1'; env?: string; cluster?: string; method?: string }, signal?: AbortSignal) =>
    get<EndpointDetail>(`/api/endpoints/detail?${qs(params)}`, signal),
  // v0.10.1335 — birleşik arama (GET /api/search, v0.10.1333 backend'i):
  // tek istek, altı kaynak, kaynak başına ≤20 satır; sunucu 15 sn cache.
  search: (params: import('./types').SearchQueryParams, signal?: AbortSignal) =>
    get<import('./types').SearchResponse>(`/api/search?${qs(params)}`, signal),
  // v0.9.311 (brief N4) — "Where the time goes". SAMPLED over the
  // route's slowest traces; two raw-spans passes behind a 60s server
  // cache, so this is fetch-on-open and never polled.
  endpointDownstream: (params: { service: string; path: string; from: number; to: number; sig?: '1'; env?: string; cluster?: string; sample?: 'random'; method?: string }, signal?: AbortSignal) =>
    get<EndpointDownstream>(`/api/endpoints/downstream?${qs(params)}`, signal),
  // v0.10.1491 — operasyon kartı (R3 trace yarısı): son ≤200 trace'ten
  // derinlik ≤3 çağrı ağacı. İki ham geçiş + MV, sunucu önbelleği 60 sn;
  // açılışta çekilir, yoklanmaz.
  operationCard: (params: { service: string; path: string; from: number; to: number; sig?: '1'; entry?: 'rpc'; env?: string; cluster?: string; sample?: 'random'; code?: '1'; method?: string }, signal?: AbortSignal) =>
    get<OperationCardPayload>(`/api/endpoints/operation-card?${qs(params)}`, signal),
  // v0.9.839 — "Who calls this endpoint" (operator ask). Same columns
  // as the /databases caller table. SAMPLED: no MV pairs route with
  // caller, so the backend resolves parents over a bounded, unbiased
  // sample of the route's entry spans — the payload says how many.
  endpointCallers: (params: { service: string; path: string; from: number; to: number; sig?: '1'; env?: string; cluster?: string; limit?: number; method?: string }, signal?: AbortSignal) =>
    get<EndpointCallersResponse>(`/api/endpoints/callers?${qs(params)}`, signal),
  // v0.8.360 — split-by: top-10 values of one whitelisted attribute
  // with RED each. `by` must match the backend whitelist
  // (chstore.EndpointSplitDims — mirrored in ENDPOINT_SPLIT_DIMS).
  endpointSplit: (params: { service: string; path: string; by: string; from: number; to: number; sig?: '1'; env?: string; cluster?: string; method?: string }, signal?: AbortSignal) =>
    get<EndpointSplitResponse>(`/api/endpoints/split?${qs(params)}`, signal),
  // spanmetricsServices SİLİNDİ — v0.9.1209: sıfır sayfa tüketicisi
  // (eski /metrics doorway kalıntısı); sunucu ucu da kaldırıldı, shim yok.
  // v0.9.1191 — Distributed spool runbook'u (admin). GET taze durumu
  // okur (cache YOK — "flush işe yaradı mı" bakışı bayat kopyayla
  // yalanlanamaz); iki POST adlandırılmış SYSTEM eylemidir, serbest SQL
  // değil. Flush 409'u "zaten koşuyor" demektir ve gövdede koşan uçuş var.
  adminSpool: () =>
    get<import('./types').SpoolState>('/api/admin/clickhouse/spool'),
  adminSpoolFlush: (table: string) =>
    request<import('./types').SpoolFlight>('/api/admin/clickhouse/spool/flush', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ table }),
    }),
  adminSpoolStartSends: (table: string) =>
    request<import('./types').SpoolStartResult>('/api/admin/clickhouse/spool/start-sends', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ table }),
    }),
  // v0.10.868 — q sunucuda süzülür (alt dize), limit 1..1000: uzun kuyruk yazdıkça gelir.
  // v0.10.1309 — `src`: metricNamesSearch'teki gibi (PromQL editörü ?src=vm|ch).
  metricLabels: (metric: string, key: string, since: GoDuration = '24h', q = '', limit = 200, src?: import('./metricSource').MetricSourceParam) =>
    get<string[] | null>(withMetricSource(`/api/metrics/labels?metric=${encodeURIComponent(metric)}&key=${encodeURIComponent(key)}&since=${since}&q=${encodeURIComponent(q)}&limit=${limit}`, src)),
  // v0.9.771 — metricLabels'in anahtar yarısı: bir metrikte GÖRÜLMÜŞ datapoint
  // attribute anahtarları. PromQL editöründe `{` yazınca ne yazılabileceğini
  // sunucudan öğrenmek için (sabit LABEL_KEYS listesi tahmin, bu ölçüm).
  // v0.10.1309 — `src`: metricNamesSearch'teki gibi (PromQL editörü ?src=vm|ch).
  metricAttrKeys: (metric: string, service = '', since: GoDuration = '24h', src?: import('./metricSource').MetricSourceParam) =>
    get<string[] | null>(withMetricSource(`/api/metrics/attr-keys?metric=${encodeURIComponent(metric)}&service=${encodeURIComponent(service)}&since=${since}`, src)),

  profiles:        (params: ProfilesParams) => get<ProfileRow[] | null>(`/api/profiles?${qs(params)}`),
  profile:         (id: string, signal?: AbortSignal) => get<ProfileDetail>(`/api/profiles/${id}`, signal),
  profilesForSpan: (service: string, startNs: number, endNs: number, hosts: string[] = [], signal?: AbortSignal) =>
    get<ProfileRow[] | null>(`/api/profiles/by-span?service=${encodeURIComponent(service)}&start=${startNs}&end=${endNs}${hostParams(hosts)}`, signal),
  spanHotspots: (service: string, startNs: number, endNs: number, top = 10, hosts: string[] = [], ids: { spanId?: string; traceId?: string } = {}, signal?: AbortSignal) =>
    get<SpanHotspotsResponse>(`/api/profiles/by-span/hotspots?service=${encodeURIComponent(service)}&start=${startNs}&end=${endNs}&top=${top}${hostParams(hosts)}&${qs({ spanId: ids.spanId, traceId: ids.traceId })}`, signal),
  profileHotspots: (params: { service: string; type?: string; from: number; to: number; value?: 'amount' | 'count'; limit?: number; top?: number }) =>
    get<ProfileHotspotsResponse>(`/api/profiles/hotspots?${qs(params)}`),

  // group_id rel C — `normalized` flips the endpoint to its op_group
  // mode: operations are grouped by normalized shape (GET /users/:id)
  // instead of raw name. Same OperationSummary shape — `name` carries
  // the op_group string. Omitted/false = current raw behaviour. The
  // backend's serveCached key already hashes `normalized` (rel B) so
  // the two views don't cross-poison. Default is forward-only: old
  // windows have no op_group yet, so normalized can legitimately be
  // empty (the page renders an honest empty state, not a blank panel).
  // env (v0.9.1041, env(a)) — global Topbar picker; forces the raw-spans
  // path (operation_summary_5m has no deploy_env dim) so the normalized
  // Operations table narrows with the rest of the page.
  serviceOperations: (svc: string, r: RangeParams, normalized = false, compare = false, env = '', signal?: AbortSignal) =>
    get<OperationSummary[] | null>(
      `/api/services/${encodeURIComponent(svc)}/operations?${qs(r)}${normalized ? '&normalized=1' : ''}${compare ? '&compare=prior' : ''}${env ? `&env=${encodeURIComponent(env)}` : ''}`, signal),
  // v0.10.1023 — Operations (Raw) çıplak HTTP fiili satırlarının (fiil,
  // http_route) kırılımı, spanmetrics_1m'den; pencere + sparkline ızgarası
  // bundle'ın operations satırlarıyla aynı. env doluysa sunucu sorgusuz
  // {rows: [], covered: false} döner (MV'de deploy_env yok).
  serviceOperationRoutes: (svc: string, r: RangeParams, env = '', signal?: AbortSignal) =>
    get<import('./types').OperationRoutesResponse>(
      `/api/services/${encodeURIComponent(svc)}/operations/routes?${qs({ ...r, env })}`, signal),
  // serviceBundle — single round trip that returns the three
  // panels the Service detail mount needs (KPI summary,
  // recent problems, operations table). Server fans out to
  // CH in parallel goroutines; cached 15s. Replaces the
  // legacy three-call Promise.all on Service.tsx mount.
  // v0.5.300 — `refresh: true` appends `?refresh=1`, which the
  // server's serveCached middleware honors as "skip cache, force
  // recompute". Used as a one-shot rescue when the page detects
  // an empty operations array on a service that clearly has
  // traffic — see Service.tsx auto-refresh path.
  serviceBundle: (svc: string, r: RangeParams, opts: { refresh?: boolean; env?: string } = {}) => {
    // env (v0.9.1041, env(a)) — narrows the service KPI (header dot + tile
    // fallback) and operations slot to deploy_env via the backend raw path.
    const params = {
      ...r,
      ...(opts.refresh ? { refresh: 1 } : {}),
      ...(opts.env ? { env: opts.env } : {}),
    };
    return get<{
      service:    Service | null;
      problems:   import('./types').Problem[] | null;
      operations: OperationSummary[] | null;
      deploys:    import('./types').Deploy[] | null;
      // v0.9.377 (redesign D1) — Overview Top endpoints kartı: giriş
      // span'leri (HTTP + RPC birleşik), calls×avg sıralı top-12.
      // Eski backend'de alan yoktur → UI OpsCard'a düşer.
      endpoints?: import('./types').EndpointRow[] | null;
      // v0.10.2721 — sunucunun okuyamadığı bölümlerin adları (service, problems,
      // operations, endpoints); hepsi okunduysa alan yok.
      failed?: string[];
    }>(`/api/services/${encodeURIComponent(svc)}/bundle?${qs(params)}`);
  },
  // Annotation şeridi — sayfa başına TEK birleşik olay çağrısı
  // (v0.9.394 Ş1; deploy+rollout+alarm tetik/çözülme+anomali+operatör
  // olayları, ts-sıralı, 500 tavan + truncated).
  annotations: (service: string, fromNs: number, toNs: number, refresh = false) =>
    get<import('./types').AnnotationsResponse>(
      `/api/annotations?service=${encodeURIComponent(service)}&from=${fromNs}&to=${toNs}${refresh ? '&refresh=1' : ''}`),

  // Errors Inbox (state-tracked exception groups). v0.5.95 switched
  // the response shape from a bare array to { items, total, limit,
  // offset } so the UI can paginate without losing the global count.
  // sort/dir/q (v0.8.318) — ordering + substring search run server-side
  // across the WHOLE paginated set (whitelisted columns backend-side).
  // env (v0.9.941, B1/K8) — ortam süzgeci. Sekme Topbar seçicisini
  // GÖSTERİYOR ama uygulamıyordu; sunucu tarafı env'i üye servislere
  // çözüp `service IN (…)` ile daraltıyor, yani limit/offset'ten ÖNCE
  // ısırıyor.
  exceptionGroups: (params: { state?: string; service?: string; assignee?: string; ownerTeam?: string; sreTeam?: string; env?: string; sort?: string; dir?: string; q?: string; limit?: number; offset?: number;
    // v0.9.315 (operatör) — occurrence floor. One-off exceptions (a
    // single Java socket timeout) rendered rows indistinguishable from
    // sustained outages. Omitted = no floor.
    minOccurrences?: number;
    // v0.10.949 — 'default' = sunucu varsayılan tabanı (5, P1 eşiği küçükse o)
    // + çok servisli / regressed muafiyeti; minOccurrences ile birlikte gönderilmez.
    floor?: 'default';
    // v0.10.1092 — "Oracle" çipi: only / exclude; yok = Oracle grupları DAHİL.
    oracle?: 'only' | 'exclude';
    // Açılış görünümü: yalnız dikkat isteyen gruplar (chstore/exception_focus.go).
    focus?: 1 }) =>
    get<{
      items: ExceptionGroup[]; total: number; limit: number; offset: number;
      capped?: boolean;
      // v0.10.949 — taban meta verisi (features/anomalies/spread.ts readFloorMeta).
      minOcc?: number; hiddenByMinOcc?: number; floorDefault?: boolean;
      spreadWindowMin?: number; spreadAvailable?: boolean;
      // v0.10.1092 — Oracle çipi hariç süzgeçlerden geçen Oracle grubu sayısı; -1 = kaynak yok.
      oracleCount?: number;
    }>(`/api/exception-groups?${qs(params)}`),
  // v0.10.1092 — Oracle grubunun detay kırılımı (Oracle grubu değilse 404).
  exceptionGroupOracle: (fingerprint: string) =>
    get<OracleGroupInfo>(`/api/exception-groups/${encodeURIComponent(fingerprint)}/oracle`),
  // getExceptionGroup — point lookup by fingerprint, used to resolve a
  // shared /problems?exc=<fp> link when the group isn't on the
  // requester's currently-loaded page/filter. Throws on 404 (see
  // request()); callers treat any rejection as "not found".
  getExceptionGroup: (fingerprint: string) =>
    get<ExceptionGroup>(`/api/exception-groups/${encodeURIComponent(fingerprint)}`),
  // v0.9.463 (dürüstlük A11) — zarf: scanned/scanCapped ile boş liste
  // "örnek yok" mu "aday penceresi yetmedi" mi ayırt edilir.
  // v0.9.795 — tarama partili; scanned KÜMÜLATİF, scanCapped yalnız 5000
  // aday tavanına çarpınca true, windowExhausted grubun kendi penceresinin
  // sonuna kadar okunduğunu söyler (dürüst-boş).
  exceptionGroupSamples: (fingerprint: string, limit = 10) =>
    get<{ samples: ExceptionSample[]; scanned: number; scanCapped: boolean; windowExhausted?: boolean } | null>(`/api/exception-groups/${fingerprint}/samples?limit=${limit}`),
  // v0.10.2529 — tam oluşum listesi (sayfalı, en yeni önce; imleç before + beforeId).
  exceptionGroupSamplePage: (fingerprint: string, p: { before?: number; beforeId?: string; limit?: number; traced: boolean }, signal?: AbortSignal) =>
    get<import('./types').ExceptionSamplePage>(`/api/exception-groups/${encodeURIComponent(fingerprint)}/samples-page?${qs({
      before: p.before ? String(p.before) : undefined, beforeId: p.beforeId, limit: p.limit ? String(p.limit) : undefined, traced: p.traced ? '1' : '0',
    })}`, signal),
  // v0.10.138 — hata grubunun pod/node dağılımı (entity katmanı; 404 disabled → panel gizli).
  exceptionGroupPods: (fingerprint: string, signal?: AbortSignal) =>
    get<import('./types').ExceptionPodsResponse>(`/api/exception-groups/${encodeURIComponent(fingerprint)}/pods`, signal),
  exceptionGroupOccurrences: (fingerprint: string) =>
    get<OccurrencePoint[] | null>(`/api/exception-groups/${fingerprint}/occurrences`),
  // v0.9.252 — bulk sibling. One request, one audit row, one set of
  // cache invalidations for a whole triage gesture; returns partial
  // counts so the UI can report "42 acknowledged, 3 failed".
  setExceptionGroupStatesBulk: (fingerprints: string[], state: ExceptionGroupState) =>
    request<{ applied: number; failed: number }>(`/api/exception-groups/state`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ fingerprints, state }),
    }),
  setExceptionGroupState: (fingerprint: string, state: ExceptionGroupState) =>
    request<void>(`/api/exception-groups/${fingerprint}/state`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ state }),
    }),
  assignExceptionGroup: (fingerprint: string, assignee: string) =>
    request<void>(`/api/exception-groups/${fingerprint}/assign`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ assignee }),
    }),

  // env (v0.8.387) — the global Topbar picker, service-scoped on
  // problems: the server keeps rows whose service ran in the env in
  // the last hour (plus service-less global alerts).
  // v0.9.455 — dürüstlük zarfı: {items,total,truncated}. total=-1 =
  // bilinmiyor (takım/cluster daraltması SQL COUNT'a inemiyor).
  problems: (params: { status?: string; service?: string; severity?: string; priority?: string[]; ownerTeam?: string; sreTeam?: string; env?: string; cluster?: string; limit?: number }) =>
    get<{ items: Problem[]; total: number; truncated: boolean } | null>(`/api/problems?${qs({ ...params, priority: params.priority?.join(',') })}`),
  // v0.5.398 — sidebar-badge count endpoint. Returns just the
  // matching row count, no rows. Replaces the prior approach
  // of fetching limit=200 and counting the array — the badge
  // capped at 200 silently on installs with >200 open problems.
  problemsCount: (params: { status?: string; service?: string; severity?: string; env?: string } = {}) =>
    get<{ count: number }>(`/api/problems/count?${qs(params)}`),
  // v0.9.825 — bildirim derin linkinin TEKİL okuma ucu.
  //
  // Liste ucu "herhangi bir durumdan en yeni 200" penceresi; bildirim
  // gönderilen problem çoğu zaman çözülür ve o pencereden düşer, yani
  // e-postadaki bağlantı tam da en çok gerektiği anda "not found"
  // diyordu. Bu uç kaydı kimlikten okur (problems FINAL, 90g TTL).
  //
  // 404 = kayıt GERÇEKTEN yok → null. Bu bir hata DEĞİL, dürüst bir boş
  // durum; çağıran boş ekranı çizer. Başka her hata (500, ağ, timeout)
  // fırlatır — "sunucu bozuk" ile "kayıt yok"un ayrılması düzeltmenin
  // bütün amacı, ikisini tek dala toplamak hatayı geri getirirdi.
  problem: async (id: string): Promise<Problem | null> => {
    try {
      return await get<Problem>(`/api/problems/${encodeURIComponent(id)}`);
    } catch (err) {
      if (err instanceof Error && err.message.startsWith('HTTP 404')) return null;
      throw err;
    }
  },
  // v0.9.550 — evaluator kalp atışı (worker pod'u Redis'e yazar,
  // API okur). Filtre YOK: sağlık her filtreden bağımsızdır ve
  // parametre eklemek gereksiz cache parçalanması olurdu.
  evaluatorHealth: () => get<EvaluatorHealth>('/api/problems/evaluator'),

  // v0.10.201 — ROLLOUTS (rollouts.go). Liste/istatistik signal taşır (cancellation.test.ts).
  // v0.10.1267 — sort/dir: sunucu sıralaması (beyaz liste; yoksa started_at DESC).
  rollouts: (p: { from: number; to: number; cluster?: string; namespace?: string; workload?: string; status?: string; kind?: string; limit?: number; sort?: string; dir?: string }, signal?: AbortSignal) =>
    get<import('./types').RolloutListResponse>(`/api/rollouts?from=${p.from}&to=${p.to}${amp(qs({ cluster: p.cluster, namespace: p.namespace, workload: p.workload, status: p.status, kind: p.kind, limit: p.limit, sort: p.sort, dir: p.dir }))}`, signal),
  rolloutStats: (p: { from: number; to: number; cluster?: string; namespace?: string; workload?: string; topN?: number }, signal?: AbortSignal) =>
    get<import('./types').RolloutStats>(`/api/rollouts/stats?from=${p.from}&to=${p.to}${amp(qs({ cluster: p.cluster, namespace: p.namespace, workload: p.workload, topN: p.topN }))}`, signal),
  // v0.10.1420 — Workload seçicisinin SUNUCU araması (rollout_workloads.go; tam katalog asla çekilmez).
  rolloutWorkloads: (p: { q: string; from: number; to: number; cluster?: string; namespace?: string; limit?: number }, signal?: AbortSignal) =>
    get<import('./types').RolloutWorkloadNamesResponse>(`/api/rollouts/workloads?from=${p.from}&to=${p.to}${amp(qs({ q: p.q || undefined, cluster: p.cluster, namespace: p.namespace, limit: p.limit }))}`, signal),
  // admin ucu (koşu hatası ham CH dizesi taşıyabilir); sunucu camelCase/ms yazar
  rolloutRuns: (signal?: AbortSignal) =>
    get<import('./types').RolloutRunsResponse>('/api/rollouts/runs', signal),
  // v0.10.984 — 6 parçalı (rollout_events) kimlik kind + incarnationAt + generation taşır; 5 parçalı eski kimlik aynen.
  rolloutDetail: (p: import('./rolloutRow').RolloutIdParam, signal?: AbortSignal) =>
    get<import('./types').RolloutDetail>('generation' in p
      ? `/api/rollout/detail?cluster=${encodeURIComponent(p.clusterId)}&namespace=${encodeURIComponent(p.namespace)}&kind=${encodeURIComponent(p.kind)}&workload=${encodeURIComponent(p.workload)}&incarnationAt=${p.incarnationAt}&generation=${p.generation}`
      : `/api/rollout/detail?cluster=${encodeURIComponent(p.clusterId)}&namespace=${encodeURIComponent(p.namespace)}&workload=${encodeURIComponent(p.workload)}&revision=${encodeURIComponent(p.revision)}&startedAt=${p.startedAt}`, signal),
  // v0.10.981 — servis GitOps sekmesi (service_gitops.go): iş yükleri + Argo uygulamaları + rollout'lar.
  serviceGitOps: (svc: string, signal?: AbortSignal) =>
    get<import('./types').ServiceGitOpsResponse>(`/api/services/${encodeURIComponent(svc)}/gitops`, signal),
  // v0.10.2039 — servis sağlık kontrolü (service_healthcheck.go): yalnız kullanıcı tetikleyince koşar.
  serviceHealthcheck: (svc: string, p: { env?: string; window?: string }, signal?: AbortSignal) =>
    get<import('./types').HealthcheckResult>(`/api/services/${encodeURIComponent(svc)}/healthcheck?${qs(p)}`, signal),
  rolloutSettings: () => get<import('./types').RolloutSettingsResponse>('/api/settings/rollouts'),
  putRolloutSettings: (cfg: import('./types').RolloutSettings) =>
    request<import('./types').RolloutSettingsResponse>('/api/settings/rollouts', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg),
    }),

  // ── SLOs ─────────────────────────────────────────────────────────────────
  listSLOs: () => get<SLORow[] | null>('/api/slos'),
  // Per-day burn-rate timeseries — drives the sparkline on
  // /slos (v0.5.150). 60s server cache.
  sloBurnSeries: (id: string, days = 7) =>
    get<{
      series: Array<{ time: number; total: number; good: number; burnRate: number }>;
      days: number;
    }>(`/api/slos/${id}/burn-series?days=${days}`),
  // v0.6.30 — burn-down forecast. window default 1h.
  sloForecast: (id: string, window = '1h') =>
    get<{
      burnRate: number;
      burnWindowSec: number;
      budgetRemaining: number;
      hoursToExhaust: number;
      willBreachWithin24h: boolean;
      safeBurn: boolean;
    }>(`/api/slos/${id}/forecast?window=${window}`),
  createSLO: (o: Omit<SLO, 'id' | 'createdAt'>) =>
    request<SLO>('/api/slos', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(o),
    }),
  deleteSLO: (id: string) =>
    request<void>(`/api/slos/${id}`, { method: 'DELETE' }),
  // Auto-create SLOs from 7d telemetry baseline (v0.5.147).
  // dryRun=true returns suggestions without writing; default
  // commits each non-skipped suggestion + audits the operation.
  autocreateSLOs: (dryRun: boolean) =>
    request<{
      suggestions: Array<{
        service: string;
        sliType: string;
        target: number;
        thresholdMs?: number;
        windowDays: number;
        baselineSli?: number;
        baselineMs?: number;
        reason: string;
        created: boolean;
        skipped?: string;
      }>;
      dryRun: boolean;
    }>(`/api/slos/autocreate${dryRun ? '?dry_run=1' : ''}`, { method: 'POST' }),

  // ── Dashboards ───────────────────────────────────────────────────────────
  listDashboards: () => get<DashboardSummary[] | null>('/api/dashboards'),
  getDashboard:   (id: string, signal?: AbortSignal) => get<Dashboard>(`/api/dashboards/${id}`, signal),
  createDashboard: (d: Omit<Dashboard, 'id' | 'createdAt' | 'updatedAt'>) =>
    request<Dashboard>('/api/dashboards', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(d),
    }),
  // v0.10.2000 (Faz 3 dilim 3.10) — ifUpdatedAt: yüklenen sürüm; sunucu başka
  // biri kaydettiyse 409 döner (lib/dashboardEdit isDashboardConflict).
  updateDashboard: (id: string, d: Omit<Dashboard, 'id' | 'createdAt' | 'updatedAt'> & { ifUpdatedAt?: number }) =>
    request<Dashboard>(`/api/dashboards/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(d),
    }),
  // v0.10.1996 (Faz 3 dilim 3.2) — liste kolonları: son düzenleyen (audit_log,
  // paylaşılan, 60 sn önbellek) + kişisel son görüntülenenler (saved_views).
  dashboardEditors: (signal?: AbortSignal) =>
    get<{ editors: import('./types').DashboardEditor[] }>('/api/dashboards/editors', signal),
  dashboardRecent: (signal?: AbortSignal) =>
    get<import('./types').DashboardRecentResponse>('/api/dashboards/recent', signal),
  recordDashboardView: (id: string) =>
    request<{ ok: boolean }>('/api/dashboards/recent', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    }),
  // v0.10.1997 (Faz 3 dilim 3.3) — şablon galerisi + ön kontrol; kurulum editor+.
  dashboardTemplates: (signal?: AbortSignal) =>
    get<import('./types').DashboardTemplatesResponse>(withMetricSource('/api/dashboards/templates'), signal),
  createDashboardFromTemplate: (id: string) =>
    request<Dashboard>('/api/dashboards/from-template', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id }),
    }),
  deleteDashboard: (id: string) =>
    request<void>(`/api/dashboards/${id}`, { method: 'DELETE' }),
  // v0.10.1443 — sohbetten dashboard (dashboard_panels_routes.go): sunucu
  // PromQL'i yeniden doğrular, tekrarı atlar (skipped[]), ad çakışmasını çözer.
  appendDashboardPanels: (id: string, body: import('./types').DashboardPanelsRequest) =>
    request<import('./types').DashboardPanelsResult>(`/api/dashboards/${encodeURIComponent(id)}/panels`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  createDashboardFromChat: (body: import('./types').DashboardPanelsRequest) =>
    request<import('./types').DashboardPanelsResult>('/api/dashboards/from-chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),

  alertRules: () => get<AlertRule[] | null>('/api/alert-rules'),
  // v0.9.1109 — /alerts satır rozeti: kural başına açık problem sayısı.
  problemRuleCounts: () => get<{ counts: Record<string, number> } | null>('/api/problems/rule-counts'),
  // v0.10.1064 — alarm problemi detayının grafiği: kuralın metriği,
  // değerlendiricinin penceresiyle. toNs yok = sunucu "şimdi" (açık problem).
  alertRuleSeries: (p: { ruleId: string; service: string; metric: string; fromNs: number; toNs?: number }, signal?: AbortSignal) =>
    get<import('./types').AlertRuleSeries>(
      `/api/alert-rules/${encodeURIComponent(p.ruleId)}/series?service=${encodeURIComponent(p.service)}` +
        `&metric=${encodeURIComponent(p.metric)}&from=${p.fromNs}${p.toNs ? `&to=${p.toNs}` : ''}`,
      signal),
  // v0.10.1489 — kural taslağının önizleme dizisi: değerlendiricinin kaynağı
  // (VM örneklenmemiş / span) ve taslağın penceresiyle; cevap `source` taşır.
  alertPreviewSeries: (p: { service: string; metric: string; windowSec: number; fromNs: number; toNs: number }, signal?: AbortSignal) =>
    get<import('./types').AlertRuleSeries>(
      `/api/alert-rules/preview-series?service=${encodeURIComponent(p.service)}&metric=${encodeURIComponent(p.metric)}` +
        `&windowSec=${p.windowSec}&from=${p.fromNs}&to=${p.toNs}`,
      signal),
  alertBaseline: (params: { service?: string; metric: string; comparator?: string; windowSec?: number }) => {
    const qs = new URLSearchParams();
    if (params.service)    qs.set('service',    params.service);
    qs.set('metric', params.metric);
    if (params.comparator) qs.set('comparator', params.comparator);
    if (params.windowSec)  qs.set('windowSec',  String(params.windowSec)); // v0.10.1489 — kaynak kararının girdisi
    return get<{
      metric: string; service: string;
      p50: number; p95: number; p99: number;
      max: number; mean: number;
      sampleCount: number; windowSec: number;
      /** v0.10.877 — oran/sayı dağılımlarının kova genişliği (300 = 5 dk); gecikme 0. */
      bucketSec?: number;
      suggestedWarning: number; suggestedCritical: number;
      /** v0.10.1489 — dağılımın kaynağı = değerlendiricinin kaynağı. */
      source?: import('./types').AlertSourceInfo;
    }>(`/api/alert-rules/baseline?${qs.toString()}`);
  },
  // vm_metric kuralı: taslağın son 24 saatlik simülasyonu (yazmaz) + son değerlendirme durumu.
  alertMetricPreview: (rule: Partial<AlertRule>, signal?: AbortSignal) =>
    request<import('./types').MetricRulePreview>('/api/alert-rules/metric-preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
      signal,
    }),
  alertTracePreview: (rule: Partial<AlertRule>, signal?: AbortSignal) =>
    request<import('./types').TraceRulePreview>('/api/alert-rules/trace-preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
      signal,
    }),
  alertTraceStatus: () => get<import('./types').TraceRuleStatuses>('/api/alert-rules/trace-status'),
  alertMetricStatus: () => get<import('./types').MetricRuleStatuses>('/api/alert-rules/metric-status'),
  createAlertRule: (rule: Partial<AlertRule>) =>
    request<AlertRule>('/api/alert-rules', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
    }),
  updateAlertRule: (id: string, rule: Partial<AlertRule>) =>
    request<AlertRule>(`/api/alert-rules/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rule),
    }),
  deleteAlertRule: (id: string) =>
    request<void>(`/api/alert-rules/${id}`, { method: 'DELETE' }),
  enableAlertRule: (id: string) =>
    request<void>(`/api/alert-rules/${id}/enable`, { method: 'POST' }),
  disableAlertRule: (id: string) =>
    request<void>(`/api/alert-rules/${id}/disable`, { method: 'POST' }),
  // ES Watcher import (Faz-1) — `watchText` is the operator's LITERAL
  // textarea paste: the raw string travels verbatim inside a JSON
  // string (review F5 — a client-side parse→stringify round-trip
  // silently rounds integers above 2^53 and reformats the
  // definition). The server normalizes Kibana DevTools
  // """triple-quoted""" strings and stores the normalized JSON.
  // dryRun previews the mapping report without persisting anything.
  importWatcher: (body: { name: string; watchText: string; dryRun: boolean }) =>
    request<WatcherImportResult>('/api/watchers/import', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  // /watchers page (v0.9.196) — per-rule problems rollup for the list
  // (60s server cache) + one rule's fire/notify/resolve history for
  // the drawer (30s server cache; fetch on OPEN only, never per-row).
  watchersSummary: () =>
    get<Record<string, WatcherSummaryEntry>>('/api/watchers/summary'),
  watcherHistory: (id: string) =>
    get<WatcherHistory>(`/api/watchers/${encodeURIComponent(id)}/history`),

  // ── Runbooks (v0.7.0) ──────────────────────────────────────────────────────
  runbooks: () => get<Runbook[] | null>('/api/runbooks'),
  runbook: (id: string) => get<Runbook>(`/api/runbooks/${id}`),
  createRunbook: (rb: Partial<Runbook>) =>
    request<Runbook>('/api/runbooks', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rb),
    }),
  updateRunbook: (id: string, rb: Partial<Runbook>) =>
    request<Runbook>(`/api/runbooks/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(rb),
    }),
  deleteRunbook: (id: string) =>
    request<void>(`/api/runbooks/${id}`, { method: 'DELETE' }),
  enableRunbook: (id: string) =>
    request<void>(`/api/runbooks/${id}/enable`, { method: 'POST' }),
  disableRunbook: (id: string) =>
    request<void>(`/api/runbooks/${id}/disable`, { method: 'POST' }),
  // Runbook executions (v0.7.0)
  executeRunbook: (id: string, problemId?: string) =>
    request<RunbookExecution>(`/api/runbooks/${id}/execute`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(problemId ? { problemId } : {}),
    }),
  runbookExecutions: (params?: { runbookId?: string; status?: string; problemId?: string; limit?: number }) => {
    const qs = new URLSearchParams();
    if (params?.runbookId) qs.set('runbookId', params.runbookId);
    if (params?.status)    qs.set('status', params.status);
    if (params?.problemId) qs.set('problemId', params.problemId);
    if (params?.limit)     qs.set('limit', String(params.limit));
    const q = qs.toString();
    return get<RunbookExecution[] | null>(`/api/runbooks/executions${q ? '?' + q : ''}`);
  },
  runbookExecution: (execId: string) =>
    get<RunbookExecution>(`/api/runbooks/executions/${execId}`),
  runbookStepAction: (execId: string, stepId: string, action: 'complete' | 'skip' | 'fail', note?: string) =>
    request<RunbookExecution>(`/api/runbooks/executions/${execId}/steps/${stepId}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action, note }),
    }),
  cancelRunbookExecution: (execId: string) =>
    request<RunbookExecution>(`/api/runbooks/executions/${execId}/cancel`, { method: 'POST' }),

  // ── Auth ─────────────────────────────────────────────────────────────────
  authConfig: () => get<AuthConfigResponse>('/api/auth/config'),
  // v0.10.1907 — kimliksiz Login özeti (anlık görüntü; istek CH/VM'ye gitmez).
  loginSummary: (signal?: AbortSignal) => get<LoginSummary>('/api/public/login-summary', signal),
  login: (email: string, password: string) =>
    request<LoginResponse>('/api/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password }),
    }),
  // v0.10.1192 — SSO girişinde sunucu IdP çıkış adresini `redirect` ile döner
  // (Keycloak end_session_endpoint); yerel girişte yalnız status.
  logout: () => request<{ status: string; redirect?: string }>('/api/auth/logout', { method: 'POST' }),
  me:     () => request<AuthUser>('/api/auth/me'),
  // v0.10.1375 — SPA açılış kontrolü: kimliksizken de 200 döner
  // ({authenticated:false}); giriş sayfasında kırmızı 401 olmaz ve küresel
  // unauthorized işleyicisi tetiklenmez. me() 401 sözleşmesiyle aynen kalır.
  session: () => request<AuthSessionResponse>('/api/auth/session'),
  changeOwnPassword: (currentPassword: string, newPassword: string) =>
    request<void>('/api/auth/password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ currentPassword, newPassword }),
    }),

  // ── Settings + notification channels (admin) ─────────────────────────────
  ldapInspect: (username: string) =>
    get<{
      dn: string; deepestOu: string; team: string;
      attributes: Record<string, string[]>;
      // v0.8.523 — attribute başına tıkla-seç ekip adayları.
      teamCandidates?: Record<string, { pattern: string; extracted: string; label: string }[]>;
    }>(
      `/api/settings/ldap/inspect?username=${encodeURIComponent(username)}`),
  getTeamContacts: () => get<import('./types').TeamContacts>('/api/settings/team-contacts'),
  // v0.9.427 — LDAP↔telemetri takım alias tablosu.
  getTeamAliases: () => get<import('./types').TeamAliases>('/api/settings/team-aliases'),
  putTeamAliases: (ta: import('./types').TeamAliases) =>
    request<import('./types').TeamAliases>('/api/settings/team-aliases', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(ta),
    }),
  putTeamContacts: (tc: import('./types').TeamContacts) =>
    request<import('./types').TeamContacts>('/api/settings/team-contacts', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(tc),
    }),
  getSMTP:    () => get<SMTPSettings>('/api/settings/smtp'),
  putSMTP:    (s: SMTPSettings) =>
    request<SMTPSettings>('/api/settings/smtp', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }),
  testSMTP:   (recipient: string) =>
    request<{ status: string }>('/api/settings/smtp/test', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ recipient }),
    }),
  listChannels:  () => get<NotificationChannel[] | null>('/api/channels'),
  createChannel: (c: Omit<NotificationChannel, 'id' | 'createdAt'>) =>
    request<NotificationChannel>('/api/channels', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  updateChannel: (id: string, c: Omit<NotificationChannel, 'id' | 'createdAt'>) =>
    request<NotificationChannel>(`/api/channels/${id}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c),
    }),
  deleteChannel: (id: string) =>
    request<void>(`/api/channels/${id}`, { method: 'DELETE' }),
  testChannel:   (id: string) =>
    request<{ status: string }>(`/api/channels/${id}/test`, { method: 'POST' }),
  // Dispatch health per (kind, name), 30-day lookback, server-cached 60s.
  // `refresh` bypasses that cache — used right after a Test send so the
  // badge reflects the probe immediately instead of up to a minute later.
  channelHealth: (refresh = false) =>
    get<ChannelHealthRow[] | null>(`/api/notify/channels/health${refresh ? '?refresh=1' : ''}`),

  // ── User management (admin) ──────────────────────────────────────────────
  listUsers: () => get<UserRow[] | null>('/api/users'),
  // v0.10.1731 — kullanıcı detay sayfası (admin): satır + LDAP grupları.
  getUser: (id: string) =>
    get<import('./types').UserDetail>(`/api/users/${encodeURIComponent(id)}`),
  // v0.10.1731 — "Rolü AD'ye geri ver": rol kilidi kalkar, sonraki LDAP
  // girişinde rol yine AD grup eşlemesinden gelir (audit: user.role_unlock).
  // v0.10.1734 — Yetkiler + Bildirimler sekmeleri (admin).
  getUserAccess: (id: string) =>
    get<import('./types').UserAccess>(`/api/users/${encodeURIComponent(id)}/access`),
  // v0.10.1733 — "AD ile denetle" (admin bind ile yeniden oku, fark, audit).
  checkUserDirectory: (id: string) =>
    request<import('./types').UserDirectoryCheck>(`/api/users/${encodeURIComponent(id)}/directory-check`, { method: 'POST' }),
  // v0.10.1733 — Dizin sekmesi (60 sn sunucu önbelleği) ve Organizasyon (10 dk).
  getUserDirectory: (id: string) =>
    get<import('./types').UserDirectoryAttributes>(`/api/users/${encodeURIComponent(id)}/directory`),
  getUserOrg: (id: string) =>
    get<import('./types').UserOrgChart>(`/api/users/${encodeURIComponent(id)}/org`),
  clearUserRoleLock: (id: string) =>
    request<{ id: string; roleLocked: boolean }>(`/api/users/${encodeURIComponent(id)}/role-lock`, { method: 'DELETE' }),
  // v0.10.1736 — "Kim çevrimiçi" (her rol; 15 sn paylaşılan sunucu önbelleği).
  presenceOnline: () => get<import('./types').OnlineUser[] | null>('/api/presence/online'),
  presencePages: () => get<Record<string, import('./types').PresencePage> | null>('/api/presence/pages'), // v0.10.2601 — yalnız admin
  // List active users whose team matches. Returns a slim
  // directory shape (no password hash, no auth provider) and
  // is open to any authenticated user (not admin-gated).
  // Used by the team chips on the Service detail page so an
  // operator can see who's on the owning team in a popover.
  usersByTeam: (team: string) =>
    get<{ id: string; email: string; role: string; team: string }[] | null>(
      `/api/users/by-team?team=${encodeURIComponent(team)}`),

  // Problem motoru v2 (docs/anomaly/problem-motoru-v2.md) — admin.
  problemEngine: () => get<ProblemEngineSetting>('/api/admin/problem-engine'),
  problemEngineReport: () => get<ProblemEngineReport | null>('/api/admin/problem-engine/shadow'),
  // detect verilmezse sunucu kayıtlı değeri korur.
  saveProblemEngine: (s: ProblemEngineSetting) =>
    request<ProblemEngineSetting>('/api/admin/problem-engine', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(s),
    }),
  // Maintenance windows — admin-only CRUD. While active,
  // notifications matching (service, severity) are silenced;
  // problems still open + auto-resolve as usual so the
  // post-window timeline review is intact.
  listMaintenanceWindows: (includeDisabled = false) =>
    get<MaintenanceWindow[] | null>(
      `/api/maintenance-windows${includeDisabled ? '?all=1' : ''}`),
  // Tekrarlayan pencerede startAt/endAt GÖNDERİLMEZ (sunucu kuraldan hesaplar; birlikte 400).
  createMaintenanceWindow: (body: {
    service: string; severity?: string; reason?: string;
  } & ({ startAt: number; endAt: number } | { recurrence: MaintenanceRecurrence })) =>
    request<MaintenanceWindow>('/api/maintenance-windows', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    }),
  // Yalnız hesap, yazmaz: süren + sonraki açılışlar, en çok üç.
  previewMaintenanceWindow: (recurrence: MaintenanceRecurrence, signal?: AbortSignal) =>
    request<{ occurrences: MaintenanceOccurrence[] }>('/api/maintenance-windows/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ recurrence }),
      signal,
    }),
  deleteMaintenanceWindow: (id: string) =>
    request<void>(`/api/maintenance-windows/${id}`, { method: 'DELETE' }),
  createUser: (email: string, password: string, role: Role, team?: string) =>
    request<AuthUser>('/api/users', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password, role, team: team ?? '' }),
    }),
  deleteUser: (id: string) =>
    request<void>(`/api/users/${id}`, { method: 'DELETE' }),
  // v0.10.1558 — engelle / engeli kaldır (admin, audit'li). Sunucu kendini
  // ve son aktif admini engellemeyi reddeder.
  blockUser: (id: string) =>
    request<void>(`/api/users/${id}/block`, { method: 'POST' }),
  unblockUser: (id: string) =>
    request<void>(`/api/users/${id}/unblock`, { method: 'POST' }),
  // setUserRole flips a user to admin / editor / viewer.
  // Server refuses to demote the last admin so the system
  // can't lock itself out.
  setUserRole: (id: string, role: Role) =>
    request<AuthUser>(`/api/users/${id}/role`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ role }),
    }),
  // setUserTeam updates the team label. Empty string clears.
  setUserTeam: (id: string, team: string) =>
    request<{ team: string }>(`/api/users/${id}/team`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ team }),
    }),
  resetUserPassword: (id: string, password: string) =>
    request<void>(`/api/users/${id}/password`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password }),
    }),
  // Admin "factory reset" — TRUNCATE all observability data (config preserved).
  // v0.10.2632 — a factory reset runs minutes of ON CLUSTER TRUNCATEs and
  // the gateway cut the waiting request ("gateway timeout", result lost).
  // The POST now only STARTS the run (or reports the one in flight) and
  // answers at once; progress and the result come from the status read.
  purgeTelemetry: () =>
    request<PurgeStatus>('/api/admin/purge-telemetry', { method: 'POST' }),
  purgeTelemetryStatus: () =>
    request<PurgeStatus>('/api/admin/purge-telemetry/status'),
  // setUserCustomRole assigns or clears the custom-role pointer
  // (v0.5.251). Only valid when the base role is viewer; server
  // rejects with 400 otherwise. Empty string clears.
  setUserCustomRole: (id: string, customRole: string) =>
    request<{ customRole: string }>(`/api/users/${id}/custom-role`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ customRole }),
    }),
  // Custom-role catalog (admin only). The /api/admin/pages endpoint
  // is the single source of truth for what page IDs are pickable —
  // the Settings → Roles checkbox grid is populated from it.
  listCustomRoles: () =>
    request<{ roles: CustomRole[] }>(`/api/admin/custom-roles`),
  upsertCustomRole: (role: CustomRole) =>
    request<CustomRole>(`/api/admin/custom-roles`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(role),
    }),
  deleteCustomRole: (name: string) =>
    request<void>(`/api/admin/custom-roles/${encodeURIComponent(name)}`, {
      method: 'DELETE',
    }),
  listAvailablePages: () =>
    request<{ pages: AvailablePage[] }>(`/api/admin/pages`),
  // v0.5.329 — ClickHouse self-stats: slow queries, in-flight
  // merges, part hotspots, replication lag. Powers /admin/clickhouse.
  clickhouseHealth: () =>
    get<{
      slowQueries: Array<{ query: string; elapsedMs: number; memoryMb: number; readRows: number; resultRows: number; eventTimeNs: number; user: string }> | null;
      merges:      Array<{ database: string; table: string; elapsedSec: number; progressPct: number; rowsRead: number; mergedSizeBytes: number }> | null;
      partHotspots: Array<{ database: string; table: string; parts: number; rowsTotal: number; bytesTotal: number }> | null;
      replicationLag?: Array<{ database: string; table: string; queueSize: number; absoluteDelaySec: number }> | null;
      generatedAt: number;
    }>(`/api/admin/clickhouse`),
  // v0.9.494 — koordinatör dağılımı. Hangi CH node'u kaç sorgunun
  // GİRİŞ NOKTASI oldu (system.query_log is_initial_query=1).
  // Taramanın nerede yapıldığını değil, fan-out + merge + final
  // aggregation yükünün nerede biriktiğini ölçer. windowS yalnız
  // sabit basamaklardan gelir (1h/6h/24h) — sunucu cache anahtarına
  // giren her parametrenin kardinalitesi sınırlı olmalı (v0.8.270).
  // v0.9.543 — node iş dağılımı: CPU · merge · insert · fetch host
  // başına, HAM kümülatif. Pencereyi istemci açar (lib/chNodeWork):
  // 5 günlük ortalama son saatlerdeki rejim değişimini seyreltiyor.
  // v0.10.683 — mimari denetim (646) öneri 1/2/8 ölçümleri: host bazında
  // parça baskısı, DelayedInserts/RejectedInserts, async tamponlar, insert
  // boyutu (query_log açıksa). Sunucu 30 s cache.
  chMeasure: () => get<CHMeasureResponse>('/api/admin/clickhouse/measure'),
  // v0.10.712 — trace kök kapsaması (isteğe bağlı; 5 dk..1 sa).
  chRootCoverage: (rangeS: number, signal?: AbortSignal) =>
    get<import('./types').CHRootCoverageResponse>(`/api/admin/clickhouse/root-coverage?range_s=${rangeS}`, signal),
  // v0.10.762 — Sarkan MV onarım sihirbazı: tespit (önbelleksiz) + node'a özel onarım (audit'li).
  chDanglingMVs: (signal?: AbortSignal) =>
    get<import('./types').CHDanglingMVResponse>('/api/admin/clickhouse/dangling-mv', signal),
  // v0.10.825 — peer: EKRANDA "Eşten kur" yazıyorsa true. Sunucu aynı shard'da
  // Replicated eş çözemezse istek 409 ile REDDEDİLİR; sessizce DROP + kanonik
  // CREATE'e (tarihçe sıfırlanır) düşmez — operatör o eylemi görmedi.
  chDanglingMVRepair: (host: string, view: string, peer: boolean) =>
    request<import('./types').CHDanglingMVRepairResult>('/api/admin/clickhouse/dangling-mv/repair', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, view, peer }),
    }),
  // v0.10.825 — MV onarımı: bu host'ta DROP TABLE <view> SYNC + kanonik DDL (ON CLUSTER'sız).
  // Sarkan · düz · eksik üç durumu da kapsar; confirm:true zorunlu (uç DDL koşar), uzun DDL için timeoutMs.
  chMVRebuild: (host: string, view: string) =>
    request<import('./types').CHMVRebuildResult>('/api/admin/clickhouse/dangling-mv/rebuild', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, view, confirm: true }), timeoutMs: 300_000,
    }),
  // v0.10.835 — hedef uuid onarımı (ŞEKİL-1: MV hedefini ÇÖZEMİYOR, ingest o host'ta düşüyor).
  // YARIM bir onarımın KOŞAN adımları 409 gövdesinde döner; çağıran onları apiErrorDetail ile okur.
  // peer: EKRANDA hangi dal yazıyorsa (eşten → tarihçe gelir / kanonik → tarihçe SIFIR); sunucu
  // sözü tutamıyorsa 409 ile REDDEDER, sessizce öteki dala düşmez. dropEmpty: `.inner_id.<view uuid>`
  // adını tutan BOŞ tablonun düşürülmesine AYRI onay — dolu tabloda sunucu yine reddeder.
  chMVTargetRepair: (host: string, view: string, peer: boolean, dropEmpty: boolean) =>
    request<import('./types').CHMVTargetRepairResult>('/api/admin/clickhouse/mv-target/repair', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, view, peer, dropEmpty, confirm: true }), timeoutMs: 300_000,
    }),
  // v0.10.830 — MV artığı temizliği: terfi öncesi ÇIPLAK MV (kaskadla gizli iç tablosunu da götürür,
  // `<mv>_local` çalışmaya devam eder) ve SAHİPSİZ iç tablo. İkisi de YALNIZ o host'ta koşar (ON CLUSTER yok),
  // confirm:true zorunlu, audit'e düşer. Öksüz ucu iç tablo ADI değil UUID alır — adı sunucu kurar.
  chMVLeftoverDropView: (host: string, view: string) =>
    request<import('./types').CHMVLeftoverResult>('/api/admin/clickhouse/mv-leftover/drop-view', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, view, confirm: true }), timeoutMs: 300_000,
    }),
  chMVLeftoverDropInner: (host: string, uuid: string) =>
    request<import('./types').CHMVLeftoverResult>('/api/admin/clickhouse/mv-leftover/drop-inner', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ host, uuid, confirm: true }), timeoutMs: 300_000,
    }),
  // ClickHouse sağlık kontrolü (salt okuma; sunucu 60 sn saklar, refresh zorlar).
  chHealthcheck: (refresh = false, signal?: AbortSignal) =>
    get<import('./types').CHHealthcheckResponse>(`/api/admin/clickhouse/healthcheck${refresh ? '?refresh=1' : ''}`, signal),
  // v0.10.791 — Replika tutarlılığı (Admin ClickHouse): küme geneli system.replicas/parts/macros + shard başına karar (30 sn cache; refresh zorlar).
  chReplicaConsistency: (refresh = false, signal?: AbortSignal) =>
    get<import('./types').CHReplicaConsistencyResponse>(`/api/admin/clickhouse/replica-consistency${refresh ? '?refresh=1' : ''}`, signal),
  // v0.10.820 — Replika onarımı: plan (salt okuma; eşten SHOW CREATE + yoklama) / apply (audit'li DDL) / cleanup (audit'li DROP _fix). Uzun DDL için timeoutMs.
  // v0.10.829 — mode: undefined = eşe katıl (820), 'seed' = ilk replikayı kur.
  // AYNI üç uç: kip gövdede, ikinci bir rota (ikinci kapı + ikinci audit) yok.
  chReplicaRepairPlan: (table: string, shard: number, host: string, mode?: import('./types').CHReplicaRepairMode) =>
    request<import('./types').CHReplicaRepairPlan>('/api/admin/clickhouse/replica-consistency/repair/plan', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ table, shard, host, ...(mode ? { mode } : {}) }), timeoutMs: 120_000,
    }),
  chReplicaRepairApply: (table: string, shard: number, host: string, mode?: import('./types').CHReplicaRepairMode) =>
    request<import('./types').CHReplicaRepairResult>('/api/admin/clickhouse/replica-consistency/repair/apply', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ table, shard, host, confirm: true, ...(mode ? { mode } : {}) }), timeoutMs: 600_000,
    }),
  chReplicaRepairCleanup: (table: string, shard: number, host: string) =>
    request<import('./types').CHReplicaRepairResult>('/api/admin/clickhouse/replica-consistency/repair/cleanup', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ table, shard, host, confirm: true }), timeoutMs: 300_000,
    }),
  // v0.10.965 — State tablolarının ZK yolu: plan (salt okuma; katı ölçüm + kapılar + ifadeler) /
  // apply (audit'li; seçilenler VERİSİYLE düşer, birleşik yolda kurulur). Sunucu apply'ı 12 dk
  // bütçeyle, istek iptalinden bağımsız koşar; istemci 13 dk bekler.
  chStatePathRebuildPlan: (tables: string[]) =>
    request<import('./types').CHStatePathRebuildPlan>('/api/admin/clickhouse/replica-consistency/state-paths/plan', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tables }), timeoutMs: 120_000,
    }),
  chStatePathRebuildApply: (req: import('./types').CHStatePathRebuildRequest) =>
    request<import('./types').CHStatePathRebuildResult>('/api/admin/clickhouse/replica-consistency/state-paths/apply', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...req, confirm: true }), timeoutMs: 780_000,
    }),
  // v0.10.757 — Trace hattı sağlığı (Admin ClickHouse): pod-içi ingest sayaçları + MV ölçüleri, bölüm başına hata.
  // raw=1 (v0.10.823) isteğe bağlı ham sayım; bayrak yalnız true ise yazılır
  // (false'ta URL — ve sunucu önbellek anahtarı — aynen eski hâlinde kalır).
  chTraceHealth: (rangeS: number, raw?: boolean, signal?: AbortSignal) =>
    get<import('./types').CHTraceHealthResponse>(`/api/admin/clickhouse/trace-health?range_s=${rangeS}${raw ? '&raw=1' : ''}`, signal),
  // v0.10.733 — kök tanımı (strict | entry); GET tüm roller, PUT admin.
  // v0.10.2466 — "Daha uzun bekle" tavanı (GET tüm roller, PUT admin).
  getTracesLongWait: (signal?: AbortSignal) =>
    get<import('./types').TracesLongWaitSettings>('/api/settings/traces-long-wait', signal),
  putTracesLongWait: (maxSec: number) =>
    request<import('./types').TracesLongWaitSettings>('/api/settings/traces-long-wait', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ maxSec }),
    }),
  // Sorgu güvenilirliği FAZ 1 — iki aşamalı span-metric ilk-N anahtarı + en az
  // çağrı eşiği (GET tüm roller, PUT admin; audit settings.update).
  getSpanMetricTopN: (signal?: AbortSignal) =>
    get<import('./types').SpanMetricTopNSettings>('/api/settings/span-metric-topn', signal),
  putSpanMetricTopN: (exact: boolean, minCalls: number) =>
    request<import('./types').SpanMetricTopNSettings>('/api/settings/span-metric-topn', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ exact, minCalls }),
    }),
  getTraceRootDef: (signal?: AbortSignal) =>
    get<import('./types').TraceRootDefSettings>('/api/settings/trace-root-def', signal),
  putTraceRootDef: (def: import('./types').TraceRootDef) =>
    request<import('./types').TraceRootDefSettings>('/api/settings/trace-root-def', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ def }),
    }),
  chNodeWork: () =>
    get<{
      nodes: import('./chNodeWork').NodeWorkRaw[];
      mode: 'cluster' | 'standalone';
      source: 'events' | 'none';
      shardsKnown: boolean;
      expectedNodes: number;
      note?: string;
      generatedAt: number;
    }>('/api/admin/clickhouse/nodework'),
  /** v0.9.613 — DDL kuyruğu teşhisi. Verdict + eylem cümlesi sunucudan. */
  chDDLQueue: () => get<import('./types').DDLQueueHealth>('/api/admin/clickhouse/ddl-queue'),

  // ── v0.9.770 — rollup kurulum sihirbazı ────────────────────────
  // Dördü de admin. Okumalar CACHE'SİZ (sunucu tarafında da): "Kur"a
  // bastıktan saniyeler sonra basılan "Yenile" bayat bir gövde
  // döndürürse operatör kurulumun tutmadığını sanar.
  /** Canlı durum: hangi rollup tablosu var, kaç satır, en eski ts. */
  // v0.10.134 — 0011 entity katmanı şeması sihirbazı (rollup aynası).
  entityLayerStatus: () =>
    get<import('./types').EntityLayerStatusResult>('/api/admin/entity-layer/status'),
  entityLayerPreflight: () =>
    get<import('./types').EntityLayerPreflightResult>('/api/admin/entity-layer/preflight'),
  entityLayerApply: (cluster: string) =>
    request<import('./types').RollupActionResult>('/api/admin/entity-layer/apply', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 330_000,
    }),
  entityLayerRollback: (cluster: string) =>
    request<import('./types').RollupActionResult>('/api/admin/entity-layer/rollback', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 200_000,
    }),
  // v0.10.197 — 0012 rollouts katmanı şeması sihirbazı (0011 aynası).
  // v0.10.252 — 0013 attr_function_id terfi kolonu sihirbazı (admin_function_id.go).
  functionIdColumnStatus: () =>
    get<import('./types').FunctionIDColumnStatusResult>('/api/admin/function-id-column/status'),
  functionIdColumnPreflight: () =>
    get<import('./types').FunctionIDColumnPreflightResult>('/api/admin/function-id-column/preflight'),
  functionIdColumnApply: (cluster: string) =>
    request<import('./types').RollupActionResult & { note?: string }>('/api/admin/function-id-column/apply', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 330_000, // sunucu bütçesi 5 dk (3 ON CLUSTER ifadesi)
    }),
  functionIdColumnMaterialize: (cluster: string) =>
    request<import('./types').RollupActionResult & { note?: string }>('/api/admin/function-id-column/materialize', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 150_000,
    }),
  functionIdColumnRollback: (cluster: string) =>
    request<import('./types').RollupActionResult>('/api/admin/function-id-column/rollback', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 200_000,
    }),
  // v0.10.2410 — 0017 attr_kvh ALIAS sihirbazı (admin_attr_kvh_alias.go; 0014 sihirbazının yerine).
  // v0.10.1226 — function_code biçim ölçümü (admin, 5 dk önbellek).
  functionCodeShape: () =>
    get<import('./types').FunctionCodeShapeReport>('/api/admin/function-code-shape'),
  attrKVHAliasStatus: () =>
    get<import('./types').AttrKVHAliasStatus>('/api/admin/attr-kvh-alias/status'),
  /** Bekleyen 0017 adımlarını arka planda koşar (sunucu: ön kontrol → 409). */
  attrKVHAliasRun: (materialize: boolean) =>
    request<import('./types').AttrKVHAliasStatus>('/api/admin/attr-kvh-alias/run', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ materialize }), timeoutMs: 60_000,
    }),
  // v0.10.2424 — arka plan MATERIALIZE işleri (admin_skipidx_materialize.go).
  skipMatStatus: () =>
    get<import('./types').SkipMatStatus>('/api/admin/skipidx-materialize/status'),
  skipMatAction: (action: 'retry' | 'cancel', id: string) =>
    request<import('./types').SkipMatStatus>(`/api/admin/skipidx-materialize/${action}`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id }),
    }),
  // Trace inceltme (admin_trace_thinning.go).
  traceThinningCoverage: () =>
    get<import('./types').TraceThinningCoverage>('/api/trace-thinning/coverage'),
  traceThinningStatus: () =>
    get<import('./types').TraceThinningStatus>('/api/admin/trace-thinning'),
  traceThinningSave: (settings: import('./types').TraceThinningSettings) =>
    request<import('./types').TraceThinningStatus>('/api/admin/trace-thinning/settings', {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(settings),
    }),
  // v0.10.2425 — spans.db_statement n-gram indeksi (admin_spans_ngram.go).
  spansNgramStatus: () =>
    get<import('./types').SpansNgramStatus>('/api/admin/spans-ngram/status'),
  spansNgramRun: (materialize: boolean) =>
    request<import('./types').SpansNgramStatus>('/api/admin/spans-ngram/run', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ materialize }), timeoutMs: 400_000,
    }),
  rolloutLayerStatus: () =>
    get<import('./types').RolloutLayerStatusResult>('/api/admin/rollout-layer/status'),
  rolloutLayerPreflight: () =>
    get<import('./types').RolloutLayerPreflightResult>('/api/admin/rollout-layer/preflight'),
  rolloutLayerApply: (cluster: string, withMV: boolean) =>
    request<import('./types').RollupActionResult & { withMV?: boolean }>('/api/admin/rollout-layer/apply', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster, withMV }), timeoutMs: 630_000, // sunucu bütçesi 10 dk (23 ON CLUSTER ifadesi)
    }),
  rolloutLayerRollback: (cluster: string) =>
    request<import('./types').RollupActionResult>('/api/admin/rollout-layer/rollback', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 200_000,
    }),
  // v0.10.960 — 0015 Rollouts v2 state tabloları (aynı kart, ayrı uçlar;
  // admin_rollout_layer.go). Ön kontrol İSTENEN küme için (boşsa sunucu
  // önerileni probe eder); apply sunucuda ön kontrolü yeniden koşar (409).
  rolloutV2LayerPreflight: (cluster?: string) => {
    const q = qs({ cluster: cluster?.trim() });
    return get<import('./types').RolloutV2LayerPreflightResult>(`/api/admin/rollout-layer/preflight-0015${q ? `?${q}` : ''}`);
  },
  rolloutV2LayerApply: (cluster: string) =>
    request<import('./types').RolloutV2LayerApplyResult>('/api/admin/rollout-layer/apply-0015', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster }), timeoutMs: 360_000, // sunucu: 45 s ön kontrol + 5 dk DDL (8 ON CLUSTER ifadesi)
    }),
  // Sekiz tabloyu VERİSİYLE düşürür; sunucu confirm:true'suz 400 döner.
  rolloutV2LayerRollback: (cluster: string) =>
    request<import('./types').RollupActionResult>('/api/admin/rollout-layer/rollback-0015', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster, confirm: true }), timeoutMs: 200_000, // sunucu 3 dk
    }),
  rollupStatus: () =>
    get<import('./types').RollupStatusResult>('/api/admin/rollup/status'),
  /** Ön kontrol — hiçbir şey yazmaz. Supported hükmü + gerekçe. */
  rollupPreflight: () =>
    get<import('./types').RollupPreflightResult>('/api/admin/rollup/preflight'),
  /** DDL'i koşar. İlk hatada durur — kaskad zaten çöker, 12 satır
   *  hata gerçek ilk nedeni gömerdi.
   *  timeoutMs 330s: ON CLUSTER DDL dağıtık kuyruğa girer ve her ifade
   *  distributed_ddl_task_timeout (varsayılan 180s) kadar bekleyebilir.
   *  Sunucu tarafı 5 dk'da keser; istemci ondan SONRA pes etmeli, yoksa
   *  operatör "zaman aşımı" görür ama DDL aslında koşmaya devam eder. */
  rollupApply: (cluster: string, target: import('./types').RollupTarget) =>
    request<import('./types').RollupActionResult>('/api/admin/rollup/apply', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster, target }),
      timeoutMs: 330_000,
    }),
  /** YALNIZ MV'leri düşürür (yazımı kes); tablolar ve veri kalır. */
  rollupRollback: (cluster: string, target: import('./types').RollupTarget) =>
    request<import('./types').RollupActionResult>('/api/admin/rollup/rollback', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cluster, target }),
      timeoutMs: 210_000,
    }),
  // v0.10.103 — /traces tarihçe geri doldurma sihirbazı. Preflight ölçer
  // (yazmaz); apply GÜN partition'ını düşürüp ham spans'ten yeniden kurar
  // (idempotens) — gövde açık onay ister.
  traceBackfillPreflight: () =>
    get<{ days: import('./types').TraceBackfillDay[] }>(`/api/admin/clickhouse/trace-backfill/preflight`),
  traceBackfillStatus: () =>
    get<import('./types').TraceBackfillRun>(`/api/admin/clickhouse/trace-backfill/status`),
  traceBackfillApply: (days: string[], parallel = 1) =>
    request<{ ok: boolean; days: number; parallel: number }>(`/api/admin/clickhouse/trace-backfill/apply`, {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ days, confirm: 'BACKFILL', parallel }),
    }),
  traceBackfillCancel: () =>
    request<{ ok: boolean }>(`/api/admin/clickhouse/trace-backfill/cancel`, { method: 'POST' }),
  chCoordinators: (windowS: number) =>
    get<{
      nodes: Array<{
        host: string; initial: number; selects: number; inserts: number; other: number;
        readRows: number; memoryMB: number; p50Ms: number; p95Ms: number;
        uptimeS?: number;
      }>;
      mode: 'cluster' | 'standalone';
      windowS: number;
      selectImbalance: number;
      insertImbalance: number;
      initialImbalance: number;
      // v0.9.502 — "query_log" (pencereli) | "events" (açılıştan beri
      // kümülatif) | "none" (ikisi de okunamadı). Prod'da query_log
      // çoğu kurulumda kapalı; UI hangi kaynağı okuduğunu söylemeli
      // yoksa kümülatif sayıyı pencereli sanır.
      source: 'query_log' | 'events' | 'none';
      note?: string;
      generatedAt: number;
    }>(`/api/admin/clickhouse/coordinators?windowS=${windowS}`),
  // Cluster membership — v0.5.253. Lists every replica that
  // wrote a heartbeat in the last 30s. Single-instance mode
  // returns one member; HA returns N. Cheap (single SCAN +
  // MGET); safe to poll at 5-10s in the admin page.
  listClusterMembers: () =>
    request<{ members: ClusterMember[]; selfId: string }>(`/api/admin/cluster`),
  // Pipeline rules — operator-defined drop / enrich applied
  // BEFORE the sampler at OTLP ingest (v0.5.263).
  listPipelineRules: () =>
    request<{ rules: PipelineRule[] }>(`/api/admin/pipeline-rules`),
  upsertPipelineRule: (r: PipelineRule) =>
    request<PipelineRule>(`/api/admin/pipeline-rules`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(r),
    }),
  deletePipelineRule: (id: string) =>
    request<void>(`/api/admin/pipeline-rules/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  // copilotNLToQuery — v0.5.255 natural-language → DSL converter.
  // Operator types "yesterday's slow checkouts"; we return the
  // filter set + time range the SPA applies to /explore. Server
  // validates ops + presets so a hallucinated payload never
  // reaches the FilterBuilder.
  copilotNLToQuery: (prompt: string) =>
    request<{
      filters: { k: string; op: string; v: string[] }[];
      range: { preset: string };
      explain: string;
      warning?: string;
      raw?: string;
    }>(`/api/copilot/nl-to-query`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prompt }),
    }),

  // v0.6.8 — admin-only CH query AI optimizer. Operator pastes
  // raw CH SQL; server rewrites it to comply with Coremetry's
  // hard-constraint checklist (MV bypass, LIMIT, settings,
  // time-bounded WHERE) and returns {optimized, explanation}.
  optimizeCHQuery: (query: string) =>
    request<{
      optimized: string;
      explanation: string;
      warning?: string;
      raw?: string;
    }>(`/api/admin/clickhouse/optimize-query`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ query }),
    }),

};

// op — backend'in Op kümesiyle birebir (internal/pipeline/pipeline.go).
// '=~' RE2 ve ANKORSUZ (v0.9.797 motoru); UI'a v0.9.802'de açıldı — motor
// destekliyordu ama dropdown sunmadığı için operatör contains ile idare
// ediyordu.
export type PipelineCondOp = '=' | '!=' | 'contains' | 'startsWith' | 'endsWith' | '=~';

export interface PipelineCondition {
  key: string;
  op: PipelineCondOp;
  value: string;
}

export interface PipelineRule {
  id: string;
  name: string;
  kind: 'drop' | 'enrich' | 'sample';
  signal: 'spans' | 'logs' | 'metrics';
  enabled: boolean;
  when: PipelineCondition;
  // and — EK koşullar; hepsi `when` ile BİRLİKTE sağlanmalı (motor:
  // internal/pipeline/pipeline.go Rule.And, v0.9.797). Türetilmiş
  // "metric-excl-*" kuralları bunu taşır: `when: http.route =~ …` +
  // `and: metric = X`. v0.9.803'e kadar tipte YOKTU, dolayısıyla düzenleme
  // modalı gövdeyi sıfırdan kurarken koşulu sessizce düşürüyor ve tek bir
  // metrik için kurulan dışlamayı BÜTÜN metriklere yayıyordu.
  and?: PipelineCondition[];
  // Enrich rules only — resource attribute key/value pairs to
  // set when the predicate matches. Existing keys are
  // overridden, new keys append.
  setAttributes?: Record<string, string>;
  // Sample rules only — probability in [0, 1] of keeping the
  // span when the predicate matches. 1.0 = always keep
  // (no-op), 0.0 = always drop (use a drop rule instead).
  rate?: number;
}

export interface ClusterMember {
  id: string;          // pod id (hostname + 4-byte hex suffix)
  hostname: string;    // raw $HOSTNAME
  version: string;     // build tag stamped via -ldflags
  startedAt: number;   // unix ns
  lastSeen: number;    // unix ns
  isThisPod: boolean;  // true for the pod that served the request
  leaderLocks?: string[]; // only present when this pod holds active locks
}

/** Tekrar kuralı. to <= from: bitiş ertesi gün; eşitse tam gün. */
export interface MaintenanceRecurrence {
  freq: 'daily' | 'weekly' | 'monthly';
  days?: number[];         // weekly: 1 Pazartesi … 7 Pazar
  day?: number | 'last';   // monthly: 1-31 ya da son gün
  from: string;            // HH:MM, tz diliminde
  to: string;
  tz: string;              // IANA adı
  since: string;           // YYYY-MM-DD
  until?: string;          // YYYY-MM-DD, dahil; yoksa süresiz
}

export interface MaintenanceOccurrence {
  startAt: number;         // unix ns
  endAt: number;
  startLocal: string;      // RFC3339, kuralın diliminde
  endLocal: string;
}

export interface MaintenanceWindow {
  id: string;
  service: string;         // '*', exact name, or 'name*' prefix
  severity: string;        // '*' | 'info' | 'warning' | 'critical'
  startAt: number;         // unix ns
  endAt: number;           // unix ns
  reason: string;
  createdBy: string;
  createdAt: number;
  disabled: boolean;
  active: boolean;         // sunucu hesaplar
  nextStart: number;       // unix ns — süren ya da sonraki açılış; 0 = kalmadı
  nextEnd: number;
  recurrence?: MaintenanceRecurrence;
  recurrenceError?: string; // saklı kural okunamadı: pencere susturmaz
}

export interface AuthUser {
  id: string;
  email: string;
  role: string;
  // Custom-role pointer (v0.5.251). Only set when role === 'viewer'
  // AND an admin has assigned an existing custom role. The resolved
  // page list is shipped alongside so the SPA filters the sidebar +
  // route guard without a second fetch.
  customRole?: string;
  customRolePages?: string[];
  // v0.8.238 — true when an LDAP directory photo is stored for this
  // user; gates the <img src=".../photo"> so local/OIDC accounts
  // render the initials fallback without a guaranteed-404 request.
  hasPhoto?: boolean;
  // v0.8.266 — directory identity, refreshed on each LDAP login:
  // displayName → fullName, company/o → org (department/ou lands in
  // the team field on UserRow). Empty for local/OIDC accounts.
  fullName?: string;
  org?: string;
  // v0.9.528 — hitap adı, SUNUCUDA türetilir (internal/api/greeting.go).
  // fullName bileşik olabilir ("Ad Soyad (Bölüm) * ÜNVAN-Ekip") ve
  // ham hâli karşılamada kullanılamaz. Absent = güvenle ad
  // çıkarılamadı; isimsiz karşılamaya düşülür.
  firstName?: string;
  // v0.10.1826 — kabuk bayrakları (Go api.shellFeatures). Yalnız oturum
  // gövdelerinde (session / me / login); yoksa hepsi kapalı sayılır.
  features?: ShellFeatures;
}
export interface UserRow extends AuthUser {
  disabled: boolean;
  // v0.10.1558 — engelli hesap: giriş yapamaz, listede kalır, geri alınabilir
  // (silinen hesap listeye hiç gelmez). Go chstore.User.Blocked, omitempty.
  blocked?: boolean;
  authProvider: string;  // 'local' | 'oidc'
  team: string;          // free-text grouping label, '' when unassigned
  createdAt: number;     // unix ns
  // v0.8.403 — presence. online = any authenticated API activity in
  // the last 5 minutes (open tabs poll, so logged-in ≈ online).
  // lastSeenAt is only present while the Redis stamp is live (TTL =
  // the online window); absent = never seen / presence unavailable.
  online?: boolean;
  lastSeenAt?: number;   // unix ns
  // v0.8.450 — son başarılı LOGIN anı (kalıcı, users tablosunda;
  // lastSeenAt'in Redis-TTL'li aktivite damgasından farklı). 0 /
  // absent = hiç giriş yapmadı.
  lastLoginAt?: number;  // unix ns
}
export interface CustomRole {
  name: string;
  pages: string[];   // sidebar route paths (e.g. '/inbox')
}
export interface AvailablePage {
  id: string;        // route path / Sidebar href
  label: string;     // i18n key
  group: string;     // group heading i18n key ('' for ungrouped)
}
export interface LoginResponse {
  token: string;
  expiresAt: number;
  user: AuthUser;
}
// v0.10.1375 — GET /api/auth/session (internal/api/auth_session.go
// authSession): her zaman 200; user yalnız authenticated iken, /api/auth/me
// gövdesiyle aynı (meUserPayload).
export interface AuthSessionResponse {
  authenticated: boolean;
  user?: AuthUser;
}
export interface AuthConfigResponse {
  local: { enabled: boolean };
  oidc:  { enabled: boolean; displayName?: string };
  demo?: { enabled: boolean; email?: string; password?: string };
  ldap?: { enabled: boolean };
}

export interface MetricQueryParams {
  name: string;
  service?: string;
  // v0.9.279 — DB receiver drill scoping. Not a normal filter: service_name
  // names the RECEIVER, so every instance of an engine shares it; the
  // discriminating key differs per receiver family and the backend compiles
  // the pair into an OR (dbInstanceScopeClause).
  instance?: string;
  engine?: 'oracle' | 'postgresql' | 'mysql' | 'redis';
  filters?: string;     // JSON FilterExpr[]
  groupBy?: string;     // comma-sep
  agg?: string;         // avg | sum | min | max | last | p50 | p95 | p99
  from?: number;
  to?: number;
  step?: number;
  // v0.9.105 (F1 display fidelity) — panel px width ≈ hedef bucket sayısı;
  // step auto iken piksel-adaptif çözünürlük sürer (geniş pencerede 1s
  // verinin ~5s'e inmesi, eski 30s ladder yerine). metricQuery default 1500
  // enjekte eder (cache-dostu sabit); çağıran özel panel genişliği geçebilir.
  maxDataPoints?: number;
  // v0.10.1863 — cluster kapsamı (sunucu v0.10.1839: VM extra_filters[],
  // CH builder koşulu). Yokken istek bayt-aynı.
  cluster?: string;
}

export interface SpansCompareParams {
  from: number;
  to: number;
  groupBy?: string;     // en çok 3 anahtar; fazlası 400
  filters?: string;     // JSON FilterExpr[]
  dsl?: string;
  filterGroup?: string; // verilirse `filters` yerine geçer
  aFilters?: string;    // A ve B tarafı, JSON FilterExpr[]; ikisi birlikte
  bFilters?: string;
  clusterRule?: 1;
  rank?: 'count' | 'errors'; // tek nüfusta listeye seçim; yoksa toplam süre
}

/** `groupBy` yok: panelin beş boyutu sabittir. */
export type SpansContributionParams = Omit<SpansCompareParams, 'groupBy' | 'rank'> & {
  measure?: 'duration' | 'slow' | 'count' | 'errors';
  before?: 1; // taraflar zaman: B seçilen aralık, A hemen öncesi (ölçü duration | count | errors)
};

export interface SpanMetricParams {
  agg: string;          // count | error_rate | p95 | …
  field?: string;       // duration_ms (default), or any attribute name
  groupBy?: string;     // comma-separated group keys
  filters?: string;     // JSON-encoded FilterExpr[]
  dsl?: string;         // multi-line DSL (AND-joined with `filters`)
  from?: number;
  to?: number;
  step?: number;        // bucket size in seconds (auto if omitted)
  // v0.6.32 — free-text search predicate. Same shape as the
  // /traces page's search field; pushed down to span-level
  // WHERE so a histogram's total matches the table's
  // search-narrowed list.
  search?: string;
  // filterGroup — grouped AND/OR builder JSON (v0.8.x gap-2, extended into
  // Explore). When present it SUPERSEDES `filters` server-side; a flat-AND
  // group is byte-identical to the legacy filters path, so passing it is
  // purely additive. Omitted → byte-identical query string + cache key to the
  // pre-group call (qs() drops undefined), so existing callers are untouched.
  filterGroup?: string; // JSON-encoded FilterGroup
  // wideSplit — 3'ten çok bölme anahtarlı KAYITLI sorgu (lib/splitKeys.ts).
  wideSplit?: 1;
  // clusterRule — Explore'un cluster adı kuralı (lib/clusterRule.ts).
  clusterRule?: 1;
  // top — FAZ 1: sunucunun döndüreceği ilk-N (1..50; yoksa 50). Dashboard
  // paneli 8 ister: iki aşamalı yolda seriler + Diğer sunucuda doğru seçilir,
  // FE yeniden katlamaz (yüzdelik Diğer grup değerlerinden ortalanamaz).
  top?: number;
  // window — 1: seri başına bütün aralığın tek değeri (series[].window).
  // Bölünmemiş ya da Diğer p95 / ortalama / oranda sunucuda bir ek okuma.
  window?: 1;
}

// Aggregation grouping dimensions accepted by /api/traces/aggregate.
// Mirrors the server-side whitelist; anything else is rejected.
export type AggregateGroup =
  | 'operation' | 'service' | 'kind' | 'status'
  | 'http_method' | 'http_route' | 'http_status'
  | 'host' | 'deploy_env' | 'scope';

export interface AggregateParams {
  groupBy?: AggregateGroup;
  // groupAttr overrides groupBy with a custom attribute key
  // (e.g. 'user.id', 'tenant', 'order.id'). Server sanitises.
  groupAttr?: string;
  service?: string;
  search?: string;
  hasError?: boolean;
  minMs?: number | string;
  maxMs?: number | string;
  from?: number;
  to?: number;
  // env — global Topbar environment filter (?env=, v0.8.383). First-class
  // param (NOT an injected FilterExpr) so it survives the backend's
  // filterGroup-supersedes-filters rule.
  env?: string;
  // cluster — derived k8s/openshift cluster name (?cluster=, v0.9.943 /
  // B3). Same first-class reasoning as env: it must survive the backend's
  // filterGroup-supersedes-filters rule. Non-empty disqualifies the
  // trace_summary MV fast-path (the MV has no cluster dim); EMPTY leaves
  // it open — that conditional is the whole point (H15).
  cluster?: string;
  filters?: string;     // JSON-encoded FilterExpr[]
  // filterGroup — grouped AND/OR builder JSON (v0.8.x gap-2). When present it
  // SUPERSEDES `filters` server-side; a flat-AND group is byte-identical to
  // the legacy filters path, so passing it is purely additive.
  filterGroup?: string; // JSON-encoded FilterGroup
  sort?: string;
  order?: SortOrder;
  limit?: number;
  // having — v0.8.453 (B2-c): JSON-encoded HavingRow[] (lib/havingParam.ts).
  // Post-aggregate; whitelist sunucuda da doğrulanır (400).
  having?: string;
}

export interface ProfilesParams {
  service?: string;
  type?: string;
  from?: number;
  to?: number;
  limit?: number;
}

export interface TracesParams {
  // clusterRule — Explore'un cluster adı kuralı (lib/clusterRule.ts).
  clusterRule?: 1;
  service?: string;
  search?: string;
  traceId?: string;
  hasError?: boolean;
  // rootOnly hides traces whose root span never landed (only sub-
  // spans ingested) — drives the "Root traces" checkbox on /traces.
  rootOnly?: boolean;
  // requireServices: trace must contain spans from every listed
  // service. Lets the backtrace drill-in scope the trace list to
  // (caller × callee) co-occurrences instead of all traces emitted
  // by either side.
  services?: string[];
  minMs?: number | string;
  maxMs?: number | string;
  from?: number;
  to?: number;
  // env — global Topbar environment filter (?env=, v0.8.383). First-class
  // param (NOT an injected FilterExpr) so it survives the backend's
  // filterGroup-supersedes-filters rule.
  env?: string;
  // cluster — derived k8s/openshift cluster name (?cluster=, v0.9.943 /
  // B3). Same first-class reasoning as env: it must survive the backend's
  // filterGroup-supersedes-filters rule. Non-empty disqualifies the
  // trace_summary MV fast-path (the MV has no cluster dim); EMPTY leaves
  // it open — that conditional is the whole point (H15).
  cluster?: string;
  filters?: string;     // JSON-encoded FilterExpr[]
  // filterGroup — grouped AND/OR builder JSON (v0.8.x gap-2). Supersedes
  // `filters` server-side when present; flat-AND is byte-identical so this is
  // additive and existing callers that omit it are unaffected.
  filterGroup?: string; // JSON-encoded FilterGroup
  dsl?: string;         // multi-line DSL (AND-joined with `filters`)
  sort?: SortColumn;
  order?: SortOrder;
  limit?: number;
  offset?: number;
  // count = "skip" (default — fast, no DISTINCT) | "approx" | "exact".
  // The UI defaults to "skip" and surfaces a "Show total" link for the
  // user to opt into the expensive count when they want it.
  count?: 'skip' | 'approx' | 'exact';
  // Comma-separated user-selected attribute keys whose values should
  // be projected into TraceRow.extras. Bounded to 8 cols server-side.
  extraAttrs?: string;
  // v0.10.2466 — operatörün açık "Daha uzun bekle" isteği (yalnız bu sorgu).
  wait?: 'long';
}

// v0.10.310 — /api/logs/templates parametreleri. since rung'lu string
// (1h/6h/24h/168h/720h): sunucu cache anahtarına giriyor, kardinalite sınırlı
// kalsın (v0.8.270).
export interface LogsTemplatesParams {
  sort?: 'first_seen' | 'last_seen' | 'count';
  since?: string;
  limit?: number;
  service?: string;
}

export interface LogsParams {
  service?: string;
  // v0.10.1831 (dilim 1.8) — fields: görünen kolon alanları (virgüllü; ES dar
  // `_source`, satır partial + docRef döner); skipTotal: tam sayım istenmez
  // (pencere toplamı histogramdan). İkisi de yalnız /logs listesi.
  fields?: string;
  skipTotal?: boolean;
  // lang (v0.10.1819) — 'lucene' = arama metni ES'e AYNEN (KQL çevirisi
  // yok). Verilmezse otomatik. URL `lang=lucene` (lib/logsUrl parseLogsLang).
  lang?: 'lucene';
  cluster?: string;  // v0.5.471 — k8s/openshift cluster name
  // entity (v0.10.2233, Entity S3) — pod:/wl:/svc:/ns:/cluster: kimliği;
  // sunucu backend ALAN süzgeçlerine indirir (gövde araması değil); from+to zorunlu.
  entity?: string;
  env?: string;      // v0.8.400 — global ?env= deployment-environment filter
  search?: string;
  // pattern (v0.10.1071) — küratörlü log deseni ADI; sunucu dedektörün
  // yüklemini uygular (anomali grafiğiyle aynı sayım), `search` ile AND.
  pattern?: string;
  // team (v0.10.1477) — takım süzgeci: sunucu takımı kanonik takıma düşen ham
  // etiket yazımlarına açar, ES takım alan(lar)ında exact-term OR uygular.
  // Uygulanamazsa yanıt unappliedFilters:['team'] der.
  team?: string;
  // scope (v0.10.1855) — 'mine' = kullanıcının servisleri (users.team → katalog
  // sahipliği, ≤100); sunucu Filter.Services'e açar. Yalnız ES log yolunda.
  scope?: 'mine';
  severity?: number;
  traceId?: string;
  spanId?: string;
  // hasTrace (v0.8.406) — only logs with a trace correlation
  // (CH trace_id != '' / ES exists on the trace field shapes).
  hasTrace?: boolean;
  from?: number;
  to?: number;
  // fallbackFrom/fallbackTo (karar 11, log-search-v2-audit §4) — traceId +
  // GÖRELİ aralıkta from/to gitmez (sunucu trace'in penceresini çözer); sayfanın
  // aralığı buradan gider ve yalnız trace bulunamazsa (örneklenmiş) uygulanır.
  fallbackFrom?: number;
  fallbackTo?: number;
  limit?: number;
  // offset stays for back-compat (honored server-side only when
  // `after` is empty), but the UI no longer drives it — cursor
  // paging replaced the offset pager in v0.7.22.
  offset?: number;
  // after = opaque keyset cursor. Omit/empty for the first page;
  // pass the previous response's nextCursor verbatim to fetch the
  // next page. Backend-owned format (CH base64 / ES search_after);
  // treat as an opaque token. qs() drops it when empty so the
  // first page is a no-cursor request.
  after?: string;
  // asc (v0.9.295) — oldest-first. Both backends have supported the
  // direction since v0.7.83 but only the Context modal ever asked for
  // it. The cursor carries its own direction, so a token minted in one
  // order is dropped rather than replayed in the other — which is why
  // the UI must reset paging when this flips.
  asc?: boolean;
  // sort (v0.10.1833) — çoklu alan sunucu sıralaması `field:dir,…` (≤3;
  // lib/logsSort.ts). Yoksa zaman sırası (asc yönü). Cursor sıralama
  // imzasını taşır: değişince sayfalama sıfırlanmalı.
  sort?: string;
  // paging (v0.9.286) — "I will use nextCursor". The ES backend keeps a
  // Point-in-Time alive whenever it returns a cursor, so a caller that
  // reads one page and walks away pins segment readers for 2 minutes.
  // Set by useLogs (the interactive /logs list, the only surface with a
  // Load-more); the trace drawers, the service Logs tab and span detail
  // deliberately omit it.
  paging?: boolean;
}

// amp — v0.10.201: qs() çıktısını mevcut sorgu dizesine '&' ile ekler (boşsa hiçbir şey).
function amp(q: string): string { return q ? '&' + q : ''; }

// downloadEvalset — evalset JSON ek dosyasını indirir (iki dışa aktarım ucu
// aynı sözleşme: Content-Disposition dosya adı, 401 → oturum akışı).
function downloadEvalset(path: string): Promise<void> {
  return downloadFile(path, 'coremetry-evalset.json');
}

// downloadFile — v0.10.1646: ek dosya indirme sözleşmesinin tek gövdesi
// (Content-Disposition dosya adı, 401 → oturum akışı); evalset ve
// /ai etkileşim CSV'si paylaşır.
async function downloadFile(path: string, fallbackName: string, onHeaders?: (h: Headers, fileName: string) => void, init?: RequestInit): Promise<void> {
  const r = await fetch(API_BASE + path, { ...init, credentials: 'include' });
  if (r.status === 401) { onUnauthorized?.(); throw new UnauthorizedError(); }
  if (!r.ok) throw new Error(`HTTP ${r.status}: ${requestErrorBody(path, await r.text())}`);
  const blob = await r.blob();
  let fname = fallbackName;
  const m = /filename="([^"]+)"/.exec(r.headers.get('content-disposition') ?? '');
  if (m) fname = m[1];
  onHeaders?.(r.headers, fname);
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = fname;
  document.body.appendChild(a); a.click();
  setTimeout(() => { URL.revokeObjectURL(url); a.remove(); }, 0);
}

async function downloadTriageCSV(path: string, params: object): Promise<boolean> {
  let truncated = false;
  await downloadFile(`${path}?${qs(params)}`, 'coremetry-export.csv', h => { truncated = h.get('x-coremetry-truncated') === '1'; });
  return truncated;
}

function qs(params: Record<string, unknown> | object): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '' || v === false) continue;
    u.set(k, String(v));
  }
  return u.toString();
}
