import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, it, expect } from 'vitest';
import { externalCategoryLabel } from './externalCategory';

describe('externalCategoryLabel', () => {
  it('sunucu kataloğundaki her kategorinin iki dilde adı var', () => {
    const go = readFileSync(resolve(process.cwd(), '../internal/chstore/external_catalogue.go'), 'utf8');
    const kinds = [...go.matchAll(/externalKind = "([a-z]+)"/g)].map(m => m[1]);
    expect(kinds.length).toBeGreaterThan(5);
    for (const k of kinds) for (const lang of ['tr', 'en'] as const) expect(externalCategoryLabel(k, lang), `${k}/${lang}`).not.toBe(k);
  });
  it('tanınmayan kategori olduğu gibi yazılır', () => {
    expect(externalCategoryLabel('yeni-tur', 'tr')).toBe('yeni-tur');
  });
});
