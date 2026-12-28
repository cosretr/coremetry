// @vitest-environment jsdom
// v0.10.2695 — endpoint span kipi iki görünümde ORTAK: sekiz karo, önceki
// pencere farkı ve avg / p95 / p99 seçicisi; satır tam yolla okunur.
import '@/test/pageJsdom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { EndpointRow } from '@/lib/types';

vi.mock('@/lib/i18n', async orig => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'tr' }));
vi.mock('./MetricTile', () => ({
  MetricTile: ({ label, chartPicker, series, emptyLabel }: { label: string; chartPicker?: ReactNode; series: { points: { value: number }[] }[]; emptyLabel?: string }) =>
    <div data-tile={label} data-v={series[0]?.points.map(p => p.value).join(',') ?? ''}>{emptyLabel}{chartPicker}</div>,
}));

import { SpanCharts, SpanREDStrip } from './SpanModeSections';
import { spanFailKey, spanRowOf, spanRowParams } from './spanRow';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null;
let root: Root | null = null;
const qc = new QueryClient();
const wrap = (node: ReactNode) => <QueryClientProvider client={qc}><MemoryRouter>{node}</MemoryRouter></QueryClientProvider>;
function mount(node: ReactNode) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(wrap(node)));
  return host;
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); host = null; root = null; });

const REF = { service: 'svc-a', path: '/', sig: false, method: 'POST' };
const ROW = {
  service: 'svc-a', path: '/', calls: 1200, errors: 24, errorRate: 2, reqPerMin: 20, avgMs: 40, p50Ms: 20, p95Ms: 200, p99Ms: 300,
  priorCalls: 600, priorErrors: 12, priorAvgMs: 20, priorP99Ms: 100,
  sparkline: [1, 2], errorsSparkline: [0, 1], avgSparkline: [10, 11], p95Sparkline: [50, 55], p99Sparkline: [90, 99],
} as unknown as EndpointRow;

describe('spanRowParams', () => {
  it('tam yol + method kapsamı; alt dize araması yok', () => {
    const p = spanRowParams({ refObj: REF, from: 1, to: 2, env: '', cluster: 'c-1', compare: true });
    expect(p).toMatchObject({ service: 'svc-a', path: '/', method: 'POST', cluster: 'c-1', compare: 'prior', limit: 5 });
    expect(p.env).toBeUndefined();
    expect('search' in p).toBe(false);
  });
  it('RPC girişi ve gRPC ailesi method ile daralmaz', () => {
    expect('method' in spanRowParams({ refObj: REF, entry: 'rpc', from: 1, to: 2 })).toBe(false);
    expect('method' in spanRowParams({ refObj: { ...REF, method: 'pkg.Svc', family: 'grpc' }, from: 1, to: 2 })).toBe(false);
  });
  it('şekil kipi imzaya göre gruplar', () => {
    expect(spanRowParams({ refObj: { ...REF, sig: true }, from: 1, to: 2 }).groupBy).toBe('signature');
    expect(spanRowParams({ refObj: REF, from: 1, to: 2 }).groupBy).toBeUndefined();
  });
  it('RPC + ortam / cluster süzgeci: süzgeci kaldır der; diğer hatalar genel', () => {
    expect(spanFailKey(false, { entry: 'rpc', env: 'uat' })).toBeUndefined();
    expect(spanFailKey(true, { entry: 'rpc', env: 'uat' })).toBe('ep.span.rpcScope');
    expect(spanFailKey(true, { entry: 'rpc', cluster: 'c-1' })).toBe('ep.span.rpcScope');
    expect(spanFailKey(true, { entry: 'rpc' })).toBe('ep.span.failed');
    expect(spanFailKey(true, { env: 'uat' })).toBe('ep.span.failed');
  });
  it('yalnız kendi satırı', () => {
    expect(spanRowOf([{ ...ROW, path: '/other' }, ROW], REF)).toBe(ROW);
    expect(spanRowOf(null, REF)).toBeUndefined();
  });
});

describe('SpanREDStrip', () => {
  it('sekiz karo; fark yalnız karşılaştırma açıkken', () => {
    const el = mount(<SpanREDStrip row={ROW} pending={false} compare={false} onToggleCompare={() => {}} />);
    for (const l of ['Çağrı', 'Hata', 'Hata oranı', 'İstek/dk', 'Ortalama', 'P50', 'P95', 'P99']) expect(el.textContent).toContain(l);
    expect(el.textContent).not.toContain('100%');
    const toggle = vi.fn();
    act(() => root!.render(<MemoryRouter><SpanREDStrip row={ROW} pending={false} compare onToggleCompare={toggle} /></MemoryRouter>));
    expect(el.textContent).toMatch(/100/);
    act(() => el.querySelector('button')!.click());
    expect(toggle).toHaveBeenCalledOnce();
  });
  it('satır yoksa neden, okuma düşerse hata', () => {
    const el = mount(<SpanREDStrip row={undefined} pending={false} compare={false} onToggleCompare={() => {}} />);
    expect(el.textContent).toContain('kayıt yok');
    act(() => root!.render(<MemoryRouter><SpanREDStrip row={undefined} pending={false} fail="ep.span.failed" compare={false} onToggleCompare={() => {}} /></MemoryRouter>));
    expect(el.querySelector('[role="alert"]')?.textContent).toContain('okunamadı');
  });
});

describe('SpanCharts', () => {
  it('okuma düştüyse "pencerede yok" demez', () => {
    const base = { row: undefined, pending: false, refObj: REF, range: { preset: 'custom', fromMs: 0, toMs: 60_000 } as never, env: '', cluster: '', latQ: 'avg' as const, onLatQ: () => {} };
    const el = mount(<SpanCharts {...base} fail="ep.span.failed" />);
    expect(el.textContent).toContain('okunamadı');
    expect(el.textContent).not.toContain('pencerede yok');
    act(() => root!.render(wrap(<SpanCharts {...base} />)));
    expect(el.textContent).toContain('pencerede yok');
  });
  it('gecikme seçicisi seriyi değiştirir', () => {
    const pick = vi.fn();
    const base = { row: ROW, pending: false, refObj: REF, range: { preset: 'custom', fromMs: 0, toMs: 60_000 } as never, env: '', cluster: '', onLatQ: pick };
    const el = mount(<SpanCharts {...base} latQ="avg" />);
    expect(el.querySelector('[data-tile="Ortalama gecikme"]')?.getAttribute('data-v')).toBe('10,11');
    act(() => [...el.querySelectorAll('button')].find(b => b.textContent === 'p95')!.click());
    expect(pick).toHaveBeenCalledWith('p95');
    act(() => root!.render(wrap(<SpanCharts {...base} latQ="p95" />)));
    expect(el.querySelector('[data-tile="P95 gecikme"]')?.getAttribute('data-v')).toBe('50,55');
  });
});
