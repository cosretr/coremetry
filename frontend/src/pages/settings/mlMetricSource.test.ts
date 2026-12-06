// v0.10.2019 — metrik ailesi kaynağı metni (salt-okunur).
import { describe, it, expect } from 'vitest';
import { metricSourceLabel, shadowScoreLine } from './mlMetricSource';

describe('metricSourceLabel', () => {
  it('kaynak türleri', () => {
    expect(metricSourceLabel({ source: 'vm' }, true)).toBe('kaynak: VictoriaMetrics');
    expect(metricSourceLabel({ source: 'thanos', clusters: ['prod-east', 'prod-west', 'dr'] }, true)).toBe('kaynak: Thanos · 3 cluster (prod-east, prod-west, dr)');
    expect(metricSourceLabel({ source: 'none' }, true)).toBe('kaynak bulunamadı');
    expect(metricSourceLabel({ source: '' }, true)).toContain('ölçülemedi');
    expect(metricSourceLabel(undefined, true)).toContain('henüz ölçülmedi');
    expect(metricSourceLabel({ source: 'vm' }, false)).toContain('kapalı');
  });
});

describe('shadowScoreLine', () => {
  it('karne okunduysa sayıyı yazar, okunamadıysa boş', () => {
    expect(shadowScoreLine(4, 30)).toBe('son 30 g: 4 olay — canlıda Problem açardı');
    expect(shadowScoreLine(0, 30)).toBe('son 30 g: 0 olay — canlıda Problem açardı');
    expect(shadowScoreLine(undefined, 30)).toBe('');
    expect(shadowScoreLine(3, 0)).toBe('');
  });
});
