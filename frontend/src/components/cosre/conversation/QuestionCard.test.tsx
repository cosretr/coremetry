// @vitest-environment jsdom
//
// QuestionCard.test — v0.10.2102 (docs/cosre/experience-audit.md D2).
// Sözleşme: data-question ≤3 (slot ≤4, source ≤5) seçenekli kapalı soru; kart etkinse tık
// seçeneği verir, pasifse düğmeler kapalı ve seçilen aria-pressed. Biçimsiz
// yük kart çizdirmez (düz metin soru balonda kalır).
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, it, expect, afterEach, beforeAll, vi } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { QUESTION_KINDS, parseDataQuestion } from '@/lib/cosre/protocol';
import type { CosreQuestion } from '@/lib/types';
import { QuestionCard } from './QuestionCard';
import { codeOfferText, codeTargetText, questionOf, withClarifyOption } from './question';
import { COSRE_LANG } from '@/components/ai/capabilityHints';
import { expectNoAxeViolations } from '@/test/axe';

const Q: CosreQuestion = { kind: 'source', text: 'Coremetry mi wiki mi?', allowFree: true, options: [
  { id: 'telemetri', label: 'Telemetri' }, { id: 'wiki', label: 'Wiki' },
] };
const opt = (id: string) => ({ id, label: id });

describe('parseDataQuestion', () => {
  it.each([
    [{ type: 'data-question', data: { ...Q } }, Q],
    [{ type: 'data-question', data: { ...Q, allowFree: 'yes' } }, { ...Q, allowFree: false }],
    // v0.10.2103 (D3) — doc_or_entity + trace_synth aynı kart.
    [{ type: 'data-question', data: { ...Q, kind: 'trace_synth', options: [{ id: 'yes', label: 'Evet, incele' }, { id: 'no', label: 'Hayır' }] } },
      { ...Q, kind: 'trace_synth', options: [{ id: 'yes', label: 'Evet, incele' }, { id: 'no', label: 'Hayır' }] }],
    [{ type: 'data-question', data: { ...Q, kind: 'doc_or_entity' } }, { ...Q, kind: 'doc_or_entity' }],
    // v0.10.2139 (router boşlukları D6) — yazım hatalı çıplak ad: en yakın ≤3 servis.
    [{ type: 'data-question', data: { ...Q, kind: 'entity_pick', options: [opt('svc-a'), opt('svc-b')] } },
      { ...Q, kind: 'entity_pick', options: [opt('svc-a'), opt('svc-b')] }],
    // v0.10.2332 (conversation-audit B) — eksik tek alan: ≤4 seçenek.
    [{ type: 'data-question', data: { ...Q, kind: 'slot', options: ['checkout', 'orders', 'payments', 'inventory'].map(opt) } },
      { ...Q, kind: 'slot', options: ['checkout', 'orders', 'payments', 'inventory'].map(opt) }],
    [{ type: 'data-question', data: { ...Q, kind: 'slot', options: ['a', 'b', 'c', 'd', 'e'].map(opt) } }, null],
    [{ type: 'data-question', data: { ...Q, kind: 'later' } }, null],
    [{ type: 'data-question', data: { ...Q, text: '' } }, null],
    [{ type: 'data-question', data: { ...Q, options: [] } }, null],
    [{ type: 'data-question', data: { ...Q, kind: 'trace_synth', options: ['a', 'b', 'c', 'd'].map(opt) } }, null],
    // v0.10.2381 — tek kaynak sorusu var olan kaynakları sayar: ≤5 seçenek.
    [{ type: 'data-question', data: { ...Q, options: ['telemetri', 'wiki', 'excel', 'exceptions', 'genel'].map(opt) } },
      { ...Q, options: ['telemetri', 'wiki', 'excel', 'exceptions', 'genel'].map(opt) }],
    [{ type: 'data-question', data: { ...Q, options: ['a', 'b', 'c', 'd', 'e', 'f'].map(opt) } }, null],
    [{ type: 'data-question', data: { ...Q, options: [opt('a'), opt('a')] } }, null],
    [{ type: 'data-question', data: { ...Q, options: [{ id: 'a', label: '' }] } }, null],
    [{ type: 'data-pick', data: { ...Q } }, null],
  ])('%j → %j', (p, want) => {
    expect(parseDataQuestion(p)).toEqual(want);
  });

  it('kapalı küme Go kaynağıyla eşit', () => {
    const part = readFileSync(join(__dirname, '..', '..', '..', '..', '..', 'internal', 'cosre', 'uistream', 'part.go'), 'utf8');
    const m = /QuestionKinds = \[\]string\{([^}]*)\}/.exec(part);
    expect(m?.[1].split(',').map(s => s.trim().replace(/"/g, ''))).toEqual([...QUESTION_KINDS]);
    expect(part).toMatch(/QuestionMaxOptions = 3\b/);
    expect(part).toMatch(/QuestionSlotMaxOptions = 4\b/); // v0.10.2332
    expect(part).toMatch(/QuestionSourceMaxOptions = 5\b/); // v0.10.2381
    expect(part).toMatch(/QuestionCodeTargetMaxOptions = 4\b/); // v0.10.2542
  });
});

describe('question yardımcıları', () => {
  it('questionOf: son geçerli yük', () => {
    expect(questionOf([{ type: 'data-question', data: { ...Q } }, { type: 'data-question', data: {} }])).toEqual(Q);
    expect(questionOf([{ type: 'text' }])).toBeNull();
  });
  it('withClarifyOption: son katman', () => {
    expect(withClarifyOption({ conversation: 'c1', clarifyOption: 'x' }, 'wiki')).toEqual({ conversation: 'c1', clarifyOption: 'wiki' });
    expect(withClarifyOption(undefined, 'wiki')).toEqual({ clarifyOption: 'wiki' });
  });
});

let host: HTMLDivElement | null = null;
let root: Root | null = null;
beforeAll(() => { (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true; });
afterEach(async () => {
  await act(async () => { root?.unmount(); });
  host?.remove();
  root = null; host = null;
});
async function draw(el: React.ReactElement) {
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => { root!.render(el); });
  return host;
}

describe('QuestionCard', () => {
  it('etkin: düğme başına seçenek, tık seçeneği verir; soru cümlesi tekrar yazılmaz', async () => {
    const onAnswer = vi.fn();
    const el = await draw(<QuestionCard question={Q} onAnswer={onAnswer} />);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.map(b => b.textContent)).toEqual(['Telemetri', 'Wiki']);
    expect(el.textContent).not.toContain(Q.text);
    expect(el.querySelector('[role="group"]')!.getAttribute('aria-label')).toBe(Q.text);
    await act(async () => { btns[1].click(); });
    expect(onAnswer).toHaveBeenCalledWith(Q.options[1]);
  });
  it('pasif: düğmeler kapalı, seçilen aria-pressed', async () => {
    const el = await draw(<QuestionCard question={Q} chosen="wiki" />);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.every(b => b.disabled)).toBe(true);
    expect(btns.map(b => b.getAttribute('aria-pressed'))).toEqual(['false', 'true']);
  });
});

// v0.10.2540 — kod inceleme teklifi (api chat_code_offer.go): soru cevabın
// metninde değil, yalnız kartta; başlık / açıklama / düğmeler katalogdan.
const OFFER: CosreQuestion = { kind: 'code_offer', subject: 'orders-api', allowFree: true,
  text: 'Kodu da inceleyeyim mi? orders-api deposunu okurum; bu konuşma yerel modelde kalır.',
  options: [{ id: 'yes', label: 'Evet, incele' }, { id: 'no', label: 'Hayır' }] };

describe('code_offer', () => {
  it('parseDataQuestion öznesini taşır', () => {
    expect(parseDataQuestion({ type: 'data-question', data: { ...OFFER } })).toEqual(OFFER);
    const { subject: _s, ...noSubject } = OFFER;
    expect(parseDataQuestion({ type: 'data-question', data: { ...noSubject, subject: 7 } })).toEqual(noSubject);
  });
  it('codeOfferText: TR + EN katalog, özne yer tutucusu; öznesiz / başka tür null', () => {
    expect(codeOfferText(OFFER, 'tr')).toEqual({ title: 'Kodu da inceleyeyim mi?',
      detail: 'orders-api deposunu okurum; bu konuşma yerel modelde kalır', labels: { yes: 'Evet, incele', no: 'Hayır' } });
    const en = codeOfferText(OFFER, 'en');
    expect(en?.title).toBe('Shall I review the code too?');
    expect(en?.detail).toContain('orders-api');
    expect(en?.labels).toEqual({ yes: 'Yes, review it', no: 'No' });
    expect(codeOfferText({ ...OFFER, subject: undefined }, 'tr')).toBeNull();
    expect(codeOfferText(Q, 'tr')).toBeNull();
  });
  it('kart görünür: başlık + açıklama + Evet / Hayır; tık görünen etiketi verir; axe temiz', async () => {
    const onAnswer = vi.fn();
    const el = await draw(<QuestionCard question={OFFER} onAnswer={onAnswer} />);
    expect(el.querySelector('[data-cosre-question="code_offer"]')).not.toBeNull();
    // Sohbet yüzeyinin sabit dili (COSRE_LANG = tr): arayüz dili EN olsa da kart, çevresindeki
    // Türkçe adım / düğme metinleriyle aynı dilde çizilir (tarayıcıda EN çıktığı görüldü, v0.10.2540).
    const shown = codeOfferText(OFFER, 'tr')!;
    expect(el.textContent).toContain(shown.title);
    expect(el.textContent).not.toContain(codeOfferText(OFFER, 'en')!.title);
    expect(el.textContent).toContain(shown.detail);
    expect(el.textContent).not.toContain(OFFER.text);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.map(b => b.dataset.questionOption)).toEqual(['yes', 'no']);
    expect(btns.map(b => b.textContent)).toEqual([shown!.labels.yes, shown!.labels.no]);
    await act(async () => { btns[0].click(); });
    expect(onAnswer).toHaveBeenCalledWith({ id: 'yes', label: btns[0].textContent });
    await act(async () => { btns[1].click(); });
    expect(onAnswer).toHaveBeenLastCalledWith({ id: 'no', label: btns[1].textContent });
    await expectNoAxeViolations(el);
  });
  it('cevaplanmış teklif pasif (konuşma başına bir kez: yeniden tıklanamaz)', async () => {
    const el = await draw(<QuestionCard question={OFFER} chosen="no" />);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.every(b => b.disabled)).toBe(true);
    expect(btns.map(b => b.getAttribute('aria-pressed'))).toEqual(['false', 'true']);
    await expectNoAxeViolations(el);
  });
});

// v0.10.2542 — kod hedefi seçimi (api chat_code_target.go): "Hangi depoya
// bakayım?" — başlık / açıklama / "+N daha" sohbetin sabit dilinde (COSRE_LANG),
// seçenek etiketleri ad olduğundan sunucunun yazdığı gibi.
const TARGET: CosreQuestion = { kind: 'code_target', subject: 'POST /api/orders/{id}/cancel', allowFree: true, more: 2,
  text: 'POST /api/orders/{id}/cancel için 6 aday buldum; hangi depoya bakayım? (+2 daha — soruyu daraltabilirsin)',
  options: [{ id: 't1', label: 'edge-gateway' }, { id: 't2', label: 'orders-api' }, { id: 't3', label: 'Team A / cart-svc' }, { id: 't4', label: 'Team B / cart-bff' }] };

describe('code_target', () => {
  it('parseDataQuestion: ≤4 seçenek, more ve özne taşınır; 5 seçenek ya da geçersiz more düşer', () => {
    expect(parseDataQuestion({ type: 'data-question', data: { ...TARGET } })).toEqual(TARGET);
    expect(parseDataQuestion({ type: 'data-question', data: { ...TARGET, options: [...TARGET.options, { id: 't5', label: 'x' }] } })).toBeNull();
    const { more: _m, ...noMore } = TARGET;
    expect(parseDataQuestion({ type: 'data-question', data: { ...TARGET, more: -1 } })).toEqual(noMore);
    expect(parseDataQuestion({ type: 'data-question', data: { ...TARGET, more: '2' } })).toEqual(noMore);
  });
  it('codeTargetText: TR + EN katalog; öznesiz ya da başka tür null', () => {
    expect(codeTargetText(TARGET, 'tr')).toEqual({ title: 'Hangi depoya bakayım?',
      detail: 'POST /api/orders/{id}/cancel için aday depolar', more: '+2 daha — soruyu daraltabilirsin' });
    expect(codeTargetText(TARGET, 'en')?.title).toBe('Which repository should I look at?');
    expect(codeTargetText({ ...TARGET, more: undefined }, 'tr')?.more).toBe('');
    expect(codeTargetText({ ...TARGET, subject: undefined }, 'tr')).toBeNull();
    expect(codeTargetText(OFFER, 'tr')).toBeNull();
  });
  it('kart COSRE_LANG ile çizilir; tık seçenek kimliğini verir; axe temiz', async () => {
    const onAnswer = vi.fn();
    const el = await draw(<QuestionCard question={TARGET} onAnswer={onAnswer} />);
    const want = codeTargetText(TARGET, COSRE_LANG)!;
    expect(el.querySelector('[data-cosre-question="code_target"]')).not.toBeNull();
    expect(el.textContent).toContain(want.title);
    expect(el.textContent).toContain(want.detail);
    expect(el.querySelector('[data-question-more]')!.textContent).toBe(want.more);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.map(b => b.textContent)).toEqual(TARGET.options.map(o => o.label));
    await act(async () => { btns[1].click(); });
    expect(onAnswer).toHaveBeenCalledWith(TARGET.options[1]);
    await expectNoAxeViolations(el);
  });
  it('cevaplanmış kart pasif', async () => {
    const el = await draw(<QuestionCard question={TARGET} chosen="t2" />);
    const btns = [...el.querySelectorAll<HTMLButtonElement>('[data-question-option]')];
    expect(btns.every(b => b.disabled)).toBe(true);
    expect(btns.map(b => b.getAttribute('aria-pressed'))).toEqual(['false', 'true', 'false', 'false']);
  });
});
