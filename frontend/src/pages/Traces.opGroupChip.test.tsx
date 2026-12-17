// @vitest-environment jsdom
//
// Traces.opGroupChip.test.tsx — v0.10.1115. Service › Operations (Normalized)
// satırı /traces'i `filters=[{k:'op_group',…}]` ile açar. GERÇEK sayfa monte
// edilir (yalnız `@/lib/api` sahte; Traces.stmtChip deseni). Pinlenen: çip
// okunur ("operation shape" · = · şekil), title ham `op_group`u söyler, liste
// isteği ham süzgeci taşır, hacim şeridi (metric-batch) aynı çipi kind kısıtı
// OLMADAN taşır (op_group giriş span'ine ait değil — `name` emsali v0.10.730),
// ve çip diğerleri gibi ✕ ile kalkar.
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

const SHAPE = 'GET /orders/:id';
const FILTERS = JSON.stringify([{ k: 'op_group', op: '=', v: [SHAPE] }]);
const url = `/traces?service=svc-orders&filters=${encodeURIComponent(FILTERS)}&rootOnly=false&view=list&range=1h`;

describe('/traces — op_group çipi (v0.10.1115)', () => {
  it('çip "operation shape = <şekil>"; istek ham op_group süzgecini taşır', async () => {
    await mountTraces(url);
    // Filtre çubuğu FAZ 3 — üç parçalı çip (coremetry/FilterBar FilterChipParts).
    const chips = [...host!.querySelectorAll('[data-chip-index]')];
    expect(chips.length).toBe(1);
    const c = chips[0];
    expect(c.querySelector('[data-part="key"]')!.textContent).toBe('operation shape');
    expect(c.querySelector('[data-part="op"]')!.textContent).toBe('=');
    expect(c.querySelector('[data-part="value"]')!.textContent).toBe(SHAPE);
    expect(c.getAttribute('title')).toContain(`op_group = ${SHAPE}`);
    const last = m.listParams[m.listParams.length - 1];
    expect(JSON.parse(String(last.filters))).toEqual(JSON.parse(FILTERS));
    expect(last.service).toBe('svc-orders');
  });

  it('hacim şeridi aynı çipi taşır, kind kısıtı yok (span kapsamı)', async () => {
    await mountTraces(url);
    expect(m.batchBodies.length).toBeGreaterThan(0);
    const b = m.batchBodies[m.batchBodies.length - 1];
    const fs = JSON.parse(String(b.filters)) as { k: string }[];
    expect(fs).toContainEqual({ k: 'op_group', op: '=', v: [SHAPE] });
    expect(fs.some(f => f.k === 'kind')).toBe(false);
  });

  // Filtre çubuğu FAZ 3 (karar 5 "B") — × taslaktan kaldırır; sorgu Ara ile.
  it('✕ çipi kaldırır; Ara\'dan sonraki liste isteği süzgeçsiz', async () => {
    await mountTraces(url);
    const x = host!.querySelector('[data-chip-index] [aria-label^="Kaldır: op_group eşittir"]') as HTMLElement;
    expect(x).not.toBeNull();
    const before = m.listParams.length;
    await act(async () => { x.click(); });
    await settle();
    expect(host!.querySelectorAll('[data-chip-index]').length).toBe(0);
    expect(m.listParams.length).toBe(before);
    const ara = host!.querySelector('.fb-apply button') as HTMLElement;
    expect(ara.textContent).toBe('Ara');
    await act(async () => { ara.click(); });
    await settle();
    const last = m.listParams[m.listParams.length - 1];
    expect(last.filters).toBeUndefined();
  });
});
