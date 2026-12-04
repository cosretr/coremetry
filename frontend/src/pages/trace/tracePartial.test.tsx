// @vitest-environment jsdom
//
// v0.10.2544 (operator-reported) — çok büyük trace KISMİ açılır: tek satır
// bildirim (TR + EN, sayılar lib/format), başlık toplamları MV'den, yükleme
// hatasında neden, ebeveyni kırpılmış (yetim) span'ler şelaleyi bozmaz.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { t, setUserLang } from '@/lib/i18n';
import type { SpanRow, TraceBundleResponse, TraceDetailPartial } from '@/lib/types';
import { partialBannerText, traceHeaderTotals, traceLoadFailureKind, TRACE_LOAD_FAILURE_KEY } from './tracePartial';

const bundleRef: { data: TraceBundleResponse | undefined; isError: boolean; error: unknown } = { data: undefined, isError: false, error: null };
vi.mock('@/lib/queries', async (orig) => ({
  ...(await orig<typeof import('@/lib/queries')>()),
  useTraceBundle: () => ({ data: bundleRef.data, isLoading: false, isError: bundleRef.isError, error: bundleRef.error }),
}));
vi.mock('@/components/ai/AIExplainButton', () => ({ AIExplainButton: () => null }));
vi.mock('@/components/CopilotChat', () => ({ CopilotChat: () => null }));

const P: TraceDetailPartial = {
  total: 813929, shown: 3, errorsShown: 1, firstN: 5000, reason: 'too_large',
  totals: { spans: 813929, errors: 12, startNs: 1_000, endNs: 7_078_000_001_000, durationMs: 7_078_000 },
};

function span(id: string, parent: string, start: number, status = 'ok'): SpanRow {
  return {
    traceId: 't1', spanId: id, parentSpanId: parent, name: `op-${id}`, kind: 'internal',
    serviceName: 'batch-job', startTime: start, endTime: start + 1_000_000, durationMs: 1,
    statusCode: status, attributes: {}, resourceAttributes: {},
  } as unknown as SpanRow;
}

describe('tracePartial (saf)', () => {
  const trT = (k: string) => t(k, 'tr');
  const trE = (k: string) => t(k, 'en');
  it('bildirim metni TR + EN, sayılar biçimli', () => {
    expect(partialBannerText(P, trT, 'tr')).toBe("Bu trace 813.929 span içeriyor; zamana göre ilk 5.000 span ve hata span'leri gösteriliyor.");
    expect(partialBannerText(P, trE, 'en')).toBe('This trace has 813,929 spans; showing the first 5,000 spans by time plus error spans.');
    expect(partialBannerText({ ...P, total: 0, totals: undefined }, trT, 'tr')).toContain('tam okunamadı');
  });
  it('başlık toplamları MV künyesinden; künye yoksa listeden', () => {
    const spans = [span('r', '', 10), span('e', 'gone', 20, 'error')];
    expect(traceHeaderTotals(spans, P)).toEqual({ totalNs: 7_078_000_000_000, spanCount: 813929, errSpans: 12 });
    const local = traceHeaderTotals(spans);
    expect(local.spanCount).toBe(2);
    expect(local.errSpans).toBe(1);
    expect(local.totalNs).toBe(20 + 1_000_000 - 10);
    expect(traceHeaderTotals([])).toEqual({ totalNs: 0, spanCount: 0, errSpans: 0 });
  });
  it('yükleme hatasının nedeni', () => {
    expect(traceLoadFailureKind(new Error('HTTP 500: {"error":"code: 241, Memory limit exceeded"}'))).toBe('tooLarge');
    expect(traceLoadFailureKind(new Error('HTTP 500: {"error":"code: 159, Timeout exceeded"}'))).toBe('timeout');
    expect(traceLoadFailureKind(new Error('Request timed out after 60s — try a narrower time range'))).toBe('timeout');
    expect(traceLoadFailureKind(new Error('HTTP 504: gateway'))).toBe('timeout');
    expect(traceLoadFailureKind(new Error('HTTP 500: boom'))).toBe('other');
    expect(t(TRACE_LOAD_FAILURE_KEY.other, 'en')).toBe('Failed to load trace');
    expect(t(TRACE_LOAD_FAILURE_KEY.timeout, 'tr')).not.toBe(t(TRACE_LOAD_FAILURE_KEY.other, 'tr'));
  });
  it('Trace.tsx bildirimi ve nedenli hata başlığını çizer (kaynak pini)', () => {
    const src = readFileSync(resolve(__dirname, '..', 'Trace.tsx'), 'utf8');
    expect(src).toContain('data-testid="trace-partial-banner"');
    expect(src).toContain('partialBannerText(partial, tr, lang)');
    expect(src).toContain("tr(TRACE_LOAD_FAILURE_KEY[loadFailure])");
    expect(src).toContain('traceHeaderTotals(spans ?? [], partial)');
    expect(src).not.toContain("title={tr('traceD.loadFailed')}");
  });
});

describe('TraceKiosk kısmi trace (render)', () => {
  let host: HTMLDivElement;
  let root: Root;
  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    if (!('ResizeObserver' in globalThis)) {
      (globalThis as Record<string, unknown>).ResizeObserver = class { observe() {} unobserve() {} disconnect() {} };
    }
    setUserLang('tr');
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  });
  afterEach(() => {
    act(() => root.unmount());
    host.remove();
    bundleRef.data = undefined;
    bundleRef.isError = false;
    bundleRef.error = null;
  });
  async function mount() {
    const { TraceKiosk } = await import('../TraceKiosk');
    await act(async () => {
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false, enabled: false } } });
      root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/trace?id=t1&kiosk=1']}><TraceKiosk /></MemoryRouter></QueryClientProvider>);
    });
  }

  it('bildirim + MV toplamı; yetim span şelalede kök olarak çizilir', async () => {
    const spans = [span('r', '', 1_000), span('c', 'r', 2_000), span('e', 'trimmed-parent', 5_000, 'error')];
    bundleRef.data = {
      traceId: 't1', spans, source: 'clickhouse', spanCapped: true, spanTotal: 813929, partial: P,
      analysis: { v: 2, nodes: [], criticalNs: 0, criticalIds: [], services: [], rootSpanId: 'r', orphanCount: 1, truncated: true, totals: P.totals },
      logs: { total: 0, logs: [] }, oracle: { enabled: false, logs: [], total: 0 },
      truncated: { spans: true, logs: false, oracle: false }, logLimit: 500,
    } as unknown as TraceBundleResponse;
    await mount();
    const banner = host.querySelector('[data-testid="trace-partial-banner"]');
    expect(banner?.textContent).toBe("Bu trace 813.929 span içeriyor; zamana göre ilk 5.000 span ve hata span'leri gösteriliyor.");
    expect(host.textContent).toContain('813929 spans');
    // Üç span'in üçü de (yetim dahil) şelalede.
    for (const name of ['op-r', 'op-c', 'op-e']) expect(host.textContent).toContain(name);
  });

  it('yükleme hatası nedenli', async () => {
    bundleRef.isError = true;
    bundleRef.error = new Error('HTTP 500: {"error":"code: 241, Memory limit exceeded"}');
    await mount();
    expect(host.textContent).toContain(t('traceD.loadFailedTooLarge', 'tr'));
  });

  it('tam trace: bildirim yok', async () => {
    bundleRef.data = {
      traceId: 't1', spans: [span('r', '', 1_000)], source: 'clickhouse',
      logs: { total: 0, logs: [] }, oracle: { enabled: false, logs: [], total: 0 },
      truncated: { spans: false, logs: false, oracle: false }, logLimit: 500,
    } as unknown as TraceBundleResponse;
    await mount();
    expect(host.querySelector('[data-testid="trace-partial-banner"]')).toBeNull();
    expect(host.textContent).toContain('1 spans');
  });
});
