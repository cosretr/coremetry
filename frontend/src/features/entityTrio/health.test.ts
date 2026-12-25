import { describe, it, expect } from 'vitest';
import type { Problem } from '@/lib/types';
import { healthFromProblems } from './health';
import { epId, podId } from './model';

const P = (p: Partial<Problem>): Problem => ({
  id: 'x', ruleId: 'r', ruleName: 'rule', severity: 'critical', service: 'svc-a', metric: 'm', value: 1, threshold: 0,
  status: 'open', description: '', startedAt: 1, ...p,
} as Problem);

describe('sağlık noktası yalnız açık Problem\'den', () => {
  it('servis: öznesi bu servis olan açık Problem', () => {
    expect(healthFromProblems([P({})], 'service', 'svc-a').state).toBe('open');
    expect(healthFromProblems([P({ status: 'resolved' })], 'service', 'svc-a').state).toBe('none');
    expect(healthFromProblems([P({ kind: 'db', service: 'svc-a' })], 'service', 'svc-a').state).toBe('none');
    expect(healthFromProblems([P({ service: 'svc-b' })], 'service', 'svc-a').state).toBe('none');
    expect(healthFromProblems([], 'service', 'svc-a').state).toBe('none');
  });
  it('pod: Problem.pod eşleşmesi açık; yoksa servisteki Problem devralınır', () => {
    const pod = podId({ cluster: 'c', namespace: 'n', pod: 'p-1' });
    expect(healthFromProblems([P({ pod: 'p-1' })], 'pod', pod, ['svc-a']).state).toBe('open');
    expect(healthFromProblems([P({})], 'pod', pod, ['svc-a']).state).toBe('inherited');
    expect(healthFromProblems([P({ pod: 'p-2', service: 'svc-z' })], 'pod', pod, ['svc-a']).state).toBe('none');
    // aynı adlı pod başka namespace'te, başka servis
    expect(healthFromProblems([P({ pod: 'p-1', service: 'svc-z' })], 'pod', pod, ['svc-a']).state).toBe('none');
  });
  it('endpoint: bağlayan alan yok → servisteki açık Problem "inherited"', () => {
    const ep = epId({ service: 'svc-a', method: 'GET', path: '/x' });
    expect(healthFromProblems([P({})], 'endpoint', ep).state).toBe('inherited');
    expect(healthFromProblems([P({ service: 'svc-b' })], 'endpoint', ep).state).toBe('none');
  });
  it('okunamadı → unknown (nokta "durum okunamadı" der, yeşil değil)', () => {
    expect(healthFromProblems(null, 'service', 'svc-a').state).toBe('unknown');
  });
});
