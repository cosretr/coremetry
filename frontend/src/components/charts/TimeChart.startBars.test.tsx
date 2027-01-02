// @vitest-environment jsdom
// Traces şeridinin çubukları gerçek uPlot yolundan (2027-01-01): başlangıçtan sağa, seçili
// aralık ekseninde, en az 2 px, dolmamış çubuk soluk. Kanvas yok; Path2D dikdörtgenleri kaydedilir.
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

type Rect = { x: number; w: number; h: number; fill: string };
let rects: Rect[] = [];
// Yuvarlak köşeli çubuk arcTo ile çizilir; köşelerin sınır kutusu kaydedilir.
class FakePath {
  r: number[][] = []; p: number[][] = [];
  rect(...a: number[]) { this.r.push(a); }
  moveTo(x: number, y: number) { this.p = [[x, y]]; }
  lineTo() {} arc() {}
  arcTo(x1: number, y1: number, x2: number, y2: number) { this.p.push([x1, y1], [x2, y2]); }
  closePath() {
    const xs = this.p.map(q => q[0]), ys = this.p.map(q => q[1]), x = Math.min(...xs), y = Math.min(...ys);
    this.r.push([x, y, Math.max(...xs) - x, Math.max(...ys) - y]);
  }
}

beforeEach(() => {
  rects = [];
  vi.stubGlobal('Path2D', FakePath);
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} });
  window.matchMedia ??= (() => ({ matches: false, addEventListener() {}, removeEventListener() {} })) as never;
  const state: Record<string, unknown> = {};
  const ctx = new Proxy(state, {
    get: (o, k) => (k === 'fill' ? (p?: FakePath) => p?.r?.forEach(([x, , w, h]) => rects.push({ x, w, h, fill: String(o.fillStyle) }))
      : k === 'measureText' ? () => ({ width: 20 }) : k in o ? o[k as string] : () => {}),
    set: (o, k, v) => { o[k as string] = v; return true; },
  });
  HTMLCanvasElement.prototype.getContext = (() => ctx) as never;
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get: () => 600 });
});
afterEach(() => { vi.unstubAllGlobals(); delete (HTMLElement.prototype as { clientWidth?: number }).clientWidth; });

it('çubuk kendi aralığında, uçlar kesilmez, tek hata görünür, dolmamış çubuk soluk', async () => {
  const { TimeChart } = await import('./TimeChart');
  const host = document.body.appendChild(document.createElement('div'));
  const root = createRoot(host);
  const times = Array.from({ length: 10 }, (_, i) => i * 60);
  await act(async () => {
    root.render(<TimeChart times={times} hideLegend yAxisLeft axisPx={12} barSize={0.62}
      xRange={{ from: 0, to: 600 }} startBars={{ partialSec: 540 }}
      series={[
        { key: 'total', label: 't', data: times.map(() => 10000), color: '#111111', type: 'bar' },
        { key: 'error', label: 'e', data: times.map((_, i) => (i === 3 ? 1 : 0)), color: '#222222', type: 'bar' },
      ]} />);
    await new Promise(r => setTimeout(r, 20));
  });
  const over = host.querySelector<HTMLElement>('.u-over')!;
  const left = parseFloat(over.style.left), width = parseFloat(over.style.width);
  const total = rects.filter(r => r.fill.startsWith('#111111'));
  expect(total).toHaveLength(10);
  const xs = total.map(r => r.x).sort((a, b) => a - b);
  xs.forEach((x, i) => expect(Math.abs(x - (left + (width * i) / 10))).toBeLessThanOrEqual(1));
  expect(Math.max(...total.map(r => r.x + r.w))).toBeLessThanOrEqual(left + width);
  expect(Math.max(...total.map(r => r.w))).toBeLessThanOrEqual(18);
  const pale = total.filter(r => r.fill === '#11111173');
  expect(pale.map(r => r.x)).toEqual([xs[9]]);
  const err = rects.filter(r => r.fill === '#222222' && r.h > 0);
  expect(err).toHaveLength(1);
  expect(err[0].h).toBeGreaterThanOrEqual(1);
  expect(Math.abs(err[0].x - xs[3])).toBeLessThanOrEqual(1);

  // Üzerine gelince: o çubuk tam renk, diğer toplamlar soluk, hata hep tam kırmızı; çıkınca eski hâl.
  const move = async (x: number, type = 'mousemove') => {
    rects = [];
    await act(async () => {
      over.dispatchEvent(new MouseEvent(type, { bubbles: true, clientX: x, clientY: 20 }));
      await new Promise(r => setTimeout(r, 40));
    });
    return rects.filter(r => r.fill.startsWith('#111111'));
  };
  const hover = await move(width * 0.55);
  expect(hover.filter(r => r.fill === '#111111').map(r => r.x)).toEqual([xs[5]]);
  expect(hover.filter(r => r.fill === '#11111166')).toHaveLength(9);
  expect(rects.filter(r => r.fill.startsWith('#222222')).every(r => r.fill !== '#22222266')).toBe(true);
  act(() => root.unmount());
  host.remove();
});
