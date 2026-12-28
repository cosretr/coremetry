// @vitest-environment jsdom
// /now — "Şu an" sayfası: liste, açılan satır, süzgeç, sakin ve eksik hâller; menüdeki
// yeri ve açılış rotasının Servisler kalması. Adlar uydurma.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { NowPage } from '@/lib/types';

const m = vi.hoisted(() => ({ page: null as unknown, windows: [] as string[], blast: [] as string[] }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return { ...mod, api: { ...(mod.api as Record<string, unknown>),
    now: async (w: string) => { m.windows.push(w); if (!m.page) throw new Error('503'); return m.page; },
    serviceBlastRadius: async (s: string) => { m.blast.push(s); return { service: s, totalCallers: 1, callers: [{ service: 'cart-web' }] }; },
  } };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/components/ai/useCopilotEnabled', () => ({ useCopilotEnabled: () => true, useCopilotConfig: () => null }));

import Now from './Now';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const MIN = 60 * 1e9;
const T0 = 1_770_000_000 * 1e9;
const points = Array.from({ length: 12 }, (_, i) => ({ t: T0 + i * 5 * MIN, rate: 10, err: i > 6 ? 0.2 : 0.001, p99: 300 }));
const PAGE: NowPage = {
  window: '1h', fromNs: T0, toNs: T0 + 60 * MIN, slotSec: 300, total: 3, partial: [],
  rows: [
    { service: 'checkout', state: 'problem', signal: 'err', team: 'ekip-a', sinceNs: T0 + 38 * MIN, points,
      problems: [{ id: 'p-1', title: 'Hata oranı', headline: 'checkout: istekler başarısız', startedAt: T0 + 38 * MIN }],
      err: { before: 0.001, now: 0.2 }, p99: { before: 300, now: 310 }, rate: { before: 10, now: 10 },
      release: { workload: 'checkout', namespace: 'shop', version: 'v3.8.0', startedAt: T0 + 32 * MIN }, releases: [T0 + 32 * MIN] },
    { service: 'db:oracle@ORDERS', subjectKind: 'db', state: 'problem', sinceNs: T0 + 50 * MIN, problems: [{ id: 'p-2', title: 'Bağlantı', startedAt: T0 + 50 * MIN }] },
    { service: 'stock', state: 'lost', signal: 'rate', team: 'ekip-b', sinceNs: T0, sinceEdge: true, points, rate: { before: 48, now: 0.3 } },
  ],
  recovered: [{ service: 'coupon', state: 'worse', signal: 'p99', sinceNs: T0 + 5 * MIN, endedNs: T0 + 20 * MIN }],
  trafficUp: [{ service: 'cart-web', before: 100, now: 160 }],
  errors: [{ fingerprint: 'fp-1', type: 'PoolTimeout', service: 'checkout', firstSeen: T0 + 38 * MIN, lastSeen: T0 + 59 * MIN, occurrences: 412 }], errorsTotal: 1,
  releasesOn: true, releasesTotal: 1,
  releases: [{ service: 'checkout', workload: 'checkout', namespace: 'shop', version: 'v3.8.0', startedAt: T0 + 32 * MIN, brokeService: 'checkout', brokeAt: T0 + 38 * MIN }],
};

let host: HTMLDivElement, root: Root, loc = '';
function Loc() { const l = useLocation(); loc = l.pathname + l.search; return null; }
async function mount(url = '/now') {
  await act(async () => {
    root.render(
      <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
        <MemoryRouter initialEntries={[url]} useTransitions={false}><Loc /><Now /></MemoryRouter>
      </QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
}
// Tık ile bekleme ayrı act'lerde: açılan satırın okuması ancak ilk act bitince başlar.
const click = async (el: Element) => {
  await act(async () => { (el as HTMLElement).click(); });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
};
const brokenRows = () => [...host.querySelectorAll<HTMLElement>('[data-table-id="now-broken"] tbody tr[role="button"], table[aria-label="Şimdi bozuk"] tbody tr[role="button"]')];

beforeEach(() => {
  localStorage.clear(); m.page = PAGE; m.windows = []; m.blast = [];
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });

describe('/now', () => {
  it('bozuklar tek listede; ne olduğu, ne zamandır ve sonraki yayın yazar', async () => {
    await mount();
    expect(m.windows).toEqual(['1h']);
    const text = host.textContent!;
    expect(text).toContain('3 yerde sorun var.');
    expect(brokenRows()).toHaveLength(3);
    expect(brokenRows()[0].textContent).toContain('istekler başarısız');
    expect(brokenRows()[0].textContent).toContain('22 dk');
    expect(brokenRows()[2].textContent).toContain('en az 1 sa');
    for (const s of ['PoolTimeout', '412', 'v3.8.0', '6 dk sonra bozuldu', 'Düzelenler (1)', 'Yalnız trafiği artanlar (1)']) expect(text).toContain(s);
    expect(host.querySelector('a[href="/inbox?status=chronic"]')).not.toBeNull();
    // Satır açılmadan çağıran servisler okunmaz.
    expect(m.blast).toEqual([]);
  });

  it('satır açılınca öncesindeki yayın, etkilenenler ve bağlantılar gelir', async () => {
    await mount();
    await click(brokenRows()[0]);
    expect(new URLSearchParams(loc.split('?')[1]).get('open')).toBe('|checkout');
    expect(m.blast).toEqual(['checkout']);
    const d = host.querySelector('td.row-detail')!;
    expect(d.textContent).toContain('Başlamadan 6 dk önce v3.8.0 yayınlandı.');
    expect(d.textContent).toContain('cart-web');
    const hrefs = [...d.querySelectorAll('a')].map(a => a.getAttribute('href')!);
    expect(hrefs.some(h => h.startsWith('/problems?problem=p-1'))).toBe(true);
    expect(hrefs.some(h => h.startsWith('/traces?') && h.includes('hasError=true') && h.includes('range=custom'))).toBe(true);
    expect(hrefs.some(h => h.startsWith('/logs?service=checkout') && h.includes('range=custom'))).toBe(true);
    expect(d.querySelectorAll('figure')).toHaveLength(3);
  });

  it('veritabanı satırında servis bağlantısı ve çağıran okuması yok', async () => {
    await mount('/now?open=db%7Cdb%3Aoracle%40ORDERS');
    const d = host.querySelector('td.row-detail')!;
    expect(m.blast).toEqual([]);
    expect([...d.querySelectorAll('a')].every(a => !a.getAttribute('href')!.startsWith('/service?'))).toBe(true);
  });

  it('ekip süzgeci listeyi daraltır; pencere adrese yazılır', async () => {
    await mount('/now?team=ekip-b&w=8h');
    expect(m.windows).toEqual(['8h']);
    expect(brokenRows()).toHaveLength(1);
    expect(brokenRows()[0].textContent).toContain('stock');
    expect(host.textContent).toContain('1 yerde sorun var.');
  });

  it('sakin hâl', async () => {
    m.page = { ...PAGE, rows: [], total: 0, recovered: [], trafficUp: [], errors: [], errorsTotal: 0, releases: [], releasesTotal: 0 };
    await mount();
    expect(host.textContent).toContain('Şu an bozuk servis yok.');
    expect(host.textContent).toContain('Bu aralıkta yayın yok.');
  });

  it('kıyas okunamadıysa "bozuk servis yok" denmez', async () => {
    m.page = { ...PAGE, rows: [], total: 0, partial: ['changes'] };
    await mount();
    expect(host.textContent).not.toContain('Şu an bozuk servis yok.');
    expect(host.querySelector('[role="alert"]')?.textContent).toContain('liste eksik olabilir');
  });

  it('istek düşerse hata ve yeniden deneme', async () => {
    m.page = null;
    await mount();
    expect(host.textContent).toContain('Sayfa yüklenemedi');
    expect([...host.querySelectorAll('button')].some(b => b.textContent === 'Yeniden dene')).toBe(true);
  });

  it('telefonda servis sütunu kalır; süre açılan satırda', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width: 640px'), media: q, addEventListener() {}, removeEventListener() {} }));
    try {
      await mount();
      const heads = [...host.querySelectorAll('table[aria-label="Şimdi bozuk"] thead th')].map(h => h.textContent?.trim());
      expect(heads).toHaveLength(3);
      expect(heads.join(' ')).toMatch(/Durum.*Servis.*Ne oluyor/);
      expect(host.querySelector('.pc-more')).not.toBeNull();
      await click(brokenRows()[0]);
      expect(host.textContent).toContain('Ne zamandır');
      // Ekip bilgisi yoksa "Filtreler" boş panel açmaz: düğme hiç yok.
      m.page = { ...PAGE, rows: PAGE.rows.map(r => ({ ...r, team: undefined })) };
      act(() => root.unmount()); root = createRoot(host);
      await mount();
      expect(host.querySelector('.pc-more')).toBeNull();
    } finally { vi.unstubAllGlobals(); (globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver; }
  });

  it('menünün en üstünde; açılış rotası Servisler', () => {
    const read = (p: string) => readFileSync(join(__dirname, '..', p), 'utf8');
    const nav = read('components/Sidebar.tsx').split('const NAV_GROUPS')[1];
    expect(nav.match(/href: '([^']+)'/)![1]).toBe('/now');
    const app = read('App.tsx');
    expect(app).toMatch(/<Route path="\/"\s+element=\{<HomeRedirect \/>\} \/>/);
    expect(app.split('function HomeRedirect')[1].slice(0, 400)).toContain('/services');
  });
});
