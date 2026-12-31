// Kibana bağlantısının sorgusu (2026-12-31): Coremetry'nin Lucene yazımlı
// hapları bağlantıda gerçek KQL'e çevrilir; Lucene kipinde dil 'lucene' gider.
import { describe, it, expect } from 'vitest';
import { buildKibanaQuery, kibanaColumns, luceneWithAnd, searchToKQL, type KibanaFilterInput } from './kibanaQuery';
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

describe('Lucene: bitişik terim Coremetry gibi AND', () => {
  it.each([
    ['timeout~ checkout', 'timeout~ AND checkout'],
    ['a "b c"~2 x:(d e)', 'a AND "b c"~2 AND x:(d AND e)'],
    ['a -b NOT c', 'a AND NOT b AND NOT c'],
    ['a OR b', 'a OR b'],
    ['a && b', 'a AND b'],
    ['a OR b c', 'a b +c'],
    ['a b OR c', '+a b c'],
    ['(a OR b) c', '(a OR b) AND c'],
    ['x:/a b/ y:[1 TO 5] z:>=3', 'x:/a b/ AND y:[1 TO 5] AND z:>=3'],
    ['a\\ b c', 'a\\ b AND c'],
    ['', ''],
    ['(a b', '(a b'],
    ['a b)', 'a b)'],
    ['a:b:c d', 'a:b:c d'],
  ])('%s', (q, want) => { expect(luceneWithAnd(q)).toBe(want); });
  it('sunucunun kısa adları iki kipte de açılır, varlık dahil', () => {
    expect(kql({ search: 'namespace:payments' }).query).toContain('kubernetes.namespace_name:payments');
    expect(kql({ search: 'container:api and host:h1' }).query).toMatch(/container_name:api.* and .*host\.name:h1/);
    expect(kql({ pills: [pill({ key: 'service', value: 'x' })] }).query).toContain('service_name:"x"');
    expect(kql({ lucene: true, search: '_exists_:span foo' }).query)
      .toBe('(_exists_:span.id OR _exists_:span_id OR _exists_:spanId OR _exists_:SpanId) AND foo');
    expect(kql({ lucene: true, search: '_exists_:span.id' }).query).toBe('_exists_:span.id');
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
      .toEqual({ language: 'lucene', query: '(_exists_:trace.id OR _exists_:trace_id OR _exists_:traceId OR _exists_:TraceId) AND _exists_:k AND k:>="5" AND (foo~2 AND bar)' });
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
