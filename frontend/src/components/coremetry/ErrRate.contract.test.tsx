// @vitest-environment jsdom
import type { ReactElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ErrRate } from './ErrRate';
import { UnitValue, splitUnit } from './UnitValue';

const render = (el: ReactElement) => {
  const container = document.createElement('div');
  container.innerHTML = renderToStaticMarkup(el);
  return { container };
};
const cell = (pct: number) => render(<ErrRate pct={pct}>{`${pct}%`}</ErrRate>).container.firstElementChild as HTMLElement;

describe('ErrRate — renk yalnız sapan değerde', () => {
  it('≥5 dolu hap, ≥1 kalın uyarı metni, altı renksiz, 0 soluk', () => {
    expect(cell(5).className).toContain('bg-(--err-solid)');
    const warn = cell(1).className;
    expect(warn).toContain('text-(--warn)');
    expect(warn).not.toContain('bg-');
    expect(cell(0.99).className).not.toMatch(/text-\(|bg-/);
    expect(cell(0).className).toContain('text-(--text3)');
  });
  it('yan dolgu her durumda aynı: basamaklar alt alta gelir', () => {
    for (const p of [0, 0.4, 2, 40]) expect(cell(p).className).toContain('px-[7px]');
  });
});

describe('UnitValue — birim ayrı, metin aynı', () => {
  it('son boşluktan ayırır', () => {
    expect(splitUnit('1,24 s')).toEqual({ num: '1,24', unit: 's' });
    expect(splitUnit('1,2 bin')).toEqual({ num: '1,2', unit: 'bin' });
    expect(splitUnit('1.2K')).toEqual({ num: '1.2K', unit: '' });
  });
  it('kopyalanan metin değişmez; pad birimsiz değerde yer tutar', () => {
    expect(render(<UnitValue text="850 ms" />).container.textContent).toBe('850 ms');
    const bare = render(<UnitValue text="512" pad />).container;
    expect(bare.textContent).toBe('512');
    expect(bare.querySelector('.w-\\[19px\\]')).not.toBeNull();
    expect(render(<UnitValue text="512" />).container.querySelector('span')).toBeNull();
  });
});
