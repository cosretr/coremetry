import { describe, expect, it } from 'vitest';
import { entityViewAvailable, pickEntityView } from './entityView';

const q = (s: string) => new URLSearchParams(s);

describe('entityView — görünüm kararı', () => {
  it('anahtar kapalıyken her zaman klasik', () => {
    expect(pickEntityView(false, true)).toBe('classic');
  });
  it('anahtar açık: adres çizilebilir → yeni; aksi klasik', () => {
    expect(pickEntityView(true, true)).toBe('new');
    expect(pickEntityView(true, false)).toBe('classic');
  });
  it('çizilebilirlik: klasik parametrelerden; şekil kipi ve eksik pod kimliği klasikte kalır', () => {
    expect(entityViewAvailable('service', q('name=svc-a'))).toBe(true);
    expect(entityViewAvailable('service', q('service=svc-a'))).toBe(true);
    expect(entityViewAvailable('service', q(''))).toBe(false);
    expect(entityViewAvailable('service', q('name=two words'))).toBe(false);
    expect(entityViewAvailable('endpoint', q('service=svc-a&path=/v1/x'))).toBe(true);
    expect(entityViewAvailable('endpoint', q('service=svc-a&path=/v1/:id&sig=1'))).toBe(false);
    expect(entityViewAvailable('endpoint', q('service=svc-a'))).toBe(false);
    expect(entityViewAvailable('pod', q('cluster=c-1&namespace=ns&pod=p-1'))).toBe(true);
    expect(entityViewAvailable('pod', q('pod=p-1'))).toBe(false);
    expect(entityViewAvailable('pod', q('cluster=c-1&pod=p-1'))).toBe(false);
  });
});
