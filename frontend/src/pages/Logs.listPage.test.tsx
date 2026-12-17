// @vitest-environment jsdom
//
// Logs.listPage.test.tsx — liste şablonu FAZ 4 (Logs) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçiş ve FAZ 4
// filtre çipleri sonrası aynen yeşil kalmalı. Çiviler: açılışta, Search'te ve
// ↻'de atılan isteklerin TAM listesi (uç + parametre; elastic yükü artmaz),
// canlı kuyruk akış URL'si, URL yazımı, sayfanın kontrol envanteri ve `/`
// kısayolunun KQL kutusuna inmesi. Sahte olan yalnız ağ katmanı.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import { encodeFiltersParam } from '@/lib/logFilters';
import Logs from './Logs';

const m = vi.hoisted(() => ({ calls: [] as string[] }));

// Zaman damgası (ms/ns/ISO) ve AbortSignal istekten istege değişir; geri kalan her alan çivilenir.
function norm(v: unknown): string {
  return JSON.stringify(v, (k, x) => {
    if (x && typeof x === 'object' && !Array.isArray(x) && Object.getPrototypeOf(x) !== Object.prototype) return '<obj>';
    if (typeof x === 'number' && x > 1e11) return '<t>';
    if (typeof x === 'string' && /^\d{4}-\d\d-\d\dT/.test(x)) return '<t>';
    if (typeof x === 'string' && /^\d{12,}$/.test(x)) return '<t>';
    return x;
  });
}

vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    logs: () => Promise.resolve({ total: 0, logs: [], queryLang: 'kql' }),
    logsTimeseries: () => Promise.resolve([]),
    clusters: () => Promise.resolve({ clusters: ['c1'] }),
    logsFields: () => Promise.resolve({ fields: ['service.name'], total: 1, types: {} }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, {
      get: (_t, k: string) => (...a: unknown[]) => {
        m.calls.push(`${k}(${a.map(norm).join(', ')})`);
        return (stub[k] ?? (() => Promise.resolve({})))(...a);
      },
    }),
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
class FakeEventSource {
  constructor(url: string) { m.calls.push(`EventSource(${url.replace(/=\d{12,}/g, '=<t>')})`); }
  addEventListener() {} removeEventListener() {} close() {}
  onmessage = null; onerror = null; onopen = null;
}

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
const RANGE = 'custom:1759494780000-1759497240000';
const PILLS = encodeFiltersParam([{ key: 'http.status', value: '500', negated: false, disabled: false }]);

async function mount(url: string) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><Logs /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  // Sabit süre yük altında yetmiyordu: ilk isteklerin en geç geleni (gecikmeli
  // servis adı araması) görülene kadar beklenir, sonra bir tur daha.
  const seen = (name: string) => m.calls.some(c => c.startsWith(`${name}(`));
  for (let i = 0; i < 100 && !(seen('logs') && seen('logsTimeseries') && seen('serviceNames')); i++) await settle();
  expect(seen('serviceNames')).toBe(true);
  await settle();
}

const qs = () => new URLSearchParams(window.location.search);
const kql = () => host!.querySelector<HTMLInputElement>('input[placeholder^="Ara…"]')!;
const btn = (text: string) => [...host!.querySelectorAll('button')].find(b => b.textContent?.trim() === text);
function type(input: HTMLInputElement, v: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, v);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}
// İstek kümesi sıradan bağımsız (efekt sırası şablonla değişebilir), sayı ve parametre birebir.
const taken = () => { const c = [...m.calls].sort(); m.calls = []; return c; };

beforeEach(() => {
  m.calls = [];
  try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel pencere */ }
  vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  vi.unstubAllGlobals();
  document.body.innerHTML = '';
});

describe('/logs liste şablonu pini (FAZ 4)', () => {
  it('açılış: istek listesi (uç + parametre) birebir', async () => {
    await mount(`/logs?q=${encodeURIComponent('level:error')}&service=svc-a&filters=${encodeURIComponent(PILLS)}&range=${RANGE}`);
    expect(taken()).toMatchInlineSnapshot(`
      [
        "annotations("svc-a", "<t>", "<t>")",
        "clusters("<t>", "<t>", "<obj>")",
        "copilotConfig()",
        "environments("")",
        "getDisplayPref("logs", "<obj>")",
        "getKibanaSettings("<obj>")",
        "getLogsSearchSettings("<obj>")",
        "getPreference("logs", "<obj>")",
        "logs({"limit":500,"from":"<t>","to":"<t>","skipTotal":true,"service":"svc-a","search":"http.status:\\"500\\" AND level:error","paging":true}, "<obj>", )",
        "logsFields("<obj>")",
        "logsMyTeam("<obj>")",
        "logsScope("<obj>")",
        "logsTimeseries({"from":"<t>","to":"<t>","service":"svc-a","search":"http.status:\\"500\\" AND level:error","groupBy":"severity","bucketSec":60}, "<obj>", )",
        "savedViews("logs")",
        "serviceNames("svc-a", 200)",
      ]
    `);
  });

  it('Search: taslak uygulanır, istek listesi ve URL birebir', async () => {
    await mount(`/logs?service=svc-a&range=${RANGE}`);
    m.calls = [];
    await act(async () => { type(kql(), 'service.name: orders-api'); });
    await act(async () => { btn('Search')!.click(); });
    await settle(); await settle();
    expect(qs().get('q')).toBe('service.name: orders-api');
    expect(taken()).toMatchInlineSnapshot(`
      [
        "logs({"limit":500,"from":"<t>","to":"<t>","skipTotal":true,"service":"svc-a","search":"service.name: orders-api","paging":true}, "<obj>", )",
        "logsTimeseries({"from":"<t>","to":"<t>","service":"svc-a","search":"service.name: orders-api","groupBy":"severity","bucketSec":60}, "<obj>", )",
      ]
    `);
  });

  it('Search: arama değişmediyse özel aralıkta yeniden sorgular (tek liste isteği)', async () => {
    await mount(`/logs?service=svc-a&range=${RANGE}`);
    m.calls = [];
    await act(async () => { type(kql(), 'x'); });
    await act(async () => { type(kql(), ''); });
    await act(async () => { kql().dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); });
    await settle(); await settle();
    expect(taken().filter(c => c.startsWith('logs('))).toHaveLength(1);
  });

  it('↻: pencereyi şimdiye taşır, istek listesi birebir', async () => {
    await mount('/logs?service=svc-a');
    m.calls = [];
    const refresh = host!.querySelector<HTMLButtonElement>('button[aria-label="Yenile"]')!;
    expect(refresh).not.toBeNull();
    await act(async () => { refresh.click(); });
    await settle(); await settle();
    expect(taken()).toMatchInlineSnapshot(`
      [
        "annotations("svc-a", "<t>", "<t>")",
        "logs({"limit":500,"from":"<t>","to":"<t>","skipTotal":true,"service":"svc-a","paging":true}, "<obj>", )",
        "logsTimeseries({"from":"<t>","to":"<t>","service":"svc-a","groupBy":"severity","bucketSec":300}, "<obj>", )",
      ]
    `);
  });

  it('canlı kuyruk: ana düğme hep Search, akış URL’si birebir', async () => {
    await mount(`/logs?service=svc-a&range=${RANGE}`);
    m.calls = [];
    await act(async () => { btn('▶ Live tail')!.click(); });
    await settle();
    expect(btn('⏸ Pause Live')).toBeTruthy();
    expect(btn('Search')).toBeTruthy();
    expect(host!.querySelector('button[aria-label="Yenile"]')).toBeNull();
    expect(taken()).toMatchInlineSnapshot(`
      [
        "EventSource(/api/logs/stream?service=svc-a)",
      ]
    `);
  });

  it('kontrol envanteri (hiçbir işlev kaybolmaz)', async () => {
    await mount(`/logs?service=svc-a&filters=${encodeURIComponent(PILLS)}&range=${RANGE}`);
    const names = new Set<string>();
    host!.querySelectorAll<HTMLElement>('button, input, select, a[href], [role="tab"]').forEach(el => {
      const n = el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.textContent?.trim() || el.getAttribute('title') || el.tagName;
      names.add(`${el.tagName.toLowerCase()}:${n.replace(/\d{1,2}:\d\d(:\d\d)?/g, 'HH:MM')}`);
    });
    expect([...names].sort()).toMatchInlineSnapshot(`
      [
        "a:system stats",
        "button:+ Filter ▾",
        "button:3 Oct 2025 HH:MM → 3 Oct 2025 HH:MM▾",
        "button:All0",
        "button:Clear",
        "button:Cluster — sıralı değil. Tıkla: bu alana göre sırala; Shift+tık: ek sıralama anahtarı",
        "button:Columns ▾",
        "button:Copy link",
        "button:DEBUG0",
        "button:Density: Comfortable — click to cycle",
        "button:Desenler",
        "button:ERROR0",
        "button:Export loaded rows",
        "button:Filter menu: http.status",
        "button:Görünüm ▾",
        "button:INFO0",
        "button:KQL ⓘ",
        "button:Logs",
        "button:More actions",
        "button:Operator: equals",
        "button:Pod — sıralı değil. Tıkla: bu alana göre sırala; Shift+tık: ek sıralama anahtarı",
        "button:Refresh now",
        "button:Remove the Cluster column",
        "button:Remove the Pod column",
        "button:Remove the Service column",
        "button:Remove: http.status equals 500",
        "button:Saved ▾",
        "button:Search — opens the command palette (⌘K)",
        "button:Service — sıralı değil. Tıkla: bu alana göre sırala; Shift+tık: ek sıralama anahtarı",
        "button:Share ▾",
        "button:Sorgu dili: KQL. Lucene geçiş kipine zorla",
        "button:Sorguyu iptal et",
        "button:Table options",
        "button:Theme: Kurumsal — choose a theme",
        "button:Time — yeniden eskiye. Tıkla: yönü çevir; Shift+tık: ek sıralama anahtarı",
        "button:Trace'e göre grupla",
        "button:Tümünü temizle",
        "button:Türkçe'ye geç",
        "button:Value: 500",
        "button:WARN0",
        "button:Yenile",
        "button:Zoom out (2×)",
        "button:Şablonlar",
        "button:ƒ Alanlar",
        "button:↓ newest first",
        "button:▶ Live tail",
        "input:Ara… (KQL: level:error and service.name:"orders-api")",
        "input:Service…",
        "input:Yüklenen satırlarda süz",
        "select:Auto-refresh",
        "select:Cluster",
        "select:Histogram kırılımı",
      ]
    `);
  });

  it('`/` hedefi KQL kutusu', async () => {
    await mount(`/logs?range=${RANGE}`);
    const first = document.querySelector<HTMLElement>('[data-shortcut-search]')!;
    const target = first.matches('input') ? first : first.querySelector('input');
    expect(target).toBe(kql());
  });
});
