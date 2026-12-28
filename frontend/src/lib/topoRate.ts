import { compact, fixed } from '@/lib/format/number';
import { NO_DATA, isNum, type Lang } from '@/lib/format/lang';

// Topoloji kenar / kutu hızı (çağrı / dk), birimsiz. Tam sayıya yuvarlamak
// 0,5'in altındaki her hızı "0/dk" yapıyordu: trafik var, yazı yok diyordu.
// 10'un altı bir ondalık, 0,1'in altı "<0,1", yalnız gerçek sıfır "0".
export function ratePerMinText(rate: number | null | undefined, lang: Lang): string {
  if (rate == null) return '0';
  if (!isNum(rate)) return NO_DATA;
  if (rate <= 0) return '0';
  if (rate < 0.1) return `<${fixed(0.1, 1, lang)}`;
  if (rate < 9.95) return fixed(rate, 1, lang).replace(/[.,]0$/, '');
  return compact(Math.round(rate), lang);
}
