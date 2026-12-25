import { StatusBadge } from '@/components/coremetry/StatusBadge';
import type { Status } from '@/lib/statusTone';
import type { OpampHealth } from '@/lib/types';

// AgentHealth — ajan durumunun tek etiketi (liste, çekmece, Sunucu ekle).

export const HEALTH_LABEL: Readonly<Record<OpampHealth, string>> = {
  offline: 'Çevrimdışı', config_error: 'Konfig hatası', unhealthy: 'Sağlıksız', no_data: 'Veri gitmiyor',
  applying: 'Uyguluyor', healthy: 'Sağlıklı', unknown: 'Bilinmiyor',
};
const HEALTH_STATUS: Record<OpampHealth, Status> = {
  offline: 'warn', config_error: 'critical', unhealthy: 'critical', no_data: 'critical',
  applying: 'info', healthy: 'ok', unknown: 'unknown',
};

export function HealthBadge({ h }: { h: OpampHealth }) {
  return <StatusBadge status={HEALTH_STATUS[h] ?? 'unknown'} dot>{HEALTH_LABEL[h] ?? h}</StatusBadge>;
}
