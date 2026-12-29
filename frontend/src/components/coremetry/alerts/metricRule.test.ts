import { describe, it, expect } from 'vitest';
import type { AlertRule } from '@/lib/types';
import { TR } from '@/lib/i18n.tr';
import { EN } from '@/lib/i18n.en';
import {
  copyRuleDraft, cooldownOptions, defaultAggFor, forOptions, metricRuleDetails, metricRuleIssues, metricRulePreviewBody,
  metricRuleSentence, metricRuleService, metricRuleStatusText, metricRuleToSave, previewChartSeries, toBuiltInDraft,
  toMetricRuleDraft, windowOptions,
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
  it('geri dönüş hedefi kaldırır', () => {
    const d = toBuiltInDraft(rule);
    expect(d.target).toBeUndefined();
    expect(d).toMatchObject({ metric: 'error_rate', threshold: 5, name: 'Kuyruk' });
  });
  it('kayıtlı kural kaydedilirken değişmez', () => expect(metricRuleToSave(rule)).toEqual(rule));
  it('ad boşsa otomatik, metrik adı kırpılır', () => {
    const s = metricRuleToSave({ ...rule, name: ' ', threshold: -2, target: { ...rule.target!, metricName: ' queue_depth ' } });
    expect(s.name).toBe('queue_depth > -2');
    expect(s.target?.metricName).toBe('queue_depth');
  });
  it('önizleme gövdesi ada bağlı değil', () => {
    expect(metricRulePreviewBody({ ...rule, name: 'x' })).toEqual(metricRulePreviewBody(rule));
    expect(metricRulePreviewBody(rule)).toMatchObject({ metric: 'vm_metric', threshold: 1500.5, windowSec: 300, target: rule.target });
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
    expect(metricRuleDetails({ ...rule, target: { ...rule.target!, noData: 'resolve' } }, 'tr')).toContain('veri yoksa kapanır');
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
  it('servis hücresi ve grafik dizisi', () => {
    expect(metricRuleService({ target: { kind: 'vm_metric', metricFilters: [{ key: 'service_name', op: '=', value: 'checkout' }] } })).toBe('checkout');
    expect(metricRuleService(rule)).toBe('');
    const s = { service: '', opened: 1, openNow: false, openSec: 60, min: 1, max: 2, last: 1 };
    expect(previewChartSeries({
      code: 'ok', warnings: [], query: '', from: 0, to: 0, stepSec: 60, opened: 1, openNow: 0, maxOpen: 1, seriesLimit: 50, dayLimit: 200,
      series: [{ ...s, group: [{ key: 'host', value: 'h1' }], points: [[60, 1], [120, 2]] }, { ...s, group: [] }],
    }, 'queue_depth')).toEqual([{ groupKey: ['h1'], points: [{ time: 60e9, value: 1 }, { time: 120e9, value: 2 }] }]);
  });
});
