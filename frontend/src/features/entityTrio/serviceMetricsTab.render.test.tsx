// @vitest-environment jsdom
// Servis › Metrics sekmesinin bölüm sırası ve istekleri: Windows sunucusundaki servis onaylı düzende
// (docs/frontend/mockups/windows-servis-metrikleri.html), Kubernetes / Linux / karma servis eskisi gibi.
// Sahte olan yalnız AĞ ve ağır gövdeler. Adlar sentetik.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, Suspense } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

type Stub = (...a: unknown[]) => unknown;
const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, onchange: null,
    addListener: () => {}, removeListener: () => {},
    addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
  })) as unknown as typeof window.matchMedia;
  return { stub: {} as Record<string, Stub>, calls: [] as { k: string; a: unknown[] }[], clusters: {} as object };
});
vi.mock('@/lib/api', async orig => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: new Proxy({}, { get: (_t, k: string) => async (...a: unknown[]) => { m.calls.push({ k, a }); return m.stub[k] ? m.stub[k](...a) : {}; } }),
}));
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/AuthProvider', async orig => ({
  ...(await orig<typeof import('@/components/AuthProvider')>()),
  useAuth: () => ({ user: { role: 'viewer' } }), useAuthRole: () => 'viewer', useIncidentsEnabled: () => false,
}));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/pages/service/Overview', async orig => ({ ...(await orig<typeof import('@/pages/service/Overview')>()), ServiceOverview: () => null }));
vi.mock('@/pages/service/DetailsPropsStrip', () => ({ DetailsPropsStrip: () => <i data-testid="b-props" /> }));
vi.mock('@/pages/service/ServiceRuntimeSection', () => ({ default: () => <i data-testid="b-runtime" /> }));
vi.mock('@/pages/service/DetailsMetricsSection', () => ({
  useDetailsMetricPanels: () => ({ panels: [{}], isLoading: false }), DetailsMetricsSection: () => <i data-testid="b-metrics" />,
}));
vi.mock('@/pages/service/ServiceClusterBreakdown', () => ({ ServiceClusterBreakdown: () => <i data-testid="b-clusters" />, useServiceClusters: () => m.clusters }));
vi.mock('@/components/DBQueriesPanel', () => ({ DBQueriesPanel: () => <i data-testid="b-db" /> }));
vi.mock('@/components/DeployHistoryPanel', () => ({ DeployHistoryPanel: () => <i data-testid="b-deploys" /> }));
vi.mock('@/components/ServiceCatalogPill', () => ({ ServiceCatalogPill: () => null }));
vi.mock('@/components/coremetry/ServiceHealthcheck', () => ({ ServiceHealthcheckButton: () => null }));
vi.mock('@/components/coremetry/BrushCompare', () => ({ BrushCompare: () => null }));
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: ({ title }: { title: string }) => <i data-testid="b-red">{title}</i> }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: ({ series }: { series: { groupKey: string[] }[] }) => <i>{series.map(s => s.groupKey[0]).join('|')}</i> }));

import { EntityViewGate } from '@/components/coremetry/EntityViewGate';
import { EntityTrioEnabledCtx } from '@/lib/entityView';

vi.setConfig({ testTimeout: 60_000 });
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const NOW = Date.now();
const point = (value: number) => [{ time: NOW * 1e6, value }];
const stack = (host: string) => ({
  host, kind: 'iis', disks: [], diskIO: [], network: [], diskUsed: [{ groupKey: ['C:'], points: point(60) }],
  iis: {
    sites: [{ name: 'demo-web' }, { name: 'intranet' }], network: [], requests: [],
    pools: [{ name: 'demo-web', state: 'running', queue: 1, rejected: 3 }, { name: 'intranet', state: 'stopped', queue: 9, rejected: 99 }],
    connections: [{ groupKey: ['demo-web'], points: point(100) }, { groupKey: ['intranet'], points: point(7) }],
    rejectedPerMin: [{ groupKey: ['demo-web'], points: point(1) }],
  },
});
const detail = (host: string) => ({ host, services: [], trendSource: 'system', trend: [{ bucket: Math.floor(NOW / 1000), cpuPct: 30, memBytes: 1e9 }] });
const pods = (...names: string[]) => ({ pods: names.map(pod => ({ pod, cluster: '', namespace: '' })), total: names.length });
const on = (hosts: string[], os: string, instances = hosts) => {
  m.stub.entityNeighbours = () => ({ hosts: hosts.map(h => `host:${h}`) });
  m.stub.servicePods = () => pods(...instances);
  m.stub.serviceRuntime = () => ({ service: 'demo-web', language: 'dotnet', os });
};

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const wait = async (n = 12) => { for (let i = 0; i < n; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); }); };
const has = (el: HTMLElement, sel: string) => vi.waitFor(async () => { await wait(1); if (!el.querySelector(sel)) throw new Error(sel); }, { timeout: 15_000 });
async function mount(extra = ''): Promise<HTMLElement> {
  window.history.replaceState(null, '', `/service?name=demo-web&tab=metrics${extra}`);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><EntityTrioEnabledCtx.Provider value><BrowserRouter useTransitions={false}>
      <Suspense fallback={null}><EntityViewGate kind="service"><p>classic</p></EntityViewGate></Suspense>
    </BrowserRouter></EntityTrioEnabledCtx.Provider></QueryClientProvider>);
  });
  await has(host, '[data-testid="b-runtime"]');
  await wait();
  return host;
}
const SECTIONS = '[data-testid="b-red"], [id^="dtl-"], [data-testid="b-runtime"], [data-testid="svcwin-iis"], [data-testid="svcwin-events"], [data-testid="svcwin-host"]';
const order = (el: HTMLElement) => [...el.querySelectorAll<HTMLElement>(SECTIONS)].map(x => x.dataset.testid ?? x.id);
const reads = (k: string) => m.calls.filter(c => c.k === k).map(c => c.a[0]);
// 2027-01-02 onaylı örnek: Özellikler en altta, Rollout'lar kapalı bölümlerin ilki.
// Örnek: istek hızı paneli klasik düzende de var (karoda vardı, çizgisi yoktu).
const CLASSIC = ['b-red', 'b-red', 'b-red', 'b-runtime', 'dtl-metrics', 'dtl-db', 'dtl-clusters', 'dtl-runtime', 'dtl-endpoints', 'dtl-cosre-notes', 'dtl-props'];
const WINDOWS = ['b-red', 'b-red', 'b-red', 'svcwin-iis', 'svcwin-events', 'b-runtime', 'svcwin-host', 'dtl-db', 'dtl-props', 'dtl-metrics', 'dtl-endpoints', 'dtl-runtime', 'dtl-cosre-notes'];

beforeEach(() => {
  window.localStorage.clear();
  Element.prototype.scrollIntoView = () => {};
  m.calls = [];
  m.clusters = { data: { clusters: [] } };
  m.stub = {
    serviceServers: () => ({ service: 'demo-web', hosts: [], total: 0 }),
    serviceBundle: () => ({ service: { name: 'demo-web', spanCount: 1, errorRate: 0 }, problems: [], operations: [], deploys: [], endpoints: [] }),
    problems: () => ({ items: [], total: 0 }), listSLOs: () => [], inbox: () => ({ items: [], total: 0, counts: {} }),
    anomalySilences: () => [], anomalyEvents: () => ({ items: [] }), annotations: () => ({ items: [] }), httpMetricsPromql: () => [],
    serviceMetricRED: () => ({ metricExists: true, series: { rate: [{ groupKey: [''], points: [{ time: 1, value: 2 }] }] } }),
    spanMetricBatch: () => ({ series: {} }), endpoints: () => ({ rows: [] }),
    windowsEvents: () => ({ status: 'none', events: [] }), hostStack: h => stack(String(h)), hostDetail: h => detail(String(h)),
  };
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('Kubernetes düzeni', () => {
  it.each<[string, () => void]>([
    ['Kubernetes', () => on([], 'linux', ['demo-web-7c9'])],
    ['Linux sunucusu', () => on(['lin-demo-01'], 'linux')],
    ['karma: Windows sunucusu + pod', () => on(['win-demo-01'], 'windows', ['win-demo-01', 'demo-web-7c9'])],
  ])('%s: bölümler, sıra ve istekler', async (_n, setup) => {
    setup();
    const el = await mount('&server=lin-demo-01');
    expect(order(el)).toEqual(CLASSIC);
    expect(el.querySelector('[data-testid="svcwin-servers"]')).toBeNull();
    expect([...reads('hostStack'), ...reads('hostDetail'), ...reads('windowsEvents')]).toEqual([]);
  });
});

describe('Cluster kartı boş kalmaz', () => {
  const text = async (q: object) => {
    on([], 'linux', ['demo-web-7c9']);
    m.clusters = q;
    return (await mount()).querySelector<HTMLElement>('#dtl-clusters')!;
  };
  it('tek cluster: cümle ve bağlantı, tablo yok', async () => {
    const el = await text({ data: { clusters: [{ cluster: 'c-demo' }] } });
    expect(el.textContent).toContain("Servis tek cluster'da çalışıyor: c-demo.");
    expect(el.querySelector('a')?.getAttribute('href')).toContain('c-demo');
    expect(el.querySelector('[data-testid="b-clusters"]')).toBeNull();
  });
  it('cluster bilgisi yok: nedeni yazar', async () => {
    expect((await text({ data: { clusters: [] } })).textContent).toContain('cluster bilgisi yok');
  });
  it.each([['iki cluster', { data: { clusters: [{ cluster: 'a' }, { cluster: 'b' }] } }], ['okuma hatası', { isError: true }]])('%s: tablo', async (_n, q) => {
    expect((await text(q)).querySelector('[data-testid="b-clusters"]')).not.toBeNull();
  });
});

describe('Windows düzeni', () => {
  it('onaylı sıra; Cluster bölümü yok; yalnız bu servisin havuzu; sunucu başına çizgi', async () => {
    on(['win-demo-01', 'win-demo-02'], 'windows');
    const el = await mount();
    await has(el, '[data-testid="svcwin-iis-tiles"]');
    await has(el, '[data-testid="host-chart-svcwin-cpu"]');
    expect(order(el)).toEqual(WINDOWS);
    const tiles = el.querySelector('[data-testid="svcwin-iis-tiles"]')!.textContent;
    expect(tiles).toContain('Çalışıyor2 sunucuda da');
    expect(tiles).toContain('Açık bağlantı200');
    expect(tiles).toContain('Bekleyen istek2');
    expect(tiles).toContain('Reddedilen istek6');
    expect(el.querySelector('[data-testid="host-chart-svcwin-cpu"] i')?.textContent).toBe('win-demo-01|win-demo-02');
    expect(el.querySelector('[data-testid="host-chart-svcwin-disk"] i')?.textContent).toBe('win-demo-01 · C:|win-demo-02 · C:');
    expect(el.querySelector('[data-testid="b-props"]')).toBeNull(); // kapalı gelir
    expect(el.querySelector('[data-testid="svcwin-note"]')).toBeNull();
    expect(reads('hostStack')).toEqual(['win-demo-01', 'win-demo-02']);
    expect(reads('hostDetail')).toEqual(['win-demo-01', 'win-demo-02']);
  });

  it('sunucu seçilince adrese yazılır, yalnız o sunucu okunur; süzülemeyen bölümler söyler', async () => {
    on(['win-demo-01', 'win-demo-02'], 'windows');
    const el = await mount('&server=win-demo-02');
    await has(el, '[data-testid="host-chart-svcwin-cpu"]');
    expect(reads('hostStack')).toEqual(['win-demo-02']);
    expect(el.querySelector('[data-testid="host-chart-svcwin-cpu"] i')?.textContent).toBe('win-demo-02');
    // Site, runtime, veritabanı, kapalı bölümler.
    expect([...el.querySelectorAll('[data-testid="svcwin-note"]')].map(x => x.textContent)).toEqual(Array(4).fill('Sunucu seçimi burada geçerli değil: bütün sunucuların verisi.'));
    const radio = (label: string) => [...el.querySelectorAll<HTMLElement>('[data-testid="svcwin-servers"] [role="radio"]')].find(r => r.textContent === label)!;
    expect(radio('win-demo-02').getAttribute('aria-checked')).toBe('true');
    await act(async () => { radio('Hepsi').click(); });
    await wait();
    expect(window.location.search).not.toContain('server=');
    expect(window.location.search).toContain('tab=metrics');
    await act(async () => { radio('win-demo-01').click(); });
    await wait();
    expect(window.location.search).toContain('server=win-demo-01');
  });

  it('olaylar: havuz adlarıyla bir kez sorulur; üst cümle, "bu site" süzgeci, satır açılır', async () => {
    on(['win-demo-01', 'win-demo-02'], 'windows');
    const ev = (p: object) => ({ time: NOW * 1e6, host: 'win-demo-01', provider: 'P', eventId: 1, text: 'ham metin', belongs: true, pool: 'demo-web', ...p });
    m.stub.windowsEvents = () => ({ status: 'ok', events: [ev({ kind: 'pool_crash' }), ev({ kind: 'service_crash', belongs: false, winService: 'Demo Backup' })] });
    const el = await mount();
    await has(el, '[data-testid="svcwin-incident"]');
    expect(m.calls.filter(c => c.k === 'windowsEvents').map(c => c.a[0])).toEqual([expect.objectContaining({ hosts: ['win-demo-01', 'win-demo-02'], pools: ['demo-web'], service: 'demo-web' })]);
    const box = el.querySelector<HTMLElement>('[data-testid="svcwin-events"]')!;
    expect(box.querySelectorAll('li')).toHaveLength(1);
    expect(box.textContent).not.toContain('ham metin');
    await act(async () => { box.querySelector<HTMLElement>('li button')!.click(); });
    expect(box.textContent).toContain('ham metin');
    await act(async () => { [...box.querySelectorAll<HTMLElement>('[role="radio"]')][1].click(); });
    expect(box.querySelectorAll('li')).toHaveLength(2);
  });

  it.each([['off', 'sunucu logları kapalı'], ['degraded', 'Olaylar okunamadı'], ['none', 'önemli olay yok'], ['no_table', 'henüz hazır değil']])('olay durumu %s düz cümleyle', async (status, text) => {
    on(['win-demo-01'], 'windows');
    m.stub.windowsEvents = () => ({ status, events: [] });
    const el = await mount();
    await vi.waitFor(async () => { await wait(1); if (!el.querySelector('[data-testid="svcwin-events"]')?.textContent?.includes(text)) throw new Error(text); }, { timeout: 15_000 });
    expect(el.querySelector('[data-testid="svcwin-incident"]')).toBeNull();
  });

  it('5 ten çok sunucu: ilk 5 i okunur ve söylenir', async () => {
    on(['w1', 'w2', 'w3', 'w4', 'w5', 'w6', 'w7'], 'windows');
    const el = await mount();
    await has(el, '[data-testid="host-chart-svcwin-cpu"]');
    expect(reads('hostStack')).toEqual(['w1', 'w2', 'w3', 'w4', 'w5']);
    expect(reads('hostDetail')).toHaveLength(5);
    expect(el.querySelector('[data-testid="svcwin-servers"]')?.textContent).toContain('7 sunucudan ilk 5 tanesi gösteriliyor');
  });

  it('IIS i olmayan sunucuda IIS bölümü yok; tek sunucuda seçici yok; os.type gelmese de tanınır', async () => {
    on(['win-demo-01'], '');
    m.stub.hostStack = h => ({ ...stack(String(h)), kind: 'windows', iis: undefined });
    const el = await mount();
    await has(el, '[data-testid="host-chart-svcwin-cpu"]');
    expect(order(el)).toEqual(WINDOWS.filter(x => x !== 'svcwin-iis'));
    expect(el.querySelector('[data-testid="svcwin-servers"]')).toBeNull();
    expect(reads('hostStack')).toEqual(['win-demo-01']);
  });

  it('okunamayan sunucu adıyla yazılır', async () => {
    on(['win-demo-01', 'win-demo-02'], 'windows');
    m.stub.hostStack = h => { if (h === 'win-demo-02') throw new Error('500'); return stack(String(h)); };
    const el = await mount();
    await vi.waitFor(async () => { await wait(1); if (!el.textContent?.includes('IIS ölçümü okunamadı: win-demo-02')) throw new Error('not'); }, { timeout: 15_000 });
    expect(el.textContent).toContain('Sunucu ölçümlerinin tamamı okunamadı: win-demo-02');
  });

  it.each([['#deploys', 'b-deploys'], ['#dtl-props', 'b-props'], ['#dtl-metrics', 'b-metrics']])('%s çapası kapalı bölümü açar', async (hash, body) => {
    on(['win-demo-01'], 'windows');
    const el = await mount(hash);
    await has(el, '[data-testid="svcwin-host"]');
    await has(el, `[data-testid="${body}"]`);
  });
});
