import { count } from '@/lib/format/number';
import { tf, type Lang } from '@/lib/i18n';

/** Sunucunun çağıran satırı tavanı (chstore/dependencies.go, messaging detayı LIMIT 500). */
export const CALLER_ROWS_CAP = 500;

/** "3 servis, 6 pod" — çağıran satırları servis × pod'dur; satır sayısı ne servis ne pod sayısıdır.
 *  `capped`: liste tavana dayandı, sayılar alt sınır ("12+ servis, 480+ pod"). SAF. */
export function servicePodCount(rows: readonly { service: string; pod: string }[], lang: Lang, capped = false): string {
  const n = (v: number) => count(v, lang) + (capped ? '+' : '');
  const pods = new Set(rows.map(r => r.pod).filter(Boolean)).size;
  const svc = tf('mt.nServices', lang, { n: n(new Set(rows.map(r => r.service)).size) });
  return pods > 0 ? `${svc}, ${tf('mt.nPods', lang, { n: n(pods) })}` : svc;
}
