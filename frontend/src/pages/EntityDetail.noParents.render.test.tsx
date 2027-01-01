// @vitest-environment jsdom
// Üst kaydı olmayan varlık (ör. dış host): sunucu `parents: null` dönerse sayfa
// çizilir, yalnız varlığın kendi adı yazılır (2027-01-02, "m is not iterable").
import { it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

vi.mock('@/lib/api', async (orig) => {
  const mod = await orig<typeof import('@/lib/api')>();
  const entity = { type: 'external', clusterId: '', id: 'ext:api.example.test', name: 'api.example.test', source: 'span',
    validFrom: '2026-12-01T00:00:00Z', firstSeen: '2026-12-01T00:00:00Z', lastSeen: '2026-12-20T00:00:00Z' };
  const stub: Record<string, () => Promise<unknown>> = {
    entityClusters: async () => ({ clusters: [] }),
    entity: async () => ({ entity, parents: null, children: {}, lifetimes: [], atMatch: true }),
  };
  return { ...mod, api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (async () => null) }) };
});
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
import EntityDetailPage from './EntityDetail';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); document.body.innerHTML = ''; });

it('parents null: sayfa çökmez, varlığın adı yazar', async () => {
  const el = document.createElement('div');
  document.body.appendChild(el);
  root = createRoot(el);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(
    <QueryClientProvider client={qc}><MemoryRouter initialEntries={['/entity?id=ext%3Aapi.example.test']}><EntityDetailPage /></MemoryRouter></QueryClientProvider>); });
  for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  expect(el.textContent).toContain('api.example.test');
});
