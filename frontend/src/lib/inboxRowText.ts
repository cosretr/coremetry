// inboxRowText — v0.10.1084 (operatör: "tekilleştir, Exceptions'taki format
// güzel"). Problems kuyruğu (/inbox) satırının Exceptions biçimindeki metni,
// SAF ve tablo testli (inboxRowText.test.ts); sayfa yalnız çizer.
//
//   başlık (kalın)  exception ailesi → tip; problem / incident → olayın DÜZ
//                   cümlesi (açıklama, yaşam döngüsü eki kırpılmış — sunucu
//                   inboxProblemSentence ve incidentSummary problemSentence
//                   ikizi); boşsa kural / incident adı; anomali → başlığı.
//   etiket          başlık cümleyse kural / incident adı ikinci satırın başında
//                   kalır (ne olduğu kaybolmasın); aynıysa tekrar etmez.
//   Occurrences     exception → oluşum; açık incident → bağlı problem sayısı
//                   ("2 problem", sunucu katlaması); birleşmiş problem →
//                   olay sayısı ("3 olay", v0.10.2163); diğerleri "—".
import type { InboxItem } from './types';
import { isInboxExcFamily } from './inboxHref';
import { isEngineProblem } from './problemSubject';
import { t, tf, type Lang } from './i18n';
import { fmtInt } from '@/lib/format/number'; // v0.10.2283 — lang isteğe bağlı (varsayılan 'tr')

// Açıklamaya eklenen yaşam döngüsü ekleri (olayın cümlesi değil).
// v0.10.2163 — ' · merged into ': başka bir Problem'e katılıp kapanan satır
// (servis başına tek Problem; sunucu ikizi inboxResolveSuffixes).
const LIFECYCLE_SUFFIXES = [' · auto-resolved:', ' · resolved:', ' · merged into '];

/** Açıklamanın tek cümlesi: yaşam döngüsü eki kırpılmış, kırpılmış boşluk. */
export function rowSentence(desc: string | undefined): string {
  let s = (desc ?? '').trim();
  for (const suf of LIFECYCLE_SUFFIXES) {
    const i = s.indexOf(suf);
    if (i >= 0) s = s.slice(0, i);
  }
  return s.trim();
}

/** Satırın kalın başlığı. */
export function inboxRowHeadline(it: InboxItem): string {
  // Sunucu exception satırında Title = tip (exceptionToInbox); tip yalnız yedek.
  if (isInboxExcFamily(it)) return it.title || it.exception?.type || '';
  if (isEngineProblem(it.problem?.ruleId)) return it.title; // başlığı zaten düz cümle; açıklama çok satırlı
  if (it.kind === 'problem' || it.kind === 'incident') return rowSentence(it.description) || it.title;
  return it.title;
}

/** İkinci satırın başındaki ad (kural / incident adı) — başlık zaten oysa null. */
export function inboxRowLabel(it: InboxItem): string | null {
  if (it.kind !== 'problem' && it.kind !== 'incident') return null;
  const head = inboxRowHeadline(it);
  const title = (it.title ?? '').trim();
  return title && title !== head ? title : null;
}

/** "N olay" rozetinin tabanı: tek olay birleşme değildir. */
export const EVENT_COUNT_MIN = 2;

/** Occurrences hücresi: sayı metni ya da null ("—"). */
export function inboxOccurrencesLabel(it: InboxItem, lang: Lang = 'tr'): string | null {
  if (it.exception) return fmtInt(it.exception.occurrences);
  const n = it.incident?.problemCount ?? 0;
  if (it.kind === 'incident' && n > 0) return tf('inbox.occ.problems', lang, { n });
  // v0.10.2163 (Davis tarzı tek Problem D4) — bu Problem'e birleşen olaylar
  // (aynı servisin başka dedektörleri); tek olayda rozet yok.
  if (it.kind === 'problem' && (it.eventCount ?? 0) >= EVENT_COUNT_MIN) return tf('inbox.occ.events', lang, { n: it.eventCount ?? 0 });
  return null;
}

// v0.10.2121 (Problems sadeleştirme S1) — "Tür" kolonunun etiketi. Kaynak
// türü (InboxItem.kind); bilinmeyen tür sunucunun insan okunur kaynağına
// (`source`) düşer.
const KIND_LABEL_TR: Record<string, string> = {
  problem: 'Alarm', exception: 'Exception', httperror: 'HTTP hatası', anomaly: 'Anomali', incident: 'Incident',
};

export function inboxKindLabel(it: Pick<InboxItem, 'kind' | 'source' | 'problem'>, lang: Lang = 'tr'): string {
  if (isEngineProblem(it.problem?.ruleId)) return t('pd.meta.engine', lang);
  return KIND_LABEL_TR[it.kind] != null ? t(`inbox.kind.${it.kind}`, lang) : it.source;
}

// v0.10.2122 (Problems sadeleştirme S2) — üst sayım cümlesi, TEK satır, şerit
// değil: "N açık problem: a P1, b P2, c P3. En eskisi X gündür açık."
// Sayılar sunucunun öncelik çiplerinden (süzgeç ve tavandan önceki küme),
// "en eskisi" aynı kümeden (oldestFirstSeen). Sayı yoksa null (cümle yok).
export function inboxCountSentence(counts: Record<string, number> | undefined, oldestNs: number | undefined, nowNs: number, lang: Lang = 'tr'): string | null {
  if (!counts) return null;
  const p1 = counts.P1 ?? 0, p2 = counts.P2 ?? 0, p3 = counts.P3 ?? 0;
  const n = p1 + p2 + p3;
  if (n === 0) return t('inbox.count.none', lang);
  const f = (v: number) => v.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US');
  let s = tf('inbox.count', lang, { n: f(n), p1: f(p1), p2: f(p2), p3: f(p3) });
  if (oldestNs && oldestNs > 0 && nowNs > oldestNs) {
    s += tf('inbox.count.oldest', lang, { d: openFor(nowNs - oldestNs, lang) });
  }
  return s;
}

/** SAF: süre → "3 gündür" / "5 saattir" / "12 dakikadır" (aşağı yuvarlar, en az 1). */
export function openForTR(ns: number): string {
  return openFor(ns, 'tr');
}

/** v0.10.2283 — openForTR'nin dil alan hâli: EN "3 days" / "5 hours" / "12 minutes". */
export function openFor(ns: number, lang: Lang): string {
  const min = Math.floor(ns / 60e9);
  if (min >= 24 * 60) return tf('inbox.openFor.d', lang, { n: Math.floor(min / (24 * 60)) });
  if (min >= 60) return tf('inbox.openFor.h', lang, { n: Math.floor(min / 60) });
  return tf('inbox.openFor.m', lang, { n: Math.max(1, min) });
}

/** Yeni motor devredeyken eski satırların cümlesi; söylenecek bir şey yoksa null.
 *  `engineOldHidden` -1: sayılmadı (Kapanan görünümü ya da okunamadı). */
export function oldRowsSentence(d: { engineOn?: boolean; engineOldHidden?: number } | undefined, shown: boolean, lang: Lang = 'tr'): string | null {
  if (!d?.engineOn) return null;
  if (shown) return t('inbox.old.shown', lang);
  const n = d.engineOldHidden ?? -1;
  if (n === 0) return null;
  return n < 0 ? t('inbox.old.hiddenNoCount', lang) : tf('inbox.old.hidden', lang, { c: n.toLocaleString(lang === 'tr' ? 'tr-TR' : 'en-US') });
}
