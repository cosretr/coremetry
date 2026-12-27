// @vitest-environment jsdom
// WindowedRows — operatör 2026-12-27: 2000'den fazla host'ta yalnız görünen satırlar çizilir.
import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { WindowedRows, WINDOW_FROM } from './WindowedRows';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;

let el: HTMLDivElement;
let root: Root;
const VIEW = 720;
const scrollTo = vi.fn();
beforeEach(() => {
  el = document.createElement('div');
  el.id = 'content';
  document.body.appendChild(el);
  Object.defineProperty(el, 'offsetHeight', { value: VIEW });
  Object.defineProperty(el, 'scrollHeight', { value: 100_000 });
  Object.defineProperty(el, 'clientHeight', { value: VIEW });
  el.scrollTo = scrollTo as unknown as typeof el.scrollTo;
  // jsdom yerleşim yapmaz: tablo sayfanın başında, kaydırınca yukarı kayar.
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    return { top: this === el ? 0 : -el.scrollTop, height: 0 } as DOMRect;
  });
  root = createRoot(el);
});
afterEach(() => { act(() => root.unmount()); el.remove(); vi.restoreAllMocks(); scrollTo.mockReset(); });

const names = (n: number) => Array.from({ length: n }, (_, i) => `host-${i}`);
const draw = (n: number, selected?: number) => act(() => {
  root.render(
    <table>
      <WindowedRows rows={names(n)} rowKey={r => r} rowHeight={36} selected={selected}>
        {(r, i, windowed) => <tr key={r} data-row-idx={i} data-windowed={windowed}><td>{r}</td></tr>}
      </WindowedRows>
    </table>,
  );
});
const drawn = () => [...el.querySelectorAll<HTMLElement>('tr[data-row-idx]')];
const spacers = () => [...el.querySelectorAll<HTMLElement>('tr[aria-hidden]')].reduce((h, r) => h + parseFloat(r.style.height), 0);

describe('WindowedRows', () => {
  it('kısa liste olduğu gibi çizilir', () => {
    draw(WINDOW_FROM);
    expect(drawn()).toHaveLength(WINDOW_FROM);
    expect(drawn()[0].dataset.windowed).toBe('false');
    expect(spacers()).toBe(0);
  });

  it('uzun listede yalnız görünen satırlar durur, sayfa boyu değişmez', () => {
    draw(2500);
    expect(drawn().length).toBeLessThan(60);
    expect(drawn()[0].textContent).toBe('host-0');
    expect(spacers() + drawn().length * 36).toBe(2500 * 36);
  });

  it('kaydırınca o yerin satırları gelir', () => {
    draw(2500);
    act(() => { el.scrollTop = 36_000; el.dispatchEvent(new Event('scroll')); });
    const at = drawn().map(r => Number(r.dataset.rowIdx));
    expect(at).toContain(1000);
    expect(at).not.toContain(0);
    expect(spacers() + drawn().length * 36).toBe(2500 * 36);
  });

  it('liste uzayıp pencereye geçince sayfa başa atlamaz', () => {
    draw(WINDOW_FROM);
    scrollTo.mockClear();
    act(() => { el.scrollTop = 1800; el.dispatchEvent(new Event('scroll')); });
    draw(2500);
    expect(scrollTo.mock.calls.every(([to]) => to.top === 1800)).toBe(true);
    expect(drawn().map(r => Number(r.dataset.rowIdx))).toContain(50);
  });

  it('klavye çizilmemiş satıra atlarsa oraya kaydırır, çizilmiş satırda dokunmaz', () => {
    draw(2500, 3);
    scrollTo.mockClear(); // kaydırıcıya bağlanma çağrısı: sayfa olduğu yerde kalır
    draw(2500, 4);
    expect(scrollTo).not.toHaveBeenCalled();
    draw(2500, 2499);
    expect(scrollTo).toHaveBeenCalled();
  });
});
