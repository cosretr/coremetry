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
  logs: [] as unknown[],
  events: null as unknown,
  charts: [] as { unit?: string; names: string[]; n: number[] }[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      entity: async () => { if (!m.entity) throw new Error('404 not found'); return m.entity; },
      hostDetail: async () => m.detail,
      hostStack: async () => m.stack,
      hostLogs: async (p: unknown) => { m.logs.push(p); return m.events; },
      serviceRuntime: async () => ({ service: 'svc-orders', language: 'dotnet', os: 'windows' }),
    },
  };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/MultiLineChart', () => ({
  MultiLineChart: ({ series, unit }: { series: { groupKey: string[]; points: unknown[] }[]; unit?: string }) => {
    m.charts.push({ unit, names: series.map(s => s.groupKey[0]), n: series.map(s => s.points.length) });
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
  services: [{ service: 'svc-orders', cpuPct: 3, memBytes: 300 * 2 ** 20, lastSeen: 1 }],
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

beforeEach(() => { m.charts = []; m.entity = null; m.detail = null; m.stack = NO_STACK; m.logs = []; m.events = EVENTS; });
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
    expect(el.textContent).toContain('Host now');
    const cpu = m.charts.find(c => c.unit === 'percent' && c.names.includes('processes'));
    expect(cpu?.names).toEqual(['host', 'processes']);
    expect(cpu?.n).toEqual([2, 2]); // null minute is a gap, not a 0 point
    expect(m.charts.some(c => c.unit === 'bytes')).toBe(true);
    const rows = [...el.querySelectorAll('table[aria-label="Services on this host"] tbody tr')].map(r => r.textContent);
    expect(rows).toHaveLength(2);
    expect(el.querySelector('a[href^="/service"]')).toBeTruthy();
    expect(el.textContent).not.toContain('Agent');
  });

  it('host known only from spans: no charts, honest no-metric line, services from the entity relation', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = { host: 'win-host-01', services: [], trend: [] } satisfies HostDetail;
    const el = await mount('/entity?id=host%3Awin-host-01');
    expect(el.querySelector('[data-testid="host-no-metrics"]')).toBeTruthy();
    expect(m.charts).toHaveLength(0);
    expect(el.querySelector('[data-testid="host-state"]')?.textContent).toBe('up');
    expect(el.querySelectorAll('table[aria-label="Services on this host"] tbody tr')).toHaveLength(2);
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
    expect(el.querySelector('[data-testid="host-kind"]')?.textContent).toBe('IIS server');
    expect(el.querySelector('[data-testid="host-notes"]')?.textContent).toContain('Application pool pay is stopped (16 min)');
    const pools = [...el.querySelectorAll('table[aria-label="Application pools"] tbody tr')].map(r => r.textContent);
    expect(pools).toHaveLength(2);
    expect(pools[0]).toContain('pay');
    expect(el.querySelectorAll('table[aria-label="Sites"] tbody tr')).toHaveLength(1);
    expect(el.querySelectorAll('table[aria-label="Disks"] tbody tr')).toHaveLength(1);
    // the classic parts stay
    expect(el.querySelectorAll('table[aria-label="Services on this host"] tbody tr')).toHaveLength(2);
    expect(m.charts.some(c => c.unit === 'percent' && c.names.includes('processes'))).toBe(true);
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

  it('performance counters switched off: the event log stays, under the own service name', async () => {
    m.entity = ENT(new Date().toISOString());
    m.detail = SYS;
    m.stack = { ...NO_STACK, service: 'branch-web', kind: 'windows' } satisfies HostStack;
    const el = await mount('/entity?id=host%3Awin-host-01&range=1h');
    expect(el.querySelector('[data-testid^="host-chart-win-"]')).toBeNull();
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
    const all = el.querySelector('[data-testid="host-windows"] a[href^="/logs"]')!.getAttribute('href')!;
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
    const sec = el.querySelector('[data-testid="host-windows"]')!;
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
    for (const id of ['host-iis', 'host-windows', 'host-kind', 'host-notes']) expect(el.querySelector(`[data-testid="${id}"]`)).toBeNull();
  });

  it('unknown host: proper empty state with a way back to the list', async () => {
    m.entity = null;
    m.detail = { host: 'ghost-host', services: [], trend: [] } satisfies HostDetail;
    const el = await mount('/entity?id=host%3Aghost-host');
    expect(el.querySelector('[data-testid="host-page"]')).toBeNull();
    expect(el.textContent).toContain('No host with this name in this window');
    expect(el.querySelector('a[href="/hosts"]')).toBeTruthy();
  });
});
