import { describe, it, expect } from 'vitest';
import { readFileSync, existsSync } from 'node:fs';
import { resolve } from 'node:path';
import { EXTERNAL_FUNCTION_MAP, EXTERNAL_FUNCTIONS_DROPPED } from './functionMap';

// v0.10.2671 (External audit Dilim 4) — "işlev kaybı yok": F1–F15 ve
// operatörün /external/host sayfasının işlevleri (O1–O8) yerinde. İğne
// kaynak dosyada yoksa işlev sessizce gitmiş demektir.
const SRC = resolve(__dirname, '..', '..');

describe('External işlev eşlemesi', () => {
  it('F1..F15 eksiksiz; düşen işlev yok', () => {
    const ids = EXTERNAL_FUNCTION_MAP.map(m => m.id);
    for (let i = 1; i <= 15; i++) expect(ids).toContain(`F${i}`);
    expect(new Set(ids).size).toBe(ids.length);
    expect(EXTERNAL_FUNCTIONS_DROPPED).toEqual([]);
  });

  it.each(EXTERNAL_FUNCTION_MAP.map(m => [m.id, m] as const))('%s yerinde duruyor', (_id, m) => {
    const file = resolve(SRC, m.pin.file);
    expect(existsSync(file), m.pin.file).toBe(true);
    expect(readFileSync(file, 'utf8')).toContain(m.pin.needle);
  });

  it('çekmece geri gelmedi, ayrı ExternalHost sayfası yok', () => {
    expect(readFileSync(resolve(SRC, 'pages/External.tsx'), 'utf8')).not.toMatch(/DetailSheet|ExternalHostDrawer/);
    expect(existsSync(resolve(SRC, 'pages/ExternalHost.tsx'))).toBe(false);
  });
});
