// pages/explore/DimsView.tsx — boyut sütunlu tablo (explore-ab S5). Tembel
// yüklenir. Okuma: /api/spans/compare; satır = boyut birleşimi, "Diğer" toplamdan
// listedekiler çıkarılarak sunucuda bulunur. Kurallar SAF: ./dims.ts.
import './GroupTable.css';
import { useMemo, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { Button } from '@/components/shadcn/button';
import { DataTable, type ColumnDef, type DataTableStateInput } from '@/components/coremetry/DataTable';
import { api } from '@/lib/api';
import { keys } from '@/lib/queries/keys';
import { fmtSmart } from '@/lib/chartFmt';
import { errorTone } from '@/lib/format/tone';
import { fmtNum } from '@/lib/utils';
import { t, tf, useLang } from '@/lib/i18n';
import type { FilterExpr } from '@/lib/types';
import { effectiveFilters, hasGroupedFilter, type BuilderQuery } from './model';
import type { SourceTarget } from './sourceHref';
import {
  compareErrorText, compareParams, dimLabels, dimRows, dimValue, dimsCSV, entryOnly, errorRate,
  latencyAgg, sideLatency, valueFilter, type DimRow,
} from './dims';

export interface DimsViewProps {
  /** Sayfa kapsamı (ortam, cluster) eklenmiş sorgu: okuma bununla yapılır. */
  q: BuilderQuery;
  from: number;
  to: number;
  /** Başka üreten sorgu da var: yalnız bu harfin gösterildiği yazılır. */
  onlyLetter: boolean;
  chart: ReactNode;
  onBack?: () => void;
  onDrill: (k: string, v: string) => void;
  onExclude: (k: string, v: string) => void;
  sourceFor: (rowFilters: FilterExpr[]) => SourceTarget;
}

const OTHERS = 'others';

export default function DimsView({ q, from, to, onlyLetter, chart, onBack, onDrill, onExclude, sourceFor }: DimsViewProps) {
  const lang = useLang();
  const params = useMemo(() => compareParams(q, from, to), [q, from, to]);
  const cmp = useQuery({
    queryKey: keys.explore.compare(params),
    queryFn: ({ signal }) => api.spansCompare(params, signal),
    enabled: from > 0,
    // Sunucu önbelleği 30 sn; eşik ondan büyük (useExploreQueries ile aynı).
    staleTime: 35_000,
    // Bellek / süre sınırı yeniden denemeyle geçmez, yalnız yükü ikiler.
    retry: false,
  });
  const res = cmp.data;
  const { agg, replaced } = latencyAgg(q);
  const splitBy = q.splitBy;
  const labels = useMemo(() => dimLabels(splitBy, lang), [splitBy, lang]);
  const rows = useMemo(() => (res ? dimRows(res, splitBy, agg) : []), [res, splitBy, agg]);
  const requests = entryOnly(effectiveFilters(q));
  const applied = !!res?.weight.applied;
  const grouped = hasGroupedFilter(q);

  const latencyLabel = tf('exploreP.dims.latency', lang, { agg: t(`exploreP.dims.agg.${agg}`, lang) });
  const countLabel = t(`exploreP.dims.count.${requests ? 'req' : 'span'}${applied ? '' : '.stored'}`, lang);

  const columns = useMemo<ColumnDef<DimRow>[]>(() => [
    ...splitBy.map((k, i): ColumnDef<DimRow> => ({
      id: `d${i}`, label: labels[i], sortValue: r => dimValue(k, r.values[i], lang), naturalDir: 'asc',
      width: 220, minWidth: 110, priority: 1, flex: i === splitBy.length - 1,
    })),
    // "istek az" satırının süresi sıralamaya girmez: yön ne olursa olsun sonda.
    { id: 'latency', label: latencyLabel, sortValue: r => (r.low ? null : r.latency), numeric: true, width: 160, minWidth: 110, priority: 1 },
    { id: 'count', label: countLabel, sortValue: r => r.a.count, numeric: true, width: 130, minWidth: 90, priority: 1 },
    {
      id: 'errors', label: t(applied ? 'exploreP.dims.errorRate' : 'exploreP.dims.errors', lang), numeric: true,
      sortValue: r => (applied ? errorRate(r.a) : r.a.errors), width: 110, minWidth: 80, priority: 1,
      tone: r => (applied ? errorTone(errorRate(r.a)) : undefined),
    },
    { id: 'traces', label: t('exploreP.dims.traces', lang), width: 90, minWidth: 70, priority: 2 },
  ], [splitBy, labels, latencyLabel, countLabel, applied, lang]);

  const others = useMemo<DimRow[]>(() => {
    if (!res?.others) return [];
    const latency = sideLatency(res.others.a, agg);
    return [{ id: OTHERS, values: [], latency, low: latency == null, a: res.others.a }];
  }, [res, agg]);

  const state: DataTableStateInput<DimRow> = cmp.isError
    ? { kind: 'error', message: compareErrorText(cmp.error, lang), onRetry: () => { void cmp.refetch(); } }
    : !res ? { kind: 'loading' }
      : { kind: 'empty', message: t(splitBy.length ? 'exploreP.dims.none' : 'exploreP.dims.noSplit', lang) };

  const renderCell = (r: DimRow, col: ColumnDef<DimRow>): ReactNode => {
    if (col.id === 'latency') {
      if (!r.low) return fmtSmart(r.latency, 'ms');
      return (
        <span className="cell-faint" title={t('exploreP.dims.lowTip', lang)}>
          {r.latency == null ? '' : `${fmtSmart(r.latency, 'ms')} · `}{t('exploreP.dims.low', lang)}
        </span>
      );
    }
    if (col.id === 'count') return fmtNum(r.a.count);
    if (col.id === 'errors') return applied ? fmtSmart(errorRate(r.a), '%') : fmtNum(r.a.errors);
    if (col.id === 'traces') {
      if (r.id === OTHERS) return null;
      const target = sourceFor(splitBy.flatMap((k, i) => (r.values[i] === undefined ? [] : [valueFilter(k, r.values[i]!)])));
      return target.ok
        ? <Link to={target.href}>{t('exploreP.dims.open', lang)}</Link>
        : <span className="cell-faint" title={target.why}>{t('exploreP.dims.open', lang)}</span>;
    }
    const i = Number(col.id.slice(1));
    if (r.id === OTHERS) return i === 0 ? <b>{tf('exploreP.dims.others', lang, { n: res?.others?.groups ?? 0 })}</b> : null;
    const v = r.values[i];
    const text = dimValue(splitBy[i], v, lang);
    if (v === undefined) return text;
    return (
      <Button variant="link" className="explore-dim-val" disabled={grouped}
        title={grouped ? t('exploreP.dims.grouped', lang) : tf('exploreP.dims.drillTip', lang, { dim: labels[i], value: text })}
        onClick={() => onDrill(splitBy[i], v)}>
        <span className="dt-trunc">{text}</span>
      </Button>
    );
  };

  const slowest = useMemo(() => rows.filter(r => !r.low)
    .reduce<DimRow | null>((m, r) => (m && m.latency! >= r.latency! ? m : r), null), [rows]);
  const totalLatency = res ? sideLatency(res.total.a, agg) : null;

  const exportCSV = () => {
    if (!res) return;
    const a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([dimsCSV(res, rows, splitBy, agg, lang)], { type: 'text/csv;charset=utf-8' }));
    a.download = `coremetry-explore-${new Date().toISOString().replace(/[:.]/g, '-')}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  };

  return (
    <>
      <div className="explore-dims-head">
        {onBack && (
          <Button variant="outline" size="xs" onClick={onBack} title={t('exploreP.dims.backTip', lang)}>
            {t('exploreP.dims.back', lang)}
          </Button>
        )}
        {res && res.total.a.count > 0 && (
          <span data-testid="dims-summary">
            {tf(`exploreP.dims.total.${requests ? 'req' : 'span'}${applied ? '' : '.stored'}`, lang, { n: fmtNum(res.total.a.count) })}{' '}
            {totalLatency != null && tf('exploreP.dims.totalLatency', lang, { label: latencyLabel, v: fmtSmart(totalLatency, 'ms') })}{' '}
            {slowest && rows.length > 1 && tf('exploreP.dims.slowest', lang, {
              name: splitBy.map((k, i) => dimValue(k, slowest.values[i], lang)).join(' · '), v: fmtSmart(slowest.latency, 'ms'),
            })}
          </span>
        )}
        {onlyLetter && <span>{tf('exploreP.dims.onlyLetter', lang, { letter: q.letter })}</span>}
        {replaced && <span>{t('exploreP.dims.replaced', lang)}</span>}
      </div>
      {chart}
      <div className="table-wrap explore-dims-table">
        {res && rows.length > 0 && (
          <div className="explore-dims-bar">
            {res.others && (
              <span data-testid="dims-cap">{tf('exploreP.dims.cap', lang, { shown: fmtNum(rows.length), total: fmtNum(res.total.groups) })}</span>
            )}
            <Button variant="outline" size="xs" className="explore-dims-csv" onClick={exportCSV} title={t('exploreP.dims.csvTip', lang)}>
              {t('exploreP.dims.csv', lang)}
            </Button>
          </div>
        )}
        <DataTable<DimRow>
          // Boyut SAYISI değişince sütun kümesi değişir: tablo yeniden kurulur.
          key={splitBy.length}
          storageKey="explore-dim-table"
          ariaLabel={t('exploreP.dims.viz', lang)}
          columns={columns} rows={rows} pinnedRows={others}
          sort={{ initial: { id: 'latency', dir: 'desc' }, ids: ['d0', 'd1', 'd2', 'latency', 'count', 'errors'] }}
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
      {res && (
        <details className="explore-notes">
          <summary>{t('exploreP.dims.how', lang)}</summary>
          <ul>
            <li>{t('exploreP.dims.how.latency', lang)}</li>
            <li>{tf('exploreP.dims.how.low', lang, { p50: fmtNum(res.minSamples.p50), p95: fmtNum(res.minSamples.p95), p99: fmtNum(res.minSamples.p99) })}</li>
            <li>{t(applied ? 'exploreP.dims.how.applied' : 'exploreP.dims.how.stored', lang)}</li>
            {applied && !res.weight.coversRange && <li>{t('exploreP.dims.how.partial', lang)}</li>}
            <li>{t('exploreP.dims.how.others', lang)}</li>
          </ul>
        </details>
      )}
    </>
  );
}
