import { describe, expect, it } from 'vitest';
import { problemDescription } from './metricRuleProblem';

// Aynı cümle: internal/evaluator/vm_rule_test.go TestDescribeVMRule.
const TR = 'Kuyruk · service.name=orders · pod=p1 — queue_depth (en yüksek) 11, eşik > 10, 300 sn pencere · süzgeç: env=prod zone!=b';
const EN = 'Kuyruk · service.name=orders · pod=p1 — queue_depth (maximum) 11, threshold > 10, 300 s window · filter: env=prod zone!=b';
const p = (description: string, id = 'vmrule:a:b:c:d') => ({ id, description });

describe('problemDescription', () => {
  it('İngilizce arayüzde cümle ve ekler İngilizce, Türkçede sunucu metni', () => {
    expect(problemDescription(p(TR), 'tr')).toBe(TR);
    expect(problemDescription(p(TR), 'en')).toBe(EN);
    expect(problemDescription(p(`${TR} · şu an veri gelmiyor`), 'en')).toBe(`${EN} · no data right now`);
    expect(problemDescription(p(`${TR} · cluster'dan metrik gelmiyor`), 'en')).toBe(`${EN} · no metrics from the cluster`);
    expect(problemDescription(p(`${TR} · 1 saattir ölçüm gelmiyor (pod kaldırılmış olabilir)`), 'en'))
      .toBe(`${EN} · no measurement for 1 hour (the pod may have been removed)`);
    expect(problemDescription(p(`${TR} · şu an veri gelmiyor · kural tanımı değişti, bu grup artık ölçülmüyor`), 'en'))
      .toBe(`${EN} · no data right now · the rule definition changed, this group is no longer measured`);
  });
  it('her toplama çevrilir', () => {
    for (const [tr, en] of [['ortalama', 'average'], ['toplam', 'sum'], ['en düşük', 'minimum'], ['saniyelik artış', 'per-second rate']]) {
      expect(problemDescription(p(`A — queue_depth (${tr}) 1, eşik < 2, 120 sn pencere`), 'en')).toBe(`A — queue_depth (${en}) 1, threshold < 2, 120 s window`);
    }
  });
  it('başka kuralın ve tanınmayan metin aynen kalır', () => {
    expect(problemDescription(p(TR, 'abc123'), 'en')).toBe(TR);
    expect(problemDescription(p('serbest metin'), 'en')).toBe('serbest metin');
  });
});
