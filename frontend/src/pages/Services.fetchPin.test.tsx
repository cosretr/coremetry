// @vitest-environment jsdom
//
// Services.fetchPin.test.tsx — services-ui FAZ 3 (sayfa kodu sorumluluğa göre
// bölünmeden ÖNCE yazıldı, sonra aynen yeşil kalmalı). Sahte olan yalnız AĞ
// katmanı; sayfanın fetch / URL / efekt mekaniği gerçek.
//
// NE ÇİVİLİYOR: istek sayısı, sırası ve parametreleri (ilk açılış, süzgeç,
// sıralama, sayfa, kıyas, errors-only, Reset, Enter/Search), URL yazımının
// replace olması ve URL'den açılış, satır üzerine gelince tek ön yükleme,
// sabitleme yıldızı. Liste şablonu FAZ 2 (ListPage'e geçişten ÖNCE eklendi,
// sonra aynen yeşil): `/` odağı, j/k + Enter, uygulama içi push gezinmesiyle
// kayıtlı görünüm uygulaması (SavedViewsBar.apply'ın yaptığı).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter, useNavigate, type NavigateFunction } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Service } from '@/lib/types';

type Call = { fn: string; args: unknown[] };
const m = vi.hoisted(() => ({
  rows: [] as unknown[],
  red: {} as Record<string, unknown>,
  total: null as number | null,
  deploy: null as unknown,
  calls: [] as { fn: string; args: unknown[] }[],
  views: [] as unknown[],
  fail: false,
}));
vi.mock('@/lib/api', () => {
  // Zaman aralığı nesnesi / ns sınırları saate bağlı: kayıtta yer tutucu.
  const norm = (a: unknown): unknown => {
    if (a && typeof a === 'object' && !Array.isArray(a) && 'from' in a && 'to' in a) return 'RANGE';
    return a;
  };
  const rec = (fn: string, args: unknown[], ns = false) =>
    m.calls.push({ fn, args: ns ? args.map(a => (typeof a === 'number' ? 'NS' : a)) : args.map(norm) });
  const page = (fn: string) => (_r: unknown, opts: unknown) => {
    rec(fn, [_r, opts]);
    return Promise.resolve({ services: m.rows, hasMore: false, total: m.total ?? m.rows.length });
  };
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    servicesPage: (r, o) => m.fail ? (rec('servicesPage', [r, o]), Promise.reject(new Error('timeout'))) : page('servicesPage')(r, o),
    servicesMetricRank: page('servicesMetricRank'),
    serviceSparklines: (...a) => { rec('serviceSparklines', a); return Promise.resolve({}); },
    servicesLastDeploy: (...a) => { rec('servicesLastDeploy', a); return Promise.resolve(m.deploy ?? { enabled: true, from: 0, to: 0, services: {} }); },
    servicesRedMetric: (...a) => { rec('servicesRedMetric', a); return Promise.resolve({ services: m.red }); },
    servicesRedMetricSpark: (...a) => { rec('servicesRedMetricSpark', a); return Promise.resolve({ services: {} }); },
    clusters: (...a) => { rec('clusters', a, true); return Promise.resolve({ clusters: ['c1', 'c2'] }); },
    namespaces: (...a) => { rec('namespaces', a, true); return Promise.resolve({ namespaces: ['ns1'] }); },
    serviceBundle: (...a) => { rec('serviceBundle', a); return Promise.resolve({}); },
    allServiceRuntimes: (...a) => { rec('allServiceRuntimes', a); return Promise.resolve({}); },
    servicesMetadata: (...a) => {
      rec('servicesMetadata', a);
      return Promise.resolve({ 'svc-a': { ownerTeam: 'team-a', sreTeam: 'sre-a' }, 'svc-b': { ownerTeam: 'team-b', sreTeam: 'sre-b' } });
    },
    serviceNames: (...a) => { rec('serviceNames', a); return Promise.resolve({ names: [], total: 0 }); },
    savedViews: (...a) => { rec('savedViews', a); return Promise.resolve(m.views); },
  };
  return {
    api: new Proxy({}, {
      get: (_t, k: string) => stub[k] ?? ((...a: unknown[]) => { rec(k, a); return Promise.resolve({}); }),
    }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
// Kayıtlı görünüm menüsü oturum kullanıcısını okur (silme izni); geri kalan modül gerçek.
vi.mock('@/components/AuthProvider', async (orig) => ({
  ...(await orig<typeof import('@/components/AuthProvider')>()),
  useAuth: () => ({ user: { id: 'u1', username: 'op', role: 'editor' }, loading: false }),
}));

import ServicesPage from './Services';
import { GlobalShortcuts } from '@/components/GlobalShortcuts';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

Element.prototype.scrollIntoView = function scrollIntoView() {};

const svc = (name: string, spanCount = 100): Service => ({
  name, spanCount, errorCount: 0, errorRate: 0, avgDurationMs: 10, p99DurationMs: 20,
  apdex: 0.99, apdexThresholdMs: 200,
});

let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = (ms = 40) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

// Uygulama içi gezinme tutamağı (SavedViewsBar.apply → navigate(path + '?' + qs), push).
let nav: NavigateFunction | null = null;
function NavProbe() { nav = useNavigate(); return null; }

async function mount(url = '/services', opts: { shortcuts?: boolean } = {}): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  const tree: ReactNode = (
    <BrowserRouter>
      <ConfirmProvider>
        <NavProbe />
        {opts.shortcuts && <GlobalShortcuts />}
        <ServicesPage />
      </ConfirmProvider>
    </BrowserRouter>
  );
  act(() => {
    root = createRoot(host!);
    root.render(<QueryClientProvider client={qc}>{tree}</QueryClientProvider>);
  });
  await wait();
  return host!;
}

// serviceNames = ServicePicker'ın kendi gecikmeli öneri isteği (bileşen bu
// işte değişmiyor, zamanlaması teste bağlı): sayfanın istek dizisinden ayrı.
// savedViews = kayıtlı görünüm menüsünün kendi liste isteği (liste şablonu FAZ 2,
// K9); sayısı ve parametresi aşağıdaki kayıtlı görünüm pininde ayrıca çivili.
const own = (cs: Call[]): Call[] => cs.filter(c => c.fn !== 'serviceNames' && c.fn !== 'savedViews');
const since = (n: number): Call[] => own(m.calls.slice(n));
const pageFns = (cs: Call[]) => cs.filter(c => c.fn === 'servicesPage' || c.fn === 'servicesMetricRank');
const svcRows = (el: HTMLElement) => [...el.querySelectorAll('table tbody tr[data-row-idx]')] as HTMLElement[];
const rowNames = (el: HTMLElement) => svcRows(el).map(tr => tr.querySelector('.cell-strong')?.textContent);
const button = (el: ParentNode, text: string) =>
  [...el.querySelectorAll('button')].find(b => b.textContent?.trim().startsWith(text)) as HTMLButtonElement | undefined;
const selectByFirst = (el: HTMLElement, first: string) =>
  [...el.querySelectorAll('select')].find(s => s.options[0]?.textContent?.startsWith(first)) as HTMLSelectElement;
const checkboxIn = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll('label')].find(l => l.textContent?.includes(label))!
    .querySelector('input[type="checkbox"], [role="checkbox"]') as HTMLElement;
// Liste şablonu FAZ 3 — kıyas onay kutusu yerine tablo üstü "Δ Prior period" anahtarı (aria-pressed).
const compareBtn = (el: HTMLElement) => button(el, 'Δ Prior period')!;
const isPressed = (b: HTMLElement) => b.getAttribute('aria-pressed') === 'true';
const isChecked = (c: HTMLElement) =>
  c instanceof HTMLInputElement ? c.checked : c.getAttribute('aria-checked') === 'true';

async function click(b: HTMLElement) { await act(async () => { b.click(); }); await wait(); }
async function setValue(input: HTMLInputElement | HTMLSelectElement, v: string) {
  const proto = input instanceof HTMLSelectElement ? HTMLSelectElement.prototype : HTMLInputElement.prototype;
  await act(async () => {
    Object.getOwnPropertyDescriptor(proto, 'value')!.set!.call(input, v);
    input.dispatchEvent(new Event(input instanceof HTMLSelectElement ? 'change' : 'input', { bubbles: true }));
  });
  await wait();
}
async function pressEnter(input: HTMLElement) {
  await act(async () => {
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', code: 'Enter', bubbles: true, cancelable: true }));
  });
  await wait();
}
async function hover(tr: HTMLElement) {
  await act(async () => { tr.dispatchEvent(new MouseEvent('mouseover', { bubbles: true, relatedTarget: document.body })); });
}
const openMoreFilters = async (el: HTMLElement) => {
  const trigger = el.querySelector('[data-testid="more-filters"] button') as HTMLElement;
  if (trigger.getAttribute('aria-expanded') !== 'true') await click(trigger);
};
const headLabel = (th: Element) => (th.textContent ?? '').replace(/[↕▲▼⋯]/g, '').trim();
const headerCell = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll('table thead th')].find(th => headLabel(th) === label) as HTMLElement;

beforeEach(() => {
  m.rows = [svc('svc-a', 300), svc('svc-b', 200), svc('svc-c', 100)];
  m.red = {};
  m.total = null;
  m.deploy = null;
  m.calls = [];
  m.views = [];
  try { localStorage.clear(); } catch { /* jsdom */ }
  try { sessionStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null; nav = null;
  window.history.replaceState(null, '', '/');
});

// 2026-12-18 — varsayılan kaynak span: sayfa isteğinin ardından yalnız span mini-grafiği
// (v0.10.2437 öncesi gibi); metrik kaynağında ek olarak RED metrik isteği.
const NAMES = ['svc-a', 'svc-b', 'svc-c'];
// 2026-12-18 — + Son deploy: sayfa başına TEK servicesLastDeploy (satır başına yok), iki kaynakta da.
const rowFetches = (): Call[] => [
  { fn: 'serviceSparklines', args: ['RANGE', NAMES, 80] },
  { fn: 'servicesLastDeploy', args: [NAMES] },
];
const metricRowFetches = (cluster = ''): Call[] => [
  ...rowFetches(),
  { fn: 'servicesRedMetric', args: ['RANGE', NAMES, { env: '', cluster }] },
];
const base = { limit: 50, offset: 0, sort: 'spanCount', dir: 'desc', withTotal: '1' };
const spanPage = (o: Record<string, unknown> = {}): Call => ({ fn: 'servicesPage', args: ['RANGE', { ...base, ...o }] });
const rank = (o: Record<string, unknown> = {}): Call => ({ fn: 'servicesMetricRank', args: ['RANGE', { ...base, ...o }] });
const METRIC_FNS = new Set(['servicesRedMetric', 'servicesRedMetricSpark', 'servicesMetricRank']);

describe('/services istek pini — ilk açılış', () => {
  it('istekler, sıra ve parametreler; URL\'e yazım yok; varsayılan span kaynağı metrik ucu çağırmaz', async () => {
    m.red = { 'svc-b': { source: 'http', requests: 5, errorRate: 0, avgMs: 1, p99Ms: 2 } };
    await mount();
    expect(own(m.calls)).toEqual([
      { fn: 'allServiceRuntimes', args: [] },
      { fn: 'servicesMetadata', args: [] },
      spanPage(),
      { fn: 'clusters', args: ['NS', 'NS'] },
      { fn: 'namespaces', args: ['NS', 'NS'] },
      ...rowFetches(),
    ]);
    expect(m.calls.filter(c => METRIC_FNS.has(c.fn))).toEqual([]);
    expect(window.location.search).toBe('');
  });

  it('URL\'den açılış: her süzgeç ilk isteğe ve denetimlere iner', async () => {
    const el = await mount('/services?ownerTeam=team-a&sreTeam=sre-b&err=1&minSpans=5&minP99=100&cluster=c1&namespace=ns1&compare=prior&q=svc&tech=java');
    expect(own(m.calls)).toEqual([
      { fn: 'allServiceRuntimes', args: [] },
      { fn: 'servicesMetadata', args: [] },
      spanPage({
        name: 'svc', ownerTeam: 'team-a', sreTeam: 'sre-b', tech: 'java', errorsOnly: '1', compare: 'prior',
        minSpans: 5, minP99: 100, cluster: 'c1', namespace: 'ns1',
      }),
      { fn: 'clusters', args: ['NS', 'NS'] },
      { fn: 'namespaces', args: ['NS', 'NS'] },
      ...rowFetches(),
    ]);
    expect(selectByFirst(el, 'All owner teams').value).toBe('team-a');
    expect(selectByFirst(el, 'All SRE teams').value).toBe('sre-b');
    expect(selectByFirst(el, 'All clusters').value).toBe('c1');
    expect(selectByFirst(el, 'All namespaces').value).toBe('ns1');
    expect((el.querySelector('input[aria-label="Minimum spans"]') as HTMLInputElement).value).toBe('5');
    expect((el.querySelector('input[aria-label="Minimum P99 latency in milliseconds"]') as HTMLInputElement).value).toBe('100');
    expect(isChecked(checkboxIn(el, 'Errors only'))).toBe(true);
    expect(isPressed(compareBtn(el))).toBe(true);
    expect((el.querySelector('input[placeholder="Filter services…"]') as HTMLInputElement).value).toBe('svc');
  });

  it('URL\'deki sayfa ilk isteğin offset\'i', async () => {
    m.total = 120;
    await mount('/services?page=3');
    expect(pageFns(own(m.calls))).toEqual([spanPage({ offset: 150 })]);
  });
});

describe('/services istek pini — süzgeç, sıralama, sayfa, kıyas', () => {
  it('owner team: tek sayfa isteği + satır istekleri, URL replace', async () => {
    const el = await mount();
    const n = m.calls.length; const h = history.length;
    await setValue(selectByFirst(el, 'All owner teams'), 'team-a');
    expect(since(n)).toEqual([spanPage({ ownerTeam: 'team-a' }), ...rowFetches()]);
    expect(window.location.search).toBe('?ownerTeam=team-a');
    expect(history.length - h).toBe(0);
  });

  it('sıralama (span kaynağı): RED sütunu ve ad sütunu /api/services, sıra ve yön sunucuya; URL replace', async () => {
    const el = await mount();
    const h = history.length;
    let n = m.calls.length;
    await click(headerCell(el, 'P99'));
    expect(since(n)).toEqual([spanPage({ sort: 'p99' }), ...rowFetches()]);
    expect(window.location.search).toBe('?s_services=p99.desc');
    n = m.calls.length;
    await click(headerCell(el, 'Service'));
    expect(since(n)).toEqual([
      { fn: 'servicesPage', args: ['RANGE', { ...base, sort: 'name', dir: 'asc' }] }, ...rowFetches(),
    ]);
    expect(window.location.search).toBe('?s_services=name.asc');
    expect(history.length - h).toBe(0);
  });

  it('sayfa: Next offset 50; sayfa>0 iken süzgeç tek istekle sayfa 0', async () => {
    m.total = 120;
    const el = await mount();
    const h = history.length;
    let n = m.calls.length;
    await click(button(el, 'Next')!);
    expect(since(n)).toEqual([spanPage({ offset: 50 }), ...rowFetches()]);
    expect(window.location.search).toBe('?page=1');
    n = m.calls.length;
    await setValue(selectByFirst(el, 'All owner teams'), 'team-a');
    expect(since(n)).toEqual([spanPage({ ownerTeam: 'team-a' }), ...rowFetches()]);
    expect(window.location.search).toBe('?ownerTeam=team-a');
    expect(history.length - h).toBe(0);
  });

  it('kıyas ve errors-only: her biri tek istek, URL replace, P99 Δ sütunu kıyasla gelir', async () => {
    const el = await mount();
    const h = history.length;
    let n = m.calls.length;
    await openMoreFilters(el);
    expect(since(n)).toEqual([]);
    expect([...el.querySelectorAll('table thead th')].map(headLabel)).not.toContain('P99 Δ');
    await click(compareBtn(el));
    expect(since(n)).toEqual([spanPage({ compare: 'prior' }), ...rowFetches()]);
    expect(window.location.search).toBe('?compare=prior');
    expect(isPressed(compareBtn(el))).toBe(true);
    expect([...el.querySelectorAll('table thead th')].map(headLabel)).toContain('P99 Δ');
    n = m.calls.length;
    await click(checkboxIn(el, 'Errors only'));
    expect(since(n)).toEqual([spanPage({ errorsOnly: '1', compare: 'prior' }), ...rowFetches()]);
    expect(window.location.search).toBe('?compare=prior&err=1');
    expect(history.length - h).toBe(0);
  });

  it('P99 Δ sıralaması kıyası kilitli-açık gösterir', async () => {
    const el = await mount('/services?s_services=p99Delta.desc');
    expect(pageFns(own(m.calls))).toEqual([
      { fn: 'servicesPage', args: ['RANGE', { ...base, sort: 'p99Delta', compare: 'prior' }] },
    ]);
    await openMoreFilters(el);
    const box = compareBtn(el);
    expect(isPressed(box)).toBe(true);
    // Kilitli-açık: aria-disabled (devre dışı düğme ipucunu göstermez) ve tık kıyası kapatmaz.
    expect(box.getAttribute('aria-disabled')).toBe('true');
    expect(box.getAttribute('title')).toMatch(/P99 Δ/);
    const n = m.calls.length;
    await click(box);
    expect(since(n)).toEqual([]);
    expect(isPressed(compareBtn(el))).toBe(true);
  });

  it('tablo üstü sağ: Δ Prior period + Columns ▾; ad ortadan kırpılır, tam ad ipucunda', async () => {
    const el = await mount();
    const slot = el.querySelector('[data-lp-slot="viewOptions"]') as HTMLElement;
    expect(button(slot, 'Δ Prior period')).toBeTruthy();
    expect(button(slot, 'Columns')?.getAttribute('aria-haspopup')).toBe('menu');
    const name = svcRows(el)[0].querySelector('.mid-ellipsis') as HTMLElement;
    expect(name.getAttribute('title')).toBe(name.textContent);
  });
});

describe('/services istek pini — Enter / Search / Reset', () => {
  it('yazarken istek yok; Enter ve Search hemen tek istek; 350 ms yankısı ikinci istek atmaz', async () => {
    const el = await mount();
    const h = history.length;
    const inp = el.querySelector('input[placeholder="Filter services…"]') as HTMLInputElement;
    let n = m.calls.length;
    await setValue(inp, 'svc');
    expect(since(n)).toEqual([]);
    await pressEnter(inp);
    expect(since(n)).toEqual([spanPage({ name: 'svc' }), ...rowFetches()]);
    expect(window.location.search).toBe('?q=svc');
    await wait(400);
    expect(since(n)).toEqual([spanPage({ name: 'svc' }), ...rowFetches()]);
    n = m.calls.length;
    await setValue(inp, 'svc-b');
    await click(button(el, 'Search')!);
    expect(since(n)).toEqual([spanPage({ name: 'svc-b' }), ...rowFetches()]);
    await wait(400);
    expect(since(n)).toEqual([spanPage({ name: 'svc-b' }), ...rowFetches()]);
    // Sayı kutusunda Enter de aramayı uygular (taslak ad süzgeci).
    await openMoreFilters(el);
    const ms = el.querySelector('input[aria-label="Minimum spans"]') as HTMLInputElement;
    n = m.calls.length;
    await setValue(ms, '7');
    expect(since(n)).toEqual([spanPage({ name: 'svc-b', minSpans: 7 }), ...rowFetches()]);
    expect(window.location.search).toBe('?q=svc-b&minSpans=7');
    n = m.calls.length;
    await setValue(inp, 'svc-c');
    await pressEnter(ms);
    expect(since(n)).toEqual([spanPage({ name: 'svc-c', minSpans: 7 }), ...rowFetches()]);
    await wait(400);
    expect(since(n)).toEqual([spanPage({ name: 'svc-c', minSpans: 7 }), ...rowFetches()]);
    expect(window.location.search).toBe('?q=svc-c&minSpans=7');
    expect(history.length - h).toBe(0);
  });

  it('Reset: tek istek, cluster korunur, taslak temizlenir', async () => {
    const el = await mount('/services?ownerTeam=team-a&err=1&minSpans=5&q=svc&cluster=c1&tech=java');
    const n = m.calls.length; const h = history.length;
    await click(button(el, 'Reset')!);
    expect(since(n)).toEqual([spanPage({ cluster: 'c1' }), ...rowFetches()]);
    expect(window.location.search).toBe('?cluster=c1');
    expect((el.querySelector('input[placeholder="Filter services…"]') as HTMLInputElement).value).toBe('');
    await wait(400);
    expect(since(n)).toEqual([spanPage({ cluster: 'c1' }), ...rowFetches()]);
    expect(history.length - h).toBe(0);
  });
});

describe('/services satır pini — ön yükleme ve sabitleme', () => {
  it('üzerine gelme: servis başına tek serviceBundle, satır seçilir', async () => {
    const el = await mount();
    const n = m.calls.length;
    const rows = svcRows(el);
    await hover(rows[0]); await hover(rows[0]); await wait();
    expect(since(n)).toEqual([{ fn: 'serviceBundle', args: ['svc-a', 'RANGE'] }]);
    await hover(rows[1]); await hover(rows[0]); await wait();
    expect(since(n)).toEqual([
      { fn: 'serviceBundle', args: ['svc-a', 'RANGE'] },
      { fn: 'serviceBundle', args: ['svc-b', 'RANGE'] },
    ]);
    expect(svcRows(el).map(r => r.className)).toEqual(['row-selected', '', '']);
  });

  it('yıldız: satır başa gelir, kanonik anahtara yazılır, istek/gezinme/URL yok', async () => {
    const el = await mount();
    const n = m.calls.length; const h = history.length;
    await click(svcRows(el)[2].querySelector('button[aria-label="svc-c servisini listenin başına sabitle"]') as HTMLElement);
    expect(rowNames(el)).toEqual(['svc-c', 'svc-a', 'svc-b']);
    expect(localStorage.getItem('coremetry.pinnedServices')).toBe('["svc-c"]');
    await click(svcRows(el)[0].querySelector('button[aria-label="svc-c sabitlemesini kaldır"]') as HTMLElement);
    expect(rowNames(el)).toEqual(['svc-a', 'svc-b', 'svc-c']);
    expect(localStorage.getItem('coremetry.pinnedServices')).toBe('[]');
    expect(since(n)).toEqual([]);
    expect(window.location.pathname).toBe('/services');
    expect(window.location.search).toBe('');
    expect(history.length - h).toBe(0);
  });
});

// ── Liste şablonu FAZ 2: kısayollar ve kayıtlı görünüm (ListPage'den ÖNCE yazıldı) ──
async function key(k: string, target: EventTarget = document.body) {
  await act(async () => {
    target.dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
  });
  await wait();
}
const selectedRows = (el: HTMLElement) =>
  svcRows(el).filter(tr => tr.classList.contains('row-selected')).map(tr => tr.querySelector('.cell-strong')?.textContent);

describe('/services kısayol pini — / ve j/k', () => {
  // jsdom yerleşim yapmaz (offsetParent hep null); GlobalShortcuts görünürlüğü ona bakar.
  const desc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'offsetParent');
  beforeEach(() => {
    Object.defineProperty(HTMLElement.prototype, 'offsetParent', {
      configurable: true, get() { return (this as HTMLElement).parentElement; },
    });
  });
  afterEach(() => { if (desc) Object.defineProperty(HTMLElement.prototype, 'offsetParent', desc); });

  // Topbar bu testte yok: `/` sayfa gövdesindeki ilk metin kutusuna düşer = arama seçicisi.
  it('`/` sayfa gövdesinde arama kutusuna odaklanır; istek ve URL yazımı yok', async () => {
    const el = await mount('/services', { shortcuts: true });
    const n = m.calls.length; const h = history.length;
    await key('/');
    expect(document.activeElement).toBe(el.querySelector('input[placeholder="Filter services…"]'));
    expect(since(n)).toEqual([]);
    expect(window.location.search).toBe('');
    expect(history.length - h).toBe(0);
  });

  it('j/k satır seçer, Enter seçili servisi açar; gezinme dışında istek yok', async () => {
    const el = await mount();
    const n = m.calls.length;
    await key('j');
    expect(selectedRows(el)).toEqual(['svc-a']);
    await key('j');
    expect(selectedRows(el)).toEqual(['svc-b']);
    await key('k');
    expect(selectedRows(el)).toEqual(['svc-a']);
    await key('j');
    await key('Enter');
    expect(window.location.pathname).toBe('/service');
    expect(new URLSearchParams(window.location.search).get('name')).toBe('svc-b');
    expect(since(n).filter(c => c.fn !== 'serviceBundle')).toEqual([]);
  });
});

describe('/services kayıtlı görünüm pini — uygulama içi push gezinmesi', () => {
  it('kayıtlı sorgu tek gezinmede uygulanır: istekler, denetimler, taslak; push (geri tuşu çalışır)', async () => {
    const el = await mount();
    const h = history.length;
    const n = m.calls.length;
    await act(async () => { nav!('/services?ownerTeam=team-a&err=1&compare=prior&q=svc-b&s_services=p99.desc'); });
    await wait();
    const applied = { name: 'svc-b', ownerTeam: 'team-a', errorsOnly: '1', compare: 'prior' };
    expect(since(n)).toEqual([spanPage(applied), spanPage({ ...applied, sort: 'p99' }), ...rowFetches()]);
    expect(history.length - h).toBe(1);
    expect(selectByFirst(el, 'All owner teams').value).toBe('team-a');
    expect(isChecked(checkboxIn(el, 'Errors only'))).toBe(true);
    expect(isPressed(compareBtn(el))).toBe(true);
    expect((el.querySelector('input[placeholder="Filter services…"]') as HTMLInputElement).value).toBe('svc-b');
    expect([...el.querySelectorAll('table thead th')].map(headLabel)).toContain('P99 Δ');
    // 350 ms taslak yankısı ikinci istek atmaz.
    const k = m.calls.length;
    await wait(400);
    expect(since(k)).toEqual([]);
  });

  // ListPage geçişiyle (K9) eklendi: compact "Saved ▾" menüsü aynı push gezinmesini yapar.
  it('Saved ▾ menüsü: tek liste isteği (page=services); menüden uygulama aynı istekleri atar, push', async () => {
    m.views = [{ id: 'v1', ownerId: 'u1', name: 'Ekip A hatalı', page: 'services', queryString: 'ownerTeam=team-a&err=1', pinned: false, createdAt: 0 }];
    const el = await mount();
    expect(m.calls.filter(c => c.fn === 'savedViews')).toEqual([{ fn: 'savedViews', args: ['services'] }]);
    const h = history.length;
    const n = m.calls.length;
    await click(button(el, 'Saved')!);
    const item = [...document.querySelectorAll('[role="menuitem"]')]
      .find(b => b.textContent?.includes('Ekip A hatalı')) as HTMLElement;
    await click(item);
    expect(since(n)).toEqual([spanPage({ ownerTeam: 'team-a', errorsOnly: '1' }), ...rowFetches()]);
    expect(window.location.search).toBe('?ownerTeam=team-a&err=1');
    expect(history.length - h).toBe(1);
    expect(selectByFirst(el, 'All owner teams').value).toBe('team-a');
    expect(isChecked(checkboxIn(el, 'Errors only'))).toBe(true);
    expect(button(el, '✓ Ekip A hatalı')).toBeTruthy();
  });
});

// ── 2026-12-18: liste kaynağı (Span varsayılan | Metrik) ──
const sourceRadio = (el: HTMLElement, label: string) =>
  [...el.querySelectorAll('[role="radiogroup"][aria-label="Source"] [role="radio"]')]
    .find(b => b.textContent?.trim() === label) as HTMLElement;
// 2026-12-18 — Problem sütunu adın ardına girdi: Spans artık 3. hücre.
const spanCell = (el: HTMLElement, name: string) =>
  svcRows(el).find(tr => tr.querySelector('.cell-strong')?.textContent === name)!
    .querySelectorAll('td')[2].textContent?.trim();
// 2026-12-18 — Last seen varsayılan gizli; operatörün açtığı hali (kalıcı `unhidden`).
const showLastSeen = () => localStorage.setItem('dt.services.widths', JSON.stringify({ sig: 'old', widths: {}, unhidden: ['lastSeen'] }));

describe('/services kaynak pini — span (varsayılan)', () => {
  it('RED sütunları /api/services\'ten, sıra ve yön sunucuya; metrik isteği yok', async () => {
    const el = await mount();
    for (const [label, sort] of [['Error span %', 'errorRate'], ['Avg', 'avg'], ['P50', 'p50'], ['P99', 'p99'], ['Spans', 'spanCount']] as const) {
      let n = m.calls.length;
      await click(headerCell(el, label));
      const first = pageFns(since(n));
      expect(first).toHaveLength(1);
      expect(first[0].fn).toBe('servicesPage');
      const dir1 = (first[0].args[1] as { dir: string }).dir;
      expect((first[0].args[1] as { sort: string }).sort).toBe(sort);
      n = m.calls.length;
      await click(headerCell(el, label));
      const second = pageFns(since(n));
      expect(second).toEqual([spanPage({ sort, dir: dir1 === 'asc' ? 'desc' : 'asc' })]);
    }
    expect(m.calls.filter(c => METRIC_FNS.has(c.fn))).toEqual([]);
  });

  it('satırlar sunucu sırasıyla (istemci yeniden dizmez), sabitlenen önde; hücre span değeri', async () => {
    // Sunucu sırası bilerek hücre değerine göre sırasız: span kaynağı yine de aynen basar.
    m.rows = [svc('svc-c', 100), svc('svc-a', 300), svc('svc-b', 200)];
    m.red = { 'svc-c': { source: 'http', requests: 9999, errorRate: 0, avgMs: 1, p99Ms: 2 } };
    localStorage.setItem('coremetry.pinnedServices', '["svc-b"]');
    const el = await mount();
    expect(rowNames(el)).toEqual(['svc-b', 'svc-c', 'svc-a']);
    expect(spanCell(el, 'svc-c')).toBe('100');
  });

  it('Last seen filo sırası ucundan (metrik arka ucu gerekmez), iki yönde; satır isteği yalnız span', async () => {
    showLastSeen();
    const el = await mount();
    let n = m.calls.length;
    await click(headerCell(el, 'Last seen'));
    const a = since(n);
    const dir1 = (a[0].args[1] as { dir: string }).dir;
    expect(a).toEqual([rank({ sort: 'lastSeen', dir: dir1 }), ...rowFetches()]);
    n = m.calls.length;
    await click(headerCell(el, 'Last seen'));
    expect(since(n)).toEqual([rank({ sort: 'lastSeen', dir: dir1 === 'asc' ? 'desc' : 'asc' }), ...rowFetches()]);
  });

  it('P99 Δ /api/services (kıyas zorunlu), iki yönde', async () => {
    const el = await mount('/services?compare=prior');
    let n = m.calls.length;
    await click(headerCell(el, 'P99 Δ'));
    const a = pageFns(since(n));
    const dir1 = (a[0].args[1] as { dir: string }).dir;
    expect(a).toEqual([spanPage({ sort: 'p99Delta', dir: dir1, compare: 'prior' })]);
    n = m.calls.length;
    await click(headerCell(el, 'P99 Δ'));
    expect(pageFns(since(n))).toEqual([spanPage({ sort: 'p99Delta', dir: dir1 === 'asc' ? 'desc' : 'asc', compare: 'prior' })]);
  });

  // 2026-12-18 — P50 sütunu Avg ile P99 arasında; değer span'den, alanı olmayan satır "—".
  it('P50: Avg ile P99 arasında; span değeri, alan yoksa "—"', async () => {
    m.rows = [{ ...svc('svc-a', 300), p50DurationMs: 7.25 }, svc('svc-b', 200), svc('svc-c', 100)];
    const el = await mount();
    const heads = [...el.querySelectorAll('table thead th')].map(headLabel);
    const i = heads.indexOf('P50');
    expect(heads.slice(i - 1, i + 2)).toEqual(['Avg', 'P50', 'P99']);
    const cell = (name: string) => svcRows(el).find(tr => tr.querySelector('.cell-strong')?.textContent === name)!
      .querySelectorAll('td')[i].textContent?.trim();
    expect(cell('svc-a')).toBe('7.25 ms');
    expect(cell('svc-b')).toBe('—');
  });

  it('alt şerit: sıra ve değerler span (ClickHouse)', async () => {
    const el = await mount();
    expect(el.textContent).toContain('(spans, ClickHouse)');
  });
});

describe('/services kaynak pini — metrik (bugünkü davranış)', () => {
  it('derin link ?source=metric: filo ucu + RED istekleri, anahtar Metrics seçili', async () => {
    m.red = { 'svc-b': { source: 'http', requests: 5, errorRate: 0, avgMs: 1, p99Ms: 2 } };
    const el = await mount('/services?source=metric');
    expect(own(m.calls)).toEqual([
      { fn: 'allServiceRuntimes', args: [] },
      { fn: 'servicesMetadata', args: [] },
      rank(),
      { fn: 'clusters', args: ['NS', 'NS'] },
      { fn: 'namespaces', args: ['NS', 'NS'] },
      ...metricRowFetches(),
      { fn: 'servicesRedMetricSpark', args: ['RANGE', ['svc-b'], ['http'], 80, { env: '', cluster: '' }] },
    ]);
    expect(sourceRadio(el, 'Metrics').getAttribute('aria-checked')).toBe('true');
    expect(spanCell(el, 'svc-b')).toBe('5');
    expect(el.textContent).not.toContain('(spans, ClickHouse)');
  });

  it('sıralama: RED sütunu filo ucundan, ad sütunu /api/services; Last seen ve P99 Δ iki yönde', async () => {
    showLastSeen();
    const el = await mount('/services?source=metric&compare=prior');
    let n = m.calls.length;
    await click(headerCell(el, 'P99'));
    expect(since(n)).toEqual([rank({ sort: 'p99', compare: 'prior' }), ...metricRowFetches()]);
    n = m.calls.length;
    await click(headerCell(el, 'Service'));
    expect(since(n)).toEqual([spanPage({ sort: 'name', dir: 'asc', compare: 'prior' }), ...metricRowFetches()]);
    n = m.calls.length;
    await click(headerCell(el, 'Last seen'));
    const ls = pageFns(since(n));
    const d1 = (ls[0].args[1] as { dir: string }).dir;
    expect(ls).toEqual([rank({ sort: 'lastSeen', dir: d1, compare: 'prior' })]);
    n = m.calls.length;
    await click(headerCell(el, 'Last seen'));
    expect(pageFns(since(n))).toEqual([rank({ sort: 'lastSeen', dir: d1 === 'asc' ? 'desc' : 'asc', compare: 'prior' })]);
    n = m.calls.length;
    await click(headerCell(el, 'P99 Δ'));
    const pd = pageFns(since(n));
    const d2 = (pd[0].args[1] as { dir: string }).dir;
    expect(pd).toEqual([spanPage({ sort: 'p99Delta', dir: d2, compare: 'prior' })]);
    n = m.calls.length;
    await click(headerCell(el, 'P99 Δ'));
    expect(pageFns(since(n))).toEqual([spanPage({ sort: 'p99Delta', dir: d2 === 'asc' ? 'desc' : 'asc', compare: 'prior' })]);
  });

  // 2026-12-18 — P50 Apdex gibi: metrik kaynağında da sıra /api/services?sort=p50 (filo ucu değil), iki yönde.
  it('P50 sıralaması /api/services\'ten, iki yönde; filo ucu çağrılmaz', async () => {
    const el = await mount('/services?source=metric');
    let n = m.calls.length;
    await click(headerCell(el, 'P50'));
    expect(since(n)).toEqual([spanPage({ sort: 'p50', dir: 'desc' }), ...metricRowFetches()]);
    n = m.calls.length;
    await click(headerCell(el, 'P50'));
    expect(since(n)).toEqual([spanPage({ sort: 'p50', dir: 'asc' }), ...metricRowFetches()]);
    expect(m.calls.filter(c => c.fn === 'servicesMetricRank').length).toBe(1); // yalnız açılış (spanCount)
  });

  it('anahtar: Metrics bugünkü istekleri atar ve URL\'e yazar; Spans varsayılana döner ve paramı siler', async () => {
    const el = await mount();
    expect(sourceRadio(el, 'Spans').getAttribute('aria-checked')).toBe('true');
    let n = m.calls.length;
    await click(sourceRadio(el, 'Metrics'));
    expect(since(n)).toEqual([rank(), ...metricRowFetches()]);
    expect(window.location.search).toBe('?source=metric');
    n = m.calls.length;
    await click(sourceRadio(el, 'Spans'));
    expect(since(n)).toEqual([spanPage(), ...rowFetches()]);
    expect(window.location.search).toBe('');
  });

  it('geri / ileri: kaynak URL\'den türetilir', async () => {
    const el = await mount();
    await act(async () => { nav!('/services?source=metric'); });
    await wait();
    expect(sourceRadio(el, 'Metrics').getAttribute('aria-checked')).toBe('true');
    const n = m.calls.length;
    await act(async () => { window.history.back(); });
    await wait(80);
    expect(window.location.search).toBe('');
    expect(sourceRadio(el, 'Spans').getAttribute('aria-checked')).toBe('true');
    expect(pageFns(since(n))).toEqual([spanPage()]);
  });

  it('Reset kaynağı korur', async () => {
    const el = await mount('/services?source=metric&ownerTeam=team-a');
    await click(button(el, 'Reset')!);
    expect(window.location.search).toBe('?source=metric');
  });
});

// 2026-12-18 — onaylı mockup services-kolonlar.html: Problem / Son deploy / Takım
// sütunları; Takım ve Last seen varsayılan gizli.
describe('/services yeni sütunlar (2026-12-18)', () => {
  const MIN = 60_000;
  const headLabels = (el: HTMLElement) => [...el.querySelectorAll('table thead th')].map(headLabel).filter(Boolean);
  const cellOf = (el: HTMLElement, name: string, idx: number) =>
    svcRows(el).find(tr => tr.querySelector('.cell-strong')?.textContent === name)!.querySelectorAll('td')[idx] as HTMLElement;
  const rollout = (wl: string, tag: string, startedAt: number) => ({
    clusterId: 'prod-a', namespace: 'pay', workload: wl, kind: 'Deployment', revision: `${wl}-7f`, startedAt,
    status: 'completed', prevRevision: '', image: `reg/${wl}:${tag}`, imageTag: tag, prevImage: '', prevImageTag: '',
    firstSpanAt: 0, trafficConfirmedAt: 0, ksmStartedAt: 0, podsReadyAt: 0, ksmNotReadySince: 0, completedAt: 0,
    detectedBy: 'ksm', spanCount: 0, note: '', updatedAt: startedAt,
  });

  it('varsayılan sütun sırası; Team ve Last seen açık (2026-12-29)', async () => {
    const el = await mount();
    expect(headLabels(el)).toEqual(['Service', 'Problems', 'Spans', 'Error span %', 'Avg', 'P50', 'P99', 'Apdex', 'Last deploy', 'Team', 'Last seen']);
  });

  it('Problem hücresi: en yüksek öncelik + sayı, Problems sayfasına servis süzgeciyle; yoksa —', async () => {
    m.rows = [{ ...svc('svc-a', 300), openProblems: 2, worstPriority: 'P1' }, svc('svc-b', 200), svc('svc-c', 100)];
    const el = await mount();
    const a = cellOf(el, 'svc-a', 1).querySelector('a')!;
    expect(a.getAttribute('href')).toBe('/inbox?service=svc-a&prio=P1,P2,P3&kind=problem&env=');
    expect(a.querySelector('.badge')?.textContent).toBe('P1');
    expect(a.textContent).toBe('P12');
    expect(cellOf(el, 'svc-b', 1).querySelector('a')).toBeNull();
    expect(cellOf(el, 'svc-b', 1).textContent).toBe('—');
  });

  it('Son deploy: etiket · yaş, Deploys çekmecesine link, nokta yalnız aralık içinde, yoksa —; sayfa başına tek istek', async () => {
    const now = Date.now();
    m.deploy = { enabled: true, from: 0, to: 0, services: {
      'svc-a': rollout('svc-a', 'v3.18.2', now - 42 * MIN),
      'svc-b': rollout('svc-b', 'v7.4.0', now - 3 * 24 * 60 * MIN),
    } };
    const el = await mount();
    const LAST = 8; // name, problems, spans, err, avg, p50, p99, apdex, lastDeploy (Δ kapalı: hücre yok)
    const a = cellOf(el, 'svc-a', LAST).querySelector('a')!;
    expect(a.textContent).toBe('v3.18.2 · 42 min ago');
    expect(a.getAttribute('href')).toBe(`/rollouts?rollout=prod-a|pay|svc-a|svc-a-7f|${now - 42 * MIN}`);
    expect(a.querySelector('[data-testid="svc-deploy-new"]')?.getAttribute('title')).toBe('Deployed in the selected time range');
    const b = cellOf(el, 'svc-b', LAST).querySelector('a')!;
    expect(b.textContent).toBe('v7.4.0 · 3 days ago');
    expect(b.querySelector('[data-testid="svc-deploy-new"]')).toBeNull();
    expect(cellOf(el, 'svc-c', LAST).textContent).toBe('—');
    expect(m.calls.filter(c => c.fn === 'servicesLastDeploy')).toEqual([{ fn: 'servicesLastDeploy', args: [NAMES] }]);
  });

  // İnceleme bulgusu (2026-12-18): nokta ölçütü listeyi getiren isteğin
  // aralığı. Ön ayarlı pencere açık kalıp sayfa yeniden çekilince (sıralama,
  // sayfa) sonradan başlayan rollout da noktayı alır; render anında memo'lanan
  // eski 'to' onu dışarıda bırakıyordu.
  it('Son deploy noktası: yeniden çekilen sayfada aralık o isteğin anından', async () => {
    const el = await mount();
    const real = Date.now();
    const spy = vi.spyOn(Date, 'now').mockReturnValue(real + 20 * MIN);
    try {
      m.deploy = { enabled: true, from: 0, to: 0, services: { 'svc-a': rollout('svc-a', 'v3.18.3', real + 10 * MIN) } };
      await click(headerCell(el, 'P99'));
      const a = cellOf(el, 'svc-a', 8).querySelector('a')!;
      expect(a.textContent).toContain('v3.18.3');
      expect(a.querySelector('[data-testid="svc-deploy-new"]')).not.toBeNull();
    } finally {
      spy.mockRestore();
    }
  });

  it('Rollouts kapalı ya da okuma hatası: sütun —, sayfa çalışır', async () => {
    m.deploy = { enabled: false, from: 0, to: 0, services: { 'svc-a': rollout('svc-a', 'v1', Date.now()) } };
    const el = await mount();
    expect(cellOf(el, 'svc-a', 8).textContent).toBe('—');
    expect(rowNames(el)).toEqual(['svc-a', 'svc-b', 'svc-c']);
  });

  it('Team: katalogdaki sahip takım, yoksa —; kullanıcının kapattığı sütun kapalı kalır', async () => {
    localStorage.setItem('dt.services.widths', JSON.stringify({ sig: 'old', widths: {}, hidden: ['lastSeen'], hv: 1 }));
    const el = await mount();
    expect(headLabels(el)).toEqual(['Service', 'Problems', 'Spans', 'Error span %', 'Avg', 'P50', 'P99', 'Apdex', 'Last deploy', 'Team']);
    expect(cellOf(el, 'svc-a', 9).textContent).toBe('team-a');
    expect(cellOf(el, 'svc-c', 9).textContent).toBe('—');
  });

  it('Problem sırası iki kaynakta filo ucundan, iki yönde', async () => {
    const el = await mount();
    let n = m.calls.length;
    await click(headerCell(el, 'Problems'));
    const d1 = (pageFns(since(n))[0].args[1] as { dir: string }).dir;
    expect(d1).toBe('desc');
    expect(since(n)).toEqual([rank({ sort: 'problems', dir: 'desc' }), ...rowFetches()]);
    n = m.calls.length;
    await click(headerCell(el, 'Problems'));
    expect(pageFns(since(n))).toEqual([rank({ sort: 'problems', dir: 'asc' })]);
  });

  it('Türkçe başlıklar', async () => {
    localStorage.setItem('coremetry.lang', 'tr');
    const el = await mount();
    expect(headLabels(el)).toEqual(['Service', 'Problem', 'Spans', 'Hatalı span %', 'Avg', 'P50', 'P99', 'Apdex', 'Son deploy', 'Takım', 'Last seen']);
  });
});


// Operatör-bildirimli (v0.10.2735): birkaç karakter yazıp yeniden yazınca arama bozuluyordu.
// Boş sonuçtan ya da hatadan sonraki okuma süzgeç satırını söküyor, kutu odağı ve tuşları yitiriyordu.
describe('Services araması: kutu yeniden okumada yerinde kalır', () => {
  const box = () => host!.querySelector<HTMLInputElement>('input[role="combobox"]');
  const write = (v: string) => act(async () => {
    const el = box()!;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(el, v);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  });
  const enter = () => act(async () => {
    box()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
  });
  afterEach(() => { m.fail = false; });

  it.each([['boş sonuç', false], ['okuma hatası', true]])('🔴 %s sonrası yazmaya devam: aynı kutu, odak ve metin durur', async (_n, fail) => {
    m.rows = [svc('svc-a')];
    await mount();
    const first = box()!;
    act(() => first.focus());
    m.rows = []; m.fail = fail;
    await write('zz'); await enter(); await wait();
    expect(box()).toBe(first);
    m.rows = [svc('svc-a')]; m.fail = false;
    await write('svc'); await enter();
    expect(box()).toBe(first);
    await wait();
    expect(box()).toBe(first);
    expect(document.activeElement).toBe(first);
    expect(first.value).toBe('svc');
    expect(rowNames(host!)).toEqual(['svc-a']);
  });
});
