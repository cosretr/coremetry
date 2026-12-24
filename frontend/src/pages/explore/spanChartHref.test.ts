import { describe, it, expect } from 'vitest';
import { spanChartHref } from './spanChartHref';
import { seedFromLegacyParams } from './urlCodec';
import { dbFilterRoot, dbTracesHref, externalHostRoot } from '@/lib/pivotHref';

const open = (href: string) => { const sp = new URLSearchParams(href.split('?')[1]); return { sp, st: seedFromLegacyParams(sp)! }; };

// v0.10.2689 — grafikten açılan Explore, kartın serilerini aynı süzgeçle kurar.
describe('spanChartHref', () => {
  it('dış host: ölçü başına satır, host OR grubu korunur; pencere + env taşınır', () => {
    const { sp, st } = open(spanChartHref({ aggs: ['p50', 'p95', 'p99'], root: externalHostRoot('api.example.test', []), range: { preset: '1h' }, env: 'prod' }));
    expect(st.queries.map(q => [q.letter, q.agg])).toEqual([['A', 'p50'], ['B', 'p95'], ['C', 'p99']]);
    expect(st.queries[0].filterGroup?.groups?.[0].filters.map(f => f.k)).toEqual(['peer.service', 'server.address', 'net.peer.name']);
    expect([sp.get('range'), sp.get('env'), sp.get('cluster')]).toEqual(['1h', 'prod', null]);
  });
  it('düz süzgeç (geçit hostu, endpoint) çip olarak gider', () => {
    const { st } = open(spanChartHref({ aggs: ['rate'], service: 'svc-a', root: { join: 'AND', filters: [{ k: 'http.route', op: '=', v: ['/a'] }] }, range: { preset: '6h' } }));
    expect(st.queries[0]).toMatchObject({ agg: 'rate', scope: 'svc-a', filters: [{ k: 'http.route', op: '=', v: ['/a'] }] });
    expect(st.queries[0].filterGroup).toBeUndefined();
  });
  it('veritabanı kökü trace bağlantısıyla aynı', () => {
    const root = dbFilterRoot({ system: 'oracle', instance: 'db-1.test', dbName: 'default' });
    expect(root.filters).toEqual([{ k: 'db.system', op: '=', v: ['oracle'] }]);
    const tr = dbTracesHref({ window: { preset: '1h' }, system: 'oracle', instance: 'db-1.test', dbName: 'default' });
    expect(tr).toContain('filterGroup=');
    expect(open(spanChartHref({ aggs: ['avg'], root, range: { preset: '1h' } })).st.queries[0].filterGroup).toEqual(root);
  });
});
