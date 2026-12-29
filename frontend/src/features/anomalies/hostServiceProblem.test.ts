import { describe, it, expect } from 'vitest';
import { hostServiceProblem } from './hostServiceProblem';
import { hostProblemRule } from '@/pages/host/hostAttentionText';

const one = { id: 'host-service:app-01:Orders Svc', ruleId: 'host-service', value: 1,
  description: 'Orders (Orders Svc) çalışmıyor: beklenmedik biçimde kapandı (Windows hata kodu 1067) · sunucu app-01' };
const many = { id: 'host-service:*:BackupSvc', ruleId: 'host-service', value: 12,
  description: 'Backup (BackupSvc) 12 sunucuda hatayla durdu · app-03, app-04 ve 10 sunucu daha' };

describe('hostServiceProblem', () => {
  it('tek sunucu: neden cümlede, bağlantı sunucunun sayfası', () => {
    const v = hostServiceProblem(one, 'tr');
    expect(v).toMatchObject({ host: 'app-01', name: 'Orders Svc', who: null, href: '/entity?id=host%3Aapp-01' });
    expect(v?.what).toContain('app-01 sunucusunda Orders Svc servisi çalışmıyor');
    expect(v?.what).toContain('1067');
    expect(hostServiceProblem(one, 'en')?.what).toBe('On server app-01, service Orders Svc is not running. Reason: Ended unexpectedly (1067).');
  });
  it('sunucu açıldığından beri başlamayan servis', () => {
    const description = 'Orders (Orders Svc) çalışmıyor: sunucu açıldığından beri başlamadı · sunucu app-01';
    expect(hostServiceProblem({ ...one, description }, 'en')?.what).toBe('On server app-01, service Orders Svc is not running. Reason: Has not started since the server came up.');
    expect(hostServiceProblem({ ...one, description }, 'tr')?.what).toContain('Neden: Sunucu açıldığından beri başlamadı.');
  });
  it('kod okunamazsa neden uydurulmaz', () => {
    expect(hostServiceProblem({ ...one, description: '' }, 'en')?.what).toBe('On server app-01, service Orders Svc stopped with an error.');
  });
  it('çok sunucu: adlar iki dilde, bağlantı liste', () => {
    expect(hostServiceProblem(many, 'tr')).toMatchObject({ host: '', href: '/hosts', who: 'app-03, app-04 ve 10 sunucu daha.' });
    expect(hostServiceProblem(many, 'en')).toMatchObject({ who: 'app-03, app-04 and 10 more servers.' });
    expect(hostServiceProblem({ ...many, description: 'x · app-03, app-04' }, 'en')?.who).toBe('app-03, app-04.');
  });
  it('başka kuralın Problem\'i değişmez', () => {
    expect(hostServiceProblem({ id: 'host-disk:app-01:C', ruleId: 'host-disk', value: 90, description: '' })).toBeNull();
  });
  it('host sayfasında kural adı arayüz dilinde', () => {
    const p = { id: one.id, rule: 'Windows servisi hatayla durdu' };
    expect(hostProblemRule(p, 'tr')).toBe(p.rule);
    expect(hostProblemRule(p, 'en')).toBe('Windows service stopped with an error');
    expect(hostProblemRule({ id: 'x', rule: 'Kural' }, 'en')).toBe('Kural');
    const pool = { id: 'iis-pool:web-01:Demo Web', rule: 'IIS uygulama havuzu durdu' };
    expect(hostProblemRule(pool, 'tr')).toBe(pool.rule);
    expect(hostProblemRule(pool, 'en')).toBe('IIS application pool stopped');
    expect(hostProblemRule({ ...pool, rule: 'IIS uygulama havuzu art arda çöküyor' }, 'en')).toBe('IIS application pool keeps crashing');
  });
});
