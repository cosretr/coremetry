// PodCount — servisin pod sayısı; Genel, İlişkiler ve Metrik › Özellikler aynı yazıyı aynı okumadan
// (/api/services/{ad}/pods) yazar: "3 çalışıyor · aralıkta 6 görüldü".
import { count } from '@/lib/format/number';
import { useLang } from '@/lib/i18n';
import type { ServicePodRow } from '@/lib/types';
import { useS } from './i18n';

/** Çalışma durumu bilinmeyen pod'da phase null. */
export interface PodState { name: string; phase: string | null }
export interface PodTally { seen: number; running: number; stopped: number; unknown: number }

/** Sunucunun satır tavanı (chstore EntitySeenForService LIMIT). */
const SEEN_CAP = 500;

export const podStates = (rows: readonly ServicePodRow[]): PodState[] =>
  rows.map(r => ({ name: r.pod, phase: r.statusKnown && r.phase ? r.phase : null }));

/** SAF — varlık modelinin host'ları pod sayılmaz. Durumu bilinmeyen pod "çalışıyor" da "kapandı" da sayılmaz. */
export function podTally(rows: readonly PodState[], hosts: readonly string[]): PodTally {
  const hs = new Set(hosts);
  const r: PodTally = { seen: 0, running: 0, stopped: 0, unknown: 0 };
  for (const p of rows) {
    if (hs.has(p.name)) continue;
    r.seen++;
    if (p.phase == null) r.unknown++; else if (p.phase === 'Running') r.running++; else r.stopped++;
  }
  return r;
}

export function PodCount({ rows, hosts }: { rows: readonly PodState[]; hosts: readonly string[] }) {
  const s = useS();
  const lang = useLang();
  const p = podTally(rows, hosts);
  if (p.seen === 0) return <>{s('stack.nPods', { n: 0 })}</>;
  const n = (v: number) => count(v, lang);
  const seen = s('pods.seen', { n: n(p.seen) + (p.seen >= SEEN_CAP ? '+' : '') });
  const tip = [s('pods.tipSeen', { n: n(p.seen) }), s('pods.tipRunning', { n: n(p.running) }),
    p.stopped > 0 && s('pods.tipStopped', { n: n(p.stopped) }), p.unknown > 0 && s('pods.tipUnknown', { n: n(p.unknown) })].filter(Boolean).join(' ');
  // Hiçbir pod'un durumu okunamadıysa "0 çalışıyor" denmez.
  return <span title={tip}>{p.unknown < p.seen && <>{s('pods.running', { n: n(p.running) })} <span className="trio-faint">· </span></>}<span className="trio-faint">{seen}</span></span>;
}
