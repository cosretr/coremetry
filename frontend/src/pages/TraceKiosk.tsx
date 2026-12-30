import { useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router';
import { Spinner, Empty } from '@/components/Spinner';
import { Button } from '@/components/ui';
import { CopyButton } from '@/components/CopyButton';
import { SvcBadge, svcColorIn, useTraceSvcColors } from '@/components/traces/shared';
import { TraceWaterfall } from '@/components/TraceWaterfall';
import { TraceLogsPanel } from './trace/TraceLogsPanel';
import { KioskSpanPanel } from './trace/KioskSpanPanel'; // v0.10.681 — alt span detayı
import { useEscLayer } from '@/lib/escLayer';
import { pickRootSpan, bundleLogsState, toggleSpanSelection, KIOSK_LOG_LIMIT_DEFAULT, KIOSK_LOG_LIMIT_MAX } from './trace/kioskModel';
import { AIExplainButton } from '@/components/ai/AIExplainButton'; // v0.10.732
import { CopilotChat } from '@/components/CopilotChat'; // v0.10.732
import { IconSparkles } from '@/components/icons';
import { useTraceBundle } from '@/lib/queries';
import { perSpanLogSignals, spanEventLogRows, splitGrpcMessageEvents } from '@/lib/traceEventLogs';
import { STORAGE_KEYS, getRaw, setRaw } from '@/lib/storage';
import { spanHasError } from '@/lib/otel';
import { fmtNs, tsLong, displaySpanName } from '@/lib/utils';
import { logsHref } from '@/lib/logsUrl';
import { useBranding } from '@/lib/branding';
import { t, tf, useLang, useT, uiT } from '@/lib/i18n';
import { partialBannerText, traceHeaderTotals, traceLoadFailureKind, TRACE_LOAD_FAILURE_KEY } from './trace/tracePartial'; // v0.10.2544
import { clearTraceAiContext, publishTraceAiContext, traceChatContext } from '@/lib/traceAiContext'; // v0.10.944
import { TelescopeIcon } from '@/components/TelescopeIcon';
import { Wordmark } from '@/components/Wordmark';
import { fmtInt } from '@/lib/format/number';

// TraceKiosk — v0.10.675 (trace kiosk modu Dilim 4; audit §2.4 yol B, §9).
//
// /trace?id=…&kiosk=1: kromsuz tam ekran şelale + loglar, yeni pencerede
// açılmak için. Kabuk dalı AppShell'de (v0.10.673: Sidebar / CopilotChat /
// kısayollar / Toaster mount edilmez, /api/events aboneliği kapalı). Veri
// TEK istekte (useTraceBundle → /api/traces/{id}/bundle): log/Oracle
// penceresi SUNUCUDA span'lerden kurulur, istemci penceresiz istek atmaz.
//
// Trace.tsx'e dokunulmadı (yalnız ?kiosk=1 dalı). Bu sayfa Topbar,
// breadcrumb, eylem şeridi, AI/dış-link düğmeleri ve SpanDetail ÇİZMEZ
// (v1 — audit §11 soru 2: şelale + loglar). Seçili span (?span=) yalnız
// vurgulanır ve URL'e yazılır; yazıcı Trace.tsx'inki gibi yalnız kendi
// param'ına dokunur (kiosk=1, id, range korunur).
export function TraceKiosk() {
  const [searchParams] = useSearchParams();
  const id = searchParams.get('id') ?? '';
  // v0.10.679 (operatör: "paylaşım görünümündeki gibi Coremetry adı ve logo da
  // olsa") — marka şeridi; özel marka (Settings → Branding) varsa onun
  // logosu/adı, yoksa OTel işareti + iki tonlu Wordmark (PublicTrace/Sidebar
  // ile aynı öğeler).
  const brand = useBranding();
  const tr = useT();
  const lang = useLang();
  const [selectedId, setSelectedId] = useState<string | null>(() => searchParams.get('span'));
  const [revealSpanId] = useState<string | null>(() => searchParams.get('span'));
  // "Daha fazla" = limit 500 → 1000 (sunucu tavanı); anahtar değişir, eski
  // sayfa cache'te kalır; ötesi /logs bağlantısı (audit §9).
  const [logLimit, setLogLimit] = useState(KIOSK_LOG_LIMIT_DEFAULT);
  const bundleQ = useTraceBundle(id || undefined, { logLimit });
  const bundle = bundleQ.data;
  const spans = useMemo(() => bundle?.spans ?? [], [bundle]);
  const analysis = bundle?.analysis;
  const svcColors = useTraceSvcColors(spans, analysis?.services); // hap, şelale ve panel aynı harita
  const root = useMemo(() => pickRootSpan(spans, analysis), [spans, analysis]);
  // v0.10.681 — seçili span'in alt paneli (Tempo düzeni); Esc kapatır.
  const selectedSpan = useMemo(
    () => (selectedId ? spans.find(s => s.spanId === selectedId) ?? null : null),
    [spans, selectedId]);
  useEscLayer(!!selectedSpan, () => setSelectedId(null));

  useEffect(() => {
    if (typeof window === 'undefined' || !id) return;
    const url = new URL(window.location.href);
    if (selectedId) url.searchParams.set('span', selectedId);
    else url.searchParams.delete('span');
    window.history.replaceState({}, '', url.toString());
  }, [selectedId, id]);

  useEffect(() => {
    document.title = root ? `${displaySpanName(root)} · Trace kiosk` : 'Trace kiosk';
  }, [root]);

  // v0.10.944 — /trace ile aynı: sayfa-yerel CoSRE çekmecesinin bağlam
  // şeridi ve takip turlarının page/env/pencere alanları (lib/traceAiContext).
  useEffect(() => {
    publishTraceAiContext(traceChatContext(spans, { traceId: id, spanId: selectedId }));
  }, [spans, id, selectedId]);
  useEffect(() => () => clearTraceAiContext(id), [id]);

  // Span event'leri (sıfır-ES bacağı) + gRPC gürültü süzgeci — Trace.tsx ile
  // aynı tercih anahtarı (küresel, trace başına değil).
  const eventRows = useMemo(() => spanEventLogRows(spans), [spans]);
  const [showGrpcMsgs, setShowGrpcMsgs] = useState(
    () => getRaw(STORAGE_KEYS.traceShowGrpcMsgs) === '1');
  const toggleGrpcMsgs = () => setShowGrpcMsgs(v => {
    setRaw(STORAGE_KEYS.traceShowGrpcMsgs, v ? '0' : '1');
    return !v;
  });
  const { visible: shownEventRows, hidden: hiddenGrpcMsgs } = useMemo(
    () => (showGrpcMsgs ? { visible: eventRows, hidden: 0 } : splitGrpcMessageEvents(eventRows)),
    [eventRows, showGrpcMsgs]);
  const logsState = useMemo(() => bundleLogsState(bundle, bundleQ.isError), [bundle, bundleQ.isError]);
  const logSignals = useMemo(
    () => perSpanLogSignals(logsState.logs ?? undefined, eventRows),
    [logsState.logs, eventRows]);

  if (!id) return <Empty icon="?" title={t('ui.t.noTraceId', lang)} />;
  if (bundleQ.isLoading) return <Spinner />;
  // v0.10.2544 — ham "yüklenemedi" yerine neden (zaman aşımı / çok büyük).
  if (bundleQ.isError || !bundle) return <Empty icon="⚠" title={tr(TRACE_LOAD_FAILURE_KEY[traceLoadFailureKind(bundleQ.error)])} />;
  if (spans.length === 0) {
    return bundle.source === 'mv_only'
      ? <Empty icon="≡" title={uiT('ui.m.traceAgedOutOfRawSpans')}>{t('ui.t.rawSpansPastRetention', lang)}</Empty>
      : <Empty icon="≡" title={uiT('ui.m.traceNotFound')} />;
  }

  // Trace.tsx:397-408 ile aynı türetimler; spread yerine döngü (50k span).
  let minT = Infinity;
  let maxT = -Infinity;
  for (const s of spans) {
    if (s.startTime > 0 && s.startTime < minT) minT = s.startTime;
    if (s.endTime > maxT) maxT = s.endTime;
  }
  // v0.10.2544 — kısmi trace'te süre / span / hata MV toplamından (Trace.tsx ile tek kural).
  const partial = bundle.partial;
  const hdr = partial ? traceHeaderTotals(spans, partial) : null;
  const totalNs = hdr ? hdr.totalNs : Number.isFinite(minT) && Number.isFinite(maxT) ? Math.max(0, maxT - minT) : 0;
  const hasErr = spans.some(s => spanHasError(s));
  const errSpans = hdr ? hdr.errSpans : spans.filter(s => spanHasError(s)).length;
  const spanCount = hdr ? hdr.spanCount : spans.length;
  const svcCount = new Set(spans.map(s => s.serviceName)).size;
  const traceServices = [...new Set(spans.map(s => s.serviceName).filter(Boolean))];
  const canMore = bundle.truncated.logs && logLimit < KIOSK_LOG_LIMIT_MAX;
  const allLogsHref = logsHref({
    window: bundle.window ? { fromNs: bundle.window.from, toNs: bundle.window.to } : null,
    traceId: id,
  });

  return (
    <div className="trace-kiosk">
      <div className="trace-kiosk__brand">
        {brand.logoDataUri
          ? <img className="trace-kiosk__logo" src={brand.logoDataUri} alt="" />
          : <TelescopeIcon size={26} />}
        <div>
          <div className="trace-kiosk__brand-name"><Wordmark name={brand.appName} /></div>
          <div className="trace-kiosk__brand-sub">{t('ui.t.traceKioskReadOnly', lang)}</div>
        </div>
        <div className="trace-kiosk__brand-spacer" />
        {/* v0.10.680 (operatör: "sağ tarafta log izleme linki de olsa") — bu
            trace'in logları tam Logs sayfasında, yeni pencerede; URL üreticiden
            (logsHref: traceId + span penceresi ±). */}
        {/* v0.10.732 (operatör: "Kiosk modunda da Explain trace yapılabilsin")
            — Trace sayfasındaki ile aynı affordance; adrese `?ai=trace` yazar
            (v0.10.731 kısa biçim, id sayfanın ?id='sinden), çekmeceyi aşağıdaki
            sayfa-yerel CopilotChat (launcher kapalı) açar. copilot kapalıysa
            buton kendini gizler. */}
        {/* v0.10.944 — /trace ile aynı ad ve ipucu (i18n). */}
        <AIExplainButton subject={{ kind: 'trace', id }} size="sm"
          title={tr('ai.askCosreTraceHint')}
          label={<><IconSparkles /> <span style={{ marginLeft: 6 }}>{tr('ai.askCosre')}</span></>} />
        <a className="trace-kiosk__brand-link" href={allLogsHref} target="_blank" rel="noopener noreferrer"
          title={t('ui.t.openTraceSLogs', lang)}>{uiT('ui.m.logs5')}</a>
      </div>
      <div className="trace-kiosk__head">
        {root && <SvcBadge name={root.serviceName} color={svcColorIn(svcColors, root.serviceName)} />}
        <span className="trace-kiosk__title" title={root ? displaySpanName(root) : id}>
          {root ? displaySpanName(root) : 'Trace'}
        </span>
        {/* v0.10.929 (K5) — /trace başlığıyla aynı: sağlıklı trace rozetsiz, kelime sr-only. */}
        {hasErr
          ? <span className="badge b-err">ERROR</span>
          : <span className="sr-only">OK</span>}
        {errSpans > 0 && <span className="cell-hint">{uiT('ui.m.errorSpansN', { n: errSpans })}</span>}
        <code className="trace-kiosk__id">{id}<CopyButton value={id} title={uiT('ui.m.copyTraceId')} /></code>
        {bundle.source === 'tempo' && <span className="badge b-info" title={uiT('ui.m.sourceTempoFallback')}>Tempo</span>}
        {bundle.spanCapped && (
          <span className="badge b-warn" title={t('ui.t.50kSpanCapWas', lang)}>
            {t('ui.f.spanCap', lang)}{bundle.spanTotal ? ` · ${fmtInt(bundle.spanTotal)}` : ''}
          </span>
        )}
        {/* v0.10.1347 — /trace özet şeridiyle aynı: ölçüler sağa dayalı küme. */}
        <span className="trace-summary__measures">
          <span className="trace-summary__dur" title={t('ui.t.totalTraceDurationFirst', lang)}>⏱ {fmtNs(totalNs)}</span>
          <span>{uiT('ui.m.spansN', { n: spanCount })} · {uiT('ui.m.servicesN', { n: svcCount })}</span>
          {root && <span title={t('ui.t.traceStartRootSpan', lang)}>{tsLong(root.startTime)}</span>}
        </span>
      </div>
      {partial && (
        <div className="trace-partial-banner" role="status" data-testid="trace-partial-banner">
          {partialBannerText(partial, tr, lang)}
        </div>
      )}
      <TraceWaterfall
        spans={spans}
        selectedId={selectedId}
        onSelect={id => setSelectedId(prev => toggleSpanSelection(prev, id))} // v0.10.685 — tekrar tık kapatır
        analysis={analysis}
        svcColors={svcColors}
        revealSpanId={revealSpanId}
        logSignals={logSignals}
        renderDetail={id => (selectedSpan && selectedSpan.spanId === id ? (
          /* v0.10.682 — panel tıklanan satırın HEMEN altında (Tempo), şelalenin
             altında değil (operatör düzeltmesi). */
          <KioskSpanPanel
            span={selectedSpan}
            svcColor={svcColorIn(svcColors, selectedSpan.serviceName)}
            traceStartNs={Number.isFinite(minT) ? minT : selectedSpan.startTime}
            logs={logsState.logs ?? []}
            eventRows={eventRows}
            onClose={() => setSelectedId(null)}
          />
        ) : null)}
      />
      <div className="trace-kiosk__logs">
        <div className="trace-kiosk__logs-head">
          <span>{uiT('ui.m.logs')}</span>
          {bundle.truncated.logs && (canMore
            ? (
              <Button variant="secondary" size="xs" loading={bundleQ.isFetching}
                onClick={() => setLogLimit(KIOSK_LOG_LIMIT_MAX)}>
                {tf('ui.g.moreFirst', lang, { n: KIOSK_LOG_LIMIT_MAX })}
              </Button>
            ) : (
              <a href={allLogsHref} target="_blank" rel="noopener">{t('ui.t.openAllLogs', lang)}</a>
            ))}
        </div>
        <TraceLogsPanel
          logs={logsState.logs}
          degraded={logsState.degraded}
          logsTotal={logsState.logsTotal}
          eventRows={shownEventRows}
          oracleRows={logsState.oracleRows}
          oracleError={logsState.oracleError}
          hiddenGrpcMsgs={hiddenGrpcMsgs}
          showGrpcMsgs={showGrpcMsgs}
          onToggleGrpcMsgs={toggleGrpcMsgs}
          traceServices={traceServices}
        />
      </div>
      {/* v0.10.732 — çekmece yalnız ?ai= öznesiyle; FAB/rozet/nudge YOK (kiosk
          kromsuz kalır). Kabuğun kiosk dalı CopilotChat çizmediği için burada. */}
      <CopilotChat launcher={false} />
    </div>
  );
}
