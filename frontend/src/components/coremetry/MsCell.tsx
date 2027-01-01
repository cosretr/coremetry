import { duration, durationExact } from '@/lib/format/duration';
import { useLang } from '@/lib/i18n';

/** Tablo süre hücresi: ortak biçim ("3,72 s"), ipucunda tam milisaniye ("3.716,2 ms"). */
export function MsCell({ ms }: { ms: number | null | undefined }) {
  const lang = useLang();
  return <span title={durationExact(ms, lang)}>{duration(ms, lang)}</span>;
}
