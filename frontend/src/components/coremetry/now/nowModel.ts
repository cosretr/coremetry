// nowModel — "Şu an" sayfasının SAF metin ve geometri işlevleri. Kararı (kötüleşti /
// kesildi / düzeldi, başlangıç anı) sunucu verir (internal/api/now_rows.go).
import { t, tf, type Lang } from '@/lib/i18n';
import { absTime, clock } from '@/lib/format/time';
import { durationCoarse } from '@/lib/format/duration';
import { stdMsgView } from '@/lib/problemStandardView';
import type { NowPage, NowRow } from '@/lib/types';

/** "21:14" (unix-ns). */
export const hhmm = (ns: number): string => clock(ns / 1e6).slice(0, 5);

export const nowRowKey = (r: Pick<NowRow, 'service' | 'subjectKind'>): string => `${r.subjectKind ?? ''}|${r.service}`;

/** Bozuk servis cümlesi ancak iki kaynak da okunduysa kurulur. */
export const nowIsComplete = (p: Pick<NowPage, 'partial'>): boolean =>
  !p.partial.includes('problems') && !p.partial.includes('changes');

/** Satırın "ne oluyor" metni: Problem varsa onun manşeti, yoksa değişen ölçü. */
export function nowRowText(r: NowRow, lang: Lang): string {
  const p = r.problems?.[0];
  if (p) {
    const head = stdMsgView(p.headlineMsg, p.headline ?? '', lang).text;
    const own = `${r.service}: `; // servis adı kendi kolonunda
    return (head.startsWith(own) ? head.slice(own.length) : head) || p.title;
  }
  if (r.state === 'lost') return t('now.what.lost', lang);
  return t(r.signal === 'p99' ? 'now.what.p99' : 'now.what.err', lang);
}

/** Ne zamandır: kısa süre + tam saat. Pencere başında zaten bozuksa "en az". */
export function nowSince(r: NowRow, toNs: number, lang: Lang): { text: string; title?: string } {
  if (!r.sinceNs) return { text: '—' };
  const d = durationCoarse((toNs - r.sinceNs) / 1e9, lang);
  return { text: r.sinceEdge ? tf('now.since.atLeast', lang, { d }) : d, title: absTime(r.sinceNs) };
}

const LEAD_NS = 30 * 60 * 1e9;

/** Satırdan açılan sayfanın penceresi: başlangıçtan yarım saat önce → şimdi. */
export function nowRowWindow(r: NowRow, p: Pick<NowPage, 'fromNs' | 'toNs'>): { fromNs: number; toNs: number } {
  return { fromNs: r.sinceNs ? r.sinceNs - LEAD_NS : p.fromNs, toNs: r.endedNs ? r.endedNs + LEAD_NS : p.toNs };
}

export interface NowLaneGeometry { badFrom: number; badTo: number; marks: number[] }

/** Zaman çizgisi, 0..100: bozuk dönem ve yayın anları. */
export function nowLane(r: NowRow, p: Pick<NowPage, 'fromNs' | 'toNs'>): NowLaneGeometry {
  const span = Math.max(1, p.toNs - p.fromNs);
  const x = (ns: number) => Math.min(100, Math.max(0, ((ns - p.fromNs) / span) * 100));
  return {
    badFrom: r.sinceNs ? x(r.sinceNs) : 100,
    badTo: r.endedNs ? x(r.endedNs) : 100,
    marks: (r.releases ?? []).map(x),
  };
}

/** Öncesindeki yayın cümlesi. Bilinmeyen başlangıçta ya da yayınlar okunamadıysa null. */
export function nowChangeText(r: NowRow, p: Pick<NowPage, 'releasesOn' | 'partial'>, lang: Lang): string | null {
  if (r.subjectKind || !p.releasesOn || p.partial.includes('releases')) return null;
  if (r.release && r.sinceNs) {
    const d = durationCoarse((r.sinceNs - r.release.startedAt) / 1e9, lang);
    return tf('now.release.before', lang, { d, v: r.release.version || r.release.workload });
  }
  return r.sinceNs && !r.sinceEdge ? t('now.release.none', lang) : null;
}

/** Süzgeç seçenekleri: listedeki ekipler, tekil ve alfabetik. */
export const nowTeams = (rows: readonly NowRow[]): string[] =>
  [...new Set(rows.map(r => r.team).filter((x): x is string => !!x))].sort((a, b) => a.localeCompare(b));
