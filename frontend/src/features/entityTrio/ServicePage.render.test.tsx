// @vitest-environment jsdom
// Yeni servis sayfası (entityTrio) — v0.10.2718: sayfa EntityViewGate üzerinden, anahtar AÇIK
// çizilir. Klasik sayfa da bağlıdır: bir parça tek görünüme eklenirse burada düşer.
// Sahte olan yalnız AĞ ve ağır gövdeler (grafik / harita). Adlar sentetik.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, Suspense } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

type Stub = (...a: unknown[]) => unknown;
const m = vi.hoisted(() => {
  // uPlot modül yüklenirken okur.
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { stub: {} as Record<string, Stub>, calls: [] as { k: string; a: unknown[] }[], golden: 0 };
});
vi.mock('@/lib/api', async orig => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: new Proxy({}, { get: (_t, k: string) => async (...a: unknown[]) => { m.calls.push({ k, a }); return m.stub[k] ? m.stub[k](...a) : {}; } }),
}));
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/pages/service/Overview', async orig => ({
  ...(await orig<typeof import('@/pages/service/Overview')>()),
  ServiceOverview: () => { m.golden++; return <div data-testid="golden" />; },
}));
vi.mock('@/components/ServiceCatalogPill', () => ({ ServiceCatalogPill: () => null }));
vi.mock('@/components/coremetry/ServiceHealthcheck', () => ({ ServiceHealthcheckButton: () => null }));
vi.mock('@/components/coremetry/BrushCompare', () => ({ BrushCompare: () => <div data-testid="brush" /> }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => null }));
vi.mock('@/components/ServiceNeighbors', () => ({ ServiceNeighbors: () => null }));
vi.mock('@/components/coremetry/host/HostServerView', () => ({ HostServerView: ({ name }: { name: string }) => <div data-testid="host-page">{name}</div> }));

import { EntityViewGate } from '@/components/coremetry/EntityViewGate';
import { EntityTrioEnabledCtx } from '@/lib/entityView';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const EMPTY = { service: null, problems: [], operations: [], deploys: [], endpoints: [] };
const OP = { name: 'POST /orders', spanCount: 100, errorRate: 0, avgDurationMs: 5, p50DurationMs: 4, p95DurationMs: 8, p99DurationMs: 9, sparkline: [] };
const TRACED = { ...EMPTY, service: { name: 'branch-web', spanCount: 100, errorRate: 0 }, operations: [OP] };
const srv = (...hosts: string[]) => ({ service: 'branch-web', hosts, total: hosts.length });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const wait = async (n = 8) => { for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); }); };
async function mount(url: string): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><EntityTrioEnabledCtx.Provider value><BrowserRouter useTransitions={false}>
      <Suspense fallback={null}><EntityViewGate kind="service"><p>classic</p></EntityViewGate></Suspense>
    </BrowserRouter></EntityTrioEnabledCtx.Provider></QueryClientProvider>);
  });
  await vi.waitFor(() => { if (!host!.querySelector('[role="tablist"]')) throw new Error('tabs'); }, { timeout: 15_000 });
  await wait();
  return host;
}
const tabs = (el: HTMLElement) => [...el.querySelectorAll('[role="tab"]')].map(b => b.textContent);
const selected = (el: HTMLElement) => el.querySelector('[role="tab"][aria-selected="true"]')?.textContent;
const clickTab = async (el: HTMLElement, name: string) => {
  const t = [...el.querySelectorAll('[role="tab"]')].find(b => b.textContent === name) as HTMLElement;
  await act(async () => { t.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); t.click(); });
  await wait();
};
const defaults = (): Record<string, Stub> => ({
  serviceServers: () => srv(),
  serviceBundle: () => TRACED,
  problems: () => ({ items: [], total: 0 }),
  listSLOs: () => [],
  inbox: () => ({ items: [], total: 0, counts: {} }),
  anomalySilences: () => [],
  httpMetricsPromql: () => [],
  serviceMetricRED: () => ({ metricExists: true, series: { rate: [{ groupKey: [''], points: [{ time: 1, value: 2 }] }] } }),
  spanMetricBatch: () => ({ series: {} }),
  endpoints: () => ({ rows: [] }),
  anomalyEvents: () => ({ items: [] }),
  annotations: () => ({ items: [] }),
  servicePods: () => ({ pods: [], total: 0 }),
  serviceNeighbors: () => ({ upstream: [], downstream: [], upstreamTotal: 0, downstreamTotal: 0 }),
  serviceDBQueries: () => [],
  serviceOperations: () => [],
  exceptionGroups: () => ({ items: [], total: 0 }),
});
beforeEach(() => { m.stub = defaults(); m.calls = []; m.golden = 0; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('Sunucu sekmesi (H1)', () => {
  it('sıradan servis: sekme yok, Genel açılır', async () => {
    const el = await mount('/service?name=branch-web');
    expect(el.textContent).not.toContain('classic');
    expect(tabs(el)).not.toContain('Sunucu');
    expect(selected(el)).toBe('Genel');
    expect(el.querySelector('[data-testid="golden"]')).toBeTruthy();
  });
  it('sunucu olmayan serviste ?tab=server Genel e düşer', async () => {
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web&tab=server');
    expect(tabs(el)).not.toContain('Sunucu');
    expect(selected(el)).toBe('Genel');
  });
  it('trace i olmayan sunucu servisi Sunucu sekmesinde açılır; Genel seçimi adrese yazılır', async () => {
    m.stub.serviceServers = () => srv('win-host-01');
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web');
    expect(tabs(el).at(-1)).toBe('Sunucu');
    expect(selected(el)).toBe('Sunucu');
    expect(el.querySelector('[data-testid="host-page"]')?.textContent).toBe('win-host-01');
    expect(el.querySelector('[data-testid="service-no-traces"]')).toBeNull();
    expect(el.querySelector('[data-testid="brush"]')).toBeNull();
    await clickTab(el, 'Genel');
    expect(window.location.search).toContain('tab=overview');
    expect(selected(el)).toBe('Genel');
    expect(el.querySelector('[data-testid="service-no-traces"]')).toBeTruthy();
  });
  it('trace i olan sunucu servisi Genel de açılır; sekme orada ve ?tab=server yazar', async () => {
    m.stub.serviceServers = () => srv('win-host-01');
    const el = await mount('/service?name=branch-web');
    expect(selected(el)).toBe('Genel');
    await clickTab(el, 'Sunucu');
    expect(window.location.search).toContain('tab=server');
    expect(el.querySelector('[data-testid="host-page"]')).toBeTruthy();
  });
  it('eşleme okunamazsa sayfa olduğu gibi kalır', async () => {
    m.stub.serviceServers = () => { throw new Error('500'); };
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web');
    expect(selected(el)).toBe('Genel');
    expect(tabs(el)).not.toContain('Sunucu');
  });
});
