// serverPage — sunucu sayfasının cümlesi, karo değerleri ve "toplanmayanlar"
// satırı: SAF yardımcılar (operatör onayı 2026-12-25; mockup hostlar-sayfasi).
//
// Cümle yalnız ÖLÇÜLENİ söyler: "rahat" sözü ölçümü olan parçalar içindir,
// okunamayan kaynak adıyla yazılır. Dikkat kuralı hostAttention'da.
import type { HostNow, HostService, HostStack, HostStackPart, SpanMetricSeries } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { count } from '@/lib/format/number';
import { durationSec } from '@/lib/format/duration';
import { agoTime } from '@/lib/format/time';
import { attentionNotes, isCalm, isHigh, STALE_AFTER_MS } from './hostAttention';
import { shortList } from './hostStackView';

/** Sayfanın ilk cümlesi: kalın baş + gerisi. */
export interface PageSentence { lead: string; rest: string[]; tone?: 'err' | 'warn' }

/** "a, b ve c". */
export function joinAnd(parts: readonly string[], lang: Lang): string {
  if (parts.length < 2) return parts[0] ?? '';
  return `${parts.slice(0, -1).join(', ')} ${t('hostsrv.and', lang)} ${parts[parts.length - 1]}`;
}

export interface ServerSentenceInput {
  /** undefined = bölümler okunamadı. */
  stack?: HostStack;
  /** Windows servisleri; undefined = gelmedi ya da okunamadı. */
  services?: readonly HostService[];
  now?: HostNow;
  /** CPU / bellek okunamadı. */
  detailFailed: boolean;
  /** CPU / bellek sunucunun toplamı mı; false = yalnız servis süreçleri ya da hiç yok. */
  hostLevel: boolean;
  /** Süreç ölçümü var mı. */
  hasProcess: boolean;
  /** Metriğin son ölçümü (ms). */
  lastMetricMs?: number;
  /** Pencere sonu (ms). */
  toMs: number;
  /** Sunucunun ölçümü kesildi ama servis süreçleri ölçüm göndermeyi sürdürüyor. */
  processLive?: boolean;
}

/** Dikkat isteyen servislerin görünen adları. */
export const alarmingServices = (services: readonly HostService[] | undefined): string[] => (services ?? []).filter(s => s.alarming).map(s => s.display);

const FAIL_IN_SENTENCE: readonly HostStackPart[] = ['iis', 'disks', 'windows'];

export function serverSentence(i: ServerSentenceInput, lang: Lang): PageSentence {
  const pools = i.stack?.iis?.pools ?? [];
  const disks = i.stack?.disks ?? [];
  const failed = alarmingServices(i.services);
  const notes = attentionNotes({ pools, disks, services: failed, lastSeenMs: i.lastMetricMs, nowMs: i.toMs });
  const said: string[] = [];
  const stopped = pools.filter(p => p.state === 'stopped');
  if (stopped.length === 1) {
    const p = stopped[0];
    const dur = p.sinceSec == null ? '' : durationSec(p.sinceSec, lang);
    const since = dur && p.sinceAtLeast ? tf('hostsrv.atLeast', lang, { since: dur }) : dur;
    const head = since ? tf('hostsrv.poolSince', lang, { pool: p.name, since }) : tf('hostsrv.pool', lang, { pool: p.name });
    said.push(head + (p.rejected != null && p.rejected >= 1 ? tf('hostsrv.rejected', lang, { n: count(p.rejected, lang) }) : '') + '.');
  } else if (stopped.length > 1) {
    said.push(tf('hoststack.note.pools', lang, { count: stopped.length, names: shortList(stopped.map(p => p.name)) }));
  }
  if (failed.length > 0) {
    said.push(failed.length === 1 ? tf('hostsrv.svcFailed', lang, { name: failed[0] })
      : tf('hostsrv.svcsFailed', lang, { count: failed.length, names: shortList(failed) }));
  }
  const stale = notes.find(n => n.kind === 'data_stopped');
  if (stale) said.push(tf(i.processLive ? 'hostsrv.hostStopped' : 'hostsrv.dataStopped', lang, { ago: agoTime((stale.lastSeenMs ?? 0) * 1e6, lang) }));
  for (const n of notes) {
    if (n.kind !== 'disk_full') continue;
    const free = disks.find(d => d.name === n.name)?.freeBytes;
    said.push(tf('hostsrv.disk', lang, { disk: n.name ?? '', pct: percent(n.pct, lang, { from: 'pct', digits: 0 }), free: bytes(free, lang) }));
  }

  const rest: string[] = [];
  const others = pools.length - stopped.length;
  if (stopped.length > 0 && others > 0 && pools.every(p => ['stopped', 'running', 'idle'].includes(p.state))) {
    rest.push(tf('hostsrv.otherPools', lang, { n: count(others, lang) }));
  }
  const cpu = i.hostLevel && !stale ? i.now?.cpuPct : undefined;
  const mem = i.hostLevel && !stale ? i.now?.memPct : undefined;
  if (cpu != null && isHigh(cpu)) said.push(tf('hostsrv.cpuHigh', lang, { pct: percent(cpu, lang, { from: 'pct', digits: 0 }) }));
  if (mem != null && isHigh(mem)) said.push(tf('hostsrv.memHigh', lang, { pct: percent(mem, lang, { from: 'pct', digits: 0 }) }));

  const calm: string[] = [];
  if (cpu != null && isCalm(cpu)) calm.push(t('hostsrv.calm.cpu', lang));
  if (mem != null && isCalm(mem)) calm.push(t('hostsrv.calm.mem', lang));
  if (!stale && disks.length > 0 && !notes.some(n => n.kind === 'disk_full')) calm.push(t('hostsrv.calm.disk', lang));
  if (calm.length) rest.push(tf('hostsrv.calm', lang, { parts: joinAnd(calm, lang) }));

  const unread: string[] = [];
  if (i.detailFailed) unread.push(t('hostsrv.part.cpuMem', lang));
  if (!i.stack) unread.push(t('hostsrv.part.stack', lang));
  else for (const f of FAIL_IN_SENTENCE) if (i.stack.failed?.includes(f)) unread.push(t(`hostsrv.part.${f}`, lang));
  if (unread.length) rest.push(tf('hostsrv.unread', lang, { names: joinAnd(unread, lang) }));

  const measured = i.hostLevel || disks.length > 0 || !!i.stack?.iis || !!i.stack?.windows;
  if (!i.detailFailed && i.stack && !i.hostLevel && i.hasProcess) rest.push(t('hostsrv.processOnly', lang));
  if (said.length > 0) return { lead: said[0], rest: [...said.slice(1), ...rest], tone: notes[0]?.tone ?? 'warn' };
  if (!measured) {
    if (unread.length) return { lead: t('hostsrv.notChecked', lang), rest };
    return i.hasProcess ? { lead: t('hostsrv.processLead', lang), rest: [] } : { lead: t('hostsrv.noMetrics', lang), rest: [] };
  }
  // Ajanlı sunucuda disk ve havuz beklenir: gelmiyorsa denetlenmemiştir, "sorun yok" kapsamına girmez.
  const unreadParts = i.stack?.failed ?? [];
  const absent = [
    ...(i.stack?.kind && disks.length === 0 && !unreadParts.includes('disks') ? [t('hostsrv.part.disks', lang)] : []),
    ...(i.stack?.kind === 'iis' && pools.length === 0 && !unreadParts.includes('iis') ? [t('hostsrv.part.iis', lang)] : []),
  ];
  if (absent.length) rest.push(tf('hostsrv.absent', lang, { names: joinAnd(absent, lang) }));
  return { lead: t(unread.length + absent.length ? 'hostsrv.fineRead' : 'hostsrv.fine', lang), rest };
}

/**
 * Serilerin pencere sonundaki değerlerinin toplamı. Bitmiş seri (durmuş site,
 * kaldırılmış havuz) SAYILMAZ: son noktası o serinin adımına göre eskiyse
 * düşer. Hiç güncel seri yoksa null.
 */
export function currentSum(series: readonly SpanMetricSeries[], toNs: number): number | null {
  let sum: number | null = null;
  for (const s of series) {
    const n = s.points.length;
    if (n === 0) continue;
    const last = s.points[n - 1];
    const step = n > 1 ? last.time - s.points[n - 2].time : 0;
    if (toNs - last.time > Math.max(STALE_AFTER_MS * 1e6, 2 * step)) continue;
    sum = (sum ?? 0) + last.value;
  }
  return sum;
}

export const hasData = (s: readonly SpanMetricSeries[] | undefined): boolean => !!s?.some(x => x.points.length > 0);

/** Verisi gelmediği için çizilmeyen bölümler + hiç toplanmayanlar. */
export function missingParts(stack: HostStack, i: { hostLevel: boolean }, lang: Lang): string[] {
  const failed = new Set(stack.failed ?? []);
  const out: string[] = [];
  const add = (part: HostStackPart, absent: boolean) => { if (absent && !failed.has(part)) out.push(t(`hostsrv.part.${part}`, lang)); };
  if (!i.hostLevel) out.push(t('hostsrv.part.hostCpuMem', lang));
  add('disks', stack.disks.length === 0);
  if (stack.kind && stack.disks.length > 0) add('diskLatency', !stack.disks.some(d => d.readMs != null || d.writeMs != null));
  add('diskIO', !hasData(stack.diskIO));
  add('network', !hasData(stack.network));
  if (stack.kind) add('windows', !stack.windows);
  out.push(t('hostsrv.part.uptime', lang), t('hostsrv.part.processes', lang));
  if (stack.kind === 'iis') out.push(t('hostsrv.part.http', lang));
  out.push(t('hostsrv.part.connections', lang));
  return out;
}

/** Okunamayan bölümlerin adları (hepsi). */
export const failedParts = (stack: Pick<HostStack, 'failed'> | null | undefined, lang: Lang, detail?: { failed?: string[] } | null): string[] =>
  [...(detail?.failed ?? []), ...(stack?.failed ?? [])].map(f => t(`hostsrv.part.${f}`, lang));
