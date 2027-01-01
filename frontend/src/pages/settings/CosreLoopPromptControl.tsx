import { apiErrorText } from '@/lib/apiErrorText';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { SegmentedControl } from '@/components/coremetry/SegmentedControl';
import { api } from '@/lib/api';
import type { CosreConversationSettings } from '@/lib/types';

// v0.10.2497 (docs/cosre/loop-first-audit.md dilim 4) — döngü-önce turun istem
// varyantı: v1 (bugünkü döngü istemi) | v2 (en çok 10 kural, dört örnek
// diyalog). CosreConversationLine'daki konuşma anahtarlarının yanında; aynı
// blob ve sorgu anahtarı (`cosre_conversation`). Yönetim ekranı (çevrilmez).
// Audit sunucuda.
const KEY = ['ai', 'cosre-conversation'] as const;

type Mode = NonNullable<CosreConversationSettings['loopPrompt']>;
export const LOOP_PROMPT_DEFAULT: Mode = 'v2'; // v0.10.2497 — varsayılan v2
const OPTIONS: ReadonlyArray<{ value: Mode; label: string }> = [
  { value: 'v1', label: 'v1' },
  { value: 'v2', label: 'v2' },
];
export const LOOP_PROMPT_TITLE = 'Döngü-önce istemi';
export const LOOP_PROMPT_HINT =
  'v2: döngü-önce turda kısa istem gider (en çok 10 kural, dört örnek diyalog; yalnız 12 döngü-önce aracını anar). '
  + 'Üslup bir iş arkadaşının konuşmasıdır: "sen" hitabı, ilk cümlede sade ve doğrudan cevap, kısa cümleler, son cümlede en fazla bir doğal öneri ya da soru; '
  + 'rapor başlığı, "Özet:" satırı, tablo ve numaralı liste zorunluluğu yoktur. '
  + 'v1 = önceki döngü istemi. Yalnız döngü-önce turda geçerlidir. Varsayılan açık; gerçek bir modelle henüz ölçülmedi.';

const SAVE_ERR = 'Kaydedilemedi';

export function CosreLoopPromptControl({ canEdit }: { canEdit: boolean }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: KEY, queryFn: () => api.cosreConversationSettings(), staleTime: 30_000 });
  const m = useMutation({
    mutationFn: (v: Mode) => api.putCosreConversationLoopPrompt(v),
    onSuccess: (d: CosreConversationSettings) => qc.setQueryData(KEY, d),
  });
  if (!q.data) return null;
  const value: Mode = m.isPending && m.variables ? m.variables : (q.data.loopPrompt ?? LOOP_PROMPT_DEFAULT);
  return (
    <div className="flex flex-col gap-1" data-testid="cosre-loop-prompt" title={LOOP_PROMPT_HINT}>
      <span className="text-[length:var(--fs-sm)] leading-tight text-(--text2)">{LOOP_PROMPT_TITLE}</span>
      <SegmentedControl
        aria-label={LOOP_PROMPT_TITLE}
        size="sm"
        activation="manual"
        value={value}
        options={OPTIONS.map(o => ({ ...o, disabled: !canEdit || m.isPending }))}
        onChange={v => { if (v !== value) m.mutate(v); }} />
      <span className="field-hint">{LOOP_PROMPT_HINT}</span>
      {m.isError && (
        <span role="alert" className="text-[length:var(--fs-sm)] text-(--err)">
          {SAVE_ERR}{m.error instanceof Error && m.error.message ? `: ${apiErrorText(m.error)}` : ''}
        </span>
      )}
    </div>
  );
}
