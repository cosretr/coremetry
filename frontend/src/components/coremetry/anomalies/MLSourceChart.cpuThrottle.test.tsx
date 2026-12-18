// @vitest-environment jsdom
//
// 2026-12-18 — Sinyal sayfası (/anomalies/ml/<id>) CPU throttle olayı: "hazır
// servis paneli yok" + boş kayıtlı görüntü yerine Problem detayının pod başına
// grafiği (CpuThrottlePanel, aynı gövde). NE ÇİVİLİYOR (grafik motoru sahte):
//   • yalnız pod_cpu_throttle olayında çizilir; başka dedektör eskisi gibi;
//   • istek: detector + olay kimliği + olay başlangıcı; sürüyorsa `to` yok, bittiyse lastSeen;
//   • boş yanıt / hata → kartın içinde "veri yok"; "panel yok" satırı ve yedek yok;
//   • olay kimliği yoksa eski davranış (neden satırı + yedek).
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { MLSourceSeries } from '@/lib/types';

// jsdom'da matchMedia yok; grafik zinciri modül yüklenirken okur → içe aktarmalardan önce.
vi.hoisted(() => {
  window.matchMedia ??= ((q: string) => ({ matches: false, media: q, onchange: null, addListener: () => {}, removeListener: () => {}, addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
});
const m = vi.hoisted(() => ({
  mode: 'ok' as 'ok' | 'empty' | 'fail',
  calls: [] as Record<string, unknown>[],
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/lib/api', () => ({
  api: {
    mlSourceSeries: async (p: Record<string, unknown>): Promise<MLSourceSeries> => {
      m.calls.push(p);
      if (m.mode === 'fail') throw new Error('HTTP 500');
      const base = { query: { expr: 'x', label: 'CPU throttle', unit: 'percent', by: 'pod' }, stepSec: 60, threshold: 50 };
      if (m.mode === 'empty') return { ...base, series: [], reasonCode: 'empty' };
      return { ...base, more: 2, series: [{ groupKey: ['pod-a'], points: [{ time: 1, value: 60 }, { time: 2, value: 81 }] }] };
    },
  },
  isCanceled: () => false,
}));
vi.mock('@/components/coremetry/HelpTip', () => ({ HelpTip: ({ text }: { text: string }) => <span data-help>{text}</span> }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: { loading?: boolean; emptyReason?: string; items: { name: string }[] }) => (
    <div data-panel data-loading={p.loading ? '1' : ''} data-empty={p.emptyReason ?? ''} data-items={p.items.map(i => i.name).join(',')} />
  ),
}));

import { MLSourceChart } from './MLSourceChart';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const MIN = 60e9;
const T0 = 1_800_000_000 * 1e9;
const lead = (detector: string) => ({
  detector, signal: 'metric', code: '', service: 'content-api', pod: '', startedAt: T0, lastSeen: T0 + 20 * MIN, evidence: '',
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); }); host?.remove(); host = null; root = null; m.mode = 'ok'; m.calls = []; });

async function render(detector: string, open: boolean, eventId = 'ev-1') {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root!.render(
      <QueryClientProvider client={qc}><MemoryRouter>
        <MLSourceChart lead={lead(detector)} open={open} eventId={eventId} fallback={<p data-testid="fb">stored</p>} />
      </MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 4; i++) await act(async () => { await new Promise(r => setTimeout(r, 5)); });
  return host;
}

const panel = (h: HTMLElement) => h.querySelector('[data-panel]');

describe('MLSourceChart — CPU throttle olayı (Sinyal sayfası)', () => {
  it('süren olay: pod grafiği, `to` yok, "panel yok" satırı ve yedek yok', async () => {
    const h = await render('pod_cpu_throttle', true);
    expect(h.querySelector('[data-testid="ml-cpu-throttle-chart"]')).not.toBeNull();
    expect(panel(h)?.getAttribute('data-items')).toBe('pod-a');
    expect(h.querySelector('[data-testid="cpu-thr-now"]')?.textContent).toContain('81');
    expect(h.querySelector('[data-testid="cpu-thr-more"]')?.textContent).toContain('+2');
    expect(m.calls).toEqual([{ detector: 'pod_cpu_throttle', id: 'ev-1', from: T0, to: undefined }]);
    expect(h.querySelector('[data-testid="ml-source-gap"]')).toBeNull();
    expect(h.querySelector('[data-testid="fb"]')).toBeNull();
    expect(h.textContent).not.toContain('no ready service panel');
  });

  it('biten olay: `to` = lastSeen', async () => {
    await render('pod_cpu_throttle', false);
    expect(m.calls).toEqual([{ detector: 'pod_cpu_throttle', id: 'ev-1', from: T0, to: T0 + 20 * MIN }]);
  });

  it.each(['empty', 'fail'] as const)('%s → kartın içinde "veri yok", boş değil', async (mode) => {
    m.mode = mode;
    const h = await render('pod_cpu_throttle', false);
    expect(panel(h)?.getAttribute('data-empty')).toBe('No throttle data for this window.');
    expect(panel(h)?.getAttribute('data-loading')).toBe('');
    expect(h.querySelector('[data-testid="ml-source-gap"]')).toBeNull();
    expect(h.querySelector('[data-testid="fb"]')).toBeNull();
  });

  it('olay kimliği yoksa eski davranış: neden satırı + yedek, istek yok', async () => {
    const h = await render('pod_cpu_throttle', true, '');
    expect(h.querySelector('[data-testid="ml-cpu-throttle-chart"]')).toBeNull();
    expect(h.querySelector('[data-testid="ml-source-gap"]')).not.toBeNull();
    expect(h.querySelector('[data-testid="fb"]')).not.toBeNull();
    expect(m.calls).toEqual([]);
  });

  it('başka dedektör değişmedi: panelsiz metrik olayı "panel yok" + yedek', async () => {
    const h = await render('pod_restart_burst', true);
    expect(h.querySelector('[data-testid="ml-cpu-throttle-chart"]')).toBeNull();
    expect(h.querySelector('[data-testid="ml-source-gap"]')?.textContent).toContain('no ready service panel');
    expect(h.querySelector('[data-testid="fb"]')).not.toBeNull();
    expect(m.calls).toEqual([]);
  });
});
