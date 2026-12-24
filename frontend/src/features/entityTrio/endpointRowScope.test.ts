// v0.10.2695 — span satırı bütün method'ların toplamıdır: satırdan açılan sayfa
// aynı kapsamı sorar (en sık method'a daralırsa sayı satırı tutmaz).
import { describe, expect, it } from 'vitest';
import type { EndpointRow } from '@/lib/types';
import { spanRowParams } from '@/pages/endpoints/spanRow';
import { jmxEmptyKey } from '@/pages/service/podResolve';
import { endpointRefOf, endpointRowFromSpan } from './data';
import { epId, parseEpId } from './model';

const ROW = { service: 'svc-a', path: '/orders', method: 'GET', methods: ['GET', 'POST'], calls: 1200, errorRate: 1, avgMs: 10, p95Ms: 20 } as unknown as EndpointRow;
const paramsOf = (id: string) => spanRowParams({ refObj: endpointRefOf(parseEpId(id)!), from: 1, to: 2 });

describe('endpoint satırı → sayfa kapsamı', () => {
  it('span satırı method taşımaz; tam yol taşır', () => {
    const p = paramsOf(endpointRowFromSpan('svc-a', ROW, 60).id);
    expect(p).toMatchObject({ service: 'svc-a', path: '/orders' });
    expect('method' in p).toBe(false);
  });
  it('metrik satırının method kimliği korunur', () => {
    expect(paramsOf(epId({ service: 'svc-a', method: 'POST', path: '/orders' })).method).toBe('POST');
  });
  it('ad: tek method yazılır, çoklu yazılmaz', () => {
    expect(endpointRowFromSpan('svc-a', ROW, 60).method).toBe('');
    expect(endpointRowFromSpan('svc-a', { ...ROW, methods: ['GET'] }, 60).method).toBe('GET');
    expect(endpointRowFromSpan('svc-a', ROW, 60).rps).toBe(20);
  });
});

describe('jmxEmptyKey', () => {
  it('okuma hatası "bulunamadı" diye yazılmaz', () => {
    expect(jmxEmptyKey({ cluster: '', thanosFailed: true, scopeFailed: false })).toBe('jmx.thanosFailed');
    expect(jmxEmptyKey({ cluster: '', thanosFailed: false, scopeFailed: false })).toBe('jmx.noCluster');
    expect(jmxEmptyKey({ cluster: 'c-1', thanosFailed: false, scopeFailed: true })).toBe('jmx.scopeFailed');
    expect(jmxEmptyKey({ cluster: 'c-1', thanosFailed: false, scopeFailed: false })).toBe('jmx.noDeploy');
  });
});
