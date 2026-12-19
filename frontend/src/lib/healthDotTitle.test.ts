import { describe, it, expect } from 'vitest';
import { healthDotTitle } from './healthDotTitle';

// 2026-12-19 audit S8 (K4 a / D4 a) — nokta Problem'den kalır; ipucu Problem'siz
// yüksek hatayı "kronik" der (eşik errorTone 'err', %5). Çıkış ölçütü:
// açık Problem'i olmayan %10,57 hatalı serviste "kronik, Problem yok" görünür.
describe('healthDotTitle (HealthDot ipucu)', () => {
  it('Problem yok + yüksek hata → kronik', () => {
    expect(healthDotTitle('ok', 'tr', { errorRatePct: 10.57 })).toBe('Kronik hata %10,6, açık Problem yok');
    expect(healthDotTitle('ok', 'en', { errorRatePct: 10.57 })).toBe('Chronic errors 10.6%, no open problem');
  });
  it('eşik errorTone ile aynı: %5 kronik, %4,9 değil', () => {
    expect(healthDotTitle('ok', 'tr', { errorRatePct: 5 })).toMatch(/^Kronik/);
    expect(healthDotTitle('ok', 'tr', { errorRatePct: 4.9 })).toBe('Açık Problem yok · hata %4,9');
  });
  it('oran yoksa yalnız seviye cümlesi', () => {
    expect(healthDotTitle('ok', 'tr', {})).toBe('Açık Problem yok');
    expect(healthDotTitle('ok', 'en', { errorRatePct: null })).toBe('No open problem');
  });
  it('açık Problem varken nokta Problem\'i söyler, oran kronik demez', () => {
    expect(healthDotTitle('critical', 'tr', { errorRatePct: 12, openProblems: 1 })).toBe('Açık kritik Problem');
    expect(healthDotTitle('warning', 'en', { errorRatePct: 12, openProblems: 3 })).toBe('Open problem · 3 open problems');
  });
});
