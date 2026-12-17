// @vitest-environment jsdom
//
// Traces.listPage.test.tsx — liste şablonu FAZ 4 (Traces) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçişten sonra aynen
// yeşil kalmalı. Çiviler: açılışta, Search'te (taslak → tek tur) ve görünüm
// değişiminde atılan isteklerin TAM listesi (uç + parametre), URL yazımı,
// sayfanın üç görünümdeki kontrol envanteri, CSV bağlantısı ve `/` kısayolunun
// Service yuvasına inmesi. Sahte olan yalnız ağ katmanı.
// Geçişte bilinçli tek fark: eski sayfa Saved ▾'ı grafik iskeletinden grafik
// başlığına ve görünüm değişiminde filtre şeridine TAŞIYORDU (her taşıma yeniden
// mount = bir `savedViews("traces")` daha). Şablonda Saved ▾ sağ kümede sabit:
// açılışta 2 → 1, Aggregated'a geçişte 1 → 0 istek. Diğer her istek birebir.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import Traces from './Traces';

const m = vi.hoisted(() => ({ calls: [] as string[] }));

// Zaman damgası (ms/ns/ISO) ve AbortSignal istekten isteğe değişir; geri kalan her alan çivilenir.
function norm(v: unknown): string {
  return JSON.stringify(v, (_k, x) => {
    if (x && typeof x === 'object' && !Array.isArray(x) && Object.getPrototypeOf(x) !== Object.prototype) return '<obj>';
    if (typeof x === 'number' && x > 1e11) return '<t>';
    if (typeof x === 'string' && /^\d{4}-\d\d-\d\dT/.test(x)) return '<t>';
    if (typeof x === 'string' && /^\d{12,}$/.test(x)) return '<t>';
    return x;
  });
}

vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i + 1).padStart(32, '0'), serviceName: 'svc-a', rootName: `GET /a/${i}`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false,
  }));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    tracesAggregate: () => Promise.resolve([{ groupKey: 'svc-a', count: 2, errorCount: 0, p50Ms: 1, p95Ms: 2, p99Ms: 3, avgMs: 1 }]),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
    attributeKeys: () => Promise.resolve([]),
    spanMetricBatch: () => Promise.resolve({ series: { count: [], errors: [], rt: [] } }),
    savedViews: () => Promise.resolve([]),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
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

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
Element.prototype.scrollIntoView = function scrollIntoView() {};
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
const RANGE = 'custom:1759494780000-1759497240000';
const seen = (name: string) => m.calls.some(c => c.startsWith(`${name}(`));
// Sabit süre yük altında yetmez: beklenen isteklerin hepsi görülene kadar beklenir, sonra bir tur daha.
async function until(...names: string[]) {
  for (let i = 0; i < 150 && !names.every(seen); i++) await settle();
  for (const n of names) expect(seen(n), n).toBe(true);
  await settle();
}

async function mount(url: string, ...expect: string[]) {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><ConfirmProvider><Traces /></ConfirmProvider></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  // Açılışın TÜM istekleri (tracesExtras liste cevabından sonra, attributeKeys 200 ms
  // debounce'la gelir); yük altında geç gelen bir açılış isteği sonraki adımın listesine sızmasın.
  await until(...(expect.length ? expect : [
    'traces', 'tracesCount', 'tracesExtras', 'spanMetricBatch', 'savedViews', 'getPreference',
    'getTraceRootDef', 'clusters', 'entityClusters', 'environments', 'attributeKeys',
  ]));
}

const qs = () => new URLSearchParams(window.location.search);
const btn = (text: string) => [...host!.querySelectorAll('button')].find(b => b.textContent?.trim() === text);
// İstek kümesi sıradan bağımsız (efekt sırası şablonla değişebilir), sayı ve parametre birebir.
const taken = () => { const c = [...m.calls].sort(); m.calls = []; return c; };
function inventory() {
  const names = new Set<string>();
  host!.querySelectorAll<HTMLElement>('button, input, select, a[href], [role="tab"], [role="radio"]').forEach(el => {
    const n = el.getAttribute('aria-label') || el.getAttribute('placeholder') || el.textContent?.trim() || el.getAttribute('title') || el.tagName;
    names.add(`${el.tagName.toLowerCase()}:${n.replace(/\d{1,2}:\d\d(:\d\d)?/g, 'HH:MM')}`);
  });
  return [...names].sort();
}

beforeEach(() => {
  m.calls = [];
  try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel pencere */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

describe('/traces liste şablonu pini (FAZ 4)', () => {
  it('açılış: istek listesi (uç + parametre) birebir', async () => {
    await mount(`/traces?service=svc-a&minMs=100&range=${RANGE}`);
    expect(taken()).toMatchInlineSnapshot(`
      [
        "attributeKeys({"fromNs":"<t>","toNs":"<t>"}, 500, )",
        "clusters("<t>", "<t>", "<obj>")",
        "entityClusters("<obj>")",
        "environments("")",
        "getPreference("traces-list", "<obj>")",
        "getTraceRootDef("<obj>")",
        "savedViews("traces")",
        "spanMetricBatch({"from":"<t>","to":"<t>","step":60,"filters":"[{\\"k\\":\\"kind\\",\\"op\\":\\"IN\\",\\"v\\":[\\"server\\",\\"consumer\\"]}]","dsl":"service.name = \\"svc-a\\"","linePoints":160,"aggs":[{"name":"count","agg":"count"},{"name":"errors","agg":"errors"},{"name":"rt","agg":"avg","field":"duration_ms"}]}, "<obj>")",
        "traceThinningCoverage()",
        "traces({"limit":50,"offset":0,"from":"<t>","to":"<t>","sort":"time","order":"desc","service":"svc-a","minMs":"100","count":"skip"}, "<obj>")",
        "tracesCount({"limit":50,"offset":0,"from":"<t>","to":"<t>","service":"svc-a","minMs":"100"}, "<obj>")",
        "tracesExtras({"traceIds":"00000000000000000000000000000001,00000000000000000000000000000002","extraAttrs":"http.method,http.route,deployment.environment","from":"<t>","to":"<t>","service":"svc-a"})",
      ]
    `);
  });

  it('Search: taslak uygulanır, tek tur; istek listesi ve URL birebir', async () => {
    await mount(`/traces?service=svc-a&range=${RANGE}`);
    m.calls = [];
    await act(async () => { btn('Errors only')!.click(); });
    await settle();
    expect(taken()).toEqual([]); // taslak istek atmaz
    await act(async () => { host!.querySelector<HTMLButtonElement>('.fb-apply button')!.click(); });
    await until('traces', 'tracesCount');
    expect(qs().get('hasError')).toBe('true');
    expect(qs().get('service')).toBe('svc-a');
    expect(taken()).toMatchInlineSnapshot(`
      [
        "traces({"limit":50,"offset":0,"from":"<t>","to":"<t>","sort":"time","order":"desc","service":"svc-a","hasError":true,"count":"skip"}, "<obj>")",
        "tracesCount({"limit":50,"offset":0,"from":"<t>","to":"<t>","service":"svc-a","hasError":true}, "<obj>")",
        "tracesErrorHistogram({"service":"svc-a","hasError":true,"from":"<t>","to":"<t>","step":60,"stat":"avg","linePoints":160}, "<obj>")",
        "tracesExtras({"traceIds":"00000000000000000000000000000001,00000000000000000000000000000002","extraAttrs":"http.method,http.route,deployment.environment","from":"<t>","to":"<t>","service":"svc-a"})",
      ]
    `);
  });

  it('⌘Enter kapsamı: süzgeç satırı ve görünüm anahtarı = Search; tablo ve grafik değil', async () => {
    await mount(`/traces?range=${RANGE}`);
    const cmdEnter = (el: Element) => act(async () => {
      el.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', metaKey: true, bubbles: true, cancelable: true }));
    });
    const toggle = btn('Errors only')!;
    await act(async () => { toggle.click(); });
    m.calls = [];
    await cmdEnter(host!.querySelector('[data-tour="traces-table"]')!);
    await cmdEnter([...host!.querySelectorAll('[role="radio"]')].find(e => e.textContent === 'Volume')!);
    await settle();
    expect(taken().filter(c => c.startsWith('traces('))).toEqual([]);
    await cmdEnter(toggle);
    await until('traces');
    expect(qs().get('hasError')).toBe('true');
    await act(async () => { toggle.click(); });
    m.calls = [];
    await cmdEnter([...host!.querySelectorAll('[role="radio"]')].find(e => e.textContent === 'Traces')!);
    await until('traces');
    expect(qs().get('hasError')).toBeNull();
  });

  it('görünüm: Aggregated ve Shapes istekleri ve URL birebir', async () => {
    await mount(`/traces?service=svc-a&range=${RANGE}`);
    m.calls = [];
    await act(async () => { [...host!.querySelectorAll<HTMLElement>('[role="radio"]')].find(e => e.textContent === 'Aggregated')!.click(); });
    await until('tracesAggregate');
    expect(qs().get('view')).toBe('aggregate');
    expect(taken()).toMatchInlineSnapshot(`
      [
        "tracesAggregate({"groupBy":"operation","sort":"count","order":"desc","limit":200,"from":"<t>","to":"<t>","service":"svc-a"})",
      ]
    `);
    expect(inventory()).toMatchInlineSnapshot(`
      [
        "a:⬇ CSV",
        "button:+ Filter",
        "button:3 Oct 2025 HH:MM → 3 Oct 2025 HH:MM▾",
        "button:Aggregated",
        "button:Clear: Service",
        "button:Copy link",
        "button:Density: Comfortable — click to cycle",
        "button:Durationall▾",
        "button:Errors only",
        "button:Operationall▾",
        "button:Refresh now",
        "button:Reset",
        "button:Root only",
        "button:Saved ▾",
        "button:Search",
        "button:Search — opens the command palette (⌘K)",
        "button:Servicesvc-a▾",
        "button:Shapes",
        "button:Table options",
        "button:Theme: Kurumsal — choose a theme",
        "button:Traces",
        "button:Türkçe'ye geç",
        "button:Zoom out (2×)",
        "button:http.method = POST",
        "button:kind = server",
        "button:status_code = error",
        "button:＋ Having",
        "select:Auto-refresh",
        "select:Cluster",
        "select:OperationServiceKindStatusHTTP methodHTTP routeHTTP statusHostDeploy envScopeAttribute…",
      ]
    `);
    await act(async () => { [...host!.querySelectorAll<HTMLElement>('[role="radio"]')].find(e => e.textContent === 'Shapes')!.click(); });
    await settle(); await settle();
    expect(qs().get('view')).toBe('shapes');
    expect(inventory()).toMatchInlineSnapshot(`
      [
        "a:000000000000…",
        "a:GET /a/0",
        "a:GET /a/1",
        "a:⬇ CSV",
        "button:+ Filter",
        "button:3 Oct 2025 HH:MM → 3 Oct 2025 HH:MM▾",
        "button:Aggregated",
        "button:Clear: Service",
        "button:Copy link",
        "button:Density: Comfortable — click to cycle",
        "button:Durationall▾",
        "button:Errors only",
        "button:Operationall▾",
        "button:Refresh now",
        "button:Reset",
        "button:Root only",
        "button:Saved ▾",
        "button:Search",
        "button:Search — opens the command palette (⌘K)",
        "button:Servicesvc-a▾",
        "button:Shapes",
        "button:Table options",
        "button:Theme: Kurumsal — choose a theme",
        "button:Traces",
        "button:Türkçe'ye geç",
        "button:Zoom out (2×)",
        "button:http.method = POST",
        "button:kind = server",
        "button:status_code = error",
        "select:Auto-refresh",
        "select:Cluster",
      ]
    `);
  });

  it('kontrol envanteri (Traces görünümü; hiçbir işlev kaybolmaz)', async () => {
    await mount(`/traces?service=svc-a&range=${RANGE}`);
    expect(inventory()).toMatchInlineSnapshot(`
      [
        "a:⬇ CSV",
        "button:+ Filter",
        "button:3 Oct 2025 HH:MM → 3 Oct 2025 HH:MM▾",
        "button:Aggregated",
        "button:Clear: Service",
        "button:Collapse chart",
        "button:Columns (3) ▾",
        "button:Copy link",
        "button:Density: Comfortable — click to cycle",
        "button:Durationall▾",
        "button:Errors only",
        "button:Filter by Duration",
        "button:Filter by Name",
        "button:Filter by Service",
        "button:Filter by Status",
        "button:Filter by deployment.environment",
        "button:Filter by http.method",
        "button:Filter by http.route",
        "button:Latency",
        "button:Next →",
        "button:Operationall▾",
        "button:Refresh now",
        "button:Reset",
        "button:Root only",
        "button:Saved ▾",
        "button:Search",
        "button:Search — opens the command palette (⌘K)",
        "button:Servicesvc-a▾",
        "button:Shapes",
        "button:Table options",
        "button:Theme: Kurumsal — choose a theme",
        "button:Traces",
        "button:Türkçe'ye geç",
        "button:Volume",
        "button:Zoom out (2×)",
        "button:avg",
        "button:http.method = POST",
        "button:kind = server",
        "button:p50",
        "button:p95",
        "button:p99",
        "button:status_code = error",
        "button:← Prev",
        "input:Go to page",
        "select:Auto-refresh",
        "select:Cluster",
      ]
    `);
    const csv = host!.querySelector<HTMLAnchorElement>('a[href^="/api/traces/export.csv"]')!;
    expect(csv.getAttribute('href')!.replace(/=\d{12,}/g, '=<t>')).toBe(
      '/api/traces/export.csv?from=<t>&to=<t>&service=svc-a&extraAttrs=http.method%2Chttp.route%2Cdeployment.environment&sort=time&order=desc');
    // Sonuç sayısı + sıralama metni ekranda.
    expect(host!.textContent).toContain('2 total');
    expect(host!.textContent).toContain('sorted by time desc');
  });

  it('`/` hedefi Service yuvası', async () => {
    await mount(`/traces?range=${RANGE}`);
    const opted = [...document.querySelectorAll<HTMLElement>('[data-shortcut-search]')];
    const first = opted.find(el => el.matches('input, button') || el.querySelector('input'))!;
    expect(first.matches('button')).toBe(true);
    expect(first.textContent).toContain('Service');
  });
});
