// @vitest-environment jsdom
// Sade Explore, sayfa düzeyi (docs/frontend/mockups/explore-sade.html): süre
// alanı süzgece döner, grafikte seçilen aralık sayfanın aralığı olur, seyrek
// ayarlar kapalı satırda ama farkları düğmede yazar, formül ve soru istenince açılır.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import ExplorePage from './Explore';
import { decodeBuilder, encodeBuilder } from './explore/urlCodec';
import { blankQuery, defaultBuilderState, type BuilderState } from './explore/model';

const m = vi.hoisted(() => ({ args: [] as Record<string, unknown>[], zoom: undefined as undefined | ((f: number, t: number) => void) }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (a: Record<string, unknown>) => Promise<unknown>> = {
    spanMetricTopN: a => {
      m.args.push(a);
      return Promise.resolve({ series: [{ groupKey: ['east'], calls: 900, points: [1, 2, 3].map(t => ({ time: t * 60e9, value: t })) }], totalSeries: 1 });
    },
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (a: Record<string, unknown>) => (stub[k] ?? (() => Promise.resolve([])))(a ?? {}) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }) }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { onZoom?: (f: number, t: number) => void }) => { m.zoom = p.onZoom; return <div data-testid="chart" />; },
}));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
beforeEach(() => { m.args = []; m.zoom = undefined; localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); document.body.innerHTML = ''; });
async function waitFor(pred: () => boolean, what: string) {
  for (let i = 0; i < 100; i++) {
    if (pred()) return;
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  }
  throw new Error(`beklenen gelmedi: ${what}`);
}
async function mount(over: Partial<BuilderState> = {}) {
  const st: BuilderState = { ...defaultBuilderState(), queries: [{ ...blankQuery('A'), agg: 'p95', splitBy: ['cluster'] }], ...over };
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
  await waitFor(() => m.args.length > 0 && !!host!.querySelector('[data-testid="chart"]'), 'grafik');
}
const btn = (text: string) => [...document.querySelectorAll('button')].find(b => b.textContent!.trim().startsWith(text));
const click = (b?: Element | null) => act(async () => { (b as HTMLElement).click(); });
const url = () => new URLSearchParams(window.location.search);

describe('Sade Explore', () => {
  it('Süre: hazır değer duration_ms süzgeci olur, sorguya ve adrese yazılır', async () => {
    await mount();
    await click(document.querySelector('button[aria-label="Duration: any"]'));
    await click(btn('≥ 500 ms'));
    await waitFor(() => String(m.args.at(-1)!.filters).includes('duration_ms'), 'sorgu');
    expect(JSON.parse(String(m.args.at(-1)!.filters))).toEqual([{ k: 'duration_ms', op: '>=', v: ['500'] }]);
    expect(decodeBuilder(url().get('q')!)!.queries[0].filters).toHaveLength(1);
    expect(document.querySelector('button[aria-label="Duration: ≥ 500 ms"]')).not.toBeNull();
  }, 30000);

  it('grafikte seçilen aralık tek tıkla sayfanın aralığı olur', async () => {
    await mount();
    act(() => m.zoom!(1_700_000_000, 1_700_000_600));
    expect(host!.querySelector('.xp-zoom')!.textContent).toContain('Selected range:');
    await click(btn('Go to this range'));
    await waitFor(() => (m.args.at(-1)!.from as number) === 1_700_000_000 * 1e9, 'yeni aralık');
    expect(m.args.at(-1)!.to).toBe(1_700_000_600 * 1e9);
    expect(url().get('range')).not.toBe('1h');
    expect(host!.querySelector('.xp-zoom')).toBeNull();
  }, 30000);

  it('ayarlar kapalı gelir, varsayılandan farklı olanların sayısı düğmede yazar', async () => {
    await mount({ step: 60, logY: true });
    expect(host!.querySelector('.xp-settings')).toBeNull();
    await click(btn('Settings (2)'));
    expect(host!.querySelector('.xp-settings')!.textContent).toContain('Log scale');
  }, 30000);

  it('formül ve soru kutusu istenince açılır; formülü kaldırınca satır kapanır', async () => {
    await mount();
    expect(host!.querySelector('input[aria-label="Formula"]')).toBeNull();
    await click(btn('+ Formula'));
    expect(host!.querySelector('input[aria-label="Formula"]')).not.toBeNull();
    await click(host!.querySelector('button[aria-label="Remove formula"]'));
    expect(btn('+ Formula')).toBeTruthy();
    await click(btn('✦ Ask'));
    expect(host!.querySelector('.xp-ask input')).not.toBeNull();
  }, 30000);

  it('dolu formül kendiliğinden görünür', async () => {
    await mount({ formula: 'A * 2' });
    expect(host!.querySelector<HTMLInputElement>('input[aria-label="Formula"]')!.value).toBe('A * 2');
  }, 30000);
});
