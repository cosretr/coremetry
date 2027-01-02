// hostAttention — "dikkat" kuralının TEK yeri: Host'lar listesi, sunucu, node
// ve pod sayfası aynı fonksiyonları çağırır (plan bölüm 3). SAF: yalnız düz
// değer alır, metin üretmez, sorgu bilmez. Kısa sözcükler hostAttentionText'te,
// listenin hücresi ve cümlesi hostListAttention'da.
//
// Boş dizi = denetlendi, sorun yok. Kaynağı okunamayan alan VERİLMEZ
// (undefined); "denetlenemedi" demek çağıranın işidir: boşla karışmamalı.

/** Bu yüzdeden dolu disk dikkat ister (sunucuda hostDiskWarnPct). */
export const DISK_ATTENTION_PCT = 85;
/** Bu yüzdeden dolu disk kırmızıdır. */
const DISK_CRITICAL_PCT = 95;
/** Disk doluluğunun tek renk kuralı: karo, tablo, cümle ve liste notu. */
export const diskTone = (pct: number): 'err' | 'warn' | undefined => (pct >= DISK_CRITICAL_PCT ? 'err' : pct >= DISK_ATTENTION_PCT ? 'warn' : undefined);
/** Son ölçümü bu kadar ya da daha eski olanın verisi kesilmiştir (sunucuda hostsRecentWindow). */
export const STALE_AFTER_MS = 5 * 60_000;
/** Node'un kök diski `disks` içinde bu adla verilir. */
export const ROOT_DISK = '/';

const CALM_PCT = 60;
const HIGH_PCT = 85;
/** CPU / bellek yüzdesi: %60'a kadar rahat, %85'in üstü yüksek (kırmızı), arası sarı. */
export const isCalm = (pct: number): boolean => pct <= CALM_PCT;
export const isHigh = (pct: number): boolean => pct > HIGH_PCT;
export const usageTone = (pct: number): 'err' | 'warn' | undefined => (isHigh(pct) ? 'err' : isCalm(pct) ? undefined : 'warn');

export type AttentionKind =
  | 'node_not_ready' | 'pool_stopped' | 'service_failed' | 'data_stopped' | 'disk_full' | 'node_pressure' | 'node_cordon';

export interface AttentionNote {
  kind: AttentionKind;
  tone: 'err' | 'warn';
  /** Havuz, servis, disk ya da baskı koşulunun adı. */
  name?: string;
  /** Diskte kullanılan yüzde. */
  pct?: number;
  /** data_stopped: son ölçüm (unix ms). */
  lastSeenMs?: number;
}

export interface AttentionInput {
  pools?: readonly { name: string; state: string }[];
  /** Hatayla durmuş Windows servislerinin adları; hangisinin dikkat istediğine sunucu karar verir. */
  services?: readonly string[];
  disks?: readonly { name: string; usedPct: number }[];
  node?: { ready?: string; pressure?: readonly string[]; unschedulable?: boolean };
  /** Bilinmiyorsa verilmez. */
  lastSeenMs?: number;
  /** Sunucu aynı sınırı uyguladı ve verinin kesildiğini söyledi (listenin `up` alanı). */
  silent?: boolean;
  /** Tazeliğin ölçüldüğü an: canlı sayfada şimdi, geçmiş pencerede pencere sonu. */
  nowMs: number;
}

export const isStale = (lastSeenMs: number, nowMs: number): boolean => nowMs - lastSeenMs >= STALE_AFTER_MS;

/** Dikkat notları, önemliden önemsize. Aynı türde verilen sıra korunur (disk: en dolu önce). */
export function attentionNotes(i: AttentionInput): AttentionNote[] {
  const out: AttentionNote[] = [];
  if (i.node?.ready === 'false' || i.node?.ready === 'unknown') {
    out.push({ kind: 'node_not_ready', tone: i.node.ready === 'false' ? 'err' : 'warn' });
  }
  for (const p of i.pools ?? []) if (p.state === 'stopped') out.push({ kind: 'pool_stopped', tone: 'err', name: p.name });
  for (const name of i.services ?? []) out.push({ kind: 'service_failed', tone: 'warn', name });
  if (i.silent || (i.lastSeenMs != null && isStale(i.lastSeenMs, i.nowMs))) {
    out.push({ kind: 'data_stopped', tone: 'warn', lastSeenMs: i.lastSeenMs });
  }
  for (const d of [...(i.disks ?? [])].sort((a, b) => b.usedPct - a.usedPct)) {
    const tone = diskTone(d.usedPct);
    if (tone) out.push({ kind: 'disk_full', tone, name: d.name, pct: d.usedPct });
  }
  for (const c of i.node?.pressure ?? []) out.push({ kind: 'node_pressure', tone: 'warn', name: c });
  if (i.node?.unschedulable) out.push({ kind: 'node_cordon', tone: 'warn' });
  return out;
}

/** Kuralın Problem'den okuduğu alanlar; tam satır ve ince liste satırı (HostProblem) ikisi de uyar. */
export interface ProblemRef { service: string; pod?: string; status?: string; kind?: string }
export interface ProblemIndex<P> { byPod: Map<string, P[]>; byService: Map<string, P[]> }

/** Pod'u yazılı Problem yalnız o pod'undur; servis Problem'i servisi çalıştıran host'larındır; ötekiler (db, kuyruk…) hiçbirinin. */
export function indexProblems<P extends ProblemRef>(problems: readonly P[]): ProblemIndex<P> {
  const ix: ProblemIndex<P> = { byPod: new Map(), byService: new Map() };
  const add = (m: Map<string, P[]>, k: string, p: P) => { const l = m.get(k); if (l) l.push(p); else m.set(k, [p]); };
  for (const p of problems) {
    if (p.status === 'resolved') continue; // üstlenilmiş Problem de açıktır
    if (p.pod) add(ix.byPod, p.pod, p);
    else if (!p.kind || p.kind === 'service') add(ix.byService, p.service, p);
  }
  return ix;
}

/** Problem pod'un yalnız ADINI taşır; ad başka namespace ya da cluster'da da olabilir. */
export interface PodAt {
  name: string;
  /** Bu pod'da çalıştığı bilinen servisler; bilinmiyorsa boş. */
  services?: readonly string[];
  /** Aynı adda başka pod olduğu biliniyor. */
  shared?: boolean;
}

/**
 * Bu host'un açık problemleri. `pods` pod'un kendisi ya da node'daki pod'lardır.
 * own = pod'a yazılmış, inherited = servisinde. Başka bir servise yazılmış
 * problem aynı adlı BAŞKA pod'undur, sayılmaz. nameOnly = own içinde yalnız ada
 * dayananlar; ekran bunu söyler.
 */
export function problemsAt<P extends ProblemRef>(ix: ProblemIndex<P>, at: { pods: readonly PodAt[]; services: readonly string[] }): { own: P[]; inherited: P[]; nameOnly: P[] } {
  const own = new Map<P, boolean>();
  for (const pod of at.pods) {
    const known = (pod.services?.length ?? 0) > 0;
    for (const p of ix.byPod.get(pod.name) ?? []) {
      if (known && p.service && !pod.services!.includes(p.service)) continue;
      own.set(p, (own.get(p) ?? true) && (!known || !p.service || !!pod.shared));
    }
  }
  return {
    own: [...own.keys()],
    inherited: [...new Set(at.services)].flatMap(n => ix.byService.get(n) ?? []),
    nameOnly: [...own].filter(([, only]) => only).map(([p]) => p),
  };
}
