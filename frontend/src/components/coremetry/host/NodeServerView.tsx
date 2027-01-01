// NodeServerView — node sayfasının üst yarısı (operatör onayı 2026-12-25;
// docs/frontend/mockups/hostlar-sayfasi.html, plan dilim 5): ilk cümle, açık
// problem satırı, karolar, node'u en çok kullanan pod'lar, kaynak kullanımı.
// Servis, pod × servis ve gecikme EntityDetail'da kalır; NodeDetails en alttaki
// kapalı bölümlerdir. Hiçbir okuma cluster büyüklüğüyle artmaz: node satırı
// listeyle aynı uçtan, gerisi tek node'un sorgusu.
import { useMemo, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useQuery } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { t, tf, useLang, type Lang } from '@/lib/i18n';
import { bytes } from '@/lib/format/bytes';
import { count, decimal } from '@/lib/format/number';
import { percent } from '@/lib/format/percent';
import { agoTime } from '@/lib/format/time';
import { fmtDateTime } from '@/lib/utils';
import { encodeRange } from '@/lib/urlState';
import { clampThanosWindow, THANOS_MAX_WINDOW_LABEL } from '@/lib/thanosWindow';
import type { ClusterNamedSeries, ClusterNodeRow, EntityRecord, EntityServicesResponse, NodePodUsage, TimeRange } from '@/lib/types';
import { namedSeriesToSeries } from '@/pages/clusters/trendSeries';
import { attentionNotes, isHigh, problemsAt, ROOT_DISK, usageTone } from '@/pages/host/hostAttention';
import { pressureWord, problemText } from '@/pages/host/hostAttentionText';
import { nodeMissing, nodeSentence, podServices, rootDiskPct } from '@/pages/host/nodePage';
import { hasData } from '@/pages/host/serverPage';
import { Stat } from '@/features/dependencies/panels/shared';
import { Spinner, Empty } from '@/components/Spinner';
import { DataTable, type ColumnDef } from '@/components/coremetry/DataTable';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { HelpTip } from '@/components/coremetry/HelpTip';
import { KeyValue } from '@/components/coremetry/KeyValue';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { ClosedSection, HostChartCards, ProblemLine, SentenceLine, type ChartFrame } from './HostPageParts';
import type { OpenProblems } from './openProblems';

export interface NodeViewProps {
  entity: EntityRecord;
  clusterName: string;
  gone: boolean;
  range: TimeRange;
  from: number;
  to: number;
  svc?: EntityServicesResponse;
  svcFailed: boolean;
  problems: OpenProblems;
  onZoom?: (fromSec: number, toSec: number) => void;
  onZoomReset?: () => void;
}

/** node-exporter instance host'u: kube_node_info internal_ip. Relabel'lı kurulumda node adıdır; istekler ikisini de taşır. */
const nodeInstance = (entity: EntityRecord): string => entity.labels?.internal_ip || entity.name;

/** Node satırı + kök disk; üst yarı ve kapalı bölümler aynı sorguyu paylaşır. */
function useNodeState(entity: EntityRecord, clusterName: string, from: number, to: number) {
  const { cFrom, cTo, clamped } = useMemo(() => clampThanosWindow(from, to), [from, to]);
  const instance = nodeInstance(entity);
  const nodesQ = useQuery({
    queryKey: ['cluster-nodes', clusterName],
    queryFn: () => api.clusterNodes(clusterName),
    staleTime: 60_000, enabled: !!clusterName,
  });
  const diskQ = useQuery({
    queryKey: ['entity-node-disk', clusterName, instance, cFrom, cTo],
    queryFn: ({ signal }) => api.nodeDisk(clusterName, instance, entity.name, cFrom, cTo, signal),
    staleTime: 60_000, enabled: !!clusterName,
  });
  return { cFrom, cTo, clamped, instance, nodesQ, diskQ, row: nodesQ.data?.nodes?.find(n => n.node === entity.name) };
}

export function NodeServerView({ entity, clusterName, gone, range, from, to, svc, svcFailed, problems, onZoom, onZoomReset }: NodeViewProps) {
  const lang = useLang();
  const { cFrom, cTo, clamped, instance, nodesQ, diskQ, row } = useNodeState(entity, clusterName, from, to);
  const trend = (metric: 'cpu' | 'mem') => ({
    queryKey: ['entity-node-trend', clusterName, metric, instance, cFrom, cTo],
    queryFn: () => api.clusterResourceTrend(clusterName, metric, true, cFrom, cTo, instance, entity.name),
    staleTime: 60_000, enabled: !!clusterName,
  });
  const cpuQ = useQuery(trend('cpu'));
  const memQ = useQuery(trend('mem'));
  const topQ = useQuery({
    queryKey: ['entity-node-top-pods', clusterName, entity.name],
    queryFn: ({ signal }) => api.nodeTopPods(clusterName, entity.name, signal),
    staleTime: 60_000, enabled: !!clusterName,
  });

  const disk = diskQ.data;
  const pct = rootDiskPct(row, disk);
  const sentence = nodesQ.isPending || diskQ.isPending ? null : nodeSentence({
    row, rowFailed: nodesQ.isError, disk, diskFailed: diskQ.isError || !!disk?.sizeFailed, nowSec: diskQ.dataUpdatedAt / 1000,
  }, lang);
  const services = useMemo(() => (svc?.services ?? []).map(s => s.service), [svc]);
  const byPod = useMemo(() => podServices(svc?.rows ?? []), [svc]);
  const pods = useMemo(() => {
    const service = new Map((topQ.data?.pods ?? []).map(p => [p.pod, p.service]));
    const seen = new Set([...byPod.keys()].map(k => k.slice(k.indexOf('/') + 1)));
    return [
      ...[...byPod].map(([k, services]) => ({ name: k.slice(k.indexOf('/') + 1), services })),
      ...[...new Set([...(svc?.pods ?? []).map(p => p.name), ...(topQ.data?.pods ?? []).map(p => p.pod)])].filter(n => !seen.has(n)).map(name => { const s = service.get(name); return s ? { name, services: [s] } : { name }; }),
    ];
  }, [byPod, svc, topQ.data]);
  const word = row?.ready === 'true' ? 'hosts.st.ready' : row?.ready === 'false' ? 'hosts.node.notReady' : row?.ready === 'unknown' ? 'hosts.node.unknown' : row ? 'nodepg.word.unknown' : '';

  return (
    <div data-testid="node-page">
      <div className="pod-cap">
        {[t('nodepg.role', lang), row?.role, word && t(word, lang)].filter(Boolean).join(' · ')}
      </div>
      <SentenceLine sentence={gone ? { lead: tf('nodepg.gone', lang, { at: fmtDateTime(new Date(entity.lastSeen)) }), rest: [], tone: 'warn' } : sentence} />
      <ProblemLine problems={problems} pods={pods} services={services} known={!!svc && services.length + pods.length > 0}
        noneText={t('nodepg.prob.none', lang)} unknownText={t(svc ? 'nodepg.prob.noService' : svcFailed ? 'entityD.svcLoadFail' : 'hostsrv.checking', lang)}
        note={pct != null && attentionNotes({ disks: [{ name: ROOT_DISK, usedPct: pct }], nowMs: 0 }).length ? t('hostsrv.prob.diskNote', lang) : undefined} />

      <NodeTiles row={row} pct={pct} size={disk?.sizeBytes} free={disk?.freeBytes} />
      {!row && !nodesQ.isPending && <div className="pod-cap">{tf('entityD.noCapacity', lang, { err: nodesQ.isError ? t('entityD.queryErr', lang) : '' })}</div>}

      <div className="pod-sec">
        <SectionHead id="node-top-pods" title={t('nodepg.top', lang)} badges={<HelpTip text={t('nodepg.attHelp', lang)} />}
          meta={topQ.data?.measured ? tf('nodepg.top.meta', lang, { n: count(topQ.data.measured, lang) }) : undefined} />
        {topQ.data?.cpuFailed && <div className="pod-cap">{t('nodepg.top.cpuFailed', lang)}</div>}
        {topQ.data?.memFailed && <div className="pod-cap">{t('nodepg.top.memFailed', lang)}</div>}
        <TopPods rows={topQ.data?.pods ?? []} limitsFailed={!!topQ.data?.limitsFailed} state={topQ.isPending ? 'loading' : topQ.isError ? 'error' : 'empty'}
          entity={entity} clusterName={clusterName} range={range} byPod={byPod} svcRead={!!svc} problems={problems} />
        <div className="pod-cap">
          <Link to={`/hosts?${new URLSearchParams({ kind: 'pod', q: entity.name, range: encodeRange(range) })}`}>
            {row?.pods ? tf('nodepg.top.all', lang, { n: count(row.pods, lang) }) : t('nodepg.top.all0', lang)}
          </Link>
        </div>
      </div>

      <div className="pod-sec">
        <SectionHead id="node-usage" title={t('nodepg.usage', lang)}
          meta={clamped ? `${t('nodepg.usage.meta', lang)} · ${tf('entityD.trendClamp', lang, { w: THANOS_MAX_WINDOW_LABEL })}` : t('nodepg.usage.meta', lang)} />
        <NodeUsage name={entity.name} instance={instance} row={row}
          cpu={{ pending: cpuQ.isPending, failed: cpuQ.isError, series: cpuQ.data?.series }}
          mem={{ pending: memQ.isPending, failed: memQ.isError, series: memQ.data?.series }}
          disk={{ pending: diskQ.isPending, failed: diskQ.isError || !!disk?.trendFailed, points: disk?.trend ?? [] }}
          frame={{ xRange: { from: cFrom / 1e9, to: cTo / 1e9 }, syncKey: `entity-node:${entity.id}`, onZoom, onZoomReset }} />
      </div>
    </div>
  );
}

function NodeTiles({ row, pct, size, free }: { row: ClusterNodeRow | undefined; pct: number | undefined; size: number | undefined; free: number | undefined }) {
  const lang = useLang();
  const p0 = (v: number) => percent(v, lang, { from: 'pct', digits: 0 });
  const net = row?.netInBps != null || row?.netOutBps != null ? (row.netInBps ?? 0) + (row.netOutBps ?? 0) : undefined;
  const usage = (value: number | undefined, used: string, total: string | undefined, key: string) => ({
    value: value == null ? used : p0(value),
    sub: total ? tf(key, lang, { used, total }) : value == null ? undefined : tf('nodepg.tile.used', lang, { used }),
    tone: value == null ? undefined : usageTone(value),
  });
  if (!row && pct == null) return null;
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-5" data-testid="node-tiles">
      {pct != null && <Stat label={t('nodepg.tile.disk', lang)} value={p0(pct)} tone={attentionNotes({ disks: [{ name: ROOT_DISK, usedPct: pct }], nowMs: 0 })[0]?.tone}
        sub={size && free != null ? tf('nodepg.tile.diskSub', lang, { total: bytes(size, lang), free: bytes(free, lang) }) : undefined} />}
      {row && <Stat label={t('nodepg.cap.cpu', lang)} {...usage(row.cpuPct, decimal(row.cpuCores, lang), row.cpuCapacityCores ? decimal(row.cpuCapacityCores, lang) : undefined, 'nodepg.tile.cpuSub')} />}
      {row && <Stat label={t('nodepg.cap.mem', lang)} {...usage(row.memPct, bytes(row.memBytes, lang), row.memCapacityBytes ? bytes(row.memCapacityBytes, lang) : undefined, 'nodepg.tile.memSub')} />}
      {row?.pods != null && <Stat label={t('nodepg.tile.pods', lang)} value={count(row.pods, lang)} sub={row.podCapacity ? tf('nodepg.tile.podsSub', lang, { n: count(row.podCapacity, lang) }) : undefined} />}
      {net != null && <Stat label={t('nodepg.tile.net', lang)} value={tf('hostsrv.perSec', lang, { v: bytes(net, lang) })}
        sub={tf('nodepg.tile.netSub', lang, { in: bytes(row?.netInBps, lang), out: bytes(row?.netOutBps, lang) })} />}
    </div>
  );
}

const podCols = (lang: Lang): ColumnDef<NodePodUsage>[] => [
  { id: 'pod', label: t('entityD.col.pod', lang), sortValue: p => p.pod, naturalDir: 'asc', flex: true, minWidth: 200 },
  { id: 'service', label: t('podpage.col.service', lang), width: 180, priority: 2 },
  { id: 'cpu', label: t('nodepg.cap.cpu', lang), sortValue: p => p.cpuCores ?? -1, numeric: true, width: 190, priority: 1 },
  { id: 'mem', label: t('nodepg.cap.mem', lang), sortValue: p => p.memBytes ?? -1, numeric: true, width: 200, priority: 1 },
  { id: 'attention', label: t('hoststack.col.attention', lang), width: 200, priority: 1 },
];

/** "sınır yok" / "sınır okunamadı" / "sınır bazı konteynerlerde yok". */
const limitKey = (partial: boolean | undefined, failed: boolean): string => (partial ? 'nodepg.limitPartial' : failed ? 'nodepg.limitUnread' : 'nodepg.noLimit');
/** "0,72 / 2 çekirdek"; tam sınır yoksa ya da okunamadıysa bunu söyler. */
function podCpuText(p: NodePodUsage, limitsFailed: boolean, lang: Lang): string {
  if (p.cpuCores == null) return '';
  const used = p.cpuCores > 0 && p.cpuCores < 0.01 ? `<${decimal(0.01, lang)}` : decimal(p.cpuCores, lang);
  if (p.cpuLimitCores != null && !p.cpuLimitPartial) return tf('nodepg.ofCores', lang, { used, limit: decimal(p.cpuLimitCores, lang) });
  return tf(limitKey(p.cpuLimitPartial, limitsFailed), lang, { used: tf('nodepg.cores', lang, { used }) });
}
function podMemText(p: NodePodUsage, limitsFailed: boolean, lang: Lang): string {
  if (p.memBytes == null) return '';
  const used = bytes(p.memBytes, lang);
  if (p.memLimitBytes != null && !p.memLimitPartial) return `${used} / ${bytes(p.memLimitBytes, lang)}`;
  return tf(limitKey(p.memLimitPartial, limitsFailed), lang, { used });
}

/** Sınırına dayanan değer uyarı renginde; ötekiler nötr. */
const nearLimit = (text: string, used: number | null, limit: number | null | undefined): ReactNode =>
  (used != null && limit && isHigh((used / limit) * 100) ? <span className="cell-warn">{text}</span> : text);

function TopPods({ rows, limitsFailed, state, entity, clusterName, range, byPod, svcRead, problems }: {
  rows: NodePodUsage[]; limitsFailed: boolean; state: 'loading' | 'error' | 'empty';
  entity: EntityRecord; clusterName: string; range: TimeRange;
  /** "namespace/pod" → servisleri. */
  byPod: ReadonlyMap<string, string[]>; svcRead: boolean; problems: OpenProblems;
}) {
  const lang = useLang();
  const columns = useMemo(() => podCols(lang), [lang]);
  const cell = (p: NodePodUsage, id: string): ReactNode => {
    // Node'un span kaydı pod'u bilmiyorsa sunucunun cluster listesiyle aynı eşlemesi.
    const services = byPod.get(`${p.namespace}/${p.pod}`) ?? (p.service ? [p.service] : []);
    switch (id) {
      case 'pod': return (
        <EntityLink to={{ kind: 'record', rec: { type: 'pod', id: `pod:${entity.clusterId}/${p.namespace}/${p.pod}`, name: p.pod, namespace: p.namespace, clusterId: entity.clusterId }, opts: { range, clusterName } }}
          className="mono cell-link" title={`${p.namespace} / ${p.pod}`}>{p.pod}</EntityLink>
      );
      case 'service': {
        if (services.length === 0) return svcRead ? <span title={t('nodepg.noService', lang)}>{'—'}</span> : '';
        const [first, ...more] = services;
        return (
          <span title={services.join(', ')}>
            <EntityLink to={{ kind: 'service', name: first, opts: { range } }} className="cell-link">{first}</EntityLink>
            {more.length > 0 && ` +${more.length}`}
          </span>
        );
      }
      case 'cpu': return nearLimit(podCpuText(p, limitsFailed, lang), p.cpuCores, p.cpuLimitPartial ? null : p.cpuLimitCores);
      case 'mem': return nearLimit(podMemText(p, limitsFailed, lang), p.memBytes, p.memLimitPartial ? null : p.memLimitBytes);
      default: {
        if (problems.state !== 'ok') return <span className="cell-faint" title={problems.state === 'failed' ? t('hosts.miss.problems.failed', lang) : undefined}>{'—'}</span>;
        const { own, inherited, nameOnly } = problemsAt(problems.index, { pods: [{ name: p.pod, services }], services });
        const note = problemText([...own, ...inherited], lang, nameOnly.length > 0);
        if (note) return <Link to={note.href} title={note.title} className={`cell-${note.tone} cell-link`}>{note.text}</Link>;
        if (problems.truncated) return <span className="cell-faint" title={t('hosts.miss.problems.cut', lang)}>{'—'}</span>;
        // Denetlendi, sorun yok: hücre boş görünür; "—" denetlenemedi demektir.
        return <span className="sr-only">{t('nodepg.att.none', lang)}</span>;
      }
    }
  };
  return (
    <div className="table-wrap">
      <DataTable<NodePodUsage> storageKey="node-page-top-pods" columns={columns} rows={rows} sort={{ initial: { id: 'cpu', dir: 'desc' } }}
        getRowKey={p => `${p.namespace}/${p.pod}`} ariaLabel={t('nodepg.top', lang)}
        state={state === 'empty' ? { kind: 'empty', message: t('nodepg.top.empty', lang) } : state === 'error' ? { kind: 'error', message: t('nodepg.top.err', lang) } : { kind: 'loading' }}
        renderCell={(p, c) => cell(p, c.id)} />
    </div>
  );
}

interface TrendRead { pending: boolean; failed: boolean; series: ClusterNamedSeries[] | null | undefined }

function NodeUsage({ name, instance, row, cpu, mem, disk, frame }: {
  name: string; instance: string; row: ClusterNodeRow | undefined; cpu: TrendRead; mem: TrendRead;
  disk: { pending: boolean; failed: boolean; points: { bucket: number; value: number }[] }; frame: ChartFrame;
}) {
  const lang = useLang();
  // Sunucu tek node'a kapsadı: dönen seri bu node'undur (ad instance host).
  const cpuSeries = useMemo(() => namedSeriesToSeries(cpu.series ?? [], name), [cpu.series, name]);
  const memSeries = useMemo(() => namedSeriesToSeries(mem.series ?? [], name), [mem.series, name]);
  const diskSeries = useMemo(() => (disk.points.length ? [{ groupKey: [name], points: disk.points.map(p => ({ time: p.bucket * 1e9, value: p.value })) }] : []), [disk.points, name]);
  const total = (v: number | undefined, text: string) => (v ? { value: v, label: tf('nodepg.totalLine', lang, { total: text }) } : undefined);
  const why = (failed: boolean) => (failed ? t('entityD.thanosErr', lang) : tf('entityD.noMatch', lang, { sel: instance === name ? name : `${instance} / ${name}` }));
  const noCpu = !cpu.pending && !hasData(cpuSeries);
  const noMem = !mem.pending && !hasData(memSeries);
  return (
    <>
      <div className="ov-grid ov-charts-3 ov-mb">
        <HostChartCards frame={frame} items={[
          { id: 'node-cpu', title: t('nodepg.chart.cpu', lang), series: cpuSeries, unit: 'cores', line: total(row?.cpuCapacityCores, decimal(row?.cpuCapacityCores, lang)) },
          { id: 'node-mem', title: t('nodepg.chart.mem', lang), series: memSeries, unit: 'bytes', line: total(row?.memCapacityBytes, bytes(row?.memCapacityBytes, lang)) },
          { id: 'node-disk', title: t('nodepg.chart.disk', lang), series: diskSeries, unit: 'percent' },
        ]} />
      </div>
      {(cpu.pending || mem.pending || disk.pending) && <Spinner />}
      {noCpu && noMem
        ? <Empty icon="—" title={t('entityD.noCpuMem', lang)} compact>{why(cpu.failed || mem.failed)}</Empty>
        : <>
            {noCpu && <div className="pod-cap">{`${t('entityD.noCpu', lang)} ${why(cpu.failed)}`}</div>}
            {noMem && <div className="pod-cap">{`${t('entityD.noMem', lang)} ${why(mem.failed)}`}</div>}
          </>}
      {!disk.pending && !hasData(diskSeries) && <div className="pod-cap">{t(disk.failed ? 'nodepg.diskErr' : 'nodepg.diskNone', lang)}</div>}
    </>
  );
}

/** Sayfanın sonu: ayrılan kapasite, teknik ayrıntı, toplanmayanlar. `extra` = etiketler ve alt öğeler. */
export function NodeDetails({ entity, clusterName, from, to, extra }: { entity: EntityRecord; clusterName: string; from: number; to: number; extra?: ReactNode }) {
  const lang = useLang();
  const { instance, nodesQ, diskQ, row } = useNodeState(entity, clusterName, from, to);
  const reserved = (req: number | undefined, lim: number | undefined, alloc: number | undefined, f: (v: number | undefined) => string) => {
    if (req == null && lim == null && alloc == null) return undefined;
    const line = tf('nodepg.cap.line', lang, { req: f(req), lim: f(lim), alloc: f(alloc) });
    return req != null && alloc ? `${line} · ${tf('nodepg.cap.reqPct', lang, { pct: percent(req / alloc, lang, { from: 'ratio', digits: 0 }) })}` : line;
  };
  const cpu = reserved(row?.cpuRequestCores, row?.cpuLimitCores, row?.cpuAllocatableCores, v => decimal(v, lang));
  const mem = reserved(row?.memRequestBytes, row?.memLimitBytes, row?.memAllocatableBytes, v => bytes(v, lang));
  const pressure = row?.ready == null ? undefined : (row.pressure ?? []).map(c => pressureWord(c, lang)).join(', ') || t('nodepg.tech.none', lang);
  return (
    <>
      {(cpu || mem) && (
        <ClosedSection id="node-capacity" title={t('nodepg.cap', lang)} summary={t('nodepg.cap.sum', lang)}>
          <KeyValue items={[{ k: t('nodepg.cap.cpu', lang), v: cpu }, { k: t('nodepg.cap.mem', lang), v: mem }]} />
        </ClosedSection>
      )}
      <ClosedSection id="node-tech" title={t('hostsrv.tech', lang)} summary={t('nodepg.tech.sum', lang)}>
        <KeyValue items={[
          { k: t('hostsrv.tech.os', lang), v: row?.osImage },
          { k: t('nodepg.tech.kernel', lang), v: row?.kernelVersion },
          { k: t('nodepg.tech.runtime', lang), v: row?.containerRuntime },
          { id: 'kubelet', k: 'Kubelet', v: row?.kubeletVersion },
          { k: t('nodepg.tech.ip', lang), v: instance === entity.name ? undefined : instance, mono: true },
          { k: t('nodepg.tech.taints', lang), v: row?.taints?.join(', ') },
          { k: t('nodepg.tech.sched', lang), v: row ? t(row.unschedulable ? 'nodepg.tech.schedOff' : 'nodepg.tech.schedOn', lang) : undefined },
          { k: t('nodepg.tech.pressure', lang), v: pressure },
          { k: t('nodepg.tech.created', lang), v: row?.createdUnix ? `${fmtDateTime(new Date(row.createdUnix * 1000))} (${agoTime(row.createdUnix * 1e9, lang)})` : undefined },
          { k: t('hostsrv.tech.id', lang), v: entity.id, mono: true },
          { k: t('hostsrv.tech.source', lang), v: entity.source },
        ]} />
        {extra}
      </ClosedSection>
      {!nodesQ.isPending && !diskQ.isPending && <div className="pod-cap" data-testid="host-missing">{tf('nodepg.missing', lang, { names: nodeMissing(row, diskQ.data, lang).join(', ') })}</div>}
    </>
  );
}
