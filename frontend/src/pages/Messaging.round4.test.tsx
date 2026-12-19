// @vitest-environment jsdom
//
// Messaging.round4.test.tsx — 2026-12-19 (Messaging tur 4).
//   M4 — /messaging global oto-yenilemede: tik listeyi ve Kafka anlık okumalarını yeniden çeker,
//        gizli sekmede tik yok (saat useAutoRefresh; yalnız setInterval sahte).
//   M12 — Topbar ortam seçicisi etkin; ortam isteğe gider (yokken istek bugünkü gibi); ham kaynak,
//        zaman aşımı ve "Kafka okumaları ortamsız" bandı sayfada söylenir.
//   M5 — açık problem okuması statik anahtarla bir kez; satıra kimlikle eşlenir.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => ({
  calls: [] as unknown[][],
  promql: [] as Record<string, unknown>[],
  probCalls: 0,
  topbar: [] as Record<string, unknown>[],
  overview: {} as Record<string, unknown>,
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => {
  const series = [{ groupKey: ['topic="orders.created"', 'service_name="orders-api"', 'client_id="c1"', 'host_name="pod-1"', 'partition="0"'], points: [{ time: 1, value: 12 }, { time: 61, value: 12 }] }];
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    httpMetricsPromql: (p: unknown) => { m.promql.push(p as Record<string, unknown>); return Promise.resolve(series); },
    messaging: (...a: unknown[]) => {
      m.calls.push(a);
      return Promise.resolve({
        rows: [{ system: 'kafka', cluster: 'east-1', destination: 'orders.created', spanCount: 100, errorCount: 2, errorRate: 2, avgDurationMs: 3, p99DurationMs: 9, callers: ['orders-api'] }],
        ...m.overview,
      });
    },
    messagingProblems: () => { m.probCalls++; return Promise.resolve({ subjects: {}, truncated: false }); },
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: (p: Record<string, unknown>) => { m.topbar.push(p); return null; } }));
vi.mock('@/components/SavedViewsBar', () => ({ SavedViewsBar: () => null }));
vi.mock('./messaging/KafkaConsumersTable', () => ({ KafkaConsumersTable: () => null }));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: { list: [], capped: false } }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));

import MessagingPage from './Messaging';
import { useAutoRefresh } from '@/lib/useAutoRefresh';
import { __resetRefreshStore } from '@/lib/autoRefresh';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function Clock() { useAutoRefresh(true); return null; }

let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url: string): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><Clock /><MessagingPage /></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait(); await wait();
  return host!;
}
function setHidden(hidden: boolean) {
  Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
}
const instantReads = () => m.promql.filter(p => p.instant === '1').length;

beforeEach(() => {
  m.calls = []; m.promql = []; m.probCalls = 0; m.topbar = []; m.overview = {};
  try { localStorage.clear(); } catch { /* jsdom */ }
  __resetRefreshStore();
  setHidden(false);
});
afterEach(() => {
  act(() => root?.unmount());
  host?.remove(); host = null; root = null;
  vi.useRealTimers();
});

describe('M12 — ortam süzgeci', () => {
  it('Topbar ortam seçicisi etkin', async () => {
    await mount('/messaging');
    expect(m.topbar.at(-1)?.envApplies).toBe(true);
  });
  it('ortam yokken istek bugünkü gibi (env argümanı yok), şerit ve bant yok', async () => {
    const el = await mount('/messaging');
    expect(m.calls.at(-1)?.[3]).toBeUndefined();
    expect(el.querySelector('[data-testid="msg-raw-strip"]')).toBeNull();
    expect(el.querySelector('[data-testid="http-env-scope-band"]')).toBeNull();
  });
  it('ortam isteğe gider; ham kaynak şeridi ve Kafka "tüm ortamlar" bandı çizilir', async () => {
    m.overview = { source: 'raw' };
    const el = await mount('/messaging?env=east-1');
    expect(m.calls.at(-1)?.[3]).toBe('east-1');
    expect(el.querySelector('[data-testid="msg-raw-strip"]')?.textContent).toContain('env=east-1');
    const band = el.querySelector('[data-testid="http-env-scope-band"]');
    expect(band?.textContent).toContain('Kafka strip');
    expect(band?.textContent).toContain('ALL environments');
  });
  it('zaman aşımı dürüst söylenir', async () => {
    m.overview = { source: 'raw', timedOut: true, rows: [] };
    const el = await mount('/messaging?env=east-1');
    expect(el.querySelector('[data-testid="msg-raw-timeout"]')?.textContent).toContain('time limit');
    expect(el.querySelector('[data-testid="msg-raw-strip"]')).toBeNull();
  });
});

describe('M4 — oto-yenileme', () => {
  it('tik listeyi ve Kafka anlık okumalarını yeniden çeker; gizli sekmede tik yok', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
    vi.setSystemTime(new Date('2026-12-19T10:00:00Z'));
    await mount('/messaging?refresh=10s');
    const list0 = m.calls.length;
    const inst0 = instantReads();
    expect(list0).toBeGreaterThan(0);
    expect(inst0).toBeGreaterThan(0);
    await act(async () => { vi.advanceTimersByTime(10_000); });
    await wait(); await wait();
    expect(m.calls.length).toBeGreaterThan(list0);
    expect(instantReads()).toBeGreaterThan(inst0);
    const list1 = m.calls.length;
    const inst1 = instantReads();
    setHidden(true);
    await act(async () => { vi.advanceTimersByTime(30_000); });
    await wait(); await wait();
    expect(m.calls.length).toBe(list1);
    expect(instantReads()).toBe(inst1);
  });
});
