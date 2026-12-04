// question — v0.10.2102 (docs/cosre/experience-audit.md D2). SAF.
// CoSRE netleştirme sorusunu düz metin olarak sorar (balonda aynen kalır);
// v2 ayrıca data-question yayar ve cevabın altında ≤3 düğmeli kart çizilir.
//   • Tık → seçeneğin ETİKETİ yeni kullanıcı mesajı + context.clarifyOption
//     (sunucu bekleyen soruya birebir eşler; serbest metin yolu aynen).
//   • Kart yalnız son, bitmiş cevapta etkin; sonraki turdan sonra PASİF ve
//     görünür; seçim lib/cosre/cosrePersist questionChoice (arşiv → tık →
//     metin, v0.10.2104 D5).
import type { CosreQuestion } from '@/lib/types';
import { parseDataQuestion } from '@/lib/cosre/protocol';
import { t, type Lang } from '@/lib/i18n';

type Part = { type: string; data?: unknown };

/** Mesajın soru yükü (son geçerli data-question; yoksa null). */
export function questionOf(parts: readonly Part[]): CosreQuestion | null {
  let out: CosreQuestion | null = null;
  for (const p of parts) {
    if (p.type === 'data-question') out = parseDataQuestion(p) ?? out;
  }
  return out;
}

/** Kart tıkının bağlamı: son katman olarak clarifyOption. */
export function withClarifyOption(base: Record<string, unknown> | undefined, id: string): Record<string, unknown> {
  return { ...(base ?? {}), clarifyOption: id };
}

/** v0.10.2540 — kod inceleme teklifinin (code_offer) arayüz dilindeki metni. */
export interface CodeOfferText {
  title: string;
  detail: string;
  /** Seçenek kimliği → görünen etiket (yes / no). */
  labels: Record<string, string>;
}

/** SAF: code_offer kartının başlığı, açıklaması ve düğme etiketleri katalogdan
 *  (`cosre.codeOffer.*`, "{service}" kartın öznesinden). Başka tür, öznesiz kart
 *  ya da yüklenmemiş katalog → null (kart sunucunun metniyle çizilir). */
export function codeOfferText(q: CosreQuestion, lang: Lang): CodeOfferText | null {
  if (q.kind !== 'code_offer' || !q.subject) return null;
  const keys = ['title', 'detail', 'yes', 'no'].map(k => `cosre.codeOffer.${k}`);
  const vals = keys.map(k => t(k, lang));
  if (vals.some((v, i) => v === keys[i])) return null;
  const [title, detail, yes, no] = vals;
  return { title, detail: detail.split('{service}').join(q.subject), labels: { yes, no } };
}

/** v0.10.2542 — kod hedefi seçiminin (code_target) başlığı ve açıklaması. */
export interface CodeTargetText {
  title: string;
  detail: string;
  /** "+N daha" satırı; gösterilmeyen aday yoksa ''. */
  more: string;
}

/** SAF: code_target kartının metni katalogdan (`cosre.codeTarget.*`; "{subject}"
 *  endpoint ya da depo). Seçenek etiketleri ad (servis / proje / depo) olduğundan
 *  çevrilmez. Başka tür, öznesiz kart ya da yüklenmemiş katalog → null. */
export function codeTargetText(q: CosreQuestion, lang: Lang): CodeTargetText | null {
  if (q.kind !== 'code_target' || !q.subject) return null;
  const keys = ['title', 'detail', 'more'].map(k => `cosre.codeTarget.${k}`);
  const vals = keys.map(k => t(k, lang));
  if (vals.some((v, i) => v === keys[i])) return null;
  const [title, detail, more] = vals;
  return { title, detail: detail.split('{subject}').join(q.subject),
    more: q.more && q.more > 0 ? more.split('{n}').join(String(q.more)) : '' };
}
