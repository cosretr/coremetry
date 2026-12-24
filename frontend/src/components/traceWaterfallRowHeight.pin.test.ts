// Operatör: "bir span'e bastığımda detayları açılırken span satırı küçülüyor".
// Seçili satır `flex-wrap: wrap` olunca kabın min-height'i ilk çizgiyi tutmaz;
// alt sınır ad hücresinde de durmalı ve yoğunlukla aynı değişkenden gelmeli.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const css = readFileSync(resolve(process.cwd(), 'src/styles/globals.css'), 'utf8');

describe('şelale satırı seçilince boyu değişmez', () => {
  it('satır ve ad hücresi aynı alt sınırı kullanır', () => {
    expect(css).toMatch(/\.wf-row \{[^}]*--wf-row-h: 28px;[^}]*min-height: var\(--wf-row-h\);/);
    expect(css).toMatch(/\.wf-row > \.wf-row-name \{ min-height: var\(--wf-row-h\); \}/);
  });

  it('yoğunluk değişkeni değiştirir, min-height\'i ayrıca ezmez', () => {
    expect(css).toMatch(/\[data-density="compact"\] \.wf-row \{ --wf-row-h: 18px; \}/);
    expect(css).toMatch(/\[data-density="dense"\] \.wf-row \{ --wf-row-h: 15px; \}/);
    expect(css).not.toMatch(/\[data-density="[a-z]+"\] \.wf-row \{[^}]*min-height/);
  });

  it('seçili satırın kalın şeridi satırı sağa itmez', () => {
    expect(css).toMatch(/\.wf-row\.wf-sel \.wf-stripe \{ width: 3px; margin-right: -1px;/);
  });
});
