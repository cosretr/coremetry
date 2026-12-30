// esRequests — v0.10.1878 (Admin → Elasticsearch "giden istekler"). SAF
// yardımcılar; esRequests.test.ts.
import type { ESRequestSurface } from '@/lib/types';
import { uiTIn, type Lang } from '@/lib/i18n';
import { count, localize, upTo } from '@/lib/format/number';
import { duration } from '@/lib/format/duration';

/** Yüzey etiketi → okunur ad. `route:GET /api/logs` → `GET /api/logs`;
 *  `worker:templater` → `arka plan · templater`; etiketsiz → `etiketsiz`. */
export function esSurfaceText(surface: string, lang: Lang): string {
  if (surface === 'diğer') return uiTIn(lang, 'ui.m.esSurfaceUntagged');
  if (surface.startsWith('route:')) return surface.slice('route:'.length);
  if (surface.startsWith('worker:')) return uiTIn(lang, 'ui.m.esSurfaceWorker', { a: surface.slice('worker:'.length) });
  return surface;
}

export type EsChange =
  | { kind: 'none' }                       // karşılaştıracak taban ya da trafik yok
  | { kind: 'new' }                        // tabanda yoktu, şimdi var
  | { kind: 'ratio'; ratio: number; up: boolean };

/** Son 15 dk hızının taban hıza oranı. */
export function esChange(recentPerMin: number, basePerMin: number): EsChange {
  if (recentPerMin <= 0) return { kind: 'none' };
  if (basePerMin <= 0) return { kind: 'new' };
  const ratio = recentPerMin / basePerMin;
  return { kind: 'ratio', ratio, up: ratio > 1 };
}

/** Dikkat çekilecek artış mı: en az 2 kat VE dakikada en az 1 istek (gürültü
 *  değil). Renk yalnız bu sapmada (tablo standardı). */
export function esChangeIsSpike(recentPerMin: number, basePerMin: number): boolean {
  const c = esChange(recentPerMin, basePerMin);
  if (recentPerMin < 1) return false;
  return c.kind === 'new' || (c.kind === 'ratio' && c.ratio >= 2);
}

export function esChangeText(recentPerMin: number, basePerMin: number, lang: Lang): string {
  const c = esChange(recentPerMin, basePerMin);
  if (c.kind === 'none') return '—';
  if (c.kind === 'new') return uiTIn(lang, 'ui.m.esChangeNew');
  return `×${upTo(c.ratio, 1, lang)}`;
}

export function fmtPerMin(v: number, lang: Lang): string {
  if (v <= 0) return '0';
  if (v < 0.1) return `< ${localize('0.1', lang)}`;
  return upTo(v, 1, lang);
}

/** Tam sayım (kısaltmasız): artışı arayan göz "1.4K" değil "1.350" görmeli. */
export function fmtCount(v: number, lang: Lang): string {
  return count(v, lang);
}

export function fmtMs(v: number, lang: Lang): string {
  return v > 0 ? duration(v, lang) : '—';
}

/** Tablo sırası: sunucu son 15 dk hızına göre sıralı gönderir; kimlik anahtarı. */
export const esSurfaceKey = (r: ESRequestSurface) => r.surface;
