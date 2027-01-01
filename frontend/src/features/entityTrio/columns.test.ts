import { describe, it, expect } from 'vitest';
import { podColumns, POD_COLUMN_IDS, ratioView, redColumns, RED_COLUMN_IDS, siblingRatio } from './columns';

const s = (k: string) => k;

describe('tablo tanımları — tür başına tek tanım, her yerde aynı sıra', () => {
  it('pod tablosu: 8 sütun (mockup sırası + cluster)', () => {
    expect(podColumns(s).map(c => c.id)).toEqual([...POD_COLUMN_IDS]);
    expect(podColumns(s)).toHaveLength(8);
    expect(podColumns(s)[1].id).toBe('cluster');
  });
  it('endpoint ve servis satırı aynı RED sütunları; oran yalnız tek-pod bağlamında', () => {
    expect(redColumns('endpoint', s, false).map(c => c.id)).toEqual([...RED_COLUMN_IDS]);
    expect(redColumns('service', s, false).map(c => c.id)).toEqual([...RED_COLUMN_IDS]);
    expect(redColumns('service', s, true).map(c => c.id)).toEqual([...RED_COLUMN_IDS, 'ratio']);
    expect(redColumns('endpoint', s, true).length).toBeLessThanOrEqual(7);
    expect(podColumns(s).length).toBeLessThanOrEqual(8);
  });
  it('başlık etiketi tek kaynaktan (aynı anahtar her tabloda)', () => {
    const pod = Object.fromEntries(podColumns(s).map(c => [c.id, c.label]));
    const red = Object.fromEntries(redColumns('endpoint', s, true).map(c => [c.id, c.label]));
    for (const id of ['err', 'p95']) expect(pod[id]).toBe(red[id]);
    // Oran sütunu pod tablosunda dar: kısa ad başlıkta, tam ad title'da.
    expect([pod.ratio, red.ratio]).toEqual(['col.ratioHead', 'col.ratio']);
    // v0.10.2721 — pod sayısı trace'ten, RED tabloları metrikten: ad bunu söyler.
    expect(pod.req).toBe('col.reqTrace');
  });
  it('K8s dışı serviste sütun kümesi aynı, ad sütunu Host', () => {
    expect(podColumns(s, 'host').map(c => c.id)).toEqual([...POD_COLUMN_IDS]);
    expect(podColumns(s, 'host')[0].label).toBe('kind.host');
    expect(podColumns(s, 'mixed')[0].label).toBe('col.podHost');
  });
});

describe('kardeş kıyası (karar 8-A)', () => {
  const rows = [
    { id: 'a', cluster: 'c', namespace: 'n', v: 300 },
    { id: 'b', cluster: 'c', namespace: 'n', v: 100 },
    { id: 'c', cluster: 'c', namespace: 'n', v: 100 },
    { id: 'd', cluster: 'other', namespace: 'n', v: 900 },
    { id: 'e', cluster: 'solo', namespace: 'n', v: 50 },
  ];
  it('medyana oran; başka cluster kümeye girmez; tek pod → kardeş yok', () => {
    expect(siblingRatio(rows, 'a', r => r.v)).toBe(3);
    expect(siblingRatio(rows, 'b', r => r.v)).toBe(0.5);
    expect(siblingRatio(rows, 'e', r => r.v)).toBe('nosib');
    expect(siblingRatio(rows, 'zz', r => r.v)).toBeNull();
  });
  it('rozet eşikleri: ≥1,5 uyarı, ≥2,5 kırmızı', () => {
    expect(ratioView(3).kind).toBe('err');
    expect(ratioView(1.6).kind).toBe('warn');
    expect(ratioView(1.0).kind).toBe('plain');
    expect(ratioView('nosib').kind).toBe('nosib');
    expect(ratioView(null).kind).toBe('none');
  });
});
