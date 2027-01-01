// @vitest-environment jsdom
// enginePanelRefresh — 2026-12-18 (Databases tur 1, D7 düzeltmesi).
//
// /database artık global oto-yenilemede: her tikte `range` aynı içerikle YENİ
// kimlik alır. Motor panelleri (Oracle / Postgres / MySQL / Redis + drill
// modalı) React Query kullanmıyor; tikte veriyi silip Spinner'a düşmemeli ve
// geç gelen eski yanıt yenisini ezmemeli. Gerçek değişimde (instance ya da
// pencere içeriği) eskisi gibi Spinner.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { TimeRange } from '@/lib/types';

const pending: { resolve: (v: unknown) => void }[] = [];
vi.mock('@/lib/api', () => ({
  api: {
    serviceNames: () => Promise.resolve([]),
    redisMetrics: vi.fn(() => new Promise(res => { pending.push({ resolve: res }); })),
  },
}));

import { RedisPanel } from './RedisPanel';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
let host: HTMLDivElement | null = null;
let root: Root | null = null;
function render(instance: string, range: TimeRange) {
  if (!host) {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  }
  act(() => { root!.render(<QueryClientProvider client={qc}><MemoryRouter><RedisPanel instance={instance} range={range} /></MemoryRouter></QueryClientProvider>); });
  return host;
}
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); host = null; root = null; pending.length = 0;
});
const spinning = (el: HTMLElement) => el.querySelector('.spinner') !== null;
const failed = (el: HTMLElement) => /Receiver metrics query failed/.test(el.textContent ?? '');

describe('motor paneli oto-yenileme tiki', () => {
  it('aynı içerikli yeni range kimliği: Spinner yok, önceki sonuç kalır', async () => {
    const el = render('cache-0', { preset: '1h' });
    expect(spinning(el)).toBe(true);
    await act(async () => { pending[0].resolve(null); });
    expect(failed(el)).toBe(true);
    render('cache-0', { preset: '1h' }); // tik: yeni nesne, aynı içerik
    expect(pending).toHaveLength(2); // yine de yeniden okur
    expect(spinning(el)).toBe(false);
    expect(failed(el)).toBe(true);
  });

  it('geç gelen eski yanıt yeni yanıtı ezmez', async () => {
    const el = render('cache-0', { preset: '1h' });
    render('cache-0', { preset: '1h' });
    expect(pending).toHaveLength(2);
    await act(async () => { pending[1].resolve(null); });
    expect(failed(el)).toBe(true);
    await act(async () => { pending[0].resolve({ status: 'up', clients: { connected: 1, blocked: 0 } }); });
    expect(failed(el)).toBe(true);
  });

  it('gerçek değişim (pencere ya da instance) eskisi gibi Spinner gösterir', async () => {
    const el = render('cache-0', { preset: '1h' });
    await act(async () => { pending[0].resolve(null); });
    render('cache-0', { preset: '6h' });
    expect(spinning(el)).toBe(true);
    await act(async () => { pending[1].resolve(null); });
    render('cache-1', { preset: '6h' });
    expect(spinning(el)).toBe(true);
  });
});
