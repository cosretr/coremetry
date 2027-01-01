// HTTP/GRPC tablolarının kısa hali: sapan ya da eşiği aşan satır asla gizlenmez.
import { describe, it, expect } from 'vitest';
import { foldHttpRows } from './httpTableFold';

const row = (i: number, o: Record<string, number | null> = {}) => ({ route: `/r${i}`, tP95: 0.1, tP99: 0.2, tErr5: 0, tErr4: 0, ...o });
const many = (o: Record<number, Record<string, number | null>> = {}) => Array.from({ length: 14 }, (_, i) => row(i, o[i]));

describe('foldHttpRows', () => {
  it.each([
    ['hepsi normal → ilk 10', many(), 10],
    ['sırası geride, P95 yüksek', many({ 12: { tP95: 9 } }), 11],
    ['sırası geride, 5xx var', many({ 13: { tErr5: 0.2 } }), 11],
    ['ölçüsüz hücre sapma değildir', many({ 11: { tP95: null, tP99: null } }), 10],
    ['10 ve altı katlanmaz', many().slice(0, 9), 9],
  ])('%s', (_, rows, n) => { expect(foldHttpRows(rows, 't')).toHaveLength(n); });
  it('hepsi yavaşsa ortancaya göre normal olsalar da eşik onları tutar', () => {
    expect(foldHttpRows(Array.from({ length: 14 }, (_, i) => row(i, { tP95: 30, tP99: 30 })), 't')).toHaveLength(14);
  });
});
