import type * as I18n from '@/lib/i18n';

// Türkçe metni sabitleyen testler için arayüz dili = TR (jsdom'suz testlerde
// setUserLang çalışmaz). Kullanım, dosyanın üst düzeyinde:
//   vi.mock('@/lib/i18n', async orig => (await import('@/test/trLang')).trLang(await orig()));
export function trLang(mod: unknown): typeof I18n {
  const m = mod as typeof I18n;
  return { ...m, currentLang: () => 'tr', useLang: () => 'tr', useT: () => (key: string) => m.t(key, 'tr') };
}
