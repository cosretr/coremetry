import { Suspense, useMemo, useRef, useState } from 'react';
import { seriesColor } from '@/lib/chartFmt';
import { Link } from 'react-router';
import { useSearchParams } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { Spinner, Empty } from '@/components/Spinner';
import { Button } from '@/components/ui';
import { useServiceBacktrace } from '@/lib/queries';
import { fmtNum, tsLong, rangeToSince, timeRangeToNs, fmtMs, fmtPct } from '@/lib/utils';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps,
  MiddleEllipsis,
} from '@/components/ui/DataTable';
import type { DataTableColumn } from '@/lib/dataTable';
import type { CallerRow, TimeRange } from '@/lib/types';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { tracesPivotHref } from '@/lib/pivotHref';
import { PageShell } from '@/components/coremetry/PageShell';
import { tf, useLang, useT, uiT } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// Dynatrace-style "service consumers" / backtrace view. One row per
// distinct (caller service × pod/instance × client IP × user-agent)
// combination calling the inspected service, with RED stats so the
// operator can pinpoint which client is driving load or errors.

// v0.9.257 — local SINCE_MAP replaced by rangeToSince() in lib/utils.ts.
// This copy was correct; the point is that it no longer has to be. No cap
// here: the backtrace endpoint already served '720h' for a 30d selection and
// this change keeps that byte-identical.

// Columns for the shared sortable + resizable DataTable.
const BACKTRACE_COLS: DataTableColumn<CallerRow>[] = [
  { id: 'callerService', label: 'Caller service', sortValue: r => r.callerService, naturalDir: 'asc', width: 176, minWidth: 168 },
  { id: 'hostInstance',  label: 'Host / Instance', width: 168, minWidth: 152, priority: 3 },
  // v0.10.2584 — çağıranın cluster'ı (operatör: Backtrace'te cluster kolonu)
  { id: 'callerCluster', label: 'Cluster', sortValue: r => r.callerCluster ?? '', naturalDir: 'asc', width: 132, minWidth: 118, priority: 3 },
  { id: 'clientUa',      label: 'Client IP / User-Agent', flex: true, minWidth: 166 },
  { id: 'calls',      label: 'Calls', sortValue: r => r.calls,      numeric: true, naturalDir: 'desc', width: 72 },
  { id: 'errorRate',  label: 'Err %', sortValue: r => r.errorRate,  numeric: true, naturalDir: 'desc', width: 80 },
  // Kimlik ve `width` eski p50/p95/p99 sütunlarından kalır: ikisi de kayıtlı genişlik,
  // sıralama ve bağlantıların anahtarı. Veri: gerçek ortalama + en yüksek 5 dk p95/p99.
  { id: 'p50Ms',      label: 'Avg',            sortValue: r => r.avgMs,      numeric: true, naturalDir: 'desc', width: 72 },
  { id: 'p95Ms',      label: 'Highest 5m p95', sortValue: r => r.max5mP95Ms, numeric: true, naturalDir: 'desc', width: 72, headPx: 104 },
  { id: 'p99Ms',      label: 'Highest 5m p99', sortValue: r => r.max5mP99Ms, numeric: true, naturalDir: 'desc', width: 72, headPx: 104 },
  { id: 'lastSeenNs', label: 'Last seen', sortValue: r => r.lastSeenNs, naturalDir: 'desc', width: 160, keepWidth: true, priority: 3 },
  { id: 'actions',    label: '', width: 84, keepWidth: true, priority: 1, hiddenAffordPx: 0 },
];

// Uzun başlık kesilmez, iki satıra iner; ipucu değerin ne olduğunu söyler.
const PEAK_TIP: Record<string, string> = { p95Ms: 'p95', p99Ms: 'p99' };
function peakHead(c: { id: string; label: string }) {
  const q = PEAK_TIP[c.id];
  if (!q) return c.label;
  return <span title={uiT('ui.m.highest5mTip', { q })}
    style={{ display: 'inline-block', maxWidth: 'calc(100% - 16px)', whiteSpace: 'normal', verticalAlign: 'bottom' }}>{c.label}</span>;
}

function BacktraceInner() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [searchParams] = useSearchParams();
  const svc = searchParams.get('name') ?? '';
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  if (!svc) {
    return (
      <>
        <Topbar title={tn('page.backtrace')} range={range} onRangeChange={setRange} />
        <PageShell><Empty icon="⚠" title={uiT('ui.m.missingServiceName')} /></PageShell>
      </>
    );
  }
  return (
    <>
      <Topbar title={`${tn('page.backtrace')} · ${svc}`} range={range} onRangeChange={setRange} />
      <PageShell><BacktraceBody svc={svc} range={range} /></PageShell>
    </>
  );
}

/** Backtrace gövdesi (çağıran KPI'ları + süzgeç + tablo). Klasik sayfa ve
 *  üçlü prototipin servis sayfasındaki Backtrace sekmesi AYNI gövdeyi çizer;
 *  `embedded` yalnız "← Service overview" geri bağlantısını gizler. */
export function BacktraceBody({ svc, range, embedded = false }: { svc: string; range: TimeRange; embedded?: boolean }) {
  const tn = useT();
  const lang = useLang(); // v0.10.2488 — hover kartı ölçüleri
  const [filter, setFilter] = useState('');
  const filterRef = useRef<HTMLInputElement>(null);

  // Keyed on (service, since) — the hook skips the fetch entirely
  // when svc is empty (the "Missing service name" branch below).
  // v0.10.2584 (operator-reported) — özel aralık mutlak from/to ile gider;
  // eskiden süreye çevrilip "şimdiden geriye" okunuyordu (03:34–03:45 seçiliyken
  // satırlar 10:29'u gösteriyordu). Hazır aralıklarda since aynen.
  const btOpts = useMemo(() => range.preset === 'custom'
    ? { ...timeRangeToNs(range), limit: 200 }
    : { since: rangeToSince(range).since, limit: 200 }, [range]);
  const btQ = useServiceBacktrace(svc, btOpts);
  // Memoized so the tri-state mapping keeps a stable identity for
  // the filtered/totals memos below.
  const data = useMemo<CallerRow[] | null | undefined>(
    () => btQ.isPending ? undefined : btQ.isError ? null : btQ.data?.callers ?? [],
    [btQ.isPending, btQ.isError, btQ.data]);

  const filtered = useMemo(() => {
    if (!data) return [];
    const f = filter.trim().toLowerCase();
    return !f ? data : data.filter(r =>
      r.callerService.toLowerCase().includes(f) ||
      r.callerHost.toLowerCase().includes(f) ||
      r.callerInstance.toLowerCase().includes(f) ||
      (r.callerCluster ?? '').toLowerCase().includes(f) ||
      r.clientAddress.toLowerCase().includes(f) ||
      r.userAgent.toLowerCase().includes(f)
    );
  }, [data, filter]);

  // Shared sortable + resizable table over the filtered callers.
  const dt = useDataTable<CallerRow>({
    storageKey: 'backtrace', columns: BACKTRACE_COLS,
    rows: filtered, initialSort: { id: 'calls', dir: 'desc' },
  });

  // Top-line KPIs across the visible (filtered) row set so the
  // operator gets a quick "scope of inbound traffic" feel without
  // tallying calls themselves.
  const totals = useMemo(() => {
    const t = { calls: 0, errors: 0, services: new Set<string>(), instances: new Set<string>() };
    for (const r of filtered) {
      t.calls += r.calls;
      t.errors += r.errors;
      t.services.add(r.callerService);
      if (r.callerHost) t.instances.add(`${r.callerService}/${r.callerHost}`);
    }
    return t;
  }, [filtered]);

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş / eşleşme yok
  // tablonun İÇİNDE, sütun başlıkları durur. "Eşleşme yok" yalnız süzgeç
  // gerçekten etkinken (listeyi süzen AYNI koşul: trim); süzgeç yokken boş
  // liste pencerenin boşluğudur.
  const tableState: Omit<DataTableStateProps<CallerRow>, 'dt'> =
    data === undefined ? { kind: 'loading' }
    : data === null ? { kind: 'error' }
    : filter.trim() ? { kind: 'no-match', onClearFilters: () => setFilter(''), returnFocusRef: filterRef }
    : { kind: 'empty', message: tf('ui.g.noCallerOfWasSeen', lang, { a: svc }) };

  return (
    <>
        <div style={{ display: 'flex', gap: 12, alignItems: 'center', marginBottom: 14, flexWrap: 'wrap' }}>
          {!embedded && <EntityLink to={{ kind: 'service', name: svc, opts: { range } }} card={false} className="sec" style={{
            padding: '5px 12px', border: '1px solid var(--border)',
            borderRadius: 6, fontSize: 12, color: 'var(--text)', textDecoration: 'none',
          }}>{uiT('ui.m.serviceOverview')}</EntityLink>}
          <KPI label={uiT('ui.m.inboundCalls')}      value={fmtNum(totals.calls)} />
          <KPI label={uiT('ui.m.errors')}             value={fmtNum(totals.errors)}
               cls={totals.calls > 0 && totals.errors / totals.calls > 0.05 ? 'err' : 'ok'} />
          <KPI label={uiT('ui.m.callerServices')}    value={String(totals.services.size)} />
          <KPI label={uiT('ui.m.callerInstances')}   value={String(totals.instances.size)} />
        </div>

        <div className="controls" style={{ marginBottom: 8 }}>
          <input ref={filterRef} placeholder={uiT('ui.m.filterByServiceHostClusterIp')}
            aria-label={uiT('ui.m.filterBacktraceByServiceHostIp')}
            value={filter} onChange={e => setFilter(e.target.value)}
            style={{ flex: 1, minWidth: 280 }} />
          {filter && <Button variant="secondary" onClick={() => setFilter('')}>{uiT('ui.m.clear')}</Button>}
        </div>

        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} renderLabel={peakHead} />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                const color = seriesColor(r.callerService);
                const errBad = r.errorRate >= 5;
                const errWarn = !errBad && r.errorRate > 0;
                return (
                  <tr key={i} className="cv-row">
                    <td>
                      {/* v0.10.2488 — hover kartı satırın kendi sayılarıyla (istek yok, A5). */}
                      <EntityLink to={{ kind: 'service', name: r.callerService, opts: { range } }}
                            card={{ metrics: [
                              { label: tn('ek.m.calls'), value: count(r.calls, lang) },
                              { label: tn('ek.m.errors'), value: percent(r.errorRate, lang, { from: 'pct', digits: 2 }) },
                            ] }}
                            style={{ display: 'inline-flex', alignItems: 'center', gap: 8, maxWidth: '100%', color: 'var(--text)', textDecoration: 'none' }}>
                        <span style={{ flex: 'none', width: 8, height: 8, borderRadius: '50%', background: color }} />
                        <span className="dt-trunc" title={r.callerService}>{r.callerService}</span>
                      </EntityLink>
                    </td>
                    {/* v0.10.943 — host/IP kimliği satırın birincil adının (caller) yanında ikincil: 11px → renk (S3). */}
                    <td className="mono cell-muted">
                      {r.callerHost ? <MiddleEllipsis text={r.callerHost} title={[r.callerHost, r.callerInstance].filter((v, j, a) => v && a.indexOf(v) === j).join(' · ')} />
                        : <em style={{ color: 'var(--text3)' }}>—</em>}
                      {r.callerInstance && (
                        <div style={{ color: 'var(--text3)', fontSize: 'var(--fs-2xs)' }}><MiddleEllipsis text={r.callerInstance} /></div>
                      )}
                    </td>
                    <td className="mono cell-muted">{r.callerCluster ? <MiddleEllipsis text={r.callerCluster} /> : <em style={{ color: 'var(--text3)' }}>—</em>}</td>
                    <td className="mono cell-muted">
                      <div>{r.clientAddress || <em style={{ color: 'var(--text3)' }}>—</em>}</div>
                      {r.userAgent && (
                        <div className="dt-trunc" style={{ color: 'var(--text3)', fontSize: 'var(--fs-2xs)' }} title={r.userAgent}>{r.userAgent}</div>
                      )}
                    </td>
                    <td className="num">{fmtNum(r.calls)}</td>
                    <td className={`num ${errBad ? 'cell-err' : errWarn ? 'cell-warn' : ''}`}>
                      {fmtPct(r.errorRate, 2)}
                    </td>
                    <td className="num">{fmtMs(r.avgMs)}</td>
                    <td className="num">{fmtMs(r.max5mP95Ms)}</td>
                    <td className="num">{fmtMs(r.max5mP99Ms)}</td>
                    <td className="cell-muted" title={tsLong(r.lastSeenNs)}>
                      {tsLong(r.lastSeenNs)}
                    </td>
                    <td className="col-actions">
                      {/* Drill-in: open the trace list filtered to traces
                          where BOTH services co-occur. ?services=A,B
                          applies a HAVING-based fan-in check on the
                          backend so we land on actual caller × callee
                          traces rather than all traces from either side.
                          v0.7.42 — Operator-reported: these traces were
                          hidden because /traces defaults rootOnly=ON, but a
                          caller→callee hop is mid-trace, not a root span.
                          Force rootOnly=false so the co-occurring traces
                          actually show. (view=list is the default tab since
                          v0.7.37 but kept explicit.) */}
                      <Link
                        to={tracesPivotHref({
                          window: range,
                          services: [r.callerService, svc],
                          view: 'list',
                        })}
                        title={uiT('ui.m.tracesWhereCalled', { a: r.callerService, b: svc })}
                        style={embedded ? { fontSize: 'var(--fs-sm)', color: 'var(--accent2)' } : {
                          fontSize: 11, padding: '3px 10px',
                          background: 'var(--bg3)', border: '1px solid var(--border)',
                          borderRadius: 4, color: 'var(--accent2)', textDecoration: 'none',
                        }}>
                        {uiT('ui.m.traces3')}
                      </Link>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
    </>
  );
}

function KPI({ label, value, cls }: { label: string; value: string; cls?: string }) {
  return (
    <div className="stat-box" style={{
      padding: '4px 12px', border: '1px solid var(--border)',
      borderRadius: 6, background: 'var(--bg2)',
    }}>
      <div style={{ fontSize: 'var(--fs-2xs)', color: 'var(--text3)', textTransform: 'uppercase', letterSpacing: 0.4 }}>{label}</div>
      <div className={cls} style={{ fontSize: 14, fontWeight: 600 }}>{value}</div>
    </div>
  );
}

export default function BacktracePage() {
  return (
    <Suspense fallback={<Spinner />}>
      <BacktraceInner />
    </Suspense>
  );
}
