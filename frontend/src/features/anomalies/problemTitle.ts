// problemTitle — v0.10.2487 (entity tutarlılığı dilim 3, denetim §1.4):
// Problem'in başlık ve özet cümlesi TEK saf çiftten. Problems listesinin
// satırı (/inbox), Problem detayının başlığı, standart blok başlığı ve
// "Ne oluyor" kutusu aynı çağrıyı yapar; böylece aynı Problem her yerde
// aynı cümleyle okunur.
//
//   başlık  sunucu standardının manşeti birincil (std.headline; EN'de
//           anahtardan, çizilemezse özgün dil işareti) → özne + gövde.
//           Standart yoksa: ölçü biliniyorsa deterministik ölçü cümlesi
//           (alertProblemSummary); değilse olayın düz cümlesi (açıklama,
//           yaşam döngüsü eki kırpılmış) → o da yoksa ölçü cümlesi.
//   özet    standardın kanıt cümlesi (EN'de anahtardan); standart yoksa null
//           (çağıran kendi yedeğini çizer).
//
// Kural kimliği (ruleId) ve dedektör adı burada YOK: yalnız detaydaki
// "Ayrıntılar" açılır alanında, mono.
import type { Problem, ProblemStandard } from '@/lib/types';
import type { Lang } from '@/lib/i18n';
import { splitStdHeadline, stdHeadlineView, stdEvidenceView, stdMsgView } from '@/lib/problemStandardView';
import { rowSentence } from '@/lib/inboxRowText';
import { alertProblemSummary } from './detailSummary';

export type ProblemTextInput = Partial<Pick<Problem, 'ruleName' | 'metric' | 'value' | 'threshold' | 'service' | 'ruleId' | 'description'>> & {
  std?: ProblemStandard | null;
};

export interface ProblemTitle {
  /** Özne (servis / db / dış bağımlılık); yoksa boş. */
  subject: string;
  /** Özne dışındaki cümle. */
  rest: string;
  /** Düz metin (ipucu, aria): özne + ayırıcı + gövde. */
  text: string;
  /** Sunucu metni EN anahtarından çizilemedi (özgün dil işareti). */
  orig: boolean;
}

/** Özne ile gövde arasındaki tek ayırıcı (liste ve detay aynı). */
export const PROBLEM_TITLE_SEP = ' · ';

export function problemTitle(p: ProblemTextInput, lang: Lang = 'tr'): ProblemTitle {
  if (p.std?.headline) {
    const { subject, rest } = splitStdHeadline(p.std, lang);
    const orig = stdHeadlineView(p.std, lang).orig;
    return { subject, rest, text: subject ? `${subject}${PROBLEM_TITLE_SEP}${rest}` : rest, orig };
  }
  const measured = () => alertProblemSummary({
    ruleName: p.ruleName ?? '', metric: p.metric ?? '', value: p.value ?? NaN,
    threshold: p.threshold ?? NaN, service: p.service ?? '', ruleId: p.ruleId,
  }, lang);
  // Ölçü biliniyorsa ölçü cümlesi (değer + eşik); yoksa olayın düz cümlesi.
  const s = (p.metric ?? '').trim() ? measured() : (rowSentence(p.description) || measured());
  return { subject: '', rest: s, text: s, orig: false };
}

/** v0.10.2510 — YALNIZ detay sayfasının başlığı: liste satırıyla aynı çift,
 *  ama manşet KIRPILMAZ (EN'de anahtardan tam metin; liste satırı tek satır
 *  ellipsis'iyle problemTitle'ı aynen kullanır). Sunucu metni (TR) Go'da 90
 *  karakterde "…" ile kırpılmışsa ve düz cümle varsa gövde düz cümledir —
 *  başlık sayının ya da kelimenin ortasında bitmez. */
export function problemDetailTitle(p: ProblemTextInput, lang: Lang = 'tr', plain?: string | null): ProblemTitle {
  const base = problemTitle(p, lang);
  const std = p.std;
  if (!std?.headline) return base;
  const full = stdMsgView(std.headlineMsg, std.headline, lang);
  let h = full.text;
  const pre = std.subject ? `${std.subject}: ` : '';
  if (h.endsWith('…') && plain) {
    const subject = std.subject || base.subject;
    return { subject, rest: plain, text: subject ? `${subject}${PROBLEM_TITLE_SEP}${plain}` : plain, orig: false };
  }
  if (!pre || !h.startsWith(pre)) return { subject: '', rest: h, text: h, orig: full.orig };
  h = h.slice(pre.length);
  return { subject: std.subject, rest: h, text: `${std.subject}${PROBLEM_TITLE_SEP}${h}`, orig: full.orig };
}

export function problemSummary(p: ProblemTextInput, lang: Lang = 'tr'): { text: string; orig: boolean } | null {
  if (!p.std) return null;
  const v = stdEvidenceView(p.std, lang);
  return v.text.trim() ? v : null;
}
