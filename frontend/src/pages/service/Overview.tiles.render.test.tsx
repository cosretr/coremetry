// @vitest-environment jsdom
//
// v0.10.2721 — Genel sekmesinin karoları ve okumaları, gerçek ServiceOverview
// ile (sahte api). Sorgu metnine göre cevap verilir: `offset` = önceki pencere,
// [600s] = sürüm cümlesinin 10 dakikalık pencereleri.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { keepPreviousData, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import type { Service, SpanMetricSeries } from '@/lib/types';

const FROM = 1_791_000_000 * 1e9;
const TO = FROM + 3600 * 1e9;

type PQ = { query: string; from: number; to: number; instant?: string };
const m = vi.hoisted(() => ({
  spanBatch: [] as { from: number; dsl: string }[], promql: [] as { query: string; from: number; to: number }[],
  red: {} as Record<string, unknown>, redFails: false, spanHangs: false, span: {} as Record<string, unknown>, deploys: [] as unknown[],
  prom: (() => null) as (p: { query: string; from: number; to: number }) => number | null | 'hang',
}));
const ser = (vals: number[], step = 60): SpanMetricSeries[] => [{ groupKey: [], points: vals.map((value, i) => ({ time: FROM + (i + 1) * step * 1e9, value })) }];

vi.mock('@/lib/api', async (orig) => ({
  ...(await orig<typeof import('@/lib/api')>()),
  api: {
    serviceRedFamily: async () => ({ service: 'svc-a', state: 'known', primary: 'http', http: { id: 'http', kind: 'http' }, tried: [] }),
    serviceMetricRED: async () => {
      if (m.redFails) throw new Error('HTTP 502');
      return { service: 'svc-a', source: 'vm', metricExists: true, latencyUnitKnown: true, latencyUnit: 's', stepSeconds: 60, note: 'n', ...m.red };
    },
    serviceMetricThroughput: async () => ({ metric: 'x_count', rtMetric: 'x', metricUnit: 's', matchedBy: 'service_name', metricExists: true, series: [] }),
    metricQueryFull: async () => ({ series: [] }),
    spanMetricBatch: async (q: { from: number; dsl: string }) => { m.spanBatch.push(q); if (m.spanHangs) return new Promise(() => {}); return { stepSeconds: 60, series: m.span }; },
    httpMetricsPromql: async (p: PQ) => {
      m.promql.push(p);
      const v = m.prom(p);
      if (v === 'hang') return new Promise(() => {});
      if (v === null) return [];
      if (Number.isNaN(v)) throw new Error('HTTP 502');
      return ser([v]);
    },
    anomalyEvent: async () => null,
  },
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' as const }));
vi.mock('@/lib/queries', () => ({
  useServiceDeploys: () => ({ data: m.deploys }),
  useAnomalyEvents: () => ({ data: { items: [] } }),
  useAnomalySilences: () => ({ data: [] }),
  useCreateAnomalySilence: () => ({ mutateAsync: async () => undefined }),
  usePutAnomalyVerdict: () => ({ mutateAsync: async () => undefined }),
}));
vi.mock('@/components/AuthProvider', () => ({ useAuth: () => ({ user: { role: 'viewer' } }) }));
vi.mock('@/components/MetricPanel', () => ({
  MetricPanel: ({ children }: { children: ReactNode | ((d: object) => ReactNode) }) => <div>{typeof children === 'function' ? children({}) : children}</div>,
}));
const panels = vi.hoisted(() => [] as { regions?: { label: string }[]; error?: string }[]);
vi.mock('@/components/chart/corePanelEntry', () => ({ CorePanelMulti: (p: { regions?: { label: string }[] }) => { panels.push(p); return null; } }));

import { ServiceOverview } from './Overview';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;

let rerender: (more: Partial<Parameters<typeof ServiceOverview>[0]>) => Promise<void> = async () => {};
async function mount(search = '', props: Partial<Parameters<typeof ServiceOverview>[0]> = {}): Promise<HTMLElement> {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  // placeholderData: üretim varsayılanı (main.tsx).
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, retryDelay: 0, placeholderData: keepPreviousData } } });
  rerender = async more => {
    await act(async () => {
      root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[`/service?name=svc-a${search}`]}>
        <ServiceOverview service="svc-a" range={{ preset: '1h' }} windowNs={{ from: FROM, to: TO }} info={null} operations={[]} goldenOnly {...props} {...more} />
      </MemoryRouter></QueryClientProvider>);
    });
    for (let i = 0; i < 6; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
  };
  await rerender({});
  return host;
}
/** Karo i (0 süre, 1 throughput, 2 hata). */
function tile(el: HTMLElement, i: number) {
  const t = el.querySelectorAll<HTMLElement>('.ov-kpi')[i];
  const d = t.querySelector<HTMLElement>('.ov-delta');
  return { lab: t.querySelector('.ov-lab')!.textContent, val: t.querySelector('.ov-val')!.textContent, why: t.querySelector('[data-why]')?.textContent ?? null, tip: t.title, delta: d?.textContent ?? null, cls: d?.className ?? null };
}

beforeEach(() => {
  m.spanBatch = []; m.promql = []; m.redFails = false; m.spanHangs = false; m.deploys = []; m.span = {}; m.prom = () => null; panels.length = 0;
  m.red = { series: { rate: ser([5, 5, 5]), error_rate: ser([1, 1, 1]) } };
  try { localStorage.clear(); } catch { /* jsdom */ }
});
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

describe('D5 — kaynak metrikken çizilmeyen span okumaları', () => {
  it('metrik kaynakta span isteği atılmaz (Compare açıkken de)', async () => {
    await mount('&compare=prior');
    expect(m.spanBatch).toHaveLength(0);
  });
  it('span kaynağında iki okuma, Compare ile dört', async () => {
    await mount('&src=span&compare=prior');
    expect(m.spanBatch).toHaveLength(4);
  });
  it('serviste metrik yoksa span okuması kendiliğinden başlar', async () => {
    m.red = { metricExists: false, series: {} };
    await mount();
    expect(m.spanBatch).toHaveLength(2);
  });
});

// Sorgu türü: anlık pencere sorgularının metninden.
const kind = (q: string) => (/_sum/.test(q) ? 'avg' : /histogram_quantile/.test(q) ? 'q' : /status/.test(q) ? 'err5' : /count\(/.test(q) ? 'other' : 'total');
const prom = (o: Partial<Record<'avg' | 'q' | 'err5' | 'total', number | null | 'hang'>>) => {
  m.prom = p => { const k = kind(p.query); return k === 'other' || p.query.includes('offset') ? null : o[k] ?? null; };
};

describe('D2 — karolar aralığın tamamı, değer yoksa nedeni (H2/H3)', () => {
  it('öğlen hatalı seri: karo aralık oranını, ipucu son adımı yazar', async () => {
    m.red = { series: { rate: ser([20, 10, 2]), error_rate: ser([0, 50, 0]) } };
    prom({ total: 36000, err5: 1800, avg: 0.087 });
    const el = await mount();
    expect(tile(el, 0)).toMatchObject({ lab: 'Response time · avg', val: '87 ms', why: null });
    expect(tile(el, 1)).toMatchObject({ val: '10 req/s' }); // 36000 / 3600, son adım 2 değil
    expect(tile(el, 1).tip).toContain('Son adım: 2 req/s.');
    expect(tile(el, 2)).toMatchObject({ lab: 'Hata oranı (5xx, metrik)', val: '%5,00' });
    expect(tile(el, 2).tip).toContain('Son adım: %0,00.');
  });
  it('ölçülmüş sıfır "0"; istek yoksa süre ve hata "—, istek yok"', async () => {
    prom({ total: 0, err5: 0, avg: null });
    m.red = { series: { rate: ser([0, 0]), error_rate: ser([]) } };
    const el = await mount();
    expect(tile(el, 0)).toMatchObject({ val: '—', why: 'istek yok' });
    expect(tile(el, 1)).toMatchObject({ val: '0 req/s', why: null });
    expect(tile(el, 2)).toMatchObject({ val: '—', why: 'istek yok' });
  });
  it('istek var, 5xx yok: "%0,00"', async () => {
    prom({ total: 100, err5: 0, avg: 0.01 });
    m.red = { series: { rate: ser([1, 1]), error_rate: ser([0, 0]) } };
    expect(tile(await mount(), 2)).toMatchObject({ val: '%0,00', why: null });
  });
  it('hepsi okunamadı: üç karo da "—, okunamadı"; servis özeti metrik adıyla yazılmaz', async () => {
    m.redFails = true; prom({ total: NaN, err5: NaN, avg: NaN });
    const info = { spanCount: 7200, errorRate: 3, p99DurationMs: 900 } as Service;
    const unread: string[][] = [];
    const onUnread = (t: string[]) => { unread.push(t); };
    const el = await mount('&src=metric', { info, onUnread });
    expect(unread.at(-1)).toEqual(['avgTime', 'throughput', 'errorRate']);
    expect(panels.at(-1)?.error).toContain('Okunamadı');
    for (const i of [0, 1, 2]) expect(tile(el, i), String(i)).toMatchObject({ val: '—', why: 'okunamadı' });
  });
  it('yüklenirken "…": sıfır ya da span sayısı görünmez', async () => {
    prom({ total: 'hang', err5: 'hang', avg: 'hang' });
    const el = await mount();
    for (const i of [0, 1, 2]) expect(tile(el, i), String(i)).toMatchObject({ val: '…', why: null, delta: null });
    expect(el.textContent).not.toContain('(span)');
  });
  it('pencere sorguları düşerse adımların toplamı', async () => {
    m.red = { series: { rate: ser([20, 10, 0]), error_rate: ser([0, 30, 0]) } };
    prom({ total: NaN, err5: NaN, avg: NaN });
    const el = await mount();
    expect(tile(el, 1).val).toBe('0,5 req/s'); // (20+10)×60 / 3600
    expect(tile(el, 2).val).toBe('%10,00');
  });
  it('durum etiketi yoksa oran yok, Toplam istek karosu', async () => {
    m.red = { errorsUnknown: true, series: { rate: ser([1, 1]) } }; prom({ total: 123456, avg: 0.01 });
    expect(tile(await mount(), 2)).toMatchObject({ lab: 'Toplam istek', val: '123,5 bin' });
  });
  it('span kaynağı: istek ve hata adımlardan toplanır, P99 "son adım" yazar', async () => {
    m.span = { p50: ser([1, 1]), p99: ser([600, 777]), rate: ser([30, 30]), error_rate: ser([20, 0]) };
    const el = await mount('&src=span');
    expect(tile(el, 0)).toMatchObject({ lab: 'Son adım · Response time · P99 (span)', val: '777 ms' });
    expect(tile(el, 0).tip).toContain('Serinin son adımı; seçili aralığın tamamı değil.');
    expect(tile(el, 1)).toMatchObject({ lab: 'Throughput (span)', val: '1 req/s' });
    expect(tile(el, 2)).toMatchObject({ lab: 'Hatalı span payı (4xx dahil)', val: '%10,00' });
  });
  it('span kaynağı boş: önce servis özeti, o da yoksa "istek yok"', async () => {
    const info = { spanCount: 7200, errorRate: 3, p99DurationMs: 900 } as Service;
    const el = await mount('&src=span', { info });
    expect([0, 1, 2].map(i => tile(el, i).val)).toEqual(['900 ms', '2 req/s', '%3,00']);
    expect(tile(el, 1).tip).toContain("bütün span'ler");
    act(() => { root?.unmount(); }); host?.remove();
    const el2 = await mount('&src=span');
    for (const i of [0, 1, 2]) expect(tile(el2, i)).toMatchObject({ val: '—', why: 'istek yok' });
  });
});

describe('aralık değişince (üretim varsayılanı: önceki cevap ekranda kalır)', () => {
  const SHORT = { windowNs: { from: TO - 600e9, to: TO } }; // 1 sa → 10 dk
  it('metrik: eski toplam yeni süreye bölünmez, karolar bekler; cevap gelince doğru sayı', async () => {
    prom({ total: 36000, err5: 1800, avg: 0.087 });
    const el = await mount();
    expect(tile(el, 1).val).toBe('10 req/s');
    m.prom = p => (/status/.test(p.query) ? 60 : 'hang'); // yeni 5xx önce gelir, toplam bekler
    await rerender(SHORT);
    for (const i of [0, 1, 2]) expect(tile(el, i), String(i)).toMatchObject({ val: '…', delta: null });
  });
  it('metrik: yeni toplam gelince yeni süreye bölünür', async () => {
    prom({ total: 36000, err5: 1800, avg: 0.087 });
    const el = await mount();
    prom({ total: 1200, err5: 60, avg: 0.087 });
    await rerender(SHORT);
    expect(tile(el, 1).val).toBe('2 req/s');
    expect(tile(el, 2).val).toBe('%5,00');
  });
  it('span: eski adımların toplamı yeni süreye bölünmez', async () => {
    m.span = { p50: ser([1, 1]), p99: ser([600, 777]), rate: ser([30, 30]), error_rate: ser([20, 0]) };
    const el = await mount('&src=span');
    expect(tile(el, 1).val).toBe('1 req/s');
    m.spanHangs = true;
    await rerender(SHORT);
    for (const i of [0, 1, 2]) expect(tile(el, i), String(i)).toMatchObject({ val: '…', delta: null });
  });
});

it('küçük ama gerçek hata oranı "%0,00" yazılmaz', async () => {
  prom({ total: 1_000_000, err5: 40, avg: 0.05 });
  expect(tile(await mount(), 2).val).toBe('<%0,01');
});

describe('D9 — yüzdelerin anlamı ve rengi (H11)', () => {
  const cur: Record<string, number> = { total: 36000, err5: 1800, avg: 0.11 };
  const prev: Record<string, number> = { total: 40000, err5: 400, avg: 0.1 };
  const both = (p: { query: string }) => { const k = kind(p.query); return k === 'q' || k === 'other' ? null : (p.query.includes('offset 3600s') ? prev : cur)[k]; };
  it('Compare kapalı: renksiz eğilim, hata oranı puanla; denetim satırı söyler', async () => {
    m.red = { series: { rate: ser([10, 10, 10, 10, 20, 20]), error_rate: ser([1, 1, 1, 1, 4, 4]) } };
    m.prom = both;
    const el = await mount();
    expect(tile(el, 1)).toMatchObject({ delta: '▲ %100,0', cls: 'ov-delta flat' });
    expect(tile(el, 2)).toMatchObject({ delta: '▲ 3,00 puan', cls: 'ov-delta flat' });
    expect(el.textContent).toContain('Yüzdeler bu aralığın başına göre eğilimdir');
    expect(el.textContent).not.toContain('vs prior');
  });
  it('Compare açık: üç karo da önceki pencereye göre, renk yalnız kötüleşende', async () => {
    m.red = { series: { rate: ser([10, 10, 10, 10, 20, 20]), error_rate: ser([1, 1, 1, 1, 4, 4]) } };
    m.prom = both;
    const el = await mount('&compare=prior');
    expect(tile(el, 0)).toMatchObject({ delta: '▲ %10,0', cls: 'ov-delta up' });
    expect(tile(el, 1)).toMatchObject({ delta: '▼ %10,0', cls: 'ov-delta down bad' });
    expect(tile(el, 2)).toMatchObject({ delta: '▲ 4,00 puan', cls: 'ov-delta up' }); // %1 → %5
    expect(el.textContent).toContain('Yüzdeler önceki pencereye göre');
  });
  it('Compare açık ama önceki pencere yok: eğilime düşülmez, fark yazılmaz', async () => {
    m.prom = p => (p.query.includes('offset') ? null : both(p));
    m.red = { series: { rate: ser([]), error_rate: ser([]) } };
    const el = await mount('&src=metric&compare=prior');
    for (const i of [0, 1, 2]) expect(tile(el, i).delta).toBeNull();
  });
});

describe('D10 — grafikte bir sürüm bir bant (H14)', () => {
  it('üst sayfanın aynı sürüm işareti ikinci bant olmaz; geri dönüş ve yeniden başlatma kalır', async () => {
    m.deploys = [{ service: 'svc-a', version: '1.4.2', timeUnixNs: FROM + 60e9, spanCount: 1 }];
    const x = (s: number, label: string) => ({ fromSec: FROM / 1e9 + s, toSec: FROM / 1e9 + s + 1, color: 'var(--text2)', label });
    m.red = { series: { rate: ser([5, 5, 5]), error_rate: ser([1, 1, 1]) } };
    await mount('&src=span', { extraRegions: [x(60, '▼ 1.4.2'), x(90, 'Rollout'), x(120, '▼ 1.4.1'), x(180, '▼ 1.4.2')] });
    const last = panels.filter(p => p.regions?.length).pop();
    expect(last?.regions?.map(r => r.label)).toEqual(['▼ 1.4.2', 'Rollout', '▼ 1.4.1', '▼ 1.4.2']);
  });
});

describe('D11 — son sürüm cümlesi', () => {
  const AT = FROM + 1800e9;
  const sent = (el: HTMLElement) => el.querySelector<HTMLElement>('[data-testid="last-release"]');
  const reads = () => m.promql.filter(p => p.query.includes('[600s]'));
  type Side = { total: number; err5: number; avg: number | null };
  const sides = (before: Side, after: Side) => {
    m.prom = p => {
      const k = kind(p.query);
      if (k === 'q' || k === 'other') return null;
      if (!p.query.includes('[600s]')) return { total: 36000, err5: 100, avg: 0.05 }[k];
      return (p.to === AT ? before : after)[k];
    };
  };
  beforeEach(() => {
    m.deploys = [{ service: 'svc-a', version: '1.4.1', timeUnixNs: FROM + 60e9, spanCount: 1 }, { service: 'svc-a', version: '1.4.2', timeUnixNs: AT, spanCount: 1 }];
    vi.useFakeTimers({ toFake: ['Date'], now: TO / 1e6 });
  });
  afterEach(() => { vi.useRealTimers(); });

  it('önce ve sonra 10 dakika; en yeni sürüm; renk yalnız kötüleşende; 6 okuma', async () => {
    sides({ total: 1000, err5: 53, avg: 0.049 }, { total: 1000, err5: 1, avg: 0.101 });
    const el = await mount();
    const p = sent(el)!;
    const hhmm = new Date(AT / 1e6).toTimeString().slice(0, 5);
    expect(p.textContent).toBe(`Bu aralıktaki son sürüm 1.4.2 (${hhmm}) sonrası ortalama süre 49 ms iken 101 ms, hata oranı %5,3 iken %0,1 oldu. Önceki ve sonraki 10 dakika. Rollout'lar →`);
    expect([...p.querySelectorAll('.cell-err')].map(x => x.textContent)).toEqual(['101 ms']);
    expect(p.querySelector('a')!.getAttribute('href')).toContain('tab=details#deploys');
    expect(reads().map(r => [r.from, r.to])).toEqual([...Array(3).fill([AT - 600e9, AT]), ...Array(3).fill([AT, AT + 600e9])]);
  });
  it('ortam ya da cluster seçiliyken cümle ve okuması yok: sürüm listesi kapsam bilmez', async () => {
    sides({ total: 1000, err5: 53, avg: 0.049 }, { total: 1000, err5: 1, avg: 0.101 });
    expect(sent(await mount('', { env: 'prod' }))).toBeNull();
    act(() => { root?.unmount(); }); host?.remove();
    expect(sent(await mount('', { cluster: 'cl-a' }))).toBeNull();
    expect(reads()).toHaveLength(0);
  });
  it('Rollout bağlantısı ?op= ve açık yan paneli taşımaz (op, Operasyonlar sekmesine yönlendirirdi)', async () => {
    sides({ total: 1000, err5: 53, avg: 0.049 }, { total: 1000, err5: 1, avg: 0.101 });
    const p = sent(await mount('&range=6h&op=GET%20%2Fa&panel=pod%3Ax'))!;
    const u = new URL(p.querySelector('a')!.href, 'http://x');
    expect([u.searchParams.get('op'), u.searchParams.get('panel'), u.searchParams.get('range'), u.searchParams.get('tab')]).toEqual([null, null, '6h', 'details']);
  });
  it('10 dakika dolmadıysa cümle de okuma da yok', async () => {
    sides({ total: 1000, err5: 0, avg: 0.05 }, { total: 1000, err5: 0, avg: 0.05 });
    vi.setSystemTime(AT / 1e6 + 599_000);
    expect(sent(await mount())).toBeNull();
    expect(reads()).toHaveLength(0);
  });
  it('bir tarafta istek yoksa cümle yok', async () => {
    sides({ total: 0, err5: 0, avg: 0.05 }, { total: 1000, err5: 10, avg: 0.05 });
    expect(sent(await mount())).toBeNull();
    expect(reads()).toHaveLength(6);
  });
  it('aralıkta sürüm yoksa ya da kaynak span ise okuma yok', async () => {
    m.deploys = [];
    await mount();
    act(() => { root?.unmount(); }); host?.remove();
    m.deploys = [{ service: 'svc-a', version: '1.4.2', timeUnixNs: AT, spanCount: 1 }];
    expect(sent(await mount('&src=span'))).toBeNull();
    expect(reads()).toHaveLength(0);
  });
  it('durum etiketi yoksa yalnız süre; aynı yazılan değer renklenmez', async () => {
    sides({ total: 1000, err5: 0, avg: 0.10051 }, { total: 1000, err5: 0, avg: 0.10149 });
    m.red = { errorsUnknown: true, series: { rate: ser([1, 1]) } };
    const p = sent(await mount())!;
    expect(p.textContent).not.toContain('hata oranı');
    expect(p.textContent).toContain('101 ms iken 101 ms oldu');
    expect(p.querySelector('.cell-err')).toBeNull();
  });
});
