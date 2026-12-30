// @vitest-environment jsdom
// aiPanels.lang.test.tsx — 2026-12-29 (operatör: "Çevrilmemiş Türkçe metinleri
// düzelt"): /ai panelleri İngilizce arayüzde Türkçe metin basıyordu (sabit
// kolon / etiket / ipucu). Çivilenen: `ui.ai.` kataloğu iki dilde eş, İngilizce
// tarafı Türkçe harf taşımaz; saf yardımcılar EN'de Türkçe basmaz, TR metni
// öncekiyle aynıdır; panel dil değişince veriyi yeniden İSTEMEZ.
import { describe, it, expect, vi, afterEach } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { EN, EN_EAGER } from '@/lib/i18n.en';
import { TR } from '@/lib/i18n.tr';
import { setUserLang, type Lang } from '@/lib/i18n';
import type { AIBudgetStatus, AIExchangeCall, EvalReplayTurn, EvalRunSummary, RCAConfidenceBucket, RCAVerdictQuality, RouterGap, SREEvalCompare, SREReplayRun } from '@/lib/types';
import { budgetVerdict } from './aiBudgetView';
import { pct, prefixStatsLine, reasonLabel as signalLabel } from './cosreQualityView';
import { FAIL_REASON_KEY, failedSummary, reasonsText, replayNoiseRowLabel, replayRowLabel, replaySummaryText } from './failedTurnsView';
import { evalReadinessHint, pendingCounterText, suggestionSourceLabel } from './pendingCasesView';
import { rcaBucketLabel, rcaBucketSatisfaction, rcaCalibrationNote, rcaPctText, rcaSatisfactionText } from './rcaQualityView';
import { gapChainTitle, gapKindOptions } from './routerGapsView';
import { routingReasonLabel, routingReasonTitle, routingSummary, routingTierLabel } from './routingReportView';
import { exchangeCallsSummary, exchangeFeedbackFilters, exchangeLoopTiming, exchangeModelLabel, exchangeStatusBadge, exchangeSubjectLabel, exchangeTierOptions, exchangeTokensKey } from './exchangeView';
import { CATEGORY_KEY, HYP_KIND_KEY, caseStateLabel, categoryLabel, compareNote, coveragePct, detOutcomeText, evalDelta, evalDuration, evalPct, hitLabel, hypKindLabel, independentTop1, ratioText, runMode, validateEvalForm } from './sreEvalView';
import { GRADE_ORDER, VERDICT_TONE, deltaText, gradeLabel, pathCell, pathTitle, pctText, reportMode, runLabel, runTitle, scoreText, verdictLabel } from './sreReplayView';

const TURKISH = /[çğıöşüÇĞİÖŞÜ]/;
// Türkçe harfi olmayan ama İngilizce ekranda görünmemesi gereken sözcükler.
const TURKISH_WORDS = /\b(tur|turlar|vaka|token gir|kaynak|servis|neden|durum|puan|soru|kademe|yok|hata|iptal|kayma|taban|aday|erken|olay|problemler)\b/i;

const m = vi.hoisted(() => ({ calls: 0 }));
vi.mock('@/lib/api', () => ({
  api: {
    cosreQuality: vi.fn(async () => {
      m.calls++;
      return {
        answers: [{ exchangeId: 'x1', createdAt: '2026-12-01T10:00:00Z', score: 0.2, question: 'why is checkout slow', answer: 'a',
          reasons: ['rephrase', 'thumbs_down', 'copy'], tier: 'loop', tools: ['get_service'], userEmail: 'a@example.com' }],
        tools: [{ tool: 'get_service', score: 0.8, calls: 12, skipped: 1, successRate: 0.9, rephraseRate: 0.1, avgMs: 20, p95Ms: 40 }],
        prefix: { applied: 4, added: 1, addedRate: 0.25, corrected: 1, correctedRate: 0.25 },
      };
    }),
  },
}));
import { CosreQualityPanel } from './CosreQualityPanel';

const budget: AIBudgetStatus = {
  configured: true, budget: { dailyTokens: 100, dailyCostUsd: 10, p95Ms: 1000 },
  usage: { inputTokens: 40, outputTokens: 10, p95Ms: 500 },
} as unknown as AIBudgetStatus;
const rca = { thumbsUp: 1, thumbsDown: 1 } as unknown as RCAVerdictQuality;
const bucket = (b: string): RCAConfidenceBucket => ({ bucket: b, lo: 0.4, hi: 0.7, thumbsUp: 1, thumbsDown: 5 }) as unknown as RCAConfidenceBucket;
const turn = { profile: 'pa', verdict: 'pass', pass: 3, runs: 3, noise: { verdict: 'fail', pass: 1, runs: 3 } } as unknown as EvalReplayTurn;
const arm = { pass: 2, fail: 1, notGradable: 1, divergences: 1, calls: 4, divergenceRate: 0.25 };
const run = { status: 'done', done: 1, total: 1, replay: { ...arm, lossy: 1, noise: { ...arm, noise: 5, seed: 7 }, turns: [] } } as unknown as EvalRunSummary;
const loopCall = { llm: true, modelRounds: 3, peakInputTokens: 34_100, loopCompactedResults: 2, ttftMs: 2100, loopModelMs: 9400, loopToolMs: 1800, loopToolCalls: 4, loopMaxRoundToolCalls: 2 } as unknown as AIExchangeCall;
const replayRun = { rep: 1, state: 'done', reach: true, reachBy: 'judge', conclusion: 'c', path: { toolCalls: 4, rounds: 2, wasted: 1, steps: 6, capHit: true, cap: 'step', wastedSteps: ['s1'] } } as unknown as SREReplayRun;
const compare = { note: 'sunucu notu', independentKnown: false, base: {}, cand: { contextPack: true } } as unknown as SREEvalCompare;

/** Bütün saf yardımcıların çıktısı (dil verilerek). */
function helperTexts(l: Lang): string[] {
  const hint = { confirmedProblem: 1, draftProblem: 2 } as Parameters<typeof evalReadinessHint>[0];
  return [
    budgetVerdict(null, null, l).text, budgetVerdict(budget, null, l).text, budgetVerdict(budget, 5, l).text,
    pct(0.42, l), prefixStatsLine(undefined, l), prefixStatsLine({ applied: 4, added: 1, addedRate: 0.25, corrected: 1, correctedRate: 0.25 }, l),
    ...['copy', 'link_click', 'evidence_click', 'problem_note', 'followup_click', 'problem_resolved', 'rephrase', 'regenerate', 'retry', 'edit', 'abandon', 'timeout', 'error', 'tool_error', 'empty', 'no_evidence', 'ungrounded'].map(k => signalLabel(k, l)),
    reasonsText(Object.keys(FAIL_REASON_KEY), l), failedSummary(0, 0, 7, false, l), failedSummary(3, 10, 7, false, l), failedSummary(3, 10, 1, true, l),
    replayRowLabel(turn, true, l), replayNoiseRowLabel(turn, l), replaySummaryText(run, l), replaySummaryText({ ...run, status: 'running' } as EvalRunSummary, l),
    pendingCounterText(hint, l), evalReadinessHint(hint, 5, l).text, evalReadinessHint(hint, 1, l).text,
    ...['rca_verdict', 'hypothesis', 'ai_summary'].map(s => suggestionSourceLabel(s, l)),
    rcaPctText(1, 2, l), rcaSatisfactionText(rca, l), rcaSatisfactionText({ thumbsUp: 0, thumbsDown: 0 } as RCAVerdictQuality, l), rcaBucketSatisfaction(bucket('high'), l),
    ...['low', 'mid', 'high'].map(b => rcaBucketLabel(bucket(b), l)), rcaCalibrationNote([bucket('high')], l) ?? '',
    ...gapKindOptions([{ kind: 'loop' }], l).map(o => o.label), gapChainTitle({ kind: 'loop', viaGeneral: 2 } as RouterGap, l) ?? '',
    ...['error', 'empty', 'rag_no_evidence', 'loop_no_evidence', 'router_miss', 'reask', 'no_evidence', 'aborted'].flatMap(k => [routingReasonLabel(k, l), routingReasonTitle(k, l) ?? '']),
    routingTierLabel({ tier: 'loop' }, l), routingSummary({ turns: 100, suspicious: 3, truncated: false }, l), routingSummary({ turns: 100, suspicious: 3, truncated: true }, l),
    ...exchangeTierOptions(l).map(o => o.label), ...exchangeFeedbackFilters(l).flatMap(o => [o.label, o.title]),
    exchangeModelLabel({ llmCalls: 0, models: [], profileId: undefined }, l), ...(['ok', 'aborted', 'not_found', 'error'] as const).map(s => exchangeStatusBadge({ status: s }, l).label),
    exchangeTokensKey({ tier: 'loop' }, l), exchangeTokensKey({ tier: 'rag' }, l), exchangeLoopTiming({ tier: 'loop', calls: [loopCall] }, l) ?? '',
    exchangeCallsSummary({ tier: 'loop', llmCalls: 1, calls: [loopCall, { llm: false } as AIExchangeCall] }, l), exchangeCallsSummary({ tier: 'loop', llmCalls: 2, calls: [] }, l), exchangeCallsSummary({ tier: 'rag', llmCalls: 2, calls: [] }, l),
    ...(['trace', 'exception', 'span', 'problem', 'incident', 'anomaly', 'runbook'] as const).map(k => exchangeSubjectLabel(k, l)),
    ...(Object.keys(HYP_KIND_KEY) as (keyof typeof HYP_KIND_KEY)[]).map(k => hypKindLabel(k, l)), ...Object.keys(CATEGORY_KEY).map(k => categoryLabel(k, l)),
    ...(['queued', 'running', 'done', 'partial', 'error', 'skipped', 'unmapped'] as const).map(s => caseStateLabel(s, l)),
    evalPct(0.5, l), coveragePct(50, l), evalDuration(42_000, l), evalDuration(210_000, l), evalDuration(9_000_000, l),
    ...(['top1', 'top3', 'miss', 'unscored'] as const).map(h => hitLabel(h, l)),
    ...(['confirmed', 'likely', 'ambiguous', 'inconclusive', 'no_data', 'error'] as const).map(v => detOutcomeText({ value: v, reason: 'low_coverage', confidence: 1, coverage: 1 }, l)),
    evalDelta(0.05, 100, l), ratioText({ n: 1, d: 2, v: 0.5 }, l), runMode({}, l), runMode({ loop: true }, l), runMode({ contextPack: true }, l),
    ...[['x', 'x', 5], ['2026-10-01', '2026-09-01', 5], ['2025-01-01', '2026-10-01', 5], ['2026-09-01', '2026-10-01', 99]].map(([a, b, n]) => String(validateEvalForm(String(a), String(b), Number(n), l))),
    independentTop1({ suggestionKnown: true, score: { independentTop1Acc: 0.5 } } as Parameters<typeof independentTop1>[0], l)?.hint ?? '', compareNote(undefined, l),
    ...GRADE_ORDER.map(g => gradeLabel(g, l)), ...(Object.keys(VERDICT_TONE) as (keyof typeof VERDICT_TONE)[]).map(v => verdictLabel(v, l)),
    scoreText(67.5, l), pctText(0.75, l), runLabel(replayRun, l), runTitle(replayRun, l), pathCell([replayRun], l) ?? '', pathTitle([replayRun], l), deltaText(12.5, true, l),
    reportMode({ variant: { contextPack: true, plain: true, noMemory: true, noKnown: true }, trigger: 'schedule' } as Parameters<typeof reportMode>[0], l),
    reportMode({ trigger: 'manual' } as Parameters<typeof reportMode>[0], l),
  ];
}

describe('ui.ai. kataloğu', () => {
  const en = { ...EN_EAGER, ...EN } as Record<string, string>;
  const tr = TR as Record<string, string>;
  const vars = (s: string) => [...new Set(s.match(/\{\w+\}/g) ?? [])].sort();
  const keys = Object.keys(en).filter(k => k.startsWith('ui.ai.') && !k.endsWith('_one'));

  it('iki dilde eş, yer tutucular aynı', () => {
    expect(keys.length).toBeGreaterThan(400);
    expect(Object.keys(tr).filter(k => k.startsWith('ui.ai.')).sort()).toEqual([...keys].sort());
    for (const k of keys) expect(vars(en[k]), k).toEqual(vars(tr[k]));
  });

  it('İngilizce tarafta Türkçe harf yok', () => {
    expect(Object.keys(en).filter(k => k.startsWith('ui.ai.') && TURKISH.test(en[k]))).toEqual([]);
  });
});

describe('/ai görünüm yardımcıları', () => {
  it('EN: Türkçe metin yok, çözülmemiş anahtar / yer tutucu yok', () => {
    for (const s of helperTexts('en')) {
      expect(s).not.toMatch(TURKISH);
      expect(s).not.toMatch(TURKISH_WORDS);
      expect(s).not.toMatch(/ui\.ai\.|\{\w+\}/);
    }
  });

  it('TR: metin eskisiyle aynı', () => {
    expect(budgetVerdict(budget, 5, 'tr').text).toBe('token %50 · maliyet %50 · p95 500/1.000 ms');
    expect(failedSummary(3, 10, 7, true, 'tr')).toBe('Son 7 günde 10 turun 3 tanesi (%30) işaretlendi — en yeni 300 tanesi listelenir.');
    expect(routingSummary({ turns: 1240, suspicious: 37, truncated: false }, 'tr')).toBe('1.240 turdan 37 tanesi şüpheli (%3)');
    expect(exchangeLoopTiming({ tier: 'loop', calls: [loopCall] }, 'tr')).toBe('ilk token 2,1 sn · model 9,4 sn · araç 1,8 sn · 4 araç çağrısı (bir turda en çok 2)');
    expect(runTitle(replayRun, 'tr')).toBe('koşu 1 · erişim: suçluya vardı (hakem) · sonuç: c');
    expect(pathCell([replayRun], 'tr')).toBe('4 okuma · 2 dalga · 1 boşa · adım tavanı');
    expect(compareNote(compare, 'tr')).toBe('sunucu notu');
  });

  it('EN: sunucunun Türkçe karşılaştırma notu yerine katalog (koşul ekleriyle)', () => {
    const note = compareNote(compare, 'en');
    expect(note).toContain('Headline = independent cases');
    expect(note).toContain('predates the suggestion flag');
    expect(note).toContain('pack mode differs');
    expect(note).not.toMatch(TURKISH);
  });
});

describe('CosreQualityPanel', () => {
  let root: Root | null = null;
  afterEach(async () => {
    await act(async () => { root?.unmount(); setUserLang(null); });
    root = null;
    document.body.innerHTML = '';
  });

  it('EN ekranda Türkçe yok; dil değişince metin değişir, veri yeniden istenmez', async () => {
    (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
    setUserLang('en');
    const host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
    await act(async () => { root!.render(<MemoryRouter><CosreQualityPanel /></MemoryRouter>); });
    await act(async () => { await Promise.resolve(); });
    expect(host.textContent).toContain('Worst answers');
    expect(host.textContent).toContain('asked again');
    // Görünen metin + ipuçları (title / aria-label).
    expect(host.innerHTML).not.toMatch(TURKISH);
    expect(m.calls).toBe(1);
    await act(async () => { setUserLang('tr'); });
    expect(host.textContent).toContain('En kötü cevaplar');
    expect(host.textContent).toContain('yeniden soruldu');
    expect(m.calls).toBe(1);
  });
});
