import { useMemo } from 'react';
import { Sparkline } from '@/components/Sparkline';
import { Button } from '@/components/shadcn/button';
import { fmtSmart } from '@/lib/chartFmt';
import { tsShort } from '@/lib/format/time';
import { fmtNum } from '@/lib/utils';
import { t, tf, useLang } from '@/lib/i18n';
import { rowName, type GroupRow } from './GroupTable';
import type { PanelData } from './PanelStack';
import { seriesGrid, type SeriesGrid } from './seriesGrid';

// SeriesGridView — seri başına bir küçük grafik, hepsi aynı ölçekte (operatör
// 2026-12-27: "çok clusterda üst üste bindiği oluyor"). Çizgiler binmez, yavaş
// olan yüksekliğinden seçilir. SVG çizilir (Sparkline): 50 karo 50 uPlot değil.
// Karoya basınca o serinin tek çizgili görünümü açılır.
export function SeriesGridView({ panels, queries, hiddenKeys, onOpen, tracesOf }: {
  panels: PanelData[];
  queries: readonly { letter: string; agg: string }[];
  hiddenKeys: ReadonlySet<string>;
  onOpen: (rowKey: string) => void;
  /** Karonun trace'leri; undefined döndüren seride (Diğer, formül) düğme çıkmaz. */
  tracesOf?: (row: GroupRow) => (() => void) | undefined;
}) {
  const grids = useMemo(
    () => panels.map(p => seriesGrid(p, hiddenKeys, queries.find(q => q.letter === p.key)?.agg)).filter((g): g is SeriesGrid => g !== null),
    [panels, queries, hiddenKeys]);
  return grids.map(g => <Grid key={g.letter} grid={g} onOpen={onOpen} tracesOf={tracesOf} />);
}

function Grid({ grid, onOpen, tracesOf }: {
  grid: SeriesGrid; onOpen: (rowKey: string) => void; tracesOf?: (row: GroupRow) => (() => void) | undefined;
}) {
  const lang = useLang();
  const { times, unit, slo } = grid;
  return (
    <section className="explore-grid" aria-label={grid.desc}>
      <div className="explore-grid-head">
        <b>{grid.letter}</b>
        <span className="explore-panel-desc" title={grid.desc}>{grid.desc}</span>
        <span>{tf('exploreP.grid.scale', lang, { max: fmtSmart(grid.max, unit) })}</span>
        {slo && <span title={slo.label}>{tf(slo.inScale ? 'exploreP.grid.slo' : 'exploreP.grid.sloOff', lang, { v: fmtSmart(slo.value, unit) })}</span>}
        {times.length > 1 && <span>{tsShort(times[0])} – {tsShort(times[times.length - 1])}</span>}
      </div>
      <div className="explore-grid-tiles">
        {grid.tiles.map(({ row, values, calls, low }) => {
          const name = rowName(row, lang);
          const openTraces = tracesOf?.(row);
          return (
            <div key={row.rowKey} className="explore-grid-tile" data-series={row.label} data-low={low || undefined}>
              <Button variant="ghost" size="xs" className="explore-grid-name" title={tf('exploreP.grid.open', lang, { name })}
                onClick={() => onOpen(row.rowKey)}>
                <i style={{ background: row.color }} aria-hidden="true" /><span>{name}</span>
              </Button>
              {openTraces && (
                <Button variant="link" size="xs" className="xp-tile-traces" aria-label={tf('exploreP.grid.traces', lang, { name })}
                  onClick={openTraces}>{t('exploreP.dims.traces', lang)}</Button>
              )}
              <Sparkline values={values} width={240} height={64} color={row.color} title={name}
                domainMax={grid.max} threshold={slo?.inScale ? slo.value : undefined}
                onClick={() => onOpen(row.rowKey)}
                readout={i => (values[i] == null ? null : {
                  title: tsShort(times[i]), rows: [{ label: name, color: row.color, value: fmtSmart(values[i]!, unit) }],
                })} />
              <div className="explore-grid-nums">
                <span title={t(row.avgWhole ? 'exploreP.avg.whole' : 'exploreP.avg.buckets', lang)}>
                  {t('exploreP.grid.avg', lang)} <b>{fmtSmart(row.avg, unit)}</b>
                </span>
                <span>{t('exploreP.grid.peak', lang)} <b>{fmtSmart(row.max, unit)}</b></span>
                {calls !== undefined && <span>{tf('exploreP.grid.calls', lang, { n: fmtNum(calls) })}</span>}
                {low && <span title={t('exploreP.grid.lowTip', lang)}>{t('exploreP.dims.low', lang)}</span>}
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
