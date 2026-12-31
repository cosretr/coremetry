import { describe, expect, it } from 'vitest';
import cases from './codeOriginCases.json';
import { codeLocationFromAttrs, codeLocationLabel, codeLocationTitle, spanStack } from './codeOrigin';

describe('codeLocationFromAttrs', () => {
  // Tablo sunucudaki ikizle ortaktır (internal/api/code_origin.go).
  it.each(cases)('$name', ({ attrs, label, loc }) => {
    const l = codeLocationFromAttrs(attrs);
    expect(l && codeLocationLabel(l)).toBe(label);
    expect(l && { class: l.class, file: l.file, line: l.line }).toEqual(loc);
  });
  it('null öznitelik', () => expect(codeLocationFromAttrs(null)).toBeNull());
});

describe('derleyicinin ürettiği adlar', () => {
  it.each([
    ['.NET lambda', 'Example.W.<>c__DisplayClass5_0', '<Run>b__0', 'W.Run()'],
    ['.NET async lambda', 'Example.W.<>c.<<RunAsync>b__0_0>d', 'MoveNext', 'W.RunAsync()'],
    ['.NET kurucu', 'Example.W.', 'ctor', 'new W()'],
    ['.NET genel tür', 'Example.Repo`1', 'Get', 'Repo.Get()'],
    ['Java kurucu', 'com.example.A', '<init>', 'new A()'],
    ['Java lambda', 'com.example.A', 'lambda$run$0', 'A.run()'],
    ['Java iç sınıf olduğu gibi', 'com.example.A$Inner', 'run', 'A$Inner.run()'],
  ])('%s', (_n, cls, method, label) => {
    const l = { class: cls, method, file: '', line: 0 };
    expect(codeLocationLabel(l)).toBe(label);
    expect(codeLocationTitle(l)).toBe(`${cls}.${method}`);
  });
});

describe('spanStack', () => {
  const ev = (s: string) => ({ name: 'exception', timeNano: 1, attributes: { 'exception.stacktrace': s } });
  it('son exception, yoksa öznitelik, yoksa boş', () => {
    expect(spanStack({ events: [ev('a'), ev('b'), ev('')], attributes: {} })).toBe('b');
    expect(spanStack({ events: [], attributes: { 'exception.stacktrace': 'c' } })).toBe('c');
    expect(spanStack({ events: [], attributes: {} })).toBe('');
  });
});
