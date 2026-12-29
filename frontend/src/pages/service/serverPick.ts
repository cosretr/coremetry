import { urlSpec, zParam, zText } from '@/lib/urlSchema';
import type { ServiceServers } from '@/lib/types';

/** ?server= — "Sunucu" sekmesi ve Windows servisinin Metrics sekmesi aynı parametreyi kullanır. */
export const SERVER_URL = urlSpec({ server: zParam(zText(255), '') });

/** SAF: gösterilecek sunucu. Listede olmayan ad yalnız liste kesikken geçerlidir. */
export function pickServer(s: ServiceServers, wanted: string): string {
  if (wanted && (s.hosts.includes(wanted) || s.more || s.total > s.hosts.length)) return wanted;
  return s.hosts[0] ?? '';
}
