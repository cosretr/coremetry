import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/lib/api';
import { spanHosts, spanHotspotsTitleKey } from './spans';

afterEach(() => vi.unstubAllGlobals());

describe("span → profil pod eşlemesi", () => {
  it('pod adı ve sunucu adı, tekrarsız; bilgi yoksa boş', () => {
    expect(spanHosts({ hostName: 'dugum', resourceAttributes: { 'k8s.pod.name': 'pod-1' } })).toEqual(['pod-1', 'dugum']);
    expect(spanHosts({ hostName: 'pod-1', resourceAttributes: { 'k8s.pod.name': 'pod-1' } })).toEqual(['pod-1']);
    expect(spanHosts({ hostName: '', resourceAttributes: null })).toEqual([]);
  });

  it('istek host parametresini taşır, bilgi yoksa eski istek aynen kalır', async () => {
    const urls: string[] = [];
    vi.stubGlobal('fetch', vi.fn(async (u: string) => { urls.push(String(u)); return new Response('null', { status: 200, headers: { 'Content-Type': 'application/json' } }); }));
    await api.profilesForSpan('svc', 1, 2);
    await api.spanHotspots('svc', 1, 2, 10, ['a b', 'c'], { spanId: 's1', traceId: 't1' });
    expect(urls[0]).toMatch(/end=2$/);
    expect(urls[1]).toMatch(/top=10&host=a%20b&host=c&spanId=s1&traceId=t1$/);
  });

  it('başlık eşleşmenin kapsamını söyler', () => {
    const marked = { attributes: { 'pyroscope.profile.id': 'a1' } };
    expect(spanHotspotsTitleKey('span', marked)).toBe('trace.prof.span');
    expect(spanHotspotsTitleKey('trace', {})).toBe('trace.prof.trace');
    expect(spanHotspotsTitleKey('window', marked)).toBe('trace.prof.windowNoSample');
    expect(spanHotspotsTitleKey('window', { attributes: null })).toBe('trace.prof.window');
  });
});
