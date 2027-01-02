import type { TimeRange } from '@/lib/types';

/** Sunucu "dün akşam"ı kesin aralığa çevirdiyse o, yoksa hazır pencere. */
export function nlRange(r: { preset: string; fromMs?: number; toMs?: number }): TimeRange {
  return r.fromMs && r.toMs && r.toMs > r.fromMs
    ? { preset: 'custom', fromMs: r.fromMs, toMs: r.toMs }
    : { preset: r.preset };
}
