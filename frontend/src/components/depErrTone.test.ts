// S19: Veritabanları'nda sarı eşiği %1.
import { expect, it } from 'vitest';
import { depErrTone } from './DependenciesTable';

it('depErrTone: veritabanında %1 üstü sarı, %5 üstü kırmızı; mesajlaşmada her hata sarı', () => {
  expect([0, 0.4, 1, 1.1, 5, 5.1].map(p => depErrTone(p, 'db'))).toEqual(['gray', 'gray', 'gray', 'warn', 'warn', 'err']);
  expect([0, 0.4, 5.1].map(p => depErrTone(p, 'queue'))).toEqual(['gray', 'warn', 'err']);
});
