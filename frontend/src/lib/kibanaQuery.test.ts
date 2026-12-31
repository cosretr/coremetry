// Kibana bağlantısının sorgusu (2026-12-31): Coremetry'nin Lucene yazımlı
// hapları bağlantıda gerçek KQL'e çevrilir; Lucene kipinde dil 'lucene' gider.
import { describe, it, expect } from 'vitest';
import { buildKibanaQuery, kibanaColumns, searchToKQL, type KibanaFilterInput } from './kibanaQuery';
import type { LogFilter } from './logFilters';

const base: KibanaFilterInput = { service: '', severity: 0, traceId: '', spanId: '', pills: [], search: '', lucene: false };
const pill = (p: Partial<LogFilter>): LogFilter => ({ key: 'k', value: 'v', negated: false, disabled: false, ...p });
const kql = (p: Partial<KibanaFilterInput>) => buildKibanaQuery({ ...base, ...p });

describe('haplar → KQL', () => {
  it.each<[string, Partial<LogFilter>, string]>([
    ['eşit', {}, 'k:"v"'],
    ['hariç', { negated: true }, 'not k:"v"'],
    ['alan var', { exists: true, value: '' }, 'k:*'],
    ['alan yok', { exists: true, value: '', negated: true }, 'not k:*'],
    ['en az', { op: 'gte', value: '5' }, 'k >= "5"'],
    ['en çok', { op: 'lte', value: '5' }, 'k <= "5"'],
    ['biri', { value: '', values: ['a', 'b "c"'] }, 'k:("a" or "b \\"c\\"")'],
    ['hiçbiri', { value: '', values: ['a', 'b'], negated: true }, 'not k:("a" or "b")'],
    ['özel karakterli alan adı', { key: 'a b:c' }, 'a\\ b\\:c:"v"'],
  ])('%s', (_, p, want) => {
    expect(kql({ pills: [pill(p)] })).toEqual({ language: 'kuery', query: want });
  });
  it('kapalı hap düşer; kısa ad aday alanlara açılır', () => {
    expect(kql({ pills: [pill({ disabled: true })] }).query).toBe('');
    expect(kql({ pills: [pill({ key: 'level', value: 'ERROR' })] }).query).toContain('log.level:"ERROR" or level:"ERROR"');
  });
});

describe('serbest metin → KQL', () => {
  it.each([
    ['timeout', 'timeout'],
    ['connection refused', 'connection and refused'],
    ['"connection refused: x"', '"connection refused: x"'],
    ['a AND b or not c', 'a and b or not c'],
    ['(a OR b) c', '(a or b) and c'],
    ['http.route:"/pay" -env:dev', 'http.route:"/pay" and not env:dev'],
    ['http.status: 500', 'http.status:500'],
    ['http.status >= 500', 'http.status >= 500'],
    ['http.status:>=500', 'http.status >= 500'],
    ['http.status:[400 TO 499]', '(http.status >= "400" and http.status <= "499")'],
    ['http.status:{* TO 499}', 'http.status < "499"'],
    ['_exists_:trace_id2', 'trace_id2:*'],
    ['NOT _exists_:k8s.x', 'not k8s.x:*'],
    ['error.type:*', 'error.type:*'],
    ['host.name:node-*', 'host.name:node-*'],
    ['k8s-pod-7f', '"k8s-pod-7f"'],
    ['ERROR: boom', '"ERROR:" and boom'],
    ['http://host/x', '"http://host/x"'],
    ['channel:("MOBILE" OR WEB)', 'channel:("MOBILE" or WEB)'],
    ['', ''],
  ])('%s', (q, want) => { expect(searchToKQL(q)).toBe(want); });
  it.each(['foo~2', 'foo^3', '/a.*b/', 'x:/a.*b/', '+a b', 'node?', '(a', 'a)', 'a AND', '"açık'])('KQL karşılığı yok: %s', q => {
    expect(searchToKQL(q)).toBeNull();
  });
  it('kısa ad aday alanlara açılır', () => {
    expect(searchToKQL('trace:abc')).toBe('(trace.id:abc or trace_id:abc or traceId:abc or TraceId:abc)');
  });
});

describe('birleşik sorgu', () => {
  it('cluster taşınır; OR içeren metin paranteze alınır; değer içindeki AND bozulmaz', () => {
    const q = kql({ cluster: 'eu-1', pills: [pill({ value: 'x AND y' })], search: 'a or b' });
    expect(q.language).toBe('kuery');
    expect(q.query).toContain('openshift.labels.cluster:"eu-1"');
    expect(q.query.endsWith('AND k:"x AND y" AND (a or b)')).toBe(true);
  });
  it('zorla Lucene: dil lucene, haplar Lucene yazımında', () => {
    expect(kql({ lucene: true, hasTrace: true, pills: [pill({ exists: true, value: '' }), pill({ op: 'gte', value: '5' })], search: 'foo~2 bar' }))
      .toEqual({ language: 'lucene', query: '(_exists_:trace.id OR _exists_:trace_id OR _exists_:traceId OR _exists_:TraceId) AND _exists_:k AND k:>="5" AND (foo~2 bar)' });
  });
  it('yalnız Lucene\'de anlamlı metin bütün sorguyu Lucene yapar', () => {
    const q = kql({ service: 'checkout', severity: 17, search: 'foo~2' });
    expect(q.language).toBe('lucene');
    expect(q.query).toContain('service.name:"checkout" OR kubernetes.container.name:"checkout"');
    expect(q.query).toContain('level:"ERROR"');
    expect(q.query).not.toContain(' or ');
  });
  it('Lucene kısa adı açılır, tırnak içindeki metne dokunulmaz', () => {
    expect(kql({ lucene: true, search: 'span:ab' }).query).toBe('(span.id:ab OR span_id:ab OR spanId:ab OR SpanId:ab)');
    expect(kql({ lucene: true, search: '"a level:b"' }).query).toBe('"a level:b"');
  });
});

describe('sütunlar', () => {
  it('satırın taşıdığı alan > eşleme listesi > ilk aday', () => {
    const rows = [{ resourceAttributes: { 'pod_name': 'p-1' } }];
    expect(kibanaColumns(['cluster', 'message', 'service', 'pod', 'http.route'], rows, ['kubernetes.container_name', 'body']))
      .toEqual(['openshift.labels.cluster', 'body', 'kubernetes.container_name', 'pod_name', 'http.route']);
  });
});
