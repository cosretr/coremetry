// hostUsage — /hosts CPU ve Bellek hücresi: sayı + PAYDASI + kimin sayısı
// olduğu (Host'lar planı dilim 4, operatör onayı 2026-12-25). SAF.
//
// Kaynak sırası: node'un kendi ölçüsü → sunucunun tamamı (system.*) → host'taki
// uygulamaların kendi ölçümü ("uygulamadan"). Pod satırı ASLA system.* göstermez:
// pod içindeki uygulama system.* gönderirse o sayı node'undur.
import type { ClusterNodeRow, HostAppUsage, HostRow } from '@/lib/types';
import { t, tf, type Lang } from '@/lib/i18n';
import { bytesShort } from '@/lib/format/bytes';
import { decimal } from '@/lib/format/number';
import { durationCoarse } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';

export interface HostUsage {
  cpuPct: number | null;
  /** CPU yüzdesinin paydası (çekirdek); bilinmiyorsa null. */
  cores: number | null;
  /** Uygulamanın kendi ölçümü, makinenin tamamı değil. */
  cpuApp: boolean;
  memPct: number | null;
  memUsed: number | null;
  /** memPct'in paydası (bayt) ve ne olduğu. */
  memOf: number | null;
  memOfKind: 'total' | 'heap' | 'limit' | null;
  memApp: boolean;
  /** Pod yalnız node'unun sayılarını gönderiyor: podun kendi ölçümü yok. */
  nodeOnlyNumbers?: boolean;
}

const pos = (v: number | null | undefined): number | null => (v != null && Number.isFinite(v) && v > 0 ? v : null);

export function nodeUsage(n: ClusterNodeRow): HostUsage {
  const pct = n.memPct ?? null;
  return {
    cpuPct: n.cpuPct ?? null, cores: pos(n.cpuCapacityCores), cpuApp: false,
    memPct: pct, memUsed: pos(n.memBytes),
    memOf: pct == null ? null : pos(n.memCapacityBytes), memOfKind: pct != null && pos(n.memCapacityBytes) != null ? 'total' : null, memApp: false,
  };
}

function appUsage(a: HostAppUsage): HostUsage {
  const pct = pos(a.memPct);
  const of = pct == null ? null : pos(a.memLimitBytes);
  return {
    cpuPct: a.hasCpu ? a.cpuPct : null, cores: null, cpuApp: true,
    memPct: pct, memUsed: pos(a.memBytes),
    memOf: of, memOfKind: of == null ? null : a.memLimitKind === 'heap' ? 'heap' : 'limit', memApp: true,
  };
}

const NONE: HostUsage = {
  cpuPct: null, cores: null, cpuApp: false, memPct: null, memUsed: null, memOf: null, memOfKind: null, memApp: false,
};

/** Satırın sayıları. node = satırın kendisi olan node (pod'un koştuğu değil). */
export function usageOf(h: HostRow, pod: boolean, node?: ClusterNodeRow): HostUsage {
  const own: HostAppUsage = { ...h, hasCpu: h.hasCpu !== false };
  if (pod) {
    if (!h.hostLevel) return appUsage(own);
    return h.app && (h.app.hasCpu || h.app.memBytes > 0) ? appUsage(h.app) : { ...NONE, nodeOnlyNumbers: true };
  }
  // Host düzeyi okuması olmayan (ya da susmuş) host'ta makinenin değeri node'dan gelir.
  if (node && (h.memTotalBytes == null || !h.up)) return nodeUsage(node);
  if (!h.hostLevel) return appUsage(own);
  const a = h.app;
  // system.* yalnız birini verdiyse öteki hâlâ uygulamaların toplamıdır.
  const cpuApp = !!a?.hasCpu && a.cpuPct === h.cpuPct;
  const memApp = !!a && a.memBytes > 0 && a.memBytes === h.memBytes && h.memTotalBytes == null;
  const mem = memApp ? appUsage(a) : undefined;
  const pct = pos(h.memPct);
  return {
    cpuPct: h.hasCpu === false ? null : h.cpuPct, cores: pos(node?.cpuCapacityCores), cpuApp,
    memPct: mem ? mem.memPct : pct, memUsed: pos(h.memBytes),
    memOf: mem ? mem.memOf : pct == null ? null : pos(h.memTotalBytes),
    memOfKind: mem ? mem.memOfKind : pct != null && pos(h.memTotalBytes) != null ? 'total' : null,
    memApp,
  };
}

export interface UsageCell {
  /** '' = değer yok ("—"). */
  main: string;
  rest: string;
  title?: string;
  tone?: 'err' | 'warn';
}

const pctText = (v: number, lang: Lang) => percent(v, lang, { from: 'pct', digits: v > 0 && v < 1 ? 1 : 0 });
const pctTone = (v: number | null): UsageCell['tone'] => (v == null ? undefined : v > 85 ? 'err' : v > 60 ? 'warn' : undefined);

/** lastSec: susmuş satırda son verinin yaşı (sn); eski değer güncelmiş gibi yazılmaz. */
function silentCell(value: string, lastSec: number, lang: Lang): UsageCell {
  return { main: '', rest: '', title: value ? tf('hosts.last', lang, { since: durationCoarse(lastSec, lang), value }) : t('hosts.noMetric', lang) };
}

function noValue(u: HostUsage, lang: Lang): UsageCell {
  return { main: '', rest: '', title: t(u.nodeOnlyNumbers ? 'hosts.nodeNumbers' : 'hosts.noMetric', lang) };
}

export function cpuCell(u: HostUsage, lastSec: number | null, lang: Lang): UsageCell {
  if (u.cpuPct == null) return noValue(u, lang);
  const main = pctText(u.cpuPct, lang);
  if (lastSec != null) return silentCell(main, lastSec, lang);
  return {
    main,
    rest: u.cores != null ? `/ ${tf('hosts.cores', lang, { n: decimal(u.cores, lang) })}` : u.cpuApp ? `· ${t('hosts.fromApp', lang)}` : '',
    title: u.cpuApp ? t('hosts.fromApp.title', lang) : undefined,
    tone: pctTone(u.cpuPct),
  };
}

export function memCell(u: HostUsage, lastSec: number | null, lang: Lang): UsageCell {
  const used = u.memUsed == null ? '' : bytesShort(u.memUsed, lang);
  if (u.memPct == null && !used) return noValue(u, lang);
  const main = u.memPct == null ? used : pctText(u.memPct, lang);
  if (lastSec != null) return silentCell(main, lastSec, lang);
  const of = u.memOf == null ? '' : bytesShort(u.memOf, lang);
  const rest = u.memOfKind === 'heap' ? `/ ${of} heap`
    : u.memOfKind === 'limit' ? `/ ${tf('hosts.limit', lang, { size: of })}`
      : u.memOfKind === 'total' ? `/ ${of}`
        : u.memApp ? `· ${t('hosts.fromApp', lang)}` : '';
  const title = u.memOfKind === 'heap' ? tf('hosts.heap.title', lang, { used })
    : [used && u.memPct != null ? tf('hosts.used', lang, { used }) : '', u.memApp ? t('hosts.fromApp.title', lang) : ''].filter(Boolean).join(' ');
  return { main, rest, title: title || undefined, tone: pctTone(u.memPct) };
}
