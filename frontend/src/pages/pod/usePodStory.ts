// usePodStory — pod sayfasının cümlesi, karoları ve kaynak seçimi için TEK okuma.
// Klasik /pod ile yeni görünüm aynı kuraldan geçer: küme metriği varsa o; yoksa
// ya da okunamadıysa uygulamanın kendi ölçümü. Her okuma ayrı: biri düşerse
// yalnız kendi alanı boşalır. Bellek cümlesi SABİT son 6 saate bakar.
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import type { ClusterPodRow, EntityContainerStatus, HostAppReading } from '@/lib/types';
import { t, tf, useLang } from '@/lib/i18n';
import { agoTime } from '@/lib/format/time';
import { podLines, throttleState } from '@/pages/clusters/podCharts';
import { usePodDetail, usePodResources, usePodThrottle, type PodChartArgs } from '@/pages/clusters/usePodCharts';
import { restartsOf, termOf } from './podSentence';
import {
  appLead, appTiles, containerUsage, lastThrottlePct, nearContainer, podHeadParts, podHostname, podLead, podSource, podTiles, podVerdict,
  requestTile, type AppGaps, type AppReadState, type PodLead, type PodStoryInput, type PodTile, type ReadState, type RequestInput,
} from './podStory';

const LIVE_MS = 5 * 60_000;
const state = (q: { isPending: boolean; isError: boolean }): ReadState => (q.isPending ? 'pending' : q.isError ? 'failed' : 'ok');

/** Uygulamanın kendi ölçtüğü CPU / bellek (sunucu TTL 60 sn). host.name yalnız ad
 *  taşır: yer biliniyorsa verilir, aynı adlı başka pod'un ölçümü karışmasın. */
export function useAppReading(pod: string, toNs: number, place: { cluster?: string; namespace?: string } = {}) {
  const host = podHostname(pod);
  const to = Math.floor(toNs / 60e9) * 60e9;
  return useQuery({
    queryKey: ['host-app-usage', host, place.cluster ?? '', place.namespace ?? '', to],
    queryFn: ({ signal }) => api.hostAppUsage(host, to, place, signal),
    staleTime: 60_000, retry: 1, enabled: !!host,
  });
}

/** Okumanın kendi söylediği eksikler. */
export const appGaps = (d: HostAppReading | undefined): AppGaps => ({ sameName: d?.ambiguous ? d.places ?? 2 : undefined, lost: d?.failed });

/** Aynı namespace'in pod listesi: yalnız "öteki pod'lar" bölümü açılınca. */
export function useNamespacePods(cluster: string, namespace: string, enabled: boolean) {
  return useQuery({
    queryKey: ['cluster-pods-ns', cluster, namespace],
    queryFn: () => api.clusterPods(cluster, undefined, namespace),
    staleTime: 60_000, retry: 1, enabled: enabled && !!cluster && !!namespace,
  });
}

export interface PodStoryArgs {
  chart: PodChartArgs;
  row: ClusterPodRow | undefined;
  /** Pod satırının okuması (hangi cluster + tek pod). */
  rowPending: boolean;
  rowFailed: boolean;
  containers?: readonly EntityContainerStatus[];
  workloadKind?: string;
  ownProblems: number;
  gone: boolean;
  goneAtNs?: number;
  validFrom?: string;
  lastSpanNs?: number;
  nodeKnown: boolean;
  /** Seçili aralığın sonu (uygulama ölçümü buna göre okunur). */
  toNs: number;
  nowMs: number;
  /** Verilirse karoların sonuncusu. */
  request?: RequestInput;
}

export function usePodStory(a: PodStoryArgs) {
  const lang = useLang();
  const { chart, row } = a;
  const placed = !!chart.cluster && !!chart.namespace;
  const nowMs = Math.max(a.nowMs, a.toNs / 1e6);
  // Pod satırı beklenmez (yavaş cluster çizgiyi bekletirdi). Satır yeniden başlama
  // bildirirse ikinci okuma işaretleri getirir; çizgi yerinde kalır.
  const detailQ = usePodDetail(chart, (row?.restarts ?? 0) > 0, placed);
  const resQ = usePodResources(chart);
  const thrQ = usePodThrottle(chart);
  const trendQ = useQuery({
    queryKey: ['cluster-pod-memory-trend', chart.cluster, chart.namespace, chart.pod, Math.floor(a.toNs / 300e9)],
    queryFn: ({ signal }) => api.clusterPodMemoryTrend(chart.cluster, chart.namespace, chart.pod, signal),
    staleTime: 300_000, retry: 1, enabled: placed && !a.gone,
  });
  const sibQ = useQuery({
    queryKey: ['cluster-pod-siblings-memory', chart.cluster, chart.namespace, chart.pod, chart.fromNs, chart.toNs],
    queryFn: ({ signal }) => api.clusterPodSiblingsMemory(chart.cluster, chart.namespace, chart.pod, chart.fromNs, chart.toNs, signal),
    staleTime: 60_000, retry: 1, enabled: placed,
  });
  const appQ = useAppReading(chart.pod, a.toNs, { cluster: chart.cluster, namespace: chart.namespace });

  const trend = detailQ.data?.trend ?? [];
  const points = trend.some(p => p.cpuCores > 0 || p.memBytes > 0);
  const detailPending = placed && detailQ.isPending;
  const source = podSource({
    hasRow: !!row, points, pending: a.rowPending || detailPending, failed: a.rowFailed || detailQ.isError, hasCluster: !!chart.cluster,
  });
  /** Grafikler: küme noktası yoksa ya da okunamadıysa uygulamanın ölçümü. */
  const usage: 'pending' | 'cluster' | 'app' = points ? 'cluster' : a.rowPending || detailPending ? 'pending' : 'app';

  const lines = podLines(resQ.data, row);
  // Pay yalnız TAM sınıra bölünür: sınırı eksik konteyner varsa podun yüzdesi yoktur,
  // sınırı okunamadıysa listenin yüzdesine de güvenilmez (o da aynı eksik toplam olabilir).
  const limitsRead: ReadState = state(resQ) === 'ok' && resQ.data?.limitsFailed ? 'failed' : state(resQ);
  const whole = { mem: limitsRead === 'ok' && !lines.memLimit.partial, cpu: limitsRead === 'ok' && !lines.cpuLimit.partial };
  const storyIn: PodStoryInput = {
    row: row && { ...row, memPct: whole.mem ? row.memPct : undefined, cpuPct: whole.cpu ? row.cpuPct : undefined },
    nearCtr: limitsRead === 'ok' ? nearContainer(resQ.data, { mem: !whole.mem, cpu: !whole.cpu }) : undefined,
    limitsUnread: placed && limitsRead === 'failed',
    containers: a.containers, trend: trendQ.data, trendFailed: trendQ.isError,
    siblings: sibQ.data, workloadKind: a.workloadKind, ownProblems: a.ownProblems,
  };
  const services = appQ.data?.services ?? [];
  const memNow = row?.memBytes || (points ? trend[trend.length - 1].memBytes : 0) || undefined;
  const cpuNow = row?.cpuCores || (points ? trend[trend.length - 1].cpuCores : undefined);
  const gaps = appGaps(appQ.data);
  const appState: AppReadState = { ...gaps, pending: appQ.isPending, failed: appQ.isError, nowMs, podMem: memNow };

  const lead = ((): PodLead => {
    if (a.gone) return { bold: t('podpage.lead.gone', lang), tail: a.goneAtNs ? `. ${tf('podpage.lead.goneSeen', lang, { t: agoTime(a.goneAtNs, lang, nowMs) })}` : '.' };
    if (source === 'pending' || (source !== 'cluster' && appQ.isPending)) return { bold: '', tail: t('podpage.lead.pending', lang) };
    if (source === 'cluster') return podLead(storyIn, lang);
    return appLead({ services: appQ.data?.services, failed: appQ.isError, source, nodeKnown: a.nodeKnown, nowMs, ...gaps }, lang);
  })();
  const word = a.gone || source === 'pending' ? null : source === 'cluster' ? podVerdict(storyIn) : a.ownProblems > 0 ? 'Dikkat' as const : null;

  // Kaba adımda son kova "son veri" değildir (7 günde 30 dakikalık adım).
  const stepSec = trend.length > 1 ? trend[trend.length - 1].bucket - trend[trend.length - 2].bucket : 0;
  const lastDataNs = Math.max(
    a.lastSpanNs ?? 0, ...services.map(s => s.lastSeen),
    points && stepSec > 0 && stepSec <= 120 ? trend[trend.length - 1].bucket * 1e9 : 0);
  const live = nowMs - a.toNs / 1e6 < LIVE_MS;
  const headParts = podHeadParts({ row, gone: a.gone, validFrom: a.validFrom, lastDataNs: live && lastDataNs > 0 ? lastDataNs : undefined, nowMs }, lang);

  const thrSeries = thrQ.data?.series ?? [];
  const thr = throttleState({ pending: thrQ.isPending, failed: thrQ.isError, series: thrSeries }, { pending: resQ.isPending, failed: resQ.isError, data: resQ.data });
  const reqTile = a.request ? [requestTile(a.request, lang)] : [];
  const own = appTiles(services, appState, lang);
  const tiles = ((): PodTile[] => {
    if (source === 'pending') return [];
    if (source !== 'cluster') return [...own, ...reqTile];
    const all = podTiles({
      memBytes: memNow, cpuCores: cpuNow, memLimit: lines.memLimit, cpuLimit: lines.cpuLimit,
      limits: row?.memLimitBytes ? 'ok' : limitsRead,
      throttle: { state: thr, lastPct: lastThrottlePct(thrSeries, resQ.data?.running) },
      restarts: { total: row && !row.restartsUnknown ? row.restarts ?? 0 : undefined, inRange: detailQ.data?.restarts?.length, state: detailQ.isPlaceholderData ? 'pending' : detailQ.data?.restartsFailed ? 'failed' : state(detailQ) },
      request: a.request ?? { rps: null, errPct: null, p95Ms: null, avgMs: null, pending: false, none: true, failed: false },
    }, lang);
    const shown = a.request ? all : all.filter(x => x.id !== 'req');
    // Satır var ama CPU / bellek noktası yok: yalnız o iki karo uygulamadan.
    return memNow || usage !== 'app' ? shown : [...own, ...shown.slice(2)];
  })();

  // Yeniden başlama biliniyor ama anı yok: olay listesi bunu sessizce atlamaz. 'notSeen':
  // işaretler okundu, aralıkta yok (daha eski ya da geniş adımda kaçmış).
  const restartTotal = restartsOf(row, a.containers) ?? 0;
  const restartsWait = a.rowPending || (placed && (detailQ.isPending || detailQ.isPlaceholderData));
  const untimedRestarts = restartTotal > 0 && !restartsWait && !detailQ.data?.restarts?.length
    ? { n: restartTotal, reason: termOf(row, a.containers), why: detailQ.isError || detailQ.data?.restartsFailed ? 'failed' as const
      : (row?.restarts ?? 0) > 0 && detailQ.data ? 'notSeen' as const : 'unknown' as const } : undefined;

  return {
    source, usage, lead, word, headParts, tiles, nowMs, services, appState, appPending: appQ.isPending, appFailed: appQ.isError,
    memNow, siblings: sibQ.data, restarts: detailQ.data?.restarts, untimedRestarts, restartsFailed: !!detailQ.data?.restartsFailed, refetchDetail: detailQ.refetch,
    chartFailed: detailQ.isError, appPlaces: appQ.data?.places ?? 1,
    containers: containerUsage({ res: resQ.data, resState: state(resQ), throttle: thrSeries, throttleState: thr }, lang),
  };
}
export type PodStory = ReturnType<typeof usePodStory>;
