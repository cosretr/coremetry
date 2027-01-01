// scatterAxis — Gecikme görünümünün eksen yazıları (SAF). 2027-01-01.
import { clock, tsCompact } from '@/lib/format/time';

const DECADES = [10, 100, 1_000, 10_000, 100_000];

/** Süre çizgileri: tam 10 ms, 100 ms, 1 s, 10 s, 100 s; hepsi 10 ms'nin altındaysa 1 ms. */
export function scatterDurTicks(maxDurMs: number): number[] {
  const in10 = DECADES.filter(v => v <= maxDurMs);
  return in10.length ? in10 : [1];
}

/** [baş, orta, son] zaman etiketi: aynı gün "HH:mm:ss", gün değişiyorsa tarihle. */
export function scatterTimeLabels(fromMs: number, toMs: number): [string, string, string] {
  const sameDay = new Date(fromMs).toDateString() === new Date(toMs).toDateString();
  const f = (ms: number) => (sameDay ? clock(ms) : tsCompact(ms * 1e6));
  return [f(fromMs), f((fromMs + toMs) / 2), f(toMs)];
}

/** Sayfadaki satırların ilk ve son başlangıcı (ms); satır yoksa null. */
export function scatterSpan(rows: ReadonlyArray<{ startTime: number }>): { from: number; to: number } | null {
  if (rows.length === 0) return null;
  let from = Infinity, to = -Infinity;
  for (const r of rows) { from = Math.min(from, r.startTime / 1e6); to = Math.max(to, r.startTime / 1e6); }
  return { from, to };
}
