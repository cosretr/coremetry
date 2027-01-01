import { describe, it, expect } from 'vitest';
import type { AlertRule } from '@/lib/types';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import {
  copyRuleDraft, cooldownOptions, defaultAggFor, forOptions, metricRuleIssues,
  metricRuleSentence, metricRuleService, metricRuleStatusText, toMetricRuleDraft, windowOptions,
} from './metricRule';
import { emptyDraft } from '@/pages/alerts/constants';

const rule: AlertRule = {
  id: 'r1', name: 'Kuyruk', service: '', metric: 'vm_metric', comparator: '>', threshold: 1500.5, windowSec: 300,
  severity: 'warning', enabled: true, builtIn: false, createdAt: 9, forSec: 300, minSamples: 0, cooldownSec: 900,
  target: {
    kind: 'vm_metric', metricName: 'queue_depth', aggregation: 'avg', noData: 'keep', groupBy: ['host'],
    metricFilters: [{ key: 'env', op: '=', value: 'prod' }],
  },
};

describe('taslak dönüşümü', () => {
  it('hazır kuraldan geçiş: varsayılanlar dolu, eşik boş, servis süzgece taşınır', () => {
    const d = toMetricRuleDraft({ ...emptyDraft, name: 'n', service: 'checkout', minSamples: 50, notify: { teams: ['a'] } });
    expect(d).toMatchObject({ name: 'n', metric: 'vm_metric', service: '', minSamples: 0, windowSec: 300, forSec: 300, cooldownSec: 900, notify: { teams: ['a'] } });
    expect(d.threshold).toBeUndefined();
    expect(d.target).toEqual({
      kind: 'vm_metric', metricName: '', aggregation: 'avg', groupBy: [], noData: 'keep',
      metricFilters: [{ key: 'service.name', op: '=', value: 'checkout' }],
    });
  });
  it('kopya kimlik taşımaz', () => {
    const c = copyRuleDraft(rule, 'tr');
    expect(c).not.toHaveProperty('id');
    expect(c).not.toHaveProperty('createdAt');
    expect(c.name).toBe('Kuyruk (kopya)');
    expect(c.target).toEqual(rule.target);
  });
});

describe('doğrulama ve seçenekler', () => {
  it('eksikler', () => {
    expect(metricRuleIssues(toMetricRuleDraft(emptyDraft))).toEqual(['metric', 'threshold']);
    expect(metricRuleIssues({ ...rule, threshold: 0 })).toEqual([]);
    const b = { ...rule.target!, metricName: 'lat_bucket' };
    expect(metricRuleIssues({ ...rule, target: b })).toEqual([]);
    expect(metricRuleIssues({ ...rule, target: { ...b, metricFilters: [{ key: 'le', op: '!=', value: '1' }] } })).toEqual(['bucket']);
  });
  it('listede olmayan kayıtlı süre seçeneklerde durur', () => {
    expect(windowOptions(420)).toContain(420);
    expect(forOptions(45)).toContain(45);
    expect(cooldownOptions(7200)).toContain(7200);
    expect(windowOptions(300).filter(v => v === 300)).toHaveLength(1);
  });
  it('birikimli metrikte rate', () => {
    expect(defaultAggFor({ name: 'jobs', type: 'sum' })).toBe('rate');
    expect(defaultAggFor({ name: 'jobs_total', type: '' })).toBe('rate');
    expect(defaultAggFor({ name: 'queue_depth', type: 'gauge' })).toBe('avg');
  });
});

describe('metin', () => {
  it('cümle TR / EN', () => {
    expect(metricRuleSentence(rule, 'tr')).toBe('queue_depth: 5 dk ortalaması 1.500,5 üstünde · 5 dk sürerse · her host için ayrı · env = prod');
    expect(metricRuleSentence(rule, 'en')).toBe('queue_depth: 5 min average above 1,500.5 · for 5 min · separately per host · env = prod');
    expect(metricRuleSentence({ ...rule, comparator: '<=', forSec: 0, target: { ...rule.target!, aggregation: 'rate', groupBy: [], metricFilters: [] } }, 'en'))
      .toBe('queue_depth: per-second rate (5 min) at or below 1,500.5');
  });
  it('durum metni: ok boş, tanınmayan kod genel hata', () => {
    expect(metricRuleStatusText('ok', 'tr')).toBe('');
    expect(metricRuleStatusText('no_data', 'tr')).toBe('Veri gelmiyor');
    expect(metricRuleStatusText('yeni_kod', 'en')).toBe('Not evaluated: the query failed');
  });
  it('iki katalogda aynı anahtarlar ve yer tutucular', () => {
    const keys = (c: Record<string, string>) => Object.keys(c).filter(k => k.startsWith('alertsP.m.')).sort();
    const vars = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort();
    expect(keys(TR)).toEqual(keys(EN));
    for (const k of keys(TR)) expect(vars(TR[k]), k).toEqual(vars(EN[k]));
  });
  it('servis hücresi', () => {
    expect(metricRuleService({ target: { kind: 'vm_metric', metricFilters: [{ key: 'service_name', op: '=', value: 'checkout' }] } })).toBe('checkout');
    expect(metricRuleService(rule)).toBe('');
  });
});
