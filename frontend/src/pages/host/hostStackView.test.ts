// Sunucu sayfası, gelen metriğe göre (operatör 2026-12-25). Sentetik adlar.
import { describe, it, expect } from 'vitest';
import type { HostStack, IISPool } from '@/lib/types';
import { attentionText, attentionTone, directionSeries, eventLine, hostNotes, lastSum, poolSince, shortList } from './hostStackView';

const pool = (name: string, state: IISPool['state'], more: Partial<IISPool> = {}): IISPool =>
  ({ name, state, sinceSec: null, sinceAtLeast: false, queue: null, oldestMs: null, rejected: null, ...more });
const stack = (pools: IISPool[], disks: HostStack['disks'] = []): HostStack => ({
  host: 'win-01', kind: 'iis', disks, diskIO: [], network: [],
  iis: { sites: [], pools, requests: [], connections: [], rejectedPerMin: [], network: [] },
});

describe('hostNotes', () => {
  it('says nothing when nothing deviates', () => {
    expect(hostNotes(stack([pool('orders', 'running'), pool('idle', 'idle')], [{ name: 'C:', usedPct: 60, freeBytes: 1, totalBytes: 2 }]), 'en')).toEqual([]);
  });
  it('one stopped pool: name, how long, rejected requests; full disk after it', () => {
    const n = hostNotes(stack([pool('pay', 'stopped', { sinceSec: 960, rejected: 612 })], [{ name: 'E:', usedPct: 88, freeBytes: 1, totalBytes: 2 }]), 'en');
    expect(n.map(x => x.tone)).toEqual(['err', 'warn']);
    expect(n[0].text).toBe('Application pool pay is stopped (16 min). 612 requests were rejected in the selected window.');
    expect(n[1].text).toContain('E: is 88');
  });
  it('many stopped pools: one sentence, names cut', () => {
    const n = hostNotes(stack(['a', 'b', 'c', 'd', 'e'].map(x => pool(x, 'stopped'))), 'en');
    expect(n).toHaveLength(1);
    expect(n[0].text).toBe('5 application pools are stopped: a, b, c +2.');
  });
});

describe('cells', () => {
  it('poolSince marks a lower bound', () => {
    expect(poolSince(pool('p', 'stopped', { sinceSec: 3600, sinceAtLeast: true }), 'en')).toBe('> 1 h');
    expect(poolSince(pool('p', 'running'), 'en')).toBe('');
  });
  it('attention', () => {
    expect(attentionText([], 'en')).toBe('');
    expect(attentionTone([])).toBeUndefined();
    const disk = { kind: 'disk_full' as const, name: 'E:', pct: 88 };
    expect(attentionTone([disk])).toBe('warn');
    expect(attentionTone([disk, { kind: 'pool_stopped', name: 'pay' }])).toBe('err');
    expect(attentionText([{ kind: 'pool_stopped', name: 'pay' }, disk], 'en')).toMatch(/^pool pay stopped · disk E: 88/);
  });
  it('shortList / lastSum / directionSeries', () => {
    expect(shortList(['a', 'b'])).toBe('a, b');
    expect(lastSum([{ groupKey: ['a'], points: [] }])).toBeNull();
    expect(lastSum([{ groupKey: ['a'], points: [{ time: 1, value: 1 }, { time: 2, value: 5 }] }, { groupKey: ['b'], points: [{ time: 2, value: 2 }] }])).toBe(7);
    expect(directionSeries([{ groupKey: ['read'], points: [] }, { groupKey: ['write'], points: [] }], 'en').map(s => s.groupKey[0])).toEqual(['Write', 'Read']);
  });
  it('eventLine reads the Windows event shape and plain text', () => {
    expect(eventLine({ body: '{"provider":{"name":"Disk"},"message":"low space"}', attributes: {} })).toEqual({ source: 'Disk', message: 'low space' });
    expect(eventLine({ body: 'plain', attributes: { 'provider.name': 'X' } })).toEqual({ source: 'X', message: 'plain' });
  });
});
