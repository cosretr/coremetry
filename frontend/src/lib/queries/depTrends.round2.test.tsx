// @vitest-environment jsdom
//
// 2026-12-18 (Databases tur 2, madde 6) — useDepTrends iki ucu tek şekle
// indirir: db zarfı {trends, capped} → {list, capped}; messaging dizisi →
// {list, capped:false}.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DepTrends } from '@/lib/types';

const TREND = { dbSystem: 'oracle', instance: 'orders-db', dbName: 'ORDERS', cluster: '', points: [], curRps: 0, curErrorRate: 0, curP99Ms: 0 };
vi.mock('@/lib/api', () => ({
  api: {
    dbTrends: () => Promise.resolve({ trends: [TREND], bucketSec: 1800, capped: true }),
    msgTrends: () => Promise.resolve([TREND]),
  },
}));
import { useDepTrends } from './dependencies';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); root = null; });

async function read(kind: 'db' | 'queue'): Promise<DepTrends | undefined> {
  let out: DepTrends | undefined;
  function Probe() { out = useDepTrends({ kind, fromNs: 1, toNs: 2 }).data; return null; }
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  root = createRoot(document.createElement('div'));
  await act(async () => { root!.render(<QueryClientProvider client={qc}><Probe /></QueryClientProvider>); });
  await act(async () => { await new Promise(r => setTimeout(r, 10)); });
  return out;
}

describe('useDepTrends şekli', () => {
  it('db: zarf açılır, capped taşınır', async () => {
    const d = await read('db');
    expect(d?.capped).toBe(true);
    expect(d?.list).toHaveLength(1);
  });
  it('queue: dizi, capped false', async () => {
    const d = await read('queue');
    expect(d).toEqual({ list: [TREND], capped: false });
  });
});
