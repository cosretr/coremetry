// sadeShell.pin — yeni kabuğun CSS'i yalnız [data-sade-shell] altında yaşar: bayrak kapalıyken
// hiçbir kural eşleşmez, klasik görünüm değişmez. Renk yalnız tema değişkeninden gelir.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const read = (f: string) => readFileSync(resolve(__dirname, f), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '');
const HTML = readFileSync(resolve(__dirname, '../../index.html'), 'utf8');

/** Üst düzey virgülle böl (:is(a, b) içindekiler hariç). */
function splitSelectors(sel: string): string[] {
  const out: string[] = [];
  let depth = 0, cur = '';
  for (const c of sel) {
    if (c === '(') depth++;
    if (c === ')') depth--;
    if (c === ',' && depth === 0) { out.push(cur.trim()); cur = ''; } else cur += c;
  }
  return [...out, cur.trim()];
}

describe.each(['sadeShell.css', 'sadeControls.css', 'sadeDetail.css', 'sadePages.css'])('%s', file => {
  const CSS = read(file);
  const selectors = [...CSS.replace(/@(?:media|supports)[^{]*\{/g, '').matchAll(/([^{}]+)\{/g)].flatMap(m => splitSelectors(m[1].trim()));

  it('her seçici [data-sade-shell] ile başlar', () => {
    expect(selectors.length).toBeGreaterThan(10);
    expect(selectors.filter(s => !s.startsWith('[data-sade-shell]'))).toEqual([]);
  });

  it('hex renk yok', () => {
    expect(CSS).not.toMatch(/#[0-9a-f]{3,8}\b(?=[;\s,)])/i);
  });
});

describe('süzgeç kutuları', () => {
  // Operatör 2026-12-29: `name = …` kutusunun altı kesikti; iç düğmeler dış kutunun 36 px + çerçevesini almıştı.
  it('kutu içindeki düğmeler alan stilini almaz, kutu yuva ile aynı ölçüde', () => {
    const css = read('sadeShell.css');
    expect(css).toContain('.fb-slot button, .fb-chip button)) {');
    expect(css).toMatch(/:is\(\.fb-slot, \.fb-chip\) \{ height: 32px; padding: 0;/);
  });
});

// Temizlenebilir süzgeç (ClearableField): alan bir span içinde; × alan stilini almaz, düğme iç boşluğunu korur.
describe('ClearableField', () => {
  const css = read('sadeShell.css');
  it('× simge düğmesi alan kutusu kuralından dışarıda, özgüllük değişmeden (:where)', () => {
    expect(css).toMatch(/button:not\([^{]*:where\(\[data-clearable\] > \[data-size="icon-xs"\]\)[^{]*\{\s*height: 32px;/);
  });
  it('sarılı düğme de 12 px iç boşluk alır', () => {
    expect(css).toMatch(/:is\(\[data-lp-slot="filters"\] > button, \[data-lp-slot="filters"\] > \[data-clearable\] > button\[aria-haspopup\]\) \{ padding: 0 12px; \}/);
  });
});

describe('açılış', () => {
  it('öznitelik <html> üstünde sabit; geri dönüş anahtarı yok', () => {
    expect(HTML).toMatch(/<html [^>]*data-sade-shell>/);
    expect(HTML).not.toContain('coremetry-sade');
  });
});
