// @vitest-environment jsdom
// Bekleme dili: süzgeç / sıra değişince liste ve yan veriler yerinde kalır, hata gizlenmez.
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/lib/api';
import type { TimeRange } from '@/lib/types';
import { useServicesPage } from './useServicesPage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const H1 = { preset: '1h' } as TimeRange;
const H6 = { preset: '6h' } as TimeRange;
const setPage = () => {};
let page: ReturnType<typeof useServicesPage>;
function Probe({ range }: { range: TimeRange }) { page = useServicesPage(range, '', 0, setPage); return null; }

const row = (name: string, errorRate = 0) => ({ name, spanCount: 10, errorCount: 0, errorRate, p99DurationMs: 5 });
const resp = (...names: string[]) => ({ services: names.map(n => row(n)), hasMore: false, total: names.length });
let root: Root;
const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
const show = (range: TimeRange) => act(async () => root.render(
  <MemoryRouter initialEntries={['/services?src=span']}>
    <QueryClientProvider client={client}><Probe range={range} /></QueryClientProvider>
  </MemoryRouter>));
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 20)); });

let list: ReturnType<typeof vi.spyOn>;
beforeEach(async () => {
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('no network in test'))));
  list = vi.spyOn(api, 'servicesPage').mockResolvedValue(resp('checkout', 'cart') as never);
  vi.spyOn(api, 'servicesMetricRank').mockImplementation((...a) => (api.servicesPage as unknown as (...x: unknown[]) => never)(...a));
  vi.spyOn(api, 'serviceSparklines').mockResolvedValue({ checkout: [] } as never);
  vi.spyOn(api, 'servicesLastDeploy').mockResolvedValue({ enabled: false } as never);
  root = createRoot(document.createElement('div'));
  await show(H1);
  await settle();
});
afterEach(() => { act(() => root.unmount()); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('useServicesPage bekleme dili', () => {
  it('yeni istek sürerken satırlar ve mini grafikler durur, refreshing söyler', async () => {
    expect(Object.keys(page.sparklines)).toEqual(['checkout']);
    list.mockReturnValue(new Promise(() => {}) as never);
    await act(async () => page.setUf({ err: true }));
    await settle();
    expect(page.refreshing).toBe(true);
    expect(page.displayRows.map(r => r.name)).toEqual(['checkout', 'cart']);
    expect(Object.keys(page.sparklines)).toEqual(['checkout']);
  });
  it('aralık değişince eski aralığın eğrisi yeni sayıların yanında kalmaz', async () => {
    vi.spyOn(api, 'serviceSparklines').mockReturnValue(new Promise(() => {}) as never);
    await show(H6);
    await settle();
    expect(page.refreshing).toBe(false);
    expect(page.sparklines).toEqual({});
  });
  it('okuma hatası eski satırlarla örtülmez', async () => {
    list.mockRejectedValue(new Error('zaman aşımı'));
    await show(H6);
    await settle();
    expect(page.data).toBeNull();
    expect(page.loadErr).toBe('zaman aşımı');
  });
  it('gerçekten boş sonuç boş kalır', async () => {
    list.mockResolvedValue(resp() as never);
    await show(H6);
    await settle();
    expect(page.data).toEqual([]);
  });
});
