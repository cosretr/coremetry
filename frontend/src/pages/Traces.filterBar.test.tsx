// @vitest-environment jsdom
//
// Traces.filterBar.test.tsx — filtre çubuğu FAZ 3; 2026-12-18 (operatör:
// "her seferinde Ara'ya basmak zorundayım") karar 5 "B" geri alındı.
// GERÇEK sayfa monte edilir (yalnız `@/lib/api` sahte). Sonuç isteği
// SAYILIR (api.traces = 1 tur):
//   · tamamlanmış her seçim ANINDA tek tur (toggle, servis / operasyon
//     seçimi, Enter, süre ön ayarı / onayı, hızlı çip, "+ Süzgeç" onayı,
//     ×, Geri al, satır eylemi); bekleyen işaret ve bant yanıp sönmez;
//   · yazılan metin Enter / onaya kadar istek atmaz;
//   · net değişiklik yoksa (aynı seçim) istek yok;
//   · Ara / ⌘Enter / Ctrl+Enter bekleyen yokken aynı sorguyu yeniler;
//   · servis seçiminin hemen ardından operasyon seçimi iki değeri de uygular;
//   · eski link: çevrilemeyen `>` çipi düşmez, bayt bayt uygulanır.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { flushSync } from 'react-dom';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { useShortcuts } from '@/lib/keyboard';
import Traces from './Traces';

const m = vi.hoisted(() => ({ list: [] as Record<string, unknown>[], ops: [] as unknown[][] }));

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
    operationNames: (...a: unknown[]) => { m.ops.push(a); return Promise.resolve({ names: ['POST /app/login/mobile/login', 'GET /app/home'], total: 2 }); },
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

beforeEach(() => { m.list = []; m.ops = []; try { localStorage.clear(); } catch { /* özel pencere */ } });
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

const opSlot = () => [...host!.querySelectorAll('button')].find(b => b.textContent?.startsWith('Operation')) as HTMLButtonElement;
const durSlot = () => host!.querySelector('[data-tour="traces-min-ms"]') as HTMLElement;
const svcSlot = () => host!.querySelector('[data-tour="traces-service"]') as HTMLElement;
const pickItem = (text: string) => act(() => ([...document.querySelectorAll('[cmdk-item]')] as HTMLElement[]).find(i => i.textContent?.replace(/✓$/, '') === text)!.click());
const toggleBtn = (text: string) => [...host!.querySelectorAll('button')].find(b => b.textContent?.replace(/^✓/, '') === text) as HTMLButtonElement;

describe('/traces filtre çubuğu — seçim anında uygulanır (2026-12-18)', () => {
  it('toggle anında tek tur; işaret / bant yok; Ara bekleyen yokken yeniler', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    expect(base).toBeGreaterThan(0);
    act(() => btn('Errors only')!.click());
    expect(pendingText()).toBeNull(); // aynı olayda uygulanır, bekleyen görünmez
    expect(band()).toBeNull();
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.hasError).toBe(true);
    expect(url().get('hasError')).toBe('true'); // URL uygulanmış durumu gösterir
    act(() => toggleBtn('Errors only').click()); // basılıyken "✓Errors only"
    await settle();
    expect(m.list.length).toBe(base + 2);
    expect(m.list.at(-1)!.hasError).toBeUndefined();
    expect(url().get('hasError')).toBeNull();
    act(() => searchBtn().click()); // bekleyen yok → yenile
    await settle();
    expect(m.list.length).toBe(base + 3);
    expect(m.list.at(-1)).toEqual(m.list.at(-2));
  }, 30000);

  it('çoklu seçim: açıkken 0 istek, kapanınca (onay) 1, IN', async () => {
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
    expect(m.list.length).toBe(base + 1);
    expect(chips()).toHaveLength(1);
    expect(chips()[0].querySelector('[data-part="op"]')!.textContent).toBe('is one of');
    expect(chips()[0].getAttribute('data-pending')).not.toBe('true');
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual([{ k: 'http.method', op: 'IN', v: ['GET', 'POST', 'PUT'] }]);
  }, 30000);

  it('× anında tek tur; Geri al da tek tur ve çipi geri uygular', async () => {
    const F = JSON.stringify([{ k: 'http.method', op: '=', v: ['GET'] }]);
    await mount(`/traces?range=1h&filters=${encodeURIComponent(F)}`);
    const base = m.list.length;
    act(() => (chips()[0].querySelector('[data-part="x"]') as HTMLElement).click());
    await settle();
    expect(chips()).toHaveLength(0);
    expect(pendingText()).toBeNull();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.filters).toBeUndefined();
    expect(host!.querySelector('[data-testid="fb-undo"]')!.textContent).toContain('http.method = GET');
    act(() => btn('Undo')!.click());
    await settle();
    expect(chips()).toHaveLength(1);
    expect(m.list.length).toBe(base + 2);
    expect(String(m.list.at(-1)!.filters)).toBe(F);
    expect(url().get('filters')).toBe(F);
  }, 30000);

  it('⌘Enter / Ctrl+Enter = Ara: bekleyen yokken yeniler (tek tur)', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const root = btn('Root only')!;
    act(() => root.click());
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.rootOnly).toBe(true);
    key(root, 'Enter', { metaKey: true });
    await settle();
    expect(m.list.length).toBe(base + 2);
    key(root, 'Enter', { ctrlKey: true });
    await settle();
    expect(m.list.length).toBe(base + 3);
    expect(m.list.at(-1)!.rootOnly).toBe(true);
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

  it('hızlı süzgeç anında tek tur; aynı çip yeniden = istek yok', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const quick = () => [...host!.querySelectorAll('[data-tour="traces-quick-chips"] button')].find(b => b.textContent?.includes('kind')) as HTMLElement;
    act(() => quick().click());
    await settle(300);
    expect(m.list.length).toBe(base + 1);
    expect(chips()).toHaveLength(1);
    expect(JSON.parse(String(m.list.at(-1)!.filters))).toEqual([{ k: 'kind', op: '=', v: ['server'] }]);
    act(() => quick().click());
    await settle(300);
    expect(m.list.length).toBe(base + 1);
  }, 30000);

  it('Servis yuvası: seçim anında URL ?service=; aynı servis = istek yok', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    const slot = svcSlot();
    expect(slot.hasAttribute('data-shortcut-search')).toBe(true);
    act(() => slot.click());
    await settle(300);
    await pickItem('svc-b');
    await settle();
    expect(slot.textContent).toContain('svc-b');
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.service).toBe('svc-b');
    expect(url().get('service')).toBe('svc-b');
    act(() => svcSlot().click());
    await settle(300);
    await pickItem('svc-b');
    await settle();
    expect(m.list.length).toBe(base + 1);
  }, 30000);

  it('servis seçiminin hemen ardından operasyon seçimi iki değeri de uygular', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => svcSlot().click());
    await settle(300);
    await pickItem('svc-b');
    act(() => opSlot().click());
    await settle(300);
    await pickItem('POST /app/login/mobile/login');
    await settle();
    expect(m.list.length).toBe(base + 2);
    const last = m.list.at(-1)!;
    expect(last.service).toBe('svc-b');
    expect(JSON.parse(String(last.filters))).toEqual([{ k: 'operation', op: '=', v: ['POST /app/login/mobile/login'] }]);
    expect(url().get('service')).toBe('svc-b');
    expect(url().get('op')).toBe('POST /app/login/mobile/login');
  }, 30000);

  it('Operation kutusu seçili aralığın penceresiyle arar (operatör 2026-12-18)', async () => {
    await mount('/traces?range=1h');
    act(() => opSlot().click());
    await settle(300);
    expect(m.ops.length).toBeGreaterThan(0);
    const win = m.ops.at(-1)![4] as { from: number; to: number } | undefined;
    expect(win).toBeDefined();
    expect(typeof win!.from).toBe('number');
    // Sayfanın liste aralığı (rangeNs, öteki değer seçicilerinin aynısı): ~1 sa.
    expect(win!.to - win!.from).toBeGreaterThanOrEqual(3600e9);
    expect(win!.to - win!.from).toBeLessThan(3600e9 * 1.1);
    expect(Math.abs(win!.to / 1e6 - Date.now())).toBeLessThan(10 * 60e3);
  }, 30000);

  it('operasyon metni yazılırken istek yok; Enter tek tur (search)', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => opSlot().click());
    await settle(300);
    const input = document.querySelector('[cmdk-input]') as HTMLInputElement;
    await typeInto(input, 'login');
    await settle(400);
    expect(m.list.length).toBe(base);
    key(input, 'Enter');
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.search).toBe('login');
  }, 30000);

  it('açık parça varken Ara tıkı tek tur: dış tıkla onay uygular, aynı tıkın Ara\'sı yinelemez', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => durSlot().click());
    await settle(50);
    const form = () => [...document.querySelectorAll('form')].find(f => f.textContent?.includes('At least')) as HTMLFormElement;
    const [min] = [...form().querySelectorAll('input')] as HTMLInputElement[];
    await typeInto(min, '500');
    await settle(100);
    expect(m.list.length).toBe(base);
    // Gerçek tarayıcı sırası: Radix Popover dışarı tıkı click'e erteler
    // (deferPointerDownOutside) ve belgeye bağlı dinleyicide kapatır (onay).
    // Ara'nın React onClick'i kök kapta ÖNCE koşar; kullanıcı olayında
    // dinleyiciler arasında mikro görev sırası işler, React o arada render
    // eder. Testte bu ara boşaltma flushSync ile, Radix'ten önce eklenen
    // belge dinleyicisinde yapılır.
    const sb = searchBtn();
    const flushBetween = () => { flushSync(() => {}); };
    document.addEventListener('click', flushBetween, { once: true });
    act(() => { sb.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    sb.click();
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.minMs).toBe('500');
    await settle(600);
    act(() => searchBtn().click()); // sonraki bağımsız Ara yine yeniler
    await settle();
    expect(m.list.length).toBe(base + 2);
  }, 30000);

  it('operasyon kutusunda yazılan metin: ⌘Enter ve Ara tıkı onu uygular (tek tur)', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => opSlot().click());
    await settle(300);
    await typeInto(document.querySelector('[cmdk-input]') as HTMLInputElement, 'checkout');
    await settle(300);
    key(document.querySelector('[cmdk-input]')!, 'Enter', { metaKey: true });
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.search).toBe('checkout');
    act(() => opSlot().click());
    await settle(300);
    await typeInto(document.querySelector('[cmdk-input]') as HTMLInputElement, 'login');
    await settle(300);
    // Gerçek tık sırası (yukarıdaki süre testi): Ara onClick'i, ara render, sonra Radix'in dışarı-tık kapatması.
    const sb = searchBtn();
    document.addEventListener('click', () => { flushSync(() => {}); }, { once: true });
    act(() => { sb.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    sb.click();
    await settle();
    expect(m.list.length).toBe(base + 2);
    expect(m.list.at(-1)!.search).toBe('login');
    expect(url().get('q') ?? url().get('search')).toBe('login');
  }, 30000);

  it('süre: sayılar yazılırken istek yok; Enter (onay) tek tur; ön ayar tek tur', async () => {
    await mount('/traces?range=1h');
    const base = m.list.length;
    act(() => durSlot().click());
    await settle(50);
    const form = () => [...document.querySelectorAll('form')].find(f => f.textContent?.includes('At least')) as HTMLFormElement;
    const [min] = [...form().querySelectorAll('input')] as HTMLInputElement[];
    await typeInto(min, '250');
    await settle(400);
    expect(m.list.length).toBe(base);
    act(() => { form().requestSubmit(); });
    await settle();
    expect(m.list.length).toBe(base + 1);
    expect(m.list.at(-1)!.minMs).toBe('250');
    act(() => durSlot().click());
    await settle(50);
    act(() => ([...form().querySelectorAll('button[aria-pressed]')] as HTMLElement[])[1].click());
    await settle();
    expect(m.list.length).toBe(base + 2);
    expect(m.list.at(-1)!.minMs).toBe('500');
  }, 30000);

  it('sonuç satırından ekleme: hücre + → "≠ değer" anında tek tur; satır bağlantısı yerinde', async () => {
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
    expect(m.list.length).toBe(base + 1);
    expect(chips()).toHaveLength(1);
    expect(pendingText()).toBeNull();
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
    expect(m.list.length).toBe(base + 1);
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

