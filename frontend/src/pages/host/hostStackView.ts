// hostStackView — sunucu sayfasının gelen metriğe göre bölümleri: SAF
// yardımcılar (operatör onayı 2026-12-25; mockup windows-sunucu-metrikleri).
import type { IISPool, LogRow, SpanMetricSeries } from '@/lib/types';
import { t, type Lang } from '@/lib/i18n';
import { durationSec } from '@/lib/format/duration';

const NAMES_SHOWN = 3;

/** "a, b, c +2". */
export function shortList(names: readonly string[]): string {
  const rest = names.length - NAMES_SHOWN;
  return names.slice(0, NAMES_SHOWN).join(', ') + (rest > 0 ? ` +${rest}` : '');
}

/** Havuzun bu durumda geçen süresi; pencereden eskiyse "> 1 sa". */
export function poolSince(p: IISPool, lang: Lang): string {
  if (p.sinceSec == null) return '';
  return (p.sinceAtLeast ? '> ' : '') + durationSec(p.sinceSec, lang);
}

/** Yön serilerini (sent / receive / write…) çevrilmiş adla, sabit sırada. */
export function directionSeries(series: readonly SpanMetricSeries[], lang: Lang): SpanMetricSeries[] {
  const order = ['sent', 'transmit', 'write', 'received', 'receive', 'read'];
  return [...series]
    .sort((a, b) => order.indexOf(a.groupKey[0] ?? '') - order.indexOf(b.groupKey[0] ?? ''))
    .map(s => ({ ...s, groupKey: [order.includes(s.groupKey[0] ?? '') ? t(`hoststack.dir.${s.groupKey[0]}`, lang) : (s.groupKey[0] ?? '')] }));
}

/** Tek serilik grafik adı (sunucu). */
export function namedSeries(series: readonly SpanMetricSeries[], name: string): SpanMetricSeries[] {
  return series.map(s => ({ ...s, groupKey: [name] }));
}

/** Windows olayı: gövde JSON ise kaynak + mesaj, değilse gövdenin kendisi. */
export function eventLine(row: Pick<LogRow, 'body' | 'attributes'>): { source: string; message: string } {
  try {
    const b: unknown = JSON.parse(row.body);
    if (b && typeof b === 'object') {
      const o = b as Record<string, unknown>;
      const prov = o.provider;
      const source = typeof prov === 'string' ? prov
        : prov && typeof prov === 'object' && typeof (prov as Record<string, unknown>).name === 'string' ? String((prov as Record<string, unknown>).name) : '';
      if (typeof o.message === 'string' && o.message) return { source, message: o.message };
    }
  } catch { /* düz metin gövde */ }
  return { source: row.attributes?.['provider.name'] ?? '', message: row.body };
}

/** Olay günlüğü satırlarının log süzgeci. */
export interface EventScope { service: string; search?: string }

/**
 * Olay günlüğü ajanın kendi servis adıyla yazılır (service_name; verilmezse
 * bilgisayar adı). Servis adı host adından farklıysa aynı adı birden çok sunucu
 * kullanabilir: host süzgeci eklenir, başka sunucunun olayı görünmez.
 */
export function eventScope(host: string, service: string | undefined): EventScope {
  if (!service || service === host) return { service: host };
  return { service, search: `host:"${host.replace(/"/g, '')}"` };
}
