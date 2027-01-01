// @vitest-environment jsdom
// Host entity sayfası (operatör 2026-12-16: host birinci sınıf entity, kendi
// sayfası). Üç şekil: system.* + süreç metrikli host, yalnız span'li host
// (metrik yok), bilinmeyen host (boş durum). Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { EntityDetailResponse, HostDetail, HostLogsResponse, HostStack } from '@/lib/types';

const m = vi.hoisted(() => ({
  entity: null as unknown,
  detail: null as unknown,
  stack: null as unknown,
  services: [] as unknown[],
  servicesAsked: 0,
  problems: { items: [], truncated: false } as unknown,
  logs: [] as unknown[],
  events: null as unknown,
  place: null as unknown,
  app: [] as unknown[],
  charts: [] as { unit?: string; names: string[]; n: number[]; lines?: string[] }[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      hostProblems: async () => m.problems,
      entity: async () => { if (!m.entity) throw new Error('HTTP 404: not found'); return m.entity; },
      hostDetail: async () => m.detail,
      hostStack: async () => m.stack,
      hostServices: async () => { m.servicesAsked++; return m.services; },
      hostPlace: async () => m.place,
      hostAppUsage: async () => ({ host: 'x', services: m.app }),
      hostLogs: async (p: unknown) => { m.logs.push(p); return m.events; },
      serviceRuntime: async () => ({ service: 'svc-orders', language: 'dotnet', os: 'windows' }),
    },
  };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: ({ series, unit, thresholds }: { series: { groupKey: string[]; points: unknown[] }[]; unit?: string; thresholds?: { label?: string }[] }) => {
    m.charts.push({ unit, names: series.map(s => s.groupKey[0]), n: series.map(s => s.points.length), lines: thresholds?.map(x => x.label ?? '') });
    return null;
  },
}));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));

import EntityDetail from '@/pages/EntityDetail';

const NOW_S = Math.floor(Date.now() / 1000 / 60) * 60;
const ENT = (lastSeen: string): EntityDetailResponse => ({
  entity: { type: 'host', clusterId: '(host)', id: 'host:win-host-01', name: 'win-host-01', source: 'span', validFrom: lastSeen, firstSeen: lastSeen, lastSeen },
  parents: [], children: {}, lifetimes: [], atMatch: true, live: true, stable: false, services: ['svc-orders', 'svc-pay'],
} as EntityDetailResponse);
const SYS: HostDetail = {
  host: 'win-host-01', trendSource: 'system',
  now: { cpuPct: 53, memPct: 61, memBytes: 9 * 2 ** 30, memTotalBytes: 16 * 2 ** 30 },
  services: [{ service: 'svc-orders', cpuPct: 3, memBytes: 300 * 2 ** 20, lastSeen: NOW_S * 1e9 }],
  trend: [
    { bucket: NOW_S - 180, cpuPct: 50, memBytes: 8e9, memPct: 50, procCpuPct: 2, procMemBytes: 3e8 },
    { bucket: NOW_S - 120, cpuPct: null, memBytes: null, memPct: null, procCpuPct: null, procMemBytes: null },
    { bucket: NOW_S - 60, cpuPct: 53, memBytes: 9e9, memPct: 61, procCpuPct: 3, procMemBytes: 3e8 },
  ],
};

const EVENTS = {
  total: 1, source: 'logs', logsBackend: 'elasticsearch',
  logs: [{ timestamp: 1e18, body: '{"provider":{"name":"Disk"},"message":"low space"}', attributes: {} }],
} as unknown as HostLogsResponse;
const NO_STACK: HostStack = { host: 'win-host-01', kind: '', disks: [], diskIO: [], network: [] };
const ser = (k: string, v: number) => ({ groupKey: [k], points: [{ time: NOW_S * 1e9, value: v }] });

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url: string): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <Routes><Route path="/entity" element={<EntityDetail />} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait();
  return host;
}

beforeEach(() => {
  m.problems = { items: [], truncated: false }; m.charts = []; m.entity = null; m.detail = null; m.stack = NO_STACK; m.logs = []; m.services = []; m.servicesAsked = 0;
  m.place = { host: 'win-host-01', matches: 0, pod: null, reported: false }; m.app = []; m.events = EVENTS;
});
const unmount = () => { act(() => root?.unmount()); host?.remove(); host = null; root = null; };
afterEach(unmount);

describe('HostEntityPage', () => {
  it('host with system.* metrics: header, now block, host + process series (gap kept), services from entity ∪ metrics', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-page"]')).toBeTruthy();
    expect(el.textContent).toContain('win-host-01');
    expect(el.textContent).toContain('windows');
    expect(el.querySelector('[data-testid="host-state"]')?.textContent).toBe('up');
    expect(el.querySelector('a[href="/hosts"]')).toBeTruthy();
    // every tile names what it is a share of
    const tiles = el.querySelector('[data-testid="host-tiles"]')?.textContent ?? '';
    expect(tiles).toContain('53%');
    expect(tiles).toContain('9.00 GiB of the 16.0 GiB on the server');
    // total memory is a line in the memory chart, not a chart of its own
    expect(m.charts.find(c => c.unit === 'bytes')?.lines).toEqual(['Server total 16.0 GiB']);
    expect([...el.querySelectorAll('[data-testid^="host-chart-"]')].map(x => x.getAttribute('data-testid'))).toEqual(['host-chart-cpu', 'host-chart-mem']);
    const cpu = m.charts.find(c => c.unit === 'percent' && c.names.includes('processes'));
    expect(cpu?.names).toEqual(['host', 'processes']);
    expect(cpu?.n).toEqual([2, 2]); // null minute is a gap, not a 0 point
    const rows = [...el.querySelectorAll('table[aria-label="Services on this server"] tbody tr')].map(r => r.textContent);
    expect(rows).toHaveLength(2);
    expect(el.querySelector('a[href^="/service"]')).toBeTruthy();
    expect(el.textContent).not.toContain('Agent');
  });

  it('host known only from spans: no charts, honest no-metric line, services from the entity relation', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { host: 'win-host-01', services: [], trend: [] } satisfies HostDetail;
    const el = await mount('/entity?id=host%3Awin-host-01');
    expect(m.servicesAsked).toBe(0); // not a Windows server
    expect(el.querySelector('[data-testid="host-win-services"]')).toBeNull();
    expect(el.querySelector('[data-testid="host-no-metrics"]')).toBeTruthy();
    expect(m.charts).toHaveLength(0);
    expect(el.querySelector('[data-testid="host-state"]')?.textContent).toBe('up');
    expect(el.querySelectorAll('table[aria-label="Services on this server"] tbody tr')).toHaveLength(2);
  });

  it('IIS host: IIS section with pools and sites, notes, disks; the event log is read only on request', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = {
      host: 'win-host-01', kind: 'iis', diskIO: [ser('write', 5)], network: [ser('transmit', 7)],
      disks: [{ name: 'E:', usedPct: 88, freeBytes: 2 ** 30, totalBytes: 2 ** 33 }],
      windows: { processorQueue: [ser('', 3)], pageFilePct: [], committedBytes: [ser('', 8e9)] },
      iis: {
        sites: [{ name: 'orders-site', requestsPerSec: 42, getPerSec: 31, postPerSec: 11, connections: 121, sentPerSec: 100, recvPerSec: 40 }],
        pools: [
          { name: 'pay', state: 'stopped', sinceSec: 960, sinceAtLeast: false, queue: 0, oldestMs: 0, rejected: 612 },
          { name: 'orders', state: 'running', sinceSec: 86400, sinceAtLeast: false, queue: 1, oldestMs: 4, rejected: 0 },
        ],
        requests: [ser('orders-site', 42)], connections: [ser('orders-site', 121)], rejectedPerMin: [ser('pay', 39)], network: [ser('sent', 100)],
      },
    } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-kind"]')?.textContent).toBe('Windows server · IIS');
    expect(el.querySelector('[data-testid="host-sentence"]')?.textContent).toMatch(/^Application pool pay has been stopped for 16 min; 612 requests were rejected in the selected range\. Disk E: is 88% full/);
    expect(el.querySelector('[data-testid="host-problems"]')?.textContent).toBe('No open problem on the services of this server. A stopped pool does not open a problem or send a notification; it shows only here and in the list.');
    expect(el.querySelector('[data-testid="host-tiles"]')?.textContent).toMatch(/^Rejected requests39\/min/);
    const pools = [...el.querySelectorAll('table[aria-label="Application pools"] tbody tr')].map(r => r.textContent);
    expect(pools).toHaveLength(2);
    expect(pools[0]).toContain('pay');
    expect(el.querySelectorAll('table[aria-label="Sites"] tbody tr')).toHaveLength(1);
    expect(el.querySelectorAll('table[aria-label="Disks"] tbody tr')).toHaveLength(1);
    // the classic parts stay
    expect(el.querySelectorAll('table[aria-label="Services on this server"] tbody tr')).toHaveLength(2);
    expect(m.charts.some(c => c.unit === 'percent' && c.names.includes('processes'))).toBe(true);
    // detail charts are open on arrival (operator, 2026-12-28)
    for (const id of ['iis-req', 'iis-rejected']) expect(el.querySelector(`[data-testid="host-chart-${id}"]`)).toBeTruthy();
    for (const id of ['iis-conn', 'iis-net', 'disk', 'net']) expect(el.querySelector(`[data-testid="host-chart-${id}"]`)).toBeTruthy();
    expect(el.querySelector('[data-testid="host-chart-win-committed"]')?.textContent).toContain('Committed memory');
    // page file has no data: no empty chart
    expect(el.querySelector('[data-testid="host-chart-win-page"]')).toBeNull();
    expect(m.logs).toHaveLength(0);
    const show = [...el.querySelectorAll('button')].find(b => b.textContent === 'Show');
    await act(async () => { show!.click(); });
    await wait();
    expect(m.logs).toHaveLength(1);
    // no own service name reported: the host name is the service
    expect(m.logs[0]).toMatchObject({ host: 'win-host-01', service: 'win-host-01', severity: 17, limit: 10 });
    expect(el.textContent).toContain('low space');
  });

  it('a site opens its own charts; a site or pool traced under the same name links to its service', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    const site = (name: string) => ({ name, requestsPerSec: 1, getPerSec: 1, postPerSec: 0, connections: 2, sentPerSec: 1, recvPerSec: 1 });
    m.stack = { ...NO_STACK, kind: 'iis', iis: {
      sites: [site('Svc Orders'), site('intranet')],
      pools: [{ name: 'svc-pay', state: 'running', sinceSec: 60, sinceAtLeast: false, queue: 0, oldestMs: 0, rejected: 0 }],
      requests: [ser('Svc Orders', 4), ser('intranet', 1)], connections: [ser('intranet', 2)], rejectedPerMin: [], network: [],
    } } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    const row = (name: string) => [...el.querySelectorAll<HTMLElement>('table[aria-label="Sites"] tbody tr')].find(r => r.textContent?.startsWith(name))!;
    expect(row('Svc Orders').querySelector('a')?.getAttribute('href')).toContain('svc-orders');
    expect(row('intranet').querySelector('a')).toBeNull();
    expect(el.querySelector('table[aria-label="Application pools"] tbody a')?.getAttribute('href')).toContain('svc-pay');
    m.charts = [];
    await act(async () => { row('intranet').click(); });
    await wait();
    const box = el.querySelector('[data-testid="host-iis-site"]')!;
    expect(box.querySelectorAll('[data-testid^="host-chart-site-"]')).toHaveLength(2);
    expect(m.charts.some(c => c.names.join() === 'intranet')).toBe(true);
    await act(async () => { row('intranet').click(); });
    expect(el.querySelector('[data-testid="host-iis-site"]')).toBeNull();
  });

  it('Windows services: the failed one is in the sentence and on top, the running ones come on request', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, kind: 'windows', disks: [{ name: 'C:', usedPct: 40, freeBytes: 6e9, totalBytes: 1e10 }] };
    m.services = [
      { name: 'Old', display: 'Old', state: 'failed', auto: true, exitCode: '5', sinceSec: 60 },
      { name: 'Orders', display: 'Orders Service', state: 'failed', auto: true, exitCode: '1067', sinceSec: 720, alarming: true },
      { name: 'Batch', display: 'Batch', state: 'stopped', auto: false },
      { name: 'Spooler', display: 'Print Spooler', state: 'running', auto: true },
      { name: 'Web', display: 'Web', state: 'running', auto: true },
    ];
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-sentence"]')?.textContent).toContain('The service Orders Service stopped with an error.');
    const sec = el.querySelector('[data-testid="host-win-services"]')!;
    expect(sec.textContent).toContain('2 stopped with an error, 2 running, 1 stopped');
    const rows = () => [...sec.querySelectorAll('tbody tr')].map(r => r.textContent);
    expect(rows()).toHaveLength(3);
    expect(rows()[0]).toBe('Orders Service OrdersStopped with an errorEnded unexpectedly (1067)12 minAutomatic');
    expect(rows()[1]).toContain('Error code 5');
    await act(async () => { [...sec.querySelectorAll('button')].find(b => b.textContent === 'Show the 2 running services')!.click(); });
    expect(rows()).toHaveLength(5);
  });

  it('performance counters switched off: the event log stays, under the own service name', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, service: 'branch-web', kind: 'windows' } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-windows"]')).toBeNull();
    expect(el.querySelector('[data-testid="host-missing"]')?.textContent).toContain('Windows counters');
    await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent === 'Show')!.click(); });
    await wait();
    expect(m.logs[0]).toMatchObject({ service: 'branch-web' });
  });

  it('own service name differs from the host name: events are read under the service, scoped to this host', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, service: 'branch-web', kind: 'windows', windows: { processorQueue: [ser('', 3)], pageFilePct: [], committedBytes: [ser('', 8e9)] } } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(m.logs).toHaveLength(0);
    const all = el.querySelector('[data-testid="host-events"] a[href^="/logs"]')!.getAttribute('href')!;
    expect(new URLSearchParams(all.split('?')[1]).get('service')).toBe('branch-web');
    expect(new URLSearchParams(all.split('?')[1]).get('q')).toBe('host:"win-host-01"');
    await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent === 'Show')!.click(); });
    await wait();
    expect(m.logs[0]).toMatchObject({ host: 'win-host-01', service: 'branch-web', severity: 17 });
  });

  const openEvents = async (events: Partial<HostLogsResponse>) => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, kind: 'windows' } satisfies HostStack;
    m.events = { ...EVENTS, ...events };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent === 'Show')!.click(); });
    await wait();
    const sec = el.querySelector('[data-testid="host-events"]')!;
    return { sec, note: () => sec.querySelector('[data-testid="host-events-note"]')?.textContent ?? '',
      more: () => [...sec.querySelectorAll('button')].find(b => b.textContent === 'Show more'), link: () => sec.querySelector('a[href^="/logs"]') };
  };
  const rows = (n: number) => Array.from({ length: n }, (_, i) => ({ ...EVENTS.logs[0], timestamp: 1e18 - i }));

  it('main log store: an empty list is only "no errors"; no "show more" there', async () => {
    const e = await openEvents({ logs: [] });
    expect(e.note()).toBe('No error events in this window'); // switch off: no advice about the agent
    expect(e.link()).toBeTruthy();
    unmount();
    const full = await openEvents({ logs: rows(10) });
    expect(full.note()).toBe('');
    expect(full.more()).toBeUndefined();
  });

  it('"logs: on" is suggested only when the server log table has never seen this server', async () => {
    const e = await openEvents({ logs: [], neverSeen: true });
    expect(e.note()).toContain('logs: on');
    unmount();
    const found = await openEvents({ neverSeen: true }); // an old agent's events are in the main store
    expect(found.note()).toBe('');
  });

  it('server log table: a window it does not cover from the start is named, and Logs stays linked', async () => {
    const part = await openEvents({ source: 'server_logs', logsBackend: 'clickhouse', completeFrom: new Date(Date.now() - 60_000).toISOString() });
    expect(part.note()).toMatch(/^Events before .+ may be missing from this list\.$/);
    expect(part.link()).toBeTruthy(); // the older rows are in Logs
    unmount();
    const own = await openEvents({ logs: [], source: 'server_logs', logsBackend: 'clickhouse' });
    expect(own.note()).toBe('No error events in this window');
    expect(own.link()).toBeNull(); // these rows are not in Logs
  });

  it('server log table: "show more" reads the next step into a sortable table', async () => {
    const e = await openEvents({ logs: rows(10), source: 'server_logs' });
    m.events = { ...EVENTS, logs: rows(40), source: 'server_logs' };
    await act(async () => { e.more()!.click(); });
    await wait();
    expect(m.logs.at(-1)).toMatchObject({ limit: 100 });
    expect(e.sec.querySelectorAll('table[aria-label="Errors in the event log"] tbody tr')).toHaveLength(40);
    expect(e.more()).toBeUndefined();
  });

  it('host without IIS or Windows counters: no extra sections', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-kind"]')?.textContent).toBe('Server');
    for (const id of ['host-iis', 'host-iis-more', 'host-windows', 'host-events', 'host-io', 'host-failed']) expect(el.querySelector(`[data-testid="${id}"]`)).toBeNull();
  });

  it('server charts sit right under the tiles, with disks; small use of a big server stays readable', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { ...SYS, now: { cpuPct: 12, memPct: 13, memBytes: 16 * 2 ** 30, memTotalBytes: 128 * 2 ** 30 } };
    m.stack = { ...NO_STACK, kind: 'iis', iis: { sites: [], pools: [], requests: [ser('a', 1)], connections: [], rejectedPerMin: [], network: [] },
      disks: [{ name: 'C:', usedPct: 87, freeBytes: 20e9, totalBytes: 149e9 }], diskUsed: [ser('C:', 87)] };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    const ids = [...el.querySelectorAll('[data-testid^="host-chart-"]')].map(x => x.getAttribute('data-testid'));
    expect(ids.slice(0, 4)).toEqual(['host-chart-cpu', 'host-chart-mem', 'host-chart-disk-used', 'host-chart-iis-req']);
    expect(el.querySelector('[data-testid="host-chart-mem"]')?.textContent).toBe('Memory · 16.0 GiB of 128 GiB');
    expect(m.charts.find(c => c.unit === 'bytes')?.lines).toBeUndefined();
  });

  it('no CPU data: disk and network charts are open, on the selected range', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { host: 'win-host-01', services: [], trend: [] } satisfies HostDetail;
    m.stack = { ...NO_STACK, diskIO: [ser('write', 5)], network: [ser('transmit', 7)], disks: [{ name: '/', usedPct: 40, freeBytes: 1, totalBytes: 2 }] };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    for (const id of ['disk', 'net']) expect(el.querySelector(`[data-testid="host-chart-${id}"]`)).toBeTruthy();
    expect(el.querySelector('[data-testid="host-no-metrics"]')).toBeNull();
    expect(el.querySelector('[data-testid="host-missing"]')?.textContent).toContain('total CPU and memory of the server');
  });

  it('an old process value is not shown as current', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { ...SYS, services: [{ service: 'svc-pay', cpuPct: 7, memBytes: 2 ** 30, lastSeen: (Date.now() - 16 * 60_000) * 1e6 }] };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    const row = [...el.querySelectorAll('table[aria-label="Services on this server"] tbody tr')].find(r => r.textContent?.startsWith('svc-pay'));
    expect(row?.textContent).toBe('svc-pay— last data 16 min ago— last data 16 min ago');
  });

  it('agent stopped, services still sending: the old server value is not shown as current', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { ...SYS, now: { ...SYS.now, lastSeen: NOW_S - 20 * 60 } };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-tiles"]')?.textContent).not.toContain('53%');
    expect(el.querySelector('[data-testid="host-sentence"]')?.textContent).toMatch(/^The server's CPU and memory measurement stopped:.*The services keep sending measurements\.$/);
  });

  it('a source that fails is named; it is not listed as "not collected"', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, failed: ['disks'] } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-failed"]')?.textContent).toContain('disks');
    expect(el.querySelector('[data-testid="host-missing"]')?.textContent).not.toMatch(/: disks|, disks/);
    expect(el.querySelector('[data-testid="host-sentence"]')?.textContent).toContain('not checked: disks');
  });

  it('open problems: a service problem is linked, a problem written to another pod is not', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.problems = { items: [
      { id: 'p1', service: 'svc-orders', rule: 'error rate', severity: 'warning' },
      { id: 'p2', service: 'svc-orders', rule: 'restart', pod: 'other-pod', severity: 'warning' },
    ], truncated: false };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    const links = [...el.querySelectorAll('[data-testid="host-problems"] a')];
    expect(links.map(a => a.getAttribute('href'))).toEqual(['/problems?problem=p1']);
    expect(links[0].textContent).toBe('svc-orders, error rate →');
  });

  it('the name is a pod: link when the place is known, plain words when not', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, pod: { matches: 1, ref: { clusterId: 'c1', cluster: 'cluster-a', namespace: 'shop', name: 'win-host-01' } } } satisfies HostStack;
    let el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-pod"] a')?.getAttribute('href')).toContain('/pod');
    act(() => root?.unmount()); host?.remove();
    m.stack = { ...NO_STACK, pod: { matches: 0 } } satisfies HostStack;
    el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-pod"]')?.textContent).toContain('its cluster is not known');
  });

  it('the version of the installed agent is next to the operating system; without a record nothing is written', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, kind: 'windows', osText: 'Windows Server 2022', agentVersion: '1.0.26' } satisfies HostStack;
    let el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-agent"]')?.textContent).toBe('Agent 1.0.26');
    expect(el.querySelector('[data-testid="host-agent"]')?.parentElement?.textContent).toContain('Windows Server 2022 · Agent 1.0.26 · ');
    unmount();
    m.stack = { ...NO_STACK, kind: 'windows', osText: 'Windows Server 2022' } satisfies HostStack;
    el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.textContent).toContain('Windows Server 2022');
    expect(el.querySelector('[data-testid="host-agent"]')).toBeNull();
  });

  it('unknown host: proper empty state with a way back to the list', async () => {
    m.entity = null;
    m.detail = { host: 'ghost-host', services: [], trend: [] } satisfies HostDetail;
    const el = await mount('/entity?id=host%3Aghost-host');
    expect(el.querySelector('[data-testid="host-page"]')).toBeNull();
    expect(el.textContent).toContain('No host with this name in this window');
    expect(el.querySelector('a[href="/hosts"]')).toBeTruthy();
  });

  it('host is a pod with an unknown cluster: the page says so, draws the application\'s own numbers, keeps the host view folded', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { ...SYS, trendSource: 'process' };
    m.place = { host: 'win-host-01', matches: 0, pod: null, reported: true };
    m.app = [{ service: 'svc-orders', runtime: 'jvm', cpuPct: 12, cpuCount: 2, memBytes: 3 * 2 ** 28, heapBytes: 2 ** 29, nonHeapBytes: 2 ** 28, heapLimitBytes: 2 ** 30, lastSeen: Date.now() * 1e6 }];
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    const box = el.querySelector('[data-testid="host-unplaced-pod"]')!;
    expect(box.querySelector('[data-testid="pod-lead"]')?.textContent).toContain('This is a pod; its cluster is not known');
    expect(box.querySelector('[data-testid="pod-app-usage"]')).toBeTruthy();
    expect(box.querySelector('table')?.textContent).toContain('svc-orders');
    expect(el.querySelector('[data-testid="host-page"]')).toBeNull();
    await act(async () => { [...el.querySelectorAll('button')].find(b => b.textContent?.trim() === 'Host view')!.click(); });
    await wait();
    expect(el.querySelector('[data-testid="host-page"]')).toBeTruthy();
  });

  it('unplaced pod: the problem line stays; the unread pod list is named; same-named pods are not charted together', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { ...SYS, trendSource: 'process' };
    m.place = { host: 'win-host-01', matches: 2, pod: null, reported: true, unread: ['kume-b'] };
    m.app = [{ service: 'svc-orders', runtime: 'jvm', cpuPct: 12, cpuCount: 2, memBytes: 3 * 2 ** 28, heapBytes: null, nonHeapBytes: null, heapLimitBytes: null, lastSeen: Date.now() * 1e6 }];
    m.problems = { items: [{ id: 'p1', service: 'svc-orders', rule: 'error rate', severity: 'warning' }], truncated: false };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid="host-problems"] a')?.getAttribute('href')).toBe('/problems?problem=p1');
    expect(el.querySelector('[data-testid="host-place-unread"]')?.textContent).toContain('kume-b');
    expect(el.querySelector('[data-testid="pod-app-usage"]')).toBeNull();
    expect(el.textContent).toContain('their measurements would mix');
  });

  it('host is a pod with a known place: link to the pod page, host view as before', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, pod: { matches: 1, ref: { clusterId: 'c-1', cluster: 'kume-a', namespace: 'shop', name: 'win-host-01' } } } satisfies HostStack;
    m.place = { host: 'win-host-01', matches: 1, reported: true, pod: { clusterId: 'c-1', cluster: 'kume-a', namespace: 'shop', name: 'win-host-01' } };
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    // söz bir kez söylenir: sunucu görünümü kendi satırını yinelemez
    expect(el.querySelectorAll('a[href^="/pod?"]')).toHaveLength(1);
    expect(el.querySelector('a[href^="/pod?"]')?.getAttribute('href')).toContain('cluster=kume-a');
    expect(el.querySelector('[data-testid="host-page"]')).toBeTruthy();
    expect(el.querySelector('[data-testid="host-pod"]')).toBeNull();
  });
});
