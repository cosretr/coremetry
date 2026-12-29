// ServiceHostInfra — K8s dışı servis (Windows IIS / Windows servisi; örnekleri
// host.name ile anılan) için Infrastructure sekmesinin "Host" görünümü.
//
// Fikstür bulgusu: böyle bir servisin Infrastructure sekmesi pod tablosu,
// Thanos pod adı ipucu ve Kafka / Java agent cümlesi gösteriyordu. Host listesi
// entity modelinden (servis → host, GET /api/entity/neighbours; ad eşleştirmesi
// yok), değerler /hosts çekmecesinin verisinden (GET /api/hosts/detail): host
// düzeyi CPU % / bellek % (system.*) ve servisin o host'taki süreç CPU /
// belleği. OS / runtime servisin parmak izinden (/api/services/{name}/runtime).
import { useMemo } from 'react';
import { useQuery, useQueries } from '@tanstack/react-query';
import { api } from '@/lib/api';
import { timeRangeToNs } from '@/lib/utils';
import { t, tf, useLang } from '@/lib/i18n';
import { percent } from '@/lib/format/percent';
import { bytes } from '@/lib/format/bytes';
import { SectionHead } from '@/components/coremetry/SectionHead';
import { EntityLink } from '@/components/coremetry/entity/EntityLink';
import { formatRuntime } from '@/components/ServiceRuntimeBadge';
import { useServiceRuntime } from '@/lib/queries/services';
import {
  useDataTable, DataTableHead, DataTableColgroup, DataTableState, type ColumnDef,
} from '@/components/ui/DataTable';
import type { TimeRange } from '@/lib/types';
import { hostInfraRows, hostNamesFromIds, type HostInfraRow } from './infraClusters';

/** Bir sekmede okunan host detayı tavanı (servis başına host sayısı küçük;
 *  fazlası sayıyla söylenir). */
export const HOST_DETAIL_CAP = 20;

/** Servisi koşturan K8s dışı host'lar — entity modelinden. */
export function useServiceHosts(service: string) {
  const q = useQuery({
    queryKey: ['entity-neighbours', `svc:${service}`],
    queryFn: () => api.entityNeighbours(`svc:${service}`),
    staleTime: 60_000,
    retry: 1,
    enabled: !!service,
  });
  const names = useMemo(() => hostNamesFromIds(q.data?.hosts), [q.data]);
  return { names, isPending: q.isPending && !!service, isError: q.isError };
}

const hostCols = (lang: 'tr' | 'en'): ColumnDef<HostInfraRow>[] => [
  { id: 'host',    label: 'Host',                         sortValue: r => r.host, naturalDir: 'asc', flex: true, minWidth: 170 },
  { id: 'os',      label: 'OS',                           sortValue: r => r.os, naturalDir: 'asc', width: 100, keepWidth: true },
  { id: 'runtime', label: 'Runtime',                      sortValue: r => r.runtime, naturalDir: 'asc', width: 150 },
  { id: 'cpu',     label: t('svcinfra.host.cpu', lang),   sortValue: r => r.cpuPct ?? -1, numeric: true, width: 90 },
  { id: 'memPct',  label: t('svcinfra.host.memPct', lang), sortValue: r => r.memPct ?? -1, numeric: true, width: 90 },
  { id: 'mem',     label: t('svcinfra.host.mem', lang),   sortValue: r => r.memBytes ?? -1, numeric: true, width: 150 },
  { id: 'pcpu',    label: t('svcinfra.host.procCpu', lang), sortValue: r => r.procCpuPct ?? -1, numeric: true, width: 110 },
  { id: 'pmem',    label: t('svcinfra.host.procMem', lang), sortValue: r => r.procMemBytes ?? -1, numeric: true, width: 120 },
];

const pctTone = (v: number | null) => (v == null ? 'cell-faint' : v > 85 ? 'cell-err' : v > 60 ? 'cell-warn' : undefined);

export function ServiceHostInfra({ service, range, hosts }: {
  service: string;
  range: TimeRange;
  hosts: string[];
}) {
  const lang = useLang();
  const { from, to } = useMemo(() => timeRangeToNs(range), [range]); // v0.5.184: memo içinde
  const shown = hosts.slice(0, HOST_DETAIL_CAP);
  const detailQs = useQueries({
    queries: shown.map(h => ({
      queryKey: ['host-detail', h, from, to],
      queryFn: () => api.hostDetail(h, from, to),
      staleTime: 60_000,
      retry: 1,
    })),
  });
  const rtQ = useServiceRuntime(service);
  const rt = rtQ.data;
  const runtime = rt ? formatRuntime(rt) : '';
  const details = detailQs.map(q => (q.isError ? null : q.data ?? undefined));
  // ≤ HOST_DETAIL_CAP satır: her render yeniden kurmak ucuz (memo'suz, bastırmasız).
  const rows = hostInfraRows(service, shown, details, { os: rt?.os, runtime });
  const columns = useMemo(() => hostCols(lang), [lang]);
  const dt = useDataTable<HostInfraRow>({
    storageKey: 'svc-infra-hosts', columns, rows,
    initialSort: { id: 'host', dir: 'asc' },
  });
  const failed = detailQs.filter(q => q.isError).length;

  const cell = (r: HostInfraRow, id: string) => {
    switch (id) {
      case 'host': return (
        <td key={id} className="mono">
          <EntityLink to={{ kind: 'record', rec: { type: 'host', id: `host:${r.host}`, name: r.host, clusterId: '(host)' }, opts: { range } }}
            title={t('svcinfra.host.open', lang)}>{r.host}</EntityLink>
        </td>
      );
      case 'os': return <td key={id} className={r.os ? undefined : 'cell-faint'}>{r.os || '—'}</td>;
      case 'runtime': return <td key={id} className={r.runtime ? undefined : 'cell-faint'} title={rt?.runtimeDesc || undefined}>{r.runtime || '—'}</td>;
      case 'cpu': return <td key={id} className={['num', pctTone(r.cpuPct)].filter(Boolean).join(' ')}>{percent(r.cpuPct, lang, { from: 'pct' })}</td>;
      case 'memPct': return <td key={id} className={['num', pctTone(r.memPct)].filter(Boolean).join(' ')}>{percent(r.memPct, lang, { from: 'pct' })}</td>;
      case 'mem': return (
        <td key={id} className={r.memBytes == null ? 'num cell-faint' : 'num'}>
          {bytes(r.memBytes, lang)}{r.memTotalBytes != null && <span className="cell-faint"> / {bytes(r.memTotalBytes, lang)}</span>}
        </td>
      );
      case 'pcpu': return <td key={id} className={r.procCpuPct == null ? 'num cell-faint' : 'num'}>{percent(r.procCpuPct, lang, { from: 'pct' })}</td>;
      case 'pmem': return <td key={id} className={r.procMemBytes == null ? 'num cell-faint' : 'num'}>{bytes(r.procMemBytes, lang)}</td>;
      default: return <td key={id} />;
    }
  };

  return (
    <section aria-label={t('svcinfra.host.title', lang)} data-testid="infra-host">
      <SectionHead id="infra-host" title={t('svcinfra.host.title', lang)} source="system.* · process.*"
        badges={<>
          {hosts.length > shown.length && (
            <span className="badge b-gray">{tf('svcinfra.host.capped', lang, { n: shown.length, total: hosts.length })}</span>
          )}
          {failed > 0 && <span className="badge b-warn">{tf('svcinfra.host.failed', lang, { n: failed })}</span>}
        </>} />
      <div className="table-wrap">
        <table {...dt.tableProps} aria-label={t('svcinfra.host.title', lang)}>
          <DataTableColgroup dt={dt} />
          <DataTableHead dt={dt} />
          <tbody>
            {dt.sortedRows.length === 0
              ? <DataTableState dt={dt} kind="empty" message={t('svcinfra.host.empty', lang)} />
              : dt.sortedRows.map(r => (
                <tr key={r.host}>
                  {dt.visibleColumns.map(col => cell(r, col.id))}
                </tr>
              ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
