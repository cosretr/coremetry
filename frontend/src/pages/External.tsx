import { useMemo } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { api } from '@/lib/api';
import { timeRangeToNs, fmtNum, fmtFixed, rowClickHandlers } from '@/lib/utils';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import type { ExternalHost } from '@/lib/types';
import { entityTargetHref } from '@/lib/entityKinds';
import { externalDrawerRedirect } from '@/pages/external/externalHostHref';
import { PageShell } from '@/components/coremetry/PageShell';
import { useT } from '@/lib/i18n';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';

// /external — third-party API inventory (v0.8.446, SigNoz/Uptrace
// gap-closure Wave 3 / A1). One row per external destination the
// instrumented services called in the window: category badge from
// the server-side vendor catalogue, RED metrics, and which services
// depend on it. Row click opens the host's full page (/external/host;
// 2026-12-20 the right-side ?host= drawer retired, old links redirect).
// Data source is topology_edges_5m
// (node_kind='external') — external identity today is peer.service
// on client spans; the server.address semconv fallback ships as the
// v2 aggregator slice.

// v0.10.929 (K5) — kategori renk almaz (adım 1 KindBadge emsali): eski
// CATEGORY_TONE payments'ı kırmızı, cloud/cdn'i yeşil basıyordu — ikisi de
// sapma ya da geçiş değil. Ayrımı kategorinin kelimesi taşır.
function CategoryBadge({ category }: { category?: string }) {
  if (!category) return <span style={{ color: 'var(--text3)' }}>—</span>;
  return <span className="badge b-gray">{category}</span>;
}

// v0.10.943 — tablo standardı dilim 3: hücre görünümü kolon bayraklarında
// (mono / numeric / tone); sayılar arayüz fontunda (S2).
const EXT_COLS: ColumnDef<ExternalHost>[] = [
  { id: 'host',      label: 'Host',       sortValue: r => r.display || r.host, naturalDir: 'asc', width: 260, mono: true },
  { id: 'category',  label: 'Category',   sortValue: r => r.category ?? '',    naturalDir: 'asc', width: 110 },
  { id: 'calls',     label: 'Calls',      sortValue: r => r.calls,     numeric: true, width: 100 },
  { id: 'rpm',       label: 'Req/min',    sortValue: r => r.calls,     numeric: true, width: 90 },
  { id: 'errorRate', label: 'Error %',    sortValue: r => r.errorRate, numeric: true, width: 90,
    tone: r => (r.errorRate > 5 ? 'err' : r.errorRate > 1 ? 'warn' : 'faint') },
  { id: 'avgMs',     label: 'Avg ms',     sortValue: r => r.avgMs,     numeric: true, width: 90 },
  { id: 'p99Ms',     label: 'P99 ms',     sortValue: r => r.p99Ms,     numeric: true, width: 90,
    tone: r => (r.p99Ms > 1000 ? 'err' : r.p99Ms > 200 ? 'warn' : undefined) },
  { id: 'callers',   label: 'Callers',    sortValue: r => r.callers,   numeric: true, width: 200 },
];

export default function ExternalPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // Memoized on range identity — the v0.5.184 incident shape.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const windowMin = Math.max((to - from) / 60e9, 1);
  const q = useQuery({
    queryKey: ['external', from, to],
    queryFn: () => api.external(from, to),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
  const rows: ExternalHost[] | null | undefined =
    q.isPending ? undefined : q.isError ? null : q.data ?? [];

  // 2026-12-20 — satır tıkı tek hostun TAM SAYFASI (/external/host). Hedef
  // entity modelinden (`ext:<host>` → entityTargetHref); pencere + env taşınır.
  // Eski çekmece adresi (`/external?host=`) aynı sorgu dizesiyle oraya yönlenir:
  // paylaşılmış bağlantılar ve sunucunun CoSRE yanıt linkleri kırılmaz.
  const [params] = useSearchParams();
  const { search } = useLocation();
  const navigate = useNavigate();
  const legacyTarget = externalDrawerRedirect(search);
  const hostHref = (h: string) => entityTargetHref({
    kind: 'external', host: h, opts: { range: params.get('range'), env: params.get('env') },
  }) ?? '/external';

  const dt = useDataTable<ExternalHost>({
    storageKey: 'external',
    columns: EXT_COLS,
    rows: rows ?? [],
    initialSort: { id: 'calls', dir: 'desc' },
    // mT3 — klavye j/k/Enter satır açma. Tık zaten bağlıydı; onOpen
    // aynı eylemi klavyeye de veriyor (fare-only afordans sonu).
    onOpen: r => navigate(hostHref(r.host)),
  });

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Boş satır eski açıklamayı (hangi öznitelikler,
  // geçmiş geriye doldurulmaz) tek cümlede taşır.
  const tableState: Omit<DataTableStateProps<ExternalHost>, 'dt'> =
    rows === undefined ? { kind: 'loading' }
    : rows === null ? { kind: 'error' }
    : {
        kind: 'empty',
        message: "Bu pencerede dış çağrı yok — hiçbir giden istemci span'i peer.service, server.address ya da net.peer.name "
          + 'ile üçüncü taraf bir hedef adlandırmadı. SDK\'ların bu öznitelikleri yayıyorsa dış çağrılar burada kendiliğinden '
          + 'görünür (yalnız yeni trafik — geçmiş geriye doldurulmaz).',
      };

  if (legacyTarget) return <Navigate to={legacyTarget} replace />;

  return (
    <>
      <Topbar title={tn('nav.external')} range={range} onRangeChange={setRange} />
      <PageShell>
        <div style={{ color: 'var(--text2)', fontSize: 12, marginBottom: 12 }}>
          Third-party dependencies discovered from outbound client spans
          (<code>peer.service</code>, or <code>server.address</code> /{' '}
          <code>net.peer.name</code> on unanswered HTTP/RPC calls). Click a row
          for the host's page: traffic trend and which services depend on it.
        </div>

        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                const rp = dt.rowProps(i, r);
                const href = hostHref(r.host);
                return (
                  <tr key={r.host} {...rp}
                    {...rowClickHandlers(href, () => navigate(href))}
                    className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}>
                    <DataTableCell dt={dt} col="host" row={r}>
                      <Link to={href} onClick={stopRowClick} className="cell-link cell-link--block" style={{ fontWeight: 500 }}
                        title={r.topLabels.length ? `Top operations:\n${r.topLabels.join('\n')}` : r.host}>
                        {r.display
                          ? <>{r.display} <span style={{ color: 'var(--text3)', fontWeight: 400 }}>({r.host})</span></>
                          : r.host}
                      </Link>
                    </DataTableCell>
                    <DataTableCell dt={dt} col="category" row={r}><CategoryBadge category={r.category} /></DataTableCell>
                    <DataTableCell dt={dt} col="calls" row={r} value={fmtNum(r.calls)} />
                    <DataTableCell dt={dt} col="rpm" row={r} value={fmtFixed(r.calls / windowMin, 1)} />
                    <DataTableCell dt={dt} col="errorRate" row={r} value={r.errorRate.toFixed(2)} />
                    <DataTableCell dt={dt} col="avgMs" row={r} value={r.avgMs.toFixed(1)} />
                    <DataTableCell dt={dt} col="p99Ms" row={r} value={r.p99Ms.toFixed(0)} />
                    {/* v0.10.943 — kolon `numeric` (başlık sağda) ama hücre bugünkü gibi
                        sola yaslı metin: cellProps'un `num`u burada kullanılmaz. */}
                    <td onClick={e => e.stopPropagation()}>
                      <span style={{ fontSize: 11, color: 'var(--text2)' }}
                        title={r.callerNames.join(', ')}>
                        {r.callers}{' · '}
                        {r.callerNames.slice(0, 3).map((c, i) => (
                          <span key={c}>
                            {i > 0 && ', '}
                            <EntityLink to={{ kind: 'service', name: c, opts: { range } }}
                              style={{ fontSize: 11 }}>{c}</EntityLink>
                          </span>
                        ))}
                        {r.callers > 3 && ` +${r.callers - 3}`}
                      </span>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </PageShell>
    </>
  );
}
