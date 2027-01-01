// @vitest-environment jsdom
//
// Traces.stripFailed.test.tsx — şerit okunamazsa sayfa bunu SÖYLER (2026-12-18,
// operatör: "Errors only" ile ortam seçiliyken şerit boş ve başlık 0 gösterdi;
// sunucu sorgusu düşmüştü). Kural: cevap vermeyen kaynak sıfır gibi görünmez.
//   · tracesErrorHistogram / spanMetricBatch reddi → başlık sayıları "—",
//     şeritte "yüklenemedi" notu; "No matches in this range" boş-sonuç metni YOK;
//   · başarılı boş cevap → başlık 0 (karşılaştırma: "—" yalnız hatada).
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import Traces from './Traces';

const m = vi.hoisted(() => ({ fail: false, capped: false, hang: false, strips: [] as { xRange?: unknown; cut?: boolean }[] }));

vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i + 1).padStart(32, '0'), serviceName: 'checkout', rootName: `POST /app/login/mobile/login`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: true,
  }));
  const strip = (body: unknown) => () => (m.hang ? new Promise(() => {}) : m.fail ? Promise.reject(new Error('strip read failed')) : Promise.resolve(body));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
    attributeKeys: () => Promise.resolve([]),
    spanMetricBatch: strip({ series: { count: [], errors: [], rt: [] } }),
    tracesErrorHistogram: () => Promise.resolve({ series: { count: [], errors: [], rt: [] }, mode: 'trace', capped: m.capped, stepSeconds: 60 }).then(r => (m.fail ? Promise.reject(new Error('strip read failed')) : r)),
    spanHeatmap: () => Promise.resolve({ times: [1e18, 1.00006e18], durationBins: [1, 10, 100], counts: [[0, 1, 0], [0, 0, 1]], maxCount: 1, samplingRate: 1 }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
    isCanceled: () => false,
  };
});
// Kutu: 1 700 000 000 – 060 sn; alt sınırı düğmenin adında.
vi.mock('@/components/LatencyHeatmap', () => ({
  LatencyHeatmap: ({ onBoxSelect }: { onBoxSelect: (b: unknown) => void }) => [0, 1778.2794].map(lowDurMs => (
    <button key={lowDurMs} data-box={lowDurMs} onClick={() => onBoxSelect({ timeFromNs: 1.7e18, timeToNs: 1.70000006e18, lowDurMs, highDurMs: 9e5, count: 1 })} />
  )),
}));
// Gerçek şerit; yalnız sayfanın verdiği pencere ve kesik bayrağı kaydedilir.
vi.mock('@/components/traces/VolumeChart', async orig => {
  const real = await orig<typeof import('@/components/traces/VolumeChart')>();
  return { ...real, VolumeChart: (p: Parameters<typeof real.VolumeChart>[0]) => { m.strips.push(p); return real.VolumeChart(p); } };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { id: 'u-op', username: 'op', role: 'viewer' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = function scrollIntoView() {};
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter useTransitions={false}><ConfirmProvider><Traces /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 40 && !host.querySelector('.trl-hstat'); i++) await settle();
  for (let i = 0; i < 5; i++) await settle();
}

// Başlıktaki ilk üç sayı: TOTAL, ERROR, ERR RATE (dördüncüsü yanıt süresi, ayrı kural).
const headerValues = () => [...host!.querySelectorAll('.trl-hstat-v')].slice(0, 3).map(e => e.textContent);
const headerLabels = () => [...host!.querySelectorAll('.trl-hstat-l')].slice(0, 3).map(e => e.textContent);
const text = () => document.body.textContent ?? '';

beforeEach(() => { m.fail = m.capped = m.hang = false; m.strips.length = 0; try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel pencere */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

describe('/traces şerit okunamazsa "—" ve hata notu, sıfır değil', () => {
  it('Errors only + ortam: tracesErrorHistogram reddi → "—" ve yüklenemedi notu', async () => {
    m.fail = true;
    await mount('/traces?hasError=true&env=prod-a&range=1h');
    expect(headerValues()).toEqual(['—', '—', '—']);
    expect(text()).toContain('Could not load the strip');
    expect(text()).not.toContain('No matches in this range');
  }, 30000);

  it('süzgeçsiz: spanMetricBatch reddi → "—" ve yüklenemedi notu', async () => {
    m.fail = true;
    await mount('/traces?range=1h');
    expect(headerValues()).toEqual(['—', '—', '—']);
    expect(text()).toContain('Could not load the strip');
  }, 30000);

  it('başarılı boş cevap → başlık 0 (— yalnız hatada)', async () => {
    await mount('/traces?range=1h');
    expect(headerValues()).toEqual(['0', '0', '0.00%']);
    expect(text()).not.toContain('Could not load the strip');
  }, 30000);

  // 2027-01-01 — başlık birimi istekle AYNI kapsamdan: operasyon seçiliyken span sayılır.
  it('operasyon seçili → "matching spans"; seçili değilken "stored requests"', async () => {
    await mount('/traces?range=1h&op=GET%20%2Fx');
    expect(headerLabels()).toEqual(['matching spans', 'failed spans', 'error share']);
  }, 30000);

  it('uygulanmayan süzgeç şeridin altında ve sayıların ipucunda yazar; süzgeç yoksa not yok', async () => {
    await mount('/traces?range=1h&minMs=500');
    expect(headerLabels()[0]).toBe('stored requests');
    expect(host!.querySelector('.trl-heat-note')?.textContent).toBe('Filters not applied to this view: duration.');
    expect(host!.querySelector('.trl-hstat')?.getAttribute('title')).toContain('Filters not applied to this view: duration.');
    expect(text()).toContain('No matches in this range');
  }, 30000);

  it('sunucu yalnız en yenileri saydıysa şeridin altında yazar', async () => {
    m.capped = true;
    await mount('/traces?range=1h&hasError=true');
    expect(host!.querySelector('.trl-heat-note')?.textContent).toContain('the newest traces were counted');
    expect(m.strips.at(-1)!.cut).toBe(true);
  }, 30000);

  // Aralık değişti, yeni sayılar yolda: eksen ESKİ sayıların penceresi (okunmamış saatler 0 çizilmez).
  it('yeni aralığın cevabı gelene dek eksen eldeki sayıların penceresinde kalır', async () => {
    await mount('/traces?range=1h');
    const before = m.strips.at(-1)!.xRange;
    expect(before).toBeTruthy();
    const tab = (name: string) => act(() => [...host!.querySelectorAll('button')].find(b => b.textContent === name)!.click());
    tab('Heatmap');
    for (let i = 0; i < 40 && !host!.querySelector('[data-box]'); i++) await settle();
    m.hang = true;
    act(() => host!.querySelector<HTMLButtonElement>('[data-box="0"]')!.click());
    for (let i = 0; i < 5; i++) await settle();
    expect(window.location.search).toContain('1700000060000');
    tab('Volume');
    expect(m.strips.at(-1)!.xRange).toEqual(before);
  }, 30000);

  it('süzgeçsiz → not yok', async () => {
    await mount('/traces?range=1h');
    expect(host!.querySelector('.trl-heat-note')).toBeNull();
  }, 30000);

  // 2027-01-01 — ısı haritası kutusu: zaman VE en az süre; en alt satıra değen kutu yalnız zaman.
  it.each([['1778.2794', '1778.28', null], ['0', null, '900']])('kutu alt sınırı %s ms → ?minMs=%s', async (low, minMs, maxMs) => {
    await mount('/traces?range=1h&viz=heatmap&maxMs=900');
    for (let i = 0; i < 40 && !host!.querySelector('[data-box]'); i++) await settle();
    act(() => host!.querySelector<HTMLButtonElement>(`[data-box="${low}"]`)!.click());
    for (let i = 0; i < 5; i++) await settle();
    const q = new URLSearchParams(window.location.search);
    expect(q.get('minMs')).toBe(minMs);
    expect(q.get('maxMs')).toBe(maxMs);
    expect(window.location.search).toContain('1700000060000');
  }, 30000);
});
