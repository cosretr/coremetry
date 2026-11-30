// v0.10.2512 (operatör: "endpoint sayfasında traces tabında gün tarih de yok") — yeni
// servis · endpoint · pod görünümünün Traces ve Loglar sekmelerinde zaman hücresi
// yalnız saat yazıyordu; dünkü kayıt bugünkünden ayırt edilemiyordu.
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { tsCompact } from '@/lib/format/time';

const src = readFileSync(resolve(__dirname, 'tabs.tsx'), 'utf8');

describe('yeni görünüm: Traces / Loglar zaman hücresi gün de taşır', () => {
  it('iki tablo da tsCompact kullanır (gün.ay + saat); tam damga title\'da kalır', () => {
    expect(src).toContain('<time title={absTime(r.startTime)}>{tsCompact(r.startTime)}</time>');
    expect(src).toMatch(/<time title=\{absTime\(r\.timestamp\)\}>.*\{tsCompact\(r\.timestamp\)\}<\/time>/);
    expect(src).not.toContain('{clock(r.startTime / 1e6)}');
  });
  it('tsCompact: bu yıl gün.ay + saat, başka yıl tam tarih', () => {
    const now = new Date(2026, 10, 30, 12, 0, 0).getTime();
    expect(tsCompact(new Date(2026, 10, 29, 9, 5, 7).getTime() * 1e6, now)).toBe('29.11 09:05:07');
    expect(tsCompact(new Date(2025, 11, 31, 23, 59, 1).getTime() * 1e6, now)).toBe('31.12.2025 23:59:01');
  });
});
