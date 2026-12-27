// windowsService — Windows servisinin duruşu, SAF metin yardımcıları. Host
// sayfası ve "Windows servisi hatayla durdu" Problem'i aynı sözü kullanır.
import { t, tf, type Lang } from '@/lib/i18n';

const WHY = ['1067', '1053', '1070', '1069', '1068', '1075'];

/** Windows hata kodunun kısa anlamı. */
export const windowsServiceWhy = (code: string | undefined, lang: Lang): string =>
  !code ? '' : WHY.includes(code) ? t(`hostsrv.wsvc.why.${code}`, lang) : tf('hostsrv.wsvc.why.other', lang, { code });
