import { describe, expect, it } from 'vitest';
import { nsMatches, nsPatternOf, podSearchRe } from './nsPattern';

describe('nsPattern', () => {
  it.each([['chat', '*chat*'], [' Chat ', '*chat*'], ['chat*', 'chat*'], ['c', ''], ['**', ''], ['', '']])('%s → %s', (a, b) => {
    expect(nsPatternOf(a)).toBe(b);
  });
  const names = ['chatbot', 'chat-sre', 'team-chat', 'shop', 'a.b', 'axb'];
  it.each([
    ['*chat*', ['chatbot', 'chat-sre', 'team-chat']], ['chat*', ['chatbot', 'chat-sre']],
    ['shop', ['shop']], ['*a.b*', ['a.b']], ['', names],
  ])('%s eşleşenler', (p, want) => { expect(names.filter(n => nsMatches(p, n))).toEqual(want); });
  it('podSearchRe: nokta kaçışlı, regex karakteri ve tek harf reddedilir', () => {
    expect(podSearchRe('Chat')).toBe('.*chat.*');
    expect(podSearchRe('a.b')).toBe('.*a\\.b.*');
    for (const bad of ['c', 'a|b', '(', 'a b']) expect(podSearchRe(bad)).toBe('');
  });
});
