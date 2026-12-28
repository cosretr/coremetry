// @vitest-environment jsdom
// Servis sayfasının "Sunucu" sekmesi: görünür / görünmez, açılış sekmesi, birden
// çok sunucu. Sahte olan yalnız AĞ ve sayfanın ağır gövdeleri. Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ServiceServers } from '@/lib/types';

const m = vi.hoisted(() => {
  // uPlot modül yüklenirken okur.
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return {
    servers: null as unknown,
    serversGate: null as Promise<void> | null,
    serversCalls: 0,
    bundle: null as unknown,
    bundleGate: null as Promise<void> | null,
    overviews: [] as string[],
    hosts: [] as string[],
  };
});
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    serviceServers: async () => { m.serversCalls++; if (m.serversGate) await m.serversGate; if (!m.servers) throw new Error('500'); return m.servers; },
    serviceBundle: async () => { if (m.bundleGate) await m.bundleGate; return m.bundle; },
    listSLOs: async () => [],
    problems: async () => ({ items: [], total: 0, truncated: false }),
    hostProblems: async () => ({ items: [], truncated: false }),
    entity: async () => { throw new Error('404 not found'); },
    hostDetail: async (h: unknown) => { m.hosts.push(h as string); return { host: h, services: [], trend: [] }; },
    hostStack: async (h: unknown) => ({ host: h, kind: 'windows', service: 'branch-web', disks: [{ name: 'E:', usedPct: 88, freeBytes: 1, totalBytes: 8 }], diskIO: [], network: [] }),
    hostServices: async () => [],
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (...a: unknown[]) => (stub[k] ?? (() => Promise.resolve({})))(...a) }),
    isCanceled: () => false,
  };
});
vi.mock('@/lib/i18n', async (orig) => ({
  ...(await orig<typeof import('@/lib/i18n')>()),
  useLang: () => 'en' as const,
}));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('./service/Overview', () => ({ ServiceOverview: ({ service }: { service: string }) => { m.overviews.push(service); return <div data-testid="overview" />; } }));
vi.mock('./service/OperationsTable', () => ({ OperationsTable: () => <div data-testid="operations" /> }));
vi.mock('@/components/ServiceAttentionStrip', () => ({ ServiceAttentionStrip: () => null }));
vi.mock('@/components/ServiceCatalogPill', () => ({ ServiceCatalogPill: () => null }));
vi.mock('@/components/ServiceRuntimeBadge', () => ({ ServiceRuntimeBadge: () => null }));
vi.mock('@/components/coremetry/ServiceHealthcheck', () => ({ ServiceHealthcheckButton: () => null }));
vi.mock('@/components/coremetry/BrushCompare', () => ({ BrushCompare: () => null }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => null }));

import ServiceDetailPage from './Service';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const srv = (...hosts: string[]): ServiceServers => ({ service: 'branch-web', hosts, total: hosts.length });
const NO_TRACES = { service: null, problems: [], operations: [], deploys: [], endpoints: [] };
const TRACED = { ...NO_TRACES, service: { name: 'branch-web', spanCount: 10, errorRate: 0 }, operations: [{ name: 'op' }] };

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const wait = async () => { for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 10)); }); };
async function mount(url: string): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter useTransitions={false}><ServiceDetailPage /></BrowserRouter></QueryClientProvider>);
  });
  await wait();
  await vi.waitFor(() => { if (!host!.querySelector('[role="tablist"]')) throw new Error('tabs'); });
  return host;
}
const tabs = (el: HTMLElement) => [...el.querySelectorAll('[role="tab"]')].map(b => b.textContent);
const selected = (el: HTMLElement) => el.querySelector('[role="tab"][aria-selected="true"]')?.textContent;
const clickTab = async (el: HTMLElement, name: string) => {
  await act(async () => { ([...el.querySelectorAll('[role="tab"]')].find(b => b.textContent === name) as HTMLElement).click(); });
  await wait();
};

beforeEach(() => { m.servers = srv(); m.serversGate = null; m.serversCalls = 0; m.bundle = NO_TRACES; m.bundleGate = null; m.overviews = []; m.hosts = []; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('Service page: Server tab', () => {
  it('ordinary service: no tab, opens on Overview, one mapping request, no server reads', async () => {
    m.bundle = TRACED;
    const el = await mount('/service?name=branch-web');
    expect(tabs(el)).not.toContain('Server');
    expect(selected(el)).toBe('Overview');
    expect(m.serversCalls).toBe(1);
    expect(m.hosts).toEqual([]);
  });

  it('service without traces that is not a server: still Overview, also with ?tab=server', async () => {
    const el = await mount('/service?name=branch-web&tab=server');
    expect(tabs(el)).not.toContain('Server');
    expect(el.querySelector('[data-testid="overview"]')).toBeTruthy();
  });

  it('server service without traces opens on the Server tab with the server page body', async () => {
    m.servers = srv('win-host-01');
    const el = await mount('/service?name=branch-web');
    await vi.waitFor(() => expect(el.querySelector('[data-testid="host-page"]')).toBeTruthy());
    await wait();
    expect(tabs(el).at(-1)).toBe('Server');
    expect(selected(el)).toBe('Server');
    expect(el.querySelector('table[aria-label="Disks"] tbody tr')).toBeTruthy();
    expect(el.querySelector('a[href^="/entity?"]')?.textContent).toBe('win-host-01');
    // one server: no chooser; the "no traces" note belongs to the span tabs
    expect(el.querySelector('select')).toBeNull();
    expect(el.querySelector('[data-testid="service-no-traces"]')).toBeNull();
    // Overview stays reachable and shareable
    await clickTab(el, 'Overview');
    expect(window.location.search).toContain('tab=overview');
    expect(el.querySelector('[data-testid="overview"]')).toBeTruthy();
  });

  it('server service with traces keeps opening on Overview; the tab is there', async () => {
    m.servers = srv('win-host-01');
    m.bundle = TRACED;
    const el = await mount('/service?name=branch-web');
    expect(selected(el)).toBe('Overview');
    expect(m.hosts).toEqual([]);
    await clickTab(el, 'Server');
    expect(window.location.search).toContain('tab=server');
    expect(m.hosts).toEqual(['win-host-01']);
  });

  it('slow mapping never blocks the page: Overview is shown until it answers', async () => {
    let open = () => {};
    m.serversGate = new Promise<void>(r => { open = r; });
    m.servers = srv('win-host-01');
    const el = await mount('/service?name=branch-web');
    expect(el.querySelector('[data-testid="overview"]')).toBeTruthy();
    await act(async () => { open(); });
    await wait();
    expect(selected(el)).toBe('Server');
  });

  it('failed mapping: page as before', async () => {
    m.servers = null;
    const el = await mount('/service?name=branch-web');
    expect(selected(el)).toBe('Overview');
    expect(tabs(el)).not.toContain('Server');
  });

  it('several servers: chooser, URL state, unknown name falls back to the first', async () => {
    m.servers = srv('win-host-01', 'win-host-02');
    const el = await mount('/service?name=branch-web&tab=server&server=nope');
    expect(m.hosts).toEqual(['win-host-01']);
    const sel = el.querySelector('select')!;
    expect([...sel.options].map(o => o.value)).toEqual(['win-host-01', 'win-host-02']);
    await act(async () => { sel.value = 'win-host-02'; sel.dispatchEvent(new Event('change', { bubbles: true })); });
    await wait();
    expect(window.location.search).toContain('server=win-host-02');
    expect(m.hosts.at(-1)).toBe('win-host-02');
    act(() => root?.unmount()); host?.remove();
    m.hosts = [];
    await mount('/service?name=branch-web&tab=server&server=win-host-02');
    expect(m.hosts).toEqual(['win-host-02']);
  });

  // Sayfa içinde servis değişimi: bileşen yeniden kurulmaz.
  const switchTo = async (name: string) => {
    let open = () => {};
    m.bundleGate = new Promise<void>(r => { open = r; });
    await act(async () => {
      window.history.pushState(null, '', `/service?name=${name}`);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    await wait();
    return async () => { await act(async () => { open(); }); await wait(); };
  };

  it('switching to another server service never mounts Overview for it', async () => {
    m.servers = { ...srv('win-01'), service: 'win-01' };
    const el = await mount('/service?name=win-01');
    expect(selected(el)).toBe('Server');
    m.overviews = [];
    m.servers = { ...srv('win-02'), service: 'win-02' };
    const open = await switchTo('win-02');
    expect(selected(el)).toBe('Server');
    await open();
    expect(selected(el)).toBe('Server');
    expect(m.hosts.at(-1)).toBe('win-02');
    expect(m.overviews).toEqual([]);
  });

  it('switching to a server service that has traces ends on Overview without reading the server', async () => {
    m.servers = { ...srv('win-01'), service: 'win-01' };
    const el = await mount('/service?name=win-01');
    m.hosts = [];
    m.servers = srv('win-02');
    m.bundle = TRACED;
    await (await switchTo('branch-web'))();
    expect(selected(el)).toBe('Overview');
    expect(m.hosts).toEqual([]);
  });

  it('switching between ordinary services keeps Overview mounted, as before', async () => {
    m.bundle = TRACED;
    const el = await mount('/service?name=branch-web');
    m.servers = { service: 'orders-api', hosts: [], total: 0 };
    const open = await switchTo('orders-api');
    expect(el.querySelector('[data-testid="overview"]')).toBeTruthy();
    await open();
    expect(selected(el)).toBe('Overview');
  });

  it('cut-off list: says so and still opens a server outside the list', async () => {
    m.servers = { service: 'branch-web', hosts: ['win-host-01'], total: 300 };
    const el = await mount('/service?name=branch-web&tab=server&server=win-host-299');
    expect(m.hosts).toEqual(['win-host-299']);
    expect(el.textContent).toContain('first 1 of 300 servers');
    act(() => root?.unmount()); host?.remove();
    // toplam da kesik okumadan: alt sınır
    m.servers = { service: 'branch-web', hosts: ['win-host-01', 'win-host-02'], total: 1000, more: true };
    expect((await mount('/service?name=branch-web&tab=server')).textContent).toMatch(/first 2 of 1.?000\+ servers/);
  });
});
