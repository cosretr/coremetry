// aiProfiles.test.ts — v0.10.176 sözleşmesi.
import { describe, it, expect } from 'vitest';
import { slugifyProfileId, PROFILE_ID_RE, tuningSummary, endpointLabel, profileUsable, defaultRolesWarning, DEFAULT_ROLES_WARNING, parseHeaderLines, formatHeaderLines } from './aiProfiles';

describe('aiProfiles yardımcıları', () => {
  it('slug: Türkçe harfler, boşluk, sınır; sunucu regex\'iyle uyumlu', () => {
    for (const [inp, want] of [['Büyük Gemma 31B', 'buyuk-gemma-31b'], ['  --Küçük/qwen_8b  ', 'kucuk-qwen_8b'], ['Şu İş', 'su-is'], ['***', '']] as const) {
      expect(slugifyProfileId(inp)).toBe(want);
      if (want) expect(PROFILE_ID_RE.test(want)).toBe(true);
    }
    expect(slugifyProfileId('x'.repeat(60)).length).toBe(40);
  });
  it('tuning özeti: eksikler yazılmaz; sıfır sıcaklık bir DEĞERDİR', () => {
    expect(tuningSummary({})).toBe('küresel');
    expect(tuningSummary({ maxTokens: 8192, temperature: 0, timeoutS: 60 })).toBe('8k tok · t=0 · 60 s');
    expect(tuningSummary({ maxTokens: 512, temperature: null })).toBe('512 tok');
  });
  it('endpoint etiketi + kullanılabilirlik', () => {
    expect(endpointLabel('openai', 'http://vllm:8000/v1')).toBe('http://vllm:8000/v1');
    expect(endpointLabel('openai')).toBe('api.openai.com');
    expect(endpointLabel('anthropic')).toBe('api.anthropic.com');
    expect(profileUsable({ provider: 'openai', hasKey: false, baseUrl: 'http://x' })).toBe(true);
    expect(profileUsable({ provider: 'anthropic', hasKey: false })).toBe(false);
    expect(profileUsable({ provider: 'anthropic', hasKey: true })).toBe(true);
  });
});

// v0.10.534 — thinking özetin parçası; boş yazılmaz.
describe('tuningSummary thinking', () => {
  it('off/on özete girer, boş girmez', () => {
    expect(tuningSummary({ thinking: 'off' })).toBe('think=off');
    expect(tuningSummary({ maxTokens: 8192, thinking: 'on' })).toBe('8k tok · think=on');
    expect(tuningSummary({ thinking: '' })).toBe('küresel');
    expect(tuningSummary({ maxConcurrent: 6 })).toBe('6 conc'); // 2026-12-19
    expect(tuningSummary({ maxConcurrent: 0 })).toBe('küresel');
  });
});

// v0.10.1139 — varsayılan profilin rol kısıtı yalnız açık seçimde uygulanır: uyarı.
describe('defaultRolesWarning', () => {
  it('yalnız VARSAYILAN profilin rol listesi doluyken uyarır', () => {
    expect(defaultRolesWarning([{ default: true, roles: ['admin'] }, { roles: [] }])).toBe(DEFAULT_ROLES_WARNING);
    expect(defaultRolesWarning([{ default: true, roles: [] }, { roles: ['viewer'] }])).toBeNull();
    expect(defaultRolesWarning([{ default: true }])).toBeNull();
    expect(defaultRolesWarning([])).toBeNull();
    expect(DEFAULT_ROLES_WARNING).toContain('profilsiz istekler yine bu profille çalışır');
  });
});

// v0.10.1238 — profilin ek LLM başlıkları textarea'sı.
describe('parseHeaderLines / formatHeaderLines', () => {
  it('satır başına Ad: değer; boş satır atlanır; değerdeki ":" korunur', () => {
    expect(parseHeaderLines('x-cluster: test-v2\n\n  X-Url : http://a:1 ')).toEqual({ headers: { 'x-cluster': 'test-v2', 'X-Url': 'http://a:1' } });
    expect(parseHeaderLines('')).toEqual({ headers: {} });
  });
  it('":"sız ya da adsız satır hata verir', () => {
    expect(parseHeaderLines('x-cluster test-v2')).toEqual({ error: expect.stringContaining('satırı 1') });
    expect(parseHeaderLines('a: 1\n: v')).toEqual({ error: expect.stringContaining('satırı 2') });
  });
  it('format → parse gidiş-dönüş', () => {
    const h = { 'x-b': '2', 'x-cluster': 'test-v2' };
    expect(formatHeaderLines(h)).toBe('x-b: 2\nx-cluster: test-v2');
    expect(parseHeaderLines(formatHeaderLines(h))).toEqual({ headers: h });
    expect(formatHeaderLines(undefined)).toBe('');
  });
});
