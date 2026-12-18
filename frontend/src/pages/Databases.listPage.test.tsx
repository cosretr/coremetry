// @vitest-environment jsdom
//
// Databases.listPage.test.tsx — liste şablonu FAZ 4 (Databases) davranış pini.
// Şablona geçişten ÖNCE bugünkü sayfada yazıldı ve geçti; geçiş sonrası aynen
// yeşil kalmalı. Çiviler: istek parametreleri (databases + slowQueries), URL
// yazımı (?dbsys / ?dbname / ?compare / ?q / ?msys, replace — geçmiş büyümez),
// Clear (tur 2: q dahil tüm süzgeçler; compare korunur), her kontrolün varlığı.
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
  useDepTrends: () => ({ isPending: false, data: { list: [], capped: false } }),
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
const buttons = (el: HTMLElement, text: string) =>
  Array.from(el.querySelectorAll('button')).filter(b => b.textContent?.trim() === text);
async function type(input: HTMLInputElement, v: string) {
  const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => { set.call(input, v); input.dispatchEvent(new Event('input', { bubbles: true })); });
  await wait();
}
// 2026-12-18 (tur 2, madde 3) — System / Database süzgeci yalnız başlık hunisinde.
const funnel = (el: HTMLElement, col: string) =>
  el.querySelector<HTMLButtonElement>(`button[data-tcf-btn][aria-label$=" ${col}"]`);
async function pickFunnel(el: HTMLElement, col: string, v: string) {
  await act(async () => { funnel(el, col)!.click(); });
  await wait();
  const radio = Array.from(document.querySelectorAll<HTMLInputElement>('input[type="radio"]'))
    .find(r => r.closest('label')?.getAttribute('title') === v);
  expect(radio, `${col} hunisinde ${v}`).toBeTruthy();
  await act(async () => { radio!.click(); });
  await wait();
}
const searchBox = (el: HTMLElement) => el.querySelector<HTMLInputElement>('input[type="search"][aria-label="Search system / instance / database / caller…"]');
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

// 2026-12-18 (Databases tur 2, madde 3) — HER SÜZGEÇ TEK DENETİM. Kalkan
// kopyalar: şeritteki "All types" (?dbsys) ve "All db names" (?dbname)
// seçicileri, tablonun kendi şeridi (System ?msys + arama ?q + "N of M").
// İşlev yeri: System / Database / Instance / Top callers hunileri, arama
// ListPage arama yuvasında (?q), eski ?msys bağlantısı ?dbsys'e çevrilir.
describe('/databases — kontroller (tur 2 envanteri)', () => {
  it('tek arama kutusu, huniler, kayıtlı görünüm, kıyas, katalog; kopya seçiciler yok', async () => {
    const el = await mount();
    expect(searchBox(el)).toBeTruthy();
    expect(el.querySelectorAll('input[type="search"]')).toHaveLength(1);
    for (const col of ['System', 'Database', 'Instance', 'Top callers']) expect(funnel(el, col), col).toBeTruthy();
    // Kopyalar gitti: ne sayfa seçicileri ne tablo şeridi.
    expect(el.querySelector('select')).toBeNull();
    expect(el.querySelector('input[placeholder="Search system / instance / caller…"]')).toBeNull();
    expect(el.textContent).not.toContain('2 of 2');
    expect(buttons(el, 'Clear')).toHaveLength(0); // süzgeç yokken Clear yok
    expect(compareCtl(el).on()).toBe(false);
    const all = Array.from(el.querySelectorAll('a')).find(a => a.getAttribute('href') === '/databases/slow-queries');
    expect(all?.textContent).toContain('All statements');
    const saved = el.querySelectorAll('[data-testid="saved-views"]');
    expect(saved).toHaveLength(1);
    expect(saved[0].getAttribute('data-page')).toBe('databases');
    expect(el.textContent).toContain('Called from services (2)');
    // 2026-12-18 — receiver satırı yokken panel hiç çizilmez.
    expect(el.textContent).not.toContain('DB receiver instances');
    expect(el.textContent).toContain('Top statements');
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
  it('System hunisi ?dbsys yazar ve ?dbname siler; Database hunisi ?dbname yazar', async () => {
    const el = await mount('/databases?dbname=CORE');
    const len = window.history.length;
    await pickFunnel(el, 'System', 'postgresql');
    expect(qs().get('dbsys')).toBe('postgresql');
    expect(qs().has('dbname')).toBe(false);
    await pickFunnel(el, 'Database', 'orders');
    expect(qs().get('dbname')).toBe('orders');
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
  it('arama kutusu ?q yazar ve iki tabloyu da süzer (sayaç X / N)', async () => {
    const el = await mount();
    await type(searchBox(el)!, 'core');
    expect(qs().get('q')).toBe('core');
    expect(el.textContent).toContain('Called from services (1 / 2)');
  });
  it('eski ?msys bağlantısı ?dbsys süzgecine çevrilir (link süzmeye devam eder)', async () => {
    const el = await mount('/databases?msys=oracle');
    expect(qs().has('msys')).toBe(false);
    expect(qs().get('dbsys')).toBe('oracle');
    expect(el.textContent).toContain('core-db');
    expect(el.textContent).not.toContain('pg-1');
  });
  it('?msys ile ?dbsys birlikteyse ?dbsys kazanır', async () => {
    await mount('/databases?msys=oracle&dbsys=postgresql');
    expect(qs().has('msys')).toBe(false);
    expect(qs().get('dbsys')).toBe('postgresql');
  });
});

describe('/databases — Clear (tur 2: tüm süzgeçler, kıyas korunur)', () => {
  it('dbsys / dbname / dbinst / dbcaller / q silinir; compare korunur', async () => {
    const el = await mount('/databases?dbsys=oracle&dbname=CORE&dbinst=core-db&dbcaller=svc-a&q=co&compare=prior');
    const clear = buttons(el, 'Clear');
    expect(clear).toHaveLength(1);
    await act(async () => { clear[0].click(); });
    await wait();
    const p = qs();
    for (const k of ['dbsys', 'dbname', 'dbinst', 'dbcaller', 'q', 'msys']) expect(p.has(k), k).toBe(false);
    expect(p.get('compare')).toBe('prior');
    expect(buttons(el, 'Clear')).toHaveLength(0);
  });
  it('yalnız huni süzgeci (dbinst) ya da yalnız arama etkinken de Clear görünür', async () => {
    let el = await mount('/databases?dbinst=core-db');
    expect(buttons(el, 'Clear')).toHaveLength(1);
    act(() => root!.unmount()); host?.remove(); root = null;
    el = await mount('/databases?q=core');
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


// 2026-12-18 (Databases tur 2, madde 2 + 7) — receiver paneli ve açıklama cümleleri.
describe('/databases — receiver paneli (madde 2)', () => {
  const recv = { system: 'oracle', instance: 'orders-db-2', dbName: '', spanCount: 0, errorCount: 0, errorRate: 0,
    avgDurationMs: 0, p99DurationMs: 0, callers: [], source: 'receiver' as const };
  const tables = (el: HTMLElement) => el.querySelectorAll('table');
  // 2026-12-18 (operatör: "Receiver paneli veri yokken açılmasın").
  it('boş panel HİÇ çizilmez: başlık, tablo, sebep, HelpTip yok', async () => {
    const el = await mount();
    expect(tables(el)).toHaveLength(2); // span tablosu + ifade tablosu
    expect(el.textContent).not.toContain('DB receiver instances');
    expect(el.querySelector('button[aria-label^="No receiver-discovered instances"]')).toBeNull();
    expect(el.querySelector('[data-testid="db-recv-failed"]')).toBeNull();
  });
  it('receiver okuması DÜŞTÜYSE tek kısa "kullanılamıyor" satırı (yokluk değil)', async () => {
    m.overview = { rows: [...OVERVIEW.rows], receiversFailed: true };
    const el = await mount();
    expect(tables(el)).toHaveLength(2);
    expect(el.querySelectorAll('[data-testid="db-recv-failed"]')).toHaveLength(1);
    expect(el.textContent).toContain('DB receiver instances unavailable');
  });
  it('dolu panel: dar kolon kümesi (System · Instance · Problems)', async () => {
    m.overview = { rows: [...OVERVIEW.rows, recv] };
    const el = await mount();
    expect(tables(el)).toHaveLength(3);
    const recvHeads = Array.from(tables(el)[1].querySelectorAll('thead th'))
      .map(th => th.textContent?.replace(/[↕↑↓▲▼⋯]/g, '').trim()).filter(Boolean);
    expect(recvHeads).toEqual(['System', 'Instance', 'Problems']);
  });
  it('db.name süzgeci receiver satırı bırakmaz → panel HİÇ çizilmez', async () => {
    m.overview = { rows: [...OVERVIEW.rows, recv] };
    const el = await mount('/databases?dbname=CORE');
    expect(el.textContent).not.toContain('DB receiver instances');
    expect(el.querySelector('button[aria-label*="receiver rows carry no db.name"]')).toBeNull();
  });
  it('System süzgeci receiver satırlarını eleyince panel HİÇ çizilmez', async () => {
    m.overview = { rows: [...OVERVIEW.rows, recv] };
    const el = await mount('/databases?dbsys=postgresql');
    expect(el.textContent).not.toContain('DB receiver instances');
  });
});

describe('/databases — açıklama cümleleri HelpTip\'te (madde 7)', () => {
  it('bölüm başlıkları kısa; açıklama başlık altında paragraf değil', async () => {
    const el = await mount();
    expect(el.textContent).not.toContain('Derived from spans with a populated');
    expect(el.querySelector('button[aria-label^="Derived from spans with a populated"]')).not.toBeNull();
    expect(el.querySelector('button[aria-label^="By total time"]')).not.toBeNull();
  });
  it('env seçiliyken Trend başlığı "tüm ortamlar" der (madde 6)', async () => {
    const el = await mount('/databases?env=uat');
    expect(el.textContent).toContain('Trend · all environments');
  });
});

// 2026-12-19 tasarım turu — D2: bölüm başlığı, kıyas ve "Columns ▾" TEK satırda (tablo üstü ikinci satır
// yok); D5: "Top statements" Calls ortak sayı biçimiyle, DB hücresi başlığı gibi sola yaslı.
describe('/databases — tasarım turu (D2 / D5)', () => {
  it('D2: başlık + Compare vs prior + Columns aynı satırda; ListPage tablo üstü satırı yok', async () => {
    const el = await mount();
    const compare = buttons(el, 'Compare vs prior')[0];
    expect(compare).toBeTruthy();
    const row = compare.closest('.dep-cols-row')!;
    expect(row).not.toBeNull();
    expect(row.querySelector('.dep-sec-head')?.textContent).toContain('Called from services (2)');
    expect(row.querySelector('button[aria-haspopup="menu"]')).not.toBeNull();
    expect(el.querySelector('[data-lp-zone="tableTop"]')).toBeNull();
  });
  it('D2: tablo çizilemezse (boş / düşen okuma) Compare eski yerinde kalır ve kapatılabilir', async () => {
    m.overview = null;
    const el = await mount('/databases?compare=prior');
    const compare = buttons(el, 'Compare vs prior');
    expect(compare).toHaveLength(1);
    expect(compare[0].closest('[data-lp-zone="tableTop"]')).not.toBeNull();
    expect(compare[0].getAttribute('aria-pressed')).toBe('true');
    await act(async () => { compare[0].click(); });
    await wait();
    expect(qs().get('compare')).toBeNull();
  });
  it('D5: Calls "4.2K" (ham "4200" değil), DB hücresi sola yaslı', async () => {
    m.stmts = [{ statement: 'SELECT ?', service: 'svc-a', count: 4200, p95Ms: 2.5, totalMs: 1500, stmtHash: 'abc123',
      dbSystem: 'oracle', dbName: 'CORE', dbNameCount: 1 }];
    const el = await mount();
    const tr = Array.from(el.querySelectorAll('tbody tr')).find(x => x.textContent?.includes('SELECT ?'))!;
    expect(tr.textContent).not.toContain('4200');
    expect(tr.textContent).toContain('4.2K');
    const dbCell = Array.from(tr.querySelectorAll('td')).at(-1)!;
    expect(dbCell.textContent).toBe('CORE');
    expect(dbCell.className).not.toContain('num');
  });
});
