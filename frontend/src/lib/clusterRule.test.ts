// explore-ab S3 — cluster adı kuralının istemci payı: Explore isteği bayrağı
// yalnız cluster sorulduğunda taşır; /traces bağlantısı kural anahtarını taşır.
import { describe, it, expect } from 'vitest';
import { clusterRuleParam, toClusterRuleKey } from './clusterRule';
import { exploreSourceHref } from '@/pages/explore/sourceHref';
import { exploreQueryAsk } from '@/pages/explore/panelAsk';
import { blankQuery, type BuilderQuery } from '@/pages/explore/model';

const q = (over: Partial<BuilderQuery> = {}): BuilderQuery => ({ ...blankQuery('A'), ...over });
const params = (t: ReturnType<typeof exploreSourceHref>) => {
  if (!t.ok) throw new Error(t.why);
  return new URLSearchParams(t.href.slice(t.href.indexOf('?') + 1));
};

describe('clusterRuleParam', () => {
  it('yalnız cluster geçen istekte 1; diğer istekler bayt bayt aynı', () => {
    expect(clusterRuleParam('service.name', undefined)).toBeUndefined();
    expect(clusterRuleParam('service.name,cluster')).toBe(1);
    expect(clusterRuleParam(undefined, '[{"k":"resource.k8s.cluster.name","op":"=","v":["x"]}]')).toBe(1);
  });
  it('üç yazım kural anahtarına iner, diğerleri aynen', () => {
    for (const k of ['cluster', 'resource.k8s.cluster.name', 'resource.openshift.cluster.name']) {
      expect(toClusterRuleKey(k)).toBe('cluster.resolved');
    }
    expect(toClusterRuleKey('resource.k8s.namespace.name')).toBe('resource.k8s.namespace.name');
  });
});

describe('Explore → /traces', () => {
  it('satır ve süzgeç kural anahtarıyla gider; boş satır da', () => {
    const p = params(exploreSourceHref(
      q({ filters: [{ k: 'resource.k8s.cluster.name', op: '!=', v: ['ocp-a'] }] }),
      [{ k: 'cluster', v: '' }, { k: 'service.name', v: 'orders-api' }], { preset: '30m' }));
    expect(JSON.parse(p.get('filters') ?? '[]')).toEqual([
      { k: 'cluster.resolved', op: '!=', v: ['ocp-a'] },
      { k: 'cluster.resolved', op: '=', v: [''] },
      { k: 'service.name', op: '=', v: ['orders-api'] },
    ]);
  });
  it('gruplu süzgeçte iç yapraklar da çevrilir, girdi değişmez', () => {
    const g = { join: 'OR' as const, filters: [
      { k: 'cluster', op: '=' as const, v: ['ocp-a'] }, { k: 'http.route', op: '=' as const, v: ['/a'] }] };
    const p = params(exploreSourceHref(q({ filterGroup: g }), [{ k: 'cluster', v: 'ocp-b' }], { preset: '30m' }));
    const raw = p.get('filterGroup') ?? '';
    expect(raw).toContain('cluster.resolved');
    expect(raw).not.toContain('"cluster"');
    expect(g.filters[0].k).toBe('cluster');
  });
});

describe('CoSRE panel yükü', () => {
  it('grafikle aynı kural', () => {
    expect(exploreQueryAsk(q({ splitBy: ['cluster'] }))?.clusterRule).toBe(true);
    expect(exploreQueryAsk(q({ splitBy: ['service.name'] }))?.clusterRule).toBeUndefined();
  });
});
