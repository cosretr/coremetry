// codeQuestion — açıklama cevabının altındaki kod sorusu (operatör, 2026-12-17:
// "developer fark etsin … soru sorsun, chip gibi olmasın"). Saf kısım: kartın
// metni ve yazıyla verilen "evet". Veri sunucudan (Go explain_code_offer.go).
import type { ChatFollowup } from '@/lib/types';
import type { ChatSendOpts } from './useChatThread';
import { followupSendOpts } from './followupSend';

export interface CodeAskText { title: string; meta: string }

/** Cevabın kod sorusu; yoksa undefined. */
export const codeAskOf = (fs: ChatFollowup[] | undefined): ChatFollowup | undefined =>
  fs?.find(f => f.kind === 'code' && !!f.explainAsk);

/** Başlık (dosya:satır → operasyon → genel) ve tek künye satırı. */
export function codeAskText(f: ChatFollowup, tr: (key: string) => string): CodeAskText {
  const h = f.codeHint;
  const meta = [h?.file ? h.exType : '', h?.file ? h.method : '', h?.service].filter(Boolean).join(' · ');
  if (h?.file && h.line) return { title: tr('cosre.codeAsk.file').replace('{at}', () => `${h.file}:${h.line}`), meta };
  if (h?.operation) return { title: tr('cosre.codeAsk.operation').replace('{operation}', () => h.operation!), meta };
  return { title: tr('cosre.codeAsk.any'), meta };
}

const YES = /^(?:evet|olur|tamam|ok|incele|göster|aç|(?:evet|olur|tamam)[, ]+(?:incele|göster|aç|bak)|kodu (?:da )?(?:incele|göster|aç))(?: lütfen)?[.! ]*$/;

/** Kutuya yazılan "evet / kodu göster" kartın düğmesiyle aynı isteği gönderir; başka metin → undefined. */
export function codeAskReply(fs: ChatFollowup[] | undefined, text: string): ChatSendOpts | undefined {
  const f = codeAskOf(fs);
  if (!f || fs!.some(x => x.kind === 'offer')) return undefined;
  return YES.test(text.trim().toLocaleLowerCase('tr')) ? followupSendOpts(f) : undefined;
}
