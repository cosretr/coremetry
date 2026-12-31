// flameTones — alev grafiğinin üç tonu ve fark tonları her temada okunur ve
// birbirinden ayrılır: metin (--text) ≥4.5, tonlar aynı renk değil.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { diffColor } from '../lib/flameDiff';
import { SERIES_PALETTES } from '../lib/chartFmt';
import { THEME_IDS, type Theme } from '../lib/themeRegistry';
import { readLegacyCss } from './legacyCss';
import { contrastRatio, themeHex } from './themeBlocks';

const RAW = readLegacyCss();
const CSS = readFileSync(resolve(__dirname, '../components/flameGraph.css'), 'utf8');

function token(theme: Theme, name: string): string {
  const series = /^--series-(\d)$/.exec(name);
  return series ? SERIES_PALETTES[theme][Number(series[1]) - 1] : themeHex(RAW, theme, name);
}

/** `var(--x)` ya da `color-mix(in srgb, var(--a) N%, var(--b))` → hex. */
function solve(theme: Theme, value: string): string {
  const mix = /color-mix\(in srgb, var\((--[\w-]+)\) (\d+)%, var\((--[\w-]+)\)\)/.exec(value);
  if (!mix) return token(theme, /var\((--[\w-]+)\)/.exec(value)![1]);
  const [a, b] = [token(theme, mix[1]), token(theme, mix[3])];
  const w = Number(mix[2]) / 100;
  const ch = (h: string, i: number) => parseInt(h.slice(1 + i * 2, 3 + i * 2), 16);
  return '#' + [0, 1, 2].map(i => Math.round(ch(a, i) * w + ch(b, i) * (1 - w)).toString(16).padStart(2, '0')).join('');
}

const fills = [...CSS.matchAll(/fill: ([^;]+);/g)].map(m => m[1]).filter(v => v !== 'var(--text)');
const diffs = [0.6, 0.2, 0.06, 0, -0.06, -0.2, -0.6].map(diffColor);

describe('alev grafiği tonları', () => {
  it.each(THEME_IDS.map(t => [t]))('%s', theme => {
    expect(fills).toHaveLength(6);
    const bad = [...fills, ...diffs]
      .map(v => [v, contrastRatio(token(theme, '--text'), solve(theme, v))] as const)
      .filter(([, r]) => r < 4.5);
    expect(bad).toEqual([]);
    expect(new Set(fills.slice(0, 3).map(v => solve(theme, v))).size).toBe(3);
  });
});
