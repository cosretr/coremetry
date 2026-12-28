import { describe, expect, it } from 'vitest';
import { EMPTY_BASIC } from './filterDraft';
import { heatmapColumns, tracesHeatmapQuery } from './heatmapQuery';

const base = { basic: EMPTY_BASIC, chips: [], grouped: false };

describe('tracesHeatmapQuery', () => {
  it('süzgeçsiz: yalnız giriş span türleri', () => {
    expect(tracesHeatmapQuery(base)).toEqual({ filters: [{ k: 'kind', op: 'IN', v: ['server', 'consumer'] }], unapplied: [] });
  });
  it('servis, operasyon, hata, ortam ve cluster süzgece iner', () => {
    const { filters } = tracesHeatmapQuery({ ...base, basic: { ...EMPTY_BASIC, service: 'svc', op: 'GET /x', hasError: true }, env: 'prod', cluster: 'c1' });
    expect(filters.map(f => f.k)).toEqual(['service.name', 'name', 'status_code', 'deployment.environment', 'k8s.cluster.name', 'kind']);
  });
  it('kullanıcının kind süzgeci ezilmez', () => {
    const kind = { k: 'kind', op: '=' as const, v: ['client'] };
    expect(tracesHeatmapQuery({ ...base, chips: [kind] }).filters).toEqual([kind]);
  });
  it('uygulanamayan her süzgeç adıyla döner', () => {
    const basic = { ...EMPTY_BASIC, search: 'x', minMs: '5', rootOnly: true, requireServices: ['a', 'b'] };
    expect(tracesHeatmapQuery({ ...base, basic, grouped: true }).unapplied).toEqual(['search', 'duration', 'services', 'root', 'group']);
  });
  it('sütun sayısı sınırlı', () => {
    expect([15, 60, 1440].map(m => heatmapColumns(0, m * 60e9))).toEqual([40, 60, 120]);
  });
});
