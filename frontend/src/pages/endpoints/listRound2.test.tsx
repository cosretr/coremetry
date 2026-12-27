// @vitest-environment jsdom
//
// listRound2.test.tsx — 2026-12-18 (Endpoints tur 2), /endpoints listesi:
//
//   EP-2  span listesinden satır tıkı detayı ?src=span ile açar (detay
//         varsayılanı metrik: satırla başka sayılar göstermesin).
//   EP-4  "Compare vs prior" ipucu varsayılanın AÇIK olduğunu söyler.
//   EP-7  kayıtlı kolon seçimi (P99 gizli) yeni varsayılana rağmen korunur.
//   EP-9  çok method'lu rota "GET +1", tam liste ipucunda.
//   EP-11 Service hücresinde SERVİS düzeyi açık Problem noktası, liste
//         yanıtından (satır başına istek yok).
import '@/test/pageJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { EndpointRow } from '@/lib/types';
import Page from '../Endpoints';

const m = vi.hoisted(() => ({
  calls: [] as string[],
  prefs: {} as Record<string, unknown>,
}));

vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
}));
vi.mock('@/lib/api', () => {
  const rows: EndpointRow[] = [
    { service: 'orders-api', path: '/orders', method: 'GET', methods: ['GET', 'POST'],
      calls: 1400, errors: 3, errorRate: 0.2, avgMs: 14, p99Ms: 812, p50Ms: 10, p95Ms: 60, reqPerMin: 47 },
    { service: 'content-api', path: '/items', method: 'GET', methods: ['GET'],
      calls: 900, errors: 0, errorRate: 0, avgMs: 9, p99Ms: 90, p50Ms: 8, p95Ms: 40, reqPerMin: 30 },
  ];
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    endpoints: () => {
      m.calls.push('endpoints');
      return Promise.resolve({
        rows, pool: 500, poolCapped: false,
        serviceProblems: { 'orders-api': { openProblems: 2, worstPriority: 'P1', health: 'red' } },
      });
    },
    getPreference: (k: unknown) => Promise.resolve({ key: k, model: m.prefs[k as string] ?? null }),
    putPreference: () => Promise.resolve({ ok: true }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    clusters: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => { m.calls.push(k); return Promise.resolve(null); }) }),
    isCanceled: () => false,
  };
});
const mem = vi.hoisted(() => new Map<string, string>());
vi.mock('@/lib/storage', async (importOriginal) => {
  const orig = await importOriginal<typeof import('@/lib/storage')>();
  return {
    ...orig,
    getRaw: (k: string) => mem.get(k) ?? null,
    setRaw: (k: string, v: string) => { mem.set(k, v); },
    removeRaw: (k: string) => { mem.delete(k); },
    getItem: <T,>(k: string, fb: T): T => {
      const r = mem.get(k);
      if (r == null) return fb;
      try { return JSON.parse(r) as T; } catch { return fb; }
    },
    setItem: <T,>(k: string, v: T) => { mem.set(k, JSON.stringify(v)); },
  };
});

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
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
        <BrowserRouter><ConfirmProvider><Page /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
  await settle();
}

beforeEach(() => { m.calls = []; m.prefs = {}; mem.clear(); });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const thLabel = (th: Element) => th.textContent?.replace(/[▲▼↕⋯]/g, '').trim() ?? '';
const headLabels = () => [...host!.querySelectorAll('thead tr th')].map(thLabel);
const dataRows = () => [...host!.querySelectorAll('tbody tr')].filter(tr => tr.querySelectorAll('td').length > 1);
const cell = (tr: Element, label: string) => tr.querySelectorAll('td')[headLabels().indexOf(label)];

describe('/endpoints tur 2', () => {
  it('EP-9: çok method\'lu rota "+1" ve tam liste ipucunda; tek method\'luda ek yok', async () => {
    await mount('/endpoints?range=1h');
    const [orders, items] = dataRows();
    const mc = cell(orders, 'Metot');
    expect(mc.textContent).toBe('GET +1');
    const more = [...mc.querySelectorAll('span')].find(s => s.textContent === '+1')!;
    expect(more.getAttribute('title')).toContain('GET, POST');
    expect(cell(items, 'Metot').textContent).toBe('GET');
  });

  it('EP-11: Service hücresinde servis düzeyi nokta, yalnız açık Problem\'i olan serviste; ek istek yok', async () => {
    await mount('/endpoints?range=1h');
    const [orders, items] = dataRows();
    const dot = cell(orders, 'Servis').querySelector('.ov-dot');
    expect(dot?.getAttribute('data-health')).toBe('critical');
    expect(dot?.getAttribute('title')).toContain('servis düzeyi');
    expect(dot?.getAttribute('title')).toContain('P1');
    expect(cell(items, 'Servis').querySelector('.ov-dot')).toBeNull();
    // Tek liste okuması; Problem için satır başına (ya da ayrı) istek yok.
    expect(m.calls.filter(c => /problem|inbox/i.test(c))).toEqual([]);
  });

  it('EP-2: span listesinden satır tıkı detayı ?src=span ile açar', async () => {
    await mount('/endpoints?range=1h');
    await act(async () => { (cell(dataRows()[0], 'Çağrı') as HTMLElement).click(); });
    expect(window.location.pathname).toBe('/endpoint');
    expect(new URLSearchParams(window.location.search).get('src')).toBe('span');
  });

  it('EP-4: Compare ipucu varsayılanın açık olduğunu söyler', async () => {
    await mount('/endpoints?range=1h');
    const btn = [...host!.querySelectorAll('button')].find(b => b.textContent?.includes('Önceki pencereyle kıyasla'))!;
    expect(btn.getAttribute('title')).toContain('varsayılan açık');
    expect(btn.getAttribute('title')).not.toMatch(/off by default/);
  });

  it('EP-7: kayıtlı kolon seçimi (P99 gizli) korunur', async () => {
    m.prefs['endpoints-v2'] = { v: 1, order: [], hidden: ['avgMs', 'p90Ms', 'spread', 'errors', 'reqPerMin', 'p99Ms', 'p99Delta'], sig: 'endpoints-v2' };
    await mount('/endpoints?range=1h');
    await settle();
    expect(headLabels()).not.toContain('P99');
    expect(headLabels()).toContain('P95');
  });
});
