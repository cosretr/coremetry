import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { CELL_PAD_X, HEAD_FONT_PX, HEAD_FONT_WEIGHT } from '@/lib/columnType';

// Liste şablonu FAZ 3 (operatör: "Tablo yazısı en az 11 px; dense yalnız dolguyu
// azaltsın") + tür tabanı hesabının CSS'e bağı: lib/columnType.ts'teki dolgu ve
// başlık sabitleri globals.css kurallarıyla aynı kalmalı (hücre ölçülmüyor).
const css = readFileSync(resolve(__dirname, 'globals.css'), 'utf8');

describe('tablo yazısı tabanı 11 px', () => {
  it('dense tablo 11 px, dense başlıkta font-size yok, --row-h 22', () => {
    expect(css).toMatch(/\[data-density="dense"\] table \{ font-size: 11px; \}/);
    expect(css).toMatch(/\[data-density="dense"\] thead th \{ padding: 2px 5px; \}/);
    expect(css).toMatch(/\[data-density="dense"\] \{ --row-h: 22px;/);
    expect(css).not.toMatch(/\[data-density="dense"\] table \{ font-size: 10px/);
  });
  it('compact ve dense\'te tablo içindeki rozet 11 px', () => {
    expect(css).toMatch(/\[data-density="compact"\] :where\(table\) \.badge,\s*\[data-density="dense"\] :where\(table\) \.badge \{ font-size: 11px; \}/);
  });
  it('compact tablo 11 px (değişmedi)', () => {
    expect(css).toMatch(/\[data-density="compact"\] table \{ font-size: 11px; \}/);
  });
});

describe('CELL_PAD_X ve başlık fontu globals.css\'e bağlı', () => {
  it('dolgular', () => {
    expect(css).toMatch(new RegExp(`tbody td \\{ padding: 9px ${CELL_PAD_X.comfortable}px;`));
    expect(css).toMatch(new RegExp(`\\[data-density="compact"\\] tbody td \\{ padding: 3px ${CELL_PAD_X.compact}px; \\}`));
    expect(css).toMatch(new RegExp(`\\[data-density="dense"\\] tbody td \\{ padding: 2px ${CELL_PAD_X.dense}px; \\}`));
    expect(css).toMatch(new RegExp(`thead th, tbody td \\{ padding: 6px ${CELL_PAD_X.narrow}px; \\}`));
  });
  it('başlık 11 px / 600', () => {
    expect([HEAD_FONT_PX, HEAD_FONT_WEIGHT]).toEqual([11, 600]);
    expect(css).toMatch(/thead th \{\s*padding: 9px 12px; text-align: left;[\s\S]*?font-weight: 600; color: var\(--text2\); font-size: var\(--fs-xs\);/);
    expect(css).toMatch(/--fs-xs:\s*11px/);
  });
});
