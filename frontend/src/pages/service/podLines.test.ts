import { afterEach, describe, it, expect, vi } from 'vitest';
import { runtimeValue, lastPoint, nearestIndex, podKey, resolvePod, shortPod, valueNear } from './podLines';
import { HIGHLIGHT_SLOT, PodFocus } from './runtimePodFocus';

describe('pod kimliği', () => {
  it('kısa ad yalnız Deployment pod biçiminde; başka ad kısalmaz', () => {
    expect(shortPod('orders-api-7c9f6d5b4-x2k9q')).toBe('7c9f6d5b4-x2k9q');
    expect(shortPod('orders-0')).toBe('orders-0');
    expect(shortPod('WIN-APP-01')).toBe('WIN-APP-01');
  });
  it('cluster bir tarafta yoksa ad tekse eşlenir; belirsizse eşlenmez', () => {
    expect(resolvePod(['a@c1', 'b@c1'], podKey('a', 'c1'))).toBe('a@c1');
    expect(resolvePod(['a', 'b'], 'a@c1')).toBe('a');
    expect(resolvePod(['a@c1', 'a@c2'], 'a')).toBeNull();
    expect(resolvePod(['a@c2'], 'a@c1')).toBeNull(); // başka cluster'ın aynı adlı pod'u
    expect(resolvePod(['a'], null)).toBeNull();
  });
});

describe('okuma', () => {
  it('en yakın çizgi mutlak uzaklıkla; boş değer aday değil', () => {
    expect(nearestIndex([10, 50, null, 90], 60)).toBe(1);
    expect(nearestIndex([null], 5)).toBe(-1);
  });
  it('kovada örnek yoksa en çok iki kova geriye bakar', () => {
    expect(valueNear([1, null, null, null], 2)).toBe(1);
    expect(valueNear([1, null, null, null], 3)).toBeNull();
    expect(lastPoint([{ time: 1, value: 4 }, { time: 2, value: null }])).toEqual({ time: 1, value: 4 });
  });
  it('değer kendi biriminde yazılır', () => {
    expect(runtimeValue(94.2, '%', 'tr')).toBe('%94');
    expect(runtimeValue(94.2, '%', 'en')).toBe('94%');
    expect(runtimeValue(null, '%', 'tr')).toBe('—');
    expect(runtimeValue(100, 'MB', 'en')).toBe('100 MiB');
  });
});

describe('renk yuvası', () => {
  it('pod her kartta aynı yuvayı ister; aynı kartta çakışmaz; son yuva ayrılmıştır', () => {
    const f = new PodFocus();
    const a = f.slotsFor(['p1', 'p2', 'p3']);
    expect(f.slotsFor(['p3', 'p1'])).toEqual([a[2], a[0]]);
    expect(f.slotsFor(['p2@c1'])).toEqual([a[1]]); // cluster'ı bilen kaynakta da aynı renk
    f.slotsFor(['p4', 'p5', 'p6', 'p7']);
    const crowded = f.slotsFor(['p1', 'p8', 'p2']); // p8, p1 ile aynı yuvayı ister
    expect(new Set(crowded).size).toBe(3);
    expect([crowded[0], crowded[2]]).toEqual([a[0], a[1]]);
    expect(crowded).not.toContain(HIGHLIGHT_SLOT);
  });
});

describe('sabitlenen pod hiçbir kartta yok', () => {
  afterEach(() => { vi.unstubAllGlobals(); });
  it('yalnız bütün kartlar okununca söylenir; tek kartta bile varsa söylenmez', () => {
    vi.stubGlobal('requestAnimationFrame', () => 0);
    const f = new PodFocus(), a = {}, b = {};
    f.setPinned('gone');
    expect(f.pinnedMissing()).toBe(false); // kart yok
    f.report(a, ['p1']);
    f.report(b, null);
    expect(f.pinnedMissing()).toBe(false); // biri okunuyor
    f.report(b, []);
    expect(f.pinnedMissing()).toBe(true);
    f.report(b, ['gone@c1']);
    expect(f.pinnedMissing()).toBe(false);
    f.report(b);
    expect(f.pinnedMissing()).toBe(true); // kart kalktı
  });
});
