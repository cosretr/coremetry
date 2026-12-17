// @vitest-environment jsdom
//
// Logs.chipEdit.test.tsx — filtre çubuğu FAZ 4 (Logs). Traces'te bdbcc87b4 ile
// düzelen dört çip düzenleme hatası Logs düzenleyicisinde (FilterChipRow +
// FilterChipEditor) de vardı; dördü burada önce KIRMIZI yazıldı, FilterBar
// ailesinin yeni parçalarına geçişle yeşile döndü. Sonuç kullanıcı gözüyle
// ölçülür: süzgeç uygulandıktan (Search) sonra URL'deki `filters`.
//   1 · değer düzenlenirken öneriler eski değere göre süzülmez;
//   2 · okla vurgulanan öneri Enter ile alınır;
//   3 · IN düzenlerken listeden seçim önceki değerleri silmez;
//   4 · dışarı tık geçerli değişikliği atmaz.
import '@/test/pageJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { encodeFiltersParam, parseFiltersParam, type LogFilter } from '@/lib/logFilters';
import Logs from './Logs';

const m = vi.hoisted(() => ({ valueQs: [] as string[], logs: 0 }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    logs: () => { m.logs++; return Promise.resolve({ total: 0, logs: [], queryLang: 'kql' }); },
    logsTimeseries: () => Promise.resolve([]),
    clusters: () => Promise.resolve({ clusters: [] }),
    logsFields: () => Promise.resolve({ fields: ['http.status'], total: 1, types: {} }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    logsFieldValues: (_k: unknown, q: unknown) => {
      m.valueQs.push(String(q));
      // Sunucu süzmesi taklit edilmez: seçim mantığı (3) öneri sorgusundan (1) bağımsız ölçülür.
      return Promise.resolve({ values: ['404', '500', '502', '503'] });
    },
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { id: 'u-op', username: 'op', role: 'viewer' }, loading: false }),
}));
vi.mock('@/components/charts/TimeChart', () => ({ TimeChart: () => null }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = function scrollIntoView() {};
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const wait = (ms: number) => act(async () => { await new Promise(r => setTimeout(r, ms)); });
const RANGE = 'custom:1759494780000-1759497240000';

async function mount(pills: LogFilter[]) {
  window.history.replaceState(null, '', `/logs?filters=${encodeURIComponent(encodeFiltersParam(pills))}&range=${RANGE}`);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter><ConfirmProvider><Logs /></ConfirmProvider></BrowserRouter></QueryClientProvider>);
  });
  await wait(30); await wait(30);
}
const applied = () => parseFiltersParam(new URLSearchParams(window.location.search).get('filters'));
const btn = (pred: (b: HTMLButtonElement) => boolean) => [...document.querySelectorAll<HTMLButtonElement>('button')].find(pred);
const key = (el: Element, k: string) => el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));

// Sürücü: FilterBar ailesinin üç parçalı çipi (değer parçası → FilterValuePicker; çoklu
// seçim listesi, ok + Enter cmdk seçimi, dışarı tık / Tamam taslağa uygular, Search gönderir).
// Kırmızı koşu (geçişten önce) aynı dört senaryoyu eski düzenleyicide sürdü: ✎ → form,
// öneri düğmeleri, değer kutusu, Uygula — dördü de beklenen nedenle düştü.
const item = (v: string) => document.querySelector<HTMLElement>(`[cmdk-item][data-value="opt:${v}"]`);
const ui = {
  async openValue(chipIndex: number) {
    const b = document.querySelector<HTMLButtonElement>(`[data-chip-index="${chipIndex}"] [data-part="value"]`)!;
    await act(async () => { b.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })); b.click(); });
    await wait(260);
  },
  async pickWithMouse(v: string) {
    await act(async () => { item(v)!.click(); });
  },
  async arrowEnter() {
    const input = document.querySelector<HTMLInputElement>('[data-testid="fb-value"] input')!;
    await act(async () => { input.focus(); key(input, 'ArrowDown'); });
    await act(async () => { key(input, 'Enter'); });
  },
  async done() {
    const ok = btn(b => b.textContent === 'Done');
    if (ok) await act(async () => { ok.click(); });
    await wait(30);
  },
  async clickOutside() {
    const out = host!.querySelector<HTMLElement>('.ld-body') ?? host!;
    act(() => { out.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    act(() => { out.click(); });
    await wait(30);
  },
  async search() {
    const b = btn(x => x.textContent === 'Search') ?? btn(x => x.getAttribute('aria-label') === 'Yenile');
    await act(async () => { b!.click(); });
    await wait(30);
  },
};

beforeEach(() => { m.valueQs = []; m.logs = 0; try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const P500: LogFilter = { key: 'http.status', value: '500', negated: false, disabled: false };

describe('/logs çip düzenleme (Traces FAZ 1 hataları)', () => {
  it('1 · değer düzenlenirken öneriler eski değere göre süzülmez', async () => {
    await mount([P500]);
    await ui.openValue(0);
    expect(m.valueQs.length).toBeGreaterThan(0);
    expect(m.valueQs.at(-1)).toBe('');
  });

  it('2 · okla vurgulanan öneri Enter ile alınır', async () => {
    await mount([P500]);
    await ui.openValue(0);
    await ui.arrowEnter();
    await ui.done();
    await ui.search();
    const f = applied();
    expect(f).toHaveLength(1);
    expect([f[0].value, ...(f[0].values ?? [])]).toContain('404');
  });

  it('3 · IN düzenlerken listeden seçim önceki değerleri silmez', async () => {
    await mount([{ key: 'http.status', value: '', values: ['500', '502'], negated: false, disabled: false }]);
    await ui.openValue(0);
    await ui.pickWithMouse('404');
    await ui.done();
    await ui.search();
    expect(applied()[0].values).toEqual(['500', '502', '404']);
  });

  it('4 · dışarı tık geçerli değişikliği atmaz', async () => {
    await mount([P500]);
    await ui.openValue(0);
    await ui.pickWithMouse('500'); // 500 bırakılır
    await ui.pickWithMouse('503'); // 503 seçilir
    await ui.clickOutside();
    await ui.search();
    expect(applied()).toEqual([{ ...P500, value: '503' }]);
  });
});

// FAZ 4 taslak modeli: çip düzenlemesi Search / ⌘Enter'a kadar istek atmaz ve URL'yi
// değiştirmez; "uygulanmadı" işareti görünür; × sonrası Geri al.
describe('/logs çip taslağı (FAZ 4)', () => {
  const pendingMark = () => [...document.querySelectorAll('[role="status"]')].some(e => e.textContent === '● not applied');
  const openKeyMenu = async (i: number) => {
    const b = document.querySelector<HTMLButtonElement>(`[data-chip-index="${i}"] [data-part="key"]`)!;
    await act(async () => { b.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    await wait(30);
  };
  const menuItem = (text: string) => [...document.querySelectorAll<HTMLElement>('[role="menuitem"], [role="menuitemcheckbox"]')].find(e => e.textContent?.includes(text));

  it('alan menüsü bugünkü ✎ ≠ ◐ ⊙ ✕ işlevlerini taşır', async () => {
    await mount([P500]);
    await openKeyMenu(0);
    for (const t of ['Edit values', 'Change field…', 'Negate', 'Copy', 'Disable', 'Pin', 'Remove']) expect(menuItem(t), t).toBeTruthy();
  });

  it('× taslağa: istek yok, URL aynı, işaret var; Geri al geri getirir', async () => {
    await mount([P500, { ...P500, key: 'svc', value: 'a' }]);
    const before = window.location.search; const calls = m.logs;
    await act(async () => { document.querySelector<HTMLButtonElement>('[data-chip-index="1"] [data-part="x"]')!.click(); });
    await wait(30);
    expect(window.location.search).toBe(before);
    expect(m.logs).toBe(calls);
    expect(pendingMark()).toBe(true);
    expect(document.querySelector('[data-chip-index="1"]')).toBeNull();
    await act(async () => { btn(b => b.textContent === 'Undo')!.click(); });
    expect(document.querySelector('[data-chip-index="1"]')).not.toBeNull();
    expect(pendingMark()).toBe(false);
  });

  it('Tersine çevir taslağa; ⌘Enter uygular (URL + tek tur istek)', async () => {
    await mount([P500]);
    await openKeyMenu(0);
    await act(async () => { menuItem('Negate')!.click(); });
    await wait(30);
    expect(applied()).toEqual([P500]);
    expect(pendingMark()).toBe(true);
    const calls = m.logs;
    const row = document.querySelector<HTMLElement>('[aria-label="Etkin süzgeçler"]')!;
    await act(async () => { row.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', metaKey: true, bubbles: true, cancelable: true })); });
    await wait(30); await wait(30);
    expect(applied()).toEqual([{ ...P500, negated: true }]);
    expect(pendingMark()).toBe(false);
    expect(m.logs - calls).toBeGreaterThan(0);
  });
});
