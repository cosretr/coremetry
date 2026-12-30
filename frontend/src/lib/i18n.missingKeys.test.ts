import { describe, expect, it } from 'vitest';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { EN, EN_EAGER } from './i18n.en';

// 2026-12-29 — /service-map ekranda "exploreP.zone.show" yazıyordu: anahtar
// Explore temizliğinde katalogdan silinmiş, başka sayfa hâlâ kullanıyordu.
// Kodda düz yazılmış her çeviri anahtarı İngilizce katalogda bulunmalı (Türkçede
// eksik olan ona düşer; ikisinde de yoksa ekranda ham anahtar görünür).
const src = join(__dirname, '..');
const files = (d: string): string[] => readdirSync(d, { withFileTypes: true }).flatMap(e =>
  e.isDirectory() ? files(join(d, e.name)) : /\.tsx?$/.test(e.name) && !/\.test\.tsx?$/.test(e.name) ? [join(d, e.name)] : []);

describe('çeviri anahtarları', () => {
  it('kodda kullanılan hiçbir anahtar ham görünmez', () => {
    const en = { ...EN_EAGER, ...EN } as Record<string, string>;
    const has = (c: Record<string, string>, k: string) => k in c || `${k}_other` in c;
    const prefixes = new Set(Object.keys(en).map(k => k.split('.')[0]));
    const missing = new Set<string>();
    for (const f of files(src)) {
      for (const [, k] of readFileSync(f, 'utf8').matchAll(/\b(?:tn|tt|t|tf|T|uiT|uiRich|rich|richParts)\(\s*'([\w-]+(?:\.[\w-]+)+)'/g)) {
        if (prefixes.has(k.split('.')[0]) && !has(en, k)) missing.add(`${f.slice(src.length + 1)}: ${k}`);
      }
    }
    expect([...missing]).toEqual([]);
  });
});
