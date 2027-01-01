// @vitest-environment jsdom
// Kutular toplamı tutar: durumu bilinmeyen iş yükleri kendi kutusunda, yalnız varsa.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { expect, it, vi } from 'vitest';

const m = vi.hoisted(() => ({ unknown: 0 }));
vi.mock('@/lib/queries', async orig => {
  const ok = (data: unknown) => ({ data, isPending: false, isError: false, isFetching: false, refetch: vi.fn() });
  return {
    ...await orig<typeof import('@/lib/queries')>(),
    useCoverageSummary: () => ok({ groups: [], totals: { key: '', total: 28, none: 0, partial: 0, full: 28 - m.unknown, unknown: m.unknown }, groupBy: 'cluster',
      window: { traceSeconds: 3600, serveFreshSeconds: 93600 }, sources: [{ clusterId: 'c-1', cluster: 'edge', spanCluster: 'edge', state: 'no-ksm', workloads: 28, derived: 0, derivedRatio: 0 }] }),
    useCoverageWorkloads: () => ok({ items: [], total: 0, offset: 0, limit: 50 }),
  };
});
import { CoveragePanel } from './CoveragePanel';
import { workloadCols } from './coverageCols';

function tiles(unknown: number): string[] {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  m.unknown = unknown;
  const host = document.createElement('div'); document.body.appendChild(host);
  const root = createRoot(host);
  act(() => root.render(<MemoryRouter><CoveragePanel /></MemoryRouter>));
  const out = [...host.querySelectorAll('.cl-cov__tile')].map(x => x.textContent ?? '');
  act(() => root.unmount()); host.remove();
  return out;
}

it('bilinmeyen varsa beşinci kutu; yoksa kutular aynı', () => {
  expect(tiles(28)).toContain('Unknown28');
  expect(tiles(0).some(x => x.startsWith('Unknown'))).toBe(false);
  expect(tiles(28)).toHaveLength(tiles(0).length + 1);
});

it('sütun tabanlarının toplamı sabit: dar ekranda fazladan sütun gizlenmez', () => {
  const sum = (max: number) => workloadCols('en', true).filter(c => (c.priority ?? 1) <= max).reduce((a, c) => a + (c.minWidth ?? 0), 0);
  expect(sum(2)).toBeLessThanOrEqual(596);
  expect(sum(3)).toBe(904);
});
