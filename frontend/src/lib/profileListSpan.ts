import { clock } from '@/lib/format/time';

/** SAF: liste tavanda kesildiyse yüklenen dilimin aralığı ("12:11 - 12:28"); kesilmediyse null. */
export function profileListSpan(rows: { startTime: number }[], limit: number): string | null {
  if (rows.length < limit) return null;
  let min = Infinity, max = -Infinity;
  for (const r of rows) { min = Math.min(min, r.startTime); max = Math.max(max, r.startTime); }
  const a = new Date(min / 1e6), b = new Date(max / 1e6);
  const p2 = (n: number) => String(n).padStart(2, '0');
  const day = a.toDateString() === b.toDateString() ? () => '' : (d: Date) => `${p2(d.getDate())}.${p2(d.getMonth() + 1)} `;
  const at = (d: Date) => day(d) + clock(d).slice(0, 5);
  return `${at(a)} - ${at(b)}`;
}
