import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow, HostRow } from '@/lib/types';
import { buildHostRows, rangeEndsNow, serverSort, type HostCluster } from './hostRows';

const host = (name: string, p: Partial<HostRow> = {}): HostRow => ({ host: name, services: ['svc'], cpuPct: 5, hasCpu: true, memBytes: 100, memPct: 10, up: true, lastSeen: 1, ...p });
const node = (cluster: string, name: string, p: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster, node: name, cpuCores: 2, memBytes: 8e9, cpuPct: 40, memPct: 50, memCapacityBytes: 16e9, osImage: 'Red Hat Enterprise Linux CoreOS 415', ...p });
const build = (hosts: HostRow[], clusters: HostCluster[], kinds: Parameters<typeof buildHostRows>[0]['kinds'] = []) =>
  buildHostRows({ hosts, attention: [], kinds, clusters, lang: 'tr' });

describe('buildHostRows', () => {
  it('node satırı CPU, bellek ve cluster ile gelir; aynı ad iki cluster’da iki satır', () => {
    const rows = build([], [{ id: 'c1', name: 'cluster-a', nodes: [node('cluster-a', 'worker-1')] }, { id: 'c2', name: 'cluster-b', nodes: [node('cluster-b', 'worker-1', { cpuPct: undefined })] }]);
    expect(rows.map(r => r.key)).toEqual(['node:c1/worker-1', 'node:c2/worker-1']);
    expect(rows[0]).toMatchObject({ cpuPct: 40, hasCpu: true, memBytes: 8e9, memPct: 50, memTotalBytes: 16e9, kinds: ['Node', 'RHCOS'] });
    expect(rows[1].hasCpu).toBe(false);
  });

  it('pod satırı koştuğu node’u ve onun ölçüsünü taşır, node ile yan yana sıralanır', () => {
    const [pod, n] = build([host('web-x')], [{ id: 'c1', name: 'cluster-a', nodes: [node('cluster-a', 'worker-1')] }],
      [{ host: 'web-x', podMatches: 1, pod: { clusterId: 'c1', cluster: 'cluster-a', namespace: 'shop', name: 'web-x', node: 'worker-1' } }]);
    expect(pod.server).toMatchObject({ clusterId: 'c1', node: 'worker-1', nodeRow: { cpuPct: 40 } });
    expect(pod.cpuPct).toBe(5);
    expect(serverSort(pod)).toBe(serverSort(n));
  });

  it('host adı tek cluster’da node ise tek satır; host düzeyi ölçü korunur, yoksa node’unki', () => {
    const cs = [{ id: 'c1', name: 'cluster-a', nodes: [node('cluster-a', 'worker-1'), node('cluster-a', 'worker-2')] }];
    const rows = build([host('worker-1', { memTotalBytes: 32e9 }), host('worker-2')], cs);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toMatchObject({ key: 'host:worker-1', cpuPct: 5, memTotalBytes: 32e9, services: ['svc'], kinds: ['Node', 'RHCOS'], server: { node: 'worker-1' } });
    expect(rows[0].nodeOnly).toBeUndefined();
    expect(rows[1]).toMatchObject({ cpuPct: 40, memBytes: 8e9 });
  });

  it('iki cluster’da aynı node adı ya da benzeyen ad birleşmez', () => {
    const cs = [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1')] }, { id: 'c2', name: 'b', nodes: [node('b', 'worker-1')] }];
    expect(build([host('worker-1'), host('worker-1.example.internal')], cs)).toHaveLength(4);
  });

  it('adı çözülememiş ip:port node birleşmez; iki exporter tek satır', () => {
    const cs = [{ id: 'c1', name: 'a', nodes: [node('a', '10.0.0.1:9100'), node('a', 'worker-1'), node('a', 'worker-1')] }];
    expect(build([host('10.0.0.1:9100')], cs).map(r => r.key)).toEqual(['host:10.0.0.1:9100', 'node:c1/10.0.0.1:9100', 'node:c1/worker-1']);
  });

  it('hiçbir ek kaynak yokken liste aynen kalır', () => {
    const rows = build([host('rhel-jboss-windows-01')], []);
    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ kinds: [], server: undefined, cpuPct: 5 });
  });
});

it('rangeEndsNow: geçmiş özel aralık "şimdi" değildir', () => {
  const now = 1_800_000_000_000;
  expect(rangeEndsNow({ preset: '1h' }, now)).toBe(true);
  expect(rangeEndsNow({ preset: 'custom', fromMs: now - 7200_000, toMs: now - 3600_000 }, now)).toBe(false);
  expect(rangeEndsNow({ preset: 'custom', fromMs: now - 7200_000, toMs: now }, now)).toBe(true);
});
