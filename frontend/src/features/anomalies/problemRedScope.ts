// problemRedScope — v0.10.2512 (operatör 2026-11-30: "Problem sayfasında süre
// uzaması, hata artışı, failure rate konuları da olsun gösterimlerde"). Problem
// detayının yan grafik satırının (yanıt süresi · hata oranı · istek hızı) SAF
// kapsamı: kim için çizilir, hangi kapsamla (uç nokta ya da servis) ve ana
// grafik zaten hangi sinyalse o tekrar çizilmez.
//
// Satır yalnız öznesi servis olan Problem'de (lag Problem'inde consumer servisi
// taşıyorsa o servis). Veritabanı / dış kaynak / servissiz özne → null: satır
// mount edilmez, istek atılmaz. Problem ortam / küme süzgeci taşımaz (alan yok):
// seri servisin (ya da uç noktanın) tümü — rapor edildi.
import type { Problem, ProblemStandard } from '@/lib/types';
import { subjectKind } from '@/lib/problemSubject';
import type { PlainSignal, PlainWhat } from './alertDetailBoxes';
import type { RedSeries } from '@/features/entityTrio/data';
import { t, tf } from '@/lib/i18n';
import { stdSourceChip } from '@/lib/problemStandardView';
import { decimal } from '@/lib/format/number';

export type RedSignal = 'latency' | 'errors' | 'rate';

export interface RedScope {
  service: string;
  /** Problem bir uç nokta / operasyon adlandırıyorsa; RPC / mesajlaşma girişi span'e gider (uç nokta sayfası kuralı). */
  ep: { method: string; path: string; entry?: 'rpc' } | null;
  /** Ana grafiğin sinyali (satırda tekrar çizilmez); null = üçü de çizilir. */
  main: RedSignal | null;
}

const HTTP_OP = /^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)\s+(\/\S*)$/i;

/** SAF: operasyon adı → uç nokta anahtarı. "POST /pay" → yöntem + yol; "/pay" → yol; diğer (gRPC / mesaj) → RPC girişi. */
export function epFromOperation(op: string): RedScope['ep'] {
  const o = op.trim();
  if (!o) return null;
  const m = HTTP_OP.exec(o);
  if (m) return { method: m[1].toUpperCase(), path: m[2] };
  if (o.startsWith('/')) return { method: '', path: o };
  return { method: '', path: o, entry: 'rpc' };
}

/** SAF: Problem'in ana grafiği hangi istek sinyali (düz cümle → ölçü adı → aile). */
export function mainRedSignal(p: Pick<Problem, 'metric'>, std: ProblemStandard | null | undefined, plain: Pick<PlainWhat, 'signal'> | null): RedSignal | null {
  const s: PlainSignal | undefined = plain?.signal;
  if (s === 'lag') return null;
  if (s) return s;
  if (std?.lag) return null;
  const m = (p.metric ?? '').trim();
  if (/(^|_)(p50|p90|p95|p99|avg)_ms$/.test(m) || m.endsWith('_ms')) return 'latency';
  if (/err/.test(m)) return 'errors';
  if (m === 'request_rate' || /_rate$/.test(m)) return 'rate';
  switch (std?.family) {
    case 'latency': return 'latency';
    case 'error': case 'errors': return 'errors';
    case 'traffic': return 'rate';
  }
  return null;
}

/** SAF: yan satırın kapsamı; satır çizilmeyecekse null. */
export function problemRedScope(p: Pick<Problem, 'service' | 'kind' | 'metric'>, std: ProblemStandard | null | undefined, plain: Pick<PlainWhat, 'signal'> | null): RedScope | null {
  const service = (p.service ?? '').trim();
  if (!service || subjectKind(service, p.kind) !== 'service') return null;
  const opArg = std?.headlineMsg?.a?.op;
  const op = (typeof opArg === 'string' && opArg) || std?.operation || '';
  return { service, ep: std?.lag ? null : epFromOperation(op), main: mainRedSignal(p, std, plain) };
}

/** SAF: kaynak satırı — sayfaların "Kaynak" nedeni (trio.src.why.*), span'de örnekleme notu, ana grafikle fark. */
export function redSourceNote(red: Pick<RedSeries, 'source' | 'src'>, std: ProblemStandard | null | undefined, lang: Parameters<typeof t>[1] = 'tr'): string {
  const why = red.src?.why;
  const parts: string[] = [];
  if (why === 'rpc') parts.push(t('trio.src.rpc', lang));
  else if (why) parts.push(t(`trio.src.why.${why}`, lang));
  const mine = red.source === 'vm' ? 'vm' : 'span';
  if (mine === 'span' && why !== 'family-spans') parts.push(t('std.chip.span', lang));
  const main = std?.evidence?.source;
  if (main && (main === 'vm' || main === 'span') && main !== mine) {
    parts.push(tf('pd.red.srcDiff', lang, { a: stdSourceChip(std!, lang), b: t(mine === 'vm' ? 'std.chip.vm' : 'std.chip.span', lang) }));
  }
  return parts.join(' · ');
}

/** SAF: hata oranı grafiğinin altı — dakikada başarısız / toplam istek (pencere ortalaması); bilinmiyorsa ''. */
export function failedCaption(win: RedSeries['win'], lang: Parameters<typeof t>[1] = 'tr'): string {
  if (win.rps == null || win.errPct == null || !(win.rps > 0)) return '';
  const perMin = win.rps * 60;
  return tf('pd.red.errCap', lang, { f: decimal(perMin * win.errPct / 100, lang), n: decimal(perMin, lang) });
}

