// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { useKept } from './useKept';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;
let kept: ReturnType<typeof useKept<string>>;
function Probe({ id }: { id: string }) { kept = useKept<string>(id); return null; }
const show = (id: string) => act(() => root.render(<Probe id={id} />));

beforeEach(() => { root = createRoot(document.createElement('div')); });
afterEach(() => act(() => root.unmount()));

describe('useKept', () => {
  it('aynı konuda yeni okuma sürerken eski veri kalır, busy söyler', () => {
    show('checkout');
    act(() => kept.begin().done('eski'));
    let run!: ReturnType<typeof kept.begin>;
    act(() => { run = kept.begin(); });
    expect([kept.data, kept.busy]).toEqual(['eski', true]);
    act(() => run.done('yeni'));
    expect([kept.data, kept.busy]).toEqual(['yeni', false]);
  });
  it('konu değişince önceki konunun verisi AYNI render\'da düşer', () => {
    show('checkout');
    act(() => kept.begin().done('checkout satırları'));
    show('cart');
    expect(kept.data).toBeUndefined();
  });
  it('geç gelen eski yanıt yazılmaz', () => {
    show('checkout');
    let first!: ReturnType<typeof kept.begin>; let second!: ReturnType<typeof kept.begin>;
    act(() => { first = kept.begin(); second = kept.begin(); });
    act(() => second.done('yeni'));
    act(() => first.done('eski'));
    expect(kept.data).toBe('yeni');
  });
  it('hata eski veriyi örtmez: null; yeniden denerken yükleniyor', () => {
    show('checkout');
    act(() => kept.begin().done('eski'));
    act(() => kept.begin().done(null));
    expect([kept.data, kept.busy]).toEqual([null, false]);
    act(() => { kept.begin(); });
    expect([kept.data, kept.busy]).toEqual([undefined, false]);
  });
  it('iptal edilen okuma busy bırakmaz', () => {
    show('checkout');
    act(() => kept.begin().done('eski'));
    act(() => kept.begin().cancel());
    expect([kept.data, kept.busy]).toEqual(['eski', false]);
  });
});
