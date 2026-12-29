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

const ASCII: Record<string, string> = { ç: 'c', ğ: 'g', ı: 'i', ö: 'o', ş: 's', ü: 'u', â: 'a', î: 'i', û: 'u' };

/** Ajanın havuz / site adından servis adı yapma kuralı (hostagent/internal/tracing/names.go plain). */
export function iisServiceName(name: string): string {
  return [...name].map(c => { const l = c === 'İ' ? 'i' : c.toLowerCase(); return ASCII[l] ?? l; }).join('')
    .replace(/[^a-z0-9._]+/g, '-').replace(/^-+|-+$/g, '');
}

/** Bu sunucuda aynı adla izlenen servis; yoksa undefined (ad tahmin edilmez). */
export function iisServiceOf(name: string, services: readonly string[]): string | undefined {
  const want = iisServiceName(name);
  return want ? services.find(s => s === name) ?? services.find(s => s.toLowerCase() === want) : undefined;
}

/** Grafik serilerinden yalnız bir sitenin serisi. */
export function siteSeries(series: readonly SpanMetricSeries[], site: string): SpanMetricSeries[] {
  return series.filter(s => s.groupKey[0] === site);
}

/** Tek serilik grafik adı (sunucu). */
export function namedSeries(series: readonly SpanMetricSeries[], name: string): SpanMetricSeries[] {
  return series.map(s => ({ ...s, groupKey: [name] }));
}

/** Alım, harita gövdeyi protobuf'un Go yapısı olarak yazar: {"values":[{"key":…,"value":{"Value":
 *  {"StringValue":…}}}]} → düz nesne (Go: winevents.unwrap). Düz JSON olduğu gibi geçer. */
function unwrapOtlp(v: unknown): unknown {
  if (!v || typeof v !== 'object') return v;
  const o = v as Record<string, unknown>;
  if (o.Value && typeof o.Value === 'object') return unwrapOtlp(Object.values(o.Value)[0]);
  if (!Array.isArray(o.values)) return v;
  return Object.fromEntries(o.values.flatMap((x: { key?: unknown; value?: unknown } | null) => (typeof x?.key === 'string' ? [[x.key, unwrapOtlp(x.value)]] : [])));
}

/** Windows olayı: gövde JSON ise kaynak + mesaj, değilse gövdenin kendisi. */
export function eventLine(row: Pick<LogRow, 'body' | 'attributes'>): { source: string; message: string } {
  try {
    const b = unwrapOtlp(JSON.parse(row.body));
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
