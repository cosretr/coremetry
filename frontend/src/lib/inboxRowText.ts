// inboxRowText — Problems listesinin (/inbox) SAF metinleri: başlık cümlesi, sayım ipucu, Tür
// etiketi, eski satırlar cümlesi. Satırın kendi cümlesi lib/problemPlain'de.
import type { InboxItem } from './types';
import { isEngineProblem } from './problemSubject';
import { t, tf, type Lang } from './i18n';
import { count } from '@/lib/format/number'; // v0.10.2283 — lang isteğe bağlı (varsayılan 'tr')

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

/** SAF: liste başlığı — "4 açık problem, 1 tanesi acil". `n` ekrandaki satır sayısıdır
 *  (tavana takılan listede sunucunun toplamı); acil = P1, yalnız açık görünümde yazılır. */
export function inboxHeading(view: string, n: number, urgent: number, lang: Lang = 'tr'): string {
  const kind = view === 'closed' || view === 'ignored' || view === 'all' ? view : 'open';
  if (n === 0) return kind === 'open' ? t('pp.head.none', lang) : '';
  const head = tf(`pp.head.${kind}`, lang, { n: count(n, lang) });
  if (kind !== 'open' || urgent <= 0) return head;
  const tail = n === 1 ? 'pp.head.urgentSelf' : urgent >= n ? 'pp.head.urgentAll' : 'pp.head.urgent';
  return head + tf(tail, lang, { n: count(urgent, lang) });
}

// v0.10.2122 (S2) — başlığın ipucu: öncelik dökümü + en eski kayıt. Sayılar sunucunun
// öncelik çiplerinden (süzgeç ve tavandan önceki küme). Sayı yoksa null.
export function inboxCountSentence(counts: Record<string, number> | undefined, oldestNs: number | undefined, nowNs: number, lang: Lang = 'tr'): string | null {
  if (!counts) return null;
  const p1 = counts.P1 ?? 0, p2 = counts.P2 ?? 0, p3 = counts.P3 ?? 0;
  const n = p1 + p2 + p3;
  if (n === 0) return t('inbox.count.none', lang);
  const f = (v: number) => count(v, lang);
  let s = tf('inbox.count', lang, { n: f(n), p1: f(p1), p2: f(p2), p3: f(p3) });
  if (oldestNs && oldestNs > 0 && nowNs > oldestNs) {
    s += tf('inbox.count.oldest', lang, { d: openFor(nowNs - oldestNs, lang) });
  }
  return s;
}

/** SAF: süre → "3 gündür" / "5 saattir" / "12 dakikadır" (EN "3 days"); aşağı yuvarlar, en az 1. */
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
  return n < 0 ? t('inbox.old.hiddenNoCount', lang) : tf('inbox.old.hidden', lang, { c: count(n, lang) });
}
