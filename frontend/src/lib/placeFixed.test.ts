// @vitest-environment jsdom
//
// v0.10.2680 — operatör-raporlu (VDI): Sütunlar menüsü düğmenin yanında değil
// pencerenin sol üstünde ya da pencere dışında açılıyordu (placeFixed.ts).
import { describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { placeFixed } from './placeFixed';

/** Tarayıcı taklidi: geçiş açıkken aynı karedeki ölçüm ESKİ yeri döndürür;
 *  `off` = `fixed`i yakalayan atanın kayması. */
function surface(off = { x: 0, y: 0 }) {
  const el = document.createElement('div');
  let shown = { left: 0, top: 0 };
  const settle = () => { shown = { left: parseFloat(el.style.left) || 0, top: parseFloat(el.style.top) || 0 }; };
  vi.spyOn(el, 'getBoundingClientRect').mockImplementation(() => {
    const off0 = el.style.getPropertyValue('transition').startsWith('none') && el.style.getPropertyPriority('transition') === 'important';
    if (off0) settle();
    return new DOMRect(shown.left + off.x, shown.top + off.y, 320, 260);
  });
  return { el, at: () => { settle(); return { left: shown.left + off.x, top: shown.top + off.y }; } };
}

describe('placeFixed', () => {
  it('"hareketi azalt" kipinde hedefe koyar; yeniden yerleşmede de oynamaz', () => {
    const s = surface();
    for (let i = 0; i < 3; i++) {
      placeFixed(s.el, { left: 1180, top: 440 });
      expect(s.at()).toEqual({ left: 1180, top: 440 });
    }
  });

  it('fixed\'i yakalayan ata varken düzeltme sürer', () => {
    const s = surface({ x: 200, y: 50 });
    placeFixed(s.el, { left: 600, top: 300 });
    expect(s.at()).toEqual({ left: 600, top: 300 });
  });

  it('yaz-ölç-düzelt yalnız burada: Popover ve HeadMenu ortak yolu kullanır', () => {
    for (const f of ['Popover.tsx', 'DataTable/HeadMenu.tsx']) {
      const src = readFileSync(resolve(__dirname, '../components/ui', f), 'utf8');
      expect(src, f).toContain('placeFixed(');
      expect(src, f).not.toMatch(/style\.(left|top) =/);
    }
  });

  it('Sütunlar listesi yatay kaymaz (uzun ad kısalır)', () => {
    const css = readFileSync(resolve(__dirname, '../styles/globals.css'), 'utf8');
    const rule = /\.colpick-list \{([^}]*)\}/.exec(css)?.[1] ?? '';
    expect(rule).toContain('grid-template-columns: minmax(0, 1fr)');
    expect(rule).toContain('overflow-x: hidden');
  });
});
