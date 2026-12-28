// NowLane — satırın zaman çizgisi: renkli bölüm sorunun sürdüğü süre, dikey çizgi yayın.
import { tf, useLang } from '@/lib/i18n';
import type { NowPage, NowRow } from '@/lib/types';
import { hhmm, nowLane } from './nowModel';

export function NowLane({ row, page }: { row: NowRow; page: Pick<NowPage, 'fromNs' | 'toNs'> }) {
  const lang = useLang();
  const g = nowLane(row, page);
  const label = [
    row.sinceNs ? tf('now.lane.since', lang, { t: hhmm(row.sinceNs) }) : '',
    ...(row.releases ?? []).map(ns => tf('now.lane.release', lang, { t: hhmm(ns) })),
  ].filter(Boolean).join(' · ');
  return (
    <svg viewBox="0 0 100 14" preserveAspectRatio="none" role="img" aria-label={label} className="block h-3.5 w-full">
      {label && <title>{label}</title>}
      <rect x="0" y="5" width="100" height="4" fill="var(--bg3)" />
      {g.badTo > g.badFrom && (
        <rect x={g.badFrom} y="2" width={g.badTo - g.badFrom} height="10" fillOpacity="0.55"
          fill={row.state === 'lost' ? 'var(--text3)' : 'var(--err)'} />
      )}
      {g.marks.map((x, i) => (
        <line key={i} x1={x} x2={x} y1="0" y2="14" stroke="var(--accent2)" strokeWidth="2" vectorEffect="non-scaling-stroke" />
      ))}
    </svg>
  );
}
