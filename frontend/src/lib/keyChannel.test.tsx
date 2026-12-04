// @vitest-environment jsdom
// v0.10.2536 — Esc katmanı kanalı kısayol kaydı olmadan da kurulur (kromsuz
// /cosre kabuğunda Popover / Modal Esc'le kapanmıyordu: dinleyici yalnız
// useShortcuts içinde kuruluyordu ve o kabuk hiçbir kısayol bileşeni mount etmez).
import { describe, expect, it, vi } from 'vitest';
import { act, createElement } from 'react';
import { createRoot } from 'react-dom/client';
import { useEscLayer } from './escLayer';
import { useKeyChannel } from './keyboard';

const esc = () => document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));

function mount(hook: () => void): () => void {
  const el = document.createElement('div');
  document.body.appendChild(el);
  const root = createRoot(el);
  const C = () => { hook(); return null; };
  act(() => { root.render(createElement(C)); });
  return () => { act(() => { root.unmount(); }); el.remove(); };
}

describe('useKeyChannel', () => {
  it('kanal kurulmadan Esc katmana ulaşmaz; kurulunca en üst katmanı kapatır', () => {
    const onEsc = vi.fn();
    const dropLayer = mount(() => useEscLayer(true, onEsc));
    esc();
    expect(onEsc).not.toHaveBeenCalled();

    const dropChannel = mount(() => useKeyChannel());
    esc();
    expect(onEsc).toHaveBeenCalledTimes(1);

    dropLayer();
    esc();
    expect(onEsc).toHaveBeenCalledTimes(1);
    dropChannel();
  });
});
