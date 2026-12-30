import { afterEach, describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { createElement } from 'react';
import { EN, EN_EAGER } from './i18n.en';
import { TR } from './i18n.tr';
import { headText, stateTextIn, uiTIn } from './i18n';
import { uiRich } from './i18nRich';
import { setLangSource } from './format/lang';
import { windowText } from './format/duration';
import { fmtInt, money } from './format/number';

const en = { ...EN_EAGER, ...EN } as Record<string, string>;
const tr = TR as Record<string, string>;
const vars = (s: string) => new Set([...s.matchAll(/\{(\w+)\}/g)].map(m => m[1]));

describe('kısa metin kataloğu (ui.m / ui.st / th)', () => {
  it('her ui.m anahtarı iki dilde de var; Türkçe metin bilinmeyen yer tutucu taşımaz', () => {
    const bad: string[] = [];
    for (const k of new Set([...Object.keys(en), ...Object.keys(tr)])) {
      if (!k.startsWith('ui.m.') || k.endsWith('_one')) continue;
      if (en[k] == null || tr[k] == null) { bad.push(`${k}: tek dilde`); continue; }
      const e = vars(en[k]);
      for (const v of vars(tr[k])) if (!e.has(v)) bad.push(`${k}: {${v}} İngilizcede yok`);
    }
    expect(bad).toEqual([]);
  });

  it('İngilizce karşılıkta Türkçe harf yok', () => {
    expect(Object.keys(en).filter(k => /^(ui\.(m|st)|th)\./.test(k) && /[çğışÇĞİŞ]/.test(en[k]))).toEqual([]);
  });

  it('tekil / çoğul, eksik değer, durum sözcüğü ve tablo başlığı', () => {
    expect(uiTIn('en', 'ui.m.errorSpansN', { n: 2 })).toBe('2 error spans');
    expect(uiTIn('tr', 'ui.m.errorSpansN', { n: 2 })).toBe('2 hatalı span');
    expect(uiTIn('en', 'ui.m.responseTime', { a: null })).toBe('response time ()');
    expect(stateTextIn('tr', 'Acknowledged')).toBe('Üstlenildi');
    expect(stateTextIn('en', 'open', true)).toBe('OPEN');
    expect(stateTextIn('tr', 'bilinmeyen-durum')).toBe('bilinmeyen-durum'); // sözlükte yok → olduğu gibi
    expect(headText('Last seen', 'tr')).toBe('Son görülme');
    expect(headText('Last seen', 'en')).toBe('Last seen');
  });

  it('alev grafiği payı ve toplu susturma kaldırma', () => {
    expect(uiTIn('tr', 'ui.m.ofFocus', { a: '%12,50' })).toBe('odağa oranı %12,50');
    expect(uiTIn('en', 'ui.m.ofFocus', { a: '12.50%' })).toBe('12.50% of focus');
    expect(tr['ui.m.unmuteAll']).toBe('Tüm susturmaları kaldır');
    expect(Object.keys(tr).filter(k => /sesini aç/i.test(tr[k]))).toEqual([]);
  });

  it('uiRich düğümü yerine koyar, cümlenin kalanı metin kalır', () => {
    const html = renderToStaticMarkup(createElement('p', null, uiRich('ui.m.floorOcc', { a: createElement('b', null, '5+') })));
    expect(html).toContain('<b>5+</b>');
    expect(html).not.toContain('{a}');
  });
});

describe('dile göre kısa biçimler', () => {
  afterEach(() => setLangSource(() => 'en'));
  it.each([
    ['en', '24h', '1,234,567'],
    ['tr', '24 sa', '1.234.567'],
  ] as const)('%s', (lang, win, n) => {
    setLangSource(() => lang);
    expect(windowText('24h')).toBe(win);
    expect(windowText('özel')).toBe('özel');
    expect(fmtInt(1234567)).toBe(n);
    expect(fmtInt(null)).toBe('—');
  });
  it('para', () => {
    expect(money(2090, 2, 'en')).toBe('$2,090.00');
    expect(money(2090, 2, 'tr')).toBe('$2.090,00');
    expect(money(-3, 0, 'en')).toBe('-$3');
    expect(money(undefined, 2, 'tr')).toBe('—');
  });
});
