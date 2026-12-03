// @vitest-environment jsdom
// v0.10.2530 — servis Overview'unun iki by-route kartı (Response time · avg by
// route, Throughput) RouteMetricCards'a çıkarıldı. PARİTE: servis kapsamında
// istekler, sorgu anahtarları, başlıklar ve lejant anahtarları v0.10.2529 ile
// aynı; pod kapsamı yalnız ?pod= ve sunucunun çözdüğü pod etiketiyle süzer.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { encodeFilters } from '@/lib/urlState';

const m = vi.hoisted(() => ({
  tput: [] as unknown[][], rt: [] as Record<string, unknown>[], panels: [] as Record<string, unknown>[],
  podLabel: 'resource.host.name' as string | undefined,
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceMetricThroughput: vi.fn(async (...args: unknown[]) => {
        m.tput.push(args);
        const opts = args[5] as { pod?: string };
        return {
          service: 'svc-alpha', metric: 'http_server_request_duration_seconds_count', rtMetric: 'http_server_request_duration_seconds',
          metricExists: true, instrument: 'histogram', matchedBy: 'service_name', metricUnit: 's',
          series: [{ groupKey: ['/api/orders'], points: [{ time: 1e9, value: 2 }, { time: 2e9, value: 3 }] }],
          ...(opts?.pod ? { pod: opts.pod, ...(m.podLabel ? { podLabel: m.podLabel } : {}) } : {}),
        };
      }),
      metricQueryFull: vi.fn(async (q: Record<string, unknown>) => {
        m.rt.push(q);
        return { series: [{ groupKey: ['/api/orders'], points: [{ time: 1e9, value: 0.02 }, { time: 2e9, value: 0.03 }] }] };
      }),
    },
  };
});
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: Record<string, unknown> & { items: { name: string }[] }) => {
    m.panels.push(p);
    return <div data-testid="core-panel" data-title={String(p.title)} data-names={p.items.map(i => i.name).join(',')} />;
  },
}));

import { RouteMetricCards, useRouteMetrics, type RouteScope } from './RouteMetricCards';
import { metricQuery } from '@/lib/metricQuery';

const FROM = 1_795_846_000e9, TO = 1_795_847_800e9, MDP = 300;
let root: Root | null = null;
let host: HTMLDivElement | null = null;
let qc: QueryClient;
afterEach(() => { act(() => root?.unmount()); root = null; host?.remove(); m.tput = []; m.rt = []; m.panels = []; m.podLabel = 'resource.host.name'; });

async function render(scope: RouteScope) {
  function Probe() {
    const r = useRouteMetrics(scope, {
      from: FROM, to: TO, redMdp: MDP, env: '', familyId: 'http', famGrpc: false, famOpt: {}, showInfra: false, enabled: true, lang: 'en',
    });
    const q = metricQuery({ metric: 'm', agg: 'avg' });
    return <div className="ov-grid ov-charts-3"><RouteMetricCards m={r} lang="en" redMdp={MDP} famGrpc={false} syncKey="k"
      rtQuery={q} tputQuery={q} onRtExpand={() => {}} onTputExpand={() => {}} storageSuffix={scope.pod ? '-pod' : undefined} /></div>;
  }
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root!.render(<MemoryRouter><QueryClientProvider client={qc}><Probe /></QueryClientProvider></MemoryRouter>); });
  for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}
const keys = () => qc.getQueryCache().getAll().map(q => q.queryKey);
const lastPanels = () => {
  const by = new Map<string, Record<string, unknown>>();
  for (const p of m.panels) by.set(String(p.storageKey), p);
  return by;
};

describe('RouteMetricCards — servis Overview paritesi', () => {
  it('istekler ve sorgu anahtarları v0.10.2529 ile aynı (pod yok)', async () => {
    await render({ service: 'svc-alpha' });
    expect(m.tput[0]).toEqual(['svc-alpha', FROM, TO, undefined, MDP, { breakdown: 'route', rateWindow: 180, env: undefined }]);
    const step = m.rt[0].step;
    expect(m.rt[0]).toEqual({
      name: 'http_server_request_duration_seconds', agg: 'avg', groupBy: 'http.route',
      filters: encodeFilters([{ k: 'service.name', op: '=', v: ['svc-alpha'] }]), from: FROM, to: TO, step,
    });
    expect(keys()).toContainEqual(['service-metric-throughput', 'svc-alpha', FROM, TO, MDP, '', 'http', false]);
    expect(keys()).toContainEqual(['service-rt-avg-route', 'svc-alpha', 'http_server_request_duration_seconds', FROM, TO, step, '', 'http.route']);
  });
  it('iki kart: başlık, lejant anahtarı ve sorgu metni aynı', async () => {
    await render({ service: 'svc-alpha' });
    const p = lastPanels();
    const rt = p.get('ov-response-time-metric-v2')!;
    const tp = p.get('ov-throughput-metric-v2')!;
    expect(rt.title).toBe('Response time · avg (by route)');
    expect(rt.emptyHint).toBe('http_server_request_duration_seconds · service.name = svc-alpha');
    expect(rt.queryText).toBe(`avg(http_server_request_duration_seconds) by (http.route), service.name="svc-alpha", step=${String(m.rt[0].step)}s`);
    expect(tp.queryText).toBe(`metric=http_server_request_duration_seconds_count · instrument=histogram · match=service_name · mdp=${MDP}`);
    expect(tp.unit).toBe('reqps');
    expect(host!.querySelectorAll('[data-testid="core-panel"]')).toHaveLength(2);
  });
});

describe('RouteMetricCards — pod kapsamı', () => {
  it('?pod= gider; Response time sunucunun çözdüğü pod etiketiyle süzülür', async () => {
    await render({ service: 'svc-alpha', pod: 'pod-alpha-7f9c' });
    expect(m.tput[0][5]).toEqual({ breakdown: 'route', rateWindow: 180, env: undefined, pod: 'pod-alpha-7f9c' });
    expect(m.rt[0].filters).toBe(encodeFilters([
      { k: 'service.name', op: '=', v: ['svc-alpha'] },
      { k: 'resource.host.name', op: '=', v: ['pod-alpha-7f9c'] },
    ]));
    const p = lastPanels();
    expect(p.get('ov-response-time-metric-v2-pod')?.emptyHint).toBe('http_server_request_duration_seconds · service.name = svc-alpha · resource.host.name = pod-alpha-7f9c');
    expect(p.has('ov-throughput-metric-v2-pod')).toBe(true);
  });
  it('pod etiketi çözülmediyse Response time sorgusu gitmez (servis geneli çizilmez)', async () => {
    m.podLabel = undefined;
    await render({ service: 'svc-alpha', pod: 'pod-alpha-7f9c' });
    expect(m.tput).toHaveLength(1);
    expect(m.rt).toHaveLength(0);
  });
});
