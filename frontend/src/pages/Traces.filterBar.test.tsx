// @vitest-environment jsdom
//
// Traces.filterBar.test.tsx — filtre çubuğu FAZ 3 (karar 5 "B: hepsi Ara
// ile"). GERÇEK sayfa monte edilir (yalnız `@/lib/api` sahte). Sonuç isteği
// SAYILIR (api.traces = 1 tur):
//   · süzgeç satırındaki değişiklik istek atmaz; "● not applied" + bant;
//     Ara tek tur; net değişiklik yoksa Ara istek atmaz;
//   · çoklu seçim (3 değer) açıkken ve kapanınca 0 istek, Ara'da 1, IN;
//   · × + Geri al → taslak uygulanmışla eşit, Ara 0 istek;
//   · ⌘Enter / Ctrl+Enter = Ara;
//   · eski link: çevrilemeyen `>` çipi düşmez, bayt bayt uygulanır;
//   · hızlı süzgeç taslağa yazar.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { useShortcuts } from '@/lib/keyboard';
import Traces from './Traces';

const m = vi.hoisted(() => ({ list: [] as Record<string, unknown>[] }));

vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i).padStart(32, '0'), serviceName: 'svc-a', rootName: `GET /a/${i}`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false,
  }));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: (p: unknown) => { m.list.push(p as Record<string, unknown>); return Promise.resolve({ traces, hasMore: false }); },
    attributeKeys: () => Promise.resolve([{ key: 'http.method', count: 10 }]),
    attributeValues: () => Promise.resolve([{ value: 'GET', count: 3 }, { value: 'POST', count: 2 }, { value: 'PUT', count: 1 }]),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: ['svc-a', 'svc-b'], total: 2 }),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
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
function KeyboardHost() { useShortcuts([]); return null; }

async function mount(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><KeyboardHost /><Traces /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await settle();
}

beforeEach(() => { m.list = []; try { localStorage.clear(); } catch { /* özel pencere */ } });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

const btn = (text: string) => [...document.querySelectorAll('button')].find(b => b.textContent?.trim() === text) as HTMLButtonElement | undefined;
const searchBtn = () => [...host!.querySelectorAll('.fb-apply button')][0] as HTMLButtonElement;
const pendingText = () => host!.querySelector('.fb-apply [role="status"]')?.textContent ?? null;
const band = () => host!.querySelector('.trl-stale-band');
const chips = () => [...host!.querySelectorAll('[data-chip-index]')] as HTMLElement[];
const url = () => new URLSearchParams(window.location.search);
async function typeInto(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
}
const key = (el: Element, k: string, init: KeyboardEventInit = {}) =>
  act(() => { el.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true, ...init })); });
function outsideClick() {
  const out = document.createElement('div');
  document.body.appendChild(out);
  act(() => { out.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
  act(() => { out.click(); });
}

describe('/traces filtre çubuğu — B: süzgeçler Ara ile (FAZ 3)', () => {
  it('toggle istek atmaz, bekleyen işaretli; Ara tek tur; net değişiklik yoksa Ara istek atmaz', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    expect(base).toBeGreaterThan(0);
    expect(pendingText()).toBeNull();
    act(() => btn('Errors only')!.click());
    await settle(400); // eski 250 ms otomatik uygulama kalktı
    expect(m.list.length).toBe(base);
    expect(pendingText()).toBe('● not applied');
    expect(band()?.textContent).toBe('Results reflect the previous filters · Search or ⌘Enter');
    expect(url().get('hasError')).toBeNull(); // URL uygulanmış durumu gösterir
    act(() => searchBtn().click());
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.hasError).toBe(true);
    expect(url().get('hasError')).toBe('true');
    expect(pendingText()).toBeNull();
    expect(band()).toBeNull();
    act(() => searchBtn().click());
    await settle();
    expect(m.list.length).toBe(base + 1);
  }, 30000);

  it('çoklu seçim: 3 değer seçip kapatınca 0 istek, Ara\'da 1 (IN)', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => btn('+ Filter')!.click());
    await settle();
    const fieldInput = document.querySelector('[cmdk-input]') as HTMLInputElement;
    await typeInto(fieldInput, 'http.method');
    await settle(20);
    key(fieldInput, 'Enter');
    await settle(300); // değer önerisi (öneri isteği; sonuç turu değil)
    for (const v of ['GET', 'POST', 'PUT']) {
      act(() => ([...document.querySelectorAll('[cmdk-item]')] as HTMLElement[]).find(i => i.textContent?.includes(v))!.click());
    }
    expect(m.list.length).toBe(base);
    outsideClick();
    await settle(400);
    expect(m.list.length).toBe(base);
    expect(chips()).toHaveLength(1);
    expect(chips()[0].querySelector('[data-part="op"]')!.textContent).toBe('is one of');
    expect(chips()[0].getAttribute('data-pending')).toBe('true');
    act(() => searchBtn().click());
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual([{ k: 'http.method', op: 'IN', v: ['GET', 'POST', 'PUT'] }]);
  }, 30000);

  it('× + Geri al: istek yok; taslak uygulanmışla eşitlenince bekleyen işaret kalkar, Ara 0 istek', async () => {
    const F = JSON.stringify([{ k: 'http.method', op: '=', v: ['GET'] }]);
    await mount(`/traces?range=1h&filters=${encodeURIComponent(F)}`);
    const base = m.list.length;
    act(() => (chips()[0].querySelector('[data-part="x"]') as HTMLElement).click());
    await settle();
    expect(chips()).toHaveLength(0);
    expect(pendingText()).toBe('● not applied');
    expect(m.list.length).toBe(base);
    expect(host!.querySelector('[data-testid="fb-undo"]')!.textContent).toContain('http.method = GET');
    act(() => btn('Undo')!.click());
    await settle();
    expect(chips()).toHaveLength(1);
    expect(pendingText()).toBeNull();
    act(() => searchBtn().click());
    await settle();
    expect(m.list.length).toBe(base);
  }, 30000);

  it('⌘Enter / Ctrl+Enter = Ara (tek tur)', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const root = btn('Root only')!;
    act(() => root.click());
    key(root, 'Enter', { metaKey: true });
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.rootOnly).toBe(true);
    act(() => btn('Errors only')!.click());
    key(root, 'Enter', { ctrlKey: true });
    await settle();
    expect(m.list.length).toBe(base + 2);
  }, 30000);

  it('eski link: çevrilemeyen `>` çipi düşmez, ham çip olarak AYNEN uygulanır', async () => {
    const F = JSON.stringify([{ k: 'duration_ms', op: '>', v: ['500'] }, { k: 'http.method', op: 'IN', v: ['GET'] }]);
    await mount(`/traces?range=1h&filters=${encodeURIComponent(F)}`);
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual(JSON.parse(F));
    expect(chips()).toHaveLength(2);
    expect(chips()[0].getAttribute('data-raw')).toBe('true');
    expect(chips()[0].querySelector('[data-part="op"]')!.textContent).toBe('>');
    // tek değerli IN dokunulmadıkça IN kalır (bayt bayt)
    expect(chips()[1].querySelector('[data-part="op"]')!.textContent).toBe('is one of');
    act(() => btn('Errors only')!.click());
    act(() => searchBtn().click());
    await settle();
    expect(String(m.list.at(-1)!.filters)).toBe(F);
    expect(url().get('filters')).toBe(F);
  }, 30000);

  it('katlanan süzgeçlerin etkin sayısı bildirilir (dar ekranda "Filtreler (N etkin)")', async () => {
    const f = [{ k: 'http.method', op: '=', v: ['POST'] }, { k: 'db.system', op: 'EXISTS', v: [] }];
    const active = () => document.querySelector('[data-lp-slot="filters"]')!.getAttribute('data-pc-active');
    await mount(`/traces?service=svc-a&hasError=true&filters=${encodeURIComponent(JSON.stringify(f))}`);
    // Servis ana yüzeyde kalır, sayılmaz.
    expect(active()).toBe('3');
  });

  it('hızlı süzgeç taslağa yazar; Ara uygular', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const quick = [...host!.querySelectorAll('[data-tour="traces-quick-chips"] button')].find(b => b.textContent?.includes('kind')) as HTMLElement;
    act(() => quick.click());
    await settle(300);
    expect(m.list.length).toBe(base);
    expect(chips()).toHaveLength(1);
    act(() => searchBtn().click());
    await settle();
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual([{ k: 'kind', op: '=', v: ['server'] }]);
  }, 30000);

  it('Servis yuvası: listeden seçim taslağa, Ara ile URL ?service=', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const slot = host!.querySelector('[data-tour="traces-service"]') as HTMLElement;
    expect(slot.hasAttribute('data-shortcut-search')).toBe(true);
    act(() => slot.click());
    await settle(300);
    act(() => ([...document.querySelectorAll('[cmdk-item]')] as HTMLElement[]).find(i => i.textContent === 'svc-b')!.click());
    await settle();
    expect(slot.textContent).toContain('svc-b');
    expect(m.list.length).toBe(base);
    act(() => searchBtn().click());
    await settle();
    expect(m.list.at(-1)!.service).toBe('svc-b');
    expect(url().get('service')).toBe('svc-b');
  }, 30000);

  it('sonuç satırından ekleme: hücre + → "≠ değer" taslağa (0 istek), Ara uygular; satır bağlantısı yerinde', async () => {
    // jsdom'da yerleşim yok: sanal tablonun kaydırma kutusu ölçü taklidi (characterization emsali).
    const vt = (el: HTMLElement) => (el.classList?.contains('vt-scroll') ? 4000 : 0);
    for (const k of ['offsetHeight', 'clientHeight', 'offsetWidth', 'clientWidth'] as const) {
      vi.spyOn(HTMLElement.prototype, k, 'get').mockImplementation(function (this: HTMLElement) { return vt(this); });
    }
    const ro = (globalThis as { ResizeObserver?: unknown }).ResizeObserver;
    (globalThis as { ResizeObserver?: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
    try {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const trig = host!.querySelector('[data-cell-filter] button[aria-label="Filter actions: svc-a"]') as HTMLElement;
    expect(trig).toBeTruthy();
    // satır hâlâ trace'i açar: aynı hücrede bağlantı var, menü onun kardeşi
    const td = trig.closest('td')!;
    expect(td.querySelector('a.row-link')!.getAttribute('href')).toContain('/trace');
    expect(trig.closest('a')).toBeNull();
    act(() => { trig.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    await settle(20);
    const items = [...document.querySelectorAll('[role="menuitem"]')] as HTMLElement[];
    expect(items.map(i => i.textContent)).toEqual(['= svc-a', '≠ svc-ano span has', 'Copy value']);
    act(() => items[1].click());
    await settle(300);
    expect(m.list.length).toBe(base);
    expect(chips()).toHaveLength(1);
    expect(pendingText()).toBe('● not applied');
    act(() => searchBtn().click());
    await settle();
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual([{ k: 'service.name', op: 'NOT HAS', v: ['svc-a'] }]);
    } finally { vi.restoreAllMocks(); (globalThis as { ResizeObserver?: unknown }).ResizeObserver = ro; }
  }, 30000);

  it('odaktaki çipte Backspace kaldırır, Geri al düz dil işleçle', async () => {
    const F = JSON.stringify([{ k: 'http.method', op: 'IN', v: ['GET', 'POST'] }]);
    await mount(`/traces?range=1h&filters=${encodeURIComponent(F)}`);
    const base = m.list.length;
    const x = chips()[0].querySelector('[data-part="x"]') as HTMLElement;
    act(() => x.focus());
    key(x, 'Backspace');
    await settle();
    expect(chips()).toHaveLength(0);
    expect(m.list.length).toBe(base);
    const undo = host!.querySelector('[data-testid="fb-undo"]')!.textContent!;
    expect(undo).toContain('http.method is one of GET, POST');
    expect(undo).not.toContain(' IN ');
  }, 30000);

  it('hızlı süzgeç satırı çubuğun altında; "Columns ▾" tablo üstü sağda (liste şablonu FAZ 4); ayrı sütun araç satırı yok', async () => {
    await mount('/traces?range=1h&extraAttrs=http.method');
    const row = host!.querySelector('[data-tour="traces-quick-chips"]')!;
    expect(row.querySelector('.fb-quick-list')).toBeTruthy();
    expect(row.closest('[data-lp-slot="belowControls"]')).toBeTruthy();
    const cols = [...host!.querySelectorAll<HTMLElement>('[data-lp-slot="viewOptions"] button')].find(b => b.textContent?.startsWith('Columns'))!;
    expect(cols.textContent).toMatch(/^Columns( \(\d\))? ▾$/);
    expect(host!.querySelector('.trl-coltools')).toBeNull();
    act(() => cols.click());
    await settle(20);
    expect(btn('+ Add column')).toBeTruthy();
  }, 30000);
});

