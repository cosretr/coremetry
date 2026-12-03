// v0.10.2530 — "Bu anın logları" (kaldırılan varlık çekmecesinin işlevi, artık trace sayfasının span
// detayında): Logs SAYFASI, span'in pod'una (yoksa servisine) süzülü, başlangıç ±5 dk.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { momentLogsHref, podLogsFilterParam, MOMENT_LOG_HALF_NS } from './momentLogs';
import { entityLogsHref } from '@/features/entityTrio/headLinks';

const qs = (href: string) => new URLSearchParams(href.split('?')[1]);
const AT = 1_767_000_000_000_000_000; // ns

describe('momentLogsHref', () => {
  it('pod varsa: /logs, pod alanı pili, servis süzgeci yok, an ±5 dk', () => {
    const h = momentLogsHref({ atNs: AT, pod: 'pod-alpha-7f9c', service: 'svc-alpha' });
    expect(h.startsWith('/logs?')).toBe(true);
    const q = qs(h);
    expect(q.get('filters')).toBe(podLogsFilterParam('pod-alpha-7f9c'));
    expect(q.get('filters')).toContain('kubernetes.pod_name');
    expect(q.get('service')).toBeNull();
    const fromMs = Math.floor((AT - MOMENT_LOG_HALF_NS) / 1e6);
    const toMs = Math.ceil((AT + MOMENT_LOG_HALF_NS) / 1e6);
    expect(q.get('range')).toBe(`custom:${fromMs}-${toMs}`);
    expect(toMs - fromMs).toBe(600_000);
  });
  it('pod yoksa servis süzgeci, pil yok', () => {
    const q = qs(momentLogsHref({ atNs: AT, service: 'svc-alpha' }));
    expect([q.get('service'), q.get('filters')]).toEqual(['svc-alpha', null]);
  });
  it('an ya da kapsam yoksa bağlantı yok', () => {
    expect(momentLogsHref({ atNs: 0, pod: 'pod-alpha-7f9c' })).toBe('');
    expect(momentLogsHref({ atNs: AT })).toBe('');
  });
  it('pod pili başlığın pod "Logs" düğmesiyle aynı', () => {
    expect(qs(entityLogsHref({ window: { preset: '1h' } as never, pod: 'pod-alpha-7f9c' })).get('filters')).toBe(podLogsFilterParam('pod-alpha-7f9c'));
  });
});

describe('SpanDetail → "Bu anın logları"', () => {
  const src = readFileSync(resolve(__dirname, '../components/SpanDetail.tsx'), 'utf8');
  it('üretici momentLogsHref; yalnız uygulama içi bağlantılar açıkken; etiket i18n', () => {
    expect(src).toContain('serviceLinks ? momentLogsHref({ atNs: span.startTime, pod: k8sHint.pod || undefined, service: span.serviceName || undefined })');
    expect(src).toContain("{tr('trace.momentLogs')}");
    expect(src).toContain('<Link to={momentHref}');
  });
});
