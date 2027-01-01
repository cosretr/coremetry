import type { ClusterPodRow, ClusterNamedSeries } from '@/lib/types';
import type { Threshold } from '@/lib/chart/thresholdLines';
import { t, tf, type Lang } from '@/lib/i18n';
import { podWord } from './infraSummary';
import { isTraceOnly } from './podsMerge';

// infraClusters — v0.10.718 (servis sekmeleri etüdü, Infrastructure dilim 1;
// mockup 3b03fe22 şerh 1-2, operatör onayı 2026-09-13). Thanos pod
// envanterinden cluster satırları ve KPI toplamları: SAF, vitest'li.
//
// Dürüstlük kuralları:
// - faz bilinmiyorsa (kube-state yok) running/failing "bilinmiyor" — 0 değil.
// - limit yalnız EN AZ BİR pod'da geldiyse toplanır; hiç yoksa null (UI
//   "limit bilinmiyor" der, %0 uydurmaz).
// - restarts: tüm pod'lar restartsUnknown ise null; aksi hâlde bilinenlerin
//   toplamı (v0.9.371 sözleşmesi).

export interface PodTotals {
  pods: number;
  phaseKnown: boolean;
  running: number;
  failing: number; // faz var ve Running/Succeeded değil
  cpuCores: number;
  memBytes: number;
  cpuLimitCores: number | null;
  memLimitBytes: number | null;
  /** Limiti bilinen pod'lar ve YALNIZ onların kullanımı: limitsiz pod'un kullanımı paya girmez. */
  cpuLimited: { pods: number; used: number };
  memLimited: { pods: number; used: number };
  restarts: number | null;
  /** En çok yeniden başlayan pod (restarts bilinen). */
  topRestart: { pod: string; restarts: number } | null;
}

export interface InfraClusterRow extends PodTotals {
  cluster: string;
  namespace: string;
}

export function podTotals(rows: ClusterPodRow[]): PodTotals {
  const t: PodTotals = {
    pods: rows.length, phaseKnown: false, running: 0, failing: 0,
    cpuCores: 0, memBytes: 0, cpuLimitCores: null, memLimitBytes: null,
    cpuLimited: { pods: 0, used: 0 }, memLimited: { pods: 0, used: 0 },
    restarts: null, topRestart: null,
  };
  for (const r of rows) {
    t.cpuCores += r.cpuCores;
    t.memBytes += r.memBytes;
    if (r.phase) {
      t.phaseKnown = true;
      if (r.phase === 'Running') t.running++;
      else if (r.phase !== 'Succeeded') t.failing++;
    }
    if (r.cpuLimitCores != null) {
      t.cpuLimitCores = (t.cpuLimitCores ?? 0) + r.cpuLimitCores;
      t.cpuLimited.pods++; t.cpuLimited.used += r.cpuCores;
    }
    if (r.memLimitBytes != null) {
      t.memLimitBytes = (t.memLimitBytes ?? 0) + r.memLimitBytes;
      t.memLimited.pods++; t.memLimited.used += r.memBytes;
    }
    if (!r.restartsUnknown && r.restarts != null) {
      t.restarts = (t.restarts ?? 0) + r.restarts;
      if (!t.topRestart || r.restarts > t.topRestart.restarts) t.topRestart = { pod: r.pod, restarts: r.restarts };
    }
  }
  return t;
}

/** En sık namespace (eşitlikte alfabetik ilk) — useServicePods.dominantNamespace ikizi. */
function dominantNs(rows: ClusterPodRow[]): string {
  const counts = new Map<string, number>();
  for (const r of rows) if (r.namespace) counts.set(r.namespace, (counts.get(r.namespace) ?? 0) + 1);
  let best = '', n = 0;
  for (const [ns, c] of counts) if (c > n || (c === n && ns < best)) { best = ns; n = c; }
  return best;
}

/** Cluster satırları, verilen sırayla (clustersWithPods = ilk görülme sırası). */
export function summarizeInfraClusters(rows: ClusterPodRow[], order: string[]): InfraClusterRow[] {
  return order.map(c => {
    const rs = rows.filter(r => r.cluster === c);
    return { cluster: c, namespace: dominantNs(rs), ...podTotals(rs) };
  });
}

// ── v0.10.2145 — S6 "Nerede çalışıyor": tek tablo ──
// Thanos cluster satırları + yalnız span'lerin gördüğü (entity) cluster'lar +
// yanıt vermeyen cluster'lar. Thanos dışı satırda kaynak / durum SAYISI yoktur:
// hücre boş bırakılmaz, satır bunu yazıyla söyler (whereNote).
export type WhereKind = 'thanos' | 'entityOnly' | 'unreachable';
export type WhereSource = 'thanos' | 'entity' | 'both';
export interface WhereRow extends InfraClusterRow {
  kind: WhereKind;
  /** Pod'ları hangi kaynak görüyor ("Tüm kolonlar"daki Kaynak kolonu). */
  source: WhereSource;
  /** Bu cluster'ın yalnız trace'lerde görülen (durumu bilinmeyen) pod'u. */
  traceOnly: number;
  /** Thanos satırı önbellekten duruyor ama son okuma düştü (bayat sayılar). */
  stale: boolean;
}

export function whereRows(
  thanos: InfraClusterRow[],
  merged: { cluster: string; source: WhereSource; statusKnown?: boolean; thanos?: ClusterPodRow }[],
  unreachable: string[],
): WhereRow[] {
  const down = new Set(unreachable);
  const seenByEntity = new Set(merged.filter(p => p.source !== 'thanos').map(p => p.cluster));
  const counts = new Map<string, number>();
  for (const p of merged) if (isTraceOnly(p)) counts.set(p.cluster, (counts.get(p.cluster) ?? 0) + 1);
  const out: WhereRow[] = thanos.map(r => ({
    ...r, traceOnly: counts.get(r.cluster) ?? 0, kind: 'thanos', source: seenByEntity.has(r.cluster) ? 'both' : 'thanos', stale: down.has(r.cluster),
  }));
  const have = new Set(out.map(r => r.cluster));
  const blank = (cluster: string, pods: number): InfraClusterRow => ({
    cluster, namespace: '', pods, phaseKnown: false, running: 0, failing: 0, cpuCores: 0, memBytes: 0,
    cpuLimitCores: null, memLimitBytes: null, cpuLimited: { pods: 0, used: 0 }, memLimited: { pods: 0, used: 0 },
    restarts: null, topRestart: null,
  });
  for (const [cluster, n] of counts) {
    if (have.has(cluster)) continue;
    out.push({ ...blank(cluster, n), traceOnly: n, kind: down.has(cluster) ? 'unreachable' : 'entityOnly', source: 'entity', stale: false });
    have.add(cluster);
  }
  for (const cluster of unreachable) {
    if (!have.has(cluster)) out.push({ ...blank(cluster, 0), traceOnly: 0, kind: 'unreachable', source: 'thanos', stale: false });
  }
  return out;
}

/** Thanos okumasının hâli: entity satırının cümlesi "görünmüyor"u ancak tarama bittiyse söyler. */
export type ThanosState = 'ok' | 'scanning' | 'none' | 'error';

/** Thanos dışı satırın düz cümlesi (boş hücre yerine). Thanos satırında ''. */
export function whereNote(r: WhereRow, thanos: ThanosState = 'ok', lang: Lang = 'tr'): string {
  if (r.kind === 'thanos') return '';
  const seen = tf('svcinfra.note.seen', lang, { n: r.pods, podW: podWord(r.pods, lang) });
  if (r.kind === 'unreachable') {
    const why = t('svcinfra.note.unreach', lang);
    return r.pods > 0 ? `${seen} · ${why}` : why;
  }
  const key = thanos === 'scanning' ? 'svcinfra.note.scanning' : thanos === 'none' ? 'svcinfra.note.none'
    : thanos === 'error' ? 'svcinfra.note.error' : 'svcinfra.note.absent';
  return `${seen} · ${t(key, lang)}`;
}

/** Durum hücresi: faz metni + (varsa) restart sayısı + bayatlık tek yerde. */
export function whereStatus(r: PodTotals & { stale?: boolean }, lang: Lang = 'tr'): { text: string; tone: 'warn' | 'err' | 'gray' } {
  const st = clusterStatus(r, lang);
  let text = st.text;
  if (r.restarts != null && r.restarts > 0) text += ` · ${tf('svcinfra.st.restarts', lang, { n: r.restarts })}`;
  if (r.stale) return { text: `${text} · ${t('svcinfra.st.stale', lang)}`, tone: st.tone === 'err' ? 'err' : 'warn' };
  return { text, tone: st.tone };
}

/** Durum rozeti metni + tonu (tablo "Durum" hücresi). */
// v0.10.929 (K5) — 'all running' sağlıklı hâl: nötr (gray); ton yalnız failing'de.
export function clusterStatus(p: PodTotals, lang: Lang = 'tr'): { text: string; tone: 'warn' | 'err' | 'gray' } {
  if (!p.phaseKnown) return { text: t('svcinfra.st.unknown', lang), tone: 'gray' };
  if (p.failing === 0) return { text: p.running === p.pods ? t('svcinfra.st.all', lang) : tf('svcinfra.st.running', lang, { r: p.running, n: p.pods }), tone: 'gray' };
  return { text: tf('svcinfra.st.failing', lang, { n: p.failing }), tone: p.failing >= Math.max(1, Math.ceil(p.pods / 2)) ? 'err' : 'warn' };
}

// ── v0.10.719 — Infra dilim 2: kapsam "tümü" iken cluster başına seri ──

/**
 * mergeClusterSeries — her cluster'ın kendi okumasını tek seri listesine
 * birleştirir. Tek hedef: seriler AYNEN (adsız toplam seri MetricArea'nın
 * seriesName'ini alır). Çok hedef: seri adı cluster (adsız toplam) ya da
 * "cluster · ad" (route gibi adlı seriler). Başarısız/bekleyen cluster
 * (null) atlanır — çağıran ayrıca "N cluster okunamadı" der.
 */
export function mergeClusterSeries(
  targets: string[],
  per: (ClusterNamedSeries[] | null | undefined)[],
): ClusterNamedSeries[] {
  if (targets.length <= 1) return per[0] ?? [];
  const out: ClusterNamedSeries[] = [];
  targets.forEach((c, i) => {
    for (const s of per[i] ?? []) out.push({ ...s, name: s.name ? `${c} · ${s.name}` : c });
  });
  return out;
}

/** Pod limit toplamı → tek warn eşik çizgisi; bilinmiyorsa/0 ise çizgi yok. */
export function limitThreshold(limit: number | null, fmt: (n: number) => string): Threshold[] {
  return limit != null && limit > 0 ? [{ value: limit, label: `limit ${fmt(limit)}`, severity: 'warn' }] : [];
}

// ── K8s dışı servis (Windows IIS / Windows servisi) — Host görünümü ─────────
// Fikstür bulgusu: k8s özniteliği olmayan (örnekleri host.name ile anılan)
// servisin Infrastructure sekmesi pod tablosu + Thanos pod adı ipucu
// gösteriyordu. Host listesi entity modelinden (servis → host, /api/entity/
// neighbours); değerler /api/hosts/detail'den. SAF, vitest'li.

export type InfraMode = 'k8s' | 'host' | 'mixed';

/** Hangi görünüm: k8s pod'u varsa k8s (host da varsa ikisi); yalnız host
 *  varsa ve pod taraması bittiyse Host; aksi hâlde bugünkü k8s görünümü. */
export function infraMode(o: { k8sPods: number; hosts: number; podsPending: boolean }): InfraMode {
  if (o.hosts > 0 && o.k8sPods > 0) return 'mixed';
  if (o.hosts > 0 && !o.podsPending) return 'host';
  return 'k8s';
}

/** Entity pod listesinden entity host'u olan örnekleri atar: k8s özniteliği
 *  olmayan servisin örneği host_name ile anılır ve pod satırı gibi gelir.
 *  Karşılaştırma entity host kimliğiyle birebir (bulanık ad yok). */
export function dropHostInstances<T extends { pod: string }>(pods: readonly T[], hosts: readonly string[]): T[] {
  if (hosts.length === 0) return [...pods];
  const hs = new Set(hosts);
  return pods.filter(p => !hs.has(p.pod));
}

/** host: id'lerinden ad (entity kimliği `host:<ad>`; diğer türler atılır). */
export function hostNamesFromIds(ids: readonly string[] | undefined): string[] {
  const out: string[] = [];
  for (const id of ids ?? []) {
    if (id.startsWith('host:') && id.length > 5) out.push(id.slice(5));
  }
  return [...new Set(out)].sort();
}

export interface HostInfraRow {
  host: string;
  os: string;
  runtime: string;
  /** Host düzeyi (system.*) — yoksa null ("—"), 0 uydurulmaz. */
  cpuPct: number | null;
  memPct: number | null;
  memBytes: number | null;
  memTotalBytes: number | null;
  /** Bu servisin süreç metriği (process.* / runtime) o host'ta — yoksa null. */
  procCpuPct: number | null;
  procMemBytes: number | null;
  /** Host detayı henüz gelmedi / okunamadı. */
  pending: boolean;
}

type HostDetailLike = {
  services: { service: string; cpuPct: number; memBytes: number }[];
  trendSource?: 'system' | 'process';
  now?: { cpuPct?: number; memBytes?: number; memPct?: number; memTotalBytes?: number };
};

const nn = (v: number | undefined | null): number | null => (v == null || Number.isNaN(v) ? null : v);

export function hostInfraRows(
  service: string, hosts: readonly string[], details: readonly (HostDetailLike | null | undefined)[],
  rt: { os?: string; runtime?: string },
): HostInfraRow[] {
  return hosts.map((host, i) => {
    const d = details[i];
    const now = d?.trendSource === 'system' ? d.now : undefined;
    const proc = d?.services.find(s => s.service === service);
    return {
      host, os: rt.os ?? '', runtime: rt.runtime ?? '',
      cpuPct: nn(now?.cpuPct), memPct: nn(now?.memPct), memBytes: nn(now?.memBytes), memTotalBytes: nn(now?.memTotalBytes),
      // Host detayının servis satırı CPU metriği yoksa 0 taşır (argMaxIf
      // eşleşmesiz) → 0 "bilinmiyor" sayılır, "%0" uydurulmaz.
      procCpuPct: proc && proc.cpuPct > 0 ? proc.cpuPct : null,
      procMemBytes: proc && proc.memBytes > 0 ? proc.memBytes : null,
      pending: d == null,
    };
  });
}
