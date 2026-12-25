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
import { MultiLineChart } from '@/components/MultiLineChart';
import { Button } from '@/components/ui/Button';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import type { HostDisk, HostIIS, HostWindows, IISPool, IISSite, LogRow, SpanMetricSeries, TimeRange } from '@/lib/types';
import { DISK_WARN_PCT, directionSeries, eventLine, namedSeries, poolSince, type EventScope } from '@/pages/host/hostStackView';

export interface ChartFrame {
  xRange: { from: number; to: number };
  syncKey: string;
  onZoom: (fromSec: number, toSec: number) => void;
  onZoomReset: () => void;
}

const EVENT_STEPS = [10, 100, 500]; // tavan = sunucudaki ServerLogsMaxLimit
const SEVERITY_ERROR = 17; // OTel ERROR tabanı

export interface ChartItem { id: string; title: string; series: SpanMetricSeries[]; unit?: string }

/** Kartlı grafik ızgarası; verisi olmayan kart çizilmez. */
export function HostChartCards({ items, frame }: { items: ChartItem[]; frame: ChartFrame }) {
  return (
    <>
      {items.filter(c => c.series.some(s => s.points.length > 0)).map(c => (
        <div key={c.id} className="card" data-testid={`host-chart-${c.id}`}>
          <div className="field-hint">{c.title}</div>
          <MultiLineChart series={c.series} height={180} unit={c.unit} xRange={frame.xRange} syncKey={frame.syncKey}
            legendStorageKey={`host-page-${c.id}`} onZoom={frame.onZoom} onZoomReset={frame.onZoomReset} zeroBase />
        </div>
      ))}
    </>
  );
}

/** Dikkat çeken durumlar, düz cümleyle (durmuş havuz, dolan disk). */
export function HostNotes({ notes }: { notes: Array<{ text: string; tone: string }> }) {
  if (notes.length === 0) return null;
  return (
    <div data-testid="host-notes" className="my-2">
      {notes.map(n => <div key={n.text} className={n.tone === 'err' ? 'text-(--err)' : 'text-(--warn)'}>{n.text}</div>)}
    </div>
  );
}

const poolCols = (lang: Lang): ColumnDef<IISPool>[] => [
  { id: 'name', label: t('hoststack.col.pool', lang), sortValue: p => p.name, naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'state', label: t('hoststack.col.state', lang), sortValue: p => (p.state === 'stopped' ? 0 : 1), naturalDir: 'asc', width: 130,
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

function PoolTable({ pools }: { pools: IISPool[] }) {
  const lang = useLang();
  const columns = useMemo(() => poolCols(lang), [lang]);
  return (
    <div className="table-wrap">
      <DataTable<IISPool> storageKey="host-page-iis-pools" columns={columns} rows={pools} contentVisibility
        sort={{ initial: { id: 'state', dir: 'asc' } }} getRowKey={p => p.name} ariaLabel={t('hoststack.pools', lang)}
        state={{ kind: 'empty', message: t('hoststack.noNames', lang) }} renderCell={(p, c) => poolCell(p, c.id, lang)} />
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

function SiteTable({ sites }: { sites: IISSite[] }) {
  const lang = useLang();
  const columns = useMemo(() => siteCols(lang), [lang]);
  return (
    <div className="table-wrap">
      <DataTable<IISSite> storageKey="host-page-iis-sites" columns={columns} rows={sites} contentVisibility
        sort={{ initial: { id: 'req', dir: 'desc' } }} getRowKey={s => s.name} ariaLabel={t('hoststack.sites', lang)}
        state={{ kind: 'empty', message: t('hoststack.noNames', lang) }} renderCell={(s, c) => siteCell(s, c.id, lang)} />
    </div>
  );
}

export function HostIISSection({ iis, frame }: { iis: HostIIS; frame: ChartFrame }) {
  const lang = useLang();
  const network = useMemo(() => directionSeries(iis.network, lang), [iis.network, lang]);
  return (
    <div className="pod-sec" data-testid="host-iis">
      {/* i18n-exempt: ürün adı */}
      <SectionHead id="host-iis" title="IIS" meta={tf('hoststack.iis.meta', lang, { sites: iis.sites.length, pools: iis.pools.length })} />
      <div className="grid-2 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'iis-req', title: t('hoststack.chart.req', lang), series: iis.requests },
          { id: 'iis-conn', title: t('hoststack.chart.conn', lang), series: iis.connections },
          { id: 'iis-rejected', title: t('hoststack.chart.rejected', lang), series: iis.rejectedPerMin },
          { id: 'iis-net', title: t('hoststack.chart.net', lang), series: network, unit: 'bytes' },
        ]} />
      </div>
      <div className="field-hint">{t('hoststack.pools', lang)}</div>
      <PoolTable pools={iis.pools} />
      <div className="field-hint mt-3">{t('hoststack.sites', lang)}</div>
      <SiteTable sites={iis.sites} />
    </div>
  );
}

const diskCols = (lang: Lang): ColumnDef<HostDisk>[] => [
  { id: 'name', label: t('hoststack.col.disk', lang), sortValue: d => d.name, naturalDir: 'asc', flex: true, minWidth: 160 },
  { id: 'used', label: t('hoststack.col.used', lang), sortValue: d => d.usedPct, numeric: true, width: 110,
    tone: d => (d.usedPct >= 95 ? 'err' : d.usedPct >= DISK_WARN_PCT ? 'warn' : undefined) },
  { id: 'free', label: t('hoststack.col.free', lang), sortValue: d => d.freeBytes, numeric: true, width: 130 },
  { id: 'total', label: t('hoststack.col.total', lang), sortValue: d => d.totalBytes, numeric: true, width: 130 },
];

function diskCell(d: HostDisk, id: string, lang: Lang): ReactNode {
  switch (id) {
    case 'used': return percent(d.usedPct, lang, { from: 'pct' });
    case 'free': return bytes(d.freeBytes, lang);
    case 'total': return bytes(d.totalBytes, lang);
    default: return d.name;
  }
}

export function HostDiskTable({ disks }: { disks: HostDisk[] }) {
  const lang = useLang();
  const columns = useMemo(() => diskCols(lang), [lang]);
  if (disks.length === 0) return null;
  return (
    <div className="pod-sec">
      <SectionHead id="host-disks" title={t('hoststack.disks', lang)} />
      <div className="table-wrap">
        <DataTable<HostDisk> storageKey="host-page-disks" columns={columns} rows={disks}
          sort={{ initial: { id: 'used', dir: 'desc' } }} getRowKey={d => d.name} ariaLabel={t('hoststack.disks', lang)}
          state={{ kind: 'empty' }} renderCell={(d, c) => diskCell(d, c.id, lang)} />
      </div>
    </div>
  );
}

const eventCols = (lang: Lang): ColumnDef<LogRow>[] => [
  { id: 'time', label: t('hoststack.col.time', lang), sortValue: r => r.timestamp, width: 170 },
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
// da bu yüzden yalnız ayrı sunucu logları tablosundan okurken var.
function HostEvents({ host, scope, range, fromNs, toNs }: { host: string; scope: EventScope; range: TimeRange; fromNs: number; toNs: number }) {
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
  const shown = open && !q.isPending;
  const failed = shown && (q.isError || !!q.data?.degraded);
  const own = q.data?.source === 'server_logs';
  // Tablo pencerenin başını örtmüyor: o andan eski olaylar eksik olabilir (kararı sunucu verir).
  const completeFrom = own ? q.data?.completeFrom : undefined;
  const nextLimit = own && rows.length >= limit ? EVENT_STEPS.find(s => s > limit) : undefined;
  // Bu satırlar Loglar'da yok: ana depo ClickHouse ve pencere bütünüyle yeni tabloda.
  const notInLogs = own && q.data?.logsBackend === 'clickhouse' && !completeFrom;
  const notes = failed ? [t('hoststack.events.err', lang)] : !shown ? [] : [
    rows.length === 0 && t('hoststack.events.none', lang),
    // Yalnız ayrı tablo açıkken ve tabloda bu sunucunun hiç kaydı yokken; boş liste tek başına kanıt değil.
    rows.length === 0 && !!q.data?.neverSeen && t('hoststack.events.logsOn', lang),
    !!completeFrom && tf('hoststack.events.since', lang, { since: fmtDateTime(new Date(completeFrom)) }),
  ].filter(x => x !== false);
  return (
    <div className="mt-3">
      <div className="field-hint flex items-center gap-2">
        {t('hoststack.events', lang)}
        {!open && <Button size="sm" variant="secondary" onClick={() => setOpen(true)}>{t('hoststack.events.show', lang)}</Button>}
        {!notInLogs && <Link to={logsHref({ service: scope.service, q: scope.search, severity: SEVERITY_ERROR, window: range })} className="sec">{t('hoststack.events.all', lang)}</Link>}
      </div>
      {open && !shown && <Spinner />}
      {notes.length > 0 && <div className="pod-cap" data-testid="host-events-note">{notes.map(n => <div key={n}>{n}</div>)}</div>}
      {!failed && rows.length > 0 && <EventTable rows={rows} />}
      {!failed && nextLimit && <Button size="sm" variant="secondary" className="mt-2" onClick={() => setLimit(nextLimit)}>{t('hoststack.events.more', lang)}</Button>}
    </div>
  );
}

/** Windows sunucusu: gelen sayaçlar + olay günlüğü. Sayaçlar ajandan kapatılmış
 *  olabilir (windows yok); olay günlüğü yine gelir, bölüm kalır. */
export function HostWindowsSection({ host, scope, windows, range, fromNs, toNs, frame }: {
  host: string; scope: EventScope; windows: HostWindows | undefined; range: TimeRange; fromNs: number; toNs: number; frame: ChartFrame;
}) {
  const lang = useLang();
  const name = t('hostpage.series.host', lang);
  const queue = useMemo(() => namedSeries(windows?.processorQueue ?? [], name), [windows, name]);
  const page = useMemo(() => namedSeries(windows?.pageFilePct ?? [], name), [windows, name]);
  const committed = useMemo(() => namedSeries(windows?.committedBytes ?? [], name), [windows, name]);
  return (
    <div className="pod-sec" data-testid="host-windows">
      {/* i18n-exempt: ürün adı */}
      <SectionHead id="host-windows" title="Windows" />
      <div className="grid-2 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'win-queue', title: t('hoststack.chart.procQueue', lang), series: queue },
          { id: 'win-committed', title: t('hoststack.chart.committed', lang), series: committed, unit: 'bytes' },
          { id: 'win-page', title: t('hoststack.chart.pageFile', lang), series: page, unit: 'percent' },
        ]} />
      </div>
      <HostEvents host={host} scope={scope} range={range} fromNs={fromNs} toNs={toNs} />
    </div>
  );
}
