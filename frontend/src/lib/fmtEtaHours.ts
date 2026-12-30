// fmtEtaHours.ts — v0.10.909 (parite #6 dilim 3): DB kapasite kartının
// "kaç saat kaldı" okunuşu + ton + title. Saf; tablo testli (fmtEtaHours.test.ts).
import type { DBForecast } from './types';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import { fixed } from './format/number';
import { serverText } from './serverText';

/** Saat → okunuş: <1 sa dakika, <10 sa bir ondalık, üstü tam saat. */
export function fmtEtaHours(h: number, lang: Lang = currentLang()): string {
  if (!Number.isFinite(h) || h < 0) return '—';
  if (h < 1) return tf('ui.g.min2', lang, { a: Math.max(1, Math.round(h * 60)) });
  if (h < 10) return tf('ui.g.h', lang, { a: fixed(h, 1, lang) });
  return tf('ui.g.h', lang, { a: Math.round(h) });
}

export type EtaTone = 'b-err' | 'b-warn' | 'b-gray';

export interface EtaChip {
  text: string;
  tone: EtaTone;
  title: string;
  /** false → soluk "⌛ yok · sebep" satırı (rozet değil). */
  badge: boolean;
}

/** Kart alt satırı. ≤6 sa kırmızı (evaluator erken-açma eşiği), ≤24 sa sarı.
 *  Band genişse "N+ saat" (dürüst kısa hâl). null = gösterilecek bir şey yok. */
export function dbEtaChip(f: DBForecast | undefined, lang: Lang = currentLang()): EtaChip | null {
  if (!f) return null;
  const src = f.source === 'vm' ? 'VictoriaMetrics' : 'ClickHouse';
  const base = tf('ui.g.linearTrendOfTheLast2', lang, { a: f.windowH, b: f.points, c: src });
  if (f.status === 'at_limit') {
    return { text: t('ui.g.fullTrendAtTheCeiling2', lang), tone: 'b-err', badge: true, title: base };
  }
  if (f.status !== 'ok' || f.hours === undefined) {
    return { text: tf('ui.g.none2', lang, { r: serverText(f.reason, f.reasonMsg, lang) || t('ui.g.noForecastCouldBeBuilt', lang) }), tone: 'b-gray', badge: false,
      title: tf('ui.g.theForecastIsShownOnly2', lang, { a: base }) };
  }
  const r2 = f.r2 !== undefined ? ` · R² ${fixed(f.r2, 2, lang)}` : '';
  const range = f.loHours !== undefined && f.loHours > 0
    ? tf('ui.g.range', lang, { a: fmtEtaHours(f.loHours, lang), b: f.hiOpen ? t('ui.g.noUpperBound', lang) : fmtEtaHours(f.hiHours ?? f.hours, lang) })
    : '';
  const text = f.wide ? `⌛ ${fmtEtaHours(f.loHours ?? f.hours, lang)}+` : `⌛ ≈ ${fmtEtaHours(f.hours, lang)}`;
  const tone: EtaTone = f.hours <= 6 ? 'b-err' : 'b-warn';
  return { text: text + r2, tone, badge: true, title: base + range };
}
