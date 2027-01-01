// ProblemInsightStrip.pin.test.ts — v0.10.562: şeridin yeri;
// hata sayfayı bozmaz (null döner).
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const detail = readFileSync(resolve(__dirname, 'ProblemDetail.tsx'), 'utf8');
const strip = readFileSync(resolve(__dirname, 'ProblemInsightStrip.tsx'), 'utf8');

describe('ProblemInsightStrip', () => {
  // Operatör 2027-01-01 — kapalı "Teknik ayrıntı" başlığının içinde.
  it('yerleşim: kapalı "Teknik ayrıntı" içinde', () => {
    const s = detail.indexOf('<ProblemInsightStrip problemId={problem.id} />');
    const tech = detail.indexOf("{ key: 'tech', title: tl('pp.d.sec.tech', lang)");
    expect(s).toBeGreaterThan(0);
    expect(tech).toBeGreaterThan(0);
    expect(s).toBeGreaterThan(tech);
  });
  it('hata → null, yükleniyor → soluk satır', () => {
    expect(strip).toContain('if (q.isError || !q.data) return null;');
    expect(strip).toContain('ins-strip--pending');
  });
});
