// @vitest-environment jsdom
// Pod sayfası (yeni görünüm) — mockup hostlar-sayfasi.html düzeni ve plan
// kuralları: TEK pod okunur (ilk 500'ün dışındaki pod bulunur), küme metriği
// yoksa uygulamanın ölçümü bunu söyleyerek çizilir, problem satırı hep durur,
// kapalı bölüm açılana dek okumaz. Sahte olan yalnız ağ. Adlar sentetik.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({ matches: false, media: q, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {}, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
  class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
  (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
});

const m = vi.hoisted(() => ({
  calls: [] as { name: string; args: unknown[] }[],
  charts: [] as { unit?: string; names: string[] }[],
  over: {} as Record<string, (...a: unknown[]) => unknown>,
}));
const GiB = 2 ** 30;
const POD = 'shop-checkout-7d9f-x2x4q';
const NOW = Date.now();
const iso = (agoMin: number) => new Date(NOW - agoMin * 60_000).toISOString();
const sec = (agoMin: number) => Math.floor(NOW / 1000 / 60) * 60 - agoMin * 60;

vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const real = mod.api as Record<string, unknown>;
  const api = new Proxy(real, {
    get: (_t, k: string) => (...a: unknown[]) => {
      m.calls.push({ name: k, args: a });
      const f = m.over[k];
      return f ? Promise.resolve().then(() => f(...a)) : Promise.resolve(undefined);
    },
  });
  return { ...mod, api };
});
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: (p: { title?: string }) => <div data-cpm={p.title ?? ''} /> }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: ({ series, unit }: { series: { groupKey: string[] }[]; unit?: string }) => { m.charts.push({ unit, names: series.map(s => s.groupKey[0]) }); return null; },
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/AuthProvider', async (orig) => ({ ...(await orig<typeof import('@/components/AuthProvider')>()), useAuth: () => ({ user: null }) }));
vi.mock('@/pages/pod/PodRuntimeSection', () => ({ default: () => <div data-testid="rt" /> }));

import EntityTrio from './index';
import { TR } from '@/lib/i18n.tr';

const podRec = (type: string, name: string, labels?: Record<string, string>) => ({
  type, clusterId: 'c-1', id: `${type}:c-1/shop/${name}`, namespace: 'shop', name, source: 'thanos', labels,
  validFrom: iso(4560), firstSeen: iso(4560), lastSeen: iso(1),
});
const APP = { service: 'shop-checkout', runtime: 'jvm', cpuPct: 12, cpuCount: 4, memBytes: 1.4 * GiB, heapBytes: 1.2 * GiB, nonHeapBytes: 0.2 * GiB, heapLimitBytes: 2 * GiB, lastSeen: (NOW - 20_000) * 1e6 };

function base(): Record<string, (...a: unknown[]) => unknown> {
  return {
    entityClusters: () => ({ clusters: [{ id: 'c-1', name: 'kume-a', spanClusterValue: 'kume-a' }] }),
    entityPaths: () => ({ paths: [{ reason: 'ok', clusterId: 'c-1' }] }),
    entityTrioPod: () => ({ stepSec: 300, services: [{ service: 'shop-checkout', spans: 600, errors: 0, avgMs: 20, firstSeen: iso(50), lastSeen: iso(0.3), node: '' }], buckets: [] }),
    servicePods: () => ({ pods: [{ pod: POD, namespace: 'shop', cluster: 'kume-a', spans: 600, errors: 0, avgMs: 20, p95Ms: 40, statusKnown: false }] }),
    problems: () => ({ items: [] }),
    annotations: () => [],
    entity: () => ({
      entity: podRec('pod', POD, { app: 'shop-checkout' }), parents: [podRec('workload', 'shop-checkout', { kind: 'Deployment' })], children: {}, lifetimes: [podRec('pod', POD)],
      node: 'node:c-1/worker-07', cluster: { id: 'c-1', name: 'kume-a' }, atMatch: true, containers: [],
      siblings: [podRec('pod', 'shop-checkout-7d9f-aaaaa'), podRec('pod', 'shop-checkout-7d9f-bbbbb')],
    }),
    entityContainers: () => ({ entity: '', containers: [{ name: 'app', ready: true, readyKnown: true, restarts: 0 }] }),
    clusterSources: () => ({ clusters: ['c-1'] }),
    clusterPods: (_c, _re, _ns, pod) => ({ cluster: 'c-1', count: 1, truncated: false,
      pods: pod === POD ? [{ cluster: 'c-1', namespace: 'shop', pod: POD, node: 'worker-07', cpuCores: 0.31, memBytes: 1.7 * GiB, memPct: 68, cpuPct: 31, phase: 'Running', restarts: 0, containers: 1, readyContainers: 1, netInBps: 900_000, netOutBps: 500_000 }] : [] }),
    clusterPodDetail: () => ({ trend: [{ bucket: sec(2), cpuCores: 0.3, memBytes: 1.6 * GiB }, { bucket: sec(1), cpuCores: 0.31, memBytes: 1.7 * GiB }] }),
    clusterPodResources: () => ({ cpu: [{ name: 'app', points: [{ bucket: sec(1), value: 0.29 }] }], mem: [{ name: 'app', points: [{ bucket: sec(1), value: 1.7 * GiB }] }], containers: [{ container: 'app', cpuLimitCores: 1, memLimitBytes: 2.5 * GiB }], running: ['app'] }),
    clusterPodThrottle: () => ({ series: [{ name: 'app', points: [{ bucket: sec(2), value: 0 }, { bucket: sec(1), value: 0 }] }], query: 'q' }),
    clusterPodMemoryTrend: () => ({ kind: 'growing', windowSec: 21600, fromBytes: 1.1 * GiB, toBytes: 1.7 * GiB, limitBytes: 2.5 * GiB, etaHours: 8, etaLimitBytes: 2.5 * GiB }),
    clusterPodSiblingsMemory: () => ({ workload: 'shop-checkout', pods: 2, count: 2, avg: [{ bucket: sec(2), value: 1.1 * GiB }, { bucket: sec(1), value: 1.1 * GiB }] }),
    clusterPodNetwork: () => ({ series: [{ name: 'in', points: [{ bucket: sec(2), value: 9e5 }, { bucket: sec(1), value: 9e5 }] }, { name: 'out', points: [{ bucket: sec(1), value: 5e5 }] }] }),
    hostAppUsage: () => ({ host: POD, services: [APP] }),
    hostDetail: () => ({ host: POD, trendSource: 'process', services: [], trend: [{ bucket: sec(2), cpuPct: 11, memBytes: 1.4 * GiB }, { bucket: sec(1), cpuPct: 12, memBytes: 1.4 * GiB }] }),
    serviceDeploys: () => [],
    environments: () => [],
  };
}

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const tick = (ms = 15) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
async function mount(url = `/pod?cluster=kume-a&namespace=shop&pod=${POD}&range=1h`, kind: 'pod' | 'endpoint' = 'pod') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}><EntityTrio kind={kind} /></MemoryRouter></QueryClientProvider>); });
  for (let i = 0; i < 25; i++) await tick();
  return host;
}
const count = (n: string) => m.calls.filter(c => c.name === n).length;
const text = (id: string) => host!.querySelector(`[data-testid="${id}"]`)?.textContent ?? '';
const open = async (title: string) => {
  const b = [...host!.querySelectorAll('button')].find(x => x.textContent?.trim() === title);
  expect(b, title).toBeTruthy();
  await act(async () => { b!.click(); });
  for (let i = 0; i < 4; i++) await tick();
};
beforeEach(() => { m.calls = []; m.charts = []; m.over = base(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('pod sayfası — küme metrikleri var', () => {
  it('yol, cümle, problem satırı, karolar ve bölüm sırası mockup gibi; "Giden" kartı yok', async () => {
    const el = await mount();
    expect(el.querySelector('.podst-path')?.textContent).toBe('Host’larClusterkume-aNodeworker-07NamespaceshopDeploymentshop-checkoutServisshop-checkout');
    expect(text('pod-lead')).toContain('Bellek en az 6 saattir durmadan artıyor');
    expect(text('pod-lead')).toContain("Aynı deployment'ın öteki 2 pod'u 1,1 GiB civarında.");
    expect(text('pod-problem-line')).toBe("Bu pod'un servisinde açık problem yok.");
    expect(text('pod-head')).toMatch(/^Dikkat · çalışıyor, 1\/1 konteyner hazır · 3 gün 4 saattir ayakta · son veri /);
    expect(text('pod-tiles')).toContain("1,7 GiBpodun sınırının %68'i");
    const all = el.textContent ?? '';
    const order = ['Kaynak kullanımı', "Bu pod'da çalışan servis", 'Konteynerler', 'Son olaylar', 'Ağ', 'Öteki 2 pod', 'Teknik ayrıntı', 'Bu pod için toplanmayanlar'];
    const at = order.map(x => all.lastIndexOf(x));
    expect(at.every(i => i >= 0), JSON.stringify(order.filter((_, i) => at[i] < 0))).toBe(true);
    expect([...at].sort((a, b) => a - b)).toEqual(at);
    expect(all).not.toContain('Dışarı çağrılar');
    // bellek grafiği önde; öteki pod'ların çizgisi içinde
    const mem = m.charts.find(c => c.unit === 'bytes')!;
    expect(mem.names).toEqual(['Bu pod', "Aynı deployment'ın öteki 2 pod'u, ortalama"]);
    expect(all).toContain('1,7 GiB / 2,5 GiB sınır');
    expect(all).toContain("JVM 1,4 GiB · podun 1,7 GiB'ının içinde");
  });

  // 2026-12-31 — geri bağlantısı eskiden düğme grubunun en sağındaydı (Traces'ten sonra).
  it("servisten gelince geri bağlantısı yolun solunda; düğme grubu Traces ile biter", async () => {
    const el = await mount(`/pod?cluster=kume-a&namespace=shop&pod=${POD}&range=1h&service=shop-checkout&tab=pods`);
    const back = el.querySelector('.podst-path')!.firstElementChild as HTMLAnchorElement;
    expect(back.textContent).toMatch(/^← /);
    expect(back.getAttribute('href')).toContain('/service?name=shop-checkout');
    expect(el.querySelector('.trio-eh__act')!.lastElementChild!.getAttribute('data-head')).toBe('traces');
  });

  it('TEK pod okunur: ilk 500 listesi istenmez, listede olmayan pod bulunur', async () => {
    await mount();
    const pods = m.calls.filter(c => c.name === 'clusterPods');
    expect(pods.length).toBe(1);
    expect(pods[0].args).toEqual(['c-1', undefined, undefined, POD]);
    expect(text('pod-lead')).not.toContain('bulunamadı');
  });

  it('kapalı bölümler açılana dek okumaz; açılınca ağ ve öteki podların listesi (aynı namespace)', async () => {
    const el = await mount();
    expect(count('clusterPodNetwork')).toBe(0);
    await open('Ağ');
    expect(count('clusterPodNetwork')).toBe(1);
    expect(m.charts.some(c => c.names.join() === 'Gelen,Giden')).toBe(true);
    await open('Öteki 2 pod');
    expect(m.calls.filter(c => c.name === 'clusterPods').at(-1)!.args).toEqual(['c-1', undefined, 'shop']);
    await open('JVM');
    expect(el.textContent).toContain('heap 1,2 + heap dışı 0,2 = JVM 1,4 GiB.');
    expect(el.textContent).not.toMatch(/havuz/i);
  });

  it('uygulamanın ölçümü bu podun yeriyle sorulur (aynı adlı pod karışmaz)', async () => {
    await mount();
    expect(m.calls.filter(c => c.name === 'hostAppUsage').at(-1)!.args[2]).toEqual({ cluster: 'c-1', namespace: 'shop' });
  });

  it('sınırı eksik konteyner varken podun yüzdesi yazılmaz; konteynerin kendi sınırına bakılır', async () => {
    m.over.clusterPodMemoryTrend = () => ({ kind: 'steady', windowSec: 21600 });
    const pt = (value: number) => [{ bucket: sec(1), value }];
    m.over.clusterPodResources = () => ({
      cpu: [{ name: 'app', points: pt(0.1) }], mem: [{ name: 'app', points: pt(1.6 * GiB) }, { name: 'proxy', points: pt(0.1 * GiB) }],
      containers: [{ container: 'app', cpuLimitCores: 1, memLimitBytes: 1.7 * GiB }], running: ['app', 'proxy'],
    });
    m.over.clusterPods = () => ({ cluster: 'c-1', count: 1, pods: [{ cluster: 'c-1', namespace: 'shop', pod: POD, cpuCores: 0.31, memBytes: 1.7 * GiB, memPct: 100, phase: 'Running', restarts: 0 }] });
    await mount();
    expect(text('pod-lead')).toMatch(/^app konteyneri kendi bellek sınırının %94'ünde\./);
    expect(text('pod-lead')).not.toContain('%100');
  });

  it('bir cluster hiç cevap vermese de bulunan pod ve çizgisi gelir', async () => {
    m.over.entityPaths = () => ({ paths: [] });
    m.over.entityClusters = () => ({ clusters: [] });
    m.over.clusterSources = () => ({ clusters: ['c-1', 'c-2'] });
    const found = m.over.clusterPods;
    m.over.clusterPods = (...a) => (a[0] === 'c-2' ? new Promise(() => {}) : found(...a));
    await mount();
    expect(text('pod-lead')).toContain('Bellek en az 6 saattir');
    expect(m.charts.some(c => c.names.includes('Bu pod'))).toBe(true);
  });

  it('açık problemler okunamazsa "yok" denmez', async () => {
    m.over.problems = () => { throw new Error('boom'); };
    const el = await mount();
    expect(text('pod-problem-line')).toBe('Açık problemler okunamadı.');
    expect(el.textContent).not.toContain('servisinde açık problem yok');
  });
});

describe('pod sayfası — küme metriği yok', () => {
  it("yalnız span'lerden bilinen pod: uygulamanın ölçümü çizilir ve bu yazılır", async () => {
    m.over.clusterPods = () => ({ cluster: 'c-1', count: 0, pods: [] });
    m.over.clusterPodDetail = () => ({ trend: [] });
    m.over.clusterPodResources = () => ({ cpu: [], containers: [] });
    m.over.clusterPodThrottle = () => ({ series: [], query: '' });
    m.over.clusterPodMemoryTrend = () => ({ kind: 'unknown', windowSec: 21600 });
    m.over.clusterPodSiblingsMemory = () => ({ workload: '', pods: 0, count: 0, avg: [] });
    const el = await mount();
    expect(text('pod-lead')).toContain('küme metriklerinde bu pod bulunamadı.');
    expect(el.textContent).toContain('uygulamanın kendi ölçümü, podun toplamı değil');
    expect(el.querySelector('[data-testid="pod-app-usage"]')).toBeTruthy();
    expect(m.charts.map(c => c.names[0])).toEqual(expect.arrayContaining(['JVM belleği', 'CPU']));
    expect(text('pod-tiles')).toContain('JVM belleği1,4 GiB');
    expect(el.textContent).toContain('Bilinmeyenler:');
  });

  it('küme metrikleri okunamadı: "bulunamadı" denmez, uygulamanın ölçümü yine çizilir', async () => {
    for (const k of ['clusterPods', 'clusterPodDetail', 'clusterPodResources', 'clusterPodThrottle', 'clusterPodMemoryTrend', 'clusterPodSiblingsMemory']) m.over[k] = () => { throw new Error('upstream'); };
    const el = await mount();
    expect(text('pod-lead')).toContain('küme metrikleri okunamadı.');
    expect(text('pod-lead')).not.toContain('bulunamadı');
    expect(el.querySelector('[data-testid="pod-app-usage"]')).toBeTruthy();
  });
});

describe('pod sayfası — Kubernetes olayları', () => {
  const URL = `/pod?cluster=kume-a&namespace=shop&pod=${POD}&range=1h&tab=events`;
  const ids = () => m.calls.filter(c => c.name === 'podEvents').map(c => c.args[0]);
  const RETRY = /retry|yeniden|tekrar/i;
  beforeEach(() => { m.over.podEvents = () => ({ state: 'ok', events: [] }); });

  it('kayıt kimliğiyle sorulur; alttaki kartın notu üstteki tabloyla çelişmez', async () => {
    const el = await mount(URL);
    expect(ids()).toEqual([`pod:c-1/shop/${POD}`]);
    expect(el.textContent).toContain('Bu pod için bu aralıkta olay yok');
    expect(TR['trio.ev.note']).not.toContain('kaynak yok');
    expect(TR['podpage.notCollected']).not.toContain('olayları toplanmıyor');
  });

  it.each(['entityClusters', 'entityPaths'])('%s düşerse span değeri kimlik diye gönderilmez; yeniden deneyince olaylar gelir', async name => {
    const good = m.over[name];
    // Kayıt adı eşleşmezse kimlik yol isteğinden gelir.
    if (name === 'entityPaths') m.over.entityClusters = () => ({ clusters: [] });
    m.over[name] = () => { throw new Error('HTTP 502: bad gateway'); };
    const el = await mount(URL);
    for (let i = 0; i < 90 && !el.textContent?.includes('şu an bakılamadı'); i++) await tick();
    expect(el.textContent).toContain('şu an bakılamadı');
    expect(el.textContent).not.toContain('kurulu değil');
    expect(ids()).toEqual([]);
    m.over[name] = good;
    const b = [...el.querySelectorAll('button')].find(x => RETRY.test(x.textContent ?? ''))!;
    await act(async () => { b.click(); });
    for (let i = 0; i < 20; i++) await tick();
    expect(ids()).toEqual([`pod:c-1/shop/${POD}`]);
  });
});

describe('pod sayfası — birbiriyle çelişmeyen sayılar', () => {
  const at = (tab: string) => `/pod?cluster=kume-a&namespace=shop&pod=${POD}&range=1h&tab=${tab}`;
  const restarted = () => ({ cluster: 'c-1', count: 1, pods: [{ cluster: 'c-1', namespace: 'shop', pod: POD, cpuCores: 0.3, memBytes: 1.7 * GiB, phase: 'Running', restarts: 1, lastTermReason: 'OOMKilled' }] });
  const trend = () => [{ bucket: sec(2), cpuCores: 0.3, memBytes: 1.6 * GiB }, { bucket: sec(1), cpuCores: 0.31, memBytes: 1.7 * GiB }];
  const row = (el: HTMLElement) => [...el.querySelectorAll('tr')].find(r => r.textContent?.includes('Yeniden başladı'));

  it('yeniden başlamanın anı okunamadıysa olay yine listede, yeniden denenebilir', async () => {
    m.over.podEvents = () => ({ state: 'ok', events: [] });
    m.over.clusterPods = restarted;
    m.over.clusterPodDetail = () => ({ trend: trend(), restartsFailed: true });
    const el = await mount(at('events'));
    expect(row(el)?.textContent).toMatch(/^zamanı okunamadıYeniden başladı \(toplam 1\)OOMKilled/);
    const before = count('clusterPodDetail');
    await act(async () => { row(el)!.querySelector('button')!.click(); });
    await tick();
    expect(count('clusterPodDetail')).toBe(before + 1);
  });

  it('okuma iyi ama an yoksa "okunamadı" denmez; an biliniyorsa satır zamanıyla bir kez çıkar', async () => {
    m.over.clusterPods = restarted;
    m.over.clusterPodDetail = () => ({ trend: trend() });
    let el = await mount();
    expect(row(el)?.textContent).toContain('bu aralıkta görülmedi');
    expect(el.textContent).toContain('toplam; bu aralıkta görülmedi');
    expect(el.textContent).not.toContain('bu aralık okunamadı');
    expect(row(el)?.querySelector('button')).toBeNull();
    act(() => root?.unmount()); host?.remove();
    m.over.clusterPodDetail = () => ({ trend: trend(), restarts: [sec(1)] });
    el = await mount();
    expect(row(el)).toBeUndefined();
    expect([...el.querySelectorAll('td')].filter(d => d.textContent === 'Restart').length).toBe(1);
  });

  it('sayı yalnız konteyner kaydından geliyorsa an için "bilinmiyor" yazar', async () => {
    m.over.clusterPods = () => ({ cluster: 'c-1', count: 0, pods: [] });
    m.over.entityContainers = () => ({ entity: '', containers: [{ name: 'app', ready: true, readyKnown: true, restarts: 2 }] });
    const el = await mount();
    expect(row(el)?.textContent).toMatch(/^zamanı bilinmiyorYeniden başladı \(toplam 2\)/);
  });

  it('boş workload listesi nedenini söyler; üstteki listenin neyi saydığı yazılı', async () => {
    const ent = m.over.entity;
    m.over.entity = () => ({ ...(ent() as object), siblings: [] });
    const el = await mount(at('relations'));
    expect(el.textContent).toContain("aynı servisin bu namespace'teki pod'ları, bu pod dahil");
    expect(el.textContent).toContain("Bu workload'un başka pod'u yok; üstteki liste servise göre.");
    expect(el.textContent).not.toContain('0 pod');
  });
});

describe('pod sayfası — yığın', () => {
  const line = (el: HTMLElement, label: string) => [...el.querySelectorAll('.trio-vstack li')].find(l => l.querySelector('.trio-vstack__k')?.textContent === label)!.querySelector('.trio-vstack__v')!.textContent;
  const URL = `/pod?cluster=kume-a&namespace=shop&pod=${POD}&range=1h&tab=relations`;
  const noNode = () => ({ cluster: 'c-1', count: 1, pods: [{ cluster: 'c-1', namespace: 'shop', pod: POD, cpuCores: 0.3, memBytes: GiB, phase: 'Running', restarts: 0 }] });
  it('ad kaynakta yoksa "bilinmiyor" yerine nedeni yazar', async () => {
    const ent = m.over.entity;
    m.over.clusterPods = noNode;
    m.over.entity = () => ({ ...(ent() as object), node: '', parents: [] });
    const el = await mount(URL);
    expect([line(el, 'Node'), line(el, 'Workload'), line(el, 'Endpoint')]).toEqual(['pod verisinde yazmıyor', 'pod verisinde yazmıyor', 'seçilmedi']);
  });
  it('kayıt okunamadıysa "yazmıyor" denmez', async () => {
    m.over.clusterPods = noNode;
    m.over.entity = () => { throw new Error('x'); };
    const el = await mount(URL);
    expect([line(el, 'Node'), line(el, 'Workload')]).toEqual(['Okunamadı', 'Okunamadı']);
  });
});

describe('endpoint sayfası — yığın', () => {
  const URL = '/endpoint?service=shop-checkout&path=%2Fv1%2Fitems&method=GET&range=1h&tab=relations';
  const line = (el: HTMLElement, label: string) => [...el.querySelectorAll('.trio-vstack li')].find(l => l.querySelector('.trio-vstack__k')?.textContent === label)!;
  it("node ve workload pod'ların kaydından okunur, pod sayısı tabloya gider", async () => {
    m.over.endpointSplit = () => ({ values: [{ value: POD, calls: 10, errorRate: 0, avgMs: 5 }] });
    m.over.servicePods = () => ({ pods: [{ pod: POD, namespace: 'shop', cluster: 'kume-a', clusterId: 'c-1', node: 'worker-07', spans: 10, errors: 0, avgMs: 5, entity: { ...podRec('pod', POD), parentId: 'wl:c-1/shop/Deployment/shop-checkout' } }] });
    const el = await mount(URL, 'endpoint');
    expect(line(el, 'Node').querySelector('a')?.getAttribute('href')).toContain('/entity?id=node');
    expect(line(el, 'Node').textContent).toContain('worker-07');
    expect(line(el, 'Workload').textContent).toContain('Deployment/shop-checkout');
    expect(line(el, 'Pod').querySelector('a')?.textContent).toBe('1 pod');
  });
  it('kayıtta yoksa satır kalır ve nedeni yazar', async () => {
    m.over.endpointSplit = () => ({ values: [{ value: POD, calls: 10, errorRate: 0, avgMs: 5 }] });
    const el = await mount(URL, 'endpoint');
    expect(line(el, 'Node').textContent).toContain('pod verisinde yazmıyor');
    expect(line(el, 'Workload').textContent).toContain('pod verisinde yazmıyor');
  });
});
