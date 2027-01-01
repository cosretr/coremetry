// HostServerView — bir sunucunun sayfası, operatörün onayladığı sırayla
// (2026-12-25, docs/frontend/mockups/hostlar-sayfasi.html): ilk cümle, açık
// problem satırı, karolar, sunucunun CPU / bellek / disk grafikleri, diskler, IIS, servisler
// (grafikler karoların hemen altında: operatör 2026-12-29),
// ayrıntı grafikleri (açık gelir, operatör 2026-12-28), sonra kapalı bölümler. Verisi gelmeyen bölüm çizilmez, en altta adıyla yazılır.
// İki yerde aynı gövde: host sayfası (/entity?id=host:<ad>) ve servis sayfasının
// "Sunucu" sekmesi (`embedded`). Aralık ve yakınlaştırma çağıran sayfanındır.
// Linux sunucusu (system.*) da aynı gövdeyi kullanır; IIS / Windows bölümü yoktur.
import { useMemo } from 'react';
import { Link, useLocation } from 'react-router';
import { navHref } from '@/lib/navHref';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { fmtDateTime } from '@/lib/utils';
import { useEntity } from '@/lib/queries';
import { useServiceRuntime } from '@/lib/queries/services';
import { entityLiveness } from '@/lib/entityHref';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { decimal, count } from '@/lib/format/number';
import { agoTime } from '@/lib/format/time';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { Spinner, Empty } from '@/components/Spinner';
import { Stat } from '@/features/dependencies/panels/shared';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef,
} from '@/components/ui/DataTable';
import { KeyValue } from '@/components/coremetry/KeyValue';
import type { HostDetail, HostService, HostStack, TimeRange } from '@/lib/types';
import { directionSeries, eventScope } from '@/pages/host/hostStackView';
import { attentionNotes, isStale, usageTone } from '@/pages/host/hostAttention';
import { currentSum, failedParts, hasData, joinAnd, missingParts, serverSentence } from '@/pages/host/serverPage';
import {
  hostTrendSeries, seriesList, hostState, hostLastSeenMs, hostServiceItems, hostHasData, lastMetricBucket, staleProcess,
  type HostServiceItem, type HostState,
} from '@/pages/host/hostPage';
import { ClosedSection, HostChartCards, ProblemLine, SentenceLine, type ChartFrame } from './HostPageParts';
import { useOpenProblems } from './openProblems';
import { HostServicesSection } from './HostServicesSection';
import { HostDiskTable, HostEventsSection, HostIISMore, HostIISSection, HostWindowsSection } from './HostStackSections';
import { QueryError, QueryErrorInline } from '@/components/QueryError';
import { isUnread, unreadParts } from '@/lib/unreadParts';

const svcCols = (lang: Lang, toNs: number): ColumnDef<HostServiceItem>[] => [
  { id: 'service', label: t('hostpage.col.service', lang), sortValue: s => s.service, naturalDir: 'asc', flex: true, minWidth: 180 },
  { id: 'cpu', label: t('hostpage.col.procCpu', lang), sortValue: s => (staleProcess(s, toNs) ? -1 : s.cpuPct ?? -1), numeric: true, width: 180 },
  { id: 'mem', label: t('hostpage.col.procMem', lang), sortValue: s => (staleProcess(s, toNs) ? -1 : s.memBytes ?? -1), numeric: true, width: 180 },
];

const STATE_CLS: Record<HostState, string> = {
  up: 'b-gray', stale: 'b-warn', gone: 'b-err', unknown: 'b-gray',
};
const STATE_WORD: Record<HostState, string> = {
  up: 'hosts.st.up0', stale: 'hosts.st.silent0', gone: 'hostpage.state.gone', unknown: 'hostpage.state.unknown',
};
const DASH = '—'; // i18n-exempt: boş değer işareti

export interface HostServerViewProps {
  name: string;
  /** Varlık geçmişi anı (unix ns, /entity ?at=); yoksa şimdi. */
  at?: number;
  range: TimeRange;
  windowNs: { from: number; to: number };
  onZoom: (fromSec: number, toSec: number) => void;
  onZoomReset: () => void;
  /** Servis sayfasının sekmesinde: kırıntı yok, ad host sayfasına bağlanır. */
  embedded?: boolean;
  /** "Bu ad bir pod" sözünü saran sayfa söyledi (pages/pod/PodUnplacedHost): burada yinelenmez. */
  podSaid?: boolean;
}

export function HostServerView({ name, at, range, windowNs, onZoom, onZoomReset, embedded, podSaid }: HostServerViewProps) {
  const lang = useLang();
  const { search } = useLocation();
  const { from, to } = windowNs;
  const entQ = useEntity(`host:${name}`, at || undefined, !!name);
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
  // Windows servisleri: yalnız Windows sunucusunda, kendi isteğiyle.
  const windows = !!stackQ.data?.kind;
  const wsvcQ = useQuery({
    queryKey: ['host-win-services', name, from, to],
    queryFn: () => api.hostServices(name, from, to),
    staleTime: 60_000,
    enabled: !!name && windows,
  });
  const detail: HostDetail | null | undefined = detailQ.isPending ? undefined : detailQ.isError ? null : detailQ.data;
  const ent = entQ.data;
  const services = useMemo(() => hostServiceItems(ent?.services, detail?.services), [ent, detail]);

  if (entQ.isPending || detailQ.isPending) return <Spinner />;
  // Sekmede sunucu zaten biliniyor (eşlemeden geldi): dar pencerede de gövde çizilir.
  const unread = unreadParts([[t('unread.hostInfo', lang), entQ]], lang);
  // Okuma düştüyse "böyle bir sunucu yok" denmez.
  if (!embedded && !ent && !hostHasData(detail) && (detailQ.isError || isUnread(entQ))) {
    return <QueryError error={detailQ.error ?? entQ.error} data onRetry={() => { void detailQ.refetch(); void entQ.refetch(); }} />;
  }
  if (!embedded && !ent && !hostHasData(detail)) {
    return (
      <Empty icon="—" title={t('hostpage.notFound', lang)}>
        <span className="mono">{name}</span>
        <div className="mt-2"><Link to={navHref('/hosts', search)}>{t('hostpage.backToList', lang)}</Link></div>
      </Empty>
    );
  }
  return (<>
    {unread && <QueryErrorInline {...unread} />}
    <HostBody name={name} detail={detail} stack={stackQ.data} stackFailed={stackQ.isError}
      winServices={wsvcQ.data} winServicesState={!windows ? 'none' : wsvcQ.isPending ? 'reading' : wsvcQ.isError ? 'failed' : 'read'} fromNs={from} ent={ent}
      services={services} range={range} toNs={to} onZoom={onZoom} onZoomReset={onZoomReset} embedded={embedded} podSaid={podSaid} />
  </>);
}

function HostBody({ name, detail, stack, stackFailed, winServices, winServicesState, fromNs, ent, services, range, toNs, onZoom, onZoomReset, embedded, podSaid }: {
  name: string;
  detail: HostDetail | null | undefined;
  stack: HostStack | undefined;
  stackFailed: boolean;
  winServices: HostService[] | undefined;
  winServicesState: 'none' | 'reading' | 'failed' | 'read';
  fromNs: number;
  ent: ReturnType<typeof useEntity>['data'];
  services: HostServiceItem[];
  range: TimeRange;
  toNs: number;
  onZoom: (fromSec: number, toSec: number) => void;
  onZoomReset: () => void;
  embedded?: boolean;
  podSaid?: boolean;
}) {
  const lang = useLang();
  const { search } = useLocation();
  const trend = useMemo(() => detail?.trend ?? [], [detail]);
  const sys = detail?.trendSource === 'system';
  const state = hostState(trend, toNs, ent ? entityLiveness(ent.entity) : undefined);
  const lastSeen = hostLastSeenMs(trend, ent?.entity.lastSeen);
  const lastBucket = lastMetricBucket(trend);
  // Sunucunun kendi ölçümü ile süreçlerinki ayrı kesilir: ajan durunca süreç noktası
  // gelmeye devam eder, sunucunun eski yüzdesi "şimdi" sayılmaz.
  const metricMs = (sec: number | null | undefined) => (sec == null ? undefined : (sec + 60) * 1000);
  const processMs = metricMs(lastBucket);
  const lastMetricMs = (sys ? metricMs(detail?.now?.lastSeen) : undefined) ?? processMs;
  const hostStale = lastMetricMs != null && isStale(lastMetricMs, toNs / 1e6);
  // OS — host üstündeki ilk servisin runtime parmak izi (os.type); servis
  // ilişkisi entity modelinden geldiği için ad eşleştirmesi değil.
  const rtQ = useServiceRuntime(services[0]?.service ?? '');
  const osType = rtQ.data?.os;
  // Pod'da işletim sistemi yazılmaz: node'un ya da imajın adıdır, pod'un değil.
  const os = stack?.pod ? undefined : stack?.osText || osType;
  // Ajanın kendi kaydından; ajan Coremetry'ye kayıtlı değilse hiç yazılmaz.
  const agent = stack?.pod ? undefined : stack?.agentVersion;
  const role = stack?.pod ? 'pod' : stack?.kind || (osType === 'linux' ? 'linux' : 'host');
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
  // CPU verisi olmayan sunucuda da disk / ağ grafiği seçili aralığı çizer.
  const xRange = useMemo(() => ({ from: trend.length ? trend[0].bucket : fromNs / 1e9, to: toNs / 1e9 }), [trend, fromNs, toNs]);
  const frame: ChartFrame = { xRange, syncKey: `entity-host:${name}`, onZoom, onZoomReset };
  const diskIO = useMemo(() => directionSeries(stack?.diskIO ?? [], lang), [stack, lang]);
  const network = useMemo(() => directionSeries(stack?.network ?? [], lang), [stack, lang]);
  const iis = stack?.iis;
  const totalMem = detail?.now?.memTotalBytes;
  const hasTrend = cpuSeries.length > 0 || memSeries.length > 0;
  const hasIO = hasData(diskIO) || hasData(network);
  const diskUsed = stack?.diskUsed ?? [];
  // Toplam çizgisi ekseni kendine açar: kullanım toplamın yarısından azsa eğri tabana
  // yapışır (128 GiB'lik sunucuda 16 GiB). O zaman toplam başlığa yazılır.
  const memLine = totalMem != null && memSeries.some(x => x.points.some(p => p.value >= totalMem / 2));
  const usedMem = hostStale ? undefined : detail?.now?.memBytes;
  const memTitle = totalMem == null || memLine ? t('hostpage.trend.mem', lang)
    : usedMem == null ? tf('hostsrv.memTotalOnly', lang, { total: bytes(totalMem, lang) })
      : tf('hostsrv.memOf', lang, { used: bytes(usedMem, lang), total: bytes(totalMem, lang) });

  const settled = (!!stack || stackFailed) && winServicesState !== 'reading';
  const sentence = settled ? serverSentence({
    stack, services: winServices, now: detail?.now, detailFailed: detail === null, hostLevel: sys, hasProcess: !sys && hasTrend, lastMetricMs, toMs: toNs / 1e6,
    processLive: processMs != null && !isStale(processMs, toNs / 1e6),
  }, lang) : null;
  const notes = attentionNotes({ pools: iis?.pools, disks: stack?.disks, nowMs: toNs / 1e6 });
  const problemNote = notes[0]?.kind === 'pool_stopped' ? t('hostsrv.prob.poolNote', lang) : notes[0]?.kind === 'disk_full' ? t('hostsrv.prob.diskNote', lang) : undefined;
  const problems = useOpenProblems();
  const own = stack?.service;
  const problemServices = useMemo(() => [...new Set([...services.map(s => s.service), ...(own ? [own] : [])])], [services, own]);
  const shared = (stack?.pod?.matches ?? 0) > 1;
  const pods = useMemo(() => [{ name, services: problemServices, shared }], [name, problemServices, shared]);

  const cols = useMemo(() => svcCols(lang, toNs), [lang, toNs]);
  const svcDt = useDataTable<HostServiceItem>({
    storageKey: 'host-page-services', columns: cols, rows: services,
    initialSort: { id: 'cpu', dir: 'desc' },
  });
  const sources = [ent?.entity.source, sys ? 'system.*' : detail?.trendSource === 'process' ? 'process.*' : '']
    .filter(Boolean).join(' · ');
  const lastSeenAt = lastSeen != null ? fmtDateTime(new Date(lastSeen)) : undefined;
  const podRef = stack?.pod?.ref;

  return (
    <div data-testid="host-page">
      {!embedded && <Link to={navHref('/hosts', search)} className="sec">{t('hostpage.backToList', lang)}</Link>}
      <div className="flex flex-wrap items-baseline gap-2">
        <h2 className="mono" title={ent?.entity.id ?? `host:${name}`}>
          {embedded
            ? <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${name}`, name, clusterId: '(host)' }, opts: { range } }} className="mono">{name}</EntityLink>
            : name}
        </h2>
        <span data-testid="host-kind">{t(`hostsrv.kind.${role}`, lang)}</span>
        <span className={`badge ${STATE_CLS[state]}`} data-testid="host-state">{t(STATE_WORD[state], lang)}</span>
      </div>
      <div className="pod-cap">
        {/* i18n-exempt: OTel öznitelik adı (os.type) */}
        {os && <><span title="os.type">{os}</span>{' · '}</>}
        {agent && <><span data-testid="host-agent">{tf('hostsrv.agent', lang, { v: agent })}</span>{' · '}</>}
        {/* i18n-exempt: OTel öznitelik adı (cloud.availability_zone) */}
        {detail?.zone && <><span title="cloud.availability_zone">{tf('hostsrv.zone', lang, { zone: detail.zone })}</span>{' · '}</>}
        <span title={lastSeenAt}>{lastSeen != null ? tf('hostsrv.lastData', lang, { ago: agoTime(lastSeen * 1e6, lang) }) : t('hostpage.neverSeen', lang)}</span>
      </div>

      {stack?.pod && !podSaid && (
        <div className="pod-cap" data-testid="host-pod">
          {podRef ? (
            <EntityLink to={{ kind: 'record', rec: { type: 'pod', id: `pod:${podRef.clusterId}/${podRef.namespace}/${podRef.name}`, name: podRef.name, namespace: podRef.namespace, clusterId: podRef.clusterId }, opts: { range, clusterName: podRef.cluster } }} className="sec">
              {tf('hostsrv.pod.open', lang, { pod: `${podRef.cluster} / ${podRef.namespace} / ${podRef.name}` })}
            </EntityLink>
          ) : stack.pod.matches > 1 ? tf('hostsrv.pod.many', lang, { n: stack.pod.matches }) : t('hostsrv.pod.unknown', lang)}
        </div>
      )}
      <SentenceLine sentence={sentence} />
      <ProblemLine problems={problems} pods={pods} services={problemServices} known={problemServices.length > 0} note={problemNote}
        noneText={t('hostsrv.prob.none', lang)} unknownText={t('hostsrv.prob.noService', lang)} />

      <ServerTiles detail={detail} stack={stack} toNs={toNs} stale={hostStale ? lastMetricMs : undefined} />

      {(hasTrend || hasData(diskUsed) || detail === null || !hasIO) && (
        <div className="pod-sec">
          <SectionHead id="host-trend" title={t('hostsrv.sec.server', lang)}
            meta={!hasTrend ? undefined : sys ? tf('hostsrv.sec.serverMeta', lang, { proc: procLbl }) : t('hostsrv.sec.procMeta', lang)} />
          {detail === null && <Empty icon="!" title={t('hostpage.loadErr', lang)} compact />}
          {detail !== null && !hasTrend && !hasIO && (
            <div className="pod-cap" data-testid="host-no-metrics">{t(hasData(iis?.requests ?? []) || stack?.disks.length ? 'hostsrv.noCpuMem' : 'hostpage.trend.empty', lang)}</div>
          )}
          {(hasTrend || hasData(diskUsed)) && (
            <div className={hasTrend && hasData(diskUsed) ? 'ov-grid ov-charts-3 ov-mb' : 'grid-2 ov-mb'}>
              <HostChartCards frame={frame} items={[
                { id: 'cpu', title: t('hostpage.trend.cpu', lang), series: cpuSeries, unit: 'percent' },
                { id: 'mem', title: memTitle, series: memSeries, unit: 'bytes',
                  line: memLine ? { value: totalMem, label: tf('hostsrv.memTotalLine', lang, { total: bytes(totalMem, lang) }) } : undefined },
                { id: 'disk-used', title: t('hostsrv.chart.diskUsed', lang), series: diskUsed, unit: 'percent' },
              ]} />
            </div>
          )}
        </div>
      )}

      {stack && <HostDiskTable disks={stack.disks} />}

      {iis && <HostIISSection iis={iis} frame={frame} connections={currentSum(iis.connections, toNs)} services={problemServices} range={range} />}
      <HostServicesSection services={winServices} failed={winServicesState === 'failed'} />

      <div className="pod-sec">
        <SectionHead id="host-services" title={t('hostsrv.svc.title', lang)} meta={tf('hostsrv.svc.sub', lang, { n: services.length })} />
        <div className="table-wrap">
          <table {...svcDt.tableProps} aria-label={t('hostsrv.svc.title', lang)}>
            <DataTableColgroup dt={svcDt} />
            <DataTableHead dt={svcDt} />
            <tbody>
              {svcDt.sortedRows.length === 0 ? (
                <DataTableState dt={svcDt} kind="empty" message={t('hostsrv.svc.empty', lang)} />
              ) : svcDt.sortedRows.map(s => {
                const old = staleProcess(s, toNs) && s.lastSeenMs != null
                  ? { text: tf('hostsrv.old', lang, { ago: agoTime(s.lastSeenMs * 1e6, lang) }), title: fmtDateTime(new Date(s.lastSeenMs)) } : null;
                return (
                  <tr key={s.service}>
                    <td>
                      <EntityLink to={{ kind: 'service', name: s.service, opts: { range } }} className="mono">{s.service}</EntityLink>
                    </td>
                    <td className={s.cpuPct == null || old ? 'num cell-faint' : 'num'} title={old?.title}>{s.cpuPct != null && old ? old.text : percent(s.cpuPct, lang, { from: 'pct' })}</td>
                    <td className={s.memBytes == null || old ? 'num cell-faint' : 'num'} title={old?.title}>{s.memBytes != null && old ? old.text : bytes(s.memBytes, lang)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>

      {stack?.kind && <HostEventsSection host={name} scope={eventScope(name, stack.service)} range={range} fromNs={fromNs} toNs={toNs} />}
      {iis && <HostIISMore iis={iis} frame={frame} />}
      {hasIO && (
        <ClosedSection id="host-io" title={t('hostsrv.io', lang)} summary={t('hostsrv.io.sum', lang)} defaultOpen>
          <div className="grid-2 ov-mb">
            <HostChartCards frame={frame} items={[
              { id: 'disk', title: t('hoststack.chart.disk', lang), series: diskIO, unit: 'bytes' },
              { id: 'net', title: t('hoststack.chart.hostNet', lang), series: network, unit: 'bytes' },
            ]} />
          </div>
        </ClosedSection>
      )}
      {stack?.windows && <HostWindowsSection windows={stack.windows} frame={frame} />}
      <ClosedSection id="host-tech" title={t('hostsrv.tech', lang)} summary={t('hostsrv.tech.sum', lang)}>
        <KeyValue items={[
          { k: t('hostsrv.tech.id', lang), v: ent?.entity.id ?? `host:${name}`, mono: true },
          { k: t('hostsrv.tech.os', lang), v: os },
          { k: t('hostsrv.tech.agent', lang), v: agent },
          { k: t('hostsrv.tech.zone', lang), v: detail?.zone },
          { k: t('hostsrv.tech.service', lang), v: stack?.service },
          { k: t('hostsrv.tech.lastSeen', lang), v: lastSeenAt },
          { k: t('hostsrv.tech.source', lang), v: sources },
        ]} />
      </ClosedSection>

      {failedParts(stack, lang, detail).length > 0 && (
        <div className="pod-cap" data-testid="host-failed">{tf('hostsrv.failed', lang, { names: joinAnd(failedParts(stack, lang, detail), lang) })}</div>
      )}
      {stack && !stack.pod && <div className="pod-cap" data-testid="host-missing">{tf('hostsrv.missing', lang, { names: missingParts(stack, { hostLevel: sys }, lang).join(', ') })}</div>}
    </div>
  );
}

/** Karolar: her sayı paydasıyla. Ölçülmeyen karo çizilmez; ölçülüp eskiyen "—" ve son veri zamanıyla. */
function ServerTiles({ detail, stack, toNs, stale }: { detail: HostDetail | null | undefined; stack: HostStack | undefined; toNs: number; stale: number | undefined }) {
  const lang = useLang();
  const now = detail?.now;
  const iis = stack?.iis;
  const old = stale == null ? undefined : tf('hostsrv.tile.old', lang, { ago: agoTime(stale * 1e6, lang) });
  const pct = (v: number) => percent(v, lang, { from: 'pct', digits: 0 });
  const rejected = iis ? currentSum(iis.rejectedPerMin, toNs) : null;
  const requests = iis ? currentSum(iis.requests, toNs) : null;
  const disk = stack?.disks.reduce<HostStack['disks'][number] | undefined>((a, d) => (!a || d.usedPct > a.usedPct ? d : a), undefined);
  const tiles = [
    rejected != null && { id: 'rejected', label: t('hostsrv.tile.rejected', lang), value: tf('hostsrv.perMin', lang, { v: decimal(rejected, lang) }), sub: t('hostsrv.tile.rejectedSub', lang), tone: rejected >= 1 ? 'err' as const : undefined },
    requests != null && { id: 'req', label: t('hostsrv.tile.req', lang), value: tf('hostsrv.perSec', lang, { v: decimal(requests, lang) }), sub: tf('hostsrv.tile.reqSub', lang, { n: count(iis?.sites.length ?? 0, lang) }) },
    now?.cpuPct != null && { id: 'cpu', label: t('hosts.now.cpu', lang), value: old ? DASH : pct(now.cpuPct), sub: old ?? t('hostsrv.tile.cpuSub', lang), tone: old ? undefined : usageTone(now.cpuPct) },
    (now?.memPct != null || now?.memBytes != null) && {
      id: 'mem', label: t('hostsrv.tile.mem', lang),
      value: old ? DASH : now.memPct != null ? pct(now.memPct) : bytes(now.memBytes, lang),
      sub: old ?? (now.memBytes == null ? t('hostsrv.tile.cpuSub', lang)
        : now.memTotalBytes != null ? tf('hostsrv.tile.memSub', lang, { total: bytes(now.memTotalBytes, lang), used: bytes(now.memBytes, lang) })
          : tf('hostsrv.tile.memNoTotal', lang, { used: bytes(now.memBytes, lang) })),
      tone: old || now.memPct == null ? undefined : usageTone(now.memPct),
    },
    disk && { id: 'disk', label: t('hostsrv.tile.disk', lang), value: old ? DASH : pct(disk.usedPct), sub: old ?? tf('hostsrv.tile.diskSub', lang, { disk: disk.name, free: bytes(disk.freeBytes, lang) }), tone: !old && attentionNotes({ disks: [disk], nowMs: 0 }).length ? 'warn' as const : undefined },
  ].filter(x => !!x);
  if (tiles.length === 0) return null;
  // Reddedilen istek yalnız gerçekten varken başa geçer.
  const ordered = rejected != null && rejected < 1 ? [...tiles.filter(x => x.id !== 'rejected'), ...tiles.filter(x => x.id === 'rejected')] : tiles;
  return (
    <div className="flex flex-wrap items-stretch gap-3" id="host-now" data-testid="host-tiles">
      {ordered.map(x => <Stat key={x.id} label={x.label} value={x.value} sub={x.sub} tone={x.tone} />)}
    </div>
  );
}
