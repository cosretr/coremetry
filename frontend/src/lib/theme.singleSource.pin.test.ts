import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { resolve, join } from 'node:path';
import { stripTsComments } from '../styles/zLayers.test';
import { DEFAULT_THEME, readTheme, currentTheme, isLightTheme } from './theme';
import { CLASSIC_DEFAULT_THEME, CLASSIC_DEFAULT_THEME_MARKER, DEFAULT_THEME_MARKER, THEME_COLORS_MARKER, renderDefaultTheme } from './themeDefault';
import { THEME_REGISTRY, THEME_IDS } from './themeRegistry';

// theme.singleSource.pin — v0.10.1610 (shadcn Faz 1 R3, plan §2.4 + §12).
// Varsayılan tema eskiden dört yerde literal yaşıyordu (index.html
// özniteliği, açılış betiğinin iki geri dönüşü, theme.ts) ve iki okuyucu
// kendi geri dönüşünü taşıyordu (chartFmt: dark, dataFrame: light). Artık:
// değer lib/themeDefault.ts DEFAULT_THEME, okuyucu lib/theme.ts
// readTheme/currentTheme, index.html yer tutucuyu Vite eklentisi doldurur.
const FE = resolve(__dirname, '..', '..');
const SRC = resolve(FE, 'src');

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(ts|tsx)$/.test(p) && !p.includes('.' + 'test' + '.')) out.push(p);
  }
  return out;
}

describe('tema varsayılanı tek kaynak', () => {
  it("<html data-theme>'i yalnız lib/theme.ts okur", () => {
    const readers = walk(SRC)
      .filter(p => /getAttribute\(\s*['"`]data-theme['"`]\s*\)|dataset\.theme\b/.test(stripTsComments(readFileSync(p, 'utf8'))))
      .map(p => p.slice(SRC.length + 1));
    expect(readers).toEqual(['lib/theme.ts']);
  });

  it('index.html literal tema taşımaz; üç yer tutucu (öznitelik + iki geri dönüş)', () => {
    const raw = readFileSync(resolve(FE, 'index.html'), 'utf8');
    expect(raw.split(DEFAULT_THEME_MARKER).length - 1).toBe(3);
    expect(raw).toContain(`<html lang="en" data-theme="${DEFAULT_THEME_MARKER}">`);
    const ids = THEME_IDS.join('|');
    expect(raw).not.toMatch(new RegExp(`<html[^>]*data-theme="(${ids})"`));
    expect(raw).not.toMatch(new RegExp(`t = '(${ids})';`));
    // v0.10.1847 — açılış betiği tema kimliği / renk taşımaz; haritalar kayıttan.
    expect(raw).not.toMatch(new RegExp(`(${ids}): '#`));
    expect(raw).not.toMatch(new RegExp(`t !== '(${ids})'`));
    const html = renderDefaultTheme(raw);
    expect(html).toContain(`<html lang="en" data-theme="${DEFAULT_THEME}">`);
    expect(html).toContain(`t = on ? '${DEFAULT_THEME}' : '${CLASSIC_DEFAULT_THEME}';`);
    expect(html).toContain(`t = '${DEFAULT_THEME}';`);
    expect(html).not.toContain(CLASSIC_DEFAULT_THEME_MARKER);
    expect(html).not.toContain(DEFAULT_THEME_MARKER);
  });

  it('vite.config.ts yer tutucuyu DEFAULT_THEME ile dolduran eklentiyi kurar', () => {
    const cfg = readFileSync(resolve(FE, 'vite.config.ts'), 'utf8');
    expect(cfg).toContain("import { renderDefaultTheme } from './src/lib/themeDefault';");
    expect(cfg).toMatch(/transformIndexHtml:\s*\{\s*order:\s*'pre',\s*handler:\s*\(html: string\) => renderDefaultTheme\(html\)\s*\}/);
  });

  it('renderDefaultTheme yer tutucusuz HTML\'i reddeder', () => {
    expect(() => renderDefaultTheme('<html data-theme="redhat">')).toThrow(DEFAULT_THEME_MARKER);
    expect(() => renderDefaultTheme(`<html data-theme="${DEFAULT_THEME_MARKER}">`)).toThrow(THEME_COLORS_MARKER);
  });

  it('readTheme: geçerli ad aynen, başka her şey DEFAULT_THEME', () => {
    for (const id of THEME_IDS) expect(readTheme(id)).toBe(id);
    expect(readTheme('constructor')).toBe(DEFAULT_THEME);
    expect(readTheme(null)).toBe(DEFAULT_THEME);
    expect(readTheme('')).toBe(DEFAULT_THEME);
    expect(readTheme('x')).toBe(DEFAULT_THEME);
    // node ortamı: belge yok → DEFAULT_THEME (§12 Q5).
    expect(typeof document).toBe('undefined');
    expect(currentTheme()).toBe(DEFAULT_THEME);
  });

  // v0.10.1847 — açık/koyu kayıttaki `scheme`; ad karşılaştırması değil.
  it('isLightTheme: kayıttaki scheme (dark koyu; light, redhat açık)', () => {
    for (const e of THEME_REGISTRY) expect(isLightTheme(e.id), e.id).toBe(e.scheme === 'light');
    expect(isLightTheme('dark')).toBe(false);
    expect(isLightTheme('light')).toBe(true);
    expect(isLightTheme('redhat')).toBe(true);
  });
});
