// healthDotTitle — 2026-12-19 (sağlık/log/CoSRE audit S8, K4 a / D4 a).
//
// Nokta Problem'den kalır (A2, components/coremetry/HealthDot — o dosya hata
// oranı okumaz); yalnız İPUCU metni hata oranını da söyler. Açık Problem yokken
// hata oranı sapma eşiğindeyse (lib/format/tone errorTone 'err', ≥ %5) metin
// "kronik" der: kullanıcı nötr noktanın nedenini görür ("Kronik hata %10,6,
// açık Problem yok"). Eşik tek yerde (errorTone); burada sayı yazılmaz.
import type { HealthLevel } from '@/components/coremetry/HealthDot';
import { errorTone } from '@/lib/format/tone';
import { isNum } from '@/lib/format/lang';
import { fmtPctLang, t, tf, type Lang } from '@/lib/i18n';

export function healthDotTitle(
  level: HealthLevel,
  lang: Lang,
  opts: { errorRatePct?: number | null; openProblems?: number } = {},
): string {
  const { errorRatePct, openProblems } = opts;
  if (level !== 'ok') {
    const head = t(`hd.${level}`, lang);
    return openProblems && openProblems > 1 ? `${head} · ${tf('hd.openN', lang, { n: openProblems })}` : head;
  }
  if (!isNum(errorRatePct)) return t('hd.ok', lang);
  const pct = fmtPctLang(errorRatePct, lang);
  return errorTone(errorRatePct) === 'err' ? tf('hd.chronic', lang, { pct }) : tf('hd.okRate', lang, { pct });
}
