// pages/explore/seriesGrid.ts — küçük grafikler görünümünün verisi. SAF.
// Panelin yüklenmiş serileri yeniden dizilir; ek istek yok.
import { isAdditiveUnit } from '@/lib/chart/legendStats';
import { buildGroupRows, type GroupRow } from './GroupTable';
import type { PanelData } from './PanelStack';

export interface GridTile {
  row: GroupRow;
  /** Ortak zaman kovalarına oturmuş değerler; null = o kovada veri yok. */
  values: (number | null)[];
  /** Sunucunun saydığı kayıt; yoksa (metrik, formül, özet kademesi) undefined. */
  calls?: number;
  /** Bu ölçü için kayıt az: karo soluk çizilir. */
  low: boolean;
}

export interface SeriesGrid {
  letter: string;
  desc: string;
  unit: string;
  /** Ortak kova başlangıçları, unix ns. */
  times: number[];
  /** Bütün karoların y tavanı (taban 0). */
  max: number;
  /** SLO eşiği; tavanın iki katından uzaksa ölçeğe girmez. */
  slo?: { value: number; label: string; inScale: boolean };
  tiles: GridTile[];
}

// Ölçü başına en az kayıt; karşılaştırmadaki sınırlarla aynı (Go:
// SpansCompareMinSamples; ortalama p95 sınırıyla). Sayım ve oranlarda sınır yok.
export const MIN_CALLS: Partial<Record<string, number>> = { p50: 20, avg: 200, p95: 200, p99: 1000 };

// seriesGrid — ortalaması yüksek olan önce, kaydı az olan sonra; "Diğer" sonda, toplanabilir ölçüde
// hiç (öteki karoları ezer, QueryPanel ile aynı kural).
export function seriesGrid(panel: PanelData, hiddenKeys: ReadonlySet<string>, agg?: string): SeriesGrid | null {
  if (panel.state !== 'ready') return null;
  const min = MIN_CALLS[agg ?? ''] ?? 0;
  const calls = new Map(panel.series.map(s => [s.label, s.calls] as const));
  const low = (r: GroupRow) => (calls.get(r.label) ?? Infinity) < min;
  const rows = buildGroupRows([panel])
    .filter(r => !hiddenKeys.has(r.rowKey) && !(r.others && isAdditiveUnit(r.unit)))
    .sort((a, b) => Number(!!a.others) - Number(!!b.others) || Number(low(a)) - Number(low(b)) || (b.avg || 0) - (a.avg || 0));
  if (rows.length === 0) return null;
  const times = [...new Set(rows.flatMap(r => r.points.map(p => p.time)))].sort((a, b) => a - b);
  const at = new Map(times.map((t, i) => [t, i] as const));
  const tiles = rows.map((row): GridTile => {
    const values: (number | null)[] = new Array<number | null>(times.length).fill(null);
    for (const p of row.points) values[at.get(p.time)!] = p.value;
    return { row, values, calls: calls.get(row.label), low: low(row) };
  });
  const top = Math.max(0, ...rows.map(r => (Number.isFinite(r.max) ? r.max : 0)));
  const th = panel.thresholds?.[0];
  const slo = th && { value: th.value, label: th.label ?? 'SLO', inScale: th.value <= top * 2 };
  return {
    letter: panel.letter, desc: panel.desc, unit: panel.unit, times, tiles, slo,
    max: (slo?.inScale ? Math.max(top, slo.value) : top) || 1,
  };
}
