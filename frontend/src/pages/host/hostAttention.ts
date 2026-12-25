// hostAttention — "dikkat" kuralının TEK yeri: Host'lar listesi, sunucu
// sayfası ve node sayfası aynı fonksiyonları çağırır (plan bölüm 3). SAF:
// yalnız düz değer alır, metin üretmez, sorgu bilmez.
//
// Boş dizi = denetlendi, sorun yok. Kaynağı okunamayan alan VERİLMEZ
// (undefined); "denetlenemedi" demek çağıranın işidir: boşla karışmamalı.
import type { Problem } from '@/lib/types';

/** Bu yüzdeden dolu disk dikkat ister. */
export const DISK_ATTENTION_PCT = 85;
/** Son ölçümü bundan eski olanın verisi kesilmiştir. */
export const STALE_AFTER_MS = 5 * 60_000;

export type AttentionKind =
  | 'node_not_ready' | 'pool_stopped' | 'data_stopped' | 'disk_full' | 'node_pressure' | 'node_cordon';

export interface AttentionNote {
  kind: AttentionKind;
  tone: 'err' | 'warn';
  /** Havuz, disk ya da baskı koşulunun adı. */
  name?: string;
  /** Diskte kullanılan yüzde. */
  pct?: number;
  /** data_stopped: son ölçüm (unix ms). */
  lastSeenMs?: number;
}

export interface AttentionInput {
  pools?: readonly { name: string; state: string }[];
  disks?: readonly { name: string; usedPct: number }[];
  node?: { ready?: string; pressure?: readonly string[]; unschedulable?: boolean };
  /** Bilinmiyorsa verilmez. */
  lastSeenMs?: number;
  /** Tazeliğin ölçüldüğü an: canlı sayfada şimdi, geçmiş pencerede pencere sonu. */
  nowMs: number;
}

export const isStale = (lastSeenMs: number, nowMs: number): boolean => nowMs - lastSeenMs > STALE_AFTER_MS;

/** Dikkat notları, önemliden önemsize. Aynı türde verilen sıra korunur (disk: en dolu önce). */
export function attentionNotes(i: AttentionInput): AttentionNote[] {
  const out: AttentionNote[] = [];
  if (i.node?.ready === 'false' || i.node?.ready === 'unknown') {
    out.push({ kind: 'node_not_ready', tone: i.node.ready === 'false' ? 'err' : 'warn' });
  }
  for (const p of i.pools ?? []) if (p.state === 'stopped') out.push({ kind: 'pool_stopped', tone: 'err', name: p.name });
  if (i.lastSeenMs != null && isStale(i.lastSeenMs, i.nowMs)) {
    out.push({ kind: 'data_stopped', tone: 'warn', lastSeenMs: i.lastSeenMs });
  }
  for (const d of [...(i.disks ?? [])].sort((a, b) => b.usedPct - a.usedPct)) {
    if (d.usedPct >= DISK_ATTENTION_PCT) out.push({ kind: 'disk_full', tone: 'warn', name: d.name, pct: d.usedPct });
  }
  for (const c of i.node?.pressure ?? []) out.push({ kind: 'node_pressure', tone: 'warn', name: c });
  if (i.node?.unschedulable) out.push({ kind: 'node_cordon', tone: 'warn' });
  return out;
}

/**
 * Bu host'un açık problemleri: pod'u yazılı Problem yalnız o pod'a, servis
 * Problem'i servisi çalıştıran host'lara aittir. `pods` pod'un kendi adı ya da
 * node'daki pod adlarıdır. own = pod'a yazılmış, inherited = servisinde.
 */
export function openProblemsFor(problems: readonly Problem[], at: { pods: readonly string[]; services: readonly string[] }): { own: Problem[]; inherited: Problem[] } {
  const pods = new Set(at.pods);
  const services = new Set(at.services);
  const own: Problem[] = [];
  const inherited: Problem[] = [];
  for (const p of problems) {
    if (p.status !== 'open') continue;
    if (p.pod) {
      if (pods.has(p.pod)) own.push(p);
    } else if ((!p.kind || p.kind === 'service') && services.has(p.service)) inherited.push(p);
  }
  return { own, inherited };
}
