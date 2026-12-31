// podLines — Service › Metrics pod kartlarının SAF çekirdeği (2026-12-30, onaylı mockup
// legacy-grafik-trace "Öneri"): pod kimliği, kısa ad, sıralama, değer yazımı.
import { bytes } from '@/lib/format/bytes';
import { decimal } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';
import { percent } from '@/lib/format/percent';
import type { Lang } from '@/lib/i18n';
import type { PodPoint, PodSeries } from './runtimePodReduce';

/** Renkli çizilen en yüksek pod sayısı. */
export const TOP_PODS = 3;
/** Öteki pod'ların çizgisi; lejanttaki örnek de bunu kullanır. Canvas yalnız düz var(--x)
 *  çözer. Zemine karşıtlığı bütün temalarda en az 2 (contrastTokens). */
export const REST_COLOR = 'var(--border-control)';
export const MEDIAN_COLOR = 'var(--text)';

const finite = (v: number | null | undefined): v is number => v != null && Number.isFinite(v);

/** Eşik / sınır çizgisi, pencerenin tepesi değerinin bu payına gelince çizilir. */
export const LINE_NEAR = 0.7;
/** Çizgi veriden uzak mı: çizilirse ekseni kendine çeker ve veri tabana yapışır; yerine yazılır. */
export function lineFar(peak: number | null | undefined, line: number | null | undefined): boolean {
  return finite(peak) && finite(line) && line > 0 && peak < line * LINE_NEAR;
}

/** Grafikler arası pod kimliği: ad, varsa cluster ile. */
export function podKey(pod: string, cluster?: string): string {
  return cluster ? `${pod}@${cluster}` : pod;
}
/** Anahtarın pod adı (cluster'sız). */
export const podName = (key: string) => key.split('@')[0];

/** Anahtarı bu kartın pod'larında bulur. Bir tarafta cluster yoksa ad tekse ada düşer. */
export function resolvePod(keys: readonly string[], key: string | null | undefined): string | null {
  if (!key) return null;
  if (keys.includes(key)) return key;
  const same = keys.filter(k => podName(k) === podName(key));
  return same.length === 1 && (!key.includes('@') || !same[0].includes('@')) ? same[0] : null;
}

// ReplicaSet pod adının ayırt edici ucu: <hash>-<5 karakter>.
const TAIL = /^(.+)-([a-z0-9]{6,10}-[a-z0-9]{5})$/;
/** Kısa pod adı: yalnız Deployment pod'unda son iki parça; başka biçimde adın tamamı. */
export function shortPod(pod: string): string {
  return TAIL.exec(pod)?.[2] ?? pod;
}

/** Son sonlu değer ve zamanı. */
export function lastPoint(points: readonly PodPoint[]): { time: number; value: number } | null {
  for (let i = points.length - 1; i >= 0; i--) {
    const p = points[i];
    if (finite(p.value)) return { time: p.time, value: p.value };
  }
  return null;
}

/** `idx`teki değer; o kovada örnek yoksa en çok iki kova geriye bakar. */
export function valueNear(col: ArrayLike<number | null | undefined> | undefined, idx: number): number | null {
  if (!col) return null;
  for (let i = idx; i >= 0 && i >= idx - 2; i--) {
    const v = col[i];
    if (finite(v)) return v;
  }
  return null;
}

/** Listede en yakın değer (piksel uzayında çağrılır); aday yoksa -1. */
export function nearestIndex(ys: readonly (number | null)[], y: number): number {
  let best = -1, d = Infinity;
  ys.forEach((v, i) => {
    if (v == null) return;
    const k = Math.abs(v - y);
    if (k < d) { d = k; best = i; }
  });
  return best;
}

/** Runtime kart biriminde değer yazımı ('%', 'ms', 'MB', 'MB/s', '/s', '/min', ''). */
export function runtimeValue(v: number | null | undefined, unit: string | undefined, lang: Lang): string {
  if (!finite(v)) return '—';
  switch ((unit ?? '').trim()) {
    case '%': return percent(v, lang, { from: 'pct', digits: Math.abs(v) < 10 ? 1 : 0 });
    case 'ms': return duration(v, lang);
    case 'MB': return bytes(v * 1048576, lang);
    case 'MB/s': return `${bytes(v * 1048576, lang)}/s`;
    case '': return decimal(v, lang);
    default: return `${decimal(v, lang)} ${(unit ?? '').trim()}`;
  }
}

/** Bir pod çizgisi: kimlik alanları eksikse etiket pod adıdır. */
export const keyOfSeries = (s: PodSeries) => podKey(s.pod ?? s.label, s.cluster);
