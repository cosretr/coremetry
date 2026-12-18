// @vitest-environment jsdom
//
// detailRound2.test.tsx — 2026-12-18 (Endpoints tur 2), /endpoint detayı:
//
//   EP-3  ?method=GET (metrik satırı) → detail / split / downstream / callers /
//         operasyon kartı istekleri ve Traces bağlantısı o method'a daralır;
//         başlıkta "method GET". Daralamayan örnek trace'ler "tüm methodlar".
//         Tanınmayan method daraltmaz, başlık "tüm methodlar" der.
//   EP-12 sunucunun hata metni gösterilir; span kipinde satır TAM yolla
//         (?path=) aranır, alt dize + ilk 200 değil.
//   EP-11 servisin açık Problem'leri (2026-12-19 E3: başlıkta, servis bağlantısının yanında).
//   E2    grafik kartları tek yüzey (2026-12-19).
//   EP-2  endpointDetailHref src=span yazar, metrikte yazmaz.
import '@/test/pageJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { decodeFilters } from '@/lib/urlState';
import { endpointDetailHref, endpointScopeMethod } from './endpointParam';
import Page from '../EndpointDetail';

type Call = { fn: string; p: Record<string, unknown> };
const m = vi.hoisted(() => ({
  calls: [] as Call[],
  detail: null as unknown,
  detailErr: '' as string,
  rows: [] as unknown[],
}));

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
  useIncidentsEnabled: () => false,
}));
vi.mock('@/lib/api', () => {
  const rec = (fn: string, val: unknown = null) => (p: unknown) => {
    m.calls.push({ fn, p: (p ?? {}) as Record<string, unknown> });
    return Promise.resolve(val);
  };
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    endpointDetail: (p: unknown) => {
      m.calls.push({ fn: 'endpointDetail', p: p as Record<string, unknown> });
      return m.detailErr ? Promise.reject(new Error(m.detailErr)) : Promise.resolve(m.detail);
    },
    endpointSplit: rec('endpointSplit', { by: 'deployment.environment', values: [] }),
    endpointDownstream: rec('endpointDownstream', { downstream: [], backends: [], totalMs: 0, sampledFrom: 0 }),
    endpointCallers: rec('endpointCallers', { callers: [], sampled: false, sampledSpans: 0 }),
    operationCard: rec('operationCard', null),
    endpoints: (p: unknown) => {
      m.calls.push({ fn: 'endpoints', p: (p ?? {}) as Record<string, unknown> });
      return Promise.resolve({ rows: m.rows });
    },
    httpMetricsPromql: () => Promise.resolve([]),
    serviceRedFamily: (svc: unknown) => Promise.resolve({ service: svc, state: 'known', primary: 'http', http: { id: 'http', kind: 'http' }, tried: [] }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

const DETAIL = {
  service: 'orders-api', path: '/orders', fromNs: 0, toNs: 1,
  histogram: null, statusBreakdown: null, topExceptions: [], failingTraces: [],
  exemplars: { slowTraceId: 'abc123' },
};

async function mount(extra = '') {
  window.history.replaceState(null, '', `/endpoint?service=orders-api&path=%2Forders&range=1h${extra}`);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><Page /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
  await settle();
}

beforeEach(() => { m.calls = []; m.detail = DETAIL; m.detailErr = ''; m.rows = []; });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const callsOf = (fn: string) => m.calls.filter(c => c.fn === fn);
const tracesHref = () => [...host!.querySelectorAll('a')].find(a => a.textContent?.includes('Traces →'))!.getAttribute('href')!;
const tracesFilters = () => decodeFilters(new URLSearchParams(tracesHref().split('?')[1]).get('filters') ?? '');

describe('/endpoint tur 2 — EP-3 method kapsamı', () => {
  it('?method=GET: her bölüm isteği ve Traces bağlantısı GET\'e daralır', async () => {
    m.detail = { ...DETAIL, method: 'GET', exemplarsAllMethods: true };
    await mount('&method=GET');
    for (const fn of ['endpointDetail', 'endpointSplit', 'endpointDownstream', 'endpointCallers', 'operationCard']) {
      const cs = callsOf(fn);
      expect(cs.length, fn).toBeGreaterThan(0);
      for (const c of cs) expect(c.p.method, fn).toBe('GET');
    }
    expect(tracesFilters()).toContainEqual({ k: 'http.method', op: '=', v: ['GET'] });
    expect(host!.textContent).toContain('method GET');
    // Örnek trace'ler MV'den: method boyutu yok → "tüm methodlar" rozeti.
    expect(host!.textContent).toContain('tüm methodlar');
  });

  it('method yokken hiçbir istek method taşımaz, Traces tek çip', async () => {
    await mount();
    for (const c of m.calls) expect(c.p.method).toBeUndefined();
    expect(tracesFilters()).toHaveLength(1);
    expect(host!.textContent).not.toContain('tüm methodlar');
  });

  it('tanınmayan method daraltmaz, başlık "tüm methodlar" der', async () => {
    await mount('&method=_OTHER');
    for (const c of m.calls) expect(c.p.method).toBeUndefined();
    expect(host!.textContent).toContain('tüm methodlar');
  });

  it('saf: endpointScopeMethod yalnız HTTP fiili, gRPC ve RPC girişinde boş', () => {
    expect(endpointScopeMethod({ method: 'get' })).toBe('GET');
    expect(endpointScopeMethod({ method: 'orders.v1.Orders', family: 'grpc' })).toBe('');
    expect(endpointScopeMethod({ method: 'GET' }, 'rpc')).toBe('');
    expect(endpointScopeMethod({})).toBe('');
  });
});

describe('/endpoint tur 2 — EP-12', () => {
  it('sunucunun hata metni gösterilir', async () => {
    m.detailErr = 'code: 159, timeout exceeded: elapsed 10.2 seconds';
    await mount();
    expect(host!.textContent).toContain('Detay sorgusu başarısız');
    expect(host!.textContent).toContain('code: 159, timeout exceeded');
  });

  it('span kipinde satır tam yolla aranır (alt dize / ilk 200 değil); method satıra da uygulanır', async () => {
    await mount('&src=span&method=GET');
    const ep = callsOf('endpoints');
    expect(ep.length).toBeGreaterThan(0);
    const p = ep[ep.length - 1].p;
    expect(p.path).toBe('/orders');
    expect(p.search).toBeUndefined();
    expect(p.limit).toBe(5);
    expect(p.method).toBe('GET');
  });
});

// 2026-12-19 (tasarım turu E3) — EP-11'in tek başına satırı ("Servis X: P1 2") kalktı; işaret başlıkta
// servis bağlantısının yanında, Services listesiyle aynı bileşen (öncelik rozeti + sayı → Problems).
describe('/endpoint E3 — servisin açık Problem\'leri başlıkta', () => {
  it('işaret servis bağlantısıyla aynı başlık satırında; ayrı satır yok', async () => {
    m.detail = { ...DETAIL, serviceProblems: { openProblems: 3, worstPriority: 'P2', health: 'yellow' } };
    await mount();
    expect(host!.textContent).not.toContain('Servis orders-api:');
    const a = [...host!.querySelectorAll('a')].find(x => x.getAttribute('href')?.startsWith('/inbox?service=orders-api'));
    expect(a?.textContent).toContain('3');
    expect(a?.textContent).toContain('P2');
    expect(a?.className).toContain('svc-prob-link');
    const svc = [...host!.querySelectorAll('a')].find(x => x.textContent?.trim() === 'orders-api →');
    expect(svc).toBeTruthy();
    expect(a!.parentElement).toBe(svc!.parentElement);
  });

  it('açık Problem yoksa hiçbir şey çizilmez', async () => {
    await mount();
    expect(host!.textContent).not.toContain('Servis orders-api:');
    expect([...host!.querySelectorAll('a')].some(x => x.getAttribute('href')?.startsWith('/inbox?service=orders-api'))).toBe(false);
  });
});

// 2026-12-19 (tasarım turu E2) — grafik kartları tek yüzey: büyük sayı + alt satır yok (aynı sayılar
// üstteki RED şeridinde), gecikme seçicisi (p50 / p95 / p99) kalır.
describe('/endpoint E2 — grafik kartlarında tekrar eden sayı yok', () => {
  it('Calls / Errors / Avg sayıları yalnız RED şeridinde; "peak" ve "% rate" alt satırları yok', async () => {
    m.rows = [{ service: 'orders-api', path: '/orders', calls: 3500, errors: 7, errorRate: 0.2, avgMs: 1.24, p50Ms: 1, p95Ms: 2, p99Ms: 3,
      sparkline: [1, 2], errorsSparkline: [0, 1], p99Sparkline: [3, 3], p50Sparkline: [1, 1], p95Sparkline: [2, 2] }];
    await mount('&src=span');
    const txt = host!.textContent ?? '';
    expect(txt).toContain('Calls'); // şerit karosu
    expect(txt.split('3.5K').length - 1).toBe(1); // sayı bir kez: şeritte
    expect(txt).not.toContain('/ bucket');
    expect(txt).not.toContain('% rate');
    expect(txt).not.toContain('Avg latency');
    expect(txt).not.toContain('no row in window');
    // p50 / p95 / p99 seçicisi grafik kartında duruyor.
    expect(host!.querySelector('[data-metric-tile-picker] [aria-label="Gecikme yüzdeliği"]')).not.toBeNull();
  });
});

describe('EP-2 endpointDetailHref src', () => {
  it('src=span yazılır, metrikte yazılmaz', () => {
    const ref = { service: 'orders-api', path: '/orders', sig: false };
    expect(new URLSearchParams(endpointDetailHref(ref, { src: 'span' }).split('?')[1]).get('src')).toBe('span');
    expect(new URLSearchParams(endpointDetailHref(ref, {}).split('?')[1]).get('src')).toBeNull();
  });
});
