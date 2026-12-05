// @vitest-environment jsdom
//
// v0.10.2512 — Problem detayının ölçüm grafiği canlı kaynağa düşünce: cümlenin
// istatistiği çizilir (medyan → p50) ya da çizilemiyorsa işaret satırı hangisini
// çizdiğini söyler; saklı normal değer çizgi olur; Problem penceresi etiketi
// çizimin üstünde değil işaret satırında.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const m = vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({ matches: false, media: q, onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
  return { props: null as Record<string, unknown> | null, replay: null as unknown, recProps: null as Record<string, unknown> | null };
});
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => ({ api: { mlReplay: async () => m.replay }, isCanceled: () => false }));
vi.mock('./MLSourceChart', () => ({ MLSourceChart: (p: Record<string, unknown>) => { m.props = p; return <div data-testid="src" />; } }));
vi.mock('./MLRecordChart', () => ({ MLRecordChart: (p: Record<string, unknown>) => { m.recProps = p; return <div data-testid="rec" />; } }));

import { MLEventCourse } from './MLEventCourse';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

// Bugünün 10:12'si: etiket aynı günde yalnız saat basar; sabit tarih ertesi gün
// "30.11 10:12" olup testi düşürüyordu.
const D0 = new Date();
const T = new Date(D0.getFullYear(), D0.getMonth(), D0.getDate(), 10, 12).getTime() * 1e6;
const snap = { detector: 'svc_response_time', signal: 'metric', service: 'payments', part: 'p50', detectedAt: T, lastSeen: T + 600e9, bucketSec: 300, evidence: '{}' };

let host: HTMLDivElement | null = null;
let root: Root | null = null;
async function mount(stat?: 'p50' | 'p90' | 'p99', normalMs?: number) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(<QueryClientProvider client={qc}><MLEventCourse id="ev-1" open window={{ fromNs: T, toNs: T + 600e9 }} stat={stat} normalMs={normalMs} /></QueryClientProvider>);
  });
  await act(async () => { await new Promise(r => setTimeout(r, 20)); });
}

beforeEach(() => { m.props = null; m.recProps = null; m.replay = { snapshot: snap, related: [], card: {}, record: null }; });
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; });

describe('MLEventCourse — canlı kaynağa düşüş', () => {
  it('medyan cümlesi: p50 çizilir, saklı normal çizgisi, pencere notu işaret satırında', async () => {
    await mount('p50', 375);
    expect(m.props?.redAgg).toEqual({ agg: 'p50', label: 'Median response time' });
    expect(m.props?.normalMs).toEqual({ value: 375, label: 'normal 375 ms' });
    expect(m.props?.note).toBe('Problem since 10:12 (first signal of the service)');
  });
  it('en yavaş %10: panel p99 çizer ve bunu söyler', async () => {
    await mount('p90', 500);
    expect(m.props?.redAgg).toBeUndefined();
    expect(m.props?.note).toBe('Problem since 10:12 (first signal of the service) · chart shows p99');
  });
  it('v0.10.2564: en yavaş %10 ve dedektörün kendi serisi (kanıtta aile) → "p99 çiziliyor" notu yok', async () => {
    m.replay = { snapshot: { ...snap, evidence: JSON.stringify({ redFamily: 'http', svcLabel: 'service_name', measure: 'svc_p90' }) }, related: [], card: {}, record: null };
    await mount('p90', 500);
    expect(m.props?.note).toBe('Problem since 10:12 (first signal of the service)');
  });
  it('kayıt varsa: bölge etiketsiz, açıklaması lejantta', async () => {
    m.replay = { snapshot: null, related: [], card: {}, record: {
      series: { unit: 'ms', stepSec: 60 }, snapshot: { t0: 1, step: 60, v: [1, 2] }, onsetAt: T, detectedAt: T } };
    await mount('p50', 375);
    const regs = m.recProps?.extraRegions as { label?: string }[];
    expect(regs).toHaveLength(1);
    expect(regs[0].label).toBeUndefined();
    expect(m.recProps?.extraLegend).toBe('Problem since 10:12 (first signal of the service)');
  });
});
