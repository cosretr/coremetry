// @vitest-environment jsdom
// v0.10.2530 (operatör: pod sayfasında "Response, request grafikler" servis
// Overview'unun VictoriaMetrics kartları gibi; "host_name kullanabilirsin") —
// pod VM'den çözülünce şerit İstek / Süre yerine servis Overview'unun AYNI
// by-route kartlarını pod kapsamıyla çizer; Hata kartı kalır. Kartsız
// (span yedeği) şerit v0.10.2529 ile aynı: üç kart.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { redFamilyView } from '@/lib/redFamily';

const m = vi.hoisted(() => ({ tput: [] as unknown[][], rt: [] as Record<string, unknown>[], titles: [] as string[] }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceMetricThroughput: vi.fn(async (...args: unknown[]) => {
        m.tput.push(args);
        return {
          service: 'svc-alpha', metric: 'http_server_request_duration_seconds_count', rtMetric: 'http_server_request_duration_seconds',
          metricExists: true, instrument: 'histogram', matchedBy: 'service_name', metricUnit: 's', pod: 'pod-alpha-7f9c', podLabel: 'resource.host.name',
          series: [{ groupKey: ['/api/orders'], points: [{ time: 1e9, value: 2 }] }],
        };
      }),
      metricQueryFull: vi.fn(async (q: Record<string, unknown>) => {
        m.rt.push(q);
        return { series: [{ groupKey: ['/api/orders'], points: [{ time: 1e9, value: 0.02 }] }] };
      }),
    },
  };
});
vi.mock('@/lib/queries/httpMetrics', async orig => ({
  ...(await orig<typeof import('@/lib/queries/httpMetrics')>()),
  useRedFamily: () => redFamilyView({}, false),
}));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { title?: string }) => { m.titles.push(String(p.title)); return <div data-testid="core-panel" data-title={String(p.title)} />; },
}));

import { RedStrip, type RedRoutes } from './frame';
import { PodRouteCards, podPromLabel } from './PodRouteCards';
import type { RedSeries } from './data';
import type { TrioNav } from './nav';

const W = { from: 1_795_846_000e9, to: 1_795_847_800e9, env: '', range: { kind: 'relative', preset: '30m' } as never };
const nav = {
  state: { kind: 'pod', id: 'c/ns/pod-alpha-7f9c', t: null, src: '' }, keep: { range: '30m', env: null },
  href: () => '/pod', hopHref: () => '/pod', crumbHref: () => '/pod', go: () => {}, keepQs: '',
} as unknown as TrioNav;
const red: RedSeries = {
  state: 'ok', source: 'vm', rps: [], errPct: [], p95: [], p50: [],
  win: { rps: 1, errPct: 0, p95Ms: 10, avgMs: 5 },
  src: { value: 'metric', why: 'metric', forced: false, podSel: 'host_name = pod-alpha-7f9c' },
};

let root: Root | null = null;
let host: HTMLDivElement | null = null;
afterEach(() => { act(() => root?.unmount()); root = null; host?.remove(); m.tput = []; m.rt = []; m.titles = []; });

async function render(routes?: RedRoutes) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<MemoryRouter><QueryClientProvider client={qc}>
      <RedStrip nav={nav} red={red} regions={[]} syncKey="trio:pod:x" emptyText="—" xRange={{ from: 1, to: 2 }} routes={routes} />
    </QueryClientProvider></MemoryRouter>);
  });
  for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
const titles = () => [...host!.querySelectorAll('[data-testid="core-panel"]')].map(e => e.getAttribute('data-title') ?? '');

describe('pod Overview şeridi — by-route kartları', () => {
  it('kartsız: üç kart (İstek / Hata / Süre) aynen', async () => {
    await render();
    expect(titles()).toHaveLength(3);
    expect(m.tput).toHaveLength(0);
  });
  it('pod VM\'den çözülünce: Response time by route + Throughput (pod kapsamı) + Hata', async () => {
    await render({ cards: ctx => <PodRouteCards service="svc-alpha" pod="pod-alpha-7f9c" w={W} rangeParam="30m" ctx={ctx} /> });
    const t = titles();
    expect(t).toHaveLength(3);
    expect(t[0]).toBe('Response time · avg (by route)');
    expect(t[1]).toMatch(/^Throughput/);
    expect(t[2]).toMatch(/^Error|^Hata/);
    expect(m.tput[0][0]).toBe('svc-alpha');
    expect(m.tput[0][5]).toMatchObject({ breakdown: 'route', rateWindow: 180, pod: 'pod-alpha-7f9c' });
    expect(String(m.rt[0].filters)).toContain('pod-alpha-7f9c');
  });
  it('pod anahtarı → VM etiketi (Metrics bağlantısı)', () => {
    expect(podPromLabel('resource.host.name')).toBe('host_name');
    expect(podPromLabel('resource.k8s.pod.name')).toBe('k8s_pod_name');
    expect(podPromLabel('')).toBe('');
  });
});
