// nodeColumns — Clusters detay "Nodes" tablosunun kolonları ve hücre metinleri
// (Clusters S6; plan docs/frontend/clusters-shadcn-plan.md §0 D3, §4).
// SAF: girdi yalnız ClusterNodeRow (S3 alanları), ek sorgu yok.
//
// D3: varsayılan kolonlar Node · Role · Status · Pods (N / kapasite) · CPU ·
// Memory · Taints (v0.10.2566) ("kullanılan / kapasite · %" + çubuk). Ayrılabilir, istek / ayrılabilir
// %, limit toplamı, ağ, kubelet / OS / çekirdek ve Cluster "Tüm kolonlar"da.
// Sıra: dikkat isteyenler önce, sonra bellek yüzdesi (Status kolonunun sıralama
// değeri ikisini birden taşır). Kapasite yoksa hücre yalnız kullanılanı yazar.
import type { ColumnDef } from '@/components/coremetry/DataTable';
import type { ColumnModel } from '@/lib/columnModel';

type CellTone = NonNullable<ReturnType<NonNullable<ColumnDef<unknown>['tone']>>>;
import type { ClusterNodeRow } from '@/lib/types';
import type { Status } from '@/lib/statusTone';
import { fmtBytes, fmtNum } from '@/lib/utils';
import { cpuUsageText, memUsageText } from './fleetSummary';
import { safePct } from './thresholds';
import { t, tf, fmtPctLang, type Lang } from '@/lib/i18n';

export interface NodeStatus {
  /** Tek sözcük (mockup: Ready, NotReady, Bellek / Disk / PID baskısı). */
  word: string;
  tone: CellTone | undefined;
  /** Dikkat istiyor mu (NotReady ya da etkin baskı koşulu). */
  attention: boolean;
  /** Etkin koşulların tamamı (ipucu). */
  title?: string;
}

// v0.10.2189 — sözcükler lib/i18n kataloğunda (arayüz dili).
const PRESSURE_WORD: Record<string, string> = {
  MemoryPressure: 'clusters.node.memPressure',
  DiskPressure: 'clusters.node.diskPressure',
  PIDPressure: 'clusters.node.pidPressure',
};
// Birden çok baskı varsa sözcük bu sırayla seçilir; hepsi ipucunda.
const PRESSURE_ORDER = ['MemoryPressure', 'DiskPressure', 'PIDPressure'];

/** Ready koşulu + baskı koşullarından tek sözcük. Koşul serisi yoksa "—".
 *  v0.10.2567 — cordon (spec.unschedulable): NotReady / baskı /
 *  Unknown sözcüğü önceliğini korur, " · unschedulable" eklenir; Ready
 *  node "Ready · unschedulable" (warn) olur. Cordon dikkat ister. */
export function nodeStatus(r: Pick<ClusterNodeRow, 'ready' | 'pressure' | 'unschedulable'>, lang: Lang = 'tr'): NodeStatus {
  const pressure = (r.pressure ?? []).filter(p => p in PRESSURE_WORD);
  const cordon = r.unschedulable === true;
  const notes = [...pressure.map(p => t(PRESSURE_WORD[p], lang)), ...(cordon ? [t('clusters.node.cordonTitle', lang)] : [])];
  const title = notes.length > 0 ? notes.join(', ') : undefined;
  const base = ((): Omit<NodeStatus, 'title'> => {
    if (r.ready === 'false') return { word: 'NotReady', tone: 'err', attention: true };
    const first = PRESSURE_ORDER.find(p => pressure.includes(p));
    if (first) return { word: t(PRESSURE_WORD[first], lang), tone: 'warn', attention: true };
    if (r.ready === 'unknown') return { word: 'Unknown', tone: 'warn', attention: true };
    if (r.ready === 'true') return { word: 'Ready', tone: undefined, attention: false };
    return { word: '', tone: undefined, attention: false };
  })();
  if (!cordon) return { ...base, title };
  return {
    word: base.word ? `${base.word} · ${t('clusters.node.cordoned', lang)}` : t('clusters.node.cordonedWord', lang),
    tone: base.tone ?? 'warn', attention: true, title,
  };
}

// ── Taint sınıflandırması — v0.10.2566 (node-sched, operatör onayı 2026-12-05)
// Rutin control-plane rol taint'i (master / control-plane, NoSchedule) rozet
// değildir ve node'u "taint'li" yapmaz (ipucunda ve sıralama değerinde kalır);
// gerisi — otomatik node.kubernetes.io/unschedulable ve not-ready dahil — sayar.
// Arka uçtaki kart sayısı (internal/thanos summaryTaintedQuery) aynı kural.

export interface ParsedTaint {
  /** "key=value:effect" (kaynak biçim). */
  raw: string;
  key: string;
  value: string;
  effect: string;
  /** Anahtarın son "/" sonrası (node.kubernetes.io/unschedulable → unschedulable). */
  short: string;
}

const ROUTINE_ROLE_KEYS = new Set(['node-role.kubernetes.io/master', 'node-role.kubernetes.io/control-plane']);
const EFFECTS = new Set(['NoSchedule', 'NoExecute', 'PreferNoSchedule']);
// Rozet sırası: sert etki önce (ikiden fazlası "+N"e düşerken hafif olan düşer).
const EFFECT_RANK: Record<string, number> = { NoExecute: 0, NoSchedule: 1, PreferNoSchedule: 2 };

export function parseTaint(raw: string): ParsedTaint {
  let rest = raw, effect = '';
  const colon = raw.lastIndexOf(':');
  if (colon >= 0 && EFFECTS.has(raw.slice(colon + 1))) {
    effect = raw.slice(colon + 1);
    rest = raw.slice(0, colon);
  }
  const eq = rest.indexOf('=');
  const key = eq >= 0 ? rest.slice(0, eq) : rest;
  const value = eq >= 0 ? rest.slice(eq + 1) : '';
  return { raw, key, value, effect, short: key.slice(key.lastIndexOf('/') + 1) || key };
}

export const isRoutineTaint = (p: ParsedTaint): boolean => ROUTINE_ROLE_KEYS.has(p.key) && p.effect === 'NoSchedule';

export interface TaintClass {
  /** Rozet olarak çizilecekler (etki sırasıyla). */
  shown: ParsedTaint[];
  routine: ParsedTaint[];
  /** En az bir rutin-dışı taint var. */
  tainted: boolean;
}

export function classifyTaints(taints: readonly string[] | undefined): TaintClass {
  const shown: ParsedTaint[] = [], routine: ParsedTaint[] = [];
  for (const raw of taints ?? []) {
    const p = parseTaint(raw);
    (isRoutineTaint(p) ? routine : shown).push(p);
  }
  shown.sort((a, b) => (EFFECT_RANK[a.effect] ?? 3) - (EFFECT_RANK[b.effect] ?? 3) || a.key.localeCompare(b.key));
  return { shown, routine, tainted: shown.length > 0 };
}

/** Etki → rozet durumu (statusTone): NoExecute hata, NoSchedule uyarı, gerisi nötr. */
export const taintStatus = (effect: string): Status =>
  effect === 'NoExecute' ? 'critical' : effect === 'NoSchedule' ? 'warn' : 'unknown';

/** Taints hücresi: en çok `max` rozet + "+N"; ipucu tam "key=value:effect" listesi. */
export function taintCell(taints: readonly string[] | undefined, max = 2): {
  badges: (ParsedTaint & { status: Status })[]; more: number; title: string;
} {
  const { shown } = classifyTaints(taints);
  return {
    badges: shown.slice(0, max).map(p => ({ ...p, status: taintStatus(p.effect) })),
    more: Math.max(0, shown.length - max),
    title: (taints ?? []).join('\n'),
  };
}

/** Yüzde: kapasite varsa kullanılan / kapasite, yoksa node_exporter yüzdesi. */
export function nodeCpuPct(r: ClusterNodeRow): number | null {
  return safePct(r.cpuCores, r.cpuCapacityCores) ?? (r.cpuPct ?? null);
}
export function nodeMemPct(r: ClusterNodeRow): number | null {
  return safePct(r.memBytes, r.memCapacityBytes) ?? (r.memPct ?? null);
}

/** "212 / 250"; kapasite yoksa "212"; sayı yoksa ''. */
export function nodePodsText(r: Pick<ClusterNodeRow, 'pods' | 'podCapacity'>): string {
  if (r.pods == null) return '';
  return r.podCapacity ? `${fmtNum(r.pods)} / ${fmtNum(r.podCapacity)}` : fmtNum(r.pods);
}

export const nodeCpuText = (r: ClusterNodeRow, lang: Lang = 'tr'): string => cpuUsageText(r.cpuCores, r.cpuCapacityCores, lang) ?? '';
export const nodeMemText = (r: ClusterNodeRow, lang: Lang = 'tr'): string => memUsageText(r.memBytes, r.memCapacityBytes, lang) ?? '';

const coreText = (v: number | undefined, lang: Lang) => (v ? cpuUsageText(v, undefined, lang) ?? '' : '');
const pair = (a: string, b: string) => [a, b].filter(Boolean).join(' · ');

/** "30 çekirdek · 120 GiB" (ayrılabilir / limit toplamı). */
export function nodeAllocText(r: ClusterNodeRow, lang: Lang = 'tr'): string {
  return pair(coreText(r.cpuAllocatableCores, lang), r.memAllocatableBytes ? fmtBytes(r.memAllocatableBytes) : '');
}
export function nodeLimitsText(r: ClusterNodeRow, lang: Lang = 'tr'): string {
  return pair(coreText(r.cpuLimitCores, lang), r.memLimitBytes ? fmtBytes(r.memLimitBytes) : '');
}

/** İstek / ayrılabilir: "CPU %52 · Mem %108" (%100 üstü aşırı taahhüt, kırpılmaz). */
export function nodeRequestPct(r: ClusterNodeRow): { cpu: number | null; mem: number | null } {
  const ratio = (req?: number, alloc?: number) => (req != null && alloc && alloc > 0 ? (req / alloc) * 100 : null);
  return { cpu: ratio(r.cpuRequestCores, r.cpuAllocatableCores), mem: ratio(r.memRequestBytes, r.memAllocatableBytes) };
}
export function nodeRequestText(r: ClusterNodeRow, lang: Lang = 'tr'): string {
  const { cpu, mem } = nodeRequestPct(r);
  return pair(cpu == null ? '' : `CPU ${fmtPctLang(Math.round(cpu), lang)}`, mem == null ? '' : `Mem ${fmtPctLang(Math.round(mem), lang)}`);
}

export function nodeVersionText(r: ClusterNodeRow): string {
  return r.kubeletVersion ?? '';
}
export function nodeVersionTitle(r: ClusterNodeRow): string | undefined {
  const parts = [
    r.kubeletVersion && `kubelet ${r.kubeletVersion}`,
    r.osImage, r.kernelVersion && `kernel ${r.kernelVersion}`, r.containerRuntime,
  ].filter(Boolean);
  return parts.length > 0 ? parts.join(' · ') : undefined;
}

// Kullanım yüzdesi tonu — çubuk rengiyle (pctColor) aynı eşikler (>85 err, >65 warn).
const usageCellTone = (p: number | null): CellTone | undefined =>
  p == null ? undefined : p > 85 ? 'err' : p > 65 ? 'warn' : undefined;

export const NODE_COLS: ColumnDef<ClusterNodeRow>[] = [
  { id: 'node',     label: 'Node',    sortValue: r => r.node, naturalDir: 'asc', flex: true, minWidth: 200, mono: true },
  { id: 'role',     label: 'Role',    sortValue: r => r.role ?? '', naturalDir: 'asc', width: 90, keepWidth: true, priority: 3 },
  // Varsayılan sıralama: dikkat isteyenler önce (+1000), sonra bellek %.
  { id: 'status',   label: 'Status',  sortValue: r => (nodeStatus(r).attention ? 1000 : 0) + (nodeMemPct(r) ?? 0), width: 210, keepWidth: true, tone: r => nodeStatus(r).tone },
  // Bilinmeyen pod sayısı sıralamada en alta: -1.
  { id: 'pods',     label: 'Pods',    sortValue: r => r.pods ?? -1, numeric: true, width: 100 },
  // headPx: imzaya girmeyen taban, "58 / 64 çekirdek · %90" sığar (minWidth sürüklenmiş genişlikleri sıfırlardı).
  { id: 'cpu',      label: 'CPU',     sortValue: r => nodeCpuPct(r) ?? -1, width: 190, headPx: 160, tone: r => usageCellTone(nodeCpuPct(r)) },
  { id: 'mem',      label: 'Memory',  sortValue: r => nodeMemPct(r) ?? -1, width: 200, headPx: 152, hiddenAffordPx: 10, tone: r => usageCellTone(nodeMemPct(r)) },
  { id: 'cluster',  label: 'Cluster', sortValue: r => r.cluster, naturalDir: 'asc', width: 130, tone: () => 'muted' },
  { id: 'alloc',    label: 'Allocatable', sortValue: r => r.memAllocatableBytes ?? -1, width: 170, keepWidth: true },
  { id: 'reqPct',   label: 'Requests / allocatable', sortValue: r => nodeRequestPct(r).mem ?? -1, width: 170, keepWidth: true },
  { id: 'limits',   label: 'Limits',  sortValue: r => r.memLimitBytes ?? -1, width: 170, keepWidth: true },
  { id: 'netIn',    label: 'Net in',  sortValue: r => r.netInBps ?? 0, numeric: true, width: 90 },
  { id: 'netOut',   label: 'Net out', sortValue: r => r.netOutBps ?? 0, numeric: true, width: 90 },
  { id: 'versions', label: 'Kubelet', sortValue: r => r.kubeletVersion ?? '', naturalDir: 'asc', width: 130, tone: () => 'muted' },
  // v0.10.2182 (Clusters S13) — probe'lu; seri yoksa hücre "—".
  { id: 'taints',   label: 'Taints',  sortValue: r => (r.taints ?? []).join(','), naturalDir: 'asc', width: 200, priority: 3 },
  { id: 'disk',     label: 'Disk',    sortValue: r => r.diskUsedPct ?? -1, numeric: true, width: 80,
    tone: r => usageCellTone(r.diskUsedPct ?? null) },
  { id: 'age',      label: 'Age',     sortValue: r => (r.createdUnix ? -r.createdUnix : 1), numeric: true, width: 90 },
];

/** D3 varsayılanı: yalnız ilk altı kolon; gerisi "Tüm kolonlar". */
// v0.10.2567 — Taints varsayılan görünür (operatör 2026-12-05).
// Görünürlük kalıcı değil (oturum içi "Tüm kolonlar"); kalıcı düzen (genişlik,
// "+N sütun"dan açılanlar) kolon tanımı imzasına bağlı ve bu değişiklik onu
// DEĞİŞTİRMEZ — Taints kolonunun id/width/minWidth'i ve sırası aynı kalmalı
// (nodeColumns.test.ts SIG_NOW).
export const NODE_DEFAULT_HIDDEN = ['cluster', 'alloc', 'reqPct', 'limits', 'netIn', 'netOut', 'versions', 'disk', 'age'];

/** Disk "%83" / taint listesi / yaş ("12 gün"); seri yoksa ''. */
export const nodeDiskText = (r: ClusterNodeRow, lang: Lang = 'tr'): string => (r.diskUsedPct ? fmtPctLang(Math.round(r.diskUsedPct), lang) : '');
export const nodeTaintText = (r: ClusterNodeRow): string => (r.taints ?? []).join(', ');
export function nodeAgeText(r: ClusterNodeRow, nowMs: number, lang: Lang = 'tr'): string {
  if (!r.createdUnix) return '';
  const days = Math.floor((nowMs / 1000 - r.createdUnix) / 86400);
  if (days < 0) return '';
  return days >= 1 ? tf('clusters.age.days', lang, { n: days })
    : tf('clusters.age.hours', lang, { n: Math.max(1, Math.floor((nowMs / 1000 - r.createdUnix) / 3600)) });
}
export const NODE_SORT_IDS: readonly string[] = NODE_COLS.map(c => c.id);
export const NODE_COMPACT: ColumnModel = { v: 1, order: NODE_COLS.map(c => c.id), hidden: NODE_DEFAULT_HIDDEN, sig: 'clusternodes-compact' };
