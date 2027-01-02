import { describe, expect, it } from 'vitest';
import { partialBar, startBarIdx, startBarLineIdx, startBarAlpha } from './startBars';

const U = undefined;
const xs = [0, 20, 40, 60, 80, 100];
const bar = [5, U, U, 7, U, U];

describe('startBars', () => {
  it('imleç içinde durduğu çubuğu okur, en yakın başlangıcı değil', () => {
    expect([0, 31, 59, 60, 119].map(x => startBarIdx(xs, bar, x))).toEqual([0, 0, 0, 3, 3]);
    expect(startBarIdx(xs, [U, U, U, U, U, U], 10)).toBeNull();
  });
  it('süre yalnız aynı çubuğun içinden; komşu çubuğun değeri gösterilmez', () => {
    expect(startBarLineIdx(xs, bar, [null, null, null, 9, null, null], 55)).toBeNull();
    expect(startBarLineIdx(xs, bar, [1, null, 3, 9, null, null], 35)).toBe(2);
  });
  it('dolmamış çubuk yalnız şimdiyi içeren pencerede', () => {
    expect(partialBar(120, 1240, 1241)).toEqual({ startSec: 1200, filledSec: 40 });
    expect(partialBar(120, 1240, 9999)).toBeNull(); // geçmiş pencere
    expect(partialBar(120, 1200, 1200)).toBeNull(); // tam sınırda
    expect(partialBar(0, 1240, 1241)).toBeNull();
  });
});

it('startBarAlpha: imleçteki çubuk tam renk, diğerleri soluk; imleç yokken yalnız dolmamış çubuk soluk', () => {
  expect([0, 60, 120].map(x => startBarAlpha(x, null, 120))).toEqual(['', '', '73']);
  expect([0, 60, 120].map(x => startBarAlpha(x, 60, 120))).toEqual(['66', '', '66']);
  expect(startBarAlpha(120, 120, 120)).toBe('');
});
