// filtersLeft — operatör (2026-12-27): "Genel olarak filtreler solda." Süzgeç ve
// arama denetimi kendi satırının SAĞINA itilmez; sağ uç sayfa eylemlerinindir
// (CSV, yenile, kolonlar). Pin: denetimin KENDİ açılış etiketinde margin-left:auto
// yok. Kapsam dışı: SegmentedControl (görünüm anahtarı sağda kalabilir, v0.10.1088).
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import { stripTsComments } from './zLayers.test';

const SRC = resolve(__dirname, '..');
const CONTROL = /<(input|select|Input|NativeSelect|SelectField|SearchField|CheckboxField|ServicePicker|OperationPicker|NamespaceCombobox)\b/g;
const PUSHED = /marginLeft:\s*['"]auto['"]|\bml-auto\b/;

function walk(dir: string, out: string[] = []): string[] {
  for (const e of readdirSync(dir)) {
    const p = join(dir, e);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (p.endsWith('.tsx') && !p.endsWith('.test.tsx')) out.push(p);
  }
  return out;
}

/** Açılış etiketinin sonu: süslü parantez dışındaki ilk `>`. */
export function openingTag(src: string, from: number): string {
  let depth = 0;
  for (let i = from; i < src.length; i++) {
    if (src[i] === '{') depth++;
    else if (src[i] === '}') depth--;
    else if (src[i] === '>' && depth === 0) return src.slice(from, i + 1);
  }
  return src.slice(from);
}

export const pushedControls = (src: string): string[] =>
  [...src.matchAll(CONTROL)].map(m => openingTag(src, m.index)).filter(tag => PUSHED.test(tag));

describe('süzgeçler solda', () => {
  it('sayaç sağa itilen denetimi yakalar, sağdaki düğmeyi yakalamaz', () => {
    expect(pushedControls(`<input onChange={e => set(e.target.value)} style={{ marginLeft: 'auto' }} />`)).toHaveLength(1);
    expect(pushedControls('<input value={q} /><Button className="ml-auto">CSV</Button>')).toHaveLength(0);
  });
  it('hiçbir sayfada süzgeç / arama denetimi sağa itilmez', () => {
    const bad = walk(SRC).flatMap(p => pushedControls(stripTsComments(readFileSync(p, 'utf8')))
      .map(tag => `${relative(SRC, p)}: ${tag.slice(0, 80)}`));
    expect(bad).toEqual([]);
  });
});
