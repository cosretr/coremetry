// @vitest-environment jsdom
// PodLinesCard — kartın etkileşimi sahte uPlot ile: dokunma, sabitlenen pod'un kartta
// olmaması, tema değişimi. Çizim motoru taklit; piksel = değer (y) ve kova × 10 (x).
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, useLocation } from 'react-router';
import type uPlot from 'uplot';
import { seriesPalette } from '@/lib/chartFmt';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

interface Panel { items: { name: string; color?: string; series: { points: { time: number; value: number | null }[] }[] }[]; onPlot: (u: uPlot) => void; onExpandClick: () => void }
const m = vi.hoisted(() => ({ last: null as unknown }));
vi.mock('@/components/chart/corePanelEntry', () => ({
  CorePanelMulti: (p: Record<string, unknown>) => {
    m.last = p;
    return <div data-testid="cpm">{p.headValue as ReactNode}{p.subline as ReactNode}{p.footer as ReactNode}</div>;
  },
}));
import { PodLinesCard } from './PodLinesCard';
import type { PodSeries } from './runtimePodReduce';

const panel = () => m.last as Panel;
const POD = (name: string, v: number, cluster?: string): PodSeries => ({ label: name, pod: name, cluster, points: [1, 2, 3].map(t => ({ time: t * 1e9, value: v })) });

/** Sahte grafik: y pikseli değerin kendisi, x pikseli kova × 10. */
function plot(p: Panel) {
  const root = document.createElement('div');
  const over = root.appendChild(document.createElement('div'));
  const cols = [...p.items].reverse().map(i => i.series[0].points.map(x => x.value));
  const cursor: { left: number; top: number; idx: number | null; event?: unknown } = { left: -10, top: -10, idx: null };
  const u = {
    root, over, cursor, hooks: {} as Record<string, ((u: unknown) => void)[]>, data: [[1, 2, 3], ...cols],
    valToPos: (v: number, axis: string) => (axis === 'x' ? (v - 1) * 10 : v),
    posToIdx: (x: number) => Math.max(0, Math.min(2, Math.round(x / 10))),
  };
  act(() => p.onPlot(u as unknown as uPlot));
  const frame = () => act(async () => { await new Promise(r => setTimeout(r, 30)); });
  return {
    move: async (x: number, y: number) => { Object.assign(cursor, { left: x, top: y, idx: u.posToIdx(x), event: {} }); u.hooks.setCursor.forEach(f => f(u)); await frame(); },
    /** Dokunma / basma: pointerdown imleç taşınmadan gelir. */
    tap: async (x: number, y: number) => {
      over.dispatchEvent(new MouseEvent('pointerdown', { clientX: x, clientY: y }));
      act(() => panel().onExpandClick());
      await frame();
    },
  };
}

let host: HTMLDivElement; let root: Root;
function Loc() { return <output data-testid="loc">{useLocation().search}</output>; }
async function mount(url: string, pods: PodSeries[]) {
  await act(async () => {
    root.render(<MemoryRouter initialEntries={[url]}>
      <PodLinesCard title="T" storageKey="t" service="orders" from={1} to={2} pods={pods} status="ready" smooth={false} summary={false} menu={[]} />
      <Loc />
    </MemoryRouter>);
  });
  for (let i = 0; i < 40 && !host.querySelector('[data-testid="cpm"]'); i++) await act(async () => { await new Promise(r => setTimeout(r, 10)); });
}
const rtpod = () => new URLSearchParams(host.querySelector('[data-testid="loc"]')!.textContent!).get('rtpod');
const sub = () => host.querySelector('[data-testid="rtp-sub"]')!.textContent;

beforeEach(() => {
  m.last = null;
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(null);
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
  document.documentElement.removeAttribute('data-theme');
  vi.restoreAllMocks();
});

const PODS = [POD('high', 90), POD('mid', 50), POD('low', 10)];

describe('PodLinesCard', () => {
  it('dokunma: imleç hiç gelmeden basılan yerin pod\'u sabitlenir; eski imleç konumu kullanılmaz', async () => {
    await mount('/s', PODS);
    const p = plot(panel());
    await p.tap(10, 88);
    expect(rtpod()).toBe('high');
    await p.tap(10, 88);
    expect(rtpod()).toBeNull();
    await p.move(10, 88);
    await p.tap(20, 12);
    expect(rtpod()).toBe('low');
  });

  it('sabitlenen pod kartta yoksa imleç en yakın pod\'u okur, tık onu sabitler', async () => {
    await mount('/s?rtpod=gone', PODS);
    const p = plot(panel());
    await p.move(10, 12);
    expect(sub()).toMatch(/^low ·/);
    await p.tap(10, 12);
    expect(rtpod()).toBe('low');
  });

  it('cluster\'sız sabit, cluster\'lı kartta aynı pod: tık bırakır', async () => {
    await mount('/s?rtpod=low', [POD('high', 90, 'c1'), POD('low', 10, 'c1')]);
    const p = plot(panel());
    await p.tap(10, 88);
    expect(rtpod()).toBeNull();
  });

  it('tema değişince çizgi ve lejant yeni paletten boyanır, yuva aynı kalır', async () => {
    const seen: string[] = [];
    for (const theme of ['light', 'dark'] as const) {
      if (theme === 'light') { document.documentElement.setAttribute('data-theme', theme); await mount('/s', PODS); }
      else await act(async () => { document.documentElement.setAttribute('data-theme', theme); await new Promise(r => setTimeout(r, 20)); });
      const pal = seriesPalette(theme);
      const colors = ['high', 'mid', 'low'].map(n => panel().items.find(i => i.name === n)!.color!);
      expect(colors).toEqual(pal.slice(0, 3));
      seen.push(colors[0], host.querySelector<HTMLElement>('.rtp-legend .rtp-swatch')!.style.background);
    }
    expect(seen[0]).not.toBe(seen[2]);
    expect(seen[1]).not.toBe(seen[3]);
  });
});
