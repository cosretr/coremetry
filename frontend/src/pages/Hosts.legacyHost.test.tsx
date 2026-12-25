// @vitest-environment jsdom
// /hosts?host=<ad> eski derin linki (çekmece kalktı, operatör 2026-12-16)
// host'un entity sayfasına replace ile yönlenir; range korunur.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>), hosts: async () => ({ hosts: [], total: 0, truncated: false }) } };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));

import HostsPage from './Hosts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); });

function Where() { const l = useLocation(); return <output data-testid="loc">{l.pathname + l.search}</output>; }

describe('/hosts?host= legacy deep link', () => {
  it('redirects to /entity?id=host:<name> keeping range', async () => {
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    await act(async () => {
      root!.render(
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter initialEntries={['/hosts?host=win-host-01&range=1h']}>
            <Routes>
              <Route path="/hosts" element={<HostsPage />} />
              <Route path="/entity" element={<Where />} />
            </Routes>
          </MemoryRouter>
        </QueryClientProvider>,
      );
    });
    expect(host.querySelector('[data-testid="loc"]')?.textContent).toBe('/entity?id=host%3Awin-host-01&range=1h');
  });
});
