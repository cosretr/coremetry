// traceRule — trace aramasına sabit eşikli kural (target.kind = 'trace_query'),
// SAF çekirdek: taslak, doğrulama, okunur cümle, Traces / Explore süzgecinden
// taslak ve kuraldan /traces bağlantısı. Sunucu sözleşmesi:
// internal/chstore/alert_target_trace.go. React yok, istek yok.
import type { AlertRule, FilterExpr, RuleTarget, SpanMetricSeries, TraceRulePreview } from '@/lib/types';
import { duration, durationSec } from '@/lib/format/duration';
import { localize } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { tracesPivotHref } from '@/lib/pivotHref';
import { encodeFilters } from '@/lib/urlState';
import { exprPlainText } from '@/pages/traces/chipText';
import { SERVICE_KEYS } from '@/pages/explore/model';
import { CMP_KEY } from './metricRule';

type Draft = Partial<AlertRule>;

export const TRACE_RULE = 'trace_query';
export type TraceMetric = 'trace_error_count' | 'trace_error_rate' | 'trace_count' | 'trace_p95_ms' | 'trace_p99_ms';
export const TRACE_METRICS: TraceMetric[] = ['trace_error_count', 'trace_error_rate', 'trace_count', 'trace_p95_ms', 'trace_p99_ms'];
export const MAX_TRACE_FILTERS = 5;
const MAX_VALUES = 20;
const MAX_MIN_DURATION = 600_000;
export const TRACE_WINDOWS = [60, 120, 300, 600, 900];
const DEFAULT_THRESHOLD: Record<TraceMetric, number> = {
  trace_error_count: 5, trace_error_rate: 5, trace_count: 100, trace_p95_ms: 1000, trace_p99_ms: 1000,
};

export const isTraceRule = (r: Pick<Draft, 'target'>): boolean => r.target?.kind === TRACE_RULE;
export const isTraceRuleMetric = (m: string | undefined): m is TraceMetric => TRACE_METRICS.includes(m as TraceMetric);
const isCount = (m: string | undefined) => m === 'trace_count' || m === 'trace_error_count';
/** "Yalnız hatalı" bu ölçülerde anlamsız: ölçü zaten hatalıları ayırıyor. */
export const errorsOnlyApplies = (m: string | undefined) => m !== 'trace_error_count' && m !== 'trace_error_rate';
/** Alt süre sınırı yüzdeliği şişirir: hızlı istekler hesaptan düşerdi. */
export const minDurationApplies = (m: string | undefined) => m !== 'trace_p95_ms' && m !== 'trace_p99_ms';
/** Ölçü başarılı istekleri de sayıyor: örnekleme ağırlığı ister. */
export const needsWeight = (m: string | undefined, onlyErrors: boolean | undefined) => !onlyErrors && m !== 'trace_error_count';

/** Ölçü değişti: yeni ölçüde anlamı olmayan alanlar düşer, eşik o ölçünün varsayılanı olur. */
export function withTraceMetric(d: Draft, metric: TraceMetric): Draft {
  const target = { ...(d.target as RuleTarget) };
  if (!errorsOnlyApplies(metric)) delete target.onlyErrors;
  if (!minDurationApplies(metric)) delete target.minDurationMs;
  return {
    ...d, metric, target,
    threshold: DEFAULT_THRESHOLD[metric],
    minSamples: isCount(metric) ? 0 : d.minSamples || 20,
  };
}

/** Boş trace kuralı: ad, önem, bildirim ve runbook kalır. */
export function toTraceRuleDraft(d: Draft, service: string): Draft {
  return withTraceMetric({
    ...d, service: '', logQuery: '', watcherJson: '', comparator: '>',
    windowSec: 300, forSec: 120, cooldownSec: 900,
    target: { kind: TRACE_RULE, service, operation: '', traceFilters: [] },
  }, 'trace_error_count');
}

// Anahtar sınıfları — Go traceRuleAnySpanKey / traceRuleOwnFields / traceRuleNoKeys
// ile AYNI küme (internal/chstore/alert_target_trace_keys_test.go karşılaştırır).
/** Giriş kaydında aranan kimlik anahtarları; gerisi isteğin servisteki herhangi bir kaydında. */
const ENTRY_KEYS = new Set([
  'cluster', 'container.image.name', 'container.image.tag', 'deployment.environment', 'deployment.environment.name',
  'host.name', 'http.method', 'http.request.method', 'http.response.status_code', 'http.route', 'http.route_shape', 'http.status_code',
  'k8s.container.image.name', 'k8s.container.image.tag', 'k8s.daemonset.name', 'k8s.deployment.name', 'k8s.namespace.name',
  'k8s.node.name', 'k8s.pod.name', 'k8s.replicaset.name', 'k8s.statefulset.name', 'kubernetes.namespace.name',
  'name', 'name_shape', 'op_group', 'operation',
]);
/** Kuralda süzgeç olamayan anahtarlar: kendi alanı var ya da anlamı yok. */
const FORBIDDEN_KEYS = new Set([
  'service.name', 'service_name', 'status', 'status_code', 'duration_ms',
  'kind', 'trace_id', 'trace.id', 'traceId', 'span_id', 'span.id', 'cluster.resolved',
]);
const ANY_SPAN_OPS = new Set(['=', 'IN', 'LIKE', '=~', '>', '>=', '<', '<=', 'EXISTS']);

const bareKey = (k: string) => k.replace(/^span\./, '').replace(/^resource\./, '');
export const isAnySpanKey = (k: string) => !k.startsWith('resource.') && !ENTRY_KEYS.has(k.replace(/^span\./, ''));

/** SAF: süzgeç kuralda kullanılabilir mi. */
export function filterFits(f: FilterExpr): boolean {
  const op = (f.op || '=').toUpperCase();
  if (!f.k.trim() || f.k === 'span.id' || FORBIDDEN_KEYS.has(bareKey(f.k)) || op === 'NOT HAS') return false;
  if (isAnySpanKey(f.k) && !ANY_SPAN_OPS.has(op)) return false;
  if (op === 'EXISTS' || op === 'NOT EXISTS') return true;
  return f.v.length > 0 && f.v.length <= MAX_VALUES && f.v.every(v => v.trim() !== '');
}

export type TraceRuleIssue = 'service' | 'metric' | 'threshold' | 'minDuration' | 'filters';

export function traceRuleIssues(d: Draft, weightReady: boolean | undefined): TraceRuleIssue[] {
  const tg = d.target;
  const th = d.threshold;
  const out: TraceRuleIssue[] = [];
  if (!tg?.service?.trim()) out.push('service');
  if (weightReady === false && needsWeight(d.metric, tg?.onlyErrors)) out.push('metric');
  if (typeof th !== 'number' || !Number.isFinite(th) || th < 0 || (th === 0 && d.comparator !== '>')
    || (d.metric === 'trace_error_rate' && th > 100)) out.push('threshold');
  const min = tg?.minDurationMs ?? 0;
  if (!Number.isFinite(min) || min < 0 || min > MAX_MIN_DURATION) out.push('minDuration');
  const fs = tg?.traceFilters ?? [];
  if (fs.length > MAX_TRACE_FILTERS || !fs.every(filterFits)) out.push('filters');
  return out;
}

const metricText = (d: Draft, lang: Lang) => t(`alertsP.t.m.${isTraceRuleMetric(d.metric) ? d.metric : 'trace_count'}`, lang);

/** "%5" · "1,2 sn" · "100" */
function thresholdText(d: Draft, lang: Lang): string {
  if (d.threshold === undefined) return '?';
  if (d.metric?.endsWith('_ms')) return duration(d.threshold, lang);
  const v = localize(String(d.threshold), lang);
  return d.metric === 'trace_error_rate' ? tf('alertsP.t.pct', lang, { v }) : v;
}

export function traceRuleAutoName(d: Draft, lang: Lang): string {
  const tg = d.target;
  if (!tg?.service) return '';
  return `${[tg.service, tg.operation].filter(Boolean).join(' · ')}: ${metricText(d, lang)} ${d.comparator ?? '>'} ${thresholdText(d, lang)}`.slice(0, 200);
}

/** Kaydedilecek kural: ad boşsa otomatik ad; gerisi olduğu gibi. */
export function traceRuleToSave(d: Draft, lang: Lang): Draft {
  return { ...d, name: d.name?.trim() ? d.name : traceRuleAutoName(d, lang) };
}

/** Önizleme isteği: yalnız sonucu değiştiren alanlar (ad yazmak sonucu bayatlatmaz). */
export function traceRulePreviewBody(d: Draft): Draft {
  return {
    metric: d.metric, service: '', comparator: d.comparator, threshold: d.threshold,
    windowSec: d.windowSec, forSec: d.forSec ?? 0, cooldownSec: d.cooldownSec ?? 0, minSamples: d.minSamples ?? 0,
    target: d.target,
  };
}

/** Hangi istekler: "POST /pay · yalnız hatalı · 1 sn ve üstü · ortam prod · tenant = a". */
export function traceRuleScope(tg: RuleTarget | undefined, lang: Lang): string[] {
  return [
    tg?.operation ?? '',
    tg?.onlyErrors ? t('alertsP.t.onlyErrorsPart', lang) : '',
    tg?.minDurationMs ? tf('alertsP.t.minDurPart', lang, { v: duration(tg.minDurationMs, lang) }) : '',
    tg?.env ? tf('alertsP.t.envPart', lang, { v: tg.env }) : '',
    tg?.cluster ? tf('alertsP.t.clusterPart', lang, { v: tg.cluster }) : '',
    ...(tg?.traceFilters ?? []).map(f => exprPlainText(f, lang)),
  ].filter(Boolean);
}

/** "5 dk içinde hatalı istek sayısı 5 üstünde · 2 dk sürerse · POST /pay" */
export function traceRuleSentence(d: Draft, lang: Lang): string {
  return [
    tf('alertsP.t.sentence', lang, {
      w: durationSec(d.windowSec, lang), m: metricText(d, lang),
      c: tf(`alertsP.m.cond.${CMP_KEY[d.comparator ?? '>'] ?? 'gt'}`, lang, { v: thresholdText(d, lang) }),
    }),
    d.forSec ? tf('alertsP.m.forPart', lang, { d: durationSec(d.forSec, lang) }) : '',
    d.minSamples ? tf('alertsP.t.minSamplesPart', lang, { n: d.minSamples }) : '',
    ...traceRuleScope(d.target, lang),
  ].filter(Boolean).join(' · ');
}

const STATUS_CODES = new Set(['sampling', 'too_many', 'timeout', 'error', 'invalid', 'no_ingest', 'rule_limit', 'time_budget']);
/** Son değerlendirmenin metni; ölçülebildiyse (eşleşme olmasa da) boş. */
export function traceRuleStatusText(code: string | undefined, lang: Lang): string {
  if (!code || code === 'ok' || code === 'no_match' || code === 'few_samples') return '';
  return t(`alertsP.t.status.${STATUS_CODES.has(code) ? code : 'error'}`, lang);
}

export function tracePreviewSeries(p: TraceRulePreview, name: string): SpanMetricSeries[] {
  const points = p.points.filter(x => x.v !== null).map(x => ({ time: x.t, value: x.v as number }));
  return points.length > 1 ? [{ groupKey: [name], points }] : [];
}

/** Kuralın süzgeciyle /traces: aynı giriş kaydını arayan çipler. */
export function traceRuleTracesHref(r: Pick<AlertRule, 'target' | 'metric'>, window: { fromNs: number; toNs: number }): string {
  const tg = r.target as RuleTarget;
  const errors = tg.onlyErrors || !errorsOnlyApplies(r.metric);
  const chips: FilterExpr[] = [
    { k: 'kind', op: 'IN', v: ['server', 'consumer'] },
    ...(tg.operation ? [{ k: 'name', op: '=' as const, v: [tg.operation] }] : []),
    ...(errors ? [{ k: 'status_code', op: '=' as const, v: ['error'] }] : []),
    ...(tg.minDurationMs ? [{ k: 'duration_ms', op: '>=' as const, v: [String(tg.minDurationMs)] }] : []),
    ...(tg.traceFilters ?? []),
  ];
  const href = tracesPivotHref({
    window, service: tg.service, env: tg.env, cluster: tg.cluster, filters: encodeFilters(chips), rootOnly: false,
    sort: r.metric === 'trace_p95_ms' || r.metric === 'trace_p99_ms' ? 'duration' : undefined,
  });
  // Ortamsız kural bütün ortamları sayar; adres bunu yazmazsa hatırlanan ortam daraltırdı.
  return tg.env ? href : `${href}&env=`;
}

/* ── Traces / Explore süzgecinden taslak ─────────────────────────────────── */

export interface TraceSearch {
  service?: string;
  /** Birden çok servis istenen arama ("hepsi geçsin"). */
  services?: string[];
  operation?: string;
  filters?: FilterExpr[];
  onlyErrors?: boolean;
  minMs?: string;
  maxMs?: string;
  env?: string;
  cluster?: string;
  search?: string;
  rootOnly?: boolean;
  /** VE / VEYA grubu ya da elle yazılmış sorgu: okunur metni. */
  advanced?: string;
}
export interface TraceRuleSeed { metric: TraceMetric; target: RuleTarget; skipped: string[] }

const one = (f: FilterExpr) => (f.op === '=' && f.v.length === 1 ? f.v[0] : '');
const entryKinds = (f: FilterExpr) => f.k === 'kind' && f.op === 'IN' && f.v.length === 2
  && f.v.map(v => v.toLowerCase()).sort().join() === 'consumer,server';

/** SAF: ekrandaki arama → kural taslağı. Taşınamayan her süzgeç `skipped`ta adıyla durur. */
export function traceRuleSeed(s: TraceSearch, lang: Lang): TraceRuleSeed {
  const skipped: string[] = [];
  const note = (key: string, v: string | number) => skipped.push(tf(`alertsP.t.skip.${key}`, lang, { v }));
  const target: RuleTarget = { kind: TRACE_RULE, service: s.service?.trim() ?? '', operation: s.operation ?? '', traceFilters: [] };
  let onlyErrors = !!s.onlyErrors;
  let min = Number(s.minMs) || 0;
  for (const f of s.filters ?? []) {
    const v = one(f);
    if (v && SERVICE_KEYS.has(f.k) && (!target.service || target.service === v)) target.service = v;
    else if (v && (f.k === 'name' || f.k === 'operation') && (!target.operation || target.operation === v)) target.operation = v;
    else if ((f.k === 'status_code' || f.k === 'status') && v.toLowerCase() === 'error') onlyErrors = true;
    else if (f.k === 'duration_ms' && f.op === '>=' && Number(f.v[0]) > 0) min = Math.max(min, Number(f.v[0]));
    else if (entryKinds(f)) continue; // kural zaten yalnız giriş isteklerini sayar
    else if (filterFits(f) && target.traceFilters!.length < MAX_TRACE_FILTERS) target.traceFilters!.push(f);
    else skipped.push(exprPlainText(f, lang));
  }
  for (const svc of s.services ?? []) {
    if (!target.service) target.service = svc;
    else if (svc !== target.service) note('service', svc);
  }
  if (s.env) target.env = s.env;
  if (s.cluster) target.cluster = s.cluster;
  if (s.search?.trim()) note('search', s.search.trim());
  if (Number(s.maxMs) > 0) note('max', duration(Number(s.maxMs), lang));
  if (s.rootOnly) note('root', '');
  if (s.advanced) note('advanced', s.advanced);
  if (min > MAX_MIN_DURATION) { note('min', duration(min, lang)); min = 0; }
  // Arama hatalıları istiyorsa ya da hiç daraltmıyorsa soru "kaç hata"dır; aksi
  // hâlde aranan isteklerin kendisi sayılır.
  const narrowed = min > 0 || target.traceFilters!.length > 0;
  const metric: TraceMetric = onlyErrors || !narrowed ? 'trace_error_count' : 'trace_count';
  if (min > 0) target.minDurationMs = min;
  return { metric, target, skipped };
}

export function seedToDraft(d: Draft, seed: TraceRuleSeed): Draft {
  const base = toTraceRuleDraft(d, seed.target.service ?? '');
  return withTraceMetric({ ...base, target: seed.target }, seed.metric);
}

/** Alarmlar sayfasına taşınan taslak (router state; kullanılınca silinir). */
export interface AlertsNavState { traceRuleSeed?: TraceRuleSeed }
