// @vitest-environment jsdom
// Sade kabuk (dilim 2): başlık sayfa başına iner, hiçbir kontrol düşmez; bayrak kapalıyken DOM eski.
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

let narrow = false;
vi.hoisted(() => {
  window.matchMedia = ((q: string) => ({
    matches: false, media: q, addEventListener() {}, removeEventListener() {},
  })) as unknown as typeof window.matchMedia;
});
vi.mock('@/lib/useNarrow', async orig => ({ ...(await orig<object>()), useIsNarrow: () => narrow }));
vi.mock('./EnvPicker', () => ({ EnvPicker: () => <i data-testid="env" /> }));

import { Topbar } from './Topbar';
import { setSadeTry, syncSadeFlag } from '@/lib/theme';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  syncSadeFlag(false); // klasikten başlar; açılış setSadeTry ile
  narrow = false;
  vi.stubGlobal('fetch', vi.fn(() => Promise.reject(new Error('ağ yok'))));
  host = document.body.appendChild(document.createElement('div'));
  root = createRoot(host);
});
afterEach(() => {
  act(() => { root.unmount(); setSadeTry(false); });
  host.remove();
  vi.unstubAllGlobals();
});
const draw = () => act(() => root.render(
  <MemoryRouter>
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <Topbar title="Services" range={{ preset: '1h' }} onRangeChange={() => {}} envApplies />
    </QueryClientProvider>
  </MemoryRouter>));
const CONTROLS = ['.tb-search', '[data-testid="env"]', '.trp-btn', '.trp-zoom', '.rp', '.topbar-prefs'];

describe('Topbar — sade kabuk', () => {
  it('bayrak kapalı: başlık üst çubukta, sayfa başı yok', () => {
    draw();
    expect(host.querySelector('#topbar h1')?.textContent).toBe('Services');
    expect(host.querySelector('#page-head')).toBeNull();
  });

  it('açılınca anında geçer: tek h1 sayfa başında, bütün kontroller üst çubukta', () => {
    draw();
    act(() => setSadeTry(true));
    expect(document.documentElement.hasAttribute('data-sade-shell')).toBe(true);
    expect([...host.querySelectorAll('h1')].map(h => h.closest('#page-head') !== null)).toEqual([true]);
    for (const c of CONTROLS) expect(host.querySelectorAll(`#topbar ${c}`).length, c).toBe(1);
    expect(host.querySelector('.tb-more')).toBeNull();
    act(() => setSadeTry(false));
    expect(document.documentElement.hasAttribute('data-sade-shell')).toBe(false);
    expect(host.querySelector('#topbar h1')).not.toBeNull();
  });

  it('telefonda ortam, yenileme ve tercihler "⋯" içinde; arama ve zaman dışarıda; Esc kapatır', () => {
    narrow = true;
    act(() => setSadeTry(true));
    draw();
    const more = host.querySelector<HTMLDetailsElement>('.tb-more')!;
    for (const c of CONTROLS) {
      const el = host.querySelector(`#topbar ${c}`)!;
      expect(more.contains(el), c).toBe(!['.tb-search', '.trp-btn', '.trp-zoom'].includes(c));
    }
    more.open = true;
    act(() => { more.querySelector('summary')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); });
    expect(more.open).toBe(false);
    more.open = true;
    act(() => { document.body.dispatchEvent(new Event('pointerdown', { bubbles: true })); });
    expect(more.open).toBe(false);
  });
});
