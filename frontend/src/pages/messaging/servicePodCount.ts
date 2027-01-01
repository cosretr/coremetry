import { count } from '@/lib/format/number';
import { tf, type Lang } from '@/lib/i18n';

/** "3 servis, 6 pod" — çağıran satırları servis × pod'dur; satır sayısı ne servis ne pod sayısıdır. SAF. */
export function servicePodCount(rows: readonly { service: string; pod: string }[], lang: Lang): string {
  const pods = new Set(rows.map(r => r.pod).filter(Boolean)).size;
  const svc = tf('mt.nServices', lang, { n: count(new Set(rows.map(r => r.service)).size, lang) });
  return pods > 0 ? `${svc}, ${tf('mt.nPods', lang, { n: count(pods, lang) })}` : svc;
}
