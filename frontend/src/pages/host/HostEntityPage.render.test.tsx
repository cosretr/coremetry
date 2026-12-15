// @vitest-environment jsdom
// Host entity sayfası (operatör 2026-12-16: host birinci sınıf entity, kendi
// sayfası). Üç şekil: system.* + süreç metrikli host, yalnız span'li host
// (metrik yok), bilinmeyen host (boş durum). Sentetik adlar.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { EntityDetailResponse, HostDetail } from '@/lib/types';

const m = vi.hoisted(() => ({
  entity: null as unknown,
  detail: null as unknown,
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

beforeEach(() => { m.charts = []; m.entity = null; m.detail = null; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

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

  it('unknown host: proper empty state with a way back to the list', async () => {
    m.entity = null;
    m.detail = { host: 'ghost-host', services: [], trend: [] } satisfies HostDetail;
    const el = await mount('/entity?id=host%3Aghost-host');
    expect(el.querySelector('[data-testid="host-page"]')).toBeNull();
    expect(el.textContent).toContain('No host with this name in this window');
    expect(el.querySelector('a[href="/hosts"]')).toBeTruthy();
  });
});
