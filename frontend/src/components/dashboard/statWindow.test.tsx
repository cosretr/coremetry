// @vitest-environment jsdom
// Stat / gösterge: dolmamış son dilim büyük sayı olmaz, fark iki dönemin ortalamasıdır.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { statWindow } from './statWindow';

const MIN = 60e9;
const NOW = 1_700_000_000e9; // dakikanın ortası: son dilim dolmamış
const at = (i: number, value: number) => ({ time: Math.floor(NOW / MIN) * MIN - i * MIN, value });
// 0 = dolmakta olan dakika; 1–9 bu dönem; 10–20 önceki dönem.
const SERIES = [at(0, 18), ...Array.from({ length: 9 }, (_, i) => at(i + 1, 130)), ...Array.from({ length: 10 }, (_, i) => at(i + 10, 140))];
const FROM = NOW - 10 * MIN;

const api = vi.hoisted(() => ({ spanMetric: vi.fn() }));
vi.mock('@/lib/api', () => ({ api }));
vi.mock('@/lib/utils', async orig => ({ ...(await orig<typeof import('@/lib/utils')>()), timeRangeToNs: () => ({ from: FROM, to: NOW }) }));
import { PanelRenderer } from './PanelRenderer';
import type { Panel } from '@/lib/types';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null;
afterEach(() => { if (root) act(() => root!.unmount()); root = null; document.body.innerHTML = ''; });
async function show(type: 'stat' | 'gauge', thresholds?: { value: number; color: 'green' | 'red' }[]) {
  api.spanMetric.mockResolvedValue([{ groupKey: [], points: SERIES }]);
  const host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  const panel = { id: 'p', type, title: '', width: 1, config: { source: 'spanmetric', span: { agg: 'rate' }, unit: 'rps', thresholds, max: 200 } } as unknown as Panel;
  await act(async () => { root!.render(<PanelRenderer panel={panel} range={{ preset: '15m' }} />); });
  return host;
}

describe('statWindow', () => {
  it('son TAM dilim; dolmamış dilim ne sayıya ne ortalamaya girer', () => {
    const w = statWindow(SERIES, FROM, NOW);
    expect(w).toMatchObject({ value: 130, fullStepSec: 60, avg: 130 });
    expect(w.prior).toBe(140);
    expect(w.points).toHaveLength(10); // küçük grafik aynı kalır
  });
  it('tam dolan dilim sayılır', () => {
    expect(statWindow([at(2, 1), at(1, 2), at(0, 3)], FROM, at(0, 0).time + MIN).value).toBe(3);
  });
  it('pencerede tek dilim varsa o gösterilir, "tam" denmez', () => {
    expect(statWindow([at(0, 7)], FROM, NOW)).toMatchObject({ value: 7, fullStepSec: null, prior: null });
  });
  it('veri kesilmişse son değer "son tam dakika" diye sunulmaz', () => {
    expect(statWindow([at(8, 4), at(7, 5)], FROM, NOW)).toMatchObject({ value: 5, fullStepSec: null });
  });
  it('boş', () => expect(statWindow([], FROM, NOW)).toMatchObject({ value: null, avg: null, prior: null }));
});

describe('kutular', () => {
  it('stat: son tam dakika + iki dönemin ortalaması; sahte düşüş yok', async () => {
    const el = await show('stat');
    expect([...el.querySelectorAll('div')].find(d => d.style.fontSize === '42px')!.textContent).toContain('130');
    expect(el.textContent).toContain('last full minute');
    expect(el.textContent).toMatch(/avg 130\D.*previous 140\D.*▼ -7\.1%/);
    expect(el.textContent).not.toContain('18');
  });
  it('gösterge: aynı kural, eşik gösterilen sayıya göre', async () => {
    const el = await show('gauge', [{ value: 0, color: 'green' }, { value: 100, color: 'red' }]);
    const big = [...el.querySelectorAll('div')].find(d => d.style.fontSize === '28px')!;
    expect(big.textContent).toContain('130');
    expect(big.style.color).toContain('err');
  });
});
