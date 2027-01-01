// @vitest-environment jsdom
//
// Traces.savedViewsReach.test.tsx — v0.10.1524 (operatör, prod /traces ekranı,
// 2026-10-24: "Default p99 olsun; 'Saved: (henüz yok — Save current view…) +
// Save current view' satırı kalksın, gereksiz yer alıyor."). GERÇEK sayfa
// monte edilir (yalnız `@/lib/api` sahte; Traces.traceIdBox deseni).
// Ölçülenler:
//   1. ?rt'siz açılış (v0.10.2477'dan beri) avg: başlık "AVG", seçici avg'de,
//      şerit isteği `agg: 'avg'`; açık ?rt=p50 / p95 / p99 KAZANIR, URL'de kalır.
//   2. Ayrı "Saved:" satırı yok; kayıtlı görünümler tek "Saved ▾" düğmesinde
//      (Reset / CSV yanında; liste şablonu FAZ 4'ten beri üç görünümde de
//      filtre satırının sağ kümesinde, grafik başlığında değil). Liste, 1-9 kısayolu,
//      "＋ Save current view…" ve "● modified" ≤ 1 tık. Aggregated
//      görünümünde (grafik başlığı yok) aynı küme filtre şeridinde.
import '@/test/pageJsdom'; // statik sayfa import'undan ÖNCE (matchMedia modül kapsamında)
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ConfirmProvider } from '@/components/ui/ConfirmDialog';
import type { SavedView } from '@/lib/types';
// Sayfa modülü STATİK (v0.10.1707): test gövdesindeki dinamik import ilk
// testin 5 s bütçesinden ödeniyordu — tam paket yükünde zaman aşımı +
// sızan mount ile ardışık düşüş. Toplama aşamasının süre tavanı yok.
import Traces from './Traces';

const m = vi.hoisted(() => ({
  views: [] as SavedView[],
  batchAggs: [] as string[],
  batchLinePoints: [] as (number | undefined)[],
}));

// v0.10.2314 — Türkçe metin pinleri: arayüz dili 'tr'.
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/lib/api', () => {
  const traces = Array.from({ length: 2 }, (_, i) => ({
    traceId: String(i).padStart(32, '0'), serviceName: 'checkout', rootName: `GET /cart/${i}`,
    startTime: 1.7e18, durationMs: 12, spanCount: 4, hasError: false,
  }));
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    traces: () => Promise.resolve({ traces, hasMore: false }),
    tracesAggregate: () => Promise.resolve([]),
    attributeKeys: () => Promise.resolve([]),
    tracesCount: () => Promise.resolve({ value: 2, atLeast: false }),
    tracesExtras: () => Promise.resolve({ extras: {} }),
    spanMetricBatch: (body: unknown) => {
      const aggs = (body as { aggs: { name: string; agg: string }[] }).aggs;
      m.batchAggs.push(aggs.find(a => a.name === 'rt')?.agg ?? '');
      m.batchLinePoints.push((body as { linePoints?: number }).linePoints);
      return Promise.resolve({ series: { count: [], errors: [], rt: [] } });
    },
    savedViews: () => Promise.resolve(m.views),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
    operationNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/AuthProvider', () => ({
  useAuth: () => ({ user: { id: 'u1', username: 'op', role: 'viewer' }, loading: false }),
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let root: Root | null = null;
let host: HTMLDivElement | null = null;
const settle = (ms = 30) => act(async () => { await new Promise(r => setTimeout(r, ms)); });

async function mountTraces(url: string) {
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
  await settle();
}

const buttons = () => [...document.body.querySelectorAll('button')] as HTMLButtonElement[];
const savedBtn = () => buttons().find(b => b.getAttribute('aria-haspopup') === 'menu'
  // 2026-12-19 — düğme etiketi / ipucu katalogdan (TR "Kayıtlı", EN "Saved"; svb.saved / svb.savedTitle).
  && /Saved|Kayıtlı|✓|●/.test(b.textContent ?? '') && /saved view|kayıtlı görünüm/.test((b.title ?? '').toLowerCase()));
const menuItems = () => [...document.body.querySelectorAll('[role="menuitem"]')].map(e => e.textContent ?? '');
const statGroup = () => document.querySelector('[role="radiogroup"][aria-label="Yanıt süresi istatistiği"]');
const checkedStat = () => statGroup()?.querySelector('[role="radio"][aria-checked="true"]')?.textContent;
async function click(el: Element | undefined | null) {
  expect(el, 'tetikleyici bulunamadı').toBeTruthy();
  await act(async () => { (el as HTMLElement).click(); });
  await settle();
}

const view = (id: string, name: string, queryString: string): SavedView =>
  ({ id, name, page: 'traces', queryString, ownerId: 'u1', shared: false } as unknown as SavedView);

beforeEach(() => {
  m.views = []; m.batchAggs = []; m.batchLinePoints = [];
  try { localStorage.clear(); sessionStorage.clear(); } catch { /* özel pencere */ }
});
afterEach(() => {
  act(() => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
  document.body.innerHTML = '';
});

// v0.10.2477 (operatör: "Default p99 demiştik, average süre olsun default") —
// varsayılan p99 → avg; p99 seçilebilir ve eski ?rt=p99 linkleri aynen açılır.
describe('/traces — varsayılan yanıt-süresi istatistiği avg (v0.10.2477; önce p99 v0.10.1524)', () => {
  it('?rt yok → seçici avg, başlık "AVG", şerit isteği avg + ince çizgi bütçesi; URL\'ye rt yazılmaz', async () => {
    await mountTraces('/traces');
    expect(checkedStat()).toBe('avg');
    expect(document.body.textContent).not.toContain('P99 ort.');
    expect(document.body.textContent).not.toContain('medyan ort.');
    expect(m.batchAggs.length).toBeGreaterThan(0);
    expect(new Set(m.batchAggs)).toEqual(new Set(['avg']));
    // v0.10.2477 — çizgi kendi (ince) çözünürlüğünde: bütçe [120, 240].
    const lp = m.batchLinePoints.at(-1) ?? 0;
    expect(lp).toBeGreaterThanOrEqual(120);
    expect(lp).toBeLessThanOrEqual(240);
    expect(new URLSearchParams(window.location.search).has('rt')).toBe(false);
  });

  it('eski ?rt=p99 linki p99 açar ("P99 AVG", istek p99) ve URL\'de kalır', async () => {
    await mountTraces('/traces?rt=p99');
    expect(checkedStat()).toBe('p99');
    expect(document.body.textContent).toContain('P99 ort.');
    expect(m.batchAggs.at(-1)).toBe('p99');
    expect(new URLSearchParams(window.location.search).get('rt')).toBe('p99');
  });

  it('açık ?rt=p50 / ?rt=p95 varsayılanı yener ve URL\'de kalır', async () => {
    await mountTraces('/traces?rt=p50');
    expect(checkedStat()).toBe('p50');
    expect(document.body.textContent).toContain('medyan ort.');
    expect(m.batchAggs.at(-1)).toBe('p50');
    expect(new URLSearchParams(window.location.search).get('rt')).toBe('p50');
    act(() => { root?.unmount(); }); host?.remove(); m.batchAggs = [];
    await mountTraces('/traces?rt=p95');
    expect(checkedStat()).toBe('p95');
    expect(m.batchAggs.at(-1)).toBe('p95');
  });

  // v0.10.1524 düzeltmesinin pini: URL yazıcısının bağımlılığında stripStat
  // yoktu, seçim ?rt='ye ancak başka bir durum yazımıyla düşüyordu.
  it('p99 seçimi URL\'ye ?rt=p99 yazar (artık varsayılan değil); avg\'ye dönünce rt düşer', async () => {
    await mountTraces('/traces');
    const opt = (t: string) => [...statGroup()!.querySelectorAll('button')].find(b => b.textContent === t);
    await click(opt('p99'));
    expect(new URLSearchParams(window.location.search).get('rt')).toBe('p99');
    await click(opt('avg'));
    expect(new URLSearchParams(window.location.search).has('rt')).toBe(false);
  });
});

describe('/traces — kayıtlı görünümler tek "Saved ▾" menüsünde (v0.10.1524)', () => {
  it('ayrı "Saved:" satırı yok; Saved ▾ filtre satırının sağ kümesinde Reset / CSV yanında (liste şablonu FAZ 4)', async () => {
    await mountTraces('/traces');
    const txt = document.body.textContent ?? '';
    expect(txt).not.toContain('Kayıtlı:');
    // boş-durum cümlesi 0 tıkta görünmez (yalnız menünün içinde)
    expect(txt).not.toContain('(henüz yok');
    expect(buttons().some(b => b.textContent === '＋ Bu görünümü kaydet')).toBe(false);
    const sb = savedBtn();
    expect(sb).toBeTruthy();
    // Saved ▾ `saved` yuvasında; Reset ve CSV hemen ardından `actions` yuvasında, aynı sağ kümede
    const right = document.querySelector('.controls .pc-actions')!;
    expect(right.querySelector('[data-lp-slot="saved"]')!.contains(sb!)).toBe(true);
    const acts = right.querySelector('[data-lp-slot="actions"]')!;
    expect([...acts.querySelectorAll('button')].some(b => b.textContent === 'Sıfırla')).toBe(true);
    expect(acts.querySelector('a[href^="/api/traces/export.csv?"]')).not.toBeNull();
    // grafik başlığında artık yok
    expect(statGroup()!.parentElement!.contains(sb!)).toBe(false);
  });

  it('Save current view ≤ 1 tık: Saved ▾ → "＋ Save current view…" → ad kutusu', async () => {
    await mountTraces('/traces');
    await click(savedBtn());
    expect(document.body.textContent).toContain('(henüz yok');
    const save = [...document.body.querySelectorAll('[role="menuitem"]')]
      .find(e => (e.textContent ?? '').includes('Bu görünümü kaydet')) as HTMLElement | undefined;
    await click(save);
    expect(document.querySelector('input[aria-label="Kayıtlı görünüm adı"]')).not.toBeNull();
  });

  it('liste + 1-9 kısayolu + ● modified', async () => {
    m.views = [view('v1', 'Errors only', 'hasError=true'), view('v2', 'Checkout', 'service=checkout')];
    await mountTraces('/traces');
    await click(savedBtn());
    const items = menuItems();
    expect(items.some(t => t.includes('Checkout') && t.includes('1'))).toBe(true);
    expect(items.some(t => t.includes('Errors only') && t.includes('2'))).toBe(true);
    // menüyü kapat, "2" → Errors only uygulanır
    await act(async () => { document.body.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true })); });
    await settle();
    await act(async () => { document.body.dispatchEvent(new KeyboardEvent('keydown', { key: '2', bubbles: true })); });
    await settle();
    expect(new URLSearchParams(window.location.search).get('hasError')).toBe('true');
    // sayfa yazıcısı range'i ekler → fikstürün qs'i tam eşleşmez; düğme yine
    // uygulanan görünümü adıyla gösterir (✓ tam eşleşme ya da ● saptı).
    expect(savedBtn()!.textContent).toMatch(/[✓●] Errors only/);
  });

  it('URL uygulanan görünümden saptıysa düğme "● ad" der', async () => {
    m.views = [view('v1', 'Errors only', 'hasError=true')];
    sessionStorage.setItem('coremetry-active-view:traces', 'v1');
    await mountTraces('/traces?hasError=true&minMs=500');
    expect(savedBtn()!.textContent).toContain('● Errors only');
  });

  it('Aggregated görünümünde (grafik başlığı yok) Saved ▾ / Reset / CSV aynı sağ kümede', async () => {
    await mountTraces('/traces?view=aggregate');
    expect(statGroup()).toBeNull();
    expect(savedBtn()).toBeTruthy();
    expect(buttons().some(b => b.textContent === 'Sıfırla')).toBe(true);
    expect(document.querySelector('a[href^="/api/traces/export.csv?"]')).not.toBeNull();
    expect(document.body.textContent).not.toContain('Kayıtlı:');
  });
});
