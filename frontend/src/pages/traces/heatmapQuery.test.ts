import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { EMPTY_BASIC } from './filterDraft';
import { heatmapColumns, heatmapMinMs, stripUnapplied, tracesHeatmapQuery } from './heatmapQuery';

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

describe('stripUnapplied — hacim şeridine uygulanmayan süzgeçler', () => {
  it('süre ve servisler her kapsamda, kök yalnız span sayarken; hepsi uygulanıyorsa boş', () => {
    const basic = { ...EMPTY_BASIC, maxMs: '9', rootOnly: true, requireServices: ['a'] };
    expect(stripUnapplied(basic, 'spans')).toEqual(['duration', 'services', 'root']);
    expect(stripUnapplied(basic, 'entry')).toEqual(['duration', 'services']);
    expect(stripUnapplied({ ...EMPTY_BASIC, service: 's', op: 'o', search: 'x', hasError: true }, 'spans')).toEqual([]);
  });
});

describe('heatmapMinMs — kutunun alt sınırı en az süre', () => {
  it('tabana değen kutu yalnız zaman; değilse kutu sınırı', () => {
    expect(heatmapMinMs(0)).toBeUndefined();
    expect(heatmapMinMs(1778.2794)).toBe('1778.28');
    expect(heatmapMinMs(999.9998)).toBe('1000');
  });
});

it('uygulanmayan süzgeç satırı amber kalır: kendi kuralı renk vermez, .cell-warn kazanır', () => {
  const css = readFileSync(new URL('../../styles/globals.css', import.meta.url), 'utf8');
  for (const [rule] of css.matchAll(/^[^\n{]*\.trl-heat-note[^{]*\{[^}]*\}/gm)) expect(rule).not.toMatch(/[;{ ]color:/);
});
