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
//   EP-11 servisin açık Problem'lerine tek satır (servis düzeyi).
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
    endpoints: rec('endpoints', { rows: [] }),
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

beforeEach(() => { m.calls = []; m.detail = DETAIL; m.detailErr = ''; });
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

describe('/endpoint tur 2 — EP-11 servis Problem satırı', () => {
  it('servisin açık Problem\'leri tek satır, Problems listesine bağlantı', async () => {
    m.detail = { ...DETAIL, serviceProblems: { openProblems: 3, worstPriority: 'P2', health: 'yellow' } };
    await mount();
    expect(host!.textContent).toContain('Servis orders-api:');
    const a = [...host!.querySelectorAll('a')].find(x => x.getAttribute('href')?.startsWith('/inbox?service=orders-api'));
    expect(a?.textContent).toContain('3');
  });

  it('açık Problem yoksa satır yok', async () => {
    await mount();
    expect(host!.textContent).not.toContain('Servis orders-api:');
  });
});

describe('EP-2 endpointDetailHref src', () => {
  it('src=span yazılır, metrikte yazılmaz', () => {
    const ref = { service: 'orders-api', path: '/orders', sig: false };
    expect(new URLSearchParams(endpointDetailHref(ref, { src: 'span' }).split('?')[1]).get('src')).toBe('span');
    expect(new URLSearchParams(endpointDetailHref(ref, {}).split('?')[1]).get('src')).toBeNull();
  });
});
