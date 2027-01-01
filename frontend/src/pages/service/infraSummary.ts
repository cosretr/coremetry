import type { ClusterPodRow } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { trPoss, trPossGen } from '@/lib/trSuffix';
import { isTraceOnly, knownPods, type MergedPodRow } from './podsMerge';

/** "pod" / "pods", "cluster" / "clusters" — EN tekil / çoğul; TR ikisi aynı. */
export const podWord = (n: number, lang: Lang) => t(n === 1 ? 'svcinfra.word.pod.one' : 'svcinfra.word.pod.other', lang);
export const clusterWord = (n: number, lang: Lang) => t(n === 1 ? 'svcinfra.word.cluster.one' : 'svcinfra.word.cluster.other', lang);

// infraSummary — Altyapı › Pod'lar'ın üst cümlesi, "Dikkat isteyenler" ve limit
// payı (v0.10.2144; 2027-01-01 operatör onaylı yerleşim: docs/frontend/mockups/
// servis-podlar-once-sonra.html). Yalnız ZATEN yüklü yanıtlardan. SAF, vitest'li.
//
// Dürüstlük: cümle, toplamlar, cluster satırı ve pod tablosu AYNI kümeyi sayar
// (podsMerge.knownPods + yalnız trace'lerde görülenler). Faz bilinmiyorsa
// "çalışıyor" DENMEZ; yanıt vermeyen cluster ayrı söylenir; restart ya da limit
// bilinmiyorsa sapma uydurulmaz.

/** Limitin bu yüzdesinden sonrası uyarı / hata (kutu, hücre, Dikkat listesi aynı eşikte). */
export const USAGE_WARN_PCT = 75;
export const USAGE_ERR_PCT = 90;

export function usageTone(pct: number | null): 'err' | 'warn' | undefined {
  if (pct == null) return undefined;
  return pct >= USAGE_ERR_PCT ? 'err' : pct >= USAGE_WARN_PCT ? 'warn' : undefined;
}

/** Kullanım / limit yüzdesi; kullanım ya da limit bilinmiyorsa null (%0 uydurulmaz). */
export function pctOfLimit(used: number | undefined, limit: number | null | undefined): number | null {
  if (used == null || limit == null || limit <= 0) return null;
  return Math.round((used / limit) * 100);
}

/** CPU hep çekirdek: "0,42", "6,58", "12,3"; çok küçükse "<0,01" (0 değil). */
export function coresText(v: number, lang: Lang): string {
  if (v > 0 && v < 0.01) return `<${fixed(0.01, 2, lang)}`;
  return fixed(v, v < 10 ? 2 : 1, lang);
}

/** "limitin %24'ü" / "24% of limit"; TR ek sayıya göre. */
export function limitShare(pct: number, lang: Lang, key = 'svcinfra.use.pct'): string {
  return tf(key, lang, { pct: lang === 'tr' ? `%${trPoss(pct)}` : percent(pct, lang, { from: 'pct', digits: 0 }) });
}

export interface InfraSummaryInput {
  /** Durumu Thanos'tan bilinen pod'lar (podsMerge.knownPods), tüm cluster'lar. */
  pods: ClusterPodRow[];
  /** Yalnız trace'lerde görülen pod sayısı (durumu bilinmiyor). */
  traceOnly: number;
  /** Cluster adı eşlenmemiş, adı bilinen bir pod'la aynı olanlar (podsMerge.traceOnlyCounts). */
  unmapped?: number;
  /** Sorguya yanıt vermeyen Thanos cluster'ları. */
  unreachable: string[];
}

export interface InfraCounts {
  pods: number;
  clusters: number;
  running: number;
  /** Faz biliniyor ve Running / Succeeded değil. */
  failing: number;
  /** failing'in hepsi Pending. */
  allPending: boolean;
  succeeded: number;
  /** Faz yok (kube-state görünmüyor). */
  unknown: number;
  /** Yanıt vermeyen ve satırı da olmayan cluster. */
  unreachable: number;
  /** Yanıt vermeyen ama önceki okumadan satırı duran cluster. */
  stale: number;
}

const isFailing = (p: ClusterPodRow) => !!p.phase && p.phase !== 'Running' && p.phase !== 'Succeeded';

export function infraCounts(inp: InfraSummaryInput): InfraCounts {
  const cl = new Set(inp.pods.map(p => p.cluster));
  const failing = inp.pods.filter(isFailing);
  const stale = inp.unreachable.filter(c => cl.has(c)).length;
  return {
    pods: inp.pods.length, clusters: cl.size,
    running: inp.pods.filter(p => p.phase === 'Running').length,
    failing: failing.length, allPending: failing.length > 0 && failing.every(p => p.phase === 'Pending'),
    succeeded: inp.pods.filter(p => p.phase === 'Succeeded').length,
    unknown: inp.pods.filter(p => !p.phase).length,
    unreachable: inp.unreachable.length - stale, stale,
  };
}

/**
 * Üst cümle ("14 podun 13'ü çalışıyor, 1'i başlayamıyor") + sayıyı eksik kılan ne
 * varsa (yalnız trace'lerde görülenler, yanıt vermeyen cluster) ayrı cümleler.
 * Hiç pod yoksa boş (tablo kendi durumunu söyler).
 */
export function infraSentence(inp: InfraSummaryInput, lang: Lang = 'tr'): { head: string; notes: string[] } {
  const c = infraCounts(inp);
  const tr = lang === 'tr';
  const num = (n: number) => count(n, lang);
  const poss = (n: number) => (tr ? trPoss(n) : num(n));
  const gen = (n: number) => (tr ? trPossGen(n) : num(n));
  const notes: string[] = [];
  const seen = { n: num(inp.traceOnly), podW: podWord(inp.traceOnly, lang) };
  if (c.unreachable > 0) notes.push(tf('svcinfra.sum.unreach', lang, { n: num(c.unreachable), clW: clusterWord(c.unreachable, lang) }));
  if (c.stale > 0) notes.push(tf('svcinfra.sum.stale', lang, { n: num(c.stale), clW: clusterWord(c.stale, lang) }));
  if (c.pods === 0) {
    return inp.traceOnly > 0 ? { head: tf('svcinfra.sum.traceOnlyHead', lang, seen), notes } : { head: '', notes: [] };
  }
  if (inp.traceOnly > 0) notes.unshift(tf('svcinfra.sum.traceOnly', lang, seen));
  if (inp.unmapped) notes.push(tf('svcinfra.sum.unmapped', lang, { n: num(inp.unmapped), podW: podWord(inp.unmapped, lang) }));
  const where = c.clusters > 1 ? tf('svcinfra.sum.where', lang, { n: num(c.clusters) }) : '';
  const vars = { pods: num(c.pods), podW: podWord(c.pods, lang), where };
  if (c.unknown === c.pods) return { head: tf('svcinfra.sum.allUnknown', lang, vars), notes };
  if (c.running === c.pods) return { head: tf(c.pods === 1 ? 'svcinfra.sum.one' : 'svcinfra.sum.all', lang, vars), notes };
  const failKey = c.allPending ? 'pending' : 'failing';
  if (c.pods === 1 && c.failing === 1) return { head: tf(`svcinfra.sum.one.${failKey}`, lang, vars), notes };
  const parts: string[] = [];
  if (c.running > 0) parts.push(tf('svcinfra.sum.part.running', lang, { n: poss(c.running) }));
  if (c.failing > 0) parts.push(tf(`svcinfra.sum.part.${failKey}`, lang, { n: poss(c.failing) }));
  if (c.succeeded > 0) parts.push(tf('svcinfra.sum.part.done', lang, { n: poss(c.succeeded) }));
  if (c.unknown > 0) parts.push(tf('svcinfra.sum.part.unknown', lang, { n: gen(c.unknown) }));
  return { head: tf('svcinfra.sum.of', lang, { ...vars, parts: parts.join(', ') }), notes };
}

export type AttentionKind = 'notRunning' | 'oom' | 'usage' | 'restarts';
export interface AttentionItem {
  kind: AttentionKind;
  tone: 'err' | 'warn';
  subject: string;
  cluster: string;
  namespace: string;
  /** Rozet: "Pending", "OOMKilled", "4 restart", "CPU limitinin %95'i". */
  badge: string;
  /** Aynı nedenin düz cümlesi (rozetin balonu). */
  text: string;
}

export const ATTENTION_MAX = 6;

/** Pod'un tek nedeni ve önem sırası (0 en ağır); sapma yoksa null. Dikkat listesi ve
 *  tablonun "önce sorunlular" sırası aynı kaynaktan. Limit payı hem CPU hem bellek
 *  eşiği geçtiyse, ya da pod restart da ettiyse ikisi de rozette yazar. */
export function podIssue(p: ClusterPodRow, lang: Lang = 'tr'): (Omit<AttentionItem, 'subject' | 'cluster' | 'namespace'> & { rank: number; n: number }) | null {
  if (isFailing(p)) {
    return { rank: 0, n: 0, kind: 'notRunning', tone: 'err', badge: p.phase!, text: tf('svcinfra.attn.notRunning', lang, { phase: p.phase! }) };
  }
  if (p.lastTermReason === 'OOMKilled') return { rank: 1, n: 0, kind: 'oom', tone: 'err', badge: 'OOMKilled', text: t('svcinfra.attn.oom', lang) };
  const restarts = p.restartsUnknown ? 0 : p.restarts ?? 0;
  const near = ([['svcinfra.attn.cpu', pctOfLimit(p.cpuCores, p.cpuLimitCores)], ['svcinfra.attn.mem', pctOfLimit(p.memBytes, p.memLimitBytes)]] as const)
    .filter((x): x is readonly [typeof x[0], number] => usageTone(x[1]) != null);
  const rs = restarts > 0 ? { badge: tf('svcinfra.st.restarts', lang, { n: count(restarts, lang) }), text: tf('svcinfra.attn.restarts', lang, { n: count(restarts, lang) }) } : null;
  if (near.length === 0) return rs && { rank: 3, n: restarts, kind: 'restarts', tone: 'warn', ...rs };
  const top = Math.max(...near.map(x => x[1]));
  const tone = usageTone(top)!;
  const use = near.map(([k, pct]) => limitShare(pct, lang, k));
  const byUse = { kind: 'usage' as const, tone, badge: [...use, ...(rs ? [rs.badge] : [])].join(' · '), text: [...use, ...(rs ? [rs.text] : [])].join(' · ') };
  if (tone === 'err') return { rank: 2, n: top, ...byUse };
  return rs
    ? { rank: 3, n: restarts, kind: 'restarts', tone, badge: [rs.badge, ...use].join(' · '), text: [rs.text, ...use].join(' · ') }
    : { rank: 4, n: top, ...byUse };
}

/**
 * Yalnız sapan pod'lar, önem sırasıyla: çalışmayan → OOM → limitine dayanmış
 * (≥%90) → restart (çoktan aza) → limitine yaklaşan (≥%75). Her pod tek satır.
 * 2026-11-21 (operatör): yanıt vermeyen cluster ve "Thanos'ta yok" pod'u girmez.
 */
export function infraAttention(pods: ClusterPodRow[], lang: Lang = 'tr'): AttentionItem[] {
  return pods.flatMap(p => { const i = podIssue(p, lang); return i ? [{ ...i, subject: p.pod, cluster: p.cluster, namespace: p.namespace }] : []; })
    .sort((a, b) => a.rank - b.rank || b.n - a.n || a.cluster.localeCompare(b.cluster) || a.subject.localeCompare(b.subject) || a.namespace.localeCompare(b.namespace))
    .map(({ rank: _r, n: _n, ...it }) => it);
}

/** Limit çizgisi yalnız kullanım (şimdi ya da grafiğin tepesi) limite yakınsa: uzaktaki limit grafiği ezer, yazıda durur. */
export function limitLineNeeded(limit: number | null, now: number, series: { points: { value: number }[] }[]): boolean {
  if (limit == null || limit <= 0) return false;
  let top = now;
  for (const s of series) for (const p of s.points) if (p.value > top) top = p.value;
  return (top / limit) * 100 >= USAGE_WARN_PCT;
}

/** Önce sorunlular (Dikkat listesiyle aynı önem sırası), sonra CPU, sonra ad. SAF. */
export function problemsFirst(rows: MergedPodRow[]): MergedPodRow[] {
  const rank = new Map(rows.map(r => {
    const i = isTraceOnly(r) ? null : podIssue(knownPods([r])[0]);
    return [r.key, { rank: isTraceOnly(r) ? 9 : i?.rank ?? 8, n: i?.n ?? 0 }];
  }));
  return [...rows].sort((a, b) => {
    const x = rank.get(a.key)!, y = rank.get(b.key)!;
    return x.rank - y.rank || y.n - x.n || (b.cpuCores ?? -1) - (a.cpuCores ?? -1) || a.pod.localeCompare(b.pod);
  });
}
