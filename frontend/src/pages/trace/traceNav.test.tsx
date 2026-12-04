// @vitest-environment jsdom
//
// v0.10.2548 — kısmi dev trace gezinmesi: zaman şeridi + dilim düğmeleri
// (TracePartialNav), adım özeti + örneklere inme (TraceStepsPanel), saf
// kurallar ve Trace.tsx'in 50.000 altı trace'te değişmeyen yolu (kaynak pini).
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { createRoot, type Root } from 'react-dom/client';
import { act } from 'react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { setUserLang, t } from '@/lib/i18n';
import { api } from '@/lib/api';
import { expectNoAxeViolations } from '@/test/axe';
import type { TraceDetailPartial, TraceSteps, TraceStepSamples, TraceTimeline } from '@/lib/types';
import { traceCursorCodec, cursorFrom } from '@/lib/traceCursor';
import { bucketInPage, canNavigatePartial, pageRangeText, partialBannerText, sampleCursor } from './tracePartial';
import TracePartialNav from './TracePartialNav';
import TraceStepsPanel from './TraceStepsPanel';

const T0 = 1_796_371_200_000_000_000; // jenerik başlangıç
const S = 1_000_000_000;

const PARTIAL: TraceDetailPartial = {
  total: 842617, shown: 5000, errorsShown: 3, firstN: 5000, reason: 'too_large',
  page: { from: 5001, to: 10000, startNs: T0 + 60 * S, endNs: T0 + 95 * S, prev: 'b:1796371260000000000:0a', next: 'a:1796371295000000000:0b', cursor: 'a:1796371259000000000:09' },
};

describe('saf kurallar', () => {
  const trT = (k: string) => t(k, 'tr');
  it('gezinme yalnız CH kısmi trace + dilim künyesi varken', () => {
    expect(canNavigatePartial(PARTIAL)).toBe(true);
    expect(canNavigatePartial(undefined)).toBe(false);
    expect(canNavigatePartial({ ...PARTIAL, reason: 'trimmed' })).toBe(false);
    expect(canNavigatePartial({ ...PARTIAL, page: undefined })).toBe(false);
  });
  it('dilim künyesi ve bildirim (sayılar lib/format)', () => {
    expect(pageRangeText(PARTIAL, trT, 'tr')).toMatch(/^5\.001–10\.000 \/ 842\.617 · \d\d:\d\d:\d\d\.\d{3}–\d\d:\d\d:\d\d\.\d{3}$/);
    expect(partialBannerText(PARTIAL, trT, 'tr')).toBe("Bu trace 842.617 span içeriyor; zamana göre 5.001–10.000. span'ler ve kök span gösteriliyor.");
    expect(partialBannerText({ ...PARTIAL, page: { ...PARTIAL.page!, from: 1, to: 5000 } }, trT, 'tr'))
      .toBe("Bu trace 842.617 span içeriyor; zamana göre ilk 5.000 span ve hata span'leri gösteriliyor.");
  });
  it('kova vurgusu dilimin aralığıyla', () => {
    expect(bucketInPage(T0 + 30 * S, 30 * S, PARTIAL.page)).toBe(false); // [30,60) — dilim 60'ta başlar
    expect(bucketInPage(T0 + 59 * S, 30 * S, PARTIAL.page)).toBe(true);
    expect(bucketInPage(T0, 30 * S, PARTIAL.page)).toBe(false);
    expect(bucketInPage(T0 + 90 * S, 30 * S, PARTIAL.page)).toBe(true);
    expect(bucketInPage(T0 + 120 * S, 30 * S, PARTIAL.page)).toBe(false);
  });
  it('imleç codec: geçerli biçim URL\'e, kurcalanmış değer varsayılana', () => {
    expect(traceCursorCodec.decode('a:123:0abc')).toBe('a:123:0abc');
    expect(traceCursorCodec.decode('f:9')).toBe('f:9');
    expect(traceCursorCodec.decode("a:1:x' OR 1")).toBe('');
    expect(traceCursorCodec.decode(null)).toBe('');
    expect(traceCursorCodec.encode('')).toBe('');
    expect(cursorFrom(5)).toBe('f:5');
    // Örnek span'e atlama 1 µs geri: ns yuvarlaması örneği dilimin dışında bırakmasın.
    expect(sampleCursor(2_000_000)).toBe('f:1999000');
  });
});

describe('render', () => {
  let host: HTMLDivElement;
  let root: Root;
  beforeEach(() => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    setUserLang('tr');
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
  });
  afterEach(() => {
    act(() => root.unmount());
    host.remove();
    vi.restoreAllMocks();
    setUserLang(null);
  });
  const mount = async (el: React.ReactElement) => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () => { root.render(<QueryClientProvider client={qc}><MemoryRouter>{el}</MemoryRouter></QueryClientProvider>); });
    await flush();
  };
  const flush = async () => { for (let i = 0; i < 3; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); }); };

  it('şerit: kova başına çubuk, tıklama imleci, dilim düğmeleri', async () => {
    const tl: TraceTimeline = {
      startNs: T0, endNs: T0 + 119 * S, bucketNs: 30 * S, total: 842617, errors: 7,
      buckets: [0, 1, 2, 3].map(i => ({ startNs: T0 + i * 30 * S, spans: i === 1 ? 0 : 1000 * (i + 1), errors: i === 3 ? 2 : 0 })),
    };
    vi.spyOn(api, 'traceTimeline').mockResolvedValue(tl);
    const onCursor = vi.fn();
    await mount(<TracePartialNav traceId="abc" partial={PARTIAL} onCursor={onCursor} />);
    const buckets = host.querySelectorAll<HTMLButtonElement>('.trace-nav__bucket');
    expect(buckets.length).toBe(4);
    expect(buckets[1].disabled).toBe(true); // boş kova
    expect(buckets[3].getAttribute('aria-label')).toContain('2 hata');
    expect(host.querySelectorAll('.trace-nav__err').length).toBe(1);
    act(() => buckets[2].click());
    expect(onCursor).toHaveBeenLastCalledWith(`f:${T0 + 60 * S}`);
    act(() => host.querySelector<HTMLButtonElement>('[data-testid="trace-page-next"]')!.click());
    expect(onCursor).toHaveBeenLastCalledWith(PARTIAL.page!.next);
    act(() => host.querySelector<HTMLButtonElement>('[data-testid="trace-page-prev"]')!.click());
    expect(onCursor).toHaveBeenLastCalledWith(PARTIAL.page!.prev);
    act(() => host.querySelector<HTMLButtonElement>('[data-testid="trace-page-first"]')!.click());
    expect(onCursor).toHaveBeenLastCalledWith('');
    expect(host.textContent).toContain('Önceki 5.000');
    expect(host.querySelector('[data-testid="trace-page-range"]')!.textContent).toContain('5.001–10.000 / 842.617');
    await expectNoAxeViolations(host);
  });

  it('ilk dilim: önceki ve "başa dön" yok', async () => {
    vi.spyOn(api, 'traceTimeline').mockResolvedValue({ startNs: T0, endNs: T0, bucketNs: S, total: 1, errors: 0, buckets: [] });
    await mount(<TracePartialNav traceId="abc" partial={{ ...PARTIAL, page: { from: 1, to: 5000, startNs: T0, endNs: T0 + S, next: 'a:1:0b' } }} onCursor={vi.fn()} />);
    expect(host.querySelector<HTMLButtonElement>('[data-testid="trace-page-prev"]')!.disabled).toBe(true);
    expect(host.querySelector('[data-testid="trace-page-first"]')).toBeNull();
  });

  it('adım özeti: tablo, +N grup, örneğe inme ve atlama', async () => {
    const steps: TraceSteps = {
      groups: 140, groupsCapped: false, total: 842617,
      steps: [
        { service: 'batch-job', name: 'ItemWriter.write', calls: 100000, totalNs: 90 * S, avgNs: 900_000, p95Ns: 2_000_000, maxNs: 40_000_000, errors: 3 },
        { service: 'batch-job', name: 'ItemReader.read', calls: 100000, totalNs: 50 * S, avgNs: 500_000, p95Ns: 900_000, maxNs: 9_000_000, errors: 0 },
      ],
    };
    const samples: TraceStepSamples = {
      slowest: [{ spanId: 'aa01', timeNs: T0 + 5 * S, durationNs: 40_000_000, error: false }],
      errors: [{ spanId: 'ee01', timeNs: T0 + 70 * S, durationNs: 1_000_000, error: true }],
    };
    vi.spyOn(api, 'traceSteps').mockResolvedValue(steps);
    const sampleSpy = vi.spyOn(api, 'traceStepSamples').mockResolvedValue(samples);
    const onJump = vi.fn();
    await mount(<TraceStepsPanel traceId="abc" onJump={onJump} />);
    const rows = host.querySelectorAll('tbody tr.cv-row');
    expect(rows.length).toBe(2);
    expect(host.textContent).toContain('+138 grup daha');
    expect(host.textContent).toContain('100.000');
    expect(host.querySelector('tbody tr.cv-row .cell-err')).not.toBeNull(); // yalnız sapan değer renkli
    await act(async () => { (rows[0] as HTMLElement).click(); });
    await flush();
    expect(sampleSpy).toHaveBeenCalledWith('abc', 'batch-job', 'ItemWriter.write', expect.anything());
    const errBtn = host.querySelector<HTMLButtonElement>('[data-testid="trace-step-errors"] button')!;
    act(() => errBtn.click());
    expect(onJump).toHaveBeenCalledWith(sampleCursor(T0 + 70 * S), 'ee01');
    await expectNoAxeViolations(host);
  });
});

// 50.000 altı trace'te ekran ve istekler değişmez: gezinme parçaları tembel
// ve yalnız canNavigatePartial ile mount edilir; imleçsiz istek aynı URL.
describe('Trace.tsx kaynak pini', () => {
  const src = readFileSync(resolve(__dirname, '..', 'Trace.tsx'), 'utf8');
  it('tembel, koşullu, imleç URL\'de', () => {
    expect(src).toContain("const TracePartialNav = lazy(() => import('./trace/TracePartialNav'));");
    expect(src).toContain("const TraceStepsPanel = lazy(() => import('./trace/TraceStepsPanel'));");
    expect(src).toContain('{spans && canNavigatePartial(partial) && (');
    expect(src).toContain("...(canNavigatePartial(partial) ? [{ key: 'steps' as const");
    expect(src).toContain("{tab === 'steps' && canNavigatePartial(partial) && (");
    expect(src).toContain('api.trace(id, g.signal, cursor || undefined)');
    expect(src).toContain('traceCursorCodec.encode(cursor)');
  });
  it('api.trace imleçsizken eski URL', () => {
    const api = readFileSync(resolve(__dirname, '..', '..', 'lib', 'api.ts'), 'utf8');
    expect(api).toContain("`/api/traces/${id}${cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''}`");
  });
});
