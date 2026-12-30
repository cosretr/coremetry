import { uiTIn, type Lang } from '@/lib/i18n';
import { duration } from '@/lib/format/duration';

// Susturmanın kalan süresi: gün, saat ya da dakika cinsinden aşağı yuvarlanır;
// bir dakikanın altında "0 ms" yerine "< 1 dk" / "< 1 min".
export function silenceLeftText(ms: number, lang: Lang): string {
  if (ms < 60_000) return uiTIn(lang, 'ui.m.underOneMinute');
  const unit = ms > 86_400_000 ? 86_400_000 : ms > 3_600_000 ? 3_600_000 : 60_000;
  return duration(Math.floor(ms / unit) * unit, lang);
}
