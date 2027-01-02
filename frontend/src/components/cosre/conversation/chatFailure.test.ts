// chatFailure.test — v0.10.2533 (chat-improvement dilim 7): v2 hata metni tablosu.
import { describe, it, expect } from 'vitest';
import { cosreFailure, failureClassOf, isNetworkFailure } from './chatFailure';

describe('cosreFailure', () => {
  it.each([
    ['Failed to fetch', true, undefined, 'disconnect'],
    ['TypeError: network error', true, undefined, 'disconnect'],
    ['Load failed', true, undefined, 'disconnect'],
    ['stream closed before completion', true, 'closed', 'disconnect'],
    ['Failed to fetch', false, undefined, 'offline'],
    ['something odd', false, undefined, 'offline'],
    ['Bu alışveriş 3 dakika tavanına dayandı ve durduruldu.', true, 'deadline', 'server'],
    ['Soru bağlam penceresine sığmadı.', true, undefined, 'server'],
    ['provider 429: Too Many Requests', true, 'quota', 'hint'],
    ['anthropic 401: {"type":"error","error":{"type":"authentication_error"}}', true, 'unknown', 'hint'], // v0.10.2543
    ['AI copilot not configured', true, undefined, 'hint'],
    ['internal: unexpected token at offset 12', true, 'unknown', 'unknown'],
    ['', true, undefined, 'unknown'],
    ['openai-compat stream read: unexpected EOF', true, 'model_cut', 'hint'],
    ['openai-compat stream read: context deadline exceeded', true, 'model_timeout', 'hint'],
  ] as const)('%s (online=%s, class=%s) → %s', (raw, online, cls, kind) => {
    expect(cosreFailure(raw, { online, cls }).kind).toBe(kind);
  });

  it('tanınmayan hata ham basılmaz: genel cümle, ham metin ayrıntıda', () => {
    const v = cosreFailure('internal: unexpected token at offset 12', { online: true });
    expect(v.text).not.toContain('unexpected token');
    expect(v.text).toContain('tamamlayamadı');
    expect(v.raw).toBe('internal: unexpected token at offset 12');
  });

  it('kopma metni otomatik yeniden gönderim yapılmadığını söyler', () => {
    const v = cosreFailure('Failed to fetch', { online: true });
    expect(v.text).toContain('kendiliğinden yeniden gönderilmedi');
    expect(v.raw).toBe('Failed to fetch');
  });

  it('sunucu cümlesi olduğu gibi, ayrıntısız', () => {
    const v = cosreFailure('Bu alışveriş 3 dakika tavanına dayandı.', { online: true, cls: 'deadline' });
    expect(v).toEqual({ kind: 'server', text: 'Bu alışveriş 3 dakika tavanına dayandı.', raw: null });
  });

  it('isNetworkFailure / failureClassOf', () => {
    expect(isNetworkFailure('x', 'closed')).toBe(true);
    expect(isNetworkFailure('quota exceeded')).toBe(false);
    expect(failureClassOf([{ type: 'text' }, { type: 'data-error', data: { class: 'closed', raw: 'r' } }])).toBe('closed');
    expect(failureClassOf([{ type: 'text' }])).toBeUndefined();
  });
});

// v0.10.2553 — sohbet hata metinleri varsayılan "sen" hitabıyla (istemin 1. kuralı; durum hitabı statik katalogda yok).
describe('hata metinleri — hitap', () => {
  it('"siz" eki yok', async () => {
    const { t } = await import('@/lib/i18n');
    for (const k of ['cosre.fail.offline', 'cosre.fail.generic', 'cosre.empty.answer']) {
      const s = t(k, 'tr');
      expect(s).toMatch(/bilirsin\.$/);
      expect(s).not.toMatch(/siniz|sınız/);
    }
  });
});
