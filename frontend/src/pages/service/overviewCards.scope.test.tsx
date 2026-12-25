// @vitest-environment jsdom
// v0.10.2720 — Genel sekmesi kartlarının kapsamı (H8) ve sorgu kartının
// ekrana gelince okuması.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DBQueryStat, EndpointRow } from '@/lib/types';

vi.mock('@/lib/i18n', async orig => {
  const o = await orig<typeof import('@/lib/i18n')>();
  return { ...o, useLang: () => 'tr' as const, useT: () => (k: string) => o.t(k, 'tr') };
});
const m = vi.hoisted(() => ({ db: vi.fn(), rows: [] as unknown[] }));
vi.mock('@/lib/api', async orig => {
  const o = await orig<typeof import('@/lib/api')>();
  return { ...o, api: { ...o.api, serviceDBQueries: (...a: unknown[]) => { m.db(...a); return Promise.resolve(m.rows); } } };
});

import { DbCard } from './OverviewTables';
import { TopEndpointsCard } from './TopEndpointsCard';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const RANGE = { preset: '1h' } as const;
const FROM = 1_700_000_000e9;
const TO = FROM + 3600e9;
const q = (p: Partial<DBQueryStat>): DBQueryStat => ({
  statement: 'SELECT a', sampleStatement: 'SELECT a', dbSystem: 'postgresql', count: 10, errorCount: 0,
  avgMs: 1, p50Ms: 1, p95Ms: 1, p99Ms: 2, maxMs: 3, totalMs: 10, ...p,
} as DBQueryStat);
const EP = { service: 'svc-a', path: 'GET /a', calls: 100, errorRate: 0, p50Ms: 10, p99Ms: 90, avgMs: 20 } as EndpointRow;

let host: HTMLDivElement;
let root: Root;
async function mount(el: ReactNode, search = ''): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => { root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[`/s${search}`]}>{el}</MemoryRouter></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
beforeEach(() => { m.db.mockClear(); m.rows = [q({})]; localStorage.clear(); });
afterEach(() => { act(() => { root.unmount(); }); host.remove(); vi.unstubAllGlobals(); });

const db = <DbCard service="svc-a" range={RANGE} from={FROM} to={TO} />;

describe('sorgu kartı', () => {
  it('ortam ve cluster isteğe ve trace bağlantısına girer', async () => {
    const el = await mount(db, '?env=uat&cluster=c1');
    expect(m.db).toHaveBeenCalledWith('svc-a', { from: FROM, to: TO, limit: 50, env: 'uat', cluster: 'c1' });
    const href = el.querySelector('tbody td a')!.getAttribute('href')!;
    expect(href).toContain('env=uat');
    expect(href).toContain('cluster=c1');
    expect(el.textContent).not.toContain('tüm ortamlar');
  });
  it('ekrana gelmeden okumaz, gelince bir kez okur', async () => {
    let show: (() => void) | null = null;
    vi.stubGlobal('IntersectionObserver', class {
      constructor(cb: (e: { isIntersecting: boolean }[]) => void) { show = () => cb([{ isIntersecting: true }]); }
      observe() {}
      disconnect() {}
    });
    await mount(db);
    expect(m.db).not.toHaveBeenCalled();
    await act(async () => { show!(); });
    expect(m.db).toHaveBeenCalledTimes(1);
  });
});

describe('endpoint kartı daralamaz, bunu söyler', () => {
  const card = <TopEndpointsCard service="svc-a" range={RANGE} endpoints={[EP]} />;
  it.each([['?env=uat', 'tüm ortamlar'], ['?cluster=c1', "tüm cluster'lar"], ['?env=uat&cluster=c1', "tüm ortamlar · tüm cluster'lar"]])('%s', async (search, text) => {
    expect((await mount(card, search)).querySelector('.ov-card-h')!.textContent).toContain(text);
  });
  it('süzgeç yoksa not yok', async () => {
    expect((await mount(card)).textContent).not.toContain('tüm ');
  });
});
