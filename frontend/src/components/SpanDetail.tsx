import { attrTracesHref } from '@/lib/pivotHref'; // v0.10.1555
import { createContext, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useEscLayer } from '@/lib/escLayer';
import { Link } from 'react-router';
import type { SpanLinkEntry } from '@/lib/spanLinks';
import { groupSpanAttrs, groupResourceAttrs, resourceGroupOpen, attrValueMono } from '@/lib/spanAttrGroups';
import { traceHref } from '@/lib/traceHref';
import type { SpanRow, ProfileRow, SpanHotspotsResponse, LogRow, TimeRange } from '@/lib/types';
import { selfTimeMs } from '@/lib/selfTime';
import { tsLong, tsShort, fmtNs, sevName, sevClass, displaySpanName } from '@/lib/utils';
import { getRaw, setRaw } from '@/lib/storage';
import { logsRangeParam, logsHref } from '@/lib/logsUrl';
import { momentLogsHref } from '@/lib/momentLogs'; // v0.10.2530
import { serviceHref } from '@/lib/serviceHref';
import { spanAttrHref, spanEndpointHref, type SpanLinkCtx, spanExternalHost } from './spanEntityLinks';
import {
  dbSpanRef, dbLinkWindow, dbSpanAttrHref, dbSpanDatabaseHref, dbSpanStatementHref, stmtVerdict,
  type DbSpanRef, type DbLinkKind,
} from '@/lib/dbSpanLinks';
import { IconFlame } from './icons';
import { CopyButton } from './CopyButton';
import { IconButton } from './ui/IconButton';
import { DisclosureButton } from './ui/DisclosureButton';
import { SqlCode } from '@/components/coremetry/SqlCode'; // v0.10.1955
import { useDBStmtDetail } from '@/lib/queries/databases'; // v0.10.1956
import { useT, useLang, t, tf, uiT } from '@/lib/i18n';
import { BreakdownBar, KindBadge } from './KindBadge';
import { useEntityEnabled, useEntityPaths, useStackFrameLinks } from '@/lib/queries';
import { useSpanProfiles, useSpanHotspots, spanHosts, spanHotspotsTitleKey, useSpanBaselineP50 } from '@/lib/queries/spans';
import { useTracePanelLogs } from '@/lib/queries/logs';
import { StackTrace } from './StackTrace';
import { runningVersion } from '@/lib/runningVersion'; // v0.10.590
import { SpanK8sSection } from './SpanK8sSection';
import { spanK8sContext, spanK8sHint, k8sAttrHref, type SpanK8sContext } from '@/lib/spanK8s';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { count, fixed } from '@/lib/format/number';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { CodeOriginLine } from '@/components/coremetry/CodeOriginLine';
import { QueryErrorInline } from '@/components/QueryError';
import { unreadParts } from '@/lib/unreadParts';

const PANEL_MIN = 300;
const PANEL_MAX = 1100;
const PANEL_STORAGE_KEY = 'coremetry-span-panel-w';

// ±1min (Unix ns) fallback window when the caller doesn't pass the trace's
// own window — used in standalone SpanDetail mounts. Mirrors
// TRACE_LOG_WINDOW_BUFFER_NS in lib/otel; kept local so this component has no
// import just for the standalone fallback path.
const SPAN_LOG_WINDOW_BUFFER_NS = 60_000_000_000;
// v0.8.521 — "open in Logs" linkinin ek pencere payı: panel fetch'i dar
// kalır (span±60s), LİNK ±15 dk açılır — pipeline gecikmesiyle kayan
// @timestamp'ler pencere dışında kalmasın.
const LOGS_LINK_EXTRA_NS = 15 * 60_000_000_000;

export function SpanDetail({ span, onClose, logsFrom, logsTo, serviceLinks = true, inline = false, traceSpans, pageRange, links, onSelectSpan }: {
  span: SpanRow;
  // v0.10.274 (Dilim 1a) — bu span'in OTel link'leri (lib/spanLinks indeksi).
  links?: SpanLinkEntry;
  // Aynı trace içindeki hedef span'e atlama (Trace.tsx setSelectedId).
  onSelectSpan?: (spanId: string) => void;
  onClose: () => void;
  // Trace-anchored log lookup window (Unix ns), threaded down from the Trace
  // page so the trace→logs ES query is bounded to the trace's time ±1min
  // instead of a full-index scan by trace_id (v0.8.180). Optional: standalone
  // mounts fall back to the span's OWN window ± buffer below.
  logsFrom?: number;
  logsTo?: number;
  // serviceLinks=false suppresses the service-page links (v0.8.371) —
  // the anonymous /public/trace viewer must not advertise in-app
  // navigation its recipients can't open.
  serviceLinks?: boolean;
  /** v0.10.691 — satır-içi kip: sabit sağ panel yok, resizer yok; şelale satırının altında çok sütunlu. */
  inline?: boolean;
  // v0.9.1273 (Dynatrace-parite #4) — trace'in TÜM span'leri; verilirse
  // Self time satırı çizilir (aralık-birleşimli öz süre, lib/selfTime).
  // Bağımsız mount'lar (span'siz) satırı hiç görmez.
  traceSpans?: SpanRow[];
  // v0.10.137 — Kubernetes pivot linklerine taşınan SAYFA penceresi (log
  // penceresi ±2 dk'lık; pod sayfasını ona kilitlemek yanlıştı — inceleme).
  pageRange?: TimeRange;
}) {
  const lang = useLang();
  const tr = useT(); // v0.10.1338
  const attrGroups = useMemo(() => groupSpanAttrs(span.attributes), [span.attributes]);
  // v0.10.692 — resource attribute'ları da gruplu (Service/Deployment/Container/
  // Kubernetes/Host/…; lib/spanAttrGroups groupResourceAttrs) — kiosk paneliyle aynı.
  const resGroups = useMemo(() => groupResourceAttrs(span.resourceAttributes), [span.resourceAttributes]);
  const attrCount = attrGroups.reduce((n, g) => n + g.entries.length, 0);
  const resCount = resGroups.reduce((n, g) => n + g.entries.length, 0);
  const traceStartNs = (traceSpans ?? []).reduce((m, x) => (x.startTime > 0 && x.startTime < m ? x.startTime : m), Infinity);
  const allEvents = span.events ?? [];

  // OTel SemConv: exception data lives in events named "exception" with
  // attributes exception.{type,message,stacktrace}. Pull them out into a
  // dedicated section so devs see the stack trace immediately.
  const exceptions = allEvents.filter(e => e.name === 'exception');
  const otherEvents = allEvents.filter(e => e.name !== 'exception');

  // Some SDKs put the stacktrace directly on the span attrs instead.
  const inlineStack = (span.attributes?.['exception.stacktrace'] ?? span.attributes?.['error.stack']) as string | undefined;
  const inlineExType = span.attributes?.['exception.type'] as string | undefined;
  const inlineExMsg  = span.attributes?.['exception.message'] as string | undefined;
  const hasInlineException = inlineStack || inlineExType || inlineExMsg;

  // Trace-to-profile: look up profiles whose window overlaps this span
  // 2026-11-21 — effect-fetch → lib/queries (signal ile iptal; hata = boş).
  const profilesQ = useSpanProfiles(span.serviceName, span.startTime, span.endTime, spanHosts(span));
  const profiles: ProfileRow[] = profilesQ.data ?? [];
  // Aggregated hotspots over the span's window — same merge as
  // the Profiling page does for a service, but bounded to the
  // few profiles whose sample window touched this span. Lets
  // the operator see "what burned CPU during this span" inline,
  // without leaving the trace.
  const hotspotsQ = useSpanHotspots(span.serviceName, span.startTime, span.endTime, 10, spanHosts(span), { spanId: span.spanId, traceId: span.traceId });
  const spanHotspots: SpanHotspotsResponse | null = hotspotsQ.data ?? null;

  // Trace-to-logs: fetch logs for the whole trace, not just
  // this span. Span-scoped filtering missed logs from sibling /
  // child spans an operator typically wants to see together
  // when triaging — and many spans don't have any directly-
  // attached log line, leaving the panel empty even though the
  // trace has plenty of logs. Same result the trace-detail
  // Logs tab shows, just lifted into the side panel for the
  // span the operator is hovering on.
  // Bound the trace→logs ES lookup to a time window (Unix ns) so the search
  // hits the trace's window ±1min instead of scanning the whole index by
  // trace_id (v0.8.180). Prefer the trace-anchored window passed by the Trace
  // page; for standalone mounts fall back to THIS span's own window ± buffer.
  // The window is anchored to span times, never now() — so it doesn't
  // reintroduce the v0.5.223 "old traces vanish" bug.
  const logsFromBound = logsFrom ?? (span.startTime ? span.startTime - SPAN_LOG_WINDOW_BUFFER_NS : undefined);
  const logsToBound   = logsTo   ?? (span.endTime   ? span.endTime   + SPAN_LOG_WINDOW_BUFFER_NS : undefined);
  // v0.9.853 — ns→ms `custom:` üretimi tek yerde (lib/logsUrl.ts).
  const logsLinkRange = logsRangeParam(logsFromBound, logsToBound, LOGS_LINK_EXTRA_NS);
  // Same bounds the trace→logs query already uses: the span's own window
  // (± buffer), or the trace-anchored one the Trace page threads down.
  // Memoised so the context value is referentially stable — a fresh object
  // each render would re-render every Row in the panel.
  // v0.10.137 (DETAY SAYFALARI adım 3) — Kubernetes bölümü: bayrak açık VE
  // uygulama-içi linkler açıkken (public trace'te kapalı). Hook koşulsuz.
  const { enabled: k8sOn } = useEntityEnabled(serviceLinks);
  // v0.10.2233 (Entity S3) — yol sunucudan (POST /api/entity/paths: tek
  // cluster çözümü + iş yükü); FE eşleme yapmaz. İpucu k8s.pod.name yoksa istek yok.
  const k8sHint = useMemo(() => spanK8sHint(span), [span]);
  const k8sAtMs = Math.floor((span.startTime || 0) / 1e6);
  const pathQ = useEntityPaths(k8sHint.pod ? [k8sHint] : [], k8sAtMs, true, serviceLinks && k8sOn);
  // v0.10.150 — Row'lar için tek çözüm (SpanK8sCtx); gösterim kararı
  // Kubernetes bölümüyle aynı: serviceLinks && bayrak.
  const k8sPath = pathQ.data?.paths[0];
  const k8sCtx = useMemo(
    () => (serviceLinks && k8sOn) ? spanK8sContext(span, k8sPath, pageRange) : null,
    [serviceLinks, k8sOn, span, k8sPath, pageRange]);
  const spanLinkCtx = useMemo(() => ({
    on: serviceLinks,
    window: logsFromBound && logsToBound
      ? { fromNs: logsFromBound, toNs: logsToBound }
      : undefined,
    // v0.10.34 — ENDPOINT KENARI. Endpoint kimliği (servis, şablonlanmış
    // yol) İKİLİSİ; tek bir attribute değeri yetmiyor, o yüzden span'in
    // kendi servisi ve sunucunun çözdüğü route bağlama giriyor. kind de
    // şart: endpoint yalnız giriş span'lerinde var (giriş-span ilkesi).
    service: span.serviceName,
    externalHost: spanExternalHost(span),
    kind: span.kind,
    httpRoute: span.httpRoute,
    // v0.10.1525 — DB KENARI (lib/dbSpanLinks.ts). Kimlik sunucunun damgası
    // (dbInstance/dbName/dbStmtHash); pencere span'in ±15 dk'sı (DB
    // yüzeyleri 1/5 dk kovalı — ±1 dk'lık log penceresi tek kova olurdu).
    db: serviceLinks ? dbSpanRef(span) : null,
    dbWindow: dbLinkWindow(span),
  }), [serviceLinks, logsFromBound, logsToBound, span]);
  // INFO bölümündeki "Endpoint" satırı — attribute listesinden BAĞIMSIZ:
  // span http.route attribute'unu taşımasa bile sunucu route'u çözmüş
  // olabilir (ingest'teki http.target fallback'i) ve o durumda da
  // endpoint'e gidilebilmeli.
  const endpointLink = useMemo(() => spanEndpointHref(spanLinkCtx), [spanLinkCtx]);
  // v0.10.1525 — başlık satırındaki "Database'de aç" / "Sorgu detayı" çifti.
  // v0.10.1955 — renkli SQL bloğunun metni: sunucunun dbStatement'ı, yoksa öznitelik (eski / yeni semconv).
  const spanSql = (span.dbStatement || span.attributes?.['db.statement'] || span.attributes?.['db.query.text'] || '').trim();
  // v0.10.1956 — sorgu bağlamı: bu çalışmadan önceki 1 saatin statement özeti (yalnız sorgu kimliği varken;
  // önbellekli kanca, yoklama yok).
  const stmtRefCtx = spanLinkCtx.db?.stmtHash && span.startTime > 0 ? spanLinkCtx.db : null;
  const stmtQ = useDBStmtDetail(spanSql && stmtRefCtx ? {
    hash: stmtRefCtx.stmtHash, system: stmtRefCtx.system, from: span.startTime - 3_600_000_000_000, to: span.startTime,
  } : null);
  const unread = unreadParts([[tr('unread.profiles'), profilesQ], [tr('unread.profiles'), hotspotsQ], [tr('unread.stmt'), stmtQ]], lang);
  const stmtCtx = useMemo(() => {
    const sum = stmtQ.data?.summary;
    if (!sum) return null;
    if (!(sum.calls > 0)) return { text: tr('dbspan.ctx.none'), slow: false };
    const v = stmtVerdict(span.durationMs, sum.p95Ms);
    if (!v) return null;
    const verdict = v.kind === 'slowX' ? tr('dbspan.ctx.slowX').replace('{x}', String(v.x)) : tr(`dbspan.ctx.${v.kind}`);
    const ms = (x: number) => duration(x, lang);
    return {
      text: tr('dbspan.ctx').replace('{calls}', count(sum.calls, lang)).replace('{p95}', ms(sum.p95Ms))
        .replace('{d}', ms(span.durationMs)).replace('{verdict}', verdict),
      slow: v.kind !== 'normal',
    };
  }, [stmtQ.data, span.durationMs, tr, lang]);
  const dbLinks = useMemo(() => {
    const ref = spanLinkCtx.db;
    if (!ref) return null;
    return {
      database: dbSpanDatabaseHref(ref, spanLinkCtx.dbWindow),
      statement: dbSpanStatementHref(ref, spanLinkCtx.dbWindow),
    };
  }, [spanLinkCtx]);
  // v0.9.461 (dürüstlük A5) — zarf düşürülmesin: degraded/hata "log yok"
  // gibi OKUNMASIN (ES brownout'ta emin bir "No logs attached" basılıyordu);
  // total > 50 ise sayfa kısmidir.
  // v0.10.332 (operatör: "tüm trace / bu span ayrımına gerek yok, eskisi gibi
  // logun hepsini göster") — v0.10.277'nin span-kapsamı varsayılanı ve
  // ayrım anahtarı GERİ ALINDI: çekmece trace'in TÜM loglarını gösterir.
  // Span-kapsamlı okuma (logstore.Filter.SpanID) backend'de duruyor; UI'da
  // bir daha sorulmadan açılmaz (memory: davranış değişikliğinde önce sor).
  // v0.10.1822 — span değişince / çekmece kapanınca uçuştaki istek iptal
  // (2026-11-21: RQ signal'i; useTracePanelLogs).
  const spanLogsQ = useTracePanelLogs(span.traceId, logsFromBound, logsToBound);
  const momentHref = serviceLinks ? momentLogsHref({ atNs: span.startTime, pod: k8sHint.pod || undefined, service: span.serviceName || undefined }) : '';
  const spanLogs: LogRow[] = (span.traceId && !spanLogsQ.isError && spanLogsQ.data?.logs) || [];
  const spanLogsMeta: { degraded?: string; failed?: boolean; total?: number } = !span.traceId ? {}
    : spanLogsQ.isError ? { failed: true }
    : spanLogsQ.data ? { degraded: spanLogsQ.data.degraded ? (spanLogsQ.data.reason || 'log backend slow/unreachable') : undefined, total: spanLogsQ.data.total }
    : {};

  // Baseline p50 — the 24h leading up to this span, for the same
  // service+operation, off the RED metrics path (operation_summary_5m
  // via /api/services/{svc}/operations). Anchored to the span's own
  // end time, not now(), so an old trace compares against the
  // baseline that was current when it ran. Graceful: any miss
  // (endpoint error, operation not in the window) hides the row.
  // Hızlı j/k geçişinde eski cevap yeni span'in altına düşemez: anahtar
  // (servis, bitiş) — RQ her span'e kendi sonucunu verir.
  const baseQ = useSpanBaselineP50(span.serviceName, span.endTime, [span.name, displaySpanName(span)]);
  const baseP50: number | null = baseQ.isError ? null : (baseQ.data ?? null);

  // ── Resize handle ────────────────────────────────────────────────────────
  // Panel width persists in localStorage so navigating away and back
  // doesn't reset to the default. Initial render reads it before the
  // first paint to avoid a flash from default → restored size.
  const [panelW, setPanelW] = useState<number>(() => {
    if (typeof window === 'undefined') return 340;
    const raw = parseInt(getRaw(PANEL_STORAGE_KEY) ?? '', 10);
    return Number.isFinite(raw) && raw >= PANEL_MIN && raw <= PANEL_MAX ? raw : 340;
  });
  const dragRef = useRef<{ startX: number; startW: number } | null>(null);
  // v0.9.988 (D6.5) — Pointer Events. Span paneli dokunmatik cihazda
  // GENİŞLETİLEMİYORDU: `mousedown` bir tap'in ardından sentetik olarak
  // gelse bile `mousemove` dizisi hiç üretilmiyor. Aynı boşluk
  // TraceWaterfall'un isim kolonunda v0.9.983'te kapandı; bu, /trace
  // yolculuğunun ikinci tutamağı.
  const onResizeStart = (e: React.PointerEvent) => {
    e.preventDefault();
    dragRef.current = { startX: e.clientX, startW: panelW };
    document.body.style.cursor = 'col-resize';
    // Suppress text selection on the rest of the page while dragging.
    document.body.style.userSelect = 'none';
  };
  useEffect(() => {
    const onMove = (e: PointerEvent) => {
      if (!dragRef.current) return;
      // Dragging the LEFT edge — moving the cursor left makes the panel
      // wider (it's pinned to the right side of the trace layout).
      const dx = dragRef.current.startX - e.clientX;
      const next = Math.max(PANEL_MIN, Math.min(PANEL_MAX, dragRef.current.startW + dx));
      setPanelW(next);
    };
    const onUp = () => {
      if (!dragRef.current) return;
      dragRef.current = null;
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      setRaw(PANEL_STORAGE_KEY, String(panelW));
    };
    // `pointercancel` şart: dokunmada tarayıcı jesti devralırsa
    // `pointerup` hiç gelmez ve panel "sürükleniyor" halinde takılırdı.
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
    return () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
    };
  }, [panelW]);
  const onResetWidth = () => {
    setPanelW(340);
    setRaw(PANEL_STORAGE_KEY, '340');
  };

  // Esc closes the drawer (v0.8.112 — it floats over the waterfall now,
  // so a keyboard exit matters).
  //
  // v0.9.950 (E2/Ö28) — KATMAN. Elle yazılmış "input'taysan sus" kontrolü
  // de kalktı: kural artık odak TİPİNE değil NİYETE bakıyor (keyboard.ts,
  // defaultPrevented). Üstünde bir modal açıkken Esc ona ait.
  useEscLayer(true, onClose);

  return (
    <SpanK8sCtx.Provider value={k8sCtx}>
    <AttrPivotCtx.Provider value={span.startTime > 0 ? span.startTime : 0}>
    <ServiceLinkCtx.Provider value={spanLinkCtx}>
    <div id="span-panel" className={inline ? 'span-panel-inline' : undefined} style={inline ? undefined : { width: panelW }}>
      {/* v0.10.691 — satır-içi kipte yüzen panel de tutamaç da yok. */}
      {!inline && <div className="span-panel-resizer"
           title={uiT('ui.m.dragToResizeDoubleClickTo')}
           onPointerDown={onResizeStart}
           onDoubleClick={onResetWidth} />}
      <div id="span-panel-head">
        <div className="ps-title" title={displaySpanName(span) === span.name ? span.name : uiT('ui.m.raw', { a: span.name })}>
          {displaySpanName(span)}{' '}
          {/* v0.10.922 (sade palet adım 1, K5) — Trace başlığıyla aynı kural:
              renk yalnız sapmada; sağlıklı span'de kelime sr-only. */}
          {span.statusCode === 'error'
            ? <span className="badge b-err" style={{ marginLeft: 4 }}>ERROR</span>
            : <span className="sr-only">OK</span>}
        </div>
        {/* v0.10.924 — buton bütünlüğü Faz 2: ham `.ps-close` yerine
            IconButton (glif-only; erişilebilir ad artık aria-label'da). */}
        <IconButton variant="ghost" size="sm" aria-label={uiT('ui.m.closeSpanDetails')}
          icon="✕" onClick={onClose} />
      </div>
      <div id="span-panel-body">
        {/* v0.10.692 (operatör: "kiosk'taki span attribute gösterimi daha güzel;
            trace detayındaki üç parça hâlinde dağınık") — gövde KioskSpanPanel
            düzeniyle AYNI: künye satırı (Service · Duration · Start Time · Kind ·
            Status · Library · Span ID · Parent), eylem, solda Span attributes /
            sağda Resource attributes (katlanabilir, sayaçlı gruplar; satırlar
            linkli + kopyalı), altta geniş bölümler. Eski "Info" ve düz "Resource"
            bölümleri buraya eridi. */}
        <div className="kiosk-span__facts">
          <span><b>{uiT('ui.m.service3')}</b> {serviceLinks ? <EntityLink to={{ kind: 'service', name: span.serviceName, opts: { range: spanLinkCtx.window } }}>{span.serviceName}</EntityLink> : span.serviceName}</span>
          {endpointLink && <span><b>Endpoint:</b> <Link to={endpointLink.href} title={t('ui.t.openEndpointSPage', lang)}>{endpointLink.label}</Link></span>}
          {dbLinks && (
            <span>
              <b>{uiT('ui.m.db')}</b>{' '}
              <Link to={dbLinks.database} title={tr('dbspan.openDatabaseHint')}>{tr('dbspan.openDatabase')}</Link>
              {dbLinks.statement && <>
                {' · '}
                <Link to={dbLinks.statement} title={tr('dbspan.statementDetailHint')}>{tr('dbspan.statementDetail')}</Link>
              </>}
            </span>
          )}
          <span><b>{uiT('ui.m.duration2')}</b> {duration(span.durationMs, lang)}{traceSpans && traceSpans.length > 0 && (() => {
            const self = selfTimeMs(span, traceSpans);
            const pct = span.durationMs > 0 ? (self / span.durationMs) * 100 : 100;
            return <span title={t('ui.t.selfTimePartNot', lang)}> {uiT('ui.m.self3')} {duration(self, lang)} ({percent(pct, lang, { from: 'pct', digits: 0 })})</span>;
          })()}</span>
          <span><b>{uiT('ui.m.startTime')}</b> {Number.isFinite(traceStartNs) ? `+${fmtNs(Math.max(0, span.startTime - traceStartNs))} ` : ''}({tsLong(span.startTime)})</span>
          <span><b>{uiT('ui.m.kind')}</b> {span.kind || 'internal'}</span>
          <span><b>{uiT('ui.m.status')}</b> {span.statusCode || uiT('ui.m.unset')}{span.statusMessage ? ` — ${span.statusMessage}` : ''}</span>
          {span.scopeName && <span><b>{uiT('ui.m.library')}</b> {span.scopeName}</span>}
          {span.peerService && <span><b>{uiT('ui.m.peer')}</b> {span.peerService}</span>}
          <span><b>Span ID:</b> <code className="trace-kiosk__id">{span.spanId}<CopyButton value={span.spanId} title={uiT('ui.m.copySpanId')} /></code></span>
          {span.parentSpanId && <span><b>{uiT('ui.m.parent')}</b> <code className="trace-kiosk__id">{span.parentSpanId}</code></span>}
          {baseP50 !== null && (
            <span title={uiT('ui.m.medianDurationOfOverThe24h', { a: span.serviceName, b: displaySpanName(span) })}>
              <b>{uiT('ui.m.baselineP5024h')}</b> {duration(baseP50, lang)}{' '}
              {span.durationMs / baseP50 >= 1.5
                ? <span className="badge b-err">×{fixed(span.durationMs / baseP50, 1, lang)} {uiT('ui.m.slower')}</span>
                : <span className="badge b-gray">{uiT('ui.m.normal')}</span>}
            </span>
          )}
        </div>
        <CodeOriginLine key={span.spanId} span={span} linksOn={serviceLinks} />
        {/* v0.10.2208 (operatör) — span panelinin kendi "Ask CoSRE" düğmesi
            kalktı: trace başlığındaki "Ask CoSRE" yeterli. 2026-12-19 (S15) —
            ?ai=span:… özne türü de kaldırıldı. */}
        {/* v0.10.1955 (operatör: "db sorguları Toad gibi highlight edilebilir mi") — DB span'inde
            sorgu metni renkli blok + kopyala (coremetry/SqlCode, Database sayfasıyla aynı bileşen). */}
        {spanSql && (
          <div className="kiosk-span__sql" data-testid="span-sql">
            <SqlCode sql={spanSql} />
            {/* v0.10.1956 — bu sorgu her zaman böyle mi: önceki 1 saatin özeti (db_statement_summary) +
                bu çalışmanın p95'e göre yeri; ayrıntı için Sorgu detayı. */}
            {stmtCtx && (
              <div className={`kiosk-span__sqlctx${stmtCtx.slow ? ' is-slow' : ''}`} data-testid="span-sql-ctx">
                <span>{stmtCtx.text}</span>
                {dbLinks?.statement && <Link to={dbLinks.statement} title={tr('dbspan.statementDetailHint')}>{tr('dbspan.statementDetail')} →</Link>}
              </div>
            )}
          </div>
        )}
        <div className="kiosk-span__cols">
          <div>
            <div className="kiosk-span__col-title">{uiT('ui.m.spanAttributes')} <span className="kiosk-span__cnt">{attrCount}</span></div>
            {attrGroups.length === 0 && <div className="kiosk-span__empty">{t('ui.t.noAttributes', lang)}</div>}
            {attrGroups.map(g => (
              <details key={g.key} open className="kiosk-span__group">
                <summary className="ps-sec-title">{g.label} <span className="kiosk-span__cnt">{g.entries.length}</span></summary>
                <KV>{g.entries.map(([k, v]) => <Row key={k} k={k} v={v} copyable scope="span" />)}</KV>
              </details>
            ))}
          </div>
          <div>
            <div className="kiosk-span__col-title">{uiT('ui.m.resourceAttributes')} <span className="kiosk-span__cnt">{resCount}</span></div>
            {resGroups.length === 0 && <div className="kiosk-span__empty">{t('ui.t.noResourceAttributes', lang)}</div>}
            {resGroups.map(g => (
              <details key={g.key} open={resourceGroupOpen(g.key)} className="kiosk-span__group">
                <summary className="ps-sec-title">{g.label} <span className="kiosk-span__cnt">{g.entries.length}</span></summary>
                <KV>{g.entries.map(([k, v]) => <Row key={k} k={k} v={v} copyable scope="resource" />)}</KV>
              </details>
            ))}
          </div>
        </div>

        {serviceLinks && k8sOn && (
          <Section wide title="Kubernetes">
            {k8sCtx && <SpanK8sSection ctx={k8sCtx} />}
          </Section>
        )}

        {(exceptions.length > 0 || hasInlineException) && (
          <Section wide title={uiT('ui.m.exceptions', { a: exceptions.length || 1 })}>
            {exceptions.map((e, i) => (
              <ExceptionView key={i}
                service={span.serviceName}
                resourceAttributes={span.resourceAttributes}
                type={e.attributes?.['exception.type']}
                message={e.attributes?.['exception.message']}
                stacktrace={e.attributes?.['exception.stacktrace']}
                escaped={e.attributes?.['exception.escaped']}
                time={e.timeNano} />
            ))}
            {exceptions.length === 0 && hasInlineException && (
              <ExceptionView
                service={span.serviceName}
                resourceAttributes={span.resourceAttributes}
                type={inlineExType}
                message={inlineExMsg}
                stacktrace={inlineStack}
                time={span.startTime} />
            )}
          </Section>
        )}

        {otherEvents.length > 0 && (
          <Section wide title={uiT('ui.m.events', { a: otherEvents.length })}>
            {otherEvents.map((e, i) => (
              <div key={i} className="ps-event">
                <b>{e.name}</b>{' '}
                <span style={{ color: 'var(--text2)' }}>{tsLong(e.timeNano)}</span>
                {Object.keys(e.attributes ?? {}).length > 0 && (
                  <table className="ps-kv ps-attrs" style={{ marginTop: 4 }}>
                    <tbody>
                      {Object.entries(e.attributes ?? {}).map(([k, v]) => (
                        <tr key={k}><td>{k}</td><td className={attrValueMono(k, String(v)) ? 'mono' : undefined}>{String(v)}</td></tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            ))}
          </Section>
        )}

        {links && (links.outgoing.length + links.incoming.length) > 0 && (
          /* v0.10.274 — Links: trace-düzeyi şerit spanId'yi atıyordu; burada
             span başına giden (→) ve gelen (←) link'ler, attribute'larıyla. */
          <Section wide title={uiT('ui.m.links', { a: links.outgoing.length + links.incoming.length })}>
            {[...links.outgoing.map(l => ({ dir: 'out' as const, l })), ...links.incoming.map(l => ({ dir: 'in' as const, l }))].map(({ dir, l }, i) => {
              const otherTrace = dir === 'out' ? l.linkedTraceId : l.traceId;
              const otherSpan = dir === 'out' ? l.linkedSpanId : l.spanId;
              const sameTrace = otherTrace === span.traceId;
              const attrs = Object.entries(l.attrs ?? {});
              return (
                <div key={`${dir}:${otherTrace}:${otherSpan}:${i}`} className="ps-event">
                  <span style={{ color: 'var(--text3)' }} title={dir === 'out' ? 'Bu span link veriyor' : 'Bu span\'e link veren'}>
                    {dir === 'out' ? '→' : '←'}
                  </span>{' '}
                  {sameTrace ? (
                    <>
                      <span style={{ color: 'var(--text2)' }}>{t('ui.t.traceSpan', lang)} </span>
                      {onSelectSpan
                        ? <a href="#" className="mono" onClick={e => { e.preventDefault(); onSelectSpan(otherSpan); }} title={t('ui.t.goTargetSpanSame', lang)}>{otherSpan.slice(0, 8)}…</a>
                        : <span className="mono">{otherSpan.slice(0, 8)}…</span>}
                    </>
                  ) : (
                    <>
                      <span style={{ color: 'var(--text2)' }}>trace </span>
                      <Link to={traceHref(otherTrace, { span: otherSpan || undefined, pageRange })} className="mono"
                        title={`${otherTrace} · span ${otherSpan}`}>{otherTrace.slice(0, 8)}…</Link>
                      <span style={{ color: 'var(--text2)' }}> · span </span>
                      <span className="mono">{otherSpan ? otherSpan.slice(0, 8) + '…' : '—'}</span>
                      <CopyButton value={otherTrace} title={uiT('ui.m.copyLinkedTraceId')} />
                    </>
                  )}
                  {l.serviceName && <span style={{ color: 'var(--text3)', marginLeft: 6 }}>{l.serviceName}</span>}
                  {attrs.length > 0 && (
                    <table className="ps-kv ps-attrs" style={{ marginTop: 4 }}>
                      <tbody>
                        {attrs.map(([k, v]) => (
                          <tr key={k}><td>{k}</td><td className={attrValueMono(k, String(v)) ? 'mono' : undefined}>{String(v)}</td></tr>
                        ))}
                      </tbody>
                    </table>
                  )}
                </div>
              );
            })}
          </Section>
        )}

        <Section wide title={
          <>
            {uiT('ui.m.logs3')}{spanLogs.length})
            {/* v0.8.484 — operatör-reported: link &from/&to geçiyordu ama
                Logs sayfası pencereyi YALNIZ ?range='ten okur; parametreler
                yutulup varsayılan 30 dk açılıyor, eski span'ın logları
                pencere dışında "yok" görünüyordu. Pencere artık sayfanın
                anladığı custom-range koduyla gider (ns→ms). */}
            {/* v0.8.521 (operator-reported): traceId FILTRESİ id'yi
                kolonda arıyordu — id'si yalnız body/JSON'da olan
                kurulumlarda "filtered to trace" boş dönüyordu. Operatör
                talebi: id Search kutusuna gitsin (q=; sunucu id-şekilli
                q'yu kolonla DA eşliyor, iki dünya da bulur). Pencere
                ±15 dk: ingest-gecikmeli @timestamp'ler ±60s'yi
                kaçırıyordu. */}
            {/* v0.9.853 — ns→ms dönüşümü artık tek üreticide
                (lib/logsUrl.ts logsRangeParam); bu dosya doğru kopyaydı,
                Trace.tsx'in hiç yoktu (K3). */}
            {/* v0.10.1890 (Log Search 3.8, audit §4 "Ters yön") — q=<trace>
                yerine traceId + spanId süzgeçleri: "bu span'in logları".
                v0.8.521'in gerekçesi (id yalnız gövdede) ES yolunda artık
                süzgecin içinde: traceTermsAny alan terimlerine EK olarak
                gövdeyi de eşler (logstore/elasticsearch.go). */}
            <Link to={logsHref({ window: logsLinkRange || null, traceId: span.traceId, spanId: span.spanId })}
              title={t('ui.t.logsSpanTraceId', lang)}
              style={{ marginLeft: 8, fontSize: 10, fontWeight: 400, color: 'var(--accent2)' }}>
              {t('ui.t.logsSpan', lang)}
            </Link>
            {/* v0.10.2530 — "Bu anın logları": span'in pod'unun (pod yoksa servisinin) logları,
                başlangıç ±5 dk, Logs sayfasında. Kaldırılan varlık çekmecesinin işlevi
                (lib/momentLogs). Public trace'te (serviceLinks kapalı) yok. */}
            {momentHref && (
              <Link to={momentHref} data-testid="span-moment-logs" title={tr('trace.momentLogs.tip')}
                style={{ marginLeft: 8, fontSize: 10, fontWeight: 400, color: 'var(--accent2)' }}>
                {tr('trace.momentLogs')}
              </Link>
            )}
          </>
        }>
          {spanLogs.length === 0 ? (
            <div style={{ fontSize: 11, color: spanLogsMeta.failed || spanLogsMeta.degraded ? 'var(--warn)' : 'var(--text3)', fontStyle: 'italic' }}>
              {spanLogsMeta.failed
                ? t('ui.g.logBackendIsUnreachableIt', lang)
                : spanLogsMeta.degraded
                  ? tf('ui.g.partialResultItIsUnknown', lang, { a: spanLogsMeta.degraded })
                  : uiT('ui.m.noLogsAttachedToThisTrace')}
            </div>
          ) : (
            spanLogs.map(l => (
              <div key={l.id} className="ps-log">
                <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span className={sevClass(l.severity)} style={{ fontSize: 11, fontWeight: 700, minWidth: 42 }}>
                    {l.severityText || sevName(l.severity)}
                  </span>
                  <span style={{ fontSize: 11, color: 'var(--text3)', fontFamily: 'var(--font-mono)' }}>
                    {tsShort(l.timestamp)}
                  </span>
                </div>
                <div style={{ fontSize: 12.5, marginTop: 2, whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{l.body}</div>
              </div>
            ))
          )}
        </Section>

        {/* Inline hotspots — only render when the span window
            had at least one parseable profile. Operators don't
            need a navigation to see "this span's time burned in
            method X". Click the row → open the profile that
            contributed the most samples to it (we don't track
            attribution per-row at this granularity, so it
            opens the most recent profile in the window). */}
        {unread && <QueryErrorInline {...unread} />}
        {spanHotspots && spanHotspots.profilesUsed > 0 && spanHotspots.hotspots.length > 0 && (
          <Section wide title={tr(spanHotspotsTitleKey(spanHotspots.match, span)).replace('{n}', String(spanHotspots.profilesUsed))}>
            <BreakdownBar b={spanHotspots.breakdown} />
            {/* v0.10.945 (tablo standardı T1) — statik tablo: sunucu top=10 döner,
                sıra örnek sayısı (sıralanmaz). Yüzde hücresinin nowrap'i
                `.ps-kv td:last-child`in pre-wrap'ini ezer: satır içi kalır. */}
            <table className="ps-kv" style={{ fontSize: 11 }}>
              <tbody>
                {spanHotspots.hotspots.map((h, i) => {
                  const total = spanHotspots.totalSamples || 1;
                  const pct = (h.self / total) * 100;
                  return (
                    <tr key={i}>
                      <td className="mono" style={{ paddingRight: 6 }} title={h.name}>
                        {clipMethod(h.name)}
                        <KindBadge kind={h.kind} />
                      </td>
                      <td className="num cell-muted" style={{ whiteSpace: 'nowrap', width: 80 }}>
                        {percent(pct, lang, { from: 'pct', digits: 1 })}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </Section>
        )}

        {profiles.length > 0 && (
          <Section wide title={uiT('ui.m.profilesInWindow', { a: profiles.length })}>
            {profiles.map(p => (
              <Link key={p.profileId} to={`/profile?id=${p.profileId}`}
                className="ps-event"
                style={{ display: 'flex', alignItems: 'center', gap: 8, textDecoration: 'none', color: 'var(--text)' }}>
                <span className="badge b-info">{p.profileType.toUpperCase()}</span>
                <span style={{ flex: 1, fontFamily: 'var(--font-mono)', fontSize: 11 }}>
                  {tsLong(p.startTime)} {p.durationMs > 0 && `· ${duration(p.durationMs, lang)}`}
                </span>
                <span style={{ color: 'var(--accent2)', display: 'inline-flex' }}>
                  <IconFlame size={14} />
                </span>
              </Link>
            ))}
          </Section>
        )}
      </div>
    </div>
    </ServiceLinkCtx.Provider>
    </AttrPivotCtx.Provider>
    </SpanK8sCtx.Provider>
  );
}

function Section({ title, children, wide }: { title: React.ReactNode; children: React.ReactNode; wide?: boolean }) {
  return (
    <div className={wide ? 'ps-sec ps-sec-wide' : 'ps-sec'}>
      <div className="ps-sec-title">{title}</div>
      {children}
    </div>
  );
}

// v0.10.945 (tablo standardı T1) — `.ps-kv` tabloları KeyValue'ya BİLEREK
// göçmedi: satır içi panelin Tempo yoğunluğu (anahtar sütunu içeriğe sığar,
// 11.5px, 2px satır — v0.10.686/692, `.span-panel-inline .ps-kv`) ve
// KioskSpanPanel ile ortak görünüm KeyValue'nun sabit 150px etiketinde yok.
// İkisi birlikte, KeyValue sıkı bir kip kazanınca göçer.
function KV({ children }: { children: React.ReactNode }) {
  return <table className="ps-kv ps-attrs"><tbody>{children}</tbody></table>;
}

/**
 * Renders one OTel-style exception block (type / message / stacktrace).
 * Stacktrace is shown in a scrollable monospace pre with a copy button.
 */
function ExceptionView({ service, resourceAttributes, type, message, stacktrace, escaped, time }: {
  /** Span'in servisi — stack frame'lerinin depo çözümü buna dayanır. */
  service?: string;
  /** v0.10.590 — olay anındaki sürüm buradan (image tag → service.version). */
  resourceAttributes?: Record<string, string> | null;
  type?: string;
  message?: string;
  stacktrace?: string;
  escaped?: string | boolean;
  time?: number;
}) {
  const [collapsed, setCollapsed] = useState(false);
  const stack = (stacktrace ?? '').toString();
  const escFlag = escaped === true || escaped === 'true';
  // shown = ÇİZİLEN ve SUNUCUYA GİDEN metin, aynı dizgi.
  //
  // İkisinin ayrışması sessiz bir kusur olurdu: sunucu `lineIndex`i
  // KENDİ gördüğü metnin indeksi olarak döner, ekranda başka bir
  // dizgi çizilirse süsler kayar. CRLF normalizasyonu (v0.5 döneminden
  // beri burada) bu yüzden fetch'ten ÖNCE, tek yerde koşuyor.
  // Kopyalama düğmesi HAM `stack`i kopyalamaya devam ediyor: operatör
  // "aynen gördüğüm gibi" bekler.
  const shown = useMemo(() => formatStack(stack), [stack]);
  // Uygulama-içi link kapalıysa (anonim /public/trace izleyicisi)
  // stack frame künyesi de İSTENMEZ: o yüzey şirket-içi DevOps
  // adreslerini duyurmamalı ve tanımadığımız bir alıcı için dış
  // sisteme istek açmamalıyız.
  const linksOn = useContext(ServiceLinkCtx).on;
  // FETCH-ON-OPEN: yalnız bu blok AÇIKKEN. Katlanmış bir exception
  // ya da stack'siz bir olay hiçbir istek üretmez; liste ön-getirmesi
  // YOK (ES-cost disiplini, CLAUDE.md).
  // v0.10.590 — olay anındaki sürüm resource attr'dan (image tag öncelikli);
  // sunucu bunu VCS ref'ine bağlamayı dener. Boşsa bugünkü davranış.
  const version = useMemo(() => runningVersion(resourceAttributes), [resourceAttributes]);
  const links = useStackFrameLinks({
    service: service ?? '',
    stack: shown,
    version,
    enabled: linksOn && !!service && !!shown && !collapsed,
  });
  // Uç `configured:false` dönerse, istek düşerse ya da hâlâ
  // koşuyorsa: frames YOK → StackTrace bugünkü düz metni çizer.
  // Bu yüzeyde hata/uyarı GÖSTERİLMEZ — stack'in kendisi zaten
  // operatörün okumak istediği şey ve onu bir hata kutusunun
  // arkasına koymak, çalışan bir özelliği geriletmek olurdu.
  const framed = links.data?.configured ? links.data : undefined;

  return (
    <div className="ex">
      <div className="ex-head">
        {type && <span className="ex-type">{type}</span>}
        {message && <span className="ex-msg">{message}</span>}
        {escFlag && <span className="badge b-err" style={{ marginLeft: 6 }}>ESCAPED</span>}
        <div style={{ marginLeft: 'auto', display: 'flex', gap: 6, alignItems: 'center' }}>
          {time && <span style={{ color: 'var(--text3)', fontSize: 11 }}>{tsLong(time)}</span>}
          {stack && <CopyButton value={stack} title={uiT('ui.m.copyStacktrace')} />}
          {/* v0.10.924 — buton bütünlüğü Faz 2: DisclosureButton (aria-expanded;
              glif ▸/▾ atomdan). Glif aria-hidden olduğu için ad aria-label'da. */}
          {stack && (
            <DisclosureButton expanded={!collapsed} aria-label="Stack trace"
              onClick={() => setCollapsed(c => !c)}
              title={collapsed ? uiT('ui.m.expand') : uiT('ui.m.collapse')} />
          )}
        </div>
      </div>
      {stack && !collapsed && (
        <StackTrace stack={shown}
          frames={framed?.frames}
          warning={framed?.revisionWarning}
          verified={framed?.revision?.verified === true} />
      )}
    </div>
  );
}

// formatStack — stack metninin KANONİK hâli.
//
// Yaptığı iş bilinçli olarak minik: CRLF → LF ve sondaki boşluğu kırp.
// Frame AYRIŞTIRMASI burada YOK ve olmayacak — o iş sunucuda
// (`internal/stackparse`), tek bir gramerle.
//
// v0.10.581'den beri bu fonksiyonun çıktısı İKİ yere birden gidiyor:
// ekrana çizilen metin ve `/api/devops/stack-frames`e gönderilen gövde.
// Bu bir tesadüf değil sözleşme: sunucu frame'leri `lineIndex` ile
// işaretliyor ve o indeks KENDİ gördüğü metnin indeksi. İki taraf farklı
// dizgi görürse süsler sessizce kayar — yanlış satır link olur ve hiçbir
// kapı bunu göremez. Normalizasyonu değiştiren, iki çağrı yerinin de
// AYNI dizgiyi aldığını doğrulamak zorunda (SpanDetail `shown`).
function formatStack(s: string): string {
  return s.replace(/\r\n/g, '\n').trimEnd();
}

// clipMethod shortens a fully-qualified function name for the
// narrow side-panel. Keeps the trailing token (the method
// itself) and prefixes "…" so the dropped namespace stays
// hinted. Full name is still on the row title attribute for
// hover.
function clipMethod(name: string, maxChars = 48): string {
  if (name.length <= maxChars) return name;
  return '…' + name.slice(name.length - maxChars + 1);
}

// serviceAttrHref — the attribute keys whose value IS a service identity
// get a link to that service's page (v0.8.371, operator-requested:
// "service ismine tıklayınca o service sayfasına gidebilmek").
//
// v0.9.966 — renamed off `serviceHref` (it shadowed the shared builder it
// should have been calling) and now carries the span's window.
function serviceAttrHref(
  k: string, v: string, window?: { fromNs: number; toNs: number },
): string | null {
  if (!v) return null;
  if (k === 'Service' || k === 'service.name' || k === 'peer.service') {
    return serviceHref(v, { range: window });
  }
  return null;
}

// ServiceLinkCtx toggles the links panel-wide without threading a
// prop through every Section/KV/Row call (v0.8.371).
//
// v0.9.966 — it now carries the SPAN'S OWN WINDOW as well, for the same
// reason it carried the toggle: threading it through Section/KV/Row would
// have touched every row in the panel. The window matters because a span is
// an EVENT — clicking `peer.service` on a span from 03:14 and landing on
// that service's sticky "now" page is the K1 failure in its purest form: the
// operator is looking at a specific millisecond and the destination answers
// about a different hour.
const ServiceLinkCtx = createContext<SpanLinkCtx & {
  on: boolean;
  window?: { fromNs: number; toNs: number };
  // v0.10.1525 — DB span kimliği + link penceresi (lib/dbSpanLinks.ts).
  db?: DbSpanRef | null;
  dbWindow?: { fromNs: number; toNs: number };
}>({ on: true });

// v0.10.1525 — DB attribute linkinin ipucu (hedef türüne göre).
const DB_LINK_HINT: Record<DbLinkKind, string> = {
  engine: 'dbspan.engineHint',
  database: 'dbspan.openDatabaseHint',
  statement: 'dbspan.statementDetailHint',
  table: 'dbspan.tableHint',
};

// SpanK8sCtx — v0.10.150: span başına TEK çözülmüş Kubernetes bağlamı;
// Resource satırları (k8s.pod.name / namespace / node / cluster) değeri
// entity odağına link yapar (operator-reported: "attribute'lardan
// tıklanabilsin"). null = bayrak kapalı / uygulama-içi link yok.
const SpanK8sCtx = createContext<SpanK8sContext | null>(null);

// AttrPivotCtx — v0.10.1555 (operatör: "Custom attribute'lara göre filtreleme
// yapabilmeli kullanıcılar"): span anı (ns); attribute satırı "= / ≠" ile o
// değere göre /traces'e süzgeçli geçer (attrTracesHref). 0 = eylem yok.
const AttrPivotCtx = createContext<number>(0);

// v0.10.945 — ölü `mono`/`pre` bayrakları (hiçbir çağıran vermiyordu) ve
// onların satır içi hücre stili silindi; değer hücresi `.ps-kv td:last-child`.
function Row({ k, v, copyable, scope }: {
  k: string; v: string; copyable?: boolean;
  /** v0.10.1555 — verilirse "bu değerle trace ara / hariç tut" eylemleri. */
  scope?: 'span' | 'resource';
}) {
  const links = useContext(ServiceLinkCtx);
  const k8s = useContext(SpanK8sCtx);
  const atNs = useContext(AttrPivotCtx);
  const eqHref = scope ? attrTracesHref({ key: k, value: v, atNs, resource: scope === 'resource' }) : null;
  const neHref = scope ? attrTracesHref({ key: k, value: v, atNs, resource: scope === 'resource', exclude: true }) : null;
  const tr = useT();
  const lang = useLang();
  // v0.10.34 — servis + endpoint tek çözücüde (spanEntityLinks.ts).
  // v0.10.150 — k8s attribute'ları entity odağına (k8sAttrHref).
  // v0.10.1525 — DB attribute'ları Databases / ifade detayına (dbSpanLinks.ts).
  const svcHref = spanAttrHref(k, v, links);
  const dbLink = svcHref || !links.on ? null : dbSpanAttrHref(k, v, links.db ?? null, links.dbWindow);
  const k8sHref = svcHref || dbLink ? undefined : k8sAttrHref(k, k8s);
  const href = svcHref ?? dbLink?.href ?? k8sHref;
  const title = dbLink ? tr(DB_LINK_HINT[dbLink.kind])
    : k8sHref ? tf('ui.g.entityDetailsAtSpanTime', lang, { a: k }) : k === 'url.full' || k === 'http.url' ? tr('span.openExternalHint') : `Open ${v} service page`;
  return (
    <tr>
      <td>{k}</td>
      <td className={attrValueMono(k, v) ? 'mono' : undefined}>
        {href
          ? <Link to={href} title={title}>{v}</Link>
          : v}
        {/* Eylemler satır hover'ında / klavye odağında görünür (operatör onayı 2026-12-31). */}
        <span className="ps-attr-acts">
          {copyable && v && <CopyButton value={v} title={uiT('ui.m.copy2', { a: k.toLowerCase() })} />}
          {eqHref && (
            <Link className="ps-attr-act" to={eqHref} title={tf('ui.g.tracesWhereLast24Hours', lang, { a: k, b: v })}
              aria-label={tf('ui.g.searchTracesWith', lang, { a: k, b: v })}>=</Link>
          )}
          {neHref && (
            <Link className="ps-attr-act" to={neHref} title={tf('ui.g.tracesWhereExcludeThisValue', lang, { a: k, b: v })}
              aria-label={tf('ui.g.searchTracesWith2', lang, { a: k, b: v })}>≠</Link>
          )}
        </span>
      </td>
    </tr>
  );
}

