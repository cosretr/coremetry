import { HostName } from '@/components/coremetry/HostName';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { stopRowClick } from '@/lib/a11y'; // v0.10.455 (dış denetim D3 dilim 3); v0.10.1414 satır linki
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router';
import { entityHref, nodeHref } from '@/lib/entityHref';
import { useQuery, useQueries, keepPreviousData, type UseQueryResult } from '@tanstack/react-query';
import { Topbar } from '@/components/Topbar';
import { api, apiErrorText } from '@/lib/api';
import { timeRangeToNs, rowClickHandlers } from '@/lib/utils';
import { useUrlRange } from '@/lib/useUrlRange';
import { useUrlParams } from '@/lib/urlSchema';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableCell, DataTableState, resolveInitialSort, ROW_H,
  type DataTableStateProps, type SortState,
} from '@/components/ui/DataTable';
import type { ClusterNodesResponse, HostKindsGap, TimeRange } from '@/lib/types';
import {
  buildHostRows, hostStatus, isSilent, lastAge, rangeEndsNow, type HostListRow,
} from './host/hostRows';
import { cpuCell, memCell, type UsageCell } from './host/hostUsage';
import { indexProblems } from './host/hostAttention';
import { hostSentence, rowAttention, type RowAttention } from './host/hostListAttention';
import { activeFilters, filterHosts, holdOrder, hostFacets, HOSTS_URL_SPEC, NO_FILTER, sortHosts } from './host/hostList';
import { AGENT_COL, DEFAULT_SORT, hostColumnModel, hostCols, memTotalOf, netBps, SORT_IDS, type AttMap } from './host/hostColumns';
import { createLimiter, NODE_READS_MAX } from './host/nodeReads';
import { ListPage } from '@/components/coremetry/ListPage';
import { WindowedRows, WINDOW_FROM } from '@/components/coremetry/WindowedRows';
import { ColumnsMenu } from '@/components/coremetry/ColumnsMenu';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { HostListSentence } from '@/components/coremetry/host/HostListSentence';
import { HostListFilters } from '@/components/coremetry/host/HostListFilters';
import { FIELD_SM, FIELD_SURFACE } from '@/components/coremetry/Field/fieldSurface';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { LIVE_META } from '@/lib/autoRefresh';
import { t, tf, useT, useLang, type Lang } from '@/lib/i18n';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { bytes, bytesShort } from '@/lib/format/bytes';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';

const HOST_CLUSTER_ID = '(host)';
const MAX_WINDOW_NS = 6 * 3600e9; // sunucu sınırı (chstore.ClampHostWindow)

// /hosts — pod, node ve sunucular tek listede (v0.8.449; Host'lar planı dilim 4,
// operatör onayı 2026-12-25, mockup docs/frontend/mockups/hostlar-sayfasi.html).
// Sayfa önce neyin dikkat istediğini VE neye bakıldığını söyler; her sayının
// yanında paydası ya da kaynağı yazar. Kurallar SAF dosyalarda: satır
// host/hostRows, sayı host/hostUsage, dikkat kuralı host/hostAttention, hücre + cümle host/hostListAttention,
// süzgeç + sıra host/hostList.
//
// Satır hedefi: yeri kesin bilinen pod → /pod, node → node sayfası, gerisi
// host'un entity sayfası (/entity?id=host:<ad>; çekmece yok, operatör
// 2026-12-16). Pencere sunucuda ≤6 sa'e kırpılır.
type Row = HostListRow;

/** "node · cluster": hücrenin ipucu; kırpılınca cluster kaybolmasın. */
const serverText = (r: Row): string => (r.server ? [r.server.node, r.server.cluster].filter(Boolean).join(' · ') : '');

/** Pod → koştuğu node (+ cluster); node → cluster'ı. */
function ServerCell({ row, range, lang }: { row: Row; range: TimeRange; lang: Lang }) {
  const sv = row.server;
  if (!sv) return <span className="cell-empty">—</span>;
  // Satır node'un kendisiyse adı ilk sütunda durur.
  if (!sv.node || row.node) return <>{sv.cluster}</>;
  const n = sv.nodeRow;
  return (
    <>
      <EntityLink to={{ kind: 'record', rec: { type: 'node', id: `node:${sv.clusterId}/${sv.node}`, name: sv.node, clusterId: sv.clusterId }, opts: { range } }}
        card={n ? { metrics: [
          { label: t('hosts.now.cpu', lang), value: percent(n.cpuPct ?? null, lang, { from: 'pct', digits: 0 }) },
          { label: t('hosts.now.memPct', lang), value: percent(n.memPct ?? null, lang, { from: 'pct', digits: 0 }) },
        ] } : undefined}>{sv.node}</EntityLink>
      <span className="cell-faint">{` · ${sv.cluster}`}</span>
    </>
  );
}

/** Boş = denetlendi, sorun yok. "—" = denetlenemedi. İkisi asla aynı görünmez. */
function attentionTitle(a: RowAttention, lang: Lang): string {
  const reasons = a.unchecked.map(u => u.text).join(', ');
  if (!a.notes.length) return reasons ? tf('hosts.att.unchecked', lang, { reasons }) : a.checked;
  return [...a.notes.map(n => n.title ?? n.text), ...(reasons ? [tf('hosts.att.partly', lang, { reasons })] : [])].join('\n');
}

function AttentionCell({ a }: { a: RowAttention }) {
  if (!a.notes.length) return a.unchecked.length ? <span className="cell-empty">—</span> : null;
  return (
    <>
      {a.notes.map((n, i) => (
        <span key={n.text} className={n.tone === 'err' ? 'cell-err' : 'cell-warn'}>
          {i > 0 && ' · '}
          {n.href ? <Link to={n.href} onClick={stopRowClick} className="cell-link">{n.text}</Link> : n.text}
        </span>
      ))}
    </>
  );
}

const UsageText = ({ c }: { c: UsageCell }) => (c.main
  ? <><span className={c.tone && `cell-${c.tone}`}>{c.main}</span>{c.rest && <span className="cell-faint">{` ${c.rest}`}</span>}</>
  : <span className="cell-empty">—</span>);

export default function HostsPage() {
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [range, setRange] = useUrlRange('15m');
  // Memoized on range identity — the v0.5.184 incident shape.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const q = useQuery({
    queryKey: ['hosts', from, to],
    // to: yaşlar ("veri yok · 42 dk") bu okumanın pencere sonuna göredir.
    queryFn: async () => ({ to, ...(await api.hosts(from, to)) }),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });

  // Eski ?host= derin linkleri host'un entity sayfasına replace ile yönlenir.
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
  // Açık problemler şu anı anlatır; geçmiş aralıkta sorulmaz (cümle söyler).
  const problemsQ = useQuery({
    queryKey: ['hosts-problems'], queryFn: () => api.hostProblems(), staleTime: 30_000, enabled: nowRange, meta: LIVE_META,
  });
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
        settled: qs.length === entries.length && qs.every(nq => !nq.isPending),
      };
    }, [sourcesQ.data]),
  });
  // Okunamayan kaynaklar: başlıktaki (?) ve cümle; tür / JBoss / ajan eksikleri yalnız "Tür"de.
  const gaps = useMemo(() => {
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
    const heads: Record<string, string> = { server: text(server), kind: text(kind) };
    return { heads, unread: [...kind, ...(problemsQ.isError ? [t('hosts.gap.problems', lang)] : [])] };
  }, [sourcesQ.isError, nodesRead.failed, kindsQ.isError, kindsQ.data, attQ.isError, problemsQ.isError, lang]);

  const toNs = q.data?.to ?? to;
  const allRows = useMemo<Row[]>(() => buildHostRows({
    hosts: q.data?.hosts ?? [], attention: attQ.data ?? [], kinds: kindsQ.data?.hosts ?? [], lang,
    // Liste okunamadıysa node satırları onun yerine geçmez: hata görünür kalır.
    clusters: q.data ? nodesRead.clusters : [], clustersRead: nodesRead.complete, kindsRead: !!kindsQ.data,
  }), [q.data, attQ.data, kindsQ.data, nodesRead.clusters, nodesRead.complete, lang]);
  const att = useMemo<AttMap>(() => {
    const index = indexProblems(problemsQ.data?.items ?? []);
    const src = {
      attentionRead: !!attQ.data,
      problems: !nowRange ? 'past' : !problemsQ.data ? 'failed' : problemsQ.data.truncated ? 'cut' : 'read',
    } as const;
    return new Map(allRows.map(r => [r.key, rowAttention(r, index, src, toNs, lang)]));
  }, [allRows, problemsQ.data, attQ.data, nowRange, toNs, lang]);
  // Cümle ve sayılar ancak bütün okumalar bitince (ya da düşünce) yazılır.
  // Aralık değişince ekranda kalan eski satırlar tam sayılmaz: sıra onlarla sabitlenirdi.
  const stalePage = q.isPlaceholderData || attQ.isPlaceholderData || kindsQ.isPlaceholderData;
  const settled = !!q.data && !stalePage && !attQ.isPending && !kindsQ.isPending
    && (!nowRange || (!problemsQ.isPending && !sourcesQ.isPending && nodesRead.settled));

  // Yeri kesin pod /pod'a, yalnız node olarak bilinen satır node sayfasına, gerisi host sayfasına.
  const rowHref = (r: Row): string | null => (r.nodeOnly ? nodeHref(r.nodeOnly.clusterId, r.host, range)
    : r.pod ? entityHref({ type: 'pod', id: `pod:${r.pod.clusterId}/${r.pod.namespace}/${r.pod.name}`, name: r.pod.name, clusterId: r.pod.clusterId, namespace: r.pod.namespace },
      { range, clusterName: r.pod.cluster, service: r.services.length === 1 ? r.services[0] : undefined })
      : hostHref(r.host));

  // ── Süzgeç: durum URL'de; arama kutusunun taslağı yerel, hemen süzer, 300 ms sonra yazılır.
  const [filter, setFilter] = useUrlParams(HOSTS_URL_SPEC);
  const [qDraft, setQDraft] = useState(filter.q);
  useEffect(() => { setQDraft(filter.q); }, [filter.q]);
  useEffect(() => {
    if (qDraft.trim() === filter.q) return;
    const id = window.setTimeout(() => setFilter({ q: qDraft.trim() }), 300);
    return () => window.clearTimeout(id);
  }, [qDraft, filter.q, setFilter]);
  const active = useMemo(() => ({ ...filter, q: qDraft }), [filter, qDraft]);
  const clear = () => { setQDraft(''); setFilter(NO_FILTER); };
  const facets = useMemo(() => hostFacets(allRows, active, att, (sourcesQ.data?.entries ?? []).map(e => e.name)), [allRows, active, att, sourcesQ.data]);

  // ── Sıra: sayfa sıralar (varsayılan dikkat → CPU; kullanıcının seçimi kazanır),
  // tablo yalnız başlığı ve ?s_hosts='u yönetir. İlk tam çizimden sonra satırlar
  // kendiliğinden yer değiştirmez; sıra ya da aralık değişince yeniden kurulur.
  const columns = useMemo(() => hostCols(lang, att), [lang, att]);
  const [sort, setSort] = useState<SortState>(() => resolveInitialSort('hosts', params.get('s_hosts'), DEFAULT_SORT, null, true, SORT_IDS));
  const live = useMemo(() => sortHosts(allRows, columns, sort), [allRows, columns, sort]);
  const orderSig = `${sort.id}.${sort.dir}|${range.preset}|${range.fromMs ?? ''}-${range.toMs ?? ''}`;
  const [held, setHeld] = useState<{ sig: string; keys: string[] } | null>(null);
  const hold = () => setHeld({ sig: orderSig, keys: live.map(r => r.key) });
  if (settled && held?.sig !== orderSig) hold();
  const order = useMemo(() => (held?.sig === orderSig ? holdOrder(live, held.keys) : { rows: live, changed: false }), [held, orderSig, live]);
  const rows = useMemo(() => filterHosts(order.rows, active, att), [order, active, att]);
  const hasAgent = useMemo(() => allRows.some(r => r.agentVersion), [allRows]);
  const columnModel = useMemo(() => ({ value: hostColumnModel(hasAgent) }), [hasAgent]);
  const dt = useDataTable<Row>({
    storageKey: 'hosts',
    columns,
    columnModel,
    rows,
    initialSort: DEFAULT_SORT,
    sortIds: SORT_IDS,
    serverSort: true,
    onSortChange: setSort,
    onOpen: r => { const href = rowHref(r); if (href) navigate(href); },
  });

  const sentence = useMemo(() => (settled && q.data && allRows.length ? hostSentence({
    rows: live, att, truncated: q.data.truncated, gaps: q.data.gaps ?? [], staleSec: q.data.stale?.ageSec, unread: gaps.unread, past: !nowRange, clamped: to - from > MAX_WINDOW_NS, lang,
  }) : null), [settled, q.data, allRows.length, live, att, gaps.unread, nowRange, from, to, lang]);
  const total = allRows.length;

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun İÇİNDE, başlık durur.
  const tableState: Omit<DataTableStateProps<Row>, 'dt'> =
    q.isPending ? { kind: 'loading' }
    : q.isError && !q.data ? { kind: 'error', message: tf('hosts.readErr', lang, { err: apiErrorText(q.error, t('dataTable.state.error', lang)) }) }
    : total > 0 ? { kind: 'no-match', message: t('hosts.noMatch', lang), onClearFilters: clear }
    : { kind: 'empty', message: t('hosts.empty', lang) };

  if (legacyHost) return <Navigate to={hostHref(legacyHost)} replace />;

  return (
    <>
      <Topbar title={tn('nav.hosts')} range={range} onRangeChange={setRange} />
      <ListPage
        header={total > 0 && <HostListSentence sentence={sentence} hrefOf={rowHref} />}
        search={(
          <Input type="search" className={`${FIELD_SURFACE} ${FIELD_SM}`} value={qDraft} onChange={e => setQDraft(e.target.value)}
            placeholder={t('hosts.search', lang)} aria-label={t('hosts.search.aria', lang)} />
        )}
        filters={<HostListFilters value={active} facets={facets} ready={settled} onChange={setFilter} onClear={clear} />}
        filtersActive={activeFilters(filter)}
        resultInfo={total > 0 && (
          <>
            <span data-testid="hosts-count">{rows.length === total
              ? tf('hosts.count', lang, { n: count(total, lang) })
              : tf('hosts.countOf', lang, { n: count(rows.length, lang), total: count(total, lang) })}</span>
            {order.changed && <Button variant="link" size="xs" title={t('hosts.reorder.title', lang)} onClick={hold}>{t('hosts.reorder', lang)}</Button>}
          </>
        )}
        viewOptions={(
          <ColumnsMenu source={dt} />
        )}>
        <div className="table-wrap soft-wait" aria-busy={q.isPlaceholderData}>
          <table {...dt.tableProps} aria-rowcount={dt.sortedRows.length > WINDOW_FROM ? dt.sortedRows.length + 1 : undefined}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} renderLabel={c => (gaps.heads[c.id]
              ? <>{c.label}<span onClick={e => e.stopPropagation()}><HelpTip text={gaps.heads[c.id]} testId={`hosts-gap-${c.id}`} /></span></>
              : c.label)} />
            {dt.sortedRows.length === 0 ? <tbody><DataTableState dt={dt} {...tableState} /></tbody> : (
              <WindowedRows rows={dt.sortedRows} rowKey={r => r.key} rowHeight={ROW_H} selected={dt.nav.selected}>{(r, i, windowed) => {
                // v0.10.943 — rowProps'un `row-selected`i ile `cv-row` tek className (§2c).
                const rp = dt.rowProps(i);
                const href = rowHref(r);
                const st = hostStatus(r, toNs, lang);
                const a = att.get(r.key);
                const lastSec = isSilent(r) && !r.node ? lastAge(r, toNs) : null;
                const cpu = cpuCell(r.usage, lastSec, lang);
                const mem = memCell(r.usage, lastSec, lang);
                const net = netBps(r);
                return (
                  <tr key={r.key} {...rp}
                    className={[rp.className, windowed ? '' : 'cv-row'].filter(Boolean).join(' ')}
                    aria-rowindex={windowed ? i + 2 : undefined} // 1 = başlık satırı
                    // Hedefi olmayan satır (adı çözülememiş ip:port node) tıklanır görünmez.
                    {...(href ? rowClickHandlers(href, () => navigate(href)) : { 'data-row-action': undefined })}>
                    <td>
                      {href
                        ? <Link to={href} onClick={stopRowClick} className="mono cell-link cell-link--block" title={r.host}><HostName name={r.host} /></Link>
                        : <span className="mono" title={r.host}>{r.host}</span>}
                    </td>
                    <DataTableCell dt={dt} col="kind" row={r} title={(!kindsQ.isPending && r.kindTitle) || undefined}
                      value={r.kinds.join(' · ') || (r.cls === 'unk' && kindsQ.data ? t('hosts.kind.unk', lang) : '')} />
                    <DataTableCell dt={dt} col="attention" row={r} title={a && (settled || a.notes.length > 0) ? attentionTitle(a, lang) : undefined}>
                      {a && (settled || a.notes.length > 0) ? <AttentionCell a={a} /> : <span className="cell-empty">…</span>}
                    </DataTableCell>
                    <DataTableCell dt={dt} col="server" row={r} value={serverText(r)}
                      title={!r.server && r.podMatches > 1 ? tf('hoststack.podMatches', lang, { n: r.podMatches }) : undefined}
                      onClick={r.server?.node && !r.node ? e => e.stopPropagation() : undefined}>
                      <ServerCell row={r} range={range} lang={lang} />
                    </DataTableCell>
                    <DataTableCell dt={dt} col="services" row={r} title={r.services.join(', ') || undefined} onClick={e => e.stopPropagation()}>
                      {r.services.length === 0 ? <span className="cell-empty">—</span> : (
                        <>
                          <EntityLink to={{ kind: 'service', name: r.services[0], opts: { range } }}>{r.services[0]}</EntityLink>
                          {r.services.length > 1 && <span className="cell-faint">{` +${r.services.length - 1}`}</span>}
                        </>
                      )}
                    </DataTableCell>
                    <DataTableCell dt={dt} col="cpuPct" row={r} title={cpu.title}><UsageText c={cpu} /></DataTableCell>
                    <DataTableCell dt={dt} col="memPct" row={r} title={mem.title}><UsageText c={mem} /></DataTableCell>
                    <DataTableCell dt={dt} col="up" row={r} value={st.word} title={st.title} className={st.tone && `cell-${st.tone}`} />
                    <DataTableCell dt={dt} col="namespace" row={r} value={r.pod?.namespace} />
                    <DataTableCell dt={dt} col="memBytes" row={r} value={lastSec == null && r.usage.memUsed != null ? bytesShort(r.usage.memUsed, lang) : ''} title={r.usage.memApp ? t('hosts.fromApp.title', lang) : undefined} />
                    <DataTableCell dt={dt} col="zone" row={r} value={r.zone} />
                    <DataTableCell dt={dt} col="net" row={r} value={net == null ? '' : tf('hosts.net', lang, { v: bytes(net, lang) })}
                      title={net == null ? t('hosts.net.none', lang) : tf('hosts.net.title', lang, { in: bytes(r.node?.netInBps, lang), out: bytes(r.node?.netOutBps, lang) })} />
                    <DataTableCell dt={dt} col="memTotal" row={r} value={bytesOrBlank(memTotalOf(r), lang)} />
                    {hasAgent && <DataTableCell dt={dt} col={AGENT_COL} row={r} value={r.agentVersion} />}
                  </tr>
                );
              }}</WindowedRows>
            )}
          </table>
        </div>
      </ListPage>
    </>
  );
}

const bytesOrBlank = (n: number | null, lang: Lang) => (n ? bytesShort(n, lang) : '');
