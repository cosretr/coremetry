import { describe, expect, it } from 'vitest';
import { thinnedApplies } from './thinnedNote';

describe('thinnedApplies', () => {
  const full = Date.UTC(2026, 11, 16);
  it('yalnız pencere inceltilmiş güne uzanıyorsa not çıkar', () => {
    expect(thinnedApplies(0, 1)).toBe(false); // hiç inceltme yok
    expect(thinnedApplies(0)).toBe(false);
    expect(thinnedApplies(full, (full - 1) * 1e6)).toBe(true);
    expect(thinnedApplies(full, full * 1e6)).toBe(false);
    expect(thinnedApplies(full)).toBe(true); // tek trace: zaman bilinmiyor
  });
});
