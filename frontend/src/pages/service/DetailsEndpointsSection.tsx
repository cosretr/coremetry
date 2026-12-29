import { useMemo, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useEndpoints, useClusters } from '@/lib/queries';
import { useAuth } from '@/components/AuthProvider';
import { useDataTable, DataTableHead, DataTableColgroup, DataTableState, type DataTableStateProps } from '@/components/ui/DataTable';
import { IconButton } from '@/components/ui';
import { LazyMount } from '@/components/LazyMount';
import type { DataTableColumn } from '@/lib/dataTable';
import type { TimeRange } from '@/lib/types';
import { stopRowClick } from '@/lib/a11y';
import { rowClickHandlers, fmtNum, fmtMs, fmtPct } from '@/lib/utils';
import { encodeRange } from '@/lib/urlState';
import { endpointDetailHref } from '@/pages/endpoints/endpointParam';
import { tracesLink } from '@/pages/endpoints/links';
import { RouteAlertModal } from '@/pages/alerts/RouteAlertModal';
import { ClusterModeToggle } from '@/components/ClusterModeToggle'; // v0.10.717
import { topByTimeShare, mergePerCluster, shareBar, parseEndpointsMode, type ClusterEndpointRow } from './detailsEndpoints';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { t, useLang, tf } from '@/lib/i18n';

// DetailsEndpointsSection — v0.10.715 (servis sekmeleri etüdü dilim 1,
// mockup 3b03fe22 şerh 4; operatör onayı 2026-09-13). Bugüne dek "Top
// endpoints" yalnız Overview'daydı; Details'e süre payına göre ilk 8
// endpoint, hata oranı, p50/p99, satırda Traces + ⚠ alarm (v0.10.705 route
// hedefli kural) ve tam liste linki.
//
// MULTI-CLUSTER (operatör ilkesi 2026-09-13): kapsam Topbar Cluster
// seçicisinden (?cluster=), ikinci seçici çizilmez. Kip "birleşik | cluster
// başına" (?epmode=cluster, replace:true): cluster başına kipte her cluster
// için ayrı okuma (≤ useClusters listesi, limit 20) ve tüm cluster'lar
// birlikte süre payına göre sıralanır — hangi cluster'ın hangi endpoint'i
// pahalı, tek tabloda. DÜRÜSTLÜK: cluster süzgeci spanmetrics_1m'i
// diskalifiye eder (v0.9.943, cluster boyutu yok) → ham yol; başlık bunu
// söyler. Tek cluster kapsamındayken kip gizlenir.
const TOP_N = 8;
const PER_CLUSTER_LIMIT = 20;

// v0.10.929 (K5) — sağlıklı dal nötr (b-gray); eşikler değişmedi, renk yalnız sapmaya.
function errBadge(rate: number): string {
  return `badge ${rate > 5 ? 'b-err' : rate > 1 ? 'b-warn' : 'b-gray'}`;
}
// v0.10.1424 — Calls column uses the shared fmtNum (K/M/B/T); the local K/M
// copy is gone.

const COLS_BASE: DataTableColumn<ClusterEndpointRow>[] = [
  { id: 'path',  label: 'Endpoint', sortValue: r => r.path, naturalDir: 'asc', flex: true, minWidth: 220 },
  { id: 'calls', label: 'Calls',    sortValue: r => r.calls, numeric: true, width: 80 },
  { id: 'err',   label: 'Err %',    sortValue: r => r.errorRate, numeric: true, width: 78 },
  { id: 'p50',   label: 'P50',      sortValue: r => r.p50Ms ?? 0, numeric: true, width: 74 },
  { id: 'p99',   label: 'P99',      sortValue: r => r.p99Ms, numeric: true, width: 78 },
  { id: 'share', label: 'Süre payı', sortValue: r => r.calls * r.avgMs, numeric: true, width: 120 },
  { id: 'act',   label: '',         width: 150 },
];
const COL_CLUSTER: DataTableColumn<ClusterEndpointRow> = { id: 'cluster', label: 'Cluster', sortValue: r => r.cluster, naturalDir: 'asc', width: 120 };

/** v0.10.2132 (S1) — kip URL'den (?epmode, replace:true); bölüm başlığı
 *  (Service.tsx, CollapsedSection) ve gövde AYNI hook'u okur. */
export function useEndpointsMode() {
  const [sp, setSp] = useSearchParams();
  const scopeCluster = sp.get('cluster') ?? '';
  const mode = scopeCluster ? 'combined' : parseEndpointsMode(sp.get('epmode'));
  const setMode = (m: 'combined' | 'cluster') => setSp(prev => {
    const next = new URLSearchParams(prev);
    if (m === 'cluster') next.set('epmode', 'cluster'); else next.delete('epmode');
    return next;
  }, { replace: true });
  return { scopeCluster, mode, setMode };
}

/** v0.10.2132 (S1) — açık bölüm başlığının parçaları (eski SectionHead'in
 *  rozet / meta / eylem / kaynak yuvaları; içerik aynı). */
export function useEndpointsHeadParts({ service, range }: { service: string; range: TimeRange }) {
  const lang = useLang();
  const { scopeCluster, mode, setMode } = useEndpointsMode();
  const rangeParam = encodeRange(range);
  return {
    source: mode === 'cluster' || scopeCluster ? 'spans · http.route (cluster kapsamı: ham yol)' : 'spanmetrics_1m · http.route',
    badges: <>
      <span className="badge b-gray" title={t('ui.t.entrySpansOnlyServer', lang)}>{t('ui.t.entrySpans', lang)}</span>
      {scopeCluster && <span className="badge b-info mono">cluster: {scopeCluster}</span>}
      {!scopeCluster && (
        <ClusterModeToggle value={mode === 'cluster'} onChange={v => setMode(v ? 'cluster' : 'combined')} label={t('ui.t.breakdownEndpoint', lang)} />
      )}
    </>,
    meta: tf('ui.f.topByTime', lang, { c: TOP_N }),
    actions: <Link to={`/endpoints?service=${encodeURIComponent(service)}&range=${rangeParam}${scopeCluster ? `&cluster=${encodeURIComponent(scopeCluster)}` : ''}`}>{t('ui.t.allEndpoints', lang)}</Link>,
  };
}

// DetailsEndpointsSection — bölümün GÖVDESİ (v0.10.2132'den beri başlık
// Service.tsx'te CollapsedSection; gövde yalnız bölüm AÇIKKEN monte edilir,
// okumaları da o zaman başlar).
export function DetailsEndpointsSection({ service, range, rangeNs, env }: {
  service: string; range: TimeRange; rangeNs: { from: number; to: number }; env: string;
}) {
  const lang = useLang();
  const { scopeCluster, mode } = useEndpointsMode();
  const { user } = useAuth();
  const canEditRules = user?.role === 'admin' || user?.role === 'editor';
  const [alertRow, setAlertRow] = useState<ClusterEndpointRow | null>(null);

  const base = { from: rangeNs.from, to: rangeNs.to, service, env: env || undefined, sort: 'calls', dir: 'desc' as const };
  const combinedQ = useEndpoints({ ...base, cluster: scopeCluster || undefined, limit: 50 });
  const clustersQ = useClusters(rangeNs.from, rangeNs.to);
  const clusters = useMemo(() => (mode === 'cluster' ? (clustersQ.data ?? []) : []), [mode, clustersQ.data]);
  const perCluster = useQueries({
    queries: clusters.map(c => ({
      queryKey: ['endpoints', 'list', { ...base, cluster: c, limit: PER_CLUSTER_LIMIT }],
      queryFn: ({ signal }: { signal?: AbortSignal }) => api.endpoints({ ...base, cluster: c, limit: PER_CLUSTER_LIMIT }, signal),
      staleTime: 30_000,
    })),
  });

  const rows: ClusterEndpointRow[] = useMemo(() => {
    if (mode === 'cluster') {
      return mergePerCluster(clusters, perCluster.map(q => q.data?.rows ?? undefined), TOP_N);
    }
    return topByTimeShare((combinedQ.data?.rows ?? []).map(r => ({ ...r, cluster: scopeCluster })), TOP_N);
  }, [mode, clusters, perCluster, combinedQ.data, scopeCluster]);
  const pending = mode === 'cluster' ? (clustersQ.isPending || perCluster.some(q => q.isPending)) : combinedQ.isPending;
  const failed = mode === 'cluster' ? perCluster.some(q => q.isError) : combinedQ.isError;

  const cols = useMemo(() => (mode === 'cluster' ? [COLS_BASE[0], COL_CLUSTER, ...COLS_BASE.slice(1)] : COLS_BASE), [mode]);
  const rangeParam = encodeRange(range);
  // v0.10.1414 — satır GERÇEK link: düz tık SPA gezinmesi (eskiden
  // window.location.assign = tam sayfa yeniden yükleme), Ctrl/⌘/orta tık yeni
  // sekme; adres değişmedi.
  const navigate = useNavigate();
  const epHref = (r: ClusterEndpointRow) => endpointDetailHref({ service, path: r.path, sig: false },
    { range: rangeParam, env: env || undefined, cluster: (r.cluster || scopeCluster) || undefined });
  const dt = useDataTable<ClusterEndpointRow>({
    storageKey: 'svc-dtl-endpoints', columns: cols, rows,
    initialSort: { id: 'share', dir: 'desc' },
  });
  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Sıra eskisiyle aynı (bekliyor → hata → boş); hata
  // satırı eskinin çaresini (pencereyi daralt / yeniden dene) taşır.
  const tableState: Omit<DataTableStateProps<ClusterEndpointRow>, 'dt'> =
    pending ? { kind: 'loading' }
    : failed ? { kind: 'error', message: 'Endpoint listesi okunamadı — bu bir boş sonuç değil, okuma hatası; pencereyi daralt ya da yeniden dene.' }
    : { kind: 'empty', message: "Bu pencerede giriş endpoint'i yok — servis server/consumer span üretmiyor ya da kapsam dışı." };

  return (
    <>
      {mode === 'cluster' && <p className="field-hint">{clusters.length} cluster</p>}
      <div className="ov-mb">
        <LazyMount minHeight={200}>
          <div className="table-wrap">
            <table {...dt.tableProps}>
              <DataTableColgroup dt={dt} />
              <DataTableHead dt={dt} />
              <tbody>
                {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                  const href = epHref(r);
                  return (
                  <tr key={`${r.cluster}|${r.path}`} {...dt.rowProps(i)}
                      {...rowClickHandlers(href, () => navigate(href))}>
                    <td><Link to={href} onClick={stopRowClick} className="mono cell-link cell-link--block" title={r.path}>{r.path}</Link></td>
                    {mode === 'cluster' && (
                      <td className="mono" onClick={e => e.stopPropagation()}>
                        {r.cluster
                          ? <EntityLink to={{ kind: 'record', rec: { type: 'cluster', id: r.cluster, name: r.cluster, clusterId: r.cluster }, opts: { range } }} title={t('ui.t.clusterDetails', lang)}>{r.cluster}</EntityLink>
                          : '—'}
                      </td>
                    )}
                    <td className="num">{fmtNum(r.calls)}</td>
                    <td className="num"><span className={errBadge(r.errorRate)}>{fmtPct(r.errorRate, 1)}</span></td>
                    <td className="num">{r.p50Ms != null ? fmtMs(r.p50Ms) : '—'}</td>
                    <td className="num">{fmtMs(r.p99Ms)}</td>
                    <td><div title={`pencere içi toplam süre ≈ ${(r.calls * r.avgMs / 60000).toFixed(1)} dk`}
                      style={{ height: 7, borderRadius: 2, width: `${Math.max(4, shareBar(r, rows) * 100)}%`,
                        background: r.errorRate > 1 ? 'var(--warn)' : 'var(--teal)' }} /></td>
                    <td onClick={e => e.stopPropagation()}>
                      <Link to={tracesLink(r, range, env || undefined, (r.cluster || scopeCluster) || undefined)} className="accent" style={{ fontSize: 11, padding: '2px 8px' }}>Traces →</Link>
                      {canEditRules && (
                        <IconButton size="sm" icon={<span aria-hidden="true">⚠</span>} aria-label={t('ui.t.alertRuleRoute', lang)}
                          tooltip={t('ui.t.thresholdAlertRouteP95', lang)} onClick={() => setAlertRow(r)} />
                      )}
                    </td>
                  </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </LazyMount>
      </div>
      {alertRow && (
        <RouteAlertModal open onClose={() => setAlertRow(null)} env={env || undefined}
          target={{ service, route: alertRow.path }} />
      )}
    </>
  );
}
