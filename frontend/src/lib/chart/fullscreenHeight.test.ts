import { describe, expect, it } from 'vitest';
import { fullscreenPlotHeight } from './fullscreenHeight';

describe('fullscreenPlotHeight', () => {
  it.each([
    ['900 px pencere: başlık + not + açık lejant', 900, [24, 14, 210], 300, 584],
    ['lejant kapanınca grafik büyür', 900, [24, 14, 24], 300, 770],
    ['kısa pencere: panelin boyunun altına inmez', 400, [24, 14, 210], 300, 300],
  ])('%s', (_n, win, others, panel, want) => { expect(fullscreenPlotHeight(win, others, panel)).toBe(want); });
});
