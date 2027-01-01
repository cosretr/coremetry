// Problem detayının üst kart cümleleri: bilinmeyen yazılmaz, ekler doğru, ham kimlik görünmez.
import { describe, expect, it } from 'vitest';
import type { Problem, ProblemStandard } from '@/lib/types';
import { plainProblem } from '@/lib/problemPlain';
import { problemPlainInput, topCause, topEffect, topTodo, topWhen } from './problemTopText';

const at = (h: number, m: number) => new Date(2027, 0, 1, h, m).getTime() * 1e6;
const START = at(12, 6), NOW = at(12, 33);
const prob = (o: Partial<Problem> = {}): Problem => ({
  id: 'p1', ruleId: 'pm:service', ruleName: "payment-api servisinde hata oranı %0,3'ten %23'e çıktı", severity: 'critical', service: 'payment-api',
  metric: 'error_rate', value: 23, threshold: 0.3, status: 'open', startedAt: START, description: '', ...o,
} as Problem);
const std = (o: object) => ({ since: { startedAt: START }, impact: { known: false, primary: { text: '' } }, ...o }) as unknown as ProblemStandard;


describe('topWhen', () => {
  it.each([
    [prob(), 'tr', "12:06'da başladı, 27 dakikadır sürüyor."],
    [prob(), 'en', 'Started 12:06, ongoing for 27 minutes.'],
    [prob({ startedAt: at(10, 30) }), 'tr', "10:30'da başladı, 2 saattir sürüyor."],
    [prob({ status: 'resolved', resolvedAt: at(12, 18) }), 'tr', "12:06'da başladı, 12 dakika sürdü."],
  ] as const)('%#', (p, lang, want) => { expect(topWhen(p, null, lang, NOW)).toBe(want); });
});

describe('topEffect', () => {
  it.each([
    ['ölçülmedi → satır yok', prob(), null, null, 'tr', ''],
    ['dakikada başarısız', prob(), std({ impact: { failedPerMin: 140, primary: {}, known: true } }), null, 'tr', 'Dakikada 140 istek başarısız oluyor.'],
    ['motor başlığındaki servis sayısı', prob({ ruleName: "payment-api servisinde hata oranı %0,3'ten %23'e çıktı, 15 servis etkileniyor" }), null, { failedPerSec: 66 }, 'tr',
      'En kötü anda saniyede 66 istek başarısız oldu. 15 servis etkileniyor.'],
    ['trafik sıçraması yalnız ölçüldüyse', prob({ status: 'resolved', resolvedAt: NOW }), std({ impact: { failedPerMin: 1, primary: {}, known: true } }), { jump: 3.9 }, 'tr',
      'Dakikada 1 istek başarısız oldu. Aynı anda istek sayısı yaklaşık 4 katına çıktı.'],
    ['EN tekil', prob(), std({ impact: { failedPerMin: 1, primary: {}, known: true } }), null, 'en', '1 request per minute is failing.'],
  ] as const)('%s', (_n, p, s, facts, lang, want) => { expect(topEffect(p, s, facts, null, lang)).toBe(want); });
});

describe('topCause ve topTodo', () => {
  it('kök neden okunamadıysa "belli değil" denmez', () => {
    const q = { id: 'x', ruleId: 'rule-1', ruleName: 'Hata oranı', service: 'orders', metric: 'error_rate', value: 9, threshold: 5, status: 'open', startedAt: 1, description: '', rootCauseUnread: true } as never;
    expect(topCause(q, plainProblem(problemPlainInput(q, null), 'tr'), 'tr').before).toContain('okunamadı');
  });
  const run = (p: Problem, s: ProblemStandard | null = null) => {
    const c = topCause(p, plainProblem(problemPlainInput(p, s), 'tr'), 'tr');
    return { c, text: c.before + c.label + c.after, todo: topTodo(p, 'tr') };
  };
  it('yeni sürüm', () => {
    const r = run(prob({ recentDeploy: { version: '4.19.0', timeUnixNs: at(12, 0), ageSeconds: 360 } }));
    expect(r.text).toBe('4.19.0 sürümünden 6 dakika sonra başladı.');
    expect(r.todo).toBe('4.19.0 sürümünde neyin değiştiğine bak.');
  });
  it('motorun kök adayı', () => {
    const r = run(prob({ description: 'Kök neden: auth-api: ilk bozulan' }));
    expect(r.text).toContain('auth-api');
    expect(r.todo).toBe('Önce auth-api tarafına bak.');
  });
  it('kurulum adayı: ham kimlik metinde yok, listesine bağlantı var', () => {
    const id = 'rollout:c-1/shop/payment-api@rs-77';
    const r = run(prob({ ruleId: 'rule-1', rootCause: { topSuspect: id, confidence: 0.8 } as Problem['rootCause'] }));
    expect(r.text).toBe('payment-api iş yükündeki yeni kurulum kaynaklı olabilir.');
    expect(r.c.rollout).toEqual({ href: '/rollouts?cluster=c-1&namespace=shop&workload=payment-api', id });
    expect(r.c.confidence).toBe('%80 güven');
    expect(r.todo).toBe('Bu kurulumda neyin değiştiğine bak.');
  });
  it('bilinmiyorsa söyler, öneri uydurmaz', () => {
    expect(run(prob())).toMatchObject({ text: 'Nedeni henüz belli değil.', todo: '' });
    expect(run(prob({ status: 'resolved', resolvedAt: NOW }))).toMatchObject({ text: 'Nedeni bilinmiyor.', todo: '' });
  });
  it('zayıf hipotez neden diye yazılmaz', () => {
    expect(run(prob({ ruleId: 'rule-1', rootCause: { topSuspect: 'auth-api', confidence: 0.2 } as Problem['rootCause'] })).text).toBe('Nedeni henüz belli değil.');
  });
});
