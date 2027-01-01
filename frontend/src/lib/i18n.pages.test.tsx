// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { EN } from './i18n.en';
import { TR } from './i18n.tr';
import { setUserLang } from './i18n';
import { SessionEndedCard } from '@/components/SessionEndedCard';

// 2026-12-29 — sayfalara gömülü Türkçe metinler kataloğa taşındı (dilim 1).
(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const keys = Object.keys(EN).filter(k => /^ui\.[tf]\./.test(k));
let root: Root | null = null;
afterEach(() => { act(() => { root?.unmount(); setUserLang(null); }); root = null; });

describe('sayfa metinleri iki dilde', () => {
  it('her anahtar iki katalogda, aynı yer tutucularla', () => {
    expect(keys.length).toBeGreaterThan(250); // boş katalog bekçisi; kullanılmayan anahtar silinince sayı azalır
    const vars = (s: string) => [...s.matchAll(/(?<!\$)\{(\w+)\}/g)].map(m => m[1]).sort();
    expect(Object.keys(TR).filter(k => /^ui\.[tf]\./.test(k)).sort()).toEqual([...keys].sort());
    expect(keys.filter(k => vars(TR[k]).join() !== vars(EN[k]).join())).toEqual([]);
  });

  it('İngilizce karşılıkta Türkçe harf kalmadı', () => {
    expect(keys.filter(k => /[çğışöüÇĞİŞÖÜ]/.test(EN[k]))).toEqual([]);
  });

  it('dil değişince metin değişir, Türkçe arayüz Türkçe kalır', () => {
    const el = document.createElement('div');
    root = createRoot(el);
    const draw = () => act(() => root!.render(<SessionEndedCard onRelogin={() => {}} />));
    draw();
    expect(el.textContent).toContain('Sign in again');
    act(() => setUserLang('tr'));
    expect(el.textContent).toContain('Yeniden giriş yap');
  });
});
