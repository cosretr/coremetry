// @vitest-environment jsdom
// v0.10.2529 — operator-reported: pod runtime grafikleri Service › Overview
// metrik panelleriyle AYNI primitif (CorePanelMulti), iki kolonlu ızgara,
// bayt IEC / yüzde birimi, başlıkta son değer; rozet, Metrics bağlantısı,
// boş / hata durumları korunur.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

const MiB = 1024 * 1024;
const m = vi.hoisted(() => ({ fail: new Set<string>(), empty: new Set<string>(), panels: [] as Record<string, unknown>[] }));
vi.mock('@/lib/api', async (importOriginal) => {
  const mod = await importOriginal<Record<string, unknown>>();
  return {
    ...mod,
    api: {
      ...(mod.api as Record<string, unknown>),
      serviceRuntimeSignals: async () => ({
        service: 'svc-a', mode: 'shadow', pods: 1, atNs: 1, signals: [],
        profile: { runtime: 'jvm', signals: [
          { signal: 'gc_time', metric: 'jvm_gc_duration_seconds_sum', kind: 'counter', agg: 'rate', scale: 1 },
          { signal: 'heap_used', metric: 'jvm_memory_used_bytes', kind: 'gauge', agg: 'avg', scale: 1, genLabel: 'jvm.memory.pool.name' },
          { signal: 'working_set', metric: 'process_working_set_bytes', kind: 'gauge', agg: 'avg', scale: 1 },
          { signal: 'pool_queue', metric: 'demo_pool_queue', kind: 'gauge', agg: 'avg', scale: 1 },
        ] },
      }),
      metricQuery: async (q: { name: string }) => {
        if (m.fail.has(q.name)) throw new Error('boom');
        if (m.empty.has(q.name)) return [];
        if (q.name === 'jvm_gc_duration_seconds_sum') return [{ groupKey: [''], points: [{ time: 1e9, value: 0.0003 }, { time: 2e9, value: 0.00031 }] }];
        if (q.name === 'jvm_memory_used_bytes') {
          return [
            { groupKey: ['eden'], points: [{ time: 1e9, value: 100 * MiB }, { time: 2e9, value: 200 * MiB }] },
            { groupKey: ['old'], points: [{ time: 1e9, value: 800 * MiB }, { time: 2e9, value: 824 * MiB }] },
          ];
        }
        return [{ groupKey: [''], points: [{ time: 1e9, value: 3 }] }];
      },
    },
  };
});
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: Record<string, unknown> & { items: { name: string }[]; onExpandClick?: () => void }) => {
    m.panels.push(p);
    return <div data-testid="core-panel" data-unit={String(p.unit)} data-empty={String(p.emptyReason ?? '')}
      data-error={String(p.error ?? '')} data-names={p.items.map(i => i.name).join(',')} onClick={p.onExpandClick} />;
  },
}));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));

import PodRuntimeSection from './PodRuntimeSection';
import { podRuntimeHead, podRuntimeItems } from './podRuntimeCards';
import type { RuntimeResolvedSignal } from '@/lib/types';

let root: Root | null = null;
let host: HTMLDivElement;
afterEach(() => { act(() => root?.unmount()); root = null; host?.remove(); m.fail.clear(); m.empty.clear(); m.panels.length = 0; });

async function mount() {
  host = document.createElement('div');
  document.body.appendChild(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await act(async () => {
    root = createRoot(host);
    root.render(<QueryClientProvider client={qc}><MemoryRouter initialEntries={['/pod']}>
      <PodRuntimeSection service="svc-a" pod="svc-a-pod-1" from={0} to={3600e9} range={{ preset: '1h' }} rangeParam="1h" />
    </MemoryRouter></QueryClientProvider>);
  });
  for (let i = 0; i < 10; i++) await act(async () => { await new Promise(r => setTimeout(r, 0)); });
  return host;
}
const card = (el: HTMLElement, sig: string) => el.querySelector(`[data-testid="pod-rt-${sig}"]`) as HTMLElement;

describe('PodRuntimeSection — Overview primitifi ve iki kolon (v0.10.2529)', () => {
  it('bütün kartlar tek iki kolonlu ızgarada, her biri CorePanelMulti', async () => {
    const el = await mount();
    const grid = el.querySelector('[data-testid="pod-rt-grid"]')!;
    expect(grid.classList.contains('ov-grid')).toBe(true);
    expect(grid.classList.contains('dtl-cols')).toBe(true);
    expect([...grid.children].map(c => c.getAttribute('data-testid')))
      .toEqual(['pod-rt-gc_time', 'pod-rt-heap_used', 'pod-rt-pool_queue', 'pod-rt-working_set']);
    expect(el.querySelectorAll('[data-testid="core-panel"]').length).toBe(4);
  });

  it('birimler: heap / working set IEC bayt, GC yüzde; başlıkta son değer', async () => {
    const el = await mount();
    const heap = card(el, 'heap_used');
    expect(heap.querySelector('[data-testid="core-panel"]')!.getAttribute('data-unit')).toBe('bytes');
    expect(heap.querySelector('[data-testid="core-panel"]')!.getAttribute('data-names')).toBe('eden,old');
    expect(heap.querySelector('[data-testid="pod-rt-value"]')!.textContent).toBe('1.00 GiB'); // 200 + 824 MiB
    const gc = card(el, 'gc_time');
    expect(gc.querySelector('[data-testid="core-panel"]')!.getAttribute('data-unit')).toBe('percent');
    expect(gc.querySelector('[data-testid="pod-rt-value"]')!.textContent).toBe('0.031%');
    expect(card(el, 'working_set').querySelector('[data-testid="core-panel"]')!.getAttribute('data-unit')).toBe('bytes');
    expect(card(el, 'pool_queue').querySelector('[data-testid="core-panel"]')!.getAttribute('data-unit')).toBe('short');
  });

  it('kaynak rozeti, Metrics bağlantısı, boş ve hata durumu korunur', async () => {
    m.empty.add('demo_pool_queue');
    m.fail.add('process_working_set_bytes');
    const el = await mount();
    for (const sig of ['gc_time', 'heap_used', 'pool_queue', 'working_set']) {
      expect(card(el, sig).querySelector('.badge')).not.toBeNull();
    }
    expect(card(el, 'pool_queue').querySelector('[data-testid="core-panel"]')!.getAttribute('data-empty')).not.toBe('');
    expect(card(el, 'pool_queue').querySelector('[data-testid="pod-rt-value"]')).toBeNull();
    expect(card(el, 'working_set').querySelector('[data-testid="core-panel"]')!.getAttribute('data-error')).not.toBe('');
    expect(m.panels.every(p => typeof p.onExpandClick === 'function')).toBe(true);
  });
});

describe('podRuntimeItems / podRuntimeHead (SAF)', () => {
  const res = { signal: 'heap_used', metric: 'm', kind: 'gauge', agg: 'avg', scale: 1 } as unknown as RuntimeResolvedSignal;
  it('ölçek uygulanır, null boşluk (NaN) kalır, ad grup anahtarından', () => {
    const items = podRuntimeItems([{ groupKey: ['g1'], points: [{ time: 1, value: 2 }, { time: 2, value: null as unknown as number }] }],
      { scale: 100, res }, 'fallback');
    expect(items[0].name).toBe('g1');
    expect(items[0].series[0].points[0].value).toBe(200);
    expect(Number.isNaN(items[0].series[0].points[1].value)).toBe(true);
  });
  it('başlık: son sonlu değerler toplanır; veri yoksa boş', () => {
    const it2 = (vals: number[]) => ({ name: 'x', series: [{ groupKey: ['x'], points: vals.map((v, i) => ({ time: i, value: v })) }] });
    expect(podRuntimeHead([it2([1, 512 * MiB, NaN]), it2([512 * MiB])], 'bytes', 'en')).toBe('1.00 GiB');
    expect(podRuntimeHead([it2([12.5])], 'percent', 'tr')).toBe('%12,5');
    expect(podRuntimeHead([it2([NaN])], 'short', 'en')).toBe('');
  });
});
