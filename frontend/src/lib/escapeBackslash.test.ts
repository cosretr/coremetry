// Ters bölü kaçışı ve uzun işaret satırı — CodeQL incelemesi 2027-01-01.
import { describe, expect, it } from 'vitest';
import { dslQuote, dslService, entryLatencyDSL, envDSL } from './entrySpans';
import { detectFieldNameToken, quoteKqlValue } from './kqlFieldToken';
import { kqlLint } from './kqlLint';
import { parseBuilderForm } from './metricsExplorer/parse';
import { parseTraceChain } from './traceChain';
import { parseTraceNarrative } from './traceNarrative';

describe('ters bölü kaçırılır', () => {
  it('DSL değeri: sondaki ters bölü tırnağı açık bırakmaz', () => {
    expect(dslQuote('a\\')).toBe('"a\\\\"');
    expect(dslQuote('a"b')).toBe('"a\\"b"');
    expect(dslService('\\\\srv\\x')).toBe('service.name = "\\\\\\\\srv\\\\x"');
    expect(`${entryLatencyDSL('s\\')}${envDSL('e\\')}`).toContain('service.name = "s\\\\" AND kind in');
  });
  it('log araması: hesap adı ve Windows yolu', () => {
    expect(quoteKqlValue('DOMAIN\\user')).toBe('"DOMAIN\\\\user"');
    expect(quoteKqlValue('C:\\Temp\\')).toBe('"C:\\\\Temp\\\\"');
  });
  it('ters bölüyle biten değer gönderilir ve sonrasında alan önerilir', () => {
    const q = `path:${quoteKqlValue('C:\\Temp\\')}`;
    expect(kqlLint(q)).toBeNull();
    expect(kqlLint('path:"C:\\Temp\\\\" AND "a')).not.toBeNull();
    const next = `${q} AND lev`;
    expect(detectFieldNameToken(next, next.length)?.prefix).toBe('lev');
  });
  it('MetricsQL tek tırnaklı değer', () => {
    for (const [src, want] of [[`x{a='it\\'s'}`, "it's"], [`x{a='p\\"q'}`, 'p"q'], [`x{a='p"q'}`, 'p"q']]) {
      expect(JSON.stringify(parseBuilderForm(src))).toContain(JSON.stringify(want).slice(1, -1));
    }
  });
});

describe('uzun işaret satırı sekmeyi kilitlemez', () => {
  it.each(['-', '#', '* ', '> - '])('%s × 3000', mark => {
    const text = `${mark.repeat(3000)}şu adım\nKARAR: tamam`;
    const t0 = performance.now();
    parseTraceNarrative(text); parseTraceNarrative(text, true); parseTraceChain(text);
    expect(performance.now() - t0).toBeLessThan(1000);
  });
  it('süslü başlıklar yine tanınır', () => {
    expect(JSON.stringify(parseTraceNarrative('## **KARAR:** sorgu yavaş'))).toContain('sorgu yavaş');
    expect(JSON.stringify(parseTraceChain('> - **KARAR:** sorgu yavaş'))).toContain('sorgu yavaş');
  });
});
