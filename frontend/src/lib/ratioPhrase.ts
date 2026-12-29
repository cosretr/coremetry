// ratioPhrase — v0.10.1896 (Log Search Faz 4 dilim 4.2). Oran ifadesi kuralı
// (docs/anomaly/learning-loop-audit.md "Oran ifadesi"): Go `ml.RatioPhrase`
// kısa biçiminin istemci eşi — ekranda asla "×0,0" ya da "×12.4" yazılmaz.
//   artış: < 1,12 normal aralıkta · < 1,3 biraz yüksek · < 1,8 yaklaşık 1,5 kat ·
//          > 20 20 kattan fazla · aksi yaklaşık N kat (tam sayıya yuvarlı)
//   azalış (dir 'down'): aynı merdiven, "kat az" diliyle; gözlenen 0 → durdu
//   taban 0, gözlenen > 0 → normalde hiç görülmez
// SAF; tablo testi lib/ratioPhrase.test.ts. Go merdiveniyle aynı eşikler.

import { currentLang, t, tf, type Lang } from '@/lib/i18n';

export function ratioPhrase(observed: number, base: number, lang: Lang = currentLang()): string {
  if (!(base > 0)) return observed > 0 ? t('ui.g.normallyNeverSeen', lang) : t('ui.g.withinTheNormalRange', lang);
  if (!(observed > 0)) return t('ui.g.stopped', lang);
  const r = observed / base;
  if (r >= 1) {
    if (r < 1.12) return t('ui.g.withinTheNormalRange', lang);
    if (r < 1.3) return t('ui.g.slightlyHigh', lang);
    if (r < 1.8) return t('ui.g.about15x', lang);
    if (r > 20) return t('ui.g.moreThan20x', lang);
    return tf('ui.g.aboutX', lang, { a: Math.round(r) });
  }
  const d = base / observed;
  if (d < 1.12) return t('ui.g.withinTheNormalRange', lang);
  if (d < 1.3) return t('ui.g.slightlyLow', lang);
  if (d < 1.8) return t('ui.g.about15xLower', lang);
  if (d > 20) return t('ui.g.almostStopped', lang);
  return tf('ui.g.aboutXLower', lang, { a: Math.round(d) });
}
