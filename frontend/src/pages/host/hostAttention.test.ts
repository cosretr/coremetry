import { describe, it, expect } from 'vitest';
import type { Problem } from '@/lib/types';
import { attentionNotes, isStale, openProblemsFor, STALE_AFTER_MS, type AttentionInput } from './hostAttention';

const NOW = 1_790_000_000_000;
const pool = (name: string, state: string) => ({ name, state });
const disk = (name: string, usedPct: number) => ({ name, usedPct });

describe('attentionNotes', () => {
  it.each<[string, Omit<AttentionInput, 'nowMs'>, string[]]>([
    ['hiçbir şey verilmedi', {}, []],
    ['denetlendi, sorun yok', { pools: [pool('a', 'running'), pool('b', 'idle')], disks: [disk('C:', 84.9)], node: { ready: 'true', pressure: [] }, lastSeenMs: NOW }, []],
    ['yalnız durmuş havuz', { pools: [pool('a', 'stopped'), pool('b', 'stopping'), pool('c', 'unknown')] }, ['pool_stopped:a']],
    ['sınır dahil, en dolu önce', { disks: [disk('C:', 85), disk('E:', 97)] }, ['disk_full:E:', 'disk_full:C:']],
    ['node hazır değil', { node: { ready: 'false' } }, ['node_not_ready:']],
    ['hazır bilgisi hiç yok', { node: {} }, []],
    ['baskı ve cordon', { node: { ready: 'true', pressure: ['DiskPressure'], unschedulable: true } }, ['node_pressure:DiskPressure', 'node_cordon:']],
    ['tam sınırda kesilmiş sayılmaz', { lastSeenMs: NOW - STALE_AFTER_MS }, []],
    ['veri kesildi', { lastSeenMs: NOW - STALE_AFTER_MS - 1 }, ['data_stopped:']],
    ['önem sırası', { pools: [pool('a', 'stopped')], disks: [disk('C:', 90)], node: { ready: 'false', unschedulable: true }, lastSeenMs: 1 },
      ['node_not_ready:', 'pool_stopped:a', 'data_stopped:', 'disk_full:C:', 'node_cordon:']],
  ])('%s', (_n, input, want) => {
    expect(attentionNotes({ ...input, nowMs: NOW }).map(n => `${n.kind}:${n.name ?? ''}`)).toEqual(want);
  });

  it('hazır olduğu bilinmeyen node uyarı, hazır olmayan hata', () => {
    expect(attentionNotes({ node: { ready: 'unknown' }, nowMs: NOW })[0].tone).toBe('warn');
    expect(attentionNotes({ node: { ready: 'false' }, nowMs: NOW })[0].tone).toBe('err');
  });
  it('gelecekteki damga (saat kayması) kesilmiş değil', () => expect(isStale(NOW + 60_000, NOW)).toBe(false));
});

describe('openProblemsFor', () => {
  const p = (id: string, o: Partial<Problem>) => ({ id, status: 'open', service: 'shop', ...o }) as Problem;
  it.each<[string, Problem, 'own' | 'inherited' | null]>([
    ['pod yazılı, bu pod', p('1', { pod: 'shop-0' }), 'own'],
    ['pod yazılı, öteki pod: servisi aynı olsa da değil', p('2', { pod: 'shop-1' }), null],
    ['servis problemi', p('3', {}), 'inherited'],
    ['başka servis', p('4', { service: 'pay' }), null],
    ['servis değil, veritabanı', p('5', { kind: 'db' }), null],
    ['kapanmış', p('6', { status: 'resolved' }), null],
  ])('%s', (_n, problem, want) => {
    const got = openProblemsFor([problem], { pods: ['shop-0'], services: ['shop'] });
    expect([got.own.length, got.inherited.length]).toEqual([want === 'own' ? 1 : 0, want === 'inherited' ? 1 : 0]);
  });
});
