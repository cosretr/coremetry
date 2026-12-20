// @vitest-environment jsdom
// /external/host — 2026-12-20 (dış hostun sağ çekmecesi tam sayfaya döndü).
// İşlev eşliği: çekmecenin her işlevi sayfada (başlık + görünen ad + ham
// host, kategori, Explore pivotu, üç trend serisi, çağıran servisler tablosu
// + servis entity bağlantısı, yollar) + RED karoları + entity kaydı. Eski
// `/external?host=` adresi buraya yönlenir. Sentetik adlar; viewer bağlamı
// (AuthProvider yok, rol kontrolü yok — sayfa yalnız okur).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { EntityDetailResponse, ExternalHost, ExternalHostDetail } from '@/lib/types';

const m = vi.hoisted(() => ({
  list: [] as unknown[],
  detail: null as unknown,
  entity: null as unknown,
  entityOn: true,
  tiles: [] as { label: string; unit?: string; n: number; role?: string }[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      external: async () => m.list,
      externalHost: async () => { if (!m.detail) throw new Error('500'); return m.detail; },
      entityClusters: async () => (m.entityOn ? { clusters: [] } : Promise.reject(new Error('404'))),
      entity: async () => { if (!m.entity) throw new Error('404 not found'); return m.entity; },
    },
  };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/pages/endpoints/MetricTile', () => ({
  MetricTile: ({ label, unit, series, role }: { label: string; unit?: string; role?: string; series: { points: unknown[] }[] }) => {
    m.tiles.push({ label, unit, role, n: series[0]?.points.length ?? 0 });
    return <div data-testid="tile">{label}</div>;
  },
}));

import ExternalHostDetailPage from '@/pages/ExternalHostDetail';
import ExternalPage from '@/pages/External';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const HOST = 'api.example.test';
const ROW: ExternalHost = {
  host: HOST, display: 'Example API', category: 'payments', callers: 2, callerNames: ['svc-orders', 'svc-pay'],
  calls: 1200, errors: 36, errorRate: 3, avgMs: 40, p99Ms: 420, topLabels: [],
};
const NOW_S = Math.floor(Date.now() / 1000 / 300) * 300;
const DETAIL: ExternalHostDetail = {
  host: HOST, display: 'Example API', category: 'payments',
  callers: [
    { service: 'svc-orders', calls: 900, errors: 9, errorRate: 1, avgMs: 35, p99Ms: 300, topLabels: ['GET /v1/charge'] },
    { service: 'svc-pay', calls: 300, errors: 27, errorRate: 9, avgMs: 55, p99Ms: 900, topLabels: [] },
  ],
  trend: [
    { bucket: NOW_S - 600, calls: 600, errors: 18, avgMs: 40, p99Ms: 400 },
    { bucket: NOW_S - 300, calls: 600, errors: 18, avgMs: 40, p99Ms: 440 },
  ],
  paths: [{ path: '/v1/charge/{id}', calls: 800, errors: 4, errorRate: 0.5, p99Ms: 200 }],
  pathsWindowS: 3600,
};
const ENT: EntityDetailResponse = {
  entity: { type: 'external', clusterId: '', id: `ext:${HOST}`, name: HOST, source: 'calls', validFrom: '2026-12-01T00:00:00Z', firstSeen: '2026-12-01T00:00:00Z', lastSeen: '2026-12-20T00:00:00Z' },
  parents: [], children: {}, lifetimes: [], atMatch: true,
} as unknown as EntityDetailResponse;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
let loc = '';
function Loc() { const l = useLocation(); loc = l.pathname + l.search; return null; }
const wait = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });

async function mount(url: string): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <Loc />
          <Routes>
            <Route path="/external" element={<ExternalPage />} />
            <Route path="/external/host" element={<ExternalHostDetailPage />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    );
  });
  await wait(); await wait(); await wait();
  return host;
}

beforeEach(() => { m.list = [ROW]; m.detail = DETAIL; m.entity = ENT; m.entityOn = true; m.tiles = []; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

const q = (h: HTMLElement, id: string) => h.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;

describe('/external/host — çekmece işlev eşliği', () => {
  it('başlık: görünen ad + ham host + kategori rozeti; Explore pivotu', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(h.querySelector('h1')!.textContent).toBe('External API');
    expect(q(h, 'ext-head')!.textContent).toContain('Example API');
    expect(h.textContent).toContain(HOST);
    expect(q(h, 'ext-category')!.textContent).toBe('payments');
    const explore = q(h, 'ext-explore-link') as HTMLAnchorElement;
    expect(decodeURIComponent(explore.getAttribute('href')!)).toBe(`/explore?dsl=peer.service = "${HOST}"&mode=advanced&result=traces`);
  });

  it('RED karoları liste satırının sayılarından', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const tiles = q(h, 'ext-tiles')!.textContent!;
    for (const s of ['Calls', '1,200', 'Errors', '36', 'Err rate', '3.00%', 'P99']) expect(tiles).toContain(s);
  });

  it('üç trend grafiği (çağrı/s, hata %, p99) sunucunun kovalarından', async () => {
    await mount(`/external/host?host=${HOST}&range=1h`);
    const last = m.tiles.slice(-3);
    expect(last.map(t => t.unit)).toEqual(['reqps', 'percent', 'ms']);
    expect(last.map(t => t.n)).toEqual([2, 2, 2]);
    expect(last[1].role).toBe('error');
  });

  it('çağıran servisler tablosu: başlık sayısı, sütunlar, servis entity bağlantısı (pencere taşır)', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const sec = q(h, 'ext-callers')!;
    expect(sec.textContent).toContain('Calling services (2)');
    const heads = Array.from(sec.querySelectorAll('th')).map(th => th.textContent ?? '');
    for (const c of ['Service', 'Calls', 'Err %', 'Avg ms', 'P99 ms']) expect(heads.some(x => x.includes(c))).toBe(true);
    const links = Array.from(sec.querySelectorAll('a')).map(a => a.getAttribute('href'));
    expect(links).toContain('/service?name=svc-orders&range=1h');
    expect(links).toContain('/service?name=svc-pay&range=1h');
    // Beyaz yüzey: tablo kart içinde.
    expect(sec.classList.contains('card')).toBe(true);
  });

  it('en çok çağrılan yollar bölümü', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(q(h, 'ext-paths')!.textContent).toContain('/v1/charge/{id}');
  });

  it('entity kaydı ext:<host>: canlı rozeti + kayıt sayfası bağlantısı', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const a = q(h, 'ext-entity-link') as HTMLAnchorElement;
    expect(a.getAttribute('href')).toBe(`/entity?id=ext%3A${HOST}`);
    expect(q(h, 'ext-head')!.textContent).toContain('live');
  });

  it('entity modeli kapalıysa kayıt bağlantısı yok, sayfa aynı', async () => {
    m.entityOn = false;
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(q(h, 'ext-entity-link')).toBeNull();
    expect(q(h, 'ext-callers')).not.toBeNull();
  });

  it('pencerede satır yoksa karolar yerine dürüst cümle; host yoksa boş durum', async () => {
    m.list = [];
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(q(h, 'ext-tiles')!.textContent).toContain('no calls in the selected window');
    act(() => root?.unmount()); host?.remove();
    const h2 = await mount('/external/host?range=1h');
    expect(h2.textContent).toContain('No host in this link');
  });

  it('detay okuması düşerse hata durumu tablonun içinde', async () => {
    m.detail = null;
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(h.textContent).toContain('Failed to load host detail');
    expect(q(h, 'ext-callers')).not.toBeNull();
  });
});

describe('/external — eski çekmece adresi ve satır bağlantısı', () => {
  it('/external?host= yeni sayfaya yönlenir (sorgu korunur)', async () => {
    const h = await mount(`/external?host=${HOST}&range=1h&env=prod`);
    expect(loc).toBe(`/external/host?host=${HOST}&range=1h&env=prod`);
    expect(q(h, 'ext-head')).not.toBeNull();
  });

  it('liste satırının birincil hücresi /external/host gerçek bağlantı', async () => {
    const h = await mount('/external?range=1h');
    const a = Array.from(h.querySelectorAll('a')).find(x => x.textContent?.includes('Example API'))!;
    expect(a.getAttribute('href')).toBe(`/external/host?host=${HOST}&range=1h`);
    expect(loc).toBe('/external?range=1h');
  });
});
