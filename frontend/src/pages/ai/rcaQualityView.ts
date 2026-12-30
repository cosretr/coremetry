// v0.9.594 — RCA kalite panelinin SAF karar mantığı.
//
// Panel JSX; repoda bileşen testi altyapısı yok. Ama buradaki
// kararların hepsi "operatör yanlış bir sonuç çıkarır mı" sorusuna
// bakıyor ve sessizce bozulabilirler — o yüzden saf ve testli.
//
// Asıl tehlike sıfıra bölme DEĞİL, ORANI SIFIR GİBİ GÖSTERMEK:
// "hiç veri yok" ile "%0" ekranda aynı görünürse, motor daha hiç
// çalışmamışken operatör "hiç kök neden bulamıyor" okur. Aynı hata
// sınıfı v0.9.560'ta etki rakamlarında düzeltildi ("ölçülemedi" ≠ 0).
import { percent } from '@/lib/format/percent';
import { fixed } from '@/lib/format/number';
import { currentLang, t, tf, type Lang } from '@/lib/i18n';
import type { RCAVerdictQuality, RCAConfidenceBucket } from '@/lib/types';

/**
 * Yüzde — payda sıfırsa null.
 *
 * null çağırana "bunu yazma" der; 0 yazsaydık yokluk bir BULGU gibi
 * görünürdü.
 */
export function rcaPct(part: number, total: number): number | null {
  if (!Number.isFinite(part) || !Number.isFinite(total) || total <= 0) return null;
  return (part / total) * 100;
}

/** Yüzde metni; ölçülemeyende em-dash. */
export function rcaPctText(part: number, total: number, lang: Lang = currentLang()): string {
  const p = rcaPct(part, total);
  return percent(p, lang, { from: 'pct', digits: 0 });
}

/**
 * Motor sağlığı tonu — kalkanlar ve çözümlenememe oranından.
 *
 * NEDEN insufficient_evidence bu hesaba GİRMİYOR: o bir ARIZA değil,
 * geçerli bir cevap. Prompt modele açıkça "bunu demek ayıp değil"
 * diyor; panelde kırmızı yapmak modeli tam da kaçınmasını istemediğimiz
 * yöne iter — kendinden emin ve yanlış cevaba.
 *
 * Ölçülen iki şey gerçek arıza:
 *   unparsed → model şemaya uymadı, karar BİZİM deterministik düşüşümüz
 *   shielded → model uydurdu, kalkan yakaladı
 */
export function rcaEngineTone(q: RCAVerdictQuality): 'ok' | 'warn' | 'err' | undefined {
  if (q.total <= 0) return undefined; // veri yok — renk de yok
  const bad = rcaPct(q.unparsed + q.shielded, q.total);
  if (bad === null) return undefined;
  if (bad >= 30) return 'err';
  if (bad >= 10) return 'warn';
  return 'ok';
}

/** Oy payı + oy sayısı; oy yoksa "oy yok". */
function votesText(up: number, down: number, lang: Lang): string {
  const votes = up + down;
  if (votes <= 0) return t('ui.ai.rca.noVotes', lang);
  return tf('ui.ai.rca.votes', lang, { p: percent((up / votes) * 100, lang, { from: 'pct', digits: 0 }), n: votes });
}

/**
 * Memnuniyet metni.
 *
 * Oy YOKSA "%0" değil "oy yok" — oylama seyrek bir jest ve sıfır oyu
 * sıfır memnuniyet diye okumak motoru haksız yere kötü gösterir.
 */
export function rcaSatisfactionText(q: RCAVerdictQuality, lang: Lang = currentLang()): string {
  return votesText(q.thumbsUp, q.thumbsDown, lang);
}

/**
 * v0.10.410 — güven kovası etiketi; sınırlar SUNUCUDAN gelir (tek kaynak),
 * burada yalnız yazım kuralı: low üstü hariç, mid iki ucu dahil, high altı hariç.
 */
export function rcaBucketLabel(b: RCAConfidenceBucket, lang: Lang = currentLang()): string {
  const f = (x: number) => fixed(x, 2, lang);
  switch (b.bucket) {
    case 'low': return tf('ui.ai.rca.low', lang, { b: f(b.hi) });
    case 'mid': return tf('ui.ai.rca.mid', lang, { a: f(b.lo), b: f(b.hi) });
    default: return tf('ui.ai.rca.high', lang, { a: f(b.lo) });
  }
}

/** Kova memnuniyeti — oy yoksa "oy yok" (rcaSatisfactionText ile aynı kural). */
export function rcaBucketSatisfaction(b: RCAConfidenceBucket, lang: Lang = currentLang()): string {
  return votesText(b.thumbsUp, b.thumbsDown, lang);
}

/**
 * Kalibrasyon notu — "yüksek güven" kovası yeterli oyla (≥5) çoğunlukla
 * 👎 aldıysa güven sayısı güvenilir değildir; operatöre bunu söyle.
 * Aksi hâlde null: az oyla hüküm vermek oylamayı cezalandırır.
 */
export function rcaCalibrationNote(buckets: RCAConfidenceBucket[], lang: Lang = currentLang()): string | null {
  const high = buckets.find(b => b.bucket === 'high');
  if (!high) return null;
  const votes = high.thumbsUp + high.thumbsDown;
  if (votes < 5) return null;
  if (high.thumbsUp / votes < 0.5) return t('ui.ai.rca.calib', lang);
  return null;
}
