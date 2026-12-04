// @vitest-environment jsdom
//
// v0.10.2549 — kısmi dev trace'te sunucu gruplu şelale: render, tembel
// genişletme, örneklere inme ve dilime atlama, düğme; Trace.tsx'te tam
// trace'in istemci ×N'i ve düğme kapalıyken sayfalı görünüm değişmedi (pin).
// v0.10.2554 — gruplar klasik şelalenin satırları (.wf-row, satır içi ×N);
// örnekler satıra tıklayınca satırın altında.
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
import type { TraceDetailPartial, TraceGroup, TraceGroupKey, TraceGroups } from '@/lib/types';
import { groupedBannerText, groupPathId, groupSpanRow, sampleCursor } from './tracePartial';
import TraceGroupedWaterfall from './TraceGroupedWaterfall';

class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

const T0 = 1_796_371_200_000_000_000;
const S = 1_000_000_000;
const PARTIAL: TraceDetailPartial = {
  total: 842617, shown: 5000, errorsShown: 0, firstN: 5000, reason: 'too_large',
  totals: { spans: 842617, errors: 12, startNs: T0, endNs: T0 + 1000 * S, durationMs: 1_000_000 },
  page: { from: 1, to: 5000, startNs: T0, endNs: T0 + S },
};

const grp = (name: string, calls: number, extra: Partial<TraceGroup> = {}): TraceGroup => ({
  service: 'batch-job', name, calls, totalNs: calls * 1_000_000, avgNs: 1_000_000, p95Ns: 2_000_000, maxNs: 9_000_000, errors: 0,
  firstNs: T0, lastEndNs: T0 + 500 * S, hasChildren: false, ...extra,
});

describe('saf', () => {
  it('grup → şelale satırı: yol kimliği tekil, çubuk ilk başlangıç – son bitiş, hata satıra taşınır', () => {
    const a = groupPathId([{ service: 'a', name: 'x' }, { service: 'b', name: 'y' }]);
    expect(a).not.toBe(groupPathId([{ service: 'a', name: 'x' }, { service: 'b', name: 'z' }]));
    expect(groupPathId([{ service: '', name: '', orphan: true }])).not.toBe(groupPathId([{ service: '', name: '' }]));
    const row = groupSpanRow('abc', a, 'g', grp('iteration', 10, { errors: 2, firstNs: T0 + S, lastEndNs: T0 + 3 * S }), 'Yetimler');
    expect(row).toMatchObject({ spanId: a, parentSpanId: 'g', serviceName: 'batch-job', name: 'iteration', startTime: T0 + S, endTime: T0 + 3 * S, statusCode: 'error' });
    expect(groupSpanRow('abc', 'o', '', grp('', 5, { orphan: true }), 'Yetimler').name).toBe('Yetimler');
  });
  it('bildirim: bütün trace, grup sayısı (TR + EN, lib/format)', () => {
    expect(groupedBannerText(842617, 10, k => t(k, 'tr'), 'tr')).toBe('Bu trace 842.617 span içeriyor; tümü 10 grupta gösteriliyor.');
    expect(groupedBannerText(842617, 1200, k => t(k, 'en'), 'en')).toBe('This trace has 842,617 spans; all of them shown in 1,200 groups.');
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
  const flush = async () => { for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); }); };

  it('kök kendiliğinden açılır, çocuklar tembel, örnekten dilime atlama', async () => {
    const levels = new Map<string, TraceGroups>([
      ['[]', { path: [], groups: [grp('job.run', 1, { hasChildren: true })], total: 1, groupsCapped: false, traceTotal: 842617 }],
      ['["orphan"]', { path: [], groups: [grp('iteration', 500)], total: 1, groupsCapped: false, traceTotal: 842617 }],
      ['["job.run"]', { path: [], groups: [grp('iteration', 10000, { hasChildren: true, errors: 4 }), grp('cleanup', 1)], total: 5, groupsCapped: false, traceTotal: 842617 }],
      ['["job.run","iteration"]', { path: [], groups: [grp('SELECT ITEMS', 100000)], total: 1, groupsCapped: false, traceTotal: 842617 }],
    ]);
    const groupsSpy = vi.spyOn(api, 'traceGroups').mockImplementation(async (_id: string, path: TraceGroupKey[]) =>
      levels.get(JSON.stringify(path.map(p => (p.orphan ? 'orphan' : p.name))))!);
    vi.spyOn(api, 'traceSteps').mockResolvedValue({ steps: [], groups: 10, groupsCapped: false, total: 842617 });
    const stepSpy = vi.spyOn(api, 'traceStepSamples');
    const groupSampleSpy = vi.spyOn(api, 'traceGroupSamples').mockResolvedValue({ slowest: [{ spanId: 'aa01', timeNs: T0 + 7 * S, durationNs: 9_000_000, error: false }], errors: [] });
    const onJump = vi.fn();
    const onOff = vi.fn();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () => {
      root.render(<QueryClientProvider client={qc}><MemoryRouter>
        <TraceGroupedWaterfall traceId="abc" partial={PARTIAL} onGroupOff={onOff} onJump={onJump} />
      </MemoryRouter></QueryClientProvider>);
    });
    await flush();
    expect(host.querySelector('[data-testid="trace-grouped-banner"]')!.textContent).toBe('Bu trace 842.617 span içeriyor; tümü 10 grupta gösteriliyor.');
    // kök + (kendiliğinden açılan) iki çocuk grubu; torunlar henüz istenmedi
    const rowOf = (text: string) => [...host.querySelectorAll<HTMLElement>('.wf-row')].find(r => r.querySelector('.wf-name')?.firstChild?.textContent === text)!;
    expect(host.querySelectorAll('.wf-row').length).toBe(3);
    expect(groupsSpy).toHaveBeenCalledTimes(2);
    expect(host.textContent).toContain('×10.000');
    // klasik satır içi rozet; hata satır rengiyle (.wf-err), satırda "Örnekler" düğmesi yok
    expect(rowOf('iteration').querySelector('.wf-group')!.textContent).toBe('×10.000');
    expect(rowOf('iteration').classList.contains('wf-err')).toBe(true);
    expect(host.textContent).not.toContain('Örnekler');
    expect(host.querySelector('[data-testid="trace-grouped-more"]')!.textContent).toContain('+3 grup daha');
    // tembel genişletme
    expect(rowOf('cleanup').querySelector('button.wf-toggle')).toBeNull();
    const iterToggle = rowOf('iteration').querySelector<HTMLButtonElement>('button.wf-toggle')!;
    expect(iterToggle.getAttribute('aria-expanded')).toBe('false');
    await act(async () => { iterToggle.click(); });
    await flush();
    expect(groupsSpy).toHaveBeenLastCalledWith('abc', [{ service: 'batch-job', name: 'job.run' }, { service: 'batch-job', name: 'iteration' }], expect.anything());
    expect(host.textContent).toContain('×100.000');
    expect(rowOf('iteration').querySelector('button.wf-toggle')!.getAttribute('aria-expanded')).toBe('true');
    // satıra tık → satırın altında grup özeti + örnekler → dilime atlama
    await act(async () => { rowOf('SELECT ITEMS').click(); });
    await flush();
    const detail = rowOf('SELECT ITEMS').querySelector('[data-testid="trace-grouped-detail"]')!;
    expect(detail.textContent).toContain('Çağrı 100.000');
    act(() => host.querySelector<HTMLButtonElement>('[data-testid="trace-step-slowest"] button')!.click());
    expect(onJump).toHaveBeenCalledWith(sampleCursor(T0 + 7 * S), 'aa01');
    // v0.10.2553 — dala özel örnek: grubun YOLU (kökten), yolsuz uç çağrılmaz.
    expect(groupSampleSpy).toHaveBeenCalledWith('abc', [
      { service: 'batch-job', name: 'job.run' }, { service: 'batch-job', name: 'iteration' }, { service: 'batch-job', name: 'SELECT ITEMS' },
    ], expect.anything());
    expect(stepSpy).not.toHaveBeenCalled();
    // katlayıp yeniden açmak yeni istek atmaz (düzey bellekte)
    const calls = groupsSpy.mock.calls.length;
    await act(async () => { rowOf('iteration').querySelector<HTMLButtonElement>('button.wf-toggle')!.click(); });
    expect(rowOf('SELECT ITEMS')).toBeUndefined();
    await act(async () => { rowOf('iteration').querySelector<HTMLButtonElement>('button.wf-toggle')!.click(); });
    expect(rowOf('SELECT ITEMS')).toBeDefined();
    expect(groupsSpy.mock.calls.length).toBe(calls);
    // klasik "×N grupla" çipi gruplamayı kapatır
    act(() => host.querySelector<HTMLButtonElement>('.wf-grp-toggle')!.click());
    expect(onOff).toHaveBeenCalled();
    await expectNoAxeViolations(host);
  });
});

describe('Trace.tsx kaynak pini', () => {
  const src = readFileSync(resolve(__dirname, '..', 'Trace.tsx'), 'utf8');
  it('kısmi trace: ×N sunucu gruplarını açar; tam trace istemci ×N aynen; kapalıyken sayfalı', () => {
    expect(src).toContain("const TraceGroupedWaterfall = lazy(() => import('./trace/TraceGroupedWaterfall'));");
    expect(src).toContain('const serverGrouped = groupSimilar && canNavigatePartial(partial);');
    expect(src).toContain('{serverGrouped && partial ? (');
    expect(src).toContain('groupSimilar={groupSimilar && !canNavigatePartial(partial)}');
    // Dilime atlama / şerit gruplamayı kapatır: sayfalı görünüm döner.
    expect(src).toContain('onCursor={c => { setCur({ id, c }); setGroupSimilar(false); }}');
  });
});

describe('yetim düğümü', () => {
  it('kök düzeyde ayrı düğüm; açılınca yetim dalı, örnek listesi yok', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    setUserLang('tr');
    const host = document.createElement('div');
    document.body.appendChild(host);
    const root = createRoot(host);
    const orphan = grp('', 500, { hasChildren: true, orphan: true });
    const spy = vi.spyOn(api, 'traceGroups').mockImplementation(async (_id: string, path: TraceGroupKey[]) =>
      path.length === 0
        ? { path: [], groups: [grp('job.run', 1, { hasChildren: true }), orphan], total: 2, groupsCapped: false, traceTotal: 842617 }
        : { path, groups: [grp('iteration', 500)], total: 1, groupsCapped: false, traceTotal: 842617 });
    vi.spyOn(api, 'traceSteps').mockResolvedValue({ steps: [], groups: 3, groupsCapped: false, total: 842617 });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await act(async () => {
      root.render(<QueryClientProvider client={qc}><MemoryRouter>
        <TraceGroupedWaterfall traceId="abc" partial={PARTIAL} onGroupOff={vi.fn()} onJump={vi.fn()} />
      </MemoryRouter></QueryClientProvider>);
    });
    for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    const row = [...host.querySelectorAll<HTMLElement>('.wf-row')].find(r => r.querySelector('.wf-name')?.firstChild?.textContent === 'Yetimler')!;
    const sampleSpy = vi.spyOn(api, 'traceGroupSamples');
    await act(async () => { row.click(); });
    expect(row.querySelector('[data-testid="trace-grouped-detail"]')!.textContent).toContain('Çağrı 500');
    expect(sampleSpy).not.toHaveBeenCalled();
    await act(async () => { row.querySelector<HTMLButtonElement>('button.wf-toggle')!.click(); });
    for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
    expect(spy).toHaveBeenLastCalledWith('abc', [{ service: '', name: '', orphan: true }], expect.anything());
    expect(host.textContent).toContain('×500');
    act(() => root.unmount());
    host.remove();
    vi.restoreAllMocks();
    setUserLang(null);
  });
});
