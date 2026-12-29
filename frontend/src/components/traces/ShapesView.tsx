// ShapesView.tsx — structural-shape clustering for traces (Honeycomb BubbleUp /
// Grafana trace-shapes equivalent).
//
// Groups a sample of traces by their (rootService · rootOperation) SHAPE
// signature and reports count / err / p50 / p95 / p99 per cohort, with an
// exemplar trace per group so the operator can drill straight in. This answers
// "what are the dominant call patterns and which shape is slow/failing?" at a
// glance — the long tail the raw list buries.
//
// We sample server-side (api.traces capped) then cluster + percentile on the
// client via the Phase-0 percentiles transform. The shared useDataTable
// primitive makes every column sortable + resizable; rows render through a
// plain <table> (the group count is small — bounded by the signature cardinality
// of the sample — so virtualisation isn't needed here).

import { useEffect, useMemo } from 'react';
import { useKept } from '@/lib/useKept';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3)
import { Link, useNavigate } from 'react-router';
import { api } from '@/lib/api';
import { percentiles } from '@/lib/perf/transforms';
import { useDataTable, DataTableColgroup, DataTableHead, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import { rowClickHandlers, timeRangeToNs, fmtPct } from '@/lib/utils';
import type { TimeRange, TraceRow } from '@/lib/types';
import { traceHref } from '@/lib/traceHref';
import { SvcBadge, fmtDur } from './shared';
import { t as tl, useLang } from '@/lib/i18n'; // v0.10.2314 — durum satırı arayüz dilinde (TR aynı)

interface ShapeRow {
  signature: string;
  service: string;
  operation: string;
  count: number;
  errors: number;
  errorRate: number;
  p50: number;
  p95: number;
  p99: number;
  exemplar: string;    // a trace id (prefers an errored exemplar)
}

const SAMPLE_LIMIT = 1000;

export function ShapesView({ range, service }: { range: TimeRange; service?: string }) {
  const navigate = useNavigate();
  const lang = useLang();
  // Konu tek: tablo servis sütunu taşır, eski satır başka servisin adıyla çizilmez.
  const { data: rows, busy, begin } = useKept<TraceRow[]>('shapes');

  useEffect(() => {
    const run = begin();
    const { from, to } = timeRangeToNs(range);
    api.traces({ from, to, service: service || undefined, limit: SAMPLE_LIMIT, sort: 'time', order: 'desc' })
      .then(d => run.done(d?.traces ?? []))
      .catch(() => run.done(null));
    return run.cancel;
    // timeRangeToNs(range) is read inside the effect body so `now()` only
    // ticks when range actually changes — no JSX/IIFE refetch trap.
  }, [range, service, begin]);

  const shapes = useMemo<ShapeRow[]>(() => {
    if (!rows) return [];
    const groups = new Map<string, { svc: string; op: string; durs: number[]; errs: number; exErr?: string; exAny?: string }>();
    for (const t of rows) {
      const sig = `${t.serviceName}\x01${t.rootName}`;
      let g = groups.get(sig);
      if (!g) { g = { svc: t.serviceName, op: t.rootName, durs: [], errs: 0, exAny: undefined, exErr: undefined }; groups.set(sig, g); }
      g.durs.push(t.durationMs);
      if (t.hasError) { g.errs++; if (!g.exErr) g.exErr = t.traceId; }
      if (!g.exAny) g.exAny = t.traceId;
    }
    const out: ShapeRow[] = [];
    for (const [sig, g] of groups) {
      const [p50, p95, p99] = percentiles(g.durs, [0.5, 0.95, 0.99]);
      out.push({
        signature: sig,
        service: g.svc,
        operation: g.op,
        count: g.durs.length,
        errors: g.errs,
        errorRate: g.durs.length ? (g.errs / g.durs.length) * 100 : 0,
        p50, p95, p99,
        exemplar: g.exErr ?? g.exAny ?? '',
      });
    }
    return out;
  }, [rows]);

  const COLS: DataTableColumn<ShapeRow>[] = useMemo(() => [
    { id: 'operation', label: 'Shape (service · operation)', sortValue: r => r.operation, naturalDir: 'asc', width: 320 },
    { id: 'count', label: 'Traces', sortValue: r => r.count, numeric: true, width: 90 },
    { id: 'errorRate', label: 'Error %', sortValue: r => r.errorRate, numeric: true, width: 90 },
    { id: 'p50', label: 'P50', sortValue: r => r.p50, numeric: true, width: 90 },
    { id: 'p95', label: 'P95', sortValue: r => r.p95, numeric: true, width: 90 },
    { id: 'p99', label: 'P99', sortValue: r => r.p99, numeric: true, width: 90 },
    { id: 'exemplar', label: 'Exemplar', width: 120 },
  ], []);

  // v0.9.929 — klavye gezinmesi. v0.9.918'de bilinçli ERTELENMİŞTİ: bu tablo
  // /traces'in İKİNCİ nav'lı tablosu olarak mount oluyor ve o gün j/k'nın
  // sahibi "son mount olan"dı, yani onOpen vermek üstteki listenin klavye
  // gezinmesini çalabilirdi. v0.9.928 arbitrajı (sahip = son etkileşim)
  // o riski kaldırdı; Enter/o artık tıkın açtığı örnek izi açıyor.
  //
  // Örneksiz gruplar (hepsi filtrelenmişse) tıkta da no-op — aynı koşul,
  // tek yerde: klavyenin tıktan farklı davranması en sinsi tutarsızlık.
  const dt = useDataTable<ShapeRow>({
    storageKey: 'trace-shapes',
    columns: COLS,
    rows: shapes,
    initialSort: { id: 'count', dir: 'desc' },
    onOpen: (r) => { if (r.exemplar) navigate(traceHref(r.exemplar, { pageRange: range })); },
  });

  // v0.10.954 — tablo standardı T12: erken dönüşler (Spinner / Empty) kalktı;
  // yükleniyor / hata / boş tablonun İÇİNDE, başlık durur. Sıra ve koşullar
  // eskisiyle aynı; boş durumun açıklaması + önerisi aynı satırda.
  const tableState: Omit<DataTableStateProps<ShapeRow>, 'dt'> =
    rows === undefined ? { kind: 'loading', message: tl('trc.shapes.loading', lang) }
    : rows === null ? { kind: 'error' }
    : { kind: 'empty', message: tl('trc.shapes.empty', lang) };

  return (
    <>
      <div className="table-wrap soft-wait" aria-busy={busy}>
        <table {...dt.tableProps}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
              // v0.10.922 (sade palet adım 1, K5) — %0 hata nötr; agg görünümüyle aynı.
              const errCls = r.errorRate > 5 ? 'b-err' : r.errorRate > 0 ? 'b-warn' : 'b-gray';
              const rp = dt.rowProps(i);
              return (
                <tr key={r.signature}
                  {...rp}
                  // v0.10.933 (tablo standardı T2) — exemplar'sız satır açılmaz:
                  // rowActivation (role=button → el imleci + hover) yalnız açılan
                  // satıra; satır içi koşullu cursor kalktı. dt onOpen'lı olduğu
                  // için rowProps her satıra data-row-action basar — açılmayan
                  // satırda o işaret de düşer.
                  // v0.10.1356 (R4) — rowActivation (her tıkta navigate) yerine
                  // rowClickHandlers: düz tık aynı sekme, Ctrl/⌘/Shift/orta tık
                  // yeni sekme; operasyon adı + exemplar gerçek <Link>. İşareti
                  // (data-row-action) açılan satırda yardımcı basar; açılmayanda
                  // rowProps'unki undefined ile düşer.
                  {...(r.exemplar ? rowClickHandlers(traceHref(r.exemplar, { pageRange: range }), () => navigate(traceHref(r.exemplar, { pageRange: range }))) : { 'data-row-action': undefined })}
                  // v0.9.236 — shapes group a 1000-trace sample by
                  // (service, rootName); at 1000s of services × 10000s of
                  // operations that barely collapses, so an unfiltered
                  // /traces?view=shapes painted ~1000 unguarded rows. Same
                  // treatment TracesResult already applies to this row shape.
                  // v0.10.945 (tablo standardı T6/T7) — ekran dışı satır `cv-row`
                  // (rowProps'un row-selected'ıyla birleşik); talimat ipucu kalktı.
                  className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}>
                  <td>
                    <div className="trl-durbar">
                      <SvcBadge name={r.service} />
                      {/* v0.10.1356 (R4) — birincil etiket gerçek bağlantı (satırın Tab durağı). */}
                      {r.exemplar
                        ? <Link to={traceHref(r.exemplar, { pageRange: range })} onClick={stopRowClick} className="cell-link cell-link--block" title={r.operation}>{r.operation || '—'}</Link>
                        : <span title={r.operation} className="trl-ellip">{r.operation || '—'}</span>}
                    </div>
                  </td>
                  <td className="num">{r.count.toLocaleString()}</td>
                  <td className="num"><span className={`badge ${errCls}`}>{fmtPct(r.errorRate, 1)}</span></td>
                  <td className="num">{fmtDur(r.p50)}</td>
                  <td className="num">{fmtDur(r.p95)}</td>
                  <td className="num">{fmtDur(r.p99)}</td>
                  {/* v0.10.945 — --accent2 bir hücre sınıfı değil (sapma tonu değil, bağlantı rengi): satır içi kalır.
                      v0.10.1105 (operatör: trace id'ler orta tıkla yeni sekmede açılsın) —
                      exemplar artık GERÇEK bağlantı (react-router Link, /trace?id=… href'li): orta / Ctrl / ⌘ tık
                      tarayıcının yeni sekmesi. Satırın rowActivation'ı (düz tık + Enter)
                      kalır; Link'in tıkı satıra çıkmaz (stopRowClick) → çift gezinme yok. */}
                  <td className="mono" style={{ color: 'var(--accent2)' }}>
                    {r.exemplar
                      ? <Link to={traceHref(r.exemplar, { pageRange: range })} className="mono" onClick={stopRowClick} title={r.exemplar} tabIndex={-1}>{r.exemplar.slice(0, 12)}…</Link>
                      : '—'}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {rows && shapes.length > 0 && (
        <div className="trl-aggfoot">
          {shapes.length} shapes · sampled {rows.length} trace{rows.length === 1 ? '' : 's'} · click a row to open an exemplar
        </div>
      )}
    </>
  );
}
