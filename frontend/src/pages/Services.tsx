import { useState } from 'react';
import { useNavigate } from 'react-router';
import { Topbar } from '@/components/Topbar';
import { DataTableColgroup, DataTableHead, DataTableState, MiddleEllipsis, type DataTableStateProps } from '@/components/ui/DataTable';
import { SERVICE_COLS, serviceColLabel } from '@/lib/servicesTable';
import type { ServicesRankInfo, ServicesSortNote } from '@/lib/servicesMetricRed';
import { sparkIsMetric } from '@/lib/servicesMetricRed';
import { useTableNav } from '@/lib/useTableNav';
import { t, tf, useLang, useT } from '@/lib/i18n';
import { fmtNum } from '@/lib/utils';
import { encodeRange, encodeFilters, buildQuery } from '@/lib/urlState';
import { useUrlRange, DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { useUrlEnv } from '@/lib/useUrlEnv';
import { useUrlPage } from '@/lib/useUrlPage';
import type { Service, SpanAgg } from '@/lib/types';
import { serviceHref } from '@/lib/serviceHref';
import { useSadeShell } from '@/lib/useSadeShell';
import { ListPage } from '@/components/coremetry/ListPage';
import { Pager } from '@/components/Pager';
import { useServicesPage, PAGE_SIZE } from './services/useServicesPage';
import { useServicesFilters } from './services/ServicesFilters';
import { ServiceRow, type SparkAgg } from './services/ServiceRow';

export default function ServicesPage() {
  const lang = useLang();
  const tn = useT();
  const sade = useSadeShell();
  const navigate = useNavigate();
  const [range, setRange] = useUrlRange(DEFAULT_RANGE_PRESET);
  // Topbar ortam seçicisi; sunucuda deploy_env koşulu (sayfalama doğru kalır).
  const [env] = useUrlEnv();
  // Sayfa URL'de (paylaşılan link aynı sayfayı açar); setter kimliği sabit (lib/useUrlPage.ts).
  const [page, setPage] = useUrlPage();
  const p = useServicesPage(range, env, page, setPage);
  const { data, dt, displayRows, redMetric, redSpark, sparklines, lastDeploy, lastDeployRangeNs, runtimes, total, hasMore, sortBy, sortDir } = p;
  // Liste şablonu yuvaları (coremetry/ListPage); sıra ve hiza şablonda.
  const slots = useServicesFilters(p);

  const [controlsShown, setControlsShown] = useState(data != null);
  if (data != null && !controlsShown) setControlsShown(true);

  const goToService = (svc: string) =>
    navigate(serviceHref(svc, { range }));

  // Durumlar tablonun İÇİNDE, başlık durur. Okuma hatası boş durum gibi sunulmaz (sunucu
  // metni + uyarı + ↻); kurulum talimatı yalnız hiçbir süzgeç yokken. Sunucuya giden
  // süzgeç boş döndüyse "eşleşme yok"; Reset cluster / namespace / env'i silmediğinden
  // yalnız onlar seçiliyken "Filtreleri temizle" basılmaz.
  const { q: committedFilter, ownerTeam, sreTeam, tech, cluster, namespace, err: errorsOnly, minSpans, minP99 } = p.uf;
  const shown = displayRows;
  const serverFiltered = !!(committedFilter || ownerTeam || sreTeam || tech || cluster || namespace || env
    || errorsOnly || minSpans || minP99);
  const resettable = !!(committedFilter || ownerTeam || sreTeam || tech || errorsOnly || minSpans || minP99);
  const tableState: Omit<DataTableStateProps<Service>, 'dt'> =
    data === undefined ? { kind: 'loading', skeletonRows: 10 }
    : data === null ? {
        kind: 'error',
        onRetry: p.retry,
        message: `Servis listesi okunamadı${p.loadErr ? `: ${p.loadErr}` : ''} — bu bir okuma hatası; servislerin ve `
          + 'telemetrileri etkilenmedi, bu başarılı olana dek collector tarafında arama.',
      }
    : data.length > 0 || serverFiltered ? {
        kind: 'no-match',
        message: 'Geçerli süzgeçlerle eşleşen servis yok',
        ...(resettable ? { onClearFilters: p.reset } : {}),
      }
    : {
        kind: 'empty',
        message: 'Henüz servis yok',
        detail: (
          <span>
            {t('ui.f.otlpPoint', lang)} <code>OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:14318</code> (HTTP)
            {t('ui.f.or', lang)} <code>:14317</code> (gRPC).
          </span>
        ),
      };

  // j/k satır gezinmesi; Enter / o servisi açar.
  const tableNav = useTableNav<Service>(displayRows, {
    pageId: 'services',
    onOpen: (svc) => goToService(svc.name),
    // Klavye sayfa sınırını geçer; son/ilk sayfada false = dur (yalancı "başa atla" yok).
    onPageBoundary: dir => {
      if (dir === 'next') {
        if (!hasMore) return false;
        setPage(p => p + 1);
        return true;
      }
      if (page === 0) return false;
      setPage(p => Math.max(0, p - 1));
      return true;
    },
  });

  // Hücre tıkı tıklanan metriğin agg'ıyla /explore'a (span RED'i; /metrics OTel metriği ister).
  const goToExplore = (svc: string, agg: SpanAgg) => {
    const filters = encodeFilters([{ k: 'service.name', op: '=', v: [svc] }]);
    const q = buildQuery([
      ['range', encodeRange(range)],
      ['filters', filters],
      ['agg', agg],
      ['field', 'duration_ms'],
      ['result', 'metric'],
    ]);
    navigate(`/explore?${q}`);
  };
  // Mini-grafik metrikten çiziliyorsa servisin Overview'u (aynı kaynak), değilse Explore.
  const sparkClick = (svc: string, agg: SparkAgg) => {
    if (sparkIsMetric(redSpark[svc], agg)) navigate(serviceHref(svc, { range }));
    else goToExplore(svc, agg);
  };

  return (
    <>
      <Topbar title={tn('nav.services')} range={range} onRangeChange={setRange} envApplies sampling="services" />
      {/* Filtre satırı ilk liste gelince çizilir ve bir daha sökülmez: boş sonuç ya da hatadan
          sonraki okumada sökülünce arama kutusu odağı ve yazılan tuşları yitiriyordu. */}
      <ListPage controls={controlsShown} {...slots} viewOptions={data != null && slots.viewOptions}
        resultInfo={shown.length > 0 && <ServicesResultCount shown={shown.length} total={total} />}>
        <div className="table-wrap" data-tour="services-table"
          style={{ opacity: p.refreshing ? 0.55 : 1, transition: 'opacity 120ms' }}
          aria-busy={p.refreshing}>
          <table {...dt.tableProps}>
            <DataTableColgroup dt={dt} />
            <DataTableHead dt={dt} renderLabel={c => TOUR_COL_ANCHOR[c.id]
              ? <span data-tour={TOUR_COL_ANCHOR[c.id]}>{c.label}</span>
              : c.label} />
            <tbody>
              {shown.length === 0 && <DataTableState dt={dt} {...tableState} />}
              {shown.map((s, i) => (
                <ServiceRow key={s.name} s={s} i={i} tableNav={tableNav}
                  pinned={p.pinned.has(s.name)} togglePin={p.togglePin} prefetchService={p.prefetchService}
                  href={serviceHref(s.name, { range })} onOpen={() => goToService(s.name)}
                  rt={runtimes?.[s.name]} langIcon={sade} rm={redMetric[s.name]}
                  spanSpark={sparklines[s.name] ?? []} metricSpark={redSpark[s.name]}
                  namespace={namespace} showDelta={p.showDelta} sparkClick={sparkClick}
                  cellProps={dt.cellProps} Mid={MiddleEllipsis}
                  deploy={lastDeploy[s.name]} rangeNs={lastDeployRangeNs ?? undefined} team={p.catalog[s.name]?.ownerTeam} />
              ))}
            </tbody>
          </table>
        </div>
        {/* Toplam yalnız kesinse (cluster/env süzgecinde ham yol vermez): yoksa gezinme hasMore'la. */}
        {shown.length > 0 && (total != null ? (
          <Pager mode="offset" count="exact" total={total}
            page={page} pageSize={PAGE_SIZE} onPage={setPage}
            lastReachablePage={Math.max(0, Math.ceil(total / PAGE_SIZE) - 1)}
            extras={<ServicesPagerExtras sortBy={sortBy} sortDir={sortDir} env={env} spanSource={p.source === 'span'} sortNote={p.metricSortNote} rank={p.rank} />} />
        ) : (
          <Pager mode="offset" count="skip"
            page={page} pageSize={PAGE_SIZE} hasMore={hasMore} onPage={setPage}
            extras={<ServicesPagerExtras sortBy={sortBy} sortDir={sortDir} env={env} spanSource={p.source === 'span'} sortNote={p.metricSortNote} rank={p.rank} />} />
        ))}
      </ListPage>
    </>
  );
}

// Tablo üstü sonuç sayısı: kesin toplam varsa o, yoksa (cluster/env süzgeci) bu sayfadaki satır.
function ServicesResultCount({ shown, total }: { shown: number; total: number | null | undefined }) {
  const lang = useLang();
  return (
    <span>
      {total != null
        ? tf('services.pager.total', lang, { n: fmtNum(total) })
        : tf('services.pager.page', lang, { n: shown })}
    </span>
  );
}

// Rehberli turun kolon başlığı çapaları (features/tour/steps.ts TOUR_ANCHORS).
const TOUR_COL_ANCHOR: Record<string, string> = {
  spanCount: 'services-col-spans',
  errorRate: 'services-col-errors',
  p99:       'services-col-p99',
  p99Delta:  'services-col-delta',
};

// Pager'ın extras yuvası: sıralama ve sıralamanın gerçek tabanı ('fleet' filo sırası,
// 'metric' tek sayfa gösterilen değerle, 'spans' sayfalar span sırasıyla). Toplam tablo üstünde.
function ServicesPagerExtras({ sortBy, sortDir, env, spanSource, sortNote, rank }: {
  sortBy: string; sortDir: string; env: string; spanSource: boolean;
  sortNote: ServicesSortNote; rank: ServicesRankInfo | null;
}) {
  const lang = useLang();
  const col = SERVICE_COLS.some(c => c.id === sortBy) ? serviceColLabel(sortBy, lang, !spanSource) : sortBy;
  const dir = t(sortDir === 'asc' ? 'services.pager.asc' : 'services.pager.desc', lang);
  return (
    <>
      {tf('services.pager.sorted', lang, { col, dir })}
      {/* Span kaynağı: sıra ve değerler tek kaynaktan (CH span), tüm sayfalarda. */}
      {spanSource && <>{' '}{t('services.pager.noteSpanSource', lang)}</>}
      {sortNote === 'metric' && (
        <span title="All matching services fit on this page, so rows are ordered by the values shown (unsampled metric where present, sampled spans otherwise).">
          {' '}{t('services.pager.noteMetric', lang)}
        </span>
      )}
      {sortNote === 'fleet' && rank && (
        <span title={`Ranked across all pages by the value shown in the column: the unsampled VictoriaMetrics value for the ${fmtNum(rank.metricRanked)} services that have one, the sampled span value (marked sampled) for the rest.`}>
          {' '}{t('services.pager.noteFleet', lang)}
        </span>
      )}
      {sortNote === 'spans' && (
        <span title={'Which services are on each page follows the sampled span rank (metric values are read only for the visible page, so they cannot reorder across pages). Inside the page rows are ordered by the values shown.'
          + (rank?.notes?.length ? ' Fleet metric rank unavailable: ' + rank.notes.join('; ') : '')}>
          {' '}{t('services.pager.noteSpans', lang)}
        </span>
      )}
      {/* Span mini-grafiklerinin MV'sinde env boyutu yok: env süzgecinde gizlenir; metrik olanlar kalır. */}
      {env && (
        <span title={t(spanSource ? 'services.pager.envTip' : 'services.pager.envTipMetric', lang)}>
          {' · '}{tf('services.pager.env', lang, { env })}
        </span>
      )}
    </>
  );
}
