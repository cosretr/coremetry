// v0.10.1153 — /ai "CoSRE etkileşimleri" görünüm modeli (SAF).
import { describe, expect, it, vi } from 'vitest';
import type { AIExchange } from '@/lib/types';
import {
  noLlmLabel, exchangeCallsSummary, exchangeFeedbackLabel, exchangeModelLabel, exchangeTokensKey,
  exchangeTierLabel, exchangeTokensLabel, exchangeUsedLLM, exchangeLoopRounds, exchangeLoopTiming, fmtTokenK,
  AI_EXCHANGES_QUERY_FIELDS, aiExchangesQueryKey, aiExchangesRequestParams,
  exchangeConversationHref, exchangeFeedbackCounts, exchangeStatusBadge,
  parseExchangeFeedbackFilter, type AIExchangesQueryParams,
} from './exchangeView';

// Dil verilmeyen yardımcılar etkin dili okur; bu dosya Türkçe metni pinler.
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), currentLang: () => 'tr' as const }));

const base: AIExchange = {
  exchangeId: 'aaaa0000aaaa0000aaaa0000aaaa0000', createdAt: 1, tier: 'scope', question: '/help',
  status: 'ok', durationMs: 3, llmCalls: 0, inputTokens: 0, outputTokens: 0, models: [], calls: [],
};

describe('exchangeView', () => {
  it('LLM\'siz tur "LLM yok" işaretini ve token yerine — gösterir', () => {
    expect(exchangeUsedLLM(base)).toBe(false);
    expect(exchangeModelLabel(base)).toBe(noLlmLabel());
    expect(exchangeTokensLabel(base)).toBe('—');
    expect(exchangeCallsSummary(base)).toBe(noLlmLabel());
  });

  it('LLM\'li tur modelleri, profili ve token toplamını gösterir', () => {
    const ex: AIExchange = {
      ...base, tier: 'wiki', llmCalls: 2, inputTokens: 950, outputTokens: 205, models: ['gemma4'], profileId: 'local',
      calls: [
        { id: '1', createdAt: 1, surface: 'wiki-select', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 50, outputTokens: 5, status: 'ok', llm: true },
        { id: '2', createdAt: 2, surface: 'wiki-chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 900, outputTokens: 200, status: 'ok', llm: true },
      ],
    };
    expect(exchangeModelLabel(ex)).toBe('gemma4 (local)');
    expect(exchangeTokensLabel(ex)).toBe('950 / 205');
    expect(exchangeCallsSummary(ex)).toBe('2 model çağrısı');
  });

  it('işaret satırları model çağrısı sayılmaz', () => {
    const ex: AIExchange = {
      ...base, tier: 'intent', llmCalls: 1, models: ['qwen3'],
      calls: [
        { id: '1', createdAt: 1, surface: 'chat-intent', provider: 'openai', model: 'qwen3', durationMs: 1, inputTokens: 1, outputTokens: 1, status: 'ok', llm: true },
        { id: '2', createdAt: 2, surface: 'chat-offtopic', provider: 'openai', model: 'qwen3', durationMs: 0, inputTokens: 0, outputTokens: 0, status: 'ok', llm: false },
      ],
    };
    expect(exchangeCallsSummary(ex)).toBe('1 model çağrısı · 1 işaret satırı');
  });

  it('v0.10.2295 — serbest döngü: satır sayısı model çağrısı diye okunmaz, token turların toplamıdır', () => {
    const ex: AIExchange = {
      ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'],
      calls: [
        { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 90000, outputTokens: 400, status: 'ok', llm: true },
      ],
    };
    expect(exchangeCallsSummary(ex)).toBe('1 çağrı kaydı (döngü turlarının toplamı)');
    expect(exchangeTokensKey(ex)).toBe('Token (turların toplamı, gir / çık)');
    expect(exchangeTokensKey({ tier: 'intent' })).toBe('Token (gir / çık)');
  });

  it('v0.10.2297 — döngü satırı tur sayısını bildiriyorsa başlık turu ve en büyük prompt\'u söyler', () => {
    const ex: AIExchange = {
      ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'],
      calls: [
        { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 92100, outputTokens: 400, status: 'ok', llm: true, modelRounds: 3, peakInputTokens: 34100 },
      ],
    };
    expect(exchangeCallsSummary(ex)).toBe('3 tur · en büyük prompt 34.1K token');
    expect(exchangeLoopRounds(ex)).toEqual({ rounds: 3, peakInputTokens: 34100 });
  });

  it('v0.10.2340 — bağlam daraltması olduysa tur satırı kısaltılan sonuç sayısını söyler', () => {
    const call = { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 92100, outputTokens: 400, status: 'ok', llm: true, modelRounds: 5, peakInputTokens: 26100 };
    const ex: AIExchange = { ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'], calls: [{ ...call, loopCompactedResults: 3 }] };
    expect(exchangeCallsSummary(ex)).toBe('5 tur · en büyük prompt 26.1K token · bağlam daraltıldı: 3 araç sonucu kısaltıldı');
    const none: AIExchange = { ...ex, calls: [{ ...call, loopCompactedResults: 0 }] };
    expect(exchangeCallsSummary(none)).toBe('5 tur · en büyük prompt 26.1K token');
  });

  it('v0.10.2297 — tur bilinmiyorsa (eski satır / 0) v0.10.2295 metni aynen; döngü dışı kademe tur göstermez', () => {
    const call = { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 90000, outputTokens: 400, status: 'ok', llm: true };
    const old: AIExchange = { ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'], calls: [call] };
    expect(exchangeCallsSummary(old)).toBe('1 çağrı kaydı (döngü turlarının toplamı)');
    expect(exchangeLoopRounds(old)).toBeNull();
    const zero: AIExchange = { ...old, calls: [{ ...call, modelRounds: 0, peakInputTokens: 0 }] };
    expect(exchangeCallsSummary(zero)).toBe('1 çağrı kaydı (döngü turlarının toplamı)');
    const intent: AIExchange = { ...old, tier: 'intent', calls: [{ ...call, modelRounds: 3, peakInputTokens: 34100 }] };
    expect(exchangeCallsSummary(intent)).toBe('1 model çağrısı');
    expect(fmtTokenK(950)).toBe('950');
  });

  it('v0.10.2318 — döngü süreleri satırı: bilinen değerler tek satırda', () => {
    const call = { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 9000, outputTokens: 400, status: 'ok', llm: true, modelRounds: 3, peakInputTokens: 3400 };
    const ex: AIExchange = {
      ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'],
      calls: [{ ...call, ttftMs: 2100, loopModelMs: 9400, loopToolMs: 1800, loopToolCalls: 4, loopMaxRoundToolCalls: 2 }],
    };
    expect(exchangeLoopTiming(ex)).toBe('ilk token 2.1 sn · model 9.4 sn · araç 1.8 sn · 4 araç çağrısı (bir turda en çok 2)');
    // Bilinmeyen parça yazılmaz (buffered uç: TTFT 0; araçsız tur).
    const partial: AIExchange = { ...ex, calls: [{ ...call, loopModelMs: 3200 }] };
    expect(exchangeLoopTiming(partial)).toBe('model 3.2 sn');
  });

  it('v0.10.2318 — döngü süreleri bilinmiyorsa satır yok (eski satır, 0, döngü dışı kademe)', () => {
    const call = { id: '1', createdAt: 1, surface: 'chat', provider: 'openai', model: 'gemma4', durationMs: 1, inputTokens: 9000, outputTokens: 400, status: 'ok', llm: true };
    const old: AIExchange = { ...base, tier: 'loop', llmCalls: 1, models: ['gemma4'], calls: [call] };
    expect(exchangeLoopTiming(old)).toBeNull();
    const zero: AIExchange = { ...old, calls: [{ ...call, modelRounds: 3, ttftMs: 0, loopModelMs: 0, loopToolMs: 0, loopToolCalls: 0, loopMaxRoundToolCalls: 0 }] };
    expect(exchangeLoopTiming(zero)).toBeNull();
    const intent: AIExchange = { ...old, tier: 'intent', calls: [{ ...call, modelRounds: 3, ttftMs: 900, loopModelMs: 900 }] };
    expect(exchangeLoopTiming(intent)).toBeNull();
  });

  it('kademe + rota etiketi; bilinmeyen kademe adıyla kalır', () => {
    expect(exchangeTierLabel({ tier: 'guided', route: 'service_health' })).toBe('Guided · service_health');
    expect(exchangeTierLabel({ tier: 'scope' })).toBe('Kapsam / komut');
    expect(exchangeTierLabel({ tier: 'yeni' })).toBe('yeni');
  });

  it('geri bildirim', () => {
    expect(exchangeFeedbackLabel({ feedback: 1 })).toBe('👍');
    expect(exchangeFeedbackLabel({ feedback: -1 })).toBe('👎');
    expect(exchangeFeedbackLabel({})).toBe('—');
  });
});

// ── v0.10.1280 — CoSRE adım 8: /ai 👍/👎 süzgeci + arşiv bağı ─────────────

describe('aiExchangesQueryKey — anahtar isteğin TÜM girdilerini taşır', () => {
  const base: AIExchangesQueryParams = { from: 1, to: 2, limit: 100, offset: 0, feedback: '', q: '', user: '', tier: '' };
  it('her alan anahtar listesinde (yeni girdi unutulamaz)', () => {
    // Örnek nesnenin HER alanı listede olmalı: tip bir alan kazanıp liste
    // kazanmazsa bu kırmızı (anahtar o girdiyi görmezdi).
    expect([...AI_EXCHANGES_QUERY_FIELDS].sort()).toEqual(Object.keys(base).sort());
  });
  it.each([
    ['from', { from: 9 }],
    ['to', { to: 9 }],
    ['limit', { limit: 50 }],
    ['feedback', { feedback: 'down' }],
    ['offset', { offset: 100 }],
    ['q', { q: 'x' }],
    ['user', { user: 'u' }],
    ['tier', { tier: 'loop' }],
  ] as const)('%s değişince anahtar değişir', (_name, patch) => {
    const a = JSON.stringify(aiExchangesQueryKey(base));
    const b = JSON.stringify(aiExchangesQueryKey({ ...base, ...patch } as AIExchangesQueryParams));
    expect(b).not.toBe(a);
  });
  it('aynı girdiler aynı anahtar', () => {
    expect(aiExchangesQueryKey({ ...base })).toEqual(aiExchangesQueryKey(base));
  });
  it('süzgeç yoksa istek feedback alanı TAŞIMAZ (eski gövde); varsa taşır', () => {
    expect('feedback' in aiExchangesRequestParams(base)).toBe(false);
    expect(aiExchangesRequestParams({ ...base, feedback: 'down' }).feedback).toBe('down');
  });
});

describe('exchange 👍/👎 görünümü', () => {
  it('süzgeç URL değeri kapalı kümeye', () => {
    expect(parseExchangeFeedbackFilter('down')).toBe('down');
    expect(parseExchangeFeedbackFilter('up')).toBe('up');
    expect(parseExchangeFeedbackFilter('rated')).toBe('rated');
    expect(parseExchangeFeedbackFilter('DOWN')).toBe('');
    expect(parseExchangeFeedbackFilter(null)).toBe('');
  });
  it('👎 hazır nedeni oyun yanında', () => {
    expect(exchangeFeedbackLabel({ feedback: -1, feedbackReason: 'incomplete' })).toBe('👎 eksik');
    expect(exchangeFeedbackLabel({ feedback: 1, feedbackReason: 'wrong' })).toBe('👍');
  });
  it('sayım', () => {
    expect(exchangeFeedbackCounts([{ feedback: 1 }, { feedback: -1 }, { feedback: -1 }, {}])).toEqual({ up: 1, down: 2 });
  });
  it('sonuç rozeti: iptal arıza rengi almaz', () => {
    expect(exchangeStatusBadge({ status: 'ok' })).toEqual({ label: 'ok', cls: 'b-gray' });
    expect(exchangeStatusBadge({ status: 'aborted' })).toEqual({ label: 'iptal', cls: 'b-warn' });
    expect(exchangeStatusBadge({ status: 'not_found' })).toEqual({ label: 'bulunamadı', cls: 'b-gray' });
    expect(exchangeStatusBadge({ status: 'error' })).toEqual({ label: 'hata', cls: 'b-err' });
  });
  it('arşiv bağı yalnız konuşma kimliği varken', () => {
    expect(exchangeConversationHref({ conversationId: 'a b' })).toBe('/cosre?chat=a%20b');
    expect(exchangeConversationHref({})).toBeNull();
  });
});
