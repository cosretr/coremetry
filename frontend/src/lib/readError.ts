// readError — okunamayan listenin düz cümlesi + altındaki ham hata. SAF.
// Ana listeler (DataTableState / QueryError `error`) aynı dört cümleyi
// söyler: zaman aşımı, yetki, bağlantı, genel. Ham metin silinmez, küçülür.
import { apiErrorText } from './apiErrorText';
import { t, type Lang } from './i18n';

export type ReadErrorKind = 'timeout' | 'auth' | 'network' | 'other';

const TIMEOUT = /tim(?:e|ed)[ -]?out|deadline exceeded|max_execution_time|code: 159|zaman aşımı|içinde yanıtlanmadı/i;
/** Sunucu ulaşıldı ama arkasındaki depoya gidemedi: kullanıcının bağlantısı değil. */
const BACKEND = /dial tcp|connection refused|no such host/i;
/** fetch'in tarayıcıya göre değişen "hiç ulaşılamadı" metinleri. */
const UNREACHED = /failed to fetch|networkerror|load failed|err_(?:network|internet|connection)/i;
const PROXY_BODY = /^\s*$|<html|bad gateway|service unavailable|no healthy upstream|application is not available/i;

const textOf = (err: unknown): string => (err instanceof Error ? err.message : typeof err === 'string' ? err : '');
const statusOf = (text: string): number => Number(/^HTTP (\d{3})/.exec(text)?.[1] ?? 0);

export function readErrorKind(err: unknown): ReadErrorKind {
  const text = textOf(err);
  const status = statusOf(text);
  if (status === 401 || status === 403 || (err as Error | null)?.name === 'UnauthorizedError') return 'auth';
  if (status === 408 || status === 504) return 'timeout';
  if (BACKEND.test(text)) return 'other';
  if (TIMEOUT.test(text)) return 'timeout';
  // Aradaki vekil sunucunun kendi 502/503 sayfası: Coremetry'ye ulaşılamadı. Uygulamanın kendi cümlesi genel hatadır.
  if ((status === 502 || status === 503) && PROXY_BODY.test(text.slice(9))) return 'network';
  return status === 0 && UNREACHED.test(text) ? 'network' : 'other';
}

/** Kullanıcının okuyacağı cümle. `noRange`: sayfada kısaltılacak zaman aralığı yok. `data`: liste değil, grafik ya da tek kayıt. */
export function readErrorMessage(err: unknown, lang: Lang, noRange = false, data = false): string {
  const kind = readErrorKind(err);
  if (kind === 'other' && data) return t('readErr.data', lang);
  return t(`readErr.${kind}${kind === 'timeout' && noRange ? '.noRange' : ''}`, lang);
}

/** Kullanıcının yazdığı sorgunun hatası: 400 / 422'de sunucunun cümlesi sorunu anlatır, istemcinin kendi cümlesi de aynen kalır; gerisi düz cümle. */
export function queryErrorMessage(err: unknown, lang: Lang): string {
  const text = textOf(err);
  const status = statusOf(text);
  const own = status === 400 || status === 422 || (status === 0 && text !== '' && readErrorKind(err) === 'other');
  return own ? apiErrorText(text) : readErrorMessage(err, lang, false, true);
}

/** Küçük yazılan ham hata: durum kodu + sunucunun metni (JSON ve HTML kabuğu olmadan). */
export function readErrorRaw(err: unknown): string {
  const text = textOf(err);
  const status = statusOf(text);
  const body = apiErrorText(text, '').replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ').trim();
  return [status ? `HTTP ${status}` : '', body].filter(Boolean).join(': ').slice(0, 400);
}
