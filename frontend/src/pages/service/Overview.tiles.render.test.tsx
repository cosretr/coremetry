// @vitest-environment jsdom
//
// v0.10.2720 — Genel sekmesinin karoları ve okumaları, gerçek ServiceOverview
// ile (sahte api). Sorgu metnine göre cevap verilir: `offset` = önceki pencere,
// [600s] = sürüm cümlesinin 10 dakikalık pencereleri.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import type { Service, SpanMetricSeries } from '@/lib/types';

const FROM = 1_791_000_000 * 1e9;
const TO = FROM + 3600 * 1e9;

type PQ = { query: string; from: number; to: number; instant?: string };
const m = vi.hoisted(() => ({
  spanBatch: [] as { from: number; dsl: string }[], promql: [] as { query: string; from: number; to: number }[],
  red: {} as Record<string, unknown>, redFails: false, span: {} as Record<string, unknown>, deploys: [] as unknown[],
  prom: (() => null) as (p: { query: string; from: number; to: number }) => number | null | 'hang',
}));
const ser = (vals: number[], step = 60): SpanMetricSeries[] => [{ groupKey: [], points: vals.map((value, i) => ({ time: FROM + (i + 1) * step * 1e9, value })) }];

vi.mock('@/lib/api', async (orig) => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: {
    serviceRedFamily: async () => ({ service: 'svc-a', state: 'known', primary: 'http', http: { id: 'http', kind: 'http' }, tried: [] }),
    serviceMetricRED: async () => {
      if (m.redFails) throw new Error('HTTP 502');
      return { service: 'svc-a', source: 'vm', metricExists: true, latencyUnitKnown: true, latencyUnit: 's', stepSeconds: 60, note: 'n', ...m.red };
    },
    serviceMetricThroughput: async () => ({ metric: 'x_count', rtMetric: 'x', metricUnit: 's', matchedBy: 'service_name', metricExists: true, series: [] }),
    metricQueryFull: async () => ({ series: [] }),
    spanMetricBatch: async (q: { from: number; dsl: string }) => { m.spanBatch.push(q); return { stepSeconds: 60, series: m.span }; },
    httpMetricsPromql: async (p: PQ) => {
      m.promql.push(p);
      const v = m.prom(p);
      if (v === 'hang') return new Promise(() => {});
      if (v === null) return [];
      if (Number.isNaN(v)) throw new Error('HTTP 502');
      return ser([v]);
    },
    anomalyEvent: async () => null,
  },
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/lib/queries', () => ({
  useServiceDeploys: () => ({ data: m.deploys }),
  useAnomalyEvents: () => ({ data: { items: [] } }),
  useAnomalySilences: () => ({ data: [] }),
  useCreateAnomalySilence: () => ({ mutateAsync: async () => undefined }),
  usePutAnomalyVerdict: () => ({ mutateAsync: async () => undefined }),
}));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: 'viewer' } }) }));
vi.mock('@/components/MetricPanel', () => ({
  MetricPanel: ({ children }: { children: ReactNode | ((d: object) => ReactNode) }) => <div>{typeof children === 'function' ? children({}) : children}</div>,
}));
const panels = vi.hoisted(() => [] as { regions?: { label: string }[] }[]);
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: (p: { regions?: { label: string }[] }) => { panels.push(p); return null; } }));

import { ServiceOverview } from './Overview';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;

async function mount(search = '', props: Partial<Parameters<typeof ServiceOverview>[0]> = {}): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[`/service?name=svc-a${search}`]}>
      <ServiceOverview service="svc-a" range={{ preset: '1h' }} windowNs={{ from: FROM, to: TO }} info={null} operations={[]} goldenOnly {...props} />
    </MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
  return host;
}
/** Karo i (0 süre, 1 throughput, 2 hata). */
function tile(el: HTMLElement, i: number) {
  const t = el.querySelectorAll<HTMLElement>('.ov-kpi')[i];
  const d = t.querySelector<HTMLElement>('.ov-delta');
  return { lab: t.querySelector('.ov-lab')!.textContent, val: t.querySelector('.ov-val')!.textContent, why: t.querySelector('.ov-why')?.textContent ?? null, tip: t.title, delta: d?.textContent ?? null, cls: d?.className ?? null };
}

beforeEach(() => {
  m.spanBatch = []; m.promql = []; m.redFails = false; m.deploys = []; m.span = {}; m.prom = () => null; panels.length = 0;
  m.red = { series: { rate: ser([5, 5, 5]), error_rate: ser([1, 1, 1]) } };
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

describe('D5 — kaynak metrikken çizilmeyen span okumaları', () => {
  it('metrik kaynakta span isteği atılmaz (Compare açıkken de)', async () => {
    await mount('&compare=prior');
    expect(m.spanBatch).toHaveLength(0);
  });
  it('span kaynağında iki okuma, Compare ile dört', async () => {
    await mount('&src=span&compare=prior');
    expect(m.spanBatch).toHaveLength(4);
  });
  it('serviste metrik yoksa span okuması kendiliğinden başlar', async () => {
    m.red = { metricExists: false, series: {} };
    await mount();
    expect(m.spanBatch).toHaveLength(2);
  });
});
