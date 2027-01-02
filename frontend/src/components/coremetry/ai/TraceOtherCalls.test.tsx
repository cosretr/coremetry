// @vitest-environment jsdom
//
// "Ne oldu" çizgisinde dallanan çağrılar (operatör onayı 2027-01-02): öteki çağrı satırı, hatalı kollar, deneme notu.
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router';
import { setUserLang } from '@/lib/i18n';
import type { TraceEvidenceFlow, TraceEvidenceOthers, TraceEvidenceTarget, TraceEvidenceView } from '@/lib/types';
import { TraceChainBody } from '@/components/ai/TraceChainBody';

const row = (from: string, to: string, o: Partial<TraceEvidenceFlow> = {}): TraceEvidenceFlow =>
  ({ spanId: `${from}>${to}`, from, to, op: 'GET /x', result: 'HTTP 500', failed: true, durMs: 100, ...o });
const t = (to: string, maxMs: number, o: Partial<TraceEvidenceTarget> = {}): TraceEvidenceTarget =>
  ({ to, op: `GET /${to}`, result: 'HTTP 200', count: 1, maxMs, ok: true, ...o });
const view = (o: Partial<TraceEvidenceView>, failed = true) => ({
  style: 'zincir', spans: 8, totalSpans: 8, logRows: 0, logState: 'none', oracleRows: 0, fallback: 'x',
  identity: { failed, http: failed ? 500 : 200, durMs: 900 }, flow: [], ...o,
}) as TraceEvidenceView;

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
  setUserLang('tr');
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
});
afterEach(() => { act(() => root.unmount()); host.remove(); });
const draw = (v: TraceEvidenceView, text = '') => act(() => root.render(
  <MemoryRouter><TraceChainBody text={text} busy={false} view={v} traceId="0af7651916cd43dd8448eb211c80319c" sade /></MemoryRouter>));
const text = (el: Element | null | undefined) => el?.textContent?.replace(/\u00a0/g, ' ').trim() ?? '';
const line = (others: TraceEvidenceOthers, o: Partial<TraceEvidenceView> = {}, failed = true, answer = '') => {
  draw(view({ flow: [row('', 'shop'), row('shop', 'pay', { others })], ...o }, failed), answer);
  return text(host.querySelector('[data-tc-others]'));
};
const two = [t('one', 348), t('three', 212)];
const many = [t('a', 90), t('b', 80), t('c', 70), t('d', 60)];

describe('öteki çağrılar satırı', () => {
  it.each<[string, TraceEvidenceOthers, string]>([
    ['en çok üç ad', { calls: 2, targets: two }, '2 başka çağrı başarılı: one, three'],
    ['daha çoksa iki ad ve kalan çağrı', { calls: 11, targets: many, more: 7 }, '11 başka çağrı başarılı: a, b +9 çağrı daha'],
    ['aynı hedef ×N; sayı çağrıyı sayar', { calls: 9, targets: [t('d', 52, { count: 9 })] }, '9 başka çağrı başarılı: d ×9'],
    ['aynı hedefin iki işlemi bir ad', { calls: 2, targets: [t('d', 52), t('d', 9, { op: 'POST /y' })] }, '2 başka çağrı başarılı: d ×2'],
    ['4xx koduyla, gri', { calls: 1, client: 1, targets: [t('f', 96), t('p', 12, { ok: false, result: 'HTTP 404' })] }, '1 başka çağrı başarılı: f; 1 çağrı HTTP 404: p'],
    ['yalnız 4xx', { calls: 0, client: 1, targets: [t('p', 12, { ok: false, result: 'HTTP 404' })] }, '1 başka çağrı HTTP 404: p'],
    ['üçten çok kod: tek sayı', { calls: 0, client: 3, targets: [401, 403, 404].map(c => t(`p${c}`, 1, { ok: false, result: `HTTP ${c}` })) }, '3 başka çağrı hata kodu döndü'],
    ['tek hatalı adıyla', { calls: 1, failed: 1, failedTo: 'stock', targets: [t('price', 38)] }, '1 başka çağrı başarılı: price · 1 hatalı: stock, aşağıda'],
    ['hatalı kol varken çok hedef adsız', { calls: 4, failed: 6, targets: many }, '4 başka çağrı başarılı · 6 hatalı, aşağıda'],
    ['yalnız hatalı', { calls: 0, failed: 1, failedTo: 'stock' }, '1 başka çağrı hatalı: stock, aşağıda'],
  ])('%s', (_n, o, want) => { expect(line(o)).toBe(want); });

  it('kısmi trace: bir kez not, sayılar "en az"', () => {
    expect(line({ calls: 4, failed: 6, targets: many }, { partial: true })).toBe('en az 4 başka çağrı başarılı · en az 6 hatalı, aşağıda');
    expect(host.querySelectorAll('[data-tc-partial]')).toHaveLength(1);
  });

  it('süre yalnız hatasız ve yavaş istekte yazılır', () => {
    const o = { calls: 2, maxMs: 240, targets: two };
    const slowest = { ...row('shop', 'pay', { failed: false, result: 'HTTP 200' }), sharePct: 93 };
    expect(line(o, { slowest }, false, 'Yavaşlık\nKARAR: Yavaş.')).toBe('2 başka çağrı başarılı, en uzunu 240 ms: one, three');
    expect(line(o, { slowest }, false, 'Başarılı\nKARAR: Sorun yok.')).toBe('2 başka çağrı başarılı: one, three');
    expect(line(o, { slowest })).toBe('2 başka çağrı başarılı: one, three');
  });

  it('satırın tamamı düğme: aç, adlar listeye iner; kapat; yalnız hatalı bölüm kırmızı', () => {
    line({ calls: 1, failed: 1, failedTo: 'stock', targets: [t('price', 38, { count: 2 })], more: 3 });
    const btn = host.querySelector<HTMLButtonElement>('[data-tc-others] button')!;
    expect(btn.type).toBe('button');
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(text(btn.querySelector('.tcc-bad'))).toBe('1 hatalı: stock, aşağıda');
    act(() => btn.click());
    expect(btn.getAttribute('aria-expanded')).toBe('true');
    expect(text(btn)).toBe('1 başka çağrı başarılı · 1 hatalı: stock, aşağıda');
    const list = document.getElementById(btn.getAttribute('aria-controls')!)!;
    expect([...list.children].map(text)).toEqual(['price ×2 GET /priceHTTP 200 · en uzunu 38 ms', '+3 çağrı daha']);
    act(() => btn.click());
    expect(host.querySelector('[data-tc-others] ul')).toBeNull();
  });
});

describe('hatalı kollar', () => {
  const flow = [row('', 'shop'), row('shop', 'pay', { others: { calls: 1, failed: 6, targets: two } }), row('pay', 'card', { errOrigin: true, attempt: 3 })];
  const arm = (to: string, count: number, ms: number) => ({ fromSpanId: 'shop>pay', count, maxMs: ms, row: row('shop', to, { durMs: ms }) });

  it('numarasız, ×N, en uzunu; pembe zemin ve "hatanın kaynağı" yalnız kaynakta', () => {
    draw(view({ flow, flowArms: [arm('stock', 3, 118), arm('coupon', 1, 74)], flowArmsMore: { calls: 2, targets: [t('camp', 52, { ok: false, result: 'HTTP 500' })] } }));
    const arms = [...host.querySelectorAll('[data-tc-arm="branch"]')];
    expect(arms.map(text)).toEqual(['Ayrı kol · shopGET /xHTTP 500 · en uzunu 118 msstock ×3', 'Ayrı kol · shopGET /xHTTP 500 · 74 mscoupon']);
    expect(host.querySelectorAll('[data-tc-origin]')).toHaveLength(1);
    expect(arms.some(a => a.querySelector('.is-origin'))).toBe(false);
    expect(text(host.querySelector('[data-tc-attempt]'))).toBe('3. deneme');
    expect([...host.querySelectorAll('.tcc-no')].map(text)).toEqual(['1', '2', '3', '', '']);
    const more = [...host.querySelectorAll<HTMLButtonElement>('[data-tc-others] button')].at(-1)!;
    expect(text(more)).toBe('+2 hatalı çağrı daha');
    act(() => more.click());
    expect([...more.parentElement!.querySelectorAll('li')].map(text)).toEqual(['camp GET /campHTTP 500 · 52 ms', '+1 çağrı daha']);
  });

  it('sonraki denemeleri de düşen ilk deneme "1. deneme" diye yazılır', () => {
    draw(view({ flow: [row('', 'shop'), row('shop', 'bank', { errOrigin: true, attempt: 1 })] }));
    expect(text(host.querySelector('[data-tc-attempt]'))).toBe('1. deneme');
  });

  it('en yavaş adım hatalı kolun kendisiyse ikinci kez çizilmez, kol etiketlenir', () => {
    draw(view({ flow, flowArms: [arm('stock', 1, 800)], slowest: { ...row('shop', 'stock'), sharePct: 80 } }));
    expect(host.querySelectorAll('[data-tc-arm]')).toHaveLength(1);
    expect(host.querySelector('[data-tc-slowest]')).toBeNull();
    expect(host.querySelector('[data-tc-arm] [data-tc-slowtag]')).not.toBeNull();
  });

  it('yeni alanları olmayan saklı cevap eskisi gibi', () => {
    draw(view({ flow: [row('', 'shop'), row('shop', 'pay', { errOrigin: true })] }));
    expect(host.querySelector('[data-tc-others], [data-tc-arm], [data-tc-partial], [data-tc-attempt]')).toBeNull();
  });
});
