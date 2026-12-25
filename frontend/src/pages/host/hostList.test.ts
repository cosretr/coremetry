import { describe, it, expect } from 'vitest';
import type { HostKind, HostRow } from '@/lib/types';
import { readUrlParams, writeUrlParams } from '@/lib/urlParams';
import { buildHostRows } from './hostRows';
import { indexProblems } from './hostAttention';
import { rowAttention } from './hostListAttention';
import { activeFilters, filterHosts, holdOrder, hostFacets, HOSTS_URL_SPEC, NO_FILTER, sortHosts, type HostFilter } from './hostList';

const TO = 1_000_000e9;
const host = (name: string, p: Partial<HostRow> = {}): HostRow => ({ host: name, services: ['shop-web'], cpuPct: 5, hasCpu: true, memBytes: 0, memPct: 0, up: true, lastSeen: TO, ...p });
const pod = (h: string, node: string): HostKind => ({ host: h, podMatches: 1, pod: { clusterId: 'c1', cluster: 'kume-a', namespace: 'shop', name: h, node } });
const rows = buildHostRows({
  hosts: [
    host('cart-1', { services: ['shop-cart'], cpuPct: 10, memBytes: 500 }),
    host('cart-2', { services: ['shop-cart'], cpuPct: 90, memBytes: 900, memPct: 20, memLimitBytes: 4500 }),
    host('linux-03', { up: false, cpuPct: 99, memPct: 99, memBytes: 99 }),
    host('batch-01', { cpuPct: 30, memBytes: 700, memPct: 60, memTotalBytes: 1200, hostLevel: true }),
    host('mystery', { cpuPct: 0, hasCpu: false }),
  ],
  attention: [], kinds: [pod('cart-1', 'worker-07'), pod('cart-2', 'worker-03'), { host: 'linux-03', osType: 'linux' }, { host: 'batch-01', osText: 'Red Hat Enterprise Linux 8.9' }],
  clusters: [{ id: 'c1', name: 'kume-a', nodes: [{ cluster: 'kume-a', node: 'worker-07', cpuCores: 1, cpuPct: 47, memBytes: 1, memPct: 57, memCapacityBytes: 2, ready: 'true', diskUsedPct: 91 }] }],
  clustersRead: true, kindsRead: true, lang: 'tr',
});
const ix = indexProblems([]);
const att = new Map(rows.map(r => [r.key, rowAttention(r, ix, { attentionRead: true, problems: 'read' }, TO, 'tr')]));
const names = (r: { host: string }[]) => r.map(x => x.host);
const f = (p: Partial<HostFilter>): HostFilter => ({ ...NO_FILTER, ...p });

describe('süzgeç', () => {
  it.each<[string, Partial<HostFilter>, string[]]>([
    ['her kelime geçmeli: node üstündeki servis', { q: 'cart worker-07' }, ['cart-1']],
    ['namespace', { q: 'SHOP cart-2' }, ['cart-2']],
    ['cluster', { cluster: 'kume-a' }, ['cart-1', 'cart-2', 'worker-07']],
    ['işletim sistemi aranır', { q: 'rhel' }, ['batch-01']],
    ['tür', { kind: 'server' }, ['linux-03', 'batch-01']],
    ['belli değil', { kind: 'unk' }, ['mystery']],
    ['dikkat isteyen', { att: true }, ['linux-03', 'worker-07']],
    ['veri göndermeyen', { silent: true }, ['linux-03']],
    ['ipucundaki açıklama aranmaz', { q: 'belli değil' }, []],
  ])('%s', (_n, p, want) => expect(names(filterHosts(rows, f(p), att))).toEqual(want));

  it('sayılar kendi süzgecini saymaz', () => {
    const c = hostFacets(rows, f({ kind: 'server' }), att, ['kume-b']);
    expect(c).toMatchObject({ all: 6, kind: { pod: 2, node: 1, server: 2, unk: 1 }, att: 1, silent: 1, clusters: ['kume-a', 'kume-b'] });
    expect(hostFacets(rows, f({ att: true }), att, []).kind).toEqual({ pod: 0, node: 1, server: 1, unk: 0 });
    expect(activeFilters(f({ q: 'x', att: true, cluster: 'kume-a' }))).toBe(2);
  });
});

describe('sıra', () => {
  const cols = [
    { id: 'attention', label: '', sortValue: (r: (typeof rows)[number]) => att.get(r.key)!.rank },
    { id: 'host', label: '', sortValue: (r: (typeof rows)[number]) => r.host },
  ];
  it('dikkat isteyen üstte, içinde CPU; susmuş host’un eski CPU’su sayılmaz', () => {
    expect(names(sortHosts(rows, cols, { id: 'attention', dir: 'desc' }))).toEqual(['worker-07', 'linux-03', 'cart-2', 'batch-01', 'cart-1', 'mystery']);
  });
  it('kullanıcının sırası kazanır', () => {
    expect(names(sortHosts(rows, cols, { id: 'host', dir: 'asc' }))[0]).toBe('batch-01');
  });
  it('bellek: yüzdeliler, yalnız miktarlılar, verisizler; iki yönde de', () => {
    expect(names(sortHosts(rows, cols, { id: 'memPct', dir: 'desc' }))).toEqual(['batch-01', 'worker-07', 'cart-2', 'cart-1', 'linux-03', 'mystery']);
    expect(names(sortHosts(rows, cols, { id: 'memPct', dir: 'asc' }))).toEqual(['cart-2', 'worker-07', 'batch-01', 'cart-1', 'linux-03', 'mystery']);
  });
  it('eldeki sıra korunur, yeni satır sona eklenir, giden düşer', () => {
    const [a, b, c, d] = rows;
    const held = holdOrder([d, c, a], [a.key, b.key, c.key]);
    expect(names(held.rows)).toEqual(names([a, c, d]));
    expect(held.changed).toBe(true);
    expect(holdOrder([a, b], [a.key, b.key]).changed).toBe(false);
  });
});

it('URL: paylaşılan görünüm geri okunur; bozuk değer varsayılan, yabancı param durur', () => {
  const sp = writeUrlParams(new URLSearchParams('range=1h&s_hosts=cpuPct.desc'), HOSTS_URL_SPEC, f({ q: 'cart', kind: 'pod', att: true, cluster: 'kume-a' }));
  expect(sp.toString()).toBe('range=1h&s_hosts=cpuPct.desc&q=cart&kind=pod&att=1&cluster=kume-a');
  expect(readUrlParams(sp, HOSTS_URL_SPEC)).toEqual(f({ q: 'cart', kind: 'pod', att: true, cluster: 'kume-a' }));
  expect(readUrlParams(new URLSearchParams('kind=x&att=9'), HOSTS_URL_SPEC)).toEqual(NO_FILTER);
});
