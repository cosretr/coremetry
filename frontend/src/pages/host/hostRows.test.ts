import { describe, it, expect } from 'vitest';
import type { ClusterNodeRow, HostKind, HostRow } from '@/lib/types';
import { buildHostRows, hostStatus, rangeEndsNow, serverSort, type HostCluster } from './hostRows';

const host = (name: string, p: Partial<HostRow> = {}): HostRow => ({ host: name, services: ['svc'], cpuPct: 5, hasCpu: true, memBytes: 100, memPct: 10, up: true, lastSeen: 1, ...p });
const node = (cluster: string, name: string, p: Partial<ClusterNodeRow> = {}): ClusterNodeRow => ({ cluster, node: name, cpuCores: 2, memBytes: 8e9, cpuPct: 40, memPct: 50, memCapacityBytes: 16e9, osImage: 'Red Hat Enterprise Linux CoreOS 415', ...p });
const build = (hosts: HostRow[], clusters: HostCluster[], kinds: Parameters<typeof buildHostRows>[0]['kinds'] = [], clustersRead = true, kindsRead = true) =>
  buildHostRows({ hosts, attention: [], kinds, clusters, clustersRead, kindsRead, lang: 'tr' });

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
    const rows = build([host('worker-1', { memTotalBytes: 32e9, hostLevel: true }), host('worker-2')], cs);
    expect(rows).toHaveLength(2);
    expect(rows[0]).toMatchObject({ key: 'host:worker-1', cpuPct: 5, memTotalBytes: 32e9, services: ['svc'], kinds: ['Node', 'RHCOS'], server: { node: 'worker-1' } });
    expect(rows[0].nodeOnly).toBeUndefined();
    expect(rows[0].usage).toMatchObject({ cpuPct: 5, memOf: 32e9, memOfKind: 'total', cpuApp: false });
    expect(rows[1].usage).toMatchObject({ cpuPct: 40, memUsed: 8e9, memOf: 16e9, cpuApp: false });
  });

  it('iki cluster’da aynı node adı ya da benzeyen ad birleşmez', () => {
    const cs = [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1')] }, { id: 'c2', name: 'b', nodes: [node('b', 'worker-1')] }];
    expect(build([host('worker-1'), host('worker-1.example.internal')], cs)).toHaveLength(4);
  });

  it('bir cluster cevap vermediyse birleşmez: aynı adlı node orada da olabilir', () => {
    const a = { id: 'c1', name: 'a', nodes: [node('a', 'worker-1', { cpuPct: 91 })] };
    const rows = build([host('worker-1')], [a, { id: 'c2', name: 'b', nodes: [] }], [], false);
    expect(rows.map(r => r.key)).toEqual(['host:worker-1', 'node:c1/worker-1']);
    expect(rows[0]).toMatchObject({ cpuPct: 5, memBytes: 100, kinds: [], server: undefined, node: undefined });
    // İkisi de cevap verdi ve ad yalnız a'da: birleşir.
    expect(build([host('worker-1')], [a, { id: 'c2', name: 'b', nodes: [] }]).map(r => r.key)).toEqual(['host:worker-1']);
  });

  it('pod olduğu bildirilen ad node ile birleşmez; belirsiz satırın ipucu nedenini yazar', () => {
    const cs = [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1')] }];
    expect(build([host('worker-1')], cs, [{ host: 'worker-1', podState: 'reported' }])).toHaveLength(2);
    const [r] = build([host('app-x')], cs, [{ host: 'app-x', podState: 'unknown' }]);
    expect(r.kinds).toEqual([]);
    expect(r.kindTitle).toContain('belli değil');
    expect(r).toMatchObject({ cls: 'unk', osText: '' });
  });

  it('ajan sürümü satıra gelir ama türü değiştirmez; pod satırında yazılmaz', () => {
    const rows = build([host('win-01'), host('app-x'), host('pod-x'), host('vm-01')], [], [
      { host: 'win-01', osType: 'windows', agentVersion: '1.0.26' }, { host: 'app-x', agentVersion: 'dev' },
      { host: 'pod-x', podMatches: 2, agentVersion: '1.0.26' },
    ]);
    expect(rows.map(r => [r.agentVersion, r.cls])).toEqual([['1.0.26', 'server'], ['dev', 'unk'], ['', 'pod'], ['', 'unk']]);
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

describe('satırın türü (süzgeç)', () => {
  const one = (h: Partial<HostRow>, kind?: Partial<HostKind>, kindsRead = true) =>
    build([host('x', h)], [], kind ? [{ host: 'x', ...kind }] : [], true, kindsRead)[0].cls;
  it.each<[string, Partial<HostRow>, Partial<HostKind> | undefined, boolean, string]>([
    ['pod modelde var', {}, { podMatches: 1 }, true, 'pod'],
    ['pod olduğunu metriği söylüyor', {}, { podState: 'reported' }, true, 'pod'],
    ['işletim sistemi bildirilmiş', {}, { osType: 'linux' }, true, 'server'],
    ['yalnız makine ölçümü', { hostLevel: true }, undefined, true, 'server'],
    ['makine ölçümü ama pod da olabilir', { hostLevel: true }, { podState: 'unknown' }, true, 'unk'],
    ['hiçbir bilgi yok', {}, undefined, true, 'unk'],
    ['tür okunamadı: sunucu diye yazılmaz', { hostLevel: true }, undefined, false, 'unk'],
  ])('%s', (_n, h, k, read, want) => expect(one(h, k, read)).toBe(want));
});

describe('hostStatus', () => {
  const TO = 1_000_000e9;
  const seen = (sec: number) => TO - sec * 1e9;
  const merged = (n: Partial<ClusterNodeRow>, h: Partial<HostRow> = {}) =>
    hostStatus(build([host('worker-1', { lastSeen: seen(20), ...h })], [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1', n)] }])[0], TO, 'tr');
  const only = (n: Partial<ClusterNodeRow>) =>
    hostStatus(build([], [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1', n)] }])[0], TO, 'tr');

  it('birleşmiş satır node’un sorununu gizlemez', () => {
    expect(merged({ ready: 'false' })).toMatchObject({ word: 'hazır değil', tone: 'err', rank: 0 });
    expect(merged({ ready: 'true', pressure: ['MemoryPressure'] })).toMatchObject({ word: 'bellek baskısı', tone: 'warn', rank: 0 });
    expect(merged({ ready: 'true', unschedulable: true })).toMatchObject({ word: 'yeni pod almıyor', tone: 'warn', rank: 0 });
    expect(merged({ ready: 'false' }, { up: false, lastSeen: seen(2520) })).toMatchObject({ word: 'hazır değil', title: 'hazır değil, veri yok · 42 dk' });
    expect(merged({ ready: 'true' })).toEqual({ word: 'ayakta · 20 s', rank: 2 });
    expect(merged({ ready: 'true' }, { up: false, lastSeen: seen(2520) })).toMatchObject({ word: 'veri yok · 42 dk', tone: 'warn', rank: 0 });
  });
  it('biten batch pod’u uyarı renginde değil', () => {
    const st = hostStatus(build([host('job-x', { up: false, lastSeen: seen(7200), batch: true })], [])[0], TO, 'tr');
    expect(st).toMatchObject({ word: 'veri yok · 2 sa', rank: 2 });
    expect(st.tone).toBeUndefined();
  });
  it('Ready serisi olmayan node satırı "ayakta" değil, bilinmiyor', () => {
    expect(only({})).toMatchObject({ word: '', rank: 1 });
    expect(only({ ready: 'true' })).toMatchObject({ word: 'hazır', rank: 2 });
  });
  it('pod satırı koştuğu node’un durumunu almaz', () => {
    const [pod] = build([host('web-x', { lastSeen: seen(20) })], [{ id: 'c1', name: 'a', nodes: [node('a', 'worker-1', { ready: 'false' })] }],
      [{ host: 'web-x', podMatches: 1, pod: { clusterId: 'c1', cluster: 'a', namespace: 'shop', name: 'web-x', node: 'worker-1' } }]);
    expect(hostStatus(pod, TO, 'tr').word).toBe('ayakta · 20 s');
  });
});

it('rangeEndsNow: geçmiş özel aralık "şimdi" değildir', () => {
  const now = 1_800_000_000_000;
  expect(rangeEndsNow({ preset: '1h' }, now)).toBe(true);
  expect(rangeEndsNow({ preset: 'custom', fromMs: now - 7200_000, toMs: now - 3600_000 }, now)).toBe(false);
  expect(rangeEndsNow({ preset: 'custom', fromMs: now - 7200_000, toMs: now }, now)).toBe(true);
});
