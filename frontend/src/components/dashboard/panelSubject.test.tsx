// @vitest-environment jsdom
//
// Pano değişkeni servis A'dan B'ye geçince ısı haritası ve ilk-N paneli A'nın verisini
// B'nin yanıtı gelene kadar göstermez; yalnız aralık değişince eski çizim yerinde bekler.
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Panel, TimeRange } from '@/lib/types';
import { PanelRenderer } from './PanelRenderer';

const m = vi.hoisted(() => ({ wait: [] as ((v: unknown) => void)[] }));
vi.mock('@/lib/api', () => {
  const pending = () => new Promise(r => { m.wait.push(r); });
  return { api: { metricHistogram: pending, spanMetricTopN: pending } };
});
vi.mock('../LatencyHeatmap', () => ({ LatencyHeatmap: () => <i data-testid="viz" /> }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root; let host: HTMLDivElement;
beforeEach(() => { m.wait = []; host = document.body.appendChild(document.createElement('div')); root = createRoot(host); });
afterEach(() => { act(() => root.unmount()); host.remove(); });

const HOUR: TimeRange = { preset: '1h' };
const DAY: TimeRange = { preset: '24h' };
const HEAT = {
  id: 'h', title: 'Isı', type: 'heatmap',
  config: { metricName: 'http.server.duration', service: '${service}', step: 60 },
} as unknown as Panel;
const TOP = {
  id: 't', title: 'İlk N', type: 'topn',
  config: { agg: 'count', groupBy: 'name', dsl: 'service.name = "${service}"' },
} as unknown as Panel;
const HEAT_DATA = { times: [1, 2], bounds: [10, 20], counts: [[1, 2, 0], [3, 1, 0]] };
const TOP_DATA = { series: [{ groupKey: ['GET /orders'], points: [{ time: 1, value: 5 }] }] };

const show = (panel: Panel, service: string, range: TimeRange) => act(async () => {
  root.render(<MemoryRouter><PanelRenderer panel={panel} range={range} vars={{ service }} /></MemoryRouter>);
});
const answer = (v: unknown) => act(async () => { m.wait.at(-1)!(v); });

describe.each([
  ['ısı haritası', HEAT, HEAT_DATA, () => host.querySelector('[data-testid="viz"]') !== null],
  ['ilk-N', TOP, TOP_DATA, () => host.textContent!.includes('GET /orders')],
] as const)('%s paneli', (_ad, panel, data, drawn) => {
  it('servis değişince eski servisin verisi hemen düşer', async () => {
    await show(panel, 'orders-api', HOUR);
    await answer(data);
    expect(drawn()).toBe(true);
    const sent = m.wait.length; // ısı haritası genişlik ölçülünce ikinci kez sorar
    await show(panel, 'payments-api', HOUR);
    expect(m.wait.length).toBeGreaterThan(sent);
    expect(drawn()).toBe(false);
    await answer(data);
    expect(drawn()).toBe(true);
  });
  it('yalnız aralık değişince eski veri kalır, meşgul görünür', async () => {
    await show(panel, 'orders-api', HOUR);
    await answer(data);
    const sent = m.wait.length;
    await show(panel, 'orders-api', DAY);
    expect(m.wait.length).toBeGreaterThan(sent);
    expect(drawn()).toBe(true);
    expect(host.querySelector('.soft-wait')!.getAttribute('aria-busy')).toBe('true');
  });
});
