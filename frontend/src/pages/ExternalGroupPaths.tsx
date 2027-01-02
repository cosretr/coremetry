import { ErrRate } from '@/components/coremetry/ErrRate';
import { MsCell } from '@/components/coremetry/MsCell';
import { useEffect, useMemo, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { useListBackHref } from '@/lib/listReturn';
import { timeRangeToNs } from '@/lib/utils';
import { DEFAULT_RANGE_PRESET, useUrlRange } from '@/lib/useUrlRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlParams } from '@/lib/urlSchema';
import { parseSortParam } from '@/lib/dataTable';
import { entityTargetHref } from '@/lib/entityKinds';
import { t, tf, useLang, useT, type Lang } from '@/lib/i18n';
import { count } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Empty } from '@/components/Spinner';
import { EXTERNAL_GROUP_PATH } from '@/pages/external/externalHostHref';
import {
  EXTERNAL_GROUP_PATH_SORT_IDS, EXTERNAL_GROUP_URL_SPEC, EXTERNAL_LIST_CAP, EXTERNAL_PATHS_PAGE,
  externalListPath, externalPathFocusHref,
} from '@/pages/external/externalParams';
import { FocusHead, HostPathsTable, HostStrip } from '@/pages/external/hostSections';
import type { ExternalGroupHost } from '@/lib/types';
import './external/ExternalHostDetail.css';

// /external/group — v0.10.2689 (operatör 2026-12-24: "grup için path listesi").
// /external'da tek satırda toplanan hedeflerin bütün yolları tek tabloda: yavaş
// ya da hata veren yol, hedefleri tek tek açmadan görünür. Yol tablosu host
// sayfasınınkiyle aynı bileşen (HostPathsTable) + "Hedef" sütunu; satır `?path=`
// ile o yolu alan hedefleri açar, hedef satırı aynı yola odaklı host sayfasına
// gider. Grubun üyeliği sunucuda, listeyle aynı kural (outbound_groups.go).
// URL tek kaynak (externalParams.ts); polling yok.
const SORT_KEY = 's_external-group-paths';

const hostCols = (lang: Lang, withCaller: boolean): ColumnDef<ExternalGroupHost>[] => [
  { id: 'host', label: t('outb.col.host', lang), sortValue: h => h.host, naturalDir: 'asc', flex: true, minWidth: 154, mono: true, priority: 1 },
  ...(withCaller ? [{ id: 'caller', label: t('outb.col.caller', lang), sortValue: (h: ExternalGroupHost) => h.caller, naturalDir: 'asc' as const, width: 200, minWidth: 120, priority: 2, ownLink: true }] : []),
  { id: 'calls', label: t('extd.col.calls', lang), sortValue: h => h.calls, numeric: true, naturalDir: 'desc', width: 90, minWidth: 68, priority: 2 },
  { id: 'errorRate', label: t('extd.col.errRate', lang), sortValue: h => h.errorRate, numeric: true, naturalDir: 'desc', width: 80, headPx: 96, minWidth: 60, priority: 2,
    tone: h => errorTone(h.errorRate) },
  { id: 'avgMs', label: t('extd.col.avg', lang), sortValue: h => h.avgMs, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p50Ms', label: 'P50', sortValue: h => h.p50Ms, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p95Ms', label: 'P95', sortValue: h => h.p95Ms, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 3 },
  { id: 'p99Ms', label: t('extd.col.p99', lang), sortValue: h => h.p99Ms, numeric: true, naturalDir: 'desc', width: 80, minWidth: 72, priority: 2 },
];

export default function ExternalGroupPathsPage() {
  const tn = useT();
  const lang = useLang();
  const { search } = useLocation();
  const [sp] = useSearchParams();
  const [{ group, scope, path, method, pq, poff }, setP] = useUrlParams(EXTERNAL_GROUP_URL_SPEC);
  const [env] = useUrlEnv();
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);

  // Yol araması: taslak yerel, 300 ms sonra URL'e (sunucu araması).
  const [pqDraft, setPqDraft] = useState(pq);
  useEffect(() => { setPqDraft(pq); }, [pq]);
  useEffect(() => {
    if (pqDraft.trim() === pq) return;
    const id = window.setTimeout(() => setP({ pq: pqDraft.trim(), poff: 0 }), 300);
    return () => window.clearTimeout(id);
  }, [pqDraft, pq, setP]);

  const sortRaw = sp.get(SORT_KEY);
  const sort = useMemo(() => {
    const s = parseSortParam(sortRaw);
    return s && s.id && (EXTERNAL_GROUP_PATH_SORT_IDS as readonly string[]).includes(s.id) ? s : { id: 'calls', dir: 'desc' as const };
  }, [sortRaw]);

  const q = useQuery({
    queryKey: ['external-group-paths', group, from, to, env, scope, pq, method, sort.id, sort.dir, poff, path],
    queryFn: ({ signal }) => api.externalGroupPaths({
      group, from, to, env: env || undefined, scope, q: pq || undefined, method: method || undefined,
      sort: sort.id ?? 'calls', order: sort.dir, limit: EXTERNAL_PATHS_PAGE, offset: poff, path: path || undefined,
    }, signal),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
    enabled: !!group,
  });
  const page = q.data;
  const focus = page?.focus?.path === path ? page.focus : undefined;
  const methodOptions = page?.methodOptions ?? [];

  const caller = group.startsWith('caller:') ? group.slice('caller:'.length) : '';
  const cols = useMemo(() => hostCols(lang, !caller), [lang, caller]);
  const listHref = useListBackHref(externalListPath(scope), 'group');
  const back = <Link to={listHref}>{t('extd.backToList', lang)}</Link>;
  const hostHref = (h: string) => entityTargetHref({
    kind: 'external', host: h, opts: { range: sp.get('range'), env: sp.get('env'), scope, path },
  }) ?? undefined;
  const gone = !!page && !page.groupIgnored && page.targets === 0 && !q.isPlaceholderData;

  return (
    <>
      <Topbar title={tn('page.externalGroup')} range={range} onRangeChange={setRange} envApplies />
      <PageShell>
        {!group ? <Empty icon="⚠" title={t('outb.grp.noKey', lang)}>{back}</Empty> : (
          <>
            <div className="ext-crumb">
              <Link to={listHref}>{tn('nav.external')}</Link> › {t('outb.grp.crumb', lang)}
            </div>
            <div className="ext-head ov-mb" data-testid="ext-group-head">
              <span className="ext-head__name">
                {caller
                  ? <EntityLink to={{ kind: 'service', name: caller, opts: { range, env: env || undefined } }}>{caller}</EntityLink>
                  : t('outb.grp.rest', lang)}
              </span>
              {!!page?.targets && <span className="ext-grp__n">{tf('outb.grp.targets', lang, { n: count(page.targets, lang) })}</span>}
              {scope === 'all' && <span className="badge b-info" title={t('outb.scope.allTitle', lang)}>{t('outb.scope.all', lang)}</span>}
            </div>

            {page?.groupIgnored ? (
              <HostStrip help={t('outb.src.legacyHelp', lang)}>{t('outb.grp.pathsIgnored', lang)} {back}</HostStrip>
            ) : gone
              ? (
              <Empty icon="—" title={t('outb.grp.gone', lang)}>{t('outb.grp.goneHint', lang)} {back}</Empty>
            ) : (
              <>
                {path && (
                  <div className="card ext-sec" data-testid="ext-group-hosts">
                    <FocusHead path={path} onClear={() => setP({ path: '' })} />
                    <SectionHead id="ext-group-hosts" title={tf('outb.grp.pathHosts', lang, { n: focus ? count(focus.total, lang) : '…' })}
                      meta={focus && focus.total > focus.hosts.length ? tf('outb.capped', lang, { n: count(EXTERNAL_LIST_CAP, lang) }) : undefined} />
                    <div className="table-wrap soft-wait" aria-busy={q.isPlaceholderData}>
                      <DataTable<ExternalGroupHost>
                        storageKey="external-group-path-hosts"
                        columns={cols}
                        rows={focus?.hosts ?? []}
                        sort={{ initial: { id: 'calls', dir: 'desc' } }}
                        getRowKey={h => h.host}
                        getRowHref={h => hostHref(h.host)}
                        contentVisibility
                        state={q.isError ? { kind: 'error', message: t('outb.grp.loadFailed', lang) }
                          : focus ? { kind: 'empty', message: t('outb.grp.pathHostsEmpty', lang) }
                          : { kind: 'loading', skeletonRows: 3 }}
                        ariaLabel={tf('outb.grp.pathHosts', lang, { n: focus ? count(focus.total, lang) : '…' })}
                        renderCell={(h, col) => {
                          switch (col.id) {
                            case 'host': return h.host;
                            case 'caller': return <EntityLink to={{ kind: 'service', name: h.caller, opts: { range, env: env || undefined } }}>{h.caller}</EntityLink>;
                            case 'calls': return count(h.calls, lang);
                            case 'errorRate': return <ErrRate pct={h.errorRate}>{percent(h.errorRate, lang, { from: 'pct', digits: 2 })}</ErrRate>;
                            case 'avgMs': return <MsCell ms={h.avgMs} />;
                            case 'p50Ms': return <MsCell ms={h.p50Ms} />;
                            case 'p95Ms': return <MsCell ms={h.p95Ms} />;
                            case 'p99Ms': return <MsCell ms={h.p99Ms} />;
                          }
                          return null;
                        }} />
                    </div>
                  </div>
                )}

                <div className="card ext-sec" data-testid="ext-group-paths">
                  <HostPathsTable group
                    rows={page?.rows}
                    pending={q.isPending}
                    failed={q.isError && !page}
                    focusPath={path}
                    rowHref={r => externalPathFocusHref(search, r.path, EXTERNAL_GROUP_PATH)}
                    controls={{
                      q: pqDraft, onQ: setPqDraft,
                      method, onMethod: m => setP({ method: m, poff: 0 }), methodOptions,
                      page: Math.floor(poff / EXTERNAL_PATHS_PAGE), pageSize: EXTERNAL_PATHS_PAGE,
                      hasMore: !!page && poff + page.rows.length < page.total, total: page?.total ?? 0,
                      onPage: p => setP({ poff: Math.max(0, p) * EXTERNAL_PATHS_PAGE }),
                      onSort: () => setP({ poff: 0 }),
                    }} />
                </div>
              </>
            )}
          </>
        )}
      </PageShell>
    </>
  );
}
