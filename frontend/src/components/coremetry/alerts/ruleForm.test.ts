import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import type { AlertRule, RuleTarget, RuleWeekPreview } from '@/lib/types';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import { METRICS } from '@/pages/alerts/constants';
import {
  ALERT_WHATS, RULE_WHENS, autoName, isConditionRule, measuredRule, moreFilled, newRuleDraft, priorityKey, recipientMode, ruleIssues,
  ruleServiceOf, ruleToSave, ruleWeekBody, toWhat, whatOf, whenBlocked, whenOf, withDirection, withLogQuery, withMeasure, withRoute,
  withService, withStatement, withWhen, type Draft,
} from './ruleForm';
import { CONDITION_CODES, conditionPhrase, conditionStatusText, ruleSentence } from './ruleText';
import { weekAskable, weekChart, weekEventHref, weekHeadline, weekNeedsClick, weekNotes, weekRegions } from './ruleWeek';

const base: AlertRule = {
  id: 'r1', name: 'ad', service: '', metric: 'error_rate', comparator: '>', threshold: 5, windowSec: 420, severity: 'info', enabled: false, builtIn: false,
  createdAt: 9, forSec: 45, minSamples: 3, cooldownSec: 7, runbookUrl: '/runbook?id=x', notify: { teams: ['ekip-a'], mode: 'only' },
};
const cond = (t: Partial<RuleTarget>, p: Partial<AlertRule> = {}): AlertRule =>
  ({ ...base, ...p, target: { kind: 'condition', when: 'normal', factor: 2.5, ...t } });
const RULES: Record<string, AlertRule> = {
  servis: { ...base, service: 'checkout' },
  'bütün servisler, yerleşik ölçü': { ...base, metric: 'http_p99_ms', builtIn: true },
  endpoint: { ...base, metric: 'http_route_p95_ms', target: { kind: 'http_route', service: 'checkout', route: '/pay' } },
  sql: { ...base, metric: 'db_stmt_p95_ms', target: { kind: 'db_statement', dbSystem: 'oracle', dbName: 'X', stmtHash: '42', sample: 'SELECT 1' } },
  kafka: { ...base, metric: 'kafka_lag_max', target: { kind: 'kafka_client', service: 'checkout', topic: 'orders', clientId: 'c-1' } },
  metrik: { ...base, metric: 'vm_metric', target: { kind: 'vm_metric', metricName: 'queue_depth', aggregation: 'max', groupBy: ['host'], noData: 'resolve', metricFilters: [{ key: 'env', op: '!=', value: 'dev' }] } },
  trace: { ...base, metric: 'trace_error_count', comparator: '>=', target: { kind: 'trace_query', service: 'checkout', operation: 'POST /pay', traceFilters: [{ k: 'tenant', op: '=', v: ['a'] }], env: 'prod' } },
  log: { ...base, metric: 'log_query', logQuery: 'level:error', service: 'checkout' },
  watcher: { ...base, metric: 'watcher', watcherJson: '{"a":1}' },
  'normal, servis': cond({ base: 'service', service: 'checkout' }, { service: 'checkout' }),
  'normal, endpoint': cond({ base: 'http_route', service: 'checkout', route: '/pay' }, { metric: 'http_route_error_rate' }),
  'normal, metrik': cond({ base: 'vm_metric', metricName: 'queue_depth', aggregation: 'avg' }, { metric: 'vm_metric', minSamples: 0 }),
  'veri kesildi, trace': cond({ base: 'trace_query', when: 'no_data', factor: undefined, service: 'checkout', operation: '' }, { metric: 'trace_count', comparator: '<', threshold: 1 }),
  'veri kesildi, log': cond({ base: 'log_query', when: 'no_data', factor: undefined, logQuery: 'x' }, { metric: 'log_query', comparator: '<', threshold: 1 }),
};
const svc = (p: Draft = {}): Draft => ({ ...newRuleDraft, service: 'card-service', ...p });

describe('kayıtlı kural', () => {
  it.each(Object.entries(RULES))('%s: açılıp kaydedilince hiçbir alanı değişmez', (_n, r) => {
    expect(ruleToSave(r, 'tr')).toEqual(r);
    expect(withWhen(r, whenOf(r))).toBe(r);
    expect(toWhat(r, whatOf(r))).toBe(r);
  });
  it('ad boşsa dolar, metrik adı kırpılır', () => {
    const s = ruleToSave({ ...RULES.metrik, name: ' ', target: { ...RULES.metrik.target!, metricName: ' queue_depth ' } }, 'tr');
    expect(s.name).toBe('queue_depth > 5');
    expect(s.target?.metricName).toBe('queue_depth');
  });
  it('ölçülen kural, koşulsuz eşdeğeridir', () => {
    expect(measuredRule(RULES['normal, servis'])).toMatchObject({ service: 'checkout', target: undefined });
    expect(measuredRule(RULES['normal, endpoint']).target).toEqual({ kind: 'http_route', service: 'checkout', route: '/pay' });
    expect(measuredRule(RULES['veri kesildi, log'])).toMatchObject({ logQuery: 'x', target: undefined });
  });
});

describe('dört soru', () => {
  it('her tür kendine çevrilir; ad, önem, alıcı, runbook ve servis kalır', () => {
    for (const w of ALERT_WHATS) {
      const d = toWhat(w === 'service' ? toWhat(RULES.servis, 'trace') : RULES.servis, w);
      expect(whatOf(d)).toBe(w);
      expect(d).toMatchObject({ name: 'ad', severity: 'info', runbookUrl: '/runbook?id=x', notify: base.notify });
    }
    expect(toWhat(RULES.servis, 'trace').target?.service).toBe('checkout');
    expect(ruleServiceOf(toWhat(toWhat(RULES.servis, 'kafka'), 'service'))).toBe('checkout');
  });
  it('endpoint kutusu dolunca endpoint, boşalınca servis ölçülür; ölçü ve koşul korunur', () => {
    for (const when of RULE_WHENS) {
      const s = withWhen(svc({ metric: 'p95_ms', threshold: 800 }), when);
      const r = withRoute(s, '/pay');
      expect(whatOf(r)).toBe('endpoint');
      expect(whenOf(r)).toBe(when);
      expect(r.service).toBe('');
      const back = withRoute(r, '');
      expect(whatOf(back)).toBe('service');
      expect(back.metric).toBe(s.metric);
      expect(ruleServiceOf(back)).toBe('card-service');
    }
    expect(whatOf(withService(withRoute(svc(), '/pay'), 'b'))).toBe('service'); // endpoint başka servisindir
  });
  it('koşul değişimi: normal ve veri kesildi sözleşmesi, sabite dönüş', () => {
    const n = withWhen(svc(), 'normal');
    expect(n).toMatchObject({ service: 'card-service', metric: 'error_rate', comparator: '>', threshold: 2, windowSec: 300, forSec: 300, minSamples: 100,
      target: { kind: 'condition', base: 'service', when: 'normal', factor: 3, service: 'card-service' } });
    const nd = withWhen(n, 'no_data');
    expect(nd).toMatchObject({ metric: 'request_rate', comparator: '<', threshold: 1, windowSec: 600, minSamples: 0 });
    expect(nd.target).toEqual({ kind: 'condition', base: 'service', when: 'no_data', service: 'card-service' });
    expect(withWhen(nd, 'fixed')).toMatchObject({ metric: 'error_rate', threshold: 5, comparator: '>', target: undefined, service: 'card-service' });
    const log = withWhen(withLogQuery(toWhat(svc(), 'log'), 'x'), 'no_data');
    expect(log).toMatchObject({ logQuery: '', service: '', target: { base: 'log_query', logQuery: 'x' } });
    expect(withWhen(log, 'fixed')).toMatchObject({ logQuery: 'x', target: undefined });
    expect(withWhen(RULES.metrik, 'normal').target).not.toHaveProperty('groupBy'); // sunucu reddeder
  });
  it('ölçünün birimi değişince sınır da değişir; aynı birimde kalır', () => {
    expect(withMeasure(svc({ threshold: 7 }), 'p95_ms').threshold).toBe(1000);
    expect(withMeasure(svc({ metric: 'p95_ms', threshold: 7 }), 'p99_ms').threshold).toBe(7);
    const drop = withDirection(withMeasure(withWhen(svc(), 'normal'), 'request_rate'), '<');
    expect(drop).toMatchObject({ comparator: '<', threshold: 0.2, minSamples: 0 });
  });
  it('SQL ifadesi seçilince kural bütün çağıranları ölçer', () => {
    const d = withStatement(toWhat(svc(), 'sql'), RULES.sql.target);
    expect(d.service).toBe('');
    expect(d.target).toMatchObject({ kind: 'db_statement', stmtHash: '42' });
    expect(ruleIssues(withStatement(d, undefined), true)).toContain('statement');
  });
  it('eksikler alan alan', () => {
    expect(ruleIssues(newRuleDraft, true)).toEqual([]);
    expect(ruleIssues(withWhen(newRuleDraft, 'normal'), true)).toEqual(['service']);
    expect(ruleIssues(toWhat(newRuleDraft, 'metric'), true)).toEqual(['metric', 'threshold']);
    expect(ruleIssues(toWhat(newRuleDraft, 'log'), true)).toEqual(['logQuery']);
    expect(ruleIssues({ ...withWhen(svc(), 'normal'), threshold: 0 }, true)).toEqual(['threshold']);
    const n = withWhen(svc(), 'normal');
    expect(ruleIssues({ ...n, target: { ...n.target!, factor: 1 } }, true)).toEqual(['factor']);
  });
  it('önizleme gövdesi ada, öneme ve alıcıya bağlı değil', () => {
    expect(ruleWeekBody({ ...base, name: 'x', severity: 'critical', notify: undefined })).toEqual(ruleWeekBody(base));
  });
  it('kapalı "Diğer ayarlar" dolu alanları söyler', () => {
    expect(moreFilled(newRuleDraft)).toEqual([]);
    expect(moreFilled(RULES.metrik)).toEqual(['name', 'runbook', 'window', 'cooldown', 'minSamples', 'noData', 'groupBy']);
  });
  it('öncelik ve alıcı', () => {
    expect(['critical', 'warning', 'info', 'tuhaf'].map(s => TR[priorityKey(s)])).toEqual(['P2', 'P3', 'P3 (bilgi)', 'P3 (bilgi)']);
    expect(recipientMode(undefined)).toBe('owner');
    expect(recipientMode({ teams: ['a'] })).toBe('add');
  });
});

// Ekranda seçilebilen koşul sunucuda da geçerli olmalı: Go RuleConditionSupported.
describe('hangi koşul seçilebilir', () => {
  const go = readFileSync(resolve(__dirname, '../../../../../internal/chstore/alert_condition.go'), 'utf8');
  it('sunucunun desteklemediği tür kapalıdır', () => {
    expect(go).toMatch(/case RuleTargetHTTPRoute, RuleTargetDBStatement, RuleTargetKafkaClient, RuleTargetVMMetric:\s*return true/);
    const open = (w: (typeof ALERT_WHATS)[number]) => RULE_WHENS.filter(x => !whenBlocked(toWhat(svc(), w), x, true));
    expect(Object.fromEntries(ALERT_WHATS.map(w => [w, open(w)]))).toEqual({
      service: RULE_WHENS, sql: RULE_WHENS, kafka: RULE_WHENS, metric: RULE_WHENS, trace: ['fixed', 'no_data'], log: ['fixed', 'no_data'],
    });
    for (const { v } of METRICS) expect(whenBlocked(svc({ metric: v }), 'normal', true), v).toBe('');
    expect(whenBlocked(svc({ metric: 'http_p99_ms' }), 'normal', true)).toBe('noHistory');
    expect(whenBlocked({ ...svc(), builtIn: true }, 'no_data', true)).toBe('builtIn');
    expect(whenBlocked(RULES.watcher, 'normal', true)).toBe('watcher');
    expect(whenBlocked(RULES.trace, 'no_data', false)).toBe('sampling');
  });
});

describe('cümle', () => {
  const who = { notify: undefined };
  const normal = withWhen(svc(), 'normal');
  const drop = withDirection(withMeasure(normal, 'request_rate'), '<');
  const silent = withWhen(svc(), 'no_data');
  it.each<[string, Draft, string, string]>([
    ['sabit', svc(), "card-service hata oranı 5 dakika boyunca %5'i aşarsa servisin ekibine haber ver.",
      'If card-service error rate goes above 5% for 5 minutes, notify the service\'s team.'],
    ['ek: 2, 6, 10, 1000', svc({ threshold: 2 }), "card-service hata oranı 5 dakika boyunca %2'yi aşarsa servisin ekibine haber ver.",
      'If card-service error rate goes above 2% for 5 minutes, notify the service\'s team.'],
    ['ms', svc({ metric: 'p95_ms', threshold: 800, forSec: 0 }), "card-service süre p95 son 5 dakikada 800 ms'yi aşarsa servisin ekibine haber ver.",
      'If card-service p95 latency goes above 800 ms in the last 5 minutes, notify the service\'s team.'],
    ['normal', normal, 'card-service hata oranı 5 dakika boyunca normalinin 3 katını aşarsa servisin ekibine haber ver.',
      'If card-service error rate goes above 3 times its normal for 5 minutes, notify the service\'s team.'],
    ['düşüş', drop, "card-service istek sayısı 5 dakika boyunca normalinin %33'ünün altına düşerse servisin ekibine haber ver.",
      'If card-service request rate drops below 33% of its normal for 5 minutes, notify the service\'s team.'],
    ['veri kesildi', silent, 'card-service servisinden 10 dakika veri gelmezse servisin ekibine haber ver.',
      'If no data arrives from card-service for 10 minutes, notify the service\'s team.'],
    ['ekip', svc({ notify: { teams: ['ekip-a'], mode: 'only' } }), "card-service hata oranı 5 dakika boyunca %5'i aşarsa yalnız ekip-a ekibine haber ver.",
      'If card-service error rate goes above 5% for 5 minutes, notify only the ekip-a team.'],
    ['metrik', { ...RULES.metrik, ...who, forSec: 300 }, 'Her host için queue_depth (en yüksek, env != dev) 5 dakika boyunca 5\'i aşarsa varsayılan alıcılara haber ver.',
      'If for any host, queue_depth (maximum, env != dev) goes above 5 for 5 minutes, notify the default recipients.'],
  ])('%s', (_n, d, tr, en) => {
    expect(ruleSentence(d, 'tr')).toBe(tr);
    expect(ruleSentence(d, 'en')).toBe(en);
  });
  it('her kayıtlı kuralın listede cümlesi var, boş yer tutucu kalmaz', () => {
    for (const r of Object.values(RULES)) for (const lang of ['tr', 'en'] as const) {
      const s = conditionPhrase(r, lang);
      expect(s).not.toMatch(/alertsP\.|\{\w+\}|undefined|\?/);
      expect(autoName(r, lang)).not.toMatch(/alertsP\.|\{\w+\}|undefined/);
    }
  });
  it('iki katalogda aynı anahtarlar', () => {
    const keys = (c: Record<string, string>) => Object.keys(c).filter(k => /^alertsP\.[xw]\./.test(k) && !k.endsWith('_one')).sort();
    expect(keys(TR)).toEqual(keys(EN));
  });
  it('durum metni: öğreniliyor uyarı değil, okunamadı uyarıdır; tanınmayan kod okunamadı', () => {
    expect(conditionStatusText({ code: 'learning', days: 2 }, 'tr')).toEqual({ text: 'Normali öğreniliyor (2/3 gün); bu sürede çalmaz.', warn: false });
    expect(conditionStatusText({ code: 'yeni' }, 'tr')).toEqual({ text: TR['alertsP.x.status.unread'], warn: true });
    expect(conditionStatusText(undefined, 'tr').text).toBe('');
    for (const c of CONDITION_CODES) expect(TR[`alertsP.x.status.${c}`], c).toBeTruthy();
  });
});

describe('7 günlük önizleme', () => {
  const H = 3600e9;
  const week = (p: Partial<RuleWeekPreview> = {}): RuleWeekPreview => ({
    code: 'ok', from: 0, to: 168 * H, stepSec: 300, approx: false, opened: 0, openNow: false, points: 2016, measured: 2016, unread: 0, few: 0, learning: 0, quiet: 0,
    groups: 1, events: [], series: [], ...p,
  });
  it('sayı ve hiç', () => {
    expect(weekHeadline(week({ opened: 3 }), 'fixed', 'tr')).toBe('Bu kural son 7 günde 3 kez çalardı');
    expect(weekHeadline(week({ opened: 1 }), 'fixed', 'en')).toBe('This rule would have fired once in the last 7 days');
    expect(weekHeadline(week(), 'fixed', 'tr')).toBe('Bu kural son 7 günde hiç çalmazdı');
    expect(weekNotes(week(), 'fixed', 'tr')).toEqual([]);
  });
  // Kural: okunamayan / ölçülmeyen süre varsa "hiç çalmazdı" ASLA denmez.
  it.each<[string, Partial<RuleWeekPreview>]>([
    ['okunamadı', { unread: 12, measured: 2004 }], ['ölçüm yok', { measured: 2000 }], ['öğreniliyor', { learning: 10 }],
    ...['no_data', 'learning', 'needs_service', 'too_many_series', 'too_many_groups', 'unread', 'no_source', 'sampling', 'too_expensive', 'yeni'].map((code): [string, Partial<RuleWeekPreview>] => [code, { code }]),
  ])('%s: "hiç çalmazdı" denmez, nedeni yazılır', (_n, p) => {
    for (const lang of ['tr', 'en'] as const) {
      const s = [weekHeadline(week(p), 'fixed', lang), ...weekNotes(week(p), 'fixed', lang)];
      expect(s.join(' ')).not.toMatch(/hiç çalmazdı|would not have fired in the last 7 days$|alertsP\.|\{\w+\}/);
      expect(s.join('').length).toBeGreaterThan(20);
    }
  });
  it('kısa pencere ve kaba adım söylenir', () => {
    const p = week({ to: 6 * H, approx: true });
    expect(weekHeadline(p, 'fixed', 'tr')).toContain('son 6 saatte');
    expect(weekNotes(p, 'fixed', 'tr')).toEqual(['Yalnız son 6 saatte ölçülebildi.', 'Yaklaşık: 5 dk aralıklarla bakıldı.']);
  });
  it('veri kesildi kuralında boş süre kuralın kendisidir, eksik sayılmaz', () => {
    expect(weekHeadline(week({ measured: 1000 }), 'no_data', 'tr')).toContain('hiç çalmazdı');
  });
  it('grafik: boşluk NaN, sınır çizgisi ayrı, kısa olay en az bir adım', () => {
    const c = weekChart(week({ series: [{ name: '', points: [{ t: 1, v: 1, limit: 3 }, { t: 2, v: null }] }] }), 'hata oranı', 'sınır');
    expect(c.series[0]).toEqual({ groupKey: ['hata oranı'], points: [{ time: 1, value: 1 }, { time: 2, value: NaN }] });
    expect(c.limit[0].points.map(x => x.value)).toEqual([3, NaN]);
    expect(weekRegions(week({ events: [{ from: 0, to: 0, open: false, peak: 1 }] }))[0]).toMatchObject({ fromSec: 0, toSec: 300 });
  });
  it('olayın trace bağlantısı; metrik ve Kafka kuralında yok', () => {
    const e = { from: 100 * H, to: 101 * H, open: false, peak: 1 };
    const q = new URL(weekEventHref(RULES['normal, endpoint'], e), 'http://x').searchParams;
    expect(q.get('service')).toBe('checkout');
    expect(q.get('filters')).toContain('http.route');
    expect(weekEventHref(RULES.log, e)).toMatch(/^\/logs/);
    expect(weekEventHref(RULES.metrik, e)).toBe('');
    expect(weekEventHref(RULES.kafka, e)).toBe('');
  });
  it('ne zaman sorulur', () => {
    expect(weekAskable(newRuleDraft)).toBe(false); // bütün servisler
    expect(weekAskable(svc())).toBe(true);
    expect(weekAskable(RULES.watcher)).toBe(false);
    expect(weekNeedsClick(RULES.log)).toBe(true);
    expect(isConditionRule(RULES['normal, servis'])).toBe(true);
  });
});
