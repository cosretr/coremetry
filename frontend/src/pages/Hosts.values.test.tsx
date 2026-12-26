// @vitest-environment jsdom
// 2026-12-25 — /hosts: metriği gelmeyen CPU / bellek "—" yazar, 0 yazmaz;
// gerçekten 0 ölçülen CPU 0% kalır.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const row = (host: string, p: object) => ({ host, services: ['svc'], cpuPct: 0, hasCpu: false, memBytes: 0, memPct: 0, up: true, lastSeen: 1, ...p });
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    hosts: async () => ({ hosts: [row('idle', { hasCpu: true, memBytes: 1024 }), row('unmeasured', {})], total: 2, truncated: false }),
    hostAttention: async () => [] } };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));

import HostsPage from './Hosts';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let el: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); el?.remove(); });

describe('/hosts değerleri', () => {
  it('ölçülmeyen değer "—", ölçülen 0 sayı', async () => {
    el = document.createElement('div');
    document.body.appendChild(el);
    root = createRoot(el);
    await act(async () => {
      root!.render(<QueryClientProvider client={new QueryClient()}><MemoryRouter><HostsPage /></MemoryRouter></QueryClientProvider>);
    });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    const cells = (h: string) => {
      const tr = [...el!.querySelectorAll('tbody tr')].find(x => x.querySelector('td')?.textContent === h)!;
      return [...tr.querySelectorAll('td')].slice(5, 7).map(td => td.textContent);
    };
    expect(cells('idle')).toEqual(['0% · from the app', '1 KiB · from the app']);
    expect(cells('unmeasured')).toEqual(['—', '—']);
  });
});
