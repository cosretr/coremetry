// @vitest-environment jsdom
// themeColor.test — v0.10.1339 (Vercel Web Interface Guidelines, denetim R1):
// `<meta name="theme-color">` temanın sayfa zeminine (`--bg0`) eşit; index.html
// açılış betiği ilk boyamadan önce, lib/theme.ts tema değişince günceller.
// Üç kaynak (CSS token, TS haritası, inline betik haritası) birbirine çivili —
// biri değişip diğerleri unutulursa adres çubuğu sayfadan ayrı renkte kalır.
import { describe, it, expect, beforeEach, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { THEME_COLOR, THEMES, DEFAULT_THEME, applyTheme, resolveTheme, syncSadeFlag, themePref, syncThemeColor, themeScheme, type Theme } from './theme';
import { CLASSIC_DEFAULT_THEME, renderDefaultTheme } from './themeDefault';
import { readLegacyCss } from '../styles/legacyCss';
import { themeBlockBody } from '../styles/themeBlocks';

// v0.10.1610 — index.html varsayılan temayı yer tutucuyla taşır; Vite
// (transformIndexHtml) onu DEFAULT_THEME ile doldurur. Test aynı dönüşümü
// uygular, yani tarayıcının gördüğü HTML'i sınar.
const HTML = renderDefaultTheme(readFileSync(resolve(__dirname, '../../index.html'), 'utf8'));
const CSS = readLegacyCss();

// v0.10.1847 — blok kayıttaki kimlikle bulunur (styles/themeBlocks.ts).
function bg0(theme: Theme): string {
  const v = /--bg0:\s*(#[0-9a-fA-F]{3,8})/.exec(themeBlockBody(CSS, theme));
  expect(v, `${theme} --bg0 yok`).toBeTruthy();
  return v![1].toLowerCase();
}

const meta = () => document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');

describe('v0.10.1339 — theme-color', () => {
  beforeEach(() => {
    document.head.innerHTML = '';
    // jsdom'un localStorage'ı bu ortamda işlevsiz (CorePanel.smoke.test.tsx
    // tuzağı) — depo idiyomu: bellek içi saplama.
    const mem = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => mem.get(k) ?? null,
      setItem: (k: string, v: string) => { mem.set(k, String(v)); },
      removeItem: (k: string) => { mem.delete(k); },
    });
  });

  it('THEME_COLOR her temada globals.css --bg0 ile aynı', () => {
    for (const t of THEMES) expect(THEME_COLOR[t].toLowerCase(), t).toBe(bg0(t));
  });

  it('index.html meta taşıyor (varsayılan tema) ve betik haritası TS ile aynı', () => {
    const m = /<meta name="theme-color" content="(#[0-9a-fA-F]{6})"\s*\/>/.exec(HTML);
    expect(m, 'index.html theme-color meta kayboldu').toBeTruthy();
    expect(m![1]).toBe(THEME_COLOR[DEFAULT_THEME]);
    // Meta, onu güncelleyen açılış betiğinden ÖNCE gelmeli (betik ayrıştırma
    // sırasında çalışır; sonra gelen meta henüz DOM'da yoktur).
    expect(HTML.indexOf('name="theme-color"')).toBeLessThan(HTML.indexOf("localStorage.getItem('coremetry-theme')"));
    for (const t of THEMES) expect(HTML).toContain(`${t}: '${THEME_COLOR[t]}'`);
    // v0.10.1847 — şema haritası da kayıttan (betik <html data-scheme> yazar).
    for (const t of THEMES) expect(HTML).toContain(`${t}: '${themeScheme(t)}'`);
  });

  it.each([
    ...THEMES.map(t => [t, t] as const), [null, DEFAULT_THEME], ['cozy', DEFAULT_THEME], ['constructor', DEFAULT_THEME],
  ] as const)('açılış betiği: kayıtlı %s → %s rengi', (stored, want) => {
    const script = /<script>\s*(\(function\(\) \{[\s\S]*?coremetry-theme[\s\S]*?\}\)\(\);)\s*<\/script>/.exec(HTML);
    expect(script, 'tema açılış betiği bulunamadı').toBeTruthy();
    localStorage.setItem('coremetry-sade', '1');
    if (stored) localStorage.setItem('coremetry-theme', stored);
    document.head.innerHTML = '<meta name="theme-color" content="#000000">';
    new Function(script![1])();
    expect(document.documentElement.getAttribute('data-theme')).toBe(want);
    expect(document.documentElement.getAttribute('data-scheme')).toBe(themeScheme(want));
    expect(meta()!.content).toBe(THEME_COLOR[want]);
  });

  // Sade temalar: bayrak kapalıyken kayıtlı sade seçim ekrana gelmez (ama silinmez);
  // deneme anahtarı tek başına yeter; "Sistemle aynı" şemadan çözülür.
  it.each([
    ['mavi', {}, false, 'mavi'],
    ['redhat', {}, false, 'redhat'],
    ['mavi', { 'coremetry-sade': '0' }, false, CLASSIC_DEFAULT_THEME],
    ['yok', { 'coremetry-sade': '0' }, false, CLASSIC_DEFAULT_THEME],
    ['system', { 'coremetry-sade': '0' }, true, CLASSIC_DEFAULT_THEME],
    ['slate', { 'coremetry-sade': '0' }, false, 'slate'],
    ['mavi', { 'coremetry-sade': '0', 'coremetry-sade-try': '1' }, false, 'mavi'],
    ['system', { 'coremetry-sade': '1' }, false, 'coremetry'],
    ['system', { 'coremetry-sade': '1' }, true, 'gece'],
  ] as const)('sade kural: %s %o koyu=%s → %s (betik = lib/theme)', (stored, flags, dark, want) => {
    vi.stubGlobal('matchMedia', () => ({ matches: dark }));
    localStorage.setItem('coremetry-theme', stored);
    for (const [k, v] of Object.entries(flags)) localStorage.setItem(k, v);
    const script = /<script>\s*(\(function\(\) \{[\s\S]*?coremetry-theme[\s\S]*?\}\)\(\);)\s*<\/script>/.exec(HTML)!;
    new Function(script[1])();
    expect(document.documentElement.getAttribute('data-theme')).toBe(want);
    expect(resolveTheme(themePref())).toBe(want);
    expect(localStorage.getItem('coremetry-theme')).toBe(stored);
    vi.unstubAllGlobals();
  });

  it('bayrak kapanınca klasik temaya döner, açılınca kayıtlı seçim geri gelir', () => {
    localStorage.setItem('coremetry-sade', '1');
    applyTheme('orman');
    syncSadeFlag(false);
    expect(document.documentElement.getAttribute('data-theme')).toBe(CLASSIC_DEFAULT_THEME);
    syncSadeFlag(true);
    expect(document.documentElement.getAttribute('data-theme')).toBe('orman');
    applyTheme('light');
    syncSadeFlag(false);
    expect(document.documentElement.getAttribute('data-theme')).toBe('light');
  });

  it('applyTheme meta\'yı ve data-scheme\'yı güncelliyor (her kayıt teması)', () => {
    document.head.innerHTML = '<meta name="theme-color" content="#f0f0f0">';
    for (const t of THEMES) {
      applyTheme(t);
      expect(meta()!.content).toBe(THEME_COLOR[t]);
      expect(document.documentElement.getAttribute('data-scheme')).toBe(themeScheme(t));
    }
    expect(document.querySelectorAll('meta[name="theme-color"]')).toHaveLength(1);
  });

  it('meta yoksa syncThemeColor tek bir tane ekliyor', () => {
    syncThemeColor('light');
    syncThemeColor('dark');
    expect(document.querySelectorAll('meta[name="theme-color"]')).toHaveLength(1);
    expect(meta()!.content).toBe(THEME_COLOR.dark);
  });
});
