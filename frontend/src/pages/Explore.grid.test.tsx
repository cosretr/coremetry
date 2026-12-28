// @vitest-environment jsdom
// Küçük grafikler görünümü, sayfa düzeyi: seri başına karo, karodan tek seriye
// iniş, geri dönüşte hepsi yine görünür; çizgiyle aynı istek (ek okuma yok).
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import ExplorePage from './Explore';
import { decodeBuilder, encodeBuilder } from './explore/urlCodec';
import { blankQuery, defaultBuilderState } from './explore/model';

const m = vi.hoisted(() => ({ reads: 0 }));
vi.mock('@/lib/api', () => {
  const series = ['east', 'north', 'west'].map((c, i) => ({
    groupKey: [c], window: 100 * (i + 1), calls: 10 * (i + 1),
    points: [1, 2, 3].map(t => ({ time: t * 60e9, value: 100 * (i + 1) + t })),
  }));
  const stub: Record<string, () => Promise<unknown>> = {
    spanMetricTopN: () => { m.reads++; return Promise.resolve({ series, totalSeries: 3 }); },
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => () => (stub[k] ?? (() => Promise.resolve([])))() }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }) }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { items: { name: string }[]; hiddenNames?: Set<string> }) =>
    <div data-testid="chart">{p.items.map(i => i.name).filter(n => !p.hiddenNames?.has(n)).join('|')}</div>,
}));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); document.body.innerHTML = ''; });
async function waitFor(pred: () => boolean, what: string) {
  for (let i = 0; i < 100; i++) {
    if (pred()) return;
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  }
  throw new Error(`beklenen gelmedi: ${what}`);
}
const tiles = () => [...host!.querySelectorAll<HTMLElement>('.explore-grid-tile')];
const chart = () => host!.querySelector('[data-testid="chart"]')?.textContent;

describe('Explore küçük grafikler', () => {
  it('karolar → tek seri → yine karolar', async () => {
    const st = defaultBuilderState();
    st.viz = 'grid';
    st.queries = [{ ...blankQuery('A'), agg: 'p95', splitBy: ['cluster'] }];
    window.history.replaceState(null, '', `/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h`);
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    await act(async () => {
      root!.render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
          <BrowserRouter><ConfirmProvider><ExplorePage /></ConfirmProvider></BrowserRouter>
        </QueryClientProvider>);
    });
    await waitFor(() => tiles().length === 3, 'karolar');
    expect(tiles().map(x => x.dataset.series)).toEqual(['cluster=west', 'cluster=north', 'cluster=east']);
    expect(tiles()[0].textContent).toContain('300');
    expect(tiles()[0].textContent).toContain('30 records');
    expect(tiles()[0].dataset.low).toBe('true');

    await act(async () => { tiles()[1].querySelector('button')!.click(); });
    await waitFor(() => chart() !== undefined, 'çizgi');
    expect(chart()).toBe('cluster=north');
    await waitFor(() => decodeBuilder(new URLSearchParams(window.location.search).get('q')!)?.viz === 'line', 'adres');

    const pick = [...host.querySelectorAll<HTMLElement>('[role="radio"]')].find(b => b.textContent?.includes('Grid'))!;
    await act(async () => { pick.click(); });
    await waitFor(() => tiles().length === 3, 'geri dönüş');
    expect(m.reads).toBe(1);
  }, 30000);
});
