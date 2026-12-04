// convState.test.ts — v0.10.2325: konuşma bağlamı satırı ve yankı (SAF).
import { describe, it, expect } from 'vitest';
import type { CosreUIMessage } from '@/lib/cosre/resetReducer';
import { convStateLine, convWindow, latestConvState, withStateEcho, withWindowDrop } from './convState';

const msg = (role: 'user' | 'assistant', parts: unknown[]): CosreUIMessage => ({ id: Math.random().toString(36), role, parts } as unknown as CosreUIMessage);
const st = (data: Record<string, unknown>) => ({ type: 'data-state', id: 'state', data });

describe('convState', () => {
  it('son durum taşıyan asistan mesajı; satır servis · pencere · ortam', () => {
    const ms = [
      msg('assistant', [st({ service: 'orders', updatedAt: 1 })]),
      msg('user', [{ type: 'text', text: 'peki dün?' }]),
      msg('assistant', [st({ service: 'checkout', updatedAt: 2 }), st({ service: 'checkout', env: 'prod', window: { rangeS: 21600, label: 'dün sabah (06:00–12:00)' }, updatedAt: 3 })]),
      msg('assistant', [{ type: 'text', text: 'durumsuz' }]),
    ];
    const s = latestConvState(ms);
    expect(s?.updatedAt).toBe(3);
    expect(convStateLine(s)).toBe('checkout · dün sabah (06:00–12:00) · prod');
  });
  it('durum yoksa satır ve yankı yok', () => {
    expect(convStateLine(latestConvState([msg('assistant', [{ type: 'text', text: 'x' }])]))).toBe('');
    expect(withStateEcho({ a: 1 }, null)).toEqual({ a: 1 });
    expect(withStateEcho(undefined, { service: 'payments', updatedAt: 9 })).toEqual({ state: { service: 'payments', updatedAt: 9 } });
  });
  it('v0.10.2525 — kanal / fonksiyon kodunun sözlük adı; ad yoksa kod aynen', () => {
    const st = { service: 'orders', channelCode: 'CHX', functionCode: 'FNX1', updatedAt: 1 };
    expect(convStateLine(st, { channel: 'Mobil' })).toBe('orders · kanal CHX · Mobil · fonksiyon FNX1');
    expect(convStateLine(st)).toBe('orders · kanal CHX · fonksiyon FNX1');
  });
  it('v0.10.2356 — istemci IP yuvası satırda', () => {
    expect(convStateLine({ service: 'orders', clientIp: '198.51.100.7', updatedAt: 1 })).toBe('orders · istemci 198.51.100.7');
  });
});

describe('v0.10.2550 — konuşmanın açık penceresi', () => {
  it('yalnız explicit pencere çip olur; kapsam satırı pencere taşımaz', () => {
    expect(convWindow({ window: { rangeS: 3600, label: 'son 1 saat' }, updatedAt: 1 })).toBeNull();
    expect(convWindow({ window: { rangeS: 3600, label: 'son 1 saat', explicit: true }, updatedAt: 1 })).toEqual({ key: '3600:0:son 1 saat', label: 'son 1 saat' });
    expect(convStateLine({ service: 'svc-a', env: 'prod', window: { rangeS: 3600, label: 'son 1 saat' }, updatedAt: 1 }, undefined, { noWindow: true })).toBe('svc-a · prod');
  });
  it('✕ ile düşen pencere: istek statePatch clear window taşır', () => {
    expect(withWindowDrop({ a: 1 }, false)).toEqual({ a: 1 });
    expect(withWindowDrop({ a: 1 }, true)).toEqual({ a: 1, statePatch: { clear: ['window'] } });
  });
});
