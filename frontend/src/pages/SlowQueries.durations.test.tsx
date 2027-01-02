// @vitest-environment jsdom
// Tüm sorgular: ortalama, P50 ve P99 toplam süreyle aynı biçimde; tam
// milisaniye ipucunda; renk yalnız 1 saniyenin üstünde.
import '@/test/pageJsdom';
import { it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';

const row = (p99Ms: number, i: number) => ({
  service: 'svc-a', statement: `SELECT ${i}`, sampleStatement: 'SELECT 1', stmtHash: `${i}`, dbSystem: 'oracle', dbName: 'DB',
  dbNameCount: 1, count: 109_500, avgMs: 12.34, p50Ms: 9, p95Ms: 20, p99Ms, maxMs: 1, totalMs: 9000, errorCount: 0,
});
vi.mock('@/lib/queries', async (orig) => ({
  ...(await orig<Record<string, unknown>>()),
  useDBStatements: () => ({ data: DATA, isPending: false, isError: false, isPlaceholderData: false }),
}));
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/SavedViewsBar', () => ({ SavedViewsBar: () => null }));
const DATA = { rows: [row(5542, 0), row(836, 1)], hasMore: false };
import SlowQueriesPage from './SlowQueries';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement; let root: Root;
afterEach(() => { act(() => root.unmount()); host.remove(); });

it('süreler okunur biçimde, 200 ms üstü sarı değil', () => {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => { root.render(<MemoryRouter><SlowQueriesPage /></MemoryRouter>); });
  expect(host.querySelector('thead')!.textContent).not.toMatch(/ ms/);
  const cell = (r: number, text: RegExp) => Array.from(host.querySelectorAll('tbody tr')[r].querySelectorAll('td')).find(c => text.test(c.textContent ?? ''));
  const slow = cell(0, /^5[.,]54 s$/)!;
  expect(slow.className).toContain('cell-err');
  expect(slow.title).toMatch(/^5[.,]542 ms$/);
  const ok = cell(1, /^836 ms$/)!;
  expect(ok.className).not.toMatch(/cell-(warn|err)/);
  expect(cell(0, /^12[.,]3 ms$/)!.title).toMatch(/^12[.,]34 ms$/);
});
