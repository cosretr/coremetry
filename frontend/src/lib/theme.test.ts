// @vitest-environment jsdom
// theme.test.ts — v0.10.1177: kullanıcı menüsü tema döngüsü + viewer menüsü.
import { describe, it, expect, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { currentTheme, applyTheme, THEMES, themeGroups, SCHEME_LABEL } from './theme';
import { THEME_IDS, themeEntry } from './themeRegistry';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

describe('theme', () => {
  // v0.10.1849 — döngü kalktı (düğme liste açar); gruplar kayıttan:
  // önce Açık, sonra Koyu, grup içi kayıt sırası, her tema tam bir kez.
  it('themeGroups: Açık → Koyu; sade temalar önde, her tema bir kez', () => {
    const groups = themeGroups();
    expect(groups.map(g => SCHEME_LABEL[g.scheme])).toEqual(['Açık', 'Koyu']);
    expect(groups.flatMap(g => g.themes).sort()).toEqual([...THEME_IDS].sort());
    for (const g of groups) for (const t of g.themes) expect(themeEntry(t).scheme).toBe(g.scheme);
    expect(groups.map(g => g.themes)).toEqual([
      ['coremetry', 'legacy', 'mavi', 'orman', 'light', 'redhat', 'stone'], ['gece', 'dark', 'slate', 'contrast'],
    ]);
    for (const t of THEME_IDS) { applyTheme(t); expect(currentTheme()).toBe(t); }
  });
  it('yan menü: seçilen tema doğrudan uygulanır (v0.10.1182)', () => {
    expect(THEMES).toEqual(THEME_IDS);
    expect(THEMES.slice(0, 3)).toEqual(['dark', 'light', 'redhat']);
    applyTheme('light');
    expect(currentTheme()).toBe('light');
    applyTheme('light');
    expect(currentTheme()).toBe('light'); // ikinci tık başa dönmez
    const src = readFileSync(resolve(__dirname, '../components/Sidebar.tsx'), 'utf8');
    expect(src).toContain('role="menuitemradio"');
    expect(src).not.toContain('cycleTheme()');
  });
  it('viewer menüsünde şifre değiştirme yok (rol kapısı)', () => {
    const src = readFileSync(resolve(__dirname, '../components/Sidebar.tsx'), 'utf8');
    expect(src).toMatch(/user\.role !== 'viewer' && \(\s*<MenuItem icon="⚿"/);
  });
});
