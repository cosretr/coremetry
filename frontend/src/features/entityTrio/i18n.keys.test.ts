import { describe, expect, it } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import { ALL_TABS, SERVICE_GROUPS } from './model';

// v0.10.2498 — yeni görünümün metinleri repo kataloglarında (`trio.*`). useS anahtarı
// düz metin aldığı için (derleme zamanı birleşim tipi yok) kaynak taraması pinler:
// kodda geçen her `s('…')` anahtarı ve dinamik aileler (tab / kind / list) İKİ katalogda da var.
const DIR = __dirname;
const sources = readdirSync(DIR).filter(f => /\.tsx?$/.test(f) && !f.includes('.test.') && f !== 'i18n.ts')
  .map(f => readFileSync(join(DIR, f), 'utf8')).join('\n');

function usedKeys(): string[] {
  const out = new Set<string>();
  // s('a.b') ve s(koşul ? 'a.b' : 'c.d', …) — çağrının ilk argümanındaki anahtar biçimli dizgeler.
  for (const m of sources.matchAll(/\bs\(([^()]*(?:\([^()]*\)[^()]*)*)\)/g)) {
    const firstArg = m[1].split(/,\s*\{/)[0];
    for (const k of firstArg.matchAll(/'([A-Za-z][\w-]*(?:\.[\w-]+)*)'/g)) out.add(k[1]);
  }
  return [...out];
}

describe('entityTrio katalog anahtarları', () => {
  it('kodda geçen her anahtar TR ve EN katalogda var', () => {
    const keys = usedKeys();
    expect(keys.length).toBeGreaterThan(150);
    const candidates = keys.filter(k => k.includes('.') || ['crumbs', 'notFound', 'notFoundBody'].includes(k));
    const missing = candidates.filter(k => !(`trio.${k}` in TR) || !(`trio.${k}` in EN));
    expect(missing).toEqual([]);
  });
  it('dinamik aileler eksiksiz: sekmeler, türler, liste adları, kaynak nedenleri', () => {
    const dyn = [
      ...ALL_TABS.map(t => `tab.${t}`),
      ...SERVICE_GROUPS.filter(g => g.length > 1).map(g => `view.${g[0]}`),
      ...['service', 'endpoint', 'pod'].flatMap(k => [`kind.${k}`, `kindl.${k}`, `list.${k}`]),
      ...['forced', 'rpc', 'no-pod-label', 'pod-svc', 'family-pending', 'family-spans', 'metric-empty', 'metric'].map(w => `src.why.${w}`),
    ];
    expect(dyn.filter(k => !(`trio.${k}` in TR) || !(`trio.${k}` in EN))).toEqual([]);
  });
  it('TR ve EN aynı trio.* anahtar kümesini taşır; prototip / derleme bayrağı anlatımı yok', () => {
    const tr = Object.keys(TR).filter(k => k.startsWith('trio.')).sort();
    const en = Object.keys(EN).filter(k => k.startsWith('trio.')).sort();
    expect(tr).toEqual(en);
    for (const k of tr) expect(`${TR[k]} ${EN[k]}`).not.toMatch(/VITE_ENTITY_TRIO|[Pp]rototip|[Pp]rototype/);
  });
});
