// HostEntityPage — K8s dışı host'un kendi detay sayfası (/entity?id=host:<ad>).
//
// Operatör (2026-12-16): "host birinci sınıf entity, pod gibi ayrı sayfa";
// /hosts çekmecesi kalktı, her host bağlantısı buraya gelir (entityHref).
// Kimlik + görülme + host → servis ilişkisi entity API'sinden
// (GET /api/entity?id=host:<ad>; ad eşleştirmesi yok), CPU / bellek trendi ve
// servis başına süreç değerleri /api/hosts/detail'den (CH ya da VM, metrik
// kaynağına göre; system.* varsa ana seri host düzeyi, süreç toplamı ayrı
// seri). Örneksiz dakika boşluk çizilir. OS, host üstündeki servisin runtime
// parmak izinden (os.type). Host'a bağlı Problem / olay listesi YOK: problem
// API'si host entity'siyle süzülemiyor (ad eşleştirmesi yapılmaz).
import { useMemo } from 'react';
import { Link, useLocation } from 'react-router';
import { navHref } from '@/lib/navHref';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { DEFAULT_RANGE_PRESET } from '@/lib/useUrlRange';
import { usePageZoomRange } from '@/lib/chart/usePageZoomRange';
import { timeRangeToNs, fmtDateTime } from '@/lib/utils';
import { useEntity } from '@/lib/queries';
import { useServiceRuntime } from '@/lib/queries/services';
import { entityLiveness } from '@/lib/entityHref';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { Topbar } from '@/components/Topbar';
import { PageShell } from '@/components/coremetry/PageShell';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { Spinner, Empty } from '@/components/Spinner';
import { MultiLineChart } from '@/components/MultiLineChart';
import { Stat } from '@/features/dependencies/panels/shared';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef,
} from '@/components/ui/DataTable';
import { HostChartCards, HostDiskTable, HostIISSection, HostNotes, HostWindowsSection, type ChartFrame } from '@/components/coremetry/host/HostStackSections';
import { directionSeries, hostNotes, lastSum } from './hostStackView';
import { decimal, count } from '@/lib/format/number';
import type { HostDetail, HostStack, TimeRange } from '@/lib/types';
import {
  hostNameFromId, hostTrendSeries, seriesList, hostState, hostLastSeenMs, hostServiceItems, hostHasData,
  type HostServiceItem, type HostState,
} from './hostPage';

const svcCols = (lang: Lang): ColumnDef<HostServiceItem>[] => [
  { id: 'service', label: t('hostpage.col.service', lang), sortValue: s => s.service, naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'cpu', label: t('hostpage.col.procCpu', lang), sortValue: s => s.cpuPct ?? -1, numeric: true, width: 130 },
  { id: 'mem', label: t('hostpage.col.procMem', lang), sortValue: s => s.memBytes ?? -1, numeric: true, width: 140 },
];

const STATE_CLS: Record<HostState, string> = {
  up: 'b-gray', stale: 'b-warn', gone: 'b-err', unknown: 'b-gray',
};
const DASH = '—'; // i18n-exempt: boş değer işareti
const ROW = { display: 'flex', gap: 8, alignItems: 'center', flexWrap: 'wrap' } as const;

export function HostEntityPage({ id, at }: { id: string; at: number }) {
  const lang = useLang();
  const name = hostNameFromId(id);
  const { search } = useLocation();
  const { range, setRange, handleZoom, handleZoomReset } = usePageZoomRange(DEFAULT_RANGE_PRESET);
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]);
  const entQ = useEntity(id, at || undefined, !!name);
  const detailQ = useQuery({
    queryKey: ['host-detail', name, from, to],
    queryFn: () => api.hostDetail(name, from, to),
    staleTime: 60_000,
    enabled: !!name,
  });
  // Gelen metriğe göre bölümler (IIS, disk, Windows): ayrı sorgu, sayfayı bekletmez.
  const stackQ = useQuery({
    queryKey: ['host-stack', name, from, to],
    queryFn: () => api.hostStack(name, from, to),
    staleTime: 60_000,
    enabled: !!name,
  });
  const detail: HostDetail | null | undefined = detailQ.isPending ? undefined : detailQ.isError ? null : detailQ.data;
  const ent = entQ.data;
  const services = useMemo(() => hostServiceItems(ent?.services, detail?.services), [ent, detail]);
  const pending = !!name && (entQ.isPending || detailQ.isPending);
  const known = !!ent || hostHasData(detail);

  return (
    <>
      <Topbar title={`${t('hostpage.kind', lang)} · ${name || id}`} range={range} onRangeChange={setRange} />
      <PageShell>
        {!name && <Empty icon="—" title={t('entityD.noId', lang)} />}
        {!!name && pending && <Spinner />}
        {!!name && !pending && !known && (
          <Empty icon="—" title={t('hostpage.notFound', lang)}>
            <span className="mono">{name}</span>
            <div style={{ marginTop: 8 }}><Link to={navHref('/hosts', search)}>{t('hostpage.backToList', lang)}</Link></div>
          </Empty>
        )}
        {!!name && !pending && known && (
          <HostBody name={name} detail={detail} stack={stackQ.data} stackFailed={stackQ.isError} fromNs={from} ent={ent} services={services} range={range} toNs={to}
            onZoom={handleZoom} onZoomReset={handleZoomReset} />
        )}
      </PageShell>
    </>
  );
}

function HostBody({ name, detail, stack, stackFailed, fromNs, ent, services, range, toNs, onZoom, onZoomReset }: {
  name: string;
  detail: HostDetail | null | undefined;
  stack: HostStack | undefined;
  stackFailed: boolean;
  fromNs: number;
  ent: ReturnType<typeof useEntity>['data'];
  services: HostServiceItem[];
  range: TimeRange;
  toNs: number;
  onZoom: (fromSec: number, toSec: number) => void;
  onZoomReset: () => void;
}) {
  const lang = useLang();
  const { search } = useLocation();
  const trend = detail?.trend ?? [];
  const sys = detail?.trendSource === 'system';
  const state = hostState(trend, toNs, ent ? entityLiveness(ent.entity) : undefined);
  const lastSeen = hostLastSeenMs(trend, ent?.entity.lastSeen);
  // OS — host üstündeki ilk servisin runtime parmak izi (os.type); servis
  // ilişkisi entity modelinden geldiği için ad eşleştirmesi değil.
  const rtQ = useServiceRuntime(services[0]?.service ?? '');
  const os = rtQ.data?.os;
  const now = detail?.now;
  const hostLbl = t('hostpage.series.host', lang);
  const procLbl = t('hostpage.series.proc', lang);
  const cpuSeries = useMemo(() => seriesList(
    hostTrendSeries(trend, 'cpuPct', sys ? hostLbl : procLbl),
    sys ? hostTrendSeries(trend, 'procCpuPct', procLbl) : null,
  ), [trend, sys, hostLbl, procLbl]);
  const memSeries = useMemo(() => seriesList(
    hostTrendSeries(trend, 'memBytes', sys ? hostLbl : procLbl),
    sys ? hostTrendSeries(trend, 'procMemBytes', procLbl) : null,
  ), [trend, sys, hostLbl, procLbl]);
  const memPctSeries = useMemo(() => seriesList(hostTrendSeries(trend, 'memPct', hostLbl)), [trend, hostLbl]);
  const xRange = useMemo(() => ({ from: trend.length ? trend[0].bucket : 0, to: toNs / 1e9 }), [trend, toNs]);
  const syncKey = `entity-host:${name}`;
  const frame: ChartFrame = { xRange, syncKey, onZoom, onZoomReset };
  const notes = useMemo(() => (stack ? hostNotes(stack, lang) : []), [stack, lang]);
  const diskIO = useMemo(() => directionSeries(stack?.diskIO ?? [], lang), [stack, lang]);
  const network = useMemo(() => directionSeries(stack?.network ?? [], lang), [stack, lang]);
  const iis = stack?.iis;
  const reqNow = iis ? lastSum(iis.requests) : null;
  const connNow = iis ? lastSum(iis.connections) : null;
  const rejNow = iis ? lastSum(iis.rejectedPerMin) : null;
  const cols = useMemo(() => svcCols(lang), [lang]);
  const svcDt = useDataTable<HostServiceItem>({
    storageKey: 'host-page-services', columns: cols, rows: services,
    initialSort: { id: 'cpu', dir: 'desc' },
  });
  const sources = [ent?.entity.source, detail?.trendSource === 'system' ? 'system.*' : detail?.trendSource === 'process' ? 'process.*' : '']
    .filter(Boolean).join(' · ');

  return (
    <div data-testid="host-page">
      <div style={ROW}>
        <Link to={navHref('/hosts', search)} className="sec">{t('hostpage.backToList', lang)}</Link>
        <span className="field-hint">›</span>
        <span className="badge b-info mono" title={ent?.entity.id ?? `host:${name}`}>{name}</span>
        {stack?.kind && <span className="badge b-info" data-testid="host-kind">{t(`hoststack.kind.${stack.kind}`, lang)}</span>}
        {/* i18n-exempt: OTel öznitelik adı (os.type) */}
        {os && <span className="badge b-gray" title="os.type">{os}</span>}
        {/* i18n-exempt: OTel öznitelik adı (cloud.availability_zone) */}
        {detail?.zone && <span className="badge b-gray" title="cloud.availability_zone">{detail.zone}</span>}
        <span className={`badge ${STATE_CLS[state]}`} data-testid="host-state">{t(`hostpage.state.${state}`, lang)}</span>
      </div>
      <div className="pod-cap">
        {lastSeen != null ? tf('hostpage.lastSeen', lang, { at: fmtDateTime(new Date(lastSeen)) }) : t('hostpage.neverSeen', lang)}
        {sources && <>{' · '}{tf('entityD.source', lang, { source: sources })}</>}
      </div>

      <HostNotes notes={notes} />
      {stackFailed && <div className="pod-cap">{t('hostpage.loadErr', lang)}</div>}

      {(iis || (now && (now.cpuPct != null || now.memPct != null || now.memBytes != null || now.memTotalBytes != null))) && (
        <div className="pod-sec">
          <SectionHead id="host-now" title={t('hosts.now.title', lang)} />
          <div style={{ ...ROW, gap: 12 }}>
            {reqNow != null && <Stat label={t('hoststack.stat.req', lang)} value={decimal(reqNow, lang)} />}
            {connNow != null && <Stat label={t('hoststack.stat.conn', lang)} value={count(connNow, lang)} />}
            {rejNow != null && <Stat label={t('hoststack.stat.rejected', lang)} value={decimal(rejNow, lang)} tone={rejNow >= 1 ? 'err' : undefined} />}
            {now?.cpuPct != null && <Stat label={t('hosts.now.cpu', lang)} value={percent(now.cpuPct, lang, { from: 'pct' })} tone={now.cpuPct > 85 ? 'err' : now.cpuPct > 60 ? 'warn' : undefined} />}
            {now?.memPct != null && <Stat label={t('hosts.now.memPct', lang)} value={percent(now.memPct, lang, { from: 'pct' })} tone={now.memPct > 85 ? 'err' : now.memPct > 60 ? 'warn' : undefined} />}
            {now?.memBytes != null && <Stat label={t('hosts.now.memUsed', lang)} value={bytes(now.memBytes, lang)} />}
            {now?.memTotalBytes != null && <Stat label={t('hosts.now.memTotal', lang)} value={bytes(now.memTotalBytes, lang)} />}
          </div>
        </div>
      )}

      {iis && <HostIISSection iis={iis} frame={frame} />}

      <div className="pod-sec">
        <SectionHead id="host-trend" title={t('hostpage.trend.title', lang)}
          source={detail?.trendSource === 'system' ? 'system.* · process.*' : detail?.trendSource === 'process' ? 'process.*' : undefined} />
        {detail === null ? (
          <Empty icon="!" title={t('hostpage.loadErr', lang)} compact />
        ) : cpuSeries.length === 0 && memSeries.length === 0 ? (
          <div className="pod-cap" data-testid="host-no-metrics">{t('hostpage.trend.empty', lang)}</div>
        ) : (
          <div className="ov-grid ov-charts-3 ov-mb">
            <div className="card">
              <div className="field-hint">{t('hostpage.trend.cpu', lang)}</div>
              {cpuSeries.length === 0 ? <div className="pod-cap">{DASH}</div>
                : <MultiLineChart series={cpuSeries} height={180} unit="percent" xRange={xRange} syncKey={syncKey} legendStorageKey="host-page-cpu" onZoom={onZoom} onZoomReset={onZoomReset} />}
            </div>
            <div className="card">
              <div className="field-hint">{t('hostpage.trend.mem', lang)}</div>
              {memSeries.length === 0 ? <div className="pod-cap">{DASH}</div>
                : <MultiLineChart series={memSeries} height={180} unit="bytes" xRange={xRange} syncKey={syncKey} legendStorageKey="host-page-mem" onZoom={onZoom} onZoomReset={onZoomReset} />}
            </div>
            {memPctSeries.length > 0 && (
              <div className="card">
                <div className="field-hint">{t('hosts.trend.memPct', lang)}</div>
                <MultiLineChart series={memPctSeries} height={180} unit="percent" xRange={xRange} syncKey={syncKey} legendStorageKey="host-page-mempct" onZoom={onZoom} onZoomReset={onZoomReset} />
              </div>
            )}
            <HostChartCards frame={frame} items={[
              { id: 'disk', title: t('hoststack.chart.disk', lang), series: diskIO, unit: 'bytes' },
              { id: 'net', title: t('hoststack.chart.hostNet', lang), series: network, unit: 'bytes' },
            ]} />
          </div>
        )}
      </div>

      {stack && <HostDiskTable disks={stack.disks} />}
      {stack?.windows && <HostWindowsSection host={name} windows={stack.windows} range={range} fromNs={fromNs} toNs={toNs} frame={frame} />}

      <div className="pod-sec">
        <SectionHead id="host-services" title={t('hostpage.svc.title', lang)} meta={tf('hostpage.svc.sub', lang, { n: services.length })} />
        <div className="table-wrap">
          <table {...svcDt.tableProps} aria-label={t('hostpage.svc.title', lang)}>
            <DataTableColgroup dt={svcDt} />
            <DataTableHead dt={svcDt} />
            <tbody>
              {svcDt.sortedRows.length === 0 ? (
                <DataTableState dt={svcDt} kind="empty" message={t('hostpage.svc.empty', lang)} />
              ) : svcDt.sortedRows.map(s => (
                <tr key={s.service}>
                  <td>
                    <EntityLink to={{ kind: 'service', name: s.service, opts: { range } }} className="mono">{s.service}</EntityLink>
                  </td>
                  <td className={s.cpuPct == null ? 'num cell-faint' : 'num'}>{percent(s.cpuPct, lang, { from: 'pct' })}</td>
                  <td className={s.memBytes == null ? 'num cell-faint' : 'num'}>{bytes(s.memBytes, lang)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
