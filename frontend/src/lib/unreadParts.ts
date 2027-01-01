// unreadParts — ikincil okumalar düşünce TEK cümle. SAF.
// Bölümünü sessizce gizleyen sorgular burada toplanır: aynı neden birden çok
// bölümü düşürdüyse sayfa uyarıyla dolmaz. `data` yoksa "okunamadı", eski veri
// duruyorsa "son okuma başarısız". 404 kayıt yok demektir, okuma hatası değil.
import { tf, type Lang } from './i18n';

export interface ReadState { isError: boolean; data?: unknown; error?: unknown; refetch?: () => unknown }
export type UnreadPart = readonly [label: string, q: ReadState];
export interface UnreadNote { text: string; onRetry: () => void }

const missing = (q: ReadState) => q.error instanceof Error && q.error.message.startsWith('HTTP 404');

/** Okuma düştü ve gösterilecek eski değer de yok. */
export const isUnread = (q: ReadState): boolean => q.isError && q.data === undefined && !missing(q);
/** Ekranda önceki değer duruyor ama son tazeleme düştü. */
export const isStale = (q: ReadState): boolean => q.isError && q.data !== undefined;

/** Sunucunun `failed: [bölüm]` alanı: yalnız adı verilen bölümler, tek cümlede. */
export function failedParts(failed: readonly string[] | undefined, labels: Readonly<Record<string, string>>, refetch: (() => unknown) | undefined, lang: Lang): UnreadNote | null {
  return unreadParts(Object.entries(labels).map(([k, l]) => [l, { isError: !!failed?.includes(k), refetch }] as const), lang);
}

/** `QueryErrorInline`a doğrudan yayılır; düşen okuma yoksa null. */
export function unreadParts(parts: readonly UnreadPart[], lang: Lang): UnreadNote | null {
  const names = (f: (q: ReadState) => boolean) => [...new Set(parts.filter(([, q]) => f(q)).map(([l]) => l))].join(', ');
  const gone = names(isUnread);
  const old = names(isStale);
  if (!gone && !old) return null;
  return {
    text: [gone && tf('readErr.parts', lang, { list: gone }), old && tf('readErr.stale', lang, { list: old })].filter(Boolean).join(' '),
    onRetry: () => { for (const [, q] of parts) if (isUnread(q) || isStale(q)) void q.refetch?.(); },
  };
}
