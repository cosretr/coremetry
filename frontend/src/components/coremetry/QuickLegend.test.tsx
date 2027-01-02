// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QuickLegend, QUICK_LEGEND_MAX } from './QuickLegend';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
let root: Root | null = null; let host: HTMLDivElement;
const names = Array.from({ length: 11 }, (_, i) => `GET /api/v1/r${i}`);
function mount(p: Partial<Parameters<typeof QuickLegend>[0]> = {}) {
  host = document.createElement('div'); document.body.appendChild(host); root = createRoot(host);
  const f = { onPick: vi.fn(), onHover: vi.fn(), onMore: vi.fn() };
  act(() => root!.render(<QuickLegend names={names} fullNames={[]} vis={names.map(() => true)} namePrefix="/api/v1" swatch={() => null} {...f} {...p} />));
  return { f, btns: [...host.querySelectorAll('button')] };
}
afterEach(() => { act(() => root?.unmount()); host.remove(); });

describe('QuickLegend', () => {
  it('ilk 8 seri kısa adla, tam ad ipucunda; kalanı "+N" tabloyu açar', () => {
    const { f, btns } = mount();
    expect(btns).toHaveLength(QUICK_LEGEND_MAX + 1);
    expect([btns[0].textContent, btns[0].title]).toEqual(['GET /r0', 'GET /api/v1/r0']);
    expect(btns[8].textContent).toBe('+3');
    act(() => btns[8].click());
    expect(f.onMore).toHaveBeenCalledOnce();
  });
  it('tık yalnız o seriyi, Ctrl-tık gizle / göster ister; basılı durum yalnız ayıklanınca', () => {
    const { f, btns } = mount({ vis: names.map((_, i) => i === 1) });
    act(() => btns[1].click());
    act(() => { btns[2].dispatchEvent(new MouseEvent('click', { bubbles: true, ctrlKey: true })); });
    expect(f.onPick.mock.calls).toEqual([[1, false], [2, true]]);
    expect([btns[0], btns[1]].map(b => b.getAttribute('aria-pressed'))).toEqual(['false', 'true']);
  });
});
