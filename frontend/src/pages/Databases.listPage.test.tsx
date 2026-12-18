// @vitest-environment jsdom
//
// Databases.listPage.test.tsx — liste şablonu FAZ 4 (Databases) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçiş sonrası aynen
// yeşil kalmalı. Çiviler: istek parametreleri (databases + slowQueries), URL
// yazımı (?dbsys / ?dbname / ?compare / ?q / ?msys, replace — geçmiş büyümez),
// Clear'ın kısmi sıfırlaması (q / msys korunur, K10), her kontrolün varlığı.
// Sahte olan yalnız ağ katmanı, Topbar ve SavedViewsBar (işaret çizer).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { DatabasesOverview } from '@/lib/types';

const m = vi.hoisted(() => ({
  overview: null as unknown,
  dbCalls: [] as unknown[][],
  stmtCalls: [] as unknown[],
  stmts: [] as unknown[],
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => {
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    databases: (...a: unknown[]) => { m.dbCalls.push(a); return Promise.resolve(m.overview); },
    databaseProblems: () => Promise.resolve({ subjects: {}, truncated: false }),
    slowQueries: (p: unknown) => { m.stmtCalls.push(p); return Promise.resolve(m.stmts); },
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve(null)) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/SavedViewsBar', () => ({
  SavedViewsBar: ({ page }: { page: string }) => <div data-testid="saved-views" data-page={page} />,
}));
vi.mock('@/lib/queries/dependencies', () => ({
  useDepTrends: () => ({ isPending: false, data: [] }),
  useDepDetail: () => ({ isPending: false, data: null }),
}));
vi.mock('@/features/dependencies/DetailDrawer', () => ({ DetailDrawer: () => null }));

import DatabasesPage from './Databases';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

const OVERVIEW: DatabasesOverview = {
  rows: [
    { system: 'oracle', instance: 'core-db', dbName: 'CORE', spanCount: 500, errorCount: 0, errorRate: 0,
      avgDurationMs: 4, p99DurationMs: 20, callers: ['svc-a'] },
    { system: 'postgresql', instance: 'pg-1', dbName: 'orders', spanCount: 300, errorCount: 0, errorRate: 0,
      avgDurationMs: 3, p99DurationMs: 10, callers: ['svc-b'] },
  ],
};

let host: HTMLElement | null = null;
let root: Root | null = null;
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url = '/databases'): Promise<HTMLElement> {
  window.history.replaceState(null, '', url);
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0 } } });
  act(() => {
    root = createRoot(host!);
    root.render(
      <QueryClientProvider client={qc}>
        <BrowserRouter><DatabasesPage /></BrowserRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait();
  return host!;
}

const qs = () => new URLSearchParams(window.location.search);
const byTitle = <T extends Element>(el: HTMLElement, title: string) => el.querySelector<T>(`[title="${title}"]`);
const sysSel = (el: HTMLElement) => byTitle<HTMLSelectElement>(el, "db.system'e göre filtrele")!;
const nameSel = (el: HTMLElement) => byTitle<HTMLSelectElement>(el, "db.name'e göre filtrele")!;
const buttons = (el: HTMLElement, text: string) =>
  Array.from(el.querySelectorAll('button')).filter(b => b.textContent?.trim() === text);
async function pick(sel: HTMLSelectElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')!.set!;
  await act(async () => { set.call(sel, v); sel.dispatchEvent(new Event('change', { bubbles: true })); });
  await wait();
}
async function type(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
  await wait();
}
// Kıyas: bugün onay kutusu, şablonda görünüm anahtarı (aria-pressed) — ikisi de aynı işi görür.
function compareCtl(el: HTMLElement): { on: () => boolean; click: () => Promise<void> } {
  const host = Array.from(el.querySelectorAll('label, button'))
    .find(e => e.textContent?.trim() === 'Compare vs prior') as HTMLElement | undefined;
  expect(host, 'Compare vs prior kontrolü').toBeTruthy();
  const box = host!.querySelector<HTMLInputElement>('input[type="checkbox"]');
  return {
    on: () => (box ? box.checked : host!.getAttribute('aria-pressed') === 'true'),
    click: async () => { await act(async () => { (box ?? host!).click(); }); await wait(); },
  };
}

beforeEach(() => {
  m.overview = OVERVIEW; m.dbCalls = []; m.stmtCalls = []; m.stmts = [];
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
  window.history.replaceState(null, '', '/');
});

describe('/databases — kontroller (liste şablonu FAZ 4 öncesi envanter)', () => {
  it('üst satır, kayıtlı görünüm, kıyas, katalog bağlantısı ve şerit kontrolleri var', async () => {
    const el = await mount();
    expect(sysSel(el).value).toBe('');
    expect(Array.from(sysSel(el).options).map(o => o.textContent)).toEqual(['All types', 'oracle', 'postgresql']);
    expect(Array.from(nameSel(el).options).map(o => o.textContent)).toEqual(['All db names', 'CORE', 'orders']);
    expect(buttons(el, 'Clear')).toHaveLength(0); // süzgeç yokken Clear yok
    expect(compareCtl(el).on()).toBe(false);
    const all = Array.from(el.querySelectorAll('a')).find(a => a.getAttribute('href') === '/databases/slow-queries');
    expect(all?.textContent).toContain('All statements');
    const saved = el.querySelectorAll('[data-testid="saved-views"]');
    expect(saved).toHaveLength(1);
    expect(saved[0].getAttribute('data-page')).toBe('databases');
    // DependenciesTable şeridi (K6: arama birleşmez, ?q / ?msys).
    expect(el.querySelector('input[placeholder="Search system / instance / caller…"]')).toBeTruthy();
    expect(el.textContent).toContain('2 of 2');
    expect(el.textContent).toContain('Called from services (2)');
    expect(el.textContent).toContain('DB receiver instances (0)');
    expect(el.textContent).toContain('En pahalı ifadeler');
  });
});

describe('/databases — istekler', () => {
  it('varsayılan: kıyas yok, env yok; ifadeler limit 10', async () => {
    await mount();
    const last = m.dbCalls.at(-1)!;
    expect(last[2]).toBeUndefined();
    expect(last[3]).toBeUndefined();
    expect(m.stmtCalls.at(-1)).toMatchObject({ db_system: undefined, db_name: undefined, limit: 10 });
  });
  it('URL süzgeçleri istekte: compare=prior, dbsys / dbname ifadelere, env', async () => {
    await mount('/databases?compare=prior&dbsys=oracle&dbname=CORE&env=uat');
    const last = m.dbCalls.at(-1)!;
    expect(last[2]).toBe('prior');
    expect(last[3]).toBe('uat');
    expect(m.stmtCalls.at(-1)).toMatchObject({ db_system: 'oracle', db_name: 'CORE', limit: 10 });
  });
});

describe('/databases — URL yazımı (replace)', () => {
  it('dbsys seçimi ?dbsys yazar ve ?dbname siler; dbname ?dbname yazar', async () => {
    const el = await mount('/databases?dbname=CORE');
    const len = window.history.length;
    await pick(sysSel(el), 'postgresql');
    expect(qs().get('dbsys')).toBe('postgresql');
    expect(qs().has('dbname')).toBe(false);
    await pick(nameSel(el), 'orders');
    expect(qs().get('dbname')).toBe('orders');
    await pick(sysSel(el), '');
    expect(qs().has('dbsys')).toBe(false);
    expect(window.history.length).toBe(len);
  });
  it('kıyas ?compare=prior yazar / siler', async () => {
    const el = await mount();
    await compareCtl(el).click();
    expect(qs().get('compare')).toBe('prior');
    expect(compareCtl(el).on()).toBe(true);
    expect(m.dbCalls.at(-1)![2]).toBe('prior');
    await compareCtl(el).click();
    expect(qs().has('compare')).toBe(false);
  });
  it('şerit araması ?q, sistem seçimi ?msys yazar', async () => {
    const el = await mount();
    await type(el.querySelector<HTMLInputElement>('input[placeholder="Search system / instance / caller…"]')!, 'core');
    expect(qs().get('q')).toBe('core');
    const strip = Array.from(el.querySelectorAll('select')).find(s => s.options[0]?.textContent === 'All (2)')!;
    await pick(strip, 'oracle');
    expect(qs().get('msys')).toBe('oracle');
  });
});

describe('/databases — Clear (K10: kısmi sıfırlama aynen)', () => {
  it('dbsys / dbname / dbinst / dbcaller silinir; q, msys, compare korunur', async () => {
    const el = await mount('/databases?dbsys=oracle&dbname=CORE&dbinst=core-db&dbcaller=svc-a&q=co&msys=oracle&compare=prior');
    const clear = buttons(el, 'Clear');
    expect(clear).toHaveLength(1);
    await act(async () => { clear[0].click(); });
    await wait();
    const p = qs();
    for (const k of ['dbsys', 'dbname', 'dbinst', 'dbcaller']) expect(p.has(k), k).toBe(false);
    expect(p.get('q')).toBe('co');
    expect(p.get('msys')).toBe('oracle');
    expect(p.get('compare')).toBe('prior');
    expect(buttons(el, 'Clear')).toHaveLength(0);
  });
  it('yalnız huni süzgeci (dbinst) etkinken de Clear görünür', async () => {
    const el = await mount('/databases?dbinst=core-db');
    expect(buttons(el, 'Clear')).toHaveLength(1);
  });
});

// 2026-12-18 (Databases tur 1, D1/D5) — ifade kartı süzgeçleri.
describe('/databases — ifade kartı süzgeçleri (D1)', () => {
  it('?dbcaller ifade isteğine service olarak gider; süzgeç yokken service yok', async () => {
    await mount();
    expect(m.stmtCalls.at(-1)).toMatchObject({ service: undefined });
    await mount('/databases?dbcaller=svc-a');
    expect(m.stmtCalls.at(-1)).toMatchObject({ service: 'svc-a', limit: 10 });
  });
  it('instance / env seçiliyken kart başlığı uygulanmadığını söyler; yokken söylemez', async () => {
    let el = await mount('/databases?dbcaller=svc-a');
    expect(el.querySelector('[data-testid="stmt-unapplied"]')).toBeNull();
    act(() => root!.unmount()); host?.remove(); root = null;
    el = await mount('/databases?dbinst=core-db&env=uat');
    expect(el.querySelector('[data-testid="stmt-unapplied"]')!.textContent)
      .toBe('· instance / environment filter not applied to this list');
    act(() => root!.unmount()); host?.remove(); root = null;
    el = await mount('/databases?env=uat');
    expect(el.querySelector('[data-testid="stmt-unapplied"]')!.textContent)
      .toBe('· environment filter not applied to this list');
  });
  it('ifade süreleri lib/format ile', async () => {
    m.stmts = [{ statement: 'SELECT ?', service: 'svc-a', count: 3, p95Ms: 2.5, totalMs: 1500, stmtHash: 'abc123',
      dbSystem: 'oracle', dbName: 'CORE', dbNameCount: 1 }];
    const el = await mount();
    const tr = Array.from(el.querySelectorAll('tbody tr')).find(x => x.textContent?.includes('SELECT ?'))!;
    expect(tr.textContent).toContain('2.5 ms');
    expect(tr.textContent).toContain('1.5 s');
  });
});

