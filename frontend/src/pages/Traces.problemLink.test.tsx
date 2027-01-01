// @vitest-environment jsdom
//
// Problem detayının "… trace'lerin tümünü gör" bağlantısı GERÇEK /traces sayfasında
// açılır: liste isteği servis, hata, alt sınır, rota ve pencereyi taşır; hatırlanan
// ortam seçimi listeyi daraltmaz. `env=` ilk URL yazımında siliniyor, sonraki çizim
// seçime geri dönüyordu: başka ortamın Problem'i boş liste açıyordu.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
// Sayfa modülü STATİK (v0.10.1707): test gövdesindeki dinamik import ilk
// testin 5 s bütçesinden ödeniyordu — tam paket yükünde zaman aşımı +
// sızan mount ile ardışık düşüş. Toplama aşamasının süre tavanı yok.
import Traces from './Traces';
import { STORAGE_KEYS } from '@/lib/storage';
import { problemTraces } from '@/features/anomalies/problemTraces';
import type { Problem } from '@/lib/types';
// v0.10.2317 — Türkçe metin pinleri: arayüz dili 'tr'.
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));

const m = vi.hoisted(() => ({
  listParams: [] as Record<string, unknown>[],
  batchBodies: [] as Record<string, unknown>[],
}));

vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i).padStart(32, '0'), serviceName: 'svc-orders', rootName: `GET /orders/${i}`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false,
  }));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: (p: unknown) => {
      m.listParams.push(p as Record<string, unknown>);
      return Promise.resolve({ traces, hasMore: false });
    },
    spanMetricBatch: (b: unknown) => {
      m.batchBodies.push(b as Record<string, unknown>);
      return Promise.resolve({ series: { count: [], errors: [], rt: [] } });
    },
    attributeKeys: () => Promise.resolve([{ key: 'http.route' }]),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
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
  useAuth: () => ({ user: { username: 'op', role: 'admin' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mountTraces(url: string) {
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
  await settle();
}

beforeEach(() => {
  m.listParams = []; m.batchBodies = [];
  try { localStorage.clear(); } catch { /* özel pencere */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

// 5 dk sınırında: sayfa pencereyi kovaya hizalar.
const win = { fromNs: 1699999800e9, toNs: 1699999800e9 + 3600e9 };

describe("/traces — Problem bağlantısı", () => {
  it('süzgeçlerin hepsi istekte; hatırlanan ortam uygulanmaz ve geri gelmez', async () => {
    localStorage.setItem(STORAGE_KEYS.env, 'uat');
    const link = problemTraces({ ruleId: 'r1', service: 'svc-orders', metric: 'http_route_p99_ms', threshold: 300,
      description: 'x · /endpoint?service=svc-orders&path=/orders' } as Problem, win)!;
    await mountTraces(link.href);
    await settle(); await settle();
    expect(m.listParams.length).toBeGreaterThan(0);
    for (const p of m.listParams) {
      expect(p).toMatchObject({ service: 'svc-orders', minMs: '300', from: win.fromNs, to: win.toNs });
      expect(p.env ?? '').toBe('');
      expect(p.rootOnly ?? '').not.toBe('true');
      expect(String(p.filters)).toContain('http.route');
    }
    expect(new URLSearchParams(window.location.search).get('env')).toBe('');
  });
  it("hata Problem'i: hasError istekte", async () => {
    const link = problemTraces({ ruleId: 'r1', service: 'svc-orders', metric: 'error_rate', threshold: 5 } as Problem, win)!;
    await mountTraces(link.href);
    await settle();
    expect(String(m.listParams.at(-1)!.hasError)).toBe('true');
  });
});
