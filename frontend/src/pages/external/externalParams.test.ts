import { describe, it, expect } from 'vitest';
import {
  pathTracesNarrowable, externalListPath, externalPathFocusHref,
  EXTERNAL_LIST_URL_SPEC, EXTERNAL_HOST_URL_SPEC,
} from './externalParams';
import { readUrlParams } from '@/lib/urlSchema';

// v0.10.2671 (External audit Dilim 4) — liste ve /external/host URL
// sözleşmesi. Geçersiz değer varsayılana düşer: sunucu önbellek anahtarına
// (external.go externalKey) sınırsız değer taşınmaz.

describe('URL şeması', () => {
  it('kapsam: varsayılan external; bozuk değer varsayılana düşer', () => {
    expect(readUrlParams(new URLSearchParams(''), EXTERNAL_LIST_URL_SPEC).scope).toBe('external');
    expect(readUrlParams(new URLSearchParams('scope=all'), EXTERNAL_LIST_URL_SPEC).scope).toBe('all');
    expect(readUrlParams(new URLSearchParams('scope=evil'), EXTERNAL_LIST_URL_SPEC).scope).toBe('external');
  });
  it('liste araması 200 bayt tavanı', () => {
    expect(readUrlParams(new URLSearchParams('q=pay'), EXTERNAL_LIST_URL_SPEC).q).toBe('pay');
    expect(readUrlParams(new URLSearchParams(`q=${'x'.repeat(201)}`), EXTERNAL_LIST_URL_SPEC).q).toBe('');
  });
  it('detay: tavan dışı değer varsayılana düşer', () => {
    const r = readUrlParams(new URLSearchParams(`host=h&method=${'X'.repeat(40)}&poff=99999&path=/a`), EXTERNAL_HOST_URL_SPEC);
    expect(r.host).toBe('h');
    expect(r.method).toBe('');
    expect(r.poff).toBe(0);
    expect(r.path).toBe('/a');
  });
  it('detay: geçerli metot ve ofset okunur', () => {
    const r = readUrlParams(new URLSearchParams('host=h&method=POST&poff=50&pq=v1'), EXTERNAL_HOST_URL_SPEC);
    expect([r.method, r.poff, r.pq, r.scope]).toEqual(['POST', 50, 'v1', 'external']);
  });
});

describe('kırıntı ve yol odağı', () => {
  it('liste yolu kapsamı taşır', () => {
    expect(externalListPath('external')).toBe('/external');
    expect(externalListPath('all')).toBe('/external?scope=all');
  });
  it('yol odağı: mevcut paramlar korunur, path eklenir; URL\'siz satır bağlantı değil', () => {
    const href = externalPathFocusHref('host=h&range=1h&method=GET', '/v1/a/{id}')!;
    const sp = new URLSearchParams(href.split('?')[1]);
    expect(href.startsWith('/external/host?')).toBe(true);
    expect([sp.get('host'), sp.get('range'), sp.get('method'), sp.get('path')]).toEqual(['h', '1h', 'GET', '/v1/a/{id}']);
    expect(externalPathFocusHref('host=h', '')).toBeUndefined();
    // v0.10.2689 — grup sayfası aynı üreticiyi kendi adresiyle kullanır.
    expect(externalPathFocusHref('group=rest', '/a', '/external/group')).toBe('/external/group?group=rest&path=%2Fa');
  });
});

describe('pathTracesNarrowable', () => {
  it.each([
    [{ path: '/v1/a', methods: ['GET', 'POST'] }, true],
    [{ path: '/v1/a' }, true],
    [{ path: '/pkg.Svc/Call', methods: ['grpc'] }, false],
    [{ path: '', methods: ['GET'] }, false],
  ])('%j → %s', (row, want) => expect(pathTracesNarrowable(row)).toBe(want));
});
