// @vitest-environment jsdom
// Yeni servis sayfası (entityTrio) — v0.10.2721: sayfa EntityViewGate üzerinden, anahtar AÇIK
// çizilir. Klasik sayfa da bağlıdır: bir parça tek görünüme eklenirse burada düşer.
// Sahte olan yalnız AĞ ve ağır gövdeler (grafik / harita). Adlar sentetik.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, Suspense, useEffect, type ReactNode } from 'react';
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
  return { stub: {} as Record<string, Stub>, calls: [] as { k: string; a: unknown[] }[], golden: 0, unread: [] as string[] };
});
vi.mock('@/lib/api', async orig => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: new Proxy({}, { get: (_t, k: string) => async (...a: unknown[]) => { m.calls.push({ k, a }); return m.stub[k] ? m.stub[k](...a) : {}; } }),
}));
vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/AuthProvider', async orig => ({
  ...(await orig<typeof import('@/components/AuthProvider')>()),
  useAuth: () => ({ user: { role: 'viewer' } }), useIncidentsEnabled: () => false,
}));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/pages/service/Overview', async orig => ({
  ...(await orig<typeof import('@/pages/service/Overview')>()),
  ServiceOverview: ({ lead, onUnread }: { lead?: ReactNode; onUnread?: (t: string[]) => void }) => {
    m.golden++;
    useEffect(() => { onUnread?.(m.unread); return () => onUnread?.([]); }, [onUnread]);
    return <div data-testid="golden">{lead}</div>;
  },
}));
vi.mock('@/pages/service/DetailsPropsStrip', () => ({ DetailsPropsStrip: () => null }));
vi.mock('@/components/ServiceCatalogPill', () => ({ ServiceCatalogPill: () => null }));
vi.mock('@/components/coremetry/ServiceHealthcheck', () => ({ ServiceHealthcheckButton: () => null }));
vi.mock('@/components/coremetry/BrushCompare', () => ({ BrushCompare: () => <div data-testid="brush" /> }));
vi.mock('@/components/MultiLineChart', () => ({ MultiLineChart: () => null }));
vi.mock('@/components/ServiceNeighbors', () => ({ ServiceNeighbors: () => null }));
vi.mock('@/components/coremetry/host/HostServerView', () => ({ HostServerView: ({ name }: { name: string }) => <div data-testid="host-page">{name}</div> }));

import { EntityViewGate } from '@/components/coremetry/EntityViewGate';
import { EntityTrioEnabledCtx } from '@/lib/entityView';

vi.setConfig({ testTimeout: 60_000 }); // bütün sayfa çiziliyor; yüklü makinede 5 sn yetmez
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
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><EntityTrioEnabledCtx.Provider value><BrowserRouter useTransitions={false}>
      <Suspense fallback={null}><EntityViewGate kind="service"><p>classic</p></EntityViewGate></Suspense>
    </BrowserRouter></EntityTrioEnabledCtx.Provider></QueryClientProvider>);
  });
  await vi.waitFor(() => { if (!host!.querySelector('[role="tablist"]')) throw new Error('tabs'); }, { timeout: 15_000 });
  await wait();
  return host;
}
// Sekme gövdesi ayrı parça (lazy): sabit süre yüklü makinede yetmez, gövde beklenir.
const hostBody = (el: HTMLElement) => vi.waitFor(async () => {
  await wait(1);
  const b = el.querySelector('[data-testid="host-page"]');
  if (!b) throw new Error('Sunucu gövdesi');
  return b;
}, { timeout: 15_000 });
// Sayaç (operasyon sayısı) addan ayrı okunur.
const nameOf = (b: Element) => { const c = b.cloneNode(true) as Element; c.querySelectorAll('.tab-count').forEach(x => x.remove()); return c.textContent; };
const tabs = (el: HTMLElement) => [...el.querySelectorAll('[role="tab"]')].map(nameOf);
const selected = (el: HTMLElement) => { const t = el.querySelector('[role="tab"][aria-selected="true"]'); return t ? nameOf(t) : undefined; };
const viewBtns = (el: HTMLElement) => [...el.querySelectorAll('.trio-views [role="radio"]')] as HTMLElement[];
const views = (el: HTMLElement) => viewBtns(el).map(nameOf);
const view = (el: HTMLElement) => viewBtns(el).filter(b => b.getAttribute('aria-checked') === 'true').map(nameOf)[0];
const clickView = async (el: HTMLElement, name: string) => { await act(async () => { viewBtns(el).find(b => nameOf(b) === name)!.click(); }); await wait(); };
const clickTab = async (el: HTMLElement, name: string) => {
  const t = [...el.querySelectorAll('[role="tab"]')].find(b => nameOf(b) === name) as HTMLElement;
  await act(async () => { t.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); t.click(); });
  await wait();
};
const defaults = (): Record<string, Stub> => ({
  serviceBacktrace: () => ({ service: 'branch-web', from: 0, to: 1, callers: [], services: [], truncated: false, totals: { calls: 0, errors: 0, services: 0, instances: 0, rows: 0 } }),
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
  serviceGitOps: () => ({ workloads: [], argo: { configured: false, apps: [] }, rollouts: { enabled: false, rows: [] } }),
  serviceOperations: () => [],
  exceptionGroups: () => ({ items: [], total: 0 }),
});
beforeEach(() => { m.stub = defaults(); m.calls = []; m.golden = 0; m.unread = []; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('Sunucu sekmesi (H1)', () => {
  it('sıradan servis: sekme yok, Genel açılır', async () => {
    const el = await mount('/service?name=branch-web');
    expect(el.textContent).not.toContain('classic');
    expect(tabs(el)).toEqual(['Genel', 'Operasyonlar', 'Metrik', 'Log', 'Problemler', 'İlişkiler', 'Altyapı']);
    expect(selected(el)).toBe('Genel');
    expect(el.querySelector('[data-testid="golden"]')).toBeTruthy();
    await clickTab(el, 'Altyapı');
    expect(views(el)).toEqual(["Pod'lar", 'GitOps']);
  });
  it('sunucu olmayan serviste ?tab=server Genel e düşer', async () => {
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web&tab=server');
    expect(views(el)).not.toContain('Sunucu');
    expect(selected(el)).toBe('Genel');
  });
  it('trace i olmayan sunucu servisi Sunucu sekmesinde açılır; Genel seçimi adrese yazılır', async () => {
    m.stub.serviceServers = () => srv('win-host-01');
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web');
    expect(views(el).at(-1)).toBe('Sunucu');
    expect([selected(el), view(el)]).toEqual(['Altyapı', 'Sunucu']);
    expect((await hostBody(el)).textContent).toBe('win-host-01');
    expect(el.querySelector('[data-testid="host-page"]')!.closest('.trio-tb--surface')).toBeTruthy(); // sayfa grisinde çıplak kalmaz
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
    await clickTab(el, 'Altyapı');
    await clickView(el, 'Sunucu');
    expect(window.location.search).toContain('tab=server');
    expect(await hostBody(el)).toBeTruthy();
  });
  it('eşleme okunamazsa sayfa olduğu gibi kalır', async () => {
    m.stub.serviceServers = () => { throw new Error('500'); };
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web');
    expect(selected(el)).toBe('Genel');
    expect(views(el)).not.toContain('Sunucu');
  });
});

describe('Yedi sekme + alt görünümler', () => {
  const q = () => new URLSearchParams(window.location.search);
  const click = async (b: HTMLElement) => { await act(async () => { b.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); b.click(); }); await wait(); };

  it.each([
    ['', 'Genel', undefined], ['overview', 'Genel', undefined], ['bilinmeyen', 'Genel', undefined], ['operations', 'Operasyonlar', undefined],
    ['problems', 'Problemler', undefined], ['details', 'Metrik', 'Servis'], ['metrics', 'Metrik', 'Servis'], ['http', 'Metrik', 'HTTP/GRPC'],
    ['messaging', 'Metrik', 'Mesajlaşma'], ['logs', 'Log', undefined], ['relations', 'İlişkiler', 'Liste'], ['topology', 'İlişkiler', 'Topoloji'],
    ['backtrace', 'İlişkiler', 'Backtrace'], ['infra', 'Altyapı', "Pod'lar"], ['pods', 'Altyapı', "Pod'lar"], ['gitops', 'Altyapı', 'GitOps'],
  ])('eski ?tab=%s → %s · %s', async (tab, main, sub) => {
    const el = await mount(`/service?name=branch-web${tab ? `&tab=${tab}` : ''}`);
    expect([selected(el), view(el)]).toEqual([main, sub]);
  });
  it('L1: ?op= süzgeci açıkken Metrik ve alt görünümleri açılır; yenilenen adres Metrik te kalır, dönüşte süzgeç geri gelir', async () => {
    const el = await mount('/service?name=branch-web&tab=operations&op=POST%20%2Forders');
    await clickTab(el, 'Metrik');
    expect([selected(el), view(el), q().get('tab'), q().get('op')]).toEqual(['Metrik', 'Servis', 'details', null]);
    const copied = window.location.pathname + window.location.search;
    await clickView(el, 'HTTP/GRPC');
    expect([selected(el), q().get('tab')]).toEqual(['Metrik', 'http']);
    await clickView(el, 'Mesajlaşma');
    expect(view(el)).toBe('Mesajlaşma');
    await clickTab(el, 'Operasyonlar');
    expect([selected(el), q().get('op'), q().get('opkeep')]).toEqual(['Operasyonlar', 'POST /orders', null]);
    act(() => root?.unmount()); host?.remove();
    const again = await mount(copied);
    expect([selected(again), view(again)]).toEqual(['Metrik', 'Servis']);
    await clickTab(again, 'Operasyonlar');
    expect(q().get('op')).toBe('POST /orders');
  });
  it('L1: dışarıdan gelen eski ?tab=details&op= bağlantısı operasyona gider; sonra Metrik e geçilebilir', async () => {
    const el = await mount('/service?name=branch-web&tab=details&op=POST%20%2Forders');
    expect([selected(el), q().get('tab')]).toEqual(['Operasyonlar', 'operations']);
    await clickTab(el, 'Metrik');
    expect([selected(el), view(el)]).toEqual(['Metrik', 'Servis']);
  });
  it('L2: etkin ana sekmeye tık ilk alt görünüme döner; zaten oradaysa adres değişmez', async () => {
    const el = await mount('/service?name=branch-web&tab=gitops');
    await clickTab(el, 'Altyapı');
    expect([view(el), q().get('tab')]).toEqual(["Pod'lar", 'infra']);
    const n = window.history.length;
    await clickTab(el, 'Altyapı');
    expect(window.history.length).toBe(n);
  });
  it('L3: operasyon sayısı her sekmeden görünür; Problem sayacı kırmızı kalır', async () => {
    m.stub.problems = () => ({ items: [{ id: 'p', ruleId: 'r', ruleName: 'Kural', severity: 'critical', service: 'branch-web', status: 'open', metric: 'error_rate', value: 6, threshold: 5, startedAt: Date.now() * 1e6 }], total: 1 });
    const el = await mount('/service?name=branch-web&tab=logs');
    expect(tabs(el).slice(0, 2)).toEqual(['Genel', 'Operasyonlar']);
    const counted = [...el.querySelectorAll('.tab-count')];
    expect(counted.map(c => [nameOf(c.closest('[role="tab"]')!), c.textContent])).toEqual([['Operasyonlar', '1']]);
    expect(el.querySelector('[role="tab"] .trio-cnt')?.textContent).toBe('1');
  });
  it('alt görünüm: geçmişe yazılır, ok tuşu yalnız odağı taşır, yalnız seçilen çizilir', async () => {
    const el = await mount('/service?name=branch-web&tab=relations');
    const before = window.history.length;
    await act(async () => { viewBtns(el)[0].dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true })); });
    expect([view(el), window.history.length]).toEqual(['Liste', before]);
    await click(viewBtns(el)[1]);
    expect([view(el), window.history.length]).toEqual(['Topoloji', before + 1]);
    expect(el.querySelector('[data-testid="golden"]')).toBeNull();
  });

  // Operatör 2027-01-01: sağ uçtaki düğmeler fark edilmedi; şeridin hemen altında. Görünümsüz sekmede boş satır yok.
  it('alt görünümler sekme şeridinin hemen altında; görünümü olmayan sekmede satır yok', async () => {
    const el = await mount('/service?name=branch-web&tab=gitops');
    expect(el.querySelector('.trio-tabs')!.nextElementSibling!.className).toBe('trio-views');
    expect([selected(el), view(el)]).toEqual(['Altyapı', 'GitOps']);
    await clickTab(el, 'Problemler');
    expect(el.querySelector('.trio-views')).toBeNull();
  });
});

describe('Sekme üstündeki görünüm listesi (operatör 2027-01-02)', () => {
  const tab = (el: HTMLElement, name: string) => [...el.querySelectorAll('[role="tab"]')].find(b => nameOf(b) === name) as HTMLElement;
  const menus = () => [...document.querySelectorAll('[role="menu"]')] as HTMLElement[];
  const items = () => [...document.querySelectorAll('[role="menuitemradio"]')] as HTMLElement[];
  const pass = (ms: number) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
  // React pointerenter'ı pointerover'dan üretir; jsdom'da PointerEvent olmayabilir.
  const hover = async (e: HTMLElement, pointerType = 'mouse') => {
    const ev = new MouseEvent('pointerover', { bubbles: true, relatedTarget: document.body });
    Object.defineProperty(ev, 'pointerType', { value: pointerType });
    await act(async () => { e.dispatchEvent(ev); });
    await pass(180);
  };
  const key = (e: HTMLElement, k: string) => act(async () => { e.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })); });

  it('üç sekme listelenir, tek tıkla alt görünüm açılır, açık olan işaretlidir', async () => {
    const el = await mount('/service?name=branch-web');
    expect([...el.querySelectorAll('[role="tab"][aria-haspopup="menu"]')].map(nameOf)).toEqual(['Metrik', 'İlişkiler', 'Altyapı']);
    const want: Record<string, string[]> = { Metrik: ['Servis', 'HTTP/GRPC', 'Mesajlaşma'], 'İlişkiler': ['Liste', 'Topoloji', 'Backtrace'], 'Altyapı': ["Pod'lar", 'GitOps'] };
    for (const [name, list] of Object.entries(want)) {
      await hover(tab(el, name));
      expect(menus()).toHaveLength(1);
      expect(items().map(i => i.textContent)).toEqual(list);
    }
    await hover(tab(el, 'İlişkiler'));
    const n = window.history.length;
    await act(async () => { items()[2].click(); });
    await wait();
    expect([selected(el), view(el), window.history.length, menus().length]).toEqual(['İlişkiler', 'Backtrace', n + 1, 0]);
    await hover(tab(el, 'İlişkiler'));
    expect(items().map(i => i.getAttribute('aria-checked'))).toEqual(['false', 'false', 'true']);
  });
  it('dokunmada liste açılmaz; sekmeye tık eskisi gibi ilk görünümü açar', async () => {
    const el = await mount('/service?name=branch-web');
    await hover(tab(el, 'Metrik'), 'touch');
    expect(menus()).toHaveLength(0);
    await clickTab(el, 'Metrik');
    expect([selected(el), view(el)]).toEqual(['Metrik', 'Servis']);
  });
  it('klavye: Aşağı ok açar ve listeye girer, Esc kapatıp sekmeye döner', async () => {
    const el = await mount('/service?name=branch-web&tab=infra');
    const t = tab(el, 'Altyapı');
    await act(async () => { t.focus(); });
    await key(t, 'ArrowDown');
    await pass(20);
    expect(document.activeElement?.textContent).toBe("Pod'lar");
    await key(document.activeElement as HTMLElement, 'ArrowDown');
    expect(document.activeElement?.textContent).toBe('GitOps');
    await key(document.activeElement as HTMLElement, 'Escape');
    await pass(20);
    expect([menus().length, document.activeElement === t, view(el)]).toEqual([0, true, "Pod'lar"]);
  });
});

describe('Okunamayan bölümler (H4, H5)', () => {
  const line = (el: HTMLElement) => el.querySelector('[data-testid="service-failed"]');
  const boom = () => { throw new Error('500'); };

  it('hepsi okunduysa satır yok; gerçek boş "yok" der', async () => {
    m.stub.serviceBundle = () => EMPTY;
    const el = await mount('/service?name=branch-web');
    expect(line(el)).toBeNull();
    expect(el.textContent).toContain('Açık Problem yok');
    expect(el.querySelector('[data-testid="service-no-traces"]')).toBeTruthy();
  });
  it('Problem listesi okunamazsa başlık "Açık Problem yok" demez', async () => {
    m.stub.problems = boom;
    const el = await mount('/service?name=branch-web');
    expect(line(el)?.textContent).toContain('Problem durumu');
    expect(el.textContent).not.toContain('Açık Problem yok');
    expect(el.textContent).toContain('Problem durumu okunamadı');
  });
  it('operasyonlar okunamazsa "trafik yok" / "operasyon görülmedi" yazmaz', async () => {
    m.stub.serviceBundle = () => ({ ...EMPTY, failed: ['operations'] });
    const el = await mount('/service?name=branch-web&range=15m');
    expect(line(el)?.textContent).toMatch(/^Okunamadı:operasyonlar/);
    expect(el.textContent).not.toMatch(/trafik yok|operasyon görülmedi|operasyon yok/);
    expect(el.textContent).toContain('Serviste veri olmadığı anlamına gelmez');
    expect(el.querySelector('[data-testid="service-no-traces"]')).toBeNull();
  });
  it('endpoint okuması düşünce kart "okunamadı" der, operasyonlara düşmez', async () => {
    m.stub.serviceBundle = () => ({ ...TRACED, failed: ['endpoints'] });
    const el = await mount('/service?name=branch-web');
    expect(line(el)?.textContent).toMatch(/^Okunamadı:endpoint listesi/);
    expect(el.textContent).toContain('Top endpoints');
    const card = [...el.querySelectorAll('h3')].find(h => h.textContent === 'Top endpoints')!.closest('.card')!;
    expect(card.textContent).toContain('Serviste veri olmadığı anlamına gelmez');
  });
  it('paket hiç okunamazsa sayfa ayakta kalır, üç bölümü de yazar', async () => {
    m.stub.serviceBundle = boom;
    const el = await mount('/service?name=branch-web');
    expect(line(el)?.textContent).toContain('servis özeti, operasyonlar, endpoint listesi');
    expect(line(el)!.querySelector('.trio-pstrip__s')).toBeNull(); // tek satıra kırpan sınıf: adlar okunmaz kalırdı
  });
  it('pod listesi okunamazsa "veri yok" demez', async () => {
    m.stub.servicePods = boom;
    const el = await mount('/service?name=branch-web');
    expect(line(el)?.textContent).toMatch(/^Okunamadı:pod listesi/);
    expect(el.textContent).not.toContain('Bu aralıkta pod görülmedi');
    expect(el.textContent).toContain('Serviste veri olmadığı anlamına gelmez');
  });
  it('okunamayan karo satırda adıyla; başka sekmede yazılmaz', async () => {
    m.unread = ['errorRate'];
    const el = await mount('/service?name=branch-web');
    expect(line(el)?.textContent).toMatch(/^Okunamadı:hata oranı/);
    await clickTab(el, 'İlişkiler');
    expect(line(el)).toBeNull();
  });
  it('ölçülemeyen süre varken düz "anomali yok" demez; pencere dışındaki aralık görünmez', async () => {
    const at = Math.floor(Date.now() / 1000);
    m.stub.mlMeasureGaps = () => ({ gaps: [
      { detector: 'svc_error_rate', from: at - 900, to: at - 300 },
      { detector: 'svc_response_time', from: at - 40 * 86400, to: at - 39 * 86400 },
    ] });
    const el = await mount('/service?name=branch-web&tab=problems');
    await vi.waitFor(() => expect(el.textContent).toContain('hata oranı ölçülemedi'), { timeout: 15_000 });
    expect(el.textContent).toContain('Ölçülebilen sürede anomali yok');
    expect(el.textContent).not.toContain('Bu pencerede anomali yok');
    expect(el.textContent).not.toContain('yanıt süresi ölçülemedi');
  });
  it('anomaliler okunamazsa "anomali yok" demez', async () => {
    m.stub.anomalyEvents = boom;
    const el = await mount('/service?name=branch-web&tab=problems');
    expect(line(el)?.textContent).toMatch(/^Okunamadı:anomaliler/);
    expect(el.textContent).not.toContain('Bu pencerede anomali yok');
  });
  it('"Yeniden dene" yalnız düşeni yeniden okur; okununca satır kalkar', async () => {
    m.stub.servicePods = boom;
    const el = await mount('/service?name=branch-web');
    m.stub.servicePods = () => ({ pods: [], total: 0 });
    const bundles = m.calls.filter(c => c.k === 'serviceBundle').length;
    await act(async () => { line(el)!.querySelector('button')!.click(); });
    await wait();
    expect(line(el)).toBeNull();
    expect(m.calls.filter(c => c.k === 'serviceBundle').length).toBe(bundles);
  });
});

describe('Gereksiz okuma yok', () => {
  const read = (k: string) => m.calls.filter(c => c.k === k).length;
  const promql = () => m.calls.filter(c => c.k === 'httpMetricsPromql').length;
  let seen: ((e: { isIntersecting: boolean }[]) => void)[] = [];
  beforeEach(() => {
    seen = [];
    vi.stubGlobal('IntersectionObserver', class { constructor(cb: (e: { isIntersecting: boolean }[]) => void) { seen.push(cb); } observe() {} disconnect() {} unobserve() {} });
  });
  afterEach(() => { vi.unstubAllGlobals(); });

  it('Genel: servis RED seti ve endpoint listesi okunmaz, sorgu kartı ekrana gelince okunur', async () => {
    const el = await mount('/service?name=branch-web');
    expect(el.querySelector('[data-testid="golden"]')).toBeTruthy();
    expect([read('serviceRedFamily'), read('serviceMetricRED'), read('endpoints'), promql(), read('serviceDBQueries')]).toEqual([0, 0, 0, 0, 0]);
    await act(async () => { seen.forEach(cb => cb([{ isIntersecting: true }])); });
    await wait();
    expect(read('serviceDBQueries')).toBe(1);
  });
  it('Metrik sekmesi servis RED setini okur', async () => {
    await mount('/service?name=branch-web&tab=metrics');
    expect(read('serviceMetricRED')).toBeGreaterThan(0);
  });
  it('İlişkiler sekmesi endpoint sayısını okur', async () => {
    await mount('/service?name=branch-web&tab=relations');
    expect(read('endpoints') + promql()).toBeGreaterThan(0);
  });
  it('Yığın menüsü açılınca endpoint sayısı okunur', async () => {
    const el = await mount('/service?name=branch-web');
    const before = read('endpoints') + promql();
    const btn = [...el.querySelectorAll('button')].find(b => b.textContent?.startsWith('Yığın')) as HTMLElement;
    await act(async () => { btn.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    await wait();
    expect(read('endpoints') + promql()).toBeGreaterThan(before);
  });
});

describe('Üst şerit (H12, H13)', () => {
  const DAY = 86_400e9;
  const now = Date.now() * 1e6;
  const prob = (id: string, severity: string, startedAt: number, ruleId = `rule-${id}`) =>
    ({ id, ruleId, ruleName: `Kural ${id}`, severity, service: 'branch-web', status: 'open', metric: 'error_rate', value: 6, threshold: 5, startedAt });
  const item = (id: string, priority: string, startedAt: number, ruleId = `rule-${id}`) => ({
    id: `problem:${id}`, kind: 'problem', source: 'Alert rule', priority, priorityReason: '', severity: 'warning', service: 'branch-web',
    title: `Kural ${id}`, startedAt, lastSeen: startedAt, status: 'open', problem: { id, ruleId, metric: 'error_rate', value: 6, threshold: 5 },
  });
  const rows = (el: HTMLElement) => [...el.querySelectorAll('.svc-att-row')] as HTMLAnchorElement[];

  it('eski P1, yeni P3 ün üstünde; satır Problem e gider; SLO satır değil sayı', async () => {
    m.stub.problems = () => ({ items: [prob('yeni', 'info', now - 60e9), prob('eski', 'critical', now - 3 * DAY)], total: 2 });
    m.stub.inbox = () => ({ items: [item('s1', 'P1', now, 'slo:a:critical'), item('eski', 'P1', now - 3 * DAY), item('yeni', 'P3', now - 60e9)], total: 3, counts: { anomaly: 2 } });
    const el = await mount('/service?name=branch-web');
    expect(rows(el).map(r => r.querySelector('.svc-att-name')?.textContent)).toEqual(['Kural eski', 'Kural yeni']);
    expect(rows(el)[0].getAttribute('href')).toContain('eski');
    expect(el.querySelector('.svc-att-head')?.textContent).toContain('SLO burn-rate 1 uyarı');
    expect(el.querySelector('.trio-pstrip')).toBeNull();
  });
  it('Inbox okunamazsa yedek liste de önceliğe göre', async () => {
    m.stub.problems = () => ({ items: [prob('yeni', 'warning', now - 60e9), prob('eski', 'critical', now - 3 * DAY)], total: 2 });
    m.stub.inbox = () => { throw new Error('500'); };
    const el = await mount('/service?name=branch-web');
    expect(rows(el).map(r => r.querySelector('.svc-att-name')?.textContent)).toEqual(['Kural eski', 'Kural yeni']);
  });
  it('şerit Problemler sekmesinde de bir kez; Genel den SLO bağlantısı tabloya iner', async () => {
    m.stub.inbox = () => ({ items: [item('s1', 'P1', now, 'slo:a:critical')], total: 1, counts: {} });
    m.stub.listSLOs = () => [{ id: 'a', name: 'Erişim', service: 'branch-web', target: 0.99 }];
    const scrolled: string[] = [];
    Element.prototype.scrollIntoView = function () { scrolled.push(this.id); };
    const el = await mount('/service?name=branch-web');
    const link = el.querySelector('.svc-att-thin a') as HTMLAnchorElement;
    await act(async () => { link.click(); });
    await wait();
    expect(selected(el)).toMatch(/^Problemler/);
    expect(window.location.hash).toBe('#svc-slos');
    expect(scrolled).toContain('svc-slos');
    expect(el.querySelector('#svc-slos')?.textContent).toContain('Erişim');
    expect(el.querySelectorAll('.svc-att-thin')).toHaveLength(1);
  });
});

describe('Servise süzülü anomaliler (H15)', () => {
  it('7 günlük aralık: sunucu servise süzer ve pencerenin başına kadar gider; süren eski anomali listede', async () => {
    const now = Date.now() * 1e6;
    m.stub.anomalyEvents = (_since, _limit, service) => ({ items: service === 'branch-web' ? [{
      id: 'a1', kind: 'trace_op', pattern: 'POST /orders', service: 'branch-web', status: 'active',
      startedAt: now - 9 * 86_400e9, lastSeen: now, peakRatio: 3, sampleMessage: '', occurrences: 4,
    }] : [], activeTotal: 0, clearedTotal: 0, truncated: false });
    const el = await mount('/service?name=branch-web&tab=problems&range=7d');
    const calls = m.calls.filter(c => c.k === 'anomalyEvents');
    expect(new Set(calls.map(c => JSON.stringify(c.a))).size).toBe(1);
    expect(calls[0].a[2]).toBe('branch-web');
    expect(parseInt(String(calls[0].a[0]))).toBeGreaterThanOrEqual(168);
    expect(el.textContent).not.toContain('Bu pencerede anomali yok');
    expect(el.textContent).toContain('POST /orders');
  });
  it('kısa aralık bugünkü gibi en az 24 saat okur', async () => {
    await mount('/service?name=branch-web&range=15m');
    expect(m.calls.find(c => c.k === 'anomalyEvents')?.a[0]).toBe('24h');
  });
});

describe('Genel sekmesinin cümleleri (D12)', () => {
  const grown = { ...OP, name: 'POST /orders', spanCount: 1000, avgDurationMs: 100, hasPrior: true, priorSpanCount: 100, priorAvgDurationMs: 100 };
  const line = (el: HTMLElement) => el.querySelector('[data-testid="top-increase"]');
  it('"Önceki pencere" açıkken en çok artan operasyon, kendi satırına bağlantıyla', async () => {
    m.stub.serviceOperations = () => [grown];
    const el = await mount('/service?name=branch-web&compare=prior&range=1h');
    expect(line(el)?.textContent).toContain('en çok artan operasyon: POST /orders (+1,');
    const u = new URL(line(el)!.querySelector('a')!.href);
    expect([u.searchParams.get('op'), u.searchParams.get('name')]).toEqual(['POST /orders', 'branch-web']);
  });
  it('adreste başka ?op= varken bağlantı cümledeki operasyonu açar; cluster seçiliyken kapsamı yazar', async () => {
    m.stub.serviceOperations = () => [grown];
    const el = await mount('/service?name=branch-web&compare=prior&range=1h&op=GET%20%2Fa&cluster=cl-a');
    expect(new URL(line(el)!.querySelector('a')!.href).searchParams.getAll('op')).toEqual(['POST /orders']);
    expect(line(el)!.textContent).toContain("tüm cluster'lar).");
  });
  it('artış yoksa cümle yok; kıyas kapalıyken cümle yok, tablo işaretleri için tek istek', async () => {
    m.stub.serviceOperations = () => [{ ...grown, priorSpanCount: 5000 }];
    expect(line(await mount('/service?name=branch-web&compare=prior&range=1h'))).toBeNull();
    act(() => root!.unmount()); host!.remove(); m.calls = [];
    m.stub.serviceOperations = () => [grown];
    expect(line(await mount('/service?name=branch-web&range=1h'))).toBeNull();
    expect(m.calls.filter(c => c.k === 'serviceOperations')).toHaveLength(1);
  });
  const nbs = () => ({ upstream: [{ id: 'a', name: 'web-bff', kind: 'service', calls: 62 }, { id: 'b', name: 'mobile-bff', kind: 'service', calls: 38 }], downstream: [], upstreamTotal: 2, downstreamTotal: 0 });
  it('çağıran satırı; ortam seçiliyken kapsamını yazar', async () => {
    m.stub.serviceNeighbors = nbs;
    const el = await mount('/service?name=branch-web&range=1h&env=prod');
    expect(el.querySelector('[data-testid="callers"]')?.textContent)
      .toBe('2 servis çağırıyor (tüm ortamlar); en çok çağıran web-bff (çağrı payı %62). İlişkiler →');
  });
  it('uzun süre açık sayfada bugünün geçmiş aralığına geçilince satır kalkar', async () => {
    m.stub.serviceNeighbors = nbs;
    const t0 = Date.now();
    const el = await mount('/service?name=branch-web&range=1h');
    expect(el.querySelector('[data-testid="callers"]')).toBeTruthy();
    vi.useFakeTimers({ toFake: ['Date'], now: t0 + 4 * 3600_000 });
    try {
      window.history.pushState(null, '', `/service?name=branch-web&range=custom:${t0 + 3600_000}-${t0 + 5400_000}`);
      await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
      await wait();
      expect(el.querySelector('[data-testid="callers"]')).toBeNull();
    } finally { vi.useRealTimers(); }
  });
  it('geçmiş aralıkta satır yok (okuma hep şu anda biter)', async () => {
    m.stub.serviceNeighbors = nbs;
    const el = await mount('/service?name=branch-web&range=custom:1700000000000-1700003600000');
    expect(el.querySelector('[data-testid="callers"]')).toBeNull();
  });
});
