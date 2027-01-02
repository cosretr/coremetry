import { ErrRate } from '@/components/coremetry/ErrRate';
import { MsCell } from '@/components/coremetry/MsCell';
import { useEffect, useMemo, useState } from 'react';
import { useRememberList } from '@/lib/listReturn';
import { Link, Navigate, useLocation, useNavigate } from 'react-router';
import { useQueries, useQuery, keepPreviousData } from '@tanstack/react-query';
import { ChevronRight } from 'lucide-react';
import { Topbar } from '@/components/Topbar';
import { Sparkline } from '@/components/Sparkline';
import { ListPage } from '@/components/coremetry/ListPage';
import { DataTable } from '@/components/coremetry/DataTable';
import type { ColumnDef, DataTableStateInput } from '@/components/coremetry/DataTable';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Button } from '@/components/shadcn/button';
import { Input } from '@/components/shadcn/input';
import { FIELD_SURFACE, FIELD_SM } from '@/components/coremetry/Field/fieldSurface';
import { api } from '@/lib/api';
import { timeRangeToNs } from '@/lib/utils';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlParams } from '@/lib/urlSchema';
import { entityTargetHref } from '@/lib/entityKinds';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';
import { externalCategoryLabel } from '@/pages/external/externalCategory';
import { useT, useLang, t, tf, type Lang } from '@/lib/i18n';
import type { OutboundScope } from '@/lib/types';
import { externalDrawerRedirect, externalGroupHref } from '@/pages/external/externalHostHref';
import {
  EXTERNAL_GROUP_STEP, EXTERNAL_LIST_CAP, EXTERNAL_LIST_URL_SPEC, parseOpenGroups, toggleOpenGroup, type ExternalView,
} from '@/pages/external/externalParams';
import { childRowsOf, externalCounts, externalRowKey, externalRows, type ExternalRow } from '@/pages/external/externalRows';
import { sparkValues } from '@/pages/external/externalSeries';
import { HostStrip } from '@/pages/external/hostSections';
import { dbTrendBucketLabel } from '@/pages/databases/trendBucket';
import './external/ExternalHostDetail.css';

// /external — third-party API inventory (v0.8.446, SigNoz/Uptrace
// gap-closure Wave 3 / A1). One row per external destination the
// instrumented services called in the window: category badge from
// the server-side vendor catalogue, RED metrics, and which services
// depend on it. Row click opens the host's full page (/external/host;
// 2026-12-20 the right-side ?host= drawer retired, old links redirect).
//
// v0.10.2671 (External / giden çağrı audit'i Dilim 4, docs/audit/
// external-outbound-audit.md §A "UI"): veri outbound MV'lerinden
// (/api/external zarfı, Dilim 3); p50/p95/p99 sütunları + satır
// sparkline'ı, ortam süzgeci (Topbar, useUrlEnv), sunucu tarafı host
// araması (?q=, 300 ms debounce), "Dış / Tümü" kapsam düğmesi (?scope=all;
// operatör kararı soru 3, varsayılan Dış). Tablo coremetry/DataTable
// (useDataTable gövdesi; kayıt listesi türü). İşlev eşlemesi
// pages/external/functionMap.ts.
//
// v0.10.2687 — GRUPLU görünüm (varsayılan; operatör onayı 2026-12-24, mockup
// external-gruplu.html seçenek A): tek servisin çağırdığı küçük hedefler o
// servisin satırında toplanır, kural sunucuda (chstore/outbound_groups.go).
// Grup satırı yalnız açılır kapanır (?open=); hedefleri açılınca istenir.
// "Liste" (?view=list) önceki düz görünümün aynısı.
//
// Kaynak dürüstlüğü: MV pencere başını kapsamıyorsa sunucu eski topoloji
// okumasına düşer (`source`), ortamı / "Tümü"nü ifade edemezse
// `envIgnored` / `scopeIgnored` der — şerit bunu yazar; süzgeç sessizce
// genişlemez. Polling yok: rota global saat listesinde değil.

// v0.10.929 (K5) — kategori renk almaz (adım 1 KindBadge emsali): ayrımı
// kategorinin kelimesi taşır. v0.10.943 — hücre görünümü kolon bayraklarında
// (mono / numeric / tone); sayılar arayüz fontunda (S2). Sayı sütunlarının
// tabanı kırpmaz: yer yoksa düşük öncelikli sütun gizlenir ("+N sütun").
// `peakP99`: yedek kaynakta (5 dakikalık topoloji okuması) p99 yerine en yüksek 5 dk p99 var.
function extCols(lang: Lang, peakP99: boolean): ColumnDef<ExternalRow>[] {
  return [
    { id: 'host',      label: t('outb.col.host', lang),     sortValue: r => r.display || r.host, naturalDir: 'asc', flex: true, minWidth: 272, mono: true, priority: 1 },
    { id: 'calls',     label: t('extd.col.calls', lang),    sortValue: r => r.calls,     numeric: true, width: 96, minWidth: 90, priority: 2 },
    { id: 'rpm',       label: t('extd.tile.reqMin', lang),  sortValue: r => r.calls,     numeric: true, width: 84, minWidth: 78, priority: 3 },
    { id: 'errorRate', label: t('extd.col.errRate', lang),  sortValue: r => r.errorRate, numeric: true, width: 80, headPx: 96, minWidth: 74, priority: 2,
      tone: r => errorTone(r.errorRate) ?? 'faint' },
    { id: 'avgMs',     label: t('extd.col.avg', lang),      sortValue: r => r.avgMs,     numeric: true, width: 80, minWidth: 74, priority: 3 },
    { id: 'p50Ms',     label: 'P50',                        sortValue: r => r.p50Ms ?? 0, numeric: true, width: 76, minWidth: 72, priority: 3 },
    { id: 'p95Ms',     label: 'P95',                        sortValue: r => r.p95Ms ?? 0, numeric: true, width: 76, minWidth: 72, priority: 3 },
    { id: 'p99Ms',     label: t(peakP99 ? 'p99.peak5m' : 'extd.col.p99', lang), sortValue: r => r.p99Ms, numeric: true, width: 80, minWidth: 74, headPx: peakP99 ? 152 : undefined, priority: 2,
      tone: r => (r.p99Ms > 1000 ? 'err' : undefined) },
    // Sparkline (SVG + üzerine gelince okuma) bağlantıya sarılmaz.
    { id: 'trend',     label: t('outb.col.trend', lang),    width: 96, minWidth: 70, priority: 3, ownLink: true },
    { id: 'callers',   label: t('outb.col.callers', lang),  sortValue: r => r.callers,   naturalDir: 'desc', width: 220, minWidth: 120, priority: 2, ownLink: true },
  ];
}

export default function ExternalPage() {
  useRememberList('/external');
  const tn = useT(); // v0.10.2486 dilim 2 — Topbar başlığı katalogdan
  const lang = useLang();
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // Memoized on range identity — the v0.5.184 incident shape.
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const windowMin = Math.max((to - from) / 60e9, 1);
  const [env] = useUrlEnv();
  const [{ scope, view, open, q }, setP] = useUrlParams(EXTERNAL_LIST_URL_SPEC);
  const { search } = useLocation();
  const navigate = useNavigate();

  // Sunucu tarafı host araması: taslak yerel, 300 ms sonra URL'e (?q=).
  const [qDraft, setQDraft] = useState(q);
  useEffect(() => { setQDraft(q); }, [q]);
  useEffect(() => {
    if (qDraft.trim() === q) return;
    const id = window.setTimeout(() => setP({ q: qDraft.trim() }), 300);
    return () => window.clearTimeout(id);
  }, [qDraft, q, setP]);

  const grouped = view === 'grouped';
  const listQ = useQuery({
    queryKey: ['external', from, to, env, scope, q, view],
    queryFn: ({ signal }) => api.external({ from, to, env: env || undefined, scope, q: q || undefined, view: grouped ? 'grouped' : undefined }, signal),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  });
  const page = listQ.data;
  const restLabel = t('outb.grp.rest', lang);
  const rows = useMemo(() => externalRows(page, restLabel), [page, restLabel]);
  const groups = page?.groups;

  // Açık gruplar URL'de; aramada uyan hedefi olan her grup açık gelir (uyan
  // hedefler listenin yanıtında, ek istek yok) ve kapatma o aramaya özeldir.
  const [closedInSearch, setClosedInSearch] = useState<{ q: string; keys: string[] }>({ q: '', keys: [] });
  const closed = closedInSearch.q === q ? closedInSearch.keys : [];
  const openKeys = parseOpenGroups(open);
  const isOpen = (key: string) => (q ? !closed.includes(key) : openKeys.includes(key));
  const toggleGroup = (key: string) => {
    if (q) setClosedInSearch({ q, keys: closed.includes(key) ? closed.filter(k => k !== key) : [...closed, key] });
    else setP({ open: toggleOpenGroup(open, key) });
  };
  const fetchKeys = q ? [] : (groups ?? []).map(g => g.key).filter(k => openKeys.includes(k));
  const groupQs = useQueries({
    queries: fetchKeys.map(group => ({
      queryKey: ['external-group', group, from, to, env, scope],
      queryFn: ({ signal }: { signal: AbortSignal }) => api.externalGroup({ group, from, to, env: env || undefined, scope }, signal),
      staleTime: 30_000,
      placeholderData: keepPreviousData,
    })),
  });
  const groupQ = (key: string) => groupQs[fetchKeys.indexOf(key)];
  const [shown, setShown] = useState<Record<string, number>>({});
  const limitOf = (key: string) => shown[key] ?? EXTERNAL_GROUP_STEP;
  const groupHosts = (r: ExternalRow) => r.group?.hosts ?? groupQ(r.group!.key)?.data?.hosts ?? [];
  const groupFooter = (r: ExternalRow) => {
    const g = r.group!;
    const gq = groupQ(g.key);
    if (gq?.isPending) return <span className="ext-grp-more">{t('outb.grp.loading', lang)}</span>;
    if (gq?.isError) return (
      <span className="ext-grp-more">
        {t('outb.grp.loadFailed', lang)}
        <Button variant="link" size="xs" onClick={() => { void gq.refetch(); }}>{t('outb.grp.retry', lang)}</Button>
      </span>
    );
    const loaded = groupHosts(r).length;
    const n = Math.min(limitOf(g.key), loaded);
    const total = q ? g.matched : gq?.data?.targets ?? g.targets;
    if (n >= total) return null;
    return (
      <span className="ext-grp-more">
        {tf('outb.grp.shown', lang, { n: count(n, lang), total: count(total, lang) })}
        {n < loaded && (
          <Button variant="link" size="xs" onClick={() => setShown(s => ({ ...s, [g.key]: n + EXTERNAL_GROUP_STEP }))}>
            {tf('outb.grp.more', lang, { n: count(Math.min(EXTERNAL_GROUP_STEP, loaded - n), lang) })}
          </Button>
        )}
      </span>
    );
  };
  const isLegacySource = page?.source === 'topology_edges_5m';
  const columns = useMemo(() => extCols(lang, isLegacySource), [lang, isLegacySource]);

  // 2026-12-20 — satır tıkı tek hostun TAM SAYFASI (/external/host). Hedef
  // entity modelinden (`ext:<host>` → entityTargetHref); pencere + env +
  // kapsam taşınır (liste araması taşınmaz — listenin görünümü).
  // Eski çekmece adresi (`/external?host=`) aynı sorgu dizesiyle oraya yönlenir:
  // paylaşılmış bağlantılar ve sunucunun CoSRE yanıt linkleri kırılmaz.
  const sp = new URLSearchParams(search);
  const hostHref = (h: string) => entityTargetHref({
    kind: 'external', host: h, opts: { range: sp.get('range'), env: sp.get('env'), scope },
  }) ?? '/external';
  const legacyTarget = externalDrawerRedirect(search);

  // v0.10.954 — tablo standardı T12: yükleniyor / hata / boş tablonun
  // İÇİNDE, başlık durur. Boş satır hangi özniteliklerin okunduğunu söyler.
  const state: DataTableStateInput<ExternalRow> =
    listQ.isPending ? { kind: 'loading', skeletonRows: 8 }
    : listQ.isError ? { kind: 'error', error: listQ.error, onRetry: () => void listQ.refetch() }
    : q ? { kind: 'no-match', message: t('outb.noMatch', lang), onClearFilters: () => { setQDraft(''); setP({ q: '' }); } }
    : { kind: 'empty', message: t('outb.empty', lang) };

  if (legacyTarget) return <Navigate to={legacyTarget} replace />;

  const fromSec = from / 1e9;
  const toSec = to / 1e9;
  const resultLine = () => {
    if (!page) return null;
    if (!groups) {
      return page.hosts.length >= EXTERNAL_LIST_CAP
        ? tf('outb.capped', lang, { n: count(EXTERNAL_LIST_CAP, lang) })
        : tf('outb.rows', lang, { n: count(page.hosts.length, lang) });
    }
    const c = externalCounts(page);
    const n = count(c.targets, lang) + (page.targetsTruncated ? '+' : '');
    const line = c.groups
      ? tf('outb.grp.count', lang, { n, g: count(c.groups, lang), m: count(c.inGroups, lang) })
      : tf('outb.grp.targets', lang, { n });
    return page.hostsCapped ? `${line} · ${tf('outb.grp.capped', lang, { n: count(EXTERNAL_LIST_CAP, lang) })}` : line;
  };

  return (
    <>
      <Topbar title={tn('nav.external')} range={range} onRangeChange={setRange} envApplies />
      <ListPage
        search={(
          <Input type="search" className={`${FIELD_SURFACE} ${FIELD_SM} ext-list-q`} value={qDraft}
            onChange={e => setQDraft(e.target.value)}
            placeholder={t('outb.search', lang)} aria-label={t('outb.search', lang)} />
        )}
        actions={(
          <SegmentedControl<ExternalView> size="sm" aria-label={t('outb.view.aria', lang)}
            value={view} onChange={v => setP({ view: v })}
            options={[
              { value: 'grouped', label: t('outb.view.grouped', lang), title: t('outb.view.groupedTitle', lang) },
              { value: 'list', label: t('outb.view.list', lang), title: t('outb.view.listTitle', lang) },
            ]} />
        )}
        filters={(
          <SegmentedControl<OutboundScope> size="sm" aria-label={t('outb.scope.aria', lang)}
            value={scope} onChange={v => setP({ scope: v })}
            options={[
              { value: 'external', label: t('outb.scope.external', lang), title: t('outb.scope.externalTitle', lang) },
              { value: 'all', label: t('outb.scope.all', lang), title: t('outb.scope.allTitle', lang) },
            ]} />
        )}
        filtersActive={scope === 'all' ? 1 : 0}
        resultInfo={page && (
          <>
            <span>{resultLine()}</span>
            <HelpTip text={[
              t('outb.help', lang),
              groups ? t('outb.grp.help', lang) : '',
              isLegacySource ? t('outb.src.legacyHelp', lang) : tf('outb.src.mvHelp', lang, { b: dbTrendBucketLabel(page.bucketSec, lang) }),
            ].filter(Boolean).join(' ')} />
          </>
        )}>
        {isLegacySource && <HostStrip help={t('outb.src.legacyHelp', lang)}>{t('outb.src.legacy', lang)}</HostStrip>}
        {page?.envIgnored && <HostStrip>{tf('outb.envIgnored', lang, { env })}</HostStrip>}
        {page?.scopeIgnored && <HostStrip>{t('outb.scopeIgnored', lang)}</HostStrip>}
        {page?.groupIgnored && <HostStrip>{t('outb.grp.ignored', lang)}</HostStrip>}
        <div className="card">
          <div className="table-wrap soft-wait" aria-busy={listQ.isPlaceholderData}>
          <DataTable<ExternalRow>
            storageKey="external"
            columns={columns}
            rows={rows}
            sort={{ initial: { id: 'calls', dir: 'desc' } }}
            getRowKey={externalRowKey}
            childRows={{
              isGroup: r => !!r.group,
              isOpen: r => isOpen(r.group!.key),
              onToggle: r => toggleGroup(r.group!.key),
              rows: r => childRowsOf(groupHosts(r)),
              limit: r => limitOf(r.group!.key),
              after: groupFooter,
            }}
            // v0.10.1414 deseni: satır GERÇEK bağlantı (yeni sekme / kopyala çalışır).
            getRowHref={r => (r.group ? undefined : hostHref(r.host))}
            // mT3 — klavye j/k/Enter satır açma.
            onOpen={r => (r.group ? toggleGroup(r.group.key) : navigate(hostHref(r.host)))}
            // >100 satır kuralı: 500 satıra kadar content-visibility.
            contentVisibility
            state={state}
            ariaLabel={tn('nav.external')}
            renderCell={(r, col) => {
              switch (col.id) {
                case 'host':
                  if (r.group) {
                    const g = r.group;
                    return (
                      <span className="ext-grp">
                        <ChevronRight aria-hidden="true" className={isOpen(g.key) ? 'size-3.5 shrink-0 rotate-90' : 'size-3.5 shrink-0'} />
                        <span className="ext-grp__name">{r.host}</span>
                        <span className="ext-grp__n">{q
                          ? tf('outb.grp.targetsOf', lang, { m: count(g.matched, lang), n: count(g.targets, lang) })
                          : tf('outb.grp.targets', lang, { n: count(g.targets, lang) })}</span>
                        {g.errTargets > 0 && <span className="cell-err">{tf('outb.grp.errTargets', lang, { n: count(g.errTargets, lang) })}</span>}
                        <Link className="ext-grp__paths" title={t('outb.grp.pathsTitle', lang)} onClick={e => e.stopPropagation()}
                          to={externalGroupHref(g.key, { range: sp.get('range'), env: sp.get('env'), scope })}>
                          {t('outb.grp.paths', lang)}
                        </Link>
                      </span>
                    );
                  }
                  return (
                    <span className={r.child ? 'ext-list-host ext-list-host--child' : 'ext-list-host'}
                      title={r.topLabels.length ? `${t('outb.topOps', lang)}:\n${r.topLabels.join('\n')}` : r.host}>
                      <span className="dt-trunc">
                        {r.display
                          ? <>{r.display} <span className="ext-list-host__raw">({r.host})</span></>
                          : r.host}
                      </span>
                      {r.category && <span className="badge b-gray ext-list-host__cat">{externalCategoryLabel(r.category, lang)}</span>}
                    </span>
                  );
                case 'calls': return count(r.calls, lang);
                case 'rpm': return fixed(r.calls / windowMin, 1, lang);
                case 'errorRate': return <ErrRate pct={r.errorRate}>{percent(r.errorRate, lang, { from: 'pct', digits: 2 })}</ErrRate>;
                case 'avgMs': return <MsCell ms={r.avgMs} />;
                case 'p50Ms': return r.p50Ms ? <MsCell ms={r.p50Ms} /> : null;
                case 'p95Ms': return r.p95Ms ? <MsCell ms={r.p95Ms} /> : null;
                case 'p99Ms': return <MsCell ms={r.p99Ms} />;
                case 'trend': {
                  const v = sparkValues(r.spark, page?.sparkStepSec, fromSec, page?.settledToSec ?? toSec);
                  return v.length ? <Sparkline values={v} width={80} height={18} color="var(--text3)" title={t('extd.col.calls', lang)} /> : null;
                }
                case 'callers':
                  return (
                    <span className="cell-muted" title={r.callerNames.join(', ')}>
                      {count(r.callers, lang)}{' · '}
                      {r.callerNames.slice(0, 3).map((c, i) => (
                        <span key={c}>
                          {i > 0 && ', '}
                          <EntityLink to={{ kind: 'service', name: c, opts: { range, env: env || undefined } }}>{c}</EntityLink>
                        </span>
                      ))}
                      {r.callers > 3 && ` +${r.callers - 3}`}
                    </span>
                  );
              }
              return null;
            }} />
          </div>
        </div>
      </ListPage>
    </>
  );
}
