import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

// servicesPalette.pin.test.ts — v0.10.922 (sade palet adım 1, operatör
// onayı 2026-09-25).
//
// KURAL: renk yalnız SAPMA için. K5 — sağlıklı/normal durum NÖTR (yeşil
// rozet yok); --ok yalnız bir GEÇİŞE (resolved/recovered) ayrıldı.
// /services'te bunun somut hâli (tablo standardı: renk metinde, dolgu yok):
//   • Err% = 0.00% → cell-faint; >0 → cell-warn, >5 → cell-err metin.
//   • Apdex ≥0.85 → düz --text2 metin; Fair/Poor → cell-warn / cell-err metin.
//   • Mini grafik yalnız Error rate hücresinde; Spans / Avg / P99 yalnız
//     sayı (hücre tıklaması aynı). Kategori rengi yok.
//   • Hata mini-grafiği yalnız seride >0 kova varsa --err.
// Kaynak-okuma pini (bu klasörün servicesPagerWiring deseni): yorumlar
// soyulur ki gerekçe metnindeki eski sınıf adları testi yanıltmasın.
function stripComments(src: string): string {
  return src
    .replace(/\/\*[\s\S]*?\*\//g, m => m.replace(/[^\n]/g, ' '))
    .replace(/^\s*\/\/.*$/gm, '');
}
// services-ui FAZ 3 — satır çizimi services/ServiceRow.tsx'te; pin sayfanın bütün dosyalarına bakar.
const src = stripComments(['./Services.tsx', './services/ServicesFilters.tsx', './services/ServiceRow.tsx']
  .map(f => readFileSync(resolve(__dirname, f), 'utf8')).join('\n'));
const css = readFileSync(resolve(__dirname, '../styles/globals.css'), 'utf8');

describe('/services sade palet (v0.10.922)', () => {
  it('sağlıklı durum yeşil/mavi rozet almaz (b-ok / b-info yok)', () => {
    expect(src).not.toMatch(/b-ok\b/);
    expect(src).not.toMatch(/b-info\b/);
    expect(src).not.toMatch(/var\(--ok\)/);
  });

  it('Err% ortak ErrRate hücresinden (kendi eşiği yok)', () => {
    const fn = src.match(/function ErrRateValue[\s\S]*?\n}/)?.[0] ?? '';
    expect(fn).toContain('<ErrRate pct={pct}>{fmtPct(pct, 2)}</ErrRate>');
    expect(fn).not.toContain('badge');
    expect(src.match(/<ErrRateValue pct=\{/g)?.length).toBe(1);
  });

  it('liste toplamı tam sayı ("1.412 servis"), kısaltılmış değil', () => {
    const page = readFileSync(resolve(__dirname, 'Services.tsx'), 'utf8');
    expect(page).toContain("tf('services.pager.total', lang, { n: count(total, lang) })");
  });

  it('Apdex: iyi skor düz --text2, Fair/Poor warn/err metin rengi', () => {
    const fn = src.match(/function ApdexBadge[\s\S]*?\n}/)?.[0] ?? '';
    // services-ui FAZ 3 (K3) — satır içi `color: var(--text2)` → `.cell-muted` (aynı renk).
    expect(fn).toMatch(/value >= 0\.85\)[\s\S]{0,40}className="cell-muted"/);
    expect(css).toContain('.cell-muted { color: var(--text2); }');
    expect(fn).toContain("value >= 0.70 ? 'cell-warn' : 'cell-err'");
    expect(fn).not.toContain('badge');
  });

  it('mini grafik yalnız Error rate hücresinde, kategori rengi yok', () => {
    expect(src).toContain("const SPARK_NEUTRAL = 'var(--text3)';");
    // Hücre sonu = onClick'in kapanışı (value içindeki `<ErrRateValue … />`
    // erken kesmesin).
    const cells = src.match(/<SparkCell\b[\s\S]*?sparkClick\([^)]*\)\} \/>/g) ?? [];
    expect(cells.length).toBe(4); // Spans, Error rate, Avg, P99
    for (const c of cells) expect(c).not.toMatch(/color="var\(--(accent2?|warn)\)"/);
    const withSpark = cells.filter(c => /\bspark=\{/.test(c));
    expect(withSpark).toHaveLength(1);
    expect(withSpark[0]).toContain("sparkClick(s.name, 'error_rate')");
    expect(withSpark[0]).toMatch(/color=\{errSparkColor\(rm\?\.errorRate \?\? s\.errorRate\)\}/);
  });

  // Denetim 2026-12-19 S11 (B13): mini-grafik hücre değerinin tonunu alır;
  // sapmayan düşük oran (%0.33) nötr.
  it('hata mini-grafiği yalnız sapan değerde renkli, sapmayan oran nötr', () => {
    const fn = src.match(/function errSparkColor[\s\S]*?\n}/)?.[0] ?? '';
    expect(fn).toContain('const tone = errorTone(pct);');
    expect(fn).toContain("tone === 'err' ? 'var(--err)' : tone === 'warn' ? 'var(--warn)' : SPARK_NEUTRAL");
  });
});
