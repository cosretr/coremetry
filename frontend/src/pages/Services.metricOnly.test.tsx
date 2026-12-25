// @vitest-environment jsdom
//
// v0.10.2451 — metrik-yalnız (span'siz) servis satırı: görünür rozet YOK
// (v0.10.2445), ad hücresinde ipucu; span'e ait Apdex "—"; satır servis
// sayfasına gider. Sahte olan yalnız AĞ katmanı.
// 2026-12-18 — metrik-yalnız satır yalnız metrik kaynağında (?source=metric)
// gelir (filo sırası ucu ekler); varsayılan span kaynağı o ucu RED sütununda çağırmaz.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { Service } from '@/lib/types';

const zero = { spanCount: 0, errorCount: 0, errorRate: 0, avgDurationMs: 0, p99DurationMs: 0, apdex: 0, apdexThresholdMs: 0 };
const rows: Service[] = [
  { name: 'svc-traced', spanCount: 100, errorCount: 0, errorRate: 0, avgDurationMs: 10, p50DurationMs: 8, p99DurationMs: 20, apdex: 0.99, apdexThresholdMs: 200 },
  { name: 'svc-metric', ...zero, metricOnly: true },
  { name: 'branch-web', ...zero, metricOnly: true, serverOnly: true },
  { name: 'win-red', ...zero, metricOnly: true, serverOnly: true },
];
// Kaynak geçişi testi span sayfasını askıda tutar (yavaş /api/services).
const gate: { hold: boolean } = { hold: false };
const m = vi.hoisted(() => ({ lang: 'en' as 'en' | 'tr' }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => m.lang }));
vi.mock('@/lib/api', () => {
  const page = () => gate.hold ? new Promise(() => {}) : Promise.resolve({ services: rows, hasMore: false, total: 2, ranked: true, metricRanked: 2, metricOnly: 1 });
  const stub: Record<string, (...a: unknown[]) => Promise<unknown>> = {
    servicesPage: (...a: unknown[]) => page(...(a as [])),
    servicesMetricRank: page,
    servicesRedMetric: () => Promise.resolve({ services: { 'svc-metric': { source: 'http', requests: 42, errorRate: 1, p99Ms: 30, avgMs: 12 }, 'win-red': { source: 'http', requests: 77, errorRate: 1, p99Ms: 30, avgMs: 12 } } }),
    clusters: () => Promise.resolve({ clusters: [] }),
    namespaces: () => Promise.resolve({ namespaces: [] }),
    serviceNames: () => Promise.resolve({ names: [], total: 0 }),
  };
  return {
    api: new Proxy({}, { get: (_t, k: string) => stub[k] ?? (() => Promise.resolve({})) }),
    isCanceled: () => false,
  };
});
vi.mock('@/components/Topbar', () => ({ Topbar: () => null }));
// Liste şablonu FAZ 2: kayıtlı görünüm menüsü bu dosyanın konusu değil (Services.fetchPin'de çivili).
vi.mock('@/components/SavedViewsBar', () => ({ SavedViewsBar: () => null }));

import ServicesPage from './Services';
import { loadCatalog, t, tf } from '@/lib/i18n';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null,
  addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

let host: HTMLElement | null = null;
let root: Root | null = null;
afterEach(() => {
  if (root) act(() => root!.unmount());
  host?.remove(); host = null; root = null;
  window.history.replaceState(null, '', '/');
  gate.hold = false;
  m.lang = 'en';
});

describe('/services — metrik-yalnız servis satırı (v0.10.2451)', () => {
  it('ipucu var, rozet yok, Apdex boş, satır servis sayfasına bağlı', async () => {
    window.history.replaceState(null, '', '/services?source=metric');
    host = document.createElement('div');
    document.body.appendChild(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => {
      root = createRoot(host!);
      root.render(<QueryClientProvider client={qc}><BrowserRouter><ServicesPage /></BrowserRouter></QueryClientProvider>);
    });
    await act(async () => { await new Promise(r => setTimeout(r, 40)); });
    const trs = [...host.querySelectorAll('table tbody tr[data-row-idx]')] as HTMLElement[];
    const row = trs.find(tr => tr.textContent?.includes('svc-metric'))!;
    const traced = trs.find(tr => tr.textContent?.includes('svc-traced'))!;
    expect(row).toBeTruthy();
    const name = [...row.querySelectorAll('span')].find(s => s.textContent === 'svc-metric')!;
    expect(name.getAttribute('title')).toContain('No traces in this window');
    const tracedName = [...traced.querySelectorAll('span')].find(s => s.textContent === 'svc-traced')!;
    // Liste şablonu FAZ 3 — ad ortadan kırpılır: ipucu tam ad, metrik-yalnız notu yok.
    expect(tracedName.getAttribute('title')).toBe('svc-traced');
    // Görünür kaynak rozeti yok (v0.10.2445).
    expect(row.textContent).not.toMatch(/metric only|metrik-yalnız/i);
    // Apdex span'e ait: "—", kırmızı 0.00 rozeti değil.
    expect(row.querySelector('.badge.b-err')).toBeNull();
    // P50 span'e ait (metrik sorgusu yok): metrik-yalnız satırda "—", izli satırda span değeri.
    const heads = [...host.querySelectorAll('table thead th')].map(th => (th.textContent ?? '').replace(/[↕▲▼⋯]/g, '').trim());
    const p50 = heads.indexOf('P50');
    expect(row.querySelectorAll('td')[p50].textContent?.trim()).toBe('—');
    expect(traced.querySelectorAll('td')[p50].textContent?.trim()).toBe('8.0ms');
    // İstek hücresi metrik değerini gösterir.
    expect(row.textContent).toContain('42');
    // Satır servis sayfasına gider.
    act(() => { row.click(); });
    expect(window.location.pathname).toBe('/service');
    expect(new URLSearchParams(window.location.search).get('name')).toBe('svc-metric');
  });

  it('sunucu servisi: istek / hata / süre 0 değil "—", ipucu nedenini söyler, span kaynağında da listede', async () => {
    window.history.replaceState(null, '', '/services');
    host = document.createElement('div');
    document.body.appendChild(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => {
      root = createRoot(host!);
      root.render(<QueryClientProvider client={qc}><BrowserRouter><ServicesPage /></BrowserRouter></QueryClientProvider>);
    });
    await act(async () => { await new Promise(r => setTimeout(r, 40)); });
    const row = [...host.querySelectorAll('table tbody tr[data-row-idx]')].find(tr => tr.textContent?.includes('branch-web'))!;
    const name = [...row.querySelectorAll('span')].find(s => s.textContent === 'branch-web')!;
    expect(name.getAttribute('title')).toBe(tf('services.serverOnly.tip', 'en', { name: 'branch-web' }));
    expect(row.textContent).not.toMatch(/0\.0ms|0\.00%/);
  });

  it('Metrik → Span geçişinde metrik sayfasının satırları yeni etiketle görünmez', async () => {
    window.history.replaceState(null, '', '/services?source=metric');
    host = document.createElement('div');
    document.body.appendChild(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => {
      root = createRoot(host!);
      root.render(<QueryClientProvider client={qc}><BrowserRouter><ServicesPage /></BrowserRouter></QueryClientProvider>);
    });
    await act(async () => { await new Promise(r => setTimeout(r, 40)); });
    const rowText = () => [...host!.querySelectorAll('table tbody tr[data-row-idx]')].map(tr => tr.textContent).join('|');
    expect(rowText()).toContain('svc-metric');
    // İstek metriği olan sunucu servisi: değer görünür, ipucu "veri yok" demez.
    const red = [...host.querySelectorAll('table tbody tr[data-row-idx]')].find(tr => tr.textContent?.includes('win-red'))!;
    expect(red.textContent).toContain('77');
    expect([...red.querySelectorAll('span')].find(s => s.textContent === 'win-red')!.getAttribute('title')).toContain('No traces in this window');
    gate.hold = true;
    const spans = [...host.querySelectorAll('[role="radiogroup"] button')].find(b => b.textContent === 'Spans') as HTMLButtonElement;
    act(() => { spans.click(); });
    expect(new URLSearchParams(window.location.search).get('source')).toBeNull();
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
    expect(rowText()).not.toContain('svc-metric');
    expect(rowText()).not.toContain('42');
  });

  it('ortam süzgecinin ipucu katalogdan gelir (TR kullanıcı İngilizce görmez)', async () => {
    await loadCatalog('tr');
    m.lang = 'tr';
    window.history.replaceState(null, '', '/services?env=env-a');
    host = document.createElement('div');
    document.body.appendChild(host);
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    act(() => {
      root = createRoot(host!);
      root.render(<QueryClientProvider client={qc}><BrowserRouter><ServicesPage /></BrowserRouter></QueryClientProvider>);
    });
    await act(async () => { await new Promise(r => setTimeout(r, 40)); });
    const titles = [...host.querySelectorAll('[title]')].map(e => e.getAttribute('title') ?? '');
    expect(titles.some(x => x.includes('Span sparklines'))).toBe(false);
    expect(titles).toContain(t('services.pager.envTip', 'tr'));
  });
});
