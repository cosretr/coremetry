// v0.10.1533 (Problem standardı R5) — bildirim politikası ekranının saf çekirdeği.
import { describe, it, expect, vi } from 'vitest';
import { holdLabel, enforceReadiness, parseDigestTimes, reductionPct, questionUrlError, openHoldSummary, burnDefaultSummary } from './notifyPolicyForm';
import type { NotifyReplayReport } from './types';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

const rep = (checked: number, held: number) => ({ recall: { checked, held, pass: held === 0, cases: [], outOfFunnel: 0, notFound: 0 } }) as unknown as NotifyReplayReport;

describe('enforceReadiness (D8)', () => {
  it('replay yok / işaret yok / tutulan var → kapalı; %100 → açık', () => {
    expect(enforceReadiness(null).ok).toBe(false);
    expect(enforceReadiness(rep(0, 0)).ok).toBe(false);
    const r = enforceReadiness(rep(10, 1));
    expect(r.ok).toBe(false);
    expect(r.text).toContain('%90');
    expect(enforceReadiness(rep(10, 0))).toEqual({ ok: true, text: 'Recall %100 — 10 gerçek olayın hepsi yeni barla da bildirilirdi.' });
  });
});

describe('holdLabel', () => {
  it.each([['p3:digest', 'P3 → özet'], ['gate:G1', 'düşük güven (G1)'], ['impact:error', 'etki tabanı (hata)'], ['x', 'x']])('%s', (c, w) => {
    expect(holdLabel(c)).toBe(w);
  });
});

describe('parseDigestTimes', () => {
  it('ayrıştırır, sıralar, tekrarı atar', () => {
    expect(parseDigestTimes('16:00, 09:00 09:00')).toEqual({ times: ['09:00', '16:00'] });
  });
  it('bozuk saat', () => { expect(parseDigestTimes('9:00').error).toContain('SS:DD'); });
  it('en çok 6', () => { expect(parseDigestTimes('01:00 02:00 03:00 04:00 05:00 06:00 07:00').error).toBeTruthy(); });
});

it('reductionPct', () => {
  expect(reductionPct(100, 30)).toBe(70);
  expect(reductionPct(0, 0)).toBeNull();
});

// v0.10.2540 — soru kanalı linki (Go ValidateQuestionChannelURL tablosunun aynası).
describe('questionUrlError', () => {
  it.each(['', '  ', 'https://zoom.example.test/j/1', 'HTTP://zoom.example.test/j/1?a=1&b=2'])('geçer: %s', u => {
    expect(questionUrlError(u)).toBeUndefined();
  });
  it.each(['javascript:alert(1)', 'data:text/html,x', 'zoom.example.test/j/1', 'https://', 'https://zoom.example.test/a b',
    'https://zoom.example.test/<x>', 'https://zoom.example.test/a|b', `https://zoom.example.test/${'a'.repeat(520)}`])('reddedilir: %s', u => {
    expect(questionUrlError(u)).toBeTruthy();
  });
});

describe('openHoldSummary', () => {
  it('summarises drops, P1 exemptions, reopen / escalation / real counts', () => {
    const txt = openHoldSummary({
      mode: 'shadow', holdSec: 90, eligible: 40, wouldDrop: 7, byPriority: { P3: 5, P2: 2 }, byFamily: { error: 7 },
      p1Exempt: 1, reopened: 3, escalated: 0, real: 0, drops: [],
    }, 7);
    expect(txt).toBe('Açılış bekletmesi: son 7 günde 90 sn bekletme 40 açılıştan 7 bildirimi düşürürdü · P2 2 · P3 5 · P1 muaf (bekletmede kapandı, yine gider) 1 · sonra 24 sa içinde yeniden açılan 3 · yükselen 0 · “Gerçek problem” / onaylı vaka 0');
  });
  it('handles missing section and zero hold', () => {
    expect(openHoldSummary(undefined, 14)).toBe('');
    expect(openHoldSummary({ mode: 'off', holdSec: 0, eligible: 0, wouldDrop: 0, byPriority: {}, byFamily: {}, p1Exempt: 0, reopened: 0, escalated: 0, real: 0, drops: [] }, 14))
      .toContain('0');
  });
});

describe('burnDefaultSummary (v0.10.2579)', () => {
  const base = {
    sloSource: 'varsayılan', mode: 'shadow' as const, availabilityTarget: 0.995, windowDays: 30, evaluated: true,
    servicesMeasured: 12, servicesExplicit: 3, breachHours: 9, episodes: 4, episodesBySeverity: { critical: 1, warning: 3 },
    extra: 2, sentMeasured: 20, fewer: 15, fewerByPriority: { P2: 10, P1: 5 }, sentUnmeasured: 6, sentExplicit: 1,
    truncated: false, list: [],
  };
  it('kaynağı "varsayılan" yazar; fazla / eksik sayıları', () => {
    const txt = burnDefaultSummary(base, 14);
    expect(txt).toContain('varsayılan SLO %99,5 / 30 gün');
    expect(txt).toContain('+2 bildirim');
    expect(txt).toContain('−15 / 20 bildirim (P1 5 · P2 10)');
    expect(txt).toContain('kendi SLO’su olan 3 servis dışarıda');
  });
  it('hesaplanamadı / yok', () => {
    expect(burnDefaultSummary({ ...base, evaluated: false, error: 'x' }, 14)).toContain('hesaplanamadı — x');
    expect(burnDefaultSummary(undefined, 14)).toBe('');
  });
});
