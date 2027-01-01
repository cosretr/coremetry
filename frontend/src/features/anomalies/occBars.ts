// occBars — 2026-12-31 (operatör: "occurrences grafiği kötü", "uzun süreli
// gösterimler küçük kenarda gözüküyor"; Öneri A). Sunucu dakikalık dilim verir;
// 10 saatte 600 kıl çubuk çıkıyordu. Komşu dilimler TOPLANIR, sayı kaybolmaz;
// yakınlaşınca pencere daralır ve ince dilimler kendiliğinden geri gelir. SAF.
import type { OccurrencePoint } from '@/lib/types';
import type { ChartXMark } from '@/lib/chart/xMarks';
import { t as tl, tf, type Lang } from '@/lib/i18n';
import { fmtInt } from '@/lib/format/number';
import { fmtOccTick } from './occTick';

/** Grafikte en çok bu kadar çubuk. */
export const OCC_MAX_BARS = 60;
/** Son görülme bu kadar ham dilim içindeyse grup "sürüyor" sayılır. */
export const OCC_ACTIVE_BUCKETS = 2;

// Okunur çubuk genişlikleri (sn).
const STEPS = [10, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400];

export interface OccBars {
  /** Çubuk başları (sn, artan). */
  starts: number[];
  counts: number[];
  /** Çubuk genişliği (sn). */
  step: number;
}

/** Ham dilimin genişliği (sn); tek noktada 60. */
export function occRawStep(points: OccurrencePoint[]): number {
  return points.length >= 2 ? Math.max(1, (points[1].time - points[0].time) / 1e9) : 60;
}

export function occBars(points: OccurrencePoint[], maxBars = OCC_MAX_BARS): OccBars {
  const raw = occRawStep(points);
  if (points.length === 0) return { starts: [], counts: [], step: raw };
  const first = points[0].time / 1e9, last = points[points.length - 1].time / 1e9;
  const span = last - first + raw;
  // Yalnız ham dilimin tam katları: bir ham dilim iki çubuğa bölünmez.
  const step = span / raw <= maxBars ? raw
    : STEPS.find(s => s % raw === 0 && span / s <= maxBars) ?? Math.ceil(span / maxBars / 86400) * 86400;
  // Yerel saate hizalı: 12 saatlik çubuk 00:00'da başlar, 03:00'te değil.
  const off = step > raw ? new Date(first * 1000).getTimezoneOffset() * 60 : 0;
  const floor = (s: number) => step > raw ? Math.floor((s - off) / step) * step + off : s;
  const starts: number[] = [], counts: number[] = [];
  for (const p of points) {
    const at = floor(p.time / 1e9);
    if (starts[starts.length - 1] === at) counts[counts.length - 1] += p.count;
    else { starts.push(at); counts.push(p.count); }
  }
  return { starts, counts, step };
}

const p2 = (n: number) => String(n).padStart(2, '0');
const hhmm = (sec: number) => { const d = new Date(sec * 1000); return `${p2(d.getHours())}:${p2(d.getMinutes())}`; };

/** Çubuğun aralığı: "31.12 00:00–00:15"; dakikadan ince dilimde saniyeli. */
export function occSpanText(start: number, step: number): string {
  if (step < 60) return `${fmtOccTick(start)}:${p2(new Date(start * 1000).getSeconds())}`;
  if (step >= 86400) return `${fmtOccTick(start)} – ${fmtOccTick(start + step)}`;
  return `${fmtOccTick(start)}–${hhmm(start + step)}`;
}

export interface OccStateInput {
  firstSeenNs: number;
  lastSeenNs: number;
  resolvedAtNs?: number;
  rawStep: number;
  nowSec: number;
  lang: Lang;
}

const ongoing = (o: OccStateInput) =>
  !o.resolvedAtNs && o.nowSec - o.lastSeenNs / 1e9 <= OCC_ACTIVE_BUCKETS * o.rawStep;

/**
 * Başlığın yanındaki cümle: kaç kez, en yoğun ne zaman, son ne zaman.
 * Çubuklar servisteki aynı türden BÜTÜN hataları sayar; toplamları grubun
 * sayısını aşıyorsa kapsam yazılır. `groupOnly`: seri zaten grubun kendisi (Oracle).
 */
export function occSummary(total: number, all: OccurrencePoint[], o: OccStateInput, groupOnly = false): string {
  const charted = all.reduce((s, p) => s + p.count, 0);
  const parts = [!groupOnly && charted > total
    ? tf('probD.occ.scope', o.lang, { n: fmtInt(total), all: fmtInt(charted) })
    : tf('probD.occ.total', o.lang, { n: fmtInt(total) })];
  const b = occBars(all);
  const peak = b.counts.indexOf(Math.max(...b.counts));
  if (b.counts.filter(c => c > 0).length > 1) {
    parts.push(tf('probD.occ.peak', o.lang, { span: occSpanText(b.starts[peak], b.step), n: fmtInt(b.counts[peak]) }));
  }
  parts.push(tf('probD.occ.last', o.lang, { ts: fmtOccTick(o.lastSeenNs / 1e9) }));
  if (ongoing(o)) parts.push(tl('exc.occ.ongoing', o.lang));
  return parts.join(' · ');
}

/** Dikey işaretler: ilk ve son görülme, çözüldüyse çözülme. */
export function occMarks(o: OccStateInput): ChartXMark[] {
  const at = (ns: number, key: Parameters<typeof tf>[0]): ChartXMark =>
    ({ sec: ns / 1e9, label: tf(key, o.lang, { ts: fmtOccTick(ns / 1e9) }) });
  const out = [at(o.firstSeenNs, 'probD.occ.first')];
  if (o.lastSeenNs - o.firstSeenNs > o.rawStep * 1e9) out.push(at(o.lastSeenNs, 'probD.occ.last'));
  if (o.resolvedAtNs) out.push(at(o.resolvedAtNs, 'probD.occ.resolved'));
  return out;
}
