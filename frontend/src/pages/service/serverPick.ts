import type { ServiceServers } from '@/lib/types';

/** SAF: gösterilecek sunucu. Listede olmayan ad yalnız liste kesikken geçerlidir. */
export function pickServer(s: ServiceServers, wanted: string): string {
  if (wanted && (s.hosts.includes(wanted) || s.more || s.total > s.hosts.length)) return wanted;
  return s.hosts[0] ?? '';
}
