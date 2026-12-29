import { describe, expect, it } from 'vitest';
import type { HostDetail, HostStack, IISPool, SpanMetricSeries } from '@/lib/types';
import { hostWindowClipped, serverCharts, serviceIIS, shownServers, worstPool } from './windowsMetrics';

const T = 1_700_000_000e9;
const ser = (name: string, value: number): SpanMetricSeries => ({ groupKey: [name], points: [{ time: T - 60e9, value: 0 }, { time: T, value }] });
const pool = (name: string, p: Partial<IISPool> = {}): IISPool => ({ name, state: 'running', sinceSec: 60, sinceAtLeast: false, queue: 1, oldestMs: null, rejected: 0, ...p });
const site = (name: string) => ({ name, requestsPerSec: 1, getPerSec: null, postPerSec: null, connections: 1, sentPerSec: null, recvPerSec: null });
const stack = (host: string, p: Partial<HostStack> = {}): HostStack => ({ host, kind: 'iis', disks: [], diskIO: [], network: [], ...p });
const iis = (names: string[], pools = names.map(n => pool(n))) => ({
  sites: names.map(site), pools, requests: [], network: [],
  connections: names.map((n, i) => ser(n, 10 * (i + 1))), rejectedPerMin: names.map(n => ser(n, 2)), queue: names.map(n => ser(n, 4)),
});
const HOSTS = ['a', 'b', 'c', 'd', 'e', 'f', 'g'];

describe('shownServers', () => {
  it('en çok 5 sunucu okunur; seçilen her zaman gösterilir', () => {
    expect(shownServers(HOSTS, '')).toEqual({ selected: '', shown: ['a', 'b', 'c', 'd', 'e'] });
    expect(shownServers(HOSTS, 'g')).toEqual({ selected: 'g', shown: ['g'] });
  });
  it('listede olmayan ya da tek sunuculu seçim süzgeç sayılmaz', () => {
    expect(shownServers(['a', 'b'], 'x')).toEqual({ selected: '', shown: ['a', 'b'] });
    expect(shownServers(['a'], 'a')).toEqual({ selected: '', shown: ['a'] });
  });
});

describe('serviceIIS', () => {
  it('yalnız bu servisin havuz ve sitesi; çizgi adı sunucu', () => {
    const v = serviceIIS('demo-web', [
      { host: 'w1', data: stack('w1', { iis: iis(['Demo Web', 'other']) }) },
      { host: 'w2', data: stack('w2', { iis: iis(['demo-web']) }) },
    ], T)!;
    expect(v.pools.map(p => [p.host, p.pool.name])).toEqual([['w1', 'Demo Web'], ['w2', 'demo-web']]);
    expect(v.connections.map(x => x.groupKey[0])).toEqual(['w1', 'w2']);
    expect([v.connectionsNow, v.queue, v.rejectedTotal]).toEqual([20, 2, 0]);
    expect(v.waiting.map(x => x.groupKey[0])).toEqual(['w1', 'w2']);
    expect(v.queuePeak).toEqual({ value: 8, time: T });
  });
  it('eşleşen yoksa bölüm yok; okunamayan sunucu "yok" sayılmaz', () => {
    expect(serviceIIS('demo-web', [{ host: 'w1', data: stack('w1', { iis: iis(['other']) }) }], T)).toBeNull();
    expect(serviceIIS('demo-web', [{ host: 'w1', data: stack('w1') }], T)).toBeNull();
    expect(serviceIIS('demo-web', [{ host: 'w1', data: null }, { host: 'w2', data: stack('w2', { failed: ['iis'] }) }], T)?.unread).toEqual(['w1', 'w2']);
  });
  it('gelmeyen sayaç 0 değil', () => {
    const v = serviceIIS('demo-web', [{ host: 'w1', data: stack('w1', { iis: { ...iis(['demo-web'], [pool('demo-web', { queue: null, rejected: null })]), connections: [] } }) }], T)!;
    expect([v.connectionsNow, v.queue, v.rejectedTotal]).toEqual([null, null, null]);
  });
});

describe('worstPool', () => {
  it('durmuş havuz öne geçer ve sunucusu söylenir', () => {
    expect(worstPool([{ host: 'w1', pool: pool('p') }, { host: 'w2', pool: pool('p', { state: 'stopped' }) }])).toEqual({ state: 'stopped', hosts: ['w2'], same: false });
    expect(worstPool([{ host: 'w1', pool: pool('p') }, { host: 'w2', pool: pool('p') }])).toEqual({ state: 'running', hosts: ['w1', 'w2'], same: true });
    expect(worstPool([])).toBeNull();
  });
});

describe('serverCharts', () => {
  const detail = (host: string, p: Partial<HostDetail> = {}): HostDetail => ({ host, services: [], trendSource: 'system', now: { memTotalBytes: 32 }, trend: [{ bucket: 1, cpuPct: 5, memBytes: 6 }], ...p });
  const disks = { diskUsed: [ser('C:', 40), ser('D:', 80)] };
  it('çok sunucuda en dolu disk, tek sunucuda bütün diskler', () => {
    const two = serverCharts([{ host: 'w1', data: stack('w1', disks) }, { host: 'w2', data: stack('w2', disks) }],
      [{ host: 'w1', data: detail('w1') }, { host: 'w2', data: detail('w2') }], 'süreçler');
    expect(two.disk.map(s => s.groupKey[0])).toEqual(['w1 · D:', 'w2 · D:']);
    expect(two.cpu.map(s => s.groupKey[0])).toEqual(['w1', 'w2']);
    expect(two.totalMem).toBe(32);
    const one = serverCharts([{ host: 'w1', data: stack('w1', disks) }], [{ host: 'w1', data: detail('w1') }], 'süreçler');
    expect(one.disk.map(s => s.groupKey[0])).toEqual(['w1 · D:', 'w1 · C:']);
  });
  it('yalnız süreç ölçümü sunucunun toplamı gibi yazılmaz; okunamayan ve susan ayrı', () => {
    const c = serverCharts(
      [{ host: 'w1', data: stack('w1') }, { host: 'w2', data: null }, { host: 'w3', data: stack('w3') }],
      [{ host: 'w1', data: detail('w1', { trendSource: 'process', now: undefined }) }, { host: 'w2', data: detail('w2') }, { host: 'w3', data: detail('w3', { trend: [] }) }], 'süreçler');
    expect(c.cpu.map(s => s.groupKey[0])).toEqual(['w1 · süreçler', 'w2']);
    expect([c.unread, c.silent, c.totalMem]).toEqual([['w2'], ['w3'], undefined]);
  });
});

it('6 saatten uzun aralık kırpılır', () => {
  expect(hostWindowClipped({ from: 0, to: 6 * 3600e9 })).toBe(false);
  expect(hostWindowClipped({ from: 0, to: 24 * 3600e9 })).toBe(true);
});
