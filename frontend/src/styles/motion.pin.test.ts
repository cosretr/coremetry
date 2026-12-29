// motion.pin — açılır yüzey, çekmece ve sekme hareketi (styles/sadeControls.css "hareket"; sekme ve menü globals.css).
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const read = (f: string) => readFileSync(resolve(__dirname, f), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
const CSS = read('sadeControls.css');
const GLOBALS = read('globals.css');
const parse = (css: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map(m => ({ sel: m[1].trim(), body: m[2] }));
const rules = parse(CSS);
const globalRules = parse(GLOBALS);
const anim = (state: string) => new Set(rules
  .filter(r => r.sel.includes(`[data-state="${state}"]`) && r.body.includes('animation:'))
  .flatMap(r => [...r.body.matchAll(/animation: ([\w-]+)/g)].map(m => m[1])));

describe('hareket', () => {
  it('kapanış karesi açılıştan farklı adda (Radix aynı adda beklemeden söker)', () => {
    const open = anim('open'), closed = anim('closed');
    expect(open.size).toBeGreaterThan(0);
    expect(closed.size).toBeGreaterThan(0);
    expect([...closed].filter(n => open.has(n))).toEqual([]);
  });
  it('kısa: hiçbir süre 220 ms üstünde değil; kare adları tanımlı', () => {
    const moving = [...rules, ...globalRules].filter(r => r.body.includes('var(--ease-ui)') || /data-state="closed"/.test(r.sel));
    const ms = moving.flatMap(r => [...r.body.matchAll(/(\d+)ms/g)].map(m => Number(m[1])));
    expect(ms.length).toBeGreaterThan(6);
    expect(Math.max(...ms)).toBeLessThanOrEqual(220);
    for (const n of [...anim('open'), ...anim('closed')]) expect(GLOBALS).toContain(`@keyframes ${n} {`);
  });
  it('sekme ağırlığı seçili ve seçisizde aynı: yan sekmeler kaymaz', () => {
    const w = globalRules.filter(r => /^\.tab-strip > button(\.active)?$/.test(r.sel) && r.body.includes('font-weight'))
      .map(r => /font-weight: (\d+)/.exec(r.body)![1]);
    expect(w.length).toBe(2);
    expect(new Set(w).size).toBe(1);
  });
  it('azaltılmış harekette süreler sıfırlanır', () => {
    expect(GLOBALS).toMatch(/prefers-reduced-motion: reduce\) \{\s*\*, \*::before, \*::after \{\s*animation-duration: 0\.01ms !important;/);
  });
});
