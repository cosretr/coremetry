// detailSummary — detay sayfalarının "ne oldu" cümlesi ve "ne zaman" satırı,
// SAF (v0.10.1032).
//
// Operatör: "Anlaşılır olsun. Çok detay verince daha anlaşılır olmuyor — alert
// ve anomaliler de." Alarm kuralı ve anomali detayının ilk satırı, nöbetçinin
// üç saniyede okuduğu tek Türkçe cümle. Cümle olayın GERÇEKTEN taşıdığı
// alanlardan kurulur; bir alan eksikse bir sonraki daha sade cümleye düşülür —
// ekranda asla "NaN", "0 katına" ya da boş parantez basılmaz (tablo testi:
// detailSummary.test.ts, her tür + her eksik-alan düşüşü + yukarı/aşağı yön).

import type { AnomalyEvent, BehaviorChangeDetails, ExceptionGroup, PriorDeploy, Problem } from '@/lib/types';
import { openFor } from '@/lib/inboxRowText';
import { fmtFixed, fmtNum, tsMinute } from '@/lib/utils';
import { subjectLabel, isAnomalyDetectorRule, PROMOTED_ANOMALY_RULE_PREFIX } from '@/lib/problemSubject';
import { fmtDurationNs } from './problemTime';
import { anomalyDurationNs } from './anomalyDetail';
import { t, tf, type Lang } from '@/lib/i18n'; // v0.10.2284 — Problem detayı metinleri lang alır (varsayılan 'tr')

const finite = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);

/** Oran: ≥10 tam sayı, ≥1 tek ondalık, <1 iki ondalık ("0.35" — düşüşte anlamlı
 *  basamak); sondaki sıfırlar düşer ("3.0" → "3", "0.50" → "0.5"). */
export function fmtRatio(r: number): string {
  if (r >= 10) return String(Math.round(r));
  const s = fmtFixed(r, r >= 1 ? 1 : 2);
  return s.includes('.') ? s.replace(/\.?0+$/, '') : s;
}

// Davranış motorunun metrik adları (internal/anomaly/behavior.go
// behaviorMetricValue) → düz Türkçe. Dış kaynak serisi "ext:" önekiyle gelir
// (anomaly.ExternalMetricPrefix); bilinmeyen ad olduğu gibi basılır.
const EXT_PREFIX = 'ext:';
export function behaviorMetricLabel(metric: string, lang: Lang = 'tr'): string {
  switch (metric) {
    case 'error_rate':
    case 'p99_ms':
    case 'request_rate': return t(`aed.metric.${metric}`, lang); // v0.10.2290
  }
  if (metric.startsWith(EXT_PREFIX)) return tf('aed.metric.ext', lang, { m: metric.slice(EXT_PREFIX.length) });
  return metric;
}

// Kanıt kutusuyla AYNI biçim (anomalyDetailParts BehaviorDetailsBox): iki
// ondalığa yuvarla, birim yapışık.
function fmtBehaviorValue(v: number, unit: string): string {
  return `${fmtNum(Math.round(v * 100) / 100)}${unit}`;
}

// v0.10.2290 — cümleler lib/i18n'de (aed.sum.*), isteğe bağlı lang (varsayılan 'tr').
const inService = (svc: string, lang: Lang) => (svc ? tf('aed.sum.inSvc', lang, { svc }) : t('aed.sum.inAnySvc', lang));
const inLogs = (svc: string, lang: Lang) => (svc ? tf('aed.sum.inLogs', lang, { svc }) : t('aed.sum.inAnyLogs', lang));

/** Oranın taşınmadığı / güvenilmediği her durumun cümlesi. */
export function genericAnomalySentence(service: string, lang: Lang = 'tr'): string {
  return tf('aed.sum.generic', lang, { where: inService(service, lang) });
}

// anomalySummary — anomali olayının cümlesi, türe göre:
//   behavior_change (kanıt ayrıştırıldıysa)
//       "<servis> servisinde <metrik> normalin <oran> katına çıktı/düştü (<taban> → <şimdi>)."
//   trace_op / trace_op_latency
//       "<servis> servisinde <operasyon> için hata/gecikme normalin <tepe> katına çıktı."
//   log_pattern / elastic_ml
//       "<servis> loglarında bu desen normalin <tepe> katına çıktı."
//   log_template_new (oranı yok — "ilk görülme"; v0.10.2038 neden "yeni"
//   olduğunu söyler, servis adı başlıkta)
//       "Bu satır biçimi bu serviste ilk kez görüldü (kalıp defterinde yok); 3 satır, 15:54."
//   oran yok / güvenilmez
//       "<servis> servisinde olağan dışı bir değişim saptandı."
//
// `details` çağıranın ayrıştırdığı davranış kanıtı (anomalyDetail.behaviorDetailsOf);
// ayrıştırılamadıysa null → genel cümle. Artış türlerinde (log / trace) tepe
// oranı 1'in ALTINDAYSA "katına çıktı" yalan olurdu → genel cümle.
export function anomalySummary(
  e: Pick<AnomalyEvent, 'kind' | 'service' | 'pattern' | 'peakRatio'> & Partial<Pick<AnomalyEvent, 'currentCount' | 'startedAt'>>,
  details: BehaviorChangeDetails | null,
  lang: Lang = 'tr',
): string {
  const svc = e.service ?? '';
  const peak = finite(e.peakRatio) && e.peakRatio > 1 ? e.peakRatio : null;
  switch (e.kind) {
    case 'behavior_change': {
      if (!details || !details.metric) return genericAnomalySentence(svc, lang);
      const metric = behaviorMetricLabel(details.metric, lang);
      const ratio = finite(details.ratio) && details.ratio > 0 ? details.ratio : null;
      // Yön kanıttan; eksik / tanımsızsa orandan (≥1 yukarı).
      const up = details.direction === 'up' ? true
        : details.direction === 'down' ? false
        : ratio !== null ? ratio >= 1 : null;
      if (up === null) return genericAnomalySentence(svc, lang);
      const unit = typeof details.unit === 'string' ? details.unit : '';
      const values = finite(details.baseline) && finite(details.current)
        ? ` (${fmtBehaviorValue(details.baseline, unit)} → ${fmtBehaviorValue(details.current, unit)})`
        : '';
      // Oran = şimdi / taban (behavior.go: düşüşte < 1). Yönle çelişen oran
      // ("yukarı" ama 0.5) basılırsa cümle kendi kendini yalanlar → oransız biçim.
      // Yuvarlanınca "0" kalan oran ("normalin 0 katına") da oransız biçime düşer.
      const ratioFits = ratio !== null && (up ? ratio > 1 : ratio < 1) && fmtRatio(ratio) !== '0';
      const move = ratioFits
        ? tf(up ? 'aed.sum.upRatio' : 'aed.sum.downRatio', lang, { x: fmtRatio(ratio) })
        : t(up ? 'aed.sum.up' : 'aed.sum.down', lang);
      return `${inService(svc, lang)} ${metric} ${move}${values}.`;
    }
    case 'trace_op':
    case 'trace_op_latency': {
      if (peak === null) return genericAnomalySentence(svc, lang);
      const what = t(e.kind === 'trace_op' ? 'aed.sum.what.err' : 'aed.sum.what.lat', lang);
      const vars = { where: inService(svc, lang), p: e.pattern, what, x: fmtRatio(peak) };
      return tf(e.pattern ? 'aed.sum.traceOp' : 'aed.sum.trace', lang, vars);
    }
    case 'log_pattern':
    case 'elastic_ml':
      if (peak === null) return genericAnomalySentence(svc, lang);
      return tf('aed.sum.logs', lang, { where: inLogs(svc, lang), x: fmtRatio(peak) });
    case 'log_template_new': {
      const where = t(svc ? 'aed.sum.thisSvc' : 'aed.sum.aSvc', lang);
      const bits = [
        e.currentCount && e.currentCount > 0 ? tf('aed.sum.lines', lang, { n: e.currentCount.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US') }) : '',
        e.startedAt && e.startedAt > 0 ? clockMinute(e.startedAt) : '',
      ].filter(Boolean);
      return tf('aed.sum.newTpl', lang, { where, bits: bits.length ? `; ${bits.join(', ')}` : '' });
    }
    default:
      return genericAnomalySentence(svc, lang);
  }
}

// EXT_SERIES_RULE_PREFIX — dış seri anomalisi (Go `anomaly:` + ExternalSubject
// `ext:` öneki); ext-down / ext-cap ("anomaly:ext-…") bu öneke UYMAZ.
const EXT_SERIES_RULE_PREFIX = 'anomaly:ext:';

// alertProblemSummary — alarm kuralı problemi:
//   "<kural adı> — <servis>: <metrik> değeri <değer>, eşik <eşik>."
// Sayı biçimi detay sayfasının "Metric" bölümüyle aynı (iki ondalık, fmtFixed).
// Düşüşler: eşik yoksa "değeri <değer>"; değer yoksa "<metrik> eşiği <eşik>
// aşıldı"; metrik / ikisi de yoksa "alarm tetiklendi". Kural adı boşsa metrik,
// o da boşsa "Alarm". Servis (özne) varsa okunur etiketiyle (db / dış kaynak
// öznesi ham kimlik değil, subjectLabel).
//
// v0.10.1032 (inceleme) — `anomaly:` önekli kurallarda (z-skor dedektörünün
// açtığı problemler) ikinci sayı bir EŞİK değil, olağan / medyan değerdir:
// "eşik 5.00" demek operatöre aşılmış bir sınır varmış gibi okutur. O
// kurallarda kelime "olağan değer".
// v0.10.1055 — yüklem isAnomalyDetectorRule (rozetin isAnomalyProblem'i DEĞİL):
// terfi Problem'inde threshold gerçek kapı (MinPeakRatio), kümede üye alt
// sınırı — "eşik" orada doğru kelime.
// v0.10.1083 — dış seri (`anomaly:ext:`) istisnası: orada threshold artık
// max(medyan, mutlak taban 5) — bir TABAN, olağan değer değil (medyan 0 iken 5
// yazardı). Kelime "eşik"; gerçek medyan açıklama cümlesinde.
export function alertProblemSummary(
  p: Pick<Problem, 'ruleName' | 'metric' | 'value' | 'threshold' | 'service'> & { ruleId?: string },
  lang: Lang = 'tr',
): string {
  const metric = (p.metric ?? '').trim();
  const name = (p.ruleName ?? '').trim() || metric || t('pd.sum.alert', lang);
  const svc = p.service ? ` — ${subjectLabel(p.service)}` : '';
  const head = `${name}${svc}`;
  const hasV = finite(p.value);
  const hasT = finite(p.threshold);
  const anomalyRule = isAnomalyDetectorRule(p.ruleId) && !(p.ruleId ?? '').startsWith(EXT_SERIES_RULE_PREFIX);
  const v = hasV ? fmtFixed(p.value, 2) : '';
  const tv = hasT ? fmtFixed(p.threshold, 2) : '';
  const s = (k: string) => tf(k, lang, { head, metric, v, t: tv });
  if (!metric) return s('pd.sum.fired');
  if (anomalyRule) {
    if (hasV && hasT) return s('pd.sum.anVT');
    if (hasV) return s('pd.sum.anV');
    if (hasT) return s('pd.sum.anT');
    return s('pd.sum.an');
  }
  if (hasV && hasT) return s('pd.sum.VT');
  if (hasV) return s('pd.sum.V');
  if (hasT) return s('pd.sum.T');
  return s('pd.sum.fired');
}

// Saat:dakika (tsMinute'ın saat yarısı) — bitiş başlangıçla aynı gündeyse
// tarih tekrarlanmaz.
const clockMinute = (ns: number) => tsMinute(ns).slice(11);
const sameLocalDay = (a: number, b: number) =>
  new Date(a / 1e6).toDateString() === new Date(b / 1e6).toDateString();

// detailWhenLine — "<başlangıç> başladı · <süre> · sürüyor" ya da, bittiyse,
// "<başlangıç> başladı · <süre> · <bitiş> bitti" (v0.10.1032 inceleme:
// çözülmüş problemde NE ZAMAN bittiği söylenmeli). Bitiş başlangıçla aynı
// gündeyse yalnız saat:dakika. Başlangıç yoksa (bozuk satır) o parça ve süre
// düşer, durum kalır; süre 0 ise ("az önce başladı, tek gözlem") basılmaz —
// "0s" bilgi değil. Bitiş yoksa / başlangıçtan önceyse yalnız "bitti".
// Biçimciler testte enjekte edilir (saat dilimi bağımsız); varsayılan tsMinute.
export function detailWhenLine(
  w: { startedAt: number; durationNs: number; ongoing: boolean; endedAt?: number },
  fmtTs: (ns: number) => string = tsMinute,
  fmtClock: (ns: number) => string = clockMinute,
  lang: Lang = 'tr',
): string {
  const parts: string[] = [];
  const hasStart = finite(w.startedAt) && w.startedAt > 0;
  if (hasStart) {
    parts.push(tf('pd.when.started', lang, { ts: fmtTs(w.startedAt) }));
    if (finite(w.durationNs) && w.durationNs >= 1e9) parts.push(fmtDurationNs(w.durationNs, lang));
  }
  if (w.ongoing) {
    parts.push(t('pd.when.ongoing', lang));
  } else if (finite(w.endedAt) && w.endedAt > 0 && (!hasStart || w.endedAt >= w.startedAt)) {
    const end = hasStart && sameLocalDay(w.startedAt, w.endedAt) ? fmtClock(w.endedAt) : fmtTs(w.endedAt);
    parts.push(tf('pd.when.endedAt', lang, { ts: end }));
  } else {
    parts.push(t('pd.when.ended', lang));
  }
  return parts.join(' · ');
}

// ── Yinelenen anomali (v0.10.1049) ───────────────────────────────────────
//
// Operatör: "Yinelenen anomali ayrımı: her gece tekrar eden bir anomali artık
// her seferinde 'yeni' görünüyor ve önceki deploy'a bağlanıyor." Satır artık
// bölüm sayacını (episodeCount) ve İLK bölümün başlangıcını (firstStartedAt)
// taşıyor (chstore MergeAnomalyCarry). Ekranda YENİ BÖLÜM YOK: detay
// sayfasının "ne zaman" satırına tek kısa ek, satırlarda nötr tek kelime
// (RecurringMarker). Renk yok — renk yalnız sapan değerde (durum paleti).

/** Yinelenme bilgisi; null = yinelenmemiş (sayaç yok / ≤ 1). firstNs null =
 *  ilk görülme bilinmiyor (sütundan önce yazılmış satır). */
export interface AnomalyRecurrence { count: number; firstNs: number | null }

export function anomalyRecurrence(e: { episodeCount?: number; firstStartedAt?: number }): AnomalyRecurrence | null {
  const n = e.episodeCount;
  if (!finite(n) || n <= 1) return null;
  const first = finite(e.firstStartedAt) && e.firstStartedAt > 0 ? e.firstStartedAt : null;
  return { count: Math.floor(n), firstNs: first };
}

/** v0.10.1054 — "hiçbir şey kaybolmaz": kuralın "olası neden" saymadığı deploy
 *  (priorDeploy) nötr metin olarak: "deploy <sürüm> <N> dk önce". Sürüm ya da
 *  yaş taşımayan (bozuk) girdi → boş dize (hiçbir şey basılmaz). */
export function priorDeployText(d: PriorDeploy | null | undefined, lang: Lang = 'tr'): string {
  if (!d || typeof d.version !== 'string' || d.version.trim() === '' || !finite(d.ageSeconds)) return '';
  return tf('pd.when.priorDeploy', lang, { v: d.version, m: Math.max(1, Math.round(d.ageSeconds / 60)) });
}

/** "yinelenen · bu N. kez · ilk kez <tarih>"; ilk görülme bilinmiyorsa son
 *  parça düşer; yinelenmemişse boş dize. v0.10.1054 — priorDeploy varsa tek ek:
 *  " · deploy <sürüm> <N> dk önce (öncesinde de görülüyordu)"; yoksa metin
 *  bayt bayt aynı. */
export function recurrenceClause(
  r: AnomalyRecurrence | null,
  fmtTs: (ns: number) => string = tsMinute,
  prior?: PriorDeploy | null,
  lang: Lang = 'tr',
): string {
  if (!r) return '';
  const parts = [t('pd.when.recurring', lang), tf('pd.when.nth', lang, { c: r.count })];
  if (r.firstNs !== null) parts.push(tf('pd.when.first', lang, { ts: fmtTs(r.firstNs) }));
  const dep = priorDeployText(prior, lang);
  if (dep) parts.push(tf('pd.when.seenBefore', lang, { dep }));
  return parts.join(' · ');
}

/** Satır işaretinin ipucu: sayı + ilk tarih + sayacın sınırı (kayıt son
 *  tetiklenmeden 30 gün sonra düşer). v0.10.1054 — priorDeploy varsa yeni
 *  satırda "deploy <sürüm> <N> dk önce — öncesinde de görülüyordu". */
export function recurrenceTitle(
  r: AnomalyRecurrence | null,
  fmtTs: (ns: number) => string = tsMinute,
  prior?: PriorDeploy | null,
  lang: Lang = 'tr',
): string {
  if (!r) return '';
  const first = r.firstNs !== null ? tf('aed.rec.first', lang, { ts: fmtTs(r.firstNs) }) : '';
  const base = tf('aed.rec.title', lang, { c: r.count, first });
  const dep = priorDeployText(prior, lang);
  return dep ? `${base}\n${tf('aed.rec.dep', lang, { dep })}` : base;
}

// ── Anomaliden terfi eden Problem (v0.10.1054) ───────────────────────────
//
// Operatör: "Anomaliden terfi eden problem de 'yinelenen' kuralına uysun; bugün
// deploy'a hâlâ eski kurala göre bağlanıyor." Sunucu terfi Problem'ine kaynak
// olayın bölüm sayacını ve ilk görülmesini iliştirir (yalnız olay hâlâ bu
// Problem'in bölümündeyken); satır ve detay sayfası anomali tarafıyla AYNI işaret
// ve AYNI ek. Yeni bölüm yok.

// Terfi öneki (PROMOTED_ANOMALY_RULE_PREFIX) v0.10.1055'te lib/problemSubject.ts'e
// taşındı: anomali rozeti yüklemi (isAnomalyProblem) de onu okuyor, tek yazım.

/** Terfi Problem'inin yinelenme bilgisi; diğer her Problem null — alan gelse
 *  bile (kural, exception, `anomaly:` dedektörü). */
export function promotedRecurrence(
  p: Pick<Problem, 'ruleId' | 'episodeCount' | 'firstStartedAt'>,
): AnomalyRecurrence | null {
  if (!(p.ruleId ?? '').startsWith(PROMOTED_ANOMALY_RULE_PREFIX)) return null;
  return anomalyRecurrence(p);
}

// problemWhenLine — alarm detay sayfasının "ne zaman" satırı: detailWhenLine
// (bitiş = resolvedAt; açıkken sürüyor) + terfi Problem'i yineleniyorsa
// anomaliyle aynı TEK ek (" · yinelenen · bu N. kez · ilk kez <tarih>"). Diğer
// her Problem'de çıktı detailWhenLine'ınkiyle BAYT BAYT aynı (tablo testli).
export function problemWhenLine(
  p: Pick<Problem, 'ruleId' | 'startedAt' | 'status' | 'resolvedAt' | 'episodeCount' | 'firstStartedAt' | 'priorDeploy'>,
  endNs: number,
  fmtTs: (ns: number) => string = tsMinute,
  fmtClock: (ns: number) => string = clockMinute,
  lang: Lang = 'tr',
): string {
  const base = detailWhenLine({
    startedAt: p.startedAt, durationNs: endNs - p.startedAt,
    ongoing: p.status !== 'resolved', endedAt: p.resolvedAt,
  }, fmtTs, fmtClock, lang);
  const clause = recurrenceClause(promotedRecurrence(p), fmtTs, p.priorDeploy, lang);
  return clause ? `${base} · ${clause}` : base;
}

// anomalyWhenLine — anomali detay sayfasının "ne zaman" satırı:
// detailWhenLine (bitmiş olayda bitiş = son gözlem; durum last_seen
// tazeliğinden, chstore GetAnomalyEvent) + yinelenen olayda TEK ek
// (" · yinelenen · bu N. kez · ilk kez <tarih>"). Sayaç ≤ 1 / yoksa çıktı
// detailWhenLine'ınkiyle BAYT BAYT aynı (tablo testli). v0.10.1054 — kuralın
// bastırdığı deploy (priorDeploy) ekin sonunda nötr: " · deploy <sürüm> <N> dk
// önce (öncesinde de görülüyordu)".
export function anomalyWhenLine(
  e: Pick<AnomalyEvent, 'startedAt' | 'lastSeen' | 'status' | 'episodeCount' | 'firstStartedAt' | 'priorDeploy'>,
  fmtTs: (ns: number) => string = tsMinute,
  fmtClock: (ns: number) => string = clockMinute,
  lang: Lang = 'tr',
): string {
  const ongoing = e.status === 'active';
  const base = detailWhenLine({
    startedAt: e.startedAt, durationNs: anomalyDurationNs(e), ongoing,
    endedAt: ongoing ? undefined : e.lastSeen,
  }, fmtTs, fmtClock, lang);
  const clause = recurrenceClause(anomalyRecurrence(e), fmtTs, e.priorDeploy, lang);
  return clause ? `${base} · ${clause}` : base;
}

// exceptionOpenForLine — v0.10.2129 (Problems sadeleştirme S9): exception
// detayının üst veri satırındaki "Ne zamandır". Açık durumlar (new /
// acknowledged / regressed) ilk görülmeden bu yana "N gündür açık"; çözülmüş
// ve yok sayılmış grup bunu söyler (çözülme damgası varsa onunla). Süre dili
// Problems listesinin sayım cümlesiyle aynı (openForTR).
export function exceptionOpenForLine(
  g: Pick<ExceptionGroup, 'state' | 'firstSeen' | 'resolvedAt'>,
  nowNs: number,
  fmtTs: (ns: number) => string = tsMinute,
  lang: Lang = 'tr',
): string {
  if (g.state === 'resolved') return g.resolvedAt ? tf('exc.open.resolvedAt', lang, { ts: fmtTs(g.resolvedAt) }) : t('exc.open.resolved', lang);
  if (g.state === 'ignored') return t('exc.open.ignored', lang);
  if (!(g.firstSeen > 0) || nowNs <= g.firstSeen) return tf('exc.open.first', lang, { ts: g.firstSeen > 0 ? fmtTs(g.firstSeen) : '—' });
  return tf('exc.open.for', lang, { d: openFor(nowNs - g.firstSeen, lang), ts: fmtTs(g.firstSeen) });
}
