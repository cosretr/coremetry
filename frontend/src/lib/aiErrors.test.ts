import { describe, expect, it } from 'vitest';
import { aiErrorHint } from './aiErrors';

// v0.9.200 — sağlayıcı hata sınıflandırması: 429/kota, timeout, ağ.
describe('aiErrorHint', () => {
  it('maps quota/429 class', () => {
    expect(aiErrorHint('openai-compat 429: {"error":{"code":429,"message":"You exceeded your current quota"}}')).toMatch(/kotası/);
    expect(aiErrorHint('Rate limit reached')).toMatch(/kotası/);
    expect(aiErrorHint('RESOURCE_EXHAUSTED')).toMatch(/kotası/);
  });
  it('maps timeout + network classes', () => {
    expect(aiErrorHint('context deadline exceeded')).toMatch(/zaman aşımı/);
    expect(aiErrorHint('dial tcp 10.0.0.1:8000: connection refused')).toMatch(/ulaşılamıyor/);
  });
  it('returns null for unknown errors (caller shows raw)', () => {
    expect(aiErrorHint('parse error: unexpected token')).toBeNull();
  });
  // v0.10.2543 — kimlik doğrulama reddi: genel "tamamlayamadı" yerine neyin düzeltileceği.
  it('maps auth rejection (401 / 403)', () => {
    for (const raw of [
      'anthropic 401: {"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}',
      'openai-compat 403: permission_denied', 'provider returned Unauthorized', 'Incorrect API key provided',
    ]) expect(aiErrorHint(raw), raw).toMatch(/API anahtarı geçersiz/);
    expect(aiErrorHint('trace 4011 spans read')).toBeNull(); // sayı içinde 401 eşleşmez
  });
});
