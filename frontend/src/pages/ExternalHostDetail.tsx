import { useMemo } from 'react';
import { Link, useLocation } from 'react-router';
import { useQuery, keepPreviousData } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { navHref } from '@/lib/navHref';
import { timeRangeToNs } from '@/lib/utils';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { urlSpec, zParam, zText, useUrlParams } from '@/lib/urlSchema';
import { useEntity, useEntityEnabled } from '@/lib/queries';
import { entityLiveness } from '@/lib/entityHref';
import { t, tf, useLang, useT, type Lang } from '@/lib/i18n';
import { count, fixed } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { errorTone } from '@/lib/format/tone';
import { duration } from '@/lib/format/duration';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Spinner, Empty } from '@/components/Spinner';
import { ExternalPaths } from '@/components/ExternalPaths';
import { Stat } from '@/features/dependencies/panels/shared';
import { MetricTile } from '@/pages/endpoints/MetricTile';
import { externalEntityId, externalTrendSeries } from '@/pages/external/externalHostHref';
import type { ExternalCaller, ExternalHost, ExternalHostDetail } from '@/lib/types';
import './external/ExternalHostDetail.css';

// /external/host — tek dış hostun tam sayfası (2026-12-20, operatör: "mevcut
// external sayfasında grafikleri yanda çıkıyor, endpoint sayfasına benzer
// olsun"; "entity ilişkisini de koruyalım").
//
// Eski sağ çekmecenin (External.tsx ExternalHostDrawer) her işlevi burada:
// başlık + görünen ad + ham host, kategori rozeti, Explore pivotu, 5 dk
// trend (çağrı / hata / p99 — artık tam boy CorePanel grafikleri),
// çağıran servisler tablosu (sıralı, boyutlanır, servis entity bağlantısı)
// ve en çok çağrılan yollar. Eklenen: RED karoları (liste satırının AYNI
// sayıları — aynı sorgu anahtarı, liste sayfasından gelince ek istek yok)
// ve entity kaydının durumu (`ext:<host>`; kayıt sayfasına bağlantı).
//
// URL tek kaynak: ?host=&range=&env=. Eski `/external?host=` adresi liste
// sayfasında buraya yönlenir. Sayfa yalnız okur: viewer aynısını görür.
const URL_SPEC = urlSpec({ host: zParam(zText(1024), '') });

const callerCols = (lang: Lang): ColumnDef<ExternalCaller>[] => [
  { id: 'service',   label: t('extd.col.service', lang), sortValue: c => c.service,   naturalDir: 'asc', flex: true, minWidth: 180, priority: 1, mono: true },
  { id: 'calls',     label: t('extd.col.calls', lang),   sortValue: c => c.calls,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 2 },
  { id: 'errorRate', label: t('extd.col.errRate', lang), sortValue: c => c.errorRate, numeric: true, naturalDir: 'desc', width: 90, minWidth: 64, priority: 2,
    tone: c => errorTone(c.errorRate) ?? 'faint' },
  { id: 'avgMs',     label: t('extd.col.avg', lang),     sortValue: c => c.avgMs,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 3 },
  { id: 'p99Ms',     label: t('extd.col.p99', lang),     sortValue: c => c.p99Ms,     numeric: true, naturalDir: 'desc', width: 100, minWidth: 70, priority: 2,
    tone: c => (c.p99Ms > 1000 ? 'err' : c.p99Ms > 200 ? 'warn' : undefined) },
];

export default function ExternalHostDetailPage() {
  const tn = useT();
  const lang = useLang();
  const { search } = useLocation();
  const [{ host }] = useUrlParams(URL_SPEC);
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const windowMin = Math.max((to - from) / 60e9, 1);

  // Liste sayfasıyla AYNI anahtar: satır oradan geliyorsa önbellekte.
  const listQ = useQuery({
    queryKey: ['external', from, to],
    queryFn: () => api.external(from, to),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
    enabled: !!host,
  });
  const row: ExternalHost | undefined = useMemo(
    () => (listQ.data ?? []).find(r => r.host === host), [listQ.data, host]);

  // Çekmecenin yükü (sayfa açılınca; liste ön-yüklemesi yok).
  const q = useQuery({
    queryKey: ['external-host', host, from, to],
    queryFn: () => api.externalHost(host, from, to),
    staleTime: 30_000,
    enabled: !!host,
  });
  const detail: ExternalHostDetail | null | undefined =
    q.isPending ? undefined : q.isError ? null : q.data;

  // Entity modeli: dış host `ext:<host>` kaydıdır. Model kapalıysa ya da
  // kayıt yoksa (ext tavanı dışında) rozet çizilmez, sayfa aynı kalır.
  const ent = useEntityEnabled(!!host);
  const entityId = externalEntityId(host);
  const entQ = useEntity(entityId, undefined, ent.enabled && !!host);
  const entRec = entQ.data?.entity;
  const live = entRec ? entityLiveness(entRec) : null;

  const series = useMemo(() => externalTrendSeries(detail?.trend), [detail]);
  const cols = useMemo(() => callerCols(lang), [lang]);

  if (!host) {
    return (
      <>
        <Topbar title={tn('page.externalHost')} />
        <PageShell>
          <Empty icon="⚠" title={t('extd.noHost', lang)}>
            <Link to={navHref('/external', search)}>{t('extd.backToList', lang)}</Link>
          </Empty>
        </PageShell>
      </>
    );
  }

  // Explore pre-filtered to this destination's client spans — the same
  // DSL deep-link the drawer carried (DependenciesTable shape).
  const exploreHref = `/explore?dsl=${encodeURIComponent(`peer.service = "${host}"`)}&mode=advanced&result=traces`;
  const display = detail?.display || row?.display;
  const category = detail?.category || row?.category;
  const errTone = errorTone(row?.errorRate);
  const p99Tone = row ? (row.p99Ms > 1000 ? 'err' : row.p99Ms > 200 ? 'warn' : undefined) : undefined;
  const noRow = !listQ.isPending && !row;
  const chartEmpty = detail === undefined ? t('extd.chart.loading', lang) : t('extd.chart.empty', lang);
  const callers = detail?.callers ?? [];

  return (
    <>
      <Topbar title={tn('page.externalHost')} range={range} onRangeChange={setRange} />
      <PageShell>
        <div className="ext-crumb">
          <Link to={navHref('/external', search)}>{tn('nav.external')}</Link> › {t('extd.crumb', lang)}
        </div>

        <div className="ext-head" data-testid="ext-head">
          <span className="ext-head__name mono" title={host}>{display || host}</span>
          {category
            ? <span className="badge b-gray" data-testid="ext-category">{category}</span>
            : null}
          {live === 'live' && <span className="badge b-gray" title={entityId}>{t('entityD.live', lang)}</span>}
          {live === 'stale' && <span className="badge b-warn" title={t('entityD.staleTitle', lang)}>{t('entityD.stale', lang)}</span>}
          {live === 'gone' && <span className="badge b-err" title={entityId}>{t('entityD.gone', lang)}</span>}
          <span className="ext-head__actions">
            {entRec && (
              <Link className="sec" to={`/entity?${new URLSearchParams({ id: entityId }).toString()}`}
                title={entityId} data-testid="ext-entity-link">
                {t('extd.entityRecord', lang)}
              </Link>
            )}
            <Link className="accent" to={exploreHref} data-testid="ext-explore-link">{t('extd.explore', lang)}</Link>
          </span>
        </div>
        {display && <div className="ext-head__raw mono">{host}</div>}

        {/* RED karoları — liste satırının sayıları (aynı pencere, aynı okuma). */}
        <div className="ext-tiles" data-testid="ext-tiles">
          {listQ.isPending && !row && <Spinner />}
          {noRow && <div className="pod-cap">{t('extd.notInWindow', lang)}</div>}
          {row && (
            <>
              <Stat label={t('extd.tile.calls', lang)} value={count(row.calls, lang)} />
              <Stat label={t('extd.tile.reqMin', lang)} value={fixed(row.calls / windowMin, 1, lang)} />
              <Stat label={t('extd.tile.errors', lang)} value={count(row.errors, lang)} tone={errTone} />
              <Stat label={t('extd.tile.errRate', lang)} value={percent(row.errorRate, lang, { from: 'pct', digits: 2 })} tone={errTone} />
              <Stat label={t('extd.tile.avg', lang)} value={duration(row.avgMs, lang)} />
              <Stat label={t('extd.tile.p99', lang)} value={duration(row.p99Ms, lang)} tone={p99Tone} />
            </>
          )}
        </div>

        {/* Üç seri — sunucunun 5 dk kovaları; çekmecenin satır içi çizgilerinin tam boy hâli. */}
        <div className="ext-charts" data-testid="ext-charts">
          <MetricTile label={t('extd.chart.calls', lang)} storageKey="ext-calls"
            series={series.calls} unit="reqps" range={range} emptyLabel={chartEmpty}
            onZoom={handleZoom} onZoomReset={handleZoomReset} />
          <MetricTile label={t('extd.chart.errors', lang)} storageKey="ext-errors"
            series={series.errors} unit="percent" role="error" range={range} emptyLabel={chartEmpty}
            onZoom={handleZoom} onZoomReset={handleZoomReset} />
          <MetricTile label={t('extd.chart.p99', lang)} storageKey="ext-p99"
            series={series.p99} unit="ms" range={range} emptyLabel={chartEmpty}
            onZoom={handleZoom} onZoomReset={handleZoomReset} />
        </div>

        {detail === null && <Empty icon="⚠" title={t('extd.loadErr', lang)} compact />}

        <div className="card ext-sec" data-testid="ext-callers">
          <SectionHead id="ext-callers" title={tf('extd.callers', lang, { n: callers.length })} />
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
                    <EntityLink to={{ kind: 'service', name: c.service, opts: { range } }}
                      title={[c.service, ...c.topLabels].join('\n')}>
                      {c.service}
                    </EntityLink>
                  );
                case 'calls': return count(c.calls, lang);
                case 'errorRate': return fixed(c.errorRate, 2, lang);
                case 'avgMs': return fixed(c.avgMs, 1, lang);
                case 'p99Ms': return fixed(c.p99Ms, 0, lang);
                default: return null;
              }
            }} />
        </div>

        {/* v0.9.1255 — hostun altındaki uçlar (normalize yol grupları). */}
        {detail && (
          <div className="card ext-sec" data-testid="ext-paths">
            <SectionHead id="ext-paths" title={t('extd.paths', lang)} />
            <ExternalPaths paths={detail.paths} error={detail.pathsError} windowS={detail.pathsWindowS} />
          </div>
        )}
      </PageShell>
    </>
  );
}
