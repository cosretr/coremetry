import { describe, expect, it } from 'vitest';
import { findJump, levelsAt, roseWith } from './jump';

const wob = (i: number) => (i % 3) - 1;
const flat = (n: number, y: number) => Array.from({ length: n }, (_, i) => y + wob(i));

describe('findJump', () => {
  it('ani artışın başını, sonunu ve iki düzeyini bulur', () => {
    const j = findJump([...flat(30, 100), ...flat(10, 300), ...flat(20, 100)])!;
    expect(j).toMatchObject({ start: 30, end: 39 });
    expect(j.before).toBeCloseTo(100, 0);
    expect(j.after).toBeCloseTo(300, 0);
  });
  it('inmeyen basamakta son nokta pencerenin sonudur; aradaki tek boşluk bölmez', () => {
    const v: (number | null)[] = [...flat(20, 10), ...flat(20, 90)];
    v[30] = null;
    expect(findJump(v)).toMatchObject({ start: 20, end: 39 });
  });
  it('düz, gürültülü, yavaş yükselen, tek noktalık ve düzenli tekrarlayan çizgide yok', () => {
    expect(findJump(flat(60, 100))).toBeNull();
    expect(findJump(Array.from({ length: 60 }, (_, i) => 100 + (i * 37 % 41)))).toBeNull();
    expect(findJump(Array.from({ length: 60 }, (_, i) => 100 + i * 3))).toBeNull();
    const one = flat(60, 100); one[30] = 900;
    expect(findJump(one)).toBeNull();
    expect(findJump(Array.from({ length: 60 }, (_, i) => (i % 12 < 4 ? 300 : 100) + wob(i)))).toBeNull();
  });
  it('sıfırdan artış sıçramadır; düşüş ve kısa veri değildir', () => {
    expect(findJump([...Array<number>(20).fill(0), 5, 6, 5, 6])).toMatchObject({ start: 20, end: 23, before: 0 });
    expect(findJump([...flat(20, 300), ...flat(20, 100)])).toBeNull();
    expect(findJump([1, 9])).toBeNull();
    expect(findJump([])).toBeNull();
  });
});

describe('roseWith', () => {
  const j = { start: 20, end: 25 };
  it('aynı aralıkta belirgin artan', () => {
    expect(roseWith([...flat(20, 50), ...flat(6, 100), ...flat(10, 50)], j)).toBeCloseTo(2, 1);
    expect(roseWith([...Array<number>(20).fill(0), 1, 1, 1, 1, 1, 1], j)).toBe(Infinity);
  });
  it('artmayan, gürültüsü kadar oynayan ve verisi olmayan sayılmaz', () => {
    expect(roseWith(flat(40, 50), j)).toBeNull();
    expect(roseWith(Array.from({ length: 40 }, (_, i) => (i * 37) % 41), j)).toBeNull();
    expect(roseWith(Array<null>(40).fill(null), j)).toBeNull();
    expect(levelsAt([], j)).toBeNull();
  });
});
