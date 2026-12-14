import type { ClusterPodRow } from '@/lib/types';
import type { InfraClusterRow } from './infraClusters';
import { t, tf, type Lang } from '@/lib/i18n';

/** "pod" / "pods", "cluster" / "clusters" — EN tekil / çoğul; TR ikisi aynı. */
export const podWord = (n: number, lang: Lang) => t(n === 1 ? 'svcinfra.word.pod.one' : 'svcinfra.word.pod.other', lang);
export const clusterWord = (n: number, lang: Lang) => t(n === 1 ? 'svcinfra.word.cluster.one' : 'svcinfra.word.cluster.other', lang);

// infraSummary — v0.10.2144 (servis sekmeleri sadeleştirme S5,
// docs/frontend/service-tabs-plan.md §3; mockup operatör onayı 2026-11-13).
// Infrastructure'ın üst düz cümlesi ve "Dikkat isteyenler" listesi: dört KPI
// karosunun yerine. Yalnız ZATEN yüklü yanıtlardan (Thanos pod envanteri +
// entity pod'ları); yeni okuma yok. SAF, vitest'li.
//
// Dürüstlük (infraClusters ile aynı): faz bilinmiyorsa "normal" DENMEZ —
// "durumu bilinmiyor"; yanıt vermeyen cluster sayıya girmez, ayrı söylenir;
// restart sayısı bilinmiyorsa sapma uydurulmaz.

export interface InfraSummaryInput {
  /** Thanos'ta pod'u bulunan cluster satırları. */
  clusters: InfraClusterRow[];
  /** Thanos pod envanteri (tüm cluster'lar). */
  pods: ClusterPodRow[];
  /** Sorguya yanıt vermeyen Thanos cluster'ları. */
  unreachable: string[];
  /** Span'lerin gördüğü ama Thanos envanterinde olmayan pod'lar. */
  entityOnly: { pod: string; cluster: string }[];
}

export interface InfraCounts {
  pods: number;
  clusters: number;
  /** Faz biliniyor ve çalışmayan pod yok. */
  normal: number;
  /** En az bir pod çalışmıyor. */
  failing: number;
  /** kube-state görünmüyor: pod fazı bilinmiyor. */
  unknown: number;
  unreachable: number;
}

export function infraCounts(inp: InfraSummaryInput): InfraCounts {
  let normal = 0, failing = 0, unknown = 0;
  for (const c of inp.clusters) {
    if (!c.phaseKnown) unknown++;
    else if (c.failing > 0) failing++;
    else normal++;
  }
  return { pods: inp.pods.length, clusters: inp.clusters.length, normal, failing, unknown, unreachable: inp.unreachable.length };
}

/** Üst cümle. Pod yoksa boş dize (cümle çizilmez; tablo kendi durumunu söyler). */
export function infraSentence(inp: InfraSummaryInput, lang: Lang = 'tr'): string {
  const c = infraCounts(inp);
  if (c.pods === 0) return '';
  const head = tf('svcinfra.sum.head', lang, { pods: c.pods, podW: podWord(c.pods, lang), clusters: c.clusters, clW: clusterWord(c.clusters, lang) });
  if (c.failing === 0 && c.unknown === 0 && c.unreachable === 0) {
    return `${head} ${t(c.clusters === 1 ? 'svcinfra.sum.ok1' : 'svcinfra.sum.okN', lang)}`;
  }
  const parts: string[] = [];
  const part = (key: string, n: number) => parts.push(tf(key, lang, { n, clW: clusterWord(n, lang) }));
  if (c.normal > 0) part('svcinfra.sum.normal', c.normal);
  if (c.failing > 0) part('svcinfra.sum.failing', c.failing);
  if (c.unknown > 0) part('svcinfra.sum.unknown', c.unknown);
  if (c.unreachable > 0) part('svcinfra.sum.unreach', c.unreachable);
  return `${head} ${parts.join(', ')}.`;
}

export type AttentionKind = 'notRunning' | 'oom' | 'restarts';
export interface AttentionItem {
  kind: AttentionKind;
  tone: 'err' | 'warn';
  /** Satırın öznesi (pod ya da cluster adı). */
  subject: string;
  /** Pod satırlarında cluster; cluster satırında boş. */
  cluster: string;
  text: string;
}

export const ATTENTION_MAX = 8;

/**
 * Yalnız sapan pod'lar, önem sırasıyla: çalışmayan → OOM → restart (çoktan
 * aza). Bir pod en ağır TEK nedeniyle listelenir. Boş dizi = kutu çizilmez.
 * 2026-11-21 (operatör): yanıt vermeyen cluster (üst cümle + tablo satırı
 * zaten söyler) ve "span'lerde var, Thanos'ta yok" pod'u gürültüydü, çıktı.
 */
export function infraAttention(inp: InfraSummaryInput, lang: Lang = 'tr'): AttentionItem[] {
  const out: AttentionItem[] = [];
  const notRunning: AttentionItem[] = [], oom: AttentionItem[] = [];
  const restarts: (AttentionItem & { n: number })[] = [];
  for (const p of inp.pods) {
    if (p.phase && p.phase !== 'Running' && p.phase !== 'Succeeded') {
      notRunning.push({ kind: 'notRunning', tone: 'err', subject: p.pod, cluster: p.cluster, text: tf('svcinfra.attn.notRunning', lang, { phase: p.phase }) });
    } else if (p.lastTermReason === 'OOMKilled') {
      oom.push({ kind: 'oom', tone: 'err', subject: p.pod, cluster: p.cluster, text: t('svcinfra.attn.oom', lang) });
    } else if (!p.restartsUnknown && (p.restarts ?? 0) > 0) {
      restarts.push({ kind: 'restarts', tone: 'warn', subject: p.pod, cluster: p.cluster, text: tf('svcinfra.attn.restarts', lang, { n: p.restarts ?? 0 }), n: p.restarts ?? 0 });
    }
  }
  const byName = (a: AttentionItem, b: AttentionItem) => a.cluster.localeCompare(b.cluster) || a.subject.localeCompare(b.subject);
  out.push(...notRunning.sort(byName), ...oom.sort(byName));
  out.push(...restarts.sort((a, b) => b.n - a.n || byName(a, b)).map(({ n: _n, ...it }) => it));
  return out;
}

/** Kaynak cümlesi parçası: "3.2 cores (limitin %41'i)" / "… (limit bilinmiyor)". */
export function usagePhrase(used: string, pct: number | null, lang: Lang = 'tr'): { text: string; tone?: 'err' | 'warn' } {
  if (pct == null) return { text: tf('svcinfra.use.unknown', lang, { used }) };
  return { text: tf('svcinfra.use.pct', lang, { used, pct }), tone: pct >= 90 ? 'err' : pct >= 75 ? 'warn' : undefined };
}
