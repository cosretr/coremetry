// @vitest-environment jsdom
// /external/host — 2026-12-20 (dış hostun sağ çekmecesi tam sayfaya döndü).
// İşlev eşliği: çekmecenin her işlevi sayfada (başlık + görünen ad + ham
// host, kategori, Explore pivotu, üç trend serisi, çağıran servisler tablosu
// + servis entity bağlantısı, yollar) + RED karoları + entity kaydı. Eski
// `/external?host=` adresi buraya yönlenir. Sentetik adlar; viewer bağlamı
// (AuthProvider yok, rol kontrolü yok — sayfa yalnız okur).
//
// v0.10.2671 (External audit Dilim 4) — karolar sunucu summary'sinden
// (p50/p95/p99), grafik kovası sunucunun bucketSec'i, yol tablosu sunucu
// sayfalı (/api/external/host/paths: ?path= odak, ?method= süzgeç), örnek /
// hatalı trace + Explore (peer.service + server.address), liste zarfı,
// ortam / kapsam taşıma ve kaynak dürüstlüğü şeritleri.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { EntityDetailResponse, ExternalHost, ExternalHostDetail, ExternalHostsPage, ExternalPathsPage } from '@/lib/types';

const m = vi.hoisted(() => ({
  list: null as unknown,
  detail: null as unknown,
  paths: null as unknown,
  calls: { list: [] as unknown[], host: [] as unknown[], paths: [] as Record<string, unknown>[] },
  entity: null as unknown,
  entityOn: true,
  tiles: [] as { label: string; unit?: string; n: number; k?: number; role?: string; bridge?: number }[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      external: async (p: unknown) => { m.calls.list.push(p); return m.list; },
      externalHost: async (...a: unknown[]) => { m.calls.host.push(a); if (!m.detail) throw new Error('500'); return m.detail; },
      externalHostPaths: async (p: Record<string, unknown>) => {
        m.calls.paths.push(p);
        if (!m.paths) throw new Error('500');
        const pg = m.paths as ExternalPathsPage;
        return p.path !== undefined ? { ...pg, focus: { path: String(p.path), points: DETAIL.trend } } : pg;
      },
      entityClusters: async () => (m.entityOn ? { clusters: [] } : Promise.reject(new Error('404'))),
      entity: async () => { if (!m.entity) throw new Error('404 not found'); return m.entity; },
    },
  };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/Topbar', () => ({ Topbar: ({ title }: { title: string }) => <h1>{title}</h1> }));
vi.mock('@/pages/endpoints/MetricTile', () => ({
  MetricTile: ({ label, unit, series, role, bridgeNullRuns, chartPicker }: { chartPicker?: React.ReactNode; label: string; unit?: string; role?: string; bridgeNullRuns?: number; series: { points: { value: number }[] }[] }) => {
    // n = DEĞERLİ nokta (v0.10.2673: hata % / gecikme ızgarada, boş kova NaN).
    m.tiles.push({ label, unit, role, n: series[0]?.points.filter(p => Number.isFinite(p.value)).length ?? 0, k: series.length, bridge: bridgeNullRuns });
    return <div data-testid="tile">{label}{chartPicker}</div>;
  },
}));

import ExternalHostDetailPage from '@/pages/ExternalHostDetail';
import ExternalPage from '@/pages/External';
import { fitFloor } from '@/lib/dataTable';
import { callerCols } from './external/callerCols';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const HOST = 'api.example.test';
const ROW: ExternalHost = {
  host: HOST, display: 'Example API', category: 'payments', callers: 2, callerNames: ['svc-orders', 'svc-pay'],
  calls: 1200, errors: 36, errorRate: 3, avgMs: 40, p50Ms: 30, p95Ms: 200, p99Ms: 420, topLabels: [],
  spark: [{ t: 0, calls: 1, errors: 0 }],
};
const LIST: ExternalHostsPage = { hosts: [ROW], source: 'outbound_summary_1m', bucketSec: 60, sparkStepSec: 120, scope: 'external' };
const PATHS: ExternalPathsPage = {
  host: HOST, source: 'outbound_summary_1m', bucketSec: 60, windowS: 3600, scope: 'external',
  sort: 'calls', order: 'desc', limit: 50, offset: 0, total: 1, methodOptions: ['GET', 'POST', 'PUT'],
  rows: [{ path: '/v1/charge/{id}', methods: ['GET', 'POST'], calls: 800, errors: 4, errorRate: 0.5, p99Ms: 200 }],
};
const NOW_S = Math.floor(Date.now() / 1000 / 300) * 300;
const DETAIL: ExternalHostDetail = {
  host: HOST, display: 'Example API', category: 'payments',
  callers: [
    { service: 'svc-orders', calls: 900, errors: 9, errorRate: 1, avgMs: 35, p99Ms: 300, topLabels: ['GET /v1/charge'] },
    { service: 'svc-pay', calls: 300, errors: 27, errorRate: 9, avgMs: 55, p99Ms: 900, topLabels: [] },
  ],
  trend: [
    { bucket: NOW_S - 600, calls: 600, errors: 18, avgMs: 40, p50Ms: 30, p95Ms: 190, p99Ms: 400 },
    { bucket: NOW_S - 300, calls: 600, errors: 18, avgMs: 40, p50Ms: 31, p95Ms: 210, p99Ms: 440 },
  ],
  paths: [{ path: '/v1/charge/{id}', calls: 800, errors: 4, errorRate: 0.5, p99Ms: 200 }],
  pathsWindowS: 3600,
  source: 'outbound_summary_1m', bucketSec: 60, scope: 'external',
  summary: { calls: 1200, errors: 36, errorRate: 3, avgMs: 40, p50Ms: 30, p95Ms: 200, p99Ms: 420, callers: 2 },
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

beforeEach(() => {
  m.list = LIST; m.detail = DETAIL; m.paths = PATHS; m.entity = ENT; m.entityOn = true; m.tiles = [];
  m.calls = { list: [], host: [], paths: [] };
});
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

const q = (h: HTMLElement, id: string) => h.querySelector(`[data-testid="${id}"]`) as HTMLElement | null;

describe('/external/host — çekmece işlev eşliği', () => {
  it('başlık: görünen ad + ham host + kategori rozeti; Explore pivotu', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(h.querySelector('h1')!.textContent).toBe('External API');
    expect(q(h, 'ext-head')!.textContent).toContain('Example API');
    expect(h.textContent).toContain(HOST);
    expect(q(h, 'ext-category')!.textContent).toBe('Payments');
    // v0.10.2671 — Explore: peer.service VE server.address (eski tek link
    // server.address ile adlanan hostta boş dönüyordu, audit F11).
    const explore = q(h, 'ext-explore-link') as HTMLAnchorElement;
    const dsl = new URLSearchParams(explore.getAttribute('href')!.split('?')[1]).get('dsl');
    expect(dsl).toBe(`kind = client\nserver.address = "${HOST}"`);
    const dsls = Array.from(q(h, 'ext-head')!.querySelectorAll('a'))
      .map(a => a.getAttribute('href')!).filter(x => x.startsWith('/explore'))
      .map(x => new URLSearchParams(x.split('?')[1]).get('dsl'));
    expect(dsls).toEqual([`kind = client\nserver.address = "${HOST}"`]); // 2026-12-20: peer.service yok
    // Örnek ve hatalı trace pivotları /traces'e.
    expect((q(h, 'ext-traces') as HTMLAnchorElement).getAttribute('href')).toMatch(/^\/traces\?/);
    expect((q(h, 'ext-err-traces') as HTMLAnchorElement).getAttribute('href')).toMatch(/^\/traces\?/);
  });

  it('RED karoları sunucu summary\'sinden (p50/p95/p99 dahil); liste çekilmez', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const tiles = q(h, 'ext-tiles')!.textContent!;
    for (const s of ['Calls', '1,200', 'req/min', 'Err rate', '3.00%', '36 failed calls', 'P99', 'Avg', 'P50', 'P95']) expect(tiles).toContain(s);
    expect(q(h, 'ext-tiles')!.children).toHaveLength(3);
    expect(m.calls.list).toEqual([]);
  });

  it('üç grafik (çağrı/s, hata %, gecikme p50/p95/p99); kova başlıkta sunucunun bucketSec\'i', async () => {
    await mount(`/external/host?host=${HOST}&range=1h`);
    const last = m.tiles.slice(-3);
    expect(last.map(t => t.unit)).toEqual(['reqps', 'percent', 'ms']);
    expect(last[1].role).toBe('error');
    expect(q(host!, 'series-key')!.textContent).toBe('AvgP95P99'); // renk anahtarı hep görünür
    expect(last[1].n).toBe(2);
    expect(last[2].k).toBe(3); // Avg / P95 / P99
    expect(last.every(t => t.label.endsWith('1 min'))).toBe(true);
    expect(last.map(t => t.bridge)).toEqual([undefined, 5, 5]);
  });

  // v0.10.2673 — trendin kendi kovası (outbound_summary_10s): başlık "· 10 s",
  // köprü 30 kova (5 dk); karolar / yollar detayın 1m kaynağından.
  it('10 sn trend: başlık trendBucketSec, hata % / gecikme köprüsü 30 kova', async () => {
    m.detail = { ...DETAIL, trendSource: 'outbound_summary_10s', trendBucketSec: 10,
      trend: [{ bucket: NOW_S - 600, calls: 60, errors: 3, avgMs: 40, p50Ms: 30, p95Ms: 190, p99Ms: 400 }] };
    await mount(`/external/host?host=${HOST}&range=1h`);
    const last = m.tiles.slice(-3);
    expect(last.every(t => t.label.endsWith('10 s'))).toBe(true);
    expect(last.map(t => t.bridge)).toEqual([undefined, 30, 30]);
    // 2026-12-20 — hata % 60 sn kayan pencereden: kovadan sonraki 6 kova değerli.
    expect(last[1].n).toBe(6);
  });

  it('ortam ve kapsam sunucuya gider; eski kaynak ve uygulanamayan ortam şeritle söylenir', async () => {
    m.detail = { ...DETAIL, source: 'topology_edges_5m', bucketSec: 300, envIgnored: true, env: 'prod' };
    const h = await mount(`/external/host?host=${HOST}&range=1h&env=prod&scope=all`);
    expect(m.calls.host.at(-1)).toEqual([HOST, expect.any(Number), expect.any(Number), { env: 'prod', scope: 'all' }, expect.anything()]);
    expect(m.calls.paths.at(-1)).toMatchObject({ env: 'prod', scope: 'all' });
    expect(h.querySelectorAll('.dep-strip').length).toBe(2);
    // Karo, grafik serisi ve çağıranlar sütunu "P99" demez; yol tablosu ham span'den, orada P99 doğru.
    expect(q(h, 'ext-tiles')!.textContent).toContain('Highest 5m p99');
    expect(q(h, 'series-key')!.textContent).toBe('AvgP95Highest 5m p99');
    expect(q(h, 'ext-callers')!.textContent).toContain('Highest 5m p99');
    expect(q(h, 'ext-callers')!.textContent).not.toContain('P99');
  });

  it('çağıranlar: 768 px ekranda (606 px) hiçbir sütun menüye geçmez, süreler sığar', () => {
    const min = Object.fromEntries(callerCols('tr').map(c => [c.id, fitFloor(c, 120)]));
    expect(Object.values(min).reduce((a, b) => a + b, 0)).toBeLessThanOrEqual(606);
    for (const id of ['avgMs', 'p50Ms', 'p95Ms', 'p99Ms']) expect(min[id], id).toBeGreaterThanOrEqual(72); // "60,3 ms" (tarayıcı ölçümü)
  });

  it('çağıran servisler tablosu: başlık sayısı, sütunlar, servis entity bağlantısı (pencere taşır)', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const sec = q(h, 'ext-callers')!;
    expect(sec.textContent).toContain('Calling services (2)');
    const heads = Array.from(sec.querySelectorAll('th')).map(th => th.textContent ?? '');
    for (const c of ['Service', 'Calls', 'Err %', 'Avg', 'P99']) expect(heads.some(x => x.includes(c))).toBe(true);
    // İki tablo aynı yazım: başlıkta "ms" yok, süre birimiyle, hata oranı yüzde işaretiyle.
    for (const box of [sec, q(h, 'ext-paths')!]) {
      expect(box.querySelector('thead')!.textContent).not.toMatch(/ ms/);
      expect(box.querySelector('tbody [data-err-tone]')!.textContent).toMatch(/%$/);
      expect(box.querySelector('tbody [title$=" ms"]')!.textContent).toMatch(/ (ms|s)$/);
      // Hata % sütunu kırmızı haplı "%100,00"ı kırpmaz (tarayıcı ölçümü: 92 px kırpıyor).
      const i = Array.from(box.querySelectorAll('thead th')).findIndex(x => x.textContent!.includes('Err %'));
      expect(parseInt((box.querySelectorAll('colgroup col')[i] as HTMLElement).style.width)).toBeGreaterThanOrEqual(96);
    }
    const links = Array.from(sec.querySelectorAll('a')).map(a => a.getAttribute('href'));
    expect(links).toContain('/service?name=svc-orders&range=1h');
    expect(links).toContain('/service?name=svc-pay&range=1h');
    // Beyaz yüzey: tablo kart içinde.
    expect(sec.classList.contains('card')).toBe(true);
  });

  it('yollar sunucu sayfalı: tek satır, metotlar sütunda; satır ?path= odağına bağlantı', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    const sec = q(h, 'ext-paths')!;
    expect(sec.textContent).toContain('/v1/charge/{id}');
    expect(sec.textContent).toContain('GET · POST');
    expect(m.calls.paths[0]).toMatchObject({ host: HOST, sort: 'calls', order: 'desc', limit: 50, offset: 0 });
    const a = Array.from(sec.querySelectorAll('a')).find(x => x.getAttribute('href')?.includes('path='))!;
    expect(new URLSearchParams(a.getAttribute('href')!.split('?')[1]).get('path')).toBe('/v1/charge/{id}');
    expect(sec.classList.contains('card')).toBe(true);
  });

  it('?path= + ?method=: odak trendi ve metot süzgeci sunucuya gider; seçici hostun bütün metotlarını sunar', async () => {
    const h = await mount(`/external/host?host=${HOST}&range=1h&path=${encodeURIComponent('/v1/charge/{id}')}&method=POST`);
    expect(m.calls.paths.at(-1)).toMatchObject({ path: '/v1/charge/{id}', method: 'POST' });
    expect(q(h, 'ext-focus')!.textContent).toContain('/v1/charge/{id}');
    expect(q(h, 'ext-path-charts')).not.toBeNull();
    const sel = q(h, 'ext-paths')!.querySelector('select') as HTMLSelectElement;
    expect([...sel.options].map(o => o.value)).toEqual(expect.arrayContaining(['', 'GET', 'POST', 'PUT']));
    expect(sel.value).toBe('POST');
    // Odak trace pivotu yola daralır (url.full öneki).
    const ft = decodeURIComponent((q(h, 'ext-focus-traces') as HTMLAnchorElement).getAttribute('href')!);
    expect(ft).toContain('/v1/charge/');
  });

  it('yol okuması düşerse hata tablonun içinde, karolar ve çağıranlar durur', async () => {
    m.paths = null;
    const h = await mount(`/external/host?host=${HOST}&range=1h`);
    expect(q(h, 'ext-paths')!.textContent).toContain('Path breakdown unavailable');
    expect(q(h, 'ext-tiles')!.textContent).toContain('1,200');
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

  it('pencerede çağrı yoksa karolar yerine dürüst cümle; host yoksa boş durum', async () => {
    m.detail = { ...DETAIL, summary: { calls: 0, errors: 0, errorRate: 0, avgMs: 0, p99Ms: 0, callers: 0 }, callers: [], trend: [] };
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

  it('liste satırının birincil hücresi /external/host gerçek bağlantı (kapsam taşınır, arama taşınmaz)', async () => {
    const h = await mount('/external?range=1h&scope=all&q=example');
    expect(m.calls.list[0]).toMatchObject({ scope: 'all', q: 'example' });
    const a = Array.from(h.querySelectorAll('a')).find(x => x.textContent?.includes('Example API'))!;
    expect(a.getAttribute('href')).toBe(`/external/host?host=${HOST}&range=1h&scope=all`);
    expect(loc).toBe('/external?range=1h&scope=all&q=example');
  });

  it('liste: p50/p95/p99 sütunları, sparkline, kapsam düğmesi; eski kaynak şeridi', async () => {
    m.list = { ...LIST, source: 'topology_edges_5m', bucketSec: 300 };
    const h = await mount('/external?range=1h');
    const heads = Array.from(h.querySelectorAll('th')).map(th => th.textContent ?? '');
    for (const c of ['P50', 'P95', 'Highest 5m p99', 'Trend']) expect(heads.some(x => x.includes(c))).toBe(true);
    expect(heads.some(x => x.includes('P99'))).toBe(false); // yedek kaynakta aralığın p99'u yok
    expect(h.querySelector('svg')).not.toBeNull();
    expect(h.textContent).toContain('All');
    expect(h.querySelectorAll('.dep-strip').length).toBe(1);
  });
});

// 2027-01-02 — alt sayfa taraması (dış API maddesi 3): iki ayrı dönem ayrı yazılır.
it('yedek kaynak: şerit eksik özeti, yollar başlığı kendi penceresini söyler; sütunlar durur', async () => {
  m.detail = { ...DETAIL, source: 'topology_edges_5m' };
  m.paths = { ...PATHS, source: 'spans', windowS: 21600, total: 100 };
  const h = await mount(`/external/host?host=${HOST}&range=24h`);
  expect(h.textContent).toContain('The summary does not cover the start of this range.');
  const paths = q(h, 'ext-paths')!;
  expect(paths.textContent).toMatch(/Paths · last 6 ?h/);
  expect(paths.textContent).toContain('first 100 paths');
  expect(paths.textContent).not.toContain('Raw span read');
  expect(paths.querySelectorAll('thead th').length).toBe(8);
});
it('asıl kaynakta başlık sade kalır', async () => {
  const h = await mount(`/external/host?host=${HOST}&range=1h`);
  expect(q(h, 'ext-paths')!.textContent).not.toContain('Paths · last');
});
