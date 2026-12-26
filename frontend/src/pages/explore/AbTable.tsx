// pages/explore/AbTable.tsx — A / B farkı tablosu (explore-ab S6). Satır
// sınıfı ve sırası SAF: ./ab.ts abRows. Renk yalnız ±%20 üstünde (deltaTone).
import { useMemo, type ReactNode } from 'react';
import { Link } from 'react-router';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { fmtSmart } from '@/lib/chartFmt';
import { fmtNum } from '@/lib/utils';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr, SpansCompareResult, SpansCompareSide } from '@/lib/types';
import { abCSV, abSides, diffText, type Ab, type AbRow } from './ab';
import { DimCell } from './DimCell';
import { dimLabels, dimValue, errorRate, valueFilter, type LatencyAgg } from './dims';
import { saveCSV } from './exploreCsv';
import { deltaTone } from './GroupTable';
import type { SourceTarget } from './sourceHref';

const OTHERS = 'others';

export function AbTable({ res, rows, ab, names, splitBy, agg, countLabel, grouped, state, onDrill, onExclude, sourceFor }: {
  res: SpansCompareResult | undefined;
  rows: AbRow[];
  ab: Ab;
  names: { a: string; b: string };
  splitBy: string[];
  agg: LatencyAgg;
  countLabel: string;
  grouped: boolean;
  state: DataTableStateInput<AbRow>;
  onDrill: (k: string, v: string) => void;
  onExclude: (k: string, v: string) => void;
  sourceFor: (rowFilters: FilterExpr[]) => SourceTarget;
}) {
  const lang = useLang();
  const applied = !!res?.weight.applied;
  const labels = useMemo(() => dimLabels(splitBy, lang), [splitBy, lang]);
  const aggName = t(`exploreP.dims.agg.${agg}`, lang);

  const columns = useMemo<ColumnDef<AbRow>[]>(() => {
    // Az kayıtlı satır hangi sütun ve yönde olursa olsun sonda (null).
    const ranked = (f: (r: AbRow) => number | null) => (r: AbRow) => (r.kind === 'low' ? null : f(r));
    const err = (s: SpansCompareSide | null) => (s ? (applied ? errorRate(s) ?? 0 : s.errors) : 0);
    return [
      ...splitBy.map((k, i): ColumnDef<AbRow> => ({
        id: `d${i}`, label: labels[i], sortValue: r => (r.kind === 'low' ? null : dimValue(k, r.values[i], lang)), naturalDir: 'asc',
        width: 220, minWidth: 110, priority: 1, flex: i === splitBy.length - 1,
      })),
      { id: 'a', label: `A (${aggName})`, sortValue: ranked(r => r.aMs), numeric: true, width: 110, minWidth: 80, priority: 1 },
      { id: 'b', label: `B (${aggName})`, sortValue: ranked(r => r.bMs), numeric: true, width: 110, minWidth: 80, priority: 1 },
      { id: 'diff', label: t('exploreP.ab.diff', lang), sortValue: r => (r.diff == null ? null : Math.abs(r.diff)), numeric: true, width: 170, minWidth: 130, priority: 1 },
      { id: 'count', label: `${countLabel} A / B`, sortValue: ranked(r => (r.a?.count ?? 0) + (r.b?.count ?? 0)), numeric: true, width: 170, minWidth: 120, priority: 1 },
      {
        id: 'errors', label: `${t(applied ? 'exploreP.dims.errorRate' : 'exploreP.dims.errors', lang)} A / B`, numeric: true,
        sortValue: ranked(r => (applied ? Math.max(err(r.a), err(r.b)) : err(r.a) + err(r.b))), width: 150, minWidth: 110, priority: 1,
      },
      { id: 'traces', label: t('exploreP.dims.traces', lang), width: 90, minWidth: 70, priority: 2 },
    ];
  }, [splitBy, labels, aggName, countLabel, applied, lang]);

  const others = useMemo<AbRow[]>(
    () => (res?.others ? [{ id: OTHERS, values: [], ...abSides(res.others, agg, res.minSamples) }] : []), [res, agg]);

  const renderCell = (r: AbRow, col: ColumnDef<AbRow>): ReactNode => {
    const none = <span className="cell-faint">{t('exploreP.ab.none', lang)}</span>;
    switch (col.id) {
      case 'a': return r.a ? fmtSmart(r.aMs, 'ms') : none;
      case 'b': return r.b ? fmtSmart(r.bMs, 'ms') : none;
      case 'diff':
        if (r.kind === 'low') return <span className="cell-faint" title={t('exploreP.dims.lowTip', lang)}>{t('exploreP.dims.low', lang)}</span>;
        if (r.kind !== 'both') return t(`exploreP.ab.${r.kind}`, lang);
        return <span className={`explore-delta delta-${deltaTone(r.pct, 'ms')}`}>{diffText(r, lang)}</span>;
      case 'count': return `${fmtNum(r.a?.count ?? 0)} / ${fmtNum(r.b?.count ?? 0)}`;
      case 'errors': {
        const e = (s: SpansCompareSide | null) => (!s ? '—' : applied ? fmtSmart(errorRate(s), '%') : fmtNum(s.errors));
        return `${e(r.a)} / ${e(r.b)}`;
      }
      case 'traces': {
        if (r.id === OTHERS) return null;
        const rowFs = splitBy.flatMap((k, i) => (r.values[i] === undefined ? [] : [valueFilter(k, r.values[i]!)]));
        const name = splitBy.map((k, i) => dimValue(k, r.values[i], lang)).join(' · ');
        return (
          <span className="explore-ab-links">
            {(['a', 'b'] as const).filter(s => r[s]).map(s => {
              const target = sourceFor([...ab[s], ...rowFs]);
              const S = s.toUpperCase();
              return target.ok
                ? <Link key={s} to={target.href} aria-label={tf('exploreP.ab.traces', lang, { name, s: S })}>{S}</Link>
                : <span key={s} className="cell-faint" title={target.why}>{S}</span>;
            })}
          </span>
        );
      }
      default: {
        const i = Number(col.id.slice(1));
        if (r.id === OTHERS) return i === 0 ? <b>{tf('exploreP.dims.others', lang, { n: res?.others?.groups ?? 0 })}</b> : null;
        return <DimCell dim={splitBy[i]} label={labels[i]} value={r.values[i]} grouped={grouped} onDrill={onDrill} />;
      }
    }
  };

  const low = rows.filter(r => r.kind === 'low').length;
  return (
    <div className="table-wrap explore-dims-table">
      {res && rows.length > 0 && (
        <div className="explore-dims-bar">
          {res.others && (
            <span data-testid="dims-cap">{tf('exploreP.ab.cap', lang, { shown: fmtNum(rows.length), total: fmtNum(res.total.groups) })}</span>
          )}
          {low > 0 && <span data-testid="ab-low">{tf('exploreP.ab.lowRows', lang, { n: low })}</span>}
          <Button variant="outline" size="xs" className="explore-dims-csv" title={t('exploreP.dims.csvTip', lang)}
            onClick={() => saveCSV(abCSV(res, rows, splitBy, agg, names, lang))}>
            {t('exploreP.dims.csv', lang)}
          </Button>
        </div>
      )}
      <DataTable<AbRow>
        key={splitBy.length}
        storageKey="explore-ab-table"
        ariaLabel={t('exploreP.ab.table', lang)}
        columns={columns} rows={rows} pinnedRows={others}
        sort={{ initial: { id: 'diff', dir: 'desc' }, ids: ['d0', 'd1', 'd2', 'a', 'b', 'diff', 'count', 'errors'] }}
        state={state}
        getRowKey={r => r.id}
        renderCell={renderCell}
        contentVisibility
        rowActions={{
          label: t('exploreP.dims.actions', lang),
          isDisabled: r => r.id === OTHERS || grouped,
          items: r => splitBy.flatMap((k, i) => (r.values[i] === undefined ? [] : [{
            id: `x${i}`, label: tf('exploreP.dims.exclude', lang, { dim: labels[i], value: dimValue(k, r.values[i], lang) }),
            onSelect: () => onExclude(k, r.values[i]!),
          }])),
        }} />
    </div>
  );
}
