// @vitest-environment jsdom
//
// DiscoverTab — v0.10.1865 (Metrics Explorer Faz 2 dilim 2.5; mockup
// görünüm 3). Özet satırı + yüksek kardinalite uyarısı; metrik satırı
// GERÇEK bağlantı ve Sorgu sekmesine gider (S3); etiket satırı değerleri
// açar; viewer pahalı sorguları görmez ama gerekçeyi okur (S10); CH'de
// kardinalite yok → neden + ad listesi sürer.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { decodeMx } from '@/lib/metricsExplorer/model';

const m = vi.hoisted(() => ({
  supported: true, focus: [] as string[], topq: 0,
  browse: [] as Record<string, unknown>[], promql: [] as Record<string, unknown>[], cardMatch: [] as (string | undefined)[],
}));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  const stats = {
    totalSeries: 1_840_000, totalLabelValuePairs: 9000,
    seriesCountByMetricName: [
      { name: 'http_server_request_duration_seconds_bucket', value: 1_120_000 },
      { name: 'http_server_request_duration_seconds_count', value: 80_000 },
    ],
    seriesCountByLabelName: [{ name: 'service_name', value: 1_840_000 }],
    seriesCountByFocusLabelValue: [{ name: 'orders-api', value: 900_000 }],
    seriesCountByLabelValuePair: [],
    labelValueCountByLabelName: [{ name: 'service_name', value: 38 }],
  };
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      metricsBrowse: (p: Record<string, unknown>) => {
        m.browse.push(p);
        return Promise.resolve({
          source: 'vm', total: 60, families: [{ name: 'http', count: 9 }, { name: 'jvm', count: 4 }],
          metrics: [
            { name: 'http_server_request_duration_seconds_bucket', label: 'http_server_request_duration_seconds', kind: 'histogram', estimated: false, unit: 's' },
            { name: 'jvm_memory_used_bytes', label: 'jvm_memory_used_bytes', kind: 'gauge', estimated: false, unit: 'B', help: 'JVM belleği' },
          ],
        });
      },
      metricPromql: (p: { query: string; from: number }) => {
        m.promql.push(p);
        return Promise.resolve({ series: [{ groupKey: [], points: [{ time: p.from, value: 1024 }, { time: p.from + 60e9, value: 3072 }] }], meta: { source: 'vm', tookMs: 1, seriesShown: 1, truncated: false, partial: false } });
      },
      metricsDiscoverCardinality: (p: { focusLabel?: string; match?: string }) => {
        m.cardMatch.push(p.match);
        if (p.focusLabel) m.focus.push(p.focusLabel);
        return Promise.resolve(m.supported
          ? { supported: true, stats, topN: 50, date: '2026-11-06', focusLabel: p.focusLabel ?? '' }
          : { supported: false, reason: 'Yalnız VictoriaMetrics' });
      },
      metricNamesSearch: () => Promise.resolve({ names: [{ name: 'jvm_memory_used_bytes', type: 'gauge', unit: 'By', description: '', help: 'JVM belleği' }], total: 412, hasMore: true }),
      metricsDiscoverTopQueries: () => { m.topq++; return Promise.resolve({ supported: false, reason: 'kapalı' }); },
    },
  };
});

import { DiscoverTab } from './DiscoverTab';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
let root: Root | null = null;
let host: HTMLDivElement | null = null;
beforeEach(() => { host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host); m.supported = true; m.focus = []; m.topq = 0; m.browse = []; m.promql = []; m.cardMatch = []; });
afterEach(() => { act(() => root?.unmount()); host?.remove(); });

async function mount(canEdit = false, url = '/metrics?tab=discover&range=1h&dview=list') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={[url]}><DiscoverTab from={1_700_000_000e9} to={1_700_003_600e9} cluster="acme-prod-1" canEdit={canEdit} /></MemoryRouter></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 0)); });
}

const flush = () => act(async () => { await new Promise(r => setTimeout(r, 0)); });
const button = (text: string) => [...document.querySelectorAll<HTMLElement>('button, [role="radio"]')].find(b => b.textContent?.includes(text))!;

describe('DiscoverTab — Grafikler (varsayılan)', () => {
  const url = '/metrics?tab=discover&range=1h';

  it('karo kendi sorgusunu atar; çok serili metrik kendiliğinden çizilmez', async () => {
    await mount(false, url);
    await flush();
    expect(m.promql.map(q => q.query)).toEqual(['avg(jvm_memory_used_bytes)']);
    const heavy = document.querySelector('[data-tile="http_server_request_duration_seconds"]')!;
    expect(heavy.textContent).toContain('1,12 M series');
    expect(document.querySelector('[data-tile="jvm_memory_used_bytes"]')!.textContent).toMatch(/avg 2.00 KiB.*peak 3.00 KiB/);
    await act(async () => { button('Draw anyway').click(); });
    await flush();
    expect(m.promql[1].query).toContain('histogram_quantile(0.95, sum by (le, vmrange) (rate(http_server_request_duration_seconds_bucket[300s])))');
  });

  it('servis seçiliyken süzgeç sorguya ve bağlantıya girer, ağır metrik de çizilir', async () => {
    await mount(false, `${url}&dsvc=orders-api`);
    await flush();
    expect(m.promql.map(q => q.query)).toContain('avg(jvm_memory_used_bytes{service_name="orders-api"})');
    expect(m.promql).toHaveLength(2);
    const a = document.querySelector<HTMLAnchorElement>('[data-tile="jvm_memory_used_bytes"] a')!;
    const q = decodeMx(new URLSearchParams(a.getAttribute('href')!.split('?')[1]).get('mx'))!.queries[0];
    expect(q).toMatchObject({ metric: 'jvm_memory_used_bytes', filters: [{ k: 'service_name', op: '=', v: 'orders-api' }] });
  });

  it('tür ve aile sunucuda süzülür, sayfa başa döner; arama kardinaliteyi yeniden okutmaz', async () => {
    await mount(false, `${url}&dpage=2&dq=mem`);
    expect(m.browse[0]).toMatchObject({ q: 'mem', offset: 48, limit: 24, cluster: 'acme-prod-1' });
    await act(async () => { button('jvm').click(); });
    await flush();
    expect(m.browse.at(-1)).toMatchObject({ family: 'jvm', offset: 0 });
    await act(async () => { button('Gauge').click(); });
    await flush();
    expect(m.browse.at(-1)).toMatchObject({ family: 'jvm', kind: 'gauge', q: 'mem' });
    expect(m.cardMatch).toEqual([undefined]);
  });

  it('Trace\'lerden görünümü metrik listesini okumaz; seri süzgeci taşıyan bağlantı yine listeyi açar', async () => {
    await mount(false, `${url}&dview=spans`);
    await flush();
    expect(document.querySelector('[aria-checked="true"]')!.textContent).toBe('From traces');
    expect(m.browse).toHaveLength(0);
    await act(async () => { button('List and cardinality').click(); });
    expect(document.body.textContent).toContain('Label');
  });

  it('seri süzgeci taşıyan bağlantı listeyi açar; Grafikler\'e geçince süzgeç kalkar', async () => {
    await mount(false, `${url}&dmatch=${encodeURIComponent('{job="x"}')}`);
    expect(document.querySelector('[data-tile]')).toBeNull();
    expect(document.body.textContent).toContain('{job="x"}');
    await act(async () => { button('Charts').click(); });
    await flush();
    expect(document.querySelectorAll('[data-tile]')).toHaveLength(2);
    expect(document.body.textContent).not.toContain('{job="x"}');
  });
});

describe('DiscoverTab — Liste', () => {
  it('özet + yüksek kardinalite + metrik satırı Sorgu sekmesine bağlantı', async () => {
    await mount();
    const t = document.body.textContent!;
    expect(t).toContain('1,84 M active series');
    expect(t).toContain('412 metric names');
    expect(t).toContain('High cardinality.');
    expect(t).toContain('%61 of the total');
    const a = [...document.querySelectorAll<HTMLAnchorElement>('a')].find(x => x.textContent?.includes('http_server_request_duration_seconds_count'))!;
    const sp = new URLSearchParams(a.getAttribute('href')!.split('?')[1]);
    expect(a.getAttribute('href')!.startsWith('/metrics?')).toBe(true);
    expect(sp.has('tab')).toBe(false);
    expect(decodeMx(sp.get('mx'))!.queries[0]).toMatchObject({ metric: 'http_server_request_duration_seconds_count', fn: 'rate' });
  });

  it('etiket satırı değerleri açar (focusLabel)', async () => {
    await mount();
    const row = [...document.querySelectorAll<HTMLElement>('tr')].find(r => r.textContent?.startsWith('service_name'))!;
    await act(async () => { row.click(); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(m.focus).toContain('service_name');
    expect(document.body.textContent).toContain('orders-api');
  });

  it('viewer pahalı sorguları görmez, gerekçeyi okur; editor açınca okunur', async () => {
    await mount(false);
    expect(document.body.textContent).toContain('available to admin and editor roles');
    act(() => root!.unmount()); root = createRoot(host!);
    await mount(true);
    expect(m.topq).toBe(0); // açılmadan okunmaz
    const det = document.querySelector('details')!;
    await act(async () => { det.open = true; det.dispatchEvent(new Event('toggle')); });
    await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(m.topq).toBe(1);
  });

  it('CH: kardinalite yok → neden, ad listesi sürer', async () => {
    m.supported = false;
    await mount();
    expect(document.body.textContent).toContain('No cardinality: Yalnız VictoriaMetrics');
    expect(document.body.textContent).toContain('jvm_memory_used_bytes');
  });
});
