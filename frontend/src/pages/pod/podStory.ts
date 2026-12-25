// podStory — pod sayfasının cümlesi, başlık satırı, karoları ve JVM satırı. SAF:
// React ve ağ yok, tablo testli (podStory.test.ts). Kurallar
// docs/frontend/hosts-page-plan.md §3-§4: "denetlendi, sorun yok" ile
// "okunamadı" asla aynı yazılmaz; durum sözcüğü ile cümle tek kuraldan çıkar.
import type {
  ClusterNamedSeries, ClusterPodMemoryTrend, ClusterPodResources, ClusterPodRow, ClusterPodSiblingsMemory,
  EntityContainerStatus, HostAppService,
} from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import { NO_DATA } from '@/lib/format/lang';
import { count, decimal, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { agoTime } from '@/lib/format/time';
import { trPoss } from '@/lib/trSuffix';
import { CPU_THROTTLE_THRESHOLD_PCT } from '@/features/anomalies/cpuThrottleChart';
import { podContainerNames, type PodLine, type ThrottleState } from '@/pages/clusters/podCharts';
import { podReadyText } from '@/pages/clusters/podUsage';
import { isStale } from '@/pages/host/hostAttention';
import { podSentence, podStatusWord, type PodStatusWord } from './podSentence';

/** Bir şey sınırın bu payını geçince "Dikkat" (podStatusWord ile aynı eşik). */
const NEAR_LIMIT_PCT = 90;
const HOSTNAME_MAX = 63;

/** Pod'un host adı: Linux 63 karakterde keser (Go podHostname ile aynı). */
export function podHostname(pod: string): string {
  return pod.length <= HOSTNAME_MAX ? pod : pod.slice(0, HOSTNAME_MAX).replace(/[-.]+$/, '');
}

/** Cümle ve karo içi bayt: "1,1 GiB", "612 MiB". */
export function memText(n: number | null | undefined, lang: Lang): string {
  if (n == null || !Number.isFinite(n)) return NO_DATA;
  let v = Math.abs(n);
  while (v >= 1024) v /= 1024;
  return v >= 1023.5 ? bytes(n, lang) : bytes(n, lang, v < 100 ? 1 : 0);
}

/** TR "%68'i" / EN "68%" — "podun sınırının {pct}". */
function pctOf(v: number, lang: Lang): string {
  const r = Math.round(v);
  return lang === 'tr' ? `%${trPoss(r)}` : percent(r, lang, { from: 'pct' });
}
function ofLimitText(v: number, lang: Lang): string {
  return v > 0 && v < 1 ? t('podpage.tile.underOne', lang) : tf('podpage.tile.ofLimit', lang, { pct: pctOf(v, lang) });
}

// ── tek podun kaynağı ──
export type PodSource = 'pending' | 'cluster' | 'absent' | 'failed' | 'noCluster';

/** Sayılar nereden: küme metriği mi, uygulamanın kendisi mi. Okuma hatası
 *  "bulunamadı" sayılmaz. `points` = seçili aralıkta CPU / bellek noktası var. */
export function podSource(o: { hasRow: boolean; points: boolean; pending: boolean; failed: boolean; hasCluster: boolean }): PodSource {
  if (o.hasRow || o.points) return 'cluster';
  if (o.pending) return 'pending';
  if (o.failed) return 'failed';
  return o.hasCluster ? 'absent' : 'noCluster';
}

// ── durum sözcüğü ──
export interface PodStoryInput {
  row?: ClusterPodRow;
  containers?: readonly EntityContainerStatus[];
  trend?: ClusterPodMemoryTrend;
  trendFailed?: boolean;
  siblings?: ClusterPodSiblingsMemory;
  /** Kubernetes iş yükü türü (Deployment, StatefulSet …). */
  workloadKind?: string;
  /** Doğrudan bu pod'a yazılmış açık Problem sayısı. */
  ownProblems: number;
}

const highPct = (tr: ClusterPodMemoryTrend | undefined): number =>
  tr?.kind === 'cycling' && tr.limitBytes && tr.highBytes ? (tr.highBytes / tr.limitBytes) * 100 : 0;

/** Başlıktaki sözcük; cümleyle aynı girdiden, çelişemez. Bilinmiyorsa null. */
export function podVerdict(i: PodStoryInput): PodStatusWord | null {
  const w = podStatusWord(i.row, i.containers);
  if (w === 'Sorunlu' || i.row?.unschedulable) return 'Sorunlu';
  if (w === 'Dikkat' || i.ownProblems > 0 || i.trend?.kind === 'growing'
    || highPct(i.trend) >= NEAR_LIMIT_PCT || (i.row?.cpuPct ?? 0) >= NEAR_LIMIT_PCT) return 'Dikkat';
  return w;
}

// ── cümle ──
export interface PodLead { /** kalın yazılan sonuç */ bold: string; /** devamı, noktalamasıyla */ tail: string }

const WL_KEY: Record<string, string> = { deployment: 'podpage.wlOf.deployment', statefulset: 'podpage.wlOf.statefulset', daemonset: 'podpage.wlOf.daemonset' };
/** TR "deployment'ın" / EN "deployment". */
export function workloadOfText(kind: string | undefined, lang: Lang): string {
  return t(WL_KEY[(kind ?? '').toLowerCase()] ?? 'podpage.wlOf.other', lang);
}

function etaText(tr: ClusterPodMemoryTrend, lang: Lang): string {
  if (tr.etaHours == null || !tr.etaLimitBytes) return tr.limitBytes ? '' : t('podpage.lead.noLimit', lang);
  const h = Math.round(tr.etaHours);
  const when = tr.etaHours > 72 ? t('podpage.lead.etaLong', lang)
    : h < 1 ? t('podpage.lead.etaSoon', lang) : tf('podpage.lead.etaHours', lang, { n: h });
  const limit = memText(tr.etaLimitBytes, lang);
  return tr.etaContainer
    ? tf('podpage.lead.etaCtr', lang, { when, limit, ctr: tr.etaContainer })
    : tf('podpage.lead.etaPod', lang, { when, limit });
}

/** Eğilim cümlesi (artış dışı); okunamayan ya da söylenemeyen neden yazılır. */
function memorySentence(i: PodStoryInput, lang: Lang): string {
  const tr = i.trend;
  if (i.trendFailed) return t('podpage.lead.trendFailed', lang);
  if (!tr) return '';
  const h = Math.round(tr.windowSec / 3600);
  if (tr.kind === 'steady') return tf('podpage.lead.steady', lang, { h });
  if (tr.kind === 'unknown') return tr.reason ? tf(`podpage.lead.why.${tr.reason}`, lang, { h }) : '';
  if (tr.kind !== 'cycling') return '';
  const min = Math.round((tr.periodSec ?? 0) / 60);
  const every = min < 1 ? t('podpage.lead.everyIrregular', lang)
    : min < 90 ? tf('podpage.lead.everyMin', lang, { n: min }) : tf('podpage.lead.everyHour', lang, { n: decimal(tr.periodSec! / 3600, lang) });
  const low = memText(tr.lowBytes, lang);
  const high = memText(tr.highBytes, lang);
  // Birim aynıysa bir kez: "1,0 ile 2,6 GiB arasında".
  const [lowNum, lowUnit] = low.split(' ');
  const range = high.endsWith(` ${lowUnit}`) ? lowNum : low;
  const out = [tf('podpage.lead.cycle', lang, { h, every, low: range, high })];
  const hp = highPct(tr);
  if (hp > 0) out.push(tf('podpage.lead.cycleHigh', lang, { pct: ofLimitText(hp, lang) }));
  return out.join(' ');
}

/** Aynı iş yükünün öteki pod'ları (aynı cluster ve namespace); bilinmiyorsa ''. */
export function siblingsText(i: Pick<PodStoryInput, 'siblings' | 'workloadKind'>, lang: Lang): string {
  const s = i.siblings;
  const last = s?.avg.length ? s.avg[s.avg.length - 1].value : 0;
  if (!s || s.count < 1 || last <= 0) return '';
  return tf('podpage.lead.siblings', lang, { wl: workloadOfText(i.workloadKind, lang), n: s.count, mem: memText(last, lang) });
}

const noDot = (x: string) => x.replace(/\.$/, '');
const sentence = (...parts: string[]) => parts.filter(Boolean).map(p => ` ${p}`).join('');

/** Küme metriği okunan pod'un cümlesi. */
export function podLead(i: PodStoryInput, lang: Lang): PodLead {
  const word = podVerdict(i);
  const tr = i.trend;
  const growing = tr?.kind === 'growing';
  const nearLimit = (i.row?.memPct ?? 0) >= NEAR_LIMIT_PCT;
  const state = podSentence(i.row, i.containers, lang);
  const reason = i.row?.unschedulable ? t('podpage.lead.unschedulable', lang)
    : word === 'Sorunlu' ? noDot(state) : '';
  const h = Math.round((tr?.windowSec ?? 0) / 3600);
  const growBold = growing ? tf('podpage.lead.growing', lang, { h }) : '';
  const growTail = growing
    ? `: ${tf('podpage.lead.fromTo', lang, { from: memText(tr.fromBytes, lang), to: memText(tr.toBytes, lang) })}${sentence(etaText(tr, lang))}` : '';
  const sib = growing || nearLimit ? siblingsText(i, lang) : '';
  if (reason) {
    return { bold: reason, tail: `.${sentence(growing ? `${growBold}${growTail}` : memorySentence(i, lang), sib)}` };
  }
  if (growing) {
    const cpu = i.row?.cpuPct ?? 0;
    const cpuText = cpu >= NEAR_LIMIT_PCT ? tf('podpage.lead.cpuNear', lang, { pct: ofLimitText(cpu, lang) })
      : cpu > 0 && cpu < 70 ? tf('podpage.lead.cpuFine', lang, { h }) : tf('podpage.lead.noRestart', lang, { h });
    return { bold: growBold, tail: `${growTail}${sentence(sib, cpuText, i.ownProblems > 0 ? t('podpage.lead.ownProblemToo', lang) : '')}` };
  }
  if (highPct(tr) >= NEAR_LIMIT_PCT) return { bold: t('podpage.lead.cycleNear', lang), tail: `.${sentence(memorySentence(i, lang))}` };
  if (word === 'Dikkat') {
    const causes = podStatusWord(i.row, i.containers) === 'Dikkat' || (i.row?.cpuPct ?? 0) >= NEAR_LIMIT_PCT;
    const own = i.ownProblems > 0;
    return {
      bold: own ? tf('podpage.lead.ownProblem', lang, { n: i.ownProblems }) : noDot(state),
      tail: `.${sentence(own && causes ? state : '', memorySentence(i, lang), sib)}`,
    };
  }
  if (word === 'Sağlıklı') return { bold: t('podpage.lead.ok', lang), tail: `.${sentence(memorySentence(i, lang))}` };
  // Faz bilinmiyor (kube-state yok): "sorun yok" denmez.
  return { bold: t('podpage.lead.noState', lang), tail: `.${sentence(memorySentence(i, lang))}` };
}

// ── uygulamanın kendi ölçümü ──
/** Son ölçümü eski mi (liste ve sunucu sayfasıyla aynı sınır): değer değil yaşı yazılır. */
export function appStale(s: Pick<HostAppService, 'lastSeen'>, nowMs: number): boolean {
  return isStale(s.lastSeen / 1e6, nowMs);
}

const heapPct = (s: HostAppService): number => (s.heapBytes && s.heapLimitBytes ? (s.heapBytes / s.heapLimitBytes) * 100 : 0);

/** Küme metriği olmayan pod'un cümlesi: eldeki sayı ne diyor, ne eksik. */
export function appLead(o: { services: readonly HostAppService[] | undefined; failed: boolean; source: Exclude<PodSource, 'pending' | 'cluster'>; nodeKnown: boolean; nowMs: number }, lang: Lang): PodLead {
  const why = t(`podpage.app.why.${o.source}`, lang);
  if (o.failed) return { bold: t('podpage.app.leadFailed', lang), tail: `: ${why} ${t('podpage.app.failedToo', lang)}` };
  const all = o.services ?? [];
  if (all.length === 0) return { bold: t('podpage.app.leadNone', lang), tail: `: ${why} ${t('podpage.app.noneToo', lang)}` };
  const incomplete = `. ${t('podpage.app.incomplete', lang)} ${why}`;
  const missing = t(o.nodeKnown ? 'podpage.app.missing' : 'podpage.app.missingNode', lang);
  const live = all.filter(s => !appStale(s, o.nowMs));
  if (live.length === 0) {
    const last = Math.max(...all.map(s => s.lastSeen));
    return { bold: tf('podpage.app.leadStale', lang, { t: agoTime(last, lang, o.nowMs) }), tail: `${incomplete} ${missing}` };
  }
  const heap = live.find(s => heapPct(s) >= NEAR_LIMIT_PCT);
  if (heap) return { bold: tf('podpage.app.leadHeap', lang, { pct: pctOf(heapPct(heap), lang) }), tail: `${incomplete} ${missing}` };
  const cpu = live.find(s => (s.cpuPct ?? 0) >= NEAR_LIMIT_PCT);
  if (cpu) return { bold: tf('podpage.app.leadCpu', lang, { pct: pctOf(cpu.cpuPct!, lang) }), tail: `${incomplete} ${missing}` };
  return { bold: t('podpage.app.leadOk', lang), tail: `${t('podpage.app.leadOkBut', lang)} ${why} ${missing}` };
}

/** Bellek ölçüsünün adı: JVM / .NET / süreç. */
export function appMemName(runtime: HostAppService['runtime'], lang: Lang): string {
  return runtime === 'jvm' ? 'JVM' : runtime === 'dotnet' ? '.NET' : t('podpage.app.process', lang);
}

/** "heap 1,2 + heap dışı 0,2 = JVM 1,4 GiB". Parçalar toplamın biriminde ve
 *  yazılan sayılar toplanınca tutacak şekilde yuvarlanır; heap yoksa ''. */
export function jvmLine(s: HostAppService | undefined, podMem: number | null | undefined, lang: Lang): string {
  if (!s || s.runtime !== 'jvm' || !s.memBytes || !s.heapBytes) return '';
  let unit = 1;
  while (s.memBytes / unit >= 1024) unit *= 1024;
  const digits = s.memBytes / unit < 100 ? 1 : 0;
  const k = 10 ** digits;
  const r = (v: number) => Math.round((v / unit) * k) / k;
  const total = r(s.memBytes);
  const heap = Math.min(r(s.heapBytes), total);
  const rest = podMem ? r(podMem) - total : 0;
  const name = memText(s.memBytes, lang);
  const first = s.nonHeapBytes == null
    ? tf('podpage.jvm.heapOnly', lang, { heap: memText(s.heapBytes, lang) })
    : tf('podpage.jvm.sum', lang, { heap: fixed(heap, digits, lang), non: fixed(total - heap, digits, lang), total: name });
  const u = name.slice(name.lastIndexOf(' ') + 1);
  return rest > 0 && s.nonHeapBytes != null ? `${first} ${tf('podpage.jvm.rest', lang, { v: `${fixed(rest, digits, lang)} ${u}` })}` : first;
}

// ── servis tablosunun "Uygulamanın ölçtüğü" hücreleri ──
export interface AppCell { text: string; tip?: string; faint?: boolean; sort: number }
export interface AppReadState { pending: boolean; failed: boolean; nowMs: number; podMem?: number | null }

function missingCell(s: HostAppService | undefined, st: AppReadState, lang: Lang): AppCell | null {
  if (st.pending) return { text: '…', faint: true, sort: -1 };
  if (st.failed) return { text: NO_DATA, tip: t('podpage.app.readFailed', lang), faint: true, sort: -1 };
  if (s && appStale(s, st.nowMs)) return { text: tf('podpage.app.stale', lang, { t: agoTime(s.lastSeen, lang, st.nowMs) }), faint: true, sort: -1 };
  return null;
}
const notSent = (lang: Lang): AppCell => ({ text: NO_DATA, tip: t('podpage.app.notSent', lang), faint: true, sort: -1 });

export function appCpuCell(s: HostAppService | undefined, st: AppReadState, lang: Lang): AppCell {
  const miss = missingCell(s, st, lang);
  if (miss) return miss;
  if (s?.cpuPct == null) return notSent(lang);
  const pct = percent(s.cpuPct, lang, { from: 'pct' });
  return s.cpuCount
    ? { text: tf('podpage.app.cpuOf', lang, { pct, n: count(s.cpuCount, lang) }), sort: s.cpuPct }
    : { text: pct, tip: t('podpage.app.cpuNoCount', lang), sort: s.cpuPct };
}

export function appMemCell(s: HostAppService | undefined, st: AppReadState, lang: Lang): AppCell {
  const miss = missingCell(s, st, lang);
  if (miss) return miss;
  if (s?.memBytes == null) return notSent(lang);
  const text = `${appMemName(s.runtime, lang)} ${memText(s.memBytes, lang)}`;
  const inside = st.podMem && st.podMem >= s.memBytes ? tf('podpage.app.inPod', lang, { pod: memText(st.podMem, lang) }) : '';
  return { text: inside ? `${text} · ${inside}` : text, tip: jvmLine(s, st.podMem, lang) || undefined, sort: s.memBytes };
}

// ── karolar ──
export interface PodTile { id: string; label: string; value: string; sub: string; tone?: 'err' | 'warn' }
export type ReadState = 'pending' | 'failed' | 'ok';

function limitSub(value: number | undefined, line: PodLine, limits: ReadState, lang: Lang): { sub: string; pct: number } {
  if (line.value && line.value > 0) {
    if (line.partial) return { sub: tf('podpage.tile.limitPartial', lang, line.partial), pct: 0 };
    const pct = value == null ? 0 : (value / line.value) * 100;
    return { sub: value == null ? '' : ofLimitText(pct, lang), pct };
  }
  return { sub: limits === 'pending' ? '' : t(limits === 'failed' ? 'podpage.tile.limitFailed' : 'podpage.tile.noLimit', lang), pct: 0 };
}
const nearTone = (pct: number): 'warn' | undefined => (pct >= NEAR_LIMIT_PCT ? 'warn' : undefined);

export interface RequestInput { rps: number | null; errPct: number | null; p95Ms: string | null; avgMs: string | null; pending: boolean; none: boolean; failed: boolean }

export function requestTile(r: RequestInput, lang: Lang): PodTile {
  const base = { id: 'req', label: t('podpage.tile.req', lang) };
  if (r.pending) return { ...base, value: '…', sub: '' };
  if (r.failed || r.none || r.rps == null) return { ...base, value: NO_DATA, sub: t(r.failed ? 'podpage.tile.readFailed' : 'podpage.tile.noTrace', lang) };
  const parts = [
    r.errPct == null ? '' : tf('podpage.tile.err', lang, { pct: percent(r.errPct, lang, { from: 'pct' }) }),
    r.p95Ms ? tf('podpage.tile.p95', lang, { v: r.p95Ms }) : r.avgMs ? tf('podpage.tile.avg', lang, { v: r.avgMs }) : '',
  ].filter(Boolean);
  return { ...base, value: tf('podpage.tile.rate', lang, { v: decimal(r.rps, lang) }), sub: parts.join(' · ') };
}

export interface PodTilesInput {
  memBytes?: number; cpuCores?: number;
  memLimit: PodLine; cpuLimit: PodLine; limits: ReadState;
  throttle: { state: ThrottleState; /** container'ların son örneklerinin en büyüğü, % */ lastPct: number | null };
  restarts: { total?: number; inRange?: number; state: ReadState };
  request: RequestInput;
}

export function podTiles(o: PodTilesInput, lang: Lang): PodTile[] {
  const mem = limitSub(o.memBytes, o.memLimit, o.limits, lang);
  const cpu = limitSub(o.cpuCores, o.cpuLimit, o.limits, lang);
  return [
    { id: 'mem', label: t('podpage.tile.mem', lang), value: o.memBytes ? memText(o.memBytes, lang) : NO_DATA, sub: mem.sub, tone: nearTone(mem.pct) },
    { id: 'cpu', label: 'CPU', value: o.cpuCores == null ? NO_DATA : tf('podpage.tile.cores', lang, { v: decimal(o.cpuCores, lang) }), sub: cpu.sub, tone: nearTone(cpu.pct) },
    throttleTile(o.throttle, lang), restartTile(o.restarts, lang), requestTile(o.request, lang),
  ];
}

function throttleTile(o: PodTilesInput['throttle'], lang: Lang): PodTile {
  const base = { id: 'throttle', label: t('podpage.tile.throttle', lang) };
  const none = t('podpage.tile.none', lang);
  switch (o.state) {
    case 'loading': return { ...base, value: '…', sub: '' };
    case 'noLimit': return { ...base, value: none, sub: t('podpage.tile.thrNoLimit', lang) };
    case 'series': {
      const v = o.lastPct ?? 0;
      return { ...base, value: v < 0.05 ? none : percent(v, lang, { from: 'pct' }), sub: t('podpage.tile.thrWhat', lang), tone: v >= CPU_THROTTLE_THRESHOLD_PCT ? 'warn' : undefined };
    }
    case 'error': return { ...base, value: NO_DATA, sub: t('podpage.tile.readFailed', lang) };
    case 'notCollected': return { ...base, value: NO_DATA, sub: t('podpage.tile.thrNotCollected', lang) };
    default: return { ...base, value: NO_DATA, sub: t('podpage.tile.noSample', lang) };
  }
}

function restartTile(o: PodTilesInput['restarts'], lang: Lang): PodTile {
  const base = { id: 'restart', label: t('podpage.tile.restart', lang) };
  if (o.total == null) return { ...base, value: NO_DATA, sub: t('podpage.tile.restartUnknown', lang) };
  if (o.total === 0) return { ...base, value: '0', sub: t('podpage.tile.restartNever', lang) };
  if (o.state === 'pending') return { ...base, value: '…', sub: '' };
  if (o.state === 'failed' || o.inRange == null) return { ...base, value: count(o.total, lang), sub: t('podpage.tile.restartTotalOnly', lang) };
  return { ...base, value: count(o.inRange, lang), sub: tf('podpage.tile.restartSub', lang, { total: count(o.total, lang) }), tone: o.inRange > 0 ? 'warn' : undefined };
}

/** Yedek karolar: uygulamanın kendi CPU ve belleği, paydası yazılı. */
export function appTiles(services: readonly HostAppService[], st: AppReadState, lang: Lang): PodTile[] {
  const live = services.filter(s => !appStale(s, st.nowMs));
  const mem = live.filter(s => s.memBytes != null);
  const cpu = live.filter(s => s.cpuPct != null).sort((a, b) => b.cpuPct! - a.cpuPct!)[0];
  const old = live.length === 0 && services.length > 0
    ? tf('podpage.app.stale', lang, { t: agoTime(Math.max(...services.map(s => s.lastSeen)), lang, st.nowMs) }).replace(/^— /, '') : '';
  const none = st.pending ? '' : st.failed ? t('podpage.app.readFailed', lang) : old || t('podpage.app.notSent', lang);
  const dash = st.pending ? '…' : NO_DATA;
  const runtime = mem.length && mem.every(s => s.runtime === mem[0].runtime) ? mem[0].runtime : undefined;
  return [
    {
      id: 'mem', label: tf('podpage.app.memTile', lang, { name: appMemName(runtime, lang) }),
      value: mem.length ? memText(mem.reduce((a, s) => a + s.memBytes!, 0), lang) : dash,
      sub: !mem.length ? none : mem.length > 1 ? tf('podpage.app.sumOf', lang, { n: mem.length }) : t('podpage.app.ownMeasure', lang),
    },
    {
      id: 'cpu', label: 'CPU', value: cpu ? percent(cpu.cpuPct, lang, { from: 'pct' }) : dash,
      sub: !cpu ? none : [live.length > 1 ? cpu.service : '', cpu.cpuCount
        ? tf('podpage.app.cpuShare', lang, { n: count(cpu.cpuCount, lang) }) : t('podpage.app.cpuShareNoCount', lang)].filter(Boolean).join(' · '),
      tone: nearTone(cpu?.cpuPct ?? 0),
    },
  ];
}

// ── konteyner başına kullanım ──
export interface UsageCell { text: string; tip?: string; faint?: boolean; tone?: 'warn' }
export interface ContainerUsage { name: string; mem: UsageCell; cpu: UsageCell; throttle: UsageCell }

/** Serinin son değeri; nokta yoksa null. */
export function lastValue(s: ClusterNamedSeries | undefined): number | null {
  return s && s.points.length > 0 ? s.points[s.points.length - 1].value : null;
}
/** Kısıtlama serilerinin son örneklerinin en büyüğü (%); seri yoksa null. */
export function lastThrottlePct(series: readonly ClusterNamedSeries[] | null | undefined): number | null {
  const v = (series ?? []).map(lastValue).filter((x): x is number => x != null);
  return v.length ? Math.max(...v) : null;
}

export interface ContainerUsageInput {
  res: ClusterPodResources | undefined; resState: ReadState;
  throttle: readonly ClusterNamedSeries[]; throttleState: ThrottleState;
}

/** Bellek, CPU, CPU beklemesi: değer paydasıyla. "—" hep nedenini taşır; "yok"
 *  yalnız ölçülüp sıfır çıkan ya da sınırı olmayan konteynerde. */
export function containerUsage(o: ContainerUsageInput, lang: Lang): ContainerUsage[] {
  const d = o.res;
  const names = [...new Set([...podContainerNames(d, [...o.throttle]), ...(d?.mem ?? []).map(s => s.name)])].filter(Boolean).sort();
  const dash = (tip: string): UsageCell => ({ text: NO_DATA, tip: t(tip, lang), faint: true });
  const cell = (v: number | null, limit: number | undefined, failed: boolean, show: (x: number) => string, of: string, plain: (x: number) => string): UsageCell => {
    if (v == null) return dash(failed ? 'podpage.ctr.readFailed' : 'podpage.ctr.noPoint');
    if (limit && limit > 0) return { text: tf(of, lang, { v: show(v), limit: show(limit) }), tone: nearTone((v / limit) * 100) };
    return { text: plain(v), tip: t(d?.limitsFailed ? 'podpage.ctr.limitFailed' : 'podpage.ctr.noLimit', lang) };
  };
  const failed = o.resState === 'failed';
  return names.map(name => {
    const lim = (d?.containers ?? []).find(c => c.container === name);
    const find = (list: readonly ClusterNamedSeries[] | null | undefined) => lastValue((list ?? []).find(s => s.name === name));
    const cores = (x: number) => decimal(x, lang);
    return {
      name,
      mem: cell(find(d?.mem), lim?.memLimitBytes, failed || !!d?.memFailed, x => memText(x, lang), 'podpage.ctr.memOf', x => memText(x, lang)),
      cpu: cell(find(d?.cpu), lim?.cpuLimitCores, failed || !!d?.cpuFailed, cores, 'podpage.ctr.cpuOf', x => tf('podpage.ctr.cpuOnly', lang, { v: cores(x) })),
      throttle: containerThrottle(find(o.throttle), !!lim?.cpuLimitCores, !!d && !d.limitsFailed && !failed, o.throttleState, lang),
    };
  });
}
function containerThrottle(v: number | null, hasLimit: boolean, limitsKnown: boolean, st: ThrottleState, lang: Lang): UsageCell {
  const none = t('podpage.ctr.thrNone', lang);
  if (v != null) return v < 0.05 ? { text: none } : { text: percent(v, lang, { from: 'pct' }), tone: v >= CPU_THROTTLE_THRESHOLD_PCT ? 'warn' : undefined };
  if (st === 'loading') return { text: '…', faint: true };
  if (st === 'error') return { text: NO_DATA, tip: t('podpage.ctr.readFailed', lang), faint: true };
  if (limitsKnown && !hasLimit) return { text: none, tip: t('podpage.tile.thrNoLimit', lang) };
  return { text: NO_DATA, tip: t(st === 'notCollected' ? 'podpage.tile.thrNotCollected' : 'podpage.ctr.noPoint', lang), faint: true };
}

// ── başlık satırı ──
/** "3 gün 4 saattir ayakta"; geçersiz tarih ''. */
export function podUpText(validFrom: string | undefined, nowMs: number, lang: Lang): string {
  const ts = validFrom ? Date.parse(validFrom) : NaN;
  if (!Number.isFinite(ts) || ts > nowMs) return '';
  const min = Math.max(1, Math.floor((nowMs - ts) / 60_000));
  if (min < 60) return tf('podpage.up.m', lang, { m: min });
  const h = Math.floor(min / 60);
  if (h < 24) return min % 60 ? tf('podpage.up.hm', lang, { h, m: min % 60 }) : tf('podpage.up.h', lang, { h });
  const d = Math.floor(h / 24);
  return h % 24 ? tf('podpage.up.dh', lang, { d, h: h % 24 }) : tf('podpage.up.d', lang, { d });
}

/** "çalışıyor, 2/2 konteyner hazır" · "3 gün 4 saattir ayakta" · "son veri 20 sn önce". */
export function podHeadParts(o: { row?: ClusterPodRow; gone: boolean; validFrom?: string; lastDataNs?: number; nowMs: number }, lang: Lang): string[] {
  const ready = o.row ? podReadyText(o.row) : '';
  const phase = o.gone ? t('podpage.head.gone', lang)
    : o.row?.phase === 'Running' ? t('podpage.head.running', lang)
    : o.row?.phase === 'Pending' ? t('podpage.head.pending', lang) : o.row?.phase ?? '';
  const first = [phase, ready && !o.gone ? tf('podpage.head.ready', lang, { r: ready }) : ''].filter(Boolean).join(', ');
  return [
    first,
    o.gone ? '' : podUpText(o.validFrom, o.nowMs, lang),
    o.lastDataNs ? tf('podpage.head.lastData', lang, { t: agoTime(o.lastDataNs, lang, o.nowMs) }) : '',
  ].filter(Boolean);
}

// ── problem satırı ──
export type ProblemLineState = 'pending' | 'open' | 'inherited' | 'none' | 'failed' | 'noService';

/** Her zaman bir satır: "yok" ile "bakılamadı" ayrı yazılır. */
export function problemLineText(state: ProblemLineState, n: number, rule: string, lang: Lang): string {
  const vars = { n, rule };
  switch (state) {
    case 'open': return tf('podpage.pl.open', lang, vars);
    case 'inherited': return tf('podpage.pl.service', lang, vars);
    default: return t(`podpage.pl.${state}`, lang);
  }
}
