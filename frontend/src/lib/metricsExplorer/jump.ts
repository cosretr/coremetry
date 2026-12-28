// lib/metricsExplorer/jump — çizgideki sıçrama ve başka bir çizginin aynı
// anda artıp artmadığı. SAF. Yalnız ani artış: yavaş yükseliş (günlük döngü)
// ve düzenli tekrarlayan tepeler sıçrama sayılmaz.
type Values = (number | null)[];

export interface Jump {
  /** Artışın ilk ve son noktası (dahil). */
  start: number;
  end: number;
  before: number;
  after: number;
}

const LOOKBACK = 10;
const MIN_BEFORE = 4;

const present = (v: Values, from: number, to: number) => v.slice(Math.max(0, from), to).filter((x): x is number => x !== null && Number.isFinite(x));
const mean = (v: number[]) => v.reduce((a, b) => a + b, 0) / v.length;
function median(v: number[]): number {
  const s = [...v].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
}
/** Komşu noktalar arasındaki olağan oynama; tek büyük basamak bunu büyütmez. */
function noise(v: number[]): number {
  return v.length < 2 ? 0 : median(v.slice(1).map((x, i) => Math.abs(x - v[i])));
}

export function findJump(values: Values): Jump | null {
  let best = { at: -1, before: 0, rise: 0 };
  for (let i = MIN_BEFORE; i < values.length - 1; i++) {
    const prev = present(values, i - LOOKBACK, i);
    const next = present(values, i, i + 3);
    if (prev.length < MIN_BEFORE || next.length < 2) continue;
    const before = median(prev);
    const rise = median(next) - before;
    if (rise > best.rise) best = { at: i, before, rise };
  }
  const { before, rise } = best;
  if (best.at < 0 || rise <= 4 * noise(present(values, 0, values.length)) || rise < 0.3 * Math.abs(before)) return null;
  const half = before + rise / 2;
  const high = (i: number) => values[i] != null && values[i]! >= half;
  let start = best.at;
  while (start < values.length && !high(start)) start++;
  if (start >= values.length) return null;
  while (start > 0 && high(start - 1)) start--;
  const earlier = present(values, 0, start);
  if (earlier.filter(v => v >= half).length > earlier.length * 0.1) return null;
  let end = start;
  for (let i = start + 1; i < values.length && (high(i) || high(i + 1)); i++) if (high(i)) end = i;
  return { start, end, before, after: mean(present(values, start, end + 1)) };
}

/** Çizginin sıçramadan önceki ve sıçrama sırasındaki ortalaması; veri azsa null. */
export function levelsAt(values: Values, j: Pick<Jump, 'start' | 'end'>): { before: number; after: number } | null {
  const prev = present(values, j.start - LOOKBACK, j.start);
  const during = present(values, j.start, j.end + 1);
  return prev.length < MIN_BEFORE || during.length === 0 ? null : { before: mean(prev), after: mean(during) };
}

/** Aynı anda belirgin arttıysa kaç katına çıktığı (önce 0 ise Infinity); artmadıysa null. */
export function roseWith(values: Values, j: Pick<Jump, 'start' | 'end'>): number | null {
  const l = levelsAt(values, j);
  if (!l || l.after <= l.before) return null;
  if (l.after - l.before <= 3 * noise(present(values, j.start - LOOKBACK, j.start))) return null;
  if (l.before <= 0) return l.before === 0 ? Infinity : null;
  return l.after / l.before >= 1.25 ? l.after / l.before : null;
}

const THIN_TO = 60;

/**
 * findJumpIn — sık noktalı çizgide sıçrama. Noktalar önce ~60 dilimin
 * ortalamasına iner: 30 sn adımda 5 dakikalık hız penceresi artışı 10 noktaya
 * yayar ve ani olmaktan çıkar. Başı ve sonu sonra asıl noktalardan bulunur.
 */
export function findJumpIn(values: Values): Jump | null {
  const size = Math.ceil(values.length / THIN_TO);
  if (size <= 1) return findJump(values);
  const thin: Values = [];
  for (let i = 0; i < values.length; i += size) {
    const v = present(values, i, i + size);
    thin.push(v.length ? mean(v) : null);
  }
  const j = findJump(thin);
  if (!j) return null;
  const half = (j.before + j.after) / 2;
  const high = (i: number) => values[i] != null && values[i]! >= half;
  let start = Math.max(0, (j.start - 1) * size);
  let end = Math.min(values.length - 1, (j.end + 2) * size - 1);
  while (start < end && !high(start)) start++;
  while (end > start && !high(end)) end--;
  return { ...j, start, end };
}
