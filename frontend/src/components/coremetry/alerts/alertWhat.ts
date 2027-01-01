// alertWhat — yeni kural formunda "neye alarm kurulsun" seçimi, SAF. Seçim ayrı
// bir durum değildir: taslaktan okunur, seçim taslağı o türün varsayılanına çevirir.
import type { AlertRule } from '@/lib/types';
import { isMetricRule, metricRuleService, toBuiltInDraft, toMetricRuleDraft } from './metricRule';
import { isTraceRule, toTraceRuleDraft } from './traceRule';

type Draft = Partial<AlertRule>;
export type AlertWhat = 'service' | 'endpoint' | 'trace' | 'metric' | 'sql';
export const ALERT_WHATS: AlertWhat[] = ['service', 'endpoint', 'trace', 'metric', 'sql'];

/** null: tür burada seçilmez (yerleşik kural, log / watcher kuralı, Kafka istemcisi). */
export function whatOf(d: Draft): AlertWhat | null {
  if (d.builtIn || d.logQuery || d.watcherJson || d.metric === 'log_query' || d.metric === 'watcher' || d.target?.kind === 'kafka_client') return null;
  if (!d.target) return 'service';
  if (isMetricRule(d)) return 'metric';
  if (isTraceRule(d)) return 'trace';
  return d.target.kind === 'http_route' ? 'endpoint' : 'sql';
}

/** Ad, önem, bildirim, runbook ve servis taşınır; ölçü ve eşik yeni türün varsayılanı olur. */
export function toWhat(d: Draft, what: AlertWhat): Draft {
  if (whatOf(d) === what) return d;
  const service = d.service || d.target?.service || metricRuleService(d);
  const plain: Draft = { ...toBuiltInDraft(d), service, minSamples: 0 };
  switch (what) {
    case 'service': return plain;
    case 'metric': return toMetricRuleDraft(plain);
    case 'trace': return toTraceRuleDraft(plain, service);
    case 'sql': return { ...plain, metric: 'db_stmt_p95_ms', threshold: 1000, windowSec: 600, target: { kind: 'db_statement' } };
    // Endpoints ekranındaki kısa formun varsayılanları (RouteAlertModal).
    case 'endpoint': return {
      ...plain, service: '', metric: 'http_route_p95_ms', threshold: 1000, windowSec: 600, minSamples: 20, forSec: 300, cooldownSec: 900,
      target: { kind: 'http_route', service, route: '' },
    };
  }
}
