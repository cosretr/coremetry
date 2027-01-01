// MLSourceChart — v0.10.2033 (operatör: "Servis messaging sayfasındaki grafik
// daha iyi anlatıyor", "Trace anomalide Traces sayfası daha iyi gösteriyor").
// Detayın TEK grafiği: sinyalin servis sayfasında çizilen paneli, aynı sorgu
// ve aynı bileşenle (mlSourcePanel.ts eşlemesi), olayı çevreleyen pencerede.
// Panel yoksa / veri gelmezse / hata olursa kayıtlı 5 dakikalık görüntü
// (fallback) çizilir ve başlık bunu söyler. Sayfa açılışında en çok BİR
// kaynak isteği (Kafka: tek PromQL range; Traces: tek spanMetricBatch;
// Log (v0.10.2035): tek /api/anomalies/log-chart = tek ES _search; metrik /
// bağımlılık (v0.10.2036): tek /api/ml/source-series = tek VM ya da Thanos
// aralık sorgusu).
import { readErrorMessage } from '@/lib/readError';
import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { HttpChartPanel } from '@/pages/service/httpMetricsViz';
import { LogsHistogram } from '@/components/LogsHistogram';
import { logsHref } from '@/lib/logsUrl';
import { VolumeChart } from '@/components/traces/VolumeChart';
import { useHttpPromql } from '@/lib/queries/httpMetrics';
import { relabel, stepSeconds, RATE_WINDOW_FLOOR_S } from '@/lib/httpMetrics';
import { kafkaPanels } from '@/lib/kafkaMetrics';
import { api, isCanceled } from '@/lib/api';
import { serviceHref } from '@/lib/serviceHref';
import { operationTracesHref, tracesPivotHref } from '@/lib/pivotHref';
import { fmtClock } from '@/lib/utils';
import { t as tl, tf, useLang, useT, type Lang, currentLang } from '@/lib/i18n'; // v0.10.2291 — kaynak / işaret / bağlantı metni arayüz dilinde
import { dslService, entryLatencyDSL } from '@/lib/entrySpans';
import { metricRedSeries, metricRedUnit } from '@/components/cosreChartSpec';
import { kafkaPanelLink } from '@/lib/kafkaMetrics'; // v0.10.2489 — lag grafiği Metrics açılışı
import { useMetricsExpand } from '@/components/chart/useMetricsExpand'; // v0.10.2489 — grafiğe tık → Metrics
import { CpuThrottlePanel } from '@/features/anomalies/CpuThrottlePanel';
import type { MLEvent, MLSourceSeries, SpanMetricSeries } from '@/lib/types';
import type { Threshold } from '@/lib/chart/thresholdLines';
import { highlightColors, liveGapLine, sourceGapReason, type ServiceRedAgg, thanosSourceText, panelWindow, peakInRange, sourcePanelFor, topContributors, type Contributors, type SourcePanel } from './mlSourcePanel';

const hm = (ns: number) => fmtClock(new Date(ns / 1e6)).slice(0, 5);
const cssVar = (t: string) => getComputedStyle(document.documentElement).getPropertyValue(t);
const marksText = (open: boolean, startNs: number, endNs: number, lang: Lang) =>
  (open ? tf('mlx.marks.open', lang, { d: hm(startNs) }) : tf('mlx.marks.closed', lang, { d: hm(startNs), e: hm(endNs) }));
const stepText = (step: number, lang: Lang) =>
  (step < 60 ? tf('aed.unit.s', lang, { n: step }) : tf('aed.unit.m', lang, { n: Math.round(step / 60) }));
export const detectedRegion = (startNs: number, endNs: number, lang: Lang) =>
  [{ fromSec: Math.floor(startNs / 1e9), toSec: Math.floor(endNs / 1e9), label: tf('mlx.region.detected', lang, { t: hm(startNs) }), color: 'var(--text3)', subtle: true }];

export interface SourceChartProps {
  lead: Pick<MLEvent, 'detector' | 'signal' | 'code' | 'service' | 'startedAt' | 'lastSeen' | 'pod' | 'evidence'>;
  open: boolean;
  /** Kayıtlı 5 dakikalık görüntü (yedek). */
  fallback: ReactNode;
  /** Suçlu seri(ler) — panel verisinden (yalnız Kafka paneli). */
  onContributors?: (c: Contributors) => void;
  /** v0.10.2035 — kartın Logs bağlantısı (log olayı): grafik süzgeci buradan. */
  logsLink?: string;
  /** v0.10.2044 — panelin olay aralığındaki tepesi (cümle panelin ölçüsünü söylesin); veri yoksa null. */
  onPeak?: (peak: number | null) => void;
  /** Düşüş olayında en küçük değer. */
  direction?: string;
  /** v0.10.2480 — canlı grafiğin sorgusu ve adımı (Teknik ayrıntılar); kaynak serisi yolu dışında çağrılmaz. */
  onQuery?: (q: ChartQueryInfo) => void;
  /** v0.10.2512 — Problem detayı: saklı normal değer (ms) çizgisi; yalnız ms birimli panelde çizilir. */
  normalMs?: { value: number; label: string };
  /** v0.10.2512 — servis RED panelinin istatistiği (cümle medyanı söylüyorsa p50). */
  redAgg?: { agg: ServiceRedAgg; label: string };
  /** v0.10.2512 — işaret satırına ek not (ör. grafiğin gösterdiği istatistik). */
  note?: string;
  /** 2026-12-18 — öncü olayın kimliği: kimlikle okunan paneller (CPU throttle) için; yoksa panel çizilemez. */
  eventId?: string;
}

/** v0.10.2480 — canlı grafiğin denenen sorgusu: ifade, adım, etiketlerin
 *  kaynağı ve (çizilemediyse) nedeni. Sır taşımaz (ifade + neden metni). */
export interface ChartQueryInfo { expr: string; stepSec: number; labels?: string; reason?: string }

function Frame({ title, source, marks, link, children }: {
  /** Boş: panelin kendi başlığı yeter (Messaging / metrik paneli başlık taşır; v0.10.2044 tek başlık). */
  title?: string; source: string; marks: string; link?: { label: string; href: string }; children: ReactNode;
}) {
  const t = useT();
  return (
    <div data-testid="ml-source-chart" className="rounded-md border border-border bg-card px-3 py-2.5">
      <p className="m-0 mb-1.5 text-xs">
        {/* v0.10.2204 — hangisi çiziliyor: canlı seri (kayıtlı görüntü değil). */}
        <span data-testid="ml-course-kind" className="text-muted-foreground">{t('mlCourse.live')} · </span>
        {title && <span className="font-semibold">{title} · </span>}
        <span className="text-muted-foreground">{source}</span>
      </p>
      {children}
      <p className="m-0 mt-1.5 flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <span data-testid="ml-source-marks">{marks}</span>
        {link && <Link to={link.href}>{link.label} ↗</Link>}
      </p>
    </div>
  );
}

export function MLSourceChart({ lead, open, fallback, onContributors, logsLink, onPeak, direction, onQuery, normalMs, redAgg, note, eventId }: SourceChartProps) {
  const lang = useLang();
  const panel = useMemo(() => sourcePanelFor(lead, 1, logsLink, lang), [lead, logsLink, lang]);
  // Pencere bir kez (sayfa açılışı) sabitlenir: her render'da now() oynarsa sorgu anahtarı değişirdi.
  const [win] = useState(() => panelWindow(lead.startedAt, lead.lastSeen, open, Date.now() * 1e6));
  const marks = marksText(open, lead.startedAt, lead.lastSeen, lang) + (note ? ` · ${note}` : '');
  const normalLine = normalMs ? [{ value: normalMs.value, label: normalMs.label }] : undefined;
  if (panel.kind === 'kafka-lag') return <KafkaLag panel={panel} win={win} lead={lead} marks={marks} fallback={fallback} onContributors={onContributors} onPeak={onPeak} direction={direction} />;
  if (panel.kind === 'traces') return <TracesStrip panel={panel} win={win} marks={marks} fallback={fallback} />;
  if (panel.kind === 'metric') return <MetricSeries panel={panel} win={win} lead={lead} marks={marks} fallback={fallback} onPeak={onPeak} direction={direction} onQuery={onQuery} normalLine={normalLine} />;
  if (panel.kind === 'logs') return <LogsChart panel={panel} win={win} lead={lead} marks={marks} fallback={fallback} />;
  // 2026-12-18 — CPU throttle: Problem detayının pod başına grafiği (tek grafik; kayıtlı görüntü yedeği yok,
  // veri gelmezse kartın içinde "veri yok"). Pencere olayın kendisi; yeniden okuma olayın lastSeen dakikasıyla.
  if (panel.kind === 'cpu-throttle') {
    if (!eventId) return <Gap reason={tl('mlx.reason.noPanel', lang)}>{fallback}</Gap>;
    return (
      <div data-testid="ml-source-chart" className="rounded-md border border-border bg-card px-3 py-2.5">
        <CpuThrottlePanel eventId={eventId} startNs={lead.startedAt} endNs={lead.lastSeen} open={open}
          refreshKey={Math.floor(lead.lastSeen / 60e9)} variant="inline" storageKey="ml-cpu-throttle" />
        <div data-testid="ml-source-marks" className="mt-1.5 text-xs text-muted-foreground">{marks}</div>
      </div>
    );
  }
  if (panel.kind === 'service-red') {
    const r = redAgg ?? { agg: panel.agg, label: panel.label };
    return <ServiceRedChart service={panel.service} agg={r.agg} label={r.label} startedAt={lead.startedAt} lastSeen={lead.lastSeen} open={open} fallback={fallback}
      thresholds={r.agg === 'p50' || r.agg === 'p99' ? normalLine : undefined} note={note} />;
  }
  // v0.10.2061 — metrik olayında kayıtlı görüntüye düşüş nedeniyle söylenir.
  if (lead.signal === 'metric') return <Gap reason={panel.reason}>{fallback}</Gap>;
  return <>{fallback}</>;
}

function Gap({ reason, children }: { reason?: string; children: ReactNode }) {
  const lang = useLang();
  return (
    <>
      <p data-testid="ml-source-gap" className="m-0 mb-1.5 text-xs text-muted-foreground">{liveGapLine(reason, lang)}</p>
      {children}
    </>
  );
}

function KafkaLag({ panel, win, lead, marks, fallback, onContributors, onPeak, direction }: {
  panel: Extract<SourcePanel, { kind: 'kafka-lag' }>; win: { fromNs: number; toNs: number };
  lead: SourceChartProps['lead']; marks: string; fallback: ReactNode; onContributors?: (c: Contributors) => void;
  onPeak?: (p: number | null) => void; direction?: string;
}) {
  const lang = useLang();
  const def = useMemo(() => kafkaPanels({ service: panel.service }, lang).find(p => p.id === 'lag'), [panel.service, lang]);
  const items = useMemo(() => (def ? def.queries.map((q, i) => ({ id: `lag#${i}`, expr: q.expr, instant: false })) : []), [def]);
  const r = useHttpPromql(items, { from: win.fromNs, to: win.toNs }, !!def);
  const series: SpanMetricSeries[] = useMemo(
    () => (def ? def.queries.flatMap((q, i) => relabel(r.data[`lag#${i}`], q.legend)) : []),
    [def, r.data]);
  const pending = items.some(it => r.pending(it.id));
  const failed = items.some(it => r.error(it.id));
  const empty = !pending && series.every(s => !(s.points ?? []).length);
  const contributors = useMemo(() => topContributors(series), [series]);
  useEffect(() => { if (!pending && onContributors) onContributors(contributors); }, [pending, contributors, onContributors]);
  const peak = useMemo(() => peakInRange(series, lead.startedAt, lead.lastSeen, direction), [series, lead.startedAt, lead.lastSeen, direction]);
  useEffect(() => { if (!pending && onPeak) onPeak(failed ? null : peak); }, [pending, failed, peak, onPeak]);
  const range = useMemo(() => ({ preset: 'custom' as const, fromMs: Math.floor(win.fromNs / 1e6), toMs: Math.ceil(win.toNs / 1e6) }), [win]);
  const expand = useMetricsExpand({ service: panel.service, range, src: 'vm' });
  if (!def || failed || empty) return <>{fallback}</>;
  const step = stepSeconds(Math.max(60, Math.round((win.toNs - win.fromNs) / 1e9)));
  return (
    <Frame source={tf('mlx.src.kafka', lang, { step: stepText(step, lang) })}
      marks={marks} link={{ label: tl('mlx.link.messaging', lang), href: serviceHref(lead.service, { tab: 'messaging', range }) }}>
      <HttpChartPanel title={def.title} series={series} unit={def.unit} stepSec={step} loading={pending}
        syncKey="ml-source" legendKey="ml-source:kafka-lag" legendOpen={false}
        regions={detectedRegion(lead.startedAt, lead.lastSeen, lang)} onExpandClick={expand(kafkaPanelLink(def))} />
    </Frame>
  );
}

function TracesStrip({ panel, win, marks, fallback }: {
  panel: Extract<SourcePanel, { kind: 'traces' }>; win: { fromNs: number; toNs: number };
  marks: string; fallback: ReactNode;
}) {
  const [data, setData] = useState<{ count: SpanMetricSeries[]; errors: SpanMetricSeries[]; rt: SpanMetricSeries[] } | null | undefined>(undefined);
  const lang = useLang();
  useEffect(() => {
    const ctl = new AbortController();
    const filters = [
      { k: 'kind', op: 'IN', v: ['server', 'consumer'] },
      panel.byRoute ? { k: 'http.route', op: '=', v: [panel.operation] } : { k: 'name', op: '=', v: [panel.operation] },
    ];
    api.spanMetricBatch({
      from: win.fromNs, to: win.toNs, step: 60,
      filters: JSON.stringify(filters),
      dsl: dslService(panel.service),
      aggs: [
        { name: 'count', agg: 'count' },
        { name: 'errors', agg: 'errors' },
        { name: 'rt', agg: panel.stat, field: 'duration_ms' },
      ],
    }, ctl.signal)
      .then(res => setData({ count: res.series.count ?? [], errors: res.series.errors ?? [], rt: res.series.rt ?? [] }))
      .catch((e: unknown) => { if (!isCanceled(e)) setData(null); });
    return () => ctl.abort();
  }, [panel, win]);
  if (data === null) return <>{fallback}</>;
  const empty = data !== undefined && data.count.every(s => !(s.points ?? []).length);
  if (empty) return <>{fallback}</>;
  const range = { fromNs: win.fromNs, toNs: win.toNs };
  const href = panel.byRoute
    ? tracesPivotHref({ window: range, service: panel.service, minMs: panel.minMs, hasError: panel.errorsFirst || undefined,
      filters: JSON.stringify([{ k: 'http.route', op: '=', v: [panel.operation] }]) })
    : operationTracesHref({ window: range, service: panel.service, operation: panel.operation, hasError: panel.errorsFirst || undefined });
  const title = panel.errorsFirst ? tf('mlx.tr.errTitle', lang, { op: panel.operation }) : tf('mlx.tr.rtTitle', lang, { op: panel.operation, stat: panel.stat });
  return (
    <Frame title={title} source={tl('mlx.src.traces', lang)}
      marks={marks} link={{ label: tl('mlx.link.traces', lang), href }}>
      <VolumeChart count={data?.count ?? null} errors={data?.errors ?? null} latency={data?.rt ?? null} stat={panel.stat}
        height={150} xRange={{ from: win.fromNs / 1e9, to: win.toNs / 1e9 }} />
    </Frame>
  );
}

/** v0.10.2035 — log olayı: Logs sayfasının histogramı (seviye bantlı), kartın
 *  Logs bağlantısının süzgeciyle; kova sunucuda (≤ 3 sa → 1 dk). Hata ya da
 *  pencerede hiç log yoksa kayıtlı görüntü. */
function LogsChart({ panel, win, lead, marks, fallback }: {
  panel: Extract<SourcePanel, { kind: 'logs' }>; win: { fromNs: number; toNs: number };
  lead: SourceChartProps['lead']; marks: string; fallback: ReactNode;
}) {
  const [state, setState] = useState<'loading' | 'ok' | 'fallback'>('loading');
  const lang = useLang();
  const filter = useMemo(() => ({ service: panel.service, search: panel.search, pattern: panel.pattern, severity: panel.severity, traceId: '', spanId: '' }), [panel]);
  const range = useMemo(() => ({ from: win.fromNs, to: win.toNs }), [win]);
  const regions = useMemo(() => detectedRegion(lead.startedAt, lead.lastSeen, lang),
    [lead.startedAt, lead.lastSeen, lang]);
  const onSeries = useCallback((s: { name: string; total: number }[] | null) => {
    setState(s && s.some(x => x.total > 0) ? 'ok' : 'fallback');
  }, []);
  if (state === 'fallback') return <>{fallback}</>;
  const href = logsHref({ service: panel.service, q: panel.search || undefined, pattern: panel.pattern, severity: panel.severity || undefined, window: { fromNs: win.fromNs, toNs: win.toNs } });
  const what = panel.pattern ? tf('mlx.logs.pattern', lang, { p: panel.pattern })
    : tl(panel.search ? 'mlx.logs.search' : panel.severity > 0 ? 'mlx.logs.errors' : 'mlx.logs.all', lang);
  return (
    <Frame title={`${panel.service} · ${what}`} source={tl('mlx.src.logs', lang)}
      marks={marks} link={{ label: tl(panel.search || panel.pattern ? 'mlx.openLogs.tpl' : 'mlx.openLogs', lang), href }}>
      <LogsHistogram source="anomaly" range={range} filter={filter} onSeries={onSeries} height={150} regions={regions} />
    </Frame>
  );
}

/** v0.10.2036 — metrik / bağımlılık olayı: dedektörün kendi ifadesi, servis
 *  kapsamlı (VM) ya da servisin pod'ları (Thanos, pod başına); Messaging
 *  paneliyle aynı bileşen. Hata ya da boş → kayıtlı görüntü. */
function MetricSeries({ panel, win, lead, marks, fallback, onPeak, direction, onQuery, normalLine }: {
  panel: Extract<SourcePanel, { kind: 'metric' }>; win: { fromNs: number; toNs: number };
  lead: SourceChartProps['lead']; marks: string; fallback: ReactNode; onPeak?: (p: number | null) => void; direction?: string;
  onQuery?: (q: ChartQueryInfo) => void;
  normalLine?: Threshold[];
}) {
  const [data, setData] = useState<MLSourceSeries | null | undefined>(undefined);
  // v0.10.2480 — isteğin kendi hatası (HTTP durumu / zaman aşımı); eskiden yutulup "kaynak okunamadı" deniyordu.
  const [reqErr, setReqErr] = useState<string | null>(null);
  const lang = useLang();
  useEffect(() => {
    const ctl = new AbortController();
    setReqErr(null);
    api.mlSourceSeries({ detector: panel.detector, service: panel.service, code: panel.code, family: panel.family, measure: panel.measure,
      svcLabel: panel.labels?.svc, routeLabel: panel.labels?.route, statusLabel: panel.labels?.status, from: win.fromNs, to: win.toNs }, ctl.signal)
      .then(setData)
      .catch((e: unknown) => { if (!isCanceled(e)) { setReqErr(readErrorMessage(e, currentLang(), false, true)); setData(null); } });
    return () => ctl.abort();
  }, [panel, win]);
  const gapReason = data === undefined ? undefined : sourceGapReason(data, reqErr, lang);
  useEffect(() => {
    if (!onQuery || data === undefined) return;
    onQuery({ expr: data?.query?.expr ?? '', stepSec: data?.stepSec ?? 0, labels: data?.labels, reason: gapReason });
  }, [data, gapReason, onQuery]);
  const regions = useMemo(() => detectedRegion(lead.startedAt, lead.lastSeen, lang),
    [lead.startedAt, lead.lastSeen, lang]);
  // Tepe yalnız tek seride (VM: dedektörün ölçtüğü seri). Thanos pod başına
  // çizer; pod tepesi servis değeri değil → cümle dedektör değerinde kalır.
  useEffect(() => {
    if (!onPeak || data === undefined) return;
    onPeak(data && !panel.cluster && data.series.length === 1 ? peakInRange(data.series, lead.startedAt, lead.lastSeen, direction) : null);
  }, [data, panel.cluster, lead.startedAt, lead.lastSeen, direction, onPeak]);
  // v0.10.2055 — sapan pod tek renkli, diğerleri gri (renk yalnız sapmada).
  const names = useMemo(() => (data?.series ?? []).map(s => s.groupKey.join(' · ')), [data]);
  const colors = useMemo(() => highlightColors(names, panel.highlight, cssVar), [names, panel.highlight]);
  const range = useMemo(() => ({ preset: 'custom' as const, fromMs: Math.floor(win.fromNs / 1e6), toMs: Math.ceil(win.toNs / 1e6) }), [win]);
  // v0.10.2489 — grafiğe tık → Metrics: dedektörün birebir ifadesi (VM, kod kipi). Thanos (cluster) ifadesi
  // Metrics'te aynı cluster kapsamıyla açılamıyor → affordance yok (yanlış sorguya götürmez).
  const expand = useMetricsExpand({ service: panel.service, range, src: 'vm' });
  // v0.10.2061 — canlı seri yoksa nedeni tek satır, altında kayıtlı görüntü (sessiz düşüş yok).
  if (data === null || (data && !data.series.some(x => (x.points ?? []).length))) return <Gap reason={gapReason}>{fallback}</Gap>;
  const q = data?.query;
  const thanos = !!panel.cluster;
  const byPod = thanos || !!q?.by;
  const step = data?.stepSec ?? 60;
  const stepTxt = stepText(step, lang);
  const title = `${q?.label ?? panel.code}${thanos ? ` · ${panel.cluster}` : ''}`;
  const tail = data?.truncated ? tl('mlx.src.capped', lang) : '';
  const source = thanos
    ? tf('mlx.src.thanos', lang, { panel: thanosSourceText(q?.panel, lang), step: stepTxt, cluster: panel.cluster, tail })
    : q?.by ? tf('mlx.src.vmPod', lang, { step: stepTxt, tail })
      : tf('mlx.src.vm', lang, { step: stepTxt });
  const link = thanos
    ? { label: tl('mlx.link.clusters', lang), href: serviceHref(panel.service, { tab: 'infra', range, params: { icluster: panel.cluster } }) }
    : { label: tl('mlx.link.service', lang), href: serviceHref(panel.service, { range }) };
  const note = panel.highlight
    ? (colors.size ? tf('mlx.pod.hl', lang, { pod: panel.highlight, n: names.length - 1 }) : tf('mlx.pod.hlNone', lang, { pod: panel.highlight }))
    : undefined;
  return (
    <Frame source={source} marks={marks} link={link}>
      <HttpChartPanel title={title} series={data?.series ?? []} unit={chartUnit(q?.unit)} stepSec={step} loading={data === undefined}
        syncKey="ml-source" legendKey={`ml-source:${panel.detector}`} legendOpen={byPod} regions={regions}
        seriesColors={colors} note={note} onExpandClick={thanos ? undefined : expand(q?.expr ? { code: q.expr } : null)}
        thresholds={chartUnit(q?.unit) === 'ms' ? normalLine : undefined} />
    </Frame>
  );
}

/** SAF: dedektör birimi → grafik birimi. */
function chartUnit(u?: string): string {
  switch (u) {
    case 'bytes': return 'bytes';
    case 'ms': return 'ms';
    case 's': return 's';
    case 'core': return 'cores';
    default: return u ?? '';
  }
}

/** v0.10.2036 — eski anomaly_events log türlerinin (log_template_new: olayın
 *  LogQuery'si; log_pattern: küratörlü desen adı) detay grafiği: ML log
 *  olayıyla AYNI canlı Logs histogramı, aynı uç ve aynı korumalar. Servis
 *  yoksa ya da veri gelmezse çağıranın eski grafiği (fallback). */
export function LegacyLogChart({ service, search, pattern, startedAt, lastSeen, open, fallback }: {
  service: string; search?: string; pattern?: string; startedAt: number; lastSeen: number; open: boolean; fallback: ReactNode;
}) {
  const panel = useMemo<Extract<SourcePanel, { kind: 'logs' }>>(
    () => ({ kind: 'logs', service, search: search ?? '', pattern: pattern || undefined, severity: 0, href: '' }), [service, search, pattern]);
  const [win] = useState(() => panelWindow(startedAt, lastSeen, open, Date.now() * 1e6));
  const lead = useMemo(() => ({ detector: '', signal: 'log', service, startedAt, lastSeen }), [service, startedAt, lastSeen]);
  const lang = useLang();
  const marks = marksText(open, startedAt, lastSeen, lang);
  if (!service) return <>{fallback}</>;
  return <LogsChart panel={panel} win={win} lead={lead} marks={marks} fallback={fallback} />;
}

/** v0.10.2062 — eski servis düzeyi RED olayı (davranış değişimi / takvim günü
 *  düşüşü): servis Overview panelinin serisi, Overview'ın kaynak sırasıyla —
 *  önce metrik (/metric-red, rateWindow 180, Overview'ın varsayılanı), metrik
 *  yoksa giriş span'leri (server + consumer; Overview'ın span kipi). Olayı
 *  çevreleyen pencerede bir kez çekilir (yoklama yok). En çok 2 istek; ikisi
 *  de boşsa çağıranın eski grafiği (fallback), nedeni tek satırda. */
export function ServiceRedChart({ service, agg, label, startedAt, lastSeen, open, fallback, thresholds, note }: {
  service: string; agg: ServiceRedAgg; label: string; startedAt: number; lastSeen: number; open: boolean; fallback: ReactNode;
  /** v0.10.2512 — saklı normal çizgisi (yalnız ms birimli gecikme serisinde). */
  thresholds?: Threshold[];
  note?: string;
}) {
  const [win] = useState(() => panelWindow(startedAt, lastSeen, open, Date.now() * 1e6));
  const [data, setData] = useState<{ series: SpanMetricSeries[]; unit: string; metric: boolean; lost?: boolean } | null | undefined>(undefined);
  const lang = useLang();
  useEffect(() => {
    const ctl = new AbortController();
    const run = async () => {
      const resp = await api.serviceMetricRED(service, win.fromNs, win.toNs, 120, { rateWindow: RATE_WINDOW_FLOOR_S }).catch(() => undefined);
      const ms = resp?.metricExists ? metricRedSeries(resp, agg) : [];
      if (ms.some(s => (s.points ?? []).length)) return { series: ms, unit: metricRedUnit(resp, agg), metric: true };
      const d = await api.spanMetricBatch({
        from: win.fromNs, to: win.toNs, maxDataPoints: 120, rateWindow: RATE_WINDOW_FLOOR_S, dsl: entryLatencyDSL(service),
        aggs: [{ name: 'v', agg, ...(agg === 'p99' || agg === 'p50' ? { field: 'duration_ms' } : {}) }],
      }, ctl.signal);
      return { series: d.series?.v ?? [], unit: metricRedUnit(null, agg), metric: false, lost: resp === undefined };
    };
    run().then(r => { if (!ctl.signal.aborted) setData(r); })
      .catch((e: unknown) => { if (!isCanceled(e)) setData(null); });
    return () => ctl.abort();
  }, [service, agg, win]);
  const regions = useMemo(() => detectedRegion(startedAt, lastSeen, lang),
    [startedAt, lastSeen, lang]);
  if (data === null) return <Gap reason={tl('mlx.reason.failed', lang)}>{fallback}</Gap>;
  if (data && !data.series.some(s => (s.points ?? []).length)) return <Gap reason={tl(data.lost ? 'mlx.reason.failed' : 'mlx.reason.noRed', lang)}>{fallback}</Gap>;
  const marks = marksText(open, startedAt, lastSeen, lang) + (note ? ` · ${note}` : '');
  const range = { preset: 'custom' as const, fromMs: Math.floor(win.fromNs / 1e6), toMs: Math.ceil(win.toNs / 1e6) };
  const source = tl(data?.metric ? 'mlx.src.redMetric' : 'mlx.src.redSpans', lang);
  const unitOf = data?.unit ?? '';
  const named = (data?.series ?? []).map(s => (s.groupKey.some(Boolean) ? s : { ...s, groupKey: [label] }));
  return (
    <Frame source={source} marks={marks} link={{ label: tl('mlx.link.overview', lang), href: serviceHref(service, { range }) }}>
      <HttpChartPanel title={`${service} · ${label}`} series={named} unit={data?.unit ?? ''} stepSec={60} loading={data === undefined}
        syncKey="ml-source" legendKey={`ml-source:svc-red:${agg}`} legendOpen={false} regions={regions}
        thresholds={unitOf === 'ms' ? thresholds : undefined} />
    </Frame>
  );
}
