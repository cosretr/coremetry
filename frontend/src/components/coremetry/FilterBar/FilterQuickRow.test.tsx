// @vitest-environment jsdom
//
// FilterQuickRow — hızlı süzgeç + Sütunlar tek satır (filtre çubuğu FAZ 3):
// sığmayan çip "+N ▾" menüsüne girer, satır sarmaz; dar ekranda gizleme yok.
import '@/test/radixJsdom';
import { describe, it, expect, afterEach, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { FilterQuickRow, fitCount, type QuickItem } from './FilterQuickRow';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let host: HTMLDivElement | null = null; let root: Root | null = null;
afterEach(() => { act(() => root?.unmount()); host?.remove(); root = null; host = null; document.body.innerHTML = ''; vi.restoreAllMocks(); });

describe('fitCount', () => {
  it('hepsi sığarsa hepsi; değilse "+N" payıyla baştan sığan', () => {
    expect(fitCount([100, 100, 100], 400)).toBe(3);
    expect(fitCount([100, 100, 100], 300, 50, 6)).toBe(2);
    expect(fitCount([100, 100, 100], 120, 50, 6)).toBe(0);
    expect(fitCount([100, 100], 0)).toBe(2); // ölçü yok (jsdom)
  });
});

function mount(items: QuickItem[], end?: React.ReactNode) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  act(() => root!.render(<FilterQuickRow label="Quick:" items={items} end={end} />));
}
const ITEMS = (fn: (k: string) => void): QuickItem[] => ['a = 1', 'b = 2', 'c = 3', 'd = 4'].map(l => ({ key: l, label: l, onSelect: () => fn(l) }));

describe('FilterQuickRow', () => {
  it('ölçü yokken hepsi görünür, "+N" yok; sağ yuva çizilir', () => {
    mount(ITEMS(() => {}), <button type="button">Columns ▾</button>);
    expect([...host!.querySelectorAll('[data-quick-chip]')].filter(b => !(b as HTMLElement).hidden)).toHaveLength(4);
    expect(host!.querySelector('.fb-quick-more')).toBeNull();
    expect(host!.querySelector('.fb-quick-end')!.textContent).toBe('Columns ▾');
  });

  it('sığmayanlar "+N ▾" menüsünde; menüden seçim aynı eylem', async () => {
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(100);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(270);
    const picked: string[] = [];
    mount(ITEMS(k => picked.push(k)));
    const shown = [...host!.querySelectorAll('[data-quick-chip]')].filter(b => !(b as HTMLElement).hidden).map(b => b.textContent);
    expect(shown).toEqual(['a = 1', 'b = 2']);
    const more = host!.querySelector('.fb-quick-more') as HTMLElement;
    expect(more.textContent).toBe('+2 ▾');
    act(() => { more.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, button: 0 })); });
    await act(async () => { await new Promise(r => setTimeout(r, 20)); });
    const items = [...document.querySelectorAll('[role="menuitem"]')] as HTMLElement[];
    expect(items.map(i => i.textContent)).toEqual(['c = 3', 'd = 4']);
    act(() => items[1].click());
    expect(picked).toEqual(['d = 4']);
  });

  it('dar ekranda (≤640) gizleme yok: satır kayar', () => {
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(100);
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(150);
    const mm = window.matchMedia;
    window.matchMedia = ((q: string) => ({ matches: q.includes('640'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
    try {
      mount(ITEMS(() => {}));
      expect(host!.querySelector('.fb-quick-more')).toBeNull();
      expect([...host!.querySelectorAll('[data-quick-chip]')].every(b => !(b as HTMLElement).hidden)).toBe(true);
    } finally { window.matchMedia = mm; }
  });
});
