// Sunucu sayfası, gelen metriğe göre (operatör 2026-12-25). Sentetik adlar.
import { describe, it, expect } from 'vitest';
import type { IISPool } from '@/lib/types';
import { directionSeries, eventLine, poolSince, shortList, iisServiceName, iisServiceOf } from './hostStackView';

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
    const str = (key: string, StringValue: string) => ({ key, value: { Value: { StringValue } } });
    const stored = { values: [{ key: 'provider', value: { Value: { KvlistValue: { values: [str('name', 'Disk')] } } } }, str('message', 'low space')] };
    expect(eventLine({ body: JSON.stringify(stored), attributes: {} })).toEqual({ source: 'Disk', message: 'low space' });
    expect(eventLine({ body: 'plain', attributes: { 'provider.name': 'X' } })).toEqual({ source: 'X', message: 'plain' });
  });
});

describe('iisServiceOf — havuz / site adı ile servis adı', () => {
  it('ajanın ad kuralı (names.go plain)', () => {
    expect(iisServiceName('Sipariş  Havuzu')).toBe('siparis-havuzu');
    expect(iisServiceName('İade (v2)')).toBe('iade-v2');
    expect(iisServiceName('--')).toBe('');
  });
  it('yalnız bu sunucuda izlenen servise; yoksa bağlantı yok', () => {
    expect(iisServiceOf('Orders Pool', ['orders-pool', 'pay'])).toBe('orders-pool');
    expect(iisServiceOf('Default Web Site', ['orders-pool'])).toBeUndefined();
    expect(iisServiceOf('--', ['', 'x'])).toBeUndefined();
  });
});
