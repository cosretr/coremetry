import { describe, expect, it } from 'vitest';
import type { AlertRule, FilterExpr } from '@/lib/types';
import { decodeFilters } from '@/lib/urlState';
import { emptyDraft } from '@/pages/alerts/constants';
import { ALERT_WHATS, toWhat, whatOf } from './alertWhat';
import {
  filterFits, needsWeight, seedToDraft, toTraceRuleDraft, traceRuleAutoName, traceRuleIssues, traceRulePreviewBody, traceRuleSeed,
  traceRuleSentence, traceRuleStatusText, traceRuleTracesHref, withTraceMetric,
} from './traceRule';

const f = (k: string, op: string, ...v: string[]) => ({ k, op, v }) as FilterExpr;
const draft = () => toTraceRuleDraft(emptyDraft, 'checkout');

describe('ölçü ve örnekleme', () => {
  it('yalnız başarılı istekleri de sayan ölçü ağırlık ister', () => {
    expect(['trace_error_count', 'trace_error_rate', 'trace_count', 'trace_p95_ms'].map(m => needsWeight(m, false))).toEqual([false, true, true, true]);
    expect(needsWeight('trace_count', true)).toBe(false);
  });
  it('ağırlık yoksa o ölçü eksik sayılır; bilinmiyorsa engellenmez', () => {
    const d = withTraceMetric(draft(), 'trace_error_rate');
    expect(traceRuleIssues(d, false)).toEqual(['metric']);
    expect(traceRuleIssues(d, true)).toEqual([]);
    expect(traceRuleIssues(d, undefined)).toEqual([]);
    expect(traceRuleIssues(draft(), false)).toEqual([]);
  });
  it('ölçü değişince anlamsız alan düşer, eşik ve en az istek o ölçünün olur', () => {
    const d = withTraceMetric(draft(), 'trace_count');
    d.target = { ...d.target!, onlyErrors: true, minDurationMs: 500 };
    expect(withTraceMetric(d, 'trace_error_rate')).toMatchObject({ threshold: 5, minSamples: 20, target: { minDurationMs: 500 } });
    expect(withTraceMetric(d, 'trace_error_rate').target).not.toHaveProperty('onlyErrors');
    expect(withTraceMetric(d, 'trace_p95_ms').target).not.toHaveProperty('minDurationMs');
    expect(withTraceMetric(withTraceMetric(d, 'trace_p95_ms'), 'trace_count').minSamples).toBe(0);
  });
});

describe('doğrulama', () => {
  it('servis, eşik, süzgeç', () => {
    expect(traceRuleIssues(toTraceRuleDraft(emptyDraft, ''), true)).toEqual(['service']);
    expect(traceRuleIssues({ ...draft(), threshold: 0 }, true)).toEqual([]);
    expect(traceRuleIssues({ ...draft(), threshold: 0, comparator: '>=' }, true)).toEqual(['threshold']);
    expect(traceRuleIssues({ ...withTraceMetric(draft(), 'trace_error_rate'), threshold: 101 }, true)).toEqual(['threshold']);
    const d = draft();
    d.target = { ...d.target!, traceFilters: Array.from({ length: 6 }, (_, i) => f('http.route', '=', `/r${i}`)) };
    expect(traceRuleIssues(d, true)).toEqual(['filters']);
  });
  it.each([
    [f('http.route', '!=', '/h'), true],
    [f('tenant', '=', 'a'), true],
    [f('tenant', '!=', 'a'), false],
    [f('db.system', '=', 'oracle'), true],
    [f('db.system', 'NOT EXISTS'), false],
    [f('resource.team', '!=', 'a'), true],
    [f('tenant', 'NOT HAS', 'a'), false],
    [f('status_code', '=', 'error'), false],
    [f('span.kind', '=', 'client'), false],
    [f('span.id', '=', 'x'), false],
    [f('tenant', 'EXISTS'), true],
    [f('tenant', 'IN'), false],
  ])('süzgeç %o → %s', (x, want) => expect(filterFits(x)).toBe(want));
});

describe('ekrandaki aramadan taslak', () => {
  it('servis, operasyon, hata, süre, ortam ve cluster taşınır', () => {
    const s = traceRuleSeed({
      env: 'prod', cluster: 'c1',
      filters: [f('service.name', '=', 'checkout'), f('name', '=', 'POST /pay'), f('status_code', '=', 'error'), f('duration_ms', '>=', '800'), f('tenant', '=', 'a'), f('kind', 'IN', 'server', 'consumer')],
    }, 'tr');
    expect(s).toEqual({
      metric: 'trace_error_count', skipped: [],
      target: { kind: 'trace_query', service: 'checkout', operation: 'POST /pay', traceFilters: [f('tenant', '=', 'a')], env: 'prod', cluster: 'c1', minDurationMs: 800 },
    });
    expect(traceRuleIssues(seedToDraft(emptyDraft, s), false)).toEqual([]);
  });
  it('hata istenmeyen dar arama istek sayar', () => {
    expect(traceRuleSeed({ service: 'a', minMs: '3000' }, 'tr').metric).toBe('trace_count');
    expect(traceRuleSeed({ service: 'a', filters: [f('http.status_code', '=', '404')] }, 'tr').metric).toBe('trace_count');
    expect(traceRuleSeed({ service: 'a' }, 'tr').metric).toBe('trace_error_count');
  });
  it('taşınamayan hiçbir süzgeç sessizce düşmez', () => {
    const s = traceRuleSeed({
      service: 'a', services: ['a', 'b'], search: ' pay ', maxMs: '2000', rootOnly: true, advanced: 'VE / VEYA grubu',
      filters: [f('tenant', '!=', 'x'), f('kind', '=', 'client'), f('duration_ms', '<=', '9'), f('status_code', '!=', 'error'), f('service.name', '=', 'z'),
        ...['1', '2', '3', '4', '5', '6'].map(v => f('http.route', '=', v))],
    }, 'tr');
    expect(s.target.traceFilters).toHaveLength(5);
    expect(s.skipped).toHaveLength(11);
    expect(s.skipped.join(' | ')).toContain('arama metni: pay');
    expect(s.skipped.join(' | ')).toContain('b servisinden de geçsin');
    expect(s.skipped.at(-1)).toBe('VE / VEYA grubu');
  });
  it('tek istenen servis kuralın servisi olur', () => {
    expect(traceRuleSeed({ services: ['b'] }, 'tr')).toMatchObject({ skipped: [], target: { service: 'b' } });
  });
});

describe('metinler', () => {
  it('ad, cümle, durum', () => {
    const d = withTraceMetric(draft(), 'trace_error_rate');
    d.target = { ...d.target!, operation: 'POST /pay', env: 'prod' };
    expect(traceRuleAutoName(d, 'tr')).toBe('checkout · POST /pay: hata oranı > %5');
    expect(traceRuleSentence(d, 'tr')).toBe('5 dk içinde hata oranı %5 üstünde · 2 dk sürerse · en az 20 istek · POST /pay · ortam prod');
    expect(['ok', 'no_match', 'few_samples', undefined].map(c => traceRuleStatusText(c, 'tr'))).toEqual(['', '', '', '']);
    expect(traceRuleStatusText('yeni_kod', 'tr')).toBe(traceRuleStatusText('error', 'tr'));
  });
  it('ad yazmak önizlemeyi değiştirmez', () => {
    expect(traceRulePreviewBody({ ...draft(), name: 'x', severity: 'critical' })).toEqual(traceRulePreviewBody(draft()));
  });
});

describe('kuraldan /traces', () => {
  it('aynı süzgeç: giriş kaydı, operasyon, hata, süre, öznitelik; ortamsız kural bütün ortamlar', () => {
    const d = draft();
    d.target = { ...d.target!, operation: 'POST /pay', minDurationMs: 800, cluster: 'c1', traceFilters: [f('tenant', '=', 'a')] };
    const q = new URL(traceRuleTracesHref(d as AlertRule, { fromNs: 1e18, toNs: 1.0001e18 }), 'http://x').searchParams;
    expect(q.get('service')).toBe('checkout');
    expect(q.get('cluster')).toBe('c1');
    expect(q.get('env')).toBe('');
    expect(q.get('rootOnly')).toBe('false');
    expect(decodeFilters(q.get('filters'))).toEqual([
      f('kind', 'IN', 'server', 'consumer'), f('name', '=', 'POST /pay'), f('status_code', '=', 'error'), f('duration_ms', '>=', '800'), f('tenant', '=', 'a'),
    ]);
  });
});

describe('neye alarm kurulsun', () => {
  it('her tür kendine çevrilir; ad, önem, bildirim, runbook ve servis kalır', () => {
    const base = { ...emptyDraft, name: 'n', severity: 'critical', service: 'checkout', runbookUrl: 'https://r', notify: { teams: ['t'] } } as Partial<AlertRule>;
    for (const w of ALERT_WHATS) {
      const d = toWhat(w === 'service' ? toWhat(base, 'trace') : base, w);
      expect(whatOf(d)).toBe(w);
      expect(d).toMatchObject({ name: 'n', severity: 'critical', runbookUrl: 'https://r', notify: { teams: ['t'] } });
    }
    expect(toWhat(base, 'trace').target?.service).toBe('checkout');
    expect(toWhat(toWhat(base, 'endpoint'), 'service').service).toBe('checkout');
  });
  it('yerleşik, log, watcher ve Kafka kuralında tür seçilmez', () => {
    expect([{ builtIn: true }, { metric: 'log_query' }, { metric: 'watcher' }, { target: { kind: 'kafka_client' as const } }].map(whatOf)).toEqual([null, null, null, null]);
    expect(whatOf({ target: { kind: 'db_statement', stmtHash: '1' } })).toBe('sql');
  });
});
