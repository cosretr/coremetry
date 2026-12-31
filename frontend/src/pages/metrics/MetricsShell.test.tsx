// @vitest-environment jsdom
//
// MetricsShell — v0.10.1863 (Metrics Explorer Faz 2 dilim 2.3).
//   • Eski yer imi (`?metric=&service=&agg=rate&by=`) açılışta TEK modele
//     okunur, URL `?mx=`'e döner, eski param'lar silinir; yabancı param
//     (range, cluster) kalır.
//   • Builder satırı /api/metrics/promql'e derlenmiş MetricsQL + adım +
//     sunucu top-N (limit 8, rank avg) + cluster kapsamı ile gider.
//   • Kapsam çipi ✕ → `scopeOff`, istekte cluster yok.
//   • Kırpılan sonuçta "12 seriden 8'i gösteriliyor" + dürüstlük satırı.
//   • Sorgu kurulmadıysa boş durum, boş panel değil.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation, useNavigate } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { decodeMx } from '@/lib/metricsExplorer/model';

const m = vi.hoisted(() => ({
  promql: [] as Record<string, unknown>[],
  total: 12,
  hist: [] as Record<string, unknown>[],
  star: [] as Record<string, unknown>[],
  fail400: false,
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      metricsCapabilities: () => Promise.resolve({
        source: 'vm', backend: 'victoriametrics', language: 'metricsql', metricsql: true, instantQuery: true,
        metadata: { ladder: [] }, features: {}, limits: {},
        topN: { limits: [8, 20, 50], default: 8, max: 50, ranks: ['avg', 'max', 'last'], mode: 'topk' },
        clusterScope: { label: 'k8s_cluster_name', query: true, selectors: true, promql: true },
      }),
      metricsHistory: () => Promise.resolve({ entries: m.hist.map((h, i) => ({ ...h, at: 1_700_000_000_000 + i })), enabled: true, maxEntries: 50 }),
      metricsHistoryAdd: (e: Record<string, unknown>) => { m.hist.unshift(e); return Promise.resolve({ ok: true, stored: true }); },
      metricsHistoryStar: (e: Record<string, unknown>) => { m.star.push(e); return Promise.resolve({ ok: true, stored: true }); },
      metricPromql: (p: Record<string, unknown>) => {
        m.promql.push(p);
        if (m.fail400) return Promise.reject(new Error('HTTP 400: {"error":"cannot parse","pos":7,"line":1,"col":8,"detail":"unparsed data left"}'));
        const series = Array.from({ length: 8 }, (_, i) => ({
          groupKey: [`service_name="svc-${i}"`], points: [{ time: 1e18, value: i }, { time: 1e18 + 60e9, value: i + 1 }],
        }));
        return Promise.resolve({ series, meta: { source: 'vm', tookMs: 142, seriesShown: 8, seriesTotal: m.total, truncated: true, partial: false, stepSec: 15, limit: 8, rank: 'avg' } });
      },
      clusters: () => Promise.resolve([]),
      metricsDiscoverCardinality: () => Promise.resolve({ supported: false, reason: 'Yalnız VictoriaMetrics' }),
      metricNamesSearch: () => Promise.resolve({ names: [], total: 0, hasMore: false }),
    },
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
vi.mock('@/components/SavedViewsBar', () => ({ SavedViewsBar: ({ page }: { page: string }) => <i data-saved={page} /> }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: ({ items, ghostItems, onBucketClick, logScale, thresholds }: { items: { name: string }[]; ghostItems?: { name: string }[]; onBucketClick?: (a: number, b: number) => void; logScale?: boolean; thresholds?: { value: number }[] }) => (
    <div data-testid="chart" data-ghosts={ghostItems?.length ?? 0} data-log={String(!!logScale)} data-thr={thresholds?.[0]?.value ?? ''}
      onClick={() => onBucketClick?.(1_700_000_000e9 - 30e9, 1_700_000_000e9 + 30e9)}>{items.map(i => i.name).join('|')}</div>
  ),
}));

import { MetricsShell } from './MetricsShell';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };

let root: Root | null = null;
let host: HTMLDivElement | null = null;
let loc = '';
let nav: ReturnType<typeof useNavigate>;
function Loc() { const l = useLocation(); loc = l.search; nav = useNavigate(); return null; }

beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.promql = []; m.hist = []; m.fail400 = false; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); document.body.innerHTML = ''; });

async function mount(url: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <MetricsShell />
          <Loc />
        </MemoryRouter>
      </QueryClientProvider>);
  });
  // debounce (300 ms) + mikro görevler
  await act(async () => { await new Promise(r => setTimeout(r, 350)); });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}

describe('MetricsShell', () => {
  it('eski katalog linki tek modele okunur ve builder satırı çalışır', async () => {
    await mount('/metrics?metric=http_server_request_duration_seconds_count&service=orders-api&agg=rate&by=http.route&range=1h&cluster=acme-prod-1');
    const sp = new URLSearchParams(loc);
    expect(sp.has('metric')).toBe(false);
    expect(sp.get('range')).toBe('1h');
    expect(sp.get('cluster')).toBe('acme-prod-1');
    expect(decodeMx(sp.get('mx'))!.queries[0]).toMatchObject({ metric: 'http_server_request_duration_seconds_count', fn: 'rate', by: ['http_route'] });
    expect(document.querySelector('[data-testid="query-row-A"]')).not.toBeNull();
    const last = m.promql[m.promql.length - 1];
    expect(last).toMatchObject({
      query: 'sum by (http_route) (rate(http_server_request_duration_seconds_count{service_name="orders-api"}[300s]))',
      step: 15, limit: 8, rank: 'avg', cluster: 'acme-prod-1',
    });
    expect(document.body.textContent).toContain('Showing 8 of 12 series.');
    expect(document.body.textContent).toContain('8 / 12 series · step 15 s (automatic) · 142 ms · Source: VictoriaMetrics');
    expect(document.querySelector('[data-testid="chart"]')!.textContent).toContain('svc-0');
  });

  it('kapsam çipi ✕ → istekte cluster yok', async () => {
    await mount('/metrics?metric=up&agg=avg&range=1h&cluster=acme-prod-1');
    const x = document.querySelector<HTMLElement>('[aria-label="Remove scope: all clusters"]')!;
    await act(async () => { x.click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 350)); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(decodeMx(new URLSearchParams(loc).get('mx'))!.scopeOff).toBe(true);
    expect(m.promql[m.promql.length - 1].cluster).toBeUndefined();
  });

  it('kayıtlı görünümler iki sekmede; sorgunun ne yaptığı satırların altında', async () => {
    await mount('/metrics?metric=http_requests_total&service=orders-api&agg=rate&range=1h');
    expect(document.querySelector('[data-saved="metrics"]')).not.toBeNull();
    const steps = [...document.querySelectorAll('ol[aria-label="A"] li')].map(x => x.textContent);
    expect(steps[0]).toBe('Takes the series of http_requests_total where service_name="orders-api".');
    expect(steps).toHaveLength(3);
  });

  it('builder sorgusu 5 sn değişmeden durunca geçmişe bir kez yazılır; Son sorgular\'dan geri açılır', async () => {
    await mount('/metrics?metric=http_requests_total&agg=rate&range=1h');
    expect(m.hist).toHaveLength(0);
    await act(async () => { await new Promise(r => setTimeout(r, 5_100)); });
    expect(m.hist.map(h => h.q)).toEqual(['sum(rate(http_requests_total[$__rate_interval]))']);
    m.hist = [{ q: 'topk(3, up)', status: 'ok', series: 1, durationMs: 1 }, { q: 'bad(', status: 'error', series: 0, durationMs: 1 }, { q: 'max(up)', status: 'ok', series: 1, durationMs: 1, star: true }];
    const openMenu = async () => {
      await act(async () => { [...document.querySelectorAll<HTMLElement>('button')].find(b => b.textContent === 'Recent queries')!.click(); });
      await act(async () => { await new Promise(r => setTimeout(r, 0)); });
      return [...document.querySelectorAll<HTMLElement>('[role="dialog"] li button[title]')];
    };
    let rows = await openMenu();
    expect(rows.map(r => r.textContent)).toEqual(['max(up)', 'topk(3, up)']);
    await act(async () => { document.querySelector<HTMLElement>('[aria-label="Star: topk(3, up)"]')!.click(); });
    expect(m.star).toEqual([{ q: 'topk(3, up)', cluster: undefined, star: true }]);
    await act(async () => { rows[0].click(); });
    expect(decodeMx(new URLSearchParams(loc).get('mx'))!.queries[0]).toMatchObject({ metric: 'up', agg: 'max' });
    rows = await openMenu();
    await act(async () => { rows[1].click(); });
    expect(decodeMx(new URLSearchParams(loc).get('mx'))).toMatchObject({ mode: 'code', code: 'topk(3, up)' });
  }, 15_000);

  it('noktaya tık → o anın trace ve log bağlantıları; sorgu değişince kapanır', async () => {
    await mount('/metrics?metric=http_requests_total&service=orders-api&agg=rate&range=1h');
    await act(async () => { document.querySelector<HTMLElement>('[data-testid="chart"]')!.click(); });
    const href = (text: string) => [...document.querySelectorAll('a')].find(a => a.textContent === text)?.getAttribute('href');
    const sp = new URLSearchParams(href('Traces')!.split('?')[1]);
    expect(sp.get('service')).toBe('orders-api');
    expect(sp.get('range')).toBe(`custom:${1_699_999_700_000}-${1_700_000_000_000}`); // rate 5 dk geriye bakar
    expect(href('Logs')).toContain('/logs?');
    await act(async () => { document.querySelector<HTMLElement>('[aria-label="Remove scope: all clusters"]')?.click(); document.querySelector<HTMLElement>('[aria-label="Clear selection"]')!.click(); });
    expect(href('Traces')).toBeUndefined();
  });

  it('kıyas kapalıyken ek sorgu yok; dün seçilince aynı sorgu 24 saat geriden, çok çizgide yalnız cümle', async () => {
    const url = '/metrics?metric=http_requests_total&agg=rate&range=1h';
    await mount(url);
    const main = m.promql.filter(q => q.limit === 8);
    expect(main).toHaveLength(1);
    expect(document.querySelector('[data-testid="mx-compare"]')).toBeNull();
    act(() => root!.unmount()); root = createRoot(host!); m.promql = [];
    await mount(`${url}&compare=24h&mlog=1&mthr=0.5`);
    const [a, b] = m.promql.filter(q => q.limit === 8).map(q => q as { query: string; from: number; step: number });
    expect(b.query).toBe(a.query);
    expect(Math.abs(a.from - b.from)).toBe(24 * 3600 * 1e9);
    expect(document.querySelector('[data-testid="mx-compare"]')!.textContent).toContain('level with the same hours yesterday');
    const chart = document.querySelector<HTMLElement>('[data-testid="chart"]')!;
    expect(chart.dataset).toMatchObject({ ghosts: '0', log: 'true', thr: '0.5' }); // 8 çizgi: eski dönem çizilmez
  });

  it('boş sorgu → boş durum (Keşif yönlendirmesi), istek yok', async () => {
    await mount('/metrics');
    expect(m.promql).toHaveLength(0);
    expect(document.body.textContent).toContain('Pick a metric');
  });

  it('?tab=discover Keşif içeriğini gösterir; ?editor=0 oraya taşınır', async () => {
    await mount('/metrics?editor=0');
    expect(new URLSearchParams(loc).get('tab')).toBe('discover');
    expect(document.body.textContent).toContain('No cardinality: Yalnız VictoriaMetrics');
  });

  it('kod kipi (2.4): Çalıştır → istek + geçmişe bir kez yazılır; hata konumu operatörün metnine', async () => {
    const mx = encodeURIComponent(JSON.stringify({ md: 'c', c: 'sum(up))' }));
    await mount(`/metrics?mx=${mx}&range=1h`);
    expect(m.hist).toHaveLength(0); // açılış koşusu geçmişe yazılmaz
    m.fail400 = true;
    const btn = [...document.querySelectorAll('button')].find(b => b.textContent?.startsWith('Run'))!;
    const ta = document.querySelector<HTMLTextAreaElement>('textarea[aria-label="MetricsQL editor"]')!;
    const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!;
    await act(async () => { setter.call(ta, 'sum(up)) '); ta.dispatchEvent(new Event('input', { bubbles: true })); });
    await act(async () => { btn.click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 30)); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(m.promql[m.promql.length - 1].query).toBe('sum(up))');
    expect(m.hist).toHaveLength(1);
    expect(m.hist[0]).toMatchObject({ q: 'sum(up))', status: 'error', line: 1, col: 8 });
    expect(document.body.textContent).toContain('Line 1, column 8: unparsed data left');
    expect(document.body.textContent).toContain('Query history');
  });

  it('kod → builder yalnız builder biçiminde; WITH nedeniyle kapalı', async () => {
    const mx = encodeURIComponent(JSON.stringify({ md: 'c', c: 'WITH (f = {a="b"}) sum(up{f})' }));
    await mount(`/metrics?mx=${mx}&range=1h`);
    const conv = [...document.querySelectorAll('button')].find(b => b.textContent === "Convert to builder")!;
    expect(conv.disabled).toBe(true);
    expect(document.body.textContent).toContain("A WITH template cannot be shown in the builder");
  });

  // 2026-12-31 — tek tıkla sorgu değişimi ve sekme yeni geçmiş adımıdır.
  it('Geri: sekme değişimi ve kod koşusu geri alınır', async () => {
    const mx = encodeURIComponent(JSON.stringify({ md: 'c', c: 'sum(up)' }));
    await mount(`/metrics?mx=${mx}&range=1h`);
    const first = decodeMx(new URLSearchParams(loc).get('mx'))!.code;
    const ta = document.querySelector('textarea')!;
    await act(async () => {
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(ta, 'sum(down)');
      ta.dispatchEvent(new Event('input', { bubbles: true }));
    });
    const run = [...document.querySelectorAll('button')].find(b => /^(Run|Çalıştır)/.test(b.textContent ?? ''))!;
    await act(async () => { run.click(); });
    expect(decodeMx(new URLSearchParams(loc).get('mx'))!.code).toBe('sum(down)');
    const tab = [...document.querySelectorAll<HTMLElement>('[role="tab"]')][1];
    await act(async () => { tab.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); tab.click(); });
    expect(new URLSearchParams(loc).get('tab')).toBe('discover');
    await act(async () => { void nav(-1); });
    expect(new URLSearchParams(loc).has('tab')).toBe(false);
    expect(decodeMx(new URLSearchParams(loc).get('mx'))!.code).toBe('sum(down)');
    await act(async () => { void nav(-1); });
    expect(decodeMx(new URLSearchParams(loc).get('mx'))!.code).toBe(first);
  });

  it('yalnız formül görünürken (hata oranı) boş bir Sonuç paneli çizilmez', async () => {
    const q = (i: string) => ({ i, h: 1, m: 'http_requests_total', t: 'counter', fn: 'rate', a: 'sum' });
    await mount(`/metrics?mx=${encodeURIComponent(JSON.stringify({ q: [q('A'), q('B'), { i: 'F1', k: 'f', x: 'B / A * 100', u: '%' }] }))}`);
    expect(m.promql).toHaveLength(1);
    expect(document.querySelectorAll('[data-testid="chart"]')).toHaveLength(1);
    expect(document.body.textContent).toContain('ƒ F1');
    expect(document.body.textContent).toContain('8 / 12 series');
  });
});
