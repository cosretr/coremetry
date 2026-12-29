import { describe, expect, it } from 'vitest';
import { routeIdentity } from './routeIdentity';

describe('routeIdentity', () => {
  it('konu değişince anahtar değişir', () => {
    expect(routeIdentity('/service', '?name=checkout')).not.toBe(routeIdentity('/service', '?name=cart'));
    expect(routeIdentity('/pod', '?cluster=a&namespace=n&pod=p')).not.toBe(routeIdentity('/pod', '?cluster=b&namespace=n&pod=p'));
    expect(routeIdentity('/database', '?system=oracle&instance=a')).not.toBe(routeIdentity('/database', '?system=oracle&instance=b'));
  });
  it('süzgeç, aralık, sekme ve sıralama konu değildir', () => {
    expect(routeIdentity('/service', '?name=checkout&range=1h&tab=logs')).toBe(routeIdentity('/service', '?tab=details&name=checkout&env=prod'));
    expect(routeIdentity('/services', '?q=a')).toBe(routeIdentity('/services', '?q=b&range=6h'));
  });
  it('eski ?service= takma adı ?name= ile aynı konu', () => {
    expect(routeIdentity('/service', '?service=checkout')).toBe(routeIdentity('/service', '?name=checkout'));
  });
  it('parametre sınırları karışmaz', () => {
    expect(routeIdentity('/endpoint', '?service=a%26b&path=c')).not.toBe(routeIdentity('/endpoint', '?service=a&path=b%26c'));
  });
  it('listede olmayan sayfada anahtar yalnız yol', () => {
    expect(routeIdentity('/trace', '?id=1')).toBe('/trace');
  });
});
