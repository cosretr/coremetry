import { describe, expect, it, vi } from 'vitest';
import type { EvalReplayTurn, EvalRunSummary } from '@/lib/types';
import { emptyPromoteForm, failedSummary, latestReplayRun, parseAnon, parseList, promoteBody, reasonsText, REPLAY_TURNS_MAX, replayIds, replayNoiseRowLabel, replayPassRate, replayRowLabel, replayRowsFor, replaySummaryText, turnHref } from './failedTurnsView';

// Dil verilmeyen yardımcılar etkin dili okur; bu dosya Türkçe metni pinler.
vi.mock('@/lib/i18n', async (orig) => ({ ...(await orig<typeof import('@/lib/i18n')>()), currentLang: () => 'tr' as const }));

const turn = { exchangeId: 'ex-1', question: 'checkout kafka lag var mı', reasons: ['reask', 'verify_mismatch'], tier: 'guided' };

describe('failedTurnsView', () => {
  it('gerekçe etiketleri sırayı korur, bilinmeyen kod aynen', () => {
    expect(reasonsText(['reask', 'verify_mismatch', 'x'])).toBe('Yeniden soruldu, Doğrulayıcı uyuşmazlığı, x');
  });

  it('v0.10.2533 künye gerekçeleri etiketli (kesik, metinsiz, süre)', () => {
    expect(reasonsText(['truncated', 'empty_turn', 'deadline'])).toBe('Kesik cevap, Metinsiz tur, Süre doldu');
  });

  it('tur bağlantısı Sorular çekmecesini pencere ve soru süzgeciyle açar', () => {
    const href = new URL(turnHref(turn, 30), 'http://x');
    expect(href.pathname).toBe('/ai');
    expect(href.searchParams.get('range')).toBe('30d');
    expect(href.searchParams.get('exchange')).toBe('ex-1');
    expect(href.searchParams.get('xq')).toBe('checkout kafka lag var mı');
  });

  it('liste ve anonimleştirme ayrıştırma', () => {
    expect(parseList('a, b\n a \n\n c')).toEqual(['a', 'b', 'c']);
    expect(parseAnon('pay-api => checkout\nbad\nx = y')).toEqual([{ from: 'pay-api', to: 'checkout' }, { from: 'x', to: 'y' }]);
  });

  it('terfi gövdesi: anonimleştirme yalnız işaretliyse, boş alanlar gövdeye girmez', () => {
    const f = { ...emptyPromoteForm(turn), expectRoute: 'messaging_health', mustContain: 'lag', anonPairs: 'checkout => svc' };
    expect(promoteBody(turn, f)).toEqual({
      exchangeId: 'ex-1', reasons: ['reask', 'verify_mismatch'], expectTier: 'guided', expectRoute: 'messaging_health', mustContain: ['lag'],
    });
    expect(promoteBody(turn, { ...f, anonymize: true }).anonymize).toEqual([{ from: 'checkout', to: 'svc' }]);
    expect(promoteBody(turn, { ...f, question: 'yeni soru' }).question).toBe('yeni soru');
  });

  it('özet cümlesi', () => {
    expect(failedSummary(0, 0, 7, false)).toBe('Son 7 günde CoSRE turu yok.');
    expect(failedSummary(5, 50, 7, true)).toContain('(%10)');
  });
});

describe('failedTurnsView — replay dilim 1', () => {
  const base: EvalRunSummary = { id: 'ev-1', status: 'done', startedAt: '', updatedAt: '', finishedAt: '', startedBy: '', appVersion: '', promptVersion: '',
    model: '', profileId: 'pa', surfaces: ['replay'], total: 6, done: 6, pass: 3, fail: 1, skipped: 2, rubricMean: 0, error: '', bySurface: [] };
  const turnA: EvalReplayTurn = { exchangeId: 't1', profile: 'pa', verdict: 'fail', runs: 3, pass: 2, fail: 1, notGradable: 0, calls: 6, divergences: 1 };
  const run: EvalRunSummary = { ...base, replay: { pass: 3, fail: 1, notGradable: 2, lossy: 1, calls: 20, divergences: 4, divergenceRate: 0.2,
    turns: [turnA, { ...turnA, exchangeId: 't2', verdict: 'not_gradable', pass: 0, fail: 0, notGradable: 3, lossy: true }] } };

  it('en yeni replay koşusu yüzey listesinden', () => {
    expect(latestReplayRun([{ ...base, id: 'x', surfaces: [] }, run, { ...base, id: 'old' }])?.id).toBe('ev-1');
    expect(latestReplayRun(undefined)).toBeUndefined();
  });

  it('satır sonucu: karar + geçen/koşu, çok profilde profil adı', () => {
    expect(replayRowsFor(run, 't1')).toHaveLength(1);
    expect(replayRowLabel(turnA, false)).toBe('kaldı 2/3');
    expect(replayRowLabel(turnA, true)).toBe('pa: kaldı 2/3');
    expect(replayRowLabel({ ...turnA, verdict: 'not_gradable' }, false)).toBe('derecelendirilemez');
  });

  it('özet: sayaçlar, kayıplı, ayrışma oranı; sürerken ilerleme', () => {
    expect(replaySummaryText(run)).toBe('Yeniden koşu: 3 geçti · 1 kaldı · 2 derecelendirilemez · kayıplı tur 1 · ayrışma 4/20 (%20)');
    expect(replaySummaryText({ ...run, status: 'running', done: 2 })).toBe('Yeniden koşu sürüyor: 2/6');
    expect(replaySummaryText(undefined)).toBe('');
  });

  it('yeniden koşulacak kimlikler sunucu tavanında kesilir', () => {
    const many = Array.from({ length: REPLAY_TURNS_MAX + 5 }, (_, i) => ({ exchangeId: `e${i}` }));
    expect(replayIds(many)).toHaveLength(REPLAY_TURNS_MAX);
    expect(replayIds(many)[0]).toBe('e0');
  });
});

describe('failedTurnsView — replay dilim 2 (gürültü)', () => {
  const base: EvalRunSummary = { id: 'ev-2', status: 'done', startedAt: '', updatedAt: '', finishedAt: '', startedBy: '', appVersion: '', promptVersion: '',
    model: '', profileId: 'pa', surfaces: ['replay'], total: 6, done: 6, pass: 4, fail: 2, skipped: 0, rubricMean: 0, error: '', bySurface: [] };
  const turnA: EvalReplayTurn = { exchangeId: 't1', profile: 'pa', verdict: 'pass', runs: 3, pass: 3, fail: 0, notGradable: 0, calls: 6, divergences: 0,
    noise: { verdict: 'fail', runs: 3, pass: 1, fail: 2, notGradable: 0, calls: 8, divergences: 2, noise: 5 } };
  const run: EvalRunSummary = { ...base, replay: { pass: 3, fail: 0, notGradable: 0, lossy: 0, calls: 6, divergences: 0, divergenceRate: 0, turns: [turnA],
    noise: { seed: 20261205, pass: 1, fail: 2, notGradable: 0, calls: 8, divergences: 2, divergenceRate: 0.25, noise: 5 } } };

  it('geçme oranı: derecelendirilebilir koşu yoksa boş', () => {
    expect(replayPassRate(3, 1)).toBe('%75');
    expect(replayPassRate(0, 0)).toBe('');
  });

  it('özet iki kolu yan yana verir: geçme oranı, ayrışma, gürültü parçası, tohum', () => {
    expect(replaySummaryText(run)).toBe('Yeniden koşu — temiz geçme %100: 3 geçti · 0 kaldı · 0 derecelendirilemez · ayrışma 0/6 (%0)'
      + ' | gürültülü geçme %33,3: 1 geçti · 2 kaldı · 0 derecelendirilemez · ayrışma 2/8 (%25) · gürültü parçası 5 · tohum 20261205');
  });

  it('satır: gürültülü kol etiketi; gürültüsüz koşuda boş', () => {
    expect(replayNoiseRowLabel(turnA)).toBe('gürültülü: kaldı 1/3');
    expect(replayNoiseRowLabel({ ...turnA, noise: undefined })).toBe('');
  });
});
