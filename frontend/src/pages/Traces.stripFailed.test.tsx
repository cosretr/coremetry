// @vitest-environment jsdom
//
// Traces.stripFailed.test.tsx — şerit okunamazsa sayfa bunu SÖYLER (2026-12-18,
// operatör: "Errors only" ile ortam seçiliyken şerit boş ve başlık 0 gösterdi;
// sunucu sorgusu düşmüştü). Kural: cevap vermeyen kaynak sıfır gibi görünmez.
//   · tracesErrorHistogram / spanMetricBatch reddi → başlık sayıları "—",
//     şeritte "yüklenemedi" notu; "No traces in view" boş-sonuç metni YOK;
//   · başarılı boş cevap → başlık 0 (karşılaştırma: "—" yalnız hatada).
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import Traces from './Traces';

const m = vi.hoisted(() => ({ fail: false }));

vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i + 1).padStart(32, '0'), serviceName: 'checkout', rootName: `POST /app/login/mobile/login`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: true,
  }));
  const strip = (body: unknown) => () => (m.fail ? Promise.reject(new Error('strip read failed')) : Promise.resolve(body));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
    attributeKeys: () => Promise.resolve([]),
    spanMetricBatch: strip({ series: { count: [], errors: [], rt: [] } }),
    tracesErrorHistogram: strip({ points: [], mode: 'scope', capped: false }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
    isCanceled: () => false,
  };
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
        <BrowserRouter><ConfirmProvider><Traces /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  for (let i = 0; i < 40 && !host.querySelector('.trl-hstat'); i++) await settle();
  for (let i = 0; i < 5; i++) await settle();
}

// Başlıktaki ilk üç sayı: TOTAL, ERROR, ERR RATE (dördüncüsü yanıt süresi, ayrı kural).
const headerValues = () => [...host!.querySelectorAll('.trl-hstat-v')].slice(0, 3).map(e => e.textContent);
const text = () => document.body.textContent ?? '';

beforeEach(() => { m.fail = false; try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel pencere */ } });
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
    expect(text()).not.toContain('No traces in view');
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
});
