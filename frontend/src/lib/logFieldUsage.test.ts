// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { FIELD_USE_KEY, noteFieldUse, popularFields, readFieldUse, sampleFieldValues, seenFields } from './logFieldUsage';

beforeEach(() => {
  const store = new Map<string, string>();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => { store.set(k, v); },
    removeItem: (k: string) => { store.delete(k); }, clear: () => store.clear(), key: () => null, length: 0,
  });
});
const row = (attributes: Record<string, string>, resourceAttributes: Record<string, string> = {}, body = '') => ({ attributes, resourceAttributes, body });

describe('logFieldUsage', () => {
  it('sayaç artar, bozuk kayıt boş sayılır, tavanda yeni alan kalır', () => {
    noteFieldUse('pod'); noteFieldUse('pod'); noteFieldUse('');
    expect(readFieldUse()).toEqual({ pod: 2 });
    localStorage.setItem(FIELD_USE_KEY, '{bozuk');
    expect(readFieldUse()).toEqual({});
    localStorage.setItem(FIELD_USE_KEY, JSON.stringify(Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`f${i}`, 5]))));
    noteFieldUse('yeni');
    expect(Object.keys(readFieldUse())).toHaveLength(200);
    expect(readFieldUse().yeni).toBe(1);
  });
  it('popüler: çok kullanılan önce, en çok 10, bilinmeyen düşer, boşsa hazır liste', () => {
    expect(popularFields({ a: 1, b: 3, x: 9 }, ['d'], f => f !== 'x')).toEqual(['b', 'a']);
    expect(popularFields(Object.fromEntries(Array.from({ length: 15 }, (_, i) => [`f${i}`, i + 1])), [], () => true)).toHaveLength(10);
    expect(popularFields({ x: 9 }, ['d', 'x'], f => f !== 'x')).toEqual(['d']);
  });
  it('görülenler yalnız değeri olan alanlar; örnekler farklı ve sınırlı', () => {
    const rows = [row({ b: '1', bos: ' ' }, { host: 'h' }, 'ilk'), row({ b: '2' }, {}, 'iki'), row({ b: '2' }), row({ b: '3' }), row({ b: '4' })];
    expect(seenFields(rows)).toEqual(['b', 'host']);
    expect(sampleFieldValues(rows, 'b')).toEqual(['1', '2', '3']);
    expect(sampleFieldValues(rows, 'message')).toEqual(['ilk', 'iki']);
  });
});
