// @vitest-environment jsdom
//
// Explore.filterChips.test.tsx — filtre çubuğu FAZ 4 (Explore). GERÇEK sayfa
// (yalnız `@/lib/api` sahte), traces kipi ve metrik oluşturucu:
//   · + Süzgeç → alan → değer: sorgu ANINDA (Run yok), son kullanılanlar
//     "explore-recent-filters"e yazılır ve satırda görünür;
//   · sabit tohumlar (kind) değer listesinde; canlı öneri sunucudan, sayfa
//     yeniden çizilince yeniden istenmez;
//   · Tersine çevir (= → ≠), Devre dışı bırak (sorgu + URL'den çıkar, çip
//     kalır), × + Geri al;
//   · metrik span sorgusu: VE / VEYA düğmesi iki süzgeçle çıkar → FilterGroupBuilder, Flatten → çipler.
import '@/test/pageJsdom';
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import ExplorePage from './Explore';
import { encodeBuilder } from './explore/urlCodec';
import { blankQuery, defaultBuilderState } from './explore/model';
import type { FilterExpr } from '@/lib/types';

const m = vi.hoisted(() => ({ calls: [] as Array<{ name: string; arg: unknown[] }> }));

vi.mock('@/lib/api', () => {
  const traces = [{ traceId: '0'.repeat(32), serviceName: 'svc-a', rootName: 'GET /a', startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false }];
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    spanRepeats: () => Promise.resolve([]),
    services: () => Promise.resolve([{ name: 'svc-a' }]),
    serviceNames: () => Promise.resolve({ names: ['svc-a'], total: 1 }),
    attributeKeys: () => Promise.resolve([{ key: 'http.method', count: 10 }, { key: 'kind', count: 9 }]),
    attributeValues: () => Promise.resolve([{ value: 'GET', count: 3 }, { value: 'POST', count: 2 }]),
    serviceAttributeValues: () => Promise.resolve([{ value: 'server', count: 7 }]),
    spanMetricTopN: () => Promise.resolve({ series: [] }),
    savedViews: () => Promise.resolve([]),
    listSLOs: () => Promise.resolve([]),
    listEvents: () => Promise.resolve([]),
    serviceDeploys: () => Promise.resolve([]),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
    resolveMetric: () => Promise.resolve({ series: [], exemplars: [] }),
  };
  return {
    api: new Proxy({}, {
      get: (_t, k: string) => (...a: unknown[]) => {
        m.calls.push({ name: k, arg: a });
        return (stub[k] ?? (() => Promise.resolve({})))(...a);
      },
    }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'viewer' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 40) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

async function mount(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><ExplorePage /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
}
async function waitFor(pred: () => boolean, what: string) {
  for (let i = 0; i < 100; i++) {
    if (pred()) return;
    await settle(20);
  }
  throw new Error(`beklenen gelmedi: ${what}`);
}

const named = (n: string) => m.calls.filter(c => c.name === n);
const tracesFilters = (i: number) => (named('traces')[i].arg[0] as { filters?: string }).filters;
const url = () => new URLSearchParams(window.location.search);
const btn = (pred: (b: HTMLButtonElement) => boolean) => [...document.querySelectorAll('button')].find(pred);
const chips = () => [...host!.querySelectorAll('[data-chip-index]')] as HTMLElement[];
const menuItem = (t: string) => [...document.querySelectorAll<HTMLElement>('[role="menuitem"], [role="menuitemcheckbox"]')].find(e => e.textContent?.includes(t));
async function typeInto(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
}
const key = (el: Element, k: string) =>
  act(() => { el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true })); });
function outsideClick() {
  const out = document.createElement('div');
  document.body.appendChild(out);
  act(() => { out.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
  act(() => { out.click(); });
}
async function openMenu(i: number) {
  const b = host!.querySelector<HTMLButtonElement>(`[data-chip-index="${i}"] [data-part="key"]`)!;
  await act(async () => { b.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
}
const item = (v: string) => ([...document.querySelectorAll('[cmdk-item]')] as HTMLElement[]).find(i => i.textContent?.includes(v));

/** + Süzgeç → alan → (değer listesi açık) */
async function addField(field: string) {
  act(() => btn(b => b.textContent === '+ Filter')!.click());
  await settle(400); // anahtar keşfi (öneri isteği, gecikmeli)
  const input = document.querySelector('[cmdk-input]') as HTMLInputElement;
  await typeInto(input, field);
  await settle(20);
  key(input, 'Enter');
  await settle(300);
}

beforeEach(() => { m.calls = []; try { localStorage.clear(); } catch { /* özel pencere */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const GET: FilterExpr = { k: 'http.method', op: '=', v: ['GET'] };
const enc = (f: FilterExpr[]) => encodeURIComponent(JSON.stringify(f));

describe('Explore süzgeç çipleri (FAZ 4)', () => {
  it('+ Süzgeç anında sorgular, son kullanılan yazılır; öneri sunucudan ve tekrar istenmez', async () => {
    await mount('/explore?result=traces&range=1h');
    await waitFor(() => named('traces').length === 1, 'açılış');
    expect(named('attributeKeys').length).toBe(0); // anahtar keşfi yalnız alan seçicisi açıkken
    await addField('http.method');
    await waitFor(() => named('attributeValues').length === 1, 'değer önerisi');
    expect(named('attributeValues')[0].arg[0]).toBe('http.method');
    expect(named('attributeKeys').length).toBeGreaterThan(0);
    // Seçici açıkken sayfa yeniden çizilir (servis listesi gelmiş olabilir) → yeniden istenmez.
    await settle(300);
    expect(named('attributeValues').length).toBe(1);
    act(() => item('GET')!.click());
    outsideClick();
    await waitFor(() => named('traces').length === 2, 'ekleme sorgusu');
    expect(tracesFilters(1)).toBe(JSON.stringify([GET]));
    await settle();
    expect(url().get('filters')).toBe(JSON.stringify([GET]));
    expect(JSON.parse(localStorage.getItem('explore-recent-filters') ?? '[]')).toEqual([GET]);
    expect(btn(b => b.textContent === '⟲ http.method = GET')).toBeTruthy();
  }, 30000);

  it('sabit tohum: kind değerleri listede', async () => {
    await mount('/explore?result=traces&range=1h');
    await waitFor(() => named('traces').length === 1, 'açılış');
    await addField('kind');
    for (const v of ['internal', 'server', 'client', 'producer', 'consumer']) expect(item(v), v).toBeTruthy();
  }, 30000);

  it('Tersine çevir, Devre dışı bırak, × + Geri al', async () => {
    await mount(`/explore?result=traces&filters=${enc([GET, { k: 'kind', op: '=', v: ['server'] }])}&range=1h`);
    await waitFor(() => named('traces').length === 1, 'açılış');
    expect(chips().length).toBe(2);

    await openMenu(0);
    await act(async () => { menuItem('Negate')!.click(); });
    await waitFor(() => named('traces').length === 2, 'negate');
    expect(JSON.parse(tracesFilters(1)!)[0]).toEqual({ k: 'http.method', op: '!=', v: ['GET'] });

    await openMenu(1);
    await act(async () => { menuItem('Disable')!.click(); });
    await waitFor(() => named('traces').length === 3, 'disable');
    expect(JSON.parse(tracesFilters(2)!)).toEqual([{ k: 'http.method', op: '!=', v: ['GET'] }]);
    await settle();
    expect(url().get('filters')).toBe(JSON.stringify([{ k: 'http.method', op: '!=', v: ['GET'] }]));
    expect(chips().length).toBe(2);
    expect(chips()[1].dataset.off).toBe('true');

    await openMenu(1);
    await act(async () => { menuItem('Disable')!.click(); });
    await waitFor(() => named('traces').length === 4, 'enable');
    expect(JSON.parse(tracesFilters(3)!).length).toBe(2);

    const x = chips()[0].querySelector<HTMLButtonElement>('[data-part="x"]')!;
    act(() => x.click());
    await waitFor(() => named('traces').length === 5, 'remove');
    expect(chips().length).toBe(1);
    await act(async () => { btn(b => b.textContent === 'Undo')!.click(); });
    await waitFor(() => named('traces').length === 6, 'undo');
    expect(chips().length).toBe(2);
    expect(JSON.parse(tracesFilters(5)!).length).toBe(2);
  }, 30000);

  it('servis seçiliyken alanlar, değerler ve son kullanılanlar o servisin', async () => {
    localStorage.setItem('explore-recent-filters', JSON.stringify([GET]));
    const st = defaultBuilderState();
    st.queries = [{ ...blankQuery('A'), scope: 'svc-a' }];
    await mount(`/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h`);
    await waitFor(() => named('resolveMetric').length + named('spanMetricTopN').length >= 1, 'açılış');
    expect(btn(b => (b.textContent ?? '').startsWith('⟲'))).toBeUndefined(); // başka servisin süzgeci
    m.calls = [];
    await addField('kind');
    await waitFor(() => named('serviceAttributeValues').length === 1, 'servis değerleri');
    expect(named('attributeKeys').at(-1)!.arg[2]).toBe(JSON.stringify([{ k: 'service.name', op: '=', v: ['svc-a'] }]));
    // Göreli aralık basamaklı gider: aynı servise bakanlar tek önbellek girdisini paylaşır.
    expect(named('serviceAttributeValues')[0].arg.slice(0, 3)).toEqual(['svc-a', 'kind', { since: '1h' }]);
    expect(named('attributeValues').length).toBe(0);
    expect(item('server')).toBeTruthy();
    expect(item('consumer')).toBeUndefined(); // sabit tohum değil, gerçek değer
    act(() => item('server')!.click());
    outsideClick();
    await settle();
    expect(JSON.parse(localStorage.getItem('explore-recent-filters:svc-a') ?? '[]')).toEqual([{ k: 'kind', op: '=', v: ['server'] }]);
    expect(JSON.parse(localStorage.getItem('explore-recent-filters')!)).toEqual([GET]);
  }, 30000);

  it('metrik span sorgusu: VE / VEYA iki süzgeçle çıkar, Flatten çipleri korur', async () => {
    const group = () => btn(b => b.textContent === 'Combine with AND / OR');
    const st = defaultBuilderState();
    st.queries = [{ ...blankQuery('A'), filters: [GET, { k: 'kind', op: '=', v: ['server'] }] }];
    await mount(`/explore?q=${encodeURIComponent(encodeBuilder(st))}&range=1h`);
    await waitFor(() => named('spanMetricTopN').length >= 1, 'açılış');
    expect(chips().length).toBe(2);
    act(() => group()!.click());
    await settle();
    expect(chips().length).toBe(0);
    expect(btn(b => (b.textContent ?? '').includes('Flatten to chips'))).toBeTruthy();
    act(() => btn(b => (b.textContent ?? '').includes('Flatten to chips'))!.click());
    await settle();
    expect(chips().length).toBe(2);
    expect(chips()[0].textContent).toContain('http.method');
    act(() => chips()[1].querySelector<HTMLButtonElement>('[data-part="x"]')!.click());
    await settle();
    expect(chips().length).toBe(1);
    expect(group()).toBeUndefined();
  }, 30000);
});
