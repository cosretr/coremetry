import { ErrRate } from '@/components/coremetry/ErrRate';
import { MsCell } from '@/components/coremetry/MsCell';
import { useEffect, useMemo, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { navHref } from '@/lib/navHref';
import { timeRangeToNs } from '@/lib/utils';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlParams } from '@/lib/urlSchema';
import { parseSortParam } from '@/lib/dataTable';
import { useEntity, useEntityEnabled } from '@/lib/queries';
import { entityLiveness } from '@/lib/entityHref';
import { externalTracesHref, externalExploreLinks, externalHostRoot, externalPathNeedle } from '@/lib/pivotHref';
import { spanChartHref, type SpanChartAgg } from '@/pages/explore/spanChartHref';
import { t, tf, useLang, useT, type Lang } from '@/lib/i18n';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';
import { duration, durationSec } from '@/lib/format/duration';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Button } from '@/components/shadcn/button';
import { Spinner, Empty } from '@/components/Spinner';
import { externalCategoryLabel } from '@/pages/external/externalCategory';
import { Stat } from '@/features/dependencies/panels/shared';
import { externalEntityId } from '@/pages/external/externalHostHref';
import {
  EXTERNAL_HOST_URL_SPEC, EXTERNAL_PATH_SORT_IDS, EXTERNAL_PATHS_PAGE,
  externalListPath, externalPathFocusHref, pathTracesNarrowable,
} from '@/pages/external/externalParams';
import { HostStrip, HostTrendCharts, HostPathsTable, FocusHead } from '@/pages/external/hostSections';
import type { ExternalCaller, ExternalHostDetail } from '@/lib/types';
import './external/ExternalHostDetail.css';

// /external/host — tek dış hostun tam sayfası (2026-12-20, operatör: "mevcut
// external sayfasında grafikleri yanda çıkıyor, endpoint sayfasına benzer
// olsun"; "entity ilişkisini de koruyalım").
//
// Eski sağ çekmecenin (External.tsx ExternalHostDrawer) her işlevi burada:
// başlık + görünen ad + ham host, kategori rozeti, Explore pivotu, trend
// (tam boy CorePanel grafikleri), çağıran servisler tablosu (sıralı,
// boyutlanır, servis entity bağlantısı) ve yollar. Eklenen: RED karoları ve
// entity kaydının durumu (`ext:<host>`; kayıt sayfasına bağlantı).
//
// v0.10.2671 (External / giden çağrı audit'i Dilim 4; docs/audit/
// external-outbound-audit.md §A "UI") — outbound MV'lerinin (Dilim 2/3)
// derinliği bu sayfaya eklendi; operatörün düzeni aynen:
//   • karolar /api/external/host `summary`'sinden (p50/p95/p99 + ortam +
//     kapsam; liste satırını aramak için tüm listeyi çekmek kalktı),
//   • grafikler sunucunun kovasıyla (1 dk ≤ 6 sa, 5 dk üstü — `bucketSec`;
//     v0.10.2673: ≤ 3 sa canlı pencerede 10 sn — `trendBucketSec`;
//     sayfada sabit kova yok), gecikme kartı p50/p95/p99,
//   • yol tablosu sunucu sayfalı (/api/external/host/paths: arama, sıralama,
//     metot süzgeci — operatör kararı "yol başına tek satır + metot
//     süzgeci"), satır `?path=` yol odaklı trende gider,
//   • örnek / hatalı trace pivotları (yol odağında yola daralır) ve Explore
//     bağlantıları peer.service + server.address (geçit hostunda url.full;
//     eski tek link server.address ile adlanan hostta boş dönüyordu),
//   • kaynak dürüstlüğü: MV pencere başını kapsamazsa (eski topoloji + ham
//     spans) ya da ortam / kapsam / metot süzgeci uygulanamazsa şerit söyler.
// İşlev eşlemesi pages/external/functionMap.ts (+ test).
//
// URL tek kaynak (externalParams.ts): ?host= &range= &env= &scope= &path=
// &method= &pq= &poff= &s_external-host-paths=. Eski `/external?host=`
// adresi liste sayfasında buraya yönlenir. Sayfa yalnız okur: viewer
// aynısını görür. Polling yok (liste ile aynı; global saat listesinde değil).
const PATHS_SORT_KEY = 's_external-host-paths';

const callerCols = (lang: Lang): ColumnDef<ExternalCaller>[] => [
  { id: 'service',   label: t('extd.col.service', lang), sortValue: c => c.service,   naturalDir: 'asc', flex: true, minWidth: 180, priority: 1, mono: true },
  { id: 'calls',     label: t('extd.col.calls', lang),   sortValue: c => c.calls,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 2 },
  { id: 'errorRate', label: t('extd.col.errRate', lang), sortValue: c => c.errorRate, numeric: true, naturalDir: 'desc', width: 90, minWidth: 76, priority: 2,
    tone: c => errorTone(c.errorRate) ?? 'faint' },
  { id: 'avgMs',     label: t('extd.col.avg', lang),     sortValue: c => c.avgMs,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 3 },
  { id: 'p50Ms',     label: 'P50',                       sortValue: c => c.p50Ms ?? 0, numeric: true, naturalDir: 'desc', width: 90, minWidth: 68, priority: 3 },
  { id: 'p95Ms',     label: 'P95',                       sortValue: c => c.p95Ms ?? 0, numeric: true, naturalDir: 'desc', width: 90, minWidth: 68, priority: 3 },
  { id: 'p99Ms',     label: t('extd.col.p99', lang),     sortValue: c => c.p99Ms,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 2,
    tone: c => (c.p99Ms > 1000 ? 'err' : undefined) },
];

export default function ExternalHostDetailPage() {
  const tn = useT();
  const lang = useLang();
  const { search } = useLocation();
  const [sp] = useSearchParams();
  const [{ host, scope, path, method, pq, poff }, setP] = useUrlParams(EXTERNAL_HOST_URL_SPEC);
  const [env] = useUrlEnv();
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  // Memoized on range identity — v0.5.184 (bare call = infinite refetch).
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const fromSec = from / 1e9;
  const toSec = to / 1e9;
  const windowMin = Math.max((to - from) / 60e9, 1);

  // Yol araması: taslak yerel, 300 ms sonra URL'e (sunucu araması).
  const [pqDraft, setPqDraft] = useState(pq);
  useEffect(() => { setPqDraft(pq); }, [pq]);
  useEffect(() => {
    if (pqDraft.trim() === pq) return;
    const id = window.setTimeout(() => setP({ pq: pqDraft.trim(), poff: 0 }), 300);
    return () => window.clearTimeout(id);
  }, [pqDraft, pq, setP]);

  const sortRaw = sp.get(PATHS_SORT_KEY);
  const sort = useMemo(() => {
    const s = parseSortParam(sortRaw);
    return s && s.id && (EXTERNAL_PATH_SORT_IDS as readonly string[]).includes(s.id) ? s : { id: 'calls', dir: 'desc' as const };
  }, [sortRaw]);

  // Detay: karolar + trend + çağıranlar. Topoloji düğüm kartı
  // (FocusedNeighborhood) aynı anahtar biçimini kullanır (ortamsız, Dış).
  const q = useQuery({
    queryKey: ['external-host', host, from, to, env, scope],
    queryFn: ({ signal }) => api.externalHost(host, from, to, { env: env || undefined, scope }, signal),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
    enabled: !!host,
  });
  const detail: ExternalHostDetail | null | undefined =
    q.isPending ? undefined : q.isError && !q.data ? null : q.data ?? null;

  const pathsQ = useQuery({
    queryKey: ['external-host-paths', host, from, to, env, scope, pq, method, sort.id, sort.dir, poff, path],
    queryFn: ({ signal }) => api.externalHostPaths({
      host, from, to, env: env || undefined, scope, q: pq || undefined, method: method || undefined,
      sort: sort.id ?? 'calls', order: sort.dir, limit: EXTERNAL_PATHS_PAGE, offset: poff, path: path || undefined,
    }, signal),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
    enabled: !!host,
  });
  const pages = pathsQ.data;
  const pathPage = Math.floor(poff / EXTERNAL_PATHS_PAGE);
  const hasMore = !!pages && poff + pages.rows.length < pages.total;
  const methodOptions = pages?.methodOptions ?? [];

  // Entity modeli: dış host `ext:<host>` kaydıdır. Model kapalıysa ya da
  // kayıt yoksa (ext tavanı dışında) rozet çizilmez, sayfa aynı kalır.
  const ent = useEntityEnabled(!!host);
  const entityId = externalEntityId(host);
  const entQ = useEntity(entityId, undefined, ent.enabled && !!host);
  const entRec = entQ.data?.entity;
  const live = entRec ? entityLiveness(entRec) : null;

  const cols = useMemo(() => callerCols(lang), [lang]);
  const listHref = navHref(externalListPath(scope), search);

  if (!host) {
    return (
      <>
        <Topbar title={tn('page.externalHost')} />
        <PageShell>
          <Empty icon="⚠" title={t('extd.noHost', lang)}>
            <Link to={listHref}>{t('extd.backToList', lang)}</Link>
          </Empty>
        </PageShell>
      </>
    );
  }

  const envArg = env || undefined;
  // Explore: peer.service + server.address (geçit hostunda url.full) —
  // DSL yalnız AND bilir; trace pivotu üç özniteliği tek OR grubunda sorar.
  const explore = externalExploreLinks(host, range);
  const traces = externalTracesHref({ window: range, host, env: envArg });
  const errTraces = externalTracesHref({ window: range, host, env: envArg, hasError: true });
  const focusRow = path ? pages?.rows.find(r => r.path === path) : undefined;
  const focusNarrow = !focusRow || pathTracesNarrowable(focusRow);
  const focusTraces = path ? externalTracesHref({ window: range, host, env: envArg, path: focusNarrow ? path : undefined }) : null;
  const focusErrTraces = path ? externalTracesHref({ window: range, host, env: envArg, path: focusNarrow ? path : undefined, hasError: true }) : null;

  // Grafikten Explore: host kimliği trace pivotuyla aynı kök; yol odağında yola daralır.
  const chartHref = (forPath: string) => (aggs: readonly SpanChartAgg[]) => {
    const needle = forPath && focusNarrow ? externalPathNeedle(forPath) : '';
    return spanChartHref({ aggs, root: externalHostRoot(host, needle ? [{ k: 'url.full', op: 'LIKE', v: [needle] }] : []), range, env });
  };

  const display = detail?.display;
  const category = detail?.category;
  const s = detail?.summary;
  const errTone = errorTone(s?.errorRate);
  const p99Tone = s ? (s.p99Ms > 1000 ? 'err' : undefined) : undefined;
  const legacy = detail?.source === 'topology_edges_5m';
  const callers = detail?.callers ?? [];
  const pctl = (ms: number | undefined) => (s && s.calls > 0 && ms ? duration(ms, lang) : '—');

  return (
    <>
      <Topbar title={tn('page.externalHost')} range={range} onRangeChange={setRange} envApplies />
      <PageShell>
        <div className="ext-crumb">
          <Link to={listHref}>{tn('nav.external')}</Link> › {t('extd.crumb', lang)}
        </div>

        <div className="ext-head" data-testid="ext-head">
          <span className="ext-head__name mono" title={host}>{display || host}</span>
          {category
            ? <span className="badge b-gray" data-testid="ext-category">{externalCategoryLabel(category, lang)}</span>
            : null}
          {live === 'live' && <span className="badge b-gray" title={entityId}>{t('entityD.live', lang)}</span>}
          {live === 'stale' && <span className="badge b-warn" title={t('entityD.staleTitle', lang)}>{t('entityD.stale', lang)}</span>}
          {live === 'gone' && <span className="badge b-err" title={entityId}>{t('entityD.gone', lang)}</span>}
          {scope === 'all' && <span className="badge b-info" title={t('outb.scope.allTitle', lang)}>{t('outb.scope.all', lang)}</span>}
          <span className="ext-head__actions">
            {entRec && (
              <Link className="sec" to={`/entity?${new URLSearchParams({ id: entityId }).toString()}`}
                title={entityId} data-testid="ext-entity-link">
                {t('extd.entityRecord', lang)}
              </Link>
            )}
            <span className="ext-head__label">{t('outb.explore', lang)}</span>
            {explore.map((l, i) => (
              <Link key={l.key} className="sec" to={l.href} title={t('outb.exploreTitle', lang)}
                data-testid={i === 0 ? 'ext-explore-link' : undefined}>{l.label}</Link>
            ))}
            <Link className="accent" to={traces.href} data-testid="ext-traces">{t('outb.traces.sample', lang)}</Link>
            <Link className="accent" to={errTraces.href} data-testid="ext-err-traces">{t('outb.traces.errors', lang)}</Link>
          </span>
        </div>
        {display && <div className="ext-head__raw mono">{host}</div>}

        {/* Kaynak dürüstlüğü — süzgeç sessizce genişlemez. */}
        {legacy && <HostStrip help={t('outb.src.legacyHelp', lang)}>{t('outb.src.legacy', lang)}</HostStrip>}
        {detail?.envIgnored && <HostStrip>{tf('outb.envIgnored', lang, { env })}</HostStrip>}
        {detail?.scopeIgnored && <HostStrip>{t('outb.scopeIgnored', lang)}</HostStrip>}
        {detail?.outOfScope && (
          <HostStrip info>
            {t('outb.outOfScope', lang)}{' '}
            <Button variant="secondary" size="sm" onClick={() => setP({ scope: 'all' })}>{t('outb.showAll', lang)}</Button>
          </HostStrip>
        )}

        {/* Üç karo (trafik, hata, gecikme), altındaki üç grafiğin hizasında; diğer değerler
            karonun alt satırında — pencere toplamı (sunucunun summary'si; p50/p95/p99 TDigest). */}
        <div className="ext-tiles" data-testid="ext-tiles">
          {detail === undefined && <Spinner />}
          {detail && (!s || s.calls === 0) && !detail.outOfScope && (
            <div className="pod-cap">{t('extd.notInWindow', lang)}</div>
          )}
          {s && s.calls > 0 && (
            <>
              <Stat label={t('extd.tile.calls', lang)} value={count(s.calls, lang)}
                sub={tf('extd.tile.perMin', lang, { n: fixed(s.calls / windowMin, 1, lang) })} />
              <Stat label={t('extd.tile.errRate', lang)} value={percent(s.errorRate, lang, { from: 'pct', digits: 2 })} tone={errTone}
                sub={tf('extd.tile.errCalls', lang, { n: count(s.errors, lang) })} />
              <Stat label={t('extd.tile.latency', lang)} value={duration(s.p99Ms, lang)} tone={p99Tone}
                sub={tf('extd.tile.latencySub', lang, { avg: duration(s.avgMs, lang), p50: pctl(s.p50Ms), p95: pctl(s.p95Ms) })} />
            </>
          )}
        </div>

        {/* Üç seri — sunucunun kovaları (10 sn / 1 dk / 5 dk; başlıkta). v0.10.2673:
            trendin kendi kovası (trendBucketSec), yoksa detayın kovası. */}
        <HostTrendCharts points={detail?.trend} bucketSec={detail?.trendBucketSec ?? detail?.bucketSec} range={range}
          fromSec={fromSec} toSec={toSec} settledSec={detail?.settledToSec} pending={detail === undefined} failed={detail === null} storageKey="ext" exploreHref={chartHref('')}
          onZoom={handleZoom} onZoomReset={handleZoomReset} />

        {detail === null && <Empty icon="⚠" title={t('extd.loadErr', lang)} compact />}

        <div className="card ext-sec" data-testid="ext-callers">
          <SectionHead id="ext-callers" title={tf('extd.callers', lang, { n: detail ? callers.length : '—' })} />
          <div className="table-wrap soft-wait" aria-busy={q.isPlaceholderData}>
          <DataTable<ExternalCaller>
            storageKey="external-host-callers"
            columns={cols}
            rows={callers}
            state={detail === undefined ? { kind: 'loading' }
              : detail === null ? { kind: 'error' }
              : { kind: 'empty', message: t('extd.callersEmpty', lang) }}
            renderCell={(c, col) => {
              switch (col.id) {
                case 'service':
                  return (
                    <EntityLink to={{ kind: 'service', name: c.service, opts: { range, env: envArg } }}
                      title={[c.service, ...c.topLabels].join('\n')}>
                      {c.service}
                    </EntityLink>
                  );
                case 'calls': return count(c.calls, lang);
                case 'errorRate': return <ErrRate pct={c.errorRate}>{percent(c.errorRate, lang, { from: 'pct', digits: 2 })}</ErrRate>;
                case 'avgMs': return <MsCell ms={c.avgMs} />;
                case 'p50Ms': return c.p50Ms ? <MsCell ms={c.p50Ms} /> : null;
                case 'p95Ms': return c.p95Ms ? <MsCell ms={c.p95Ms} /> : null;
                case 'p99Ms': return <MsCell ms={c.p99Ms} />;
                default: return null;
              }
            }} />
          </div>
        </div>

        {/* Yol odağı (?path=): yolun kendi trendi + yola daralan trace'ler. */}
        {path && (
          <div className="ext-sec">
            <FocusHead path={path} onClear={() => setP({ path: '' })}>
              {focusTraces && (
                <Link className="accent" to={focusTraces.href} data-testid="ext-focus-traces"
                  title={focusTraces.pathScoped ? t('outb.traces.pathNote', lang) : t('outb.traces.hostNote', lang)}>
                  {t('outb.traces.sample', lang)}
                </Link>
              )}
              {focusErrTraces && (
                <Link className="accent" to={focusErrTraces.href}
                  title={focusErrTraces.pathScoped ? t('outb.traces.pathNote', lang) : t('outb.traces.hostNote', lang)}>
                  {t('outb.traces.errors', lang)}
                </Link>
              )}
            </FocusHead>
            {pages && !pages.focus && !pathsQ.isFetching ? (
              <HostStrip info>{t('outb.focus.noTrend', lang)}</HostStrip>
            ) : (
              <HostTrendCharts points={pages?.focus?.points} bucketSec={pages?.focus?.bucketSec ?? pages?.bucketSec} range={range}
                fromSec={fromSec} toSec={toSec} settledSec={pages?.settledToSec} pending={pathsQ.isFetching} failed={pathsQ.isError && !pages} storageKey="ext-path"
                titleSuffix={method || undefined} exploreHref={chartHref(path)} onZoom={handleZoom} onZoomReset={handleZoomReset} />
            )}
          </div>
        )}

        {/* v0.9.1255 → v0.10.2671 — hostun yolları (normalize), sunucu sayfalı. */}
        <div className="card ext-sec" data-testid="ext-paths">
          <HostPathsTable
            rows={pages?.rows}
            pending={pathsQ.isPending}
            failed={pathsQ.isError && !pages}
            focusPath={path}
            rowHref={r => externalPathFocusHref(search, r.path)}
            notes={(
              <>
                {pages?.source === 'spans' && <HostStrip>{tf('outb.paths.raw', lang, { w: durationSec(pages.windowS, lang) })}</HostStrip>}
                {pages?.methodIgnored && <HostStrip>{tf('outb.methodIgnored', lang, { m: method })}</HostStrip>}
                {pages?.envIgnored && <HostStrip>{tf('outb.envIgnored', lang, { env })}</HostStrip>}
              </>
            )}
            controls={{
              q: pqDraft, onQ: setPqDraft,
              method, onMethod: m => setP({ method: m, poff: 0 }), methodOptions,
              page: pathPage, pageSize: EXTERNAL_PATHS_PAGE, hasMore, total: pages?.total ?? 0,
              onPage: p => setP({ poff: Math.max(0, p) * EXTERNAL_PATHS_PAGE }),
              onSort: () => setP({ poff: 0 }),
            }} />
        </div>
      </PageShell>
    </>
  );
}
