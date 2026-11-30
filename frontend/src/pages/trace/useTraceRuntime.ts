// useTraceRuntime — v0.10.2516 — Trace › Metrics "Runtime" görünümünün verisi.
//
// Kural ve aile seçimi traceRuntime.ts başlığında. İstek bütçesi:
//   • runtime profili: trace'in her ayrı servisi için BİR okuma (anahtar ve
//     çekici useRuntimeProfile ile aynı → önbellek ortak; sunucu 60 s);
//   • VM serileri: profilde çözülen sinyal başına servis başına TEK sorgu,
//     yalnız bu trace'in o servisteki pod'ları (host.name IN …, pod başına
//     seri), sekmenin nokta bütçesiyle (TRACE_METRICS_MDP) ve penceresiyle;
//   • JMX keşfi: profil DB havuzu çözmeyen servislerde, trace'in her ayrı
//     iş yükü (cluster, ns, deployment) için BİR okuma — pod sayfası ve
//     Service › Infrastructure ile aynı anahtar (['jmx-metrics', …]);
//   • JMX trendi: yalnız bu trace'in pod'ları, pod başına rol başına bir;
//   • seriler yalnız Runtime görünümünde ya da seçili pod'un servisi /
//     pod'u için (panel); keşif ve profil görünüm kararı için her zaman.
// Hepsi sekmenin uçuş sınırında (TRACE_POD_MAX_INFLIGHT, boundedEnable);
// yoklama yok (sekmenin kuralı: odakta yeniden çekme yok, staleTime açık
// pencerede 60 sn, kapalıda 10 dk); belge gizliyken yeni istek açılmaz;
// sekme kapalıyken bileşen bağlı değil.
import { useMemo, useSyncExternalStore } from 'react';
import { useQueries, useQueryClient, type QueryKey } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type {
  ClusterJMXMetricsResponse, ClusterJMXTrendResponse, EntityPathHint, EntityPathsResponse, RuntimeResolvedSignal, RuntimeSignalReport, SpanMetricSeries,
} from '@/lib/types';
import { runtimeProfileQuery, useRuntimeScope } from '@/pages/service/runtimeFamily';
import { podRuntimeQuery } from '@/pages/pod/podRuntimeCards';
import { workloadOf } from '@/pages/service/podsMerge';
import { clusterNameOf } from './tracePodPanelModel';
import { stateCellText } from './traceMetrics';
import {
  boundedEnable, jmxDsPick, markIndex, namedSeries, pickResolved, pickSignals, podSeriesFrom, podWorkload, profilePick, scaleSeries,
  rtLevel, rtMoment, rtSource, JMX_DS_CHART_MAX,
  type ProfilePick, type QueryPhase, type RtCell, type RtCellState, type RtSeries, type TraceMetricsView,
} from './traceRuntime';
import {
  TRACE_METRICS_MDP, TRACE_POD_MAX_INFLIGHT,
  type PodMetricState, type TraceMetricsModel, type TracePodInfo,
} from './traceMetricsModel';

// ── belge görünürlüğü (tek abonelik deseni; RQ'nun kendi odak yöneticisinden bağımsız) ──
function subscribeVis(cb: () => void) {
  document.addEventListener('visibilitychange', cb);
  return () => document.removeEventListener('visibilitychange', cb);
}
const visSnap = () => !document.hidden;
export function useDocumentVisible(): boolean {
  return useSyncExternalStore(subscribeVis, visSnap, () => true);
}

export interface RtChartLine { label: string; series: RtSeries }
export interface RtChart {
  id: RtCell;
  lines: RtChartLine[];
  ref: number | null;
  cell: RtCellState;
  metrics: string[];
}

export interface TraceRuntime {
  /** En az bir pod'un servisinde / iş yükünde hücre sinyali çözüldü. */
  resolvedAny: boolean;
  /** En az bir pod için DB havuzu sinyali (Hikari ya da JMX datasource) çözüldü. */
  dbAny: boolean;
  cell: (pod: string, which: RtCell) => RtCellState;
  /** Seçili pod paneli: profil durumu + çözülen grafikler (en çok üç: heap, GC, DB). */
  panel: (p: TracePodInfo) => { pending: boolean; heapGcResolved: boolean; charts: RtChart[] };
}

interface Spec { key: QueryKey; fn: () => Promise<unknown>; want: boolean; staleTime: number }

/** POST /api/entity/paths istek başına ipucu tavanı (sunucu entityPathsMax). */
const ENTITY_PATHS_MAX = 200;

export function useTraceRuntime(model: TraceMetricsModel, metrics: (pod: string) => PodMetricState, o: {
  fromNs: number; toNs: number; openWindow: boolean; view: TraceMetricsView; selectedPod: string; active: boolean;
}): TraceRuntime {
  const qc = useQueryClient();
  const scope = useRuntimeScope();
  const visible = useDocumentVisible();
  const on = o.active && visible;
  const seriesStale = o.openWindow ? 60_000 : 10 * 60_000;
  const selected = o.selectedPod ? model.byPod.get(o.selectedPod) : undefined;

  const services = useMemo(() => model.groups.map(g => g.service).filter(Boolean), [model]);
  const podsBySvc = useMemo(() => {
    const m = new Map<string, string[]>();
    for (const g of model.groups) m.set(g.service, g.pods.map(p => p.pod));
    return m;
  }, [model]);

  // 1) profiller — anahtar useRuntimeProfile ile aynı.
  const profSpecs: Spec[] = services.map(svc => {
    const q = runtimeProfileQuery(svc, scope);
    return { key: q.queryKey, fn: q.queryFn, want: on, staleTime: q.staleTime };
  });
  const profData = services.map((_, i) => qc.getQueryData<RuntimeSignalReport>(profSpecs[i].key));
  const picks = new Map<string, ProfilePick>();
  services.forEach((svc, i) => picks.set(svc, profilePick(profData[i]?.profile?.signals)));
  const alertsOf = (svc: string) => profData[services.indexOf(svc)]?.runtimeAlerts;
  const profPending = (svc: string) => {
    const i = services.indexOf(svc);
    const st = i < 0 ? undefined : qc.getQueryState(profSpecs[i].key);
    return !st || (st.status === 'pending');
  };

  // 2) VM serileri — servis × sinyal.
  const seriesSpecs: (Spec & { svc: string; metric: string })[] = [];
  for (const svc of services) {
    const pick = picks.get(svc)!;
    const pods = podsBySvc.get(svc) ?? [];
    const want = on && (o.view === 'runtime' || selected?.service === svc);
    for (const res of pickSignals(pick)) {
      seriesSpecs.push({
        svc, metric: res.signal,
        key: ['trace-rt', svc, res.metric, res.filterKey ?? '', res.filterValue ?? '', pods.join(','), o.fromNs, o.toNs, TRACE_METRICS_MDP],
        fn: () => api.metricQuery(podRuntimeQuery(res, { service: svc, pods, from: o.fromNs, to: o.toNs, maxDataPoints: TRACE_METRICS_MDP, byPod: true }))
          .then(r => r ?? []),
        want, staleTime: seriesStale,
      });
    }
  }

  // 3) JMX adayları — profil üç sinyalden en az birini çözmeyen servislerin
  // pod'ları. İş yükü varlık katmanından (POST /api/entity/paths, workloads=
  // true; TEK istek, ≤ 200 ipucu, anahtar useEntityPaths ile aynı); varlık
  // iş yükü vermezse ReplicaSet adı yedeği (podWorkload).
  const jmxPods = model.pods.filter(p => {
    if (profPending(p.service)) return false;
    const pk = picks.get(p.service)!;
    return !(pk.heap && pk.gc && pk.db);
  }).slice(0, ENTITY_PATHS_MAX);
  const atMs = Math.floor(model.traceStartNs / 1e6);
  const hints: EntityPathHint[] = jmxPods.map(p => ({ cluster: p.clusterValue, namespace: p.namespace, pod: p.pod, service: p.service }));
  const pathsKey: QueryKey = ['entities', 'paths', atMs, true, hints];
  const pathSpecs: Spec[] = hints.length ? [{ key: pathsKey, fn: () => api.entityPaths(hints, atMs, true), want: on, staleTime: 30_000 }] : [];
  const pathsSt = hints.length ? qc.getQueryState(pathsKey) : undefined;
  const pathsPending = hints.length > 0 && (!pathsSt || pathsSt.status === 'pending');
  const paths = qc.getQueryData<EntityPathsResponse>(pathsKey)?.paths ?? [];

  interface Wl { cluster: string; ns: string; deploy: string }
  const podWl = new Map<string, Wl>();
  const wls = new Map<string, Wl>();
  if (!pathsPending) {
    jmxPods.forEach((p, i) => {
      const st = metrics(p.pod);
      const cluster = clusterNameOf(st);
      const ent = workloadOf(paths[i]?.workload);
      const ns = ent?.namespace || (st.kind === 'ok' ? st.data.namespace : '') || p.namespace;
      const deploy = ent?.name || podWorkload(p);
      if (!cluster || !ns || !deploy) return;
      const w = { cluster, ns, deploy };
      podWl.set(p.pod, w);
      wls.set(`${cluster}|${ns}|${deploy}`, w);
    });
  }
  const wlList = [...wls.values()];
  const discSpecs: Spec[] = wlList.map(w => ({
    key: ['jmx-metrics', w.cluster, w.ns, w.deploy],
    fn: () => api.clusterJmxMetrics(w.cluster, w.ns, w.deploy),
    want: on, staleTime: 60_000,
  }));
  /** İş yükünün JMX seçimi: datasource rolleri + sunucunun çözdüğü heap / limit / GC. */
  const jmxOf = (w: Wl | undefined) => {
    if (!w) return null;
    const d = qc.getQueryData<ClusterJMXMetricsResponse>(['jmx-metrics', w.cluster, w.ns, w.deploy]);
    if (!d) return null;
    const by = new Map((d.resolved ?? []).map(r => [r.signal, r]));
    return { ds: jmxDsPick(d.metrics), heap: by.get('heap_used'), heapLimit: by.get('heap_limit'), gc: by.get('gc_time') };
  };

  // 4) JMX trendi — pod × (yalnız profilin çözmediği) sinyal.
  const fOf = (r?: RuntimeResolvedSignal) => (r?.filterKey ? { k: r.filterKey, v: r.filterValue ?? '' } : undefined);
  const trendKey = (w: Wl, metric: string, pod: string, f?: { k: string; v: string }): QueryKey =>
    (f ? ['jmx-trend-pod', w.cluster, w.ns, w.deploy, metric, pod, o.fromNs, o.toNs, f.k, f.v]
      : ['jmx-trend-pod', w.cluster, w.ns, w.deploy, metric, pod, o.fromNs, o.toNs]);
  const trendSpecs: Spec[] = [];
  for (const [pod, w] of podWl) {
    const j = jmxOf(w);
    const pk = picks.get(model.byPod.get(pod)?.service ?? '') ?? {};
    if (!j) continue;
    const want = on && (o.view === 'runtime' || pod === o.selectedPod);
    const reqs: { metric: string; f?: { k: string; v: string } }[] = [];
    if (!pk.heap && j.heap) reqs.push({ metric: j.heap.metric, f: fOf(j.heap) }, ...(j.heapLimit ? [{ metric: j.heapLimit.metric, f: fOf(j.heapLimit) }] : []));
    if (!pk.gc && j.gc) reqs.push({ metric: j.gc.metric, f: fOf(j.gc) });
    if (!pk.db && j.ds.use) reqs.push({ metric: j.ds.use }, ...(j.ds.avail ? [{ metric: j.ds.avail }] : []));
    for (const r of reqs) {
      trendSpecs.push({
        key: trendKey(w, r.metric, pod, r.f),
        fn: () => api.clusterJmxTrend(w.cluster, w.ns, w.deploy, r.metric, false, o.fromNs, o.toNs, pod, r.f),
        want, staleTime: seriesStale,
      });
    }
  }

  const all = [...profSpecs, ...seriesSpecs, ...pathSpecs, ...discSpecs, ...trendSpecs];
  const phases: QueryPhase[] = all.map(s => {
    const st = qc.getQueryState(s.key);
    if (!st) return 'idle';
    if (st.fetchStatus === 'fetching' || st.fetchStatus === 'paused') return 'pending';
    if (st.status === 'success' || st.status === 'error') return 'settled';
    return 'idle';
  });
  const enabled = boundedEnable(all.map(s => s.want), phases, TRACE_POD_MAX_INFLIGHT);
  // Sonuçlar önbellekten okunur; okuyucular her render'da yeniden kurulur
  // (bellekleme yok). Durum alanları OKUNUR: RQ izlenen alan değişince yeniden
  // çizdirir — okunmayan sonuç için çizdirmez.
  const results = useQueries({
    queries: all.map((s, i) => ({
      queryKey: s.key, queryFn: s.fn, enabled: enabled[i], staleTime: s.staleTime,
      retry: false, refetchOnWindowFocus: false, gcTime: 10 * 60_000,
    })),
  });
  for (const r of results) void (r.status, r.fetchStatus, r.dataUpdatedAt);

  {
    const seriesData = (svc: string, signal: string): { data: SpanMetricSeries[] | undefined; pending: boolean } => {
      const i = seriesSpecs.findIndex(s => s.svc === svc && s.metric === signal);
      if (i < 0) return { data: undefined, pending: false };
      const st = qc.getQueryState(seriesSpecs[i].key);
      return { data: qc.getQueryData<SpanMetricSeries[]>(seriesSpecs[i].key), pending: !st || st.status === 'pending' };
    };
    const trace = { s: model.traceStartNs, e: model.traceEndNs };
    const mid = (trace.s + trace.e) / 2;

    const vmCell = (p: TracePodInfo, which: RtCell): { cell: RtCellState; lines: RtChartLine[]; ref: number | null; metrics: string[] } | null => {
      const pick = picks.get(p.service);
      const sel = pick?.[which];
      if (!sel) return null;
      const valQ = seriesData(p.service, sel.value.signal);
      const metricsUsed = [sel.value.metric];
      if (valQ.pending) return { cell: { kind: 'loading' }, lines: [], ref: null, metrics: metricsUsed };
      const vs = podSeriesFrom(valQ.data, p.pod, sel.value.scale);
      const refSig = 'ref' in sel ? sel.ref : undefined;
      const refS = refSig ? podSeriesFrom(seriesData(p.service, refSig.signal).data, p.pod, refSig.scale) : null;
      const pendSig = which === 'db' && pick?.db?.pending ? pick.db.pending : undefined;
      const pendS = pendSig ? podSeriesFrom(seriesData(p.service, pendSig.signal).data, p.pod, pendSig.scale) : null;
      if (refSig && refS) metricsUsed.push(refSig.metric);
      if (pendSig && pendS) metricsUsed.push(pendSig.metric);
      const lines: RtChartLine[] = [];
      if (vs) lines.push({ label: which, series: vs });
      if (pendS) lines.push({ label: 'pending', series: pendS });
      const v = rtMoment(vs, trace.s, trace.e);
      const ref = rtMoment(refS, trace.s, trace.e);
      const extra = rtMoment(pendS, trace.s, trace.e);
      if (v == null) return { cell: { kind: 'nodata' }, lines, ref, metrics: metricsUsed };
      return {
        cell: {
          kind: 'ok', value: v, ref, extra, series: vs?.values ?? [], markAt: vs ? markIndex(vs.times, mid) : undefined,
          level: rtLevel(which, v, ref, extra, alertsOf(p.service)),
          source: rtSource(metricsUsed, 'profile'), metrics: metricsUsed,
        },
        lines, ref, metrics: metricsUsed,
      };
    };

    type Res = { cell: RtCellState; lines: RtChartLine[]; ref: number | null; metrics: string[] };
    const LOAD = (m: string[] = []): Res => ({ cell: { kind: 'loading' }, lines: [], ref: null, metrics: m });
    const trendOf = (w: Wl, metric: string, pod: string, f?: { k: string; v: string }) => {
      const k = trendKey(w, metric, pod, f);
      const st = qc.getQueryState(k);
      return { pending: !st || st.status === 'pending', series: qc.getQueryData<ClusterJMXTrendResponse>(k)?.series ?? [] };
    };

    /** JMX ailesinin hücresi; null = bu aile bu sinyali çözmüyor. */
    const jmxCell = (p: TracePodInfo, which: RtCell): Res | null => {
      if (picks.get(p.service)?.[which]) return null;
      if (profPending(p.service)) return LOAD();
      const st = metrics(p.pod);
      if (pathsPending && jmxPods.includes(p)) return LOAD();
      const w = podWl.get(p.pod);
      if (!w) {
        // Remote Cluster yok / cluster bilinmiyor: JMX okunamaz — mevcut neden.
        if (st.kind === 'unmapped') return { cell: { kind: 'nodata', reason: stateCellText(st).tip }, lines: [], ref: null, metrics: [] };
        return null;
      }
      const discSt = qc.getQueryState(['jmx-metrics', w.cluster, w.ns, w.deploy]);
      if (!discSt || discSt.status === 'pending') return LOAD();
      const j = jmxOf(w);
      if (!j) return null;
      if (which !== 'db') {
        const sig = which === 'heap' ? j.heap : j.gc;
        if (!sig) return null;
        const val = trendOf(w, sig.metric, p.pod, fOf(sig));
        if (val.pending) return LOAD([sig.metric]);
        const vs = val.series[0] ? scaleSeries(namedSeries(val.series[0]), sig.scale) : null;
        const lim = which === 'heap' && j.heapLimit ? trendOf(w, j.heapLimit.metric, p.pod, fOf(j.heapLimit)).series[0] : undefined;
        const refS = lim && j.heapLimit ? scaleSeries(namedSeries(lim), j.heapLimit.scale) : null;
        const metricsUsed = [sig.metric, ...(refS && j.heapLimit ? [j.heapLimit.metric] : [])];
        const lines = vs ? [{ label: which, series: vs }] : [];
        const v = rtMoment(vs, trace.s, trace.e);
        const ref = rtMoment(refS, trace.s, trace.e);
        if (v == null) return { cell: { kind: 'nodata' }, lines, ref, metrics: metricsUsed };
        return {
          cell: {
            kind: 'ok', value: v, ref, extra: null, series: vs?.values ?? [], markAt: vs ? markIndex(vs.times, mid) : undefined,
            level: rtLevel(which, v, ref, null, alertsOf(p.service)), source: 'jmx', metrics: metricsUsed,
          },
          lines, ref, metrics: metricsUsed,
        };
      }
      const ds = j.ds;
      if (!ds.use) return null;
      const useQ = trendOf(w, ds.use, p.pod);
      if (useQ.pending) return LOAD([ds.use]);
      const use = useQ.series;
      const avail = ds.avail ? trendOf(w, ds.avail, p.pod).series : [];
      const rows = use.map(s => {
        const series = namedSeries(s);
        const v = rtMoment(series, trace.s, trace.e);
        const a = avail.find(x => x.name === s.name);
        const av = a ? rtMoment(namedSeries(a), trace.s, trace.e) : null;
        const peak = Math.max(0, ...series.values.map(x => x ?? 0));
        return { name: s.name, series, v, max: v != null && av != null ? v + av : null, peak };
      }).sort((a, b) => (b.v ?? -1) - (a.v ?? -1) || b.peak - a.peak);
      const metricsUsed = [ds.use, ...(ds.avail ? [ds.avail] : [])];
      const lines = rows.slice(0, JMX_DS_CHART_MAX).map(r => ({ label: r.name || 'datasource', series: r.series }));
      const top = rows[0];
      if (!top || top.v == null) return { cell: { kind: 'nodata' }, lines, ref: null, metrics: metricsUsed };
      return {
        cell: {
          kind: 'ok', value: top.v, ref: top.max, extra: null, series: top.series.values, markAt: markIndex(top.series.times, mid),
          level: rtLevel('db', top.v, top.max, null), source: 'jmx', metrics: metricsUsed, label: top.name,
        },
        // Birden çok datasource çizgisinde tek "max" çizgisi yanıltır (her havuzun tavanı ayrı).
        lines, ref: lines.length === 1 ? top.max : null, metrics: metricsUsed,
      };
    };

    const resolve = (p: TracePodInfo, which: RtCell) => vmCell(p, which) ?? jmxCell(p, which);

    const cell = (pod: string, which: RtCell): RtCellState => {
      const p = model.byPod.get(pod);
      if (!p) return { kind: 'none' };
      if (profPending(p.service)) return { kind: 'loading' };
      return resolve(p, which)?.cell ?? { kind: 'none' };
    };

    let resolvedAny = false;
    let dbAny = false;
    for (const svc of services) {
      const pk = picks.get(svc)!;
      if (pickResolved(pk)) resolvedAny = true;
      if (pk.db) dbAny = true;
    }
    for (const w of wlList) {
      const j = jmxOf(w);
      if (j && (j.ds.use || j.heap || j.gc)) resolvedAny = true;
      if (j?.ds.use) dbAny = true;
    }

    const panel = (p: TracePodInfo) => {
      const pk = picks.get(p.service) ?? {};
      const charts: RtChart[] = [];
      for (const id of ['heap', 'gc', 'db'] as const) {
        const r = resolve(p, id);
        if (!r || r.cell.kind === 'none') continue;
        charts.push({ id, lines: r.lines, ref: r.ref, cell: r.cell, metrics: r.metrics });
      }
      // Tek kaynak: heap / GC profilden YA DA JMX'ten çözüldüyse ClickHouse JVM paneli çizilmez.
      const w = podWl.get(p.pod);
      const j = jmxOf(w);
      const jmxWait = !pk.heap && !pk.gc && (pathsPending && jmxPods.includes(p)
        || (!!w && qc.getQueryState(['jmx-metrics', w.cluster, w.ns, w.deploy])?.status !== 'success'
          && qc.getQueryState(['jmx-metrics', w.cluster, w.ns, w.deploy])?.status !== 'error'));
      return {
        pending: profPending(p.service) || jmxWait,
        heapGcResolved: !!(pk.heap || pk.gc || j?.heap || j?.gc),
        charts,
      };
    };

    return { resolvedAny, dbAny, cell, panel };
  }
}
