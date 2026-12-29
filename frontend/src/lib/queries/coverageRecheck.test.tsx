// @vitest-environment jsdom
// "Yeniden denetle": refresh=1 gider, sonuç aynı sorgunun önbelleğine yazılır.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, expect, it, vi } from 'vitest';
import { useCoverageRecheck, useCoverageWorkloads } from './coverage';

const P = { cluster: 'c-1', q: 'web', offset: 0, limit: 200 };
afterEach(() => vi.unstubAllGlobals());

it('taze okuma ekrandaki listeyi değiştirir', async () => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  const urls: string[] = [];
  vi.stubGlobal('fetch', vi.fn(async (u: string) => {
    urls.push(String(u));
    return new Response(JSON.stringify({ items: [], total: /[?&]refresh=1/.test(String(u)) ? 7 : 1, offset: 0, limit: 200 }),
      { status: 200, headers: { 'Content-Type': 'application/json' } });
  }));
  let click = () => {};
  function Probe() {
    const q = useCoverageWorkloads(P);
    const r = useCoverageRecheck(P);
    click = () => r.mutate();
    return <span>{q.data?.total ?? '-'}</span>;
  }
  const host = document.createElement('div'); const root = createRoot(host);
  act(() => root.render(<QueryClientProvider client={new QueryClient()}><Probe /></QueryClientProvider>));
  await vi.waitFor(async () => { await act(async () => { await Promise.resolve(); }); expect(host.textContent).toBe('1'); });
  act(() => click());
  await vi.waitFor(async () => { await act(async () => { await Promise.resolve(); }); expect(host.textContent).toBe('7'); });
  expect(urls[0]).not.toContain('refresh');
  act(() => root.unmount());
});
