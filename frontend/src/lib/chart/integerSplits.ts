// v0.10.1066 — TimeChart.leftInteger için tam sayım ekseni bölmeleri (SAF): 0 / orta / üst, tam sayıya
// yuvarlı, yinelenen ve negatif atılmış. max 1.1 → [0, 1]; 3.3 → [0, 2, 3].
export function integerSplits(max: number): number[] {
  const out: number[] = [];
  for (const v of [0, Math.round(max / 2), Math.round(max)]) {
    if (v >= 0 && !out.includes(v)) out.push(v);
  }
  return out;
}

/** Yuvarlak sayım tikleri: 0 / 200 / 400 (en çok üç); tepe değere yapışmaz. */
export function roundCountSplits(max: number): number[] {
  if (max < 2) return integerSplits(max);
  const mag = 10 ** Math.floor(Math.log10(max / 2));
  const step = Math.max(1, ([5, 2.5, 2, 1].find(m => m * mag <= max / 2 && Number.isInteger(m * mag)) ?? 1) * mag);
  return [0, step, 2 * step];
}
