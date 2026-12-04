// QuestionCard — v0.10.2102 (docs/cosre/experience-audit.md D2, operatör
// onayı 2026-11-13 soru 2 ve 5). Netleştirme sorusunun cevap düğmeleri:
// soru cümlesi balonda düz metin olarak zaten var (v1 ve kart çizemeyen
// istemci aynısını görür), kart onu tekrar yazmaz; yalnız ≤3 düğme. Serbest
// metin cevabı aynen geçerli. Cevaplanmış (eski) kart pasif ve görünür,
// seçilen dolu düğme + işaret.
// v0.10.2540 — code_offer ("Kodu da inceleyeyim mi?"): soru cevabın metninde
// DEĞİL, yalnız kartta; başlık, açıklama ve düğmeler arayüz dilinde
// katalogdan (question.ts codeOfferText). Tık görünen etiketi gönderir.
import { Check } from 'lucide-react';
import { COSRE_LANG } from '@/components/ai/capabilityHints';
import '@/styles/cosreChat.css';
import { Button } from '@/components/shadcn/button';
import type { CosreQuestion } from '@/lib/types';
import { COSRE_V2_STRINGS as T } from './strings';
import { codeOfferText, codeTargetText } from './question';

export interface QuestionCardProps {
  question: CosreQuestion;
  /** Etkin kartın tıkı; yoksa kart pasif. */
  onAnswer?: (option: CosreQuestion['options'][number]) => void;
  /** Pasif kartta seçilen seçeneğin kimliği. */
  chosen?: string;
}

export function QuestionCard({ question, onAnswer, chosen }: QuestionCardProps) {
  const disabled = !onAnswer;
  // Sohbet yüzeyinin dili sabit (COSRE_LANG): kart, çevresindeki adım ve düğme metinleriyle aynı
  // dilde çizilir; arayüz dili burada okunmaz.
  const offer = codeOfferText(question, COSRE_LANG);
  // v0.10.2542 — code_target ("Hangi depoya bakayım?"): başlık + özne + "+N daha".
  const target = codeTargetText(question, COSRE_LANG);
  return (
    <div className="cm-msg cm-msg--ai" data-cosre-question={question.kind}>
      {question.kind === 'code_offer' && (
        <div className="mb-2">
          <span className="block font-medium">{offer?.title ?? question.text}</span>
          {offer && <span className="block text-xs text-muted-foreground">{offer.detail}</span>}
        </div>
      )}
      {question.kind === 'code_target' && (
        <div className="mb-2">
          <span className="block font-medium">{target?.title ?? question.text}</span>
          {target && <span className="block text-xs text-muted-foreground">{target.detail}</span>}
          {target?.more && <span className="block text-xs text-muted-foreground" data-question-more="">{target.more}</span>}
        </div>
      )}
      <div className="flex flex-wrap gap-2" role="group" aria-label={offer?.title ?? target?.title ?? question.text}>
        {question.options.map(o => {
          const picked = chosen === o.id;
          const label = offer?.labels[o.id] ?? o.label;
          return (
            <Button key={o.id} size="sm" variant="secondary" disabled={disabled}
              aria-pressed={disabled ? picked : undefined} data-question-option={o.id}
              onClick={onAnswer ? () => onAnswer({ ...o, label }) : undefined}>
              {picked && <Check aria-hidden="true" />}
              {label}
              {picked && <span className="sr-only">{` (${T.questionChosen})`}</span>}
            </Button>
          );
        })}
      </div>
    </div>
  );
}
