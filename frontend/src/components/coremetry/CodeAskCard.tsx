// CodeAskCard — açıklama cevabının altındaki kod sorusu: çip değil, düğmeli soru
// kartı (ai/codeQuestion.ts). Hangi dosyanın hangi satırında ne olduğunu söyler.
import { FileCode2 } from 'lucide-react';
import { Button } from '@/components/shadcn/button';
import type { ChatFollowup } from '@/lib/types';
import { useCatalogs } from '@/lib/i18n';
import { tCosre } from '@/components/ai/capabilityHints';
import { codeAskText } from '@/components/ai/codeQuestion';

export function CodeAskCard({ f, disabled, onYes }: { f: ChatFollowup; disabled?: boolean; onYes: () => void }) {
  useCatalogs(); // sohbet dili sabit (TR); katalog tembel yüklenince yeniden çizilir
  const { title, meta } = codeAskText(f, tCosre);
  return (
    <div data-code-ask="" role="group" aria-label={title}
      className="flex basis-full flex-wrap items-center gap-3 rounded-md border border-l-[3px] border-(--border) border-l-(--accent) bg-(--bg1) px-3 py-2.5">
      <FileCode2 aria-hidden="true" className="size-5 shrink-0 text-(--accent)" />
      <div className="min-w-0 grow shrink basis-60">
        <div className="font-semibold text-(--text) break-words">{title}</div>
        {meta && <div className="text-[length:var(--fs-sm)] text-(--text2) break-words">{meta}</div>}
      </div>
      <Button size="sm" disabled={disabled} title={tCosre('cosre.codeAsk.tip')} onClick={onYes}>{tCosre('cosre.codeAsk.yes')}</Button>
    </div>
  );
}
