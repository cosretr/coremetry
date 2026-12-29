import { useMemo, type ReactNode } from 'react';
import { Link, useNavigate } from 'react-router';
import { readState } from '@/lib/readState';
import { ColumnManager } from '@/components/ColumnManager';
import { MAX_TRACE_EXTRA_COLS } from '@/lib/traceColumns';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import { Button } from '@/components/shadcn/button';
import { NativeSelect, NativeSelectOption } from '@/components/shadcn/native-select';
import { fmtNum, tsLong, rowClickHandlers } from '@/lib/utils';
import { fmtSmart } from '@/lib/chartFmt';
import { t, tf, useLang } from '@/lib/i18n';
import type { DataTableColumn } from '@/lib/dataTable';
import type { TraceRow } from '@/lib/types';
import { traceHref } from '@/lib/traceHref';
import { stopRowClick } from '@/lib/a11y'; // v0.10.1105 — paylaşılan Link-tıkı kesici
import { IconButton } from '@/components/ui/IconButton';
import { FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { csvField, saveCSV } from './exploreCsv';

// TracesResult — Explore'un Trace sekmesinin listesi (mockup:
// docs/frontend/mockups/explore-trace.html). Kaç trace geldiği, sınır ve sayım
// listenin kendi başlığında durur; servis adı isteğin altında, süre çubuklu.
//
//   • Sıralama İSTEMCİDE (sayfa sınırlı): başlık sunucuya yeni okuma açmaz.
//   • Öznitelik sütunları /traces ile aynı yönetici (?cols=key1,key2); sunucu
//     onlara göre sıralamaz, o yüzden sıralanamazlar.
//   • Durum sahipliği sayfada: traces / traceTotal / limit / extraCols adres ve
//     okuma efektlerine bağlı.

const COLS: DataTableColumn<TraceRow>[] = [
  { id: 'time',     label: 'exploreP.trace.col.started',  sortValue: r => r.startTime, width: 180, keepWidth: true },
  { id: 'rootName', label: 'exploreP.trace.col.request',  sortValue: r => r.rootName || '', naturalDir: 'asc', width: 340 },
  { id: 'duration', label: 'exploreP.trace.col.duration', sortValue: r => r.durationMs, numeric: true, width: 180 },
  { id: 'spans',    label: 'exploreP.trace.col.spans',    sortValue: r => r.spanCount, numeric: true, width: 80 },
  { id: 'status',   label: 'exploreP.trace.col.errors',   sortValue: r => r.errorSpans ?? Number(r.hasError), width: 130, keepWidth: true },
  { id: 'traceId',  label: 'exploreP.trace.col.id',       sortValue: r => r.traceId, naturalDir: 'asc', width: 130, keepWidth: true },
];
const LIMITS = [20, 50, 100, 200, 500, 1000, 2000, 5000];

// Öznitelik sütunlarının kimliği önekli: sabit bir sütunla aynı adlı öznitelik
// sıralama parametresinde ya da saklanan genişlikte onunla çakışmasın.
const ATTR_PREFIX = 'attr:';

export function tracesCSV(rows: readonly TraceRow[], extraCols: readonly string[]): string {
  const head = ['started_at', 'root', 'service', 'duration_ms', 'spans', 'error_spans', 'trace_id', ...extraCols];
  return [head.map(csvField).join(','), ...rows.map(r => [
    new Date(r.startTime / 1e6).toISOString(), r.rootName, r.serviceName, String(r.durationMs), String(r.spanCount),
    String(r.errorSpans ?? Number(r.hasError)), r.traceId, ...extraCols.map(k => r.extras?.[k] ?? ''),
  ].map(csvField).join(','))].join('\n') + '\n';
}

export function TracesResult({
  traces, traceTotal, traceHasMore, onShowTotal, limit, onLimit, extraCols, setExtraCols, errorText, onRetry, note,
}: {
  traces: TraceRow[] | null | undefined;
  // v0.9.867 (MT1) — okuma hatasında sunucunun metni: null hiçbir dala girmezse
  // boş alan "trace yok" diye okunurdu.
  errorText?: string | null;
  onRetry?: () => void;
  // v0.9.284 — undefined = sayılmadı (varsayılan). 0 yazmak "başka trace yok"
  // demek olurdu; kesin sayım ağır olduğu için basınca yapılır.
  traceTotal: number | undefined;
  traceHasMore: boolean;
  onShowTotal: () => void;
  limit: number;
  onLimit: (n: number) => void;
  extraCols: string[];
  setExtraCols: (cols: string[]) => void;
  /** Başlığın sonunda: "yenileniyor" gibi. */
  note?: ReactNode;
}) {
  const lang = useLang();
  const navigate = useNavigate();
  const columns = useMemo<DataTableColumn<TraceRow>[]>(() => [
    ...COLS.map(c => ({ ...c, label: t(c.label, lang) })),
    ...extraCols.map(k => ({ id: ATTR_PREFIX + k, label: k, width: 180 })),
  ], [extraCols, lang]);

  const dt = useDataTable<TraceRow>({
    storageKey: 'explore-traces-result',
    columns,
    rows: traces ?? [],
    initialSort: { id: 'time', dir: 'desc' },
    onOpen: r => navigate(traceHref(r.traceId)),
  });

  // Tablo standardı T12: yükleniyor / hata / boş tablonun İÇİNDE, başlık durur.
  const rs = readState(traces);
  const tableState: Omit<DataTableStateProps<TraceRow>, 'dt'> =
    rs === 'loading' ? { kind: 'loading' }
      : rs === 'error' ? { kind: 'error', onRetry, message: `${t('exploreP.trace.failed', lang)}${errorText ? ` ${errorText}` : ''}` }
        : { kind: 'empty', message: t('exploreP.trace.empty', lang) };
  const n = traces?.length ?? 0;
  const longest = useMemo(() => (traces ?? []).reduce((m, r) => Math.max(m, r.durationMs), 0), [traces]);
  const more = traceTotal !== undefined ? traceTotal > n : traceHasMore;

  return (
    <div className="table-wrap">
      <div className="xp-list-head">
        <span>
          {n > 0 && tf(more ? 'exploreP.trace.newest' : 'exploreP.trace.allShown', lang, { n: fmtNum(n) })}
          {traceTotal !== undefined && <> {tf('exploreP.trace.total', lang, { n: fmtNum(traceTotal) })}</>}
        </span>
        {n > 0 && traceTotal === undefined && traceHasMore && (
          <Button variant="ghost" size="sm" onClick={onShowTotal} title={t('exploreP.countTip', lang)}>{t('exploreP.count', lang)}</Button>
        )}
        {note}
        <span className="xp-push" />
        <label>
          {t('exploreP.trace.limit', lang)}{' '}
          <NativeSelect size="sm" className={FIELD_SURFACE} value={limit} onChange={e => onLimit(Number(e.target.value))}>
            {LIMITS.map(x => <NativeSelectOption key={x} value={x}>{x}</NativeSelectOption>)}
          </NativeSelect>
        </label>
        <Button variant="outline" size="sm" disabled={n === 0} title={t('exploreP.trace.csvTip', lang)}
          onClick={() => saveCSV(tracesCSV(dt.sortedRows, extraCols))}>⤓ CSV</Button>
      </div>
      <table {...dt.tableProps}>
        <DataTableColgroup dt={dt} trailing={[120]} />
        <DataTableHead dt={dt}
          renderLabel={c => c.id.startsWith(ATTR_PREFIX)
            ? <>
                <span className="mono">{c.label}</span>
                <IconButton variant="bare" size="xs"
                  tooltip={t('exploreP.trace.dropCol', lang)} aria-label={`${t('exploreP.trace.dropCol', lang)}: ${c.label}`}
                  onClick={e => { e.stopPropagation(); setExtraCols(extraCols.filter(x => x !== c.label)); }}
                  style={{ marginLeft: 6 }}
                  icon="×" />
              </>
            : c.label}
          trailing={
            // v0.10.933 (T3) — yöneticinin paneli bu th'nin İÇİNDE; kırpılmasın.
            <th style={{ whiteSpace: 'nowrap', overflow: 'visible' }}>
              <ColumnManager
                cols={extraCols}
                onAdd={k => { if (!extraCols.includes(k) && extraCols.length < MAX_TRACE_EXTRA_COLS) setExtraCols([...extraCols, k]); }} />
            </th>
          } />
        <tbody>
          {dt.sortedRows.length === 0 ? <DataTableState dt={dt} trailing={[120]} {...tableState} /> : dt.sortedRows.map((r, i) => {
            const rp = dt.rowProps(i);
            return (
              <tr key={r.traceId} {...rp}
                {...rowClickHandlers(traceHref(r.traceId), () => navigate(traceHref(r.traceId)))}
                className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}>
                <td className="mono ib-when">{tsLong(r.startTime)}</td>
                <td>
                  <span className="stack">
                    <span className="xp-req">{r.rootName || r.traceId.slice(0, 12)}</span>
                    <span className="cell-faint">{r.serviceName}</span>
                  </span>
                </td>
                <td className="num">
                  <span className="xp-bar" aria-hidden="true"><i style={{ width: `${longest > 0 ? Math.max(2, (r.durationMs / longest) * 100) : 0}%` }} /></span>{' '}
                  {fmtSmart(r.durationMs, 'ms')}
                </td>
                <td className="num">{fmtNum(r.spanCount)}</td>
                <td>
                  {r.hasError
                    ? <span className="badge b-err">{r.errorSpans ? tf('exploreP.trace.errSpans', lang, { n: fmtNum(r.errorSpans) }) : t('exploreP.trace.err', lang)}</span>
                    : <span className="sr-only">{t('exploreP.trace.ok', lang)}</span>}
                </td>
                <td className="mono" title={r.traceId}><Link to={traceHref(r.traceId)} onClick={stopRowClick}>{r.traceId.slice(0, 12)}…</Link></td>
                {extraCols.map(k => {
                  const v = r.extras?.[k] ?? '';
                  return <td key={k} className={v ? 'mono cell-muted' : 'mono cell-faint'} style={{ maxWidth: 280 }} title={v || ''}>{v || '—'}</td>;
                })}
                <td />
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
