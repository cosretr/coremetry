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
import { REST_COLOR } from './podLines';
import type { RtMode } from './runtimeHeapView';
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
async function mount(url: string, pods: PodSeries[], mode: RtMode = 'lines', more: Partial<Parameters<typeof PodLinesCard>[0]> = {}) {
  await act(async () => {
    root.render(<MemoryRouter initialEntries={[url]}>
      <PodLinesCard title="T" storageKey="t" service="orders" from={1} to={2} pods={pods} status="ready" smooth={false} mode={mode} menu={[]} {...more} />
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

  it('"N other pods" tıklanır ve kartın pod listesini açar; örnek çizgi grafikteki çizgiyle aynı renkte', async () => {
    await mount('/s', [...PODS, POD('rest-a', 5), POD('rest-b', 4)]);
    const rest = host.querySelector<HTMLButtonElement>('[data-testid="rtp-rest"]')!;
    expect(rest.tagName).toBe('BUTTON');
    expect(rest.textContent).toBe('2 other pods');
    expect(rest.getAttribute('aria-label')).toBe('2 other pods, open the pod list');
    expect(panel().items.filter(i => i.name.startsWith('rest-')).map(i => i.color)).toEqual([REST_COLOR, REST_COLOR]);
    expect(rest.querySelector<HTMLElement>('.rtp-swatch')!.style.background).toBe(REST_COLOR);
    expect(host.querySelector('[data-testid="rtp-list"]')?.textContent).toBe('List 5 pods');
    expect(document.querySelector('[data-testid="rtp-pod-list"]')).toBeNull();
    await act(async () => { rest.click(); });
    const list = document.querySelector('[data-testid="rtp-pod-list"]')!;
    expect(list.textContent).toContain('rest-a');
    expect(list.textContent).toContain('rest-b');
  });

  it('soluk pod\'un üstüne gelince adı okunur', async () => {
    await mount('/s', [...PODS, POD('rest-a', 5)]);
    await plot(panel()).move(10, 4);
    expect(sub()).toMatch(/^rest-a ·/);
  });
});

// 2026-12-31 (operatör: "hâlâ kötü grafikler", 39 pod) — varsayılan bant görünümü.
describe('PodLinesCard bant görünümü', () => {
  const MANY = Array.from({ length: 21 }, (_, i) => POD(`p${i}`, 100 + i * 5)); // 100..200, ortanca 150
  const thr = () => (panel() as unknown as { thresholds?: { value: number }[] }).thresholds;
  const names = () => panel().items.map(i => i.name);
  const limit = (value: number) => [{ label: 'limit', ceiling: true, dashed: true, points: [1, 2, 3].map(t => ({ time: t * 1e9, value })) }];

  it('21 pod: en yüksek, ortanca ve %10–%90 bandı; öteki pod\'lar çizilmez', async () => {
    await mount('/s', MANY, 'band');
    expect(names()).toEqual(['Median', 'p20', 'Most pods, upper edge', 'Most pods, lower edge']);
    const v = (n: string) => panel().items.find(i => i.name === n)!.series[0].points[0].value;
    expect([v('Most pods, lower edge'), v('Median'), v('Most pods, upper edge')]).toEqual([110, 150, 190]);
    expect(sub()).toContain('Highest p20, 1.3× the median');
    expect(host.querySelector('[data-testid="rtp-list"]')?.textContent).toBe('List 21 pods');
    expect(host.querySelector('[data-testid="rtp-most"]')?.textContent).toBe('Most pods');
  });

  it('uzaktaki eşik ve sınır çizilmez, yazılır; yaklaşınca çizilir', async () => {
    await mount('/s', MANY, 'band', { threshold: 2000, extra: limit(419) });
    expect(thr()).toBeUndefined();
    expect(names()).not.toContain('limit');
    expect(sub()).toContain('Threshold 2,000, far off');
    expect(sub()).toContain('Limit 419, far off');
    await mount('/s', MANY, 'band', { threshold: 220, extra: limit(250) });
    expect(thr()?.[0].value).toBe(220);
    expect(names()).toContain('limit');
    expect(sub()).toMatch(/Threshold 220$/);
  });

  it('pencerede eşiği aşıp düşen pod kırmızı çizgiyle kalır', async () => {
    const spike: PodSeries = { label: 'spike', pod: 'spike', points: [100, 300, 100].map((value, i) => ({ time: (i + 1) * 1e9, value })) };
    await mount('/s', [...MANY, spike], 'band', { threshold: 250 });
    expect(panel().items.find(i => i.name === 'spike')?.color).toBe('var(--err)');
    expect(names()).toContain('p20');
  });

  it('sabitlenen pod ayrı çizgi olur, başlıkta okunur; bırakılınca kalkar', async () => {
    await mount('/s?rtpod=p3', MANY, 'band');
    expect(names()).toContain('p3');
    expect(sub()).toMatch(/^p3 ·/);
    const u = plot(panel());
    await u.tap(10, 115);
    expect(rtpod()).toBeNull();
    expect(names()).not.toContain('p3');
  });

  it('sütun eşlemesi bant kenarlarıyla kaymaz: imleçte en yüksek pod okunur', async () => {
    await mount('/s', MANY, 'band');
    await plot(panel()).move(10, 199);
    expect(sub()).toMatch(/^p20 ·/);
    expect(host.querySelector('[data-testid="rtp-value"]')?.textContent).toBe('200');
  });
});
