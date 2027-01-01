// ruleForm — alarm formunun dört sorusu, SAF: ne izlensin, ne olursa, sınır,
// kime gitsin. Seçimler ayrı durum değildir, taslaktan okunur; düzenlenen kural
// değişmeden kaydedilirse hiçbir alanı değişmez. Sunucu sözleşmesi:
// internal/chstore/alert_condition.go (koşul) ve alert_target*.go (hedef).
import type { AlertRule, RuleNotify, RuleTarget } from '@/lib/types';
import { localize } from '@/lib/format/number';
import { t, tf, type Lang } from '@/lib/i18n';
import { KAFKA_METRICS, DB_STMT_METRICS, HTTP_ROUTE_METRICS, METRICS, emptyDraft } from '@/pages/alerts/constants';
import { defaultRouteRuleName } from '@/pages/alerts/routeAlert';
import { metricRuleAutoName, metricRuleIssues, toMetricRuleDraft } from './metricRule';
import { TRACE_METRICS, toTraceRuleDraft, traceRuleAutoName, traceRuleIssues } from './traceRule';

export type Draft = Partial<AlertRule>;
export type AlertWhat = 'service' | 'endpoint' | 'trace' | 'sql' | 'kafka' | 'metric' | 'log' | 'watcher';
export type RuleWhen = 'fixed' | 'normal' | 'no_data';
/** Formda seçilebilen türler; endpoint servisin yanındaki kutudan seçilir, watcher yalnız içe aktarılır. */
export const ALERT_WHATS: AlertWhat[] = ['service', 'trace', 'sql', 'kafka', 'metric', 'log'];
export const RULE_WHENS: RuleWhen[] = ['fixed', 'normal', 'no_data'];

const KIND: Partial<Record<AlertWhat, Exclude<RuleTarget['kind'], 'condition'>>> = {
  endpoint: 'http_route', trace: 'trace_query', sql: 'db_statement', kafka: 'kafka_client', metric: 'vm_metric',
};
const WHAT_OF: Record<string, AlertWhat> = {
  service: 'service', log_query: 'log', http_route: 'endpoint', trace_query: 'trace', db_statement: 'sql', kafka_client: 'kafka', vm_metric: 'metric',
};

export const isConditionRule = (r: Pick<Draft, 'target'>): boolean => r.target?.kind === 'condition';
export const whenOf = (d: Draft): RuleWhen => (isConditionRule(d) ? d.target!.when ?? 'normal' : 'fixed');

export function whatOf(d: Draft): AlertWhat {
  if (d.watcherJson || d.metric === 'watcher') return 'watcher';
  if (d.target) return WHAT_OF[(isConditionRule(d) ? d.target.base : d.target.kind) ?? ''] ?? 'service';
  return d.logQuery || d.metric === 'log_query' ? 'log' : 'service';
}

/** Ölçülen şeyin sabit sınırlı eşdeğeri (Go MeasuredRule): bağlantı ve liste bunu okur. */
export function measuredRule<T extends Draft>(d: T): T {
  if (!isConditionRule(d)) return d;
  const { base, when: _when, factor: _factor, logQuery, ...rest } = d.target!;
  void _when; void _factor;
  if (base === 'service') return { ...d, service: rest.service ?? '', target: undefined };
  if (base === 'log_query') return { ...d, logQuery: logQuery ?? '', target: undefined };
  return { ...d, target: { ...rest, kind: base as RuleTarget['kind'] } };
}

export const ruleServiceOf = (d: Draft): string => d.target?.service || d.service || '';
export const logQueryOf = (d: Draft): string => (isConditionRule(d) ? d.target!.logQuery : d.logQuery) ?? '';

/* ── Ölçüler ─────────────────────────────────────────────────────────────── */

export function measuresOf(what: AlertWhat): string[] {
  switch (what) {
    case 'service': return METRICS.map(m => m.v);
    case 'endpoint': return HTTP_ROUTE_METRICS.map(m => m.v);
    case 'sql': return DB_STMT_METRICS.map(m => m.v);
    case 'kafka': return KAFKA_METRICS.map(m => m.v);
    case 'trace': return TRACE_METRICS;
    default: return [];
  }
}

export type RuleUnit = '%' | 'ms' | '/s' | '';
export function unitOf(metric: string | undefined): RuleUnit {
  const m = metric ?? '';
  if (m.endsWith('_ms')) return 'ms';
  if (m === 'kafka_producer_error_rate') return '/s';
  return m.endsWith('error_rate') ? '%' : m.endsWith('_rate') ? '/s' : '';
}

const DEFAULT_LIMIT: Record<RuleUnit, number> = { '%': 5, ms: 1000, '/s': 1, '': 100 };
/** Normalin alt sınırı; değerler internal/evaluator/rule_defaults_test.go'da ölçüldü. */
const DEFAULT_FLOOR: Record<RuleUnit, number> = { '%': 2, ms: 200, '/s': 1, '': 20 };
const TRAFFIC_DROP_FLOOR = 0.2;
const limitDefault = (m: string | undefined) => (m === 'kafka_lag_max' ? 1000 : DEFAULT_LIMIT[unitOf(m)]);
function floorDefault(what: AlertWhat, d: Draft): number | undefined {
  if (what === 'metric') return undefined; // birimi bilinmiyor: operatör yazar
  if (d.metric === 'kafka_lag_max') return 1000;
  return d.comparator === '<' && unitOf(d.metric) === '/s' ? TRAFFIC_DROP_FLOOR : DEFAULT_FLOOR[unitOf(d.metric)];
}

const ROUTE_TWIN: Record<string, string> = {
  error_rate: 'http_route_error_rate', p95_ms: 'http_route_p95_ms', p99_ms: 'http_route_p99_ms', request_rate: 'http_route_rate',
};

/** "En az istek" yalnız isteği sayılabilen ölçüde anlamlıdır. */
export const minSamplesApplies = (what: AlertWhat, metric: string | undefined): boolean =>
  (what === 'service' && metric !== 'request_rate' && metric !== 'error_count') || what === 'sql' || what === 'kafka'
  || (what === 'endpoint' && metric !== 'http_route_rate') || (what === 'trace' && metric !== 'trace_count' && metric !== 'trace_error_count');

/* ── Ne olursa ───────────────────────────────────────────────────────────── */

const NO_DATA_METRIC: Partial<Record<AlertWhat, string>> = {
  service: 'request_rate', log: 'log_query', endpoint: 'http_route_rate', sql: 'db_stmt_p95_ms', kafka: 'kafka_lag_max', metric: 'vm_metric', trace: 'trace_count',
};
const NORMAL_SERVICE = new Set(['error_rate', 'error_count', 'request_rate', 'avg_ms', 'p50_ms', 'p95_ms', 'p99_ms']);

/** Neden seçilemez; '' = seçilebilir (Go RuleConditionSupported). */
export function whenBlocked(d: Draft, when: RuleWhen, weightReady: boolean | undefined): '' | 'watcher' | 'builtIn' | 'noHistory' | 'sampling' {
  const what = whatOf(d);
  if (when === 'fixed') return '';
  if (what === 'watcher') return 'watcher';
  if (d.builtIn) return 'builtIn'; // bütün servisleri ölçer; bu iki koşul tek servis izler
  if (when === 'normal') return what === 'log' || what === 'trace' || (what === 'service' && !NORMAL_SERVICE.has(d.metric ?? '') && whenOf(d) === 'fixed') ? 'noHistory' : '';
  return what === 'trace' && weightReady === false && !d.target?.onlyErrors ? 'sampling' : '';
}

export const FACTOR_DEFAULT = 3;

/** Koşul değişti. Ne izlendiği, ad, önem, alıcı ve runbook kalır; sınır alanları yeni koşulun varsayılanı olur. */
export function withWhen(d: Draft, when: RuleWhen): Draft {
  if (whenOf(d) === when) return d;
  const what = whatOf(d);
  const service = ruleServiceOf(d);
  const m = measuredRule(d);
  const metric = when === 'no_data' ? NO_DATA_METRIC[what]
    : whenOf(d) === 'no_data' && what !== 'metric' && what !== 'log' ? measuresOf(what)[0] : d.metric;
  if (when === 'fixed') {
    return { ...m, metric, comparator: d.comparator === '<' && unitOf(metric) === '/s' && whenOf(d) === 'normal' ? '<' : '>',
      forSec: what === 'log' ? 0 : 300, windowSec: 300,
      minSamples: 0, cooldownSec: d.cooldownSec ?? 0, threshold: what === 'metric' ? undefined : what === 'log' ? 0 : limitDefault(metric) };
  }
  const tg: RuleTarget = {
    ...(m.target ?? {}), kind: 'condition', base: what === 'service' ? 'service' : what === 'log' ? 'log_query' : KIND[what], when,
    ...(what === 'service' && { service }), ...(what === 'log' && { logQuery: logQueryOf(d) }),
  };
  delete tg.groupBy;
  delete tg.noData;
  const next: Draft = { ...d, metric, logQuery: '', target: tg, service: what === 'service' ? service : '' };
  if (when === 'no_data') {
    delete tg.factor;
    return { ...next, comparator: '<', threshold: 1, windowSec: 600, forSec: 0, minSamples: 0 };
  }
  tg.factor = FACTOR_DEFAULT;
  next.comparator = d.comparator === '<' || d.comparator === '<=' ? '<' : '>';
  return { ...next, threshold: floorDefault(what, next), windowSec: 300, forSec: 300, minSamples: minSamplesApplies(what, metric) && what !== 'kafka' ? 100 : 0 };
}

/* ── Ne izlensin ─────────────────────────────────────────────────────────── */

/** Yeni kuralın boş hâli. Hazır şablonlar ve kayıtlı presetler kendi değerlerini taşır. */
export const newRuleDraft: Draft = { ...emptyDraft, forSec: 300 };

/** Tür değişti: ad, önem, alıcı, runbook ve servis kalır; ölçü ve sınır yeni türün varsayılanı olur. */
export function toWhat(d: Draft, what: AlertWhat): Draft {
  if (whatOf(d) === what) return d;
  const service = ruleServiceOf(d);
  const { metric, comparator, threshold, windowSec } = emptyDraft;
  const plain: Draft = { ...d, target: undefined, logQuery: '', watcherJson: '', service, metric, comparator, threshold, windowSec, forSec: 300, minSamples: 0, cooldownSec: 0 };
  switch (what) {
    case 'metric': return toMetricRuleDraft(plain);
    case 'trace': return toTraceRuleDraft(plain, service);
    case 'sql': return { ...plain, metric: 'db_stmt_p95_ms', threshold: 1000, windowSec: 600, target: { kind: 'db_statement' } };
    case 'kafka': return { ...plain, service: '', metric: 'kafka_lag_max', threshold: 1000, windowSec: 600, minSamples: 3, cooldownSec: 900, target: { kind: 'kafka_client', service } };
    case 'log': return { ...plain, service: '', metric: 'log_query', threshold: 0, forSec: 0 };
    default: return plain;
  }
}

export function withService(d: Draft, service: string): Draft {
  const what = whatOf(d);
  if (what === 'endpoint') return withRoute({ ...d, target: { ...d.target!, service } }, '');
  if (what === 'service') return { ...d, service, ...(isConditionRule(d) && { target: { ...d.target!, service } }) };
  return { ...d, target: { ...d.target!, service } };
}

export const withLogQuery = (d: Draft, q: string): Draft => (isConditionRule(d) ? { ...d, target: { ...d.target!, logQuery: q } } : { ...d, logQuery: q });

/** SQL ifadesi seçildi ya da bırakıldı; seçilince kural bütün çağıranları ölçer. */
export function withStatement(d: Draft, s: RuleTarget | undefined): Draft {
  const { dbSystem, dbName, stmtHash, sample } = s ?? {};
  const target: RuleTarget = { ...d.target!, dbSystem, dbName, stmtHash, sample };
  return { ...d, target, ...(s && { service: '' }) };
}

/** Servisin yanındaki endpoint kutusu: dolunca kural o endpoint'i, boşalınca bütün servisi ölçer. */
export function withRoute(d: Draft, route: string): Draft {
  const what = whatOf(d);
  const service = ruleServiceOf(d);
  const when = whenOf(d);
  if (what === 'endpoint' && route) return { ...d, target: { ...d.target!, route } };
  if (what === 'service' && !route) return d;
  const cond = when === 'fixed' ? {} : { base: route ? 'http_route' as const : 'service' as const, when, factor: d.target?.factor };
  if (!route) {
    const metric = Object.keys(ROUTE_TWIN).find(k => ROUTE_TWIN[k] === d.metric) ?? 'error_rate';
    return { ...d, metric, service, target: when === 'fixed' ? undefined : { kind: 'condition', service, ...cond } };
  }
  const twin = ROUTE_TWIN[d.metric ?? ''];
  const next: Draft = { ...d, service: '', metric: twin ?? 'http_route_p95_ms', target: { kind: when === 'fixed' ? 'http_route' : 'condition', service, route, ...cond } };
  next.minSamples = minSamplesApplies('endpoint', next.metric) ? d.minSamples || 20 : 0;
  return twin ? next : { ...next, threshold: when === 'normal' ? floorDefault('endpoint', next) : limitDefault(next.metric) };
}

/** Ölçü değişti: birim değişiyorsa sınır yeni birimin varsayılanı olur ("%5" → "5 ms" kalmasın). */
export function withMeasure(d: Draft, metric: string): Draft {
  const what = whatOf(d);
  const next: Draft = { ...d, metric };
  if (unitOf(metric) !== unitOf(d.metric) || what === 'kafka') next.threshold = whenOf(d) === 'normal' ? floorDefault(what, next) : limitDefault(metric);
  if (!minSamplesApplies(what, metric) && d.minSamples) next.minSamples = 0;
  return next;
}

/** Normale göre kuralda yön: alt sınır, yöne göre başka bir şey demektir. */
export function withDirection(d: Draft, comparator: string): Draft {
  const next: Draft = { ...d, comparator };
  return whenOf(d) === 'normal' ? { ...next, threshold: floorDefault(whatOf(d), next) } : next;
}

/* ── Doğrulama, ad, kaydetme ─────────────────────────────────────────────── */

export type RuleIssue = 'service' | 'statement' | 'logQuery' | 'metric' | 'bucket' | 'threshold' | 'factor' | 'sampling' | 'minDuration' | 'filters';

export function ruleIssues(d: Draft, weightReady: boolean | undefined): RuleIssue[] {
  const what = whatOf(d);
  const when = whenOf(d);
  const out = new Set<RuleIssue>();
  const needsService = what === 'endpoint' || what === 'kafka' || what === 'trace' || (what === 'service' && when !== 'fixed');
  if (needsService && !ruleServiceOf(d).trim()) out.add('service');
  if (what === 'sql' && !d.target?.stmtHash) out.add('statement');
  if (what === 'log' && !logQueryOf(d).trim()) out.add('logQuery');
  if (what === 'metric') for (const i of metricRuleIssues(d)) out.add(i);
  if (what === 'trace') for (const i of traceRuleIssues(d, weightReady)) out.add(i === 'metric' ? 'sampling' : i);
  if (typeof d.threshold !== 'number' || !Number.isFinite(d.threshold)) out.add('threshold');
  if (when === 'normal') {
    if ((d.threshold ?? 0) <= 0) out.add('threshold');
    const f = d.target?.factor ?? 0;
    if (!(f >= 1.2 && f <= 100)) out.add('factor');
  }
  return [...out];
}

/** Ölçünün adı, cümle içinde: "hata oranı". Endpoint ve SQL ölçüleri servisinkiyle aynı adı taşır. */
export function measureLabel(metric: string, lang: Lang): string {
  const bare = metric.replace(/^(http_route|db_stmt)_/, '');
  const key = metric.startsWith('trace_') ? `alertsP.t.m.${metric}` : `alertsP.x.m.${bare === 'rate' ? 'request_rate' : bare}`;
  const s = t(key, lang);
  if (s !== key) return s;
  // Yerleşik kuralların taşıma ölçüleri: http_p99_ms → "HTTP süre p99".
  const tr = /^(http|db|rpc|mq_publish|mq_consume)_(error_rate|rate|\w+_ms)$/.exec(metric);
  return tr ? `${t(`alertsP.x.via.${tr[1]}`, lang)} ${measureLabel(tr[2] === 'rate' ? 'request_rate' : tr[2], lang)}` : metric;
}

/** Sayı birimiyle: "%5" · "1000 ms" · "5/sn" · "100". Yuvarlanmaz: kuralın sınırıdır. */
export function limitText(v: number | undefined, unit: RuleUnit, lang: Lang): string {
  if (v === undefined || !Number.isFinite(v)) return '?';
  const n = localize(String(v), lang);
  return unit === '%' ? tf('alertsP.t.pct', lang, { v: n }) : unit === 'ms' ? `${n} ms` : unit === '/s' ? tf('alertsP.x.perSec', lang, { v: n }) : n;
}

export function subjectName(d: Draft, lang: Lang): string {
  const tg = d.target;
  switch (whatOf(d)) {
    case 'endpoint': return [tg?.service, tg?.route].filter(Boolean).join(' ');
    case 'trace': return [tg?.service, tg?.operation].filter(Boolean).join(' · ');
    case 'sql': return (tg?.sample || tg?.stmtHash || '').replace(/\s+/g, ' ').slice(0, 60);
    case 'kafka': return [tg?.service, tg?.topic, tg?.clientId].filter(Boolean).join(' · ');
    case 'metric': return tg?.metricName?.trim() ?? '';
    case 'log': return logQueryOf(d).trim().slice(0, 80);
    default: return ruleServiceOf(d) || t('alertsP.x.anyService', lang);
  }
}

export function autoName(d: Draft, lang: Lang): string {
  const what = whatOf(d);
  const when = whenOf(d);
  const subject = subjectName(d, lang);
  if (!subject) return '';
  if (when === 'fixed') {
    if (what === 'metric') return metricRuleAutoName(d);
    if (what === 'trace') return traceRuleAutoName(d, lang);
    if (what === 'endpoint') return defaultRouteRuleName(d.target!, d.metric ?? '');
  }
  const head = what === 'metric' || what === 'log' ? subject : `${subject}: ${measureLabel(d.metric ?? '', lang)}`;
  if (when === 'no_data') return tf('alertsP.x.name.noData', lang, { s: subject }).slice(0, 200);
  if (when === 'normal') return tf(d.comparator === '<' ? 'alertsP.x.name.below' : 'alertsP.x.name.above', lang, { s: head }).slice(0, 200);
  return `${head} ${d.comparator ?? '>'} ${limitText(d.threshold, unitOf(d.metric), lang)}`.slice(0, 200);
}

/** Kaydedilecek kural: yalnız boş ad doldurulur ve metrik adı kırpılır. */
export function ruleToSave(d: Draft, lang: Lang): Draft {
  const name = d.name?.trim() ? d.name : autoName(d, lang);
  const mn = d.target?.metricName;
  return { ...d, name, ...(mn !== undefined && mn !== mn.trim() && { target: { ...d.target!, metricName: mn.trim() } }) };
}

/** 7 günlük önizlemenin gövdesi: yalnız sonucu değiştiren alanlar (ad yazmak yeniden istemez). */
export function ruleWeekBody(d: Draft): Draft {
  return {
    ...(d.id && { id: d.id }), service: d.service ?? '', metric: d.metric, comparator: d.comparator, threshold: d.threshold,
    windowSec: d.windowSec, forSec: d.forSec ?? 0, cooldownSec: d.cooldownSec ?? 0, minSamples: d.minSamples ?? 0,
    logQuery: d.logQuery ?? '', target: d.target,
  };
}

/* ── Kime gitsin ─────────────────────────────────────────────────────────── */

export type RecipientMode = 'owner' | 'add' | 'only';
export const recipientMode = (n: RuleNotify | undefined): RecipientMode => (n?.teams.length ? n.mode ?? 'add' : 'owner');

/** Saklanan önem ekranda başlangıç önceliğiyle yazılır: critical P2, warning ve info P3
 *  (Go computePriority). Aşımın büyüklüğü ve açık kalma süresi onu sonradan yükseltir. */
export const priorityKey = (severity: string | undefined): string =>
  `alertsP.x.sev.${severity === 'critical' || severity === 'warning' ? severity : 'info'}`;

/* ── Diğer ayarlar ───────────────────────────────────────────────────────── */

export type MoreField = 'name' | 'runbook' | 'window' | 'cooldown' | 'minSamples' | 'noData' | 'groupBy' | 'minDuration' | 'env' | 'cluster' | 'client' | 'service';

/** "Diğer ayarlar"da varsayılandan farklı duran alanlar: kapalı bölüm bunları adıyla yazar. */
export function moreFilled(d: Draft): MoreField[] {
  const what = whatOf(d);
  const when = whenOf(d);
  const tg = d.target;
  const on: [MoreField, unknown][] = [
    ['name', d.name?.trim()], ['runbook', d.runbookUrl?.trim()],
    ['window', when !== 'no_data' && d.windowSec !== 300], ['cooldown', d.cooldownSec],
    ['minSamples', when === 'fixed' && d.minSamples], ['noData', when === 'fixed' && tg?.noData === 'resolve'],
    ['groupBy', when === 'fixed' && tg?.groupBy?.length], ['minDuration', tg?.minDurationMs],
    ['env', tg?.env], ['cluster', tg?.cluster], ['client', tg?.clientId],
    ['service', when === 'fixed' && (what === 'log' || what === 'watcher') && d.service],
  ];
  return on.filter(([, v]) => !!v).map(([k]) => k);
}
