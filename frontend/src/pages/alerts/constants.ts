import type { AlertRule } from '@/lib/types';
import { currentLang, t, uiT } from '@/lib/i18n';

// Shared constants + types for the Alerts page. Split out of the
// Alerts.tsx monolith (v0.8.252 refactor) verbatim.

// User-saved presets (v0.5.157) — same shape as the built-in
// TEMPLATES but persisted server-side via saved_views (page='
// alert-template'). The queryString column holds the draft as
// JSON; reusing the existing saved-views table avoids inventing
// a new persistence path.
export type UserPreset = {
  id: string;
  name: string;
  shared: boolean;
  draft: Partial<AlertRule>;
};

export const METRICS = [
  { v: 'error_rate',   get label() { return uiT('ui.m.errorRate3'); } },
  { v: 'p99_ms',       get label() { return uiT('ui.m.p99LatencyMs'); } },
  { v: 'p95_ms',       get label() { return uiT('ui.m.p95LatencyMs'); } },
  { v: 'p50_ms',       get label() { return uiT('ui.m.p50LatencyMs'); } },
  { v: 'avg_ms',       get label() { return uiT('ui.m.avgLatencyMs'); } },
  { v: 'request_rate', get label() { return uiT('ui.m.requestRateS'); } },
  { v: 'error_count',  get label() { return uiT('ui.m.errorCount'); } },
];

// v0.10.331 — hedefli (DB ifadesi) kural metrikleri; p95 varsayılan (spec).
export const DB_STMT_METRICS = [
  { v: 'db_stmt_p95_ms', get label() { return uiT('ui.m.statementP95Ms'); } },
  { v: 'db_stmt_p99_ms', get label() { return uiT('ui.m.statementP99Ms'); } },
  { v: 'db_stmt_max_ms', get label() { return uiT('ui.m.statementMaxSingleExecutionMs'); } },
  { v: 'db_stmt_avg_ms', get label() { return uiT('ui.m.statementAvgMs'); } },
];
export const isDbStmtMetric = (m: string | undefined) => !!m && m.startsWith('db_stmt_');

// v0.10.554 — Kafka istemci hedefli kural metrikleri (Messaging Kafka Faz 5).
// Lag = bu istemcinin gördüğü partition lag'i; consumer group lag'i DEĞİL.
export const KAFKA_METRICS = [
  { v: 'kafka_lag_max', get label() { return t('ui.g.highestLagTheClientSees', currentLang()); } },
  { v: 'kafka_producer_error_rate', get label() { return t('ui.g.sendErrorsRecordsS', currentLang()); } },
];
export const isKafkaMetric = (m: string | undefined) => !!m && m.startsWith('kafka_');
// v0.10.705 — http_route hedefli kural metrikleri (Dynatrace paritesi #3);
// ölçü spanmetrics_1m (service, http.route), env-agnostik.
export const HTTP_ROUTE_METRICS = [
  { v: 'http_route_p95_ms', get label() { return uiT('ui.m.routeP95Ms'); } },
  { v: 'http_route_p99_ms', get label() { return uiT('ui.m.routeP99Ms'); } },
  { v: 'http_route_error_rate', get label() { return uiT('ui.m.routeErrorRate'); } },
  { v: 'http_route_rate', get label() { return uiT('ui.m.routeRequestRateS'); } },
];
export const isHttpRouteMetric = (m: string | undefined) => !!m && m.startsWith('http_route_');
export const httpRouteUnit = (m: string | undefined) =>
  m === 'http_route_error_rate' ? '%' : m === 'http_route_rate' ? '/s' : 'ms';
export const targetMetrics = (kind: string | undefined) =>
  kind === 'http_route' ? HTTP_ROUTE_METRICS
    : kind === 'kafka_client' ? KAFKA_METRICS : kind === 'db_statement' ? DB_STMT_METRICS : METRICS;
export const COMPARATORS = ['>', '>=', '<', '<='];
export const SEVERITIES = ['info', 'warning', 'critical'];

export const WINDOWS = [
  { v: 60,    get label() { return uiT('ui.m.x1Min'); } },
  { v: 300,   get label() { return uiT('ui.m.x5Min'); } },
  { v: 600,   get label() { return uiT('ui.m.x10Min'); } },
  { v: 1800,  get label() { return uiT('ui.m.x30Min'); } },
  { v: 3600,  label: '1 hour' },
];

// Empty draft used for both "+ New" and as the reset value after save.
// Kept at module scope so the create/edit reset paths share one source.
export const emptyDraft: Partial<AlertRule> = {
  name: '', service: '', metric: 'error_rate', comparator: '>',
  threshold: 5, windowSec: 300, severity: 'warning', enabled: true,
};

// Alert rule templates — Datadog "monitor templates" pattern.
// Each is a one-click pre-fill of the new-rule form for a
// scenario operators wire up over and over. Tweaks (specific
// service, custom threshold) happen after the operator clicks
// the template; the form stays editable.
//
// Naming convention: `{Severity} · {Scenario}` so the picker
// reads as "what kind of problem is this watching for".
export const TEMPLATES: { id: string; label: string; description: string; draft: Partial<AlertRule> }[] = [
  {
    id: 'tpl-high-error-rate',
    get label() { return uiT('ui.m.highErrorRate5'); },
    get description() { return uiT('ui.m.firesWhenAServicesSpanError'); },
    draft: { ...emptyDraft, name: 'High error rate', metric: 'error_rate', comparator: '>', threshold: 5,  windowSec: 300, severity: 'critical' },
  },
  {
    id: 'tpl-warn-error-rate',
    get label() { return uiT('ui.m.warningErrorRate1'); },
    get description() { return uiT('ui.m.lowerSeverityCounterpartEarlyWarningBefo'); },
    draft: { ...emptyDraft, name: 'Elevated error rate', metric: 'error_rate', comparator: '>', threshold: 1, windowSec: 600, severity: 'warning' },
  },
  {
    id: 'tpl-slow-p99',
    get label() { return uiT('ui.m.slowP991s'); },
    get description() { return uiT('ui.m.tailLatencyRegressionCatcherMostUser'); },
    draft: { ...emptyDraft, name: 'Slow P99 latency', metric: 'p99_ms', comparator: '>', threshold: 1000, windowSec: 600, severity: 'warning' },
  },
  {
    id: 'tpl-very-slow-p99',
    get label() { return uiT('ui.m.verySlowP995s'); },
    get description() { return uiT('ui.m.criticalLatencyBandTypicalUserIs'); },
    draft: { ...emptyDraft, name: 'Critical P99 latency', metric: 'p99_ms', comparator: '>', threshold: 5000, windowSec: 300, severity: 'critical' },
  },
  {
    id: 'tpl-traffic-drop',
    get label() { return uiT('ui.m.serviceDisappearedRps0'); },
    get description() { return uiT('ui.m.triggersWhenRequestRateDropsTo'); },
    draft: { ...emptyDraft, name: 'Service disappeared', metric: 'request_rate', comparator: '<', threshold: 0.01, windowSec: 300, severity: 'critical' },
  },
  {
    id: 'tpl-error-burst',
    get label() { return uiT('ui.m.errorBurst100ErrorsIn5m'); },
    get description() { return uiT('ui.m.absoluteCountThresholdCatchesASudden'); },
    draft: { ...emptyDraft, name: 'Error count burst', metric: 'error_count', comparator: '>', threshold: 100, windowSec: 300, severity: 'warning' },
  },
];
