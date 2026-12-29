// @vitest-environment jsdom
import { describe, it, expect, vi, beforeAll, afterAll } from 'vitest';

// routePrefetch — v0.10.2350: bağlantı hover'ı sayfa parçasıyla birlikte
// grafik parçasını (corePanelEntry) da bir kez ısıtır; ilk grafik seri
// indirme beklemez. Modüller sahte: yükleme sayısı fabrika çağrısıyla ölçülür.
const loads = vi.hoisted(() => ({ services: 0, traces: 0, chart: 0, logs: 0, hosts: 0 }));
vi.mock('@/pages/Services', () => { loads.services++; return {}; });
vi.mock('@/pages/Traces', () => { loads.traces++; return {}; });
vi.mock('@/pages/Logs', () => { loads.logs++; return {}; });
vi.mock('@/pages/Hosts', () => { loads.hosts++; return {}; });
vi.mock('@/components/chart/corePanelEntry', () => { loads.chart++; return {}; });

import { act, createElement } from 'react';
import { createRoot } from 'react-dom/client';
import { prefetchRoute, usePrefetchOnHover, PREFETCH_DWELL_MS } from './routePrefetch';

describe('prefetchRoute', () => {
  beforeAll(() => { vi.useFakeTimers(); });
  afterAll(() => { vi.useRealTimers(); });

  const flush = async () => { vi.runAllTimers(); await vi.dynamicImportSettled(); };

  it('sayfa parçasıyla birlikte grafik parçasını ısıtır', async () => {
    prefetchRoute('/services?x=1');
    await flush();
    expect(loads.services).toBe(1);
    expect(loads.chart).toBe(1);
  });

  it('grafik parçası bir kez ısıtılır; bilinmeyen rota hiçbir şey ısıtmaz', async () => {
    prefetchRoute('/traces');
    prefetchRoute('/services');
    prefetchRoute('/no-such-route');
    await flush();
    expect(loads.traces).toBe(1);
    expect(loads.services).toBe(1);
    expect(loads.chart).toBe(1);
  });
});

describe('usePrefetchOnHover', () => {
  beforeAll(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    vi.useFakeTimers();
  });
  afterAll(() => { vi.useRealTimers(); });

  it('150 ms duran imleç yalnız KODU indirir; üstünden geçmek ve ayrılmak indirmez', async () => {
    const fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
    document.body.innerHTML = '<a id="l" href="/logs"><span id="s">x</span></a><a id="h" href="/hosts">y</a><p id="o"></p>';
    const root = createRoot(document.createElement('div'));
    const Probe = () => { usePrefetchOnHover(); return null; };
    act(() => root.render(createElement(Probe)));
    const over = (id: string) => document.getElementById(id)!.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
    const settle = async (ms: number) => { await vi.advanceTimersByTimeAsync(ms); await vi.dynamicImportSettled(); };

    over('h'); await settle(PREFETCH_DWELL_MS - 1);
    over('o'); await settle(2000);
    expect(loads.hosts).toBe(0);

    over('l'); await settle(PREFETCH_DWELL_MS - 50);
    over('s'); await settle(50); // bağlantı içindeki hareket süreyi sıfırlamaz
    await settle(1000);
    expect(loads.logs).toBe(1);
    expect(fetchSpy).not.toHaveBeenCalled();
    act(() => root.unmount());
    vi.unstubAllGlobals();
  });
});
