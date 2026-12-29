// v0.10.2606 — elle adım nokta tavanı (24 sa × 1 dk).
import { describe, expect, it, vi } from 'vitest';
import { effectiveStepSec, MANUAL_MAX_POINTS } from './run';
import { stepText } from './result';

vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig())); // metinler Türkçe sabitlenir

describe('elle adım tavanı', () => {
  it('24 saatte 1 dk aynen, 7 günde büyütülür, otomatik değişmez', () => {
    expect(effectiveStepSec({ step: 60 }, 86400)).toBe(60);
    const week = effectiveStepSec({ step: 60 }, 7 * 86400);
    expect(week).toBeGreaterThan(60);
    expect((7 * 86400) / week).toBeLessThanOrEqual(MANUAL_MAX_POINTS);
    expect(effectiveStepSec({ step: 3600 }, 7 * 86400)).toBe(3600); // kaba elle adım dokunulmaz
  });
  it('büyütülen adım metinde söylenir', () => {
    expect(stepText(600, false, 60)).toBe('10 dk (elle 1 dk, aralık için büyütüldü)');
    expect(stepText(60, false, 60)).toBe('1 dk (elle)');
    expect(stepText(2520, true, 0)).toBe('42 dk (otomatik)');
  });
});
