// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  entityViewAvailable, pickEntityView, readEntityViewPref, resetEntityViewPrefForTest, writeEntityViewPref,
} from './entityView';
import { STORAGE_KEYS } from './storage';

const q = (s: string) => new URLSearchParams(s);

const mem = new Map<string, string>();
function stubStorage() {
  mem.clear();
  vi.stubGlobal('localStorage', {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => { mem.set(k, String(v)); },
    removeItem: (k: string) => { mem.delete(k); },
  });
}
beforeEach(stubStorage);
afterEach(() => {
  vi.unstubAllGlobals();
  resetEntityViewPrefForTest();
});

describe('entityView — görünüm kararı', () => {
  it('anahtar kapalıyken her zaman klasik (tercih ve adres ne olursa olsun)', () => {
    expect(pickEntityView(false, 'new', true)).toBe('classic');
    expect(pickEntityView(false, 'classic', true)).toBe('classic');
  });
  it('anahtar açık: tercih yeni + adres çizilebilir → yeni; aksi klasik', () => {
    expect(pickEntityView(true, 'new', true)).toBe('new');
    expect(pickEntityView(true, 'classic', true)).toBe('classic');
    expect(pickEntityView(true, 'new', false)).toBe('classic');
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

describe('entityView — tarayıcı tercihi', () => {
  it('varsayılan yeni; "classic" yazılır ve okunur; "new" kaydı siler', () => {
    expect(readEntityViewPref()).toBe('new');
    writeEntityViewPref('classic');
    expect(localStorage.getItem(STORAGE_KEYS.entityView)).toBe('classic');
    resetEntityViewPrefForTest();
    expect(readEntityViewPref()).toBe('classic'); // depodan
    writeEntityViewPref('new');
    expect(localStorage.getItem(STORAGE_KEYS.entityView)).toBeNull();
  });
  it('depo atıyorsa (gizli sekme): okuma yeni görünüme düşer, seçim sekme belleğinde yaşar', () => {
    const denied = () => { throw new Error('denied'); };
    vi.stubGlobal('localStorage', { getItem: denied, setItem: denied, removeItem: denied });
    expect(readEntityViewPref()).toBe('new');
    expect(() => writeEntityViewPref('classic')).not.toThrow();
    expect(readEntityViewPref()).toBe('classic');
  });
  it('bozuk kayıt yeni görünüm sayılır', () => {
    localStorage.setItem(STORAGE_KEYS.entityView, 'garbage');
    expect(readEntityViewPref()).toBe('new');
  });
});
