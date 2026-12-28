// @vitest-environment jsdom
// Sıçrama → yeri → daraltma → trace'ler ve hazır görünümler, sayfa düzeyi
// (docs/frontend/mockups/explore-trace.html).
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
import { blankQuery, defaultBuilderState, type BuilderQuery, type BuilderState } from './explore/model';
import type { FilterExpr } from '@/lib/types';

interface ChartProps { onBucketClick?: (f: number, t: number) => void; onRegionClick?: () => void; regions?: { label?: string; fromSec: number }[] }
const m = vi.hoisted(() => ({ calls: [] as { name: string; arg: Record<string, unknown> }[], chart: {} as unknown }));
const T0 = 1.7e18;
const MIN = 60e9;
vi.mock('@/lib/api', () => {
  const pts = (up: number) => Array.from({ length: 20 }, (_, i) => ({ time: 1.7e18 + i * 60e9, value: i >= 8 && i < 12 ? up : 10 + (i % 2) }));
  const side = (value: number) => ({ count: 5000, effective: 5000, share: 1, value });
  const dim = (key: string, value: string, contribution: number) => ({
    key, groups: 2, common: 2, rows: [{ value, contribution, a: side(10), b: side(50), own: contribution, mix: 0 }, { value: 'öteki', contribution: 40 - contribution, a: side(10), b: side(12) }] });
  const stub: Record<string, () => Promise<unknown>> = {
    spanMetricTopN: () => Promise.resolve({ totalSeries: 2, series: [
      { groupKey: ['west'], calls: 9000, points: pts(80) }, { groupKey: ['east'], calls: 9000, points: pts(11) }] }),
    spansContribution: () => Promise.resolve({
      mode: 'diff', measure: 'duration', population: 'success', a: side(10), b: side(50), difference: 40, minSamples: 200,
      dims: [dim('cluster.resolved', 'west', 36), dim('service.name', 'cart', 24)], weight: { mode: 'off', applied: false, rules: 0, coversRange: false } }),
    traces: () => Promise.resolve({ hasMore: true, traces: [
      { traceId: 'a'.repeat(32), serviceName: 'cart', rootName: 'POST /pay', startTime: 1.7e18, durationMs: 120, spanCount: 9, hasError: true, errorSpans: 3 }] }),
    spansCompare: () => Promise.resolve({
      keys: ['exception.resolved', 'service.name'], rows: [], total: { groups: 0, a: { stored: 0, count: 0, effective: 0, errors: 0, durationMs: 0, avgMs: null, p50Ms: null, p95Ms: null, p99Ms: null } },
      rankBy: 'count', minSamples: { p50: 20, p95: 200, p99: 1000 }, weight: { mode: 'off', applied: false, rules: 0, coversRange: false } }),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }), operationNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => (a: Record<string, unknown>) => { m.calls.push({ name: k, arg: a ?? {} }); return (stub[k] ?? (() => Promise.resolve([])))(); } }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }) }));
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: (p: ChartProps) => { m.chart = p; return <div data-testid="chart" />; } }));
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
beforeEach(() => { m.calls = []; m.chart = {}; localStorage.clear(); });
afterEach(() => { act(() => root?.unmount()); host?.remove(); document.body.innerHTML = ''; });
async function until(pred: () => unknown, what: string) {
  for (let i = 0; i < 120; i++) {
    if (pred()) return;
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
  }
  throw new Error(`beklenen gelmedi: ${what}\n${host!.textContent!.slice(0, 1500)}`);
}
async function open(q: Partial<BuilderQuery> = {}, extra = '') {
  const st: BuilderState = { ...defaultBuilderState(), queries: [{ ...blankQuery('A'), agg: 'p95', splitBy: ['cluster'], ...q }] };
  window.history.replaceState(null, '', `/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h${extra}`);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root!.render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <BrowserRouter><ConfirmProvider><ExplorePage /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>);
  });
  await until(() => at('chart'), 'grafik');
}
const at = (id: string) => document.querySelector(`[data-testid="${id}"]`);
const chart = () => m.chart as ChartProps;
const btn = (text: string) => [...document.querySelectorAll('button')].find(b => b.textContent!.trim().startsWith(text) || b.getAttribute('aria-label') === text);
const click = (b?: Element | null) => act(async () => { (b as HTMLElement).click(); });
const url = () => new URLSearchParams(window.location.search);
const query = () => decodeBuilder(url().get('q')!)!.queries[0];
const named = (n: string) => m.calls.filter(c => c.name === n);
const filtersOf = (n: string) => JSON.parse(String(named(n).at(-1)!.arg.filters ?? '[]')) as FilterExpr[];

describe('Explore: sıçrama ve trace\'ler', () => {
  it('🔴 işaret ek okuma açmaz; basınca öncesiyle karşılaştırır ve yeri yazar', async () => {
    await open();
    await until(() => at('spike-mark'), 'işaret');
    expect(at('spike-mark')!.textContent).toContain('west');
    expect(chart().regions?.some(r => r.fromSec === (T0 + 8 * MIN) / 1e9)).toBe(true);
    expect(named('spansContribution')).toHaveLength(0);
    await act(async () => { chart().onRegionClick!(); });
    await until(() => at('spike-title'), 'cümle');
    expect(at('spike-title')!.textContent).toBe('About 90% of the rise comes from one place: cluster west.');
    expect(named('spansContribution')[0].arg).toMatchObject({ from: T0 + 8 * MIN, to: T0 + 12 * MIN, before: 1, measure: 'duration' });
    expect(chart().regions).toHaveLength(2); // öncesi + seçilen
    expect(url().get('q')).not.toBeNull();
  }, 30000);

  it('Yalnız X süzgeç ekler, Geri eski sorguya döner, ✕ kapatır', async () => {
    await open();
    await until(() => at('spike-mark'), 'işaret');
    await click(at('spike-mark'));
    await until(() => btn('Only west'), 'düğme');
    await click(btn('Only west'));
    await until(() => query().filters.length === 1, 'süzgeç');
    expect(query()).toMatchObject({ filters: [{ k: 'cluster', op: '=', v: ['west'] }], splitBy: ['service.name'] });
    await until(() => named('spansContribution').length === 2, 'ikinci okuma');
    await until(() => btn('‹ Back'), 'geri');
    await click(btn('‹ Back'));
    await until(() => query().filters.length === 0, 'eski sorgu');
    expect(query().splitBy).toEqual(['cluster']);
    await click(document.querySelector('[data-testid="spike-band"] button[aria-label="Close"]'));
    expect(at('spike-band')).toBeNull();
    expect(chart().regions?.length ?? 0).toBeLessThan(2);
  }, 30000);

  it('🔴 örnek trace\'ler aralığı, değeri ve sayfa kapsamını taşır; geri dönünce grafik ve bant yerinde', async () => {
    await open({}, '&env=uat');
    await until(() => at('spike-mark'), 'işaret');
    await click(at('spike-mark'));
    await until(() => btn('Example traces'), 'düğme');
    await click(btn('Example traces'));
    await until(() => named('traces').length > 0, 'trace okuması');
    expect(url().get('result')).toBe('traces');
    expect(named('traces').at(-1)!.arg).toMatchObject({ from: T0 + 8 * MIN, to: T0 + 12 * MIN });
    expect(filtersOf('traces')).toContainEqual({ k: 'cluster', op: '=', v: ['west'] });
    expect(named('traces').at(-1)!.arg.clusterRule).toBe(1); // cluster adı grafikle aynı kuralla
    expect(JSON.stringify(filtersOf('traces'))).toContain('uat');
    await until(() => at('came-from'), 'nereden gelindi');
    expect(at('came-from')!.textContent).toContain('west');
    await until(() => host!.textContent!.includes('3 error spans'), 'liste');
    await click(btn('‹ Back to the chart'));
    await until(() => at('spike-title'), 'bant geri geldi');
    expect(url().get('result')).toBeNull();
  }, 30000);

  it('grafikte bir dilime basınca o dilimin serileri trace bağlantısı olur', async () => {
    await open();
    await until(() => chart().onBucketClick, 'grafik');
    await act(async () => { chart().onBucketClick!(T0 + 9 * MIN, T0 + 10 * MIN); });
    expect([...at('point-strip')!.querySelectorAll('button')].map(b => b.textContent)).toEqual(['west · 80 ms', 'east · 11 ms', '✕']);
    await click(btn('west · 80 ms'));
    await until(() => named('traces').length > 0, 'trace okuması');
    expect(named('traces').at(-1)!.arg).toMatchObject({ from: T0 + 9 * MIN, to: T0 + 10 * MIN });
  }, 30000);

  it('Trace alanları: Yalnız hatalı süzgeç olur ve yeniden okur', async () => {
    window.history.replaceState(null, '', '/explore');
    await open({ scope: 'cart' });
    await click(btn('Traces'));
    await until(() => named('traces').length > 0, 'trace okuması');
    await click(btn('Errors only'));
    await until(() => filtersOf('traces').some(f => f.k === 'status_code'), 'hatalı');
    expect(JSON.parse(url().get('filters')!)).toContainEqual({ k: 'status_code', op: '=', v: ['error'] });
  }, 30000);

  it('hazır görünüm Boyutlar\'ı açar, servis kalır; "Trace içinde tekrar" Tekrarlar\'a geçer', async () => {
    await open({ scope: 'cart', filters: [{ k: 'http.method', op: '=', v: ['GET'] }] });
    await click(btn('Views'));
    await click([...document.querySelectorAll('[role="menuitem"]')].find(x => x.textContent!.startsWith('Exception types')));
    await until(() => named('spansCompare').length > 0, 'tablo');
    expect(query()).toMatchObject({ scope: 'cart', agg: 'count', splitBy: ['exception.resolved', 'service.name'] });
    expect(named('spansCompare').at(-1)!.arg.rank).toBe('count');
    await click(btn('Views'));
    await click([...document.querySelectorAll('[role="menuitem"]')].find(x => x.textContent!.startsWith('Repeats inside a trace')));
    await until(() => named('spanRepeats').length > 0, 'tekrarlar');
    expect(url().get('groupBy')).toBe('db.statement');
    // Önceki sorgunun süzgeci taşınmaz, yalnız servis kalır.
    expect(filtersOf('spanRepeats')).toEqual([{ k: 'service.name', op: '=', v: ['cart'] }]);
  }, 30000);
});
