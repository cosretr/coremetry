// Başarısız kontrolün nedeni ve monitör bağlantısı, kayıtlı açıklamadan.
import { describe, expect, it } from 'vitest';
import type { Problem } from '@/lib/types';
import { plainProblem } from '@/lib/problemPlain';
import { monitorCheck } from './monitorProblem';
import { problemPlainInput, topCause } from './problemTopText';

const prob = (description: string, ruleId = 'monitor:m-1'): Problem => ({
  id: 'p1', ruleId, ruleName: 'Monitor: Kart portu', severity: 'critical', service: 'Kart portu',
  metric: 'uptime', value: 0, threshold: 1, status: 'open', startedAt: 1e18, description,
} as Problem);
const cause = (p: Problem, lang: 'tr' | 'en') => topCause(p, plainProblem(problemPlainInput(p, null), lang), lang).before;
const TCP = 'Synthetic tcp monitor "Kart portu" is DOWN. Reason: dial tcp 127.0.0.1:39999: connect: connection refused\nTarget: 127.0.0.1:39999';

describe('monitorCheck', () => {
  it('neden ve adres "Olası neden"de', () => {
    expect(cause(prob(TCP), 'tr')).toBe('Kontrol başarısız: bağlantı reddedildi (127.0.0.1:39999).');
    expect(cause(prob(TCP), 'en')).toBe('The check failed: connection refused (127.0.0.1:39999).');
  });
  it.each([
    ['Synthetic http monitor "a" is DOWN. Reason: expected 200 got 503\nURL: http://a.test/h', '200 beklenirken 503 yanıtı geldi', 'http://a.test/h'],
    ['Synthetic http monitor "a" is DOWN. Reason: Get "http://a.test/": context deadline exceeded\nURL: http://a.test/', 'süresi içinde yanıt gelmedi', 'http://a.test/'],
    ['Synthetic keyword monitor "a" is DOWN. Reason: keyword "OK" not found in response body\nURL: http://a.test/', 'yanıtta "OK" bulunamadı', 'http://a.test/'],
    ['Synthetic keyword monitor "a" is DOWN. Reason: keyword "timeout" not found in response body\nURL: http://a.test/', 'yanıtta "timeout" bulunamadı', 'http://a.test/'],
    ['Synthetic http monitor "a" is DOWN. Reason: Get "http://a.test/timeout": EOF\nURL: http://a.test/timeout', 'Get "http://a.test/timeout": EOF', ''],
    ['Synthetic heartbeat monitor "a" is DOWN. Reason: no heartbeat for 6m0s (grace 5m0s)', 'beklenen sinyal gelmedi', ''],
    ['Synthetic tcp monitor "a" is DOWN. Reason: bad target: x', 'bad target: x', ''],
  ])('%s', (d, reason, target) => { expect(monitorCheck(prob(d), 'tr')).toMatchObject({ reason, target }); });
  it('neden kayıtlı değilse bugünkü cümle; bağlantı yine var', () => {
    const p = prob('Synthetic tcp monitor "a" is DOWN.\nTarget: a:1');
    expect(cause(p, 'tr')).toBe('Nedeni henüz belli değil.');
    expect(monitorCheck(p, 'tr')?.href).toBe('/monitors?monitor=m-1');
  });
  it('başka Problem: null', () => { expect(monitorCheck(prob(TCP, 'rule-1'), 'tr')).toBeNull(); });
});
