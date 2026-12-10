import { describe, expect, it } from 'vitest';
import { conversationFollowups } from './explainTurn';
import { FOLLOWUPS } from './drawerChat';

// v0.10.2624 — özne çekmecesinde filo çipi çıkmaz.
describe('conversationFollowups', () => {
  const svc = { kind: 'service-health' as const, id: 'orders-api', subject: 'service-health:orders-api' };

  it('açıklamayla başlamayan konuşma: statik liste', () => {
    expect(conversationFollowups([])).toBe(FOLLOWUPS);
    expect(conversationFollowups([undefined, undefined])).toBe(FOLLOWUPS);
  });

  it('ana sohbette sonradan gelen açıklama statik listeyi değiştirmez', () => {
    expect(conversationFollowups([undefined, svc])).toBe(FOLLOWUPS);
  });

  it('çekmece: takip turundan sonra da öznenin çipleri', () => {
    const got = conversationFollowups([svc, undefined, undefined]);
    expect(got).not.toBe(FOLLOWUPS);
    expect(got.some(q => FOLLOWUPS.includes(q))).toBe(false);
    expect(got.every(q => q.length > 0)).toBe(true);
  });

  it('son açıklanan özne kazanır', () => {
    const trace = { kind: 'trace' as const, id: '0123456789abcdef0123456789abcdef' };
    expect(conversationFollowups([svc, trace])).toEqual(conversationFollowups([trace]));
  });
});
