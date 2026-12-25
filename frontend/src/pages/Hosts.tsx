import { useCallback, useMemo, useState } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router';
import { entityHref, nodeHref } from '@/lib/entityHref';
import { useQuery, useQueries, keepPreviousData, type UseQueryResult } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { api } from '@/lib/api';
import { timeRangeToNs, fmtBytes, fmtAgoNs, rowClickHandlers } from '@/lib/utils';
import { useUrlRange } from '@/lib/useUrlRange';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState,
  type ColumnDef, type DataTableStateProps,
} from '@/components/ui/DataTable';
import type { ClusterNodesResponse, HostKindsGap, HostRow, TimeRange } from '@/lib/types';
import { attentionText, attentionTone } from './host/hostStackView';
import { buildHostRows, hostStatus, rangeEndsNow, serverSort, type HostListRow } from './host/hostRows';
import { createLimiter, NODE_READS_MAX } from './host/nodeReads';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { LIVE_META } from '@/lib/autoRefresh';
import { PageShell } from '@/components/coremetry/PageShell';
import { t, tf, useT, useLang, type Lang } from '@/lib/i18n';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { bytes } from '@/lib/format/bytes';
import { percent } from '@/lib/format/percent';

const HOST_CLUSTER_ID = '(host)';

// /hosts — host/pod inventory (v0.8.449, SigNoz/Uptrace gap-closure
// Wave 3 / A4). One row per host_name emitting metrics in the window:
// latest CPU / memory, which services run there, liveness. The global
// sibling of the Service Overview "Instances" card; row click opens a
// host's own entity page (/entity?id=host:<name>) with the trend and
// the per-service breakdown (no drawer — operator 2026-12-16). Window clamps to ≤6h server-side — this page
// answers "what runs where NOW", not archaeology.

// v0.10.943 (tablo standardı dilim 3) — hücre görünümü kolon bayraklarında:
// 11px ikincil hücreler tablo boyunda, hiyerarşi renkle (S3); % eşik rengi ton.
type Row = HostListRow;

const hostCols = (lang: Lang): ColumnDef<Row>[] => [
  { id: 'host',     label: 'Host',      sortValue: r => r.host,      naturalDir: 'asc', width: 230 },
  // Operatör 2026-12-25 — tür ve dikkat (/api/hosts/attention): listeyi bekletmez.
  { id: 'kind', label: t('hoststack.col.kind', lang), sortValue: r => r.kinds.join(' · '), naturalDir: 'asc', width: 130 },
  { id: 'attention', label: t('hoststack.col.attention', lang), sortValue: r => r.attention.length, width: 240,
    tone: r => attentionTone(r.attention) },
  // Operatör 2026-12-25 — pod'un koştuğu node + cluster; node kendi pod'larının yanında sıralanır.
  { id: 'server', label: t('hoststack.col.server', lang), sortValue: serverSort, naturalDir: 'asc', width: 220 },
  { id: 'zone',     label: 'Zone',      sortValue: r => r.zone ?? '', naturalDir: 'asc', width: 100, tone: () => 'muted' },
  { id: 'services', label: 'Services',  sortValue: r => r.services.join(','), naturalDir: 'asc', width: 220 },
  { id: 'cpuPct',   label: 'CPU %',     sortValue: r => (r.hasCpu === false ? -1 : r.cpuPct), numeric: true, width: 90,
    tone: r => (r.hasCpu === false ? 'faint' : r.cpuPct > 85 ? 'err' : r.cpuPct > 60 ? 'warn' : undefined) },
  { id: 'memBytes', label: 'Memory',    sortValue: r => r.memBytes,  numeric: true, width: 100,
    tone: r => (r.memBytes > 0 ? undefined : 'faint') },
  { id: 'memPct',   label: 'Mem %',     sortValue: r => r.memPct,    numeric: true, width: 80,
    tone: r => (r.memPct > 85 ? 'err' : r.memPct > 60 ? 'warn' : 'faint') },
  // Windows host fikstürü — host'un fiziksel belleği (system.memory.usage).
  { id: 'memTotal', label: 'Total mem', sortValue: r => r.memTotalBytes ?? 0, numeric: true, width: 100, tone: () => 'faint' },
  { id: 'up',       label: 'Status',    sortValue: r => hostStatus(r, lang).rank, numeric: true, width: 80 },
  { id: 'lastSeen', label: 'Last seen', sortValue: r => r.lastSeen,  numeric: true, width: 110, tone: () => 'faint' },
];

/** "node · cluster": hücrenin ipucu; kırpılınca cluster kaybolmasın. */
const serverText = (r: Row): string => (r.server ? [r.server.node, r.server.cluster].filter(Boolean).join(' · ') : '');

/** Pod → koştuğu node (+ cluster); node → cluster'ı. */
function ServerCell({ row, range, lang }: { row: Row; range: TimeRange; lang: Lang }) {
  const sv = row.server;
  if (!sv) return <span className="cell-empty">—</span>;
  if (!sv.node) return <>{sv.cluster}</>;
  const n = sv.nodeRow;
  return (
    <>
      <EntityLink to={{ kind: 'record', rec: { type: 'node', id: `node:${sv.clusterId}/${sv.node}`, name: sv.node, clusterId: sv.clusterId }, opts: { range } }}
        card={n ? { metrics: [
          { label: t('hosts.now.cpu', lang), value: percent(n.cpuPct ?? null, lang, { from: 'pct', digits: 0 }) },
          { label: t('hosts.now.memPct', lang), value: percent(n.memPct ?? null, lang, { from: 'pct', digits: 0 }) },
        ] } : undefined}>{sv.node}</EntityLink>
      {` · ${sv.cluster}`}
    </>
  );
}

export default function HostsPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [range, setRange] = useUrlRange('15m');
  // Memoized on range identity — the v0.5.184 incident shape.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const q = useQuery({
    queryKey: ['hosts', from, to],
    queryFn: () => api.hosts(from, to),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
  const rows: HostRow[] | null | undefined =
    q.isPending ? undefined : q.isError ? null : q.data ?? [];

  // Operatör (2026-12-16): host'un çekmecesi YOK — satır host'un entity
  // sayfasına (/entity?id=host:<ad>) gider. Eski ?host= derin linkleri o
  // sayfaya replace ile yönlenir.
  const [params] = useSearchParams();
  const legacyHost = params.get('host');
  const navigate = useNavigate();
  const hostHref = (h: string) => entityHref({ type: 'host', id: `host:${h}`, name: h, clusterId: HOST_CLUSTER_ID }, { range });

  const attQ = useQuery({
    queryKey: ['hosts-attention', from, to],
    queryFn: () => api.hostAttention(from, to),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
  // Operatör 2026-12-25 — tür ve pod sunucusu (/api/hosts/kinds) + pod'ların
  // koştuğu node'lar (/api/clusters/nodes, cluster başına ayrı istek; Clusters
  // ile aynı önbellek; liste gelince başlar, aynı anda en çok 2). Hiçbiri listeyi
  // bekletmez, düşen yalnız kendi alanını boş bırakır.
  const kindsQ = useQuery({
    queryKey: ['hosts-kinds', from, to],
    queryFn: () => api.hostKinds(from, to),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
  const nowRange = useMemo(() => rangeEndsNow(range, Date.now()), [range]);
  const sourcesQ = useQuery({ queryKey: ['cluster-sources'], queryFn: () => api.clusterSources(), staleTime: 60_000 });
  const [limitNodeRead] = useState(() => createLimiter(NODE_READS_MAX));
  const readNodes = nowRange && !!q.data;
  const nodesRead = useQueries({
    queries: (readNodes ? sourcesQ.data?.entries ?? [] : []).map(e => ({
      queryKey: ['cluster-nodes', e.name],
      queryFn: ({ signal }) => limitNodeRead(() => api.clusterNodes(e.name), signal),
      staleTime: 60_000,
      retry: 1,
      meta: LIVE_META,
    })),
    combine: useCallback((qs: UseQueryResult<ClusterNodesResponse>[]) => {
      const entries = sourcesQ.data?.entries ?? [];
      return {
        clusters: qs.map((nq, i) => ({ ...entries[i], nodes: nq.data?.nodes ?? [] })),
        failed: qs.flatMap((nq, i) => (nq.isError ? [entries[i].name] : [])),
        complete: !!sourcesQ.data && qs.length === entries.length && qs.every(nq => nq.data !== undefined),
      };
    }, [sourcesQ.data]),
  });
  // Başlıktaki (?): okunamayan kaynaklar; tür / JBoss / ajan eksikleri yalnız "Tür"de.
  const gaps = useMemo<Record<string, string>>(() => {
    const missing = kindsQ.data?.missing ?? [];
    const label = (m: HostKindsGap) => {
      const name = t(`hoststack.gap.${m.source}`, lang);
      return m.cluster ? `${m.cluster} (${name})` : name;
    };
    const server = [
      ...(sourcesQ.isError ? [t('hoststack.gap.clusters', lang)] : []),
      ...nodesRead.failed,
      ...(kindsQ.isError ? [t('hoststack.gap.kinds', lang)] : []),
      ...missing.filter(m => m.source === 'pods').map(label),
    ];
    const kind = [
      ...server,
      ...missing.filter(m => m.source !== 'pods').map(label),
      ...(attQ.isError ? [t('hoststack.gap.attention', lang)] : []),
    ];
    const text = (names: string[]) => (names.length ? tf('hoststack.gap', lang, { names: names.join(', ') }) : '');
    return { server: text(server), kind: text(kind) };
  }, [sourcesQ.isError, nodesRead.failed, kindsQ.isError, kindsQ.data, attQ.isError, lang]);
  const columns = useMemo(() => hostCols(lang), [lang]);
  const tableRows = useMemo<Row[]>(() => buildHostRows({
    hosts: q.data ?? [], attention: attQ.data ?? [], kinds: kindsQ.data?.hosts ?? [], lang,
    // Liste okunamadıysa node satırları onun yerine geçmez: hata görünür kalır.
    clusters: q.data ? nodesRead.clusters : [], clustersRead: nodesRead.complete,
  }), [q.data, attQ.data, kindsQ.data, nodesRead.clusters, nodesRead.complete, lang]);
  // Yalnız node olarak bilinen satır node sayfasına, öteki satırlar host sayfasına gider.
  const rowHref = (r: Row) => (r.nodeOnly ? nodeHref(r.nodeOnly.clusterId, r.host, range) : hostHref(r.host));

  const dt = useDataTable<Row>({
    storageKey: 'hosts',
    columns,
    rows: tableRows,
    initialSort: { id: 'cpuPct', dir: 'desc' },
    onOpen: r => { const to = rowHref(r); if (to) navigate(to); },
  });

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Koşullar eskisiyle aynı (undefined / null / []);
  // hata metni genel olduğundan varsayılan satır.
  const tableState: Omit<DataTableStateProps<Row>, 'dt'> =
    rows === undefined ? { kind: 'loading' }
    : rows === null ? { kind: 'error' }
    : {
      kind: 'empty',
      message: 'Bu pencerede host metriği yok — host.name etiketli runtime metriği gelmedi. SDK\'larda ya da collector\'da bir OTel resource detector (host / k8s) etkinleştirin.',
    };

  if (legacyHost) return <Navigate to={hostHref(legacyHost)} replace />;

  return (
    <>
      <Topbar title={tn('nav.hosts')} range={range} onRangeChange={setRange} />
      <PageShell>
        <div style={{ color: 'var(--text2)', fontSize: 12, marginBottom: 12 }}>
          Every host/pod that emitted metrics in the window — latest CPU and
          memory per <code>host.name</code> — plus the cluster nodes pods run on. Click a row for the trend and the
          per-service breakdown. Windows are capped at 6h.
        </div>

        <div className="table-wrap">
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} renderLabel={c => (gaps[c.id]
              ? <>{c.label}<span onClick={e => e.stopPropagation()}><HelpTip text={gaps[c.id]} testId={`hosts-gap-${c.id}`} /></span></>
              : c.label)} />
            <tbody>
              {dt.sortedRows.length === 0 ? <DataTableState dt={dt} {...tableState} /> : dt.sortedRows.map((r, i) => {
                // v0.10.943 — rowProps'un `row-selected`i ile `cv-row` tek className (§2c).
                const rp = dt.rowProps(i);
                const href = rowHref(r);
                const st = hostStatus(r, lang);
                return (
                  <tr key={r.key} {...rp}
                    className={[rp.className, 'cv-row'].filter(Boolean).join(' ')}
                    // Hedefi olmayan satır (adı çözülememiş ip:port node) tıklanır görünmez.
                    {...(href ? rowClickHandlers(href, () => navigate(href)) : { 'data-row-action': undefined })}>
                    <td>
                      {href
                        ? <Link to={href} onClick={stopRowClick} className="mono cell-link cell-link--block" style={{ fontWeight: 500 }} title={r.host}>{r.host}</Link>
                        : <span className="mono" title={r.host}>{r.host}</span>}
                    </td>
                    <DataTableCell dt={dt} col="kind" row={r} value={r.kinds.join(' · ')} title={r.osText || undefined} />
                    <DataTableCell dt={dt} col="attention" row={r} value={attentionText(r.attention, lang)} />
                    <DataTableCell dt={dt} col="server" row={r} value={serverText(r)}
                      title={!r.server && r.podMatches > 1 ? tf('hoststack.podMatches', lang, { n: r.podMatches }) : undefined}
                      onClick={r.server?.node ? e => e.stopPropagation() : undefined}>
                      <ServerCell row={r} range={range} lang={lang} />
                    </DataTableCell>
                    <DataTableCell dt={dt} col="zone" row={r} value={r.zone} />
                    <td onClick={e => e.stopPropagation()}>
                      <span style={{ fontSize: 11, color: 'var(--text2)' }} title={r.services.join(', ')}>
                        {r.services.slice(0, 2).map((s, i) => (
                          <span key={s}>
                            {i > 0 && ', '}
                            <EntityLink to={{ kind: 'service', name: s, opts: { range } }} style={{ fontSize: 11 }}>{s}</EntityLink>
                          </span>
                        ))}
                        {r.services.length > 2 && ` +${r.services.length - 2}`}
                        {r.nodeOnly && '—'}
                      </span>
                    </td>
                    <DataTableCell dt={dt} col="cpuPct" row={r} value={r.hasCpu === false ? '—' : r.cpuPct.toFixed(1)} />
                    <DataTableCell dt={dt} col="memBytes" row={r} value={r.memBytes > 0 ? fmtBytes(r.memBytes) : '—'} />
                    <DataTableCell dt={dt} col="memPct" row={r} value={r.memPct > 0 ? r.memPct.toFixed(0) : '—'} />
                    <DataTableCell dt={dt} col="memTotal" row={r} value={bytes(r.memTotalBytes, lang)} />
                    <td>
                      {/* v0.10.929 (K5) — 'up' sağlıklı durum: nötr; 'stale' bir sapma → amber. */}
                      {st.word
                        ? <span className={`badge ${st.tone === 'err' ? 'b-err' : st.tone ? 'b-warn' : 'b-gray'}`} title={st.title}>{st.word}</span>
                        : <span className="cell-empty">—</span>}
                    </td>
                    <DataTableCell dt={dt} col="lastSeen" row={r} value={r.nodeOnly ? '' : fmtAgoNs(r.lastSeen)} />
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
