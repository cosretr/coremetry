// v1.0.63: otomatik yenileme, ekranda olmayan grafikler için sorgu attırmaz.
// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { LazyMount } from './LazyMount';

type Cb = (e: { isIntersecting: boolean }[]) => void;
let live: Cb[] = [];
let root: Root;
let container: HTMLDivElement;
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  container = document.createElement('div');
  root = createRoot(container);
  live = [];
  vi.stubGlobal('IntersectionObserver', class {
    cb: Cb;
    constructor(cb: Cb) { this.cb = cb; }
    observe() { live.push(this.cb); }
    disconnect() { live = live.filter(c => c !== this.cb); }
  });
});
afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals(); });

const seen = (v: boolean) => act(() => { [...live].forEach(cb => cb([{ isIntersecting: v }])); });

function setup(freezeOffscreen: boolean) {
  const spy = vi.fn();
  const Child = ({ to }: { to: number }) => { spy(to); return <span>{to}</span>; };
  const ui = (to: number) => <LazyMount freezeOffscreen={freezeOffscreen}><Child to={to} /></LazyMount>;
  const tick = (to: number) => act(() => root.render(ui(to)));
  tick(1);
  return { spy, tick };
}

it('ekran dışındaki panel yeni aralığı almaz, görününce son aralığı alır', () => {
  const { spy, tick } = setup(true);
  expect(spy).not.toHaveBeenCalled();
  seen(true);
  expect(container.textContent).toBe('1');
  seen(false);
  tick(2); tick(3);
  expect(container.textContent).toBe('1');
  expect(spy).not.toHaveBeenCalledWith(3);
  seen(true);
  expect(container.textContent).toBe('3');
  expect(spy).not.toHaveBeenCalledWith(2);
});

it('görünen panel her yenilemede güncellenir', () => {
  const { tick } = setup(true);
  seen(true); tick(2);
  expect(container.textContent).toBe('2');
});

it('seçenek verilmeyince eski davranış: bağlanan panel hep güncellenir', () => {
  const { tick } = setup(false);
  seen(true); seen(false); tick(2);
  expect(container.textContent).toBe('2');
});
