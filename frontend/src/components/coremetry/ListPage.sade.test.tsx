// @vitest-environment jsdom
// Sade tema dilim 4 — kart düzeni ListPage'in kendisinde: yeni kabukta her liste tek kart alır,
// `card={false}` olan (Databases, Logs) kendi kartlarını çizer; klasikte sarmalayıcı YOK.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';

const shell = vi.hoisted(() => ({ on: false }));
vi.mock('@/lib/useSadeShell', () => ({ useSadeShell: () => shell.on }));
import { ListPage } from './ListPage';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
class NoopResizeObserver { observe() {} unobserve() {} disconnect() {} }
(globalThis as unknown as { ResizeObserver: unknown }).ResizeObserver = NoopResizeObserver;
window.matchMedia = ((q: string) => ({
  matches: false, media: q, onchange: null, addListener: () => {}, removeListener: () => {},
  addEventListener: () => {}, removeEventListener: () => {}, dispatchEvent: () => false,
})) as unknown as typeof window.matchMedia;

let host: HTMLDivElement | null = null;
let root: Root | null = null;
const cleanup = () => { act(() => root?.unmount()); host?.remove(); host = null; root = null; };
const render = (ui: React.ReactNode) => {
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
  act(() => root!.render(ui));
  return { container: host };
};

const page = (card?: boolean) => render(
  <ListPage card={card} search={<input aria-label="ara" />} resultInfo={<span>3 satır</span>} viewOptions={<button>Kolonlar</button>}>
    <table data-testid="t" />
  </ListPage>,
).container;

beforeEach(() => { shell.on = false; });
afterEach(cleanup);

describe('ListPage sade kart', () => {
  it('klasik kabukta sarmalayıcı yok, card verilse de DOM aynı', () => {
    const a = page().innerHTML;
    cleanup();
    expect(page(false).innerHTML).toBe(a);
    expect(a).not.toMatch(/data-lp-zone="cards?"/);
  });

  it('yeni kabukta sonuç satırı, görünüm düğmeleri ve tablo aynı kartta; süzgeç satırı dışında', () => {
    shell.on = true;
    const card = page().querySelector('[data-lp-zone="card"]')!;
    for (const s of ['[data-lp-slot="resultInfo"]', '[data-lp-slot="viewOptions"]', '[data-testid="t"]']) expect(card.querySelector(s), s).not.toBeNull();
    expect(card.querySelector('[data-lp-slot="search"]')).toBeNull();
  });

  it('card={false}: içerik aynı, tek kart çizilmez', () => {
    shell.on = true;
    const c = page(false);
    expect(c.querySelector('[data-lp-zone="card"]')).toBeNull();
    expect(c.querySelector('[data-lp-zone="cards"] [data-testid="t"]')).not.toBeNull();
  });
});
