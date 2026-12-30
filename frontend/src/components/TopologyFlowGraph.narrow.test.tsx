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

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const data = {
  sampledFrom: 0, totalSpans: 0,
  nodes: ['f', 'c', 'a'].map(service => ({ service, spanCount: 10, errorRate: 0 })),
  edges: [['c', 'f'], ['f', 'a']].map(([caller, callee]) => ({ caller, callee, traceCount: 0, spanCount: 10, errorCount: 0, p99Ms: 5, rate: 1 })),
} as ServiceMap;
const columns = new Map([['f', 0], ['c', -1], ['a', 1]]);

let root: Root | null = null;
let host: HTMLDivElement;
function mount(width: number) {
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
        dropMessaging={false} columns={columns} height={600} />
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
    act(() => nav[0].click());
    expect(whole(356)).toEqual(['tam', 'tam', 'dışarıda']);
    expect(host.querySelectorAll('.topo-zoomctl button')).toHaveLength(3);
  });
  it('geniş tuvalde sütun düğmesi yok, yakınlaştırma köşede', () => {
    mount(1160);
    expect(host.querySelector('.topo-colnav')).toBeNull();
    expect(host.querySelectorAll('.topo > .topo-zoomctl button')).toHaveLength(3);
    expect(whole(1160)).toEqual(['tam', 'tam', 'tam']);
  });
});
