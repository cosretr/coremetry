// problemEvents — v0.10.2163 (Davis tarzı tek Problem D4, spec
// docs/plans/spec-davis-style-problem-merge.md). Problem detayındaki OLAY
// ÇİZELGESİNİN metni, SAF ve tablo testli (problemEvents.test.ts); sayfa
// yalnız çizer.
//
// Servis başına tek Problem'e katılan her sinyal bir satır:
//   "14:02 Yaygın yavaşlama 30×"  ·  "14:07 Servis hata oranı (ML) 2,4×"
// Saat operatörün diliminde (çağıran biçimlendirir), ad dedektörün Türkçe
// adı, oran gözlenen / olağan (düşüşte tersi). Olağan değer yoksa oran
// YAZILMAZ — uydurma sayı yok. Sahibin kendi satırı "(açan)" ile işaretli.
//
// Kısa liste "Ne oluyor" kutusunun altında (≤ EVENT_LINES_SHOWN); fazlası ve
// ham değerler kapalı "Teknik kanıt"ta.
import type { ProblemEvent } from '@/lib/types';
import { mlDetectorLabel } from '@/lib/mlDetectorLabels';
import { t, tf, type Lang } from '@/lib/i18n'; // v0.10.2286 — satır metni lang alır (varsayılan 'tr')

/** "Ne oluyor" altında gösterilen en çok satır (spec: ≤ 5). */
export const EVENT_LINES_SHOWN = 5;

// Eski dedektörlerin metrik anomalisi: kural kimliğinin son parçası metrik.
// v0.10.2286 — adlar katalogda (pev.metric.<metrik>).
const METRIC_ANOMALY = new Set(['error_rate', 'p99_ms', 'request_rate']);
const LOCALE: Record<Lang, string> = { tr: 'tr-TR', en: 'en-US' };

/** SAF: satırın Türkçe adı. Üye dedektörleri (eski aileler) kendi adlarıyla;
 *  ML dedektörleri ML adı + "(ML)"; bilinmeyen dedektör kimliğiyle. */
export function problemEventName(e: Pick<ProblemEvent, 'detector' | 'ruleId'>, lang: Lang = 'tr'): string {
  switch (e.detector) {
    case 'svc_slowdown':
      return t('pev.svcSlowdown', lang);
    case 'anomaly_promotion':
      return t('pev.promotion', lang);
    case 'app_oom':
      return t('pev.appOom', lang);
    case 'metric_anomaly': {
      const rule = e.ruleId ?? '';
      const metric = rule.slice(rule.lastIndexOf(':') + 1);
      return t(METRIC_ANOMALY.has(metric) ? `pev.metric.${metric}` : 'pev.metric', lang);
    }
  }
  const ml = mlDetectorLabel(e.detector, lang);
  return ml !== e.detector ? `${ml} (ML)` : e.detector;
}

/** SAF: sapma oranı ("3,1×"); olağan değer yoksa / oran anlamsızsa null. */
export function problemEventRatio(e: Pick<ProblemEvent, 'observed' | 'baseline' | 'direction'>, lang: Lang = 'tr'): string | null {
  if (!(e.baseline > 0) || !(e.observed >= 0)) return null;
  let r = e.observed / e.baseline;
  if (e.direction === 'down') {
    if (!(e.observed > 0)) return null;
    r = e.baseline / e.observed;
  }
  if (!Number.isFinite(r) || r <= 0) return null;
  const s = r >= 100 ? Math.round(r).toLocaleString(LOCALE[lang]) : r.toLocaleString(LOCALE[lang], { maximumFractionDigits: 1 });
  return `${s}×`;
}

export interface ProblemEventLine {
  key: string;
  /** "14:02 Yaygın yavaşlama (açan) 30×" */
  text: string;
  live: boolean;
  /** ML olayının detay yolu (/anomalies/ml/<id>); yoksa null. */
  href: string | null;
  /** Ham değerler ("gözlenen 0,034 · olağan 0,01"); değer yoksa null. Yalnız Teknik kanıtta. */
  raw: string | null;
}

const rawNum = (v: number, lang: Lang) => v.toLocaleString(LOCALE[lang], { maximumFractionDigits: 3 });

/** SAF: ham değer metni; ikisi de 0 ise (sahibin ölçüsü üyeden) null. */
export function problemEventRaw(e: Pick<ProblemEvent, 'observed' | 'baseline'>, lang: Lang = 'tr'): string | null {
  if (!(e.observed > 0) && !(e.baseline > 0)) return null;
  return e.baseline > 0
    ? tf('pev.raw', lang, { o: rawNum(e.observed, lang), b: rawNum(e.baseline, lang) })
    : tf('pev.rawNoBase', lang, { o: rawNum(e.observed, lang) });
}

/** SAF: çizelge satırları (sunucu sırası = zaman sırası korunur). `clock`
 *  unix-ns → saat metni (çağıranın dilimi). */
export function problemEventLines(events: ProblemEvent[] | undefined, clock: (ns: number) => string, lang: Lang = 'tr'): ProblemEventLine[] {
  return (events ?? []).map((e, i) => {
    const parts = [clock(e.startedAt), problemEventName(e, lang) + (e.own ? t('pev.own', lang) : '')];
    if (e.measure === 'consumer_lag') {
      // v0.10.2475 — lag: birimsiz "1.705×" yerine ölçü, topic ve normal → şimdi.
      parts[1] = t('pev.lag', lang) + (e.topic ? ` · ${e.topic}` : '') + (e.own ? t('pev.own', lang) : '');
      parts.push(tf('pev.lagVals', lang, { b: Math.round(e.baseline).toLocaleString(LOCALE[lang]), o: Math.round(e.observed).toLocaleString(LOCALE[lang]) }));
    } else {
      const ratio = problemEventRatio(e, lang);
      if (ratio) parts.push(ratio);
    }
    if (!e.live) parts.push(t('pev.ended', lang));
    return {
      key: `${e.detector}:${e.ruleId ?? e.eventId ?? ''}:${e.startedAt}:${i}`,
      text: parts.join(' '),
      live: e.live,
      href: e.eventId ? `/anomalies/ml/${encodeURIComponent(e.eventId)}` : null,
      raw: problemEventRaw(e, lang),
    };
  });
}

/** SAF: kısa liste + kalan sayısı ("ve N olay daha" metni çağıranda).
 *  v0.10.2475 — kısa liste önce SÜREN olayları (zaman sırasıyla), sonra
 *  biteni en yeniden geriye gösterir: 24 olaylı Problem'de ilk beş hep en
 *  eski, bitmiş olaylardı ve "sürüyor" başlığıyla çelişiyor görünüyordu.
 *  Tam liste (Teknik kanıt) zaman sırasında kalır. */
export function splitEventLines(lines: ProblemEventLine[], shown = EVENT_LINES_SHOWN): { head: ProblemEventLine[]; rest: number } {
  const ordered = [...lines.filter(l => l.live), ...lines.filter(l => !l.live).reverse()];
  return { head: ordered.slice(0, shown), rest: Math.max(0, lines.length - shown) };
}

/** v0.10.2481 — Problems listesinde satırın yerinde açılan sinyalleri: en
 *  çok `shown` kısa satır (splitEventLines sırası: süren önce), her biri
 *  "saat · servis · ne oldu (normalde X → şimdi Y)". Olağan değer yoksa
 *  parantez YAZILMAZ (uydurma sayı yok); lag satırı kendi ölçüsüyle. */
export interface ProblemSignalLine {
  key: string;
  time: string;
  service: string;
  what: string;
  vals: string | null;
  live: boolean;
  href: string | null;
}

export function problemSignalLines(events: ProblemEvent[] | undefined, service: string, clock: (ns: number) => string,
  lang: Lang = 'tr', shown = EVENT_LINES_SHOWN): { lines: ProblemSignalLine[]; total: number } {
  const all = (events ?? []).map((e, i): ProblemSignalLine => {
    const lag = e.measure === 'consumer_lag';
    const what = (lag ? t('pev.lag', lang) + (e.topic ? ` · ${e.topic}` : '') : problemEventName(e, lang)) + (e.own ? t('pev.own', lang) : '');
    const fmt = (v: number) => (lag ? Math.round(v) : v).toLocaleString(LOCALE[lang], { maximumFractionDigits: 3 });
    return {
      key: `${e.detector}:${e.ruleId ?? e.eventId ?? ''}:${e.startedAt}:${i}`,
      time: clock(e.startedAt),
      service,
      what,
      vals: e.baseline > 0 && e.observed >= 0 ? tf('inbox.sig.vals', lang, { b: fmt(e.baseline), o: fmt(e.observed) }) : null,
      live: e.live,
      href: e.eventId ? `/anomalies/ml/${encodeURIComponent(e.eventId)}` : null,
    };
  });
  const ordered = [...all.filter(l => l.live), ...all.filter(l => !l.live).reverse()];
  return { lines: ordered.slice(0, shown), total: all.length };
}

/** v0.10.2510 — Problem detayındaki ölçüm grafiğinin öncü olayı: kısa
 *  çizelgedeki ("Ne oluyor" altı) sırayla — süren önce, sonra en yeni biten —
 *  ML olay sayfası olan (eventId) İLK üye; yoksa null. Diğer üyeler çizelgenin
 *  bağlantılarından açılır (N grafik çizilmez). */
export function problemChartLead(events: ProblemEvent[] | undefined): ProblemEvent | null {
  const xs = events ?? [];
  const ordered = [...xs.filter(e => e.live), ...xs.filter(e => !e.live).reverse()];
  return ordered.find(e => !!e.eventId) ?? null;
}
