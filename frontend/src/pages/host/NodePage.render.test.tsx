// @vitest-environment jsdom
// Node sayfası (/entity?id=node:<cluster>/<ad>; operatör onayı 2026-12-25).
// Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ClusterNodeRow, EntityDetailResponse, EntityServicesResponse, NodeDisk, NodeTopPods } from '@/lib/types';

const m = vi.hoisted(() => ({
  row: null as unknown, disk: null as unknown, top: null as unknown, problems: null as unknown, ent: null as unknown, svc: null as unknown, lat: null as unknown, diskArgs: [] as unknown[], trendArgs: [] as unknown[],
  charts: [] as { unit?: string; lines?: string[] }[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const fail = async () => { throw new Error('500'); };
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      entitySettings: async () => ({ enabled: true }),
      entity: async () => { if (m.ent instanceof Error) throw m.ent; return m.ent ?? ENT; },
      entityServices: async () => m.svc ?? SVC,
      entityLatency: async () => m.lat ?? ({ entity: ENT.entity.id, cluster: 'kume-a', latency: { entrySpans: 100, errors: 1, p50Ms: 5, p95Ms: 30, p99Ms: 80 } }),
      clusterNodes: async () => (m.row ? { cluster: 'kume-a', nodes: [m.row], count: 1 } : fail()),
      clusterResourceTrend: async (...a: unknown[]) => { m.trendArgs = a; const metric = a[1]; return { series: [{ name: '10.0.0.7', points: [{ bucket: 1, value: metric === 'cpu' ? 15 : 1e11 }] }] }; },
      nodeDisk: async (...a: unknown[]) => { m.diskArgs = a; return m.disk ?? fail(); },
      nodeTopPods: async () => m.top ?? fail(),
      hostProblems: async () => m.problems ?? fail(),
    },
  };
});
vi.mock('@/lib/queries', async (orig) => ({ ...(await orig<Record<string, unknown>>()), useEntityEnabled: () => ({ enabled: true, loading: false }) }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: ({ unit, thresholds }: { unit?: string; thresholds?: { label?: string }[] }) => { m.charts.push({ unit, lines: thresholds?.map(x => x.label ?? '') }); return null; },
}));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));

import EntityDetail from '@/pages/EntityDetail';

const ISO = new Date().toISOString();
const G = 2 ** 30;
const ENT = {
  entity: { type: 'node', clusterId: 'c1', id: 'node:c1/worker-07', name: 'worker-07', source: 'ksm', validFrom: ISO, firstSeen: ISO, lastSeen: ISO,
    labels: { internal_ip: '10.0.0.7', role: 'worker' } },
  cluster: { id: 'c1', name: 'kume-a' }, parents: [], children: { pod: 41 }, lifetimes: [], atMatch: true, live: true, stable: true, services: [],
} as unknown as EntityDetailResponse;
const seen = (pod: string, service: string) => ({ cluster: 'c1', namespace: 'shop', pod, service, spans: 10, errors: 0, avgMs: 4, firstSeen: ISO, lastSeen: ISO });
const SVC = {
  entity: ENT.entity.id, pods: [{ name: 'orders-0' }], services: [{ service: 'orders', pods: 1, spans: 10, errors: 0, avgMs: 4 }, { service: 'cart', pods: 1, spans: 5, errors: 0, avgMs: 4 }],
  rows: [seen('orders-0', 'orders'), seen('cart-0', 'cart')],
} as unknown as EntityServicesResponse;
const ROW: ClusterNodeRow = {
  cluster: 'kume-a', node: 'worker-07', role: 'worker', cpuCores: 15, memBytes: 146 * G, cpuPct: 47, memPct: 57, pods: 41, podCapacity: 250, netInBps: 84e6, netOutBps: 61e6,
  cpuCapacityCores: 32, memCapacityBytes: 256 * G, cpuAllocatableCores: 31, memAllocatableBytes: 250 * G, cpuRequestCores: 22, memRequestBytes: 180 * G, cpuLimitCores: 48, memLimitBytes: 300 * G,
  ready: 'true', diskUsedPct: 88, osImage: 'Linux 9', kubeletVersion: 'v1.30', taints: ['dedicated=batch:NoSchedule'],
};
const DISK: NodeDisk = { sizeBytes: 120 * G, freeBytes: 14 * G, trend: [{ bucket: 1, value: 88 }], recent: [] };
const TOP: NodeTopPods = { measured: 41, pods: [
  { namespace: 'shop', pod: 'orders-0', cpuCores: 0.72, memBytes: G, cpuLimitCores: 2, memLimitBytes: 2 * G },
  { namespace: 'shop', pod: 'cart-0', cpuCores: 0.5, memBytes: G, cpuLimitCores: null, memLimitBytes: null },
  { namespace: 'jobs', pod: 'batch-0', cpuCores: null, memBytes: 3 * G, cpuLimitCores: null, memLimitBytes: null },
] };

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
const id = (x: string) => host!.querySelector(`[data-testid="${x}"]`);

async function mount(): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/entity?id=node%3Ac1%2Fworker-07&range=1h']}>
          <Routes><Route path="/entity" element={<EntityDetail />} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait(); await wait();
  return host;
}

beforeEach(() => { m.svc = null; m.lat = null; m.row = ROW; m.disk = DISK; m.top = TOP; m.charts = []; m.problems = { items: [{ id: 'p1', severity: 'critical', service: 'orders', rule: 'error rate' }], truncated: false }; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

describe('node page', () => {
  it('sentence, problem line, tiles with denominators, total lines in the charts', async () => {
    await mount();
    expect(id('node-page')?.textContent).toMatch(/^Node · worker · ready/);
    expect(id('host-sentence')?.textContent).toMatch(/^Root disk is 88% full, 14\.0 GiB free\./);
    expect(id('host-problems')?.textContent).toContain('orders, error rate →');
    const tiles = id('node-tiles')?.textContent ?? '';
    for (const x of ['14.0 GiB of 120 GiB free', '15 of the 32 cores on the node', '146 GiB of the 256 GiB on the node', 'at most 250']) expect(tiles).toContain(x);
    expect(m.charts.flatMap(c => c.lines ?? [])).toEqual(expect.arrayContaining(['Node total 32', 'Node total 256 GiB']));
    // ölçüm IP ile de node adıyla da etiketli olabilir: istek ikisini taşır
    expect(m.diskArgs.slice(0, 3)).toEqual(['kume-a', '10.0.0.7', 'worker-07']);
    expect(m.trendArgs.slice(5)).toEqual(['10.0.0.7', 'worker-07']);
  });

  it('the lower tiles say what they count; no traces is explained above them', async () => {
    let el = await mount();
    expect(el.textContent).toContain('pods sending traces');
    expect(el.textContent).not.toContain('entity_seen_5m');
    expect(el.textContent).not.toContain('No traces came');
    expect(el.querySelector('[title="entity_seen_5m"]')?.textContent).toContain('in the selected range');
    act(() => root?.unmount()); host?.remove();
    m.svc = { ...SVC, pods: [], services: [], rows: [] };
    m.lat = { entity: ENT.entity.id, cluster: 'kume-a', latency: { entrySpans: 0, errors: 0, p50Ms: 0, p95Ms: 0, p99Ms: 0 } };
    el = await mount();
    expect(el.textContent).toContain('No traces came from the pods on this node in the selected range.');
    for (const w of ['pods sending traces', 'entry p99']) expect(el.textContent).toContain(w);
  });

  it('top pods: limits, no limit, problem on the service; "checked" is not the dash', async () => {
    const el = await mount();
    const rows = [...el.querySelectorAll('table[aria-label="Pods using this node most"] tbody tr')].map(r => [...r.querySelectorAll('td')].map(c => c.textContent));
    expect(rows).toHaveLength(3);
    expect(rows[0]).toEqual(['orders-0', 'orders', '0.72 / 2 cores', '1.00 GiB / 2.00 GiB', 'open problem: error rate']);
    expect(rows[1]).toEqual(['cart-0', 'cart', '0.5 cores · no limit', '1.00 GiB · no limit', 'no open problem']);
    expect(rows[2][1]).toBe('—');
  });

  it('service unknown to the node span list comes from the server match; the dash stays when there is none', async () => {
    m.top = { ...TOP, pods: TOP.pods.map(p => (p.pod === 'batch-0' ? { ...p, service: 'billing' } : p)).concat({ ...TOP.pods[2], pod: 'batch-1' }) };
    const el = await mount();
    const cells = [...el.querySelectorAll('table[aria-label="Pods using this node most"] tbody tr')].map(r => r.querySelectorAll('td')[1]);
    expect(cells[2].querySelector('a')?.getAttribute('href')).toContain('billing');
    expect(cells[3].textContent).toBe('—');
    expect(cells[3].querySelector('span[title]')?.getAttribute('title')).toBe('Service could not be matched');
  });

  it('a tiny value is not a row of decimals; only a value near its limit is coloured', async () => {
    m.top = { measured: 41, pods: [
      { namespace: 'shop', pod: 'orders-0', cpuCores: 0.000883, memBytes: 1.95 * G, cpuLimitCores: 2, memLimitBytes: 2 * G },
    ] };
    const el = await mount();
    const cells = [...el.querySelectorAll('table[aria-label="Pods using this node most"] tbody td')];
    expect(cells[2].textContent).toBe('<0.01 / 2 cores');
    expect(cells[2].querySelector('.cell-warn')).toBeNull();
    expect(cells[3].querySelector('.cell-warn')).toBeTruthy();
    expect(el.querySelectorAll('td a.sec')).toHaveLength(0);
  });

  it('all pods link; a limit on some containers only is not the limit of the pod; a same-named pod is not mixed in', async () => {
    m.top = { measured: 41, pods: [{ namespace: 'shop', pod: 'orders-0', cpuCores: 0.72, memBytes: G, cpuLimitCores: 0.1, memLimitBytes: 2 * G, cpuLimitPartial: true, memLimitPartial: true }] };
    m.problems = { items: [{ id: 'p2', severity: 'critical', service: 'other-service', pod: 'orders-0', rule: 'gc' }], truncated: false };
    const el = await mount();
    const cells = [...el.querySelectorAll('table[aria-label="Pods using this node most"] tbody td')].map(c => c.textContent);
    expect(cells.slice(2)).toEqual(['0.72 cores · some containers have no limit', '1.00 GiB · some containers have no limit', 'no open problem']);
    const all = [...el.querySelectorAll('a')].find(a => a.textContent === 'All 41 pods →');
    expect(all?.getAttribute('href')).toBe('/hosts?kind=pod&q=worker-07&range=1h');
  });

  it('existing content stays: services, latency, pod x service, labels and children (closed), capacity', async () => {
    const el = await mount();
    expect(el.textContent).toContain('Services on this node');
    const traces = [...el.querySelectorAll('a[href^="/traces?service="]')].map(a => new URLSearchParams(a.getAttribute('href')!.split('?')[1]));
    expect(traces).toHaveLength(2);
    // yalnız bu node'un trace'leri
    expect(traces.map(q => q.get('filters'))).toEqual(Array(2).fill('[{"k":"k8s.node.name","op":"=","v":["worker-07"]}]'));
    const heads = [...el.querySelectorAll('th')].map(x => x.textContent ?? '');
    expect(heads.join('|')).toContain('Spans/s');
    expect(id('host-missing')?.textContent).toContain('zone');
    expect(el.textContent).toContain('80 ms');
    expect(el.textContent).toContain('Pods × services (2)');
    for (const title of ['Reserved capacity', 'Technical detail']) {
      await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent === title)!.click(); });
    }
    expect(id('node-capacity')?.textContent).toContain('requested 22 · total limits 48 · open to pods 31 · requested share 71%');
    for (const x of ['Linux 9', 'v1.30', 'dedicated=batch:NoSchedule', '10.0.0.7', 'role=worker', 'pod × 41']) expect(id('node-tech')?.textContent).toContain(x);
  });

  it('failed sources empty only their own part and are said out loud', async () => {
    m.row = null; m.disk = null; m.top = null; m.problems = null;
    const el = await mount();
    expect(id('host-sentence')?.textContent).toContain('could not be checked');
    expect(id('host-problems')?.textContent).toContain('Open problems could not be read');
    expect(el.textContent).toContain('Pod measurements could not be read');
    expect(el.textContent).toContain('Root disk could not be read');
    expect(id('host-chart-node-cpu')).toBeTruthy();
    expect(el.textContent).toContain('Services on this node');
  });

  // Operatör 2026-12-29: listedeki node'un sayfası "Record not found" diyordu (envanterde satırı yok).
  it('envanterde olmayan node canlı metrikle açılır ve bunu yazar', async () => {
    m.ent = { ...ENT, liveOnly: true };
    const el = await mount();
    expect(el.textContent).toContain('Not in the inventory; details come from live metrics');
    expect(el.querySelector('[data-testid="node-tiles"]')).not.toBeNull();
    m.ent = null;
  });

  it.each([
    ['HTTP 404: {"error":"not found"}', 'Record not found.', 'Could not read'],
    ['HTTP 502: {"error":"timeout"}', 'Could not read the record.', 'not found'],
  ])('%s → doğru cümle', async (msg, want, not) => {
    m.ent = new Error(msg);
    const el = await mount();
    expect(el.textContent).toContain(want);
    expect(el.textContent).not.toContain(not);
    m.ent = null;
  });
});
