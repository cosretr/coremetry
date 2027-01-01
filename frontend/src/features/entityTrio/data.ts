// entityTrio/data — prototipin veri kancaları. KURAL (brief "DATA — the honest
// part"): yalnız bugünkü Service / EndpointDetail / Pod sayfalarının çağırdığı
// uçlar + tek yeni salt-okunur uç (/api/entity-trio/pod, entity_seen_5m).
// Kaynağı olmayan öğe uydurulmaz; boş durum + ⓘ panelinde ilan.
import { useMemo } from 'react';
import { useQueries, useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { timeRangeToNs } from '@/lib/utils';
import { endpointScope, httpQueries, windowQueries, scalarOf, seriesLabels, famOf, promStr, type HttpScope } from '@/lib/httpMetrics';
import { useHttpPromql, useRedFamily, sectionEnvScope, useRouteExclusions } from '@/lib/queries/httpMetrics';
import { httpEnvScopeReady } from '@/lib/httpEnvScopeNote';
import { pickFamilySection, metricRedFamilyParam, type RedFamilyView } from '@/lib/redFamily';
import { redHasServiceSeries } from '@/lib/metricRedSeries';
import { dslQuote, entryLatencyDSL, envDSL } from '@/lib/entrySpans';
import { settledSlots } from '@/lib/sparkline';
import { bucketsToSeries } from '@/pages/endpoints/series';
import { dbTrendBridgeBuckets } from '@/pages/databases/trendGrid';
import type { EndpointRef } from '@/pages/endpoints/endpointParam';
import { spanRowOf, spanRowParams } from '@/pages/endpoints/spanRow';
import type { EndpointRow, EntityClusterInfo, EntityTrioPodResponse, Problem, ServicePodRow, SpanMetricSeries, TimeRange, SecondTrend } from '@/lib/types';
import { secondSeries, useSecondTrend } from '@/lib/secondTrend';
import { useEntityEnabled } from '@/lib/queries';
import { POD_METRIC_LABELS } from '@/lib/podIdentity';
import { epId, podId, type EndpointKey, type PodKey } from './model';
import type { TrioKey } from './i18n';

// ── pencere ──
export function useTrioWindow() {
  const z = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(z.range), [z.range]);
  const [env] = useUrlEnv();
  const xRange = useMemo(() => ({ from: from / 1e9, to: to / 1e9 }), [from, to]);
  return { ...z, from, to, env, xRange, windowSec: Math.max(60, (to - from) / 1e9) };
}

/** Sabitlenen an çevresi (±5 dk) ya da sayfa penceresi. */
export function momentWindow(t: number | null, from: number, to: number): { from: number; to: number } {
  if (t == null) return { from, to };
  const c = t * 1e9;
  return { from: c - 300e9, to: c + 300e9 };
}

// ── cluster başvurusu (varlık modeli) ──
export interface ClusterRef { id: string; name: string; span: string }
const spanValues = (c: EntityClusterInfo) => (c.spanClusterValues?.length ? c.spanClusterValues : [c.spanClusterValue]).filter(Boolean);
/**
 * SAF — adresteki cluster başvurusu (klasik /pod?cluster=: varlık cluster kimliği ya da adı;
 * span cluster değeri de olabilir) → varlık cluster kaydı. Eşleme Remote Cluster kaydının
 * kendi alanlarıyla (id / name / spanClusterValues); pod ya da servis ADI eşleştirilmez.
 * Kayıt yoksa başvuru span değeri sayılır (id boş).
 */
export function resolveClusterRef(clusters: readonly EntityClusterInfo[], ref: string): ClusterRef {
  const c = clusters.find(x => x.id === ref || x.name === ref) ?? clusters.find(x => spanValues(x).includes(ref));
  if (!c) return { id: '', name: ref, span: ref };
  const vals = spanValues(c);
  return { id: c.id, name: c.name, span: vals.includes(ref) ? ref : (vals[0] ?? ref) };
}
export function useClusterRef(ref: string): ClusterRef & { loading: boolean } {
  const { clusters, loading } = useEntityEnabled(!!ref);
  return useMemo(() => ({ ...resolveClusterRef(clusters, ref), loading }), [clusters, ref, loading]);
}

// ── açık Problem'ler (sağlık noktası + şerit) ──
/** SAF: durum başına okunan listeler tek listede; iki okuma arasında üstlenilen satır bir kez (üstlenilmiş hâli), en yeni önce. */
export function mergeOpen(lists: (Problem[] | null | undefined)[]): Problem[] {
  const byId = new Map<string, Problem>();
  for (const p of lists.flatMap(l => l ?? [])) byId.set(p.id, p);
  return [...byId.values()].sort((a, b) => b.startedAt - a.startedAt);
}
export function useOpenProblems(services: string[]) {
  const qs = useQueries({
    queries: services.map(s => ({
      queryKey: ['trio-problems', s],
      // Birinin üstlendiği Problem de açıktır; sunucu tek durum süzer → iki okuma.
      queryFn: () => Promise.all((['open', 'acknowledged'] as const).map(status => api.problems({ status, service: s, limit: 50 })))
        .then(rs => mergeOpen(rs.map(r => r?.items))),
      staleTime: 30_000, retry: 1, enabled: !!s,
    })),
  });
  const items: Problem[] = qs.flatMap(q => q.data ?? []);
  return { items, pending: qs.some(q => q.isPending), error: qs.some(q => q.isError), refetch: () => qs.forEach(q => { void q.refetch(); }) };
}

export function useServiceMeta(service: string) {
  return useQuery({ queryKey: ['trio-svc-meta', service], queryFn: () => api.serviceMetadata(service), staleTime: 300_000, enabled: !!service, retry: 1 });
}

/** v0.10.2721 — başlıktaki "Kronik hata" için oran: Services listesiyle aynı kaynak ve öncelik
 *  (örneklenmemiş metrik, yoksa span). Metrik OKUNAMADIYSA span'e düşülmez: örneklenmiş
 *  span oranı hatayı yüksek gösterir, sağlıklı servis "kronik" okunurdu. Yalnız açık Problem yokken okunur. */
export function useServiceErrorRate(service: string, w: { from: number; to: number; env: string; cluster: string }, enabled: boolean, spanPct: number | undefined): { pct: number | null; fromSpans: boolean } {
  const q = useQuery({
    queryKey: ['trio-svc-err-rate', service, w.env, w.cluster, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: () => api.servicesRedMetric({ from: Math.round(w.from), to: Math.round(w.to) }, [service], { env: w.env, cluster: w.cluster }),
    enabled: enabled && !!service, staleTime: 30_000, retry: 1,
  });
  const none = { pct: null, fromSpans: false };
  if (!enabled || q.isPending || q.isError) return none;
  const row = q.data?.services?.[service];
  if (row?.errorRate != null) return { pct: row.errorRate, fromSpans: false };
  // Satır yok + VM notu = bir aile okunamadı; "metrik yok" değil. Servis özeti cluster'ı bilmez.
  if ((!row && q.data?.source && q.data.notes?.length) || w.cluster) return none;
  return { pct: spanPct ?? null, fromSpans: true };
}

// ── VM RED (servis / endpoint) ──
export interface RedWindow { rps: number | null; errPct: number | null; p95Ms: number | null; avgMs: number | null }
export interface RedSeries {
  state: 'pending' | 'ok' | 'nometric' | 'error';
  rps: SpanMetricSeries[]; errPct: SpanMetricSeries[]; p95: SpanMetricSeries[]; p50: SpanMetricSeries[];
  win: RedWindow;
  /** Süre çizgisinde köprülenen en çok çağrısız dilim (span kaynağı). */
  bridge?: number;
  /** Dilim genişliği, sn (span kaynağı) — panel başlığında "· 10 sn". */
  bucketSec?: number;
  /** ≤ 10 dk pencerede 1 saniyelik çizilen paneller (lib/secondTrend.ts). */
  fine?: { req?: boolean; err?: boolean };
  source: 'vm' | 'pod-seen' | 'span';
  /** Klasik kaynak seçiminin sonucu ve nedeni (ⓘ / kaynak seçici). */
  src?: { value: RedSrc; why: RedSrcWhy; forced: boolean; podSel?: string };
  /** Şeridin uygulayamadığı kapsam (ör. pod sayfasında endpoint çipi). */
  unapplied?: string[];
}
/** SAF — boş grafiğin cümlesi OKUNAN kaynağı söyler; okuma hatası "istek yok" değildir. */
export function redEmptyText(red: Pick<RedSeries, 'state' | 'source'>, metricText: string, s: (k: TrioKey) => string): string | undefined {
  if (red.state === 'error') return s('e.error');
  return red.state === 'nometric' ? (red.source === 'span' ? s('e.noReqSpan') : metricText) : undefined;
}
const scale = (ss: SpanMetricSeries[] | null | undefined, k: number): SpanMetricSeries[] =>
  (ss ?? []).map(s => ({ ...s, points: s.points.map(p => ({ time: p.time, value: p.value * k })) }));

/** Pod kimlik adayı: metrik etiketi + eşleyici (lib/podIdentity sırası). */
export interface PodSelCandidate { label: string; sel: string }
const NO_CANDS: readonly PodSelCandidate[] = [];

export function useVmRed(p: { service: string; route?: string; method?: string; family?: 'grpc'; extraSel?: string; podCandidates?: readonly PodSelCandidate[]; enabled: boolean }, w: { from: number; to: number; env: string; windowSec: number }): RedSeries & { podLabel?: { label: string | null; pending: boolean } } {
  const fam = useRedFamily(p.service, w.env, '', w.to, p.enabled && !!p.service);
  const routeExclude = useRouteExclusions();
  // Klasik EndpointDetail: ?family=grpc → gRPC ailesi; yoksa servisin birincil ailesi.
  const sec = pickFamilySection(fam, p.family);
  const envScope = sectionEnvScope(sec, fam, w.env, '');
  // Ek eşleyici (pod kimliği) ortam eşleyicisinin yanına girer: lib/httpMetrics'e (giriş
  // paketinin önyükleme haritası) dokunmadan aynı üreticiler; yoksa sorgu bayt bayt eski.
  const scOf = useMemo(() => (extra?: string): HttpScope => {
    const envSel = [envScope.envSel, extra].filter(Boolean).join(', ') || undefined;
    return p.route !== undefined
      ? endpointScope({ service: p.service, route: p.route, method: p.method, envSel, family: sec.family })
      : { app: p.service, envSel, family: sec.family, routeExclude };
  }, [p.service, p.route, p.method, envScope.envSel, sec.family, routeExclude]);
  const on = p.enabled && fam.ready && httpEnvScopeReady(envScope);
  // v0.10.2529 — pod kimlik etiketi YOKLAMASI: adaylar (host_name → k8s_pod_name →
  // service_instance_id) pencere toplamıyla paralel sorulur; seri döndüren İLK aday seçilir.
  const cands = p.podCandidates ?? NO_CANDS;
  const probeItems = useMemo(() => cands.map((c, i) => ({ id: `probe${i}`, expr: windowQueries(scOf(c.sel), w.windowSec).total, instant: true })), [cands, scOf, w.windowSec]);
  const probe = useHttpPromql(probeItems, { from: w.from, to: w.to }, on && cands.length > 0);
  const probePending = cands.length > 0 && (!on || cands.some((_, i) => probe.pending(`probe${i}`)));
  const chosen = cands.length === 0 ? -1 : probePending ? -1 : cands.findIndex((_, i) => (scalarOf(probe.data[`probe${i}`]) ?? 0) > 0);
  const extra = cands.length ? (chosen >= 0 ? cands[chosen].sel : undefined) : p.extraSel;
  const noPodSeries = cands.length > 0 && !probePending && chosen < 0;
  const items = useMemo(() => {
    if (!p.service) return [];
    const sc = scOf(extra);
    const tab = httpQueries(sc, w.windowSec);
    const wq = windowQueries(sc, w.windowSec);
    return [
      { id: 'rps', expr: tab.rps, instant: false },
      { id: 'err5', expr: tab.err5, instant: false },
      { id: 'p95', expr: tab.p95, instant: false },
      { id: 'p50', expr: tab.p50, instant: false },
      { id: 'wTotal', expr: wq.total, instant: true },
      { id: 'wErr5', expr: wq.err5Count, instant: true },
      { id: 'wP95', expr: wq.p95, instant: true },
      { id: 'wAvg', expr: wq.avg, instant: true },
    ];
  }, [p.service, scOf, extra, w.windowSec]);
  const res = useHttpPromql(items, { from: w.from, to: w.to }, on && !probePending && !noPodSeries);
  const total = scalarOf(res.data.wTotal);
  const errs = scalarOf(res.data.wErr5);
  const p95 = scalarOf(res.data.wP95);
  const avg = scalarOf(res.data.wAvg);
  const fin = (v: number | null) => (v != null && Number.isFinite(v) ? v : null);
  const pending = !p.enabled ? false : (!fam.ready || probePending || (!noPodSeries && ['rps', 'wTotal'].some(id => res.pending(id))));
  const error = !!res.error('rps');
  const rps = res.data.rps ?? [];
  const state: RedSeries['state'] = pending ? 'pending' : noPodSeries ? 'nometric' : error ? 'error'
    : (fam.state === 'unknown' || (rps.length === 0 && (total == null || total === 0))) ? 'nometric' : 'ok';
  return {
    state, source: 'vm',
    ...(cands.length ? { podLabel: { label: chosen >= 0 ? cands[chosen].label : null, pending: probePending } } : {}),
    rps, errPct: scale(res.data.err5, 100), p95: scale(res.data.p95, 1000), p50: scale(res.data.p50, 1000),
    win: {
      rps: total != null ? total / w.windowSec : null,
      errPct: total != null && total > 0 && errs != null ? (errs / total) * 100 : null,
      p95Ms: fin(p95 != null ? p95 * 1000 : null),
      avgMs: fin(avg != null ? avg * 1000 : null),
    },
  };
}


// ── klasik kaynak seçimi (servis Overview / Endpoints listesi / EndpointDetail) ──
export type RedSrc = 'metric' | 'span' | 'pending';
export type RedSrcWhy = 'forced' | 'rpc' | 'no-pod-label' | 'pod-svc' | 'family-pending' | 'family-spans' | 'metric-empty' | 'metric';
/**
 * SAF — klasik kuralların birleşimi:
 *  - RPC & Messaging girişi (entry=rpc): metrik yok → span (EndpointDetail);
 *  - ?src= zorlar (EndpointDetail / Overview / Endpoints);
 *  - aile çözülmeden karar yok (Endpoints listesi srcPending);
 *  - aile kaynağı örneklenmiş span ise ('spans') span (Endpoints autoMetric);
 *  - metrik sorgusu bu kapsam için seri döndürmediyse span (Overview v0.10.2419);
 *  - pod sayfası: kapsam metrikte kurulamıyorsa (ailede pod etiketi yok / pod'un tek
 *    servisi yok) ?src=metric bile span — süzgeçsiz sorgu servis geneli olurdu.
 */
export function pickRedSrc(o: { entry?: 'rpc'; forced: '' | 'span' | 'metric'; fam: Pick<RedFamilyView, 'state' | 'source'>; metricEmpty: boolean | null; noScope?: 'no-pod-label' | 'pod-svc' }): { value: RedSrc; why: RedSrcWhy } {
  if (o.entry === 'rpc') return { value: 'span', why: 'rpc' };
  if (o.noScope) return { value: 'span', why: o.noScope };
  if (o.forced) return { value: o.forced, why: 'forced' };
  if (o.fam.state === 'pending') return { value: 'pending', why: 'family-pending' };
  if (o.fam.state !== 'known' || !o.fam.source || o.fam.source === 'spans') return { value: 'span', why: 'family-spans' };
  if (o.metricEmpty === true) return { value: 'span', why: 'metric-empty' };
  return { value: 'metric', why: 'metric' };
}

const ptsOf = (ss: SpanMetricSeries[] | null | undefined) => (ss ?? []).flatMap(x => x.points).filter(p => Number.isFinite(p.value));
const meanOf = (ss: SpanMetricSeries[] | null | undefined) => { const v = ptsOf(ss); return v.length ? v.reduce((a, p) => a + p.value, 0) / v.length : null; };

/** Endpoint span RED'i — klasik EndpointDetail span kipi: /api/endpoints satırı + bucketsToSeries. */
function spanEndpointRed(row: EndpointRow | undefined, range: TimeRange, windowSec: number, pending: boolean, error: boolean): RedSeries {
  const ser = row ? bucketsToSeries(row, range) : { calls: [], errors: [], p99: [], avg: [], p50: [], p95: [] };
  return {
    state: pending ? 'pending' : error ? 'error' : row ? 'ok' : 'nometric', source: 'span', bridge: dbTrendBridgeBuckets(row?.sparkStepSec), bucketSec: row?.sparkStepSec,
    rps: ser.calls, errPct: ser.errors, p95: ser.p95.length ? ser.p95 : ser.p99, p50: ser.p50,
    win: { rps: row ? row.calls / windowSec : null, errPct: row ? row.errorRate : null, p95Ms: row?.p95Ms ?? null, avgMs: row?.avgMs ?? null },
  };
}

/** SAF — span kaynaklı RED'in istek / hata çizgisi yerine 1 saniyelik seri (yoksa aynen). */
export function withSeconds(red: RedSeries, trend: SecondTrend | null): RedSeries {
  const sec = red.source === 'span' && red.state === 'ok' ? secondSeries(trend) : null;
  if (!sec) return red;
  return { ...red, rps: [{ groupKey: ['calls'], points: sec.calls }], errPct: sec.errorPct ? [{ groupKey: ['errors'], points: sec.errorPct }] : red.errPct,
    fine: { req: true, err: !!sec.errorPct } };
}

/** SAF — EndpointKey → klasik bölümlerin kimliği (şekil kipi yeni görünümde yok). */
export const endpointRefOf = (k: EndpointKey): EndpointRef => ({
  service: k.service, path: k.path, sig: false, ...(k.method ? { method: k.method } : {}), ...(k.family ? { family: k.family } : {}),
});

/** Endpoint RED — kaynak klasik EndpointDetail + Endpoints listesi kuralıyla (pickRedSrc). */
export function useEndpointRed(key: EndpointKey | null, forced: '' | 'span' | 'metric', w: { from: number; to: number; env: string; windowSec: number; range: TimeRange }): RedSeries {
  const on = !!key;
  const k: EndpointKey = key ?? { service: '', method: '', path: '' };
  const famWanted = on && !k.entry && forced !== 'span';
  const fam = useRedFamily(k.service, w.env, '', w.to, famWanted);
  const metricWanted = famWanted && fam.ready && fam.state === 'known' && (forced === 'metric' || (!!fam.source && fam.source !== 'spans'));
  const vm = useVmRed({ service: k.service, route: k.path, method: k.method || undefined, family: k.family, enabled: metricWanted }, w);
  const metricEmpty = !metricWanted ? null : vm.state === 'pending' ? null : vm.state !== 'ok';
  const pick = pickRedSrc({ entry: k.entry, forced, fam, metricEmpty: forced ? false : metricEmpty });
  // v0.10.2695 — klasik sayfanın satır okuması (tam yol + method kapsamı): alt dize araması + ilk 200
  // satır "/" gibi kısa rotayı, en yoğun method eşlemesi de rotanın az çağrılan method'unu kaçırıyordu.
  const spanQ = useQuery({
    queryKey: ['trio-ep-span-row', k.service, k.path, k.method, k.family ?? '', k.entry ?? '', w.env, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: ({ signal }) => api.endpoints(spanRowParams({ refObj: endpointRefOf(k), entry: k.entry, from: w.from, to: w.to, env: w.env }), signal),
    enabled: on && pick.value === 'span', staleTime: 30_000, retry: 1,
  });
  const row = spanRowOf(spanQ.data?.rows, k);
  const seconds = useSecondTrend(pick.value === 'span' && row
    ? { kind: 'endpoint', service: k.service, path: k.path, method: k.method || undefined, env: w.env, rpc: k.entry === 'rpc' } : null, w.from, w.to);
  const src = { value: pick.value, why: pick.why, forced: !!forced };
  if (pick.value === 'pending') return { ...vm, state: 'pending', src };
  if (pick.value === 'metric') return { ...vm, src };
  return { ...withSeconds(spanEndpointRed(row, w.range, w.windowSec, spanQ.isPending, spanQ.isError), seconds), src };
}

/** Servis RED — klasik Overview: /metric-red (aile parametreli) seri yoksa giriş span'leri (spanMetricBatch). */
export function useServiceRed(service: string, forced: '' | 'span' | 'metric', w: { from: number; to: number; env: string; windowSec: number }, enabled = true): RedSeries {
  const famWanted = enabled && forced !== 'span';
  const fam = useRedFamily(service, w.env, '', w.to, famWanted);
  const family = pickFamilySection(fam).family;
  const redFam = metricRedFamilyParam(family);
  const metricQ = useQuery({
    queryKey: ['trio-svc-metric-red', service, w.from, w.to, w.env, family.id],
    queryFn: () => api.serviceMetricRED(service, w.from, w.to, 300, { rateWindow: 180, env: w.env || undefined, ...(redFam ? { family: redFam } : {}) }),
    enabled: famWanted && fam.ready, staleTime: 30_000,
  });
  const metricEmpty = !famWanted || !fam.ready ? null : metricQ.data ? !(metricQ.data.metricExists && redHasServiceSeries(metricQ.data)) : metricQ.isError ? true : null;
  // Klasik Overview kipi: aile 'spans' olsa da önce /metric-red'e bakar; seri yoksa span.
  const pick = pickRedSrc({ forced, fam: fam.state === 'known' ? { state: 'known', source: 'http' as const } : fam, metricEmpty: forced ? false : metricEmpty });
  const vmWin = useVmRed({ service, enabled: enabled && pick.value === 'metric' }, w);
  const spanRed = useEntrySpanRed(entryLatencyDSL(service) + envDSL(w.env), enabled && pick.value === 'span', w);
  const seconds = useSecondTrend(enabled && pick.value === 'span' ? { kind: 'service', service, env: w.env, entry: true } : null, w.from, w.to);
  const src = { value: pick.value, why: pick.why, forced: !!forced };
  const empty: RedSeries = { state: 'pending', source: 'vm', rps: [], errPct: [], p95: [], p50: [], win: { rps: null, errPct: null, p95Ms: null, avgMs: null }, src };
  if (pick.value === 'pending') return empty;
  if (pick.value === 'metric') {
    const ser = metricQ.data?.series ?? {};
    return { ...vmWin, src, state: metricQ.isPending ? 'pending' : vmWin.state === 'pending' ? 'ok' : vmWin.state,
      rps: ser.rate ?? [], errPct: ser.error_rate ?? [], p95: ser.p95 ?? [], p50: ser.p50 ?? [] };
  }
  return { ...withSeconds(spanRed, seconds), src };
}

/** SAF — giriş span RED isteği: servis Overview'un span kaynaklı grafikleriyle AYNI bütçe
 *  (300 nokta, 180 sn kayan hız penceresi; adım sunucuda pencereden). v0.10.2529: pod yedeği de bunu kullanır. */
export function entrySpanBatchParams(dsl: string, w: { from: number; to: number }) {
  return {
    from: w.from, to: w.to, maxDataPoints: 300, rateWindow: 180, dsl,
    aggs: [{ name: 'rate', agg: 'rate' as const }, { name: 'error_rate', agg: 'error_rate' as const }, { name: 'p95', agg: 'p95' as const, field: 'duration_ms' }, { name: 'p50', agg: 'p50' as const, field: 'duration_ms' }, { name: 'avg', agg: 'avg' as const, field: 'duration_ms' }],
  };
}

/** Giriş span RED'i (servis Overview span kipi; v0.10.2529'dan beri pod yedeği de). Hızlar örneklenmiş
 *  span'lerden, düzeltmesiz. */
export function useEntrySpanRed(dsl: string, enabled: boolean, w: { from: number; to: number }): RedSeries {
  const spanQ = useQuery({
    queryKey: ['trio-entry-red', dsl, w.from, w.to],
    queryFn: () => api.spanMetricBatch(entrySpanBatchParams(dsl, w)),
    select: (d: { series: Record<string, SpanMetricSeries[] | null> }) => d.series,
    enabled, staleTime: 30_000,
  });
  const ser = spanQ.data ?? {};
  const rate = ser.rate ?? [], er = ser.error_rate ?? [], avg = ser.avg ?? [];
  // Pencere değerleri serilerden: istek = ortalama hız; hata = hız ağırlıklı; süre = hız ağırlıklı ORTALAMA (yüzdelik değil).
  const rp = ptsOf(rate), ep = ptsOf(er), ap = ptsOf(avg);
  const wsum = rp.reduce((a, p) => a + p.value, 0);
  const at = (arr: { time: number; value: number }[], t: number) => arr.find(p => p.time === t)?.value;
  const errW = wsum ? rp.reduce((a, p) => a + p.value * (at(ep, p.time) ?? 0), 0) / wsum : null;
  const avgW = wsum ? rp.reduce((a, p) => a + p.value * (at(ap, p.time) ?? 0), 0) / wsum : meanOf(avg);
  return {
    state: spanQ.isPending ? 'pending' : spanQ.isError ? 'error' : rp.length ? 'ok' : 'nometric', source: 'span',
    rps: rate, errPct: er, p95: ser.p95 ?? [], p50: ser.p50 ?? [],
    win: { rps: meanOf(rate), errPct: errW, p95Ms: null, avgMs: avgW },
  };
}

// ── pod serisi (yeni uç, entity_seen_5m) ──
export type PodSeenResp = EntityTrioPodResponse;

export function usePodSeen(k: PodKey | null, service: string, w: { from: number; to: number }, enabled = true) {
  return useQuery({
    queryKey: ['trio-pod-seen', k?.cluster, k?.namespace, k?.pod, service, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: ({ signal }) => api.entityTrioPod({ cluster: k!.cluster, namespace: k!.namespace, pod: k!.pod, service: service || undefined, from: w.from, to: w.to }, signal),
    enabled: enabled && !!k, staleTime: 30_000, retry: 1,
  });
}

/** Pod serisi → şerit (istek/sn, hata %, ortalama ms). Süre YÜZDELİK DEĞİL: MV ortalama taşır. */
export function podSeenRed(d: PodSeenResp | undefined, pending: boolean, error: boolean, unapplied?: string[], toNs?: number): RedSeries {
  const step = d?.stepSec || 300;
  // v0.10.2529 — dolmamış son kova (başı + adım > pencere sonu) çizilmez: 5 dk'lık kovanın
  // 1 dk'sı geçmişken span/sn 5'e bölünür ve çizgi sıfıra çakılmış gibi görünürdü.
  const b = (d?.buckets ?? []).filter(x => toNs == null || Date.parse(x.t) * 1e6 + step * 1e9 <= toNs);
  const pts = (f: (x: PodSeenResp['buckets'][number]) => number | null) =>
    [{ groupKey: [''], points: b.flatMap(x => { const v = f(x); return v == null ? [] : [{ time: Date.parse(x.t) * 1e6, value: v }]; }) }];
  const spans = b.reduce((a, x) => a + x.spans, 0);
  const errs = b.reduce((a, x) => a + x.errors, 0);
  const dur = b.reduce((a, x) => a + x.avgMs * x.spans, 0);
  const winSec = b.length * step;
  return {
    state: pending ? 'pending' : error ? 'error' : spans === 0 ? 'nometric' : 'ok',
    source: 'pod-seen', unapplied,
    rps: pts(x => x.spans / step), errPct: pts(x => (x.spans ? (100 * x.errors) / x.spans : null)),
    p95: [], p50: pts(x => (x.spans ? x.avgMs : null)),
    win: { rps: winSec ? spans / winSec : null, errPct: spans ? (100 * errs) / spans : null, p95Ms: null, avgMs: spans ? dur / spans : null },
  };
}

// ── pod RED: VM (pod etiketli HTTP serisi) → yedek span özeti ──
/**
 * v0.10.2529 (operatör: "Grafikler kötü çıkıyor; sanırım span, VictoriaMetrics değil") —
 * pod kimlik adayları ORTAK tanımdan (lib/podIdentity = Go runtimesig PodGroupBy sırası:
 * host_name → k8s_pod_name → service_instance_id). Öncesi aile başına sabit
 * k8s_pod_name + k8s_namespace_name + k8s_cluster_name idi: prod serileri pod adını
 * host_name'de taşıyor, namespace / cluster etiketi yok → seri dönmüyor → span yedeği.
 * Namespace / cluster eşleyicisi eklenmez (runtime kartları gibi; ortam kapsamı
 * sectionEnvScope'tan, metriğin kendi etiket değerlerinden).
 */
/** SAF — pod span yedeğinin DSL'i: servisin giriş span'leri + pod (Traces sekmesiyle aynı k8s.pod.name) + ortam. */
export function podSpanDSL(service: string, pod: string, env: string): string {
  return `${entryLatencyDSL(service)} AND k8s.pod.name = ${dslQuote(pod)}${envDSL(env)}`;
}

export function podSelCandidates(pod: string): PodSelCandidate[] {
  return pod ? POD_METRIC_LABELS.map(l => ({ label: l, sel: `${l}=${promStr(pod)}` })) : [];
}

/**
 * Pod RED — servis/endpoint ile aynı kaynak kuralı (pickRedSrc). Metrik: pod'un
 * tek servisi (ya da endpoint çipinin servisi) + pod kimliği eşleyicisi, endpoint
 * çipi route süzgeci olur. Seri yoksa / kapsam kurulamazsa span özeti (entity_seen_5m).
 */
export function usePodRed(p: {
  key: PodKey; services: string[]; servicesPending: boolean; ep: EndpointKey | null; forced: '' | 'span' | 'metric';
  seen: { data: PodSeenResp | undefined; isPending: boolean; isError: boolean }; unapplied?: string[];
}, w: { from: number; to: number; env: string; windowSec: number }): RedSeries {
  const service = p.ep?.service ?? (p.services.length === 1 ? p.services[0] : '');
  const famWanted = !!service && p.forced !== 'span' && !p.ep?.entry;
  const fam = useRedFamily(service, w.env, '', w.to, famWanted);
  const cands = useMemo(() => podSelCandidates(p.key.pod), [p.key.pod]);
  const metricWanted = famWanted && fam.ready && fam.state === 'known' && cands.length > 0;
  const vm = useVmRed({ service, ...(p.ep ? { route: p.ep.path, method: p.ep.method || undefined, family: p.ep.family } : {}), podCandidates: cands, enabled: metricWanted }, w);
  // Hiçbir aday seri döndürmediyse bu depoda pod etiketi yok → span yedeği (?src=metric bile).
  const noLabel = metricWanted && vm.podLabel != null && !vm.podLabel.pending && vm.podLabel.label == null;
  const noScope = p.forced === 'span' || (p.servicesPending && !p.ep) ? undefined : !service ? 'pod-svc' as const : noLabel ? 'no-pod-label' as const : undefined;
  const metricEmpty = !metricWanted ? null : vm.state === 'pending' ? null : vm.state !== 'ok';
  // Overview kipi: aile bilinince pod süzgeçli seriyi yokla; boşsa span.
  const pick = p.servicesPending && !p.ep && !p.forced
    ? { value: 'pending' as const, why: 'family-pending' as const }
    : pickRedSrc({ entry: p.ep?.entry, forced: p.forced, noScope, fam: fam.state === 'known' ? { state: 'known', source: 'http' as const } : fam, metricEmpty: p.forced ? false : metricEmpty });
  const spanService = p.ep ? '' : service;
  const spanRed = useEntrySpanRed(spanService ? podSpanDSL(spanService, p.key.pod, w.env) : '', !!spanService && pick.value === 'span', w);
  // Denenen / seçilen pod etiketi kaynak satırının ipucunda (açıklama cümlesi değil).
  const podSel = vm.podLabel?.label ? `${vm.podLabel.label} = ${p.key.pod}` : cands.length ? `${cands.map(c => c.label).join(' | ')} = ${p.key.pod}` : '';
  const src = { value: pick.value, why: pick.why, forced: !!p.forced, ...(podSel ? { podSel } : {}) };
  if (pick.value === 'pending') return { state: 'pending', source: 'vm', rps: [], errPct: [], p95: [], p50: [], win: { rps: null, errPct: null, p95Ms: null, avgMs: null }, src };
  if (pick.value === 'metric') return { ...vm, src };
  // Span yedeği: pod'un tek servisi biliniyorsa servis Overview'un span grafikleriyle AYNI istek
  // (giriş span'leri, 300 nokta, 180 sn hız penceresi) + pod süzgeci; yoksa entity_seen_5m özeti.
  if (spanService) return { ...spanRed, unapplied: p.unapplied, src };
  return { ...podSeenRed(p.seen.data, p.seen.isPending, p.seen.isError, p.unapplied, w.to), src };
}

// ── servis pod'ları (entity_seen_5m + Thanos durum, mevcut uç) ──
export function useServicePods(service: string, w: { from: number; to: number }, enabled = true) {
  return useQuery({
    queryKey: ['trio-svc-pods', service, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: ({ signal }) => api.servicePods(service, '', w.from, w.to, signal),
    enabled: enabled && !!service, staleTime: 30_000, retry: 1,
  });
}

/** Pod satırı → kimlik. Adrese yazılan cluster klasik /pod bağlantılarıyla aynı: varlık cluster
 *  kimliği (varsa), yoksa span cluster değeri — klasik sayfa da aynı bağlantıyı çözer. */
export function servicePodId(r: Pick<ServicePodRow, 'cluster' | 'clusterId' | 'namespace' | 'pod'>): string {
  return podId({ cluster: r.clusterId || r.cluster, namespace: r.namespace, pod: r.pod });
}

// ── endpoint × pod (mevcut uç: /api/endpoints/split by=k8s.pod.name, ham spans sınırlı) ──
export function useEndpointSplit(p: { service: string; path: string; method?: string } | null, w: { from: number; to: number; env: string }) {
  return useQuery({
    queryKey: ['trio-ep-split', p?.service, p?.path, p?.method ?? '', w.env, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: () => api.endpointSplit({ service: p!.service, path: p!.path, by: 'k8s.pod.name', from: w.from, to: w.to, ...(w.env ? { env: w.env } : {}), ...(p!.method ? { method: p!.method } : {}) }),
    enabled: !!p, staleTime: 30_000, retry: 1,
  });
}

// ── endpoint listesi: VM (birincil) / span (yedek) ──
export interface EndpointRowT {
  id: string; service: string; method: string; path: string;
  rps: number | null; errPct: number | null; avgMs: number | null; p95Ms: number | null;
  trend: (number | null)[] | null;
  ratio?: number | null;
  source: 'vm' | 'span';
}

/** SAF — span satırı BÜTÜN method'ları sayar; `method` yalnız en sık olanıdır, kapsam değil. Kimliğe
 *  yazılırsa açılan sayfa o method'a daralır ve satırdaki sayıyı tutmaz (GET 900 + POST 300 = 1200). */
export function endpointRowFromSpan(service: string, r: EndpointRow, windowSec: number): EndpointRowT {
  return {
    id: epId({ service, method: '', path: r.path }), service, path: r.path,
    method: (r.methods?.length ?? 0) > 1 ? '' : (r.method ?? '').toUpperCase(),
    rps: r.reqPerMin != null ? r.reqPerMin / 60 : r.calls / windowSec,
    errPct: r.errorRate, avgMs: r.avgMs, p95Ms: r.p95Ms ?? null,
    trend: r.p99Sparkline ? settledSlots(r, r.p99Sparkline) : null, source: 'span',
  };
}

export function useEndpointRows(service: string, w: { from: number; to: number; env: string; windowSec: number }, enabled = true) {
  const fam = useRedFamily(service, w.env, '', w.to, enabled && !!service);
  const routeExclude = useRouteExclusions();
  const sec = pickFamilySection(fam);
  const envScope = sectionEnvScope(sec, fam, w.env, '');
  // Klasik Endpoints listesi autoMetric: aile kaynağı örneklenmiş span değilse metrik.
  const vmOn = enabled && fam.ready && fam.state === 'known' && !!fam.source && fam.source !== 'spans' && httpEnvScopeReady(envScope);
  const FL = famOf({ family: sec.family }).labels;
  const items = useMemo(() => {
    if (!service) return [];
    const tab = httpQueries({ app: service, envSel: envScope.envSel, family: sec.family, routeExclude }, w.windowSec);
    return [
      { id: 'tTotal', expr: tab.tTotal, instant: true },
      { id: 'tErr5', expr: tab.tErr5, instant: true },
      { id: 'tAvg', expr: tab.tAvg, instant: true },
      { id: 'tP95', expr: tab.tP95, instant: true },
      { id: 'p95ByRoute', expr: tab.p95ByRoute, instant: false },
    ];
  }, [service, envScope.envSel, sec.family, routeExclude, w.windowSec]);
  const vm = useHttpPromql(items, { from: w.from, to: w.to }, vmOn);
  const spanOn = enabled && !!service && fam.ready && !vmOn;
  const spanQ = useQuery({
    queryKey: ['trio-ep-span', service, w.env, Math.floor(w.from / 30e9), Math.floor(w.to / 30e9)],
    queryFn: ({ signal }) => api.endpoints({ from: w.from, to: w.to, service, limit: 200, sort: 'calls', dir: 'desc', ...(w.env ? { env: w.env } : {}) }, signal),
    enabled: spanOn, staleTime: 30_000, retry: 1,
  });
  return useMemo(() => {
    if (vmOn) {
      const by = new Map<string, EndpointRowT>();
      const key = (s: SpanMetricSeries) => { const l = seriesLabels(s); return { method: l[FL.method] ?? '', path: l[FL.route] ?? '' }; };
      const row = (s: SpanMetricSeries) => {
        const k = key(s);
        const id = epId({ service, method: k.method, path: k.path, ...(sec.family.kind === 'grpc' ? { family: 'grpc' as const } : {}) });
        let r = by.get(id);
        if (!r) { r = { id, service, method: k.method.toUpperCase(), path: k.path, rps: null, errPct: null, avgMs: null, p95Ms: null, trend: null, source: 'vm' }; by.set(id, r); }
        return r;
      };
      const last = (s: SpanMetricSeries) => { const p = s.points[s.points.length - 1]; return p && Number.isFinite(p.value) ? p.value : null; };
      for (const s of vm.data.tTotal ?? []) { const v = last(s); row(s).rps = v != null ? v / w.windowSec : null; }
      for (const s of vm.data.tErr5 ?? []) { const v = last(s); row(s).errPct = v != null ? v * 100 : null; }
      for (const s of vm.data.tAvg ?? []) { const v = last(s); row(s).avgMs = v != null ? v * 1000 : null; }
      for (const s of vm.data.tP95 ?? []) { const v = last(s); row(s).p95Ms = v != null ? v * 1000 : null; }
      for (const s of vm.data.p95ByRoute ?? []) row(s).trend = s.points.map(p => (Number.isFinite(p.value) ? p.value * 1000 : null));
      const rows = [...by.values()].filter(r => r.path !== '' || (r.rps ?? 0) > 0);
      return { rows, pending: vm.pending('tTotal'), error: vm.error('tTotal'), source: 'vm' as const, famPending: !fam.ready };
    }
    const rows = (spanQ.data?.rows ?? []).map(r => endpointRowFromSpan(service, r, w.windowSec));
    return { rows, pending: !fam.ready || spanQ.isPending, error: spanQ.error as Error | null, source: 'span' as const, famPending: !fam.ready };
  }, [vmOn, vm, spanQ.data, spanQ.isPending, spanQ.error, fam.ready, service, w.windowSec, FL.method, FL.route]);
}
