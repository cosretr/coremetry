// @vitest-environment jsdom
// Üst kutular sunucunun saydığı değeri gösterir (tabloların LIMIT'li boyunu
// değil); okunamayan "ölçülemedi"dir; Sağlık kontrolü sayfanın başındadır.
import { it, expect, vi } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { settleUntil } from '@/test/actWait';

vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const merges = Array.from({ length: 20 }, (_, i) => ({ host: 'ch-01', database: 'db', table: `t${i}`, elapsedSec: i, progressPct: 1, rowsRead: 1, mergedSizeBytes: 1 }));
  const ok = (value: number) => ({ value, measured: true });
  const over: Record<string, unknown> = {
    clickhouseHealth: async () => ({
      topology: { mode: 'cluster', database: 'db', distributedTables: 1, localReplicated: 1, plainMergeTree: 0, zookeeperConnected: true, nodes: [] },
      totals: { slowQueries: { value: 0, measured: false, error: 'query_log kapalı' }, merges: ok(37), maxParts: ok(640), maxPartsAt: 'spans_local · 2026-12-26',
        partsDelay: 1000, partsThrow: 3000, replicationLag: ok(0), mutations: ok(0), nodes: 4, nodesAnswered: 3 },
      slowQueries: null, merges, partHotspots: [{ host: 'ch-02', database: 'db', table: 'spans_local', parts: 5200, maxPartsPerPartition: 640, partition: '2026-12-26', delayLimit: 1000, throwLimit: 3000, rowsTotal: 1, bytesTotal: 1 }],
      generatedAt: 1,
    }),
    chHealthcheck: async () => ({ summary: 'ClickHouse sağlıklı: hiçbir kontrol ilgilenmek istemiyor.', state: 'ok', mode: 'cluster', checks: [], generatedAt: 1 }),
  };
  const api = new Proxy(mod.api as Record<string, unknown>, {
    get: (t, k: string) => over[k] ?? (typeof t[k] === 'function' ? async () => { throw new Error('testte yok'); } : t[k]),
  });
  return { ...mod, api };
});
import AdminClickhousePage from './AdminClickhouse';

it('kutular gerçek sayıyı, eksik sunucuyu ve ölçülemeyeni söyler', async () => {
  const host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const root = createRoot(host);
  act(() => root.render(<QueryClientProvider client={qc}><MemoryRouter><AdminClickhousePage /></MemoryRouter></QueryClientProvider>));
  await settleUntil(() => host.textContent!.includes('In-flight merges') && host.textContent!.includes('ClickHouse sağlıklı'), 'sayfa yerleşti');
  const text = host.textContent!;
  expect(text.indexOf('Sağlık kontrolü')).toBeLessThan(text.indexOf('Slow queries'));
  expect(text).toMatch(/Active merges37/);
  expect(text).toMatch(/Slow queries · 1hölçülemediquery_log kapalı/);
  expect(text).toContain('Ölçülemedi: query_log kapalı');
  expect(text).toContain('4 sunucudan 3 tanesi cevap verdi');
  const cell = [...host.querySelectorAll('td.cell-warn')].map(c => c.textContent);
  expect(cell).toContain('640');
  for (const s of ['Node work spread', 'Query coordination spread', 'Dağıtık DDL kuyruğu', 'Replika tutarlılığı', 'Part hotspots', 'AI query optimizer']) expect(text).toContain(s);
  for (const id of ['ddl-queue', 'dangling-mvs', 'replica-consistency']) expect(host.querySelector(`#${id}`)).not.toBeNull();
  act(() => root.unmount());
  host.remove();
});
