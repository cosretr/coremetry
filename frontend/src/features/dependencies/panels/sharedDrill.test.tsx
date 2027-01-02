// @vitest-environment jsdom
// Oturum kutusu drill'i kutuyla aynı sayıyı çizer (2027-01-02): ölçü oturum türü ×
// duruma bölünmüş gelir, kutu toplar, grafik eskiden ortalardı. HostLink: receiver
// adresi bir servis adı değilse boş sayfaya giden bağlantı çizilmez.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const calls = vi.hoisted(() => ({ q: [] as Record<string, unknown>[], names: [] as string[] }));
vi.mock('@/lib/api', async (orig) => {
  const mod = await orig<typeof import('@/lib/api')>();
  return { ...mod, api: { ...mod.api,
    metricQuery: async (p: Record<string, unknown>) => { calls.q.push(p); return []; },
    serviceNames: async () => ({ names: calls.names }),
  } };
});
import { HostLink, OracleMetricDrillModal, sumSeries } from './shared';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
let root: Root | null = null;
async function render(node: ReactNode) {
  const host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<QueryClientProvider client={qc}><MemoryRouter>{node}</MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  return host;
}
afterEach(() => { act(() => { root?.unmount(); }); document.body.innerHTML = ''; calls.q = []; calls.names = []; });

describe('sumSeries', () => {
  const s = (k: string, ...pts: [number, number][]) => ({ groupKey: [k], points: pts.map(([time, value]) => ({ time, value })) });
  it('grupları toplar; eksik dilimde son bilinen değer', () => {
    const out = sumSeries([s('a', [1, 10], [2, 20], [3, 30]), s('b', [1, 1], [2, 2])], 'Sessions');
    expect(out).toEqual([s('Sessions', [1, 11], [2, 22], [3, 32])]);
  });
  it('tek grup aynen döner', () => {
    const one = [s('a', [1, 10])];
    expect(sumSeries(one, 'x')).toBe(one);
    expect(sumSeries([], 'x')).toEqual([]);
  });
});

it('drill: sumBy kırılımı istekte gider', async () => {
  await render(<OracleMetricDrillModal drill={{ metric: 'oracledb.sessions.usage', label: 'Sessions', sumBy: 'session_type,status', limit: 100 } as never}
    range={{ preset: '1h' }} instance="oradb-1" engine="oracle" onClose={() => {}} />);
  expect(calls.q[0]?.groupBy).toBe('session_type,status');
});

describe('HostLink', () => {
  it('bu adda servis yoksa bağlantı yok', async () => {
    calls.names = ['oradb-1-proxy'];
    expect((await render(<HostLink instance="oradb-1" range={{ preset: '1h' }} />)).querySelector('a')).toBeNull();
  });
  it('varsa servis sayfasına gider', async () => {
    calls.names = ['oradb-1'];
    expect((await render(<HostLink instance="oradb-1" range={{ preset: '1h' }} />)).querySelector('a')!.getAttribute('href')).toContain('/service?name=oradb-1');
  });
});
