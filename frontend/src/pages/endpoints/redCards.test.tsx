// @vitest-environment jsdom
//
// v0.10.2689 — Endpoint / Database / Dış API RED kartları tek davranış: tık ve
// ⋯ menüsü aynı seriyi Explore'da açar, eksen 0'dan, tek seride lejant yok.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import type { CorePanelMultiProps } from '@/components/chart/corePanelEntry';
import type { SpanMetricSeries } from '@/lib/types';

const m = vi.hoisted(() => ({ panels: new Map<string, unknown>() }));
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), useLang: () => 'en' as const }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: CorePanelMultiProps) => { m.panels.set(p.storageKey ?? '', p); return <div className="card" />; },
}));
vi.mock('@/components/LazyMount', () => ({ LazyMount: ({ children }: { children: React.ReactNode }) => <div>{children}</div> }));

import { MetricTile } from './MetricTile';
import { DatabaseTrendCards } from '@/pages/databases/detailSections';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const panel = (k: string) => m.panels.get(k) as CorePanelMultiProps;
const NOW = 1_800_000_000;
const ser = (name: string): SpanMetricSeries => ({ groupKey: [name], points: [{ time: NOW * 1e9, value: 5 }] });

let host: HTMLDivElement | null = null; let root: Root | null = null; let at = '';
function Where() { const l = useLocation(); at = l.pathname + l.search; return null; }
async function render(node: React.ReactNode) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  await act(async () => { root!.render(<MemoryRouter initialEntries={['/x']}>{node}<Where /></MemoryRouter>); });
  await act(async () => { await vi.dynamicImportSettled(); });
}
afterEach(() => { act(() => root?.unmount()); host?.remove(); m.panels.clear(); });

describe('RED kartları', () => {
  it('MetricTile: tık ve ⋯ satırı Explore adresine gider; tek seri lejantsız, 0 tabanlı', async () => {
    await render(<MetricTile label="Calls" storageKey="calls" series={[ser('calls')]} range={{ preset: '1h' }} exploreHref="/explore?q=1" />);
    const p = panel('endpoint-detail-calls');
    expect([p.zeroBase, p.hideLegend, !!p.loading]).toEqual([true, true, false]);
    expect(p.menuExtra?.map(a => a.label)).toEqual(['Open in Explore']);
    await act(async () => { p.onExpandClick!(); });
    expect(at).toBe('/explore?q=1');
  });
  it('MetricTile: adres yoksa tık yok; çok seride lejant var; ilk yükleme "veri yok" demez', async () => {
    await render(<><MetricTile label="L" storageKey="lat" series={[ser('avg ms'), ser('P99')]} /><MetricTile label="E" storageKey="e" series={[]} pending /></>);
    expect(panel('endpoint-detail-lat').onExpandClick).toBeUndefined();
    expect(panel('endpoint-detail-lat').hideLegend).toBe(false);
    expect(panel('endpoint-detail-e').loading).toBe(true);
  });
  it('Database: her kart kendi ölçülerini açar, süre kartının renk anahtarı görünür', async () => {
    await render(<DatabaseTrendCards pending={false} xRange={{ from: NOW - 3600, to: NOW }} exploreHref={a => `/explore?m=${a.join('.')}`}
      trend={{ bucketSec: 60, source: 's', points: [{ t: (NOW - 600) * 1e9, rps: 1, errorRate: 0, avgMs: 2, p50Ms: 1, p99Ms: 9 }] } as never} />);
    for (const [k, want] of [['calls', 'rate'], ['errors', 'error_rate'], ['duration', 'avg.p99']]) {
      const p = panel(`database-detail-${k}`);
      expect([p.zeroBase, p.hideLegend]).toEqual([true, k !== 'duration']);
      await act(async () => { p.onExpandClick!(); });
      expect(at).toBe(`/explore?m=${want}`);
    }
    expect(host!.querySelector('[data-testid="series-key"]')!.textContent).toBe('AvgP99');
  });
});
