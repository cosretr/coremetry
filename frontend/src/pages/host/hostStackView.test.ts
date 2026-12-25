// Sunucu sayfası, gelen metriğe göre (operatör 2026-12-25). Sentetik adlar.
import { describe, it, expect } from 'vitest';
import type { IISPool } from '@/lib/types';
import { directionSeries, eventLine, poolSince, shortList } from './hostStackView';

const pool = (name: string, state: IISPool['state'], more: Partial<IISPool> = {}): IISPool =>
  ({ name, state, sinceSec: null, sinceAtLeast: false, queue: null, oldestMs: null, rejected: null, ...more });

describe('cells', () => {
  it('poolSince marks a lower bound', () => {
    expect(poolSince(pool('p', 'stopped', { sinceSec: 3600, sinceAtLeast: true }), 'en')).toBe('> 1 h');
    expect(poolSince(pool('p', 'running'), 'en')).toBe('');
  });
  it('shortList / directionSeries', () => {
    expect(shortList(['a', 'b'])).toBe('a, b');
    expect(directionSeries([{ groupKey: ['read'], points: [] }, { groupKey: ['write'], points: [] }], 'en').map(s => s.groupKey[0])).toEqual(['Write', 'Read']);
  });
  it('eventLine reads the Windows event shape and plain text', () => {
    expect(eventLine({ body: '{"provider":{"name":"Disk"},"message":"low space"}', attributes: {} })).toEqual({ source: 'Disk', message: 'low space' });
    expect(eventLine({ body: 'plain', attributes: { 'provider.name': 'X' } })).toEqual({ source: 'X', message: 'plain' });
  });
});
