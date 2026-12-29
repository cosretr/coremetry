// HostStackSections — sunucu sayfasında yalnız GELEN metriğin bölümleri:
// IIS (site + uygulama havuzu), disk / ağ, Windows sayaçları ve olay günlüğü.
// Operatör onayı 2026-12-25 (docs/frontend/mockups/windows-sunucu-metrikleri.html).
import { useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import { count, decimal } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import { fmtDateTime } from '@/lib/utils';
import { logsHref } from '@/lib/logsUrl';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { Spinner } from '@/components/Spinner';
import { CollapsedSection } from '@/components/coremetry/CollapsedSection';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { stopRowClick } from '@/lib/a11y';
import { Button } from '@/components/ui/Button';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import type { HostDisk, HostIIS, HostWindows, IISPool, IISSite, LogRow, TimeRange } from '@/lib/types';
import { DISK_ATTENTION_PCT } from '@/pages/host/hostAttention';
import { directionSeries, eventLine, iisServiceOf, namedSeries, poolSince, siteSeries, type EventScope } from '@/pages/host/hostStackView';
import { hasData } from '@/pages/host/serverPage';
import { ClosedSection, HostChartCards, type ChartFrame } from './HostPageParts';

const EVENT_STEPS = [10, 100, 500]; // tavan = sunucudaki ServerLogsMaxLimit
const SEVERITY_ERROR = 17; // OTel ERROR tabanı

/** Havuz / site adı; bu sunucuda aynı adla izlenen servis varsa ona bağlanır. */
function IISName({ name, services, range }: { name: string; services: readonly string[]; range: TimeRange }) {
  const service = iisServiceOf(name, services);
  if (!service) return <>{name}</>;
  return <EntityLink to={{ kind: 'service', name: service, opts: { range } }} onClick={stopRowClick}>{name}</EntityLink>;
}

const poolCols = (lang: Lang): ColumnDef<IISPool>[] => [
  { id: 'name', label: t('hoststack.col.pool', lang), sortValue: p => p.name, naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'state', label: t('hoststack.col.state', lang), sortValue: p => (p.state === 'stopped' ? 0 : 1), naturalDir: 'asc', width: 130, keepWidth: true,
    tone: p => (p.state === 'stopped' ? 'err' : undefined) },
  { id: 'since', label: t('hoststack.col.since', lang), sortValue: p => p.sinceSec ?? -1, numeric: true, width: 120 },
  { id: 'queue', label: t('hoststack.col.queue', lang), sortValue: p => p.queue ?? -1, numeric: true, width: 110 },
  { id: 'oldest', label: t('hoststack.col.oldest', lang), sortValue: p => p.oldestMs ?? -1, numeric: true, width: 150 },
  { id: 'rejected', label: t('hoststack.col.rejected', lang), sortValue: p => p.rejected ?? -1, numeric: true, width: 120,
    tone: p => ((p.rejected ?? 0) >= 1 ? 'err' : undefined) },
];

function poolCell(p: IISPool, id: string, lang: Lang): ReactNode {
  switch (id) {
    case 'state': return t(`hoststack.pool.${p.state}`, lang);
    case 'since': return poolSince(p, lang);
    case 'queue': return p.queue == null ? '' : count(p.queue, lang);
    case 'oldest': return p.oldestMs ? duration(p.oldestMs, lang) : '';
    case 'rejected': return p.rejected == null ? '' : count(p.rejected, lang);
    default: return p.name;
  }
}

function PoolTable({ pools, services, range }: { pools: IISPool[]; services: readonly string[]; range: TimeRange }) {
  const lang = useLang();
  const columns = useMemo(() => poolCols(lang), [lang]);
  return (
    <div className="table-wrap">
      <DataTable<IISPool> storageKey="host-page-iis-pools" columns={columns} rows={pools} contentVisibility
        sort={{ initial: { id: 'state', dir: 'asc' } }} getRowKey={p => p.name} ariaLabel={t('hoststack.pools', lang)}
        state={{ kind: 'empty', message: t('hoststack.noNames', lang) }} renderCell={(p, c) => (c.id === 'name' ? <IISName name={p.name} services={services} range={range} /> : poolCell(p, c.id, lang))} />
    </div>
  );
}

const siteCols = (lang: Lang): ColumnDef<IISSite>[] => [
  { id: 'name', label: t('hoststack.col.site', lang), sortValue: s => s.name, naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'req', label: t('hoststack.col.req', lang), sortValue: s => s.requestsPerSec ?? -1, numeric: true, width: 110 },
  { id: 'get', label: 'GET', sortValue: s => s.getPerSec ?? -1, numeric: true, width: 90 },
  { id: 'post', label: 'POST', sortValue: s => s.postPerSec ?? -1, numeric: true, width: 90 },
  { id: 'conn', label: t('hoststack.col.conn', lang), sortValue: s => s.connections ?? -1, numeric: true, width: 140 },
  { id: 'sent', label: t('hoststack.col.sent', lang), sortValue: s => s.sentPerSec ?? -1, numeric: true, width: 120 },
  { id: 'recv', label: t('hoststack.col.recv', lang), sortValue: s => s.recvPerSec ?? -1, numeric: true, width: 120 },
];

function siteCell(s: IISSite, id: string, lang: Lang): ReactNode {
  const num = (v: number | null) => (v == null ? '' : decimal(v, lang));
  const rate = (v: number | null) => (v == null ? '' : bytes(v, lang));
  switch (id) {
    case 'req': return num(s.requestsPerSec);
    case 'get': return num(s.getPerSec);
    case 'post': return num(s.postPerSec);
    case 'conn': return s.connections == null ? '' : count(s.connections, lang);
    case 'sent': return rate(s.sentPerSec);
    case 'recv': return rate(s.recvPerSec);
    default: return s.name;
  }
}

// Satır tıklanınca o sitenin kendi grafikleri açılır; veri sayfada zaten var, ek sorgu yok.
function SiteTable({ iis, frame, services, range }: { iis: HostIIS; frame: ChartFrame; services: readonly string[]; range: TimeRange }) {
  const lang = useLang();
  const [open, setOpen] = useState<string | null>(null);
  const columns = useMemo(() => siteCols(lang), [lang]);
  return (
    <div className="table-wrap">
      <DataTable<IISSite> storageKey="host-page-iis-sites" columns={columns} rows={iis.sites} contentVisibility
        sort={{ initial: { id: 'req', dir: 'desc' } }} getRowKey={s => s.name} ariaLabel={t('hoststack.sites', lang)}
        state={{ kind: 'empty', message: t('hoststack.noNames', lang) }} renderCell={(s, c) => (c.id === 'name' ? <IISName name={s.name} services={services} range={range} /> : siteCell(s, c.id, lang))}
        openRow={{ isOpen: s => open === s.name, onActivate: s => setOpen(o => (o === s.name ? null : s.name)) }}
        detail={{ isOpen: s => open === s.name, render: s => <SiteDetail site={s.name} iis={iis} frame={frame} />, cellClassName: () => 'row-detail' }} />
    </div>
  );
}

function SiteDetail({ site, iis, frame }: { site: string; iis: HostIIS; frame: ChartFrame }) {
  const lang = useLang();
  const requests = useMemo(() => siteSeries(iis.requests, site), [iis.requests, site]);
  const connections = useMemo(() => siteSeries(iis.connections, site), [iis.connections, site]);
  if (!hasData(requests) && !hasData(connections)) return <div className="pod-cap">{t('hoststack.site.noCharts', lang)}</div>;
  return (
    <div className="grid-2" data-testid="host-iis-site">
      <HostChartCards frame={frame} items={[
        { id: 'site-req', title: t('hoststack.site.req', lang), series: requests },
        { id: 'site-conn', title: t('hoststack.site.conn', lang), series: connections },
      ]} />
    </div>
  );
}

/** Havuzlar, siteler ve en önemli iki grafik; ötekiler HostIISMore'da. */
export function HostIISSection({ iis, frame, connections, services, range }: {
  iis: HostIIS; frame: ChartFrame; connections: number | null;
  /** Bu sunucuda izlenen servisler: aynı adlı havuz ve site onlara bağlanır. */
  services: readonly string[]; range: TimeRange;
}) {
  const lang = useLang();
  const meta = [
    tf('hoststack.iis.meta', lang, { sites: iis.sites.length, pools: iis.pools.length }),
    connections == null ? '' : tf('hostsrv.iisConn', lang, { n: count(connections, lang) }),
  ].filter(Boolean).join(' · ');
  return (
    <div className="pod-sec" data-testid="host-iis">
      {/* i18n-exempt: ürün adı */}
      <SectionHead id="host-iis" title="IIS" meta={meta} />
      <div className="field-hint">{t('hoststack.pools', lang)}</div>
      <PoolTable pools={iis.pools} services={services} range={range} />
      <div className="field-hint mt-3">{t('hoststack.sites', lang)}</div>
      <SiteTable iis={iis} frame={frame} services={services} range={range} />
      <div className="grid-2 mt-3 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'iis-req', title: t('hoststack.chart.req', lang), series: iis.requests },
          { id: 'iis-rejected', title: t('hoststack.chart.rejected', lang), series: iis.rejectedPerMin },
        ]} />
      </div>
    </div>
  );
}

export function HostIISMore({ iis, frame }: { iis: HostIIS; frame: ChartFrame }) {
  const lang = useLang();
  const network = useMemo(() => directionSeries(iis.network, lang), [iis.network, lang]);
  if (!hasData(iis.connections) && !hasData(network)) return null;
  return (
    <ClosedSection id="host-iis-more" title={t('hostsrv.iisMore', lang)} summary={t('hostsrv.iisMore.sum', lang)} defaultOpen>
      <div className="grid-2 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'iis-conn', title: t('hoststack.chart.conn', lang), series: iis.connections },
          { id: 'iis-net', title: t('hoststack.chart.net', lang), series: network, unit: 'bytes' },
        ]} />
      </div>
    </ClosedSection>
  );
}

const latencyCols = (lang: Lang): ColumnDef<HostDisk>[] => [
  { id: 'read', label: t('hostsrv.col.readMs', lang), sortValue: d => d.readMs ?? -1, numeric: true, width: 150 },
  { id: 'write', label: t('hostsrv.col.writeMs', lang), sortValue: d => d.writeMs ?? -1, numeric: true, width: 150 },
];
const diskCols = (lang: Lang): ColumnDef<HostDisk>[] => [
  { id: 'name', label: t('hoststack.col.disk', lang), sortValue: d => d.name, naturalDir: 'asc', flex: true, minWidth: 160 },
  { id: 'used', label: t('hoststack.col.used', lang), sortValue: d => d.usedPct, numeric: true, width: 110,
    tone: d => (d.usedPct >= 95 ? 'err' : d.usedPct >= DISK_ATTENTION_PCT ? 'warn' : undefined) },
  { id: 'free', label: t('hoststack.col.free', lang), sortValue: d => d.freeBytes, numeric: true, width: 130 },
  { id: 'total', label: t('hoststack.col.total', lang), sortValue: d => d.totalBytes, numeric: true, width: 130 },
];

function diskCell(d: HostDisk, id: string, lang: Lang): ReactNode {
  switch (id) {
    case 'used': return percent(d.usedPct, lang, { from: 'pct' });
    case 'free': return bytes(d.freeBytes, lang);
    case 'total': return bytes(d.totalBytes, lang);
    case 'read': return d.readMs == null ? '' : duration(d.readMs, lang);
    case 'write': return d.writeMs == null ? '' : duration(d.writeMs, lang);
    default: return d.name;
  }
}

export function HostDiskTable({ disks }: { disks: HostDisk[] }) {
  const lang = useLang();
  // Gecikme sütunu yalnız ölçüldüyse: hiç gelmeyen ölçüm için boş sütun açılmaz.
  const latency = disks.some(d => d.readMs != null || d.writeMs != null);
  const columns = useMemo(() => (latency ? [...diskCols(lang), ...latencyCols(lang)] : diskCols(lang)), [lang, latency]);
  if (disks.length === 0) return null;
  return (
    <div className="pod-sec">
      <SectionHead id="host-disks" title={t('hoststack.disks', lang)} badges={latency ? <HelpTip text={t('hostsrv.latencyHint', lang)} /> : undefined} />
      <div className="table-wrap">
        <DataTable<HostDisk> storageKey={latency ? 'host-page-disks-latency' : 'host-page-disks'} columns={columns} rows={disks}
          sort={{ initial: { id: 'used', dir: 'desc' } }} getRowKey={d => d.name} ariaLabel={t('hoststack.disks', lang)}
          state={{ kind: 'empty' }} renderCell={(d, c) => diskCell(d, c.id, lang)} />
      </div>
    </div>
  );
}

const eventCols = (lang: Lang): ColumnDef<LogRow>[] => [
  { id: 'time', label: t('hoststack.col.time', lang), sortValue: r => r.timestamp, width: 170, keepWidth: true },
  { id: 'source', label: t('hoststack.col.source', lang), sortValue: r => eventLine(r).source, naturalDir: 'asc', width: 230 },
  { id: 'message', label: t('hoststack.col.message', lang), sortValue: r => eventLine(r).message, naturalDir: 'asc', flex: true, minWidth: 240 },
];

function eventCell(r: LogRow, id: string): ReactNode {
  switch (id) {
    case 'time': return fmtDateTime(new Date(r.timestamp / 1e6));
    case 'source': return eventLine(r).source;
    default: return <span className="whitespace-normal [overflow-wrap:anywhere]">{eventLine(r).message}</span>;
  }
}

function EventTable({ rows }: { rows: LogRow[] }) {
  const lang = useLang();
  const columns = useMemo(() => eventCols(lang), [lang]);
  if (rows.length > EVENT_STEPS[0]) {
    return (
      <div className="table-wrap">
        <DataTable<LogRow> storageKey="host-page-events" columns={columns} rows={rows} contentVisibility
          sort={{ initial: { id: 'time', dir: 'desc' } }} getRowKey={(r, i) => `${r.timestamp}-${i}`} ariaLabel={t('hoststack.events', lang)}
          state={{ kind: 'empty' }} renderCell={(r, c) => eventCell(r, c.id)} />
      </div>
    );
  }
  return (
    <div className="table-wrap">
      {/* statik tablo: son en çok 10 olay, sabit sıra (en yeni önce); sıralanmaz. */}
      <table aria-label={t('hoststack.events', lang)}>
        <thead><tr>
          <th className="w-40">{t('hoststack.col.time', lang)}</th>
          <th className="w-56">{t('hoststack.col.source', lang)}</th>
          <th>{t('hoststack.col.message', lang)}</th>
        </tr></thead>
        <tbody>
          {rows.map((r, i) => (
            <tr key={`${r.timestamp}-${i}`}>
              <td>{eventCell(r, 'time')}</td>
              <td>{eventCell(r, 'source')}</td>
              <td className="whitespace-normal [overflow-wrap:anywhere]">{eventCell(r, 'message')}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// Olay günlüğü yalnız istenince okunur: sayfa açılışı log deposuna yük
// bindirmez (kural: ölçülmemiş ES yükü varsayılan açılışa girmez). "Daha fazla"
// da bu yüzden yalnız ayrı sunucu logları tablosundan okurken var. Bölüm kapalı
// gelir; sorgu ancak açılınca koşar.
export function HostEventsSection({ host, scope, range, fromNs, toNs }: { host: string; scope: EventScope; range: TimeRange; fromNs: number; toNs: number }) {
  const lang = useLang();
  const [open, setOpen] = useState(false);
  const [limit, setLimit] = useState(EVENT_STEPS[0]);
  const q = useQuery({
    queryKey: ['host-events', host, scope.service, fromNs, toNs, limit],
    queryFn: ({ signal }) => api.hostLogs({ host, service: scope.service, severity: SEVERITY_ERROR, from: fromNs, to: toNs, limit }, signal),
    staleTime: 60_000,
    enabled: open,
  });
  const rows = q.data?.logs ?? [];
  const failed = q.isError || !!q.data?.degraded;
  const own = q.data?.source === 'server_logs';
  // Tablo pencerenin başını örtmüyor: o andan eski olaylar eksik olabilir (kararı sunucu verir).
  const completeFrom = own ? q.data?.completeFrom : undefined;
  const nextLimit = own && rows.length >= limit ? EVENT_STEPS.find(s => s > limit) : undefined;
  // Bu satırlar Loglar'da yok: ana depo ClickHouse ve pencere bütünüyle yeni tabloda.
  const notInLogs = own && q.data?.logsBackend === 'clickhouse' && !completeFrom;
  const notes = failed ? [t('hoststack.events.err', lang)] : [
    rows.length === 0 && t('hoststack.events.none', lang),
    // Yalnız ayrı tablo açıkken ve tabloda bu sunucunun hiç kaydı yokken; boş liste tek başına kanıt değil.
    rows.length === 0 && !!q.data?.neverSeen && t('hoststack.events.logsOn', lang),
    !!completeFrom && tf('hoststack.events.since', lang, { since: fmtDateTime(new Date(completeFrom)) }),
  ].filter(x => x !== false);
  const all = notInLogs ? null : <Link to={logsHref({ service: scope.service, q: scope.search, severity: SEVERITY_ERROR, window: range })} className="sec">{t('hoststack.events.all', lang)}</Link>;
  return (
    <div className="pod-sec" data-testid="host-events">
      <CollapsedSection id="host-events" title={t('hoststack.events', lang)} open={open} onOpenChange={setOpen} actions={all}
        summary={<>{t('hostsrv.ev.summary', lang)}{' '}<Button size="sm" variant="secondary" onClick={() => setOpen(true)}>{t('hoststack.events.show', lang)}</Button>{' '}{all}</>}>
        {q.isPending ? <Spinner /> : <>
          {notes.length > 0 && <div className="pod-cap" data-testid="host-events-note">{notes.map(n => <div key={n}>{n}</div>)}</div>}
          {!failed && rows.length > 0 && <EventTable rows={rows} />}
          {!failed && nextLimit && <Button size="sm" variant="secondary" className="mt-2" onClick={() => setLimit(nextLimit)}>{t('hoststack.events.more', lang)}</Button>}
        </>}
      </CollapsedSection>
    </div>
  );
}

/** Windows sayaçları. Ajandan kapatılmış olabilir (windows yok): bölüm çizilmez. */
export function HostWindowsSection({ windows, frame }: { windows: HostWindows; frame: ChartFrame }) {
  const lang = useLang();
  const name = t('hostpage.series.host', lang);
  const queue = useMemo(() => namedSeries(windows.processorQueue, name), [windows, name]);
  const page = useMemo(() => namedSeries(windows.pageFilePct, name), [windows, name]);
  const committed = useMemo(() => namedSeries(windows.committedBytes, name), [windows, name]);
  if (![queue, page, committed].some(hasData)) return null;
  return (
    <ClosedSection id="host-windows" title={t('hostsrv.win', lang)} summary={t('hostsrv.win.sum', lang)} defaultOpen>
      <div className="grid-2 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'win-queue', title: t('hoststack.chart.procQueue', lang), series: queue },
          { id: 'win-committed', title: t('hoststack.chart.committed', lang), series: committed, unit: 'bytes' },
          { id: 'win-page', title: t('hoststack.chart.pageFile', lang), series: page, unit: 'percent' },
        ]} />
      </div>
    </ClosedSection>
  );
}
