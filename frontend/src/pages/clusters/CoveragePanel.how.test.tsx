// @vitest-environment jsdom
// Kapsama satırı → "Nasıl izlenir": düğme yalnız iz göndermeyen satırda, seçim URL'de.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter, useLocation } from 'react-router';
import { expect, it, vi } from 'vitest';
import type { CoverageWorkload } from '@/lib/types';
import { fitColumnWidths } from '@/lib/dataTable';
import { CoveragePanel } from './CoveragePanel';
import { workloadCols } from './coverageCols';

const wl = (name: string, trace: 'yes' | 'no', system = false): CoverageWorkload => ({
  id: `wl:c-1/shop/Deployment/${name}`, clusterId: 'c-1', cluster: 'edge', namespace: 'shop', kind: 'Deployment', name, pods: 1,
  signals: { trace, metric: 'no', log: 'unknown' }, services: [], status: trace === 'no' ? 'none' : 'partial', system,
});
vi.mock('@/lib/queries', async orig => {
  const ok = (data: unknown) => ({ data, isPending: false, isError: false, isFetching: false, refetch: vi.fn() });
  const g = { key: 'c-1', clusterId: 'c-1', total: 3, none: 2, partial: 1, full: 0, unknown: 0 };
  return {
    ...await orig<typeof import('@/lib/queries')>(),
    useCoverageSummary: () => ok({ groups: [g], totals: g, groupBy: 'cluster', window: { traceSeconds: 3600, serveFreshSeconds: 93600 },
      sources: [{ clusterId: 'c-1', cluster: 'edge', spanCluster: 'edge', state: 'ok', workloads: 3, derived: 0, derivedRatio: 0 }] }),
    useCoverageWorkloads: () => ok({ items: [wl('web', 'no'), wl('api', 'yes'), wl('dns', 'no', true)], total: 3, offset: 0, limit: 50 }),
    useCoverageRecheck: () => ({ mutate: vi.fn(), isPending: false, isError: false }),
  };
});

let search = '';
function Loc() { search = useLocation().search; return null; }

it('düğme → ?cvHow= ve kurulum paneli', async () => {
  (globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  window.history.replaceState(null, '', '/clusters?section=coverage');
  const host = document.createElement('div'); document.body.appendChild(host);
  const root = createRoot(host);
  act(() => root.render(<BrowserRouter useTransitions={false}><CoveragePanel /><Loc /></BrowserRouter>));
  const btns = [...host.querySelectorAll('button')].filter(b => /izlenir|to monitor/.test(b.getAttribute('aria-label') ?? ''));
  expect(btns.map(b => b.getAttribute('aria-label'))).toHaveLength(1);
  expect(btns[0].getAttribute('aria-label')).toContain('web');
  expect(btns[0].closest('td')?.textContent).toContain('—');
  expect(btns[0].closest('a')).toBeNull();
  act(() => btns[0].click());
  expect(new URLSearchParams(search).get('cvHow')).toBe('wl:c-1/shop/Deployment/web');
  expect(new URLSearchParams(search).get('section')).toBe('coverage');
  await vi.waitFor(async () => {
    await act(async () => { await Promise.resolve(); });
    expect(document.querySelector('[data-detail-sheet]')).not.toBeNull();
  }, { timeout: 5000 });
  act(() => root.unmount()); host.remove();
});

// Düğme gelmeden önceki gizleme eşikleri (76 = "+N sütun" payı): Tür ve Servis kalır.
it.each<[number, boolean, string[]]>([
  [860, false, ['lastTrace', 'team', 'log']],
  [1000, false, []],
  [940, true, []],
])('%i px (tek cluster: %s): gizlenen sütunlar %j', (px, single, hidden) => {
  const cols = workloadCols('tr', single);
  const out = fitColumnWidths(cols.map((c, i) => ({
    id: c.id, px: c.flex ? null : c.width!, min: c.minWidth!, priority: c.priority ?? (i === 0 ? 1 : 2),
  })), 0, px, 76);
  expect(out?.hidden).toEqual(hidden);
});
