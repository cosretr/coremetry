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
import { count, decimal } from '@/lib/format/number';

export type RedSignal = 'latency' | 'errors' | 'rate';

export interface RedScope {
  service: string;
  /** Problem bir uç nokta / operasyon adlandırıyorsa; RPC / mesajlaşma girişi span'e gider (uç nokta sayfası kuralı). */
  ep: { method: string; path: string; entry?: 'rpc' } | null;
  /** Ana grafiğin sinyali (satırda tekrar çizilmez); null = üçü de çizilir. */
  main: RedSignal | null;
  /** v0.10.2515 — Problem cümlesinin istatistiği (yan yanıt süresi grafiği onu çizer, yoksa söyler). */
  stat?: 'p50' | 'p90' | 'p99';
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
  if (s === 'lag' || s === 'other') return null;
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

// HTTP route kuralının açıklaması rotayı sonunda taşır (Go describeRouteTargetProblem).
const ROUTE_RULE_TAIL = / · \/endpoint\?service=.*?&path=(\S+)\s*$/;

/** SAF: Problem'in adlandırdığı uç nokta / operasyon; yoksa null. */
export function problemEndpoint(p: Pick<Problem, 'metric'> & Partial<Pick<Problem, 'description'>>, std: ProblemStandard | null | undefined): RedScope['ep'] {
  if (std?.lag) return null;
  const opArg = std?.headlineMsg?.a?.op;
  const op = (typeof opArg === 'string' && opArg) || std?.operation || '';
  const route = (p.metric ?? '').startsWith('http_route_') ? ROUTE_RULE_TAIL.exec(p.description ?? '')?.[1] : undefined;
  return epFromOperation(op || route || '');
}

/** SAF: yan satırın kapsamı; satır çizilmeyecekse null. */
export function problemRedScope(p: Pick<Problem, 'service' | 'kind' | 'metric'> & Partial<Pick<Problem, 'ruleId' | 'description'>>, std: ProblemStandard | null | undefined, plain: Pick<PlainWhat, 'signal' | 'stat'> | null): RedScope | null {
  const service = (p.service ?? '').trim();
  if (!service || subjectKind(service, p.kind) !== 'service') return null;
  // İzleyici Problem'inin öznesi izleyicinin adı, servis değil: üç boş grafik çıkardı.
  if ((p.ruleId ?? '').startsWith('monitor:')) return null;
  const stat = plain?.stat;
  return { service, ep: problemEndpoint(p, std), main: mainRedSignal(p, std, plain), ...(stat ? { stat } : {}) };
}

/** SAF (v0.10.2515): kaynak cümlesi — düz, tek cümle; span'de neden kısa parantezde,
 *  metrikte uç nokta route'u; ana grafiğin kaynağı biliniyor ve farklıysa o da yazılır. */
export function redSourceNote(red: Pick<RedSeries, 'source' | 'src'>, std: ProblemStandard | null | undefined, lang: Parameters<typeof t>[1] = 'tr', route = ''): string {
  const mine = red.source === 'vm' ? 'vm' : 'span';
  const why = red.src?.why;
  const whyText = mine === 'span'
    ? (why === 'rpc' ? t('pd.red.src.why.rpc', lang) : why === 'metric-empty' ? t('pd.red.src.why.empty', lang) : why === 'family-spans' ? t('pd.red.src.why.family', lang) : '')
    : '';
  const routeText = mine === 'vm' && route ? tf('pd.red.src.route', lang, { r: route }) : '';
  const main = std?.evidence?.source === 'vm' || std?.evidence?.source === 'span' ? std.evidence.source : '';
  const vars = { why: whyText, route: routeText };
  if (main === mine) return tf(mine === 'vm' ? 'pd.red.src.allVm' : 'pd.red.src.allSpan', lang, vars);
  if (main) return tf(mine === 'vm' ? 'pd.red.src.smallVmMainSpan' : 'pd.red.src.smallSpanMainVm', lang, vars);
  return tf(mine === 'vm' ? 'pd.red.src.smallVm' : 'pd.red.src.smallSpan', lang, vars);
}

/** SAF (v0.10.2515): hata oranı altyazısı — dakikada başarısız / toplam istek, YALNIZ
 *  Problem penceresindeki noktalardan (istek hızı × hata yüzdesi, aynı zamanlı noktalar). */
export function failedCaption(red: Pick<RedSeries, 'rps' | 'errPct'>, fromNs: number, toNs: number, lang: Parameters<typeof t>[1] = 'tr'): string {
  const inWin = (time: number) => time >= fromNs && time <= toNs;
  const err = new Map<number, number>();
  for (const s of red.errPct ?? []) for (const p of s.points ?? []) if (inWin(p.time) && Number.isFinite(p.value)) err.set(p.time, (err.get(p.time) ?? 0) + p.value);
  let tot = 0, failed = 0, n = 0;
  for (const s of red.rps ?? []) for (const p of s.points ?? []) {
    if (!inWin(p.time) || !Number.isFinite(p.value)) continue;
    const e = err.get(p.time);
    if (e === undefined) continue;
    tot += p.value; failed += p.value * e / 100; n++;
  }
  if (!n || !(tot > 0)) return '';
  const fpm = failed / n * 60;
  const total = decimal(tot / n * 60, lang);
  // v0.10.2515 — kesirli istek yok: ≥ 1 tam sayıya yuvarlanır (TR iyelik ekiyle "5'i"), < 1 "1'den az".
  if (fpm < 1) return tf('pd.red.errCapWinLt1', lang, { n: total });
  const whole = Math.round(fpm);
  return tf('pd.red.errCapWin', lang, { f: lang === 'tr' ? `${count(whole, lang)}${trPossessive(whole)}` : count(whole, lang), n: total });
}

// Türkçe 3. tekil iyelik + belirtme eki, sayının OKUNUŞUNUN son kelimesine göre
// (bir'i, iki'si, üç'ü, dört'ü, beş'i, altı'sı, yedi'si, sekiz'i, dokuz'u; on'u,
// yirmi'si, otuz'u, kırk'ı, elli'si, altmış'ı, yetmiş'i, seksen'i, doksan'ı; yüz'ü; bin'i).
const TR_ONES = ['', "'i", "'si", "'ü", "'ü", "'i", "'sı", "'si", "'i", "'u"];
const TR_TENS = ['', "'u", "'si", "'u", "'ı", "'si", "'ı", "'i", "'i", "'ı"];
export function trPossessive(n: number): string {
  const v = Math.abs(Math.round(n));
  if (v === 0) return "'ı";
  if (v % 10) return TR_ONES[v % 10];
  if (v % 100) return TR_TENS[Math.floor(v / 10) % 10];
  if (v % 1000) return "'ü";
  if (v % 1e6) return "'i";
  return "'u";
}

/** SAF: serilerin durumu. Seri geldiyse pencere özetinin ayrı okuması (useVmRed) düşse de grafik çizilir. */
export function redSeriesState(r: Pick<RedSeries, 'state' | 'rps' | 'p95' | 'p50'>): RedSeries['state'] {
  return [r.rps, r.p95, r.p50].some(x => x.some(y => (y.points ?? []).length > 0)) ? 'ok' : r.state;
}
