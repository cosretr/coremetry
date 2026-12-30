import type * as I18n from '@/lib/i18n';

// Türkçe metni sabitleyen testler için arayüz dili = TR (jsdom'suz testlerde
// setUserLang çalışmaz). Kullanım, dosyanın üst düzeyinde:
//   vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig()));
// Dili test içinde değiştiren dosyalar `langMock(await orig(), () => m.lang)` kullanır.
// uiT / uiN / stateText modülün KENDİ currentLang'ını okur, mock'u görmez; bu
// yüzden burada aynı dile bağlanır.
export function langMock(mod: unknown, lang: () => I18n.Lang): typeof I18n {
  const m = mod as typeof I18n;
  return {
    ...m,
    currentLang: lang,
    useLang: lang,
    useT: () => (key: string) => m.t(key, lang()),
    uiT: (key, vars) => m.uiTIn(lang(), key, vars),
    stateText: (word, upper) => m.stateTextIn(lang(), word, upper),
  };
}

export function trLang(mod: unknown): typeof I18n {
  return langMock(mod, () => 'tr');
}
