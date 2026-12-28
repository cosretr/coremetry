// @vitest-environment jsdom
// Telefonda beş görünüm düğmesi ekrandan taşıyordu ve "Diğer" menüsü görünmüyordu.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { VizRail } from './VizRail';
import type { ExploreViz } from './model';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
afterEach(() => vi.unstubAllGlobals());

async function render(narrow: boolean, value: ExploreViz) {
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: narrow, media: q, addEventListener() {}, removeEventListener() {} }));
  const host = document.createElement('div');
  const root = createRoot(host);
  await act(async () => { root.render(<VizRail value={value} onChange={() => {}} />); });
  const out = { tabs: host.querySelectorAll('[role="radio"]').length, more: [...host.querySelectorAll('button')].at(-1)?.textContent };
  await act(async () => { root.unmount(); });
  return out;
}

describe('VizRail', () => {
  it('geniş ekranda beş, telefonda üç düğme', async () => {
    expect((await render(false, 'line')).tabs).toBe(5);
    expect((await render(true, 'line')).tabs).toBe(3);
  });
  it('telefonda menüye inen görünüm seçiliyse adı düğmede yazar', async () => {
    expect((await render(true, 'heatmap')).more).toMatch(/Heatmap|Isı haritası/);
    expect((await render(false, 'heatmap')).more).toMatch(/More|Diğer/);
  });
});
