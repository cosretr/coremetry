// @vitest-environment jsdom
//
// Endpoints.listPage.test.tsx — liste şablonu FAZ 4 (Endpoints) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçiş sonrası aynen
// yeşil kalmalı. Çiviler: /api/endpoints parametreleri, URL yazımı (replace —
// geçmiş büyümez), kontrol envanteri, "eşleşme yok" temizliği ve odağın yol
// kutusuna dönmesi. Sahte olan ağ katmanı ve SavedViewsBar (işaret çizer).
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { removeRaw, STORAGE_KEYS } from '@/lib/storage';
import { t } from '@/lib/i18n';
import type { EndpointRow } from '@/lib/types';
import EndpointsPage from './Endpoints';

const m = vi.hoisted(() => ({ rows: [] as unknown[], calls: [] as Record<string, unknown>[] }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    endpoints: (p: unknown) => {
      m.calls.push(p as Record<string, unknown>);
      return Promise.resolve({ rows: m.rows, pool: 1000, poolCapped: false });
    },
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    clusters: () => Promise.resolve({ clusters: ['cluster-1'] }),
    getPreference: (k: unknown) => Promise.resolve({ key: k, model: null }),
    serviceRedFamily: (svc: unknown) => Promise.resolve({ service: svc, state: 'known', primary: 'http', http: { id: 'http', kind: 'http' }, tried: [] }),
    httpMetricsPromql: () => Promise.resolve([]),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/SavedViewsBar', () => ({
  SavedViewsBar: ({ page }: { page: string }) => <div data-testid="saved-views" data-page={page} />,
}));
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { username: 'op', role: 'editor' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const ROW: EndpointRow = { service: 'svc-a', path: '/orders', calls: 120, errors: 3, errorRate: 2.5, avgMs: 40, p99Ms: 300, p50Ms: 20, p95Ms: 200, reqPerMin: 2 };

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
async function mount(url = '/endpoints'): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><BrowserRouter><ConfirmProvider><EndpointsPage /></ConfirmProvider></BrowserRouter></QueryClientProvider>);
  });
  await settle(); await settle(); await settle();
  return host;
}

const qs = () => new URLSearchParams(window.location.search);
const last = () => m.calls.at(-1)!;
const pathInput = (el: HTMLElement) => el.querySelector<HTMLInputElement>('input[aria-label="Filter endpoints by path"]')!;
const limitSel = (el: HTMLElement) => el.querySelector<HTMLSelectElement>('select[title="Maximum rows returned by the backend"]')!;
const srcQ = (el: HTMLElement) => el.querySelector<HTMLSelectElement>(`select[aria-label="${t('ep.srcSelect', 'en')}"]`);
// Kaynak seçici şablonda "Diğer filtreler" içinde (audit §5.1): kapalıysa önce bölüm açılır.
function srcSel(el: HTMLElement): HTMLSelectElement {
  if (!srcQ(el)) act(() => { el.querySelector<HTMLButtonElement>('[data-testid="more-filters"] button')?.click(); });
  return srcQ(el)!;
}
const clusterSel = (el: HTMLElement) => Array.from(el.querySelectorAll('select')).find(s => s.options[0]?.textContent === 'All clusters (1)')!;
const tab = (el: HTMLElement, key: string) => el.querySelector<HTMLButtonElement>(`button[role="tab"][data-tab-key="${key}"]`)!;
const buttonByText = (el: HTMLElement, text: string) =>
  Array.from(el.querySelectorAll('button')).find(b => b.textContent?.trim().startsWith(text));
async function pick(sel: HTMLSelectElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  await act(async () => { set.call(sel, v); sel.dispatchEvent(new Event('change', { bubbles: true })); });
  await settle();
}
async function type(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
  await settle();
}
async function click(e: HTMLElement) { await act(async () => { e.click(); }); await settle(); }
// Kıyas / şekil: bugün onay kutusu, şablonda görünüm anahtarı (aria-pressed) — ikisi de aynı işi görür.
function toggle(el: HTMLElement, text: string) {
  const h = Array.from(el.querySelectorAll('label, button')).find(e => e.textContent?.trim() === text) as HTMLElement | undefined;
  expect(h, text).toBeTruthy();
  const box = h!.querySelector<HTMLInputElement>('input[type="checkbox"]');
  return {
    on: () => (box ? box.checked : h!.getAttribute('aria-pressed') === 'true'),
    disabled: () => (box ? box.disabled : h!.getAttribute('aria-disabled') === 'true' || (h as HTMLButtonElement).disabled),
    click: () => click(box ?? h!),
  };
}

beforeEach(() => { m.rows = [ROW]; m.calls = []; });
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove(); root = null; host = null;
  document.body.innerHTML = '';
  removeRaw(STORAGE_KEYS.env);
  window.history.replaceState(null, '', '/');
});

describe('/endpoints — kontroller (liste şablonu FAZ 4 öncesi envanter)', () => {
  it('sekmeler, süzgeçler, kaynak, limit, kıyas, şekil, etki, kolonlar, kayıtlı görünüm, sayımlar', async () => {
    const el = await mount();
    expect(tab(el, 'http').getAttribute('aria-selected')).toBe('true');
    expect(tab(el, 'rpc')).toBeTruthy();
    expect(el.querySelector('input[aria-label="Filter by service…"]')).toBeTruthy();
    expect(pathInput(el)).toBeTruthy();
    expect(clusterSel(el)).toBeTruthy();
    expect(srcSel(el).value).toBe('span');
    expect(Array.from(limitSel(el).options).map(o => o.textContent))
      .toEqual(['top 100', 'top 500', 'top 1000', 'top 2000', 'top 5000', 'All (10000)']);
    expect(limitSel(el).value).toBe('100');
    expect(toggle(el, 'Compare vs prior').on()).toBe(true);
    expect(toggle(el, 'Group by shape').on()).toBe(false);
    expect(toggle(el, 'Group by shape').disabled()).toBe(false);
    expect(buttonByText(el, 'Worst by impact')).toBeTruthy();
    expect(buttonByText(el, 'Columns')).toBeTruthy();
    const saved = el.querySelectorAll('[data-testid="saved-views"]');
    expect(saved).toHaveLength(1);
    expect(saved[0].getAttribute('data-page')).toBe('endpoints');
    expect(el.textContent).toContain('Top 1 by calls');
    expect(el.textContent).toContain('Total of the 1 listed rows: ');
    expect(el.textContent).toContain('/orders');
  });
  it('metrik kipinde şekil gruplaması devre dışı', async () => {
    const el = await mount('/endpoints?src=metric');
    expect(toggle(el, 'Group by shape').disabled()).toBe(true);
  });
});

describe('/endpoints — istek parametreleri', () => {
  it('varsayılan', async () => {
    await mount();
    expect(last()).toMatchObject({ limit: 100, compare: 'prior', sort: 'calls', dir: 'desc' });
    for (const k of ['service', 'search', 'cluster', 'env', 'groupBy', 'entry', 'method', 'status']) expect(last()[k], k).toBeUndefined();
  });
  it('URL süzgeçleri isteğe gider', async () => {
    await mount('/endpoints?service=svc-a&search=ord&cluster=cluster-1&env=uat&limit=500&compare=0&shape=1&method=GET&status=5xx&src=span');
    expect(last()).toMatchObject({ service: 'svc-a', search: 'ord', cluster: 'cluster-1', env: 'uat', limit: 500, groupBy: 'signature', method: 'GET', status: '5xx' });
    expect(last().compare).toBeUndefined();
  });
  it('RPC sekmesi entry=rpc gönderir, method / status göndermez', async () => {
    await mount('/endpoints?entry=rpc&method=GET');
    expect(last()).toMatchObject({ entry: 'rpc' });
    expect(last().method).toBeUndefined();
  });
});

describe('/endpoints — URL yazımı (replace)', () => {
  it('her kontrol kendi anahtarını yazar, geçmiş büyümez', async () => {
    const el = await mount();
    const len = window.history.length;
    await type(pathInput(el), 'ord');
    expect(qs().get('search')).toBe('ord');
    await pick(clusterSel(el), 'cluster-1');
    expect(qs().get('cluster')).toBe('cluster-1');
    await pick(limitSel(el), '500');
    expect(qs().get('limit')).toBe('500');
    await toggle(el, 'Compare vs prior').click();
    expect(qs().get('compare')).toBe('0');
    await toggle(el, 'Compare vs prior').click();
    expect(qs().has('compare')).toBe(false);
    await toggle(el, 'Group by shape').click();
    expect(qs().get('shape')).toBe('1');
    await click(buttonByText(el, 'Worst by impact')!);
    expect(qs().get('s_endpoints')).toContain('impact');
    expect(last()).toMatchObject({ sort: 'impact', dir: 'desc' });
    await pick(srcSel(el), 'metric');
    expect(qs().get('src')).toBe('metric');
    expect(window.history.length).toBe(len);
  });
  it('RPC sekmesi ?entry=rpc yazar, HTTP siler', async () => {
    const el = await mount();
    await click(tab(el, 'rpc'));
    expect(qs().get('entry')).toBe('rpc');
    await click(tab(el, 'http'));
    expect(qs().has('entry')).toBe(false);
  });
});

describe('/endpoints — eşleşme yok temizliği', () => {
  it('tek süzgeç (yol) temizlenir ve odak yol kutusuna döner', async () => {
    m.rows = [];
    const el = await mount('/endpoints?search=zzz');
    const clear = buttonByText(el, t('dataTable.state.clearFilters', 'en'));
    expect(clear).toBeTruthy();
    act(() => { clear!.focus(); });
    await click(clear!);
    expect(qs().has('search')).toBe(false);
    expect(pathInput(el).value).toBe('');
    expect(document.activeElement).toBe(pathInput(el));
  });
});

// 2026-12-18 (Endpoints tur 1, EP-6): hiçbir şeyle eşleşmeyen Method / Status
// hunisi "enstrümantasyon yok" boş metnini DEĞİL "eşleşme yok" + temizle
// gösterir; huniler etkin süzgeç sayısına girer.
describe('/endpoints — Method / Status hunisi eşleşme yok (EP-6)', () => {
  it('iki huni: eşleşme yok metni, tek temizle iki anahtarı da siler, sayım 2', async () => {
    m.rows = [];
    const el = await mount('/endpoints?method=DELETE&status=5xx');
    expect(el.textContent).not.toContain(t('ep.empty', 'en'));
    expect(el.textContent).toContain('No endpoint matches DELETE + 5xx in this window.');
    expect(el.querySelector('[data-pc-active]')?.getAttribute('data-pc-active')).toBe('2');
    const clear = buttonByText(el, t('dataTable.state.clearFilters', 'en'));
    expect(clear).toBeTruthy();
    await click(clear!);
    expect(qs().has('method')).toBe(false);
    expect(qs().has('status')).toBe(false);
    expect(last().method).toBeUndefined();
    expect(last().status).toBeUndefined();
  });
  it('yalnız Status hunisi: sayım 1, temizle var', async () => {
    m.rows = [];
    const el = await mount('/endpoints?status=4xx');
    expect(el.textContent).toContain('No endpoint matches 4xx in this window.');
    expect(el.querySelector('[data-pc-active]')?.getAttribute('data-pc-active')).toBe('1');
    expect(buttonByText(el, t('dataTable.state.clearFilters', 'en'))).toBeTruthy();
  });
  it('süzgeç yoksa boş metin aynı kalır', async () => {
    m.rows = [];
    const el = await mount('/endpoints');
    expect(el.textContent).toContain(t('ep.empty', 'en'));
  });
});

// 2026-12-18 (Endpoints tur 1, EP-8): süreler lib/format/duration ile —
// "48213 ms" değil "48.2 s"; küçük değerde ms kalır.
describe('/endpoints — süre biçimi (EP-8)', () => {
  it('P50 / P95 hücreleri paylaşılan süre biçimiyle', async () => {
    // 2026-12-18 (EP-7): P95 varsayılan gizli — kolon ?cols= ile açılır.
    m.rows = [{ ...ROW, p50Ms: 1.24, p95Ms: 48213 }];
    const el = await mount('/endpoints?cols=service,path,method,calls,p50Ms,p95Ms');
    expect(el.textContent).toContain('48.2 s');
    expect(el.textContent).not.toContain('48213 ms');
    expect(el.textContent).toContain('1.24 ms');
  });
});
