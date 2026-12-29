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
  scope: {} as Record<string, unknown>, executed: '',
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
          ...m.scope,
          ...(opts?.pod ? { pod: opts.pod, ...(m.podLabel ? { podLabel: m.podLabel } : {}) } : {}),
        };
      }),
      metricQueryFull: vi.fn(async (q: Record<string, unknown>) => {
        m.rt.push(q);
        return { ...(m.executed ? { meta: { executed: m.executed } } : {}), series: [{ groupKey: ['/api/orders'], points: [{ time: 1e9, value: 0.02 }, { time: 2e9, value: 0.03 }] },
          { groupKey: ['/app/demo/checkLiveness'], points: [{ time: 1e9, value: 0.001 }] }] };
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

import { metricScopeFilters, routeSeriesName, RouteMetricCards, scopeWiderNote, useRouteMetrics, type RouteScope } from './RouteMetricCards';
import { metricQuery } from '@/lib/metricQuery';

const FROM = 1_795_846_000e9, TO = 1_795_847_800e9, MDP = 300;
let root: Root | null = null;
let host: HTMLDivElement | null = null;
let qc: QueryClient;
afterEach(() => { act(() => root?.unmount()); root = null; host?.remove(); m.tput = []; m.rt = []; m.panels = []; m.podLabel = 'resource.host.name'; m.scope = {}; });

async function render(scope: RouteScope, env = '', cluster = '', byCluster?: boolean, showInfra = false) {
  function Probe() {
    const r = useRouteMetrics(scope, {
      from: FROM, to: TO, redMdp: MDP, env, cluster, familyId: 'http', famGrpc: false, famOpt: {}, showInfra, byCluster, enabled: true, lang: 'en',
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

// v0.10.2721 (H6/H7/H19) — ortam + cluster: Throughput isteği ikisini de taşır;
// Response time sunucunun çözdüğü etiketle süzülür (deployment.environment değil).
describe('RouteMetricCards — ortam ve cluster kapsamı', () => {
  const applied = {
    label: 'deployment_environment_name', source: 'default' as const, applied: true,
    terms: [
      { role: 'env', want: 'uat', label: 'deployment_environment_name', values: ['x-uat'], tier: 'prefix' as const },
      { role: 'cluster', want: 'cl-a', label: 'k8s_cluster_name', values: ['cl-a', 'cl-a2'], tier: 'exact' as const },
    ],
  };
  it('çözülen etiket ve değer iki isteğe de girer', async () => {
    m.scope = { source: 'vm', envScope: applied };
    await render({ service: 'svc-alpha' }, 'uat', 'cl-a');
    expect(m.tput[0][5]).toMatchObject({ env: 'uat', cluster: 'cl-a' });
    expect(m.rt[0].filters).toBe(encodeFilters([
      { k: 'service.name', op: '=', v: ['svc-alpha'] },
      { k: 'deployment_environment_name', op: 'IN', v: ['x-uat'] },
      { k: 'k8s_cluster_name', op: 'IN', v: ['cl-a', 'cl-a2'] },
    ]));
    expect(lastPanels().get('ov-throughput-metric-v2')!.note).toBeNull();
  });
  it('uygulanamadıysa süzgeçsiz çizilir ve iki kart da bunu yazar', async () => {
    m.scope = { source: 'vm', envAmbiguous: true, envScope: { ...applied, applied: false } };
    await render({ service: 'svc-alpha' }, 'uat', 'cl-a');
    expect(m.rt[0].filters).toBe(encodeFilters([{ k: 'service.name', op: '=', v: ['svc-alpha'] }]));
    expect(lastPanels().get('ov-throughput-metric-v2')!.note).toBe('all environments · all clusters');
    expect(String(lastPanels().get('ov-response-time-metric-v2')!.note)).toContain('all environments · all clusters');
  });
  it('kapsamda seri yok: "bu süzgeçte veri yok", kimlik teşhisi değil', async () => {
    m.scope = { source: 'vm', envScope: applied, scopeEmpty: true, series: [] };
    await render({ service: 'svc-alpha' }, 'uat');
    expect(lastPanels().get('ov-throughput-metric-v2')!.emptyReason).toBeTruthy();
    expect(host!.querySelector('details')).toBeNull();
  });
  it('iki ortam ve iki cluster ayrı önbellek anahtarı', async () => {
    const seen = new Set<string>();
    for (const [e, c] of [['uat', ''], ['prod', ''], ['uat', 'cl-a'], ['uat', 'cl-b']]) {
      await render({ service: 'svc-alpha' }, e, c);
      // Metrik adı çözülmeden kurulan (kapalı) sorgu sayılmaz: yalnız istek atanlar.
      const k = qc.getQueryCache().getAll().filter(q => q.state.data !== undefined).map(q => JSON.stringify(q.queryKey));
      expect(k).toHaveLength(2);
      for (const x of k) { expect(seen.has(x)).toBe(false); seen.add(x); }
      act(() => root?.unmount()); root = null; host?.remove();
    }
  });
  it('saf: ClickHouse (envScope yok) OTel anahtarları; kesişimi boş terim süzmez', () => {
    expect(metricScopeFilters('uat', 'cl-a', undefined)).toEqual([
      { k: 'deployment.environment', op: '=', v: ['uat'] }, { k: 'cluster', op: '=', v: ['cl-a'] },
    ]);
    const t = (values: string[]) => ({ role: 'env' as const, want: 'x', label: 'l', values, tier: 'exact' as const });
    expect(metricScopeFilters('x', '', { label: 'l', source: 'default', applied: true, terms: [t(['a']), t(['b'])] })).toEqual([]);
    expect(scopeWiderNote('uat', '', true, 'tr')).toBe('tüm ortamlar');
    expect(scopeWiderNote('uat', 'cl-a', false, 'tr')).toBeNull();
  });
});

describe('RouteMetricCards — sağlık rotaları', () => {
  const rtNames = () => (lastPanels().get('ov-response-time-metric-v2')!.items as { name: string }[]).map(i => i.name);
  it('Response time da gizler; kutu açılınca gösterir', async () => {
    await render({ service: 'svc-alpha' });
    expect(rtNames()).toEqual(['/api/orders']);
    act(() => root?.unmount()); host?.remove();
    await render({ service: 'svc-alpha' }, '', '', undefined, true);
    expect(rtNames()).toContain('/app/demo/checkLiveness');
  });
});
describe('RouteMetricCards — sorguyu göster', () => {
  const shown = async () => {
    const menu = lastPanels().get('ov-response-time-metric-v2')!.menuExtra as { key: string; label: string; onClick: () => void }[];
    act(() => menu.find(a => /query/i.test(a.label))!.onClick());
    return document.querySelector('[role="dialog"][aria-label="Metric query"] pre')?.textContent;
  };
  afterEach(() => { m.executed = ''; });
  it('sunucunun çalıştırdığı sorguyu verir; yoksa özet kalır', async () => {
    m.executed = 'sum(rate(x_sum[5m])) / sum(rate(x_count[5m]))';
    await render({ service: 'svc-alpha' });
    expect(await shown()).toBe(m.executed);
    act(() => root?.unmount()); host?.remove(); m.executed = '';
    await render({ service: 'svc-alpha' });
    expect(await shown()).toContain('avg');
  });
});
describe('RouteMetricCards — cluster kırılımı', () => {
  it('sunucunun çözdüğü etiketle iki kart da bölünür', async () => {
    m.scope = { clusterLabel: 'deployment_environment_name', series: [{ groupKey: ['/api/orders', 'prod-a'], points: [{ time: 1e9, value: 2 }] }] };
    await render({ service: 'svc-alpha' }, '', '', true);
    expect((m.tput[0][5] as { breakdown: string }).breakdown).toBe('route_cluster');
    expect(m.rt[0].groupBy).toBe('http.route,deployment_environment_name');
    expect((lastPanels().get('ov-throughput-metric-v2')!.items as { name: string }[])[0].name).toBe('/api/orders · prod-a');
  });
  it('etiket yoksa bölünmez ve kartta yazar', async () => {
    m.scope = { clusterLabel: '' };
    await render({ service: 'svc-alpha' }, '', '', true);
    expect(m.rt[0].groupBy).toBe('http.route');
    expect(lastPanels().get('ov-throughput-metric-v2')!.note).toBe('this metric has no cluster label, not split');
  });
  it('ad: boş route ve boş cluster ayrı ayrı söylenir', () => {
    expect(routeSeriesName(['', 'prod-a'], true, 'en')).toMatch(/ · prod-a$/);
    expect(routeSeriesName(['/a', ''], true, 'en')).toBe('/a · (no cluster)');
    expect(routeSeriesName(['/a'], false, 'en')).toBe('/a');
  });
});
