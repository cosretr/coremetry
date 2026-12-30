// @vitest-environment jsdom
// Telefon genişliğinde odak grafiği: gerçek tuval genişliği okunur (400 tabanı grafiği
// kaydırıp kırpıyordu), yalnız bütün sütunlarla açılır, ötekilere sütun düğmeleri götürür.
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { TopologyFlowGraph } from './TopologyFlowGraph';
import type { ServiceMap } from '../lib/types';
import { readLegacyCss } from '../styles/legacyCss';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const data = {
  sampledFrom: 0, totalSpans: 0,
  nodes: ['f', 'c', 'a'].map(service => ({ service, spanCount: 10, errorRate: 0, env: service === 'a' ? 'uzun-ortam-adi-uzun-ortam-adi' : undefined })),
  edges: [['c', 'f'], ['f', 'a']].map(([caller, callee]) => ({ caller, callee, traceCount: 0, spanCount: 10, errorCount: 0, p99Ms: 5, rate: 1 })),
} as ServiceMap;
const columns = new Map([['f', 0], ['c', -1], ['a', 1]]);

let root: Root | null = null;
let host: HTMLDivElement;
function mount(width: number, pinned: string | null = null) {
  vi.stubGlobal('ResizeObserver', class {
    constructor(private cb: (e: { contentRect: { width: number } }[]) => void) {}
    observe() { this.cb([{ contentRect: { width } }]); }
    disconnect() {}
    unobserve() {}
  });
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, enabled: false } } });
  act(() => root!.render(
    <MemoryRouter><QueryClientProvider client={qc}>
      <TopologyFlowGraph data={data} focus="f" hoverNode={null} onHoverNode={() => {}} onSelectNode={() => {}}
        pinnedNode={pinned} dropMessaging={false} columns={columns} height={600} />
    </QueryClientProvider></MemoryRouter>));
}
/** pillerin tuvaldeki [sol, sağ] kenarı (soldan sağa) */
function pills(): [number, number][] {
  const m = /translate\((-?[\d.]+)px, .*scale\(([\d.]+)\)/.exec(host.querySelector<HTMLElement>('.topo-viewport')!.style.transform)!;
  const x = Number(m[1]), k = Number(m[2]);
  expect(k).toBe(1); // yazı küçülmez
  const w = parseFloat(host.querySelector<HTMLElement>('.topo')!.style.getPropertyValue('--pill'));
  return [...host.querySelectorAll<HTMLElement>('.topo-node')].map(e => parseFloat(e.style.left)).sort((a, b) => a - b)
    .map(cx => [x + cx - w / 2, x + cx + w / 2]);
}
const whole = (view: number) => pills().map(([a, b]) => (a >= 0 && b <= view ? 'tam' : b <= 0 || a >= view ? 'dışarıda' : 'yarım'));

afterEach(() => { act(() => root?.unmount()); host.remove(); vi.unstubAllGlobals(); });

describe('TopologyFlowGraph — dar tuval', () => {
  it('356 px: odak ve bağımlılıklar bütün; çağıranlara düğmeyle gidilir', () => {
    mount(356);
    expect(whole(356)).toEqual(['dışarıda', 'tam', 'tam']);
    const nav = [...host.querySelectorAll<HTMLButtonElement>('.topo-colnav > button')];
    expect(nav).toHaveLength(3);
    const pressed = () => nav.map(b => b.getAttribute('aria-pressed'));
    expect(pressed()).toEqual(['false', 'true', 'true']); // seçili = görünen sütun
    act(() => nav[0].click());
    expect(pressed()).toEqual(['true', 'true', 'false']);
    expect(whole(356)).toEqual(['tam', 'tam', 'dışarıda']);
    expect(host.querySelectorAll('.topo-zoomctl button')).toHaveLength(3);
  });
  it('sabitlenen uzun adlı pil genişleyip odağı tuvalin dışına itmez', () => {
    mount(356, 'a');
    expect(host.querySelector<HTMLElement>('.topo-node.pinned')!.style.width).toBe('');
    expect(whole(356)).toEqual(['dışarıda', 'tam', 'tam']);
  });
  it('dokunma: yatay sürükleme tuvalin, iki parmakla büyütme sayfanın', () => {
    expect(readLegacyCss()).toMatch(/\.topo\.pannable \{[^}]*touch-action: pan-y pinch-zoom;/);
  });
  it('geniş tuvalde sütun düğmesi yok, yakınlaştırma köşede', () => {
    mount(1160);
    expect(host.querySelector('.topo-colnav')).toBeNull();
    expect(host.querySelectorAll('.topo > .topo-zoomctl button')).toHaveLength(3);
    expect(whole(1160)).toEqual(['tam', 'tam', 'tam']);
  });
});
