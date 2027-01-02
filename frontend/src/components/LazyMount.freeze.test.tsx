// v1.0.63: otomatik yenileme, ekranda olmayan grafikler için sorgu attırmaz.
// @vitest-environment jsdom
import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { LazyMount } from './LazyMount';

type Cb = (e: { isIntersecting: boolean }[]) => void;
let live: Cb[] = [];
beforeEach(() => {
  live = [];
  vi.stubGlobal('IntersectionObserver', class {
    cb: Cb;
    constructor(cb: Cb) { this.cb = cb; }
    observe() { live.push(this.cb); }
    disconnect() { live = live.filter(c => c !== this.cb); }
  });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const seen = (v: boolean) => act(() => { [...live].forEach(cb => cb([{ isIntersecting: v }])); });

function setup(freezeOffscreen: boolean) {
  const spy = vi.fn();
  const Child = ({ to }: { to: number }) => { spy(to); return <span>{to}</span>; };
  const ui = (to: number) => <LazyMount freezeOffscreen={freezeOffscreen}><Child to={to} /></LazyMount>;
  const r = render(ui(1));
  return { spy, r, tick: (to: number) => r.rerender(ui(to)) };
}

it('ekran dışındaki panel yeni aralığı almaz, görününce son aralığı alır', () => {
  const { spy, r, tick } = setup(true);
  expect(spy).not.toHaveBeenCalled();
  seen(true);
  expect(r.container.textContent).toBe('1');
  seen(false);
  tick(2); tick(3);
  expect(r.container.textContent).toBe('1');
  expect(spy).not.toHaveBeenCalledWith(3);
  seen(true);
  expect(r.container.textContent).toBe('3');
  expect(spy).not.toHaveBeenCalledWith(2);
});

it('görünen panel her yenilemede güncellenir', () => {
  const { r, tick } = setup(true);
  seen(true); tick(2);
  expect(r.container.textContent).toBe('2');
});

it('seçenek verilmeyince eski davranış: bağlanan panel hep güncellenir', () => {
  const { r, tick } = setup(false);
  seen(true); seen(false); tick(2);
  expect(r.container.textContent).toBe('2');
});
