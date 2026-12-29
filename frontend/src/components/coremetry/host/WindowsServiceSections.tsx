// WindowsServiceSections — Windows sunucusundaki servisin Metrics sekmesine özgü parçalar: sunucu
// seçici, IIS + uygulama havuzu, sunucu grafikleri (docs/frontend/mockups/windows-servis-metrikleri.html).
// Veriyi çağıran okur ya da sunucu bölümü ekrana gelince /api/hosts/detail ile kendisi.
import { useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import { count } from '@/lib/format/number';
import { tsCompact } from '@/lib/format/time';
import { Spinner } from '@/components/Spinner';
import { LazyMount } from '@/components/LazyMount';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { SelectField } from '@/components/coremetry/Field';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { Stat } from '@/features/dependencies/panels/shared';
import { hasData } from '@/pages/host/serverPage';
import { serverCharts, SERVERS_READ_MAX, worstPool, type ServerRead, type ServiceIIS } from '@/pages/service/windowsMetrics';
import type { HostStack, TimeRange } from '@/lib/types';
import { HostChartCards, type ChartFrame } from './HostPageParts';

const ALL = '*'; // sunucu adı olamaz; '' seçenek değeri olarak seçilemiyor

/** Hepsi | sunucu; beşten çok sunucuda açılır liste. '' = Hepsi. */
export function ServerFilter({ hosts, value, onChange }: { hosts: readonly string[]; value: string; onChange: (host: string) => void }) {
  const lang = useLang();
  const all = t('svcwin.all', lang);
  if (hosts.length > SERVERS_READ_MAX) {
    return (
      <div data-testid="svcwin-servers">
        <SelectField className="mb-3 max-w-80" label={t('svc.server.choose', lang)} value={value} onChange={e => onChange(e.target.value)}
          hint={value ? undefined : tf('svcwin.capped', lang, { n: count(SERVERS_READ_MAX, lang), total: count(hosts.length, lang) })}>
          <option value="">{all}</option>
          {hosts.map(h => <option key={h} value={h}>{h}</option>)}
        </SelectField>
      </div>
    );
  }
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2" data-testid="svcwin-servers">
      <span className="field-hint">{t('svc.server.choose', lang)}</span>
      <SegmentedControl aria-label={t('svc.server.choose', lang)} value={value || ALL} className="h-auto flex-wrap"
        options={[{ value: ALL, label: all }, ...hosts.map(h => ({ value: h, label: h }))]}
        onChange={v => onChange(v === ALL ? '' : v)} />
    </div>
  );
}

/** Bölüm altı tek satır söz. */
export function SectionNote({ children }: { children: string }) {
  return <div className="pod-cap" data-testid="svcwin-note">{children}</div>;
}

/** Bu servisin havuzu ve sitesi. `iis` undefined = okunuyor. */
export function ServiceIISSection({ iis, frame, clipped }: { iis: ServiceIIS | undefined; frame: ChartFrame; clipped: boolean }) {
  const lang = useLang();
  const pool = iis && worstPool(iis.pools);
  const hosts = new Set(iis?.pools.map(p => p.host)).size;
  const tiles = !iis ? [] : [
    pool && { id: 'pool', label: t('svcwin.pool', lang), value: t(`hoststack.pool.${pool.state}`, lang),
      sub: !pool.same ? pool.hosts.join(', ') : hosts > 1 ? tf('svcwin.poolAll', lang, { n: count(hosts, lang) }) : iis.pools[0].pool.name,
      tone: pool.state === 'stopped' ? 'err' as const : undefined },
    iis.connectionsNow != null && { id: 'conn', label: t('hoststack.col.conn', lang), value: count(iis.connectionsNow, lang), sub: t('svcwin.last', lang) },
    iis.queue != null && { id: 'queue', label: t('svcwin.queue', lang), value: count(iis.queue, lang),
      sub: iis.queuePeak ? tf('svcwin.queuePeak', lang, { n: count(iis.queuePeak.value, lang), at: tsCompact(iis.queuePeak.time) }) : t('svcwin.last', lang) },
    iis.rejectedTotal != null && { id: 'rejected', label: t('hostsrv.tile.rejected', lang), value: count(iis.rejectedTotal, lang),
      sub: t(clipped ? 'svcwin.last6h' : 'svcwin.inRange', lang), tone: iis.rejectedTotal >= 1 ? 'err' as const : undefined },
  ].filter(x => !!x);
  return (
    <section className="trio-card" data-testid="svcwin-iis">
      <SectionHead id="svc-iis" title={t('svcwin.iis', lang)} />
      {!iis && <Spinner />}
      {tiles.length > 0 && (
        <div className="flex flex-wrap items-stretch gap-3" data-testid="svcwin-iis-tiles">
          {tiles.map(x => <Stat key={x.id} label={x.label} value={x.value} sub={x.sub} tone={x.tone} />)}
        </div>
      )}
      {iis && (hasData(iis.connections) || hasData(iis.waiting) || hasData(iis.rejected)) && (
        <div className={hasData(iis.waiting) ? 'ov-grid ov-charts-3 mt-3' : 'grid-2 mt-3'}>
          <HostChartCards frame={frame} items={[
            { id: 'svcwin-conn', title: t('hoststack.col.conn', lang), series: iis.connections },
            { id: 'svcwin-queue', title: t('svcwin.queue', lang), series: iis.waiting },
            { id: 'svcwin-rejected', title: t('svcwin.rejectedChart', lang), series: iis.rejected },
          ]} />
        </div>
      )}
      {!!iis?.unread.length && <SectionNote>{tf('svcwin.iisUnread', lang, { hosts: iis.unread.join(', ') })}</SectionNote>}
      {clipped && <SectionNote>{t('svcwin.clipped', lang)}</SectionNote>}
    </section>
  );
}

/** Sunucuların CPU / bellek / disk grafikleri; CPU ve bellek bölüm ekrana gelince okunur. */
export function ServiceServersSection({ stacks, frame, range, windowNs, clipped }: {
  stacks: ServerRead<HostStack>[]; frame: ChartFrame; range: TimeRange; windowNs: { from: number; to: number }; clipped: boolean;
}) {
  const lang = useLang();
  return (
    <section className="trio-card" data-testid="svcwin-host">
      <SectionHead id="svc-host" title={t('hostsrv.sec.server', lang)} meta={stacks.map(({ host }, i) => (
        <span key={host}>{i > 0 && ' · '}
          <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${host}`, name: host, clusterId: '(host)' }, opts: { range } }} className="mono">{host}</EntityLink>
        </span>
      ))} />
      <LazyMount minHeight={230}><ServerCharts stacks={stacks} frame={frame} windowNs={windowNs} /></LazyMount>
      {clipped && <SectionNote>{t('svcwin.clipped', lang)}</SectionNote>}
    </section>
  );
}

function ServerCharts({ stacks, frame, windowNs: { from, to } }: { stacks: ServerRead<HostStack>[]; frame: ChartFrame; windowNs: { from: number; to: number } }) {
  const lang = useLang();
  const details = useQueries({
    queries: stacks.map(({ host }) => ({ queryKey: ['host-detail', host, from, to], queryFn: () => api.hostDetail(host, from, to), staleTime: 60_000, retry: 1 })),
    combine: qs => qs.map(q => (q.isError ? null : q.data)),
  });
  const c = useMemo(() => serverCharts(stacks, details.map((data, i) => ({ host: stacks[i]?.host ?? '', data })), t('hostpage.series.proc', lang)), [stacks, details, lang]);
  const pending = details.some(d => d === undefined) || stacks.some(s => s.data === undefined);
  const drawn = [c.cpu, c.memory, c.disk].filter(hasData).length;
  return (
    <>
      {drawn > 0 && (
        <div className={drawn > 2 ? 'ov-grid ov-charts-3' : 'grid-2'}>
          <HostChartCards frame={frame} items={[
            { id: 'svcwin-cpu', title: t('hostpage.trend.cpu', lang), series: c.cpu, unit: 'percent' },
            { id: 'svcwin-mem', title: c.totalMem == null ? t('hostpage.trend.mem', lang) : tf('hostsrv.memTotalOnly', lang, { total: bytes(c.totalMem, lang) }), series: c.memory, unit: 'bytes' },
            { id: 'svcwin-disk', title: t(stacks.length > 1 ? 'svcwin.diskFullest' : 'hostsrv.chart.diskUsed', lang), series: c.disk, unit: 'percent' },
          ]} />
        </div>
      )}
      {pending ? drawn === 0 && <Spinner /> : <>
        {c.unread.length > 0 && <SectionNote>{tf('svcwin.hostUnread', lang, { hosts: c.unread.join(', ') })}</SectionNote>}
        {c.silent.length > 0 && <SectionNote>{tf('svcwin.hostSilent', lang, { hosts: c.silent.join(', ') })}</SectionNote>}
      </>}
    </>
  );
}
